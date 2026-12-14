package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/model"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// ==================== 持久化批量/自动异步刮削队列 ====================

type JavBatchStartRequest struct {
	LibraryID     string   `json:"library_id"`
	MediaIDs      []string `json:"media_ids"`
	Kind          string   `json:"kind"` // batch / scan / watch / scheduler / retry
	Mode          string   `json:"mode"` // fill-missing / replace / only-assets
	DryRun        bool     `json:"dry_run"`
	OnlyUnscraped bool     `json:"only_unscraped"`
	Aggregated    bool     `json:"aggregated"`
	Concurrency   int      `json:"concurrency"`
	ManualTrigger bool     `json:"manual_trigger"` // 手动操作可跳过 library.AutoScrapeMetadata
	CreatedBy     string   `json:"-"`
}

type JavRetryFailedRequest struct {
	LibraryID  string   `json:"library_id"`
	JobID      string   `json:"job_id"`
	ErrorCodes []string `json:"error_codes"` // 空=全部可重试失败项
	Mode       string   `json:"mode"`
	CreatedBy  string   `json:"-"`
}

type JavJobDetailResponse struct {
	Job   model.JavScrapeJob    `json:"job"`
	Items []model.JavScrapeItem `json:"items"`
}

type JavLibraryOverview struct {
	LibraryID    string `json:"library_id"`
	TotalFiles   int64  `json:"total_files"`
	TotalWorks   int64  `json:"total_works"`
	Pending      int64  `json:"pending"`
	Succeeded    int64  `json:"succeeded"`
	Partial      int64  `json:"partial"`
	NeedsReview  int64  `json:"needs_review"`
	Failed       int64  `json:"failed"`
	Ignored      int64  `json:"ignored"`
	MissingCover int64  `json:"missing_cover"`
	FailedAssets int64  `json:"failed_assets"`
}

type JavQueueService struct {
	db      *gorm.DB
	cfg     *config.Config
	scraper *AdultScraperService
	commit  *JavCommitService
	assets  *JavAssetService
	wsHub   *WSHub
	logger  *zap.SugaredLogger

	mu              sync.Mutex
	claimMu         sync.Mutex
	rootCtx         context.Context
	rootCancel      context.CancelFunc
	portraitPending map[string]bool
	portraitCancel  context.CancelFunc
	jobCancels      map[string]context.CancelFunc
	pausedJobs      map[string]bool
	wg              sync.WaitGroup
}

func NewJavQueueService(
	db *gorm.DB,
	cfg *config.Config,
	scraper *AdultScraperService,
	commit *JavCommitService,
	assets *JavAssetService,
	logger *zap.SugaredLogger,
) *JavQueueService {
	ctx, cancel := context.WithCancel(context.Background())
	return &JavQueueService{
		db:         db,
		cfg:        cfg,
		scraper:    scraper,
		commit:     commit,
		assets:     assets,
		logger:     logger,
		rootCtx:    ctx,
		rootCancel: cancel,
		jobCancels: make(map[string]context.CancelFunc),
		pausedJobs: make(map[string]bool),
	}
}

func (q *JavQueueService) SetWSHub(hub *WSHub) { q.wsHub = hub }

// Stop 优雅关闭：取消所有运行中的刮削任务并等待协程安全退出
func (q *JavQueueService) Stop() {
	q.rootCancel()
	q.mu.Lock()
	for id, cancel := range q.jobCancels {
		cancel()
		delete(q.jobCancels, id)
	}
	q.mu.Unlock()
	q.wg.Wait()
	if q.scraper != nil && q.scraper.cache != nil {
		_ = q.scraper.cache.Save()
	}
}

// OnGlobalDisable 关闭全局番号刮削开关时，立刻取消所有待联网工作并停止新请求
func (q *JavQueueService) OnGlobalDisable() {
	q.mu.Lock()
	if q.portraitCancel != nil {
		q.portraitCancel()
	}
	clear(q.portraitPending)
	activeIDs := make([]string, 0, len(q.jobCancels))
	for id, cancel := range q.jobCancels {
		cancel()
		activeIDs = append(activeIDs, id)
	}
	q.mu.Unlock()
	for _, id := range activeIDs {
		_ = q.markJobCancelled(id, "全局番号刮削开关已关闭，已取消待联网任务")
	}
}

// RecoverOnStartup 服务重启后恢复未完成任务（已提交项不重复写）
func (q *JavQueueService) RecoverOnStartup() {
	// Existing libraries may already have complete works but no actor photos.
	if q.cfg.AdultScraper.Enabled && q.hasAnyEnabledSource() {
		var ids []string
		if err := JavLibraryIDs(q.db).Where("allow_adult_content AND adult_online_scrape AND auto_scrape_metadata").Pluck("id", &ids).Error; err == nil {
			for _, id := range ids {
				q.schedulePortraits(id)
			}
		}
	}
	var jobs []model.JavScrapeJob
	if err := q.db.Where("status IN ?", []string{"queued", "running"}).Order("created_at ASC").Find(&jobs).Error; err != nil {
		return
	}
	for _, job := range jobs {
		// 仅将中断时卡在 running 的项回退到 queued，保留已完成的 succeeded/partial/skipped
		_ = q.db.Model(&model.JavScrapeItem{}).
			Where("job_id = ? AND status = ?", job.ID, "running").
			Updates(map[string]any{"status": "queued", "lease_owner": "", "lease_until": nil}).Error
		_ = q.refreshJobCounts(job.ID)
		if q.cfg.AdultScraper.Enabled {
			q.launchJobWorker(job.ID)
		} else {
			_ = q.markJobCancelled(job.ID, "服务重启时全局番号刮削未启用")
		}
	}
}

