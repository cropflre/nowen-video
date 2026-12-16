package handler

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"github.com/nowen-video/nowen-video/internal/service"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// JavHandler 正式版 AV / JAV 番号刮削管理与作品浏览处理器
type JavHandler struct {
	db          *gorm.DB
	cfg         *config.Config
	scraper     *service.AdultScraperService
	commit      *service.JavCommitService
	queue       *service.JavQueueService
	assets      *service.JavAssetService
	catalog     *service.JavCatalogService
	proxy       *service.AdultProxyManager
	cache       *service.AdultMetadataCache
	danmaku     *service.DanmakuService
	settingRepo *repository.SystemSettingRepo
	logger      *zap.SugaredLogger

	// 短期单次扩展回填令牌
	tokenMu sync.Mutex
	tokens  map[string]*browserImportToken

	// AI / 免费翻译批量任务状态
	translateMu sync.Mutex
	titleJob    *javTranslateJobState
	seriesJob   *javTranslateJobState
}

type browserImportToken struct {
	Token     string
	AdminID   string
	MediaID   string
	LibraryID string
	ExpiresAt time.Time
	Used      bool
}

func NewJavHandler(
	db *gorm.DB,
	cfg *config.Config,
	scraper *service.AdultScraperService,
	commit *service.JavCommitService,
	queue *service.JavQueueService,
	assets *service.JavAssetService,
	catalog *service.JavCatalogService,
	proxy *service.AdultProxyManager,
	cache *service.AdultMetadataCache,
	logger *zap.SugaredLogger,
) *JavHandler {
	return &JavHandler{
		db:      db,
		cfg:     cfg,
		scraper: scraper,
		commit:  commit,
		queue:   queue,
		assets:  assets,
		catalog: catalog,
		proxy:   proxy,
		cache:   cache,
		logger:  logger,
		tokens:  make(map[string]*browserImportToken),
	}
}

// SetDanmakuService 注入弹幕服务，用于浏览器扩展回填时同步将短评写入本地弹幕（自动过滤磁力链接）。
func (h *JavHandler) SetDanmakuService(svc *service.DanmakuService) {
	if h != nil {
		h.danmaku = svc
	}
}

// SetSettingRepo 注入系统设置仓储，用于持久化 JAV 标题/系列翻译开关与引擎模式。
func (h *JavHandler) SetSettingRepo(repo *repository.SystemSettingRepo) {
	if h != nil {
		h.settingRepo = repo
		// 启动时按当前开关同步已译中文标题到 media.title，确保「全部内容 / 首页 / 找片」立即一致
		prefs := h.loadTranslatePrefs()
		h.syncAllWorksTitlesToMedia(prefs.TitleEnabled)
	}
}

// ==================== 1. 配置读写（脱敏返回，空值保留，明确标记清除，失败回滚） ====================

func (h *JavHandler) GetConfig(c *gin.Context) {
	ac := h.cfg.AdultScraper
	c.JSON(http.StatusOK, gin.H{
		"data": gin.H{
			"enabled":                ac.Enabled,
			"enable_javbus":          ac.EnableJavBus,
			"javbus_url":             ac.JavBusURL,
			"enable_javdb":           ac.EnableJavDB,
			"javdb_url":              ac.JavDBURL,
			"enable_fanza":           ac.EnableFanza,
			"fanza_url":              ac.FanzaURL,
			"enable_mgstage":         ac.EnableMGStage,
			"mgstage_url":            ac.MGStageURL,
			"enable_fc2hub":          ac.EnableFC2Hub,
			"fc2hub_url":             ac.FC2HubURL,
			"enable_jav321":          ac.EnableJav321,
			"jav321_url":             ac.Jav321URL,
			"enable_freejavbt":       ac.EnableFreejavbt,
			"freejavbt_url":          ac.FreejavbtURL,
			"enable_aggregated_mode": ac.EnableAggregatedMode,
			"enable_poster_crop":     ac.EnablePosterCrop,
			"download_extra_fanart":  ac.DownloadExtraFanart,
			"max_extra_fanart":       ac.MaxExtraFanart,
			"download_actor_photo":   ac.DownloadActorPhoto,
			"fetch_trailer":          ac.FetchTrailer,
			"enable_translate":       ac.EnableTranslate,
			"translate_provider":     ac.TranslateProvider,
			"translate_endpoint":     ac.TranslateEndpoint,
			"translate_target_lang":  ac.TranslateTargetLang,
			"translate_api_key_set":  strings.TrimSpace(ac.TranslateAPIKey) != "",
			"translate_secret_set":   strings.TrimSpace(ac.TranslateAPISecret) != "",
			"python_service_url":     ac.PythonServiceURL,
			"python_api_key_set":     strings.TrimSpace(ac.PythonServiceAPIKey) != "",
			"auto_start_python":      ac.AutoStartPython,
			"min_request_interval":   ac.MinRequestInterval,
			"max_request_interval":   ac.MaxRequestInterval,
			"write_sidecar_files":    ac.WriteSidecarFiles,
			"proxy_url":              ac.ProxyURL,
			"concurrency":            ac.Concurrency,
			"request_timeout":        ac.RequestTimeout,
			"max_retries":            ac.MaxRetries,
			"field_priority":         ac.FieldPriority,
			"scheduler_enabled":      ac.SchedulerEnabled,
			"scheduler_hour":         ac.SchedulerHour,
			"scheduler_minute":       ac.SchedulerMinute,
			"scheduler_library_ids":  ac.SchedulerLibraryIDs,
			"cookie_javbus_set":      strings.TrimSpace(ac.CookieJavBus) != "",
			"cookie_javdb_set":       strings.TrimSpace(ac.CookieJavDB) != "",
			"cookie_fanza_set":       strings.TrimSpace(ac.CookieFanza) != "",
			"cookie_mgstage_set":     strings.TrimSpace(ac.CookieMGStage) != "",
			"cookie_fc2hub_set":      strings.TrimSpace(ac.CookieFC2Hub) != "",
			"cookie_jav321_set":      strings.TrimSpace(ac.CookieJav321) != "",
			"cookie_freejavbt_set":   strings.TrimSpace(ac.CookieFreejavbt) != "",
			"sources":                h.scraper.ListSourceDescriptors(),
		},
	})
}

