package handler

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/repository"
	"github.com/nowen-video/nowen-video/internal/service"
	"go.uber.org/zap"
)

// MediaHandler 媒体处理器
type MediaHandler struct {
	mediaService    *service.MediaService
	personRepo      *repository.PersonRepo
	mediaPersonRepo *repository.MediaPersonRepo
	logger          *zap.SugaredLogger
}

// List 获取媒体列表
func (h *MediaHandler) List(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	libraryID := c.Query("library_id")

	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 20
	}

	media, total, err := h.mediaService.ForCatalog(requestCatalog(c)).ListMedia(page, size, libraryID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "获取媒体列表失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data":  media,
		"total": total,
		"page":  page,
		"size":  size,
	})
}

// Detail 获取媒体详情
func (h *MediaHandler) Detail(c *gin.Context) {
	id := c.Param("id")
	media, err := h.mediaService.ForCatalog(requestCatalog(c)).GetDetail(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "媒体不存在"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": media})
}

// Versions 获取同片多版本列表（供前端版本切换 UI 使用）
// GET /api/media/:id/versions
func (h *MediaHandler) Versions(c *gin.Context) {
	id := c.Param("id")
	versions, err := h.mediaService.ForCatalog(requestCatalog(c)).GetVersions(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "媒体不存在"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data":  versions,
		"total": len(versions),
	})
}

// DetailEnhanced 获取增强的媒体详情（包含技术规格、媒体库信息、播放统计）
func (h *MediaHandler) DetailEnhanced(c *gin.Context) {
	id := c.Param("id")
	enhanced, err := h.mediaService.ForCatalog(requestCatalog(c)).GetDetailEnhanced(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "媒体不存在"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": enhanced})
}

// Recent 最近添加
func (h *MediaHandler) Recent(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	media, err := h.mediaService.ForCatalog(requestCatalog(c)).Recent(limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "获取最近媒体失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": media})
}

// RecentAggregated 最近添加（聚合模式：剧集按合集聚合）
func (h *MediaHandler) RecentAggregated(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	media, series, err := h.mediaService.ForCatalog(requestCatalog(c)).RecentAggregated(limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "获取最近媒体失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"media":  media,
		"series": series,
	})
}

// ListAggregated 获取媒体列表（聚合模式：仅返回独立媒体，不包含已归入合集的剧集）
func (h *MediaHandler) ListAggregated(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	libraryID := c.Query("library_id")

	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 20
	}

	media, total, err := h.mediaService.ForCatalog(requestCatalog(c)).ListMediaAggregated(page, size, libraryID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "获取媒体列表失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data":  media,
		"total": total,
		"page":  page,
		"size":  size,
	})
}

// ListMixed 获取混合列表（电影+剧集合集按稳定条件筛选、排序和分页）
func (h *MediaHandler) ListMixed(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	yearFrom, _ := strconv.Atoi(c.Query("year_from"))
	yearTo, _ := strconv.Atoi(c.Query("year_to"))
	minRating, _ := strconv.ParseFloat(c.Query("min_rating"), 64)

	if page < 1 {
		page = 1
	}
	// size 上限保留 2000 以兼容旧 Web 的全量模式；移动端 Paging 使用更小分页。
	if size < 1 || size > 2000 {
		size = 20
	}

	result, err := h.mediaService.ForCatalog(requestCatalog(c)).ListMixedFiltered(page, size, service.MixedListFilter{
		LibraryID:   c.Query("library_id"),
		ContentType: c.Query("type"),
		Genre:       c.Query("genre"),
		Genres:      c.Query("genres"), Country: c.Query("country"), MinRating: minRating, IncludeFacets: c.Query("facets") == "1",
		Query:    c.Query("q"),
		YearFrom: yearFrom,
		YearTo:   yearTo,
		Sort:     c.Query("sort"),
		Order:    c.Query("order"),
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "获取混合列表失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data":         result.Items,
		"facets":       result.Facets,
		"total":        result.Total,
		"movie_count":  result.MovieCount,
		"series_count": result.SeriesCount,
		"page":         page,
		"size":         size,
	})
}

// RecentMixed 最近添加混合列表（电影+合集按时间混合排列）
func (h *MediaHandler) RecentMixed(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	items, err := h.mediaService.ForCatalog(requestCatalog(c)).RecentMixed(limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "获取最近媒体失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": items})
}

// Continue 继续观看
func (h *MediaHandler) Continue(c *gin.Context) {
	userID, _ := c.Get("user_id")
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))

	histories, err := h.mediaService.ForCatalog(requestCatalog(c)).ContinueWatching(userID.(string), limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "获取续播列表失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": histories})
}

// Search 搜索媒体
func (h *MediaHandler) Search(c *gin.Context) {
	keyword := c.Query("q")
	if keyword == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "搜索关键词不能为空"})
		return
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))

	media, total, err := h.mediaService.ForCatalog(requestCatalog(c)).Search(keyword, page, size)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "搜索失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data":  media,
		"total": total,
		"page":  page,
		"size":  size,
	})
}

