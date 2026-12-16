package app

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// 培养实验的写入与排程。
// 排程规则（关键）：检查点时间 = 实验起点 + 轮次 × 间隔。
// 实验起点是「第一次勾选完成时填的实际完成时间」，之后固定不变；
// 某次提前或延后完成只影响这一次的记录，不会让后续检查点漂移。

// storedInterval 界面提交的间隔 → 落库写法：整 24 小时优先存 d，整小时存 h，带零头存 m
func storedInterval(payload map[string]any, prefix string) (int64, string, error) {
	rawValue := payload[prefix+"interval_value"]
	if rawValue == nil {
		rawValue = payload["interval_value"]
	}
	if rawValue == nil {
		rawValue = float64(24)
	}
	rawUnit := asString(payload[prefix+"interval_unit"])
	if rawUnit == "" {
		rawUnit = asString(payload["interval_unit"])
	}
	if rawUnit == "" {
		rawUnit = intervalUnitHour
	}
	if _, ok := intervalUnitLabels[rawUnit]; !ok {
		return 0, "", validationError("间隔单位必须是 h（小时）/ d（天）/ m（分钟）")
	}
	minutes, err := intervalMinutes(rawValue, rawUnit, "间隔")
	if err != nil {
		return 0, "", err
	}
	if minutes%1440 == 0 {
		return minutes / 1440, intervalUnitDay, nil
	}
	if minutes%60 == 0 {
		return minutes / 60, intervalUnitHour, nil
	}
	return minutes, intervalUnitMinute, nil
}

func intervalToMinutes(value any, unit string) (int64, error) {
	if _, ok := intervalUnitLabels[unit]; !ok {
		unit = intervalUnitHour
	}
	return intervalMinutes(value, unit, "间隔")
}

// currentIntervalMinutes 当前生效间隔：最近一次「自定义间隔」加点的设置优先
func currentIntervalMinutes(ctx context.Context, q Querier, experiment Row) (int64, error) {
	row, err := queryOne(ctx, q,
		`SELECT interval_value, interval_unit FROM experiment_checkpoints
		 WHERE experiment_id = ? AND interval_value IS NOT NULL AND interval_unit IS NOT NULL
		 ORDER BY seq DESC, id DESC LIMIT 1`, rowInt(experiment, "id"))
	if err != nil {
		return 0, err
	}
	if row != nil && rowInt(row, "interval_value") != 0 {
		return intervalToMinutes(row["interval_value"], rowString(row, "interval_unit"))
	}
	value := experiment["interval_value"]
	if asString(value) == "" {
		value = float64(24)
	}
	unit := rowString(experiment, "interval_unit")
	if unit == "" {
		unit = intervalUnitHour
	}
	return intervalToMinutes(value, unit)
}

func nextSeq(ctx context.Context, q Querier, experimentID int64) (int64, error) {
	row, err := queryOne(ctx, q,
		`SELECT MAX(seq) AS max_seq FROM experiment_checkpoints WHERE experiment_id = ?`, experimentID)
	if err != nil {
		return 0, err
	}
	return rowInt(row, "max_seq") + 1, nil
}

// insertCheckpoint 插入一个检查点，返回新 id
func insertCheckpoint(ctx context.Context, q Querier, experimentID int64, due time.Time,
	kind string, intervalValue any, intervalUnit any, notes string, roundNo any) (int64, error) {
	seq, err := nextSeq(ctx, q, experimentID)
	if err != nil {
		return 0, err
	}
	if kind == "" {
		kind = checkKindDefault
	}
	result, err := q.ExecContext(ctx,
		`INSERT INTO experiment_checkpoints
		 (experiment_id, seq, due_at, due_date, due_clock, kind, done, interval_value,
		  interval_unit, notes, round_no)
		 VALUES (?,?,?,?,?,?,0,?,?,?,?)`,
		experimentID, seq, formatDateTime(due), due.Format("2006-01-02"), due.Format("15:04"),
		kind, intervalValue, intervalUnit, notes, roundNo)
	if err != nil {
		return 0, err
	}
	id, _ := result.LastInsertId()
	return id, nil
}

// experimentStart 实验起点：第一次勾选完成时填的实际完成时间；没有则用实验记录的 started_at
func experimentStart(ctx context.Context, q Querier, experimentID int64, experiment Row) *time.Time {
	firstDone, err := queryOne(ctx, q,
		`SELECT done_at FROM experiment_checkpoints WHERE experiment_id = ? AND done = 1
		 AND done_at IS NOT NULL ORDER BY seq ASC, id ASC LIMIT 1`, experimentID)
	if err == nil && firstDone != nil {
		if parsed, parseErr := parseDateTime(firstDone["done_at"], "完成时间"); parseErr == nil {
			return &parsed
		}
	}
	if experiment == nil {
		row, rowErr := queryOne(ctx, q, `SELECT * FROM culture_experiments WHERE id = ?`, experimentID)
		if rowErr != nil {
			return nil
		}
		experiment = row
	}
	if started := rowString(experiment, "started_at"); started != "" {
		if parsed, parseErr := parseDateTime(started, "开始时间"); parseErr == nil {
			return &parsed
		}
	}
	return nil
}

