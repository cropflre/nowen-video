package service

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func openErrorLogTestDB(t *testing.T) (*gorm.DB, *repository.Repositories) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	if err != nil {
		t.Fatalf("open in-memory sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.ErrorLog{}, &model.Media{}); err != nil {
		t.Fatalf("migrate error_logs: %v", err)
	}
	return db, repository.NewRepositories(db)
}

func TestErrorLogSanitizationAndFingerprint(t *testing.T) {
	query := SanitizeQueryString("token=secret123&page=1&api_key=abc&q=hello")
	if strings.Contains(query, "secret123") || strings.Contains(query, "abc") {
		t.Fatalf("sensitive query parameter leaked: %s", query)
	}
	if !strings.Contains(query, "q=hello") || !strings.Contains(query, "page=1") {
		t.Fatalf("non-sensitive query parameter lost: %s", query)
	}

	body := SanitizeBodyString(`{"username":"alice","password":"mypassword","nested":{"cookie":"sid=xyz","ok":true}}`)
	if strings.Contains(body, "mypassword") || strings.Contains(body, "sid=xyz") {
		t.Fatalf("sensitive body field leaked: %s", body)
	}
	if !strings.Contains(body, `"username":"alice"`) {
		t.Fatalf("non-sensitive body field lost: %s", body)
	}

	fp1 := ComputeErrorFingerprint("http", "playback", "HTTP_500", 500, "/api/stream/:id/direct", "/api/stream/11111111-2222-3333-4444-555555555555/direct", "", "failed for 11111111-2222-3333-4444-555555555555 at 192.168.1.10:8080")
	fp2 := ComputeErrorFingerprint("http", "playback", "HTTP_500", 500, "/api/stream/:id/direct", "/api/stream/aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee/direct", "", "failed for aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee at 10.0.0.5:9090")
	if fp1 != fp2 {
		t.Fatalf("expected identical fingerprint for normalized errors, got %s vs %s", fp1, fp2)
	}
}

