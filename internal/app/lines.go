package app

import (
	"context"
	"fmt"
	"strings"
)

const lineSummarySQL = `
SELECT cl.*,
    (SELECT COUNT(*) FROM culture_batches b WHERE b.cell_line_id = cl.id AND b.is_active = 1) AS active_batch_count,
    (SELECT COUNT(*) FROM culture_batches b WHERE b.cell_line_id = cl.id) AS batch_count,
    (SELECT COUNT(*) FROM frozen_vials v WHERE v.cell_line_id = cl.id) AS total_vials,
    (SELECT COUNT(*) FROM frozen_vials v WHERE v.cell_line_id = cl.id AND v.status = '在库') AS in_stock_vials,
    (SELECT cr.cumulative_pd FROM culture_records cr
        JOIN culture_batches b3 ON b3.id = cr.batch_id
        WHERE b3.cell_line_id = cl.id
        ORDER BY cr.date DESC, cr.id DESC LIMIT 1) AS latest_pd,
    (SELECT cr.date FROM culture_records cr
        JOIN culture_batches b4 ON b4.id = cr.batch_id
        WHERE b4.cell_line_id = cl.id
        ORDER BY cr.date DESC, cr.id DESC LIMIT 1) AS latest_record_date
FROM cell_lines cl
`

type linePayload struct {
	Name                   *string
	Type                   *string
	RevivalDate            *string
	DefaultPassageInterval *int64
	Notes                  *string
	Species                *string
	OriginPD               *float64
	CultureContainer       *string
}

func cleanLinePayload(payload map[string]any, partial bool) (linePayload, error) {
	var data linePayload
	if !partial || hasKey(payload, "name") {
		name, err := requireNonEmpty(payload["name"], "细胞株名称")
		if err != nil {
			return data, err
		}
		if len([]rune(name)) > 120 {
			return data, validationError("细胞株名称过长（最多 120 字）")
		}
		data.Name = &name
	}
	if !partial || hasKey(payload, "type") {
		value, err := normalizeChoice(payload["type"], lineTypes, "细胞类型", "永生化", false)
		if err != nil {
			return data, err
		}
		data.Type = value
	}
	if !partial || hasKey(payload, "revival_date") {
		value, err := normalizeDate(payload["revival_date"], "复苏日期", false)
		if err != nil {
			return data, err
		}
		data.RevivalDate = value
	}
	if !partial || hasKey(payload, "default_passage_interval") {
		zero := int64(0)
		value, err := normalizeInt(payload["default_passage_interval"], "默认传代间隔", false, &zero)
		if err != nil {
			return data, err
		}
		if value == nil {
			value = &zero
		}
		data.DefaultPassageInterval = value
	}
	if !partial || hasKey(payload, "notes") {
		value, err := normalizeText(payload["notes"], 2000)
		if err != nil {
			return data, err
		}
		data.Notes = &value
	}
	// 标签是自由文本：不预设任何选项，用户填什么就是什么
	if !partial || hasKey(payload, "species") {
		value, err := normalizeText(payload["species"], 40)
		if err != nil {
			return data, err
		}
		data.Species = &value
	}
	// 建株时已有的累计 PD：只对原代细胞有意义
	if !partial || hasKey(payload, "origin_pd") {
		zero := 0.0
		value, err := normalizeNumber(payload["origin_pd"], "建株累计PD", false, &zero)
		if err != nil {
			return data, err
		}
		data.OriginPD = value
	}
	// 默认培养容器（盘 / 瓶），新建批次时带出来
	if !partial || hasKey(payload, "culture_container") {
		value, err := normalizeText(payload["culture_container"], 40)
		if err != nil {
			return data, err
		}
		data.CultureContainer = &value
	}
	return data, nil
}

// isPrimaryLine 判断细胞株是否为原代细胞。
// 只有原代细胞在建批次时才有「复苏前已累计的 PD」，其余一律从 0 起算。
func isPrimaryLine(line Row) bool {
	return rowString(line, "type") == "原代"
}

// batchInitialPD 计算新批次的初始 PD。
// 原代：取细胞株建株时登记的累计 PD（未登记按 0）；
// 非原代（永生化等）：复苏后一律从 0 开始，忽略任何传入的 initial_pd。
func batchInitialPD(line Row, requested *float64) float64 {
	if !isPrimaryLine(line) {
		return 0
	}
	if requested != nil && *requested > 0 {
		return roundTo(*requested, 2)
	}
	return roundTo(rowFloat(line, "origin_pd"), 2)
}

