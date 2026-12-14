package service

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func setupDanmakuTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite memory db: %v", err)
	}
	if err := db.AutoMigrate(&model.User{}, &model.Media{}, &model.Comment{}, &model.DanmakuComment{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

func TestContainsMagnetLink(t *testing.T) {
	cases := []struct {
		name string
		text string
		want bool
	}{
		{name: "standard magnet", text: "资源拿走 magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567", want: true},
		{name: "uppercase magnet", text: "MAGNET:?XT=URN:BTIH:ABCDEF1234567890ABCDEF1234567890ABCDEF12", want: true},
		{name: "bare xt btih", text: "xt=urn:btih:0123456789abcdef0123456789abcdef01234567", want: true},
		{name: "ed2k link", text: "ed2k://|file|demo.mp4|12345|abcdef|/", want: true},
		{name: "thunder link", text: "thunder://QUFodHRwOi8vZXhhbXBsZS5jb20vZGVtby5tcDRaWg==", want: true},
		{name: "bare 40 hex infohash", text: "哈希 0123456789abcdef0123456789abcdef01234567 自取", want: true},
		{name: "normal chinese comment", text: "摄影构图很好，女主状态在线，值得收藏！", want: false},
		{name: "normal japanese comment", text: "最高でした！また見たくなる名作です。", want: false},
		{name: "normal code comment", text: "SSIS-001 4K 画面很清晰 1080p 也够用", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ContainsMagnetLink(tc.text); got != tc.want {
				t.Fatalf("ContainsMagnetLink(%q) = %v, want %v", tc.text, got, tc.want)
			}
		})
	}
}

func TestDanmakuService_ImportCreateAndMergeCommentsWithMagnetFilter(t *testing.T) {
	db := setupDanmakuTestDB(t)
	repos := repository.NewRepositories(db)
	svc := NewDanmakuService(repos.Danmaku, repos.Media, zap.NewNop().Sugar())
	svc.SetCommentRepo(repos.Comment)

	user := &model.User{
		ID:       "user-1",
		Username: "alice",
		Password: "hashed-password",
		Role:     "user",
	}
	if err := db.Create(user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	media := &model.Media{
		ID:       "media-1",
		Title:    "SONE-768 测试影片",
		FilePath: "/tmp/SONE-768.mp4",
		Duration: 3600,
	}
	if err := db.Create(media).Error; err != nil {
		t.Fatalf("create media: %v", err)
	}

	// 1. 导入外部短评（2 条正常 + 2 条磁力）
	imported, err := svc.ImportJavDBReviewsForMedia(media.ID, []JavDBShortReview{
		{ID: "r1", Author: "u1", Content: "画面质感很棒，值得二刷", Rating: 5},
		{ID: "r2", Author: "u2", Content: "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567 求加速", Rating: 4},
		{ID: "r3", Author: "u3", Content: "哈希：abcdef0123456789abcdef0123456789abcdef01", Rating: 3},
		{ID: "r4", Author: "u4", Content: "节奏很自然", Rating: 4},
	})
	if err != nil {
		t.Fatalf("ImportJavDBReviewsForMedia error: %v", err)
	}
	if imported != 2 {
		t.Fatalf("expected 2 imported reviews after magnet filter, got %d", imported)
	}

	// 2. 站内评论表插入 1 条正常评论 + 1 条含磁力评论
	now := time.Now()
	if err := db.Create(&model.Comment{
		ID:        "c1",
		UserID:    user.ID,
		MediaID:   media.ID,
		Content:   "站内评论：灯光和运镜都很舒服",
		Rating:    9.0,
		CreatedAt: now,
	}).Error; err != nil {
		t.Fatalf("create normal comment: %v", err)
	}
	if err := db.Create(&model.Comment{
		ID:        "c2",
		UserID:    user.ID,
		MediaID:   media.ID,
		Content:   "分享磁力 magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Rating:    8.0,
		CreatedAt: now.Add(time.Second),
	}).Error; err != nil {
		t.Fatalf("create magnet comment: %v", err)
	}

	// 3. 历史脏数据兜底：直接往 danmaku_comments 写入一条含磁力链接记录，读取时必须自动忽略
	if err := db.Create(&model.DanmakuComment{
		ID:         "dirty-1",
		MediaID:    media.ID,
		Source:     "javdb",
		SourceID:   "dirty-src-1",
		Author:     "spam",
		Content:    "ed2k://|file|spam.mkv|999|12345|/",
		Position:   12,
		ImportedAt: now,
	}).Error; err != nil {
		t.Fatalf("create dirty danmaku: %v", err)
	}

	// 4. 实时弹幕：含磁力必须拒绝，正常内容必须入库并返回有效 ID
	if _, err := svc.CreateLocalDanmaku(media.ID, "alice", "magnet:?xt=urn:btih:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", 10, "#ffffff"); !errors.Is(err, ErrDanmakuMagnetIgnored) {
		t.Fatalf("expected ErrDanmakuMagnetIgnored, got %v", err)
	}
	created, err := svc.CreateLocalDanmaku(media.ID, "alice", "实时弹幕：这段太顶了", 18.5, "#ffd166")
	if err != nil {
		t.Fatalf("CreateLocalDanmaku error: %v", err)
	}
	if created.ID == "" {
		t.Fatalf("expected non-empty generated ID for created local danmaku")
	}

	// 5. ListByMedia 应融合 3 类来源（javdb:2 + local:1 + comment:1 = 4），且 0 条磁力
	list, err := svc.ListByMedia(media.ID, 100)
	if err != nil {
		t.Fatalf("ListByMedia error: %v", err)
	}
	if len(list) != 4 {
		t.Fatalf("expected 4 clean danmaku items, got %d: %+v", len(list), list)
	}
	sources := map[string]int{}
	for _, item := range list {
		if ContainsMagnetLink(item.Content) {
			t.Fatalf("magnet link leaked into danmaku list: %q", item.Content)
		}
		sources[item.Source]++
	}
	if sources["javdb"] != 2 || sources["local"] != 1 || sources["comment"] != 1 {
		t.Fatalf("unexpected source counts: %+v", sources)
	}
}

func TestDanmakuTimelineWindow_FullDurationForLargeReviewSet(t *testing.T) {
	media := &model.Media{ID: "m-2h", Duration: 7308} // ~2h 1m 48s
	start, step := danmakuTimelineWindow(media, 100)
	lastPos := start + float64(99)*step
	if start > 10 {
		t.Fatalf("expected early start <= 10s, got %.2f", start)
	}
	if lastPos < 6000 {
		t.Fatalf("expected 100 reviews on 2h video to span past 1:40:00 (6000s), got lastPos=%.2f (step=%.2f)", lastPos, step)
	}
}

func TestDanmakuService_RejectsJavDBPageNoiseAndLongReviews(t *testing.T) {
	db := setupDanmakuTestDB(t)
	repos := repository.NewRepositories(db)
	svc := NewDanmakuService(repos.Danmaku, repos.Media, zap.NewNop().Sugar())
	media := model.Media{ID: "review-filter", FilePath: "/tmp/review-filter.mp4", Duration: 900}
	if err := db.Create(&media).Error; err != nil {
		t.Fatal(err)
	}

	atLimit := strings.Repeat("好", maxJavDBDanmakuChars-1) + "🙂"
	tooLong := atLimit + "好"
	midLength := strings.Repeat("佳", 81)
	noise := "官方App JavDB公告(Telegram頻道) 提交磁鏈 全部 · 預設排序 文件大小"
	items := []JavDBShortReview{
		{ID: "ok", Content: atLimit},
		{ID: "over-old-limit", Content: midLength},
		{ID: "long", Content: tooLong},
		{ID: "notice", Content: noise},
		{ID: "download", Content: "文件下载", Author: "fixture.torrent"},
	}
	if n, err := svc.ImportJavDBReviewsForMedia(media.ID, items); err != nil || n != 2 {
		t.Fatalf("import count=%d err=%v, want 2", n, err)
	}

	// 模拟已经入库的脏数据，确认 API 隐藏但不会删除。
	legacy := []model.DanmakuComment{
		{MediaID: media.ID, Source: "javdb", SourceID: "legacy-long", Content: tooLong},
		{MediaID: media.ID, Source: "javdb", SourceID: "legacy-noise", Content: noise},
		{MediaID: media.ID, Source: "javdb", SourceID: "legacy-author", Content: "文件下载", Author: "fixture.torrent"},
		{MediaID: media.ID, Source: "local", SourceID: "local-long", Content: tooLong},
	}
	if err := repos.Danmaku.UpsertMany(legacy); err != nil {
		t.Fatal(err)
	}
	list, err := svc.ListByMedia(media.ID, 100)
	if err != nil || len(list) != 3 {
		t.Fatalf("list count=%d err=%v, want 3", len(list), err)
	}
	visible := map[string]string{}
	for _, d := range list {
		visible[d.SourceID] = d.Content
	}
	if visible[scopedJavDBReviewID(media.ID, "ok")] != atLimit || visible[scopedJavDBReviewID(media.ID, "over-old-limit")] != midLength || visible["local-long"] != tooLong {
		t.Fatalf("unexpected visible source IDs: %+v", visible)
	}
	if n, err := repos.Danmaku.CountByMedia(media.ID); err != nil || n != 6 {
		t.Fatalf("stored count=%d err=%v, want unchanged 6", n, err)
	}
}
