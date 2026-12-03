package collector

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	TungeaProviderName = "tungea"

	tungeaDefaultBaseURL = "https://api-portal.tungea.com"
	tungeaPagePath       = "/portal/notice/page"
	tungeaDetailPath     = "/portal/notice/detail"
)

const (
	tungeaUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/144.0.0.0 Safari/537.36 MicroMessenger/7.0.20.1781(0x6700143B) NetType/WIFI MiniProgramEnv/Windows WindowsWechat/WMPF WindowsWechat(0x63090a13) UnifiedPCWindowsWechat(0xf254210b) XWEB/26318"
	tungeaReferer   = "https://servicewechat.com/wx34b3eb85f2615941/144/page-frame.html"
)

var tungeaShanghai = time.FixedZone("Asia/Shanghai", 8*60*60)

type TungeaOptions struct {
	BaseURL         string
	Token           string
	Timeout         time.Duration
	PageSize        int
	RequestInterval time.Duration
	FetchDetail     bool
	DownloadImages  bool
}

type TungeaProvider struct {
	baseURL         string
	token           string
	client          *http.Client
	pageSize        int
	requestInterval time.Duration
	fetchDetail     bool
	downloadImages  bool
}

func NewTungeaProvider(opts TungeaOptions) *TungeaProvider {
	p := &TungeaProvider{}
	p.UpdateOptions(opts)
	return p
}

func (p *TungeaProvider) Name() string {
	return TungeaProviderName
}

func (p *TungeaProvider) UpdateOptions(opts TungeaOptions) {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	pageSize := opts.PageSize
	if pageSize <= 0 {
		pageSize = 50
	}
	if pageSize > 50 {
		pageSize = 50
	}
	baseURL := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if baseURL == "" {
		baseURL = tungeaDefaultBaseURL
	}
	p.baseURL = baseURL
	p.token = strings.TrimSpace(opts.Token)
	p.client = &http.Client{Timeout: timeout}
	p.pageSize = pageSize
	p.requestInterval = opts.RequestInterval
	p.fetchDetail = opts.FetchDetail
	p.downloadImages = opts.DownloadImages
}

type tungeaPageRequest struct {
	NoticeType          string   `json:"noticeType"`
	NoticePlatformTypes []string `json:"noticePlatformTypes"`
	IsShowHomepage      bool     `json:"isShowHomepage"`
	ShowLowQuality      bool     `json:"showLowQuality"`
}

type tungeaListResponse struct {
	Code    int               `json:"code"`
	Message string            `json:"message"`
	Data    []json.RawMessage `json:"data"`
	Total   int               `json:"total"`
}

type tungeaDetailResponse struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

type tungeaNotice struct {
	ID                  string   `json:"id"`
	NoticeNo            string   `json:"noticeNo"`
	Title               string   `json:"title"`
	CoverImage          string   `json:"coverImage"`
	Requirements        string   `json:"requirements"`
	RequirementsImages  string   `json:"requirementsImages"`
	MinFans             int      `json:"minFans"`
	MaxFans             int      `json:"maxFans"`
	MinPaymentAmount    float64  `json:"minPaymentAmount"`
	MaxPaymentAmount    float64  `json:"maxPaymentAmount"`
	MinCommissionRate   float64  `json:"minCommissionRate"`
	MaxCommissionRate   float64  `json:"maxCommissionRate"`
	PaymentType         string   `json:"paymentType"`
	TaskModel           string   `json:"taskModel"`
	Deadline            string   `json:"deadline"`
	Tags                string   `json:"tags"`
	NoticeType          string   `json:"noticeType"`
	Status              string   `json:"status"`
	Deleted             *bool    `json:"deleted"`
	IsShowHomepage      *bool    `json:"isShowHomepage"`
	IsLowQuality        *bool    `json:"isLowQuality"`
	NoticePlatformTypes []string `json:"noticePlatformTypes"`
	NoticeCities        []string `json:"noticeCities"`
	CitiesStr           string   `json:"citiesStr"`
	CreateTime          string   `json:"createTime"`
	CollectTime         string   `json:"collectTime"`
	UserPhone           string   `json:"userPhone"`
	UserNickname        string   `json:"userNickname"`
	SourcePlatform      string   `json:"sourcePlatform"`
	ApplyLink           string   `json:"applyLink"`
	ApplyDomain         string   `json:"applyDomain"`
}

