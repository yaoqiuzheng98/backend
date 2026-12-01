package collector

import (
	"context"
	"errors"
	"testing"
	"time"

	"xhs-pool/internal/announcement"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type fakeProvider struct {
	name      string
	page      Page
	detail    Draft
	fetchErr  error
	detailErr error
}

func (p *fakeProvider) Name() string {
	if p.name == "" {
		return "fake"
	}
	return p.name
}

func (p *fakeProvider) FetchPage(_ context.Context, _ PageRequest) (Page, error) {
	return p.page, p.fetchErr
}

func (p *fakeProvider) FetchDetail(_ context.Context, _ string) (Draft, error) {
	return p.detail, p.detailErr
}

type fakeAnnouncementStore struct {
	existing map[string]bool
	created  bool
	upserts  []*announcement.Announcement
}

func (f *fakeAnnouncementStore) Insert(_ context.Context, _ *announcement.Announcement) error {
	return nil
}

func (f *fakeAnnouncementStore) UpsertCollected(_ context.Context, _ string, item *announcement.Announcement) (bson.ObjectID, bool, error) {
	item.ID = bson.NewObjectID()
	f.upserts = append(f.upserts, item)
	return item.ID, f.created, nil
}

func (f *fakeAnnouncementStore) ExistingExternalIDs(_ context.Context, _, _ string, _ []string) (map[string]bool, error) {
	if f.existing == nil {
		return map[string]bool{}, nil
	}
	return f.existing, nil
}

func (f *fakeAnnouncementStore) Get(_ context.Context, _ string, _ bson.ObjectID) (*announcement.Announcement, error) {
	return nil, announcement.ErrNotFound
}

func (f *fakeAnnouncementStore) List(_ context.Context, _ string, _ announcement.ListQuery) ([]announcement.Announcement, int64, error) {
	return nil, 0, nil
}

func (f *fakeAnnouncementStore) AdminGet(_ context.Context, _ bson.ObjectID) (*announcement.Announcement, error) {
	return nil, announcement.ErrNotFound
}

func (f *fakeAnnouncementStore) AdminList(_ context.Context, _ announcement.AdminListQuery) ([]announcement.Announcement, int64, error) {
	return nil, 0, nil
}

func (f *fakeAnnouncementStore) AddRegistration(_ context.Context, _ string, _, _ bson.ObjectID, _ time.Time, _ string) error {
	return nil
}

func (f *fakeAnnouncementStore) Remove(_ context.Context, _ string, _ bson.ObjectID) error {
	return nil
}

func (f *fakeAnnouncementStore) Complete(_ context.Context, _ string, _ bson.ObjectID) error {
	return nil
}

func (f *fakeAnnouncementStore) ListWithRegistrations(_ context.Context, _ string) ([]announcement.Announcement, error) {
	return nil, nil
}

func (f *fakeAnnouncementStore) SetImages(_ context.Context, _ string, _ bson.ObjectID, _ []string, _ []bson.ObjectID) error {
	return nil
}

func TestCollectorCreatesNewDraftWithDetail(t *testing.T) {
	store := &fakeAnnouncementStore{created: true}
	service := NewService(announcement.NewService(store, nil))
	service.Register(&fakeProvider{
		name: "fake",
		page: Page{
			Items: []Draft{{
				ExternalID:  "a",
				Title:       "列表标题",
				NeedsDetail: true,
			}},
		},
		detail: Draft{
			ExternalID: "a",
			Title:      "详情标题",
			Content:    "详情正文",
			FansMin:    1000,
			Tags:       []string{"母婴"},
		},
	})

	result, err := service.Collect(context.Background(), "owner-a", Request{Provider: "fake"})
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if result.Created != 1 || result.Failed != 0 || result.Fetched != 1 {
		t.Fatalf("result = %+v", result)
	}
	if len(store.upserts) != 1 {
		t.Fatalf("upserts = %d", len(store.upserts))
	}
	item := store.upserts[0]
	if item.ExternalID != "a" || item.Title != "详情标题" || item.Content != "详情正文" {
		t.Fatalf("item = %+v", item)
	}
	if item.Source != "fake" || item.ExtractionStatus != "ok" || item.FansMin != 1000 {
		t.Fatalf("item source/status/fans = %+v", item)
	}
}

func TestCollectorOverwritesExistingDraft(t *testing.T) {
	store := &fakeAnnouncementStore{created: false}
	service := NewService(announcement.NewService(store, nil))
	service.Register(&fakeProvider{
		name:   "fake",
		page:   Page{Items: []Draft{{ExternalID: "a", Title: "旧标题", NeedsDetail: true}}},
		detail: Draft{ExternalID: "a", Title: "新标题", Content: "新正文"},
	})

	result, err := service.Collect(context.Background(), "owner-a", Request{Provider: "fake"})
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if result.Updated != 1 || result.Created != 0 || result.Skipped != 0 {
		t.Fatalf("result = %+v", result)
	}
	if len(store.upserts) != 1 || store.upserts[0].Title != "新标题" {
		t.Fatalf("upserts = %+v", store.upserts)
	}
}

func TestCollectorCountsDetailFailure(t *testing.T) {
	store := &fakeAnnouncementStore{created: true}
	service := NewService(announcement.NewService(store, nil))
	service.Register(&fakeProvider{
		name:      "fake",
		page:      Page{Items: []Draft{{ExternalID: "a", Title: "失败", NeedsDetail: true}}},
		detailErr: errors.New("detail failed"),
	})

	result, err := service.Collect(context.Background(), "owner-a", Request{Provider: "fake"})
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if result.Failed != 1 || result.Created != 0 {
		t.Fatalf("result = %+v", result)
	}
	if len(store.upserts) != 0 {
		t.Fatalf("upserts = %d, want 0", len(store.upserts))
	}
}

func TestCollectorPagination(t *testing.T) {
	store := &fakeAnnouncementStore{created: true}
	service := NewService(announcement.NewService(store, nil))
	service.Register(&fakeProvider{
		name: "fake",
		page: Page{
			Items:      []Draft{{ExternalID: "a", Title: "A", Content: "A"}},
			NextCursor: "21",
			HasMore:    false,
		},
	})
	result, err := service.Collect(context.Background(), "owner-a", Request{Provider: "fake", MaxPages: 3})
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if result.Pages != 1 || result.Created != 1 {
		t.Fatalf("result = %+v", result)
	}
}
