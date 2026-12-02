package account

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

// Store 抽出来便于单测，Mongo 实现见 MongoStore。
type Store interface {
	FindExisting(ctx context.Context, owner, redID, userID string) (*Account, error)
	Insert(ctx context.Context, acc *Account) error
	List(ctx context.Context, owner string, query ListQuery) ([]Account, int64, error)
	ListForSync(ctx context.Context, owner string) ([]Account, error)
	ListActiveForMatch(ctx context.Context, owner string) ([]Account, error)
	Match(ctx context.Context, owner string, query MatchQuery) ([]Account, int64, error)
	IsActive(ctx context.Context, owner string, id bson.ObjectID) (bool, error)
	FindByIDs(ctx context.Context, owner string, ids []bson.ObjectID) ([]Account, error)
	Get(ctx context.Context, owner string, id bson.ObjectID) (*Account, error)
	Update(ctx context.Context, owner string, id bson.ObjectID, fields bson.M) (*Account, error)
	Delete(ctx context.Context, owner string, id bson.ObjectID) (*Account, error)
}

type MongoStore struct {
	collection *mongo.Collection
}

func NewMongoStore(db *mongo.Database) *MongoStore {
	return &MongoStore{collection: db.Collection("accounts")}
}

func (s *MongoStore) FindExisting(ctx context.Context, owner, redID, userID string) (*Account, error) {
	or := make([]bson.M, 0, 2)
	if redID != "" {
		or = append(or, bson.M{"red_id": redID})
	}
	if userID != "" {
		or = append(or, bson.M{"user_id": userID})
	}
	if len(or) == 0 {
		return nil, nil
	}

	var acc Account
	err := s.collection.FindOne(ctx, bson.M{"owner_openid": owner, "$or": or}).Decode(&acc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find account: %w", err)
	}
	return &acc, nil
}

func (s *MongoStore) Insert(ctx context.Context, acc *Account) error {
	if acc.ID.IsZero() {
		acc.ID = bson.NewObjectID()
	}
	if _, err := s.collection.InsertOne(ctx, acc); err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return ErrDuplicate
		}
		return fmt.Errorf("insert account: %w", err)
	}
	return nil
}

func (s *MongoStore) List(ctx context.Context, owner string, query ListQuery) ([]Account, int64, error) {
	if query.Page < 1 {
		query.Page = 1
	}
	if query.PageSize < 1 {
		query.PageSize = 20
	}

	filter := bson.M{"owner_openid": owner}
	if query.Status != "" {
		filter["status"] = query.Status
	} else {
		filter["status"] = bson.M{"$ne": "archived"}
	}
	if keyword := strings.TrimSpace(query.Keyword); keyword != "" {
		pattern := bson.M{"$regex": regexp.QuoteMeta(keyword), "$options": "i"}
		filter["$or"] = []bson.M{
			{"name": pattern},
			{"red_id": pattern},
		}
	}

	total, err := s.collection.CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, fmt.Errorf("count accounts: %w", err)
	}
	if total == 0 {
		return []Account{}, 0, nil
	}

	opts := options.Find().
		SetSort(bson.D{{Key: "created_at", Value: 1}, {Key: "_id", Value: 1}}).
		SetSkip(int64((query.Page - 1) * query.PageSize)).
		SetLimit(int64(query.PageSize))

	cursor, err := s.collection.Find(ctx, filter, opts)
	if err != nil {
		return nil, 0, fmt.Errorf("find accounts: %w", err)
	}
	defer cursor.Close(ctx)

	items := make([]Account, 0, query.PageSize)
	if err := cursor.All(ctx, &items); err != nil {
		return nil, 0, fmt.Errorf("decode accounts: %w", err)
	}
	return items, total, nil
}

