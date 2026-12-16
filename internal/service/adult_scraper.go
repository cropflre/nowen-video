package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"go.uber.org/zap"
)

// ==================== 番号识别与解析 ====================

// 番号正则模式（覆盖主流格式）
var (
	// 标准番号：ABC-123, SSIS-001, MIDV-123
	stdCodeRegex = regexp.MustCompile(`(?i)\b([A-Z]{2,10})-?(\d{3,8})\b`)
	// FC2 番号：FC2-PPV-1234567 或 FC2PPV-1234567
	fc2CodeRegex = regexp.MustCompile(`(?i)\bFC2-?PPV-?(\d{5,8})\b`)
	// 无码番号：n1234, k1234, 1pondo 格式 123456_789
	uncensoredRegex = regexp.MustCompile(`(?i)\b(\d{6})[-_](\d{3,4})\b`)
	// HEYZO 格式：HEYZO-1234
	heyzoRegex = regexp.MustCompile(`(?i)\bHEYZO-?(\d{4})\b`)
)

// AdultMetadata 番号刮削结果
type AdultMetadata struct {
	Code          string            `json:"code"`           // 番号（如 SSIS-001）
	Title         string            `json:"title"`          // 标题
	OriginalTitle string            `json:"original_title"` // 原始标题（日文）— P1 新增
	Plot          string            `json:"plot"`           // 剧情简介 — P1 新增
	OriginalPlot  string            `json:"original_plot"`  // 原始剧情简介 — P1 新增
	Cover         string            `json:"cover"`          // 封面图 URL（大图/poster）
	Thumb         string            `json:"thumb"`          // 缩略图（小图/fanart 背景） — P1 新增
	Actresses     []string          `json:"actresses"`      // 演员列表
	ActorPhotos   map[string]string `json:"actor_photos"`   // 演员头像 URL（演员名 -> URL）— P1 新增
	Studio        string            `json:"studio"`         // 片商/制作商
	Label         string            `json:"label"`          // 发行商
	Series        string            `json:"series"`         // 系列名
	Genres        []string          `json:"genres"`         // 类型标签
	ReleaseDate   string            `json:"release_date"`   // 发行日期
	Duration      int               `json:"duration"`       // 时长（分钟）
	Rating        float64           `json:"rating"`         // 评分
	Trailer       string             `json:"trailer"`        // 预告片 URL — P1 新增
	ExtraFanart   []string           `json:"extra_fanart"`   // 额外剧照 URL 列表 — P1 新增
	ShortReviews  []JavDBShortReview `json:"short_reviews,omitempty"` // 外部短评（用于导入弹幕，自动忽略含磁力链接评论）
	Director      string             `json:"director"`                // 导演 — P1 新增
	Source        string            `json:"source"`                   // 数据来源（javbus/javdb/fc2/freejavbt/jav321/python）
	ActualCode    string            `json:"actual_code,omitempty"`    // 源页面独立提取的真实番号（用于身份核验）
	SourceID      string            `json:"source_id,omitempty"`      // 源站条目 ID
	SourceURL     string            `json:"source_url,omitempty"`     // 源站详情页 URL
	RatingScale   float64           `json:"rating_scale,omitempty"`   // 原始评分量表（5 或 10）
	FieldSources  map[string]string `json:"field_sources,omitempty"`  // 字段级来源记录（如 title->javdb, cover->fanza）
}

// ==================== 成人内容刮削服务 ====================

// AdultScraperService 番号刮削服务（混合架构：Go 原生 + 可选 Python 微服务）
type AdultScraperService struct {
	cfg       *config.Config
	mediaRepo *repository.MediaRepo
	logger    *zap.SugaredLogger

	httpMu         sync.Mutex
	client         *http.Client
	clientProxyURL string
	clientTimeout  int

	// 缓存、镜像代理、每源限速与并发请求合并
	cache   *AdultMetadataCache
	proxy   *AdultProxyManager
	limiter *javSourceLimiter
	flight  *javSingleflight

	// NFO 写入服务（可选）：仅在管理员显式开启或显式导出时写入侧车文件
	nfoService *NFOService

	// 演员信息仓储（延迟注入，用于将 AV 演员写入 Person 表并关联 MediaPerson）
	personRepo      *repository.PersonRepo
	mediaPersonRepo *repository.MediaPersonRepo

	// AI 服务（可选）：开启时优先用于标题/系列精翻，未开启时自动降级到免费翻译接口
	aiService *AIService
}

// NewAdultScraperService 创建番号刮削服务
func NewAdultScraperService(cfg *config.Config, mediaRepo *repository.MediaRepo, logger *zap.SugaredLogger) *AdultScraperService {
	svc := &AdultScraperService{
		cfg:       cfg,
		mediaRepo: mediaRepo,
		logger:    logger,
		limiter:   newJavSourceLimiter(),
		flight:    newJavSingleflight(),
	}
	_ = svc.getEffectiveHTTPClient()
	return svc
}

// SetCache 注入元数据缓存服务
func (s *AdultScraperService) SetCache(cache *AdultMetadataCache) {
	s.cache = cache
}

// SetProxyManager 注入镜像代理与熔断管理器
func (s *AdultScraperService) SetProxyManager(proxy *AdultProxyManager) {
	s.proxy = proxy
}

// SetNFOService 注入 NFO 写入服务（用于刮削成功后生成 .nfo 文件）
func (s *AdultScraperService) SetNFOService(nfo *NFOService) {
	s.nfoService = nfo
}

// SetAIService 注入 AI 服务（可选，未开启时翻译自动降级为免费接口）
func (s *AdultScraperService) SetAIService(ai *AIService) {
	s.aiService = ai
}