type updateJavConfigRequest struct {
	Enabled              *bool               `json:"enabled"`
	EnableJavBus         *bool               `json:"enable_javbus"`
	JavBusURL            *string             `json:"javbus_url"`
	EnableJavDB          *bool               `json:"enable_javdb"`
	JavDBURL             *string             `json:"javdb_url"`
	EnableFanza          *bool               `json:"enable_fanza"`
	FanzaURL             *string             `json:"fanza_url"`
	EnableMGStage        *bool               `json:"enable_mgstage"`
	MGStageURL           *string             `json:"mgstage_url"`
	EnableFC2Hub         *bool               `json:"enable_fc2hub"`
	FC2HubURL            *string             `json:"fc2hub_url"`
	EnableJav321         *bool               `json:"enable_jav321"`
	Jav321URL            *string             `json:"jav321_url"`
	EnableFreejavbt      *bool               `json:"enable_freejavbt"`
	FreejavbtURL         *string             `json:"freejavbt_url"`
	EnableAggregatedMode *bool               `json:"enable_aggregated_mode"`
	EnablePosterCrop     *bool               `json:"enable_poster_crop"`
	DownloadExtraFanart  *bool               `json:"download_extra_fanart"`
	MaxExtraFanart       *int                `json:"max_extra_fanart"`
	DownloadActorPhoto   *bool               `json:"download_actor_photo"`
	FetchTrailer         *bool               `json:"fetch_trailer"`
	EnableTranslate      *bool               `json:"enable_translate"`
	TranslateProvider    *string             `json:"translate_provider"`
	TranslateEndpoint    *string             `json:"translate_endpoint"`
	TranslateAPIKey      *string             `json:"translate_api_key"`
	ClearTranslateAPIKey bool                `json:"clear_translate_api_key"`
	TranslateAPISecret   *string             `json:"translate_api_secret"`
	ClearTranslateSecret bool                `json:"clear_translate_api_secret"`
	TranslateTargetLang  *string             `json:"translate_target_lang"`
	PythonServiceURL     *string             `json:"python_service_url"`
	PythonServiceAPIKey  *string             `json:"python_service_api_key"`
	ClearPythonAPIKey    bool                `json:"clear_python_api_key"`
	AutoStartPython      *bool               `json:"auto_start_python"`
	MinRequestInterval   *int                `json:"min_request_interval"`
	MaxRequestInterval   *int                `json:"max_request_interval"`
	WriteSidecarFiles    *bool               `json:"write_sidecar_files"`
	ProxyURL             *string             `json:"proxy_url"`
	Concurrency          *int                `json:"concurrency"`
	RequestTimeout       *int                `json:"request_timeout"`
	MaxRetries           *int                `json:"max_retries"`
	FieldPriority        map[string][]string `json:"field_priority"`
	CookieJavBus         *string             `json:"cookie_javbus"`
	ClearCookieJavBus    bool                `json:"clear_cookie_javbus"`
	CookieJavDB          *string             `json:"cookie_javdb"`
	ClearCookieJavDB     bool                `json:"clear_cookie_javdb"`
	CookieFanza          *string             `json:"cookie_fanza"`
	ClearCookieFanza     bool                `json:"clear_cookie_fanza"`
	CookieMGStage        *string             `json:"cookie_mgstage"`
	ClearCookieMGStage   bool                `json:"clear_cookie_mgstage"`
	CookieFC2Hub         *string             `json:"cookie_fc2hub"`
	ClearCookieFC2Hub    bool                `json:"clear_cookie_fc2hub"`
	CookieJav321         *string             `json:"cookie_jav321"`
	ClearCookieJav321    bool                `json:"clear_cookie_jav321"`
	CookieFreejavbt      *string             `json:"cookie_freejavbt"`
	ClearCookieFreejavbt bool                `json:"clear_cookie_freejavbt"`
}

