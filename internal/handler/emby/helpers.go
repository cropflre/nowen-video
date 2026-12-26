package emby

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/model"
)

// ==================== 基础时间/字符串工具 ====================

// nowUTC 返回 UTC 当前时间。
func nowUTC() time.Time { return time.Now().UTC() }

// newSessionID 生成一个稳定的 SessionId。
func newSessionID(userID, deviceID string) string {
	seed := fmt.Sprintf("%s|%s|%d", userID, deviceID, time.Now().UnixNano())
	sum := sha1.Sum([]byte(seed))
	return hex.EncodeToString(sum[:16]) // 取前 16 字节 → 32 hex
}

// itoa int → 字符串。
func itoa(n int) string { return strconv.Itoa(n) }

// atoiSafe 字符串 → int，失败返回 0。
func atoiSafe(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// ==================== MediaSource 构造 ====================

// buildMediaSources 为单个媒体构造 MediaSource 列表（支持多版本 grouping）。
// 第一个元素始终是当前请求的媒体本身，随后附加当前用户可见范围内的其他版本，
// 防止受限账号通过多版本分组看到无权限媒体库中的文件。
func (h *Handler) buildMediaSources(m *model.Media, c *gin.Context) []MediaSourceInfo {
	sources, _ := h.buildMediaSourcesWithProbeStatus(m, c)
	return sources
}

func (h *Handler) buildMediaSourcesWithProbeStatus(m *model.Media, c *gin.Context) ([]MediaSourceInfo, []bool) {
	scoped := h.browse(c)
	primary, primaryUnavail := scoped.buildMediaSourceWithProbeStatus(m, c)
	out := []MediaSourceInfo{primary}
	unavail := []bool{primaryUnavail}
	if m == nil || scoped.mediaRepo == nil {
		return out, unavail
	}
	seen := map[string]bool{m.ID: true}
	appendVersions := func(list []model.Media) {
		for i := range list {
			v := &list[i]
			if v.ID == "" || seen[v.ID] {
				continue
			}
			seen[v.ID] = true
			src, probeUnavail := scoped.buildMediaSourceWithProbeStatus(v, c)
			out = append(out, src)
			unavail = append(unavail, probeUnavail)
		}
	}
	if m.DuplicateOf != "" || m.DuplicateGroup != "" {
		if versions, err := scoped.mediaRepo.ListVersionsForMedia(m); err == nil && len(versions) > 1 {
			appendVersions(versions)
		}
	}
	if vg := strings.TrimSpace(m.VersionGroup); vg != "" && scoped.mediaRepo.DB() != nil {
		var grouped []model.Media
		if err := scoped.mediaRepo.DB().Where("version_group = ?", vg).Find(&grouped).Error; err == nil && len(grouped) > 1 {
			appendVersions(grouped)
		}
	}
	return out, unavail
}

// resolveMediaProbe 获取当前媒体的有效探测记录，并报告受管本地文件是否发生探测不可用。
// 当受管执行 Runtime 已挂载时，ProbeMedia 负责指纹校验与按需重探；一旦返回 nil，
// 说明文件已变更且无法重探，绝不回退读取过期的 media_probe_cache 记录。
func (h *Handler) resolveMediaProbe(m *model.Media, c *gin.Context, isRemote bool) (probe *model.MediaProbeRecord, probeUnavailable bool) {
	if m == nil {
		return nil, false
	}
	hasManagedRuntime := h.stream != nil && h.stream.HasManagedRemuxRuntime()
	if h.stream != nil {
		var reqCtx context.Context
		if c != nil && c.Request != nil {
			reqCtx = c.Request.Context()
		}
		probe = h.stream.ProbeMedia(reqCtx, m)
	}
	if probe != nil {
		return probe, false
	}
	if hasManagedRuntime && !isRemote {
		return nil, true
	}
	if h.mediaProbeRepo != nil {
		if p, err := h.mediaProbeRepo.FindByMediaID(m.ID); err == nil && p != nil {
			if !isRemote && m.FilePath != "" && p.SourceSize > 0 {
				if fi, err := os.Stat(m.FilePath); err == nil && !fi.IsDir() {
					if fi.Size() != p.SourceSize || (p.SourceModTimeNS != 0 && fi.ModTime().UnixNano() != p.SourceModTimeNS) {
						return nil, true
					}
				}
			}
			return p, false
		}
	}
	return nil, false
}

// buildMediaSource 将 nowen 的 Media 转成 Emby `MediaSourceInfo`。
func (h *Handler) buildMediaSource(m *model.Media, c *gin.Context) MediaSourceInfo {
	src, _ := h.buildMediaSourceWithProbeStatus(m, c)
	return src
}

// mediaSourceTag 与本地探测缓存使用相同的文件属性，区分同一路径下的不同版本。
func mediaSourceTag(m *model.Media, size, modTimeNS int64) string {
	return shortTag(fmt.Sprintf("%s|%s|%d|%d", m.ID, m.FilePath, size, modTimeNS))
}

// buildMediaSourceWithProbeStatus 构造 Emby MediaSourceInfo 并返回探测是否不可用。
func (h *Handler) buildMediaSourceWithProbeStatus(m *model.Media, c *gin.Context) (MediaSourceInfo, bool) {
	embyID := h.idMap.ToEmbyID(m.ID)
	container := containerFromPath(m.FilePath)
	isRemote := strings.TrimSpace(m.StreamURL) != ""

	// 构造 stream URL（保持相对路径，避免官方 Android/TV 客户端拼接双重 host）。
	// 播放器拉流不一定携带认证 header，因此附带 api_key 查询参数。
	streamPath := fmt.Sprintf("/Videos/%s/stream", embyID)
	if container != "" {
		streamPath = fmt.Sprintf("/Videos/%s/stream.%s", embyID, container)
	}
	if token, _ := extractToken(c); token != "" {
		streamPath += "?api_key=" + url.QueryEscape(token)
	}

	width := parseResolutionWidth(m.Resolution)
	height := parseResolutionHeight(m.Resolution)

	probe, probeUnavailable := h.resolveMediaProbe(m, c, isRemote)
	if probe != nil {
		if probe.Width > 0 {
			width = probe.Width
		}
		if probe.Height > 0 {
			height = probe.Height
		}
	}

	ua := ""
	if c != nil && c.Request != nil {
		ua = c.Request.Header.Get("User-Agent")
	}
	canRemux := false
	if !isRemote && h.stream != nil {
		canRemux = h.stream.ShouldRemux(m, ua)
	}

	streams := h.buildMediaStreamsWithContext(m, probe, c, width, height)

	name := m.Title
	if m.VersionTag != "" {
		name = fmt.Sprintf("%s - %s", m.Title, m.VersionTag)
	} else if m.Resolution != "" {
		name = fmt.Sprintf("%s [%s]", m.Title, m.Resolution)
	}

	// 优先使用指纹校验有效的最新探测元数据计算大小、时长与真实码率，
	// 避免同路径替换影片或媒体表时长缺失导致 MaxStreamingBitrate 限速被绕过。
	fileSize := m.FileSize
	var modTimeNS int64
	if probe != nil && probe.SourceSize > 0 && (isRemote || probe.SourceModTimeNS != 0) {
		fileSize, modTimeNS = probe.SourceSize, probe.SourceModTimeNS
	} else if !isRemote && m.FilePath != "" {
		if fi, err := os.Stat(m.FilePath); err == nil && !fi.IsDir() && fi.Size() > 0 {
			fileSize, modTimeNS = fi.Size(), fi.ModTime().UnixNano()
		}
	}

	durationSec := m.Duration
	// 文件已变更或重探失败时，旧时长与当前大小不属于同一份可信记录。
	if probeUnavailable || (!isRemote && fileSize != m.FileSize && (probe == nil || probe.DurationMS <= 0)) {
		durationSec = 0
	} else if probe != nil && probe.DurationMS > 0 {
		durationSec = float64(probe.DurationMS) / 1000.0
	} else if durationSec <= 0 && m.Runtime > 0 {
		durationSec = float64(m.Runtime) * 60.0
	}

	var bitrate int
	if fileSize > 0 && durationSec > 0 {
		bitrate = int(float64(fileSize*8) / durationSec)
	}

	var defaultAudioIdx *int
	var firstAudioIdx *int
	var defaultSubIdx *int
	for i := range streams {
		if streams[i].Type == "Audio" {
			if firstAudioIdx == nil {
				idx := streams[i].Index
				firstAudioIdx = &idx
			}
			if defaultAudioIdx == nil && streams[i].IsDefault {
				idx := streams[i].Index
				defaultAudioIdx = &idx
			}
		}
		if streams[i].Type == "Subtitle" && defaultSubIdx == nil && streams[i].IsDefault {
			idx := streams[i].Index
			defaultSubIdx = &idx
		}
	}
	if defaultAudioIdx == nil {
		defaultAudioIdx = firstAudioIdx
	}

	src := MediaSourceInfo{
		Protocol:                   "File",
		Id:                         embyID,
		ItemId:                     embyID,
		Path:                       m.FilePath,
		Type:                       "Default",
		Container:                  container,
		Size:                       fileSize,
		Name:                       name,
		IsRemote:                   isRemote,
		RunTimeTicks:               secondsToTicks(durationSec),
		SupportsDirectStream:       true,
		SupportsDirectPlay:         !isRemote,
		SupportsProbing:            true,
		MediaStreams:               streams,
		Formats:                    []string{},
		Bitrate:                    bitrate,
		DirectStreamUrl:            streamPath,
		DefaultAudioStreamIndex:    defaultAudioIdx,
		DefaultSubtitleStreamIndex: defaultSubIdx,
		ETag:                       mediaSourceTag(m, fileSize, modTimeNS),
	}

	if canRemux {
		src.SupportsTranscoding = false
	} else {
		src.SupportsTranscoding = true
	}

	if isRemote {
		src.Protocol = "Http"
		src.Path = m.StreamURL
	}

	return src, probeUnavailable
}

// externalSubtitleStartIndex 返回该媒体外挂字幕在 MediaStreams 中的起始 Index，
// 确保 buildMediaStreams 与 SubtitleStreamHandler 的索引完全一致。
func (h *Handler) externalSubtitleStartIndex(m *model.Media) int {
	if h.mediaProbeRepo != nil && m != nil {
		if probe, err := h.mediaProbeRepo.FindByMediaID(m.ID); err == nil && probe != nil {
			if audios := probe.AudioStreams(); len(audios) > 0 {
				return 1 + len(audios)
			}
		}
	}
	return 2
}

// buildMediaStreams 保留无 context 签名兼容既有测试调用。
func (h *Handler) buildMediaStreams(m *model.Media, width, height int) []MediaStream {
	var probe *model.MediaProbeRecord
	if h.mediaProbeRepo != nil && m != nil {
		if p, err := h.mediaProbeRepo.FindByMediaID(m.ID); err == nil {
			probe = p
		}
	}
	return h.buildMediaStreamsWithContext(m, probe, nil, width, height)
}

// buildMediaStreamsWithContext 结合 MediaProbeRecord 与外挂字幕生成完整 MediaStreams。
func (h *Handler) buildMediaStreamsWithContext(m *model.Media, probe *model.MediaProbeRecord, c *gin.Context, width, height int) []MediaStream {
	out := make([]MediaStream, 0, 4)

	// 1. Video Stream (Index 0)
	videoCodec := strings.ToLower(strings.TrimSpace(m.VideoCodec))
	if probe != nil && strings.TrimSpace(probe.VideoCodec) != "" {
		videoCodec = strings.ToLower(strings.TrimSpace(probe.VideoCodec))
	}
	if videoCodec == "" {
		videoCodec = "h264"
	}
	videoStream := MediaStream{
		Codec:                  videoCodec,
		Type:                   "Video",
		Index:                  0,
		IsDefault:              true,
		Width:                  width,
		Height:                 height,
		DisplayTitle:           displayVideoTitle(videoCodec, width, height),
		SupportsExternalStream: false,
	}
	if probe != nil {
		videoStream.PixelFormat = probe.PixelFormat
		videoStream.BitDepth = probe.BitDepth
		videoStream.ColorSpace = probe.ColorSpace
		videoStream.ColorTransfer = probe.ColorTransfer
		videoStream.ColorPrimaries = probe.ColorPrimaries
		if fps := probe.FrameRate(); fps > 0 {
			videoStream.AverageFrameRate = fps
			videoStream.RealFrameRate = fps
		}
		if probe.HDR {
			videoStream.VideoRange = "HDR"
			switch strings.ToLower(probe.ColorTransfer) {
			case "arib-std-b67":
				videoStream.VideoRangeType = "HLG"
			default:
				videoStream.VideoRangeType = "HDR10"
			}
			videoStream.DisplayTitle = displayVideoTitle(videoCodec, width, height) + " HDR"
		} else {
			videoStream.VideoRange = "SDR"
			videoStream.VideoRangeType = "SDR"
		}
	}
	out = append(out, videoStream)

	// 2. Audio Streams (Index 1..N)
	audioCount := 0
	if probe != nil {
		audios := probe.AudioStreams()
		hasExplicitDefault := false
		for _, a := range audios {
			if a.Default {
				hasExplicitDefault = true
				break
			}
		}
		for i, a := range audios {
			codec := strings.ToLower(strings.TrimSpace(a.Codec))
			if codec == "" {
				codec = "aac"
			}
			ch := a.Channels
			if ch <= 0 {
				ch = 2
			}
			langCode, displayLang := normalizeLanguageTag(a.Language)
			title := strings.TrimSpace(a.Title)
			displayTitle := formatAudioDisplayTitle(title, displayLang, codec, a.ChannelLayout, ch)
			out = append(out, MediaStream{
				Codec:                  codec,
				Type:                   "Audio",
				Index:                  1 + i,
				IsDefault:              a.Default || (!hasExplicitDefault && i == 0),
				Language:               langCode,
				DisplayLanguage:        displayLang,
				Title:                  title,
				Channels:               ch,
				ChannelLayout:          a.ChannelLayout,
				SampleRate:             a.SampleRate,
				DisplayTitle:           displayTitle,
				SupportsExternalStream: false,
			})
			audioCount++
		}
	}
	if audioCount == 0 {
		audioCodec := strings.ToLower(strings.TrimSpace(m.AudioCodec))
		if audioCodec == "" {
			audioCodec = "aac"
		}
		out = append(out, MediaStream{
			Codec:                  audioCodec,
			Type:                   "Audio",
			Index:                  1,
			IsDefault:              true,
			Channels:               2,
			ChannelLayout:          "stereo",
			DisplayTitle:           strings.ToUpper(audioCodec),
			SupportsExternalStream: false,
		})
		audioCount = 1
	}

	// 3. External Subtitles (Index 1+audioCount ...)
	if m.SubtitlePaths != "" {
		embyID := h.idMap.ToEmbyID(m.ID)
		token := ""
		if c != nil {
			token, _ = extractToken(c)
		}
		startIdx := 1 + audioCount
		for i, sp := range splitPaths(m.SubtitlePaths) {
			ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(sp)), ".")
			if ext == "" {
				ext = "srt"
			}
			idx := startIdx + i
			deliveryURL := fmt.Sprintf("/Videos/%s/%s/Subtitles/%d/Stream.%s", embyID, embyID, idx, ext)
			if token != "" {
				deliveryURL += "?api_key=" + url.QueryEscape(token)
			}
			langCode, displayLang, title := inferSubtitleMetadata(filepath.Base(sp))
			out = append(out, MediaStream{
				Codec:                  ext,
				Type:                   "Subtitle",
				Index:                  idx,
				IsDefault:              i == 0,
				IsExternal:             true,
				IsTextSubtitleStream:   isTextSubtitleCodec(ext),
				SupportsExternalStream: true,
				DeliveryMethod:         "External",
				Language:               langCode,
				DisplayLanguage:        displayLang,
				Title:                  title,
				DisplayTitle:           title,
				DeliveryUrl:            deliveryURL,
			})
		}
	}
	return out
}

