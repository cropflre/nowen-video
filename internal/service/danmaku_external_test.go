package service

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func setupDanmakuExternalTestEnv(t *testing.T) (*gorm.DB, *repository.Repositories, *DanmakuService) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite memory db: %v", err)
	}
	if err := db.AutoMigrate(
		&model.User{},
		&model.SystemSetting{},
		&model.Series{},
		&model.Media{},
		&model.Comment{},
		&model.DanmakuComment{},
		&model.DanmakuBinding{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	repos := repository.NewRepositories(db)
	svc := NewDanmakuService(repos.Danmaku, repos.Media, zap.NewNop().Sugar())
	svc.SetCommentRepo(repos.Comment)
	svc.SetSettingRepo(repos.SystemSetting)
	svc.SetSeriesRepo(repos.Series)
	return db, repos, svc
}

func TestDanmakuXML_ParseImportExportRoundTrip(t *testing.T) {
	db, _, svc := setupDanmakuExternalTestEnv(t)
	media := &model.Media{ID: "m-xml", Title: "测试电影", FilePath: "/tmp/test.mp4", Duration: 3600}
	if err := db.Create(media).Error; err != nil {
		t.Fatalf("create media: %v", err)
	}

	rawXML := "\xef\xbb\xbf" + `<?xml version="1.0" encoding="UTF-8"?>
<i>
  <d p="12.50,1,25,16777215,1700000000,0,userA,1001">前方高能！</d>
  <d p="25.00,5,25,16711680,1700000001,0,userB,1002">顶部红字弹幕</d>
  <d p="38.20,4,25,65280,1700000002,0,userC,1003">底部绿字弹幕</d>
  <d p="40.00,1,25,16777215,1700000003,0,spam,1004">magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567</d>
</i>`

	binding, err := svc.ImportXML(media.ID, "movie.xml", []byte(rawXML))
	if err != nil {
		t.Fatalf("ImportXML error: %v", err)
	}
	if binding.CommentCount != 3 || binding.MatchType != "xml_upload" {
		t.Fatalf("unexpected binding: %+v", binding)
	}

	res, err := svc.ListByMediaWithMeta(context.Background(), media.ID, 500, false)
	if err != nil {
		t.Fatalf("ListByMediaWithMeta error: %v", err)
	}
	if res.Total != 3 {
		t.Fatalf("expected 3 comments after filtering magnet, got %d", res.Total)
	}
	if res.Items[0].Mode != "scroll" || res.Items[1].Mode != "top" || res.Items[1].Color != "#ff0000" || res.Items[2].Mode != "bottom" || res.Items[2].Color != "#00ff00" {
		t.Fatalf("unexpected parsed modes/colors: %+v", res.Items)
	}

	// 导出 XML 并重新解析
	filename, exported, err := svc.ExportXML(context.Background(), media.ID)
	if err != nil {
		t.Fatalf("ExportXML error: %v", err)
	}
	if !strings.HasSuffix(filename, ".danmaku.xml") {
		t.Fatalf("unexpected export filename: %s", filename)
	}
	reparsed, err := ParseBilibiliXML(exported)
	if err != nil || len(reparsed) != 3 {
		t.Fatalf("roundtrip reparse failed: len=%d err=%v", len(reparsed), err)
	}
}

func TestDanmakuSidecarXMLAutoDiscovery(t *testing.T) {
	db, _, svc := setupDanmakuExternalTestEnv(t)
	tmpDir := t.TempDir()
	videoPath := filepath.Join(tmpDir, "流浪地球2.mkv")
	if err := os.WriteFile(videoPath, []byte("fake video bytes"), 0644); err != nil {
		t.Fatalf("write video: %v", err)
	}
	sidecarPath := filepath.Join(tmpDir, "流浪地球2.danmaku.xml")
	sidecarXML := `<?xml version="1.0" encoding="UTF-8"?><i><d p="15.0,1,25,16777215,1700000000,0,u1,1">同级侧挂弹幕命中</d></i>`
	if err := os.WriteFile(sidecarPath, []byte(sidecarXML), 0644); err != nil {
		t.Fatalf("write sidecar xml: %v", err)
	}

	media := &model.Media{ID: "m-sidecar", Title: "流浪地球2", FilePath: videoPath, Duration: 7200}
	if err := db.Create(media).Error; err != nil {
		t.Fatalf("create media: %v", err)
	}

	res, err := svc.ListByMediaWithMeta(context.Background(), media.ID, 500, true)
	if err != nil {
		t.Fatalf("ListByMediaWithMeta error: %v", err)
	}
	if !res.AutoMatched || res.Binding == nil || res.Binding.MatchType != "xml_sidecar" {
		t.Fatalf("expected xml_sidecar auto match, got matched=%v binding=%+v", res.AutoMatched, res.Binding)
	}
	if res.Total != 1 || res.Items[0].Content != "同级侧挂弹幕命中" {
		t.Fatalf("unexpected items: %+v", res.Items)
	}
}

func TestDanmakuDanDanPlayV2_SettingsAuthMatchOffsetDedupAndUnbind(t *testing.T) {
	db, _, svc := setupDanmakuExternalTestEnv(t)

	const (
		testAppID     = "demo-app"
		testAppSecret = "super-secret"
		testToken     = "tok-123"
	)

	var seenSignatureOK bool
	var seenBearerOK bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer "+testToken {
			seenBearerOK = true
		}
		if appID := r.Header.Get("X-AppId"); appID == testAppID {
			ts := r.Header.Get("X-Timestamp")
			gotSig := r.Header.Get("X-Signature")
			signPath := strings.TrimPrefix(r.URL.Path, "/custom-prefix")
			sum := sha256.Sum256([]byte(appID + ts + signPath + testAppSecret))
			if gotSig == base64.StdEncoding.EncodeToString(sum[:]) {
				seenSignatureOK = true
			}
		}

		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/custom-prefix/api/v2/search/anime":
			_, _ = w.Write([]byte(`{"animes":[{"animeId":101,"animeTitle":"三体","type":"tvseries"}]}`))
		case "/custom-prefix/api/v2/search/episodes":
			_, _ = w.Write([]byte(`{
				"animes": [{
					"animeId": 101,
					"animeTitle": "三体",
					"type": "tvseries",
					"episodes": [
						{"episodeId": 10101, "episodeTitle": "第1集 科学边界"},
						{"episodeId": 10102, "episodeTitle": "第2集 台球"}
					]
				}]
			}`))
		case "/custom-prefix/api/v2/comment/10102":
			_, _ = w.Write([]byte(`{
				"count": 5,
				"comments": [
					{"cid": 1, "p": "10.0,1,16777215,u1", "m": "经典名场面！"},
					{"cid": 2, "p": "11.0,1,16777215,u2", "m": "经典名场面"},
					{"cid": 3, "p": "20.0,5,16776960,u3", "m": "不要回答！"},
					{"cid": 4, "p": "22.0,1,16777215,u4", "m": "剧透警告：后面会反转"},
					{"cid": 5, "p": "60.0,1,16777215,u5", "m": "经典名场面"}
				]
			}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// 1. 保存配置（带路径前缀 + 密钥 + 屏蔽词）
	saved, err := svc.SaveDanmakuSettings(DanmakuSettingsUpdateRequest{
		AutoMatchOnPlay: true,
		AutoScanSidecar: true,
		MaxPerFiveSec:   15,
		MaxComments:     5000,
		BlockKeywords:   []string{"剧透"},
		Providers: []DanmakuProviderInput{
			{
				ID:        "my-danmu-api",
				Name:      "测试聚合源",
				Type:      DanmakuProviderTypeDanDanPlayV2,
				BaseURL:   srv.URL + "/custom-prefix",
				Token:     testToken,
				AppID:     testAppID,
				AppSecret: testAppSecret,
				Enabled:   true,
				Priority:  10,
			},
		},
	})
	if err != nil {
		t.Fatalf("SaveDanmakuSettings error: %v", err)
	}
	if len(saved.Providers) != 1 || !saved.Providers[0].HasToken || !saved.Providers[0].HasAppSecret {
		t.Fatalf("expected masked secrets flags, got %+v", saved.Providers)
	}

	// 二次保存不传密钥应保留旧密钥
	saved2, err := svc.SaveDanmakuSettings(DanmakuSettingsUpdateRequest{
		AutoMatchOnPlay: true,
		AutoScanSidecar: true,
		MaxPerFiveSec:   15,
		MaxComments:     5000,
		BlockKeywords:   []string{"剧透"},
		Providers: []DanmakuProviderInput{
			{
				ID:       "my-danmu-api",
				Name:     "测试聚合源",
				Type:     DanmakuProviderTypeDanDanPlayV2,
				BaseURL:  srv.URL + "/custom-prefix",
				AppID:    testAppID,
				Enabled:  true,
				Priority: 10,
			},
		},
	})
	if err != nil || !saved2.Providers[0].HasToken || !saved2.Providers[0].HasAppSecret {
		t.Fatalf("expected preserved secrets on update, err=%v view=%+v", err, saved2.Providers)
	}

	// 2. 连通性测试
	pingRes, err := svc.TestDanmakuProvider(context.Background(), DanmakuProviderInput{
		ID:      "my-danmu-api",
		Name:    "测试聚合源",
		Type:    DanmakuProviderTypeDanDanPlayV2,
		BaseURL: srv.URL + "/custom-prefix",
		AppID:   testAppID,
	})
	if err != nil || !pingRes.OK {
		t.Fatalf("expected ping OK, err=%v res=%+v", err, pingRes)
	}
	if !seenSignatureOK || !seenBearerOK {
		t.Fatalf("expected valid auth headers, signature=%v bearer=%v", seenSignatureOK, seenBearerOK)
	}

	// 3. 创建剧集分集（STRM 远程流，无本地文件 Hash，自动走剧集标题 + 集号匹配）
	series := &model.Series{ID: "s-1", Title: "三体", LibraryID: "lib-1"}
	if err := db.Create(series).Error; err != nil {
		t.Fatalf("create series: %v", err)
	}
	media := &model.Media{
		ID:         "m-ep2",
		LibraryID:  "lib-1",
		SeriesID:   series.ID,
		Title:      "三体 E02",
		MediaType:  "episode",
		SeasonNum:  1,
		EpisodeNum: 2,
		FilePath:   "/strm/santi/S01E02.strm",
		StreamURL:  "https://example.com/santi-e02.m3u8",
		Duration:   2700,
	}
	if err := db.Create(media).Error; err != nil {
		t.Fatalf("create media: %v", err)
	}

	// 先发一条站内实时弹幕，验证外部偏移和解绑都不会破坏本地弹幕
	if _, err := svc.CreateLocalDanmakuWithMode(media.ID, "tester", "我自己的实时弹幕", 30.0, "#ffffff", "top"); err != nil {
		t.Fatalf("CreateLocalDanmakuWithMode error: %v", err)
	}

	// 4. 播放时按需自动匹配
	res, err := svc.ListByMediaWithMeta(context.Background(), media.ID, 5000, true)
	if err != nil {
		t.Fatalf("ListByMediaWithMeta auto_match error: %v", err)
	}
	if !res.AutoMatched || res.Binding == nil || res.Binding.EpisodeID != "10102" {
		t.Fatalf("expected auto match episode 10102, got matched=%v binding=%+v", res.AutoMatched, res.Binding)
	}
	// 5 条外部中：1 条被“剧透”屏蔽，1 条在 3 秒窗口内与“经典名场面！”重复被合并；保留 3 条外部 + 1 条本地 = 4 条
	// （60s 处的“经典名场面”超出 3 秒去重窗，应当保留）
	if res.Total != 4 {
		t.Fatalf("expected 4 items after block+window dedup, got %d: %+v", res.Total, res.Items)
	}

	// 5. 时间轴偏移 +5s：外部弹幕整体 +5s，本地实时弹幕保持 30s
	if _, err := svc.UpdateOffset(media.ID, 5.0); err != nil {
		t.Fatalf("UpdateOffset error: %v", err)
	}
	resShifted, err := svc.ListByMediaWithMeta(context.Background(), media.ID, 5000, false)
	if err != nil {
		t.Fatalf("ListByMediaWithMeta shifted error: %v", err)
	}
	for _, item := range resShifted.Items {
		if item.Source == "local" && item.Position != 30.0 {
			t.Fatalf("local danmaku should not shift, got %.1f", item.Position)
		}
		if item.Content == "不要回答！" && item.Position != 25.0 {
			t.Fatalf("external danmaku should shift from 20 to 25, got %.1f", item.Position)
		}
	}

	// 6. 解绑并清空外部弹幕：只剩本地实时弹幕
	if err := svc.ClearExternal(media.ID); err != nil {
		t.Fatalf("ClearExternal error: %v", err)
	}
	resCleared, err := svc.ListByMediaWithMeta(context.Background(), media.ID, 5000, false)
	if err != nil {
		t.Fatalf("ListByMediaWithMeta cleared error: %v", err)
	}
	if resCleared.Total != 1 || resCleared.Items[0].Source != "local" || resCleared.Binding != nil {
		t.Fatalf("expected only local danmaku left after ClearExternal, got total=%d binding=%+v", resCleared.Total, resCleared.Binding)
	}
}

func TestDanmakuWebhookAndBucketDownsampling(t *testing.T) {
	db, _, svc := setupDanmakuExternalTestEnv(t)

	// 模拟 Webhook 返回 250 条密集在同一 5 秒区间内的弹幕，验证分桶限流与本地优先保留
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		items := make([]map[string]any, 0, 250)
		for i := 0; i < 250; i++ {
			items = append(items, map[string]any{
				"id":       fmt.Sprintf("w-%d", i),
				"position": 10.0 + float64(i%4)*0.5,
				"content":  fmt.Sprintf("弹幕内容编号 %d", i),
				"color":    "#ffffff",
				"mode":     "scroll",
			})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": items})
	}))
	defer srv.Close()

	_, err := svc.SaveDanmakuSettings(DanmakuSettingsUpdateRequest{
		AutoMatchOnPlay: true,
		AutoScanSidecar: false,
		MaxPerFiveSec:   10,
		MaxComments:     5000,
		Providers: []DanmakuProviderInput{
			{
				ID:       "wh-1",
				Name:     "自定义 Webhook",
				Type:     DanmakuProviderTypeWebhook,
				BaseURL:  srv.URL,
				Enabled:  true,
				Priority: 10,
			},
		},
	})
	if err != nil {
		t.Fatalf("SaveDanmakuSettings error: %v", err)
	}

	media := &model.Media{ID: "m-wh", Title: "冷门佳作", MediaType: "movie", FilePath: "/tmp/rare.mp4", Duration: 5400}
	if err := db.Create(media).Error; err != nil {
		t.Fatalf("create media: %v", err)
	}
	if _, err := svc.CreateLocalDanmaku(media.ID, "me", "高优先本地弹幕", 11.0, "#ffd166"); err != nil {
		t.Fatalf("create local: %v", err)
	}

	res, err := svc.ListByMediaWithMeta(context.Background(), media.ID, 5000, true)
	if err != nil {
		t.Fatalf("ListByMediaWithMeta webhook error: %v", err)
	}
	if res.Binding == nil || res.Binding.MatchType != "webhook" {
		t.Fatalf("expected webhook binding, got %+v", res.Binding)
	}
	if res.Total != 10 {
		t.Fatalf("expected bucket downsampled to 10 items in 5s bucket, got %d", res.Total)
	}
	foundLocal := false
	for _, it := range res.Items {
		if it.Source == "local" {
			foundLocal = true
		}
	}
	if !foundLocal {
		t.Fatalf("expected local danmaku to be preserved during downsampling")
	}
}

func TestDanmakuBatchMatchSeries(t *testing.T) {
	db, _, svc := setupDanmakuExternalTestEnv(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v2/search/episodes":
			_, _ = w.Write([]byte(`{
				"animes": [{
					"animeId": 202,
					"animeTitle": "漫长的季节",
					"type": "tvseries",
					"episodes": [
						{"episodeId": 20201, "episodeTitle": "第1集"},
						{"episodeId": 20202, "episodeTitle": "第2集"},
						{"episodeId": 20203, "episodeTitle": "第3集"}
					]
				}]
			}`))
		case "/api/v2/comment/20202", "/api/v2/comment/20203":
			_, _ = w.Write([]byte(`{"count":1,"comments":[{"cid":1,"p":"5.0,1,16777215,u1","m":"封神之作"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	_, err := svc.SaveDanmakuSettings(DanmakuSettingsUpdateRequest{
		AutoMatchOnPlay: true,
		AutoScanSidecar: false,
		MaxPerFiveSec:   20,
		MaxComments:     5000,
		Providers: []DanmakuProviderInput{
			{ID: "p1", Name: "本地聚合源", Type: DanmakuProviderTypeDanDanPlayV2, BaseURL: srv.URL, Enabled: true, Priority: 10},
		},
	})
	if err != nil {
		t.Fatalf("SaveDanmakuSettings error: %v", err)
	}

	series := &model.Series{ID: "ser-season", Title: "漫长的季节", LibraryID: "lib-1"}
	if err := db.Create(series).Error; err != nil {
		t.Fatalf("create series: %v", err)
	}
	for ep := 1; ep <= 3; ep++ {
		m := &model.Media{
			ID:         fmt.Sprintf("ser-ep-%d", ep),
			LibraryID:  "lib-1",
			SeriesID:   series.ID,
			Title:      fmt.Sprintf("漫长的季节 第%d集", ep),
			MediaType:  "episode",
			SeasonNum:  1,
			EpisodeNum: ep,
			FilePath:   fmt.Sprintf("/strm/season/S01E0%d.strm", ep),
			StreamURL:  fmt.Sprintf("https://example.com/ep%d.m3u8", ep),
			Duration:   3600,
		}
		if err := db.Create(m).Error; err != nil {
			t.Fatalf("create ep %d: %v", ep, err)
		}
	}
	// 第 1 集预先导入 XML，验证批量匹配默认跳过已绑定分集
	if _, err := svc.ImportXML("ser-ep-1", "ep1.xml", []byte(`<i><d p="1.0,1,25,16777215,1700000000,0,u,1">已有弹幕</d></i>`)); err != nil {
		t.Fatalf("import ep1 xml: %v", err)
	}

	batchRes, err := svc.BatchMatchSeries(context.Background(), series.ID, false)
	if err != nil {
		t.Fatalf("BatchMatchSeries error: %v", err)
	}
	if batchRes.Total != 3 || batchRes.Skipped != 1 || batchRes.Matched != 2 || batchRes.Failed != 0 {
		t.Fatalf("unexpected batch result: %+v", batchRes)
	}
}

func TestDanmakuBrowserImportAndReviewFallbackMode(t *testing.T) {
	db, _, svc := setupDanmakuExternalTestEnv(t)

	user := &model.User{ID: "u-review", Username: "bob", Password: "x", Role: "user"}
	_ = db.Create(user).Error
	media := &model.Media{ID: "m-douban", LibraryID: "lib-1", Title: "冷门老片", Year: 1998, MediaType: "movie", FilePath: "/tmp/old.mp4", Duration: 5400}
	if err := db.Create(media).Error; err != nil {
		t.Fatalf("create media: %v", err)
	}
	if err := db.Create(&model.Comment{ID: "cmt-1", UserID: user.ID, MediaID: media.ID, Content: "站内影评非常深刻", Rating: 9.0}).Error; err != nil {
		t.Fatalf("create comment: %v", err)
	}

	// 1. 浏览器扩展搜索库内影片
	found, total, err := svc.SearchMediaForBrowser("冷门", 1, 20)
	if err != nil || total != 1 || len(found) != 1 || found[0].MediaID != media.ID {
		t.Fatalf("SearchMediaForBrowser failed: total=%d found=%+v err=%v", total, found, err)
	}

	// 2. 浏览器扩展导入豆瓣短评
	binding, imported, err := svc.ImportBrowserDanmaku(context.Background(), BrowserDanmakuImportRequest{
		MediaID:     media.ID,
		Site:        "douban",
		SourceTitle: "冷门老片",
		PageURL:     "https://movie.douban.com/subject/123456/",
		Reviews: []BrowserReviewInput{
			{ID: "d1", Author: "影迷甲", Content: "构图如画，后劲极强", Rating: 5, Likes: 120},
			{ID: "d2", Author: "spam", Content: "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567", Rating: 3},
		},
	})
	if err != nil || imported != 1 || binding.MatchType != "browser_review" {
		t.Fatalf("ImportBrowserDanmaku douban failed: imported=%d binding=%+v err=%v", imported, binding, err)
	}

	// 默认 always 模式：同时看到豆瓣短评 + 站内评论 = 2 条
	resAlways, err := svc.ListByMediaWithMeta(context.Background(), media.ID, 500, false)
	if err != nil || resAlways.Total != 2 {
		t.Fatalf("expected 2 items in always mode, got %d err=%v", resAlways.Total, err)
	}

	// 切换为 off 模式：关闭短评/影评弹幕，0 条
	_, err = svc.SaveDanmakuSettings(DanmakuSettingsUpdateRequest{
		AutoMatchOnPlay:   true,
		AutoScanSidecar:   true,
		ReviewDanmakuMode: ReviewDanmakuModeOff,
		MaxPerFiveSec:     18,
		MaxComments:       5000,
	})
	if err != nil {
		t.Fatalf("save off mode: %v", err)
	}
	resOff, err := svc.ListByMediaWithMeta(context.Background(), media.ID, 500, false)
	if err != nil || resOff.Total != 0 {
		t.Fatalf("expected 0 items in off mode, got %d err=%v", resOff.Total, err)
	}

	// 切换为 fallback 模式：无外部时间轴弹幕时降级展示 2 条短评/影评
	_, err = svc.SaveDanmakuSettings(DanmakuSettingsUpdateRequest{
		AutoMatchOnPlay:   true,
		AutoScanSidecar:   true,
		ReviewDanmakuMode: ReviewDanmakuModeFallback,
		MaxPerFiveSec:     18,
		MaxComments:       5000,
	})
	if err != nil {
		t.Fatalf("save fallback mode: %v", err)
	}
	resFallbackEmpty, err := svc.ListByMediaWithMeta(context.Background(), media.ID, 500, false)
	if err != nil || resFallbackEmpty.Total != 2 {
		t.Fatalf("expected 2 fallback items when no external timeline danmaku, got %d err=%v", resFallbackEmpty.Total, err)
	}

	// 浏览器扩展追加导入 B站 XML 弹幕后，在 fallback 模式下自动隐藏短评，只显示 B站时间轴弹幕
	_, importedBili, err := svc.ImportBrowserDanmaku(context.Background(), BrowserDanmakuImportRequest{
		MediaID:     media.ID,
		Site:        "bilibili",
		SourceTitle: "冷门老片",
		XML:         `<i><d p="12.0,1,25,16777215,1700000000,0,b1,1">B站真实弹幕</d></i>`,
		Append:      true,
	})
	if err != nil || importedBili != 1 {
		t.Fatalf("ImportBrowserDanmaku bilibili failed: imported=%d err=%v", importedBili, err)
	}
	resFallbackWithBili, err := svc.ListByMediaWithMeta(context.Background(), media.ID, 500, false)
	if err != nil || resFallbackWithBili.Total != 1 || resFallbackWithBili.Items[0].Source != "browser" {
		t.Fatalf("expected only browser timeline danmaku in fallback mode, got %+v err=%v", resFallbackWithBili.Items, err)
	}
}

func TestDanmakuBuiltin_SettingsDefaultAndMovieScoring(t *testing.T) {
	_, _, svc := setupDanmakuExternalTestEnv(t)

	// 零配置默认启用内置源
	view := svc.GetDanmakuSettings()
	if !view.BuiltinSourcesEnabled || !view.AutoMatchOnPlay {
		t.Fatalf("expected builtin sources enabled by default, got %+v", view)
	}

	// 可显式关闭内置源
	off := false
	saved, err := svc.SaveDanmakuSettings(DanmakuSettingsUpdateRequest{
		AutoMatchOnPlay:       true,
		AutoScanSidecar:       true,
		BuiltinSourcesEnabled: &off,
		MaxPerFiveSec:         18,
		MaxComments:           5000,
	})
	if err != nil || saved.BuiltinSourcesEnabled {
		t.Fatalf("expected builtin sources disabled, err=%v view=%+v", err, saved)
	}

	// 打分测试：2004 年电影《功夫》必须优先命中电影正片而非同名多集纪录片或续集
	movie := &model.Media{ID: "m-kf", Title: "功夫", Year: 2004, MediaType: "movie"}
	animes := []DanmakuSearchAnime{
		{
			ProviderID: builtinProviderIQiyi, ProviderName: "内置·爱奇艺", AnimeID: "doc",
			AnimeTitle: "功夫", Type: "tvseries",
			Episodes: []DanmakuSearchEpisode{
				{EpisodeID: "iqiyi:1", EpisodeTitle: "第1集", EpisodeNum: 1},
				{EpisodeID: "iqiyi:2", EpisodeTitle: "第2集", EpisodeNum: 2},
				{EpisodeID: "iqiyi:3", EpisodeTitle: "第3集", EpisodeNum: 3},
			},
		},
		{
			ProviderID: builtinProviderBilibili, ProviderName: "内置·B站", AnimeID: "other",
			AnimeTitle: "功夫之王 (2008)", Type: "movie",
			Episodes: []DanmakuSearchEpisode{{EpisodeID: "bili:999", EpisodeTitle: "正片", EpisodeNum: 1}},
		},
		{
			ProviderID: builtinProviderTencent, ProviderName: "内置·腾讯视频", AnimeID: "kf2004",
			AnimeTitle: "功夫 (2004)", Type: "movie",
			Episodes: []DanmakuSearchEpisode{{EpisodeID: "qq:k0029on7red", EpisodeTitle: "正片", EpisodeNum: 1}},
		},
	}
	cand := pickBestEpisodeCandidate(movie, nil, animes)
	if cand == nil || cand.EpisodeID != "qq:k0029on7red" {
		t.Fatalf("expected exact 2004 movie candidate qq:k0029on7red, got %+v", cand)
	}
}

func TestDanmakuBuiltin_LiveKungFu(t *testing.T) {
	if os.Getenv("NOWEN_LIVE_DANMAKU_TEST") != "1" {
		t.Skip("set NOWEN_LIVE_DANMAKU_TEST=1 to run live network danmaku test")
	}
	db, _, svc := setupDanmakuExternalTestEnv(t)
	media := &model.Media{
		ID:        "live-kungfu",
		LibraryID: "lib-1",
		Title:     "功夫",
		Year:      2004,
		MediaType: "movie",
		FilePath:  "/tmp/功夫.2004.mkv",
		Duration:  5940,
	}
	if err := db.Create(media).Error; err != nil {
		t.Fatalf("create media: %v", err)
	}
	res, err := svc.ListByMediaWithMeta(context.Background(), media.ID, 5000, true)
	if err != nil {
		t.Fatalf("live auto_match failed: %v", err)
	}
	if !res.AutoMatched || res.Binding == nil || res.Total < 50 {
		t.Fatalf("expected rich live danmaku for 功夫, got matched=%v total=%d raw=%d binding=%+v",
			res.AutoMatched, res.Total, res.RawTotal, res.Binding)
	}
	t.Logf("LIVE 功夫 MATCHED: provider=%s title=%s ep=%s raw=%d final=%d sample=%q",
		res.Binding.ProviderName, res.Binding.AnimeTitle, res.Binding.EpisodeTitle, res.RawTotal, res.Total, res.Items[0].Content)
}