func listLines(ctx context.Context, q Querier, search string) ([]Row, error) {
	if strings.TrimSpace(search) != "" {
		like := "%" + strings.TrimSpace(search) + "%"
		return queryMaps(ctx, q, lineSummarySQL+" WHERE cl.name LIKE ? OR cl.notes LIKE ? ORDER BY cl.name", like, like)
	}
	return queryMaps(ctx, q, lineSummarySQL+" ORDER BY cl.name")
}

func getLineSummary(ctx context.Context, q Querier, lineID int64) (Row, error) {
	row, err := queryOne(ctx, q, lineSummarySQL+" WHERE cl.id = ?", lineID)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, notFoundError(fmt.Sprintf("细胞株不存在（id=%d）", lineID))
	}
	// 关联的进行中细胞实验（细胞株页上显示「进行中的实验」）
	row["active_experiments"] = []Row{}
	mapping, err := experimentsForCellLines(ctx, q, []int64{lineID})
	if err != nil {
		return nil, err
	}
	if items, ok := mapping[lineID]; ok && items != nil {
		row["active_experiments"] = items
	}
	return row, nil
}

func createLine(ctx context.Context, q Querier, payload map[string]any, username any) (Row, error) {
	data, err := cleanLinePayload(payload, false)
	if err != nil {
		return nil, err
	}
	existing, err := queryOne(ctx, q, `SELECT id FROM cell_lines WHERE name = ?`, *data.Name)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, conflictError(fmt.Sprintf("细胞株「%s」已存在", *data.Name))
	}
	revival := todayISO()
	if data.RevivalDate != nil {
		revival = *data.RevivalDate
	}
	interval := int64(0)
	if data.DefaultPassageInterval != nil {
		interval = *data.DefaultPassageInterval
	}
	notes := ""
	if data.Notes != nil {
		notes = *data.Notes
	}
	species := ""
	if data.Species != nil {
		species = *data.Species
	}
	// 非原代细胞没有「建株前累计 PD」，统一存 0，避免前后端口径不一致
	originPD := 0.0
	if *data.Type == "原代" && data.OriginPD != nil {
		originPD = roundTo(*data.OriginPD, 2)
	}
	container := ""
	if data.CultureContainer != nil {
		container = *data.CultureContainer
	}
	result, err := q.ExecContext(ctx,
		`INSERT INTO cell_lines (name, revival_date, type, default_passage_interval, notes, species, origin_pd, culture_container)
		 VALUES (?,?,?,?,?,?,?,?)`,
		*data.Name, revival, *data.Type, interval, notes, species, originPD, container)
	if err != nil {
		return nil, err
	}
	id, _ := result.LastInsertId()
	if err := audit(ctx, q, username, "create", "cell_line", id, map[string]any{
		"name": *data.Name, "type": *data.Type, "revival_date": revival,
		"default_passage_interval": interval, "notes": notes, "species": species,
		"origin_pd": originPD, "culture_container": container,
	}); err != nil {
		return nil, err
	}
	// with_batch / with_first_batch：建株的同时建好第一个批次
	// （批次 = 复苏到培养的那一批细胞，新登记的细胞株默认都应该有一个）
	if asBool(payload["with_batch"]) || asBool(payload["with_first_batch"]) {
		if _, err := createBatchForLine(ctx, q, id, payload, username); err != nil {
			return nil, err
		}
	}
	return getLineSummary(ctx, q, id)
}

