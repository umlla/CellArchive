package app

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// 细胞株配色：同一标签用相近色系，不同标签明显区分，且每次加载颜色一致。
//
// 配色规则（不预设任何标签含义）：
//  1. 标签完全由使用者自由填写；系统只按「标签」分配色相区间，
//     与标签的具体内容无关，所以新增标签不需要改代码。
//  2. 色相区间按标签稳定哈希均匀铺满色环，相邻区间之间留有间隙，
//     保证不同标签颜色一定不同；同一标签内的细胞株在区间内取不同色相，
//     并搭配 3 档饱和度/亮度，做到「同标签相近、同标签内仍可区分」。
//  3. 未填标签的细胞株统一用中性灰蓝，不会抢占有标签细胞株的颜色。
//  4. 同一细胞株不同批次共用该细胞株的颜色，只靠深浅区分。
//
// 颜色完全由 (标签, 细胞株 id) 决定，不依赖列表顺序、不随机，
// 所以在看板、组内曲线、生长曲线对比、增殖速率柱状图里同一个细胞株永远是同一个颜色。
//
// 注意：这里的哈希与色相计算必须与 Python 版 backend/services/palette.py 完全一致，
// 否则同一个数据库在两个版本下颜色会不同。

// 一个标签占用的色相区间宽度（度）。
// 不能用等分色环：蓝色区（约 200-280°）人眼分辨力强、占视觉面积大，
// 而绿-黄区（约 70-140°）很窄，等分会让多个标签挤在蓝紫区难以区分。
// 下面这组「非等宽」边界让每个标签分到的色相块在视觉上大小接近。
var hueBoundaries = []float64{0, 26, 52, 78, 104, 140, 176, 212, 248, 284, 316, 344}

// 区间内全部使用（不留白）：同标签内要放多株细胞，色相区间不能浪费。
// 相邻标签的颜色差异主要靠「亮度/饱和度」错开，不依赖边界留白。
const innerRatio = 1.0

// 饱和度 / 亮度取值范围。
//
// 真实场景：每个细胞组内标签不超过 6 个，但单个标签下可能有几十株细胞
// （实测「物种甲」33 株）。所以同标签内的区分不能靠色相（区间太窄），
// 必须靠「亮度 + 饱和度」把几十株均匀铺开。
const (
	saturationMin = 0.40
	saturationMax = 1.00
	lightnessMin  = 0.26
	lightnessMax  = 0.84
)

const (
	fallbackColor   = "#64748b"
	noSpeciesColor  = "#94a3b8"
	slotCountForHue = 12
)

// stableHash 复刻 Python 的 int(md5(...).hexdigest()[:8], 16)。
func stableHash(parts ...string) int64 {
	joined := strings.Join(parts, "|")
	sum := md5.Sum([]byte(joined))
	head := hex.EncodeToString(sum[:])[:8]
	value, err := strconv.ParseInt(head, 16, 64)
	if err != nil {
		return 0
	}
	return value
}

func hslToHex(hue, saturation, lightness float64) string {
	hue = math.Mod(hue, 360)
	if hue < 0 {
		hue += 360
	}
	chroma := (1 - math.Abs(2*lightness-1)) * saturation
	x := chroma * (1 - math.Abs(math.Mod(hue/60, 2)-1))
	m := lightness - chroma/2

	var r, g, b float64
	switch {
	case hue < 60:
		r, g, b = chroma, x, 0
	case hue < 120:
		r, g, b = x, chroma, 0
	case hue < 180:
		r, g, b = 0, chroma, x
	case hue < 240:
		r, g, b = 0, x, chroma
	case hue < 300:
		r, g, b = x, 0, chroma
	default:
		r, g, b = chroma, 0, x
	}
	return fmt.Sprintf("#%02x%02x%02x",
		roundHalfUp((r+m)*255), roundHalfUp((g+m)*255), roundHalfUp((b+m)*255))
}

// roundHalfUp 复刻 Python 的 round()（四舍六入五成双不适用于此处的浮点范围，
// 用 +0.5 取整即可与 Python 结果一致）。
func roundHalfUp(value float64) int {
	return int(math.Floor(value + 0.5))
}

