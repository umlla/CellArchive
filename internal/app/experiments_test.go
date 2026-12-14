package app

import (
	"net/http"
	"strconv"
	"testing"
)

// 细胞实验：建实验 → 自动排检查点 → 勾选完成 → 自动推进
func TestExperimentScheduleFlow(t *testing.T) {
	api := newTestAPI(t)

	line := api.object("POST", "/api/cell-lines", map[string]any{"name": "实验用细胞"}, http.StatusCreated)
	lineID := int64(number(t, line["id"]))

	exp := api.object("POST", "/api/experiments", map[string]any{
		"name": "传代实验", "notes": "备注", "started_at": "2026-03-01 09:00",
		"interval_value": 24, "interval_unit": "h",
		"cell_line_ids": []int64{lineID},
	}, http.StatusCreated)
	expID := int64(number(t, exp["id"]))
	checks := exp["checkpoints"].([]any)
	// 第一个点 = 起点 + 1×间隔；再预铺一个 → 共 2 个
	if len(checks) != 2 {
		t.Fatalf("检查点数量 = %d，应为 2：%#v", len(checks), checks)
	}
	first := checks[0].(map[string]any)
	if first["due_at"] != "2026-03-02 09:00" {
		t.Fatalf("第一个检查点 = %v，应为 2026-03-02 09:00", first["due_at"])
	}
	if number(t, exp["pending_count"]) != 2 {
		t.Fatalf("pending_count = %v", exp["pending_count"])
	}
	// 24h 会被规范成「1d」（整 24 小时优先按天存，与 Python 版一致）
	if exp["interval_text"] != "1d（每 1 天）" {
		t.Fatalf("interval_text = %v", exp["interval_text"])
	}

	// 勾选第一个点：完成时间晚于计划时间，但后续点不应漂移
	done := api.object("POST", "/api/experiments/"+strconv.FormatInt(expID, 10)+"/complete",
		map[string]any{"checkpoint_id": first["id"], "done_at": "2026-03-02 15:30", "cell_status": "良好"},
		http.StatusOK)
	if done["advanced"] != true {
		t.Fatalf("勾选后应自动推进：%#v", done["advanced"])
	}
	checks = done["checkpoints"].([]any)
	if len(checks) != 3 {
		t.Fatalf("勾选后检查点 = %d，应为 3（补了一个）", len(checks))
	}
	// 第二个点仍按「起点 + 2×间隔」，不因延后完成而漂移
	second := checks[1].(map[string]any)
	if second["due_at"] != "2026-03-03 09:00" {
		t.Fatalf("第二个检查点 = %v，应为 2026-03-03 09:00（不应漂移）", second["due_at"])
	}
}

// 改间隔会重排未完成检查点
func TestExperimentIntervalChangeReschedules(t *testing.T) {
	api := newTestAPI(t)
	exp := api.object("POST", "/api/experiments", map[string]any{
		"name": "改间隔", "started_at": "2026-04-01 08:00",
		"interval_value": 24, "interval_unit": "h",
	}, http.StatusCreated)
	expID := int64(number(t, exp["id"]))

	updated := api.object("PATCH", "/api/experiments/"+strconv.FormatInt(expID, 10),
		map[string]any{"interval_value": 48, "interval_unit": "h"}, http.StatusOK)
	checks := updated["checkpoints"].([]any)
	first := checks[0].(map[string]any)
	if first["due_at"] != "2026-04-03 08:00" {
		t.Fatalf("改成 48h 后第一个点 = %v，应为 2026-04-03 08:00", first["due_at"])
	}
}

