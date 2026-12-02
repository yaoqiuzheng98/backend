package account

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"xhs-pool/internal/platform/redbook"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type fakeSearcher struct {
	users   []redbook.User
	err     error
	keyword string
}

func (f *fakeSearcher) SearchUsers(_ context.Context, keyword string) ([]redbook.User, error) {
	f.keyword = keyword
	return f.users, f.err
}

type fakeStore struct {
	existing  *Account
	getItem   *Account
	inserted  *Account
	deleted   *Account
	list      []Account
	matched   MatchQuery
	active    bool
	findErr   error
	insertErr error
	listErr   error
}

func (f *fakeStore) FindExisting(_ context.Context, _, _, _ string) (*Account, error) {
	if f.findErr != nil {
		return nil, f.findErr
	}
	return f.existing, nil
}

func (f *fakeStore) Insert(_ context.Context, acc *Account) error {
	if f.insertErr != nil {
		return f.insertErr
	}
	acc.ID = bson.NewObjectID()
	f.inserted = acc
	return nil
}

func (f *fakeStore) List(_ context.Context, _ string, _ ListQuery) ([]Account, int64, error) {
	if f.listErr != nil {
		return nil, 0, f.listErr
	}
	return f.list, int64(len(f.list)), nil
}

func (f *fakeStore) ListForSync(_ context.Context, _ string) ([]Account, error) {
	return f.list, nil
}

func (f *fakeStore) ListActiveForMatch(_ context.Context, _ string) ([]Account, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.list, nil
}

func (f *fakeStore) Match(_ context.Context, _ string, query MatchQuery) ([]Account, int64, error) {
	f.matched = query
	if f.listErr != nil {
		return nil, 0, f.listErr
	}
	return f.list, int64(len(f.list)), nil
}

func (f *fakeStore) IsActive(_ context.Context, _ string, _ bson.ObjectID) (bool, error) {
	return f.active, nil
}

func (f *fakeStore) FindByIDs(_ context.Context, _ string, _ []bson.ObjectID) ([]Account, error) {
	return f.list, nil
}

func (f *fakeStore) Get(_ context.Context, _ string, id bson.ObjectID) (*Account, error) {
	if f.getItem == nil || f.getItem.ID != id {
		return nil, ErrNotFound
	}
	return f.getItem, nil
}

func (f *fakeStore) Delete(_ context.Context, _ string, id bson.ObjectID) (*Account, error) {
	if f.getItem == nil || f.getItem.ID != id {
		return nil, ErrNotFound
	}
	item := *f.getItem
	f.deleted = &item
	return &item, nil
}

func (f *fakeStore) Update(_ context.Context, _ string, id bson.ObjectID, fields bson.M) (*Account, error) {
	if f.getItem == nil || f.getItem.ID != id {
		return nil, ErrNotFound
	}
	if value, ok := fields["name"].(string); ok {
		f.getItem.Name = value
	}
	if value, ok := fields["category"].(string); ok {
		f.getItem.Category = value
	}
	if value, ok := fields["audience"].(string); ok {
		f.getItem.Audience = value
	}
	if value, ok := fields["city_tier"].(string); ok {
		f.getItem.CityTier = value
	}
	if value, ok := fields["tags"].([]string); ok {
		f.getItem.Tags = value
	}
	if value, ok := fields["note"].(string); ok {
		f.getItem.Note = value
	}
	if value, ok := fields["status"].(string); ok {
		f.getItem.Status = value
	}
	return f.getItem, nil
}

type fakeAvatarStore struct {
	id          bson.ObjectID
	saved       []byte
	contentType string
	sourceURL   string
	deleted     bool
	saveErr     error
}

func (f *fakeAvatarStore) Save(_ context.Context, data []byte, contentType, sourceURL string) (bson.ObjectID, error) {
	if f.saveErr != nil {
		return bson.NilObjectID, f.saveErr
	}
	f.id = bson.NewObjectID()
	f.saved = append([]byte(nil), data...)
	f.contentType = contentType
	f.sourceURL = sourceURL
	return f.id, nil
}

func (f *fakeAvatarStore) Get(_ context.Context, _ bson.ObjectID) (*Avatar, error) {
	return nil, ErrAvatarNotFound
}

func (f *fakeAvatarStore) Delete(_ context.Context, id bson.ObjectID) error {
	f.deleted = true
	f.id = id
	return nil
}

