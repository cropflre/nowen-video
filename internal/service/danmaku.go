package service

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"go.uber.org/zap"
)

// ErrDanmakuMagnetIgnored 表示评论包含磁力/电驴/迅雷下载链接，按策略忽略不作为弹幕展示。
var ErrDanmakuMagnetIgnored = errors.New("包含磁力链接的评论已自动忽略，不作为弹幕播放")

var (
	danmakuMagnetPattern     = regexp.MustCompile(`(?i)(?:magnet:\?|xt=urn:btih:|\bbtih:[0-9a-z]{20,40}\b|ed2k://|thunder://)`)
	danmakuBareInfoHashRegex = regexp.MustCompile(`(?i)(?:^|[\s:：/|(\[【,;，；])([0-9a-f]{40})(?:$|[\s/|)\]】.,;，。；])`)
	danmakuHexColorRegex     = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	danmakuDedupStripRegex   = regexp.MustCompile(`[\s~～!！?？.。·,，、;；:：'""“”‘’()（）\[\]【】]+`)
)

const (
	danmakuUnmatchedCooldown = 24 * time.Hour
	danmakuDedupWindowSec    = 3.0
)

// ContainsMagnetLink 检测评论文本是否包含磁力链接、电驴/迅雷链接或裸 40 位 BT infohash。
func ContainsMagnetLink(content string) bool {
	s := strings.TrimSpace(content)
	if s == "" {
		return false
	}
	return danmakuMagnetPattern.MatchString(s) || danmakuBareInfoHashRegex.MatchString(s)
}

const maxJavDBDanmakuChars = 200

var javdbPageNoisePattern = regexp.MustCompile("(?i)(?:\\.torrent\\b|JavDB\\s*公告|提交磁[鏈链]|(?:預設|预设)排序.*(?:文件|檔案)(?:大小|數|数))")

// isJavDBDanmakuText validates imported text and filters legacy rows before playback.
func isJavDBDanmakuText(content, author string) bool {
	length := utf8.RuneCountInString(content)
	return length >= 2 && length <= maxJavDBDanmakuChars &&
		!ContainsMagnetLink(content) && !javdbPageNoisePattern.MatchString(content) && !javdbPageNoisePattern.MatchString(author)
}

// JavDBShortReview is a browser-captured external short review.
type JavDBShortReview struct {
	ID      string  `json:"id"`
	Author  string  `json:"author"`
	Content string  `json:"content"`
	Rating  float64 `json:"rating"`
	Likes   int     `json:"likes"`
}

// DanmakuListResult 汇总返回给播放器的弹幕与绑定元信息。
type DanmakuListResult struct {
	Items         []model.DanmakuComment `json:"data"`
	Total         int                    `json:"total"`
	RawTotal      int                    `json:"raw_total"`
	Binding       *model.DanmakuBinding  `json:"binding,omitempty"`
	OffsetSeconds float64                `json:"offset_seconds"`
	AutoMatched   bool                   `json:"auto_matched"`
}

// BindDanmakuRequest 手动绑定外部弹幕分集请求。
type BindDanmakuRequest struct {
	ProviderID   string `json:"provider_id" binding:"required"`
	EpisodeID    string `json:"episode_id" binding:"required"`
	AnimeTitle   string `json:"anime_title"`
	EpisodeTitle string `json:"episode_title"`
}

// DanmakuService stores and lists bullet comments (external providers + XML + external reviews + local media comments + live danmaku).
type DanmakuService struct {
	danmakuRepo *repository.DanmakuRepo
	mediaRepo   *repository.MediaRepo
	seriesRepo  *repository.SeriesRepo
	commentRepo *repository.CommentRepo
	settingRepo *repository.SystemSettingRepo
	cfg         *config.Config
	logger      *zap.SugaredLogger

	matchLocksMu sync.Mutex
	matchLocks   map[string]*sync.Mutex
}

func NewDanmakuService(danmakuRepo *repository.DanmakuRepo, mediaRepo *repository.MediaRepo, logger *zap.SugaredLogger) *DanmakuService {
	return &DanmakuService{
		danmakuRepo: danmakuRepo,
		mediaRepo:   mediaRepo,
		logger:      logger,
		matchLocks:  make(map[string]*sync.Mutex),
	}
}

// SetCommentRepo 注入站内评论仓储，使播放弹幕可自动读取并融合影片详情页评论。
func (s *DanmakuService) SetCommentRepo(r *repository.CommentRepo) {
	if s != nil {
		s.commentRepo = r
	}
}

// SetSettingRepo 注入系统设置仓储，用于持久化外部弹幕源配置。
func (s *DanmakuService) SetSettingRepo(r *repository.SystemSettingRepo) {
	if s != nil {
		s.settingRepo = r
	}
}

// SetSeriesRepo 注入剧集仓储，用于分集匹配时读取剧集主标题与原名。
func (s *DanmakuService) SetSeriesRepo(r *repository.SeriesRepo) {
	if s != nil {
		s.seriesRepo = r
	}
}

// SetConfig 注入应用配置（复用网络代理等运行期设置）。
func (s *DanmakuService) SetConfig(cfg *config.Config) {
	if s != nil {
		s.cfg = cfg
	}
}