// EnqueueLibraryScan 扫描/重建/文件监听结束后调用：快速本地解析 + 本地 NFO 入库 + 满足条件时异步排队联网补全
func (q *JavQueueService) EnqueueLibraryScan(libraryID, kind string) (*model.JavScrapeJob, error) {
	var lib model.Library
	if err := q.db.First(&lib, "id = ?", libraryID).Error; err != nil {
		return nil, err
	}
	if !lib.IsJavLibrary() {
		return nil, nil
	}

	// 第一步：按游标分批读取库内所有媒体，完成纯本地解析与同名 NFO 入库（零联网，毫秒级）
	const batchSize = 200
	lastID := ""
	onlineCandidateIDs := []string{}
	for {
		var rows []model.Media
		if err := q.db.Where("library_id = ? AND id > ?", libraryID, lastID).
			Order("id ASC").Limit(batchSize).Find(&rows).Error; err != nil {
			break
		}
		if len(rows) == 0 {
			break
		}
		lastID = rows[len(rows)-1].ID

		for i := range rows {
			m := &rows[i]
			var existingWF model.JavWorkFile
			wfFound := q.db.Where("media_id = ?", m.ID).First(&existingWF).Error == nil
			if wfFound && existingWF.Ignored {
				continue
			}

			parsed := q.commit.ResolveParseForMedia(q.rootCtx, m, "")
			_ = q.commit.EnsureWorkFileRecord(q.rootCtx, m, parsed)

			// 优先消费本地同名 NFO（完全离线也可建立完整作品库）
			if lib.PreferLocalNFO && (!wfFound || existingWF.ScrapeStatus == "" || existingWF.ScrapeStatus == "pending") {
				if localMeta := q.commit.ReadLocalNFOMetadata(m.FilePath); localMeta != nil && localMeta.Code != "" {
					_, _ = q.commit.Apply(q.rootCtx, JavApplyRequest{
						MediaID: m.ID,
						Mode:    "fill-missing",
						Meta:    localMeta,
						Parse:   parsed,
					})
					continue
				}
			}

			// 判断是否仍需联网补全（已成功/部分完成/人工忽略的不重复入队）
			if parsed.AutoBindable && parsed.CanonicalCode != "" &&
				(!wfFound || existingWF.ScrapeStatus == "" || existingWF.ScrapeStatus == "pending" || existingWF.ScrapeStatus == "failed") {
				onlineCandidateIDs = append(onlineCandidateIDs, m.ID)
			}
		}
	}

	// 检查自动联网 5 项全部前提：全局启用 + 库允许 + 番号库 + 自动刮削与联网开启 + 存在启用来源
	if !q.canAutoScrapeOnline(&lib) {
		return nil, nil
	}
	if len(onlineCandidateIDs) == 0 {
		q.schedulePortraits(lib.ID)
		return nil, nil
	}

	return q.StartBatch(q.rootCtx, JavBatchStartRequest{
		LibraryID:     lib.ID,
		MediaIDs:      onlineCandidateIDs,
		Kind:          kind,
		Mode:          "fill-missing",
		OnlyUnscraped: true,
		ManualTrigger: false,
	})
}

func (q *JavQueueService) canAutoScrapeOnline(lib *model.Library) bool {
	if lib == nil || !q.cfg.AdultScraper.Enabled {
		return false
	}
	if !lib.AllowAdultContent || !lib.IsJavLibrary() {
		return false
	}
	if !lib.AutoScrapeMetadata || !lib.AdultOnlineScrape {
		return false
	}
	return q.hasAnyEnabledSource()
}

func (q *JavQueueService) hasAnyEnabledSource() bool {
	ac := q.cfg.AdultScraper
	return ac.EnableJavBus || ac.EnableJavDB || ac.EnableFanza || ac.EnableMGStage ||
		ac.EnableFC2Hub || ac.EnableJav321 || ac.EnableFreejavbt || strings.TrimSpace(ac.PythonServiceURL) != ""
}

