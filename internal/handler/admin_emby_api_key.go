package handler

import (
	"errors"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	embyh "github.com/nowen-video/nowen-video/internal/handler/emby"
	"github.com/nowen-video/nowen-video/internal/model"
	"gorm.io/gorm"
)

// EmbyAPIKeyItem 是管理端列表返回的脱敏密钥视图（绝不包含明文与哈希）。
type EmbyAPIKeyItem struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	AppName       string     `json:"app_name"`
	KeyPrefix     string     `json:"key_prefix"`
	UserID        string     `json:"user_id"`
	Username      string     `json:"username"`
	UserRole      string     `json:"user_role"`
	UserDisabled  bool       `json:"user_disabled"`
	UserChildMode bool       `json:"user_child_mode"`
	Status        string     `json:"status"` // active / revoked / expired / user_unavailable
	CreatedBy     string     `json:"created_by"`
	LastUsedAt    *time.Time `json:"last_used_at"`
	LastUsedIP    string     `json:"last_used_ip"`
	ExpiresAt     *time.Time `json:"expires_at"`
	RevokedAt     *time.Time `json:"revoked_at"`
	CreatedAt     time.Time  `json:"created_at"`
}

// CreateEmbyAPIKeyRequest 创建兼容 Emby 的静态 API 密钥请求体。
type CreateEmbyAPIKeyRequest struct {
	Name          string `json:"name" binding:"required"`
	AppName       string `json:"app_name"`
	UserID        string `json:"user_id"`
	ExpiresInDays int    `json:"expires_in_days"` // 0 表示永不过期
}

func (h *AdminHandler) buildEmbyAPIKeyItem(key *model.EmbyAPIKey, userMap map[string]model.User, now time.Time) EmbyAPIKeyItem {
	item := EmbyAPIKeyItem{
		ID:         key.ID,
		Name:       key.Name,
		AppName:    key.AppName,
		KeyPrefix:  key.KeyPrefix,
		UserID:     key.UserID,
		CreatedBy:  key.CreatedBy,
		LastUsedAt: key.LastUsedAt,
		LastUsedIP: key.LastUsedIP,
		ExpiresAt:  key.ExpiresAt,
		RevokedAt:  key.RevokedAt,
		CreatedAt:  key.CreatedAt,
	}
	if item.AppName == "" {
		item.AppName = item.Name
	}

	userFound := false
	if u, ok := userMap[key.UserID]; ok {
		userFound = true
		item.Username = u.Username
		item.UserRole = u.Role
		item.UserDisabled = u.Disabled
		item.UserChildMode = u.ChildMode
	}

	switch {
	case key.RevokedAt != nil:
		item.Status = "revoked"
	case key.ExpiresAt != nil && !now.Before(*key.ExpiresAt):
		item.Status = "expired"
	case !userFound || item.UserDisabled || item.UserChildMode:
		item.Status = "user_unavailable"
	default:
		item.Status = "active"
	}
	return item
}

func (h *AdminHandler) resolveEmbyServerName() string {
	if h.cfg != nil {
		if name := strings.TrimSpace(h.cfg.Emby.ServerName); name != "" {
			return name
		}
	}
	if hostname, err := os.Hostname(); err == nil && hostname != "" {
		return hostname
	}
	return "nowen-video"
}

// ListEmbyAPIKeys 获取所有 Emby 兼容静态 API 密钥（脱敏）及服务器兼容状态。
// GET /api/admin/emby/api-keys
func (h *AdminHandler) ListEmbyAPIKeys(c *gin.Context) {
	if h.embyAPIKeyRepo == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Emby API 密钥服务未初始化"})
		return
	}
	keys, err := h.embyAPIKeyRepo.List()
	if err != nil {
		h.logger.Errorf("获取 Emby API 密钥列表失败: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "获取 API 密钥列表失败"})
		return
	}

	userMap := make(map[string]model.User)
	if h.userRepo != nil {
		if users, err := h.userRepo.List(); err == nil {
			for _, u := range users {
				userMap[u.ID] = u
			}
		}
	}

	now := time.Now()
	items := make([]EmbyAPIKeyItem, 0, len(keys))
	for i := range keys {
		items = append(items, h.buildEmbyAPIKeyItem(&keys[i], userMap, now))
	}

	compatEnabled := true
	serverID := ""
	if h.cfg != nil {
		compatEnabled = h.cfg.Emby.EnableCompat
		serverID = embyh.DeriveServerID(h.cfg)
	}

	c.JSON(http.StatusOK, gin.H{
		"data": items,
		"meta": gin.H{
			"emby_compat_enabled": compatEnabled,
			"server_name":         h.resolveEmbyServerName(),
			"server_id":           serverID,
		},
	})
}

