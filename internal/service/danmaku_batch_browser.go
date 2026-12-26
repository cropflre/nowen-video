package service

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nowen-video/nowen-video/internal/model"
)

const danmakuBatchPoliteInterval = 500 * time.Millisecond

// DanmakuBatchItemResult 单部影片批量匹配结果。
type DanmakuBatchItemResult struct {
	MediaID      string `json:"media_id"`
	Title        string `json:"title"`
	SeasonNum    int    `json:"season_num,omitempty"`
	EpisodeNum   int    `json:"episode_num,omitempty"`
	Status       string `json:"status"` // matched / skipped / failed
	ProviderName string `json:"provider_name,omitempty"`
	MatchType    string `json:"match_type,omitempty"`
	CommentCount int    `json:"comment_count"`
	Error        string `json:"error,omitempty"`
}

// DanmakuBatchResult 整季/批量匹配弹幕汇总结果。
type DanmakuBatchResult struct {
	Total   int                      `json:"total"`
	Matched int                      `json:"matched"`
	Skipped int                      `json:"skipped"`
	Failed  int                      `json:"failed"`
	Items   []DanmakuBatchItemResult `json:"items"`
}

// BatchMatchSeries 按剧集 ID 批量预匹配该剧所有分集弹幕（带礼貌速率限制，防打挂上游）。
func (s *DanmakuService) BatchMatchSeries(ctx context.Context, seriesID string, force bool) (*DanmakuBatchResult, error) {
	seriesID = strings.TrimSpace(seriesID)
	if seriesID == "" {
		return nil, errors.New("series_id 不能为空")
	}
	episodes, err := s.mediaRepo.ListBySeriesID(seriesID)
	if err != nil {
		return nil, fmt.Errorf("查询剧集分集失败: %w", err)
	}
	if len(episodes) == 0 {
		return &DanmakuBatchResult{Items: []DanmakuBatchItemResult{}}, nil
	}
	return s.batchMatchMediaList(ctx, episodes, force)
}

// BatchMatchMediaIDs 按指定 mediaIDs 批量预匹配弹幕（单次上限 200 部）。
func (s *DanmakuService) BatchMatchMediaIDs(ctx context.Context, mediaIDs []string, force bool) (*DanmakuBatchResult, error) {
	if len(mediaIDs) == 0 {
		return nil, errors.New("请提供至少一个影片 ID")
	}
	if len(mediaIDs) > 200 {
		mediaIDs = mediaIDs[:200]
	}
	list := make([]model.Media, 0, len(mediaIDs))
	seen := make(map[string]struct{}, len(mediaIDs))
	for _, rawID := range mediaIDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		m, err := s.mediaRepo.FindByID(id)
		if err != nil || m == nil || m.ID == "" {
			continue
		}
		list = append(list, *m)
	}
	return s.batchMatchMediaList(ctx, list, force)
}

func (s *DanmakuService) batchMatchMediaList(ctx context.Context, list []model.Media, force bool) (*DanmakuBatchResult, error) {
	res := &DanmakuBatchResult{
		Total: len(list),
		Items: make([]DanmakuBatchItemResult, 0, len(list)),
	}
	remoteCalls := 0
	for _, media := range list {
		if ctx.Err() != nil {
			break
		}
		item := DanmakuBatchItemResult{
			MediaID:    media.ID,
			Title:      media.Title,
			SeasonNum:  media.SeasonNum,
			EpisodeNum: media.EpisodeNum,
		}

		// 非 force 时跳过已有有效绑定的分集
		if !force {
			if existing, _ := s.danmakuRepo.GetBinding(media.ID); existing != nil &&
				existing.MatchType != "" && existing.MatchType != "unmatched" && existing.MatchType != "manual_offset" {
				item.Status = "skipped"
				item.ProviderName = existing.ProviderName
				item.MatchType = existing.MatchType
				item.CommentCount = existing.CommentCount
				res.Skipped++
				res.Items = append(res.Items, item)
				continue
			}
		}

		// 连续发起远程匹配时做礼貌间隔，避免触发上游限流
		if remoteCalls > 0 {
			timer := time.NewTimer(danmakuBatchPoliteInterval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return res, nil
			case <-timer.C:
			}
		}

		binding, err := s.AutoMatchMedia(ctx, media.ID, true)
		if binding == nil || binding.MatchType != "xml_sidecar" {
			remoteCalls++
		}
		if err != nil || binding == nil || binding.MatchType == "unmatched" {
			item.Status = "failed"
			if err != nil {
				item.Error = err.Error()
			} else {
				item.Error = "未匹配到外部弹幕"
			}
			res.Failed++
		} else {
			item.Status = "matched"
			item.ProviderName = binding.ProviderName
			item.MatchType = binding.MatchType
			item.CommentCount = binding.CommentCount
			res.Matched++
		}
		res.Items = append(res.Items, item)
	}
	return res, nil
}

