package service

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/model"
)

const danmakuFileHashBytes = 16 * 1024 * 1024 // 弹弹play 规范：前 16MB MD5

// DanmakuSearchEpisode 供前端展示与绑定的候选分集。
type DanmakuSearchEpisode struct {
	EpisodeID    string `json:"episode_id"`
	EpisodeTitle string `json:"episode_title"`
	EpisodeNum   int    `json:"episode_num,omitempty"`
}

// DanmakuSearchAnime 供前端展示的候选作品。
type DanmakuSearchAnime struct {
	ProviderID   string                 `json:"provider_id"`
	ProviderName string                 `json:"provider_name"`
	AnimeID      string                 `json:"anime_id"`
	AnimeTitle   string                 `json:"anime_title"`
	Type         string                 `json:"type,omitempty"`
	Episodes     []DanmakuSearchEpisode `json:"episodes"`
}

// DanmakuProviderTestResult 连通性测试结果。
type DanmakuProviderTestResult struct {
	OK        bool   `json:"ok"`
	LatencyMs int64  `json:"latency_ms"`
	Message   string `json:"message"`
	Target    string `json:"target"`
}

type danmakuMatchCandidate struct {
	ProviderID   string
	ProviderName string
	Source       string // dandanplay / webhook
	EpisodeID    string
	AnimeTitle   string
	EpisodeTitle string
	MatchType    string
	Score        float64
	// Webhook 源可能直接一次返回全部弹幕，避免二次拉取
	PreloadedComments []DanmakuRawComment
}

// ==================== HTTP Client 构造与鉴权 ====================

