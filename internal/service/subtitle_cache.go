package service

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// subtitleSourceKey binds cache entries to a canonical source path and its
// current file identity. Legacy basename-only artifacts are never reused.
func subtitleSourceKey(source string) (string, error) {
	abs, err := filepath.Abs(source)
	if err != nil {
		return "", err
	}
	canonical, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(canonical)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("subtitle source is not a regular file")
	}
	key := fmt.Sprintf("%s\x00%d\x00%d", canonical, info.Size(), info.ModTime().UnixNano())
	return fmt.Sprintf("%x", sha256.Sum256([]byte(key))), nil
}

// scopedSubtitleDir refuses redirected child directories in the cache.
func scopedSubtitleDir(cache, source, kind string, create bool) (string, error) {
	key, err := subtitleSourceKey(source)
	if err != nil {
		return "", err
	}
	return scopedSubtitleDirKey(cache, key, kind, create)
}
func scopedSubtitleDirKey(cache, key, kind string, create bool) (string, error) {
	var err error
	if create {
		if err = os.MkdirAll(cache, 0755); err != nil {
			return "", err
		}
	}
	root, err := filepath.EvalSymlinks(cache)
	if err != nil {
		return "", err
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return "", err
	}
	dir := root
	for _, part := range []string{"v2", kind, key} {
		dir = filepath.Join(dir, part)
		if create {
			if err = os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
				return "", err
			}
		}
		info, err := os.Lstat(dir)
		if err != nil {
			return "", err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("unsafe subtitle cache directory")
		}
	}
	return dir, nil
}
func regularSubtitleFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}
func subtitleExtension(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".srt", ".vtt", ".ass", ".ssa", ".sub", ".idx":
		return true
	}
	return false
}
func subtitleNameMatches(base, path string) bool {
	stem := strings.ToLower(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
	base = strings.ToLower(base)
	if stem == base {
		return true
	}
	return strings.HasPrefix(stem, base+".") || strings.HasPrefix(stem, base+"_") || strings.HasPrefix(stem, base+"-") || strings.HasPrefix(stem, base+" ")
}

// ExternalSubtitleBelongs rejects links and ambiguous prefix matches. When a
// longer sibling media stem exists, the subtitle belongs only to that sibling.
func ExternalSubtitleBelongs(media, sub, cache string) bool {
	if !subtitleExtension(sub) || !regularSubtitleFile(sub) {
		return false
	}
	base := strings.TrimSuffix(filepath.Base(media), filepath.Ext(media))
	if !subtitleNameMatches(base, sub) {
		return false
	}
	subDir, err := filepath.EvalSymlinks(filepath.Dir(sub))
	if err != nil {
		return false
	}
	mediaDir, err := filepath.EvalSymlinks(filepath.Dir(media))
	if err != nil {
		return false
	}
	subDir, _ = filepath.Abs(subDir)
	mediaDir, _ = filepath.Abs(mediaDir)
	if subDir != mediaDir {
		dir, err := scopedSubtitleDir(cache, media, "downloaded", false)
		return err == nil && subDir == dir
	}
	return unambiguousSidecarName(media, sub, mediaDir)
}
func unambiguousSidecarName(media, sub, mediaDir string) bool {
	base := strings.TrimSuffix(filepath.Base(media), filepath.Ext(media))
	entries, err := os.ReadDir(mediaDir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() || !supportedExts[strings.ToLower(filepath.Ext(entry.Name()))] {
			continue
		}
		other := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		if len(other) > len(base) && subtitleNameMatches(other, sub) {
			return false
		}
		// Different video extensions with the same stem are ambiguous. A scoped
		// downloaded/extracted copy can still be used without guessing ownership.
		if strings.EqualFold(other, base) && !strings.EqualFold(entry.Name(), filepath.Base(media)) {
			return false
		}
	}
	return true
}
func ExtractedSubtitleBelongs(media, path, cache string) bool {
	if !regularSubtitleFile(path) || !subtitleExtension(path) {
		return false
	}
	dir, err := scopedSubtitleDir(cache, media, "extracted", false)
	if err != nil {
		return false
	}
	actual, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return false
	}
	actual, _ = filepath.Abs(actual)
	if actual != dir {
		return false
	}
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	index, err := strconv.Atoi(stem)
	return err == nil && index >= 0
}
