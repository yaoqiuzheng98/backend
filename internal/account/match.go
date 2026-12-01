package account

import "strings"

// normalizeMatchAudience 把通告里的受众描述归一化到账号枚举。
// 空值和“不限”表示不限制。
func normalizeMatchAudience(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || strings.Contains(value, "不限") {
		return ""
	}
	if strings.Contains(value, "女") {
		return "女性向"
	}
	if strings.Contains(value, "男") {
		return "男性向"
	}
	return value
}

// normalizeMatchCityTier 把通告里的城市等级归一化到账号枚举。
// 空值和“不限”表示不限制。
func normalizeMatchCityTier(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || strings.Contains(value, "不限") {
		return ""
	}
	switch {
	case strings.Contains(value, "新一线"):
		return "新一线城市"
	case strings.Contains(value, "一线"):
		return "一线城市"
	case strings.Contains(value, "二线"):
		return "二线城市"
	case strings.Contains(value, "三线"), strings.Contains(value, "四线"),
		strings.Contains(value, "五线"), strings.Contains(value, "下沉"):
		return "三线及以下"
	}
	return value
}