// AITranslateInfo 返回当前 AI 翻译可用状态与模型信息。
func (s *AdultScraperService) AITranslateInfo() (enabled bool, provider string, modelName string) {
	if s == nil || s.aiService == nil {
		return false, "", ""
	}
	return s.aiService.IsEnabled(), s.aiService.Provider(), s.aiService.Model()
}

// SetPersonRepos 注入演员信息仓储（用于将 AV 演员写入 Person 表并关联 MediaPerson）
func (s *AdultScraperService) SetPersonRepos(personRepo *repository.PersonRepo, mediaPersonRepo *repository.MediaPersonRepo) {
	s.personRepo = personRepo
	s.mediaPersonRepo = mediaPersonRepo
}

// IsEnabled 检查服务是否可用
func (s *AdultScraperService) IsEnabled() bool {
	return s.cfg.AdultScraper.Enabled
}

// ==================== 番号识别 ====================

// ParseCode 从文件名/标题中识别番号
// 返回: (番号, 番号类型)
// 类型: "standard" / "fc2" / "uncensored" / "heyzo" / ""
func ParseCode(input string) (string, string) {
	input = strings.ToUpper(input)

	// 1. FC2 番号（优先匹配，避免被标准模式误匹配）
	if matches := fc2CodeRegex.FindStringSubmatch(input); len(matches) > 1 {
		return "FC2-PPV-" + matches[1], "fc2"
	}

	// 2. HEYZO 番号
	if matches := heyzoRegex.FindStringSubmatch(input); len(matches) > 1 {
		return "HEYZO-" + matches[1], "heyzo"
	}

	// 3. 无码番号（1pondo/caribbeancom 格式）
	if matches := uncensoredRegex.FindStringSubmatch(input); len(matches) > 2 {
		return matches[1] + "-" + matches[2], "uncensored"
	}

	// 4. 标准番号（最后匹配，范围最广）
	if matches := stdCodeRegex.FindStringSubmatch(input); len(matches) > 2 {
		prefix := matches[1]
		num := matches[2]
		// 排除常见误匹配（分辨率、编码等）
		excludePrefixes := map[string]bool{
			"MP": true, "AVC": true, "AAC": true, "DTS": true,
			"AC": true, "HD": true, "SD": true, "BD": true,
			"CD": true, "DVD": true, "WEB": true, "MKV": true,
			"AVI": true, "HEVC": true, "FHD": true, "UHD": true,
		}
		if excludePrefixes[prefix] {
			return "", ""
		}
		return prefix + "-" + num, "standard"
	}

	return "", ""
}

// ==================== Go 原生爬虫：JavBus ====================

// scrapeJavBus 从 JavBus 刮削番号元数据
func (s *AdultScraperService) scrapeJavBus(code string) (*AdultMetadata, error) {
	baseURL := s.cfg.AdultScraper.JavBusURL
	if baseURL == "" {
		baseURL = "https://www.javbus.com"
	}

	targetURL := fmt.Sprintf("%s/%s", strings.TrimRight(baseURL, "/"), code)
	s.logger.Debugf("JavBus 刮削: %s", targetURL)

	req, err := http.NewRequest("GET", targetURL, nil)
	if err != nil {
		return nil, fmt.Errorf("构造请求失败: %w", err)
	}
	s.applyBrowserHeaders(req)

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("JavBus 请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("JavBus 未找到番号: %s", code)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("JavBus 返回异常状态码: %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("读取响应失败: %w", err)
	}

	return s.parseJavBusHTML(string(body), code)
}

