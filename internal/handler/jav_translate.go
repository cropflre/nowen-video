package handler

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/service"
)

const (
	settingJavTitleTranslateEnabled  = "jav_translate_title_enabled"
	settingJavTitleTranslateAuto     = "jav_translate_title_auto"
	settingJavSeriesTranslateEnabled = "jav_translate_series_enabled"
	settingJavSeriesTranslateAuto    = "jav_translate_series_auto"
	settingJavTranslateEngine        = "jav_translate_engine" // auto / free / ai
)

type javTranslatePrefs struct {
	TitleEnabled  bool   `json:"title_enabled"`
	TitleAuto     bool   `json:"title_auto"`
	SeriesEnabled bool   `json:"series_enabled"`
	SeriesAuto    bool   `json:"series_auto"`
	Engine        string `json:"engine"`
}

type javTranslateJobState struct {
	Kind       string             `json:"kind"` // works / series
	Mode       string             `json:"mode"` // missing / all
	Running    bool               `json:"running"`
	Total      int                `json:"total"`
	Done       int                `json:"done"`
	Succeeded  int                `json:"succeeded"`
	Failed     int                `json:"failed"`
	Skipped    int                `json:"skipped"`
	EngineUsed string             `json:"engine_used"`
	LastError  string             `json:"last_error,omitempty"`
	StartedAt  *time.Time         `json:"started_at,omitempty"`
	FinishedAt *time.Time         `json:"finished_at,omitempty"`
	cancel     context.CancelFunc `json:"-"`
}

func (j *javTranslateJobState) snapshot() *javTranslateJobState {
	if j == nil {
		return nil
	}
	cp := *j
	cp.cancel = nil
	return &cp
}

func (h *JavHandler) loadTranslatePrefs() javTranslatePrefs {
	prefs := javTranslatePrefs{
		TitleEnabled:  true,
		TitleAuto:     false,
		SeriesEnabled: true,
		SeriesAuto:    false,
		Engine:        "auto",
	}
	if h.settingRepo == nil {
		return prefs
	}
	all, err := h.settingRepo.GetAll()
	if err != nil {
		return prefs
	}
	prefs.TitleEnabled = getBoolSetting(all, settingJavTitleTranslateEnabled, true)
	prefs.TitleAuto = getBoolSetting(all, settingJavTitleTranslateAuto, false)
	prefs.SeriesEnabled = getBoolSetting(all, settingJavSeriesTranslateEnabled, true)
	prefs.SeriesAuto = getBoolSetting(all, settingJavSeriesTranslateAuto, false)
	engine := strings.ToLower(strings.TrimSpace(getStrSetting(all, settingJavTranslateEngine, "auto")))
	if engine == "auto" || engine == "free" || engine == "ai" {
		prefs.Engine = engine
	}
	return prefs
}

func (h *JavHandler) collectTranslateStats() (worksTotal, worksTranslated, worksMissing, seriesTotal, seriesTranslated, seriesMissing int) {
	if h.db == nil {
		return
	}
	type workRow struct {
		Title           string
		OrigTitle       string
		TranslatedTitle string
	}
	var works []workRow
	_ = h.db.Model(&model.JavWork{}).Select("title, orig_title, translated_title").Find(&works).Error
	for _, w := range works {
		src := strings.TrimSpace(w.OrigTitle)
		if src == "" {
			src = strings.TrimSpace(w.Title)
		}
		if src == "" {
			continue
		}
		worksTotal++
		if strings.TrimSpace(w.TranslatedTitle) != "" || service.IsChineseText(src) {
			worksTranslated++
		} else {
			worksMissing++
		}
	}

	var seriesNames []string
	_ = h.db.Model(&model.JavWork{}).
		Where("series_name <> ''").
		Distinct("series_name").
		Pluck("series_name", &seriesNames).Error

	var existing []model.JavSeriesTranslation
	_ = h.db.Find(&existing).Error
	trMap := make(map[string]string, len(existing))
	for _, item := range existing {
		if strings.TrimSpace(item.ChineseName) != "" {
			trMap[item.Name] = strings.TrimSpace(item.ChineseName)
		}
	}
	for _, name := range seriesNames {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		seriesTotal++
		if trMap[name] != "" || service.IsChineseText(name) {
			seriesTranslated++
		} else {
			seriesMissing++
		}
	}
	return
}