func (p *TungeaProvider) FetchPage(ctx context.Context, req PageRequest) (Page, error) {
	pageNum := 1
	if raw := strings.TrimSpace(req.Cursor); raw != "" {
		if value, err := strconv.Atoi(raw); err == nil && value > 0 {
			pageNum = value
		}
	}
	limit := req.Limit
	if limit <= 0 {
		limit = p.pageSize
	}
	if limit > 50 {
		limit = 50
	}

	body, err := json.Marshal(tungeaPageRequest{
		NoticeType:          "REAL",
		NoticePlatformTypes: []string{"XIAOHONGSHU"},
		IsShowHomepage:      true,
		ShowLowQuality:      false,
	})
	if err != nil {
		return Page{}, fmt.Errorf("tungea list body: %w", err)
	}

	query := url.Values{}
	query.Set("pageNum", strconv.Itoa(pageNum))
	query.Set("pageSize", strconv.Itoa(limit))

	var resp tungeaListResponse
	if err := p.doJSON(ctx, http.MethodPost, tungeaPagePath, query, body, false, &resp); err != nil {
		return Page{}, err
	}
	if resp.Code != 200 {
		if resp.Code == http.StatusUnauthorized || resp.Code == http.StatusForbidden {
			return Page{}, ErrTokenInvalid
		}
		return Page{}, fmt.Errorf("tungea list code=%d message=%s", resp.Code, resp.Message)
	}

	items := make([]Draft, 0, len(resp.Data))
	for _, raw := range resp.Data {
		draft, ok := p.mapNotice(raw)
		if !ok {
			continue
		}
		items = append(items, draft)
	}

	hasMore := len(resp.Data) > 0
	if resp.Total > 0 {
		hasMore = hasMore && pageNum*limit < resp.Total
	}
	return Page{
		Items:      items,
		NextCursor: strconv.Itoa(pageNum + 1),
		HasMore:    hasMore,
		Total:      resp.Total,
	}, nil
}

func (p *TungeaProvider) FetchDetail(ctx context.Context, externalID string) (Draft, error) {
	if strings.TrimSpace(p.token) == "" {
		return Draft{}, fmt.Errorf("tungea detail: %w", ErrProviderDisabled)
	}
	externalID = strings.TrimSpace(externalID)
	if externalID == "" {
		return Draft{}, fmt.Errorf("tungea detail: empty external id")
	}

	query := url.Values{}
	query.Set("id", externalID)

	var resp tungeaDetailResponse
	if err := p.doJSON(ctx, http.MethodGet, tungeaDetailPath, query, nil, true, &resp); err != nil {
		return Draft{}, err
	}
	if resp.Code != 200 {
		if resp.Code == http.StatusUnauthorized || resp.Code == http.StatusForbidden {
			return Draft{}, ErrTokenInvalid
		}
		return Draft{}, fmt.Errorf("tungea detail code=%d message=%s", resp.Code, resp.Message)
	}
	if len(resp.Data) == 0 || string(resp.Data) == "null" {
		return Draft{}, fmt.Errorf("tungea detail %s: empty data", externalID)
	}
	draft, ok := p.mapNotice(resp.Data)
	if !ok {
		return Draft{}, fmt.Errorf("tungea detail %s: notice is not available", externalID)
	}
	draft.NeedsDetail = false
	return draft, nil
}