func TestErrorLogServiceRecordStormMergeAndDetail(t *testing.T) {
	db, repos := openErrorLogTestDB(t)
	_ = db.Create(&model.Media{ID: "m-1", LibraryID: "lib-1", Title: "流浪地球", FilePath: "/movies/earth.mkv"}).Error

	svc := NewErrorLogService(repos.ErrorLog, repos.Media)
	defer svc.Close()

	// 模拟短时间内同一错误触发 8 次：前 3 条独立存明细，后 5 次自动防风暴合并计数
	for i := 0; i < 8; i++ {
		svc.Record(&model.ErrorLog{
			Source:    model.ErrorSourceHTTP,
			Level:     model.ErrorLevelError,
			ErrorCode: "HTTP_500",
			Message:   "transcode failed: exit status 1",
			Path:      "/api/stream/m-1/remux",
			Route:     "/api/stream/:id/remux",
			RequestID: "req-shared-1",
			MediaID:   "m-1",
			Username:  "alice",
		})
	}
	// 同 RequestID 的前端关联报错
	frontendID := svc.Record(&model.ErrorLog{
		Source:    model.ErrorSourcePlayer,
		Level:     model.ErrorLevelError,
		ErrorCode: "MEDIA_ERR_DECODE",
		Message:   "视频解码失败",
		RequestID: "req-shared-1",
		MediaID:   "m-1",
		Username:  "alice",
	})

	svc.Flush()

	logs, total, err := svc.List(repository.ErrorLogFilter{Page: 1, Size: 20})
	if err != nil {
		t.Fatalf("list error logs: %v", err)
	}
	// 3 条后端明细 + 1 条播放器明细 = 4 条
	if total != 4 {
		t.Fatalf("expected 4 stored rows after storm merging, got %d", total)
	}

	var totalOcc int
	for _, item := range logs {
		totalOcc += item.OccurrenceCount
		if item.MediaID == "m-1" && item.MediaTitle != "流浪地球" {
			t.Fatalf("expected media title enrichment '流浪地球', got %q", item.MediaTitle)
		}
	}
	if totalOcc != 9 {
		t.Fatalf("expected total occurrences 9 (8 backend + 1 player), got %d", totalOcc)
	}

	detail, err := svc.Detail(frontendID)
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if len(detail.RelatedByRequest) != 3 {
		t.Fatalf("expected 3 related logs by request_id, got %d", len(detail.RelatedByRequest))
	}

	groups, groupTotal, err := svc.ListGroups(repository.ErrorLogFilter{Page: 1, Size: 20})
	if err != nil {
		t.Fatalf("list groups: %v", err)
	}
	if groupTotal != 2 || len(groups) != 2 {
		t.Fatalf("expected 2 distinct error groups, got total=%d len=%d", groupTotal, len(groups))
	}

	stats, err := svc.Stats(24)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats.OpenIssues != 2 || stats.TotalOccurrences != 9 {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	md := FormatErrorLogsMarkdown(logs)
	if !strings.Contains(md, "Nowen Video 报错诊断报告") || !strings.Contains(md, "流浪地球") {
		t.Fatalf("unexpected markdown export: %s", md)
	}
}

func TestZapAndGormHooksCaptureErrors(t *testing.T) {
	baseGorm, attachGorm := NewGormErrorLogger(gormlogger.Default.LogMode(gormlogger.Silent))
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: baseGorm})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.ErrorLog{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	repos := repository.NewRepositories(db)

	zapCfg := zap.NewProductionConfig()
	zapCfg.OutputPaths = []string{"stdout"}
	var attachZap func(*ErrorLogService)
	zlog, err := zapCfg.Build(zap.WrapCore(func(core zapcore.Core) zapcore.Core {
		wrapped, fn := NewErrorLogZapCore(core)
		attachZap = fn
		return wrapped
	}))
	if err != nil {
		t.Fatalf("build zap: %v", err)
	}

	// 启动早期（尚未 attach）产生的 warn 应缓存并在 attach 后写入
	zlog.Sugar().Warnw("early startup warning", "component", "bootstrap")

	svc := NewErrorLogService(repos.ErrorLog, nil)
	defer svc.Close()
	attachZap(svc)
	attachGorm(svc)

	zlog.Sugar().Errorw("scrape provider failed", "provider", "tmdb", "token", "top-secret-token")
	_ = db.Exec("SELECT * FROM non_existent_table_xyz").Error

	svc.Flush()

	logs, total, err := svc.List(repository.ErrorLogFilter{Page: 1, Size: 20})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if total < 3 {
		t.Fatalf("expected at least 3 captured logs (early warn + zap error + gorm error), got %d", total)
	}

	var sawEarly, sawZapError, sawDBError bool
	for _, item := range logs {
		if strings.Contains(item.Message, "early startup warning") {
			sawEarly = true
		}
		if strings.Contains(item.Message, "scrape provider failed") {
			sawZapError = true
			if strings.Contains(item.ContextJSON, "top-secret-token") {
				t.Fatalf("zap field token was not sanitized: %s", item.ContextJSON)
			}
			var fields map[string]any
			if err := json.Unmarshal([]byte(item.ContextJSON), &fields); err != nil {
				t.Fatalf("invalid context json: %v", err)
			}
			if fields["token"] != "[REDACTED]" {
				t.Fatalf("expected redacted token, got %v", fields["token"])
			}
		}
		if item.Source == model.ErrorSourceDatabase && strings.Contains(item.Message, "non_existent_table_xyz") {
			sawDBError = true
		}
	}
	if !sawEarly || !sawZapError || !sawDBError {
		t.Fatalf("missing captured hooks: early=%v zap=%v db=%v", sawEarly, sawZapError, sawDBError)
	}

	// 测试清理与状态更新
	updated, err := svc.UpdateStatus(logs[0].ID, model.ErrorStatusResolved, "已定位修复", "admin")
	if err != nil || updated.Status != model.ErrorStatusResolved || updated.ResolvedBy != "admin" {
		t.Fatalf("update status failed: %+v err=%v", updated, err)
	}
	deleted, err := svc.Cleanup(repository.ErrorLogCleanupOptions{Status: model.ErrorStatusResolved})
	if err != nil || deleted != 1 {
		t.Fatalf("cleanup resolved failed: deleted=%d err=%v", deleted, err)
	}
	_, _ = svc.Cleanup(repository.ErrorLogCleanupOptions{OlderThanDays: 0, ClearAll: true})
	_, afterClear, _ := svc.List(repository.ErrorLogFilter{Page: 1, Size: 10})
	if afterClear != 0 {
		t.Fatalf("expected 0 logs after clear all, got %d", afterClear)
	}
	_ = time.Now()
}

func TestErrorLogEmbyCredentialsRedacted(t *testing.T) {
	cases := []struct{ input, secret string }{
		{"MediaBrowser Client=\"MoviePilot\", Token=\"fixture-quoted-secret\"", "fixture-quoted-secret"},
		{"Authorization: Basic Zml4dHVyZTpzZWNyZXQ=", "Zml4dHVyZTpzZWNyZXQ="},
		{"X-Emby-Authorization: MediaBrowser Token=\"fixture-header-secret\", Device=\"client\"", "fixture-header-secret"},
		{"Cookie: a=fixture-cookie-a; b=fixture-cookie-b", "fixture-cookie-b"},
		{`{"api_key":"fixture-truncated-key"`, "fixture-truncated-key"},
		{"GET /emby/Items?sig=fixture-signature", "fixture-signature"},
	}
	for _, tc := range cases {
		if got := SanitizeText(tc.input); strings.Contains(got, tc.secret) {
			t.Fatalf("plaintext credential was not removed: %q", got)
		}
	}
	for _, query := range []string{
		"Sig=fixture-secret&Signature=fixture-secret&API-Key=fixture-secret&page=3",
		"api%5fkey=fixture-secret&bad=%ZZ",
		"api_key=fixture-secret&note=token%3Dfixture-secret",
	} {
		if got := SanitizeQueryString(query); strings.Contains(got, "fixture-secret") {
			t.Fatalf("query credential was not removed: %q", got)
		}
	}
	if got := SanitizeQueryString("sig=private&page=3"); !strings.Contains(got, "page=3") {
		t.Fatalf("lost pagination diagnostic: %q", got)
	}
}
