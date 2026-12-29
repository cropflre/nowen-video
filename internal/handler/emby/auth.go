package emby

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/nowen-video/nowen-video/internal/middleware"
)

// EmbyAuthHeader 解析 X-Emby-Authorization / Authorization 头中的 MediaBrowser 参数。
// 格式示例：
//
//	MediaBrowser Client="Infuse-Direct", Device="iPhone", DeviceId="xxx",
//	             Version="7.6.4", Token="abcdef"
type EmbyAuthHeader struct {
	Client   string
	Device   string
	DeviceId string
	Version  string
	Token    string
	UserId   string
}

// parseEmbyAuthHeader 解析 MediaBrowser 风格的 KV header。
// 兼容无前缀（纯 K="V" 列表）和带 "MediaBrowser" 前缀的格式。
func parseEmbyAuthHeader(raw string) EmbyAuthHeader {
	h := EmbyAuthHeader{}
	if raw == "" {
		return h
	}
	// 去掉 MediaBrowser / Emby / Jellyfin 前缀（大小写不敏感）
	raw = strings.TrimSpace(raw)
	lower := strings.ToLower(raw)
	switch {
	case strings.HasPrefix(lower, "mediabrowser "):
		raw = strings.TrimSpace(raw[len("mediabrowser "):])
	case strings.HasPrefix(lower, "emby "):
		raw = strings.TrimSpace(raw[len("emby "):])
	case strings.HasPrefix(lower, "jellyfin "):
		raw = strings.TrimSpace(raw[len("jellyfin "):])
	}

	// 解析逗号分隔的 Key="Value"（Value 内可含空格，但通常不含引号或逗号）
	for _, part := range splitCSVRespectingQuotes(raw) {
		eq := strings.IndexByte(part, '=')
		if eq < 0 {
			continue
		}
		k := strings.TrimSpace(part[:eq])
		v := strings.TrimSpace(part[eq+1:])
		// 去掉引号
		v = strings.Trim(v, "\"'")
		switch strings.ToLower(k) {
		case "client":
			h.Client = v
		case "device":
			h.Device = v
		case "deviceid":
			h.DeviceId = v
		case "version":
			h.Version = v
		case "token":
			h.Token = v
		case "userid":
			h.UserId = v
		}
	}
	return h
}

// extractAuthHeader 合并解析 Emby 客户端标识头：
// 同时兼容 X-Emby-Authorization / Authorization（MediaBrowser/Emby 风格）
// 以及 Emby 4.7+ / 第三方客户端常用的独立 Header 与 Query 参数。
func extractAuthHeader(c *gin.Context) EmbyAuthHeader {
	var merged EmbyAuthHeader
	if c == nil || c.Request == nil {
		return merged
	}
	merge := func(src EmbyAuthHeader) {
		if merged.Client == "" {
			merged.Client = src.Client
		}
		if merged.Device == "" {
			merged.Device = src.Device
		}
		if merged.DeviceId == "" {
			merged.DeviceId = src.DeviceId
		}
		if merged.Version == "" {
			merged.Version = src.Version
		}
		if merged.Token == "" {
			merged.Token = src.Token
		}
		if merged.UserId == "" {
			merged.UserId = src.UserId
		}
	}
	for _, hdr := range []string{"X-Emby-Authorization", "Authorization"} {
		if v := c.GetHeader(hdr); v != "" {
			merge(parseEmbyAuthHeader(v))
		}
	}
	// 独立 Header（Emby 4.7+/4.8+ 及 Hills/Yamby/VidHub/SenPlayer/Tsukimi 等常用）
	merge(EmbyAuthHeader{
		Client:   c.GetHeader("X-Emby-Client"),
		Device:   c.GetHeader("X-Emby-Device-Name"),
		DeviceId: c.GetHeader("X-Emby-Device-Id"),
		Version:  c.GetHeader("X-Emby-Client-Version"),
	})
	if merged.Version == "" {
		merged.Version = c.GetHeader("X-Application-Version")
	}
	// Query 兜底（部分播放器/WebSocket/下载请求通过 query 传客户端信息）
	merge(EmbyAuthHeader{
		Client:   queryInsensitive(c, "X-Emby-Client", "Client"),
		Device:   queryInsensitive(c, "X-Emby-Device-Name", "Device"),
		DeviceId: queryInsensitive(c, "X-Emby-Device-Id", "DeviceId"),
		Version:  queryInsensitive(c, "X-Emby-Client-Version", "Version"),
	})
	return merged
}

// queryInsensitive 大小写不敏感地按优先级读取 query 参数。
func queryInsensitive(c *gin.Context, keys ...string) string {
	if c == nil || c.Request == nil {
		return ""
	}
	// 快路径：精确匹配
	for _, k := range keys {
		if v := c.Query(k); v != "" {
			return v
		}
	}
	values := c.Request.URL.Query()
	if len(values) == 0 {
		return ""
	}
	for _, want := range keys {
		for k, vs := range values {
			if strings.EqualFold(k, want) && len(vs) > 0 && vs[0] != "" {
				return vs[0]
			}
		}
	}
	return ""
}

