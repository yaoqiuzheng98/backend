package announcement

import (
	"context"
	"log"
	"net/http"
	"strings"
	"time"

	"xhs-pool/internal/platform/deepseek"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type Extractor interface {
	Extract(ctx context.Context, content string) (deepseek.Extraction, error)
	ModelName() string
}

type Service struct {
	store      Store
	extractor  Extractor
	images     ImageStore
	httpClient *http.Client
}

func NewService(store Store, extractor Extractor) *Service {
	return &Service{
		store:      store,
		extractor:  extractor,
		httpClient: &http.Client{Timeout: 15 * time.Second},
	}
}

func (s *Service) Import(ctx context.Context, owner string, input ImportInput) (PublicAnnouncement, error) {
	title := strings.TrimSpace(input.Title)
	content := strings.TrimSpace(input.Content)
	brand := strings.TrimSpace(input.Brand)
	link := strings.TrimSpace(input.Link)

	if content == "" && link == "" {
		return PublicAnnouncement{}, ErrContentRequired
	}
	if link == "" {
		link = extractLink(content)
	}
	if content == "" {
		content = link
		if title == "" {
			title = "通告链接"
		}
	}
	if len([]rune(content)) > 20000 {
		return PublicAnnouncement{}, ErrContentTooLong
	}
	if len([]rune(link)) > 500 {
		return PublicAnnouncement{}, ErrLinkTooLong
	}

	status := "skipped"
	model := "none"
	var extractedAt *time.Time
	var ex deepseek.Extraction

	if s.extractor != nil {
		model = s.extractor.ModelName()
		got, err := s.extractor.Extract(ctx, content)
		if err != nil {
			status = "failed"
			log.Printf("[announcement] deepseek extract failed: %v", err)
		} else {
			status = "ok"
			ex = got
			now := time.Now().UTC()
			extractedAt = &now
		}
	}

	// 标题优先用 LLM 抽取结果；只有 LLM 未返回或调用失败时才用正文第一行兜底。
	if ex.Title != "" {
		title = ex.Title
	} else if title == "" {
		title = deriveTitle(content)
	}
	if ex.Brand != "" {
		brand = ex.Brand
	}
	if link == "" && ex.Link != "" {
		link = ex.Link
	}
	if link != "" && len([]rune(link)) > 500 {
		link = truncateRunes(link, 500)
	}

	source := SourceText
	if link != "" {
		source = SourceLink
	}

	now := time.Now().UTC()
	item := &Announcement{
		OwnerOpenID:      owner,
		Title:            truncateRunes(title, 120),
		Content:          content,
		Brand:            truncateRunes(brand, 80),
		Product:          truncateRunes(ex.Product, 100),
		Category:         truncateRunes(ex.Category, 30),
		Audience:         truncateRunes(ex.Audience, 30),
		CityTier:         truncateRunes(ex.CityTier, 30),
		FansMin:          nonNegative(int(ex.FansMin)),
		FansMax:          nonNegative(int(ex.FansMax)),
		ContentFormat:    truncateRunes(ex.ContentFormat, 30),
		Budget:           truncateRunes(ex.Budget, 200),
		Deadline:         truncateRunes(ex.Deadline, 200),
		Contact:          truncateRunes(ex.Contact, 200),
		Summary:          truncateRunes(ex.Summary, 200),
		Tags:             sanitizeTags(ex.Tags),
		Link:             link,
		Source:           source,
		Status:           StatusUnregistered,
		ExtractionStatus: status,
		LLMModel:         model,
		ExtractedAt:      extractedAt,
		CreatedAt:        now,
		UpdatedAt:        now,
	}

	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := s.store.Insert(queryCtx, item); err != nil {
		return PublicAnnouncement{}, err
	}
	return item.Public(), nil
}

// ExistingExternalIDs 批量查询当前用户已经采集过的外部通告 ID，用于分页去重。
func (s *Service) ExistingExternalIDs(ctx context.Context, owner, source string, ids []string) (map[string]bool, error) {
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return s.store.ExistingExternalIDs(queryCtx, owner, source, ids)
}

// UpsertCollected 写入或更新外部采集通告，保留用户自己的状态和报名记录。
func (s *Service) UpsertCollected(ctx context.Context, owner string, input CollectedInput) (*Announcement, bool, error) {
	source := strings.TrimSpace(input.Source)
	if source == "" {
		source = SourceCrab
	}
	externalID := strings.TrimSpace(input.ExternalID)
	if externalID == "" {
		return nil, false, ErrExternalIDRequired
	}

	title := strings.TrimSpace(input.Title)
	content := strings.TrimSpace(input.Content)
	if content == "" && title == "" {
		return nil, false, ErrContentRequired
	}
	if len([]rune(content)) > 20000 {
		return nil, false, ErrContentTooLong
	}
	if content == "" {
		content = title
	}
	if title == "" {
		title = deriveTitle(content)
	}
	link := strings.TrimSpace(input.Link)
	if len([]rune(link)) > 500 {
		return nil, false, ErrLinkTooLong
	}

	summary := strings.TrimSpace(input.Summary)
	if summary == "" {
		summary = truncateRunes(content, 200)
	}

	now := time.Now().UTC()
	createdAt := now
	if input.PublishedAt != nil && !input.PublishedAt.IsZero() {
		createdAt = input.PublishedAt.UTC()
	}

	item := &Announcement{
		OwnerOpenID:      owner,
		ExternalID:       externalID,
		Title:            truncateRunes(title, 120),
		Content:          content,
		Brand:            truncateRunes(strings.TrimSpace(input.Brand), 80),
		Product:          truncateRunes(strings.TrimSpace(input.Product), 100),
		Category:         truncateRunes(strings.TrimSpace(input.Category), 30),
		Audience:         truncateRunes(strings.TrimSpace(input.Audience), 30),
		City:             truncateRunes(strings.TrimSpace(input.City), 60),
		CityTier:         truncateRunes(strings.TrimSpace(input.CityTier), 30),
		FansMin:          nonNegative(input.FansMin),
		FansMax:          nonNegative(input.FansMax),
		ContentFormat:    truncateRunes(strings.TrimSpace(input.ContentFormat), 30),
		Budget:           truncateRunes(strings.TrimSpace(input.Budget), 200),
		Deadline:         truncateRunes(strings.TrimSpace(input.Deadline), 200),
		Contact:          truncateRunes(strings.TrimSpace(input.Contact), 200),
		Summary:          truncateRunes(summary, 200),
		Tags:             sanitizeTags(input.Tags),
		Link:             link,
		Source:           source,
		Status:           StatusUnregistered,
		ExtractionStatus: "ok",
		LLMModel:         source,
		ExtractedAt:      &now,
		CreatedAt:        createdAt,
		UpdatedAt:        now,
	}

	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	id, created, err := s.store.UpsertCollected(queryCtx, owner, item)
	if err != nil {
		return nil, false, err
	}
	item.ID = id
	return item, created, nil
}

// AdminList 返回后台通告列表，不强制按 owner 过滤。
func (s *Service) AdminList(ctx context.Context, query AdminListQuery) (ListResult, error) {
	if query.Page < 1 {
		query.Page = 1
	}
	if query.PageSize < 1 {
		query.PageSize = 20
	}
	if query.PageSize > 100 {
		query.PageSize = 100
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	items, total, err := s.store.AdminList(queryCtx, query)
	if err != nil {
		return ListResult{}, err
	}
	public := make([]PublicAnnouncement, 0, len(items))
	for i := range items {
		public = append(public, items[i].Public())
	}
	return ListResult{Items: public, Total: total, Page: query.Page, PageSize: query.PageSize}, nil
}

// AdminGet 返回后台通告详情，包含 owner 和报名记录。
func (s *Service) AdminGet(ctx context.Context, id string) (*Announcement, error) {
	objectID, err := bson.ObjectIDFromHex(strings.TrimSpace(id))
	if err != nil {
		return nil, ErrNotFound
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return s.store.AdminGet(queryCtx, objectID)
}

func (s *Service) Get(ctx context.Context, owner, id string) (PublicAnnouncement, error) {
	objectID, err := bson.ObjectIDFromHex(strings.TrimSpace(id))
	if err != nil {
		return PublicAnnouncement{}, ErrNotFound
	}

	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	item, err := s.store.Get(queryCtx, owner, objectID)
	if err != nil {
		return PublicAnnouncement{}, err
	}
	return item.Public(), nil
}

func (s *Service) Register(ctx context.Context, owner, announcementID, accountID string, scheduledAt time.Time, address string) (RegistrationResult, error) {
	announcementOID, err := bson.ObjectIDFromHex(strings.TrimSpace(announcementID))
	if err != nil {
		return RegistrationResult{}, ErrNotFound
	}
	accountOID, err := bson.ObjectIDFromHex(strings.TrimSpace(accountID))
	if err != nil {
		return RegistrationResult{}, ErrNotFound
	}
	if scheduledAt.IsZero() {
		return RegistrationResult{}, ErrScheduleRequired
	}
	address = strings.TrimSpace(address)
	if address == "" {
		return RegistrationResult{}, ErrAddressRequired
	}
	if len([]rune(address)) > 200 {
		return RegistrationResult{}, ErrAddressTooLong
	}
	scheduledAt = scheduledAt.UTC()

	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if err := s.store.AddRegistration(queryCtx, owner, announcementOID, accountOID, scheduledAt, address); err != nil {
		return RegistrationResult{}, err
	}
	return RegistrationResult{
		AnnouncementID: announcementOID.Hex(),
		AccountID:      accountOID.Hex(),
		ScheduledAt:    scheduledAt,
		Address:        address,
		Registered:     true,
	}, nil
}

func (s *Service) ListRegistrationSchedules(ctx context.Context, owner string) ([]RegistrationSchedule, error) {
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	items, err := s.store.ListWithRegistrations(queryCtx, owner)
	if err != nil {
		return nil, err
	}

	schedules := make([]RegistrationSchedule, 0)
	for i := range items {
		for _, registration := range items[i].Registrations {
			schedules = append(schedules, RegistrationSchedule{
				AnnouncementID:    items[i].ID.Hex(),
				AnnouncementTitle: items[i].Title,
				Brand:             items[i].Brand,
				AccountID:         registration.AccountID.Hex(),
				ScheduledAt:       registration.ScheduledAt,
				Address:           registration.Address,
			})
		}
	}
	return schedules, nil
}

func (s *Service) Remove(ctx context.Context, owner, id string) error {
	objectID, err := bson.ObjectIDFromHex(strings.TrimSpace(id))
	if err != nil {
		return ErrNotFound
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return s.store.Remove(queryCtx, owner, objectID)
}

func (s *Service) Complete(ctx context.Context, owner, id string) error {
	objectID, err := bson.ObjectIDFromHex(strings.TrimSpace(id))
	if err != nil {
		return ErrNotFound
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return s.store.Complete(queryCtx, owner, objectID)
}

func (s *Service) List(ctx context.Context, owner string, query ListQuery) (ListResult, error) {
	if query.Page < 1 {
		query.Page = 1
	}
	if query.PageSize < 1 {
		query.PageSize = 20
	}
	if query.PageSize > 50 {
		query.PageSize = 50
	}

	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	items, total, err := s.store.List(queryCtx, owner, query)
	if err != nil {
		return ListResult{}, err
	}

	public := make([]PublicAnnouncement, 0, len(items))
	for i := range items {
		public = append(public, items[i].Public())
	}
	return ListResult{
		Items:    public,
		Total:    total,
		Page:     query.Page,
		PageSize: query.PageSize,
	}, nil
}

func sanitizeTags(tags []string) []string {
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		tag = truncateRunes(tag, 20)
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		out = append(out, tag)
		if len(out) >= 8 {
			break
		}
	}
	return out
}

func nonNegative(v int) int {
	if v < 0 {
		return 0
	}
	return v
}
