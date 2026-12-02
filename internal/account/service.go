package account

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"xhs-pool/internal/platform/redbook"

	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	maxAvatarBytes   = 2 << 20
	avatarPathPrefix = "/api/avatars/"
	defaultAvatarUA  = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/155.0.0.0 Safari/537.36"
)

type UserSearcher interface {
	SearchUsers(ctx context.Context, keyword string) ([]redbook.User, error)
}

type Service struct {
	store   Store
	xhs     UserSearcher
	avatars AvatarStore
	http    *http.Client
}

func NewService(store Store, xhs UserSearcher, avatars AvatarStore) *Service {
	return &Service{
		store:   store,
		xhs:     xhs,
		avatars: avatars,
		http:    &http.Client{Timeout: 15 * time.Second},
	}
}

// List 返回账号池分页列表，默认过滤已归档账号。
func (s *Service) List(ctx context.Context, owner string, query ListQuery) (ListResult, error) {
	if query.Page < 1 {
		query.Page = 1
	}
	if query.PageSize < 1 {
		query.PageSize = 20
	}
	if query.PageSize > 50 {
		query.PageSize = 50
	}

	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	items, total, err := s.store.List(queryCtx, owner, query)
	if err != nil {
		return ListResult{}, err
	}

	public := make([]PublicAccount, 0, len(items))
	for i := range items {
		public = append(public, items[i].Public())
	}
	return ListResult{
		Items:    public,
		Total:    total,
		Page:     query.Page,
		PageSize: query.PageSize,
	}, nil
}

// Match 按通告门槛筛选账号池，只返回活跃账号。
func (s *Service) Match(ctx context.Context, owner string, query MatchQuery) (MatchResult, error) {
	query.Audience = normalizeMatchAudience(query.Audience)
	query.CityTier = normalizeMatchCityTier(query.CityTier)
	if query.Limit < 1 || query.Limit > 50 {
		query.Limit = 50
	}

	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	items, total, err := s.store.Match(queryCtx, owner, query)
	if err != nil {
		return MatchResult{}, err
	}

	public := make([]PublicAccount, 0, len(items))
	for i := range items {
		public = append(public, items[i].Public())
	}
	return MatchResult{Items: public, Total: total}, nil
}

// ActiveForMatch 返回当前用户所有活跃账号，用于通告列表「有匹配账号」筛选。
func (s *Service) ActiveForMatch(ctx context.Context, owner string) ([]PublicAccount, error) {
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	items, err := s.store.ListActiveForMatch(queryCtx, owner)
	if err != nil {
		return nil, err
	}

	public := make([]PublicAccount, 0, len(items))
	for i := range items {
		public = append(public, items[i].Public())
	}
	return public, nil
}

// IsActive 判断账号是否存在且处于 active 状态。
func (s *Service) IsActive(ctx context.Context, owner, id string) (bool, error) {
	objectID, err := bson.ObjectIDFromHex(strings.TrimSpace(id))
	if err != nil {
		return false, nil
	}
	queryCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return s.store.IsActive(queryCtx, owner, objectID)
}

