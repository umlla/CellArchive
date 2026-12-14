package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// 待办事项：用户自己添加，独立于实验。
// 有具体时间（due_clock）的到点即逾期；只有日期的当天全天都算「今天」。
// 「搁置」= 先不做但不想忘：没有日期，不进入日历和提醒。

const (
	maxTodoTitle = 500
	maxTodoNotes = 5000
)

var todoStateLabels = map[string]string{
	"overdue":   "已逾期",
	"due":       "待办",
	"upcoming":  "即将到点",
	"scheduled": "计划中",
	"done":      "已完成",
	"shelved":   "搁置中",
}

func normalizeTodoClock(value any) (*string, error) {
	text := strings.TrimSpace(asString(value))
	if text == "" {
		return nil, nil
	}
	for _, layout := range []string{"15:04", "15:04:05", "1504"} {
		if parsed, err := time.ParseInLocation(layout, text, time.Local); err == nil {
			result := parsed.Format("15:04")
			return &result, nil
		}
	}
	return nil, validationError(fmt.Sprintf("时间格式无法识别：%s（应为 HH:MM）", text))
}

// todoDueDateTime 待办的到期时刻；没有时间时按当天 23:59 计算
func todoDueDateTime(row Row) (time.Time, bool) {
	dateText := strings.TrimSpace(rowString(row, "due_date"))
	if dateText == "" {
		return time.Time{}, false
	}
	clock := strings.TrimSpace(rowString(row, "due_clock"))
	if clock == "" {
		clock = "23:59"
	}
	parsed, err := time.ParseInLocation("2006-01-02 15:04", dateText+" "+clock, time.Local)
	if err != nil {
		return time.Time{}, false
	}
	return parsed, true
}

func todoState(row Row, now time.Time) string {
	if rowBool(row, "shelved") {
		return "shelved"
	}
	if rowBool(row, "done") {
		return "done"
	}
	due, ok := todoDueDateTime(row)
	if !ok {
		return "scheduled"
	}
	if strings.TrimSpace(rowString(row, "due_clock")) != "" {
		// 有具体时间：过点即逾期，24 小时内算今天
		if due.Before(now) {
			return "overdue"
		}
		if !due.After(now.Add(24 * time.Hour)) {
			return "due"
		}
	} else {
		// 全天待办：日期过了才算逾期
		dueDay := time.Date(due.Year(), due.Month(), due.Day(), 0, 0, 0, 0, time.Local)
		nowDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
		if dueDay.Before(nowDay) {
			return "overdue"
		}
		if dueDay.Equal(nowDay) {
			return "due"
		}
	}
	if daysBetween(now, due) <= 3 {
		return "upcoming"
	}
	return "scheduled"
}

func decorateTodo(row Row, now time.Time) Row {
	item := row
	item["done"] = rowBool(row, "done")
	item["shelved"] = rowBool(row, "shelved")
	state := todoState(row, now)
	item["state"] = state
	label, ok := todoStateLabels[state]
	if !ok {
		label = state
	}
	item["state_label"] = label
	item["kind"] = "todo"

	dateText := strings.TrimSpace(rowString(row, "due_date"))
	// 搁置的待办没有日期
	if item["shelved"].(bool) || dateText == "" {
		item["due_clock"] = nil
		item["due_label"] = "搁置中"
		item["rel_day"] = ""
		item["gap_text"] = ""
		return item
	}
	dueDate, err := time.ParseInLocation("2006-01-02", dateText, time.Local)
	if err != nil {
		item["due_label"] = dateText
		item["rel_day"] = ""
		item["gap_text"] = ""
		return item
	}
	// 与实验检查点保持同样的字段名，前端日历可以共用渲染逻辑
	relDay := relDayLabel(dueDate, now)
	item["rel_day"] = relDay
	if clock := strings.TrimSpace(rowString(row, "due_clock")); clock != "" {
		item["due_clock"] = clock
		item["due_label"] = relDay + " " + clock
	} else {
		item["due_clock"] = nil
		item["due_label"] = relDay + "（全天）"
	}
	if due, ok := todoDueDateTime(row); ok && state != "done" {
		// 与细胞实验共用同一套「按日历天数」的算法，避免两处不一致
		item["gap_text"] = humanGap(due, now, "")
	} else {
		item["gap_text"] = ""
	}
	return item
}

