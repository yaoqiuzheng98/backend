package announcement

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var ErrRawNotFound = errors.New("announcement raw data not found")

// RawFields 是归一化前的结构化字段，重新归一化时优先使用它。
type RawFields struct {
	Title         string   `bson:"title,omitempty" json:"title,omitempty"`
	Brand         string   `bson:"brand,omitempty" json:"brand,omitempty"`
	Product       string   `bson:"product,omitempty" json:"product,omitempty"`
	Category      string   `bson:"category,omitempty" json:"category,omitempty"`
	Audience      string   `bson:"audience,omitempty" json:"audience,omitempty"`
	City          string   `bson:"city,omitempty" json:"city,omitempty"`
	CityTier      string   `bson:"city_tier,omitempty" json:"city_tier,omitempty"`
	ContentFormat string   `bson:"content_format,omitempty" json:"content_format,omitempty"`
	Tags          []string `bson:"tags,omitempty" json:"tags,omitempty"`
	FansMin       int      `bson:"fans_min,omitempty" json:"fans_min,omitempty"`
	FansMax       int      `bson:"fans_max,omitempty" json:"fans_max,omitempty"`
	Budget        string   `bson:"budget,omitempty" json:"budget,omitempty"`
	Deadline      string   `bson:"deadline,omitempty" json:"deadline,omitempty"`
	Contact       string   `bson:"contact,omitempty" json:"contact,omitempty"`
	Summary       string   `bson:"summary,omitempty" json:"summary,omitempty"`
	Link          string   `bson:"link,omitempty" json:"link,omitempty"`
}

func (f RawFields) IsZero() bool {
	return f.Title == "" && f.Brand == "" && f.Product == "" && f.Category == "" &&
		f.Audience == "" && f.City == "" && f.CityTier == "" && f.ContentFormat == "" &&
		len(f.Tags) == 0 && f.FansMin == 0 && f.FansMax == 0 && f.Budget == "" &&
		f.Deadline == "" && f.Contact == "" && f.Summary == "" && f.Link == ""
}

// AnnouncementRaw 是通告的原始数据快照。每个通告只保留最新一份，写入时直接覆盖。
type AnnouncementRaw struct {
	ID             bson.ObjectID  `bson:"_id,omitempty" json:"id"`
	AnnouncementID bson.ObjectID  `bson:"announcement_id" json:"announcement_id"`
	Source         string         `bson:"source" json:"source"`
	ExternalID     string         `bson:"external_id,omitempty" json:"external_id,omitempty"`
	RawContent     string         `bson:"raw_content" json:"raw_content"`
	RawFields      RawFields      `bson:"raw_fields,omitempty" json:"raw_fields"`
	Payload        map[string]any `bson:"payload,omitempty" json:"payload,omitempty"`
	FetchedAt      time.Time      `bson:"fetched_at" json:"fetched_at"`
	CreatedAt      time.Time      `bson:"created_at" json:"created_at"`
	UpdatedAt      time.Time      `bson:"updated_at" json:"updated_at"`
}

type RawStore interface {
	EnsureIndexes(ctx context.Context) error
	Upsert(ctx context.Context, item *AnnouncementRaw) error
	Get(ctx context.Context, announcementID bson.ObjectID) (*AnnouncementRaw, error)
}

type MongoRawStore struct {
	collection *mongo.Collection
}

func NewMongoRawStore(db *mongo.Database) *MongoRawStore {
	return &MongoRawStore{collection: db.Collection("announcement_raw")}
}

func (s *MongoRawStore) EnsureIndexes(ctx context.Context) error {
	specs := []mongo.IndexModel{
		{
			Keys:    bson.D{{Key: "announcement_id", Value: 1}},
			Options: options.Index().SetName("uniq_announcement_raw").SetUnique(true),
		},
		{
			Keys: bson.D{
				{Key: "source", Value: 1},
				{Key: "external_id", Value: 1},
			},
		},
	}
	if _, err := s.collection.Indexes().CreateMany(ctx, specs); err != nil {
		return fmt.Errorf("create announcement raw indexes: %w", err)
	}
	return nil
}

// Upsert 按 announcement_id 覆盖最新原始数据。
func (s *MongoRawStore) Upsert(ctx context.Context, item *AnnouncementRaw) error {
	if item.AnnouncementID.IsZero() {
		return fmt.Errorf("upsert announcement raw: empty announcement id")
	}
	now := time.Now().UTC()
	if item.FetchedAt.IsZero() {
		item.FetchedAt = now
	}
	item.UpdatedAt = now
	if item.CreatedAt.IsZero() {
		item.CreatedAt = now
	}
	if item.ID.IsZero() {
		item.ID = bson.NewObjectID()
	}

	fields := bson.M{
		"announcement_id": item.AnnouncementID,
		"source":          item.Source,
		"external_id":     item.ExternalID,
		"raw_content":     item.RawContent,
		"raw_fields":      item.RawFields,
		"payload":         item.Payload,
		"fetched_at":      item.FetchedAt,
		"updated_at":      item.UpdatedAt,
	}
	if _, err := s.collection.UpdateOne(ctx,
		bson.M{"announcement_id": item.AnnouncementID},
		bson.M{
			"$set":         fields,
			"$setOnInsert": bson.M{"_id": item.ID, "created_at": item.CreatedAt},
		},
		options.UpdateOne().SetUpsert(true),
	); err != nil {
		return fmt.Errorf("upsert announcement raw: %w", err)
	}
	return nil
}

func (s *MongoRawStore) Get(ctx context.Context, announcementID bson.ObjectID) (*AnnouncementRaw, error) {
	var item AnnouncementRaw
	err := s.collection.FindOne(ctx, bson.M{"announcement_id": announcementID}).Decode(&item)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrRawNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get announcement raw: %w", err)
	}
	return &item, nil
}
