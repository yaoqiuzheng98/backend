package announcement

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"xhs-pool/internal/platform/deepseek"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type fakeExtractor struct {
	out   deepseek.Extraction
	err   error
	model string
}

func (f *fakeExtractor) Extract(_ context.Context, _ string) (deepseek.Extraction, error) {
	return f.out, f.err
}

func (f *fakeExtractor) ModelName() string {
	return f.model
}

type fakeStore struct {
	inserted      *Announcement
	upserted      *Announcement
	upsertCreated bool
	existing      map[string]bool
	item          *Announcement
	list          []Announcement
	insertErr     error
	upsertErr     error
	existingErr   error
	getErr        error
	listErr       error
}

func (f *fakeStore) Insert(_ context.Context, item *Announcement) error {
	if f.insertErr != nil {
		return f.insertErr
	}
	item.ID = bson.NewObjectID()
	f.inserted = item
	return nil
}

func (f *fakeStore) UpsertCollected(_ context.Context, _ string, item *Announcement) (bson.ObjectID, bool, error) {
	if f.upsertErr != nil {
		return bson.NilObjectID, false, f.upsertErr
	}
	item.ID = bson.NewObjectID()
	f.upserted = item
	return item.ID, f.upsertCreated, nil
}

func (f *fakeStore) ExistingExternalIDs(_ context.Context, _, _ string, _ []string) (map[string]bool, error) {
	if f.existingErr != nil {
		return nil, f.existingErr
	}
	if f.existing == nil {
		return map[string]bool{}, nil
	}
	return f.existing, nil
}

func (f *fakeStore) Get(_ context.Context, _ string, id bson.ObjectID) (*Announcement, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	if f.item == nil || f.item.ID != id {
		return nil, ErrNotFound
	}
	return f.item, nil
}

func (f *fakeStore) List(_ context.Context, _ string, _ ListQuery) ([]Announcement, int64, error) {
	if f.listErr != nil {
		return nil, 0, f.listErr
	}
	return f.list, int64(len(f.list)), nil
}

func (f *fakeStore) AdminGet(_ context.Context, id bson.ObjectID) (*Announcement, error) {
	if f.item == nil || f.item.ID != id {
		return nil, ErrNotFound
	}
	return f.item, nil
}

func (f *fakeStore) AdminList(_ context.Context, _ AdminListQuery) ([]Announcement, int64, error) {
	if f.listErr != nil {
		return nil, 0, f.listErr
	}
	return f.list, int64(len(f.list)), nil
}

func (f *fakeStore) AddRegistration(_ context.Context, _ string, announcementID, accountID bson.ObjectID, scheduledAt time.Time, address string) error {
	if f.getErr != nil {
		return f.getErr
	}
	if f.item == nil || f.item.ID != announcementID {
		return ErrNotFound
	}
	f.item.Registrations = append(f.item.Registrations, AnnouncementRegistration{
		AccountID:    accountID,
		ScheduledAt:  scheduledAt,
		Address:      address,
		RegisteredAt: time.Now().UTC(),
	})
	return nil
}

func (f *fakeStore) Complete(_ context.Context, _ string, id bson.ObjectID) error {
	if f.item == nil || f.item.ID != id {
		return ErrNotFound
	}
	if f.item.Status != StatusRegistered {
		return ErrCannotComplete
	}
	f.item.Status = StatusCompleted
	return nil
}

func (f *fakeStore) Remove(_ context.Context, _ string, id bson.ObjectID) error {
	if f.item == nil || f.item.ID != id {
		return ErrNotFound
	}
	if f.item.Status != StatusUnregistered && f.item.Status != "active" && f.item.Status != "" {
		return ErrCannotRemove
	}
	f.item.Status = StatusRemoved
	return nil
}

func (f *fakeStore) ListWithRegistrations(_ context.Context, _ string) ([]Announcement, error) {
	return f.list, nil
}

func (f *fakeStore) SetImages(_ context.Context, _ string, id bson.ObjectID, paths []string, ids []bson.ObjectID) error {
	if f.item == nil || f.item.ID != id {
		return ErrNotFound
	}
	f.item.Images = paths
	f.item.ImageIDs = ids
	return nil
}