func (p *TungeaProvider) mapNotice(raw json.RawMessage) (Draft, bool) {
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return Draft{}, false
	}
	var item tungeaNotice
	if err := json.Unmarshal(raw, &item); err != nil {
		return Draft{}, false
	}
	if !validTungeaNotice(item) {
		return Draft{}, false
	}

	tags := parseTungeaStringArray(item.Tags)
	cities := tungeaCities(item)
	content := strings.TrimSpace(item.Requirements)
	if content == "" {
		content = buildTungeaContent(item, tags, cities)
	}
	summary := truncateRunes(content, 200)

	needsDetail := p.fetchDetail && p.token != ""
	if !needsDetail && p.token != "" && strings.TrimSpace(item.Requirements) == "" {
		needsDetail = true
	}

	publishedAt := parseTungeaTime(item.CreateTime)
	if publishedAt == nil {
		publishedAt = parseTungeaTime(item.CollectTime)
	}

	imageURLs := []string(nil)
	if p.downloadImages {
		imageURLs = tungeaImageURLs(item)
	}

	rawPayload := tungeaRawPayload(payload)

	return Draft{
		ExternalID:    strings.TrimSpace(item.ID),
		Title:         strings.TrimSpace(item.Title),
		Content:       content,
		Brand:         tungeaBrand(content),
		Product:       "",
		Category:      tungeaCategory(tags, strings.TrimSpace(item.Title+"\n"+content)),
		Audience:      "",
		City:          cities,
		CityTier:      "",
		FansMin:       nonNegativeInt(item.MinFans),
		FansMax:       nonNegativeInt(item.MaxFans),
		ContentFormat: tungeaContentFormat(content),
		Budget:        tungeaBudget(item),
		Deadline:      tungeaDeadline(item.Deadline),
		Contact:       "",
		Summary:       summary,
		Tags:          tungeaTags(item, tags),
		Link:          tungeaLink(item),
		ImageURLs:     imageURLs,
		RawPayload:    rawPayload,
		PublishedAt:   publishedAt,
		NeedsDetail:   needsDetail,
		SkipImageSync: !p.downloadImages,
	}, true
}

func (p *TungeaProvider) doJSON(ctx context.Context, method, path string, query url.Values, body []byte, auth bool, out any) error {
	if err := p.wait(ctx); err != nil {
		return err
	}
	target := p.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}

	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return fmt.Errorf("tungea request: %w", err)
	}
	req.Header.Set("platform", "mp-weixin")
	req.Header.Set("xweb_xhr", "1")
	req.Header.Set("content-type", "application/json;charset=UTF-8")
	req.Header.Set("accept", "*/*")
	req.Header.Set("user-agent", tungeaUserAgent)
	req.Header.Set("referer", tungeaReferer)
	req.Header.Set("sec-fetch-site", "cross-site")
	req.Header.Set("sec-fetch-mode", "cors")
	req.Header.Set("sec-fetch-dest", "empty")
	req.Header.Set("accept-language", "zh-CN,zh;q=0.9")
	if auth && p.token != "" {
		req.Header.Set("authorization", "Bearer "+p.token)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("tungea http: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return ErrTokenInvalid
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		preview, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("tungea http %d: %s", resp.StatusCode, strings.TrimSpace(string(preview)))
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out); err != nil {
		return fmt.Errorf("tungea decode: %w", err)
	}
	return nil
}

func (p *TungeaProvider) wait(ctx context.Context) error {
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

func validTungeaNotice(item tungeaNotice) bool {
	if strings.TrimSpace(item.ID) == "" {
		return false
	}
	if item.Deleted != nil && *item.Deleted {
		return false
	}
	if item.IsLowQuality != nil && *item.IsLowQuality {
		return false
	}
	if item.IsShowHomepage != nil && !*item.IsShowHomepage {
		return false
	}
	if status := strings.TrimSpace(item.Status); status != "" && status != "ONLINE" {
		return false
	}
	if noticeType := strings.TrimSpace(item.NoticeType); noticeType != "" && noticeType != "REAL" {
		return false
	}
	if len(item.NoticePlatformTypes) > 0 && !containsFold(item.NoticePlatformTypes, "XIAOHONGSHU") {
		return false
	}
	return strings.TrimSpace(item.Title) != "" || strings.TrimSpace(item.Requirements) != ""
}

func containsFold(values []string, target string) bool {
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), target) {
			return true
		}
	}
	return false
}

func nonNegativeInt(value int) int {
	if value < 0 {
		return 0
	}
	return value
}