func newDanmakuHTTPClient(p DanmakuProviderConfig, appCfg *config.Config) *http.Client {
	timeout := time.Duration(p.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if p.UseProxy && appCfg != nil {
		transport.Proxy = tmdbNetworkProxyFunc(appCfg)
	} else {
		transport.Proxy = nil
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
	}
}

func buildProviderURL(baseURL, apiPath string, query url.Values) (string, string, error) {
	parsed, err := url.Parse(strings.TrimRight(strings.TrimSpace(baseURL), "/"))
	if err != nil {
		return "", "", err
	}
	cleanAPIPath := "/" + strings.TrimLeft(apiPath, "/")
	basePath := strings.TrimRight(parsed.Path, "/")
	// 若用户已把 /api/v2 写进 base_url，避免重复拼接
	if strings.HasSuffix(basePath, "/api/v2") && strings.HasPrefix(cleanAPIPath, "/api/v2") {
		cleanAPIPath = strings.TrimPrefix(cleanAPIPath, "/api/v2")
	}
	parsed.Path = basePath + cleanAPIPath
	if len(query) > 0 {
		parsed.RawQuery = query.Encode()
	}
	return parsed.String(), "/" + strings.TrimLeft(apiPath, "/"), nil
}

func applyDanmakuAuthHeaders(req *http.Request, p DanmakuProviderConfig, signPath string) {
	req.Header.Set("User-Agent", "nowen-video/1.0 (DanmakuClient)")
	req.Header.Set("Accept", "application/json, application/xml, text/xml;q=0.9, */*;q=0.8")
	if p.Token != "" {
		req.Header.Set("Authorization", "Bearer "+p.Token)
		req.Header.Set("X-Token", p.Token)
	}
	if p.AppID != "" && p.AppSecret != "" {
		ts := strconv.FormatInt(time.Now().UTC().Unix(), 10)
		sum := sha256.Sum256([]byte(p.AppID + ts + signPath + p.AppSecret))
		sig := base64.StdEncoding.EncodeToString(sum[:])
		req.Header.Set("X-AppId", p.AppID)
		req.Header.Set("X-Timestamp", ts)
		req.Header.Set("X-Signature", sig)
	} else if p.AppID != "" {
		req.Header.Set("X-AppId", p.AppID)
	}
}

// ==================== DanDanPlay v2 兼容协议客户端 ====================

type dandanMatchRequest struct {
	FileName      string `json:"fileName"`
	FileHash      string `json:"fileHash"`
	FileSize      int64  `json:"fileSize"`
	VideoDuration int    `json:"videoDuration"`
	MatchMode     string `json:"matchMode"`
}

type dandanMatchItem struct {
	EpisodeID    json.Number `json:"episodeId"`
	AnimeID      json.Number `json:"animeId"`
	AnimeTitle   string      `json:"animeTitle"`
	EpisodeTitle string      `json:"episodeTitle"`
	Type         string      `json:"type"`
	Shift        float64     `json:"shift"`
}

type dandanMatchResponse struct {
	IsMatched    bool              `json:"isMatched"`
	Matches      []dandanMatchItem `json:"matches"`
	Success      *bool             `json:"success,omitempty"`
	ErrorCode    int               `json:"errorCode,omitempty"`
	ErrorMessage string            `json:"errorMessage,omitempty"`
}

type dandanSearchEpisodesResponse struct {
	Animes []struct {
		AnimeID    json.Number `json:"animeId"`
		AnimeTitle string      `json:"animeTitle"`
		Type       string      `json:"type"`
		Episodes   []struct {
			EpisodeID    json.Number `json:"episodeId"`
			EpisodeTitle string      `json:"episodeTitle"`
		} `json:"episodes"`
	} `json:"animes"`
	Success      *bool  `json:"success,omitempty"`
	ErrorMessage string `json:"errorMessage,omitempty"`
}

type dandanSearchAnimeResponse struct {
	Animes []struct {
		AnimeID    json.Number `json:"animeId"`
		AnimeTitle string      `json:"animeTitle"`
		Type       string      `json:"type"`
	} `json:"animes"`
}

type dandanBangumiResponse struct {
	Bangumi struct {
		AnimeID    json.Number `json:"animeId"`
		AnimeTitle string      `json:"animeTitle"`
		Type       string      `json:"type"`
		Episodes   []struct {
			EpisodeID     json.Number `json:"episodeId"`
			EpisodeNumber string      `json:"episodeNumber"`
			EpisodeTitle  string      `json:"episodeTitle"`
		} `json:"episodes"`
	} `json:"bangumi"`
}

type dandanCommentResponse struct {
	Count    int `json:"count"`
	Comments []struct {
		CID json.Number `json:"cid"`
		P   string      `json:"p"`
		M   string      `json:"m"`
	} `json:"comments"`
}

type danDanPlayV2Client struct {
	cfg    DanmakuProviderConfig
	client *http.Client
}

func newDanDanPlayV2Client(cfg DanmakuProviderConfig, appCfg *config.Config) *danDanPlayV2Client {
	return &danDanPlayV2Client{
		cfg:    cfg,
		client: newDanmakuHTTPClient(cfg, appCfg),
	}
}

func (c *danDanPlayV2Client) doJSON(ctx context.Context, method, apiPath string, query url.Values, body any) ([]byte, string, int, error) {
	fullURL, signPath, err := buildProviderURL(c.cfg.BaseURL, apiPath, query)
	if err != nil {
		return nil, "", 0, err
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, "", 0, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, reader)
	if err != nil {
		return nil, "", 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	applyDanmakuAuthHeaders(req, c.cfg, signPath)
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, "", 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDanmakuXMLBytes))
	if err != nil {
		return nil, resp.Header.Get("Content-Type"), resp.StatusCode, err
	}
	return data, resp.Header.Get("Content-Type"), resp.StatusCode, nil
}

func (c *danDanPlayV2Client) MatchByFile(ctx context.Context, fileName, fileHash string, fileSize int64, durationSec int) ([]dandanMatchItem, bool, error) {
	mode := "hashAndFileName"
	if fileHash == "" {
		mode = "fileNameOnly"
	}
	payload := dandanMatchRequest{
		FileName:      fileName,
		FileHash:      fileHash,
		FileSize:      fileSize,
		VideoDuration: durationSec,
		MatchMode:     mode,
	}
	data, _, status, err := c.doJSON(ctx, http.MethodPost, "/api/v2/match", nil, payload)
	if err != nil {
		return nil, false, err
	}
	if status >= 400 {
		return nil, false, fmt.Errorf("上游返回 HTTP %d", status)
	}
	var res dandanMatchResponse
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, false, err
	}
	return res.Matches, res.IsMatched, nil
}

