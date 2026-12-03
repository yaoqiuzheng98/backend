package admin

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"xhs-pool/internal/account"
	"xhs-pool/internal/announcement"
	"xhs-pool/internal/collector"
	"xhs-pool/internal/platform/adminauth"
	"xhs-pool/internal/platform/adminweb"
	"xhs-pool/internal/platform/config"
	"xhs-pool/internal/taxonomy"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	ctxCSRF  = "admin_csrf"
	ctxAdmin = "admin_name"
)

type Handler struct {
	cfg           *config.Config
	sessions      *adminauth.Service
	tasks         *collector.TaskStore
	scheduler     *collector.Scheduler
	collector     *collector.Service
	announcements *announcement.Service
	accounts      *account.Service
	taxonomies    *taxonomy.Service
	tpl           *template.Template
}

func New(
	cfg *config.Config,
	sessions *adminauth.Service,
	tasks *collector.TaskStore,
	scheduler *collector.Scheduler,
	collectorService *collector.Service,
	announcements *announcement.Service,
	accounts *account.Service,
	taxonomies *taxonomy.Service,
	tpl *template.Template,
) *Handler {
	return &Handler{
		cfg:           cfg,
		sessions:      sessions,
		tasks:         tasks,
		scheduler:     scheduler,
		collector:     collectorService,
		announcements: announcements,
		accounts:      accounts,
		taxonomies:    taxonomies,
		tpl:           tpl,
	}
}

func (h *Handler) Register(g *gin.RouterGroup) {
	g.GET("/login", h.loginPage)
	g.POST("/login", h.login)
	g.POST("/logout", h.requireAuth, h.logout)

	a := g.Group("", h.requireAuth)
	a.GET("", h.home)
	a.GET("/", h.home)
	a.GET("/collectors", h.collectorsPage)
	a.GET("/collectors/progress", h.collectorProgress)
	a.POST("/collectors/:provider", h.saveCollector)
	a.POST("/collectors/:provider/run", h.triggerCollector)
	a.GET("/announcements", h.announcementsPage)
	a.GET("/announcements/:id", h.announcementDetailPage)
	a.GET("/taxonomies", h.taxonomiesPage)
	a.POST("/taxonomies", h.saveTaxonomy)
	a.POST("/taxonomies/:id/toggle", h.toggleTaxonomy)
	a.POST("/taxonomies/renormalize", h.renormalizeAnnouncements)
}

func (h *Handler) home(c *gin.Context) {
	c.Redirect(http.StatusFound, "/admin/collectors")
}

func (h *Handler) loginPage(c *gin.Context) {
	if _, ok := h.sessions.Resolve(cookieValue(c, adminauth.CookieName)); ok {
		c.Redirect(http.StatusFound, "/admin/collectors")
		return
	}
	h.render(c, "admin/login", adminweb.Page{
		Title: "登录",
		Data: gin.H{
			"Configured": h.sessions.Configured(),
			"Err":        "",
			"Next":       safeNext(c.Query("next")),
		},
	})
}

func (h *Handler) login(c *gin.Context) {
	if !h.sessions.Authenticate(c.PostForm("username"), c.PostForm("password")) {
		h.render(c, "admin/login", adminweb.Page{
			Title: "登录",
			Data: gin.H{
				"Configured": h.sessions.Configured(),
				"Err":        "账号或密码错误",
				"Next":       safeNext(c.PostForm("next")),
			},
		})
		return
	}
	token, _, err := h.sessions.CreateSession()
	if err != nil {
		h.render(c, "admin/login", adminweb.Page{
			Title: "登录",
			Data: gin.H{
				"Configured": true,
				"Err":        "创建会话失败",
				"Next":       safeNext(c.PostForm("next")),
			},
		})
		return
	}
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(adminauth.CookieName, token, int(h.sessions.TTL().Seconds()), "/admin", "", adminweb.IsHTTPS(c), true)
	c.Redirect(http.StatusFound, safeNext(c.PostForm("next")))
}

