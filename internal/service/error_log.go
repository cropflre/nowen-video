package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"github.com/nowen-video/nowen-video/internal/version"
	"go.uber.org/zap/zapcore"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

const (
	errorLogQueueSize           = 2048
	errorLogBatchMax            = 50
	errorLogFlushInterval       = 250 * time.Millisecond
	errorLogStormWindow         = 15 * time.Second
	errorLogStormDetailLimit    = 3
	errorLogDefaultRetainDays   = 30
	errorLogDefaultMaxRows      = 50000
	errorLogMaxFieldLen         = 8192
	errorLogMaxStackLen         = 24576
	errorLogMaxContextLen       = 32768
	errorLogMaxBreadcrumbsLen   = 65536
	errorLogEarlyBufferCapacity = 256
)

var (
	reUUID         = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)
	reLongHex      = regexp.MustCompile(`\b[0-9a-fA-F]{16,}\b`)
	reIPv4         = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}(?::\d+)?\b`)
	reNumbers      = regexp.MustCompile(`\b\d{4,}\b`)
	reInlineSecret = regexp.MustCompile(`(?i)((?:token|api[_-]?key|password|passwd|pwd|secret|cookie|authorization|access[_-]?token|refresh[_-]?token|signature|sig|credential|private[_-]?key|session[_-]?key)["']?\s*[=:]\s*)(?:"(?:[^"\\]|\\.)*(?:"|$)|'[^']*(?:'|$)|[^\s&;,}"']+)`)
	reAuthLine     = regexp.MustCompile(`(?im)((?:^|\s)(?:x-emby-|proxy-)?authorization\s*:\s*)([^\r\n]+)`)
	reCookieLine   = regexp.MustCompile(`(?im)((?:^|\s)(?:set-)?cookie\s*:\s*)([^\r\n]+)`)
	reBearer       = regexp.MustCompile(`(?i)(Bearer\s+)([A-Za-z0-9._\-+/=]+)`)

	sensitiveKeyFragments = []string{
		"password", "passwd", "pwd", "token", "secret", "cookie",
		"authorization", "api_key", "apikey", "jwt", "credential", "session_key",
		"private_key", "client_secret", "x-api-key",
	}
)

type stormWindowState struct {
	windowStart time.Time
	detailCount int
	mergedCount int
	lastSeen    time.Time
}

// ErrorLogService 全链路报错日志采集、脱敏、指纹聚合与查询服务
type ErrorLogService struct {
	repo      *repository.ErrorLogRepo
	mediaRepo *repository.MediaRepo

	queue     chan *model.ErrorLog
	flushCh   chan chan struct{}
	stopCh    chan struct{}
	doneCh    chan struct{}
	closeOnce sync.Once
	closed    atomic.Bool
	dropped   atomic.Int64

	stormMu    sync.Mutex
	stormState map[string]*stormWindowState
}

func NewErrorLogService(repo *repository.ErrorLogRepo, mediaRepo *repository.MediaRepo) *ErrorLogService {
	svc := &ErrorLogService{
		repo:       repo,
		mediaRepo:  mediaRepo,
		queue:      make(chan *model.ErrorLog, errorLogQueueSize),
		flushCh:    make(chan chan struct{}, 16),
		stopCh:     make(chan struct{}),
		doneCh:     make(chan struct{}),
		stormState: make(map[string]*stormWindowState),
	}
	go svc.runWorker()
	return svc
}

// Record 异步记录一条报错日志（自动脱敏、分类、计算指纹、防风暴合并，绝不阻塞调用方）
func (s *ErrorLogService) Record(entry *model.ErrorLog) string {
	if s == nil || entry == nil || s.closed.Load() {
		return ""
	}
	prepared := s.prepareEntry(entry)
	if prepared == nil {
		return ""
	}

	select {
	case s.queue <- prepared:
		return prepared.ID
	default:
		s.dropped.Add(1)
		return prepared.ID
	}
}

// RecordSync 同步写入一条报错日志（用于测试报错或关键立即落盘场景）
func (s *ErrorLogService) RecordSync(entry *model.ErrorLog) (*model.ErrorLog, error) {
	if s == nil || s.repo == nil || entry == nil {
		return nil, errors.New("error log service unavailable")
	}
	prepared := s.prepareEntry(entry)
	if err := s.repo.Create(prepared); err != nil {
		return nil, err
	}
	return prepared, nil
}

// Flush 等待内存队列全部刷盘
func (s *ErrorLogService) Flush() {
	if s == nil || s.closed.Load() {
		return
	}
	ack := make(chan struct{})
	select {
	case s.flushCh <- ack:
		select {
		case <-ack:
		case <-time.After(3 * time.Second):
		}
	case <-s.doneCh:
	case <-time.After(time.Second):
	}
}

// Close 优雅停止后台协程并将队列剩余日志全部刷盘
func (s *ErrorLogService) Close() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() {
		s.closed.Store(true)
		close(s.stopCh)
		select {
		case <-s.doneCh:
		case <-time.After(5 * time.Second):
		}
	})
}

func (s *ErrorLogService) DroppedCount() int64 {
	if s == nil {
		return 0
	}
	return s.dropped.Load()
}

func (s *ErrorLogService) runWorker() {
	defer close(s.doneCh)
	ticker := time.NewTicker(errorLogFlushInterval)
	defer ticker.Stop()

	batch := make([]*model.ErrorLog, 0, errorLogBatchMax)

	flushBatch := func() {
		if len(batch) == 0 {
			return
		}
		s.persistBatch(batch)
		batch = batch[:0]
	}

	for {
		select {
		case item := <-s.queue:
			if item != nil {
				batch = append(batch, item)
				if len(batch) >= errorLogBatchMax {
					flushBatch()
				}
			}
		case <-ticker.C:
			flushBatch()
		case ack := <-s.flushCh:
			for {
				select {
				case item := <-s.queue:
					if item != nil {
						batch = append(batch, item)
						if len(batch) >= errorLogBatchMax {
							flushBatch()
						}
					}
				default:
					goto drained
				}
			}
		drained:
			flushBatch()
			close(ack)
		case <-s.stopCh:
			for {
				select {
				case item := <-s.queue:
					if item != nil {
						batch = append(batch, item)
					}
				default:
					flushBatch()
					return
				}
			}
		}
	}
}

func (s *ErrorLogService) persistBatch(entries []*model.ErrorLog) {
	if s.repo == nil || len(entries) == 0 {
		return
	}

	toInsert := make([]*model.ErrorLog, 0, len(entries))
	mergedCounts := make(map[string]struct {
		delta    int
		lastSeen time.Time
		sample   *model.ErrorLog
	})

	now := time.Now()
	s.stormMu.Lock()
	// 定期清理过期防风暴窗口
	if len(s.stormState) > 512 {
		for fp, st := range s.stormState {
			if now.Sub(st.windowStart) > errorLogStormWindow*2 {
				delete(s.stormState, fp)
			}
		}
	}

	for _, entry := range entries {
		// 仅对常规高并发来源做防风暴合并，panic 始终保留完整条目
		if entry.Source == model.ErrorSourcePanic {
			toInsert = append(toInsert, entry)
			continue
		}
		st, ok := s.stormState[entry.Fingerprint]
		if !ok || now.Sub(st.windowStart) > errorLogStormWindow {
			st = &stormWindowState{windowStart: now, lastSeen: entry.LastSeenAt}
			s.stormState[entry.Fingerprint] = st
		}
		if st.detailCount < errorLogStormDetailLimit {
			st.detailCount++
			st.lastSeen = entry.LastSeenAt
			toInsert = append(toInsert, entry)
		} else {
			st.mergedCount += entry.OccurrenceCount
			st.lastSeen = entry.LastSeenAt
			agg := mergedCounts[entry.Fingerprint]
			agg.delta += entry.OccurrenceCount
			if entry.LastSeenAt.After(agg.lastSeen) {
				agg.lastSeen = entry.LastSeenAt
			}
			agg.sample = entry
			mergedCounts[entry.Fingerprint] = agg
		}
	}
	s.stormMu.Unlock()

	// 补全关联媒体标题（轻量查询，失败忽略）
	if s.mediaRepo != nil {
		for _, entry := range toInsert {
			if entry.MediaID != "" && (entry.MediaTitle == "" || entry.LibraryID == "") {
				if m, err := s.mediaRepo.FindByID(entry.MediaID); err == nil && m != nil {
					if entry.MediaTitle == "" {
						entry.MediaTitle = m.Title
					}
					if entry.LibraryID == "" {
						entry.LibraryID = m.LibraryID
					}
				}
			}
		}
	}

	if len(toInsert) > 0 {
		if err := s.repo.CreateBatch(toInsert); err != nil {
			fmt.Fprintf(os.Stderr, "[error-log] batch write failed: %v\n", err)
		}
	}

	for fp, agg := range mergedCounts {
		updated, err := s.repo.IncrementRecentOccurrence(fp, now.Add(-errorLogStormWindow*4), agg.delta, agg.lastSeen)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[error-log] merge occurrence failed (%s): %v\n", fp, err)
			continue
		}
		if !updated && agg.sample != nil {
			agg.sample.OccurrenceCount = agg.delta
			_ = s.repo.Create(agg.sample)
		}
	}
}

func (s *ErrorLogService) prepareEntry(raw *model.ErrorLog) *model.ErrorLog {
	now := time.Now()
	e := *raw
	if e.ID == "" {
		e.ID = uuid.New().String()
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = now
	}
	if e.FirstSeenAt.IsZero() {
		e.FirstSeenAt = e.CreatedAt
	}
	if e.LastSeenAt.IsZero() {
		e.LastSeenAt = e.CreatedAt
	}
	if e.OccurrenceCount <= 0 {
		e.OccurrenceCount = 1
	}
	if !model.IsValidErrorStatus(e.Status) {
		e.Status = model.ErrorStatusOpen
	}

	e.Level = normalizeErrorLevel(e.Level)
	e.Source = normalizeErrorSource(e.Source)
	e.Message = TruncateString(SanitizeText(strings.TrimSpace(e.Message)), errorLogMaxFieldLen)
	e.Title = TruncateString(SanitizeText(strings.TrimSpace(e.Title)), 300)
	if e.Title == "" {
		e.Title = deriveTitleFromMessage(e.Message, e.ErrorCode, e.StatusCode, e.Path)
	}
	if e.Message == "" {
		e.Message = e.Title
	}
	if e.Category == "" {
		e.Category = InferErrorCategory(e.Source, e.Path, e.Caller, e.Title+" "+e.Message)
	} else {
		e.Category = strings.ToLower(strings.TrimSpace(e.Category))
	}

	e.StackTrace = TruncateString(SanitizeText(e.StackTrace), errorLogMaxStackLen)
	e.ComponentStack = TruncateString(SanitizeText(e.ComponentStack), errorLogMaxFieldLen)
	e.Caller = TruncateString(strings.TrimSpace(e.Caller), 300)
	e.FunctionName = TruncateString(strings.TrimSpace(e.FunctionName), 300)
	e.Path = TruncateString(SanitizeQueryInURL(strings.TrimSpace(e.Path)), 512)
	e.Route = TruncateString(strings.TrimSpace(e.Route), 256)
	e.Query = TruncateString(SanitizeQueryString(e.Query), 2048)
	e.PageURL = TruncateString(SanitizeQueryInURL(strings.TrimSpace(e.PageURL)), 1024)
	e.RequestHeaders = TruncateString(SanitizeJSONString(e.RequestHeaders), errorLogMaxFieldLen)
	e.RequestBody = TruncateString(SanitizeBodyString(e.RequestBody), errorLogMaxFieldLen)
	e.ResponseBody = TruncateString(SanitizeBodyString(e.ResponseBody), errorLogMaxFieldLen)
	e.ContextJSON = TruncateString(SanitizeJSONString(e.ContextJSON), errorLogMaxContextLen)
	e.BreadcrumbsJSON = TruncateString(SanitizeJSONString(e.BreadcrumbsJSON), errorLogMaxBreadcrumbsLen)
	e.ClientEnvJSON = TruncateString(SanitizeJSONString(e.ClientEnvJSON), errorLogMaxFieldLen)

	if e.ServerEnvJSON == "" {
		e.ServerEnvJSON = BuildServerEnvSnapshot()
	} else {
		e.ServerEnvJSON = TruncateString(SanitizeJSONString(e.ServerEnvJSON), errorLogMaxFieldLen)
	}
	if e.AppVersion == "" {
		e.AppVersion = version.Current()
	}
	if e.ClientPlatform == "" {
		e.ClientPlatform = detectPlatformFromUA(e.Source, e.UserAgent)
	}
	if e.Fingerprint == "" {
		e.Fingerprint = ComputeErrorFingerprint(e.Source, e.Category, e.ErrorCode, e.StatusCode, e.Route, e.Path, e.Caller, e.Message)
	}
	return &e
}

// ==================== 查询与管理方法 ====================

func (s *ErrorLogService) List(filter repository.ErrorLogFilter) ([]model.ErrorLog, int64, error) {
	s.Flush()
	return s.repo.List(filter)
}

func (s *ErrorLogService) ListGroups(filter repository.ErrorLogFilter) ([]repository.ErrorLogGroup, int64, error) {
	s.Flush()
	return s.repo.ListGroups(filter)
}

func (s *ErrorLogService) Stats(hours int) (*repository.ErrorLogStats, error) {
	s.Flush()
	return s.repo.Stats(hours)
}

type ErrorLogDetail struct {
	Log                 *model.ErrorLog  `json:"log"`
	RelatedByRequest    []model.ErrorLog `json:"related_by_request"`
	RecentByFingerprint []model.ErrorLog `json:"recent_by_fingerprint"`
}

func (s *ErrorLogService) Detail(id string) (*ErrorLogDetail, error) {
	s.Flush()
	entry, err := s.repo.GetByID(id)
	if err != nil {
		return nil, err
	}
	related, _ := s.repo.ListByRequestID(entry.RequestID, entry.ID, 30)
	if related == nil {
		related = []model.ErrorLog{}
	}
	recent, _ := s.repo.ListByFingerprint(entry.Fingerprint, entry.ID, 15)
	if recent == nil {
		recent = []model.ErrorLog{}
	}
	return &ErrorLogDetail{
		Log:                 entry,
		RelatedByRequest:    related,
		RecentByFingerprint: recent,
	}, nil
}

func (s *ErrorLogService) UpdateStatus(id, status, note, resolvedBy string) (*model.ErrorLog, error) {
	s.Flush()
	if !model.IsValidErrorStatus(status) {
		return nil, fmt.Errorf("无效的状态值: %s", status)
	}
	return s.repo.UpdateStatus(id, status, TruncateString(strings.TrimSpace(note), 2000), resolvedBy)
}

func (s *ErrorLogService) UpdateFingerprintStatus(fingerprint, status, note, resolvedBy string) (int64, error) {
	s.Flush()
	if !model.IsValidErrorStatus(status) {
		return 0, fmt.Errorf("无效的状态值: %s", status)
	}
	return s.repo.UpdateStatusByFingerprint(fingerprint, status, TruncateString(strings.TrimSpace(note), 2000), resolvedBy)
}

func (s *ErrorLogService) DeleteByID(id string) error {
	s.Flush()
	return s.repo.DeleteByID(id)
}

func (s *ErrorLogService) Cleanup(opts repository.ErrorLogCleanupOptions) (int64, error) {
	s.Flush()
	return s.repo.Cleanup(opts)
}

// RunMaintenance 定期清理过期与超上限日志
func (s *ErrorLogService) RunMaintenance() {
	if s == nil || s.repo == nil {
		return
	}
	_, _ = s.repo.Cleanup(repository.ErrorLogCleanupOptions{OlderThanDays: errorLogDefaultRetainDays})
	_, _ = s.repo.TrimMaxRows(errorLogDefaultMaxRows)
}

// ==================== 诊断报告导出 ====================

func FormatErrorLogsMarkdown(logs []model.ErrorLog) string {
	var b strings.Builder
	b.WriteString("# Nowen Video 报错诊断报告\n\n")
	b.WriteString(fmt.Sprintf("- 生成时间: %s\n", time.Now().Format(time.RFC3339)))
	b.WriteString(fmt.Sprintf("- 服务端版本: v%s (%s / %s_%s)\n", version.Current(), runtime.Version(), runtime.GOOS, runtime.GOARCH))
	b.WriteString(fmt.Sprintf("- 报错条数: %d\n\n", len(logs)))

	for i, item := range logs {
		b.WriteString(fmt.Sprintf("## %d. [%s][%s/%s] %s\n\n", i+1, strings.ToUpper(item.Level), item.Source, item.Category, item.Title))
		b.WriteString(fmt.Sprintf("- **ID**: `%s`\n", item.ID))
		b.WriteString(fmt.Sprintf("- **问题指纹**: `%s` (发生次数: %d, 状态: `%s`)\n", item.Fingerprint, item.OccurrenceCount, item.Status))
		b.WriteString(fmt.Sprintf("- **时间**: 首次 `%s` / 最近 `%s`\n", item.FirstSeenAt.Format(time.RFC3339), item.LastSeenAt.Format(time.RFC3339)))
		if item.RequestID != "" {
			b.WriteString(fmt.Sprintf("- **Request ID**: `%s`\n", item.RequestID))
		}
		if item.ErrorCode != "" {
			b.WriteString(fmt.Sprintf("- **错误码**: `%s`\n", item.ErrorCode))
		}
		if item.Method != "" || item.Path != "" || item.StatusCode > 0 {
			b.WriteString(fmt.Sprintf("- **请求**: `%s %s` (状态码: %d, 耗时: %dms)\n", item.Method, item.Path, item.StatusCode, item.LatencyMs))
		}
		if item.Query != "" {
			b.WriteString(fmt.Sprintf("- **查询参数**: `%s`\n", item.Query))
		}
		if item.PageURL != "" {
			b.WriteString(fmt.Sprintf("- **页面地址**: `%s`\n", item.PageURL))
		}
		if item.Username != "" || item.UserID != "" || item.ClientIP != "" {
			b.WriteString(fmt.Sprintf("- **用户/客户端**: user=`%s` (id=`%s`, role=`%s`), ip=`%s`, platform=`%s`, app=`%s`\n",
				item.Username, item.UserID, item.UserRole, item.ClientIP, item.ClientPlatform, item.AppVersion))
		}
		if item.UserAgent != "" {
			b.WriteString(fmt.Sprintf("- **User-Agent**: `%s`\n", item.UserAgent))
		}
		if item.MediaID != "" || item.MediaTitle != "" {
			b.WriteString(fmt.Sprintf("- **关联媒体**: `%s` (id=`%s`, library=`%s`)\n", item.MediaTitle, item.MediaID, item.LibraryID))
		}
		if item.Caller != "" || item.FunctionName != "" {
			b.WriteString(fmt.Sprintf("- **代码位置**: `%s` %s\n", item.Caller, item.FunctionName))
		}
		b.WriteString("\n### 错误详情\n\n```\n" + item.Message + "\n```\n\n")
		if item.StackTrace != "" {
			b.WriteString("### 调用堆栈\n\n```\n" + item.StackTrace + "\n```\n\n")
		}
		if item.ComponentStack != "" {
			b.WriteString("### React 组件堆栈\n\n```\n" + item.ComponentStack + "\n```\n\n")
		}
		if item.RequestHeaders != "" {
			b.WriteString("### 请求头\n\n```json\n" + prettyJSONOrRaw(item.RequestHeaders) + "\n```\n\n")
		}
		if item.RequestBody != "" {
			b.WriteString("### 请求体\n\n```json\n" + prettyJSONOrRaw(item.RequestBody) + "\n```\n\n")
		}
		if item.ResponseBody != "" {
			b.WriteString("### 响应体\n\n```json\n" + prettyJSONOrRaw(item.ResponseBody) + "\n```\n\n")
		}
		if item.BreadcrumbsJSON != "" {
			b.WriteString("### 用户操作轨迹 (Breadcrumbs)\n\n```json\n" + prettyJSONOrRaw(item.BreadcrumbsJSON) + "\n```\n\n")
		}
		if item.ContextJSON != "" {
			b.WriteString("### 诊断上下文\n\n```json\n" + prettyJSONOrRaw(item.ContextJSON) + "\n```\n\n")
		}
		if item.ClientEnvJSON != "" {
			b.WriteString("### 客户端环境\n\n```json\n" + prettyJSONOrRaw(item.ClientEnvJSON) + "\n```\n\n")
		}
		if item.ServerEnvJSON != "" {
			b.WriteString("### 服务端环境\n\n```json\n" + prettyJSONOrRaw(item.ServerEnvJSON) + "\n```\n\n")
		}
		b.WriteString("---\n\n")
	}
	return b.String()
}

// ==================== Zap Hook Core（全量捕获后端 Warn/Error/Panic） ====================

// ErrorLogZapCore 包装现有 zapcore.Core，将所有后端 Warn 及以上日志实时结构化写入报错日志模块
type ErrorLogZapCore struct {
	inner  zapcore.Core
	fields []zapcore.Field
	shared *zapHookShared
}

type zapHookShared struct {
	mu          sync.Mutex
	svc         *ErrorLogService
	earlyBuffer []*model.ErrorLog
}

func NewErrorLogZapCore(inner zapcore.Core) (*ErrorLogZapCore, func(*ErrorLogService)) {
	shared := &zapHookShared{
		earlyBuffer: make([]*model.ErrorLog, 0, 32),
	}
	core := &ErrorLogZapCore{
		inner:  inner,
		shared: shared,
	}
	attach := func(svc *ErrorLogService) {
		shared.mu.Lock()
		shared.svc = svc
		buffered := shared.earlyBuffer
		shared.earlyBuffer = nil
		shared.mu.Unlock()
		if svc != nil {
			for _, item := range buffered {
				svc.Record(item)
			}
		}
	}
	return core, attach
}

func (c *ErrorLogZapCore) Enabled(lvl zapcore.Level) bool {
	return c.inner.Enabled(lvl) || lvl >= zapcore.WarnLevel
}

func (c *ErrorLogZapCore) With(fields []zapcore.Field) zapcore.Core {
	merged := make([]zapcore.Field, 0, len(c.fields)+len(fields))
	merged = append(merged, c.fields...)
	merged = append(merged, fields...)
	return &ErrorLogZapCore{
		inner:  c.inner.With(fields),
		fields: merged,
		shared: c.shared,
	}
}

func (c *ErrorLogZapCore) Check(ent zapcore.Entry, ce *zapcore.CheckedEntry) *zapcore.CheckedEntry {
	if c.inner.Enabled(ent.Level) {
		ce = c.inner.Check(ent, ce)
	}
	if ent.Level >= zapcore.WarnLevel {
		ce = ce.AddCore(ent, c)
	}
	return ce
}

func (c *ErrorLogZapCore) Write(ent zapcore.Entry, fields []zapcore.Field) error {
	if ent.Level < zapcore.WarnLevel {
		return nil
	}
	// 跳过报错日志自身产生的日志，避免递归
	if strings.Contains(ent.Caller.File, "error_log.go") || strings.Contains(ent.Caller.File, "error_capture.go") {
		return nil
	}

	level := model.ErrorLevelWarn
	if ent.Level >= zapcore.DPanicLevel {
		level = model.ErrorLevelFatal
	} else if ent.Level >= zapcore.ErrorLevel {
		level = model.ErrorLevelError
	}

	enc := zapcore.NewMapObjectEncoder()
	for _, f := range c.fields {
		f.AddTo(enc)
	}
	for _, f := range fields {
		f.AddTo(enc)
	}

	ctxJSON := ""
	if len(enc.Fields) > 0 {
		if raw, err := json.Marshal(enc.Fields); err == nil {
			ctxJSON = string(raw)
		}
	}

	caller := ""
	funcName := ""
	if ent.Caller.Defined {
		caller = shortenSourceFile(ent.Caller.File) + ":" + strconv.Itoa(ent.Caller.Line)
		funcName = ent.Caller.Function
	}

	stack := ent.Stack
	if stack == "" && ent.Level >= zapcore.ErrorLevel {
		stack = captureFilteredStack(4)
	}

	entry := &model.ErrorLog{
		Source:         model.ErrorSourceBackend,
		Level:          level,
		Message:        ent.Message,
		StackTrace:     stack,
		Caller:         caller,
		FunctionName:   funcName,
		ClientPlatform: "server",
		ContextJSON:    ctxJSON,
		CreatedAt:      ent.Time,
		FirstSeenAt:    ent.Time,
		LastSeenAt:     ent.Time,
	}
	if reqID, ok := enc.Fields["request_id"].(string); ok {
		entry.RequestID = reqID
	}
	if mediaID, ok := enc.Fields["media_id"].(string); ok {
		entry.MediaID = mediaID
	}
	if userID, ok := enc.Fields["user_id"].(string); ok {
		entry.UserID = userID
	}

	c.shared.mu.Lock()
	svc := c.shared.svc
	if svc == nil {
		if len(c.shared.earlyBuffer) < errorLogEarlyBufferCapacity {
			c.shared.earlyBuffer = append(c.shared.earlyBuffer, entry)
		}
		c.shared.mu.Unlock()
		return nil
	}
	c.shared.mu.Unlock()

	svc.Record(entry)
	return nil
}

func (c *ErrorLogZapCore) Sync() error {
	return c.inner.Sync()
}

// ==================== GORM 数据库报错拦截器 ====================

type gormErrorHookLogger struct {
	base   gormlogger.Interface
	shared *gormHookShared
}

type gormHookShared struct {
	mu  sync.Mutex
	svc *ErrorLogService
}

func NewGormErrorLogger(base gormlogger.Interface) (gormlogger.Interface, func(*ErrorLogService)) {
	shared := &gormHookShared{}
	attach := func(svc *ErrorLogService) {
		shared.mu.Lock()
		shared.svc = svc
		shared.mu.Unlock()
	}
	return &gormErrorHookLogger{base: base, shared: shared}, attach
}

func (l *gormErrorHookLogger) LogMode(level gormlogger.LogLevel) gormlogger.Interface {
	return &gormErrorHookLogger{base: l.base.LogMode(level), shared: l.shared}
}

func (l *gormErrorHookLogger) Info(ctx context.Context, msg string, data ...interface{}) {
	l.base.Info(ctx, msg, data...)
}

func (l *gormErrorHookLogger) Warn(ctx context.Context, msg string, data ...interface{}) {
	l.base.Warn(ctx, msg, data...)
}

func (l *gormErrorHookLogger) Error(ctx context.Context, msg string, data ...interface{}) {
	l.base.Error(ctx, msg, data...)
}

func (l *gormErrorHookLogger) Trace(ctx context.Context, begin time.Time, fc func() (sql string, rowsAffected int64), err error) {
	l.base.Trace(ctx, begin, fc, err)
	if err == nil || errors.Is(err, gorm.ErrRecordNotFound) {
		return
	}
	sqlStr, rows := fc()
	// 防止记录 error_logs 表自身报错产生递归死循环
	if strings.Contains(sqlStr, "error_logs") {
		return
	}
	l.shared.mu.Lock()
	svc := l.shared.svc
	l.shared.mu.Unlock()
	if svc == nil {
		return
	}

	elapsed := time.Since(begin)
	ctxMap := map[string]any{
		"sql":           TruncateString(SanitizeText(sqlStr), 2048),
		"rows_affected": rows,
		"elapsed_ms":    elapsed.Milliseconds(),
	}
	ctxBytes, _ := json.Marshal(ctxMap)

	svc.Record(&model.ErrorLog{
		Source:         model.ErrorSourceDatabase,
		Category:       "database",
		Level:          model.ErrorLevelError,
		ErrorCode:      "SQL_ERROR",
		Title:          "数据库执行失败: " + TruncateString(err.Error(), 180),
		Message:        err.Error(),
		StackTrace:     captureFilteredStack(4),
		LatencyMs:      elapsed.Milliseconds(),
		ClientPlatform: "server",
		ContextJSON:    string(ctxBytes),
	})
}

// ==================== 脱敏、指纹与分类工具 ====================

func normalizeErrorLevel(level string) string {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "fatal", "panic", "dpanic", "critical":
		return model.ErrorLevelFatal
	case "warn", "warning":
		return model.ErrorLevelWarn
	default:
		return model.ErrorLevelError
	}
}

func normalizeErrorSource(src string) string {
	switch strings.ToLower(strings.TrimSpace(src)) {
	case model.ErrorSourceBackend, model.ErrorSourceHTTP, model.ErrorSourceFrontend,
		model.ErrorSourcePlayer, model.ErrorSourceDatabase, model.ErrorSourcePanic:
		return strings.ToLower(strings.TrimSpace(src))
	default:
		return model.ErrorSourceBackend
	}
}

func InferErrorCategory(source, path, caller, text string) string {
	combined := strings.ToLower(path + " " + caller + " " + text)
	switch {
	case source == model.ErrorSourceDatabase || strings.Contains(combined, "sqlite") || strings.Contains(combined, "gorm") || strings.Contains(combined, "database is locked"):
		return "database"
	case source == model.ErrorSourcePlayer || strings.Contains(combined, "/playback/") || strings.Contains(combined, "/stream/") || strings.Contains(combined, "hls") || strings.Contains(combined, "media_err") || strings.Contains(combined, "playback"):
		if strings.Contains(combined, "transcode") || strings.Contains(combined, "ffmpeg") {
			return "transcode"
		}
		return "playback"
	case strings.Contains(combined, "transcode") || strings.Contains(combined, "ffmpeg") || strings.Contains(combined, "ffprobe"):
		return "transcode"
	case strings.Contains(combined, "danmaku") || strings.Contains(combined, "弹幕"):
		return "danmaku"
	case strings.Contains(combined, "subtitle") || strings.Contains(combined, "字幕"):
		return "subtitle"
	case strings.Contains(combined, "adult-scraper") || strings.Contains(combined, "/jav/") || strings.Contains(combined, "jav_"):
		return "jav"
	case strings.Contains(combined, "scrape") || strings.Contains(combined, "tmdb") || strings.Contains(combined, "douban") || strings.Contains(combined, "bangumi") || strings.Contains(combined, "thetvdb") || strings.Contains(combined, "metadata") || strings.Contains(combined, "刮削"):
		return "scraper"
	case strings.Contains(combined, "scanner") || strings.Contains(combined, "/scan") || strings.Contains(combined, "library"):
		return "scanner"
	case strings.Contains(combined, "webdav") || strings.Contains(combined, "alist") || strings.Contains(combined, "/storage/") || strings.Contains(combined, "s3") || strings.Contains(combined, "strm"):
		return "storage"
	case strings.Contains(combined, "/auth/") || strings.Contains(combined, "jwt") || strings.Contains(combined, "登录") || strings.Contains(combined, "令牌") || strings.Contains(combined, "权限") || strings.Contains(combined, "device_session"):
		return "auth"
	case strings.Contains(combined, "emby") || strings.Contains(combined, "jellyfin"):
		return "emby"
	case strings.Contains(combined, "/ai/") || strings.Contains(combined, "ai_"):
		return "ai"
	case strings.Contains(combined, "proxy") || strings.Contains(combined, "timeout") || strings.Contains(combined, "dial tcp") || strings.Contains(combined, "network") || strings.Contains(combined, "econn"):
		return "network"
	case source == model.ErrorSourceFrontend:
		return "ui"
	case source == model.ErrorSourceHTTP:
		return "api"
	default:
		return "system"
	}
}

func ComputeErrorFingerprint(source, category, errorCode string, statusCode int, route, path, caller, message string) string {
	normPath := route
	if normPath == "" {
		normPath = normalizeDynamicTokens(path)
	}
	normMsg := normalizeDynamicTokens(firstLine(message))
	if len(normMsg) > 160 {
		normMsg = normMsg[:160]
	}
	raw := fmt.Sprintf("%s|%s|%s|%d|%s|%s|%s",
		strings.ToLower(source),
		strings.ToLower(category),
		strings.ToLower(errorCode),
		statusCode,
		normPath,
		caller,
		normMsg,
	)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:8])
}

func normalizeDynamicTokens(s string) string {
	s = strings.TrimSpace(s)
	s = reUUID.ReplaceAllString(s, "<uuid>")
	s = reIPv4.ReplaceAllString(s, "<ip>")
	s = reLongHex.ReplaceAllString(s, "<hex>")
	s = reNumbers.ReplaceAllString(s, "<num>")
	return s
}

func deriveTitleFromMessage(msg, code string, statusCode int, path string) string {
	line := strings.TrimSpace(firstLine(msg))
	if line != "" {
		return TruncateString(line, 180)
	}
	if statusCode > 0 && path != "" {
		return fmt.Sprintf("HTTP %d %s", statusCode, path)
	}
	if code != "" {
		return code
	}
	return "未命名错误"
}

func firstLine(s string) string {
	if idx := strings.IndexAny(s, "\r\n"); idx >= 0 {
		return s[:idx]
	}
	return s
}

func TruncateString(s string, maxLen int) string {
	if maxLen <= 0 || len(s) <= maxLen {
		return s
	}
	// 按 UTF-8 rune 安全截断
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "...(truncated)"
}

func SanitizeText(s string) string {
	if s == "" {
		return ""
	}
	s = reAuthLine.ReplaceAllString(s, "${1}[REDACTED]")
	s = reCookieLine.ReplaceAllString(s, "${1}[REDACTED]")
	s = reBearer.ReplaceAllString(s, "${1}[REDACTED]")
	s = reInlineSecret.ReplaceAllString(s, "${1}[REDACTED]")
	return s
}

func SanitizeQueryString(rawQuery string) string {
	rawQuery = strings.TrimSpace(rawQuery)
	if rawQuery == "" {
		return ""
	}
	vals, err := url.ParseQuery(rawQuery)
	if err != nil {
		// Fail closed: malformed parameter escaping can conceal credential names.
		return "[REDACTED: malformed query]"
	}
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make(url.Values, len(vals))
	for _, k := range keys {
		if isSensitiveKey(k) {
			out.Set(k, "[REDACTED]")
		} else {
			for _, value := range vals[k] {
				out.Add(k, SanitizeText(value))
			}
		}
	}
	return out.Encode()
}

func SanitizeQueryInURL(rawURL string) string {
	if !strings.Contains(rawURL, "?") {
		return rawURL
	}
	base, query, _ := strings.Cut(rawURL, "?")
	sanitized := SanitizeQueryString(query)
	if sanitized == "" {
		return base
	}
	return base + "?" + sanitized
}

func SanitizeBodyString(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "{") || strings.HasPrefix(raw, "[") {
		return SanitizeJSONString(raw)
	}
	return SanitizeText(raw)
}

func SanitizeJSONString(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var parsed any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return SanitizeText(raw)
	}
	cleaned := sanitizeAny(parsed, 0)
	out, err := json.Marshal(cleaned)
	if err != nil {
		return SanitizeText(raw)
	}
	return string(out)
}

func sanitizeAny(v any, depth int) any {
	if depth > 8 {
		return "[MAX_DEPTH]"
	}
	switch val := v.(type) {
	case map[string]any:
		res := make(map[string]any, len(val))
		for k, item := range val {
			if isSensitiveKey(k) {
				res[k] = "[REDACTED]"
			} else {
				res[k] = sanitizeAny(item, depth+1)
			}
		}
		return res
	case []any:
		limit := len(val)
		if limit > 100 {
			limit = 100
		}
		res := make([]any, limit)
		for i := 0; i < limit; i++ {
			res[i] = sanitizeAny(val[i], depth+1)
		}
		return res
	case string:
		return TruncateString(SanitizeText(val), 4096)
	default:
		return val
	}
}

func isSensitiveKey(k string) bool {
	lower := strings.NewReplacer("-", "_", " ", "_").Replace(strings.ToLower(strings.TrimSpace(k)))
	if lower == "sig" || lower == "signature" {
		return true
	}
	for _, frag := range sensitiveKeyFragments {
		if strings.Contains(lower, frag) {
			return true
		}
	}
	return false
}

func BuildServerEnvSnapshot() string {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	env := map[string]any{
		"version":        version.Current(),
		"go_version":     runtime.Version(),
		"os":             runtime.GOOS,
		"arch":           runtime.GOARCH,
		"cpus":           runtime.NumCPU(),
		"goroutines":     runtime.NumGoroutine(),
		"heap_alloc_mb":  round2(float64(mem.Alloc) / 1024 / 1024),
		"process_sys_mb": round2(float64(mem.Sys) / 1024 / 1024),
	}
	raw, _ := json.Marshal(env)
	return string(raw)
}

func round2(v float64) float64 {
	return float64(int(v*100+0.5)) / 100
}

func detectPlatformFromUA(source, ua string) string {
	if source == model.ErrorSourceBackend || source == model.ErrorSourceDatabase {
		return "server"
	}
	lower := strings.ToLower(ua)
	switch {
	case strings.Contains(lower, "tauri") || strings.Contains(lower, "nowen-desktop"):
		return "desktop"
	case strings.Contains(lower, "emby") || strings.Contains(lower, "infuse") || strings.Contains(lower, "hills") || strings.Contains(lower, "yamby"):
		return "emby"
	case strings.Contains(lower, "android"):
		return "android"
	case strings.Contains(lower, "iphone") || strings.Contains(lower, "ipad") || strings.Contains(lower, "mobile"):
		return "mobile"
	case lower != "":
		return "web"
	default:
		return "server"
	}
}

func shortenSourceFile(full string) string {
	full = filepath.ToSlash(full)
	if idx := strings.Index(full, "/internal/"); idx >= 0 {
		return full[idx+1:]
	}
	if idx := strings.Index(full, "/cmd/"); idx >= 0 {
		return full[idx+1:]
	}
	return filepath.Base(full)
}

func captureFilteredStack(skip int) string {
	raw := string(debug.Stack())
	lines := strings.Split(raw, "\n")
	if len(lines) <= 1+skip*2 {
		return raw
	}
	filtered := make([]string, 0, len(lines))
	filtered = append(filtered, lines[0])
	for i := 1 + skip*2; i < len(lines); i++ {
		if strings.Contains(lines[i], "error_log.go") || strings.Contains(lines[i], "error_capture.go") {
			continue
		}
		filtered = append(filtered, lines[i])
	}
	return TruncateString(strings.Join(filtered, "\n"), errorLogMaxStackLen)
}

func prettyJSONOrRaw(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var parsed any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return raw
	}
	pretty, err := json.MarshalIndent(parsed, "", "  ")
	if err != nil {
		return raw
	}
	return string(pretty)
}
