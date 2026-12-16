package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/service"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func TestJavBrowserBatchListingAndWriteGuard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "batch.sqlite")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = model.AutoMigrateLite(db, false); err != nil {
		t.Fatal(err)
	}
	create := func(item any) {
		t.Helper()
		if err := db.Create(item).Error; err != nil {
			t.Fatal(err)
		}
	}
	create(&model.Library{ID: "jav", Name: "Jav", ContentMode: "jav", AllowAdultContent: true})
	create(&model.Library{ID: "other", Name: "Other", ContentMode: "standard"})
	create(&model.Media{ID: "m01", LibraryID: "jav", FilePath: "/demo/TST-101.mp4", Title: "Keep this", Overview: "Keep overview"})
	create(&model.Media{ID: "m02", LibraryID: "jav", FilePath: "/demo/TST-102.mp4", Title: "Done", ScrapeStatus: "scraped"})
	create(&model.Media{ID: "m03", LibraryID: "jav", FilePath: "/demo/Unknown.mp4", Title: "Unknown"})
	create(&model.Media{ID: "m04", LibraryID: "other", FilePath: "/demo/TST-104.mp4", Title: "Other"})
	create(&model.Media{ID: "m05", LibraryID: "jav", FilePath: "/demo/TST-105.mp4", Title: "Ignored"})
	create(&model.JavWorkFile{LibraryID: "jav", MediaID: "m05", Ignored: true})
	create(&model.Media{ID: "m06", LibraryID: "jav", FilePath: "/demo/TST-106.mp4", Num: "TST-999", Title: "Conflicting code"})
	cfg := &config.Config{}
	logger := zap.NewNop().Sugar()
	commit := service.NewJavCommitService(db, cfg, nil, nil, service.NewNFOService(logger), logger)
	h := &JavHandler{db: db, commit: commit}
	router := gin.New()
	router.GET("/status", h.BrowserStatus)
	router.POST("/import", h.BrowserBatchImport)
	call := func(method, uri string, payload []byte, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, uri, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, uri, res.Code, want, res.Body)
		}
		return res
	}
	list := call(http.MethodGet, "/status?batch=1", nil, 200)
	// The raw API uses snake case; also ensure no local paths escape this endpoint.
	if bytes.Contains(list.Body.Bytes(), []byte("/demo/")) {
		t.Fatal("local path exposed")
	}
	var raw struct {
		Data         []map[string]any
		BatchVersion int `json:"batch_version"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if raw.BatchVersion != 1 || len(raw.Data) != 3 || raw.Data[0]["media_id"] != "m01" ||
		raw.Data[0]["code"] != "TST-101" || raw.Data[1]["code"] != "" || raw.Data[2]["code"] != "" {
		t.Fatalf("unexpected backlog %s", list.Body)
	}
	write := func(code, sourceCode string, revision int, status int) {
		data, _ := json.Marshal(map[string]any{"media_id": "m01", "mode": "replace", "batch_code": code, "batch_revision": revision,
			"metadata": map[string]any{"source": "javdb", "code": sourceCode, "title": "Must not overwrite", "plot": "Must not overwrite", "studio": "Synthetic Studio"}})
		call(http.MethodPost, "/import", data, status)
	}
	write("TST-101", "TST-1019", 0, 400)
	write("TST-1019", "TST-1019", 0, 409)
	write("TST-101", "TST-101", 1, 409)
	write("TST-101", "TST-101", 0, 200)
	write("TST-101", "TST-101", 0, 409)
	var media model.Media
	if err := db.First(&media, "id = ?", "m01").Error; err != nil {
		t.Fatal(err)
	}
	if media.Title != "Keep this" || media.Overview != "Keep overview" || media.Studio != "Synthetic Studio" ||
		media.MetadataRevision != 1 || media.ScrapeStatus != "scraped" {
		t.Fatalf("bad merged media: %+v", media)
	}
}
