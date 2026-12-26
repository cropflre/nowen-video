package emby

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// ==================== PlaybackInfo ====================
//
// Infuse / VidHub / Hills / Yamby / SenPlayer / Fileball / Emby 在真正播放之前，
// 会调用 `/Items/{id}/PlaybackInfo` 获取：
//   - 所有可用的 MediaSources（支持多版本、基于 DeviceProfile 的直放/直通/转码协商）
//   - 每个 source 的 MediaStreams（视频/多音轨/外挂字幕轨道与 DeliveryUrl）
//   - 一个 PlaySessionId（随后上报进度/转码拉流时携带）

// PlaybackInfoRequest Emby 官方 POST body 字段（布尔开关用指针以区分"未传"与"显式 false"）。
type PlaybackInfoRequest struct {
	UserId               string                `json:"UserId"`
	MaxStreamingBitrate  int                   `json:"MaxStreamingBitrate"`
	StartTimeTicks       int64                 `json:"StartTimeTicks"`
	AudioStreamIndex     *int                  `json:"AudioStreamIndex"`
	SubtitleStreamIndex  *int                  `json:"SubtitleStreamIndex"`
	MediaSourceId        string                `json:"MediaSourceId"`
	LiveStreamId         string                `json:"LiveStreamId"`
	EnableDirectPlay     *bool                 `json:"EnableDirectPlay"`
	EnableDirectStream   *bool                 `json:"EnableDirectStream"`
	EnableTranscoding    *bool                 `json:"EnableTranscoding"`
	AllowVideoStreamCopy *bool                 `json:"AllowVideoStreamCopy"`
	AllowAudioStreamCopy *bool                 `json:"AllowAudioStreamCopy"`
	IsPlayback           *bool                 `json:"IsPlayback"`
	AutoOpenLiveStream   *bool                 `json:"AutoOpenLiveStream"`
	DeviceProfile        *DeviceProfileRequest `json:"DeviceProfile"`
}

