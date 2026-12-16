package handler

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/middleware"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/service"
	"github.com/nowen-video/nowen-video/internal/version"
	"gorm.io/gorm/clause"
)

const (
	javBrowserKeyHashSetting    = "jav_browser_api_token_hash"
	javBrowserKeyPreviewSetting = "jav_browser_api_token_preview"
	javBrowserKeyOwnerSetting   = "jav_browser_api_token_owner"
	javBrowserKeyCreatedSetting = "jav_browser_api_token_created_at"
	javBrowserKeyPrefix         = "nvext_"
)

// BrowserBridgeCORS 允许浏览器扩展（chrome-extension / moz-extension）与本机调试页面跨域访问扩展桥接 API。
func BrowserBridgeCORS() gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := strings.TrimSpace(c.GetHeader("Origin"))
		if origin != "" {
			lower := strings.ToLower(origin)
			if strings.HasPrefix(lower, "chrome-extension://") ||
				strings.HasPrefix(lower, "moz-extension://") ||
				strings.HasPrefix(lower, "safari-web-extension://") ||
				strings.HasPrefix(lower, "http://localhost") ||
				strings.HasPrefix(lower, "http://127.0.0.1") {
				c.Header("Access-Control-Allow-Origin", origin)
				c.Header("Vary", "Origin")
				c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
				c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Nowen-Ext-Token")
			}
		}
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

func hashBrowserAPIKey(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:])
}

func (h *JavHandler) getSettingValue(key string) string {
	if h == nil || h.db == nil {
		return ""
	}
	var s model.SystemSetting
	if err := h.db.Where("key = ?", key).First(&s).Error; err != nil {
		return ""
	}
	return strings.TrimSpace(s.Value)
}

func (h *JavHandler) setSettingValue(key, val string) error {
	now := time.Now()
	return h.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.Assignments(map[string]any{"value": val, "updated_at": now}),
	}).Create(&model.SystemSetting{Key: key, Value: val, UpdatedAt: now}).Error
}

func (h *JavHandler) extractExtensionAPIKey(c *gin.Context) string {
	if extTok := strings.TrimSpace(c.GetHeader("X-Nowen-Ext-Token")); strings.HasPrefix(extTok, javBrowserKeyPrefix) {
		return extTok
	}
	auth := strings.TrimSpace(c.GetHeader("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		tok := strings.TrimSpace(auth[7:])
		if strings.HasPrefix(tok, javBrowserKeyPrefix) {
			return tok
		}
	}
	return ""
}

// BrowserBridgeAuth 同时支持 JavBoss 风格长期 API 令牌（nvext_...）与管理员 JWT。
func (h *JavHandler) BrowserBridgeAuth(jwtMiddleware gin.HandlerFunc) gin.HandlerFunc {
	adminOnly := middleware.AdminOnly()
	return func(c *gin.Context) {
		if rawKey := h.extractExtensionAPIKey(c); rawKey != "" {
			storedHash := h.getSettingValue(javBrowserKeyHashSetting)
			if storedHash == "" {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "扩展 API 令牌未启用，请在 Nowen Video 后台重新生成"})
				return
			}
			gotHash := hashBrowserAPIKey(rawKey)
			if subtle.ConstantTimeCompare([]byte(gotHash), []byte(storedHash)) != 1 {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "扩展 API 令牌无效或已重置"})
				return
			}
			ownerID := h.getSettingValue(javBrowserKeyOwnerSetting)
			if ownerID == "" {
				ownerID = "browser-extension"
			}
			c.Set("user_id", ownerID)
			c.Set("role", "admin")
			c.Next()
			return
		}
		jwtMiddleware(c)
		if c.IsAborted() {
			return
		}
		adminOnly(c)
	}
}

// GetBrowserAPIKey 查询扩展 API 令牌状态（脱敏预览，不回显明文）。
func (h *JavHandler) GetBrowserAPIKey(c *gin.Context) {
	hash := h.getSettingValue(javBrowserKeyHashSetting)
	c.JSON(http.StatusOK, gin.H{
		"data": gin.H{
			"configured": hash != "",
			"preview":    h.getSettingValue(javBrowserKeyPreviewSetting),
			"created_at": h.getSettingValue(javBrowserKeyCreatedSetting),
		},
	})
}

// RotateBrowserAPIKey 生成或重置长期浏览器扩展 API 令牌（仅此次返回明文，参考 JavBoss 全局设置）。
func (h *JavHandler) RotateBrowserAPIKey(c *gin.Context) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "生成随机令牌失败"})
		return
	}
	plain := javBrowserKeyPrefix + hex.EncodeToString(raw)
	preview := plain[:12] + "..." + plain[len(plain)-6:]
	nowStr := time.Now().Format(time.RFC3339)
	ownerID := c.GetString("user_id")

	for k, v := range map[string]string{
		javBrowserKeyHashSetting:    hashBrowserAPIKey(plain),
		javBrowserKeyPreviewSetting: preview,
		javBrowserKeyOwnerSetting:   ownerID,
		javBrowserKeyCreatedSetting: nowStr,
	} {
		if err := h.setSettingValue(k, v); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "保存扩展令牌失败: " + err.Error()})
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"data": gin.H{
			"token":      plain,
			"preview":    preview,
			"created_at": nowStr,
		},
	})
}