// CreateEmbyAPIKey 生成一把新的兼容 Emby 协议的静态 API 密钥（明文仅本次返回）。
// POST /api/admin/emby/api-keys
func (h *AdminHandler) CreateEmbyAPIKey(c *gin.Context) {
	if h.embyAPIKeyRepo == nil || h.userRepo == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Emby API 密钥服务未初始化"})
		return
	}

	var req CreateEmbyAPIKeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请填写有效的密钥名称"})
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" || utf8.RuneCountInString(name) > 64 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "密钥名称长度须在 1 到 64 个字符之间"})
		return
	}
	appName := strings.TrimSpace(req.AppName)
	if appName == "" {
		appName = name
	}
	if utf8.RuneCountInString(appName) > 64 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "应用名称长度不能超过 64 个字符"})
		return
	}
	if req.ExpiresInDays < 0 || req.ExpiresInDays > 3650 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "有效期天数须在 0（永不过期）到 3650 之间"})
		return
	}

	operatorID := c.GetString("user_id")
	targetUserID := strings.TrimSpace(req.UserID)
	if targetUserID == "" {
		targetUserID = operatorID
	}
	targetUser, err := h.userRepo.FindByID(targetUserID)
	if err != nil || targetUser == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "指定的绑定用户不存在"})
		return
	}
	if targetUser.Disabled {
		c.JSON(http.StatusBadRequest, gin.H{"error": "不能为已禁用的账号生成 API 密钥"})
		return
	}
	if targetUser.ChildMode {
		c.JSON(http.StatusBadRequest, gin.H{"error": "儿童账号不支持第三方 Emby API 接入"})
		return
	}

	rawKey, keyHash, keyPrefix, err := model.GenerateEmbyAPIKey()
	if err != nil {
		h.logger.Errorf("生成 Emby API 密钥失败: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "生成 API 密钥失败"})
		return
	}

	var expiresAt *time.Time
	if req.ExpiresInDays > 0 {
		t := time.Now().Add(time.Duration(req.ExpiresInDays) * 24 * time.Hour)
		expiresAt = &t
	}

	record := &model.EmbyAPIKey{
		Name:      name,
		AppName:   appName,
		KeyHash:   keyHash,
		KeyPrefix: keyPrefix,
		UserID:    targetUser.ID,
		CreatedBy: operatorID,
		ExpiresAt: expiresAt,
	}
	if err := h.embyAPIKeyRepo.Create(record); err != nil {
		h.logger.Errorf("保存 Emby API 密钥失败: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存 API 密钥失败"})
		return
	}

	h.auditFromContext(c, "emby.api_key.create", "emby_api_key", record.ID, "name="+record.Name+",user="+targetUser.Username)

	item := h.buildEmbyAPIKeyItem(record, map[string]model.User{targetUser.ID: *targetUser}, time.Now())
	c.JSON(http.StatusCreated, gin.H{
		"message": "已生成兼容 Emby 的 API 密钥，明文仅本次展示，请妥善保存",
		"data": gin.H{
			"id":              item.ID,
			"name":            item.Name,
			"app_name":        item.AppName,
			"key_prefix":      item.KeyPrefix,
			"api_key":         rawKey,
			"user_id":         item.UserID,
			"username":        item.Username,
			"user_role":       item.UserRole,
			"user_disabled":   item.UserDisabled,
			"user_child_mode": item.UserChildMode,
			"status":          item.Status,
			"created_by":      item.CreatedBy,
			"last_used_at":    item.LastUsedAt,
			"last_used_ip":    item.LastUsedIP,
			"expires_at":      item.ExpiresAt,
			"revoked_at":      item.RevokedAt,
			"created_at":      item.CreatedAt,
		},
	})
}

// RevokeEmbyAPIKey 吊销指定的 Emby 兼容 API 密钥（立即失效，保留记录）。
// POST /api/admin/emby/api-keys/:id/revoke
func (h *AdminHandler) RevokeEmbyAPIKey(c *gin.Context) {
	if h.embyAPIKeyRepo == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Emby API 密钥服务未初始化"})
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "缺少密钥 ID"})
		return
	}
	if err := h.embyAPIKeyRepo.Revoke(id, time.Now()); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "API 密钥不存在"})
			return
		}
		h.logger.Errorf("吊销 Emby API 密钥失败: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "吊销 API 密钥失败"})
		return
	}
	h.auditFromContext(c, "emby.api_key.revoke", "emby_api_key", id, "")
	c.JSON(http.StatusOK, gin.H{"message": "API 密钥已吊销"})
}

// DeleteEmbyAPIKey 删除指定的 Emby 兼容 API 密钥记录。
// DELETE /api/admin/emby/api-keys/:id
func (h *AdminHandler) DeleteEmbyAPIKey(c *gin.Context) {
	if h.embyAPIKeyRepo == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Emby API 密钥服务未初始化"})
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "缺少密钥 ID"})
		return
	}
	if err := h.embyAPIKeyRepo.Delete(id); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "API 密钥不存在"})
			return
		}
		h.logger.Errorf("删除 Emby API 密钥失败: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "删除 API 密钥失败"})
		return
	}
	h.auditFromContext(c, "emby.api_key.delete", "emby_api_key", id, "")
	c.JSON(http.StatusOK, gin.H{"message": "API 密钥已删除"})
}
