package emby

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/golang-jwt/jwt/v5"
	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/middleware"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"github.com/nowen-video/nowen-video/internal/service"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func newCompatEndpointTestRouter(t *testing.T) (*gin.Engine, *Handler, *gorm.DB, string) {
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
	if err := db.AutoMigrate(&model.User{}, &model.Library{}, &model.Media{}, &model.Series{}, &model.UserPermission{}, &model.WatchHistory{}, &model.Favorite{}, &model.MediaPerson{}); err != nil {
		t.Fatal(err)
	}
	fixtures := []interface{}{
		&model.User{ID: "compat-user", Username: "compat-user", Password: "unused", Role: "user"},
		&model.Library{ID: "compat-library", Name: "Compatibility Library", Path: "/media", Type: "movie"},
		&model.Media{ID: "compat-movie", LibraryID: "compat-library", Title: "Compat Movie", FilePath: "/media/movie.mp4", MediaType: "movie", Year: 2025, Genres: "Drama", MPAA: "PG"},
		&model.Series{ID: "compat-series", LibraryID: "compat-library", Title: "Compat Series", FolderPath: "/media/series", Year: 2024},
	}
	for _, fixture := range fixtures {
		if err := db.Create(fixture).Error; err != nil {
			t.Fatal(err)
		}
	}
	cfg := &config.Config{}
	cfg.Secrets.JWTSecret = "compat-endpoint-test-secret"
	cfg.Emby.EnableWebSocket = true
	repos := repository.NewRepositories(db)
	logger := zap.NewNop().Sugar()
	auth := service.NewAuthService(repos.User, repos.InviteCode, repos.LoginLog, repos.AuditLog, cfg, logger)
	h := NewHandler(cfg, logger, auth, nil, repos)
	r := gin.New()
	RegisterRoutes(r, h, cfg.Secrets.JWTSecret)
	r.NoRoute(func(c *gin.Context) { c.Data(200, "text/html", []byte("SPA fallback")) })
	claims := middleware.Claims{
		UserID: "compat-user", Username: "compat-user", Role: "user",
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(cfg.Secrets.JWTSecret))
	if err != nil {
		t.Fatal(err)
	}
	return r, h, db, token
}

func compatEndpointRequest(r *gin.Engine, method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("X-Emby-Token", token)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Emby-Authorization", `MediaBrowser Client="Hills", DeviceId="compat-device"`)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestCompatClientStartupEndpoints(t *testing.T) {
	r, h, _, token := newCompatEndpointTestRouter(t)
	for _, prefix := range []string{"", "/emby"} {
		for _, path := range []string{"/Sessions/Capabilities", "/Sessions/Capabilities/Full", "/sessions/capabilities/full"} {
			w := compatEndpointRequest(r, http.MethodPost, prefix+path, token,
				`{"DeviceProfile":{"DirectPlayProfiles":[{"Container":"mkv","VideoCodec":"hevc"}]}}`)
			if w.Code != http.StatusNoContent || w.Body.Len() != 0 {
				t.Fatalf("capability handshake %s: status=%d body=%s", prefix+path, w.Code, w.Body)
			}
		}
		for _, path := range []string{"/Search/Hints?SearchTerm=Compat", "/Items/Filters", "/Items/Filters2", "/Library/VirtualFolders"} {
			w := compatEndpointRequest(r, http.MethodGet, prefix+path, token, "")
			if w.Code != http.StatusOK || !json.Valid(w.Body.Bytes()) {
				t.Fatalf("startup endpoint %s returned %d: %s", prefix+path, w.Code, w.Body)
			}
			unauthorized := compatEndpointRequest(r, http.MethodGet, prefix+path, "", "")
			if unauthorized.Code != http.StatusUnauthorized || !json.Valid(unauthorized.Body.Bytes()) {
				t.Fatalf("startup endpoint %s must require authentication", prefix+path)
			}
		}
	}
	caps, ok := h.caps.get("compat-device")
	if !ok || caps.DeviceProfile == nil || len(caps.DeviceProfile.DirectPlayProfiles) != 1 {
		t.Fatal("client capabilities were not recorded")
	}
	w := compatEndpointRequest(r, http.MethodGet, "/Search/Hints?SearchTerm=Compat", token, "")
	var result SearchHintResult
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	types := map[string]bool{}
	for _, hint := range result.SearchHints {
		types[hint.Type] = true
		if hint.Id == "" || hint.ItemId != hint.Id {
			t.Fatalf("search hint has an invalid client ID: %+v", hint)
		}
	}
	if !types["Movie"] || !types["Series"] {
		t.Fatalf("search did not include both media kinds: %+v", result)
	}
}

