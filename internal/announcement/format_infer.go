package announcement

import "strings"

// inferContentFormat 根据标题/正文补内容形式，只识别明确的「图文」「视频」表述。
func inferContentFormat(text string) string {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" {
		return ""
	}
	// 「视频号」是平台名，不代表笔记形式，先剔除避免误判。
	text = strings.ReplaceAll(text, "视频号", "")
	hasImage := strings.Contains(text, "图文")
	hasVideo := strings.Contains(text, "视频")
	switch {
	case hasImage && hasVideo:
		return "图文/视频"
	case hasVideo:
		return "视频"
	case hasImage:
		return "图文"
	default:
		return ""
	}
}
