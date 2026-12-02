package taxonomy

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type Store interface {
	EnsureIndexes(ctx context.Context) error
	Seed(ctx context.Context, entries []Entry) error
	List(ctx context.Context, kind string, includeDisabled bool) ([]Entry, error)
	ListAll(ctx context.Context, includeDisabled bool) ([]Entry, error)
	Get(ctx context.Context, id bson.ObjectID) (*Entry, error)
	Upsert(ctx context.Context, entry *Entry) error
	SetEnabled(ctx context.Context, id bson.ObjectID, enabled bool) error
}

type MongoStore struct {
	collection *mongo.Collection
}

func NewMongoStore(db *mongo.Database) *MongoStore {
	return &MongoStore{collection: db.Collection("taxonomies")}
}

func (s *MongoStore) EnsureIndexes(ctx context.Context) error {
	specs := []mongo.IndexModel{
		{
			Keys: bson.D{{Key: "kind", Value: 1}, {Key: "code", Value: 1}},
			Options: options.Index().
				SetName("uniq_taxonomy_code").
				SetUnique(true),
		},
		{
			Keys: bson.D{{Key: "kind", Value: 1}, {Key: "name", Value: 1}},
			Options: options.Index().
				SetName("uniq_taxonomy_name").
				SetUnique(true),
		},
		{
			Keys: bson.D{
				{Key: "kind", Value: 1},
				{Key: "enabled", Value: 1},
				{Key: "sort", Value: 1},
			},
		},
	}
	if _, err := s.collection.Indexes().CreateMany(ctx, specs); err != nil {
		return fmt.Errorf("create taxonomy indexes: %w", err)
	}
	return nil
}

// Seed 只补写缺失的内置字典，不覆盖后台修改过的内容。
func (s *MongoStore) Seed(ctx context.Context, entries []Entry) error {
	now := time.Now().UTC()
	for _, entry := range entries {
		entry.Source = SourceSeed
		entry.CreatedAt = now
		entry.UpdatedAt = now
		if _, err := s.collection.UpdateOne(ctx,
			bson.M{"kind": entry.Kind, "code": entry.Code},
			bson.M{"$setOnInsert": entry},
			options.UpdateOne().SetUpsert(true),
		); err != nil {
			// 后台可能改过内置项的 code 或 name，导致种子再次插入时撞唯一索引。
			// 这种情况跳过即可，不能阻断服务启动。
			if mongo.IsDuplicateKeyError(err) {
				continue
			}
			return fmt.Errorf("seed taxonomy %s/%s: %w", entry.Kind, entry.Code, err)
		}
		// 未被后台编辑过的内置项同步别名，方便版本升级后补充供应商写法。
		if _, err := s.collection.UpdateOne(ctx,
			bson.M{"kind": entry.Kind, "code": entry.Code, "source": SourceSeed},
			bson.M{"$set": bson.M{
				"aliases":    entry.Aliases,
				"city_tier":  entry.CityTier,
				"updated_at": now,
			}},
		); err != nil {
			return fmt.Errorf("update seed taxonomy %s/%s: %w", entry.Kind, entry.Code, err)
		}
	}
	return nil
}

func (s *MongoStore) List(ctx context.Context, kind string, includeDisabled bool) ([]Entry, error) {
	filter := bson.M{"kind": kind}
	if !includeDisabled {
		filter["enabled"] = true
	}
	cursor, err := s.collection.Find(ctx, filter, options.Find().SetSort(bson.D{
		{Key: "sort", Value: 1},
		{Key: "name", Value: 1},
	}))
	if err != nil {
		return nil, fmt.Errorf("list taxonomies: %w", err)
	}
	defer cursor.Close(ctx)
	items := make([]Entry, 0)
	if err := cursor.All(ctx, &items); err != nil {
		return nil, fmt.Errorf("decode taxonomies: %w", err)
	}
	return items, nil
}

func (s *MongoStore) ListAll(ctx context.Context, includeDisabled bool) ([]Entry, error) {
	filter := bson.M{}
	if !includeDisabled {
		filter["enabled"] = true
	}
	cursor, err := s.collection.Find(ctx, filter, options.Find().SetSort(bson.D{
		{Key: "kind", Value: 1},
		{Key: "sort", Value: 1},
		{Key: "name", Value: 1},
	}))
	if err != nil {
		return nil, fmt.Errorf("list all taxonomies: %w", err)
	}
	defer cursor.Close(ctx)
	items := make([]Entry, 0)
	if err := cursor.All(ctx, &items); err != nil {
		return nil, fmt.Errorf("decode all taxonomies: %w", err)
	}
	return items, nil
}

func (s *MongoStore) Get(ctx context.Context, id bson.ObjectID) (*Entry, error) {
	var entry Entry
	err := s.collection.FindOne(ctx, bson.M{"_id": id}).Decode(&entry)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get taxonomy: %w", err)
	}
	return &entry, nil
}

func (s *MongoStore) Upsert(ctx context.Context, entry *Entry) error {
	if err := CleanInput(entry); err != nil {
		return err
	}
	now := time.Now().UTC()
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = now
	}
	entry.UpdatedAt = now
	if entry.Source == "" {
		entry.Source = SourceAdmin
	}

	fields := bson.M{
		"kind":        entry.Kind,
		"code":        entry.Code,
		"name":        entry.Name,
		"aliases":     entry.Aliases,
		"parent_code": entry.ParentCode,
		"city_tier":   entry.CityTier,
		"sort":        entry.Sort,
		"enabled":     entry.Enabled,
		"source":      entry.Source,
		"updated_at":  entry.UpdatedAt,
	}
	if entry.ID.IsZero() {
		if _, err := s.collection.UpdateOne(ctx,
			bson.M{"kind": entry.Kind, "code": entry.Code},
			bson.M{
				"$set":         fields,
				"$setOnInsert": bson.M{"created_at": entry.CreatedAt},
			},
			options.UpdateOne().SetUpsert(true),
		); err != nil {
			return taxonomyWriteError(err)
		}
		var row struct {
			ID bson.ObjectID `bson:"_id"`
		}
		if err := s.collection.FindOne(ctx, bson.M{"kind": entry.Kind, "code": entry.Code}).Decode(&row); err != nil {
			return fmt.Errorf("find taxonomy after upsert: %w", err)
		}
		entry.ID = row.ID
		return nil
	}

	if _, err := s.collection.UpdateOne(ctx, bson.M{"_id": entry.ID}, bson.M{"$set": fields}); err != nil {
		return taxonomyWriteError(err)
	}
	return nil
}

func (s *MongoStore) SetEnabled(ctx context.Context, id bson.ObjectID, enabled bool) error {
	result, err := s.collection.UpdateOne(ctx, bson.M{"_id": id}, bson.M{
		"$set": bson.M{
			"enabled":    enabled,
			"updated_at": time.Now().UTC(),
		},
	})
	if err != nil {
		return fmt.Errorf("set taxonomy enabled: %w", err)
	}
	if result.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

func taxonomyWriteError(err error) error {
	if mongo.IsDuplicateKeyError(err) {
		if strings.Contains(strings.ToLower(err.Error()), "uniq_taxonomy_name") {
			return fmt.Errorf("同类型下已存在同名或同编码的字典项")
		}
		return fmt.Errorf("同类型下 code 已存在")
	}
	return fmt.Errorf("write taxonomy: %w", err)
}
