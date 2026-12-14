package service

import (
	"bytes"
	"compress/gzip"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/nowen-video/nowen-video/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ==================== 女优档案（身高 / 罩杯 / 三围 / 罗马音 / 生日 / 中文名 / 别名）规范化与联网补全 ====================

var (
	cupExactSinglePattern = regexp.MustCompile(`(?i)^([A-Z])$`)
	cupWithWordPattern    = regexp.MustCompile(`(?i)\b([A-Z])\s*cup\b`)
	cupFallbackCJKPattern = regexp.MustCompile(`(?i)([A-Z])\s*(?:カップ|杯)`)
	avWikiTagStripPattern = regexp.MustCompile(`<[^>]+>`)
	avWikiFieldPattern    = regexp.MustCompile(`(?is)<dt[^>]*>(.*?)</dt>\s*<dd[^>]*>(.*?)</dd>`)
	avWikiImgPattern      = regexp.MustCompile(`(?is)<div[^>]+class="[^"]*actress-image[^"]*"[^>]*>.*?<img[^>]+src="([^"]+)"`)
	idolHeightPattern     = regexp.MustCompile(`(?i)T\s*(\d{2,3})`)
	idolBustPattern       = regexp.MustCompile(`(?i)B\s*(\d{2,3})`)
	idolWaistPattern      = regexp.MustCompile(`(?i)W\s*(\d{2,3})`)
	idolHipsPattern       = regexp.MustCompile(`(?i)H\s*(\d{2,3})`)
	idolCupInlinePattern  = regexp.MustCompile(`(?i)[(（]\s*([A-Z])\s*(?:カップ|cup)?\s*[)）]`)
	idolBirthPattern      = regexp.MustCompile(`(\d{4})年\s*(\d{1,2})月\s*(\d{1,2})日`)
	minnanoTitlePattern   = regexp.MustCompile(`(?is)<h1[^>]*>(.*?)</h1>`)
	minnanoRowPattern     = regexp.MustCompile(`(?is)<tr[^>]*>\s*<td[^>]*>\s*<span[^>]*>(.*?)</span>\s*<p[^>]*>(.*?)</p>`)
	minnanoLinkPattern    = regexp.MustCompile(`(?is)<h2[^>]*class="[^"]*ttl[^"]*"[^>]*>\s*<a[^>]+href="([^"]+)"[^>]*>(.*?)</a>`)
	wikiRefPattern        = regexp.MustCompile(`(?is)<ref[^>]*>.*?</ref>|<ref[^>]*/\s*>`)
	wikiCommentPattern    = regexp.MustCompile(`(?is)<!--.*?-->`)
	wikiLangTemplate      = regexp.MustCompile(`\{\{lang\|[^|{}]+\|([^{}]+)\}\}`)
	wikiLinkPipedPattern  = regexp.MustCompile(`\[\[[^\[\]|]+\|([^\[\]]+)\]\]`)
	wikiLinkPlainPattern  = regexp.MustCompile(`\[\[([^\[\]]+)\]\]`)
	wikiTemplatePattern   = regexp.MustCompile(`\{\{[^{}]*\}\}`)
	idolNumPattern        = regexp.MustCompile(`\d{2,3}`)
	idolASCIIWordPattern  = regexp.MustCompile(`^[A-Za-z][A-Za-z\s.'-]{1,60}$`)
)

// NormalizeCupLetter 将 "d" / "D杯" / "D Cup" / "Dカップ" 规范化为单个大写字母 "D"。
// 禁止在 "T〇-B〇-W〇-H〇" 等无单位字母组合中误提取 "T" 作为罩杯。
func NormalizeCupLetter(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if m := cupExactSinglePattern.FindStringSubmatch(s); len(m) > 1 {
		return strings.ToUpper(m[1])
	}
	if m := cupFallbackCJKPattern.FindStringSubmatch(s); len(m) > 1 {
		return strings.ToUpper(m[1])
	}
	if m := cupWithWordPattern.FindStringSubmatch(s); len(m) > 1 {
		return strings.ToUpper(m[1])
	}
	return ""
}

type javScrapedIdolProfile struct {
	JapaneseName string
	ChineseName  string
	RomanName    string
	Aliases      []string
	HeightCM     int
	Bust         int
	Waist        int
	Hips         int
	Cup          string
	BirthDate    string
	AvatarURL    string
}

func sanitizeIdolUTF8(raw string) string {
	s := strings.ToValidUTF8(raw, "")
	s = strings.ReplaceAll(s, "\uFFFD", "")
	return strings.TrimSpace(s)
}

func cleanCorruptedRomanName(raw string) string {
	s := sanitizeIdolUTF8(raw)
	s = strings.TrimLeft(s, " -–—:：")
	s = strings.TrimSpace(s)
	if s == "" || !idolASCIIWordPattern.MatchString(s) {
		return ""
	}
	return s
}

func isCorruptedRomanName(raw string) bool {
	if raw == "" {
		return false
	}
	if !utf8.ValidString(raw) || strings.ContainsRune(raw, '\uFFFD') {
		return true
	}
	trimmed := strings.TrimSpace(raw)
	return strings.HasPrefix(trimmed, "-") || strings.HasPrefix(trimmed, "–") || strings.HasPrefix(trimmed, "—")
}

func isCorruptedCup(cup string, bust int) bool {
	return strings.EqualFold(strings.TrimSpace(cup), "T") && bust == 0
}

func cleanHTMLText(raw string) string {
	s := avWikiTagStripPattern.ReplaceAllString(raw, " ")
	s = html.UnescapeString(s)
	return strings.Join(strings.Fields(s), " ")
}

func parseIdolMeasurements(raw string) (height, bust, waist, hips int, cup string) {
	if m := idolHeightPattern.FindStringSubmatch(raw); len(m) > 1 {
		height, _ = strconv.Atoi(m[1])
	}
	if m := idolBustPattern.FindStringSubmatch(raw); len(m) > 1 {
		bust, _ = strconv.Atoi(m[1])
	}
	if m := idolWaistPattern.FindStringSubmatch(raw); len(m) > 1 {
		waist, _ = strconv.Atoi(m[1])
	}
	if m := idolHipsPattern.FindStringSubmatch(raw); len(m) > 1 {
		hips, _ = strconv.Atoi(m[1])
	}
	if m := idolCupInlinePattern.FindStringSubmatch(raw); len(m) > 1 {
		cup = strings.ToUpper(m[1])
	} else {
		cup = NormalizeCupLetter(raw)
	}
	return
}

func parseIdolBirthDateString(raw string) string {
	m := idolBirthPattern.FindStringSubmatch(raw)
	if len(m) != 4 {
		return ""
	}
	y, _ := strconv.Atoi(m[1])
	mo, _ := strconv.Atoi(m[2])
	d, _ := strconv.Atoi(m[3])
	if y < 1950 || mo < 1 || mo > 12 || d < 1 || d > 31 {
		return ""
	}
	return strings.Join([]string{
		strconv.Itoa(y),
		padTwoDigits(mo),
		padTwoDigits(d),
	}, "-")
}

func padTwoDigits(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

func stripIdolNameQualifier(name string) string {
	if idx := strings.IndexAny(name, "（("); idx >= 0 {
		name = name[:idx]
	}
	if idx := strings.Index(name, " - "); idx >= 0 {
		name = name[:idx]
	}
	return strings.Join(strings.Fields(name), "")
}

func extractAVWikiNameParts(nameField string) (reading, romanName string) {
	normalized := strings.ReplaceAll(strings.ReplaceAll(nameField, "（", "("), "）", ")")
	openIdx := strings.IndexByte(normalized, '(')
	closeIdx := strings.IndexByte(normalized, ')')
	if openIdx >= 0 && closeIdx > openIdx {
		r := sanitizeIdolUTF8(normalized[openIdx+1 : closeIdx])
		if r != "" && !strings.ContainsAny(r, "-–—") {
			reading = r
		}
	}
	if closeIdx >= 0 {
		romanName = cleanCorruptedRomanName(normalized[closeIdx+1:])
	} else if idx := strings.Index(normalized, " - "); idx >= 0 {
		romanName = cleanCorruptedRomanName(normalized[idx+3:])
	}
	return reading, romanName
}

func isPlaceholderAlias(s string) bool {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return true
	}
	cleaned := strings.Trim(trimmed, " -–—・·./\\")
	if cleaned == "" {
		return true
	}
	switch strings.ToLower(cleaned) {
	case "なし", "不明", "无", "無", "none", "n/a", "null":
		return true
	}
	return false
}

func splitIdolAliases(raw string, exclude ...string) []string {
	if isPlaceholderAlias(raw) {
		return nil
	}
	replacer := strings.NewReplacer("、", "\n", ",", "\n", "，", "\n", "/", "\n", "／", "\n", ";", "\n", "；", "\n", "・", "\n")
	parts := strings.Split(replacer.Replace(sanitizeIdolUTF8(raw)), "\n")
	skip := map[string]bool{}
	for _, ex := range exclude {
		if k := strings.ToLower(strings.TrimSpace(ex)); k != "" {
			skip[k] = true
		}
	}
	seen := map[string]bool{}
	var out []string
	for _, part := range parts {
		p := strings.TrimSpace(part)
		if isPlaceholderAlias(p) {
			continue
		}
		k := strings.ToLower(p)
		if skip[k] || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, p)
	}
	return out
}

