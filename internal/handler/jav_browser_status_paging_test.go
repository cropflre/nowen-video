package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/nowen-video/nowen-video/internal/model"
	"gorm.io/gorm"
)

func TestJavBrowserStatusPagesSearchAndKeepsLibraryScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.Library{}, &model.Media{}); err != nil {
		t.Fatal(err)
	}
	for _, lib := range []model.Library{{ID: "jav", ContentMode: "jav"}, {ID: "movie", ContentMode: "movie"}} {
		if err := db.Create(&lib).Error; err != nil {
			t.Fatal(err)
		}
	}
	when := time.Now()
	for i := 0; i < 55; i++ {
		id := fmt.Sprintf("m-%02d", i)
		m := model.Media{ID: id, LibraryID: "jav", FilePath: "/" + id, Title: "Title " + id, Num: "TEST-" + id, UpdatedAt: when}
		if err := db.Create(&m).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&model.Media{ID: "outside", LibraryID: "movie", Title: "Title hidden", FilePath: "/outside", UpdatedAt: when}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(&model.Media{ID: "m-00"}).Error; err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.GET("/status", (&JavHandler{db: db}).BrowserStatus)
	type response struct {
		Data    []map[string]any `json:"data"`
		Page    int              `json:"page"`
		HasMore bool             `json:"has_more"`
	}
	request := func(path string, status int) response {
		t.Helper()
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != status {
			t.Fatalf("GET %s: %d %s", path, rec.Code, rec.Body)
		}
		var body response
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body
	}
	for page, wantCount := range []int{24, 24, 6} {
		p := page + 1
		body := request(fmt.Sprintf("/status?q=Title&page=%d&page_size=24", p), http.StatusOK)
		if len(body.Data) != wantCount || body.Page != p || body.HasMore != (p < 3) {
			t.Fatalf("page %d: %+v", p, body)
		}
		for i, item := range body.Data {
			if want := fmt.Sprintf("m-%02d", 1+page*24+i); item["media_id"] != want {
				t.Fatalf("page %d item %d: %v != %s", p, i, item["media_id"], want)
			}
		}
	}
	if body := request("/status?q=TEST-m-53", http.StatusOK); len(body.Data) != 1 || body.Data[0]["media_id"] != "m-53" {
		t.Fatalf("search by number: %+v", body)
	}
	request("/status?page_size=51", http.StatusBadRequest)
}
