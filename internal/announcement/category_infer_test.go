package announcement

import "testing"

func TestInferCategory(t *testing.T) {
	cases := map[string]string{
		"周末探店这家火锅店": "探店/美食",
		"酒店亲子房体验":   "旅行/亲子",
		"学生党平价穿搭分享": "穿搭/校园",
		"新品手机开箱":    "数码",
		"":          "",
		"随手拍":       "",
	}
	for text, want := range cases {
		if got := inferCategory(text); got != want {
			t.Errorf("inferCategory(%q) = %q, want %q", text, got, want)
		}
	}
}