// PlaybackInfoHandler 对应 GET/POST /Items/{id}/PlaybackInfo。
func (h *Handler) PlaybackInfoHandler(c *gin.Context) {
	scoped := h.browse(c)
	embyID := c.Param("id")
	uuid := scoped.resolveID(embyID)
	if uuid == "" {
		c.JSON(http.StatusNotFound, gin.H{"Error": "Item not found"})
		return
	}

	m, err := scoped.mediaRepo.FindByID(uuid)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"Error": "Media not found"})
		return
	}

	// 按需即探：两阶段快扫下刚入库的媒体可能尚未被后台 Worker 探测
	if h.stream != nil && m.VideoCodec == "" && m.Duration == 0 && m.FilePath != "" {
		h.stream.EnsureMediaProbed(m)
	}

	var req PlaybackInfoRequest
	if c.Request.Method == http.MethodPost && c.Request.Body != nil && c.Request.ContentLength != 0 {
		_ = c.ShouldBindJSON(&req)
	}

	maxStreamingBitrate := req.MaxStreamingBitrate
	if maxStreamingBitrate <= 0 {
		maxStreamingBitrate = firstPositiveIntQuery(
			c,
			"MaxStreamingBitrate",
			"maxStreamingBitrate",
			"maxBitrate",
		)
	}
	startTimeTicks := req.StartTimeTicks
	if startTimeTicks <= 0 {
		startTimeTicks = firstInt64Query(c, "StartTimeTicks", "startTimeTicks", "starttimeticks")
	}
	requestedSourceID := strings.TrimSpace(req.MediaSourceId)
	if requestedSourceID == "" {
		requestedSourceID = strings.TrimSpace(queryInsensitive(c, "MediaSourceId"))
	}

	// 解析显式布尔开关（POST body 优先，其次 query）
	enableDirectPlay := req.EnableDirectPlay
	if enableDirectPlay == nil {
		enableDirectPlay = optionalBoolQuery(c, "EnableDirectPlay")
	}
	enableDirectStream := req.EnableDirectStream
	if enableDirectStream == nil {
		enableDirectStream = optionalBoolQuery(c, "EnableDirectStream")
	}
	enableTranscoding := req.EnableTranscoding
	if enableTranscoding == nil {
		enableTranscoding = optionalBoolQuery(c, "EnableTranscoding")
	}

	// 解析指定音轨 / 字幕轨
	audioStreamIdx := req.AudioStreamIndex
	if audioStreamIdx == nil {
		audioStreamIdx = optionalIntQuery(c, "AudioStreamIndex")
	}
	subtitleStreamIdx := req.SubtitleStreamIndex
	if subtitleStreamIdx == nil {
		subtitleStreamIdx = optionalIntQuery(c, "SubtitleStreamIndex")
	}

	// 选取生效的 DeviceProfile：优先使用本次 PlaybackInfo 携带的，其次回退到
	// /Sessions/Capabilities/Full 上报的设备能力缓存。
	activeProfile := req.DeviceProfile
	if activeProfile == nil && h.caps != nil {
		deviceID := c.GetString("emby_device_id")
		if deviceID == "" {
			deviceID = extractAuthHeader(c).DeviceId
		}
		if cached, ok := h.caps.get(deviceID); ok && cached.DeviceProfile != nil {
			activeProfile = cached.DeviceProfile
		}
	}
	if maxStreamingBitrate <= 0 && activeProfile != nil && activeProfile.MaxStreamingBitrate > 0 {
		maxStreamingBitrate = activeProfile.MaxStreamingBitrate
	}

	sources := scoped.buildMediaSources(m, c)
	if requestedSourceID != "" && len(sources) > 1 {
		for i := range sources {
			if sources[i].Id == requestedSourceID || scoped.resolveID(requestedSourceID) == scoped.resolveID(sources[i].Id) {
				if i > 0 {
					sources[0], sources[i] = sources[i], sources[0]
				}
				break
			}
		}
	}

	playSessionID := newSessionID(c.GetString("user_id"), c.GetString("emby_device_id"))
	token, _ := extractToken(c)

	for i := range sources {
		src := &sources[i]

		// 1. 应用客户端显式指定的音轨/字幕轨
		if audioStreamIdx != nil && hasStreamOfType(src.MediaStreams, "Audio", *audioStreamIdx) {
			idx := *audioStreamIdx
			src.DefaultAudioStreamIndex = &idx
		}
		if subtitleStreamIdx != nil {
			if *subtitleStreamIdx < 0 {
				src.DefaultSubtitleStreamIndex = nil
			} else if hasStreamOfType(src.MediaStreams, "Subtitle", *subtitleStreamIdx) {
				idx := *subtitleStreamIdx
				src.DefaultSubtitleStreamIndex = &idx
			}
		}

		// 2. 基于 DeviceProfile 评估直放（DirectPlay）与直通封装（DirectStream）能力
		if activeProfile != nil && len(activeProfile.DirectPlayProfiles) > 0 {
			canRemuxToMP4 := false
			if !src.IsRemote && h.stream != nil {
				if _, ok, err := h.stream.CanManagedRemuxByID(scoped.resolveID(src.Id)); err == nil && ok {
					canRemuxToMP4 = true
				}
			}
			canDirectPlay, canDirectStream, directStreamContainer := evaluateDeviceProfile(activeProfile, src, canRemuxToMP4)
			if !canDirectPlay {
				src.SupportsDirectPlay = false
			}
			if !canDirectStream {
				src.SupportsDirectStream = false
				src.DirectStreamUrl = ""
				src.SupportsTranscoding = true
			} else if !canDirectPlay && directStreamContainer != "" {
				// 客户端不支持原封装但同一 Profile 支持视频+音频编码且服务端可转封装为目标容器（MP4）：
				// 必须将 DirectStreamUrl 指向目标容器、显式标记 Static=false 并透传所选音轨，
				// 确保 Remux 实际输出目标封装与目标音轨而非原文件或默认第 1 轨。
				remuxURL := fmt.Sprintf("/Videos/%s/stream.%s", src.Id, directStreamContainer)
				remuxParams := url.Values{}
				remuxParams.Set("Static", "false")
				if src.DefaultAudioStreamIndex != nil {
					remuxParams.Set("AudioStreamIndex", strconv.Itoa(*src.DefaultAudioStreamIndex))
				}
				if token != "" {
					remuxParams.Set("api_key", token)
				}
				src.DirectStreamUrl = appendPlaybackQuery(remuxURL, remuxParams)
			}
		}

		// 3. 应用客户端显式开关（EnableDirectPlay / EnableDirectStream / EnableTranscoding）
		if enableDirectPlay != nil && !*enableDirectPlay {
			src.SupportsDirectPlay = false
		}
		if enableDirectStream != nil && !*enableDirectStream {
			src.SupportsDirectStream = false
			src.DirectStreamUrl = ""
		}

		// 4. 码率超限或双直连均被禁用时，启用转码路径
		if (!src.SupportsDirectPlay && !src.SupportsDirectStream) ||
			(maxStreamingBitrate > 0 && src.Bitrate > 0 && maxStreamingBitrate < src.Bitrate) {
			src.SupportsTranscoding = true
		}
		if enableTranscoding != nil && !*enableTranscoding {
			src.SupportsTranscoding = false
		}

		if src.SupportsTranscoding {
			if src.TranscodingUrl == "" {
				src.TranscodingUrl = fmt.Sprintf("/Videos/%s/master.m3u8", src.Id)
				src.TranscodingSubProtocol = "hls"
				src.TranscodingContainer = "ts"
			}
			values := url.Values{}
			values.Set("PlaySessionId", playSessionID)
			values.Set("MediaSourceId", src.Id)
			if startTimeTicks > 0 {
				values.Set("StartTimeTicks", strconv.FormatInt(startTimeTicks, 10))
			}
			if maxStreamingBitrate > 0 {
				values.Set("maxBitrate", strconv.Itoa(maxStreamingBitrate))
				src.Bitrate = maxStreamingBitrate
			}
			if src.DefaultAudioStreamIndex != nil {
				values.Set("AudioStreamIndex", strconv.Itoa(*src.DefaultAudioStreamIndex))
			}
			if subtitleStreamIdx != nil && *subtitleStreamIdx < 0 {
				// 显式关闭字幕时保留 SubtitleStreamIndex=-1，避免复用 HLS 会话残留旧字幕轨
				values.Set("SubtitleStreamIndex", "-1")
			} else if src.DefaultSubtitleStreamIndex != nil {
				values.Set("SubtitleStreamIndex", strconv.Itoa(*src.DefaultSubtitleStreamIndex))
			}
			if token != "" {
				values.Set("api_key", token)
			}
			src.TranscodingUrl = appendPlaybackQuery(src.TranscodingUrl, values)
		}
	}

	c.JSON(http.StatusOK, PlaybackInfoResponse{
		MediaSources:  sources,
		PlaySessionId: playSessionID,
	})
}

