package account

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestSyncedOnSyncDay(t *testing.T) {
	now := time.Date(2026, 11, 30, 3, 0, 0, 0, time.UTC) // 上海时间 11:00
	tests := []struct {
		name string
		at   *time.Time
		want bool
	}{
		{name: "nil", at: nil, want: false},
		{name: "yesterday end", at: timePtr(time.Date(2026, 11, 29, 15, 59, 59, 0, time.UTC)), want: false},
		{name: "today start", at: timePtr(time.Date(2026, 11, 29, 16, 0, 0, 0, time.UTC)), want: true},
		{name: "today end", at: timePtr(time.Date(2026, 11, 30, 15, 59, 59, 0, time.UTC)), want: true},
		{name: "tomorrow start", at: timePtr(time.Date(2026, 11, 30, 16, 0, 0, 0, time.UTC)), want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := syncedOnSyncDay(tt.at, now); got != tt.want {
				t.Fatalf("syncedOnSyncDay() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSyncTargetsSkipsAccountsSyncedToday(t *testing.T) {
	now := time.Date(2026, 11, 30, 3, 0, 0, 0, time.UTC) // 上海时间 11:00
	today := time.Date(2026, 11, 30, 1, 0, 0, 0, time.UTC)
	yesterday := time.Date(2026, 11, 29, 15, 0, 0, 0, time.UTC)
	newID := bson.NewObjectID()
	oldID := bson.NewObjectID()

	store := &fakeStore{list: []Account{
		{ID: bson.NewObjectID(), Name: "今天已同步", LastSyncedAt: &today},
		{ID: newID, Name: "今天未同步"},
		{ID: oldID, Name: "昨天同步过", LastSyncedAt: &yesterday},
	}}
	manager := NewSyncManager(NewService(store, nil, nil))

	targets, skipped, err := manager.targetsAt(context.Background(), "owner", "", now)
	if err != nil {
		t.Fatalf("targetsAt() error = %v", err)
	}
	if skipped != 1 {
		t.Fatalf("skipped = %d, want 1", skipped)
	}
	if len(targets) != 2 {
		t.Fatalf("len(targets) = %d, want 2", len(targets))
	}
	if targets[0].ID != newID.Hex() || targets[1].ID != oldID.Hex() {
		t.Fatalf("targets order = %s,%s, want %s,%s", targets[0].ID, targets[1].ID, newID.Hex(), oldID.Hex())
	}
}

func TestSyncStartAllSkippedReturnsCompletedJob(t *testing.T) {
	now := time.Now().UTC()
	store := &fakeStore{list: []Account{
		{ID: bson.NewObjectID(), Name: "账号A", LastSyncedAt: &now},
		{ID: bson.NewObjectID(), Name: "账号B", LastSyncedAt: &now},
	}}
	manager := NewSyncManager(NewService(store, nil, nil))

	job, err := manager.Start(context.Background(), "owner", "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if job.Status != SyncStatusCompleted {
		t.Fatalf("job.Status = %s, want %s", job.Status, SyncStatusCompleted)
	}
	if job.Total != 0 {
		t.Fatalf("job.Total = %d, want 0", job.Total)
	}
	if job.Skipped != 2 {
		t.Fatalf("job.Skipped = %d, want 2", job.Skipped)
	}
	if job.FinishedAt == nil {
		t.Fatal("job.FinishedAt = nil, want finished time")
	}
	if manager.Current("owner") == nil {
		t.Fatal("manager.Current() = nil, want last completed job")
	}
}

func TestSyncStartSingleAlreadySyncedToday(t *testing.T) {
	now := time.Now().UTC()
	acc := Account{
		ID:           bson.NewObjectID(),
		Name:         "今天已同步",
		LastSyncedAt: &now,
	}
	store := &fakeStore{getItem: &acc}
	manager := NewSyncManager(NewService(store, nil, nil))

	_, err := manager.Start(context.Background(), "owner", acc.ID.Hex())
	if !errors.Is(err, ErrAlreadySyncedToday) {
		t.Fatalf("Start() error = %v, want ErrAlreadySyncedToday", err)
	}
}

func timePtr(t time.Time) *time.Time {
	return &t
}
