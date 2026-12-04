package tungea

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	DefaultBaseURL = "https://api-portal.tungea.com"
	linkDetailPath = "/portal/notice/linkDetail"

	miniProgramShortLinkPrefix = "#小程序"
)

var ErrApplyKeyMissing = errors.New("tungea apply key is not configured")

// ApplyLink 是聚合通告「去报名」解析后的目标。
type ApplyLink struct {
	Available bool
	AppID     string
	Path      string
	ShortLink string
}

type Client struct {
	baseURL  string
	applyKey []byte
	client   *http.Client
}

func NewClient(baseURL string, timeout time.Duration, applyKey string) *Client {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return &Client{
		baseURL:  baseURL,
		applyKey: []byte(strings.TrimSpace(applyKey)),
		client:   &http.Client{Timeout: timeout},
	}
}

type linkDetailResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		AppID     string `json:"appid"`
		ApplyLink string `json:"applyLink"`
		IV        string `json:"iv"`
	} `json:"data"`
}

// LinkDetail 调探鲸 linkDetail，解密聚合通告的第三方小程序跳转参数。
func (c *Client) LinkDetail(ctx context.Context, noticeID string) (ApplyLink, error) {
	noticeID = strings.TrimSpace(noticeID)
	if noticeID == "" {
		return ApplyLink{}, errors.New("tungea link detail: empty notice id")
	}
	if len(c.applyKey) != 16 && len(c.applyKey) != 24 && len(c.applyKey) != 32 {
		return ApplyLink{}, ErrApplyKeyMissing
	}

	target := c.baseURL + linkDetailPath + "?" + url.Values{"id": []string{noticeID}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return ApplyLink{}, fmt.Errorf("tungea link detail request: %w", err)
	}
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Content-Type", "application/json;charset=UTF-8")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/144.0.0.0 Safari/537.36 MicroMessenger/7.0.20.1781 NetType/WIFI MiniProgramEnv/Windows")
	req.Header.Set("Referer", "https://servicewechat.com/wx34b3eb85f2615941/144/page-frame.html")

	resp, err := c.client.Do(req)
	if err != nil {
		return ApplyLink{}, fmt.Errorf("tungea link detail http: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		preview, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return ApplyLink{}, fmt.Errorf("tungea link detail http %d: %s", resp.StatusCode, strings.TrimSpace(string(preview)))
	}

	var out linkDetailResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&out); err != nil {
		return ApplyLink{}, fmt.Errorf("tungea link detail decode: %w", err)
	}
	if out.Code != 200 {
		return ApplyLink{}, fmt.Errorf("tungea link detail code=%d message=%s", out.Code, out.Message)
	}
	if strings.TrimSpace(out.Data.AppID) == "" || strings.TrimSpace(out.Data.ApplyLink) == "" || strings.TrimSpace(out.Data.IV) == "" {
		return ApplyLink{Available: false}, nil
	}

	plain, err := decryptApplyLink(c.applyKey, out.Data.ApplyLink, out.Data.IV)
	if err != nil {
		return ApplyLink{}, err
	}
	plain = strings.TrimSpace(plain)
	if plain == "" {
		return ApplyLink{Available: false}, nil
	}
	result := ApplyLink{Available: true, AppID: strings.TrimSpace(out.Data.AppID)}
	if strings.HasPrefix(plain, miniProgramShortLinkPrefix) {
		result.ShortLink = plain
	} else {
		result.Path = plain
	}
	return result, nil
}

func decryptApplyLink(key []byte, cipherHex, ivHex string) (string, error) {
	ciphertext, err := hex.DecodeString(strings.TrimSpace(cipherHex))
	if err != nil {
		return "", fmt.Errorf("decode apply link: %w", err)
	}
	iv, err := hex.DecodeString(strings.TrimSpace(ivHex))
	if err != nil {
		return "", fmt.Errorf("decode apply iv: %w", err)
	}
	if len(iv) != aes.BlockSize {
		return "", fmt.Errorf("invalid apply iv length %d", len(iv))
	}
	if len(ciphertext) == 0 || len(ciphertext)%aes.BlockSize != 0 {
		return "", fmt.Errorf("invalid apply link ciphertext length %d", len(ciphertext))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("create apply cipher: %w", err)
	}
	plain := make([]byte, len(ciphertext))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, ciphertext)
	plain, err = unpadPKCS7(plain, aes.BlockSize)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func unpadPKCS7(value []byte, blockSize int) ([]byte, error) {
	if len(value) == 0 || len(value)%blockSize != 0 {
		return nil, errors.New("invalid apply link padding")
	}
	padding := int(value[len(value)-1])
	if padding <= 0 || padding > blockSize || padding > len(value) {
		return nil, errors.New("invalid apply link padding")
	}
	for _, item := range value[len(value)-padding:] {
		if int(item) != padding {
			return nil, errors.New("invalid apply link padding")
		}
	}
	return value[:len(value)-padding], nil
}
