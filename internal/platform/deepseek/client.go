package deepseek

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"xhs-pool/internal/platform/config"
)

var ErrNotConfigured = errors.New("deepseek api key is not configured")

type Client struct {
	apiKey          string
	baseURL         string
	model           string
	thinking        string
	reasoningEffort string
	http            *http.Client
}

func NewClient(cfg config.DeepSeekConfig) *Client {
	thinking := cfg.Thinking
	if thinking == "" {
		thinking = "disabled"
	}
	effort := cfg.ReasoningEffort
	if effort == "" {
		effort = "low"
	}
	return &Client{
		apiKey:          cfg.APIKey,
		baseURL:         strings.TrimRight(cfg.BaseURL, "/"),
		model:           cfg.Model,
		thinking:        thinking,
		reasoningEffort: effort,
		http: &http.Client{
			Timeout: time.Duration(cfg.TimeoutSeconds) * time.Second,
		},
	}
}

func (c *Client) ModelName() string {
	return c.model
}

type FlexInt int

func (n *FlexInt) UnmarshalJSON(data []byte) error {
	raw := strings.TrimSpace(string(data))
	if raw == "" || raw == "null" {
		*n = 0
		return nil
	}
	raw = strings.Trim(raw, `"`)
	raw = strings.ReplaceAll(raw, ",", "")
	raw = strings.TrimSpace(raw)

	multiplier := 1.0
	switch {
	case strings.HasSuffix(raw, "w"), strings.HasSuffix(raw, "W"):
		multiplier = 10000
		raw = raw[:len(raw)-1]
	case strings.HasSuffix(raw, "万"):
		multiplier = 10000
		raw = strings.TrimSuffix(raw, "万")
	case strings.HasSuffix(raw, "k"), strings.HasSuffix(raw, "K"):
		multiplier = 1000
		raw = raw[:len(raw)-1]
	}

	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		*n = 0
		return nil
	}
	*n = FlexInt(math.Round(v * multiplier))
	return nil
}

type StringList []string

func (l *StringList) UnmarshalJSON(data []byte) error {
	var arr []string
	if err := json.Unmarshal(data, &arr); err == nil {
		*l = arr
		return nil
	}
	var single string
	if err := json.Unmarshal(data, &single); err == nil {
		if strings.TrimSpace(single) == "" {
			*l = nil
		} else {
			*l = []string{single}
		}
		return nil
	}
	*l = nil
	return nil
}

type Extraction struct {
	Title         string     `json:"title"`
	Brand         string     `json:"brand"`
	Product       string     `json:"product"`
	Category      string     `json:"category"`
	Audience      string     `json:"audience"`
	City          string     `json:"city"`
	CityTier      string     `json:"city_tier"`
	FansMin       FlexInt    `json:"fans_min"`
	FansMax       FlexInt    `json:"fans_max"`
	ContentFormat string     `json:"content_format"`
	Budget        string     `json:"budget"`
	Deadline      string     `json:"deadline"`
	Contact       string     `json:"contact"`
	Summary       string     `json:"summary"`
	Tags          StringList `json:"tags"`
	Link          string     `json:"link"`
}

const systemPrompt = `你是小红书品牌合作通告的信息抽取助手。只根据用户提供的通告原文抽取，不得编造。
只输出一个 JSON 对象，不要输出 Markdown 代码块或解释。
字段要求：
- title: 通告标题，最多 60 字
- brand: 品牌名
- product: 产品/服务
- category: 赛道/类型，多个用 / 分隔；优先使用 美食/探店/颜值/美妆/护肤/穿搭/时尚/母婴/育儿/亲子/运动/足球/篮球/亲子运动/户外/健身/家居/数码/旅行/汽车/宠物/游戏/影视/音乐/舞蹈/摄影/情感/职场/财经/教育/校园/生活/娱乐/动漫/艺术/设计/婚礼/健康/三农/手工/潮玩/其他
- audience: 受众，多个用 / 分隔；只能取 女性向/男性向/亲子/母婴/学生/职场/中老年/泛人群/不限
- city: 地区/城市，多个用 / 分隔，如 上海/杭州；未知填空字符串
- city_tier: 城市等级，只能取 一线城市/新一线城市/二线城市/三线及以下/不限
- fans_min: 最小粉丝数，整数，未知填 0
- fans_max: 最大粉丝数，整数，未知填 0
- content_format: 内容形式，只能取 图文/视频/直播/图文视频/线下/不限
- budget: 预算，保留原文表述
- deadline: 截止时间，保留原文表述
- contact: 联系方式，保留原文
- summary: 一句话摘要，最多 100 字
- tags: 2-8 个标签的字符串数组
- link: 原文中的链接，没有则空字符串
未知字段用空字符串、0 或空数组。`

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type responseFormat struct {
	Type string `json:"type"`
}

type thinkingConfig struct {
	Type string `json:"type"`
}

type chatRequest struct {
	Model           string          `json:"model"`
	Messages        []chatMessage   `json:"messages"`
	MaxTokens       int             `json:"max_tokens,omitempty"`
	Thinking        *thinkingConfig `json:"thinking,omitempty"`
	ReasoningEffort string          `json:"reasoning_effort,omitempty"`
	Stream          bool            `json:"stream"`
	ResponseFormat  *responseFormat `json:"response_format,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (c *Client) Extract(ctx context.Context, content string) (Extraction, error) {
	if c.apiKey == "" {
		return Extraction{}, ErrNotConfigured
	}

	payload, err := json.Marshal(chatRequest{
		Model: c.model,
		Messages: []chatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: "通告原文：\n" + content},
		},
		MaxTokens:       4096,
		Thinking:        &thinkingConfig{Type: c.thinking},
		ReasoningEffort: c.reasoningEffort,
		Stream:          false,
		ResponseFormat:  &responseFormat{Type: "json_object"},
	})
	if err != nil {
		return Extraction{}, fmt.Errorf("marshal deepseek request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint(), bytes.NewReader(payload))
	if err != nil {
		return Extraction{}, fmt.Errorf("new deepseek request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.apiKey)

	resp, err := c.http.Do(req)
	if err != nil {
		return Extraction{}, fmt.Errorf("deepseek request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return Extraction{}, fmt.Errorf("read deepseek response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Extraction{}, fmt.Errorf("deepseek HTTP %d: %s", resp.StatusCode, truncate(string(body), 400))
	}

	var out chatResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return Extraction{}, fmt.Errorf("decode deepseek response: %w", err)
	}
	if out.Error != nil && out.Error.Message != "" {
		return Extraction{}, fmt.Errorf("deepseek error: %s", out.Error.Message)
	}
	if len(out.Choices) == 0 || strings.TrimSpace(out.Choices[0].Message.Content) == "" {
		return Extraction{}, errors.New("deepseek returned empty extraction")
	}

	raw := extractJSONObject(out.Choices[0].Message.Content)
	var extraction Extraction
	if err := json.Unmarshal([]byte(raw), &extraction); err != nil {
		return Extraction{}, fmt.Errorf("decode extraction: %w", err)
	}
	return extraction, nil
}

func (c *Client) endpoint() string {
	if strings.HasSuffix(c.baseURL, "/chat/completions") {
		return c.baseURL
	}
	return c.baseURL + "/chat/completions"
}

func extractJSONObject(content string) string {
	s := strings.TrimSpace(content)
	if strings.HasPrefix(s, "```") {
		if idx := strings.IndexByte(s, '\n'); idx >= 0 {
			s = s[idx+1:]
		}
		s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "```"))
	}
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start >= 0 && end > start {
		return s[start : end+1]
	}
	return s
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n]
}
