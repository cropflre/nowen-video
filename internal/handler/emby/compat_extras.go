package emby

import (
	"errors"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/service"
)

// ==================== 兼容性补齐端点 ====================

// VirtualFoldersHandler 对应 GET /Library/VirtualFolders。
func (h *Handler) VirtualFoldersHandler(c *gin.Context) {
	h = h.browse(c)
	libs, err := h.libraryRepo.List()
	if err != nil {
		c.JSON(http.StatusOK, []gin.H{})
		return
	}
	out := make([]gin.H, 0, len(libs))
	for i := range libs {
		lib := &libs[i]
		view := h.mapLibraryToView(lib)
		paths := lib.AllPaths()
		pathInfos := make([]gin.H, 0, len(paths))
		for _, p := range paths {
			pathInfos = append(pathInfos, gin.H{"Path": p})
		}
		out = append(out, gin.H{
			"Name":           lib.Name,
			"ItemId":         view.Id,
			"Id":             view.Id,
			"Locations":      paths,
			"CollectionType": view.CollectionType,
			"LibraryOptions": gin.H{
				"PathInfos": pathInfos,
			},
		})
	}
	c.JSON(http.StatusOK, out)
}

// LibraryRefreshHandler 对应 POST /Library/Refresh（MoviePilot 等外部工具触发全库扫描刷新）。
func (h *Handler) LibraryRefreshHandler(c *gin.Context) {
	if c.GetString("role") != "admin" {
		c.JSON(http.StatusForbidden, gin.H{"Error": "Administrator role required"})
		return
	}
	h.scanAllLibraries()
	c.Status(http.StatusNoContent)
}

// ItemRefreshHandler 对应 POST /Items/:id/Refresh（局部刷新指定媒体库、剧集或影片所在库）。
func (h *Handler) ItemRefreshHandler(c *gin.Context) {
	if c.GetString("role") != "admin" {
		c.JSON(http.StatusForbidden, gin.H{"Error": "Administrator role required"})
		return
	}
	targetUUID := h.resolveID(c.Param("id"))
	if targetUUID == "" {
		c.Status(http.StatusNoContent)
		return
	}
	if libID := h.resolveLibraryIDForItem(targetUUID); libID != "" {
		h.triggerLibraryScan(libID)
	}
	c.Status(http.StatusNoContent)
}

// LibraryMediaUpdatedHandler 对应 POST /Library/Media/Updated（Emby 标准增量路径更新通知）。
func (h *Handler) LibraryMediaUpdatedHandler(c *gin.Context) {
	if c.GetString("role") != "admin" {
		c.JSON(http.StatusForbidden, gin.H{"Error": "Administrator role required"})
		return
	}
	var req struct {
		Updates []struct {
			Path       string `json:"Path"`
			UpdateType string `json:"UpdateType"`
		} `json:"Updates"`
	}
	_ = c.ShouldBindJSON(&req)

	if len(req.Updates) == 0 {
		h.scanAllLibraries()
		c.Status(http.StatusNoContent)
		return
	}

	libs, err := h.libraryRepo.List()
	if err != nil {
		c.Status(http.StatusNoContent)
		return
	}

	matched := make(map[string]bool)
	for _, upd := range req.Updates {
		p := filepath.Clean(strings.TrimSpace(upd.Path))
		if p == "" || p == "." {
			continue
		}
		var bestLibID string
		bestLen := -1
		for i := range libs {
			for _, root := range libs[i].AllPaths() {
				cleanRoot := filepath.Clean(strings.TrimSpace(root))
				if cleanRoot == "" {
					continue
				}
				if pathWithinRoot(p, cleanRoot) && len(cleanRoot) > bestLen {
					bestLen = len(cleanRoot)
					bestLibID = libs[i].ID
				}
			}
		}
		if bestLibID != "" {
			matched[bestLibID] = true
		}
	}

	if len(matched) == 0 {
		h.scanAllLibraries()
	} else {
		for libID := range matched {
			h.triggerLibraryScan(libID)
		}
	}
	c.Status(http.StatusNoContent)
}