func (c *danDanPlayV2Client) SearchEpisodes(ctx context.Context, keyword, episode string) ([]DanmakuSearchAnime, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, nil
	}
	q := url.Values{}
	q.Set("anime", keyword)
	if strings.TrimSpace(episode) != "" {
		q.Set("episode", strings.TrimSpace(episode))
	}
	data, _, status, err := c.doJSON(ctx, http.MethodGet, "/api/v2/search/episodes", q, nil)
	if err == nil && status < 400 {
		var res dandanSearchEpisodesResponse
		if json.Unmarshal(data, &res) == nil && len(res.Animes) > 0 {
			animes := make([]DanmakuSearchAnime, 0, len(res.Animes))
			for _, a := range res.Animes {
				eps := make([]DanmakuSearchEpisode, 0, len(a.Episodes))
				for _, ep := range a.Episodes {
					epID := strings.TrimSpace(ep.EpisodeID.String())
					if epID == "" || epID == "0" {
						continue
					}
					eps = append(eps, DanmakuSearchEpisode{
						EpisodeID:    epID,
						EpisodeTitle: strings.TrimSpace(ep.EpisodeTitle),
						EpisodeNum:   extractEpisodeNumberFromTitle(ep.EpisodeTitle),
					})
				}
				if len(eps) == 0 {
					continue
				}
				animes = append(animes, DanmakuSearchAnime{
					ProviderID:   c.cfg.ID,
					ProviderName: c.cfg.Name,
					AnimeID:      strings.TrimSpace(a.AnimeID.String()),
					AnimeTitle:   strings.TrimSpace(a.AnimeTitle),
					Type:         strings.TrimSpace(a.Type),
					Episodes:     eps,
				})
			}
			if len(animes) > 0 {
				return animes, nil
			}
		}
	}

	// 回退：部分自建 danmu_api 仅在 /api/v2/search/anime + /api/v2/bangumi/{id} 返回完整分集
	return c.searchAnimeAndBangumi(ctx, keyword)
}

func (c *danDanPlayV2Client) searchAnimeAndBangumi(ctx context.Context, keyword string) ([]DanmakuSearchAnime, error) {
	q := url.Values{}
	q.Set("keyword", keyword)
	data, _, status, err := c.doJSON(ctx, http.MethodGet, "/api/v2/search/anime", q, nil)
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("上游搜索返回 HTTP %d", status)
	}
	var res dandanSearchAnimeResponse
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, err
	}
	limit := len(res.Animes)
	if limit > 6 {
		limit = 6
	}
	animes := make([]DanmakuSearchAnime, 0, limit)
	for _, a := range res.Animes[:limit] {
		animeID := strings.TrimSpace(a.AnimeID.String())
		if animeID == "" || animeID == "0" {
			continue
		}
		bData, _, bStatus, bErr := c.doJSON(ctx, http.MethodGet, "/api/v2/bangumi/"+url.PathEscape(animeID), nil, nil)
		if bErr != nil || bStatus >= 400 {
			continue
		}
		var bRes dandanBangumiResponse
		if json.Unmarshal(bData, &bRes) != nil || len(bRes.Bangumi.Episodes) == 0 {
			continue
		}
		eps := make([]DanmakuSearchEpisode, 0, len(bRes.Bangumi.Episodes))
		for _, ep := range bRes.Bangumi.Episodes {
			epID := strings.TrimSpace(ep.EpisodeID.String())
			if epID == "" || epID == "0" {
				continue
			}
			epNum, _ := strconv.Atoi(strings.TrimSpace(ep.EpisodeNumber))
			if epNum <= 0 {
				epNum = extractEpisodeNumberFromTitle(ep.EpisodeTitle)
			}
			eps = append(eps, DanmakuSearchEpisode{
				EpisodeID:    epID,
				EpisodeTitle: strings.TrimSpace(ep.EpisodeTitle),
				EpisodeNum:   epNum,
			})
		}
		if len(eps) == 0 {
			continue
		}
		title := strings.TrimSpace(bRes.Bangumi.AnimeTitle)
		if title == "" {
			title = strings.TrimSpace(a.AnimeTitle)
		}
		animes = append(animes, DanmakuSearchAnime{
			ProviderID:   c.cfg.ID,
			ProviderName: c.cfg.Name,
			AnimeID:      animeID,
			AnimeTitle:   title,
			Type:         strings.TrimSpace(a.Type),
			Episodes:     eps,
		})
	}
	return animes, nil
}

