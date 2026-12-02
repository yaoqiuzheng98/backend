package collector

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	CrabProviderName = "crab"
	crabName         = CrabProviderName
)

type CrabOptions struct {
	BaseURL         string
	Token           string
	Timeout         time.Duration
	PageSize        int
	TaskTypes       []int
	Platform        int
	Tag             string
	RequestInterval time.Duration
}

type CrabProvider struct {
	baseURL         string
	token           string
	client          *http.Client
	pageSize        int
	taskTypes       []int
	platform        int
	tag             string
	requestInterval time.Duration

	locationsMu     sync.Mutex
	locationsLoaded bool
	locations       map[int]string
}

func NewCrabProvider(opts CrabOptions) *CrabProvider {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	pageSize := opts.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 50 {
		pageSize = 50
	}
	taskTypes := opts.TaskTypes
	if len(taskTypes) == 0 {
		taskTypes = []int{1, 2, 3}
	}
	return &CrabProvider{
		baseURL:         strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/"),
		token:           strings.TrimSpace(opts.Token),
		client:          &http.Client{Timeout: timeout},
		pageSize:        pageSize,
		taskTypes:       taskTypes,
		platform:        opts.Platform,
		tag:             strings.TrimSpace(opts.Tag),
		requestInterval: opts.RequestInterval,
	}
}

func (p *CrabProvider) Name() string {
	return crabName
}

func (p *CrabProvider) UpdateOptions(opts CrabOptions) {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	pageSize := opts.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 50 {
		pageSize = 50
	}
	taskTypes := opts.TaskTypes
	if len(taskTypes) == 0 {
		taskTypes = []int{1, 2, 3}
	}
	p.baseURL = strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	p.token = strings.TrimSpace(opts.Token)
	p.client = &http.Client{Timeout: timeout}
	p.pageSize = pageSize
	p.taskTypes = taskTypes
	p.platform = opts.Platform
	p.tag = strings.TrimSpace(opts.Tag)
	p.requestInterval = opts.RequestInterval
}

func (p *CrabProvider) FetchPage(ctx context.Context, req PageRequest) (Page, error) {
	if p.token == "" {
		return Page{}, ErrProviderDisabled
	}

	startIndex := 1
	if raw := strings.TrimSpace(req.Cursor); raw != "" {
		if value, err := strconv.Atoi(raw); err == nil && value > 0 {
			startIndex = value
		}
	}
	limit := req.Limit
	if limit <= 0 {
		limit = p.pageSize
	}
	if limit > 50 {
		limit = 50
	}

	pairs := []queryPair{
		{Key: "size", Value: strconv.Itoa(limit)},
		{Key: "start_index", Value: strconv.Itoa(startIndex)},
	}
	pairs = append(pairs, p.filterPairs(req.Filters)...)

	var resp crabListResponse
	if err := p.getJSON(ctx, "/tasks", pairs, &resp); err != nil {
		return Page{}, err
	}
	if resp.Code != 0 {
		return Page{}, fmt.Errorf("crab list code=%d msg=%s", resp.Code, resp.Msg)
	}

	items := make([]Draft, 0, len(resp.Data))
	for _, task := range resp.Data {
		if !validCrabTask(task) {
			continue
		}
		if p.platform > 0 && task.Platform != p.platform {
			continue
		}
		if !p.matchesTag(task) {
			continue
		}
		items = append(items, p.mapTask(ctx, task, true))
	}

	nextIndex := startIndex + len(resp.Data)
	hasMore := len(resp.Data) > 0
	if resp.Meta.Total > 0 {
		hasMore = hasMore && nextIndex <= resp.Meta.Total
	} else {
		// 上游没有返回 total 时，以「返回满一页」判断还有下一页。
		hasMore = hasMore && len(resp.Data) >= limit
	}
	return Page{
		Items:      items,
		NextCursor: strconv.Itoa(nextIndex),
		HasMore:    hasMore,
		Total:      resp.Meta.Total,
	}, nil
}

