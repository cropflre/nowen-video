package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/middleware"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/service"
	"go.uber.org/zap"
)

// Exercise the production handlers with an ordinary user, including records
// saved before a library was removed from their allowlist.
func TestLibraryAccessForNonChild(t *testing.T) {
	db, repos, permissions := childFixture(t)
	create := func(row any) {
		t.Helper()
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	viewer := &model.User{ID: "viewer", Username: "viewer", Role: "user", Password: "hash"}
	create(viewer)
	create(&model.Library{ID: "shared", Name: "Shared", Path: "/shared"})
	create(&model.Library{ID: "other", Name: "Other", Path: "/other"})
	create(&model.UserPermission{UserID: viewer.ID, AllowedLibraries: " shared, other "})
	create(&model.UserPermission{UserID: "parent", AllowedLibraries: "shared"})
	create(&model.Series{ID: "show", Title: "Public show", FolderPath: "/shared/show", LibraryID: "shared", EpisodeCount: 3, SeasonCount: 2})
	create(&model.Series{ID: "hidden-show", Title: "Hidden show", FolderPath: "/private/show", LibraryID: "private", EpisodeCount: 1})
	create(&model.MovieCollection{ID: "group", Name: "Public group", MediaCount: 2, PosterPath: "/hidden.jpg"})
	create(&model.MovieCollection{ID: "hidden-group", Name: "Hidden group", MediaCount: 1})
	create(&model.Person{ID: "person", Name: "Public actor"})
	create(&model.Person{ID: "private-person", Name: "Hidden actor"})
	create(&model.MediaPerson{PersonID: "private-person", MediaID: "hidden-ep", Role: "actor"})
	create(&model.Playlist{ID: "list", Name: "My list", UserID: viewer.ID})
	for _, m := range []model.Media{
		{ID: "film", LibraryID: "other", Title: "Public film", MediaType: "movie", CollectionID: "group", Genres: "A,B", Year: 2020},
		{ID: "hidden-film", LibraryID: "private", Title: "Hidden film", MediaType: "movie", CollectionID: "group", Genres: "B", DuplicateOf: "film", Year: 2021, PosterPath: "/hidden.jpg"},
		{ID: "hidden-other", LibraryID: "private", Title: "Hidden other", MediaType: "movie", CollectionID: "hidden-group", Genres: "B"},
		{ID: "one", LibraryID: "shared", Title: "Public one", MediaType: "episode", SeriesID: "show", SeasonNum: 1, EpisodeNum: 1, Genres: "B"},
		{ID: "hidden-two", LibraryID: "private", Title: "Hidden two", MediaType: "episode", SeriesID: "show", SeasonNum: 1, EpisodeNum: 2},
		{ID: "three", LibraryID: "shared", Title: "Public three", MediaType: "episode", SeriesID: "show", SeasonNum: 1, EpisodeNum: 3},
		{ID: "hidden-ep", LibraryID: "private", Title: "Hidden episode", MediaType: "episode", SeriesID: "hidden-show", SeasonNum: 1, EpisodeNum: 1},
		{ID: "hidden-parent", LibraryID: "shared", Title: "Hidden parent", MediaType: "episode", SeriesID: "hidden-show"},
	} {
		m.FilePath = "/" + m.ID + ".mp4"
		create(&m)
		if m.ID == "one" {
			create(&model.WatchHistory{UserID: viewer.ID, MediaID: m.ID, Position: 1, Duration: 100})
		}
		if m.ID == "film" || m.ID == "hidden-ep" {
			create(&model.Favorite{UserID: viewer.ID, MediaID: m.ID})
			create(&model.WatchHistory{UserID: viewer.ID, MediaID: m.ID, Position: 1, Duration: 100})
			create(&model.Bookmark{UserID: viewer.ID, MediaID: m.ID, Title: m.Title})
			create(&model.PlaylistItem{PlaylistID: "list", MediaID: m.ID})
			create(&model.PlaybackStats{UserID: viewer.ID, MediaID: m.ID, WatchMinutes: 3})
			create(&model.MediaPerson{PersonID: "person", MediaID: m.ID, SeriesID: m.SeriesID, Role: "actor"})
		}
	}

	if err := repos.RecommendCache.Set(viewer.ID, `[{"media":{"id":"hidden-ep","title":"Hidden episode"}}]`, 30); err != nil {
		t.Fatal(err)
	}
	logger := zap.NewNop().Sugar()
	cfg := &config.Config{}
	svc := &service.Services{
		Auth:       service.NewAuthService(repos.User, nil, nil, nil, cfg, logger),
		Permission: permissions,
		Library:    service.NewLibraryService(repos.Library, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, cfg, nil, nil, logger),
		Media:      service.NewMediaService(repos.Media, repos.Series, repos.WatchHistory, repos.Favorite, repos.Library, repos.PlaybackStats, cfg, logger),
		Series:     service.NewSeriesService(repos.Series, repos.Media, logger),
		Recommend:  service.NewRecommendService(repos.Media, repos.Series, repos.WatchHistory, repos.Favorite, repos.RecommendCache, logger),
		Collection: service.NewCollectionService(repos.MovieCollection, repos.Media, logger),
		Playlist:   service.NewPlaylistService(repos.Playlist, logger),
		Bookmark:   service.NewBookmarkService(repos.Bookmark, repos.Media, logger),
		Stats:      service.NewStatsService(repos.PlaybackStats, repos.Media, logger),
	}
	h := NewLiteHandlers(svc, repos, cfg, logger)
	r := gin.New()
	api := r.Group("/api", middleware.JWTAuthWithValidator(childTestSecret, svc.Auth.ValidateTokenVersion), ChildAccessGate(db))
	for path, handler := range map[string]gin.HandlerFunc{
		"/libraries":                  h.Library.List,
		"/media":                      h.Media.List,
		"/media/mixed":                h.Media.ListMixed,
		"/media/aggregated":           h.Media.ListAggregated,
		"/media/recent":               h.Media.Recent,
		"/media/recent/mixed":         h.Media.RecentMixed,
		"/media/recent/aggregated":    h.Media.RecentAggregated,
		"/media/continue":             h.Media.Continue,
		"/media/:id":                  h.Media.Detail,
		"/media/:id/versions":         h.Media.Versions,
		"/series":                     h.Series.List,
		"/series/:id":                 h.Series.Detail,
		"/series/:id/seasons":         h.Series.Seasons,
		"/series/:id/seasons/:season": h.Series.SeasonEpisodes,
		"/series/:id/next":            h.Series.NextEpisode,
		"/series/:id/poster":          h.Series.Poster,
		"/search":                     h.Media.Search,
		"/search/advanced":            h.Media.SearchAdvanced,
		"/search/mixed":               h.Media.SearchMixed,
		"/users/me/favorites":         h.User.Favorites,
		"/users/me/history":           h.User.History,
		"/recommend":                  h.Recommend.GetRecommendations,
		"/recommend/similar/:mediaId": h.Recommend.GetSimilarMedia,
		"/collections":                h.Collection.ListCollections,
		"/collections/search":         h.Collection.SearchCollections,
		"/collections/:id":            h.Collection.GetCollectionDetail,
		"/media/:id/collection":       h.Collection.GetMediaCollection,
		"/playlists":                  h.Playlist.List,
		"/playlists/:id":              h.Playlist.Detail,
		"/bookmarks":                  h.Bookmark.ListByUser,
		"/persons/:id/media":          h.Media.GetPersonMedia,
		"/persons/:id":                h.Media.GetPersonDetail,
		"/stats/me":                   h.Stats.GetUserStats,
		"/stats/most-watched":         h.Stats.GetMostWatched,
	} {
		api.GET(path, handler)
	}
	token := childToken(t, viewer)
	for path, want := range map[string]string{
		"/libraries":                                "Shared",
		"/media?size=1":                             `"total":3`,
		"/media/mixed?size=1":                       `"total":2`,
		"/media/aggregated":                         "Public film",
		"/media/recent":                             "Public film",
		"/media/recent/mixed":                       "Public show",
		"/media/recent/aggregated":                  "Public show",
		"/media/continue":                           "Public film",
		"/media/one":                                `"episode_count":2`,
		"/media/film/versions":                      `"total":1`,
		"/series":                                   `"episode_count":2`,
		"/series?size=1":                            `"total":1`,
		"/series/show":                              `"episode_count":2`,
		"/series/show/seasons":                      "Public one",
		"/series/show/seasons/1":                    "Public three",
		"/series/show/next?season=1&episode=1":      "Public three",
		"/search?q=Hidden":                          `"total":0`,
		"/search/advanced?q=Public&type=movie":      "Public film",
		"/search/mixed?q=Hidden":                    `"series_total":0`,
		"/users/me/favorites":                       `"total":1`,
		"/users/me/history":                         `"total":2`,
		"/users/me/history?size=5":                  `"episode_count":2`,
		"/recommend":                                `"data"`,
		"/recommend/similar/film":                   "Public show",
		"/collections":                              `"total":1`,
		"/collections?scope=library":                `"library_id":"other"`,
		"/collections?scope=library&keyword=Public": `"total":1`,
		"/collections/search?keyword=group":         "Public group",
		"/collections/group":                        `"media_count":1`,
		"/media/film/collection":                    "Public film",
		"/playlists":                                "Public film",
		"/playlists/list":                           "Public film",
		"/bookmarks":                                `"total":1`,
		"/persons/person/media":                     "Public film",
		"/persons/search?q=actor":                   "Public actor",
		"/stats/me":                                 "Public film",
	} {
		t.Run(path, func(t *testing.T) {
			resp := performChildRequest(t, r, "GET", "/api"+path, token, "")
			body := resp.Body.String()
			if resp.Code != 200 || strings.Contains(strings.ToLower(body), "hidden") || strings.Contains(body, "DO_NOT_LEAK") || !strings.Contains(body, want) {
				t.Fatalf("want %s, got %d %.500s", want, resp.Code, body)
			}
			if resp.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatal("response is cacheable")
			}
		})
	}
	t.Run("watch ranking paginates only visible titles and aggregates series", func(t *testing.T) {
		for _, id := range []string{"one", "three", "hidden-two"} {
			create(&model.PlaybackStats{UserID: viewer.ID, MediaID: id, WatchMinutes: 2})
		}
		for _, tc := range []struct {
			query, want, page string
		}{
			{"?page=1&size=1", "Public show", "1"},
			{"?page=2&size=1", "Public film", "2"},
			{"?page=99&size=1", "Public film", "2"},
		} {
			resp := performChildRequest(t, r, "GET", "/api/stats/most-watched"+tc.query, token, "")
			body := resp.Body.String()
			if resp.Code != http.StatusOK || !strings.Contains(body, tc.want) || !strings.Contains(body, `"total":2`) ||
				!strings.Contains(body, `"page":`+tc.page) || strings.Contains(body, "Hidden") {
				t.Fatalf("unexpected ranking for %s: %d %s", tc.query, resp.Code, body)
			}
			if resp.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatal("ranking response is cacheable")
			}
		}
		resp := performChildRequest(t, r, "GET", "/api/stats/most-watched?size=49", token, "")
		if resp.Code != http.StatusBadRequest {
			t.Fatalf("oversized page accepted: %d", resp.Code)
		}
	})
	for _, path := range []string{"/series/hidden-show", "/series/hidden-show/seasons", "/series/hidden-show/seasons/1", "/series/hidden-show/next", "/series/hidden-show/poster", "/media/hidden-ep", "/media/hidden-parent", "/recommend/similar/hidden-film", "/collections/hidden-group", "/media/mixed?library_id=private", "/series?library_id=private"} {
		resp := performChildRequest(t, r, "GET", "/api"+path, token, "")
		if resp.Code != http.StatusForbidden && resp.Code != http.StatusNotFound {
			t.Errorf("%s returned %d", path, resp.Code)
		}
	}
	for _, id := range []string{"parent", "unrestricted"} {
		if id == "unrestricted" {
			create(&model.User{ID: id, Username: id, Role: "user", Password: "hash"})
		}
		user, _ := repos.User.FindByID(id)
		resp := performChildRequest(t, r, "GET", "/api/series/hidden-show", childToken(t, user), "")
		if resp.Code != 200 || !strings.Contains(resp.Body.String(), "Hidden episode") {
			t.Errorf("%s cannot see full catalog", id)
		}
	}
	t.Run("collection membership is scoped to the requested library", func(t *testing.T) {
		create(&model.Media{ID: "shared-film", LibraryID: "shared", Title: "Shared series film",
			FilePath: "/shared-series-film.mp4", MediaType: "movie", CollectionID: "group", Year: 2019})
		for _, tc := range []struct {
			path, include, exclude string
			status                 int
		}{
			{"/collections?library_id=shared", `"media_count":1`, "Hidden", http.StatusOK},
			{"/collections?library_id=other", `"year_range":"2020"`, "2019", http.StatusOK},
			{"/collections/group?library_id=shared", "Shared series film", "Public film", http.StatusOK},
			{"/collections/group?library_id=other", "Public film", "Shared series film", http.StatusOK},
			{"/collections/hidden-group?library_id=shared", "", "Hidden", http.StatusNotFound},
			{"/collections?library_id=private", "", "Hidden", http.StatusForbidden},
			{"/collections/group?library_id=private", "", "Hidden", http.StatusForbidden},
		} {
			resp := performChildRequest(t, r, "GET", "/api"+tc.path, token, "")
			body := resp.Body.String()
			if resp.Code != tc.status || !strings.Contains(body, tc.include) || strings.Contains(body, tc.exclude) {
				t.Fatalf("%s: want status %d, inclusion %q, exclusion %q; got %d %.700s",
					tc.path, tc.status, tc.include, tc.exclude, resp.Code, body)
			}
		}
	})
	t.Run("Chinese collection alias requires agreement inside the visible library", func(t *testing.T) {
		create(&model.MovieCollection{ID: "pony", Name: "Moon Pony", MediaCount: 3, AutoMatched: true})
		create(&model.Media{ID: "pony-a", LibraryID: "shared", Title: "Moon Pony 1", OrigTitle: "月光小马1",
			FilePath: "/pony-a.mp4", MediaType: "movie", CollectionID: "pony"})
		create(&model.Media{ID: "pony-b", LibraryID: "shared", Title: "Moon Pony 2", OrigTitle: "月光小马2",
			FilePath: "/pony-b.mp4", MediaType: "movie", CollectionID: "pony"})
		create(&model.Media{ID: "pony-private", LibraryID: "private", Title: "Moon Pony 3", OrigTitle: "隐藏异名3",
			FilePath: "/pony-private.mp4", MediaType: "movie", CollectionID: "pony"})
		for _, endpoint := range []string{"/collections?library_id=shared", "/collections", "/collections/pony?library_id=shared", "/collections/search?keyword=Moon", "/media/pony-a/collection"} {
			resp := performChildRequest(t, r, "GET", "/api"+endpoint, token, "")
			body := resp.Body.String()
			if resp.Code != http.StatusOK || !strings.Contains(body, `"name":"Moon Pony"`) || !strings.Contains(body, `"name_zh":"月光小马"`) || strings.Contains(body, "隐藏异名") {
				t.Fatalf("%s: %d %s", endpoint, resp.Code, body)
			}
		}
		create(&model.Media{ID: "pony-other", LibraryID: "other", Title: "Moon Pony 4", OrigTitle: "月光小马4",
			FilePath: "/pony-other.mp4", MediaType: "movie", CollectionID: "pony"})
		for _, endpoint := range []string{"/collections?library_id=other", "/collections/pony?library_id=other"} {
			resp := performChildRequest(t, r, "GET", "/api"+endpoint, token, "")
			if resp.Code != http.StatusOK || !strings.Contains(resp.Body.String(), "Moon Pony") || strings.Contains(resp.Body.String(), "name_zh") {
				t.Fatalf("%s: %d %s", endpoint, resp.Code, resp.Body)
			}
		}
	})

	// Removing a library invalidates the session. Its saved entries should
	// disappear after login even though the same user still owns them.
	if err := permissions.UpdateUserPermission(viewer.ID, "shared", "NC-17", 0); err != nil {
		t.Fatal(err)
	}
	if resp := performChildRequest(t, r, "GET", "/api/media/mixed", token, ""); resp.Code != http.StatusUnauthorized {
		t.Fatal("old session remained active")
	}
	viewer, _ = repos.User.FindByID(viewer.ID)
	token = childToken(t, viewer)
	for _, path := range []string{"/media/mixed", "/users/me/history", "/users/me/favorites", "/playlists/list", "/recommend"} {
		resp := performChildRequest(t, r, "GET", "/api"+path, token, "")
		if resp.Code != http.StatusOK || strings.Contains(resp.Body.String(), "Public film") {
			t.Fatalf("%s still exposes a revoked library: %.300s", path, resp.Body.String())
		}
	}
	if err := permissions.UpdateUserPermission(viewer.ID, " , ", "NC-17", 0); err != nil {
		t.Fatal(err)
	}
	viewer, _ = repos.User.FindByID(viewer.ID)
	resp := performChildRequest(t, r, "GET", "/api/media/mixed", childToken(t, viewer), "")
	var empty struct {
		Total int
		Data  []any
	}
	if resp.Code != 200 || json.Unmarshal(resp.Body.Bytes(), &empty) != nil || empty.Total != 0 || len(empty.Data) != 0 {
		t.Fatal("malformed allowlist opened catalog")
	}
}