// ==================== 浏览器扩展通用弹幕直采 & 豆瓣短评降级 ====================

// BrowserDanmakuMediaItem 返回给浏览器扩展的媒体库搜索项。
type BrowserDanmakuMediaItem struct {
	MediaID      string `json:"media_id"`
	Title        string `json:"title"`
	OrigTitle    string `json:"orig_title,omitempty"`
	SeriesTitle  string `json:"series_title,omitempty"`
	Year         int    `json:"year,omitempty"`
	MediaType    string `json:"media_type"`
	SeasonNum    int    `json:"season_num,omitempty"`
	EpisodeNum   int    `json:"episode_num,omitempty"`
	DanmakuCount int64  `json:"danmaku_count"`
	BindingTitle string `json:"binding_title,omitempty"`
	BindingType  string `json:"binding_type,omitempty"`
}

// BrowserDanmakuCommentInput 浏览器扩展提交的单条时间轴弹幕。
type BrowserDanmakuCommentInput struct {
	ID       string  `json:"id,omitempty"`
	Position float64 `json:"position"`
	Content  string  `json:"content"`
	Color    string  `json:"color,omitempty"`
	Mode     string  `json:"mode,omitempty"` // scroll / top / bottom
	Author   string  `json:"author,omitempty"`
	Likes    int     `json:"likes,omitempty"`
}

// BrowserReviewInput 浏览器扩展提交的单条外部短评（如豆瓣短评，按片长均匀分布为弹幕）。
type BrowserReviewInput struct {
	ID      string  `json:"id,omitempty"`
	Author  string  `json:"author,omitempty"`
	Content string  `json:"content"`
	Rating  float64 `json:"rating,omitempty"` // 1-5 星或 0-10 分制
	Likes   int     `json:"likes,omitempty"`
}

// BrowserDanmakuImportRequest 浏览器扩展回填弹幕/短评请求。
type BrowserDanmakuImportRequest struct {
	MediaID     string                       `json:"media_id" binding:"required"`
	Site        string                       `json:"site"`         // bilibili / iqiyi / qq / youku / mgtv / douban / xml
	SourceTitle string                       `json:"source_title"` // 页面标题/剧名
	PageURL     string                       `json:"page_url"`
	XML         string                       `json:"xml,omitempty"`
	Comments    []BrowserDanmakuCommentInput `json:"comments,omitempty"`
	Reviews     []BrowserReviewInput         `json:"reviews,omitempty"`
	Append      bool                         `json:"append,omitempty"` // 默认覆盖外部弹幕；true 时追加合并
}

