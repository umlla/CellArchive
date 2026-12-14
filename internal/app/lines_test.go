package app

import (
	"net/http"
	"strconv"
	"testing"
)

// 原代细胞：建株时登记的累计 PD 会带到第一个批次上
func TestCreateLineWithBatchKeepsOriginPDForPrimary(t *testing.T) {
	api := newTestAPI(t)

	line := api.object("POST", "/api/cell-lines", map[string]any{
		"name": "原代-1", "type": "原代", "origin_pd": 4.25,
		"revival_date": "2026-03-01", "with_batch": true,
		"initial_cell_count": 100000, "culture_container": "T25 瓶",
	}, http.StatusCreated)
	lineID := int64(number(t, line["id"]))
	if number(t, line["active_batch_count"]) != 1 {
		t.Fatalf("建株应同时建好一个批次：%#v", line)
	}
	if number(t, line["origin_pd"]) != 4.25 {
		t.Fatalf("origin_pd = %v", line["origin_pd"])
	}

	batches := api.array("GET", "/api/cell-lines/"+strconv.FormatInt(lineID, 10)+"/batches", nil, http.StatusOK)
	if len(batches) != 1 {
		t.Fatalf("batches = %#v", batches)
	}
	if number(t, batches[0]["initial_pd"]) != 4.25 {
		t.Fatalf("原代批次 initial_pd = %v，应为 4.25", batches[0]["initial_pd"])
	}
	if batches[0]["container"] != "T25 瓶" {
		t.Fatalf("container = %v", batches[0]["container"])
	}
}

// 非原代细胞：无论传什么，复苏后初始 PD 一律从 0 开始
func TestCreateLineWithBatchResetsPDForImmortalized(t *testing.T) {
	api := newTestAPI(t)

	line := api.object("POST", "/api/cell-lines", map[string]any{
		"name": "HeLa-new", "type": "永生化", "origin_pd": 7,
		"revival_date": "2026-03-01", "with_batch": true, "initial_pd": 9.5,
	}, http.StatusCreated)
	lineID := int64(number(t, line["id"]))
	if number(t, line["origin_pd"]) != 0 {
		t.Fatalf("非原代 origin_pd 应归零：%v", line["origin_pd"])
	}
	batches := api.array("GET", "/api/cell-lines/"+strconv.FormatInt(lineID, 10)+"/batches", nil, http.StatusOK)
	if len(batches) != 1 || number(t, batches[0]["initial_pd"]) != 0 {
		t.Fatalf("非原代批次 initial_pd 应为 0：%#v", batches)
	}
}

// 不带 with_batch 时保持老行为：只建株，不建批次
func TestCreateLineWithoutBatch(t *testing.T) {
	api := newTestAPI(t)
	line := api.object("POST", "/api/cell-lines", map[string]any{"name": "only-line"}, http.StatusCreated)
	if number(t, line["active_batch_count"]) != 0 {
		t.Fatalf("不应建批次：%#v", line)
	}
}

// 已有细胞株单独新建批次：原代用建株 PD，非原代强制 0
func TestCreateBatchForExistingLine(t *testing.T) {
	api := newTestAPI(t)

	primary := api.object("POST", "/api/cell-lines", map[string]any{
		"name": "原代-2", "type": "原代", "origin_pd": 2.5, "culture_container": "6 孔板",
	}, http.StatusCreated)
	primaryID := int64(number(t, primary["id"]))
	batch := api.object("POST", "/api/cell-lines/"+strconv.FormatInt(primaryID, 10)+"/batches", map[string]any{
		"revival_date": "2026-04-02", "initial_pd": 0,
	}, http.StatusCreated)
	if number(t, batch["initial_pd"]) != 2.5 {
		t.Fatalf("原代单独建批次 initial_pd = %v，应沿用建株 PD 2.5", batch["initial_pd"])
	}
	if batch["container"] != "6 孔板" {
		t.Fatalf("container 应带出细胞株默认值：%v", batch["container"])
	}

	immortal := api.object("POST", "/api/cell-lines", map[string]any{
		"name": "A549-new", "type": "永生化", "origin_pd": 5,
	}, http.StatusCreated)
	immortalID := int64(number(t, immortal["id"]))
	batch2 := api.object("POST", "/api/cell-lines/"+strconv.FormatInt(immortalID, 10)+"/batches", map[string]any{
		"revival_date": "2026-04-03", "initial_pd": 6.5,
	}, http.StatusCreated)
	if number(t, batch2["initial_pd"]) != 0 {
		t.Fatalf("非原代单独建批次 initial_pd 应为 0，实际 %v", batch2["initial_pd"])
	}

	// 同一天再建一次：同一株同一天就是同一批，自动加序号而不是重复
	second := api.object("POST", "/api/cell-lines/"+strconv.FormatInt(immortalID, 10)+"/batches", map[string]any{
		"revival_date": "2026-04-03",
	}, http.StatusCreated)
	if second["batch_name"] != "A549-new-260403-2" {
		t.Fatalf("同天第二个批次名 = %v，应为 A549-new-260403-2", second["batch_name"])
	}
	third := api.object("POST", "/api/cell-lines/"+strconv.FormatInt(immortalID, 10)+"/batches", map[string]any{
		"revival_date": "2026-04-03",
	}, http.StatusCreated)
	if third["batch_name"] != "A549-new-260403-3" {
		t.Fatalf("同天第三个批次名 = %v，应为 A549-new-260403-3", third["batch_name"])
	}
	// 换个日期不影响序号，仍是干净的日期名
	other := api.object("POST", "/api/cell-lines/"+strconv.FormatInt(immortalID, 10)+"/batches", map[string]any{
		"revival_date": "2026-04-04",
	}, http.StatusCreated)
	if other["batch_name"] != "A549-new-260404" {
		t.Fatalf("不同日期批次名 = %v，应为 A549-new-260404", other["batch_name"])
	}
}