func (p *CrabProvider) FetchDetail(ctx context.Context, externalID string) (Draft, error) {
	if p.token == "" {
		return Draft{}, ErrProviderDisabled
	}
	externalID = strings.TrimSpace(externalID)
	if externalID == "" {
		return Draft{}, fmt.Errorf("crab detail: empty external id")
	}
	var resp crabDetailResponse
	path := "/task/" + url.PathEscape(externalID)
	// 复用小程序「复制通告」的 source，避免把采集行为记成用户浏览。
	if err := p.getJSON(ctx, path, []queryPair{{Key: "source", Value: "copy"}}, &resp); err != nil {
		return Draft{}, err
	}
	if resp.Code != 0 {
		return Draft{}, fmt.Errorf("crab detail code=%d msg=%s", resp.Code, resp.Msg)
	}
	if !validCrabTask(resp.Data) {
		return Draft{}, fmt.Errorf("crab detail: task is not available")
	}
	return p.mapTask(ctx, resp.Data, false), nil
}

func (p *CrabProvider) filterPairs(filters map[string][]string) []queryPair {
	keys := make([]string, 0, len(filters))
	for key := range filters {
		switch key {
		case "size", "start_index", "t", "sign":
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)

	pairs := make([]queryPair, 0)
	if len(filters["task_types"]) == 0 {
		for _, taskType := range p.taskTypes {
			pairs = append(pairs, queryPair{Key: "task_types", Value: strconv.Itoa(taskType)})
		}
	}
	if p.platform > 0 && len(filters["platform"]) == 0 {
		pairs = append(pairs, queryPair{Key: "platform", Value: strconv.Itoa(p.platform)})
	}
	if p.tag != "" && len(filters["tag"]) == 0 {
		pairs = append(pairs, queryPair{Key: "tag", Value: p.tag})
	}
	for _, key := range keys {
		values := filters[key]
		for _, value := range values {
			if strings.TrimSpace(value) == "" {
				continue
			}
			pairs = append(pairs, queryPair{Key: key, Value: value})
		}
	}
	return pairs
}

// matchesTag 对「探店」做客户端兜底校验。
// 列表接口在部分分页/缓存场景可能返回未按 tag 过滤的数据，不能完全信任上游筛选。
func (p *CrabProvider) matchesTag(task crabTask) bool {
	if p.tag == "" || p.tag != "探店" {
		return true
	}
	for _, domain := range task.KolDomains {
		if strings.Contains(domain, "探店") {
			return true
		}
	}
	for _, tag := range task.Tags {
		if tag == "visit_shop" || strings.Contains(tag, "探店") {
			return true
		}
	}
	return false
}

func (p *CrabProvider) getJSON(ctx context.Context, path string, pairs []queryPair, out any) error {
	if err := p.wait(ctx); err != nil {
		return err
	}
	target := buildSignedURL(p.baseURL, path, pairs, p.token)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return fmt.Errorf("crab request: %w", err)
	}
	req.Header.Set("token", p.token)
	req.Header.Set("version", "6")
	req.Header.Set("accept", "*/*")
	req.Header.Set("content-type", "application/json")
	req.Header.Set("xweb_xhr", "1")
	req.Header.Set("user-agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 MicroMessenger/7.0.20 MiniProgramEnv/Windows")

	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("crab http: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return ErrTokenInvalid
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("crab http %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out); err != nil {
		return fmt.Errorf("crab decode: %w", err)
	}
	return nil
}

type crabListResponse struct {
	Code int        `json:"code"`
	Msg  string     `json:"msg"`
	Data []crabTask `json:"data"`
	Meta crabMeta   `json:"meta"`
}

type crabDetailResponse struct {
	Code int      `json:"code"`
	Msg  string   `json:"msg"`
	Data crabTask `json:"data"`
}

type crabMeta struct {
	Total      int `json:"total"`
	Size       int `json:"size"`
	StartIndex int `json:"start_index"`
}

type crabTask struct {
	ID                string   `json:"id"`
	Location          []int    `json:"location"`
	Imgs              []string `json:"imgs"`
	WorkShareImage    string   `json:"work_share_image"`
	SnapshotURL       string   `json:"snapshot_url"`
	Title             string   `json:"title"`
	Brand             string   `json:"brand"`
	Content           string   `json:"content"`
	Brief             string   `json:"brief"`
	Capacity          int      `json:"capacity"`
	Signups           int      `json:"signups"`
	StartTime         float64  `json:"start_time"`
	EndTime           float64  `json:"end_time"`
	CloseTime         float64  `json:"close_time"`
	CreateTime        float64  `json:"create_time"`
	FansThreshold     int      `json:"fans_threshold"`
	MaxFans           int      `json:"max_fans"`
	MinReward         int      `json:"min_reward"`
	MaxReward         int      `json:"max_reward"`
	MinCommissionRate float64  `json:"min_commission_rate"`
	MaxCommissionRate float64  `json:"max_commission_rate"`
	GiveawayItem      string   `json:"giveaway_item"`
	GiveawayPrice     int      `json:"giveaway_price"`
	Platform          int      `json:"platform"`
	TaskType          int      `json:"task_type"`
	CreativeType      int      `json:"creative_type"`
	KolDomains        []string `json:"kol_domains"`
	Tags              []string `json:"tags"`
	RequiredFields    []string `json:"required_fields"`
	Country           string   `json:"country"`
	DisplayBrandInfo  bool     `json:"display_brand_info"`
	IsClosed          bool     `json:"is_closed"`
	IsBanned          bool     `json:"is_banned"`
	Removed           int      `json:"removed"`
	AuditStatus       int      `json:"audit_status"`
	Product           any      `json:"product"`
}

func validCrabTask(task crabTask) bool {
	if strings.TrimSpace(task.ID) == "" {
		return false
	}
	if task.AuditStatus > 0 && task.AuditStatus < 2 {
		return false
	}
	return !task.IsClosed && !task.IsBanned && task.Removed == 0
}

func (p *CrabProvider) mapTask(ctx context.Context, task crabTask, needsDetail bool) Draft {
	content := strings.TrimSpace(task.Content)
	if content == "" && !needsDetail {
		content = buildCrabContent(task)
	}
	summary := strings.TrimSpace(task.Brief)
	if summary == "" && content != "" {
		summary = truncateRunes(content, 200)
	}

	publishedAt := unixTimePtr(task.StartTime)
	if publishedAt == nil {
		publishedAt = unixTimePtr(task.CreateTime)
	}

	return Draft{
		ExternalID:    strings.TrimSpace(task.ID),
		Title:         strings.TrimSpace(task.Title),
		Content:       content,
		Brand:         strings.TrimSpace(task.Brand),
		Product:       crabProductName(task.Product),
		Category:      strings.Join(nonEmptyStrings(task.KolDomains), "/"),
		Audience:      crabAudience(task),
		City:          p.cityFor(ctx, task.Location),
		FansMin:       task.FansThreshold,
		FansMax:       task.MaxFans,
		ContentFormat: crabCreativeType(task.CreativeType),
		Budget:        crabBudget(task),
		Deadline:      crabDeadline(task),
		Summary:       summary,
		Tags:          crabTags(task),
		ImageURLs:     crabImageURLs(task),
		RawPayload:    crabRawPayload(task),
		PublishedAt:   publishedAt,
		NeedsDetail:   needsDetail,
	}
}

func (p *CrabProvider) wait(ctx context.Context) error {
	if p.requestInterval <= 0 {
		return nil
	}
	timer := time.NewTimer(p.requestInterval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (p *CrabProvider) ensureLocations(ctx context.Context) error {
	p.locationsMu.Lock()
	defer p.locationsMu.Unlock()
	if p.locationsLoaded {
		return nil
	}
	var resp crabLocationsResponse
	if err := p.getJSON(ctx, "/task/locations", nil, &resp); err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("crab locations code=%d msg=%s", resp.Code, resp.Msg)
	}
	locations := make(map[int]string, len(resp.Data))
	for _, location := range resp.Data {
		if location.ID > 0 && strings.TrimSpace(location.Name) != "" {
			locations[location.ID] = strings.TrimSpace(location.Name)
		}
	}
	p.locations = locations
	p.locationsLoaded = true
	return nil
}

func (p *CrabProvider) cityFor(ctx context.Context, ids []int) string {
	if len(ids) == 0 {
		return ""
	}
	if err := p.ensureLocations(ctx); err != nil {
		// 城市映射失败不影响通告入库，未知 ID 先保留数字。
		p.locations = nil
	}
	names := make([]string, 0, len(ids))
	for _, id := range ids {
		if name := p.locations[id]; name != "" {
			names = append(names, name)
		} else {
			names = append(names, strconv.Itoa(id))
		}
	}
	return strings.Join(dedupeStrings(names), "/")
}

type crabLocation struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	ParentID int    `json:"parent_id"`
}

type crabLocationsResponse struct {
	Code int            `json:"code"`
	Msg  string         `json:"msg"`
	Data []crabLocation `json:"data"`
}

// crabAudience 从供应商标签推断受众；真正的归一化由 taxonomy 层完成。
func crabAudience(task crabTask) string {
	audiences := make([]string, 0, 2)
	for _, tag := range task.Tags {
		switch tag {
		case "motherhood", "baby":
			audiences = append(audiences, "母婴")
		case "parenting", "family":
			audiences = append(audiences, "亲子")
		}
	}
	return strings.Join(dedupeStrings(audiences), "/")
}

func crabRawPayload(task crabTask) map[string]any {
	data, err := json.Marshal(task)
	if err != nil {
		return nil
	}
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil
	}
	return payload
}

