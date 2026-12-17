package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"go.uber.org/zap"
)

// MetadataService 元数据刮削服务
type MetadataService struct {
	collEvidence    func(mediaID string, tmdbMovieID, collID int, name string) // 系列证据记录（可选）
	mediaRepo       *repository.MediaRepo
	seriesRepo      *repository.SeriesRepo
	libraryRepo     *repository.LibraryRepo
	personRepo      *repository.PersonRepo      // 演员信息仓储
	mediaPersonRepo *repository.MediaPersonRepo // 媒体-演员关联仓储
	javCommit       *JavCommitService           // 专用番号库统一预览/提交服务
	cfg             *config.Config
	logger          *zap.SugaredLogger
	client          *http.Client
	wsHub           *WSHub          // WebSocket事件广播
	douban          *DoubanService  // 豆瓣刮削服务（补充源）
	bangumi         *BangumiService // Bangumi刮削服务（补充源）
	ai              *AIService      // AI 元数据增强（第四层 Fallback）
	providerChain   *ProviderChain  // 多数据源调度链（第三阶段）
	thetvdb         *TheTVDBService // TheTVDB 剧集增强源
	nfoService      *NFOService     // 刮削成功后自动生成同名 NFO
}

func NewMetadataService(mediaRepo *repository.MediaRepo, seriesRepo *repository.SeriesRepo, personRepo *repository.PersonRepo, mediaPersonRepo *repository.MediaPersonRepo, cfg *config.Config, logger *zap.SugaredLogger) *MetadataService {
	s := &MetadataService{
		mediaRepo:       mediaRepo,
		seriesRepo:      seriesRepo,
		personRepo:      personRepo,
		mediaPersonRepo: mediaPersonRepo,
		cfg:             cfg,
		logger:          logger,
		client:          buildTMDbHTTPClient(cfg, logger),
		douban:          NewDoubanService(mediaRepo, cfg, logger),
		bangumi:         NewBangumiService(mediaRepo, seriesRepo, cfg, logger),
	}
	return s
}

// buildTMDbHTTPClient 构建专用于 TMDb 的 HTTP 客户端
// 解决国内网络环境下直连 api.themoviedb.org / image.tmdb.org 超时/被墙的核心问题
// 策略：
//  1. 自定义 DNS 解析器 + 超时控制
//  2. 连接级超时 5s（快速失败），总请求超时 12s
//  3. 启用 KeepAlive 复用连接，减少 TLS 握手开销
func buildTMDbHTTPClient(cfg *config.Config, logger *zap.SugaredLogger) *http.Client {
	dialer := &net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
	}

	transport := &http.Transport{
		Proxy: tmdbNetworkProxyFunc(cfg),
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			// 如果配置了代理，不做额外处理，直接连
			return dialer.DialContext(ctx, network, addr)
		},
		MaxIdleConns:          20,
		MaxIdleConnsPerHost:   10,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
	}

	logger.Infof("TMDb HTTP 客户端已初始化 (API反代: %s, 图片反代: %s, 网络出口: %s)",
		defaultIfEmpty(cfg.Secrets.TMDbAPIProxy, "官方地址"),
		defaultIfEmpty(cfg.Secrets.TMDbImageProxy, "官方地址"),
		defaultIfEmpty(proxyDisplayURL(cfg.Secrets.TMDbNetworkProxy), "直接连接"))

	return &http.Client{
		Timeout:   12 * time.Second,
		Transport: transport,
	}
}

// getTMDbAPIBase 获取 TMDb API 基础地址（支持代理）
func (s *MetadataService) getTMDbAPIBase() string {
	if proxy := s.cfg.Secrets.TMDbAPIProxy; proxy != "" {
		return strings.TrimRight(proxy, "/")
	}
	return "https://api.themoviedb.org"
}

// getTMDbImageBase 获取 TMDb 图片基础地址（支持代理）
func (s *MetadataService) getTMDbImageBase() string {
	if proxy := s.cfg.Secrets.TMDbImageProxy; proxy != "" {
		return strings.TrimRight(proxy, "/")
	}
	return "https://image.tmdb.org"
}

// defaultIfEmpty 如果字符串为空则返回默认值
func defaultIfEmpty(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// tmdbGetWithRetry 带重试的 TMDb GET 请求
// 超时后自动重试 1 次（共 2 次尝试），仍然失败则返回错误
// 每次请求携带随机 User-Agent 和浏览器级请求头，重试间隔 2-4 秒随机化
func (s *MetadataService) tmdbGetWithRetry(url string) (*http.Response, error) {
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			s.logger.Debugf("TMDb 请求重试 (%d/2): %s", attempt+1, url)
			randomDelay(2000, 4000) // 重试间隔 2-4 秒随机化
		}
		req, reqErr := http.NewRequest("GET", url, nil)
		if reqErr != nil {
			lastErr = reqErr
			continue
		}
		setAPIHeaders(req) // 设置随机 User-Agent + 浏览器级请求头
		resp, err := s.client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode == http.StatusOK {
			return resp, nil
		}
		resp.Body.Close()
		lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
		// 非临时性错误（如 401/404）不重试
		if resp.StatusCode == 401 || resp.StatusCode == 404 {
			return nil, lastErr
		}
	}
	return nil, fmt.Errorf("TMDb 请求失败（已重试）: %w", lastErr)
}

// PingTMDbProxy 仅探测代理地址的可达性（不验证 API Key）
//
// 参数：
//
//	apiProxy   要测试的 API 代理地址（如 https://api.tmdb.tools），传空表示用 https://api.themoviedb.org
//	imageProxy 要测试的图片代理地址（如 https://image.tmdb.tools），传空表示用 https://image.tmdb.org
//
// 返回：
//
//	apiOK / apiMsg     API 代理是否可达 + 文案
//	imgOK / imgMsg     图片代理是否可达 + 文案
//
// 说明：
//   - API 代理通过 HEAD/GET `/3/configuration?api_key=test_ping` 探活：
//     无论返回 200 还是 401，只要拿到 HTTP 响应就算"可达"，纯网络层探测
//   - 图片代理通过 HEAD `/t/p/w92/null` 探活：404/200/301 都算可达
//   - 全程 8 秒超时，独立于业务 client
func (s *MetadataService) PingTMDbProxy(apiProxy, imageProxy string) (apiOK bool, apiMsg string, imgOK bool, imgMsg string) {
	// 临时 client，避免业务超时设置干扰
	client := &http.Client{Timeout: 8 * time.Second}

	// ---- API 代理 ----
	apiBase := strings.TrimRight(strings.TrimSpace(apiProxy), "/")
	if apiBase == "" {
		apiBase = "https://api.themoviedb.org"
	}
	apiURL := apiBase + "/3/configuration?api_key=ping"
	if req, err := http.NewRequest("GET", apiURL, nil); err != nil {
		apiMsg = "构造请求失败: " + err.Error()
	} else {
		setAPIHeaders(req)
		resp, err := client.Do(req)
		if err != nil {
			apiMsg = "无法连通: " + err.Error()
		} else {
			defer resp.Body.Close()
			// 只要拿到 HTTP 响应就说明代理本身可达（401 表示代理转发到了 TMDb，只是 Key 无效）
			switch resp.StatusCode {
			case http.StatusOK:
				apiOK, apiMsg = true, fmt.Sprintf("可达（HTTP 200，%s）", apiBase)
			case http.StatusUnauthorized:
				apiOK, apiMsg = true, fmt.Sprintf("可达（HTTP 401，代理已转发，%s）", apiBase)
			default:
				apiOK = resp.StatusCode < 500
				apiMsg = fmt.Sprintf("HTTP %d（%s）", resp.StatusCode, apiBase)
			}
		}
	}

	// ---- 图片代理 ----
	imgBase := strings.TrimRight(strings.TrimSpace(imageProxy), "/")
	if imgBase == "" {
		imgBase = "https://image.tmdb.org"
	}
	// 用一个固定存在的小图（TMDb logo）做探活，避免 404 干扰判断
	imgURL := imgBase + "/t/p/w92/wwemzKWzjKYJFfCeiB57q3r4Bcm.png"
	if req, err := http.NewRequest("HEAD", imgURL, nil); err != nil {
		imgMsg = "构造请求失败: " + err.Error()
	} else {
		setAPIHeaders(req)
		resp, err := client.Do(req)
		if err != nil {
			imgMsg = "无法连通: " + err.Error()
		} else {
			defer resp.Body.Close()
			switch {
			case resp.StatusCode == http.StatusOK:
				imgOK, imgMsg = true, fmt.Sprintf("可达（HTTP 200，%s）", imgBase)
			case resp.StatusCode >= 300 && resp.StatusCode < 400:
				imgOK, imgMsg = true, fmt.Sprintf("可达（HTTP %d 重定向，%s）", resp.StatusCode, imgBase)
			case resp.StatusCode == http.StatusNotFound:
				// HEAD 不被支持时通常返回 404/405，再降级为 GET
				imgOK, imgMsg = false, fmt.Sprintf("HTTP 404（%s，资源缺失或代理不支持 HEAD）", imgBase)
			default:
				imgOK = resp.StatusCode < 500
				imgMsg = fmt.Sprintf("HTTP %d（%s）", resp.StatusCode, imgBase)
			}
		}
	}
	return
}

// PingTMDb 测试 TMDb API Key 的连通性与有效性
//
// 参数：
//
//	apiKey  要测试的 API Key；传空字符串则使用当前已保存的配置
//
// 返回：
//
//	ok      是否连通且 Key 有效
//	msg     展示给用户的文案（成功时包含简单的 TMDb 状态信息；失败时包含原因）
//	err     非业务性的错误（一般可忽略，直接看 ok+msg 即可）
//
// 说明：
//   - 使用 TMDb 的 /3/authentication 端点进行轻量级校验，不会消耗配额
//   - 超时、网络错误等全部返回为 ok=false，并在 msg 中说明
//   - 401 会被识别为「Key 无效」，其他 HTTP 错误返回状态码
func (s *MetadataService) PingTMDb(apiKey string) (ok bool, msg string) {
	key := strings.TrimSpace(apiKey)
	if key == "" {
		key = s.cfg.Secrets.TMDbAPIKey
	}
	if key == "" {
		return false, "未配置 TMDb API Key"
	}

	base := s.getTMDbAPIBase()
	// /3/authentication 端点非常轻量，返回 {"success":true} 即表示 Key 可用
	apiURL := fmt.Sprintf("%s/3/authentication?api_key=%s", base, url.QueryEscape(key))

	req, err := http.NewRequest("GET", apiURL, nil)
	if err != nil {
		return false, "构造请求失败: " + err.Error()
	}
	setAPIHeaders(req)

	resp, err := s.client.Do(req)
	if err != nil {
		// 网络/超时等
		return false, "网络请求失败: " + err.Error() + "（请检查网络或 TMDb 代理配置）"
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		var body struct {
			Success bool `json:"success"`
		}
		if decErr := json.NewDecoder(resp.Body).Decode(&body); decErr != nil {
			// 解析失败但 200，算连通但给出提示
			return true, "连接成功，但响应解析异常"
		}
		if body.Success {
			tip := "官方直连"
			if s.cfg.Secrets.TMDbAPIProxy != "" {
				tip = "代理: " + s.cfg.Secrets.TMDbAPIProxy
			}
			return true, "连接成功，API Key 有效（" + tip + "）"
		}
		return false, "TMDb 返回 success=false，Key 可能无效"
	case http.StatusUnauthorized:
		return false, "API Key 无效或已被禁用（401 Unauthorized）"
	case http.StatusTooManyRequests:
		return false, "请求过于频繁（429），请稍后再试"
	default:
		return false, fmt.Sprintf("TMDb 返回异常状态码：HTTP %d", resp.StatusCode)
	}
}

// SetWSHub 设置WebSocket Hub（延迟注入）
func (s *MetadataService) SetWSHub(hub *WSHub) {
	s.wsHub = hub
}

// SetAIService 设置 AI 服务（延迟注入）
func (s *MetadataService) SetAIService(ai *AIService) {
	s.ai = ai
}

// SetProviderChain 设置多数据源调度链（延迟注入）
func (s *MetadataService) SetProviderChain(chain *ProviderChain) {
	s.providerChain = chain
}

// SetJavRouting 注入库仓储与番号提交服务，确保专用番号库与普通影视刮削严格分流
func (s *MetadataService) SetJavRouting(libRepo *repository.LibraryRepo, javCommit *JavCommitService) {
	s.libraryRepo = libRepo
	s.javCommit = javCommit
}

// SetTheTVDBService 设置 TheTVDB 服务（延迟注入）
func (s *MetadataService) SetTheTVDBService(thetvdb *TheTVDBService) {
	s.thetvdb = thetvdb
}

// SetCollectionEvidence 注入系列证据记录回调（TMDb belongs_to_collection）。
func (s *MetadataService) SetCollectionEvidence(fn func(mediaID string, tmdbMovieID, collID int, name string)) {
	s.collEvidence = fn
}

// SetNFOService 设置 NFO 写入服务（延迟注入）。
func (s *MetadataService) SetNFOService(nfo *NFOService) {
	s.nfoService = nfo
}

// ==================== TMDb API 数据结构 ====================

// TMDbSearchResult TMDb搜索结果
type TMDbSearchResult struct {
	Page         int         `json:"page"`
	TotalResults int         `json:"total_results"`
	Results      []TMDbMovie `json:"results"`
}

// TMDbMovie TMDb电影/剧集信息
type TMDbMovie struct {
	ID            int     `json:"id"`
	Title         string  `json:"title"`
	Name          string  `json:"name"` // 用于TV
	OriginalTitle string  `json:"original_title"`
	OriginalName  string  `json:"original_name"` // 用于TV
	Overview      string  `json:"overview"`
	PosterPath    string  `json:"poster_path"`
	BackdropPath  string  `json:"backdrop_path"`
	ReleaseDate   string  `json:"release_date"`
	FirstAirDate  string  `json:"first_air_date"` // 用于TV
	VoteAverage   float64 `json:"vote_average"`
	GenreIDs      []int   `json:"genre_ids"`
	Runtime       int     `json:"runtime"`
	// MatchScore 候选匹配度：与 bestMatchResult 同一套打分信号，
	// 仅供手动匹配弹窗展示，不参与自动选择。
	MatchScore float64 `json:"match_score,omitempty"`
}

