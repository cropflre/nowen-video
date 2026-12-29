package main

import (
	"fmt"
	"net"
	"net/http"
	"runtime"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/handler"
	embyh "github.com/nowen-video/nowen-video/internal/handler/emby"
	"github.com/nowen-video/nowen-video/internal/middleware"
	"github.com/nowen-video/nowen-video/internal/repository"
	"github.com/nowen-video/nowen-video/internal/serverprofile"
	"github.com/nowen-video/nowen-video/internal/service"
	"go.uber.org/zap"
)

func buildRouter(
	cfg *config.Config,
	services *service.Services,
	playbackSessions *service.PlaybackSessionService,
	handlers *handler.Handlers,
	repos *repository.Repositories,
	appVer string,
	logger *zap.SugaredLogger,
) *gin.Engine {
	if !cfg.App.Debug {
		gin.SetMode(gin.ReleaseMode)
	}
	r := gin.New()
	r.Use(
		middleware.RequestID(),
		middleware.RequestLoggerWithLevel(gin.DefaultWriter, cfg.Logging.Level),
		middleware.ErrorRecovery(services.ErrorLog, logger),
		middleware.ErrorCapture(services.ErrorLog),
	)
	corsOrigins := append([]string{
		"tauri://localhost",
		"http://tauri.localhost",
		"https://tauri.localhost",
		"http://localhost:28889",
		"http://127.0.0.1:28889",
	}, cfg.App.CORSOrigins...)
	handler.InitRuntimeNetworkSettings(repos.SystemSetting, cfg)
	r.Use(middleware.LANAccessGuard())
	r.Use(middleware.CORS(corsOrigins...))
	r.Use(middleware.DesktopRuntimeTokenGuard())
	r.Use(middleware.Security())
	r.Use(middleware.RateLimitWithConfig(middleware.RateLimitConfig{
		MaxRequests:  600,
		Window:       time.Minute,
		ExcludePaths: []string{"/api/ws"},
	}))

	if cfg.Secrets.JWTSecret == "" {
		logger.Fatal("JWT Secret 未配置或自动生成失败，无法启动")
	}
	jwtMiddleware := middleware.JWTAuthWithValidator(cfg.Secrets.JWTSecret, services.Auth.ValidateTokenVersion, services.Auth.ValidateDeviceSession)
	jwtRefreshMiddleware := middleware.JWTAuthAllowExpired(cfg.Secrets.JWTSecret, services.Auth.ValidateTokenVersion, services.Auth.ValidateDeviceSession)
	profileRuntime := serverprofile.NewLiteRuntime(cfg)
	executionRepo := repository.NewTranscodeExecutionRepo(repos.DB())
	taskCenterService := service.NewTaskCenterService(
		services.Library,
		repos.ScrapeTask,
		executionRepo,
		logger,
	)
	taskCenterService.SetJavQueue(services.JavQueue)
	taskActionDispatcher := service.NewTaskActionDispatcher(
		services.ArtifactMaintenance,
		services.ScrapeManager,
		repos.ScrapeTask,
		services.WSHub,
		logger,
	)
	taskActionDispatcher.SetJavQueue(services.JavQueue)
	taskCenterHandler := handler.NewTaskCenterHandler(taskCenterService, taskActionDispatcher, logger)
	taskCenterHandler.SetAuditService(services.User)
	legacyRetirementHandler := handler.NewLegacySourceRetirementHandler(
		service.NewLegacySourceRetirementService(executionRepo),
		logger,
	)
	legacyRetirementHandler.SetAuditService(services.User)
	runtimeHistoryHandler := handler.NewRuntimeHistoryHandler(
		service.NewRuntimeHistoryService(repository.NewRuntimeHistoryRepo(repos.DB()), logger),
		logger,
	)
	playbackPlanHandler := handler.NewPlaybackPlanHandler(services.Stream, logger)
	playbackSessionHandler := handler.NewPlaybackSessionHandler(
		playbackSessions,
		services.Permission,
		repos.Media,
		logger,
	)

	// Local Media Analysis is a core Lite capability and is deliberately
	// initialized without AIService. It works offline using FFmpeg only.
	mediaAnalysisService := service.NewMediaAnalysisService(
		cfg,
		repos.Media,
		repos.VideoHighlight,
		repos.AIAnalysisTask,
		logger,
	)
	mediaAnalysisService.SetWSHub(services.WSHub)
	mediaAnalysisHandler := handler.NewMediaAnalysisHandler(mediaAnalysisService, logger)

	startMaintenanceJobs(repos, services.ErrorLog)
	registerPublicRoutes(r, cfg, handlers, profileRuntime, appVer, jwtMiddleware, jwtRefreshMiddleware, handler.ChildAccessGate(repos.DB()))
	registerCoreAPI(r, cfg, services, handlers, playbackPlanHandler, playbackSessionHandler, mediaAnalysisHandler, mediaAnalysisService, repos, jwtMiddleware)
	registerAdminAPI(r, cfg, handlers, taskCenterHandler, runtimeHistoryHandler, jwtMiddleware)
	r.POST("/api/admin/tasks/:kind/:id/:action", jwtMiddleware, middleware.AdminOnly(), taskCenterHandler.Action)
	r.GET("/api/admin/legacy-source-retirement/:source", jwtMiddleware, middleware.AdminOnly(), legacyRetirementHandler.Report)
	r.POST("/api/admin/legacy-source-retirement/:source/decisions", jwtMiddleware, middleware.AdminOnly(), legacyRetirementHandler.Review)
	r.POST("/api/admin/legacy-source-retirement/:source/removal-plans", jwtMiddleware, middleware.AdminOnly(), legacyRetirementHandler.PrepareRemovalPlan)
	r.GET("/api/admin/legacy-source-retirement/:source/isolation", jwtMiddleware, middleware.AdminOnly(), legacyRetirementHandler.IsolationState)
	r.POST("/api/admin/legacy-source-retirement/:source/isolations", jwtMiddleware, middleware.AdminOnly(), legacyRetirementHandler.Isolate)
	r.POST("/api/admin/legacy-source-retirement/:source/isolation-rollbacks", jwtMiddleware, middleware.AdminOnly(), legacyRetirementHandler.RollbackIsolation)

	// ==================== Emby / Jellyfin 兼容层 ====================
	//
	// Docker 正式镜像（Dockerfile）与 `make build` 都构建本目标，因此这里必须挂载
	// 兼容层；否则 Hills / Yamby / Infuse 等第三方 Emby 客户端无法连接
	// （/Users/AuthenticateByName 等端点全部缺失）。
	//
	// lite profile 历史上不启动 Emby 兼容子系统；若需要退回旧行为，可通过
	// emby.enable_compat=false 关闭（见 config.EmbyConfig）。
	if cfg.Emby.EnableCompat {
		embyh.SetDefaultPlaybackSessionService(playbackSessions)
		embyHandler := embyh.NewHandler(cfg, logger, services.Auth, services.Stream, repos)
		embyHandler.SetLibraryService(services.Library)
		embyh.RegisterRoutes(r, embyHandler, cfg.Secrets.JWTSecret)
		embyHandler.AttachLibraryEvents(services.WSHub)
		go embyHandler.WarmupAllFromDB()
	} else {
		logger.Info("Emby 兼容层已通过配置关闭 (emby.enable_compat=false)")
	}

	// Pulse 已从客户端移除。旧书签或旧浏览器地址必须在服务端直接退出该页面，
	// 避免尚未完成 Service Worker 升级的旧前端继续渲染历史页面。
	redirectLegacyPulse := func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Redirect(http.StatusTemporaryRedirect, "/admin")
	}
	r.GET("/pulse", redirectLegacyPulse)
	r.GET("/pulse/*path", redirectLegacyPulse)

	r.Static("/assets", cfg.App.WebDir+"/assets")
	r.NoRoute(handler.SPAFallback(cfg.App.WebDir))
	return r
}

