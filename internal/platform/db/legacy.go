package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

const legacyCollectionsMigration = "legacy_collections_v1"

var legacyCollections = []string{"schedules", "sync_logs"}

// DropLegacyCollections 删除已经废弃的 schedules / sync_logs 集合。
// 用 migrations 标记，避免以后重新引入同名集合时被误删。
func DropLegacyCollections(ctx context.Context, database *mongo.Database) error {
	migrations := database.Collection("migrations")
	var marker bson.M
	err := migrations.FindOne(ctx, bson.M{"_id": legacyCollectionsMigration}).Decode(&marker)
	if err == nil {
		return nil
	}
	if !errors.Is(err, mongo.ErrNoDocuments) {
		return fmt.Errorf("check legacy collections migration: %w", err)
	}

	names, err := database.ListCollectionNames(ctx, bson.M{"name": bson.M{"$in": legacyCollections}})
	if err != nil {
		return fmt.Errorf("list legacy collections: %w", err)
	}
	for _, name := range names {
		if err := database.Collection(name).Drop(ctx); err != nil {
			return fmt.Errorf("drop legacy collection %s: %w", name, err)
		}
	}

	if _, err := migrations.InsertOne(ctx, bson.M{
		"_id":        legacyCollectionsMigration,
		"applied_at": time.Now().UTC(),
	}); err != nil && !mongo.IsDuplicateKeyError(err) {
		return fmt.Errorf("mark legacy collections migration: %w", err)
	}
	return nil
}