func TestSearchBuildsCandidates(t *testing.T) {
	searcher := &fakeSearcher{users: []redbook.User{
		{
			ID:        "5d35112f000000001203b85e",
			RedID:     "847449374",
			Name:      "Miss.心想事橙",
			Fans:      "857",
			NoteCount: redbook.FlexInt(582),
			XsecToken: "secret-token",
			Exact:     true,
		},
		{
			ID:    "66ad116a000000001d0200fb",
			RedID: "42949968469",
			Name:  "用户7937847449",
			Fans:  "2.5w",
		},
		{
			ID:    "5d35112f000000001203b85e",
			RedID: "847449374",
			Name:  "重复结果",
		},
		{
			ID:   "missing-red-id",
			Name: "没有小红书号",
		},
	}}

	service := NewService(&fakeStore{}, searcher, nil)
	items, err := service.Search(context.Background(), "847449374")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if searcher.keyword != "847449374" {
		t.Fatalf("keyword = %q", searcher.keyword)
	}
	if len(items) != 2 {
		t.Fatalf("len(items) = %d, want 2", len(items))
	}
	if !items[0].Exact || items[0].UserID != "5d35112f000000001203b85e" {
		t.Fatalf("first candidate = %+v", items[0])
	}
	if items[1].Fans != 25000 {
		t.Fatalf("fuzzy fans = %d, want 25000", items[1].Fans)
	}
}

func TestSearchWrapsUpstreamError(t *testing.T) {
	service := NewService(&fakeStore{}, &fakeSearcher{err: errors.New("session expired")}, nil)

	_, err := service.Search(context.Background(), "847449374")
	var upstream *UpstreamError
	if !errors.As(err, &upstream) {
		t.Fatalf("err = %v, want UpstreamError", err)
	}
}

func TestImportStoresAccount(t *testing.T) {
	searcher := &fakeSearcher{users: []redbook.User{
		{
			ID:        "5d35112f000000001203b85e",
			RedID:     "847449374",
			Name:      "Miss.心想事橙",
			Fans:      "857",
			NoteCount: redbook.FlexInt(582),
			XsecToken: "secret-token",
			Image:     "https://example.com/avatar.jpg",
		},
	}}
	store := &fakeStore{}
	service := NewService(store, searcher, nil)

	acc, err := service.Import(context.Background(), "owner-a", "5d35112f000000001203b85e", "847449374")
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if store.inserted == nil {
		t.Fatal("account was not inserted")
	}
	if store.inserted.XsecToken != "secret-token" {
		t.Fatalf("xsec_token not stored")
	}
	if store.inserted.Fans != 857 {
		t.Fatalf("fans = %d, want 857", store.inserted.Fans)
	}
	if store.inserted.Status != "active" || store.inserted.Source != "import" {
		t.Fatalf("status/source = %s/%s", store.inserted.Status, store.inserted.Source)
	}
	if acc.ID == "" {
		t.Fatal("public account ID is empty")
	}
	if acc.Fans != 857 || acc.NoteCount != 582 {
		t.Fatalf("public account = %+v", acc)
	}
}

func TestImportStoresAvatar(t *testing.T) {
	imageServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("fake-png-data"))
	}))
	defer imageServer.Close()

	searcher := &fakeSearcher{users: []redbook.User{
		{
			ID:    "5d35112f000000001203b85e",
			RedID: "847449374",
			Name:  "Miss.心想事橙",
			Image: imageServer.URL + "/avatar.png",
		},
	}}
	store := &fakeStore{}
	avatars := &fakeAvatarStore{}
	service := NewService(store, searcher, avatars)

	item, err := service.Import(context.Background(), "owner-a", "5d35112f000000001203b85e", "847449374")
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if avatars.id.IsZero() || string(avatars.saved) != "fake-png-data" {
		t.Fatalf("avatar not saved: %+v", avatars)
	}
	if avatars.contentType != "image/png" {
		t.Fatalf("content type = %q", avatars.contentType)
	}
	if !strings.HasPrefix(store.inserted.Avatar, "/api/avatars/") {
		t.Fatalf("avatar = %q", store.inserted.Avatar)
	}
	if store.inserted.AvatarFileID.IsZero() || store.inserted.AvatarSize == 0 {
		t.Fatalf("avatar metadata = %+v", store.inserted)
	}
	if !strings.HasPrefix(item.Avatar, "/api/avatars/") {
		t.Fatalf("public avatar = %q", item.Avatar)
	}
}

func TestImportAvatarFailureFallsBackToURL(t *testing.T) {
	imageServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.NotFound(w, nil)
	}))
	defer imageServer.Close()

	avatarURL := imageServer.URL + "/missing.png"
	searcher := &fakeSearcher{users: []redbook.User{
		{ID: "5d35112f000000001203b85e", RedID: "847449374", Name: "Miss.心想事橙", Image: avatarURL},
	}}
	store := &fakeStore{}
	avatars := &fakeAvatarStore{}
	service := NewService(store, searcher, avatars)

	item, err := service.Import(context.Background(), "owner-a", "5d35112f000000001203b85e", "847449374")
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if avatars.id != bson.NilObjectID {
		t.Fatal("avatar should not be saved")
	}
	if item.Avatar != avatarURL {
		t.Fatalf("avatar = %q, want fallback URL", item.Avatar)
	}
}

