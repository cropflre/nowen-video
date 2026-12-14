package handler

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/service"
	"go.uber.org/zap"
)

// DanmakuHandler exposes local bullet comments (external short reviews + media comments + live danmaku).
type DanmakuHandler struct {
	danmakuService *service.DanmakuService
	logger         *zap.SugaredLogger
}

func (h *DanmakuHandler) ListByMedia(c *gin.Context) {
	mediaID := c.Param("id")
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "200"))
	items, err := h.danmakuService.ListByMedia(mediaID, limit)
	if err != nil {
		h.logger.Debugf("获取弹幕失败: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "获取弹幕失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data":  items,
		"total": len(items),
	})
}

func (h *DanmakuHandler) Create(c *gin.Context) {
	mediaID := c.Param("id")
	var req struct {
		Content  string  `json:"content" binding:"required"`
		Position float64 `json:"position"`
		Color    string  `json:"color"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请输入弹幕内容"})
		return
	}
	author := c.GetString("username")
	if author == "" {
		author = c.GetString("user_id")
	}
	item, err := h.danmakuService.CreateLocalDanmaku(mediaID, author, req.Content, req.Position, req.Color)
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