// 结束实验会清掉未完成的检查点，已完成的历史保留
func TestExperimentFinishKeepsHistory(t *testing.T) {
	api := newTestAPI(t)
	exp := api.object("POST", "/api/experiments", map[string]any{
		"name": "结束实验", "started_at": "2026-05-01 09:00",
		"interval_value": 24, "interval_unit": "h",
	}, http.StatusCreated)
	expID := int64(number(t, exp["id"]))
	checks := exp["checkpoints"].([]any)
	api.object("POST", "/api/experiments/"+strconv.FormatInt(expID, 10)+"/complete",
		map[string]any{"checkpoint_id": checks[0].(map[string]any)["id"]}, http.StatusOK)

	finished := api.object("POST", "/api/experiments/"+strconv.FormatInt(expID, 10)+"/finish",
		map[string]any{"status": "done", "end_reason": "实验完成"}, http.StatusOK)
	if number(t, finished["removed_checkpoints"]) < 1 {
		t.Fatalf("应清掉未完成的检查点：%#v", finished["removed_checkpoints"])
	}
	remaining := finished["checkpoints"].([]any)
	if len(remaining) != 1 {
		t.Fatalf("应只剩 1 条已完成记录，实际 %d", len(remaining))
	}
	if doneFlag, ok := remaining[0].(map[string]any)["done"].(bool); !ok || !doneFlag {
		t.Fatalf("保留的应是已完成记录：%#v", remaining[0])
	}
}

// 周视图 / 月视图 / 汇总都能正常返回
func TestExperimentViews(t *testing.T) {
	api := newTestAPI(t)
	api.object("POST", "/api/experiments", map[string]any{
		"name": "视图实验", "started_at": "2026-06-01 09:00",
		"interval_value": 1, "interval_unit": "d",
	}, http.StatusCreated)

	week := api.object("GET", "/api/experiments/week?start=2026-06-03", nil, http.StatusOK)
	days := week["days"].([]any)
	if len(days) != 7 {
		t.Fatalf("周视图应有 7 天，实际 %d", len(days))
	}
	// start=2026-06-03 是周三，应对齐到 2026-06-01（周一）
	if week["start"] != "2026-06-01" {
		t.Fatalf("周视图起点 = %v，应对齐到 2026-06-01", week["start"])
	}

	month := api.object("GET", "/api/experiments/month?month=2026-06", nil, http.StatusOK)
	if len(month["days"].([]any)) != 42 {
		t.Fatalf("月视图应有 42 格，实际 %d", len(month["days"].([]any)))
	}

	summary := api.object("GET", "/api/experiments/summary", nil, http.StatusOK)
	if summary["stats"] == nil {
		t.Fatalf("汇总缺少 stats：%#v", summary)
	}

	meta := api.object("GET", "/api/experiments/meta", nil, http.StatusOK)
	if len(meta["presets"].([]any)) == 0 {
		t.Fatalf("下拉选项缺少 presets：%#v", meta)
	}
}

// 待办：新建 → 勾选 → 推迟 → 搁置 → 放回
func TestTodoLifecycle(t *testing.T) {
	api := newTestAPI(t)

	todo := api.object("POST", "/api/todos", map[string]any{
		"title": "配培养基", "due_date": "2026-07-01", "due_clock": "09:30",
	}, http.StatusCreated)
	todoID := int64(number(t, todo["id"]))
	if todo["state_label"] == nil || todo["due_label"] == nil {
		t.Fatalf("待办缺少展示字段：%#v", todo)
	}

	done := api.object("POST", "/api/todos/"+strconv.FormatInt(todoID, 10)+"/complete",
		map[string]any{"done": true}, http.StatusOK)
	if done["state"] != "done" {
		t.Fatalf("勾选后 state = %v", done["state"])
	}
	reopened := api.object("POST", "/api/todos/"+strconv.FormatInt(todoID, 10)+"/complete",
		map[string]any{"done": false}, http.StatusOK)
	if reopened["state"] == "done" {
		t.Fatalf("撤销后不应还是 done：%#v", reopened["state"])
	}

	postponed := api.object("POST", "/api/todos/"+strconv.FormatInt(todoID, 10)+"/postpone",
		map[string]any{"days": 2}, http.StatusOK)
	if postponed["due_date"] != "2026-07-03" {
		t.Fatalf("推迟 2 天后 = %v，应为 2026-07-03", postponed["due_date"])
	}

	shelved := api.object("POST", "/api/todos/"+strconv.FormatInt(todoID, 10)+"/shelve", nil, http.StatusOK)
	if shelved["state"] != "shelved" {
		t.Fatalf("搁置后 state = %v", shelved["state"])
	}
	list := api.array("GET", "/api/todos", nil, http.StatusOK)
	if len(list) != 0 {
		t.Fatalf("搁置项不应出现在普通列表：%#v", list)
	}
	shelvedList := api.array("GET", "/api/todos?only_shelved=1", nil, http.StatusOK)
	if len(shelvedList) != 1 {
		t.Fatalf("搁置清单应有 1 条：%#v", shelvedList)
	}

	restored := api.object("POST", "/api/todos/"+strconv.FormatInt(todoID, 10)+"/unshelve",
		map[string]any{"due_date": "2026-07-10"}, http.StatusOK)
	if restored["state"] == "shelved" || restored["due_date"] != "2026-07-10" {
		t.Fatalf("放回后 = %#v", restored)
	}

	stats := api.object("GET", "/api/todos/stats", nil, http.StatusOK)
	if stats["pending"] == nil {
		t.Fatalf("统计缺少 pending：%#v", stats)
	}

	api.object("DELETE", "/api/todos/"+strconv.FormatInt(todoID, 10), nil, http.StatusOK)
	api.object("GET", "/api/todos/"+strconv.FormatInt(todoID, 10), nil, http.StatusNotFound)
}