// TMDbMovieDetail TMDb电影详情
type TMDbMovieDetail struct {
	ID            int               `json:"id"`
	Title         string            `json:"title"`
	OriginalTitle string            `json:"original_title"`
	Overview      string            `json:"overview"`
	PosterPath    string            `json:"poster_path"`
	BackdropPath  string            `json:"backdrop_path"`
	ReleaseDate   string            `json:"release_date"`
	VoteAverage   float64           `json:"vote_average"`
	Runtime       int               `json:"runtime"`
	Genres        []TMDbGenre       `json:"genres"`
	ReleaseDates  *TMDbReleaseDates `json:"release_dates,omitempty"`
	Videos        *TMDbVideosWrap   `json:"videos,omitempty"` // append_to_response=videos
	// BelongsToCollection 随详情一并返回，无需额外请求；缺失时为 nil（不代表影片不属于任何合集）
	BelongsToCollection *struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"belongs_to_collection,omitempty"`
}

// TMDbReleaseDates records country-specific classifications returned with a movie.
type TMDbReleaseDates struct {
	Results []struct {
		Country  string `json:"iso_3166_1"`
		Releases []struct {
			Certification string `json:"certification"`
		} `json:"release_dates"`
	} `json:"results"`
}

// TMDbVideosWrap TMDb视频包装
type TMDbVideosWrap struct {
	Results []TMDbVideo `json:"results"`
}

// TMDbVideo TMDb视频（预告片/花絮）
type TMDbVideo struct {
	Key      string `json:"key"`      // YouTube video ID
	Site     string `json:"site"`     // "YouTube"
	Type     string `json:"type"`     // "Trailer", "Teaser", "Featurette"
	Official bool   `json:"official"` // 是否官方
}

// TMDbGenre TMDb类型
type TMDbGenre struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// TMDbTVSeasonDetail TMDb TV 季详情（包含每集信息）
type TMDbTVSeasonDetail struct {
	ID           int             `json:"id"`
	SeasonNumber int             `json:"season_number"`
	Name         string          `json:"name"`
	Overview     string          `json:"overview"`
	AirDate      string          `json:"air_date"`
	Episodes     []TMDbTVEpisode `json:"episodes"`
}

// TMDbTVEpisode TMDb TV 单集信息
type TMDbTVEpisode struct {
	ID            int     `json:"id"`
	EpisodeNumber int     `json:"episode_number"`
	SeasonNumber  int     `json:"season_number"`
	Name          string  `json:"name"`
	Overview      string  `json:"overview"`
	AirDate       string  `json:"air_date"`
	StillPath     string  `json:"still_path"`
	VoteAverage   float64 `json:"vote_average"`
	Runtime       int     `json:"runtime"`
}

// TMDbFindResult TMDb Find API 返回结果（通过外部 ID 查找）
type TMDbFindResult struct {
	MovieResults []TMDbMovie `json:"movie_results"`
	TVResults    []TMDbMovie `json:"tv_results"`
}

// FindByIMDbID 通过 IMDB ID 查找 TMDb 条目
// 使用 TMDb 的 /3/find/{external_id} API，支持 IMDB ID (tt开头) 转换为 TMDb ID
// 返回: (TMDb搜索结果, 媒体类型 "movie"/"tv", 错误)
func (s *MetadataService) FindByIMDbID(imdbID string) (*TMDbMovie, string, error) {
	if s.cfg.Secrets.TMDbAPIKey == "" {
		return nil, "", fmt.Errorf("TMDb API Key 未配置")
	}

	apiURL := fmt.Sprintf("%s/3/find/%s?api_key=%s&external_source=imdb_id&language=zh-CN",
		s.getTMDbAPIBase(), imdbID, s.cfg.Secrets.TMDbAPIKey)

	resp, err := s.tmdbGetWithRetry(apiURL)
	if err != nil {
		return nil, "", fmt.Errorf("TMDb Find API 请求失败: %w", err)
	}
	defer resp.Body.Close()

	var result TMDbFindResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, "", fmt.Errorf("解析 TMDb Find 响应失败: %w", err)
	}

	// 优先返回电影结果
	if len(result.MovieResults) > 0 {
		s.logger.Infof("IMDB ID %s -> TMDb 电影 ID %d (%s)", imdbID, result.MovieResults[0].ID, result.MovieResults[0].Title)
		return &result.MovieResults[0], "movie", nil
	}

	// 其次返回剧集结果
	if len(result.TVResults) > 0 {
		name := result.TVResults[0].Name
		if name == "" {
			name = result.TVResults[0].Title
		}
		s.logger.Infof("IMDB ID %s -> TMDb 剧集 ID %d (%s)", imdbID, result.TVResults[0].ID, name)
		return &result.TVResults[0], "tv", nil
	}

	return nil, "", fmt.Errorf("IMDB ID %s 在 TMDb 中未找到匹配结果", imdbID)
}

// ConvertIMDbToTMDbID 将 IMDB ID 转换为 TMDb ID
// 返回: (tmdbID, mediaType, error)
func (s *MetadataService) ConvertIMDbToTMDbID(imdbID string) (int, string, error) {
	movie, mediaType, err := s.FindByIMDbID(imdbID)
	if err != nil {
		return 0, "", err
	}
	return movie.ID, mediaType, nil
}

// TMDbCredits TMDb 演职人员信息（/movie/{id}/credits 或 /tv/{id}/credits 返回）
type TMDbCredits struct {
	Cast []TMDbCastMember `json:"cast"`
	Crew []TMDbCrewMember `json:"crew"`
}

// TMDbCastMember TMDb 演员信息
type TMDbCastMember struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Character   string `json:"character"`
	ProfilePath string `json:"profile_path"`
	Order       int    `json:"order"`
}

// TMDbCrewMember TMDb 剧组成员信息
type TMDbCrewMember struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Job         string `json:"job"`
	Department  string `json:"department"`
	ProfilePath string `json:"profile_path"`
}

// ==================== 核心方法 ====================

// Library settings decide the metadata source, including for old NFO imports.
// A missing library must not fall back to an external title search.
func (s *MetadataService) usesCodeMatching(libraryID string) (bool, error) {
	if s.libraryRepo == nil {
		return false, nil
	}
	lib, err := s.libraryRepo.FindByID(libraryID)
	if err != nil || lib == nil {
		return false, ErrLibraryNotFound
	}
	return lib.IsJavLibrary(), nil
}

func (s *MetadataService) mediaForTitleMatch(mediaID string) (*model.Media, error) {
	media, err := s.mediaRepo.FindByID(mediaID)
	if err != nil {
		return nil, ErrMediaNotFound
	}
	byCode, err := s.usesCodeMatching(media.LibraryID)
	if err != nil {
		return nil, err
	}
	if byCode {
		return nil, fmt.Errorf("该媒体库使用番号匹配，请在影片详情中修改番号")
	}
	return media, nil
}

// ScrapeMedia 为单个媒体项刮削元数据
// ScrapeMedia 刮削单个媒体的元数据（默认全部替换档，保留既有调用方行为）。
func (s *MetadataService) ScrapeMedia(mediaID string) error {
	return s.ScrapeMediaWithMode(mediaID, ScrapeModeReplace)
}

// ScrapeMediaWithMode 按指定档位刮削单个媒体的元数据。
// 只补缺失档下，已有值的字段与已锁定的字段不被覆盖；
// 演职人员已有记录时不再重新保存。
func (s *MetadataService) ScrapeMediaWithMode(mediaID string, mode ScrapeMode) error {
	media, err := s.mediaRepo.FindByID(mediaID)
	if err != nil {
		return ErrMediaNotFound
	}

	byCode, err := s.usesCodeMatching(media.LibraryID)
	if err != nil {
		return err
	}
	if byCode {
		if s.javCommit == nil {
			return newJavError(JavErrDisabled, "", "番号刮削服务未初始化", nil)
		}
		preview, pErr := s.javCommit.Preview(context.Background(), JavPreviewRequest{
			MediaID:     media.ID,
			Mode:        string(mode),
			BypassCache: mode == ScrapeModeReplace,
		})
		if pErr != nil {
			return pErr
		}
		if preview.ErrorCode != "" || preview.Candidate == nil {
			return newJavError(preview.ErrorCode, "", preview.ErrorMessage, nil)
		}
		_, applyErr := s.javCommit.Apply(context.Background(), JavApplyRequest{
			MediaID:          media.ID,
			PreviewID:        preview.PreviewID,
			ExpectedRevision: preview.BaseRevision,
			Mode:             string(mode),
			SyncAssets:       true,
		})
		return applyErr
	}

	s.logger.Infof("开始刮削元数据: %s", media.Title)

	// P3: 更新刮削尝试次数和时间
	now := time.Now()
	media.ScrapeAttempts++
	media.LastScrapeAt = &now

	// P1: 如果扫描阶段已从文件名解析到 IMDB ID，先转换为 TMDb ID
	if media.IMDbID != "" && media.TMDbID == 0 {
		s.logger.Infof("检测到 IMDbID=%s（来自文件名），通过 TMDb Find API 转换: %s", media.IMDbID, media.Title)
		tmdbID, mediaType, err := s.ConvertIMDbToTMDbID(media.IMDbID)
		if err == nil {
			media.TMDbID = tmdbID
			if mediaType == "tv" && media.MediaType == "movie" {
				media.MediaType = "episode"
			}
			s.logger.Infof("IMDB ID %s -> TMDb ID %d (%s)", media.IMDbID, tmdbID, mediaType)
		} else {
			s.logger.Debugf("IMDB ID %s 转换失败，回退到搜索模式: %v", media.IMDbID, err)
		}
	}

	// P1: 如果扫描阶段已从文件名解析到 TMDb ID，直接用 ID 获取详情，跳过搜索步骤
	if media.TMDbID > 0 && media.Overview == "" {
		s.logger.Infof("检测到 TMDbID=%d（来自文件名），直接使用 ID 刮削: %s", media.TMDbID, media.Title)
		var idErr error
		if media.MediaType == "movie" {
			idErr = s.scrapeMovieByTMDbID(media, media.TMDbID, mode)
		} else {
			idErr = s.scrapeTVByTMDbID(media, media.TMDbID, mode)
		}
		if idErr == nil {
			// P3+: 仅当海报也成功下载时才标记 scraped；否则标记 partial 以便下次重试
			if media.PosterPath == "" {
				media.ScrapeStatus = "partial"
			} else {
				media.ScrapeStatus = "scraped"
			}
			if saveErr := s.mediaRepo.Update(media); saveErr != nil {
				s.logger.Errorf("保存元数据失败: %s - %v", media.Title, saveErr)
				return saveErr
			}
			s.writeNFOAfterScrape(media.ID, media.ScrapeStatus)
			s.logger.Infof("TMDb ID 直连刮削成功 (status=%s): %s", media.ScrapeStatus, media.Title)
			randomDelay(1500, 3000)
			return nil
		}
		s.logger.Debugf("TMDb ID 直连刮削失败，回退到搜索模式: %s - %v", media.Title, idErr)
	}

	// 从标题中提取搜索关键词和年份
	searchTitle, year := s.parseTitle(media.Title)
	// 如果扫描阶段已提取到年份但标题解析未提取到，使用扫描阶段的年份
	if year == 0 && media.Year > 0 {
		year = media.Year
	}

	// 如果已配置 ProviderChain，使用新的多数据源调度链
	if s.providerChain != nil {
		err := s.providerChain.ScrapeMedia(media, searchTitle, year, mode)
		if err != nil {
			s.logger.Debugf("多数据源调度链刮削失败: %s - %v", media.Title, err)
			return err
		}
		// 保存更新
		if saveErr := s.mediaRepo.Update(media); saveErr != nil {
			s.logger.Errorf("保存元数据失败: %s - %v", media.Title, saveErr)
			return saveErr
		}
		// P3+: 仅当海报也成功下载时才标记 scraped；否则标记 partial 以便下次重试补海报
		finalStatus := "scraped"
		if media.PosterPath == "" {
			finalStatus = "partial"
		}
		media.ScrapeStatus = finalStatus
		s.mediaRepo.UpdateFields(media.ID, map[string]interface{}{"scrape_status": finalStatus})
		s.writeNFOAfterScrape(media.ID, finalStatus)
		s.logger.Infof("元数据刮削完成 (多数据源, status=%s): %s", finalStatus, media.Title)
		randomDelay(1500, 3000) // 单次刮削完成后等待 1.5-3 秒，防止限流
		return nil
	}

	// === 兼容旧版逻辑（未配置 ProviderChain 时的 Fallback） ===

	// 第一步：尝试TMDb刮削（超时 5s 快速失败，不拖慢整体流程）
	var tmdbErr error
	if s.cfg.Secrets.TMDbAPIKey != "" {
		if media.MediaType == "movie" {
			tmdbErr = s.scrapeMovie(media, searchTitle, year, mode)
		} else {
			tmdbErr = s.scrapeTV(media, searchTitle, year, mode)
		}
		if tmdbErr != nil {
			s.logger.Debugf("TMDb 刮削失败: %s - %v", media.Title, tmdbErr)
		}
	} else {
		tmdbErr = fmt.Errorf("TMDb API Key未配置")
	}

	// 第二步：如果TMDb失败或信息不完整，自动 Fallback 到豆瓣补充
	needFallback := tmdbErr != nil || media.Overview == "" || media.PosterPath == "" || media.Rating == 0

	if needFallback {
		s.logger.Debugf("TMDb刮削%s，尝试补充源: %s",
			map[bool]string{true: "失败", false: "信息不完整"}[tmdbErr != nil],
			media.Title)

		// 重新获取最新的media数据（TMDb可能已部分更新）
		if tmdbErr == nil {
			if updated, err := s.mediaRepo.FindByID(mediaID); err == nil {
				media = updated
			}
		}

		// 尝试豆瓣补充
		if doubanErr := s.douban.ScrapeMedia(media, searchTitle, year); doubanErr != nil {
			s.logger.Debugf("豆瓣刮削也失败: %s - %v", media.Title, doubanErr)
		} else {
			s.logger.Infof("豆瓣补充刮削成功: %s", media.Title)
		}

		// 第三步：如果仍然不完整，继续 Fallback 到 Bangumi 补充
		// 重新获取数据（豆瓣可能已部分更新）
		if updated, err := s.mediaRepo.FindByID(mediaID); err == nil {
			media = updated
		}
		needBangumi := media.Overview == "" || media.PosterPath == "" || media.Rating == 0
		if needBangumi && s.bangumi.IsEnabled() {
			s.logger.Debugf("信息仍不完整，尝试 Bangumi 补充: %s", media.Title)
			if bangumiErr := s.bangumi.ScrapeMedia(media, searchTitle, year); bangumiErr != nil {
				s.logger.Debugf("Bangumi 刮削也失败: %s - %v", media.Title, bangumiErr)
			} else {
				s.logger.Infof("Bangumi 补充刮削成功: %s", media.Title)
			}
		}

		// 如果所有数据源都失败，返回原始TMDb错误
		if tmdbErr != nil {
			if updated, err := s.mediaRepo.FindByID(mediaID); err == nil {
				if updated.Overview == "" && updated.PosterPath == "" {
					// 第四步：AI 元数据增强（最后的 Fallback）
					if s.ai != nil && s.ai.IsMetadataEnhanceEnabled() {
						s.logger.Debugf("尝试 AI 元数据增强: %s", media.Title)
						if aiErr := s.ai.EnrichMetadata(updated, searchTitle); aiErr != nil {
							s.logger.Debugf("AI 元数据增强也失败: %s - %v", media.Title, aiErr)
						} else {
							s.logger.Infof("AI 元数据增强成功: %s", media.Title)
							updated.ScrapeStatus = "scraped" // P3: AI 增强成功
							s.mediaRepo.Update(updated)
							s.writeNFOAfterScrape(updated.ID, updated.ScrapeStatus)
							return nil
						}
					}
					// P3: 所有数据源都失败，标记为 failed
					s.mediaRepo.UpdateFields(mediaID, map[string]interface{}{
						"scrape_status": "failed",
					})
					return tmdbErr
				}
			}
		}
	}

	// P3+: 旧版路径刮削完成，根据海报是否下载成功标记状态
	// 重新获取最新 media 以获取可能在 fallback 中更新的 PosterPath
	finalStatus := "scraped"
	if latest, ferr := s.mediaRepo.FindByID(media.ID); ferr == nil {
		if latest.PosterPath == "" {
			finalStatus = "partial"
		}
	} else if media.PosterPath == "" {
		finalStatus = "partial"
	}
	s.mediaRepo.UpdateFields(media.ID, map[string]interface{}{
		"scrape_status": finalStatus,
	})
	s.writeNFOAfterScrape(media.ID, finalStatus)

	// 等待一下避免限流（随机 1.5-3 秒）
	randomDelay(1500, 3000)

	return nil
}

// ScrapeLibrary 为整个媒体库刮削元数据（P3: 并发刮削池 + 失败重试窗口）
func (s *MetadataService) ScrapeLibrary(libraryID string, mediaList []model.Media) (int, int) {
	if byCode, err := s.usesCodeMatching(libraryID); err != nil || byCode {
		return 0, 0
	}
	if s.cfg.Secrets.TMDbAPIKey == "" && s.providerChain == nil {
		s.logger.Warn("TMDb API Key未配置且无可用数据源，跳过元数据刮削")
		return 0, 0
	}

	// P3+: 使用增强的过滤逻辑
	// - 跳过已完全刮削（scraped）和手动标记（manual）的记录
	// - 跳过最近 7 天内失败的记录
	// - 对 partial 状态（信息部分补全但海报缺失）保留重试
	var needScrape []model.Media
	for _, media := range mediaList {
		// 跳过已成功刮削的记录（避免重复刮削已有元数据的电影）
		if media.ScrapeStatus == "scraped" {
			continue
		}
		// 跳过手动标记为不需要刮削的记录
		if media.ScrapeStatus == "manual" {
			continue
		}
		if media.Overview == "" || media.PosterPath == "" {
			// 跳过最近 7 天内已尝试刮削但失败的记录
			if media.ScrapeStatus == "failed" && media.LastScrapeAt != nil {
				if time.Since(*media.LastScrapeAt) < 7*24*time.Hour {
					continue
				}
			}
			// partial 状态（缺海报）：间隔 1 小时以上才重试，避免连续刮削打爆 API
			if media.ScrapeStatus == "partial" && media.LastScrapeAt != nil {
				if time.Since(*media.LastScrapeAt) < 1*time.Hour {
					continue
				}
			}
			needScrape = append(needScrape, media)
		}
	}

	if len(needScrape) == 0 {
		return 0, 0
	}

	total := len(needScrape)
	var success int32
	var failed int32

	// 发送刮削开始事件
	s.broadcastScrapeEvent(EventScrapeStarted, &ScrapeProgressData{
		LibraryID: libraryID,
		Total:     total,
		Message:   fmt.Sprintf("开始元数据刮削，共 %d 个媒体待处理", total),
	})

	// P3: 并发刮削池（默认 3 个 worker，考虑 TMDb 限速 40 req/10s）
	workerCount := 3
	jobs := make(chan int, total)
	var wg sync.WaitGroup
	var mu sync.Mutex
	processed := 0

	for w := 0; w < workerCount; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				media := needScrape[idx]
				if err := s.ScrapeMedia(media.ID); err != nil {
					s.logger.Debugf("刮削失败: %s - %v", media.Title, err)
					// P3: 标记刮削失败状态
					s.mediaRepo.UpdateFields(media.ID, map[string]interface{}{
						"scrape_status": "failed",
					})
					atomic.AddInt32(&failed, 1)
				} else {
					atomic.AddInt32(&success, 1)
				}

				// 发送刮削进度事件（加锁保证顺序）
				mu.Lock()
				processed++
				currentProcessed := processed
				currentSuccess := int(atomic.LoadInt32(&success))
				currentFailed := int(atomic.LoadInt32(&failed))
				mu.Unlock()

				s.broadcastScrapeEvent(EventScrapeProgress, &ScrapeProgressData{
					LibraryID:  libraryID,
					Current:    currentProcessed,
					Total:      total,
					Success:    currentSuccess,
					Failed:     currentFailed,
					MediaTitle: media.Title,
					Message:    fmt.Sprintf("刮削进度: [%d/%d] %s", currentProcessed, total, media.Title),
				})

				// TMDb限速保护：每个 worker 内部间隔 2-5 秒随机化
				randomDelay(2000, 5000)
			}
		}()
	}

	// 分发任务
	for i := range needScrape {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	finalSuccess := int(atomic.LoadInt32(&success))
	finalFailed := int(atomic.LoadInt32(&failed))

	// 发送刮削完成事件
	s.broadcastScrapeEvent(EventScrapeCompleted, &ScrapeProgressData{
		LibraryID: libraryID,
		Current:   total,
		Total:     total,
		Success:   finalSuccess,
		Failed:    finalFailed,
		Message:   fmt.Sprintf("元数据刮削完成: 成功 %d, 失败 %d", finalSuccess, finalFailed),
	})

	s.logger.Infof("元数据刮削完成: 成功 %d, 失败 %d (并发 %d workers)", finalSuccess, finalFailed, workerCount)
	return finalSuccess, finalFailed
}

// broadcastScrapeEvent 广播刮削事件
func (s *MetadataService) broadcastScrapeEvent(eventType string, data *ScrapeProgressData) {
	if s.wsHub != nil {
		s.wsHub.BroadcastEvent(eventType, data)
	}
}

func (s *MetadataService) writeNFOAfterScrape(mediaID, status string) {
	if s.nfoService == nil || status == "failed" {
		return
	}

	media, err := s.mediaRepo.FindByID(mediaID)
	if err != nil {
		s.logger.Debugf("NFO 生成前获取媒体失败: %s - %v", mediaID, err)
		return
	}
	if !hasNFOReadyMetadata(media) {
		s.logger.Debugf("媒体元数据不足，跳过 NFO 生成: %s", media.Title)
		return
	}
	if media.FilePath == "" || IsWebDAVPath(media.FilePath) {
		s.logger.Debugf("媒体路径不支持写入 NFO，跳过: %s", media.FilePath)
		return
	}

	var people []model.MediaPerson
	if s.mediaPersonRepo != nil {
		if list, listErr := s.mediaPersonRepo.ListByMediaID(media.ID); listErr == nil {
			people = list
		} else {
			s.logger.Debugf("读取演职人员失败，继续生成基础 NFO: %s - %v", media.Title, listErr)
		}
	}

	nfoPath, err := s.nfoService.WriteMediaNFO(media.FilePath, media, people, NFOWriteOptions{ExistingPolicy: NFOExistingSkip})
	if err != nil {
		s.logger.Debugf("NFO 自动生成失败（不影响刮削结果）: %s - %v", media.Title, err)
		return
	}
	s.logger.Debugf("NFO 自动生成完成: %s", nfoPath)
}

func hasNFOReadyMetadata(media *model.Media) bool {
	if media == nil {
		return false
	}
	return media.Overview != "" ||
		media.Rating > 0 ||
		media.Genres != "" ||
		media.PosterPath != "" ||
		media.BackdropPath != "" ||
		media.TMDbID > 0 ||
		media.DoubanID != "" ||
		media.BangumiID > 0 ||
		media.IMDbID != ""
}

// scrapeMovie 刮削电影元数据
func (s *MetadataService) scrapeMovie(media *model.Media, searchTitle string, year int, mode ScrapeMode) error {
	guard := newScrapeGuard(mode, media.LockedFields)
	// 为了兼容 TMDb 未收录中文名但收录了英文名的情况，
	// 这里再解析一次拿到英文别名（alt），并按"中文→无年份→英文"的三段式搜索。
	_, alt, _ := s.parseTitleWithAlt(media.Title)
	results, err := s.searchTMDbWithAlt("movie", searchTitle, alt, year)
	if err != nil {
		return err
	}

	if len(results) == 0 {
		return fmt.Errorf("未找到匹配结果: %s", searchTitle)
	}

	// P1: 使用置信度排序选择最佳匹配结果
	best := s.bestMatchResult(results, searchTitle, year)

	if media.TMDbID != best.ID {
		media.TMDbRatingData = ""
	}
	// 获取详情
	detail, err := s.getMovieDetail(best.ID)
	if err != nil {
		// 用搜索结果的信息也可以
		s.applySearchResult(media, &best, guard)
	} else {
		s.applyMovieDetail(media, detail, guard)
	}

	// 下载海报：只补缺失档下已有海报时不重复下载；锁定字段不下载。
	if best.PosterPath != "" && !guard.skip("poster", media.PosterPath == "") {
		localPath, err := s.downloadPoster(media, best.PosterPath)
		if err == nil {
			media.PosterPath = localPath
		}
	}

	// 下载背景图
	if best.BackdropPath != "" && !guard.skip("backdrop", media.BackdropPath == "") {
		localPath, err := s.downloadBackdrop(media, best.BackdropPath)
		if err == nil {
			media.BackdropPath = localPath
		}
	}

	// 获取并保存演职人员（失败只记日志，不动已有数据；
	// 只补缺失档下已有演职记录时不再重新保存）
	if s.cfg.Secrets.TMDbAPIKey != "" && best.ID > 0 && !(mode == ScrapeModeFillMissing && s.hasMediaCast(media.ID)) {
		s.loadAndSaveTMDbCredits(s.getTMDbMovieCredits, func(c *TMDbCredits) { s.saveCreditsForMedia(media.ID, c) }, media.ID, media.Title, best.ID)
	}

	return s.mediaRepo.Update(media)
}

// scrapeTV 刮削剧集元数据
func (s *MetadataService) scrapeTV(media *model.Media, searchTitle string, year int, mode ScrapeMode) error {
	guard := newScrapeGuard(mode, media.LockedFields)
	_, alt, _ := s.parseTitleWithAlt(media.Title)
	results, err := s.searchTMDbWithAlt("tv", searchTitle, alt, year)
	if err != nil {
		return err
	}

	if len(results) == 0 {
		return fmt.Errorf("未找到匹配结果: %s", searchTitle)
	}

	// P1: 使用置信度排序选择最佳匹配结果
	best := s.bestMatchResult(results, searchTitle, year)

	// 应用搜索结果
	title := best.Name
	if title == "" {
		title = best.Title
	}
	origTitle := best.OriginalName
	if origTitle == "" {
		origTitle = best.OriginalTitle
	}

	if title != "" && !guard.skip("title", media.Title == "") {
		media.Title = title
	}
	if !guard.skip("orig_title", media.OrigTitle == "") {
		media.OrigTitle = origTitle
	}
	if best.Overview != "" && !guard.skip("overview", media.Overview == "") {
		media.Overview = best.Overview
	}
	if !guard.skip("rating", media.Rating == 0) {
		media.Rating = best.VoteAverage
	}

	dateStr := best.FirstAirDate
	if dateStr == "" {
		dateStr = best.ReleaseDate
	}
	if len(dateStr) >= 4 && !guard.skip("year", media.Year == 0) {
		media.Year, _ = strconv.Atoi(dateStr[:4])
	}
	if best.ReleaseDate != "" {
		media.Premiered = best.ReleaseDate
	} else if best.FirstAirDate != "" {
		media.Premiered = best.FirstAirDate
	}

	// 下载海报
	if best.PosterPath != "" && !guard.skip("poster", media.PosterPath == "") {
		localPath, err := s.downloadPoster(media, best.PosterPath)
		if err == nil {
			media.PosterPath = localPath
		}
	}

	if best.BackdropPath != "" && !guard.skip("backdrop", media.BackdropPath == "") {
		localPath, err := s.downloadBackdrop(media, best.BackdropPath)
		if err == nil {
			media.BackdropPath = localPath
		}
	}

	// 获取并保存演职人员（与电影路径一致；剧集用 TV credits 接口；
	// 只补缺失档下已有演职记录时不再重新保存）
	if s.cfg.Secrets.TMDbAPIKey != "" && best.ID > 0 && !(mode == ScrapeModeFillMissing && s.hasMediaCast(media.ID)) {
		s.loadAndSaveTMDbCredits(s.getTMDbTVCredits, func(c *TMDbCredits) { s.saveCreditsForMedia(media.ID, c) }, media.ID, media.Title, best.ID)
	}

	return s.mediaRepo.Update(media)
}

// scrapeMovieByTMDbID 通过 TMDb ID 直接获取电影详情（跳过搜索步骤）
// P1: 当文件名中包含 [tmdbid=xxx] 标签时调用，100% 精确匹配
func (s *MetadataService) scrapeMovieByTMDbID(media *model.Media, tmdbID int, mode ScrapeMode) error {
	guard := newScrapeGuard(mode, media.LockedFields)
	detail, err := s.getMovieDetail(tmdbID)
	if err != nil {
		return fmt.Errorf("TMDb ID=%d 获取电影详情失败: %w", tmdbID, err)
	}
	s.applyMovieDetail(media, detail, guard)
	media.TMDbID = tmdbID

	// 下载海报
	if detail.PosterPath != "" && !guard.skip("poster", media.PosterPath == "") {
		localPath, dlErr := s.downloadPoster(media, detail.PosterPath)
		if dlErr == nil {
			media.PosterPath = localPath
		}
	}
	// 下载背景图
	if detail.BackdropPath != "" && !guard.skip("backdrop", media.BackdropPath == "") {
		localPath, dlErr := s.downloadBackdrop(media, detail.BackdropPath)
		if dlErr == nil {
			media.BackdropPath = localPath
		}
	}
	// 获取演职人员（失败只记日志，不动已有数据；
	// 只补缺失档下已有演职记录时不再重新保存）
	if !(mode == ScrapeModeFillMissing && s.hasMediaCast(media.ID)) {
		s.loadAndSaveTMDbCredits(s.getTMDbMovieCredits, func(c *TMDbCredits) { s.saveCreditsForMedia(media.ID, c) }, media.ID, media.Title, tmdbID)
	}

	return s.mediaRepo.Update(media)
}

// scrapeTVByTMDbID 通过 TMDb ID 直接获取剧集详情（跳过搜索步骤）
func (s *MetadataService) scrapeTVByTMDbID(media *model.Media, tmdbID int, mode ScrapeMode) error {
	guard := newScrapeGuard(mode, media.LockedFields)
	// 使用 TMDb TV Detail API
	apiURL := fmt.Sprintf("%s/3/tv/%d?api_key=%s&language=zh-CN",
		s.getTMDbAPIBase(), tmdbID, s.cfg.Secrets.TMDbAPIKey)
	resp, err := s.tmdbGetWithRetry(apiURL)
	if err != nil {
		return fmt.Errorf("TMDb TV ID=%d 获取详情失败: %w", tmdbID, err)
	}
	defer resp.Body.Close()

	var tvDetail struct {
		ID           int     `json:"id"`
		Name         string  `json:"name"`
		OriginalName string  `json:"original_name"`
		Overview     string  `json:"overview"`
		PosterPath   string  `json:"poster_path"`
		BackdropPath string  `json:"backdrop_path"`
		FirstAirDate string  `json:"first_air_date"`
		VoteAverage  float64 `json:"vote_average"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tvDetail); err != nil {
		return fmt.Errorf("解析 TMDb TV 详情失败: %w", err)
	}

	if tvDetail.Name != "" && !guard.skip("title", media.Title == "") {
		media.Title = tvDetail.Name
	}
	if !guard.skip("orig_title", media.OrigTitle == "") {
		media.OrigTitle = tvDetail.OriginalName
	}
	if tvDetail.Overview != "" && !guard.skip("overview", media.Overview == "") {
		media.Overview = tvDetail.Overview
	}
	if !guard.skip("rating", media.Rating == 0) {
		media.Rating = tvDetail.VoteAverage
	}
	media.TMDbID = tmdbID

	if len(tvDetail.FirstAirDate) >= 4 && !guard.skip("year", media.Year == 0) {
		media.Year, _ = strconv.Atoi(tvDetail.FirstAirDate[:4])
	}
	if tvDetail.FirstAirDate != "" {
		media.Premiered = tvDetail.FirstAirDate
	}

	// 下载海报
	if tvDetail.PosterPath != "" && !guard.skip("poster", media.PosterPath == "") {
		localPath, dlErr := s.downloadPoster(media, tvDetail.PosterPath)
		if dlErr == nil {
			media.PosterPath = localPath
		}
	}
	if tvDetail.BackdropPath != "" && !guard.skip("backdrop", media.BackdropPath == "") {
		localPath, dlErr := s.downloadBackdrop(media, tvDetail.BackdropPath)
		if dlErr == nil {
			media.BackdropPath = localPath
		}
	}

	// 获取并保存演职人员（失败只记日志，不动已有数据；
	// 只补缺失档下已有演职记录时不再重新保存）
	if !(mode == ScrapeModeFillMissing && s.hasMediaCast(media.ID)) {
		s.loadAndSaveTMDbCredits(s.getTMDbTVCredits, func(c *TMDbCredits) { s.saveCreditsForMedia(media.ID, c) }, media.ID, media.Title, tmdbID)
	}

	return s.mediaRepo.Update(media)
}

