package announcement

import (
	"context"
	"net"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// testMongo 连接本地测试 Mongo；连不上自动 Skip。
func testMongo(t *testing.T) *mongo.Client {
	t.Helper()
	uri := os.Getenv("MONGO_TEST_URL")
	if uri == "" {
		uri = "mongodb://127.0.0.1:27018"
		conn, err := net.DialTimeout("tcp", "127.0.0.1:27018", 200*time.Millisecond)
		if err != nil {
			t.Skipf("mongo not available: %v", err)
		}
		_ = conn.Close()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	client, err := mongo.Connect(options.Client().ApplyURI(uri).SetConnectTimeout(2 * time.Second))
	if err != nil {
		t.Skipf("mongo connect: %v", err)
	}
	if err := client.Ping(ctx, nil); err != nil {
		_ = client.Disconnect(context.Background())
		t.Skipf("mongo ping: %v", err)
	}
	t.Cleanup(func() {
		_ = client.Disconnect(context.Background())
	})
	return client
}

func testDatabase(t *testing.T, client *mongo.Client, name string) *mongo.Database {
	t.Helper()
	db := client.Database(name)
	t.Cleanup(func() {
		_ = db.Drop(context.Background())
	})
	return db
}

// TestMongoMigrateAnnouncementRaw 验证旧 content 迁移到 announcement_raw。
func TestMongoMigrateAnnouncementRaw(t *testing.T) {
	client := testMongo(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	db := testDatabase(t, client, "assistant_announcement_raw_migration_test")
	announcements := db.Collection("announcements")
	id := bson.NewObjectID()
	now := time.Now().UTC()
	if _, err := announcements.InsertOne(ctx, bson.M{
		"_id":        id,
		"source":     SourceText,
		"title":      "旧通告",
		"content":    "旧正文",
		"summary":    "旧摘要",
		"created_at": now,
		"updated_at": now,
	}); err != nil {
		t.Fatalf("insert legacy: %v", err)
	}

	if err := MigrateAnnouncementRaw(ctx, db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := MigrateAnnouncementRaw(ctx, db); err != nil {
		t.Fatalf("migrate again: %v", err)
	}

	var legacy struct {
		Content        string `bson:"content"`
		ContentPreview string `bson:"content_preview"`
	}
	if err := announcements.FindOne(ctx, bson.M{"_id": id}).Decode(&legacy); err != nil {
		t.Fatalf("find announcement: %v", err)
	}
	if legacy.Content != "" || legacy.ContentPreview != "旧正文" {
		t.Fatalf("announcement content/preview = %q/%q", legacy.Content, legacy.ContentPreview)
	}

	rawStore := NewMongoRawStore(db)
	raw, err := rawStore.Get(ctx, id)
	if err != nil {
		t.Fatalf("get raw: %v", err)
	}
	if raw.RawContent != "旧正文" || raw.RawFields.Title != "旧通告" {
		t.Fatalf("raw = %+v", raw)
	}
	count, err := db.Collection("announcement_raw").CountDocuments(ctx, bson.M{"announcement_id": id})
	if err != nil {
		t.Fatalf("count raw: %v", err)
	}
	if count != 1 {
		t.Fatalf("raw count = %d, want 1", count)
	}
}

// TestMongoRawStoreOverwrite 验证 announcement_raw 每个通告只保留最新一份。
func TestMongoRawStoreOverwrite(t *testing.T) {
	client := testMongo(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	db := testDatabase(t, client, "assistant_announcement_raw_test")
	store := NewMongoRawStore(db)
	if err := store.EnsureIndexes(ctx); err != nil {
		t.Fatalf("EnsureIndexes: %v", err)
	}

	announcementID := bson.NewObjectID()
	if err := store.Upsert(ctx, &AnnouncementRaw{
		AnnouncementID: announcementID,
		Source:         SourceCrab,
		ExternalID:     "raw-1",
		RawContent:     "第一版正文",
		RawFields:      RawFields{Category: "足球垂类"},
		Payload:        map[string]any{"version": 1},
	}); err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	if err := store.Upsert(ctx, &AnnouncementRaw{
		AnnouncementID: announcementID,
		Source:         SourceCrab,
		ExternalID:     "raw-1",
		RawContent:     "第二版正文",
		RawFields:      RawFields{Category: "美食博主"},
		Payload:        map[string]any{"version": 2},
	}); err != nil {
		t.Fatalf("second upsert: %v", err)
	}

	got, err := store.Get(ctx, announcementID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.RawContent != "第二版正文" || got.RawFields.Category != "美食博主" {
		t.Fatalf("raw = %+v", got)
	}
	count, err := db.Collection("announcement_raw").CountDocuments(ctx, bson.M{"announcement_id": announcementID})
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 1 {
		t.Fatalf("count = %d, want 1", count)
	}
}

// TestMongoListVisibility 验证小程序来源筛选：系统通告/个人导入。
func TestMongoListVisibility(t *testing.T) {
	client := testMongo(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	db := testDatabase(t, client, "assistant_announcement_list_test")
	store := NewMongoStore(db)
	now := time.Now().UTC()
	rows := []bson.M{
		{
			"_id": bson.NewObjectID(), "owner_openid": "admin", "source": SourceCrab,
			"visibility": VisibilityPublic, "external_id": "public-1", "title": "公开通告",
			"content_format": "图文", "city": "上海/杭州", "category": "美食/探店",
			"created_at": now, "updated_at": now,
		},
		{
			"_id": bson.NewObjectID(), "owner_openid": "admin", "source": SourceCrab,
			"external_id": "legacy-crab", "title": "旧采集通告",
			"content_format": "视频", "city": "北京", "category": "美食",
			"created_at": now, "updated_at": now,
		},
		{
			"_id": bson.NewObjectID(), "owner_openid": "user-a", "source": SourceText,
			"visibility": VisibilityPrivate, "title": "我的导入", "category": "穿搭",
			"created_at": now, "updated_at": now,
		},
		{
			"_id": bson.NewObjectID(), "owner_openid": "user-a", "source": SourceText,
			"title": "旧私有导入", "created_at": now, "updated_at": now,
		},
		{
			"_id": bson.NewObjectID(), "owner_openid": "user-b", "source": SourceText,
			"visibility": VisibilityPrivate, "title": "别人的导入", "created_at": now, "updated_at": now,
		},
	}
	if _, err := db.Collection("announcements").InsertMany(ctx, rows); err != nil {
		t.Fatalf("insert announcements: %v", err)
	}

	publicRows, publicTotal, err := store.List(ctx, "user-a", ListQuery{Visibility: VisibilityPublic, Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("list public: %v", err)
	}
	if publicTotal != 2 || len(publicRows) != 2 {
		t.Fatalf("public total/items = %d/%d", publicTotal, len(publicRows))
	}
	privateRows, privateTotal, err := store.List(ctx, "user-a", ListQuery{Visibility: VisibilityPrivate, Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("list private: %v", err)
	}
	if privateTotal != 2 || len(privateRows) != 2 {
		t.Fatalf("private total/items = %d/%d", privateTotal, len(privateRows))
	}
	allRows, allTotal, err := store.List(ctx, "user-a", ListQuery{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	if allTotal != 4 || len(allRows) != 4 {
		t.Fatalf("all total/items = %d/%d", allTotal, len(allRows))
	}
	formatRows, formatTotal, err := store.List(ctx, "user-a", ListQuery{
		Visibility:    VisibilityPublic,
		ContentFormat: "图文",
		Page:          1,
		PageSize:      20,
	})
	if err != nil {
		t.Fatalf("list content format: %v", err)
	}
	if formatTotal != 1 || len(formatRows) != 1 || formatRows[0].Title != "公开通告" {
		t.Fatalf("content format total/items = %d/%v", formatTotal, formatRows)
	}
	regionRows, regionTotal, err := store.List(ctx, "user-a", ListQuery{
		Visibility: VisibilityPublic,
		Region:     "上海",
		Page:       1,
		PageSize:   20,
	})
	if err != nil {
		t.Fatalf("list region: %v", err)
	}
	if regionTotal != 1 || len(regionRows) != 1 || regionRows[0].Title != "公开通告" {
		t.Fatalf("region total/items = %d/%v", regionTotal, regionRows)
	}
	categoryRows, categoryTotal, err := store.List(ctx, "user-a", ListQuery{
		Visibility: VisibilityPublic,
		Category:   "美食",
		Page:       1,
		PageSize:   20,
	})
	if err != nil {
		t.Fatalf("list category: %v", err)
	}
	if categoryTotal != 2 || len(categoryRows) != 2 {
		t.Fatalf("category total/items = %d/%v", categoryTotal, categoryRows)
	}
	tagRows, tagTotal, err := store.List(ctx, "user-a", ListQuery{
		Visibility: VisibilityPublic,
		Category:   "探店",
		Page:       1,
		PageSize:   20,
	})
	if err != nil {
		t.Fatalf("list category tag: %v", err)
	}
	if tagTotal != 1 || len(tagRows) != 1 || tagRows[0].Title != "公开通告" {
		t.Fatalf("category tag total/items = %d/%v", tagTotal, tagRows)
	}
}

// TestMongoListMatchable 验证「有匹配账号」在分页前按粉丝/受众/城市等级过滤。
func TestMongoListMatchable(t *testing.T) {
	client := testMongo(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	db := testDatabase(t, client, "assistant_announcement_matchable_test")
	store := NewMongoStore(db)
	now := time.Now().UTC()
	base := func(key string, offset time.Duration) bson.M {
		return bson.M{
			"_id":          bson.NewObjectID(),
			"owner_openid": "admin",
			"source":       SourceCrab,
			"visibility":   VisibilityPublic,
			"external_id":  key,
			"title":        key,
			"created_at":   now.Add(offset),
			"updated_at":   now.Add(offset),
		}
	}
	docs := []bson.M{
		base("no-limits", -9*time.Minute),
		base("fans-range", -8*time.Minute),
		base("fans-high", -7*time.Minute),
		base("audience-match", -6*time.Minute),
		base("audience-miss", -5*time.Minute),
		base("city-match", -4*time.Minute),
		base("city-miss", -3*time.Minute),
		base("both-match", -2*time.Minute),
		base("removed", -1*time.Minute),
	}
	docs[1]["fans_min"], docs[1]["fans_max"] = 1000, 10000
	docs[2]["fans_min"] = 20000
	docs[3]["audience"] = "女性向"
	docs[4]["audience"] = "母婴"
	docs[5]["city_tier"] = "一线城市"
	docs[6]["city_tier"] = "三线及以下"
	docs[7]["audience"] = "女性向/亲子"
	docs[7]["city_tier"] = "一线城市/新一线城市"
	docs[8]["removed_at"] = now
	docs[0]["city"] = "上海"
	docs[1]["city"] = "上海/杭州"
	docs[2]["city"] = "上海"
	docs[3]["city"] = "北京"
	docs[4]["city"] = "北京"
	docs[5]["city"] = "北京"
	docs[6]["city"] = "北京"
	docs[7]["city"] = "上海"
	docs[8]["city"] = "上海"
	if _, err := db.Collection("announcements").InsertMany(ctx, docs); err != nil {
		t.Fatalf("insert: %v", err)
	}

	query := ListQuery{
		Visibility: VisibilityPublic,
		Matchable:  true,
		MatchAccounts: []MatchAccount{
			{Fans: 5000, Audience: "女性向", CityTier: "一线城市"},
		},
		Page:     1,
		PageSize: 2,
	}
	rows, total, err := store.List(ctx, "user-a", query)
	if err != nil {
		t.Fatalf("list matchable: %v", err)
	}
	if total != 5 || len(rows) != 2 {
		t.Fatalf("total/items = %d/%d, want 5/2", total, len(rows))
	}
	if rows[0].Title != "both-match" || rows[1].Title != "city-match" {
		t.Fatalf("page 1 = %q, %q", rows[0].Title, rows[1].Title)
	}

	query.Page = 3
	rows, total, err = store.List(ctx, "user-a", query)
	if err != nil {
		t.Fatalf("list matchable page 3: %v", err)
	}
	if total != 5 || len(rows) != 1 || rows[0].Title != "no-limits" {
		t.Fatalf("page 3 total/items = %d/%v", total, rows)
	}

	// 账号受众/城市等级为空视为待确认，只受粉丝区间限制。
	query.Page = 1
	query.PageSize = 20
	query.MatchAccounts = []MatchAccount{{Fans: 5000}}
	rows, total, err = store.List(ctx, "user-a", query)
	if err != nil {
		t.Fatalf("list matchable pending: %v", err)
	}
	if total != 7 || len(rows) != 7 {
		t.Fatalf("pending total/items = %d/%d, want 7/7", total, len(rows))
	}
	for _, row := range rows {
		if row.Title == "fans-high" || row.Title == "removed" {
			t.Fatalf("unexpected row %q", row.Title)
		}
	}

	// 地区与匹配账号组合时两个条件都要生效。
	query.Page = 1
	query.PageSize = 20
	query.MatchAccounts = []MatchAccount{
		{Fans: 5000, Audience: "女性向", CityTier: "一线城市"},
	}
	query.Region = "上海"
	rows, total, err = store.List(ctx, "user-a", query)
	if err != nil {
		t.Fatalf("list matchable region: %v", err)
	}
	if total != 3 || len(rows) != 3 {
		t.Fatalf("matchable region total/items = %d/%d, want 3/3", total, len(rows))
	}
	for _, row := range rows {
		if row.Title == "fans-high" || row.Title == "removed" {
			t.Fatalf("unexpected matchable region row %q", row.Title)
		}
	}
	query.Region = ""

	// 没有活跃账号时列表为空，不能退化成全部通告。
	query.MatchAccounts = nil
	rows, total, err = store.List(ctx, "user-a", query)
	if err != nil {
		t.Fatalf("list matchable no accounts: %v", err)
	}
	if total != 0 || len(rows) != 0 {
		t.Fatalf("no accounts total/items = %d/%d", total, len(rows))
	}
}

// TestMongoListExpired 验证默认过滤已截止通告，include_expired 可包含历史。
func TestMongoListExpired(t *testing.T) {
	client := testMongo(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	db := testDatabase(t, client, "assistant_announcement_expired_test")
	store := NewMongoStore(db)
	now := time.Now().In(time.FixedZone("Asia/Shanghai", 8*60*60))
	format := func(at time.Time) string { return at.Format("2006-01-02 15:04") }
	docs := []bson.M{
		{
			"_id": bson.NewObjectID(), "owner_openid": "admin", "source": SourceCrab,
			"visibility": VisibilityPublic, "external_id": "expired", "title": "已截止",
			"deadline": format(now.Add(-2 * time.Hour)), "created_at": now.Add(-2 * time.Minute),
		},
		{
			"_id": bson.NewObjectID(), "owner_openid": "admin", "source": SourceCrab,
			"visibility": VisibilityPublic, "external_id": "active", "title": "未截止",
			"deadline": format(now.Add(2 * time.Hour)), "created_at": now.Add(-1 * time.Minute),
		},
		{
			"_id": bson.NewObjectID(), "owner_openid": "admin", "source": SourceCrab,
			"visibility": VisibilityPublic, "external_id": "no-deadline", "title": "无截止",
			"created_at": now,
		},
	}
	if _, err := db.Collection("announcements").InsertMany(ctx, docs); err != nil {
		t.Fatalf("insert: %v", err)
	}

	rows, total, err := store.List(ctx, "user-a", ListQuery{Visibility: VisibilityPublic, Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("list active: %v", err)
	}
	if total != 2 || len(rows) != 2 {
		t.Fatalf("active total/items = %d/%d, want 2/2", total, len(rows))
	}
	for _, row := range rows {
		if row.Title == "已截止" {
			t.Fatalf("expired row leaked: %v", row)
		}
	}

	rows, total, err = store.List(ctx, "user-a", ListQuery{
		Visibility:     VisibilityPublic,
		IncludeExpired: true,
		Page:           1,
		PageSize:       20,
	})
	if err != nil {
		t.Fatalf("list include expired: %v", err)
	}
	if total != 3 || len(rows) != 3 {
		t.Fatalf("include expired total/items = %d/%d, want 3/3", total, len(rows))
	}
}

// TestMongoListBudgetSort 验证预算降序和默认时间排序。
func TestMongoListBudgetSort(t *testing.T) {
	client := testMongo(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	db := testDatabase(t, client, "assistant_announcement_sort_test")
	store := NewMongoStore(db)
	now := time.Now().UTC()
	docs := []bson.M{
		{
			"_id": bson.NewObjectID(), "owner_openid": "admin", "source": SourceCrab,
			"visibility": VisibilityPublic, "external_id": "budget-low", "title": "低预算",
			"budget": "100 元", "budget_value": 100, "created_at": now.Add(-2 * time.Minute),
		},
		{
			"_id": bson.NewObjectID(), "owner_openid": "admin", "source": SourceCrab,
			"visibility": VisibilityPublic, "external_id": "budget-high", "title": "高预算",
			"budget": "5000 元", "budget_value": 5000, "created_at": now.Add(-1 * time.Minute),
		},
		{
			"_id": bson.NewObjectID(), "owner_openid": "admin", "source": SourceCrab,
			"visibility": VisibilityPublic, "external_id": "budget-zero", "title": "无现金预算",
			"budget": "佣金 10%", "budget_value": 0, "created_at": now,
		},
	}
	if _, err := db.Collection("announcements").InsertMany(ctx, docs); err != nil {
		t.Fatalf("insert: %v", err)
	}

	rows, total, err := store.List(ctx, "user-a", ListQuery{
		Visibility: VisibilityPublic,
		Sort:       "budget_desc",
		Page:       1,
		PageSize:   20,
	})
	if err != nil {
		t.Fatalf("list budget: %v", err)
	}
	if total != 3 || len(rows) != 3 {
		t.Fatalf("total/items = %d/%d", total, len(rows))
	}
	if rows[0].Budget != "5000 元" || rows[1].Budget != "100 元" || rows[2].Budget != "佣金 10%" {
		t.Fatalf("budget order = %q, %q, %q", rows[0].Budget, rows[1].Budget, rows[2].Budget)
	}

	rows, _, err = store.List(ctx, "user-a", ListQuery{
		Visibility: VisibilityPublic,
		Page:       1,
		PageSize:   20,
	})
	if err != nil {
		t.Fatalf("list default: %v", err)
	}
	if rows[0].Title != "无现金预算" || rows[1].Title != "高预算" || rows[2].Title != "低预算" {
		t.Fatalf("default order = %q, %q, %q", rows[0].Title, rows[1].Title, rows[2].Title)
	}
}

// TestMongoDeleteRegistrationsByAccount 验证删账号时只清理该账号的报名记录。
func TestMongoDeleteRegistrationsByAccount(t *testing.T) {
	client := testMongo(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	db := testDatabase(t, client, "assistant_registration_delete_test")
	store := NewMongoRegistrationStore(db)
	now := time.Now().UTC()
	accountA := bson.NewObjectID()
	accountB := bson.NewObjectID()
	docs := []interface{}{
		bson.M{"announcement_id": bson.NewObjectID(), "owner_openid": "user-a", "account_id": accountA, "status": StatusRegistered, "scheduled_at": now, "registered_at": now, "created_at": now, "updated_at": now},
		bson.M{"announcement_id": bson.NewObjectID(), "owner_openid": "user-a", "account_id": accountA, "status": StatusCompleted, "scheduled_at": now, "registered_at": now, "created_at": now, "updated_at": now},
		bson.M{"announcement_id": bson.NewObjectID(), "owner_openid": "user-a", "account_id": accountB, "status": StatusRegistered, "scheduled_at": now, "registered_at": now, "created_at": now, "updated_at": now},
		bson.M{"announcement_id": bson.NewObjectID(), "owner_openid": "user-b", "account_id": accountA, "status": StatusRegistered, "scheduled_at": now, "registered_at": now, "created_at": now, "updated_at": now},
	}
	if _, err := db.Collection("registrations").InsertMany(ctx, docs); err != nil {
		t.Fatalf("insert registrations: %v", err)
	}

	deleted, err := store.DeleteByAccount(ctx, "user-a", accountA)
	if err != nil {
		t.Fatalf("delete registrations: %v", err)
	}
	if deleted != 2 {
		t.Fatalf("deleted = %d, want 2", deleted)
	}
	if remaining, err := db.Collection("registrations").CountDocuments(ctx, bson.M{}); err != nil || remaining != 2 {
		t.Fatalf("remaining = %d, err = %v, want 2", remaining, err)
	}
}

// TestMongoUpsertCollectedShared 需要本地 Mongo；连不上自动 Skip。
func TestMongoUpsertCollectedShared(t *testing.T) {
	client := testMongo(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	db := testDatabase(t, client, "assistant_announcement_store_test")
	store := NewMongoStore(db)

	now := time.Now().UTC()
	item := &Announcement{
		Source:           SourceCrab,
		ExternalID:       "shared-1",
		Visibility:       VisibilityPublic,
		Title:            "初始标题",
		ContentPreview:   "正文",
		ExtractionStatus: "ok",
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	id, created, err := store.UpsertCollected(ctx, "owner-a", item)
	if err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	if !created {
		t.Fatal("first upsert should create")
	}

	item.Title = "更新标题"
	item.UpdatedAt = now.Add(time.Minute)
	id2, created, err := store.UpsertCollected(ctx, "owner-b", item)
	if err != nil {
		t.Fatalf("second upsert: %v", err)
	}
	if created {
		t.Fatal("second upsert should update")
	}
	if id2 != id {
		t.Fatalf("id = %s, want %s", id2.Hex(), id.Hex())
	}

	got, err := store.Get(ctx, "owner-b", id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Title != "更新标题" || got.VisibilityOrDefault() != VisibilityPublic {
		t.Fatalf("item = %+v", got)
	}
	var count int64
	count, err = db.Collection("announcements").CountDocuments(ctx, bson.M{"source": SourceCrab, "external_id": "shared-1"})
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 1 {
		t.Fatalf("count = %d, want 1", count)
	}
}