// GetTranslatePrefs 面向所有已授权浏览用户的轻量翻译偏好读取接口
func (h *JavHandler) GetTranslatePrefs(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"data": h.loadTranslatePrefs()})
}

// GetTranslateConfig 获取 AI 翻译与免费翻译完整配置、运行状态、覆盖统计与批量任务进度
func (h *JavHandler) GetTranslateConfig(c *gin.Context) {
	prefs := h.loadTranslatePrefs()
	aiEnabled, aiProvider, aiModel := h.scraper.AITranslateInfo()
	effectiveEngine := "free"
	if (prefs.Engine == "auto" || prefs.Engine == "ai") && aiEnabled {
		effectiveEngine = "ai"
	} else if prefs.Engine == "ai" && !aiEnabled {
		effectiveEngine = "ai_unavailable"
	}

	wTotal, wTr, wMiss, sTotal, sTr, sMiss := h.collectTranslateStats()

	h.translateMu.Lock()
	titleJob := h.titleJob.snapshot()
	seriesJob := h.seriesJob.snapshot()
	h.translateMu.Unlock()

	c.JSON(http.StatusOK, gin.H{
		"data": gin.H{
			"title_enabled":    prefs.TitleEnabled,
			"title_auto":       prefs.TitleAuto,
			"series_enabled":   prefs.SeriesEnabled,
			"series_auto":      prefs.SeriesAuto,
			"engine":           prefs.Engine,
			"ai_enabled":       aiEnabled,
			"ai_provider":      aiProvider,
			"ai_model":         aiModel,
			"effective_engine": effectiveEngine,
			"free_providers":   []string{"Google 免费翻译", "MyMemory 免费翻译"},
			"stats": gin.H{
				"works_total":       wTotal,
				"works_translated":  wTr,
				"works_missing":     wMiss,
				"series_total":      sTotal,
				"series_translated": sTr,
				"series_missing":    sMiss,
			},
			"title_job":  titleJob,
			"series_job": seriesJob,
		},
	})
}