func mergeAliasLists(existing []string, extra []string, exclude ...string) []string {
	skip := map[string]bool{}
	for _, ex := range exclude {
		if k := strings.ToLower(strings.TrimSpace(ex)); k != "" {
			skip[k] = true
		}
	}
	seen := map[string]bool{}
	var out []string
	add := func(list []string) {
		for _, item := range list {
			p := sanitizeIdolUTF8(item)
			if isPlaceholderAlias(p) {
				continue
			}
			k := strings.ToLower(p)
			if skip[k] || seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, p)
		}
	}
	add(existing)
	add(extra)
	return out
}

func lookupIdolProfileFromAVWiki(ctx context.Context, client *http.Client, name string) (*javScrapedIdolProfile, error) {
	normWant := stripIdolNameQualifier(name)
	if normWant == "" || client == nil {
		return nil, errors.New("empty name")
	}
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	endpoint := "https://av-wiki.net/wp-json/wp/v2/tags?search=" + url.QueryEscape(name) + "&per_page=15&_fields=name,link,description"
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Language", "ja-JP,ja;q=0.9,en;q=0.7")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("avwiki http " + strconv.Itoa(resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	var tags []struct {
		Name        string `json:"name"`
		Link        string `json:"link"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(body, &tags); err != nil {
		return nil, err
	}

	for _, tag := range tags {
		if stripIdolNameQualifier(tag.Name) != normWant {
			continue
		}
		fields := map[string]string{}
		for _, pair := range avWikiFieldPattern.FindAllStringSubmatch(tag.Description, -1) {
			k := strings.TrimRight(cleanHTMLText(pair[1]), "：: ")
			v := cleanHTMLText(pair[2])
			if k != "" && v != "" {
				fields[k] = v
			}
		}
		nameField := fields["AV女優名"]
		if nameField != "" && stripIdolNameQualifier(nameField) != normWant {
			continue
		}
		prof := &javScrapedIdolProfile{JapaneseName: normWant}
		// AV女優名格式示例: 白上咲花（しらかみえみか）- emika shirakami
		reading, roman := extractAVWikiNameParts(nameField)
		prof.RomanName = roman
		var aliases []string
		if reading != "" {
			aliases = append(aliases, reading)
		}
		if altRaw := fields["別名義"]; altRaw != "" {
			aliases = append(aliases, splitIdolAliases(altRaw, normWant, roman)...)
		}
		prof.Aliases = mergeAliasLists(aliases, nil, normWant, roman)
		prof.BirthDate = parseIdolBirthDateString(fields["生年月日"])
		prof.HeightCM, prof.Bust, prof.Waist, prof.Hips, prof.Cup = parseIdolMeasurements(fields["サイズ"])
		if imgM := avWikiImgPattern.FindStringSubmatch(tag.Description); len(imgM) > 1 {
			imgURL := strings.TrimSpace(html.UnescapeString(imgM[1]))
			if strings.HasPrefix(imgURL, "http") && !strings.Contains(imgURL, "nowprinting") {
				prof.AvatarURL = imgURL
			}
		}
		if prof.HeightCM > 0 || prof.Cup != "" || prof.Bust > 0 || prof.BirthDate != "" || prof.RomanName != "" || prof.AvatarURL != "" || len(prof.Aliases) > 0 {
			return prof, nil
		}
	}
	return nil, errors.New("avwiki not found")
}

func lookupIdolProfileFromMinnanoAV(ctx context.Context, client *http.Client, name string) (*javScrapedIdolProfile, error) {
	normWant := stripIdolNameQualifier(name)
	if normWant == "" || client == nil {
		return nil, errors.New("empty name")
	}
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	searchURL := "https://www.minnano-av.com/search_result.php?search_scope=actress&search_word=" + url.QueryEscape(name) + "&search=Go"
	fetch := func(targetURL string) (string, string, error) {
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
		if err != nil {
			return "", "", err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36")
		req.Header.Set("Accept-Language", "ja-JP,ja;q=0.9,en;q=0.7")
		resp, err := client.Do(req)
		if err != nil {
			return "", "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return "", "", errors.New("minnanoav http " + strconv.Itoa(resp.StatusCode))
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		final := targetURL
		if resp.Request != nil && resp.Request.URL != nil {
			final = resp.Request.URL.String()
		}
		return string(b), final, err
	}

	pageHTML, finalURL, err := fetch(searchURL)
	if err != nil {
		return nil, err
	}
	if !strings.Contains(finalURL, "/actress") {
		matchedURL := ""
		for _, m := range minnanoLinkPattern.FindAllStringSubmatch(pageHTML, -1) {
			if stripIdolNameQualifier(cleanHTMLText(m[2])) == normWant {
				href := strings.TrimSpace(html.UnescapeString(m[1]))
				if strings.HasPrefix(href, "/") {
					matchedURL = "https://www.minnano-av.com" + href
				} else if strings.HasPrefix(href, "http") {
					matchedURL = href
				}
				break
			}
		}
		if matchedURL == "" {
			return nil, errors.New("minnanoav not found")
		}
		pageHTML, _, err = fetch(matchedURL)
		if err != nil {
			return nil, err
		}
	}

	fields := map[string]string{}
	for _, row := range minnanoRowPattern.FindAllStringSubmatch(pageHTML, -1) {
		k := cleanHTMLText(row[1])
		v := cleanHTMLText(row[2])
		if k != "" && v != "" {
			fields[k] = v
		}
	}
	if len(fields) == 0 {
		return nil, errors.New("minnanoav profile empty")
	}
	prof := &javScrapedIdolProfile{JapaneseName: normWant}
	if h1 := minnanoTitlePattern.FindStringSubmatch(pageHTML); len(h1) > 1 {
		if cleanHTMLText(h1[1]) != "" && !strings.Contains(cleanHTMLText(h1[1]), normWant) {
			// allow alias match only when size exists
		}
	}
	prof.BirthDate = parseIdolBirthDateString(fields["生年月日"])
	prof.HeightCM, prof.Bust, prof.Waist, prof.Hips, prof.Cup = parseIdolMeasurements(fields["サイズ"])
	if altRaw := fields["別名"]; altRaw != "" {
		prof.Aliases = splitIdolAliases(altRaw, normWant)
	}
	if prof.HeightCM == 0 && prof.Cup == "" && prof.Bust == 0 && prof.BirthDate == "" {
		return nil, errors.New("minnanoav empty fields")
	}
	return prof, nil
}

func cleanWikiValue(raw string) string {
	s := wikiCommentPattern.ReplaceAllString(raw, "")
	s = wikiRefPattern.ReplaceAllString(s, "")
	s = strings.NewReplacer("<br />", "、", "<br/>", "、", "<br>", "、", "<BR>", "、").Replace(s)
	s = wikiLangTemplate.ReplaceAllString(s, "$1")
	// 去除 [[File:...]] / [[Image:...]] / [[Category:...]]
	for _, prefix := range []string{"[[File:", "[[Image:", "[[Category:", "[[ファイル:", "[[分類:"} {
		for {
			idx := strings.Index(strings.ToLower(s), strings.ToLower(prefix))
			if idx < 0 {
				break
			}
			end := strings.Index(s[idx:], "]]")
			if end < 0 {
				break
			}
			s = s[:idx] + s[idx+end+2:]
		}
	}
	s = wikiLinkPipedPattern.ReplaceAllString(s, "$1")
	s = wikiLinkPlainPattern.ReplaceAllString(s, "$1")
	s = wikiTemplatePattern.ReplaceAllString(s, " ")
	s = avWikiTagStripPattern.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return strings.Join(strings.Fields(sanitizeIdolUTF8(s)), " ")
}

func parseWikiIntInRange(raw string, minVal, maxVal int) int {
	for _, m := range idolNumPattern.FindAllString(raw, -1) {
		v, err := strconv.Atoi(m)
		if err == nil && v >= minVal && v <= maxVal {
			return v
		}
	}
	return 0
}

func stripDisambiguationParen(title string) string {
	t := strings.TrimSpace(title)
	for _, sep := range []string{" (", "（"} {
		if idx := strings.Index(t, sep); idx > 0 {
			t = strings.TrimSpace(t[:idx])
		}
	}
	return t
}

func lookupIdolProfileFromZhWiki(ctx context.Context, client *http.Client, name string) (*javScrapedIdolProfile, error) {
	normWant := stripIdolNameQualifier(name)
	if normWant == "" || client == nil {
		return nil, errors.New("empty name")
	}
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	endpoint := "https://zh.wikipedia.org/w/api.php?action=query&prop=revisions|info&inprop=varianttitles&rvprop=content&rvslots=main&format=json&redirects=1&variant=zh-cn&titles=" + url.QueryEscape(normWant)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "NowenVideo/1.0 (Adult Metadata Profile Lookup)")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("zhwiki http " + strconv.Itoa(resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}

	var payload struct {
		Query struct {
			Pages map[string]struct {
				PageID        int               `json:"pageid"`
				Title         string            `json:"title"`
				VariantTitles map[string]string `json:"varianttitles"`
				Revisions     []struct {
					Slots struct {
						Main struct {
							Content string `json:"*"`
						} `json:"main"`
					} `json:"slots"`
				} `json:"revisions"`
			} `json:"pages"`
		} `json:"query"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}

	for _, page := range payload.Query.Pages {
		if page.PageID <= 0 || len(page.Revisions) == 0 {
			continue
		}
		wikitext := page.Revisions[0].Slots.Main.Content
		if wikitext == "" {
			continue
		}
		// 仅匹配确实为 AV/写真艺人信息框的页面，避免同名普通词条误匹配
		isIdolPage := false
		for _, cue := range []string{"AV女優", "AV女优", "成人影片", "アダルトビデオ", "罩杯", "カップ", "バスト", "スリーサイズ"} {
			if strings.Contains(wikitext, cue) {
				isIdolPage = true
				break
			}
		}
		if !isIdolPage {
			continue
		}

		fields := map[string]string{}
		for _, line := range strings.Split(wikitext, "\n") {
			trimmed := strings.TrimSpace(line)
			if !strings.HasPrefix(trimmed, "|") {
				continue
			}
			eqIdx := strings.IndexByte(trimmed, '=')
			if eqIdx <= 1 {
				continue
			}
			key := strings.TrimSpace(strings.TrimLeft(trimmed[:eqIdx], "| "))
			val := cleanWikiValue(trimmed[eqIdx+1:])
			if key != "" && val != "" {
				fields[key] = val
			}
		}

		prof := &javScrapedIdolProfile{JapaneseName: normWant}
		if zhCN := stripDisambiguationParen(page.VariantTitles["zh-cn"]); zhCN != "" {
			prof.ChineseName = zhCN
		} else if t := stripDisambiguationParen(page.Title); t != "" {
			prof.ChineseName = t
		}

		for _, k := range []string{"身高", "身長"} {
			if v := fields[k]; v != "" && prof.HeightCM == 0 {
				prof.HeightCM = parseWikiIntInRange(v, 130, 210)
			}
		}
		for _, k := range []string{"上圍", "上围", "胸圍", "胸围", "バスト"} {
			if v := fields[k]; v != "" && prof.Bust == 0 {
				prof.Bust = parseWikiIntInRange(v, 50, 150)
			}
		}
		for _, k := range []string{"腰圍", "腰围", "ウエスト"} {
			if v := fields[k]; v != "" && prof.Waist == 0 {
				prof.Waist = parseWikiIntInRange(v, 40, 110)
			}
		}
		for _, k := range []string{"下圍", "下围", "臀圍", "臀围", "ヒップ"} {
			if v := fields[k]; v != "" && prof.Hips == 0 {
				prof.Hips = parseWikiIntInRange(v, 55, 150)
			}
		}
		for _, k := range []string{"罩杯", "カップ"} {
			if v := fields[k]; v != "" && prof.Cup == "" {
				prof.Cup = NormalizeCupLetter(v)
			}
		}
		for _, k := range []string{"羅馬字", "罗马字", "英文名"} {
			if v := cleanCorruptedRomanName(fields[k]); v != "" && prof.RomanName == "" {
				prof.RomanName = v
			}
		}

		birthY := parseWikiIntInRange(firstNonEmpty(fields["出生年份"], fields["生年"]), 1950, 2015)
		birthM := parseWikiIntInRange(firstNonEmpty(fields["出生月份"], fields["生月"]), 1, 12)
		birthD := parseWikiIntInRange(firstNonEmpty(fields["出生日子"], fields["生日"]), 1, 31)
		if birthY > 0 && birthM > 0 && birthD > 0 {
			prof.BirthDate = strconv.Itoa(birthY) + "-" + padTwoDigits(birthM) + "-" + padTwoDigits(birthD)
		} else if bd := parseIdolBirthDateString(firstNonEmpty(fields["出生日期"], fields["生年月日"])); bd != "" {
			prof.BirthDate = bd
		}

		var aliases []string
		for _, k := range []string{"假名", "別名", "别名", "暱稱", "昵称", "愛称"} {
			if v := fields[k]; v != "" {
				aliases = append(aliases, splitIdolAliases(v, normWant, prof.ChineseName, prof.RomanName)...)
			}
		}
		prof.Aliases = mergeAliasLists(aliases, nil, normWant, prof.ChineseName, prof.RomanName)

		if prof.ChineseName != "" || prof.HeightCM > 0 || prof.Bust > 0 || prof.Cup != "" || prof.BirthDate != "" || len(prof.Aliases) > 0 {
			return prof, nil
		}
	}
	return nil, errors.New("zhwiki not found")
}