func (h *JavHandler) UpdateConfig(c *gin.Context) {
	var req updateJavConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "配置参数格式无效: " + err.Error()})
		return
	}

	// 保存旧快照以便写盘失败时回滚
	prev := h.cfg.AdultScraper
	wasEnabled := prev.Enabled
	ac := &h.cfg.AdultScraper

	if req.Enabled != nil {
		ac.Enabled = *req.Enabled
	}
	if req.EnableJavBus != nil {
		ac.EnableJavBus = *req.EnableJavBus
	}
	if req.JavBusURL != nil {
		ac.JavBusURL = strings.TrimSpace(*req.JavBusURL)
	}
	if req.EnableJavDB != nil {
		ac.EnableJavDB = *req.EnableJavDB
	}
	if req.JavDBURL != nil {
		ac.JavDBURL = strings.TrimSpace(*req.JavDBURL)
	}
	if req.EnableFanza != nil {
		ac.EnableFanza = *req.EnableFanza
	}
	if req.FanzaURL != nil {
		ac.FanzaURL = strings.TrimSpace(*req.FanzaURL)
	}
	if req.EnableMGStage != nil {
		ac.EnableMGStage = *req.EnableMGStage
	}
	if req.MGStageURL != nil {
		ac.MGStageURL = strings.TrimSpace(*req.MGStageURL)
	}
	if req.EnableFC2Hub != nil {
		ac.EnableFC2Hub = *req.EnableFC2Hub
	}
	if req.FC2HubURL != nil {
		ac.FC2HubURL = strings.TrimSpace(*req.FC2HubURL)
	}
	if req.EnableJav321 != nil {
		ac.EnableJav321 = *req.EnableJav321
	}
	if req.Jav321URL != nil {
		ac.Jav321URL = strings.TrimSpace(*req.Jav321URL)
	}
	if req.EnableFreejavbt != nil {
		ac.EnableFreejavbt = *req.EnableFreejavbt
	}
	if req.FreejavbtURL != nil {
		ac.FreejavbtURL = strings.TrimSpace(*req.FreejavbtURL)
	}
	if req.EnableAggregatedMode != nil {
		ac.EnableAggregatedMode = *req.EnableAggregatedMode
	}
	if req.EnablePosterCrop != nil {
		ac.EnablePosterCrop = *req.EnablePosterCrop
	}
	if req.DownloadExtraFanart != nil {
		ac.DownloadExtraFanart = *req.DownloadExtraFanart
	}
	if req.MaxExtraFanart != nil && *req.MaxExtraFanart >= 0 && *req.MaxExtraFanart <= 30 {
		ac.MaxExtraFanart = *req.MaxExtraFanart
	}
	if req.DownloadActorPhoto != nil {
		ac.DownloadActorPhoto = *req.DownloadActorPhoto
	}
	if req.FetchTrailer != nil {
		ac.FetchTrailer = *req.FetchTrailer
	}
	if req.EnableTranslate != nil {
		ac.EnableTranslate = *req.EnableTranslate
	}
	if req.TranslateProvider != nil {
		ac.TranslateProvider = strings.TrimSpace(*req.TranslateProvider)
	}
	if req.TranslateEndpoint != nil {
		ac.TranslateEndpoint = strings.TrimSpace(*req.TranslateEndpoint)
	}
	if req.TranslateTargetLang != nil {
		ac.TranslateTargetLang = strings.TrimSpace(*req.TranslateTargetLang)
	}
	if req.PythonServiceURL != nil {
		ac.PythonServiceURL = strings.TrimSpace(*req.PythonServiceURL)
	}
	if req.AutoStartPython != nil {
		ac.AutoStartPython = *req.AutoStartPython
	}
	if req.MinRequestInterval != nil && *req.MinRequestInterval >= 0 {
		ac.MinRequestInterval = *req.MinRequestInterval
	}
	if req.MaxRequestInterval != nil && *req.MaxRequestInterval >= ac.MinRequestInterval {
		ac.MaxRequestInterval = *req.MaxRequestInterval
	}
	if req.WriteSidecarFiles != nil {
		ac.WriteSidecarFiles = *req.WriteSidecarFiles
	}
	if req.ProxyURL != nil {
		ac.ProxyURL = strings.TrimSpace(*req.ProxyURL)
	}
	if req.Concurrency != nil && *req.Concurrency >= 1 && *req.Concurrency <= 4 {
		ac.Concurrency = *req.Concurrency
	}
	if req.RequestTimeout != nil && *req.RequestTimeout >= 3 && *req.RequestTimeout <= 60 {
		ac.RequestTimeout = *req.RequestTimeout
	}
	if req.MaxRetries != nil && *req.MaxRetries >= 0 && *req.MaxRetries <= 3 {
		ac.MaxRetries = *req.MaxRetries
	}
	if req.FieldPriority != nil {
		ac.FieldPriority = req.FieldPriority
	}

	// 凭据更新：空值保留旧值，仅非空覆写或显式 clear 清除
	applySecret := func(dst *string, val *string, clear bool) {
		if clear {
			*dst = ""
			return
		}
		if val != nil && strings.TrimSpace(*val) != "" {
			*dst = strings.TrimSpace(*val)
		}
	}
	applySecret(&ac.TranslateAPIKey, req.TranslateAPIKey, req.ClearTranslateAPIKey)
	applySecret(&ac.TranslateAPISecret, req.TranslateAPISecret, req.ClearTranslateSecret)
	applySecret(&ac.PythonServiceAPIKey, req.PythonServiceAPIKey, req.ClearPythonAPIKey)
	applySecret(&ac.CookieJavBus, req.CookieJavBus, req.ClearCookieJavBus)
	applySecret(&ac.CookieJavDB, req.CookieJavDB, req.ClearCookieJavDB)
	applySecret(&ac.CookieFanza, req.CookieFanza, req.ClearCookieFanza)
	applySecret(&ac.CookieMGStage, req.CookieMGStage, req.ClearCookieMGStage)
	applySecret(&ac.CookieFC2Hub, req.CookieFC2Hub, req.ClearCookieFC2Hub)
	applySecret(&ac.CookieJav321, req.CookieJav321, req.ClearCookieJav321)
	applySecret(&ac.CookieFreejavbt, req.CookieFreejavbt, req.ClearCookieFreejavbt)

	if err := h.cfg.SaveAdultScraperConfig(); err != nil {
		// 写盘失败回滚内存状态
		h.cfg.AdultScraper = prev
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存配置失败（已回滚）: " + err.Error()})
		return
	}

	// 若关闭了全局开关，立即停止待联网任务
	if wasEnabled && !ac.Enabled && h.queue != nil {
		h.queue.OnGlobalDisable()
	}

	h.GetConfig(c)
}

// ==================== 2. 数据源能力、单源测试、解析与目录试识别 ====================

func (h *JavHandler) ListSources(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"data": h.scraper.ListSourceDescriptors()})
}

