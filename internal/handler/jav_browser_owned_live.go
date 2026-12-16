package handler

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/service"
)

// The badge on external sites represents a live local file, not a saved catalog entry.
func (h *JavHandler) browserOwnedLive(c *gin.Context, norms []string, aliases map[string][]string) {
	owned := map[string]gin.H{}
	if len(norms) == 0 {
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"owned": owned, "live_only": true}})
		return
	}
	keys := map[string]string{}
	for _, norm := range norms {
		keys[norm] = norm
		keys[strings.ReplaceAll(norm, "-", "")] = norm
		keys[strings.ReplaceAll(norm, "-", "_")] = norm
		for _, alias := range aliases[norm] {
			keys[strings.ToUpper(strings.TrimSpace(alias))] = norm
		}
	}
	wanted := make([]string, 0, len(keys))
	for key := range keys {
		wanted = append(wanted, key)
	}
	var rows []struct {
		Canonical string
		Num       string
	}
	db := h.db.WithContext(c.Request.Context())
	err := db.Table("media AS m").
		Select("DISTINCT COALESCE(f.canonical_code, '') AS canonical, COALESCE(m.num, '') AS num").
		Joins("LEFT JOIN jav_work_files f ON f.media_id = m.id AND f.library_id = m.library_id").
		Where("m.deleted_at IS NULL AND m.file_path <> '' AND m.library_id IN (?)", service.JavLibraryIDs(db)).
		Where("COALESCE(f.ignored, FALSE) = ? AND COALESCE(f.parse_status, '') NOT IN ('ignored', 'needs_review')", false).
		Where("(f.canonical_code IN ? OR UPPER(TRIM(m.num)) IN ?)", norms, wanted).
		Scan(&rows).Error
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "无法查询片库"})
		return
	}
	for _, row := range rows {
		actual := row.Canonical
		if strings.TrimSpace(actual) == "" {
			actual = row.Num
		}
		norm := service.NormalizeJavCode(actual)
		if _, exists := aliases[norm]; !exists {
			norm = keys[strings.ToUpper(strings.TrimSpace(actual))]
		}
		if norm == "" || !service.CodesEquivalent(norm, actual) {
			continue
		}
		entry := gin.H{"owned": true}
		owned[norm] = entry
		for _, alias := range aliases[norm] {
			owned[strings.ToUpper(strings.TrimSpace(alias))] = entry
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"owned": owned, "live_only": true}})
}
