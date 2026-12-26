package handler

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/middleware"
	"github.com/nowen-video/nowen-video/internal/repository"
	"github.com/nowen-video/nowen-video/internal/service"
	"go.uber.org/zap"
)

const maxUploadDanmakuXMLBytes = 25 * 1024 * 1024 // 25MB

// DanmakuHandler exposes local & external bullet comments, bindings, XML import/export, batch matching, browser bridge, and admin settings.
type DanmakuHandler struct {
	danmakuService *service.DanmakuService
	settingRepo    *repository.SystemSettingRepo
	logger         *zap.SugaredLogger
}

func (h *DanmakuHandler) ListByMedia(c *gin.Context) {
	mediaID := c.Param("id")
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "0"))
	autoMatchRaw := strings.ToLower(strings.TrimSpace(c.DefaultQuery("auto_match", "")))
	autoMatch := autoMatchRaw == "1" || autoMatchRaw == "true"

	res, err := h.danmakuService.ListByMediaWithMeta(c.Request.Context(), mediaID, limit, autoMatch)
	if err != nil {
		h.logger.Debugf("获取弹幕失败: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "获取弹幕失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data":           res.Items,
		"total":          res.Total,
		"raw_total":      res.RawTotal,
		"binding":        res.Binding,
		"offset_seconds": res.OffsetSeconds,
		"auto_matched":   res.AutoMatched,
	})
}

func (h *DanmakuHandler) Create(c *gin.Context) {
	mediaID := c.Param("id")
	var req struct {
		Content  string  `json:"content" binding:"required"`
		Position float64 `json:"position"`
		Color    string  `json:"color"`
		Mode     string  `json:"mode"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请输入弹幕内容"})
		return
	}
	author := c.GetString("username")
	if author == "" {
		author = c.GetString("user_id")
	}
	item, err := h.danmakuService.CreateLocalDanmakuWithMode(mediaID, author, req.Content, req.Position, req.Color, req.Mode)
	if err != nil {
		if errors.Is(err, service.ErrDanmakuMagnetIgnored) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "ignored_magnet": true})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": item})
}

func (h *DanmakuHandler) AutoMatch(c *gin.Context) {
	mediaID := c.Param("id")
	var req struct {
		Force bool `json:"force"`
	}
	_ = c.ShouldBindJSON(&req)
	if !req.Force {
		req.Force = true // 手动调用匹配接口默认强制刷新
	}
	binding, err := h.danmakuService.AutoMatchMedia(c.Request.Context(), mediaID, req.Force)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   err.Error(),
			"binding": binding,
		})
		return
	}
	res, listErr := h.danmakuService.ListByMediaWithMeta(c.Request.Context(), mediaID, 0, false)
	if listErr != nil {
		c.JSON(http.StatusOK, gin.H{"binding": binding})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data":           res.Items,
		"total":          res.Total,
		"raw_total":      res.RawTotal,
		"binding":        res.Binding,
		"offset_seconds": res.OffsetSeconds,
	})
}

func (h *DanmakuHandler) Search(c *gin.Context) {
	keyword := strings.TrimSpace(c.Query("keyword"))
	if keyword == "" {
		keyword = strings.TrimSpace(c.Query("q"))
	}
	episode := strings.TrimSpace(c.Query("episode"))
	providerID := strings.TrimSpace(c.Query("provider_id"))

	items, err := h.danmakuService.SearchExternal(c.Request.Context(), keyword, episode, providerID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data":  items,
		"total": len(items),
	})
}

func (h *DanmakuHandler) Bind(c *gin.Context) {
	mediaID := c.Param("id")
	var req service.BindDanmakuRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请指定有效的弹幕源与分集 ID"})
		return
	}
	binding, err := h.danmakuService.BindEpisode(c.Request.Context(), mediaID, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	res, listErr := h.danmakuService.ListByMediaWithMeta(c.Request.Context(), mediaID, 0, false)
	if listErr != nil {
		c.JSON(http.StatusOK, gin.H{"binding": binding})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data":           res.Items,
		"total":          res.Total,
		"raw_total":      res.RawTotal,
		"binding":        res.Binding,
		"offset_seconds": res.OffsetSeconds,
	})
}

func (h *DanmakuHandler) UpdateOffset(c *gin.Context) {
	mediaID := c.Param("id")
	var req struct {
		OffsetSeconds float64 `json:"offset_seconds"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供有效的偏移秒数"})
		return
	}
	binding, err := h.danmakuService.UpdateOffset(mediaID, req.OffsetSeconds)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"binding":        binding,
		"offset_seconds": binding.OffsetSeconds,
	})
}

func (h *DanmakuHandler) ImportXML(c *gin.Context) {
	mediaID := c.Param("id")
	var (
		xmlData  []byte
		filename = "imported.xml"
		err      error
	)

	if file, header, fErr := c.Request.FormFile("file"); fErr == nil {
		defer file.Close()
		if header != nil && header.Filename != "" {
			filename = header.Filename
		}
		xmlData, err = io.ReadAll(io.LimitReader(file, maxUploadDanmakuXMLBytes+1))
	} else {
		if qName := strings.TrimSpace(c.Query("filename")); qName != "" {
			filename = qName
		}
		xmlData, err = io.ReadAll(io.LimitReader(c.Request.Body, maxUploadDanmakuXMLBytes+1))
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "读取 XML 文件失败"})
		return
	}
	if len(xmlData) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "XML 文件内容为空"})
		return
	}
	if len(xmlData) > maxUploadDanmakuXMLBytes {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "XML 文件过大（上限 25MB）"})
		return
	}

	binding, err := h.danmakuService.ImportXML(mediaID, filename, xmlData)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	res, listErr := h.danmakuService.ListByMediaWithMeta(c.Request.Context(), mediaID, 0, false)
	if listErr != nil {
		c.JSON(http.StatusOK, gin.H{"binding": binding})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data":           res.Items,
		"total":          res.Total,
		"raw_total":      res.RawTotal,
		"binding":        res.Binding,
		"offset_seconds": res.OffsetSeconds,
	})
}