func crabImageURLs(task crabTask) []string {
	urls := make([]string, 0, len(task.Imgs)+2)
	urls = append(urls, task.Imgs...)
	if strings.TrimSpace(task.WorkShareImage) != "" {
		urls = append(urls, task.WorkShareImage)
	}
	if len(urls) == 0 && strings.TrimSpace(task.SnapshotURL) != "" {
		urls = append(urls, task.SnapshotURL)
	}
	return dedupeStrings(urls)
}

func buildCrabContent(task crabTask) string {
	lines := make([]string, 0, 8)
	if title := strings.TrimSpace(task.Title); title != "" {
		lines = append(lines, title)
	}
	if brand := strings.TrimSpace(task.Brand); brand != "" {
		lines = append(lines, "品牌："+brand)
	}
	if platform := crabPlatform(task.Platform); platform != "" {
		lines = append(lines, "平台："+platform)
	}
	if len(task.KolDomains) > 0 {
		lines = append(lines, "赛道："+strings.Join(nonEmptyStrings(task.KolDomains), "、"))
	}
	if fans := crabFans(task); fans != "" {
		lines = append(lines, "粉丝："+fans)
	}
	if budget := crabBudget(task); budget != "" {
		lines = append(lines, "预算："+budget)
	}
	if deadline := crabDeadline(task); deadline != "" {
		lines = append(lines, "截止："+deadline)
	}
	return strings.Join(lines, "\n")
}

