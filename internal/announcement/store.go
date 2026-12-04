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
	Get(ctx context.Context, owner string, id bson.ObjectID) (*Announcement, error)
	List(ctx context.Context, owner string, query ListQuery) ([]ListRow, int64, error)
	AdminGet(ctx context.Context, id bson.ObjectID) (*Announcement, error)
	AdminList(ctx context.Context, query AdminListQuery) ([]ListRow, int64, error)
	SetImages(ctx context.Context, owner string, id bson.ObjectID, paths []string, ids []bson.ObjectID) error
	SetRemovedAt(ctx context.Context, owner string, id bson.ObjectID, at time.Time) error
	ListAll(ctx context.Context, skip, limit int) ([]Announcement, error)
	UpdateNormalized(ctx context.Context, id bson.ObjectID, fields bson.M) error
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

// visibleBranches 返回当前用户可见的通告条件：
// 共享通告所有人可见，私有通告仅发布者可见。
func visibleBranches(owner string) []bson.M {
	return []bson.M{
		{"visibility": VisibilityPublic},
		{"visibility": bson.M{"$exists": false}, "source": bson.M{"$in": []string{SourceCrab, SourceTungea, SourceBowl}}},
		{"owner_openid": owner, "$or": []bson.M{
			{"visibility": VisibilityPrivate},
			{"visibility": bson.M{"$exists": false}},
		}},
	}
}

func (s *MongoStore) Get(ctx context.Context, owner string, id bson.ObjectID) (*Announcement, error) {
	filter := bson.M{"_id": id}
	if owner != "" {
		filter["$or"] = visibleBranches(owner)
	}
	var item Announcement
	err := s.collection.FindOne(ctx, filter).Decode(&item)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get announcement: %w", err)
	}
	return &item, nil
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

func visibilityFilter(owner, visibility string) bson.M {
	switch visibility {
	case VisibilityPublic:
		return bson.M{"$or": []bson.M{
			{"visibility": VisibilityPublic},
			{"visibility": bson.M{"$exists": false}, "source": bson.M{"$in": []string{SourceCrab, SourceTungea, SourceBowl}}},
		}}
	case VisibilityPrivate:
		return bson.M{
			"owner_openid": owner,
			"$or": []bson.M{
				{"visibility": VisibilityPrivate},
				{"visibility": bson.M{"$exists": false}, "source": bson.M{"$nin": []string{SourceCrab, SourceTungea, SourceBowl}}},
			},
		}
	default:
		return bson.M{"$or": visibleBranches(owner)}
	}
}

func (s *MongoStore) List(ctx context.Context, owner string, query ListQuery) ([]ListRow, int64, error) {
	if query.Page < 1 {
		query.Page = 1
	}
	if query.PageSize < 1 {
		query.PageSize = 20
	}

	filter := visibilityFilter(owner, query.Visibility)
	if query.Status != StatusRemoved {
		filter["removed_at"] = nil
	}
	if format := strings.TrimSpace(query.ContentFormat); format != "" && format != "all" {
		filter["content_format"] = format
	}
	if category := strings.TrimSpace(query.Category); category != "" && category != "all" && category != "全部" {
		// category 可能是「美食/探店」这类多值字符串，按分隔符匹配单个分类。
		appendAnd(filter, bson.M{"category": bson.M{"$regex": matchValuePattern(category), "$options": "i"}})
	}
	if region := strings.TrimSpace(query.Region); region != "" && region != "all" && region != "全部" && region != "全国" {
		appendAnd(filter, bson.M{"city": bson.M{"$regex": matchValuePattern(region), "$options": "i"}})
	}
	if !query.IncludeExpired {
		// deadline 是 Asia/Shanghai 的 "YYYY-MM-DD HH:mm"，可直接按字符串比较。
		now := time.Now().In(time.FixedZone("Asia/Shanghai", 8*60*60)).Format("2006-01-02 15:04")
		appendAnd(filter, bson.M{"$or": []bson.M{
			{"deadline": bson.M{"$in": []interface{}{"", nil}}},
			{"deadline": bson.M{"$exists": false}},
			{"deadline": bson.M{"$gte": now}},
		}})
	}
	if keyword := strings.TrimSpace(query.Keyword); keyword != "" {
		pattern := bson.M{"$regex": regexp.QuoteMeta(keyword), "$options": "i"}
		or := []bson.M{
			{"title": pattern},
			{"content_preview": pattern},
			{"summary": pattern},
			{"brand": pattern},
		}
		if objectID, err := bson.ObjectIDFromHex(keyword); err == nil {
			or = append(or, bson.M{"_id": objectID})
		}
		appendAnd(filter, bson.M{"$or": or})
	}
	if query.Matchable {
		// 没有活跃账号时直接返回空，避免把整个通告集合查一遍。
		if len(query.MatchAccounts) == 0 {
			return []ListRow{}, 0, nil
		}
		conditions := make([]bson.M, 0, len(query.MatchAccounts))
		for _, acc := range query.MatchAccounts {
			conditions = append(conditions, matchAccountFilter(acc))
		}
		appendAnd(filter, bson.M{"$or": conditions})
	}
	return s.aggregate(ctx, owner, filter, query.Status, query.Sort, query.Page, query.PageSize)
}

