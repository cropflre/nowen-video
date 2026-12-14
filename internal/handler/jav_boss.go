package handler

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/service"
)

// ==================== JavBoss 1:1 浏览与实体管理 Handlers ====================

func (h *JavHandler) ListIdols(c *gin.Context) {
	allowed, _, ok := h.resolveAllowedLibraries(c)
	if !ok {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权访问女优列表"})
		return
	}
	libID := c.Query("library_id")
	if libID != "" && allowed != nil && !slices.Contains(allowed, libID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "内容不存在"})
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "48"))
	minH, _ := strconv.Atoi(c.Query("min_height"))
	maxH, _ := strconv.Atoi(c.Query("max_height"))

	res, err := h.catalog.ListIdolsWithFacets(c.Request.Context(), service.JavIdolsFilter{
		UserID:       c.GetString("user_id"),
		AllowedLibs:  allowed,
		LibraryID:    libID,
		Query:        c.Query("q"),
		FavoriteOnly: c.Query("favorite_only") == "true" || c.Query("favorite_only") == "1",
		Cup:          c.Query("cup"),
		MinHeight:    minH,
		MaxHeight:    maxH,
		Sort:         c.Query("sort"),
		Page:         page,
		Size:         size,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, gin.H{
		"data":       res.Items,
		"total":      res.Total,
		"cup_counts": res.CupCounts,
		"page":       page,
		"size":       size,
	})
}

func (h *JavHandler) ServeIdolAvatar(c *gin.Context) {
	allowed, _, ok := h.resolveAllowedLibraries(c)
	if !ok {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	personID := c.Param("id")
	if h.assets == nil || personID == "" {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	if libraryID := c.Query("library_id"); libraryID != "" {
		if !slices.Contains(allowed, libraryID) {
			c.AbortWithStatus(http.StatusNotFound)
			return
		}
		allowed = []string{libraryID}
	}
	path, err := h.assets.ResolveIdolAvatar(c.Request.Context(), personID, allowed)
	if err != nil || path == "" {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	cleanPath := filepath.Clean(path)
	if _, err := os.Stat(cleanPath); err != nil {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.File(cleanPath)
}

func (h *JavHandler) ListStudios(c *gin.Context) {
	allowed, _, ok := h.resolveAllowedLibraries(c)
	if !ok {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权访问片商列表"})
		return
	}
	libID := c.Query("library_id")
	if libID != "" && allowed != nil && !slices.Contains(allowed, libID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "内容不存在"})
		return
	}
	items, err := h.catalog.ListStudios(
		c.Request.Context(),
		c.GetString("user_id"),
		allowed,
		libID,
		c.Query("q"),
		c.Query("favorite_only") == "true" || c.Query("favorite_only") == "1",
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, gin.H{"data": items, "total": len(items)})
}

func (h *JavHandler) ListSeries(c *gin.Context) {
	allowed, _, ok := h.resolveAllowedLibraries(c)
	if !ok {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权访问系列列表"})
		return
	}
	libID := c.Query("library_id")
	if libID != "" && allowed != nil && !slices.Contains(allowed, libID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "内容不存在"})
		return
	}
	items, err := h.catalog.ListSeries(
		c.Request.Context(),
		c.GetString("user_id"),
		allowed,
		libID,
		c.Query("q"),
		c.Query("favorite_only") == "true" || c.Query("favorite_only") == "1",
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, gin.H{"data": items, "total": len(items)})
}

func (h *JavHandler) ListPrefixes(c *gin.Context) {
	allowed, _, ok := h.resolveAllowedLibraries(c)
	if !ok {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权访问番号前缀列表"})
		return
	}
	libID := c.Query("library_id")
	if libID != "" && allowed != nil && !slices.Contains(allowed, libID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "内容不存在"})
		return
	}
	items, err := h.catalog.ListPrefixes(c.Request.Context(), allowed, libID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, gin.H{"data": items, "total": len(items)})
}

func (h *JavHandler) ListTagFacets(c *gin.Context) {
	allowed, _, ok := h.resolveAllowedLibraries(c)
	if !ok {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权访问标签列表"})
		return
	}
	libID := c.Query("library_id")
	if libID != "" && allowed != nil && !slices.Contains(allowed, libID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "内容不存在"})
		return
	}
	items, err := h.catalog.ListTagFacets(c.Request.Context(), allowed, libID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, gin.H{"data": items, "total": len(items)})
}

func (h *JavHandler) SetWorkPreference(c *gin.Context) {
	allowed, _, ok := h.resolveAllowedLibraries(c)
	if !ok {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权操作"})
		return
	}
	workID := c.Param("id")
	// 验证作品在授权范围内
	var work model.JavWork
	q := h.db.WithContext(c.Request.Context()).Model(&model.JavWork{}).Where("id = ?", workID)
	if allowed != nil {
		if len(allowed) == 0 {
			c.JSON(http.StatusNotFound, gin.H{"error": "作品不存在"})
			return
		}
		q = q.Where("library_id IN ?", allowed)
	}
	if err := q.First(&work).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "作品不存在"})
		return
	}
	var req struct {
		FavoriteRating float64 `json:"favorite_rating"`
		FavoriteGroup  string  `json:"favorite_group"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	pref, err := h.catalog.SetWorkPreference(c.Request.Context(), c.GetString("user_id"), workID, req.FavoriteRating, req.FavoriteGroup)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": pref})
}

func (h *JavHandler) SetEntityPreference(c *gin.Context) {
	_, _, ok := h.resolveAllowedLibraries(c)
	if !ok {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权操作"})
		return
	}
	var req struct {
		EntityType string `json:"entity_type" binding:"required"`
		EntityKey  string `json:"entity_key" binding:"required"`
		IsFavorite bool   `json:"is_favorite"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := h.catalog.SetEntityPreference(c.Request.Context(), c.GetString("user_id"), req.EntityType, req.EntityKey, req.IsFavorite); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"ok": true, "is_favorite": req.IsFavorite}})
}

