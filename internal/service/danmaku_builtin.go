package service

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/model"
)

const (
	builtinProviderBilibili = "builtin_bilibili"
	builtinProviderTencent  = "builtin_tencent"
	builtinProviderIQiyi    = "builtin_iqiyi"

	builtinUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36"
)

var (
	htmlTagStripRegex = regexp.MustCompile(`<[^>]+>`)
)

func isBuiltinProviderID(id string) bool {
	switch id {
	case builtinProviderBilibili, builtinProviderTencent, builtinProviderIQiyi:
		return true
	default:
		return false
	}
}

func builtinProviderDisplayName(id string) string {
	switch id {
	case builtinProviderBilibili:
		return "内置·B站"
	case builtinProviderTencent:
		return "内置·腾讯视频"
	case builtinProviderIQiyi:
		return "内置·爱奇艺"
	default:
		return "内置弹幕源"
	}
}

func newBuiltinHTTPClient(appCfg *config.Config, timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 12 * time.Second
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// 国内三大平台默认直连，避免代理导致地区版权限制
	transport.Proxy = nil
	_ = appCfg
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
	}
}

func danmakuStripHTML(raw string) string {
	return strings.TrimSpace(htmlTagStripRegex.ReplaceAllString(raw, ""))
}

// ==================== Bilibili 内置免配置源 ====================

func searchBuiltinBilibili(ctx context.Context, client *http.Client, keyword string, preferBangumi bool) ([]DanmakuSearchAnime, error) {
	types := []string{"media_ft", "media_bangumi"}
	if preferBangumi {
		types = []string{"media_bangumi", "media_ft"}
	}

	seenSeason := make(map[string]struct{})
	seasonCandidates := make([]struct {
		SeasonID string
		Title    string
		Type     string
		Year     int
	}, 0, 8)

	for _, searchType := range types {
		q := url.Values{}
		q.Set("search_type", searchType)
		q.Set("keyword", keyword)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.bilibili.com/x/web-interface/search/type?"+q.Encode(), nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", builtinUA)
		req.Header.Set("Referer", "https://www.bilibili.com/")
		req.Header.Set("Cookie", "buvid3=12345678-1234-1234-1234-123456789012infoc")
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		resp.Body.Close()
		if resp.StatusCode >= 400 {
			continue
		}
		var parsed struct {
			Code int `json:"code"`
			Data struct {
				Result []struct {
					SeasonID  json.Number `json:"season_id"`
					Title     string      `json:"title"`
					SeasonTyp string      `json:"season_type_name"`
					Pubtime   int64       `json:"pubtime"`
				} `json:"result"`
			} `json:"data"`
		}
		if json.Unmarshal(body, &parsed) != nil || parsed.Code != 0 {
			continue
		}
		for _, item := range parsed.Data.Result {
			sid := strings.TrimSpace(item.SeasonID.String())
			if sid == "" || sid == "0" {
				continue
			}
			if _, dup := seenSeason[sid]; dup {
				continue
			}
			seenSeason[sid] = struct{}{}
			year := 0
			if item.Pubtime > 0 {
				year = time.Unix(item.Pubtime, 0).Year()
			}
			seasonCandidates = append(seasonCandidates, struct {
				SeasonID string
				Title    string
				Type     string
				Year     int
			}{
				SeasonID: sid,
				Title:    danmakuStripHTML(item.Title),
				Type:     normalizeBuiltinMediaType(item.SeasonTyp),
				Year:     year,
			})
			if len(seasonCandidates) >= 6 {
				break
			}
		}
	}

	results := make([]DanmakuSearchAnime, 0, len(seasonCandidates))
	for _, cand := range seasonCandidates {
		eps, err := fetchBuiltinBilibiliSeasonEpisodes(ctx, client, cand.SeasonID)
		if err != nil || len(eps) == 0 {
			continue
		}
		title := cand.Title
		if cand.Year > 1900 && !strings.Contains(title, strconv.Itoa(cand.Year)) {
			title = fmt.Sprintf("%s (%d)", title, cand.Year)
		}
		results = append(results, DanmakuSearchAnime{
			ProviderID:   builtinProviderBilibili,
			ProviderName: builtinProviderDisplayName(builtinProviderBilibili),
			AnimeID:      "bili:" + cand.SeasonID,
			AnimeTitle:   title,
			Type:         cand.Type,
			Episodes:     eps,
		})
	}
	return results, nil
}