func TestCompatEndpointsRejectRevokedAndDisabledUsers(t *testing.T) {
	for _, condition := range []string{"revoked", "disabled", "deleted"} {
		t.Run(condition, func(t *testing.T) {
			r, _, db, token := newCompatEndpointTestRouter(t)
			switch condition {
			case "revoked":
				if err := db.Model(&model.User{}).Where("id = ?", "compat-user").Update("token_version", 1).Error; err != nil {
					t.Fatal(err)
				}
			case "disabled":
				if err := db.Model(&model.User{}).Where("id = ?", "compat-user").Update("disabled", true).Error; err != nil {
					t.Fatal(err)
				}
			case "deleted":
				if err := db.Where("id = ?", "compat-user").Delete(&model.User{}).Error; err != nil {
					t.Fatal(err)
				}
			}
			for _, path := range []string{"/Items/Filters", "/emby/Search/Hints", "/socket", "/emby/embywebsocket"} {
				w := compatEndpointRequest(r, http.MethodGet, path, token, "")
				if w.Code != http.StatusUnauthorized {
					t.Fatalf("%s user reached %s: status=%d body=%s", condition, path, w.Code, w.Body)
				}
			}
		})
	}
}

func TestCompatLibraryVisibility(t *testing.T) {
	r, h, db, token := newCompatEndpointTestRouter(t)
	for _, row := range []any{
		&model.UserPermission{UserID: "compat-user", AllowedLibraries: "compat-library"},
		&model.Library{ID: "secret", Name: "Secret Library", Path: "/secret"},
		&model.Series{ID: "secret-show", LibraryID: "secret", Title: "Secret Show", FolderPath: "/secret/show", EpisodeCount: 1},
		&model.Media{ID: "secret-ep", LibraryID: "secret", MediaType: "episode", SeriesID: "secret-show", Title: "Secret Episode", FilePath: "/secret/1.mp4"},
		&model.Media{ID: "visible-ep", LibraryID: "compat-library", MediaType: "episode", SeriesID: "compat-series", Title: "Visible Episode", FilePath: "/media/1.mp4"},
		&model.Media{ID: "merged-ep", LibraryID: "secret", MediaType: "episode", SeriesID: "compat-series", Title: "Secret Merged", FilePath: "/secret/2.mp4"},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	show := h.idMap.ToEmbyID("secret-show")
	ep := h.idMap.ToEmbyID("secret-ep")
	for _, prefix := range []string{"", "/emby"} {
		for path, want := range map[string]string{
			"/Users/Me": `"EnableAllFolders":false`, "/Users/other/Views": "Compatibility Library",
			"/Library/VirtualFolders": "Compatibility Library", "/Library/MediaFolders": "Compatibility Library",
			"/Items?IncludeItemTypes=Movie,Series,Episode":              "Visible Episode",
			"/Items?ParentId=" + show:                                   `"TotalRecordCount":0`,
			"/Search/Hints?SearchTerm=Secret":                           `"TotalRecordCount":0`,
			"/Shows/" + h.idMap.ToEmbyID("compat-series") + "/Episodes": "Visible Episode",
		} {
			resp := compatEndpointRequest(r, http.MethodGet, prefix+path, token, "")
			if resp.Code != 200 || strings.Contains(resp.Body.String(), "Secret") || !strings.Contains(resp.Body.String(), want) {
				t.Errorf("%s -> %d %.400s", prefix+path, resp.Code, resp.Body.String())
			}
		}
		for _, path := range []string{"/Shows/" + show + "/Episodes", "/Shows/" + show + "/Seasons", "/Items/" + ep, "/Items/" + ep + "/PlaybackInfo", "/Items/" + ep + "/Images/Primary", "/Videos/" + ep + "/stream"} {
			resp := compatEndpointRequest(r, http.MethodGet, prefix+path, token, "")
			if resp.Code != 404 {
				t.Errorf("%s -> %d", prefix+path, resp.Code)
			}
		}
	}
}
