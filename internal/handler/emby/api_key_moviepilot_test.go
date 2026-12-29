package emby

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/gorilla/websocket"
	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"github.com/nowen-video/nowen-video/internal/service"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

type spyLibraryScanner struct {
	mu      sync.Mutex
	scanned []string
}

func (s *spyLibraryScanner) Scan(id string) error {
	s.mu.Lock()
	s.scanned = append(s.scanned, id)
	s.mu.Unlock()
	return nil
}

func (s *spyLibraryScanner) reset() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]string(nil), s.scanned...)
	s.scanned = nil
	return out
}

type moviePilotTestEnv struct {
	r        *gin.Engine
	h        *Handler
	db       *gorm.DB
	repos    *repository.Repositories
	scanner  *spyLibraryScanner
	admin    *model.User
	limited  *model.User
	movieLib *model.Library
	tvLib    *model.Library
	movie    *model.Media
	series   *model.Series
}

func newMoviePilotTestEnv(t *testing.T) *moviePilotTestEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	if err := model.AutoMigrateLite(db, false); err != nil {
		t.Fatal(err)
	}

	admin := &model.User{ID: "mp-admin", Username: "admin", Password: "unused", Role: "admin"}
	limited := &model.User{ID: "mp-limited", Username: "viewer", Password: "unused", Role: "user"}
	movieLib := &model.Library{ID: "mp-lib-movies", Name: "电影", Path: "/media/movies", Type: "movie"}
	tvLib := &model.Library{ID: "mp-lib-tv", Name: "剧集", Path: "/media/tv", Type: "tvshow"}
	movie := &model.Media{
		ID:        "mp-movie-1",
		LibraryID: movieLib.ID,
		Title:     "搏击俱乐部",
		OrigTitle: "Fight Club",
		FilePath:  "/media/movies/Fight Club (1999)/Fight Club.mkv",
		MediaType: "movie",
		Year:      1999,
		TMDbID:    550,
		IMDbID:    "tt0137523",
	}
	series := &model.Series{
		ID:         "mp-series-1",
		LibraryID:  tvLib.ID,
		Title:      "绝命毒师",
		OrigTitle:  "Breaking Bad",
		FolderPath: "/media/tv/Breaking Bad",
		Year:       2008,
		TMDbID:     1396,
		IMDbID:     "tt0903747",
	}
	limitedPerm := &model.UserPermission{
		UserID:           limited.ID,
		AllowedLibraries: movieLib.ID,
	}

	for _, item := range []any{admin, limited, movieLib, tvLib, movie, series, limitedPerm} {
		if err := db.Create(item).Error; err != nil {
			t.Fatalf("seed fixture: %v", err)
		}
	}

	cfg := &config.Config{}
	cfg.Secrets.JWTSecret = "moviepilot-test-secret"
	cfg.Emby.EnableCompat = true
	cfg.Emby.EnableWebSocket = true
	cfg.Emby.ServerName = "Nowen-MP"

	repos := repository.NewRepositories(db)
	logger := zap.NewNop().Sugar()
	auth := service.NewAuthService(repos.User, repos.InviteCode, repos.LoginLog, repos.AuditLog, cfg, logger)
	h := NewHandler(cfg, logger, auth, nil, repos)
	scanner := &spyLibraryScanner{}
	h.SetLibraryService(scanner)
	h.WarmupAllFromDB()

	r := gin.New()
	RegisterRoutes(r, h, cfg.Secrets.JWTSecret)
	r.NoRoute(func(c *gin.Context) { c.Data(200, "text/html", []byte("SPA fallback")) })

	return &moviePilotTestEnv{
		r:        r,
		h:        h,
		db:       db,
		repos:    repos,
		scanner:  scanner,
		admin:    admin,
		limited:  limited,
		movieLib: movieLib,
		tvLib:    tvLib,
		movie:    movie,
		series:   series,
	}
}

