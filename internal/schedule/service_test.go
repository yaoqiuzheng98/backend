package schedule

import (
	"context"
	"testing"
	"time"

	"xhs-pool/internal/account"
	"xhs-pool/internal/announcement"
)

type fakeAnnouncements struct {
	items []announcement.RegistrationSchedule
	err   error
}

func (f *fakeAnnouncements) ListRegistrationSchedules(_ context.Context, _ string) ([]announcement.RegistrationSchedule, error) {
	return f.items, f.err
}

type fakeAccounts struct {
	items []account.PublicAccount
	err   error
}

func (f *fakeAccounts) GetByIDs(_ context.Context, _ string, _ []string) ([]account.PublicAccount, error) {
	return f.items, f.err
}

func TestListSortsByScheduledAt(t *testing.T) {
	later := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	earlier := time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC)

	announcements := &fakeAnnouncements{items: []announcement.RegistrationSchedule{
		{AnnouncementID: "a1", AnnouncementTitle: "晚场", AccountID: "u1", ScheduledAt: later, Address: "地址1"},
		{AnnouncementID: "a2", AnnouncementTitle: "早场", AccountID: "u2", ScheduledAt: earlier, Address: "地址2"},
	}}
	accounts := &fakeAccounts{items: []account.PublicAccount{
		{ID: "u1", Name: "账号一", RedID: "red1", Avatar: "/api/avatars/1"},
		{ID: "u2", Name: "账号二", RedID: "red2"},
	}}

	service := NewService(announcements, accounts)
	result, err := service.List(context.Background(), "owner-a")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if result.Total != 2 || len(result.Items) != 2 {
		t.Fatalf("result = %+v", result)
	}
	if result.Items[0].AnnouncementTitle != "早场" || result.Items[1].AnnouncementTitle != "晚场" {
		t.Fatalf("order = %+v", result.Items)
	}
	if result.Items[0].AccountName != "账号二" || result.Items[1].AccountName != "账号一" {
		t.Fatalf("account names = %+v", result.Items)
	}
	if result.Items[1].AccountAvatar != "/api/avatars/1" {
		t.Fatalf("avatar = %q", result.Items[1].AccountAvatar)
	}
	if result.Items[0].Status != "registered" {
		t.Fatalf("status = %q", result.Items[0].Status)
	}
}