func updateLine(ctx context.Context, q Querier, lineID int64, payload map[string]any, username any) (Row, error) {
	if _, err := getOr404(ctx, q, "cell_lines", lineID, "细胞株"); err != nil {
		return nil, err
	}
	data, err := cleanLinePayload(payload, true)
	if err != nil {
		return nil, err
	}
	assignments := []string{}
	args := []any{}
	if data.Name != nil {
		existing, err := queryOne(ctx, q, `SELECT id FROM cell_lines WHERE name = ? AND id <> ?`, *data.Name, lineID)
		if err != nil {
			return nil, err
		}
		if existing != nil {
			return nil, conflictError(fmt.Sprintf("细胞株名称「%s」已被占用", *data.Name))
		}
		assignments = append(assignments, "name = ?")
		args = append(args, *data.Name)
	}
	if data.Type != nil {
		assignments = append(assignments, "type = ?")
		args = append(args, *data.Type)
	}
	if data.RevivalDate != nil {
		assignments = append(assignments, "revival_date = ?")
		args = append(args, *data.RevivalDate)
	}
	if data.DefaultPassageInterval != nil {
		assignments = append(assignments, "default_passage_interval = ?")
		args = append(args, *data.DefaultPassageInterval)
	}
	if data.Notes != nil {
		assignments = append(assignments, "notes = ?")
		args = append(args, *data.Notes)
	}
	if data.Species != nil {
		assignments = append(assignments, "species = ?")
		args = append(args, *data.Species)
	}
	if data.OriginPD != nil {
		assignments = append(assignments, "origin_pd = ?")
		args = append(args, roundTo(*data.OriginPD, 2))
	}
	if data.CultureContainer != nil {
		assignments = append(assignments, "culture_container = ?")
		args = append(args, *data.CultureContainer)
	}
	if len(assignments) > 0 {
		args = append(args, lineID)
		if _, err := q.ExecContext(ctx,
			"UPDATE cell_lines SET "+strings.Join(assignments, ", ")+" WHERE id = ?", args...); err != nil {
			return nil, err
		}
		// 改类型会改变 PD 口径：改成非原代后，建株累计 PD 归零
		if data.Type != nil {
			if _, err := q.ExecContext(ctx,
				`UPDATE cell_lines SET origin_pd = 0 WHERE id = ? AND type <> '原代'`, lineID); err != nil {
				return nil, err
			}
		}
		if err := audit(ctx, q, username, "update", "cell_line", lineID, payload); err != nil {
			return nil, err
		}
	}
	return getLineSummary(ctx, q, lineID)
}

func deleteLine(ctx context.Context, q Querier, lineID int64, username any) (map[string]any, error) {
	if _, err := getOr404(ctx, q, "cell_lines", lineID, "细胞株"); err != nil {
		return nil, err
	}
	deleted := map[string]any{}
	if result, err := q.ExecContext(ctx, `DELETE FROM frozen_vials WHERE cell_line_id = ?`, lineID); err == nil {
		count, _ := result.RowsAffected()
		deleted["vials"] = count
	}
	if result, err := q.ExecContext(ctx,
		`DELETE FROM culture_records WHERE batch_id IN (SELECT id FROM culture_batches WHERE cell_line_id = ?)`,
		lineID); err == nil {
		count, _ := result.RowsAffected()
		deleted["records"] = count
	}
	if result, err := q.ExecContext(ctx, `DELETE FROM culture_batches WHERE cell_line_id = ?`, lineID); err == nil {
		count, _ := result.RowsAffected()
		deleted["batches"] = count
	}
	if result, err := q.ExecContext(ctx, `DELETE FROM cell_group_members WHERE cell_line_id = ?`, lineID); err == nil {
		count, _ := result.RowsAffected()
		deleted["group_links"] = count
	}
	if _, err := q.ExecContext(ctx, `DELETE FROM cell_lines WHERE id = ?`, lineID); err != nil {
		return nil, err
	}
	if err := audit(ctx, q, username, "delete", "cell_line", lineID, deleted); err != nil {
		return nil, err
	}
	return deleted, nil
}

func lineBatches(ctx context.Context, q Querier, lineID int64, includeEnded bool) ([]Row, error) {
	if _, err := getOr404(ctx, q, "cell_lines", lineID, "细胞株"); err != nil {
		return nil, err
	}
	sqlText := `SELECT cb.*,
	  (SELECT id FROM culture_records r WHERE r.batch_id = cb.id AND r.is_active = 1
	   ORDER BY r.date DESC, r.id DESC LIMIT 1) AS active_record_id,
	  (SELECT id FROM culture_records r WHERE r.batch_id = cb.id
	   ORDER BY r.date DESC, r.id DESC LIMIT 1) AS latest_record_id,
	  (SELECT COUNT(*) FROM culture_records r WHERE r.batch_id = cb.id) AS records_count
	FROM culture_batches cb WHERE cb.cell_line_id = ?`
	args := []any{lineID}
	if !includeEnded {
		sqlText += " AND cb.is_active = 1"
	}
	sqlText += " ORDER BY cb.is_active DESC, COALESCE(cb.revival_date, '') DESC, cb.id DESC"
	batches, err := queryMaps(ctx, q, sqlText, args...)
	if err != nil {
		return nil, err
	}
	for _, batch := range batches {
		recordID := rowInt(batch, "active_record_id")
		if recordID == 0 {
			recordID = rowInt(batch, "latest_record_id")
		}
		batch["current_record"] = nil
		if recordID != 0 {
			record, err := queryOne(ctx, q, `SELECT * FROM culture_records WHERE id = ?`, recordID)
			if err != nil {
				return nil, err
			}
			batch["current_record"] = record
		}
		batch["is_active"] = rowInt(batch, "is_active")
	}
	return batches, nil
}