// ensureSchedule 保证实验一直有「下一个检查点」，并顺带铺出后续几个。
//
//   - 进行中：始终保留至少 1 个未完成时间点，并预铺下一个
//   - 已暂停：只保证「还有 1 个未完成时间点」，勾完后不再自动往后加
//   - 已完成/已终止：清掉多余的未来时间点，不再提醒
//
// 返回本次新建的检查点数量。
func ensureSchedule(ctx context.Context, q Querier, experimentID int64, lookahead int) (int, error) {
	experiment, err := queryOne(ctx, q, `SELECT * FROM culture_experiments WHERE id = ?`, experimentID)
	if err != nil {
		return 0, err
	}
	if experiment == nil {
		return 0, nil
	}
	status := rowString(experiment, "status")
	if status == "" {
		status = "active"
	}
	if status == "done" || status == "aborted" {
		if err := trimFuture(ctx, q, experimentID, doneKeepFuture); err != nil {
			return 0, err
		}
		return 0, nil
	}
	if status == "paused" {
		// 暂停后不再往后推进：勾完最后一个就停住
		return 0, nil
	}

	start := experimentStart(ctx, q, experimentID, experiment)
	if start == nil {
		return 0, nil
	}

	target := lookahead
	if target < 0 {
		target = lookaheadCount
	}
	// target 表示「至少保留几个待办」：当前已有的待办数 + 预铺
	if target < 1 {
		target = 1
	}
	target = target + 1
	minutes, err := currentIntervalMinutes(ctx, q, experiment)
	if err != nil {
		return 0, err
	}
	horizon := nowMinute().AddDate(0, 0, horizonDays)

	// 已排到的最大轮次（手动加点不参与循环，用 round_no 判断）
	roundRow, err := queryOne(ctx, q,
		`SELECT MAX(round_no) AS max_round FROM experiment_checkpoints
		 WHERE experiment_id = ? AND round_no IS NOT NULL`, experimentID)
	if err != nil {
		return 0, err
	}
	maxRound := rowInt(roundRow, "max_round")

	// 未完成的自动点数量：够 target 个就不再铺
	pendingRow, err := queryOne(ctx, q,
		`SELECT COUNT(*) AS total FROM experiment_checkpoints WHERE experiment_id = ? AND done = 0
		 AND kind IN ('schedule', 'custom', 'followup')`, experimentID)
	if err != nil {
		return 0, err
	}
	pendingAuto := rowInt(pendingRow, "total")

	created := 0
	nextRound := maxRound + 1
	for pendingAuto < int64(target) {
		due := start.Add(time.Duration(minutes*nextRound) * time.Minute)
		if due.After(horizon) {
			break
		}
		if _, err := insertCheckpoint(ctx, q, experimentID, due, "schedule", nil, nil, "", nextRound); err != nil {
			return 0, err
		}
		created++
		pendingAuto++
		nextRound++
	}
	if created > 0 {
		if _, err := q.ExecContext(ctx,
			`UPDATE culture_experiments SET updated_at = ? WHERE id = ?`, formatDateTime(nowMinute()), experimentID); err != nil {
			return 0, err
		}
	}
	return created, nil
}

// trimFuture 实验结束后清掉多余的未来检查点（已完成/已终止的不再提醒）
func trimFuture(ctx context.Context, q Querier, experimentID int64, keep int) error {
	rows, err := queryMaps(ctx, q,
		`SELECT id, due_at FROM experiment_checkpoints WHERE experiment_id = ? AND done = 0
		 ORDER BY due_at ASC, seq ASC`, experimentID)
	if err != nil {
		return err
	}
	nowText := formatDateTime(nowMinute())
	future := []Row{}
	for _, item := range rows {
		if rowString(item, "due_at") > nowText {
			future = append(future, item)
		}
	}
	for index, item := range future {
		if index < keep {
			continue
		}
		if _, err := q.ExecContext(ctx,
			`DELETE FROM experiment_checkpoints WHERE id = ?`, rowInt(item, "id")); err != nil {
			return err
		}
	}
	return nil
}

// normalizeIDList 把界面传来的 id 数组清洗成去重后的整数列表，并校验目标记录存在
func normalizeIDList(ctx context.Context, q Querier, values any, table, label, idKey string) ([]int64, error) {
	if values == nil || asString(values) == "" {
		return []int64{}, nil
	}
	items, ok := values.([]any)
	if !ok {
		items = []any{values}
	}
	cleaned := []int64{}
	seen := map[int64]bool{}
	for _, value := range items {
		raw := value
		if object, isMap := value.(map[string]any); isMap {
			if v, exists := object["id"]; exists {
				raw = v
			} else {
				raw = object[idKey]
			}
		}
		id, ok := asInt(raw)
		if !ok {
			continue
		}
		if !seen[id] {
			seen[id] = true
			cleaned = append(cleaned, id)
		}
	}
	if len(cleaned) > 0 {
		args := make([]any, len(cleaned))
		for i, id := range cleaned {
			args[i] = id
		}
		found, err := queryMaps(ctx, q,
			`SELECT id FROM "`+table+`" WHERE id IN (`+placeholders(len(cleaned))+`)`, args...)
		if err != nil {
			return nil, err
		}
		foundSet := map[int64]bool{}
		for _, row := range found {
			foundSet[rowInt(row, "id")] = true
		}
		missing := []int64{}
		for _, id := range cleaned {
			if !foundSet[id] {
				missing = append(missing, id)
			}
		}
		if len(missing) > 0 {
			return nil, validationError(fmt.Sprintf("选择的%s不存在：%v", label, missing))
		}
	}
	return cleaned, nil
}