func pathWithinRoot(target, root string) bool {
	if target == root {
		return true
	}
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (h *Handler) resolveLibraryIDForItem(itemUUID string) string {
	if h.libraryRepo != nil {
		if _, err := h.libraryRepo.FindByID(itemUUID); err == nil {
			return itemUUID
		}
	}
	if seriesUUID, _, ok := parseVirtualSeasonUUID(itemUUID); ok && h.seriesRepo != nil {
		if s, err := h.seriesRepo.FindByIDOnly(seriesUUID); err == nil && s != nil {
			return s.LibraryID
		}
	}
	if h.seriesRepo != nil {
		if s, err := h.seriesRepo.FindByIDOnly(itemUUID); err == nil && s != nil {
			return s.LibraryID
		}
	}
	if h.mediaRepo != nil {
		if m, err := h.mediaRepo.FindByID(itemUUID); err == nil && m != nil {
			return m.LibraryID
		}
	}
	return ""
}

func (h *Handler) scanAllLibraries() {
	if h.libraryRepo == nil || h.libraryScanner == nil {
		return
	}
	libs, err := h.libraryRepo.List()
	if err != nil {
		return
	}
	for i := range libs {
		h.triggerLibraryScan(libs[i].ID)
	}
}

func (h *Handler) triggerLibraryScan(libraryID string) {
	if h.libraryScanner == nil || libraryID == "" {
		return
	}
	if err := h.libraryScanner.Scan(libraryID); err != nil {
		if errors.Is(err, service.ErrScanInProgress) || errors.Is(err, service.ErrDirectoryBusy) {
			return
		}
		if h.logger != nil {
			h.logger.Warnf("[emby] 触发媒体库刷新失败 library=%s err=%v", libraryID, err)
		}
	}
}

// FiltersHandler 对应 GET /Items/Filters（旧版）。
func (h *Handler) FiltersHandler(c *gin.Context) {
	h = h.browse(c)
	parentUUID := h.resolveID(queryInsensitive(c, "ParentId"))
	c.JSON(http.StatusOK, h.buildQueryFilters(parentUUID))
}

// Filters2Handler 对应 GET /Items/Filters2（新版，Yamby / Hills / Jellyfin 等使用）。
func (h *Handler) Filters2Handler(c *gin.Context) {
	h = h.browse(c)
	parentUUID := h.resolveID(queryInsensitive(c, "ParentId"))
	c.JSON(http.StatusOK, h.buildQueryFilters(parentUUID))
}

// buildQueryFilters 聚合当前媒体库（或全库）可用的筛选维度（覆盖完整可见电影与剧集）。
func (h *Handler) buildQueryFilters(parentUUID string) gin.H {
	genres := make(map[string]struct{})
	ratings := make(map[string]struct{})
	years := make(map[int]struct{})
	if medias, err := h.listAllNonEpisodeMedia(parentUUID); err == nil {
		for i := range medias {
			m := &medias[i]
			for _, g := range splitGenres(m.Genres) {
				genres[g] = struct{}{}
			}
			if m.MPAA != "" {
				ratings[m.MPAA] = struct{}{}
			}
			if m.Year > 0 {
				years[m.Year] = struct{}{}
			}
		}
	}
	if seriesList, err := h.listAllSeries(parentUUID); err == nil {
		for i := range seriesList {
			s := &seriesList[i]
			for _, g := range splitGenres(s.Genres) {
				genres[g] = struct{}{}
			}
			if s.Year > 0 {
				years[s.Year] = struct{}{}
			}
		}
	}

	genreList := make([]string, 0, len(genres))
	for g := range genres {
		genreList = append(genreList, g)
	}
	sort.Strings(genreList)

	ratingList := make([]string, 0, len(ratings))
	for r := range ratings {
		ratingList = append(ratingList, r)
	}
	sort.Strings(ratingList)

	yearList := make([]int, 0, len(years))
	for y := range years {
		yearList = append(yearList, y)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(yearList)))
	yearStrs := make([]string, 0, len(yearList))
	for _, y := range yearList {
		yearStrs = append(yearStrs, strconv.Itoa(y))
	}

	return gin.H{
		"Genres":          genreList,
		"Tags":            []string{},
		"OfficialRatings": ratingList,
		"Years":           yearStrs,
	}
}

// ==================== 空集合端点 ====================

func (h *Handler) IntrosHandler(c *gin.Context) {
	c.JSON(http.StatusOK, []BaseItemDto{})
}

func (h *Handler) LocalTrailersHandler(c *gin.Context) {
	c.JSON(http.StatusOK, []BaseItemDto{})
}

func (h *Handler) AdditionalPartsHandler(c *gin.Context) {
	c.JSON(http.StatusOK, []BaseItemDto{})
}

func (h *Handler) SpecialFeaturesHandler(c *gin.Context) {
	c.JSON(http.StatusOK, []BaseItemDto{})
}
