package account

import (
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

var (
	ErrNotFound     = errors.New("account not found")
	ErrDuplicate    = errors.New("duplicate account")
	ErrNameRequired = errors.New("account name is required")
	ErrFieldTooLong = errors.New("account field is too long")
	ErrTooManyTags  = errors.New("too many account tags")
)

type UpdateInput struct {
	Name     *string   `json:"name"`
	Category *string   `json:"category"`
	Audience *string   `json:"audience"`
	CityTier *string   `json:"city_tier"`
	Tags     *[]string `json:"tags"`
	Note     *string   `json:"note"`
}

// AlreadyImportedError 带已有账号 ID，方便接口返回 409 + account_id。
type AlreadyImportedError struct {
	AccountID string
}

func (e *AlreadyImportedError) Error() string {
	return "account already imported"
}

// UpstreamError 表示小红书查询失败，与数据库错误区分开。
type UpstreamError struct {
	Err error
}

func (e *UpstreamError) Error() string {
	return "upstream: " + e.Err.Error()
}

func (e *UpstreamError) Unwrap() error {
	return e.Err
}

// Account 是 accounts 集合的存储模型。xsec_token 不对外 JSON 输出。
type Account struct {
	ID                bson.ObjectID `bson:"_id,omitempty" json:"id"`
	OwnerOpenID       string        `bson:"owner_openid,omitempty" json:"-"`
	RedID             string        `bson:"red_id" json:"red_id"`
	UserID            string        `bson:"user_id" json:"user_id"`
	Name              string        `bson:"name" json:"name"`
	Avatar            string        `bson:"avatar,omitempty" json:"avatar,omitempty"`
	AvatarFileID      bson.ObjectID `bson:"avatar_file_id,omitempty" json:"-"`
	AvatarSourceURL   string        `bson:"avatar_source_url,omitempty" json:"-"`
	AvatarContentType string        `bson:"avatar_content_type,omitempty" json:"-"`
	AvatarSize        int           `bson:"avatar_size,omitempty" json:"-"`
	AvatarUpdatedAt   *time.Time    `bson:"avatar_updated_at,omitempty" json:"-"`
	Fans              int           `bson:"fans" json:"fans"`
	NoteCount         int           `bson:"note_count" json:"note_count"`
	Category          string        `bson:"category,omitempty" json:"category,omitempty"`
	Audience          string        `bson:"audience,omitempty" json:"audience,omitempty"`
	CityTier          string        `bson:"city_tier,omitempty" json:"city_tier,omitempty"`
	Tags              []string      `bson:"tags,omitempty" json:"tags,omitempty"`
	Note              string        `bson:"note,omitempty" json:"note,omitempty"`
	XsecToken         string        `bson:"xsec_token,omitempty" json:"-"`
	XsecSource        string        `bson:"xsec_source,omitempty" json:"-"`
	TokenUpdatedAt    time.Time     `bson:"token_updated_at,omitempty" json:"-"`
	Status            string        `bson:"status" json:"status"`
	Source            string        `bson:"source" json:"source"`
	LastSyncedAt      *time.Time    `bson:"last_synced_at,omitempty" json:"last_synced_at,omitempty"`
	CreatedAt         time.Time     `bson:"created_at" json:"created_at"`
	UpdatedAt         time.Time     `bson:"updated_at" json:"updated_at"`
}

type PublicAccount struct {
	ID           string     `json:"id"`
	RedID        string     `json:"red_id"`
	UserID       string     `json:"user_id"`
	Name         string     `json:"name"`
	Avatar       string     `json:"avatar,omitempty"`
	Fans         int        `json:"fans"`
	NoteCount    int        `json:"note_count"`
	Category     string     `json:"category,omitempty"`
	Audience     string     `json:"audience,omitempty"`
	CityTier     string     `json:"city_tier,omitempty"`
	Tags         []string   `json:"tags,omitempty"`
	Note         string     `json:"note,omitempty"`
	Status       string     `json:"status"`
	Source       string     `json:"source"`
	LastSyncedAt *time.Time `json:"last_synced_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

func (a *Account) Public() PublicAccount {
	return PublicAccount{
		ID:           a.ID.Hex(),
		RedID:        a.RedID,
		UserID:       a.UserID,
		Name:         a.Name,
		Avatar:       a.Avatar,
		Fans:         a.Fans,
		NoteCount:    a.NoteCount,
		Category:     a.Category,
		Audience:     a.Audience,
		CityTier:     a.CityTier,
		Tags:         a.Tags,
		Note:         a.Note,
		Status:       a.Status,
		Source:       a.Source,
		LastSyncedAt: a.LastSyncedAt,
		CreatedAt:    a.CreatedAt,
		UpdatedAt:    a.UpdatedAt,
	}
}

// SearchCandidate 是搜索接口返回给调用方的安全字段，不含 xsec_token。
type SearchCandidate struct {
	UserID    string `json:"user_id"`
	RedID     string `json:"red_id"`
	Name      string `json:"name"`
	Avatar    string `json:"avatar,omitempty"`
	Fans      int    `json:"fans"`
	NoteCount int    `json:"note_count"`
	Exact     bool   `json:"exact"`
}

type ListQuery struct {
	Keyword  string
	Status   string
	Page     int
	PageSize int
}

type ListResult struct {
	Items    []PublicAccount `json:"items"`
	Total    int64           `json:"total"`
	Page     int             `json:"page"`
	PageSize int             `json:"page_size"`
}

type MatchQuery struct {
	Audience string
	CityTier string
	FansMin  int
	FansMax  int
	Limit    int
}

type MatchResult struct {
	Items []PublicAccount `json:"items"`
	Total int64           `json:"total"`
}