func lineVials(ctx context.Context, q Querier, lineID int64) ([]Row, error) {
	if _, err := getOr404(ctx, q, "cell_lines", lineID, "细胞株"); err != nil {
		return nil, err
	}
	return queryMaps(ctx, q,
		`SELECT * FROM frozen_vials WHERE cell_line_id = ?
		 ORDER BY COALESCE(freeze_date, '') DESC, location`, lineID)
}

// assignSpecies 批量给细胞株打标签。
// onlyUnset 为真时只处理还没打标签的细胞株，不会覆盖已单独设置的值。
func assignSpecies(ctx context.Context, q Querier, species string, lineIDs []int64,
	onlyUnset bool, username any) (map[string]any, error) {
	value := strings.TrimSpace(species)
	if value == "" {
		return nil, validationError("标签不能为空")
	}

	sql := `SELECT id, name FROM cell_lines WHERE 1 = 1`
	args := []any{}
	if len(lineIDs) > 0 {
		placeholders := make([]string, len(lineIDs))
		for i, id := range lineIDs {
			placeholders[i] = "?"
			args = append(args, id)
		}
		sql += " AND id IN (" + strings.Join(placeholders, ",") + ")"
	}
	if onlyUnset {
		sql += " AND (species IS NULL OR TRIM(species) = '')"
	}
	sql += " ORDER BY id"

	rows, err := queryMaps(ctx, q, sql, args...)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		lineID := rowInt(row, "id")
		if _, err := q.ExecContext(ctx, `UPDATE cell_lines SET species = ? WHERE id = ?`, value, lineID); err != nil {
			return nil, err
		}
		names = append(names, rowString(row, "name"))
	}
	if err := audit(ctx, q, username, "assign_species", "cell_line", nil, map[string]any{
		"species": value, "updated": len(rows), "only_unset": onlyUnset,
	}); err != nil {
		return nil, err
	}
	return map[string]any{"species": value, "updated": len(rows), "names": names}, nil
}

func hasKey(payload map[string]any, key string) bool {
	_, ok := payload[key]
	return ok
}

func requireNonEmpty(value any, field string) (string, error) {
	text := strings.TrimSpace(asString(value))
	if text == "" {
		return "", validationError(field + "不能为空")
	}
	return text, nil
}

// createBatchForLine 为已有细胞株单独新建一个批次。
// 请求体里的细胞株信息（类型 / 建株累计 PD）以库里的为准，
// 只从 payload 里取批次自身的字段，避免前后端两份状态打架。
func createBatchForLine(ctx context.Context, q Querier, lineID int64, payload map[string]any, username any) (Row, error) {
	entry := copyMap(payload)
	for _, key := range []string{
		"with_batch", "with_first_batch", "initial_pd", "origin_pd",
		"culture_container", "type", "species", "default_passage_interval", "name",
	} {
		delete(entry, key)
	}
	// 建株时填的默认培养容器，顺延成第一个批次的容器
	if asString(entry["container"]) == "" {
		if container := asString(payload["culture_container"]); container != "" {
			entry["container"] = container
		}
	}
	entry["cell_line_id"] = lineID
	return createBatch(ctx, q, entry, username)
}

