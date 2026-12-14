package service

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func makeTestJPEGBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 120, G: 80, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

func openTestJavDB(t *testing.T) (*gorm.DB, string) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "jav_test.db")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := model.AutoMigrateLite(db, false); err != nil {
		t.Fatalf("AutoMigrateLite: %v", err)
	}
	return db, dbPath
}

func TestJavAdaptersStrictIdentityAndErrors(t *testing.T) {
	coverBytes := makeTestJPEGBytes(t, 800, 538)
	var hits429 atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/cover.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(coverBytes)
		case r.URL.Path == "/SSIS-001":
			// 正确 JavBus 页
			_, _ = w.Write([]byte(`
				<html><body>
				<h3>SSIS-001 测试作品标题</h3>
				<p><span class="header">識別碼:</span> <span style="color:#CC0000;">SSIS-001</span></p>
				<p><span class="header">發行日期:</span> 2024-06-15</p>
				<p><span class="header">長度:</span> 120分鐘</p>
				<p><span class="header">導演:</span> <a href="/d/1">测试导演</a></p>
				<p><span class="header">製作商:</span> <a href="/s/1">S1 NO.1 STYLE</a></p>
				<p><span class="header">發行商:</span> <a href="/l/1">S1</a></p>
				<p><span class="header">系列:</span> <a href="/ser/1">测试系列</a></p>
				<a class="bigImage" href="/cover.jpg"><img src="/cover.jpg"></a>
				<a class="avatar-box" href="/star/1"><img src="/cover.jpg"><span>演员甲</span></a>
				<span class="genre"><label><a href="/g/1">剧情</a></label></span>
				</body></html>`))
		case r.URL.Path == "/ABC-123":
			// 返回错误番号 ABC-1234（身份错配，必须拒绝）
			_, _ = w.Write([]byte(`
				<html><body>
				<h3>ABC-1234 错误的影片</h3>
				<p><span class="header">識別碼:</span> <span>ABC-1234</span></p>
				</body></html>`))
		case r.URL.Path == "/search" && r.URL.Query().Get("q") == "ABC-123":
			// JavDB 搜索首条是 ABC-1234，不含精确匹配 ABC-123
			_, _ = w.Write([]byte(`
				<html><body>
				<a href="/v/wrong1" class="box"><div class="video-title"><strong>ABC-1234</strong> 错配片</div></a>
				</body></html>`))
		case r.URL.Path == "/search" && r.URL.Query().Get("q") == "MIDV-123":
			_, _ = w.Write([]byte(`
				<html><body>
				<a href="/v/wrong0" class="box"><div class="video-title"><strong>MIDV-1234</strong> 干扰项</div></a>
				<a href="/v/right1" class="box"><div class="video-title"><strong>MIDV-123</strong> 精确命中</div></a>
				</body></html>`))
		case r.URL.Path == "/v/right1":
			_, _ = w.Write([]byte(`
				<html><body>
				<h2 class="title is-4"><strong>MIDV-123 JavDB测试标题</strong></h2>
				<img src="` + "http://" + r.Host + `/cover.jpg" class="video-cover">
				<strong>番號:</strong> <span class="value">MIDV-123</span>
				<span class="score"><span class="value">4.5</span></span>
				<strong>日期:</strong> 2024-08-01
				<strong>時長:</strong> 140 分鐘
				<strong>片商:</strong> <a href="#">MOODYZ</a>
				<strong>導演:</strong> <a href="#">导演乙</a>
				<strong>演員:</strong><div class="panel-block"><a href="#">演员乙</a></div>
				<strong>類別:</strong><div class="panel-block"><a href="#">单体作品</a></div>
				</body></html>`))
		case r.URL.Path == "/RATE-429":
			if hits429.Add(1) == 1 {
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			_, _ = w.Write([]byte(`<html><body><h3>RATE-429 限流恢复成功</h3><p><span class="header">識別碼:</span> <span>RATE-429</span></p></body></html>`))
		case r.URL.Path == "/LOGIN-001":
			_, _ = w.Write([]byte(`<html><body><h1>請先登入</h1><form>member login</form></body></html>`))
		case r.URL.Path == "/BROKEN-001":
			_, _ = w.Write([]byte(`<html><body><div>完全变化的新页面结构</div></body></html>`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfg := &config.Config{}
	cfg.App.DataDir = t.TempDir()
	cfg.Cache.CacheDir = t.TempDir()
	cfg.AdultScraper.Enabled = true
	cfg.AdultScraper.EnableJavBus = true
	cfg.AdultScraper.JavBusURL = srv.URL
	cfg.AdultScraper.EnableJavDB = true
	cfg.AdultScraper.JavDBURL = srv.URL
	cfg.AdultScraper.MinRequestInterval = 1
	cfg.AdultScraper.MaxRequestInterval = 2
	cfg.AdultScraper.RequestTimeout = 5
	cfg.AdultScraper.MaxRetries = 2

	logger := zap.NewNop().Sugar()
	scraper := NewAdultScraperService(cfg, nil, logger)
	scraper.SetCache(NewAdultMetadataCache(cfg.App.DataDir))

	// 1. JavBus 正常解析与四项诊断测试
	testRes := scraper.TestSource(context.Background(), "javbus", "SSIS-001")
	if !testRes.ConnectivityOK || !testRes.IdentityMatchOK || !testRes.ParseOK || !testRes.ImageAccessOK {
		t.Fatalf("expected all 4 javbus checks OK, got %+v", testRes)
	}

	// 2. 身份错配（ABC-123 遇到 ABC-1234）在 JavBus 和 JavDB 均必须拒绝
	if _, err := scraper.scrapeSingleSourceCtx(context.Background(), "javbus", "ABC-123", true); ClassifyJavError(err) != JavErrIdentityMismatch {
		t.Fatalf("javbus must reject ABC-1234 for ABC-123 with identity_mismatch, got %v", err)
	}
	if _, err := scraper.scrapeSingleSourceCtx(context.Background(), "javdb", "ABC-123", true); ClassifyJavError(err) != JavErrNotFound {
		t.Fatalf("javdb must reject wrong first search item ABC-1234, got %v", err)
	}

	// 3. JavDB 跳过干扰项 MIDV-1234，精确命中 MIDV-123，且标记 5 分制量表
	jdbMeta, err := scraper.scrapeSingleSourceCtx(context.Background(), "javdb", "MIDV-123", true)
	if err != nil {
		t.Fatalf("javdb exact match failed: %v", err)
	}
	if jdbMeta.Code != "MIDV-123" || jdbMeta.RatingScale != 5 || normalizeAdultRating(jdbMeta.Rating, jdbMeta.RatingScale, jdbMeta.Source) != 9.0 {
		t.Fatalf("unexpected javdb meta or rating scale: %+v", jdbMeta)
	}

	// 4. 429 限流带 Retry-After 自动重试成功
	rateMeta, err := scraper.scrapeSingleSourceCtx(context.Background(), "javbus", "RATE-429", true)
	if err != nil || rateMeta.Title != "限流恢复成功" {
		t.Fatalf("expected 429 retry recovery, got meta=%+v err=%v", rateMeta, err)
	}

	// 5. 登录页与结构变化错误分类
	if _, err := scraper.scrapeSingleSourceCtx(context.Background(), "javbus", "LOGIN-001", true); ClassifyJavError(err) != JavErrAuthRequired {
		t.Fatalf("expected auth_required, got %v", err)
	}
	if _, err := scraper.scrapeSingleSourceCtx(context.Background(), "javbus", "BROKEN-001", true); ClassifyJavError(err) != JavErrParseChanged {
		t.Fatalf("expected parse_changed, got %v", err)
	}
}

func TestJavCommitPreviewApplyUndoLockIdempotencyAndZeroSourceWrite(t *testing.T) {
	db, dbPath := openTestJavDB(t)
	mediaDir := t.TempDir()
	videoPath := filepath.Join(mediaDir, "[Group] ssis001-C.1080p.mkv")
	if err := os.WriteFile(videoPath, []byte("dummy-video-bytes"), 0o644); err != nil {
		t.Fatalf("write dummy video: %v", err)
	}

	coverBytes := makeTestJPEGBytes(t, 800, 538)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cover.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(coverBytes)
		case "/SSIS-001":
			_, _ = w.Write([]byte(`
				<html><body>
				<h3>SSIS-001 完整作品标题</h3>
				<p><span class="header">識別碼:</span> <span>SSIS-001</span></p>
				<p><span class="header">發行日期:</span> 2024-06-15</p>
				<p><span class="header">長度:</span> 120分鐘</p>
				<p><span class="header">導演:</span> <a href="/d/1">导演甲</a></p>
				<p><span class="header">製作商:</span> <a href="/s/1">S1</a></p>
				<p><span class="header">發行商:</span> <a href="/l/1">S1Label</a></p>
				<p><span class="header">系列:</span> <a href="/ser/1">经典系列</a></p>
				<a class="bigImage" href="/cover.jpg"><img src="/cover.jpg"></a>
				<a class="avatar-box" href="/star/1"><img src="/cover.jpg"><span>三上测试</span></a>
				<span class="genre"><label><a href="/g/1">剧情</a></label></span>
				</body></html>`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfg := &config.Config{}
	cfg.App.DataDir = t.TempDir()
	cfg.Cache.CacheDir = t.TempDir()
	cfg.AdultScraper.Enabled = true
	cfg.AdultScraper.EnableJavBus = true
	cfg.AdultScraper.JavBusURL = srv.URL
	cfg.AdultScraper.MinRequestInterval = 1
	cfg.AdultScraper.MaxRequestInterval = 2
	cfg.AdultScraper.WriteSidecarFiles = false

	logger := zap.NewNop().Sugar()
	repos := repository.NewRepositories(db)
	nfoSvc := NewNFOService(logger)
	scraper := NewAdultScraperService(cfg, repos.Media, logger)
	scraper.SetNFOService(nfoSvc)
	scraper.SetPersonRepos(repos.Person, repos.MediaPerson)
	assets := NewJavAssetService(db, cfg, scraper, nfoSvc, logger)
	commit := NewJavCommitService(db, cfg, scraper, assets, nfoSvc, logger)

	lib := &model.Library{
		ID:                "lib-jav-1",
		Name:              "番号库",
		Path:              mediaDir,
		Type:              "movie",
		ContentMode:       "jav",
		IsPrivate:         true,
		AllowAdultContent: true,
		AdultOnlineScrape: true,
	}
	if err := db.Create(lib).Error; err != nil {
		t.Fatalf("create library: %v", err)
	}
	media := &model.Media{
		ID:           "media-1",
		LibraryID:    lib.ID,
		Title:        "[Group] ssis001-C.1080p",
		FilePath:     videoPath,
		MediaType:    "movie",
		Overview:     "手工锁定简介",
		LockedFields: `["overview"]`,
	}
	if err := db.Create(media).Error; err != nil {
		t.Fatalf("create media: %v", err)
	}
	// 预先挂一个非演员角色（writer），验证提交后不被误删
	writer := &model.Person{ID: "person-writer", Name: "手工编剧"}
	if err := db.Create(writer).Error; err != nil {
		t.Fatalf("create writer: %v", err)
	}
	if err := db.Create(&model.MediaPerson{MediaID: media.ID, PersonID: writer.ID, Role: "writer"}).Error; err != nil {
		t.Fatalf("create writer rel: %v", err)
	}

	// 1. 预览不改数据库
	preview, err := commit.Preview(context.Background(), JavPreviewRequest{
		AdminID: "admin-1",
		MediaID: media.ID,
		Mode:    "fill-missing",
	})
	if err != nil || preview.Candidate == nil || preview.Candidate.Code != "SSIS-001" {
		t.Fatalf("preview failed: %+v err=%v", preview, err)
	}

	// 2. 确认提交（携带幂等键并同步等待图片任务）
	applyRes, err := commit.Apply(context.Background(), JavApplyRequest{
		AdminID:          "admin-1",
		MediaID:          media.ID,
		PreviewID:        preview.PreviewID,
		ExpectedRevision: preview.BaseRevision,
		Mode:             "fill-missing",
		IdempotencyKey:   "idem-1",
		SyncAssets:       true,
	})
	if err != nil {
		t.Fatalf("apply failed: %v", err)
	}

	// 3. 相同幂等键重放只产生一次变更
	replayRes, err := commit.Apply(context.Background(), JavApplyRequest{
		AdminID:          "admin-1",
		MediaID:          media.ID,
		PreviewID:        preview.PreviewID,
		ExpectedRevision: preview.BaseRevision,
		Mode:             "fill-missing",
		IdempotencyKey:   "idem-1",
	})
	if err != nil || !replayRes.Idempotent || replayRes.ChangeID != applyRes.ChangeID {
		t.Fatalf("idempotency replay mismatch: %+v vs %+v err=%v", replayRes, applyRes, err)
	}

	// 4. 过期版本提交返回 409 冲突
	if _, err := commit.Apply(context.Background(), JavApplyRequest{
		AdminID:          "admin-1",
		MediaID:          media.ID,
		ExpectedRevision: 99,
		Meta:             preview.Candidate,
	}); !errors.Is(err, ErrJavRevisionConflict) {
		t.Fatalf("expected ErrJavRevisionConflict, got %v", err)
	}

	// 5. 用全新 SQLite 连接回读验证真实持久化与字段映射
	freshDB, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("reopen db: %v", err)
	}
	var savedMedia model.Media
	if err := freshDB.First(&savedMedia, "id = ?", media.ID).Error; err != nil {
		t.Fatalf("reload media: %v", err)
	}
	if savedMedia.Num != "SSIS-001" || savedMedia.Title != "完整作品标题" {
		t.Fatalf("media fields not persisted: %+v", savedMedia)
	}
	if savedMedia.Overview != "手工锁定简介" {
		t.Fatalf("locked overview was overwritten: %q", savedMedia.Overview)
	}
	if savedMedia.MPAA != "JP-18+" || savedMedia.Maker != "S1 NO.1 STYLE" || savedMedia.SortTitle != "" || savedMedia.Tagline != "" {
		t.Fatalf("field mapping pollution detected: MPAA=%q Maker=%q SortTitle=%q Tagline=%q", savedMedia.MPAA, savedMedia.Maker, savedMedia.SortTitle, savedMedia.Tagline)
	}
	if savedMedia.PosterPath == "" {
		t.Fatal("expected poster_path populated in data dir")
	}
	// 验证源目录零写入
	dirEntries, _ := os.ReadDir(mediaDir)
	if len(dirEntries) != 1 || dirEntries[0].Name() != filepath.Base(videoPath) {
		t.Fatalf("source media dir was modified! entries=%v", dirEntries)
	}
	// 验证人物关联保留了 writer 且新增了 actor 和 director
	var rels []model.MediaPerson
	freshDB.Where("media_id = ?", media.ID).Find(&rels)
	roles := map[string]int{}
	for _, r := range rels {
		roles[r.Role]++
	}
	if roles["writer"] != 1 || roles["actor"] != 1 || roles["director"] != 1 {
		t.Fatalf("expected writer=1, actor=1, director=1, got %v", roles)
	}
	// 验证自动写入 NC-17 分级
	var cr model.ContentRating
	if err := freshDB.Where("media_id = ?", media.ID).First(&cr).Error; err != nil || cr.Level != "NC-17" {
		t.Fatalf("expected NC-17 rating, got %+v err=%v", cr, err)
	}

	// 6. 验证撤销完整恢复字段与人物关系
	undoRes, err := commit.Undo(context.Background(), JavUndoRequest{
		AdminID:  "admin-1",
		ChangeID: applyRes.ChangeID,
	})
	if err != nil || undoRes.Status != "reverted" {
		t.Fatalf("undo failed: %+v err=%v", undoRes, err)
	}
	var reverted model.Media
	freshDB.First(&reverted, "id = ?", media.ID)
	if reverted.Title != "[Group] ssis001-C.1080p" || reverted.Num != "" {
		t.Fatalf("undo did not restore fields: %+v", reverted)
	}
	var revertedRels []model.MediaPerson
	freshDB.Where("media_id = ?", media.ID).Find(&revertedRels)
	if len(revertedRels) != 1 || revertedRels[0].Role != "writer" {
		t.Fatalf("undo did not restore people relations: %+v", revertedRels)
	}
}

func TestJavRoutingRequiresExplicitLibraryMode(t *testing.T) {
	db, _ := openTestJavDB(t)
	for _, mode := range []string{"standard", "jav"} {
		lib := model.Library{ID: mode, Name: mode, Path: t.TempDir(), Type: "movie", ContentMode: mode, AllowAdultContent: true}
		if err := db.Create(&lib).Error; err != nil {
			t.Fatal(err)
		}
		media := model.Media{ID: mode, LibraryID: lib.ID, FilePath: filepath.Join(lib.Path, "ABC-123.mp4"), Num: "ABC-123", Maker: "Studio", MediaType: "movie"}
		if err := db.Create(&media).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Model(&model.Library{}).Where("id = ?", "jav").Update("adult_online_scrape", false).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	logger := zap.NewNop().Sugar()
	cfg := &config.Config{}
	cfg.AdultScraper.Enabled = true
	commit := NewJavCommitService(db, cfg, nil, nil, NewNFOService(logger), logger)
	queue := NewJavQueueService(db, cfg, nil, commit, nil, logger)
	defer queue.Stop()
	if _, err := commit.Preview(ctx, JavPreviewRequest{MediaID: "standard", ParseOnly: true}); !errors.Is(err, ErrJavInvalidTarget) {
		t.Fatalf("standard media entered code preview: %v", err)
	}
	if _, err := queue.StartBatch(ctx, JavBatchStartRequest{LibraryID: "standard", DryRun: true}); err == nil {
		t.Fatal("ordinary library entered code queue")
	}
	files, count, err := queue.ListWorkFiles("", "", "", "", 1, 20)
	if err != nil || count != 1 || len(files) != 1 || files[0].MediaID != "jav" {
		t.Fatalf("unexpected workspace files: %v %d %v", files, count, err)
	}
	overview, err := queue.GetLibraryOverview("")
	if err != nil || overview.TotalFiles != 1 {
		t.Fatalf("ordinary file counted in workspace: %v %v", overview, err)
	}
	preview, err := commit.Preview(ctx, JavPreviewRequest{MediaID: "jav", Code: "ABC-123", BypassCache: true})
	if err != nil || preview.ErrorCode != JavErrDisabled || preview.Candidate != nil || !strings.Contains(preview.ErrorMessage, "本地") {
		t.Fatalf("cache bypass ignored local-only setting: %+v %v", preview, err)
	}
	if _, err := queue.StartBatch(ctx, JavBatchStartRequest{LibraryID: "jav"}); err == nil {
		t.Fatal("offline library accepted a network job")
	}
}

func TestJavActorPhotosAreBoundToIndividualCredits(t *testing.T) {
	db, _ := openTestJavDB(t)
	ctx := context.Background()
	cfg := &config.Config{}
	cfg.App.DataDir = t.TempDir()
	cfg.AdultScraper.Enabled = true
	lib := model.Library{ID: "codes", Name: "codes", Type: "movie", Path: t.TempDir(), ContentMode: "jav", AllowAdultContent: true, AdultOnlineScrape: true}
	media := model.Media{ID: "media", LibraryID: lib.ID, FilePath: filepath.Join(lib.Path, "ABC-001.mp4"), MediaType: "movie"}
	work := model.JavWork{ID: "work", LibraryID: lib.ID, CanonicalCode: "ABC-001", Revision: 1}
	link := model.JavWorkFile{WorkID: work.ID, MediaID: media.ID, LibraryID: lib.ID}
	for _, record := range []any{&lib, &media, &work, &link} {
		if err := db.Create(record).Error; err != nil {
			t.Fatal(err)
		}
	}

	// The NFO already supplied the cast before the online fill-missing pass.
	meta := &AdultMetadata{Actresses: []string{"A", "B", "C", "D"}}
	ids, err := syncJavPeopleDiffTx(db, media.ID, meta, true)
	if err != nil {
		t.Fatal(err)
	}
	portrait := makeTestJPEGBytes(t, 160, 240)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/a.jpg" {
			t.Errorf("unexpected photo request: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(portrait)
	}))
	defer srv.Close()
	meta.Cover = srv.URL + "/cover.jpg"
	meta.ActorPhotos = map[string]string{
		"A": srv.URL + "/a.jpg",
		"B": srv.URL + "/shared.jpg",
		"C": srv.URL + "/shared.jpg",
		"D": meta.Cover,
	}
	bindings, err := syncJavPeopleDiffTx(db, media.ID, meta, true)
	if err != nil {
		t.Fatal(err)
	}
	enqueueJavAssetTasksTx(db, &work, &media, meta, bindings, cfg)
	var photos []model.JavAssetTask
	if err := db.Where("asset_type = ?", "actor_photo").Find(&photos).Error; err != nil || len(photos) != 1 || photos[0].PersonID != ids["A"] {
		t.Fatalf("wrong photo bindings: %v %v", photos, err)
	}
	assets := NewJavAssetService(db, cfg, nil, nil, zap.NewNop().Sugar())
	if err := assets.executeAssetTask(ctx, &photos[0]); err != nil {
		t.Fatal(err)
	}
	path, err := assets.ResolveIdolAvatar(ctx, ids["A"], []string{lib.ID})
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, portrait) {
		t.Fatalf("wrong actor image: %v", err)
	}
	for _, name := range []string{"B", "C", "D"} {
		if _, err := assets.ResolveIdolAvatar(ctx, ids[name], []string{lib.ID}); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("shared or cover photo accepted for %s: %v", name, err)
		}
	}
	if _, err := assets.ResolveIdolAvatar(ctx, ids["A"], []string{}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cached image bypassed empty allowlist: %v", err)
	}
	if err := db.Model(&link).Update("ignored", true).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := assets.ResolveIdolAvatar(ctx, ids["A"], nil); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ignored credit still serves the portrait: %v", err)
	}
}
