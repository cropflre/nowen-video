package service

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func TestLibraryPathChangePurgesStaleMediaAndCaches(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := model.AutoMigrateLite(db, false); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	dirA := filepath.Join(t.TempDir(), "old_movies")
	dirB := filepath.Join(t.TempDir(), "new_movies")
	if err := os.MkdirAll(dirA, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dirB, 0o755); err != nil {
		t.Fatal(err)
	}
	oldFile := filepath.Join(dirA, "OldMovie.mp4")
	newFile := filepath.Join(dirB, "NewMovie.mp4")
	if err := os.WriteFile(oldFile, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newFile, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}

	lib := &model.Library{ID: "lib-1", Name: "电影", Path: dirA, Type: "movie"}
	if err := db.Create(lib).Error; err != nil {
		t.Fatal(err)
	}
	oldMedia := &model.Media{ID: "m-old", LibraryID: lib.ID, Title: "老友鬼鬼", FilePath: oldFile, MediaType: "movie"}
	newMedia := &model.Media{ID: "m-new", LibraryID: lib.ID, Title: "新电影", FilePath: newFile, MediaType: "movie"}
	if err := db.Create(oldMedia).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(newMedia).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.WatchHistory{ID: "wh-1", UserID: "u-1", MediaID: oldMedia.ID, Position: 120}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Favorite{ID: "fav-1", UserID: "u-1", MediaID: oldMedia.ID}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.RecommendCache{UserID: "u-1", Results: `[{"id":"m-old"}]`, ExpiresAt: time.Now().Add(time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}

	repos := repository.NewRepositories(db)
	svc := NewLibraryService(
		repos.Library, repos.Media, repos.Series, repos.Favorite, repos.WatchHistory, repos.MediaPerson,
		repos.ScanClassification, repos.RecommendCache, repos.PlaybackStats, repos.MediaProbe, repos.MovieCollection,
		&config.Config{Cache: config.CacheConfig{CacheDir: t.TempDir()}},
		nil, nil, zap.NewNop().Sugar(),
	)

	// 更换媒体库目录为 dirB（此时 dirA 和 oldFile 依然存在于磁盘上）
	lib.SetAllPaths([]string{dirB})
	if err := svc.Update(lib); err != nil {
		t.Fatalf("update library failed: %v", err)
	}

	// 验证旧目录记录已从 DB、观看历史、收藏、推荐缓存中全部清除，新目录记录保留
	var remaining []model.Media
	if err := db.Where("library_id = ?", lib.ID).Find(&remaining).Error; err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 1 || remaining[0].ID != newMedia.ID {
		t.Fatalf("expected only new media to remain, got %+v", remaining)
	}

	var whCount, favCount, recCount int64
	db.Model(&model.WatchHistory{}).Where("media_id = ?", oldMedia.ID).Count(&whCount)
	db.Model(&model.Favorite{}).Where("media_id = ?", oldMedia.ID).Count(&favCount)
	db.Model(&model.RecommendCache{}).Count(&recCount)
	if whCount != 0 || favCount != 0 || recCount != 0 {
		t.Fatalf("expected stale caches purged, got wh=%d fav=%d rec=%d", whCount, favCount, recCount)
	}

	// 验证旧目录源视频文件本身未被删除
	if _, err := os.Stat(oldFile); err != nil {
		t.Fatalf("source video file in old directory must NOT be deleted: %v", err)
	}
}
