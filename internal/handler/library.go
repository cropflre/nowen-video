package handler

import (
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/service"
	"go.uber.org/zap"
)

// normalizeLibraryPaths 将 Paths 和 Path 合并为单一的完整路径列表，去除空白与重复项
// paths 优先；若 paths 为空则退化为 [path]。结果可能为空切片。
func normalizeLibraryPaths(paths []string, path string) []string {
	out := make([]string, 0, len(paths)+1)
	seen := make(map[string]bool)
	append1 := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		out = append(out, p)
	}
	if len(paths) > 0 {
		for _, p := range paths {
			append1(p)
		}
	} else {
		append1(path)
	}
	return out
}

// LibraryHandler 媒体库处理器
type LibraryHandler struct {
	libService *service.LibraryService
	permSvc    *service.PermissionService
	logger     *zap.SugaredLogger
}

// CreateLibraryRequest 创建媒体库请求
type CreateLibraryRequest struct {
	Name string `json:"name" binding:"required"`
	// Path 主路径（保留以兼容旧客户端）。如传入 Paths 则以 Paths[0] 为主路径
	Path string `json:"path"`
	// Paths 完整的媒体文件夹列表（支持多个）。与 Path 二选一，优先使用 Paths
	Paths []string `json:"paths"`
	Type  string   `json:"type" binding:"required,oneof=movie tvshow mixed other jav"`
	// 高级设置
	PreferLocalNFO    *bool   `json:"prefer_local_nfo"`
	EnableFileFilter  *bool   `json:"enable_file_filter"`
	MinFileSize       *int    `json:"min_file_size"`
	MetadataLang      *string `json:"metadata_lang"`
	AllowAdultContent *bool   `json:"allow_adult_content"`
	ContentMode       *string `json:"content_mode"`        // standard / jav
	IsPrivate         *bool   `json:"is_private"`          // 私密库
	AdultOnlineScrape *bool   `json:"adult_online_scrape"` // 番号库联网按番号补全
	AutoDownloadSub   *bool   `json:"auto_download_sub"`
	// 扫描行为设置
	AutoScrapeMetadata *bool `json:"auto_scrape_metadata"`
	// AI 自动整理：off / rule_only / ai_assisted
	AutoOrganizeMode *string `json:"auto_organize_mode"`
	// 硬链接整理输出目录（为空=不落盘）
	OrganizeOutputDir *string `json:"organize_output_dir"`
	// 媒体库级别设置
	EnableFileWatch *bool `json:"enable_file_watch"`
}

// UpdateLibraryRequest 更新媒体库请求（所有字段可选）
type UpdateLibraryRequest struct {
	Name *string `json:"name"`
	// Path 主路径（保留）。传入 Paths 时优先使用 Paths
	Path  *string  `json:"path"`
	Paths []string `json:"paths"`
	Type  *string  `json:"type"`
	// 高级设置
	PreferLocalNFO    *bool   `json:"prefer_local_nfo"`
	EnableFileFilter  *bool   `json:"enable_file_filter"`
	MinFileSize       *int    `json:"min_file_size"`
	MetadataLang      *string `json:"metadata_lang"`
	AllowAdultContent *bool   `json:"allow_adult_content"`
	ContentMode       *string `json:"content_mode"`
	IsPrivate         *bool   `json:"is_private"`
	ConfirmUnprivate  bool    `json:"confirm_unprivate"` // 取消私密属性须独立确认
	AdultOnlineScrape *bool   `json:"adult_online_scrape"`
	AutoDownloadSub   *bool   `json:"auto_download_sub"`
	// 扫描行为设置
	AutoScrapeMetadata *bool `json:"auto_scrape_metadata"`
	// AI 自动整理：off / rule_only / ai_assisted
	AutoOrganizeMode *string `json:"auto_organize_mode"`
	// 硬链接整理输出目录（为空=不落盘）
	OrganizeOutputDir *string `json:"organize_output_dir"`
	// 媒体库级别设置
	EnableFileWatch *bool `json:"enable_file_watch"`
}