// evaluateDeviceProfile 根据客户端上报的 DirectPlayProfiles 判断当前媒体源是否可直放 / 可容器封装直通。
// 严格在同一个 DirectPlayProfile 条目内校验编码组合，避免跨条目误累加（例如 MP4/HEVC/AAC 与 MKV/H264/DTS 误判 HEVC+DTS）。
func evaluateDeviceProfile(profile *DeviceProfileRequest, src *MediaSourceInfo, canRemuxToMP4 bool) (canDirectPlay, canDirectStream bool, directStreamContainer string) {
	if profile == nil || len(profile.DirectPlayProfiles) == 0 || src == nil {
		return true, true, ""
	}

	videoCodec := ""
	audioCodec := ""
	selectedAudioIdx := -1
	if src.DefaultAudioStreamIndex != nil {
		selectedAudioIdx = *src.DefaultAudioStreamIndex
	}
	for _, st := range src.MediaStreams {
		switch st.Type {
		case "Video":
			if videoCodec == "" {
				videoCodec = normalizeCodecName(st.Codec)
			}
		case "Audio":
			if selectedAudioIdx >= 0 && st.Index == selectedAudioIdx {
				audioCodec = normalizeCodecName(st.Codec)
			} else if audioCodec == "" {
				audioCodec = normalizeCodecName(st.Codec)
			}
		}
	}
	container := normalizeContainerName(src.Container)

	hasVideoProfile := false
	remuxToMP4Accepted := false

	for _, dp := range profile.DirectPlayProfiles {
		if dp.Type != "" && !strings.EqualFold(dp.Type, "Video") {
			continue
		}
		hasVideoProfile = true

		vMatch := videoCodec == "" || matchCodecList(dp.VideoCodec, videoCodec, normalizeCodecName)
		aMatch := audioCodec == "" || matchCodecList(dp.AudioCodec, audioCodec, normalizeCodecName)
		if !vMatch || !aMatch {
			continue
		}

		cMatch := container == "" || matchCodecList(dp.Container, container, normalizeContainerName)
		if cMatch {
			return true, true, ""
		}

		// 同一条目同时接受视频与音频编码，且接受 MP4 封装，且服务端具备 MP4 Remux 能力时允许 DirectStream
		if canRemuxToMP4 && matchCodecList(dp.Container, "mp4", normalizeContainerName) {
			remuxToMP4Accepted = true
		}
	}

	if !hasVideoProfile {
		return true, true, ""
	}
	if remuxToMP4Accepted {
		return false, true, "mp4"
	}
	return false, false, ""
}