// parseJavBusHTML 解析 JavBus HTML 页面（纯正则，不依赖 goquery）
func (s *AdultScraperService) parseJavBusHTML(html, code string) (*AdultMetadata, error) {
	meta := &AdultMetadata{
		Code:   code,
		Source: "javbus",
	}

	// 提取标题：<h3>SSIS-001 标题内容</h3>
	titleRe := regexp.MustCompile(`<h3>([^<]+)</h3>`)
	if matches := titleRe.FindStringSubmatch(html); len(matches) > 1 {
		meta.Title = strings.TrimSpace(matches[1])
		// 去掉番号前缀
		meta.Title = strings.TrimPrefix(meta.Title, code+" ")
		meta.Title = strings.TrimPrefix(meta.Title, code)
		meta.Title = strings.TrimSpace(meta.Title)
	}

	// 提取封面图：<a class="bigImage" href="..."><img src="..." ...>
	coverRe := regexp.MustCompile(`class="bigImage"[^>]*href="([^"]+)"`)
	if matches := coverRe.FindStringSubmatch(html); len(matches) > 1 {
		meta.Cover = matches[1]
	}

	// 提取制作商
	studioRe := regexp.MustCompile(`製作商:</span>\s*<a[^>]*>([^<]+)</a>`)
	if matches := studioRe.FindStringSubmatch(html); len(matches) > 1 {
		meta.Studio = strings.TrimSpace(matches[1])
	}

	// 提取發行商
	labelRe := regexp.MustCompile(`發行商:</span>\s*<a[^>]*>([^<]+)</a>`)
	if matches := labelRe.FindStringSubmatch(html); len(matches) > 1 {
		meta.Label = strings.TrimSpace(matches[1])
	}

	// 提取系列
	seriesRe := regexp.MustCompile(`系列:</span>\s*<a[^>]*>([^<]+)</a>`)
	if matches := seriesRe.FindStringSubmatch(html); len(matches) > 1 {
		meta.Series = strings.TrimSpace(matches[1])
	}

	// 提取发行日期
	dateRe := regexp.MustCompile(`發行日期:</span>\s*(\d{4}-\d{2}-\d{2})`)
	if matches := dateRe.FindStringSubmatch(html); len(matches) > 1 {
		meta.ReleaseDate = matches[1]
	}

	// 提取时长
	durationRe := regexp.MustCompile(`長度:</span>\s*(\d+)分鐘`)
	if matches := durationRe.FindStringSubmatch(html); len(matches) > 1 {
		fmt.Sscanf(matches[1], "%d", &meta.Duration)
	}

	// 提取演员列表（并同时抓取演员头像 URL —— P1 新增）
	if meta.ActorPhotos == nil {
		meta.ActorPhotos = make(map[string]string)
	}
	actressBlockRe := regexp.MustCompile(`(?is)<a[^>]*class="avatar-box"[^>]*>(.*?)</a>`)
	for _, blk := range actressBlockRe.FindAllStringSubmatch(html, -1) {
		if len(blk) < 2 {
			continue
		}
		inner := blk[1]
		nameRe := regexp.MustCompile(`<span>([^<]+)</span>`)
		imgRe := regexp.MustCompile(`<img[^>]+src="([^"]+)"`)
		nameMatch := nameRe.FindStringSubmatch(inner)
		imgMatch := imgRe.FindStringSubmatch(inner)
		if len(nameMatch) > 1 {
			name := strings.TrimSpace(nameMatch[1])
			meta.Actresses = append(meta.Actresses, name)
			if len(imgMatch) > 1 {
				photo := cleanURL(imgMatch[1])
				// 跳过 JavBus 默认头像（空白图）
				if !strings.Contains(photo, "nowprinting") && !strings.Contains(photo, "default") {
					meta.ActorPhotos[name] = photo
				}
			}
		}
	}

	// 提取类型标签
	genreRe := regexp.MustCompile(`<span class="genre"><label><a[^>]*>([^<]+)</a>`)
	genreMatches := genreRe.FindAllStringSubmatch(html, -1)
	for _, m := range genreMatches {
		if len(m) > 1 {
			meta.Genres = append(meta.Genres, strings.TrimSpace(m[1]))
		}
	}

	// P1：提取剧照 ExtraFanart —— JavBus 样张区块
	// <a class="sample-box" href="sample.jpg">
	fanartRe := regexp.MustCompile(`(?is)<a[^>]+class="sample-box"[^>]+href="([^"]+)"`)
	for _, m := range fanartRe.FindAllStringSubmatch(html, -1) {
		if len(m) > 1 {
			meta.ExtraFanart = append(meta.ExtraFanart, cleanURL(m[1]))
		}
	}

	// P1：提取 Trailer 预告片（部分详情页含有 preview-video 或 video 标签）
	trailerRe := regexp.MustCompile(`(?is)<video[^>]+src="([^"]+\.(?:mp4|webm|m3u8))"`)
	if m := trailerRe.FindStringSubmatch(html); len(m) > 1 {
		meta.Trailer = cleanURL(m[1])
	}

	if meta.Title == "" {
		return nil, fmt.Errorf("JavBus 解析失败：未提取到标题")
	}

	return meta, nil
}

// ==================== Go 原生爬虫：JavDB ====================

// scrapeJavDB 从 JavDB 刮削番号元数据
func (s *AdultScraperService) scrapeJavDB(code string) (*AdultMetadata, error) {
	baseURL := s.cfg.AdultScraper.JavDBURL
	if baseURL == "" {
		baseURL = "https://javdb.com"
	}

	// 第一步：搜索番号
	searchURL := fmt.Sprintf("%s/search?q=%s&f=all", strings.TrimRight(baseURL, "/"), url.QueryEscape(code))
	s.logger.Debugf("JavDB 搜索: %s", searchURL)

	req, err := http.NewRequest("GET", searchURL, nil)
	if err != nil {
		return nil, fmt.Errorf("构造请求失败: %w", err)
	}
	s.applyBrowserHeaders(req)

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("JavDB 搜索请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("JavDB 搜索返回异常状态码: %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("读取搜索结果失败: %w", err)
	}

	// 从搜索结果中提取详情页链接
	detailPath := s.extractJavDBDetailPath(string(body), code)
	if detailPath == "" {
		return nil, fmt.Errorf("JavDB 未找到番号: %s", code)
	}

	// 第二步：访问详情页
	randomDelay(1000, 2000) // 请求间隔，避免被封
	detailURL := fmt.Sprintf("%s%s", strings.TrimRight(baseURL, "/"), detailPath)
	s.logger.Debugf("JavDB 详情: %s", detailURL)

	req2, err := http.NewRequest("GET", detailURL, nil)
	if err != nil {
		return nil, fmt.Errorf("构造详情请求失败: %w", err)
	}
	s.applyBrowserHeaders(req2)

	resp2, err := s.client.Do(req2)
	if err != nil {
		return nil, fmt.Errorf("JavDB 详情请求失败: %w", err)
	}
	defer resp2.Body.Close()

	if resp2.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("JavDB 详情返回异常状态码: %d", resp2.StatusCode)
	}

	body2, err := io.ReadAll(resp2.Body)
	if err != nil {
		return nil, fmt.Errorf("读取详情页失败: %w", err)
	}

	return s.parseJavDBHTML(string(body2), code)
}

// extractJavDBDetailPath 从 JavDB 搜索结果中精确提取详情页路径（严禁未命中时盲选首条）
func (s *AdultScraperService) extractJavDBDetailPath(html, code string) string {
	return extractJavDBExactDetailPath(html, code)
}