// splitCSVRespectingQuotes 按逗号切分，但跳过引号内部的逗号。
func splitCSVRespectingQuotes(s string) []string {
	var out []string
	var cur strings.Builder
	inQuote := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '"':
			inQuote = !inQuote
			cur.WriteByte(c)
		case ',':
			if inQuote {
				cur.WriteByte(c)
			} else {
				out = append(out, strings.TrimSpace(cur.String()))
				cur.Reset()
			}
		default:
			cur.WriteByte(c)
		}
	}
	if cur.Len() > 0 {
		out = append(out, strings.TrimSpace(cur.String()))
	}
	return out
}

// extractToken 从请求中按优先级提取 Emby 客户端 Token：
//  1. X-Emby-Token（最常见）
//  2. X-MediaBrowser-Token
//  3. X-Emby-Authorization / Authorization 头中的 Token="..."
//  4. api_key / ApiKey 查询参数
//  5. X-Emby-ApiKey header
//
// 同时返回解析出的 EmbyAuthHeader，用于日志与会话建档。
func extractToken(c *gin.Context) (string, EmbyAuthHeader) {
	ah := extractAuthHeader(c)
	if t := strings.TrimSpace(c.GetHeader("X-Emby-Token")); t != "" {
		return t, ah
	}
	if t := strings.TrimSpace(c.GetHeader("X-MediaBrowser-Token")); t != "" {
		return t, ah
	}
	if ah.Token != "" {
		return ah.Token, ah
	}
	// 兼容 Authorization: Bearer <token>（部分第三方 Jellyfin/Emby 客户端）
	if authz := strings.TrimSpace(c.GetHeader("Authorization")); len(authz) > 7 && strings.EqualFold(authz[:7], "Bearer ") {
		if t := strings.TrimSpace(authz[7:]); t != "" {
			return t, ah
		}
	}

	// Query 参数（大小写不敏感，覆盖 api_key / ApiKey / X-Emby-Token / Token）
	if t := strings.TrimSpace(queryInsensitive(c, "api_key", "ApiKey", "X-Emby-Token", "Token", "access_token")); t != "" {
		return t, ah
	}
	if t := strings.TrimSpace(c.GetHeader("X-Emby-ApiKey")); t != "" {
		return t, ah
	}
	return "", ah
}

// EmbyAPIKeyIdentity 表示通过静态 Emby API 密钥解析出的用户与客户端身份。
type EmbyAPIKeyIdentity struct {
	KeyID    string
	AppName  string
	UserID   string
	Username string
	Role     string
}

// APIKeyAuthFunc 校验静态 Emby API 密钥，成功时返回绑定的用户身份。
type APIKeyAuthFunc func(rawKey, clientIP string) (*EmbyAPIKeyIdentity, bool)

// EmbyAuth 是对 Emby/Infuse 客户端的认证中间件。
// 复用 nowen 自身的 JWT 令牌体系——客户端通过 /Users/AuthenticateByName 拿到的就是 JWT，
// 之后所有请求都用这个 JWT 当 Emby Token 即可。
//
// 成功时写入 context：
//   - user_id:   nowen 用户 UUID
//   - username:  用户名
//   - role:      admin / user
//   - emby_client / emby_device / emby_device_id / emby_version: 客户端标识
func EmbyAuth(secret string) gin.HandlerFunc {
	return EmbyAuthWithAPIKey(secret, nil, nil, nil)
}

// EmbyAuthWithValidator 保留 Emby 的 token 传递格式，同时复用主服务的账号撤销校验。
func EmbyAuthWithValidator(secret string, validator middleware.TokenVersionProvider, sessions ...middleware.DeviceSessionProvider) gin.HandlerFunc {
	var deviceValidator middleware.DeviceSessionProvider
	if len(sessions) > 0 {
		deviceValidator = sessions[0]
	}
	return EmbyAuthWithAPIKey(secret, validator, deviceValidator, nil)
}