func fetchBuiltinBilibiliSeasonEpisodes(ctx context.Context, client *http.Client, seasonID string) ([]DanmakuSearchEpisode, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.bilibili.com/pgc/view/web/season?season_id="+url.QueryEscape(seasonID), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", builtinUA)
	req.Header.Set("Referer", "https://www.bilibili.com/")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("bilibili season HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 6*1024*1024))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Code   int `json:"code"`
		Result struct {
			Episodes []struct {
				CID       json.Number `json:"cid"`
				Title     string      `json:"title"`
				LongTitle string      `json:"long_title"`
				Badge     string      `json:"badge"`
			} `json:"episodes"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || parsed.Code != 0 {
		return nil, errors.New("bilibili season decode failed")
	}

	eps := make([]DanmakuSearchEpisode, 0, len(parsed.Result.Episodes))
	for idx, ep := range parsed.Result.Episodes {
		cid := strings.TrimSpace(ep.CID.String())
		if cid == "" || cid == "0" {
			continue
		}
		if strings.Contains(ep.Badge, "预告") {
			continue
		}
		epTitle := strings.TrimSpace(ep.Title)
		if lt := strings.TrimSpace(ep.LongTitle); lt != "" && lt != epTitle {
			if epTitle != "" {
				epTitle = epTitle + " " + lt
			} else {
				epTitle = lt
			}
		}
		if epTitle == "" {
			epTitle = fmt.Sprintf("第%d集", idx+1)
		}
		epNum, _ := strconv.Atoi(strings.TrimSpace(ep.Title))
		if epNum <= 0 {
			epNum = extractEpisodeNumberFromTitle(epTitle)
		}
		eps = append(eps, DanmakuSearchEpisode{
			EpisodeID:    "bili:" + cid,
			EpisodeTitle: epTitle,
			EpisodeNum:   epNum,
		})
	}
	return eps, nil
}

func fetchBuiltinBilibiliComments(ctx context.Context, client *http.Client, episodeID string) ([]DanmakuRawComment, error) {
	cid := strings.TrimPrefix(strings.TrimSpace(episodeID), "bili:")
	if cid == "" {
		return nil, errors.New("无效的 B站 cid")
	}
	urls := []string{
		fmt.Sprintf("https://comment.bilibili.com/%s.xml", url.PathEscape(cid)),
		fmt.Sprintf("https://api.bilibili.com/x/v1/dm/list.so?oid=%s", url.QueryEscape(cid)),
	}
	var lastErr error
	for _, target := range urls {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("User-Agent", builtinUA)
		req.Header.Set("Referer", "https://www.bilibili.com/")
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		raw, rErr := io.ReadAll(io.LimitReader(resp.Body, maxDanmakuXMLBytes))
		resp.Body.Close()
		if rErr != nil || resp.StatusCode >= 400 || len(raw) == 0 {
			lastErr = fmt.Errorf("bilibili xml HTTP %d", resp.StatusCode)
			continue
		}
		// B站 comment.bilibili.com 有时直接返回 raw deflate 压缩流（无 Content-Encoding 头）
		xmlBytes := raw
		if !bytes.Contains(bytes.TrimSpace(raw[:danmakuMinInt(len(raw), 128)]), []byte("<")) {
			if fr := flate.NewReader(bytes.NewReader(raw)); fr != nil {
				if decompressed, dErr := io.ReadAll(io.LimitReader(fr, maxDanmakuXMLBytes)); dErr == nil && len(decompressed) > 0 {
					xmlBytes = decompressed
				}
				_ = fr.Close()
			}
		}
		parsed, pErr := ParseBilibiliXML(xmlBytes)
		if pErr == nil && len(parsed) > 0 {
			return parsed, nil
		}
		lastErr = pErr
	}
	if lastErr == nil {
		lastErr = errors.New("未拉取到 B站弹幕")
	}
	return nil, lastErr
}

// ==================== 腾讯视频 内置免配置源 ====================

func searchBuiltinTencent(ctx context.Context, client *http.Client, keyword string) ([]DanmakuSearchAnime, error) {
	reqBody, _ := json.Marshal(map[string]any{
		"version":       "24072901",
		"clientType":    1,
		"filterValue":   "",
		"uuid":          "B1E50847-D25F-4C4B-BBA0-36F0093487F6",
		"retry":         0,
		"query":         keyword,
		"pagenum":       0,
		"isPrefetch":    true,
		"pagesize":      12,
		"queryFrom":     0,
		"searchDatakey": "",
		"transInfo":     "",
		"isneedQc":      true,
		"preQid":        "",
		"adClientInfo":  "",
		"extraInfo":     map[string]string{"isNewMarkLabel": "1", "multi_terminal_pc": "1"},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://pbaccess.video.qq.com/trpc.videosearch.mobile_search.MultiTerminalSearch/MbSearch?vplatform=2",
		bytes.NewReader(reqBody),
	)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", builtinUA)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://v.qq.com")
	req.Header.Set("Referer", "https://v.qq.com/")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("tencent search HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, err
	}

	type qqItem struct {
		Doc struct {
			ID string `json:"id"`
		} `json:"doc"`
		VideoInfo *struct {
			Title     string `json:"title"`
			Year      any    `json:"year"`
			TypeName  string `json:"typeName"`
			PlaySites []struct {
				EnName          string `json:"enName"`
				EpisodeInfoList []struct {
					ID       string `json:"id"`
					Title    string `json:"title"`
					DataType int    `json:"dataType"`
				} `json:"episodeInfoList"`
			} `json:"playSites"`
		} `json:"videoInfo"`
	}

	var parsed struct {
		Data struct {
			AreaBoxList []struct {
				ItemList []qqItem `json:"itemList"`
			} `json:"areaBoxList"`
			NormalList struct {
				ItemList []qqItem `json:"itemList"`
			} `json:"normalList"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}

	allItems := make([]qqItem, 0, 24)
	for _, box := range parsed.Data.AreaBoxList {
		allItems = append(allItems, box.ItemList...)
	}
	allItems = append(allItems, parsed.Data.NormalList.ItemList...)

	seenCID := make(map[string]struct{})
	results := make([]DanmakuSearchAnime, 0, 6)
	for _, it := range allItems {
		if it.VideoInfo == nil {
			continue
		}
		cid := strings.TrimSpace(it.Doc.ID)
		if cid == "" {
			continue
		}
		if _, dup := seenCID[cid]; dup {
			continue
		}
		var qqSiteIdx = -1
		for idx, ps := range it.VideoInfo.PlaySites {
			if strings.EqualFold(ps.EnName, "qq") {
				qqSiteIdx = idx
				break
			}
		}
		if qqSiteIdx < 0 {
			continue
		}
		seenCID[cid] = struct{}{}

		title := danmakuStripHTML(it.VideoInfo.Title)
		if title == "" {
			continue
		}
		typeNorm := normalizeBuiltinMediaType(it.VideoInfo.TypeName)
		// 跳过明显短视频/解说类，但保留电影/电视剧/动漫/纪录片/综艺
		if strings.Contains(it.VideoInfo.TypeName, "短剧") && !strings.Contains(keyword, "短剧") {
			continue
		}
		yearStr := strings.TrimSpace(fmt.Sprint(it.VideoInfo.Year))
		if len(yearStr) == 4 && yearStr != "0000" && !strings.Contains(title, yearStr) {
			title = fmt.Sprintf("%s (%s)", title, yearStr)
		}

		var eps []DanmakuSearchEpisode
		if typeNorm == "movie" {
			for _, ep := range it.VideoInfo.PlaySites[qqSiteIdx].EpisodeInfoList {
				vid := strings.TrimSpace(ep.ID)
				if vid == "" {
					continue
				}
				epTitle := strings.TrimSpace(ep.Title)
				if epTitle == "" || epTitle == "立即播放" {
					epTitle = "正片"
				}
				eps = append(eps, DanmakuSearchEpisode{
					EpisodeID:    "qq:" + vid,
					EpisodeTitle: epTitle,
					EpisodeNum:   1,
				})
			}
		} else {
			if fetched, fErr := fetchBuiltinTencentEpisodes(ctx, client, cid); fErr == nil && len(fetched) > 0 {
				eps = fetched
			} else {
				for idx, ep := range it.VideoInfo.PlaySites[qqSiteIdx].EpisodeInfoList {
					vid := strings.TrimSpace(ep.ID)
					if vid == "" {
						continue
					}
					epTitle := strings.TrimSpace(ep.Title)
					if epTitle == "" || epTitle == "立即播放" {
						epTitle = fmt.Sprintf("第%d集", idx+1)
					}
					eps = append(eps, DanmakuSearchEpisode{
						EpisodeID:    "qq:" + vid,
						EpisodeTitle: epTitle,
						EpisodeNum:   extractEpisodeNumberFromTitle(epTitle),
					})
				}
			}
		}
		if len(eps) == 0 {
			continue
		}
		results = append(results, DanmakuSearchAnime{
			ProviderID:   builtinProviderTencent,
			ProviderName: builtinProviderDisplayName(builtinProviderTencent),
			AnimeID:      "qq:" + cid,
			AnimeTitle:   title,
			Type:         typeNorm,
			Episodes:     eps,
		})
		if len(results) >= 6 {
			break
		}
	}
	return results, nil
}