func (c *danDanPlayV2Client) FetchComments(ctx context.Context, episodeID string) ([]DanmakuRawComment, error) {
	episodeID = strings.TrimSpace(episodeID)
	if episodeID == "" {
		return nil, errors.New("episode_id 不能为空")
	}
	q := url.Values{}
	q.Set("withRelated", "true")
	q.Set("chConvert", "1")
	data, contentType, status, err := c.doJSON(ctx, http.MethodGet, "/api/v2/comment/"+url.PathEscape(episodeID), q, nil)
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("拉取弹幕失败（HTTP %d）", status)
	}
	return parseExternalDanmakuPayload(data, contentType)
}

func (c *danDanPlayV2Client) Ping(ctx context.Context) DanmakuProviderTestResult {
	start := time.Now()
	q := url.Values{}
	q.Set("keyword", "三体")
	fullURL, _, _ := buildProviderURL(c.cfg.BaseURL, "/api/v2/search/anime", q)
	data, _, status, err := c.doJSON(ctx, http.MethodGet, "/api/v2/search/anime", q, nil)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return DanmakuProviderTestResult{
			OK:        false,
			LatencyMs: latency,
			Message:   "连接失败: " + err.Error(),
			Target:    fullURL,
		}
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return DanmakuProviderTestResult{
			OK:        false,
			LatencyMs: latency,
			Message:   fmt.Sprintf("鉴权失败（HTTP %d），请检查 Token / AppId / AppSecret", status),
			Target:    fullURL,
		}
	}
	if status >= 400 {
		// 某些精简节点只实现了 /api/v2/search/episodes，再试一次
		eq := url.Values{}
		eq.Set("anime", "三体")
		eURL, _, _ := buildProviderURL(c.cfg.BaseURL, "/api/v2/search/episodes", eq)
		eData, _, eStatus, eErr := c.doJSON(ctx, http.MethodGet, "/api/v2/search/episodes", eq, nil)
		latency = time.Since(start).Milliseconds()
		if eErr == nil && eStatus < 400 && json.Valid(eData) {
			return DanmakuProviderTestResult{
				OK:        true,
				LatencyMs: latency,
				Message:   fmt.Sprintf("连接正常（%d ms，兼容 episodes 搜索接口）", latency),
				Target:    eURL,
			}
		}
		return DanmakuProviderTestResult{
			OK:        false,
			LatencyMs: latency,
			Message:   fmt.Sprintf("服务返回 HTTP %d", status),
			Target:    fullURL,
		}
	}
	trimmed := bytes.TrimSpace(data)
	if !json.Valid(trimmed) && !bytes.HasPrefix(trimmed, []byte("<")) {
		return DanmakuProviderTestResult{
			OK:        false,
			LatencyMs: latency,
			Message:   "服务返回内容非有效 JSON/XML，请检查服务地址是否包含正确路径",
			Target:    fullURL,
		}
	}
	return DanmakuProviderTestResult{
		OK:        true,
		LatencyMs: latency,
		Message:   fmt.Sprintf("连接正常（%d ms）", latency),
		Target:    fullURL,
	}
}

// ==================== Webhook 通用弹幕客户端（长期扩展兜底） ====================

type webhookDanmakuRequest struct {
	Title      string `json:"title"`
	OrigTitle  string `json:"orig_title,omitempty"`
	SeriesName string `json:"series_name,omitempty"`
	Year       int    `json:"year,omitempty"`
	MediaType  string `json:"media_type"`
	Season     int    `json:"season,omitempty"`
	Episode    int    `json:"episode,omitempty"`
	Duration   int    `json:"duration,omitempty"`
	TMDbID     int    `json:"tmdb_id,omitempty"`
	IMDbID     string `json:"imdb_id,omitempty"`
	DoubanID   string `json:"douban_id,omitempty"`
	BangumiID  int    `json:"bangumi_id,omitempty"`
	Keyword    string `json:"keyword,omitempty"`
}

