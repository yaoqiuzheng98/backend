package account

import (
	"context"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestNormalizeMatchCriteria(t *testing.T) {
	cases := []struct {
		name     string
		audience string
		city     string
		wantAud  string
		wantCity string
	}{
		{name: "unlimited", audience: "不限", city: "不限", wantAud: "", wantCity: ""},
		{name: "female", audience: "女性", city: "一线", wantAud: "女性向", wantCity: "一线城市"},
		{name: "male", audience: "男性向", city: "新一线城市", wantAud: "男性向", wantCity: "新一线城市"},
		{name: "combined", audience: "", city: "一线/新一线", wantAud: "", wantCity: "一线城市/新一线城市"},
		{name: "general", audience: "泛人群", city: "", wantAud: "", wantCity: ""},
		{name: "general-family", audience: "泛人群/亲子", city: "", wantAud: "亲子", wantCity: ""},
		{name: "multi-audience", audience: "女性向/亲子", city: "", wantAud: "女性向/亲子", wantCity: ""},
		{name: "lower", audience: "", city: "三线及以下", wantAud: "", wantCity: "三线及以下"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeMatchAudience(tc.audience); got != tc.wantAud {
				t.Fatalf("audience = %q, want %q", got, tc.wantAud)
			}
			if got := normalizeMatchCityTier(tc.city); got != tc.wantCity {
				t.Fatalf("city = %q, want %q", got, tc.wantCity)
			}
		})
	}
}

func TestMatchNormalizesAndCapsLimit(t *testing.T) {
	store := &fakeStore{list: []Account{{
		ID:     bson.NewObjectID(),
		Name:   "测试账号",
		Status: "active",
	}}}
	service := NewService(store, nil, nil)

	result, err := service.Match(context.Background(), "owner-a", MatchQuery{
		Audience: "女性",
		CityTier: "一线",
		FansMin:  1000,
		Limit:    100,
	})
	if err != nil {
		t.Fatalf("Match: %v", err)
	}
	if store.matched.Audience != "女性向" || store.matched.CityTier != "一线城市" {
		t.Fatalf("matched query = %+v", store.matched)
	}
	if store.matched.Limit != 50 {
		t.Fatalf("limit = %d, want 50", store.matched.Limit)
	}
	if result.Total != 1 || len(result.Items) != 1 || result.Items[0].Name != "测试账号" {
		t.Fatalf("result = %+v", result)
	}
}