func (h *JavHandler) TestSource(c *gin.Context) {
	var req struct {
		Source string `json:"source"`
		Code   string `json:"code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		req.Source = c.Query("source")
		req.Code = c.Query("code")
	}
	if strings.TrimSpace(req.Source) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请指定数据源 source"})
		return
	}
	res := h.scraper.TestSource(c.Request.Context(), req.Source, req.Code)
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func (h *JavHandler) ParseCode(c *gin.Context) {
	input := c.Query("input")
	siblingCount := 1
	if c.Request.Method == http.MethodPost {
		var req struct {
			Input             string `json:"input"`
			SiblingVideoCount int    `json:"sibling_video_count"`
		}
		if err := c.ShouldBindJSON(&req); err == nil {
			input = req.Input
			if req.SiblingVideoCount > 0 {
				siblingCount = req.SiblingVideoCount
			}
		}
	}
	res := service.ParseCodeDetailed(input, service.JavParseOptions{SiblingVideoCount: siblingCount})
	c.JSON(http.StatusOK, gin.H{
		"data": res,
		// 兼容旧前端读取字段
		"code":      res.CanonicalCode,
		"code_type": res.CodeType,
		"is_adult":  res.AutoBindable,
	})
}

func (h *JavHandler) DryParseDirectory(c *gin.Context) {
	var req struct {
		Paths []string `json:"paths"`
		Path  string   `json:"path"`
		Limit int      `json:"limit"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数无效"})
		return
	}
	paths := req.Paths
	if len(paths) == 0 && strings.TrimSpace(req.Path) != "" {
		paths = []string{strings.TrimSpace(req.Path)}
	}
	if len(paths) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供待试识别的目录路径"})
		return
	}
	entries, err := h.commit.DryParseDirectory(paths, req.Limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	summary := map[string]int{"recognized": 0, "needs_review": 0, "unrecognized": 0}
	for _, e := range entries {
		if e.Parse != nil {
			summary[e.Parse.Status]++
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": entries, "total": len(entries), "summary": summary})
}

func (h *JavHandler) ScrapeByCode(c *gin.Context) {
	var req struct {
		Code        string `json:"code" binding:"required"`
		BypassCache bool   `json:"bypass_cache"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供番号 code"})
		return
	}
	meta, err := h.scraper.ScrapeByCodeCtx(c.Request.Context(), req.Code, req.BypassCache)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"error":      err.Error(),
			"error_code": service.ClassifyJavError(err),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": meta})
}

func (h *JavHandler) ScrapeAggregated(c *gin.Context) {
	var req struct {
		Code        string `json:"code" binding:"required"`
		BypassCache bool   `json:"bypass_cache"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供番号 code"})
		return
	}
	merged, perSource, err := h.scraper.ScrapeByCodeAggregatedCtx(c.Request.Context(), req.Code, req.BypassCache)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"error":      err.Error(),
			"error_code": service.ClassifyJavError(err),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": merged, "sources": perSource})
}

// ==================== 3. 统一预览、确认提交、撤销与手工纠错 ====================

func (h *JavHandler) Preview(c *gin.Context) {
	var req service.JavPreviewRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.MediaID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供有效的 media_id"})
		return
	}
	req.AdminID = c.GetString("user_id")
	res, err := h.commit.Preview(c.Request.Context(), req)
	if err != nil {
		if errors.Is(err, service.ErrJavInvalidTarget) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func (h *JavHandler) Apply(c *gin.Context) {
	var req service.JavApplyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "提交参数无效: " + err.Error()})
		return
	}
	req.AdminID = c.GetString("user_id")
	res, err := h.commit.Apply(c.Request.Context(), req)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrJavRevisionConflict):
			c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "REVISION_CONFLICT"})
		case errors.Is(err, service.ErrJavPreviewExpired):
			c.JSON(http.StatusGone, gin.H{"error": err.Error(), "code": "PREVIEW_EXPIRED"})
		case errors.Is(err, service.ErrJavInvalidTarget):
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "error_code": service.ClassifyJavError(err)})
		}
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func (h *JavHandler) Undo(c *gin.Context) {
	var req service.JavUndoRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.ChangeID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供 change_id"})
		return
	}
	req.AdminID = c.GetString("user_id")
	res, err := h.commit.Undo(c.Request.Context(), req)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrJavRevisionConflict), errors.Is(err, service.ErrJavAlreadyReverted):
			c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "UNDO_CONFLICT"})
		case errors.Is(err, service.ErrJavInvalidTarget):
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		}
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func (h *JavHandler) Rebind(c *gin.Context) {
	var req service.JavRebindRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.MediaID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供 media_id"})
		return
	}
	req.AdminID = c.GetString("user_id")
	res, err := h.commit.RebindMedia(c.Request.Context(), req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func (h *JavHandler) SetPrimaryVersion(c *gin.Context) {
	workID := c.Param("id")
	var req struct {
		MediaID string `json:"media_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供 media_id"})
		return
	}
	if err := h.commit.SetPrimaryVersion(c.Request.Context(), workID, req.MediaID); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "已切换主版本"})
}

func (h *JavHandler) UpdateCoverMode(c *gin.Context) {
	workID := c.Param("id")
	var req struct {
		CoverMode   string   `json:"cover_mode"`
		CropOffsetX *float64 `json:"crop_offset_x"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数无效"})
		return
	}
	work, err := h.assets.UpdateCoverMode(c.Request.Context(), workID, req.CoverMode, req.CropOffsetX)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": work})
}

// ==================== 4. 持久化批量任务、状态面板、失败重试与报表 ====================

func (h *JavHandler) GetOverview(c *gin.Context) {
	ov, err := h.queue.GetLibraryOverview(c.Query("library_id"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": ov})
}

func (h *JavHandler) ListFiles(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "30"))
	rows, total, err := h.queue.ListWorkFiles(
		c.Query("library_id"),
		c.Query("status"),
		c.Query("error_code"),
		c.Query("q"),
		page, size,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": rows, "total": total, "page": page, "size": size})
}

func (h *JavHandler) StartBatch(c *gin.Context) {
	var req service.JavBatchStartRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "批量任务参数无效: " + err.Error()})
		return
	}
	req.ManualTrigger = true
	req.CreatedBy = c.GetString("user_id")
	job, err := h.queue.StartBatch(c.Request.Context(), req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "error_code": service.ClassifyJavError(err)})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": job, "task_id": job.ID})
}

func (h *JavHandler) ListBatches(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "30"))
	jobs, err := h.queue.ListJobs(c.Query("library_id"), limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": jobs})
}