func TestImportDerivesTitleAndSource(t *testing.T) {
	store := &fakeStore{}
	service := NewService(store, nil)

	item, err := service.Import(context.Background(), "owner-a", ImportInput{
		Content: "# 美妆品牌招募\n要求：女性向，粉丝 1w 以上",
		Brand:   "某品牌",
	})
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if store.inserted == nil {
		t.Fatal("announcement was not inserted")
	}
	if store.inserted.Title != "美妆品牌招募" {
		t.Fatalf("title = %q", store.inserted.Title)
	}
	if store.inserted.Source != "text" || store.inserted.Status != StatusUnregistered {
		t.Fatalf("source/status = %s/%s", store.inserted.Source, store.inserted.Status)
	}
	if item.ID == "" {
		t.Fatal("public ID is empty")
	}
}

func TestImportLinkOnly(t *testing.T) {
	store := &fakeStore{}
	service := NewService(store, nil)

	item, err := service.Import(context.Background(), "owner-a", ImportInput{Link: "https://example.com/note/1"})
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if item.Title != "通告链接" {
		t.Fatalf("title = %q, want 通告链接", item.Title)
	}
	if item.Source != "link" || item.Content != "https://example.com/note/1" {
		t.Fatalf("item = %+v", item)
	}
}

func TestImportExtractsLinkFromContent(t *testing.T) {
	store := &fakeStore{}
	service := NewService(store, nil)

	item, err := service.Import(context.Background(), "owner-a", ImportInput{
		Content: "报名看这里 https://example.com/note/2\n截止周五",
	})
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if item.Link != "https://example.com/note/2" || item.Source != "link" {
		t.Fatalf("item = %+v", item)
	}
}

func TestImportUsesExtraction(t *testing.T) {
	store := &fakeStore{}
	extractor := &fakeExtractor{
		model: "deepseek-flash",
		out: deepseek.Extraction{
			Title:         "美妆品牌招募",
			Brand:         "某品牌",
			Product:       "面霜",
			Category:      "美妆",
			Audience:      "女性向",
			CityTier:      "一线城市",
			FansMin:       10000,
			FansMax:       50000,
			ContentFormat: "图文",
			Budget:        "5000-10000",
			Deadline:      "12月31日",
			Contact:       "微信 abc",
			Summary:       "招募一线城市美妆博主",
			Tags:          deepseek.StringList{"美妆", "面霜"},
			Link:          "https://example.com/note/1",
		},
	}
	service := NewService(store, extractor)

	item, err := service.Import(context.Background(), "owner-a", ImportInput{
		Title:   "调用方传入的标题",
		Content: "招募一线城市美妆博主，粉丝 1w 以上，预算 5000-10000",
	})
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if store.inserted == nil {
		t.Fatal("announcement was not inserted")
	}
	if store.inserted.Title != "美妆品牌招募" {
		t.Fatalf("title = %q, want LLM title", store.inserted.Title)
	}
	if store.inserted.Brand != "某品牌" || store.inserted.Category != "美妆" {
		t.Fatalf("brand/category = %s/%s", store.inserted.Brand, store.inserted.Category)
	}
	if store.inserted.FansMin != 10000 || store.inserted.FansMax != 50000 {
		t.Fatalf("fans = %d-%d", store.inserted.FansMin, store.inserted.FansMax)
	}
	if store.inserted.ExtractionStatus != "ok" || store.inserted.LLMModel != "deepseek-flash" {
		t.Fatalf("extraction = %s/%s", store.inserted.ExtractionStatus, store.inserted.LLMModel)
	}
	if store.inserted.ExtractedAt == nil {
		t.Fatal("extracted_at is nil")
	}
	if item.Link != "https://example.com/note/1" || item.Summary != "招募一线城市美妆博主" {
		t.Fatalf("item = %+v", item)
	}
}

func TestImportExtractionFailureStillSavesRaw(t *testing.T) {
	store := &fakeStore{}
	extractor := &fakeExtractor{model: "deepseek-flash", err: errors.New("timeout")}
	service := NewService(store, extractor)

	_, err := service.Import(context.Background(), "owner-a", ImportInput{
		Content: "# 品牌招募\n正文",
	})
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if store.inserted.ExtractionStatus != "failed" {
		t.Fatalf("extraction_status = %q", store.inserted.ExtractionStatus)
	}
	if store.inserted.Content != "# 品牌招募\n正文" || store.inserted.Title != "品牌招募" {
		t.Fatalf("raw/title = %q/%q", store.inserted.Content, store.inserted.Title)
	}
	if store.inserted.ExtractedAt != nil {
		t.Fatal("extracted_at should be nil on failure")
	}
}

