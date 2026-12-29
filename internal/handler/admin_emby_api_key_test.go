package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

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
)

func TestAdminEmbyAPIKeyLifecycleAndIsolation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	if err := model.AutoMigrateLite(db, false); err != nil {
		t.Fatal(err)
	}

	adminUser := &model.User{ID: "u-admin", Username: "admin", Password: "x", Role: "admin"}
	childUser := &model.User{ID: "u-child", Username: "kid", Password: "x", Role: "user", ChildMode: true}
	disabledUser := &model.User{ID: "u-disabled", Username: "old", Password: "x", Role: "user", Disabled: true}
	for _, u := range []*model.User{adminUser, childUser, disabledUser} {
		if err := db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
	}

	cfg := &config.Config{}
	cfg.Secrets.JWTSecret = "admin-emby-key-test-secret"
	cfg.Emby.EnableCompat = true
	cfg.Emby.ServerName = "NowenHome"

	repos := repository.NewRepositories(db)
	logger := zap.NewNop().Sugar()
	userSvc := service.NewUserService(repos.User, repos.AuditLog, cfg, logger)
	adminHandler := &AdminHandler{
		userService:    userSvc,
		userRepo:       repos.User,
		auditLogRepo:   repos.AuditLog,
		embyAPIKeyRepo: repos.EmbyAPIKey,
		cfg:            cfg,
		logger:         logger,
		db:             db,
	}

	r := gin.New()
	jwtMW := middleware.JWTAuth(cfg.Secrets.JWTSecret)
	admin := r.Group("/api/admin", jwtMW, middleware.AdminOnly())
	admin.GET("/emby/api-keys", adminHandler.ListEmbyAPIKeys)
	admin.POST("/emby/api-keys", adminHandler.CreateEmbyAPIKey)
	admin.POST("/emby/api-keys/:id/revoke", adminHandler.RevokeEmbyAPIKey)
	admin.DELETE("/emby/api-keys/:id", adminHandler.DeleteEmbyAPIKey)

	claims := middleware.Claims{
		UserID:   adminUser.ID,
		Username: adminUser.Username,
		Role:     adminUser.Role,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}
	adminJWT, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(cfg.Secrets.JWTSecret))
	if err != nil {
		t.Fatal(err)
	}

	doReq := func(method, path, body, bearer string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	// 1. 禁止为儿童账号或已禁用账号生成 Emby API Key
	for _, badUID := range []string{childUser.ID, disabledUser.ID} {
		w := doReq(http.MethodPost, "/api/admin/emby/api-keys", `{"name":"BadKey","user_id":"`+badUID+`"}`, adminJWT)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for user %s, got %d: %s", badUID, w.Code, w.Body.String())
		}
	}

	// 2. 创建 MoviePilot 静态密钥
	w := doReq(http.MethodPost, "/api/admin/emby/api-keys", `{"name":"MoviePilot","expires_in_days":0}`, adminJWT)
	if w.Code != http.StatusCreated {
		t.Fatalf("create key expected 201, got %d: %s", w.Code, w.Body.String())
	}
	var createResp struct {
		Data struct {
			ID        string `json:"id"`
			Name      string `json:"name"`
			APIKey    string `json:"api_key"`
			KeyPrefix string `json:"key_prefix"`
			Status    string `json:"status"`
			Username  string `json:"username"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &createResp); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(createResp.Data.APIKey) {
		t.Fatalf("expected 32-char lowercase hex key, got %q", createResp.Data.APIKey)
	}
	if createResp.Data.Status != "active" || createResp.Data.Username != "admin" {
		t.Fatalf("unexpected created key metadata: %+v", createResp.Data)
	}

	// 3. 数据库仅保存哈希，列表接口绝不回传明文与哈希
	stored, err := repos.EmbyAPIKey.FindByID(createResp.Data.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.KeyHash == createResp.Data.APIKey || stored.KeyHash != model.HashEmbyAPIKey(createResp.Data.APIKey) {
		t.Fatalf("expected sha256 hash in db, got %q", stored.KeyHash)
	}

	w = doReq(http.MethodGet, "/api/admin/emby/api-keys", "", adminJWT)
	if w.Code != http.StatusOK {
		t.Fatalf("list keys expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), createResp.Data.APIKey) || strings.Contains(w.Body.String(), stored.KeyHash) {
		t.Fatalf("list endpoint leaked raw key or hash: %s", w.Body.String())
	}

	// 4. Emby 静态 API Key 绝对不能用于调用 Nowen 管理后台接口
	w = doReq(http.MethodGet, "/api/admin/emby/api-keys", "", createResp.Data.APIKey)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("emby api key must not authenticate admin api, got %d", w.Code)
	}

	// 5. 吊销与删除
	w = doReq(http.MethodPost, "/api/admin/emby/api-keys/"+createResp.Data.ID+"/revoke", "", adminJWT)
	if w.Code != http.StatusOK {
		t.Fatalf("revoke expected 200, got %d: %s", w.Code, w.Body.String())
	}
	w = doReq(http.MethodGet, "/api/admin/emby/api-keys", "", adminJWT)
	if !strings.Contains(w.Body.String(), `"status":"revoked"`) {
		t.Fatalf("expected revoked status in list, got: %s", w.Body.String())
	}

	w = doReq(http.MethodDelete, "/api/admin/emby/api-keys/"+createResp.Data.ID, "", adminJWT)
	if w.Code != http.StatusOK {
		t.Fatalf("delete expected 200, got %d: %s", w.Code, w.Body.String())
	}
	w = doReq(http.MethodGet, "/api/admin/emby/api-keys", "", adminJWT)
	if strings.Contains(w.Body.String(), createResp.Data.ID) {
		t.Fatalf("deleted key still present in list: %s", w.Body.String())
	}
}