func parseTungeaStringArray(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var values []string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		values = strings.FieldsFunc(raw, func(r rune) bool {
			switch r {
			case ',', '，', '/', '\n', '\r':
				return true
			default:
				return false
			}
		})
	}
	return dedupeStrings(nonEmptyStrings(values))
}

func tungeaCities(item tungeaNotice) string {
	cities := nonEmptyStrings(item.NoticeCities)
	if len(cities) == 0 && strings.TrimSpace(item.CitiesStr) != "" {
		cities = strings.FieldsFunc(item.CitiesStr, func(r rune) bool {
			switch r {
			case '/', ',', '，', '、':
				return true
			default:
				return false
			}
		})
	}
	return strings.Join(dedupeStrings(cities), "/")
}

func buildTungeaContent(item tungeaNotice, tags []string, cities string) string {
	lines := make([]string, 0, 8)
	if title := strings.TrimSpace(item.Title); title != "" {
		lines = append(lines, title)
	}
	if platform := strings.TrimSpace(item.SourcePlatform); platform != "" {
		lines = append(lines, "来源："+platform)
	}
	lines = append(lines, "平台：小红书")
	if fans := tungeaFansLabel(item.MinFans, item.MaxFans); fans != "" {
		lines = append(lines, "粉丝："+fans)
	}
	if budget := tungeaBudget(item); budget != "" {
		lines = append(lines, "预算："+budget)
	}
	if deadline := tungeaDeadline(item.Deadline); deadline != "" {
		lines = append(lines, "截止："+deadline)
	}
	if cities != "" {
		lines = append(lines, "城市："+cities)
	}
	if len(tags) > 0 {
		lines = append(lines, "标签："+strings.Join(tags, "、"))
	}
	return strings.Join(lines, "\n")
}

func tungeaFansLabel(min, max int) string {
	switch {
	case min > 0 && max > 0 && min != max:
		return fmt.Sprintf("%d-%d", min, max)
	case min > 0 && max > 0:
		return strconv.Itoa(min)
	case min > 0:
		return fmt.Sprintf("%d+", min)
	case max > 0:
		return fmt.Sprintf("≤%d", max)
	default:
		return "不限"
	}
}

func tungeaBudget(item tungeaNotice) string {
	parts := make([]string, 0, 3)
	cash := formatTungeaAmount(item.MinPaymentAmount, item.MaxPaymentAmount)
	switch strings.ToUpper(strings.TrimSpace(item.PaymentType)) {
	case "REPLACE":
		parts = append(parts, "置换")
	case "UNLIMITED":
		parts = append(parts, "不限")
	case "FEE":
		if cash != "" {
			parts = append(parts, cash)
		} else {
			parts = append(parts, "费用面议")
		}
	case "SELF":
		if cash != "" {
			parts = append(parts, "自报价 "+cash)
		} else {
			parts = append(parts, "自报价")
		}
	default:
		if cash != "" {
			parts = append(parts, cash)
		}
	}
	if strings.EqualFold(strings.TrimSpace(item.TaskModel), "FANS_LADDER") {
		parts = append(parts, "粉丝阶梯")
	}
	parts = appendTungeaCommission(parts, item.MinCommissionRate, item.MaxCommissionRate)
	if len(parts) > 0 {
		return strings.Join(parts, "；")
	}
	return "面议"
}

func formatTungeaAmount(min, max float64) string {
	min = maxFloat(min, 0)
	max = maxFloat(max, 0)
	switch {
	case min > 0 && max > 0 && min != max:
		return fmt.Sprintf("%s-%s 元", formatTungeaNumber(min), formatTungeaNumber(max))
	case min > 0 && max > 0:
		return fmt.Sprintf("%s 元", formatTungeaNumber(min))
	case max > 0:
		return fmt.Sprintf("最高 %s 元", formatTungeaNumber(max))
	case min > 0:
		return fmt.Sprintf("%s 元起", formatTungeaNumber(min))
	default:
		return ""
	}
}

func formatTungeaNumber(value float64) string {
	if value == float64(int64(value)) {
		return strconv.FormatInt(int64(value), 10)
	}
	return strconv.FormatFloat(value, 'f', 2, 64)
}