func TestImportSkipsExtractionWithoutExtractor(t *testing.T) {
	store := &fakeStore{}
	service := NewService(store, nil)

	item, err := service.Import(context.Background(), "owner-a", ImportInput{Content: "通告正文"})
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if store.inserted.ExtractionStatus != "skipped" || store.inserted.LLMModel != "none" {
		t.Fatalf("extraction = %s/%s", store.inserted.ExtractionStatus, store.inserted.LLMModel)
	}
	if item.Title != "通告正文" {
		t.Fatalf("title = %q", item.Title)
	}
}

func TestImportRequiresContent(t *testing.T) {
	service := NewService(&fakeStore{}, nil)
	_, err := service.Import(context.Background(), "owner-a", ImportInput{Title: "空通告"})
	if !errors.Is(err, ErrContentRequired) {
		t.Fatalf("err = %v, want ErrContentRequired", err)
	}
}

func TestImportRejectsLongContent(t *testing.T) {
	service := NewService(&fakeStore{}, nil)
	_, err := service.Import(context.Background(), "owner-a", ImportInput{Content: strings.Repeat("a", 20001)})
	if !errors.Is(err, ErrContentTooLong) {
		t.Fatalf("err = %v, want ErrContentTooLong", err)
	}
}

func TestListNormalizesPagination(t *testing.T) {
	store := &fakeStore{list: []Announcement{{ID: bson.NewObjectID(), Title: "通告"}}}
	service := NewService(store, nil)

	out, err := service.List(context.Background(), "owner-a", ListQuery{Page: 0, PageSize: 100})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if out.Page != 1 || out.PageSize != 50 {
		t.Fatalf("pagination = %d/%d, want 1/50", out.Page, out.PageSize)
	}
	if out.Total != 1 || len(out.Items) != 1 {
		t.Fatalf("total/items = %d/%d", out.Total, len(out.Items))
	}
}

func TestGet(t *testing.T) {
	id := bson.NewObjectID()
	store := &fakeStore{item: &Announcement{
		ID:               id,
		Title:            "美妆品牌招募",
		Content:          "正文",
		Status:           "active",
		ExtractionStatus: "ok",
	}}
	service := NewService(store, nil)

	item, err := service.Get(context.Background(), "owner-a", id.Hex())
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if item.ID != id.Hex() || item.Title != "美妆品牌招募" {
		t.Fatalf("item = %+v", item)
	}

	if _, err := service.Get(context.Background(), "owner-a", "not-an-object-id"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("invalid id err = %v, want ErrNotFound", err)
	}
	if _, err := service.Get(context.Background(), "owner-a", bson.NewObjectID().Hex()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing id err = %v, want ErrNotFound", err)
	}
}

func TestPublicNormalizesLegacyStatus(t *testing.T) {
	item := &Announcement{Status: "active"}
	if got := item.Public().Status; got != StatusUnregistered {
		t.Fatalf("legacy status = %q, want %q", got, StatusUnregistered)
	}

	item.Status = StatusRemoved
	if got := item.Public().Status; got != StatusRemoved {
		t.Fatalf("removed status = %q, want %q", got, StatusRemoved)
	}
}

func TestRegister(t *testing.T) {
	announcementID := bson.NewObjectID()
	accountID := bson.NewObjectID()
	scheduledAt := time.Date(2026, 11, 28, 10, 30, 0, 0, time.UTC)
	store := &fakeStore{item: &Announcement{
		ID:     announcementID,
		Title:  "测试通告",
		Status: StatusUnregistered,
	}}
	service := NewService(store, nil)

	result, err := service.Register(context.Background(), "owner-a", announcementID.Hex(), accountID.Hex(), scheduledAt, "上海市静安区")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if !result.Registered || result.AccountID != accountID.Hex() {
		t.Fatalf("result = %+v", result)
	}
	if !result.ScheduledAt.Equal(scheduledAt) || result.Address != "上海市静安区" {
		t.Fatalf("result schedule/address = %v/%q", result.ScheduledAt, result.Address)
	}
	if len(store.item.Registrations) != 1 {
		t.Fatalf("registrations = %+v", store.item.Registrations)
	}
	registration := store.item.Registrations[0]
	if registration.AccountID != accountID || !registration.ScheduledAt.Equal(scheduledAt) || registration.Address != "上海市静安区" {
		t.Fatalf("registration = %+v", registration)
	}
	if len(store.item.Public().Registrations) != 1 {
		t.Fatalf("public registrations = %+v", store.item.Public().Registrations)
	}

	if _, err := service.Register(context.Background(), "owner-a", "bad", accountID.Hex(), scheduledAt, "地址"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("invalid announcement err = %v, want ErrNotFound", err)
	}
	if _, err := service.Register(context.Background(), "owner-a", announcementID.Hex(), "bad", scheduledAt, "地址"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("invalid account err = %v, want ErrNotFound", err)
	}
	if _, err := service.Register(context.Background(), "owner-a", announcementID.Hex(), accountID.Hex(), time.Time{}, "地址"); !errors.Is(err, ErrScheduleRequired) {
		t.Fatalf("missing schedule err = %v, want ErrScheduleRequired", err)
	}
	if _, err := service.Register(context.Background(), "owner-a", announcementID.Hex(), accountID.Hex(), scheduledAt, "  "); !errors.Is(err, ErrAddressRequired) {
		t.Fatalf("missing address err = %v, want ErrAddressRequired", err)
	}
}

