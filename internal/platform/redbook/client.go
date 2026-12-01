package redbook

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"xhs-pool/internal/platform/config"
)

// Client 只封装后端需要的逆向 API，不接触 Cookie/SSK。
type Client struct {
	baseURL string
	user    string
	pass    string
	http    *http.Client
}

func NewClient(cfg config.RedbookConfig) *Client {
	return &Client{
		baseURL: strings.TrimRight(cfg.BaseURL, "/"),
		user:    cfg.AuthUser,
		pass:    cfg.AuthPass,
		http: &http.Client{
			Timeout: time.Duration(cfg.TimeoutSeconds) * time.Second,
		},
	}
}

// User 是 /search-user 返回的用户结构。xsec_token 只允许留在后端。
type User struct {
	ID                  string  `json:"id"`
	RedID               string  `json:"red_id"`
	Name                string  `json:"name"`
	Fans                string  `json:"fans"`
	NoteCount           FlexInt `json:"note_count"`
	XsecToken           string  `json:"xsec_token"`
	Image               string  `json:"image"`
	SubTitle            string  `json:"sub_title"`
	RedOfficialVerified bool    `json:"red_official_verified"`
	Exact               bool    `json:"exact"`
}

// FlexInt 兼容上游 note_count 既可能是数字也可能是字符串。
type FlexInt int

func (n *FlexInt) UnmarshalJSON(data []byte) error {
	raw := strings.TrimSpace(string(data))
	if raw == "" || raw == "null" {
		*n = 0
		return nil
	}
	raw = strings.Trim(raw, `"`)
	raw = strings.ReplaceAll(raw, ",", "")
	if raw == "" {
		*n = 0
		return nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		*n = 0
		return nil
	}
	*n = FlexInt(v)
	return nil
}

type searchRequest struct {
	Keyword  string `json:"keyword"`
	Page     int    `json:"page"`
	PageSize int    `json:"pageSize"`
}

type searchResponse struct {
	Status  int    `json:"status"`
	Code    int    `json:"code"`
	Success bool   `json:"success"`
	Msg     string `json:"msg"`
	Users   []User `json:"users"`
}

// SearchUsers 按小红书号/昵称搜索用户。page/pageSize 固定为 1/20。
func (c *Client) SearchUsers(ctx context.Context, keyword string) ([]User, error) {
	payload, err := json.Marshal(searchRequest{
		Keyword:  keyword,
		Page:     1,
		PageSize: 20,
	})
	if err != nil {
		return nil, fmt.Errorf("marshal search request: %w", err)
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.baseURL+"/search-user",
		bytes.NewReader(payload),
	)
	if err != nil {
		return nil, fmt.Errorf("new search request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.user != "" {
		req.SetBasicAuth(c.user, c.pass)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("redbook search: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("read redbook response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("redbook search HTTP %d: %s", resp.StatusCode, truncate(string(body), 300))
	}

	var out searchResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("decode redbook response: %w", err)
	}
	if !out.Success {
		return nil, fmt.Errorf("redbook search failed: code=%d msg=%s", out.Code, out.Msg)
	}
	return out.Users, nil
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n]
}