// ListForSync 返回当前用户所有未归档账号，用于顺序同步，不分页。
func (s *MongoStore) ListForSync(ctx context.Context, owner string) ([]Account, error) {
	cursor, err := s.collection.Find(ctx, bson.M{
		"owner_openid": owner,
		"status":       bson.M{"$ne": "archived"},
	}, options.Find().SetSort(bson.D{{Key: "created_at", Value: 1}, {Key: "_id", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("list accounts for sync: %w", err)
	}
	defer cursor.Close(ctx)

	items := make([]Account, 0)
	if err := cursor.All(ctx, &items); err != nil {
		return nil, fmt.Errorf("decode accounts for sync: %w", err)
	}
	return items, nil
}

// ListActiveForMatch 返回当前用户所有活跃账号的匹配信息。
func (s *MongoStore) ListActiveForMatch(ctx context.Context, owner string) ([]Account, error) {
	cursor, err := s.collection.Find(ctx, bson.M{
		"owner_openid": owner,
		"status":       "active",
	}, options.Find().
		SetProjection(bson.M{"fans": 1, "audience": 1, "city_tier": 1}).
		SetSort(bson.D{{Key: "created_at", Value: 1}, {Key: "_id", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("list active accounts for match: %w", err)
	}
	defer cursor.Close(ctx)

	items := make([]Account, 0)
	if err := cursor.All(ctx, &items); err != nil {
		return nil, fmt.Errorf("decode active accounts for match: %w", err)
	}
	return items, nil
}

// Match 按通告门槛筛选活跃账号。
// 受众/城市：账号已填写时必须一致；未填写视为待确认，仍返回给人工判断。
func (s *MongoStore) Match(ctx context.Context, owner string, query MatchQuery) ([]Account, int64, error) {
	limit := query.Limit
	if limit < 1 || limit > 50 {
		limit = 50
	}

	filter := bson.M{"owner_openid": owner, "status": "active"}

	fans := bson.M{}
	if query.FansMin > 0 {
		fans["$gte"] = query.FansMin
	}
	if query.FansMax > 0 {
		fans["$lte"] = query.FansMax
	}
	if len(fans) > 0 {
		filter["fans"] = fans
	}

	and := make([]bson.M, 0, 2)
	if query.Audience != "" {
		and = append(and, bson.M{"$or": []bson.M{
			{"audience": bson.M{"$in": stringValues(splitMatchValues(query.Audience))}},
			{"audience": bson.M{"$in": []interface{}{"", nil, "泛人群", "不限", "大众", "全年龄", "全人群"}}},
		}})
	}
	if query.CityTier != "" {
		and = append(and, bson.M{"$or": []bson.M{
			{"city_tier": bson.M{"$in": stringValues(splitMatchValues(query.CityTier))}},
			{"city_tier": bson.M{"$in": []interface{}{"", nil, "不限"}}},
		}})
	}
	if len(and) > 0 {
		filter["$and"] = and
	}

	total, err := s.collection.CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, fmt.Errorf("count matched accounts: %w", err)
	}
	if total == 0 {
		return []Account{}, 0, nil
	}

	opts := options.Find().
		SetSort(bson.D{{Key: "fans", Value: -1}, {Key: "updated_at", Value: -1}}).
		SetLimit(int64(limit))

	cursor, err := s.collection.Find(ctx, filter, opts)
	if err != nil {
		return nil, 0, fmt.Errorf("find matched accounts: %w", err)
	}
	defer cursor.Close(ctx)

	items := make([]Account, 0, limit)
	if err := cursor.All(ctx, &items); err != nil {
		return nil, 0, fmt.Errorf("decode matched accounts: %w", err)
	}
	return items, total, nil
}

func stringValues(values []string) []interface{} {
	out := make([]interface{}, 0, len(values))
	for _, value := range values {
		out = append(out, value)
	}
	return out
}

func (s *MongoStore) IsActive(ctx context.Context, owner string, id bson.ObjectID) (bool, error) {
	total, err := s.collection.CountDocuments(ctx, bson.M{"_id": id, "owner_openid": owner, "status": "active"})
	if err != nil {
		return false, fmt.Errorf("check account active: %w", err)
	}
	return total > 0, nil
}

func (s *MongoStore) FindByIDs(ctx context.Context, owner string, ids []bson.ObjectID) ([]Account, error) {
	if len(ids) == 0 {
		return []Account{}, nil
	}
	cursor, err := s.collection.Find(ctx, bson.M{"_id": bson.M{"$in": ids}, "owner_openid": owner})
	if err != nil {
		return nil, fmt.Errorf("find accounts by ids: %w", err)
	}
	defer cursor.Close(ctx)

	items := make([]Account, 0, len(ids))
	if err := cursor.All(ctx, &items); err != nil {
		return nil, fmt.Errorf("decode accounts by ids: %w", err)
	}
	return items, nil
}

func (s *MongoStore) Get(ctx context.Context, owner string, id bson.ObjectID) (*Account, error) {
	var account Account
	if err := s.collection.FindOne(ctx, bson.M{"_id": id, "owner_openid": owner}).Decode(&account); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get account: %w", err)
	}
	return &account, nil
}

// Delete 物理删除账号并返回被删除的数据，用于清理头像。
func (s *MongoStore) Delete(ctx context.Context, owner string, id bson.ObjectID) (*Account, error) {
	var item Account
	err := s.collection.FindOneAndDelete(ctx, bson.M{"_id": id, "owner_openid": owner}).Decode(&item)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("delete account: %w", err)
	}
	return &item, nil
}

func (s *MongoStore) Update(ctx context.Context, owner string, id bson.ObjectID, fields bson.M) (*Account, error) {
	fields["updated_at"] = time.Now().UTC()
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var account Account
	if err := s.collection.FindOneAndUpdate(ctx, bson.M{"_id": id, "owner_openid": owner}, bson.M{"$set": fields}, opts).Decode(&account); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("update account: %w", err)
	}
	return &account, nil
}