func listTodos(ctx context.Context, q Querier, start, end string, includeDone, onlyDone, onlyShelved bool, search string) ([]Row, error) {
	now := nowMinute()
	clauses := []string{}
	args := []any{}
	// 搁置的待办没有日期，不进入日历；只有明确要看搁置清单时才返回
	if onlyShelved {
		clauses = append(clauses, "IFNULL(shelved, 0) = 1")
	} else {
		clauses = append(clauses, "IFNULL(shelved, 0) = 0")
	}
	if strings.TrimSpace(start) != "" {
		value, err := normalizeDate(start, "起始日期", true)
		if err != nil {
			return nil, err
		}
		clauses = append(clauses, "due_date >= ?")
		args = append(args, *value)
	}
	if strings.TrimSpace(end) != "" {
		value, err := normalizeDate(end, "结束日期", true)
		if err != nil {
			return nil, err
		}
		clauses = append(clauses, "due_date <= ?")
		args = append(args, *value)
	}
	if onlyDone {
		clauses = append(clauses, "done = 1")
	} else if !includeDone {
		clauses = append(clauses, "done = 0")
	}
	if strings.TrimSpace(search) != "" {
		like := "%" + strings.TrimSpace(search) + "%"
		clauses = append(clauses, "(title LIKE ? OR IFNULL(notes, '') LIKE ?)")
		args = append(args, like, like)
	}
	sqlText := "SELECT * FROM todo_items WHERE " + strings.Join(clauses, " AND ")
	if onlyShelved {
		sqlText += " ORDER BY IFNULL(shelved_at, '') DESC, id DESC"
	} else {
		sqlText += " ORDER BY due_date ASC, IFNULL(due_clock, '99:99') ASC, id ASC"
	}
	rows, err := queryMaps(ctx, q, sqlText, args...)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		decorateTodo(row, now)
	}
	return rows, nil
}

func todoStats(ctx context.Context, q Querier) (map[string]any, error) {
	now := nowMinute()
	pending, err := listTodos(ctx, q, "", "", false, false, false, "")
	if err != nil {
		return nil, err
	}
	overdue := 0
	todayCount := 0
	for _, item := range pending {
		switch rowString(item, "state") {
		case "overdue":
			overdue++
		case "due":
			todayCount++
		}
	}
	counts, err := queryOne(ctx, q, `
		SELECT
		  (SELECT COUNT(*) FROM todo_items WHERE done = 1) AS done_count,
		  (SELECT COUNT(*) FROM todo_items WHERE IFNULL(shelved, 0) = 1) AS shelved_count`)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"pending":    len(pending),
		"overdue":    overdue,
		"today":      todayCount,
		"done":       rowInt(counts, "done_count"),
		"shelved":    rowInt(counts, "shelved_count"),
		"today_date": now.Format("2006-01-02"),
	}, nil
}

type todoPayload struct {
	Title    *string
	Notes    *string
	DueDate  *string
	DueClock *string
}

func cleanTodoPayload(payload map[string]any, partial bool) (todoPayload, error) {
	var data todoPayload
	if !partial || hasKey(payload, "title") {
		title, err := normalizeText(payload["title"], maxTodoTitle)
		if err != nil {
			return data, err
		}
		if title == "" {
			return data, validationError("待办内容不能为空")
		}
		data.Title = &title
	}
	if !partial || hasKey(payload, "notes") {
		notes, err := normalizeText(payload["notes"], maxTodoNotes)
		if err != nil {
			return data, err
		}
		data.Notes = &notes
	}
	if !partial || hasKey(payload, "due_date") {
		value, err := normalizeDate(payload["due_date"], "日期", true)
		if err != nil {
			return data, err
		}
		data.DueDate = value
	}
	if !partial || hasKey(payload, "due_clock") {
		value, err := normalizeTodoClock(payload["due_clock"])
		if err != nil {
			return data, err
		}
		data.DueClock = value
	}
	return data, nil
}

