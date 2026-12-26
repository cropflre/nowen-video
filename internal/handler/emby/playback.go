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
//   - 所有可用的 MediaSources（支持多版本、直通/remux/HLS）
//   - 每个 source 的 MediaStreams（视频/多音轨/外挂字幕轨道与 DeliveryUrl）
//   - 一个 PlaySessionId（随后上报进度/转码拉流时携带）
//
// 官方 Emby 同时支持 GET（query string）和 POST（body 含 DeviceProfile）。

// PlaybackInfoRequest Emby 官方 POST body 字段（布尔开关用指针以区分"未传"与"显式 false"）。
type PlaybackInfoRequest struct {
	UserId               string `json:"UserId"`
	MaxStreamingBitrate  int    `json:"MaxStreamingBitrate"`
	StartTimeTicks       int64  `json:"StartTimeTicks"`
	AudioStreamIndex     *int   `json:"AudioStreamIndex"`
	SubtitleStreamIndex  *int   `json:"SubtitleStreamIndex"`
	MediaSourceId        string `json:"MediaSourceId"`
	LiveStreamId         string `json:"LiveStreamId"`
	EnableDirectPlay     *bool  `json:"EnableDirectPlay"`
	EnableDirectStream   *bool  `json:"EnableDirectStream"`
	EnableTranscoding    *bool  `json:"EnableTranscoding"`
	AllowVideoStreamCopy *bool  `json:"AllowVideoStreamCopy"`
	AllowAudioStreamCopy *bool  `json:"AllowAudioStreamCopy"`
	IsPlayback           *bool  `json:"IsPlayback"`
	AutoOpenLiveStream   *bool  `json:"AutoOpenLiveStream"`
}

// PlaybackInfoHandler 对应 GET/POST /Items/{id}/PlaybackInfo。
func (h *Handler) PlaybackInfoHandler(c *gin.Context) {
	embyID := c.Param("id")
	uuid := h.resolveID(embyID)
	if uuid == "" {
		c.JSON(http.StatusNotFound, gin.H{"Error": "Item not found"})
		return
	}

	m, err := h.mediaRepo.FindByID(uuid)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"Error": "Media not found"})
		return
	}

	// 按需即探：两阶段快扫下刚入库的媒体可能尚未被后台 Worker 探测，
	// Emby/Infuse/VidHub 等客户端请求播放前立即单飞探测一次并落库，确保编码与时长准确。
	if h.stream != nil && m.VideoCodec == "" && m.Duration == 0 && m.FilePath != "" {
		h.stream.EnsureMediaProbed(m)
	}

	var req PlaybackInfoRequest
	if c.Request.Method == http.MethodPost && c.Request.ContentLength > 0 {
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

	// 客户端显式禁用直连/直通，或显式请求低于原片码率的转码时，确保提供 TranscodingUrl
	forceTranscode := (req.EnableDirectPlay != nil && !*req.EnableDirectPlay &&
		req.EnableDirectStream != nil && !*req.EnableDirectStream) ||
		strings.EqualFold(queryInsensitive(c, "EnableDirectPlay"), "false")

	sources := h.buildMediaSources(m, c)
	if requestedSourceID != "" && len(sources) > 1 {
		// 将客户端选中的版本置于首位（同时保留全部版本以便客户端切换）
		for i := range sources {
			if sources[i].Id == requestedSourceID || h.resolveID(requestedSourceID) == h.resolveID(sources[i].Id) {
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
		if forceTranscode || (maxStreamingBitrate > 0 && src.Bitrate > 0 && maxStreamingBitrate < src.Bitrate) {
			src.SupportsTranscoding = true
		}
		if req.EnableTranscoding != nil && !*req.EnableTranscoding {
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
