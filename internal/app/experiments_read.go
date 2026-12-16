package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// 培养实验的读取与序列化：实验行 + 检查点 → 前端需要的完整结构。

const experimentRowSQL = `
SELECT e.*, cl.name AS cell_line_name,
       (SELECT COUNT(*) FROM experiment_checkpoints c
         WHERE c.experiment_id = e.id AND c.done = 0) AS pending_count,
       (SELECT MIN(c.due_at) FROM experiment_checkpoints c
         WHERE c.experiment_id = e.id AND c.done = 0) AS next_due_at,
       (SELECT MIN(c.due_date) FROM experiment_checkpoints c
         WHERE c.experiment_id = e.id AND c.done = 0) AS next_due_date,
       (SELECT COUNT(*) FROM experiment_checkpoints c
         WHERE c.experiment_id = e.id AND c.done = 1) AS done_count,
       (SELECT COUNT(*) FROM experiment_checkpoints c
         WHERE c.experiment_id = e.id) AS checkpoint_count
FROM culture_experiments e
LEFT JOIN cell_lines cl ON cl.id = e.cell_line_id
`

func getExperimentRow(ctx context.Context, q Querier, experimentID int64) (Row, error) {
	row, err := queryOne(ctx, q, experimentRowSQL+" WHERE e.id = ?", experimentID)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, notFoundError(fmt.Sprintf("培养实验不存在（id=%d）", experimentID))
	}
	return row, nil
}

func getCheckpointRow(ctx context.Context, q Querier, checkpointID int64) (Row, error) {
	row, err := queryOne(ctx, q, `SELECT * FROM experiment_checkpoints WHERE id = ?`, checkpointID)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, notFoundError(fmt.Sprintf("检查点不存在（id=%d）", checkpointID))
	}
	return row, nil
}

// experimentLines 实验 id → 关联细胞株列表
func experimentLines(ctx context.Context, q Querier, experimentIDs []int64) (map[int64][]Row, error) {
	grouped := map[int64][]Row{}
	if len(experimentIDs) == 0 {
		return grouped, nil
	}
	args := make([]any, len(experimentIDs))
	for i, id := range experimentIDs {
		args[i] = id
	}
	rows, err := queryMaps(ctx, q,
		`SELECT el.experiment_id, el.cell_line_id, el.sort_order, cl.name, cl.species, cl.type
		 FROM experiment_lines el JOIN cell_lines cl ON cl.id = el.cell_line_id
		 WHERE el.experiment_id IN (`+placeholders(len(experimentIDs))+`)
		 ORDER BY el.experiment_id, el.sort_order, cl.name`, args...)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		expID := rowInt(row, "experiment_id")
		grouped[expID] = append(grouped[expID], Row{
			"cell_line_id": rowInt(row, "cell_line_id"),
			"name":         rowString(row, "name"),
			"species":      row["species"],
			"type":         row["type"],
		})
	}
	return grouped, nil
}

// experimentGroups 实验 id → 关联细胞组
func experimentGroups(ctx context.Context, q Querier, experimentIDs []int64) (map[int64][]Row, error) {
	grouped := map[int64][]Row{}
	if len(experimentIDs) == 0 {
		return grouped, nil
	}
	args := make([]any, len(experimentIDs))
	for i, id := range experimentIDs {
		args[i] = id
	}
	rows, err := queryMaps(ctx, q,
		`SELECT eg.experiment_id, eg.group_id, g.group_name
		 FROM experiment_groups eg JOIN cell_groups g ON g.id = eg.group_id
		 WHERE eg.experiment_id IN (`+placeholders(len(experimentIDs))+`)
		 ORDER BY eg.experiment_id, g.group_name`, args...)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		expID := rowInt(row, "experiment_id")
		grouped[expID] = append(grouped[expID], Row{
			"group_id":   rowInt(row, "group_id"),
			"group_name": rowString(row, "group_name"),
		})
	}
	return grouped, nil
}