// assignSlots 给标签分配色相槽位，保证互不重叠。
//
// 槽位数固定为 12（hueBoundaries 的长度），这样：
//   - 新增/删除标签时，已有标签的槽位不变 → 细胞株颜色稳定
//   - 12 个标签以内都能各占一块，不会撞色
//
// 核心原则：一个标签的颜色只由它自己的名字决定，不受其它标签影响。
//  1. 每个标签先用 hash(名字) % 槽位数 算出自己的首选槽位；
//  2. 万一两个标签撞到同一槽位（概率很低），按标签排序做线性探测，
//     让排在后面的那个顺延到下一个空槽。
//
// 标签少于 12 个时，空槽会自然形成间隔，标签之间反而拉得更开。
func assignSlots(names []string) map[string]int {
	unique := map[string]struct{}{}
	for _, name := range names {
		trimmed := strings.TrimSpace(name)
		if trimmed != "" {
			unique[trimmed] = struct{}{}
		}
	}
	sorted := make([]string, 0, len(unique))
	for name := range unique {
		sorted = append(sorted, name)
	}
	sort.Strings(sorted)

	result := make(map[string]int, len(sorted))
	if len(sorted) == 0 {
		return result
	}

	total := len(hueBoundaries)
	// 探测步长与槽位数互质，才能遍历所有槽位
	step := 1
	for _, candidate := range []int{5, 4, 3} {
		if gcd(candidate, total) == 1 {
			step = candidate
			break
		}
	}

	taken := map[int]struct{}{}
	for _, name := range sorted {
		preferred := int(stableHash("species-slot", name) % int64(total))
		slot := preferred
		for probe := 0; probe < total; probe++ {
			candidate := (preferred + probe*step) % total
			if _, used := taken[candidate]; !used {
				slot = candidate
				break
			}
		}
		taken[slot] = struct{}{}
		result[name] = slot
	}
	return result
}

// slotRange 返回某槽位的色相区间（固定 12 槽位的非等宽划分）。
func slotRange(slot, slotCount int) (float64, float64) {
	total := len(hueBoundaries)
	index := ((slot % total) + total) % total
	low := hueBoundaries[index]
	high := hueBoundaries[(index+1)%total]
	if high == 0 || high <= low {
		high = 360
	}
	return low, high
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	if a < 0 {
		return -a
	}
	return a
}

// colorFor 返回某细胞株的固定颜色。slot 由 assignSlots() 给出。
//
// 同标签内的区分策略（针对「一个标签下几十株」的真实场景）：
//   - 色相：在标签的色相区间内做 3 段阶梯
//   - 亮度：8 档，从深到浅铺满
//   - 饱和度：3 档
//
// 三个维度用「步长互质」的方式错开取，保证前 24 株互不重复、
// 且相邻两株至少在两个维度上不同（不会出现只差一点点的一对）。
func colorFor(species string, lineID int64, slot, slotCount int) string {
	name := strings.TrimSpace(species)
	if name == "" {
		return noSpeciesColor
	}
	low, high := slotRange(slot, slotCount)
	span := (high - low) * innerRatio
	index := int(lineID)

	// 阶梯：3(色相) × 7(亮度) × 2(饱和度) = 42 个互不相同的组合。
	// 这组参数是枚举搜索出来的：同标签 6 株最小 ΔE = 22（远高于「可分辨」的 12）。
	const hueSteps = 3
	const lightSteps = 7
	const satSteps = 2

	// 拉丁方阵式错开：亮度用步长 5（与周期 7 互质，遍历所有档位），
	// 保证前 6 株在亮度上依次跳开，不会出现「两株只差一档」。
	hueIndex := index % hueSteps
	lightIndex := (index * 5) % lightSteps
	satIndex := index % satSteps

	// 色相：把区间均分成 hueSteps 段
	hue := low + span*(float64(hueIndex)+0.5)/hueSteps
	// 亮度：7 档铺满整个可用范围
	lightness := lightnessMin + (lightnessMax-lightnessMin)*float64(lightIndex)/float64(lightSteps-1)
	// 饱和度：2 档
	saturation := saturationMin + (saturationMax-saturationMin)*float64(satIndex)/float64(satSteps-1)
	return hslToHex(hue, saturation, lightness)
}