// appendAnd 把条件追加到已有的 $and，避免覆盖可见性等其他顶层条件。
func appendAnd(filter bson.M, condition bson.M) {
	existing, _ := filter["$and"].([]bson.M)
	filter["$and"] = append(existing, condition)
}

// AdminList 后台全量列表，支持供应商/标题/地区/赛道/归属用户筛选。
func (s *MongoStore) AdminList(ctx context.Context, query AdminListQuery) ([]ListRow, int64, error) {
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
		filter["$and"] = []bson.M{{"$or": []bson.M{
			{"title": pattern},
			{"content_preview": pattern},
			{"summary": pattern},
			{"brand": pattern},
		}}}
	}
	if city := strings.TrimSpace(query.City); city != "" {
		filter["city"] = bson.M{"$regex": regexp.QuoteMeta(city), "$options": "i"}
	}
	if category := strings.TrimSpace(query.Category); category != "" {
		filter["category"] = bson.M{"$regex": regexp.QuoteMeta(category), "$options": "i"}
	}
	filter["removed_at"] = nil
	return s.aggregate(ctx, "", filter, "", "", query.Page, query.PageSize)
}

// aggregate 把通告和报名汇总一起查出来。
// owner 非空时只统计该用户的报名，后台传空字符串统计全部用户。
func (s *MongoStore) aggregate(ctx context.Context, owner string, filter bson.M, status, sortBy string, page, pageSize int) ([]ListRow, int64, error) {
	userRegistrations := any("$_registrations")
	if owner != "" {
		userRegistrations = bson.M{"$filter": bson.M{
			"input": "$_registrations",
			"cond":  bson.M{"$eq": bson.A{"$$this.owner_openid", owner}},
		}}
	}

	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: filter}},
		{{Key: "$lookup", Value: bson.M{
			"from":         "registrations",
			"localField":   "_id",
			"foreignField": "announcement_id",
			"as":           "_registrations",
		}}},
		{{Key: "$addFields", Value: bson.M{
			"_user_registrations": userRegistrations,
		}}},
		{{Key: "$addFields", Value: bson.M{
			"registration_count": bson.M{"$size": "$_user_registrations"},
			"registered_count": bson.M{"$size": bson.M{"$filter": bson.M{
				"input": "$_user_registrations",
				"cond":  bson.M{"$eq": bson.A{"$$this.status", StatusRegistered}},
			}}},
			"completed_count": bson.M{"$size": bson.M{"$filter": bson.M{
				"input": "$_user_registrations",
				"cond":  bson.M{"$eq": bson.A{"$$this.status", StatusCompleted}},
			}}},
		}}},
	}
	if condition := listStatusFilter(status); condition != nil {
		pipeline = append(pipeline, bson.D{{Key: "$match", Value: condition}})
	}
	sortStage := bson.D{
		{Key: "created_at", Value: -1},
		{Key: "_id", Value: -1},
	}
	if sortBy == "budget_desc" {
		sortStage = bson.D{
			{Key: "budget_value", Value: -1},
			{Key: "created_at", Value: -1},
			{Key: "_id", Value: -1},
		}
	}
	pipeline = append(pipeline,
		bson.D{{Key: "$sort", Value: sortStage}},
		bson.D{{Key: "$facet", Value: bson.M{
			"items": mongo.Pipeline{
				{{Key: "$skip", Value: int64((page - 1) * pageSize)}},
				{{Key: "$limit", Value: int64(pageSize)}},
				{{Key: "$unset", Value: bson.A{"_registrations", "_user_registrations"}}},
			},
			"total": mongo.Pipeline{
				{{Key: "$count", Value: "count"}},
			},
		}}},
	)

	cursor, err := s.collection.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, 0, fmt.Errorf("aggregate announcements: %w", err)
	}
	defer cursor.Close(ctx)

	var out struct {
		Items []ListRow `bson:"items"`
		Total []struct {
			Count int64 `bson:"count"`
		} `bson:"total"`
	}
	if cursor.Next(ctx) {
		if err := cursor.Decode(&out); err != nil {
			return nil, 0, fmt.Errorf("decode announcements: %w", err)
		}
	}
	if err := cursor.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate announcements: %w", err)
	}
	total := int64(0)
	if len(out.Total) > 0 {
		total = out.Total[0].Count
	}
	if out.Items == nil {
		out.Items = []ListRow{}
	}
	return out.Items, total, nil
}

