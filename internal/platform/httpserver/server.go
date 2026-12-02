package httpserver

import (
	"context"
	"net/http"
	"time"

	"xhs-pool/internal/account"
	"xhs-pool/internal/announcement"
	"xhs-pool/internal/auth"
	"xhs-pool/internal/collector"
	"xhs-pool/internal/platform/config"
	"xhs-pool/internal/platform/db"
	"xhs-pool/internal/schedule"
	"xhs-pool/internal/taxonomy"

	"github.com/gin-gonic/gin"
)

type Server struct {
	cfg           *config.Config
	store         *db.Store
	auth          *auth.Service
	accounts      *account.Service
	accountSync   *account.SyncManager
	announcements *announcement.Service
	schedules     *schedule.Service
	collector     *collector.Service
	taxonomies    *taxonomy.Service
}

func New(cfg *config.Config, store *db.Store, authService *auth.Service, accounts *account.Service, accountSync *account.SyncManager, announcements *announcement.Service, schedules *schedule.Service, collectorService *collector.Service, taxonomies *taxonomy.Service) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)

	s := &Server{cfg: cfg, store: store, auth: authService, accounts: accounts, accountSync: accountSync, announcements: announcements, schedules: schedules, collector: collectorService, taxonomies: taxonomies}
	router := gin.New()
	router.Use(gin.Logger(), gin.Recovery(), cors())

	public := router.Group(cfg.Server.BasePath)
	public.GET("/health", s.health)
	public.POST("/auth/login", s.login)
	public.GET("/avatars/:id", s.getAvatar)
	public.GET("/announcement-images/:id", s.getAnnouncementImage)

	api := router.Group(cfg.Server.BasePath)
	api.Use(s.authMiddleware())
	api.GET("/meta", s.meta)
	api.GET("/me", s.me)
	api.POST("/auth/logout", s.logout)
	api.GET("/accounts", s.listAccounts)
	api.GET("/accounts/sync", s.getAccountSync)
	api.POST("/accounts/sync", s.startAccountSync)
	api.POST("/accounts/search", s.searchAccounts)
	api.POST("/accounts/import", s.importAccount)
	api.GET("/accounts/:id", s.getAccount)
	api.PATCH("/accounts/:id", s.updateAccount)
	api.POST("/accounts/:id/archive", s.archiveAccount)
	api.GET("/announcements", s.listAnnouncements)
	api.GET("/announcements/:id", s.getAnnouncement)
	api.GET("/announcements/:id/matches", s.matchAnnouncement)
	api.POST("/announcements/:id/registrations", s.registerAnnouncementAccount)
	api.POST("/announcements/:id/remove", s.removeAnnouncement)
	api.POST("/announcements/:id/complete", s.completeAnnouncement)
	api.POST("/announcements/import", s.importAnnouncement)
	api.POST("/announcements/collect", s.collectAnnouncements)
	api.GET("/schedules", s.listSchedules)

	router.NoRoute(func(c *gin.Context) {
		fail(c, http.StatusNotFound, "接口不存在")
	})

	return router
}

func (s *Server) health(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()

	if err := s.store.Ping(ctx); err != nil {
		fail(c, http.StatusServiceUnavailable, "MongoDB 不可用")
		return
	}

	ok(c, gin.H{
		"status": "ok",
		"mongo":  "ok",
		"time":   time.Now().UTC().Format(time.RFC3339),
	})
}

func cors() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Auth-Token")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}
