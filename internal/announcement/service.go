package announcement

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"xhs-pool/internal/platform/deepseek"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type Extractor interface {
	Extract(ctx context.Context, content string) (deepseek.Extraction, error)
	ModelName() string
}

// Normalizer 把供应商的自由文本归一化到我们的有限枚举。
type Normalizer interface {
	Brand(ctx context.Context, raw string) string
	Category(ctx context.Context, raw string) string
	Audience(ctx context.Context, raw string) string
	City(ctx context.Context, raw string) string
	CityTier(ctx context.Context, raw string) string
	ContentFormat(ctx context.Context, raw string) string
}

type Service struct {
	store         Store
	registrations RegistrationStore
	rawStore      RawStore
	extractor     Extractor
	normalizer    Normalizer
	images        ImageStore
	httpClient    *http.Client
}

func (s *Service) SetNormalizer(normalizer Normalizer) {
	s.normalizer = normalizer
}

func (s *Service) SetRawStore(rawStore RawStore) {
	s.rawStore = rawStore
}

func (s *Service) saveRaw(ctx context.Context, item *AnnouncementRaw) {
	if s.rawStore == nil || item.AnnouncementID.IsZero() {
		return
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := s.rawStore.Upsert(queryCtx, item); err != nil {
		log.Printf("[announcement] save raw data %s: %v", item.AnnouncementID.Hex(), err)
	}
}

func NewService(store Store, extractor Extractor, registrations RegistrationStore) *Service {
	return &Service{
		store:         store,
		registrations: registrations,
		extractor:     extractor,
		httpClient:    &http.Client{Timeout: 15 * time.Second},
	}
}

func (s *Service) Import(ctx context.Context, owner string, input ImportInput) (PublicAnnouncement, error) {
	rawContent := strings.TrimSpace(input.RawContent)
	if rawContent == "" {
		rawContent = strings.TrimSpace(input.Content)
	}
	title := strings.TrimSpace(input.Title)
	brand := strings.TrimSpace(input.Brand)
	link := strings.TrimSpace(input.Link)

	if rawContent == "" && link == "" {
		return PublicAnnouncement{}, ErrContentRequired
	}
	if link == "" {
		link = extractLink(rawContent)
	}
	if rawContent == "" {
		rawContent = link
		if title == "" {
			title = "通告链接"
		}
	}
	if len([]rune(rawContent)) > 20000 {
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
		got, err := s.extractor.Extract(ctx, rawContent)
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
		title = deriveTitle(rawContent)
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
	rawFields := RawFields{
		Title:         truncateRunes(title, 120),
		Brand:         truncateRunes(brand, 80),
		Product:       truncateRunes(ex.Product, 100),
		Category:      truncateRunes(ex.Category, 120),
		Audience:      truncateRunes(ex.Audience, 60),
		City:          truncateRunes(ex.City, 120),
		CityTier:      truncateRunes(ex.CityTier, 60),
		ContentFormat: truncateRunes(ex.ContentFormat, 60),
		Tags:          sanitizeTags(ex.Tags),
		FansMin:       nonNegative(int(ex.FansMin)),
		FansMax:       nonNegative(int(ex.FansMax)),
		Budget:        truncateRunes(ex.Budget, 200),
		Deadline:      truncateRunes(ex.Deadline, 200),
		Contact:       truncateRunes(ex.Contact, 200),
		Summary:       truncateRunes(ex.Summary, 200),
		Link:          link,
	}
	item := &Announcement{
		OwnerOpenID:      owner,
		Title:            rawFields.Title,
		ContentPreview:   truncateRunes(rawContent, 200),
		Brand:            rawFields.Brand,
		Product:          rawFields.Product,
		Category:         rawFields.Category,
		Audience:         rawFields.Audience,
		City:             rawFields.City,
		CityTier:         rawFields.CityTier,
		FansMin:          rawFields.FansMin,
		FansMax:          rawFields.FansMax,
		ContentFormat:    rawFields.ContentFormat,
		Budget:           rawFields.Budget,
		Deadline:         rawFields.Deadline,
		Contact:          rawFields.Contact,
		Summary:          rawFields.Summary,
		Tags:             rawFields.Tags,
		Link:             rawFields.Link,
		Source:           source,
		Visibility:       VisibilityPrivate,
		ExtractionStatus: status,
		LLMModel:         model,
		ExtractedAt:      extractedAt,
		CreatedAt:        now,
		UpdatedAt:        now,
	}

	if strings.TrimSpace(item.Category) == "" {
		item.Category = inferCategory(item.Title + "\n" + rawContent + "\n" + strings.Join(item.Tags, " "))
	}
	if strings.TrimSpace(item.ContentFormat) == "" {
		item.ContentFormat = inferContentFormat(item.Title + "\n" + rawContent)
	}
	s.normalizeAnnouncement(ctx, item)

	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := s.store.Insert(queryCtx, item); err != nil {
		return PublicAnnouncement{}, err
	}
	s.saveRaw(ctx, &AnnouncementRaw{
		AnnouncementID: item.ID,
		Source:         source,
		RawContent:     rawContent,
		RawFields:      rawFields,
		Payload: map[string]any{
			"content": rawContent,
			"link":    link,
			"title":   title,
			"brand":   brand,
		},
		FetchedAt: now,
	})
	return item.Public(), nil
}

// UpsertCollected 写入或更新外部采集通告；报名记录在独立集合，不会被采集覆盖。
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

	rawFields := RawFields{
		Title:         truncateRunes(title, 120),
		Brand:         truncateRunes(strings.TrimSpace(input.Brand), 80),
		Product:       truncateRunes(strings.TrimSpace(input.Product), 100),
		Category:      truncateRunes(strings.TrimSpace(input.Category), 120),
		Audience:      truncateRunes(strings.TrimSpace(input.Audience), 60),
		City:          truncateRunes(strings.TrimSpace(input.City), 120),
		CityTier:      truncateRunes(strings.TrimSpace(input.CityTier), 60),
		ContentFormat: truncateRunes(strings.TrimSpace(input.ContentFormat), 60),
		Tags:          sanitizeTags(input.Tags),
		FansMin:       nonNegative(input.FansMin),
		FansMax:       nonNegative(input.FansMax),
		Budget:        truncateRunes(strings.TrimSpace(input.Budget), 200),
		Deadline:      truncateRunes(strings.TrimSpace(input.Deadline), 200),
		Contact:       truncateRunes(strings.TrimSpace(input.Contact), 200),
		Summary:       truncateRunes(summary, 200),
		Link:          link,
	}
	item := &Announcement{
		OwnerOpenID:      owner,
		ExternalID:       externalID,
		Title:            rawFields.Title,
		ContentPreview:   truncateRunes(content, 200),
		Brand:            rawFields.Brand,
		Product:          rawFields.Product,
		Category:         rawFields.Category,
		Audience:         rawFields.Audience,
		City:             rawFields.City,
		CityTier:         rawFields.CityTier,
		FansMin:          rawFields.FansMin,
		FansMax:          rawFields.FansMax,
		ContentFormat:    rawFields.ContentFormat,
		Budget:           rawFields.Budget,
		Deadline:         rawFields.Deadline,
		Contact:          rawFields.Contact,
		Summary:          rawFields.Summary,
		Tags:             rawFields.Tags,
		Link:             rawFields.Link,
		Source:           source,
		Visibility:       VisibilityPublic,
		ExtractionStatus: "ok",
		LLMModel:         source,
		ExtractedAt:      &now,
		CreatedAt:        createdAt,
		UpdatedAt:        now,
	}

	if strings.TrimSpace(item.Category) == "" {
		item.Category = inferCategory(item.Title + "\n" + content + "\n" + strings.Join(item.Tags, " "))
	}
	if strings.TrimSpace(item.ContentFormat) == "" {
		item.ContentFormat = inferContentFormat(item.Title + "\n" + content)
	}
	s.normalizeAnnouncement(ctx, item)
	if item.Visibility == VisibilityPublic {
		if summary := buildSummaryTemplate(item); summary != "" {
			item.Summary = summary
		}
	}

	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	id, created, err := s.store.UpsertCollected(queryCtx, owner, item)
	if err != nil {
		return nil, false, err
	}
	item.ID = id
	s.saveRaw(ctx, &AnnouncementRaw{
		AnnouncementID: id,
		Source:         source,
		ExternalID:     externalID,
		RawContent:     content,
		RawFields:      rawFields,
		Payload:        input.RawPayload,
		FetchedAt:      now,
	})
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
	rows, total, err := s.store.AdminList(queryCtx, query)
	if err != nil {
		return ListResult{}, err
	}
	public := make([]PublicAnnouncement, 0, len(rows))
	for i := range rows {
		public = append(public, rows[i].Public())
	}
	return ListResult{Items: public, Total: total, Page: query.Page, PageSize: query.PageSize}, nil
}

// AdminGet 返回后台通告详情，包含发布者。
func (s *Service) AdminGet(ctx context.Context, id string) (*Announcement, error) {
	objectID, err := bson.ObjectIDFromHex(strings.TrimSpace(id))
	if err != nil {
		return nil, ErrNotFound
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return s.store.AdminGet(queryCtx, objectID)
}

// AdminRegistrations 返回一条通告下所有用户的报名记录。
func (s *Service) AdminRegistrations(ctx context.Context, id string) ([]Registration, error) {
	objectID, err := bson.ObjectIDFromHex(strings.TrimSpace(id))
	if err != nil {
		return nil, ErrNotFound
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return s.registrations.ListByAnnouncementAll(queryCtx, objectID)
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
	counts, err := s.registrations.Counts(queryCtx, objectID, owner)
	if err != nil {
		return PublicAnnouncement{}, err
	}
	public := item.Public()
	public.RegistrationCount = counts.Total
	public.RegisteredCount = counts.Registered
	public.CompletedCount = counts.Completed
	public.Status = counts.Status(item.RemovedAt)
	if s.rawStore != nil {
		if raw, err := s.rawStore.Get(queryCtx, objectID); err == nil {
			public.RawContent = raw.RawContent
			public.Content = raw.RawContent
		} else if !errors.Is(err, ErrRawNotFound) {
			log.Printf("[announcement] load raw data %s: %v", objectID.Hex(), err)
		}
	}
	return public, nil
}

// GetRaw 返回通告最近的原始数据快照，供后台详情展示。
// SourceTarget 返回通告来源和外部 ID，供报名跳转使用。
func (s *Service) SourceTarget(ctx context.Context, owner, id string) (string, string, error) {
	objectID, err := bson.ObjectIDFromHex(strings.TrimSpace(id))
	if err != nil {
		return "", "", ErrNotFound
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	item, err := s.store.Get(queryCtx, owner, objectID)
	if err != nil {
		return "", "", err
	}
	return item.Source, item.ExternalID, nil
}

func (s *Service) GetRaw(ctx context.Context, id string) (*AnnouncementRaw, error) {
	objectID, err := bson.ObjectIDFromHex(strings.TrimSpace(id))
	if err != nil {
		return nil, ErrNotFound
	}
	if s.rawStore == nil {
		return nil, ErrRawNotFound
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return s.rawStore.Get(queryCtx, objectID)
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

	item, err := s.store.Get(queryCtx, owner, announcementOID)
	if err != nil {
		return RegistrationResult{}, err
	}
	if item.RemovedAt != nil {
		return RegistrationResult{}, ErrAnnouncementRemoved
	}

	registration := &Registration{
		AnnouncementID: announcementOID,
		OwnerOpenID:    owner,
		AccountID:      accountOID,
		Status:         StatusRegistered,
		ScheduledAt:    scheduledAt,
		Address:        address,
	}
	existing, err := s.registrations.FindByAccount(queryCtx, announcementOID, accountOID)
	if err != nil && !errors.Is(err, ErrRegistrationNotFound) {
		return RegistrationResult{}, err
	}
	if existing != nil {
		if existing.Status == StatusCompleted {
			return RegistrationResult{}, ErrRegistrationCompleted
		}
		registration.RegisteredAt = existing.RegisteredAt
		registration.CreatedAt = existing.CreatedAt
	}
	if _, err := s.registrations.Upsert(queryCtx, registration); err != nil {
		return RegistrationResult{}, err
	}

	return RegistrationResult{
		AnnouncementID: announcementOID.Hex(),
		AccountID:      accountOID.Hex(),
		ScheduledAt:    scheduledAt,
		Address:        address,
		Status:         StatusRegistered,
		Registered:     true,
	}, nil
}

// UserRegistrations 返回当前用户在一条通告下的报名记录，用于匹配页标记账号。
func (s *Service) UserRegistrations(ctx context.Context, owner, announcementID string) ([]Registration, error) {
	objectID, err := bson.ObjectIDFromHex(strings.TrimSpace(announcementID))
	if err != nil {
		return nil, ErrNotFound
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return s.registrations.ListByAnnouncement(queryCtx, objectID, owner)
}

// DeleteRegistrationsForAccount 删除某个账号的全部报名和日程记录。
func (s *Service) DeleteRegistrationsForAccount(ctx context.Context, owner, accountID string) (int64, error) {
	objectID, err := bson.ObjectIDFromHex(strings.TrimSpace(accountID))
	if err != nil {
		return 0, ErrRegistrationNotFound
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return s.registrations.DeleteByAccount(queryCtx, owner, objectID)
}

func (s *Service) ListRegistrationSchedules(ctx context.Context, owner string) ([]RegistrationSchedule, error) {
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return s.registrations.ListSchedules(queryCtx, owner)
}

func (s *Service) Remove(ctx context.Context, owner, id string) error {
	objectID, err := bson.ObjectIDFromHex(strings.TrimSpace(id))
	if err != nil {
		return ErrNotFound
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	item, err := s.store.Get(queryCtx, owner, objectID)
	if err != nil {
		return err
	}
	if item.VisibilityOrDefault() == VisibilityPublic {
		return ErrSharedCannotRemove
	}
	if item.RemovedAt != nil {
		return ErrCannotRemove
	}
	total, err := s.registrations.CountAll(queryCtx, objectID)
	if err != nil {
		return err
	}
	if total > 0 {
		return ErrCannotRemove
	}
	return s.store.SetRemovedAt(queryCtx, owner, objectID, time.Now().UTC())
}

// Complete 完成当前用户在该通告下所有待完成的报名，返回完成条数。
func (s *Service) Complete(ctx context.Context, owner, id string) (int64, error) {
	objectID, err := bson.ObjectIDFromHex(strings.TrimSpace(id))
	if err != nil {
		return 0, ErrNotFound
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	item, err := s.store.Get(queryCtx, owner, objectID)
	if err != nil {
		return 0, err
	}
	if item.RemovedAt != nil {
		return 0, ErrCannotComplete
	}
	completed, err := s.registrations.Complete(queryCtx, owner, objectID)
	if err != nil {
		return 0, err
	}
	if completed == 0 {
		return 0, ErrCannotComplete
	}
	return completed, nil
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

	rows, total, err := s.store.List(queryCtx, owner, query)
	if err != nil {
		return ListResult{}, err
	}

	public := make([]PublicAnnouncement, 0, len(rows))
	for i := range rows {
		public = append(public, rows[i].Public())
	}
	return ListResult{
		Items:    public,
		Total:    total,
		Page:     query.Page,
		PageSize: query.PageSize,
	}, nil
}

func (s *Service) normalizeAnnouncement(ctx context.Context, item *Announcement) {
	item.BudgetValue = budgetFloorValue(item.Budget)
	if s.normalizer == nil {
		return
	}
	item.Brand = truncateRunes(s.normalizer.Brand(ctx, item.Brand), 80)
	item.Category = truncateRunes(s.normalizer.Category(ctx, item.Category), 120)
	item.Audience = truncateRunes(s.normalizer.Audience(ctx, item.Audience), 60)
	item.City = truncateRunes(s.normalizer.City(ctx, item.City), 120)
	tier := s.normalizer.CityTier(ctx, item.City)
	if tier == "" {
		tier = s.normalizer.CityTier(ctx, item.CityTier)
	}
	item.CityTier = truncateRunes(tier, 60)
	item.ContentFormat = truncateRunes(s.normalizer.ContentFormat(ctx, item.ContentFormat), 60)
	item.Tags = s.normalizeTags(ctx, item.Tags)
}

func (s *Service) normalizeTags(ctx context.Context, tags []string) []string {
	if s.normalizer == nil || len(tags) == 0 {
		return tags
	}
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		// 标签里经常混入城市和供应商原始赛道，用赛道字典清洗一遍。
		// 多值标签拆开，方便和已有标签去重。
		for _, value := range strings.Split(s.normalizer.Category(ctx, tag), "/") {
			value = strings.TrimSpace(value)
			if value != "" {
				out = append(out, value)
			}
		}
	}
	return sanitizeTags(out)
}

func (s *Service) normalizedFields(ctx context.Context, item *Announcement) bson.M {
	fields := bson.M{}
	if value := budgetFloorValue(item.Budget); value != item.BudgetValue {
		fields["budget_value"] = value
	}
	if s.normalizer == nil {
		return fields
	}
	set := func(key, current, next string, limit int) {
		next = truncateRunes(next, limit)
		if next != "" && next != current {
			fields[key] = next
		}
	}
	set("brand", item.Brand, s.normalizer.Brand(ctx, item.Brand), 80)
	set("category", item.Category, s.normalizer.Category(ctx, item.Category), 120)
	set("audience", item.Audience, s.normalizer.Audience(ctx, item.Audience), 60)
	set("city", item.City, s.normalizer.City(ctx, item.City), 120)
	tier := s.normalizer.CityTier(ctx, item.City)
	if tier == "" {
		tier = s.normalizer.CityTier(ctx, item.CityTier)
	}
	set("city_tier", item.CityTier, tier, 60)
	set("content_format", item.ContentFormat, s.normalizer.ContentFormat(ctx, item.ContentFormat), 60)
	if tags := s.normalizeTags(ctx, item.Tags); !slices.Equal(tags, item.Tags) {
		fields["tags"] = tags
	}
	return fields
}

func (s *Service) normalizedFieldsFromRaw(ctx context.Context, current *Announcement, raw RawFields) bson.M {
	if s.normalizer == nil {
		return nil
	}
	fields := bson.M{}
	set := func(key, currentValue, rawValue, normalized string, limit int) {
		if strings.TrimSpace(rawValue) == "" {
			// 原始快照没有这个字段时保留当前值，避免把供应商没提供的字段清空。
			return
		}
		normalized = truncateRunes(normalized, limit)
		if normalized != currentValue {
			fields[key] = normalized
		}
	}
	set("brand", current.Brand, raw.Brand, s.normalizer.Brand(ctx, raw.Brand), 80)
	set("category", current.Category, raw.Category, s.normalizer.Category(ctx, raw.Category), 120)
	set("audience", current.Audience, raw.Audience, s.normalizer.Audience(ctx, raw.Audience), 60)
	set("city", current.City, raw.City, s.normalizer.City(ctx, raw.City), 120)
	set("content_format", current.ContentFormat, raw.ContentFormat, s.normalizer.ContentFormat(ctx, raw.ContentFormat), 60)
	if strings.TrimSpace(raw.City) != "" || strings.TrimSpace(raw.CityTier) != "" {
		tier := s.normalizer.CityTier(ctx, raw.City)
		if tier == "" {
			tier = s.normalizer.CityTier(ctx, raw.CityTier)
		}
		tier = truncateRunes(tier, 60)
		if tier != current.CityTier {
			fields["city_tier"] = tier
		}
	}
	if len(raw.Tags) > 0 {
		if tags := s.normalizeTags(ctx, raw.Tags); !slices.Equal(tags, current.Tags) {
			fields["tags"] = tags
		}
	}
	if value := budgetFloorValue(current.Budget); value != current.BudgetValue {
		fields["budget_value"] = value
	}
	return fields
}

// Renormalize 按当前字典重新归一化历史通告，供后台修改别名后刷新数据。
func (s *Service) Renormalize(ctx context.Context) (int, error) {
	if s.normalizer == nil {
		return 0, nil
	}
	const batchSize = 200
	updated := 0
	skip := 0
	for {
		items, err := s.store.ListAll(ctx, skip, batchSize)
		if err != nil {
			return updated, err
		}
		if len(items) == 0 {
			break
		}
		for i := range items {
			fields := s.normalizedFields(ctx, &items[i])
			rawText := ""
			if s.rawStore != nil {
				raw, err := s.rawStore.Get(ctx, items[i].ID)
				if err == nil {
					rawText = raw.RawContent
					if !raw.RawFields.IsZero() {
						fields = s.normalizedFieldsFromRaw(ctx, &items[i], raw.RawFields)
					}
				} else if !errors.Is(err, ErrRawNotFound) {
					log.Printf("[announcement] load raw for renormalize %s: %v", items[i].ID.Hex(), err)
				}
			}
			category := items[i].Category
			if value, ok := fields["category"].(string); ok {
				category = value
			}
			contentFormat := items[i].ContentFormat
			if value, ok := fields["content_format"].(string); ok {
				contentFormat = value
			}
			needCategory := strings.TrimSpace(category) == ""
			needFormat := strings.TrimSpace(contentFormat) == ""
			if needCategory || needFormat {
				text := strings.Join([]string{
					items[i].Title,
					items[i].ContentPreview,
					items[i].Summary,
					strings.Join(items[i].Tags, " "),
					rawText,
				}, "\n")
				if needCategory {
					if inferred := inferCategory(text); inferred != "" {
						fields["category"] = inferred
					}
				}
				if needFormat {
					if inferred := inferContentFormat(text); inferred != "" {
						fields["content_format"] = inferred
					}
				}
			}
			if items[i].VisibilityOrDefault() == VisibilityPublic {
				summaryItem := items[i]
				applySummaryField(fields, "brand", &summaryItem.Brand)
				applySummaryField(fields, "category", &summaryItem.Category)
				applySummaryField(fields, "audience", &summaryItem.Audience)
				applySummaryField(fields, "city", &summaryItem.City)
				applySummaryField(fields, "city_tier", &summaryItem.CityTier)
				applySummaryField(fields, "content_format", &summaryItem.ContentFormat)
				if summary := buildSummaryTemplate(&summaryItem); summary != "" && summary != items[i].Summary {
					fields["summary"] = summary
				}
			}
			if len(fields) == 0 {
				continue
			}
			if err := s.store.UpdateNormalized(ctx, items[i].ID, fields); err != nil {
				return updated, err
			}
			updated++
		}
		skip += len(items)
	}
	return updated, nil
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
