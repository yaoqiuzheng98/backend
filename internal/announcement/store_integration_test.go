package announcement

import (
	"context"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// TestMongoUpsertCollectedShared 需要本地 Mongo；连不上自动 Skip。
func TestMongoUpsertCollectedShared(t *testing.T) {
	uri := os.Getenv("MONGO_TEST_URL")
	if uri == "" {
		uri = "mongodb://127.0.0.1:27018"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	client, err := mongo.Connect(options.Client().ApplyURI(uri).SetConnectTimeout(2 * time.Second))
	if err != nil {
		t.Skipf("mongo connect: %v", err)
	}
	defer client.Disconnect(context.Background())
	if err := client.Ping(ctx, nil); err != nil {
		t.Skipf("mongo ping: %v", err)
	}

	db := client.Database("assistant_announcement_store_test")
	defer db.Drop(context.Background())
	store := NewMongoStore(db)

	now := time.Now().UTC()
	item := &Announcement{
		Source:           SourceCrab,
		ExternalID:       "shared-1",
		Visibility:       VisibilityPublic,
		Title:            "初始标题",
		Content:          "正文",
		ExtractionStatus: "ok",
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	id, created, err := store.UpsertCollected(ctx, "owner-a", item)
	if err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	if !created {
		t.Fatal("first upsert should create")
	}

	item.Title = "更新标题"
	item.UpdatedAt = now.Add(time.Minute)
	id2, created, err := store.UpsertCollected(ctx, "owner-b", item)
	if err != nil {
		t.Fatalf("second upsert: %v", err)
	}
	if created {
		t.Fatal("second upsert should update")
	}
	if id2 != id {
		t.Fatalf("id = %s, want %s", id2.Hex(), id.Hex())
	}

	got, err := store.Get(ctx, "owner-b", id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Title != "更新标题" || got.VisibilityOrDefault() != VisibilityPublic {
		t.Fatalf("item = %+v", got)
	}
	var count int64
	count, err = db.Collection("announcements").CountDocuments(ctx, bson.M{"source": SourceCrab, "external_id": "shared-1"})
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 1 {
		t.Fatalf("count = %d, want 1", count)
	}
}