func lookupIdolProfileFromWikidata(ctx context.Context, client *http.Client, name string) (*javScrapedIdolProfile, error) {
	normWant := stripIdolNameQualifier(name)
	if normWant == "" || client == nil {
		return nil, errors.New("empty name")
	}
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	searchURL := "https://www.wikidata.org/w/api.php?action=wbsearchentities&search=" + url.QueryEscape(normWant) + "&language=ja&limit=5&format=json"
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, searchURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "NowenVideo/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("wikidata http " + strconv.Itoa(resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}

	var sr struct {
		Search []struct {
			ID          string `json:"id"`
			Label       string `json:"label"`
			Description string `json:"description"`
			Match       struct {
				Text string `json:"text"`
			} `json:"match"`
		} `json:"search"`
	}
	if err := json.Unmarshal(body, &sr); err != nil {
		return nil, err
	}

	entityID := ""
	fallbackRoman := ""
	for _, item := range sr.Search {
		if stripIdolNameQualifier(item.Match.Text) != normWant && stripIdolNameQualifier(item.Label) != normWant {
			continue
		}
		desc := strings.ToLower(item.Description)
		isAdultIdol := strings.Contains(desc, "av") ||
			strings.Contains(desc, "idol") ||
			strings.Contains(desc, "actress") ||
			strings.Contains(desc, "adult") ||
			strings.Contains(desc, "pornographic") ||
			strings.Contains(desc, "gravure") ||
			strings.Contains(desc, "女优") ||
			strings.Contains(desc, "女優")
		if !isAdultIdol {
			continue
		}
		entityID = item.ID
		fallbackRoman = cleanCorruptedRomanName(item.Label)
		break
	}
	if entityID == "" {
		return nil, errors.New("wikidata not found")
	}

	prof := &javScrapedIdolProfile{
		JapaneseName: normWant,
		RomanName:    fallbackRoman,
	}

	detailURL := "https://www.wikidata.org/w/api.php?action=wbgetentities&ids=" + url.QueryEscape(entityID) + "&props=labels|aliases&languages=en|zh-cn|zh-hans|zh|ja&format=json"
	dReq, err := http.NewRequestWithContext(reqCtx, http.MethodGet, detailURL, nil)
	if err == nil {
		dReq.Header.Set("User-Agent", "NowenVideo/1.0")
		if dResp, dErr := client.Do(dReq); dErr == nil {
			defer dResp.Body.Close()
			if dResp.StatusCode == http.StatusOK {
				if dBody, rErr := io.ReadAll(io.LimitReader(dResp.Body, 1<<20)); rErr == nil {
					var ent struct {
						Entities map[string]struct {
							Labels map[string]struct {
								Value string `json:"value"`
							} `json:"labels"`
							Aliases map[string][]struct {
								Value string `json:"value"`
							} `json:"aliases"`
						} `json:"entities"`
					}
					if json.Unmarshal(dBody, &ent) == nil {
						if e, ok := ent.Entities[entityID]; ok {
							if v := cleanCorruptedRomanName(e.Labels["en"].Value); v != "" {
								prof.RomanName = v
							}
							prof.ChineseName = sanitizeIdolUTF8(firstNonEmpty(
								e.Labels["zh-cn"].Value,
								e.Labels["zh-hans"].Value,
								e.Labels["zh"].Value,
							))
							var al []string
							for _, lang := range []string{"ja", "zh-cn", "zh-hans", "zh"} {
								for _, a := range e.Aliases[lang] {
									al = append(al, a.Value)
								}
							}
							prof.Aliases = mergeAliasLists(al, nil, normWant, prof.ChineseName, prof.RomanName)
						}
					}
				}
			}
		}
	}

	if prof.RomanName == "" && prof.ChineseName == "" && len(prof.Aliases) == 0 {
		return nil, errors.New("wikidata empty")
	}
	return prof, nil
}