// bestMatchResult 从搜索结果中选择最佳匹配（P1: 置信度排序替代简单取 results[0]）
// 综合考虑标题匹配度、年份匹配、数据完整性等因素
// matchScoreForResult 单个候选的匹配度打分：与 bestMatchResult 同一套信号。
// 抽成独立函数，供搜索响应展示复用；权重与 bestMatchResult 完全一致，
// 改动这里会同时影响自动选择与展示分数，二者永不分叉。
func matchScoreForResult(r TMDbMovie, searchTitle string, year int, index int) float64 {
	score := 0.0

	// 获取标题
	title := r.Title
	if title == "" {
		title = r.Name
	}
	origTitle := r.OriginalTitle
	if origTitle == "" {
		origTitle = r.OriginalName
	}

	searchLower := strings.ToLower(strings.TrimSpace(searchTitle))
	titleLower := strings.ToLower(strings.TrimSpace(title))
	origTitleLower := strings.ToLower(strings.TrimSpace(origTitle))

	// 标题完全匹配 → +50 分
	if titleLower == searchLower || origTitleLower == searchLower {
		score += 50
	} else if strings.Contains(titleLower, searchLower) || strings.Contains(origTitleLower, searchLower) {
		// 标题包含搜索词 → +30 分
		score += 30
	} else if strings.Contains(searchLower, titleLower) && len(titleLower) > 2 {
		// 搜索词包含标题 → +20 分
		score += 20
	}

	// 年份匹配 → +30 分（精确）或 +15 分（相差 1 年）
	// 年份冲突 → -100 分（差距 ≥ 2 年时硬性降权，避免热门同名条目串到所有年份）
	if year > 0 {
		dateStr := r.ReleaseDate
		if dateStr == "" {
			dateStr = r.FirstAirDate
		}
		if len(dateStr) >= 4 {
			resultYear, _ := strconv.Atoi(dateStr[:4])
			if resultYear == year {
				score += 30
			} else if resultYear > 0 && absInt(resultYear-year) == 1 {
				score += 15
			} else if resultYear > 0 && absInt(resultYear-year) >= 2 {
				// 年份明显不符：例如用户指定 1995，但候选条目是 2025
				// 必须重罚，避免"蜡笔小新"同名系列里全部命中最热门的 2025 新片
				score -= 100
			}
		}
	}

	// 数据完整性加分
	if r.PosterPath != "" {
		score += 5
	}
	if r.Overview != "" {
		score += 5
	}
	if r.VoteAverage > 0 {
		score += 5
	}

	// 排名权重（搜索结果本身有排序，前面的结果轻微加分）
	if index < 3 {
		score += float64(3-index) * 2
	}

	return score
}

