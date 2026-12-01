package announcement

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type Store interface {
	Insert(ctx context.Context, item *Announcement) error
	UpsertCollected(ctx context.Context, owner string, item *Announcement) (bson.ObjectID, bool, error)
	ExistingExternalIDs(ctx context.Context, owner, source string, ids []string) (map[string]bool, error)
	Get(ctx context.Context, owner string, id bson.ObjectID) (*Announcement, error)
	List(ctx context.Context, owner string, query ListQuery) ([]Announcement, int64, error)
	AdminGet(ctx context.Context, id bson.ObjectID) (*Announcement, error)
	AdminList(ctx context.Context, query AdminListQuery) ([]Announcement, int64, error)
	AddRegistration(ctx context.Context, owner string, announcementID, accountID bson.ObjectID, scheduledAt time.Time, address string) error
	Remove(ctx context.Context, owner string, id bson.ObjectID) error
	Complete(ctx context.Context, owner string, id bson.ObjectID) error
	SetImages(ctx context.Context, owner string, id bson.ObjectID, paths []string, ids []bson.ObjectID) error
	ListWithRegistrations(ctx context.Context, owner string) ([]Announcement, error)
}

type MongoStore struct {
	collection *mongo.Collection
}

func NewMongoStore(db *mongo.Database) *MongoStore {
	return &MongoStore{collection: db.Collection("announcements")}
}

func (s *MongoStore) Insert(ctx context.Context, item *Announcement) error {
	if item.ID.IsZero() {
		item.ID = bson.NewObjectID()
	}
	if _, err := s.collection.InsertOne(ctx, item); err != nil {
		return fmt.Errorf("insert announcement: %w", err)
	}
	return nil
}

// AdminGet 后台按 ID 读取通告，不限制 owner。
func (s *MongoStore) AdminGet(ctx context.Context, id bson.ObjectID) (*Announcement, error) {
	var item Announcement
	err := s.collection.FindOne(ctx, bson.M{"_id": id}).Decode(&item)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("admin get announcement: %w", err)
	}
	return &item, nil
}

// AdminList 后台全量列表，支持供应商/标题/地区/赛道/状态/归属用户筛选。
func (s *MongoStore) AdminList(ctx context.Context, query AdminListQuery) ([]Announcement, int64, error) {
	if query.Page < 1 {
		query.Page = 1
	}
	if query.PageSize < 1 {
		query.PageSize = 20
	}
	if query.PageSize > 100 {
		query.PageSize = 100
	}
	filter := bson.M{}
	if source := strings.TrimSpace(query.Source); source != "" {
		filter["source"] = source
	}
	if owner := strings.TrimSpace(query.Owner); owner != "" {
		filter["owner_openid"] = owner
	}
	if keyword := strings.TrimSpace(query.Keyword); keyword != "" {
		pattern := bson.M{"$regex": regexp.QuoteMeta(keyword), "$options": "i"}
		filter["$or"] = []bson.M{{"title": pattern}, {"content": pattern}, {"brand": pattern}}
	}
	if city := strings.TrimSpace(query.City); city != "" {
		filter["city"] = bson.M{"$regex": regexp.QuoteMeta(city), "$options": "i"}
	}
	if category := strings.TrimSpace(query.Category); category != "" {
		filter["category"] = bson.M{"$regex": regexp.QuoteMeta(category), "$options": "i"}
	}
	switch query.Status {
	case StatusUnregistered:
		filter["status"] = bson.M{"$in": []interface{}{StatusUnregistered, "active", "", nil}}
	case StatusRegistered, StatusCompleted, StatusRemoved:
		filter["status"] = query.Status
	}

	total, err := s.collection.CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, fmt.Errorf("admin count announcements: %w", err)
	}
	if total == 0 {
		return []Announcement{}, 0, nil
	}
	opts := options.Find().
		SetSort(bson.D{{Key: "created_at", Value: -1}}).
		SetSkip(int64((query.Page - 1) * query.PageSize)).
		SetLimit(int64(query.PageSize))
	cursor, err := s.collection.Find(ctx, filter, opts)
	if err != nil {
		return nil, 0, fmt.Errorf("admin find announcements: %w", err)
	}
	defer cursor.Close(ctx)
	items := make([]Announcement, 0, query.PageSize)
	if err := cursor.All(ctx, &items); err != nil {
		return nil, 0, fmt.Errorf("admin decode announcements: %w", err)
	}
	return items, total, nil
}

