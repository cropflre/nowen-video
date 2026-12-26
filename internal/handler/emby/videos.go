package emby

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/service"
)

// ==================== Video 流接口 ====================
//
// Direct/Remux remain request-scoped. Full video transcoding is available only
// through the PlaySessionId -> PlaybackSession mapping created by master.m3u8.

func (h *Handler) StreamVideoHandler(c *gin.Context) {
	h.serveVideoStream(c, false)
}

func (h *Handler) OriginalVideoHandler(c *gin.Context) {
	h.serveVideoStream(c, true)
}

func queryStaticFlag(c *gin.Context) (val string, present bool) {
	for _, key := range []string{"Static", "static"} {
		if v := strings.TrimSpace(c.Query(key)); v != "" {
			return strings.ToLower(v), true
		}
	}
	return "", false
}

func (h *Handler) serveVideoStream(c *gin.Context, forceOriginal bool) {
	scoped := h.browse(c)
	embyID := c.Param("id")
	uuid := scoped.resolveID(embyID)
	if uuid == "" {
		c.JSON(http.StatusNotFound, gin.H{"Error": "Item not found"})
		return
	}

	// 支持通过 MediaSourceId 指定多版本中的具体文件（严格在当前用户可见库作用域内校验）
	if sourceID := strings.TrimSpace(queryInsensitive(c, "MediaSourceId")); sourceID != "" {
		if resolvedSource := scoped.resolveID(sourceID); resolvedSource != "" && resolvedSource != uuid {
			if _, err := scoped.mediaRepo.FindByID(resolvedSource); err == nil {
				uuid = resolvedSource
			} else {
				c.JSON(http.StatusNotFound, gin.H{"Error": "Media not found"})
				return
			}
		}
	}

	media, err := scoped.mediaRepo.FindByID(uuid)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"Error": "Media not found"})
		return
	}

	if strings.TrimSpace(media.StreamURL) != "" {
		if err := h.stream.ProxyRemoteStream(media.StreamURL, c.Writer, c.Request); err != nil {
			h.logger.Warnf("[emby] proxy remote stream failed media=%s err=%v", uuid, err)
			if !c.Writer.Written() {
				c.JSON(http.StatusBadGateway, gin.H{"Error": "Upstream failed"})
			}
		}
		return
	}

	filePath := media.FilePath
	if filePath == "" {
		c.JSON(http.StatusNotFound, gin.H{"Error": "File path not configured"})
		return
	}
	fileInfo, err := os.Stat(filePath)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"Error": "File not found"})
		return
	}
	if fileInfo.IsDir() {
		c.JSON(http.StatusBadRequest, gin.H{"Error": "Path is a directory"})
		return
	}

	container := strings.ToLower(containerFromPath(filePath))
	staticFlag, hasStatic := queryStaticFlag(c)
	explicitStaticTrue := forceOriginal || (hasStatic && (staticFlag == "true" || staticFlag == "1"))
	explicitStaticFalse := hasStatic && (staticFlag == "false" || staticFlag == "0")
	reqExt := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(c.Param("container")), "."))
	containerRemuxRequested := !explicitStaticTrue && (explicitStaticFalse || (reqExt != "" && container != "" && reqExt != container))
	matchesOriginalContainer := reqExt != "" && container != "" && reqExt == container && !explicitStaticFalse

	directStatic := explicitStaticTrue || matchesOriginalContainer
	if !directStatic && h.stream != nil {
		userAgent := c.Request.Header.Get("User-Agent")
		wantRemux := containerRemuxRequested || strings.EqualFold(c.Query("TranscodingProtocol"), "hls")
		legacyRemux := h.stream.ShouldRemux(media, userAgent)
		_, managedRemux, _ := h.stream.CanManagedRemuxByID(uuid)

		if wantRemux || legacyRemux || managedRemux {
			remuxReq := c.Request
			audioTrack, hasAudio, _, _ := parseEmbyPlaybackTracks(c, 2)
			audioCopy := boolQuery(c, "AudioCopy")
			// 同路径换片后不能沿用旧协商结果，尤其不能将新音轨按旧 AudioCopy 约定直拷。
			// 在两条转封装路径写响应前统一检查，旧客户端未带版本的请求仍走原路径。
			if tag := queryInsensitive(c, "SourceTag"); tag != "" && tag != mediaSourceTag(media, fileInfo.Size(), fileInfo.ModTime().UnixNano()) {
				if audioCopy && h.stream.HasManagedRemuxRuntime() && h.stream.ProbeMedia(c.Request.Context(), media) == nil {
					c.JSON(http.StatusBadGateway, gin.H{"Error": "Unable to verify audio codec for requested remux"})
					return
				}
				c.JSON(http.StatusConflict, gin.H{"Error": "Media source changed, request PlaybackInfo again"})
				return
			}
			if hasAudio || audioCopy {
				cloned := c.Request.Clone(c.Request.Context())
				uCopy := *c.Request.URL
				q := uCopy.Query()
				if hasAudio {
					q.Set("audioTrack", itoa(audioTrack))
				}
				if audioCopy {
					q.Set("audioCopy", "1")
				}
				uCopy.RawQuery = q.Encode()
				cloned.URL = &uCopy
				remuxReq = cloned
			}
			if err := h.stream.ManagedRemuxStream(uuid, c.Writer, remuxReq); err == nil {
				return
			} else if c.Writer.Written() {
				h.logger.Warnf("[emby] managed remux failed after writing headers media=%s err=%v", uuid, err)
				return
			} else if errors.Is(err, service.ErrManagedRemuxAudioUnverified) {
				// 明确要求音频直拷但无法验证目标音轨编码时，绝不回退到盲拷 RemuxStream
				h.logger.Warnf("[emby] managed remux rejected unverified audio copy media=%s err=%v", uuid, err)
				c.JSON(http.StatusBadGateway, gin.H{"Error": "Unable to verify audio codec for requested remux"})
				return
			} else {
				// ManagedRemuxStream 不可用时（例如未注入执行 Runtime），退回 RemuxStream 输出 fMP4
				if remuxErr := h.stream.RemuxStream(uuid, c.Writer, remuxReq); remuxErr == nil {
					return
				} else if c.Writer.Written() {
					return
				} else if containerRemuxRequested {
					// 客户端明确要求目标封装（如 MP4）且转封装失败时，绝不能静默返回原 MKV 文件
					h.logger.Warnf("[emby] remux failed media=%s managed=%v fallback=%v", uuid, err, remuxErr)
					c.JSON(http.StatusBadGateway, gin.H{"Error": "Remux to requested container failed"})
					return
				} else {
					h.logger.Warnf("[emby] remux failed media=%s err=%v, fallback to direct serve", uuid, remuxErr)
				}
			}
		}
	}

	mime := mimeFromContainer(container)
	c.Header("Content-Type", mime)
	c.Header("Accept-Ranges", "bytes")
	c.Header("Cache-Control", "private, max-age=3600")
	file, err := os.Open(filePath)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"Error": "Failed to open file"})
		return
	}
	defer file.Close()
	http.ServeContent(c.Writer, c.Request, fileInfo.Name(), fileInfo.ModTime(), file)
}

