package adminauth

import (
	"testing"

	"xhs-pool/internal/platform/config"

	"golang.org/x/crypto/bcrypt"
)

func TestAuthenticatePlainAndSession(t *testing.T) {
	service := New(config.AdminConfig{Username: "admin", Password: "secret", TTLHours: 1})
	if !service.Authenticate("admin", "secret") {
		t.Fatal("expected plain password to authenticate")
	}
	if service.Authenticate("admin", "wrong") || service.Authenticate("other", "secret") {
		t.Fatal("unexpected authentication")
	}
	token, csrf, err := service.CreateSession()
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	got, ok := service.Resolve(token)
	if !ok || got != csrf {
		t.Fatalf("Resolve = %q/%v, want %q/true", got, ok, csrf)
	}
	service.Destroy(token)
	if _, ok := service.Resolve(token); ok {
		t.Fatal("session still resolves after Destroy")
	}
}

func TestAuthenticateBcrypt(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("GenerateFromPassword: %v", err)
	}
	service := New(config.AdminConfig{Username: "admin", PasswordHash: string(hash)})
	if !service.Authenticate("admin", "secret") {
		t.Fatal("expected bcrypt password to authenticate")
	}
	if service.Authenticate("admin", "wrong") {
		t.Fatal("unexpected bcrypt authentication")
	}
}
