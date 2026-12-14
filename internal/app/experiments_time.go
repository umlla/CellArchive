package app

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// 培养实验（细胞实验日程）：
// 一个实验 = 实验名 + 备注 + 一组检查时间点。
// 时间点按固定间隔从「首次检查时间」往后推，间隔可以是小时/天/分钟，
// 后续可换成自定义间隔，也可指定某一轮的具体时间。
// 时间一律按服务器本地时间存储为「YYYY-MM-DD HH:MM」。

const (
	intervalUnitHour   = "h"
	intervalUnitDay    = "d"
	intervalUnitMinute = "m"

	minIntervalMinutes = 15
	maxIntervalMinutes = 60 * 24 * 90
	// 自动补点最多往后铺这么多天，避免「间隔 15 分钟」把表铺爆
	horizonDays = 120
	// 自动补点时顺带把下一个时间点也建出来，方便提前看到下一次安排
	lookaheadCount = 1
	// 已完成实验仍保留的未来时间点数量
	doneKeepFuture = 0
	// 提前提醒窗口：3 天内显示「明天 / X 天后」
	windowDays = 3
)

var intervalUnitLabels = map[string]string{
	intervalUnitHour:   "小时",
	intervalUnitDay:    "天",
	intervalUnitMinute: "分钟",
}

var experimentStatusLabels = map[string]string{
	"active":  "进行中",
	"paused":  "已暂停",
	"done":    "已完成",
	"aborted": "已终止",
}

var checkKindLabels = map[string]string{
	"schedule": "计划检查",
	"manual":   "手动加点",
	"custom":   "自定义间隔",
	"followup": "补检查",
}

const checkKindDefault = "schedule"

var checkpointStateLabels = map[string]string{
	"overdue":   "已逾期",
	"due":       "待检查",
	"upcoming":  "即将到点",
	"scheduled": "计划中",
	"done":      "已完成",
}

const dateTimeLayout = "2006-01-02 15:04"

// nowMinute 当前时间，精确到分钟（与 Python 版一致）
func nowMinute() time.Time {
	return time.Now().Truncate(time.Minute)
}

func formatDateTime(value time.Time) string {
	return value.Format(dateTimeLayout)
}

// parseDateTime 解析时间：接受 'YYYY-MM-DD HH:MM'、ISO、只给日期（取当前时刻）、epoch 毫秒
func parseDateTime(value any, field string) (time.Time, error) {
	switch typed := value.(type) {
	case time.Time:
		return typed.Truncate(time.Minute), nil
	case float64, float32, int, int64, int32:
		number, _ := asFloat(value)
		// 前端日期选择器直接传时间戳（毫秒）
		if math.Abs(number) > 1e11 {
			number = number / 1000
		}
		return time.Unix(int64(number), 0).Truncate(time.Minute), nil
	}
	text := strings.TrimSpace(asString(value))
	if text == "" {
		return time.Time{}, validationError(field + "不能为空")
	}
	// 先走 ISO 解析（兼容 'YYYY-MM-DDTHH:MM:SS' 和 'YYYY-MM-DD HH:MM'）
	for _, layout := range []string{
		"2006-01-02T15:04:05", "2006-01-02T15:04", dateTimeLayout,
		"2006-01-02 15:04:05", "2006-01-02T15:04:05Z07:00",
	} {
		if parsed, err := time.ParseInLocation(layout, text, time.Local); err == nil {
			return parsed.Truncate(time.Minute), nil
		}
	}
	if len([]rune(text)) == 10 {
		// 只给日期：沿用当前时刻
		if day, err := time.ParseInLocation("2006-01-02", text, time.Local); err == nil {
			now := nowMinute()
			return time.Date(day.Year(), day.Month(), day.Day(),
				now.Hour(), now.Minute(), 0, 0, time.Local), nil
		}
	}
	return time.Time{}, validationError(fmt.Sprintf("%s格式无法识别：%s（应为 YYYY-MM-DD HH:MM）", field, text))
}

// intervalMinutes 把「数值 + 单位」换算成分钟并校验范围
func intervalMinutes(value any, unit any, field string) (int64, error) {
	unitText := strings.TrimSpace(asString(unit))
	if _, ok := intervalUnitLabels[unitText]; !ok {
		return 0, validationError(field + "单位必须是 h（小时）/ d（天）/ m（分钟）")
	}
	number, ok := asFloat(value)
	if !ok {
		return 0, validationError(field + "必须是数字")
	}
	factor := map[string]float64{intervalUnitHour: 60, intervalUnitDay: 1440, intervalUnitMinute: 1}[unitText]
	minutes := number * factor
	if math.Abs(minutes-math.Round(minutes)) > 1e-6 {
		return 0, validationError(field + "最多精确到分钟")
	}
	result := int64(math.Round(minutes))
	if result < minIntervalMinutes {
		return 0, validationError(fmt.Sprintf("%s不能小于 %d 分钟", field, minIntervalMinutes))
	}
	if result > maxIntervalMinutes {
		return 0, validationError(field + "不能超过 90 天")
	}
	return result, nil
}

// formatNumberG 模仿 Python 的 :g 格式：整数不带小数点
func formatNumberG(value float64) string {
	if value == math.Trunc(value) {
		return strconv.FormatInt(int64(value), 10)
	}
	return strconv.FormatFloat(value, 'f', -1, 64)
}

