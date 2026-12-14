package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// ==================== 正式版 Context 感知与严格身份校验适配器 ====================

var (
	reJavBusDirector = regexp.MustCompile(`(?is)導演:</span>\s*<a[^>]*>([^<]+)</a>`)
	reJavBusH3       = regexp.MustCompile(`(?is)<h3[^>]*>([\s\S]*?)</h3>`)
	reJavDBTitleH2   = regexp.MustCompile(`(?is)<h2[^>]*class="title[^"]*"[^>]*>([\s\S]*?)</h2>`)
	reJavDBStrong    = regexp.MustCompile(`(?is)<strong[^>]*>([\s\S]*?)</strong>`)
	reAnchorHref     = regexp.MustCompile(`(?is)<a[^>]+href="([^"]+)"[^>]*>([\s\S]*?)</a>`)
	reFC2TitleNum    = regexp.MustCompile(`(?i)FC2[-_ ]?(?:PPV[-_ ]?)?(\d{5,8})`)
)

// resolveRelativeURL 将相对路径基于 baseURL 规范化为绝对 URL
func resolveRelativeURL(baseURL, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		return raw
	}
	if strings.HasPrefix(raw, "//") {
		return "https:" + raw
	}
	base, err := url.Parse(baseURL)
	if err != nil {
		return cleanURL(raw)
	}
	ref, err := url.Parse(raw)
	if err != nil {
		return cleanURL(raw)
	}
	return base.ResolveReference(ref).String()
}

// ---------- 1. JavBus ----------

func (s *AdultScraperService) scrapeJavBusCtx(ctx context.Context, code string) (*AdultMetadata, error) {
	baseURL := s.resolveSourceBaseURL("javbus", s.cfg.AdultScraper.JavBusURL, "https://www.javbus.com")
	targetURL := fmt.Sprintf("%s/%s", baseURL, url.PathEscape(code))

	body, _, err := s.doSourceRequest(ctx, "javbus", func() (*http.Request, error) {
		req, err := http.NewRequest(http.MethodGet, targetURL, nil)
		if err != nil {
			return nil, err
		}
		s.applyBrowserHeaders(req)
		req.Header.Set("Referer", baseURL+"/")
		return req, nil
	})
	if err != nil {
		return nil, err
	}

	meta, err := s.parseJavBusHTMLStrict(body, code, baseURL)
	if err != nil {
		return nil, err
	}
	meta.SourceURL = targetURL
	return meta, nil
}

func (s *AdultScraperService) parseJavBusHTMLStrict(htmlBody, expectedCode, baseURL string) (*AdultMetadata, error) {
	// 1. 独立提取页面实际番号（严禁拿查询词回填充当证据）
	actualCode := ""
	if m := reJavBusActualCode.FindStringSubmatch(htmlBody); len(m) > 1 {
		actualCode = extractCleanText(m[1])
	}
	if actualCode == "" {
		if m := reJavBusH3.FindStringSubmatch(htmlBody); len(m) > 1 {
			h3Text := extractCleanText(m[1])
			cands := scanCodeCandidates(h3Text, "source")
			if len(cands) > 0 {
				actualCode = cands[0].CanonicalCode
			}
		}
	}
	if err := verifySourceIdentity("javbus", expectedCode, actualCode); err != nil {
		return nil, err
	}

	meta, err := s.parseJavBusHTML(htmlBody, actualCode)
	if err != nil {
		return nil, newJavError(JavErrParseChanged, "javbus", err.Error(), err)
	}
	meta.Code = NormalizeJavCode(actualCode)
	meta.ActualCode = actualCode
	meta.SourceID = actualCode
	meta.RatingScale = 10
	meta.Title = extractCleanText(meta.Title)
	if meta.OriginalTitle == "" {
		meta.OriginalTitle = meta.Title
	}
	if meta.Cover != "" {
		meta.Cover = resolveRelativeURL(baseURL, meta.Cover)
	}
	if meta.Thumb != "" {
		meta.Thumb = resolveRelativeURL(baseURL, meta.Thumb)
	}
	if m := reJavBusDirector.FindStringSubmatch(htmlBody); len(m) > 1 && meta.Director == "" {
		meta.Director = extractCleanText(m[1])
	}
	for i, u := range meta.ExtraFanart {
		meta.ExtraFanart[i] = resolveRelativeURL(baseURL, u)
	}
	for name, u := range meta.ActorPhotos {
		meta.ActorPhotos[name] = resolveRelativeURL(baseURL, u)
	}
	return meta, nil
}

