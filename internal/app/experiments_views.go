package app

import (
	"context"
	"fmt"
	"sort"
	"time"
)

// 周视图 / 月视图 / 提醒汇总 / 搁置。

// passageRows 活跃批次里「建议传代日期」落在 [start, end] 的记录
func passageRows(ctx context.Context, q Querier, start, end string) ([]Row, error) {
	return queryMaps(ctx, q,
		`SELECT cb.id AS batch_id, cb.batch_name, cb.cell_line_id,
		        cl.name AS cell_line, cr.next_passage_date, cr.passage, cr.status
		 FROM culture_batches cb
		 JOIN cell_lines cl ON cl.id = cb.cell_line_id
		 JOIN culture_records cr ON cr.id = (
		     SELECT id FROM culture_records r WHERE r.batch_id = cb.id AND r.is_active = 1
		     ORDER BY r.date DESC, r.id DESC LIMIT 1
		 )
		 WHERE cb.is_active = 1
		   AND cr.next_passage_date IS NOT NULL AND cr.next_passage_date <> ''
		   AND cr.next_passage_date BETWEEN ? AND ?
		 ORDER BY cr.next_passage_date, cl.name`, start, end)
}

func passageEntry(row Row) Row {
	return Row{
		"batch_id":     rowInt(row, "batch_id"),
		"batch_name":   rowString(row, "batch_name"),
		"cell_line":    rowString(row, "cell_line"),
		"cell_line_id": rowInt(row, "cell_line_id"),
		"passage":      row["passage"],
		"status":       row["status"],
		"date":         rowString(row, "next_passage_date"),
	}
}

// todosBetween 按日期分组的待办，供日历视图使用
func todosBetween(ctx context.Context, q Querier, start, end string) (map[string][]Row, error) {
	grouped := map[string][]Row{}
	items, err := listTodos(ctx, q, start, end, true, false, false, "")
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		key := rowString(item, "due_date")
		grouped[key] = append(grouped[key], item)
	}
	return grouped, nil
}

