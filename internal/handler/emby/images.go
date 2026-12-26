package emby

import (
	"bytes"
	"container/list"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/model"
)

// ==================== 服务端缩略图复用缓存 ====================

type cachedThumb struct {
	key         string
	contentType string
	data        []byte
}

type thumbLRUCache struct {
	mu       sync.Mutex
	maxBytes int
	maxItems int
	curBytes int
	items    map[string]*list.Element
	order    *list.List
}

var globalThumbCache = &thumbLRUCache{
	maxBytes: 16 * 1024 * 1024, // 16 MiB 上限
	maxItems: 256,
	items:    make(map[string]*list.Element, 64),
	order:    list.New(),
}

func (c *thumbLRUCache) get(key string) ([]byte, string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return nil, "", false
	}
	c.order.MoveToFront(el)
	entry := el.Value.(*cachedThumb)
	return entry.data, entry.contentType, true
}

func (c *thumbLRUCache) set(key, contentType string, data []byte) {
	if len(data) == 0 || len(data) > c.maxBytes/4 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		entry := el.Value.(*cachedThumb)
		c.curBytes -= len(entry.data)
		entry.data = data
		entry.contentType = contentType
		c.curBytes += len(data)
		c.order.MoveToFront(el)
		return
	}
	el := c.order.PushFront(&cachedThumb{key: key, contentType: contentType, data: data})
	c.items[key] = el
	c.curBytes += len(data)
	for (c.curBytes > c.maxBytes || c.order.Len() > c.maxItems) && c.order.Len() > 0 {
		back := c.order.Back()
		if back == nil {
			break
		}
		evicted := back.Value.(*cachedThumb)
		delete(c.items, evicted.key)
		c.curBytes -= len(evicted.data)
		c.order.Remove(back)
	}
}

// ==================== Images ====================
//
// Emby/Jellyfin 客户端通过以下接口拉取海报/背景图/Logo/演员头像/用户头像：
//
//   GET /Items/{id}/Images/{type}
//   GET /Items/{id}/Images/{type}/{index}
//   GET /Persons/{name}/Images/{type}
//   GET /Persons/{name}/Images/{type}/{index}
//   GET /Users/{userId}/Images/{type}
//   GET /Users/{userId}/Images/{type}/{index}
//
// 支持 Primary / Backdrop / Thumb / Logo / Banner / Art 等类型，支持 ETag / 304
// 缓存协商以及 maxWidth / maxHeight / width / height / quality 按需缩放。

// ImageHandler 统一处理 /Items/{id}/Images/{type}(/{index})。
func (h *Handler) ImageHandler(c *gin.Context) {
	h = h.browse(c)
	embyID := c.Param("id")
	uuid := h.resolveID(embyID)
	if uuid == "" {
		c.Status(http.StatusNotFound)
		return
	}
	imgType := strings.ToLower(strings.TrimSpace(c.Param("type")))
	imgPath := h.resolveItemImage(uuid, imgType)
	h.serveImageFile(c, imgPath)
}

// PersonImageByNameHandler 对应 /Persons/{name}/Images/{type}(/{index})。
// Infuse / VidHub / Hills / Yamby / Emby Web / Kodi 点击或展示演员头像时常按姓名拉取。
func (h *Handler) PersonImageByNameHandler(c *gin.Context) {
	h = h.browse(c)
	rawName := c.Param("name")
	if decoded, err := url.PathUnescape(rawName); err == nil {
		rawName = decoded
	}
	rawName = strings.TrimSpace(rawName)
	if rawName == "" || h.personRepo == nil {
		c.Status(http.StatusNotFound)
		return
	}
	person, err := h.personRepo.FindByName(rawName)
	if err != nil || person == nil {
		// 也兼容直接传 ID
		if p2, err2 := h.personRepo.FindByID(h.resolveID(rawName)); err2 == nil && p2 != nil {
			person = p2
		} else {
			c.Status(http.StatusNotFound)
			return
		}
	}
	h.serveImageFile(c, person.ProfileURL)
}