func (s *DanmakuService) lockForMedia(mediaID string) *sync.Mutex {
	s.matchLocksMu.Lock()
	defer s.matchLocksMu.Unlock()
	if s.matchLocks == nil {
		s.matchLocks = make(map[string]*sync.Mutex)
	}
	mu, ok := s.matchLocks[mediaID]
	if !ok {
		mu = &sync.Mutex{}
		s.matchLocks[mediaID] = mu
	}
	return mu
}

// ImportJavDBReviewsForMedia 按 mediaID 导入外部短评为弹幕（自动忽略含磁力链接的评论）。
func (s *DanmakuService) ImportJavDBReviewsForMedia(mediaID string, reviews []JavDBShortReview) (int, error) {
	mediaID = strings.TrimSpace(mediaID)
	if mediaID == "" || len(reviews) == 0 {
		return 0, nil
	}
	media, err := s.mediaRepo.FindByID(mediaID)
	if err != nil || media == nil || media.ID == "" {
		return 0, fmt.Errorf("未找到目标视频记录: %s", mediaID)
	}
	items := buildJavDBDanmaku(media, reviews)
	if len(items) == 0 {
		return 0, nil
	}
	if err := s.upsertImportedJavDB(media.ID, items); err != nil {
		return 0, err
	}
	return len(items), nil
}

func (s *DanmakuService) ImportJavDBReviewsForPath(videoPath string, reviews []JavDBShortReview) (mediaID string, imported int, err error) {
	videoPath = filepath.Clean(strings.TrimSpace(videoPath))
	if videoPath == "" {
		return "", 0, fmt.Errorf("视频路径为空")
	}
	if len(reviews) == 0 {
		return "", 0, nil
	}
	media, err := s.mediaRepo.FindByFilePath(videoPath)
	if err != nil || media == nil || media.ID == "" {
		return "", 0, fmt.Errorf("未在媒体库中找到该视频路径，请先扫描入库: %s", videoPath)
	}
	items := buildJavDBDanmaku(media, reviews)
	if len(items) == 0 {
		return media.ID, 0, nil
	}
	if err := s.upsertImportedJavDB(media.ID, items); err != nil {
		return "", 0, err
	}
	return media.ID, len(items), nil
}

// CreateLocalDanmaku 保存用户在播放器内实时发送的弹幕（自动拒绝磁力链接）。
func (s *DanmakuService) CreateLocalDanmaku(mediaID, author, content string, position float64, color string) (*model.DanmakuComment, error) {
	return s.CreateLocalDanmakuWithMode(mediaID, author, content, position, color, "scroll")
}

