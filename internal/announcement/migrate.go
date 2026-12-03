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

const legacyRegistrationMigration = "announcement_registrations_v1"

// MigrateLegacyRegistrations 把升级前的 announcements.status / registrations[]
// 迁移到独立的 registrations 集合，并补齐 visibility。
// 迁移通过 migrations 集合标记，只执行一次；重复执行也只会补写缺失数据。
func MigrateLegacyRegistrations(ctx context.Context, database *mongo.Database) error {
	migrations := database.Collection("migrations")
	var marker bson.M
	err := migrations.FindOne(ctx, bson.M{"_id": legacyRegistrationMigration}).Decode(&marker)
	if err == nil {
		return nil
	}
	if !errors.Is(err, mongo.ErrNoDocuments) {
		return fmt.Errorf("check announcement migration: %w", err)
	}

	announcements := database.Collection("announcements")
	registrations := database.Collection("registrations")

	cursor, err := announcements.Find(ctx, bson.M{"$or": []bson.M{
		{"visibility": bson.M{"$exists": false}},
		{"status": bson.M{"$exists": true}},
		{"registrations": bson.M{"$exists": true}},
	}})
	if err != nil {
		return fmt.Errorf("find legacy announcements: %w", err)
	}
	var docs []legacyAnnouncement
	if err := cursor.All(ctx, &docs); err != nil {
		_ = cursor.Close(ctx)
		return fmt.Errorf("decode legacy announcements: %w", err)
	}
	_ = cursor.Close(ctx)

	now := time.Now().UTC()
	for _, doc := range docs {
		visibility := doc.Visibility
		if visibility != VisibilityPublic && visibility != VisibilityPrivate {
			if IsSharedSource(doc.Source) {
				visibility = VisibilityPublic
			} else {
				visibility = VisibilityPrivate
			}
		}

		set := bson.M{"visibility": visibility}
		if doc.Status == StatusRemoved && visibility == VisibilityPrivate && len(doc.Registrations) == 0 {
			removedAt := doc.UpdatedAt
			if removedAt.IsZero() {
				removedAt = doc.CreatedAt
			}
			if removedAt.IsZero() {
				removedAt = now
			}
			set["removed_at"] = removedAt
		}
		if _, err := announcements.UpdateOne(ctx, bson.M{"_id": doc.ID}, bson.M{
			"$set":   set,
			"$unset": bson.M{"status": "", "registrations": ""},
		}); err != nil {
			return fmt.Errorf("migrate announcement %s: %w", doc.ID.Hex(), err)
		}

		owner := doc.OwnerOpenID
		if owner == "" {
			owner = "legacy"
		}
		seen := make(map[bson.ObjectID]bool, len(doc.Registrations))
		for _, legacy := range doc.Registrations {
			if legacy.AccountID.IsZero() || seen[legacy.AccountID] {
				continue
			}
			seen[legacy.AccountID] = true

			registeredAt := legacy.RegisteredAt
			if registeredAt.IsZero() {
				registeredAt = doc.UpdatedAt
			}
			if registeredAt.IsZero() {
				registeredAt = doc.CreatedAt
			}
			if registeredAt.IsZero() {
				registeredAt = now
			}
			scheduledAt := legacy.ScheduledAt
			if scheduledAt.IsZero() {
				scheduledAt = registeredAt
			}

			status := StatusRegistered
			var completedAt any
			if doc.Status == StatusCompleted {
				status = StatusCompleted
				completed := doc.UpdatedAt
				if completed.IsZero() {
					completed = registeredAt
				}
				completedAt = completed
			}

			fields := bson.M{
				"announcement_id": doc.ID,
				"owner_openid":    owner,
				"account_id":      legacy.AccountID,
				"status":          status,
				"scheduled_at":    scheduledAt.UTC(),
				"address":         legacy.Address,
				"registered_at":   registeredAt,
				"created_at":      registeredAt,
				"updated_at":      now,
			}
			if completedAt != nil {
				fields["completed_at"] = completedAt
			}
			if _, err := registrations.UpdateOne(ctx,
				bson.M{"announcement_id": doc.ID, "account_id": legacy.AccountID},
				bson.M{"$setOnInsert": fields},
				options.UpdateOne().SetUpsert(true),
			); err != nil {
				return fmt.Errorf("migrate registration %s/%s: %w", doc.ID.Hex(), legacy.AccountID.Hex(), err)
			}
		}
	}

	if err := dedupePublicAnnouncements(ctx, database); err != nil {
		return err
	}
	if err := dedupeRegistrations(ctx, registrations); err != nil {
		return err
	}

	if _, err := migrations.InsertOne(ctx, bson.M{
		"_id":        legacyRegistrationMigration,
		"applied_at": now,
	}); err != nil && !mongo.IsDuplicateKeyError(err) {
		return fmt.Errorf("mark announcement migration: %w", err)
	}
	return nil
}