// UserImageHandler 对应 /Users/{userId}/Images/{type}(/{index})。
func (h *Handler) UserImageHandler(c *gin.Context) {
	rawID := c.Param("userId")
	if rawID == "" {
		rawID = c.Param("id")
	}
	uuid := h.resolveID(rawID)
	if uuid == "" || h.userRepo == nil {
		c.Status(http.StatusNotFound)
		return
	}
	user, err := h.userRepo.FindByID(uuid)
	if err != nil || user == nil || strings.TrimSpace(user.Avatar) == "" {
		c.Status(http.StatusNotFound)
		return
	}
	if strings.HasPrefix(user.Avatar, "http://") || strings.HasPrefix(user.Avatar, "https://") {
		c.Redirect(http.StatusTemporaryRedirect, user.Avatar)
		return
	}
	h.serveImageFile(c, user.Avatar)
}

func (h *Handler) resolveItemImage(uuid, imgType string) string {
	switch imgType {
	case "primary", "":
		return h.resolvePrimaryImage(uuid)
	case "backdrop":
		return h.resolveBackdropImage(uuid)
	case "logo":
		return h.resolveLogoImage(uuid)
	case "thumb":
		if p := h.resolveBackdropImage(uuid); p != "" {
			return p
		}
		return h.resolvePrimaryImage(uuid)
	case "banner", "art", "disc", "box", "chapter", "screenshot":
		return ""
	default:
		return h.resolvePrimaryImage(uuid)
	}
}

func (h *Handler) serveImageFile(c *gin.Context, imgPath string) {
	imgPath = strings.TrimSpace(imgPath)
	if imgPath == "" {
		c.Status(http.StatusNotFound)
		return
	}
	// 远程图片链接（例如未下载到本地的头像 URL）
	if strings.HasPrefix(imgPath, "http://") || strings.HasPrefix(imgPath, "https://") {
		c.Redirect(http.StatusTemporaryRedirect, imgPath)
		return
	}
	fi, err := os.Stat(imgPath)
	if err != nil || fi.IsDir() {
		c.Status(http.StatusNotFound)
		return
	}

	maxW := firstPositiveIntQuery(c, "maxWidth", "width", "fillWidth")
	maxH := firstPositiveIntQuery(c, "maxHeight", "height", "fillHeight")
	quality := firstPositiveIntQuery(c, "quality")
	if quality <= 0 || quality > 100 {
		quality = 85
	}

	etag := fmt.Sprintf(`"%s"`, shortTag(fmt.Sprintf("%s|%d|%d|%dx%d|%d", imgPath, fi.Size(), fi.ModTime().UnixNano(), maxW, maxH, quality)))
	c.Header("ETag", etag)
	if _, scoped := c.Get(scopedBrowseKey); scoped {
		c.Header("Cache-Control", "private, max-age=3600")
	} else {
		c.Header("Cache-Control", "public, max-age=86400")
	}

	if inm := c.GetHeader("If-None-Match"); inm != "" && inm == etag {
		c.Status(http.StatusNotModified)
		return
	}

	ext := strings.ToLower(filepath.Ext(imgPath))
	// 按需缩放 + 服务端 LRU 缩略图复用缓存
	if (maxW > 0 || maxH > 0) && (ext == ".jpg" || ext == ".jpeg" || ext == ".png") {
		if cached, contentType, hit := globalThumbCache.get(etag); hit {
			c.Header("Content-Type", contentType)
			c.Header("Content-Length", strconv.Itoa(len(cached)))
			if c.Request.Method == http.MethodHead {
				c.Status(http.StatusOK)
				return
			}
			c.Data(http.StatusOK, contentType, cached)
			return
		}
		if resized, contentType, ok := resizeImageFile(imgPath, ext, maxW, maxH, quality); ok {
			globalThumbCache.set(etag, contentType, resized)
			c.Header("Content-Type", contentType)
			c.Header("Content-Length", strconv.Itoa(len(resized)))
			if c.Request.Method == http.MethodHead {
				c.Status(http.StatusOK)
				return
			}
			c.Data(http.StatusOK, contentType, resized)
			return
		}
	}

	switch ext {
	case ".jpg", ".jpeg":
		c.Header("Content-Type", "image/jpeg")
	case ".png":
		c.Header("Content-Type", "image/png")
	case ".webp":
		c.Header("Content-Type", "image/webp")
	case ".gif":
		c.Header("Content-Type", "image/gif")
	default:
		c.Header("Content-Type", "application/octet-stream")
	}
	c.File(imgPath)
}