func (h *Handler) logout(c *gin.Context) {
	token := cookieValue(c, adminauth.CookieName)
	h.sessions.Destroy(token)
	c.SetCookie(adminauth.CookieName, "", -1, "/admin", "", adminweb.IsHTTPS(c), true)
	c.Redirect(http.StatusFound, "/admin/login")
}

func (h *Handler) requireAuth(c *gin.Context) {
	token := cookieValue(c, adminauth.CookieName)
	csrf, ok := h.sessions.Resolve(token)
	if !ok {
		next := url.QueryEscape(c.Request.URL.RequestURI())
		c.Redirect(http.StatusFound, "/admin/login?next="+next)
		c.Abort()
		return
	}
	c.Set(ctxCSRF, csrf)
	c.Set(ctxAdmin, h.cfg.Admin.Username)
	if c.Request.Method == http.MethodPost {
		got := c.PostForm("_csrf")
		if subtle.ConstantTimeCompare([]byte(got), []byte(csrf)) != 1 {
			c.String(http.StatusForbidden, "CSRF token invalid")
			c.Abort()
			return
		}
	}
	c.Next()
}

func (h *Handler) collectorsPage(c *gin.Context) {
	tasks, err := h.tasks.List(c.Request.Context())
	if err != nil {
		adminweb.SetFlash(c, "加载采集任务失败: "+err.Error())
	}
	h.render(c, "admin/collectors", adminweb.Page{
		Title: "采集任务",
		Data: gin.H{
			"Tasks":                 tasks,
			"TokenConfigured":       strings.TrimSpace(h.cfg.Crab.Token) != "",
			"TungeaTokenConfigured": strings.TrimSpace(h.cfg.Tungea.Token) != "",
			"Running":               h.scheduler.RunningProviders(),
		},
	})
}

func (h *Handler) saveCollector(c *gin.Context) {
	provider := strings.TrimSpace(c.Param("provider"))
	if provider == "" {
		adminweb.SetFlash(c, "供应商不能为空")
		c.Redirect(http.StatusFound, "/admin/collectors")
		return
	}
	task, err := h.tasks.Get(c.Request.Context(), provider)
	if err != nil {
		task = &collector.Task{Provider: provider}
	}

	task.Name = strings.TrimSpace(c.PostForm("name"))
	if task.Name == "" {
		task.Name = provider
	}
	task.Enabled = c.PostForm("enabled") != ""
	if task.Enabled && provider == collector.CrabProviderName && strings.TrimSpace(h.cfg.Crab.Token) == "" {
		adminweb.SetFlash(c, "螃蟹通告 token 未配置，不能启用定时采集")
		c.Redirect(http.StatusFound, "/admin/collectors")
		return
	}
	task.Cron = strings.TrimSpace(c.PostForm("cron"))
	if err := collector.ValidateCron(task.Cron); err != nil {
		adminweb.SetFlash(c, "crontab 不合法: "+err.Error())
		c.Redirect(http.StatusFound, "/admin/collectors")
		return
	}
	task.OwnerOpenID = strings.TrimSpace(c.PostForm("owner_openid"))
	if task.OwnerOpenID == "" {
		task.OwnerOpenID = "admin"
	}
	task.RequestIntervalMS = parseInt(c.PostForm("request_interval_ms"), 500)
	task.PageSize = parseInt(c.PostForm("page_size"), 20)
	task.Platform = parseInt(c.PostForm("platform"), 1)
	task.Tag = strings.TrimSpace(c.PostForm("tag"))
	task.TaskTypes = parseIntList(c.PostForm("task_types"))

	if err := h.tasks.Save(c.Request.Context(), task); err != nil {
		adminweb.SetFlash(c, "保存失败: "+err.Error())
		c.Redirect(http.StatusFound, "/admin/collectors")
		return
	}
	if provider == collector.CrabProviderName {
		h.collector.ConfigureCrab(h.crabOptions(*task))
	}
	if provider == collector.TungeaProviderName {
		h.collector.ConfigureTungea(h.tungeaOptions(*task))
	}
	if provider == collector.BowlProviderName {
		h.collector.ConfigureBowl(h.bowlOptions(*task))
	}
	if err := h.scheduler.Reload(c.Request.Context()); err != nil {
		adminweb.SetFlash(c, "任务已保存，但重建定时任务失败: "+err.Error())
		c.Redirect(http.StatusFound, "/admin/collectors")
		return
	}
	adminweb.SetFlash(c, "采集任务已保存")
	c.Redirect(http.StatusFound, "/admin/collectors")
}