func isTextSubtitleCodec(ext string) bool {
	switch strings.ToLower(ext) {
	case "srt", "vtt", "ass", "ssa", "sub", "smi", "lrc":
		return true
	}
	return false
}

func inferSubtitleMetadata(filename string) (langCode, displayLang, title string) {
	lower := strings.ToLower(filename)
	switch {
	case strings.Contains(lower, ".chs") || strings.Contains(lower, ".sc") || strings.Contains(lower, "简体") || strings.Contains(lower, "zh-cn") || strings.Contains(lower, "zh-hans"):
		return "chi", "简体中文", "简体中文 (" + filename + ")"
	case strings.Contains(lower, ".cht") || strings.Contains(lower, ".tc") || strings.Contains(lower, "繁体") || strings.Contains(lower, "zh-tw") || strings.Contains(lower, "zh-hant"):
		return "chi", "繁體中文", "繁體中文 (" + filename + ")"
	case strings.Contains(lower, ".zh") || strings.Contains(lower, ".chi") || strings.Contains(lower, ".zho") || strings.Contains(lower, "中文"):
		return "chi", "中文", "中文 (" + filename + ")"
	case strings.Contains(lower, ".en") || strings.Contains(lower, ".eng"):
		return "eng", "English", "English (" + filename + ")"
	case strings.Contains(lower, ".ja") || strings.Contains(lower, ".jpn"):
		return "jpn", "日本語", "日本語 (" + filename + ")"
	case strings.Contains(lower, ".ko") || strings.Contains(lower, ".kor"):
		return "kor", "한국어", "한국어 (" + filename + ")"
	default:
		return "und", "", filename
	}
}