// syncRelations 同步实验的关联细胞株与细胞组
func syncRelations(ctx context.Context, q Querier, experimentID int64, payload map[string]any) error {
	if hasKey(payload, "cell_line_ids") || hasKey(payload, "cell_line_id") {
		var lineIDs []int64
		var err error
		if hasKey(payload, "cell_line_ids") {
			lineIDs, err = normalizeIDList(ctx, q, payload["cell_line_ids"], "cell_lines", "细胞株", "cell_line_id")
		} else {
			raw := payload["cell_line_id"]
			values := []any{}
			if asString(raw) != "" && asString(raw) != "0" {
				values = append(values, raw)
			}
			lineIDs, err = normalizeIDList(ctx, q, values, "cell_lines", "细胞株", "cell_line_id")
		}
		if err != nil {
			return err
		}
		if _, err := q.ExecContext(ctx, `DELETE FROM experiment_lines WHERE experiment_id = ?`, experimentID); err != nil {
			return err
		}
		for index, lineID := range lineIDs {
			if _, err := q.ExecContext(ctx,
				`INSERT INTO experiment_lines (experiment_id, cell_line_id, sort_order) VALUES (?,?,?)`,
				experimentID, lineID, index+1); err != nil {
				return err
			}
		}
		// 保留旧列，方便老版本程序读取第一条细胞株
		var firstLine any
		if len(lineIDs) > 0 {
			firstLine = lineIDs[0]
		}
		if _, err := q.ExecContext(ctx,
			`UPDATE culture_experiments SET cell_line_id = ? WHERE id = ?`, firstLine, experimentID); err != nil {
			return err
		}
	}

	if hasKey(payload, "group_ids") {
		groupIDs, err := normalizeIDList(ctx, q, payload["group_ids"], "cell_groups", "细胞组", "group_id")
		if err != nil {
			return err
		}
		if _, err := q.ExecContext(ctx, `DELETE FROM experiment_groups WHERE experiment_id = ?`, experimentID); err != nil {
			return err
		}
		for _, groupID := range groupIDs {
			if _, err := q.ExecContext(ctx,
				`INSERT INTO experiment_groups (experiment_id, group_id) VALUES (?,?)`,
				experimentID, groupID); err != nil {
				return err
			}
		}
	}
	return nil
}

func createExperiment(ctx context.Context, q Querier, payload map[string]any, username any) (Row, error) {
	name, err := normalizeText(payload["name"], 120)
	if err != nil {
		return nil, err
	}
	if name == "" {
		return nil, validationError("实验名不能为空")
	}
	notes, err := normalizeText(payload["notes"], 4000)
	if err != nil {
		return nil, err
	}
	extraNotes, err := normalizeText(payload["extra_notes"], 4000)
	if err != nil {
		return nil, err
	}
	intervalValue, intervalUnit, err := storedInterval(payload, "")
	if err != nil {
		return nil, err
	}
	// 创建时勾选「搁置」：先不排期，不生成任何检查点，之后挪进日程再开始计时
	shelved := asBool(payload["shelved"])

	var startedAt *time.Time
	if asString(payload["started_at"]) != "" {
		parsed, parseErr := parseDateTime(payload["started_at"], "实验时间")
		if parseErr != nil {
			return nil, parseErr
		}
		startedAt = &parsed
	}
	nowText := formatDateTime(nowMinute())

	if shelved {
		// 搁置的实验本来就没有时间：started_at 留空，等移入日程时再锚定
		var startedText any
		if startedAt != nil {
			startedText = formatDateTime(*startedAt)
		}
		result, err := q.ExecContext(ctx,
			`INSERT INTO culture_experiments
			 (name, notes, started_at, interval_unit, interval_value, extra_notes,
			  status, created_at, updated_at, shelved, shelved_at)
			 VALUES (?,?,?,?,?,?,'active',?,?,1,?)`,
			name, notes, startedText, intervalUnit, intervalValue, extraNotes, nowText, nowText, nowText)
		if err != nil {
			return nil, err
		}
		experimentID, _ := result.LastInsertId()
		if err := syncRelations(ctx, q, experimentID, payload); err != nil {
			return nil, err
		}
		if err := audit(ctx, q, username, "create_shelved", "experiment", experimentID, map[string]any{
			"name": name, "interval": fmt.Sprintf("%d%s", intervalValue, intervalUnit),
		}); err != nil {
			return nil, err
		}
		return getExperiment(ctx, q, experimentID)
	}

	// 非搁置实验必须有开始时间：没传就按当前时刻算
	if startedAt == nil {
		now := nowMinute()
		startedAt = &now
	}
	minutes, err := intervalToMinutes(intervalValue, intervalUnit)
	if err != nil {
		return nil, err
	}
	firstDue := startedAt.Add(time.Duration(minutes) * time.Minute)

	result, err := q.ExecContext(ctx,
		`INSERT INTO culture_experiments
		 (name, notes, started_at, interval_unit, interval_value, extra_notes,
		  status, created_at, updated_at) VALUES (?,?,?,?,?,?,'active',?,?)`,
		name, notes, formatDateTime(*startedAt), intervalUnit, intervalValue, extraNotes, nowText, nowText)
	if err != nil {
		return nil, err
	}
	experimentID, _ := result.LastInsertId()
	if err := syncRelations(ctx, q, experimentID, payload); err != nil {
		return nil, err
	}
	// 第一个检查点 = 起点 + 1 × 间隔，标记为第 1 轮
	if _, err := insertCheckpoint(ctx, q, experimentID, firstDue, "schedule", nil, nil, "", int64(1)); err != nil {
		return nil, err
	}
	if _, err := ensureSchedule(ctx, q, experimentID, -1); err != nil {
		return nil, err
	}
	if err := audit(ctx, q, username, "create", "experiment", experimentID, map[string]any{
		"name": name, "interval": fmt.Sprintf("%d%s", intervalValue, intervalUnit),
		"started_at": formatDateTime(*startedAt), "first_due_at": formatDateTime(firstDue),
	}); err != nil {
		return nil, err
	}
	return getExperiment(ctx, q, experimentID)
}