// StartBatch 创建并启动持久化批量刮削任务（严禁空筛选自动扩大到全库）
func (q *JavQueueService) StartBatch(ctx context.Context, req JavBatchStartRequest) (*model.JavScrapeJob, error) {
	if strings.TrimSpace(req.LibraryID) == "" {
		return nil, errors.New("请明确指定目标媒体库 library_id（禁止空筛选扩大到全库）")
	}
	var lib model.Library
	if err := q.db.WithContext(ctx).First(&lib, "id = ?", req.LibraryID).Error; err != nil {
		return nil, ErrJavInvalidTarget
	}
	if !lib.IsJavLibrary() {
		return nil, errors.New("该媒体库未启用番号/成人刮削权限")
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "replace" && mode != "only-assets" {
		mode = "fill-missing"
	}
	if !req.DryRun {
		if !lib.AllowAdultContent || !lib.AdultOnlineScrape {
			return nil, newJavError(JavErrDisabled, "", "该媒体库仅使用本地资料", nil)
		}
		if !q.cfg.AdultScraper.Enabled {
			return nil, newJavError(JavErrDisabled, "", "全局番号刮削开关未启用", nil)
		}
		if mode != "only-assets" && !q.hasAnyEnabledSource() {
			return nil, newJavError(JavErrDisabled, "", "未启用任何可用数据源", nil)
		}
	}

	// 按游标/显式 ID 选择属于该库的媒体（逐条确认所属库！）
	var targets []model.Media
	if len(req.MediaIDs) > 0 {
		// 显式 media_ids 逐条校验必须属于 req.LibraryID
		if err := q.db.WithContext(ctx).
			Where("library_id = ? AND id IN ?", lib.ID, req.MediaIDs).
			Order("id ASC").
			Find(&targets).Error; err != nil {
			return nil, err
		}
	} else {
		const pageSize = 500
		lastID := ""
		for {
			var chunk []model.Media
			if err := q.db.WithContext(ctx).
				Where("library_id = ? AND id > ?", lib.ID, lastID).
				Order("id ASC").Limit(pageSize).
				Find(&chunk).Error; err != nil {
				return nil, err
			}
			if len(chunk) == 0 {
				break
			}
			lastID = chunk[len(chunk)-1].ID
			targets = append(targets, chunk...)
		}
	}

	// 活跃任务媒体去重：跳过已在当前库的 queued/running 任务项中的媒体
	activeMediaSet := map[string]bool{}
	var activeIDs []string
	_ = q.db.WithContext(ctx).Model(&model.JavScrapeItem{}).
		Where("library_id = ? AND status IN ?", lib.ID, []string{"queued", "running"}).
		Pluck("media_id", &activeIDs).Error
	for _, id := range activeIDs {
		activeMediaSet[id] = true
	}

	concurrency := req.Concurrency
	if concurrency <= 0 {
		concurrency = q.cfg.AdultScraper.Concurrency
	}
	if concurrency <= 0 {
		concurrency = 2
	}
	if concurrency > 4 {
		concurrency = 4
	}
	kind := req.Kind
	if kind == "" {
		kind = "batch"
	}

	job := &model.JavScrapeJob{
		LibraryID:     lib.ID,
		Kind:          kind,
		Mode:          mode,
		Status:        "queued",
		DryRun:        req.DryRun,
		OnlyUnscraped: req.OnlyUnscraped,
		Aggregated:    req.Aggregated || q.cfg.AdultScraper.EnableAggregatedMode,
		Concurrency:   concurrency,
		CreatedBy:     req.CreatedBy,
	}

	items := make([]model.JavScrapeItem, 0, len(targets))
	for i := range targets {
		m := &targets[i]
		if activeMediaSet[m.ID] && !req.DryRun {
			continue
		}
		var wf model.JavWorkFile
		wfFound := q.db.WithContext(ctx).Where("media_id = ?", m.ID).First(&wf).Error == nil
		if wfFound && wf.Ignored {
			continue
		}
		if req.OnlyUnscraped && wfFound && (wf.ScrapeStatus == "succeeded" || wf.ScrapeStatus == "partial") && mode != "only-assets" {
			continue
		}

		parsed := q.commit.ResolveParseForMedia(ctx, m, "")
		if !req.DryRun {
			_ = q.commit.EnsureWorkFileRecord(ctx, m, parsed)
		}

		item := model.JavScrapeItem{
			LibraryID:     lib.ID,
			MediaID:       m.ID,
			CanonicalCode: parsed.CanonicalCode,
			BaseRevision:  m.MetadataRevision,
		}
		switch {
		case mode == "only-assets":
			item.Status = "queued"
			item.WorkID = wf.WorkID
		case parsed.Status == "needs_review":
			item.Status = "needs_review"
			item.ErrorMessage = parsed.Reason
		case !parsed.AutoBindable || parsed.CanonicalCode == "":
			item.Status = "failed"
			item.ErrorCode = JavErrUnrecognized
			item.ErrorMessage = "未识别到可靠番号"
		default:
			item.Status = "queued"
		}
		items = append(items, item)
	}

	if err := q.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		job.Total = len(items)
		for _, it := range items {
			switch it.Status {
			case "queued":
				job.Queued++
			case "needs_review":
				job.NeedsReview++
			case "failed":
				job.Failed++
			}
		}
		if req.DryRun || job.Queued == 0 {
			now := time.Now()
			job.Status = "completed"
			job.StartedAt = &now
			job.FinishedAt = &now
		}
		if err := tx.Create(job).Error; err != nil {
			return err
		}
		for i := range items {
			items[i].JobID = job.ID
		}
		if len(items) > 0 {
			if err := tx.CreateInBatches(&items, 100).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}

	if !req.DryRun && job.Queued > 0 {
		q.launchJobWorker(job.ID)
	}
	return job, nil
}

// RetryFailed 按错误类型重试失败项（asset_failed 仅补图不重刮文本）
func (q *JavQueueService) RetryFailed(ctx context.Context, req JavRetryFailedRequest) (*model.JavScrapeJob, error) {
	if strings.TrimSpace(req.LibraryID) == "" && strings.TrimSpace(req.JobID) == "" {
		return nil, errors.New("请指定 library_id 或 job_id")
	}

	// 如果显式只重试 asset_failed，直接跑资源补图，不重刮文本
	if len(req.ErrorCodes) == 1 && req.ErrorCodes[0] == JavErrAssetFailed {
		if q.assets != nil {
			_, _, _ = q.assets.RetryFailedAssets(ctx, req.LibraryID, "")
		}
	}

	dbq := q.db.WithContext(ctx).Model(&model.JavWorkFile{}).
		Where("ignored = ? AND scrape_status IN ?", false, []string{"failed", "partial"})
	if req.LibraryID != "" {
		dbq = dbq.Where("library_id = ?", req.LibraryID)
	}
	if len(req.ErrorCodes) > 0 {
		dbq = dbq.Where("error_code IN ?", req.ErrorCodes)
	}

	var failedFiles []model.JavWorkFile
	if err := dbq.Order("updated_at ASC").Limit(500).Find(&failedFiles).Error; err != nil {
		return nil, err
	}
	if len(failedFiles) == 0 && req.JobID != "" {
		var failedItems []model.JavScrapeItem
		iq := q.db.WithContext(ctx).Where("job_id = ? AND status IN ?", req.JobID, []string{"failed", "partial"})
		if len(req.ErrorCodes) > 0 {
			iq = iq.Where("error_code IN ?", req.ErrorCodes)
		}
		_ = iq.Find(&failedItems).Error
		for _, it := range failedItems {
			failedFiles = append(failedFiles, model.JavWorkFile{LibraryID: it.LibraryID, MediaID: it.MediaID, ErrorCode: it.ErrorCode})
		}
	}
	if len(failedFiles) == 0 {
		return nil, errors.New("没有符合条件的失败项可重试")
	}

	libID := req.LibraryID
	if libID == "" {
		libID = failedFiles[0].LibraryID
	}
	mediaIDs := make([]string, 0, len(failedFiles))
	allAssetOnly := true
	for _, f := range failedFiles {
		if f.LibraryID == libID {
			mediaIDs = append(mediaIDs, f.MediaID)
			if f.ErrorCode != JavErrAssetFailed {
				allAssetOnly = false
			}
		}
	}

	mode := req.Mode
	if mode == "" {
		if allAssetOnly {
			mode = "only-assets"
		} else {
			mode = "fill-missing"
		}
	}

	return q.StartBatch(ctx, JavBatchStartRequest{
		LibraryID:     libID,
		MediaIDs:      mediaIDs,
		Kind:          "retry",
		Mode:          mode,
		OnlyUnscraped: false,
		ManualTrigger: true,
		CreatedBy:     req.CreatedBy,
	})
}

func (q *JavQueueService) Pause(jobID string) error {
	q.mu.Lock()
	q.pausedJobs[jobID] = true
	q.mu.Unlock()
	return q.db.Model(&model.JavScrapeJob{}).Where("id = ? AND status IN ?", jobID, []string{"queued", "running"}).
		Update("status", "paused").Error
}

func (q *JavQueueService) Resume(jobID string) error {
	q.mu.Lock()
	delete(q.pausedJobs, jobID)
	_, running := q.jobCancels[jobID]
	q.mu.Unlock()
	if err := q.db.Model(&model.JavScrapeJob{}).Where("id = ? AND status = ?", jobID, "paused").
		Update("status", "running").Error; err != nil {
		return err
	}
	if !running {
		q.launchJobWorker(jobID)
	}
	return nil
}

func (q *JavQueueService) Cancel(jobID string) error {
	q.mu.Lock()
	delete(q.pausedJobs, jobID)
	if cancel, ok := q.jobCancels[jobID]; ok {
		cancel()
	}
	q.mu.Unlock()
	return q.markJobCancelled(jobID, "管理员已取消任务")
}

func (q *JavQueueService) markJobCancelled(jobID, reason string) error {
	now := time.Now()
	_ = q.db.Model(&model.JavScrapeItem{}).
		Where("job_id = ? AND status IN ?", jobID, []string{"queued", "running"}).
		Updates(map[string]any{"status": "cancelled", "error_message": reason}).Error
	_ = q.refreshJobCounts(jobID)
	return q.db.Model(&model.JavScrapeJob{}).Where("id = ?", jobID).
		Updates(map[string]any{"status": "cancelled", "error_message": reason, "finished_at": &now}).Error
}

// launchJobWorker 按需拉起指定 Job 的受控并发 Worker
func (q *JavQueueService) launchJobWorker(jobID string) {
	q.mu.Lock()
	if _, exists := q.jobCancels[jobID]; exists {
		q.mu.Unlock()
		return
	}
	jobCtx, cancel := context.WithCancel(q.rootCtx)
	q.jobCancels[jobID] = cancel
	q.wg.Add(1)
	q.mu.Unlock()

	go func() {
		defer func() {
			q.mu.Lock()
			delete(q.jobCancels, jobID)
			delete(q.pausedJobs, jobID)
			q.mu.Unlock()
			cancel()
			q.wg.Done()
		}()
		q.runJob(jobCtx, jobID)
	}()
}

func (q *JavQueueService) runJob(ctx context.Context, jobID string) {
	var job model.JavScrapeJob
	if err := q.db.First(&job, "id = ?", jobID).Error; err != nil {
		return
	}
	now := time.Now()
	_ = q.db.Model(&job).Updates(map[string]any{"status": "running", "started_at": &now}).Error

	concurrency := job.Concurrency
	if concurrency <= 0 {
		concurrency = 2
	}
	if concurrency > 4 {
		concurrency = 4
	}

	var workerWG sync.WaitGroup
	for i := 0; i < concurrency; i++ {
		workerWG.Add(1)
		go func(workerIdx int) {
			defer workerWG.Done()
			owner := fmt.Sprintf("worker-%s-%d", jobID[:8], workerIdx)
			for {
				if ctx.Err() != nil {
					return
				}
				// 检查是否暂停
				q.mu.Lock()
				paused := q.pausedJobs[jobID]
				q.mu.Unlock()
				if paused {
					if sleepWithContext(ctx, 400*time.Millisecond) != nil {
						return
					}
					continue
				}
				// 检查全局开关是否关闭（补图模式允许离线继续）
				if job.Mode != "only-assets" && !q.cfg.AdultScraper.Enabled {
					_ = q.markJobCancelled(jobID, "全局番号刮削开关已关闭")
					return
				}

				item, ok := q.claimNextItem(jobID, owner)
				if !ok {
					return
				}
				q.processItem(ctx, &job, item)
				_ = q.refreshJobCounts(jobID)
				q.broadcastJobProgress(jobID)
			}
		}(i)
	}
	workerWG.Wait()

	// 收尾状态：若未被取消或暂停，则标记为 completed
	var current model.JavScrapeJob
	if err := q.db.First(&current, "id = ?", jobID).Error; err == nil {
		_ = q.refreshJobCounts(jobID)
		if current.Status != "cancelled" && current.Status != "paused" {
			fin := time.Now()
			_ = q.db.Model(&current).Updates(map[string]any{"status": "completed", "finished_at": &fin}).Error
			if !current.DryRun && ctx.Err() == nil {
				q.schedulePortraits(current.LibraryID)
			}
		}
		q.broadcastJobProgress(jobID)
	}
}

func (q *JavQueueService) claimNextItem(jobID, owner string) (*model.JavScrapeItem, bool) {
	q.claimMu.Lock()
	defer q.claimMu.Unlock()
	var claimed model.JavScrapeItem
	err := q.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("job_id = ? AND status = ?", jobID, "queued").
			Order("created_at ASC, id ASC").First(&claimed).Error; err != nil {
			return err
		}
		until := time.Now().Add(2 * time.Minute)
		return tx.Model(&claimed).Updates(map[string]any{
			"status":      "running",
			"lease_owner": owner,
			"lease_until": &until,
		}).Error
	})
	if err != nil {
		return nil, false
	}
	return &claimed, true
}

