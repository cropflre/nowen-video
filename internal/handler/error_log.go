package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/middleware"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"github.com/nowen-video/nowen-video/internal/service"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

const maxClientReportBatch = 30

// ErrorLogHandler 全链路报错日志 HTTP 处理器
type ErrorLogHandler struct {
	errorLogService *service.ErrorLogService
	cfg             *config.Config
	logger          *zap.SugaredLogger
}

func NewErrorLogHandler(errorLogService *service.ErrorLogService, cfg *config.Config, logger *zap.SugaredLogger) *ErrorLogHandler {
	return &ErrorLogHandler{
		errorLogService: errorLogService,
		cfg:             cfg,
		logger:          logger,
	}
}

// ClientErrorEvent 客户端上报的单条报错事件
type ClientErrorEvent struct {
	Source         string          `json:"source"`          // frontend / player
	Category       string          `json:"category"`        // ui / playback / api / network / ...
	Level          string          `json:"level"`           // fatal / error / warn
	ErrorCode      string          `json:"error_code"`
	Title          string          `json:"title"`
	Message        string          `json:"message"`
	StackTrace     string          `json:"stack_trace"`
	ComponentStack string          `json:"component_stack"`
	Caller         string          `json:"caller"`
	FunctionName   string          `json:"function_name"`
	RequestID      string          `json:"request_id"`
	SessionID      string          `json:"session_id"`
	Method         string          `json:"method"`
	Path           string          `json:"path"`
	Query          string          `json:"query"`
	StatusCode     int             `json:"status_code"`
	LatencyMs      int64           `json:"latency_ms"`
	RequestHeaders json.RawMessage `json:"request_headers"`
	RequestBody    string          `json:"request_body"`
	ResponseBody   string          `json:"response_body"`
	ClientPlatform string          `json:"client_platform"`
	AppVersion     string          `json:"app_version"`
	PageURL        string          `json:"page_url"`
	MediaID        string          `json:"media_id"`
	MediaTitle     string          `json:"media_title"`
	LibraryID      string          `json:"library_id"`
	Context        json.RawMessage `json:"context"`
	Breadcrumbs    json.RawMessage `json:"breadcrumbs"`
	ClientEnv      json.RawMessage `json:"client_env"`
	OccurredAt     string          `json:"occurred_at"`
}

// ClientErrorReportPayload 支持批量或单条上报
type ClientErrorReportPayload struct {
	Events []ClientErrorEvent `json:"events"`
	// 兼容直接单条平铺格式
	ClientErrorEvent
}

