// Package service 番号元数据翻译服务
// 借鉴自 mdcx-master 的 translate 模块，支持多种翻译提供商
// 支持：Google / DeepLX / 百度 / 有道 / disabled（不翻译）
package service

import (
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ==================== 翻译入口 ====================

// TranslateAdultMetadata 翻译番号元数据的日文字段为中文
// 翻译：Title、Plot（保留原始值到 OriginalTitle、OriginalPlot）
func (s *AdultScraperService) TranslateAdultMetadata(meta *AdultMetadata) {
	if meta == nil {
		return
	}
	if !s.cfg.AdultScraper.EnableTranslate {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(s.cfg.AdultScraper.TranslateProvider))
	if provider == "disabled" {
		return
	}

	targetLang := s.cfg.AdultScraper.TranslateTargetLang
	if targetLang == "" {
		targetLang = "zh-CN"
	}

	translateOne := func(text, kind string) (string, error) {
		switch provider {
		case "", "auto", "ai", "free":
			mode := provider
			if mode == "" {
				mode = "auto"
			}
			translated, _, err := s.TranslateSmart(text, kind, mode, targetLang)
			return translated, err
		default:
			return s.translateText(text, "auto", targetLang, provider)
		}
	}

	// 标题翻译（保留原始标题）
	if meta.Title != "" && !isChineseText(meta.Title) {
		if translated, err := translateOne(meta.Title, "title"); err == nil && translated != "" {
			if meta.OriginalTitle == "" {
				meta.OriginalTitle = meta.Title
			}
			meta.Title = translated
		} else if err != nil {
			s.logger.Debugf("标题翻译失败: %v", err)
		}
	}

	// 简介翻译
	if meta.Plot != "" && !isChineseText(meta.Plot) {
		if translated, err := translateOne(meta.Plot, "plot"); err == nil && translated != "" {
			if meta.OriginalPlot == "" {
				meta.OriginalPlot = meta.Plot
			}
			meta.Plot = translated
		} else if err != nil {
			s.logger.Debugf("简介翻译失败: %v", err)
		}
	}
}

// IsChineseText 判断文本是否已经主要为中文（包含假名时返回 false，避免跳过日文标题）。
func IsChineseText(s string) bool {
	return isChineseText(s)
}

// TranslateSmart 智能翻译：
// - engineMode="auto"（默认）：开启 AI 时优先使用 AI 精翻，未开启 AI 或失败时自动降级到免费翻译接口（Google / MyMemory）
// - engineMode="free"：强制使用免费翻译接口（无需 API Key）
// - engineMode="ai"：仅使用已配置的 AI 模型
func (s *AdultScraperService) TranslateSmart(text, kind, engineMode, targetLang string) (string, string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", "", nil
	}
	if targetLang == "" {
		targetLang = "zh-CN"
	}
	mode := strings.ToLower(strings.TrimSpace(engineMode))
	if mode == "" {
		mode = "auto"
	}

	aiEnabled, _, _ := s.AITranslateInfo()

	switch mode {
	case "free":
		return s.translateByFreeAPIs(text, targetLang)
	case "ai":
		if !aiEnabled {
			return "", "", errors.New("AI 服务尚未启用，请先在「AI 设置」中配置并启用，或切换到「智能模式 / 免费接口」")
		}
		res, err := s.translateByAI(text, kind, targetLang)
		if err != nil {
			return "", "", err
		}
		return res, "ai", nil
	default: // "auto"
		if aiEnabled {
			if res, err := s.translateByAI(text, kind, targetLang); err == nil && res != "" {
				return res, "ai", nil
			} else if err != nil && s.logger != nil {
				s.logger.Debugf("AI 翻译降级为免费接口: %v", err)
			}
		}
		return s.translateByFreeAPIs(text, targetLang)
	}
}

