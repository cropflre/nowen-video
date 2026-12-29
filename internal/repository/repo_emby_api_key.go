package repository

import (
	"sync"
	"time"

	"github.com/nowen-video/nowen-video/internal/model"
	"gorm.io/gorm"
)

const embyAPIKeyTouchInterval = time.Minute

// EmbyAPIKeyRepo 负责 Emby 兼容静态 API 密钥的持久化与节流活跃记录。
type EmbyAPIKeyRepo struct {
	db *gorm.DB

	touchMu   sync.Mutex
	lastTouch map[string]time.Time
}

func NewEmbyAPIKeyRepo(db *gorm.DB) *EmbyAPIKeyRepo {
	return &EmbyAPIKeyRepo{
		db:        db,
		lastTouch: make(map[string]time.Time),
	}
}

func (r *EmbyAPIKeyRepo) Create(key *model.EmbyAPIKey) error {
	return r.db.Create(key).Error
}

func (r *EmbyAPIKeyRepo) List() ([]model.EmbyAPIKey, error) {
	var keys []model.EmbyAPIKey
	err := r.db.Order("created_at DESC").Find(&keys).Error
	return keys, err
}

func (r *EmbyAPIKeyRepo) FindByID(id string) (*model.EmbyAPIKey, error) {
	var key model.EmbyAPIKey
	err := r.db.First(&key, "id = ?", id).Error
	if err != nil {
		return nil, err
	}
	return &key, nil
}

func (r *EmbyAPIKeyRepo) FindByHash(keyHash string) (*model.EmbyAPIKey, error) {
	var key model.EmbyAPIKey
	err := r.db.First(&key, "key_hash = ?", keyHash).Error
	if err != nil {
		return nil, err
	}
	return &key, nil
}

func (r *EmbyAPIKeyRepo) Revoke(id string, revokedAt time.Time) error {
	res := r.db.Model(&model.EmbyAPIKey{}).
		Where("id = ?", id).
		Updates(map[string]any{
			"revoked_at": revokedAt,
			"updated_at": revokedAt,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *EmbyAPIKeyRepo) Delete(id string) error {
	res := r.db.Delete(&model.EmbyAPIKey{}, "id = ?", id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	r.touchMu.Lock()
	delete(r.lastTouch, id)
	r.touchMu.Unlock()
	return nil
}

// TouchUsage 节流更新密钥的最近使用时间与来源 IP（同一密钥每分钟最多落库一次，避免高频请求争抢 SQLite 写锁）。
func (r *EmbyAPIKeyRepo) TouchUsage(id, ip string, usedAt time.Time) {
	if r == nil || r.db == nil || id == "" {
		return
	}
	r.touchMu.Lock()
	if prev, ok := r.lastTouch[id]; ok && usedAt.Sub(prev) < embyAPIKeyTouchInterval {
		r.touchMu.Unlock()
		return
	}
	r.lastTouch[id] = usedAt
	r.touchMu.Unlock()

	_ = r.db.Model(&model.EmbyAPIKey{}).
		Where("id = ?", id).
		Updates(map[string]any{
			"last_used_at": usedAt,
			"last_used_ip": ip,
		}).Error
}
