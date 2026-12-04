package announcement

import (
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	StatusUnregistered = "unregistered"
	StatusRegistered   = "registered"
	StatusCompleted    = "completed"
	StatusRemoved      = "removed"

	VisibilityPublic  = "public"
	VisibilityPrivate = "private"

	SourceText   = "text"
	SourceLink   = "link"
	SourceCrab   = "crab"
	SourceTungea = "tungea"
	SourceBowl   = "bowl"
)

// IsSharedSource 返回该供应商是否属于全局共享的采集源。
// 新增采集源时在这里登记，旧数据没有 visibility 时才能正确判定可见性。
func IsSharedSource(source string) bool {
	return source == SourceCrab || source == SourceTungea || source == SourceBowl
}

var (
	ErrContentRequired       = errors.New("announcement content is required")
	ErrContentTooLong        = errors.New("announcement content is too long")
	ErrLinkTooLong           = errors.New("announcement link is too long")
	ErrExternalIDRequired    = errors.New("announcement external id is required")
	ErrNotFound              = errors.New("announcement not found")
	ErrScheduleRequired      = errors.New("registration schedule is required")
	ErrAddressRequired       = errors.New("registration address is required")
	ErrAddressTooLong        = errors.New("registration address is too long")
	ErrCannotRemove          = errors.New("announcement has registrations")
	ErrSharedCannotRemove    = errors.New("shared announcement cannot be removed")
	ErrCannotComplete        = errors.New("no registered announcement accounts to complete")
	ErrAnnouncementRemoved   = errors.New("announcement has been removed")
	ErrRegistrationCompleted = errors.New("registration has been completed")
)

// RegistrationCounts 是某个用户在一条通告下的报名汇总。
type RegistrationCounts struct {
	Total      int
	Registered int
	Completed  int
}

// Status 把报名汇总折算成小程序展示用的通告状态。
// 只要还有待完成的报名就显示已报名，全部完成才显示已完成。
func (c RegistrationCounts) Status(removedAt *time.Time) string {
	if removedAt != nil {
		return StatusRemoved
	}
	if c.Registered > 0 {
		return StatusRegistered
	}
	if c.Completed > 0 {
		return StatusCompleted
	}
	return StatusUnregistered
}

type Announcement struct {
	ID               bson.ObjectID   `bson:"_id,omitempty" json:"id"`
	OwnerOpenID      string          `bson:"owner_openid,omitempty" json:"-"`
	ExternalID       string          `bson:"external_id,omitempty" json:"-"`
	Title            string          `bson:"title" json:"title"`
	ContentPreview   string          `bson:"content_preview,omitempty" json:"content_preview,omitempty"`
	Brand            string          `bson:"brand,omitempty" json:"brand,omitempty"`
	Product          string          `bson:"product,omitempty" json:"product,omitempty"`
	Category         string          `bson:"category,omitempty" json:"category,omitempty"`
	Audience         string          `bson:"audience,omitempty" json:"audience,omitempty"`
	City             string          `bson:"city,omitempty" json:"city,omitempty"`
	CityTier         string          `bson:"city_tier,omitempty" json:"city_tier,omitempty"`
	FansMin          int             `bson:"fans_min,omitempty" json:"fans_min"`
	FansMax          int             `bson:"fans_max,omitempty" json:"fans_max"`
	ContentFormat    string          `bson:"content_format,omitempty" json:"content_format,omitempty"`
	Budget           string          `bson:"budget,omitempty" json:"budget,omitempty"`
	BudgetValue      int             `bson:"budget_value,omitempty" json:"-"`
	Deadline         string          `bson:"deadline,omitempty" json:"deadline,omitempty"`
	Contact          string          `bson:"contact,omitempty" json:"contact,omitempty"`
	Summary          string          `bson:"summary,omitempty" json:"summary,omitempty"`
	Tags             []string        `bson:"tags,omitempty" json:"tags,omitempty"`
	Link             string          `bson:"link,omitempty" json:"link,omitempty"`
	Images           []string        `bson:"images,omitempty" json:"images,omitempty"`
	ImageIDs         []bson.ObjectID `bson:"image_ids,omitempty" json:"-"`
	Source           string          `bson:"source" json:"source"`
	Visibility       string          `bson:"visibility,omitempty" json:"visibility,omitempty"`
	RemovedAt        *time.Time      `bson:"removed_at,omitempty" json:"-"`
	ExtractionStatus string          `bson:"extraction_status" json:"extraction_status"`
	LLMModel         string          `bson:"llm_model,omitempty" json:"llm_model,omitempty"`
	ExtractedAt      *time.Time      `bson:"extracted_at,omitempty" json:"extracted_at,omitempty"`
	CreatedAt        time.Time       `bson:"created_at" json:"created_at"`
	UpdatedAt        time.Time       `bson:"updated_at" json:"updated_at"`
}

// VisibilityOrDefault 兼容升级前没有 visibility 的历史数据：
// 采集通告视为全局共享，手动导入视为导入者私有。
func (a *Announcement) VisibilityOrDefault() string {
	if a.Visibility == VisibilityPublic || a.Visibility == VisibilityPrivate {
		return a.Visibility
	}
	if IsSharedSource(a.Source) {
		return VisibilityPublic
	}
	return VisibilityPrivate
}