// resolvePrimaryImage 解析条目的海报文件路径。
// 覆盖：虚拟 Season → Media → Series → Person → MovieCollection → Playlist。
func (h *Handler) resolvePrimaryImage(uuid string) string {
	// 0) 虚拟 Season（seriesUUID|season|N）
	if seriesUUID, seasonNum, ok := parseVirtualSeasonUUID(uuid); ok {
		if h.seriesRepo != nil {
			if s, err := h.seriesRepo.FindByIDOnly(seriesUUID); err == nil && s != nil {
				if s.FolderPath != "" {
					candidates := []string{
						fmt.Sprintf("season%02d-poster.jpg", seasonNum),
						fmt.Sprintf("season%02d-poster.png", seasonNum),
						fmt.Sprintf("Season %d/poster.jpg", seasonNum),
						fmt.Sprintf("Season %02d/poster.jpg", seasonNum),
					}
					if seasonNum == 0 {
						candidates = append([]string{"season-specials-poster.jpg", "season-specials-poster.png"}, candidates...)
					}
					for _, n := range candidates {
						p := filepath.Join(s.FolderPath, n)
						if fileExists(p) {
							return p
						}
					}
				}
				return h.resolveSeriesPoster(s)
			}
		}
		return ""
	}

	// 1) Media
	if h.stream != nil {
		if path, err := h.stream.GetPosterPath(uuid); err == nil && fileExists(path) {
			return path
		}
	}
	if h.mediaRepo != nil {
		if m, err := h.mediaRepo.FindByID(uuid); err == nil && m != nil {
			if fileExists(m.PosterPath) {
				return m.PosterPath
			}
			if m.SeriesID != "" && h.seriesRepo != nil {
				if s, err := h.seriesRepo.FindByIDOnly(m.SeriesID); err == nil && s != nil {
					if p := h.resolveSeriesPoster(s); p != "" {
						return p
					}
				}
			}
		}
	}

	// 2) Series
	if h.seriesRepo != nil {
		if s, err := h.seriesRepo.FindByIDOnly(uuid); err == nil && s != nil {
			if p := h.resolveSeriesPoster(s); p != "" {
				return p
			}
		}
	}

	// 3) Person
	if h.personRepo != nil {
		if p, err := h.personRepo.FindByID(uuid); err == nil && p != nil && p.ProfileURL != "" {
			return p.ProfileURL
		}
	}

	// 4) MovieCollection (BoxSet)
	if h.collectionRepo != nil {
		if coll, err := h.collectionRepo.FindByID(uuid); err == nil && coll != nil {
			if fileExists(coll.PosterPath) {
				return coll.PosterPath
			}
			if medias, err := h.collectionRepo.GetMediaByCollectionID(coll.ID); err == nil {
				for i := range medias {
					if fileExists(medias[i].PosterPath) {
						return medias[i].PosterPath
					}
				}
			}
		}
	}

	// 5) Playlist
	if h.playlistRepo != nil {
		if pl, err := h.playlistRepo.FindByID(uuid); err == nil && pl != nil {
			for i := range pl.Items {
				if fileExists(pl.Items[i].Media.PosterPath) {
					return pl.Items[i].Media.PosterPath
				}
			}
		}
	}

	return ""
}

