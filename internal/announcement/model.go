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

	SourceText = "text"
	SourceLink = "link"
	SourceCrab = "crab"
)

var (
	ErrContentRequired    = errors.New("announcement content is required")
	ErrContentTooLong     = errors.New("announcement content is too long")
	ErrLinkTooLong        = errors.New("announcement link is too long")
	ErrExternalIDRequired = errors.New("announcement external id is required")
	ErrNotFound           = errors.New("announcement not found")
	ErrScheduleRequired   = errors.New("registration schedule is required")
	ErrAddressRequired    = errors.New("registration address is required")
	ErrAddressTooLong     = errors.New("registration address is too long")
	ErrCannotRemove       = errors.New("only unregistered announcements can be removed")
	ErrCannotComplete     = errors.New("only registered announcements can be completed")
)

type AnnouncementRegistration struct {
	AccountID    bson.ObjectID `bson:"account_id" json:"account_id"`
	ScheduledAt  time.Time     `bson:"scheduled_at" json:"scheduled_at"`
	Address      string        `bson:"address" json:"address"`
	RegisteredAt time.Time     `bson:"registered_at" json:"registered_at"`
}

// normalizeStatus 兼容早期导入的 active，并保证未知状态按未报名展示。
func normalizeStatus(status string) string {
	switch status {
	case StatusRegistered, StatusCompleted, StatusRemoved:
		return status
	default:
		return StatusUnregistered
	}
}

type Announcement struct {
	ID               bson.ObjectID              `bson:"_id,omitempty" json:"id"`
	OwnerOpenID      string                     `bson:"owner_openid,omitempty" json:"-"`
	ExternalID       string                     `bson:"external_id,omitempty" json:"-"`
	Title            string                     `bson:"title" json:"title"`
	Content          string                     `bson:"content" json:"content"`
	Brand            string                     `bson:"brand,omitempty" json:"brand,omitempty"`
	Product          string                     `bson:"product,omitempty" json:"product,omitempty"`
	Category         string                     `bson:"category,omitempty" json:"category,omitempty"`
	Audience         string                     `bson:"audience,omitempty" json:"audience,omitempty"`
	City             string                     `bson:"city,omitempty" json:"city,omitempty"`
	CityTier         string                     `bson:"city_tier,omitempty" json:"city_tier,omitempty"`
	FansMin          int                        `bson:"fans_min,omitempty" json:"fans_min"`
	FansMax          int                        `bson:"fans_max,omitempty" json:"fans_max"`
	ContentFormat    string                     `bson:"content_format,omitempty" json:"content_format,omitempty"`
	Budget           string                     `bson:"budget,omitempty" json:"budget,omitempty"`
	Deadline         string                     `bson:"deadline,omitempty" json:"deadline,omitempty"`
	Contact          string                     `bson:"contact,omitempty" json:"contact,omitempty"`
	Summary          string                     `bson:"summary,omitempty" json:"summary,omitempty"`
	Tags             []string                   `bson:"tags,omitempty" json:"tags,omitempty"`
	Link             string                     `bson:"link,omitempty" json:"link,omitempty"`
	Images           []string                   `bson:"images,omitempty" json:"images,omitempty"`
	ImageIDs         []bson.ObjectID            `bson:"image_ids,omitempty" json:"-"`
	Source           string                     `bson:"source" json:"source"`
	Status           string                     `bson:"status" json:"status"`
	Registrations    []AnnouncementRegistration `bson:"registrations,omitempty" json:"-"`
	ExtractionStatus string                     `bson:"extraction_status" json:"extraction_status"`
	LLMModel         string                     `bson:"llm_model,omitempty" json:"llm_model,omitempty"`
	ExtractedAt      *time.Time                 `bson:"extracted_at,omitempty" json:"extracted_at,omitempty"`
	CreatedAt        time.Time                  `bson:"created_at" json:"created_at"`
	UpdatedAt        time.Time                  `bson:"updated_at" json:"updated_at"`
}

type PublicAnnouncement struct {
	ID               string                     `json:"id"`
	Title            string                     `json:"title"`
	Content          string                     `json:"content"`
	Brand            string                     `json:"brand,omitempty"`
	Product          string                     `json:"product,omitempty"`
	Category         string                     `json:"category,omitempty"`
	Audience         string                     `json:"audience,omitempty"`
	City             string                     `json:"city,omitempty"`
	CityTier         string                     `json:"city_tier,omitempty"`
	FansMin          int                        `json:"fans_min"`
	FansMax          int                        `json:"fans_max"`
	ContentFormat    string                     `json:"content_format,omitempty"`
	Budget           string                     `json:"budget,omitempty"`
	Deadline         string                     `json:"deadline,omitempty"`
	Contact          string                     `json:"contact,omitempty"`
	Summary          string                     `json:"summary,omitempty"`
	Tags             []string                   `json:"tags,omitempty"`
	Link             string                     `json:"link,omitempty"`
	Images           []string                   `json:"images,omitempty"`
	Source           string                     `json:"source"`
	Status           string                     `json:"status"`
	Registrations    []AnnouncementRegistration `json:"-"`
	ExtractionStatus string                     `json:"extraction_status"`
	ExtractedAt      *time.Time                 `json:"extracted_at,omitempty"`
	CreatedAt        time.Time                  `json:"created_at"`
	UpdatedAt        time.Time                  `json:"updated_at"`
}

func (a *Announcement) Public() PublicAnnouncement {
	return PublicAnnouncement{
		ID:               a.ID.Hex(),
		Title:            a.Title,
		Content:          a.Content,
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
		Status:           normalizeStatus(a.Status),
		Registrations:    a.Registrations,
		ExtractionStatus: a.ExtractionStatus,
		ExtractedAt:      a.ExtractedAt,
		CreatedAt:        a.CreatedAt,
		UpdatedAt:        a.UpdatedAt,
	}
}

type ImportInput struct {
	Title   string `json:"title"`
	Content string `json:"content"`
	Brand   string `json:"brand"`
	Link    string `json:"link"`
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
	PublishedAt   *time.Time
}

type ListQuery struct {
	Keyword  string
	Status   string
	Page     int
	PageSize int
}

// AdminListQuery 是后台全量列表查询，不按 owner 强制隔离。
type AdminListQuery struct {
	Source   string
	Keyword  string
	City     string
	Category string
	Status   string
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
	Registered     bool      `json:"registered"`
}

type RegistrationSchedule struct {
	AnnouncementID    string
	AnnouncementTitle string
	Brand             string
	AccountID         string
	ScheduledAt       time.Time
	Address           string
}