func fetchWebhookDanmaku(ctx context.Context, p DanmakuProviderConfig, appCfg *config.Config, payload webhookDanmakuRequest) ([]DanmakuRawComment, error) {
	client := newDanmakuHTTPClient(p, appCfg)
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.BaseURL, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	applyDanmakuAuthHeaders(req, p, "/")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("Webhook 弹幕源返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxDanmakuXMLBytes))
	if err != nil {
		return nil, err
	}
	return parseExternalDanmakuPayload(body, resp.Header.Get("Content-Type"))
}

func pingWebhookDanmaku(ctx context.Context, p DanmakuProviderConfig, appCfg *config.Config) DanmakuProviderTestResult {
	start := time.Now()
	client := newDanmakuHTTPClient(p, appCfg)
	raw, _ := json.Marshal(webhookDanmakuRequest{Title: "ping", Keyword: "ping", MediaType: "movie"})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.BaseURL, bytes.NewReader(raw))
	if err != nil {
		return DanmakuProviderTestResult{OK: false, Message: err.Error(), Target: p.BaseURL}
	}
	req.Header.Set("Content-Type", "application/json")
	applyDanmakuAuthHeaders(req, p, "/")
	resp, err := client.Do(req)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return DanmakuProviderTestResult{OK: false, LatencyMs: latency, Message: "连接失败: " + err.Error(), Target: p.BaseURL}
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return DanmakuProviderTestResult{OK: false, LatencyMs: latency, Message: fmt.Sprintf("服务返回 HTTP %d", resp.StatusCode), Target: p.BaseURL}
	}
	return DanmakuProviderTestResult{OK: true, LatencyMs: latency, Message: fmt.Sprintf("Webhook 响应正常（%d ms）", latency), Target: p.BaseURL}
}

// ==================== 通用响应解析（JSON / XML 双兼容） ====================

func parseExternalDanmakuPayload(data []byte, contentType string) ([]DanmakuRawComment, error) {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	if len(trimmed) == 0 {
		return nil, nil
	}
	if strings.Contains(strings.ToLower(contentType), "xml") || bytes.HasPrefix(trimmed, []byte("<")) {
		return ParseBilibiliXML(trimmed)
	}

	// 1. 弹弹play v2 JSON: {"count": N, "comments": [{"cid":..., "p":"time,mode,color,uid", "m":"text"}]}
	var ddRes dandanCommentResponse
	if err := json.Unmarshal(trimmed, &ddRes); err == nil && len(ddRes.Comments) > 0 {
		items := make([]DanmakuRawComment, 0, len(ddRes.Comments))
		for i, c := range ddRes.Comments {
			text := normalizeDanmakuText(c.M)
			if text == "" || ContainsMagnetLink(text) {
				continue
			}
			pos, mode, color, author, _ := parseBilibiliPAttr(c.P)
			cid := strings.TrimSpace(c.CID.String())
			if cid == "" || cid == "0" {
				cid = fmt.Sprintf("dd-%d", i)
			}
			items = append(items, DanmakuRawComment{
				SourceID: cid,
				Author:   author,
				Content:  text,
				Position: pos,
				Color:    color,
				Mode:     mode,
			})
		}
		return items, nil
	}

	// 2. 通用 Webhook / 简版 JSON: {"data": [{"position": 1.2, "content": "...", "color": "#fff", "mode": "scroll"}]}
	var generic struct {
		Data []struct {
			ID       string  `json:"id"`
			Position float64 `json:"position"`
			Time     float64 `json:"time"`
			Content  string  `json:"content"`
			Text     string  `json:"text"`
			Color    string  `json:"color"`
			Mode     string  `json:"mode"`
			Author   string  `json:"author"`
		} `json:"data"`
	}
	if err := json.Unmarshal(trimmed, &generic); err == nil && len(generic.Data) > 0 {
		items := make([]DanmakuRawComment, 0, len(generic.Data))
		for i, item := range generic.Data {
			text := normalizeDanmakuText(item.Content)
			if text == "" {
				text = normalizeDanmakuText(item.Text)
			}
			if text == "" || ContainsMagnetLink(text) {
				continue
			}
			pos := item.Position
			if pos == 0 && item.Time > 0 {
				pos = item.Time
			}
			sid := strings.TrimSpace(item.ID)
			if sid == "" {
				sid = fmt.Sprintf("wh-%d", i)
			}
			items = append(items, DanmakuRawComment{
				SourceID: sid,
				Author:   strings.TrimSpace(item.Author),
				Content:  text,
				Position: pos,
				Color:    strings.TrimSpace(item.Color),
				Mode:     strings.TrimSpace(item.Mode),
			})
		}
		return items, nil
	}

	return nil, nil
}