// weekView 周视图：以 start（任意一天，默认本周一）为起点，返回 7 天里每天需要处理的检查点
func weekView(ctx context.Context, q Querier, start string) (map[string]any, error) {
	now := nowMinute()
	var day0 time.Time
	if start != "" {
		parsed, err := parseDateTime(start, "起始日期")
		if err != nil {
			return nil, err
		}
		given := time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, time.Local)
		day0 = given.AddDate(0, 0, -int(weekdayIndex(given)))
	} else {
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
		day0 = today.AddDate(0, 0, -int(weekdayIndex(today)))
	}
	days := make([]time.Time, 7)
	for offset := 0; offset < 7; offset++ {
		days[offset] = day0.AddDate(0, 0, offset)
	}
	firstKey := days[0].Format("2006-01-02")
	lastKey := days[6].Format("2006-01-02")

	rows, err := queryMaps(ctx, q,
		`SELECT c.*, e.name AS experiment_name, e.status AS experiment_status,
		        e.interval_unit AS experiment_interval_unit,
		        e.notes AS experiment_notes
		 FROM experiment_checkpoints c
		 JOIN culture_experiments e ON e.id = c.experiment_id
		 WHERE c.due_date BETWEEN ? AND ?
		   AND IFNULL(e.shelved, 0) = 0
		   AND (c.done = 0 OR e.status IN ('active', 'paused', 'done', 'aborted'))
		 ORDER BY c.due_at ASC, c.seq ASC`, firstKey, lastKey)
	if err != nil {
		return nil, err
	}
	decorated := make([]Row, 0, len(rows))
	expIDSet := map[int64]bool{}
	for _, row := range rows {
		item := decorateCheckpoint(row, now, rowString(row, "experiment_interval_unit"))
		item["experiment_id"] = rowInt(row, "experiment_id")
		decorated = append(decorated, item)
		expIDSet[rowInt(row, "experiment_id")] = true
	}
	expIDs := []int64{}
	for id := range expIDSet {
		expIDs = append(expIDs, id)
	}
	sort.Slice(expIDs, func(i, j int) bool { return expIDs[i] < expIDs[j] })
	lineMap, err := experimentLines(ctx, q, expIDs)
	if err != nil {
		return nil, err
	}

	passages, err := passageRows(ctx, q, firstKey, lastKey)
	if err != nil {
		return nil, err
	}
	passagesByDay := map[string][]Row{}
	for _, row := range passages {
		key := rowString(row, "next_passage_date")
		passagesByDay[key] = append(passagesByDay[key], passageEntry(row))
	}

	byDay := map[string][]Row{}
	for _, day := range days {
		byDay[day.Format("2006-01-02")] = []Row{}
	}
	for _, item := range decorated {
		names := []string{}
		for _, cell := range lineMap[rowInt(item, "experiment_id")] {
			names = append(names, rowString(cell, "name"))
		}
		item["cell_line_names"] = names
		key := rowString(item, "due_date")
		byDay[key] = append(byDay[key], item)
	}

	todoMap, err := todosBetween(ctx, q, firstKey, lastKey)
	if err != nil {
		return nil, err
	}

	todayKey := now.Format("2006-01-02")
	dayList := make([]Row, 0, 7)
	totalPending := 0
	for _, day := range days {
		key := day.Format("2006-01-02")
		items := byDay[key]
		pending := []Row{}
		overdue := 0
		for _, item := range items {
			if !rowBool(item, "done") {
				pending = append(pending, item)
				if rowString(item, "state") == "overdue" {
					overdue++
				}
			}
		}
		todos := todoMap[key]
		if todos == nil {
			todos = []Row{}
		}
		todoPending := 0
		for _, item := range todos {
			if !rowBool(item, "done") {
				todoPending++
			}
		}
		dayPassages := passagesByDay[key]
		if dayPassages == nil {
			dayPassages = []Row{}
		}
		totalPending += len(pending)
		dayList = append(dayList, Row{
			"date":           key,
			"weekday":        weekdayLabel(day),
			"is_today":       key == todayKey,
			"is_past":        day.Before(time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)),
			"items":          items,
			"passages":       dayPassages,
			"todos":          todos,
			"pending_count":  len(pending),
			"done_count":     len(items) - len(pending),
			"overdue_count":  overdue,
			"todo_count":     todoPending,
		})
	}

	thisWeekStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local).
		AddDate(0, 0, -int(weekdayIndex(now)))
	return map[string]any{
		"now":             formatDateTime(now),
		"today":           todayKey,
		"start":           firstKey,
		"end":             lastKey,
		"label":           fmt.Sprintf("%s ~ %s", days[0].Format("01-02"), days[6].Format("01-02")),
		"prev_start":      days[0].AddDate(0, 0, -7).Format("2006-01-02"),
		"next_start":      days[0].AddDate(0, 0, 7).Format("2006-01-02"),
		"this_week_start": thisWeekStart.Format("2006-01-02"),
		"days":            dayList,
		"total_pending":   totalPending,
	}, nil
}

// weekdayIndex 周一 = 0 ... 周日 = 6（与 Python 的 date.weekday() 一致）
func weekdayIndex(day time.Time) int {
	index := int(day.Weekday()) // 周日 = 0
	if index == 0 {
		return 6
	}
	return index - 1
}

