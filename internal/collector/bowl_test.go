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

const bowlTestItem = `{
  "id": 10001,
  "title": "1",
  "brandTitle": "",
  "platformType": "RED_BOOK",
  "domain": "美食",
  "deadline": "2027-01-31",
  "fansCountRequire": true,
  "fansCountMin": "0.5",
  "fansCountMax": "",
  "accountStyle": "探店,美食/饮食",
  "photographCities": [{"provinceName":"广东省","cityCode":"440100","cityName":"广州市","address":"测试地址"}],
  "applicantsMax": 999,
  "applicants": 71,
  "notificationDescription": "<h2>测试餐厅探店</h2><p>图文任务，车马费 50 元</p>",
  "images": "[]",
  "remunerationType": "UNIFIED",
  "remunerationFixed": "",
  "remunerationMin": "",
  "remunerationMax": "",
  "status": "ONGOING",
  "createdAt": "2026-12-01 16:55:21",
  "commissionText": null,
  "gifts": [],
  "remunerationRuleInfo": {"remunerationType":"UNIFIED","remunerationSecondType":"FIXED","remunerationRuleInfoList":[{"fixedAmount":"100"}]},
  "hasSelfPrice": false,
  "travelMealFee": 0,
  "guideNoteExtraRemuneration": 0,
  "brandManagerPhone": "13800000000",
  "contractPhone": null,
  "managerName": "测试经理",
  "clientResourceName": "测试餐厅"
}`

func TestBowlFetchPage(t *testing.T) {
	var gotPage, gotSize string
	var gotBody bowlListRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != bowlListPath {
			t.Fatalf("path = %s", r.URL.Path)
		}
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s", r.Method)
		}
		if got := r.Header.Get("x-mini-app-version"); got != "1.0.0" {
			t.Fatalf("x-mini-app-version = %q", got)
		}
		gotPage = r.URL.Query().Get("page")
		gotSize = r.URL.Query().Get("size")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		fmt.Fprintf(w, `{"code":0,"message":"ok","totalCount":101,"data":[%s,
			{"id":10002,"title":"非小红书","platformType":"DOUYIN","status":"ONGOING"},
			{"id":10003,"title":"已结束","platformType":"RED_BOOK","status":"END"}
		]}`, bowlTestItem)
	}))
	defer server.Close()

	p := NewBowlProvider(BowlOptions{BaseURL: server.URL, PageSize: 50})
	page, err := p.FetchPage(context.Background(), PageRequest{Cursor: "1", Limit: 50})
	if err != nil {
		t.Fatalf("FetchPage: %v", err)
	}
	if gotPage != "1" || gotSize != "50" {
		t.Fatalf("page/size = %q/%q", gotPage, gotSize)
	}
	if len(gotBody.Status) != 2 || gotBody.Status[0] != "INIT" || gotBody.PlatformType != "RED_BOOK" {
		t.Fatalf("unexpected body: %+v", gotBody)
	}
	if gotBody.CityCode != "" {
		t.Fatalf("cityCode = %q, want empty", gotBody.CityCode)
	}
	if page.Total != 101 || !page.HasMore || page.NextCursor != "2" {
		t.Fatalf("page meta = %+v", page)
	}
	if len(page.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(page.Items))
	}

	item := page.Items[0]
	if item.ExternalID != "10001" {
		t.Fatalf("external id = %q", item.ExternalID)
	}
	if item.Title != "测试餐厅-探店" {
		t.Fatalf("title = %q", item.Title)
	}
	if item.Brand != "测试餐厅" {
		t.Fatalf("brand = %q", item.Brand)
	}
	if !strings.Contains(item.Content, "测试餐厅探店") || strings.Contains(item.Content, "<h2>") {
		t.Fatalf("content = %q", item.Content)
	}
	if item.Budget != "100 元" {
		t.Fatalf("budget = %q", item.Budget)
	}
	if item.Deadline != "2027-01-31 23:59" {
		t.Fatalf("deadline = %q", item.Deadline)
	}
	if item.City != "广州市" {
		t.Fatalf("city = %q", item.City)
	}
	if item.FansMin != 5000 || item.FansMax != 0 {
		t.Fatalf("fans = %d-%d", item.FansMin, item.FansMax)
	}
	if item.Category != "美食/探店" {
		t.Fatalf("category = %q", item.Category)
	}
	if item.ContentFormat != "图文" {
		t.Fatalf("content format = %q", item.ContentFormat)
	}
	if item.PublishedAt == nil || item.PublishedAt.UTC().Format(time.RFC3339) != "2026-12-01T08:55:21Z" {
		t.Fatalf("published at = %v", item.PublishedAt)
	}
	if !item.SkipImageSync || len(item.ImageURLs) != 0 {
		t.Fatalf("image sync = %v/%v", item.SkipImageSync, item.ImageURLs)
	}
	if _, ok := item.RawPayload["brandManagerPhone"]; ok {
		t.Fatal("raw payload should not contain brandManagerPhone")
	}
	if _, ok := item.RawPayload["contractPhone"]; ok {
		t.Fatal("raw payload should not contain contractPhone")
	}
	for _, tag := range []string{"小红书", "美食", "探店", "统一价"} {
		if !containsString(item.Tags, tag) {
			t.Fatalf("tags %v missing %q", item.Tags, tag)
		}
	}
}

