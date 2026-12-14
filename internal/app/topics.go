package app

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// 课题讨论：课题（research_topics）+ 讨论记录（topic_discussions）。
// 讨论内容按 Markdown 存储，前端渲染成轻量富文本。

const (
	maxTopicName         = 120
	maxTopicAdvisor      = 80
	maxDiscussionTitle   = 200
	maxTopicSummary      = 2000
	maxDiscussionContent = 50000
	maxParticipants      = 200
)

// 课题状态 → 中文标签
var topicStatusLabels = map[string]string{
	"active": "进行中",
	"paused": "暂缓",
	"closed": "已结题",
}

const topicSelectSQL = `
SELECT t.*,
       (SELECT COUNT(*) FROM topic_discussions d WHERE d.topic_id = t.id) AS discussion_count,
       (SELECT MAX(d.discussed_on) FROM topic_discussions d WHERE d.topic_id = t.id) AS last_discussed_on
FROM research_topics t
`

// nowStamp 与 Python 版一致：精确到分钟，格式 YYYY-MM-DD HH:MM
func nowStamp() string {
	return time.Now().Format("2006-01-02 15:04")
}

func decorateTopic(row Row) Row {
	topic := row
	status := rowString(topic, "status")
	label, ok := topicStatusLabels[status]
	if !ok {
		status = "active"
		label = topicStatusLabels[status]
		topic["status"] = status
	}
	topic["status_label"] = label
	return topic
}

// cleanTopicText 去首尾空白；必填为空时报错，否则返回 nil 表示「不填」
func cleanTopicText(value any, field string, limit int, required bool) (*string, error) {
	text, err := normalizeText(value, limit)
	if err != nil {
		return nil, err
	}
	if text == "" {
		if required {
			return nil, validationError(field + "不能为空")
		}
		return nil, nil
	}
	return &text, nil
}

// cleanMarkdown 正文：只去掉首尾空行，保留内部空白与换行（对渲染有意义）
func cleanMarkdown(value any, field string, limit int) (*string, error) {
	if value == nil {
		return nil, nil
	}
	text := asString(value)
	if len([]rune(text)) > limit {
		return nil, validationError(fmt.Sprintf("%s最多 %d 个字符", field, limit))
	}
	text = strings.Trim(text, "\r\n")
	if text == "" {
		return nil, nil
	}
	return &text, nil
}

func normalizeTopicStatus(value any, fallback string) (string, error) {
	text := strings.TrimSpace(asString(value))
	if text == "" {
		text = fallback
	}
	if _, ok := topicStatusLabels[text]; !ok {
		return "", validationError(fmt.Sprintf("课题状态无效：%s", text))
	}
	return text, nil
}

func listTopics(ctx context.Context, q Querier, status, search string) ([]Row, error) {
	clauses := []string{}
	args := []any{}
	if _, ok := topicStatusLabels[status]; ok && status != "" {
		clauses = append(clauses, "t.status = ?")
		args = append(args, status)
	}
	if strings.TrimSpace(search) != "" {
		like := "%" + strings.TrimSpace(search) + "%"
		clauses = append(clauses, "(t.name LIKE ? OR IFNULL(t.advisor, '') LIKE ? OR IFNULL(t.summary, '') LIKE ?)")
		args = append(args, like, like, like)
	}
	sqlText := topicSelectSQL
	if len(clauses) > 0 {
		sqlText += " WHERE " + strings.Join(clauses, " AND ")
	}
	// 进行中的排前面，再按最近讨论时间倒序
	sqlText += `
		ORDER BY CASE t.status WHEN 'active' THEN 0 WHEN 'paused' THEN 1 ELSE 2 END,
		         IFNULL((SELECT MAX(d.discussed_on) FROM topic_discussions d WHERE d.topic_id = t.id), '') DESC,
		         t.id DESC`
	rows, err := queryMaps(ctx, q, sqlText, args...)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		decorateTopic(row)
	}
	return rows, nil
}

func getTopic(ctx context.Context, q Querier, topicID int64) (Row, error) {
	row, err := queryOne(ctx, q, topicSelectSQL+" WHERE t.id = ?", topicID)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, notFoundError(fmt.Sprintf("课题不存在（id=%d）", topicID))
	}
	return decorateTopic(row), nil
}