// EmbyAuthWithAPIKey 同时兼容登录 JWT 与持久化的静态 Emby API 密钥（如 MoviePilot 接入）。
func EmbyAuthWithAPIKey(
	secret string,
	validator middleware.TokenVersionProvider,
	deviceValidator middleware.DeviceSessionProvider,
	apiKeyAuth APIKeyAuthFunc,
) gin.HandlerFunc {
	var sessions []middleware.DeviceSessionProvider
	if deviceValidator != nil {
		sessions = []middleware.DeviceSessionProvider{deviceValidator}
	}
	return func(c *gin.Context) {
		tokenStr, ah := extractToken(c)
		if tokenStr == "" {
			abortEmbyUnauthorized(c, "No token supplied")
			return
		}

		// 1. 若形似 JWT（三段式），先按 JWT 解析；失败时如非标准 JWT 或配置了静态 Key 则尝试静态 API Key。
		if strings.Count(tokenStr, ".") == 2 {
			claims := &middleware.Claims{}
			token, err := jwt.ParseWithClaims(tokenStr, claims, func(token *jwt.Token) (interface{}, error) {
				return []byte(secret), nil
			}, jwt.WithValidMethods([]string{"HS256"}))
			if err == nil && token.Valid {
				if !validateEmbyClaims(c, claims, validator, sessions...) {
					return
				}
				c.Set("device_session_id", claims.SessionID)
				c.Set("user_id", claims.UserID)
				c.Set("username", claims.Username)
				c.Set("role", claims.Role)
				c.Set("auth_type", "jwt")
				c.Set("emby_client", ah.Client)
				c.Set("emby_device", ah.Device)
				c.Set("emby_device_id", ah.DeviceId)
				c.Set("emby_version", ah.Version)
				c.Next()
				return
			}
		}

		// 2. 尝试静态 Emby API 密钥（32 位 hex，支持 ?api_key= / X-Emby-Token / X-MediaBrowser-Token / X-Emby-ApiKey 等）
		if apiKeyAuth != nil {
			if ident, ok := apiKeyAuth(tokenStr, c.ClientIP()); ok && ident != nil {
				clientName := ah.Client
				if clientName == "" {
					clientName = ident.AppName
				}
				c.Set("user_id", ident.UserID)
				c.Set("username", ident.Username)
				c.Set("role", ident.Role)
				c.Set("auth_type", "emby_api_key")
				c.Set("emby_api_key_id", ident.KeyID)
				c.Set("emby_client", clientName)
				c.Set("emby_device", ah.Device)
				c.Set("emby_device_id", ah.DeviceId)
				c.Set("emby_version", ah.Version)
				c.Next()
				return
			}
		}

		abortEmbyUnauthorized(c, "Invalid or expired token")
	}
}

func validateEmbyClaims(c *gin.Context, claims *middleware.Claims, validator middleware.TokenVersionProvider, sessions ...middleware.DeviceSessionProvider) bool {
	if !middleware.ValidateDeviceClaims(c, claims, sessions...) {
		return false
	}
	if validator == nil {
		return true
	}
	version, disabled, err := validator(claims.UserID)
	if err != nil || disabled || claims.TokenVersion < version {
		abortEmbyUnauthorized(c, "User unavailable or token revoked")
		return false
	}
	return true
}

// abortEmbyUnauthorized 返回符合 Emby 客户端期望的 401。
// Emby 客户端在遇到 401 时会自动跳到登录页重试，因此这里不能返回 HTML 错误页。
func abortEmbyUnauthorized(c *gin.Context, reason string) {
	c.Header("X-Application-Error-Code", "Unauthorized")
	c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
		"Error":   "Unauthorized",
		"Message": reason,
	})
}

// EmbyCORS 针对 Emby 客户端（Web UI / 某些桌面端）输出额外的 CORS 头。
// Infuse/iOS/Android 原生客户端不走浏览器同源，因此这里主要给 Web 客户端用。
// 与项目已有的全局 CORS 中间件叠加时只需要补齐 Emby 自定义 Header。
func EmbyCORS() gin.HandlerFunc {
	// Emby Web / Jellyfin Web 会发这些自定义 Header
	allowHeaders := strings.Join([]string{
		"Content-Type",
		"Authorization",
		"Range",
		"X-Application-Version",
		"X-Emby-Authorization",
		"X-Emby-Token",
		"X-Emby-ApiKey",
		"X-Emby-Client",
		"X-Emby-Client-Version",
		"X-Emby-Device-Id",
		"X-Emby-Device-Name",
		"X-Emby-Language",
		"X-MediaBrowser-Token",
	}, ", ")
	exposeHeaders := strings.Join([]string{
		"Content-Length",
		"Content-Range",
		"Accept-Ranges",
		"ETag",
		"Last-Modified",
		"X-Application-Error-Code",
	}, ", ")

	return func(c *gin.Context) {
		// 仅当请求来自浏览器（带 Origin）时输出 CORS 头；否则不干扰原生客户端。
		if origin := c.GetHeader("Origin"); origin != "" {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Access-Control-Allow-Credentials", "true")
			c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, HEAD, OPTIONS")
			c.Header("Access-Control-Allow-Headers", allowHeaders)
			c.Header("Access-Control-Expose-Headers", exposeHeaders)
			c.Header("Access-Control-Max-Age", "86400")
			c.Header("Vary", "Origin")
		}
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

// getIntQuery 从 query 中读取整数参数（大小写不敏感），缺省返回 def。
func getIntQuery(c *gin.Context, key string, def int) int {
	s := queryInsensitive(c, key)
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}
