package emby

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/golang-jwt/jwt/v5"
	"github.com/gorilla/websocket"
	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/middleware"
	"github.com/nowen-video/nowen-video/internal/model"
	playbacksession "github.com/nowen-video/nowen-video/internal/playback/session"
	"github.com/nowen-video/nowen-video/internal/repository"
	"github.com/nowen-video/nowen-video/internal/service"
	"go.uber.org/zap"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type thirdPartyTestEnv struct {
	r          *gin.Engine
	h          *Handler
	db         *gorm.DB
	repos      *repository.Repositories
	cfg        *config.Config
	auth       *service.AuthService
	token      string
	tempDir    string
	movieLibID string
	tvLibID    string
	movie1ID   string
	movie1V2ID string
	seriesID   string
	ep1ID      string
	ep2ID      string
	personID   string
	collID     string
	userID     string
}

func setupThirdPartyTestEnv(t *testing.T) *thirdPartyTestEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)

	tempDir := t.TempDir()
	posterPath := filepath.Join(tempDir, "poster.jpg")
	backdropPath := filepath.Join(tempDir, "backdrop.jpg")
	logoPath := filepath.Join(tempDir, "logo.png")
	personImgPath := filepath.Join(tempDir, "actor.jpg")
	video1Path := filepath.Join(tempDir, "Inception.2010.4K.mkv")
	video2Path := filepath.Join(tempDir, "Inception.2010.1080p.mp4")
	ep1Path := filepath.Join(tempDir, "S01E01.mkv")
	ep2Path := filepath.Join(tempDir, "S01E02.mkv")
	subPath := filepath.Join(tempDir, "Inception.2010.4K.chs.srt")

	// 写入测试图片（400x600 JPEG）
	writeTestJPEG(t, posterPath, 400, 600)
	writeTestJPEG(t, backdropPath, 800, 450)
	writeTestJPEG(t, personImgPath, 300, 300)
	if err := os.WriteFile(logoPath, []byte("fake-png-logo"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(video1Path, []byte("0123456789abcdef-video1-payload"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(video2Path, []byte("0123456789abcdef-video2-payload"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ep1Path, []byte("episode-1-bytes"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ep2Path, []byte("episode-2-bytes"), 0644); err != nil {
		t.Fatal(err)
	}
	srtContent := "\xef\xbb\xbf1\r\n00:00:01,000 --> 00:00:03,500\r\n你好，盗梦空间\r\n\r\n2\r\n00:00:04,000 --> 00:00:06,250\r\nHello World\r\n"
	if err := os.WriteFile(subPath, []byte(srtContent), 0644); err != nil {
		t.Fatal(err)
	}

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	if err := db.AutoMigrate(
		&model.User{},
		&model.Library{},
		&model.Media{},
		&model.Series{},
		&model.Person{},
		&model.MediaPerson{},
		&model.MovieCollection{},
		&model.Playlist{},
		&model.PlaylistItem{},
		&model.WatchHistory{},
		&model.Favorite{},
		&model.UserPermission{},
		&model.MediaProbeRecord{},
		&model.LoginLog{},
		&model.AuditLog{},
		&model.InviteCode{},
		&model.DeviceSession{},
	); err != nil {
		t.Fatal(err)
	}

	pwd, _ := bcrypt.GenerateFromPassword([]byte("secret123"), bcrypt.MinCost)
	env := &thirdPartyTestEnv{
		db:         db,
		tempDir:    tempDir,
		userID:     "user-alice",
		movieLibID: "lib-movies",
		tvLibID:    "lib-tv",
		movie1ID:   "media-inception-4k",
		movie1V2ID: "media-inception-1080p",
		seriesID:   "series-breaking",
		ep1ID:      "media-ep-1",
		ep2ID:      "media-ep-2",
		personID:   "person-nolan",
		collID:     "coll-sci-fi",
	}

	fixtures := []any{
		&model.User{ID: env.userID, Username: "alice", Password: string(pwd), Role: "admin"},
		&model.Library{ID: env.movieLibID, Name: "Movies", Path: tempDir, Type: "movie"},
		&model.Library{ID: env.tvLibID, Name: "TV Shows", Path: tempDir, Type: "tvshow"},
		&model.MovieCollection{ID: env.collID, Name: "Sci-Fi Classics", Overview: "Collection", PosterPath: posterPath, MediaCount: 1, Source: model.CollectionSourceManual},
		&model.Media{
			ID: env.movie1ID, LibraryID: env.movieLibID, Title: "Inception", OrigTitle: "Inception",
			Year: 2010, Rating: 8.8, Genres: "Sci-Fi,Action", Studio: "Warner Bros", MPAA: "PG-13",
			FilePath: video1Path, FileSize: 31, MediaType: "movie", VideoCodec: "hevc", AudioCodec: "dts",
			Resolution: "3840x2160", Duration: 8880, PosterPath: posterPath, BackdropPath: backdropPath,
			LogoPath: logoPath, SubtitlePaths: subPath, TMDbID: 27205, IMDbID: "tt1375666",
			VersionGroup: "vg-inception", VersionTag: "4K HDR", CollectionID: env.collID,
		},
		&model.Media{
			ID: env.movie1V2ID, LibraryID: env.movieLibID, Title: "Inception", OrigTitle: "Inception",
			Year: 2010, Rating: 8.8, Genres: "Sci-Fi,Action", Studio: "Warner Bros", MPAA: "PG-13",
			FilePath: video2Path, FileSize: 31, MediaType: "movie", VideoCodec: "h264", AudioCodec: "aac",
			Resolution: "1920x1080", Duration: 8880, PosterPath: posterPath, BackdropPath: backdropPath,
			VersionGroup: "vg-inception", VersionTag: "1080p",
		},
		&model.Series{
			ID: env.seriesID, LibraryID: env.tvLibID, Title: "Breaking Code", Year: 2024,
			Rating: 9.2, Genres: "Drama,Thriller", Studio: "AMC", FolderPath: tempDir,
			PosterPath: posterPath, BackdropPath: backdropPath, LogoPath: logoPath,
			SeasonCount: 1, EpisodeCount: 2, TMDbID: 1396,
		},
		&model.Media{
			ID: env.ep1ID, LibraryID: env.tvLibID, SeriesID: env.seriesID, MediaType: "episode",
			Title: "Breaking Code", EpisodeTitle: "Pilot", SeasonNum: 1, EpisodeNum: 1,
			FilePath: ep1Path, FileSize: 15, Duration: 2700, Year: 2024,
		},
		&model.Media{
			ID: env.ep2ID, LibraryID: env.tvLibID, SeriesID: env.seriesID, MediaType: "episode",
			Title: "Breaking Code", EpisodeTitle: "Second Step", SeasonNum: 1, EpisodeNum: 2,
			FilePath: ep2Path, FileSize: 15, Duration: 2800, Year: 2024,
		},
		&model.Person{ID: env.personID, Name: "Christopher Nolan", ProfileURL: personImgPath, TMDbID: 525},
		&model.MediaPerson{ID: "mp-1", MediaID: env.movie1ID, PersonID: env.personID, Role: "director", SortOrder: 1},
		&model.MediaPerson{ID: "mp-2", SeriesID: env.seriesID, PersonID: env.personID, Role: "actor", Character: "Lead", SortOrder: 1},
	}
	for _, f := range fixtures {
		if err := db.Create(f).Error; err != nil {
			t.Fatalf("seed failed for %T: %v", f, err)
		}
	}

	probe := &model.MediaProbeRecord{
		MediaID:           env.movie1ID,
		SourceFingerprint: "fp-1",
		SourcePath:        video1Path,
		ProbeVersion:      model.MediaProbeVersion,
		Width:             3840,
		Height:            2160,
		FrameRateNum:      24000,
		FrameRateDen:      1001,
		VideoCodec:        "hevc",
		PixelFormat:       "yuv420p10le",
		BitDepth:          10,
		ColorTransfer:     "smpte2084",
		ColorPrimaries:    "bt2020",
		ColorSpace:        "bt2020nc",
		HDR:               true,
	}
	_ = probe.SetAudioStreams([]model.MediaProbeAudioStream{
		{Index: 1, Codec: "dts", Channels: 6, ChannelLayout: "5.1", SampleRate: 48000, Language: "eng", Title: "English DTS-HD", Default: true},
		{Index: 2, Codec: "aac", Channels: 2, ChannelLayout: "stereo", SampleRate: 48000, Language: "zh", Title: "国语配音", Default: false},
	})
	if err := db.Create(probe).Error; err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{}
	cfg.Secrets.JWTSecret = "third-party-emby-secret"
	cfg.Emby.EnableCompat = true
	cfg.Emby.EnableWebSocket = true
	cfg.Emby.RequireImageAuth = false

	repos := repository.NewRepositories(db)
	logger := zap.NewNop().Sugar()
	auth := service.NewAuthService(repos.User, repos.InviteCode, repos.LoginLog, repos.AuditLog, cfg, logger)
	h := NewHandler(cfg, logger, auth, nil, repos)
	h.WarmupAllFromDB()

	r := gin.New()
	RegisterRoutes(r, h, cfg.Secrets.JWTSecret)
	r.NoRoute(func(c *gin.Context) {
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte("<!doctype html>SPA"))
	})

	claims := middleware.Claims{
		UserID: env.userID, Username: "alice", Role: "admin",
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(cfg.Secrets.JWTSecret))
	if err != nil {
		t.Fatal(err)
	}

	env.r = r
	env.h = h
	env.repos = repos
	env.cfg = cfg
	env.auth = auth
	env.token = token
	return env
}

func writeTestJPEG(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 255), G: uint8(y % 255), B: 120, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
}

func (e *thirdPartyTestEnv) do(method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	e.r.ServeHTTP(w, req)
	return w
}

func (e *thirdPartyTestEnv) authHeaders() map[string]string {
	return map[string]string{
		"X-Emby-Token":          e.token,
		"X-Emby-Client":         "VidHub",
		"X-Emby-Device-Name":    "Apple TV",
		"X-Emby-Device-Id":      "atv-001",
		"X-Emby-Client-Version": "1.9.0",
	}
}

// TestThirdPartyCaseInsensitiveAndAuthVariants 验证所有第三方客户端的大小写路由、独立头、Bearer/Query 令牌与 /Users/:userId 修复。
func TestThirdPartyCaseInsensitiveAndAuthVariants(t *testing.T) {
	env := setupThirdPartyTestEnv(t)
	userEmbyID := env.h.idMap.ToEmbyID(env.userID)
	seriesEmbyID := env.h.idMap.ToEmbyID(env.seriesID)
	movieEmbyID := env.h.idMap.ToEmbyID(env.movie1ID)

	// 1. /Users/:userId 参数修复（此前读 c.Param("id") 恒返 403/404）
	for _, path := range []string{
		"/Users/" + userEmbyID,
		"/emby/Users/" + userEmbyID,
		"/Emby/users/" + userEmbyID,
		"//emby//USERS//" + userEmbyID + "/",
	} {
		w := env.do(http.MethodGet, path, "", env.authHeaders())
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"Name":"alice"`) {
			t.Fatalf("GET %s -> status=%d body=%s", path, w.Code, w.Body.String())
		}
	}

	// 2. 独立 X-Emby-* 请求头 + Authorization: Bearer / lowercase emby / query token
	authVariants := []struct {
		name    string
		path    string
		headers map[string]string
	}{
		{"standalone_headers", "/emby/sessions", env.authHeaders()},
		{"bearer_token", "/emby/Users/Me", map[string]string{"Authorization": "Bearer " + env.token}},
		{"lowercase_emby_header", "/Emby/System/Info", map[string]string{"Authorization": `emby Client="SenPlayer", Device="iPad", DeviceId="ipad-1", Token="` + env.token + `"`}},
		{"lowercase_query_token", "/emby/items/counts?x-emby-token=" + env.token, nil},
		{"query_token_key", "/emby/shows/" + seriesEmbyID + "/seasons?token=" + env.token, nil},
	}
	for _, tc := range authVariants {
		w := env.do(http.MethodGet, tc.path, "", tc.headers)
		if w.Code != http.StatusOK || !json.Valid(w.Body.Bytes()) {
			t.Fatalf("%s (%s) -> status=%d body=%s", tc.name, tc.path, w.Code, w.Body.String())
		}
	}

	// 验证独立 Header 被 SessionsHandler 正确采集
	w := env.do(http.MethodGet, "/emby/sessions", "", env.authHeaders())
	if !strings.Contains(w.Body.String(), `"Client":"VidHub"`) || !strings.Contains(w.Body.String(), `"DeviceId":"atv-001"`) {
		t.Fatalf("standalone X-Emby-* headers not captured in /Sessions: %s", w.Body.String())
	}

	// 3. 大小写变体绝不掉入 SPA fallback
	for _, path := range []string{
		"/EMBY/System/Info/Public",
		"/Emby/shows/" + seriesEmbyID + "/episodes",
		"/emby/genres",
		"/emby/persons",
		"/emby/studios",
		"/emby/movies/recommendations",
		"/emby/syncplay/list",
		"/emby/livetv/info",
		"/emby/userviews",
	} {
		w := env.do(http.MethodGet, path, "", env.authHeaders())
		if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "<!doctype html>") {
			t.Fatalf("case variant %s fell back or failed: status=%d body=%s", path, w.Code, w.Body.String())
		}
	}

	// 4. 收藏与已播小写路径
	w = env.do(http.MethodPost, "/emby/users/"+userEmbyID+"/favoriteitems/"+movieEmbyID, "", env.authHeaders())
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"IsFavorite":true`) {
		t.Fatalf("lowercase favorite failed: %d %s", w.Code, w.Body.String())
	}

	// 5. 旧版 POST /Users/:userId/Authenticate 登录
	w = env.do(http.MethodPost, "/emby/Users/"+userEmbyID+"/Authenticate", `{"Pw":"secret123"}`, map[string]string{
		"X-Emby-Client": "Kodi", "X-Emby-Device-Name": "Shield", "X-Emby-Device-Id": "kodi-1",
	})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"AccessToken"`) {
		t.Fatalf("legacy Authenticate by ID failed: %d %s", w.Code, w.Body.String())
	}

	// 6. 确认不抢占 Web SPA 的 /playlists 和 /collections 前端页面路由
	for _, spaPath := range []string{"/playlists", "/collections"} {
		w := env.do(http.MethodGet, spaPath, "", nil)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "SPA") {
			t.Fatalf("Web SPA route %s was hijacked: %d %s", spaPath, w.Code, w.Body.String())
		}
	}
}

// TestThirdPartyImagesSchemeAAndResizing 验证方案 A 匿名拉图、缩放、ETag 304、Logo、BackdropImageTags、Season/Person/Collection 图。
func TestThirdPartyImagesSchemeAAndResizing(t *testing.T) {
	env := setupThirdPartyTestEnv(t)
	movieEmbyID := env.h.idMap.ToEmbyID(env.movie1ID)
	seasonEmbyID := env.h.idMap.ToEmbyID(virtualSeasonUUID(env.seriesID, 1))
	personEmbyID := env.h.idMap.ToEmbyID(env.personID)
	collEmbyID := env.h.idMap.ToEmbyID(env.collID)

	// 1. DTO 中 BackdropImageTags 必须非空，且 ImageTags 包含 Primary/Logo 而不含 Backdrop
	w := env.do(http.MethodGet, "/emby/Items/"+movieEmbyID, "", env.authHeaders())
	var item BaseItemDto
	if err := json.Unmarshal(w.Body.Bytes(), &item); err != nil {
		t.Fatal(err)
	}
	if len(item.BackdropImageTags) == 0 {
		t.Fatalf("BackdropImageTags should be populated: %+v", item)
	}
	if _, wrong := item.ImageTags["Backdrop"]; wrong {
		t.Fatalf("ImageTags must not contain Backdrop key: %+v", item.ImageTags)
	}
	if item.ImageTags["Primary"] == "" || item.ImageTags["Logo"] == "" {
		t.Fatalf("ImageTags missing Primary or Logo: %+v", item.ImageTags)
	}
	if !item.CanDownload {
		t.Fatalf("CanDownload should be true")
	}

	// 2. 匿名拉取 Primary / Backdrop / Logo / Season / Person(by ID & name) / Collection 图片均 200
	for _, imgPath := range []string{
		"/emby/Items/" + movieEmbyID + "/Images/Primary",
		"/emby/items/" + movieEmbyID + "/images/backdrop/0",
		"/Items/" + movieEmbyID + "/Images/Logo",
		"/emby/Items/" + seasonEmbyID + "/Images/Primary",
		"/emby/Items/" + personEmbyID + "/Images/Primary",
		"/emby/Persons/Christopher%20Nolan/Images/Primary",
		"/emby/Items/" + collEmbyID + "/Images/Primary",
	} {
		resp := env.do(http.MethodGet, imgPath, "", nil)
		if resp.Code != http.StatusOK || resp.Body.Len() == 0 {
			t.Fatalf("anonymous image %s -> %d len=%d", imgPath, resp.Code, resp.Body.Len())
		}
	}

	// 3. 按需缩放 + ETag 304
	orig := env.do(http.MethodGet, "/emby/Items/"+movieEmbyID+"/Images/Primary", "", nil)
	scaled := env.do(http.MethodGet, "/emby/Items/"+movieEmbyID+"/Images/Primary?maxWidth=100&quality=80", "", nil)
	if scaled.Code != http.StatusOK || scaled.Body.Len() >= orig.Body.Len() {
		t.Fatalf("expected scaled image smaller than original: orig=%d scaled=%d", orig.Body.Len(), scaled.Body.Len())
	}
	decoded, _, err := image.Decode(bytes.NewReader(scaled.Body.Bytes()))
	if err != nil {
		t.Fatalf("failed to decode resized jpeg: %v", err)
	}
	if decoded.Bounds().Dx() != 100 || decoded.Bounds().Dy() != 150 {
		t.Fatalf("unexpected resized dimensions: %dx%d", decoded.Bounds().Dx(), decoded.Bounds().Dy())
	}
	etag := scaled.Header().Get("ETag")
	notMod := env.do(http.MethodGet, "/emby/Items/"+movieEmbyID+"/Images/Primary?maxWidth=100&quality=80", "", map[string]string{
		"If-None-Match": etag,
	})
	if notMod.Code != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified, got %d", notMod.Code)
	}
}

// TestThirdPartyRestartIDWarmupAndLazyResolve 验证服务重启后客户端旧缓存数字 ID 不会 404。
func TestThirdPartyRestartIDWarmupAndLazyResolve(t *testing.T) {
	env := setupThirdPartyTestEnv(t)
	cachedMovieID := env.h.idMap.ToEmbyID(env.movie1ID)
	cachedSeriesID := env.h.idMap.ToEmbyID(env.seriesID)
	cachedSeasonID := env.h.idMap.ToEmbyID(virtualSeasonUUID(env.seriesID, 1))
	cachedPersonID := env.h.idMap.ToEmbyID(env.personID)

	// 模拟服务端重启：构造全新的 Handler（空 idMap，且未手动调用 WarmupAllFromDB）
	restartedH := NewHandler(env.cfg, zap.NewNop().Sugar(), env.auth, nil, env.repos)
	restartedR := gin.New()
	RegisterRoutes(restartedR, restartedH, env.cfg.Secrets.JWTSecret)

	for _, path := range []string{
		"/emby/Items/" + cachedMovieID,
		"/emby/Items/" + cachedSeriesID,
		"/emby/Items/" + cachedSeasonID,
		"/emby/Items/" + cachedPersonID,
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		for k, v := range env.authHeaders() {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		restartedR.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("post-restart request %s failed: %d %s", path, w.Code, w.Body.String())
		}
	}
}

// TestThirdPartySeriesSeasonNextUpAndLatest 验证剧集/虚拟季/下一集推算/最新剧集/批量 Ids/演职员反查。
func TestThirdPartySeriesSeasonNextUpAndLatest(t *testing.T) {
	env := setupThirdPartyTestEnv(t)
	userEmbyID := env.h.idMap.ToEmbyID(env.userID)
	tvLibEmbyID := env.h.idMap.ToEmbyID(env.tvLibID)
	seriesEmbyID := env.h.idMap.ToEmbyID(env.seriesID)
	seasonEmbyID := env.h.idMap.ToEmbyID(virtualSeasonUUID(env.seriesID, 1))
	ep1EmbyID := env.h.idMap.ToEmbyID(env.ep1ID)
	ep2EmbyID := env.h.idMap.ToEmbyID(env.ep2ID)
	movieEmbyID := env.h.idMap.ToEmbyID(env.movie1ID)
	personEmbyID := env.h.idMap.ToEmbyID(env.personID)

	// 1. /Users/:u/Items?ParentId={virtualSeasonId} 必须只返回该季剧集（不退化为全库）
	w := env.do(http.MethodGet, "/emby/Users/"+userEmbyID+"/Items?ParentId="+seasonEmbyID, "", env.authHeaders())
	var epRes QueryResult[BaseItemDto]
	if err := json.Unmarshal(w.Body.Bytes(), &epRes); err != nil {
		t.Fatal(err)
	}
	if epRes.TotalRecordCount != 2 || epRes.Items[0].Type != "Episode" || epRes.Items[0].SeriesName != "Breaking Code" || epRes.Items[0].SeasonId != seasonEmbyID {
		t.Fatalf("virtual season children invalid: %+v", epRes)
	}

	// 2. /Users/:u/Items/Latest?ParentId={tvLib} 返回剧集而不是空数组
	w = env.do(http.MethodGet, "/emby/Users/"+userEmbyID+"/Items/Latest?ParentId="+tvLibEmbyID, "", env.authHeaders())
	var latestTV []BaseItemDto
	if err := json.Unmarshal(w.Body.Bytes(), &latestTV); err != nil {
		t.Fatal(err)
	}
	if len(latestTV) != 1 || latestTV[0].Type != "Series" || latestTV[0].Id != seriesEmbyID {
		t.Fatalf("latest TV shows invalid: %+v", latestTV)
	}

	// 3. 标记第 1 集已看完 → NextUp 应推算出第 2 集
	w = env.do(http.MethodPost, "/emby/Users/"+userEmbyID+"/PlayedItems/"+ep1EmbyID, "", env.authHeaders())
	if w.Code != http.StatusOK {
		t.Fatalf("mark ep1 played failed: %d", w.Code)
	}
	w = env.do(http.MethodGet, "/emby/Shows/NextUp?SeriesId="+seriesEmbyID, "", env.authHeaders())
	var nextUp QueryResult[BaseItemDto]
	if err := json.Unmarshal(w.Body.Bytes(), &nextUp); err != nil {
		t.Fatal(err)
	}
	if len(nextUp.Items) != 1 || nextUp.Items[0].Id != ep2EmbyID {
		t.Fatalf("NextUp should advance to episode 2, got: %+v", nextUp)
	}

	// 4. 批量 Ids 查询（Infuse/VidHub/Kodi 增量同步）
	w = env.do(http.MethodGet, "/emby/Users/"+userEmbyID+"/Items?Ids="+movieEmbyID+","+seriesEmbyID, "", env.authHeaders())
	var byIDs QueryResult[BaseItemDto]
	if err := json.Unmarshal(w.Body.Bytes(), &byIDs); err != nil {
		t.Fatal(err)
	}
	if byIDs.TotalRecordCount != 2 {
		t.Fatalf("batch Ids lookup expected 2 items, got %+v", byIDs)
	}

	// 5. PersonIds 反查参演作品
	w = env.do(http.MethodGet, "/emby/Users/"+userEmbyID+"/Items?PersonIds="+personEmbyID, "", env.authHeaders())
	var byPerson QueryResult[BaseItemDto]
	if err := json.Unmarshal(w.Body.Bytes(), &byPerson); err != nil {
		t.Fatal(err)
	}
	if byPerson.TotalRecordCount != 2 {
		t.Fatalf("PersonIds lookup expected 2 works (movie + series), got %d", byPerson.TotalRecordCount)
	}

	// 6. 整剧标记已播 + UserData 读写 + Ancestors
	w = env.do(http.MethodPost, "/emby/Users/"+userEmbyID+"/PlayedItems/"+seriesEmbyID, "", env.authHeaders())
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"Played":true`) {
		t.Fatalf("mark whole series played failed: %d %s", w.Code, w.Body.String())
	}
	w = env.do(http.MethodGet, "/emby/Users/"+userEmbyID+"/Items/"+ep2EmbyID+"/UserData", "", env.authHeaders())
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"Played":true`) {
		t.Fatalf("ep2 should be marked played after marking series played: %s", w.Body.String())
	}
	w = env.do(http.MethodGet, "/emby/Items/"+ep2EmbyID+"/Ancestors", "", env.authHeaders())
	var ancestors []BaseItemDto
	if err := json.Unmarshal(w.Body.Bytes(), &ancestors); err != nil || len(ancestors) != 3 {
		t.Fatalf("ep2 ancestors should be [Season, Series, Library], got %d: %s", len(ancestors), w.Body.String())
	}
}

// TestThirdPartyPlaybackMultiVersionProbeSubtitlesAndDownload 验证多版本、HDR/多音轨探测、外挂字幕 DeliveryUrl + SRT→VTT 转换、下载与 ActiveEncodings。
func TestThirdPartyPlaybackMultiVersionProbeSubtitlesAndDownload(t *testing.T) {
	env := setupThirdPartyTestEnv(t)
	movieEmbyID := env.h.idMap.ToEmbyID(env.movie1ID)

	w := env.do(http.MethodPost, "/emby/Items/"+movieEmbyID+"/PlaybackInfo", `{"MaxStreamingBitrate":120000000}`, env.authHeaders())
	if w.Code != http.StatusOK {
		t.Fatalf("PlaybackInfo failed: %d %s", w.Code, w.Body.String())
	}
	var pb PlaybackInfoResponse
	if err := json.Unmarshal(w.Body.Bytes(), &pb); err != nil {
		t.Fatal(err)
	}
	if len(pb.MediaSources) != 2 {
		t.Fatalf("expected 2 multi-version MediaSources, got %d", len(pb.MediaSources))
	}
	src := pb.MediaSources[0]
	var hasHDR, hasSub bool
	audioCount := 0
	subURL := ""
	for _, s := range src.MediaStreams {
		switch s.Type {
		case "Video":
			if s.VideoRange == "HDR" && s.BitDepth == 10 && s.AverageFrameRate > 23 {
				hasHDR = true
			}
		case "Audio":
			audioCount++
		case "Subtitle":
			if s.IsExternal && s.DeliveryMethod == "External" && s.DeliveryUrl != "" && s.Language == "chi" {
				hasSub = true
				subURL = s.DeliveryUrl
			}
		}
	}
	if !hasHDR || audioCount != 2 || !hasSub {
		t.Fatalf("MediaStreams missing probe/subtitle metadata: hdr=%v audios=%d sub=%v streams=%+v", hasHDR, audioCount, hasSub, src.MediaStreams)
	}

	// 按 DeliveryUrl 拉取原始 SRT 字幕
	srtResp := env.do(http.MethodGet, "/emby"+subURL, "", nil)
	if srtResp.Code != http.StatusOK || !strings.Contains(srtResp.Body.String(), "你好，盗梦空间") {
		t.Fatalf("SRT fetch failed: %d %s", srtResp.Code, srtResp.Body.String())
	}

	// 将 .srt 替换为 .vtt 测试实时 SRT → WebVTT 转换
	vttURL := strings.Replace(subURL, "Stream.srt", "Stream.vtt", 1)
	vttResp := env.do(http.MethodGet, "/emby"+vttURL, "", nil)
	if vttResp.Code != http.StatusOK || !strings.HasPrefix(vttResp.Body.String(), "WEBVTT") || !strings.Contains(vttResp.Body.String(), "00:00:01.000 --> 00:00:03.500") {
		t.Fatalf("SRT->VTT conversion failed: %d %s", vttResp.Code, vttResp.Body.String())
	}

	// 下载端点
	dl := env.do(http.MethodGet, "/emby/Items/"+movieEmbyID+"/Download", "", env.authHeaders())
	if dl.Code != http.StatusOK || !strings.Contains(dl.Header().Get("Content-Disposition"), "attachment;") || dl.Body.String() != "0123456789abcdef-video1-payload" {
		t.Fatalf("Download failed: %d cd=%s body=%q", dl.Code, dl.Header().Get("Content-Disposition"), dl.Body.String())
	}

	// 终止转码端点
	del := env.do(http.MethodDelete, "/emby/Videos/ActiveEncodings?PlaySessionId="+pb.PlaySessionId, "", env.authHeaders())
	if del.Code != http.StatusNoContent {
		t.Fatalf("DELETE ActiveEncodings -> %d", del.Code)
	}
}

// TestThirdPartyCollectionsPlaylistsAndDisplayPreferences 验证合集(BoxSet)、播放列表与 DisplayPreferences 持久化。
func TestThirdPartyCollectionsPlaylistsAndDisplayPreferences(t *testing.T) {
	env := setupThirdPartyTestEnv(t)
	userEmbyID := env.h.idMap.ToEmbyID(env.userID)
	movieEmbyID := env.h.idMap.ToEmbyID(env.movie1ID)
	collEmbyID := env.h.idMap.ToEmbyID(env.collID)

	// 1. BoxSet 列表与子项
	w := env.do(http.MethodGet, "/emby/Users/"+userEmbyID+"/Items?IncludeItemTypes=BoxSet", "", env.authHeaders())
	var colls QueryResult[BaseItemDto]
	if err := json.Unmarshal(w.Body.Bytes(), &colls); err != nil || colls.TotalRecordCount != 1 || colls.Items[0].Id != collEmbyID {
		t.Fatalf("BoxSet query failed: %s", w.Body.String())
	}
	w = env.do(http.MethodGet, "/emby/Users/"+userEmbyID+"/Items?ParentId="+collEmbyID, "", env.authHeaders())
	var collItems QueryResult[BaseItemDto]
	if err := json.Unmarshal(w.Body.Bytes(), &collItems); err != nil || collItems.TotalRecordCount != 1 {
		t.Fatalf("BoxSet children query failed: %s", w.Body.String())
	}

	// 2. Playlists 创建/查询/增删项
	w = env.do(http.MethodPost, "/emby/Playlists", `{"Name":"Weekend Watch","Ids":["`+movieEmbyID+`"]}`, env.authHeaders())
	var created struct{ Id string }
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil || created.Id == "" {
		t.Fatalf("create playlist failed: %d %s", w.Code, w.Body.String())
	}
	w = env.do(http.MethodGet, "/emby/Playlists/"+created.Id+"/Items", "", env.authHeaders())
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Inception") {
		t.Fatalf("get playlist items failed: %d %s", w.Code, w.Body.String())
	}

	// 3. DisplayPreferences 写后可读
	w = env.do(http.MethodPost, "/emby/DisplayPreferences/usersettings?client=Hills", `{"SortBy":"ProductionYear","CustomPrefs":{"theme":"dark"}}`, env.authHeaders())
	if w.Code != http.StatusNoContent {
		t.Fatalf("save display prefs failed: %d", w.Code)
	}
	w = env.do(http.MethodGet, "/emby/DisplayPreferences/usersettings?client=Hills", "", env.authHeaders())
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"SortBy":"ProductionYear"`) {
		t.Fatalf("read display prefs failed: %d %s", w.Code, w.Body.String())
	}
}

// TestThirdPartyRestrictedUserLibraryIsolationWithRealAssets 验证受限用户的图片（真实海报文件）、多版本、MediaSourceId 覆盖与演职员列表严格隔离。
func TestThirdPartyRestrictedUserLibraryIsolationWithRealAssets(t *testing.T) {
	env := setupThirdPartyTestEnv(t)

	// 创建受限用户（仅允许访问 movieLibID，不能访问 secretLib）
	secretLibID := "lib-secret"
	secretPoster := filepath.Join(env.tempDir, "secret-poster.jpg")
	secretVideo := filepath.Join(env.tempDir, "secret-video.mkv")
	writeTestJPEG(t, secretPoster, 200, 300)
	if err := os.WriteFile(secretVideo, []byte("top-secret-video-bytes"), 0644); err != nil {
		t.Fatal(err)
	}
	secretMediaID := "media-secret-1"
	secretPersonID := "person-secret"
	restrictedUserID := "user-restricted"
	for _, row := range []any{
		&model.User{ID: restrictedUserID, Username: "bob", Password: "unused", Role: "user"},
		&model.UserPermission{UserID: restrictedUserID, AllowedLibraries: env.movieLibID},
		&model.Library{ID: secretLibID, Name: "Secret", Path: env.tempDir, Type: "movie"},
		&model.Media{
			ID: secretMediaID, LibraryID: secretLibID, Title: "Secret Cut",
			FilePath: secretVideo, FileSize: 22, MediaType: "movie",
			PosterPath: secretPoster, VersionGroup: "vg-inception", VersionTag: "Secret 8K",
		},
		&model.Person{ID: secretPersonID, Name: "Hidden Actor"},
		&model.MediaPerson{ID: "mp-secret", MediaID: secretMediaID, PersonID: secretPersonID, Role: "actor"},
	} {
		if err := env.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	env.h.WarmupAllFromDB()

	claims := middleware.Claims{
		UserID: restrictedUserID, Username: "bob", Role: "user",
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))},
	}
	bobToken, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(env.cfg.Secrets.JWTSecret))
	if err != nil {
		t.Fatal(err)
	}
	bobHeaders := map[string]string{"X-Emby-Token": bobToken}

	secretEmbyID := env.h.idMap.ToEmbyID(secretMediaID)
	visibleEmbyID := env.h.idMap.ToEmbyID(env.movie1ID)

	// 1. 携带受限用户 Token 访问隐藏库真实海报文件，必须被 libraryAccess 在 ImageHandler 之前拦截为 404
	imgResp := env.do(http.MethodGet, "/emby/Items/"+secretEmbyID+"/Images/Primary", "", bobHeaders)
	if imgResp.Code != http.StatusNotFound {
		t.Fatalf("restricted user fetched hidden real poster: status=%d len=%d", imgResp.Code, imgResp.Body.Len())
	}

	// 2. 多版本 PlaybackInfo 不得泄露隐藏库中的同 VersionGroup 版本
	pbResp := env.do(http.MethodGet, "/emby/Items/"+visibleEmbyID+"/PlaybackInfo", "", bobHeaders)
	if pbResp.Code != http.StatusOK || strings.Contains(pbResp.Body.String(), "Secret 8K") || strings.Contains(pbResp.Body.String(), secretEmbyID) {
		t.Fatalf("PlaybackInfo leaked hidden library version: %d %s", pbResp.Code, pbResp.Body.String())
	}

	// 3. Videos/:visibleId/stream?MediaSourceId={secretId} 不得绕过分库权限
	streamResp := env.do(http.MethodGet, "/emby/Videos/"+visibleEmbyID+"/stream?Static=true&MediaSourceId="+secretEmbyID, "", bobHeaders)
	if streamResp.Code != http.StatusNotFound || strings.Contains(streamResp.Body.String(), "top-secret") {
		t.Fatalf("MediaSourceId bypassed library visibility: %d %s", streamResp.Code, streamResp.Body.String())
	}

	// 4. Persons 列表不得暴露仅存在于隐藏库的演职员
	personsResp := env.do(http.MethodGet, "/emby/Persons", "", bobHeaders)
	if personsResp.Code != http.StatusOK || strings.Contains(personsResp.Body.String(), "Hidden Actor") {
		t.Fatalf("Persons leaked hidden library actor: %d %s", personsResp.Code, personsResp.Body.String())
	}
}