// ==================== 文件前 16MB MD5 & 标题智能匹配 ====================

func computeDanmakuFileHash(media *model.Media) (fileHash string, fileSize int64, fileName string) {
	if media == nil {
		return "", 0, ""
	}
	fileName = filepath.Base(strings.TrimSpace(media.FilePath))
	if strings.TrimSpace(media.StreamURL) != "" || strings.TrimSpace(media.FilePath) == "" {
		return "", media.FileSize, fileName
	}
	f, err := os.Open(media.FilePath)
	if err != nil {
		return "", media.FileSize, fileName
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		return "", media.FileSize, fileName
	}
	fileSize = info.Size()
	h := md5.New()
	if _, err := io.CopyN(h, f, danmakuFileHashBytes); err != nil && !errors.Is(err, io.EOF) {
		return "", fileSize, fileName
	}
	return hex.EncodeToString(h.Sum(nil)), fileSize, fileName
}

var (
	epNumExplicitRegex = regexp.MustCompile(`(?i)(?:第\s*0*(\d{1,4})\s*[话話集回期]|(?:EP|E)\s*0*(\d{1,4})\b)`)
	epNumLeadingRegex  = regexp.MustCompile(`^\s*0*(\d{1,4})(?:\s|[-_.：:、]|$)`)
	nonTitleWordRegex  = regexp.MustCompile(`[\s\-_.:：,，!！?？·•/\\()（）\[\]【】《》<>'"“”‘’]+`)
	trailingYearRegex  = regexp.MustCompile(`\s*[\(（]?(?:19|20)\d{2}[\)）]?\s*$`)
)

func extractEpisodeNumberFromTitle(title string) int {
	t := strings.TrimSpace(title)
	if t == "" {
		return 0
	}
	if m := epNumExplicitRegex.FindStringSubmatch(t); len(m) >= 3 {
		for _, g := range m[1:] {
			if g != "" {
				if n, err := strconv.Atoi(g); err == nil && n > 0 {
					return n
				}
			}
		}
	}
	if m := epNumLeadingRegex.FindStringSubmatch(t); len(m) >= 2 {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
			return n
		}
	}
	return 0
}

func normalizeMatchKey(s string) string {
	return strings.ToLower(nonTitleWordRegex.ReplaceAllString(strings.TrimSpace(s), ""))
}

func buildMediaSearchKeywords(media *model.Media, series *model.Series) (keywords []string, episodeHint string) {
	if media == nil {
		return nil, ""
	}
	add := func(raw string) {
		s := strings.TrimSpace(raw)
		if s == "" {
			return
		}
		for _, existing := range keywords {
			if strings.EqualFold(existing, s) {
				return
			}
		}
		keywords = append(keywords, s)
	}

	isEpisode := strings.EqualFold(media.MediaType, "episode") || media.SeriesID != "" || media.EpisodeNum > 0
	if isEpisode {
		if media.EpisodeNum > 0 {
			episodeHint = strconv.Itoa(media.EpisodeNum)
		}
		if series != nil {
			if media.SeasonNum > 1 {
				add(fmt.Sprintf("%s 第%d季", strings.TrimSpace(series.Title), media.SeasonNum))
				add(fmt.Sprintf("%s %d", strings.TrimSpace(series.Title), media.SeasonNum))
			}
			add(series.Title)
			add(series.OrigTitle)
		}
		add(media.Title)
		add(media.OrigTitle)
	} else {
		episodeHint = "movie"
		add(media.Title)
		add(media.OrigTitle)
		if media.FilePath != "" {
			base := strings.TrimSuffix(filepath.Base(media.FilePath), filepath.Ext(media.FilePath))
			add(base)
		}
	}
	return keywords, episodeHint
}