func (s *MetadataService) bestMatchResult(results []TMDbMovie, searchTitle string, year int) TMDbMovie {
	if len(results) == 1 {
		return results[0]
	}

	type scored struct {
		index int
		score float64
	}

	var candidates []scored

	for i, r := range results {
		candidates = append(candidates, scored{i, matchScoreForResult(r, searchTitle, year, i)})
	}

	// 选择得分最高的
	bestIdx := 0
	bestScore := 0.0
	for _, c := range candidates {
		if c.score > bestScore {
			bestScore = c.score
			bestIdx = c.index
		}
	}

	s.logger.Debugf("搜索结果匹配排序: 搜索=%q year=%d, 最佳=#%d (%.1f分), 共%d个候选",
		searchTitle, year, bestIdx+1, bestScore, len(results))

	return results[bestIdx]
}

// searchTMDb 搜索TMDb
func (s *MetadataService) searchTMDb(mediaType, query string, year int) ([]TMDbMovie, error) {
	params := url.Values{}
	params.Set("api_key", s.cfg.Secrets.TMDbAPIKey)
	params.Set("query", query)
	params.Set("language", "zh-CN")
	params.Set("include_adult", "false")

	if year > 0 {
		if mediaType == "movie" {
			params.Set("year", strconv.Itoa(year))
		} else {
			params.Set("first_air_date_year", strconv.Itoa(year))
		}
	}

	apiURL := fmt.Sprintf("%s/3/search/%s?%s", s.getTMDbAPIBase(), mediaType, params.Encode())
	resp, err := s.tmdbGetWithRetry(apiURL)
	if err != nil {
		return nil, fmt.Errorf("TMDb搜索请求失败: %w", err)
	}
	defer resp.Body.Close()

	var result TMDbSearchResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("解析TMDb响应失败: %w", err)
	}

	return result.Results, nil
}

// getMovieDetail 获取电影详情
func (s *MetadataService) getMovieDetail(tmdbID int) (*TMDbMovieDetail, error) {
	apiURL := fmt.Sprintf("%s/3/movie/%d?api_key=%s&language=zh-CN&append_to_response=videos,release_dates",
		s.getTMDbAPIBase(), tmdbID, s.cfg.Secrets.TMDbAPIKey)

	resp, err := s.tmdbGetWithRetry(apiURL)
	if err != nil {
		return nil, fmt.Errorf("TMDb详情请求失败: %w", err)
	}
	defer resp.Body.Close()

	var detail TMDbMovieDetail
	if err := json.NewDecoder(resp.Body).Decode(&detail); err != nil {
		return nil, err
	}

	return &detail, nil
}

// getTVSeasonDetail 获取 TMDb TV 季详情（包含每集的标题、简介等）
// API: /3/tv/{tv_id}/season/{season_number}
func (s *MetadataService) getTVSeasonDetail(tvID int, seasonNum int) (*TMDbTVSeasonDetail, error) {
	apiURL := fmt.Sprintf("%s/3/tv/%d/season/%d?api_key=%s&language=zh-CN",
		s.getTMDbAPIBase(), tvID, seasonNum, s.cfg.Secrets.TMDbAPIKey)

	resp, err := s.tmdbGetWithRetry(apiURL)
	if err != nil {
		return nil, fmt.Errorf("TMDb 季详情请求失败: %w", err)
	}
	defer resp.Body.Close()

	var detail TMDbTVSeasonDetail
	if err := json.NewDecoder(resp.Body).Decode(&detail); err != nil {
		return nil, fmt.Errorf("解析 TMDb 季详情失败: %w", err)
	}

	return &detail, nil
}

// scrapeSeriesEpisodes 从 TMDb 获取逐集元数据（每集独立的标题和简介）
// 遍历系列中所有季，调用 /3/tv/{id}/season/{num} 获取每集数据，并更新到对应的 Media 记录
func (s *MetadataService) scrapeSeriesEpisodes(seriesID string, tmdbID int) {
	if tmdbID == 0 || s.cfg.Secrets.TMDbAPIKey == "" {
		return
	}

	episodes, err := s.mediaRepo.ListBySeriesID(seriesID)
	if err != nil || len(episodes) == 0 {
		return
	}

	// 收集所有需要刮削的季号（去重）
	seasonSet := make(map[int]bool)
	for _, ep := range episodes {
		sn := ep.SeasonNum
		if sn == 0 {
			sn = 1
		}
		seasonSet[sn] = true
	}

	// 按季构建 episode 查找索引：seasonNum -> episodeNum -> *Media
	epIndex := make(map[int]map[int]*model.Media)
	for i := range episodes {
		ep := &episodes[i]
		sn := ep.SeasonNum
		if sn == 0 {
			sn = 1
		}
		if epIndex[sn] == nil {
			epIndex[sn] = make(map[int]*model.Media)
		}
		epIndex[sn][ep.EpisodeNum] = ep
	}

	totalUpdated := 0

	for seasonNum := range seasonSet {
		seasonDetail, err := s.getTVSeasonDetail(tmdbID, seasonNum)
		if err != nil {
			s.logger.Debugf("获取 TMDb 季 %d 详情失败 (tmdb_id=%d): %v", seasonNum, tmdbID, err)
			continue
		}

		seasonEpMap := epIndex[seasonNum]
		if seasonEpMap == nil {
			continue
		}

		for _, tmdbEp := range seasonDetail.Episodes {
			localEp, ok := seasonEpMap[tmdbEp.EpisodeNumber]
			if !ok {
				continue
			}

			updated := false
			// 逐集刮削只填空字段；单集自身的字段锁定同样受尊重。
			epGuard := newScrapeGuard(ScrapeModeFillMissing, localEp.LockedFields)

			// 更新单集简介（核心功能：确保每集有独立简介）
			if tmdbEp.Overview != "" && localEp.Overview == "" && !epGuard.locked("overview") {
				localEp.Overview = tmdbEp.Overview
				updated = true
			}

			// 更新单集标题
			if tmdbEp.Name != "" && localEp.EpisodeTitle == "" {
				localEp.EpisodeTitle = tmdbEp.Name
				updated = true
			}

			// 更新单集评分（如果有独立评分且本地未设置）
			if tmdbEp.VoteAverage > 0 && localEp.Rating == 0 && !epGuard.locked("rating") {
				localEp.Rating = tmdbEp.VoteAverage
				updated = true
			}

			// 更新单集时长
			if tmdbEp.Runtime > 0 && localEp.Runtime == 0 {
				localEp.Runtime = tmdbEp.Runtime
				updated = true
			}

			// 下载每集独立截图（still）作为该集的封面
			if tmdbEp.StillPath != "" && localEp.PosterPath == "" && !epGuard.locked("poster") {
				stillURL := fmt.Sprintf("%s/t/p/w500%s", s.getTMDbImageBase(), tmdbEp.StillPath)
				ext := filepath.Ext(tmdbEp.StillPath)
				if ext == "" {
					ext = ".jpg"
				}
				cacheDir := filepath.Join(s.cfg.Cache.CacheDir, "images", localEp.ID)
				if err := os.MkdirAll(cacheDir, 0755); err == nil {
					localPath := filepath.Join(cacheDir, "poster"+ext)
					if err := s.downloadToFile(stillURL, localPath); err == nil {
						localEp.PosterPath = localPath
						updated = true
						s.logger.Debugf("下载剧集 S%02dE%02d 独立封面成功: %s", seasonNum, tmdbEp.EpisodeNumber, tmdbEp.StillPath)
					} else {
						s.logger.Debugf("下载剧集 S%02dE%02d 独立封面失败: %v", seasonNum, tmdbEp.EpisodeNumber, err)
					}
				}
			}

			if updated {
				if err := s.mediaRepo.Update(localEp); err != nil {
					s.logger.Debugf("更新剧集 S%02dE%02d 元数据失败: %v", seasonNum, tmdbEp.EpisodeNumber, err)
				} else {
					totalUpdated++
				}
			}
		}

		// 避免 TMDb API 速率限制（季间间隔 2-4 秒随机化）
		randomDelay(2000, 4000)
	}

	if totalUpdated > 0 {
		s.logger.Infof("TMDb 逐集刮削完成: 共更新 %d 集的独立元数据 (tmdb_id=%d)", totalUpdated, tmdbID)
	}
}

// ==================== 演职人员刮削 ====================

// getTMDbMovieCredits 获取电影演职人员
func (s *MetadataService) getTMDbMovieCredits(tmdbID int) (*TMDbCredits, error) {
	apiURL := fmt.Sprintf("%s/3/movie/%d/credits?api_key=%s&language=zh-CN",
		s.getTMDbAPIBase(), tmdbID, s.cfg.Secrets.TMDbAPIKey)

	resp, err := s.tmdbGetWithRetry(apiURL)
	if err != nil {
		return nil, fmt.Errorf("TMDb 电影演职人员请求失败: %w", err)
	}
	defer resp.Body.Close()

	var credits TMDbCredits
	if err := json.NewDecoder(resp.Body).Decode(&credits); err != nil {
		return nil, fmt.Errorf("解析 TMDb 演职人员失败: %w", err)
	}
	return &credits, nil
}

// getTMDbTVCredits 获取剧集演职人员
func (s *MetadataService) getTMDbTVCredits(tmdbID int) (*TMDbCredits, error) {
	apiURL := fmt.Sprintf("%s/3/tv/%d/credits?api_key=%s&language=zh-CN",
		s.getTMDbAPIBase(), tmdbID, s.cfg.Secrets.TMDbAPIKey)

	resp, err := s.tmdbGetWithRetry(apiURL)
	if err != nil {
		return nil, fmt.Errorf("TMDb 剧集演职人员请求失败: %w", err)
	}
	defer resp.Body.Close()

	var credits TMDbCredits
	if err := json.NewDecoder(resp.Body).Decode(&credits); err != nil {
		return nil, fmt.Errorf("解析 TMDb 演职人员失败: %w", err)
	}
	return &credits, nil
}

// loadAndSaveTMDbCredits 拉取 TMDb 演职并保存。拉取失败只记 warning，不动已有演职数据；
// 空结果由保存函数直接丢弃，同样不动已有数据。
func (s *MetadataService) loadAndSaveTMDbCredits(fetch func(int) (*TMDbCredits, error), save func(*TMDbCredits), ownerID, ownerTitle string, tmdbID int) {
	credits, err := fetch(tmdbID)
	if err != nil {
		s.logger.Warnf("获取 TMDb 演职人员失败，保留已有演职数据: id=%s title=%q tmdb_id=%d: %v", ownerID, ownerTitle, tmdbID, err)
		return
	}
	save(credits)
}