func createTodo(ctx context.Context, q Querier, payload map[string]any, username any) (Row, error) {
	// 日历格子里快速添加：{title, date}，时间留空即为全天
	if !hasKey(payload, "due_date") && hasKey(payload, "date") {
		payload = copyMap(payload)
		payload["due_date"] = payload["date"]
	}
	if !hasKey(payload, "title") && hasKey(payload, "content") {
		payload = copyMap(payload)
		payload["title"] = payload["content"]
	}
	data, err := cleanTodoPayload(payload, false)
	if err != nil {
		return nil, err
	}
	stamp := nowStamp()
	result, err := q.ExecContext(ctx,
		`INSERT INTO todo_items (title, notes, due_date, due_clock, done, created_at, updated_at)
		 VALUES (?,?,?,?,0,?,?)`,
		*data.Title, textValue(data.Notes), *data.DueDate, nullableString(data.DueClock), stamp, stamp)
	if err != nil {
		return nil, err
	}
	todoID, _ := result.LastInsertId()
	if err := audit(ctx, q, username, "create", "todo", todoID, map[string]any{
		"title": *data.Title, "due_date": *data.DueDate,
	}); err != nil {
		return nil, err
	}
	return getTodo(ctx, q, todoID)
}

func getTodo(ctx context.Context, q Querier, todoID int64) (Row, error) {
	row, err := getOr404(ctx, q, "todo_items", todoID, "待办")
	if err != nil {
		return nil, err
	}
	return decorateTodo(row, nowMinute()), nil
}

func updateTodo(ctx context.Context, q Querier, todoID int64, payload map[string]any, username any) (Row, error) {
	if _, err := getOr404(ctx, q, "todo_items", todoID, "待办"); err != nil {
		return nil, err
	}
	data, err := cleanTodoPayload(payload, true)
	if err != nil {
		return nil, err
	}
	assignments := []string{}
	args := []any{}
	fields := []string{}
	if data.Title != nil {
		assignments = append(assignments, "title = ?")
		args = append(args, *data.Title)
		fields = append(fields, "title")
	}
	if data.Notes != nil {
		assignments = append(assignments, "notes = ?")
		args = append(args, *data.Notes)
		fields = append(fields, "notes")
	}
	if data.DueDate != nil {
		assignments = append(assignments, "due_date = ?")
		args = append(args, *data.DueDate)
		fields = append(fields, "due_date")
	}
	if hasKey(payload, "due_clock") {
		assignments = append(assignments, "due_clock = ?")
		args = append(args, nullableString(data.DueClock))
		fields = append(fields, "due_clock")
	}
	if len(assignments) == 0 {
		return getTodo(ctx, q, todoID)
	}
	assignments = append(assignments, "updated_at = ?")
	args = append(args, nowStamp(), todoID)
	if _, err := q.ExecContext(ctx,
		"UPDATE todo_items SET "+strings.Join(assignments, ", ")+" WHERE id = ?", args...); err != nil {
		return nil, err
	}
	if err := audit(ctx, q, username, "update", "todo", todoID, map[string]any{"fields": fields}); err != nil {
		return nil, err
	}
	return getTodo(ctx, q, todoID)
}

func completeTodo(ctx context.Context, q Querier, todoID int64, payload map[string]any, username any) (Row, error) {
	row, err := getOr404(ctx, q, "todo_items", todoID, "待办")
	if err != nil {
		return nil, err
	}
	done := true
	if value, ok := payload["done"]; ok {
		done = asBool(value) || asString(value) == "true"
	}
	stamp := nowStamp()
	var doneAt any
	action := "reopen"
	if done {
		doneAt = stamp
		action = "complete"
	}
	doneFlag := 0
	if done {
		doneFlag = 1
	}
	if _, err := q.ExecContext(ctx,
		`UPDATE todo_items SET done = ?, done_at = ?, updated_at = ? WHERE id = ?`,
		doneFlag, doneAt, stamp, todoID); err != nil {
		return nil, err
	}
	if err := audit(ctx, q, username, action, "todo", todoID, map[string]any{
		"title": rowString(row, "title"),
	}); err != nil {
		return nil, err
	}
	return getTodo(ctx, q, todoID)
}