func (h *JavHandler) GetBatch(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "50"))
	detail, total, err := h.queue.GetJobDetail(c.Param("id"), c.Query("status"), page, size)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "任务不存在"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": detail, "total": total, "page": page, "size": size})
}

func (h *JavHandler) PauseBatch(c *gin.Context) {
	if err := h.queue.Pause(c.Param("id")); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "任务已暂停"})
}

func (h *JavHandler) ResumeBatch(c *gin.Context) {
	if err := h.queue.Resume(c.Param("id")); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "任务已继续"})
}

func (h *JavHandler) CancelBatch(c *gin.Context) {
	if err := h.queue.Cancel(c.Param("id")); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "任务已取消"})
}

func (h *JavHandler) ListFailedItems(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "50"))
	status := c.DefaultQuery("status", "failed")
	rows, total, err := h.queue.ListWorkFiles(c.Query("library_id"), status, c.Query("error_code"), c.Query("q"), page, size)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": rows, "total": total, "page": page, "size": size})
}

func (h *JavHandler) RetryFailed(c *gin.Context) {
	var req service.JavRetryFailedRequest
	_ = c.ShouldBindJSON(&req)
	if req.LibraryID == "" {
		req.LibraryID = c.Query("library_id")
	}
	req.CreatedBy = c.GetString("user_id")
	job, err := h.queue.RetryFailed(c.Request.Context(), req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": job, "task_id": job.ID})
}

func (h *JavHandler) RetryAssets(c *gin.Context) {
	var req struct {
		LibraryID string `json:"library_id"`
		WorkID    string `json:"work_id"`
	}
	_ = c.ShouldBindJSON(&req)
	okCount, failCount, err := h.assets.RetryFailedAssets(c.Request.Context(), req.LibraryID, req.WorkID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"succeeded": okCount, "failed": failCount}})
}

func (h *JavHandler) GetReport(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "30"))
	report, err := h.queue.BuildDBReport(c.Query("library_id"), days)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": report})
}

// ==================== 5. 侧车导出、老库迁移、镜像、缓存与定时调度 ====================

