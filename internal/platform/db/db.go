package db

import (
	"context"
	"fmt"
	"time"

	"xhs-pool/internal/platform/config"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

type Store struct {
	Client   *mongo.Client
	Database *mongo.Database
}

func Connect(ctx context.Context, cfg config.MongoConfig) (*Store, error) {
	timeout := time.Duration(cfg.ConnectTimeoutSeconds) * time.Second
	client, err := mongo.Connect(options.Client().
		ApplyURI(cfg.URI).
		SetConnectTimeout(timeout))
	if err != nil {
		return nil, fmt.Errorf("mongo connect: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := client.Ping(pingCtx, readpref.Primary()); err != nil {
		_ = client.Disconnect(context.Background())
		return nil, fmt.Errorf("mongo ping: %w", err)
	}

	return &Store{
		Client:   client,
		Database: client.Database(cfg.Database),
	}, nil
}

func (s *Store) Ping(ctx context.Context) error {
	return s.Client.Ping(ctx, readpref.Primary())
}

func (s *Store) Close(ctx context.Context) error {
	return s.Client.Disconnect(ctx)
}

// EnsureIndexes 幂等创建索引。新增索引前先确认历史数据没有重复值。
func EnsureIndexes(ctx context.Context, s *Store) error {
	ttl := int32(90 * 24 * 60 * 60)

	// 用户隔离后 red_id / user_id 唯一性按 owner_openid 分组。
	// 旧的全局唯一索引必须先删除，否则不同用户无法导入同一个小红书号。
	if err := dropIndexIfExists(ctx, s.Database.Collection("accounts"), "red_id_1"); err != nil {
		return err
	}
	if err := dropIndexIfExists(ctx, s.Database.Collection("accounts"), "user_id_1"); err != nil {
		return err
	}

	specs := []struct {
		collection string
		index      mongo.IndexModel
	}{
		{
			collection: "users",
			index: mongo.IndexModel{
				Keys:    bson.D{{Key: "open_id", Value: 1}},
				Options: options.Index().SetUnique(true).SetSparse(true),
			},
		},
		{
			collection: "accounts",
			index: mongo.IndexModel{
				Keys:    bson.D{{Key: "owner_openid", Value: 1}, {Key: "red_id", Value: 1}},
				Options: options.Index().SetUnique(true),
			},
		},
		{
			collection: "accounts",
			index: mongo.IndexModel{
				Keys:    bson.D{{Key: "owner_openid", Value: 1}, {Key: "user_id", Value: 1}},
				Options: options.Index().SetUnique(true),
			},
		},
		{
			collection: "accounts",
			index: mongo.IndexModel{
				Keys: bson.D{{Key: "owner_openid", Value: 1}, {Key: "updated_at", Value: -1}},
			},
		},
		{
			collection: "accounts",
			index: mongo.IndexModel{
				Keys: bson.D{{Key: "owner_openid", Value: 1}, {Key: "created_at", Value: -1}},
			},
		},
		{
			collection: "accounts",
			index: mongo.IndexModel{
				Keys: bson.D{
					{Key: "owner_openid", Value: 1},
					{Key: "status", Value: 1},
					{Key: "category", Value: 1},
				},
			},
		},
		{
			collection: "schedules",
			index: mongo.IndexModel{
				Keys: bson.D{{Key: "publish_at", Value: 1}},
			},
		},
		{
			collection: "announcements",
			index: mongo.IndexModel{
				Keys: bson.D{{Key: "owner_openid", Value: 1}, {Key: "created_at", Value: -1}},
			},
		},
		{
			collection: "announcement_images",
			index: mongo.IndexModel{
				Keys: bson.D{{Key: "announcement_id", Value: 1}},
			},
		},
		{
			collection: "registrations",
			index: mongo.IndexModel{
				Keys: bson.D{
					{Key: "announcement_id", Value: 1},
					{Key: "account_id", Value: 1},
				},
				Options: options.Index().
					SetName("uniq_registration_account").
					SetUnique(true),
			},
		},
		{
			collection: "registrations",
			index: mongo.IndexModel{
				Keys: bson.D{
					{Key: "owner_openid", Value: 1},
					{Key: "status", Value: 1},
				},
			},
		},
		{
			collection: "registrations",
			index: mongo.IndexModel{
				Keys: bson.D{
					{Key: "announcement_id", Value: 1},
					{Key: "owner_openid", Value: 1},
				},
			},
		},
		{
			collection: "registrations",
			index: mongo.IndexModel{
				Keys: bson.D{
					{Key: "owner_openid", Value: 1},
					{Key: "scheduled_at", Value: 1},
				},
			},
		},
		{
			collection: "announcements",
			index: mongo.IndexModel{
				Keys: bson.D{
					{Key: "visibility", Value: 1},
					{Key: "created_at", Value: -1},
				},
			},
		},
		{
			collection: "announcements",
			index: mongo.IndexModel{
				Keys: bson.D{
					{Key: "source", Value: 1},
					{Key: "external_id", Value: 1},
					{Key: "visibility", Value: 1},
				},
			},
		},
		{
			collection: "announcements",
			index: mongo.IndexModel{
				Keys: bson.D{
					{Key: "owner_openid", Value: 1},
					{Key: "source", Value: 1},
					{Key: "external_id", Value: 1},
				},
				Options: options.Index().
					SetName("uniq_announcement_external").
					SetUnique(true).
					SetPartialFilterExpression(bson.M{"external_id": bson.M{"$exists": true}}),
			},
		},
		{
			collection: "sessions",
			index: mongo.IndexModel{
				Keys:    bson.D{{Key: "expires_at", Value: 1}},
				Options: options.Index().SetExpireAfterSeconds(0),
			},
		},
		{
			collection: "sync_logs",
			index: mongo.IndexModel{
				Keys:    bson.D{{Key: "at", Value: 1}},
				Options: options.Index().SetExpireAfterSeconds(ttl),
			},
		},
	}

	for _, spec := range specs {
		if _, err := s.Database.Collection(spec.collection).Indexes().CreateOne(ctx, spec.index); err != nil {
			return fmt.Errorf("create index on %s: %w", spec.collection, err)
		}
	}
	return nil
}

func dropIndexIfExists(ctx context.Context, collection *mongo.Collection, name string) error {
	cursor, err := collection.Indexes().List(ctx)
	if err != nil {
		return fmt.Errorf("list indexes on %s: %w", collection.Name(), err)
	}
	defer cursor.Close(ctx)

	for cursor.Next(ctx) {
		var index struct {
			Name string `bson:"name"`
		}
		if err := cursor.Decode(&index); err != nil {
			return fmt.Errorf("decode index on %s: %w", collection.Name(), err)
		}
		if index.Name != name {
			continue
		}
		if err := collection.Indexes().DropOne(ctx, name); err != nil {
			return fmt.Errorf("drop index %s.%s: %w", collection.Name(), name, err)
		}
		return nil
	}
	return cursor.Err()
}