func (h *Handler) HLSMasterHandler(c *gin.Context) {
	scoped := h.browse(c)
	embyID := c.Param("id")
	uuid := scoped.resolveID(embyID)
	if uuid == "" {
		c.JSON(http.StatusNotFound, gin.H{"Error": "Item not found"})
		return
	}

	runtime := h.playbackSessionRuntime()
	if runtime == nil {
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"Error":     "Playback session runtime unavailable",
			"ErrorCode": "playback_session_runtime_unavailable",
		})
		return
	}

	subStartIdx := 2
	if media, err := scoped.mediaRepo.FindByID(uuid); err == nil && media != nil {
		subStartIdx = scoped.externalSubtitleStartIndex(media)
	}
	externalID, startPositionMS, hasStart, maxBitrate := parseEmbyPlaybackRequest(c)
	audioTrack, hasAudio, subtitleTrack, hasSub := parseEmbyPlaybackTracks(c, subStartIdx)
	mapping, err := runtime.ensure(
		c.Request.Context(),
		c.GetString("user_id"),
		uuid,
		externalID,
		startPositionMS,
		hasStart,
		maxBitrate,
		audioTrack,
		hasAudio,
		subtitleTrack,
		hasSub,
	)
	if err != nil {
		h.logger.Warnf("[emby] playback session start failed media=%s err=%v", uuid, err)
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusBadGateway, gin.H{
			"Error":     "Runtime transcode unavailable",
			"ErrorCode": "playback_session_start_failed",
		})
		return
	}
	c.Header("Content-Type", "application/vnd.apple.mpegurl")
	c.Header("Cache-Control", "private, no-store")
	c.Header("Pragma", "no-cache")
	c.String(http.StatusOK, buildEmbySessionMaster(c, embyID, mapping))
}