// parseJavDBHTML 解析 JavDB 详情页 HTML
func (s *AdultScraperService) parseJavDBHTML(html, code string) (*AdultMetadata, error) {
	meta := &AdultMetadata{
		Code:   code,
		Source: "javdb",
	}

	// 提取标题：<h2 class="title is-4"><strong>标题</strong></h2>
	titleRe := regexp.MustCompile(`<h2[^>]*class="title[^"]*"[^>]*>\s*<strong[^>]*>([^<]+)</strong>`)
	if matches := titleRe.FindStringSubmatch(html); len(matches) > 1 {
		meta.Title = strings.TrimSpace(matches[1])
		// 去掉番号前缀
		meta.Title = strings.TrimPrefix(meta.Title, code+" ")
		meta.Title = strings.TrimPrefix(meta.Title, code)
		meta.Title = strings.TrimSpace(meta.Title)
	}

	// 提取封面图：<img src="..." class="video-cover" ...>
	coverRe := regexp.MustCompile(`<img[^>]*src="([^"]+)"[^>]*class="video-cover"`)
	if matches := coverRe.FindStringSubmatch(html); len(matches) > 1 {
		meta.Cover = matches[1]
	}
	// 备选封面匹配
	if meta.Cover == "" {
		coverRe2 := regexp.MustCompile(`class="video-cover"[^>]*src="([^"]+)"`)
		if matches := coverRe2.FindStringSubmatch(html); len(matches) > 1 {
			meta.Cover = matches[1]
		}
	}

	// 提取评分：<span class="score"><span class="value">4.5</span></span>
	ratingRe := regexp.MustCompile(`class="score"[^>]*>\s*<span[^>]*class="value"[^>]*>([0-9.]+)`)
	if matches := ratingRe.FindStringSubmatch(html); len(matches) > 1 {
		fmt.Sscanf(matches[1], "%f", &meta.Rating)
	}

	// 提取日期：日期: 2024-01-01
	dateRe := regexp.MustCompile(`日期[：:]\s*</strong>\s*(\d{4}-\d{2}-\d{2})`)
	if matches := dateRe.FindStringSubmatch(html); len(matches) > 1 {
		meta.ReleaseDate = matches[1]
	}

	// 提取时長
	durationRe := regexp.MustCompile(`時長[：:]\s*</strong>\s*(\d+)\s*分鐘`)
	if matches := durationRe.FindStringSubmatch(html); len(matches) > 1 {
		fmt.Sscanf(matches[1], "%d", &meta.Duration)
	}

	// 提取片商
	studioRe := regexp.MustCompile(`片商[：:]\s*</strong>\s*<a[^>]*>([^<]+)</a>`)
	if matches := studioRe.FindStringSubmatch(html); len(matches) > 1 {
		meta.Studio = strings.TrimSpace(matches[1])
	}

	// 提取演員
	actressRe := regexp.MustCompile(`演員[：:][\s\S]*?<div[^>]*class="panel-block"[^>]*>([\s\S]*?)</div>`)
	if matches := actressRe.FindStringSubmatch(html); len(matches) > 1 {
		actorLinkRe := regexp.MustCompile(`<a[^>]*>([^<]+)</a>`)
		actorMatches := actorLinkRe.FindAllStringSubmatch(matches[1], -1)
		for _, m := range actorMatches {
			if len(m) > 1 {
				name := strings.TrimSpace(m[1])
				if name != "" {
					meta.Actresses = append(meta.Actresses, name)
				}
			}
		}
	}

	// 提取類別標籤
	genreRe := regexp.MustCompile(`類別[：:][\s\S]*?<div[^>]*class="panel-block"[^>]*>([\s\S]*?)</div>`)
	if matches := genreRe.FindStringSubmatch(html); len(matches) > 1 {
		tagRe := regexp.MustCompile(`<a[^>]*>([^<]+)</a>`)
		tagMatches := tagRe.FindAllStringSubmatch(matches[1], -1)
		for _, m := range tagMatches {
			if len(m) > 1 {
				tag := strings.TrimSpace(m[1])
				if tag != "" {
					meta.Genres = append(meta.Genres, tag)
				}
			}
		}
	}

	// ==================== P1 扩展字段提取 ====================

	// P1：导演
	directorRe := regexp.MustCompile(`導演[：:]\s*</strong>\s*<a[^>]*>([^<]+)</a>`)
	if m := directorRe.FindStringSubmatch(html); len(m) > 1 {
		meta.Director = strings.TrimSpace(m[1])
	}

	// P1：系列
	if meta.Series == "" {
		seriesReJdb := regexp.MustCompile(`系列[：:]\s*</strong>\s*<a[^>]*>([^<]+)</a>`)
		if m := seriesReJdb.FindStringSubmatch(html); len(m) > 1 {
			meta.Series = strings.TrimSpace(m[1])
		}
	}
	// P1：发行商
	if meta.Label == "" {
		labelReJdb := regexp.MustCompile(`發行[：:]\s*</strong>\s*<a[^>]*>([^<]+)</a>`)
		if m := labelReJdb.FindStringSubmatch(html); len(m) > 1 {
			meta.Label = strings.TrimSpace(m[1])
		}
	}

	// P1：剧照 ExtraFanart（JavDB 详情页的 tile-images）
	fanartReJdb := regexp.MustCompile(`(?is)<a[^>]+class="tile-item"[^>]+href="([^"]+\.(?:jpg|jpeg|png|webp))"`)
	for _, m := range fanartReJdb.FindAllStringSubmatch(html, -1) {
		if len(m) > 1 {
			meta.ExtraFanart = append(meta.ExtraFanart, cleanURL(m[1]))
		}
	}
	// 备选剧照匹配：preview-images data-src
	if len(meta.ExtraFanart) == 0 {
		fanartReJdb2 := regexp.MustCompile(`(?is)<div[^>]+class="preview-images"[^>]*>([\s\S]*?)</div>`)
		if m := fanartReJdb2.FindStringSubmatch(html); len(m) > 1 {
			imgRe := regexp.MustCompile(`href="([^"]+\.(?:jpg|jpeg|png|webp))"`)
			for _, im := range imgRe.FindAllStringSubmatch(m[1], -1) {
				if len(im) > 1 {
					meta.ExtraFanart = append(meta.ExtraFanart, cleanURL(im[1]))
				}
			}
		}
	}

	// P1：Trailer 预告片
	trailerReJdb := regexp.MustCompile(`(?is)<video[^>]+src="([^"]+\.(?:mp4|webm|m3u8))"`)
	if m := trailerReJdb.FindStringSubmatch(html); len(m) > 1 {
		meta.Trailer = cleanURL(m[1])
	} else {
		// 备选：video-meta-panel 中的 preview-video-tag
		trailerReJdb2 := regexp.MustCompile(`(?is)data-video[^=]*="([^"]+\.(?:mp4|m3u8))"`)
		if m := trailerReJdb2.FindStringSubmatch(html); len(m) > 1 {
			meta.Trailer = cleanURL(m[1])
		}
	}

	// P1：演员头像（JavDB 演员区块）
	if meta.ActorPhotos == nil {
		meta.ActorPhotos = make(map[string]string)
	}
	// <a class="actor"><img src="..." ...><span>演员名</span></a>
	actorBlockRe := regexp.MustCompile(`(?is)<img[^>]+src="([^"]+)"[^>]*>\s*</a>\s*<strong[^>]*>\s*<a[^>]*>([^<]+)</a>`)
	for _, m := range actorBlockRe.FindAllStringSubmatch(html, -1) {
		if len(m) > 2 {
			name := strings.TrimSpace(m[2])
			photo := cleanURL(m[1])
			if name != "" && photo != "" {
				meta.ActorPhotos[name] = photo
			}
		}
	}

	if meta.Title == "" {
		return nil, fmt.Errorf("JavDB 解析失败：未提取到标题")
	}

	return meta, nil
}