func (h *JavHandler) CreateUserTag(c *gin.Context) {
	_, _, ok := h.resolveAllowedLibraries(c)
	if !ok {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权操作"})
		return
	}
	var req struct {
		Name     string `json:"name" binding:"required"`
		Category string `json:"category"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	tag, err := h.catalog.CreateUserTag(c.Request.Context(), c.GetString("user_id"), req.Name, req.Category)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": tag})
}

func (h *JavHandler) SetWorkUserTags(c *gin.Context) {
	allowed, _, ok := h.resolveAllowedLibraries(c)
	if !ok {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权操作"})
		return
	}
	workID := c.Param("id")
	var work model.JavWork
	q := h.db.WithContext(c.Request.Context()).Model(&model.JavWork{}).Where("id = ?", workID)
	if allowed != nil {
		if len(allowed) == 0 {
			c.JSON(http.StatusNotFound, gin.H{"error": "作品不存在"})
			return
		}
		q = q.Where("library_id IN ?", allowed)
	}
	if err := q.First(&work).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "作品不存在"})
		return
	}
	var req struct {
		TagIDs []string `json:"tag_ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	refs, err := h.catalog.SetWorkUserTags(c.Request.Context(), workID, req.TagIDs)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": refs})
}

// ==================== 管理员实体编辑与合并 Endpoints ====================

func (h *JavHandler) UpdateWorkMeta(c *gin.Context) {
	var in service.JavWorkQuickEditInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	updated, err := h.catalog.UpdateWorkMeta(c.Request.Context(), c.Param("id"), in, h.assets)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": updated})
}

func (h *JavHandler) UpdateIdol(c *gin.Context) {
	var in service.JavIdolUpdateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	prof, err := h.catalog.UpdateIdol(c.Request.Context(), c.Param("id"), in)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": prof})
}

func (h *JavHandler) MergeIdols(c *gin.Context) {
	var req struct {
		SourceID string `json:"source_id" binding:"required"`
		TargetID string `json:"target_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := h.catalog.MergeIdols(c.Request.Context(), req.SourceID, req.TargetID); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"ok": true}})
}

func (h *JavHandler) EnrichIdolAvatar(c *gin.Context) {
	personID := c.Param("id")
	var person model.Person
	if err := h.db.WithContext(c.Request.Context()).First(&person, "id = ?", personID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "女优不存在"})
		return
	}
	names := []string{person.Name}
	if person.OrigName != "" && person.OrigName != person.Name {
		names = append(names, person.OrigName)
	}
	var prof model.JavActorProfile
	if h.db.WithContext(c.Request.Context()).Where("person_id = ?", personID).First(&prof).Error == nil {
		if prof.ChineseName != "" {
			names = append(names, prof.ChineseName)
		}
	}
	if h.assets == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "资产服务不可用"})
		return
	}
	localPath, profileUpdated, err := h.assets.EnrichIdolProfileAndAvatar(c.Request.Context(), personID, names...)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"person_id":       personID,
		"avatar_path":     localPath,
		"profile_updated": profileUpdated,
	}})
}

func (h *JavHandler) EnrichLibraryIdols(c *gin.Context) {
	if h.assets == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "资产服务不可用"})
		return
	}
	var req struct {
		LibraryID string `json:"library_id"`
	}
	_ = c.ShouldBindJSON(&req)
	res, err := h.catalog.ListIdolsWithFacets(c.Request.Context(), service.JavIdolsFilter{
		UserID:    c.GetString("user_id"),
		LibraryID: strings.TrimSpace(req.LibraryID),
		Size:      200,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	enriched := 0
	skipped := 0
	failed := 0
	for _, idol := range res.Items {
		// 跳过资料完整且无早期乱码/异常罩杯污染的条目
		badRoman := idol.RomanName == "" || strings.ContainsRune(idol.RomanName, '\uFFFD') || strings.HasPrefix(strings.TrimSpace(idol.RomanName), "-")
		badCup := idol.Cup == "" || (strings.EqualFold(idol.Cup, "T") && idol.Bust == 0)
		if idol.HasAvatar && !badCup && idol.HeightCM > 0 && !badRoman && idol.ChineseName != "" {
			skipped++
			continue
		}
		names := append([]string{idol.Name}, idol.Aliases...)
		if idol.ChineseName != "" {
			names = append(names, idol.ChineseName)
		}
		if _, updated, err := h.assets.EnrichIdolProfileAndAvatar(c.Request.Context(), idol.PersonID, names...); err == nil && (updated || idol.HasAvatar) {
			enriched++
		} else {
			failed++
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"data": gin.H{
			"total":    len(res.Items),
			"enriched": enriched,
			"skipped":  skipped,
			"failed":   failed,
		},
	})
}

func (h *JavHandler) MergeStudios(c *gin.Context) {
	var req struct {
		SourceName string `json:"source_name" binding:"required"`
		TargetName string `json:"target_name" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	affected, err := h.catalog.MergeStudios(c.Request.Context(), req.SourceName, req.TargetName)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"affected": affected}})
}

func (h *JavHandler) UpdateSeriesTranslation(c *gin.Context) {
	var req struct {
		Name        string `json:"name" binding:"required"`
		ChineseName string `json:"chinese_name"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := h.catalog.UpdateSeriesTranslation(c.Request.Context(), strings.TrimSpace(req.Name), req.ChineseName); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"ok": true}})
}
