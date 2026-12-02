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

const rawContentMigration = "announcement_raw_v1"

// MigrateAnnouncementRaw 把旧 announcements.content 迁移到 announcement_raw，
// 主表只保留 content_preview 用于搜索和后台列表。
func MigrateAnnouncementRaw(ctx context.Context, database *mongo.Database) error {
	migrations := database.Collection("migrations")
	var marker bson.M
	err := migrations.FindOne(ctx, bson.M{"_id": rawContentMigration}).Decode(&marker)
	if err == nil {
		return nil
	}
	if !errors.Is(err, mongo.ErrNoDocuments) {
		return fmt.Errorf("check raw content migration: %w", err)
	}

	announcements := database.Collection("announcements")
	raws := database.Collection("announcement_raw")

	cursor, err := announcements.Find(ctx, bson.M{"$or": []bson.M{
		{"content": bson.M{"$exists": true}},
		{"content_preview": bson.M{"$exists": false}},
	}})
	if err != nil {
		return fmt.Errorf("find announcements for raw migration: %w", err)
	}
	var docs []legacyContentAnnouncement
	if err := cursor.All(ctx, &docs); err != nil {
		_ = cursor.Close(ctx)
		return fmt.Errorf("decode announcements for raw migration: %w", err)
	}
	_ = cursor.Close(ctx)

	now := time.Now().UTC()
	for _, doc := range docs {
		preview := truncateRunes(doc.Content, 200)
		if preview == "" {
			preview = truncateRunes(doc.Summary, 200)
		}

		fetchedAt := doc.UpdatedAt
		if fetchedAt.IsZero() {
			fetchedAt = doc.CreatedAt
		}
		if fetchedAt.IsZero() {
			fetchedAt = now
		}
		rawFields := RawFields{
			Title:         doc.Title,
			Brand:         doc.Brand,
			Product:       doc.Product,
			Category:      doc.Category,
			Audience:      doc.Audience,
			City:          doc.City,
			CityTier:      doc.CityTier,
			ContentFormat: doc.ContentFormat,
			Tags:          doc.Tags,
			FansMin:       doc.FansMin,
			FansMax:       doc.FansMax,
			Budget:        doc.Budget,
			Deadline:      doc.Deadline,
			Contact:       doc.Contact,
			Summary:       doc.Summary,
			Link:          doc.Link,
		}
		// 先写原始数据，再清理主表 content，避免中途失败丢原文。
		if _, err := raws.UpdateOne(ctx,
			bson.M{"announcement_id": doc.ID},
			bson.M{"$setOnInsert": bson.M{
				"_id":             bson.NewObjectID(),
				"announcement_id": doc.ID,
				"source":          doc.Source,
				"external_id":     doc.ExternalID,
				"raw_content":     doc.Content,
				"raw_fields":      rawFields,
				"payload": bson.M{
					"content": doc.Content,
					"title":   doc.Title,
					"brand":   doc.Brand,
					"link":    doc.Link,
				},
				"fetched_at": fetchedAt,
				"created_at": now,
				"updated_at": now,
			}},
			options.UpdateOne().SetUpsert(true),
		); err != nil {
			return fmt.Errorf("create raw data %s: %w", doc.ID.Hex(), err)
		}
		if _, err := announcements.UpdateOne(ctx, bson.M{"_id": doc.ID}, bson.M{
			"$set":   bson.M{"content_preview": preview},
			"$unset": bson.M{"content": ""},
		}); err != nil {
			return fmt.Errorf("move announcement content %s: %w", doc.ID.Hex(), err)
		}
	}

	if _, err := migrations.InsertOne(ctx, bson.M{
		"_id":        rawContentMigration,
		"applied_at": now,
	}); err != nil && !mongo.IsDuplicateKeyError(err) {
		return fmt.Errorf("mark raw content migration: %w", err)
	}
	return nil
}

type legacyContentAnnouncement struct {
	ID            bson.ObjectID `bson:"_id"`
	Source        string        `bson:"source"`
	ExternalID    string        `bson:"external_id"`
	Content       string        `bson:"content"`
	Title         string        `bson:"title"`
	Brand         string        `bson:"brand"`
	Product       string        `bson:"product"`
	Category      string        `bson:"category"`
	Audience      string        `bson:"audience"`
	City          string        `bson:"city"`
	CityTier      string        `bson:"city_tier"`
	ContentFormat string        `bson:"content_format"`
	Tags          []string      `bson:"tags"`
	FansMin       int           `bson:"fans_min"`
	FansMax       int           `bson:"fans_max"`
	Budget        string        `bson:"budget"`
	Deadline      string        `bson:"deadline"`
	Contact       string        `bson:"contact"`
	Summary       string        `bson:"summary"`
	Link          string        `bson:"link"`
	CreatedAt     time.Time     `bson:"created_at"`
	UpdatedAt     time.Time     `bson:"updated_at"`
}