// Get 返回账号详情，xsec_token 等敏感字段不会出现在公开结构里。
func (s *Service) Get(ctx context.Context, owner, id string) (PublicAccount, error) {
	objectID, err := bson.ObjectIDFromHex(strings.TrimSpace(id))
	if err != nil {
		return PublicAccount{}, ErrNotFound
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	account, err := s.store.Get(queryCtx, owner, objectID)
	if err != nil {
		return PublicAccount{}, err
	}
	return account.Public(), nil
}

// Update 修改账号资料；只允许白名单字段，名称不能为空。
func (s *Service) Update(ctx context.Context, owner, id string, input UpdateInput) (PublicAccount, error) {
	objectID, err := bson.ObjectIDFromHex(strings.TrimSpace(id))
	if err != nil {
		return PublicAccount{}, ErrNotFound
	}

	fields := bson.M{}
	if input.Name != nil {
		name := strings.TrimSpace(*input.Name)
		if name == "" {
			return PublicAccount{}, ErrNameRequired
		}
		if len([]rune(name)) > 64 {
			return PublicAccount{}, ErrFieldTooLong
		}
		fields["name"] = name
	}
	if input.Category != nil {
		value := strings.TrimSpace(*input.Category)
		if len([]rune(value)) > 30 {
			return PublicAccount{}, ErrFieldTooLong
		}
		fields["category"] = value
	}
	if input.Audience != nil {
		value := strings.TrimSpace(*input.Audience)
		if len([]rune(value)) > 30 {
			return PublicAccount{}, ErrFieldTooLong
		}
		fields["audience"] = value
	}
	if input.CityTier != nil {
		value := strings.TrimSpace(*input.CityTier)
		if len([]rune(value)) > 30 {
			return PublicAccount{}, ErrFieldTooLong
		}
		fields["city_tier"] = value
	}
	if input.Tags != nil {
		tags, err := sanitizeAccountTags(*input.Tags)
		if err != nil {
			return PublicAccount{}, err
		}
		fields["tags"] = tags
	}
	if input.Note != nil {
		note := strings.TrimSpace(*input.Note)
		if len([]rune(note)) > 500 {
			return PublicAccount{}, ErrFieldTooLong
		}
		fields["note"] = note
	}

	if len(fields) == 0 {
		return s.Get(ctx, owner, id)
	}

	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	account, err := s.store.Update(queryCtx, owner, objectID, fields)
	if err != nil {
		return PublicAccount{}, err
	}
	return account.Public(), nil
}

// Delete 物理删除账号，并清理头像二进制。
// 报名和日程记录由调用方在删除账号前清理。
func (s *Service) Delete(ctx context.Context, owner, id string) error {
	objectID, err := bson.ObjectIDFromHex(strings.TrimSpace(id))
	if err != nil {
		return ErrNotFound
	}

	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	item, err := s.store.Delete(queryCtx, owner, objectID)
	cancel()
	if err != nil {
		return err
	}

	if s.avatars != nil && !item.AvatarFileID.IsZero() {
		avatarCtx, cancelAvatar := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancelAvatar()
		if err := s.avatars.Delete(avatarCtx, item.AvatarFileID); err != nil {
			log.Printf("[account] delete avatar %s: %v", item.AvatarFileID.Hex(), err)
		}
	}
	return nil
}

func sanitizeAccountTags(tags []string) ([]string, error) {
	out := make([]string, 0, len(tags))
	seen := make(map[string]struct{}, len(tags))
	for _, raw := range tags {
		tag := strings.TrimSpace(raw)
		if tag == "" {
			continue
		}
		if len([]rune(tag)) > 20 {
			return nil, ErrFieldTooLong
		}
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		out = append(out, tag)
		if len(out) > 10 {
			return nil, ErrTooManyTags
		}
	}
	return out, nil
}

// GetByIDs 按账号 ID 批量查询公开信息，用于日程关联。
func (s *Service) GetByIDs(ctx context.Context, owner string, ids []string) ([]PublicAccount, error) {
	objectIDs := make([]bson.ObjectID, 0, len(ids))
	for _, raw := range ids {
		id, err := bson.ObjectIDFromHex(strings.TrimSpace(raw))
		if err == nil {
			objectIDs = append(objectIDs, id)
		}
	}
	if len(objectIDs) == 0 {
		return []PublicAccount{}, nil
	}

	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	items, err := s.store.FindByIDs(queryCtx, owner, objectIDs)
	if err != nil {
		return nil, err
	}
	public := make([]PublicAccount, 0, len(items))
	for i := range items {
		public = append(public, items[i].Public())
	}
	return public, nil
}

// SyncTargets 返回当前用户所有未归档账号，供一键同步任务顺序执行。
func (s *Service) SyncTargets(ctx context.Context, owner string) ([]PublicAccount, error) {
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	items, err := s.store.ListForSync(queryCtx, owner)
	if err != nil {
		return nil, err
	}
	public := make([]PublicAccount, 0, len(items))
	for i := range items {
		public = append(public, items[i].Public())
	}
	return public, nil
}

// SyncAccount 按 red_id 重新搜索并刷新单个账号的快照。
func (s *Service) SyncAccount(ctx context.Context, owner, id string) (PublicAccount, error) {
	objectID, err := bson.ObjectIDFromHex(strings.TrimSpace(id))
	if err != nil {
		return PublicAccount{}, ErrNotFound
	}

	queryCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	acc, err := s.store.Get(queryCtx, owner, objectID)
	if err != nil {
		return PublicAccount{}, err
	}

	users, err := s.searchUsersWithRetry(queryCtx, acc.RedID)
	if err != nil {
		return PublicAccount{}, &UpstreamError{Err: err}
	}

	selected := findUser(users, acc.UserID)
	if selected == nil {
		selected = findUserByRedID(users, acc.RedID)
	}
	if selected == nil {
		return PublicAccount{}, fmt.Errorf("account not found in search results: red_id=%s users=%d", acc.RedID, len(users))
	}

	now := time.Now().UTC()
	fields := bson.M{
		"fans":             ParseFans(selected.Fans),
		"note_count":       int(selected.NoteCount),
		"last_synced_at":   now,
		"token_updated_at": now,
		"xsec_source":      "pc_search",
	}
	if selected.Name != "" {
		fields["name"] = selected.Name
	}
	if selected.XsecToken != "" {
		fields["xsec_token"] = selected.XsecToken
	}

	var oldAvatarID bson.ObjectID
	if s.avatars != nil && selected.Image != "" && selected.Image != acc.AvatarSourceURL {
		fileID, contentType, size, avatarErr := s.saveAvatar(queryCtx, selected.Image)
		if avatarErr != nil {
			log.Printf("[account] sync avatar failed user_id=%s: %v", selected.ID, avatarErr)
		} else {
			oldAvatarID = acc.AvatarFileID
			fields["avatar"] = avatarPathPrefix + fileID.Hex()
			fields["avatar_file_id"] = fileID
			fields["avatar_source_url"] = selected.Image
			fields["avatar_content_type"] = contentType
			fields["avatar_size"] = size
			fields["avatar_updated_at"] = now
		}
	}

	updated, err := s.store.Update(queryCtx, owner, objectID, fields)
	if err != nil {
		return PublicAccount{}, err
	}
	if !oldAvatarID.IsZero() {
		s.deleteAvatar(oldAvatarID)
	}
	return updated.Public(), nil
}

// searchUsersWithRetry 对空结果或上游抖动重试一次，减少搜索偶发失败。
func (s *Service) searchUsersWithRetry(ctx context.Context, keyword string) ([]redbook.User, error) {
	users, err := s.xhs.SearchUsers(ctx, keyword)
	if err == nil && len(users) > 0 {
		return users, nil
	}
	select {
	case <-ctx.Done():
		if err != nil {
			return nil, err
		}
		return users, ctx.Err()
	case <-time.After(400 * time.Millisecond):
	}
	retryUsers, retryErr := s.xhs.SearchUsers(ctx, keyword)
	if retryErr != nil {
		if err != nil {
			return nil, err
		}
		return nil, retryErr
	}
	return retryUsers, nil
}

// Search 按小红书号搜索用户，只返回可导入的安全字段。
func (s *Service) Search(ctx context.Context, redID string) ([]SearchCandidate, error) {
	queryCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	users, err := s.searchUsersWithRetry(queryCtx, strings.TrimSpace(redID))
	if err != nil {
		return nil, &UpstreamError{Err: err}
	}
	return buildCandidates(users, redID), nil
}

// Import 重新搜索并导入指定 user_id 的账号，避免信任客户端传来的粉丝数等快照。
func (s *Service) Import(ctx context.Context, owner, userID, redID string) (PublicAccount, error) {
	userID = strings.TrimSpace(userID)
	redID = strings.TrimSpace(redID)

	queryCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	users, err := s.searchUsersWithRetry(queryCtx, redID)
	if err != nil {
		return PublicAccount{}, &UpstreamError{Err: err}
	}

	selected := findUser(users, userID)
	if selected == nil {
		return PublicAccount{}, ErrNotFound
	}

	accountRedID := selected.RedID
	if accountRedID == "" {
		accountRedID = redID
	}

	existing, err := s.store.FindExisting(queryCtx, owner, accountRedID, selected.ID)
	if err != nil {
		return PublicAccount{}, err
	}
	if existing != nil {
		return PublicAccount{}, &AlreadyImportedError{AccountID: existing.ID.Hex()}
	}

	now := time.Now().UTC()
	name := selected.Name
	if name == "" {
		name = "未命名"
	}

	avatarURL := selected.Image
	var avatarFileID bson.ObjectID
	var avatarSourceURL, avatarContentType string
	var avatarSize int
	var avatarUpdatedAt *time.Time

	if s.avatars != nil && avatarURL != "" {
		fileID, contentType, size, err := s.saveAvatar(queryCtx, avatarURL)
		if err != nil {
			log.Printf("[account] save avatar failed user_id=%s: %v", selected.ID, err)
		} else {
			avatarFileID = fileID
			avatarSourceURL = avatarURL
			avatarContentType = contentType
			avatarSize = size
			avatarUpdatedAt = &now
			avatarURL = avatarPathPrefix + fileID.Hex()
		}
	}

	acc := &Account{
		OwnerOpenID:       owner,
		RedID:             accountRedID,
		UserID:            selected.ID,
		Name:              name,
		Avatar:            avatarURL,
		AvatarFileID:      avatarFileID,
		AvatarSourceURL:   avatarSourceURL,
		AvatarContentType: avatarContentType,
		AvatarSize:        avatarSize,
		AvatarUpdatedAt:   avatarUpdatedAt,
		Fans:              ParseFans(selected.Fans),
		NoteCount:         int(selected.NoteCount),
		XsecToken:         selected.XsecToken,
		XsecSource:        "pc_search",
		TokenUpdatedAt:    now,
		Status:            "active",
		Source:            "import",
		LastSyncedAt:      &now,
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	if err := s.store.Insert(queryCtx, acc); err != nil {
		s.deleteAvatar(avatarFileID)
		if errors.Is(err, ErrDuplicate) {
			if existing, findErr := s.store.FindExisting(queryCtx, owner, accountRedID, selected.ID); findErr == nil && existing != nil {
				return PublicAccount{}, &AlreadyImportedError{AccountID: existing.ID.Hex()}
			}
			return PublicAccount{}, &AlreadyImportedError{}
		}
		return PublicAccount{}, err
	}
	return acc.Public(), nil
}

func (s *Service) GetAvatar(ctx context.Context, id bson.ObjectID) (*Avatar, error) {
	if s.avatars == nil {
		return nil, ErrAvatarNotFound
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return s.avatars.Get(queryCtx, id)
}

func (s *Service) saveAvatar(ctx context.Context, url string) (bson.ObjectID, string, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return bson.NilObjectID, "", 0, err
	}
	req.Header.Set("User-Agent", defaultAvatarUA)
	req.Header.Set("Referer", "https://www.xiaohongshu.com/")

	resp, err := s.http.Do(req)
	if err != nil {
		return bson.NilObjectID, "", 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return bson.NilObjectID, "", 0, errors.New("avatar HTTP " + resp.Status)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAvatarBytes+1))
	if err != nil {
		return bson.NilObjectID, "", 0, err
	}
	if len(data) == 0 {
		return bson.NilObjectID, "", 0, errors.New("avatar is empty")
	}
	if len(data) > maxAvatarBytes {
		return bson.NilObjectID, "", 0, errors.New("avatar exceeds 2MB")
	}

	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}
	if !strings.HasPrefix(contentType, "image/") {
		return bson.NilObjectID, "", 0, errors.New("avatar is not an image: " + contentType)
	}

	fileID, err := s.avatars.Save(ctx, data, contentType, url)
	if err != nil {
		return bson.NilObjectID, "", 0, err
	}
	return fileID, contentType, len(data), nil
}

