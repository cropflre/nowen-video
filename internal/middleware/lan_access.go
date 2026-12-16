package middleware

import (
	"net"
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/gin-gonic/gin"
)

var lanAccessAllowed atomic.Bool

func init() {
	// 默认开启，兼容 NAS / Docker / 局域网移动设备访问。
	lanAccessAllowed.Store(true)
}

// SetLANAccessAllowed 动态切换是否允许局域网设备访问（立即生效，无需重启）。
func SetLANAccessAllowed(allowed bool) {
	lanAccessAllowed.Store(allowed)
}

// IsLANAccessAllowed 返回当前是否允许局域网设备访问。
func IsLANAccessAllowed() bool {
	return lanAccessAllowed.Load()
}

// IsLoopbackRequest 判断 HTTP 请求的直连对端是否来自本机回环地址。
func IsLoopbackRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	remote := strings.TrimSpace(r.RemoteAddr)
	if remote == "" {
		return false
	}
	host := remote
	if h, _, err := net.SplitHostPort(remote); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// LANAccessGuard 在关闭「允许局域网设备访问」时拒绝非本机回环请求。
func LANAccessGuard() gin.HandlerFunc {
	return func(c *gin.Context) {
		if lanAccessAllowed.Load() || IsLoopbackRequest(c.Request) {
			c.Next()
			return
		}
		if strings.HasPrefix(c.Request.URL.Path, "/api/") {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"error": "已关闭局域网设备访问，请在本机（localhost）访问或在设置中开启局域网访问",
				"code":  "lan_access_disabled",
			})
			return
		}
		c.AbortWithStatus(http.StatusForbidden)
	}
}
