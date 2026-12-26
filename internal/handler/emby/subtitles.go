package emby

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// ==================== 字幕 ====================
//
// Emby 客户端按以下 URL 拉取外挂字幕：
//
//   GET /Videos/{itemId}/{sourceId}/Subtitles/{streamIndex}/Stream.{format}
//   GET /Videos/{itemId}/{sourceId}/Subtitles/{streamIndex}/{startPositionTicks}/Stream.{format}
//   GET /Videos/{itemId}/Subtitles/{streamIndex}/Stream.{format}
//
// streamIndex 与 buildMediaStreams 中的 Subtitle MediaStream.Index 保持严格一致。
// 支持请求 .vtt 时自动将 .srt 按需转为 WebVTT（Emby Web / Apple AVPlayer / 部分第三方客户端刚需）。

var srtTimecodeRe = regexp.MustCompile(`(\d{2}:\d{2}:\d{2}),(\d{3})\s*-->\s*(\d{2}:\d{2}:\d{2}),(\d{3})`)

// SubtitleStreamHandler 对应 /Videos/{id}/.../Subtitles/{index}/(.../)Stream.{ext}
func (h *Handler) SubtitleStreamHandler(c *gin.Context) {
	embyID := c.Param("id")
	uuid := h.resolveID(embyID)
	if uuid == "" {
		c.Status(http.StatusNotFound)
		return
	}
	m, err := h.mediaRepo.FindByID(uuid)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	if m.SubtitlePaths == "" {
		c.Status(http.StatusNotFound)
		return
	}

	idx, err := strconv.Atoi(c.Param("index"))
	if err != nil {
		c.Status(http.StatusBadRequest)
		return
	}
	startIdx := h.externalSubtitleStartIndex(m)
	subIdx := idx - startIdx
	paths := splitPaths(m.SubtitlePaths)
	// 兜底：若客户端缓存了旧的 index=2 起始编号且越界，退回 idx-2 尝试
	if (subIdx < 0 || subIdx >= len(paths)) && startIdx != 2 {
		fallback := idx - 2
		if fallback >= 0 && fallback < len(paths) {
			subIdx = fallback
		}
	}
	if subIdx < 0 || subIdx >= len(paths) {
		c.Status(http.StatusNotFound)
		return
	}
	subPath := paths[subIdx]

	fi, err := os.Stat(subPath)
	if err != nil || fi.IsDir() {
		c.Status(http.StatusNotFound)
		return
	}

	fileExt := strings.ToLower(strings.TrimPrefix(filepath.Ext(subPath), "."))
	reqExt := strings.ToLower(strings.TrimPrefix(c.Param("ext"), "."))

	// SRT → WebVTT 按需转换
	if reqExt == "vtt" && fileExt == "srt" {
		raw, err := os.ReadFile(subPath)
		if err != nil {
			c.Status(http.StatusInternalServerError)
			return
		}
		vtt := convertSRTToVTT(raw)
		c.Header("Content-Type", "text/vtt; charset=utf-8")
		c.Header("Cache-Control", "private, max-age=86400")
		c.Data(http.StatusOK, "text/vtt; charset=utf-8", vtt)
		return
	}

	switch fileExt {
	case "vtt":
		c.Header("Content-Type", "text/vtt; charset=utf-8")
	case "srt":
		c.Header("Content-Type", "application/x-subrip; charset=utf-8")
	case "ass", "ssa":
		c.Header("Content-Type", "text/x-ssa; charset=utf-8")
	default:
		c.Header("Content-Type", "application/octet-stream")
	}
	c.Header("Cache-Control", "private, max-age=86400")
	c.File(subPath)
}

func convertSRTToVTT(raw []byte) []byte {
	// 去除 UTF-8 BOM
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = srtTimecodeRe.ReplaceAllString(text, "$1.$2 --> $3.$4")
	if strings.HasPrefix(strings.TrimSpace(text), "WEBVTT") {
		return []byte(text)
	}
	return []byte("WEBVTT\n\n" + text)
}
