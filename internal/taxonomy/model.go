package taxonomy

import (
	"errors"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	KindRegion        = "region"
	KindCategory      = "category"
	KindAudience      = "audience"
	KindContentFormat = "content_format"
	KindCityTier      = "city_tier"
	KindBrand         = "brand"

	SourceSeed   = "seed"
	SourceAdmin  = "admin"
	SourceSystem = "system"

	TierFirst     = "一线城市"
	TierNewFirst  = "新一线城市"
	TierSecond    = "二线城市"
	TierThird     = "三线及以下"
	TierUnlimited = "不限"
)

var (
	ErrNotFound     = errors.New("taxonomy entry not found")
	ErrKindInvalid  = errors.New("taxonomy kind is invalid")
	ErrNameRequired = errors.New("taxonomy name is required")
	ErrCodeRequired = errors.New("taxonomy code is required")
)

// Entry 是一条归一化字典项。
// region 用 city_tier 关联城市等级；category/audience/content_format 直接是有限枚举。
type Entry struct {
	ID         bson.ObjectID `bson:"_id,omitempty" json:"id"`
	Kind       string        `bson:"kind" json:"kind"`
	Code       string        `bson:"code" json:"code"`
	Name       string        `bson:"name" json:"name"`
	Aliases    []string      `bson:"aliases,omitempty" json:"aliases,omitempty"`
	ParentCode string        `bson:"parent_code,omitempty" json:"parent_code,omitempty"`
	CityTier   string        `bson:"city_tier,omitempty" json:"city_tier,omitempty"`
	Sort       int           `bson:"sort,omitempty" json:"sort"`
	Enabled    bool          `bson:"enabled" json:"enabled"`
	Source     string        `bson:"source,omitempty" json:"source,omitempty"`
	CreatedAt  time.Time     `bson:"created_at" json:"created_at"`
	UpdatedAt  time.Time     `bson:"updated_at" json:"updated_at"`
}

type KindOption struct {
	Value string
	Label string
}

func Kinds() []KindOption {
	return []KindOption{
		{Value: KindRegion, Label: "地区"},
		{Value: KindCityTier, Label: "城市等级"},
		{Value: KindCategory, Label: "赛道/类型"},
		{Value: KindAudience, Label: "受众"},
		{Value: KindContentFormat, Label: "内容形式"},
		{Value: KindBrand, Label: "品牌"},
	}
}

func ValidKind(kind string) bool {
	switch kind {
	case KindRegion, KindCityTier, KindCategory, KindAudience, KindContentFormat, KindBrand:
		return true
	default:
		return false
	}
}

func KindLabel(kind string) string {
	for _, option := range Kinds() {
		if option.Value == kind {
			return option.Label
		}
	}
	return kind
}

func CleanInput(entry *Entry) error {
	entry.Kind = strings.TrimSpace(entry.Kind)
	if !ValidKind(entry.Kind) {
		return ErrKindInvalid
	}
	entry.Name = strings.TrimSpace(entry.Name)
	if entry.Name == "" {
		return ErrNameRequired
	}
	entry.Code = strings.TrimSpace(entry.Code)
	if entry.Code == "" {
		entry.Code = DefaultCode(entry.Name)
	}
	if entry.Code == "" {
		return ErrCodeRequired
	}
	entry.CityTier = strings.TrimSpace(entry.CityTier)
	entry.ParentCode = strings.TrimSpace(entry.ParentCode)
	entry.Aliases = cleanAliases(entry.Aliases, entry.Name)
	return nil
}

func cleanAliases(values []string, name string) []string {
	seen := make(map[string]bool, len(values)+1)
	seen[name] = true
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}