// TestThirdPartySubtitleVTTToSRTAndStartOffset 验证 VTT→SRT 反向转换与 startPositionTicks 时间偏移裁剪。
func TestThirdPartySubtitleVTTToSRTAndStartOffset(t *testing.T) {
	env := setupThirdPartyTestEnv(t)

	vttPath := filepath.Join(env.tempDir, "Inception.2010.1080p.eng.vtt")
	vttData := "WEBVTT\n\n00:00:02.000 --> 00:00:04.000\nEarly line\n\n00:00:10.000 --> 00:00:15.500\nTarget line\n"
	if err := os.WriteFile(vttPath, []byte(vttData), 0644); err != nil {
		t.Fatal(err)
	}
	if err := env.db.Model(&model.Media{}).Where("id = ?", env.movie1V2ID).Update("subtitle_paths", vttPath).Error; err != nil {
		t.Fatal(err)
	}
	v2EmbyID := env.h.idMap.ToEmbyID(env.movie1V2ID)

	// 1. VTT -> SRT 转换
	srtResp := env.do(http.MethodGet, "/emby/Videos/"+v2EmbyID+"/"+v2EmbyID+"/Subtitles/2/Stream.srt", "", env.authHeaders())
	if srtResp.Code != http.StatusOK || !strings.Contains(srtResp.Body.String(), "00:00:02,000 --> 00:00:04,000") {
		t.Fatalf("VTT->SRT failed: %d %s", srtResp.Code, srtResp.Body.String())
	}

	// 2. startPositionTicks=5s (50_000_000 ticks) 裁剪早于 5s 的字幕并将后续字幕前移 5s
	shiftedResp := env.do(http.MethodGet, "/emby/Videos/"+v2EmbyID+"/"+v2EmbyID+"/Subtitles/2/50000000/Stream.vtt", "", env.authHeaders())
	body := shiftedResp.Body.String()
	if shiftedResp.Code != http.StatusOK || strings.Contains(body, "Early line") || !strings.Contains(body, "00:00:05.000 --> 00:00:10.500") {
		t.Fatalf("startPositionTicks offset failed: %d %s", shiftedResp.Code, body)
	}
}

