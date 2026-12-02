package account

import "strings"

// normalizeMatchAudience 把通告里的受众描述归一化到账号枚举。
// 支持多个值，例如 女性向/亲子；空值和“不限”表示不限制。
func normalizeMatchAudience(value string) string {
	parts := splitMatchValues(value)
	if len(parts) == 0 {
		return ""
	}
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if strings.Contains(part, "不限") {
			return ""
		}
		if strings.Contains(part, "泛人群") || strings.Contains(part, "大众") ||
			strings.Contains(part, "全年龄") || strings.Contains(part, "全人群") {
			continue
		}
		switch {
		case strings.Contains(part, "女"):
			part = "女性向"
		case strings.Contains(part, "男"):
			part = "男性向"
		case strings.Contains(part, "亲子"), strings.Contains(part, "家庭"), strings.Contains(part, "家长"):
			part = "亲子"
		case strings.Contains(part, "母婴"), strings.Contains(part, "孕"), strings.Contains(part, "宝妈"):
			part = "母婴"
		case strings.Contains(part, "学生"), strings.Contains(part, "校园"):
			part = "学生"
		case strings.Contains(part, "职场"), strings.Contains(part, "白领"), strings.Contains(part, "上班"):
			part = "职场"
		case strings.Contains(part, "中老年"), strings.Contains(part, "银发"), strings.Contains(part, "老年"):
			part = "中老年"
		case strings.Contains(part, "泛人群"), strings.Contains(part, "大众"),
			strings.Contains(part, "全年龄"), strings.Contains(part, "全人群"):
			part = "泛人群"
		}
		out = appendUnique(out, part)
	}
	return strings.Join(out, "/")
}

// normalizeMatchCityTier 把通告里的城市等级归一化到账号枚举。
// 支持多个值，例如 一线城市/新一线城市；空值和“不限”表示不限制。
func normalizeMatchCityTier(value string) string {
	parts := splitMatchValues(value)
	if len(parts) == 0 {
		return ""
	}
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if strings.Contains(part, "不限") {
			return ""
		}
		if strings.Contains(part, "泛人群") || strings.Contains(part, "大众") ||
			strings.Contains(part, "全年龄") || strings.Contains(part, "全人群") {
			continue
		}
		switch {
		case strings.Contains(part, "新一线"):
			part = "新一线城市"
		case strings.Contains(part, "一线"):
			part = "一线城市"
		case strings.Contains(part, "二线"):
			part = "二线城市"
		case strings.Contains(part, "三线"), strings.Contains(part, "四线"),
			strings.Contains(part, "五线"), strings.Contains(part, "下沉"):
			part = "三线及以下"
		}
		out = appendUnique(out, part)
	}
	return strings.Join(out, "/")
}

func splitMatchValues(value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	parts := strings.FieldsFunc(value, func(r rune) bool {
		switch r {
		case '/', '／', '、', ',', '，', '|', '｜', ';', '；', '+', '＋', '&', '＆', '·', ' ', '\n', '\t':
			return true
		default:
			return false
		}
	})
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func appendUnique(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}