type PublicAnnouncement struct {
	ID                string     `json:"id"`
	Title             string     `json:"title"`
	ContentPreview    string     `json:"content_preview,omitempty"`
	RawContent        string     `json:"raw_content,omitempty"`
	Content           string     `json:"content,omitempty"` // 兼容旧小程序，详情接口与 raw_content 同值
	Brand             string     `json:"brand,omitempty"`
	Product           string     `json:"product,omitempty"`
	Category          string     `json:"category,omitempty"`
	Audience          string     `json:"audience,omitempty"`
	City              string     `json:"city,omitempty"`
	CityTier          string     `json:"city_tier,omitempty"`
	FansMin           int        `json:"fans_min"`
	FansMax           int        `json:"fans_max"`
	ContentFormat     string     `json:"content_format,omitempty"`
	Budget            string     `json:"budget,omitempty"`
	Deadline          string     `json:"deadline,omitempty"`
	Contact           string     `json:"contact,omitempty"`
	Summary           string     `json:"summary,omitempty"`
	Tags              []string   `json:"tags,omitempty"`
	Link              string     `json:"link,omitempty"`
	Images            []string   `json:"images,omitempty"`
	Source            string     `json:"source"`
	Visibility        string     `json:"visibility"`
	OwnerOpenID       string     `json:"-"`
	Status            string     `json:"status"`
	RegistrationCount int        `json:"registration_count"`
	RegisteredCount   int        `json:"registered_count"`
	CompletedCount    int        `json:"completed_count"`
	ExtractionStatus  string     `json:"extraction_status"`
	ExtractedAt       *time.Time `json:"extracted_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

func (a *Announcement) Public() PublicAnnouncement {
	status := StatusUnregistered
	if a.RemovedAt != nil {
		status = StatusRemoved
	}
	return PublicAnnouncement{
		ID:               a.ID.Hex(),
		Title:            a.Title,
		ContentPreview:   a.ContentPreview,
		Brand:            a.Brand,
		Product:          a.Product,
		Category:         a.Category,
		Audience:         a.Audience,
		City:             a.City,
		CityTier:         a.CityTier,
		FansMin:          a.FansMin,
		FansMax:          a.FansMax,
		ContentFormat:    a.ContentFormat,
		Budget:           a.Budget,
		Deadline:         a.Deadline,
		Contact:          a.Contact,
		Summary:          a.Summary,
		Tags:             a.Tags,
		Link:             a.Link,
		Images:           a.Images,
		Source:           a.Source,
		Visibility:       a.VisibilityOrDefault(),
		OwnerOpenID:      a.OwnerOpenID,
		Status:           status,
		ExtractionStatus: a.ExtractionStatus,
		ExtractedAt:      a.ExtractedAt,
		CreatedAt:        a.CreatedAt,
		UpdatedAt:        a.UpdatedAt,
	}
}

// ListRow 是通告和报名汇总的组合结果，由 Mongo 聚合查询返回。
type ListRow struct {
	Announcement      `bson:",inline"`
	RegistrationCount int `bson:"registration_count"`
	RegisteredCount   int `bson:"registered_count"`
	CompletedCount    int `bson:"completed_count"`
}

func (r *ListRow) Public() PublicAnnouncement {
	item := r.Announcement.Public()
	item.RegistrationCount = r.RegistrationCount
	item.RegisteredCount = r.RegisteredCount
	item.CompletedCount = r.CompletedCount
	item.Status = RegistrationCounts{
		Total:      r.RegistrationCount,
		Registered: r.RegisteredCount,
		Completed:  r.CompletedCount,
	}.Status(r.Announcement.RemovedAt)
	return item
}

type ImportInput struct {
	Title      string `json:"title"`
	RawContent string `json:"raw_content"`
	Content    string `json:"content"` // 兼容旧小程序
	Brand      string `json:"brand"`
	Link       string `json:"link"`
}

// CollectedInput 是外部采集器归一化后的通告数据。
// 采集器只负责把不同供应商的数据转成这个结构，落库规则统一由 announcement service 处理。
type CollectedInput struct {
	Source        string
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
}

type ListQuery struct {
	Keyword        string
	Status         string
	Visibility     string
	ContentFormat  string
	Category       string
	Region         string
	Sort           string
	Matchable      bool
	IncludeExpired bool
	MatchAccounts  []MatchAccount
	Page           int
	PageSize       int
}

// MatchAccount 是「有匹配账号」筛选用到的账号门槛。
type MatchAccount struct {
	Fans     int
	Audience string
	CityTier string
}

// AdminListQuery 是后台全量列表查询，不按 owner 强制隔离。
type AdminListQuery struct {
	Source   string
	Keyword  string
	City     string
	Category string
	Owner    string
	Page     int
	PageSize int
}

type ListResult struct {
	Items    []PublicAnnouncement `json:"items"`
	Total    int64                `json:"total"`
	Page     int                  `json:"page"`
	PageSize int                  `json:"page_size"`
}

type RegistrationResult struct {
	AnnouncementID string    `json:"announcement_id"`
	AccountID      string    `json:"account_id"`
	ScheduledAt    time.Time `json:"scheduled_at"`
	Address        string    `json:"address"`
	Status         string    `json:"status"`
	Registered     bool      `json:"registered"`
}

type RegistrationSchedule struct {
	AnnouncementID    string
	AnnouncementTitle string
	Brand             string
	AccountID         string
	ScheduledAt       time.Time
	Address           string
	Status            string
}
