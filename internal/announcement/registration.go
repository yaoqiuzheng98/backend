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

var ErrRegistrationNotFound = errors.New("registration not found")

// Registration 是一条“某个账号报名某条通告”的记录。
// 通告本身不保存状态，状态属于报名记录，所以同一通告可被多个用户、多个账号报名。
type Registration struct {
	ID             bson.ObjectID `bson:"_id,omitempty" json:"id"`
	AnnouncementID bson.ObjectID `bson:"announcement_id" json:"announcement_id"`
	OwnerOpenID    string        `bson:"owner_openid" json:"-"`
	AccountID      bson.ObjectID `bson:"account_id" json:"account_id"`
	Status         string        `bson:"status" json:"status"`
	ScheduledAt    time.Time     `bson:"scheduled_at" json:"scheduled_at"`
	Address        string        `bson:"address" json:"address"`
	RegisteredAt   time.Time     `bson:"registered_at" json:"registered_at"`
	CompletedAt    *time.Time    `bson:"completed_at,omitempty" json:"completed_at,omitempty"`
	CreatedAt      time.Time     `bson:"created_at" json:"created_at"`
	UpdatedAt      time.Time     `bson:"updated_at" json:"updated_at"`
}

type RegistrationStore interface {
	Upsert(ctx context.Context, item *Registration) (bool, error)
	FindByAccount(ctx context.Context, announcementID, accountID bson.ObjectID) (*Registration, error)
	ListByAnnouncement(ctx context.Context, announcementID bson.ObjectID, owner string) ([]Registration, error)
	ListByAnnouncementAll(ctx context.Context, announcementID bson.ObjectID) ([]Registration, error)
	Counts(ctx context.Context, announcementID bson.ObjectID, owner string) (RegistrationCounts, error)
	CountAll(ctx context.Context, announcementID bson.ObjectID) (int64, error)
	Complete(ctx context.Context, owner string, announcementID bson.ObjectID) (int64, error)
	DeleteByAccount(ctx context.Context, owner string, accountID bson.ObjectID) (int64, error)
	ListSchedules(ctx context.Context, owner string) ([]RegistrationSchedule, error)
}

type MongoRegistrationStore struct {
	collection *mongo.Collection
}

func NewMongoRegistrationStore(db *mongo.Database) *MongoRegistrationStore {
	return &MongoRegistrationStore{collection: db.Collection("registrations")}
}

// Upsert 以 announcement_id + account_id 幂等写入报名记录。
func (s *MongoRegistrationStore) Upsert(ctx context.Context, item *Registration) (bool, error) {
	now := time.Now().UTC()
	if item.Status == "" {
		item.Status = StatusRegistered
	}
	if item.RegisteredAt.IsZero() {
		item.RegisteredAt = now
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = now
	}
	item.UpdatedAt = now

	filter := bson.M{
		"announcement_id": item.AnnouncementID,
		"account_id":      item.AccountID,
	}
	update := bson.M{
		"$set": bson.M{
			"owner_openid": item.OwnerOpenID,
			"status":       item.Status,
			"scheduled_at": item.ScheduledAt.UTC(),
			"address":      item.Address,
			"updated_at":   now,
		},
		"$setOnInsert": bson.M{
			"announcement_id": item.AnnouncementID,
			"account_id":      item.AccountID,
			"registered_at":   item.RegisteredAt,
			"created_at":      item.CreatedAt,
		},
	}
	result, err := s.collection.UpdateOne(ctx, filter, update, options.UpdateOne().SetUpsert(true))
	if mongo.IsDuplicateKeyError(err) {
		// 并发重复报名由唯一索引兜底，冲突后按更新处理，保持幂等。
		result, err = s.collection.UpdateOne(ctx, filter, update)
	}
	if err != nil {
		return false, fmt.Errorf("upsert registration: %w", err)
	}
	return result.UpsertedCount > 0, nil
}

func (s *MongoRegistrationStore) FindByAccount(ctx context.Context, announcementID, accountID bson.ObjectID) (*Registration, error) {
	var item Registration
	err := s.collection.FindOne(ctx, bson.M{
		"announcement_id": announcementID,
		"account_id":      accountID,
	}).Decode(&item)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrRegistrationNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find registration: %w", err)
	}
	return &item, nil
}

