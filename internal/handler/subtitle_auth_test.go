package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/middleware"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/service"
	"go.uber.org/zap"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIsExternalSubtitleForMedia(t *testing.T) {
	root := t.TempDir()
	media := filepath.Join(root, "Movie.mkv")
	for _, name := range []string{"Movie.mkv", "Movie.zh.srt", "Movie2.mkv", "Movie2.srt", "Movie.2.mkv", "Movie.2.srt", "Other.zh.srt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name string
		want bool
	}{{"Movie.zh.srt", true}, {"Movie2.srt", false}, {"Movie.2.srt", false}, {"Other.zh.srt", false}} {
		if got := isExternalSubtitleForMedia(media, filepath.Join(root, tc.name), root); got != tc.want {
			t.Errorf("%s got %v want %v", tc.name, got, tc.want)
		}
	}
	if err := os.Symlink(filepath.Join(root, "Other.zh.srt"), filepath.Join(root, "Movie.en.srt")); err == nil && isExternalSubtitleForMedia(media, filepath.Join(root, "Movie.en.srt"), root) {
		t.Fatal("accepted linked subtitle")
	}
}

func TestProtectedSubtitleHTTPIsolation(t *testing.T) {
	db, repos, perm := childFixture(t)
	root := t.TempDir()
	cfg := &config.Config{}
	cfg.Cache.CacheDir = filepath.Join(root, "cache")
	logger := zap.NewNop().Sugar()
	h := &SubtitleHandler{scanner: service.NewScannerService(repos.Media, repos.Series, cfg, logger), streamService: service.NewStreamService(repos.Media, repos.Series, nil, cfg, logger), logger: logger}
	paths := map[string]string{}
	for _, id := range []string{"safe", "DO_NOT_LEAK_PRIVATE", "DO_NOT_LEAK_ADULT"} {
		dir := filepath.Join(root, id)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		media := filepath.Join(dir, "Movie.mkv")
		sub := filepath.Join(dir, "Movie.zh.vtt")
		for _, p := range []string{media, sub} {
			if err := os.WriteFile(p, []byte(id), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.Model(&model.Media{}).Where("id = ?", id).Updates(map[string]interface{}{"file_path": media, "subtitle_paths": sub}).Error; err != nil {
			t.Fatal(err)
		}
		paths[id] = sub
	}
	normal := &model.User{ID: "ordinary", Username: "ordinary", Password: "hash", Role: "user"}
	if err := db.Create(normal).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.UserPermission{UserID: normal.ID, AllowedLibraries: "kids"}).Error; err != nil {
		t.Fatal(err)
	}
	var child model.User
	if err := db.First(&child, "id = ?", "child").Error; err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	auth := service.NewAuthService(repos.User, repos.InviteCode, repos.LoginLog, repos.AuditLog, cfg, logger)
	g := r.Group("/api", middleware.JWTAuthWithValidator(childTestSecret, auth.ValidateTokenVersion), ChildAccessGate(db))
	g.GET("/subtitle/external", MediaPermissionGuard(perm, repos.Media, "id"), h.ServeExternal)
	for _, u := range []*model.User{normal, &child} {
		token := childToken(t, u)
		request := func(id, path string) (int, string, string) {
			rec := performChildRequest(t, r, http.MethodGet, "/api/subtitle/external?media_id="+url.QueryEscape(id)+"&path="+url.QueryEscape(path), token, "")
			return rec.Code, rec.Body.String(), rec.Header().Get("Cache-Control")
		}
		code, body, header := request("safe", paths["safe"])
		if code != 200 || body != "safe" || header != "private, no-store" {
			t.Fatalf("%s allowed subtitle %d %q %q", u.ID, code, body, header)
		}
		for _, id := range []string{"DO_NOT_LEAK_PRIVATE", "DO_NOT_LEAK_ADULT"} {
			code, body, _ = request("safe", paths[id])
			if code < 400 || strings.Contains(body, id) {
				t.Fatalf("%s cross media read %d %q", u.ID, code, body)
			}
		}
		code, _, _ = request("DO_NOT_LEAK_PRIVATE", paths["DO_NOT_LEAK_PRIVATE"])
		if code < 400 {
			t.Fatalf("%s restricted library allowed", u.ID)
		}
	}
}