func (e *moviePilotTestEnv) createAPIKey(t *testing.T, name, userID string, expiresAt *time.Time) (string, *model.EmbyAPIKey) {
	t.Helper()
	rawKey, keyHash, keyPrefix, err := model.GenerateEmbyAPIKey()
	if err != nil {
		t.Fatal(err)
	}
	rec := &model.EmbyAPIKey{
		Name:      name,
		AppName:   name,
		KeyHash:   keyHash,
		KeyPrefix: keyPrefix,
		UserID:    userID,
		CreatedBy: e.admin.ID,
		ExpiresAt: expiresAt,
	}
	if err := e.repos.EmbyAPIKey.Create(rec); err != nil {
		t.Fatal(err)
	}
	return rawKey, rec
}

func TestEmbyStaticAPIKeyMoviePilotWorkflow(t *testing.T) {
	env := newMoviePilotTestEnv(t)
	rawKey, rec := env.createAPIKey(t, "MoviePilot", env.admin.ID, nil)

	if len(rawKey) != 32 {
		t.Fatalf("expected 32-char hex Emby API key, got len=%d (%q)", len(rawKey), rawKey)
	}

	// 1. 支持 MoviePilot / Emby 各类凭证传递方式访问 /emby/System/Info
	authCases := []struct {
		name   string
		target string
		header map[string]string
	}{
		{"query_api_key", "/emby/System/Info?api_key=" + rawKey, nil},
		{"query_ApiKey", "/emby/System/Info?ApiKey=" + rawKey, nil},
		{"header_X-Emby-Token", "/emby/System/Info", map[string]string{"X-Emby-Token": rawKey}},
		{"header_X-MediaBrowser-Token", "/emby/System/Info", map[string]string{"X-MediaBrowser-Token": rawKey}},
		{"header_X-Emby-ApiKey", "/emby/System/Info", map[string]string{"X-Emby-ApiKey": rawKey}},
		{"header_MediaBrowser_Token", "/emby/System/Info", map[string]string{"Authorization": `MediaBrowser Client="MoviePilot", Token="` + rawKey + `"`}},
	}
	for _, tc := range authCases {
		req := httptest.NewRequest(http.MethodGet, tc.target, nil)
		for k, v := range tc.header {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		env.r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d body=%s", tc.name, w.Code, w.Body.String())
		}
		var info SystemInfo
		if err := json.Unmarshal(w.Body.Bytes(), &info); err != nil || info.ServerName != "Nowen-MP" {
			t.Fatalf("%s: unexpected system info: %s", tc.name, w.Body.String())
		}
	}

	// 验证活跃记录被写入
	updatedRec, err := env.repos.EmbyAPIKey.FindByID(rec.ID)
	if err != nil || updatedRec.LastUsedAt == nil {
		t.Fatalf("expected LastUsedAt to be updated after static key auth, got %+v err=%v", updatedRec, err)
	}

	// 2. GET /emby/Users 与 /emby/Users/Query（含小写路径）获取管理员 Emby UserId
	var adminEmbyID string
	for _, path := range []string{"/emby/Users?api_key=" + rawKey, "/emby/users/query?api_key=" + rawKey} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		w := httptest.NewRecorder()
		env.r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("%s returned %d: %s", path, w.Code, w.Body.String())
		}
		if strings.Contains(path, "query") {
			var qr QueryResult[EmbyUser]
			if err := json.Unmarshal(w.Body.Bytes(), &qr); err != nil || qr.TotalRecordCount < 2 {
				t.Fatalf("Users/Query unexpected payload: %s", w.Body.String())
			}
		} else {
			var users []EmbyUser
			if err := json.Unmarshal(w.Body.Bytes(), &users); err != nil {
				t.Fatalf("Users decode: %v", err)
			}
			for _, u := range users {
				if u.Policy.IsAdministrator {
					adminEmbyID = u.Id
				}
			}
		}
	}
	if adminEmbyID == "" {
		t.Fatal("failed to locate administrator user via /emby/Users")
	}

	// 3. GET /emby/Library/VirtualFolders 同时返回 Locations 与 LibraryOptions.PathInfos
	w := httptest.NewRecorder()
	env.r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/emby/Library/VirtualFolders?api_key="+rawKey, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("VirtualFolders status=%d body=%s", w.Code, w.Body.String())
	}
	var vfolders []struct {
		Name           string   `json:"Name"`
		ItemId         string   `json:"ItemId"`
		Locations      []string `json:"Locations"`
		LibraryOptions struct {
			PathInfos []struct {
				Path string `json:"Path"`
			} `json:"PathInfos"`
		} `json:"LibraryOptions"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &vfolders); err != nil || len(vfolders) != 2 {
		t.Fatalf("unexpected VirtualFolders: %s", w.Body.String())
	}
	for _, vf := range vfolders {
		if len(vf.Locations) == 0 || len(vf.LibraryOptions.PathInfos) == 0 || vf.LibraryOptions.PathInfos[0].Path != vf.Locations[0] {
			t.Fatalf("VirtualFolder missing PathInfos alignment: %+v", vf)
		}
	}

	// 4. 按 AnyProviderIdEquals 查询电影与剧集（MoviePilot 媒体存在性检查核心路径）
	w = httptest.NewRecorder()
	env.r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/emby/Users/"+adminEmbyID+"/Items?Recursive=true&IncludeItemTypes=Movie&AnyProviderIdEquals=tmdb.550&api_key="+rawKey, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("AnyProviderIdEquals movie status=%d body=%s", w.Code, w.Body.String())
	}
	var movieRes QueryResult[BaseItemDto]
	if err := json.Unmarshal(w.Body.Bytes(), &movieRes); err != nil || len(movieRes.Items) != 1 || movieRes.Items[0].Name != "搏击俱乐部" {
		t.Fatalf("expected Fight Club by tmdb.550, got: %s", w.Body.String())
	}

	w = httptest.NewRecorder()
	env.r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/emby/Items?Recursive=true&IncludeItemTypes=Series&AnyProviderIdEquals=imdb.tt0903747&api_key="+rawKey, nil))
	var seriesRes QueryResult[BaseItemDto]
	if err := json.Unmarshal(w.Body.Bytes(), &seriesRes); err != nil || len(seriesRes.Items) != 1 || seriesRes.Items[0].Name != "绝命毒师" {
		t.Fatalf("expected Breaking Bad by imdb.tt0903747, got: %s", w.Body.String())
	}

	w = httptest.NewRecorder()
	env.r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/emby/Items?Recursive=true&AnyProviderIdEquals=tmdb.999999&api_key="+rawKey, nil))
	var emptyRes QueryResult[BaseItemDto]
	if err := json.Unmarshal(w.Body.Bytes(), &emptyRes); err != nil || len(emptyRes.Items) != 0 {
		t.Fatalf("expected 0 items for unmatched provider id, got: %s", w.Body.String())
	}

	// 5. POST /emby/Library/Refresh（大小写不敏感）触发全库刷新
	w = httptest.NewRecorder()
	env.r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/emby/library/refresh?api_key="+rawKey, nil))
	if w.Code != http.StatusNoContent {
		t.Fatalf("Library/Refresh expected 204, got %d body=%s", w.Code, w.Body.String())
	}
	if scanned := env.scanner.reset(); len(scanned) != 2 {
		t.Fatalf("Library/Refresh expected 2 libraries scanned, got %v", scanned)
	}

	// 6. POST /emby/Items/{id}/Refresh 触发目标条目所属库刷新
	movieEmbyID := env.h.idMap.ToEmbyID(env.movie.ID)
	w = httptest.NewRecorder()
	env.r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/emby/Items/"+movieEmbyID+"/Refresh?Recursive=true&api_key="+rawKey, nil))
	if w.Code != http.StatusNoContent {
		t.Fatalf("Items/:id/Refresh expected 204, got %d body=%s", w.Code, w.Body.String())
	}
	if scanned := env.scanner.reset(); len(scanned) != 1 || scanned[0] != env.movieLib.ID {
		t.Fatalf("Items/:id/Refresh expected [%s], got %v", env.movieLib.ID, scanned)
	}

	// 7. POST /emby/Library/Media/Updated 按路径匹配精准刷新对应库
	updReq := httptest.NewRequest(http.MethodPost, "/emby/Library/Media/Updated?api_key="+rawKey,
		strings.NewReader(`{"Updates":[{"Path":"/media/tv/Breaking Bad/Season 01/S01E01.mkv","UpdateType":"Created"}]}`))
	updReq.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	env.r.ServeHTTP(w, updReq)
	if w.Code != http.StatusNoContent {
		t.Fatalf("Library/Media/Updated expected 204, got %d body=%s", w.Code, w.Body.String())
	}
	if scanned := env.scanner.reset(); len(scanned) != 1 || scanned[0] != env.tvLib.ID {
		t.Fatalf("Library/Media/Updated expected [%s], got %v", env.tvLib.ID, scanned)
	}
}

func TestEmbyStaticAPIKeySecurityBoundariesAndWebSocket(t *testing.T) {
	env := newMoviePilotTestEnv(t)

	// 1. 受限普通用户 API Key：受分库权限约束，且不可触发媒体库刷新（403）
	limitedKey, _ := env.createAPIKey(t, "ReadOnlyBot", env.limited.ID, nil)
	w := httptest.NewRecorder()
	env.r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/emby/Library/VirtualFolders?api_key="+limitedKey, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("limited key VirtualFolders status=%d", w.Code)
	}
	if strings.Contains(w.Body.String(), "剧集") || !strings.Contains(w.Body.String(), "电影") {
		t.Fatalf("limited key must only see allowed library, got: %s", w.Body.String())
	}
	for _, path := range []string{"/emby/Library/Refresh", "/emby/Library/Media/Updated", "/emby/Items/" + env.h.idMap.ToEmbyID(env.movieLib.ID) + "/Refresh"} {
		w = httptest.NewRecorder()
		env.r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path+"?api_key="+limitedKey, nil))
		if w.Code != http.StatusForbidden {
			t.Fatalf("limited key %s expected 403, got %d", path, w.Code)
		}
	}

	// 2. 过期密钥立即失效
	past := time.Now().Add(-time.Minute)
	expiredKey, _ := env.createAPIKey(t, "ExpiredBot", env.admin.ID, &past)
	w = httptest.NewRecorder()
	env.r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/emby/System/Info?api_key="+expiredKey, nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expired key expected 401, got %d", w.Code)
	}

	// 3. 吊销密钥立即失效
	revokeKey, revokeRec := env.createAPIKey(t, "TempBot", env.admin.ID, nil)
	if err := env.repos.EmbyAPIKey.Revoke(revokeRec.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	env.r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/emby/System/Info?api_key="+revokeKey, nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("revoked key expected 401, got %d", w.Code)
	}

	// 4. 绑定用户被禁用或转为儿童账号后，密钥立即失效
	if err := env.db.Model(&model.User{}).Where("id = ?", env.limited.ID).Update("disabled", true).Error; err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	env.r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/emby/System/Info?api_key="+limitedKey, nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("disabled user's key expected 401, got %d", w.Code)
	}

	// A key that was valid as an ordinary user must lose access when switched to child mode.
	if err := env.db.Model(&model.User{}).Where("id = ?", env.limited.ID).Updates(map[string]any{"disabled": false, "child_mode": true}).Error; err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	env.r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/emby/System/Info?api_key="+limitedKey, nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("child mode user's key expected 401, got %d", w.Code)
	}

	// 5. WebSocket 支持有效静态 API Key 连接并拒绝已吊销 Key
	wsKey, _ := env.createAPIKey(t, "WSBot", env.admin.ID, nil)
	srv := httptest.NewServer(env.r)
	defer srv.Close()

	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")
	conn, _, err := websocket.DefaultDialer.Dial(wsBase+"/emby/socket?api_key="+url.QueryEscape(wsKey), nil)
	if err != nil {
		t.Fatalf("websocket with static API key failed: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var msg map[string]any
	if err := conn.ReadJSON(&msg); err != nil || msg["MessageType"] != "ForceKeepAlive" {
		t.Fatalf("expected ForceKeepAlive over static key WS, got msg=%v err=%v", msg, err)
	}

	_, resp, err := websocket.DefaultDialer.Dial(wsBase+"/emby/socket?api_key="+url.QueryEscape(revokeKey), nil)
	if err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked key WS expected 401, got err=%v resp=%v", err, resp)
	}
}