// Report 接收前端/播放器/桌面端/移动端的详细报错上报
// 无需强鉴权（覆盖登录前、Token过期、初始化失败场景），若带合法 JWT 则自动关联用户身份
func (h *ErrorLogHandler) Report(c *gin.Context) {
	if h.errorLogService == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "报错日志服务未启用"})
		return
	}

	var payload ClientErrorReportPayload
	if err := c.ShouldBindJSON(&payload); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "报错上报格式无效"})
		return
	}

	events := payload.Events
	if len(events) == 0 && (strings.TrimSpace(payload.Message) != "" || strings.TrimSpace(payload.Title) != "") {
		events = []ClientErrorEvent{payload.ClientErrorEvent}
	}
	if len(events) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "缺少报错内容"})
		return
	}
	if len(events) > maxClientReportBatch {
		events = events[:maxClientReportBatch]
	}

	userID, username, userRole, jwtSessionID := h.extractOptionalUser(c)
	fallbackReqID, _ := c.Get("request_id")
	fallbackReqIDStr, _ := fallbackReqID.(string)
	clientIP := c.ClientIP()
	userAgent := c.Request.UserAgent()

	ids := make([]string, 0, len(events))
	for _, ev := range events {
		if strings.TrimSpace(ev.Message) == "" && strings.TrimSpace(ev.Title) == "" {
			continue
		}
		src := strings.ToLower(strings.TrimSpace(ev.Source))
		if src != model.ErrorSourcePlayer {
			src = model.ErrorSourceFrontend
		}

		occurred := time.Now()
		if rawTime := strings.TrimSpace(ev.OccurredAt); rawTime != "" {
			if parsed, err := time.Parse(time.RFC3339Nano, rawTime); err == nil {
				// 防止客户端系统时钟严重偏差
				if delta := time.Since(parsed); delta > -10*time.Minute && delta < 24*time.Hour {
					occurred = parsed
				}
			}
		}

		reqID := strings.TrimSpace(ev.RequestID)
		if reqID == "" {
			reqID = fallbackReqIDStr
		}
		sessID := strings.TrimSpace(ev.SessionID)
		if sessID == "" {
			sessID = jwtSessionID
		}

		entry := &model.ErrorLog{
			Source:          src,
			Category:        strings.TrimSpace(ev.Category),
			Level:           strings.TrimSpace(ev.Level),
			ErrorCode:       strings.TrimSpace(ev.ErrorCode),
			Title:           strings.TrimSpace(ev.Title),
			Message:         strings.TrimSpace(ev.Message),
			StackTrace:      ev.StackTrace,
			ComponentStack:  ev.ComponentStack,
			Caller:          strings.TrimSpace(ev.Caller),
			FunctionName:    strings.TrimSpace(ev.FunctionName),
			RequestID:       reqID,
			SessionID:       sessID,
			Method:          strings.ToUpper(strings.TrimSpace(ev.Method)),
			Path:            strings.TrimSpace(ev.Path),
			Query:           strings.TrimSpace(ev.Query),
			StatusCode:      ev.StatusCode,
			LatencyMs:       ev.LatencyMs,
			RequestHeaders:  rawJSONToString(ev.RequestHeaders),
			RequestBody:     ev.RequestBody,
			ResponseBody:    ev.ResponseBody,
			UserID:          userID,
			Username:        username,
			UserRole:        userRole,
			ClientIP:        clientIP,
			UserAgent:       userAgent,
			ClientPlatform:  strings.TrimSpace(ev.ClientPlatform),
			AppVersion:      strings.TrimSpace(ev.AppVersion),
			PageURL:         strings.TrimSpace(ev.PageURL),
			MediaID:         strings.TrimSpace(ev.MediaID),
			MediaTitle:      strings.TrimSpace(ev.MediaTitle),
			LibraryID:       strings.TrimSpace(ev.LibraryID),
			ContextJSON:     rawJSONToString(ev.Context),
			BreadcrumbsJSON: rawJSONToString(ev.Breadcrumbs),
			ClientEnvJSON:   rawJSONToString(ev.ClientEnv),
			CreatedAt:       occurred,
			FirstSeenAt:     occurred,
			LastSeenAt:      occurred,
		}
		if id := h.errorLogService.Record(entry); id != "" {
			ids = append(ids, id)
		}
	}

	c.JSON(http.StatusAccepted, gin.H{
		"accepted":  len(ids),
		"event_ids": ids,
	})
}

func (h *ErrorLogHandler) extractOptionalUser(c *gin.Context) (userID, username, role, sessionID string) {
	if uid, ok := c.Get("user_id"); ok {
		userID, _ = uid.(string)
		if u, ok := c.Get("username"); ok {
			username, _ = u.(string)
		}
		if r, ok := c.Get("role"); ok {
			role, _ = r.(string)
		}
		if sid, ok := c.Get("device_session_id"); ok {
			sessionID, _ = sid.(string)
		}
		return
	}
	if h.cfg == nil || h.cfg.Secrets.JWTSecret == "" {
		return
	}
	authHeader := strings.TrimSpace(c.GetHeader("Authorization"))
	if !strings.HasPrefix(authHeader, "Bearer ") {
		return
	}
	tokenStr := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
	if tokenStr == "" {
		return
	}
	claims := &middleware.Claims{}
	// 即使 token 已过期，只要签名合法，依然可以准确识别出报错对应的用户，方便定位过期/踢出问题
	_, err := jwt.ParseWithClaims(tokenStr, claims, func(token *jwt.Token) (interface{}, error) {
		return []byte(h.cfg.Secrets.JWTSecret), nil
	}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithoutClaimsValidation())
	if err != nil {
		return
	}
	return claims.UserID, claims.Username, claims.Role, claims.SessionID
}