func (h *JavHandler) PreviewExport(c *gin.Context) {
	var req service.JavExportRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数无效"})
		return
	}
	res, err := h.assets.PreviewExport(c.Request.Context(), req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func (h *JavHandler) ExecuteExport(c *gin.Context) {
	var req service.JavExportRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数无效"})
		return
	}
	res, err := h.assets.ExecuteExport(c.Request.Context(), req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func (h *JavHandler) PreviewMigration(c *gin.Context) {
	libID := c.Query("library_id")
	if libID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供 library_id"})
		return
	}
	res, err := h.commit.PreviewLegacyMigration(c.Request.Context(), libID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func (h *JavHandler) ExecuteMigration(c *gin.Context) {
	var req struct {
		LibraryID string `json:"library_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供 library_id"})
		return
	}
	res, err := h.commit.ExecuteLegacyMigration(c.Request.Context(), req.LibraryID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func (h *JavHandler) GetMirrors(c *gin.Context) {
	if h.proxy == nil {
		c.JSON(http.StatusOK, gin.H{"data": gin.H{}})
		return
	}
	sources := []string{"javbus", "javdb", "fanza", "mgstage", "fc2hub", "jav321", "freejavbt"}
	out := map[string]any{}
	for _, src := range sources {
		out[src] = h.proxy.AllMirrors(src)
	}
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func (h *JavHandler) HealthCheckMirrors(c *gin.Context) {
	if h.proxy == nil {
		c.JSON(http.StatusOK, gin.H{"data": gin.H{}})
		return
	}
	h.proxy.HealthCheckAll()
	h.GetMirrors(c)
}

func (h *JavHandler) SetMirrors(c *gin.Context) {
	if h.proxy == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "镜像管理器未初始化"})
		return
	}
	var req struct {
		URLs []string `json:"urls"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数无效"})
		return
	}
	h.proxy.SetMirrors(c.Param("source"), req.URLs)
	c.JSON(http.StatusOK, gin.H{"message": "镜像列表已更新"})
}

func (h *JavHandler) GetCacheStats(c *gin.Context) {
	if h.cache == nil {
		c.JSON(http.StatusOK, gin.H{"data": service.AdultCacheStats{}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": h.cache.Stats()})
}

func (h *JavHandler) ClearCache(c *gin.Context) {
	if h.cache != nil {
		h.cache.Clear()
	}
	c.JSON(http.StatusOK, gin.H{"message": "缓存已清空（已保存作品与图片不受影响）"})
}

func (h *JavHandler) InvalidateCacheCode(c *gin.Context) {
	if h.cache != nil {
		h.cache.Invalidate(c.Param("code"))
	}
	c.JSON(http.StatusOK, gin.H{"message": "已清除指定番号缓存"})
}

func (h *JavHandler) GetScheduler(c *gin.Context) {
	ac := h.cfg.AdultScraper
	c.JSON(http.StatusOK, gin.H{
		"data": gin.H{
			"enabled":     ac.SchedulerEnabled,
			"hour":        ac.SchedulerHour,
			"minute":      ac.SchedulerMinute,
			"library_ids": ac.SchedulerLibraryIDs,
		},
	})
}

func (h *JavHandler) UpdateScheduler(c *gin.Context) {
	var req struct {
		Enabled    *bool    `json:"enabled"`
		Hour       *int     `json:"hour"`
		Minute     *int     `json:"minute"`
		LibraryIDs []string `json:"library_ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数无效"})
		return
	}
	prev := h.cfg.AdultScraper
	if req.Enabled != nil {
		h.cfg.AdultScraper.SchedulerEnabled = *req.Enabled
	}
	if req.Hour != nil && *req.Hour >= 0 && *req.Hour <= 23 {
		h.cfg.AdultScraper.SchedulerHour = *req.Hour
	}
	if req.Minute != nil && *req.Minute >= 0 && *req.Minute <= 59 {
		h.cfg.AdultScraper.SchedulerMinute = *req.Minute
	}
	if req.LibraryIDs != nil {
		h.cfg.AdultScraper.SchedulerLibraryIDs = req.LibraryIDs
	}
	if err := h.cfg.SaveAdultScraperConfig(); err != nil {
		h.cfg.AdultScraper = prev
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存调度配置失败: " + err.Error()})
		return
	}
	h.GetScheduler(c)
}

func (h *JavHandler) RunSchedulerNow(c *gin.Context) {
	var libs []model.Library
	if len(h.cfg.AdultScraper.SchedulerLibraryIDs) > 0 {
		_ = h.db.Where("id IN ?", h.cfg.AdultScraper.SchedulerLibraryIDs).Find(&libs).Error
	} else {
		_ = h.db.Where("LOWER(content_mode) = ?", "jav").Find(&libs).Error
	}
	started := []string{}
	for _, lib := range libs {
		if job, err := h.queue.StartBatch(c.Request.Context(), service.JavBatchStartRequest{
			LibraryID:     lib.ID,
			Kind:          "scheduler",
			Mode:          "fill-missing",
			OnlyUnscraped: true,
			ManualTrigger: true,
			CreatedBy:     c.GetString("user_id"),
		}); err == nil && job != nil {
			started = append(started, job.ID)
		}
	}
	c.JSON(http.StatusOK, gin.H{"message": "已触发定时补刮", "job_ids": started})
}

// ==================== 6. 浏览器扩展回填（统一校验与提交服务，禁止伪造 MediaID） ====================

func (h *JavHandler) CreateBrowserToken(c *gin.Context) {
	var req struct {
		MediaID string `json:"media_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供 media_id"})
		return
	}
	var m model.Media
	if err := h.db.Where("library_id IN (?)", service.JavLibraryIDs(h.db)).First(&m, "id = ?", req.MediaID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "媒体不存在"})
		return
	}
	raw := make([]byte, 24)
	_, _ = rand.Read(raw)
	tok := hex.EncodeToString(raw)
	exp := time.Now().Add(15 * time.Minute)
	h.tokenMu.Lock()
	h.tokens[tok] = &browserImportToken{
		Token:     tok,
		AdminID:   c.GetString("user_id"),
		MediaID:   m.ID,
		LibraryID: m.LibraryID,
		ExpiresAt: exp,
	}
	h.tokenMu.Unlock()
	c.JSON(http.StatusOK, gin.H{
		"data": gin.H{
			"token":      tok,
			"media_id":   m.ID,
			"library_id": m.LibraryID,
			"expires_at": exp,
		},
	})
}

func (h *JavHandler) BrowserStatus(c *gin.Context) {
	q := strings.TrimSpace(c.Query("q"))
	code := strings.TrimSpace(c.Query("code"))
	videoPath := strings.TrimSpace(c.Query("path"))

	if code != "" {
		norm := service.NormalizeJavCode(code)
		var count int64
		_ = h.db.Model(&model.JavWork{}).Where("canonical_code = ? AND library_id IN (?)", norm, service.JavLibraryIDs(h.db)).Count(&count).Error
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"code": norm, "owned": count > 0, "count": count}})
		return
	}
	if videoPath != "" {
		var m model.Media
		if err := h.db.Where("file_path = ? AND library_id IN (?)", videoPath, service.JavLibraryIDs(h.db)).First(&m).Error; err != nil {
			c.JSON(http.StatusOK, gin.H{"data": gin.H{"matched": false, "path": videoPath}})
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"matched": true, "media_id": m.ID, "library_id": m.LibraryID, "title": m.Title, "num": m.Num}})
		return
	}
	if c.Query("batch") == "1" {
		h.browserBackfillPage(c)
		return
	}
	// 返回可供扩展直接选择的库内媒体列表
	dbq := h.db.Table("media m").
		Select("m.id AS media_id, m.library_id, m.title, m.num, m.file_path, m.metadata_revision").
		Where("m.deleted_at IS NULL AND m.library_id IN (?)", service.JavLibraryIDs(h.db))
	if q != "" {
		like := "%" + q + "%"
		dbq = dbq.Where("(m.title LIKE ? OR m.num LIKE ? OR m.file_path LIKE ?)", like, like, like)
	}
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 || page > 1000000 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的页码"})
		return
	}
	pageSize, err := strconv.Atoi(c.DefaultQuery("page_size", "50"))
	if err != nil || pageSize < 1 || pageSize > 50 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "每页最多 50 条"})
		return
	}
	items := make([]map[string]any, 0, pageSize+1)
	if err := dbq.Order("m.updated_at DESC, m.id ASC").
		Offset((page - 1) * pageSize).Limit(pageSize + 1).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "读取库内视频失败"})
		return
	}
	hasMore := len(items) > pageSize
	if hasMore {
		items = items[:pageSize]
	}
	c.JSON(http.StatusOK, gin.H{"data": items, "page": page, "has_more": hasMore})
}

