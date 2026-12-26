package service

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nowen-video/nowen-video/internal/model"
)

const maxDanmakuXMLBytes = 25 * 1024 * 1024 // 25MB

// DanmakuRawComment 标准化外部弹幕条目。
type DanmakuRawComment struct {
	SourceID string
	Author   string
	Content  string
	Position float64
	Color    string
	Mode     string // scroll / top / bottom
	Likes    int
}

type bilibiliXMLEntry struct {
	P    string `xml:"p,attr"`
	Text string `xml:",chardata"`
}

// ParseBilibiliXML 解析标准 B站/弹弹play XML 弹幕文件。
// 标准格式：<d p="时间(秒),模式,字号,颜色(十进制),时间戳,弹幕池,用户Hash,弹幕ID">内容</d>
func ParseBilibiliXML(data []byte) ([]DanmakuRawComment, error) {
	cleaned := sanitizeXMLBytes(data)
	if len(cleaned) == 0 {
		return nil, fmt.Errorf("XML 内容为空")
	}

	decoder := xml.NewDecoder(bytes.NewReader(cleaned))
	decoder.Strict = false
	decoder.AutoClose = xml.HTMLAutoClose
	decoder.Entity = xml.HTMLEntity

	items := make([]DanmakuRawComment, 0, 256)
	idx := 0
	for {
		tok, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			// 容忍尾部截断，已解析出弹幕则直接返回
			if len(items) > 0 {
				break
			}
			return nil, fmt.Errorf("解析弹幕 XML 失败: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok || !strings.EqualFold(se.Name.Local, "d") {
			continue
		}
		var entry bilibiliXMLEntry
		if err := decoder.DecodeElement(&entry, &se); err != nil {
			continue
		}
		text := normalizeDanmakuText(entry.Text)
		if text == "" || ContainsMagnetLink(text) {
			continue
		}
		pos, mode, color, author, dmid := parseBilibiliPAttr(entry.P)
		if dmid == "" {
			dmid = fmt.Sprintf("idx-%d", idx)
		}
		idx++
		items = append(items, DanmakuRawComment{
			SourceID: dmid,
			Author:   author,
			Content:  text,
			Position: pos,
			Color:    color,
			Mode:     mode,
		})
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("未在 XML 中解析到有效弹幕条目")
	}
	return items, nil
}

// parseBilibiliPAttr 解析 B站 XML 的 p 属性（8 段）或弹弹play 简化 p 属性（4 段）。
func parseBilibiliPAttr(p string) (position float64, mode, color, author, dmid string) {
	parts := strings.Split(strings.TrimSpace(p), ",")
	mode = "scroll"
	color = "#ffffff"
	if len(parts) >= 1 {
		if v, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64); err == nil && v >= 0 {
			position = v
		}
	}
	if len(parts) >= 2 {
		if m, err := strconv.Atoi(strings.TrimSpace(parts[1])); err == nil {
			mode = mapDanmakuModeInt(m)
		}
	}
	// B站 XML: time,mode,fontSize,color,timestamp,pool,uid,dmid
	// 弹弹play JSON p: time,mode,color,uid
	if len(parts) >= 5 {
		if c, err := strconv.ParseUint(strings.TrimSpace(parts[3]), 10, 32); err == nil {
			color = danmakuIntToHexColor(uint32(c))
		}
		if len(parts) >= 7 {
			author = strings.TrimSpace(parts[6])
		}
		if len(parts) >= 8 {
			dmid = strings.TrimSpace(parts[7])
		}
	} else {
		if len(parts) >= 3 {
			if c, err := strconv.ParseUint(strings.TrimSpace(parts[2]), 10, 32); err == nil {
				color = danmakuIntToHexColor(uint32(c))
			}
		}
		if len(parts) >= 4 {
			author = strings.TrimSpace(parts[3])
		}
	}
	return position, mode, color, author, dmid
}

func mapDanmakuModeInt(m int) string {
	switch m {
	case 4:
		return "bottom"
	case 5:
		return "top"
	default:
		return "scroll"
	}
}

func mapDanmakuModeToBilibiliInt(mode string) int {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "bottom":
		return 4
	case "top":
		return 5
	default:
		return 1
	}
}

func danmakuIntToHexColor(c uint32) string {
	c &= 0xFFFFFF
	if c == 0 {
		return "#ffffff"
	}
	return fmt.Sprintf("#%06x", c)
}

func hexColorToDanmakuInt(color string) uint32 {
	c := strings.TrimPrefix(strings.TrimSpace(color), "#")
	if len(c) != 6 {
		return 16777215
	}
	v, err := strconv.ParseUint(c, 16, 32)
	if err != nil {
		return 16777215
	}
	return uint32(v)
}

func normalizeDanmakuText(raw string) string {
	text := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	if text == "" {
		return ""
	}
	if isLowQualityNoiseDanmaku(text) {
		return ""
	}
	if utf8.RuneCountInString(text) > 180 {
		text = string([]rune(text)[:180])
	}
	return text
}

