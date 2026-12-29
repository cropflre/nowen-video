package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func TestASRSubtitleCacheIsolation(t *testing.T) {
	root := t.TempDir()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Media{}); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	cfg.Cache.CacheDir = filepath.Join(root, "cache")
	repos := repository.NewRepositories(db)
	asr := NewASRService(cfg, repos.Media, zap.NewNop().Sugar())
	for _, id := range []string{"allowed", "restricted"} {
		dir := filepath.Join(root, id)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "Movie.mkv")
		if err := os.WriteFile(path, []byte(id), 0600); err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.Media{ID: id, LibraryID: id, FilePath: path, Title: id, MediaType: "movie"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	legacy := filepath.Join(cfg.Cache.CacheDir, "subtitles", "ai", "Movie_ai_en.vtt")
	if err := os.MkdirAll(filepath.Dir(legacy), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, []byte("LEGACY"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := asr.GetVTTPath("allowed"); err == nil {
		t.Fatal("legacy AI subtitle accepted")
	}
	paths := map[string]string{}
	for _, id := range []string{"allowed", "restricted"} {
		path, err := asr.getVTTCachePath(id, "en", true)
		if err != nil {
			t.Fatal(err)
		}
		if err := writeSubtitleAtomically(path, []byte(id)); err != nil {
			t.Fatal(err)
		}
		read, err := asr.GetVTTPath(id)
		if err != nil || path != read {
			t.Fatalf("AI cache %s: %v", read, err)
		}
		translated, err := asr.getTranslatedVTTPath(id, path, "zh-CN", true)
		if err != nil {
			t.Fatal(err)
		}
		if err := writeSubtitleAtomically(translated, []byte(id)); err != nil {
			t.Fatal(err)
		}
		got, err := asr.GetTranslatedVTTPath(id, "zh-CN")
		if err != nil || got != translated {
			t.Fatalf("translation cache %s: %v", got, err)
		}
		paths[id] = path
	}
	if paths["allowed"] == paths["restricted"] {
		t.Fatal("AI cache alias")
	}
	if _, err := asr.getVTTCachePath("allowed", "../escape", true); err == nil {
		t.Fatal("unsafe language accepted")
	}
	if err := asr.DeleteSubtitle("allowed"); err != nil {
		t.Fatal(err)
	}
	if _, err := asr.GetVTTPath("allowed"); err == nil {
		t.Fatal("delete didn't remove own current cache")
	}
	if data, err := os.ReadFile(paths["restricted"]); err != nil || !strings.Contains(string(data), "restricted") {
		t.Fatal("cross-library delete")
	}
	if data, err := os.ReadFile(legacy); err != nil || string(data) != "LEGACY" {
		t.Fatal("legacy file altered")
	}
}