// TranslateBatchSmart 批量智能翻译（AI 模式单次合并翻译多条以节省 Token 与延迟；未开 AI 时自动走免费接口）。
func (s *AdultScraperService) TranslateBatchSmart(texts []string, kind, engineMode, targetLang string) ([]string, string, error) {
	if len(texts) == 0 {
		return nil, "", nil
	}
	if targetLang == "" {
		targetLang = "zh-CN"
	}
	mode := strings.ToLower(strings.TrimSpace(engineMode))
	if mode == "" {
		mode = "auto"
	}
	aiEnabled, _, _ := s.AITranslateInfo()

	if mode == "ai" && !aiEnabled {
		return nil, "", errors.New("AI 服务尚未启用，请先在「AI 设置」中开启或切换到免费翻译模式")
	}

	if (mode == "auto" || mode == "ai") && aiEnabled {
		results, err := s.translateBatchByAI(texts, kind, targetLang)
		if err == nil {
			// auto 模式下对个别漏译条目自动用免费接口补齐
			if mode == "auto" {
				for i, item := range results {
					if strings.TrimSpace(item) == "" && strings.TrimSpace(texts[i]) != "" {
						if fallback, _, ferr := s.translateByFreeAPIs(texts[i], targetLang); ferr == nil && fallback != "" {
							results[i] = fallback
						}
					}
				}
			}
			return results, "ai", nil
		}
		if mode == "ai" {
			return nil, "", err
		}
		if s.logger != nil {
			s.logger.Debugf("AI 批量翻译失败，自动降级为免费接口: %v", err)
		}
	}

	out := make([]string, len(texts))
	usedEngine := ""
	var lastErr error
	succeeded := 0
	for i, raw := range texts {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		tr, eng, err := s.translateByFreeAPIs(raw, targetLang)
		if err != nil {
			lastErr = err
			continue
		}
		out[i] = tr
		usedEngine = eng
		succeeded++
		if i < len(texts)-1 {
			time.Sleep(160 * time.Millisecond)
		}
	}
	if succeeded == 0 && lastErr != nil {
		return out, usedEngine, lastErr
	}
	return out, usedEngine, nil
}

// translateByFreeAPIs 免配置免费翻译链路：Google 免费接口 -> MyMemory 免费接口 -> 已配 DeepLX/百度/有道
func (s *AdultScraperService) translateByFreeAPIs(text, targetLang string) (string, string, error) {
	var errs []string

	if res, err := s.translateByGoogle(text, "auto", targetLang); err == nil && strings.TrimSpace(res) != "" {
		return strings.TrimSpace(res), "free_google", nil
	} else if err != nil {
		errs = append(errs, "Google: "+err.Error())
	}

	if res, err := s.translateByMyMemory(text, targetLang); err == nil && strings.TrimSpace(res) != "" {
		return strings.TrimSpace(res), "free_mymemory", nil
	} else if err != nil {
		errs = append(errs, "MyMemory: "+err.Error())
	}

	// 若用户额外配置了 DeepLX / 百度 / 有道，继续作为兜底
	if s.cfg != nil {
		ac := s.cfg.AdultScraper
		if strings.TrimSpace(ac.TranslateEndpoint) != "" {
			if res, err := s.translateByDeeplx(text, "auto", targetLang); err == nil && strings.TrimSpace(res) != "" {
				return strings.TrimSpace(res), "deeplx", nil
			}
		}
		if ac.TranslateAPIKey != "" && ac.TranslateAPISecret != "" {
			if res, err := s.translateByBaidu(text, "auto", targetLang); err == nil && strings.TrimSpace(res) != "" {
				return strings.TrimSpace(res), "baidu", nil
			}
		}
	}

	if len(errs) == 0 {
		return "", "", errors.New("免费翻译接口返回空结果")
	}
	return "", "", fmt.Errorf("免费翻译失败（%s）", strings.Join(errs, "；"))
}

