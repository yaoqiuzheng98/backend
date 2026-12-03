package collector

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"xhs-pool/internal/announcement"
)

const (
	defaultPageSize = 20
	maxPageSize     = 50
	maxErrors       = 10
	// 上游分页异常时的安全上限，不是业务配置。
	maxCollectPages = 1000
)

type Request struct {
	Provider  string              `json:"provider"`
	Cursor    string              `json:"cursor"`
	PageSize  int                 `json:"page_size"`
	TaskTypes []int               `json:"task_types"`
	Filters   map[string][]string `json:"filters"`

	// Progress 是内部回调，不参与 HTTP JSON 绑定。
	Progress func(Progress) `json:"-"`
}

type Result struct {
	Provider string   `json:"provider"`
	Pages    int      `json:"pages"`
	Fetched  int      `json:"fetched"`
	Created  int      `json:"created"`
	Updated  int      `json:"updated"`
	Skipped  int      `json:"skipped"`
	Failed   int      `json:"failed"`
	Errors   []string `json:"errors,omitempty"`
}

// Service 负责编排采集流程：分页、去重、补详情、归一化落库。
// 供应商只负责 HTTP 和字段映射。
type Service struct {
	announcements *announcement.Service
	providers     map[string]Provider

	mu sync.Mutex
}

func NewService(announcements *announcement.Service) *Service {
	return &Service{
		announcements: announcements,
		providers:     make(map[string]Provider),
	}
}

// ConfigureCrab 更新螃蟹通告采集参数；与 Collect 共用锁，避免运行中改配置。
func (s *Service) ConfigureCrab(opts CrabOptions) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if provider, ok := s.providers[CrabProviderName].(*CrabProvider); ok {
		provider.UpdateOptions(opts)
	}
}

// ConfigureTungea 更新探鲸采集参数；与 Collect 共用锁，避免运行中改配置。
func (s *Service) ConfigureTungea(opts TungeaOptions) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if provider, ok := s.providers[TungeaProviderName].(*TungeaProvider); ok {
		provider.UpdateOptions(opts)
	}
}

// ConfigureBowl 更新一碗通告采集参数；与 Collect 共用锁。
func (s *Service) ConfigureBowl(opts BowlOptions) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if provider, ok := s.providers[BowlProviderName].(*BowlProvider); ok {
		provider.UpdateOptions(opts)
	}
}

func (s *Service) Register(provider Provider) {
	if provider == nil || strings.TrimSpace(provider.Name()) == "" {
		return
	}
	s.providers[provider.Name()] = provider
}

func (s *Service) Providers() []string {
	names := make([]string, 0, len(s.providers))
	for name := range s.providers {
		names = append(names, name)
	}
	return names
}