// UpsertCollected 以 owner + source + external_id 幂等写入采集通告。
// 更新时只刷新来源数据，不覆盖 status、registrations 等用户侧状态。
func (s *MongoStore) UpsertCollected(ctx context.Context, owner string, item *Announcement) (bson.ObjectID, bool, error) {
	if item.ExternalID == "" {
		return bson.NilObjectID, false, ErrExternalIDRequired
	}
	now := item.UpdatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	filter := bson.M{
		"owner_openid": owner,
		"source":       item.Source,
		"external_id":  item.ExternalID,
	}
	update := bson.M{
		"$set": bson.M{
			"title":             item.Title,
			"content":           item.Content,
			"brand":             item.Brand,
			"product":           item.Product,
			"category":          item.Category,
			"audience":          item.Audience,
			"city":              item.City,
			"city_tier":         item.CityTier,
			"fans_min":          item.FansMin,
			"fans_max":          item.FansMax,
			"content_format":    item.ContentFormat,
			"budget":            item.Budget,
			"deadline":          item.Deadline,
			"contact":           item.Contact,
			"summary":           item.Summary,
			"tags":              item.Tags,
			"link":              item.Link,
			"extraction_status": item.ExtractionStatus,
			"llm_model":         item.LLMModel,
			"extracted_at":      item.ExtractedAt,
			"updated_at":        now,
		},
		"$setOnInsert": bson.M{
			"owner_openid": owner,
			"source":       item.Source,
			"external_id":  item.ExternalID,
			"status":       StatusUnregistered,
			"created_at":   item.CreatedAt,
		},
	}
	result, err := s.collection.UpdateOne(ctx, filter, update, options.UpdateOne().SetUpsert(true))
	if err != nil {
		return bson.NilObjectID, false, fmt.Errorf("upsert collected announcement: %w", err)
	}
	var row struct {
		ID bson.ObjectID `bson:"_id"`
	}
	if err := s.collection.FindOne(ctx, filter, options.FindOne().SetProjection(bson.M{"_id": 1})).Decode(&row); err != nil {
		return bson.NilObjectID, false, fmt.Errorf("find collected announcement id: %w", err)
	}
	return row.ID, result.UpsertedCount > 0, nil
}

// ExistingExternalIDs 批量返回已存在的外部通告 ID。
func (s *MongoStore) ExistingExternalIDs(ctx context.Context, owner, source string, ids []string) (map[string]bool, error) {
	out := make(map[string]bool, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	cursor, err := s.collection.Find(ctx, bson.M{
		"owner_openid": owner,
		"source":       source,
		"external_id":  bson.M{"$in": ids},
	}, options.Find().SetProjection(bson.M{"external_id": 1}))
	if err != nil {
		return nil, fmt.Errorf("find existing announcements: %w", err)
	}
	defer cursor.Close(ctx)

	for cursor.Next(ctx) {
		var row struct {
			ExternalID string `bson:"external_id"`
		}
		if err := cursor.Decode(&row); err != nil {
			return nil, fmt.Errorf("decode existing announcement: %w", err)
		}
		if row.ExternalID != "" {
			out[row.ExternalID] = true
		}
	}
	if err := cursor.Err(); err != nil {
		return nil, fmt.Errorf("iterate existing announcements: %w", err)
	}
	return out, nil
}

func (s *MongoStore) Get(ctx context.Context, owner string, id bson.ObjectID) (*Announcement, error) {
	var item Announcement
	err := s.collection.FindOne(ctx, bson.M{
		"_id":          id,
		"owner_openid": owner,
		"status":       bson.M{"$ne": "archived"},
	}).Decode(&item)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get announcement: %w", err)
	}
	return &item, nil
}

func (s *MongoStore) List(ctx context.Context, owner string, query ListQuery) ([]Announcement, int64, error) {
	if query.Page < 1 {
		query.Page = 1
	}
	if query.PageSize < 1 {
		query.PageSize = 20
	}

	filter := bson.M{"owner_openid": owner}
	switch query.Status {
	case StatusUnregistered:
		// 兼容早期导入的 active，统一归入未报名。
		filter["status"] = bson.M{"$in": []interface{}{StatusUnregistered, "active", "", nil}}
	case StatusRegistered, StatusCompleted, StatusRemoved:
		filter["status"] = query.Status
	default:
		filter["status"] = bson.M{"$ne": "archived"}
	}
	if keyword := strings.TrimSpace(query.Keyword); keyword != "" {
		pattern := bson.M{"$regex": regexp.QuoteMeta(keyword), "$options": "i"}
		filter["$or"] = []bson.M{
			{"title": pattern},
			{"content": pattern},
			{"brand": pattern},
		}
	}

	total, err := s.collection.CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, fmt.Errorf("count announcements: %w", err)
	}
	if total == 0 {
		return []Announcement{}, 0, nil
	}

	opts := options.Find().
		SetSort(bson.D{{Key: "created_at", Value: -1}}).
		SetSkip(int64((query.Page - 1) * query.PageSize)).
		SetLimit(int64(query.PageSize))

	cursor, err := s.collection.Find(ctx, filter, opts)
	if err != nil {
		return nil, 0, fmt.Errorf("find announcements: %w", err)
	}
	defer cursor.Close(ctx)

	items := make([]Announcement, 0, query.PageSize)
	if err := cursor.All(ctx, &items); err != nil {
		return nil, 0, fmt.Errorf("decode announcements: %w", err)
	}
	return items, total, nil
}