func updateExperiment(ctx context.Context, q Querier, experimentID int64, payload map[string]any, username any) (Row, error) {
	experiment, err := getExperimentRow(ctx, q, experimentID)
	if err != nil {
		return nil, err
	}
	assignments := []string{}
	args := []any{}
	fields := []string{}
	intervalChanged := false

	if hasKey(payload, "name") {
		name, err := normalizeText(payload["name"], 120)
		if err != nil {
			return nil, err
		}
		if name == "" {
			return nil, validationError("实验名不能为空")
		}
		assignments = append(assignments, "name = ?")
		args = append(args, name)
		fields = append(fields, "name")
	}
	if hasKey(payload, "notes") {
		notes, err := normalizeText(payload["notes"], 4000)
		if err != nil {
			return nil, err
		}
		assignments = append(assignments, "notes = ?")
		args = append(args, notes)
		fields = append(fields, "notes")
	}
	if hasKey(payload, "extra_notes") {
		extra, err := normalizeText(payload["extra_notes"], 4000)
		if err != nil {
			return nil, err
		}
		assignments = append(assignments, "extra_notes = ?")
		args = append(args, extra)
		fields = append(fields, "extra_notes")
	}
	if hasKey(payload, "started_at") && asString(payload["started_at"]) != "" {
		parsed, err := parseDateTime(payload["started_at"], "实验时间")
		if err != nil {
			return nil, err
		}
		assignments = append(assignments, "started_at = ?")
		args = append(args, formatDateTime(parsed))
		fields = append(fields, "started_at")
	}
	if hasKey(payload, "interval_value") || hasKey(payload, "interval_unit") {
		// 未传的字段沿用库里的值，再统一换算成落库写法
		merge := map[string]any{}
		if hasKey(payload, "interval_value") {
			merge["interval_value"] = payload["interval_value"]
		} else {
			merge["interval_value"] = experiment["interval_value"]
		}
		if hasKey(payload, "interval_unit") {
			merge["interval_unit"] = payload["interval_unit"]
		} else {
			merge["interval_unit"] = experiment["interval_unit"]
		}
		value, unit, err := storedInterval(merge, "")
		if err != nil {
			return nil, err
		}
		newMinutes, err := intervalToMinutes(value, unit)
		if err != nil {
			return nil, err
		}
		oldMinutes, err := intervalToMinutes(experiment["interval_value"], rowString(experiment, "interval_unit"))
		if err != nil {
			return nil, err
		}
		if newMinutes != oldMinutes {
			assignments = append(assignments, "interval_value = ?", "interval_unit = ?")
			args = append(args, value, unit)
			fields = append(fields, "interval_value", "interval_unit")
			intervalChanged = true
		}
	}
	if hasKey(payload, "status") {
		status := asString(payload["status"])
		if _, ok := experimentStatusLabels[status]; !ok {
			return nil, validationError("实验状态必须是 进行中/已暂停/已完成/已终止 之一")
		}
		assignments = append(assignments, "status = ?")
		args = append(args, status)
		fields = append(fields, "status")
		if status == "done" || status == "aborted" {
			assignments = append(assignments, "ended_at = ?", "end_reason = ?")
			args = append(args, formatDateTime(nowMinute()), nullableText(asString(payload["end_reason"])))
			fields = append(fields, "ended_at", "end_reason")
		} else {
			assignments = append(assignments, "ended_at = ?", "end_reason = ?")
			args = append(args, nil, nil)
			fields = append(fields, "ended_at", "end_reason")
		}
	}

	if len(assignments) > 0 {
		assignments = append(assignments, "updated_at = ?")
		args = append(args, formatDateTime(nowMinute()), experimentID)
		if _, err := q.ExecContext(ctx,
			"UPDATE culture_experiments SET "+strings.Join(assignments, ", ")+" WHERE id = ?", args...); err != nil {
			return nil, err
		}
		if err := audit(ctx, q, username, "update", "experiment", experimentID, map[string]any{
			"fields": fields,
		}); err != nil {
			return nil, err
		}
	}

	if hasKey(payload, "cell_line_ids") || hasKey(payload, "cell_line_id") || hasKey(payload, "group_ids") {
		if err := syncRelations(ctx, q, experimentID, payload); err != nil {
			return nil, err
		}
	}

	if intervalChanged {
		if _, err := rescheduleFuture(ctx, q, experimentID); err != nil {
			return nil, err
		}
		// 只有改了间隔才需要补点；单纯改名字/备注不应该动日程
		if _, err := ensureSchedule(ctx, q, experimentID, -1); err != nil {
			return nil, err
		}
	}
	return getExperiment(ctx, q, experimentID)
}