func (q *JavQueueService) processItem(ctx context.Context, job *model.JavScrapeJob, item *model.JavScrapeItem) {
	if ctx.Err() != nil {
		_ = q.db.Model(item).Updates(map[string]any{"status": "cancelled"}).Error
		return
	}

	// Workers may outlive a mode change or a library move. Recheck before any network work.
	var lib model.Library
	if err := q.db.WithContext(ctx).First(&lib, "id = ?", job.LibraryID).Error; err != nil ||
		!lib.IsJavLibrary() || !lib.AdultOnlineScrape || !lib.AllowAdultContent || !q.cfg.AdultScraper.Enabled {
		_ = q.db.Model(item).Updates(map[string]any{"status": "skipped", "error_message": "媒体库已移除或已关闭联网刮削"}).Error
		return
	}
	if !lib.AutoScrapeMetadata && (job.Kind == "scan" || job.Kind == "watch" || job.Kind == "reindex" || job.Kind == "scheduler") {
		_ = q.db.Model(item).Updates(map[string]any{"status": "skipped", "error_message": "自动刮削已关闭"}).Error
		return
	}
	var media model.Media
	if err := q.db.WithContext(ctx).First(&media, "id = ? AND library_id = ?", item.MediaID, lib.ID).Error; err != nil {
		_ = q.db.Model(item).Updates(map[string]any{"status": "skipped", "error_message": "媒体已删除或移动"}).Error
		return
	}

	// 1. 仅补图模式（无需重刮文本）
	if job.Mode == "only-assets" {
		workID := item.WorkID
		if workID == "" {
			var wf model.JavWorkFile
			if q.db.Where("media_id = ?", item.MediaID).First(&wf).Error == nil {
				workID = wf.WorkID
			}
		}
		if workID == "" || q.assets == nil {
			_ = q.db.Model(item).Updates(map[string]any{"status": "skipped", "error_message": "无关联作品"}).Error
			return
		}
		if err := q.assets.ProcessPendingAssetsForWork(ctx, workID); err != nil {
			_ = q.db.Model(item).Updates(map[string]any{
				"status":        "failed",
				"asset_status":  "failed",
				"error_code":    JavErrAssetFailed,
				"error_message": err.Error(),
			}).Error
			return
		}
		_ = q.db.Model(item).Updates(map[string]any{"status": "succeeded", "asset_status": "succeeded", "error_code": "", "error_message": ""}).Error
		_ = q.db.Model(&model.JavWorkFile{}).Where("media_id = ?", item.MediaID).Updates(map[string]any{"scrape_status": "succeeded", "error_code": "", "error_message": ""}).Error
		return
	}

	// 如果期间该文件已被手工改号，以当前最新解析/修订为准（避免旧任务晚到覆盖）
	if item.BaseRevision > 0 && media.MetadataRevision != item.BaseRevision {
		_ = q.db.Model(item).Updates(map[string]any{"status": "skipped", "error_message": "文件在任务排队期间已被手工修改"}).Error
		return
	}

	parsed := q.commit.ResolveParseForMedia(ctx, &media, "")
	if !parsed.AutoBindable || parsed.CanonicalCode == "" {
		st := "failed"
		ec := JavErrUnrecognized
		if parsed.Status == "needs_review" {
			st = "needs_review"
			ec = ""
		}
		_ = q.db.Model(item).Updates(map[string]any{"status": st, "error_code": ec, "error_message": parsed.Reason}).Error
		return
	}

	// 3. 优先读本地 NFO（如库启用）
	var (
		meta *AdultMetadata
		err  error
	)
	if lib.PreferLocalNFO && job.Mode != "replace" {
		meta = q.commit.ReadLocalNFOMetadata(media.FilePath)
	}
	if meta == nil {
		if job.Aggregated {
			meta, _, err = q.scraper.ScrapeByCodeAggregatedCtx(ctx, parsed.CanonicalCode, job.Mode == "replace")
		} else {
			meta, err = q.scraper.ScrapeByCodeCtx(ctx, parsed.CanonicalCode, job.Mode == "replace")
		}
	}

	// 落库前再次检查取消状态（取消后绝无迟到覆盖！）
	if ctx.Err() != nil {
		_ = q.db.Model(item).Updates(map[string]any{"status": "cancelled"}).Error
		return
	}

	if err != nil {
		errCode := ClassifyJavError(err)
		status := "failed"
		if errCode == JavErrIdentityMismatch {
			status = "needs_review"
		}
		nextRetry := time.Now().Add(time.Duration(item.RetryCount+1) * 10 * time.Minute)
		_ = q.db.Model(item).Updates(map[string]any{
			"status":        status,
			"error_code":    errCode,
			"error_message": err.Error(),
			"retry_count":   item.RetryCount + 1,
			"next_retry_at": &nextRetry,
		}).Error
		_ = q.db.Model(&model.JavWorkFile{}).Where("media_id = ?", media.ID).Updates(map[string]any{
			"scrape_status": status,
			"error_code":    errCode,
			"error_message": err.Error(),
		}).Error
		return
	}

	// 4. 通过统一 JavCommitService 事务提交（保存 Media、JavWork、JavWorkFile、NC-17、人物、变更日志与图片任务）
	applyRes, applyErr := q.commit.Apply(ctx, JavApplyRequest{
		AdminID:          job.CreatedBy,
		MediaID:          media.ID,
		ExpectedRevision: media.MetadataRevision,
		Mode:             job.Mode,
		TaskID:           job.ID,
		Meta:             meta,
		Parse:            parsed,
		SyncAssets:       true,
	})
	if applyErr != nil {
		errCode := ClassifyJavError(applyErr)
		if errors.Is(applyErr, ErrJavRevisionConflict) {
			_ = q.db.Model(item).Updates(map[string]any{"status": "skipped", "error_message": "提交时检测到并发修改，已跳过"}).Error
			return
		}
		_ = q.db.Model(item).Updates(map[string]any{
			"status":        "failed",
			"error_code":    errCode,
			"error_message": applyErr.Error(),
		}).Error
		return
	}

	assetStatus := "succeeded"
	itemStatus := "succeeded"
	errCode := ""
	if applyRes.Status == "partial" {
		assetStatus = "failed"
		itemStatus = "partial"
		errCode = JavErrAssetFailed
	}
	_ = q.db.Model(item).Updates(map[string]any{
		"status":          itemStatus,
		"work_id":         applyRes.WorkID,
		"source":          meta.Source,
		"asset_status":    assetStatus,
		"error_code":      errCode,
		"error_message":   "",
		"result_revision": applyRes.NewRevision,
	}).Error
}