func TestBowlFetchPageCityCode(t *testing.T) {
	var gotBody bowlListRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		fmt.Fprintf(w, `{"code":0,"message":"ok","totalCount":1,"data":[%s]}`, bowlTestItem)
	}))
	defer server.Close()

	p := NewBowlProvider(BowlOptions{BaseURL: server.URL, CityCode: "440100"})
	if _, err := p.FetchPage(context.Background(), PageRequest{Cursor: "1", Limit: 50}); err != nil {
		t.Fatalf("FetchPage: %v", err)
	}
	if gotBody.CityCode != "440100" {
		t.Fatalf("cityCode = %q", gotBody.CityCode)
	}
}

func TestBowlFetchPageLastPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"code":0,"message":"ok","totalCount":101,"data":[%s]}`, bowlTestItem)
	}))
	defer server.Close()

	p := NewBowlProvider(BowlOptions{BaseURL: server.URL, PageSize: 50})
	page, err := p.FetchPage(context.Background(), PageRequest{Cursor: "3", Limit: 50})
	if err != nil {
		t.Fatalf("FetchPage: %v", err)
	}
	if page.HasMore {
		t.Fatal("HasMore = true, want false")
	}
	if page.NextCursor != "4" {
		t.Fatalf("next cursor = %q", page.NextCursor)
	}
}

func TestBowlFetchDetail(t *testing.T) {
	var gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		fmt.Fprintf(w, `{"code":0,"message":"ok","data":%s}`, bowlTestItem)
	}))
	defer server.Close()

	p := NewBowlProvider(BowlOptions{BaseURL: server.URL})
	draft, err := p.FetchDetail(context.Background(), "10001")
	if err != nil {
		t.Fatalf("FetchDetail: %v", err)
	}
	if gotPath != bowlDetailPath+"10001" {
		t.Fatalf("path = %q", gotPath)
	}
	if draft.ExternalID != "10001" || draft.NeedsDetail {
		t.Fatalf("draft = %+v", draft)
	}
}

func TestBowlBudgetAndTiers(t *testing.T) {
	item := bowlNotice{
		RemunerationType: "FANS_NUMBER",
		RemunerationRuleInfo: bowlRemunerationRuleInfo{List: []bowlRemunerationRule{
			{FixedAmount: "80", LowFansNumber: "0.1", HighFansNumber: "0.9999"},
			{FixedAmount: "130", LowFansNumber: "1", HighFansNumber: "4.9999"},
			{FixedAmount: "300", LowFansNumber: "5", HighFansNumber: ""},
		}},
	}
	budget, tierText := bowlBudget(item)
	if budget != "80-300 元；粉丝阶梯" {
		t.Fatalf("budget = %q", budget)
	}
	for _, want := range []string{"0.1-1万粉 80 元", "1-5万粉 130 元", "5万粉以上 300 元"} {
		if !strings.Contains(tierText, want) {
			t.Fatalf("tier text %q missing %q", tierText, want)
		}
	}

	selfPrice := bowlNotice{RemunerationType: "TALENT_SELF_PRICE"}
	if got, _ := bowlBudget(selfPrice); got != "自报价" {
		t.Fatalf("self price budget = %q", got)
	}
}

func TestBowlShortContentFallback(t *testing.T) {
	short := strings.Replace(bowlTestItem,
		`"notificationDescription": "<h2>测试餐厅探店</h2><p>图文任务，车马费 50 元</p>"`,
		`"notificationDescription": "<p>1</p>"`, 1)
	p := NewBowlProvider(BowlOptions{})
	draft, ok := p.mapNotice(json.RawMessage(short))
	if !ok {
		t.Fatal("mapNotice skipped item")
	}
	if draft.Title != "测试餐厅-探店" {
		t.Fatalf("title = %q", draft.Title)
	}
	if !strings.Contains(draft.Content, "品牌：测试餐厅") || !strings.Contains(draft.Content, "预算：100 元") {
		t.Fatalf("content = %q", draft.Content)
	}
}

func TestBowlHelpers(t *testing.T) {
	if got := parseBowlWan("0.5"); got != 5000 {
		t.Fatalf("parse wan = %d", got)
	}
	if got := bowlDeadline("2027-01-31"); got != "2027-01-31 23:59" {
		t.Fatalf("deadline = %q", got)
	}
	text := bowlText("<h2>标题</h2><p>第一段<br>第二行</p>")
	if text != "标题\n第一段\n第二行" {
		t.Fatalf("text = %q", text)
	}
	if got := bowlContentFormat("图文任务，也接受视频"); got != "图文/视频" {
		t.Fatalf("format = %q", got)
	}
}
