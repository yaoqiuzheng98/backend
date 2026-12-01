package account

import (
	"context"
	"errors"
	"log"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	SyncStatusRunning   = "running"
	SyncStatusCompleted = "completed"
)

var (
	ErrSyncRunning        = errors.New("account sync already running")
	ErrNoSyncAccounts     = errors.New("no accounts to sync")
	ErrAlreadySyncedToday = errors.New("account already synced today")
)

// 中国没有夏令时，固定 +08:00，避免服务器缺少 tzdata 时 LoadLocation 失败。
var syncDayLocation = time.FixedZone("Asia/Shanghai", 8*60*60)

// SyncJob 是进程内的顺序同步任务；单实例部署，重启后任务丢失。
type SyncFailure struct {
	AccountID string `json:"account_id"`
	Name      string `json:"name"`
	RedID     string `json:"red_id"`
	Message   string `json:"message"`
}

type SyncJob struct {
	ID               string        `json:"id"`
	Status           string        `json:"status"`
	Total            int           `json:"total"`
	Done             int           `json:"done"`
	Succeeded        int           `json:"succeeded"`
	Failed           int           `json:"failed"`
	Skipped          int           `json:"skipped"`
	AccountID        string        `json:"account_id,omitempty"`
	Current          string        `json:"current,omitempty"`
	CurrentAccountID string        `json:"current_account_id,omitempty"`
	Failures         []SyncFailure `json:"failures,omitempty"`
	StartedAt        time.Time     `json:"started_at"`
	FinishedAt       *time.Time    `json:"finished_at,omitempty"`
	OwnerOpenID      string        `json:"-"`
}

// SyncManager 保证同一时间只有一个同步任务在跑，账号逐个刷新，不并发。
type SyncManager struct {
	accounts *Service

	mu  sync.Mutex
	job *SyncJob
}

func NewSyncManager(accounts *Service) *SyncManager {
	return &SyncManager{accounts: accounts}
}

func (m *SyncManager) Start(ctx context.Context, owner, accountID string) (SyncJob, error) {
	accountID = strings.TrimSpace(accountID)
	m.mu.Lock()
	if m.job != nil && m.job.Status == SyncStatusRunning {
		job := *m.job
		m.mu.Unlock()
		if job.OwnerOpenID == owner {
			return job, ErrSyncRunning
		}
		return SyncJob{}, ErrSyncRunning
	}
	m.mu.Unlock()

	targets, skipped, err := m.targets(ctx, owner, accountID)
	if err != nil {
		return SyncJob{}, err
	}

	m.mu.Lock()
	if m.job != nil && m.job.Status == SyncStatusRunning {
		job := *m.job
		m.mu.Unlock()
		if job.OwnerOpenID == owner {
			return job, ErrSyncRunning
		}
		return SyncJob{}, ErrSyncRunning
	}

	now := time.Now().UTC()
	job := &SyncJob{
		ID:          bson.NewObjectID().Hex(),
		Status:      SyncStatusRunning,
		Total:       len(targets),
		Skipped:     skipped,
		AccountID:   accountID,
		StartedAt:   now,
		OwnerOpenID: owner,
	}
	if len(targets) == 0 {
		// 一键同步时所有账号当天都已同步：直接返回完成态，由前端提示跳过数量。
		job.Status = SyncStatusCompleted
		job.FinishedAt = &now
	} else {
		job.Current = targets[0].Name
		job.CurrentAccountID = targets[0].ID
	}
	m.job = job
	snapshot := *job
	m.mu.Unlock()

	if len(targets) > 0 {
		go m.run(owner, job, targets)
	}
	return snapshot, nil
}

func (m *SyncManager) Current(owner string) *SyncJob {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job == nil || m.job.OwnerOpenID != owner {
		return nil
	}
	job := *m.job
	return &job
}

// targets 返回本次需要同步的账号，以及因当天已同步而跳过的数量。
func (m *SyncManager) targets(ctx context.Context, owner, accountID string) ([]PublicAccount, int, error) {
	return m.targetsAt(ctx, owner, accountID, time.Now().UTC())
}

func (m *SyncManager) targetsAt(ctx context.Context, owner, accountID string, now time.Time) ([]PublicAccount, int, error) {
	if accountID != "" {
		item, err := m.accounts.Get(ctx, owner, accountID)
		if err != nil {
			return nil, 0, err
		}
		if syncedOnSyncDay(item.LastSyncedAt, now) {
			return nil, 0, ErrAlreadySyncedToday
		}
		return []PublicAccount{item}, 0, nil
	}

	items, err := m.accounts.SyncTargets(ctx, owner)
	if err != nil {
		return nil, 0, err
	}
	if len(items) == 0 {
		return nil, 0, ErrNoSyncAccounts
	}

	targets := make([]PublicAccount, 0, len(items))
	skipped := 0
	for _, item := range items {
		if syncedOnSyncDay(item.LastSyncedAt, now) {
			skipped++
			continue
		}
		targets = append(targets, item)
	}
	return targets, skipped, nil
}

// syncedOnSyncDay 判断 lastSyncedAt 是否落在当前上海自然日。
func syncedOnSyncDay(lastSyncedAt *time.Time, now time.Time) bool {
	if lastSyncedAt == nil {
		return false
	}
	local := now.In(syncDayLocation)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, syncDayLocation)
	return !lastSyncedAt.Before(start) && lastSyncedAt.Before(start.Add(24*time.Hour))
}

func (m *SyncManager) run(owner string, job *SyncJob, targets []PublicAccount) {
	for index, target := range targets {
		m.mu.Lock()
		job.Current = target.Name
		job.CurrentAccountID = target.ID
		m.mu.Unlock()

		err := m.syncWithRetry(owner, target)

		m.mu.Lock()
		job.Done++
		if err != nil {
			job.Failed++
			job.Failures = append(job.Failures, SyncFailure{
				AccountID: target.ID,
				Name:      target.Name,
				RedID:     target.RedID,
				Message:   err.Error(),
			})
		} else {
			job.Succeeded++
		}
		m.mu.Unlock()

		if index < len(targets)-1 {
			time.Sleep(time.Duration(400+rand.IntN(201)) * time.Millisecond)
		}
	}

	now := time.Now().UTC()
	m.mu.Lock()
	job.Status = SyncStatusCompleted
	job.Current = ""
	job.CurrentAccountID = ""
	job.FinishedAt = &now
	m.mu.Unlock()
}

// syncWithRetry 对单次上游抖动重试一次，仍失败才计入任务失败。
func (m *SyncManager) syncWithRetry(owner string, target PublicAccount) error {
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		syncCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		_, lastErr = m.accounts.SyncAccount(syncCtx, owner, target.ID)
		cancel()
		if lastErr == nil {
			return nil
		}
		if attempt == 0 {
			log.Printf("[account-sync] retry account=%s red_id=%s: %v", target.ID, target.RedID, lastErr)
			time.Sleep(1200 * time.Millisecond)
		}
	}
	log.Printf("[account-sync] failed account=%s red_id=%s: %v", target.ID, target.RedID, lastErr)
	return lastErr
}
