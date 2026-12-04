package announcement

import "testing"

func TestInferContentFormat(t *testing.T) {
	cases := map[string]string{
		"小红书图文合作": "图文",
		"短视频拍摄":   "视频",
		"图文/视频均可": "图文/视频",
		"同步视频号":   "",
		"":        "",
	}
	for text, want := range cases {
		if got := inferContentFormat(text); got != want {
			t.Errorf("inferContentFormat(%q) = %q, want %q", text, got, want)
		}
	}
}
