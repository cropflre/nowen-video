package handler

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/nowen-video/nowen-video/internal/middleware"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestLibraryHealthReadOnly(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Library{}, &model.Media{}, &model.Series{}, &model.MovieCollection{}))
	require.NoError(t, db.Create(&model.MovieCollection{ID: "exists", Name: "Valid collection"}).Error)
	for i := 0; i < 22; i++ {
		id := fmt.Sprintf("movie-%02d", i)
		m := model.Media{ID: id, FilePath: "/fixture/" + id, LibraryID: "one", Title: id, MediaType: "movie", ScrapeStatus: "pending"}
		if i == 1 {
			m.OrigTitle = "Example｜已有中文片名"
			m.CollectionID = "missing"
		}
		if i == 2 {
			m.CollectionID = "exists"
		}
		require.NoError(t, db.Create(&m).Error)
	}
	require.NoError(t, db.Create(&model.Media{ID: "ep", FilePath: "/fixture/ep", LibraryID: "one", Title: "Episode", MediaType: "episode"}).Error)
	require.NoError(t, db.Create(&model.Media{ID: "other", FilePath: "/fixture/other", LibraryID: "two", Title: "已完成", Year: 2024, PosterPath: "/poster", ScrapeStatus: "manual"}).Error)
	deleted := model.Media{ID: "deleted", FilePath: "/fixture/deleted", LibraryID: "one", Title: "Deleted"}
	require.NoError(t, db.Create(&deleted).Error)
	require.NoError(t, db.Delete(&deleted).Error)
	require.NoError(t, db.Create(&model.Series{ID: "series", LibraryID: "one", FolderPath: "/fixture/series", Title: "テレビ", Year: 2025, EpisodeCount: 1, ScrapeStatus: "partial"}).Error)

	h := AdminHandler{db: db}
	r := gin.New()
	r.GET("/api/admin/library-health", func(c *gin.Context) {
		c.Set("role", c.GetHeader("X-Fixture-Role"))
	}, middleware.AdminOnly(), h.LibraryHealth)
	type response struct {
		Data    []libraryHealthItem        `json:"data"`
		Counts  map[libraryHealthIssue]int `json:"counts"`
		Total   int                        `json:"total"`
		Checked int                        `json:"checked"`
	}
	get := func(query, role string, code int) response {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/admin/library-health"+query, nil)
		req.Header.Set("X-Fixture-Role", role)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, code, w.Code, w.Body.String())
		var out response
		if code == 200 {
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
			require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
			require.False(t, strings.Contains(w.Body.String(), "/fixture/"))
		}
		return out
	}
	get("", "user", 403)
	get("?issue=unexpected", "admin", 400)
	get("?page=0", "admin", 400)
	one := get("?library_id=one&issue=missing_year", "admin", 200)
	require.Equal(t, 23, one.Checked)
	require.Equal(t, 22, one.Total)
	require.Equal(t, 22, one.Counts[healthTitle])
	require.Equal(t, 1, one.Counts[healthCollection])
	require.Len(t, one.Data, 20)
	require.Equal(t, "已有中文片名", one.Data[1].Title)
	two := get("?library_id=one&issue=missing_year&page=2", "admin", 200)
	require.Len(t, two.Data, 2)
	require.Equal(t, "movie-20", two.Data[0].ID)
	broken := get("?issue=broken_collection", "admin", 200)
	require.Equal(t, 24, broken.Checked)
	require.Len(t, broken.Data, 1)
	require.Equal(t, "movie-01", broken.Data[0].ID)
	require.Empty(t, get("?library_id=two", "admin", 200).Data)
	require.Equal(t, 23, get("?issue=incomplete_metadata", "admin", 200).Total)
	var stored model.Media
	require.NoError(t, db.First(&stored, "id = ?", "movie-01").Error)
	require.Equal(t, "missing", stored.CollectionID)
	require.Zero(t, stored.Year)
}
