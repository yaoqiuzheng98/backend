package account

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

var ErrAvatarNotFound = errors.New("avatar not found")

type Avatar struct {
	ID          bson.ObjectID `bson:"_id,omitempty"`
	SourceURL   string        `bson:"source_url,omitempty"`
	ContentType string        `bson:"content_type"`
	Size        int           `bson:"size"`
	Data        []byte        `bson:"data"`
	CreatedAt   time.Time     `bson:"created_at"`
}

type AvatarStore interface {
	Save(ctx context.Context, data []byte, contentType, sourceURL string) (bson.ObjectID, error)
	Get(ctx context.Context, id bson.ObjectID) (*Avatar, error)
	Delete(ctx context.Context, id bson.ObjectID) error
}

type MongoAvatarStore struct {
	collection *mongo.Collection
}

func NewMongoAvatarStore(db *mongo.Database) *MongoAvatarStore {
	return &MongoAvatarStore{collection: db.Collection("avatars")}
}

func (s *MongoAvatarStore) Save(ctx context.Context, data []byte, contentType, sourceURL string) (bson.ObjectID, error) {
	item := &Avatar{
		ID:          bson.NewObjectID(),
		SourceURL:   sourceURL,
		ContentType: contentType,
		Size:        len(data),
		Data:        data,
		CreatedAt:   time.Now().UTC(),
	}
	if _, err := s.collection.InsertOne(ctx, item); err != nil {
		return bson.NilObjectID, fmt.Errorf("insert avatar: %w", err)
	}
	return item.ID, nil
}

func (s *MongoAvatarStore) Get(ctx context.Context, id bson.ObjectID) (*Avatar, error) {
	var item Avatar
	err := s.collection.FindOne(ctx, bson.M{"_id": id}).Decode(&item)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrAvatarNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find avatar: %w", err)
	}
	return &item, nil
}

func (s *MongoAvatarStore) Delete(ctx context.Context, id bson.ObjectID) error {
	if id.IsZero() {
		return nil
	}
	if _, err := s.collection.DeleteOne(ctx, bson.M{"_id": id}); err != nil {
		return fmt.Errorf("delete avatar: %w", err)
	}
	return nil
}
