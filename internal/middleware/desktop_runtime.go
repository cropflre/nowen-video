package middleware

import (
	"crypto/subtle"
	"net/http"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
)

const DesktopRuntimeTokenHeader = "X-Nowen-Desktop-Token"

func isDesktopRuntimeEnabled() bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv("NOWEN_DESKTOP_RUNTIME")))
	return v == "1" || v == "true" || v == "yes"
}

func isDesktopTokenBypassPath(method, path string) bool {
	if method == http.MethodOptions {
		return true
	}
	if !strings.HasPrefix(path, "/api/") {
		return true
	}
	if path == "/api/health" || path == "/api/ws" {
		return true
	}
	// 放行流媒体、字幕、图片与 HLS 子请求（这些由 <img>/<video>/libmpv 直接拉取，
	// 已有独立的 JWT/短票据或只读资源控制，不能因自定义头破坏播放链路）。
	if strings.HasPrefix(path, "/api/stream/") ||
		strings.HasPrefix(path, "/api/subtitle/") ||
		strings.HasPrefix(path, "/api/subtitles/") ||
		strings.HasPrefix(path, "/api/images/") ||
		strings.HasPrefix(path, "/api/artwork/") {
		return true
	}
	if method == http.MethodGet || method == http.MethodHead {
		for _, suffix := range []string{
			"/poster",
			"/backdrop",
			"/thumb",
			"/thumbnail",
			"/sprite",
			"/preview",
			"/photo",
			"/avatar",
			".vtt",
			".m3u8",
			".ts",
			".jpg",
			".jpeg",
			".png",
			".webp",
		} {
			if strings.HasSuffix(path, suffix) {
				return true
			}
		}
	}
	return false
}

// DesktopRuntimeTokenGuard 在 Desktop 内嵌运行时校验受信任的 Tauri 宿主握手令牌。
// 非 Desktop Runtime 模式或未配置 NOWEN_DESKTOP_RUNTIME_TOKEN 时为透明放行。
func DesktopRuntimeTokenGuard() gin.HandlerFunc {
	return DesktopRuntimeTokenGuardWithToken(
		isDesktopRuntimeEnabled(),
		strings.TrimSpace(os.Getenv("NOWEN_DESKTOP_RUNTIME_TOKEN")),
	)
}

func DesktopRuntimeTokenGuardWithToken(enabled bool, expectedToken string) gin.HandlerFunc {
	expected := []byte(expectedToken)
	return func(c *gin.Context) {
		if !enabled || len(expected) == 0 {
			c.Next()
			return
		}
		if isDesktopTokenBypassPath(c.Request.Method, c.Request.URL.Path) {
			c.Next()
			return
		}
		provided := strings.TrimSpace(c.GetHeader(DesktopRuntimeTokenHeader))
		if provided == "" {
			provided = strings.TrimSpace(c.Query("desktop_token"))
		}
		if len(provided) == len(expected) && subtle.ConstantTimeCompare([]byte(provided), expected) == 1 {
			c.Next()
			return
		}
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
			"error": "缺少或无效的桌面运行时握手令牌",
			"code":  "DESKTOP_RUNTIME_TOKEN_INVALID",
		})
	}
}