func crabPlatform(platform int) string {
	switch platform {
	case 1:
		return "小红书"
	case 2:
		return "抖音"
	case 3:
		return "微博"
	case 4:
		return "哔哩哔哩"
	case 5:
		return "快手"
	case 6:
		return "逛逛"
	case 7:
		return "视频号"
	default:
		return ""
	}
}

func crabCreativeType(creativeType int) string {
	switch creativeType {
	case 1:
		return "图文"
	case 2:
		return "视频"
	default:
		return ""
	}
}

func crabFans(task crabTask) string {
	min := task.FansThreshold
	max := task.MaxFans
	switch {
	case min > 0 && max > 0:
		return fmt.Sprintf("%d-%d", min, max)
	case min > 0:
		return fmt.Sprintf("%d+", min)
	case max > 0:
		return fmt.Sprintf("≤%d", max)
	default:
		return "不限"
	}
}

func crabBudget(task crabTask) string {
	parts := make([]string, 0, 4)
	if task.MinReward > 0 || task.MaxReward > 0 {
		switch {
		case task.MinReward > 0 && task.MaxReward > 0 && task.MinReward != task.MaxReward:
			parts = append(parts, fmt.Sprintf("%d-%d 元", task.MinReward, task.MaxReward))
		case task.MaxReward > 0:
			parts = append(parts, fmt.Sprintf("%d 元", task.MaxReward))
		default:
			parts = append(parts, fmt.Sprintf("%d 元", task.MinReward))
		}
	}
	if task.MaxCommissionRate > 0 {
		if task.MinCommissionRate > 0 && task.MinCommissionRate != task.MaxCommissionRate {
			parts = append(parts, fmt.Sprintf("佣金 %g%%-%g%%", task.MinCommissionRate, task.MaxCommissionRate))
		} else {
			parts = append(parts, fmt.Sprintf("佣金 %g%%", task.MaxCommissionRate))
		}
	}
	if item := strings.TrimSpace(task.GiveawayItem); item != "" {
		if task.GiveawayPrice > 0 {
			parts = append(parts, fmt.Sprintf("赠品：%s（价值 %d 元）", item, task.GiveawayPrice))
		} else {
			parts = append(parts, "赠品："+item)
		}
	}
	return strings.Join(parts, "；")
}