func (h *JavHandler) BrowserImport(c *gin.Context) {
	var req struct {
		BatchCode      string                     `json:"batch_code"`
		BatchRevision  *int                       `json:"batch_revision"`
		MediaID        string                     `json:"media_id"`
		VideoPath      string                     `json:"video_path"`
		ImportToken    string                     `json:"import_token"`
		PreviewOnly    bool                       `json:"preview_only"`
		Mode           string                     `json:"mode"`
		Metadata       *service.AdultMetadata     `json:"metadata" binding:"required"`
		ShortReviews   []service.JavDBShortReview `json:"short_reviews"`    // 外部短评（将导入弹幕，自动忽略磁力链接）
		CoverData      string                     `json:"cover_data"`       // 浏览器端直传封面 base64（零服务端网络）
		SampleData     []string                   `json:"sample_data"`      // 浏览器端直传样本剧照 base64
		ActorPhotoData map[string]string          `json:"actor_photo_data"` // 浏览器端直传女优头像 base64
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "扩展回填参数无效: " + err.Error()})
		return
	}

	if c.GetBool("browser_batch_import") && (strings.TrimSpace(req.BatchCode) == "" || req.BatchRevision == nil || req.ImportToken != "" || req.VideoPath != "") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "缺少有效的自动补齐目标"})
		return
	}
	mediaID := strings.TrimSpace(req.MediaID)
	if req.ImportToken != "" {
		h.tokenMu.Lock()
		tok, ok := h.tokens[req.ImportToken]
		if ok && !tok.Used && time.Now().Before(tok.ExpiresAt) {
			mediaID = tok.MediaID
			if !req.PreviewOnly {
				tok.Used = true
			}
		} else {
			h.tokenMu.Unlock()
			c.JSON(http.StatusUnauthorized, gin.H{"error": "回填令牌无效、已过期或已使用"})
			return
		}
		h.tokenMu.Unlock()
	}

	// 兼容旧路径输入：仅允许解析至授权库内唯一真实 Media，绝不伪造 MediaID！
	if mediaID == "" && strings.TrimSpace(req.VideoPath) != "" {
		var matches []model.Media
		_ = h.db.Where("file_path = ? AND library_id IN (?)", strings.TrimSpace(req.VideoPath), service.JavLibraryIDs(h.db)).Find(&matches).Error
		if len(matches) != 1 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "视频路径必须唯一匹配库内已入库媒体，请先选择库内媒体"})
			return
		}
		mediaID = matches[0].ID
	}
	if mediaID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请指定目标库内 media_id"})
		return
	}

	if req.BatchCode != "" {
		if req.BatchRevision == nil || *req.BatchRevision < 0 || req.MediaID == "" ||
			req.ImportToken != "" || req.VideoPath != "" || strings.TrimSpace(req.Metadata.Title) == "" ||
			!service.CodesEquivalent(req.BatchCode, req.Metadata.Code) ||
			(req.Metadata.Source != "javdb" && req.Metadata.Source != "javbus") {
			c.JSON(http.StatusBadRequest, gin.H{"error": "自动补齐需要精确番号、来源和目标版本"})
			return
		}
		req.Mode = "fill-missing"
		req.SampleData = nil
		req.ActorPhotoData = nil
		req.Metadata.Cover, req.Metadata.Thumb, req.Metadata.Trailer = "", "", ""
		req.Metadata.ExtraFanart, req.Metadata.ActorPhotos = nil, nil
	}
	if req.Metadata.Source == "" {
		req.Metadata.Source = "browser_extension"
	}
	adminID := c.GetString("user_id")
	preview, err := h.commit.Preview(c.Request.Context(), service.JavPreviewRequest{
		AdminID:      adminID,
		MediaID:      mediaID,
		Code:         req.Metadata.Code,
		Mode:         req.Mode,
		ExternalMeta: req.Metadata,
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if req.PreviewOnly {
		c.JSON(http.StatusOK, gin.H{"data": preview})
		return
	}

	hasInlineAssets := strings.TrimSpace(req.CoverData) != "" || len(req.SampleData) > 0 || len(req.ActorPhotoData) > 0
	applied, err := h.commit.Apply(c.Request.Context(), service.JavApplyRequest{
		AdminID:              adminID,
		MediaID:              mediaID,
		PreviewID:            preview.PreviewID,
		ExpectedRevision:     preview.BaseRevision,
		Mode:                 req.Mode,
		ManualBound:          req.BatchCode == "",
		SyncAssets:           !hasInlineAssets,
		BrowserBatchCode:     req.BatchCode,
		BrowserBatchRevision: req.BatchRevision,
	})
	if err != nil {
		if errors.Is(err, service.ErrJavRevisionConflict) {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	var inlineResult *service.BrowserInlineWorkAssetsResult
	if hasInlineAssets && h.assets != nil && applied != nil && applied.WorkID != "" {
		inlineResult, _ = h.assets.ApplyBrowserInlineWorkAssets(
			c.Request.Context(),
			applied.WorkID,
			req.CoverData,
			req.SampleData,
			req.ActorPhotoData,
			req.BatchCode != "",
		)
	}

	danmakuImported := 0
	if h.danmaku != nil {
		reviews := append([]service.JavDBShortReview{}, req.ShortReviews...)
		if req.Metadata != nil && len(req.Metadata.ShortReviews) > 0 {
			reviews = append(reviews, req.Metadata.ShortReviews...)
		}
		if len(reviews) > 0 {
			if n, dErr := h.danmaku.ImportJavDBReviewsForMedia(mediaID, reviews); dErr == nil {
				danmakuImported = n
			} else if h.logger != nil {
				h.logger.Warnf("[BrowserImport] 导入弹幕短评失败 media=%s: %v", mediaID, dErr)
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": applied, "inline_assets": inlineResult, "danmaku_imported": danmakuImported, "batch": req.BatchCode != ""})
}

// ==================== 7. 受保护作品浏览 API（/api/jav/*，严格按账号与儿童策略隔离） ====================

func (h *JavHandler) resolveAllowedLibraries(c *gin.Context) (allowed []string, isAdmin bool, ok bool) {
	role := c.GetString("role")
	userID := c.GetString("user_id")
	policy, err := service.NewChildCatalog(h.db).WithContext(c.Request.Context()).Policy(userID)
	if err != nil || policy.ChildMode {
		return nil, false, false
	}
	q := service.JavLibraryIDs(h.db.WithContext(c.Request.Context()))
	if policy.Libraries != nil {
		q = q.Where("id IN ?", policy.Libraries)
	}
	ids := []string{}
	if err := q.Pluck("id", &ids).Error; err != nil {
		return nil, false, false
	}
	return ids, role == "admin", true
}

func (h *JavHandler) ListWorks(c *gin.Context) {
	allowed, _, ok := h.resolveAllowedLibraries(c)
	if !ok {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权访问番号作品库"})
		return
	}
	libID := c.Query("library_id")
	if libID != "" && allowed != nil && !slices.Contains(allowed, libID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "内容不存在"})
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "30"))
	year, _ := strconv.Atoi(c.Query("year"))
	minFav, _ := strconv.ParseFloat(c.Query("min_fav_rating"), 64)
	var hasSub *bool
	if raw := c.Query("has_chn_sub"); raw == "true" || raw == "1" {
		t := true
		hasSub = &t
	}
	splitCSV := func(raw string) []string {
		if strings.TrimSpace(raw) == "" {
			return nil
		}
		parts := strings.Split(raw, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		return out
	}

	items, total, err := h.catalog.ListWorks(c.Request.Context(), service.JavWorksFilter{
		UserID:       c.GetString("user_id"),
		AllowedLibs:  allowed,
		LibraryID:    libID,
		Query:        c.Query("q"),
		Prefix:       c.Query("prefix"),
		Actor:        c.Query("actor"),
		Actors:       splitCSV(c.Query("actors")),
		Maker:        c.Query("maker"),
		Studio:       c.Query("studio"),
		Series:       c.Query("series"),
		Tag:          c.Query("tag"),
		Tags:         splitCSV(c.Query("tags")),
		UserTags:     splitCSV(c.Query("user_tags")),
		Year:         year,
		Censor:       c.Query("censor"),
		SoloOnly:     c.Query("solo_only") == "true" || c.Query("solo_only") == "1",
		ActorCount:   c.Query("actor_count"),
		HasChnSub:    hasSub,
		Quality:      c.Query("quality"),
		Unwatched:    c.Query("unwatched") == "true" || c.Query("unwatched") == "1",
		MissingCover: c.Query("missing_cover") == "true" || c.Query("missing_cover") == "1",
		NeedsReview:  c.Query("needs_review") == "true" || c.Query("needs_review") == "1",
		FavoriteOnly: c.Query("favorite_only") == "true" || c.Query("favorite_only") == "1",
		MinFavRating: minFav,
		Sort:         c.Query("sort"),
		Page:         page,
		Size:         size,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, gin.H{"data": items, "total": total, "page": page, "size": size})
}

func (h *JavHandler) GetWorkDetail(c *gin.Context) {
	allowed, isAdmin, ok := h.resolveAllowedLibraries(c)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "内容不存在"})
		return
	}
	detail, err := h.catalog.GetWorkDetail(c.Request.Context(), c.Param("id"), allowed, isAdmin)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "作品不存在"})
		return
	}
	if uid := c.GetString("user_id"); uid != "" {
		var pref model.JavWorkPreference
		if h.db.WithContext(c.Request.Context()).Where("user_id = ? AND work_id = ?", uid, detail.Work.ID).First(&pref).Error == nil {
			detail.FavoriteRating = pref.FavoriteRating
			detail.FavoriteGroup = pref.FavoriteGroup
		}
	}
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, gin.H{"data": detail})
}

