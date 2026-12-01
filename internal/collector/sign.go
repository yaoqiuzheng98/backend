package collector

import (
	"crypto/md5"
	"encoding/hex"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

type queryPair struct {
	Key   string
	Value string
}

func signQuery(token string, timestamp int64, pairs []queryPair) string {
	items := make([]string, 0, len(pairs))
	for _, pair := range pairs {
		items = append(items, pair.Key+"="+jsEncodeURIComponent(pair.Value))
	}
	sort.Strings(items)

	payload := token + "&" + strconv.FormatInt(timestamp, 10)
	if len(items) > 0 {
		payload += "&" + strings.Join(items, "&")
	}
	sum := md5.Sum([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func buildSignedURL(baseURL, path string, pairs []queryPair, token string) string {
	timestamp := time.Now().Unix()
	return buildSignedURLAt(baseURL, path, pairs, token, timestamp)
}

func buildSignedURLAt(baseURL, path string, pairs []queryPair, token string, timestamp int64) string {
	raw := make([]string, 0, len(pairs))
	for _, pair := range pairs {
		raw = append(raw, pair.Key+"="+jsEncodeURIComponent(pair.Value))
	}
	query := strings.Join(raw, "&")
	suffix := ""
	if query != "" {
		suffix = "&"
	}
	sign := signQuery(token, timestamp, pairs)
	return strings.TrimRight(baseURL, "/") + path + "?" + query + suffix +
		"t=" + strconv.FormatInt(timestamp, 10) + "&sign=" + sign
}

// jsEncodeURIComponent 对齐前端 encodeURIComponent 的行为。
// Go 的 url.QueryEscape 会把空格编码成 +，并把 !'()* 编码掉，这里还原。
func jsEncodeURIComponent(value string) string {
	escaped := url.QueryEscape(value)
	escaped = strings.ReplaceAll(escaped, "+", "%20")
	replacer := strings.NewReplacer(
		"%21", "!",
		"%27", "'",
		"%28", "(",
		"%29", ")",
		"%2A", "*",
	)
	return replacer.Replace(escaped)
}
