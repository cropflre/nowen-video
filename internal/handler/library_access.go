package handler

import (
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"gorm.io/gorm"
)

const catalogKey = "library_catalog"

func requestCatalog(c *gin.Context) *repository.LibraryCatalog {
	value, _ := c.Get(catalogKey)
	catalog, _ := value.(*repository.LibraryCatalog)
	return catalog
}

// Restricted adults use the regular handlers with scoped repositories. Check
// identifiers separately because artwork and episode routes can skip the parent
// lookup entirely. The normal playback, rating and time guards still run.
func applyLibraryAccess(c *gin.Context, db *gorm.DB, ids []string) {
	if id := c.Query("library_id"); id != "" && !slices.Contains(ids, id) {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "无权访问该媒体库"})
		return
	}
	// Upgraded sockets outlive the HTTP request.
	if c.FullPath() != "/api/ws" {
		db = db.WithContext(c.Request.Context())
	}
	catalog := repository.NewLibraryCatalog(db, ids)
	c.Set(catalogKey, catalog)
	path := c.FullPath()
	id := c.Param("id")
	visible := true
	switch {
	case strings.HasPrefix(path, "/api/series/:id"):
		visible = catalog.CanViewSeries(id)
	case strings.HasPrefix(path, "/api/media/:id"),
		strings.HasPrefix(path, "/api/stream/:id"),
		strings.HasPrefix(path, "/api/subtitle/:id"),
		strings.HasPrefix(path, "/api/preprocess/media/:id"),
		strings.HasPrefix(path, "/api/subtitle-preprocess/media/:id"):
		visible = catalog.CanViewMedia(id)
	case c.Param("mediaId") != "" && c.Request.Method != http.MethodDelete:
		visible = catalog.CanViewMedia(c.Param("mediaId"))
	}
	if !visible {
		c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "内容不存在"})
		return
	}
	c.Next()
}

// Scope a mixed catalog before ranking and pagination. The home shelves use
// standard libraries and a detail page uses libraries matching its source.
// Keep nil (unrestricted) distinct from an explicitly empty allowlist.
func discoveryLibraryIDs(db *gorm.DB, allowed []string, mediaID string) ([]string, error) {
	if allowed != nil && len(allowed) < 2 {
		return allowed, nil
	}
	query := db.Select("id", "content_mode")
	if allowed != nil {
		query = query.Where("id IN ?", allowed)
	}
	var libraries []model.Library
	if err := query.Find(&libraries).Error; err != nil {
		return nil, err
	}
	var standard, codes []string
	for i := range libraries {
		if libraries[i].IsJavLibrary() {
			codes = append(codes, libraries[i].ID)
		} else {
			standard = append(standard, libraries[i].ID)
		}
	}
	if len(standard) == 0 || len(codes) == 0 {
		return allowed, nil
	}
	if mediaID != "" {
		var source model.Media
		if err := db.Select("library_id").Where("id = ?", mediaID).Limit(1).Find(&source).Error; err != nil {
			return nil, err
		}
		// applyLibraryAccess also checks the source ID against the narrowed scope.
		if slices.Contains(codes, source.LibraryID) {
			return codes, nil
		}
	}
	return standard, nil
}
