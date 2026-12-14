package service

import (
	"path"
	"regexp"
	"strconv"
	"strings"
)

// ==================== 正式版增强番号解析与身份核验 ====================

// JavParseOptions 解析上下文选项
type JavParseOptions struct {
	ManualCode        string // 管理员手工绑定的番号（最高优先级）
	NFOCode           string // 合法同名 NFO 中的番号（次优先级）
	SiblingVideoCount int    // 同目录视频文件数量（>1 表示共享目录，父目录不能直接兜底）
}

// JavCodeCandidate 识别出的番号候选
type JavCodeCandidate struct {
	CanonicalCode string `json:"canonical_code"`
	RawSegment    string `json:"raw_segment"`
	CodeType      string `json:"code_type"` // standard / fc2 / heyzo / suren / uncensored / numeric / guochan / oumei
	Source        string `json:"source"`    // manual / nfo / filename / parent_dir
	Confidence    string `json:"confidence"` // high / medium / weak
}

// JavParseResult 结构化番号解析结果
type JavParseResult struct {
	Status        string             `json:"status"`         // recognized / needs_review / unrecognized
	AutoBindable  bool               `json:"auto_bindable"`  // 是否允许自动绑定并联网刮削
	CanonicalCode string             `json:"canonical_code"` // 规范番号（仅在单一明确或首候选时填充）
	RawSegment    string             `json:"raw_segment"`
	CodeType      string             `json:"code_type"`
	PartIndex     int                `json:"part_index"`  // 分段序号（1=CD1, 2=CD2...，0=非分段）
	PartLabel     string             `json:"part_label"`  // CD1 / PART2
	VersionTag    string             `json:"version_tag"` // 2160p / 1080p / 4K / 无码破解 / 中字 等
	HasChnSub     bool               `json:"has_chn_sub"`
	IsUncensored  bool               `json:"is_uncensored"`
	Source        string             `json:"source"` // manual / nfo / filename / parent_dir / none
	Reason        string             `json:"reason"` // 判定理由
	Candidates    []JavCodeCandidate `json:"candidates"`
}

var (
	reJavVersionRes = regexp.MustCompile(`(?i)(?:^|[-_. \[\(])(2160p|4k|uhd|1080p|fhd|720p|480p|8k)(?:[-_. \]\)]|$)`)
	reJavUncensored = regexp.MustCompile(`(?i)(?:^|[-_. \[\(])(uc|u|uncensored|hacked|leaked)(?:[-_. \]\)]|$)|无码|无修正|破解|流出`)
	reJavChnSubAll  = regexp.MustCompile(`(?i)(?:[-_. ](?:uc|ch|c)(?:[-_. ]|$))|中字|中文字幕|字幕版`)
	reJavPartTag    = regexp.MustCompile(`(?i)(?:^|[-_. ])(?:cd|part|pt|disc|disk)[\s_-]?(\d{1,2})(?:[-_. ]|$)`)

	// 全候选扫描正则（按特异性顺序）
	reScanFC2        = regexp.MustCompile(`(?i)\bFC2[-_ ]?(?:PPV[-_ ]?)?(\d{5,8})\b`)
	reScanHeyzo      = regexp.MustCompile(`(?i)\bHEYZO[-_ ]?(\d{3,5})\b`)
	reScanSuren      = regexp.MustCompile(`(?i)\b(\d{2,3}[A-Z]{2,6})[-_ ]?(\d{2,5}[A-Z]?)\b`)
	reScanStdHyphen  = regexp.MustCompile(`(?i)\b([A-Z]{2,6})[-_](\d{2,6}[Z]?)\b`)
	reScanCompact    = regexp.MustCompile(`(?i)\b([A-Z]{2,6})(\d{3,5})\b`)
	reScanUncensored = regexp.MustCompile(`\b(\d{6})[-_](\d{3,4})\b`)
	reScanNPrefix    = regexp.MustCompile(`(?i)\b(N\d{4})\b`)
)

// splitPathCrossPlatform 兼容 Windows、Unix 与 VFS 路径，返回 (parentDirName, baseFilenameWithoutExt)
func splitPathCrossPlatform(rawPath string) (string, string) {
	normalized := strings.ReplaceAll(strings.TrimSpace(rawPath), "\\", "/")
	// 去除 VFS 协议头（如 webdav://host/path）
	if idx := strings.Index(normalized, "://"); idx >= 0 {
		rest := normalized[idx+3:]
		if slash := strings.Index(rest, "/"); slash >= 0 {
			normalized = rest[slash:]
		} else {
			normalized = rest
		}
	}
	normalized = strings.TrimRight(normalized, "/")
	base := path.Base(normalized)
	ext := path.Ext(base)
	if len(ext) > 1 && len(ext) <= 6 {
		base = strings.TrimSuffix(base, ext)
	}
	dir := path.Dir(normalized)
	parent := ""
	if dir != "" && dir != "." && dir != "/" {
		parent = path.Base(dir)
	}
	return parent, base
}

