package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestLANAccessGuard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	defer SetLANAccessAllowed(true)

	r := gin.New()
	r.Use(LANAccessGuard())
	r.GET("/api/ping", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	// 默认允许局域网请求
	SetLANAccessAllowed(true)
	req := httptest.NewRequest(http.MethodGet, "/api/ping", nil)
	req.RemoteAddr = "192.168.1.50:54321"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("LAN request with allow=true got %d, want 200", w.Code)
	}

	// 关闭后拦截非本机请求，但放行本机回环请求
	SetLANAccessAllowed(false)

	reqLAN := httptest.NewRequest(http.MethodGet, "/api/ping", nil)
	reqLAN.RemoteAddr = "192.168.1.50:54321"
	wLAN := httptest.NewRecorder()
	r.ServeHTTP(wLAN, reqLAN)
	if wLAN.Code != http.StatusForbidden {
		t.Fatalf("LAN request with allow=false got %d, want 403", wLAN.Code)
	}

	reqLocal := httptest.NewRequest(http.MethodGet, "/api/ping", nil)
	reqLocal.RemoteAddr = "127.0.0.1:54321"
	wLocal := httptest.NewRecorder()
	r.ServeHTTP(wLocal, reqLocal)
	if wLocal.Code != http.StatusOK {
		t.Fatalf("Loopback request with allow=false got %d, want 200", wLocal.Code)
	}
}