func postponeTodo(ctx context.Context, q Querier, todoID int64, payload map[string]any, username any) (Row, error) {
	row, err := getOr404(ctx, q, "todo_items", todoID, "待办")
	if err != nil {
		return nil, err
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
	base, parseErr := time.ParseInLocation("2006-01-02", rowString(row, "due_date"), time.Local)
	if parseErr != nil {
		return nil, validationError("该待办的日期无效，无法推迟")
	}
	newDate := base.AddDate(0, 0, int(days)).Format("2006-01-02")
	if _, err := q.ExecContext(ctx,
		`UPDATE todo_items SET due_date = ?, updated_at = ? WHERE id = ?`,
		newDate, nowStamp(), todoID); err != nil {
		return nil, err
	}
	if err := audit(ctx, q, username, "postpone", "todo", todoID, map[string]any{
		"days": days, "new_date": newDate,
	}); err != nil {
		return nil, err
	}
	return getTodo(ctx, q, todoID)
}

func deleteTodo(ctx context.Context, q Querier, todoID int64, username any) (map[string]any, error) {
	row, err := getOr404(ctx, q, "todo_items", todoID, "待办")
	if err != nil {
		return nil, err
	}
	if _, err := q.ExecContext(ctx, `DELETE FROM todo_items WHERE id = ?`, todoID); err != nil {
		return nil, err
	}
	if err := audit(ctx, q, username, "delete", "todo", todoID, map[string]any{
		"title": rowString(row, "title"),
	}); err != nil {
		return nil, err
	}
	return map[string]any{"deleted": todoID}, nil
}

// shelveTodo 把待办放进搁置清单：清掉日期，不再出现在日历和提醒里
func shelveTodo(ctx context.Context, q Querier, todoID int64, username any) (Row, error) {
	row, err := getOr404(ctx, q, "todo_items", todoID, "待办")
	if err != nil {
		return nil, err
	}
	stamp := nowStamp()
	if _, err := q.ExecContext(ctx,
		`UPDATE todo_items SET shelved = 1, shelved_at = ?, due_date = '', due_clock = NULL,
		 updated_at = ? WHERE id = ?`, stamp, stamp, todoID); err != nil {
		return nil, err
	}
	if err := audit(ctx, q, username, "shelve", "todo", todoID, map[string]any{
		"title": rowString(row, "title"),
	}); err != nil {
		return nil, err
	}
	return getTodo(ctx, q, todoID)
}

// unshelveTodo 把搁置的待办放回日历：必须给一个日期（不给就默认今天）
func unshelveTodo(ctx context.Context, q Querier, todoID int64, payload map[string]any, username any) (Row, error) {
	row, err := getOr404(ctx, q, "todo_items", todoID, "待办")
	if err != nil {
		return nil, err
	}
	dateValue := payload["due_date"]
	if asString(dateValue) == "" {
		dateValue = payload["date"]
	}
	if asString(dateValue) == "" {
		dateValue = todayISO()
	}
	dueDate, err := normalizeDate(dateValue, "日期", true)
	if err != nil {
		return nil, err
	}
	clock, err := normalizeTodoClock(payload["due_clock"])
	if err != nil {
		return nil, err
	}
	if _, err := q.ExecContext(ctx,
		`UPDATE todo_items SET shelved = 0, shelved_at = NULL, due_date = ?, due_clock = ?,
		 updated_at = ? WHERE id = ?`,
		*dueDate, nullableString(clock), nowStamp(), todoID); err != nil {
		return nil, err
	}
	if err := audit(ctx, q, username, "unshelve", "todo", todoID, map[string]any{
		"title": rowString(row, "title"), "due_date": *dueDate,
	}); err != nil {
		return nil, err
	}
	return getTodo(ctx, q, todoID)
}

// createShelvedTodo 直接新建一条搁置待办（只有标题和备注）
func createShelvedTodo(ctx context.Context, q Querier, payload map[string]any, username any) (Row, error) {
	titleValue := payload["title"]
	if asString(titleValue) == "" {
		titleValue = payload["content"]
	}
	title, err := normalizeText(titleValue, maxTodoTitle)
	if err != nil {
		return nil, err
	}
	if title == "" {
		return nil, validationError("待办内容不能为空")
	}
	notes, err := normalizeText(payload["notes"], maxTodoNotes)
	if err != nil {
		return nil, err
	}
	stamp := nowStamp()
	result, err := q.ExecContext(ctx,
		`INSERT INTO todo_items (title, notes, due_date, due_clock, done, shelved, shelved_at,
		 created_at, updated_at) VALUES (?,?,'',NULL,0,1,?,?,?)`,
		title, notes, stamp, stamp, stamp)
	if err != nil {
		return nil, err
	}
	todoID, _ := result.LastInsertId()
	if err := audit(ctx, q, username, "create_shelved", "todo", todoID, map[string]any{
		"title": title,
	}); err != nil {
		return nil, err
	}
	return getTodo(ctx, q, todoID)
}

// textValue 可空指针 → 直接当文本存（待办的 notes 存空串而非 NULL）
func textValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// parsePositiveInt 供 handler 解析查询参数
func parsePositiveInt(raw string) (int64, bool) {
	value, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || value <= 0 {
		return 0, false
	}
	return value, true
}