// ParseCodeDetailed 对单个视频路径进行完整结构化番号解析
func ParseCodeDetailed(filePath string, opts JavParseOptions) *JavParseResult {
	res := &JavParseResult{
		Status:     "unrecognized",
		Source:     "none",
		Candidates: []JavCodeCandidate{},
	}

	parentDir, baseName := splitPathCrossPlatform(filePath)
	rawName := normalizeFullWidth(baseName)

	// 1. 提取分段、版本、字幕、无码标识（独立于番号来源，供分组使用）
	if m := reJavPartTag.FindStringSubmatch(rawName); len(m) >= 2 {
		if idx, err := strconv.Atoi(m[1]); err == nil && idx > 0 {
			res.PartIndex = idx
			res.PartLabel = "CD" + strconv.Itoa(idx)
		}
	}
	if m := reJavVersionRes.FindStringSubmatch(rawName); len(m) >= 2 {
		res.VersionTag = strings.ToLower(m[1])
		if res.VersionTag == "uhd" {
			res.VersionTag = "4k"
		}
	}
	if reJavChnSubAll.MatchString(rawName + ".") {
		res.HasChnSub = true
	}
	if reJavUncensored.MatchString(rawName) {
		res.IsUncensored = true
	}

	// 2. 优先级 1：人工绑定
	if mc := strings.TrimSpace(opts.ManualCode); mc != "" {
		norm, ctype := normalizeManualOrNFOCode(mc)
		if norm != "" {
			res.Status = "recognized"
			res.AutoBindable = true
			res.CanonicalCode = norm
			res.RawSegment = mc
			res.CodeType = ctype
			res.Source = "manual"
			res.Reason = "manual_binding"
			res.Candidates = []JavCodeCandidate{{
				CanonicalCode: norm,
				RawSegment:    mc,
				CodeType:      ctype,
				Source:        "manual",
				Confidence:    "high",
			}}
			return res
		}
	}

	// 3. 优先级 2：合法同名 NFO 番号
	if nc := strings.TrimSpace(opts.NFOCode); nc != "" {
		norm, ctype := normalizeManualOrNFOCode(nc)
		if norm != "" {
			res.Status = "recognized"
			res.AutoBindable = true
			res.CanonicalCode = norm
			res.RawSegment = nc
			res.CodeType = ctype
			res.Source = "nfo"
			res.Reason = "local_nfo"
			res.Candidates = []JavCodeCandidate{{
				CanonicalCode: norm,
				RawSegment:    nc,
				CodeType:      ctype,
				Source:        "nfo",
				Confidence:    "high",
			}}
			return res
		}
	}

	// 4. 先排除明确的普通影视/剧集/相机文件
	if isNonAdultFilename(baseName) {
		res.Status = "unrecognized"
		res.Reason = "non_jav_pattern"
		return res
	}

	// 5. 优先级 3：文件名解析（扫描所有候选，检测多番号冲突）
	fileCandidates := scanCodeCandidates(baseName, "filename")
	parentCandidates := []JavCodeCandidate{}
	if parentDir != "" && !isNonAdultFilename(parentDir) {
		parentCandidates = scanCodeCandidates(parentDir, "parent_dir")
	}

	if len(fileCandidates) > 1 {
		res.Status = "needs_review"
		res.AutoBindable = false
		res.CanonicalCode = ""
		res.Source = "filename"
		res.Reason = "multiple_codes"
		res.Candidates = fileCandidates
		return res
	}

	if len(fileCandidates) == 1 {
		cand := fileCandidates[0]
		// 检查是否与父目录番号冲突（仅当父目录是明确单一番号且与文件名不同）
		if len(parentCandidates) == 1 && !CodesEquivalent(cand.CanonicalCode, parentCandidates[0].CanonicalCode) && opts.SiblingVideoCount <= 1 {
			res.Status = "needs_review"
			res.AutoBindable = false
			res.CanonicalCode = cand.CanonicalCode
			res.RawSegment = cand.RawSegment
			res.CodeType = cand.CodeType
			res.Source = "filename"
			res.Reason = "parent_dir_conflict"
			res.Candidates = []JavCodeCandidate{cand, parentCandidates[0]}
			return res
		}
		res.CanonicalCode = cand.CanonicalCode
		res.RawSegment = cand.RawSegment
		res.CodeType = cand.CodeType
		res.Source = "filename"
		res.Candidates = fileCandidates
		if cand.Confidence == "weak" {
			res.Status = "needs_review"
			res.AutoBindable = false
			res.Reason = "weak_numeric_code"
		} else {
			res.Status = "recognized"
			res.AutoBindable = true
			res.Reason = "filename_match"
		}
		if cand.CodeType == "uncensored" || cand.CodeType == "numeric" || cand.CodeType == "fc2" || cand.CodeType == "heyzo" {
			res.IsUncensored = true
		}
		return res
	}

	// 6. 优先级 4：父目录回退（仅当父目录无歧义且属于单作品目录时采用）
	if len(parentCandidates) == 1 {
		cand := parentCandidates[0]
		res.Candidates = parentCandidates
		res.RawSegment = cand.RawSegment
		res.CodeType = cand.CodeType
		res.Source = "parent_dir"
		if opts.SiblingVideoCount > 1 {
			// 多视频共享目录：禁止自动归属，保持待确认
			res.Status = "needs_review"
			res.AutoBindable = false
			res.CanonicalCode = ""
			res.Reason = "shared_parent_dir"
			return res
		}
		res.CanonicalCode = cand.CanonicalCode
		if cand.Confidence == "weak" {
			res.Status = "needs_review"
			res.AutoBindable = false
			res.Reason = "weak_numeric_code"
		} else {
			res.Status = "recognized"
			res.AutoBindable = true
			res.Reason = "unique_parent_dir"
		}
		return res
	}
	if len(parentCandidates) > 1 {
		res.Status = "needs_review"
		res.AutoBindable = false
		res.Source = "parent_dir"
		res.Reason = "multiple_parent_codes"
		res.Candidates = parentCandidates
		return res
	}

	res.Status = "unrecognized"
	res.Reason = "no_code_found"
	return res
}