type legacyAnnouncement struct {
	ID            bson.ObjectID `bson:"_id"`
	OwnerOpenID   string        `bson:"owner_openid"`
	Source        string        `bson:"source"`
	Visibility    string        `bson:"visibility"`
	Status        string        `bson:"status"`
	CreatedAt     time.Time     `bson:"created_at"`
	UpdatedAt     time.Time     `bson:"updated_at"`
	Registrations []struct {
		AccountID    bson.ObjectID `bson:"account_id"`
		ScheduledAt  time.Time     `bson:"scheduled_at"`
		Address      string        `bson:"address"`
		RegisteredAt time.Time     `bson:"registered_at"`
	} `bson:"registrations"`
}

// dedupePublicAnnouncements 合并历史上按 owner 隔离时重复采集的同一条共享通告。
func dedupePublicAnnouncements(ctx context.Context, database *mongo.Database) error {
	announcements := database.Collection("announcements")
	registrations := database.Collection("registrations")
	images := database.Collection("announcement_images")

	cursor, err := announcements.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.M{
			"external_id": bson.M{"$exists": true, "$ne": ""},
			"visibility":  VisibilityPublic,
		}}},
		{{Key: "$sort", Value: bson.M{"created_at": 1, "_id": 1}}},
		{{Key: "$group", Value: bson.M{
			"_id":   bson.M{"source": "$source", "external_id": "$external_id"},
			"ids":   bson.M{"$push": "$_id"},
			"count": bson.M{"$sum": 1},
		}}},
		{{Key: "$match", Value: bson.M{"count": bson.M{"$gt": 1}}}},
	})
	if err != nil {
		return fmt.Errorf("find duplicate public announcements: %w", err)
	}
	defer cursor.Close(ctx)

	for cursor.Next(ctx) {
		var group struct {
			IDs []bson.ObjectID `bson:"ids"`
		}
		if err := cursor.Decode(&group); err != nil {
			return fmt.Errorf("decode duplicate public announcement: %w", err)
		}
		if len(group.IDs) < 2 {
			continue
		}
		canonical := group.IDs[0]
		for _, duplicate := range group.IDs[1:] {
			regCursor, err := registrations.Find(ctx, bson.M{"announcement_id": duplicate})
			if err != nil {
				return fmt.Errorf("find duplicate registrations: %w", err)
			}
			var rows []Registration
			if err := regCursor.All(ctx, &rows); err != nil {
				_ = regCursor.Close(ctx)
				return fmt.Errorf("decode duplicate registrations: %w", err)
			}
			_ = regCursor.Close(ctx)
			for _, row := range rows {
				_, err := registrations.UpdateOne(ctx,
					bson.M{"_id": row.ID},
					bson.M{"$set": bson.M{"announcement_id": canonical}},
				)
				if err != nil {
					if mongo.IsDuplicateKeyError(err) {
						_, _ = registrations.DeleteOne(ctx, bson.M{"_id": row.ID})
						continue
					}
					return fmt.Errorf("move registration %s: %w", row.ID.Hex(), err)
				}
			}
			if _, err := images.DeleteMany(ctx, bson.M{"announcement_id": duplicate}); err != nil {
				return fmt.Errorf("delete duplicate images: %w", err)
			}
			if _, err := announcements.DeleteOne(ctx, bson.M{"_id": duplicate}); err != nil {
				return fmt.Errorf("delete duplicate announcement %s: %w", duplicate.Hex(), err)
			}
		}
	}
	if err := cursor.Err(); err != nil {
		return fmt.Errorf("iterate duplicate public announcements: %w", err)
	}
	return nil
}

func dedupeRegistrations(ctx context.Context, collection *mongo.Collection) error {
	cursor, err := collection.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$group", Value: bson.D{
			{Key: "_id", Value: bson.D{
				{Key: "announcement_id", Value: "$announcement_id"},
				{Key: "account_id", Value: "$account_id"},
			}},
			{Key: "ids", Value: bson.D{{Key: "$push", Value: "$_id"}}},
			{Key: "count", Value: bson.D{{Key: "$sum", Value: 1}}},
		}}},
		{{Key: "$match", Value: bson.D{{Key: "count", Value: bson.D{{Key: "$gt", Value: 1}}}}}},
	})
	if err != nil {
		return fmt.Errorf("find duplicate registrations: %w", err)
	}
	defer cursor.Close(ctx)

	for cursor.Next(ctx) {
		var row struct {
			IDs []bson.ObjectID `bson:"ids"`
		}
		if err := cursor.Decode(&row); err != nil {
			return fmt.Errorf("decode duplicate registration: %w", err)
		}
		if len(row.IDs) <= 1 {
			continue
		}
		if _, err := collection.DeleteMany(ctx, bson.M{"_id": bson.M{"$in": row.IDs[1:]}}); err != nil {
			return fmt.Errorf("delete duplicate registrations: %w", err)
		}
	}
	if err := cursor.Err(); err != nil {
		return fmt.Errorf("iterate duplicate registrations: %w", err)
	}
	return nil
}