// ==================== 离线内置女优档案索引（免翻墙 / 零配置开箱即用） ====================

//go:embed data/jav_idols_offline.json.gz
var offlineIdolsGZ []byte

type offlineIdolRecord struct {
	Name        string   `json:"name"`
	ChineseName string   `json:"chinese_name,omitempty"`
	RomanName   string   `json:"roman_name,omitempty"`
	Aliases     []string `json:"aliases,omitempty"`
	BirthDate   string   `json:"birth_date,omitempty"`
	HeightCM    int      `json:"height_cm,omitempty"`
	Bust        int      `json:"bust,omitempty"`
	Waist       int      `json:"waist,omitempty"`
	Hips        int      `json:"hips,omitempty"`
	Cup         string   `json:"cup,omitempty"`
}

var (
	offlineIdolOnce  sync.Once
	offlineIdolIndex map[string]*javScrapedIdolProfile
)

func normalizeOfflineIdolKey(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(stripIdolNameQualifier(s)), ""))
}

func loadOfflineIdolIndex() map[string]*javScrapedIdolProfile {
	offlineIdolOnce.Do(func() {
		offlineIdolIndex = map[string]*javScrapedIdolProfile{}
		if len(offlineIdolsGZ) == 0 {
			return
		}
		gr, err := gzip.NewReader(bytes.NewReader(offlineIdolsGZ))
		if err != nil {
			return
		}
		defer gr.Close()
		raw, err := io.ReadAll(io.LimitReader(gr, 8<<20))
		if err != nil {
			return
		}
		var rows []offlineIdolRecord
		if err := json.Unmarshal(raw, &rows); err != nil {
			return
		}
		for _, r := range rows {
			prof := &javScrapedIdolProfile{
				JapaneseName: r.Name,
				ChineseName:  sanitizeIdolUTF8(r.ChineseName),
				RomanName:    cleanCorruptedRomanName(r.RomanName),
				Aliases:      mergeAliasLists(r.Aliases, nil, r.Name, r.ChineseName, r.RomanName),
				HeightCM:     r.HeightCM,
				Bust:         r.Bust,
				Waist:        r.Waist,
				Hips:         r.Hips,
				Cup:          NormalizeCupLetter(r.Cup),
				BirthDate:    strings.TrimSpace(r.BirthDate),
			}
			keys := append([]string{r.Name, r.ChineseName, r.RomanName}, r.Aliases...)
			for _, k := range keys {
				nk := normalizeOfflineIdolKey(k)
				if nk != "" {
					if _, exists := offlineIdolIndex[nk]; !exists {
						offlineIdolIndex[nk] = prof
					}
				}
			}
		}
	})
	return offlineIdolIndex
}