// ---------- 2. JavDB ----------

func (s *AdultScraperService) scrapeJavDBCtx(ctx context.Context, code string) (*AdultMetadata, error) {
	baseURL := s.resolveSourceBaseURL("javdb", s.cfg.AdultScraper.JavDBURL, "https://javdb.com")
	searchURL := fmt.Sprintf("%s/search?q=%s&f=all", baseURL, url.QueryEscape(code))

	searchBody, _, err := s.doSourceRequest(ctx, "javdb", func() (*http.Request, error) {
		req, err := http.NewRequest(http.MethodGet, searchURL, nil)
		if err != nil {
			return nil, err
		}
		s.applyBrowserHeaders(req)
		req.Header.Set("Referer", baseURL+"/")
		return req, nil
	})
	if err != nil {
		return nil, err
	}

	detailPath := extractJavDBExactDetailPath(searchBody, code)
	if detailPath == "" {
		return nil, newJavError(JavErrNotFound, "javdb", fmt.Sprintf("JavDB 未找到精确匹配的番号: %s", code), nil)
	}

	detailURL := resolveRelativeURL(baseURL, detailPath)
	detailBody, _, err := s.doSourceRequest(ctx, "javdb", func() (*http.Request, error) {
		req, err := http.NewRequest(http.MethodGet, detailURL, nil)
		if err != nil {
			return nil, err
		}
		s.applyBrowserHeaders(req)
		req.Header.Set("Referer", searchURL)
		return req, nil
	})
	if err != nil {
		return nil, err
	}

	meta, err := s.parseJavDBHTMLStrict(detailBody, code, detailURL)
	if err != nil {
		return nil, err
	}
	meta.SourceURL = detailURL
	return meta, nil
}

// extractJavDBExactDetailPath 严格按规范番号匹配搜索结果，绝不盲选第一条！
func extractJavDBExactDetailPath(searchHTML, expectedCode string) string {
	matches := reJavDBSearchItem.FindAllStringSubmatch(searchHTML, 40)
	for _, m := range matches {
		href := m[1]
		inner := m[2]
		if href == "" {
			href = m[3]
			inner = m[4]
		}
		if href == "" {
			continue
		}
		// 优先提取卡片里 <strong>CODE</strong>
		if cm := reJavDBSearchCode.FindStringSubmatch(inner); len(cm) > 1 {
			itemCode := extractCleanText(cm[1])
			if CodesEquivalent(expectedCode, itemCode) {
				return href
			}
			continue
		}
		if sm := reJavDBStrong.FindStringSubmatch(inner); len(sm) > 1 {
			itemCode := extractCleanText(sm[1])
			if CodesEquivalent(expectedCode, itemCode) {
				return href
			}
			continue
		}
		// 回退扫描卡片纯文本中所有番号候选，必须精确等价
		cands := scanCodeCandidates(extractCleanText(inner), "source")
		for _, c := range cands {
			if CodesEquivalent(expectedCode, c.CanonicalCode) {
				return href
			}
		}
	}
	return ""
}