type stubPlaybackSessionBackend struct {
	creates  []service.PlaybackSessionCreateRequest
	restarts []service.PlaybackSessionRestartRequest
	genSeq   uint64
}

func (s *stubPlaybackSessionBackend) Create(_ context.Context, _ string, req service.PlaybackSessionCreateRequest) (service.PlaybackSessionResult, error) {
	s.creates = append(s.creates, req)
	s.genSeq++
	return service.PlaybackSessionResult{
		FirstSegmentReady: true,
		PlaylistURL:       "/stream.m3u8",
		Session: playbacksession.SessionSnapshot{
			ID:                  "internal-sess-1",
			CurrentGenerationID: s.genSeq,
		},
	}, nil
}

func (s *stubPlaybackSessionBackend) Restart(_ context.Context, _, _ string, req service.PlaybackSessionRestartRequest) (service.PlaybackSessionResult, error) {
	s.restarts = append(s.restarts, req)
	s.genSeq++
	return service.PlaybackSessionResult{
		FirstSegmentReady: true,
		PlaylistURL:       "/stream.m3u8",
		Session: playbacksession.SessionSnapshot{
			ID:                  "internal-sess-1",
			CurrentGenerationID: s.genSeq,
		},
	}, nil
}

func (s *stubPlaybackSessionBackend) Status(_, _ string) (service.PlaybackSessionResult, error) {
	return service.PlaybackSessionResult{
		FirstSegmentReady: true,
		PlaylistURL:       "/stream.m3u8",
		Session: playbacksession.SessionSnapshot{
			ID:                  "internal-sess-1",
			CurrentGenerationID: s.genSeq,
		},
	}, nil
}

