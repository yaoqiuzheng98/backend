package announcement

import "testing"

func TestDeriveTitle(t *testing.T) {
	cases := []struct {
		content string
		want    string
	}{
		{"# 品牌合作\n正文内容", "品牌合作"},
		{"\n\n第一条有效内容\n第二条", "第一条有效内容"},
		{"- 招募美妆博主", "招募美妆博主"},
		{"", "未命名通告"},
	}
	for _, tc := range cases {
		if got := deriveTitle(tc.content); got != tc.want {
			t.Errorf("deriveTitle(%q) = %q, want %q", tc.content, got, tc.want)
		}
	}
}

func TestExtractLink(t *testing.T) {
	cases := []struct {
		content string
		want    string
	}{
		{"报名链接：https://example.com/note/1，截止周五", "https://example.com/note/1"},
		{"no link here", ""},
		{"（https://example.com/a）", "https://example.com/a"},
	}
	for _, tc := range cases {
		if got := extractLink(tc.content); got != tc.want {
			t.Errorf("extractLink(%q) = %q, want %q", tc.content, got, tc.want)
		}
	}
}