func (s *AdultScraperService) parseJavDBHTMLStrict(htmlBody, expectedCode, detailURL string) (*AdultMetadata, error) {
	actualCode := ""
	if m := reJavDBActualCode.FindStringSubmatch(htmlBody); len(m) > 1 {
		txt := extractCleanText(m[1])
		// 详情页常见 "<span class='value'>SSIS-001</span>" 或含复制按钮文本
		cands := scanCodeCandidates(txt, "source")
		if len(cands) > 0 {
			actualCode = cands[0].CanonicalCode
		} else {
			actualCode = strings.Fields(txt)[0]
		}
	}
	if actualCode == "" {
		if m := reJavDBTitleH2.FindStringSubmatch(htmlBody); len(m) > 1 {
			cands := scanCodeCandidates(extractCleanText(m[1]), "source")
			if len(cands) > 0 {
				actualCode = cands[0].CanonicalCode
			}
		}
	}
	if err := verifySourceIdentity("javdb", expectedCode, actualCode); err != nil {
		return nil, err
	}

	meta, err := s.parseJavDBHTML(htmlBody, actualCode)
	if err != nil {
		return nil, newJavError(JavErrParseChanged, "javdb", err.Error(), err)
	}
	meta.Code = NormalizeJavCode(actualCode)
	meta.ActualCode = actualCode
	meta.SourceID = strings.TrimPrefix(detailURL, strings.TrimRight(detailURL, "/"))
	if idx := strings.Index(detailURL, "/v/"); idx >= 0 {
		meta.SourceID = strings.Trim(detailURL[idx+3:], "/")
	}
	meta.RatingScale = 5 // JavDB 固定为 5 分制，显式声明以供统一换算
	meta.Title = extractCleanText(meta.Title)
	if meta.OriginalTitle == "" {
		meta.OriginalTitle = meta.Title
	}
	return meta, nil
}

// ---------- 3. FANZA (DMM) ----------

func (s *AdultScraperService) scrapeFanzaCtx(ctx context.Context, code string) (*AdultMetadata, error) {
	baseURL := s.resolveSourceBaseURL("fanza", s.cfg.AdultScraper.FanzaURL, "https://www.dmm.co.jp")
	fanzaCode := buildFanzaCID(code)
	searchURL := fmt.Sprintf("%s/search/=/searchstr=%s", baseURL, url.PathEscape(fanzaCode))

	fetch := func(targetURL, referer string) (string, error) {
		body, _, err := s.doSourceRequest(ctx, "fanza", func() (*http.Request, error) {
			req, err := http.NewRequest(http.MethodGet, targetURL, nil)
			if err != nil {
				return nil, err
			}
			s.applyBrowserHeaders(req)
			req.AddCookie(&http.Cookie{Name: "age_check_done", Value: "1"})
			req.AddCookie(&http.Cookie{Name: "ckcy", Value: "1"})
			if referer != "" {
				req.Header.Set("Referer", referer)
			}
			return req, nil
		})
		return body, err
	}

	searchHTML, err := fetch(searchURL, baseURL+"/")
	if err != nil {
		return nil, err
	}

	detailURL := ""
	for _, re := range []*regexp.Regexp{fanzaSearchLinkRe, fanzaSearchLinkRe2} {
		for _, m := range re.FindAllStringSubmatch(searchHTML, 20) {
			if len(m) > 1 {
				if cm := fanzaTrailerAPIRe.FindStringSubmatch(m[1]); len(cm) > 1 {
					if CodesEquivalent(code, cm[1]) {
						detailURL = m[1]
						break
					}
				}
			}
		}
		if detailURL != "" {
			break
		}
	}

	var detailHTML string
	if detailURL != "" {
		detailHTML, err = fetch(detailURL, searchURL)
		if err != nil {
			return nil, err
		}
	} else {
		for _, padded := range buildFanzaCIDCandidates(code) {
			directURL := fmt.Sprintf("%s/digital/videoa/-/detail/=/cid=%s/", baseURL, padded)
			h, e := fetch(directURL, baseURL+"/")
			if e == nil && strings.Contains(h, `id="title"`) {
				detailURL = directURL
				detailHTML = h
				break
			}
		}
	}

	if detailHTML == "" {
		return nil, newJavError(JavErrNotFound, "fanza", fmt.Sprintf("FANZA 未找到精确匹配的番号: %s", code), nil)
	}

	actualCode := ""
	if m := fanzaContentIDRe.FindStringSubmatch(detailHTML); len(m) > 1 {
		actualCode = extractCleanText(m[1])
	}
	if actualCode == "" {
		if cm := fanzaTrailerAPIRe.FindStringSubmatch(detailURL); len(cm) > 1 {
			actualCode = cm[1]
		}
	}
	if err := verifySourceIdentity("fanza", code, actualCode); err != nil {
		return nil, err
	}

	meta, err := s.parseFanzaHTML(detailHTML, NormalizeJavCode(code), detailURL)
	if err != nil {
		return nil, newJavError(JavErrParseChanged, "fanza", err.Error(), err)
	}
	meta.Code = NormalizeJavCode(code)
	meta.ActualCode = actualCode
	meta.SourceID = actualCode
	meta.SourceURL = detailURL
	meta.RatingScale = 5
	meta.Title = extractCleanText(meta.Title)
	meta.Plot = extractCleanText(meta.Plot)
	return meta, nil
}