// ==================== 管理员查询与运维接口 ====================

func (h *ErrorLogHandler) List(c *gin.Context) {
	filter := parseErrorLogFilter(c)
	logs, total, err := h.errorLogService.List(filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询报错日志失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data":  logs,
		"total": total,
		"page":  filter.Page,
		"size":  filter.Size,
	})
}

func (h *ErrorLogHandler) ListGroups(c *gin.Context) {
	filter := parseErrorLogFilter(c)
	groups, total, err := h.errorLogService.ListGroups(filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询聚合问题失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data":  groups,
		"total": total,
		"page":  filter.Page,
		"size":  filter.Size,
	})
}

func (h *ErrorLogHandler) Stats(c *gin.Context) {
	hours := 24
	if raw := strings.TrimSpace(c.Query("hours")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 && v <= 24*30 {
			hours = v
		}
	}
	stats, err := h.errorLogService.Stats(hours)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "获取报错统计失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data":          stats,
		"dropped_count": h.errorLogService.DroppedCount(),
	})
}

func (h *ErrorLogHandler) Detail(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "缺少日志 ID"})
		return
	}
	detail, err := h.errorLogService.Detail(id)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			c.JSON(http.StatusNotFound, gin.H{"error": "报错日志不存在"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "读取报错详情失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": detail})
}

func (h *ErrorLogHandler) UpdateStatus(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	var req struct {
		Status string `json:"status" binding:"required"`
		Note   string `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数无效"})
		return
	}
	operator, _ := c.Get("username")
	operatorStr, _ := operator.(string)

	updated, err := h.errorLogService.UpdateStatus(id, req.Status, req.Note, operatorStr)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			c.JSON(http.StatusNotFound, gin.H{"error": "报错日志不存在"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": updated})
}

func (h *ErrorLogHandler) UpdateFingerprintStatus(c *gin.Context) {
	fp := strings.TrimSpace(c.Param("fingerprint"))
	var req struct {
		Status string `json:"status" binding:"required"`
		Note   string `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数无效"})
		return
	}
	operator, _ := c.Get("username")
	operatorStr, _ := operator.(string)

	affected, err := h.errorLogService.UpdateFingerprintStatus(fp, req.Status, req.Note, operatorStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"message":  fmt.Sprintf("已更新 %d 条同指纹报错状态", affected),
		"affected": affected,
	})
}

