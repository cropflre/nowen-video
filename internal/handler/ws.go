package handler

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/nowen-video/nowen-video/internal/repository"
	"github.com/nowen-video/nowen-video/internal/service"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// WebSocket升级器
var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin: func(r *http.Request) bool {
		return true // 允许所有来源（开发阶段）
	},
}

// WSHandler WebSocket处理器
type WSHandler struct {
	auth   *service.AuthService
	users  *service.UserService
	hub    *service.WSHub
	db     *gorm.DB
	logger *zap.SugaredLogger
}

// HandleWebSocket 处理WebSocket连接请求
func (h *WSHandler) HandleWebSocket(c *gin.Context) {
	// 获取用户信息（已通过JWT中间件验证）
	userID, _ := c.Get("user_id")

	// Check again on delivery: a pre-existing adult socket must not survive a
	// parent's conversion of the account into a child account.
	uid, _ := userID.(string)
	if h.users == nil {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	initial, err := h.users.GetProfile(uid)
	expectedVersion := c.GetInt("token_version")
	if err != nil || initial.ChildMode || initial.Disabled || initial.TokenVersion != expectedVersion {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	sessionID := c.GetString("device_session_id")
	authorize := func() bool {
		if sessionID != "" && (h.auth == nil || h.auth.ValidateDeviceSession(uid, sessionID) != nil) {
			return false
		}
		current, err := h.users.GetProfile(uid)
		return err == nil && !current.ChildMode && !current.Disabled && current.TokenVersion == expectedVersion
	}
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		h.logger.Errorf("WebSocket升级失败: %v", err)
		return
	}

	var visible func([]byte) bool
	if initial.Role != "admin" {
		initialCatalog := requestCatalog(c)
		// 非管理员绝不接收成人/番号刮削管理事件；并且每次派发动态重检库授权，确保撤权后即时失效。
		visible = func(message []byte) bool {
			var envelope struct {
				Type string          `json:"type"`
				Data json.RawMessage `json:"data"`
			}
			if json.Unmarshal(message, &envelope) != nil {
				return false
			}
			eventType := strings.ToLower(strings.TrimSpace(envelope.Type))
			if strings.HasPrefix(eventType, "adult_") || strings.HasPrefix(eventType, "jav_") {
				return false
			}
			activeCatalog := initialCatalog
			if h.db != nil {
				policy, err := service.NewChildCatalog(h.db).Policy(uid)
				if err != nil || policy.ChildMode {
					return false
				}
				if policy.Libraries != nil {
					activeCatalog = repository.NewLibraryCatalog(h.db, policy.Libraries)
				} else {
					activeCatalog = nil
				}
			}
			if activeCatalog == nil {
				return true
			}
			var payload struct {
				LibraryID string `json:"library_id"`
				MediaID   string `json:"media_id"`
			}
			if json.Unmarshal(envelope.Data, &payload) != nil {
				return false
			}
			if payload.LibraryID != "" && !slices.Contains(activeCatalog.LibraryIDs, payload.LibraryID) {
				return false
			}
			if payload.MediaID != "" {
				return activeCatalog.CanViewMedia(payload.MediaID)
			}
			return payload.LibraryID != ""
		}
	}
	h.hub.RegisterClient(conn, uid, authorize, visible)
	h.logger.Debugf("新的WebSocket连接: user=%s", uid)
}