// CreateLocalDanmakuWithMode 支持指定滚动/顶部/底部模式保存实时弹幕。
func (s *DanmakuService) CreateLocalDanmakuWithMode(mediaID, author, content string, position float64, color, mode string) (*model.DanmakuComment, error) {
	mediaID = strings.TrimSpace(mediaID)
	content = strings.Join(strings.Fields(strings.TrimSpace(content)), " ")
	if mediaID == "" || content == "" {
		return nil, errors.New("弹幕内容不能为空")
	}
	if ContainsMagnetLink(content) {
		return nil, ErrDanmakuMagnetIgnored
	}
	if utf8.RuneCountInString(content) > 160 {
		runes := []rune(content)
		content = string(runes[:160])
	}
	if position < 0 {
		position = 0
	}
	color = strings.TrimSpace(color)
	if !danmakuHexColorRegex.MatchString(color) {
		color = "#ffffff"
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != "top" && mode != "bottom" {
		mode = "scroll"
	}
	now := time.Now()
	item := model.DanmakuComment{
		MediaID:    mediaID,
		Source:     "local",
		SourceID:   fmt.Sprintf("local-%d-%s", now.UnixNano(), javdbReviewHash(mediaID, author, content)),
		Author:     strings.TrimSpace(author),
		Content:    content,
		Position:   position,
		Color:      color,
		Mode:       mode,
		ImportedAt: now,
	}
	items := []model.DanmakuComment{item}
	if err := s.danmakuRepo.UpsertMany(items); err != nil {
		return nil, err
	}
	return &items[0], nil
}

// ListByMedia 保留原有签名向后兼容：仅读取本地缓存及融合评论，不触发远程匹配。
func (s *DanmakuService) ListByMedia(mediaID string, limit int) ([]model.DanmakuComment, error) {
	res, err := s.ListByMediaWithMeta(context.Background(), mediaID, limit, false)
	if err != nil {
		return nil, err
	}
	return res.Items, nil
}

// ListByMediaWithMeta 汇总可播放弹幕与绑定状态；当 autoMatch=true 时，若本地尚无绑定则按需自动匹配并持久化。
func (s *DanmakuService) ListByMediaWithMeta(ctx context.Context, mediaID string, limit int, autoMatch bool) (*DanmakuListResult, error) {
	settings := s.loadSettings()
	if limit <= 0 {
		limit = settings.MaxComments
	}
	if limit > 15000 {
		limit = 15000
	}

	var binding *model.DanmakuBinding
	if s.danmakuRepo != nil {
		binding, _ = s.danmakuRepo.GetBinding(mediaID)
	}

	autoMatched := false
	if autoMatch && (settings.AutoMatchOnPlay || settings.AutoScanSidecar) {
		needTry := binding == nil ||
			(binding.MatchType == "unmatched" && time.Since(binding.LastSyncedAt) > danmakuUnmatchedCooldown)
		if needTry {
			if matchedBinding, err := s.AutoMatchMedia(ctx, mediaID, false); err == nil && matchedBinding != nil {
				binding = matchedBinding
				autoMatched = matchedBinding.MatchType != "unmatched"
			}
		}
	}

	// 拉取全片缓存后再做时间分桶与均匀抽样，避免按 position ASC 截断丢失电影后半段弹幕
	fetchLimit := 15000
	if limit > fetchLimit {
		fetchLimit = limit
	}
	stored, err := s.danmakuRepo.ListByMedia(mediaID, fetchLimit)
	if err != nil {
		return nil, err
	}

	offsetSec := 0.0
	if binding != nil {
		offsetSec = binding.OffsetSeconds
	}

	blocked := make([]string, 0, len(settings.BlockKeywords))
	for _, kw := range settings.BlockKeywords {
		if kw = strings.ToLower(strings.TrimSpace(kw)); kw != "" {
			blocked = append(blocked, kw)
		}
	}

	result := make([]model.DanmakuComment, 0, len(stored))
	hasExternalTimeline := false
	for _, item := range stored {
		if isExternalSyncedDanmakuSource(item.Source) {
			hasExternalTimeline = true
			break
		}
	}
	includeReview := settings.ReviewDanmakuMode == ReviewDanmakuModeAlways ||
		(settings.ReviewDanmakuMode == ReviewDanmakuModeFallback && !hasExternalTimeline)

	for _, item := range stored {
		if item.Source == "douban" && !includeReview {
			continue
		}
		content := strings.TrimSpace(item.Content)
		if content == "" || ContainsMagnetLink(content) ||
			(item.Source == "javdb" && !isJavDBDanmakuText(content, item.Author)) {
			continue
		}
		if matchesDanmakuBlockKeyword(content, blocked) {
			continue
		}
		item.Content = content
		if isExternalSyncedDanmakuSource(item.Source) && offsetSec != 0 {
			item.Position += offsetSec
			if item.Position < 0 {
				item.Position = 0
			}
		}
		result = append(result, item)
	}

	// 读取站内影片评论（comments 表）作为补充/降级弹幕源，同样自动过滤含磁力链接评论
	if includeReview && s.commentRepo != nil {
		comments, _, cErr := s.commentRepo.ListByMedia(mediaID, 1, 100)
		if cErr == nil && len(comments) > 0 {
			var media *model.Media
			if s.mediaRepo != nil {
				media, _ = s.mediaRepo.FindByID(mediaID)
			}
			validComments := make([]model.Comment, 0, len(comments))
			for _, c := range comments {
				text := strings.Join(strings.Fields(strings.TrimSpace(c.Content)), " ")
				if text == "" || ContainsMagnetLink(text) || matchesDanmakuBlockKeyword(text, blocked) {
					continue
				}
				c.Content = text
				validComments = append(validComments, c)
			}
			if len(validComments) > 0 {
				start, step := danmakuTimelineWindow(media, len(validComments))
				for idx, c := range validComments {
					author := strings.TrimSpace(c.User.Username)
					text := c.Content
					if utf8.RuneCountInString(text) > 120 {
						text = string([]rune(text)[:120]) + "…"
					}
					result = append(result, model.DanmakuComment{
						ID:         "comment-" + c.ID,
						MediaID:    mediaID,
						Source:     "comment",
						SourceID:   "comment-" + c.ID,
						Author:     author,
						Content:    text,
						Rating:     c.Rating,
						Position:   start + float64(idx)*step,
						Color:      colorForCommentRating(c.Rating),
						Mode:       "scroll",
						ImportedAt: c.CreatedAt,
						CreatedAt:  c.CreatedAt,
					})
				}
			}
		}
	}

	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Position == result[j].Position {
			return danmakuSourcePriority(result[i].Source) < danmakuSourcePriority(result[j].Source)
		}
		return result[i].Position < result[j].Position
	})

	rawTotal := len(result)
	result = deduplicateDanmakuWindow(result, danmakuDedupWindowSec)
	if settings.MaxPerFiveSec > 0 && len(result) > 200 {
		result = downsampleDanmakuByBucket(result, 5.0, settings.MaxPerFiveSec)
	}
	if len(result) > limit {
		result = downsampleDanmakuUniform(result, limit)
	}

	return &DanmakuListResult{
		Items:         result,
		Total:         len(result),
		RawTotal:      rawTotal,
		Binding:       binding,
		OffsetSeconds: offsetSec,
		AutoMatched:   autoMatched,
	}, nil
}

// ==================== 外部匹配 / 搜索 / 绑定 / XML ====================