func (h *ErrorLogHandler) Delete(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	if err := h.errorLogService.DeleteByID(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "删除报错日志失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "已删除"})
}

func (h *ErrorLogHandler) Cleanup(c *gin.Context) {
	var req struct {
		OlderThanDays int    `json:"older_than_days"`
		Status        string `json:"status"`
		ClearAll      bool   `json:"clear_all"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数无效"})
		return
	}
	deleted, err := h.errorLogService.Cleanup(repository.ErrorLogCleanupOptions{
		OlderThanDays: req.OlderThanDays,
		Status:        req.Status,
		ClearAll:      req.ClearAll,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "清理报错日志失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"message": fmt.Sprintf("已清理 %d 条报错日志", deleted),
		"deleted": deleted,
	})
}

func (h *ErrorLogHandler) Export(c *gin.Context) {
	format := strings.ToLower(strings.TrimSpace(c.DefaultQuery("format", "json")))
	id := strings.TrimSpace(c.Query("id"))

	var logs []model.ErrorLog
	if id != "" {
		detail, err := h.errorLogService.Detail(id)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "报错日志不存在"})
			return
		}
		logs = append(logs, *detail.Log)
		logs = append(logs, detail.RelatedByRequest...)
	} else {
		filter := parseErrorLogFilter(c)
		filter.Page = 1
		if filter.Size <= 0 || filter.Size > 500 {
			filter.Size = 200
		}
		var err error
		logs, _, err = h.errorLogService.List(filter)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "导出报错日志失败"})
			return
		}
	}

	ts := time.Now().Format("20060102-150405")
	if format == "markdown" || format == "md" {
		md := service.FormatErrorLogsMarkdown(logs)
		c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="nowen-error-logs-%s.md"`, ts))
		c.Data(http.StatusOK, "text/markdown; charset=utf-8", []byte(md))
		return
	}

	exportPayload := gin.H{
		"exported_at": time.Now().Format(time.RFC3339),
		"count":       len(logs),
		"server_env":  json.RawMessage(service.BuildServerEnvSnapshot()),
		"logs":        logs,
	}
	encoded, err := json.MarshalIndent(exportPayload, "", "  ")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "序列化导出数据失败"})
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="nowen-error-logs-%s.json"`, ts))
	c.Data(http.StatusOK, "application/json; charset=utf-8", encoded)
}

// CreateTestError 管理员触发一条诊断测试报错，便于验收采集/展示/导出链路
func (h *ErrorLogHandler) CreateTestError(c *gin.Context) {
	reqID, _ := c.Get("request_id")
	reqIDStr, _ := reqID.(string)
	userID, _ := c.Get("user_id")
	userIDStr, _ := userID.(string)
	username, _ := c.Get("username")
	usernameStr, _ := username.(string)
	userRole, _ := c.Get("role")
	userRoleStr, _ := userRole.(string)

	ctxRaw, _ := json.Marshal(map[string]any{
		"diagnostic_test": true,
		"triggered_by":    usernameStr,
		"hint":            "这是由管理员在报错日志面板手动触发的诊断测试记录，用于验证报错日志采集与展示链路正常工作。",
	})

	created, err := h.errorLogService.RecordSync(&model.ErrorLog{
		Source:         model.ErrorSourceBackend,
		Category:       "system",
		Level:          model.ErrorLevelWarn,
		ErrorCode:      "DIAGNOSTIC_TEST",
		Title:          "诊断测试报错（管理员手动触发）",
		Message:        "这是一条诊断测试报错日志，用于验证服务端采集、脱敏、持久化与前端展示链路正常。",
		RequestID:      reqIDStr,
		Method:         c.Request.Method,
		Path:           c.Request.URL.Path,
		Route:          c.FullPath(),
		StatusCode:     http.StatusOK,
		UserID:         userIDStr,
		Username:       usernameStr,
		UserRole:       userRoleStr,
		ClientIP:       c.ClientIP(),
		UserAgent:      c.Request.UserAgent(),
		ClientPlatform: "server",
		ContextJSON:    string(ctxRaw),
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "写入测试报错失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": created})
}

func parseErrorLogFilter(c *gin.Context) repository.ErrorLogFilter {
	page, size := parsePagination(c, 30, 500)
	filter := repository.ErrorLogFilter{
		Page:        page,
		Size:        size,
		Level:       c.Query("level"),
		Source:      c.Query("source"),
		Category:    c.Query("category"),
		Status:      c.Query("status"),
		Keyword:     c.Query("keyword"),
		User:        c.Query("user"),
		RequestID:   c.Query("request_id"),
		Fingerprint: c.Query("fingerprint"),
		MediaID:     c.Query("media_id"),
		Sort:        c.Query("sort"),
	}
	if sc := strings.TrimSpace(c.Query("status_code")); sc != "" {
		if v, err := strconv.Atoi(sc); err == nil && v > 0 {
			filter.StatusCode = v
		}
	}
	if hoursRaw := strings.TrimSpace(c.Query("hours")); hoursRaw != "" {
		if h, err := strconv.Atoi(hoursRaw); err == nil && h > 0 {
			from := time.Now().Add(-time.Duration(h) * time.Hour)
			filter.From = &from
		}
	}
	if fromRaw := strings.TrimSpace(c.Query("from")); fromRaw != "" {
		if parsed, err := time.Parse(time.RFC3339, fromRaw); err == nil {
			filter.From = &parsed
		}
	}
	if toRaw := strings.TrimSpace(c.Query("to")); toRaw != "" {
		if parsed, err := time.Parse(time.RFC3339, toRaw); err == nil {
			filter.To = &parsed
		}
	}
	return filter
}

func rawJSONToString(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	return trimmed
}