// ---------- 4. MGStage ----------

func (s *AdultScraperService) scrapeMGStageCtx(ctx context.Context, code string) (*AdultMetadata, error) {
	baseURL := s.resolveSourceBaseURL("mgstage", s.cfg.AdultScraper.MGStageURL, "https://www.mgstage.com")
	detailURL := fmt.Sprintf("%s/product/product_detail/%s/", baseURL, url.PathEscape(strings.ToUpper(code)))

	htmlBody, _, err := s.doSourceRequest(ctx, "mgstage", func() (*http.Request, error) {
		req, err := http.NewRequest(http.MethodGet, detailURL, nil)
		if err != nil {
			return nil, err
		}
		s.applyBrowserHeaders(req)
		req.AddCookie(&http.Cookie{Name: "adc", Value: "1"})
		req.Header.Set("Referer", baseURL+"/")
		return req, nil
	})
	if err != nil {
		return nil, err
	}

	actualCode := ""
	if m := reMGStageCode.FindStringSubmatch(htmlBody); len(m) > 1 {
		actualCode = extractCleanText(m[1])
	}
	if err := verifySourceIdentity("mgstage", code, actualCode); err != nil {
		return nil, err
	}

	meta, err := s.parseMGStageHTML(htmlBody, actualCode)
	if err != nil {
		return nil, newJavError(JavErrParseChanged, "mgstage", err.Error(), err)
	}
	meta.Code = NormalizeJavCode(actualCode)
	meta.ActualCode = actualCode
	meta.SourceID = actualCode
	meta.SourceURL = detailURL
	meta.RatingScale = 5
	meta.Title = extractCleanText(meta.Title)
	meta.Plot = extractCleanText(meta.Plot)
	return meta, nil
}

// ---------- 5. FC2Hub ----------

func (s *AdultScraperService) scrapeFC2HubCtx(ctx context.Context, code string) (*AdultMetadata, error) {
	fc2Num := extractFC2Number(code)
	if fc2Num == "" {
		return nil, newJavError(JavErrNotFound, "fc2hub", "非 FC2 番号，跳过 FC2Hub", nil)
	}
	baseURL := s.resolveSourceBaseURL("fc2hub", s.cfg.AdultScraper.FC2HubURL, "https://fc2hub.com")
	searchURL := fmt.Sprintf("%s/archive?kw=%s", baseURL, url.QueryEscape(fc2Num))

	searchHTML, _, err := s.doSourceRequest(ctx, "fc2hub", func() (*http.Request, error) {
		req, err := http.NewRequest(http.MethodGet, searchURL, nil)
		if err != nil {
			return nil, err
		}
		s.applyBrowserHeaders(req)
		req.Header.Set("Referer", baseURL+"/")
		return req, nil
	})
	if err != nil {
		return nil, err
	}

	detailPath := ""
	for _, m := range reFC2HubItem.FindAllStringSubmatch(searchHTML, 30) {
		if len(m) >= 3 && (strings.Contains(m[0], fc2Num) || strings.Contains(m[2], fc2Num)) {
			detailPath = m[1]
			break
		}
	}
	if detailPath == "" {
		return nil, newJavError(JavErrNotFound, "fc2hub", fmt.Sprintf("FC2Hub 未找到精确匹配的 FC2-PPV-%s", fc2Num), nil)
	}

	detailURL := resolveRelativeURL(baseURL, detailPath)
	detailHTML, _, err := s.doSourceRequest(ctx, "fc2hub", func() (*http.Request, error) {
		req, err := http.NewRequest(http.MethodGet, detailURL, nil)
		if err != nil {
			return nil, err
		}
		s.applyBrowserHeaders(req)
		req.Header.Set("Referer", searchURL)
		return req, nil
	})
	if err != nil {
		return nil, err
	}

	actualCode := ""
	if m := reFC2TitleNum.FindStringSubmatch(detailHTML); len(m) > 1 {
		actualCode = "FC2-PPV-" + m[1]
	}
	if err := verifySourceIdentity("fc2hub", code, actualCode); err != nil {
		return nil, err
	}

	meta, err := s.parseFC2HubHTML(detailHTML, NormalizeJavCode(actualCode), fc2Num)
	if err != nil {
		return nil, newJavError(JavErrParseChanged, "fc2hub", err.Error(), err)
	}
	meta.Code = NormalizeJavCode(actualCode)
	meta.ActualCode = actualCode
	meta.SourceID = fc2Num
	meta.SourceURL = detailURL
	meta.RatingScale = 10
	meta.Title = extractCleanText(meta.Title)
	meta.Plot = extractCleanText(meta.Plot)
	return meta, nil
}

