package emby

import (
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/repository"
	"github.com/nowen-video/nowen-video/internal/service"
)

const scopedBrowseKey = "emby_scoped_browse"

// Both Emby prefixes have their own auth stack. Resolve the authenticated user,
// never the user ID supplied in the request path.
func (h *Handler) libraryAccess(c *gin.Context) {
	db := h.userRepo.DB().WithContext(c.Request.Context())
	policy, err := service.NewChildCatalog(db).Policy(c.GetString("user_id"))
	if err != nil || policy.ChildMode {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	if policy.Libraries == nil {
		c.Next()
		return
	}
	c.Header("Cache-Control", "private, no-store")
	catalog := repository.NewLibraryCatalog(db, policy.Libraries)
	// Artwork, playback and subtitle handlers may use shared streaming services
	// directly. Check their identifiers before invoking any of them.
	path := strings.ToLower(c.FullPath())
	id := h.resolveID(c.Param("id"))
	visible := true
	canViewItem := func(itemUUID string) bool {
		if catalog.CanViewMedia(itemUUID) || catalog.CanViewSeries(itemUUID) || slices.Contains(policy.Libraries, itemUUID) {
			return true
		}
		if seriesUUID, _, ok := parseVirtualSeasonUUID(itemUUID); ok {
			return catalog.CanViewSeries(seriesUUID)
		}
		if catalog.Collections != nil {
			if _, err := catalog.Collections.FindByID(itemUUID); err == nil {
				return true
			}
		}
		if catalog.Person != nil {
			if _, err := catalog.Person.FindByID(itemUUID); err == nil {
				return true
			}
		}
		if catalog.Playlists != nil {
			if pl, err := catalog.Playlists.FindByID(itemUUID); err == nil && pl.UserID == c.GetString("user_id") {
				return true
			}
		}
		return false
	}
	switch {
	case strings.Contains(path, "/videos/:id"):
		visible = catalog.CanViewMedia(id)
	case strings.Contains(path, "/items/:id"):
		if isEmbyItemLiteralKeyword(c.Param("id")) {
			visible = true
		} else {
			visible = canViewItem(id)
		}
	case c.Param("seriesId") != "":
		visible = catalog.CanViewSeries(h.resolveID(c.Param("seriesId")))
	case c.Param("itemId") != "":
		visible = canViewItem(h.resolveID(c.Param("itemId")))
	}
	if !visible {
		c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"Error": "Item not found"})
		return
	}
	// Only the browse handlers use this copy. Playback sessions keep their
	// original handler identity and history writes retain their usual behavior.
	scoped := *h
	scoped.libraryRepo = catalog.Libraries
	scoped.mediaRepo = catalog.Media
	scoped.seriesRepo = catalog.Series
	scoped.personRepo = catalog.Person
	scoped.mediaPersonRepo = catalog.MediaPerson
	scoped.collectionRepo = catalog.Collections
	scoped.playlistRepo = catalog.Playlists
	scoped.watchRepo = catalog.History
	scoped.favoriteRepo = catalog.Favorites
	c.Set(scopedBrowseKey, &scoped)
	c.Next()
}

func (h *Handler) browse(c *gin.Context) *Handler {
	if scoped, ok := c.Get(scopedBrowseKey); ok {
		return scoped.(*Handler)
	}
	return h
}

func isEmbyItemLiteralKeyword(id string) bool {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "latest", "resume", "counts", "prefixes", "filters", "filters2", "suggestions":
		return true
	}
	return false
}