// monthView 月视图：一个月里每天的检查点 + 传代待办。month 传 'YYYY-MM'，默认当月。
func monthView(ctx context.Context, q Querier, month string) (map[string]any, error) {
	now := nowMinute()
	var first time.Time
	if month != "" {
		text := month
		if len(text) > 7 {
			text = text[:7]
		}
		parsed, err := time.ParseInLocation("2006-01", text, time.Local)
		if err != nil {
			return nil, validationError(fmt.Sprintf("月份格式无法识别：%s（应为 YYYY-MM）", month))
		}
		first = parsed
	} else {
		first = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.Local)
	}
	nextFirst := first.AddDate(0, 1, 0)
	last := nextFirst.AddDate(0, 0, -1)

	// 日历格子是 6 行 × 7 列，从本月第一天所在周的周一开始，
	// 因此会露出上月末和下月初的日期 —— 查询范围必须按格子范围来
	gridStart := first.AddDate(0, 0, -int(weekdayIndex(first)))
	gridEnd := gridStart.AddDate(0, 0, 41)

	rows, err := queryMaps(ctx, q,
		`SELECT c.*, e.name AS experiment_name, e.status AS experiment_status,
		        e.interval_unit AS experiment_interval_unit
		 FROM experiment_checkpoints c
		 JOIN culture_experiments e ON e.id = c.experiment_id
		 WHERE c.due_date BETWEEN ? AND ?
		   AND IFNULL(e.shelved, 0) = 0
		   AND (c.done = 0 OR e.status IN ('active', 'paused', 'done', 'aborted'))
		 ORDER BY c.due_at ASC, c.seq ASC`,
		gridStart.Format("2006-01-02"), gridEnd.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	decorated := make([]Row, 0, len(rows))
	expIDSet := map[int64]bool{}
	for _, row := range rows {
		item := decorateCheckpoint(row, now, rowString(row, "experiment_interval_unit"))
		item["experiment_id"] = rowInt(row, "experiment_id")
		decorated = append(decorated, item)
		expIDSet[rowInt(row, "experiment_id")] = true
	}
	expIDs := []int64{}
	for id := range expIDSet {
		expIDs = append(expIDs, id)
	}
	sort.Slice(expIDs, func(i, j int) bool { return expIDs[i] < expIDs[j] })
	lineMap, err := experimentLines(ctx, q, expIDs)
	if err != nil {
		return nil, err
	}

	passages, err := passageRows(ctx, q, gridStart.Format("2006-01-02"), gridEnd.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}

	type dayBucket struct {
		checks   []Row
		passages []Row
	}
	byDay := map[string]*dayBucket{}
	bucket := func(key string) *dayBucket {
		if existing, ok := byDay[key]; ok {
			return existing
		}
		created := &dayBucket{checks: []Row{}, passages: []Row{}}
		byDay[key] = created
		return created
	}
	for _, item := range decorated {
		names := []string{}
		for _, cell := range lineMap[rowInt(item, "experiment_id")] {
			names = append(names, rowString(cell, "name"))
		}
		item["cell_line_names"] = names
		key := rowString(item, "due_date")
		entry := bucket(key)
		entry.checks = append(entry.checks, item)
	}
	for _, row := range passages {
		key := rowString(row, "next_passage_date")
		entry := bucket(key)
		entry.passages = append(entry.passages, passageEntry(row))
	}

	// 同样按格子范围查，这样加在下个月（或上个月）的待办也能显示
	todoMap, err := todosBetween(ctx, q, gridStart.Format("2006-01-02"), gridEnd.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}

	todayKey := now.Format("2006-01-02")
	todayDate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	days := make([]Row, 0, 42)
	checksPendingTotal := 0
	passageTotal := 0
	for offset := 0; offset < 42; offset++ {
		day := gridStart.AddDate(0, 0, offset)
		key := day.Format("2006-01-02")
		entry, ok := byDay[key]
		if !ok {
			entry = &dayBucket{checks: []Row{}, passages: []Row{}}
		}
		pendingChecks := []Row{}
		overdue := 0
		for _, item := range entry.checks {
			if !rowBool(item, "done") {
				pendingChecks = append(pendingChecks, item)
				if rowString(item, "state") == "overdue" {
					overdue++
				}
			}
		}
		todos := todoMap[key]
		if todos == nil {
			todos = []Row{}
		}
		pendingTodos := 0
		for _, item := range todos {
			if !rowBool(item, "done") {
				pendingTodos++
			}
		}
		passageFlag := 0
		if len(entry.passages) > 0 {
			passageFlag = 1
		}
		// 右上角角标：把检查、待办、传代都算进去（传代无论几批次都只算 1 次）
		totalCount := len(pendingChecks) + pendingTodos + passageFlag
		inMonth := day.Month() == first.Month() && day.Year() == first.Year()
		if inMonth {
			checksPendingTotal += len(pendingChecks)
			passageTotal += len(entry.passages)
		}
		days = append(days, Row{
			"date":          key,
			"day":           day.Day(),
			"weekday":       weekdayIndex(day),
			"in_month":      inMonth,
			"is_today":      key == todayKey,
			"is_past":       day.Before(todayDate),
			"checks":        entry.checks,
			"passages":      entry.passages,
			"todos":         todos,
			"pending_count": len(pendingChecks),
			"total_count":   totalCount,
			"done_count":    len(entry.checks) - len(pendingChecks),
			"overdue_count": overdue,
			"passage_count": len(entry.passages),
			"todo_count":    pendingTodos,
		})
	}

	return map[string]any{
		"now":        formatDateTime(now),
		"today":      todayKey,
		"month":      first.Format("2006-01"),
		"label":      fmt.Sprintf("%d 年 %d 月", first.Year(), int(first.Month())),
		"start":      first.Format("2006-01-02"),
		"end":        last.Format("2006-01-02"),
		"prev_month": first.AddDate(0, -1, 0).Format("2006-01"),
		"next_month": nextFirst.Format("2006-01"),
		"this_month": now.Format("2006-01"),
		"weekdays":   []string{"周一", "周二", "周三", "周四", "周五", "周六", "周日"},
		"days":       days,
		"totals": map[string]any{
			"checks_pending": checksPendingTotal,
			"passages":       passageTotal,
		},
	}, nil
}

