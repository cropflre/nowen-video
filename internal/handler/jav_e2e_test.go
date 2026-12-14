package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/middleware"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"github.com/nowen-video/nowen-video/internal/service"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func makeHandlerTestJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 600, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 600; x++ {
			img.Set(x, y, color.RGBA{R: 50, G: 140, B: 220, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

func TestJavPermissionsIsolationSixRolesAndWorkCatalog(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dbPath := filepath.Join(t.TempDir(), "jav_perm.db") + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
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

	coverBytes := makeHandlerTestJPEG(t)
	mockOrigin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cover.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(coverBytes)
		case "/MIDV-123":
			_, _ = w.Write([]byte(`
				<html><body>
				<h3>MIDV-123 隔离验证作品</h3>
				<p><span class="header">識別碼:</span> <span>MIDV-123</span></p>
				<p><span class="header">發行日期:</span> 2025-01-10</p>
				<p><span class="header">長度:</span> 110分鐘</p>
				<p><span class="header">製作商:</span> <a href="/s/1">MOODYZ</a></p>
				<p><span class="header">系列:</span> <a href="/ser/1">隔离测试系列</a></p>
				<a class="bigImage" href="/cover.jpg"><img src="/cover.jpg"></a>
				<a class="avatar-box" href="/star/1"><img src="/cover.jpg"><span>演员隔离测试</span></a>
				<span class="genre"><label><a href="/g/1">单体作品</a></label></span>
				</body></html>`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockOrigin.Close()

	cfg := &config.Config{}
	cfg.App.DataDir = t.TempDir()
	cfg.Cache.CacheDir = t.TempDir()
	cfg.Secrets.JWTSecret = childTestSecret
	cfg.AdultScraper.Enabled = true
	cfg.AdultScraper.EnableJavBus = true
	cfg.AdultScraper.JavBusURL = mockOrigin.URL
	cfg.AdultScraper.MinRequestInterval = 1
	cfg.AdultScraper.MaxRequestInterval = 2

	logger := zap.NewNop().Sugar()
	repos := repository.NewRepositories(db)
	svcs := service.NewLiteServices(repos, cfg, logger)
	defer svcs.JavQueue.Stop()
	handlers := NewLiteHandlers(svcs, repos, cfg, logger)

	// 创建 5 个身份：管理员、显式授权用户、普通未授权用户、受限用户、儿童用户（加第 6 类匿名用户）
	users := []model.User{
		{ID: "u-admin", Username: "admin", Password: "x", Role: "admin"},
		{ID: "u-granted", Username: "granted", Password: "x", Role: "user"},
		{ID: "u-normal", Username: "normal", Password: "x", Role: "user"},
		{ID: "u-restricted", Username: "restricted", Password: "x", Role: "user"},
		{ID: "u-child", Username: "child", Password: "x", Role: "user", ChildMode: true},
	}
	for i := range users {
		if err := db.Create(&users[i]).Error; err != nil {
			t.Fatalf("create user %s: %v", users[i].ID, err)
		}
	}

	pubDir := t.TempDir()
	javDir := t.TempDir()
	pubLib := &model.Library{ID: "lib-public", Name: "公开电影库", Path: pubDir, Type: "movie", ContentMode: "standard", IsPrivate: false}
	javLib := &model.Library{ID: "lib-jav", Name: "私密番号库", Path: javDir, Type: "movie", ContentMode: "jav", IsPrivate: true, AllowAdultContent: true, AdultOnlineScrape: true}
	_ = db.Create(pubLib).Error
	_ = db.Create(javLib).Error

	// 权限分配：
	// u-granted: 显式授权 lib-public + lib-jav
	// u-normal: 无 AllowedLibraries（默认“全部非私密库”，绝对不能看到私密番号库！）
	// u-restricted: 仅授权 lib-public
	// u-child: 即使误含 lib-jav，儿童硬隔离也必须彻底排除！
	_ = db.Create(&model.UserPermission{UserID: "u-granted", AllowedLibraries: "lib-public,lib-jav", MaxRatingLevel: "NC-17"}).Error
	_ = db.Create(&model.UserPermission{UserID: "u-restricted", AllowedLibraries: "lib-public", MaxRatingLevel: "R"}).Error
	_ = db.Create(&model.UserPermission{UserID: "u-child", AllowedLibraries: "lib-public,lib-jav", MaxRatingLevel: "PG-13"}).Error

	// 在私密库中放入多版本（2160p + 1080p）和公开库中放普通电影
	v1Path := filepath.Join(javDir, "MIDV-123.2160p.mp4")
	v2Path := filepath.Join(javDir, "MIDV-123.1080p.mkv")
	pubPath := filepath.Join(pubDir, "Avatar.2009.1080p.BluRay.x265.mkv")
	_ = os.WriteFile(v1Path, []byte("v1"), 0o644)
	_ = os.WriteFile(v2Path, []byte("v2"), 0o644)
	_ = os.WriteFile(pubPath, []byte("pub"), 0o644)

	m1 := &model.Media{ID: "m-jav-1", LibraryID: javLib.ID, Title: "MIDV-123.2160p", FilePath: v1Path, MediaType: "movie"}
	m2 := &model.Media{ID: "m-jav-2", LibraryID: javLib.ID, Title: "MIDV-123.1080p", FilePath: v2Path, MediaType: "movie"}
	mPub := &model.Media{ID: "m-pub-1", LibraryID: pubLib.ID, Title: "Avatar", FilePath: pubPath, MediaType: "movie"}
	_ = db.Create(m1).Error
	_ = db.Create(m2).Error
	_ = db.Create(mPub).Error
	_ = db.Create(&model.ContentRating{MediaID: mPub.ID, Level: "PG"}).Error

	// 刮削 m1 & m2 -> 同作品不同版本
	job, err := svcs.JavQueue.StartBatch(context.Background(), service.JavBatchStartRequest{
		LibraryID: javLib.ID,
		Mode:      "fill-missing",
		CreatedBy: "u-admin",
	})
	if err != nil {
		t.Fatalf("start batch: %v", err)
	}
	// 等待任务完成
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var cur model.JavScrapeJob
		_ = db.First(&cur, "id = ?", job.ID).Error
		if cur.Status == "completed" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	// 验证聚合：1 个 JavWork，2 个版本文件，VersionGroup 非空，StackGroup 为空
	var works []model.JavWork
	db.Where("library_id = ?", javLib.ID).Find(&works)
	if len(works) != 1 {
		t.Fatalf("expected 1 deduplicated work, got %d", len(works))
	}
	workID := works[0].ID

	var reloaded1, reloaded2 model.Media
	db.First(&reloaded1, "id = ?", m1.ID)
	db.First(&reloaded2, "id = ?", m2.ID)
	if reloaded1.VersionGroup == "" || reloaded1.VersionGroup != reloaded2.VersionGroup {
		t.Fatalf("expected shared VersionGroup for 2160p and 1080p: %q vs %q", reloaded1.VersionGroup, reloaded2.VersionGroup)
	}
	if reloaded1.StackGroup != "" || reloaded2.StackGroup != "" {
		t.Fatalf("multi-version must not be stacked as parts: %q / %q", reloaded1.StackGroup, reloaded2.StackGroup)
	}

	// 组装路由测试 6 类身份
	r := gin.New()
	jwtMW := middleware.JWTAuth(cfg.Secrets.JWTSecret)
	api := r.Group("/api")
	api.Use(jwtMW, ChildAccessGate(db))
	api.GET("/libraries", handlers.Library.List)
	api.GET("/media/:id", handlers.Media.Detail)
	api.GET("/media/recent/mixed", handlers.Media.RecentMixed)
	api.GET("/jav/works", handlers.Jav.ListWorks)
	api.GET("/jav/works/:id", handlers.Jav.GetWorkDetail)
	api.GET("/jav/facets", handlers.Jav.GetFacets)
	api.GET("/jav/assets/:workId/:kind", handlers.Jav.ServeWorkAsset)

	adminGroup := r.Group("/api/admin/adult-scraper")
	adminGroup.Use(jwtMW, middleware.AdminOnly())
	adminGroup.GET("/config", handlers.Jav.GetConfig)

	tokenFor := func(u model.User) string {
		return childToken(t, &u)
	}
	doReq := func(tok, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	adminTok := tokenFor(users[0])
	grantedTok := tokenFor(users[1])
	normalTok := tokenFor(users[2])
	restrictedTok := tokenFor(users[3])
	childTok := tokenFor(users[4])

	// The default web home is scoped before pagination. An explicit all-media
	// view must never expand the existing account permissions.
	for _, tc := range []struct {
		name, token, query string
		includeJav         bool
	}{
		{"admin home", adminTok, "?catalog=home", false},
		{"granted home", grantedTok, "?catalog=home", false},
		{"granted all", grantedTok, "", true},
		{"ordinary all", normalTok, "", false},
		{"restricted home", restrictedTok, "?catalog=home", false},
		{"child all", childTok, "", false},
	} {
		w := doReq(tc.token, "/api/media/recent/mixed"+tc.query)
		if w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte(mPub.ID)) ||
			bytes.Contains(w.Body.Bytes(), []byte(javLib.ID)) != tc.includeJav {
			t.Fatalf("%s: %d %s", tc.name, w.Code, w.Body.String())
		}
	}
	if ids, err := discoveryLibraryIDs(db, []string{javLib.ID}, ""); err != nil || len(ids) != 1 || ids[0] != javLib.ID {
		t.Fatalf("single-mode home lost its only library: %v %v", ids, err)
	}
	if ids, err := discoveryLibraryIDs(db, []string{}, ""); err != nil || ids == nil || len(ids) != 0 {
		t.Fatalf("empty allowlist widened: %v %v", ids, err)
	}

	for _, item := range []*model.Media{m1, mPub} {
		ids, err := discoveryLibraryIDs(db, nil, item.ID)
		if err != nil || len(ids) != 1 || ids[0] != item.LibraryID {
			t.Fatalf("recommendation scope for %s: %v %v", item.ID, ids, err)
		}
	}
	movies, err := repos.MovieCollection.ListMoviesWithoutCollection()
	if err != nil || len(movies) != 1 || movies[0].ID != mPub.ID {
		t.Fatalf("unexpected movie collection candidates: %d %v", len(movies), err)
	}

	// 1) 匿名访问全部 401
	if code := doReq("", "/api/jav/works").Code; code != http.StatusUnauthorized {
		t.Fatalf("anonymous /api/jav/works expected 401, got %d", code)
	}
	if code := doReq("", fmt.Sprintf("/api/jav/assets/%s/poster", workID)).Code; code != http.StatusUnauthorized {
		t.Fatalf("anonymous asset expected 401, got %d", code)
	}

	// 2) 管理员与显式授权用户可见作品与封面，但授权用户不可进管理端点
	if w := doReq(adminTok, "/api/jav/works?q=MIDV123"); w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte("MIDV-123")) {
		t.Fatalf("admin should see work via hyphenless query: %d %s", w.Code, w.Body.String())
	}
	if w := doReq(grantedTok, "/api/jav/works"); w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte("MIDV-123")) {
		t.Fatalf("granted user should see work: %d %s", w.Code, w.Body.String())
	}
	if w := doReq(grantedTok, fmt.Sprintf("/api/jav/assets/%s/poster", workID)); w.Code != http.StatusOK {
		t.Fatalf("granted user should access work poster: %d", w.Code)
	}
	if w := doReq(grantedTok, "/api/admin/adult-scraper/config"); w.Code != http.StatusForbidden {
		t.Fatalf("non-admin must be forbidden from admin config: %d", w.Code)
	}

	// 3) 普通未授权用户（AllowedLibraries==""）与受限用户：绝不能看到私密番号库、作品、聚合计数或封面
	for name, tok := range map[string]string{"normal": normalTok, "restricted": restrictedTok} {
		if w := doReq(tok, "/api/libraries"); bytes.Contains(w.Body.Bytes(), []byte(javLib.ID)) {
			t.Fatalf("%s user leaked private jav library in /api/libraries: %s", name, w.Body.String())
		}
		if w := doReq(tok, "/api/jav/works"); bytes.Contains(w.Body.Bytes(), []byte("MIDV-123")) {
			t.Fatalf("%s user leaked jav work: %s", name, w.Body.String())
		}
		if w := doReq(tok, "/api/jav/facets"); bytes.Contains(w.Body.Bytes(), []byte("MOODYZ")) || bytes.Contains(w.Body.Bytes(), []byte("演员隔离测试")) {
			t.Fatalf("%s user leaked jav facets: %s", name, w.Body.String())
		}
		if w := doReq(tok, fmt.Sprintf("/api/jav/works/%s", workID)); w.Code != http.StatusNotFound {
			t.Fatalf("%s user direct work access expected 404, got %d", name, w.Code)
		}
		if w := doReq(tok, fmt.Sprintf("/api/jav/assets/%s/poster", workID)); w.Code != http.StatusNotFound {
			t.Fatalf("%s user direct poster asset expected 404, got %d", name, w.Code)
		}
		if w := doReq(tok, fmt.Sprintf("/api/media/%s", m1.ID)); w.Code != http.StatusNotFound {
			t.Fatalf("%s user direct media access expected 404, got %d", name, w.Code)
		}
	}

	// 4) 儿童账号：即使 AllowedLibraries 误含 lib-jav，也硬拒绝一切番号库与路由
	if w := doReq(childTok, "/api/libraries"); bytes.Contains(w.Body.Bytes(), []byte(javLib.ID)) {
		t.Fatalf("child user leaked jav library even when misconfigured in allowlist: %s", w.Body.String())
	}
	if w := doReq(childTok, "/api/jav/works"); w.Code != http.StatusForbidden {
		t.Fatalf("child user /api/jav/works expected 403, got %d", w.Code)
	}
	if w := doReq(childTok, fmt.Sprintf("/api/media/%s", m1.ID)); w.Code != http.StatusNotFound {
		t.Fatalf("child user direct media expected 404, got %d", w.Code)
	}

	// 5) 撤权即时生效：撤销 u-granted 对 lib-jav 的授权后，同一 token 下一次请求立即 404
	_ = db.Model(&model.UserPermission{}).Where("user_id = ?", "u-granted").Update("allowed_libraries", "lib-public").Error
	if w := doReq(grantedTok, fmt.Sprintf("/api/jav/works/%s", workID)); w.Code != http.StatusNotFound {
		t.Fatalf("revoked user must immediately lose access (404), got %d", w.Code)
	}
	var facetsResp struct {
		Data service.JavFacetsResponse `json:"data"`
	}
	fw := doReq(grantedTok, "/api/jav/facets")
	_ = json.Unmarshal(fw.Body.Bytes(), &facetsResp)
	if facetsResp.Data.TotalWorks != 0 {
		t.Fatalf("revoked user facets must be 0, got %+v", facetsResp.Data)
	}
}