func (q *JavQueueService) refreshJobCounts(jobID string) error {
	var rows []struct {
		Status string
		Cnt    int
	}
	if err := q.db.Model(&model.JavScrapeItem{}).
		Select("status, COUNT(*) AS cnt").
		Where("job_id = ?", jobID).
		Group("status").
		Scan(&rows).Error; err != nil {
		return err
	}
	counts := map[string]int{}
	total := 0
	for _, r := range rows {
		counts[r.Status] = r.Cnt
		total += r.Cnt
	}
	return q.db.Model(&model.JavScrapeJob{}).Where("id = ?", jobID).Updates(map[string]any{
		"total":        total,
		"queued":       counts["queued"],
		"running":      counts["running"],
		"succeeded":    counts["succeeded"],
		"partial":      counts["partial"],
		"needs_review": counts["needs_review"],
		"failed":       counts["failed"],
		"skipped":      counts["skipped"],
		"cancelled":    counts["cancelled"],
	}).Error
}

func (q *JavQueueService) broadcastJobProgress(jobID string) {
	if q.wsHub == nil {
		return
	}
	var job model.JavScrapeJob
	if err := q.db.First(&job, "id = ?", jobID).Error; err != nil {
		return
	}
	done := job.Succeeded + job.Partial + job.NeedsReview + job.Failed + job.Skipped + job.Cancelled
	payload := map[string]any{
		"job_id":       job.ID,
		"task_id":      job.ID,
		"library_id":   job.LibraryID,
		"status":       job.Status,
		"total":        job.Total,
		"done":         done,
		"succeeded":    job.Succeeded,
		"partial":      job.Partial,
		"needs_review": job.NeedsReview,
		"failed":       job.Failed,
		"skipped":      job.Skipped,
		"cancelled":    job.Cancelled,
	}
	q.wsHub.BroadcastEvent("jav_job_progress", payload)
	q.wsHub.BroadcastEvent("adult_batch_progress", payload)
}

