package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/nowen-video/nowen-video/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrJavDanmakuEmpty    = errors.New("没有可用的 JavDB 短评，不能清空后重建")
	ErrJavDanmakuConflict = errors.New("弹幕已变化或预览已失效，请重新预览；撤销不会覆盖后续改动")
	ErrJavDanmakuPartial  = errors.New("无法确认抓取完整，须确认仍要替换")
	ErrJavDanmakuTarget   = errors.New("目标视频不在番号库，或与当前 JavDB 番号不匹配")
)

type JavDanmakuRebuildRequest struct {
	Action      string             `json:"action"`
	MediaID     string             `json:"media_id"`
	Code        string             `json:"code"`
	Reviews     []JavDBShortReview `json:"short_reviews"`
	SourceTotal int                `json:"source_total"`
	PreviewKey  string             `json:"preview_key"`
	UndoID      string             `json:"undo_id"`
	Confirm     bool               `json:"confirm"`
	AckPartial  bool               `json:"ack_partial"`
}

type JavDanmakuRebuildResult struct {
	Existing   int    `json:"existing"`
	Incoming   int    `json:"incoming"`
	Added      int    `json:"added"`
	Updated    int    `json:"updated"`
	Unchanged  int    `json:"unchanged"`
	Removed    int    `json:"removed"`
	Incomplete bool   `json:"incomplete"`
	PreviewKey string `json:"preview_key,omitempty"`
	UndoID     string `json:"undo_id,omitempty"`
	Restored   int    `json:"restored"`
}