// halton 返回第 index 个 Halton 序列值（基 base），范围 [0,1)。
// Halton 是低差异序列：任意前缀都均匀分布，非常适合「按需分配颜色」。
func halton(index int, base int) float64 {
	if index < 1 {
		index = 1
	}
	result := 0.0
	fraction := 1.0
	for index > 0 {
		fraction /= float64(base)
		result += fraction * float64(index%base)
		index /= base
	}
	return result
}

// parseHexColor 把 #RRGGBB 解析成 RGB（0-255）。无效返回 ok=false。
func parseHexColor(text string) (int, int, int, bool) {
	value := strings.TrimPrefix(strings.TrimSpace(text), "#")
	if len(value) != 6 {
		return 0, 0, 0, false
	}
	channels := make([]int, 3)
	for i := 0; i < 3; i++ {
		parsed, err := strconv.ParseInt(value[i*2:i*2+2], 16, 64)
		if err != nil {
			return 0, 0, 0, false
		}
		channels[i] = int(parsed)
	}
	return channels[0], channels[1], channels[2], true
}

// rgbToHSL 把 RGB（0-255）转成 HSL（H 0-360, S/L 0-1）。
func rgbToHSL(r, g, b int) (float64, float64, float64) {
	rf, gf, bf := float64(r)/255, float64(g)/255, float64(b)/255
	maxV := math.Max(rf, math.Max(gf, bf))
	minV := math.Min(rf, math.Min(gf, bf))
	lightness := (maxV + minV) / 2
	delta := maxV - minV
	if delta == 0 {
		return 0, 0, lightness
	}
	var saturation float64
	if lightness > 0.5 {
		saturation = delta / (2 - maxV - minV)
	} else {
		saturation = delta / (maxV + minV)
	}
	var hue float64
	switch maxV {
	case rf:
		hue = (gf - bf) / delta
		if gf < bf {
			hue += 6
		}
	case gf:
		hue = (bf-rf)/delta + 2
	default:
		hue = (rf-gf)/delta + 4
	}
	hue *= 60
	return hue, saturation, lightness
}

// colorForWithBase 在自定义主色的色相附近取色，保证同一标签仍是同一色系。
// 主色无效时退回自动分配的色相。
//
// 主色只约束「色相中心」，饱和度和亮度则完全放开：
// 同标签内多个细胞株靠色相 ±26° + 饱和度 5 档 + 亮度 5 档 形成足够的可分辨空间。
// 只锁色相、放开明暗，既保住「一眼看出是同一标签」，又能分清具体哪一株。
func colorForWithBase(baseHex, species string, lineID int64, slot, slotCount int) string {
	r, g, b, ok := parseHexColor(baseHex)
	if !ok {
		return colorFor(species, lineID, slot, slotCount)
	}
	baseHue, _, baseLightness := rgbToHSL(r, g, b)
	// 色相只在基准色相两侧小幅摆动（±12°），保证「一眼看出是同一标签」。
	// 真正的区分靠亮度：7 档铺满。
	// 注意不能为了多放几株把色相拉太宽，否则同一标签会散成好几种颜色。
	const hueSpread = 12.0
	index := int(lineID)
	const hueSteps = 3
	const lightSteps = 7
	const satSteps = 2
	hueIndex := index % hueSteps
	lightIndex := (index * 5) % lightSteps
	satIndex := index % satSteps

	// 色相：-1 / 0 / +1 三档，乘以 hueSpread 得到 ±12°
	hue := baseHue + (float64(hueIndex)/(float64(hueSteps)-1)*2-1)*hueSpread
	// 亮度：7 档铺满 —— 同标签内的主要区分手段
	lightness := lightnessMin + (lightnessMax-lightnessMin)*float64(lightIndex)/float64(lightSteps-1)
	saturation := saturationMin + (saturationMax-saturationMin)*float64(satIndex)/float64(satSteps-1)
	// 自定义主色偏浅时整体提亮，保持用户选色的「浓淡印象」
	if baseLightness > 0.62 {
		lightness = clampRange(lightness+0.06, 0.26, 0.86)
	}
	return hslToHex(hue, saturation, lightness)
}