func fetchBuiltinTencentEpisodes(ctx context.Context, client *http.Client, cid string) ([]DanmakuSearchEpisode, error) {
	reqBody, _ := json.Marshal(map[string]any{
		"page_params": map[string]string{
			"req_from":         "web_vsite",
			"page_id":          "vsite_episode_list",
			"page_type":        "detail_operation",
			"id_type":          "1",
			"page_size":        "100",
			"cid":              cid,
			"vid":              "",
			"lid":              "",
			"page_num":         "",
			"page_context":     "",
			"detail_page_type": "1",
		},
		"has_cache": 1,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://pbaccess.video.qq.com/trpc.universal_backend_service.page_server_rpc.PageServer/GetPageData?video_appid=3000010&vplatform=2",
		bytes.NewReader(reqBody),
	)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", builtinUA)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://v.qq.com")
	req.Header.Set("Referer", "https://v.qq.com/")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("tencent episodes HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, err
	}

	var parsed struct {
		Data struct {
			ModuleListDatas []struct {
				ModuleDatas []struct {
					ItemDataLists struct {
						ItemDatas []struct {
							ItemParams struct {
								VID       string `json:"vid"`
								Title     string `json:"title"`
								PlayTitle string `json:"play_title"`
								IsTrailer string `json:"is_trailer"`
							} `json:"item_params"`
						} `json:"item_datas"`
					} `json:"item_data_lists"`
				} `json:"module_datas"`
			} `json:"module_list_datas"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}

	eps := make([]DanmakuSearchEpisode, 0, 32)
	seenVID := make(map[string]struct{})
	for _, ml := range parsed.Data.ModuleListDatas {
		for _, md := range ml.ModuleDatas {
			for _, it := range md.ItemDataLists.ItemDatas {
				p := it.ItemParams
				vid := strings.TrimSpace(p.VID)
				if vid == "" || p.IsTrailer == "1" {
					continue
				}
				if _, dup := seenVID[vid]; dup {
					continue
				}
				// 跳过明显花絮/彩蛋（仅保留正片集）
				if strings.Contains(p.Title, "彩蛋") || strings.Contains(p.Title, "花絮") || strings.Contains(p.Title, "预告") {
					continue
				}
				seenVID[vid] = struct{}{}
				epNum, _ := strconv.Atoi(strings.TrimSpace(p.Title))
				epTitle := strings.TrimSpace(p.PlayTitle)
				if epTitle == "" {
					if epNum > 0 {
						epTitle = fmt.Sprintf("第%d集", epNum)
					} else {
						epTitle = strings.TrimSpace(p.Title)
					}
				}
				if epNum <= 0 {
					epNum = extractEpisodeNumberFromTitle(epTitle)
				}
				eps = append(eps, DanmakuSearchEpisode{
					EpisodeID:    "qq:" + vid,
					EpisodeTitle: epTitle,
					EpisodeNum:   epNum,
				})
			}
		}
	}
	return eps, nil
}

func fetchBuiltinTencentComments(ctx context.Context, client *http.Client, episodeID string) ([]DanmakuRawComment, error) {
	vid := strings.TrimPrefix(strings.TrimSpace(episodeID), "qq:")
	if vid == "" {
		return nil, errors.New("无效的腾讯视频 vid")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("https://dm.video.qq.com/barrage/base/%s", url.PathEscape(vid)), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", builtinUA)
	req.Header.Set("Referer", "https://v.qq.com/")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	baseRaw, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	resp.Body.Close()
	if err != nil || resp.StatusCode >= 400 {
		return nil, fmt.Errorf("tencent barrage base HTTP %d", resp.StatusCode)
	}

	var base struct {
		SegmentIndex map[string]struct {
			SegmentName string `json:"segment_name"`
		} `json:"segment_index"`
	}
	if err := json.Unmarshal(baseRaw, &base); err != nil || len(base.SegmentIndex) == 0 {
		return nil, errors.New("腾讯视频暂无弹幕分片")
	}

	type segEntry struct {
		Offset int64
		Name   string
	}
	segs := make([]segEntry, 0, len(base.SegmentIndex))
	for k, v := range base.SegmentIndex {
		if strings.TrimSpace(v.SegmentName) == "" {
			continue
		}
		off, _ := strconv.ParseInt(k, 10, 64)
		segs = append(segs, segEntry{Offset: off, Name: v.SegmentName})
	}
	sort.Slice(segs, func(i, j int) bool { return segs[i].Offset < segs[j].Offset })

	// 全片均匀采样最多 45 个 30 秒分片（约 1~2 秒拉完，均匀覆盖整部电影/剧集并拿到数千条精华弹幕）
	const maxQQSegments = 45
	if len(segs) > maxQQSegments {
		sampled := make([]segEntry, 0, maxQQSegments)
		step := float64(len(segs)-1) / float64(maxQQSegments-1)
		for i := 0; i < maxQQSegments; i++ {
			idx := int(float64(i)*step + 0.5)
			if idx >= len(segs) {
				idx = len(segs) - 1
			}
			sampled = append(sampled, segs[idx])
		}
		segs = sampled
	}

	type segResult struct {
		items []DanmakuRawComment
	}
	results := make([]segResult, len(segs))
	sem := make(chan struct{}, 5)
	var wg sync.WaitGroup
	for idx, seg := range segs {
		wg.Add(1)
		go func(i int, s segEntry) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			segURL := fmt.Sprintf("https://dm.video.qq.com/barrage/segment/%s/%s", url.PathEscape(vid), strings.TrimLeft(s.Name, "/"))
			sReq, err := http.NewRequestWithContext(ctx, http.MethodGet, segURL, nil)
			if err != nil {
				return
			}
			sReq.Header.Set("User-Agent", builtinUA)
			sReq.Header.Set("Referer", "https://v.qq.com/")
			sResp, err := client.Do(sReq)
			if err != nil {
				return
			}
			sRaw, rErr := io.ReadAll(io.LimitReader(sResp.Body, 2*1024*1024))
			sResp.Body.Close()
			if rErr != nil || sResp.StatusCode >= 400 {
				return
			}
			var sd struct {
				BarrageList []struct {
					ID           string `json:"id"`
					TimeOffset   string `json:"time_offset"`
					UpCount      string `json:"up_count"`
					Content      string `json:"content"`
					ContentStyle string `json:"content_style"`
					Nick         string `json:"nick"`
				} `json:"barrage_list"`
			}
			if json.Unmarshal(sRaw, &sd) != nil {
				return
			}
			out := make([]DanmakuRawComment, 0, len(sd.BarrageList))
			for _, b := range sd.BarrageList {
				text := normalizeDanmakuText(b.Content)
				if text == "" || ContainsMagnetLink(text) {
					continue
				}
				ms, _ := strconv.ParseFloat(strings.TrimSpace(b.TimeOffset), 64)
				likes, _ := strconv.Atoi(strings.TrimSpace(b.UpCount))
				color := extractTencentColor(b.ContentStyle)
				out = append(out, DanmakuRawComment{
					SourceID: strings.TrimSpace(b.ID),
					Author:   strings.TrimSpace(b.Nick),
					Content:  text,
					Position: ms / 1000.0,
					Color:    color,
					Mode:     "scroll",
					Likes:    likes,
				})
			}
			results[i].items = out
		}(idx, seg)
	}
	wg.Wait()

	all := make([]DanmakuRawComment, 0, 1024)
	for _, r := range results {
		all = append(all, r.items...)
	}
	if len(all) == 0 {
		return nil, errors.New("未拉取到腾讯视频弹幕")
	}
	return all, nil
}

func extractTencentColor(styleJSON string) string {
	styleJSON = strings.TrimSpace(styleJSON)
	if styleJSON == "" {
		return "#ffffff"
	}
	var st struct {
		Color string `json:"color"`
	}
	if json.Unmarshal([]byte(styleJSON), &st) == nil {
		c := strings.TrimPrefix(strings.TrimSpace(st.Color), "#")
		if len(c) == 6 {
			candidate := "#" + strings.ToLower(c)
			if danmakuHexColorRegex.MatchString(candidate) {
				return candidate
			}
		}
	}
	return "#ffffff"
}

// ==================== 爱奇艺 内置免配置源 ====================

func searchBuiltinIQiyi(ctx context.Context, client *http.Client, keyword string) ([]DanmakuSearchAnime, error) {
	q := url.Values{}
	q.Set("if", "html5")
	q.Set("key", keyword)
	q.Set("pageNum", "1")
	q.Set("pos", "1")
	q.Set("pageSize", "8")
	q.Set("site", "iqiyi")

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://search.video.iqiyi.com/o?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", builtinUA)
	req.Header.Set("Referer", "https://www.iqiyi.com/")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("iqiyi search HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, err
	}

	var parsed struct {
		Data struct {
			DocInfos []struct {
				AlbumDocInfo *struct {
					AlbumID         json.Number `json:"albumId"`
					AlbumTitle      string      `json:"albumTitle"`
					Channel         string      `json:"channel"`
					ReleaseDate     string      `json:"releaseDate"`
					ItemTotalNumber int         `json:"itemTotalNumber"`
					VideoInfos      []struct {
						TvID       json.Number `json:"tvId"`
						ItemTitle  string      `json:"itemTitle"`
						ItemNumber int         `json:"itemNumber"`
					} `json:"videoinfos"`
				} `json:"albumDocInfo"`
			} `json:"docinfos"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}

	results := make([]DanmakuSearchAnime, 0, 6)
	seenAlbum := make(map[string]struct{})
	for _, doc := range parsed.Data.DocInfos {
		info := doc.AlbumDocInfo
		if info == nil {
			continue
		}
		aid := strings.TrimSpace(info.AlbumID.String())
		if aid == "" || aid == "0" {
			continue
		}
		if _, dup := seenAlbum[aid]; dup {
			continue
		}
		seenAlbum[aid] = struct{}{}

		title := danmakuStripHTML(info.AlbumTitle)
		if title == "" {
			continue
		}
		typeNorm := normalizeBuiltinMediaType(info.Channel)
		if len(info.ReleaseDate) >= 4 {
			yr := info.ReleaseDate[:4]
			if !strings.Contains(title, yr) {
				title = fmt.Sprintf("%s (%s)", title, yr)
			}
		}

		var eps []DanmakuSearchEpisode
		if info.ItemTotalNumber > len(info.VideoInfos) && typeNorm != "movie" {
			if fullEps, fErr := fetchBuiltinIQiyiAlbumEpisodes(ctx, client, aid); fErr == nil && len(fullEps) > 0 {
				eps = fullEps
			}
		}
		if len(eps) == 0 {
			for idx, v := range info.VideoInfos {
				tvid := strings.TrimSpace(v.TvID.String())
				if tvid == "" || tvid == "0" {
					continue
				}
				epTitle := strings.TrimSpace(v.ItemTitle)
				if epTitle == "" {
					if typeNorm == "movie" {
						epTitle = "正片"
					} else {
						epTitle = fmt.Sprintf("第%d集", idx+1)
					}
				}
				epNum := v.ItemNumber
				if epNum <= 0 {
					epNum = extractEpisodeNumberFromTitle(epTitle)
				}
				eps = append(eps, DanmakuSearchEpisode{
					EpisodeID:    "iqiyi:" + tvid,
					EpisodeTitle: epTitle,
					EpisodeNum:   epNum,
				})
			}
		}
		if len(eps) == 0 {
			continue
		}
		results = append(results, DanmakuSearchAnime{
			ProviderID:   builtinProviderIQiyi,
			ProviderName: builtinProviderDisplayName(builtinProviderIQiyi),
			AnimeID:      "iqiyi:" + aid,
			AnimeTitle:   title,
			Type:         typeNorm,
			Episodes:     eps,
		})
		if len(results) >= 6 {
			break
		}
	}
	return results, nil
}

func fetchBuiltinIQiyiAlbumEpisodes(ctx context.Context, client *http.Client, albumID string) ([]DanmakuSearchEpisode, error) {
	u := fmt.Sprintf("https://pcw-api.iqiyi.com/albums/album/avlistinfo?aid=%s&page=1&size=100", url.QueryEscape(albumID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", builtinUA)
	req.Header.Set("Referer", "https://www.iqiyi.com/")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("iqiyi album HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Data struct {
			EpsodeList []struct {
				TvID  json.Number `json:"tvId"`
				Order int         `json:"order"`
				Name  string      `json:"name"`
			} `json:"epsodelist"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	eps := make([]DanmakuSearchEpisode, 0, len(parsed.Data.EpsodeList))
	for _, ep := range parsed.Data.EpsodeList {
		tvid := strings.TrimSpace(ep.TvID.String())
		if tvid == "" || tvid == "0" {
			continue
		}
		epTitle := strings.TrimSpace(ep.Name)
		if epTitle == "" {
			epTitle = fmt.Sprintf("第%d集", ep.Order)
		}
		eps = append(eps, DanmakuSearchEpisode{
			EpisodeID:    "iqiyi:" + tvid,
			EpisodeTitle: epTitle,
			EpisodeNum:   ep.Order,
		})
	}
	return eps, nil
}

type iqiyiBulletXML struct {
	Entries []struct {
		BulletInfos []struct {
			ContentID string  `xml:"contentId"`
			Content   string  `xml:"content"`
			ShowTime  float64 `xml:"showTime"`
			Color     string  `xml:"color"`
			Position  int     `xml:"position"`
			LikeCount int     `xml:"likeCount"`
		} `xml:"list>bulletInfo"`
	} `xml:"data>entry"`
}

func fetchBuiltinIQiyiComments(ctx context.Context, client *http.Client, episodeID string, durationSec int) ([]DanmakuRawComment, error) {
	tvid := strings.TrimPrefix(strings.TrimSpace(episodeID), "iqiyi:")
	if len(tvid) < 4 {
		return nil, errors.New("无效的爱奇艺 tvId")
	}
	p1 := tvid[len(tvid)-4 : len(tvid)-2]
	p2 := tvid[len(tvid)-2:]

	// 每页 300 秒（5 分钟）；根据片长估算页数，上限 32 页（160 分钟）
	maxPages := 24
	if durationSec > 0 {
		maxPages = (durationSec / 300) + 2
		if maxPages < 6 {
			maxPages = 6
		}
		if maxPages > 36 {
			maxPages = 36
		}
	}

	type pageRes struct {
		items []DanmakuRawComment
		miss  bool
	}
	pages := make([]pageRes, maxPages)
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for page := 1; page <= maxPages; page++ {
		wg.Add(1)
		go func(pg int) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			u := fmt.Sprintf("https://cmts.iqiyi.com/bullet/%s/%s/%s_300_%d.z", p1, p2, url.PathEscape(tvid), pg)
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
			if err != nil {
				pages[pg-1].miss = true
				return
			}
			req.Header.Set("User-Agent", builtinUA)
			req.Header.Set("Referer", "https://www.iqiyi.com/")
			resp, err := client.Do(req)
			if err != nil {
				pages[pg-1].miss = true
				return
			}
			body, rErr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
			resp.Body.Close()
			if rErr != nil || resp.StatusCode >= 400 || len(body) == 0 {
				pages[pg-1].miss = true
				return
			}
			zr, zErr := zlib.NewReader(bytes.NewReader(body))
			if zErr != nil {
				pages[pg-1].miss = true
				return
			}
			xmlData, dErr := io.ReadAll(io.LimitReader(zr, maxDanmakuXMLBytes))
			_ = zr.Close()
			if dErr != nil || len(xmlData) == 0 {
				pages[pg-1].miss = true
				return
			}
			var doc iqiyiBulletXML
			if xml.Unmarshal(sanitizeXMLBytes(xmlData), &doc) != nil {
				return
			}
			out := make([]DanmakuRawComment, 0, 256)
			for _, entry := range doc.Entries {
				for _, b := range entry.BulletInfos {
					text := normalizeDanmakuText(b.Content)
					if text == "" || ContainsMagnetLink(text) {
						continue
					}
					color := "#ffffff"
					c := strings.TrimPrefix(strings.TrimSpace(b.Color), "#")
					if len(c) == 6 && danmakuHexColorRegex.MatchString("#"+c) {
						color = "#" + strings.ToLower(c)
					}
					mode := "scroll"
					if b.Position == 1 {
						mode = "top"
					} else if b.Position == 2 {
						mode = "bottom"
					}
					out = append(out, DanmakuRawComment{
						SourceID: strings.TrimSpace(b.ContentID),
						Content:  text,
						Position: b.ShowTime,
						Color:    color,
						Mode:     mode,
						Likes:    b.LikeCount,
					})
				}
			}
			pages[pg-1].items = out
		}(page)
	}
	wg.Wait()

	all := make([]DanmakuRawComment, 0, 1024)
	for _, p := range pages {
		all = append(all, p.items...)
	}
	if len(all) == 0 {
		return nil, errors.New("未拉取到爱奇艺弹幕")
	}
	return all, nil
}

// ==================== 内置多源调度（自动匹配 + 手动搜索 + 手动拉取） ====================

func normalizeBuiltinMediaType(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(lower, "电影") || strings.Contains(lower, "movie"):
		return "movie"
	case strings.Contains(lower, "动漫") || strings.Contains(lower, "番剧") || strings.Contains(lower, "国创") || strings.Contains(lower, "anime"):
		return "tvseries"
	case strings.Contains(lower, "电视") || strings.Contains(lower, "剧") || strings.Contains(lower, "综艺") || strings.Contains(lower, "纪录"):
		return "tvseries"
	default:
		return lower
	}
}

func danmakuMinInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// searchBuiltinProviders 并发查询内置三平台（B站 / 腾讯视频 / 爱奇艺）候选作品与分集。
func (s *DanmakuService) searchBuiltinProviders(ctx context.Context, keyword, providerID string, preferBangumi bool) []DanmakuSearchAnime {
	client := newBuiltinHTTPClient(s.cfg, 10*time.Second)
	order := []string{builtinProviderBilibili, builtinProviderTencent, builtinProviderIQiyi}
	if providerID != "" {
		order = []string{providerID}
	}

	buckets := make([][]DanmakuSearchAnime, len(order))
	var wg sync.WaitGroup
	for idx, pid := range order {
		wg.Add(1)
		go func(i int, id string) {
			defer wg.Done()
			var (
				list []DanmakuSearchAnime
				err  error
			)
			switch id {
			case builtinProviderBilibili:
				list, err = searchBuiltinBilibili(ctx, client, keyword, preferBangumi)
			case builtinProviderTencent:
				list, err = searchBuiltinTencent(ctx, client, keyword)
			case builtinProviderIQiyi:
				list, err = searchBuiltinIQiyi(ctx, client, keyword)
			}
			if err == nil && len(list) > 0 {
				buckets[i] = list
			}
		}(idx, pid)
	}
	wg.Wait()

	out := make([]DanmakuSearchAnime, 0, 12)
	for _, b := range buckets {
		out = append(out, b...)
	}
	return out
}

// fetchBuiltinComments 根据内置源 ID 与分集 ID 拉取真实弹幕。
func (s *DanmakuService) fetchBuiltinComments(ctx context.Context, providerID, episodeID string, durationSec int) ([]DanmakuRawComment, error) {
	client := newBuiltinHTTPClient(s.cfg, 14*time.Second)
	switch providerID {
	case builtinProviderBilibili:
		return fetchBuiltinBilibiliComments(ctx, client, episodeID)
	case builtinProviderTencent:
		return fetchBuiltinTencentComments(ctx, client, episodeID)
	case builtinProviderIQiyi:
		return fetchBuiltinIQiyiComments(ctx, client, episodeID, durationSec)
	default:
		return nil, fmt.Errorf("未知内置弹幕源: %s", providerID)
	}
}

// autoMatchBuiltinProviders 零配置开箱自动匹配：按顺序尝试 B站 / 腾讯视频 / 爱奇艺，首个成功抓到弹幕的即刻返回。
func (s *DanmakuService) autoMatchBuiltinProviders(ctx context.Context, media *model.Media, series *model.Series, keywords []string, durationSec int) (*danmakuMatchCandidate, []DanmakuRawComment) {
	if media == nil || len(keywords) == 0 {
		return nil, nil
	}
	preferBangumi := media.BangumiID > 0 ||
		strings.Contains(strings.ToLower(media.Genres), "动画") ||
		strings.Contains(strings.ToLower(media.Genres), "动漫") ||
		strings.Contains(strings.ToLower(media.Genres), "animation")

	order := []string{builtinProviderBilibili, builtinProviderTencent, builtinProviderIQiyi}
	if preferBangumi {
		order = []string{builtinProviderBilibili, builtinProviderIQiyi, builtinProviderTencent}
	}

	client := newBuiltinHTTPClient(s.cfg, 12*time.Second)
	for _, pid := range order {
		if ctx.Err() != nil {
			return nil, nil
		}
		for kwIdx, kw := range keywords {
			if kwIdx >= 2 {
				break // 最多试前两个最准确的片名，避免拖慢首屏
			}
			var (
				animes []DanmakuSearchAnime
				err    error
			)
			switch pid {
			case builtinProviderBilibili:
				animes, err = searchBuiltinBilibili(ctx, client, kw, preferBangumi)
			case builtinProviderTencent:
				animes, err = searchBuiltinTencent(ctx, client, kw)
			case builtinProviderIQiyi:
				animes, err = searchBuiltinIQiyi(ctx, client, kw)
			}
			if err != nil || len(animes) == 0 {
				continue
			}
			cand := pickBestEpisodeCandidate(media, series, animes)
			if cand == nil {
				continue
			}
			// 电影模式下要求标题基本靠谱，避免把同名纪录片或完全不相关的作品强配上去
			if cand.Score < 50 {
				continue
			}
			raw, fErr := s.fetchBuiltinComments(ctx, pid, cand.EpisodeID, durationSec)
			if fErr != nil || len(raw) == 0 {
				continue
			}
			cand.Source = "builtin"
			cand.MatchType = "auto_builtin"
			return cand, raw
		}
	}
	return nil, nil
}
