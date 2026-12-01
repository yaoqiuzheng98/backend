package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"xhs-pool/internal/platform/config"
)

type fakeStore struct {
	openID      string
	claimed     string
	token       string
	expiresAt   time.Time
	deleted     string
	sessionOpen string
}

func (f *fakeStore) EnsureUser(_ context.Context, openID string) (string, error) {
	f.openID = openID
	return "mongo-user-id", nil
}

func (f *fakeStore) CreateSession(_ context.Context, token, openID string, expiresAt time.Time) error {
	f.token = token
	f.openID = openID
	f.expiresAt = expiresAt
	return nil
}

func (f *fakeStore) SessionOpenID(_ context.Context, token string) (string, error) {
	f.sessionOpen = token
	return f.openID, nil
}

func (f *fakeStore) DeleteSession(_ context.Context, token string) error {
	f.deleted = token
	return nil
}

func (f *fakeStore) ClaimLegacyData(_ context.Context, openID string) error {
	f.claimed = openID
	return nil
}

func TestDevLoginCreatesSession(t *testing.T) {
	store := &fakeStore{}
	cfg := &config.Config{Session: config.SessionConfig{TTLHours: 24}}
	cfg.Wechat.AllowDevLogin = true
	service := NewService(store, cfg)

	result, err := service.Login(context.Background(), "dev:user_a")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if result.OpenID != "user_a" || result.Token == "" || result.UserID != "mongo-user-id" {
		t.Fatalf("result = %+v", result)
	}
	if store.claimed != "user_a" || store.openID != "user_a" {
		t.Fatalf("store = %+v", store)
	}
	if store.token != result.Token || time.Until(store.expiresAt) < 23*time.Hour {
		t.Fatalf("session = token %q expires %v", store.token, store.expiresAt)
	}
}

func TestDevLoginRequiresFlag(t *testing.T) {
	store := &fakeStore{}
	service := NewService(store, &config.Config{Session: config.SessionConfig{TTLHours: 24}})

	_, err := service.Login(context.Background(), "dev:user_a")
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("err = %v, want ErrNotConfigured", err)
	}
}

func TestDevLoginRejectsEmptyOpenID(t *testing.T) {
	store := &fakeStore{}
	cfg := &config.Config{Session: config.SessionConfig{TTLHours: 24}}
	cfg.Wechat.AllowDevLogin = true
	service := NewService(store, cfg)

	_, err := service.Login(context.Background(), "dev:")
	if !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("err = %v, want ErrInvalidCode", err)
	}
}
