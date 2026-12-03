package collector

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	BowlProviderName = "bowl"

	bowlDefaultBaseURL = "https://athena-usr.zaihuiyun.com"
	bowlListPath       = "/bowl/anonymous/member_account/notification/list/"
	bowlDetailPath     = "/bowl/anonymous/member_account/notification/"
)

const (
	bowlUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/144.0.0.0 Safari/537.36 MicroMessenger/7.0.20.1781(0x6700143B) NetType/WIFI MiniProgramEnv/Windows WindowsWechat/WMPF WindowsWechat(0x63090a13) UnifiedPCWindowsWechat(0xf254210b) XWEB/26318"
	bowlReferer   = "https://servicewechat.com/wxdca2cabe9b5a468d/223/page-frame.html"
)

var bowlShanghai = time.FixedZone("Asia/Shanghai", 8*60*60)

type BowlOptions struct {
	BaseURL         string
	Timeout         time.Duration
	PageSize        int
	RequestInterval time.Duration
	CityCode        string
	FetchDetail     bool
	DownloadImages  bool
}

type BowlProvider struct {
	baseURL         string
	client          *http.Client
	pageSize        int
	requestInterval time.Duration
	cityCode        string
	fetchDetail     bool
	downloadImages  bool
}

func NewBowlProvider(opts BowlOptions) *BowlProvider {
	p := &BowlProvider{}
	p.UpdateOptions(opts)
	return p
}

func (p *BowlProvider) Name() string {
	return BowlProviderName
}

func (p *BowlProvider) UpdateOptions(opts BowlOptions) {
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
		baseURL = bowlDefaultBaseURL
	}
	p.baseURL = baseURL
	p.client = &http.Client{Timeout: timeout}
	p.pageSize = pageSize
	p.requestInterval = opts.RequestInterval
	p.cityCode = strings.TrimSpace(opts.CityCode)
	p.fetchDetail = opts.FetchDetail
	p.downloadImages = opts.DownloadImages
}

type bowlListRequest struct {
	Status          []string `json:"status"`
	CityCode        string   `json:"cityCode,omitempty"`
	PlatformType    string   `json:"platformType"`
	Domains         []string `json:"domains"`
	IsRelateGroupon bool     `json:"isRelateGroupon"`
}

type bowlListResponse struct {
	Code       int               `json:"code"`
	Message    string            `json:"message"`
	Data       []json.RawMessage `json:"data"`
	TotalCount int               `json:"totalCount"`
}

type bowlDetailResponse struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

type bowlCity struct {
	ProvinceName string `json:"provinceName"`
	CityCode     string `json:"cityCode"`
	CityName     string `json:"cityName"`
	Address      string `json:"address"`
}

type bowlRemunerationRule struct {
	FixedAmount       string `json:"fixedAmount"`
	CpsPercent        string `json:"cpsPercent"`
	MinRemuneration   string `json:"minRemuneration"`
	MaxRemuneration   string `json:"maxRemuneration"`
	LowFansNumber     string `json:"lowFansNumber"`
	HighFansNumber    string `json:"highFansNumber"`
	Number            *int   `json:"number"`
	LowCarryingGrade  string `json:"lowCarryingGrade"`
	HighCarryingGrade string `json:"highCarryingGrade"`
}

type bowlRemunerationRuleInfo struct {
	RemunerationType       string                 `json:"remunerationType"`
	RemunerationSecondType string                 `json:"remunerationSecondType"`
	List                   []bowlRemunerationRule `json:"remunerationRuleInfoList"`
}

type bowlNotice struct {
	ID                         int64                    `json:"id"`
	Title                      string                   `json:"title"`
	BrandTitle                 string                   `json:"brandTitle"`
	PlatformType               string                   `json:"platformType"`
	Domain                     string                   `json:"domain"`
	Deadline                   string                   `json:"deadline"`
	FansCountRequire           bool                     `json:"fansCountRequire"`
	FansCountMin               string                   `json:"fansCountMin"`
	FansCountMax               string                   `json:"fansCountMax"`
	AccountStyle               string                   `json:"accountStyle"`
	PhotographCities           []bowlCity               `json:"photographCities"`
	ApplicantsMax              int                      `json:"applicantsMax"`
	Applicants                 int                      `json:"applicants"`
	NotificationDescription    string                   `json:"notificationDescription"`
	Images                     string                   `json:"images"`
	RemunerationType           string                   `json:"remunerationType"`
	RemunerationFixed          string                   `json:"remunerationFixed"`
	RemunerationMin            string                   `json:"remunerationMin"`
	RemunerationMax            string                   `json:"remunerationMax"`
	Status                     string                   `json:"status"`
	CreatedAt                  string                   `json:"createdAt"`
	CommissionText             string                   `json:"commissionText"`
	HasGift                    bool                     `json:"hasGift"`
	Gifts                      []map[string]any         `json:"gifts"`
	RemunerationRuleInfo       bowlRemunerationRuleInfo `json:"remunerationRuleInfo"`
	HasSelfPrice               bool                     `json:"hasSelfPrice"`
	TravelMealFee              float64                  `json:"travelMealFee"`
	GuideNoteExtraRemuneration float64                  `json:"guideNoteExtraRemuneration"`
	BrandManagerPhone          string                   `json:"brandManagerPhone"`
	ContractPhone              string                   `json:"contractPhone"`
	ManagerName                string                   `json:"managerName"`
	ClientResourceName         string                   `json:"clientResourceName"`
	CloudResourceAddress       string                   `json:"cloudResourceAddress"`
}

