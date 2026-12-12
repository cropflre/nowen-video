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

// SeriesHandler 剧集合集处理器
type SeriesHandler struct {
	seriesService   *service.SeriesService
	mediaPersonRepo *repository.MediaPersonRepo
	logger          *zap.SugaredLogger
}

// List 获取剧集合集列表
func (h *SeriesHandler) List(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	libraryID := c.Query("library_id")

	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 20
	}

	series, total, err := h.seriesService.ForCatalog(requestCatalog(c)).ListSeries(page, size, libraryID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "获取剧集列表失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data":  series,
		"total": total,
		"page":  page,
		"size":  size,
	})
}

// Detail 获取剧集合集详情（含所有剧集）
func (h *SeriesHandler) Detail(c *gin.Context) {
	id := c.Param("id")
	series, err := h.seriesService.ForCatalog(requestCatalog(c)).GetSeriesDetail(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "剧集不存在"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": series})
}

// Seasons 获取季列表（季视图）
func (h *SeriesHandler) Seasons(c *gin.Context) {
	id := c.Param("id")
	seasons, err := h.seriesService.ForCatalog(requestCatalog(c)).GetSeasons(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "获取季列表失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": seasons})
}

// SeasonEpisodes 获取指定季的剧集列表（集视图）
func (h *SeriesHandler) SeasonEpisodes(c *gin.Context) {
	id := c.Param("id")
	seasonNum, _ := strconv.Atoi(c.Param("season"))

	episodes, err := h.seriesService.ForCatalog(requestCatalog(c)).GetSeasonEpisodes(id, seasonNum)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "获取剧集列表失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": episodes})
}

// NextEpisode 获取下一集
func (h *SeriesHandler) NextEpisode(c *gin.Context) {
	id := c.Param("id")
	season, _ := strconv.Atoi(c.Query("season"))
	episode, _ := strconv.Atoi(c.Query("episode"))

	next, err := h.seriesService.ForCatalog(requestCatalog(c)).GetNextEpisode(id, season, episode)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "获取下一集失败"})
		return
	}
	if next == nil {
		c.JSON(http.StatusOK, gin.H{"data": nil, "message": "已是最后一集"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": next})
}

// Poster 获取剧集合集海报图片
func (h *SeriesHandler) Poster(c *gin.Context) {
	id := c.Param("id")
	posterPath, err := h.seriesService.ForCatalog(requestCatalog(c)).GetSeriesPosterPath(id)
	if err != nil || posterPath == "" {
		// 返回美观的占位图（禁止缓存，确保海报就绪后能立即生效）
		c.Header("Content-Type", "image/svg+xml")
		c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
		c.Header("Pragma", "no-cache")
		c.Header("X-Poster-Placeholder", "true")
		c.String(http.StatusOK, posterPlaceholderSVG)
		return
	}

	// 基于文件修改时间生成 ETag
	fileInfo, statErr := os.Stat(posterPath)
	if statErr != nil {
		c.Header("Content-Type", "image/svg+xml")
		c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
		c.Header("X-Poster-Placeholder", "true")
		c.String(http.StatusOK, posterPlaceholderSVG)
		return
	}

	etag := fmt.Sprintf(`"%x-%x"`, fileInfo.ModTime().UnixNano(), fileInfo.Size())
	c.Header("ETag", etag)

	if match := c.GetHeader("If-None-Match"); match == etag {
		c.Status(http.StatusNotModified)
		return
	}

	ext := strings.ToLower(filepath.Ext(posterPath))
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
	c.File(posterPath)
}

// Logo 获取剧集透明标题图。缺失时返回 404，让客户端回退为文字标题。
func (h *SeriesHandler) Logo(c *gin.Context) {
	id := c.Param("id")
	logoPath, err := h.seriesService.ForCatalog(requestCatalog(c)).GetSeriesLogoPath(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	if logoPath == "" {
		c.JSON(http.StatusNotFound, gin.H{"error": "剧集标题图不存在"})
		return
	}
	fileInfo, statErr := os.Stat(logoPath)
	if statErr != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "剧集标题图不可用"})
		return
	}
	etag := fmt.Sprintf(`"%x-%x"`, fileInfo.ModTime().UnixNano(), fileInfo.Size())
	c.Header("ETag", etag)
	if match := c.GetHeader("If-None-Match"); match == etag {
		c.Status(http.StatusNotModified)
		return
	}

	ext := strings.ToLower(filepath.Ext(logoPath))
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
	c.File(logoPath)
}

// Backdrop 获取剧集合集背景图片
func (h *SeriesHandler) Backdrop(c *gin.Context) {
	id := c.Param("id")
	series, err := h.seriesService.ForCatalog(requestCatalog(c)).GetSeriesDetail(id)
	if err != nil || series.BackdropPath == "" {
		// 返回透明占位图（禁止缓存）
		c.Header("Content-Type", "image/svg+xml")
		c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
		c.Header("Pragma", "no-cache")
		c.String(http.StatusOK, `<svg xmlns="http://www.w3.org/2000/svg" width="1280" height="720" viewBox="0 0 1280 720"><rect fill="#1e1e2e" width="1280" height="720"/></svg>`)
		return
	}

	fileInfo, statErr := os.Stat(series.BackdropPath)
	if statErr != nil {
		c.Header("Content-Type", "image/svg+xml")
		c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
		c.String(http.StatusOK, `<svg xmlns="http://www.w3.org/2000/svg" width="1280" height="720" viewBox="0 0 1280 720"><rect fill="#1e1e2e" width="1280" height="720"/></svg>`)
		return
	}

	etag := fmt.Sprintf(`"%x-%x"`, fileInfo.ModTime().UnixNano(), fileInfo.Size())
	c.Header("ETag", etag)

	if match := c.GetHeader("If-None-Match"); match == etag {
		c.Status(http.StatusNotModified)
		return
	}

	ext := strings.ToLower(filepath.Ext(series.BackdropPath))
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
	c.File(series.BackdropPath)
}

// GetPersons 获取剧集合集的演职人员列表
func (h *SeriesHandler) GetPersons(c *gin.Context) {
	seriesID := c.Param("id")
	credits := h.mediaPersonRepo
	if catalog := requestCatalog(c); catalog != nil {
		credits = catalog.MediaPerson
	}
	persons, err := credits.ListBySeriesID(seriesID)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"data": []interface{}{}})
		return
	}

	// 去重：相同 person_id + role 只保留第一条（兜底，合并时已去重）
	seen := make(map[string]bool)
	deduped := make([]interface{}, 0, len(persons))
	for _, p := range persons {
		key := p.PersonID + ":" + p.Role
		if seen[key] {
			continue
		}
		seen[key] = true
		deduped = append(deduped, p)
	}

	c.JSON(http.StatusOK, gin.H{"data": deduped})
}