// experimentSummary 一次查出所有未完成检查点，按实验聚合出提醒需要的数据
func experimentSummary(ctx context.Context, q Querier) (map[string]any, error) {
	now := nowMinute()
	horizon := formatDateTime(now.AddDate(0, 0, windowDays))
	pending, err := queryMaps(ctx, q,
		`SELECT c.*, e.name AS experiment_name, e.status AS experiment_status,
		        e.interval_unit AS experiment_interval_unit,
		        e.notes AS experiment_notes, cl.name AS cell_line_name
		 FROM experiment_checkpoints c
		 JOIN culture_experiments e ON e.id = c.experiment_id
		 LEFT JOIN cell_lines cl ON cl.id = e.cell_line_id
		 WHERE c.done = 0 AND e.status IN ('active', 'paused') AND IFNULL(e.shelved, 0) = 0
		   AND c.due_at <= ?
		 ORDER BY c.due_at ASC, c.seq ASC`, horizon)
	if err != nil {
		return nil, err
	}
	decorated := make([]Row, 0, len(pending))
	for _, row := range pending {
		item := decorateCheckpoint(row, now, rowString(row, "experiment_interval_unit"))
		item["experiment_id"] = rowInt(row, "experiment_id")
		decorated = append(decorated, item)
	}

	overdue := []Row{}
	dueToday := []Row{}
	upcoming := []Row{}
	todayKey := now.Format("2006-01-02")
	for _, item := range decorated {
		switch rowString(item, "state") {
		case "overdue":
			overdue = append(overdue, item)
		case "due":
			dueToday = append(dueToday, item)
		case "upcoming":
			upcoming = append(upcoming, item)
		}
		if rowString(item, "state") != "overdue" && rowString(item, "due_date") == todayKey {
			// due_today 统计的是「今天到点且未逾期」的全部检查点
		}
	}

	byExperiment := map[int64]Row{}
	order := []int64{}
	for _, item := range decorated {
		expID := rowInt(item, "experiment_id")
		entry, ok := byExperiment[expID]
		if !ok {
			entry = Row{
				"experiment_id":     expID,
				"experiment_name":   rowString(item, "experiment_name"),
				"experiment_status": rowString(item, "experiment_status"),
				"cell_line_name":    item["cell_line_name"],
				"experiment_notes":  item["experiment_notes"],
				"overdue_count":     0,
				"today_count":       0,
				"upcoming_count":    0,
				"first_due":         item,
			}
			byExperiment[expID] = entry
			order = append(order, expID)
		}
		switch rowString(item, "state") {
		case "overdue":
			entry["overdue_count"] = rowInt(entry, "overdue_count") + 1
		case "due":
			entry["today_count"] = rowInt(entry, "today_count") + 1
		default:
			entry["upcoming_count"] = rowInt(entry, "upcoming_count") + 1
		}
	}

	items := make([]Row, 0, len(order))
	for _, expID := range order {
		items = append(items, byExperiment[expID])
	}
	sort.SliceStable(items, func(i, j int) bool {
		firstI, _ := items[i]["first_due"].(Row)
		firstJ, _ := items[j]["first_due"].(Row)
		pi := 3
		if value, ok := checkpointStatePriority[rowString(firstI, "state")]; ok {
			pi = value
		}
		pj := 3
		if value, ok := checkpointStatePriority[rowString(firstJ, "state")]; ok {
			pj = value
		}
		if pi != pj {
			return pi < pj
		}
		return rowString(firstI, "due_at") < rowString(firstJ, "due_at")
	})

	expIDs := make([]int64, 0, len(items))
	for _, entry := range items {
		expIDs = append(expIDs, rowInt(entry, "experiment_id"))
	}
	lineMap, err := experimentLines(ctx, q, expIDs)
	if err != nil {
		return nil, err
	}
	for _, entry := range items {
		cells := lineMap[rowInt(entry, "experiment_id")]
		if cells == nil {
			cells = []Row{}
		}
		if len(cells) == 0 && rowString(entry, "cell_line_name") != "" {
			cells = []Row{{
				"cell_line_id": nil,
				"name":         rowString(entry, "cell_line_name"),
				"species":      nil,
				"type":         nil,
			}}
		}
		entry["cell_lines"] = cells
		names := []string{}
		for _, cell := range cells {
			names = append(names, rowString(cell, "name"))
		}
		if joined := joinNames(names); joined != "" {
			entry["cell_line_name"] = joined
		} else {
			entry["cell_line_name"] = nil
		}
		first, _ := entry["first_due"].(Row)
		overdueCount := rowInt(entry, "overdue_count")
		todayCount := rowInt(entry, "today_count")
		switch {
		case overdueCount > 0:
			entry["state"] = "overdue"
			entry["state_label"] = fmt.Sprintf("逾期 %d 个", overdueCount)
		case todayCount > 0:
			entry["state"] = "due"
			entry["state_label"] = "今天到点"
		default:
			entry["state"] = "upcoming"
			entry["state_label"] = "即将到点"
		}
		entry["due_label"] = first["due_label"]
		entry["gap_text"] = first["gap_text"]
		checkList := []Row{}
		for _, item := range decorated {
			if rowInt(item, "experiment_id") == rowInt(entry, "experiment_id") {
				checkList = append(checkList, item)
			}
		}
		if len(checkList) > 6 {
			checkList = checkList[:6]
		}
		entry["checkpoints"] = checkList
	}

	counts, err := queryOne(ctx, q, `
		SELECT
		  (SELECT COUNT(*) FROM culture_experiments
		    WHERE status IN ('active', 'paused') AND IFNULL(shelved, 0) = 0) AS active_count,
		  (SELECT COUNT(*) FROM culture_experiments WHERE IFNULL(shelved, 0) = 1) AS shelved_count`)
	if err != nil {
		return nil, err
	}

	todoInfo, err := todoStats(ctx, q)
	if err != nil {
		return nil, err
	}

	overdueExperiments := map[int64]bool{}
	for _, item := range overdue {
		overdueExperiments[rowInt(item, "experiment_id")] = true
	}
	todayExperiments := map[int64]bool{}
	for _, item := range dueToday {
		todayExperiments[rowInt(item, "experiment_id")] = true
	}
	upcomingExperiments := map[int64]bool{}
	for _, item := range upcoming {
		upcomingExperiments[rowInt(item, "experiment_id")] = true
	}

	pickState := func(state string) []Row {
		result := []Row{}
		for _, item := range items {
			if rowString(item, "state") == state {
				result = append(result, item)
			}
		}
		return result
	}

	return map[string]any{
		"now":   formatDateTime(now),
		"today": todayKey,
		"stats": map[string]any{
			"active_experiments":    rowInt(counts, "active_count"),
			"overdue_experiments":   len(overdueExperiments),
			"overdue_checkpoints":   len(overdue),
			"today_experiments":     len(todayExperiments),
			"today_checkpoints":     len(dueToday),
			"upcoming_experiments":  len(upcomingExperiments),
			"pending_checkpoints":   len(decorated),
			"todo_pending":          todoInfo["pending"],
			"todo_overdue":          todoInfo["overdue"],
			"todo_today":            todoInfo["today"],
			"todo_done":             todoInfo["done"],
			"todo_shelved":          todoInfo["shelved"],
			"shelved_experiments":   rowInt(counts, "shelved_count"),
		},
		"overdue":     pickState("overdue"),
		"due_today":   pickState("due"),
		"upcoming":    pickState("upcoming"),
		"items":       items,
		"window_days": windowDays,
	}, nil
}

