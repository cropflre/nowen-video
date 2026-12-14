package handler

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/service"
)

func (h *JavHandler) BrowserDanmakuRebuild(c *gin.Context) {
	if h.danmaku == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "弹幕服务未启用"})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	var req service.JavDanmakuRebuildRequest
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.MediaID) == "" || len(req.Reviews) > 200 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "操作参数无效，每次最多提交 200 条短评"})
		return
	}
	switch req.Action {
	case "preview", "apply", "undo", "status":
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "不支持的弹幕操作"})
		return
	}
	result, err := h.danmaku.ProcessJavDanmakuRebuild(c.Request.Context(), req)
	if err == nil {
		c.JSON(http.StatusOK, gin.H{"data": result})
		return
	}
	switch {
	case errors.Is(err, service.ErrJavDanmakuConflict):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	case errors.Is(err, service.ErrJavDanmakuEmpty), errors.Is(err, service.ErrJavDanmakuPartial), errors.Is(err, service.ErrJavDanmakuTarget):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	default:
		if h.logger != nil {
			h.logger.Warnf("处理 JavDB 弹幕重建失败: %v", err)
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "弹幕操作失败，未修改现有记录"})
	}
}