func (h *Handler) triggerCollector(c *gin.Context) {
	provider := strings.TrimSpace(c.Param("provider"))
	task, err := h.tasks.Get(c.Request.Context(), provider)
	if err != nil {
		adminweb.SetFlash(c, "采集任务不存在")
		c.Redirect(http.StatusFound, "/admin/collectors")
		return
	}
	if err := h.scheduler.Trigger(*task); err != nil {
		if err == collector.ErrTaskRunning {
			adminweb.SetFlash(c, "任务正在运行，请稍后再试")
		} else {
			adminweb.SetFlash(c, "触发失败: "+err.Error())
		}
	} else {
		adminweb.SetFlash(c, "已触发采集，进度会自动刷新")
	}
	c.Redirect(http.StatusFound, "/admin/collectors")
}

func (h *Handler) collectorProgress(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"items":   h.scheduler.ProgressAll(),
		"running": h.scheduler.RunningProviders(),
	})
}

type announcementFilter struct {
	Source   string
	Keyword  string
	City     string
	Category string
	Owner    string
}

func (h *Handler) announcementsPage(c *gin.Context) {
	filter := announcementFilter{
		Source:   strings.TrimSpace(c.Query("source")),
		Keyword:  strings.TrimSpace(c.Query("keyword")),
		City:     strings.TrimSpace(c.Query("city")),
		Category: strings.TrimSpace(c.Query("category")),
		Owner:    strings.TrimSpace(c.Query("owner")),
	}
	_, _, pager := adminweb.ParsePager(c, 20)
	result, err := h.announcements.AdminList(c.Request.Context(), announcement.AdminListQuery{
		Source:   filter.Source,
		Keyword:  filter.Keyword,
		City:     filter.City,
		Category: filter.Category,
		Owner:    filter.Owner,
		Page:     pager.Page,
		PageSize: pager.Size,
	})
	if err != nil {
		adminweb.SetFlash(c, "加载通告列表失败: "+err.Error())
	}
	pager.Total = result.Total
	pager.Query = filterQuery(filter)

	cityOptions, cityErr := h.taxonomies.Names(c.Request.Context(), taxonomy.KindRegion)
	if cityErr != nil {
		adminweb.SetFlash(c, "加载地区选项失败: "+cityErr.Error())
	}
	if filter.City != "" && !slices.Contains(cityOptions, filter.City) {
		cityOptions = append(cityOptions, filter.City)
	}
	categoryOptions, categoryErr := h.taxonomies.Names(c.Request.Context(), taxonomy.KindCategory)
	if categoryErr != nil {
		adminweb.SetFlash(c, "加载赛道选项失败: "+categoryErr.Error())
	}
	if filter.Category != "" && !slices.Contains(categoryOptions, filter.Category) {
		categoryOptions = append(categoryOptions, filter.Category)
	}

	h.render(c, "admin/announcements", adminweb.Page{
		Title: "通告列表",
		Data: gin.H{
			"Items":           result.Items,
			"Total":           result.Total,
			"Pager":           pager,
			"Filter":          filter,
			"CityOptions":     cityOptions,
			"CategoryOptions": categoryOptions,
		},
	})
}

type adminRegistrationRow struct {
	ID           string
	OwnerOpenID  string
	AccountID    string
	AccountName  string
	AccountRedID string
	Status       string
	ScheduledAt  time.Time
	Address      string
	RegisteredAt time.Time
	CompletedAt  *time.Time
}

type adminAccountInfo struct {
	Name  string
	RedID string
}