// 批量登记：两条及以上自动建组，每条都带一个批次
func TestCreateLinesBulkCreatesGroup(t *testing.T) {
	api := newTestAPI(t)

	result := api.object("POST", "/api/cell-lines/bulk", map[string]any{
		"group_name": "实验组A",
		"defaults":   map[string]any{"type": "原代", "origin_pd": 1.5, "revival_date": "2026-05-01"},
		"lines": []map[string]any{
			{"name": "批量-1"},
			{"name": "批量-2", "origin_pd": 3},
			{"name": "批量-3", "type": "永生化"},
		},
	}, http.StatusCreated)
	if number(t, result["count"]) != 3 || result["group_created"] != true {
		t.Fatalf("bulk result = %#v", result)
	}
	group := result["group"].(map[string]any)
	groupID := int64(number(t, group["id"]))
	if group["group_name"] != "实验组A" || number(t, group["member_count"]) != 3 {
		t.Fatalf("group = %#v", group)
	}

	status := api.array("GET", "/api/groups/"+strconv.FormatInt(groupID, 10)+"/status", nil, http.StatusOK)
	if len(status) != 3 {
		t.Fatalf("组内应各有 1 个活跃批次：%#v", status)
	}
	pdByName := map[string]float64{}
	for _, row := range status {
		pdByName[row["cell_name"].(string)] = number(t, row["initial_pd"])
	}
	if pdByName["批量-1"] != 1.5 || pdByName["批量-2"] != 3 || pdByName["批量-3"] != 0 {
		t.Fatalf("组内批次初始 PD 不对：%#v", pdByName)
	}
}

// 只登记一条时不建组；重名或本批内重复要整体失败，不留半成品
func TestCreateLinesBulkSingleAndFailures(t *testing.T) {
	api := newTestAPI(t)

	single := api.object("POST", "/api/cell-lines/bulk", map[string]any{
		"lines": []map[string]any{{"name": "单条", "revival_date": "2026-06-01"}},
	}, http.StatusCreated)
	if single["group_created"] != false || single["group"] != nil {
		t.Fatalf("单条不应建组：%#v", single)
	}
	if number(t, single["count"]) != 1 {
		t.Fatalf("count = %v", single["count"])
	}

	api.object("POST", "/api/cell-lines/bulk", map[string]any{
		"lines": []map[string]any{{"name": "重复A"}, {"name": "重复A"}},
	}, http.StatusBadRequest)

	api.object("POST", "/api/cell-lines/bulk", map[string]any{
		"lines": []map[string]any{{"name": "会回滚的"}, {"name": "单条"}},
	}, http.StatusConflict)
	// 失败的那批不能留下任何一条
	lines := api.array("GET", "/api/cell-lines", nil, http.StatusOK)
	for _, line := range lines {
		if line["name"] == "会回滚的" {
			t.Fatalf("批量失败后不应留下半成品：%#v", lines)
		}
	}

	api.object("POST", "/api/cell-lines/bulk", map[string]any{"lines": []any{}}, http.StatusBadRequest)
}
