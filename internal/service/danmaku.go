package service

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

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

// DanmakuService stores and lists bullet comments (external reviews + local media comments + live danmaku).
type DanmakuService struct {
	danmakuRepo *repository.DanmakuRepo
	mediaRepo   *repository.MediaRepo
	commentRepo *repository.CommentRepo
	logger      *zap.SugaredLogger
}

func NewDanmakuService(danmakuRepo *repository.DanmakuRepo, mediaRepo *repository.MediaRepo, logger *zap.SugaredLogger) *DanmakuService {
	return &DanmakuService{danmakuRepo: danmakuRepo, mediaRepo: mediaRepo, logger: logger}
}

// SetCommentRepo 注入站内评论仓储，使播放弹幕可自动读取并融合影片详情页评论。
func (s *DanmakuService) SetCommentRepo(r *repository.CommentRepo) {
	if s != nil {
		s.commentRepo = r
	}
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
	now := time.Now()
	item := model.DanmakuComment{
		MediaID:    mediaID,
		Source:     "local",
		SourceID:   fmt.Sprintf("local-%d-%s", now.UnixNano(), javdbReviewHash(mediaID, author, content)),
		Author:     strings.TrimSpace(author),
		Content:    content,
		Position:   position,
		Color:      color,
		Mode:       "scroll",
		ImportedAt: now,
	}
	items := []model.DanmakuComment{item}
	if err := s.danmakuRepo.UpsertMany(items); err != nil {
		return nil, err
	}
	return &items[0], nil
}

// ListByMedia 汇总可播放弹幕：融合外部导入短评、播放器发送弹幕与站内评论，并统一忽略含磁力链接的条目。
func (s *DanmakuService) ListByMedia(mediaID string, limit int) ([]model.DanmakuComment, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	stored, err := s.danmakuRepo.ListByMedia(mediaID, limit)
	if err != nil {
		return nil, err
	}

	result := make([]model.DanmakuComment, 0, len(stored))
	seenContent := map[string]struct{}{}
	for _, item := range stored {
		content := strings.TrimSpace(item.Content)
		if content == "" || ContainsMagnetLink(content) ||
			(item.Source == "javdb" && !isJavDBDanmakuText(content, item.Author)) {
			continue
		}
		item.Content = content
		key := strings.ToLower(content)
		if _, dup := seenContent[key]; dup {
			continue
		}
		seenContent[key] = struct{}{}
		result = append(result, item)
	}

	// 读取站内影片评论（comments 表）作为补充弹幕源，同样自动过滤含磁力链接评论
	if s.commentRepo != nil {
		comments, _, cErr := s.commentRepo.ListByMedia(mediaID, 1, 100)
		if cErr == nil && len(comments) > 0 {
			var media *model.Media
			if s.mediaRepo != nil {
				media, _ = s.mediaRepo.FindByID(mediaID)
			}
			validComments := make([]model.Comment, 0, len(comments))
			for _, c := range comments {
				text := strings.Join(strings.Fields(strings.TrimSpace(c.Content)), " ")
				if text == "" || ContainsMagnetLink(text) {
					continue
				}
				if _, dup := seenContent[strings.ToLower(text)]; dup {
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
					seenContent[strings.ToLower(c.Content)] = struct{}{}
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
			return result[i].CreatedAt.Before(result[j].CreatedAt)
		}
		return result[i].Position < result[j].Position
	})
	if len(result) > limit {
		result = result[:limit]
	}
	return result, nil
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