func (h *Handler) announcementDetailPage(c *gin.Context) {
	item, err := h.announcements.AdminGet(c.Request.Context(), c.Param("id"))
	if err != nil {
		adminweb.SetFlash(c, "通告不存在")
		c.Redirect(http.StatusFound, "/admin/announcements")
		return
	}
	raw, rawErr := h.announcements.GetRaw(c.Request.Context(), c.Param("id"))
	if rawErr != nil && !errors.Is(rawErr, announcement.ErrRawNotFound) {
		log.Printf("[xhs-pool] admin load raw announcement %s: %v", c.Param("id"), rawErr)
	}
	payloadJSON := ""
	if raw != nil && len(raw.Payload) > 0 {
		if data, err := json.MarshalIndent(raw.Payload, "", "  "); err == nil {
			payloadJSON = string(data)
		}
	}

	registrations, err := h.announcements.AdminRegistrations(c.Request.Context(), c.Param("id"))
	if err != nil {
		adminweb.SetFlash(c, "加载报名记录失败: "+err.Error())
	}

	byOwner := make(map[string][]string)
	for _, registration := range registrations {
		owner := registration.OwnerOpenID
		if owner == "" {
			owner = item.OwnerOpenID
		}
		byOwner[owner] = append(byOwner[owner], registration.AccountID.Hex())
	}
	accountByID := make(map[string]adminAccountInfo)
	for owner, ids := range byOwner {
		accounts, err := h.accounts.GetByIDs(c.Request.Context(), owner, ids)
		if err != nil {
			log.Printf("[xhs-pool] admin load registration accounts owner=%s: %v", owner, err)
			continue
		}
		for _, account := range accounts {
			accountByID[account.ID] = adminAccountInfo{Name: account.Name, RedID: account.RedID}
		}
	}

	counts := announcement.RegistrationCounts{}
	rows := make([]adminRegistrationRow, 0, len(registrations))
	for _, registration := range registrations {
		counts.Total++
		switch registration.Status {
		case announcement.StatusRegistered:
			counts.Registered++
		case announcement.StatusCompleted:
			counts.Completed++
		}
		info := accountByID[registration.AccountID.Hex()]
		rows = append(rows, adminRegistrationRow{
			ID:           registration.ID.Hex(),
			OwnerOpenID:  registration.OwnerOpenID,
			AccountID:    registration.AccountID.Hex(),
			AccountName:  info.Name,
			AccountRedID: info.RedID,
			Status:       registration.Status,
			ScheduledAt:  registration.ScheduledAt,
			Address:      registration.Address,
			RegisteredAt: registration.RegisteredAt,
			CompletedAt:  registration.CompletedAt,
		})
	}

	h.render(c, "admin/announcement_detail", adminweb.Page{
		Title: "通告详情",
		Data: gin.H{
			"Item":          item,
			"Raw":           raw,
			"PayloadJSON":   payloadJSON,
			"Registrations": rows,
			"Status":        counts.Status(item.RemovedAt),
			"Counts":        counts,
		},
	})
}

func (h *Handler) taxonomiesPage(c *gin.Context) {
	kind := strings.TrimSpace(c.Query("kind"))
	if !taxonomy.ValidKind(kind) {
		kind = taxonomy.KindRegion
	}
	keyword := strings.TrimSpace(c.Query("keyword"))
	entries, err := h.taxonomies.List(c.Request.Context(), kind, true)
	if err != nil {
		adminweb.SetFlash(c, "加载归一化字典失败: "+err.Error())
	}
	if keyword != "" {
		entries = filterTaxonomyEntries(entries, keyword)
	}

	var edit *taxonomy.Entry
	if raw := strings.TrimSpace(c.Query("edit")); raw != "" {
		if id, err := bson.ObjectIDFromHex(raw); err == nil {
			if item, err := h.taxonomies.Get(c.Request.Context(), id); err == nil {
				edit = item
			}
		}
	}
	cityTiers, _ := h.taxonomies.Names(c.Request.Context(), taxonomy.KindCityTier)

	h.render(c, "admin/taxonomies", adminweb.Page{
		Title: "归一化字典",
		Data: gin.H{
			"Kinds":     taxonomy.Kinds(),
			"Kind":      kind,
			"KindLabel": taxonomy.KindLabel(kind),
			"Keyword":   keyword,
			"Entries":   entries,
			"Edit":      edit,
			"CityTiers": cityTiers,
		},
	})
}