func (s *stubPlaybackSessionBackend) Heartbeat(_, _ string, _ service.PlaybackSessionHeartbeatRequest) (service.PlaybackSessionResult, error) {
	return service.PlaybackSessionResult{}, nil
}

func (s *stubPlaybackSessionBackend) Close(_ context.Context, _, _, _ string) error { return nil }

func (s *stubPlaybackSessionBackend) OpenPlaylist(_, _ string, _ uint64) (*service.PlaybackSessionFile, error) {
	return nil, os.ErrNotExist
}

func (s *stubPlaybackSessionBackend) OpenSegment(_, _ string, _ uint64, _ string) (*service.PlaybackSessionFile, error) {
	return nil, os.ErrNotExist
}

// TestThirdPartyHLSTrackSelectionAndSwitch 验证 HLS 会话创建、复用及切音轨/切字幕时正确传递 AudioTrack 与 SubtitleTrack。
func TestThirdPartyHLSTrackSelectionAndSwitch(t *testing.T) {
	env := setupThirdPartyTestEnv(t)
	backend := &stubPlaybackSessionBackend{}
	embyPlaybackRuntimes.Store(env.h, &embyPlaybackRuntime{
		sessions: backend,
		entries:  make(map[string]*embyPlaybackMapping),
	})
	t.Cleanup(func() { embyPlaybackRuntimes.Delete(env.h) })

	movieEmbyID := env.h.idMap.ToEmbyID(env.movie1ID)
	// movie1 有 2 条音轨（Emby index 1 和 2），外挂字幕从 index 3 开始：
	// AudioStreamIndex=2 → 内部 AudioTrack=1；SubtitleStreamIndex=3 → 内部 SubtitleTrack=0
	w := env.do(http.MethodGet, "/emby/Videos/"+movieEmbyID+"/master.m3u8?PlaySessionId=ps-track&AudioStreamIndex=2&SubtitleStreamIndex=3", "", env.authHeaders())
	if w.Code != http.StatusOK || len(backend.creates) != 1 {
		t.Fatalf("HLS create failed: status=%d creates=%d body=%s", w.Code, len(backend.creates), w.Body.String())
	}
	if backend.creates[0].AudioTrack != 1 || backend.creates[0].SubtitleTrack != 0 {
		t.Fatalf("expected Create(AudioTrack=1, SubtitleTrack=0), got %+v", backend.creates[0])
	}

	// 同轨道复用不应触发重启
	w = env.do(http.MethodGet, "/emby/Videos/"+movieEmbyID+"/master.m3u8?PlaySessionId=ps-track&AudioStreamIndex=2&SubtitleStreamIndex=3", "", env.authHeaders())
	if w.Code != http.StatusOK || len(backend.restarts) != 0 {
		t.Fatalf("same-track reuse should not restart: status=%d restarts=%d", w.Code, len(backend.restarts))
	}

	// 切换音轨到 1（AudioTrack=0）并关闭字幕（SubtitleStreamIndex=-1 → SubtitleTrack=-1）应触发 Restart
	w = env.do(http.MethodGet, "/emby/Videos/"+movieEmbyID+"/master.m3u8?PlaySessionId=ps-track&AudioStreamIndex=1&SubtitleStreamIndex=-1", "", env.authHeaders())
	if w.Code != http.StatusOK || len(backend.restarts) != 1 {
		t.Fatalf("track switch should trigger restart: status=%d restarts=%d", w.Code, len(backend.restarts))
	}
	if backend.restarts[0].AudioTrack != 0 || backend.restarts[0].SubtitleTrack != -1 || backend.restarts[0].Reason != "emby_track_switch" {
		t.Fatalf("unexpected restart request: %+v", backend.restarts[0])
	}
}

