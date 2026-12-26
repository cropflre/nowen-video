package emby

import (
	"net/http"
	"sort"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/model"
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
		out = append(out, gin.H{
			"Name":           lib.Name,
			"ItemId":         view.Id,
			"Id":             view.Id,
			"Locations":      lib.AllPaths(),
			"CollectionType": view.CollectionType,
			"LibraryOptions": gin.H{
				"PathInfos": []gin.H{},
			},
		})
	}
	c.JSON(http.StatusOK, out)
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

// buildQueryFilters 聚合当前媒体库（或全库）可用的筛选维度（覆盖电影与剧集）。
func (h *Handler) buildQueryFilters(parentUUID string) gin.H {
	medias, _, _ := h.mediaRepo.List(1, 3000, parentUUID)

	genres := make(map[string]struct{})
	ratings := make(map[string]struct{})
	years := make(map[int]struct{})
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

	var seriesList []model.Series
	if parentUUID != "" {
		seriesList, _ = h.seriesRepo.ListByLibraryID(parentUUID)
	} else {
		seriesList, _, _ = h.seriesRepo.List(1, 2000, "")
	}
	for i := range seriesList {
		s := &seriesList[i]
		for _, g := range splitGenres(s.Genres) {
			genres[g] = struct{}{}
		}
		if s.Year > 0 {
			years[s.Year] = struct{}{}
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
