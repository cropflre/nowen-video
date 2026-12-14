package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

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

func TestJavBossEndpointsAndPermissionIsolation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dbPath := filepath.Join(t.TempDir(), "jav_boss.db") + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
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

	cfg := &config.Config{}
	cfg.App.DataDir = t.TempDir()
	cfg.Cache.CacheDir = t.TempDir()
	cfg.Secrets.JWTSecret = childTestSecret
	cfg.AdultScraper.Enabled = true

	logger := zap.NewNop().Sugar()
	repos := repository.NewRepositories(db)
	svcs := service.NewLiteServices(repos, cfg, logger)
	defer svcs.JavQueue.Stop()
	handlers := NewLiteHandlers(svcs, repos, cfg, logger)

	users := []model.User{
		{ID: "u-admin", Username: "admin", Password: "x", Role: "admin"},
		{ID: "u-granted", Username: "granted", Password: "x", Role: "user"},
		{ID: "u-normal", Username: "normal", Password: "x", Role: "user"},
		{ID: "u-child", Username: "child", Password: "x", Role: "user", ChildMode: true},
	}
	for i := range users {
		if err := db.Create(&users[i]).Error; err != nil {
			t.Fatalf("create user %s: %v", users[i].ID, err)
		}
	}

	javDir := t.TempDir()
	javLib := &model.Library{
		ID:                "lib-jav-boss",
		Name:              "番号库",
		Path:              javDir,
		Type:              "movie",
		ContentMode:       "jav",
		IsPrivate:         true,
		AllowAdultContent: true,
	}
	if err := db.Create(javLib).Error; err != nil {
		t.Fatalf("create lib: %v", err)
	}
	_ = db.Create(&model.UserPermission{UserID: "u-granted", AllowedLibraries: javLib.ID, MaxRatingLevel: "NC-17"}).Error
	_ = db.Create(&model.UserPermission{UserID: "u-child", AllowedLibraries: javLib.ID, MaxRatingLevel: "PG-13"}).Error

	// 准备一张真实封面 JPEG，用于测试演员头像手动裁切
	coverPath := filepath.Join(cfg.App.DataDir, "jav-assets", "w-1", "cover.jpg")
	_ = os.MkdirAll(filepath.Dir(coverPath), 0o755)
	_ = os.WriteFile(coverPath, makeHandlerTestJPEG(t), 0o644)

	// 插入两部作品、两位演员（用于测试合并）、两个片商（用于测试合并）与一个系列
	m1 := &model.Media{ID: "m-1", LibraryID: javLib.ID, Title: "SNOS-038 作品一", FilePath: filepath.Join(javDir, "SNOS-038.mp4"), MediaType: "movie"}
	m2 := &model.Media{ID: "m-2", LibraryID: javLib.ID, Title: "SSIS-001 作品二", FilePath: filepath.Join(javDir, "SSIS-001.mp4"), MediaType: "movie"}
	_ = db.Create(m1).Error
	_ = db.Create(m2).Error

	w1 := &model.JavWork{
		ID:            "w-1",
		LibraryID:     javLib.ID,
		CodeType:      "standard",
		CanonicalCode: "SNOS-038",
		Title:         "作品一原标题",
		Maker:         "S1 NO.1 STYLE",
		Studio:        "S1 NO.1 STYLE",
		SeriesName:    "ファン感謝祭",
		ReleaseDate:   "2026-01-10",
		Year:          2026,
		Genres:        "单体作品,高画质",
		CoverPath:     coverPath,
		PosterPath:    coverPath,
		CoverMode:     "poster",
		CropOffsetX:   1,
		ScrapeStatus:  "success",
	}
	w2 := &model.JavWork{
		ID:            "w-2",
		LibraryID:     javLib.ID,
		CodeType:      "uncensored",
		CanonicalCode: "SSIS-001",
		Title:         "作品二原标题",
		Maker:         "S1",
		Studio:        "S1",
		SeriesName:    "ファン感謝祭",
		ReleaseDate:   "2025-11-20",
		Year:          2025,
		Genres:        "高画质,中出",
		CoverPath:     coverPath,
		PosterPath:    coverPath,
		CoverMode:     "poster",
		CropOffsetX:   1,
		IsUncensored:  true,
		ScrapeStatus:  "success",
	}
	_ = db.Create(w1).Error
	_ = db.Create(w2).Error

	_ = db.Create(&model.JavWorkFile{ID: "wf-1", WorkID: w1.ID, MediaID: m1.ID, LibraryID: javLib.ID, CanonicalCode: w1.CanonicalCode, IsPrimary: true, ScrapeStatus: "success"}).Error
	_ = db.Create(&model.JavWorkFile{ID: "wf-2", WorkID: w2.ID, MediaID: m2.ID, LibraryID: javLib.ID, CanonicalCode: w2.CanonicalCode, IsPrimary: true, IsUncensored: true, ScrapeStatus: "success"}).Error

	p1 := &model.Person{ID: "p-1", Name: "瀬戸環奈"}
	p2 := &model.Person{ID: "p-2", Name: "Seto Kanna"}
	_ = db.Create(p1).Error
	_ = db.Create(p2).Error
	_ = db.Create(&model.MediaPerson{ID: "mp-1", MediaID: m1.ID, PersonID: p1.ID, Role: "actor", SortOrder: 0}).Error
	_ = db.Create(&model.MediaPerson{ID: "mp-2", MediaID: m2.ID, PersonID: p2.ID, Role: "actor", SortOrder: 0}).Error

	router := gin.New()
	jwtMW := middleware.JWTAuth(cfg.Secrets.JWTSecret)
	api := router.Group("/api")
	authed := api.Group("", jwtMW, ChildAccessGate(db))
	authed.GET("/jav/works", handlers.Jav.ListWorks)
	authed.GET("/jav/works/:id", handlers.Jav.GetWorkDetail)
	authed.GET("/jav/by-media/:mediaId", handlers.Jav.GetWorkByMedia)
	authed.GET("/jav/idols", handlers.Jav.ListIdols)
	authed.GET("/jav/idols/:id/avatar", handlers.Jav.ServeIdolAvatar)
	authed.GET("/jav/studios", handlers.Jav.ListStudios)
	authed.GET("/jav/series", handlers.Jav.ListSeries)
	authed.GET("/jav/prefixes", handlers.Jav.ListPrefixes)
	authed.GET("/jav/tags", handlers.Jav.ListTagFacets)
	authed.PUT("/jav/works/:id/preference", handlers.Jav.SetWorkPreference)
	authed.PUT("/jav/entity-preference", handlers.Jav.SetEntityPreference)
	authed.POST("/jav/user-tags", handlers.Jav.CreateUserTag)
	authed.PUT("/jav/works/:id/user-tags", handlers.Jav.SetWorkUserTags)

	admin := authed.Group("/admin/adult-scraper", middleware.AdminOnly())
	admin.PUT("/works/:id/meta", handlers.Jav.UpdateWorkMeta)
	admin.PUT("/idols/:id", handlers.Jav.UpdateIdol)
	admin.POST("/idols/merge", handlers.Jav.MergeIdols)
	admin.POST("/studios/merge", handlers.Jav.MergeStudios)
	admin.PUT("/series/translation", handlers.Jav.UpdateSeriesTranslation)

	tokens := map[string]string{}
	for i := range users {
		tokens[users[i].ID] = childToken(t, &users[i])
	}

	reqJSON := func(uid, method, path string, body any) *httptest.ResponseRecorder {
		var rdr *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		} else {
			rdr = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, rdr)
		req.Header.Set("Content-Type", "application/json")
		if uid != "" {
			req.Header.Set("Authorization", "Bearer "+tokens[uid])
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// 1. 权限隔离检查：未授权普通用户 & 儿童账号绝不能读取新 JavBoss 接口
	for _, blockedUID := range []string{"u-normal", "u-child"} {
		for _, ep := range []string{
			"/api/jav/idols?library_id=" + javLib.ID,
			"/api/jav/studios?library_id=" + javLib.ID,
			"/api/jav/series?library_id=" + javLib.ID,
			"/api/jav/prefixes?library_id=" + javLib.ID,
			"/api/jav/tags?library_id=" + javLib.ID,
			"/api/jav/idols/p-1/avatar",
		} {
			rec := reqJSON(blockedUID, http.MethodGet, ep, nil)
			if rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
				t.Fatalf("user %s should be blocked on %s, got %d (%s)", blockedUID, ep, rec.Code, rec.Body.String())
			}
		}
		// 写偏好/自定义标签也必须拒绝
		if rec := reqJSON(blockedUID, http.MethodPut, "/api/jav/works/w-1/preference", map[string]any{"favorite_rating": 5}); rec.Code == http.StatusOK {
			t.Fatalf("user %s should not set work preference, got 200", blockedUID)
		}
		if rec := reqJSON(blockedUID, http.MethodPut, "/api/jav/works/w-1/user-tags", map[string]any{"tag_ids": []string{}}); rec.Code == http.StatusOK {
			t.Fatalf("user %s should not edit work user-tags, got 200", blockedUID)
		}
	}

	// 非管理员（即使有库权限）不能调用管理写接口
	if rec := reqJSON("u-granted", http.MethodPut, "/api/admin/adult-scraper/idols/p-1", map[string]any{"cup": "J"}); rec.Code != http.StatusForbidden {
		t.Fatalf("granted user should get 403 on admin idol update, got %d", rec.Code)
	}

	// 2. 管理员与授权用户可访问女优列表与裁剪头像
	rec := reqJSON("u-granted", http.MethodGet, "/api/jav/idols?library_id="+javLib.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list idols failed: %d %s", rec.Code, rec.Body.String())
	}
	var idolsResp struct {
		Data  []service.JavIdolSummary `json:"data"`
		Total int64                    `json:"total"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &idolsResp)
	if idolsResp.Total != 2 {
		t.Fatalf("expected 2 idols before merge, got %d", idolsResp.Total)
	}

	for _, idol := range idolsResp.Data {
		if idol.HasAvatar || idol.CoverWorkID == "" {
			t.Fatalf("a cover may be offered for editing but is not an avatar: %+v", idol)
		}
	}
	avatarURL := "/api/jav/idols/p-1/avatar"
	if rec := reqJSON("u-granted", http.MethodGet, avatarURL, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("automatic cover used as a portrait: %d", rec.Code)
	}
	if rec := reqJSON("u-admin", http.MethodPut, "/api/admin/adult-scraper/idols/p-1", map[string]any{
		"cover_work_id": w2.ID,
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("accepted unrelated cover: %d", rec.Code)
	}
	if rec := reqJSON("u-admin", http.MethodPut, "/api/admin/adult-scraper/idols/p-1", map[string]any{
		"cover_work_id": w1.ID, "cover_crop_left": 0,
	}); rec.Code != http.StatusOK {
		t.Fatalf("explicit crop failed: %d %s", rec.Code, rec.Body.String())
	}
	var profile model.JavActorProfile
	if err := db.Where("person_id = ?", p1.ID).First(&profile).Error; err != nil || profile.CoverCropLeft != 0 {
		t.Fatalf("lost leftmost crop: %v %v", profile.CoverCropLeft, err)
	}
	avatarRec := reqJSON("u-granted", http.MethodGet, avatarURL, nil)
	if avatarRec.Code != http.StatusOK || avatarRec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("expected explicit jpeg crop, got %d %s", avatarRec.Code, avatarRec.Header().Get("Content-Type"))
	}
	if rec := reqJSON("u-granted", http.MethodGet, avatarURL+"?library_id=hidden", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("crop leaked across libraries: %d", rec.Code)
	}
	if rec := reqJSON("u-granted", http.MethodGet, "/api/jav/idols/p-2/avatar", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("second actor received another actor's crop: %d", rec.Code)
	}

	// 3. 管理员编辑演员档案 + 合并重复演员
	if rec := reqJSON("u-admin", http.MethodPut, "/api/admin/adult-scraper/idols/p-1", map[string]any{
		"cup":             "J",
		"height_cm":       170,
		"bust":            101,
		"waist":           59,
		"hips":            91,
		"aliases":         []string{"セトカン"},
		"cover_crop_left": 0.85,
	}); rec.Code != http.StatusOK {
		t.Fatalf("update idol failed: %d %s", rec.Code, rec.Body.String())
	}

	if rec := reqJSON("u-admin", http.MethodPost, "/api/admin/adult-scraper/idols/merge", map[string]any{
		"source_id": "p-2",
		"target_id": "p-1",
	}); rec.Code != http.StatusOK {
		t.Fatalf("merge idols failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = reqJSON("u-admin", http.MethodGet, "/api/jav/idols?library_id="+javLib.ID+"&cup=j杯", nil)
	var idolsFacetResp struct {
		Data      []service.JavIdolSummary `json:"data"`
		Total     int64                    `json:"total"`
		CupCounts map[string]int64         `json:"cup_counts"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &idolsFacetResp)
	if idolsFacetResp.Total != 1 || len(idolsFacetResp.Data) != 1 || idolsFacetResp.Data[0].WorkCount != 2 || idolsFacetResp.Data[0].HeightCM != 170 || idolsFacetResp.CupCounts["J"] != 1 {
		t.Fatalf("unexpected idols after merge & cup filter: total=%d counts=%+v data=%+v", idolsFacetResp.Total, idolsFacetResp.CupCounts, idolsFacetResp.Data)
	}

	// 4. 片商列表与片商合并（S1 -> S1 NO.1 STYLE）
	if rec := reqJSON("u-admin", http.MethodPost, "/api/admin/adult-scraper/studios/merge", map[string]any{
		"source_name": "S1",
		"target_name": "S1 NO.1 STYLE",
	}); rec.Code != http.StatusOK {
		t.Fatalf("merge studios failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = reqJSON("u-admin", http.MethodGet, "/api/jav/studios?library_id="+javLib.ID, nil)
	var studiosResp struct {
		Data []service.JavStudioSummary `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &studiosResp)
	if len(studiosResp.Data) != 1 || studiosResp.Data[0].WorkCount != 2 {
		t.Fatalf("expected 1 merged studio with 2 works, got %+v", studiosResp.Data)
	}

	// 5. 系列中文译名持久化
	if rec := reqJSON("u-admin", http.MethodPut, "/api/admin/adult-scraper/series/translation", map[string]any{
		"name":         "ファン感謝祭",
		"chinese_name": "粉丝感谢祭",
	}); rec.Code != http.StatusOK {
		t.Fatalf("update series translation failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = reqJSON("u-admin", http.MethodGet, "/api/jav/series?library_id="+javLib.ID, nil)
	var seriesResp struct {
		Data []service.JavSeriesSummary `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &seriesResp)
	if len(seriesResp.Data) != 1 || seriesResp.Data[0].ChineseName != "粉丝感谢祭" {
		t.Fatalf("unexpected series response: %+v", seriesResp.Data)
	}

	// 6. 前缀索引检查
	rec = reqJSON("u-admin", http.MethodGet, "/api/jav/prefixes?library_id="+javLib.ID, nil)
	var prefixResp struct {
		Data []service.JavPrefixSummary `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &prefixResp)
	if len(prefixResp.Data) != 2 {
		t.Fatalf("expected 2 prefixes (SNOS, SSIS), got %+v", prefixResp.Data)
	}

	// 7. 自定义标签创建、绑定与筛选
	tagCreateRec := reqJSON("u-granted", http.MethodPost, "/api/jav/user-tags", map[string]any{
		"name":     "必看神作",
		"category": "自定义",
	})
	if tagCreateRec.Code != http.StatusOK {
		t.Fatalf("create user tag failed: %d %s", tagCreateRec.Code, tagCreateRec.Body.String())
	}
	var tagCreateBody struct {
		Data model.JavUserTag `json:"data"`
	}
	_ = json.Unmarshal(tagCreateRec.Body.Bytes(), &tagCreateBody)
	if tagCreateBody.Data.ID == "" {
		t.Fatalf("created tag id is empty")
	}
	if rec := reqJSON("u-granted", http.MethodPut, "/api/jav/works/w-1/user-tags", map[string]any{
		"tag_ids": []string{tagCreateBody.Data.ID},
	}); rec.Code != http.StatusOK {
		t.Fatalf("set work user tags failed: %d %s", rec.Code, rec.Body.String())
	}

	// 双色标签聚合应包含 custom 与 scraped 两类
	tagsRec := reqJSON("u-granted", http.MethodGet, "/api/jav/tags?library_id="+javLib.ID, nil)
	var tagsResp struct {
		Data []service.JavTagFacetItem `json:"data"`
	}
	_ = json.Unmarshal(tagsRec.Body.Bytes(), &tagsResp)
	hasCustom, hasScraped := false, false
	for _, it := range tagsResp.Data {
		if it.Kind == "custom" && it.Name == "必看神作" {
			hasCustom = true
		}
		if it.Kind == "scraped" && it.Name == "高画质" {
			hasScraped = true
		}
	}
	if !hasCustom || !hasScraped {
		t.Fatalf("expected both custom and scraped tags, got %+v", tagsResp.Data)
	}

	// 8. 作品心形评分收藏 + GetWorkByMedia 回显 + favorite_only 筛选
	if rec := reqJSON("u-granted", http.MethodPut, "/api/jav/works/w-1/preference", map[string]any{
		"favorite_rating": 4.5,
	}); rec.Code != http.StatusOK {
		t.Fatalf("set work preference failed: %d %s", rec.Code, rec.Body.String())
	}
	byMediaRec := reqJSON("u-granted", http.MethodGet, "/api/jav/by-media/m-1", nil)
	if byMediaRec.Code != http.StatusOK {
		t.Fatalf("get work by media failed: %d %s", byMediaRec.Code, byMediaRec.Body.String())
	}
	var detailResp struct {
		Data service.JavWorkDetail `json:"data"`
	}
	_ = json.Unmarshal(byMediaRec.Body.Bytes(), &detailResp)
	if detailResp.Data.FavoriteRating != 4.5 || detailResp.Data.SeriesChinese != "粉丝感谢祭" || len(detailResp.Data.UserTags) != 1 {
		t.Fatalf("unexpected GetWorkByMedia detail: fav=%.1f seriesZh=%q userTags=%+v",
			detailResp.Data.FavoriteRating, detailResp.Data.SeriesChinese, detailResp.Data.UserTags)
	}

	// favorite_only + user_tags 过滤只命中 w-1
	worksRec := reqJSON("u-granted", http.MethodGet, "/api/jav/works?library_id="+javLib.ID+"&favorite_only=true&user_tags=必看神作", nil)
	var worksResp struct {
		Data  []service.JavWorkListItem `json:"data"`
		Total int64                     `json:"total"`
	}
	_ = json.Unmarshal(worksRec.Body.Bytes(), &worksResp)
	if worksResp.Total != 1 || len(worksResp.Data) != 1 || worksResp.Data[0].ID != "w-1" {
		t.Fatalf("expected only w-1 for favorite_only+user_tags, got total=%d data=%+v", worksResp.Total, worksResp.Data)
	}

	// 9. 实体收藏（女优）+ 快捷编辑作品元信息
	if rec := reqJSON("u-granted", http.MethodPut, "/api/jav/entity-preference", map[string]any{
		"entity_type": "idol",
		"entity_key":  "p-1",
		"is_favorite": true,
	}); rec.Code != http.StatusOK {
		t.Fatalf("set entity preference failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec := reqJSON("u-admin", http.MethodPut, "/api/admin/adult-scraper/works/w-1/meta", map[string]any{
		"translated_title": "中文翻译标题测试",
	}); rec.Code != http.StatusOK {
		t.Fatalf("update work meta failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = reqJSON("u-granted", http.MethodGet, "/api/jav/works?library_id="+javLib.ID+"&q=中文翻译标题测试", nil)
	_ = json.Unmarshal(rec.Body.Bytes(), &worksResp)
	if worksResp.Total != 1 || worksResp.Data[0].TranslatedTitle != "中文翻译标题测试" {
		t.Fatalf("expected updated translated_title in works search, got %+v", worksResp.Data)
	}

	// 10. 通过「写评价」打星（0-10 分自动折算为 0.5-5.0 星），应自动体现在列表评分与 favorite_only / min_fav_rating 筛选中
	_ = db.Create(&model.Comment{UserID: "u-granted", MediaID: "m-2", Content: "很好看", Rating: 9}).Error
	cmWorksRec := reqJSON("u-granted", http.MethodGet, "/api/jav/works?library_id="+javLib.ID+"&favorite_only=true&min_fav_rating=4&sort=fav_desc", nil)
	_ = json.Unmarshal(cmWorksRec.Body.Bytes(), &worksResp)
	if worksResp.Total != 2 {
		t.Fatalf("expected both w-1 (pref 4.5) and w-2 (comment 9/10=4.5) in favorite_only&min_fav_rating=4, got total=%d data=%+v", worksResp.Total, worksResp.Data)
	}
	foundW2 := false
	for _, item := range worksResp.Data {
		if item.ID == "w-2" && item.FavoriteRating == 4.5 {
			foundW2 = true
		}
	}
	if !foundW2 {
		t.Fatalf("expected w-2 to reflect comment rating 4.5 stars, got %+v", worksResp.Data)
	}
}