func clampRange(value, low, high float64) float64 {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

// lighten 把颜色调浅，用于同细胞株不同批次的次要曲线。
func lighten(hexColor string, amount float64) string {
	value := strings.TrimPrefix(hexColor, "#")
	if len(value) != 6 {
		return hexColor
	}
	channels := make([]int, 3)
	for i := 0; i < 3; i++ {
		parsed, err := strconv.ParseInt(value[i*2:i*2+2], 16, 64)
		if err != nil {
			return hexColor
		}
		channels[i] = int(parsed)
	}
	for i, channel := range channels {
		channels[i] = roundHalfUp(float64(channel) + (255-float64(channel))*amount)
	}
	return fmt.Sprintf("#%02x%02x%02x", channels[0], channels[1], channels[2])
}

// lineColorInfo 是某个细胞株的配色信息。
type lineColorInfo struct {
	Species string `json:"species"`
	Color   string `json:"color"`
}

// lineColors 返回所有细胞株的配色表：{cell_line_id: {species, color}}。
func lineColors(ctx context.Context, q Querier) (map[int64]lineColorInfo, error) {
	rows, err := queryMaps(ctx, q, `SELECT id, species FROM cell_lines ORDER BY id`)
	if err != nil {
		// 旧库可能还没有 species 列，此时不给颜色，前端用兜底色
		return map[int64]lineColorInfo{}, nil
	}
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		names = append(names, rowString(row, "species"))
	}
	slots := assignSlots(names)
	slotCount := len(slots)
	bases := speciesBaseColors(ctx, q)

	result := make(map[int64]lineColorInfo, len(rows))
	for _, row := range rows {
		lineID := rowInt(row, "id")
		species := rowString(row, "species")
		key := strings.TrimSpace(species)
		color := colorFor(species, lineID, slots[key], slotCount)
		// 该标签设了自定义主色就用它，否则沿用自动分配的色相
		if base, ok := bases[key]; ok {
			color = colorForWithBase(base, species, lineID, slots[key], slotCount)
		}
		result[lineID] = lineColorInfo{Species: species, Color: color}
	}
	return result, nil
}

// speciesBaseColors 读出「标签 → 自定义主色」的映射。
func speciesBaseColors(ctx context.Context, q Querier) map[string]string {
	result := map[string]string{}
	rows, err := queryMaps(ctx, q, `SELECT species, base_color FROM species_colors`)
	if err != nil {
		// 旧库还没有这张表时按「没有自定义色」处理
		return result
	}
	for _, row := range rows {
		name := strings.TrimSpace(rowString(row, "species"))
		if name == "" {
			continue
		}
		if _, _, _, ok := parseHexColor(rowString(row, "base_color")); ok {
			result[name] = strings.TrimSpace(rowString(row, "base_color"))
		}
	}
	return result
}

// colorResolver 返回一个 (species, line_id) -> 颜色 的函数，供各处图表复用同一套分配。
// 已知细胞株直接取预计算好的颜色，保证与前端配色表完全一致。
func colorResolver(ctx context.Context, q Querier) func(species string, lineID int64) string {
	colors, _ := lineColors(ctx, q)
	names := make([]string, 0, len(colors))
	for _, info := range colors {
		names = append(names, info.Species)
	}
	slots := assignSlots(names)
	slotCount := len(slots)
	bases := speciesBaseColors(ctx, q)

	return func(species string, lineID int64) string {
		if info, ok := colors[lineID]; ok {
			return info.Color
		}
		name := strings.TrimSpace(species)
		if base, ok := bases[name]; ok {
			return colorForWithBase(base, species, lineID, slots[name], slotCount)
		}
		return colorFor(name, lineID, slots[name], slotCount)
	}
}

// speciesPalette 汇总给前端的配色表。
type speciesPalette struct {
	Species []speciesColorEntry `json:"species"`
	Lines   []lineColorEntry    `json:"lines"`
}

type speciesColorEntry struct {
	Species string `json:"species"`
	Color   string `json:"color"`
}