func (h *JavHandler) GetWorkByMedia(c *gin.Context) {
	allowed, isAdmin, ok := h.resolveAllowedLibraries(c)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "内容不存在"})
		return
	}
	detail, err := h.catalog.GetWorkByMediaID(c.Request.Context(), c.Param("mediaId"), allowed, isAdmin)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "未关联番号作品"})
		return
	}
	if uid := c.GetString("user_id"); uid != "" {
		var pref model.JavWorkPreference
		if h.db.WithContext(c.Request.Context()).Where("user_id = ? AND work_id = ?", uid, detail.Work.ID).First(&pref).Error == nil {
			detail.FavoriteRating = pref.FavoriteRating
			detail.FavoriteGroup = pref.FavoriteGroup
		}
	}
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, gin.H{"data": detail})
}

func (h *JavHandler) GetFacets(c *gin.Context) {
	allowed, _, ok := h.resolveAllowedLibraries(c)
	if !ok {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权访问"})
		return
	}
	libID := c.Query("library_id")
	if libID != "" && allowed != nil && !slices.Contains(allowed, libID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "内容不存在"})
		return
	}
	res, err := h.catalog.Facets(c.Request.Context(), allowed, libID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, gin.H{"data": res})
}

// ServeWorkAsset 提供带权限校验的本地作品图片（cover / poster / backdrop / fanart）
func (h *JavHandler) ServeWorkAsset(c *gin.Context) {
	allowed, _, ok := h.resolveAllowedLibraries(c)
	if !ok {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	workID := c.Param("workId")
	kind := c.Param("kind")

	var work model.JavWork
	q := h.db.WithContext(c.Request.Context()).Model(&model.JavWork{}).Where("id = ?", workID)
	if allowed != nil {
		if len(allowed) == 0 {
			c.AbortWithStatus(http.StatusNotFound)
			return
		}
		q = q.Where("library_id IN ?", allowed)
	}
	if err := q.First(&work).Error; err != nil {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}

	var filePath string
	switch kind {
	case "cover":
		filePath = work.CoverPath
		if filePath == "" {
			filePath = work.PosterPath
		}
	case "poster":
		if work.CoverMode == "cover" && work.CoverPath != "" {
			filePath = work.CoverPath
		} else if work.PosterPath != "" {
			filePath = work.PosterPath
		} else {
			filePath = work.CoverPath
		}
	case "backdrop":
		if work.BackdropPath != "" {
			filePath = work.BackdropPath
		} else {
			filePath = work.CoverPath
		}
	case "fanart":
		idx, _ := strconv.Atoi(c.Query("index"))
		var list []string
		if work.ExtraFanartJSON != "" {
			_ = json.Unmarshal([]byte(work.ExtraFanartJSON), &list)
		}
		if idx >= 0 && idx < len(list) {
			filePath = list[idx]
		}
	}

	if filePath == "" {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	cleanPath := filepath.Clean(filePath)
	if _, err := os.Stat(cleanPath); err != nil {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.File(cleanPath)
}