// ---------- 6. JAV321 ----------

func (s *AdultScraperService) scrapeJav321Ctx(ctx context.Context, code string) (*AdultMetadata, error) {
	baseURL := s.resolveSourceBaseURL("jav321", s.cfg.AdultScraper.Jav321URL, "https://www.jav321.com")
	searchURL := baseURL + "/search"
	formData := url.Values{}
	formData.Set("sn", code)
	encoded := formData.Encode()

	htmlBody, _, err := s.doSourceRequest(ctx, "jav321", func() (*http.Request, error) {
		req, err := http.NewRequest(http.MethodPost, searchURL, strings.NewReader(encoded))
		if err != nil {
			return nil, err
		}
		s.applyBrowserHeaders(req)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Referer", baseURL+"/")
		return req, nil
	})
	if err != nil {
		return nil, err
	}

	actualCode := ""
	if m := reJav321Code.FindStringSubmatch(htmlBody); len(m) > 1 {
		actualCode = extractCleanText(m[1])
	}
	if actualCode == "" {
		if m := jav321TitleRe.FindStringSubmatch(htmlBody); len(m) > 1 {
			cands := scanCodeCandidates(extractCleanText(m[1]), "source")
			if len(cands) > 0 {
				actualCode = cands[0].CanonicalCode
			}
		}
	}
	if err := verifySourceIdentity("jav321", code, actualCode); err != nil {
		return nil, err
	}

	meta, err := s.parseJav321HTML(htmlBody, actualCode)
	if err != nil {
		return nil, newJavError(JavErrParseChanged, "jav321", err.Error(), err)
	}
	meta.Code = NormalizeJavCode(actualCode)
	meta.ActualCode = actualCode
	meta.SourceID = actualCode
	meta.SourceURL = searchURL
	meta.RatingScale = 5
	meta.Title = extractCleanText(meta.Title)
	meta.Plot = extractCleanText(meta.Plot)
	return meta, nil
}

// ---------- 7. Freejavbt ----------