func (s *Service) deleteAvatar(id bson.ObjectID) {
	if s.avatars == nil || id.IsZero() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.avatars.Delete(ctx, id)
}

func buildCandidates(users []redbook.User, keyword string) []SearchCandidate {
	keyword = strings.TrimSpace(keyword)
	seen := make(map[string]struct{}, len(users))
	out := make([]SearchCandidate, 0, len(users))

	for _, u := range users {
		if u.ID == "" || u.RedID == "" {
			continue
		}
		if _, ok := seen[u.ID]; ok {
			continue
		}
		seen[u.ID] = struct{}{}
		out = append(out, SearchCandidate{
			UserID:    u.ID,
			RedID:     u.RedID,
			Name:      u.Name,
			Avatar:    u.Image,
			Fans:      ParseFans(u.Fans),
			NoteCount: int(u.NoteCount),
			Exact:     u.Exact || u.RedID == keyword || u.Name == keyword,
		})
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Exact != out[j].Exact {
			return out[i].Exact
		}
		if out[i].Fans != out[j].Fans {
			return out[i].Fans > out[j].Fans
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func findUser(users []redbook.User, userID string) *redbook.User {
	for i := range users {
		if users[i].ID == userID {
			return &users[i]
		}
	}
	return nil
}

func findUserByRedID(users []redbook.User, redID string) *redbook.User {
	for i := range users {
		if users[i].RedID == redID {
			return &users[i]
		}
	}
	return nil
}
