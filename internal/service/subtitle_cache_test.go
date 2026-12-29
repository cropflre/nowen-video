package service

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nowen-video/nowen-video/internal/config"
	"go.uber.org/zap"
)

func TestSubtitleCacheIsolationAcrossLibraries(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg required")
	}
	root := t.TempDir()
	cfg := &config.Config{}
	cfg.Cache.CacheDir = filepath.Join(root, "cache")
	cfg.App.FFmpegPath = ffmpeg
	s := NewScannerService(nil, nil, cfg, zap.NewNop().Sugar())
	makeMedia := func(lib, label string) (string, string) {
		dir := filepath.Join(root, lib)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		sub := filepath.Join(dir, "Movie.zh.srt")
		if err := os.WriteFile(sub, []byte("1\n00:00:00,000 --> 00:00:00,500\n"+label+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		video := filepath.Join(dir, "Movie.mkv")
		if out, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "color=c=black:s=16x16:d=1", "-i", sub, "-c:v", "mpeg4", "-c:s", "srt", video).CombinedOutput(); err != nil {
			t.Fatalf("fixture: %v %s", err, out)
		}
		return video, sub
	}
	a, sa := makeMedia("a", "ALLOWED")
	b, sb := makeMedia("b", "RESTRICTED")
	cache := s.SubtitleCacheDir()
	if err := os.MkdirAll(cache, 0755); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(cache, "Movie_1.vtt")
	if err := os.WriteFile(legacy, []byte("LEGACY UNVERIFIED"), 0600); err != nil {
		t.Fatal(err)
	}
	extract := func(media, label string) string {
		p, err := s.ExtractSubtitle(media, 1, "vtt")
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(p)
		if err != nil || !strings.Contains(string(data), label) {
			t.Fatalf("wrong subtitle: %v %s", err, data)
		}
		return p
	}
	pa := extract(a, "ALLOWED")
	pb := extract(b, "RESTRICTED")
	if pa == pb || pa == legacy || pb == legacy {
		t.Fatal("cache alias")
	}
	if !ExtractedSubtitleBelongs(a, pa, cache) || ExtractedSubtitleBelongs(a, pb, cache) || ExtractedSubtitleBelongs(a, legacy, cache) {
		t.Fatal("cache authorization failure")
	}
	if !ExternalSubtitleBelongs(a, sa, cache) || ExternalSubtitleBelongs(a, sb, cache) {
		t.Fatal("raw subtitle authorization failure")
	}
	for _, tc := range []struct{ path, marker string }{{sa, "ALLOWED"}, {sb, "RESTRICTED"}} {
		got, err := s.ConvertSubtitleToVTTWithEncoding(tc.path)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(got)
		if !strings.Contains(string(data), tc.marker) {
			t.Fatalf("converted wrong marker: %s", data)
		}
	}
	// Distinct non-UTF8 sidecars must not share an intermediate file. UTF-16 LE
	// BOM inputs deterministically exercise the encoding converter.
	for _, tc := range []struct{ path, marker string }{{sa, "A"}, {sb, "B"}} {
		raw := []byte{0xff, 0xfe}
		for _, ch := range []byte("1\n00:00:00,000 --> 00:00:00,500\n" + tc.marker + "\n") {
			raw = append(raw, ch, 0)
		}
		if err := os.WriteFile(tc.path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		utf8Path, err := s.EnsureUTF8Subtitle(tc.path)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(utf8Path)
		if !strings.Contains(string(data), tc.marker+"\n") || !isValidUTF8(data) {
			t.Fatalf("wrong UTF8 cache %q", data)
		}
	}

	cacheA, _ := scopedSubtitleDir(cache, a, "downloaded", true)
	cacheB, _ := scopedSubtitleDir(cache, b, "downloaded", true)
	for _, dir := range []string{cacheA, cacheB} {
		if err := os.WriteFile(filepath.Join(dir, "Movie.zh.srt"), []byte("synthetic"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if !ExternalSubtitleBelongs(a, filepath.Join(cacheA, "Movie.zh.srt"), cache) || ExternalSubtitleBelongs(a, filepath.Join(cacheB, "Movie.zh.srt"), cache) {
		t.Fatal("downloaded fallback authorization failure")
	}
	if err := os.Symlink(pb, filepath.Join(filepath.Dir(pa), "2.vtt")); err == nil && ExtractedSubtitleBelongs(a, filepath.Join(filepath.Dir(pa), "2.vtt"), cache) {
		t.Fatal("symlink accepted")
	}
	if err := os.WriteFile(a, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	if ExtractedSubtitleBelongs(a, pa, cache) {
		t.Fatal("stale fingerprint accepted")
	}
	if data, _ := os.ReadFile(legacy); string(data) != "LEGACY UNVERIFIED" {
		t.Fatal("legacy file modified")
	}
}