func (s *MongoStore) AddRegistration(ctx context.Context, owner string, announcementID, accountID bson.ObjectID, scheduledAt time.Time, address string) error {
	now := time.Now().UTC()
	result, err := s.collection.UpdateOne(ctx, bson.M{
		"_id":                      announcementID,
		"owner_openid":             owner,
		"status":                   bson.M{"$ne": "archived"},
		"registrations.account_id": bson.M{"$ne": accountID},
	}, bson.M{
		"$push": bson.M{"registrations": bson.M{
			"account_id":    accountID,
			"scheduled_at":  scheduledAt.UTC(),
			"address":       address,
			"registered_at": now,
		}},
		"$set": bson.M{"updated_at": now},
	})
	if err != nil {
		return fmt.Errorf("add registration: %w", err)
	}
	if result.MatchedCount == 0 {
		total, err := s.collection.CountDocuments(ctx, bson.M{
			"_id":          announcementID,
			"owner_openid": owner,
			"status":       bson.M{"$ne": "archived"},
		})
		if err != nil {
			return fmt.Errorf("check announcement: %w", err)
		}
		if total == 0 {
			return ErrNotFound
		}
		// 已经报过名，保持幂等，继续确保通告状态为已报名。
	}

	if _, err := s.collection.UpdateOne(ctx, bson.M{
		"_id":          announcementID,
		"owner_openid": owner,
		"status":       bson.M{"$in": []interface{}{StatusUnregistered, "active", "", nil}},
	}, bson.M{
		"$set": bson.M{"status": StatusRegistered, "updated_at": now},
	}); err != nil {
		return fmt.Errorf("update announcement status: %w", err)
	}
	return nil
}

// SetImages 只更新图片引用，保留通告状态和报名记录。
func (s *MongoStore) SetImages(ctx context.Context, owner string, id bson.ObjectID, paths []string, ids []bson.ObjectID) error {
	result, err := s.collection.UpdateOne(ctx, bson.M{"_id": id, "owner_openid": owner}, bson.M{
		"$set": bson.M{"images": paths, "image_ids": ids, "updated_at": time.Now().UTC()},
	})
	if err != nil {
		return fmt.Errorf("set announcement images: %w", err)
	}
	if result.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *MongoStore) Remove(ctx context.Context, owner string, id bson.ObjectID) error {
	now := time.Now().UTC()
	result, err := s.collection.UpdateOne(ctx, bson.M{
		"_id":          id,
		"owner_openid": owner,
		"status": bson.M{"$in": []interface{}{
			StatusUnregistered, "active", "", nil,
		}},
	}, bson.M{
		"$set": bson.M{"status": StatusRemoved, "updated_at": now},
	})
	if err != nil {
		return fmt.Errorf("remove announcement: %w", err)
	}
	if result.MatchedCount > 0 {
		return nil
	}

	total, err := s.collection.CountDocuments(ctx, bson.M{
		"_id":          id,
		"owner_openid": owner,
		"status":       bson.M{"$ne": "archived"},
	})
	if err != nil {
		return fmt.Errorf("check announcement before remove: %w", err)
	}
	if total == 0 {
		return ErrNotFound
	}
	return ErrCannotRemove
}

func (s *MongoStore) Complete(ctx context.Context, owner string, id bson.ObjectID) error {
	now := time.Now().UTC()
	result, err := s.collection.UpdateOne(ctx, bson.M{
		"_id":          id,
		"owner_openid": owner,
		"status":       StatusRegistered,
	}, bson.M{
		"$set": bson.M{"status": StatusCompleted, "updated_at": now},
	})
	if err != nil {
		return fmt.Errorf("complete announcement: %w", err)
	}
	if result.MatchedCount > 0 {
		return nil
	}

	total, err := s.collection.CountDocuments(ctx, bson.M{
		"_id":          id,
		"owner_openid": owner,
		"status":       bson.M{"$ne": "archived"},
	})
	if err != nil {
		return fmt.Errorf("check announcement before complete: %w", err)
	}
	if total == 0 {
		return ErrNotFound
	}
	return ErrCannotComplete
}

func (s *MongoStore) ListWithRegistrations(ctx context.Context, owner string) ([]Announcement, error) {
	cursor, err := s.collection.Find(ctx, bson.M{
		"owner_openid":    owner,
		"registrations.0": bson.M{"$exists": true},
		"status":          bson.M{"$nin": []interface{}{"archived", StatusRemoved}},
	})
	if err != nil {
		return nil, fmt.Errorf("find registrations: %w", err)
	}
	defer cursor.Close(ctx)

	items := make([]Announcement, 0)
	if err := cursor.All(ctx, &items); err != nil {
		return nil, fmt.Errorf("decode registrations: %w", err)
	}
	return items, nil
}