// ==================== 查询、统计与报表（以数据库已提交结果为准） ====================

func (q *JavQueueService) ListJobs(libraryID string, limit int) ([]model.JavScrapeJob, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	dbq := q.db.Model(&model.JavScrapeJob{})
	if libraryID != "" {
		dbq = dbq.Where("library_id = ?", libraryID)
	}
	var jobs []model.JavScrapeJob
	err := dbq.Order("created_at DESC").Limit(limit).Find(&jobs).Error
	return jobs, err
}

func (q *JavQueueService) GetJobDetail(jobID string, statusFilter string, page, size int) (*JavJobDetailResponse, int64, error) {
	var job model.JavScrapeJob
	if err := q.db.First(&job, "id = ?", jobID).Error; err != nil {
		return nil, 0, err
	}
	if page < 1 {
		page = 1
	}
	if size <= 0 || size > 200 {
		size = 50
	}
	iq := q.db.Model(&model.JavScrapeItem{}).Where("job_id = ?", jobID)
	if statusFilter != "" {
		iq = iq.Where("status = ?", statusFilter)
	}
	var total int64
	_ = iq.Count(&total).Error
	var items []model.JavScrapeItem
	if err := iq.Order("updated_at DESC, id ASC").Offset((page - 1) * size).Limit(size).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return &JavJobDetailResponse{Job: job, Items: items}, total, nil
}