// intervalText 间隔文案：24h → 「24h（1d · 每 24 小时）」；2d → 「2d（每 2 天）」
func intervalText(value any, unit string) string {
	number, ok := asFloat(value)
	if !ok || number == 0 {
		return "未设置"
	}
	text := formatNumberG(number)
	switch unit {
	case intervalUnitDay:
		return fmt.Sprintf("%sd（每 %s 天）", text, text)
	case intervalUnitMinute:
		return fmt.Sprintf("%sm（每 %s 分钟）", text, text)
	}
	if number >= 24 && math.Mod(number, 24) == 0 {
		return fmt.Sprintf("%sh（%sd · 每 %s 小时）", text, formatNumberG(number/24), text)
	}
	return fmt.Sprintf("%sh（每 %s 小时）", text, text)
}

// humanGap 把时间差写成人话：还有 25 分钟 / 还有 9 天 / 已过计划时间 3 小时
//
//   - 按天计算的实验：超过 1 天时按「日历天数」算，11-14 到 11-23 始终是 9 天；
//   - 按小时计算的实验：始终显示小时数，超过 72 小时时补一个天数；
//   - 过了计划时间不说「逾期」：计划时间只是提醒，实验什么时候做由人决定。
func humanGap(due, now time.Time, intervalUnit string) string {
	seconds := due.Sub(now).Seconds()
	past := seconds < 0
	if past {
		seconds = -seconds
	}
	minutes := int64(seconds / 60)
	prefix := "还有"
	if past {
		prefix = "已过计划时间"
	}

	if intervalUnit == intervalUnitHour {
		if minutes < 60 {
			return fmt.Sprintf("%s %d 分钟", prefix, minutes)
		}
		hours := int64(math.Round(float64(minutes) / 60))
		if hours >= 72 {
			return fmt.Sprintf("%s %d 小时（%d 天）", prefix, hours, hours/24)
		}
		return fmt.Sprintf("%s %d 小时", prefix, hours)
	}

	// 日历天数：已过计划时间时 due 在前，否则 now 在前
	earlier, later := due, now
	if past {
		earlier, later = now, due
	}
	dayDiff := daysBetween(earlier, later)
	var text string
	switch {
	case dayDiff >= 1:
		text = fmt.Sprintf("%d 天", dayDiff)
	case minutes < 60:
		text = fmt.Sprintf("%d 分钟", minutes)
	default:
		text = fmt.Sprintf("%d 小时", int64(math.Round(float64(minutes)/60)))
	}
	return prefix + " " + text
}

// daysBetween 两个时刻之间相差的日历天数（按日期算，不看时分）
func daysBetween(earlier, later time.Time) int {
	start := time.Date(earlier.Year(), earlier.Month(), earlier.Day(), 0, 0, 0, 0, time.Local)
	end := time.Date(later.Year(), later.Month(), later.Day(), 0, 0, 0, 0, time.Local)
	return int(math.Round(end.Sub(start).Hours() / 24))
}

// spanText 把一段时长写成「2 天 6 小时」/「18 小时」/「45 分钟」
func spanText(minutes *int64) string {
	if minutes == nil {
		return ""
	}
	value := *minutes
	if value < 0 {
		value = 0
	}
	if value < 60 {
		return fmt.Sprintf("%d 分钟", value)
	}
	days := value / 1440
	rest := value % 1440
	hours := rest / 60
	mins := rest % 60
	parts := []string{}
	if days > 0 {
		parts = append(parts, fmt.Sprintf("%d 天", days))
	}
	if hours > 0 {
		parts = append(parts, fmt.Sprintf("%d 小时", hours))
	}
	if mins > 0 && days == 0 {
		parts = append(parts, fmt.Sprintf("%d 分钟", mins))
	}
	if len(parts) == 0 {
		return "0 分钟"
	}
	return strings.Join(parts, " ")
}

// relDayLabel 「今天 / 明天 / 后天 / 昨天 / X 天后 / MM-DD」
func relDayLabel(dueDate, today time.Time) string {
	delta := daysBetween(today, dueDate)
	switch {
	case delta == 0:
		return "今天"
	case delta == 1:
		return "明天"
	case delta == 2:
		return "后天"
	case delta == -1:
		return "昨天"
	case delta < 0:
		return fmt.Sprintf("%d 天前", -delta)
	case delta <= 6:
		return fmt.Sprintf("%d 天后", delta)
	}
	return dueDate.Format("01-02")
}

var weekdayLabels = [7]string{"日", "一", "二", "三", "四", "五", "六"}

func weekdayLabel(day time.Time) string {
	return "周" + weekdayLabels[int(day.Weekday())]
}

// dueLabel 提醒里直接显示「哪一天几点」：今天 09:00 / 明天 10:30 / 11-18 周三 14:00
func dueLabel(due, now time.Time) string {
	clock := due.Format("15:04")
	delta := daysBetween(now, due)
	switch delta {
	case 0:
		return "今天 " + clock
	case 1:
		return "明天 " + clock
	case -1:
		return "昨天 " + clock
	}
	if due.Year() == now.Year() {
		return fmt.Sprintf("%s %s %s", due.Format("01-02"), weekdayLabel(due), clock)
	}
	return fmt.Sprintf("%s %s %s", due.Format("2006-01-02"), weekdayLabel(due), clock)
}

// checkpointState 检查点的展示状态。
// 「计划时间」只是提醒「这天该做了」，不是承诺，所以过了计划时间
// 只算「待检查」，不算逾期 —— 逾期会让人误以为做错了什么。
func checkpointState(due, now time.Time, done bool) string {
	if done {
		return "done"
	}
	if !due.After(now.Add(24 * time.Hour)) {
		return "due"
	}
	if due.Sub(now) <= time.Duration(windowDays)*24*time.Hour {
		return "upcoming"
	}
	return "scheduled"
}
