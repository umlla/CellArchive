package app

import (
	"net/http"
	"strconv"
	"testing"
)

// 累计 PD 口径：
//   - 原代细胞：累计 PD 必须含初始 PD（建株已累计的部分）
//   - 永生化细胞：初始 PD 无意义，一律记 0，累计 PD 只算传代本身
func TestCumulativePDIncludesInitialForPrimary(t *testing.T) {
	api := newTestAPI(t)

	line := api.object("POST", "/api/cell-lines", map[string]any{
		"name": "原代PD", "type": "原代", "origin_pd": 2.5,
	}, http.StatusCreated)
	lineID := int64(number(t, line["id"]))

	batch := api.object("POST", "/api/cell-lines/"+strconv.FormatInt(lineID, 10)+"/batches",
		map[string]any{"revival_date": "2026-05-01", "initial_cell_count": 2.0}, http.StatusCreated)
	batchID := int64(number(t, batch["id"]))
	if number(t, batch["initial_pd"]) != 2.5 {
		t.Fatalf("原代批次 initial_pd = %v，应为建株 PD 2.5", batch["initial_pd"])
	}

	// 收获 4 / 接种 2 → 本次 PD = 1；累计 = 2.5 + 1 = 3.5
	record := api.object("POST", "/api/records", map[string]any{
		"batch_id": batchID, "date": "2026-05-02", "harvested_cells": 4.0,
		"inoculum_dishes": 2, "per_dish_cells": 1.0, "status": "良好",
	}, http.StatusCreated)
	if number(t, record["pd"]) != 1 {
		t.Fatalf("本次 PD = %v，应为 1", record["pd"])
	}
	if number(t, record["cumulative_pd"]) != 3.5 {
		t.Fatalf("原代累计 PD = %v，应为 2.5+1=3.5（必须含初始 PD）", record["cumulative_pd"])
	}

	// 再来一次：累计继续累加
	second := api.object("POST", "/api/records", map[string]any{
		"batch_id": batchID, "date": "2026-05-04", "harvested_cells": 8.0,
		"inoculum_dishes": 2, "per_dish_cells": 1.0, "status": "良好",
	}, http.StatusCreated)
	if number(t, second["pd"]) != 2 || number(t, second["cumulative_pd"]) != 5.5 {
		t.Fatalf("第二次累计 = %v，应为 3.5+2=5.5", second["cumulative_pd"])
	}
}

// 永生化：即使请求里硬塞 initial_pd，也必须记 0
func TestImmortalizedIgnoresInitialPD(t *testing.T) {
	api := newTestAPI(t)

	line := api.object("POST", "/api/cell-lines", map[string]any{
		"name": "永生化PD", "type": "永生化", "origin_pd": 9.9,
	}, http.StatusCreated)
	lineID := int64(number(t, line["id"]))
	if number(t, line["origin_pd"]) != 0 {
		t.Fatalf("永生化 origin_pd = %v，应被强制为 0", line["origin_pd"])
	}

	batch := api.object("POST", "/api/cell-lines/"+strconv.FormatInt(lineID, 10)+"/batches",
		map[string]any{
			"revival_date": "2026-06-01", "initial_pd": 7.5, "initial_cell_count": 2.0,
		}, http.StatusCreated)
	batchID := int64(number(t, batch["id"]))
	if number(t, batch["initial_pd"]) != 0 {
		t.Fatalf("永生化批次 initial_pd = %v，应为 0（无意义）", batch["initial_pd"])
	}

	record := api.object("POST", "/api/records", map[string]any{
		"batch_id": batchID, "date": "2026-06-02", "harvested_cells": 4.0,
		"inoculum_dishes": 2, "per_dish_cells": 1.0, "status": "良好",
	}, http.StatusCreated)
	if number(t, record["pd"]) != 1 || number(t, record["cumulative_pd"]) != 1 {
		t.Fatalf("永生化累计 PD = %v，应等于本次 PD 1", record["cumulative_pd"])
	}
}