// lookupIdolProfileOffline 从内置 gzip 离线索引匹配女优基础资料（0 网络开销，免翻墙可用）。
func lookupIdolProfileOffline(names ...string) *javScrapedIdolProfile {
	idx := loadOfflineIdolIndex()
	if len(idx) == 0 {
		return nil
	}
	for _, n := range names {
		for _, cand := range []string{n, strings.ToLower(strings.Join(strings.Fields(n), ""))} {
			if nk := normalizeOfflineIdolKey(cand); nk != "" {
				if p := idx[nk]; p != nil {
					cp := *p
					cp.Aliases = append([]string(nil), p.Aliases...)
					return &cp
				}
			}
		}
	}
	return nil
}

// upsertIdolMetaDB 将合并后的女优档案安全写入或修复到 jav_actor_profiles，仅填补空缺或损坏字段。
func upsertIdolMetaDB(db *gorm.DB, personID, primaryName string, merged *javScrapedIdolProfile, markEnriched bool) (bool, error) {
	if db == nil || personID == "" || merged == nil {
		return false, nil
	}
	hasMeta := merged.ChineseName != "" || merged.RomanName != "" || len(merged.Aliases) > 0 ||
		merged.HeightCM > 0 || merged.Bust > 0 || merged.Waist > 0 || merged.Hips > 0 || merged.Cup != "" || merged.BirthDate != ""
	if !hasMeta {
		return false, nil
	}
	var prof model.JavActorProfile
	dbErr := db.Where("person_id = ?", personID).First(&prof).Error
	if errors.Is(dbErr, gorm.ErrRecordNotFound) {
		aliasesJSON := ""
		if len(merged.Aliases) > 0 {
			if raw, e := json.Marshal(merged.Aliases); e == nil {
				aliasesJSON = string(raw)
			}
		}
		prof = model.JavActorProfile{
			PersonID:        personID,
			Name:            primaryName,
			ChineseName:     merged.ChineseName,
			RomanName:       merged.RomanName,
			AliasesJSON:     aliasesJSON,
			HeightCM:        merged.HeightCM,
			Bust:            merged.Bust,
			Waist:           merged.Waist,
			Hips:            merged.Hips,
			Cup:             merged.Cup,
			BirthDate:       merged.BirthDate,
			CoverCropLeft:   0.57,
			ProfileEnriched: markEnriched,
		}
		if e := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&prof).Error; e != nil {
			return false, e
		}
		return true, nil
	}
	if dbErr != nil {
		return false, dbErr
	}

	updates := map[string]any{}
	if prof.ChineseName == "" && merged.ChineseName != "" {
		updates["chinese_name"] = merged.ChineseName
	}
	if prof.RomanName == "" || isCorruptedRomanName(prof.RomanName) {
		if merged.RomanName != "" {
			updates["roman_name"] = merged.RomanName
		} else if isCorruptedRomanName(prof.RomanName) {
			if repaired := cleanCorruptedRomanName(prof.RomanName); repaired != prof.RomanName {
				updates["roman_name"] = repaired
			}
		}
	}
	if len(merged.Aliases) > 0 {
		var existingAliases []string
		if prof.AliasesJSON != "" {
			_ = json.Unmarshal([]byte(prof.AliasesJSON), &existingAliases)
		}
		combined := mergeAliasLists(existingAliases, merged.Aliases, primaryName, firstNonEmpty(prof.ChineseName, merged.ChineseName), firstNonEmpty(prof.RomanName, merged.RomanName))
		if len(combined) > len(existingAliases) {
			if raw, e := json.Marshal(combined); e == nil {
				updates["aliases_json"] = string(raw)
			}
		}
	}
	if prof.HeightCM == 0 && merged.HeightCM > 0 {
		updates["height_cm"] = merged.HeightCM
	}
	if prof.Bust == 0 && merged.Bust > 0 {
		updates["bust"] = merged.Bust
	}
	if prof.Waist == 0 && merged.Waist > 0 {
		updates["waist"] = merged.Waist
	}
	if prof.Hips == 0 && merged.Hips > 0 {
		updates["hips"] = merged.Hips
	}
	if prof.Cup == "" || isCorruptedCup(prof.Cup, prof.Bust) {
		if merged.Cup != "" {
			updates["cup"] = merged.Cup
		} else if isCorruptedCup(prof.Cup, prof.Bust) {
			updates["cup"] = ""
		}
	}
	if prof.BirthDate == "" && merged.BirthDate != "" {
		updates["birth_date"] = merged.BirthDate
	}
	if markEnriched && !prof.ProfileEnriched {
		updates["profile_enriched"] = true
	}
	if len(updates) == 0 {
		return false, nil
	}
	updates["updated_at"] = time.Now()
	if e := db.Model(&prof).Updates(updates).Error; e != nil {
		return false, e
	}
	return true, nil
}

