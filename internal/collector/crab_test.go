package collector

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCrabProviderFetchPage(t *testing.T) {
	var gotToken string
	var gotTaskTypes []string
	var gotStartIndex string
	var gotPlatform string
	var gotTag string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotToken = r.Header.Get("token")
		gotTaskTypes = r.URL.Query()["task_types"]
		gotStartIndex = r.URL.Query().Get("start_index")
		gotPlatform = r.URL.Query().Get("platform")
		gotTag = r.URL.Query().Get("tag")
		_, _ = fmt.Fprint(w, `{
			"code": 0,
			"data": [{
				"id": "task-1",
				"title": "测试通告",
				"brand": "测试品牌",
				"fans_threshold": 1000,
				"max_fans": 10000,
				"min_reward": 100,
				"max_reward": 500,
				"end_time": 1797326131,
				"start_time": 1796116750,
				"platform": 1,
				"kol_domains": ["探店", "教育"],
				"tags": ["visit_shop", "hot", "viewed"],
				"creative_type": 1
			}, {
				"id": "task-2",
				"title": "非探店通告",
				"brand": "测试品牌",
				"platform": 1,
				"kol_domains": ["母婴"],
				"tags": ["hot"],
				"creative_type": 1
			}],
			"meta": {"total": 2, "size": 20, "start_index": 1}
		}`)
	}))
	defer server.Close()

	provider := NewCrabProvider(CrabOptions{
		BaseURL:   server.URL,
		Token:     "test-token",
		Timeout:   5 * time.Second,
		PageSize:  20,
		TaskTypes: []int{1, 2, 3},
		Platform:  1,
		Tag:       "探店",
	})
	page, err := provider.FetchPage(context.Background(), PageRequest{Limit: 20})
	if err != nil {
		t.Fatalf("FetchPage: %v", err)
	}
	if gotToken != "test-token" {
		t.Fatalf("token header = %q", gotToken)
	}
	if len(gotTaskTypes) != 3 || gotTaskTypes[0] != "1" || gotTaskTypes[2] != "3" {
		t.Fatalf("task_types = %v", gotTaskTypes)
	}
	if gotStartIndex != "1" {
		t.Fatalf("start_index = %q", gotStartIndex)
	}
	if gotPlatform != "1" || gotTag != "探店" {
		t.Fatalf("platform/tag = %q/%q", gotPlatform, gotTag)
	}
	if len(page.Items) != 1 {
		t.Fatalf("items = %d", len(page.Items))
	}
	item := page.Items[0]
	if item.ExternalID != "task-1" || item.Title != "测试通告" {
		t.Fatalf("item = %+v", item)
	}
	if !item.NeedsDetail {
		t.Fatal("list item should need detail")
	}
	if item.Category != "探店/教育" || item.ContentFormat != "图文" {
		t.Fatalf("category/format = %q/%q", item.Category, item.ContentFormat)
	}
	if page.HasMore {
		t.Fatal("HasMore = true, want false")
	}
}

func TestCrabProviderFetchDetail(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/task/task-1" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("source") != "copy" {
			t.Fatalf("source = %s", r.URL.Query().Get("source"))
		}
		_, _ = fmt.Fprint(w, `{
			"code": 0,
			"data": {
				"id": "task-1",
				"title": "测试通告",
				"brand": "测试品牌",
				"content": "这是通告详情\n第二行",
				"fans_threshold": 1000,
				"max_fans": 10000,
				"min_reward": 100,
				"max_reward": 500,
				"giveaway_item": "样品",
				"giveaway_price": 30,
				"end_time": 1797326131,
				"start_time": 1796116750,
				"platform": 1,
				"kol_domains": ["母婴"],
				"tags": ["hot"],
				"creative_type": 2
			}
		}`)
	}))
	defer server.Close()

	provider := NewCrabProvider(CrabOptions{
		BaseURL: server.URL,
		Token:   "test-token",
		Timeout: 5 * time.Second,
	})
	item, err := provider.FetchDetail(context.Background(), "task-1")
	if err != nil {
		t.Fatalf("FetchDetail: %v", err)
	}
	if item.NeedsDetail {
		t.Fatal("detail should not need another detail")
	}
	if item.Content != "这是通告详情\n第二行" || item.Title != "测试通告" {
		t.Fatalf("item = %+v", item)
	}
	if item.Budget != "100-500 元；赠品：样品（价值 30 元）" {
		t.Fatalf("budget = %q", item.Budget)
	}
	if item.Deadline == "" || item.PublishedAt == nil {
		t.Fatalf("deadline/published = %q/%v", item.Deadline, item.PublishedAt)
	}
}

func TestCrabProviderRejectsMissingToken(t *testing.T) {
	provider := NewCrabProvider(CrabOptions{BaseURL: "http://127.0.0.1"})
	_, err := provider.FetchPage(context.Background(), PageRequest{})
	if err != ErrProviderDisabled {
		t.Fatalf("err = %v, want ErrProviderDisabled", err)
	}
}

func TestCrabListPayloadDecodesNumbers(t *testing.T) {
	var resp crabListResponse
	if err := json.Unmarshal([]byte(`{"code":0,"data":[{"id":"a","min_reward":100,"max_reward":200,"start_time":1796116750.0}],"meta":{"total":1,"size":20,"start_index":1}}`), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Data[0].MinReward != 100 || resp.Data[0].MaxReward != 200 {
		t.Fatalf("rewards = %d/%d", resp.Data[0].MinReward, resp.Data[0].MaxReward)
	}
}
