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
	id := h.idMap.Resolve(c.Param("id"))
	visible := true
	switch {
	case strings.Contains(path, "/videos/:id"):
		visible = catalog.CanViewMedia(id)
	case strings.Contains(path, "/items/:id"):
		visible = catalog.CanViewMedia(id) || catalog.CanViewSeries(id) || slices.Contains(policy.Libraries, id)
	case c.Param("seriesId") != "":
		visible = catalog.CanViewSeries(h.idMap.Resolve(c.Param("seriesId")))
	case c.Param("itemId") != "":
		visible = catalog.CanViewMedia(h.idMap.Resolve(c.Param("itemId")))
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
	scoped.mediaPersonRepo = catalog.MediaPerson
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
