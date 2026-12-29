package model

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// EmbyAPIKey 持久化存储兼容 Emby 协议的静态 API 密钥（供 MoviePilot、Sonarr、Radarr 等第三方工具接入）。
// 数据库仅保存 SHA-256 哈希，明文只在创建时一次性返回给管理员。
type EmbyAPIKey struct {
	ID         string     `json:"id" gorm:"primaryKey;type:text"`
	Name       string     `json:"name" gorm:"not null;type:text"`          // 备注名称，如 "MoviePilot"
	AppName    string     `json:"app_name" gorm:"type:text"`               // 应用标识，默认同 Name
	KeyHash    string     `json:"-" gorm:"uniqueIndex;not null;type:text"` // SHA-256 hex，绝不返回明文或哈希
	KeyPrefix  string     `json:"key_prefix" gorm:"not null;type:text"`    // 脱敏展示前缀（如 a1b2c3...9f0e）
	UserID     string     `json:"user_id" gorm:"index;not null;type:text"` // 绑定用户 ID（决定权限与媒体库范围）
	CreatedBy  string     `json:"created_by" gorm:"type:text"`             // 创建该密钥的管理员 ID
	LastUsedAt *time.Time `json:"last_used_at"`                            // 最近使用时间
	LastUsedIP string     `json:"last_used_ip" gorm:"type:text"`           // 最近使用来源 IP
	ExpiresAt  *time.Time `json:"expires_at"`                              // 可选过期时间（nil 表示永不过期）
	RevokedAt  *time.Time `json:"revoked_at" gorm:"index"`                 // 吊销时间（非空表示已吊销）
	CreatedAt  time.Time  `json:"created_at" gorm:"index"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

func (EmbyAPIKey) TableName() string {
	return "emby_api_keys"
}

func (k *EmbyAPIKey) BeforeCreate(tx *gorm.DB) error {
	if k.ID == "" {
		k.ID = uuid.New().String()
	}
	return nil
}

// IsActive 判断密钥在给定时间点是否仍处于有效状态（未吊销且未过期）。
func (k *EmbyAPIKey) IsActive(now time.Time) bool {
	if k == nil || k.RevokedAt != nil {
		return false
	}
	if k.ExpiresAt != nil && !now.Before(*k.ExpiresAt) {
		return false
	}
	return true
}

// HashEmbyAPIKey 计算 Emby API 密钥的 SHA-256 十六进制摘要。
func HashEmbyAPIKey(rawKey string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(rawKey)))
	return hex.EncodeToString(sum[:])
}

// GenerateEmbyAPIKey 生成符合 Emby 原生格式的 32 位小写十六进制静态 API 密钥（128-bit 加密随机熵）。
func GenerateEmbyAPIKey() (rawKey, keyHash, keyPrefix string, err error) {
	buf := make([]byte, 16)
	if _, err = rand.Read(buf); err != nil {
		return "", "", "", err
	}
	rawKey = hex.EncodeToString(buf)
	keyHash = HashEmbyAPIKey(rawKey)
	keyPrefix = rawKey[:6] + "..." + rawKey[len(rawKey)-4:]
	return rawKey, keyHash, keyPrefix, nil
}
