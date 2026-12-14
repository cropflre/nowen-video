package service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func openSerializedTestJavDB(t *testing.T) *gorm.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "jav_m2_m4.db") + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := model.AutoMigrateLite(db, false); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func TestRemainingFiveAdaptersOfflineSamples(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		// FANZA
		case r.URL.Path == "/search/=/searchstr=ssis001" || r.URL.Path == "/search/=/searchstr=ssis00001":
			_, _ = w.Write([]byte(`<a href="http://` + r.Host + `/digital/videoa/-/detail/=/cid=ssis00001/">ok</a>`))
		case r.URL.Path == "/digital/videoa/-/detail/=/cid=ssis00001/":
			_, _ = w.Write([]byte(`
				<html><body>
				<h1 id="title">FANZA官方测试标题</h1>
				<img id="package-src-1" src="http://` + r.Host + `/cover.jpg">
				<div class="mg-b20 lh4">FANZA官方简介</div>
				<table>
					<tr><td>品番：</td><td>ssis00001</td></tr>
					<tr><td>配信開始日：</td><td>2024/05/01</td></tr>
					<tr><td>収録時間：</td><td>125分</td></tr>
					<tr><td>メーカー：</td><td><a href="#">S1</a></td></tr>
				</table>
				<span class="d-review__average">4.6</span>
				</body></html>`))
		// MGStage
		case r.URL.Path == "/product/product_detail/259LUXU-1456/":
			_, _ = w.Write([]byte(`
				<html><body>
				<h1 class="tag">MGStage素人测试标题</h1>
				<a href="http://` + r.Host + `/cover.jpg" id="EnlargeImage"></a>
				<p class="introduction">MGStage简介</p>
				<table>
					<tr><th>品番：</th><td>259LUXU-1456</td></tr>
					<tr><th>配信開始日：</th><td>2024/03/20</td></tr>
					<tr><th>収録時間：</th><td>65min</td></tr>
					<tr><th>メーカー：</th><td><a href="#">ラグジュTV</a></td></tr>
					<tr><th>出演：</th><td><a href="#">素人甲</a></td></tr>
				</table>
				</body></html>`))
		// FC2Hub
		case r.URL.Path == "/archive" && r.URL.Query().Get("kw") == "1234567":
			_, _ = w.Write([]byte(`<a href="/article/9988" class="overlay">FC2-PPV-1234567 精确卡片</a>`))
		case r.URL.Path == "/article/9988":
			_, _ = w.Write([]byte(`
				<html><body>
				<h3 class="p-b-5">FC2-PPV-1234567 FC2测试标题</h3>
				<a href="http://` + r.Host + `/cover.jpg" class="comic-cover"></a>
				<div class="comic-description">FC2详细简介</div>
				<ul><li><strong>Seller</strong>: FC2卖家甲</li></ul>
				</body></html>`))
		// JAV321
		case r.URL.Path == "/search" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`
				<html><body>
				<div class="panel-heading"><h3>MIDV-123 JAV321中文标题</h3></div>
				<img src="http://` + r.Host + `/cover.jpg" class="img-responsive">
				<b>品番</b>: MIDV-123<br>
				<b>发行日期</b>: 2024-09-01<br>
				<b>制作商</b>: MOODYZ<br>
				<a href="/star/1">演员三</a>
				</body></html>`))
		// Freejavbt
		case r.URL.Path == "/search/SSIS-001":
			_, _ = w.Write([]byte(`<a class="box" href="/item/ssis-001">SSIS-001 精确卡片</a>`))
		case r.URL.Path == "/item/ssis-001":
			_, _ = w.Write([]byte(`
				<html><body>
				<h1 class="title">SSIS-001 Freejavbt中文标题</h1>
				<strong>番号:</strong><span>SSIS-001</span>
				<img class="video-cover" src="http://` + r.Host + `/cover.jpg">
				<div class="description">Freejavbt简介</div>
				<strong>片商:</strong><a href="#">S1</a>
				</body></html>`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfg := &config.Config{}
	cfg.App.DataDir = t.TempDir()
	cfg.AdultScraper.Enabled = true
	cfg.AdultScraper.EnableFanza = true
	cfg.AdultScraper.FanzaURL = srv.URL
	cfg.AdultScraper.EnableMGStage = true
	cfg.AdultScraper.MGStageURL = srv.URL
	cfg.AdultScraper.EnableFC2Hub = true
	cfg.AdultScraper.FC2HubURL = srv.URL
	cfg.AdultScraper.EnableJav321 = true
	cfg.AdultScraper.Jav321URL = srv.URL
	cfg.AdultScraper.EnableFreejavbt = true
	cfg.AdultScraper.FreejavbtURL = srv.URL
	cfg.AdultScraper.MinRequestInterval = 1
	cfg.AdultScraper.MaxRequestInterval = 2

	scraper := NewAdultScraperService(cfg, nil, zap.NewNop().Sugar())

	cases := []struct {
		source string
		code   string
		title  string
	}{
		{"fanza", "SSIS-001", "FANZA官方测试标题"},
		{"mgstage", "259LUXU-1456", "MGStage素人测试标题"},
		{"fc2hub", "FC2-PPV-1234567", "FC2-PPV-1234567 FC2测试标题"},
		{"jav321", "MIDV-123", "JAV321中文标题"},
		{"freejavbt", "SSIS-001", "SSIS-001 Freejavbt中文标题"},
	}
	for _, tc := range cases {
		meta, err := scraper.scrapeSingleSourceCtx(context.Background(), tc.source, tc.code, true)
		if err != nil {
			t.Fatalf("source %s failed for %s: %v", tc.source, tc.code, err)
		}
		if meta.Title == "" || !CodesEquivalent(tc.code, meta.ActualCode) {
			t.Fatalf("source %s parsed unexpected result: %+v", tc.source, meta)
		}
	}
}

func TestJavExportRoundTripMigrationAndRecovery(t *testing.T) {
	db := openSerializedTestJavDB(t)
	mediaDir := t.TempDir()
	videoPath := filepath.Join(mediaDir, "SSIS-001.mp4")
	if err := os.WriteFile(videoPath, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{}
	cfg.App.DataDir = t.TempDir()
	cfg.Cache.CacheDir = t.TempDir()
	logger := zap.NewNop().Sugar()
	repos := repository.NewRepositories(db)
	nfo := NewNFOService(logger)
	scraper := NewAdultScraperService(cfg, repos.Media, logger)
	assets := NewJavAssetService(db, cfg, scraper, nfo, logger)
	commit := NewJavCommitService(db, cfg, scraper, assets, nfo, logger)
	queue := NewJavQueueService(db, cfg, scraper, commit, assets, logger)
	defer queue.Stop()

	lib := &model.Library{ID: "lib-1", Name: "老库", Path: mediaDir, Type: "movie", ContentMode: "jav", IsPrivate: true, AllowAdultContent: true}
	_ = db.Create(lib).Error
	m := &model.Media{
		ID: "m-1", LibraryID: lib.ID, Title: "老库作品标题", Num: "SSIS-001",
		Overview: "老库剧情简介", Studio: "S1", Label: "S1Label", ReleaseDate: "2024-01-01",
		FilePath: videoPath, MediaType: "movie",
	}
	_ = db.Create(m).Error

	// 1. 老库迁移预览与幂等执行
	prev, err := commit.PreviewLegacyMigration(context.Background(), lib.ID)
	if err != nil || prev.Linkable != 1 {
		t.Fatalf("expected 1 linkable item, got %+v err=%v", prev, err)
	}
	exec1, err := commit.ExecuteLegacyMigration(context.Background(), lib.ID)
	if err != nil || exec1.Linkable != 1 {
		t.Fatalf("execute migration failed: %+v err=%v", exec1, err)
	}
	exec2, err := commit.ExecuteLegacyMigration(context.Background(), lib.ID)
	if err != nil || exec2.AlreadyDone != 1 || exec2.Linkable != 0 {
		t.Fatalf("repeat migration must be idempotent: %+v err=%v", exec2, err)
	}

	// 2. 导出预览与显式侧车 NFO 导出 + 再导入字段对照
	expPrev, err := assets.PreviewExport(context.Background(), JavExportRequest{LibraryID: lib.ID, IncludeNFO: true, IncludeArt: false})
	if err != nil || expPrev.CreateCount != 1 {
		t.Fatalf("expected 1 create in export preview, got %+v err=%v", expPrev, err)
	}
	expRes, err := assets.ExecuteExport(context.Background(), JavExportRequest{LibraryID: lib.ID, IncludeNFO: true, IncludeArt: false})
	if err != nil || expRes.Exported != 1 {
		t.Fatalf("export failed: %+v err=%v", expRes, err)
	}
	// 默认不覆盖：再次执行应 skip
	expRes2, err := assets.ExecuteExport(context.Background(), JavExportRequest{LibraryID: lib.ID, IncludeNFO: true, IncludeArt: false, Overwrite: false})
	if err != nil || expRes2.Skipped != 1 {
		t.Fatalf("second export without overwrite should skip: %+v err=%v", expRes2, err)
	}
	// 再读回 NFO 核对关键字段一致
	reimported := commit.ReadLocalNFOMetadata(videoPath)
	if reimported == nil || reimported.Code != "SSIS-001" || reimported.Title != "老库作品标题" || reimported.Plot != "老库剧情简介" {
		t.Fatalf("roundtrip NFO mismatch: %+v", reimported)
	}

	// 3. 模拟服务重启崩溃恢复（已提交 succeeded 不重复写，卡在 running 的复位为 queued）
	job := &model.JavScrapeJob{ID: "job-crash", LibraryID: lib.ID, Mode: "fill-missing", Status: "running", Total: 2}
	_ = db.Create(job).Error
	_ = db.Create(&model.JavScrapeItem{JobID: job.ID, LibraryID: lib.ID, MediaID: "m-done", Status: "succeeded"}).Error
	_ = db.Create(&model.JavScrapeItem{JobID: job.ID, LibraryID: lib.ID, MediaID: m.ID, Status: "running"}).Error
	// 全局开关关闭时重启恢复应把任务安全标为 cancelled，保留已提交项
	cfg.AdultScraper.Enabled = false
	queue.RecoverOnStartup()
	var doneItem model.JavScrapeItem
	db.Where("job_id = ? AND media_id = ?", job.ID, "m-done").First(&doneItem)
	if doneItem.Status != "succeeded" {
		t.Fatalf("committed item must remain succeeded after recovery, got %s", doneItem.Status)
	}
}

func TestJavOfflineScale1000Entries(t *testing.T) {
	db := openSerializedTestJavDB(t)
	mediaDir := t.TempDir()

	cfg := &config.Config{}
	cfg.App.DataDir = t.TempDir()
	cfg.Cache.CacheDir = t.TempDir()
	logger := zap.NewNop().Sugar()
	repos := repository.NewRepositories(db)
	nfo := NewNFOService(logger)
	scraper := NewAdultScraperService(cfg, repos.Media, logger)
	assets := NewJavAssetService(db, cfg, scraper, nfo, logger)
	commit := NewJavCommitService(db, cfg, scraper, assets, nfo, logger)
	queue := NewJavQueueService(db, cfg, scraper, commit, assets, logger)
	defer queue.Stop()

	lib := &model.Library{
		ID: "lib-1000", Name: "1000条压测库", Path: mediaDir, Type: "movie",
		ContentMode: "jav", IsPrivate: true, AllowAdultContent: true, AdultOnlineScrape: false,
	}
	_ = db.Create(lib).Error

	mediaBatch := make([]model.Media, 0, 1000)
	for i := 1; i <= 1000; i++ {
		code := fmt.Sprintf("SSIS-%03d", i)
		p := filepath.Join(mediaDir, code+".mp4")
		mediaBatch = append(mediaBatch, model.Media{
			ID: fmt.Sprintf("m-%04d", i), LibraryID: lib.ID, Title: code, FilePath: p, MediaType: "movie",
		})
	}
	if err := db.CreateInBatches(&mediaBatch, 200).Error; err != nil {
		t.Fatalf("seed 1000 media: %v", err)
	}

	var mBefore, mAfter runtime.MemStats
	runtime.ReadMemStats(&mBefore)
	t1 := time.Now()
	if _, err := queue.EnqueueLibraryScan(lib.ID, "scan"); err != nil {
		t.Fatalf("first scan enqueue: %v", err)
	}
	firstDur := time.Since(t1)

	t2 := time.Now()
	if _, err := queue.EnqueueLibraryScan(lib.ID, "scan"); err != nil {
		t.Fatalf("repeat scan enqueue: %v", err)
	}
	repeatDur := time.Since(t2)
	runtime.ReadMemStats(&mAfter)

	var wfCount int64
	db.Model(&model.JavWorkFile{}).Where("library_id = ?", lib.ID).Count(&wfCount)
	if wfCount != 1000 {
		t.Fatalf("expected 1000 work_file rows, got %d", wfCount)
	}
	t.Logf("1000条离线批量扫描性能: 首次=%v, 重复扫描=%v, AllocDelta=%d KB",
		firstDur, repeatDur, int64(mAfter.Alloc-mBefore.Alloc)/1024)
}