func isLowQualityNoiseDanmaku(s string) bool {
	runes := []rune(s)
	if len(runes) == 0 {
		return true
	}
	// 过滤形如 "+58" / "-12" 的无意义计数碎片
	if (runes[0] == '+' || runes[0] == '-') && len(runes) <= 5 {
		allDigit := len(runes) > 1
		for _, r := range runes[1:] {
			if r < '0' || r > '9' {
				allDigit = false
				break
			}
		}
		if allDigit {
			return true
		}
	}
	meaningful := 0
	for _, r := range runes {
		if (r >= 0x4e00 && r <= 0x9fff) ||
			(r >= 0x3040 && r <= 0x30ff) ||
			(r >= '0' && r <= '9') ||
			(r >= 'a' && r <= 'z') ||
			(r >= 'A' && r <= 'Z') {
			meaningful++
		}
	}
	if meaningful == 0 {
		return true
	}
	if len(runes) == 1 && runes[0] < 0x4e00 {
		return true
	}
	if len(runes) >= 4 && float64(meaningful)/float64(len(runes)) < 0.42 {
		return true
	}
	if len(runes) >= 4 && len(runes) <= 8 && float64(meaningful)/float64(len(runes)) <= 0.5 &&
		strings.ContainsAny(s, "()[]{}\\/|←→↑↓") {
		return true
	}
	return false
}

func sanitizeXMLBytes(data []byte) []byte {
	// 去除 UTF-8 BOM
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	// 剔除 XML 1.0 非法控制字符（保留 \t \n \r）
	out := make([]byte, 0, len(data))
	for _, b := range data {
		if b < 0x20 && b != 0x09 && b != 0x0A && b != 0x0D {
			continue
		}
		out = append(out, b)
	}
	return bytes.TrimSpace(out)
}

// ExportBilibiliXML 将弹幕列表序列化为标准 B站 XML 文件。
func ExportBilibiliXML(items []model.DanmakuComment) []byte {
	var buf bytes.Buffer
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n<i>\n")
	nowUnix := time.Now().Unix()
	for i, item := range items {
		text := normalizeDanmakuText(item.Content)
		if text == "" || ContainsMagnetLink(text) {
			continue
		}
		pos := item.Position
		if pos < 0 {
			pos = 0
		}
		modeInt := mapDanmakuModeToBilibiliInt(item.Mode)
		colorInt := hexColorToDanmakuInt(item.Color)
		ts := nowUnix
		if !item.CreatedAt.IsZero() {
			ts = item.CreatedAt.Unix()
		}
		uid := strings.ReplaceAll(strings.TrimSpace(item.Author), ",", "_")
		if uid == "" {
			uid = "nowen"
		}
		pAttr := fmt.Sprintf("%.2f,%d,25,%d,%d,0,%s,%d", pos, modeInt, colorInt, ts, uid, i+1)
		buf.WriteString(`  <d p="`)
		_ = xml.EscapeText(&buf, []byte(pAttr))
		buf.WriteString(`">`)
		_ = xml.EscapeText(&buf, []byte(text))
		buf.WriteString("</d>\n")
	}
	buf.WriteString("</i>\n")
	return buf.Bytes()
}

// findSidecarDanmakuXML 查找视频文件同级目录的侧挂 XML 弹幕（仅对本地视频文件生效）。
func findSidecarDanmakuXML(media *model.Media) string {
	if media == nil || strings.TrimSpace(media.StreamURL) != "" {
		return ""
	}
	videoPath := strings.TrimSpace(media.FilePath)
	if videoPath == "" {
		return ""
	}
	ext := filepath.Ext(videoPath)
	base := strings.TrimSuffix(videoPath, ext)
	if base == "" {
		return ""
	}
	candidates := []string{
		base + ".danmaku.xml",
		base + ".xml",
	}
	for _, candidate := range candidates {
		info, err := os.Stat(candidate)
		if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > maxDanmakuXMLBytes {
			continue
		}
		// 快速嗅探，避免把 NFO/非弹幕 XML 误当成弹幕
		f, err := os.Open(candidate)
		if err != nil {
			continue
		}
		head := make([]byte, 4096)
		n, _ := f.Read(head)
		_ = f.Close()
		snippet := string(head[:n])
		if strings.Contains(snippet, "<d ") || strings.Contains(snippet, "<d\t") || strings.Contains(snippet, "<i>") {
			return candidate
		}
	}
	return ""
}

func buildExternalDanmakuModels(mediaID, source, prefix string, raw []DanmakuRawComment) []model.DanmakuComment {
	now := time.Now()
	items := make([]model.DanmakuComment, 0, len(raw))
	seenSourceID := make(map[string]struct{}, len(raw))
	for i, r := range raw {
		content := normalizeDanmakuText(r.Content)
		if content == "" || ContainsMagnetLink(content) {
			continue
		}
		pos := r.Position
		if pos < 0 {
			pos = 0
		}
		color := strings.TrimSpace(r.Color)
		if !danmakuHexColorRegex.MatchString(color) {
			color = "#ffffff"
		}
		mode := strings.ToLower(strings.TrimSpace(r.Mode))
		if mode != "top" && mode != "bottom" {
			mode = "scroll"
		}
		sid := strings.TrimSpace(r.SourceID)
		if sid == "" {
			h := sha1.Sum([]byte(fmt.Sprintf("%s|%s|%.2f|%s|%d", mediaID, prefix, pos, content, i)))
			sid = hex.EncodeToString(h[:8])
		}
		scopedID := fmt.Sprintf("%s:%s:%s", mediaID, prefix, sid)
		if _, dup := seenSourceID[scopedID]; dup {
			scopedID = fmt.Sprintf("%s:%d", scopedID, i)
		}
		seenSourceID[scopedID] = struct{}{}

		items = append(items, model.DanmakuComment{
			MediaID:    mediaID,
			Source:     source,
			SourceID:   scopedID,
			Author:     strings.TrimSpace(r.Author),
			Content:    content,
			Likes:      r.Likes,
			Position:   pos,
			Color:      color,
			Mode:       mode,
			ImportedAt: now,
		})
	}
	return items
}
