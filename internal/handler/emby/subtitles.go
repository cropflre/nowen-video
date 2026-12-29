package emby

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/service"
)

// ==================== 字幕 ====================
//
// Emby 客户端按以下 URL 拉取外挂字幕：
//
//   GET /Videos/{itemId}/{sourceId}/Subtitles/{streamIndex}/Stream.{format}
//   GET /Videos/{itemId}/{sourceId}/Subtitles/{streamIndex}/{startPositionTicks}/Stream.{format}
//   GET /Videos/{itemId}/Subtitles/{streamIndex}/Stream.{format}
//
// 支持：
//   - SRT ↔ WebVTT 双向实时转换
//   - startPositionTicks 时间偏移裁剪（Emby 4.8+ HLS seek 场景）

var cueTimeRe = regexp.MustCompile(`(\d{1,2}:)?(\d{2}):(\d{2})[.,](\d{3})\s*-->\s*(\d{1,2}:)?(\d{2}):(\d{2})[.,](\d{3})(.*)`)

// SubtitleStreamHandler 对应 /Videos/{id}/.../Subtitles/{index}/(.../)Stream.{ext}
func (h *Handler) SubtitleStreamHandler(c *gin.Context) {
	scoped := h.browse(c)
	embyID := c.Param("id")
	uuid := scoped.resolveID(embyID)
	if uuid == "" {
		c.Status(http.StatusNotFound)
		return
	}
	m, err := scoped.mediaRepo.FindByID(uuid)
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
	startIdx := scoped.externalSubtitleStartIndex(m)
	subIdx := idx - startIdx
	paths := splitPaths(m.SubtitlePaths)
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
	if !service.ExternalSubtitleBelongs(m.FilePath, subPath, filepath.Join(h.cfg.Cache.CacheDir, "subtitles")) {
		c.Status(http.StatusNotFound)
		return
	}

	fi, err := os.Stat(subPath)
	if err != nil || fi.IsDir() {
		c.Status(http.StatusNotFound)
		return
	}

	fileExt := strings.ToLower(strings.TrimPrefix(filepath.Ext(subPath), "."))
	reqExt := strings.ToLower(strings.TrimPrefix(c.Param("ext"), "."))

	var offsetMS int64
	if rawTicks := strings.TrimSpace(c.Param("startPositionTicks")); rawTicks != "" {
		if ticks, err := strconv.ParseInt(rawTicks, 10, 64); err == nil && ticks > 0 {
			offsetMS = ticks / 10_000
		}
	}

	needTransform := (reqExt == "vtt" && fileExt == "srt") ||
		(reqExt == "srt" && fileExt == "vtt") ||
		(offsetMS > 0 && (fileExt == "srt" || fileExt == "vtt"))

	if needTransform {
		raw, err := os.ReadFile(subPath)
		if err != nil {
			c.Status(http.StatusInternalServerError)
			return
		}
		targetExt := reqExt
		if targetExt != "vtt" && targetExt != "srt" {
			targetExt = fileExt
		}
		out := transformSubtitleCues(raw, targetExt, offsetMS)
		if targetExt == "vtt" {
			c.Header("Content-Type", "text/vtt; charset=utf-8")
		} else {
			c.Header("Content-Type", "application/x-subrip; charset=utf-8")
		}
		c.Header("Cache-Control", "private, no-store")
		c.Data(http.StatusOK, c.Writer.Header().Get("Content-Type"), out)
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
	c.Header("Cache-Control", "private, no-store")
	c.File(subPath)
}

func transformSubtitleCues(raw []byte, targetFormat string, offsetMS int64) []byte {
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")

	blocks := strings.Split(text, "\n\n")
	var out strings.Builder
	if targetFormat == "vtt" {
		out.WriteString("WEBVTT\n\n")
	}

	cueNum := 0
	for _, blk := range blocks {
		blk = strings.TrimSpace(blk)
		if blk == "" || strings.HasPrefix(blk, "WEBVTT") || strings.HasPrefix(blk, "NOTE") {
			continue
		}
		lines := strings.Split(blk, "\n")
		timeIdx := -1
		for i, line := range lines {
			if cueTimeRe.MatchString(line) {
				timeIdx = i
				break
			}
		}
		if timeIdx < 0 {
			continue
		}
		m := cueTimeRe.FindStringSubmatch(lines[timeIdx])
		startMS := parseHMSMS(m[1], m[2], m[3], m[4]) - offsetMS
		endMS := parseHMSMS(m[5], m[6], m[7], m[8]) - offsetMS
		if endMS <= 0 {
			continue
		}
		if startMS < 0 {
			startMS = 0
		}
		bodyLines := lines[timeIdx+1:]
		if len(bodyLines) == 0 {
			continue
		}

		cueNum++
		if targetFormat == "srt" {
			fmt.Fprintf(&out, "%d\n%s --> %s\n%s\n\n",
				cueNum, formatSRTTime(startMS), formatSRTTime(endMS), strings.Join(bodyLines, "\n"))
		} else {
			extra := strings.TrimSpace(m[9])
			if extra != "" {
				extra = " " + extra
			}
			fmt.Fprintf(&out, "%s --> %s%s\n%s\n\n",
				formatVTTTime(startMS), formatVTTTime(endMS), extra, strings.Join(bodyLines, "\n"))
		}
	}
	return []byte(out.String())
}

func parseHMSMS(hPart, mPart, sPart, msPart string) int64 {
	var h int64
	if hPart != "" {
		h, _ = strconv.ParseInt(strings.TrimSuffix(hPart, ":"), 10, 64)
	}
	min, _ := strconv.ParseInt(mPart, 10, 64)
	sec, _ := strconv.ParseInt(sPart, 10, 64)
	ms, _ := strconv.ParseInt(msPart, 10, 64)
	return ((h*60+min)*60+sec)*1000 + ms
}

func formatVTTTime(ms int64) string {
	h := ms / 3600000
	ms %= 3600000
	m := ms / 60000
	ms %= 60000
	s := ms / 1000
	ms %= 1000
	return fmt.Sprintf("%02d:%02d:%02d.%03d", h, m, s, ms)
}

func formatSRTTime(ms int64) string {
	h := ms / 3600000
	ms %= 3600000
	m := ms / 60000
	ms %= 60000
	s := ms / 1000
	ms %= 1000
	return fmt.Sprintf("%02d:%02d:%02d,%03d", h, m, s, ms)
}