// GetLibraryOverview 统计库内准确状态（严格基于 DB 提交数据，汇总总数与逐项一致）
func (q *JavQueueService) GetLibraryOverview(libraryID string) (*JavLibraryOverview, error) {
	ov := &JavLibraryOverview{LibraryID: libraryID}
	libIDs := JavLibraryIDs(q.db)
	mq := q.db.Model(&model.Media{}).Where("library_id IN (?)", libIDs)
	wq := q.db.Model(&model.JavWork{}).Where("library_id IN (?)", libIDs)
	fq := q.db.Model(&model.JavWorkFile{}).Where("library_id IN (?)", libIDs)
	aq := q.db.Model(&model.JavAssetTask{}).Where("library_id IN (?)", libIDs).Where("status = ?", "failed")
	if libraryID != "" {
		mq = mq.Where("library_id = ?", libraryID)
		wq = wq.Where("library_id = ?", libraryID)
		fq = fq.Where("library_id = ?", libraryID)
		aq = aq.Where("library_id = ?", libraryID)
	}
	_ = mq.Count(&ov.TotalFiles).Error
	_ = wq.Count(&ov.TotalWorks).Error
	_ = aq.Count(&ov.FailedAssets).Error

	var missingCover int64
	_ = mq.Where("poster_path = '' OR poster_path IS NULL").Count(&missingCover).Error
	ov.MissingCover = missingCover

	var rows []struct {
		Status  string
		Ignored bool
		Cnt     int64
	}
	_ = fq.Select("scrape_status AS status, ignored, COUNT(*) AS cnt").Group("scrape_status, ignored").Scan(&rows).Error
	accounted := int64(0)
	for _, r := range rows {
		accounted += r.Cnt
		if r.Ignored {
			ov.Ignored += r.Cnt
			continue
		}
		switch r.Status {
		case "succeeded":
			ov.Succeeded += r.Cnt
		case "partial":
			ov.Partial += r.Cnt
		case "needs_review":
			ov.NeedsReview += r.Cnt
		case "failed":
			ov.Failed += r.Cnt
		default:
			ov.Pending += r.Cnt
		}
	}
	if ov.TotalFiles > accounted {
		ov.Pending += ov.TotalFiles - accounted
	}
	return ov, nil
}

// ListWorkFiles 分页列出库内文件及解析/刮削状态（支持按 pending/succeeded/needs_review/partial/failed/ignored/error_code 筛选）
type JavWorkFileView struct {
	MediaID            string `json:"media_id"`
	LibraryID          string `json:"library_id"`
	WorkID             string `json:"work_id"`
	FilePath           string `json:"file_path"`
	Title              string `json:"title"`
	PosterPath         string `json:"poster_path"`
	MetadataRevision   int    `json:"metadata_revision"`
	CanonicalCode      string `json:"canonical_code"`
	CodeType           string `json:"code_type"`
	PartIndex          int    `json:"part_index"`
	PartLabel          string `json:"part_label"`
	VersionTag         string `json:"version_tag"`
	HasChnSub          bool   `json:"has_chn_sub"`
	ManualBound        bool   `json:"manual_bound"`
	Ignored            bool   `json:"ignored"`
	ParseStatus        string `json:"parse_status"`
	CandidateCodesJSON string `json:"candidate_codes_json"`
	ParseReason        string `json:"parse_reason"`
	ScrapeStatus       string `json:"scrape_status"`
	ErrorCode          string `json:"error_code"`
	ErrorMessage       string `json:"error_message"`
}