func (s *Service) Collect(ctx context.Context, owner string, req Request) (Result, error) {
	providerName := strings.TrimSpace(req.Provider)
	result := Result{Provider: providerName}
	provider, ok := s.providers[providerName]
	if !ok {
		return result, ErrProviderNotFound
	}

	// 单实例内串行采集，避免同一账号同时拉取造成重复请求和上游压力。
	s.mu.Lock()
	defer s.mu.Unlock()

	pageSize := req.PageSize
	if pageSize <= 0 {
		pageSize = defaultPageSize
	}
	if pageSize > maxPageSize {
		pageSize = maxPageSize
	}

	filters := cloneFilters(req.Filters)
	if len(req.TaskTypes) > 0 {
		filters["task_types"] = filters["task_types"][:0]
		for _, taskType := range req.TaskTypes {
			filters["task_types"] = append(filters["task_types"], fmt.Sprintf("%d", taskType))
		}
	}

	startedAt := time.Now().UTC()
	progress := Progress{
		Provider:  providerName,
		Status:    ProgressRunning,
		StartedAt: startedAt,
	}
	report := func() {
		progress.Fetched = result.Fetched
		progress.Created = result.Created
		progress.Updated = result.Updated
		progress.Skipped = result.Skipped
		progress.Failed = result.Failed
		progress.ElapsedMS = time.Since(startedAt).Milliseconds()
		progress.UpdatedAt = time.Now().UTC()
		if req.Progress != nil {
			req.Progress(progress)
		}
	}
	report()

	cursor := strings.TrimSpace(req.Cursor)
	seenCursors := make(map[string]bool)
	for page := 0; ; page++ {
		if page >= maxCollectPages {
			result.addError(fmt.Sprintf("达到单次采集安全上限 %d 页，已停止", maxCollectPages))
			break
		}
		if cursor != "" {
			if seenCursors[cursor] {
				result.addError("上游分页游标重复，已停止")
				break
			}
			seenCursors[cursor] = true
		}
		progress.Page = page + 1
		progress.PageItems = 0
		progress.Current = ""
		report()

		pageData, err := provider.FetchPage(ctx, PageRequest{
			Cursor:  cursor,
			Limit:   pageSize,
			Filters: filters,
		})
		if err != nil {
			progress.Status = ProgressFailed
			progress.Message = err.Error()
			now := time.Now().UTC()
			progress.FinishedAt = &now
			report()
			return result, err
		}
		result.Pages++
		result.Fetched += len(pageData.Items)
		if pageData.Total > 0 {
			progress.Total = pageData.Total
		}
		progress.PageItems = len(pageData.Items)
		report()

		for _, draft := range pageData.Items {
			externalID := strings.TrimSpace(draft.ExternalID)
			if externalID == "" {
				result.Failed++
				result.addError("采集到一条没有外部 ID 的通告")
				progress.Current = "(无外部ID)"
				report()
				continue
			}
			progress.Current = externalID
			report()

			if draft.NeedsDetail {
				detailer, ok := provider.(DetailProvider)
				if !ok {
					result.Failed++
					result.addError(fmt.Sprintf("%s 缺少详情能力: %s", provider.Name(), externalID))
					report()
					continue
				}
				detail, detailErr := detailer.FetchDetail(ctx, externalID)
				if detailErr != nil {
					result.Failed++
					result.addError(fmt.Sprintf("%s: %v", externalID, detailErr))
					report()
					continue
				}
				draft = detail
			}

			item, created, upsertErr := s.announcements.UpsertCollected(ctx, owner, toCollectedInput(provider.Name(), draft))
			if upsertErr != nil {
				result.Failed++
				result.addError(fmt.Sprintf("%s: %v", externalID, upsertErr))
				report()
				continue
			}
			if created {
				result.Created++
			} else {
				result.Updated++
			}
			report()
			if !draft.SkipImageSync {
				if imageErr := s.announcements.ReplaceCollectedImages(ctx, owner, item.ID, draft.ImageURLs); imageErr != nil {
					result.addError(fmt.Sprintf("%s images: %v", externalID, imageErr))
				}
			}
		}

		progress.Current = ""
		report()
		if !pageData.HasMore {
			break
		}
		nextCursor := strings.TrimSpace(pageData.NextCursor)
		if nextCursor == "" || nextCursor == cursor {
			result.addError("上游分页游标没有前进，已停止")
			break
		}
		cursor = nextCursor
	}

	progress.Status = ProgressOK
	if result.Failed > 0 || len(result.Errors) > 0 {
		progress.Status = ProgressPartial
	}
	now := time.Now().UTC()
	progress.FinishedAt = &now
	progress.Current = ""
	report()
	return result, nil
}

func (r *Result) addError(message string) {
	if len(r.Errors) >= maxErrors {
		return
	}
	r.Errors = append(r.Errors, message)
}

func cloneFilters(in map[string][]string) map[string][]string {
	out := make(map[string][]string, len(in)+1)
	for key, values := range in {
		copied := make([]string, len(values))
		copy(copied, values)
		out[key] = copied
	}
	return out
}

func toCollectedInput(source string, draft Draft) announcement.CollectedInput {
	return announcement.CollectedInput{
		Source:        source,
		ExternalID:    draft.ExternalID,
		Title:         draft.Title,
		Content:       draft.Content,
		Brand:         draft.Brand,
		Product:       draft.Product,
		Category:      draft.Category,
		Audience:      draft.Audience,
		City:          draft.City,
		CityTier:      draft.CityTier,
		FansMin:       draft.FansMin,
		FansMax:       draft.FansMax,
		ContentFormat: draft.ContentFormat,
		Budget:        draft.Budget,
		Deadline:      draft.Deadline,
		Contact:       draft.Contact,
		Summary:       draft.Summary,
		Tags:          draft.Tags,
		Link:          draft.Link,
		RawPayload:    draft.RawPayload,
		PublishedAt:   draft.PublishedAt,
	}
}