// AutoMatchMedia 按顺序尝试：1) 本地同级 XML 侧挂；2) 启用的上游弹幕源自动匹配（先 Hash 后片名/季集）。
func (s *DanmakuService) AutoMatchMedia(ctx context.Context, mediaID string, force bool) (*model.DanmakuBinding, error) {
	mediaID = strings.TrimSpace(mediaID)
	if mediaID == "" {
		return nil, errors.New("media_id 不能为空")
	}
	mu := s.lockForMedia(mediaID)
	mu.Lock()
	defer mu.Unlock()

	settings := s.loadSettings()
	existing, _ := s.danmakuRepo.GetBinding(mediaID)
	if !force && existing != nil {
		if existing.MatchType != "unmatched" {
			return existing, nil
		}
		if time.Since(existing.LastSyncedAt) <= danmakuUnmatchedCooldown {
			return existing, nil
		}
	}

	media, err := s.mediaRepo.FindByID(mediaID)
	if err != nil || media == nil || media.ID == "" {
		return nil, fmt.Errorf("未找到影片: %s", mediaID)
	}

	preserveOffset := 0.0
	if existing != nil {
		preserveOffset = existing.OffsetSeconds
	}

	// 1. 优先检查视频同级 XML 侧挂文件（零网络开销、100% 精准）
	if settings.AutoScanSidecar {
		if sidecarPath := findSidecarDanmakuXML(media); sidecarPath != "" {
			if rawXML, rErr := os.ReadFile(sidecarPath); rErr == nil {
				if parsed, pErr := ParseBilibiliXML(rawXML); pErr == nil && len(parsed) > 0 {
					models := buildExternalDanmakuModels(media.ID, "xml", "sidecar", parsed)
					if err := s.danmakuRepo.ReplaceExternalComments(media.ID, models); err != nil {
						return nil, err
					}
					binding := &model.DanmakuBinding{
						MediaID:       media.ID,
						ProviderID:    "xml",
						ProviderName:  "本地侧挂 XML",
						EpisodeID:     filepath.Base(sidecarPath),
						AnimeTitle:    media.Title,
						EpisodeTitle:  filepath.Base(sidecarPath),
						OffsetSeconds: preserveOffset,
						MatchType:     "xml_sidecar",
						CommentCount:  len(models),
						LastSyncedAt:  time.Now(),
					}
					if err := s.danmakuRepo.UpsertBinding(binding); err != nil {
						return nil, err
					}
					return binding, nil
				}
			}
		}
	}

	// 若未开启自动远程匹配且非手动 force，直接返回
	if !force && !settings.AutoMatchOnPlay {
		return existing, nil
	}

	enabledProviders := make([]DanmakuProviderConfig, 0, len(settings.Providers))
	for _, p := range settings.Providers {
		if p.Enabled && p.BaseURL != "" {
			enabledProviders = append(enabledProviders, p)
		}
	}
	builtinEnabled := settings.IsBuiltinEnabled()
	if len(enabledProviders) == 0 && !builtinEnabled {
		if force {
			return nil, errors.New("未启用外部弹幕源且已关闭内置直采源，请在设置中开启")
		}
		return existing, nil
	}

	var series *model.Series
	if media.SeriesID != "" && s.seriesRepo != nil {
		series, _ = s.seriesRepo.FindByID(media.SeriesID)
	}

	fileHash, fileSize, fileName := computeDanmakuFileHash(media)
	keywords, episodeHint := buildMediaSearchKeywords(media, series)
	durationSec := int(media.Duration)
	if durationSec <= 0 && media.Runtime > 0 {
		durationSec = media.Runtime * 60
	}

	var matched *danmakuMatchCandidate
	for _, p := range enabledProviders {
		switch p.Type {
		case DanmakuProviderTypeWebhook:
			seriesName := ""
			if series != nil {
				seriesName = series.Title
			}
			kw := media.Title
			if len(keywords) > 0 {
				kw = keywords[0]
			}
			comments, wErr := fetchWebhookDanmaku(ctx, p, s.cfg, webhookDanmakuRequest{
				Title:      media.Title,
				OrigTitle:  media.OrigTitle,
				SeriesName: seriesName,
				Year:       media.Year,
				MediaType:  media.MediaType,
				Season:     media.SeasonNum,
				Episode:    media.EpisodeNum,
				Duration:   durationSec,
				TMDbID:     media.TMDbID,
				IMDbID:     media.IMDbID,
				DoubanID:   media.DoubanID,
				BangumiID:  media.BangumiID,
				Keyword:    kw,
			})
			if wErr == nil && len(comments) > 0 {
				matched = &danmakuMatchCandidate{
					ProviderID:        p.ID,
					ProviderName:      p.Name,
					Source:            "webhook",
					EpisodeID:         kw,
					AnimeTitle:        media.Title,
					EpisodeTitle:      media.EpisodeTitle,
					MatchType:         "webhook",
					PreloadedComments: comments,
				}
			}
		default:
			client := newDanDanPlayV2Client(p, s.cfg)
			// 先尝试文件 Hash + 文件名精准匹配（仅对本地视频文件）
			if fileHash != "" && fileName != "" {
				if items, isMatched, mErr := client.MatchByFile(ctx, fileName, fileHash, fileSize, durationSec); mErr == nil && isMatched && len(items) > 0 {
					first := items[0]
					epID := strings.TrimSpace(first.EpisodeID.String())
					if epID != "" && epID != "0" {
						matched = &danmakuMatchCandidate{
							ProviderID:   p.ID,
							ProviderName: p.Name,
							Source:       "dandanplay",
							EpisodeID:    epID,
							AnimeTitle:   strings.TrimSpace(first.AnimeTitle),
							EpisodeTitle: strings.TrimSpace(first.EpisodeTitle),
							MatchType:    "auto_hash",
							Score:        100,
						}
					}
				}
			}
			// 降级：按片名/剧集名 + 集号搜索并打分选最佳分集
			if matched == nil {
				for _, kw := range keywords {
					animes, sErr := client.SearchEpisodes(ctx, kw, episodeHint)
					if sErr != nil || len(animes) == 0 {
						continue
					}
					if cand := pickBestEpisodeCandidate(media, series, animes); cand != nil {
						matched = cand
						break
					}
				}
			}
		}
		if matched != nil {
			break
		}
	}

	// 用户自定义源未配置或未命中时，自动走开箱内置三平台（B站 / 腾讯视频 / 爱奇艺）零配置直采
	if matched == nil && builtinEnabled {
		if cand, raw := s.autoMatchBuiltinProviders(ctx, media, series, keywords, durationSec); cand != nil && len(raw) > 0 {
			cand.PreloadedComments = raw
			matched = cand
		}
	}

	if matched == nil {
		// 仅当之前没有有效绑定时记录 unmatched 冷却标记，避免覆盖用户已手动绑定的源
		if existing == nil || existing.MatchType == "unmatched" {
			unmatchedBinding := &model.DanmakuBinding{
				MediaID:       media.ID,
				OffsetSeconds: preserveOffset,
				MatchType:     "unmatched",
				LastSyncedAt:  time.Now(),
			}
			_ = s.danmakuRepo.UpsertBinding(unmatchedBinding)
			if force {
				return unmatchedBinding, errors.New("所有已启用弹幕源均未自动匹配到结果，请尝试手动搜索绑定")
			}
			return unmatchedBinding, nil
		}
		if force {
			return existing, errors.New("未找到新的自动匹配结果，已保留当前绑定")
		}
		return existing, nil
	}

	// 拉取弹幕并落库
	rawComments := matched.PreloadedComments
	if rawComments == nil {
		provider, ok := findProviderByID(settings.Providers, matched.ProviderID)
		if !ok {
			return nil, errors.New("匹配到的弹幕源配置不存在")
		}
		client := newDanDanPlayV2Client(provider, s.cfg)
		fetched, fErr := client.FetchComments(ctx, matched.EpisodeID)
		if fErr != nil {
			return nil, fmt.Errorf("拉取弹幕失败: %w", fErr)
		}
		rawComments = fetched
	}

	models := buildExternalDanmakuModels(media.ID, matched.Source, matched.ProviderID+":"+matched.EpisodeID, rawComments)
	if err := s.danmakuRepo.ReplaceExternalComments(media.ID, models); err != nil {
		return nil, err
	}

	binding := &model.DanmakuBinding{
		MediaID:       media.ID,
		ProviderID:    matched.ProviderID,
		ProviderName:  matched.ProviderName,
		EpisodeID:     matched.EpisodeID,
		AnimeTitle:    matched.AnimeTitle,
		EpisodeTitle:  matched.EpisodeTitle,
		OffsetSeconds: preserveOffset,
		MatchType:     matched.MatchType,
		CommentCount:  len(models),
		LastSyncedAt:  time.Now(),
	}
	if err := s.danmakuRepo.UpsertBinding(binding); err != nil {
		return nil, err
	}
	return binding, nil
}