func appendTungeaCommission(parts []string, min, max float64) []string {
	min = maxFloat(min, 0)
	max = maxFloat(max, 0)
	switch {
	case min > 0 && max > 0 && min != max:
		parts = append(parts, fmt.Sprintf("佣金 %s%%-%s%%", formatTungeaNumber(min), formatTungeaNumber(max)))
	case max > 0:
		parts = append(parts, fmt.Sprintf("佣金 %s%%", formatTungeaNumber(max)))
	case min > 0:
		parts = append(parts, fmt.Sprintf("佣金 %s%%", formatTungeaNumber(min)))
	}
	return parts
}

func maxFloat(value, fallback float64) float64 {
	if value < fallback {
		return fallback
	}
	return value
}

var tungeaBrandPattern = regexp.MustCompile(`品牌(?:方)?\s*[:：]\s*([^\n\r]+)`)

func tungeaBrand(content string) string {
	match := tungeaBrandPattern.FindStringSubmatch(content)
	if len(match) < 2 {
		return ""
	}
	brand := strings.TrimSpace(match[1])
	brand = strings.TrimLeftFunc(brand, func(r rune) bool {
		switch r {
		case ' ', '\t', '①', '②', '③', '④', '⑤', '⑥', '⑦', '⑧', '⑨', '⑩', '-', '·', '：', ':':
			return true
		default:
			return false
		}
	})
	return truncateRunes(brand, 80)
}

func tungeaContentFormat(content string) string {
	hasVideo := strings.Contains(content, "视频")
	hasImage := strings.Contains(content, "图文")
	switch {
	case hasVideo && hasImage:
		return "图文/视频"
	case hasVideo:
		return "视频"
	case hasImage:
		return "图文"
	default:
		return ""
	}
}

func tungeaDeadline(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	layouts := []string{
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006/01/02 15:04:05",
		"2006/01/02 15:04",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, raw, tungeaShanghai); err == nil {
			return t.Format("2006-01-02 15:04")
		}
	}
	if len(raw) >= 16 && raw[10] == ' ' {
		return raw[:16]
	}
	return raw
}

func parseTungeaTime(raw string) *time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	layouts := []string{
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, raw, tungeaShanghai); err == nil {
			utc := t.UTC()
			return &utc
		}
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		utc := t.UTC()
		return &utc
	}
	return nil
}

func tungeaLink(item tungeaNotice) string {
	link := strings.TrimSpace(item.ApplyLink)
	if strings.HasPrefix(link, "http://") || strings.HasPrefix(link, "https://") {
		return link
	}
	return ""
}

func tungeaImageURLs(item tungeaNotice) []string {
	urls := make([]string, 0, 4)
	if cover := strings.TrimSpace(item.CoverImage); cover != "" {
		urls = append(urls, cover)
	}
	urls = append(urls, parseTungeaURLList(item.RequirementsImages)...)
	return dedupeStrings(urls)
}

func parseTungeaURLList(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var values []string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		values = strings.FieldsFunc(raw, func(r rune) bool {
			switch r {
			case ',', '，', '\n', '\r', ' ', '\t':
				return true
			default:
				return false
			}
		})
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://") {
			out = append(out, value)
		}
	}
	return dedupeStrings(out)
}

var tungeaCategoryAliases = map[string]string{
	"美妆时尚":  "美妆/时尚",
	"生活记录":  "生活",
	"酒店旅游":  "旅行",
	"家居家装":  "家居",
	"户外爱好者": "户外",
	"颜值博主":  "颜值",
	"模特":    "颜值",
	"白领":    "职场",
	"其它":    "其他",
}