// translateByMyMemory 使用 MyMemory 公开免费翻译接口（无需 API Key，直连与代理均可用）
func (s *AdultScraperService) translateByMyMemory(text, targetLang string) (string, error) {
	langPair := "ja|" + mapGoogleLang(targetLang)
	if !containsJapaneseKana(text) {
		langPair = "en|" + mapGoogleLang(targetLang)
	}
	apiURL := "https://api.mymemory.translated.net/get"
	params := url.Values{}
	params.Set("q", text)
	params.Set("langpair", langPair)

	req, err := http.NewRequest(http.MethodGet, apiURL+"?"+params.Encode(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; nowen-video/1.0)")

	resp, err := s.httpClientForTranslate().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("MyMemory HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	var result struct {
		ResponseStatus int `json:"responseStatus"`
		ResponseData   struct {
			TranslatedText string `json:"translatedText"`
		} `json:"responseData"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("解析 MyMemory 响应失败: %w", err)
	}
	if result.ResponseStatus != 200 {
		return "", fmt.Errorf("MyMemory 状态异常: %d", result.ResponseStatus)
	}
	translated := strings.TrimSpace(result.ResponseData.TranslatedText)
	if translated == "" || strings.HasPrefix(strings.ToUpper(translated), "MYMEMORY WARNING") {
		return "", errors.New("MyMemory 免费额度暂时受限")
	}
	return translated, nil
}

func containsJapaneseKana(s string) bool {
	for _, r := range s {
		if (r >= 0x3040 && r <= 0x309F) || (r >= 0x30A0 && r <= 0x30FF) {
			return true
		}
	}
	return false
}

// ==================== AI 大模型翻译 ====================

func (s *AdultScraperService) translateByAI(text, kind, targetLang string) (string, error) {
	if s.aiService == nil || !s.aiService.IsEnabled() {
		return "", errors.New("AI 服务未启用")
	}
	roleDesc := "影视作品标题"
	if kind == "series" {
		roleDesc = "影视系列名称"
	} else if kind == "plot" {
		roleDesc = "影视简介"
	}
	sysPrompt := fmt.Sprintf("你是专业的日文影视元数据翻译助手。请将用户提供的%s准确、自然地翻译为简洁流畅的简体中文（目标语言 %s）。要求：保留原有番号与专有名词，不添加任何解释、引号或前缀，只输出译文本身。", roleDesc, targetLang)
	res, err := s.aiService.ChatCompletion(sysPrompt, text, 0.2, 512)
	if err != nil {
		return "", err
	}
	cleaned := cleanAITranslationLine(res)
	if cleaned == "" {
		return "", errors.New("AI 返回空译文")
	}
	return cleaned, nil
}

var numberedLineRe = regexp.MustCompile(`^\s*\[?(\d+)\]?[\.\)、:\-：]\s*(.+)$`)

func (s *AdultScraperService) translateBatchByAI(texts []string, kind, targetLang string) ([]string, error) {
	if s.aiService == nil || !s.aiService.IsEnabled() {
		return nil, errors.New("AI 服务未启用")
	}
	if len(texts) == 1 {
		one, err := s.translateByAI(texts[0], kind, targetLang)
		if err != nil {
			return nil, err
		}
		return []string{one}, nil
	}
	roleDesc := "日文影视作品标题"
	if kind == "series" {
		roleDesc = "日文影视系列名称"
	}
	var sb strings.Builder
	for i, text := range texts {
		sb.WriteString(fmt.Sprintf("%d. %s\n", i+1, strings.ReplaceAll(strings.TrimSpace(text), "\n", " ")))
	}
	sysPrompt := fmt.Sprintf(
		"你是专业的日文影视元数据翻译助手。请将以下编号列表中的每条%s翻译为自然流畅的简体中文（目标语言 %s）。\n严格按相同编号逐行输出，格式为「编号. 译文」，不要省略条目、不要合并行、不要输出任何额外说明。",
		roleDesc,
		targetLang,
	)
	raw, err := s.aiService.ChatCompletion(sysPrompt, sb.String(), 0.2, 2048)
	if err != nil {
		return nil, err
	}
	parsed := parseBatchTranslationLines(raw, len(texts))
	filled := 0
	for _, item := range parsed {
		if item != "" {
			filled++
		}
	}
	if filled == 0 {
		return nil, errors.New("无法解析 AI 批量翻译输出")
	}
	return parsed, nil
}

func parseBatchTranslationLines(raw string, expected int) []string {
	out := make([]string, expected)
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		m := numberedLineRe.FindStringSubmatch(line)
		if len(m) == 3 {
			idx, err := strconv.Atoi(m[1])
			if err == nil && idx >= 1 && idx <= expected {
				out[idx-1] = cleanAITranslationLine(m[2])
			}
		}
	}
	return out
}

func cleanAITranslationLine(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.Trim(s, "\"'`「」『』")
	return strings.TrimSpace(s)
}

// translateText 根据 provider 分发到具体的翻译实现
func (s *AdultScraperService) translateText(text, sourceLang, targetLang, provider string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", nil
	}
	switch provider {
	case "google":
		return s.translateByGoogle(text, sourceLang, targetLang)
	case "deeplx":
		return s.translateByDeeplx(text, sourceLang, targetLang)
	case "baidu":
		return s.translateByBaidu(text, sourceLang, targetLang)
	case "youdao":
		return s.translateByYoudao(text, targetLang)
	default:
		return "", fmt.Errorf("不支持的翻译服务: %s", provider)
	}
}

// ==================== Google 翻译（免费接口）====================

