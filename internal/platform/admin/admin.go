package admin

import (
	"crypto/subtle"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"xhs-pool/internal/account"
	"xhs-pool/internal/announcement"
	"xhs-pool/internal/collector"
	"xhs-pool/internal/platform/adminauth"
	"xhs-pool/internal/platform/adminweb"
	"xhs-pool/internal/platform/config"

	"github.com/gin-gonic/gin"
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
	a.POST("/collectors/:provider", h.saveCollector)
	a.POST("/collectors/:provider/run", h.triggerCollector)
	a.GET("/announcements", h.announcementsPage)
	a.GET("/announcements/:id", h.announcementDetailPage)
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
			"Tasks":           tasks,
			"TokenConfigured": strings.TrimSpace(h.cfg.Crab.Token) != "",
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
	task.RequestIntervalMS = parseInt(c.PostForm("request_interval_ms"), 200)
	task.PageSize = parseInt(c.PostForm("page_size"), 20)
	task.MaxPages = parseInt(c.PostForm("max_pages"), 1)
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
		adminweb.SetFlash(c, "已触发采集，稍后刷新查看最近运行结果")
	}
	c.Redirect(http.StatusFound, "/admin/collectors")
}

type announcementFilter struct {
	Source   string
	Keyword  string
	City     string
	Category string
	Status   string
	Owner    string
}

func (h *Handler) announcementsPage(c *gin.Context) {
	filter := announcementFilter{
		Source:   strings.TrimSpace(c.Query("source")),
		Keyword:  strings.TrimSpace(c.Query("keyword")),
		City:     strings.TrimSpace(c.Query("city")),
		Category: strings.TrimSpace(c.Query("category")),
		Status:   strings.TrimSpace(c.Query("status")),
		Owner:    strings.TrimSpace(c.Query("owner")),
	}
	_, _, pager := adminweb.ParsePager(c, 20)
	result, err := h.announcements.AdminList(c.Request.Context(), announcement.AdminListQuery{
		Source:   filter.Source,
		Keyword:  filter.Keyword,
		City:     filter.City,
		Category: filter.Category,
		Status:   filter.Status,
		Owner:    filter.Owner,
		Page:     pager.Page,
		PageSize: pager.Size,
	})
	if err != nil {
		adminweb.SetFlash(c, "加载通告列表失败: "+err.Error())
	}
	pager.Total = result.Total
	pager.Query = filterQuery(filter)
	h.render(c, "admin/announcements", adminweb.Page{
		Title: "通告列表",
		Data: gin.H{
			"Items":  result.Items,
			"Total":  result.Total,
			"Pager":  pager,
			"Filter": filter,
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
			"Registrations": rows,
			"Status":        counts.Status(item.RemovedAt),
			"Counts":        counts,
		},
	})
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
	if filter.Status != "" {
		values.Set("status", filter.Status)
	}
	if filter.Owner != "" {
		values.Set("owner", filter.Owner)
	}
	if len(values) == 0 {
		return ""
	}
	return template.URL(values.Encode() + "&")
}