// scanCodeCandidates 从单个名称中提取去重后的所有番号候选
func scanCodeCandidates(raw string, source string) []JavCodeCandidate {
	text := normalizeFullWidth(raw)
	text = reDomainPrefix.ReplaceAllString(text, "")
	// 先去括号内容（发布组 [Group]）
	text = reBrackets.ReplaceAllString(text, " ")
	// 去分段和常见分辨率/编码，避免干扰扫描
	text = reJavPartTag.ReplaceAllString(text, " ")
	text = reJavVersionRes.ReplaceAllString(text, " ")
	for _, noise := range cleanNoiseTags {
		re := regexp.MustCompile(`(?i)(^|[-_. ])` + regexp.QuoteMeta(noise) + `([-_. ]|$)`)
		text = re.ReplaceAllString(text, " ")
	}
	text = reStripChnSub.ReplaceAllString(text, " ")
	text = reTimestamp.ReplaceAllString(text, " ")
	upper := strings.ToUpper(text)

	seen := map[string]bool{}
	var out []JavCodeCandidate
	add := func(canonical, rawSeg, ctype, conf string) {
		normKey := NormalizeJavCode(canonical)
		if normKey == "" || seen[normKey] {
			return
		}
		seen[normKey] = true
		out = append(out, JavCodeCandidate{
			CanonicalCode: canonical,
			RawSegment:    rawSeg,
			CodeType:      ctype,
			Source:        source,
			Confidence:    conf,
		})
	}

	// 1. FC2-PPV-1234567
	for _, m := range reScanFC2.FindAllStringSubmatch(upper, -1) {
		add("FC2-PPV-"+m[1], m[0], "fc2", "high")
	}
	upperMasked := reScanFC2.ReplaceAllString(upper, " ")

	// 2. HEYZO-1234
	for _, m := range reScanHeyzo.FindAllStringSubmatch(upperMasked, -1) {
		add("HEYZO-"+m[1], m[0], "heyzo", "high")
	}
	upperMasked = reScanHeyzo.ReplaceAllString(upperMasked, " ")

	// 3. 素人数字前缀：259LUXU-1456 / 200GANA-2300
	for _, m := range reScanSuren.FindAllStringSubmatch(upperMasked, -1) {
		prefixLetters := getLetters(m[1])
		if isExcludedPrefix(prefixLetters) {
			continue
		}
		add(strings.ToUpper(m[1])+"-"+strings.ToUpper(m[2]), m[0], "suren", "high")
	}
	upperMasked = reScanSuren.ReplaceAllString(upperMasked, " ")

	// 4. 标准连字符/下划线番号：MIDV-123 / MIDV_123 / SSIS-001
	for _, m := range reScanStdHyphen.FindAllStringSubmatch(upperMasked, -1) {
		prefix := strings.ToUpper(m[1])
		num := strings.ToUpper(m[2])
		if isExcludedPrefix(prefix) {
			continue
		}
		// 排除纯日期年份样式（如 XX-2025 且非标准番号场景暂允许，但 8 位以上已由正则排除）
		if len(prefix) == 2 && len(num) == 4 && (strings.HasPrefix(num, "19") || strings.HasPrefix(num, "20")) && (prefix == "EP" || prefix == "NO" || prefix == "CH") {
			continue
		}
		add(prefix+"-"+num, m[0], "standard", "high")
	}
	upperMasked = reScanStdHyphen.ReplaceAllString(upperMasked, " ")

	// 5. 紧凑无连字符番号（保留前导零）：ssis001 -> SSIS-001；SSNI00644 -> SSNI-644
	for _, m := range reScanCompact.FindAllStringSubmatch(upperMasked, -1) {
		prefix := strings.ToUpper(m[1])
		digits := m[2]
		if isExcludedPrefix(prefix) {
			continue
		}
		// 跳过明显像分辨率/年份的串
		if len(digits) == 4 && (strings.HasPrefix(digits, "19") || strings.HasPrefix(digits, "20")) && len(prefix) >= 5 {
			continue
		}
		if len(digits) >= 5 && strings.HasPrefix(digits, "00") {
			digits = digits[2:]
		}
		add(prefix+"-"+digits, m[0], "standard", "high")
	}
	upperMasked = reScanCompact.ReplaceAllString(upperMasked, " ")

	// 6. 6位_3~4位 数字型无码候选（如 123456_789）：标记为 weak，缺来源证据时待确认
	for _, m := range reScanUncensored.FindAllStringSubmatch(upperMasked, -1) {
		add(m[1]+"-"+m[2], m[0], "numeric", "weak")
	}
	upperMasked = reScanUncensored.ReplaceAllString(upperMasked, " ")

	// 7. N1234 东京热无码
	for _, m := range reScanNPrefix.FindAllStringSubmatch(upperMasked, -1) {
		add(strings.ToLower(m[1]), m[0], "uncensored", "medium")
	}

	return out
}

