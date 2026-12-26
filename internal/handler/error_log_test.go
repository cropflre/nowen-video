package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/golang-jwt/jwt/v5"
	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/middleware"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"github.com/nowen-video/nowen-video/internal/service"
	"go.uber.org/zap"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func setupErrorLogRouter(t *testing.T) (*gin.Engine, *service.ErrorLogService, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.ErrorLog{}, &model.Media{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	repos := repository.NewRepositories(db)
	svc := service.NewErrorLogService(repos.ErrorLog, repos.Media)
	t.Cleanup(func() { svc.Close() })

	cfg := &config.Config{}
	cfg.Secrets.JWTSecret = "test-error-log-secret-key"
	h := NewErrorLogHandler(svc, cfg, zap.NewNop().Sugar())

	r := gin.New()
	r.Use(
		middleware.RequestID(),
		middleware.ErrorRecovery(svc, zap.NewNop().Sugar()),
		middleware.ErrorCapture(svc),
	)
	r.POST("/api/error-logs/report", h.Report)
	r.POST("/api/trigger-fail", func(c *gin.Context) {
		var body map[string]any
		_ = c.ShouldBindJSON(&body)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "转码进程启动失败", "code": "FFMPEG_EXIT"})
	})
	r.GET("/api/trigger-panic", func(c *gin.Context) {
		panic("boom-nil-pointer")
	})

	admin := r.Group("/api/admin")
	admin.Use(middleware.JWTAuth(cfg.Secrets.JWTSecret), middleware.AdminOnly())
	admin.GET("/error-logs", h.List)
	admin.GET("/error-logs/groups", h.ListGroups)
	admin.GET("/error-logs/stats", h.Stats)
	admin.GET("/error-logs/export", h.Export)
	admin.POST("/error-logs/test", h.CreateTestError)
	admin.GET("/error-logs/:id", h.Detail)
	admin.PATCH("/error-logs/:id/status", h.UpdateStatus)

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, &middleware.Claims{
		UserID:   "u-admin",
		Username: "admin",
		Role:     "admin",
	})
	signed, err := token.SignedString([]byte(cfg.Secrets.JWTSecret))
	if err != nil {
		t.Fatalf("sign jwt: %v", err)
	}
	return r, svc, signed
}

func TestErrorLogHTTPAndPanicCaptureAndClientReport(t *testing.T) {
	r, svc, adminToken := setupErrorLogRouter(t)

	// 1. 触发 HTTP 500（携带敏感字段，验证自动脱敏 + X-Request-ID 贯穿）
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/trigger-fail?token=leakme&media_id=m99", bytes.NewBufferString(`{"password":"p1","quality":"1080p"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-ID", "req-trace-42")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", w.Code)
	}
	if w.Header().Get("X-Request-ID") != "req-trace-42" {
		t.Fatalf("expected echoed X-Request-ID, got %q", w.Header().Get("X-Request-ID"))
	}

	// 2. 触发 Panic，验证 ErrorRecovery 捕获并返回 JSON
	wPanic := httptest.NewRecorder()
	reqPanic := httptest.NewRequest(http.MethodGet, "/api/trigger-panic", nil)
	r.ServeHTTP(wPanic, reqPanic)
	if wPanic.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on panic, got %d", wPanic.Code)
	}
	if !strings.Contains(wPanic.Body.String(), "error_id") {
		t.Fatalf("expected error_id in panic response, got %s", wPanic.Body.String())
	}

	// 3. 客户端上报前端+播放器报错（带 JWT 自动关联用户）
	clientPayload := `{
		"events": [
			{
				"source": "player",
				"category": "playback",
				"level": "error",
				"error_code": "HLS_NETWORK_ERROR",
				"title": "HLS 分片加载失败",
				"message": "fragLoadError 500",
				"request_id": "req-trace-42",
				"media_id": "m99",
				"page_url": "/play/m99",
				"breadcrumbs": [{"type":"navigation","message":"进入播放页 /play/m99"}],
				"client_env": {"browser":"Chrome","os":"macOS"}
			}
		]
	}`
	wReport := httptest.NewRecorder()
	reqReport := httptest.NewRequest(http.MethodPost, "/api/error-logs/report", strings.NewReader(clientPayload))
	reqReport.Header.Set("Content-Type", "application/json")
	reqReport.Header.Set("Authorization", "Bearer "+adminToken)
	r.ServeHTTP(wReport, reqReport)
	if wReport.Code != http.StatusAccepted {
		t.Fatalf("expected 202 from report, got %d: %s", wReport.Code, wReport.Body.String())
	}

	svc.Flush()

	// 4. 管理员查询列表并核验脱敏与字段完整性
	wList := httptest.NewRecorder()
	reqList := httptest.NewRequest(http.MethodGet, "/api/admin/error-logs?size=50", nil)
	reqList.Header.Set("Authorization", "Bearer "+adminToken)
	r.ServeHTTP(wList, reqList)
	if wList.Code != http.StatusOK {
		t.Fatalf("expected 200 list, got %d: %s", wList.Code, wList.Body.String())
	}

	var listResp struct {
		Data  []model.ErrorLog `json:"data"`
		Total int64            `json:"total"`
	}
	if err := json.Unmarshal(wList.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal list: %v", err)
	}
	if listResp.Total != 3 {
		t.Fatalf("expected 3 logs (http500 + panic + player report), got %d", listResp.Total)
	}

	var httpLogID string
	for _, item := range listResp.Data {
		if item.Source == model.ErrorSourceHTTP {
			httpLogID = item.ID
			if strings.Contains(item.Query, "leakme") || strings.Contains(item.RequestBody, "p1") {
				t.Fatalf("sensitive request data leaked: query=%s body=%s", item.Query, item.RequestBody)
			}
			if !strings.Contains(item.ResponseBody, "转码进程启动失败") {
				t.Fatalf("expected captured response body, got %s", item.ResponseBody)
			}
		}
		if item.Source == model.ErrorSourcePlayer && item.Username != "admin" {
			t.Fatalf("expected optional jwt user enrichment 'admin', got %q", item.Username)
		}
		if item.Source == model.ErrorSourcePanic && !strings.Contains(item.StackTrace, "boom-nil-pointer") && !strings.Contains(item.Message, "boom-nil-pointer") {
			t.Fatalf("expected panic detail captured, got %+v", item)
		}
	}

	// 5. 检查详情接口的 RequestID 全链路关联
	wDetail := httptest.NewRecorder()
	reqDetail := httptest.NewRequest(http.MethodGet, "/api/admin/error-logs/"+httpLogID, nil)
	reqDetail.Header.Set("Authorization", "Bearer "+adminToken)
	r.ServeHTTP(wDetail, reqDetail)
	if wDetail.Code != http.StatusOK {
		t.Fatalf("expected 200 detail, got %d", wDetail.Code)
	}
	if !strings.Contains(wDetail.Body.String(), "HLS 分片加载失败") {
		t.Fatalf("expected linked player error in detail related_by_request: %s", wDetail.Body.String())
	}

	// 6. 验证 Markdown 导出
	wExport := httptest.NewRecorder()
	reqExport := httptest.NewRequest(http.MethodGet, "/api/admin/error-logs/export?format=markdown", nil)
	reqExport.Header.Set("Authorization", "Bearer "+adminToken)
	r.ServeHTTP(wExport, reqExport)
	if wExport.Code != http.StatusOK || !strings.Contains(wExport.Body.String(), "Nowen Video 报错诊断报告") {
		t.Fatalf("markdown export failed: code=%d body=%s", wExport.Code, wExport.Body.String())
	}
}
