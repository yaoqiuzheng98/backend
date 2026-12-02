package taxonomy

import (
	"context"
	"strings"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type Service struct {
	store Store

	mu       sync.RWMutex
	entries  map[string][]Entry
	exact    map[string]map[string]Entry
	matchers map[string][]matcher
	loadedAt time.Time
	ttl      time.Duration
}

func NewService(store Store) *Service {
	return &Service{
		store: store,
		ttl:   5 * time.Minute,
	}
}

func (s *Service) EnsureIndexes(ctx context.Context) error {
	return s.store.EnsureIndexes(ctx)
}

func (s *Service) Seed(ctx context.Context) error {
	if err := s.store.Seed(ctx, SeedEntries()); err != nil {
		return err
	}
	s.Invalidate()
	return nil
}

func (s *Service) Invalidate() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadedAt = time.Time{}
}

func (s *Service) ensureLoaded(ctx context.Context) {
	s.mu.RLock()
	loaded := s.entries != nil && time.Since(s.loadedAt) < s.ttl
	s.mu.RUnlock()
	if loaded {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entries != nil && time.Since(s.loadedAt) < s.ttl {
		return
	}

	items, err := s.store.ListAll(ctx, false)
	if err != nil {
		// 字典加载失败时保留旧缓存；没有旧缓存则后续调用走原始值。
		s.loadedAt = time.Now().Add(-s.ttl)
		return
	}

	entries := make(map[string][]Entry)
	for _, item := range items {
		entries[item.Kind] = append(entries[item.Kind], item)
	}
	exact := make(map[string]map[string]Entry, len(entries))
	matchers := make(map[string][]matcher, len(entries))
	for kind, values := range entries {
		exact[kind], matchers[kind] = buildMatchers(values, kind)
	}
	s.entries = entries
	s.exact = exact
	s.matchers = matchers
	s.loadedAt = time.Now()
}

func (s *Service) Normalize(ctx context.Context, kind, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || !ValidKind(kind) {
		return raw
	}
	s.ensureLoaded(ctx)
	s.mu.RLock()
	exact := s.exact[kind]
	list := s.matchers[kind]
	s.mu.RUnlock()
	return normalizeWithMatchers(kind, raw, exact, list)
}

func (s *Service) Brand(ctx context.Context, raw string) string {
	return s.Normalize(ctx, KindBrand, raw)
}

func (s *Service) Category(ctx context.Context, raw string) string {
	normalized := s.Normalize(ctx, KindCategory, raw)
	if normalized == "" {
		return ""
	}
	s.ensureLoaded(ctx)
	s.mu.RLock()
	categoryExact := s.exact[KindCategory]
	categoryMatchers := s.matchers[KindCategory]
	regionExact := s.exact[KindRegion]
	regionMatchers := s.matchers[KindRegion]
	s.mu.RUnlock()

	out := make([]string, 0)
	seen := make(map[string]bool)
	for _, token := range splitValues(normalized) {
		if _, ok := matchToken(KindCategory, token, categoryExact, categoryMatchers); !ok {
			// 供应商有时把城市写进赛道，例如 探店/深圳沙井；能识别成地区就丢弃。
			if _, isRegion := matchToken(KindRegion, token, regionExact, regionMatchers); isRegion {
				continue
			}
		}
		if seen[token] {
			continue
		}
		seen[token] = true
		out = append(out, token)
	}
	return strings.Join(out, "/")
}

func (s *Service) Audience(ctx context.Context, raw string) string {
	return s.Normalize(ctx, KindAudience, raw)
}

func (s *Service) City(ctx context.Context, raw string) string {
	return s.Normalize(ctx, KindRegion, raw)
}

func (s *Service) ContentFormat(ctx context.Context, raw string) string {
	return s.Normalize(ctx, KindContentFormat, raw)
}

// CityTier 优先从地区反推城市等级；没有地区命中时再按城市等级字典归一化。
func (s *Service) CityTier(ctx context.Context, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	s.ensureLoaded(ctx)
	s.mu.RLock()
	regionExact := s.exact[KindRegion]
	regionMatchers := s.matchers[KindRegion]
	tierExact := s.exact[KindCityTier]
	tierMatchers := s.matchers[KindCityTier]
	s.mu.RUnlock()

	tiers := make([]string, 0, len(splitValues(raw)))
	for _, token := range splitValues(raw) {
		if entry, ok := matchToken(KindRegion, token, regionExact, regionMatchers); ok && entry.CityTier != "" {
			tiers = append(tiers, entry.CityTier)
			continue
		}
		if entry, ok := matchToken(KindCityTier, token, tierExact, tierMatchers); ok {
			tiers = append(tiers, entry.Name)
		}
	}
	return strings.Join(sortTiers(tiers), "/")
}

func (s *Service) Names(ctx context.Context, kind string) ([]string, error) {
	items, err := s.store.List(ctx, kind, false)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(items))
	for _, item := range items {
		names = append(names, item.Name)
	}
	return names, nil
}

func (s *Service) List(ctx context.Context, kind string, includeDisabled bool) ([]Entry, error) {
	return s.store.List(ctx, kind, includeDisabled)
}

func (s *Service) ListAll(ctx context.Context, includeDisabled bool) ([]Entry, error) {
	return s.store.ListAll(ctx, includeDisabled)
}

func (s *Service) Get(ctx context.Context, id bson.ObjectID) (*Entry, error) {
	return s.store.Get(ctx, id)
}

func (s *Service) Upsert(ctx context.Context, entry *Entry) error {
	if err := s.store.Upsert(ctx, entry); err != nil {
		return err
	}
	s.Invalidate()
	return nil
}

func (s *Service) SetEnabled(ctx context.Context, id bson.ObjectID, enabled bool) error {
	if err := s.store.SetEnabled(ctx, id, enabled); err != nil {
		return err
	}
	s.Invalidate()
	return nil
}