func TestLibraryAccessSocket(t *testing.T) {
	db, repos, _ := childFixture(t)
	adult := &model.User{ID: "viewer", Username: "viewer", Password: "hash", Role: "user"}
	if err := db.Create(adult).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.UserPermission{UserID: adult.ID, AllowedLibraries: "kids"}).Error; err != nil {
		t.Fatal(err)
	}
	logger := zap.NewNop().Sugar()
	hub := service.NewWSHub(logger)
	go hub.Run()
	ws := &WSHandler{hub: hub, users: service.NewUserService(repos.User, nil, nil, logger), logger: logger}
	r := gin.New()
	r.GET("/api/ws", middleware.JWTAuth(childTestSecret), ChildAccessGate(db), ws.HandleWebSocket)
	server := httptest.NewServer(r)
	defer server.Close()
	headers := http.Header{"Authorization": []string{"Bearer " + childToken(t, adult)}}
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/api/ws", headers)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	deadline := time.Now().Add(2 * time.Second)
	for hub.ClientCount() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	hub.BroadcastEvent(service.EventScrapeProgress, service.ScrapeProgressData{LibraryID: "private", MediaTitle: "Hidden"})
	hub.BroadcastEvent(service.EventScanCompleted, service.ScanProgressData{LibraryID: "kids", LibraryName: "Visible"})
	hub.BroadcastEvent(service.EventTranscodeStarted, service.TranscodeProgressData{MediaID: "DO_NOT_LEAK_PRIVATE", Title: "Hidden"})
	hub.BroadcastEvent(service.EventTranscodeCompleted, service.TranscodeProgressData{MediaID: "safe", Title: "Allowed"})
	conn.SetReadDeadline(deadline)
	var received string
	for !strings.Contains(received, "Allowed") {
		_, message, err := conn.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		received += string(message)
	}
	if !strings.Contains(received, "Visible") || strings.Contains(received, "Hidden") {
		t.Fatal(received)
	}
}
