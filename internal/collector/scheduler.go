package collector

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
)

var (
	ErrTaskRunning = errors.New("collector task is running")
	ErrInvalidCron = errors.New("invalid crontab expression")
)

// Scheduler 负责按 crontab 触发采集任务，后台手动触发也走同一入口。
type Scheduler struct {
	tasks     *TaskStore
	collector *Service
	cron      *cron.Cron

	mu      sync.Mutex
	entries map[string]cron.EntryID
	running map[string]bool
}

func NewScheduler(tasks *TaskStore, collector *Service) *Scheduler {
	loc := time.FixedZone("Asia/Shanghai", 8*60*60)
	return &Scheduler{
		tasks:     tasks,
		collector: collector,
		cron:      cron.New(cron.WithLocation(loc)),
		entries:   make(map[string]cron.EntryID),
		running:   make(map[string]bool),
	}
}

func (s *Scheduler) Start(ctx context.Context) error {
	if err := s.Reload(ctx); err != nil {
		return err
	}
	s.cron.Start()
	return nil
}

func (s *Scheduler) Stop() {
	ctx := s.cron.Stop()
	select {
	case <-ctx.Done():
	case <-time.After(3 * time.Second):
	}
}

// Reload 重新读取任务并重建 cron 条目，后台保存配置后调用。
func (s *Scheduler) Reload(ctx context.Context) error {
	tasks, err := s.tasks.List(ctx)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for provider, entryID := range s.entries {
		s.cron.Remove(entryID)
		delete(s.entries, provider)
	}
	for _, task := range tasks {
		if !task.Enabled || task.Cron == "" {
			continue
		}
		if err := ValidateCron(task.Cron); err != nil {
			log.Printf("[collector] invalid cron provider=%s cron=%q: %v", task.Provider, task.Cron, err)
			continue
		}
		task := task
		entryID, err := s.cron.AddFunc(task.Cron, func() {
			if err := s.Trigger(task); err != nil && !errors.Is(err, ErrTaskRunning) {
				log.Printf("[collector] schedule trigger provider=%s: %v", task.Provider, err)
			}
		})
		if err != nil {
			log.Printf("[collector] add cron provider=%s: %v", task.Provider, err)
			continue
		}
		s.entries[task.Provider] = entryID
	}
	return nil
}

// Trigger 异步启动一次采集，立即返回；任务状态由 TaskStore 记录。
func (s *Scheduler) Trigger(task Task) error {
	s.mu.Lock()
	if s.running[task.Provider] {
		s.mu.Unlock()
		return ErrTaskRunning
	}
	s.running[task.Provider] = true
	s.mu.Unlock()

	go s.run(task)
	return nil
}

func (s *Scheduler) run(task Task) {
	defer func() {
		s.mu.Lock()
		delete(s.running, task.Provider)
		s.mu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	owner := task.OwnerOpenID
	if owner == "" {
		owner = "admin"
	}
	maxPages := task.MaxPages
	if maxPages <= 0 {
		maxPages = 1
	}
	pageSize := task.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}

	result, err := s.collector.Collect(ctx, owner, Request{
		Provider:  task.Provider,
		MaxPages:  maxPages,
		PageSize:  pageSize,
		TaskTypes: task.TaskTypes,
	})
	message := ""
	if err != nil {
		message = err.Error()
		log.Printf("[collector] task provider=%s failed: %v", task.Provider, err)
	}
	for _, item := range result.Errors {
		log.Printf("[collector] task provider=%s item error: %s", task.Provider, item)
	}
	if message == "" && len(result.Errors) > 0 {
		limit := len(result.Errors)
		if limit > 3 {
			limit = 3
		}
		message = truncateRunes(strings.Join(result.Errors[:limit], "; "), 500)
	}
	if updateErr := s.tasks.UpdateRun(context.Background(), task.Provider, result, message); updateErr != nil {
		log.Printf("[collector] update run provider=%s: %v", task.Provider, updateErr)
	}
}

func ValidateCron(expression string) error {
	expression = strings.TrimSpace(expression)
	if expression == "" {
		return nil
	}
	if _, err := cron.ParseStandard(expression); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidCron, err)
	}
	return nil
}