func startMaintenanceJobs(repos *repository.Repositories, errorLogSvc *service.ErrorLogService) {
	go func() {
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		_ = repos.LoginLog.CleanOlderThan(90)
		if errorLogSvc != nil {
			errorLogSvc.RunMaintenance()
		}
		for range ticker.C {
			_ = repos.LoginLog.CleanOlderThan(90)
			if errorLogSvc != nil {
				errorLogSvc.RunMaintenance()
			}
		}
	}()
}

func registerPublicRoutes(
	r *gin.Engine,
	cfg *config.Config,
	handlers *handler.Handlers,
	profileRuntime serverprofile.LiteRuntime,
	appVer string,
	jwtMiddleware gin.HandlerFunc,
	jwtRefreshMiddleware gin.HandlerFunc,
	childGate gin.HandlerFunc,
) {
	handlers.Auth.RegisterDevicePairing(r)
	auth := r.Group("/api/auth")
	auth.POST("/login", handlers.Auth.Login)
	auth.GET("/status", handlers.Auth.Status)
	auth.POST("/register", middleware.RateLimit(10), handlers.Auth.Register)
	auth.POST("/refresh", jwtRefreshMiddleware, handlers.Auth.RefreshToken)
	auth.PUT("/password", jwtMiddleware, handlers.Auth.ChangePassword)

	writeCapabilities := func(c *gin.Context) {
		manifest := profileRuntime.Manifest(cfg)
		c.JSON(http.StatusOK, gin.H{"data": manifest})
	}
	r.GET("/api/capabilities", writeCapabilities)
	if handlers.ErrorLog != nil {
		r.POST("/api/error-logs/report", middleware.RateLimit(120), handlers.ErrorLog.Report)
	}

	r.GET("/api/health", func(c *gin.Context) {
		manifest := profileRuntime.Manifest(cfg)
		features := manifest.LegacyFeatures(cfg)
		data := gin.H{
			"status":         "ok",
			"version":        appVer,
			"server_name":    cfg.Emby.ServerName,
			"profile":        manifest.Profile,
			"schema_version": manifest.SchemaVersion,
			"capabilities":   manifest.Capabilities,
			"go":             runtime.Version(),
			"os":             runtime.GOOS,
			"arch":           runtime.GOARCH,
			"port":           cfg.App.Port,
			"listen_addr":    fmt.Sprintf(":%d", cfg.App.Port),
			"lan_ips":        getLocalIPv4Addresses(),
			"features":       features,
		}
		c.JSON(http.StatusOK, gin.H{
			"status":         data["status"],
			"version":        data["version"],
			"server_name":    data["server_name"],
			"profile":        data["profile"],
			"schema_version": data["schema_version"],
			"capabilities":   data["capabilities"],
			"go":             data["go"],
			"os":             data["os"],
			"arch":           data["arch"],
			"port":           data["port"],
			"listen_addr":    data["listen_addr"],
			"lan_ips":        data["lan_ips"],
			"features":       features,
			"data":           data,
		})
	})

	r.GET("/manifest.json", func(c *gin.Context) {
		c.Header("Cache-Control", "no-cache")
		c.File(cfg.App.WebDir + "/manifest.json")
	})
	r.GET("/sw.js", func(c *gin.Context) {
		c.Header("Service-Worker-Allowed", "/")
		c.Header("Cache-Control", "no-store, no-cache, must-revalidate")
		c.Header("Pragma", "no-cache")
		c.Header("Expires", "0")
		c.File(cfg.App.WebDir + "/sw.js")
	})
	r.GET("/api/ws", jwtMiddleware, childGate, handlers.WS.HandleWebSocket)
}

func getLocalIPv4Addresses() []string {
	ips := make([]string, 0, 4)
	interfaces, err := net.Interfaces()
	if err != nil {
		return ips
	}
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() {
				continue
			}
			if ipv4 := ip.To4(); ipv4 != nil {
				ips = append(ips, ipv4.String())
			}
		}
	}
	return ips
}