// finishExperiment 结束实验：标记为已完成/已终止，并清掉剩余的待检查时间点。
// 已勾选的检查记录全部保留，只是不再提醒。
//
// 结束时间：前端不传（或传空）时按当前时间；传了就按传的来，
// 方便事后补记「其实昨天就做完了」。
func finishExperiment(ctx context.Context, q Querier, experimentID int64, payload map[string]any, username any) (Row, error) {
	experiment, err := getExperimentRow(ctx, q, experimentID)
	if err != nil {
		return nil, err
	}
	status := asString(payload["status"])
	if status != "done" && status != "aborted" {
		status = "done"
	}
	reason, err := normalizeText(payload["end_reason"], 200)
	if err != nil {
		return nil, err
	}
	endedAt := nowMinute()
	if text := strings.TrimSpace(asString(payload["ended_at"])); text != "" {
		parsed, parseErr := parseDateTime(text, "结束时间")
		if parseErr != nil {
			return nil, parseErr
		}
		endedAt = parsed
	}
	if started := experimentStartTime(experiment); started != nil && endedAt.Before(*started) {
		return nil, validationError("结束时间不能早于实验开始时间（" + formatDateTime(*started) + "）")
	}
	nowText := formatDateTime(nowMinute())
	if _, err := q.ExecContext(ctx,
		`UPDATE culture_experiments SET status = ?, ended_at = ?, end_reason = ?, updated_at = ? WHERE id = ?`,
		status, formatDateTime(endedAt), nullableText(reason), nowText, experimentID); err != nil {
		return nil, err
	}
	// 清掉所有未完成的检查点（含已逾期的），避免留下永久逾期
	countRow, err := queryOne(ctx, q,
		`SELECT COUNT(*) AS total FROM experiment_checkpoints WHERE experiment_id = ? AND done = 0`, experimentID)
	if err != nil {
		return nil, err
	}
	removed := rowInt(countRow, "total")
	if _, err := q.ExecContext(ctx,
		`DELETE FROM experiment_checkpoints WHERE experiment_id = ? AND done = 0`, experimentID); err != nil {
		return nil, err
	}
	if err := audit(ctx, q, username, "finish", "experiment", experimentID, map[string]any{
		"name": rowString(experiment, "name"), "status": status, "reason": reason, "removed": removed,
	}); err != nil {
		return nil, err
	}
	result, err := getExperiment(ctx, q, experimentID)
	if err != nil {
		return nil, err
	}
	result["removed_checkpoints"] = removed
	return result, nil
}

// postponeCheckpoint 把某个检查时间点往后推（默认 1 天）。只移动这一个点，不改循环间隔。
func postponeCheckpoint(ctx context.Context, q Querier, experimentID, checkpointID int64, payload map[string]any, username any) (Row, error) {
	checkpoint, err := getCheckpointRow(ctx, q, checkpointID)
	if err != nil {
		return nil, err
	}
	if rowInt(checkpoint, "experiment_id") != experimentID {
		return nil, validationError("该检查点不属于这个实验")
	}
	if rowBool(checkpoint, "done") {
		return nil, conflictError("已完成的检查不能推迟，请先撤销勾选")
	}
	days := int64(1)
	if value, ok := payload["days"]; ok && value != nil {
		parsed, ok := asInt(value)
		if !ok {
			return nil, validationError("推迟天数必须是整数")
		}
		days = parsed
	}
	if days == 0 {
		return nil, validationError("推迟天数不能为 0")
	}
	if days > 90 || days < -90 {
		return nil, validationError("一次最多推迟 90 天")
	}
	due, err := parseDateTime(checkpoint["due_at"], "检查时间")
	if err != nil {
		return nil, err
	}
	due = due.AddDate(0, 0, int(days))
	if _, err := q.ExecContext(ctx,
		`UPDATE experiment_checkpoints SET due_at = ?, due_date = ?, due_clock = ? WHERE id = ?`,
		formatDateTime(due), due.Format("2006-01-02"), due.Format("15:04"), checkpointID); err != nil {
		return nil, err
	}
	if _, err := q.ExecContext(ctx,
		`UPDATE culture_experiments SET updated_at = ? WHERE id = ?`, formatDateTime(nowMinute()), experimentID); err != nil {
		return nil, err
	}
	if err := audit(ctx, q, username, "postpone", "experiment_check", checkpointID, map[string]any{
		"experiment_id": experimentID, "days": days, "new_due": formatDateTime(due),
	}); err != nil {
		return nil, err
	}
	result, err := getExperiment(ctx, q, experimentID)
	if err != nil {
		return nil, err
	}
	result["postponed_to"] = formatDateTime(due)
	return result, nil
}

