package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/service"
	"net/http"
)

func (h *JavHandler) BrowserBatchImport(c *gin.Context) {
	c.Set("browser_batch_import", true)
	h.BrowserImport(c)
}

func (h *JavHandler) browserBackfillPage(c *gin.Context) {
	type entry struct {
		MediaID  string `json:"media_id"`
		Code     string `json:"code"`
		Revision int    `json:"revision"`
	}
	type candidate struct {
		model.Media
		FileCode  string
		FileParse string
	}
	cursor := c.Query("after")
	if len(cursor) > 128 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效分页游标"})
		return
	}
	var rows []candidate
	db := h.db.WithContext(c.Request.Context())
	err := db.Table("media AS m").Select("m.id, m.num, m.file_path, m.metadata_revision, f.canonical_code AS file_code, f.parse_status AS file_parse").
		Joins("LEFT JOIN jav_work_files f ON f.media_id = m.id").
		Where("m.id > ? AND m.deleted_at IS NULL AND m.library_id IN (?)", cursor, service.JavLibraryIDs(db)).
		Where("COALESCE(m.scrape_status, '') IN ('', 'pending', 'failed') AND COALESCE(f.scrape_status, '') IN ('', 'pending', 'failed')").
		Where("COALESCE(f.ignored, FALSE) = ? AND COALESCE(f.parse_status, '') NOT IN ('needs_review', 'ignored')", false).
		Order("m.id ASC").Limit(51).Scan(&rows).Error
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "无法读取待补齐影片"})
		return
	}
	hasMore := len(rows) > 50
	if hasMore {
		rows = rows[:50]
	}
	items := make([]entry, 0, len(rows))
	for _, row := range rows {
		cursor = row.ID
		file := model.JavWorkFile{ParseStatus: row.FileParse, CanonicalCode: row.FileCode}
		items = append(items, entry{row.ID, service.JavBrowserBatchTargetCode(row.Media, file), row.MetadataRevision})
	}
	c.JSON(http.StatusOK, gin.H{"batch_version": 1, "data": items, "next_cursor": cursor, "has_more": hasMore})
}
