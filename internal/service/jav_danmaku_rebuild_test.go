package service

import (
	"context"
	"errors"
	"testing"

	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"go.uber.org/zap"
)

func TestJavDanmakuRebuildPreviewReplaceUndoAndScope(t *testing.T) {
	ctx := context.Background()
	db := setupDanmakuTestDB(t)
	if err := db.AutoMigrate(&model.Library{}, &model.JavDanmakuRebuild{}); err != nil {
		t.Fatal(err)
	}
	for _, lib := range []model.Library{{ID: "jav", ContentMode: "jav"}, {ID: "normal", ContentMode: "movie"}} {
		if err := db.Create(&lib).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range []model.Media{
		{ID: "a", LibraryID: "jav", FilePath: "/a.mp4", Num: "TEST-123"},
		{ID: "b", LibraryID: "jav", FilePath: "/b.mp4", Num: "TEST-123"},
		{ID: "c", LibraryID: "normal", FilePath: "/c.mp4"},
	} {
		if err := db.Create(&m).Error; err != nil {
			t.Fatal(err)
		}
	}
	repos := repository.NewRepositories(db)
	svc := NewDanmakuService(repos.Danmaku, repos.Media, zap.NewNop().Sugar())
	base := []model.DanmakuComment{
		{MediaID: "a", Source: "javdb", SourceID: "same", Content: "评论保持不变"},
		{MediaID: "a", Source: "javdb", SourceID: "edit", Content: "这是旧版评论"},
		{MediaID: "a", Source: "javdb", SourceID: "remove", Content: "没有出现在本次的评论"},
		{MediaID: "a", Source: "local", SourceID: "local", Content: "手发弹幕"},
	}
	if err := repos.Danmaku.UpsertMany(base); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ImportJavDBReviewsForMedia("b", []JavDBShortReview{{ID: "same", Content: "其他影片评论"}}); err != nil {
		t.Fatal(err)
	}
	before, err := javDBRows(db, "a")
	if err != nil || len(before) != 3 {
		t.Fatalf("cross-media upsert moved a review: %+v %v", before, err)
	}
	beforeHash, _ := hashDanmakuJSON(before)

	req := JavDanmakuRebuildRequest{Action: "preview", MediaID: "a", Code: "TEST-123", SourceTotal: 5, Reviews: []JavDBShortReview{
		{ID: "same", Content: "评论保持不变"}, {ID: "edit", Content: "这是新版评论"}, {ID: "add", Content: "新增正常评论"},
		{ID: "dirty", Content: "JavDB公告 提交磁鏈"},
	}}
	result, err := svc.ProcessJavDanmakuRebuild(ctx, req)
	if err != nil || result.Existing != 3 || result.Incoming != 3 || result.Added != 1 || result.Updated != 1 || result.Unchanged != 1 || result.Removed != 1 || !result.Incomplete {
		t.Fatalf("preview=%+v err=%v", result, err)
	}
	if rows, e := javDBRows(db, "a"); e != nil {
		t.Fatal(e)
	} else if sum, _ := hashDanmakuJSON(rows); sum != beforeHash {
		t.Fatal("preview mutated data")
	}

	req.Action, req.PreviewKey = "apply", result.PreviewKey
	if _, err = svc.ProcessJavDanmakuRebuild(ctx, req); !errors.Is(err, ErrJavDanmakuConflict) {
		t.Fatalf("no confirmation: %v", err)
	}
	req.Confirm = true
	if _, err = svc.ProcessJavDanmakuRebuild(ctx, req); !errors.Is(err, ErrJavDanmakuPartial) {
		t.Fatalf("no partial acknowledgement: %v", err)
	}
	req.AckPartial = true
	if _, err = svc.ImportJavDBReviewsForMedia("a", []JavDBShortReview{{ID: "same", Content: "修改导致旧预览失效"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.ProcessJavDanmakuRebuild(ctx, req); !errors.Is(err, ErrJavDanmakuConflict) {
		t.Fatalf("stale preview applied: %v", err)
	}
	before, err = javDBRows(db, "a")
	if err != nil || len(before) != 3 {
		t.Fatalf("legacy id should be updated in place: %+v %v", before, err)
	}
	beforeHash, _ = hashDanmakuJSON(before)

	req.Action = "preview"
	result, err = svc.ProcessJavDanmakuRebuild(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	req.Action, req.PreviewKey = "apply", result.PreviewKey
	result, err = svc.ProcessJavDanmakuRebuild(ctx, req)
	if err != nil || result.UndoID == "" {
		t.Fatalf("apply=%+v err=%v", result, err)
	}
	rows, err := svc.ListByMedia("a", 100)
	if err != nil || len(rows) != 4 {
		t.Fatalf("expected 3 rebuilt rows and 1 manual bullet: %+v %v", rows, err)
	}
	restarted := NewDanmakuService(repos.Danmaku, repos.Media, zap.NewNop().Sugar())
	status, err := restarted.ProcessJavDanmakuRebuild(ctx, JavDanmakuRebuildRequest{Action: "status", MediaID: "a"})
	if err != nil || status.UndoID != result.UndoID {
		t.Fatalf("snapshot missing after restart: %+v %v", status, err)
	}
	if _, err = restarted.ProcessJavDanmakuRebuild(ctx, JavDanmakuRebuildRequest{Action: "undo", MediaID: "b", UndoID: result.UndoID}); !errors.Is(err, ErrJavDanmakuConflict) {
		t.Fatalf("undo wrong video: %v", err)
	}
	undone, err := restarted.ProcessJavDanmakuRebuild(ctx, JavDanmakuRebuildRequest{Action: "undo", MediaID: "a", UndoID: result.UndoID})
	if err != nil || undone.Restored != 3 {
		t.Fatalf("undo=%+v err=%v", undone, err)
	}
	if rows, e := javDBRows(db, "a"); e != nil {
		t.Fatal(e)
	} else if sum, _ := hashDanmakuJSON(rows); sum != beforeHash {
		t.Fatal("undo did not restore exact original rows")
	}

	req.Action = "preview"
	result, err = svc.ProcessJavDanmakuRebuild(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	req.Action, req.PreviewKey = "apply", result.PreviewKey
	result, err = svc.ProcessJavDanmakuRebuild(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.ImportJavDBReviewsForMedia("a", []JavDBShortReview{{ID: "later", Content: "不该被撤销覆盖"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.ProcessJavDanmakuRebuild(ctx, JavDanmakuRebuildRequest{Action: "undo", MediaID: "a", UndoID: result.UndoID}); !errors.Is(err, ErrJavDanmakuConflict) {
		t.Fatalf("undo overwrote newer rows: %v", err)
	}
	req.Action, req.Reviews = "preview", nil
	if _, err = svc.ProcessJavDanmakuRebuild(ctx, req); !errors.Is(err, ErrJavDanmakuEmpty) {
		t.Fatalf("empty input: %v", err)
	}
	req.MediaID = "c"
	if _, err = svc.ProcessJavDanmakuRebuild(ctx, req); !errors.Is(err, ErrJavDanmakuTarget) {
		t.Fatalf("non-JAV target: %v", err)
	}
}