// SearchMediaForBrowser 供浏览器扩展搜索本地影片/剧集以选定回填目标。
func (s *DanmakuService) SearchMediaForBrowser(keyword string, page, size int) ([]BrowserDanmakuMediaItem, int64, error) {
	if page <= 0 {
		page = 1
	}
	if size <= 0 || size > 50 {
		size = 20
	}
	keyword = strings.TrimSpace(keyword)
	var (
		list  []model.Media
		total int64
		err   error
	)
	if keyword == "" {
		list, total, err = s.mediaRepo.List(page, size, "")
	} else {
		list, total, err = s.mediaRepo.Search(keyword, page, size)
	}
	if err != nil {
		return nil, 0, err
	}

	seriesNameCache := make(map[string]string)
	items := make([]BrowserDanmakuMediaItem, 0, len(list))
	for _, m := range list {
		seriesTitle := ""
		if m.SeriesID != "" && s.seriesRepo != nil {
			if cached, ok := seriesNameCache[m.SeriesID]; ok {
				seriesTitle = cached
			} else if sr, sErr := s.seriesRepo.FindByID(m.SeriesID); sErr == nil && sr != nil {
				seriesTitle = sr.Title
				seriesNameCache[m.SeriesID] = sr.Title
			}
		}
		cnt, _ := s.danmakuRepo.CountByMedia(m.ID)
		bindingTitle := ""
		bindingType := ""
		if b, _ := s.danmakuRepo.GetBinding(m.ID); b != nil && b.MatchType != "" && b.MatchType != "unmatched" {
			bindingTitle = b.AnimeTitle
			if b.EpisodeTitle != "" && b.EpisodeTitle != b.AnimeTitle {
				bindingTitle = strings.TrimSpace(bindingTitle + " · " + b.EpisodeTitle)
			}
			bindingType = b.MatchType
		}
		items = append(items, BrowserDanmakuMediaItem{
			MediaID:      m.ID,
			Title:        m.Title,
			OrigTitle:    m.OrigTitle,
			SeriesTitle:  seriesTitle,
			Year:         m.Year,
			MediaType:    m.MediaType,
			SeasonNum:    m.SeasonNum,
			EpisodeNum:   m.EpisodeNum,
			DanmakuCount: cnt,
			BindingTitle: bindingTitle,
			BindingType:  bindingType,
		})
	}
	return items, total, nil
}

// ImportBrowserDanmaku 将浏览器扩展抓取的弹幕 XML、弹幕数组或豆瓣短评标准化写入本地库。
func (s *DanmakuService) ImportBrowserDanmaku(ctx context.Context, req BrowserDanmakuImportRequest) (*model.DanmakuBinding, int, error) {
	_ = ctx
	mediaID := strings.TrimSpace(req.MediaID)
	if mediaID == "" {
		return nil, 0, errors.New("media_id 不能为空")
	}
	media, err := s.mediaRepo.FindByID(mediaID)
	if err != nil || media == nil || media.ID == "" {
		return nil, 0, fmt.Errorf("未找到目标影片: %s", mediaID)
	}

	site := strings.ToLower(strings.TrimSpace(req.Site))
	if site == "" {
		if len(req.Reviews) > 0 && len(req.Comments) == 0 && strings.TrimSpace(req.XML) == "" {
			site = "douban"
		} else {
			site = "browser"
		}
	}

	var (
		models       []model.DanmakuComment
		source       = "browser"
		providerName = browserSiteDisplayName(site)
		matchType    = "browser_ext"
	)

	switch {
	case strings.TrimSpace(req.XML) != "":
		parsed, pErr := ParseBilibiliXML([]byte(req.XML))
		if pErr != nil {
			return nil, 0, pErr
		}
		models = buildExternalDanmakuModels(media.ID, source, "ext-"+site, parsed)
	case len(req.Comments) > 0:
		raw := make([]DanmakuRawComment, 0, len(req.Comments))
		for i, c := range req.Comments {
			text := normalizeDanmakuText(c.Content)
			if text == "" || ContainsMagnetLink(text) {
				continue
			}
			sid := strings.TrimSpace(c.ID)
			if sid == "" {
				sid = fmt.Sprintf("%s-%d", site, i)
			}
			raw = append(raw, DanmakuRawComment{
				SourceID: sid,
				Author:   strings.TrimSpace(c.Author),
				Content:  text,
				Position: c.Position,
				Color:    c.Color,
				Mode:     c.Mode,
				Likes:    c.Likes,
			})
		}
		models = buildExternalDanmakuModels(media.ID, source, "ext-"+site, raw)
	case len(req.Reviews) > 0:
		source = "douban"
		matchType = "browser_review"
		if site == "douban" {
			providerName = "豆瓣短评（扩展直采）"
		}
		models = buildDoubanReviewDanmaku(media, req.Reviews)
	default:
		return nil, 0, errors.New("请提供 xml、comments 或 reviews 弹幕数据")
	}

	if len(models) == 0 {
		return nil, 0, errors.New("未提取到有效弹幕内容（空内容与磁力链接已自动过滤）")
	}

	if req.Append {
		if err := s.danmakuRepo.UpsertMany(models); err != nil {
			return nil, 0, err
		}
	} else {
		if err := s.danmakuRepo.ReplaceExternalComments(media.ID, models); err != nil {
			return nil, 0, err
		}
	}

	preserveOffset := 0.0
	if existing, _ := s.danmakuRepo.GetBinding(media.ID); existing != nil {
		preserveOffset = existing.OffsetSeconds
	}
	title := strings.TrimSpace(req.SourceTitle)
	if title == "" {
		title = media.Title
	}
	epID := strings.TrimSpace(req.PageURL)
	if epID == "" {
		epID = site
	}
	binding := &model.DanmakuBinding{
		MediaID:       media.ID,
		ProviderID:    "browser_" + site,
		ProviderName:  providerName,
		EpisodeID:     epID,
		AnimeTitle:    title,
		EpisodeTitle:  providerName,
		OffsetSeconds: preserveOffset,
		MatchType:     matchType,
		CommentCount:  len(models),
		LastSyncedAt:  time.Now(),
	}
	if err := s.danmakuRepo.UpsertBinding(binding); err != nil {
		return nil, 0, err
	}
	return binding, len(models), nil
}