func (p *BowlProvider) FetchPage(ctx context.Context, req PageRequest) (Page, error) {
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

	body, err := json.Marshal(bowlListRequest{
		Status:          []string{"INIT", "ONGOING"},
		CityCode:        p.cityCode,
		PlatformType:    "RED_BOOK",
		Domains:         []string{},
		IsRelateGroupon: false,
	})
	if err != nil {
		return Page{}, fmt.Errorf("bowl list body: %w", err)
	}

	query := url.Values{}
	query.Set("page", strconv.Itoa(pageNum))
	query.Set("size", strconv.Itoa(limit))

	var resp bowlListResponse
	if err := p.doJSON(ctx, http.MethodPost, bowlListPath, query, body, &resp); err != nil {
		return Page{}, err
	}
	if resp.Code != 0 {
		return Page{}, fmt.Errorf("bowl list code=%d message=%s", resp.Code, resp.Message)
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
	if resp.TotalCount > 0 {
		hasMore = hasMore && pageNum*limit < resp.TotalCount
	}
	return Page{
		Items:      items,
		NextCursor: strconv.Itoa(pageNum + 1),
		HasMore:    hasMore,
		Total:      resp.TotalCount,
	}, nil
}

func (p *BowlProvider) FetchDetail(ctx context.Context, externalID string) (Draft, error) {
	externalID = strings.TrimSpace(externalID)
	if externalID == "" {
		return Draft{}, fmt.Errorf("bowl detail: empty external id")
	}
	var resp bowlDetailResponse
	if err := p.doJSON(ctx, http.MethodGet, bowlDetailPath+url.PathEscape(externalID), nil, nil, &resp); err != nil {
		return Draft{}, err
	}
	if resp.Code != 0 {
		return Draft{}, fmt.Errorf("bowl detail code=%d message=%s", resp.Code, resp.Message)
	}
	if len(resp.Data) == 0 || string(resp.Data) == "null" {
		return Draft{}, fmt.Errorf("bowl detail %s: empty data", externalID)
	}
	draft, ok := p.mapNotice(resp.Data)
	if !ok {
		return Draft{}, fmt.Errorf("bowl detail %s: notice is not available", externalID)
	}
	draft.NeedsDetail = false
	return draft, nil
}

func (p *BowlProvider) mapNotice(raw json.RawMessage) (Draft, bool) {
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return Draft{}, false
	}
	var item bowlNotice
	if err := json.Unmarshal(raw, &item); err != nil {
		return Draft{}, false
	}
	if !validBowlNotice(item) {
		return Draft{}, false
	}

	rawContent := bowlText(item.NotificationDescription)
	brand := bowlBrand(item)
	title := bowlTitle(item, rawContent, brand)
	content := rawContent
	if bowlContentTooShort(content) {
		content = buildBowlContent(item, title, brand)
	}
	budget, tierText := bowlBudget(item)
	if tierText != "" {
		content = strings.TrimSpace(content + "\n\n" + tierText)
	}

	publishedAt := parseBowlTime(item.CreatedAt)
	imageURLs := []string(nil)
	if p.downloadImages {
		imageURLs = bowlImageURLs(item)
	}

	return Draft{
		ExternalID:    strconv.FormatInt(item.ID, 10),
		Title:         title,
		Content:       content,
		Brand:         brand,
		Product:       "",
		Category:      bowlCategory(item),
		Audience:      "",
		City:          bowlCities(item),
		CityTier:      "",
		FansMin:       bowlFansMin(item),
		FansMax:       bowlFansMax(item),
		ContentFormat: bowlContentFormat(title + "\n" + content),
		Budget:        budget,
		Deadline:      bowlDeadline(item.Deadline),
		Contact:       "",
		Summary:       truncateRunes(content, 200),
		Tags:          bowlTags(item),
		Link:          bowlLink(item),
		ImageURLs:     imageURLs,
		RawPayload:    bowlRawPayload(payload),
		PublishedAt:   publishedAt,
		NeedsDetail:   p.fetchDetail,
		SkipImageSync: !p.downloadImages,
	}, true
}