// List 获取所有媒体库（按用户权限过滤）
func (h *LibraryHandler) List(c *gin.Context) {
	libs, err := h.libService.List()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "获取媒体库列表失败"})
		return
	}
	// 管理员不限制；普通用户按 UserPermission 过滤
	if role, _ := c.Get("role"); role != "admin" && h.permSvc != nil {
		if uid, ok := c.Get("user_id"); ok {
			libs = h.permSvc.FilterLibraries(uid.(string), libs)
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": libs})
}

// Create 创建媒体库
func (h *LibraryHandler) Create(c *gin.Context) {
	var req CreateLibraryRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求参数无效"})
		return
	}

	// 归一化路径列表：优先使用 Paths，其次 Path
	paths := normalizeLibraryPaths(req.Paths, req.Path)
	if len(paths) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请至少指定一个媒体文件夹路径"})
		return
	}

	// 逐个校验每个路径是否存在且为目录
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			if os.IsNotExist(err) {
				c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("路径不存在: %s，请检查路径是否正确以及Docker卷映射是否配置", p)})
				return
			}
			if os.IsPermission(err) {
				c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("无权限访问路径: %s，请检查文件权限", p)})
				return
			}
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("访问路径失败 %s: %v", p, err)})
			return
		}
		if !info.IsDir() {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("路径不是目录: %s", p)})
			return
		}
	}

	libType := req.Type
	contentMode := "standard"
	if req.ContentMode != nil && strings.TrimSpace(*req.ContentMode) != "" {
		contentMode = strings.ToLower(strings.TrimSpace(*req.ContentMode))
	}
	if libType == "jav" {
		contentMode = "jav"
		libType = "movie" // 番号库复用电影播放模型，保持 Android/Web 播放契约兼容
	}
	if contentMode != "standard" && contentMode != "jav" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "content_mode 取值非法（应为 standard / jav）"})
		return
	}

	if contentMode == "jav" && libType != "movie" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "按番号匹配仅适用于电影库"})
		return
	}
	if req.AutoOrganizeMode != nil && !model.IsValidAutoOrganizeMode(*req.AutoOrganizeMode) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "auto_organize_mode 取值非法"})
		return
	}

	lib, err := h.libService.CreateConfigured(req.Name, paths, libType, func(lib *model.Library) {
		lib.ContentMode = contentMode
		if contentMode == "jav" {
			// 新建专用番号库默认私密（仅管理员与显式授权非儿童账号可见）且允许番号刮削
			lib.IsPrivate = true
			lib.AllowAdultContent = true
			lib.AdultOnlineScrape = true
		}
		if req.PreferLocalNFO != nil {
			lib.PreferLocalNFO = *req.PreferLocalNFO
		}
		if req.EnableFileFilter != nil {
			lib.EnableFileFilter = *req.EnableFileFilter
		}
		if req.MinFileSize != nil {
			lib.MinFileSize = *req.MinFileSize
		}
		if req.MetadataLang != nil {
			lib.MetadataLang = *req.MetadataLang
		}
		if req.AllowAdultContent != nil {
			lib.AllowAdultContent = *req.AllowAdultContent
		}
		if req.IsPrivate != nil {
			lib.IsPrivate = *req.IsPrivate
		}
		if req.AdultOnlineScrape != nil {
			lib.AdultOnlineScrape = *req.AdultOnlineScrape
		}
		if req.AutoDownloadSub != nil {
			lib.AutoDownloadSub = *req.AutoDownloadSub
		}
		if req.AutoScrapeMetadata != nil {
			lib.AutoScrapeMetadata = *req.AutoScrapeMetadata
		}
		if req.AutoOrganizeMode != nil {
			lib.AutoOrganizeMode = *req.AutoOrganizeMode
		}
		if req.OrganizeOutputDir != nil {
			lib.OrganizeOutputDir = strings.TrimSpace(*req.OrganizeOutputDir)
		}
		if req.EnableFileWatch != nil {
			lib.EnableFileWatch = *req.EnableFileWatch
		}

		normalizeLibraryMode(lib)
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "创建媒体库失败"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"data": lib})
}

// The matching mode is independent of legacy adult-result preferences.
func normalizeLibraryMode(lib *model.Library) {
	if lib.IsJavLibrary() {
		lib.IsPrivate = true
		lib.AutoOrganizeMode = model.AutoOrganizeOff
		lib.AutoDownloadSub = false
		if !lib.AdultOnlineScrape {
			lib.PreferLocalNFO = true
		}
	} else {
		lib.AdultOnlineScrape = false
	}
}