func (q *JavQueueService) ListWorkFiles(libraryID, status, errorCode, query string, page, size int) ([]JavWorkFileView, int64, error) {
	if page < 1 {
		page = 1
	}
	if size <= 0 || size > 100 {
		size = 30
	}
	base := q.db.Table("media m").
		Joins("LEFT JOIN jav_work_files wf ON wf.media_id = m.id").
		Where("m.deleted_at IS NULL AND m.library_id IN (?)", JavLibraryIDs(q.db))
	if libraryID != "" {
		base = base.Where("m.library_id = ?", libraryID)
	}
	switch status {
	case "pending":
		base = base.Where("COALESCE(wf.ignored, 0) = 0 AND COALESCE(NULLIF(wf.scrape_status, ''), 'pending') IN ?", []string{"pending", "queued", "running"})
	case "succeeded", "partial", "needs_review", "failed":
		base = base.Where("COALESCE(wf.ignored, 0) = 0 AND wf.scrape_status = ?", status)
	case "ignored":
		base = base.Where("wf.ignored = 1")
	}
	if errorCode != "" {
		base = base.Where("wf.error_code = ?", errorCode)
	}
	if strings.TrimSpace(query) != "" {
		like := "%" + strings.TrimSpace(query) + "%"
		base = base.Where("(m.title LIKE ? OR m.num LIKE ? OR m.file_path LIKE ? OR wf.canonical_code LIKE ?)", like, like, like, like)
	}

	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []JavWorkFileView{}
	err := base.Select(`
		m.id AS media_id, m.library_id, COALESCE(wf.work_id, '') AS work_id,
		m.file_path, m.title, m.poster_path, m.metadata_revision,
		COALESCE(NULLIF(wf.canonical_code, ''), m.num) AS canonical_code,
		COALESCE(wf.code_type, '') AS code_type,
		COALESCE(wf.part_index, 0) AS part_index,
		COALESCE(wf.part_label, '') AS part_label,
		COALESCE(NULLIF(wf.version_tag, ''), m.version_tag) AS version_tag,
		COALESCE(wf.has_chn_sub, 0) AS has_chn_sub,
		COALESCE(wf.manual_bound, 0) AS manual_bound,
		COALESCE(wf.ignored, 0) AS ignored,
		COALESCE(NULLIF(wf.parse_status, ''), 'pending') AS parse_status,
		COALESCE(wf.candidate_codes_json, '') AS candidate_codes_json,
		COALESCE(wf.parse_reason, '') AS parse_reason,
		COALESCE(NULLIF(wf.scrape_status, ''), 'pending') AS scrape_status,
		COALESCE(wf.error_code, '') AS error_code,
		COALESCE(wf.error_message, '') AS error_message`).
		Order("m.updated_at DESC, m.id ASC").
		Offset((page - 1) * size).Limit(size).
		Scan(&rows).Error
	return rows, total, err
}

// BuildDBReport 基于已落库 JavScrapeItem 生成准确分析报表
func (q *JavQueueService) BuildDBReport(libraryID string, days int) (map[string]any, error) {
	if days <= 0 || days > 365 {
		days = 30
	}
	since := time.Now().AddDate(0, 0, -days)
	base := q.db.Model(&model.JavScrapeItem{}).Where("created_at >= ?", since)
	if libraryID != "" {
		base = base.Where("library_id = ?", libraryID)
	}
	var statusRows []struct {
		Status string
		Cnt    int64
	}
	_ = base.Select("status, COUNT(*) AS cnt").Group("status").Scan(&statusRows).Error

	var errRows []struct {
		ErrorCode string
		Cnt       int64
	}
	_ = q.db.Model(&model.JavScrapeItem{}).
		Where("created_at >= ? AND error_code <> ''", since).
		Select("error_code, COUNT(*) AS cnt").
		Group("error_code").
		Order("cnt DESC").
		Scan(&errRows).Error

	var srcRows []struct {
		Source string
		Cnt    int64
	}
	_ = q.db.Model(&model.JavScrapeItem{}).
		Where("created_at >= ? AND source <> ''", since).
		Select("source, COUNT(*) AS cnt").
		Group("source").
		Order("cnt DESC").
		Scan(&srcRows).Error

	byStatus := map[string]int64{}
	total := int64(0)
	for _, r := range statusRows {
		byStatus[r.Status] = r.Cnt
		total += r.Cnt
	}
	byError := map[string]int64{}
	for _, r := range errRows {
		byError[r.ErrorCode] = r.Cnt
	}
	bySource := map[string]int64{}
	for _, r := range srcRows {
		bySource[r.Source] = r.Cnt
	}
	successRate := 0.0
	if total > 0 {
		successRate = float64(byStatus["succeeded"]+byStatus["partial"]) / float64(total) * 100
	}
	ov, _ := q.GetLibraryOverview(libraryID)
	sortKeys := make([]string, 0, len(bySource))
	for k := range bySource {
		sortKeys = append(sortKeys, k)
	}
	sort.Strings(sortKeys)

	return map[string]any{
		"days":         days,
		"library_id":   libraryID,
		"total_items":  total,
		"success_rate": successRate,
		"by_status":    byStatus,
		"by_error":     byError,
		"by_source":    bySource,
		"overview":     ov,
	}, nil
}
