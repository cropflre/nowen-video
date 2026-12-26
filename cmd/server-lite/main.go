package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/handler"
	embyh "github.com/nowen-video/nowen-video/internal/handler/emby"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"github.com/nowen-video/nowen-video/internal/service"
	"github.com/nowen-video/nowen-video/internal/version"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func main() {
	// `server-lite mcp`：以 stdio 启动 MCP server，不走 HTTP 启动路径。
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		runMCPCommand()
		return
	}
	appVer := version.Current()
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}
	if err := applyRuntimePortOverride(cfg); err != nil {
		log.Fatalf("应用运行端口失败: %v", err)
	}
	desktopRuntime := isDesktopRuntime()

	logger, attachZapErrorLog := buildZapLogger(cfg)
	defer logger.Sync()
	sugar := logger.Sugar()

	db, attachGormErrorLog := openDatabase(cfg, sugar)
	if err := model.AutoMigrateLite(db, cfg.AI.Enabled); err != nil {
		sugar.Fatalf("数据库迁移失败: %v", err)
	}

	repos := repository.NewRepositories(db)
	services := service.NewLiteServices(repos, cfg, sugar)
	attachZapErrorLog(services.ErrorLog)
	attachGormErrorLog(services.ErrorLog)
	playbackSessions, err := service.NewPlaybackSessionServiceWithExecution(
		repos.Media,
		services.MediaExecution,
		cfg,
		sugar,
	)
	if err != nil {
		sugar.Fatalf("初始化临时播放会话服务失败: %v", err)
	}
	handlers := handler.NewLiteHandlers(services, repos, cfg, sugar)

	if err := services.User.EnsureAdminExists(); err != nil {
		sugar.Warnf("创建默认管理员失败: %v", err)
	}
	services.Library.CleanOrphanedData()

	router := buildRouter(cfg, services, playbackSessions, handlers, repos, appVer, sugar)
	mdnsService := service.NewMdnsService(cfg.Emby.ServerName, cfg.App.Port, appVer, sugar)
	if !desktopRuntime {
		if err := mdnsService.Start(); err != nil {
			sugar.Warnf("mDNS 服务发现启动失败（可忽略）: %v", err)
		}
	} else {
		sugar.Info("Desktop Runtime 已禁用 mDNS 服务发现")
	}

	// ==================== UDP 7359 Emby 自动发现 ====================
	// Hills / Yamby 等 Emby 客户端在"添加服务器"时会向 255.255.255.255:7359
	// 广播探测包。mDNS 广播的服务类型是私有的 _nowen-video._tcp，Emby 客户端
	// 识别不了，因此必须额外启动标准 UDP 发现，否则只能手动输入 IP。
	// 启动失败不影响主服务（常见于端口被占用或防火墙拦截）。
	var embyDiscovery *embyh.DiscoveryService
	if !desktopRuntime && cfg.Emby.EnableCompat && cfg.Emby.EnableAutoDiscovery {
		embyDiscovery = embyh.NewDiscoveryService(
			cfg.Emby.AutoDiscoveryPort,
			embyh.DeriveServerID(cfg),
			cfg.Emby.ServerName,
			cfg.App.Port,
			sugar,
		)
		if err := embyDiscovery.Start(); err != nil {
			sugar.Warnf("Emby UDP 自动发现启动失败（可忽略）: %v", err)
			embyDiscovery = nil
		}
	}

	addr := fmt.Sprintf(":%d", cfg.App.Port)
	if desktopRuntime {
		addr = fmt.Sprintf("127.0.0.1:%d", cfg.App.Port)
	}
	srv := &http.Server{Addr: addr, Handler: router}
	go func() {
		sugar.Infof("nowen-video 启动于 %s", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			sugar.Errorf("服务器异常退出: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	signal.Stop(quit)
	sugar.Info("正在关闭 nowen-video...")
	if embyDiscovery != nil {
		embyDiscovery.Stop()
	}
	if !desktopRuntime {
		mdnsService.Stop()
	}

	// Stop accepting new API requests first, so no new playback session can
	// race with shutdown. Persistent Runtime submissions are permanently retired.
	httpCtx, httpCancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := srv.Shutdown(httpCtx); err != nil {
		sugar.Warnf("HTTP 服务优雅关闭超时: %v", err)
	}
	httpCancel()

	// Runtime playback is ephemeral and must never be requeued or recovered.
	// Cancel its FFmpeg processes, drain active segment readers, and delete all
	// temporary generation directories before stopping migration maintenance.
	playbackCtx, playbackCancel := context.WithTimeout(context.Background(), 15*time.Second)
	if err := playbackSessions.Shutdown(playbackCtx); err != nil {
		sugar.Warnf("播放会话清理超时: %v", err)
	}
	playbackCancel()

	// ArtifactMaintenanceService owns migration and cleanup only.
	// Its queue cannot Claim Jobs; Shutdown only stops retirement/cleanup loops.
	transcodeCtx, transcodeCancel := context.WithTimeout(context.Background(), 30*time.Second)
	if services.ArtifactMaintenance != nil {
		if err := services.ArtifactMaintenance.Shutdown(transcodeCtx); err != nil {
			sugar.Warnf("转码迁移维护服务关闭超时: %v", err)
		}
	}
	transcodeCancel()

	if services.JavQueue != nil {
		services.JavQueue.Stop()
	}
	if services.ErrorLog != nil {
		services.ErrorLog.Close()
	}

	sugar.Info("nowen-video 已优雅关闭")
}

func isDesktopRuntime() bool {
	return strings.TrimSpace(os.Getenv("NOWEN_DESKTOP_RUNTIME")) == "1"
}

// applyRuntimePortOverride restores the documented precedence for development
// launchers. Fragment files are currently merged through viper.Set, which can
// otherwise mask NOWEN_APP_PORT with config/app.yaml's static port.
func applyRuntimePortOverride(cfg *config.Config) error {
	if cfg == nil {
		return fmt.Errorf("配置不能为空")
	}

	source := "NOWEN_APP_PORT"
	raw := strings.TrimSpace(os.Getenv(source))
	if raw == "" {
		source = "SERVER_PORT"
		raw = strings.TrimSpace(os.Getenv(source))
	}
	if raw == "" {
		return nil
	}

	port, err := strconv.Atoi(raw)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("%s 必须是 1-65535 之间的整数，当前值: %q", source, raw)
	}
	cfg.App.Port = port
	return nil
}

func buildZapLogger(cfg *config.Config) (*zap.Logger, func(*service.ErrorLogService)) {
	var zapCfg zap.Config
	if cfg != nil && cfg.App.Debug {
		zapCfg = zap.NewDevelopmentConfig()
	} else {
		zapCfg = zap.NewProductionConfig()
	}
	if cfg != nil {
		if lvl, err := zapcore.ParseLevel(strings.TrimSpace(cfg.Logging.Level)); err == nil {
			zapCfg.Level = zap.NewAtomicLevelAt(lvl)
		}
	}
	var attach func(*service.ErrorLogService)
	logger, err := zapCfg.Build(zap.WrapCore(func(core zapcore.Core) zapcore.Core {
		wrapped, attachFn := service.NewErrorLogZapCore(core)
		attach = attachFn
		return wrapped
	}))
	if err != nil {
		fallback, _ := zap.NewProduction()
		return fallback, func(*service.ErrorLogService) {}
	}
	if attach == nil {
		attach = func(*service.ErrorLogService) {}
	}
	return logger, attach
}

func resolveGormLogLevel(level string) gormlogger.LogLevel {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "error", "dpanic", "panic", "fatal":
		return gormlogger.Error
	case "silent", "off":
		return gormlogger.Silent
	default:
		return gormlogger.Warn
	}
}

