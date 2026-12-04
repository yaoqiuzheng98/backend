package announcement

import (
	"strconv"
	"strings"
)

// buildSummaryTemplate 用结构化字段生成共享通告摘要，避免直接截断供应商原文。
func buildSummaryTemplate(item *Announcement) string {
	lines := make([]string, 0, 3)

	line := make([]string, 0, 2)
	if brand := strings.TrimSpace(item.Brand); brand != "" {
		line = append(line, "品牌："+brand)
	}
	if product := strings.TrimSpace(item.Product); product != "" {
		line = append(line, "产品："+product)
	}
	if len(line) > 0 {
		lines = append(lines, strings.Join(line, "｜"))
	}

	line = line[:0]
	if category := strings.TrimSpace(item.Category); category != "" {
		line = append(line, "赛道："+category)
	}
	if audience := strings.TrimSpace(item.Audience); audience != "" {
		line = append(line, "受众："+audience)
	}
	if city := strings.TrimSpace(item.City); city != "" {
		line = append(line, "地区："+city)
	}
	if tier := strings.TrimSpace(item.CityTier); tier != "" {
		line = append(line, "城市等级："+tier)
	}
	if len(line) > 0 {
		lines = append(lines, strings.Join(line, "｜"))
	}

	line = line[:0]
	if fans := summaryFans(item.FansMin, item.FansMax); fans != "" {
		line = append(line, "粉丝要求："+fans)
	}
	if format := strings.TrimSpace(item.ContentFormat); format != "" {
		line = append(line, "内容形式："+format)
	}
	if budget := strings.TrimSpace(item.Budget); budget != "" {
		line = append(line, "预算："+budget)
	}
	if deadline := strings.TrimSpace(item.Deadline); deadline != "" {
		line = append(line, "截止时间："+deadline)
	}
	if len(line) > 0 {
		lines = append(lines, strings.Join(line, "｜"))
	}

	return strings.Join(lines, "\n")
}

func summaryFans(min, max int) string {
	switch {
	case min > 0 && max > 0 && min != max:
		return summaryFansValue(min) + "-" + summaryFansValue(max)
	case min > 0 && max > 0:
		return summaryFansValue(min)
	case min > 0:
		return summaryFansValue(min) + "+"
	case max > 0:
		return "≤" + summaryFansValue(max)
	default:
		return ""
	}
}

func summaryFansValue(value int) string {
	if value >= 10000 {
		text := strconv.FormatFloat(float64(value)/10000, 'f', 1, 64)
		text = strings.TrimSuffix(text, ".0")
		return text + "w"
	}
	return strconv.Itoa(value)
}

// applySummaryField 把归一化后的字段覆盖到摘要临时对象上。
func applySummaryField(fields map[string]any, key string, target *string) {
	if value, ok := fields[key].(string); ok {
		*target = value
	}
}
