package collector

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"xhs-pool/internal/announcement"
)

const (
	defaultMaxPages = 1
	maxMaxPages     = 20
	defaultPageSize = 20
	maxPageSize     = 50
	maxErrors       = 10
)

type Request struct {
	Provider        string              `json:"provider"`
	Cursor          string              `json:"cursor"`
	MaxPages        int                 `json:"max_pages"`
	PageSize        int                 `json:"page_size"`
	TaskTypes       []int               `json:"task_types"`
	Filters         map[string][]string `json:"filters"`
	RefreshExisting bool                `json:"refresh_existing"`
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

	maxPages := req.MaxPages
	if maxPages <= 0 {
		maxPages = defaultMaxPages
	}
	if maxPages > maxMaxPages {
		maxPages = maxMaxPages
	}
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

	cursor := strings.TrimSpace(req.Cursor)
	for page := 0; page < maxPages; page++ {
		pageData, err := provider.FetchPage(ctx, PageRequest{
			Cursor:  cursor,
			Limit:   pageSize,
			Filters: filters,
		})
		if err != nil {
			return result, err
		}
		result.Pages++
		result.Fetched += len(pageData.Items)

		ids := make([]string, 0, len(pageData.Items))
		for _, draft := range pageData.Items {
			if id := strings.TrimSpace(draft.ExternalID); id != "" {
				ids = append(ids, id)
			}
		}
		existing, err := s.announcements.ExistingExternalIDs(ctx, owner, provider.Name(), ids)
		if err != nil {
			return result, fmt.Errorf("check existing announcements: %w", err)
		}

		for _, draft := range pageData.Items {
			externalID := strings.TrimSpace(draft.ExternalID)
			if externalID == "" {
				result.Failed++
				result.addError("采集到一条没有外部 ID 的通告")
				continue
			}
			if existing[externalID] && !req.RefreshExisting {
				result.Skipped++
				continue
			}
			if draft.NeedsDetail {
				detailer, ok := provider.(DetailProvider)
				if !ok {
					result.Failed++
					result.addError(fmt.Sprintf("%s 缺少详情能力: %s", provider.Name(), externalID))
					continue
				}
				detail, detailErr := detailer.FetchDetail(ctx, externalID)
				if detailErr != nil {
					result.Failed++
					result.addError(fmt.Sprintf("%s: %v", externalID, detailErr))
					continue
				}
				draft = detail
			}

			item, created, upsertErr := s.announcements.UpsertCollected(ctx, owner, toCollectedInput(provider.Name(), draft))
			if upsertErr != nil {
				result.Failed++
				result.addError(fmt.Sprintf("%s: %v", externalID, upsertErr))
				continue
			}
			if created {
				result.Created++
			} else if req.RefreshExisting {
				result.Updated++
			} else {
				result.Skipped++
			}
			if created || req.RefreshExisting {
				if imageErr := s.announcements.ReplaceCollectedImages(ctx, owner, item.ID, draft.ImageURLs); imageErr != nil {
					result.addError(fmt.Sprintf("%s images: %v", externalID, imageErr))
				}
			}
		}

		if !pageData.HasMore || strings.TrimSpace(pageData.NextCursor) == "" {
			break
		}
		cursor = pageData.NextCursor
	}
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
		PublishedAt:   draft.PublishedAt,
	}
}