func normalizeManualOrNFOCode(raw string) (string, string) {
	cands := scanCodeCandidates(raw, "manual")
	if len(cands) > 0 {
		return cands[0].CanonicalCode, cands[0].CodeType
	}
	cleaned := strings.ToUpper(strings.TrimSpace(normalizeFullWidth(raw)))
	if cleaned == "" {
		return "", ""
	}
	return cleaned, "standard"
}

// NormalizeJavCode 生成用于精确身份比对的规范番号键（大小写/分隔符/FC2 变体一致，绝不模糊截断数字）
func NormalizeJavCode(code string) string {
	s := strings.ToUpper(strings.TrimSpace(normalizeFullWidth(code)))
	if s == "" {
		return ""
	}
	if m := reScanFC2.FindStringSubmatch(s); len(m) >= 2 {
		return "FC2-PPV-" + strings.TrimLeft(m[1], "0")
	}
	if m := reScanHeyzo.FindStringSubmatch(s); len(m) >= 2 {
		return "HEYZO-" + m[1]
	}
	// 统一分隔符为 '-'
	s = strings.ReplaceAll(s, "_", "-")
	s = strings.ReplaceAll(s, " ", "-")
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	// 如果没有连字符但是标准字母+数字（如 SSIS001），补连字符
	if !strings.Contains(s, "-") {
		if m := reScanCompact.FindStringSubmatch(s); len(m) >= 3 {
			digits := m[2]
			if len(digits) >= 5 && strings.HasPrefix(digits, "00") {
				digits = digits[2:]
			}
			return m[1] + "-" + digits
		}
	}
	return s
}

// CodesEquivalent 严格判定数据源返回的实际番号是否与目标番号一致（允许等价写法，如 SSIS-001 vs SSIS001、
// SSIS-001 vs SSIS-00001；但绝不允许 ABC-123 匹配 ABC-1234！）
func CodesEquivalent(expected, actual string) bool {
	ne := NormalizeJavCode(expected)
	na := NormalizeJavCode(actual)
	if ne == "" || na == "" {
		return false
	}
	if ne == na {
		return true
	}
	// 同字母前缀且数值部分去前导零后完全相等（如 SSIS-001 == SSIS-00001，但 ABC-123 != ABC-1234）
	pe, de, ok1 := splitCodePrefixDigits(ne)
	pa, da, ok2 := splitCodePrefixDigits(na)
	if ok1 && ok2 && pe == pa {
		return strings.TrimLeft(de, "0") == strings.TrimLeft(da, "0")
	}
	return false
}

func splitCodePrefixDigits(norm string) (string, string, bool) {
	idx := strings.LastIndex(norm, "-")
	if idx <= 0 || idx >= len(norm)-1 {
		return "", "", false
	}
	prefix := norm[:idx]
	digits := norm[idx+1:]
	for _, r := range digits {
		if r < '0' || r > '9' {
			return "", "", false
		}
	}
	return prefix, digits, true
}