var tungeaCategories = map[string]bool{
	"美食": true, "探店": true, "颜值": true, "美妆": true, "护肤": true, "穿搭": true,
	"时尚": true, "家居": true, "数码": true, "母婴": true, "育儿": true, "亲子": true,
	"旅行": true, "健身": true, "运动": true, "足球": true, "篮球": true, "亲子运动": true,
	"户外": true, "汽车": true, "宠物": true, "游戏": true, "影视": true, "音乐": true,
	"舞蹈": true, "摄影": true, "情感": true, "职场": true, "财经": true, "教育": true,
	"校园": true, "生活": true, "娱乐": true, "动漫": true, "艺术": true, "设计": true,
	"婚礼": true, "健康": true, "三农": true, "手工": true, "潮玩": true, "其他": true,
}

func tungeaCategory(tags []string, text string) string {
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		if mapped, ok := tungeaCategoryAliases[tag]; ok {
			out = append(out, strings.Split(mapped, "/")...)
			continue
		}
		if tungeaCategories[tag] {
			out = append(out, tag)
		}
	}
	// 上游 tags 经常为空，用标题/正文兜底推断，避免 category 大面积为空。
	if len(out) == 0 {
		out = inferTungeaCategory(text)
	}
	return strings.Join(dedupeStrings(out), "/")
}

var tungeaCategoryKeywords = []struct {
	Name  string
	Words []string
}{
	{"探店", []string{"探店", "实探", "打卡", "到店", "门店体验"}},
	{"美食", []string{"美食", "餐厅", "火锅", "咖啡", "奶茶", "甜品", "烘焙", "小吃", "烧烤", "日料", "西餐", "食品", "酒吧"}},
	{"旅行", []string{"酒店", "民宿", "旅行", "旅游", "度假", "景区", "乐园", "住宿"}},
	{"宠物", []string{"宠物", "猫", "狗"}},
	{"美妆", []string{"美妆", "彩妆", "护肤", "香水", "香氛", "皮肤管理", "美容"}},
	{"穿搭", []string{"穿搭", "服装", "服饰", "时尚"}},
	{"家居", []string{"家居", "家装", "家具"}},
	{"母婴", []string{"母婴", "宝妈", "月子"}},
	{"亲子", []string{"亲子", "家庭"}},
	{"数码", []string{"数码", "手机", "电脑", "耳机"}},
	{"汽车", []string{"汽车", "试驾"}},
	{"摄影", []string{"摄影", "拍照", "写真"}},
	{"健身", []string{"健身", "运动", "瑜伽"}},
	{"户外", []string{"户外", "露营", "徒步"}},
	{"娱乐", []string{"电影", "演出", "展览"}},
}

func inferTungeaCategory(text string) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	out := make([]string, 0, 2)
	for _, rule := range tungeaCategoryKeywords {
		for _, word := range rule.Words {
			if strings.Contains(text, word) {
				out = append(out, rule.Name)
				break
			}
		}
	}
	return dedupeStrings(out)
}

func tungeaTags(item tungeaNotice, tags []string) []string {
	out := make([]string, 0, len(tags)+4)
	out = append(out, tags...)
	if strings.EqualFold(strings.TrimSpace(item.TaskModel), "FANS_LADDER") {
		out = append(out, "粉丝阶梯")
	} else if strings.EqualFold(strings.TrimSpace(item.TaskModel), "FIXED_PRICE") {
		out = append(out, "一口价")
	}
	switch strings.ToUpper(strings.TrimSpace(item.PaymentType)) {
	case "REPLACE":
		out = append(out, "置换")
	case "SELF":
		out = append(out, "自报价")
	case "UNLIMITED":
		out = append(out, "不限")
	case "FEE":
		out = append(out, "费用")
	}
	if len(item.NoticePlatformsOrDefault()) > 0 {
		out = append(out, item.NoticePlatformsOrDefault()...)
	}
	return dedupeStrings(out)
}

func (item tungeaNotice) NoticePlatformsOrDefault() []string {
	if len(item.NoticePlatformTypes) > 0 && containsFold(item.NoticePlatformTypes, "XIAOHONGSHU") {
		return []string{"小红书"}
	}
	return nil
}

func tungeaRawPayload(payload map[string]any) map[string]any {
	if payload == nil {
		return nil
	}
	// 手机号属于发布者联系方式，不写入原始数据；需要联系时在探鲸小程序内查看。
	delete(payload, "userPhone")
	return payload
}
