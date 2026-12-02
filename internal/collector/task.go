package collector

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var ErrTaskNotFound = errors.New("collector task not found")

// Task 是一个供应商的采集任务配置。当前每个 provider 一条，后续需要多任务时把唯一索引改成 name 即可。
type Task struct {
	ID                bson.ObjectID `bson:"_id,omitempty" json:"id"`
	Provider          string        `bson:"provider" json:"provider"`
	Name              string        `bson:"name" json:"name"`
	Enabled           bool          `bson:"enabled" json:"enabled"`
	Cron              string        `bson:"cron,omitempty" json:"cron"`
	OwnerOpenID       string        `bson:"owner_openid" json:"owner_openid"`
	RequestIntervalMS int           `bson:"request_interval_ms" json:"request_interval_ms"`
	PageSize          int           `bson:"page_size" json:"page_size"`
	Platform          int           `bson:"platform" json:"platform"`
	Tag               string        `bson:"tag,omitempty" json:"tag"`
	TaskTypes         []int         `bson:"task_types" json:"task_types"`
	UpdatedAt         time.Time     `bson:"updated_at" json:"updated_at"`
	LastRunAt         *time.Time    `bson:"last_run_at,omitempty" json:"last_run_at,omitempty"`
	LastStatus        string        `bson:"last_status,omitempty" json:"last_status,omitempty"`
	LastMessage       string        `bson:"last_message,omitempty" json:"last_message,omitempty"`
	LastCreated       int           `bson:"last_created,omitempty" json:"last_created"`
	LastUpdated       int           `bson:"last_updated,omitempty" json:"last_updated"`
	LastSkipped       int           `bson:"last_skipped,omitempty" json:"last_skipped"`
	LastFailed        int           `bson:"last_failed,omitempty" json:"last_failed"`
}

type TaskStore struct {
	collection *mongo.Collection
}

func NewTaskStore(db *mongo.Database) *TaskStore {
	return &TaskStore{collection: db.Collection("collector_tasks")}
}

func (s *TaskStore) EnsureIndexes(ctx context.Context) error {
	_, err := s.collection.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "provider", Value: 1}},
		Options: options.Index().SetUnique(true),
	})
	if err != nil {
		return fmt.Errorf("create collector task index: %w", err)
	}
	// max_pages 已废弃：任务现在始终按筛选条件抓完整个列表。
	if _, err := s.collection.UpdateMany(ctx,
		bson.M{"max_pages": bson.M{"$exists": true}},
		bson.M{"$unset": bson.M{"max_pages": ""}},
	); err != nil {
		return fmt.Errorf("remove legacy collector max_pages: %w", err)
	}
	return nil
}

func (s *TaskStore) List(ctx context.Context) ([]Task, error) {
	cursor, err := s.collection.Find(ctx, bson.M{}, options.Find().SetSort(bson.D{{Key: "provider", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("list collector tasks: %w", err)
	}
	defer cursor.Close(ctx)

	items := make([]Task, 0)
	if err := cursor.All(ctx, &items); err != nil {
		return nil, fmt.Errorf("decode collector tasks: %w", err)
	}
	return items, nil
}

func (s *TaskStore) Get(ctx context.Context, provider string) (*Task, error) {
	var task Task
	err := s.collection.FindOne(ctx, bson.M{"provider": provider}).Decode(&task)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrTaskNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get collector task: %w", err)
	}
	return &task, nil
}

func (s *TaskStore) Save(ctx context.Context, task *Task) error {
	task.UpdatedAt = time.Now().UTC()
	_, err := s.collection.UpdateOne(ctx,
		bson.M{"provider": task.Provider},
		bson.M{
			"$set": bson.M{
				"provider":            task.Provider,
				"name":                task.Name,
				"enabled":             task.Enabled,
				"cron":                task.Cron,
				"owner_openid":        task.OwnerOpenID,
				"request_interval_ms": task.RequestIntervalMS,
				"page_size":           task.PageSize,
				"platform":            task.Platform,
				"tag":                 task.Tag,
				"task_types":          task.TaskTypes,
				"updated_at":          task.UpdatedAt,
			},
			"$unset": bson.M{"max_pages": ""},
		},
		options.UpdateOne().SetUpsert(true),
	)
	if err != nil {
		return fmt.Errorf("save collector task: %w", err)
	}
	return nil
}

func (s *TaskStore) UpdateRun(ctx context.Context, provider string, result Result, errMsg string) error {
	now := time.Now().UTC()
	status := "ok"
	message := ""
	if errMsg != "" {
		status = "failed"
		message = errMsg
	} else if result.Failed > 0 || len(result.Errors) > 0 {
		status = "partial"
	}
	_, err := s.collection.UpdateOne(ctx, bson.M{"provider": provider}, bson.M{
		"$set": bson.M{
			"last_run_at":  now,
			"last_status":  status,
			"last_message": message,
			"last_created": result.Created,
			"last_updated": result.Updated,
			"last_skipped": result.Skipped,
			"last_failed":  result.Failed,
			"updated_at":   now,
		},
	})
	if err != nil {
		return fmt.Errorf("update collector task run: %w", err)
	}
	return nil
}
