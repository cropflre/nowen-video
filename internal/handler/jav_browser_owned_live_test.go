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
	"github.com/nowen-video/nowen-video/internal/model"
	"gorm.io/gorm"
)

func TestJavBrowserOwnedLiveRequiresActiveMedia(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "ltx.sqlite")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Library{}, &model.Media{}, &model.JavWork{}, &model.JavWorkFile{}); err != nil {
		t.Fatal(err)
	}
	create := func(v any) {
		t.Helper()
		if err := db.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	create(&model.Library{ID: "jav", ContentMode: "jav"})
	create(&model.Library{ID: "other", ContentMode: "standard"})
	create(&model.JavWork{ID: "orphan", LibraryID: "jav", CanonicalCode: "TEST-104"})
	for _, item := range []model.Media{
		{ID: "m1", LibraryID: "jav", FilePath: "/fixtures/a.mp4"},
		{ID: "m2", LibraryID: "jav", FilePath: "/fixtures/b.mp4", Num: "TEST102"},
		{ID: "m3", LibraryID: "jav", FilePath: "/fixtures/c.mp4", Num: "TEST-103"},
		{ID: "m5", LibraryID: "other", FilePath: "/fixtures/e.mp4", Num: "TEST-105"},
		{ID: "m6", LibraryID: "jav", FilePath: "/fixtures/f.mp4", Num: "TEST-106"},
	} {
		create(&item)
	}
	create(&model.JavWorkFile{MediaID: "m1", LibraryID: "jav", CanonicalCode: "TEST-101", ParseStatus: "recognized"})
	create(&model.JavWorkFile{MediaID: "m6", LibraryID: "jav", CanonicalCode: "TEST-106", Ignored: true})
	if err := db.Delete(&model.Media{ID: "m3"}).Error; err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.POST("/owned-batch", (&JavHandler{db: db}).BrowserOwnedBatch)
	request := func(live bool) map[string]any {
		t.Helper()
		payload, _ := json.Marshal(map[string]any{"live_only": live, "codes": []string{"test-101", "TEST-102", "TEST-103", "TEST-104", "TEST-105", "TEST-106", "TEST-1019"}})
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/owned-batch", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(w, req)
		var response struct{ Data map[string]any }
		if w.Code != 200 {
			t.Fatalf("status %d: %s", w.Code, w.Body)
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		return response.Data
	}
	data := request(true)
	hits := data["owned"].(map[string]any)
	if data["live_only"] != true || len(hits) != 2 || hits["TEST-101"] == nil || hits["TEST-102"] == nil {
		t.Fatalf("unexpected live matches: %+v", data)
	}
	if request(false)["owned"].(map[string]any)["TEST-104"] == nil {
		t.Fatal("legacy ownership lookup changed")
	}
}