func createTopic(ctx context.Context, q Querier, payload map[string]any, username any) (Row, error) {
	name, err := cleanTopicText(payload["name"], "课题名", maxTopicName, true)
	if err != nil {
		return nil, err
	}
	advisor, err := cleanTopicText(payload["advisor"], "导师", maxTopicAdvisor, false)
	if err != nil {
		return nil, err
	}
	summary, err := cleanTopicText(payload["summary"], "简介", maxTopicSummary, false)
	if err != nil {
		return nil, err
	}
	status, err := normalizeTopicStatus(payload["status"], "active")
	if err != nil {
		return nil, err
	}
	stamp := nowStamp()
	result, err := q.ExecContext(ctx,
		`INSERT INTO research_topics (name, advisor, status, summary, created_at, updated_at)
		 VALUES (?,?,?,?,?,?)`,
		*name, nullableString(advisor), status, nullableString(summary), stamp, stamp)
	if err != nil {
		return nil, err
	}
	topicID, _ := result.LastInsertId()
	if err := audit(ctx, q, username, "create", "topic", topicID, map[string]any{"name": *name}); err != nil {
		return nil, err
	}
	return getTopic(ctx, q, topicID)
}

func updateTopic(ctx context.Context, q Querier, topicID int64, payload map[string]any, username any) (Row, error) {
	current, err := getTopic(ctx, q, topicID)
	if err != nil {
		return nil, err
	}
	nameValue := payload["name"]
	if !hasKey(payload, "name") {
		nameValue = current["name"]
	}
	name, err := cleanTopicText(nameValue, "课题名", maxTopicName, true)
	if err != nil {
		return nil, err
	}
	advisorValue := payload["advisor"]
	if !hasKey(payload, "advisor") {
		advisorValue = current["advisor"]
	}
	advisor, err := cleanTopicText(advisorValue, "导师", maxTopicAdvisor, false)
	if err != nil {
		return nil, err
	}
	summaryValue := payload["summary"]
	if !hasKey(payload, "summary") {
		summaryValue = current["summary"]
	}
	summary, err := cleanTopicText(summaryValue, "简介", maxTopicSummary, false)
	if err != nil {
		return nil, err
	}
	statusValue := payload["status"]
	if !hasKey(payload, "status") {
		statusValue = current["status"]
	}
	status, err := normalizeTopicStatus(statusValue, "active")
	if err != nil {
		return nil, err
	}
	if _, err := q.ExecContext(ctx,
		`UPDATE research_topics SET name = ?, advisor = ?, status = ?, summary = ?, updated_at = ?
		 WHERE id = ?`,
		*name, nullableString(advisor), status, nullableString(summary), nowStamp(), topicID); err != nil {
		return nil, err
	}
	if err := audit(ctx, q, username, "update", "topic", topicID, map[string]any{"name": *name}); err != nil {
		return nil, err
	}
	return getTopic(ctx, q, topicID)
}

func deleteTopic(ctx context.Context, q Querier, topicID int64, username any) (map[string]any, error) {
	if _, err := getTopic(ctx, q, topicID); err != nil {
		return nil, err
	}
	countRow, err := queryOne(ctx, q,
		`SELECT COUNT(*) AS total FROM topic_discussions WHERE topic_id = ?`, topicID)
	if err != nil {
		return nil, err
	}
	count := rowInt(countRow, "total")
	if _, err := q.ExecContext(ctx, `DELETE FROM topic_discussions WHERE topic_id = ?`, topicID); err != nil {
		return nil, err
	}
	if _, err := q.ExecContext(ctx, `DELETE FROM research_topics WHERE id = ?`, topicID); err != nil {
		return nil, err
	}
	if err := audit(ctx, q, username, "delete", "topic", topicID, map[string]any{"discussions": count}); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "removed_discussions": count}, nil
}

// ---------- 讨论记录 ----------

func decorateDiscussion(row Row) Row {
	if rowString(row, "discussed_on") == "" {
		row["discussed_on"] = ""
	}
	return row
}

func listDiscussions(ctx context.Context, q Querier, topicID int64, search string) ([]Row, error) {
	if _, err := getTopic(ctx, q, topicID); err != nil {
		return nil, err
	}
	sqlText := `SELECT * FROM topic_discussions WHERE topic_id = ?`
	args := []any{topicID}
	if strings.TrimSpace(search) != "" {
		like := "%" + strings.TrimSpace(search) + "%"
		sqlText += " AND (IFNULL(title, '') LIKE ? OR IFNULL(content, '') LIKE ? OR IFNULL(participants, '') LIKE ?)"
		args = append(args, like, like, like)
	}
	sqlText += " ORDER BY discussed_on DESC, id DESC"
	rows, err := queryMaps(ctx, q, sqlText, args...)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		decorateDiscussion(row)
	}
	return rows, nil
}

func getDiscussion(ctx context.Context, q Querier, discussionID int64) (Row, error) {
	row, err := getOr404(ctx, q, "topic_discussions", discussionID, "讨论记录")
	if err != nil {
		return nil, err
	}
	return decorateDiscussion(row), nil
}