func hashDanmakuJSON(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

func javdbScopePrefix(mediaID string) string {
	sum := sha256.Sum256([]byte(mediaID))
	return "nvjav1:" + hex.EncodeToString(sum[:]) + ":"
}

func scopedJavDBReviewID(mediaID, sourceID string) string {
	sum := sha256.Sum256([]byte(sourceID))
	return javdbScopePrefix(mediaID) + hex.EncodeToString(sum[:])
}

func existingJavDBReviewKey(mediaID, sourceID string) string {
	prefix := javdbScopePrefix(mediaID)
	if rest, yes := strings.CutPrefix(sourceID, prefix); yes && len(rest) == 64 {
		if _, err := hex.DecodeString(rest); err == nil {
			return sourceID
		}
	}
	return scopedJavDBReviewID(mediaID, sourceID)
}

func javDBRows(tx *gorm.DB, mediaID string) ([]model.DanmakuComment, error) {
	rows := make([]model.DanmakuComment, 0)
	err := tx.Where("media_id = ? AND source = ?", mediaID, "javdb").Order("source_id ASC, id ASC").Find(&rows).Error
	return rows, err
}

func replaceJavDBRows(tx *gorm.DB, mediaID string, rows []model.DanmakuComment) error {
	if err := tx.Where("media_id = ? AND source = ?", mediaID, "javdb").Delete(&model.DanmakuComment{}).Error; err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	return tx.Omit(clause.Associations).CreateInBatches(&rows, 100).Error
}

func (s *DanmakuService) ProcessJavDanmakuRebuild(ctx context.Context, req JavDanmakuRebuildRequest) (JavDanmakuRebuildResult, error) {
	var result JavDanmakuRebuildResult
	err := s.mediaRepo.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var media model.Media
		err := tx.Where("library_id IN (?)", JavLibraryIDs(tx)).First(&media, "id = ?", req.MediaID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrJavDanmakuTarget
		}
		if err != nil {
			return err
		}
		before, err := javDBRows(tx, media.ID)
		if err != nil {
			return err
		}
		result.Existing = len(before)
		beforeHash, err := hashDanmakuJSON(before)
		if err != nil {
			return err
		}
		switch req.Action {
		case "status", "undo":
			var saved model.JavDanmakuRebuild
			err = tx.First(&saved, "media_id = ?", media.ID).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				if req.Action == "status" {
					return nil
				}
				return ErrJavDanmakuConflict
			}
			if err != nil {
				return err
			}
			if saved.AfterHash != beforeHash || (req.Action == "undo" && req.UndoID != saved.UndoID) {
				if req.Action == "status" {
					return nil
				}
				return ErrJavDanmakuConflict
			}
			if req.Action == "status" {
				result.UndoID = saved.UndoID
				return nil
			}
			var prior []model.DanmakuComment
			if err = json.Unmarshal([]byte(saved.BeforeJSON), &prior); err != nil {
				return err
			}
			if err = replaceJavDBRows(tx, media.ID, prior); err != nil {
				return err
			}
			result.Restored = len(prior)
			return tx.Delete(&saved).Error
		case "preview", "apply":
		default:
			return errors.New("不支持的弹幕操作")
		}
		norm := NormalizeJavCode(req.Code)
		if norm == "" || (strings.TrimSpace(media.Num) != "" && NormalizeJavCode(media.Num) != norm) {
			return ErrJavDanmakuTarget
		}
		incoming := buildJavDBDanmaku(&media, req.Reviews)
		if len(incoming) == 0 {
			return ErrJavDanmakuEmpty
		}
		result.Incoming = len(incoming)
		result.Incomplete = req.SourceTotal <= 0 || len(incoming) != req.SourceTotal

		oldByKey := make(map[string]model.DanmakuComment, len(before))
		for _, row := range before {
			key := existingJavDBReviewKey(media.ID, row.SourceID)
			if old, ok := oldByKey[key]; !ok || (old.SourceID != key && row.SourceID == key) {
				oldByKey[key] = row
			}
		}
		for i := range incoming {
			row := &incoming[i]
			old, ok := oldByKey[row.SourceID]
			if !ok {
				result.Added++
				continue
			}
			row.ID, row.CreatedAt = old.ID, old.CreatedAt
			if row.Content == old.Content && row.Author == old.Author && row.Rating == old.Rating && row.Likes == old.Likes {
				result.Unchanged++
			} else {
				result.Updated++
			}
		}
		result.Removed = len(before) - result.Unchanged - result.Updated
		// Ignore timestamps created during preview; bind confirmation to the exact payload and current rows.
		key, err := hashDanmakuJSON([]any{media.ID, norm, beforeHash, req.SourceTotal, req.Reviews})
		if err != nil {
			return err
		}
		result.PreviewKey = key
		if req.Action == "preview" {
			return nil
		}
		if !req.Confirm || req.PreviewKey != key {
			return ErrJavDanmakuConflict
		}
		if result.Incomplete && !req.AckPartial {
			return ErrJavDanmakuPartial
		}
		encoded, err := json.Marshal(before)
		if err != nil {
			return err
		}
		if err = replaceJavDBRows(tx, media.ID, incoming); err != nil {
			return err
		}
		after, err := javDBRows(tx, media.ID)
		if err != nil {
			return err
		}
		afterHash, err := hashDanmakuJSON(after)
		if err != nil {
			return err
		}
		snapshot := model.JavDanmakuRebuild{MediaID: media.ID, UndoID: uuid.NewString(), BeforeJSON: string(encoded), AfterHash: afterHash}
		if err = tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "media_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"undo_id", "before_json", "after_hash", "updated_at"})}).Create(&snapshot).Error; err != nil {
			return err
		}
		result.UndoID = snapshot.UndoID
		return nil
	})
	return result, err
}

// Supplement updates matching legacy rows by their original IDs without ever
// claiming a same-source row from another media item.
func (s *DanmakuService) upsertImportedJavDB(mediaID string, items []model.DanmakuComment) error {
	return s.mediaRepo.DB().Transaction(func(tx *gorm.DB) error {
		existing, err := javDBRows(tx, mediaID)
		if err != nil {
			return err
		}
		ids := make(map[string]string, len(existing))
		for _, row := range existing {
			key := existingJavDBReviewKey(mediaID, row.SourceID)
			if ids[key] == "" || row.SourceID == key {
				ids[key] = row.SourceID
			}
		}
		for i := range items {
			if id := ids[items[i].SourceID]; id != "" {
				items[i].SourceID = id
			}
		}
		return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "source"}, {Name: "source_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"author", "content", "rating", "likes", "position", "color", "mode", "imported_at", "updated_at"}),
			Where:     clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "danmaku_comments.media_id = excluded.media_id"}}},
		}).CreateInBatches(&items, 100).Error
	})
}