// saveCreditsForMedia 将 TMDb Credits 保存为 Media 的演职人员记录
func (s *MetadataService) saveCreditsForMedia(mediaID string, credits *TMDbCredits) {
	if s.personRepo == nil || s.mediaPersonRepo == nil || credits == nil {
		return
	}

	// 空结果不清空已有数据：TMDb 上该条目可能暂无演职信息。
	if len(credits.Cast) == 0 && len(credits.Crew) == 0 {
		s.logger.Debugf("TMDb 演职人员为空，保留已有数据: media_id=%s", mediaID)
		return
	}

	// 先清除旧的关联数据，避免重复
	s.mediaPersonRepo.DeleteByMediaID(mediaID)

	saved := 0

	// 保存导演（从 crew 中筛选 job=Director）
	for _, crew := range credits.Crew {
		if crew.Job != "Director" {
			continue
		}
		person, err := s.personRepo.FindOrCreate(crew.Name, crew.ID)
		if err != nil {
			continue
		}
		// 下载头像到本地
		s.downloadPersonProfile(person, crew.ProfilePath)
		mp := &model.MediaPerson{
			MediaID:   mediaID,
			PersonID:  person.ID,
			Role:      "director",
			SortOrder: saved,
		}
		if err := s.mediaPersonRepo.Create(mp); err == nil {
			saved++
		}
	}

	// 保存编剧（从 crew 中筛选 job=Writer 或 Screenplay）
	for _, crew := range credits.Crew {
		if crew.Job != "Writer" && crew.Job != "Screenplay" && crew.Job != "Novel" {
			continue
		}
		person, err := s.personRepo.FindOrCreate(crew.Name, crew.ID)
		if err != nil {
			continue
		}
		s.downloadPersonProfile(person, crew.ProfilePath)
		mp := &model.MediaPerson{
			MediaID:   mediaID,
			PersonID:  person.ID,
			Role:      "writer",
			SortOrder: saved,
		}
		if err := s.mediaPersonRepo.Create(mp); err == nil {
			saved++
		}
	}

	// 保存演员（最多 20 个）
	maxActors := 20
	for i, cast := range credits.Cast {
		if i >= maxActors {
			break
		}
		person, err := s.personRepo.FindOrCreate(cast.Name, cast.ID)
		if err != nil {
			continue
		}
		s.downloadPersonProfile(person, cast.ProfilePath)
		mp := &model.MediaPerson{
			MediaID:   mediaID,
			PersonID:  person.ID,
			Role:      "actor",
			Character: cast.Character,
			SortOrder: saved,
		}
		if err := s.mediaPersonRepo.Create(mp); err == nil {
			saved++
		}
	}

	if saved > 0 {
		s.logger.Debugf("已保存 %d 个演职人员 (media_id=%s)", saved, mediaID)
	}
}

// saveCreditsForSeries 将 TMDb Credits 保存为 Series 的演职人员记录
func (s *MetadataService) saveCreditsForSeries(seriesID string, credits *TMDbCredits) {
	if s.personRepo == nil || s.mediaPersonRepo == nil || credits == nil {
		return
	}

	// 空结果不清空已有数据：TMDb 上该条目可能暂无演职信息。
	if len(credits.Cast) == 0 && len(credits.Crew) == 0 {
		s.logger.Debugf("TMDb 演职人员为空，保留已有数据: series_id=%s", seriesID)
		return
	}

	// 先清除旧的关联数据，避免重复
	s.mediaPersonRepo.DeleteBySeriesID(seriesID)

	saved := 0

	// 保存导演 / 剧集创建者
	for _, crew := range credits.Crew {
		if crew.Job != "Director" && crew.Job != "Executive Producer" {
			continue
		}
		role := "director"
		if crew.Job == "Executive Producer" {
			role = "writer" // 剧集中 EP 近似于编剧/创作者
		}
		person, err := s.personRepo.FindOrCreate(crew.Name, crew.ID)
		if err != nil {
			continue
		}
		s.downloadPersonProfile(person, crew.ProfilePath)
		mp := &model.MediaPerson{
			SeriesID:  seriesID,
			PersonID:  person.ID,
			Role:      role,
			SortOrder: saved,
		}
		if err := s.mediaPersonRepo.Create(mp); err == nil {
			saved++
		}
	}

	// 保存演员（最多 20 个）
	maxActors := 20
	for i, cast := range credits.Cast {
		if i >= maxActors {
			break
		}
		person, err := s.personRepo.FindOrCreate(cast.Name, cast.ID)
		if err != nil {
			continue
		}
		s.downloadPersonProfile(person, cast.ProfilePath)
		mp := &model.MediaPerson{
			SeriesID:  seriesID,
			PersonID:  person.ID,
			Role:      "actor",
			Character: cast.Character,
			SortOrder: saved,
		}
		if err := s.mediaPersonRepo.Create(mp); err == nil {
			saved++
		}
	}

	if saved > 0 {
		s.logger.Infof("已保存 %d 个演职人员 (series_id=%s)", saved, seriesID)
	}
}

// ==================== 数据应用 ====================

// applySearchResult 将搜索结果应用到媒体
func (s *MetadataService) applySearchResult(media *model.Media, result *TMDbMovie, guard scrapeGuard) {
	title := result.Title
	if title == "" {
		title = result.Name
	}
	origTitle := result.OriginalTitle
	if origTitle == "" {
		origTitle = result.OriginalName
	}

	if title != "" && !guard.skip("title", media.Title == "") {
		media.Title = title
	}
	if !guard.skip("orig_title", media.OrigTitle == "") {
		media.OrigTitle = origTitle
	}
	if result.Overview != "" && !guard.skip("overview", media.Overview == "") {
		media.Overview = result.Overview
	}
	if !guard.skip("rating", media.Rating == 0) {
		media.Rating = result.VoteAverage
	}

	dateStr := result.ReleaseDate
	if dateStr == "" {
		dateStr = result.FirstAirDate
	}
	if len(dateStr) >= 4 && !guard.skip("year", media.Year == 0) {
		media.Year, _ = strconv.Atoi(dateStr[:4])
	}
	if result.ReleaseDate != "" {
		media.Premiered = result.ReleaseDate
	}

	// 类型映射
	if newGenres := s.mapGenreIDs(result.GenreIDs); !guard.skip("genres", media.Genres == "") {
		media.Genres = newGenres
	}
}

// applyMovieDetail 将电影详情应用到媒体
func (s *MetadataService) applyMovieDetail(media *model.Media, detail *TMDbMovieDetail, guard scrapeGuard) {
	// Replace the proposal only when the source actually supplied classifications.
	// Ratings are kept separately from parent approval and never grant access.
	if media.TMDbID != detail.ID {
		media.TMDbRatingData = ""
	}
	media.TMDbID = detail.ID
	// 只在源明确返回合集 ID 时记录证据；字段缺失/空响应不会清除既有关系。
	if detail.BelongsToCollection != nil && detail.BelongsToCollection.ID > 0 && s.collEvidence != nil {
		s.collEvidence(media.ID, detail.ID, detail.BelongsToCollection.ID, detail.BelongsToCollection.Name)
	}
	if detail.ReleaseDates != nil {
		raw, _ := json.Marshal(detail.ReleaseDates)
		media.TMDbRatingData = string(raw)
	}

	if detail.Title != "" && !guard.skip("title", media.Title == "") {
		media.Title = detail.Title
	}
	if !guard.skip("orig_title", media.OrigTitle == "") {
		media.OrigTitle = detail.OriginalTitle
	}
	if detail.Overview != "" && !guard.skip("overview", media.Overview == "") {
		media.Overview = detail.Overview
	}
	if !guard.skip("rating", media.Rating == 0) {
		media.Rating = detail.VoteAverage
	}
	if detail.Runtime > 0 {
		media.Runtime = detail.Runtime
	}

	if len(detail.ReleaseDate) >= 4 && !guard.skip("year", media.Year == 0) {
		media.Year, _ = strconv.Atoi(detail.ReleaseDate[:4])
	}
	if detail.ReleaseDate != "" {
		media.Premiered = detail.ReleaseDate
	}

	// 类型
	var genres []string
	for _, g := range detail.Genres {
		genres = append(genres, g.Name)
	}
	if len(genres) > 0 && !guard.skip("genres", media.Genres == "") {
		media.Genres = strings.Join(genres, ",")
	}

	// 提取预告片 YouTube 链接
	if detail.Videos != nil {
		for _, v := range detail.Videos.Results {
			if v.Site == "YouTube" && (v.Type == "Trailer" || v.Type == "Teaser") {
				media.TrailerURL = "https://www.youtube.com/watch?v=" + v.Key
				break
			}
		}
	}
}

// hasMediaCast 该媒体是否已有演职人员记录（仓储未初始化时按“没有”处理）。
func (s *MetadataService) hasMediaCast(mediaID string) bool {
	if s.mediaPersonRepo == nil {
		return false
	}
	return s.mediaPersonRepo.HasByMediaID(mediaID)
}

// hasSeriesCast 该剧集合集是否已有演职人员记录。
func (s *MetadataService) hasSeriesCast(seriesID string) bool {
	if s.mediaPersonRepo == nil {
		return false
	}
	return s.mediaPersonRepo.HasBySeriesID(seriesID)
}

// ==================== 图片下载 ====================

// downloadPoster 下载海报到本地
func (s *MetadataService) downloadPoster(media *model.Media, tmdbPath string) (string, error) {
	return s.downloadImage(media, tmdbPath, "poster", "w500")
}

// downloadBackdrop 下载背景图到本地
func (s *MetadataService) downloadBackdrop(media *model.Media, tmdbPath string) (string, error) {
	return s.downloadImage(media, tmdbPath, "backdrop", "w1280")
}

// downloadImage 下载TMDb图片到本地
func (s *MetadataService) downloadImage(media *model.Media, tmdbPath, imageType, size string) (string, error) {
	if tmdbPath == "" {
		return "", fmt.Errorf("图片路径为空")
	}

	imageURL := fmt.Sprintf("%s/t/p/%s%s", s.getTMDbImageBase(), size, tmdbPath)

	resp, err := s.tmdbGetWithRetry(imageURL)
	if err != nil {
		return "", fmt.Errorf("下载图片失败: %w", err)
	}
	defer resp.Body.Close()

	// 保存到媒体文件同目录
	mediaDir := filepath.Dir(media.FilePath)
	baseName := strings.TrimSuffix(filepath.Base(media.FilePath), filepath.Ext(media.FilePath))
	ext := filepath.Ext(tmdbPath)
	if ext == "" {
		ext = ".jpg"
	}

	localPath := filepath.Join(mediaDir, fmt.Sprintf("%s-%s%s", baseName, imageType, ext))

	file, err := os.Create(localPath)
	if err != nil {
		// 如果媒体目录不可写，保存到缓存目录
		cacheDir := filepath.Join(s.cfg.Cache.CacheDir, "images", media.ID)
		os.MkdirAll(cacheDir, 0755)
		localPath = filepath.Join(cacheDir, fmt.Sprintf("%s%s", imageType, ext))
		file, err = os.Create(localPath)
		if err != nil {
			return "", fmt.Errorf("创建图片文件失败: %w", err)
		}
	}
	defer file.Close()

	if _, err := io.Copy(file, resp.Body); err != nil {
		return "", fmt.Errorf("保存图片失败: %w", err)
	}

	s.logger.Debugf("已下载%s: %s", imageType, localPath)
	return localPath, nil
}

// ==================== 辅助方法 ====================

// parseTitle 从文件标题中提取搜索关键词和年份
// 新版本：先走统一的 ParseMovieFilename 对脏命名做清洗，再做原来的通用清理作为兜底。
func (s *MetadataService) parseTitle(title string) (string, int) {
	// 优先使用增强解析器。这里主动伪造一个 .mkv 扩展名，避免 ParseMovieFilename 误截断真实标题中带点号的内容。
	probe := title
	if !strings.ContainsAny(probe, ".") || filepath.Ext(probe) == "" {
		probe = probe + ".mkv"
	}
	if parsed := ParseMovieFilename(probe); parsed.Title != "" {
		return parsed.Title, parsed.Year
	}

	// 尝试提取年份，如 "The Matrix 1999" 或 "黑客帝国 (1999)"
	yearRegex := regexp.MustCompile(`[\s\.(]\s*((?:19|20)\d{2})\s*[\s\).]?`)
	matches := yearRegex.FindStringSubmatch(title)

	var year int
	cleanTitle := title

	if len(matches) >= 2 {
		year, _ = strconv.Atoi(matches[1])
		// 移除年份部分
		cleanTitle = yearRegex.ReplaceAllString(title, " ")
	}

	// 清理常见标记
	cleanPatterns := []string{
		`(?i)\b(BluRay|BDRip|HDRip|WEB-?DL|WEBRip|DVDRip|HDTV|HDCam)\b`,
		`(?i)\b(x264|x265|h\.?264|h\.?265|HEVC|AVC|AAC|DTS|AC3|FLAC)\b`,
		`(?i)\b(1080p|720p|480p|2160p|4K|UHD)\b`,
		`(?i)\b(REMUX|PROPER|REPACK|EXTENDED|UNRATED|DIRECTORS\.?CUT)\b`,
		`(?i)\[.*?\]`,
		`(?i)\(.*?\)`,
	}

	for _, pattern := range cleanPatterns {
		re := regexp.MustCompile(pattern)
		cleanTitle = re.ReplaceAllString(cleanTitle, " ")
	}

	// 清理多余空格
	cleanTitle = regexp.MustCompile(`\s+`).ReplaceAllString(cleanTitle, " ")
	cleanTitle = strings.TrimSpace(cleanTitle)

	return cleanTitle, year
}

// parseTitleWithAlt 与 parseTitle 行为一致，但额外返回英文别名（可能为空）。
// 典型场景：文件名为"《翼》-《Wings》-1927" 时 → title="翼", alt="Wings", year=1927。
// 当 TMDb 按中文搜索不到时，上层可回退用 alt 再搜一次。
func (s *MetadataService) parseTitleWithAlt(title string) (cleanTitle string, alt string, year int) {
	probe := title
	if filepath.Ext(probe) == "" {
		probe = probe + ".mkv"
	}
	parsed := ParseMovieFilename(probe)
	if parsed.Title != "" {
		return parsed.Title, parsed.TitleAlt, parsed.Year
	}
	// 兜底：走旧的 parseTitle
	t, y := s.parseTitle(title)
	return t, "", y
}

// SearchTMDb 公开的TMDb搜索方法（用于手动元数据匹配）
func (s *MetadataService) SearchTMDb(mediaType, query string, year int) ([]TMDbMovie, error) {
	if s.cfg.Secrets.TMDbAPIKey == "" {
		return nil, fmt.Errorf("TMDb API Key未配置")
	}
	results, err := s.searchTMDb(mediaType, query, year)
	if err != nil {
		return nil, err
	}
	// 给每个候选项带上与 bestMatchResult 同一套信号算出的匹配度，
	// 仅供手动匹配弹窗展示；自动选择仍走 bestMatchResult，不受影响。
	for i := range results {
		results[i].MatchScore = matchScoreForResult(results[i], query, year, i)
	}
	return results, nil
}

// searchTMDbWithAlt 带英文别名与无年份兜底的三段式搜索：
//  1. 用中文主标题 + year 搜
//  2. 0 命中且 year>0 时，去掉 year 再搜一次
//  3. 仍 0 命中且有英文别名时，用英文别名 + year / 无 year 再搜
//
// 适合文件名如"《翼》-《Wings》-1927" 这类中英并列但中文未收录 TMDb 的情况。
func (s *MetadataService) searchTMDbWithAlt(mediaType, title, alt string, year int) ([]TMDbMovie, error) {
	tryOnce := func(q string, y int) []TMDbMovie {
		if strings.TrimSpace(q) == "" {
			return nil
		}
		r, err := s.searchTMDb(mediaType, q, y)
		if err != nil {
			s.logger.Debugf("TMDb 搜索失败 (%s, %d): %v", q, y, err)
			return nil
		}
		return r
	}
	// 1) 主标题 + 年份
	if r := tryOnce(title, year); len(r) > 0 {
		return r, nil
	}
	// 2) 主标题无年份
	if year > 0 {
		if r := tryOnce(title, 0); len(r) > 0 {
			return r, nil
		}
	}
	// 3) 英文别名备搜
	if alt != "" && !strings.EqualFold(strings.TrimSpace(alt), strings.TrimSpace(title)) {
		if r := tryOnce(alt, year); len(r) > 0 {
			s.logger.Debugf("TMDb 通过英文别名命中: alt=%q year=%d", alt, year)
			return r, nil
		}
		if year > 0 {
			if r := tryOnce(alt, 0); len(r) > 0 {
				s.logger.Debugf("TMDb 通过英文别名命中(无年份): alt=%q", alt)
				return r, nil
			}
		}
	}
	return nil, nil
}