// UpdateTranslateConfig 更新 JAV 标题/系列翻译与引擎模式设置
func (h *JavHandler) UpdateTranslateConfig(c *gin.Context) {
	var req struct {
		TitleEnabled  *bool   `json:"title_enabled"`
		TitleAuto     *bool   `json:"title_auto"`
		SeriesEnabled *bool   `json:"series_enabled"`
		SeriesAuto    *bool   `json:"series_auto"`
		Engine        *string `json:"engine"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求参数无效"})
		return
	}
	if h.settingRepo == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "设置存储服务未就绪"})
		return
	}

	kvs := make(map[string]string)
	if req.TitleEnabled != nil {
		kvs[settingJavTitleTranslateEnabled] = boolToStr(*req.TitleEnabled)
	}
	if req.TitleAuto != nil {
		kvs[settingJavTitleTranslateAuto] = boolToStr(*req.TitleAuto)
	}
	if req.SeriesEnabled != nil {
		kvs[settingJavSeriesTranslateEnabled] = boolToStr(*req.SeriesEnabled)
	}
	if req.SeriesAuto != nil {
		kvs[settingJavSeriesTranslateAuto] = boolToStr(*req.SeriesAuto)
	}
	if req.Engine != nil {
		engine := strings.ToLower(strings.TrimSpace(*req.Engine))
		if engine != "auto" && engine != "free" && engine != "ai" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "翻译引擎仅支持 auto、free 或 ai"})
			return
		}
		kvs[settingJavTranslateEngine] = engine
	}
	if len(kvs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "未提供任何翻译设置项"})
		return
	}
	if err := h.settingRepo.SetMulti(kvs); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存翻译配置失败"})
		return
	}

	if req.TitleEnabled != nil {
		h.syncAllWorksTitlesToMedia(*req.TitleEnabled)
	}

	h.GetTranslateConfig(c)
}

// TestTranslate 测试当前引擎（或指定引擎）的实时翻译效果
func (h *JavHandler) TestTranslate(c *gin.Context) {
	var req struct {
		Text   string `json:"text"`
		Engine string `json:"engine"`
		Kind   string `json:"kind"`
	}
	_ = c.ShouldBindJSON(&req)
	sample := strings.TrimSpace(req.Text)
	if sample == "" {
		sample = "新人 専属 20歳 爽やか美少女 AVデビュー"
	}
	engine := strings.ToLower(strings.TrimSpace(req.Engine))
	if engine == "" {
		engine = h.loadTranslatePrefs().Engine
	}
	kind := strings.TrimSpace(req.Kind)
	if kind == "" {
		kind = "title"
	}

	start := time.Now()
	translated, used, err := h.scraper.TranslateSmart(sample, kind, engine, "zh-CN")
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
			"data": gin.H{
				"source":      sample,
				"engine_used": used,
				"elapsed_ms":  elapsed,
			},
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data": gin.H{
			"source":      sample,
			"translated":  translated,
			"engine_used": used,
			"elapsed_ms":  elapsed,
		},
	})
}

// TranslateWorksNow 即时翻译当前页指定作品 ID 的缺失中文标题（供「自动翻译」调用）
func (h *JavHandler) TranslateWorksNow(c *gin.Context) {
	var req struct {
		WorkIDs []string `json:"work_ids" binding:"required"`
		Force   bool     `json:"force"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.WorkIDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供有效的 work_ids"})
		return
	}
	ids := dedupeNonEmpty(req.WorkIDs, 40)
	var works []model.JavWork
	if err := h.db.Where("id IN ?", ids).Find(&works).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询作品失败"})
		return
	}

	targets := make([]model.JavWork, 0, len(works))
	texts := make([]string, 0, len(works))
	for _, w := range works {
		if !req.Force && strings.TrimSpace(w.TranslatedTitle) != "" {
			continue
		}
		src := strings.TrimSpace(w.OrigTitle)
		if src == "" {
			src = strings.TrimSpace(w.Title)
		}
		if src == "" || service.IsChineseText(src) {
			continue
		}
		targets = append(targets, w)
		texts = append(texts, src)
	}
	if len(targets) == 0 {
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"translated": map[string]string{}, "succeeded": 0, "failed": 0, "engine_used": ""}})
		return
	}

	prefs := h.loadTranslatePrefs()
	results, used, err := h.scraper.TranslateBatchSmart(texts, "title", prefs.Engine, "zh-CN")
	if err != nil && len(results) == 0 {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}

	translatedMap := make(map[string]string, len(targets))
	succeeded, failed := 0, 0
	for i, w := range targets {
		tr := ""
		if i < len(results) {
			tr = strings.TrimSpace(results[i])
		}
		if tr == "" {
			failed++
			continue
		}
		if err := h.db.Model(&model.JavWork{}).Where("id = ?", w.ID).Update("translated_title", tr).Error; err == nil {
			w.TranslatedTitle = tr
			h.syncWorkTitleToMedia(&w, prefs.TitleEnabled)
			translatedMap[w.ID] = tr
			succeeded++
		} else {
			failed++
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"data": gin.H{
			"translated":  translatedMap,
			"succeeded":   succeeded,
			"failed":      failed,
			"engine_used": used,
		},
	})
}