func (p *BowlProvider) doJSON(ctx context.Context, method, path string, query url.Values, body []byte, out any) error {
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
		return fmt.Errorf("bowl request: %w", err)
	}
	req.Header.Set("x-mini-app-version", "1.0.0")
	req.Header.Set("content-type", "application/json;charset=UTF-8")
	req.Header.Set("accept", "*/*")
	req.Header.Set("user-agent", bowlUserAgent)
	req.Header.Set("referer", bowlReferer)
	req.Header.Set("xweb_xhr", "1")
	req.Header.Set("sec-fetch-site", "cross-site")
	req.Header.Set("sec-fetch-mode", "cors")
	req.Header.Set("sec-fetch-dest", "empty")
	req.Header.Set("accept-language", "zh-CN,zh;q=0.9")

	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("bowl http: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		preview, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("bowl http %d: %s", resp.StatusCode, strings.TrimSpace(string(preview)))
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out); err != nil {
		return fmt.Errorf("bowl decode: %w", err)
	}
	return nil
}

func (p *BowlProvider) wait(ctx context.Context) error {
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

func validBowlNotice(item bowlNotice) bool {
	if item.ID <= 0 {
		return false
	}
	if platform := strings.TrimSpace(item.PlatformType); platform != "" && platform != "RED_BOOK" {
		return false
	}
	switch strings.TrimSpace(item.Status) {
	case "INIT", "ONGOING":
	default:
		return false
	}
	return strings.TrimSpace(item.Title) != "" || strings.TrimSpace(item.NotificationDescription) != ""
}

func bowlBrand(item bowlNotice) string {
	if value := strings.TrimSpace(item.BrandTitle); value != "" {
		return truncateRunes(value, 80)
	}
	if value := strings.TrimSpace(item.ClientResourceName); value != "" {
		return truncateRunes(value, 80)
	}
	return ""
}

func bowlContentTooShort(content string) bool {
	content = strings.TrimSpace(content)
	if content == "" || content == "1" || content == "专用通告" {
		return true
	}
	return len([]rune(content)) < 4
}

func bowlTitle(item bowlNotice, content, brand string) string {
	title := strings.TrimSpace(item.Title)
	runes := []rune(title)
	if title != "" && title != "1" && title != "专用通告" && len(runes) >= 2 {
		return truncateRunes(title, 120)
	}
	if brand != "" {
		return truncateRunes(brand+"-探店", 120)
	}
	first := ""
	for _, line := range strings.Split(content, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			first = line
			break
		}
	}
	if first != "" && len([]rune(first)) >= 2 {
		return truncateRunes(first, 120)
	}
	return "一碗通告"
}

func bowlCategory(item bowlNotice) string {
	out := make([]string, 0, 4)
	if domain := strings.TrimSpace(item.Domain); domain != "" {
		out = append(out, domain)
	}
	for _, part := range strings.FieldsFunc(item.AccountStyle, func(r rune) bool {
		switch r {
		case ',', '，', '、', '/':
			return true
		default:
			return false
		}
	}) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if part == "饮食" {
			part = "美食"
		}
		out = append(out, part)
	}
	return strings.Join(dedupeStrings(out), "/")
}

func bowlCities(item bowlNotice) string {
	cities := make([]string, 0, len(item.PhotographCities))
	for _, city := range item.PhotographCities {
		if name := strings.TrimSpace(city.CityName); name != "" {
			cities = append(cities, name)
		}
	}
	return strings.Join(dedupeStrings(cities), "/")
}

func bowlFansMin(item bowlNotice) int {
	if !item.FansCountRequire {
		return 0
	}
	return parseBowlWan(item.FansCountMin)
}

func bowlFansMax(item bowlNotice) int {
	if !item.FansCountRequire {
		return 0
	}
	return parseBowlWan(item.FansCountMax)
}

func parseBowlWan(raw string) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || value <= 0 {
		return 0
	}
	return int(math.Round(value * 10000))
}