// SearchAdvanced 高级搜索（支持多条件筛选和排序）
// GET /api/search/advanced?q=xxx&type=movie&genre=动作&year_min=2020&year_max=2025&min_rating=7&sort_by=rating&sort_order=desc&page=1&size=20
func (h *MediaHandler) SearchAdvanced(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	yearMin, _ := strconv.Atoi(c.DefaultQuery("year_min", "0"))
	yearMax, _ := strconv.Atoi(c.DefaultQuery("year_max", "0"))
	minRating, _ := strconv.ParseFloat(c.DefaultQuery("min_rating", "0"), 64)

	params := repository.SearchAdvancedParams{
		Keyword:   c.Query("q"),
		MediaType: c.Query("type"),
		Genre:     c.Query("genre"),
		YearMin:   yearMin,
		YearMax:   yearMax,
		MinRating: minRating,
		SortBy:    c.DefaultQuery("sort_by", "created_at"),
		SortOrder: c.DefaultQuery("sort_order", "desc"),
		Page:      page,
		Size:      size,
	}

	media, total, err := h.mediaService.ForCatalog(requestCatalog(c)).SearchAdvanced(params)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "搜索失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data":  media,
		"total": total,
		"page":  page,
		"size":  size,
	})
}

// SearchMixed 混合搜索（同时搜索媒体和合集）
// GET /api/search/mixed?q=xxx&page=1&size=20
func (h *MediaHandler) SearchMixed(c *gin.Context) {
	keyword := c.Query("q")
	if keyword == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "搜索关键词不能为空"})
		return
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))

	result, err := h.mediaService.ForCatalog(requestCatalog(c)).SearchMixed(keyword, page, size)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "搜索失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"media":        result.Media,
		"series":       result.Series,
		"media_total":  result.MediaTotal,
		"series_total": result.SeriesTotal,
		"page":         page,
		"size":         size,
	})
}

// GetPersons 获取媒体的演职人员列表
func (h *MediaHandler) GetPersons(c *gin.Context) {
	mediaID := c.Param("id")
	credits := h.mediaPersonRepo
	if catalog := requestCatalog(c); catalog != nil {
		credits = catalog.MediaPerson
	}
	persons, err := credits.ListByMediaID(mediaID)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"data": []interface{}{}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": persons})
}

// GetPersonDetail 获取演员详情或搜索演职人员。
// GET /api/persons/:id
// GET /api/persons/search?q=xxx&limit=10
func (h *MediaHandler) GetPersonDetail(c *gin.Context) {
	personID := c.Param("id")
	peopleRepo := h.personRepo
	if catalog := requestCatalog(c); catalog != nil {
		peopleRepo = catalog.Person
	}
	if personID == "search" {
		keyword := strings.TrimSpace(c.Query("q"))
		if keyword == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "搜索关键词不能为空"})
			return
		}
		limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))
		if limit < 1 || limit > 50 {
			limit = 10
		}
		people, err := peopleRepo.Search(keyword, limit)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "人物搜索失败"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": people})
		return
	}

	person, err := peopleRepo.FindByID(personID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "person not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": person})
}

// GetPersonMedia 获取某个演员参演的所有影视作品
// GET /api/persons/:id/media
func (h *MediaHandler) GetPersonMedia(c *gin.Context) {
	personID := c.Param("id")

	people := h.mediaPersonRepo
	if catalog := requestCatalog(c); catalog != nil {
		people = catalog.MediaPerson
	}
	// 查询该演员参演的电影
	media, err := people.ListMediaByPersonID(personID)
	if err != nil {
		media = nil
	}

	// 查询该演员参演的剧集
	series, err := people.ListSeriesByPersonID(personID)
	if err != nil {
		series = nil
	}

	c.JSON(http.StatusOK, gin.H{
		"media":  media,
		"series": series,
	})
}

// PersonProfile 获取演员头像图片
// GET /api/persons/:id/profile
func (h *MediaHandler) PersonProfile(c *gin.Context) {
	peopleRepo := h.personRepo
	if catalog := requestCatalog(c); catalog != nil {
		peopleRepo = catalog.Person
	}
	personID := c.Param("id")
	person, err := peopleRepo.FindByID(personID)
	if err != nil || person.ProfileURL == "" {
		servePersonProfilePlaceholder(c)
		return
	}

	// 本地路径
	if _, statErr := os.Stat(person.ProfileURL); statErr != nil {
		servePersonProfilePlaceholder(c)
		return
	}

	fileInfo, statErr := os.Stat(person.ProfileURL)
	if statErr != nil {
		servePersonProfilePlaceholder(c)
		return
	}

	etag := fmt.Sprintf(`"%x-%x"`, fileInfo.ModTime().UnixNano(), fileInfo.Size())
	c.Header("ETag", etag)

	if match := c.GetHeader("If-None-Match"); match == etag {
		c.Status(http.StatusNotModified)
		return
	}

	ext := strings.ToLower(filepath.Ext(person.ProfileURL))
	switch ext {
	case ".jpg", ".jpeg":
		c.Header("Content-Type", "image/jpeg")
	case ".png":
		c.Header("Content-Type", "image/png")
	case ".webp":
		c.Header("Content-Type", "image/webp")
	default:
		c.Header("Content-Type", "application/octet-stream")
	}

	c.Header("Cache-Control", "public, max-age=86400, must-revalidate")
	c.File(person.ProfileURL)
}

// servePersonProfilePlaceholder 返回演员头像占位 SVG
func servePersonProfilePlaceholder(c *gin.Context) {
	c.Header("Content-Type", "image/svg+xml")
	c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
	c.Header("Pragma", "no-cache")
	c.String(http.StatusOK, `<svg xmlns="http://www.w3.org/2000/svg" width="185" height="185" viewBox="0 0 185 185"><rect fill="#1e1e2e" width="185" height="185" rx="16"/><circle cx="92.5" cy="70" r="30" fill="#334155"/><ellipse cx="92.5" cy="155" rx="50" ry="40" fill="#334155"/></svg>`)
}
