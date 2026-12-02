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
	name       string
	page       Page
	pages      []Page
	fetchIndex int
	detail     Draft
	fetchErr   error
	detailErr  error
}

func (p *fakeProvider) Name() string {
	if p.name == "" {
		return "fake"
	}
	return p.name
}

func (p *fakeProvider) FetchPage(_ context.Context, _ PageRequest) (Page, error) {
	if p.fetchErr != nil {
		return Page{}, p.fetchErr
	}
	if len(p.pages) > 0 {
		if p.fetchIndex >= len(p.pages) {
			return Page{}, nil
		}
		page := p.pages[p.fetchIndex]
		p.fetchIndex++
		return page, nil
	}
	return p.page, nil
}

func (p *fakeProvider) FetchDetail(_ context.Context, _ string) (Draft, error) {
	return p.detail, p.detailErr
}

type fakeAnnouncementStore struct {
	created bool
	upserts []*announcement.Announcement
}

func (f *fakeAnnouncementStore) Insert(_ context.Context, _ *announcement.Announcement) error {
	return nil
}

func (f *fakeAnnouncementStore) UpsertCollected(_ context.Context, _ string, item *announcement.Announcement) (bson.ObjectID, bool, error) {
	item.ID = bson.NewObjectID()
	f.upserts = append(f.upserts, item)
	return item.ID, f.created, nil
}

func (f *fakeAnnouncementStore) Get(_ context.Context, _ string, _ bson.ObjectID) (*announcement.Announcement, error) {
	return nil, announcement.ErrNotFound
}

func (f *fakeAnnouncementStore) List(_ context.Context, _ string, _ announcement.ListQuery) ([]announcement.ListRow, int64, error) {
	return nil, 0, nil
}

func (f *fakeAnnouncementStore) AdminGet(_ context.Context, _ bson.ObjectID) (*announcement.Announcement, error) {
	return nil, announcement.ErrNotFound
}

func (f *fakeAnnouncementStore) AdminList(_ context.Context, _ announcement.AdminListQuery) ([]announcement.ListRow, int64, error) {
	return nil, 0, nil
}

func (f *fakeAnnouncementStore) ListAll(_ context.Context, _, _ int) ([]announcement.Announcement, error) {
	return nil, nil
}

func (f *fakeAnnouncementStore) UpdateNormalized(_ context.Context, _ bson.ObjectID, _ bson.M) error {
	return nil
}

func (f *fakeAnnouncementStore) SetRemovedAt(_ context.Context, _ string, _ bson.ObjectID, _ time.Time) error {
	return nil
}

func (f *fakeAnnouncementStore) SetImages(_ context.Context, _ string, _ bson.ObjectID, _ []string, _ []bson.ObjectID) error {
	return nil
}

func TestCollectorCreatesNewDraftWithDetail(t *testing.T) {
	store := &fakeAnnouncementStore{created: true}
	service := NewService(announcement.NewService(store, nil, nil))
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
	if item.ExternalID != "a" || item.Title != "详情标题" || item.ContentPreview != "详情正文" {
		t.Fatalf("item = %+v", item)
	}
	if item.Source != "fake" || item.ExtractionStatus != "ok" || item.FansMin != 1000 {
		t.Fatalf("item source/status/fans = %+v", item)
	}
}

func TestCollectorFetchesAllPages(t *testing.T) {
	store := &fakeAnnouncementStore{created: true}
	service := NewService(announcement.NewService(store, nil, nil))
	service.Register(&fakeProvider{
		name: "fake",
		pages: []Page{
			{
				Items:      []Draft{{ExternalID: "a", Title: "A", Content: "A"}},
				NextCursor: "21",
				HasMore:    true,
				Total:      2,
			},
			{
				Items:      []Draft{{ExternalID: "b", Title: "B", Content: "B"}},
				NextCursor: "41",
				HasMore:    false,
				Total:      2,
			},
		},
	})

	result, err := service.Collect(context.Background(), "owner-a", Request{Provider: "fake"})
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if result.Pages != 2 || result.Fetched != 2 || result.Created != 2 {
		t.Fatalf("result = %+v", result)
	}
}

func TestCollectorReportsProgress(t *testing.T) {
	store := &fakeAnnouncementStore{created: true}
	service := NewService(announcement.NewService(store, nil, nil))
	service.Register(&fakeProvider{
		name: "fake",
		page: Page{Items: []Draft{
			{ExternalID: "a", Title: "A", NeedsDetail: true},
			{ExternalID: "b", Title: "B"},
		}, Total: 2},
		detail: Draft{ExternalID: "a", Title: "A", Content: "正文"},
	})

	var snapshots []Progress
	result, err := service.Collect(context.Background(), "owner-a", Request{
		Provider: "fake",
		Progress: func(progress Progress) {
			snapshots = append(snapshots, progress)
		},
	})
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if len(snapshots) == 0 {
		t.Fatal("no progress snapshots")
	}
	first := snapshots[0]
	if first.Status != ProgressRunning {
		t.Fatalf("first progress = %+v", first)
	}
	last := snapshots[len(snapshots)-1]
	if last.Status != ProgressOK || last.Fetched != 2 || last.Created != 2 || last.Failed != 0 {
		t.Fatalf("last progress = %+v", last)
	}
	if last.Page != 1 || last.Total != 2 || last.FinishedAt == nil {
		t.Fatalf("last page/total/finished = %+v", last)
	}
	if result.Created != 2 {
		t.Fatalf("result = %+v", result)
	}
}

func TestCollectorOverwritesExistingDraft(t *testing.T) {
	store := &fakeAnnouncementStore{created: false}
	service := NewService(announcement.NewService(store, nil, nil))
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
	service := NewService(announcement.NewService(store, nil, nil))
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
	service := NewService(announcement.NewService(store, nil, nil))
	service.Register(&fakeProvider{
		name: "fake",
		page: Page{
			Items:      []Draft{{ExternalID: "a", Title: "A", Content: "A"}},
			NextCursor: "21",
			HasMore:    false,
		},
	})
	result, err := service.Collect(context.Background(), "owner-a", Request{Provider: "fake"})
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if result.Pages != 1 || result.Created != 1 {
		t.Fatalf("result = %+v", result)
	}
}