func (h *Handler) resolveSeriesPoster(s *model.Series) string {
	if s == nil {
		return ""
	}
	if fileExists(s.PosterPath) {
		return s.PosterPath
	}
	if s.FolderPath != "" {
		for _, n := range []string{"poster.jpg", "poster.png", "folder.jpg", "cover.jpg"} {
			candidate := filepath.Join(s.FolderPath, n)
			if fileExists(candidate) {
				return candidate
			}
		}
	}
	return ""
}

// resolveBackdropImage 解析背景图路径。
func (h *Handler) resolveBackdropImage(uuid string) string {
	if seriesUUID, _, ok := parseVirtualSeasonUUID(uuid); ok {
		uuid = seriesUUID
	}
	// Media
	if h.mediaRepo != nil {
		if m, err := h.mediaRepo.FindByID(uuid); err == nil && m != nil {
			if fileExists(m.BackdropPath) {
				return m.BackdropPath
			}
			if m.FilePath != "" {
				for _, n := range []string{"fanart.jpg", "backdrop.jpg", "fanart.png", "backdrop.png"} {
					candidate := filepath.Join(filepath.Dir(m.FilePath), n)
					if fileExists(candidate) {
						return candidate
					}
				}
			}
			if m.SeriesID != "" && h.seriesRepo != nil {
				if s, err := h.seriesRepo.FindByIDOnly(m.SeriesID); err == nil && s != nil {
					if p := h.resolveSeriesBackdrop(s); p != "" {
						return p
					}
				}
			}
		}
	}
	// Series
	if h.seriesRepo != nil {
		if s, err := h.seriesRepo.FindByIDOnly(uuid); err == nil && s != nil {
			if p := h.resolveSeriesBackdrop(s); p != "" {
				return p
			}
		}
	}
	// Collection: 取首部影片背景图
	if h.collectionRepo != nil {
		if medias, err := h.collectionRepo.GetMediaByCollectionID(uuid); err == nil {
			for i := range medias {
				if fileExists(medias[i].BackdropPath) {
					return medias[i].BackdropPath
				}
			}
		}
	}
	return ""
}

func (h *Handler) resolveSeriesBackdrop(s *model.Series) string {
	if s == nil {
		return ""
	}
	if fileExists(s.BackdropPath) {
		return s.BackdropPath
	}
	if s.FolderPath != "" {
		for _, n := range []string{"fanart.jpg", "backdrop.jpg", "fanart.png", "backdrop.png"} {
			candidate := filepath.Join(s.FolderPath, n)
			if fileExists(candidate) {
				return candidate
			}
		}
	}
	return ""
}

// resolveLogoImage 解析透明标题图（ClearLogo）路径。
func (h *Handler) resolveLogoImage(uuid string) string {
	if seriesUUID, _, ok := parseVirtualSeasonUUID(uuid); ok {
		uuid = seriesUUID
	}
	if h.mediaRepo != nil {
		if m, err := h.mediaRepo.FindByID(uuid); err == nil && m != nil {
			if fileExists(m.LogoPath) {
				return m.LogoPath
			}
			if m.FilePath != "" {
				for _, n := range []string{"clearlogo.png", "logo.png"} {
					candidate := filepath.Join(filepath.Dir(m.FilePath), n)
					if fileExists(candidate) {
						return candidate
					}
				}
			}
		}
	}
	if h.seriesRepo != nil {
		if s, err := h.seriesRepo.FindByIDOnly(uuid); err == nil && s != nil {
			if fileExists(s.LogoPath) {
				return s.LogoPath
			}
			if s.FolderPath != "" {
				for _, n := range []string{"clearlogo.png", "logo.png"} {
					candidate := filepath.Join(s.FolderPath, n)
					if fileExists(candidate) {
						return candidate
					}
				}
			}
		}
	}
	return ""
}