func createDiscussion(ctx context.Context, q Querier, topicID int64, payload map[string]any, username any) (Row, error) {
	if _, err := getTopic(ctx, q, topicID); err != nil {
		return nil, err
	}
	discussedOn, err := normalizeDate(payload["discussed_on"], "讨论日期", false)
	if err != nil {
		return nil, err
	}
	if discussedOn == nil {
		today := todayISO()
		discussedOn = &today
	}
	title, err := cleanTopicText(payload["title"], "标题", maxDiscussionTitle, false)
	if err != nil {
		return nil, err
	}
	content, err := cleanMarkdown(payload["content"], "内容", maxDiscussionContent)
	if err != nil {
		return nil, err
	}
	participants, err := cleanTopicText(payload["participants"], "参与人", maxParticipants, false)
	if err != nil {
		return nil, err
	}
	if title == nil && content == nil {
		return nil, validationError("标题和内容不能都为空")
	}
	stamp := nowStamp()
	result, err := q.ExecContext(ctx,
		`INSERT INTO topic_discussions
		 (topic_id, discussed_on, title, content, participants, created_at, updated_at)
		 VALUES (?,?,?,?,?,?,?)`,
		topicID, *discussedOn, nullableString(title), nullableString(content),
		nullableString(participants), stamp, stamp)
	if err != nil {
		return nil, err
	}
	discussionID, _ := result.LastInsertId()
	if err := audit(ctx, q, username, "create", "discussion", discussionID, map[string]any{
		"topic_id": topicID, "discussed_on": *discussedOn,
	}); err != nil {
		return nil, err
	}
	return getDiscussion(ctx, q, discussionID)
}

func updateDiscussion(ctx context.Context, q Querier, discussionID int64, payload map[string]any, username any) (Row, error) {
	current, err := getDiscussion(ctx, q, discussionID)
	if err != nil {
		return nil, err
	}
	dateValue := payload["discussed_on"]
	if !hasKey(payload, "discussed_on") {
		dateValue = current["discussed_on"]
	}
	discussedOn, err := normalizeDate(dateValue, "讨论日期", false)
	if err != nil {
		return nil, err
	}
	if discussedOn == nil {
		today := todayISO()
		discussedOn = &today
	}
	titleValue := payload["title"]
	if !hasKey(payload, "title") {
		titleValue = current["title"]
	}
	title, err := cleanTopicText(titleValue, "标题", maxDiscussionTitle, false)
	if err != nil {
		return nil, err
	}
	contentValue := payload["content"]
	if !hasKey(payload, "content") {
		contentValue = current["content"]
	}
	content, err := cleanMarkdown(contentValue, "内容", maxDiscussionContent)
	if err != nil {
		return nil, err
	}
	participantsValue := payload["participants"]
	if !hasKey(payload, "participants") {
		participantsValue = current["participants"]
	}
	participants, err := cleanTopicText(participantsValue, "参与人", maxParticipants, false)
	if err != nil {
		return nil, err
	}
	if title == nil && content == nil {
		return nil, validationError("标题和内容不能都为空")
	}
	if _, err := q.ExecContext(ctx,
		`UPDATE topic_discussions
		    SET discussed_on = ?, title = ?, content = ?, participants = ?, updated_at = ?
		  WHERE id = ?`,
		*discussedOn, nullableString(title), nullableString(content),
		nullableString(participants), nowStamp(), discussionID); err != nil {
		return nil, err
	}
	if err := audit(ctx, q, username, "update", "discussion", discussionID, map[string]any{
		"discussed_on": *discussedOn,
	}); err != nil {
		return nil, err
	}
	return getDiscussion(ctx, q, discussionID)
}

func deleteDiscussion(ctx context.Context, q Querier, discussionID int64, username any) (map[string]any, error) {
	if _, err := getDiscussion(ctx, q, discussionID); err != nil {
		return nil, err
	}
	if _, err := q.ExecContext(ctx, `DELETE FROM topic_discussions WHERE id = ?`, discussionID); err != nil {
		return nil, err
	}
	if err := audit(ctx, q, username, "delete", "discussion", discussionID, map[string]any{}); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func topicStats(ctx context.Context, q Querier) (map[string]any, error) {
	counts, err := queryOne(ctx, q, `
		SELECT
		  (SELECT COUNT(*) FROM research_topics) AS topics,
		  (SELECT COUNT(*) FROM research_topics WHERE status = 'active') AS active_topics,
		  (SELECT COUNT(*) FROM topic_discussions) AS discussions,
		  (SELECT MAX(discussed_on) FROM topic_discussions) AS last_discussed_on`)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"topics":            rowInt(counts, "topics"),
		"active_topics":     rowInt(counts, "active_topics"),
		"discussions":       rowInt(counts, "discussions"),
		"last_discussed_on": counts["last_discussed_on"],
	}, nil
}
