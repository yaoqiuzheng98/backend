package announcement

import (
	"regexp"
	"strconv"
	"strings"
)

// 预算里的数字，支持 100、1,000、1.5w、2万、3k 这类写法。
var budgetNumberPattern = regexp.MustCompile(`([0-9][0-9,]*(?:\.[0-9]+)?)\s*([wW万kK]?)`)

// 佣金比例不是保底金额，先移除 10%、5%-8% 这种百分比。
var budgetPercentPattern = regexp.MustCompile(`[0-9][0-9,]*(?:\.[0-9]+)?\s*%`)

// budgetFloorValue 提取预算里的保底下限，用于「预算降序」排序。
// 区间取最小现金金额，佣金比例和赠品价值不参与排序；没有现金预算按 0 处理。
func budgetFloorValue(budget string) int {
	budget = strings.TrimSpace(budget)
	if budget == "" {
		return 0
	}
	best := 0
	found := false
	segments := strings.FieldsFunc(budget, func(r rune) bool {
		return r == '；' || r == ';'
	})
	for _, segment := range segments {
		segment = strings.TrimSpace(segment)
		if segment == "" {
			continue
		}
		if strings.Contains(segment, "赠品") || strings.Contains(segment, "价值") {
			continue
		}
		if strings.Contains(segment, "佣金") && !strings.Contains(segment, "元") {
			continue
		}
		segment = budgetPercentPattern.ReplaceAllString(segment, "")
		for _, match := range budgetNumberPattern.FindAllStringSubmatch(segment, -1) {
			raw := strings.ReplaceAll(match[1], ",", "")
			value, err := strconv.ParseFloat(raw, 64)
			if err != nil {
				continue
			}
			switch strings.ToLower(match[2]) {
			case "w", "万":
				value *= 10000
			case "k":
				value *= 1000
			}
			amount := int(value)
			if amount <= 0 {
				continue
			}
			if !found || amount < best {
				best = amount
				found = true
			}
		}
	}
	return best
}