// rescheduleFuture 改了间隔后，按新间隔重新铺所有未完成的自动检查点。
// 规则：检查点时间 = 实验起点 + 轮次 × 新间隔。已完成的历史记录、手动加的点都不动。
func rescheduleFuture(ctx context.Context, q Querier, experimentID int64) (int, error) {
	experiment, err := queryOne(ctx, q, `SELECT * FROM culture_experiments WHERE id = ?`, experimentID)
	if err != nil {
		return 0, err
	}
	start := experimentStart(ctx, q, experimentID, experiment)
	if start == nil {
		return 0, nil
	}
	minutes, err := intervalToMinutes(experiment["interval_value"], rowString(experiment, "interval_unit"))
	if err != nil {
		return 0, err
	}
	// 已完成的自动点里最大的轮次，后续从这里接着排
	roundRow, err := queryOne(ctx, q,
		`SELECT MAX(round_no) AS max_round FROM experiment_checkpoints
		 WHERE experiment_id = ? AND done = 1 AND round_no IS NOT NULL`, experimentID)
	if err != nil {
		return 0, err
	}
	nextRound := rowInt(roundRow, "max_round") + 1

	pending, err := queryMaps(ctx, q,
		`SELECT * FROM experiment_checkpoints WHERE experiment_id = ? AND done = 0
		 AND kind IN ('schedule', 'custom', 'followup') ORDER BY seq ASC, id ASC`, experimentID)
	if err != nil {
		return 0, err
	}
	updated := 0
	for _, item := range pending {
		due := start.Add(time.Duration(minutes*nextRound) * time.Minute)
		if _, err := q.ExecContext(ctx,
			`UPDATE experiment_checkpoints SET due_at = ?, due_date = ?, due_clock = ?, round_no = ?
			 WHERE id = ?`,
			formatDateTime(due), due.Format("2006-01-02"), due.Format("15:04"),
			nextRound, rowInt(item, "id")); err != nil {
			return 0, err
		}
		nextRound++
		updated++
	}
	return updated, nil
}

func deleteExperiment(ctx context.Context, q Querier, experimentID int64, username any) (map[string]any, error) {
	experiment, err := getExperimentRow(ctx, q, experimentID)
	if err != nil {
		return nil, err
	}
	for _, statement := range []string{
		`DELETE FROM experiment_checkpoints WHERE experiment_id = ?`,
		`DELETE FROM experiment_lines WHERE experiment_id = ?`,
		`DELETE FROM experiment_groups WHERE experiment_id = ?`,
	} {
		if _, err := q.ExecContext(ctx, statement, experimentID); err != nil {
			return nil, err
		}
	}
	if _, err := q.ExecContext(ctx, `DELETE FROM culture_experiments WHERE id = ?`, experimentID); err != nil {
		return nil, err
	}
	if err := audit(ctx, q, username, "delete", "experiment", experimentID, map[string]any{
		"name": rowString(experiment, "name"),
	}); err != nil {
		return nil, err
	}
	return map[string]any{"deleted": experimentID}, nil
}

// completeCheckpoint 勾选检查完成：可选填细胞状况/观察记录，然后自动推进到下一个时间点。
func completeCheckpoint(ctx context.Context, q Querier, experimentID int64, payload map[string]any, username any) (Row, error) {
	experiment, err := getExperimentRow(ctx, q, experimentID)
	if err != nil {
		return nil, err
	}
	checkpointID := int64(0)
	if value, ok := payload["checkpoint_id"]; ok {
		checkpointID, _ = asInt(value)
	}
	if checkpointID == 0 {
		if value, ok := payload["id"]; ok {
			checkpointID, _ = asInt(value)
		}
	}
	var checkpoint Row
	if checkpointID == 0 {
		pending, err := queryMaps(ctx, q,
			`SELECT * FROM experiment_checkpoints WHERE experiment_id = ? AND done = 0
			 ORDER BY seq ASC, id ASC LIMIT 1`, experimentID)
		if err != nil {
			return nil, err
		}
		if len(pending) == 0 {
			return nil, validationError("这个实验已经没有待检查的时间点了")
		}
		checkpoint = pending[0]
	} else {
		checkpoint, err = getCheckpointRow(ctx, q, checkpointID)
		if err != nil {
			return nil, err
		}
		if rowInt(checkpoint, "experiment_id") != experimentID {
			return nil, validationError("该检查点不属于这个实验")
		}
	}
	if rowBool(checkpoint, "done") {
		return nil, conflictError("这个检查点已经勾选过了")
	}

	cellStatus, err := normalizeText(payload["cell_status"], 20)
	if err != nil {
		return nil, err
	}
	if cellStatus != "" && !containsString(statusChoices, cellStatus) {
		return nil, validationError("细胞状况必须是 良好/一般/较差/污染 之一")
	}
	observation, err := normalizeText(payload["observation"], 2000)
	if err != nil {
		return nil, err
	}
	notes, err := normalizeText(payload["notes"], 2000)
	if err != nil {
		return nil, err
	}

	// 勾选时如填了「实际检查时间」就记录它；没填则视为按计划时间完成。
	// 这个时间只用于「记录本次实际做了什么」，不参与后续排程。
	var doneTime time.Time
	if asString(payload["done_at"]) != "" {
		doneTime, err = parseDateTime(payload["done_at"], "检查时间")
		if err != nil {
			return nil, err
		}
	} else {
		doneTime, err = parseDateTime(checkpoint["due_at"], "检查时间")
		if err != nil {
			return nil, err
		}
	}
	if _, err := q.ExecContext(ctx,
		`UPDATE experiment_checkpoints SET done = 1, done_at = ?, cell_status = ?, observation = ?, notes = ?
		 WHERE id = ?`,
		formatDateTime(doneTime), nullableText(cellStatus), nullableText(observation),
		nullableText(notes), rowInt(checkpoint, "id")); err != nil {
		return nil, err
	}

	// 后续检查点不因本次完成时间而改变：提前或延后完成都只记录不挪动。
	created := 0
	status := rowString(experiment, "status")
	if status == "" {
		status = "active"
	}
	if status == "active" {
		if rowString(checkpoint, "kind") == "manual" {
			// 勾的是手动加的点：它不属于循环，不推进排程；只有循环里没有待办时才补一个
			hasPending, err := queryOne(ctx, q,
				`SELECT 1 AS found FROM experiment_checkpoints WHERE experiment_id = ? AND done = 0
				 AND kind IN ('schedule', 'custom', 'followup') LIMIT 1`, experimentID)
			if err != nil {
				return nil, err
			}
			if hasPending == nil {
				created, err = ensureSchedule(ctx, q, experimentID, -1)
				if err != nil {
					return nil, err
				}
			}
		} else {
			created, err = ensureSchedule(ctx, q, experimentID, -1)
			if err != nil {
				return nil, err
			}
		}
	}
	if _, err := q.ExecContext(ctx,
		`UPDATE culture_experiments SET updated_at = ? WHERE id = ?`, formatDateTime(nowMinute()), experimentID); err != nil {
		return nil, err
	}
	if err := audit(ctx, q, username, "complete", "experiment_check", rowInt(checkpoint, "id"), map[string]any{
		"experiment_id": experimentID, "cell_status": cellStatus,
	}); err != nil {
		return nil, err
	}
	result, err := getExperiment(ctx, q, experimentID)
	if err != nil {
		return nil, err
	}
	if nxt, ok := result["next_checkpoint"].(Row); ok && nxt != nil {
		result["next_due_label"] = nxt["due_label"]
	} else {
		result["next_due_label"] = nil
	}
	result["advanced"] = created > 0
	return result, nil
}