// TMDbImage TMDb 图片信息
type TMDbImage struct {
	FilePath    string  `json:"file_path"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	AspectRatio float64 `json:"aspect_ratio"`
	VoteAverage float64 `json:"vote_average"`
	VoteCount   int     `json:"vote_count"`
	Language    string  `json:"iso_639_1"`
}

// TMDbImagesResult TMDb 图片搜索结果
type TMDbImagesResult struct {
	Posters   []TMDbImage `json:"posters"`
	Backdrops []TMDbImage `json:"backdrops"`
}

// SearchTMDbImages 获取TMDb条目的所有可用图片（海报+背景图）
func (s *MetadataService) SearchTMDbImages(mediaType string, tmdbID int) (*TMDbImagesResult, error) {
	if s.cfg.Secrets.TMDbAPIKey == "" {
		return nil, fmt.Errorf("TMDb API Key 未配置")
	}

	apiURL := fmt.Sprintf("%s/3/%s/%d/images?api_key=%s&include_image_language=zh,en,null",
		s.getTMDbAPIBase(), mediaType, tmdbID, s.cfg.Secrets.TMDbAPIKey)

	resp, err := s.tmdbGetWithRetry(apiURL)
	if err != nil {
		return nil, fmt.Errorf("TMDb 图片查询失败: %w", err)
	}
	defer resp.Body.Close()

	var result TMDbImagesResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("解析 TMDb 图片响应失败: %w", err)
	}

	return &result, nil
}

// DownloadTMDbImageForMedia 从TMDb下载指定图片并保存到本地，更新Media的图片路径
func (s *MetadataService) DownloadTMDbImageForMedia(mediaID string, tmdbPath string, imageType string) (string, error) {
	media, err := s.mediaRepo.FindByID(mediaID)
	if err != nil {
		return "", ErrMediaNotFound
	}

	size := "w500"
	if imageType == "backdrop" {
		size = "w1280"
	}

	localPath, err := s.downloadImage(media, tmdbPath, imageType, size)
	if err != nil {
		return "", err
	}

	if imageType == "poster" {
		media.PosterPath = localPath
	} else {
		media.BackdropPath = localPath
	}

	if err := s.mediaRepo.Update(media); err != nil {
		return "", fmt.Errorf("更新媒体数据失败: %w", err)
	}

	return localPath, nil
}

// DownloadTMDbImageForSeries 从TMDb下载指定图片并保存到本地，更新Series的图片路径
func (s *MetadataService) DownloadTMDbImageForSeries(seriesID string, tmdbPath string, imageType string) (string, error) {
	series, err := s.seriesRepo.FindByID(seriesID)
	if err != nil {
		return "", fmt.Errorf("剧集合集不存在")
	}

	size := "w500"
	if imageType == "backdrop" {
		size = "w1280"
	}

	imageURL := fmt.Sprintf("%s/t/p/%s%s", s.getTMDbImageBase(), size, tmdbPath)
	ext := filepath.Ext(tmdbPath)
	if ext == "" {
		ext = ".jpg"
	}

	cacheDir := filepath.Join(s.cfg.Cache.CacheDir, "images", "series", series.ID)
	os.MkdirAll(cacheDir, 0755)
	localPath := filepath.Join(cacheDir, imageType+ext)

	if err := s.downloadToFile(imageURL, localPath); err != nil {
		return "", fmt.Errorf("下载图片失败: %w", err)
	}

	if imageType == "poster" {
		series.PosterPath = localPath
	} else {
		series.BackdropPath = localPath
	}

	if err := s.seriesRepo.Update(series); err != nil {
		return "", fmt.Errorf("更新剧集数据失败: %w", err)
	}
	s.clearDuplicatedSeriesArtworkFromEpisodes(seriesID, series)

	return localPath, nil
}

// SaveUploadedImageForMedia 保存上传的图片文件到本地，更新Media的图片路径
func (s *MetadataService) SaveUploadedImageForMedia(mediaID string, imageData []byte, ext string, imageType string) (string, error) {
	media, err := s.mediaRepo.FindByID(mediaID)
	if err != nil {
		return "", ErrMediaNotFound
	}

	// 先尝试保存到媒体文件同目录
	mediaDir := filepath.Dir(media.FilePath)
	baseName := strings.TrimSuffix(filepath.Base(media.FilePath), filepath.Ext(media.FilePath))
	localPath := filepath.Join(mediaDir, fmt.Sprintf("%s-%s%s", baseName, imageType, ext))

	if err := os.WriteFile(localPath, imageData, 0644); err != nil {
		// 回退到缓存目录
		cacheDir := filepath.Join(s.cfg.Cache.CacheDir, "images", media.ID)
		os.MkdirAll(cacheDir, 0755)
		localPath = filepath.Join(cacheDir, imageType+ext)
		if err := os.WriteFile(localPath, imageData, 0644); err != nil {
			return "", fmt.Errorf("保存图片文件失败: %w", err)
		}
	}

	if imageType == "poster" {
		media.PosterPath = localPath
	} else {
		media.BackdropPath = localPath
	}

	if err := s.mediaRepo.Update(media); err != nil {
		return "", fmt.Errorf("更新媒体数据失败: %w", err)
	}

	return localPath, nil
}

// SaveUploadedImageForSeries 保存上传的图片文件到本地，更新Series的图片路径
func (s *MetadataService) SaveUploadedImageForSeries(seriesID string, imageData []byte, ext string, imageType string) (string, error) {
	series, err := s.seriesRepo.FindByID(seriesID)
	if err != nil {
		return "", fmt.Errorf("剧集合集不存在")
	}

	cacheDir := filepath.Join(s.cfg.Cache.CacheDir, "images", "series", series.ID)
	os.MkdirAll(cacheDir, 0755)
	localPath := filepath.Join(cacheDir, imageType+ext)

	if err := os.WriteFile(localPath, imageData, 0644); err != nil {
		return "", fmt.Errorf("保存图片文件失败: %w", err)
	}

	if imageType == "poster" {
		series.PosterPath = localPath
	} else {
		series.BackdropPath = localPath
	}

	if err := s.seriesRepo.Update(series); err != nil {
		return "", fmt.Errorf("更新剧集数据失败: %w", err)
	}
	s.clearDuplicatedSeriesArtworkFromEpisodes(seriesID, series)

	return localPath, nil
}

// DownloadURLImageForMedia 从URL下载图片并保存到本地，更新Media的图片路径
func (s *MetadataService) DownloadURLImageForMedia(mediaID string, imageURL string, imageType string) (string, error) {
	// 先验证媒体是否存在
	if _, err := s.mediaRepo.FindByID(mediaID); err != nil {
		return "", ErrMediaNotFound
	}

	resp, err := s.client.Get(imageURL)
	if err != nil {
		return "", fmt.Errorf("下载图片失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载图片失败，HTTP状态码: %d", resp.StatusCode)
	}

	imageData, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("读取图片数据失败: %w", err)
	}

	// 检查大小限制（10MB）
	if len(imageData) > 10*1024*1024 {
		return "", fmt.Errorf("图片文件过大，最大支持10MB")
	}

	// 根据 Content-Type 确定扩展名
	ext := ".jpg"
	ct := resp.Header.Get("Content-Type")
	switch {
	case strings.Contains(ct, "png"):
		ext = ".png"
	case strings.Contains(ct, "webp"):
		ext = ".webp"
	case strings.Contains(ct, "gif"):
		ext = ".gif"
	}

	return s.SaveUploadedImageForMedia(mediaID, imageData, ext, imageType)
}

// DownloadURLImageForSeries 从URL下载图片并保存到本地，更新Series的图片路径
func (s *MetadataService) DownloadURLImageForSeries(seriesID string, imageURL string, imageType string) (string, error) {
	resp, err := s.client.Get(imageURL)
	if err != nil {
		return "", fmt.Errorf("下载图片失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载图片失败，HTTP状态码: %d", resp.StatusCode)
	}

	imageData, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("读取图片数据失败: %w", err)
	}

	if len(imageData) > 10*1024*1024 {
		return "", fmt.Errorf("图片文件过大，最大支持10MB")
	}

	ext := ".jpg"
	ct := resp.Header.Get("Content-Type")
	switch {
	case strings.Contains(ct, "png"):
		ext = ".png"
	case strings.Contains(ct, "webp"):
		ext = ".webp"
	case strings.Contains(ct, "gif"):
		ext = ".gif"
	}

	return s.SaveUploadedImageForSeries(seriesID, imageData, ext, imageType)
}

// refreshSeriesRating keeps third-party ratings separate from family approval.
func (s *MetadataService) refreshSeriesRating(series *model.Series, previousID int) {
	if series.TMDbID != previousID {
		series.TMDbRatingData = ""
	}
	if series.TMDbID <= 0 || s.cfg == nil || s.cfg.Secrets.TMDbAPIKey == "" {
		return
	}
	endpoint := fmt.Sprintf("%s/3/tv/%d/content_ratings?api_key=%s", s.getTMDbAPIBase(), series.TMDbID, s.cfg.Secrets.TMDbAPIKey)
	resp, err := s.tmdbGetWithRetry(endpoint)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	var data struct {
		Results []struct {
			Country string `json:"iso_3166_1"`
			Rating  string `json:"rating"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return
	}
	raw, err := json.Marshal(data)
	if err == nil {
		series.TMDbRatingData = string(raw)
	}
}

// ScrapeSeries 为剧集合集刮削元数据（以合集名称搜索，并将元数据同步到合集和各集）
// ScrapeSeries 刮削剧集合集元数据（默认全部替换档，保留既有调用方行为）。
func (s *MetadataService) ScrapeSeries(seriesID string) error {
	return s.ScrapeSeriesWithMode(seriesID, ScrapeModeReplace)
}

// ScrapeSeriesWithMode 按指定档位刮削剧集合集元数据。
func (s *MetadataService) ScrapeSeriesWithMode(seriesID string, mode ScrapeMode) error {
	if s.seriesRepo == nil {
		return fmt.Errorf("剧集仓储未初始化")
	}

	series, err := s.seriesRepo.FindByID(seriesID)
	if err != nil {
		return fmt.Errorf("剧集合集不存在: %s", seriesID)
	}

	previousTMDbID := series.TMDbID

	s.logger.Infof("开始刮削剧集合集元数据: %s", series.Title)

	// [C 方案] 先做一次统一清洗：去【xxx压制】、去[站点]、剥离季号、去编码噪声
	// 这样"报春鸟【傲仔压制】"能用"报春鸟"去搜，命中率大幅提升
	cleanedForSearch := NormalizeSeriesTitle(series.Title)
	if cleanedForSearch == "" {
		cleanedForSearch = series.Title
	}

	// 从标题中提取搜索关键词和年份
	searchTitle, year := s.parseTitle(cleanedForSearch)
	if searchTitle == "" {
		searchTitle = cleanedForSearch
	}

	// 如果已配置 ProviderChain，使用新的多数据源调度链
	if s.providerChain != nil {
		err := s.providerChain.ScrapeSeries(series, searchTitle, year, mode)
		if err != nil {
			s.logger.Debugf("多数据源调度链剧集刮削失败: %s - %v", series.Title, err)
			// 不直接返回错误，继续尝试保存已有数据
		}

		// [C 方案] 根据实际元数据结果记录刷削状态
		now := time.Now()
		series.LastScrapeAt = &now
		series.ScrapeStatus = evaluateSeriesScrapeStatus(series, err)

		s.refreshSeriesRating(series, previousTMDbID)

		// 保存合集元数据
		if saveErr := s.seriesRepo.Update(series); saveErr != nil {
			return fmt.Errorf("更新剧集合集失败: %w", saveErr)
		}

		// 获取并保存演职人员（失败只记日志，不动已有数据；
		// 只补缺失档下已有演职记录时不再重新保存）
		if series.TMDbID > 0 && s.cfg.Secrets.TMDbAPIKey != "" && !(mode == ScrapeModeFillMissing && s.hasSeriesCast(seriesID)) {
			s.loadAndSaveTMDbCredits(s.getTMDbTVCredits, func(c *TMDbCredits) { s.saveCreditsForSeries(seriesID, c) }, seriesID, series.Title, series.TMDbID)
		}

		// 将合集元数据同步到各集
		s.syncSeriesToEpisodes(seriesID, series)

		s.logger.Infof("剧集合集元数据刮削完成 (多数据源): %s", series.Title)
		return err
	}

	// === 兼容旧版逻辑（未配置 ProviderChain 时的 Fallback） ===

	// 第一步：TMDb 搜索 TV 类型
	var tmdbResult *TMDbMovie
	if s.cfg.Secrets.TMDbAPIKey != "" {
		results, err := s.searchTMDb("tv", searchTitle, year)
		if err == nil && len(results) > 0 {
			tmdbResult = &results[0]
		} else if year > 0 {
			results, err = s.searchTMDb("tv", searchTitle, 0)
			if err == nil && len(results) > 0 {
				tmdbResult = &results[0]
			}
		}
	}

	// 应用TMDb结果到合集
	if tmdbResult != nil {
		seriesGuard := newScrapeGuard(mode, series.LockedFields)
		series.TMDbID = tmdbResult.ID // 保存 TMDb ID，用于后续逐集刮削
		origTitle := tmdbResult.OriginalName
		if origTitle == "" {
			origTitle = tmdbResult.OriginalTitle
		}

		if !seriesGuard.skip("orig_title", series.OrigTitle == "") {
			series.OrigTitle = origTitle
		}
		if tmdbResult.Overview != "" && !seriesGuard.skip("overview", series.Overview == "") {
			series.Overview = tmdbResult.Overview
		}
		if !seriesGuard.skip("rating", series.Rating == 0) {
			series.Rating = tmdbResult.VoteAverage
		}

		dateStr := tmdbResult.FirstAirDate
		if dateStr == "" {
			dateStr = tmdbResult.ReleaseDate
		}
		if len(dateStr) >= 4 && !seriesGuard.skip("year", series.Year == 0) {
			series.Year, _ = strconv.Atoi(dateStr[:4])
		}

		if newGenres := s.mapGenreIDs(tmdbResult.GenreIDs); !seriesGuard.skip("genres", series.Genres == "") {
			series.Genres = newGenres
		}

		// 下载海报
		if tmdbResult.PosterPath != "" && !seriesGuard.skip("poster", series.PosterPath == "") {
			imageURL := fmt.Sprintf("%s/t/p/w500%s", s.getTMDbImageBase(), tmdbResult.PosterPath)
			ext := filepath.Ext(tmdbResult.PosterPath)
			if ext == "" {
				ext = ".jpg"
			}
			cacheDir := filepath.Join(s.cfg.Cache.CacheDir, "images", "series", series.ID)
			os.MkdirAll(cacheDir, 0755)
			localPath := filepath.Join(cacheDir, "poster"+ext)
			if err := s.downloadToFile(imageURL, localPath); err == nil {
				series.PosterPath = localPath
			}
		}

		// 下载背景图
		if tmdbResult.BackdropPath != "" && !seriesGuard.skip("backdrop", series.BackdropPath == "") {
			imageURL := fmt.Sprintf("%s/t/p/w1280%s", s.getTMDbImageBase(), tmdbResult.BackdropPath)
			ext := filepath.Ext(tmdbResult.BackdropPath)
			if ext == "" {
				ext = ".jpg"
			}
			cacheDir := filepath.Join(s.cfg.Cache.CacheDir, "images", "series", series.ID)
			os.MkdirAll(cacheDir, 0755)
			localPath := filepath.Join(cacheDir, "backdrop"+ext)
			if err := s.downloadToFile(imageURL, localPath); err == nil {
				series.BackdropPath = localPath
			}
		}
	}

	// 第二步：豆瓣补充（如果TMDb信息不完整）
	// 注意：不能调用 douban.ScrapeMedia()，因为它最后会调用 mediaRepo.Update()
	// 把 tempMedia 写入 Media 表，导致 Series 数据被重复创建为独立的 movie 记录
	// 补充源只填空字段；被锁定的字段即使为空也不填。
	supplementGuard := newScrapeGuard(ScrapeModeFillMissing, series.LockedFields)
	if series.Overview == "" || series.PosterPath == "" || series.Rating == 0 {
		s.logger.Debugf("尝试豆瓣补充剧集元数据: %s", series.Title)
		// 直接调用豆瓣搜索，只在内存中应用结果，不写入 Media 表
		tempMedia := &model.Media{
			Title:    series.Title,
			FilePath: series.FolderPath + "/placeholder",
		}
		s.douban.ApplyDoubanData(tempMedia, searchTitle, year)
		if series.Overview == "" && tempMedia.Overview != "" && !supplementGuard.locked("overview") {
			series.Overview = tempMedia.Overview
		}
		if series.Rating == 0 && tempMedia.Rating > 0 && !supplementGuard.locked("rating") {
			series.Rating = tempMedia.Rating
		}
		if series.Year == 0 && tempMedia.Year > 0 && !supplementGuard.locked("year") {
			series.Year = tempMedia.Year
		}
		if series.Genres == "" && tempMedia.Genres != "" && !supplementGuard.locked("genres") {
			series.Genres = tempMedia.Genres
		}
		if series.PosterPath == "" && tempMedia.PosterPath != "" && !supplementGuard.locked("poster") {
			series.PosterPath = tempMedia.PosterPath
		}
	}

	// 第三步：Bangumi 补充（如果仍不完整）
	if (series.Overview == "" || series.PosterPath == "" || series.Rating == 0) && s.bangumi.IsEnabled() {
		s.logger.Debugf("尝试 Bangumi 补充剧集元数据: %s", series.Title)
		tempMedia := &model.Media{
			Title:    series.Title,
			FilePath: series.FolderPath + "/placeholder",
		}
		s.bangumi.ApplyBangumiData(tempMedia, searchTitle, year)
		if series.Overview == "" && tempMedia.Overview != "" && !supplementGuard.locked("overview") {
			series.Overview = tempMedia.Overview
		}
		if series.Rating == 0 && tempMedia.Rating > 0 && !supplementGuard.locked("rating") {
			series.Rating = tempMedia.Rating
		}
		if series.Year == 0 && tempMedia.Year > 0 && !supplementGuard.locked("year") {
			series.Year = tempMedia.Year
		}
		if series.Genres == "" && tempMedia.Genres != "" && !supplementGuard.locked("genres") {
			series.Genres = tempMedia.Genres
		}
		if series.OrigTitle == "" && tempMedia.OrigTitle != "" && !supplementGuard.locked("orig_title") {
			series.OrigTitle = tempMedia.OrigTitle
		}
		if series.Country == "" && tempMedia.Country != "" {
			series.Country = tempMedia.Country
		}
		if series.Language == "" && tempMedia.Language != "" {
			series.Language = tempMedia.Language
		}
		if series.Studio == "" && tempMedia.Studio != "" {
			series.Studio = tempMedia.Studio
		}
		if series.PosterPath == "" && tempMedia.PosterPath != "" && !supplementGuard.locked("poster") {
			series.PosterPath = tempMedia.PosterPath
		}
	}

	// [C 方案] 根据实际元数据结果记录刷削状态
	now := time.Now()
	series.LastScrapeAt = &now
	series.ScrapeStatus = evaluateSeriesScrapeStatus(series, nil)

	s.refreshSeriesRating(series, previousTMDbID)

	// 保存合集元数据
	if err := s.seriesRepo.Update(series); err != nil {
		return fmt.Errorf("更新剧集合集失败: %w", err)
	}

	// 获取并保存演职人员（失败只记日志，不动已有数据；
	// 只补缺失档下已有演职记录时不再重新保存）
	if series.TMDbID > 0 && s.cfg.Secrets.TMDbAPIKey != "" && !(mode == ScrapeModeFillMissing && s.hasSeriesCast(seriesID)) {
		s.loadAndSaveTMDbCredits(s.getTMDbTVCredits, func(c *TMDbCredits) { s.saveCreditsForSeries(seriesID, c) }, seriesID, series.Title, series.TMDbID)
	}

	// 第三步：将合集元数据同步到各集（海报、评分、类型等）
	s.syncSeriesToEpisodes(seriesID, series)

	s.logger.Infof("剧集合集元数据刮削完成: %s", series.Title)
	return nil
}

