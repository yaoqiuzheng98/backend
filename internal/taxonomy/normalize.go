package taxonomy

import (
	"crypto/sha1"
	"encoding/hex"
	"sort"
	"strings"
	"unicode"
)

func DefaultCode(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	ascii := true
	for _, r := range name {
		if r > unicode.MaxASCII {
			ascii = false
			break
		}
	}
	if ascii {
		var b strings.Builder
		for _, r := range strings.ToLower(name) {
			switch {
			case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
				b.WriteRune(r)
			case r == ' ' || r == '-' || r == '_':
				b.WriteRune('-')
			}
		}
		code := strings.Trim(b.String(), "-")
		if code != "" && len(code) <= 64 {
			return code
		}
	}
	sum := sha1.Sum([]byte(name))
	return "t_" + hex.EncodeToString(sum[:])[:12]
}

func toHalfWidth(value string) string {
	var b strings.Builder
	for _, r := range value {
		switch {
		case r >= 0xFF01 && r <= 0xFF5E:
			b.WriteRune(r - 0xFEE0)
		case r == 0x3000:
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func canonicalKey(kind, value string) string {
	value = strings.ToLower(toHalfWidth(strings.TrimSpace(value)))
	var b strings.Builder
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	key := b.String()
	for _, suffix := range kindSuffixes(kind) {
		trimmed := strings.TrimSuffix(key, suffix)
		if trimmed != key && trimmed != "" {
			key = trimmed
		}
	}
	return key
}

func kindSuffixes(kind string) []string {
	switch kind {
	case KindRegion:
		return []string{"特别行政区", "自治区", "地区", "城市", "省", "市"}
	case KindCityTier:
		return []string{"城市", "市场", "级别"}
	case KindCategory:
		return []string{"博主", "达人", "垂类", "领域", "类型", "赛道", "方向", "内容", "类", "向"}
	case KindAudience:
		return []string{"群体", "受众", "人群", "用户", "粉丝", "类型", "向"}
	case KindContentFormat:
		return []string{"内容", "形式", "类型", "笔记", "种草", "类"}
	case KindBrand:
		return []string{"品牌", "官方"}
	default:
		return nil
	}
}

func splitValues(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		switch r {
		case '/', '／', '、', ',', '，', '|', '｜', ';', '；', '+', '＋', '&', '＆', '·', '-', '—', '–', '\n', '\t', ' ':
			return true
		default:
			return false
		}
	})
	out := make([]string, 0, len(parts))
	seen := make(map[string]bool, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" || seen[part] {
			continue
		}
		seen[part] = true
		out = append(out, part)
	}
	return out
}

type matcher struct {
	entry Entry
	keys  []string
}

func buildMatchers(entries []Entry, kind string) (map[string]Entry, []matcher) {
	exact := make(map[string]Entry, len(entries))
	list := make([]matcher, 0, len(entries))
	for _, entry := range entries {
		values := make([]string, 0, len(entry.Aliases)+2)
		values = append(values, entry.Name, entry.Code)
		values = append(values, entry.Aliases...)

		item := matcher{entry: entry}
		seen := make(map[string]bool, len(values))
		for _, value := range values {
			key := canonicalKey(kind, value)
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			item.keys = append(item.keys, key)
			if _, exists := exact[key]; !exists {
				exact[key] = entry
			}
		}
		if len(item.keys) > 0 {
			list = append(list, item)
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		return longestKey(list[i].keys) > longestKey(list[j].keys)
	})
	return exact, list
}

func longestKey(keys []string) int {
	longest := 0
	for _, key := range keys {
		if length := len([]rune(key)); length > longest {
			longest = length
		}
	}
	return longest
}

func matchToken(kind, token string, exact map[string]Entry, list []matcher) (Entry, bool) {
	key := canonicalKey(kind, token)
	if key == "" {
		return Entry{}, false
	}
	if entry, ok := exact[key]; ok {
		return entry, true
	}
	for _, item := range list {
		for _, candidate := range item.keys {
			if len([]rune(candidate)) >= 2 && strings.Contains(key, candidate) {
				return item.entry, true
			}
		}
	}
	return Entry{}, false
}

func normalizeWithMatchers(kind, raw string, exact map[string]Entry, list []matcher) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	tokens := splitValues(raw)
	if len(tokens) == 0 {
		return raw
	}
	multi := kind == KindCategory || kind == KindAudience
	out := make([]string, 0, len(tokens))
	seen := make(map[string]bool, len(tokens))
	for _, token := range tokens {
		values := []string{token}
		if multi {
			if entries := matchAll(kind, token, exact, list); len(entries) > 0 {
				values = values[:0]
				for _, entry := range entries {
					values = append(values, entry.Name)
				}
			}
		} else if entry, ok := matchToken(kind, token, exact, list); ok {
			values = []string{entry.Name}
		}
		for _, value := range values {
			if seen[value] {
				continue
			}
			seen[value] = true
			out = append(out, value)
			if len(out) >= 12 {
				return strings.Join(out, "/")
			}
		}
	}
	return strings.Join(out, "/")
}

// matchAll 用于赛道/受众这类可能由多个词组合成的字段。
// 精确命中时只返回精确项；否则返回所有包含关系命中的项。
func matchAll(kind, token string, exact map[string]Entry, list []matcher) []Entry {
	key := canonicalKey(kind, token)
	if key == "" {
		return nil
	}
	if entry, ok := exact[key]; ok {
		return []Entry{entry}
	}
	out := make([]Entry, 0, 2)
	seen := make(map[string]bool, 2)
	for _, item := range list {
		if seen[item.entry.Code] {
			continue
		}
		for _, candidate := range item.keys {
			if len([]rune(candidate)) >= 2 && strings.Contains(key, candidate) {
				seen[item.entry.Code] = true
				out = append(out, item.entry)
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Sort == out[j].Sort {
			return out[i].Name < out[j].Name
		}
		return out[i].Sort < out[j].Sort
	})
	return out
}

func sortTiers(tiers []string) []string {
	seen := make(map[string]bool, len(tiers))
	out := make([]string, 0, len(tiers))
	for _, tier := range tiers {
		tier = strings.TrimSpace(tier)
		if tier == "" || seen[tier] {
			continue
		}
		if tier == TierUnlimited {
			return []string{TierUnlimited}
		}
		seen[tier] = true
		out = append(out, tier)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return tierRank(out[i]) < tierRank(out[j])
	})
	return out
}

func tierRank(tier string) int {
	switch tier {
	case TierFirst:
		return 1
	case TierNewFirst:
		return 2
	case TierSecond:
		return 3
	case TierThird:
		return 4
	case TierUnlimited:
		return 5
	default:
		return 99
	}
}