// RevokeBrowserAPIKey 吊销当前浏览器扩展 API 令牌。
func (h *JavHandler) RevokeBrowserAPIKey(c *gin.Context) {
	keys := []string{
		javBrowserKeyHashSetting,
		javBrowserKeyPreviewSetting,
		javBrowserKeyOwnerSetting,
		javBrowserKeyCreatedSetting,
	}
	if err := h.db.Where("key IN ?", keys).Delete(&model.SystemSetting{}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "吊销扩展令牌失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "已吊销浏览器扩展 API 令牌"})
}

// BrowserPing 供浏览器扩展「测试连接」按钮校验连通性与媒体库统计。
func (h *JavHandler) BrowserPing(c *gin.Context) {
	var worksCount, libCount, idolsCount int64
	javLibs := service.JavLibraryIDs(h.db)
	_ = h.db.Model(&model.Library{}).Where("LOWER(content_mode) = 'jav'").Count(&libCount).Error
	_ = h.db.Model(&model.JavWork{}).Where("library_id IN (?)", javLibs).Count(&worksCount).Error
	_ = h.db.Table("media_people mp").
		Joins("JOIN media m ON m.id = mp.media_id AND m.deleted_at IS NULL").
		Where("mp.role = 'actor' AND m.library_id IN (?)", javLibs).
		Distinct("mp.person_id").
		Count(&idolsCount).Error

	c.JSON(http.StatusOK, gin.H{
		"data": gin.H{
			"ok":              true,
			"server_name":     "Nowen Video",
			"version":         version.Version,
			"libraries_count": libCount,
			"works_count":     worksCount,
			"idols_count":     idolsCount,
		},
	})
}

// BrowserOwnedBatch 批量查询一组番号是否已被 Nowen Video 收录（供 JavDB/JavBus 列表页批量贴「已拥有」绿标）。
func (h *JavHandler) BrowserOwnedBatch(c *gin.Context) {
	var req struct {
		Codes    []string `json:"codes" binding:"required"`
		LiveOnly bool     `json:"live_only"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供 codes 数组"})
		return
	}
	if len(req.Codes) > 200 {
		req.Codes = req.Codes[:200]
	}
	normToRaw := map[string][]string{}
	norms := make([]string, 0, len(req.Codes))
	seen := map[string]bool{}
	for _, raw := range req.Codes {
		norm := service.NormalizeJavCode(raw)
		if norm == "" {
			continue
		}
		normToRaw[norm] = append(normToRaw[norm], raw)
		if !seen[norm] {
			seen[norm] = true
			norms = append(norms, norm)
		}
	}
	if req.LiveOnly {
		h.browserOwnedLive(c, norms, normToRaw)
		return
	}
	owned := map[string]gin.H{}
	if len(norms) > 0 {
		var rows []struct {
			CanonicalCode string
			WorkID        string
			MediaID       string
			Count         int64
		}
		_ = h.db.Table("jav_works w").
			Joins("LEFT JOIN jav_work_files wf ON wf.work_id = w.id AND wf.ignored = 0").
			Select("w.canonical_code, MIN(w.id) AS work_id, MIN(COALESCE(wf.media_id,'')) AS media_id, COUNT(DISTINCT w.id) AS count").
			Where("w.canonical_code IN ? AND w.library_id IN (?)", norms, service.JavLibraryIDs(h.db)).
			Group("w.canonical_code").
			Scan(&rows).Error
		for _, r := range rows {
			entry := gin.H{
				"owned":    true,
				"code":     r.CanonicalCode,
				"work_id":  r.WorkID,
				"media_id": r.MediaID,
				"count":    r.Count,
			}
			owned[r.CanonicalCode] = entry
			for _, raw := range normToRaw[r.CanonicalCode] {
				owned[strings.ToUpper(strings.TrimSpace(raw))] = entry
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"owned": owned}})
}

// BrowserIdols 返回可供扩展搜索和选择回填目标的女优列表。
func (h *JavHandler) BrowserIdols(c *gin.Context) {
	if h.catalog == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "目录服务不可用"})
		return
	}
	q := strings.TrimSpace(c.Query("q"))
	res, err := h.catalog.ListIdolsWithFacets(c.Request.Context(), service.JavIdolsFilter{
		UserID: c.GetString("user_id"),
		Query:  q,
		Page:   1,
		Size:   50,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res.Items, "total": res.Total})
}

// BrowserImportIdol 接收浏览器扩展从 Minnano-AV / JavDB / JavBus / AV-Wiki / 中文维基采集的女优档案与 base64 头像并落库。
func (h *JavHandler) BrowserImportIdol(c *gin.Context) {
	if h.assets == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "资产服务不可用"})
		return
	}
	var req service.BrowserIdolImportInput
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "女优回填参数无效: " + err.Error()})
		return
	}
	res, err := h.assets.ImportBrowserIdolProfile(c.Request.Context(), req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}
