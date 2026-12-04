package taxonomy

import (
	"context"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type fakeStore struct {
	entries []Entry
}

func (f *fakeStore) EnsureIndexes(_ context.Context) error { return nil }

func (f *fakeStore) Seed(_ context.Context, entries []Entry) error {
	f.entries = append(f.entries, entries...)
	return nil
}

func (f *fakeStore) List(_ context.Context, kind string, includeDisabled bool) ([]Entry, error) {
	out := make([]Entry, 0)
	for _, entry := range f.entries {
		if entry.Kind == kind && (includeDisabled || entry.Enabled) {
			out = append(out, entry)
		}
	}
	return out, nil
}

func (f *fakeStore) ListAll(_ context.Context, includeDisabled bool) ([]Entry, error) {
	out := make([]Entry, 0)
	for _, entry := range f.entries {
		if includeDisabled || entry.Enabled {
			out = append(out, entry)
		}
	}
	return out, nil
}

func (f *fakeStore) Get(_ context.Context, id bson.ObjectID) (*Entry, error) {
	for i := range f.entries {
		if f.entries[i].ID == id {
			return &f.entries[i], nil
		}
	}
	return nil, ErrNotFound
}

func (f *fakeStore) Upsert(_ context.Context, entry *Entry) error {
	if err := CleanInput(entry); err != nil {
		return err
	}
	entry.Enabled = true
	f.entries = append(f.entries, *entry)
	return nil
}

func (f *fakeStore) SetEnabled(_ context.Context, _ bson.ObjectID, _ bool) error {
	return nil
}

func newSeededService(t *testing.T) *Service {
	t.Helper()
	store := &fakeStore{}
	service := NewService(store)
	if err := service.Seed(context.Background()); err != nil {
		t.Fatalf("Seed: %v", err)
	}
	return service
}

func TestNormalizeCategory(t *testing.T) {
	service := newSeededService(t)
	cases := map[string]string{
		"足球垂类":     "足球",
		"美食博主":     "美食",
		"颜值博主":     "颜值",
		"体育/亲子运动":  "运动/亲子运动",
		"母婴/育儿":    "母婴/育儿",
		"探店打卡":     "探店",
		"美妆护肤":     "美妆",
		"好物":       "生活",
		"洗护":       "护肤",
		"学生":       "校园",
		"开箱":       "数码",
		"文艺":       "艺术",
		"情侣":       "情感",
		"酒吧":       "美食",
		"文旅":       "旅行",
		"变形金刚":     "潮玩",
		"一个不存在的赛道": "一个不存在的赛道",
	}
	for raw, want := range cases {
		if got := service.Category(context.Background(), raw); got != want {
			t.Errorf("Category(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestNormalizeRegionAndTier(t *testing.T) {
	service := newSeededService(t)
	cases := []struct {
		raw      string
		wantCity string
		wantTier string
	}{
		{"上海市", "上海", TierFirst},
		{"上海/杭州", "上海/杭州", TierFirst + "/" + TierNewFirst},
		{"杭州市", "杭州", TierNewFirst},
		{"全国", "全国", TierUnlimited},
		{"不限", "全国", TierUnlimited},
		{"江门市", "江门", TierThird},
		{"首尔", "首尔", ""},
		{"济州特别自治道", "济州", ""},
		{"一线/新一线", "一线/新一线", TierFirst + "/" + TierNewFirst},
		{"北京/上海/南京/苏州/杭州/宁波/广州/深圳/海北", "北京/上海/南京/苏州/杭州/宁波/广州/深圳/海北", TierFirst + "/" + TierNewFirst + "/" + TierThird},
		{"完全未知城市", "完全未知城市", ""},
	}
	for _, tc := range cases {
		if got := service.City(context.Background(), tc.raw); got != tc.wantCity {
			t.Errorf("City(%q) = %q, want %q", tc.raw, got, tc.wantCity)
		}
		if got := service.CityTier(context.Background(), tc.raw); got != tc.wantTier {
			t.Errorf("CityTier(%q) = %q, want %q", tc.raw, got, tc.wantTier)
		}
	}
}

func TestNormalizeAudienceAndFormat(t *testing.T) {
	service := newSeededService(t)
	if got := service.Audience(context.Background(), "女性用户"); got != "女性向" {
		t.Fatalf("audience = %q", got)
	}
	if got := service.Audience(context.Background(), "女性/亲子"); got != "女性向/亲子" {
		t.Fatalf("audience = %q", got)
	}
	if got := service.ContentFormat(context.Background(), "短视频"); got != "视频" {
		t.Fatalf("format = %q", got)
	}
	if got := service.ContentFormat(context.Background(), "图文+视频"); got != "图文/视频" {
		t.Fatalf("format = %q", got)
	}
	if got := service.ContentFormat(context.Background(), "image_text"); got != "图文" {
		t.Fatalf("format = %q", got)
	}
	if got := service.ContentFormat(context.Background(), "short_video"); got != "视频" {
		t.Fatalf("format = %q", got)
	}
}

func TestBrandAliases(t *testing.T) {
	service := newSeededService(t)
	entry := Entry{
		Kind:    KindBrand,
		Code:    "costco",
		Name:    "开市客",
		Aliases: []string{"Costco", "COSTCO"},
		Enabled: true,
	}
	if err := service.Upsert(context.Background(), &entry); err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	if got := service.Brand(context.Background(), "costco"); got != "开市客" {
		t.Fatalf("brand = %q", got)
	}
	if got := service.Brand(context.Background(), "未知品牌"); got != "未知品牌" {
		t.Fatalf("brand = %q", got)
	}
}

func TestDefaultNames(t *testing.T) {
	names := DefaultNames(KindCategory)
	if len(names) == 0 {
		t.Fatal("category names is empty")
	}
	found := false
	for _, name := range names {
		if name == "美食" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("food not found in %v", names)
	}
}