func (h *DanmakuHandler) ExportXML(c *gin.Context) {
	mediaID := c.Param("id")
	filename, data, err := h.danmakuService.ExportXML(c.Request.Context(), mediaID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "导出弹幕 XML 失败"})
		return
	}
	escaped := url.PathEscape(filename)
	c.Header("Content-Type", "application/xml; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="danmaku.xml"; filename*=UTF-8''%s`, escaped))
	c.Data(http.StatusOK, "application/xml; charset=utf-8", data)
}

func (h *DanmakuHandler) Unbind(c *gin.Context) {
	mediaID := c.Param("id")
	if err := h.danmakuService.ClearExternal(mediaID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "清除弹幕绑定失败"})
		return
	}
	res, listErr := h.danmakuService.ListByMediaWithMeta(c.Request.Context(), mediaID, 0, false)
	if listErr != nil {
		c.JSON(http.StatusOK, gin.H{"message": "已清除外部弹幕绑定"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data":           res.Items,
		"total":          res.Total,
		"raw_total":      res.RawTotal,
		"binding":        nil,
		"offset_seconds": 0,
	})
}

// ==================== 管理员弹幕源设置 ====================

func (h *DanmakuHandler) GetSettings(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"data": h.danmakuService.GetDanmakuSettings(),
	})
}

func (h *DanmakuHandler) UpdateSettings(c *gin.Context) {
	var req service.DanmakuSettingsUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "弹幕配置参数无效"})
		return
	}
	saved, err := h.danmakuService.SaveDanmakuSettings(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"message": "弹幕源配置已保存",
		"data":    saved,
	})
}

func (h *DanmakuHandler) TestProvider(c *gin.Context) {
	var req service.DanmakuProviderInput
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "弹幕源测试参数无效"})
		return
	}
	res, err := h.danmakuService.TestDanmakuProvider(c.Request.Context(), req)
	if err != nil && res.Message == "" {
		res.Message = err.Error()
	}
	c.JSON(http.StatusOK, gin.H{
		"data": res,
	})
}

// ==================== 整季 / 批量弹幕预匹配 ====================

func (h *DanmakuHandler) BatchMatchSeries(c *gin.Context) {
	seriesID := c.Param("id")
	var req struct {
		Force bool `json:"force"`
	}
	_ = c.ShouldBindJSON(&req)

	res, err := h.danmakuService.BatchMatchSeries(c.Request.Context(), seriesID, req.Force)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data": res,
	})
}

func (h *DanmakuHandler) BatchMatch(c *gin.Context) {
	var req struct {
		MediaIDs []string `json:"media_ids" binding:"required"`
		Force    bool     `json:"force"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.MediaIDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供至少一个 media_id"})
		return
	}
	res, err := h.danmakuService.BatchMatchMediaIDs(c.Request.Context(), req.MediaIDs, req.Force)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data": res,
	})
}

// ==================== 浏览器扩展通用弹幕直采桥接 ====================

func (h *DanmakuHandler) extractExtensionAPIKey(c *gin.Context) string {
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

// BrowserBridgeAuth 允许浏览器扩展使用同一把长期 API 令牌（nvext_...）或管理员 JWT 调用通用弹幕直采接口。
func (h *DanmakuHandler) BrowserBridgeAuth(jwtMiddleware gin.HandlerFunc) gin.HandlerFunc {
	adminOnly := middleware.AdminOnly()
	return func(c *gin.Context) {
		if rawKey := h.extractExtensionAPIKey(c); rawKey != "" {
			if h.settingRepo == nil {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "扩展 API 令牌未启用"})
				return
			}
			storedHash, _ := h.settingRepo.Get(javBrowserKeyHashSetting)
			storedHash = strings.TrimSpace(storedHash)
			if storedHash == "" {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "扩展 API 令牌未启用，请在 Nowen Video 后台重新生成"})
				return
			}
			gotHash := hashBrowserAPIKey(rawKey)
			if subtle.ConstantTimeCompare([]byte(gotHash), []byte(storedHash)) != 1 {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "扩展 API 令牌无效或已重置"})
				return
			}
			ownerID, _ := h.settingRepo.Get(javBrowserKeyOwnerSetting)
			if strings.TrimSpace(ownerID) == "" {
				ownerID = "browser-extension"
			}
			c.Set("user_id", strings.TrimSpace(ownerID))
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

func (h *DanmakuHandler) BrowserMediaSearch(c *gin.Context) {
	q := strings.TrimSpace(c.Query("q"))
	if q == "" {
		q = strings.TrimSpace(c.Query("keyword"))
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	items, total, err := h.danmakuService.SearchMediaForBrowser(q, page, size)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "搜索库内影片失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data":  items,
		"total": total,
		"page":  page,
	})
}

func (h *DanmakuHandler) BrowserImport(c *gin.Context) {
	var req service.BrowserDanmakuImportRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "弹幕回填请求格式无效"})
		return
	}
	binding, imported, err := h.danmakuService.ImportBrowserDanmaku(c.Request.Context(), req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"message":  fmt.Sprintf("已成功导入 %d 条弹幕", imported),
		"imported": imported,
		"binding":  binding,
	})
}