// Scan 触发扫描
func (h *LibraryHandler) Scan(c *gin.Context) {
	id := c.Param("id")
	if err := h.libService.Scan(id); err != nil {
		if err == service.ErrDirectoryBusy {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		if err == service.ErrScanInProgress {
			c.JSON(http.StatusAccepted, gin.H{
				"message": "扫描已在进行中",
				"data":    h.libService.ActiveScanPhases(),
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "扫描已启动"})
}

// ScanStatus 获取正在运行的扫描进度与最近失败原因
func (h *LibraryHandler) ScanStatus(c *gin.Context) {
	result := gin.H{"data": h.libService.ActiveScanPhases()}
	if failures, err := h.libService.RecentScanFailures(); err == nil {
		result["failures"] = failures
	} else {
		h.logger.Warnf("读取影片库更新失败原因出错: %v", err)
	}
	c.JSON(http.StatusOK, result)
}

// Delete 删除媒体库
func (h *LibraryHandler) Delete(c *gin.Context) {
	id := c.Param("id")
	if err := h.libService.Delete(id); err != nil {
		if err == service.ErrDirectoryBusy {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "删除媒体库失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "已删除"})
}

// Reindex 重建媒体库索引
func (h *LibraryHandler) Reindex(c *gin.Context) {
	id := c.Param("id")
	if err := h.libService.Reindex(id); err != nil {
		if err == service.ErrDirectoryBusy {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		if err == service.ErrScanInProgress {
			c.JSON(http.StatusAccepted, gin.H{
				"message": "扫描已在进行中",
				"data":    h.libService.ActiveScanPhases(),
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "重建索引已启动"})
}

// Update 更新媒体库设置
func (h *LibraryHandler) Update(c *gin.Context) {
	id := c.Param("id")
	var req UpdateLibraryRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求参数无效"})
		return
	}

	lib, err := h.libService.FindByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "媒体库不存在"})
		return
	}

	wasJav := lib.IsJavLibrary()
	wasPrivate := lib.IsPrivateLibrary()
	// 更新基础信息
	if req.Name != nil && *req.Name != "" {
		lib.Name = *req.Name
	}
	// 路径更新：优先使用 Paths（多路径）；如仅传 Path 则视为单路径媒体库
	var newPaths []string
	if len(req.Paths) > 0 {
		newPaths = normalizeLibraryPaths(req.Paths, "")
	} else if req.Path != nil && *req.Path != "" {
		// 单路径时保留已有的 ExtraPaths（避免旧客户端误清除）
		newPaths = append([]string{strings.TrimSpace(*req.Path)}, lib.AllPaths()[1:]...)
		newPaths = normalizeLibraryPaths(newPaths, "")
	}
	if len(newPaths) > 0 {
		// 对比是否有路径真正变更，变更就全量验证存在性
		oldPaths := lib.AllPaths()
		changed := len(oldPaths) != len(newPaths)
		if !changed {
			for i := range newPaths {
				if oldPaths[i] != newPaths[i] {
					changed = true
					break
				}
			}
		}
		if changed {
			for _, p := range newPaths {
				pathInfo, pathErr := os.Stat(p)
				if pathErr != nil {
					if os.IsNotExist(pathErr) {
						c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("路径不存在: %s", p)})
						return
					}
					if os.IsPermission(pathErr) {
						c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("无权限访问路径: %s", p)})
						return
					}
					c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("访问路径失败 %s: %v", p, pathErr)})
					return
				}
				if !pathInfo.IsDir() {
					c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("路径不是目录: %s", p)})
					return
				}
			}
		}
		lib.SetAllPaths(newPaths)
	}
	if req.Type != nil && *req.Type != "" {
		lib.Type = *req.Type
	}

	// 更新高级设置
	if req.PreferLocalNFO != nil {
		lib.PreferLocalNFO = *req.PreferLocalNFO
	}
	if req.EnableFileFilter != nil {
		lib.EnableFileFilter = *req.EnableFileFilter
	}
	if req.MinFileSize != nil {
		lib.MinFileSize = *req.MinFileSize
	}
	if req.MetadataLang != nil {
		lib.MetadataLang = *req.MetadataLang
	}
	if req.AllowAdultContent != nil {
		lib.AllowAdultContent = *req.AllowAdultContent
	}
	if req.ContentMode != nil && strings.TrimSpace(*req.ContentMode) != "" {
		mode := strings.ToLower(strings.TrimSpace(*req.ContentMode))
		if mode != "standard" && mode != "jav" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "content_mode 取值非法（应为 standard / jav）"})
			return
		}
		if mode == "jav" && !lib.IsJavLibrary() {
			lib.IsPrivate = true
			lib.AllowAdultContent = true
		}
		lib.ContentMode = mode
	}
	if lib.IsJavLibrary() && lib.Type != "movie" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "按番号匹配仅适用于电影库"})
		return
	}
	if wasJav && !lib.IsJavLibrary() {
		lib.IsPrivate = true
		lib.AllowAdultContent = false
	}
	if req.IsPrivate != nil && !lib.IsJavLibrary() {
		if wasPrivate && !*req.IsPrivate && !req.ConfirmUnprivate {
			c.JSON(http.StatusBadRequest, gin.H{"error": "取消私密库属性需要明确确认", "code": "CONFIRM_UNPRIVATE_REQUIRED", "requires_unprivate_confirm": true})
			return
		}
		lib.IsPrivate = *req.IsPrivate
	}
	if req.AdultOnlineScrape != nil {
		lib.AdultOnlineScrape = *req.AdultOnlineScrape
	}
	if req.AutoDownloadSub != nil {
		lib.AutoDownloadSub = *req.AutoDownloadSub
	}
	if req.AutoScrapeMetadata != nil {
		lib.AutoScrapeMetadata = *req.AutoScrapeMetadata
	}
	if req.AutoOrganizeMode != nil {
		if !model.IsValidAutoOrganizeMode(*req.AutoOrganizeMode) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "auto_organize_mode 取值非法（应为 off / rule_only / ai_assisted）"})
			return
		}
		lib.AutoOrganizeMode = *req.AutoOrganizeMode
	}
	if req.OrganizeOutputDir != nil {
		organizeOutputDir := strings.TrimSpace(*req.OrganizeOutputDir)
		lib.OrganizeOutputDir = organizeOutputDir
		// 虚拟化目录只是硬链接输出目录，不能替换媒体文件夹。
		// 媒体文件夹必须保留源目录，用于扫描和实时文件监控。
		if !lib.IsJavLibrary() && lib.AutoOrganizeMode == model.AutoOrganizeAIAssisted && organizeOutputDir != "" {
			if err := os.MkdirAll(organizeOutputDir, 0o755); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("创建 AI 整理输出目录失败: %s: %v", organizeOutputDir, err)})
				return
			}
		}
	}
	if req.EnableFileWatch != nil {
		lib.EnableFileWatch = *req.EnableFileWatch
	}

	normalizeLibraryMode(lib)
	if err := h.libService.Update(lib); err != nil {
		if err == service.ErrDirectoryBusy {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "更新媒体库失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": lib})
}

