package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"github.com/nowen-video/nowen-video/internal/service"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func setupDanmakuHandlerTest(t *testing.T) (*gin.Engine, *gorm.DB, *repository.Repositories, *DanmakuHandler) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite memory db: %v", err)
	}
	if err := db.AutoMigrate(
		&model.User{},
		&model.SystemSetting{},
		&model.Series{},
		&model.Media{},
		&model.Comment{},
		&model.DanmakuComment{},
		&model.DanmakuBinding{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}

	repos := repository.NewRepositories(db)
	svc := service.NewDanmakuService(repos.Danmaku, repos.Media, zap.NewNop().Sugar())
	svc.SetCommentRepo(repos.Comment)
	svc.SetSettingRepo(repos.SystemSetting)
	svc.SetSeriesRepo(repos.Series)

	h := &DanmakuHandler{
		danmakuService: svc,
		settingRepo:    repos.SystemSetting,
		logger:         zap.NewNop().Sugar(),
	}

	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("user_id", "admin-1")
		c.Set("username", "admin")
		c.Set("role", "admin")
		c.Next()
	})
	api := r.Group("/api")
	api.GET("/media/:id/danmaku", h.ListByMedia)
	api.POST("/media/:id/danmaku", h.Create)
	api.PATCH("/media/:id/danmaku/offset", h.UpdateOffset)
	api.POST("/media/:id/danmaku/import-xml", h.ImportXML)
	api.GET("/media/:id/danmaku/export-xml", h.ExportXML)
	api.DELETE("/media/:id/danmaku/binding", h.Unbind)
	api.GET("/admin/settings/danmaku", h.GetSettings)
	api.PUT("/admin/settings/danmaku", h.UpdateSettings)

	// 单独挂载模拟 JWT 失败的浏览器扩展桥接组，验证长期令牌鉴权
	rejectJWT := func(c *gin.Context) {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "jwt required"})
	}
	dmBridge := r.Group("/api/admin/danmaku/browser")
	dmBridge.Use(BrowserBridgeCORS(), h.BrowserBridgeAuth(rejectJWT))
	dmBridge.GET("/media-search", h.BrowserMediaSearch)
	dmBridge.POST("/import", h.BrowserImport)

	return r, db, repos, h
}

func TestDanmakuHandler_LifecycleAndBrowserBridgeAuth(t *testing.T) {
	r, db, repos, _ := setupDanmakuHandlerTest(t)

	media := &model.Media{ID: "m-http-1", LibraryID: "lib-1", Title: "星际穿越", Year: 2014, MediaType: "movie", FilePath: "/tmp/interstellar.mp4", Duration: 10140}
	if err := db.Create(media).Error; err != nil {
		t.Fatalf("create media: %v", err)
	}

	// 1. 导入 XML 弹幕
	xmlBody := `<?xml version="1.0" encoding="UTF-8"?><i><d p="18.0,1,25,16777215,1700000000,0,u1,1">不要温和地走进那个良夜</d></i>`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/media/m-http-1/danmaku/import-xml?filename=interstellar.xml", bytes.NewBufferString(xmlBody))
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("import xml expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// 2. 更新时间轴偏移
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPatch, "/api/media/m-http-1/danmaku/offset", bytes.NewBufferString(`{"offset_seconds":3.5}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("update offset expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// 3. 查询弹幕并验证偏移生效
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/media/m-http-1/danmaku", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("list danmaku expected 200, got %d", w.Code)
	}
	var listResp struct {
		Total         int                    `json:"total"`
		OffsetSeconds float64                `json:"offset_seconds"`
		Data          []model.DanmakuComment `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode list resp: %v", err)
	}
	if listResp.Total != 1 || listResp.OffsetSeconds != 3.5 || listResp.Data[0].Position != 21.5 {
		t.Fatalf("unexpected list response: %+v", listResp)
	}

	// 4. 导出 XML
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/media/m-http-1/danmaku/export-xml", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte("不要温和地走进那个良夜")) {
		t.Fatalf("export xml failed: code=%d body=%s", w.Code, w.Body.String())
	}

	// 5. 浏览器扩展桥接鉴权：无令牌必须 401
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/admin/danmaku/browser/media-search?q=星际", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without ext token, got %d", w.Code)
	}

	// 配置有效长期扩展令牌 nvext_testtoken123
	const extToken = "nvext_testtoken123"
	if err := repos.SystemSetting.Set(javBrowserKeyHashSetting, hashBrowserAPIKey(extToken)); err != nil {
		t.Fatalf("set ext key hash: %v", err)
	}

	// 错误令牌仍拒绝 401
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/admin/danmaku/browser/media-search?q=星际", nil)
	req.Header.Set("X-Nowen-Ext-Token", "nvext_wrong")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 with wrong ext token, got %d", w.Code)
	}

	// 正确令牌搜索 + 回填成功
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/admin/danmaku/browser/media-search?q=星际", nil)
	req.Header.Set("X-Nowen-Ext-Token", extToken)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte("m-http-1")) {
		t.Fatalf("browser media search failed: code=%d body=%s", w.Code, w.Body.String())
	}

	importPayload := `{"media_id":"m-http-1","site":"bilibili","source_title":"星际穿越","xml":"<i><d p=\"50.0,5,25,16776960,1700000000,0,b1,9\">墨菲定律</d></i>"}`
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/admin/danmaku/browser/import", bytes.NewBufferString(importPayload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+extToken)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte(`"imported":1`)) {
		t.Fatalf("browser import failed: code=%d body=%s", w.Code, w.Body.String())
	}
}
