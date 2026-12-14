package app

import (
	"net/http"
	"strings"
	"testing"
)

// 标签自定义色系：设了主色后，同标签下各株在该色相附近取深浅；
// 恢复自动后回到原来的哈希配色。
func TestSpeciesCustomColor(t *testing.T) {
	api := newTestAPI(t)

	for _, name := range []string{"样本甲-1", "样本甲-2"} {
		api.object("POST", "/api/cell-lines", map[string]any{
			"name": name, "type": "永生化", "species": "物种甲",
		}, http.StatusCreated)
	}
	for _, name := range []string{"小样本甲-1", "小样本甲-2"} {
		api.object("POST", "/api/cell-lines", map[string]any{
			"name": name, "type": "永生化", "species": "物种乙",
		}, http.StatusCreated)
	}

	// 记录自动配色
	before := map[string]string{}
	palette := api.object("GET", "/api/meta", nil, http.StatusOK)
	for _, item := range palette["species_colors"].(map[string]any)["lines"].([]any) {
		line := item.(map[string]any)
		before[line["species"].(string)+"/"+asString(line["cell_line_id"])] = line["color"].(string)
	}

	// 物种甲 → 棕黄，物种乙 → 蓝
	api.object("POST", "/api/species-colors", map[string]any{
		"species": "物种甲", "base_color": "#a16207",
	}, http.StatusOK)
	api.object("POST", "/api/species-colors", map[string]any{
		"species": "物种乙", "base_color": "#1d4ed8",
	}, http.StatusOK)

	colorsBySpecies := map[string][]string{}
	palette = api.object("GET", "/api/meta", nil, http.StatusOK)
	for _, item := range palette["species_colors"].(map[string]any)["lines"].([]any) {
		line := item.(map[string]any)
		species := line["species"].(string)
		colorsBySpecies[species] = append(colorsBySpecies[species], line["color"].(string))
	}

	// 同标签内颜色必须不同（否则分不清是哪一株）
	for species, colors := range colorsBySpecies {
		if len(colors) != 2 || colors[0] == colors[1] {
			t.Fatalf("%s 的颜色 = %v，同标签内应各不相同", species, colors)
		}
	}
	// 颜色确实变了（不再是自动配色）
	changed := 0
	for _, item := range palette["species_colors"].(map[string]any)["lines"].([]any) {
		line := item.(map[string]any)
		key := line["species"].(string) + "/" + asString(line["cell_line_id"])
		if old, ok := before[key]; ok && old != line["color"].(string) {
			changed++
		}
	}
	if changed != 4 {
		t.Fatalf("应有 4 株颜色改变，实际 %d", changed)
	}

	// 物种甲应偏棕黄（红>蓝），物种乙应偏蓝（蓝>红）
	if !isWarm(colorsBySpecies["物种甲"]) {
		t.Fatalf("物种甲应偏棕黄，实际 %v", colorsBySpecies["物种甲"])
	}
	if !isCool(colorsBySpecies["物种乙"]) {
		t.Fatalf("物种乙应偏蓝，实际 %v", colorsBySpecies["物种乙"])
	}

	// 恢复自动：回到设置前的颜色
	api.object("POST", "/api/species-colors", map[string]any{
		"species": "物种甲", "base_color": "",
	}, http.StatusOK)
	restored := map[string]string{}
	palette = api.object("GET", "/api/meta", nil, http.StatusOK)
	for _, item := range palette["species_colors"].(map[string]any)["lines"].([]any) {
		line := item.(map[string]any)
		restored[line["species"].(string)+"/"+asString(line["cell_line_id"])] = line["color"].(string)
	}
	for key, color := range before {
		if !strings.HasPrefix(key, "物种甲/") {
			continue
		}
		if restored[key] != color {
			t.Fatalf("%s 恢复自动后 = %s，应回到 %s", key, restored[key], color)
		}
	}
}

// 非法颜色格式要拒绝
func TestSpeciesColorValidation(t *testing.T) {
	api := newTestAPI(t)
	api.object("POST", "/api/species-colors", map[string]any{
		"species": "某标签", "base_color": "not-a-color",
	}, http.StatusBadRequest)
	api.object("POST", "/api/species-colors", map[string]any{
		"species": "", "base_color": "#a16207",
	}, http.StatusBadRequest)
}

func hexRGB(value string) (int, int, int) {
	r, g, b, _ := parseHexColor(value)
	return r, g, b
}

func isWarm(colors []string) bool {
	for _, color := range colors {
		r, _, b := hexRGB(color)
		if r <= b {
			return false
		}
	}
	return len(colors) > 0
}

func isCool(colors []string) bool {
	for _, color := range colors {
		r, _, b := hexRGB(color)
		if b <= r {
			return false
		}
	}
	return len(colors) > 0
}