// upsertOfflineIdolProfileTx 在扫描/刮削入库事务内 0 延迟补填离线内置档案。
func upsertOfflineIdolProfileTx(tx *gorm.DB, personID string, names ...string) {
	if tx == nil || personID == "" {
		return
	}
	off := lookupIdolProfileOffline(names...)
	if off == nil {
		// 即使未收录于离线索引，若内置常见译名映射存在中文名也同步补上
		for _, n := range names {
			if mapped := NormalizeActress(strings.TrimSpace(n)); mapped != "" && mapped != strings.TrimSpace(n) {
				off = &javScrapedIdolProfile{JapaneseName: strings.TrimSpace(n), ChineseName: mapped}
				break
			}
		}
	}
	if off == nil {
		return
	}
	primary := ""
	for _, n := range names {
		if s := strings.TrimSpace(n); s != "" {
			primary = s
			break
		}
	}
	_, _ = upsertIdolMetaDB(tx, personID, primary, off, false)
}

// BackfillOfflineIdolProfiles 启动时或手动触发，将库内已有女优的无网基础档案从内置索引静默补全（零外网请求）。
func BackfillOfflineIdolProfiles(db *gorm.DB) {
	if db == nil {
		return
	}
	var actors []struct {
		PersonID    string
		Name        string
		OrigName    string
		ChineseName string
	}
	err := db.Table("media_people mp").
		Joins("JOIN media m ON m.id = mp.media_id AND m.deleted_at IS NULL").
		Joins("JOIN libraries l ON l.id = m.library_id AND LOWER(l.content_mode) = 'jav'").
		Joins("JOIN people p ON p.id = mp.person_id").
		Joins("LEFT JOIN jav_actor_profiles ap ON ap.person_id = p.id").
		Where("mp.role = 'actor'").
		Select("p.id AS person_id, p.name, p.orig_name, COALESCE(ap.chinese_name, '') AS chinese_name").
		Group("p.id").
		Scan(&actors).Error
	if err != nil {
		return
	}
	for _, a := range actors {
		upsertOfflineIdolProfileTx(db, a.PersonID, a.Name, a.OrigName, a.ChineseName)
	}
}

