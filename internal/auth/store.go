package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type MongoStore struct {
	users         *mongo.Collection
	sessions      *mongo.Collection
	accounts      *mongo.Collection
	announcements *mongo.Collection
	registrations *mongo.Collection
}

func NewMongoStore(db *mongo.Database) *MongoStore {
	return &MongoStore{
		users:         db.Collection("users"),
		sessions:      db.Collection("sessions"),
		accounts:      db.Collection("accounts"),
		announcements: db.Collection("announcements"),
		registrations: db.Collection("registrations"),
	}
}

func (s *MongoStore) EnsureUser(ctx context.Context, openID string) (string, error) {
	var user struct {
		ID bson.ObjectID `bson:"_id"`
	}
	err := s.users.FindOneAndUpdate(ctx,
		bson.M{"open_id": openID},
		bson.M{"$setOnInsert": bson.M{"open_id": openID}},
		options.FindOneAndUpdate().
			SetUpsert(true).
			SetReturnDocument(options.After),
	).Decode(&user)
	if err != nil {
		// 并发首次登录时 upsert 可能触发唯一索引冲突，再查一次即可。
		if mongo.IsDuplicateKeyError(err) {
			if findErr := s.users.FindOne(ctx, bson.M{"open_id": openID}).Decode(&user); findErr != nil {
				return "", fmt.Errorf("find user after duplicate: %w", findErr)
			}
			return user.ID.Hex(), nil
		}
		return "", fmt.Errorf("ensure user: %w", err)
	}
	return user.ID.Hex(), nil
}

func (s *MongoStore) CreateSession(ctx context.Context, token, openID string, expiresAt time.Time) error {
	_, err := s.sessions.InsertOne(ctx, bson.M{
		"_id":        token,
		"open_id":    openID,
		"created_at": time.Now().UTC(),
		"expires_at": expiresAt.UTC(),
	})
	if err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	return nil
}

func (s *MongoStore) SessionOpenID(ctx context.Context, token string) (string, error) {
	var session struct {
		OpenID string `bson:"open_id"`
	}
	err := s.sessions.FindOne(ctx, bson.M{
		"_id":        token,
		"expires_at": bson.M{"$gt": time.Now().UTC()},
	}).Decode(&session)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return "", ErrUnauthorized
	}
	if err != nil {
		return "", fmt.Errorf("find session: %w", err)
	}
	return session.OpenID, nil
}

func (s *MongoStore) DeleteSession(ctx context.Context, token string) error {
	if _, err := s.sessions.DeleteOne(ctx, bson.M{"_id": token}); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

// ClaimLegacyData 把升级前没有 owner_openid 的账号、通告和报名归到首个登录用户。
func (s *MongoStore) ClaimLegacyData(ctx context.Context, openID string) error {
	legacy := bson.M{"owner_openid": bson.M{"$in": []interface{}{"", nil}}}
	if _, err := s.accounts.UpdateMany(ctx, legacy, bson.M{"$set": bson.M{"owner_openid": openID}}); err != nil {
		return fmt.Errorf("claim legacy accounts: %w", err)
	}
	if _, err := s.announcements.UpdateMany(ctx, legacy, bson.M{"$set": bson.M{"owner_openid": openID}}); err != nil {
		return fmt.Errorf("claim legacy announcements: %w", err)
	}
	// 迁移时把无法确定归属的报名先记为 legacy，由首个登录用户认领。
	legacyRegistrations := bson.M{"owner_openid": bson.M{"$in": []interface{}{"", nil, "legacy"}}}
	if _, err := s.registrations.UpdateMany(ctx, legacyRegistrations, bson.M{"$set": bson.M{"owner_openid": openID}}); err != nil {
		return fmt.Errorf("claim legacy registrations: %w", err)
	}
	return nil
}
