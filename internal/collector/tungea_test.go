package collector

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const tungeaTestItem = `{
  "id": "2128331339783520258",
  "noticeNo": "TG202612030581",
  "title": "北京环球影城周边酒店-达人邀约",
  "coverImage": "https://res.tungea.com/cover.jpeg",
  "requirements": "【商单类型】：红书万粉优质达人\n【达人要求】：形象气质佳\n①品牌：洲际旗下五星酒店\n【笔记要求】：发布 1 篇图文笔记",
  "requirementsImages": "[\"https://res.tungea.com/req.jpeg\"]",
  "minFans": 10000,
  "maxFans": 100000,
  "minPaymentAmount": 60,
  "maxPaymentAmount": 200,
  "minCommissionRate": 0,
  "maxCommissionRate": 0,
  "paymentType": "FEE",
  "taskModel": "FANS_LADDER",
  "deadline": "2026-12-19 16:29:00",
  "tags": "[\"美妆时尚\",\"生活记录\",\"酒店旅游\"]",
  "noticeType": "REAL",
  "status": "ONLINE",
  "isShowHomepage": true,
  "isLowQuality": false,
  "noticePlatformTypes": ["XIAOHONGSHU"],
  "noticeCities": ["北京市"],
  "citiesStr": "北京市",
  "createTime": "2026-12-03 11:31:49",
  "collectTime": "2026-12-03 11:31:49",
  "userPhone": "19922580737",
  "userNickname": "Hattie",
  "sourcePlatform": "探鲸",
  "applyLink": "https://example.com/apply"
}`

func TestTungeaFetchPage(t *testing.T) {
	var gotPageNum, gotPageSize string
	var gotBody tungeaPageRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != tungeaPagePath {
			t.Fatalf("path = %s", r.URL.Path)
		}
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s", r.Method)
		}
		if got := r.Header.Get("platform"); got != "mp-weixin" {
			t.Fatalf("platform header = %q", got)
		}
		gotPageNum = r.URL.Query().Get("pageNum")
		gotPageSize = r.URL.Query().Get("pageSize")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		fmt.Fprintf(w, `{"code":200,"message":"操作成功","total":120,"data":[%s,
			{"id":"offline","title":"下线","status":"OFFLINE","noticeType":"REAL","isShowHomepage":true},
			{"id":"low","title":"低质","status":"ONLINE","noticeType":"REAL","isShowHomepage":true,"isLowQuality":true}
		]}`, tungeaTestItem)
	}))
	defer server.Close()

	p := NewTungeaProvider(TungeaOptions{BaseURL: server.URL, PageSize: 50})
	page, err := p.FetchPage(context.Background(), PageRequest{Cursor: "2", Limit: 50})
	if err != nil {
		t.Fatalf("FetchPage: %v", err)
	}
	if gotPageNum != "2" || gotPageSize != "50" {
		t.Fatalf("pageNum/pageSize = %q/%q", gotPageNum, gotPageSize)
	}
	if gotBody.NoticeType != "REAL" || !gotBody.IsShowHomepage || gotBody.ShowLowQuality {
		t.Fatalf("unexpected body: %+v", gotBody)
	}
	if len(gotBody.NoticePlatformTypes) != 1 || gotBody.NoticePlatformTypes[0] != "XIAOHONGSHU" {
		t.Fatalf("platform types = %#v", gotBody.NoticePlatformTypes)
	}
	if page.Total != 120 {
		t.Fatalf("total = %d", page.Total)
	}
	if !page.HasMore {
		t.Fatal("HasMore = false, want true")
	}
	if page.NextCursor != "3" {
		t.Fatalf("next cursor = %q", page.NextCursor)
	}
	if len(page.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(page.Items))
	}

	item := page.Items[0]
	if item.ExternalID != "2128331339783520258" {
		t.Fatalf("external id = %q", item.ExternalID)
	}
	if item.Budget != "60-200 元；粉丝阶梯" {
		t.Fatalf("budget = %q", item.Budget)
	}
	if item.Deadline != "2026-12-19 16:29" {
		t.Fatalf("deadline = %q", item.Deadline)
	}
	if item.City != "北京市" {
		t.Fatalf("city = %q", item.City)
	}
	if item.FansMin != 10000 || item.FansMax != 100000 {
		t.Fatalf("fans = %d-%d", item.FansMin, item.FansMax)
	}
	if item.Category != "美妆/时尚/生活/旅行" {
		t.Fatalf("category = %q", item.Category)
	}
	if item.ContentFormat != "图文" {
		t.Fatalf("content format = %q", item.ContentFormat)
	}
	if item.Brand != "洲际旗下五星酒店" {
		t.Fatalf("brand = %q", item.Brand)
	}
	if item.Link != "https://example.com/apply" {
		t.Fatalf("link = %q", item.Link)
	}
	if !item.SkipImageSync {
		t.Fatal("SkipImageSync = false, want true when images are disabled")
	}
	if len(item.ImageURLs) != 0 {
		t.Fatalf("image urls = %v, want empty", item.ImageURLs)
	}
	if item.NeedsDetail {
		t.Fatal("NeedsDetail = true, want false")
	}
	if _, ok := item.RawPayload["userPhone"]; ok {
		t.Fatal("raw payload should not contain userPhone")
	}
	if item.PublishedAt == nil || item.PublishedAt.UTC().Format(time.RFC3339) != "2026-12-03T03:31:49Z" {
		t.Fatalf("published at = %v", item.PublishedAt)
	}
	for _, tag := range []string{"小红书", "粉丝阶梯", "费用"} {
		if !containsString(item.Tags, tag) {
			t.Fatalf("tags %v missing %q", item.Tags, tag)
		}
	}
}

func TestTungeaFetchPageLastPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"code":200,"message":"ok","total":120,"data":[%s]}`, tungeaTestItem)
	}))
	defer server.Close()

	p := NewTungeaProvider(TungeaOptions{BaseURL: server.URL, PageSize: 50})
	page, err := p.FetchPage(context.Background(), PageRequest{Cursor: "3", Limit: 50})
	if err != nil {
		t.Fatalf("FetchPage: %v", err)
	}
	if page.NextCursor != "4" {
		t.Fatalf("next cursor = %q", page.NextCursor)
	}
	// 3 * 50 = 150 > 120，最后一页不再继续。
	if page.HasMore {
		t.Fatal("HasMore = true, want false")
	}
}

func TestTungeaFetchDetail(t *testing.T) {
	var gotAuth, gotID string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != tungeaDetailPath {
			t.Fatalf("path = %s", r.URL.Path)
		}
		gotAuth = r.Header.Get("authorization")
		gotID = r.URL.Query().Get("id")
		fmt.Fprintf(w, `{"code":200,"message":"ok","data":%s}`, tungeaTestItem)
	}))
	defer server.Close()

	p := NewTungeaProvider(TungeaOptions{BaseURL: server.URL, Token: "test-token"})
	draft, err := p.FetchDetail(context.Background(), "2128331339783520258")
	if err != nil {
		t.Fatalf("FetchDetail: %v", err)
	}
	if gotAuth != "Bearer test-token" {
		t.Fatalf("authorization = %q", gotAuth)
	}
	if gotID != "2128331339783520258" {
		t.Fatalf("id = %q", gotID)
	}
	if draft.ExternalID != "2128331339783520258" || draft.NeedsDetail {
		t.Fatalf("unexpected draft: %+v", draft)
	}
}

func TestTungeaFetchDetailWithoutToken(t *testing.T) {
	p := NewTungeaProvider(TungeaOptions{BaseURL: "http://127.0.0.1"})
	_, err := p.FetchDetail(context.Background(), "1")
	if err == nil || !strings.Contains(err.Error(), ErrProviderDisabled.Error()) {
		t.Fatalf("err = %v, want provider disabled", err)
	}
}

func TestTungeaBudget(t *testing.T) {
	cases := []struct {
		name string
		item tungeaNotice
		want string
	}{
		{"fee range", tungeaNotice{PaymentType: "FEE", MinPaymentAmount: 60, MaxPaymentAmount: 200}, "60-200 元"},
		{"fee fixed", tungeaNotice{PaymentType: "FEE", MinPaymentAmount: 2000, MaxPaymentAmount: 2000}, "2000 元"},
		{"fee empty", tungeaNotice{PaymentType: "FEE"}, "费用面议"},
		{"self highest", tungeaNotice{PaymentType: "SELF", MaxPaymentAmount: 500}, "自报价 最高 500 元"},
		{"self range", tungeaNotice{PaymentType: "SELF", MinPaymentAmount: 500, MaxPaymentAmount: 5000}, "自报价 500-5000 元"},
		{"replace", tungeaNotice{PaymentType: "REPLACE"}, "置换"},
		{"unlimited", tungeaNotice{PaymentType: "UNLIMITED"}, "不限"},
		{"ladder", tungeaNotice{PaymentType: "FEE", MinPaymentAmount: 60, MaxPaymentAmount: 200, TaskModel: "FANS_LADDER"}, "60-200 元；粉丝阶梯"},
		{"commission", tungeaNotice{PaymentType: "FEE", MinPaymentAmount: 100, MaxPaymentAmount: 100, MinCommissionRate: 10, MaxCommissionRate: 20}, "100 元；佣金 10%-20%"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tungeaBudget(tc.item); got != tc.want {
				t.Fatalf("budget = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestTungeaImagesEnabled(t *testing.T) {
	p := NewTungeaProvider(TungeaOptions{DownloadImages: true})
	draft, ok := p.mapNotice(json.RawMessage(tungeaTestItem))
	if !ok {
		t.Fatal("mapNotice skipped item")
	}
	if draft.SkipImageSync {
		t.Fatal("SkipImageSync = true, want false")
	}
	if len(draft.ImageURLs) != 2 {
		t.Fatalf("image urls = %v, want cover + requirement image", draft.ImageURLs)
	}
}

func TestTungeaHelpers(t *testing.T) {
	if got := tungeaContentFormat("发布 1 篇图文笔记"); got != "图文" {
		t.Fatalf("format = %q", got)
	}
	if got := tungeaContentFormat("图文或视频都可以"); got != "图文/视频" {
		t.Fatalf("format = %q", got)
	}
	if got := tungeaDeadline("2026-12-19 16:29:00"); got != "2026-12-19 16:29" {
		t.Fatalf("deadline = %q", got)
	}
	if got := tungeaDeadline(""); got != "" {
		t.Fatalf("deadline = %q", got)
	}
	tags := parseTungeaStringArray(`["美妆时尚","生活记录"]`)
	if len(tags) != 2 || tags[0] != "美妆时尚" {
		t.Fatalf("tags = %#v", tags)
	}
	if got := tungeaCategory(tags, ""); got != "美妆/时尚/生活" {
		t.Fatalf("category = %q", got)
	}
	categoryCases := map[string]string{
		"汕头小红书美食类千粉万粉实探":      "探店/美食",
		"北京环球影城周边酒店-达人邀约":     "旅行",
		"昆明皮肤管理门店探店":          "探店/美妆",
		"广州黄埔嘉心悦月子中心招募出镜摆拍达人": "母婴",
		"深圳福田高空城景中西餐厅":        "美食",
		"苏州某超市开业活动线下打卡":       "探店",
		"上海 服装品牌达人探店招募 合理自报价": "探店/穿搭",
		"抖音招募谷氨酰胺产品达人":        "",
	}
	for text, want := range categoryCases {
		if got := tungeaCategory(nil, text); got != want {
			t.Fatalf("category(%q) = %q, want %q", text, got, want)
		}
	}
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