func TestImportNotFound(t *testing.T) {
	searcher := &fakeSearcher{users: []redbook.User{
		{ID: "other-id", RedID: "847449374", Name: "别人"},
	}}
	service := NewService(&fakeStore{}, searcher, nil)

	_, err := service.Import(context.Background(), "owner-a", "5d35112f000000001203b85e", "847449374")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestImportDuplicate(t *testing.T) {
	existingID := bson.NewObjectID()
	searcher := &fakeSearcher{users: []redbook.User{
		{ID: "5d35112f000000001203b85e", RedID: "847449374", Name: "Miss.心想事橙"},
	}}
	store := &fakeStore{existing: &Account{ID: existingID, RedID: "847449374", UserID: "5d35112f000000001203b85e"}}
	service := NewService(store, searcher, nil)

	_, err := service.Import(context.Background(), "owner-a", "5d35112f000000001203b85e", "847449374")
	var duplicate *AlreadyImportedError
	if !errors.As(err, &duplicate) {
		t.Fatalf("err = %v, want AlreadyImportedError", err)
	}
	if duplicate.AccountID != existingID.Hex() {
		t.Fatalf("account_id = %q, want %q", duplicate.AccountID, existingID.Hex())
	}
}

func TestListNormalizesPaginationAndHidesToken(t *testing.T) {
	id := bson.NewObjectID()
	store := &fakeStore{list: []Account{
		{
			ID:        id,
			RedID:     "847449374",
			UserID:    "5d35112f000000001203b85e",
			Name:      "Miss.心想事橙",
			Fans:      857,
			XsecToken: "secret-token",
		},
	}}
	service := NewService(store, &fakeSearcher{}, nil)

	out, err := service.List(context.Background(), "owner-a", ListQuery{Page: 0, PageSize: 100})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if out.Page != 1 || out.PageSize != 50 {
		t.Fatalf("pagination = %d/%d, want 1/50", out.Page, out.PageSize)
	}
	if out.Total != 1 || len(out.Items) != 1 {
		t.Fatalf("total/items = %d/%d, want 1/1", out.Total, len(out.Items))
	}
	if out.Items[0].ID != id.Hex() {
		t.Fatalf("public ID = %q, want %q", out.Items[0].ID, id.Hex())
	}
}

func TestDeleteAccount(t *testing.T) {
	id := bson.NewObjectID()
	avatarID := bson.NewObjectID()
	store := &fakeStore{getItem: &Account{ID: id, Name: "待删除", Status: "active", AvatarFileID: avatarID}}
	avatars := &fakeAvatarStore{}
	service := NewService(store, nil, avatars)

	if err := service.Delete(context.Background(), "owner-a", id.Hex()); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if store.deleted == nil || store.deleted.ID != id {
		t.Fatalf("deleted = %+v", store.deleted)
	}
	if !avatars.deleted || avatars.id != avatarID {
		t.Fatalf("avatar deleted=%v id=%s", avatars.deleted, avatars.id.Hex())
	}

	if err := service.Delete(context.Background(), "owner-a", "bad-id"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("invalid id err = %v, want ErrNotFound", err)
	}
	missing := bson.NewObjectID()
	if err := service.Delete(context.Background(), "owner-a", missing.Hex()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing id err = %v, want ErrNotFound", err)
	}
}

func TestUpdateAccount(t *testing.T) {
	id := bson.NewObjectID()
	store := &fakeStore{getItem: &Account{ID: id, Name: "旧名称", Status: "active"}}
	service := NewService(store, nil, nil)

	name := "新名称"
	tags := []string{"美妆", "美妆", " 母婴 "}
	note := "备注"
	updated, err := service.Update(context.Background(), "owner-a", id.Hex(), UpdateInput{
		Name: &name,
		Tags: &tags,
		Note: &note,
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Name != "新名称" || updated.Note != "备注" {
		t.Fatalf("updated = %+v", updated)
	}
	if len(updated.Tags) != 2 || updated.Tags[0] != "美妆" || updated.Tags[1] != "母婴" {
		t.Fatalf("tags = %+v", updated.Tags)
	}

	empty := "  "
	if _, err := service.Update(context.Background(), "owner-a", id.Hex(), UpdateInput{Name: &empty}); !errors.Is(err, ErrNameRequired) {
		t.Fatalf("empty name err = %v, want ErrNameRequired", err)
	}

	tooMany := make([]string, 11)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("tag%d", i)
	}
	if _, err := service.Update(context.Background(), "owner-a", id.Hex(), UpdateInput{Tags: &tooMany}); !errors.Is(err, ErrTooManyTags) {
		t.Fatalf("too many tags err = %v, want ErrTooManyTags", err)
	}
}