func openDatabase(cfg *config.Config, logger *zap.SugaredLogger) (*gorm.DB, func(*service.ErrorLogService)) {
	baseGormLog := gormlogger.New(log.Default(), gormlogger.Config{
		SlowThreshold:             200 * time.Millisecond,
		LogLevel:                  resolveGormLogLevel(cfg.Logging.Level),
		IgnoreRecordNotFoundError: true,
		Colorful:                  false,
	})
	gormLog, attachGormErrorLog := service.NewGormErrorLogger(baseGormLog)
	db, err := gorm.Open(sqlite.Open(cfg.GetDBDSN()), &gorm.Config{Logger: gormLog})
	if err != nil {
		logger.Fatalf("连接数据库失败: %v", err)
	}
	if sqlDB, dbErr := db.DB(); dbErr == nil {
		sqlDB.SetMaxOpenConns(1)
		sqlDB.SetMaxIdleConns(1)
		sqlDB.SetConnMaxLifetime(0)
	}
	if err := db.Exec("PRAGMA journal_mode=WAL").Error; err != nil {
		logger.Warnf("设置 WAL 失败: %v", err)
	}
	if cfg.Database.BusyTimeout > 0 {
		if err := db.Exec(fmt.Sprintf("PRAGMA busy_timeout=%d", cfg.Database.BusyTimeout)).Error; err != nil {
			logger.Warnf("设置 busy_timeout 失败: %v", err)
		}
	}
	if err := db.Exec("PRAGMA synchronous=NORMAL").Error; err != nil {
		logger.Warnf("设置 synchronous=NORMAL 失败: %v", err)
	}
	return db, attachGormErrorLog
}
