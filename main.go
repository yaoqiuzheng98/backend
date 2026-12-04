package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"xhs-pool/internal/account"
	"xhs-pool/internal/announcement"
	"xhs-pool/internal/appasset"
	"xhs-pool/internal/auth"
	"xhs-pool/internal/collector"
	"xhs-pool/internal/platform/admin"
	"xhs-pool/internal/platform/adminauth"
	"xhs-pool/internal/platform/adminweb"
	"xhs-pool/internal/platform/config"
	"xhs-pool/internal/platform/db"
	"xhs-pool/internal/platform/deepseek"
	"xhs-pool/internal/platform/httpserver"
	"xhs-pool/internal/platform/redbook"
	"xhs-pool/internal/platform/tungea"
	"xhs-pool/internal/schedule"
	"xhs-pool/internal/taxonomy"
)

func main() {
	configPath := flag.String("config", "config.toml", "配置文件路径")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("[xhs-pool] %v", err)
	}

	ctx := context.Background()
	connectCtx, cancelConnect := context.WithTimeout(
		context.Background(),
		time.Duration(cfg.Mongo.ConnectTimeoutSeconds)*time.Second,
	)
	defer cancelConnect()

	store, err := db.Connect(connectCtx, cfg.Mongo)
	if err != nil {
		log.Fatalf("[xhs-pool] %v", err)
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = store.Close(closeCtx)
	}()

	migrateCtx, cancelMigrate := context.WithTimeout(context.Background(), 60*time.Second)
	if err := announcement.MigrateLegacyRegistrations(migrateCtx, store.Database); err != nil {
		cancelMigrate()
		log.Fatalf("[xhs-pool] %v", err)
	}
	cancelMigrate()

	legacyCtx, cancelLegacy := context.WithTimeout(context.Background(), 30*time.Second)
	if err := db.DropLegacyCollections(legacyCtx, store.Database); err != nil {
		cancelLegacy()
		log.Fatalf("[xhs-pool] %v", err)
	}
	cancelLegacy()

	rawCtx, cancelRaw := context.WithTimeout(context.Background(), 60*time.Second)
	if err := announcement.MigrateAnnouncementRaw(rawCtx, store.Database); err != nil {
		cancelRaw()
		log.Fatalf("[xhs-pool] %v", err)
	}
	rawStore := announcement.NewMongoRawStore(store.Database)
	if err := rawStore.EnsureIndexes(rawCtx); err != nil {
		cancelRaw()
		log.Fatalf("[xhs-pool] %v", err)
	}
	cancelRaw()

	budgetCtx, cancelBudget := context.WithTimeout(context.Background(), 60*time.Second)
	if err := announcement.MigrateAnnouncementBudgetValue(budgetCtx, store.Database); err != nil {
		cancelBudget()
		log.Fatalf("[xhs-pool] %v", err)
	}
	cancelBudget()

	indexCtx, cancelIndex := context.WithTimeout(context.Background(), 60*time.Second)
	if err := db.EnsureIndexes(indexCtx, store); err != nil {
		cancelIndex()
		log.Fatalf("[xhs-pool] %v", err)
	}
	cancelIndex()

	taxonomyStore := taxonomy.NewMongoStore(store.Database)
	taxonomyCtx, cancelTaxonomy := context.WithTimeout(context.Background(), 60*time.Second)
	if err := taxonomyStore.EnsureIndexes(taxonomyCtx); err != nil {
		cancelTaxonomy()
		log.Fatalf("[xhs-pool] %v", err)
	}
	taxonomyService := taxonomy.NewService(taxonomyStore)
	if err := taxonomyService.Seed(taxonomyCtx); err != nil {
		cancelTaxonomy()
		log.Fatalf("[xhs-pool] %v", err)
	}
	cancelTaxonomy()

	authService := auth.NewService(auth.NewMongoStore(store.Database), cfg)

	xhsClient := redbook.NewClient(cfg.Redbook)
	avatarStore := account.NewMongoAvatarStore(store.Database)
	accountService := account.NewService(account.NewMongoStore(store.Database), xhsClient, avatarStore)
	accountSync := account.NewSyncManager(accountService)

	var extractor announcement.Extractor
	if cfg.DeepSeek.APIKey != "" {
		extractor = deepseek.NewClient(cfg.DeepSeek)
	}
	announcementService := announcement.NewService(
		announcement.NewMongoStore(store.Database),
		extractor,
		announcement.NewMongoRegistrationStore(store.Database),
	)
	announcementService.SetImageStore(announcement.NewMongoImageStore(store.Database))
	announcementService.SetRawStore(rawStore)
	announcementService.SetNormalizer(taxonomyService)
	appAssetStore := appasset.NewStore(store.Database)
	tungeaLinkClient := tungea.NewClient(cfg.Tungea.BaseURL, time.Duration(cfg.Tungea.TimeoutSeconds)*time.Second, cfg.Tungea.ApplyKey)
	scheduleService := schedule.NewService(announcementService, accountService)

	taskStore := collector.NewTaskStore(store.Database)
	if err := taskStore.EnsureIndexes(ctx); err != nil {
		log.Fatalf("[xhs-pool] %v", err)
	}
	collectorTask, err := taskStore.Get(ctx, collector.CrabProviderName)
	if errors.Is(err, collector.ErrTaskNotFound) {
		collectorTask = &collector.Task{
			Provider:          collector.CrabProviderName,
			Name:              "螃蟹通告",
			Enabled:           cfg.Crab.Enabled && strings.TrimSpace(cfg.Crab.Token) != "",
			Cron:              cfg.Crab.Cron,
			OwnerOpenID:       cfg.Crab.OwnerOpenID,
			RequestIntervalMS: cfg.Crab.RequestIntervalMS,
			PageSize:          cfg.Crab.PageSize,
			Platform:          cfg.Crab.Platform,
			Tag:               cfg.Crab.Tag,
			TaskTypes:         cfg.Crab.TaskTypes,
		}
		if err := taskStore.Save(ctx, collectorTask); err != nil {
			log.Fatalf("[xhs-pool] %v", err)
		}
	} else if err != nil {
		log.Fatalf("[xhs-pool] %v", err)
	}

	tungeaTask, err := taskStore.Get(ctx, collector.TungeaProviderName)
	if errors.Is(err, collector.ErrTaskNotFound) {
		tungeaTask = &collector.Task{
			Provider:          collector.TungeaProviderName,
			Name:              "探鲸通告",
			Enabled:           cfg.Tungea.Enabled,
			Cron:              cfg.Tungea.Cron,
			OwnerOpenID:       cfg.Tungea.OwnerOpenID,
			RequestIntervalMS: cfg.Tungea.RequestIntervalMS,
			PageSize:          cfg.Tungea.PageSize,
			Platform:          1,
		}
		if err := taskStore.Save(ctx, tungeaTask); err != nil {
			log.Fatalf("[xhs-pool] %v", err)
		}
	} else if err != nil {
		log.Fatalf("[xhs-pool] %v", err)
	}

	bowlTask, err := taskStore.Get(ctx, collector.BowlProviderName)
	if errors.Is(err, collector.ErrTaskNotFound) {
		bowlTask = &collector.Task{
			Provider:          collector.BowlProviderName,
			Name:              "一碗通告",
			Enabled:           cfg.Bowl.Enabled,
			Cron:              cfg.Bowl.Cron,
			OwnerOpenID:       cfg.Bowl.OwnerOpenID,
			RequestIntervalMS: cfg.Bowl.RequestIntervalMS,
			PageSize:          cfg.Bowl.PageSize,
			Platform:          1,
		}
		if err := taskStore.Save(ctx, bowlTask); err != nil {
			log.Fatalf("[xhs-pool] %v", err)
		}
	} else if err != nil {
		log.Fatalf("[xhs-pool] %v", err)
	}

	collectorService := collector.NewService(announcementService)
	if strings.TrimSpace(cfg.Crab.Token) != "" {
		collectorService.Register(collector.NewCrabProvider(collector.CrabOptions{
			BaseURL:         cfg.Crab.BaseURL,
			Token:           cfg.Crab.Token,
			Timeout:         time.Duration(cfg.Crab.TimeoutSeconds) * time.Second,
			PageSize:        collectorTask.PageSize,
			TaskTypes:       collectorTask.TaskTypes,
			Platform:        collectorTask.Platform,
			Tag:             collectorTask.Tag,
			RequestInterval: time.Duration(collectorTask.RequestIntervalMS) * time.Millisecond,
		}))
	}
	collectorService.Register(collector.NewTungeaProvider(collector.TungeaOptions{
		BaseURL:         cfg.Tungea.BaseURL,
		Token:           cfg.Tungea.Token,
		Timeout:         time.Duration(cfg.Tungea.TimeoutSeconds) * time.Second,
		PageSize:        tungeaTask.PageSize,
		RequestInterval: time.Duration(tungeaTask.RequestIntervalMS) * time.Millisecond,
		FetchDetail:     cfg.Tungea.FetchDetail,
		DownloadImages:  cfg.Tungea.DownloadImages,
	}))
	collectorService.Register(collector.NewBowlProvider(collector.BowlOptions{
		BaseURL:         cfg.Bowl.BaseURL,
		Timeout:         time.Duration(cfg.Bowl.TimeoutSeconds) * time.Second,
		PageSize:        bowlTask.PageSize,
		RequestInterval: time.Duration(bowlTask.RequestIntervalMS) * time.Millisecond,
		CityCode:        cfg.Bowl.CityCode,
		FetchDetail:     cfg.Bowl.FetchDetail,
		DownloadImages:  cfg.Bowl.DownloadImages,
	}))

	scheduler := collector.NewScheduler(taskStore, collectorService)
	if err := scheduler.Start(ctx); err != nil {
		log.Fatalf("[xhs-pool] start collector scheduler: %v", err)
	}
	defer scheduler.Stop()

	adminTpl, err := adminweb.Build()
	if err != nil {
		log.Fatalf("[xhs-pool] %v", err)
	}
	adminSessions := adminauth.New(cfg.Admin)
	adminHandler := admin.New(cfg, adminSessions, taskStore, scheduler, collectorService, announcementService, accountService, taxonomyService, adminTpl)

	handler := httpserver.New(cfg, store, authService, accountService, accountSync, announcementService, scheduleService, collectorService, taxonomyService, tungeaLinkClient, appAssetStore)
	handler.SetHTMLTemplate(adminTpl)
	adminHandler.Register(handler.Group("/admin"))
	if staticFS, staticErr := adminweb.StaticFS(); staticErr == nil {
		handler.StaticFS("/admin/static", staticFS)
	} else {
		log.Printf("[xhs-pool] admin static assets: %v", staticErr)
	}
	httpServer := &http.Server{
		Addr:              cfg.Server.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		log.Printf("[xhs-pool] listening on %s (base path %s)", cfg.Server.Addr, cfg.Server.BasePath)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("[xhs-pool] listen: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("[xhs-pool] shutting down...")
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Printf("[xhs-pool] shutdown: %v", err)
	}
}
