package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type wechatClient struct {
	appID  string
	secret string
	http   *http.Client
}

func NewWechatClient(appID, secret string, timeout time.Duration) Wechat {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &wechatClient{
		appID:  appID,
		secret: secret,
		http:   &http.Client{Timeout: timeout},
	}
}

func (c *wechatClient) Code2Session(ctx context.Context, code string) (string, error) {
	params := url.Values{}
	params.Set("appid", c.appID)
	params.Set("secret", c.secret)
	params.Set("js_code", code)
	params.Set("grant_type", "authorization_code")

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		"https://api.weixin.qq.com/sns/jscode2session?"+params.Encode(),
		nil,
	)
	if err != nil {
		return "", err
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("wechat jscode2session: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return "", fmt.Errorf("read wechat response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("wechat jscode2session HTTP %s", resp.Status)
	}

	var payload struct {
		OpenID  string `json:"openid"`
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", fmt.Errorf("decode wechat response: %w", err)
	}
	if payload.ErrCode != 0 {
		return "", fmt.Errorf("wechat jscode2session error %d: %s", payload.ErrCode, payload.ErrMsg)
	}
	openID := strings.TrimSpace(payload.OpenID)
	if openID == "" {
		return "", ErrInvalidCode
	}
	return openID, nil
}
