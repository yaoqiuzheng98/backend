package deepseek

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"xhs-pool/internal/platform/config"
)

func TestExtract(t *testing.T) {
	extraction := map[string]any{
		"title":          "美妆品牌招募",
		"brand":          "某品牌",
		"product":        "面霜",
		"category":       "美妆",
		"audience":       "女性向",
		"city_tier":      "一线城市",
		"fans_min":       "1w",
		"fans_max":       50000,
		"content_format": "图文",
		"budget":         "5000-10000",
		"deadline":       "12月31日",
		"contact":        "微信 abc",
		"summary":        "招募一线城市美妆博主",
		"tags":           []string{"美妆", "面霜"},
		"link":           "https://example.com/note/1",
	}
	extractionJSON, _ := json.Marshal(extraction)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("auth = %q", r.Header.Get("Authorization"))
		}
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if req.Model != "deepseek-flash" || len(req.Messages) != 2 {
			t.Errorf("request = %+v", req)
		}
		if req.Thinking == nil || req.Thinking.Type != "disabled" {
			t.Errorf("thinking = %+v", req.Thinking)
		}
		if req.ReasoningEffort != "low" || req.Stream {
			t.Errorf("reasoning_effort/stream = %q/%v", req.ReasoningEffort, req.Stream)
		}
		if req.MaxTokens != 4096 {
			t.Errorf("max_tokens = %d", req.MaxTokens)
		}
		if req.ResponseFormat == nil || req.ResponseFormat.Type != "json_object" {
			t.Errorf("response_format = %+v", req.ResponseFormat)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{
					"content": "```json\n" + string(extractionJSON) + "\n```",
				}},
			},
		})
	}))
	defer server.Close()

	client := NewClient(config.DeepSeekConfig{
		APIKey:          "test-key",
		BaseURL:         server.URL,
		Model:           "deepseek-flash",
		Thinking:        "disabled",
		ReasoningEffort: "low",
		TimeoutSeconds:  5,
	})

	got, err := client.Extract(context.Background(), "招募美妆博主")
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if got.Title != "美妆品牌招募" || got.Brand != "某品牌" {
		t.Fatalf("extraction = %+v", got)
	}
	if int(got.FansMin) != 10000 || int(got.FansMax) != 50000 {
		t.Fatalf("fans = %d-%d", got.FansMin, got.FansMax)
	}
	if len(got.Tags) != 2 {
		t.Fatalf("tags = %+v", got.Tags)
	}
}

func TestExtractNotConfigured(t *testing.T) {
	client := NewClient(config.DeepSeekConfig{})
	_, err := client.Extract(context.Background(), "test")
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("err = %v, want ErrNotConfigured", err)
	}
}

func TestExtractHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":{"message":"invalid key"}}`, http.StatusUnauthorized)
	}))
	defer server.Close()

	client := NewClient(config.DeepSeekConfig{
		APIKey:         "bad-key",
		BaseURL:        server.URL,
		Model:          "deepseek-flash",
		TimeoutSeconds: 5,
	})
	_, err := client.Extract(context.Background(), "test")
	if err == nil || !strings.Contains(err.Error(), "HTTP 401") {
		t.Fatalf("err = %v, want HTTP 401", err)
	}
}
