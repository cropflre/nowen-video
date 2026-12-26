package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestDesktopRuntimeTokenGuard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(DesktopRuntimeTokenGuardWithToken(true, "secret-token-123"))
	r.GET("/api/health", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/api/stream/m1/direct", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/api/subtitle/external", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/api/media/m1/poster", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/api/auth/status", func(c *gin.Context) { c.Status(http.StatusOK) })

	// 1. /api/health & stream & subtitle & poster 放行
	for _, path := range []string{"/api/health", "/api/stream/m1/direct", "/api/subtitle/external", "/api/media/m1/poster"} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 for bypass path %s, got %d", path, w.Code)
		}
	}

	// 2. 普通 API 无令牌返回 403
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/auth/status", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without token, got %d", w.Code)
	}

	// 3. 携带正确头返回 200
	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/api/auth/status", nil)
	req2.Header.Set(DesktopRuntimeTokenHeader, "secret-token-123")
	r.ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid header, got %d", w2.Code)
	}
}