// SearchExternal 在启用的外部弹幕源与内置免配置源中按关键字搜索候选作品及分集列表。
func (s *DanmakuService) SearchExternal(ctx context.Context, keyword, episode, providerID string) ([]DanmakuSearchAnime, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, errors.New("请输入搜索关键词")
	}
	settings := s.loadSettings()
	targets := make([]DanmakuProviderConfig, 0, len(settings.Providers))
	for _, p := range settings.Providers {
		if !p.Enabled || p.BaseURL == "" {
			continue
		}
		if p.Type != DanmakuProviderTypeDanDanPlayV2 {
			continue
		}
		if providerID != "" && p.ID != providerID {
			continue
		}
		targets = append(targets, p)
	}
	useBuiltin := settings.IsBuiltinEnabled() && (providerID == "" || isBuiltinProviderID(providerID))
	if len(targets) == 0 && !useBuiltin {
		return nil, errors.New("当前没有可用的弹幕搜索源，请先在系统设置中开启内置源或添加自定义源")
	}

	results := make([]DanmakuSearchAnime, 0)
	var lastErr error
	for _, p := range targets {
		client := newDanDanPlayV2Client(p, s.cfg)
		animes, err := client.SearchEpisodes(ctx, keyword, episode)
		if err != nil {
			lastErr = err
			if s.logger != nil {
				s.logger.Debugf("弹幕源 %s 搜索失败: %v", p.Name, err)
			}
			continue
		}
		results = append(results, animes...)
	}
	if useBuiltin {
		builtinID := ""
		if isBuiltinProviderID(providerID) {
			builtinID = providerID
		}
		results = append(results, s.searchBuiltinProviders(ctx, keyword, builtinID, false)...)
	}
	if len(results) == 0 && lastErr != nil {
		return nil, fmt.Errorf("搜索弹幕失败: %w", lastErr)
	}
	return results, nil
}