// 课题讨论：建课题 → 建讨论 → 统计 → 级联删除
func TestTopicDiscussionFlow(t *testing.T) {
	api := newTestAPI(t)

	topic := api.object("POST", "/api/topics", map[string]any{
		"name": "细胞衰老课题", "advisor": "导师", "summary": "简介",
	}, http.StatusCreated)
	topicID := int64(number(t, topic["id"]))
	if topic["status_label"] != "进行中" {
		t.Fatalf("status_label = %v", topic["status_label"])
	}

	discussion := api.object("POST", "/api/topics/"+strconv.FormatInt(topicID, 10)+"/discussions",
		map[string]any{"discussed_on": "2026-08-01", "title": "第一次讨论", "content": "# 内容\n正文"},
		http.StatusCreated)
	discID := int64(number(t, discussion["id"]))

	// 标题和内容都为空要被拒
	api.object("POST", "/api/topics/"+strconv.FormatInt(topicID, 10)+"/discussions",
		map[string]any{"discussed_on": "2026-08-02"}, http.StatusBadRequest)

	list := api.array("GET", "/api/topics/"+strconv.FormatInt(topicID, 10)+"/discussions", nil, http.StatusOK)
	if len(list) != 1 {
		t.Fatalf("讨论数 = %d，应为 1", len(list))
	}

	detail := api.object("GET", "/api/topics/"+strconv.FormatInt(topicID, 10), nil, http.StatusOK)
	if number(t, detail["discussion_count"]) != 1 {
		t.Fatalf("discussion_count = %v", detail["discussion_count"])
	}

	updated := api.object("PATCH", "/api/discussions/"+strconv.FormatInt(discID, 10),
		map[string]any{"title": "改过的标题"}, http.StatusOK)
	if updated["title"] != "改过的标题" {
		t.Fatalf("更新讨论失败：%#v", updated["title"])
	}

	stats := api.object("GET", "/api/topics/stats", nil, http.StatusOK)
	if number(t, stats["topics"]) != 1 || number(t, stats["discussions"]) != 1 {
		t.Fatalf("统计不对：%#v", stats)
	}

	deleted := api.object("DELETE", "/api/topics/"+strconv.FormatInt(topicID, 10), nil, http.StatusOK)
	if number(t, deleted["removed_discussions"]) != 1 {
		t.Fatalf("级联删除讨论数 = %v，应为 1", deleted["removed_discussions"])
	}
	api.object("GET", "/api/topics/"+strconv.FormatInt(topicID, 10), nil, http.StatusNotFound)
}