// TranslateSeriesNow 即时翻译当前页指定系列名的缺失中文译名（供「系列自动翻译」调用）
func (h *JavHandler) TranslateSeriesNow(c *gin.Context) {
	var req struct {
		Names []string `json:"names" binding:"required"`
		Force bool     `json:"force"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.Names) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供有效的系列名列表"})
		return
	}
	names := dedupeNonEmpty(req.Names, 60)

	existingMap := map[string]string{}
	if !req.Force {
		var rows []model.JavSeriesTranslation
		_ = h.db.Where("name IN ?", names).Find(&rows).Error
		for _, r := range rows {
			if strings.TrimSpace(r.ChineseName) != "" {
				existingMap[r.Name] = strings.TrimSpace(r.ChineseName)
			}
		}
	}

	targets := make([]string, 0, len(names))
	for _, name := range names {
		if !req.Force && existingMap[name] != "" {
			continue
		}
		if service.IsChineseText(name) {
			continue
		}
		targets = append(targets, name)
	}
	if len(targets) == 0 {
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"translated": map[string]string{}, "succeeded": 0, "failed": 0, "engine_used": ""}})
		return
	}

	prefs := h.loadTranslatePrefs()
	results, used, err := h.scraper.TranslateBatchSmart(targets, "series", prefs.Engine, "zh-CN")
	if err != nil && len(results) == 0 {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}

	translatedMap := make(map[string]string, len(targets))
	succeeded, failed := 0, 0
	for i, name := range targets {
		tr := ""
		if i < len(results) {
			tr = strings.TrimSpace(results[i])
		}
		if tr == "" {
			failed++
			continue
		}
		if err := h.catalog.UpdateSeriesTranslation(c.Request.Context(), name, tr); err == nil {
			translatedMap[name] = tr
			succeeded++
		} else {
			failed++
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"data": gin.H{
			"translated":  translatedMap,
			"succeeded":   succeeded,
			"failed":      failed,
			"engine_used": used,
		},
	})
}

// StartBatchTranslateWorks 后台批量翻译整个影片库的 JAV 标题
func (h *JavHandler) StartBatchTranslateWorks(c *gin.Context) {
	var req struct {
		Mode      string `json:"mode"` // missing / all
		LibraryID string `json:"library_id"`
	}
	_ = c.ShouldBindJSON(&req)
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "all" {
		mode = "missing"
	}

	h.translateMu.Lock()
	if h.titleJob != nil && h.titleJob.Running {
		snap := h.titleJob.snapshot()
		h.translateMu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"error": "标题批量翻译任务正在运行中", "data": snap})
		return
	}

	q := h.db.Model(&model.JavWork{})
	if strings.TrimSpace(req.LibraryID) != "" {
		q = q.Where("library_id = ?", strings.TrimSpace(req.LibraryID))
	}
	var allWorks []model.JavWork
	_ = q.Select("id, canonical_code, title, orig_title, translated_title").Find(&allWorks).Error

	targets := make([]model.JavWork, 0, len(allWorks))
	skipped := 0
	for _, w := range allWorks {
		src := strings.TrimSpace(w.OrigTitle)
		if src == "" {
			src = strings.TrimSpace(w.Title)
		}
		if src == "" || service.IsChineseText(src) {
			skipped++
			continue
		}
		if mode == "missing" && strings.TrimSpace(w.TranslatedTitle) != "" {
			skipped++
			continue
		}
		targets = append(targets, w)
	}

	now := time.Now()
	if len(targets) == 0 {
		done := &javTranslateJobState{
			Kind:       "works",
			Mode:       mode,
			Running:    false,
			Total:      0,
			Done:       0,
			Skipped:    skipped,
			StartedAt:  &now,
			FinishedAt: &now,
		}
		h.titleJob = done
		h.translateMu.Unlock()
		c.JSON(http.StatusOK, gin.H{"data": done.snapshot(), "message": "所有作品标题均已有译文或已是中文，无需翻译"})
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	job := &javTranslateJobState{
		Kind:      "works",
		Mode:      mode,
		Running:   true,
		Total:     len(targets),
		Skipped:   skipped,
		StartedAt: &now,
		cancel:    cancel,
	}
	h.titleJob = job
	h.translateMu.Unlock()

	prefs := h.loadTranslatePrefs()
	go h.runBatchWorksTranslate(ctx, job, targets, prefs.Engine, prefs.TitleEnabled)

	c.JSON(http.StatusOK, gin.H{"data": job.snapshot(), "message": "已启动影片库标题批量翻译"})
}

func (h *JavHandler) runBatchWorksTranslate(ctx context.Context, job *javTranslateJobState, targets []model.JavWork, engine string, syncToMedia bool) {
	defer func() {
		now := time.Now()
		h.translateMu.Lock()
		job.Running = false
		job.FinishedAt = &now
		job.cancel = nil
		h.translateMu.Unlock()
	}()

	aiEnabled, _, _ := h.scraper.AITranslateInfo()
	chunkSize := 1
	if (engine == "auto" || engine == "ai") && aiEnabled {
		chunkSize = 8
	}

	for start := 0; start < len(targets); start += chunkSize {
		select {
		case <-ctx.Done():
			h.translateMu.Lock()
			job.LastError = "任务已手动取消"
			h.translateMu.Unlock()
			return
		default:
		}

		end := start + chunkSize
		if end > len(targets) {
			end = len(targets)
		}
		batch := targets[start:end]
		texts := make([]string, len(batch))
		for i, w := range batch {
			src := strings.TrimSpace(w.OrigTitle)
			if src == "" {
				src = strings.TrimSpace(w.Title)
			}
			texts[i] = src
		}

		results, used, err := h.scraper.TranslateBatchSmart(texts, "title", engine, "zh-CN")
		h.translateMu.Lock()
		if used != "" {
			job.EngineUsed = used
		}
		if err != nil {
			job.LastError = err.Error()
		}
		for i, w := range batch {
			tr := ""
			if i < len(results) {
				tr = strings.TrimSpace(results[i])
			}
			if tr != "" {
				if uerr := h.db.Model(&model.JavWork{}).Where("id = ?", w.ID).Update("translated_title", tr).Error; uerr == nil {
					w.TranslatedTitle = tr
					h.syncWorkTitleToMedia(&w, syncToMedia)
					job.Succeeded++
				} else {
					job.Failed++
				}
			} else {
				job.Failed++
			}
			job.Done++
		}
		h.translateMu.Unlock()

		if chunkSize == 1 && end < len(targets) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(200 * time.Millisecond):
			}
		}
	}
}

// StartBatchTranslateSeries 后台批量翻译全部 JAV 系列名称
func (h *JavHandler) StartBatchTranslateSeries(c *gin.Context) {
	var req struct {
		Mode string `json:"mode"` // missing / all
	}
	_ = c.ShouldBindJSON(&req)
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "all" {
		mode = "missing"
	}

	h.translateMu.Lock()
	if h.seriesJob != nil && h.seriesJob.Running {
		snap := h.seriesJob.snapshot()
		h.translateMu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"error": "系列批量翻译任务正在运行中", "data": snap})
		return
	}

	var allNames []string
	_ = h.db.Model(&model.JavWork{}).Where("series_name <> ''").Distinct("series_name").Pluck("series_name", &allNames).Error

	existingMap := map[string]string{}
	if mode == "missing" {
		var rows []model.JavSeriesTranslation
		_ = h.db.Find(&rows).Error
		for _, r := range rows {
			if strings.TrimSpace(r.ChineseName) != "" {
				existingMap[r.Name] = strings.TrimSpace(r.ChineseName)
			}
		}
	}

	targets := make([]string, 0, len(allNames))
	skipped := 0
	for _, raw := range allNames {
		name := strings.TrimSpace(raw)
		if name == "" || service.IsChineseText(name) {
			skipped++
			continue
		}
		if mode == "missing" && existingMap[name] != "" {
			skipped++
			continue
		}
		targets = append(targets, name)
	}

	now := time.Now()
	if len(targets) == 0 {
		done := &javTranslateJobState{
			Kind:       "series",
			Mode:       mode,
			Running:    false,
			Total:      0,
			Done:       0,
			Skipped:    skipped,
			StartedAt:  &now,
			FinishedAt: &now,
		}
		h.seriesJob = done
		h.translateMu.Unlock()
		c.JSON(http.StatusOK, gin.H{"data": done.snapshot(), "message": "所有系列名称均已有译名或已是中文，无需翻译"})
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	job := &javTranslateJobState{
		Kind:      "series",
		Mode:      mode,
		Running:   true,
		Total:     len(targets),
		Skipped:   skipped,
		StartedAt: &now,
		cancel:    cancel,
	}
	h.seriesJob = job
	h.translateMu.Unlock()

	prefs := h.loadTranslatePrefs()
	go h.runBatchSeriesTranslate(ctx, job, targets, prefs.Engine)

	c.JSON(http.StatusOK, gin.H{"data": job.snapshot(), "message": "已启动系列名称批量翻译"})
}

func (h *JavHandler) runBatchSeriesTranslate(ctx context.Context, job *javTranslateJobState, targets []string, engine string) {
	defer func() {
		now := time.Now()
		h.translateMu.Lock()
		job.Running = false
		job.FinishedAt = &now
		job.cancel = nil
		h.translateMu.Unlock()
	}()

	aiEnabled, _, _ := h.scraper.AITranslateInfo()
	chunkSize := 1
	if (engine == "auto" || engine == "ai") && aiEnabled {
		chunkSize = 10
	}

	for start := 0; start < len(targets); start += chunkSize {
		select {
		case <-ctx.Done():
			h.translateMu.Lock()
			job.LastError = "任务已手动取消"
			h.translateMu.Unlock()
			return
		default:
		}

		end := start + chunkSize
		if end > len(targets) {
			end = len(targets)
		}
		batch := targets[start:end]

		results, used, err := h.scraper.TranslateBatchSmart(batch, "series", engine, "zh-CN")
		h.translateMu.Lock()
		if used != "" {
			job.EngineUsed = used
		}
		if err != nil {
			job.LastError = err.Error()
		}
		for i, name := range batch {
			tr := ""
			if i < len(results) {
				tr = strings.TrimSpace(results[i])
			}
			if tr != "" {
				if uerr := h.catalog.UpdateSeriesTranslation(context.Background(), name, tr); uerr == nil {
					job.Succeeded++
				} else {
					job.Failed++
				}
			} else {
				job.Failed++
			}
			job.Done++
		}
		h.translateMu.Unlock()

		if chunkSize == 1 && end < len(targets) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(200 * time.Millisecond):
			}
		}
	}
}

// CancelBatchTranslate 取消正在进行的标题或系列批量翻译任务
func (h *JavHandler) CancelBatchTranslate(c *gin.Context) {
	var req struct {
		Kind string `json:"kind"` // works / series / all
	}
	_ = c.ShouldBindJSON(&req)
	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	if kind == "" {
		kind = "all"
	}

	h.translateMu.Lock()
	if (kind == "works" || kind == "all") && h.titleJob != nil && h.titleJob.cancel != nil {
		h.titleJob.cancel()
	}
	if (kind == "series" || kind == "all") && h.seriesJob != nil && h.seriesJob.cancel != nil {
		h.seriesJob.cancel()
	}
	h.translateMu.Unlock()

	c.JSON(http.StatusOK, gin.H{"data": gin.H{"ok": true}})
}

func formatJavMediaTitle(code, text string) string {
	code = strings.TrimSpace(code)
	text = strings.TrimSpace(text)
	if text == "" {
		return code
	}
	if code == "" {
		return text
	}
	if strings.HasPrefix(strings.ToUpper(text), strings.ToUpper(code)) {
		return text
	}
	return code + " " + text
}

// syncWorkTitleToMedia 将 jav_works 的译文/原文标题同步到关联的 media.title，
// 让「全部内容 / 首页 / 找片 / 详情页」与「作品」视图保持完全一致，且保留 orig_title。
func (h *JavHandler) syncWorkTitleToMedia(work *model.JavWork, preferChinese bool) {
	if h == nil || h.db == nil || work == nil || strings.TrimSpace(work.ID) == "" {
		return
	}
	var mediaIDs []string
	if err := h.db.Model(&model.JavWorkFile{}).Where("work_id = ?", work.ID).Pluck("media_id", &mediaIDs).Error; err != nil || len(mediaIDs) == 0 {
		return
	}

	orig := strings.TrimSpace(work.OrigTitle)
	if orig == "" {
		orig = strings.TrimSpace(work.Title)
	}
	tr := strings.TrimSpace(work.TranslatedTitle)

	var displayTitle string
	if preferChinese && tr != "" {
		displayTitle = formatJavMediaTitle(work.CanonicalCode, tr)
	} else {
		displayTitle = formatJavMediaTitle(work.CanonicalCode, orig)
	}
	if displayTitle == "" {
		return
	}

	_ = h.db.Model(&model.Media{}).Where("id IN ?", mediaIDs).Update("title", displayTitle).Error
	if orig != "" {
		_ = h.db.Model(&model.Media{}).Where("id IN ? AND (orig_title IS NULL OR orig_title = '')", mediaIDs).Update("orig_title", orig).Error
	}
}

// syncAllWorksTitlesToMedia 批量同步全部已译 JAV 作品标题到关联 media 记录（切换开关或启动时调用）。
func (h *JavHandler) syncAllWorksTitlesToMedia(preferChinese bool) {
	if h == nil || h.db == nil {
		return
	}
	var works []model.JavWork
	if err := h.db.Model(&model.JavWork{}).
		Select("id, canonical_code, title, orig_title, translated_title").
		Where("translated_title <> ''").
		Find(&works).Error; err != nil {
		return
	}
	for i := range works {
		h.syncWorkTitleToMedia(&works[i], preferChinese)
	}
}

func dedupeNonEmpty(items []string, limit int) []string {
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, raw := range items {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}