func reopenCheckpoint(ctx context.Context, q Querier, experimentID, checkpointID int64, username any) (Row, error) {
	checkpoint, err := getCheckpointRow(ctx, q, checkpointID)
	if err != nil {
		return nil, err
	}
	if rowInt(checkpoint, "experiment_id") != experimentID {
		return nil, validationError("该检查点不属于这个实验")
	}
	if _, err := q.ExecContext(ctx,
		`UPDATE experiment_checkpoints SET done = 0, done_at = NULL, cell_status = NULL,
		 observation = NULL, notes = NULL WHERE id = ?`, checkpointID); err != nil {
		return nil, err
	}
	if err := audit(ctx, q, username, "reopen", "experiment_check", checkpointID, map[string]any{
		"experiment_id": experimentID,
	}); err != nil {
		return nil, err
	}
	return getExperiment(ctx, q, experimentID)
}

// addCheckpoint 手动加一个检查点。
//   - 不带 interval_value：只加这一个「单独的点」，不改变、也不往后铺任何自动检查点
//   - 带 interval_value/interval_unit：视为「从这里起改用新间隔」，会更新实验间隔并重排后续检查点
func addCheckpoint(ctx context.Context, q Querier, experimentID int64, payload map[string]any, username any) (Row, error) {
	if _, err := getExperimentRow(ctx, q, experimentID); err != nil {
		return nil, err
	}
	dueRaw := payload["due_at"]
	if asString(dueRaw) == "" {
		dueRaw = payload["time"]
	}
	due, err := parseDateTime(dueRaw, "检查时间")
	if err != nil {
		return nil, err
	}
	kind := asString(payload["kind"])
	if _, ok := checkKindLabels[kind]; !ok {
		kind = "manual"
	}
	notes, err := normalizeText(payload["notes"], 500)
	if err != nil {
		return nil, err
	}
	var value, unit any
	if asString(payload["interval_value"]) != "" {
		storedValue, storedUnit, err := storedInterval(payload, "")
		if err != nil {
			return nil, err
		}
		value = storedValue
		unit = storedUnit
		kind = "custom"
	}
	checkpointID, err := insertCheckpoint(ctx, q, experimentID, due, kind, value, unit, notes, nil)
	if err != nil {
		return nil, err
	}
	if value != nil {
		// 改了间隔：写回实验，再按新间隔从起点重排后续检查点
		if _, err := q.ExecContext(ctx,
			`UPDATE culture_experiments SET interval_value = ?, interval_unit = ?, updated_at = ? WHERE id = ?`,
			value, unit, formatDateTime(nowMinute()), experimentID); err != nil {
			return nil, err
		}
		if _, err := rescheduleFuture(ctx, q, experimentID); err != nil {
			return nil, err
		}
		if _, err := ensureSchedule(ctx, q, experimentID, -1); err != nil {
			return nil, err
		}
	} else {
		// 手动加点后，清掉与它重复的自动补点（同一时刻的 schedule 点）
		if _, err := q.ExecContext(ctx,
			`DELETE FROM experiment_checkpoints WHERE experiment_id = ? AND done = 0
			 AND kind = 'schedule' AND due_at = ?`, experimentID, formatDateTime(due)); err != nil {
			return nil, err
		}
	}
	if err := audit(ctx, q, username, "add_check", "experiment_check", checkpointID, map[string]any{
		"experiment_id": experimentID, "due_at": formatDateTime(due), "kind": kind,
	}); err != nil {
		return nil, err
	}
	result, err := getExperiment(ctx, q, experimentID)
	if err != nil {
		return nil, err
	}
	result["created_checkpoint_id"] = checkpointID
	return result, nil
}

