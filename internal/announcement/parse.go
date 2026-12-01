package announcement

import (
	"regexp"
	"strings"
)

var linkPattern = regexp.MustCompile(`https?://[^\s，。；、,）)\]}>"']+`)

func deriveTitle(content string) string {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimLeft(line, "#-*• \t")
		if line != "" {
			return truncateRunes(line, 60)
		}
	}
	return "未命名通告"
}

func extractLink(content string) string {
	match := linkPattern.FindString(content)
	if match == "" {
		return ""
	}
	return strings.TrimRight(match, "，。；、）)]}>\"'")
}

func truncateRunes(s string, max int) string {
	runes := []rune(strings.TrimSpace(s))
	if len(runes) <= max {
		return string(runes)
	}
	return string(runes[:max]) + "…"
}