func browserSiteDisplayName(site string) string {
	switch site {
	case "bilibili":
		return "B站直采（扩展）"
	case "iqiyi":
		return "爱奇艺直采（扩展）"
	case "qq":
		return "腾讯视频直采（扩展）"
	case "youku":
		return "优酷直采（扩展）"
	case "mgtv":
		return "芒果TV直采（扩展）"
	case "douban":
		return "豆瓣短评（扩展直采）"
	case "xml":
		return "XML 扩展导入"
	default:
		return "浏览器扩展直采"
	}
}

func buildDoubanReviewDanmaku(media *model.Media, reviews []BrowserReviewInput) []model.DanmakuComment {
	filtered := make([]BrowserReviewInput, 0, len(reviews))
	seen := make(map[string]struct{}, len(reviews))
	for _, r := range reviews {
		content := strings.Join(strings.Fields(strings.TrimSpace(r.Content)), " ")
		length := utf8.RuneCountInString(content)
		if length < 2 || ContainsMagnetLink(content) {
			continue
		}
		if length > 140 {
			content = string([]rune(content)[:140]) + "…"
		}
		key := strings.ToLower(content)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		r.Content = content
		filtered = append(filtered, r)
	}
	if len(filtered) == 0 {
		return nil
	}

	start, step := danmakuTimelineWindow(media, len(filtered))
	now := time.Now()
	items := make([]model.DanmakuComment, 0, len(filtered))
	for i, r := range filtered {
		sid := strings.TrimSpace(r.ID)
		if sid == "" {
			h := sha1.Sum([]byte(fmt.Sprintf("%s|%s|%s", media.ID, r.Author, r.Content)))
			sid = "db-" + hex.EncodeToString(h[:8])
		}
		// 兼容 1-5 星制和 0-10 分制着色
		color := "#ffffff"
		if r.Rating > 5 {
			color = colorForCommentRating(r.Rating)
		} else if r.Rating > 0 {
			color = colorForJavDBRating(r.Rating)
		}
		items = append(items, model.DanmakuComment{
			MediaID:    media.ID,
			Source:     "douban",
			SourceID:   fmt.Sprintf("%s:douban:%s", media.ID, sid),
			Author:     strings.TrimSpace(r.Author),
			Content:    r.Content,
			Rating:     r.Rating,
			Likes:      r.Likes,
			Position:   start + float64(i)*step,
			Color:      color,
			Mode:       "scroll",
			ImportedAt: now,
		})
	}
	return items
}