// attachRelations 给实验列表补上关联细胞株/细胞组，并生成摘要文案
func attachRelations(ctx context.Context, q Querier, experiments []Row) ([]Row, error) {
	ids := make([]int64, 0, len(experiments))
	for _, item := range experiments {
		ids = append(ids, rowInt(item, "id"))
	}
	lineMap, err := experimentLines(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	groupMap, err := experimentGroups(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	for _, item := range experiments {
		expID := rowInt(item, "id")
		cells := lineMap[expID]
		groups := groupMap[expID]
		if cells == nil {
			cells = []Row{}
		}
		if groups == nil {
			groups = []Row{}
		}
		// 兼容单细胞株的老数据：cell_line_id 有值但关联表为空时补一条
		if len(cells) == 0 && rowString(item, "cell_line_name") != "" {
			cells = []Row{{
				"cell_line_id": rowInt(item, "cell_line_id"),
				"name":         rowString(item, "cell_line_name"),
				"species":      nil,
				"type":         nil,
			}}
		}
		lineIDs := make([]int64, 0, len(cells))
		lineNames := make([]string, 0, len(cells))
		for _, cell := range cells {
			lineIDs = append(lineIDs, rowInt(cell, "cell_line_id"))
			lineNames = append(lineNames, rowString(cell, "name"))
		}
		groupIDs := make([]int64, 0, len(groups))
		for _, group := range groups {
			groupIDs = append(groupIDs, rowInt(group, "group_id"))
		}
		item["cell_lines"] = cells
		item["groups"] = groups
		item["cell_line_ids"] = lineIDs
		item["group_ids"] = groupIDs
		item["cell_line_names"] = lineNames
		if joined := strings.Join(lineNames, "、"); joined != "" {
			item["cell_line_name"] = joined
		} else {
			item["cell_line_name"] = nil
		}
		item["cell_line_count"] = len(cells)
	}
	return experiments, nil
}

// experimentsForCellLines 细胞株 id → 该细胞株正在进行中的实验（供在养细胞页的卡片用）
func experimentsForCellLines(ctx context.Context, q Querier, lineIDs []int64) (map[int64][]Row, error) {
	mapping := map[int64][]Row{}
	if len(lineIDs) == 0 {
		return mapping, nil
	}
	args := make([]any, len(lineIDs))
	for i, id := range lineIDs {
		args[i] = id
	}
	rows, err := queryMaps(ctx, q,
		`SELECT e.id, e.name, e.status, e.interval_unit, el.cell_line_id
		 FROM experiment_lines el JOIN culture_experiments e ON e.id = el.experiment_id
		 WHERE el.cell_line_id IN (`+placeholders(len(lineIDs))+`)
		 AND e.status IN ('active', 'paused') AND IFNULL(e.shelved, 0) = 0 ORDER BY e.id`, args...)
	if err != nil || len(rows) == 0 {
		return mapping, err
	}
	now := nowMinute()
	expIDs := []int64{}
	unitByExp := map[int64]string{}
	for _, row := range rows {
		expID := rowInt(row, "id")
		if _, seen := unitByExp[expID]; !seen {
			expIDs = append(expIDs, expID)
			unitByExp[expID] = rowString(row, "interval_unit")
		}
	}
	checkArgs := make([]any, len(expIDs))
	for i, id := range expIDs {
		checkArgs[i] = id
	}
	checks, err := queryMaps(ctx, q,
		`SELECT * FROM experiment_checkpoints WHERE experiment_id IN (`+placeholders(len(expIDs))+`)
		 ORDER BY experiment_id, seq, id`, checkArgs...)
	if err != nil {
		return nil, err
	}
	byExp := map[int64][]Row{}
	for _, item := range checks {
		expID := rowInt(item, "experiment_id")
		byExp[expID] = append(byExp[expID], item)
	}
	nextByExp := map[int64]Row{}
	for _, expID := range expIDs {
		for _, cp := range byExp[expID] {
			if !rowBool(cp, "done") {
				nextByExp[expID] = decorateCheckpoint(cp, now, unitByExp[expID])
				break
			}
		}
	}
	for _, row := range rows {
		lineID := rowInt(row, "cell_line_id")
		nxt, ok := nextByExp[rowInt(row, "id")]
		entry := Row{
			"experiment_id": rowInt(row, "id"),
			"name":          rowString(row, "name"),
			"status":        rowString(row, "status"),
		}
		if ok {
			entry["next_due_label"] = nxt["due_label"]
			entry["next_state"] = nxt["state"]
			entry["gap_text"] = nxt["gap_text"]
		} else {
			entry["next_due_label"] = nil
			entry["next_state"] = nil
			entry["gap_text"] = nil
		}
		mapping[lineID] = append(mapping[lineID], entry)
	}
	return mapping, nil
}

func listCheckpoints(ctx context.Context, q Querier, experimentID int64, limit int) ([]Row, error) {
	sqlText := `SELECT * FROM experiment_checkpoints WHERE experiment_id = ?
		ORDER BY seq ASC, id ASC`
	args := []any{experimentID}
	if limit > 0 {
		sqlText += " LIMIT ?"
		args = append(args, limit)
	}
	return queryMaps(ctx, q, sqlText, args...)
}

// actualSpanText 「距离实验开始多久」的显示文字
func actualSpanText(minutes *int64) string {
	if minutes == nil {
		return ""
	}
	value := *minutes
	if value < 0 {
		value = 0
	}
	if value < 60 {
		return fmt.Sprintf("%d 分钟", value)
	}
	hours := value / 60
	if hours <= 72 {
		return fmt.Sprintf("%d 小时", hours)
	}
	days := hours / 24
	rest := hours % 24
	if rest == 0 {
		return fmt.Sprintf("%d 天", days)
	}
	return fmt.Sprintf("%d 天 %d 小时", days, rest)
}

// experimentStartTime 实验开始时间（started_at）：所有「实际间隔」的基准
func experimentStartTime(experiment Row) *time.Time {
	text := strings.TrimSpace(rowString(experiment, "started_at"))
	if text == "" {
		return nil
	}
	parsed, err := parseDateTime(text, "开始时间")
	if err != nil {
		return nil
	}
	return &parsed
}

// annotateActualSpans 给已完成的检查点补上「距离实验开始多久」。
// 基准是实验开始时间（started_at），不是上一次检查。
func annotateActualSpans(checkpoints []Row, experiment Row) {
	started := experimentStartTime(experiment)
	for _, item := range checkpoints {
		item["actual_span_minutes"] = nil
		item["actual_span_text"] = ""
		item["actual_from"] = nil
		if !rowBool(item, "done") || rowString(item, "done_at") == "" {
			continue
		}
		doneAt, err := parseDateTime(item["done_at"], "完成时间")
		if err != nil || started == nil {
			continue
		}
		minutes := int64((doneAt.Sub(*started).Seconds()) / 60)
		item["actual_span_minutes"] = minutes
		item["actual_span_text"] = actualSpanText(&minutes)
		item["actual_from"] = "实验开始"
	}
}

// annotateEndSpan 给「已标记完成 / 已终止」补上最终完成距实验开始的实际间隔。
// 中间的检查点没勾选（一个都没有）时，时间轴上原本没有任何「实际间隔」，
// 这里补一条结束记录，保证「最终完成 ↔ 开始实验」的总时长始终能看到。
func annotateEndSpan(summary Row) {
	summary["end_span_minutes"] = nil
	summary["end_span_text"] = ""
	summary["end_from"] = nil
	status := rowString(summary, "status")
	if status != "done" && status != "aborted" {
		return
	}
	endText := strings.TrimSpace(rowString(summary, "ended_at"))
	if endText == "" {
		return
	}
	ended, err := parseDateTime(endText, "结束时间")
	if err != nil {
		return
	}
	started := experimentStartTime(summary)
	if started == nil {
		return
	}
	minutes := int64((ended.Sub(*started).Seconds()) / 60)
	summary["end_span_minutes"] = minutes
	summary["end_span_text"] = actualSpanText(&minutes)
	summary["end_from"] = "实验开始"
}

func decorateCheckpoint(checkpoint Row, now time.Time, intervalUnit string) Row {
	due, _ := parseDateTime(checkpoint["due_at"], "计划时间")
	done := rowBool(checkpoint, "done")
	state := checkpointState(due, now, done)
	item := checkpoint
	item["done"] = done
	item["state"] = state
	item["state_label"] = checkpointStateLabels[state]
	item["due_label"] = dueLabel(due, now)
	item["rel_day"] = relDayLabel(due, now)
	item["weekday"] = weekdayLabel(due)
	item["gap_text"] = humanGap(due, now, intervalUnit)
	kindLabel, ok := checkKindLabels[rowString(checkpoint, "kind")]
	if !ok {
		kindLabel = "检查"
	}
	item["kind_label"] = kindLabel
	return item
}

func nextPending(checkpoints []Row) Row {
	for _, item := range checkpoints {
		if !rowBool(item, "done") {
			return item
		}
	}
	return nil
}

var checkpointStatePriority = map[string]int{"overdue": 0, "due": 1, "upcoming": 2}

// summarize 把一个实验 + 全部检查点汇总成前端要的结构
func summarize(experiment Row, checkpoints []Row, now time.Time) Row {
	unit := rowString(experiment, "interval_unit")
	decorated := make([]Row, 0, len(checkpoints))
	pending := []Row{}
	done := []Row{}
	for _, item := range checkpoints {
		entry := decorateCheckpoint(item, now, unit)
		decorated = append(decorated, entry)
		if rowBool(entry, "done") {
			done = append(done, entry)
		} else {
			pending = append(pending, entry)
		}
	}
	nxt := nextPending(decorated)
	overdueCount := 0
	for _, item := range pending {
		if rowString(item, "state") == "overdue" {
			overdueCount++
		}
	}

	summary := experiment
	summary["shelved"] = rowBool(experiment, "shelved")
	statusLabel, ok := experimentStatusLabels[rowString(experiment, "status")]
	if !ok {
		statusLabel = rowString(experiment, "status")
	}
	summary["status_label"] = statusLabel
	summary["interval_text"] = intervalText(experiment["interval_value"], unit)
	summary["pending_count"] = len(pending)
	summary["done_count"] = len(done)
	summary["overdue_count"] = overdueCount
	summary["checkpoint_count"] = len(decorated)
	summary["next_checkpoint"] = nil
	if nxt != nil {
		summary["next_checkpoint"] = nxt
	}
	summary["last_done"] = nil
	if len(done) > 0 {
		summary["last_done"] = done[len(done)-1]
	}
	state := "empty"
	if nxt != nil {
		state = rowString(nxt, "state")
	} else if rowString(experiment, "status") == "done" {
		state = "done"
	}
	summary["state"] = state
	if label, ok := checkpointStateLabels[state]; ok {
		summary["state_label"] = label
	} else {
		summary["state_label"] = "无待办"
	}

	// 排序优先级：逾期的排最前，其次是今天到点，再是即将到点
	priority := 4
	dueAt := ""
	if nxt != nil {
		dueAt = rowString(nxt, "due_at")
	}
	status := rowString(experiment, "status")
	if nxt != nil && (status == "active" || status == "paused") {
		if value, ok := checkpointStatePriority[rowString(nxt, "state")]; ok {
			priority = value
		} else {
			priority = 3
		}
	} else if status == "done" || status == "aborted" {
		priority = 9
	}
	summary["priority"] = priority
	summary["sort_due_at"] = dueAt
	return summary
}

func getExperiment(ctx context.Context, q Querier, experimentID int64) (Row, error) {
	now := nowMinute()
	row, err := getExperimentRow(ctx, q, experimentID)
	if err != nil {
		return nil, err
	}
	checkpoints, err := listCheckpoints(ctx, q, experimentID, 0)
	if err != nil {
		return nil, err
	}
	summary := summarize(row, checkpoints, now)
	unit := rowString(row, "interval_unit")
	decorated := make([]Row, 0, len(checkpoints))
	for _, item := range checkpoints {
		decorated = append(decorated, decorateCheckpoint(item, now, unit))
	}
	summary["checkpoints"] = decorated
	// 实际间隔 / 提前延后，供详情页展示
	annotateActualSpans(decorated, summary)
	// 最终完成（标记完成/终止）距实验开始多久：中间一个检查点都没勾也要有
	annotateEndSpan(summary)
	attached, err := attachRelations(ctx, q, []Row{summary})
	if err != nil {
		return nil, err
	}
	return attached[0], nil
}

// listExperiments scope: all / active / attention（逾期或今日到点） / today（今日有安排）
func listExperiments(ctx context.Context, q Querier, status, search, scope string, withCheckpoints int, onlyShelved bool) ([]Row, error) {
	now := nowMinute()
	clauses := []string{}
	args := []any{}
	if onlyShelved {
		clauses = append(clauses, "IFNULL(e.shelved, 0) = 1")
	} else {
		clauses = append(clauses, "IFNULL(e.shelved, 0) = 0")
	}
	if _, ok := experimentStatusLabels[status]; ok && status != "" {
		clauses = append(clauses, "e.status = ?")
		args = append(args, status)
	} else if scope == "active" || scope == "attention" || scope == "today" || scope == "overdue" {
		clauses = append(clauses, "e.status IN ('active', 'paused')")
	}
	if strings.TrimSpace(search) != "" {
		// 搜索也覆盖关联细胞株/细胞组的名字
		like := "%" + strings.TrimSpace(search) + "%"
		clauses = append(clauses,
			"(e.name LIKE ? OR IFNULL(e.notes, '') LIKE ? OR IFNULL(e.extra_notes, '') LIKE ? "+
				"OR EXISTS (SELECT 1 FROM experiment_lines el JOIN cell_lines l ON l.id = el.cell_line_id "+
				"           WHERE el.experiment_id = e.id AND l.name LIKE ?) "+
				"OR EXISTS (SELECT 1 FROM experiment_groups eg JOIN cell_groups g ON g.id = eg.group_id "+
				"           WHERE eg.experiment_id = e.id AND g.group_name LIKE ?))")
		args = append(args, like, like, like, like, like)
	}

	sqlText := `SELECT e.*, cl.name AS cell_line_name FROM culture_experiments e
		LEFT JOIN cell_lines cl ON cl.id = e.cell_line_id WHERE ` + strings.Join(clauses, " AND ") + " ORDER BY e.id DESC"
	rows, err := queryMaps(ctx, q, sqlText, args...)
	if err != nil {
		return nil, err
	}

	byExp := map[int64][]Row{}
	if len(rows) > 0 {
		ids := make([]any, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, rowInt(row, "id"))
		}
		checks, err := queryMaps(ctx, q,
			`SELECT * FROM experiment_checkpoints WHERE experiment_id IN (`+placeholders(len(ids))+`)
			 ORDER BY experiment_id, seq, id`, ids...)
		if err != nil {
			return nil, err
		}
		for _, item := range checks {
			expID := rowInt(item, "experiment_id")
			byExp[expID] = append(byExp[expID], item)
		}
	}

	today := now.Format("2006-01-02")
	summaries := make([]Row, 0, len(rows))
	for _, row := range rows {
		summary := summarize(row, byExp[rowInt(row, "id")], now)
		switch scope {
		case "attention":
			if summary["next_checkpoint"] == nil {
				continue
			}
			state := rowString(summary, "state")
			if state != "overdue" && state != "due" {
				continue
			}
		case "overdue":
			if rowString(summary, "state") != "overdue" {
				continue
			}
		case "today":
			hasToday := false
			for _, cp := range byExp[rowInt(row, "id")] {
				if rowString(cp, "due_date") == today && !rowBool(cp, "done") {
					hasToday = true
					break
				}
			}
			if !hasToday {
				continue
			}
		}
		summaries = append(summaries, summary)
	}

	sort.SliceStable(summaries, func(i, j int) bool {
		pi, pj := rowInt(summaries[i], "priority"), rowInt(summaries[j], "priority")
		if pi != pj {
			return pi < pj
		}
		di, dj := rowString(summaries[i], "sort_due_at"), rowString(summaries[j], "sort_due_at")
		if di != dj {
			return di < dj
		}
		return rowInt(summaries[i], "id") > rowInt(summaries[j], "id")
	})

	summaries, err = attachRelations(ctx, q, summaries)
	if err != nil {
		return nil, err
	}
	for _, item := range summaries {
		checks := byExp[rowInt(item, "id")]
		if withCheckpoints > 0 {
			unit := rowString(item, "interval_unit")
			limit := withCheckpoints
			if limit > len(checks) {
				limit = len(checks)
			}
			subset := make([]Row, 0, limit)
			for _, cp := range checks[:limit] {
				subset = append(subset, decorateCheckpoint(cp, now, unit))
			}
			item["checkpoints"] = subset
			item["checkpoints_total"] = len(checks)
		}
		// 内部排序字段不下发给前端
		delete(item, "priority")
		delete(item, "sort_due_at")
	}
	return summaries, nil
}