// BindEpisode 手动绑定某部影片到指定外部源或内置源分集并立即拉取入库。
func (s *DanmakuService) BindEpisode(ctx context.Context, mediaID string, req BindDanmakuRequest) (*model.DanmakuBinding, error) {
	mediaID = strings.TrimSpace(mediaID)
	if mediaID == "" {
		return nil, errors.New("media_id 不能为空")
	}
	media, err := s.mediaRepo.FindByID(mediaID)
	if err != nil || media == nil || media.ID == "" {
		return nil, fmt.Errorf("未找到影片: %s", mediaID)
	}

	durationSec := int(media.Duration)
	if durationSec <= 0 && media.Runtime > 0 {
		durationSec = media.Runtime * 60
	}

	var (
		rawComments  []DanmakuRawComment
		source       = "dandanplay"
		providerID   = strings.TrimSpace(req.ProviderID)
		providerName string
	)
	if isBuiltinProviderID(providerID) {
		fetched, fErr := s.fetchBuiltinComments(ctx, providerID, req.EpisodeID, durationSec)
		if fErr != nil {
			return nil, fErr
		}
		rawComments = fetched
		source = "builtin"
		providerName = builtinProviderDisplayName(providerID)
	} else {
		settings := s.loadSettings()
		provider, ok := findProviderByID(settings.Providers, providerID)
		if !ok {
			return nil, errors.New("目标弹幕源不存在或已删除")
		}
		client := newDanDanPlayV2Client(provider, s.cfg)
		fetched, fErr := client.FetchComments(ctx, req.EpisodeID)
		if fErr != nil {
			return nil, fErr
		}
		rawComments = fetched
		providerID = provider.ID
		providerName = provider.Name
	}

	models := buildExternalDanmakuModels(media.ID, source, providerID+":"+req.EpisodeID, rawComments)
	if err := s.danmakuRepo.ReplaceExternalComments(media.ID, models); err != nil {
		return nil, err
	}

	preserveOffset := 0.0
	if existing, _ := s.danmakuRepo.GetBinding(media.ID); existing != nil {
		preserveOffset = existing.OffsetSeconds
	}
	binding := &model.DanmakuBinding{
		MediaID:       media.ID,
		ProviderID:    providerID,
		ProviderName:  providerName,
		EpisodeID:     strings.TrimSpace(req.EpisodeID),
		AnimeTitle:    strings.TrimSpace(req.AnimeTitle),
		EpisodeTitle:  strings.TrimSpace(req.EpisodeTitle),
		OffsetSeconds: preserveOffset,
		MatchType:     "manual",
		CommentCount:  len(models),
		LastSyncedAt:  time.Now(),
	}
	if err := s.danmakuRepo.UpsertBinding(binding); err != nil {
		return nil, err
	}
	return binding, nil
}

// UpdateOffset 更新某部影片的弹幕时间轴偏移量（范围 -3600 ~ +3600 秒）。
func (s *DanmakuService) UpdateOffset(mediaID string, offsetSeconds float64) (*model.DanmakuBinding, error) {
	mediaID = strings.TrimSpace(mediaID)
	if mediaID == "" {
		return nil, errors.New("media_id 不能为空")
	}
	if offsetSeconds < -3600 {
		offsetSeconds = -3600
	}
	if offsetSeconds > 3600 {
		offsetSeconds = 3600
	}
	return s.danmakuRepo.UpdateBindingOffset(mediaID, offsetSeconds)
}

// ImportXML 手动导入标准 B站 XML 弹幕文件并落库绑定。
func (s *DanmakuService) ImportXML(mediaID, filename string, xmlData []byte) (*model.DanmakuBinding, error) {
	mediaID = strings.TrimSpace(mediaID)
	if mediaID == "" {
		return nil, errors.New("media_id 不能为空")
	}
	media, err := s.mediaRepo.FindByID(mediaID)
	if err != nil || media == nil || media.ID == "" {
		return nil, fmt.Errorf("未找到影片: %s", mediaID)
	}
	parsed, err := ParseBilibiliXML(xmlData)
	if err != nil {
		return nil, err
	}
	models := buildExternalDanmakuModels(media.ID, "xml", "upload", parsed)
	if len(models) == 0 {
		return nil, errors.New("XML 中没有可导入的有效弹幕")
	}
	if err := s.danmakuRepo.ReplaceExternalComments(media.ID, models); err != nil {
		return nil, err
	}
	preserveOffset := 0.0
	if existing, _ := s.danmakuRepo.GetBinding(media.ID); existing != nil {
		preserveOffset = existing.OffsetSeconds
	}
	name := strings.TrimSpace(filepath.Base(filename))
	if name == "" || name == "." {
		name = "imported.xml"
	}
	binding := &model.DanmakuBinding{
		MediaID:       media.ID,
		ProviderID:    "xml",
		ProviderName:  "导入 XML",
		EpisodeID:     name,
		AnimeTitle:    media.Title,
		EpisodeTitle:  name,
		OffsetSeconds: preserveOffset,
		MatchType:     "xml_upload",
		CommentCount:  len(models),
		LastSyncedAt:  time.Now(),
	}
	if err := s.danmakuRepo.UpsertBinding(binding); err != nil {
		return nil, err
	}
	return binding, nil
}

