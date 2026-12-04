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

type fakeRawStore struct {
	items map[bson.ObjectID]*AnnouncementRaw
	err   error
}

func (f *fakeRawStore) EnsureIndexes(_ context.Context) error { return nil }

func (f *fakeRawStore) Upsert(_ context.Context, item *AnnouncementRaw) error {
	if f.err != nil {
		return f.err
	}
	if f.items == nil {
		f.items = make(map[bson.ObjectID]*AnnouncementRaw)
	}
	copyItem := *item
	if copyItem.ID.IsZero() {
		copyItem.ID = bson.NewObjectID()
	}
	f.items[item.AnnouncementID] = &copyItem
	return nil
}

func (f *fakeRawStore) Get(_ context.Context, announcementID bson.ObjectID) (*AnnouncementRaw, error) {
	if f.err != nil {
		return nil, f.err
	}
	if item, ok := f.items[announcementID]; ok {
		copyItem := *item
		return &copyItem, nil
	}
	return nil, ErrRawNotFound
}

type fakeNormalizer struct{}

func (fakeNormalizer) Brand(_ context.Context, raw string) string {
	if raw == "costco" {
		return "开市客"
	}
	return raw
}

func (fakeNormalizer) Category(_ context.Context, raw string) string {
	switch raw {
	case "足球垂类":
		return "足球"
	case "上海市":
		return ""
	default:
		return raw
	}
}

func (fakeNormalizer) Audience(_ context.Context, raw string) string {
	if raw == "女性" {
		return "女性向"
	}
	return raw
}

func (fakeNormalizer) City(_ context.Context, raw string) string {
	if raw == "上海市" {
		return "上海"
	}
	return raw
}

func (fakeNormalizer) CityTier(_ context.Context, raw string) string {
	if raw == "上海" {
		return "一线城市"
	}
	return raw
}

func (fakeNormalizer) ContentFormat(_ context.Context, raw string) string {
	if raw == "短视频" {
		return "视频"
	}
	return raw
}