func listStatusFilter(status string) bson.M {
	switch status {
	case StatusUnregistered:
		return bson.M{"registration_count": 0}
	case StatusRegistered:
		return bson.M{"registered_count": bson.M{"$gt": 0}}
	case StatusCompleted:
		return bson.M{
			"registration_count": bson.M{"$gt": 0},
			"registered_count":   0,
			"completed_count":    bson.M{"$gt": 0},
		}
	case StatusRemoved:
		return bson.M{"removed_at": bson.M{"$ne": nil}}
	default:
		return nil
	}
}

// UpsertCollected 以 source + external_id 幂等写入共享采集通告。
// 更新时只刷新来源数据；报名状态在 registrations 集合，不受影响。
func (s *MongoStore) UpsertCollected(ctx context.Context, owner string, item *Announcement) (bson.ObjectID, bool, error) {
	if item.ExternalID == "" {
		return bson.NilObjectID, false, ErrExternalIDRequired
	}
	now := item.UpdatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	// 采集通告全局共享，按 source + external_id 更新，不按 owner 区分。
	// 否则不同用户触发采集会为同一条上游通告各建一份。
	filter := bson.M{
		"source":      item.Source,
		"external_id": item.ExternalID,
		"visibility":  VisibilityPublic,
	}
	update := bson.M{
		"$set": bson.M{
			"title":             item.Title,
			"content_preview":   item.ContentPreview,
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
			"budget_value":      item.BudgetValue,
			"deadline":          item.Deadline,
			"contact":           item.Contact,
			"summary":           item.Summary,
			"tags":              item.Tags,
			"link":              item.Link,
			"visibility":        VisibilityPublic,
			"extraction_status": item.ExtractionStatus,
			"llm_model":         item.LLMModel,
			"extracted_at":      item.ExtractedAt,
			"updated_at":        now,
		},
		"$setOnInsert": bson.M{
			"owner_openid": owner,
			"source":       item.Source,
			"external_id":  item.ExternalID,
			"created_at":   item.CreatedAt,
		},
		"$unset": bson.M{"content": ""},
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

func (s *MongoStore) ListAll(ctx context.Context, skip, limit int) ([]Announcement, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	cursor, err := s.collection.Find(ctx, bson.M{}, options.Find().
		SetSort(bson.D{{Key: "_id", Value: 1}}).
		SetSkip(int64(skip)).
		SetLimit(int64(limit)))
	if err != nil {
		return nil, fmt.Errorf("list all announcements: %w", err)
	}
	defer cursor.Close(ctx)
	items := make([]Announcement, 0, limit)
	if err := cursor.All(ctx, &items); err != nil {
		return nil, fmt.Errorf("decode all announcements: %w", err)
	}
	return items, nil
}

func (s *MongoStore) UpdateNormalized(ctx context.Context, id bson.ObjectID, fields bson.M) error {
	if len(fields) == 0 {
		return nil
	}
	fields["updated_at"] = time.Now().UTC()
	if _, err := s.collection.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": fields}); err != nil {
		return fmt.Errorf("update normalized announcement: %w", err)
	}
	return nil
}

// SetImages 只更新图片引用，不触碰报名记录。
func (s *MongoStore) SetImages(ctx context.Context, owner string, id bson.ObjectID, paths []string, ids []bson.ObjectID) error {
	result, err := s.collection.UpdateOne(ctx, bson.M{
		"_id": id,
		"$or": []bson.M{
			{"owner_openid": owner},
			{"visibility": VisibilityPublic},
		},
	}, bson.M{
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

// SetRemovedAt 只软移除私有通告；共享通告不允许调用。
func (s *MongoStore) SetRemovedAt(ctx context.Context, owner string, id bson.ObjectID, at time.Time) error {
	now := time.Now().UTC()
	filter := bson.M{
		"_id":          id,
		"owner_openid": owner,
		"removed_at":   nil,
		"$or": []bson.M{
			{"visibility": VisibilityPrivate},
			{"visibility": bson.M{"$exists": false}, "source": bson.M{"$nin": []string{SourceCrab, SourceTungea, SourceBowl}}},
		},
	}
	result, err := s.collection.UpdateOne(ctx, filter, bson.M{
		"$set": bson.M{"removed_at": at.UTC(), "updated_at": now},
	})
	if err != nil {
		return fmt.Errorf("remove announcement: %w", err)
	}
	if result.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}
