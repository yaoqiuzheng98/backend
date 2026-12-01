package adminauth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"strings"
	"sync"
	"time"

	"xhs-pool/internal/platform/config"

	"golang.org/x/crypto/bcrypt"
)

const CookieName = "assistant_admin"

type session struct {
	csrf      string
	expiresAt time.Time
}

type Service struct {
	username     string
	password     string
	passwordHash string
	ttl          time.Duration

	mu       sync.Mutex
	sessions map[string]session
}

func New(cfg config.AdminConfig) *Service {
	ttl := time.Duration(cfg.TTLHours) * time.Hour
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return &Service{
		username:     strings.TrimSpace(cfg.Username),
		password:     cfg.Password,
		passwordHash: strings.TrimSpace(cfg.PasswordHash),
		ttl:          ttl,
		sessions:     make(map[string]session),
	}
}

func (s *Service) Configured() bool {
	return s.username != "" && (s.password != "" || s.passwordHash != "")
}

func (s *Service) Authenticate(username, password string) bool {
	username = strings.TrimSpace(username)
	if !s.Configured() || s.username == "" || subtle.ConstantTimeCompare([]byte(username), []byte(s.username)) != 1 {
		return false
	}
	if s.passwordHash != "" {
		return bcrypt.CompareHashAndPassword([]byte(s.passwordHash), []byte(password)) == nil
	}
	return subtle.ConstantTimeCompare([]byte(password), []byte(s.password)) == 1
}

func (s *Service) CreateSession() (token, csrf string, err error) {
	token, err = randomHex(32)
	if err != nil {
		return "", "", err
	}
	csrf, err = randomHex(24)
	if err != nil {
		return "", "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for key, value := range s.sessions {
		if now.After(value.expiresAt) {
			delete(s.sessions, key)
		}
	}
	s.sessions[token] = session{csrf: csrf, expiresAt: now.Add(s.ttl)}
	return token, csrf, nil
}

func (s *Service) Resolve(token string) (csrf string, ok bool) {
	token = strings.TrimSpace(token)
	if token == "" {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.sessions[token]
	if !ok {
		return "", false
	}
	if time.Now().After(value.expiresAt) {
		delete(s.sessions, token)
		return "", false
	}
	return value.csrf, true
}

func (s *Service) Destroy(token string) {
	token = strings.TrimSpace(token)
	if token == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, token)
}

func (s *Service) TTL() time.Duration {
	return s.ttl
}

func randomHex(bytes int) (string, error) {
	buf := make([]byte, bytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
