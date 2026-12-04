package appasset

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var ErrNotFound = errors.New("app asset not found")

// Asset 是小程序共用的图片资源，按固定 key 存一份二进制。
type Asset struct {
	Key         string    `bson:"_id"`
	ContentType string    `bson:"content_type"`
	Size        int       `bson:"size"`
	Data        []byte    `bson:"data"`
	UpdatedAt   time.Time `bson:"updated_at"`
}

type Store struct {
	collection *mongo.Collection
}

func NewStore(db *mongo.Database) *Store {
	return &Store{collection: db.Collection("app_assets")}
}

func (s *Store) Get(ctx context.Context, key string) (*Asset, error) {
	var asset Asset
	err := s.collection.FindOne(ctx, bson.M{"_id": key}).Decode(&asset)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get app asset %s: %w", key, err)
	}
	return &asset, nil
}

func (s *Store) Upsert(ctx context.Context, asset *Asset) error {
	if asset == nil || asset.Key == "" {
		return errors.New("app asset key is required")
	}
	asset.UpdatedAt = time.Now().UTC()
	_, err := s.collection.ReplaceOne(ctx, bson.M{"_id": asset.Key}, asset, options.Replace().SetUpsert(true))
	if err != nil {
		return fmt.Errorf("upsert app asset %s: %w", asset.Key, err)
	}
	return nil
}
