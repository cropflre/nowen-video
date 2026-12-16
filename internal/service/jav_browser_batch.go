package service

import (
	"strings"

	"github.com/nowen-video/nowen-video/internal/model"
	"gorm.io/gorm"
)

// JavBrowserBatchEligible keeps the automatic queue away from edited or previously scraped movies.
func JavBrowserBatchEligible(status string, file model.JavWorkFile) bool {
	return !file.Ignored && file.ParseStatus != "needs_review" && file.ParseStatus != "ignored" &&
		(status == "" || status == "pending" || status == "failed") &&
		(file.ScrapeStatus == "" || file.ScrapeStatus == "pending" || file.ScrapeStatus == "failed")
}

func JavBrowserBatchTargetCode(media model.Media, file model.JavWorkFile) string {
	if file.ParseStatus == "recognized" && file.CanonicalCode != "" {
		if media.Num == "" || CodesEquivalent(media.Num, file.CanonicalCode) {
			return file.CanonicalCode
		}
		return ""
	}
	parsed := ParseCodeDetailed(media.FilePath, JavParseOptions{})
	if parsed.AutoBindable && (strings.TrimSpace(media.Num) == "" || CodesEquivalent(media.Num, parsed.CanonicalCode)) {
		return parsed.CanonicalCode
	}
	return ""
}

func browserBatchWorkHasMediaArt(db *gorm.DB, workID string) bool {
	var count int64
	err := db.Table("jav_work_files AS f").Joins("JOIN media m ON m.id = f.media_id").
		Where("f.work_id = ? AND m.deleted_at IS NULL AND (COALESCE(m.poster_path, '') <> '' OR COALESCE(m.backdrop_path, '') <> '')", workID).Count(&count).Error
	return err != nil || count > 0
}