// ExportXML 导出影片当前弹幕为标准 B站 XML。
func (s *DanmakuService) ExportXML(ctx context.Context, mediaID string) (filename string, data []byte, err error) {
	res, err := s.ListByMediaWithMeta(ctx, mediaID, 15000, false)
	if err != nil {
		return "", nil, err
	}
	name := mediaID
	if s.mediaRepo != nil {
		if media, mErr := s.mediaRepo.FindByID(mediaID); mErr == nil && media != nil && strings.TrimSpace(media.Title) != "" {
			name = sanitizeExportFilename(media.Title)
		}
	}
	return name + ".danmaku.xml", ExportBilibiliXML(res.Items), nil
}

// ClearExternal 解绑并清空外部弹幕缓存（保留用户实时弹幕与 JavDB 短评）。
func (s *DanmakuService) ClearExternal(mediaID string) error {
	if err := s.danmakuRepo.DeleteExternalByMedia(mediaID); err != nil {
		return err
	}
	return s.danmakuRepo.DeleteBinding(mediaID)
}

// TestDanmakuProvider 测试单个弹幕源配置连通性。
func (s *DanmakuService) TestDanmakuProvider(ctx context.Context, input DanmakuProviderInput) (DanmakuProviderTestResult, error) {
	p, err := s.resolveProviderForTest(input)
	if err != nil {
		return DanmakuProviderTestResult{OK: false, Message: err.Error()}, err
	}
	if p.Type == DanmakuProviderTypeWebhook {
		return pingWebhookDanmaku(ctx, p, s.cfg), nil
	}
	client := newDanDanPlayV2Client(p, s.cfg)
	return client.Ping(ctx), nil
}

// ==================== 去重 / 屏蔽 / 均匀采样辅助函数 ====================

func findProviderByID(providers []DanmakuProviderConfig, id string) (DanmakuProviderConfig, bool) {
	for _, p := range providers {
		if p.ID == id {
			return p, true
		}
	}
	return DanmakuProviderConfig{}, false
}

func isExternalSyncedDanmakuSource(source string) bool {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "dandanplay", "xml", "webhook", "browser", "builtin":
		return true
	default:
		return false
	}
}

func danmakuSourcePriority(source string) int {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "local":
		return 0
	case "comment":
		return 1
	case "javdb":
		return 2
	case "douban":
		return 3
	case "xml":
		return 4
	case "browser":
		return 5
	case "dandanplay":
		return 6
	case "builtin":
		return 7
	default:
		return 8
	}
}

func matchesDanmakuBlockKeyword(content string, lowerKeywords []string) bool {
	if len(lowerKeywords) == 0 {
		return false
	}
	lower := strings.ToLower(content)
	for _, kw := range lowerKeywords {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

// deduplicateDanmakuWindow 对已按 Position 升序排列的弹幕在短时间窗内做归一化去重。
// 保留不同时间点出现的相同热梗（如整集多处刷“哈哈哈”），同时合并多源同一时刻的重复弹幕。
func deduplicateDanmakuWindow(sorted []model.DanmakuComment, windowSec float64) []model.DanmakuComment {
	if len(sorted) <= 1 {
		return sorted
	}
	out := make([]model.DanmakuComment, 0, len(sorted))
	lastSeen := make(map[string]float64, len(sorted)/2)
	for _, item := range sorted {
		key := strings.ToLower(danmakuDedupStripRegex.ReplaceAllString(item.Content, ""))
		if key == "" {
			key = strings.ToLower(strings.TrimSpace(item.Content))
		}
		if prevPos, ok := lastSeen[key]; ok {
			// 本地与外部之间如果完全同文且在短窗内，或同为评论/短评（无精确时间戳）则去重
			if item.Position-prevPos <= windowSec || (!isExternalSyncedDanmakuSource(item.Source) && item.Source != "local") {
				continue
			}
		}
		lastSeen[key] = item.Position
		out = append(out, item)
	}
	return out
}

// downsampleDanmakuByBucket 按时间桶限制弹幕密度，优先保留用户实时弹幕（local）与高赞弹幕。
func downsampleDanmakuByBucket(sorted []model.DanmakuComment, bucketSec float64, maxPerBucket int) []model.DanmakuComment {
	if maxPerBucket <= 0 || bucketSec <= 0 || len(sorted) == 0 {
		return sorted
	}
	out := make([]model.DanmakuComment, 0, len(sorted))
	i := 0
	for i < len(sorted) {
		bucketIdx := int(sorted[i].Position / bucketSec)
		j := i + 1
		for j < len(sorted) && int(sorted[j].Position/bucketSec) == bucketIdx {
			j++
		}
		chunk := sorted[i:j]
		if len(chunk) <= maxPerBucket {
			out = append(out, chunk...)
		} else {
			// 优先保留本地/评论弹幕，其余按点赞和均匀步长抽样
			pinned := make([]model.DanmakuComment, 0, 4)
			rest := make([]model.DanmakuComment, 0, len(chunk))
			for _, item := range chunk {
				if item.Source == "local" || item.Source == "comment" {
					pinned = append(pinned, item)
				} else {
					rest = append(rest, item)
				}
			}
			out = append(out, pinned...)
			remain := maxPerBucket - len(pinned)
			if remain > 0 && len(rest) > 0 {
				if len(rest) <= remain {
					out = append(out, rest...)
				} else {
					step := float64(len(rest)) / float64(remain)
					for k := 0; k < remain; k++ {
						idx := int(float64(k) * step)
						if idx >= len(rest) {
							idx = len(rest) - 1
						}
						out = append(out, rest[idx])
					}
				}
			}
		}
		i = j
	}
	sort.SliceStable(out, func(a, b int) bool {
		return out[a].Position < out[b].Position
	})
	return out
}

// downsampleDanmakuUniform 当总数仍超过 limit 时按整片均匀抽样（不截断片尾），优先保留 local 弹幕。
func downsampleDanmakuUniform(sorted []model.DanmakuComment, limit int) []model.DanmakuComment {
	if len(sorted) <= limit || limit <= 0 {
		return sorted
	}
	pinned := make([]model.DanmakuComment, 0, 16)
	rest := make([]model.DanmakuComment, 0, len(sorted))
	for _, item := range sorted {
		if item.Source == "local" {
			pinned = append(pinned, item)
		} else {
			rest = append(rest, item)
		}
	}
	if len(pinned) >= limit {
		return pinned[:limit]
	}
	remain := limit - len(pinned)
	out := make([]model.DanmakuComment, 0, limit)
	out = append(out, pinned...)
	step := float64(len(rest)) / float64(remain)
	for k := 0; k < remain; k++ {
		idx := int(float64(k) * step)
		if idx >= len(rest) {
			idx = len(rest) - 1
		}
		out = append(out, rest[idx])
	}
	sort.SliceStable(out, func(a, b int) bool {
		return out[a].Position < out[b].Position
	})
	return out
}

func sanitizeExportFilename(name string) string {
	cleaned := strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|', '\n', '\r':
			return '_'
		default:
			return r
		}
	}, strings.TrimSpace(name))
	if cleaned == "" {
		return "danmaku"
	}
	return cleaned
}