func (h *Handler) saveTaxonomy(c *gin.Context) {
	kind := strings.TrimSpace(c.PostForm("kind"))
	if !taxonomy.ValidKind(kind) {
		kind = taxonomy.KindRegion
	}
	entry := taxonomy.Entry{
		Kind:       kind,
		Code:       strings.TrimSpace(c.PostForm("code")),
		Name:       strings.TrimSpace(c.PostForm("name")),
		Aliases:    splitTaxonomyAliases(c.PostForm("aliases")),
		ParentCode: strings.TrimSpace(c.PostForm("parent_code")),
		Sort:       parseInt(c.PostForm("sort"), 0),
		Enabled:    c.PostForm("enabled") != "",
	}
	if kind == taxonomy.KindRegion {
		entry.CityTier = strings.TrimSpace(c.PostForm("city_tier"))
	}
	entry.Source = taxonomy.SourceAdmin
	if raw := strings.TrimSpace(c.PostForm("id")); raw != "" {
		id, err := bson.ObjectIDFromHex(raw)
		if err != nil {
			adminweb.SetFlash(c, "字典项不存在")
			c.Redirect(http.StatusFound, "/admin/taxonomies?kind="+url.QueryEscape(kind))
			return
		}
		existing, err := h.taxonomies.Get(c.Request.Context(), id)
		if err != nil {
			adminweb.SetFlash(c, "字典项不存在")
			c.Redirect(http.StatusFound, "/admin/taxonomies?kind="+url.QueryEscape(kind))
			return
		}
		entry.ID = existing.ID
		entry.CreatedAt = existing.CreatedAt
		if existing.Name != "" && existing.Name != entry.Name {
			// 改名时保留旧名称作为别名，历史通告重新归一化仍能命中。
			entry.Aliases = append(entry.Aliases, existing.Name)
		}
	}
	if err := h.taxonomies.Upsert(c.Request.Context(), &entry); err != nil {
		adminweb.SetFlash(c, "保存失败: "+err.Error())
	} else {
		adminweb.SetFlash(c, "字典项已保存")
	}
	c.Redirect(http.StatusFound, "/admin/taxonomies?kind="+url.QueryEscape(kind))
}

func (h *Handler) toggleTaxonomy(c *gin.Context) {
	id, err := bson.ObjectIDFromHex(c.Param("id"))
	if err != nil {
		adminweb.SetFlash(c, "字典项不存在")
		c.Redirect(http.StatusFound, "/admin/taxonomies")
		return
	}
	item, err := h.taxonomies.Get(c.Request.Context(), id)
	if err != nil {
		adminweb.SetFlash(c, "字典项不存在")
		c.Redirect(http.StatusFound, "/admin/taxonomies")
		return
	}
	if err := h.taxonomies.SetEnabled(c.Request.Context(), id, !item.Enabled); err != nil {
		adminweb.SetFlash(c, "操作失败: "+err.Error())
	} else if item.Enabled {
		adminweb.SetFlash(c, "已停用「"+item.Name+"」")
	} else {
		adminweb.SetFlash(c, "已启用「"+item.Name+"」")
	}
	c.Redirect(http.StatusFound, "/admin/taxonomies?kind="+url.QueryEscape(item.Kind))
}

func (h *Handler) renormalizeAnnouncements(c *gin.Context) {
	kind := strings.TrimSpace(c.PostForm("kind"))
	if !taxonomy.ValidKind(kind) {
		kind = taxonomy.KindRegion
	}
	count, err := h.announcements.Renormalize(c.Request.Context())
	if err != nil {
		adminweb.SetFlash(c, "重新归一化失败: "+err.Error())
	} else {
		adminweb.SetFlash(c, fmt.Sprintf("已重新归一化 %d 条通告", count))
	}
	c.Redirect(http.StatusFound, "/admin/taxonomies?kind="+url.QueryEscape(kind))
}

func filterTaxonomyEntries(entries []taxonomy.Entry, keyword string) []taxonomy.Entry {
	keyword = strings.ToLower(strings.TrimSpace(keyword))
	if keyword == "" {
		return entries
	}
	out := make([]taxonomy.Entry, 0)
	for _, entry := range entries {
		haystack := strings.ToLower(entry.Name + " " + entry.Code + " " + strings.Join(entry.Aliases, " "))
		if strings.Contains(haystack, keyword) {
			out = append(out, entry)
		}
	}
	return out
}