// createLinesBulk 一次登记多条细胞株，每条同时建好第一个批次；
// 两条及以上时按组自动创建一个细胞组，方便直接在「按细胞组查看」里对比。
func createLinesBulk(ctx context.Context, q Querier, payload map[string]any, username any) (map[string]any, error) {
	raw, ok := payload["lines"]
	if !ok || raw == nil {
		return nil, validationError("请至少填写一条细胞株")
	}
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil, validationError("请至少填写一条细胞株")
	}
	if len(items) > maxBulkLines {
		return nil, validationError(fmt.Sprintf("一次最多登记 %d 条细胞株", maxBulkLines))
	}

	defaults := payload["defaults"]
	if defaults == nil {
		defaults = map[string]any{}
	}
	defaultMap, ok := defaults.(map[string]any)
	if !ok {
		return nil, validationError("公共设置格式不正确")
	}

	// 先整体校验，再整体写入：任何一条不合法都不落库，避免留下半成品
	seen := map[string]bool{}
	created := []map[string]any{}
	lineIDs := []int64{}
	for index, item := range items {
		entry, ok := item.(map[string]any)
		if !ok {
			return nil, validationError(fmt.Sprintf("第 %d 条数据格式不正确", index+1))
		}
		merged := copyMap(defaultMap)
		for key, value := range entry {
			merged[key] = value
		}
		name, err := requireNonEmpty(merged["name"], fmt.Sprintf("第 %d 条细胞株名称", index+1))
		if err != nil {
			return nil, err
		}
		if seen[name] {
			return nil, validationError(fmt.Sprintf("细胞株「%s」在本批里重复出现", name))
		}
		seen[name] = true
		// 批量登记时每条都配一个批次，批次字段跟着这一条一起走
		merged["with_first_batch"] = true
		line, err := createLine(ctx, q, merged, username)
		if err != nil {
			return nil, fmt.Errorf("第 %d 条「%s」：%w", index+1, name, err)
		}
		lineID := rowInt(line, "id")
		lineIDs = append(lineIDs, lineID)
		created = append(created, map[string]any{
			"cell_line_id":   lineID,
			"name":           rowString(line, "name"),
			"type":           rowString(line, "type"),
			"origin_pd":      rowFloat(line, "origin_pd"),
			"active_batches": rowInt(line, "active_batch_count"),
		})
	}

	// 一条不建组，两条及以上按组创建
	var group Row
	groupCreated := false
	if len(lineIDs) >= 2 {
		groupName, err := bulkGroupName(payload["group_name"], created)
		if err != nil {
			return nil, err
		}
		// createGroup 按 []any 解析成员，这里统一转一次
		memberIDs := make([]any, len(lineIDs))
		for i, id := range lineIDs {
			memberIDs[i] = id
		}
		groupPayload := map[string]any{
			"group_name":    groupName,
			"cell_line_ids": memberIDs,
		}
		if notes, err := normalizeText(payload["group_notes"], 2000); err != nil {
			return nil, err
		} else if notes != "" {
			groupPayload["notes"] = notes
		}
		group, err = createGroup(ctx, q, groupPayload, username)
		if err != nil {
			return nil, err
		}
		groupCreated = true
	}

	if err := audit(ctx, q, username, "create_bulk", "cell_line", nil, map[string]any{
		"created": len(created), "group_created": groupCreated,
	}); err != nil {
		return nil, err
	}
	result := map[string]any{
		"created":       created,
		"count":         len(created),
		"group":         nil,
		"group_created": groupCreated,
	}
	if groupCreated {
		result["group"] = map[string]any{
			"id":           rowInt(group, "id"),
			"group_name":   rowString(group, "group_name"),
			"member_count": rowInt(group, "member_count"),
		}
	}
	return result, nil
}

// bulkGroupName 决定自动创建的细胞组叫什么：
// 用户填了就用用户填的；没填就用日期生成「新建细胞组 YYYY-MM-DD」，
// 成员不多时把名字带上，一眼能看出是哪一批细胞。
func bulkGroupName(raw any, created []map[string]any) (string, error) {
	name, err := normalizeText(raw, 60)
	if err != nil {
		return "", err
	}
	if name != "" {
		return name, nil
	}
	name = "新建细胞组 " + todayISO()
	if len(created) > 3 {
		return name, nil
	}
	names := make([]string, 0, len(created))
	for _, item := range created {
		names = append(names, asString(item["name"]))
	}
	if detailed := fmt.Sprintf("%s（%s）", name, strings.Join(names, "、")); len([]rune(detailed)) <= 120 {
		return detailed, nil
	}
	return name, nil
}