func matchCodecList(rawList, target string, norm func(string) string) bool {
	rawList = strings.TrimSpace(rawList)
	if rawList == "" || rawList == "*" {
		return true
	}
	want := norm(target)
	for _, entry := range strings.Split(rawList, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if strings.HasPrefix(entry, "-") {
			if norm(strings.TrimPrefix(entry, "-")) == want {
				return false
			}
			continue
		}
		if norm(entry) == want {
			return true
		}
	}
	return false
}

func normalizeCodecName(c string) string {
	switch strings.ToLower(strings.TrimSpace(c)) {
	case "h264", "avc", "avc1", "x264":
		return "h264"
	case "hevc", "h265", "hev1", "hvc1", "x265":
		return "hevc"
	case "av1", "av01":
		return "av1"
	case "vp9", "vp09":
		return "vp9"
	case "mpeg4", "mp4v":
		return "mpeg4"
	case "aac", "mp4a":
		return "aac"
	case "ac3", "a52":
		return "ac3"
	case "eac3", "ec3", "ec-3":
		return "eac3"
	case "dts", "dca", "dts-hd", "dtshd":
		return "dts"
	case "truehd", "mlp":
		return "truehd"
	default:
		return strings.ToLower(strings.TrimSpace(c))
	}
}

func normalizeContainerName(c string) string {
	switch strings.ToLower(strings.TrimSpace(strings.TrimPrefix(c, "."))) {
	case "matroska", "mkv":
		return "mkv"
	case "mp4", "m4v":
		return "mp4"
	case "mov", "quicktime":
		return "mov"
	case "mpegts", "ts", "m2ts":
		return "ts"
	default:
		return strings.ToLower(strings.TrimSpace(strings.TrimPrefix(c, ".")))
	}
}

func hasStreamOfType(streams []MediaStream, streamType string, index int) bool {
	for _, s := range streams {
		if s.Type == streamType && s.Index == index {
			return true
		}
	}
	return false
}

func optionalBoolQuery(c *gin.Context, key string) *bool {
	raw := strings.ToLower(strings.TrimSpace(queryInsensitive(c, key)))
	if raw == "true" || raw == "1" {
		v := true
		return &v
	}
	if raw == "false" || raw == "0" {
		v := false
		return &v
	}
	return nil
}

func optionalIntQuery(c *gin.Context, key string) *int {
	raw := strings.TrimSpace(queryInsensitive(c, key))
	if raw == "" {
		return nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return nil
	}
	return &n
}

func appendPlaybackQuery(raw string, values url.Values) string {
	if raw == "" || len(values) == 0 {
		return raw
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		separator := "?"
		if strings.Contains(raw, "?") {
			separator = "&"
		}
		return raw + separator + values.Encode()
	}
	query := parsed.Query()
	for key, entries := range values {
		query.Del(key)
		for _, value := range entries {
			query.Add(key, value)
		}
	}
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

func firstPositiveIntQuery(c *gin.Context, names ...string) int {
	for _, name := range names {
		if value := atoiSafe(queryInsensitive(c, name)); value > 0 {
			return value
		}
	}
	return 0
}

func firstInt64Query(c *gin.Context, names ...string) int64 {
	for _, name := range names {
		raw := strings.TrimSpace(queryInsensitive(c, name))
		if raw == "" {
			continue
		}
		value, err := strconv.ParseInt(raw, 10, 64)
		if err == nil {
			return value
		}
	}
	return 0
}
