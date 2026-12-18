package service

import (
	"context"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/nowen-video/nowen-video/internal/model"
)

// SearchMedia tries the actual indexed release first. Title-only matches are useful
// for manual selection, but don't prove that the timings fit this release.
func (s *SubtitleSearchService) SearchMedia(parent context.Context, media *model.Media, language, displayedTitle string) ([]SubtitleSearchResult, error) {
	ctx, cancel := context.WithTimeout(parent, 25*time.Second)
	defer cancel()

	var result []SubtitleSearchResult
	var lastErr error
	if strings.TrimSpace(media.FilePath) != "" {
		remote := media.StreamURL != "" || strings.EqualFold(filepath.Ext(media.FilePath), ".strm")
		result, lastErr = s.searchByFilename(ctx, media.FilePath, language, media.MediaType, remote)
		confirmed := false
		for i := range result {
			result[i].AutoEligible = !remote && result[i].Source == subtitleCatProviderName && exactSubtitleRelease(media.FilePath, result[i].Title, media.MediaType)
			confirmed = confirmed || result[i].AutoEligible || result[i].MatchType == "hash"
		}
		if confirmed {
			return result, nil
		}
		if IsSubtitleProviderUnavailable(lastErr) {
			return result, lastErr
		}
	}
	for _, title := range subtitleFallbackTitles(media.OrigTitle, media.Title, displayedTitle) {
		if ctx.Err() != nil {
			break
		}
		candidates, err := s.searchByTitle(ctx, title, media.Year, language, media.MediaType)
		if len(candidates) > 0 {
			return mergeSubtitleResults(result, candidates), nil
		}
		if err != nil {
			lastErr = err
			if IsSubtitleProviderUnavailable(err) {
				break
			}
		}
	}
	if len(result) != 0 {
		return result, nil
	}
	return result, lastErr
}

func subtitleFallbackTitles(original, title, displayed string) []string {
	var originalNames, chineseNames []string
	seen := make(map[string]bool)
	for _, value := range []string{original, title, displayed} {
		for _, part := range strings.FieldsFunc(value, func(r rune) bool { return r == '/' || r == '／' || r == '|' || r == '｜' }) {
			name := strings.TrimSpace(part)
			key := strings.ToLower(name)
			if name == "" || seen[key] {
				continue
			}
			seen[key] = true
			if strings.ContainsFunc(name, func(r rune) bool { return unicode.Is(unicode.Han, r) }) &&
				!strings.ContainsFunc(name, func(r rune) bool { return unicode.In(r, unicode.Hiragana, unicode.Katakana, unicode.Hangul) }) {
				chineseNames = append(chineseNames, name)
			} else {
				originalNames = append(originalNames, name)
			}
		}
	}
	// Keep provider requests bounded: one original and one Chinese title. If a
	// translation isn't present, a distinct stored alias can be the last fallback.
	if len(originalNames) > 0 && len(chineseNames) > 0 {
		return []string{originalNames[0], chineseNames[0]}
	}
	return append(originalNames, chineseNames...)[:min(len(originalNames)+len(chineseNames), 2)]
}

func exactSubtitleRelease(filePath, candidate, mediaType string) bool {
	base := filepath.Base(filePath)
	source := strings.TrimSuffix(base, filepath.Ext(base))
	// Requiring release details avoids treating a bare title as proof of timing.
	if !subtitleSearchTechToken.MatchString(source) || (mediaType == "episode" && !subtitleEpisodeTag.MatchString(source)) {
		return false
	}
	candidate = strings.TrimSpace(candidate)
	switch strings.ToLower(filepath.Ext(candidate)) {
	case ".srt", ".ass", ".ssa", ".vtt", ".mkv", ".mp4":
		candidate = strings.TrimSuffix(candidate, filepath.Ext(candidate))
	}
	tokenize := func(value string) string {
		return strings.Join(strings.FieldsFunc(strings.ToLower(value), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }), " ")
	}
	return tokenize(source) == tokenize(candidate)
}