type fakeStore struct {
	inserted      *Announcement
	upserted      *Announcement
	upsertCreated bool
	item          *Announcement
	list          []ListRow
	insertErr     error
	upsertErr     error
	getErr        error
	listErr       error
	all           []Announcement
	normalized    map[bson.ObjectID]bson.M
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

func (f *fakeStore) Get(_ context.Context, _ string, id bson.ObjectID) (*Announcement, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	if f.item == nil || f.item.ID != id {
		return nil, ErrNotFound
	}
	return f.item, nil
}

func (f *fakeStore) List(_ context.Context, _ string, _ ListQuery) ([]ListRow, int64, error) {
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

func (f *fakeStore) AdminList(_ context.Context, _ AdminListQuery) ([]ListRow, int64, error) {
	if f.listErr != nil {
		return nil, 0, f.listErr
	}
	return f.list, int64(len(f.list)), nil
}

func (f *fakeStore) SetImages(_ context.Context, _ string, id bson.ObjectID, paths []string, ids []bson.ObjectID) error {
	if f.item == nil || f.item.ID != id {
		return ErrNotFound
	}
	f.item.Images = paths
	f.item.ImageIDs = ids
	return nil
}

func (f *fakeStore) ListAll(_ context.Context, skip, limit int) ([]Announcement, error) {
	if skip >= len(f.all) {
		return nil, nil
	}
	end := skip + limit
	if limit <= 0 || end > len(f.all) {
		end = len(f.all)
	}
	return f.all[skip:end], nil
}

func (f *fakeStore) UpdateNormalized(_ context.Context, id bson.ObjectID, fields bson.M) error {
	if f.normalized == nil {
		f.normalized = make(map[bson.ObjectID]bson.M)
	}
	f.normalized[id] = fields
	return nil
}

func (f *fakeStore) SetRemovedAt(_ context.Context, _ string, id bson.ObjectID, at time.Time) error {
	if f.item == nil || f.item.ID != id {
		return ErrNotFound
	}
	f.item.RemovedAt = &at
	return nil
}

type fakeRegistrationStore struct {
	items         []Registration
	schedules     []RegistrationSchedule
	completeCount int64
	err           error
}

func (f *fakeRegistrationStore) Upsert(_ context.Context, item *Registration) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	for i := range f.items {
		if f.items[i].AnnouncementID == item.AnnouncementID && f.items[i].AccountID == item.AccountID {
			if item.ID.IsZero() {
				item.ID = f.items[i].ID
			}
			f.items[i] = *item
			return false, nil
		}
	}
	item.ID = bson.NewObjectID()
	f.items = append(f.items, *item)
	return true, nil
}

func (f *fakeRegistrationStore) FindByAccount(_ context.Context, announcementID, accountID bson.ObjectID) (*Registration, error) {
	if f.err != nil {
		return nil, f.err
	}
	for i := range f.items {
		if f.items[i].AnnouncementID == announcementID && f.items[i].AccountID == accountID {
			item := f.items[i]
			return &item, nil
		}
	}
	return nil, ErrRegistrationNotFound
}

func (f *fakeRegistrationStore) ListByAnnouncement(_ context.Context, announcementID bson.ObjectID, owner string) ([]Registration, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := make([]Registration, 0)
	for _, item := range f.items {
		if item.AnnouncementID == announcementID && item.OwnerOpenID == owner {
			out = append(out, item)
		}
	}
	return out, nil
}

func (f *fakeRegistrationStore) ListByAnnouncementAll(_ context.Context, announcementID bson.ObjectID) ([]Registration, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := make([]Registration, 0)
	for _, item := range f.items {
		if item.AnnouncementID == announcementID {
			out = append(out, item)
		}
	}
	return out, nil
}

func (f *fakeRegistrationStore) Counts(_ context.Context, announcementID bson.ObjectID, owner string) (RegistrationCounts, error) {
	if f.err != nil {
		return RegistrationCounts{}, f.err
	}
	var counts RegistrationCounts
	for _, item := range f.items {
		if item.AnnouncementID != announcementID || item.OwnerOpenID != owner {
			continue
		}
		counts.Total++
		switch item.Status {
		case StatusRegistered:
			counts.Registered++
		case StatusCompleted:
			counts.Completed++
		}
	}
	return counts, nil
}

func (f *fakeRegistrationStore) CountAll(_ context.Context, announcementID bson.ObjectID) (int64, error) {
	if f.err != nil {
		return 0, f.err
	}
	var total int64
	for _, item := range f.items {
		if item.AnnouncementID == announcementID {
			total++
		}
	}
	return total, nil
}

func (f *fakeRegistrationStore) Complete(_ context.Context, owner string, announcementID bson.ObjectID) (int64, error) {
	if f.err != nil {
		return 0, f.err
	}
	if f.completeCount > 0 {
		return f.completeCount, nil
	}
	var completed int64
	for i := range f.items {
		if f.items[i].AnnouncementID == announcementID && f.items[i].OwnerOpenID == owner && f.items[i].Status == StatusRegistered {
			f.items[i].Status = StatusCompleted
			completed++
		}
	}
	return completed, nil
}

func (f *fakeRegistrationStore) DeleteByAccount(_ context.Context, owner string, accountID bson.ObjectID) (int64, error) {
	if f.err != nil {
		return 0, f.err
	}
	kept := make([]Registration, 0, len(f.items))
	var deleted int64
	for _, item := range f.items {
		if item.OwnerOpenID == owner && item.AccountID == accountID {
			deleted++
			continue
		}
		kept = append(kept, item)
	}
	f.items = kept
	return deleted, nil
}

func (f *fakeRegistrationStore) ListSchedules(_ context.Context, _ string) ([]RegistrationSchedule, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.schedules, nil
}

func newTestService(store Store, extractor Extractor, registrations RegistrationStore) *Service {
	if registrations == nil {
		registrations = &fakeRegistrationStore{}
	}
	return NewService(store, extractor, registrations)
}

func TestImportAppliesNormalizer(t *testing.T) {
	store := &fakeStore{}
	extractor := &fakeExtractor{model: "fake", out: deepseek.Extraction{
		Title:         "归一化测试",
		Category:      "足球垂类",
		Audience:      "女性",
		City:          "上海市",
		CityTier:      "一线",
		ContentFormat: "短视频",
		Budget:        "100-2000 元",
		Brand:         "costco",
		Tags:          deepseek.StringList{"足球垂类", "上海市", "小红书"},
	}}
	service := newTestService(store, extractor, nil)
	service.SetNormalizer(fakeNormalizer{})
	rawStore := &fakeRawStore{}
	service.SetRawStore(rawStore)

	_, err := service.Import(context.Background(), "owner-a", ImportInput{RawContent: "正文"})
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if store.inserted.Category != "足球" || store.inserted.Audience != "女性向" {
		t.Fatalf("category/audience = %s/%s", store.inserted.Category, store.inserted.Audience)
	}
	if store.inserted.City != "上海" || store.inserted.CityTier != "一线城市" {
		t.Fatalf("city/tier = %s/%s", store.inserted.City, store.inserted.CityTier)
	}
	if store.inserted.ContentFormat != "视频" || store.inserted.Brand != "开市客" {
		t.Fatalf("format/brand = %s/%s", store.inserted.ContentFormat, store.inserted.Brand)
	}
	if len(store.inserted.Tags) != 2 || store.inserted.Tags[0] != "足球" || store.inserted.Tags[1] != "小红书" {
		t.Fatalf("tags = %v", store.inserted.Tags)
	}
	if store.inserted.BudgetValue != 100 {
		t.Fatalf("budget value = %d, want 100", store.inserted.BudgetValue)
	}
	raw := rawStore.items[store.inserted.ID]
	if raw == nil {
		t.Fatal("raw data was not saved")
	}
	if raw.RawContent != "正文" || raw.RawFields.Category != "足球垂类" || raw.Source != SourceText {
		t.Fatalf("raw = %+v", raw)
	}
	if raw.Payload["content"] != "正文" {
		t.Fatalf("raw payload = %+v", raw.Payload)
	}
}

func TestUpsertCollectedAppliesNormalizer(t *testing.T) {
	store := &fakeStore{upsertCreated: true}
	service := newTestService(store, nil, nil)
	service.SetNormalizer(fakeNormalizer{})
	rawStore := &fakeRawStore{}
	service.SetRawStore(rawStore)

	_, _, err := service.UpsertCollected(context.Background(), "owner-a", CollectedInput{
		Source:        "crab",
		ExternalID:    "task-1",
		Title:         "归一化测试",
		Content:       "正文",
		RawPayload:    map[string]any{"id": "task-1"},
		Category:      "足球垂类",
		Audience:      "女性",
		City:          "上海市",
		ContentFormat: "短视频",
		Budget:        "500-3000 元",
		Brand:         "costco",
	})
	if err != nil {
		t.Fatalf("UpsertCollected: %v", err)
	}
	if store.upserted.Category != "足球" || store.upserted.Audience != "女性向" {
		t.Fatalf("category/audience = %s/%s", store.upserted.Category, store.upserted.Audience)
	}
	if store.upserted.City != "上海" || store.upserted.CityTier != "一线城市" {
		t.Fatalf("city/tier = %s/%s", store.upserted.City, store.upserted.CityTier)
	}
	if store.upserted.ContentFormat != "视频" || store.upserted.Brand != "开市客" {
		t.Fatalf("format/brand = %s/%s", store.upserted.ContentFormat, store.upserted.Brand)
	}
	if store.upserted.BudgetValue != 500 {
		t.Fatalf("budget value = %d, want 500", store.upserted.BudgetValue)
	}
	raw := rawStore.items[store.upserted.ID]
	if raw == nil {
		t.Fatal("raw data was not saved")
	}
	if raw.RawContent != "正文" || raw.ExternalID != "task-1" || raw.Source != SourceCrab {
		t.Fatalf("raw = %+v", raw)
	}
	if raw.RawFields.Category != "足球垂类" || raw.Payload["id"] != "task-1" {
		t.Fatalf("raw fields/payload = %+v/%+v", raw.RawFields, raw.Payload)
	}
}

func TestImportDerivesTitleAndSource(t *testing.T) {
	store := &fakeStore{}
	service := newTestService(store, nil, nil)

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
	if store.inserted.Source != SourceText || store.inserted.Visibility != VisibilityPrivate {
		t.Fatalf("source/visibility = %s/%s", store.inserted.Source, store.inserted.Visibility)
	}
	if item.ID == "" {
		t.Fatal("public ID is empty")
	}
	if item.Visibility != VisibilityPrivate || item.Status != StatusUnregistered {
		t.Fatalf("public visibility/status = %s/%s", item.Visibility, item.Status)
	}
}

func TestImportLinkOnly(t *testing.T) {
	store := &fakeStore{}
	service := newTestService(store, nil, nil)

	item, err := service.Import(context.Background(), "owner-a", ImportInput{Link: "https://example.com/note/1"})
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if item.Title != "通告链接" {
		t.Fatalf("title = %q, want 通告链接", item.Title)
	}
	if item.Source != SourceLink || item.ContentPreview != "https://example.com/note/1" {
		t.Fatalf("item = %+v", item)
	}
}

func TestImportExtractsLinkFromContent(t *testing.T) {
	store := &fakeStore{}
	service := newTestService(store, nil, nil)

	item, err := service.Import(context.Background(), "owner-a", ImportInput{
		Content: "报名看这里 https://example.com/note/2\n截止周五",
	})
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if item.Link != "https://example.com/note/2" || item.Source != SourceLink {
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
	service := newTestService(store, extractor, nil)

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
	service := newTestService(store, extractor, nil)

	_, err := service.Import(context.Background(), "owner-a", ImportInput{
		Content: "# 品牌招募\n正文",
	})
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if store.inserted.ExtractionStatus != "failed" {
		t.Fatalf("extraction_status = %q", store.inserted.ExtractionStatus)
	}
	if store.inserted.ContentPreview != "# 品牌招募\n正文" || store.inserted.Title != "品牌招募" {
		t.Fatalf("preview/title = %q/%q", store.inserted.ContentPreview, store.inserted.Title)
	}
	if store.inserted.ExtractedAt != nil {
		t.Fatal("extracted_at should be nil on failure")
	}
}

func TestImportSkipsExtractionWithoutExtractor(t *testing.T) {
	store := &fakeStore{}
	service := newTestService(store, nil, nil)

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
	service := newTestService(&fakeStore{}, nil, nil)
	_, err := service.Import(context.Background(), "owner-a", ImportInput{Title: "空通告"})
	if !errors.Is(err, ErrContentRequired) {
		t.Fatalf("err = %v, want ErrContentRequired", err)
	}
}

func TestImportRejectsLongContent(t *testing.T) {
	service := newTestService(&fakeStore{}, nil, nil)
	_, err := service.Import(context.Background(), "owner-a", ImportInput{Content: strings.Repeat("a", 20001)})
	if !errors.Is(err, ErrContentTooLong) {
		t.Fatalf("err = %v, want ErrContentTooLong", err)
	}
}

func TestListNormalizesPagination(t *testing.T) {
	store := &fakeStore{list: []ListRow{{
		Announcement:      Announcement{ID: bson.NewObjectID(), Title: "通告", Visibility: VisibilityPublic},
		RegistrationCount: 2,
		RegisteredCount:   1,
		CompletedCount:    1,
	}}}
	service := newTestService(store, nil, nil)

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
	if out.Items[0].Status != StatusRegistered {
		t.Fatalf("status = %q, want %q", out.Items[0].Status, StatusRegistered)
	}
	if out.Items[0].RegistrationCount != 2 || out.Items[0].RegisteredCount != 1 || out.Items[0].CompletedCount != 1 {
		t.Fatalf("counts = %+v", out.Items[0])
	}
}

func TestGet(t *testing.T) {
	id := bson.NewObjectID()
	store := &fakeStore{item: &Announcement{
		ID:               id,
		Title:            "美妆品牌招募",
		ContentPreview:   "正文",
		Source:           SourceText,
		ExtractionStatus: "ok",
	}}
	registrations := &fakeRegistrationStore{items: []Registration{{
		AnnouncementID: id,
		OwnerOpenID:    "owner-a",
		AccountID:      bson.NewObjectID(),
		Status:         StatusRegistered,
	}}}
	rawStore := &fakeRawStore{items: map[bson.ObjectID]*AnnouncementRaw{
		id: {AnnouncementID: id, RawContent: "原始正文", Source: SourceText},
	}}
	service := newTestService(store, nil, registrations)
	service.SetRawStore(rawStore)

	item, err := service.Get(context.Background(), "owner-a", id.Hex())
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if item.ID != id.Hex() || item.Title != "美妆品牌招募" {
		t.Fatalf("item = %+v", item)
	}
	if item.Status != StatusRegistered || item.Visibility != VisibilityPrivate {
		t.Fatalf("status/visibility = %s/%s", item.Status, item.Visibility)
	}
	if item.RawContent != "原始正文" || item.Content != "原始正文" {
		t.Fatalf("raw content = %q/%q", item.RawContent, item.Content)
	}

	if _, err := service.Get(context.Background(), "owner-a", "not-an-object-id"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("invalid id err = %v, want ErrNotFound", err)
	}
	if _, err := service.Get(context.Background(), "owner-a", bson.NewObjectID().Hex()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing id err = %v, want ErrNotFound", err)
	}
}

func TestRenormalizeInfersEmptyCategory(t *testing.T) {
	id := bson.NewObjectID()
	store := &fakeStore{all: []Announcement{{
		ID:    id,
		Title: "周末探店这家火锅店",
	}}}
	rawStore := &fakeRawStore{items: map[bson.ObjectID]*AnnouncementRaw{
		id: {
			AnnouncementID: id,
			RawContent:     "餐厅环境不错，适合朋友聚餐",
		},
	}}
	service := newTestService(store, nil, nil)
	service.SetNormalizer(fakeNormalizer{})
	service.SetRawStore(rawStore)

	count, err := service.Renormalize(context.Background())
	if err != nil {
		t.Fatalf("Renormalize: %v", err)
	}
	if count != 1 {
		t.Fatalf("count = %d, want 1", count)
	}
	if fields := store.normalized[id]; fields["category"] != "探店/美食" {
		t.Fatalf("category = %v", fields["category"])
	}
}

func TestRenormalizeBuildsSharedSummary(t *testing.T) {
	publicID := bson.NewObjectID()
	privateID := bson.NewObjectID()
	store := &fakeStore{all: []Announcement{
		{
			ID:         publicID,
			Visibility: VisibilityPublic,
			Brand:      "品牌A",
			Category:   "美食",
			City:       "上海",
			FansMin:    1000,
			Budget:     "100 元",
		},
		{
			ID:         privateID,
			Visibility: VisibilityPrivate,
			Summary:    "原文摘要",
		},
	}}
	service := newTestService(store, nil, nil)
	service.SetNormalizer(fakeNormalizer{})

	count, err := service.Renormalize(context.Background())
	if err != nil {
		t.Fatalf("Renormalize: %v", err)
	}
	if count != 1 {
		t.Fatalf("count = %d, want 1", count)
	}
	fields := store.normalized[publicID]
	summary, _ := fields["summary"].(string)
	if !strings.Contains(summary, "品牌：品牌A") || !strings.Contains(summary, "赛道：美食") {
		t.Fatalf("shared summary = %q", summary)
	}
	if privateFields, ok := store.normalized[privateID]; ok {
		if _, hasSummary := privateFields["summary"]; hasSummary {
			t.Fatalf("private summary should not change: %v", privateFields)
		}
	}
}

func TestRenormalizeUsesRawFields(t *testing.T) {
	id := bson.NewObjectID()
	store := &fakeStore{all: []Announcement{{
		ID:       id,
		Category: "其他",
		Tags:     []string{"其他"},
	}}}
	rawStore := &fakeRawStore{items: map[bson.ObjectID]*AnnouncementRaw{
		id: {
			AnnouncementID: id,
			RawFields: RawFields{
				Category: "足球垂类",
				Tags:     []string{"足球垂类", "小红书"},
			},
		},
	}}
	service := newTestService(store, nil, nil)
	service.SetNormalizer(fakeNormalizer{})
	service.SetRawStore(rawStore)

	count, err := service.Renormalize(context.Background())
	if err != nil {
		t.Fatalf("Renormalize: %v", err)
	}
	if count != 1 {
		t.Fatalf("count = %d, want 1", count)
	}
	fields := store.normalized[id]
	if fields["category"] != "足球" {
		t.Fatalf("category = %v", fields["category"])
	}
	tags, ok := fields["tags"].([]string)
	if !ok || len(tags) != 2 || tags[0] != "足球" || tags[1] != "小红书" {
		t.Fatalf("tags = %v", fields["tags"])
	}
}

func TestRegistrationCountsStatus(t *testing.T) {
	if got := (RegistrationCounts{}).Status(nil); got != StatusUnregistered {
		t.Fatalf("empty status = %q", got)
	}
	if got := (RegistrationCounts{Total: 2, Completed: 2}).Status(nil); got != StatusCompleted {
		t.Fatalf("completed status = %q", got)
	}
	if got := (RegistrationCounts{Total: 2, Registered: 1, Completed: 1}).Status(nil); got != StatusRegistered {
		t.Fatalf("mixed status = %q", got)
	}
	removedAt := time.Now()
	if got := (RegistrationCounts{Total: 1, Registered: 1}).Status(&removedAt); got != StatusRemoved {
		t.Fatalf("removed status = %q", got)
	}
}

func TestRegister(t *testing.T) {
	announcementID := bson.NewObjectID()
	accountID := bson.NewObjectID()
	scheduledAt := time.Date(2026, 11, 28, 10, 30, 0, 0, time.UTC)
	store := &fakeStore{item: &Announcement{
		ID:         announcementID,
		Title:      "测试通告",
		Visibility: VisibilityPrivate,
	}}
	registrations := &fakeRegistrationStore{}
	service := newTestService(store, nil, registrations)

	result, err := service.Register(context.Background(), "owner-a", announcementID.Hex(), accountID.Hex(), scheduledAt, "上海市静安区")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if !result.Registered || result.AccountID != accountID.Hex() || result.Status != StatusRegistered {
		t.Fatalf("result = %+v", result)
	}
	if !result.ScheduledAt.Equal(scheduledAt) || result.Address != "上海市静安区" {
		t.Fatalf("result schedule/address = %v/%q", result.ScheduledAt, result.Address)
	}
	if len(registrations.items) != 1 {
		t.Fatalf("registrations = %+v", registrations.items)
	}
	registration := registrations.items[0]
	if registration.AccountID != accountID || !registration.ScheduledAt.Equal(scheduledAt) || registration.Address != "上海市静安区" {
		t.Fatalf("registration = %+v", registration)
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

func TestRegisterAllowsMultipleAccountsAndRejectsCompleted(t *testing.T) {
	announcementID := bson.NewObjectID()
	accountOne := bson.NewObjectID()
	accountTwo := bson.NewObjectID()
	scheduledAt := time.Date(2026, 11, 28, 10, 30, 0, 0, time.UTC)
	store := &fakeStore{item: &Announcement{ID: announcementID, Visibility: VisibilityPublic}}
	registrations := &fakeRegistrationStore{}
	service := newTestService(store, nil, registrations)

	if _, err := service.Register(context.Background(), "owner-a", announcementID.Hex(), accountOne.Hex(), scheduledAt, "地址一"); err != nil {
		t.Fatalf("register account one: %v", err)
	}
	if _, err := service.Register(context.Background(), "owner-a", announcementID.Hex(), accountTwo.Hex(), scheduledAt, "地址二"); err != nil {
		t.Fatalf("register account two: %v", err)
	}
	if len(registrations.items) != 2 {
		t.Fatalf("registrations = %+v", registrations.items)
	}

	registrations.items[0].Status = StatusCompleted
	if _, err := service.Register(context.Background(), "owner-a", announcementID.Hex(), accountOne.Hex(), scheduledAt, "地址一"); !errors.Is(err, ErrRegistrationCompleted) {
		t.Fatalf("completed register err = %v, want ErrRegistrationCompleted", err)
	}
}

func TestRemove(t *testing.T) {
	id := bson.NewObjectID()
	store := &fakeStore{item: &Announcement{ID: id, Title: "待移除", Visibility: VisibilityPrivate}}
	service := newTestService(store, nil, nil)

	if err := service.Remove(context.Background(), "owner-a", id.Hex()); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if store.item.RemovedAt == nil {
		t.Fatal("removed_at is nil")
	}
	if err := service.Remove(context.Background(), "owner-a", "bad"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("invalid id err = %v, want ErrNotFound", err)
	}

	shared := &fakeStore{item: &Announcement{ID: bson.NewObjectID(), Visibility: VisibilityPublic}}
	service = newTestService(shared, nil, nil)
	if err := service.Remove(context.Background(), "owner-a", shared.item.ID.Hex()); !errors.Is(err, ErrSharedCannotRemove) {
		t.Fatalf("shared remove err = %v, want ErrSharedCannotRemove", err)
	}

	registered := &fakeStore{item: &Announcement{ID: bson.NewObjectID(), Visibility: VisibilityPrivate}}
	registrations := &fakeRegistrationStore{items: []Registration{{
		AnnouncementID: registered.item.ID,
		OwnerOpenID:    "owner-a",
		AccountID:      bson.NewObjectID(),
		Status:         StatusRegistered,
	}}}
	service = newTestService(registered, nil, registrations)
	if err := service.Remove(context.Background(), "owner-a", registered.item.ID.Hex()); !errors.Is(err, ErrCannotRemove) {
		t.Fatalf("registered remove err = %v, want ErrCannotRemove", err)
	}
}

func TestComplete(t *testing.T) {
	id := bson.NewObjectID()
	store := &fakeStore{item: &Announcement{ID: id, Visibility: VisibilityPublic}}
	accountOne := bson.NewObjectID()
	accountTwo := bson.NewObjectID()
	registrations := &fakeRegistrationStore{items: []Registration{
		{AnnouncementID: id, OwnerOpenID: "owner-a", AccountID: accountOne, Status: StatusRegistered},
		{AnnouncementID: id, OwnerOpenID: "owner-a", AccountID: accountTwo, Status: StatusRegistered},
		{AnnouncementID: id, OwnerOpenID: "owner-b", AccountID: bson.NewObjectID(), Status: StatusRegistered},
	}}
	service := newTestService(store, nil, registrations)

	completed, err := service.Complete(context.Background(), "owner-a", id.Hex())
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if completed != 2 {
		t.Fatalf("completed = %d, want 2", completed)
	}
	if registrations.items[0].Status != StatusCompleted || registrations.items[1].Status != StatusCompleted {
		t.Fatalf("owner-a registrations = %+v", registrations.items[:2])
	}
	if registrations.items[2].Status != StatusRegistered {
		t.Fatalf("owner-b registration was modified: %+v", registrations.items[2])
	}

	if _, err := service.Complete(context.Background(), "owner-a", id.Hex()); !errors.Is(err, ErrCannotComplete) {
		t.Fatalf("second complete err = %v, want ErrCannotComplete", err)
	}
}

func TestListRegistrationSchedules(t *testing.T) {
	announcementID := bson.NewObjectID()
	accountID := bson.NewObjectID()
	scheduledAt := time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC)
	registrations := &fakeRegistrationStore{schedules: []RegistrationSchedule{{
		AnnouncementID:    announcementID.Hex(),
		AnnouncementTitle: "测试通告",
		Brand:             "测试品牌",
		AccountID:         accountID.Hex(),
		ScheduledAt:       scheduledAt,
		Address:           "上海市静安区",
		Status:            StatusRegistered,
	}}}
	service := newTestService(&fakeStore{}, nil, registrations)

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
	service := newTestService(store, nil, nil)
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
	if item.Visibility != VisibilityPublic || item.ExtractionStatus != "ok" || item.LLMModel != "crab" {
		t.Fatalf("item visibility/extraction = %+v", item)
	}
	if item.FansMin != 1000 || len(item.Tags) != 2 {
		t.Fatalf("fans/tags = %d/%v", item.FansMin, item.Tags)
	}
	if !item.CreatedAt.Equal(published) {
		t.Fatalf("created_at = %v, want %v", item.CreatedAt, published)
	}
}

func TestUpsertCollectedRequiresExternalID(t *testing.T) {
	service := newTestService(&fakeStore{}, nil, nil)
	_, _, err := service.UpsertCollected(context.Background(), "owner-a", CollectedInput{Content: "正文"})
	if !errors.Is(err, ErrExternalIDRequired) {
		t.Fatalf("err = %v, want ErrExternalIDRequired", err)
	}
}
