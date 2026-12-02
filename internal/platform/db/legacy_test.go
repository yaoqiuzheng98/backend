package db

import (
	"context"
	"net"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func TestDropLegacyCollections(t *testing.T) {
	uri := os.Getenv("MONGO_TEST_URL")
	if uri == "" {
		uri = "mongodb://127.0.0.1:27018"
		conn, err := net.DialTimeout("tcp", "127.0.0.1:27018", 200*time.Millisecond)
		if err != nil {
			t.Skipf("mongo not available: %v", err)
		}
		_ = conn.Close()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := mongo.Connect(options.Client().ApplyURI(uri).SetConnectTimeout(2 * time.Second))
	if err != nil {
		t.Skipf("mongo connect: %v", err)
	}
	defer client.Disconnect(context.Background())
	if err := client.Ping(ctx, nil); err != nil {
		t.Skipf("mongo ping: %v", err)
	}

	database := client.Database("assistant_legacy_collections_test")
	defer database.Drop(context.Background())
	if err := database.CreateCollection(ctx, "schedules"); err != nil {
		t.Fatalf("create schedules: %v", err)
	}
	if err := database.CreateCollection(ctx, "sync_logs"); err != nil {
		t.Fatalf("create sync_logs: %v", err)
	}
	if err := DropLegacyCollections(ctx, database); err != nil {
		t.Fatalf("DropLegacyCollections: %v", err)
	}
	if err := DropLegacyCollections(ctx, database); err != nil {
		t.Fatalf("DropLegacyCollections again: %v", err)
	}

	names, err := database.ListCollectionNames(ctx, bson.M{"name": bson.M{"$in": []string{"schedules", "sync_logs"}}})
	if err != nil {
		t.Fatalf("list collections: %v", err)
	}
	if len(names) != 0 {
		t.Fatalf("legacy collections still exist: %v", names)
	}
	var marker bson.M
	if err := database.Collection("migrations").FindOne(ctx, bson.M{"_id": legacyCollectionsMigration}).Decode(&marker); err != nil {
		t.Fatalf("migration marker: %v", err)
	}
}
