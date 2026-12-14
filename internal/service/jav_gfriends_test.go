package service

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"go.uber.org/zap"
)

func TestJavGfriendsBackfill(t *testing.T) {
	db := openSerializedTestJavDB(t)
	cfg := &config.Config{}
	cfg.App.DataDir = t.TempDir()
	cfg.AdultScraper.EnableJavBus = true
	logger := zap.NewNop().Sugar()
	scraper := NewAdultScraperService(cfg, repository.NewRepositories(db).Media, logger)
	assets := NewJavAssetService(db, cfg, scraper, nil, logger)
	q := NewJavQueueService(db, cfg, scraper, nil, assets, logger)
	defer q.Stop()
	lib := model.Library{ID: "lib", Name: "Test", Path: t.TempDir(), Type: "movie", ContentMode: "jav", AllowAdultContent: true, AdultOnlineScrape: true, AutoScrapeMetadata: true}
	media := model.Media{ID: "file", LibraryID: lib.ID, MediaType: "movie", FilePath: filepath.Join(lib.Path, "ABC-123.mp4")}
	work := model.JavWork{ID: "w", LibraryID: lib.ID, CanonicalCode: "ABC-123"}
	link := model.JavWorkFile{WorkID: work.ID, MediaID: media.ID, LibraryID: lib.ID}
	for _, v := range []any{&lib, &media, &work, &link} {
		if err := db.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	ids, err := syncJavPeopleDiffTx(db, media.ID, &AdultMetadata{Actresses: []string{"测试 A", "B", "C", "D"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	photo := makeTestJPEGBytes(t, 140, 180)
	existing := filepath.Join(cfg.App.DataDir, "existing.jpg")
	if err := os.WriteFile(existing, photo, 0644); err != nil {
		t.Fatal(err)
	}
	for _, prof := range []model.JavActorProfile{
		{PersonID: ids["B"], CoverWorkID: work.ID},
		{PersonID: ids["C"], AvatarPath: existing},
	} {
		if err := db.Create(&prof).Error; err != nil {
			t.Fatal(err)
		}
	}
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/Content/0-STUDIO/AI-测试 A.jpg" || r.URL.Query().Get("t") != "123" {
			t.Errorf("incorrect image URL %s", r.RequestURI)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(photo)
	}))
	defer srv.Close()
	raw := []byte(`{"Content":{"0-STUDIO":{"测试 A.jpg":"AI-测试 A.jpg?t=123","B.jpg":"b.jpg","C.jpg":"c.jpg"}}}`)
	assets.portraits.index, err = parseGfriendsIndex(raw, srv.URL+"/")
	assets.portraits.loadedAt = time.Now()
	if err != nil {
		t.Fatal(err)
	}
	run := func() {
		q.RecoverOnStartup()
		q.wg.Wait()
	}
	run()
	cfg.AdultScraper.Enabled = true
	if err := db.Model(&lib).Update("adult_online_scrape", false).Error; err != nil {
		t.Fatal(err)
	}
	run()
	if hits.Load() != 0 {
		t.Fatal("offline library made a network request")
	}
	if err := db.Model(&lib).Update("adult_online_scrape", true).Error; err != nil {
		t.Fatal(err)
	}
	run()
	run()
	if hits.Load() != 1 {
		t.Fatalf("expected one download, got %d", hits.Load())
	}
	path, err := assets.ResolveIdolAvatar(context.Background(), ids["测试 A"], []string{lib.ID})
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, photo) {
		t.Fatal("did not preserve full source image")
	}
	if _, err := assets.ResolveIdolAvatar(context.Background(), ids["D"], nil); err == nil {
		t.Fatal("unknown actor inherited a picture")
	}
}