// EnrichIdolProfileAndAvatar 优先使用内置离线女优索引，并并发结合外部源（AV-Wiki + Minnano-AV + 中文维基百科 + Wikidata + Gfriends 多CDN）补全女优档案与高清头像。
// 只填补缺失或损坏字段，不覆盖管理员已正常维护的资料；离线环境亦可仅凭内置索引成功补全。
func (s *JavAssetService) EnrichIdolProfileAndAvatar(ctx context.Context, personID string, names ...string) (avatarPath string, profileUpdated bool, err error) {
	if s == nil || s.scraper == nil || personID == "" {
		return "", false, errors.New("资产服务不可用")
	}
	httpClient := s.scraper.getEffectiveHTTPClient()
	cleanNames := make([]string, 0, len(names))
	seenName := map[string]bool{}
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n != "" && !seenName[n] {
			seenName[n] = true
			cleanNames = append(cleanNames, n)
		}
	}
	if len(cleanNames) == 0 {
		return "", false, errors.New("女优姓名为空")
	}

	offlineInfo := lookupIdolProfileOffline(cleanNames...)
	searchNames := append([]string{}, cleanNames...)
	if offlineInfo != nil {
		for _, extra := range append([]string{offlineInfo.JapaneseName, offlineInfo.ChineseName}, offlineInfo.Aliases...) {
			extra = strings.TrimSpace(extra)
			if extra != "" && !seenName[extra] {
				seenName[extra] = true
				searchNames = append(searchNames, extra)
			}
		}
	}
	offlineTextComplete := offlineInfo != nil &&
		offlineInfo.ChineseName != "" &&
		offlineInfo.RomanName != "" &&
		offlineInfo.Cup != "" &&
		offlineInfo.HeightCM > 0 &&
		offlineInfo.BirthDate != ""

	var existingProf model.JavActorProfile
	hasLocalAvatar := s.db.WithContext(ctx).Where("person_id = ?", personID).First(&existingProf).Error == nil &&
		(localPortrait(existingProf.AvatarPath) || existingProf.CoverWorkID != "")

	var (
		wg         sync.WaitGroup
		avInfo     *javScrapedIdolProfile
		mnInfo     *javScrapedIdolProfile
		zhWikiInfo *javScrapedIdolProfile
		wdInfo     *javScrapedIdolProfile
		gUrls      []string
		gErr       error
		avatarOut  string
		profileErr error
	)

	if !hasLocalAvatar || !offlineTextComplete {
		if !offlineTextComplete {
			wg.Add(4)
			go func() {
				defer wg.Done()
				for _, n := range searchNames {
					if p, e := lookupIdolProfileFromAVWiki(ctx, httpClient, n); e == nil && p != nil {
						avInfo = p
						return
					}
				}
			}()
			go func() {
				defer wg.Done()
				for _, n := range searchNames {
					if p, e := lookupIdolProfileFromMinnanoAV(ctx, httpClient, n); e == nil && p != nil {
						mnInfo = p
						return
					}
				}
			}()
			go func() {
				defer wg.Done()
				for _, n := range searchNames {
					if p, e := lookupIdolProfileFromZhWiki(ctx, httpClient, n); e == nil && p != nil {
						zhWikiInfo = p
						return
					}
				}
			}()
			go func() {
				defer wg.Done()
				for _, n := range searchNames {
					if p, e := lookupIdolProfileFromWikidata(ctx, httpClient, n); e == nil && p != nil {
						wdInfo = p
						return
					}
				}
			}()
		} else if !hasLocalAvatar {
			// 文本档案已由内置离线索引完整提供时，仅额外向 AV-Wiki 请求兜底头像 URL
			wg.Add(1)
			go func() {
				defer wg.Done()
				for _, n := range searchNames {
					if p, e := lookupIdolProfileFromAVWiki(ctx, httpClient, n); e == nil && p != nil {
						avInfo = p
						return
					}
				}
			}()
		}

		if !hasLocalAvatar {
			wg.Add(1)
			go func() {
				defer wg.Done()
				gUrls, gErr = s.portraits.Lookup(ctx, httpClient, searchNames...)
			}()
		}
		wg.Wait()
	}

	// 合并资料：在线实源 + 内置离线索引互为补充
	merged := &javScrapedIdolProfile{}
	for _, src := range []*javScrapedIdolProfile{mnInfo, avInfo, zhWikiInfo, wdInfo, offlineInfo} {
		if src == nil {
			continue
		}
		if merged.HeightCM == 0 {
			merged.HeightCM = src.HeightCM
		}
		if merged.Bust == 0 {
			merged.Bust = src.Bust
		}
		if merged.Waist == 0 {
			merged.Waist = src.Waist
		}
		if merged.Hips == 0 {
			merged.Hips = src.Hips
		}
		if merged.BirthDate == "" {
			merged.BirthDate = src.BirthDate
		}
		if merged.AvatarURL == "" {
			merged.AvatarURL = src.AvatarURL
		}
		merged.Aliases = mergeAliasLists(merged.Aliases, src.Aliases, cleanNames[0])
	}
	for _, src := range []*javScrapedIdolProfile{mnInfo, zhWikiInfo, offlineInfo, avInfo} {
		if src != nil && merged.Cup == "" {
			merged.Cup = NormalizeCupLetter(src.Cup)
		}
	}
	for _, src := range []*javScrapedIdolProfile{zhWikiInfo, wdInfo, offlineInfo} {
		if src != nil && merged.ChineseName == "" {
			merged.ChineseName = sanitizeIdolUTF8(src.ChineseName)
		}
	}
	if merged.ChineseName == "" {
		if mapped := NormalizeActress(cleanNames[0]); mapped != "" && mapped != cleanNames[0] {
			merged.ChineseName = mapped
		}
	}
	for _, src := range []*javScrapedIdolProfile{avInfo, mnInfo, offlineInfo, wdInfo, zhWikiInfo} {
		if src != nil && merged.RomanName == "" {
			merged.RomanName = cleanCorruptedRomanName(src.RomanName)
		}
	}
	merged.Aliases = mergeAliasLists(merged.Aliases, nil, cleanNames[0], merged.ChineseName, merged.RomanName)

	// 保存头像（Gfriends 多CDN 优先，AV-Wiki/DMM 兜底）
	if !hasLocalAvatar {
		portraitURLs := append([]string{}, gUrls...)
		if merged.AvatarURL != "" {
			portraitURLs = append(portraitURLs, merged.AvatarURL)
		}
		if len(portraitURLs) > 0 {
			if p, e := s.saveGfriendsPortrait(ctx, model.JavActorProfile{PersonID: personID, Name: cleanNames[0]}, portraitURLs, true); e == nil && p != "" {
				avatarOut = p
			} else {
				profileErr = e
			}
		} else if gErr != nil {
			profileErr = gErr
		}
	} else {
		avatarOut = existingProf.AvatarPath
	}

	if updated, upErr := upsertIdolMetaDB(s.db.WithContext(ctx), personID, cleanNames[0], merged, true); upErr == nil && updated {
		profileUpdated = true
	}

	if avatarOut == "" && !profileUpdated {
		if profileErr != nil {
			return "", false, profileErr
		}
		return "", false, errors.New("未检索到该女优的外部档案或头像")
	}
	return avatarOut, profileUpdated, nil
}

// SanitizeCorruptedActorProfiles 自动清理早期版本遗留的损坏罗马音（如 "\xbc\x89- kanna seto"）和错误 "T" 罩杯（来自 "T〇-B〇-W〇-H〇"）。
func SanitizeCorruptedActorProfiles(db *gorm.DB) {
	if db == nil {
		return
	}
	var profiles []model.JavActorProfile
	if err := db.Find(&profiles).Error; err != nil {
		return
	}
	for _, p := range profiles {
		updates := map[string]any{}
		if isCorruptedRomanName(p.RomanName) {
			updates["roman_name"] = cleanCorruptedRomanName(p.RomanName)
		}
		if isCorruptedCup(p.Cup, p.Bust) {
			updates["cup"] = ""
		}
		if len(updates) > 0 {
			updates["updated_at"] = time.Now()
			_ = db.Model(&model.JavActorProfile{}).Where("person_id = ?", p.PersonID).Updates(updates).Error
		}
	}
}
