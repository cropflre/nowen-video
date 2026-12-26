package repository

import (
	"errors"
	"time"

	"github.com/nowen-video/nowen-video/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	danmakuUpsertBatchSize = 200
	danmakuMaxQueryLimit   = 15000
	danmakuDefaultLimit    = 2000
)

// DanmakuRepo manages local bullet comments and external source bindings.
type DanmakuRepo struct {
	db *gorm.DB
}

func NewDanmakuRepo(db *gorm.DB) *DanmakuRepo {
	return &DanmakuRepo{db: db}
}

func (r *DanmakuRepo) UpsertMany(items []model.DanmakuComment) error {
	if len(items) == 0 {
		return nil
	}
	return r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "source"},
			{Name: "source_id"},
		},
		DoUpdates: clause.AssignmentColumns([]string{
			"media_id",
			"author",
			"content",
			"rating",
			"likes",
			"position",
			"color",
			"mode",
			"imported_at",
			"updated_at",
		}),
	}).CreateInBatches(&items, danmakuUpsertBatchSize).Error
}

var externalDanmakuSources = []string{"dandanplay", "xml", "webhook", "browser", "douban", "builtin"}

// ReplaceExternalComments replaces all external synced danmaku
// for a media item inside a transaction while preserving local user danmaku and javdb reviews.
func (r *DanmakuRepo) ReplaceExternalComments(mediaID string, items []model.DanmakuComment) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("media_id = ? AND source IN ?", mediaID, externalDanmakuSources).
			Delete(&model.DanmakuComment{}).Error; err != nil {
			return err
		}
		if len(items) == 0 {
			return nil
		}
		return tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{
				{Name: "source"},
				{Name: "source_id"},
			},
			DoUpdates: clause.AssignmentColumns([]string{
				"media_id",
				"author",
				"content",
				"rating",
				"likes",
				"position",
				"color",
				"mode",
				"imported_at",
				"updated_at",
			}),
		}).CreateInBatches(&items, danmakuUpsertBatchSize).Error
	})
}

func (r *DanmakuRepo) DeleteExternalByMedia(mediaID string) error {
	return r.db.Where("media_id = ? AND source IN ?", mediaID, externalDanmakuSources).
		Delete(&model.DanmakuComment{}).Error
}

func (r *DanmakuRepo) CountExternalByMedia(mediaID string) (int64, error) {
	var total int64
	err := r.db.Model(&model.DanmakuComment{}).
		Where("media_id = ? AND source IN ?", mediaID, externalDanmakuSources).
		Count(&total).Error
	return total, err
}

func (r *DanmakuRepo) ListByMedia(mediaID string, limit int) ([]model.DanmakuComment, error) {
	if limit <= 0 {
		limit = danmakuDefaultLimit
	}
	if limit > danmakuMaxQueryLimit {
		limit = danmakuMaxQueryLimit
	}
	var items []model.DanmakuComment
	err := r.db.Where("media_id = ?", mediaID).
		Order("position ASC, created_at ASC").
		Limit(limit).
		Find(&items).Error
	return items, err
}

func (r *DanmakuRepo) CountByMedia(mediaID string) (int64, error) {
	var total int64
	err := r.db.Model(&model.DanmakuComment{}).Where("media_id = ?", mediaID).Count(&total).Error
	return total, err
}

func (r *DanmakuRepo) GetBinding(mediaID string) (*model.DanmakuBinding, error) {
	var binding model.DanmakuBinding
	err := r.db.Where("media_id = ?", mediaID).First(&binding).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &binding, nil
}

func (r *DanmakuRepo) UpsertBinding(binding *model.DanmakuBinding) error {
	if binding == nil || binding.MediaID == "" {
		return nil
	}
	now := time.Now()
	if binding.LastSyncedAt.IsZero() {
		binding.LastSyncedAt = now
	}
	return r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "media_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"provider_id",
			"provider_name",
			"episode_id",
			"anime_title",
			"episode_title",
			"offset_seconds",
			"match_type",
			"comment_count",
			"last_synced_at",
			"updated_at",
		}),
	}).Create(binding).Error
}

func (r *DanmakuRepo) UpdateBindingOffset(mediaID string, offsetSeconds float64) (*model.DanmakuBinding, error) {
	existing, err := r.GetBinding(mediaID)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		existing = &model.DanmakuBinding{
			MediaID:       mediaID,
			OffsetSeconds: offsetSeconds,
			MatchType:     "manual_offset",
			LastSyncedAt:  time.Now(),
		}
		if err := r.UpsertBinding(existing); err != nil {
			return nil, err
		}
		return existing, nil
	}
	existing.OffsetSeconds = offsetSeconds
	if err := r.db.Model(&model.DanmakuBinding{}).
		Where("media_id = ?", mediaID).
		Update("offset_seconds", offsetSeconds).Error; err != nil {
		return nil, err
	}
	return existing, nil
}

func (r *DanmakuRepo) DeleteBinding(mediaID string) error {
	return r.db.Where("media_id = ?", mediaID).Delete(&model.DanmakuBinding{}).Error
}