// evaluateSeriesScrapeStatus 根据 Series 实际放到的字段和刷削错误，判断刷削状态。
// 返回值：scraped (完整)、partial (部分字段缺失)、failed (都没拿到)
//
// 判断标准：
//   - 完整：Overview + PosterPath 都在
//   - 部分：有其中一个，或者有 Year/Rating/Genres 中的任一个
//   - 失败：一无所获 或 有显式 err
func evaluateSeriesScrapeStatus(series *model.Series, scrapeErr error) string {
	hasOverview := strings.TrimSpace(series.Overview) != ""
	hasPoster := strings.TrimSpace(series.PosterPath) != ""
	hasYear := series.Year > 0
	hasRating := series.Rating > 0
	hasGenres := strings.TrimSpace(series.Genres) != ""
	hasAnyID := series.TMDbID > 0 || series.DoubanID != "" || series.BangumiID > 0 || series.IMDbID != ""

	if hasOverview && hasPoster {
		return "scraped"
	}
	if hasOverview || hasPoster || hasAnyID || hasYear || hasRating || hasGenres {
		return "partial"
	}
	if scrapeErr != nil {
		return "failed"
	}
	return "failed"
}

func sameArtworkPath(a, b string) bool {
	a = strings.TrimSpace(a)
	b = strings.TrimSpace(b)
	if a == "" || b == "" {
		return false
	}
	if strings.Contains(a, "://") || strings.Contains(b, "://") {
		return strings.EqualFold(a, b)
	}
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func isSeriesCacheArtworkPath(p, seriesID string) bool {
	p = strings.TrimSpace(p)
	seriesID = strings.TrimSpace(seriesID)
	if p == "" || seriesID == "" {
		return false
	}
	normalized := strings.ToLower(filepath.ToSlash(filepath.Clean(p)))
	needle := "/images/series/" + strings.ToLower(seriesID) + "/"
	return strings.Contains(normalized, needle)
}

func (s *MetadataService) clearDuplicatedSeriesArtworkFromEpisodes(seriesID string, series *model.Series) {
	if s.mediaRepo == nil || series == nil {
		return
	}
	episodes, err := s.mediaRepo.ListBySeriesID(seriesID)
	if err != nil || len(episodes) == 0 {
		return
	}

	cleared := 0
	for i := range episodes {
		ep := &episodes[i]
		fields := make(map[string]any)
		if sameArtworkPath(ep.PosterPath, series.PosterPath) || isSeriesCacheArtworkPath(ep.PosterPath, seriesID) {
			fields["poster_path"] = ""
			ep.PosterPath = ""
		}
		if sameArtworkPath(ep.BackdropPath, series.BackdropPath) || isSeriesCacheArtworkPath(ep.BackdropPath, seriesID) {
			fields["backdrop_path"] = ""
			ep.BackdropPath = ""
		}
		if len(fields) == 0 {
			continue
		}
		if err := s.mediaRepo.UpdateFields(ep.ID, fields); err == nil {
			cleared++
		}
	}
	if cleared > 0 {
		s.logger.Infof("已清理 %d 集误同步的合集图片 (series_id=%s)", cleared, seriesID)
	}
}

// syncSeriesToEpisodes 将合集元数据同步到各集（评分、类型等）
// 先清理误写入单集的合集图片，再尝试 TMDb 逐集刮削获取每集独立简介/标题/截图。
func (s *MetadataService) syncSeriesToEpisodes(seriesID string, series *model.Series) {
	// 第一步：清理历史误同步的合集海报/背景图，避免每一集显示同一张合集图片，且避免阻塞逐集 still 下载。
	s.clearDuplicatedSeriesArtworkFromEpisodes(seriesID, series)

	// 第二步：尝试 TMDb 逐集刮削（获取每集独立的简介、标题和 still 截图）
	if series.TMDbID > 0 {
		s.scrapeSeriesEpisodes(seriesID, series.TMDbID)
	}

	// 第三步：用合集元数据补充仍然为空的非图片字段（图片必须保持单集独立，不再回填合集海报）
	episodes, _ := s.mediaRepo.ListBySeriesID(seriesID)
	for _, ep := range episodes {
		updated := false
		// 各集自身的字段锁定同样受尊重：锁定的字段不被合集数据覆盖。
		epGuard := newScrapeGuard(ScrapeModeFillMissing, ep.LockedFields)
		// 仅当逐集刮削未获取到简介时，才用合集简介补充
		if ep.Overview == "" && series.Overview != "" && !epGuard.locked("overview") {
			ep.Overview = series.Overview
			updated = true
		}
		if ep.Rating == 0 && series.Rating > 0 && !epGuard.locked("rating") {
			ep.Rating = series.Rating
			updated = true
		}
		if ep.Genres == "" && series.Genres != "" && !epGuard.locked("genres") {
			ep.Genres = series.Genres
			updated = true
		}
		if ep.Year == 0 && series.Year > 0 && !epGuard.locked("year") {
			ep.Year = series.Year
			updated = true
		}
		if ep.OrigTitle == "" && series.OrigTitle != "" && !epGuard.locked("orig_title") {
			ep.OrigTitle = series.OrigTitle
			updated = true
		}
		if updated {
			s.mediaRepo.Update(&ep)
		}
	}

	// 第四步：评估并回写每个 episode 的 scrape_status / last_scrape_at
	// 统一口径（与 evaluateSeriesScrapeStatus / executeScrapeFile 保持一致）：
	//   - Overview 与 PosterPath 都齐 → scraped
	//   - 至少有一项核心信号（Overview/PosterPath/Year/Rating/Genres/任一外部 ID）→ partial
	//   - 一无所获 → 不动（保持 pending，避免误标 failed）
	// 注意：手动锁定（manual）不做覆盖，避免覆盖用户人工设置
	statusUpdated := 0
	if refreshed, ferr := s.mediaRepo.ListBySeriesID(seriesID); ferr == nil {
		now := time.Now()
		for i := range refreshed {
			ep := &refreshed[i]
			if ep.ScrapeStatus == "manual" {
				continue
			}
			newStatus := evaluateMediaScrapeStatus(ep)
			if newStatus == "" {
				continue
			}
			// 状态没变化时也刷一下 last_scrape_at，方便统计
			fields := map[string]any{
				"scrape_status":  newStatus,
				"last_scrape_at": now,
			}
			if err := s.mediaRepo.UpdateFields(ep.ID, fields); err == nil {
				statusUpdated++
			}
		}
	}
	s.logger.Debugf("已同步合集元数据到 %d 集，刮削状态回写 %d 集", len(episodes), statusUpdated)
}

// evaluateMediaScrapeStatus 根据 Media 当前已落地的字段，判定其刮削状态。
// 与 evaluateSeriesScrapeStatus 同一口径，但作用于单条 Media（包括 episode 与 movie）。
//
//   - scraped : Overview 与 PosterPath 都已落地（核心元数据齐全）
//   - partial : 至少有一项核心信号（Overview / PosterPath / Year / Rating / Genres / 任一外部 ID）
//   - ""      : 一无所获时返回空串，调用方自行决定保留原状态（避免覆盖 pending 为 failed）
func evaluateMediaScrapeStatus(m *model.Media) string {
	if m == nil {
		return ""
	}
	hasOverview := strings.TrimSpace(m.Overview) != ""
	hasPoster := strings.TrimSpace(m.PosterPath) != ""
	hasYear := m.Year > 0
	hasRating := m.Rating > 0
	hasGenres := strings.TrimSpace(m.Genres) != ""
	hasAnyID := m.TMDbID > 0 || m.DoubanID != "" || m.BangumiID > 0 || m.IMDbID != ""

	if hasOverview && hasPoster {
		return "scraped"
	}
	if hasOverview || hasPoster || hasAnyID || hasYear || hasRating || hasGenres {
		return "partial"
	}
	return ""
}

// ScrapeAllSeries 为媒体库下所有剧集合集刮削元数据
func (s *MetadataService) ScrapeAllSeries(libraryID string) (int, int) {
	if s.seriesRepo == nil {
		return 0, 0
	}

	seriesList, err := s.seriesRepo.ListByLibraryID(libraryID)
	if err != nil {
		s.logger.Errorf("获取剧集列表失败: %v", err)
		return 0, 0
	}

	// 过滤出需要刮削的剧集（跳过已成功刮削的）
	var needScrape []model.Series
	for _, s := range seriesList {
		// 已有完整元数据的剧集跳过（Overview 和 PosterPath 都不为空）
		if s.Overview != "" && s.PosterPath != "" {
			continue
		}
		needScrape = append(needScrape, s)
	}

	if len(needScrape) == 0 {
		return 0, 0
	}

	success, failed := 0, 0
	for _, series := range needScrape {
		if err := s.ScrapeSeries(series.ID); err != nil {
			s.logger.Debugf("剧集刮削失败: %s - %v", series.Title, err)
			failed++
		} else {
			success++
		}

		// 限速保护（剧集间隔 3-6 秒随机化）
		randomDelay(3000, 6000)
	}

	return success, failed
}

// downloadToFile 下载文件到指定路径（带重试）
func (s *MetadataService) downloadToFile(url, filePath string) error {
	resp, err := s.tmdbGetWithRetry(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	file, err := os.Create(filePath)
	if err != nil {
		return err
	}
	defer file.Close()

	_, err = io.Copy(file, resp.Body)
	return err
}

// downloadPersonProfile 下载演员头像到本地缓存，并更新 ProfileURL 为本地路径。
// 仅在 person.ProfileURL 为空（首次刮削）且有 TMDb profile_path 时执行。
func (s *MetadataService) downloadPersonProfile(person *model.Person, tmdbProfilePath string) {
	if person.ProfileURL != "" || tmdbProfilePath == "" {
		return
	}
	imageURL := fmt.Sprintf("%s/t/p/w185%s", s.getTMDbImageBase(), tmdbProfilePath)
	cacheDir := filepath.Join(s.cfg.Cache.CacheDir, "images", "persons", person.ID)
	localPath := filepath.Join(cacheDir, "profile.jpg")
	if err := mkdirAndDownload(s, imageURL, cacheDir, localPath); err == nil {
		person.ProfileURL = localPath
		s.personRepo.Update(person)
	}
}

// UnmatchMedia 解除媒体的元数据匹配，清除刮削获取的所有信息
func (s *MetadataService) UnmatchMedia(mediaID string) error {
	media, err := s.mediaRepo.FindByID(mediaID)
	if err != nil {
		return ErrMediaNotFound
	}

	// 清除所有从 TMDb/豆瓣获取的元数据（保留文件扫描的原始信息）
	media.TMDbID = 0
	media.TMDbRatingData = ""
	media.IMDbID = ""
	media.DoubanID = ""
	media.Overview = ""
	media.PosterPath = ""
	media.BackdropPath = ""
	media.Rating = 0
	media.Runtime = 0
	media.Genres = ""
	media.OrigTitle = ""
	media.Country = ""
	media.Language = ""
	media.Tagline = ""
	media.Studio = ""
	media.TrailerURL = ""

	s.logger.Infof("已解除媒体元数据匹配: %s (%s)", media.Title, mediaID)
	return s.mediaRepo.Update(media)
}

// UnmatchSeries 解除剧集合集的元数据匹配，清除刮削获取的所有信息
func (s *MetadataService) UnmatchSeries(seriesID string) error {
	series, err := s.seriesRepo.FindByID(seriesID)
	if err != nil {
		return fmt.Errorf("剧集合集不存在")
	}

	series.TMDbID = 0
	series.TMDbRatingData = ""
	series.IMDbID = ""
	series.DoubanID = ""
	series.Overview = ""
	series.PosterPath = ""
	series.BackdropPath = ""
	series.Rating = 0
	series.Genres = ""
	series.OrigTitle = ""
	series.Country = ""
	series.Language = ""
	series.Studio = ""

	s.logger.Infof("已解除剧集合集元数据匹配: %s (%s)", series.Title, seriesID)
	return s.seriesRepo.Update(series)
}

// MatchSeriesWithTMDb 手动关联TMDb结果到指定剧集合集
func (s *MetadataService) MatchSeriesWithTMDb(seriesID string, tmdbID int) error {
	series, err := s.seriesRepo.FindByID(seriesID)
	if err != nil {
		return fmt.Errorf("剧集合集不存在")
	}

	// 从 TMDb 获取 TV 详情
	apiKey := s.cfg.Secrets.TMDbAPIKey
	if apiKey == "" {
		return fmt.Errorf("TMDb API Key 未配置")
	}

	reqURL := fmt.Sprintf("%s/3/tv/%d?api_key=%s&language=zh-CN",
		s.getTMDbAPIBase(), tmdbID, apiKey)
	resp, err := s.client.Get(reqURL)
	if err != nil {
		return fmt.Errorf("TMDb 请求失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	var detail struct {
		ID           int     `json:"id"`
		Name         string  `json:"name"`
		OriginalName string  `json:"original_name"`
		Overview     string  `json:"overview"`
		VoteAverage  float64 `json:"vote_average"`
		FirstAirDate string  `json:"first_air_date"`
		PosterPath   string  `json:"poster_path"`
		BackdropPath string  `json:"backdrop_path"`
		Genres       []struct {
			Name string `json:"name"`
		} `json:"genres"`
		OriginCountry       []string `json:"origin_country"`
		OriginalLanguage    string   `json:"original_language"`
		ProductionCompanies []struct {
			Name string `json:"name"`
		} `json:"production_companies"`
	}
	if err := json.Unmarshal(body, &detail); err != nil {
		return fmt.Errorf("解析 TMDb 响应失败")
	}

	previousTMDbID := series.TMDbID
	// 应用数据：手动匹配固定走全部替换，但仍受字段锁定约束。
	matchGuard := newScrapeGuard(ScrapeModeReplace, series.LockedFields)
	series.TMDbID = detail.ID
	if detail.Name != "" {
		if !matchGuard.locked("title") {
			series.Title = detail.Name
		}
		if !matchGuard.locked("orig_title") {
			series.OrigTitle = detail.OriginalName
		}
	}
	if detail.Overview != "" && !matchGuard.locked("overview") {
		series.Overview = detail.Overview
	}
	if !matchGuard.locked("rating") {
		series.Rating = detail.VoteAverage
	}
	if len(detail.FirstAirDate) >= 4 && !matchGuard.locked("year") {
		series.Year, _ = strconv.Atoi(detail.FirstAirDate[:4])
	}

	// 类型
	var genres []string
	for _, g := range detail.Genres {
		genres = append(genres, g.Name)
	}
	if len(genres) > 0 && !matchGuard.locked("genres") {
		series.Genres = strings.Join(genres, ",")
	}

	// 国家 / 语言 / 出品公司
	if len(detail.OriginCountry) > 0 {
		series.Country = strings.Join(detail.OriginCountry, ",")
	}
	if detail.OriginalLanguage != "" {
		series.Language = detail.OriginalLanguage
	}
	var studios []string
	for _, c := range detail.ProductionCompanies {
		studios = append(studios, c.Name)
	}
	if len(studios) > 0 {
		series.Studio = strings.Join(studios, ",")
	}

	// 下载海报
	if detail.PosterPath != "" && !matchGuard.locked("poster") {
		imageURL := fmt.Sprintf("%s/t/p/w500%s", s.getTMDbImageBase(), detail.PosterPath)
		ext := filepath.Ext(detail.PosterPath)
		if ext == "" {
			ext = ".jpg"
		}
		cacheDir := filepath.Join(s.cfg.Cache.CacheDir, "images", "series", series.ID)
		os.MkdirAll(cacheDir, 0755)
		localPath := filepath.Join(cacheDir, "poster"+ext)
		if err := s.downloadToFile(imageURL, localPath); err == nil {
			series.PosterPath = localPath
		}
	}

	// 下载背景图
	if detail.BackdropPath != "" && !matchGuard.locked("backdrop") {
		imageURL := fmt.Sprintf("%s/t/p/w1280%s", s.getTMDbImageBase(), detail.BackdropPath)
		ext := filepath.Ext(detail.BackdropPath)
		if ext == "" {
			ext = ".jpg"
		}
		cacheDir := filepath.Join(s.cfg.Cache.CacheDir, "images", "series", series.ID)
		os.MkdirAll(cacheDir, 0755)
		localPath := filepath.Join(cacheDir, "backdrop"+ext)
		if err := s.downloadToFile(imageURL, localPath); err == nil {
			series.BackdropPath = localPath
		}
	}

	s.refreshSeriesRating(series, previousTMDbID)
	s.logger.Infof("已手动匹配剧集合集: %s -> TMDb ID %d", series.Title, tmdbID)
	if err := s.seriesRepo.Update(series); err != nil {
		return err
	}

	// 获取并保存演职人员（失败只记日志，不动已有数据）
	s.loadAndSaveTMDbCredits(s.getTMDbTVCredits, func(c *TMDbCredits) { s.saveCreditsForSeries(seriesID, c) }, seriesID, series.Title, tmdbID)

	// 手动匹配后也执行逐集刮削，获取每集独立简介和标题
	s.scrapeSeriesEpisodes(seriesID, tmdbID)

	// 将合集元数据同步到仍然为空的字段
	s.syncSeriesToEpisodes(seriesID, series)

	return nil
}

// MatchMediaWithTMDb 手动关联TMDb结果到指定媒体
func (s *MetadataService) MatchMediaWithTMDb(mediaID string, tmdbID int) error {
	media, err := s.mediaForTitleMatch(mediaID)
	if err != nil {
		return err
	}

	if s.cfg.Secrets.TMDbAPIKey == "" {
		return fmt.Errorf("TMDb API Key未配置")
	}

	// 获取TMDb详情
	detail, err := s.getMovieDetail(tmdbID)
	if err != nil {
		return fmt.Errorf("获取TMDb详情失败: %w", err)
	}

	// 应用详情：手动匹配固定走全部替换，但仍受字段锁定约束。
	matchGuard := newScrapeGuard(ScrapeModeReplace, media.LockedFields)
	media.TMDbRatingData = ""
	s.applyMovieDetail(media, detail, matchGuard)
	media.TMDbID = tmdbID

	// 下载海报
	if detail.PosterPath != "" && !matchGuard.locked("poster") {
		localPath, err := s.downloadPoster(media, detail.PosterPath)
		if err == nil {
			media.PosterPath = localPath
		}
	}

	// 下载背景图
	if detail.BackdropPath != "" && !matchGuard.locked("backdrop") {
		localPath, err := s.downloadBackdrop(media, detail.BackdropPath)
		if err == nil {
			media.BackdropPath = localPath
		}
	}

	// 获取并保存演职人员（失败只记日志，不动已有数据）
	s.loadAndSaveTMDbCredits(s.getTMDbMovieCredits, func(c *TMDbCredits) { s.saveCreditsForMedia(media.ID, c) }, media.ID, media.Title, tmdbID)

	return s.mediaRepo.Update(media)
}

// mapGenreIDs 将TMDb类型ID映射为中文名
func (s *MetadataService) mapGenreIDs(ids []int) string {
	genreMap := map[int]string{
		28: "动作", 12: "冒险", 16: "动画", 35: "喜剧", 80: "犯罪",
		99: "纪录", 18: "剧情", 10751: "家庭", 14: "奇幻", 36: "历史",
		27: "恐怖", 10402: "音乐", 9648: "悬疑", 10749: "爱情",
		878: "科幻", 10770: "电视电影", 53: "惊悚", 10752: "战争", 37: "西部",
		10759: "动作冒险", 10762: "儿童", 10763: "新闻", 10764: "真人秀",
		10765: "科幻奇幻", 10766: "肥皂剧", 10767: "脱口秀", 10768: "战争政治",
	}

	var genres []string
	for _, id := range ids {
		if name, ok := genreMap[id]; ok {
			genres = append(genres, name)
		}
	}
	return strings.Join(genres, ",")
}

// ==================== 豆瓣公共方法 ====================

// SearchDouban 公开的豆瓣搜索方法（用于手动元数据匹配）
func (s *MetadataService) SearchDouban(query string, year int) ([]DoubanSearchResult, error) {
	return s.douban.searchDouban(query, year)
}

// ValidateDoubanCookie 校验豆瓣 Cookie 有效性（代理到 DoubanService）
func (s *MetadataService) ValidateDoubanCookie() (bool, string, error) {
	return s.douban.ValidateDoubanCookie()
}

// MatchMediaWithDouban 手动关联豆瓣结果到指定媒体
func (s *MetadataService) MatchMediaWithDouban(mediaID string, doubanID string) error {
	media, err := s.mediaForTitleMatch(mediaID)
	if err != nil {
		return err
	}

	// 获取豆瓣详情
	detail, err := s.douban.getSubjectDetail(doubanID)
	if err != nil {
		return fmt.Errorf("获取豆瓣详情失败: %w", err)
	}

	// 应用豆瓣数据（覆盖写入；手动匹配固定走全部替换，但仍受字段锁定约束）
	matchGuard := newScrapeGuard(ScrapeModeReplace, media.LockedFields)
	if detail.Title != "" && !matchGuard.locked("title") {
		media.Title = detail.Title
	}
	if detail.Rating.Average > 0 && !matchGuard.locked("rating") {
		media.Rating = detail.Rating.Average
	}
	if detail.Overview != "" && !matchGuard.locked("overview") {
		media.Overview = detail.Overview
	}
	if len(detail.Genres) > 0 && !matchGuard.locked("genres") {
		media.Genres = strings.Join(detail.Genres, ",")
	}
	if detail.Year != "" && !matchGuard.locked("year") {
		if y, err := strconv.Atoi(detail.Year); err == nil {
			media.Year = y
		}
	}
	media.DoubanID = doubanID

	// 下载豆瓣封面
	if detail.Cover != "" && media.PosterPath == "" && !matchGuard.locked("poster") {
		localPath, err := s.douban.downloadDoubanCover(media, detail.Cover)
		if err == nil {
			media.PosterPath = localPath
		}
	}

	return s.mediaRepo.Update(media)
}

// MatchSeriesWithDouban 手动关联豆瓣结果到指定剧集合集
func (s *MetadataService) MatchSeriesWithDouban(seriesID string, doubanID string) error {
	series, err := s.seriesRepo.FindByID(seriesID)
	if err != nil {
		return fmt.Errorf("剧集合集不存在")
	}

	detail, err := s.douban.getSubjectDetail(doubanID)
	if err != nil {
		return fmt.Errorf("获取豆瓣详情失败: %w", err)
	}

	// 手动匹配固定走全部替换，但仍受字段锁定约束。
	matchGuard := newScrapeGuard(ScrapeModeReplace, series.LockedFields)
	if detail.Title != "" && !matchGuard.locked("title") {
		series.Title = detail.Title
	}
	if detail.Rating.Average > 0 && !matchGuard.locked("rating") {
		series.Rating = detail.Rating.Average
	}
	if detail.Overview != "" && !matchGuard.locked("overview") {
		series.Overview = detail.Overview
	}
	if len(detail.Genres) > 0 && !matchGuard.locked("genres") {
		series.Genres = strings.Join(detail.Genres, ",")
	}
	if detail.Year != "" && !matchGuard.locked("year") {
		if y, err := strconv.Atoi(detail.Year); err == nil {
			series.Year = y
		}
	}
	series.DoubanID = doubanID

	return s.seriesRepo.Update(series)
}

// ==================== TheTVDB 公共方法 ====================

// SearchTheTVDB 公开的 TheTVDB 搜索方法（用于手动元数据匹配）
func (s *MetadataService) SearchTheTVDB(query string, year int) ([]TheTVDBSeries, error) {
	if s.thetvdb == nil || !s.thetvdb.IsEnabled() {
		return nil, fmt.Errorf("TheTVDB 未配置或不可用")
	}
	return s.thetvdb.SearchSeries(query, year)
}

// MatchSeriesWithTheTVDB 手动关联 TheTVDB 结果到指定剧集合集
func (s *MetadataService) MatchSeriesWithTheTVDB(seriesID string, tvdbID int) error {
	if s.thetvdb == nil || !s.thetvdb.IsEnabled() {
		return fmt.Errorf("TheTVDB 未配置或不可用")
	}

	series, err := s.seriesRepo.FindByID(seriesID)
	if err != nil {
		return fmt.Errorf("剧集合集不存在")
	}

	// 获取 TheTVDB 详情
	detail, err := s.thetvdb.GetSeriesDetail(tvdbID)
	if err != nil {
		return fmt.Errorf("获取 TheTVDB 详情失败: %w", err)
	}

	// 应用 TheTVDB 数据（手动匹配固定走全部替换，仍受字段锁定约束）
	s.thetvdb.applySeriesResult(series, detail, true)

	return s.seriesRepo.Update(series)
}

// ==================== Bangumi 公共方法 ====================

// SearchBangumi 公开的 Bangumi 搜索方法（用于手动元数据匹配）
func (s *MetadataService) SearchBangumi(query string, subjectType int, year int) ([]BangumiSubject, error) {
	return s.bangumi.SearchSubjects(query, subjectType, year)
}

// GetBangumiSubjectDetail 获取 Bangumi 条目详情
func (s *MetadataService) GetBangumiSubjectDetail(subjectID int) (*BangumiSubject, error) {
	return s.bangumi.GetSubjectDetail(subjectID)
}

// MatchMediaWithBangumi 手动关联 Bangumi 结果到指定媒体
func (s *MetadataService) MatchMediaWithBangumi(mediaID string, bangumiID int) error {
	media, err := s.mediaForTitleMatch(mediaID)
	if err != nil {
		return err
	}
	return s.bangumi.MatchMediaWithBangumi(media, bangumiID)
}

// MatchSeriesWithBangumi 手动关联 Bangumi 结果到指定剧集合集
func (s *MetadataService) MatchSeriesWithBangumi(seriesID string, bangumiID int) error {
	series, err := s.seriesRepo.FindByID(seriesID)
	if err != nil {
		return fmt.Errorf("剧集合集不存在")
	}
	if err := s.bangumi.MatchSeriesWithBangumi(series, bangumiID); err != nil {
		return err
	}
	s.clearDuplicatedSeriesArtworkFromEpisodes(seriesID, series)
	return nil
}