func joinNames(names []string) string {
	result := ""
	for index, name := range names {
		if index > 0 {
			result += "、"
		}
		result += name
	}
	return result
}

// experimentChoices 前端表单的下拉选项
func experimentChoices() map[string]any {
	units := []Row{}
	for _, key := range []string{"h", "d", "m"} {
		units = append(units, Row{"value": key, "label": intervalUnitLabels[key]})
	}
	statuses := []Row{}
	for _, key := range []string{"active", "paused", "done", "aborted"} {
		statuses = append(statuses, Row{"value": key, "label": experimentStatusLabels[key]})
	}
	return map[string]any{
		"cell_statuses": statusChoices,
		"interval_units": units,
		"statuses":       statuses,
		"presets": []Row{
			{"label": "12h", "interval_value": 12, "interval_unit": "h"},
			{"label": "24h", "interval_value": 24, "interval_unit": "h"},
			{"label": "48h", "interval_value": 48, "interval_unit": "h"},
			{"label": "72h", "interval_value": 72, "interval_unit": "h"},
			{"label": "1d", "interval_value": 1, "interval_unit": "d"},
			{"label": "2d", "interval_value": 2, "interval_unit": "d"},
			{"label": "3d", "interval_value": 3, "interval_unit": "d"},
		},
		"min_interval_minutes": minIntervalMinutes,
	}
}