func (s *AdultScraperService) scrapeFreejavbtCtx(ctx context.Context, code string) (*AdultMetadata, error) {
	baseURL := s.resolveSourceBaseURL("freejavbt", s.cfg.AdultScraper.FreejavbtURL, "https://freejavbt.com")
	searchURL := fmt.Sprintf("%s/search/%s", baseURL, url.PathEscape(code))

	searchHTML, _, err := s.doSourceRequest(ctx, "freejavbt", func() (*http.Request, error) {
		req, err := http.NewRequest(http.MethodGet, searchURL, nil)
		if err != nil {
			return nil, err
		}
		s.applyBrowserHeaders(req)
		req.Header.Set("Referer", baseURL+"/")
		return req, nil
	})
	if err != nil {
		return nil, err
	}

	detailPath := ""
	for _, m := range reFreejavbtItem.FindAllStringSubmatch(searchHTML, 30) {
		href, inner := m[1], m[2]
		if href == "" {
			href, inner = m[3], m[4]
		}
		if href == "" {
			continue
		}
		for _, c := range scanCodeCandidates(extractCleanText(inner)+" "+href, "source") {
			if CodesEquivalent(code, c.CanonicalCode) {
				detailPath = href
				break
			}
		}
		if detailPath != "" {
			break
		}
	}
	if detailPath == "" {
		return nil, newJavError(JavErrNotFound, "freejavbt", fmt.Sprintf("Freejavbt 未找到精确匹配的番号: %s", code), nil)
	}

	detailURL := resolveRelativeURL(baseURL, detailPath)
	detailHTML, _, err := s.doSourceRequest(ctx, "freejavbt", func() (*http.Request, error) {
		req, err := http.NewRequest(http.MethodGet, detailURL, nil)
		if err != nil {
			return nil, err
		}
		s.applyBrowserHeaders(req)
		req.Header.Set("Referer", searchURL)
		return req, nil
	})
	if err != nil {
		return nil, err
	}

	actualCode := ""
	if m := reFreejavbtCode.FindStringSubmatch(detailHTML); len(m) > 1 {
		actualCode = extractCleanText(m[1])
	}
	if actualCode == "" {
		if m := freejavbtTitleRe.FindStringSubmatch(detailHTML); len(m) > 1 {
			cands := scanCodeCandidates(extractCleanText(m[1]), "source")
			if len(cands) > 0 {
				actualCode = cands[0].CanonicalCode
			}
		}
	}
	if err := verifySourceIdentity("freejavbt", code, actualCode); err != nil {
		return nil, err
	}

	meta, err := s.parseFreejavbtHTML(detailHTML, actualCode)
	if err != nil {
		return nil, newJavError(JavErrParseChanged, "freejavbt", err.Error(), err)
	}
	meta.Code = NormalizeJavCode(actualCode)
	meta.ActualCode = actualCode
	meta.SourceID = actualCode
	meta.SourceURL = detailURL
	meta.RatingScale = 10
	meta.Title = extractCleanText(meta.Title)
	meta.Plot = extractCleanText(meta.Plot)
	return meta, nil
}

// ---------- 8. 可选 Python 微服务 Fallback ----------

func (s *AdultScraperService) scrapePythonServiceCtx(ctx context.Context, code string) (*AdultMetadata, error) {
	serviceURL := strings.TrimSpace(s.cfg.AdultScraper.PythonServiceURL)
	if serviceURL == "" {
		return nil, newJavError(JavErrDisabled, "python", "Python 刮削微服务未配置", nil)
	}
	apiURL := fmt.Sprintf("%s/api/scrape", strings.TrimRight(serviceURL, "/"))
	payload, _ := json.Marshal(map[string]any{
		"code":    code,
		"sources": []string{"javdb", "javbus", "fanza", "fc2"},
	})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL, bytes.NewReader(payload))
	if err != nil {
		return nil, newJavError(JavErrNetwork, "python", "构造 Python 请求失败: "+err.Error(), err)
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey := strings.TrimSpace(s.cfg.AdultScraper.PythonServiceAPIKey); apiKey != "" {
		req.Header.Set("X-API-Key", apiKey)
	}

	resp, err := s.getEffectiveHTTPClient().Do(req)
	if err != nil {
		return nil, newJavError(ClassifyJavError(err), "python", "Python 微服务请求失败: "+err.Error(), err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, newJavError(JavErrNetwork, "python", fmt.Sprintf("Python 微服务异常 HTTP %d: %s", resp.StatusCode, string(body)), nil)
	}

	var meta AdultMetadata
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxJavHTMLBytes)).Decode(&meta); err != nil {
		return nil, newJavError(JavErrParseChanged, "python", "解析 Python 微服务响应失败: "+err.Error(), err)
	}
	if err := verifySourceIdentity("python", code, meta.Code); err != nil {
		return nil, err
	}
	meta.ActualCode = meta.Code
	meta.Code = NormalizeJavCode(meta.Code)
	meta.Source = "python"
	return &meta, nil
}