func crabDeadline(task crabTask) string {
	at := task.EndTime
	if at <= 0 {
		at = task.CloseTime
	}
	if at <= 0 {
		return ""
	}
	t := time.Unix(int64(at), 0).In(time.FixedZone("Asia/Shanghai", 8*60*60))
	if t.Year() > 3000 {
		return ""
	}
	return t.Format("2006-01-02 15:04")
}

func crabTags(task crabTask) []string {
	tags := make([]string, 0, len(task.KolDomains)+len(task.Tags)+2)
	if platform := crabPlatform(task.Platform); platform != "" {
		tags = append(tags, platform)
	}
	tags = append(tags, nonEmptyStrings(task.KolDomains)...)
	for _, raw := range task.Tags {
		raw = strings.TrimSpace(raw)
		if mapped, ok := crabTagNames[raw]; ok {
			if mapped != "" {
				tags = append(tags, mapped)
			}
			continue
		}
		if raw != "" {
			tags = append(tags, raw)
		}
	}
	if format := crabCreativeType(task.CreativeType); format != "" {
		tags = append(tags, format)
	}
	return dedupeStrings(tags)
}

var crabTagNames = map[string]string{
	"hot":           "热门",
	"family":        "家庭",
	"food":          "食品",
	"motherhood":    "母婴",
	"education":     "教育",
	"other":         "其他",
	"viewed":        "",
	"life":          "生活",
	"beauty":        "美妆",
	"fashion":       "时尚",
	"travel":        "旅行",
	"pet":           "宠物",
	"tech":          "数码",
	"fitness":       "健身",
	"home":          "家居",
	"parenting":     "育儿",
	"game":          "游戏",
	"music":         "音乐",
	"movie":         "影视",
	"study":         "学习",
	"cooking":       "美食",
	"photography":   "摄影",
	"emotion":       "情感",
	"sports":        "运动",
	"car":           "汽车",
	"finance":       "财经",
	"workplace":     "职场",
	"entertainment": "娱乐",
	"anime":         "动漫",
	"art":           "艺术",
	"dance":         "舞蹈",
	"outfit":        "穿搭",
	"skincare":      "护肤",
	"makeup":        "彩妆",
	"health":        "健康",
	"baby":          "母婴",
	"wedding":       "婚礼",
	"design":        "设计",
}

func crabProductName(product any) string {
	object, ok := product.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"name", "title", "product_name"} {
		if value, ok := object[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func nonEmptyStrings(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			out = append(out, value)
		}
	}
	return out
}

func dedupeStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func unixTimePtr(seconds float64) *time.Time {
	if seconds <= 0 {
		return nil
	}
	t := time.Unix(int64(seconds), 0).UTC()
	return &t
}

func truncateRunes(value string, limit int) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit])
}