// The old quality-scoped routes are retained only so cached client URLs receive
// a deterministic retirement response. They never resolve shared directories,
// persistent runtime Artifacts, or on-demand segments.
func (h *Handler) HLSPlaylistHandler(c *gin.Context) {
	writeEmbyPlaybackSessionRequired(c, "legacy_quality_playlist_retired")
}

func (h *Handler) HLSSegmentHandler(c *gin.Context) {
	writeEmbyPlaybackSessionRequired(c, "legacy_quality_segment_retired")
}

func writeEmbyPlaybackSessionRequired(c *gin.Context, reason string) {
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")
	c.JSON(http.StatusGone, gin.H{
		"Error":     "Runtime transcoding requires PlaySessionId-bound HLS",
		"ErrorCode": "playback_session_required",
		"Reason":    reason,
	})
}

// DownloadItemHandler 对应 GET/HEAD /Items/:id/Download。
// Infuse / VidHub / SenPlayer / Fileball / Yamby / Hills / Emby 离线下载均走此端点。
func (h *Handler) DownloadItemHandler(c *gin.Context) {
	embyID := c.Param("id")
	uuid := h.resolveID(embyID)
	if uuid == "" {
		c.JSON(http.StatusNotFound, gin.H{"Error": "Item not found"})
		return
	}
	media, err := h.mediaRepo.FindByID(uuid)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"Error": "Media not found"})
		return
	}
	if strings.TrimSpace(media.StreamURL) != "" {
		if h.stream != nil {
			if err := h.stream.ProxyRemoteStream(media.StreamURL, c.Writer, c.Request); err != nil && !c.Writer.Written() {
				c.JSON(http.StatusBadGateway, gin.H{"Error": "Upstream failed"})
			}
			return
		}
		c.Redirect(http.StatusTemporaryRedirect, media.StreamURL)
		return
	}
	if media.FilePath == "" {
		c.JSON(http.StatusNotFound, gin.H{"Error": "File path not configured"})
		return
	}
	fi, err := os.Stat(media.FilePath)
	if err != nil || fi.IsDir() {
		c.JSON(http.StatusNotFound, gin.H{"Error": "File not found"})
		return
	}
	filename := filepath.Base(media.FilePath)
	container := containerFromPath(media.FilePath)
	c.Header("Content-Type", mimeFromContainer(container))
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`,
		strings.ReplaceAll(filename, `"`, `_`), url.PathEscape(filename)))
	c.Header("Accept-Ranges", "bytes")
	file, err := os.Open(media.FilePath)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"Error": "Failed to open file"})
		return
	}
	defer file.Close()
	http.ServeContent(c.Writer, c.Request, fi.Name(), fi.ModTime(), file)
}

// ActiveEncodingsDeleteHandler 对应 DELETE /Videos/ActiveEncodings。
// 第三方客户端退出播放、切集或切音轨/字幕时会调用该接口通知服务端终止活跃转码任务。
func (h *Handler) ActiveEncodingsDeleteHandler(c *gin.Context) {
	runtime := h.playbackSessionRuntime()
	if runtime != nil {
		userID := c.GetString("user_id")
		playSessionID := queryInsensitive(c, "PlaySessionId")
		if playSessionID != "" {
			if mapping, ok := runtime.get(userID, playSessionID); ok {
				closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				_ = runtime.close(closeCtx, mapping, "emby_active_encodings_delete")
				cancel()
			}
		}
	}
	c.Status(http.StatusNoContent)
}