func (s *MongoRegistrationStore) ListByAnnouncement(ctx context.Context, announcementID bson.ObjectID, owner string) ([]Registration, error) {
	cursor, err := s.collection.Find(ctx, bson.M{
		"announcement_id": announcementID,
		"owner_openid":    owner,
	}, options.Find().SetSort(bson.D{{Key: "registered_at", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("list registrations: %w", err)
	}
	defer cursor.Close(ctx)
	items := make([]Registration, 0)
	if err := cursor.All(ctx, &items); err != nil {
		return nil, fmt.Errorf("decode registrations: %w", err)
	}
	return items, nil
}

func (s *MongoRegistrationStore) ListByAnnouncementAll(ctx context.Context, announcementID bson.ObjectID) ([]Registration, error) {
	cursor, err := s.collection.Find(ctx, bson.M{"announcement_id": announcementID}, options.Find().SetSort(bson.D{{Key: "registered_at", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("list all registrations: %w", err)
	}
	defer cursor.Close(ctx)
	items := make([]Registration, 0)
	if err := cursor.All(ctx, &items); err != nil {
		return nil, fmt.Errorf("decode all registrations: %w", err)
	}
	return items, nil
}

func (s *MongoRegistrationStore) Counts(ctx context.Context, announcementID bson.ObjectID, owner string) (RegistrationCounts, error) {
	counts, err := s.counts(ctx, bson.M{"announcement_id": announcementID, "owner_openid": owner})
	if err != nil {
		return RegistrationCounts{}, err
	}
	return counts, nil
}

func (s *MongoRegistrationStore) counts(ctx context.Context, filter bson.M) (RegistrationCounts, error) {
	cursor, err := s.collection.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: filter}},
		{{Key: "$group", Value: bson.M{
			"_id":   nil,
			"total": bson.M{"$sum": 1},
			"registered": bson.M{"$sum": bson.M{"$cond": bson.A{
				bson.M{"$eq": bson.A{"$status", StatusRegistered}}, 1, 0,
			}}},
			"completed": bson.M{"$sum": bson.M{"$cond": bson.A{
				bson.M{"$eq": bson.A{"$status", StatusCompleted}}, 1, 0,
			}}},
		}}},
	})
	if err != nil {
		return RegistrationCounts{}, fmt.Errorf("count registrations: %w", err)
	}
	defer cursor.Close(ctx)

	var row struct {
		Total      int `bson:"total"`
		Registered int `bson:"registered"`
		Completed  int `bson:"completed"`
	}
	if cursor.Next(ctx) {
		if err := cursor.Decode(&row); err != nil {
			return RegistrationCounts{}, fmt.Errorf("decode registration counts: %w", err)
		}
	}
	if err := cursor.Err(); err != nil {
		return RegistrationCounts{}, fmt.Errorf("iterate registration counts: %w", err)
	}
	return RegistrationCounts{Total: row.Total, Registered: row.Registered, Completed: row.Completed}, nil
}

func (s *MongoRegistrationStore) CountAll(ctx context.Context, announcementID bson.ObjectID) (int64, error) {
	total, err := s.collection.CountDocuments(ctx, bson.M{"announcement_id": announcementID})
	if err != nil {
		return 0, fmt.Errorf("count all registrations: %w", err)
	}
	return total, nil
}

// Complete 只完成当前用户待完成的报名，不触碰其他用户。
func (s *MongoRegistrationStore) Complete(ctx context.Context, owner string, announcementID bson.ObjectID) (int64, error) {
	now := time.Now().UTC()
	result, err := s.collection.UpdateMany(ctx, bson.M{
		"announcement_id": announcementID,
		"owner_openid":    owner,
		"status":          StatusRegistered,
	}, bson.M{
		"$set": bson.M{
			"status":       StatusCompleted,
			"completed_at": now,
			"updated_at":   now,
		},
	})
	if err != nil {
		return 0, fmt.Errorf("complete registrations: %w", err)
	}
	return result.ModifiedCount, nil
}

// DeleteByAccount 删除某个账号的全部报名记录，日程随报名记录一起消失。
func (s *MongoRegistrationStore) DeleteByAccount(ctx context.Context, owner string, accountID bson.ObjectID) (int64, error) {
	result, err := s.collection.DeleteMany(ctx, bson.M{
		"owner_openid": owner,
		"account_id":   accountID,
	})
	if err != nil {
		return 0, fmt.Errorf("delete registrations by account: %w", err)
	}
	return result.DeletedCount, nil
}

// ListSchedules 返回当前用户的报名日程，已移除的私有通告不再出现在日程里。
func (s *MongoRegistrationStore) ListSchedules(ctx context.Context, owner string) ([]RegistrationSchedule, error) {
	cursor, err := s.collection.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.M{
			"owner_openid": owner,
			"status":       bson.M{"$in": bson.A{StatusRegistered, StatusCompleted}},
		}}},
		{{Key: "$lookup", Value: bson.M{
			"from":         "announcements",
			"localField":   "announcement_id",
			"foreignField": "_id",
			"as":           "_announcement",
		}}},
		{{Key: "$unwind", Value: "$_announcement"}},
		{{Key: "$match", Value: bson.M{"_announcement.removed_at": nil}}},
		{{Key: "$sort", Value: bson.M{"scheduled_at": 1}}},
		{{Key: "$project", Value: bson.M{
			"_id":             0,
			"announcement_id": "$announcement_id",
			"title":           "$_announcement.title",
			"brand":           "$_announcement.brand",
			"account_id":      "$account_id",
			"scheduled_at":    "$scheduled_at",
			"address":         "$address",
			"status":          "$status",
		}}},
	})
	if err != nil {
		return nil, fmt.Errorf("list registration schedules: %w", err)
	}
	defer cursor.Close(ctx)

	type row struct {
		AnnouncementID bson.ObjectID `bson:"announcement_id"`
		Title          string        `bson:"title"`
		Brand          string        `bson:"brand"`
		AccountID      bson.ObjectID `bson:"account_id"`
		ScheduledAt    time.Time     `bson:"scheduled_at"`
		Address        string        `bson:"address"`
		Status         string        `bson:"status"`
	}
	items := make([]RegistrationSchedule, 0)
	for cursor.Next(ctx) {
		var value row
		if err := cursor.Decode(&value); err != nil {
			return nil, fmt.Errorf("decode registration schedule: %w", err)
		}
		items = append(items, RegistrationSchedule{
			AnnouncementID:    value.AnnouncementID.Hex(),
			AnnouncementTitle: value.Title,
			Brand:             value.Brand,
			AccountID:         value.AccountID.Hex(),
			ScheduledAt:       value.ScheduledAt,
			Address:           value.Address,
			Status:            value.Status,
		})
	}
	if err := cursor.Err(); err != nil {
		return nil, fmt.Errorf("iterate registration schedules: %w", err)
	}
	return items, nil
}