func danmakuTimelineWindow(media *model.Media, count int) (start, step float64) {
	duration := 0.0
	if media != nil {
		duration = media.Duration
		if duration <= 0 && media.Runtime > 0 {
			duration = float64(media.Runtime * 60)
		}
	}
	if duration <= 0 {
		duration = 1800
	}
	start = 4.0
	if duration < 20 {
		start = 1.0
	}
	maxSpan := duration * 0.92
	end := maxSpan
	// 仅在评论数很少（< 20）时收窄跨度，避免两小时片长导致每条弹幕间隔几十分钟看不到；
	// 评论数 >= 20 时均匀铺满整部影片（92% 片长），避免 100 条弹幕全挤在片头。
	if count < 20 {
		preferredSpan := float64(count) * 25.0
		if preferredSpan < 90 {
			preferredSpan = 90
		}
		if preferredSpan < end {
			end = preferredSpan
		}
	}
	if end < start+15 {
		end = start + 15
	}
	step = (end - start) / float64(count+1)
	if step < 2.0 {
		step = 2.0
	}
	return start, step
}

func buildJavDBDanmaku(media *model.Media, reviews []JavDBShortReview) []model.DanmakuComment {
	filtered := make([]JavDBShortReview, 0, len(reviews))
	seen := map[string]struct{}{}
	for _, review := range reviews {
		content := strings.Join(strings.Fields(strings.TrimSpace(review.Content)), " ")
		if !isJavDBDanmakuText(content, review.Author) {
			continue
		}
		sourceID := strings.TrimSpace(review.ID)
		if sourceID == "" {
			sourceID = javdbReviewHash(media.ID, review.Author, content)
		}
		if _, ok := seen[sourceID]; ok {
			continue
		}
		seen[sourceID] = struct{}{}
		review.ID = scopedJavDBReviewID(media.ID, sourceID)
		review.Content = content
		filtered = append(filtered, review)
	}
	if len(filtered) == 0 {
		return nil
	}

	start, step := danmakuTimelineWindow(media, len(filtered))
	now := time.Now()
	items := make([]model.DanmakuComment, 0, len(filtered))
	for i, review := range filtered {
		items = append(items, model.DanmakuComment{
			MediaID:    media.ID,
			Source:     "javdb",
			SourceID:   review.ID,
			Author:     strings.TrimSpace(review.Author),
			Content:    review.Content,
			Rating:     review.Rating,
			Likes:      review.Likes,
			Position:   start + float64(i)*step,
			Color:      colorForJavDBRating(review.Rating),
			Mode:       "scroll",
			ImportedAt: now,
		})
	}
	return items
}

func javdbReviewHash(parts ...string) string {
	h := sha1.New()
	for _, part := range parts {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{0})
	}
	return "javdb-" + hex.EncodeToString(h.Sum(nil))[:16]
}

func colorForJavDBRating(rating float64) string {
	switch {
	case rating >= 4.5:
		return "#ffd166"
	case rating >= 3.5:
		return "#ffffff"
	case rating > 0:
		return "#b8c2cc"
	default:
		return "#ffffff"
	}
}

func colorForCommentRating(rating float64) string {
	// 站内评论为 0-10 分制
	switch {
	case rating >= 8.5:
		return "#ffd166"
	case rating >= 6.5:
		return "#ffffff"
	case rating > 0:
		return "#b8c2cc"
	default:
		return "#a5f3fc"
	}
}
