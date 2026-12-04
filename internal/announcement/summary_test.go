package announcement

import "testing"

func TestBuildSummaryTemplate(t *testing.T) {
	item := &Announcement{
		Brand:         "某品牌",
		Product:       "某产品",
		Category:      "美食/探店",
		Audience:      "女性向",
		City:          "上海",
		CityTier:      "一线城市",
		FansMin:       5000,
		FansMax:       20000,
		ContentFormat: "图文",
		Budget:        "300 元",
		Deadline:      "2026-12-31 23:59",
	}
	want := "品牌：某品牌｜产品：某产品\n" +
		"赛道：美食/探店｜受众：女性向｜地区：上海｜城市等级：一线城市\n" +
		"粉丝要求：5000-2w｜内容形式：图文｜预算：300 元｜截止时间：2026-12-31 23:59"
	if got := buildSummaryTemplate(item); got != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}

	if got := buildSummaryTemplate(&Announcement{}); got != "" {
		t.Fatalf("empty summary = %q", got)
	}
	if got := buildSummaryTemplate(&Announcement{City: "上海"}); got != "地区：上海" {
		t.Fatalf("partial summary = %q", got)
	}
}