func bowlDeadline(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if len(raw) == 10 {
		if _, err := time.ParseInLocation("2006-01-02", raw, bowlShanghai); err == nil {
			return raw + " 23:59"
		}
	}
	if len(raw) >= 16 && raw[10] == ' ' {
		return raw[:16]
	}
	return raw
}

func parseBowlTime(raw string) *time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, raw, bowlShanghai); err == nil {
			utc := t.UTC()
			return &utc
		}
	}
	return nil
}

func bowlContentFormat(text string) string {
	hasVideo := strings.Contains(text, "视频")
	hasImage := strings.Contains(text, "图文")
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

func bowlBudget(item bowlNotice) (string, string) {
	parts := make([]string, 0, 4)
	tierText := ""
	remunerationType := strings.ToUpper(strings.TrimSpace(item.RemunerationType))
	switch remunerationType {
	case "TALENT_SELF_PRICE":
		if cash := bowlTopAmount(item.RemunerationMin, item.RemunerationMax, item.RemunerationFixed); cash != "" {
			parts = append(parts, "自报价 "+cash)
		} else {
			parts = append(parts, "自报价")
		}
	case "UNIFIED":
		amounts := bowlRuleAmounts(item.RemunerationRuleInfo.List)
		if cash := bowlAmountRange(amounts); cash != "" {
			parts = append(parts, cash)
		} else if cash := bowlTopAmount(item.RemunerationMin, item.RemunerationMax, item.RemunerationFixed); cash != "" {
			parts = append(parts, cash)
		} else {
			parts = append(parts, "面议")
		}
	case "FANS_NUMBER":
		tiers, amounts := bowlFanTiers(item.RemunerationRuleInfo.List)
		if cash := bowlAmountRange(amounts); cash != "" {
			parts = append(parts, cash+"；粉丝阶梯")
		} else {
			parts = append(parts, "粉丝阶梯")
		}
		if len(tiers) > 0 {
			tierText = "【预算阶梯】" + strings.Join(tiers, "；")
		}
	default:
		if cash := bowlTopAmount(item.RemunerationMin, item.RemunerationMax, item.RemunerationFixed); cash != "" {
			parts = append(parts, cash)
		}
	}
	if commission := strings.TrimSpace(item.CommissionText); commission != "" {
		parts = append(parts, commission)
	}
	if item.TravelMealFee > 0 {
		parts = append(parts, "车马费 "+formatBowlNumber(item.TravelMealFee)+" 元")
	}
	if item.GuideNoteExtraRemuneration > 0 {
		parts = append(parts, "额外 "+formatBowlNumber(item.GuideNoteExtraRemuneration)+" 元")
	}
	if len(item.Gifts) > 0 {
		parts = append(parts, "赠品")
	}
	if len(parts) == 0 {
		parts = append(parts, "面议")
	}
	return strings.Join(parts, "；"), tierText
}

func bowlTopAmount(min, max, fixed string) string {
	if value := parseBowlAmount(fixed); value > 0 {
		return formatBowlNumber(value) + " 元"
	}
	minValue := parseBowlAmount(min)
	maxValue := parseBowlAmount(max)
	switch {
	case minValue > 0 && maxValue > 0 && minValue != maxValue:
		return formatBowlNumber(minValue) + "-" + formatBowlNumber(maxValue) + " 元"
	case minValue > 0 && maxValue > 0:
		return formatBowlNumber(minValue) + " 元"
	case maxValue > 0:
		return "最高 " + formatBowlNumber(maxValue) + " 元"
	case minValue > 0:
		return formatBowlNumber(minValue) + " 元起"
	default:
		return ""
	}
}

func bowlRuleAmounts(rules []bowlRemunerationRule) []float64 {
	out := make([]float64, 0, len(rules))
	for _, rule := range rules {
		if value := parseBowlAmount(rule.FixedAmount); value > 0 {
			out = append(out, value)
		}
	}
	return dedupeFloats(out)
}

func bowlAmountRange(amounts []float64) string {
	if len(amounts) == 0 {
		return ""
	}
	min, max := amounts[0], amounts[0]
	for _, value := range amounts[1:] {
		if value < min {
			min = value
		}
		if value > max {
			max = value
		}
	}
	if min == max {
		return formatBowlNumber(min) + " 元"
	}
	return formatBowlNumber(min) + "-" + formatBowlNumber(max) + " 元"
}

func bowlFanTiers(rules []bowlRemunerationRule) ([]string, []float64) {
	tiers := make([]string, 0, len(rules))
	amounts := make([]float64, 0, len(rules))
	for _, rule := range rules {
		amount := parseBowlAmount(rule.FixedAmount)
		if amount <= 0 {
			continue
		}
		amounts = append(amounts, amount)
		low := bowlWanNumber(rule.LowFansNumber, false)
		high := bowlWanNumber(rule.HighFansNumber, true)
		var fans string
		switch {
		case low != "" && high != "":
			fans = low + "-" + high + "万粉"
		case low != "":
			fans = low + "万粉以上"
		case high != "":
			fans = high + "万粉以下"
		default:
			fans = "不限"
		}
		tiers = append(tiers, fans+" "+formatBowlNumber(amount)+" 元")
	}
	return tiers, dedupeFloats(amounts)
}

func bowlWanNumber(raw string, ceil bool) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || value <= 0 {
		return ""
	}
	if ceil {
		value += 0.0001
	}
	return trimBowlNumber(value)
}