func updateCheckpoint(ctx context.Context, q Querier, experimentID, checkpointID int64, payload map[string]any, username any) (Row, error) {
	checkpoint, err := getCheckpointRow(ctx, q, checkpointID)
	if err != nil {
		return nil, err
	}
	if rowInt(checkpoint, "experiment_id") != experimentID {
		return nil, validationError("该检查点不属于这个实验")
	}
	assignments := []string{}
	args := []any{}
	fields := []string{}
	if hasKey(payload, "due_at") {
		due, err := parseDateTime(payload["due_at"], "检查时间")
		if err != nil {
			return nil, err
		}
		assignments = append(assignments, "due_at = ?", "due_date = ?", "due_clock = ?")
		args = append(args, formatDateTime(due), due.Format("2006-01-02"), due.Format("15:04"))
		fields = append(fields, "due_at")
	}
	if hasKey(payload, "notes") {
		notes, err := normalizeText(payload["notes"], 500)
		if err != nil {
			return nil, err
		}
		assignments = append(assignments, "notes = ?")
		args = append(args, notes)
		fields = append(fields, "notes")
	}
	if hasKey(payload, "cell_status") {
		status, err := normalizeText(payload["cell_status"], 20)
		if err != nil {
			return nil, err
		}
		if status != "" && !containsString(statusChoices, status) {
			return nil, validationError("细胞状况必须是 良好/一般/较差/污染 之一")
		}
		assignments = append(assignments, "cell_status = ?")
		args = append(args, nullableText(status))
		fields = append(fields, "cell_status")
	}
	if hasKey(payload, "observation") {
		observation, err := normalizeText(payload["observation"], 2000)
		if err != nil {
			return nil, err
		}
		assignments = append(assignments, "observation = ?")
		args = append(args, observation)
		fields = append(fields, "observation")
	}
	if hasKey(payload, "kind") {
		if kind := asString(payload["kind"]); containsString(kindChoices(), kind) {
			assignments = append(assignments, "kind = ?")
			args = append(args, kind)
			fields = append(fields, "kind")
		}
	}
	if len(assignments) > 0 {
		args = append(args, checkpointID)
		if _, err := q.ExecContext(ctx,
			"UPDATE experiment_checkpoints SET "+strings.Join(assignments, ", ")+" WHERE id = ?", args...); err != nil {
			return nil, err
		}
		if err := audit(ctx, q, username, "update", "experiment_check", checkpointID, map[string]any{
			"fields": fields,
		}); err != nil {
			return nil, err
		}
	}
	return getExperiment(ctx, q, experimentID)
}

// deleteCheckpoint 删除一个检查时间点。删了就是删了，不会自动补回来；
// 只有实验还在进行中、且删完后一个待办都不剩时，才补一个后续点。
func deleteCheckpoint(ctx context.Context, q Querier, experimentID, checkpointID int64, username any) (Row, error) {
	checkpoint, err := getCheckpointRow(ctx, q, checkpointID)
	if err != nil {
		return nil, err
	}
	if rowInt(checkpoint, "experiment_id") != experimentID {
		return nil, validationError("该检查点不属于这个实验")
	}
	if _, err := q.ExecContext(ctx, `DELETE FROM experiment_checkpoints WHERE id = ?`, checkpointID); err != nil {
		return nil, err
	}

	experiment, err := getExperimentRow(ctx, q, experimentID)
	if err != nil {
		return nil, err
	}
	status := rowString(experiment, "status")
	if status == "" {
		status = "active"
	}
	remainingRow, err := queryOne(ctx, q,
		`SELECT COUNT(*) AS total FROM experiment_checkpoints WHERE experiment_id = ? AND done = 0`, experimentID)
	if err != nil {
		return nil, err
	}
	if rowInt(remainingRow, "total") == 0 && status == "active" {
		// 用被删点的时间 + 当前间隔，补一个「下一个待办」，避免实验无待办
		if base, parseErr := parseDateTime(checkpoint["due_at"], "检查时间"); parseErr == nil {
			if minutes, intervalErr := currentIntervalMinutes(ctx, q, experiment); intervalErr == nil {
				if _, err := insertCheckpoint(ctx, q, experimentID,
					base.Add(time.Duration(minutes)*time.Minute), "schedule", nil, nil, "", nil); err != nil {
					return nil, err
				}
			}
		}
	}
	if err := audit(ctx, q, username, "delete", "experiment_check", checkpointID, map[string]any{
		"experiment_id": experimentID,
	}); err != nil {
		return nil, err
	}
	return getExperiment(ctx, q, experimentID)
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func kindChoices() []string {
	keys := make([]string, 0, len(checkKindLabels))
	for key := range checkKindLabels {
		keys = append(keys, key)
	}
	return keys
}