func normalizeLanguageTag(raw string) (code, display string) {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "zh", "chi", "zho", "cmn", "zh-cn", "zh-hans":
		return "chi", "中文"
	case "en", "eng":
		return "eng", "English"
	case "ja", "jpn":
		return "jpn", "日本語"
	case "ko", "kor":
		return "kor", "한국어"
	case "fr", "fra", "fre":
		return "fre", "Français"
	case "de", "deu", "ger":
		return "ger", "Deutsch"
	case "es", "spa":
		return "spa", "Español"
	case "ru", "rus":
		return "rus", "Русский"
	case "":
		return "", ""
	default:
		return s, s
	}
}

func formatAudioDisplayTitle(title, displayLang, codec, layout string, channels int) string {
	parts := make([]string, 0, 4)
	if title != "" {
		parts = append(parts, title)
	} else if displayLang != "" {
		parts = append(parts, displayLang)
	}
	parts = append(parts, strings.ToUpper(codec))
	if layout != "" {
		parts = append(parts, layout)
	} else if channels > 0 {
		parts = append(parts, fmt.Sprintf("%dch", channels))
	}
	return strings.Join(parts, " - ")
}

func displayVideoTitle(codec string, w, h int) string {
	if h > 0 {
		return fmt.Sprintf("%s %dp", strings.ToUpper(codec), h)
	}
	if w > 0 {
		return fmt.Sprintf("%s %dw", strings.ToUpper(codec), w)
	}
	return strings.ToUpper(codec)
}

// splitPaths 按 | 切分并去空白。
func splitPaths(raw string) []string {
	parts := strings.Split(raw, "|")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// buildAbsoluteURL 结合当前请求上下文构造绝对 URL。
func buildAbsoluteURL(c *gin.Context, p string) string {
	scheme := "http"
	if c.Request != nil && c.Request.TLS != nil {
		scheme = "https"
	} else if xf := c.GetHeader("X-Forwarded-Proto"); xf != "" {
		scheme = xf
	}
	host := c.GetHeader("X-Forwarded-Host")
	if host == "" && c.Request != nil {
		host = c.Request.Host
	}
	if host == "" {
		return p
	}
	u := &url.URL{Scheme: scheme, Host: host, Path: p}
	return u.String()
}
