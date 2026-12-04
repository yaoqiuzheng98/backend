package tungea

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

const testApplyKey = "0123456789abcdef"

func TestLinkDetailPath(t *testing.T) {
	plain := "pages/detail/detail?eid=abc&referer="
	iv := "00112233445566778899aabbccddeeff"
	cipherHex := encryptForTest(t, []byte(testApplyKey), plain, iv)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != linkDetailPath {
			t.Fatalf("path = %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("id"); got != "123" {
			t.Fatalf("id = %s", got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 200,
			"data": map[string]any{
				"appid":     "wx123",
				"applyLink": cipherHex,
				"iv":        iv,
			},
		})
	}))
	defer server.Close()

	client := NewClient(server.URL, 5*time.Second, testApplyKey)
	link, err := client.LinkDetail(context.Background(), "123")
	if err != nil {
		t.Fatalf("LinkDetail: %v", err)
	}
	if !link.Available || link.AppID != "wx123" || link.Path != plain || link.ShortLink != "" {
		t.Fatalf("link = %+v", link)
	}
}

func TestLinkDetailShortLink(t *testing.T) {
	plain := "#小程序://报名工具/abcdef"
	iv := "00112233445566778899aabbccddeeff"
	cipherHex := encryptForTest(t, []byte(testApplyKey), plain, iv)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 200,
			"data": map[string]any{
				"appid":     "wx123",
				"applyLink": cipherHex,
				"iv":        iv,
			},
		})
	}))
	defer server.Close()

	client := NewClient(server.URL, 5*time.Second, testApplyKey)
	link, err := client.LinkDetail(context.Background(), "123")
	if err != nil {
		t.Fatalf("LinkDetail: %v", err)
	}
	if !link.Available || link.ShortLink != plain || link.Path != "" {
		t.Fatalf("link = %+v", link)
	}
}

func TestLinkDetailMissingTarget(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]any{}})
	}))
	defer server.Close()

	client := NewClient(server.URL, 5*time.Second, testApplyKey)
	link, err := client.LinkDetail(context.Background(), "123")
	if err != nil {
		t.Fatalf("LinkDetail: %v", err)
	}
	if link.Available {
		t.Fatalf("link = %+v, want unavailable", link)
	}
}

func TestLinkDetailMissingKey(t *testing.T) {
	client := NewClient("http://example.invalid", 5*time.Second, "")
	if _, err := client.LinkDetail(context.Background(), "123"); err != ErrApplyKeyMissing {
		t.Fatalf("err = %v, want ErrApplyKeyMissing", err)
	}
}

func encryptForTest(t *testing.T, key []byte, plain, ivHex string) string {
	t.Helper()
	iv, err := hex.DecodeString(ivHex)
	if err != nil {
		t.Fatalf("decode iv: %v", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	padding := aes.BlockSize - len(plain)%aes.BlockSize
	data := append([]byte(plain), make([]byte, padding)...)
	for i := len(plain); i < len(data); i++ {
		data[i] = byte(padding)
	}
	out := make([]byte, len(data))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, data)
	return hex.EncodeToString(out)
}
