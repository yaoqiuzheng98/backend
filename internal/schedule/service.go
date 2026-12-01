package schedule

import (
	"context"
	"sort"
	"time"

	"xhs-pool/internal/account"
	"xhs-pool/internal/announcement"
)

type AnnouncementSource interface {
	ListRegistrationSchedules(ctx context.Context, owner string) ([]announcement.RegistrationSchedule, error)
}

type AccountSource interface {
	GetByIDs(ctx context.Context, owner string, ids []string) ([]account.PublicAccount, error)
}

type Service struct {
	announcements AnnouncementSource
	accounts      AccountSource
}

func NewService(announcements AnnouncementSource, accounts AccountSource) *Service {
	return &Service{announcements: announcements, accounts: accounts}
}

type Item struct {
	AnnouncementID    string    `json:"announcement_id"`
	AnnouncementTitle string    `json:"announcement_title"`
	Brand             string    `json:"brand,omitempty"`
	AccountID         string    `json:"account_id"`
	AccountName       string    `json:"account_name"`
	AccountRedID      string    `json:"account_red_id"`
	AccountAvatar     string    `json:"account_avatar,omitempty"`
	ScheduledAt       time.Time `json:"scheduled_at"`
	Address           string    `json:"address"`
	Status            string    `json:"status"`
}

type Result struct {
	Items []Item `json:"items"`
	Total int    `json:"total"`
}

// List 返回已报名产生的日程，按报名时间从早到晚排序。
func (s *Service) List(ctx context.Context, owner string) (Result, error) {
	registrations, err := s.announcements.ListRegistrationSchedules(ctx, owner)
	if err != nil {
		return Result{}, err
	}

	accountIDs := make([]string, 0, len(registrations))
	seen := make(map[string]struct{}, len(registrations))
	for _, registration := range registrations {
		if _, ok := seen[registration.AccountID]; ok {
			continue
		}
		seen[registration.AccountID] = struct{}{}
		accountIDs = append(accountIDs, registration.AccountID)
	}

	accounts, err := s.accounts.GetByIDs(ctx, owner, accountIDs)
	if err != nil {
		return Result{}, err
	}
	byID := make(map[string]account.PublicAccount, len(accounts))
	for _, item := range accounts {
		byID[item.ID] = item
	}

	items := make([]Item, 0, len(registrations))
	for _, registration := range registrations {
		status := registration.Status
		if status == "" {
			status = announcement.StatusRegistered
		}
		item := Item{
			AnnouncementID:    registration.AnnouncementID,
			AnnouncementTitle: registration.AnnouncementTitle,
			Brand:             registration.Brand,
			AccountID:         registration.AccountID,
			AccountName:       "账号已删除",
			ScheduledAt:       registration.ScheduledAt,
			Address:           registration.Address,
			Status:            status,
		}
		if profile, ok := byID[registration.AccountID]; ok {
			item.AccountName = profile.Name
			item.AccountRedID = profile.RedID
			item.AccountAvatar = profile.Avatar
		}
		items = append(items, item)
	}

	sort.SliceStable(items, func(i, j int) bool {
		return items[i].ScheduledAt.Before(items[j].ScheduledAt)
	})

	return Result{Items: items, Total: len(items)}, nil
}
