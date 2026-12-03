package collector

import (
	"context"
	"errors"
	"time"
)

var (
	ErrProviderNotFound = errors.New("collector provider not found")
	ErrProviderDisabled = errors.New("collector provider is disabled")
	ErrTokenInvalid     = errors.New("collector token is invalid")
)

// Draft 是各个供应商采集器归一化后的通告草稿。
// 具体供应商只需要关心如何把原始响应映射成 Draft，不需要了解 Mongo 模型。
type Draft struct {
	ExternalID    string
	Title         string
	Content       string
	Brand         string
	Product       string
	Category      string
	Audience      string
	City          string
	CityTier      string
	FansMin       int
	FansMax       int
	ContentFormat string
	Budget        string
	Deadline      string
	Contact       string
	Summary       string
	Tags          []string
	Link          string
	ImageURLs     []string
	RawPayload    map[string]any
	PublishedAt   *time.Time

	// NeedsDetail 表示列表接口只返回摘要，服务层在首次入库前应调用 DetailProvider 补详情。
	NeedsDetail bool

	// SkipImageSync 表示本次不下载/替换图片（供应商图片量太大或未开启图片采集）。
	// 为 true 时服务层跳过 ReplaceCollectedImages，避免把已有图片清空。
	SkipImageSync bool
}

type PageRequest struct {
	Cursor  string
	Limit   int
	Filters map[string][]string
}

type Page struct {
	Items      []Draft
	NextCursor string
	HasMore    bool
	Total      int
}

// Provider 是一个通告来源。新增供应商只需要实现 Name + FetchPage。
type Provider interface {
	Name() string
	FetchPage(ctx context.Context, req PageRequest) (Page, error)
}

// DetailProvider 是可选能力：列表只返回摘要、需要额外请求详情时实现。
type DetailProvider interface {
	FetchDetail(ctx context.Context, externalID string) (Draft, error)
}