func parseBowlAmount(raw string) float64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || value <= 0 {
		return 0
	}
	return value
}

func formatBowlNumber(value float64) string {
	return trimBowlNumber(value)
}

func trimBowlNumber(value float64) string {
	s := strconv.FormatFloat(value, 'f', 2, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	return s
}

func dedupeFloats(values []float64) []float64 {
	seen := make(map[float64]bool, len(values))
	out := make([]float64, 0, len(values))
	for _, value := range values {
		if value <= 0 || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func bowlTags(item bowlNotice) []string {
	out := make([]string, 0, 6)
	out = append(out, "小红书")
	if domain := strings.TrimSpace(item.Domain); domain != "" {
		out = append(out, domain)
	}
	for _, part := range strings.FieldsFunc(item.AccountStyle, func(r rune) bool {
		switch r {
		case ',', '，', '、', '/':
			return true
		default:
			return false
		}
	}) {
		if part = strings.TrimSpace(part); part != "" {
			if part == "饮食" {
				part = "美食"
			}
			out = append(out, part)
		}
	}
	switch strings.ToUpper(strings.TrimSpace(item.RemunerationType)) {
	case "TALENT_SELF_PRICE":
		out = append(out, "自报价")
	case "UNIFIED":
		out = append(out, "统一价")
	case "FANS_NUMBER":
		out = append(out, "粉丝阶梯")
	}
	return dedupeStrings(out)
}

func bowlImageURLs(item bowlNotice) []string {
	return parseBowlURLList(item.Images)
}

func parseBowlURLList(raw string) []string {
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

func bowlLink(item bowlNotice) string {
	link := strings.TrimSpace(item.CloudResourceAddress)
	if strings.HasPrefix(link, "http://") || strings.HasPrefix(link, "https://") {
		return link
	}
	return ""
}

func bowlRawPayload(payload map[string]any) map[string]any {
	if payload == nil {
		return nil
	}
	// 联系人和电话不写入原始数据。
	delete(payload, "brandManagerPhone")
	delete(payload, "contractPhone")
	return payload
}

func buildBowlContent(item bowlNotice, title, brand string) string {
	lines := make([]string, 0, 8)
	if title != "" {
		lines = append(lines, title)
	}
	if brand != "" {
		lines = append(lines, "品牌："+brand)
	}
	if domain := strings.TrimSpace(item.Domain); domain != "" {
		lines = append(lines, "品类："+domain)
	}
	if cities := bowlCities(item); cities != "" {
		lines = append(lines, "城市："+cities)
	}
	if fans := bowlFansLabel(item); fans != "" {
		lines = append(lines, "粉丝："+fans)
	}
	if budget, _ := bowlBudget(item); budget != "" {
		lines = append(lines, "预算："+budget)
	}
	if deadline := bowlDeadline(item.Deadline); deadline != "" {
		lines = append(lines, "截止："+deadline)
	}
	return strings.Join(lines, "\n")
}

func bowlFansLabel(item bowlNotice) string {
	min := bowlFansMin(item)
	max := bowlFansMax(item)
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

var bowlBreakTag = regexp.MustCompile(`(?i)<\s*(br|/p|/div|/h[1-6]|/li|/tr)\s*/?>`)
var bowlAnyTag = regexp.MustCompile(`(?s)<[^>]+>`)

func bowlText(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	text := bowlBreakTag.ReplaceAllString(raw, "\n")
	text = bowlAnyTag.ReplaceAllString(text, "")
	text = html.UnescapeString(text)
	text = strings.ReplaceAll(text, "\u00a0", " ")
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			if len(out) > 0 && out[len(out)-1] != "" {
				out = append(out, "")
			}
			continue
		}
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