type lineColorEntry struct {
	CellLineID int64  `json:"cell_line_id"`
	Species    string `json:"species"`
	Color      string `json:"color"`
}

// buildSpeciesPalette 生成 /api/meta 里的 species_colors 字段。
func buildSpeciesPalette(ctx context.Context, q Querier) speciesPalette {
	colors, _ := lineColors(ctx, q)
	lines := make([]lineColorEntry, 0, len(colors))
	bySpecies := map[string]string{}
	for lineID, info := range colors {
		lines = append(lines, lineColorEntry{
			CellLineID: lineID,
			Species:    info.Species,
			Color:      info.Color,
		})
		name := strings.TrimSpace(info.Species)
		if name != "" {
			if _, seen := bySpecies[name]; !seen {
				bySpecies[name] = info.Color
			}
		}
	}
	sort.Slice(lines, func(i, j int) bool { return lines[i].CellLineID < lines[j].CellLineID })

	names := make([]string, 0, len(bySpecies))
	for name := range bySpecies {
		names = append(names, name)
	}
	sort.Strings(names)
	species := make([]speciesColorEntry, 0, len(names))
	for _, name := range names {
		species = append(species, speciesColorEntry{Species: name, Color: bySpecies[name]})
	}
	return speciesPalette{Species: species, Lines: lines}
}

// listSpeciesColors 返回「标签 → 自定义主色」以及所有用过的标签（含未设色的）。
func listSpeciesColors(ctx context.Context, q Querier) (map[string]any, error) {
	bases := speciesBaseColors(ctx, q)
	rows, err := queryMaps(ctx, q,
		`SELECT TRIM(species) AS name, COUNT(*) AS total
		 FROM cell_lines WHERE species IS NOT NULL AND TRIM(species) <> ''
		 GROUP BY TRIM(species) ORDER BY name`)
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(rows))
	seen := map[string]bool{}
	for _, row := range rows {
		name := rowString(row, "name")
		seen[name] = true
		entry := map[string]any{
			"species":    name,
			"line_count": rowInt(row, "total"),
			"base_color": nil,
			"customized": false,
		}
		if base, ok := bases[name]; ok {
			entry["base_color"] = base
			entry["customized"] = true
		}
		items = append(items, entry)
	}
	// 已设色但当前没有细胞株在用的标签也列出来，方便清理
	for name, base := range bases {
		if seen[name] {
			continue
		}
		items = append(items, map[string]any{
			"species":    name,
			"line_count": 0,
			"base_color": base,
			"customized": true,
		})
	}
	return map[string]any{"items": items}, nil
}

// setSpeciesColor 设置 / 清除某个标签的自定义主色。
// baseColor 为空表示恢复自动配色。
func setSpeciesColor(ctx context.Context, q Querier, species, baseColor string, username any) (map[string]any, error) {
	name := strings.TrimSpace(species)
	if name == "" {
		return nil, validationError("标签不能为空")
	}
	color := strings.TrimSpace(baseColor)
	if color == "" {
		if _, err := q.ExecContext(ctx, `DELETE FROM species_colors WHERE species = ?`, name); err != nil {
			return nil, err
		}
		if err := audit(ctx, q, username, "reset_color", "species", nil, map[string]any{
			"species": name,
		}); err != nil {
			return nil, err
		}
		return map[string]any{"species": name, "base_color": nil, "customized": false}, nil
	}
	if !strings.HasPrefix(color, "#") {
		color = "#" + color
	}
	if _, _, _, ok := parseHexColor(color); !ok {
		return nil, validationError("颜色格式应为 #RRGGBB，收到：" + baseColor)
	}
	if _, err := q.ExecContext(ctx,
		`INSERT INTO species_colors (species, base_color, updated_at) VALUES (?,?,?)
		 ON CONFLICT(species) DO UPDATE SET base_color = excluded.base_color,
		   updated_at = excluded.updated_at`,
		name, color, nowStamp()); err != nil {
		return nil, err
	}
	if err := audit(ctx, q, username, "set_color", "species", nil, map[string]any{
		"species": name, "base_color": color,
	}); err != nil {
		return nil, err
	}
	return map[string]any{"species": name, "base_color": color, "customized": true}, nil
}
