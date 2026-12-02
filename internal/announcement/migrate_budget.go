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

const budgetValueMigration = "announcement_budget_value_v1"

// MigrateAnnouncementBudgetValue 为历史通告补齐预算排序值。
func MigrateAnnouncementBudgetValue(ctx context.Context, database *mongo.Database) error {
	migrations := database.Collection("migrations")
	var marker bson.M
	err := migrations.FindOne(ctx, bson.M{"_id": budgetValueMigration}).Decode(&marker)
	if err == nil {
		return nil
	}
	if !errors.Is(err, mongo.ErrNoDocuments) {
		return fmt.Errorf("check budget migration: %w", err)
	}

	announcements := database.Collection("announcements")
	cursor, err := announcements.Find(ctx, bson.M{"budget_value": bson.M{"$exists": false}},
		options.Find().SetProjection(bson.M{"budget": 1}))
	if err != nil {
		return fmt.Errorf("find announcements for budget migration: %w", err)
	}
	var docs []struct {
		ID     bson.ObjectID `bson:"_id"`
		Budget string        `bson:"budget"`
	}
	if err := cursor.All(ctx, &docs); err != nil {
		_ = cursor.Close(ctx)
		return fmt.Errorf("decode announcements for budget migration: %w", err)
	}
	_ = cursor.Close(ctx)

	for _, doc := range docs {
		if _, err := announcements.UpdateOne(ctx, bson.M{"_id": doc.ID}, bson.M{
			"$set": bson.M{"budget_value": budgetSortValue(doc.Budget)},
		}); err != nil {
			return fmt.Errorf("set budget value %s: %w", doc.ID.Hex(), err)
		}
	}

	if _, err := migrations.InsertOne(ctx, bson.M{
		"_id":        budgetValueMigration,
		"applied_at": time.Now().UTC(),
	}); err != nil && !mongo.IsDuplicateKeyError(err) {
		return fmt.Errorf("mark budget migration: %w", err)
	}
	return nil
}
