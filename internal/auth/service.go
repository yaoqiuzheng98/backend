package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"xhs-pool/internal/platform/config"
)

var (
	ErrInvalidCode   = errors.New("invalid login code")
	ErrNotConfigured = errors.New("wechat login is not configured")
	ErrUnauthorized  = errors.New("unauthorized")
)

type User struct {
	OpenID string `bson:"open_id" json:"openid"`
}

type LoginResult struct {
	Token  string `json:"token"`
	OpenID string `json:"openid"`
	UserID string `json:"user_id"`
}

// Store 管理用户和会话；用户表只保存 openid。
type Store interface {
	EnsureUser(ctx context.Context, openID string) (string, error)
	CreateSession(ctx context.Context, token, openID string, expiresAt time.Time) error
	SessionOpenID(ctx context.Context, token string) (string, error)
	DeleteSession(ctx context.Context, token string) error
	ClaimLegacyData(ctx context.Context, openID string) error
}

type Wechat interface {
	Code2Session(ctx context.Context, code string) (string, error)
}

type Service struct {
	store      Store
	wechat     Wechat
	ttl        time.Duration
	allowDev   bool
	configured bool
}

func NewService(store Store, cfg *config.Config) *Service {
	appID := strings.TrimSpace(cfg.Wechat.AppID)
	secret := strings.TrimSpace(cfg.Wechat.Secret)
	configured := appID != "" && secret != ""

	var wechat Wechat
	if configured {
		wechat = NewWechatClient(appID, secret, 10*time.Second)
	}

	ttl := time.Duration(cfg.Session.TTLHours) * time.Hour
	if ttl <= 0 {
		ttl = 720 * time.Hour
	}

	return &Service{
		store:      store,
		wechat:     wechat,
		ttl:        ttl,
		allowDev:   cfg.Wechat.AllowDevLogin,
		configured: configured,
	}
}

// Login 用 wx.login 的 code 换 openid，并签发本地不透明 token。
// 本地开发可在 allow_dev_login 打开时使用 dev:<openid> 调试。
func (s *Service) Login(ctx context.Context, code string) (LoginResult, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return LoginResult{}, ErrInvalidCode
	}

	var openID string
	if s.allowDev && strings.HasPrefix(code, "dev:") {
		openID = strings.TrimSpace(strings.TrimPrefix(code, "dev:"))
		if len(openID) < 4 || len(openID) > 64 {
			return LoginResult{}, ErrInvalidCode
		}
	} else {
		if !s.configured || s.wechat == nil {
			return LoginResult{}, ErrNotConfigured
		}
		got, err := s.wechat.Code2Session(ctx, code)
		if err != nil {
			return LoginResult{}, err
		}
		openID = strings.TrimSpace(got)
	}
	if openID == "" {
		return LoginResult{}, ErrInvalidCode
	}

	userID, err := s.store.EnsureUser(ctx, openID)
	if err != nil {
		return LoginResult{}, err
	}
	// 历史数据没有 owner_openid，由第一个登录用户认领，避免升级后数据看不见。
	if err := s.store.ClaimLegacyData(ctx, openID); err != nil {
		return LoginResult{}, err
	}

	token, err := newToken()
	if err != nil {
		return LoginResult{}, err
	}
	expiresAt := time.Now().UTC().Add(s.ttl)
	if err := s.store.CreateSession(ctx, token, openID, expiresAt); err != nil {
		return LoginResult{}, err
	}
	return LoginResult{Token: token, OpenID: openID, UserID: userID}, nil
}

func (s *Service) Resolve(ctx context.Context, token string) (string, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return "", ErrUnauthorized
	}
	openID, err := s.store.SessionOpenID(ctx, token)
	if err != nil {
		return "", err
	}
	if openID == "" {
		return "", ErrUnauthorized
	}
	return openID, nil
}

func (s *Service) Logout(ctx context.Context, token string) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil
	}
	return s.store.DeleteSession(ctx, token)
}

func newToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