// ==================== Python 微服务 Fallback ====================

// scrapePythonService 调用 Python 微服务刮削（Cloudflare 等强反爬场景的 fallback）
// Python 微服务需要独立部署，提供 REST API：
//
//	POST /api/scrape
//	Body: {"code": "SSIS-001", "sources": ["javdb", "javbus", "fanza"]}
//	Response: AdultMetadata JSON
func (s *AdultScraperService) scrapePythonService(code string) (*AdultMetadata, error) {
	serviceURL := s.cfg.AdultScraper.PythonServiceURL
	if serviceURL == "" {
		return nil, fmt.Errorf("Python 刮削微服务未配置")
	}

	apiURL := fmt.Sprintf("%s/api/scrape", strings.TrimRight(serviceURL, "/"))
	s.logger.Debugf("Python 微服务刮削: %s -> %s", code, apiURL)

	// 构造请求
	reqBody := fmt.Sprintf(`{"code":"%s","sources":["javdb","javbus","fanza","fc2"]}`, code)
	req, err := http.NewRequest("POST", apiURL, strings.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("构造 Python 微服务请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	// Python 微服务可能需要 API Key 认证
	if apiKey := s.cfg.AdultScraper.PythonServiceAPIKey; apiKey != "" {
		req.Header.Set("X-API-Key", apiKey)
	}

	// Python 微服务超时较长（可能需要渲染 JS）
	pythonClient := &http.Client{Timeout: 60 * time.Second}
	resp, err := pythonClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Python 微服务请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("Python 微服务返回异常: HTTP %d, body=%s", resp.StatusCode, string(body))
	}

	var meta AdultMetadata
	if err := json.NewDecoder(resp.Body).Decode(&meta); err != nil {
		return nil, fmt.Errorf("解析 Python 微服务响应失败: %w", err)
	}

	meta.Source = "python"
	return &meta, nil
}

// ==================== 混合调度：Go 优先，Python Fallback ====================

// ScrapeByCode 根据番号刮削元数据（兼容旧签名，内部委托带 context 的 ScrapeByCodeCtx）
func (s *AdultScraperService) ScrapeByCode(code string) (*AdultMetadata, error) {
	return s.ScrapeByCodeCtx(context.Background(), code, false)
}

// ScrapeByCodeCtx 带 context 和缓存控制的多源番号刮削
func (s *AdultScraperService) ScrapeByCodeCtx(ctx context.Context, code string, bypassCache bool) (*AdultMetadata, error) {
	if !s.IsEnabled() {
		return nil, newJavError(JavErrDisabled, "", "番号刮削功能未启用", nil)
	}

	normCode := NormalizeJavCode(code)
	if normCode == "" {
		return nil, newJavError(JavErrUnrecognized, "", "番号不能为空", nil)
	}

	if s.cfg.AdultScraper.EnableAggregatedMode {
		merged, _, err := s.ScrapeByCodeAggregatedCtx(ctx, normCode, bypassCache)
		if err == nil && merged != nil {
			return merged, nil
		}
		// 聚合模式已经跑过所有启用的 Go 源，失败时不重复串行重跑同一批源；仅尝试可选 Python fallback
		if strings.TrimSpace(s.cfg.AdultScraper.PythonServiceURL) != "" {
			if pyMeta, pyErr := s.scrapeSingleSourceCtx(ctx, "python", normCode, bypassCache); pyErr == nil && pyMeta != nil {
				NormalizeMetadata(pyMeta)
				s.TranslateAdultMetadata(pyMeta)
				return pyMeta, nil
			}
		}
		return nil, err
	}

	sources := s.selectSourcesForCode(normCode)
	if len(sources) == 0 && strings.TrimSpace(s.cfg.AdultScraper.PythonServiceURL) == "" {
		return nil, newJavError(JavErrDisabled, "", "未启用任何番号数据源", nil)
	}

	onSuccess := func(meta *AdultMetadata) *AdultMetadata {
		NormalizeMetadata(meta)
		s.TranslateAdultMetadata(meta)
		return meta
	}

	var lastErr error
	for _, src := range sources {
		if err := ctx.Err(); err != nil {
			return nil, newJavError(JavErrTimeout, src, "刮削任务已取消", err)
		}
		if s.isSourceCircuitOpen(src) {
			s.logger.Debugf("数据源 %s 因连续失败暂停中，跳过", src)
			continue
		}
		meta, err := s.scrapeSingleSourceCtx(ctx, src, normCode, bypassCache)
		if err == nil && meta != nil {
			s.logger.Infof("数据源 %s 刮削成功: %s -> %s", src, normCode, meta.Title)
			return onSuccess(meta), nil
		}
		lastErr = err
		s.logger.Debugf("数据源 %s 刮削失败: %s - %v", src, normCode, err)
	}

	if strings.TrimSpace(s.cfg.AdultScraper.PythonServiceURL) != "" {
		meta, err := s.scrapeSingleSourceCtx(ctx, "python", normCode, bypassCache)
		if err == nil && meta != nil {
			s.logger.Infof("Python 微服务刮削成功: %s -> %s", normCode, meta.Title)
			return onSuccess(meta), nil
		}
		if err != nil {
			lastErr = err
		}
	}

	if lastErr != nil {
		return nil, lastErr
	}
	return nil, newJavError(JavErrNotFound, "", fmt.Sprintf("所有数据源均未找到番号 %s 的元数据", normCode), nil)
}

// ==================== 应用元数据到 Media ====================

// normalizeAdultRating 按原始来源量表统一换算为 10 分制一次，避免聚合模式重复换算或缩水
func normalizeAdultRating(rating, scale float64, source string) float64 {
	if rating <= 0 {
		return 0
	}
	if scale == 5 {
		if rating <= 5 {
			return rating * 2
		}
		return rating
	}
	if scale == 10 {
		return rating
	}
	// 兜底：若来源未显式声明量表，仅当源明确属于 5 分制站点且分值 <= 5 时换算一次
	src := strings.ToLower(source)
	if (src == "javdb" || src == "fanza" || src == "mgstage" || src == "jav321") && rating <= 5 {
		return rating * 2
	}
	return rating
}

// ApplyAdultMetadataFields 纯内存合并字段到 Media（不触碰磁盘、网络和数据库，便于预览与事务内复用）
func ApplyAdultMetadataFields(media *model.Media, meta *AdultMetadata, mode string) {
	if media == nil || meta == nil {
		return
	}
	guard := newScrapeGuard(providerModeToScrapeMode(mode), media.LockedFields)
	isPlaceholderTitle := isFilenamePlaceholderTitle(media)

	if strings.TrimSpace(meta.Code) != "" {
		media.Num = NormalizeJavCode(meta.Code)
	}
	if media.MPAA == "" {
		media.MPAA = "JP-18+"
	}
	if media.CountryCode == "" {
		media.CountryCode = "JP"
	}

	if meta.Title != "" && !guard.skip("title", media.Title == "" || isPlaceholderTitle) {
		media.Title = meta.Title
	}
	if meta.OriginalTitle != "" && !guard.skip("orig_title", media.OrigTitle == "" || media.OrigTitle == media.Num) {
		media.OrigTitle = meta.OriginalTitle
	} else if media.OrigTitle == "" && media.Num != "" && !guard.locked("orig_title") {
		media.OrigTitle = media.Num
	}
	if meta.Plot != "" && !guard.skip("overview", media.Overview == "") {
		media.Overview = meta.Plot
	}
	if meta.OriginalPlot != "" && (media.OriginalPlot == "" || !guard.fillMissing) && !guard.locked("overview") {
		media.OriginalPlot = meta.OriginalPlot
	}
	if filteredGenres := model.FilterGenresByResolution(meta.Genres, media.Resolution); len(filteredGenres) > 0 && !guard.skip("genres", media.Genres == "") {
		media.Genres = strings.Join(filteredGenres, ",")
	}
	if meta.Studio != "" {
		if media.Studio == "" || !guard.fillMissing {
			media.Studio = meta.Studio
		}
		if media.Maker == "" || !guard.fillMissing {
			media.Maker = meta.Studio
		}
	}
	if meta.Label != "" {
		if media.Label == "" || !guard.fillMissing {
			media.Label = meta.Label
		}
		if media.Publisher == "" || !guard.fillMissing {
			media.Publisher = meta.Label
		}
	}
	if meta.ReleaseDate != "" {
		if media.ReleaseDate == "" || !guard.fillMissing {
			media.ReleaseDate = meta.ReleaseDate
		}
		if media.Premiered == "" || !guard.fillMissing {
			media.Premiered = meta.ReleaseDate
		}
		if len(meta.ReleaseDate) >= 4 && !guard.skip("year", media.Year == 0) {
			fmt.Sscanf(meta.ReleaseDate[:4], "%d", &media.Year)
		}
	}
	if meta.Duration > 0 && (media.Runtime == 0 || !guard.fillMissing) {
		media.Runtime = meta.Duration
	}
	if meta.Rating > 0 && !guard.skip("rating", media.Rating == 0) {
		media.Rating = normalizeAdultRating(meta.Rating, meta.RatingScale, meta.Source)
	}
	if meta.Trailer != "" && (media.TrailerURL == "" || !guard.fillMissing) {
		media.TrailerURL = meta.Trailer
	}
	if meta.SourceURL != "" && (media.Website == "" || !guard.fillMissing) {
		media.Website = meta.SourceURL
	}
}

func isFilenamePlaceholderTitle(media *model.Media) bool {
	if media == nil {
		return true
	}
	t := strings.TrimSpace(media.Title)
	if t == "" {
		return true
	}
	_, base := splitPathCrossPlatform(media.FilePath)
	if strings.EqualFold(t, base) {
		return true
	}
	if media.Num != "" && CodesEquivalent(t, media.Num) {
		return true
	}
	return false
}

// ApplyToMedia 将番号刮削结果应用到 Media 模型（兼容旧调用；严格修复字段映射、默认零源目录写入与人物差异保护）
func (s *AdultScraperService) ApplyToMedia(media *model.Media, meta *AdultMetadata, mode string) error {
	if meta == nil {
		return fmt.Errorf("元数据为空")
	}
	guard := newScrapeGuard(providerModeToScrapeMode(mode), media.LockedFields)

	// 1. 纯字段合并（严格映射，绝不污染 SortTitle/Maker/Tagline/MPAA/Overview）
	ApplyAdultMetadataFields(media, meta, mode)

	// 2. 封面与背景图下载至应用数据/缓存目录（严禁写源目录）
	if meta.Cover != "" && !guard.skip("poster", media.PosterPath == "") {
		if localPath, err := s.downloadCover(media, meta.Cover); err == nil {
			media.PosterPath = localPath
		} else {
			s.logger.Debugf("下载封面失败: %v", err)
		}
	}
	if meta.Thumb != "" && !guard.skip("backdrop", media.BackdropPath == "") {
		if localPath, err := s.downloadCoverWithName(media, meta.Thumb, "backdrop"); err == nil {
			media.BackdropPath = localPath
		}
	} else if media.BackdropPath == "" && media.PosterPath != "" && !guard.locked("backdrop") {
		media.BackdropPath = media.PosterPath
	}

	// 3. 演职员差异更新（仅对真实 DB 媒体 ID 生效，保留手工及其他角色如 writer，区分 actor 与 director）
	if s.personRepo != nil && s.mediaPersonRepo != nil && media.ID != "" &&
		!strings.HasPrefix(media.ID, "folder-") && !strings.HasPrefix(media.ID, "browser-") {
		existing, _ := s.mediaPersonRepo.ListByMediaID(media.ID)
		hasRole := func(personID, role string) bool {
			for _, mp := range existing {
				if mp.PersonID == personID && mp.Role == role {
					return true
				}
			}
			return false
		}
		if len(meta.Actresses) > 0 && (!guard.fillMissing || len(existing) == 0) {
			saved := 0
			for _, name := range meta.Actresses {
				name = strings.TrimSpace(name)
				if name == "" {
					continue
				}
				person, err := s.personRepo.FindOrCreate(name, 0)
				if err != nil {
					continue
				}
				if photoURL, ok := meta.ActorPhotos[name]; ok && photoURL != "" && person.ProfileURL == "" {
					photoURL = cleanURL(photoURL)
					cacheDir := filepath.Join(s.cfg.App.DataDir, "jav-assets", "actors", person.ID)
					localPath := filepath.Join(cacheDir, "profile.jpg")
					_ = os.MkdirAll(cacheDir, 0o755)
					if err := s.downloadFileForAdult(photoURL, localPath, inferRefererFromSource(meta.Source)); err == nil {
						person.ProfileURL = localPath
						_ = s.personRepo.Update(person)
					}
				}
				if !hasRole(person.ID, "actor") {
					mp := &model.MediaPerson{
						MediaID:   media.ID,
						PersonID:  person.ID,
						Role:      "actor",
						SortOrder: saved,
					}
					if err := s.mediaPersonRepo.Create(mp); err == nil {
						saved++
					}
				}
			}
		}
		if strings.TrimSpace(meta.Director) != "" {
			if person, err := s.personRepo.FindOrCreate(strings.TrimSpace(meta.Director), 0); err == nil {
				if !hasRole(person.ID, "director") {
					_ = s.mediaPersonRepo.Create(&model.MediaPerson{
						MediaID:   media.ID,
						PersonID:  person.ID,
						Role:      "director",
						SortOrder: 0,
					})
				}
			}
		}
	}

	// 4. 默认零源目录写入！仅当管理员显式开启 WriteSidecarFiles 时才写盘到视频目录
	if s.cfg.AdultScraper.WriteSidecarFiles && media.FilePath != "" && !IsWebDAVPath(media.FilePath) {
		s.DownloadExtraFanart(media, meta)
		s.DownloadActorPhotos(media, meta)
		if s.cfg.AdultScraper.EnablePosterCrop && media.PosterPath != "" {
			if _, err := s.GeneratePosterForMedia(media.FilePath, media.PosterPath); err != nil {
				s.logger.Debugf("封面裁剪失败（不影响主流程）: %v", err)
			}
		}
		if s.nfoService != nil {
			if _, err := s.nfoService.WriteAdultNFO(media.FilePath, media, meta); err != nil {
				s.logger.Debugf("NFO 生成失败（不影响主流程）: %v", err)
			}
		}
	}

	return nil
}

// downloadCoverWithName 下载指定名称的图片到应用数据目录（独立于临时缓存，断网重启后仍可离线浏览）
func (s *AdultScraperService) downloadCoverWithName(media *model.Media, coverURL, baseName string) (string, error) {
	if coverURL == "" {
		return "", fmt.Errorf("图片 URL 为空")
	}
	coverURL = cleanURL(coverURL)
	if _, err := validateExternalURL(coverURL); err != nil {
		return "", err
	}
	req, err := http.NewRequest(http.MethodGet, coverURL, nil)
	if err != nil {
		return "", err
	}
	s.applyBrowserHeaders(req)
	if strings.Contains(coverURL, "javbus") {
		req.Header.Set("Referer", "https://www.javbus.com/")
	} else if strings.Contains(coverURL, "javdb") {
		req.Header.Set("Referer", "https://javdb.com/")
	}
	resp, err := s.getEffectiveHTTPClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("下载图片失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载图片返回异常状态码: %d", resp.StatusCode)
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if ct != "" && !strings.HasPrefix(ct, "image/") && !strings.Contains(ct, "octet-stream") {
		return "", fmt.Errorf("非图片内容类型: %s", ct)
	}
	ext := ".jpg"
	if parsed, err := url.Parse(coverURL); err == nil {
		if e := strings.ToLower(filepath.Ext(parsed.Path)); e == ".jpg" || e == ".jpeg" || e == ".png" || e == ".webp" {
			ext = e
		}
	}
	dataDir := s.cfg.App.DataDir
	if strings.TrimSpace(dataDir) == "" {
		dataDir = s.cfg.Cache.CacheDir
	}
	assetDir := filepath.Join(dataDir, "jav-assets", "media", media.ID)
	if err := os.MkdirAll(assetDir, 0o755); err != nil {
		return "", err
	}
	localPath := filepath.Join(assetDir, baseName+ext)
	tmpPath := localPath + ".tmp"
	file, err := os.Create(tmpPath)
	if err != nil {
		return "", fmt.Errorf("创建文件失败: %w", err)
	}
	if _, err := io.Copy(file, io.LimitReader(resp.Body, maxJavImageBytes)); err != nil {
		_ = file.Close()
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("保存图片失败: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := os.Rename(tmpPath, localPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return localPath, nil
}

// downloadCover 下载封面图到应用数据目录（独立于临时缓存，支持断网离线浏览）
func (s *AdultScraperService) downloadCover(media *model.Media, coverURL string) (string, error) {
	return s.downloadCoverWithName(media, coverURL, "poster")
}

// ==================== 辅助方法 ====================

// setAdultScraperHeaders 设置爬虫请求头（模拟浏览器）
// 注意：不要手动设置 Accept-Encoding，让 Go http.Transport 自动协商并透明解压 gzip！
func setAdultScraperHeaders(req *http.Request) {
	req.Header.Set("User-Agent", getRandomUserAgent())
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,ja;q=0.8,en;q=0.7")
	req.Header.Set("Connection", "keep-alive")
	req.Header.Set("Upgrade-Insecure-Requests", "1")
	req.Header.Set("Sec-Fetch-Dest", "document")
	req.Header.Set("Sec-Fetch-Mode", "navigate")
	req.Header.Set("Sec-Fetch-Site", "none")
	req.Header.Set("Sec-Fetch-User", "?1")
}

// applyBrowserHeaders 在 setAdultScraperHeaders 基础上追加站点 Cookie
// 会根据请求 URL 的 host 匹配配置中的对应站点 Cookie 自动注入
// 参考 mdcx：每个站点一个完整 Cookie 字符串（来自浏览器 F12 复制）
func (s *AdultScraperService) applyBrowserHeaders(req *http.Request) {
	setAdultScraperHeaders(req)
	if req == nil || req.URL == nil || s == nil || s.cfg == nil {
		return
	}
	cookie := s.lookupSiteCookie(req.URL.Host)
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
}

// lookupSiteCookie 根据域名返回对应站点的 Cookie 字符串（无匹配时返回空串）
func (s *AdultScraperService) lookupSiteCookie(host string) string {
	if s == nil || s.cfg == nil || host == "" {
		return ""
	}
	h := strings.ToLower(host)
	ac := &s.cfg.AdultScraper
	switch {
	case strings.Contains(h, "javbus"):
		return strings.TrimSpace(ac.CookieJavBus)
	case strings.Contains(h, "javdb"):
		return strings.TrimSpace(ac.CookieJavDB)
	case strings.Contains(h, "freejavbt"):
		return strings.TrimSpace(ac.CookieFreejavbt)
	case strings.Contains(h, "jav321"):
		return strings.TrimSpace(ac.CookieJav321)
	case strings.Contains(h, "dmm") || strings.Contains(h, "fanza"):
		return strings.TrimSpace(ac.CookieFanza)
	case strings.Contains(h, "mgstage"):
		return strings.TrimSpace(ac.CookieMGStage)
	case strings.Contains(h, "fc2hub"):
		return strings.TrimSpace(ac.CookieFC2Hub)
	}
	return ""
}

// IsAdultContent 判断媒体是否为成人内容（严格基于结构化番号解析，禁止用宽泛 "av" 子串误伤 Avatar/Travel/.avi）
func IsAdultContent(media *model.Media) bool {
	if media == nil {
		return false
	}
	if strings.TrimSpace(media.Num) != "" {
		return true
	}
	res := ParseCodeDetailed(media.FilePath, JavParseOptions{})
	return res.AutoBindable && res.CanonicalCode != ""
}