func TestRemove(t *testing.T) {
	id := bson.NewObjectID()
	store := &fakeStore{item: &Announcement{ID: id, Title: "待移除", Status: StatusUnregistered}}
	service := NewService(store, nil)

	if err := service.Remove(context.Background(), "owner-a", id.Hex()); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if store.item.Status != StatusRemoved {
		t.Fatalf("status = %q, want %q", store.item.Status, StatusRemoved)
	}
	if err := service.Remove(context.Background(), "owner-a", "bad"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("invalid id err = %v, want ErrNotFound", err)
	}

	registered := &fakeStore{item: &Announcement{ID: bson.NewObjectID(), Status: StatusRegistered}}
	service = NewService(registered, nil)
	if err := service.Remove(context.Background(), "owner-a", registered.item.ID.Hex()); !errors.Is(err, ErrCannotRemove) {
		t.Fatalf("registered remove err = %v, want ErrCannotRemove", err)
	}
}

func TestListRegistrationSchedules(t *testing.T) {
	announcementID := bson.NewObjectID()
	accountID := bson.NewObjectID()
	scheduledAt := time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC)
	store := &fakeStore{list: []Announcement{{
		ID:    announcementID,
		Title: "测试通告",
		Brand: "测试品牌",
		Registrations: []AnnouncementRegistration{{
			AccountID:   accountID,
			ScheduledAt: scheduledAt,
			Address:     "上海市静安区",
		}},
	}}}
	service := NewService(store, nil)

	items, err := service.ListRegistrationSchedules(context.Background(), "owner-a")
	if err != nil {
		t.Fatalf("ListRegistrationSchedules: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	item := items[0]
	if item.AnnouncementID != announcementID.Hex() || item.AccountID != accountID.Hex() {
		t.Fatalf("item = %+v", item)
	}
	if !item.ScheduledAt.Equal(scheduledAt) || item.Address != "上海市静安区" || item.Brand != "测试品牌" {
		t.Fatalf("item schedule/address/brand = %+v", item)
	}
}

func TestUpsertCollectedNormalizesInput(t *testing.T) {
	store := &fakeStore{upsertCreated: true}
	service := NewService(store, nil)
	published := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)

	_, created, err := service.UpsertCollected(context.Background(), "owner-a", CollectedInput{
		Source:      "crab",
		ExternalID:  "task-1",
		Content:     "这是正文",
		FansMin:     1000,
		Tags:        []string{"母婴", "母婴", "教育"},
		PublishedAt: &published,
	})
	if err != nil {
		t.Fatalf("UpsertCollected: %v", err)
	}
	if !created || store.upserted == nil {
		t.Fatal("announcement was not upserted")
	}
	item := store.upserted
	if item.Title != "这是正文" || item.Source != "crab" || item.ExternalID != "task-1" {
		t.Fatalf("item = %+v", item)
	}
	if item.Status != StatusUnregistered || item.ExtractionStatus != "ok" || item.LLMModel != "crab" {
		t.Fatalf("item status/extraction = %+v", item)
	}
	if item.FansMin != 1000 || len(item.Tags) != 2 {
		t.Fatalf("fans/tags = %d/%v", item.FansMin, item.Tags)
	}
	if !item.CreatedAt.Equal(published) {
		t.Fatalf("created_at = %v, want %v", item.CreatedAt, published)
	}
}

func TestUpsertCollectedRequiresExternalID(t *testing.T) {
	service := NewService(&fakeStore{}, nil)
	_, _, err := service.UpsertCollected(context.Background(), "owner-a", CollectedInput{Content: "正文"})
	if !errors.Is(err, ErrExternalIDRequired) {
		t.Fatalf("err = %v, want ErrExternalIDRequired", err)
	}
}