func pickBestEpisodeCandidate(media *model.Media, series *model.Series, animes []DanmakuSearchAnime) *danmakuMatchCandidate {
	if media == nil || len(animes) == 0 {
		return nil
	}
	isEpisode := strings.EqualFold(media.MediaType, "episode") || media.SeriesID != "" || media.EpisodeNum > 0
	targetTitles := make([]string, 0, 4)
	if series != nil {
		if s := normalizeMatchKey(series.Title); s != "" {
			targetTitles = append(targetTitles, s)
		}
		if s := normalizeMatchKey(series.OrigTitle); s != "" {
			targetTitles = append(targetTitles, s)
		}
	}
	if s := normalizeMatchKey(media.Title); s != "" {
		targetTitles = append(targetTitles, s)
	}
	if s := normalizeMatchKey(media.OrigTitle); s != "" {
		targetTitles = append(targetTitles, s)
	}

	var best *danmakuMatchCandidate
	for _, anime := range animes {
		animeCleanTitle := trailingYearRegex.ReplaceAllString(strings.TrimSpace(anime.AnimeTitle), "")
		animeKey := normalizeMatchKey(animeCleanTitle)
		if animeKey == "" {
			animeKey = normalizeMatchKey(anime.AnimeTitle)
		}
		titleScore := 0.0
		for _, target := range targetTitles {
			if target == "" || animeKey == "" {
				continue
			}
			switch {
			case animeKey == target:
				if 65 > titleScore {
					titleScore = 65
				}
			case strings.Contains(animeKey, target) || strings.Contains(target, animeKey):
				if 38 > titleScore {
					titleScore = 38
				}
			}
		}
		if titleScore == 0 {
			titleScore = 10
		}

		// 年份加分
		if media.Year > 1900 && strings.Contains(anime.AnimeTitle, strconv.Itoa(media.Year)) {
			titleScore += 16
		}
		// 季数匹配加分
		if isEpisode && media.SeasonNum > 1 {
			sCN := fmt.Sprintf("第%d季", media.SeasonNum)
			sEN := fmt.Sprintf("s%d", media.SeasonNum)
			sEN2 := fmt.Sprintf("season%d", media.SeasonNum)
			if strings.Contains(anime.AnimeTitle, sCN) || strings.Contains(animeKey, sEN) || strings.Contains(animeKey, sEN2) {
				titleScore += 18
			}
		}
		// 电影 vs 剧集类型加分/扣分
		typeLower := strings.ToLower(anime.Type)
		if !isEpisode {
			if strings.Contains(typeLower, "movie") {
				titleScore += 22
			} else if strings.Contains(typeLower, "tv") && len(anime.Episodes) > 2 {
				titleScore -= 18
			} else if len(anime.Episodes) <= 2 {
				titleScore += 10
			}
		} else {
			if strings.Contains(typeLower, "tv") || len(anime.Episodes) > 1 {
				titleScore += 10
			} else if strings.Contains(typeLower, "movie") {
				titleScore -= 15
			}
		}

		for idx, ep := range anime.Episodes {
			epScore := titleScore
			epNum := ep.EpisodeNum
			if epNum <= 0 {
				epNum = extractEpisodeNumberFromTitle(ep.EpisodeTitle)
			}
			if isEpisode && media.EpisodeNum > 0 {
				if epNum == media.EpisodeNum {
					epScore += 50
				} else if epNum == 0 && idx+1 == media.EpisodeNum {
					epScore += 25
				} else if epNum > 0 && epNum != media.EpisodeNum {
					epScore -= 40
				}
			} else if !isEpisode {
				if idx == 0 {
					epScore += 15
				}
			}

			if best == nil || epScore > best.Score {
				best = &danmakuMatchCandidate{
					ProviderID:   anime.ProviderID,
					ProviderName: anime.ProviderName,
					Source:       "dandanplay",
					EpisodeID:    ep.EpisodeID,
					AnimeTitle:   anime.AnimeTitle,
					EpisodeTitle: ep.EpisodeTitle,
					MatchType:    "auto_title",
					Score:        epScore,
				}
			}
		}
	}

	// 剧集模式下，如果连目标集数都没对上且分数很低，避免错误硬绑
	if best != nil && isEpisode && media.EpisodeNum > 0 && best.Score < 30 {
		return nil
	}
	return best
}

func sortDanmakuAnimes(animes []DanmakuSearchAnime) {
	sort.SliceStable(animes, func(i, j int) bool {
		return animes[i].ProviderName < animes[j].ProviderName
	})
}