// TestThirdPartyWebSocketLibraryChangedScoped 验证主服务 EventLibraryUpdated 事件实时转发到 Emby WebSocket 且遵守分库隔离。
func TestThirdPartyWebSocketLibraryChangedScoped(t *testing.T) {
	env := setupThirdPartyTestEnv(t)

	// 创建仅能看 movieLibID 的受限用户，看不到 tvLibID
	restrictedUserID := "user-ws-restricted"
	for _, row := range []any{
		&model.User{ID: restrictedUserID, Username: "ws-bob", Password: "unused", Role: "user"},
		&model.UserPermission{UserID: restrictedUserID, AllowedLibraries: env.movieLibID},
	} {
		if err := env.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	bobToken, err := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{
		UserID: restrictedUserID, Username: "ws-bob", Role: "user",
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))},
	}).SignedString([]byte(env.cfg.Secrets.JWTSecret))
	if err != nil {
		t.Fatal(err)
	}

	appHub := service.NewWSHub(zap.NewNop().Sugar())
	unsub := env.h.AttachLibraryEvents(appHub)
	defer unsub()

	srv := httptest.NewServer(env.r)
	defer srv.Close()
	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")

	dialAndSkipKeepAlive := func(tok string) *websocket.Conn {
		conn, _, err := websocket.DefaultDialer.Dial(wsBase+"/emby/socket?api_key="+url.QueryEscape(tok), nil)
		if err != nil {
			t.Fatalf("ws dial failed: %v", err)
		}
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		var hb struct{ MessageType string }
		if err := conn.ReadJSON(&hb); err != nil || hb.MessageType != "ForceKeepAlive" {
			t.Fatalf("expected ForceKeepAlive, got %+v err=%v", hb, err)
		}
		return conn
	}

	adminConn := dialAndSkipKeepAlive(env.token)
	defer adminConn.Close()
	bobConn := dialAndSkipKeepAlive(bobToken)
	defer bobConn.Close()

	// 1. 广播 tvLibID 更新：admin 必须收到，bob（仅授权 movieLibID）不得收到
	appHub.BroadcastEvent(service.EventLibraryUpdated, &service.LibraryChangedData{
		LibraryID: env.tvLibID,
		Action:    "updated",
	})
	_ = adminConn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var adminEvt struct {
		MessageType string
		Data        struct {
			ItemsUpdated []string
		}
	}
	if err := adminConn.ReadJSON(&adminEvt); err != nil || adminEvt.MessageType != "LibraryChanged" {
		t.Fatalf("admin did not receive LibraryChanged: %+v err=%v", adminEvt, err)
	}
	tvEmbyID := env.h.idMap.ToEmbyID(env.tvLibID)
	if len(adminEvt.Data.ItemsUpdated) != 1 || adminEvt.Data.ItemsUpdated[0] != tvEmbyID {
		t.Fatalf("unexpected admin LibraryChanged payload: %+v", adminEvt.Data)
	}

	// 2. 再广播 movieLibID 更新：bob 应该只收到 movieLibID（而未收到 tvLibID）
	appHub.BroadcastEvent(service.EventLibraryUpdated, &service.LibraryChangedData{
		LibraryID: env.movieLibID,
		Action:    "updated",
	})
	_ = bobConn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var bobEvt struct {
		MessageType string
		Data        struct {
			ItemsUpdated []string
		}
	}
	if err := bobConn.ReadJSON(&bobEvt); err != nil || bobEvt.MessageType != "LibraryChanged" {
		t.Fatalf("bob did not receive allowed LibraryChanged: %+v err=%v", bobEvt, err)
	}
	movieLibEmbyID := env.h.idMap.ToEmbyID(env.movieLibID)
	if len(bobEvt.Data.ItemsUpdated) != 1 || bobEvt.Data.ItemsUpdated[0] != movieLibEmbyID {
		t.Fatalf("bob received unexpected library event (possible leak): %+v", bobEvt.Data)
	}
}