// DetectDuplicates 检测重复媒体
// GET /api/admin/libraries/:id/duplicates
func (h *LibraryHandler) DetectDuplicates(c *gin.Context) {
	libraryID := c.Param("id")
	groups, err := h.libService.DetectDuplicates(libraryID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "检测重复媒体失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data":  groups,
		"total": len(groups),
	})
}

// DetectAllDuplicates 检测所有媒体库的重复媒体
// GET /api/admin/duplicates
func (h *LibraryHandler) DetectAllDuplicates(c *gin.Context) {
	groups, err := h.libService.DetectDuplicates("")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "检测重复媒体失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data":  groups,
		"total": len(groups),
	})
}

// MarkDuplicates 标记重复媒体
// POST /api/admin/libraries/:id/mark-duplicates
func (h *LibraryHandler) MarkDuplicates(c *gin.Context) {
	libraryID := c.Param("id")
	count, err := h.libService.MarkDuplicates(libraryID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "标记重复媒体失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"message": fmt.Sprintf("已标记 %d 个重复文件", count),
		"marked":  count,
	})
}

func (h *LibraryHandler) DirectoryStatus(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, gin.H{"data": h.libService.DirectoryStatus(c.Param("id"), c.GetString("user_id"))})
}

func (h *LibraryHandler) PreviewDirectory(c *gin.Context) {
	var req service.DirectoryRequest
	if c.ShouldBindJSON(&req) != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "目录参数无效"})
		return
	}
	if err := h.libService.PreviewDirectory(c.Param("id"), c.GetString("user_id"), req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.Status(http.StatusAccepted)
}

func (h *LibraryHandler) ApplyDirectory(c *gin.Context) {
	var req struct {
		ID      string `json:"id"`
		Indices []int  `json:"indices"`
	}
	if c.ShouldBindJSON(&req) != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "选择的文件无效"})
		return
	}
	if err := h.libService.ApplyDirectory(c.Param("id"), c.GetString("user_id"), req.ID, req.Indices); err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	c.Status(http.StatusAccepted)
}