func splitTaxonomyAliases(value string) []string {
	fields := strings.FieldsFunc(value, func(r rune) bool {
		switch r {
		case '\n', '\r', ',', '，', ';', '；', '、':
			return true
		default:
			return false
		}
	})
	out := make([]string, 0, len(fields))
	seen := make(map[string]bool)
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if field == "" || seen[field] {
			continue
		}
		seen[field] = true
		out = append(out, field)
	}
	return out
}

func (h *Handler) crabOptions(task collector.Task) collector.CrabOptions {
	return collector.CrabOptions{
		BaseURL:         h.cfg.Crab.BaseURL,
		Token:           h.cfg.Crab.Token,
		Timeout:         time.Duration(h.cfg.Crab.TimeoutSeconds) * time.Second,
		PageSize:        task.PageSize,
		TaskTypes:       task.TaskTypes,
		Platform:        task.Platform,
		Tag:             task.Tag,
		RequestInterval: time.Duration(task.RequestIntervalMS) * time.Millisecond,
	}
}

func (h *Handler) tungeaOptions(task collector.Task) collector.TungeaOptions {
	return collector.TungeaOptions{
		BaseURL:         h.cfg.Tungea.BaseURL,
		Token:           h.cfg.Tungea.Token,
		Timeout:         time.Duration(h.cfg.Tungea.TimeoutSeconds) * time.Second,
		PageSize:        task.PageSize,
		RequestInterval: time.Duration(task.RequestIntervalMS) * time.Millisecond,
		FetchDetail:     h.cfg.Tungea.FetchDetail,
		DownloadImages:  h.cfg.Tungea.DownloadImages,
	}
}

func (h *Handler) bowlOptions(task collector.Task) collector.BowlOptions {
	return collector.BowlOptions{
		BaseURL:         h.cfg.Bowl.BaseURL,
		Timeout:         time.Duration(h.cfg.Bowl.TimeoutSeconds) * time.Second,
		PageSize:        task.PageSize,
		RequestInterval: time.Duration(task.RequestIntervalMS) * time.Millisecond,
		CityCode:        h.cfg.Bowl.CityCode,
		FetchDetail:     h.cfg.Bowl.FetchDetail,
		DownloadImages:  h.cfg.Bowl.DownloadImages,
	}
}

func (h *Handler) render(c *gin.Context, name string, page adminweb.Page) {
	if value, ok := c.Get(ctxCSRF); ok {
		page.CSRF, _ = value.(string)
	}
	if value, ok := c.Get(ctxAdmin); ok {
		page.Admin, _ = value.(string)
	}
	adminweb.Render(c, h.tpl, name, page)
}

func cookieValue(c *gin.Context, name string) string {
	value, _ := c.Cookie(name)
	return strings.TrimSpace(value)
}

func safeNext(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || !strings.HasPrefix(value, "/admin") || strings.HasPrefix(value, "//") {
		return "/admin/collectors"
	}
	return value
}

func parseInt(value string, fallback int) int {
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || n < 0 {
		return fallback
	}
	return n
}

func parseIntList(value string) []int {
	parts := strings.Split(value, ",")
	out := make([]int, 0, len(parts))
	for _, part := range parts {
		if n, err := strconv.Atoi(strings.TrimSpace(part)); err == nil && n > 0 {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return []int{1, 2, 3}
	}
	return out
}

func filterQuery(filter announcementFilter) template.URL {
	values := url.Values{}
	if filter.Source != "" {
		values.Set("source", filter.Source)
	}
	if filter.Keyword != "" {
		values.Set("keyword", filter.Keyword)
	}
	if filter.City != "" {
		values.Set("city", filter.City)
	}
	if filter.Category != "" {
		values.Set("category", filter.Category)
	}
	if filter.Owner != "" {
		values.Set("owner", filter.Owner)
	}
	if len(values) == 0 {
		return ""
	}
	return template.URL(values.Encode() + "&")
}
