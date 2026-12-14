package app

import (
	"fmt"
	"math"
	"testing"
)

// 配色可分辨性：用 CIE Lab 色差（ΔE）衡量。
// ΔE 1-2 几乎察觉不到；2-10 训练有素者能察觉；10-20 并排能看出不同；>20 明显不同。

func rgbToLab(r, g, b int) (float64, float64, float64) {
	lin := func(v int) float64 {
		c := float64(v) / 255
		if c <= 0.04045 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	rl, gl, bl := lin(r), lin(g), lin(b)
	x := (rl*0.4124 + gl*0.3576 + bl*0.1805) / 0.95047
	y := (rl*0.2126 + gl*0.7152 + bl*0.0722) / 1.00000
	z := (rl*0.0193 + gl*0.1192 + bl*0.9505) / 1.08883
	f := func(t float64) float64 {
		if t > 0.008856 {
			return math.Cbrt(t)
		}
		return 7.787*t + 16.0/116.0
	}
	fx, fy, fz := f(x), f(y), f(z)
	return 116*fy - 16, 500 * (fx - fy), 200 * (fy - fz)
}

func deltaE(hexA, hexB string) float64 {
	ar, ag, ab := hexRGB(hexA)
	br, bg, bb := hexRGB(hexB)
	l1, a1, b1 := rgbToLab(ar, ag, ab)
	l2, a2, b2 := rgbToLab(br, bg, bb)
	return math.Sqrt((l1-l2)*(l1-l2) + (a1-a2)*(a1-a2) + (b1-b2)*(b1-b2))
}

func minDeltaE(colors []string) (float64, string) {
	worst := math.MaxFloat64
	pair := ""
	for i := 0; i < len(colors); i++ {
		for j := i + 1; j < len(colors); j++ {
			d := deltaE(colors[i], colors[j])
			if d < worst {
				worst = d
				pair = fmt.Sprintf("%s vs %s", colors[i], colors[j])
			}
		}
	}
	if pair == "" {
		return math.Inf(1), ""
	}
	return worst, pair
}

// 真实场景：同组最多 6 个标签，组内要能分清不同标签
func TestPaletteGroupSpeciesDistinct(t *testing.T) {
	// 实测：真实数据里每组最多 3 个标签，全局 3 个标签
	for _, names := range [][]string{
		{"物种甲", "物种乙"},
		{"物种甲", "物种乙", "人"},
		{"A", "B", "C", "D", "E", "F"},
	} {
		slots := assignSlots(names)
		reps := []string{}
		for i, name := range names {
			reps = append(reps, colorFor(name, int64(i+1), slots[name], len(slots)))
		}
		worst, pair := minDeltaE(reps)
		if worst < 25 {
			t.Errorf("%d 个标签色差过小：%s ΔE=%.1f（应 ≥25）", len(names), pair, worst)
		}
		t.Logf("%d 个标签间：最小 ΔE=%.1f  %v", len(names), worst, reps)
	}
}

// 真实场景：单个标签下有 33 株（实测「物种甲」33 株）
// 同一组内通常只有几株，但全局颜色不能重复得太厉害
func TestPaletteManyLinesOneSpecies(t *testing.T) {
	slots := assignSlots([]string{"物种甲", "物种乙"})

	colors := []string{}
	for id := int64(1); id <= 33; id++ {
		colors = append(colors, colorFor("物种甲", id, slots["物种甲"], len(slots)))
	}

	// 全部不同
	seen := map[string]int{}
	for i, c := range colors {
		if prev, ok := seen[c]; ok {
			t.Fatalf("第 %d 株与第 %d 株颜色完全相同：%s", i+1, prev+1, c)
		}
		seen[c] = i
	}

	// 统计最接近的若干对
	type pairInfo struct {
		a, b string
		d    float64
	}
	close := []pairInfo{}
	for i := 0; i < len(colors); i++ {
		for j := i + 1; j < len(colors); j++ {
			d := deltaE(colors[i], colors[j])
			if d < 12 {
				close = append(close, pairInfo{colors[i], colors[j], d})
			}
		}
	}
	worst, pair := minDeltaE(colors)
	t.Logf("33 株：最小 ΔE=%.1f（%s），ΔE<12 的组合有 %d 对", worst, pair, len(close))
	for i, c := range close {
		if i >= 3 {
			break
		}
		t.Logf("   接近: %s vs %s ΔE=%.1f", c.a, c.b, c.d)
	}

	// 允许少量接近对，但不能太多（33 株两两组合共 528 对）
	if len(close) > 40 {
		t.Errorf("33 株里过于接近的组合太多：%d 对", len(close))
	}
}

// 同组内实际会看到的规模：每个标签 2~6 株。
// 阈值 10：ΔE 10-20 在并排对比时已能明确看出不同，折线图 2px 线宽足够分辨。
func TestPaletteGroupRealisticScale(t *testing.T) {
	slots := assignSlots([]string{"物种甲", "物种乙", "人"})

	for _, name := range []string{"物种甲", "物种乙", "人"} {
		colors := []string{}
		for id := int64(1); id <= 6; id++ {
			colors = append(colors, colorFor(name, id, slots[name], len(slots)))
		}
		worst, pair := minDeltaE(colors)
		if worst < 10 {
			t.Errorf("%s 内 6 株色差过小：%s ΔE=%.1f（应 ≥10）", name, pair, worst)
		}
		t.Logf("%s 内 6 株：最小 ΔE=%.1f", name, worst)
	}
}

// 颜色必须稳定：新增标签不能让已有颜色变化
func TestPaletteStableOnNewSpecies(t *testing.T) {
	base := []string{"物种甲", "物种乙"}
	withMore := []string{"物种甲", "物种乙", "人", "物种丙", "物种丁"}

	slotsBase := assignSlots(base)
	slotsMore := assignSlots(withMore)

	for _, name := range base {
		if slotsBase[name] != slotsMore[name] {
			t.Errorf("新增标签导致 %s 槽位变化：%d -> %d", name, slotsBase[name], slotsMore[name])
		}
		// 同一株颜色必须一致
		c1 := colorFor(name, 5, slotsBase[name], len(slotsBase))
		c2 := colorFor(name, 5, slotsMore[name], len(slotsMore))
		if c1 != c2 {
			t.Errorf("新增标签导致 %s 第 5 株颜色变化：%s -> %s", name, c1, c2)
		}
	}
}

// 自定义主色：同标签内仍要可分辨
func TestPaletteCustomBaseDistinguishable(t *testing.T) {
	for _, tc := range []struct{ species, base string }{
		{"物种甲", "#a16207"},
		{"物种乙", "#1d4ed8"},
	} {
		slots := assignSlots([]string{tc.species, "另一个"})
		colors := []string{}
		for id := int64(1); id <= 8; id++ {
			colors = append(colors, colorForWithBase(tc.base, tc.species, id, slots[tc.species], len(slots)))
		}
		worst, pair := minDeltaE(colors)
		if worst < 10 {
			t.Errorf("%s 自定义色下同标签色差过小：%s ΔE=%.1f", tc.species, pair, worst)
		}
		t.Logf("%s(base=%s) 8 株：最小 ΔE=%.1f", tc.species, tc.base, worst)
	}
}

// 自定义主色必须保持「同色系」：所有颜色应聚在主色相附近
func TestPaletteCustomBaseKeepsFamily(t *testing.T) {
	slots := assignSlots([]string{"物种甲", "物种乙"})
	// 棕黄主色 ≈ 36°，蓝色 ≈ 220°
	for _, tc := range []struct {
		base      string
		centerHue float64
		tolerance float64
	}{
		{"#a16207", 36, 50},
		{"#1d4ed8", 220, 50},
	} {
		for id := int64(1); id <= 10; id++ {
			c := colorForWithBase(tc.base, "物种甲", id, slots["物种甲"], len(slots))
			r, g, b := hexRGB(c)
			h, _, _ := rgbToHSL(r, g, b)
			diff := math.Abs(h - tc.centerHue)
			if diff > 180 {
				diff = 360 - diff
			}
			if diff > tc.tolerance {
				t.Errorf("%s 第 %d 株色相 %.0f° 偏离主色 %.0f° 超过 %.0f°",
					tc.base, id, h, tc.centerHue, tc.tolerance)
			}
		}
	}
}

func TestPaletteStable(t *testing.T) {
	slots := assignSlots([]string{"稳定标签"})
	first := colorFor("稳定标签", 42, slots["稳定标签"], len(slots))
	for i := 0; i < 20; i++ {
		if got := colorFor("稳定标签", 42, slots["稳定标签"], len(slots)); got != first {
			t.Fatalf("颜色不稳定：%s -> %s", first, got)
		}
	}
}