// translateByGoogle 使用 Google 翻译免费接口
// 注：需要访问 translate.googleapis.com（国内需代理）
func (s *AdultScraperService) translateByGoogle(text, sourceLang, targetLang string) (string, error) {
	if sourceLang == "auto" {
		sourceLang = "auto"
	}
	// 转换语言代码
	targetLang = mapGoogleLang(targetLang)

	apiURL := "https://translate.googleapis.com/translate_a/single"
	params := url.Values{}
	params.Set("client", "gtx")
	params.Set("sl", sourceLang)
	params.Set("tl", targetLang)
	params.Set("dt", "t")
	params.Set("q", text)

	req, err := http.NewRequest("GET", apiURL+"?"+params.Encode(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; nowen-video/1.0)")

	resp, err := s.httpClientForTranslate().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	// Google 返回嵌套数组 [[["翻译后","原文",...], ...]]
	var raw [][]interface{}
	if err := json.Unmarshal(body, &raw); err != nil {
		return "", fmt.Errorf("解析 Google 翻译响应失败: %w", err)
	}

	var sb strings.Builder
	if len(raw) > 0 {
		for _, seg := range raw[0] {
			if arr, ok := seg.([]interface{}); ok && len(arr) > 0 {
				if translated, ok := arr[0].(string); ok {
					sb.WriteString(translated)
				}
			}
		}
	}
	return strings.TrimSpace(sb.String()), nil
}

// ==================== DeepLX 自建翻译 ====================

// translateByDeeplx 使用自建的 DeepLX 服务（https://github.com/OwO-Network/DeepLX）
// endpoint 格式：http://host:port/translate
func (s *AdultScraperService) translateByDeeplx(text, sourceLang, targetLang string) (string, error) {
	endpoint := s.cfg.AdultScraper.TranslateEndpoint
	if endpoint == "" {
		return "", fmt.Errorf("DeepLX 需要配置 translate_endpoint")
	}

	if sourceLang == "auto" {
		sourceLang = ""
	}
	targetLang = mapDeeplLang(targetLang)

	reqBody := map[string]string{
		"text":        text,
		"source_lang": sourceLang,
		"target_lang": targetLang,
	}
	bodyBytes, _ := json.Marshal(reqBody)

	req, err := http.NewRequest("POST", endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey := s.cfg.AdultScraper.TranslateAPIKey; apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := s.httpClientForTranslate().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("DeepLX HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	var result struct {
		Code         int      `json:"code"`
		Data         string   `json:"data"`
		SourceLang   string   `json:"source_lang"`
		TargetLang   string   `json:"target_lang"`
		Alternatives []string `json:"alternatives"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", err
	}
	return result.Data, nil
}

// ==================== 百度翻译 ====================

// translateByBaidu 使用百度翻译 API（需要 appid/secret）
func (s *AdultScraperService) translateByBaidu(text, sourceLang, targetLang string) (string, error) {
	appid := s.cfg.AdultScraper.TranslateAPIKey
	secret := s.cfg.AdultScraper.TranslateAPISecret
	if appid == "" || secret == "" {
		return "", fmt.Errorf("百度翻译需要配置 translate_api_key 和 translate_api_secret")
	}

	if sourceLang == "auto" {
		sourceLang = "auto"
	}
	targetLang = mapBaiduLang(targetLang)

	salt := fmt.Sprintf("%d", rand.Int63())
	signRaw := appid + text + salt + secret
	h := md5.Sum([]byte(signRaw))
	sign := hex.EncodeToString(h[:])

	params := url.Values{}
	params.Set("q", text)
	params.Set("from", sourceLang)
	params.Set("to", targetLang)
	params.Set("appid", appid)
	params.Set("salt", salt)
	params.Set("sign", sign)

	apiURL := "https://fanyi-api.baidu.com/api/trans/vip/translate?" + params.Encode()
	req, err := http.NewRequest("GET", apiURL, nil)
	if err != nil {
		return "", err
	}

	resp, err := s.httpClientForTranslate().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	var result struct {
		ErrorCode   string `json:"error_code"`
		ErrorMsg    string `json:"error_msg"`
		TransResult []struct {
			Src string `json:"src"`
			Dst string `json:"dst"`
		} `json:"trans_result"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", err
	}
	if result.ErrorCode != "" {
		return "", fmt.Errorf("百度翻译错误: %s - %s", result.ErrorCode, result.ErrorMsg)
	}
	var sb strings.Builder
	for _, r := range result.TransResult {
		sb.WriteString(r.Dst)
	}
	return sb.String(), nil
}

// ==================== 有道翻译（简化实现）====================

// translateByYoudao 使用有道翻译 API（需要 API Key）
func (s *AdultScraperService) translateByYoudao(text, targetLang string) (string, error) {
	appKey := s.cfg.AdultScraper.TranslateAPIKey
	appSecret := s.cfg.AdultScraper.TranslateAPISecret
	if appKey == "" || appSecret == "" {
		return "", fmt.Errorf("有道翻译需要配置 translate_api_key 和 translate_api_secret")
	}

	targetLang = mapYoudaoLang(targetLang)
	salt := fmt.Sprintf("%d", time.Now().UnixNano())
	curtime := fmt.Sprintf("%d", time.Now().Unix())
	// 有道签名：sha256(appKey + truncateInput(q) + salt + curtime + appSecret)
	// 简化版：input 直接用 text 前 20 字符
	input := text
	if len([]rune(text)) > 20 {
		runes := []rune(text)
		input = string(runes[:10]) + fmt.Sprintf("%d", len(runes)) + string(runes[len(runes)-10:])
	}
	signRaw := appKey + input + salt + curtime + appSecret
	h := sha256.Sum256([]byte(signRaw))
	sign := hex.EncodeToString(h[:])

	form := url.Values{}
	form.Set("q", text)
	form.Set("from", "auto")
	form.Set("to", targetLang)
	form.Set("appKey", appKey)
	form.Set("salt", salt)
	form.Set("sign", sign)
	form.Set("signType", "v3")
	form.Set("curtime", curtime)

	req, err := http.NewRequest("POST", "https://openapi.youdao.com/api", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := s.httpClientForTranslate().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	var result struct {
		ErrorCode   string   `json:"errorCode"`
		Translation []string `json:"translation"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", err
	}
	if result.ErrorCode != "0" {
		return "", fmt.Errorf("有道翻译错误: %s", result.ErrorCode)
	}
	return strings.Join(result.Translation, ""), nil
}

// ==================== 工具函数 ====================

// httpClientForTranslate 翻译专用的 HTTP 客户端（自动复用「网络与代理」与 JAV 代理配置）
func (s *AdultScraperService) httpClientForTranslate() *http.Client {
	if s.cfg != nil {
		return s.getEffectiveHTTPClient()
	}
	if s.client != nil {
		return s.client
	}
	return &http.Client{Timeout: 10 * time.Second}
}

// isChineseText 判断文本是否主要为中文（排除含平假名/片假名的日文，避免把日文标题误判为中文跳过翻译）
func isChineseText(s string) bool {
	if s == "" {
		return false
	}
	runes := []rune(s)
	cnCount := 0
	kanaCount := 0
	for _, r := range runes {
		if (r >= 0x3040 && r <= 0x309F) || (r >= 0x30A0 && r <= 0x30FF) {
			kanaCount++
			continue
		}
		if (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0x3400 && r <= 0x4DBF) {
			cnCount++
		}
	}
	if len(runes) == 0 || kanaCount > 0 {
		return false
	}
	return float64(cnCount)/float64(len(runes)) > 0.3
}

// 语言代码映射

func mapGoogleLang(lang string) string {
	switch strings.ToLower(lang) {
	case "zh-cn", "zh":
		return "zh-CN"
	case "zh-tw":
		return "zh-TW"
	case "ja":
		return "ja"
	case "en":
		return "en"
	}
	return lang
}

func mapDeeplLang(lang string) string {
	switch strings.ToLower(lang) {
	case "zh-cn", "zh", "zh-tw":
		return "ZH"
	case "ja":
		return "JA"
	case "en":
		return "EN"
	}
	return strings.ToUpper(lang)
}

func mapBaiduLang(lang string) string {
	switch strings.ToLower(lang) {
	case "zh-cn", "zh":
		return "zh"
	case "zh-tw":
		return "cht"
	case "ja":
		return "jp"
	case "en":
		return "en"
	}
	return lang
}

func mapYoudaoLang(lang string) string {
	switch strings.ToLower(lang) {
	case "zh-cn", "zh":
		return "zh-CHS"
	case "zh-tw":
		return "zh-CHT"
	case "ja":
		return "ja"
	case "en":
		return "en"
	}
	return lang
}