func fileExists(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

// resizeImageFile 使用标准库双线性插值等比缩小图片，避免引入第三方 CGo 依赖。
// 若原图已小于等于目标尺寸或解码失败，返回 ok=false，由调用方直接返回原文件。
func resizeImageFile(imgPath, ext string, maxW, maxH, quality int) ([]byte, string, bool) {
	f, err := os.Open(imgPath)
	if err != nil {
		return nil, "", false
	}
	defer f.Close()

	src, _, err := image.Decode(f)
	if err != nil {
		return nil, "", false
	}
	bounds := src.Bounds()
	srcW, srcH := bounds.Dx(), bounds.Dy()
	if srcW <= 0 || srcH <= 0 {
		return nil, "", false
	}

	dstW, dstH := fitDimensions(srcW, srcH, maxW, maxH)
	if dstW >= srcW && dstH >= srcH {
		return nil, "", false
	}

	dst := bilinearScale(src, dstW, dstH)
	var buf bytes.Buffer
	if ext == ".png" {
		if err := png.Encode(&buf, dst); err != nil {
			return nil, "", false
		}
		return buf.Bytes(), "image/png", true
	}
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, "", false
	}
	return buf.Bytes(), "image/jpeg", true
}

func fitDimensions(srcW, srcH, maxW, maxH int) (int, int) {
	scale := 1.0
	if maxW > 0 && srcW > maxW {
		if s := float64(maxW) / float64(srcW); s < scale {
			scale = s
		}
	}
	if maxH > 0 && srcH > maxH {
		if s := float64(maxH) / float64(srcH); s < scale {
			scale = s
		}
	}
	if scale >= 1.0 {
		return srcW, srcH
	}
	w := int(float64(srcW)*scale + 0.5)
	h := int(float64(srcH)*scale + 0.5)
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	return w, h
}

func bilinearScale(src image.Image, dstW, dstH int) *image.NRGBA {
	sb := src.Bounds()
	srcW, srcH := sb.Dx(), sb.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	xRatio := float64(srcW) / float64(dstW)
	yRatio := float64(srcH) / float64(dstH)

	for y := 0; y < dstH; y++ {
		sy := (float64(y)+0.5)*yRatio - 0.5
		if sy < 0 {
			sy = 0
		}
		y0 := int(sy)
		y1 := y0 + 1
		if y1 >= srcH {
			y1 = srcH - 1
		}
		wy := sy - float64(y0)
		for x := 0; x < dstW; x++ {
			sx := (float64(x)+0.5)*xRatio - 0.5
			if sx < 0 {
				sx = 0
			}
			x0 := int(sx)
			x1 := x0 + 1
			if x1 >= srcW {
				x1 = srcW - 1
			}
			wx := sx - float64(x0)

			r00, g00, b00, a00 := src.At(sb.Min.X+x0, sb.Min.Y+y0).RGBA()
			r10, g10, b10, a10 := src.At(sb.Min.X+x1, sb.Min.Y+y0).RGBA()
			r01, g01, b01, a01 := src.At(sb.Min.X+x0, sb.Min.Y+y1).RGBA()
			r11, g11, b11, a11 := src.At(sb.Min.X+x1, sb.Min.Y+y1).RGBA()

			interp := func(c00, c10, c01, c11 uint32) uint8 {
				top := float64(c00)*(1-wx) + float64(c10)*wx
				bot := float64(c01)*(1-wx) + float64(c11)*wx
				v := (top*(1-wy) + bot*wy) / 257.0
				if v < 0 {
					return 0
				}
				if v > 255 {
					return 255
				}
				return uint8(v + 0.5)
			}

			off := dst.PixOffset(x, y)
			dst.Pix[off+0] = interp(r00, r10, r01, r11)
			dst.Pix[off+1] = interp(g00, g10, g01, g11)
			dst.Pix[off+2] = interp(b00, b10, b01, b11)
			dst.Pix[off+3] = interp(a00, a10, a01, a11)
		}
	}
	return dst
}