// shelveExperiment 把实验放进搁置：清掉未完成的检查点，之后不再进日历和提醒
func shelveExperiment(ctx context.Context, q Querier, experimentID int64, username any) (Row, error) {
	experiment, err := getExperimentRow(ctx, q, experimentID)
	if err != nil {
		return nil, err
	}
	if rowBool(experiment, "shelved") {
		return nil, conflictError("这个实验已经在搁置清单里了")
	}
	stamp := formatDateTime(nowMinute())
	// 已完成的检查点保留（是历史记录），只清掉还没做的排期
	result, err := q.ExecContext(ctx,
		`DELETE FROM experiment_checkpoints WHERE experiment_id = ? AND done = 0`, experimentID)
	if err != nil {
		return nil, err
	}
	removed, _ := result.RowsAffected()
	if _, err := q.ExecContext(ctx,
		`UPDATE culture_experiments SET shelved = 1, shelved_at = ?, updated_at = ? WHERE id = ?`,
		stamp, stamp, experimentID); err != nil {
		return nil, err
	}
	if err := audit(ctx, q, username, "shelve", "experiment", experimentID, map[string]any{
		"name": rowString(experiment, "name"), "removed": removed,
	}); err != nil {
		return nil, err
	}
	return getExperiment(ctx, q, experimentID)
}

// unshelveExperiment 把搁置的实验放回日程：从指定日期（默认今天）重新开始排期
func unshelveExperiment(ctx context.Context, q Querier, experimentID int64, payload map[string]any, username any) (Row, error) {
	experiment, err := getExperimentRow(ctx, q, experimentID)
	if err != nil {
		return nil, err
	}
	if !rowBool(experiment, "shelved") {
		return nil, conflictError("这个实验不在搁置清单里")
	}
	status := rowString(experiment, "status")
	if status == "" {
		status = "active"
	}
	if status == "done" || status == "aborted" {
		return nil, conflictError("已结束的实验不能放回日程")
	}

	// 放回时重新锚定开始时间，避免搁置期间的时间被算进「实际间隔」
	var startedAt time.Time
	if asString(payload["started_at"]) != "" {
		parsed, err := parseDateTime(payload["started_at"], "实验时间")
		if err != nil {
			return nil, err
		}
		startedAt = parsed
	} else {
		startedAt = nowMinute()
	}
	if _, err := q.ExecContext(ctx,
		`UPDATE culture_experiments SET shelved = 0, shelved_at = NULL, started_at = ?, updated_at = ?
		 WHERE id = ?`, formatDateTime(startedAt), formatDateTime(nowMinute()), experimentID); err != nil {
		return nil, err
	}
	// 搁置的实验原本就没有任何时间，移入当天只需要生成「当天这一个」待完成条目。
	// 这个待完成条目就是「第 0 轮」：用户勾选完成时填的实际完成时间
	// 会成为整个实验的起点，后续检查点都按「起点 + 轮次 × 间隔」排出来。
	pending, err := queryOne(ctx, q,
		`SELECT id FROM experiment_checkpoints WHERE experiment_id = ? AND done = 0 LIMIT 1`, experimentID)
	if err != nil {
		return nil, err
	}
	if pending == nil {
		if _, err := insertCheckpoint(ctx, q, experimentID, startedAt, "schedule", nil, nil, "", int64(0)); err != nil {
			return nil, err
		}
	} else {
		// 已有未完成点：把它改到移入当天，保证当天可见
		if _, err := q.ExecContext(ctx,
			`UPDATE experiment_checkpoints SET due_at = ?, due_date = ?, due_clock = ?, round_no = 0
			 WHERE id = ?`,
			formatDateTime(startedAt), startedAt.Format("2006-01-02"), startedAt.Format("15:04"),
			rowInt(pending, "id")); err != nil {
			return nil, err
		}
	}
	if err := audit(ctx, q, username, "unshelve", "experiment", experimentID, map[string]any{
		"name": rowString(experiment, "name"), "started_at": formatDateTime(startedAt),
	}); err != nil {
		return nil, err
	}
	return getExperiment(ctx, q, experimentID)
}
