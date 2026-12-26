package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/handler"
	embyh "github.com/nowen-video/nowen-video/internal/handler/emby"
	"github.com/nowen-video/nowen-video/internal/middleware"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"github.com/nowen-video/nowen-video/internal/service"
	"github.com/nowen-video/nowen-video/internal/version"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func main() {
	appVer := version.Current()

	// 加载配置
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	// 初始化日志
	var zapCfg zap.Config
	if cfg.App.Debug {
		zapCfg = zap.NewDevelopmentConfig()
	} else {
		zapCfg = zap.NewProductionConfig()
	}
	if lvl, parseErr := zapcore.ParseLevel(strings.TrimSpace(cfg.Logging.Level)); parseErr == nil {
		zapCfg.Level = zap.NewAtomicLevelAt(lvl)
	}
	var attachZapErrorLog func(*service.ErrorLogService)
	logger, err := zapCfg.Build(zap.WrapCore(func(core zapcore.Core) zapcore.Core {
		wrapped, attachFn := service.NewErrorLogZapCore(core)
		attachZapErrorLog = attachFn
		return wrapped
	}))
	if err != nil {
		logger, _ = zap.NewProduction()
	}
	if attachZapErrorLog == nil {
		attachZapErrorLog = func(*service.ErrorLogService) {}
	}
	defer logger.Sync()
	sugar := logger.Sugar()

	// 初始化数据库
	// 配置 GORM Logger：忽略 RecordNotFound 日志噪音，在 error 级别下仅输出数据库错误
	gormLevel := gormlogger.Warn
	switch strings.ToLower(strings.TrimSpace(cfg.Logging.Level)) {
	case "error", "dpanic", "panic", "fatal":
		gormLevel = gormlogger.Error
	case "silent", "off":
		gormLevel = gormlogger.Silent
	}
	baseGormLog := gormlogger.New(
		log.Default(),
		gormlogger.Config{
			SlowThreshold:             200 * time.Millisecond,
			LogLevel:                  gormLevel,
			IgnoreRecordNotFoundError: true, // 消除正常业务查询的 "record not found" 噪音
			Colorful:                  false,
		},
	)
	gormLog, attachGormErrorLog := service.NewGormErrorLogger(baseGormLog)
	db, err := gorm.Open(sqlite.Open(cfg.GetDBDSN()), &gorm.Config{
		Logger: gormLog,
	})
	if err != nil {
		sugar.Fatalf("连接数据库失败: %v", err)
	}

	// SQLite 写入是排他锁，多连接只会增加 SQLITE_BUSY 概率。
	// 强制单写连接 + WAL（读不阻塞写），是 SQLite 单文件场景的最佳实践。
	if sqlDB, dbErr := db.DB(); dbErr == nil {
		sqlDB.SetMaxOpenConns(1)
		sqlDB.SetMaxIdleConns(1)
		sqlDB.SetConnMaxLifetime(0)
	} else {
		sugar.Warnf("获取底层 sql.DB 失败: %v", dbErr)
	}
	// 双保险：即便 DSN 参数被驱动忽略，这里也会通过 PRAGMA 显式打开关键开关
	if err := db.Exec("PRAGMA journal_mode=WAL").Error; err != nil {
		sugar.Warnf("设置 PRAGMA journal_mode=WAL 失败: %v", err)
	}
	if cfg.Database.BusyTimeout > 0 {
		if err := db.Exec(fmt.Sprintf("PRAGMA busy_timeout=%d", cfg.Database.BusyTimeout)).Error; err != nil {
			sugar.Warnf("设置 PRAGMA busy_timeout 失败: %v", err)
		}
	}
	if err := db.Exec("PRAGMA synchronous=NORMAL").Error; err != nil {
		sugar.Warnf("设置 PRAGMA synchronous=NORMAL 失败: %v", err)
	}

	// 自动迁移
	if err := model.AutoMigrate(db); err != nil {
		sugar.Fatalf("数据库迁移失败: %v", err)
	}
	sugar.Info("数据库迁移完成")

	// 初始化各层
	repos := repository.NewRepositories(db)
	services := service.NewServices(repos, cfg, sugar)
	attachZapErrorLog(services.ErrorLog)
	attachGormErrorLog(services.ErrorLog)
	handlers := handler.NewHandlers(services, repos, cfg, sugar)
	runtimeHistoryHandler := handler.NewRuntimeHistoryHandler(
		service.NewRuntimeHistoryService(repository.NewRuntimeHistoryRepo(repos.DB()), sugar),
		sugar,
	)
	playbackRuntime, err := newFullPlaybackRuntime(cfg, services, repos, sugar)
	if err != nil {
		sugar.Fatalf("初始化临时播放会话服务失败: %v", err)
	}

	// 确保首次运行时创建管理员账号
	if err := services.User.EnsureAdminExists(); err != nil {
		sugar.Warnf("创建默认管理员失败: %v", err)
	}

	// 启动时清理孤立数据（处理历史遗留的数据不一致问题）
	services.Library.CleanOrphanedData()

	// 若配置开启，随主服务拉起 Python 番号刮削微服务（子进程）
	pythonLauncher := service.NewAdultPythonLauncher(cfg, sugar)
	if err := pythonLauncher.Start(); err != nil {
		sugar.Warnf("[adult-python] 启动 Python 微服务失败（不影响主服务）: %v", err)
	}
	// 将启动器注入到 handler，用户在前端保存配置时可按需拉起 / 回收子进程
	if handlers.AdultScraper != nil {
		handlers.AdultScraper.SetPythonLauncher(pythonLauncher)
	}

	// 设置路由
	if !cfg.App.Debug {
		gin.SetMode(gin.ReleaseMode)
	}
	r := gin.New()
	r.Use(
		middleware.RequestID(),
		middleware.RequestLoggerWithLevel(gin.DefaultWriter, cfg.Logging.Level),
		middleware.ErrorRecovery(services.ErrorLog, sugar),
		middleware.ErrorCapture(services.ErrorLog),
	)

	// 全局中间件
	// 默认放行 Tauri 桌面端的两种 webview origin：
	// - Windows WebView2：http://tauri.localhost
	// - macOS/Linux：tauri://localhost
	// 用户配置的 CORSOrigins 会叠加生效
	corsOrigins := append([]string{
		"tauri://localhost",
		"http://tauri.localhost",
		"https://tauri.localhost",
	}, cfg.App.CORSOrigins...)
	handler.InitRuntimeNetworkSettings(repos.SystemSetting, cfg)
	r.Use(middleware.LANAccessGuard())
	r.Use(middleware.CORS(corsOrigins...))
	r.Use(middleware.Security())
	r.Use(middleware.RateLimitWithConfig(middleware.RateLimitConfig{
		MaxRequests:  600, // 每分钟600次请求
		Window:       time.Minute,
		ExcludePaths: []string{"/api/ws"}, // WebSocket 不受速率限制
	}))

	// JWT Secret 安全检查
	if cfg.Secrets.JWTSecret == "" {
		sugar.Fatal("JWT Secret 未配置或自动生成失败，无法启动")
	}
	if cfg.IsDefaultJWTSecret() {
		sugar.Infof("ℹ️  使用自动生成的 JWT Secret，已持久化到 %s/.jwt_secret（重启不会导致登录失效）。如需自定义请在配置文件中设置 secrets.jwt_secret。", cfg.App.DataDir)
	}

	// 带服务端校验的 JWT 中间件：支持 TokenVersion 吸销 + 封禁账号拦截
	jwtMiddleware := middleware.JWTAuthWithValidator(
		cfg.Secrets.JWTSecret,
		services.Auth.ValidateTokenVersion,
		services.Auth.ValidateDeviceSession,
	)

	// Refresh 专用中间件：允许"签名合法但已过期"的 token 进行一次续签，
	// 避免用户打开应用时正好 token 过期而被直接踢回登录页。
	// 仍会校验 TokenVersion / 禁用状态，因此密码变更/封号后旧 token 仍无法续签。
	jwtRefreshMiddleware := middleware.JWTAuthAllowExpired(
		cfg.Secrets.JWTSecret,
		services.Auth.ValidateTokenVersion,
		services.Auth.ValidateDeviceSession,
	)

	// 登录日志与报错日志清理定时任务
	go func() {
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		_ = repos.LoginLog.CleanOlderThan(90)
		if services.ErrorLog != nil {
			services.ErrorLog.RunMaintenance()
		}
		for range ticker.C {
			_ = repos.LoginLog.CleanOlderThan(90)
			if services.ErrorLog != nil {
				services.ErrorLog.RunMaintenance()
			}
		}
	}()

	// 公开路由（无需认证）
	if handlers.ErrorLog != nil {
		r.POST("/api/error-logs/report", middleware.RateLimit(120), handlers.ErrorLog.Report)
	}
	handlers.Auth.RegisterDevicePairing(r)
	auth := r.Group("/api/auth")
	{
		auth.POST("/login", handlers.Auth.Login)
		auth.GET("/status", handlers.Auth.Status)                                // 系统初始化状态（公开）
		auth.POST("/register", middleware.RateLimit(10), handlers.Auth.Register) // 注册接口额外限制：每分钟10次
	}

	// 桌面端健康检查（公开，供 Tauri 壳健康探测）
	r.GET("/api/health", func(c *gin.Context) {
		features := gin.H{
			"emby_compat":      true,
			"emby_discovery":   cfg.Emby.EnableAutoDiscovery,
			"ai_enabled":       cfg.AI.Enabled,
			"smart_search":     cfg.AI.EnableSmartSearch,
			"recommend_reason": cfg.AI.EnableRecommendReason,
			"metadata_enhance": cfg.AI.EnableMetadataEnhance,
			"webdav":           cfg.Storage.WebDAV.Enabled,
			"alist":            cfg.Storage.Alist.Enabled,
			"s3":               cfg.Storage.S3.Enabled,
			"strm_hls_rewrite": cfg.STRM.RewriteHLS,
		}
		health := gin.H{
			"status":      "ok",
			"version":     appVer,
			"server_name": cfg.Emby.ServerName,
			"go":          runtime.Version(),
			"os":          runtime.GOOS,
			"arch":        runtime.GOARCH,
			"port":        cfg.App.Port,
			"listen_addr": fmt.Sprintf(":%d", cfg.App.Port),
			"lan_ips":     getLocalIPv4Addresses(),
			"features":    features,
		}
		c.JSON(200, gin.H{
			"status":      health["status"],
			"version":     health["version"],
			"server_name": health["server_name"],
			"go":          health["go"],
			"os":          health["os"],
			"arch":        health["arch"],
			"port":        health["port"],
			"listen_addr": health["listen_addr"],
			"lan_ips":     health["lan_ips"],
			"features":    health["features"],
			"data":        health,
		})
	})

	// 需要认证的auth路由
	authProtected := r.Group("/api/auth")
	{
		// refresh 用宽松中间件：允许过期 token 续签
		authProtected.POST("/refresh", jwtRefreshMiddleware, handlers.Auth.RefreshToken)
		// 改密要求严格校验
		authProtected.PUT("/password", jwtMiddleware, handlers.Auth.ChangePassword)
	}

	// PWA 资源文件（公开访问）
	r.GET("/manifest.json", func(c *gin.Context) {
		c.File(cfg.App.WebDir + "/manifest.json")
	})
	r.GET("/sw.js", func(c *gin.Context) {
		c.Header("Service-Worker-Allowed", "/")
		c.File(cfg.App.WebDir + "/sw.js")
	})

	// WebSocket路由（需要认证）
	r.GET("/api/ws", jwtMiddleware, handler.ChildAccessGate(repos.DB()), handlers.WS.HandleWebSocket)

	// 需要认证的路由
	api := r.Group("/api")
	api.Use(jwtMiddleware, handler.ChildAccessGate(repos.DB()))
	handler.RegisterFamilyPlayback(api, repos.DB())
	handlers.Auth.RegisterDeviceManagement(api)
	{
		// 媒体库
		api.GET("/libraries", handlers.Library.List)
		api.GET("/libraries/scan-status", middleware.AdminOnly(), handlers.Library.ScanStatus)
		api.POST("/libraries", middleware.AdminOnly(), handlers.Library.Create)
		api.PUT("/libraries/:id", middleware.AdminOnly(), handlers.Library.Update)
		api.POST("/libraries/:id/scan", middleware.AdminOnly(), handlers.Library.Scan)
		api.POST("/libraries/:id/reindex", middleware.AdminOnly(), handlers.Library.Reindex)
		api.DELETE("/libraries/:id", middleware.AdminOnly(), handlers.Library.Delete)

		// 媒体守卫：非管理员访问媒体时校验媒体库权限 + 内容分级 + 每日时长
		guardByMediaID := handler.MediaPermissionGuard(services.Permission, repos.Media, "id")
		guardByMediaIDParam := handler.MediaPermissionGuard(services.Permission, repos.Media, "mediaId")
		guardByLibraryQuery := handler.LibraryPermissionGuard(services.Permission, "")

		// 媒体内容
		api.GET("/media", guardByLibraryQuery, handlers.Media.List)
		api.GET("/media/:id", guardByMediaID, handlers.Media.Detail)
		api.GET("/media/:id/enhanced", guardByMediaID, handlers.Media.DetailEnhanced)
		api.GET("/media/:id/versions", guardByMediaID, handlers.Media.Versions)
		api.GET("/media/recent", handlers.Media.Recent)
		api.GET("/media/recent/aggregated", handlers.Media.RecentAggregated)
		api.GET("/media/recent/mixed", handlers.Media.RecentMixed)
		api.GET("/media/aggregated", guardByLibraryQuery, handlers.Media.ListAggregated)
		api.GET("/media/mixed", guardByLibraryQuery, handlers.Media.ListMixed)
		api.GET("/media/continue", handlers.Media.Continue)

		// 剧集合集
		api.GET("/series", handlers.Series.List)
		api.GET("/series/:id", handlers.Series.Detail)
		api.GET("/series/:id/seasons", handlers.Series.Seasons)
		api.GET("/series/:id/seasons/:season", handlers.Series.SeasonEpisodes)
		api.GET("/series/:id/next", handlers.Series.NextEpisode)

		// 流媒体（全部挂载媒体权限守卫）
		api.GET("/stream/:id/info", guardByMediaID, handlers.Stream.MediaInfo)
		handler.RegisterPlayerHelper(r, api, handlers, repos, services, guardByMediaID)
		api.GET("/stream/:id/direct", guardByMediaID, handlers.Stream.Direct)
		api.GET("/stream/:id/remux", guardByMediaID, handlers.Stream.Remux)
		// 播放进度上报（驱动 Throttling 节流）
		// 客户端带宽上报（驱动 ABR 档位过滤建议）
		// 节流/转码状态快照（供前端播放器 Settings 菜单可视化）
		playbackRuntime.Register(api, guardByMediaID)

		// STRM 远程流专用端点
		api.GET("/stream/:id/strm-seg", guardByMediaID, handlers.Stream.STRMSegment) // HLS 分片/子 playlist/key 代理
		api.GET("/stream/:id/strm-check", guardByMediaID, handlers.Stream.STRMCheck) // 链路健康检查

		// 多音轨 HLS 路由（独立于 /stream/:id/:quality/... 避免参数冲突）
		// /api/audio-track/:id/:trackIdx.m3u8       按需音轨 playlist
		// /api/audio-track/:id/:trackIdx/:seg        按需音轨分片

		// 海报/缩略图（不做权限校验：海报属于媒体元信息，不可播放）
		api.GET("/media/:id/poster", handlers.Stream.Poster)
		api.GET("/media/:id/backdrop", handlers.Stream.Backdrop)
		api.GET("/media/:id/logo", handlers.Stream.Logo)

		_ = guardByMediaIDParam // 单保留变量供下文使用

		api.GET("/series/:id/poster", handlers.Series.Poster)
		api.GET("/series/:id/backdrop", handlers.Series.Backdrop)
		api.GET("/series/:id/logo", handlers.Series.Logo)
		api.GET("/series/:id/persons", handlers.Series.GetPersons)
		api.GET("/media/:id/persons", handlers.Media.GetPersons)

		// 演员作品
		api.GET("/persons/:id", handlers.Media.GetPersonDetail)
		api.GET("/persons/:id/media", handlers.Media.GetPersonMedia)
		api.GET("/persons/:id/profile", handlers.Media.PersonProfile)

		// 字幕
		api.GET("/subtitle/:id/tracks", guardByMediaID, handlers.Subtitle.ListTracks)
		api.GET("/subtitle/:id/extract/:index", guardByMediaID, handlers.Subtitle.ExtractTrack)
		api.GET("/subtitle/external", guardByMediaID, handlers.Subtitle.ServeExternal)
		// P0: 批量字幕提取导出
		api.POST("/subtitle/:id/extract-all", guardByMediaID, handlers.Subtitle.ExtractAll)
		// P2: 异步字幕提取（大文件）
		api.POST("/subtitle/:id/extract-all/async", guardByMediaID, handlers.Subtitle.ExtractAllAsync)
		// 下载已提取的字幕文件
		api.GET("/subtitle/download", guardByMediaID, handlers.Subtitle.DownloadExtracted)

		// 字幕在线搜索与下载
		api.GET("/subtitle/:id/search", guardByMediaID, handlers.SubtitleSearch.SearchSubtitles)
		api.POST("/subtitle/:id/download", guardByMediaID, handlers.SubtitleSearch.DownloadSubtitle)

		// AI 字幕生成（语音识别）
		api.POST("/subtitle/:id/ai/generate", guardByMediaID, handlers.Subtitle.GenerateAISubtitle)
		api.GET("/subtitle/:id/ai/status", guardByMediaID, handlers.Subtitle.GetAISubtitleStatus)
		api.GET("/subtitle/:id/ai/serve", guardByMediaID, handlers.Subtitle.ServeAISubtitle)
		api.DELETE("/subtitle/:id/ai", guardByMediaID, handlers.Subtitle.DeleteAISubtitle)

		// 字幕翻译（AI 翻译）
		api.POST("/subtitle/:id/translate", guardByMediaID, handlers.Subtitle.TranslateSubtitle)
		api.GET("/subtitle/:id/translate/status", guardByMediaID, handlers.Subtitle.GetTranslateStatus)
		api.GET("/subtitle/:id/translate/:lang/serve", guardByMediaID, handlers.Subtitle.ServeTranslatedSubtitle)

		// ASR 服务状态
		api.GET("/asr/status", handlers.Subtitle.GetASRStatus)

		// 字幕预处理状态（用户可查询）
		api.GET("/subtitle-preprocess/media/:id/status", guardByMediaID, handlers.SubtitlePreprocess.GetMediaStatus)

		// 视频预处理（用户可查询状态和播放预处理内容）
		api.GET("/preprocess/media/:id/status", handlers.Preprocess.GetMediaTask)
		api.GET("/preprocess/media/:id/master.m3u8", handlers.Preprocess.ServePreprocessedMaster)
		api.GET("/preprocess/media/:id/:quality/:segment", handlers.Preprocess.ServePreprocessedSegment)
		api.GET("/preprocess/media/:id/thumbnail", handlers.Preprocess.ServeThumbnail)
		api.GET("/preprocess/media/:id/keyframe/:index", handlers.Preprocess.ServeKeyframe)
		api.GET("/preprocess/media/:id/sprite.jpg", handlers.Preprocess.ServeSprite)
		api.GET("/preprocess/media/:id/sprite.vtt", handlers.Preprocess.ServeSpriteVTT)

		// 元数据刮削（管理员）
		api.POST("/media/:id/scrape", middleware.AdminOnly(), handlers.Metadata.ScrapeMedia)

		// 用户
		api.GET("/users/me", handlers.User.Profile)
		api.PUT("/users/me", handlers.User.UpdateProfile)
		api.GET("/users/me/login-logs", handlers.User.LoginLogs)
		api.PUT("/users/me/progress/:mediaId", handlers.User.UpdateProgress)
		api.GET("/users/me/favorites", handlers.User.Favorites)
		api.POST("/users/me/favorites/:mediaId", handlers.User.AddFavorite)
		api.DELETE("/users/me/favorites/:mediaId", handlers.User.RemoveFavorite)
		api.GET("/users/me/favorites/:mediaId/check", handlers.User.CheckFavorite)
		api.GET("/users/me/progress/:mediaId", handlers.User.GetProgress)

		// 观看历史
		api.GET("/users/me/history", handlers.User.History)
		api.DELETE("/users/me/history/:mediaId", handlers.User.DeleteHistory)
		api.DELETE("/users/me/history", handlers.User.ClearHistory)

		// 播放列表
		api.GET("/playlists", handlers.Playlist.List)
		api.POST("/playlists", handlers.Playlist.Create)
		api.GET("/playlists/:id", handlers.Playlist.Detail)
		api.DELETE("/playlists/:id", handlers.Playlist.Delete)
		api.POST("/playlists/:id/items/:mediaId", handlers.Playlist.AddItem)
		api.DELETE("/playlists/:id/items/:mediaId", handlers.Playlist.RemoveItem)

		// 搜索
		api.GET("/search", handlers.Media.Search)
		api.GET("/search/advanced", handlers.Media.SearchAdvanced)
		api.GET("/search/mixed", handlers.Media.SearchMixed)

		// 智能推荐
		api.GET("/recommend", handlers.Recommend.GetRecommendations)
		api.GET("/recommend/similar/:mediaId", handlers.Recommend.GetSimilarMedia)

		// AI 智能搜索
		api.GET("/ai/search", handlers.AI.SmartSearch)

		// 投屏
		api.GET("/cast/devices", handlers.Cast.ListDevices)
		api.POST("/cast/devices/refresh", handlers.Cast.RefreshDevices)
		api.POST("/cast/start", handlers.Cast.CastMedia)
		api.GET("/cast/sessions", handlers.Cast.ListSessions)
		api.GET("/cast/sessions/:sessionId", handlers.Cast.GetSession)
		api.POST("/cast/sessions/:sessionId/control", handlers.Cast.ControlCast)
		api.DELETE("/cast/sessions/:sessionId", handlers.Cast.StopSession)

		// 视频书签
		api.POST("/bookmarks", handlers.Bookmark.Create)
		api.GET("/bookmarks", handlers.Bookmark.ListByUser)
		api.GET("/bookmarks/media/:mediaId", handlers.Bookmark.ListByMedia)
		api.PUT("/bookmarks/:id", handlers.Bookmark.Update)
		api.DELETE("/bookmarks/:id", handlers.Bookmark.Delete)

		// 评论与评分 / 弹幕
		api.GET("/media/:id/comments", handlers.Comment.ListByMedia)
		api.POST("/media/:id/comments", handlers.Comment.Create)
		api.DELETE("/comments/:id", handlers.Comment.Delete)
		api.GET("/media/:id/danmaku", guardByMediaID, handlers.Danmaku.ListByMedia)
		api.POST("/media/:id/danmaku", guardByMediaID, handlers.Danmaku.Create)
		api.POST("/media/:id/danmaku/match", guardByMediaID, handlers.Danmaku.AutoMatch)
		api.POST("/media/:id/danmaku/bind", guardByMediaID, handlers.Danmaku.Bind)
		api.PATCH("/media/:id/danmaku/offset", guardByMediaID, handlers.Danmaku.UpdateOffset)
		api.POST("/media/:id/danmaku/import-xml", guardByMediaID, handlers.Danmaku.ImportXML)
		api.GET("/media/:id/danmaku/export-xml", guardByMediaID, handlers.Danmaku.ExportXML)
		api.DELETE("/media/:id/danmaku/binding", guardByMediaID, handlers.Danmaku.Unbind)
		api.GET("/danmaku/search", handlers.Danmaku.Search)
		api.POST("/series/:id/danmaku/match", middleware.AdminOnly(), handlers.Danmaku.BatchMatchSeries)
		api.POST("/danmaku/batch-match", middleware.AdminOnly(), handlers.Danmaku.BatchMatch)

		// 播放统计
		api.POST("/stats/playback", handlers.Stats.RecordPlayback)
		api.GET("/stats/me", handlers.Stats.GetUserStats)
		api.GET("/stats/most-watched", handlers.Stats.GetMostWatched)

		// ==================== V2: 音乐库 ====================
		api.GET("/music/tracks", handlers.Music.ListTracks)
		api.GET("/music/albums", handlers.Music.ListAlbums)
		api.GET("/music/albums/:id", handlers.Music.GetAlbum)
		api.GET("/music/search", handlers.Music.SearchMusic)
		api.GET("/music/tracks/:id/lyrics", handlers.Music.GetLyrics)
		api.POST("/music/tracks/:id/love", handlers.Music.ToggleLove)
		api.GET("/music/playlists", handlers.Music.ListPlaylists)
		api.POST("/music/playlists", handlers.Music.CreatePlaylist)
		api.GET("/music/playlists/:id", handlers.Music.GetPlaylist)
		api.POST("/music/playlists/:id/tracks", handlers.Music.AddToPlaylist)

		// ==================== V2: 图片库 ====================
		api.GET("/photos", handlers.Photo.ListPhotos)
		api.GET("/photos/:id", handlers.Photo.GetPhoto)
		api.GET("/photos/albums", handlers.Photo.ListAlbums)
		api.POST("/photos/albums", handlers.Photo.CreateAlbum)
		api.POST("/photos/albums/:id/photos", handlers.Photo.AddPhotosToAlbum)
		api.POST("/photos/:id/favorite", handlers.Photo.ToggleFavorite)
		api.POST("/photos/:id/rating", handlers.Photo.SetRating)
		api.GET("/photos/search", handlers.Photo.SearchPhotos)
		api.GET("/photos/stats", handlers.Photo.GetStats)

		// ==================== V2: 联邦架构（共享媒体搜索） ====================
		api.GET("/federation/search", handlers.Federation.SearchSharedMedia)
		api.GET("/federation/stream/:id", handlers.Federation.GetSharedMediaStream)

		// ==================== V3: AI 场景识别与内容理解 ====================
		api.POST("/media/:id/ai/chapters", handlers.AIScene.GenerateChapters)

		// ==================== 电影系列合集 ====================
		api.GET("/media/:id/collection", handlers.Collection.GetMediaCollection)
		api.GET("/collections", handlers.Collection.ListCollections)
		api.GET("/collections/search", handlers.Collection.SearchCollections) // search 必须在 :id 之前注册
		api.GET("/collections/:id", handlers.Collection.GetCollectionDetail)
		api.GET("/collections/:id/poster", handlers.Collection.Poster)
		api.GET("/media/:id/chapters", handlers.AIScene.GetChapters)
		api.POST("/media/:id/ai/highlights", handlers.AIScene.ExtractHighlights)
		api.GET("/media/:id/highlights", handlers.AIScene.GetHighlights)
		api.POST("/media/:id/ai/covers", handlers.AIScene.GenerateCoverCandidates)
		api.GET("/media/:id/covers", handlers.AIScene.GetCoverCandidates)
		api.POST("/media/:id/covers/:candidateId/select", handlers.AIScene.SelectCover)
		api.POST("/media/:id/covers/apply", handlers.AIScene.ApplyCover)
		api.GET("/media/:id/ai/tasks", handlers.AIScene.GetAnalysisTasks)
		api.GET("/ai/tasks/:taskId", handlers.AIScene.GetAnalysisTask)
	}

	// 豆瓣 Cookie 懒人版一键导入（公开路由，通过一次性 token 鉴权，专供 douban.com 页面 Bookmarklet 跨域调用）
	// 自带跨域放行：仅放行 douban.com / www.douban.com / *.douban.com
	r.OPTIONS("/api/admin/settings/douban/import", handler.DoubanImportCORS(), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	r.POST("/api/admin/settings/douban/import", handler.DoubanImportCORS(), handlers.Admin.ImportDoubanCookie)

	// 浏览器扩展通用弹幕直采桥接 API（支持长期令牌 nvext_... 或管理员 JWT，支持扩展跨域）
	if handlers.Danmaku != nil {
		dmBridge := r.Group("/api/admin/danmaku/browser")
		dmBridge.Use(handler.BrowserBridgeCORS())
		dmBridge.OPTIONS("/*any", func(c *gin.Context) { c.Status(http.StatusNoContent) })
		dmAuthed := dmBridge.Group("")
		dmAuthed.Use(handlers.Danmaku.BrowserBridgeAuth(jwtMiddleware))
		dmAuthed.GET("/media-search", handlers.Danmaku.BrowserMediaSearch)
		dmAuthed.POST("/import", handlers.Danmaku.BrowserImport)
	}

	// 管理路由
	admin := r.Group("/api/admin")
	admin.Use(jwtMiddleware, middleware.AdminOnly())
	{
		admin.GET("/users", handlers.Admin.ListUsers)
		admin.POST("/users", handlers.Admin.CreateUser)
		admin.PUT("/users/:id", handlers.Admin.UpdateUser)
		admin.POST("/users/:id/disabled", handlers.Admin.SetUserDisabled)
		admin.DELETE("/users/:id", handlers.Admin.DeleteUser)
		admin.PUT("/users/:id/password", handlers.Admin.ResetUserPassword)

		// 登录日志 / 审计日志 / 报错日志
		admin.GET("/login-logs", handlers.Admin.ListLoginLogs)
		admin.GET("/audit-logs", handlers.Admin.ListAuditLogs)
		if handlers.ErrorLog != nil {
			admin.GET("/error-logs", handlers.ErrorLog.List)
			admin.GET("/error-logs/groups", handlers.ErrorLog.ListGroups)
			admin.GET("/error-logs/stats", handlers.ErrorLog.Stats)
			admin.GET("/error-logs/export", handlers.ErrorLog.Export)
			admin.POST("/error-logs/cleanup", handlers.ErrorLog.Cleanup)
			admin.POST("/error-logs/test", handlers.ErrorLog.CreateTestError)
			admin.PATCH("/error-logs/fingerprint/:fingerprint/status", handlers.ErrorLog.UpdateFingerprintStatus)
			admin.GET("/error-logs/:id", handlers.ErrorLog.Detail)
			admin.PATCH("/error-logs/:id/status", handlers.ErrorLog.UpdateStatus)
			admin.DELETE("/error-logs/:id", handlers.ErrorLog.Delete)
		}

		// 邀请码管理
		admin.GET("/invite-codes", handlers.Admin.ListInviteCodes)
		admin.POST("/invite-codes", handlers.Admin.CreateInviteCode)
		admin.DELETE("/invite-codes/:id", handlers.Admin.DeleteInviteCode)
		admin.GET("/system", handlers.Admin.SystemInfo)
		admin.GET("/client-release", handler.ClientRelease)
		admin.GET("/library-health", handlers.Admin.LibraryHealth)
		admin.GET("/runtime-history", runtimeHistoryHandler.List)
		admin.GET("/runtime-history/summary", runtimeHistoryHandler.Summary)
		admin.GET("/runtime-history/jobs/:id", runtimeHistoryHandler.Detail)
		// 转码任务管理面板（与预处理交互对齐）
		// 注意：使用 /transcode-tasks 前缀，避免与上面 /transcode/:taskId/cancel 的通配段产生 Gin 路由冲突

		// TMDb 配置管理
		admin.GET("/settings/tmdb", handlers.Admin.GetTMDbConfig)
		admin.PUT("/settings/tmdb", handlers.Admin.UpdateTMDbConfig)
		admin.DELETE("/settings/tmdb", handlers.Admin.ClearTMDbConfig)
		admin.GET("/settings/tmdb/validate", handlers.Admin.ValidateTMDbConfig)
		admin.POST("/settings/tmdb/test", handlers.Admin.TestTMDbAPIKey)
		// TMDb 代理配置（API / 图片镜像，国内直连超时时使用）
		admin.PUT("/settings/tmdb/proxy", handlers.Admin.UpdateTMDbProxy)
		admin.DELETE("/settings/tmdb/proxy", handlers.Admin.ClearTMDbProxy)
		admin.POST("/settings/tmdb/proxy/test", handlers.Admin.TestTMDbProxy)

		// 系统全局设置
		admin.GET("/settings/system", handlers.Admin.GetSystemSettings)
		admin.PUT("/settings/system", handlers.Admin.UpdateSystemSettings)

		// 弹幕源与策略设置
		admin.GET("/settings/danmaku", handlers.Danmaku.GetSettings)
		admin.PUT("/settings/danmaku", handlers.Danmaku.UpdateSettings)
		admin.POST("/settings/danmaku/test", handlers.Danmaku.TestProvider)

		// STRM 远程流全局配置
		admin.GET("/strm/config", handlers.Admin.GetSTRMConfig)
		admin.PUT("/strm/config", handlers.Admin.UpdateSTRMConfig)

		// 批量操作
		admin.POST("/batch/scan", handlers.Admin.BatchScan)
		admin.POST("/batch/scrape", handlers.Admin.BatchScrape)

		// 权限管理
		admin.GET("/permissions/:userId", handlers.Admin.GetUserPermission)
		admin.PUT("/permissions/:userId", handlers.Admin.UpdateUserPermission)

		// 内容分级
		admin.GET("/rating/:mediaId", handlers.Admin.GetContentRating)
		admin.PUT("/rating/:mediaId", handlers.Admin.SetFamilyRating)
		admin.PUT("/series/:seriesId/rating", handlers.Admin.SetFamilyRating)

		// 手动元数据匹配
		admin.GET("/metadata/search", handlers.Admin.SearchMetadata)
		admin.POST("/media/:mediaId/match", handlers.Admin.MatchMetadata)
		admin.POST("/media/:mediaId/unmatch", handlers.Admin.UnmatchMetadata)
		admin.PUT("/media/:mediaId/metadata", handlers.Admin.UpdateMediaMetadata)
		admin.DELETE("/media/:mediaId", handlers.Admin.DeleteMedia)

		// STRM 单条覆写（UA/Referer/Cookie/Headers，应急修复鉴权）
		admin.GET("/media/:mediaId/strm", handlers.Admin.GetMediaSTRM)
		admin.PUT("/media/:mediaId/strm", handlers.Admin.UpdateMediaSTRM)

		// 剧集合集管理
		admin.POST("/series/:seriesId/match", handlers.Admin.MatchSeriesMetadata)
		admin.POST("/series/:seriesId/unmatch", handlers.Admin.UnmatchSeriesMetadata)
		admin.POST("/series/:seriesId/scrape", handlers.Admin.ScrapeSeriesMetadata)
		admin.PUT("/series/:seriesId/metadata", handlers.Admin.UpdateSeriesMetadata)
		admin.DELETE("/series/:seriesId", handlers.Admin.DeleteSeries)

		// 剧集合并（多季自动合并为一个整体）
		admin.POST("/series/merge", handlers.Admin.MergeSeries)
		admin.POST("/series/auto-merge", handlers.Admin.AutoMergeSeries)
		admin.GET("/series/merge-candidates", handlers.Admin.MergeCandidates)

		// 图片管理
		admin.GET("/images/tmdb", handlers.Admin.SearchTMDbImages)
		admin.POST("/media/:mediaId/image/upload", handlers.Admin.UploadMediaImage)
		admin.POST("/media/:mediaId/image/url", handlers.Admin.SetMediaImageByURL)
		admin.POST("/media/:mediaId/image/tmdb", handlers.Admin.SetMediaImageFromTMDb)
		admin.POST("/series/:seriesId/image/upload", handlers.Admin.UploadSeriesImage)
		admin.POST("/series/:seriesId/image/url", handlers.Admin.SetSeriesImageByURL)
		admin.POST("/series/:seriesId/image/tmdb", handlers.Admin.SetSeriesImageFromTMDb)

		// 文件系统浏览
		admin.GET("/fs/browse", handlers.Admin.BrowseFS)

		// ==================== V2.1: WebDAV 存储管理 ====================
		admin.GET("/storage/webdav", handlers.Storage.GetWebDAVConfig)
		admin.PUT("/storage/webdav", handlers.Storage.UpdateWebDAVConfig)
		admin.POST("/storage/webdav/test", handlers.Storage.TestWebDAVConnection)
		admin.GET("/storage/webdav/status", handlers.Storage.GetWebDAVStatus)
		admin.POST("/storage/webdav/libraries/register", handlers.Storage.RegisterWebDAVLibrary)
		admin.GET("/storage/status", handlers.Storage.GetStorageStatus)

		// ==================== V2.3: Alist 聚合网盘管理 ====================
		admin.GET("/storage/alist", handlers.Storage.GetAlistConfig)
		admin.PUT("/storage/alist", handlers.Storage.UpdateAlistConfig)
		admin.POST("/storage/alist/test", handlers.Storage.TestAlistConnection)

		// ==================== V2.3: S3 兼容对象存储管理 ====================
		admin.GET("/storage/s3", handlers.Storage.GetS3Config)
		admin.PUT("/storage/s3", handlers.Storage.UpdateS3Config)
		admin.POST("/storage/s3/test", handlers.Storage.TestS3Connection)

		// 一键清空数据（保留影视文件）
		admin.POST("/system/clear-data", handlers.Admin.ClearAllData)

		// Bangumi 数据源
		admin.GET("/metadata/bangumi/search", handlers.Admin.SearchBangumi)
		admin.GET("/metadata/bangumi/subject/:subjectId", handlers.Admin.GetBangumiSubject)
		admin.POST("/media/:mediaId/match/bangumi", handlers.Admin.MatchMediaBangumi)
		admin.POST("/series/:seriesId/match/bangumi", handlers.Admin.MatchSeriesBangumi)
		admin.GET("/settings/bangumi", handlers.Admin.GetBangumiConfig)
		admin.PUT("/settings/bangumi", handlers.Admin.UpdateBangumiConfig)
		admin.DELETE("/settings/bangumi", handlers.Admin.ClearBangumiConfig)

		// 豆瓣数据源
		admin.GET("/metadata/douban/search", handlers.Admin.SearchDouban)
		admin.POST("/media/:mediaId/match/douban", handlers.Admin.MatchMediaDouban)
		admin.POST("/series/:seriesId/match/douban", handlers.Admin.MatchSeriesDouban)
		// 豆瓣 Cookie 配置
		admin.GET("/settings/douban", handlers.Admin.GetDoubanConfig)
		admin.PUT("/settings/douban", handlers.Admin.UpdateDoubanConfig)
		admin.DELETE("/settings/douban", handlers.Admin.ClearDoubanConfig)
		admin.POST("/settings/douban/validate", handlers.Admin.ValidateDoubanConfig)
		// 豆瓣 Cookie 懒人版一键导入：生成 token / 查询 token 状态（均需管理员登录）
		admin.POST("/settings/douban/import-token", handlers.Admin.CreateDoubanImportToken)
		admin.GET("/settings/douban/import-token", handlers.Admin.GetDoubanImportTokenStatus)

		// TheTVDB 数据源
		admin.GET("/metadata/thetvdb/search", handlers.Admin.SearchTheTVDB)
		admin.POST("/series/:seriesId/match/thetvdb", handlers.Admin.MatchSeriesTheTVDB)

		// AI 管理
		admin.GET("/ai/status", handlers.AI.GetAIStatus)
		admin.PUT("/ai/config", handlers.AI.UpdateAIConfig)
		admin.POST("/ai/auto-pilot", handlers.AI.EnableAutoPilot)
		admin.POST("/ai/test", handlers.AI.TestAIConnection)
		admin.DELETE("/ai/cache", handlers.AI.ClearAICache)
		admin.GET("/ai/cache", handlers.AI.GetAICacheStats)
		admin.GET("/ai/errors", handlers.AI.GetAIErrorLogs)
		admin.POST("/ai/test/search", handlers.AI.TestSmartSearch)
		admin.POST("/ai/test/recommend", handlers.AI.TestRecommendReason)
		// AI 模型选择 / 成本估算（懒人入库 & 配置面板使用）
		admin.GET("/ai/models", handlers.AICost.ListModels)
		admin.GET("/ai/cost/estimate", handlers.AICost.Estimate)
		admin.GET("/ai/cost/summary", handlers.AICost.Summary)

		// V7：AI 智能调度器 / 用量监控 / 故障转移
		admin.GET("/ai/presets", handlers.AI.ListProviderPresets)
		admin.POST("/ai/quick-config/qwen", handlers.AI.QuickConfigQwen)
		admin.GET("/ai/router", handlers.AI.GetRouterSnapshot)
		admin.POST("/ai/router/switch", handlers.AI.ForceSwitchProvider)
		admin.POST("/ai/router/restore", handlers.AI.RestoreProvider)
		admin.GET("/ai/router/logs", handlers.AI.ListFailoverLogs)
		admin.GET("/ai/usage", handlers.AI.GetUsageBuckets)

		// 用户观影统计（管理员）
		admin.GET("/stats/:userId", handlers.Stats.GetUserStatsAdmin)

		// ==================== 智能扫描重命名 ====================
		// 默认 dry-run；落盘需 confirm=true。完整 plan + journal，可回滚。
		admin.POST("/smart-rename/scan", handlers.SmartRename.Scan)
		admin.POST("/smart-rename/execute", handlers.SmartRename.Execute)
		admin.POST("/smart-rename/rollback/:planId", handlers.SmartRename.Rollback)
		admin.POST("/smart-rename/cancel/:planId", handlers.SmartRename.Cancel)
		admin.GET("/smart-rename/plans", handlers.SmartRename.ListPlans)
		admin.GET("/smart-rename/plans/:planId", handlers.SmartRename.GetPlan)
		admin.DELETE("/smart-rename/plans/:planId", handlers.SmartRename.DeletePlan)
		admin.PUT("/smart-rename/items/:itemId", handlers.SmartRename.UpdateItem)

		// ==================== 扫描后处理：虚拟归类与命名映射（仅 DB 层） ====================
		// 影视库扫描入库后自动执行：AI 智能识别 + 虚拟归类 + Jellyfin/Emby 风格命名映射。
		// 安全约束：全部接口仅写入 media_classifications 表，绝不修改任何磁盘文件。
		admin.GET("/scan-classify", handlers.ScanPostProcess.List)
		admin.GET("/scan-classify/stats", handlers.ScanPostProcess.Stats)
		admin.GET("/scan-classify/:mediaId", handlers.ScanPostProcess.Get)
		admin.POST("/scan-classify/reprocess", handlers.ScanPostProcess.Reprocess)
		admin.POST("/scan-classify/cancel", handlers.ScanPostProcess.Cancel)
		admin.POST("/scan-classify/correct", handlers.ScanPostProcess.Correct)
		admin.DELETE("/scan-classify", handlers.ScanPostProcess.Clear)

		// ==================== 懒人入库（一键入库） ====================
		// 用户只给 source_path，系统自动完成：扫描 → AI 分类 → 命名 → 落盘 → 建库 → 扫描。
		// 默认 hardlink 优先（同卷瞬时、跨卷自动 copy）；不删除源文件；目标已存在则跳过。
		admin.POST("/ingest/submit", handlers.LazyIngest.Submit)
		admin.GET("/ingest/jobs", handlers.LazyIngest.ListJobs)
		admin.GET("/ingest/jobs/:id", handlers.LazyIngest.GetJob)
		admin.GET("/ingest/jobs/:id/items", handlers.LazyIngest.GetJobItems)
		admin.POST("/ingest/jobs/:id/cancel", handlers.LazyIngest.CancelJob)
		admin.POST("/ingest/jobs/:id/rollback", handlers.LazyIngest.RollbackJob)

		// ==================== 番号刮削管理 ====================
		admin.GET("/adult-scraper/config", handlers.AdultScraper.GetConfig)
		admin.PUT("/adult-scraper/config", handlers.AdultScraper.UpdateConfig)
		admin.POST("/adult-scraper/scrape", handlers.AdultScraper.ScrapeByCode)
		admin.GET("/adult-scraper/browser/status", handlers.AdultScraper.BrowserMediaStatus)
		admin.POST("/adult-scraper/browser/import", handlers.AdultScraper.ImportBrowserMetadata)
		admin.GET("/adult-scraper/parse", handlers.AdultScraper.ParseCode)
		admin.GET("/adult-scraper/python-health", handlers.AdultScraper.PythonServiceHealth)

		// P2：聚合刮削 / 多源测试 / 映射表管理 / 扩展配置
		admin.POST("/adult-scraper/aggregate", handlers.AdultScraper.ScrapeAggregated)
		admin.GET("/adult-scraper/test-sources", handlers.AdultScraper.TestAllSources)
		admin.GET("/adult-scraper/mappings", handlers.AdultScraper.GetMappings)
		admin.POST("/adult-scraper/mappings", handlers.AdultScraper.AddMappings)
		admin.POST("/adult-scraper/normalize-test", handlers.AdultScraper.TestNormalize)
		admin.PUT("/adult-scraper/config-ext", handlers.AdultScraper.UpdateConfigExtended)

		// P3~P5：批量刮削 / 镜像管理 / 缓存 / 调度 / 报表
		admin.GET("/adult-scraper/lazy/status", handlers.AdultScraper.GetLazyStatus)
		admin.POST("/adult-scraper/lazy/start", handlers.AdultScraper.StartLazyScrape)
		admin.POST("/adult-scraper/lazy/retry-failed", handlers.AdultScraper.RetryLazyFailed)
		admin.POST("/adult-scraper/batch/start", handlers.AdultScraper.StartBatch)
		admin.POST("/adult-scraper/batch/:id/pause", handlers.AdultScraper.PauseBatch)
		admin.POST("/adult-scraper/batch/:id/resume", handlers.AdultScraper.ResumeBatch)
		admin.POST("/adult-scraper/batch/:id/cancel", handlers.AdultScraper.CancelBatch)
		admin.GET("/adult-scraper/batch/:id", handlers.AdultScraper.GetBatchStatus)
		admin.GET("/adult-scraper/batch", handlers.AdultScraper.ListBatchTasks)

		admin.GET("/adult-scraper/mirrors", handlers.AdultScraper.ListMirrors)
		admin.POST("/adult-scraper/mirrors/health-check", handlers.AdultScraper.HealthCheckMirrors)
		admin.POST("/adult-scraper/mirrors/:source", handlers.AdultScraper.SetMirrors)

		admin.GET("/adult-scraper/cache", handlers.AdultScraper.GetCacheStats)
		admin.DELETE("/adult-scraper/cache", handlers.AdultScraper.ClearCache)
		admin.DELETE("/adult-scraper/cache/:code", handlers.AdultScraper.InvalidateCache)

		admin.GET("/adult-scraper/scheduler", handlers.AdultScraper.GetSchedulerConfig)
		admin.PUT("/adult-scraper/scheduler", handlers.AdultScraper.UpdateSchedulerConfig)
		admin.POST("/adult-scraper/scheduler/run", handlers.AdultScraper.TriggerScheduler)

		admin.GET("/adult-scraper/report", handlers.AdultScraper.GetReport)
		admin.GET("/adult-scraper/failed-items", handlers.AdultScraper.GetFailedItems)
		admin.POST("/adult-scraper/retry-failed", handlers.AdultScraper.RetryFailed)

		// 文件夹扫描 + 自定义文件夹批量刮削（参考 mdcx 项目）
		admin.GET("/adult-scraper/folder/scan", handlers.AdultScraper.ScanFolder)
		admin.POST("/adult-scraper/folder/batch/start", handlers.AdultScraper.StartFolderBatch)
		admin.GET("/adult-scraper/folder/batch", handlers.AdultScraper.ListFolderBatch)
		admin.GET("/adult-scraper/folder/batch/:id", handlers.AdultScraper.GetFolderBatch)
		admin.POST("/adult-scraper/folder/batch/:id/cancel", handlers.AdultScraper.CancelFolderBatch)

		// Cookie 连通性测试
		admin.GET("/adult-scraper/cookie/test", handlers.AdultScraper.TestCookie)

		// 刮削数据管理
		admin.POST("/scrape/tasks", handlers.ScrapeManager.CreateTask)
		admin.POST("/scrape/tasks/batch", handlers.ScrapeManager.BatchCreateTasks)
		admin.GET("/scrape/tasks", handlers.ScrapeManager.ListTasks)
		admin.GET("/scrape/tasks/:id", handlers.ScrapeManager.GetTask)
		admin.PUT("/scrape/tasks/:id", handlers.ScrapeManager.UpdateTask)
		admin.DELETE("/scrape/tasks/:id", handlers.ScrapeManager.DeleteTask)
		admin.POST("/scrape/tasks/:id/scrape", handlers.ScrapeManager.StartScrape)
		admin.POST("/scrape/tasks/:id/translate", handlers.ScrapeManager.TranslateTask)
		admin.POST("/scrape/batch/scrape", handlers.ScrapeManager.BatchStartScrape)
		admin.POST("/scrape/batch/translate", handlers.ScrapeManager.BatchTranslate)
		admin.POST("/scrape/batch/delete", handlers.ScrapeManager.BatchDeleteTasks)
		admin.POST("/scrape/export", handlers.ScrapeManager.ExportTasks)
		admin.GET("/scrape/statistics", handlers.ScrapeManager.GetStatistics)
		admin.GET("/scrape/history", handlers.ScrapeManager.GetHistory)

		// 影视文件管理
		admin.GET("/files", handlers.FileManager.ListFiles)
		admin.GET("/files/folders", handlers.FileManager.GetFolderTree)
		admin.GET("/files/by-folder", handlers.FileManager.ListFilesByFolder)
		admin.POST("/files/folders/create", handlers.FileManager.CreateFolder)
		admin.POST("/files/folders/rename", handlers.FileManager.RenameFolder)
		admin.POST("/files/folders/delete", handlers.FileManager.DeleteFolder)
		admin.GET("/files/:id", handlers.FileManager.GetFileDetail)
		admin.POST("/files/import", handlers.FileManager.ImportFile)
		admin.POST("/files/import/batch", handlers.FileManager.BatchImportFiles)
		admin.GET("/files/scan", handlers.FileManager.ScanDirectory)
		admin.PUT("/files/:id", handlers.FileManager.UpdateFile)
		admin.DELETE("/files/:id", handlers.FileManager.DeleteFile)
		admin.POST("/files/batch/delete", handlers.FileManager.BatchDeleteFiles)
		admin.POST("/files/:id/scrape", handlers.FileManager.ScrapeFile)
		admin.POST("/files/batch/scrape", handlers.FileManager.BatchScrapeFiles)
		admin.POST("/files/rename/preview", handlers.FileManager.PreviewRename)
		admin.POST("/files/rename/execute", handlers.FileManager.ExecuteRename)
		admin.POST("/files/rename/ai", handlers.FileManager.AIGenerateRenames)
		admin.GET("/files/rename/templates", handlers.FileManager.GetRenameTemplates)
		admin.GET("/files/stats", handlers.FileManager.GetStats)
		admin.GET("/files/logs", handlers.FileManager.GetOperationLogs)

		// AI助手
		admin.POST("/assistant/chat", handlers.AIAssistant.Chat)
		admin.POST("/assistant/execute", handlers.AIAssistant.ExecuteAction)
		admin.POST("/assistant/undo/:opId", handlers.AIAssistant.UndoOperation)
		admin.GET("/assistant/session/:sessionId", handlers.AIAssistant.GetSession)
		admin.DELETE("/assistant/session/:sessionId", handlers.AIAssistant.DeleteSession)
		admin.GET("/assistant/history", handlers.AIAssistant.GetOperationHistory)
		admin.GET("/assistant/misclassification", handlers.AIAssistant.AnalyzeMisclassification)
		admin.POST("/assistant/reclassify", handlers.AIAssistant.ReclassifyFiles)

		// 智能通知系统
		admin.GET("/notification/config", handlers.Notification.GetConfig)
		admin.PUT("/notification/config", handlers.Notification.UpdateConfig)
		admin.POST("/notification/test", handlers.Notification.TestNotification)

		// 批量元数据编辑
		admin.POST("/batch/metadata/media", handlers.BatchMetadata.BatchUpdateMedia)
		admin.POST("/batch/metadata/series", handlers.BatchMetadata.BatchUpdateSeries)

		// 媒体库导入/导出
		admin.POST("/import/test", handlers.BatchMetadata.TestImportConnection)
		admin.POST("/import/libraries", handlers.BatchMetadata.FetchImportLibraries)
		admin.POST("/import/external", handlers.BatchMetadata.ImportFromExternal)
		admin.GET("/export/library", handlers.BatchMetadata.ExportLibrary)
		admin.POST("/import/data", handlers.BatchMetadata.ImportFromExportData)

		// ==================== EMBY 格式兼容导入 ====================
		admin.GET("/emby/detect", handlers.EmbyCompat.DetectEmbyFormat)
		admin.POST("/emby/import", handlers.EmbyCompat.ImportEmbyLibrary)
		admin.GET("/emby/info", handlers.EmbyCompat.GetEmbyCompatInfo)
		admin.GET("/emby/nfo/:mediaId", handlers.EmbyCompat.GenerateEmbyNFO)

		// ==================== V2: 多用户配置文件 ====================
		admin.GET("/profiles", handlers.UserProfile.ListProfiles)
		admin.POST("/profiles", handlers.UserProfile.CreateProfile)
		admin.GET("/profiles/:id", handlers.UserProfile.GetProfile)
		admin.PUT("/profiles/:id", handlers.UserProfile.UpdateProfile)
		admin.DELETE("/profiles/:id", handlers.UserProfile.DeleteProfile)
		admin.POST("/profiles/:id/switch", handlers.UserProfile.SwitchProfile)
		admin.GET("/profiles/:id/watch-logs", handlers.UserProfile.GetWatchLogs)
		admin.GET("/profiles/:id/usage", handlers.UserProfile.GetDailyUsage)
		admin.GET("/profiles/:id/stats", handlers.UserProfile.GetProfileStats)

		// ==================== V2: 离线下载 ====================
		admin.POST("/downloads", handlers.OfflineDownload.CreateDownload)
		admin.POST("/downloads/batch", handlers.OfflineDownload.BatchDownload)
		admin.GET("/downloads", handlers.OfflineDownload.ListDownloads)
		admin.GET("/downloads/queue", handlers.OfflineDownload.GetQueueInfo)
		admin.POST("/downloads/:id/cancel", handlers.OfflineDownload.CancelDownload)
		admin.POST("/downloads/:id/pause", handlers.OfflineDownload.PauseDownload)
		admin.POST("/downloads/:id/resume", handlers.OfflineDownload.ResumeDownload)
		admin.DELETE("/downloads/:id", handlers.OfflineDownload.DeleteDownload)

		// ==================== V2: ABR 自适应码率 ====================
		admin.GET("/abr/status", handlers.ABR.GetStatus)
		admin.GET("/abr/gpu", handlers.ABR.GetGPUInfo)
		admin.DELETE("/abr/cache", handlers.ABR.CleanCache)

		// ==================== V2: 插件系统 ====================
		admin.GET("/plugins", handlers.Plugin.ListPlugins)
		admin.GET("/plugins/:id", handlers.Plugin.GetPlugin)
		admin.POST("/plugins/:id/enable", handlers.Plugin.EnablePlugin)
		admin.POST("/plugins/:id/disable", handlers.Plugin.DisablePlugin)
		admin.DELETE("/plugins/:id", handlers.Plugin.UninstallPlugin)
		admin.PUT("/plugins/:id/config", handlers.Plugin.UpdatePluginConfig)
		admin.POST("/plugins/scan", handlers.Plugin.ScanPlugins)

		// ==================== V2: 音乐库管理 ====================
		admin.POST("/music/scan", handlers.Music.ScanLibrary)

		// ==================== V2: 图片库管理 ====================
		admin.POST("/photos/scan", handlers.Photo.ScanLibrary)

		// ==================== V2: 多服务器联邦架构 ====================
		admin.GET("/federation/nodes", handlers.Federation.ListNodes)
		admin.POST("/federation/nodes", handlers.Federation.RegisterNode)
		admin.DELETE("/federation/nodes/:id", handlers.Federation.RemoveNode)
		admin.POST("/federation/nodes/:id/sync", handlers.Federation.SyncNode)
		admin.GET("/federation/stats", handlers.Federation.GetStats)
		admin.GET("/federation/sync-tasks", handlers.Federation.GetSyncTasks)

		// ==================== P1: 批量移动媒体 ====================
		admin.POST("/media/batch-move", handlers.Library.BatchMoveMedia)

		// ==================== 重复媒体检测 ====================
		admin.GET("/duplicates", handlers.Library.DetectAllDuplicates)
		admin.GET("/libraries/:id/duplicates", handlers.Library.DetectDuplicates)
		admin.POST("/libraries/:id/mark-duplicates", handlers.Library.MarkDuplicates)

		// ==================== 视频预处理管理 ====================
		admin.POST("/preprocess/submit", handlers.Preprocess.SubmitMedia)
		admin.POST("/preprocess/batch", handlers.Preprocess.BatchSubmit)
		admin.POST("/preprocess/library/:id", handlers.Preprocess.SubmitLibrary)
		admin.GET("/preprocess/tasks", handlers.Preprocess.ListTasks)
		admin.GET("/preprocess/tasks/:id", handlers.Preprocess.GetTask)
		admin.POST("/preprocess/tasks/:id/pause", handlers.Preprocess.PauseTask)
		admin.POST("/preprocess/tasks/:id/resume", handlers.Preprocess.ResumeTask)
		admin.POST("/preprocess/tasks/:id/cancel", handlers.Preprocess.CancelTask)
		admin.POST("/preprocess/tasks/:id/retry", handlers.Preprocess.RetryTask)
		admin.DELETE("/preprocess/tasks/:id", handlers.Preprocess.DeleteTask)
		admin.GET("/preprocess/statistics", handlers.Preprocess.GetStatistics)
		admin.GET("/preprocess/system-load", handlers.Preprocess.GetSystemLoad)
		admin.POST("/preprocess/tasks/batch-delete", handlers.Preprocess.BatchDeleteTasks)
		admin.POST("/preprocess/tasks/batch-cancel", handlers.Preprocess.BatchCancelTasks)
		admin.POST("/preprocess/tasks/batch-retry", handlers.Preprocess.BatchRetryTasks)
		admin.DELETE("/preprocess/cache/:id", handlers.Preprocess.CleanCache)
		// 预处理产物磁盘占用统计 & 一键清理孤儿目录
		admin.GET("/preprocess/storage-usage", handlers.Preprocess.GetStorageUsage)
		admin.POST("/preprocess/clean-orphan", handlers.Preprocess.CleanOrphanCache)
		// cache/ 整盘分类占用统计（preprocess + transcode + thumbnails + ...）
		admin.GET("/cache/usage", handlers.Preprocess.GetCacheUsage)
		// 分类清理：手动清单个分类 / 一键清所有可清分类
		admin.POST("/cache/clean", handlers.Preprocess.CleanCacheCategory)
		admin.POST("/cache/clean-all", handlers.Preprocess.CleanAllCache)
		// 自定义筛选预处理：先预览，再批量提交
		admin.POST("/preprocess/filter-preview", handlers.Preprocess.PreviewByFilter)
		admin.POST("/preprocess/submit-by-filter", handlers.Preprocess.SubmitByFilter)
		// 候选影视列表（供用户手动勾选预处理）
		admin.GET("/preprocess/candidates", handlers.Preprocess.ListCandidateMedia)

		// ==================== 字幕预处理管理 ====================
		admin.POST("/subtitle-preprocess/submit", handlers.SubtitlePreprocess.SubmitMedia)
		admin.POST("/subtitle-preprocess/batch", handlers.SubtitlePreprocess.BatchSubmit)
		admin.POST("/subtitle-preprocess/library/:id", handlers.SubtitlePreprocess.SubmitLibrary)
		admin.GET("/subtitle-preprocess/tasks", handlers.SubtitlePreprocess.ListTasks)
		admin.GET("/subtitle-preprocess/tasks/:id", handlers.SubtitlePreprocess.GetTask)
		admin.POST("/subtitle-preprocess/tasks/:id/cancel", handlers.SubtitlePreprocess.CancelTask)
		admin.POST("/subtitle-preprocess/tasks/:id/retry", handlers.SubtitlePreprocess.RetryTask)
		admin.DELETE("/subtitle-preprocess/tasks/:id", handlers.SubtitlePreprocess.DeleteTask)
		admin.GET("/subtitle-preprocess/statistics", handlers.SubtitlePreprocess.GetStatistics)
		admin.POST("/subtitle-preprocess/tasks/batch-delete", handlers.SubtitlePreprocess.BatchDeleteTasks)
		admin.POST("/subtitle-preprocess/tasks/batch-cancel", handlers.SubtitlePreprocess.BatchCancelTasks)
		admin.POST("/subtitle-preprocess/tasks/batch-retry", handlers.SubtitlePreprocess.BatchRetryTasks)
		admin.POST("/subtitle-preprocess/retry-all-failed", handlers.SubtitlePreprocess.RetryAllFailed)
		admin.DELETE("/subtitle-preprocess/tasks/by-status/:status", handlers.SubtitlePreprocess.DeleteByStatus)
		admin.GET("/subtitle-preprocess/asr-health", handlers.SubtitlePreprocess.CheckASRHealth)

		// ==================== 电影系列合集管理 ====================
		admin.POST("/collections", handlers.Collection.CreateCollection)
		admin.POST("/collections/auto-match", handlers.Collection.AutoMatch)             // auto-match 必须在 :id 之前注册
		admin.POST("/collections/rematch", handlers.Collection.Rematch)                  // 重新匹配（清除自动匹配后重跑）
		admin.POST("/collections/merge-duplicates", handlers.Collection.MergeDuplicates) // 合并同名重复合集
		admin.POST("/collections/cleanup-empty", handlers.Collection.CleanupEmpty)       // 清理空壳合集
		admin.GET("/collections/duplicate-stats", handlers.Collection.DuplicateStats)    // 重复合集统计
		admin.PUT("/collections/:id", handlers.Collection.UpdateCollection)
		admin.DELETE("/collections/:id", handlers.Collection.DeleteCollection)
		admin.POST("/collections/:id/media", handlers.Collection.AddMedia)
		admin.DELETE("/collections/:id/media/:mediaId", handlers.Collection.RemoveMedia)
	}

	// ==================== V2: 联邦 API（供其他节点调用） ====================
	federation := r.Group("/api/federation")
	{
		federation.GET("/health", handlers.Federation.Health)
		federation.GET("/media", handlers.Federation.MediaList)
	}

	// ==================== Emby / Infuse 兼容层 ====================
	// 独立挂载到 /emby/* 与根路径的 Emby 标准路径（/System /Users /Items /Videos 等）。
	// 复用现有的 AuthService / StreamService / Repositories，不做侵入式改动。
	embyHandler := embyh.NewHandler(cfg, sugar, services.Auth, services.Stream, repos)
	embyh.RegisterRoutes(r, embyHandler, cfg.Secrets.JWTSecret)
	sugar.Info("Emby 兼容层已启用：/emby/* 与根路径 Emby 端点（供 Infuse 等客户端使用）")

	// 预热 Emby ID 映射（启动时注册所有 Library/Media/Series 的 ID 映射）
	// 避免客户端拿旧缓存 ID 请求时 resolve 失败
	go func() {
		sugar.Info("开始预热 Emby ID 映射...")
		libraries, err := repos.Library.List()
		if err != nil {
			sugar.Warnf("预热 Emby Library ID 失败: %v", err)
		}
		// 使用分页查询获取所有 Media（每页 1000 条）
		var allMedia []model.Media
		page := 1
		for {
			media, _, err := repos.Media.List(page, 1000, "")
			if err != nil {
				sugar.Warnf("预热 Emby Media ID 失败: %v", err)
				break
			}
			if len(media) == 0 {
				break
			}
			allMedia = append(allMedia, media...)
			page++
		}
		// 使用分页查询获取所有 Series（如果有的话）
		// Series 暂时跳过，因为没有通用的 List 方法

		libIDs := make([]string, len(libraries))
		for i, lib := range libraries {
			libIDs[i] = lib.ID
		}
		mediaIDs := make([]string, len(allMedia))
		for i, m := range allMedia {
			mediaIDs[i] = m.ID
		}

		embyHandler.IDMapper().WarmupAll(libIDs, mediaIDs, nil)
		sugar.Infof("Emby ID 映射预热完成: Library=%d, Media=%d",
			len(libIDs), len(mediaIDs))
	}()

	// ==================== UDP 7359 服务器自动发现 ====================
	// 让同网段的移动端 Emby/Jellyfin 客户端在"添加服务器"时自动发现本机，
	// 省去用户手动输入 IP 的步骤。启动失败不影响主服务（常见于端口被占或防火墙）。
	var discovery *embyh.DiscoveryService
	if cfg.Emby.EnableAutoDiscovery {
		discovery = embyh.NewDiscoveryService(
			cfg.Emby.AutoDiscoveryPort,
			embyHandler.ServerID(),
			cfg.Emby.ServerName,
			cfg.App.Port,
			sugar,
		)
		if err := discovery.Start(); err != nil {
			sugar.Warnf("Emby 自动发现启动失败（可忽略）: %v", err)
			discovery = nil
		}
	}

	// ==================== mDNS 服务发现广播 ====================
	// 让安卓 NowenVideo 客户端通过 mDNS/DNS-SD 自动发现本机服务器，
	// 服务类型: _nowen-video._tcp，TXT 记录携带版本号和服务器名称。
	mdnsService := service.NewMdnsService(cfg.Emby.ServerName, cfg.App.Port, "0.1.0", sugar)
	if err := mdnsService.Start(); err != nil {
		sugar.Warnf("mDNS 服务发现启动失败（可忽略）: %v", err)
	}

	// 静态文件（前端构建产物）
	r.Static("/assets", cfg.App.WebDir+"/assets")
	r.NoRoute(handler.SPAFallback(cfg.App.WebDir))

	addr := fmt.Sprintf(":%d", cfg.App.Port)
	sugar.Infof("nowen-video 启动于 %s", addr)

	// 使用 http.Server 实现优雅关闭
	srv := &http.Server{
		Addr:    addr,
		Handler: r,
	}

	// 在 goroutine 中启动服务器
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			sugar.Fatalf("服务器启动失败: %v", err)
		}
	}()

	// 等待中断信号以优雅关闭
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	signal.Stop(quit)
	sugar.Info("正在关闭服务器...")

	// 停止 UDP 服务发现
	if discovery != nil {
		discovery.Stop()
	}

	// 停止 mDNS 服务发现
	mdnsService.Stop()

	// 先停止接收新请求，避免转码队列关闭期间仍有新任务提交。
	httpCtx, httpCancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := srv.Shutdown(httpCtx); err != nil {
		sugar.Warnf("HTTP 服务优雅关闭超时: %v", err)
	}
	httpCancel()

	// Runtime playback is ephemeral. Full and Lite now use the same ordering:
	// stop HTTP, cancel playback FFmpeg, drain readers, remove temporary files,
	// then fence or requeue durable background transcode Jobs.
	playbackCtx, playbackCancel := context.WithTimeout(context.Background(), 15*time.Second)
	if err := playbackRuntime.Shutdown(playbackCtx); err != nil {
		sugar.Warnf("播放会话清理超时: %v", err)
	}
	playbackCancel()

	// Full 与 Lite 使用同一套持久队列关闭协议：已 Claim 的任务最多等待
	// 30 秒，超时后先原子释放本机 Lease 回 queued，再取消旧 Context。
	transcodeCtx, transcodeCancel := context.WithTimeout(context.Background(), 30*time.Second)
	if services != nil && services.ArtifactMaintenance != nil {
		if err := services.ArtifactMaintenance.Shutdown(transcodeCtx); err != nil {
			sugar.Warnf("转码服务关闭超时，未完成任务已重新排队: %v", err)
		}
	}
	transcodeCancel()

	// 停止扫描后处理 worker（避免正在 AI 识别 / DB 写入时被中断造成数据不一致）
	if services != nil && services.ScanPostProcess != nil {
		services.ScanPostProcess.Stop()
	}

	// 停止 Python 番号刮削微服务子进程
	pythonLauncher.Stop()

	if services != nil && services.ErrorLog != nil {
		services.ErrorLog.Close()
	}

	sugar.Info("服务器已优雅关闭")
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
			ipv4 := ip.To4()
			if ipv4 == nil {
				continue
			}
			ips = append(ips, ipv4.String())
		}
	}
	return ips
}
