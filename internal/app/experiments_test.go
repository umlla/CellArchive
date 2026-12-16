package app

import (
	"net/http"
	"strconv"
	"testing"
	"time"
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

// 标记完成而中间一个检查点都没勾时，仍要给出「最终完成 ↔ 开始实验」的实际间隔
func TestExperimentEndSpanWithoutCheckpoints(t *testing.T) {
	api := newTestAPI(t)
	started := time.Now().Add(-73 * time.Hour)
	exp := api.object("POST", "/api/experiments", map[string]any{
		"name": "没有中途检查", "started_at": formatDateTime(started),
		"interval_value": 1, "interval_unit": "d",
	}, http.StatusCreated)
	expPath := "/api/experiments/" + strconv.FormatInt(int64(number(t, exp["id"])), 10)
	if len(exp["checkpoints"].([]any)) == 0 {
		t.Fatalf("新建实验应排出检查点：%#v", exp["checkpoints"])
	}

	finished := api.object("POST", expPath+"/finish",
		map[string]any{"status": "done", "end_reason": "到点收尾"}, http.StatusOK)
	// 未完成的检查点被清掉，时间轴上不再有任何已勾选的记录
	if len(finished["checkpoints"].([]any)) != 0 {
		t.Fatalf("结束实验应清掉未完成的检查点：%#v", finished["checkpoints"])
	}
	if finished["end_from"] != "实验开始" {
		t.Fatalf("end_from = %v，应为 实验开始", finished["end_from"])
	}
	minutes := number(t, finished["end_span_minutes"])
	if minutes < 71*60 || minutes > 74*60 {
		t.Fatalf("end_span_minutes = %v，应约为 73 小时", minutes)
	}
	if text, _ := finished["end_span_text"].(string); text == "" {
		t.Fatalf("end_span_text 不应为空：%#v", finished["end_span_text"])
	}

	// 详情接口也要带上，刷新抽屉后仍然能看到
	detail := api.object("GET", expPath, nil, http.StatusOK)
	if number(t, detail["end_span_minutes"]) != minutes {
		t.Fatalf("详情 end_span_minutes = %v，应为 %v", detail["end_span_minutes"], minutes)
	}

	// 重新开始后不再算「已结束」，间隔应当消失
	reopened := api.object("PATCH", expPath, map[string]any{"status": "active"}, http.StatusOK)
	if reopened["end_span_minutes"] != nil || reopened["end_span_text"] != "" || reopened["end_from"] != nil {
		t.Fatalf("进行中的实验不应有结束间隔：%#v", reopened)
	}
}

// 结束间隔的文案与基准（纯函数，不依赖当前时间）
func TestAnnotateEndSpanText(t *testing.T) {
	summary := Row{"status": "done", "started_at": "2026-11-13 22:00", "ended_at": "2026-12-01 09:04"}
	annotateEndSpan(summary)
	if summary["end_span_text"] != "17 天 11 小时" {
		t.Fatalf("end_span_text = %v，应为 17 天 11 小时", summary["end_span_text"])
	}
	minutes, ok := summary["end_span_minutes"].(int64)
	if !ok || minutes != 17*24*60+11*60+4 {
		t.Fatalf("end_span_minutes = %#v，应为 %d", summary["end_span_minutes"], 17*24*60+11*60+4)
	}
	if summary["end_from"] != "实验开始" {
		t.Fatalf("end_from = %v，应为 实验开始", summary["end_from"])
	}

	// 终止实验同样记录，短时长按小时
	aborted := Row{"status": "aborted", "started_at": "2026-12-01 09:00", "ended_at": "2026-12-01 21:30"}
	annotateEndSpan(aborted)
	if aborted["end_span_text"] != "12 小时" {
		t.Fatalf("终止实验 end_span_text = %v，应为 12 小时", aborted["end_span_text"])
	}
}

// 没结束 / 缺开始时间 / 结束时间脏数据时不硬造间隔
func TestAnnotateEndSpanSkipsUnfinished(t *testing.T) {
	cases := []Row{
		{"status": "active", "started_at": "2026-05-01 09:00", "ended_at": "2026-05-02 09:00"},
		{"status": "paused", "started_at": "2026-05-01 09:00", "ended_at": "2026-05-02 09:00"},
		{"status": "done", "started_at": "2026-05-01 09:00", "ended_at": nil},
		{"status": "done", "started_at": "", "ended_at": "2026-05-02 09:00"},
		{"status": "done", "started_at": "2026-05-01 09:00", "ended_at": "不是时间"},
	}
	for _, summary := range cases {
		annotateEndSpan(summary)
		if summary["end_span_minutes"] != nil || summary["end_span_text"] != "" || summary["end_from"] != nil {
			t.Fatalf("%#v 不应有结束间隔：%#v", summary, summary["end_span_text"])
		}
	}
}

// 结束时间可以手动指定：不传就按当前时间，传了就按传的算间隔
func TestExperimentFinishAcceptsEndedAt(t *testing.T) {
	api := newTestAPI(t)
	exp := api.object("POST", "/api/experiments", map[string]any{
		"name": "补记完成时间", "started_at": "2026-11-13 22:00",
		"interval_value": 1, "interval_unit": "d",
	}, http.StatusCreated)
	expPath := "/api/experiments/" + strconv.FormatInt(int64(number(t, exp["id"])), 10)

	// 传一个明确的结束时间：间隔应精确等于 ended_at - started_at
	finished := api.object("POST", expPath+"/finish", map[string]any{
		"status": "done", "ended_at": "2026-11-20 10:00",
	}, http.StatusOK)
	if finished["ended_at"] != "2026-11-20 10:00" {
		t.Fatalf("ended_at = %v，应为 2026-11-20 10:00", finished["ended_at"])
	}
	if number(t, finished["end_span_minutes"]) != 6*24*60+12*60 {
		t.Fatalf("end_span_minutes = %v，应为 6 天 12 小时", finished["end_span_minutes"])
	}
	if finished["end_span_text"] != "6 天 12 小时" {
		t.Fatalf("end_span_text = %v，应为 6 天 12 小时", finished["end_span_text"])
	}

	// 不传结束时间：按当前时间
	other := api.object("POST", "/api/experiments", map[string]any{
		"name": "默认当前时间", "started_at": formatDateTime(time.Now().Add(-24 * time.Hour)),
		"interval_value": 1, "interval_unit": "d",
	}, http.StatusCreated)
	otherPath := "/api/experiments/" + strconv.FormatInt(int64(number(t, other["id"])), 10)
	defaulted := api.object("POST", otherPath+"/finish", map[string]any{"status": "done"}, http.StatusOK)
	if minutes := number(t, defaulted["end_span_minutes"]); minutes < 23*60 || minutes > 25*60 {
		t.Fatalf("不传 ended_at 时应按当前时间，end_span_minutes = %v", minutes)
	}
}

// 结束时间早于开始时间要被拒，并给出可读的提示
func TestExperimentFinishRejectsEndedAtBeforeStart(t *testing.T) {
	api := newTestAPI(t)
	exp := api.object("POST", "/api/experiments", map[string]any{
		"name": "时间填反了", "started_at": "2026-11-13 22:00",
		"interval_value": 1, "interval_unit": "d",
	}, http.StatusCreated)
	expPath := "/api/experiments/" + strconv.FormatInt(int64(number(t, exp["id"])), 10)
	status, data := api.do("POST", expPath+"/finish", map[string]any{
		"status": "done", "ended_at": "2026-11-01 09:00",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("结束时间早于开始时间应返回 400，实际 %d：%s", status, data)
	}
	// 失败后实验应保持进行中，不能被改成已完成
	detail := api.object("GET", expPath, nil, http.StatusOK)
	if detail["status"] != "active" {
		t.Fatalf("被拒绝后状态 = %v，应仍为 active", detail["status"])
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
