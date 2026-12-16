package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrJavRevisionConflict = errors.New("媒体或作品已被其他操作修改，请重新预览后再提交")
	ErrJavPreviewExpired   = errors.New("预览会话已过期或不存在，请重新预览")
	ErrJavAlreadyReverted  = errors.New("该变更记录已撤销")
	ErrJavInvalidTarget    = errors.New("目标媒体或媒体库不存在")
)

// JavLibraryIDs scopes catalog, file and extension queries to explicit code matching.
// The legacy allow_adult_content preference alone never changes a library's source.
func JavLibraryIDs(db *gorm.DB) *gorm.DB {
	return db.Model(&model.Library{}).Select("id").Where("LOWER(TRIM(content_mode)) = ?", "jav")
}

func requireJavLibrary(db *gorm.DB, id string) error {
	var lib model.Library
	if err := db.Select("id", "content_mode").First(&lib, "id = ?", id).Error; err != nil || !lib.IsJavLibrary() {
		return ErrJavInvalidTarget
	}
	return nil
}

// ==================== 预览与提交协议结构体 ====================

type JavPreviewRequest struct {
	AdminID      string         `json:"-"`
	MediaID      string         `json:"media_id"`
	Code         string         `json:"code"`          // 可选：指定或覆盖番号
	ParseOnly    bool           `json:"parse_only"`    // true=仅本地解析，零联网零写入
	BypassCache  bool           `json:"bypass_cache"`  // true=绕过缓存重刮
	Mode         string         `json:"mode"`          // fill-missing (默认) / replace
	ExternalMeta *AdultMetadata `json:"external_meta"` // 可选：由浏览器扩展或 NFO 传入的候选数据
}

type JavFieldDiff struct {
	Field     string `json:"field"`
	Before    string `json:"before"`
	After     string `json:"after"`
	Source    string `json:"source,omitempty"`
	Locked    bool   `json:"locked"`
	WillApply bool   `json:"will_apply"`
	Reason    string `json:"reason,omitempty"`
}

type JavPreviewResponse struct {
	PreviewID     string          `json:"preview_id"`
	MediaID       string          `json:"media_id"`
	LibraryID     string          `json:"library_id"`
	BaseRevision  int             `json:"base_revision"`
	Mode          string          `json:"mode"`
	Parse         *JavParseResult `json:"parse"`
	Candidate     *AdultMetadata  `json:"candidate,omitempty"`
	Diffs         []JavFieldDiff  `json:"diffs"`
	AffectedFiles int             `json:"affected_files"`
	ErrorCode     string          `json:"error_code,omitempty"`
	ErrorMessage  string          `json:"error_message,omitempty"`
	ExpiresAt     time.Time       `json:"expires_at"`
}

type JavApplyRequest struct {
	AdminID              string          `json:"-"`
	MediaID              string          `json:"media_id"`
	PreviewID            string          `json:"preview_id"`
	CandidateID          string          `json:"candidate_id"`
	ExpectedRevision     int             `json:"expected_revision"`
	Mode                 string          `json:"mode"` // fill-missing / replace
	Fields               []string        `json:"fields"`
	Scope                string          `json:"scope"` // file (默认) / group
	IdempotencyKey       string          `json:"idempotency_key"`
	TaskID               string          `json:"task_id"`
	ManualBound          bool            `json:"manual_bound"`
	Meta                 *AdultMetadata  `json:"meta,omitempty"`  // 内部调用或无 preview_id 时直接传入
	Parse                *JavParseResult `json:"parse,omitempty"` // 内部调用可选传入
	BrowserBatchCode     string          `json:"-"`
	BrowserBatchRevision *int            `json:"-"`
	SyncAssets           bool            `json:"-"` // true 时等待图片补全后再返回（用于同步校验）
}

type JavApplyResponse struct {
	MediaID     string `json:"media_id"`
	WorkID      string `json:"work_id"`
	ChangeID    string `json:"change_id"`
	NewRevision int    `json:"new_revision"`
	Status      string `json:"status"` // succeeded / partial
	Idempotent  bool   `json:"idempotent,omitempty"`
	AssetQueued int    `json:"asset_queued"`
}

type JavUndoRequest struct {
	AdminID  string `json:"-"`
	ChangeID string `json:"change_id"`
	Force    bool   `json:"force"`
}

type JavRebindRequest struct {
	AdminID     string  `json:"-"`
	MediaID     string  `json:"media_id"`
	Code        string  `json:"code"`
	Scope       string  `json:"scope"` // file / group
	Ignored     *bool   `json:"ignored"`
	Unbind      bool    `json:"unbind"`
	SplitPart   bool    `json:"split_part"`
	PartIndex   *int    `json:"part_index"`
	VersionTag  *string `json:"version_tag"`
	PreviewOnly bool    `json:"preview_only"`
}

type JavRebindResponse struct {
	AffectedMediaIDs []string `json:"affected_media_ids"`
	AffectedCount    int      `json:"affected_count"`
	WorkID           string   `json:"work_id,omitempty"`
	ChangeID         string   `json:"change_id,omitempty"`
	CanonicalCode    string   `json:"canonical_code,omitempty"`
	PreviewOnly      bool     `json:"preview_only"`
}

type javPreviewSession struct {
	ID           string
	AdminID      string
	MediaID      string
	LibraryID    string
	BaseRevision int
	Mode         string
	Parse        *JavParseResult
	Candidate    *AdultMetadata
	ExpiresAt    time.Time
}

// mediaSnapshot 用于 ChangeLog 精确回滚
type mediaSnapshot struct {
	Title        string  `json:"title"`
	OrigTitle    string  `json:"orig_title"`
	Num          string  `json:"num"`
	Overview     string  `json:"overview"`
	OriginalPlot string  `json:"original_plot"`
	Studio       string  `json:"studio"`
	Maker        string  `json:"maker"`
	Label        string  `json:"label"`
	Publisher    string  `json:"publisher"`
	ReleaseDate  string  `json:"release_date"`
	Premiered    string  `json:"premiered"`
	Year         int     `json:"year"`
	Runtime      int     `json:"runtime"`
	Rating       float64 `json:"rating"`
	Genres       string  `json:"genres"`
	Tags         string  `json:"tags"`
	PosterPath   string  `json:"poster_path"`
	BackdropPath string  `json:"backdrop_path"`
	TrailerURL   string  `json:"trailer_url"`
	Website      string  `json:"website"`
	MPAA         string  `json:"mpaa"`
	StackGroup   string  `json:"stack_group"`
	StackOrder   int     `json:"stack_order"`
	VersionGroup string  `json:"version_group"`
	VersionTag   string  `json:"version_tag"`
	ScrapeStatus string  `json:"scrape_status"`
	WorkID       string  `json:"work_id,omitempty"`
	Canonical    string  `json:"canonical_code,omitempty"`
	ManualBound  bool    `json:"manual_bound,omitempty"`
	Ignored      bool    `json:"ignored,omitempty"`
}

type personRelSnapshot struct {
	PersonID  string `json:"person_id"`
	Role      string `json:"role"`
	Character string `json:"character"`
	SortOrder int    `json:"sort_order"`
}

// ==================== JavCommitService ====================

type JavCommitService struct {
	db      *gorm.DB
	cfg     *config.Config
	scraper *AdultScraperService
	assets  *JavAssetService
	nfo     *NFOService
	wsHub   *WSHub
	logger  *zap.SugaredLogger

	mu       sync.Mutex
	txMu     sync.Mutex // 串行化 SQLite 短写事务，彻底避免 WAL 读升写 SQLITE_BUSY 与同番号唯一键竞态
	previews map[string]*javPreviewSession
}

func NewJavCommitService(
	db *gorm.DB,
	cfg *config.Config,
	scraper *AdultScraperService,
	assets *JavAssetService,
	nfo *NFOService,
	logger *zap.SugaredLogger,
) *JavCommitService {
	return &JavCommitService{
		db:       db,
		cfg:      cfg,
		scraper:  scraper,
		assets:   assets,
		nfo:      nfo,
		logger:   logger,
		previews: make(map[string]*javPreviewSession),
	}
}

func (s *JavCommitService) SetWSHub(hub *WSHub) { s.wsHub = hub }

// ResolveParseForMedia 综合人工绑定、合法同名 NFO、文件名与父目录解析媒体番号（纯只读，不修改磁盘和数据库）
func (s *JavCommitService) ResolveParseForMedia(ctx context.Context, media *model.Media, overrideCode string) *JavParseResult {
	var wf model.JavWorkFile
	_ = s.db.WithContext(ctx).Where("media_id = ?", media.ID).First(&wf).Error

	siblingCount := s.countSiblingVideos(ctx, media.LibraryID, media.FilePath)
	manualCode := strings.TrimSpace(overrideCode)
	if manualCode == "" && wf.ManualBound && wf.CanonicalCode != "" {
		manualCode = wf.CanonicalCode
	}
	nfoCode := s.readExactSameNameNFOCode(media.FilePath)

	return ParseCodeDetailed(media.FilePath, JavParseOptions{
		ManualCode:        manualCode,
		NFOCode:           nfoCode,
		SiblingVideoCount: siblingCount,
	})
}

func (s *JavCommitService) countSiblingVideos(ctx context.Context, libraryID, filePath string) int {
	dir := filepath.Dir(filePath)
	if dir == "" || dir == "." {
		return 1
	}
	var all []string
	prefix := dir + string(filepath.Separator)
	_ = s.db.WithContext(ctx).Model(&model.Media{}).
		Where("library_id = ? AND file_path LIKE ?", libraryID, prefix+"%").
		Pluck("file_path", &all).Error
	count := 0
	for _, p := range all {
		if filepath.Dir(p) == dir {
			count++
		}
	}
	if count == 0 {
		return 1
	}
	return count
}

// readExactSameNameNFOCode 仅读取与视频完全同名的 .nfo 中的番号（多视频目录绝不盲取首个 NFO）
func (s *JavCommitService) readExactSameNameNFOCode(videoPath string) string {
	if s.nfo == nil || videoPath == "" || IsWebDAVPath(videoPath) {
		return ""
	}
	nfoPath := strings.TrimSuffix(videoPath, filepath.Ext(videoPath)) + ".nfo"
	if _, err := os.Stat(nfoPath); err != nil {
		return ""
	}
	var tmp model.Media
	if err := s.nfo.ParseMovieNFO(nfoPath, &tmp); err != nil {
		return ""
	}
	return strings.TrimSpace(tmp.Num)
}

// ReadLocalNFOMetadata 从同名 NFO 读取完整本地元数据（用于离线模式与「仅本地 NFO」模式）
func (s *JavCommitService) ReadLocalNFOMetadata(videoPath string) *AdultMetadata {
	if s.nfo == nil || videoPath == "" || IsWebDAVPath(videoPath) {
		return nil
	}
	nfoPath := strings.TrimSuffix(videoPath, filepath.Ext(videoPath)) + ".nfo"
	if _, err := os.Stat(nfoPath); err != nil {
		return nil
	}
	var tmp model.Media
	if err := s.nfo.ParseMovieNFO(nfoPath, &tmp); err != nil {
		return nil
	}
	code := strings.TrimSpace(tmp.Num)
	if code == "" {
		parsed := ParseCodeDetailed(videoPath, JavParseOptions{})
		code = parsed.CanonicalCode
	}
	if code == "" && strings.TrimSpace(tmp.Title) == "" {
		return nil
	}
	cleanTitle := strings.TrimSpace(tmp.Title)
	normCode := NormalizeJavCode(code)
	if normCode != "" && strings.HasPrefix(strings.ToUpper(cleanTitle), normCode+" ") {
		cleanTitle = strings.TrimSpace(cleanTitle[len(normCode):])
	}
	meta := &AdultMetadata{
		Code:          normCode,
		ActualCode:    code,
		Title:         cleanTitle,
		OriginalTitle: strings.TrimSpace(tmp.OrigTitle),
		Plot:          strings.TrimSpace(tmp.Overview),
		OriginalPlot:  strings.TrimSpace(tmp.OriginalPlot),
		Studio:        strings.TrimSpace(tmp.Studio),
		Label:         strings.TrimSpace(tmp.Label),
		ReleaseDate:   strings.TrimSpace(tmp.ReleaseDate),
		Duration:      tmp.Runtime,
		Rating:        tmp.Rating,
		RatingScale:   10,
		Trailer:       strings.TrimSpace(tmp.TrailerURL),
		Source:        "local_nfo",
		Genres:        []string{},
		Actresses:     []string{},
		FieldSources:  map[string]string{},
	}
	if meta.Studio == "" {
		meta.Studio = strings.TrimSpace(tmp.Maker)
	}
	if meta.ReleaseDate == "" {
		meta.ReleaseDate = strings.TrimSpace(tmp.Premiered)
	}
	if tmp.Genres != "" {
		for _, g := range strings.Split(tmp.Genres, ",") {
			if g = strings.TrimSpace(g); g != "" {
				meta.Genres = append(meta.Genres, g)
			}
		}
	}
	if actors, directors, err := s.nfo.GetActorsFromNFO(nfoPath); err == nil {
		for _, a := range actors {
			if n := strings.TrimSpace(a.Name); n != "" {
				meta.Actresses = append(meta.Actresses, n)
			}
		}
		if len(directors) > 0 {
			meta.Director = strings.TrimSpace(directors[0])
		}
	}
	populateFieldSources(meta, "local_nfo")
	return meta
}

// Preview 生成结构化差异预览（parse_only 零联网；联网预览绝不修改数据库和磁盘）
func (s *JavCommitService) Preview(ctx context.Context, req JavPreviewRequest) (*JavPreviewResponse, error) {
	var media model.Media
	if err := s.db.WithContext(ctx).First(&media, "id = ?", req.MediaID).Error; err != nil {
		return nil, ErrJavInvalidTarget
	}
	var lib model.Library
	if err := s.db.WithContext(ctx).First(&lib, "id = ?", media.LibraryID).Error; err != nil || !lib.IsJavLibrary() {
		return nil, ErrJavInvalidTarget
	}

	mode := string(ParseScrapeMode(req.Mode))
	parse := s.ResolveParseForMedia(ctx, &media, req.Code)

	resp := &JavPreviewResponse{
		PreviewID:     uuid.New().String(),
		MediaID:       media.ID,
		LibraryID:     media.LibraryID,
		BaseRevision:  media.MetadataRevision,
		Mode:          mode,
		Parse:         parse,
		Diffs:         []JavFieldDiff{},
		AffectedFiles: 1,
		ExpiresAt:     time.Now().Add(15 * time.Minute),
	}

	if req.ParseOnly {
		return resp, nil
	}

	var candidate *AdultMetadata
	if req.ExternalMeta != nil {
		candidate = cloneAdultMetadata(req.ExternalMeta)
		if candidate.Code == "" && parse.CanonicalCode != "" {
			candidate.Code = parse.CanonicalCode
		}
		if candidate.Source == "" {
			candidate.Source = "external"
		}
		populateFieldSources(candidate, candidate.Source)
	} else {
		// 优先读取本地 NFO（如果启用 PreferLocalNFO 且未显式绕过缓存）
		if !lib.AdultOnlineScrape || (lib.PreferLocalNFO && !req.BypassCache) {
			if localMeta := s.ReadLocalNFOMetadata(media.FilePath); localMeta != nil {
				candidate = localMeta
			}
		}
		// 如果本地无 NFO（或要求强制联网重刮）且允许联网，请求启用的数据源
		if candidate == nil {
			if !parse.AutoBindable && strings.TrimSpace(req.Code) == "" {
				resp.ErrorCode = JavErrUnrecognized
				resp.ErrorMessage = "无法自动确定唯一番号，请手工选择或输入番号后再预览"
				return resp, nil
			}
			targetCode := parse.CanonicalCode
			if strings.TrimSpace(req.Code) != "" {
				targetCode = NormalizeJavCode(req.Code)
			}
			if !lib.AdultOnlineScrape || !lib.AllowAdultContent {
				resp.ErrorCode = JavErrDisabled
				resp.ErrorMessage = "该媒体库配置为「仅本地 NFO」，已跳过联网查询"
				return resp, nil
			}
			if s.scraper == nil || !s.scraper.IsEnabled() {
				resp.ErrorCode = JavErrDisabled
				resp.ErrorMessage = "全局番号刮削开关未启用"
				return resp, nil
			}
			meta, err := s.scraper.ScrapeByCodeCtx(ctx, targetCode, req.BypassCache)
			if err != nil {
				resp.ErrorCode = ClassifyJavError(err)
				resp.ErrorMessage = err.Error()
				return resp, nil
			}
			candidate = meta
		}
	}

	resp.Candidate = candidate
	resp.Diffs = buildJavFieldDiffs(&media, candidate, mode)

	// 统计同组影响文件数
	var wf model.JavWorkFile
	if err := s.db.WithContext(ctx).Where("media_id = ?", media.ID).First(&wf).Error; err == nil && wf.WorkID != "" {
		var cnt int64
		_ = s.db.WithContext(ctx).Model(&model.JavWorkFile{}).Where("work_id = ?", wf.WorkID).Count(&cnt).Error
		if cnt > 0 {
			resp.AffectedFiles = int(cnt)
		}
	}

	// 缓存短期预览会话
	s.mu.Lock()
	s.pruneExpiredPreviewsLocked()
	s.previews[resp.PreviewID] = &javPreviewSession{
		ID:           resp.PreviewID,
		AdminID:      req.AdminID,
		MediaID:      media.ID,
		LibraryID:    media.LibraryID,
		BaseRevision: media.MetadataRevision,
		Mode:         mode,
		Parse:        parse,
		Candidate:    cloneAdultMetadata(candidate),
		ExpiresAt:    resp.ExpiresAt,
	}
	s.mu.Unlock()

	return resp, nil
}

func (s *JavCommitService) pruneExpiredPreviewsLocked() {
	now := time.Now()
	for k, v := range s.previews {
		if now.After(v.ExpiresAt) {
			delete(s.previews, k)
		}
	}
}

func buildJavFieldDiffs(media *model.Media, meta *AdultMetadata, mode string) []JavFieldDiff {
	if media == nil || meta == nil {
		return nil
	}
	guard := newScrapeGuard(ParseScrapeMode(mode), media.LockedFields)
	isPlaceholder := isFilenamePlaceholderTitle(media)
	fieldSrc := func(f string) string {
		if meta.FieldSources != nil && meta.FieldSources[f] != "" {
			return meta.FieldSources[f]
		}
		return meta.Source
	}

	diffs := []JavFieldDiff{}
	add := func(field, before, after, lockKey string, empty bool) {
		if strings.TrimSpace(after) == "" {
			return
		}
		locked := lockKey != "" && guard.locked(lockKey)
		will := !locked && (!guard.fillMissing || empty)
		reason := ""
		if locked {
			reason = "字段已锁定"
		} else if !will {
			reason = "仅补缺失模式保留已有值"
		}
		diffs = append(diffs, JavFieldDiff{
			Field:     field,
			Before:    before,
			After:     after,
			Source:    fieldSrc(field),
			Locked:    locked,
			WillApply: will,
			Reason:    reason,
		})
	}

	add("num", media.Num, NormalizeJavCode(meta.Code), "", media.Num == "")
	add("title", media.Title, meta.Title, "title", media.Title == "" || isPlaceholder)
	add("orig_title", media.OrigTitle, meta.OriginalTitle, "orig_title", media.OrigTitle == "" || media.OrigTitle == media.Num)
	add("overview", media.Overview, meta.Plot, "overview", media.Overview == "")
	add("studio", media.Studio, meta.Studio, "", media.Studio == "")
	add("label", media.Label, meta.Label, "", media.Label == "")
	add("series", "", meta.Series, "", true)
	add("director", "", meta.Director, "", true)
	add("release_date", media.ReleaseDate, meta.ReleaseDate, "", media.ReleaseDate == "")
	if meta.Rating > 0 {
		normRating := normalizeAdultRating(meta.Rating, meta.RatingScale, meta.Source)
		add("rating", fmt.Sprintf("%.1f", media.Rating), fmt.Sprintf("%.1f", normRating), "rating", media.Rating == 0)
	}
	if filteredGenres := model.FilterGenresByResolution(meta.Genres, media.Resolution); len(filteredGenres) > 0 {
		add("genres", media.Genres, strings.Join(filteredGenres, ","), "genres", media.Genres == "")
	}
	if len(meta.Actresses) > 0 {
		add("actresses", "", strings.Join(meta.Actresses, ", "), "", true)
	}
	if meta.Cover != "" {
		add("poster", media.PosterPath, meta.Cover, "poster", media.PosterPath == "")
	}
	return diffs
}

// Apply 统一事务提交：幂等防重放、版本冲突校验、保存作品/文件/媒体/分级/人物差异/变更日志，并在事务外排队异步图片任务
func (s *JavCommitService) Apply(ctx context.Context, req JavApplyRequest) (*JavApplyResponse, error) {
	// 1. 幂等键检查（同键重放只返回上次结果，绝不产生重复变更）
	if key := strings.TrimSpace(req.IdempotencyKey); key != "" {
		var existing model.JavIdempotencyRecord
		if err := s.db.WithContext(ctx).First(&existing, "key = ?", key).Error; err == nil {
			var cached JavApplyResponse
			if json.Unmarshal([]byte(existing.ResponseJSON), &cached) == nil {
				cached.Idempotent = true
				return &cached, nil
			}
		}
	}

	// 2. 加载预览会话或直接传入的元数据
	var (
		meta  *AdultMetadata
		parse *JavParseResult
	)
	if req.PreviewID != "" {
		s.mu.Lock()
		sess, ok := s.previews[req.PreviewID]
		s.mu.Unlock()
		if !ok || time.Now().After(sess.ExpiresAt) {
			return nil, ErrJavPreviewExpired
		}
		if req.AdminID != "" && sess.AdminID != "" && sess.AdminID != req.AdminID {
			return nil, ErrForbidden
		}
		if req.MediaID != "" && sess.MediaID != req.MediaID {
			return nil, ErrJavInvalidTarget
		}
		req.MediaID = sess.MediaID
		if req.ExpectedRevision == 0 {
			req.ExpectedRevision = sess.BaseRevision
		}
		if req.Mode == "" {
			req.Mode = sess.Mode
		}
		meta = cloneAdultMetadata(sess.Candidate)
		parse = sess.Parse
	} else {
		meta = cloneAdultMetadata(req.Meta)
		parse = req.Parse
	}

	if meta == nil {
		return nil, errors.New("缺少可提交的候选元数据")
	}
	mode := string(ParseScrapeMode(req.Mode))
	fieldFilter := buildFieldWhitelist(req.Fields)

	var (
		applyResp JavApplyResponse
		workIDOut string
	)

	// 3. 事务内校验、保存主记录、作品聚合、人物差异、分级与变更日志（无任何网络调用）
	s.txMu.Lock()
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var media model.Media
		if err := tx.First(&media, "id = ?", req.MediaID).Error; err != nil {
			return ErrJavInvalidTarget
		}
		var lib model.Library
		if err := tx.First(&lib, "id = ?", media.LibraryID).Error; err != nil || !lib.IsJavLibrary() {
			return ErrJavInvalidTarget
		}
		if req.ExpectedRevision > 0 && media.MetadataRevision != req.ExpectedRevision {
			return ErrJavRevisionConflict
		}

		if parse == nil {
			parse = s.ResolveParseForMedia(ctx, &media, meta.Code)
		}
		canonical := NormalizeJavCode(meta.Code)
		if canonical == "" {
			canonical = parse.CanonicalCode
		}
		if canonical == "" {
			return newJavError(JavErrUnrecognized, "", "缺少有效规范番号，禁止写入", nil)
		}
		codeType := parse.CodeType
		if codeType == "" {
			codeType = "standard"
		}

		// 捕获变更前快照（字段 + 人物关联）
		var existingWF model.JavWorkFile
		_ = tx.Where("media_id = ?", media.ID).First(&existingWF).Error
		if req.BrowserBatchCode != "" {
			if req.BrowserBatchRevision == nil || media.MetadataRevision != *req.BrowserBatchRevision ||
				!JavBrowserBatchEligible(media.ScrapeStatus, existingWF) ||
				!CodesEquivalent(JavBrowserBatchTargetCode(media, existingWF), req.BrowserBatchCode) ||
				!CodesEquivalent(req.BrowserBatchCode, meta.Code) {
				return ErrJavRevisionConflict
			}
			mode = string(ScrapeModeFillMissing)
			canonical = JavBrowserBatchTargetCode(media, existingWF)
		}
		beforeSnap := snapshotMedia(&media, &existingWF)
		beforePeople := loadPeopleSnapshot(tx, media.ID)

		// 按字段白名单过滤 meta 副本
		filteredMeta := filterAdultMetadataFields(meta, fieldFilter)
		filteredMeta.Code = canonical

		// 合并到 Media（遵循 scrapeGuard，绝不污染非目标列）
		ApplyAdultMetadataFields(&media, filteredMeta, mode)

		// Upsert JavWork（库内按 library_id + code_type + canonical_code 唯一）
		work, err := upsertJavWorkTx(tx, &lib, &media, filteredMeta, canonical, codeType, mode)
		if err != nil {
			return err
		}
		workIDOut = work.ID

		// Upsert JavWorkFile
		wf, err := upsertJavWorkFileTx(tx, work, &media, parse, canonical, codeType, req.ManualBound)
		if err != nil {
			return err
		}

		// 同步多版本与分段映射（StackGroup/StackOrder vs VersionGroup/VersionTag）
		if err := syncWorkStackAndVersionsTx(tx, work.ID, canonical); err != nil {
			return err
		}
		// 重新读取同步后的 Stack/Version 字段
		_ = tx.Select("stack_group", "stack_order", "version_group", "version_tag").First(&media, "id = ?", media.ID).Error

		// 保存 Media 主记录并递增修订号
		now := time.Now()
		media.ScrapeStatus = "scraped"
		media.ScrapeAttempts++
		media.LastScrapeAt = &now
		media.MetadataRevision++
		if err := tx.Save(&media).Error; err != nil {
			return err
		}

		// 事务内同步写入 NC-17 内容分级（确保分级策略生效）
		rating := model.ContentRating{MediaID: media.ID, Level: "NC-17"}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "media_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"level"}),
		}).Create(&rating).Error; err != nil {
			return err
		}

		// 差异更新 Person & MediaPerson（保留其他角色和手工关联）
		actorPersonIDs, err := syncJavPeopleDiffTx(tx, media.ID, filteredMeta, ParseScrapeMode(mode) == ScrapeModeFillMissing)
		if err != nil {
			return err
		}

		// 记录变更日志（用于精确撤销）
		afterSnap := snapshotMedia(&media, wf)
		afterPeople := loadPeopleSnapshot(tx, media.ID)
		beforeJSON, _ := json.Marshal(beforeSnap)
		afterJSON, _ := json.Marshal(afterSnap)
		pBeforeJSON, _ := json.Marshal(beforePeople)
		pAfterJSON, _ := json.Marshal(afterPeople)

		changeLog := &model.JavChangeLog{
			TargetType:       "media",
			TargetID:         media.ID,
			LibraryID:        media.LibraryID,
			WorkID:           work.ID,
			BaseRevision:     media.MetadataRevision - 1,
			NewRevision:      media.MetadataRevision,
			Source:           filteredMeta.Source,
			Action:           "apply",
			OperatorID:       req.AdminID,
			TaskID:           req.TaskID,
			BeforeJSON:       string(beforeJSON),
			AfterJSON:        string(afterJSON),
			PeopleBeforeJSON: string(pBeforeJSON),
			PeopleAfterJSON:  string(pAfterJSON),
		}
		if err := tx.Create(changeLog).Error; err != nil {
			return err
		}

		// 入队异步资源任务（图片下载在事务外执行，防锁表与超时回滚文本）
		queuedAssets := 0
		if req.BrowserBatchCode == "" && lib.AdultOnlineScrape && lib.AllowAdultContent && s.cfg.AdultScraper.Enabled {
			queuedAssets = enqueueJavAssetTasksTx(tx, work, &media, filteredMeta, actorPersonIDs, s.cfg)
		}

		applyResp = JavApplyResponse{
			MediaID:     media.ID,
			WorkID:      work.ID,
			ChangeID:    changeLog.ID,
			NewRevision: media.MetadataRevision,
			Status:      "succeeded",
			AssetQueued: queuedAssets,
		}

		// 写幂等记录
		if key := strings.TrimSpace(req.IdempotencyKey); key != "" {
			respRaw, _ := json.Marshal(applyResp)
			rec := &model.JavIdempotencyRecord{
				Key:          key,
				AdminID:      req.AdminID,
				MediaID:      media.ID,
				ChangeID:     changeLog.ID,
				ResponseJSON: string(respRaw),
			}
			if err := tx.Create(rec).Error; err != nil {
				return err
			}
		}

		return nil
	})
	s.txMu.Unlock()
	if err != nil {
		return nil, err
	}

	// 4. 事务外执行资源补全：
	// - 若无远程图片任务入队（如本地 NFO 导入），先尝试从视频同目录只读导入本地海报/背景图/剧照
	// - 若有远程图片任务入队，按 SyncAssets 同步或后台下载（图片失败不影响已落库文本）
	if req.BrowserBatchCode == "" && s.assets != nil && workIDOut != "" {
		if applyResp.AssetQueued == 0 {
			var targetMedia model.Media
			if s.db.WithContext(ctx).Select("id, file_path").First(&targetMedia, "id = ?", req.MediaID).Error == nil && targetMedia.FilePath != "" {
				_, _ = s.assets.ImportLocalSiblingAssets(ctx, workIDOut, 0, targetMedia.FilePath)
			}
		} else if req.SyncAssets {
			if assetErr := s.assets.ProcessPendingAssetsForWork(ctx, workIDOut); assetErr != nil {
				applyResp.Status = "partial"
				_ = s.db.WithContext(ctx).Model(&model.JavWorkFile{}).
					Where("media_id = ?", req.MediaID).
					Updates(map[string]any{
						"scrape_status": "partial",
						"error_code":    JavErrAssetFailed,
						"error_message": assetErr.Error(),
					}).Error
			}
		} else {
			go func(wID, mID string) {
				bgCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
				defer cancel()
				if assetErr := s.assets.ProcessPendingAssetsForWork(bgCtx, wID); assetErr != nil {
					_ = s.db.Model(&model.JavWorkFile{}).
						Where("media_id = ?", mID).
						Updates(map[string]any{
							"scrape_status": "partial",
							"error_code":    JavErrAssetFailed,
							"error_message": assetErr.Error(),
						}).Error
				}
			}(workIDOut, req.MediaID)
		}
	}

	return &applyResp, nil
}

// Undo 精确撤销指定变更记录（存在后续编辑时返回 ErrJavRevisionConflict 409）
func (s *JavCommitService) Undo(ctx context.Context, req JavUndoRequest) (*JavApplyResponse, error) {
	s.txMu.Lock()
	defer s.txMu.Unlock()
	var resp JavApplyResponse
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var logEntry model.JavChangeLog
		if err := tx.First(&logEntry, "id = ?", req.ChangeID).Error; err != nil {
			return ErrJavInvalidTarget
		}
		if logEntry.Reverted {
			return ErrJavAlreadyReverted
		}
		var media model.Media
		if err := tx.First(&media, "id = ?", logEntry.TargetID).Error; err != nil {
			return ErrJavInvalidTarget
		}
		if media.LibraryID != logEntry.LibraryID || requireJavLibrary(tx, media.LibraryID) != nil {
			return ErrJavInvalidTarget
		}
		if !req.Force && logEntry.NewRevision > 0 && media.MetadataRevision != logEntry.NewRevision {
			return ErrJavRevisionConflict
		}

		var before mediaSnapshot
		if err := json.Unmarshal([]byte(logEntry.BeforeJSON), &before); err != nil {
			return fmt.Errorf("解析变更前快照失败: %w", err)
		}

		// 恢复 Media 字段
		media.Title = before.Title
		media.OrigTitle = before.OrigTitle
		media.Num = before.Num
		media.Overview = before.Overview
		media.OriginalPlot = before.OriginalPlot
		media.Studio = before.Studio
		media.Maker = before.Maker
		media.Label = before.Label
		media.Publisher = before.Publisher
		media.ReleaseDate = before.ReleaseDate
		media.Premiered = before.Premiered
		media.Year = before.Year
		media.Runtime = before.Runtime
		media.Rating = before.Rating
		media.Genres = before.Genres
		media.Tags = before.Tags
		media.PosterPath = before.PosterPath
		media.BackdropPath = before.BackdropPath
		media.TrailerURL = before.TrailerURL
		media.Website = before.Website
		media.MPAA = before.MPAA
		media.StackGroup = before.StackGroup
		media.StackOrder = before.StackOrder
		media.VersionGroup = before.VersionGroup
		media.VersionTag = before.VersionTag
		media.ScrapeStatus = before.ScrapeStatus
		media.MetadataRevision++
		if err := tx.Save(&media).Error; err != nil {
			return err
		}

		// 恢复 JavWorkFile 绑定状态
		var wf model.JavWorkFile
		if err := tx.Where("media_id = ?", media.ID).First(&wf).Error; err == nil {
			wf.WorkID = before.WorkID
			wf.CanonicalCode = before.Canonical
			wf.ManualBound = before.ManualBound
			wf.Ignored = before.Ignored
			wf.Revision++
			if err := tx.Save(&wf).Error; err != nil {
				return err
			}
		}

		// 精确恢复人物关联
		var prevPeople []personRelSnapshot
		if logEntry.PeopleBeforeJSON != "" && json.Unmarshal([]byte(logEntry.PeopleBeforeJSON), &prevPeople) == nil {
			if err := tx.Where("media_id = ?", media.ID).Delete(&model.MediaPerson{}).Error; err != nil {
				return err
			}
			for _, p := range prevPeople {
				mp := &model.MediaPerson{
					MediaID:   media.ID,
					PersonID:  p.PersonID,
					Role:      p.Role,
					Character: p.Character,
					SortOrder: p.SortOrder,
				}
				if err := tx.Create(mp).Error; err != nil {
					return err
				}
			}
		}

		now := time.Now()
		if err := tx.Model(&logEntry).Updates(map[string]any{
			"reverted":    true,
			"reverted_at": &now,
		}).Error; err != nil {
			return err
		}

		resp = JavApplyResponse{
			MediaID:     media.ID,
			WorkID:      before.WorkID,
			ChangeID:    logEntry.ID,
			NewRevision: media.MetadataRevision,
			Status:      "reverted",
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &resp, nil
}

// RebindMedia 手工改号 / 拆分分段 / 解除绑定 / 标为忽略（支持预览影响范围和撤销）
func (s *JavCommitService) RebindMedia(ctx context.Context, req JavRebindRequest) (*JavRebindResponse, error) {
	var target model.Media
	if err := s.db.WithContext(ctx).First(&target, "id = ?", req.MediaID).Error; err != nil {
		return nil, ErrJavInvalidTarget
	}
	if err := requireJavLibrary(s.db.WithContext(ctx), target.LibraryID); err != nil {
		return nil, err
	}
	var existingWF model.JavWorkFile
	_ = s.db.WithContext(ctx).Where("media_id = ?", target.ID).First(&existingWF).Error

	affectedIDs := []string{target.ID}
	if req.Scope == "group" && existingWF.WorkID != "" {
		var groupIDs []string
		_ = s.db.WithContext(ctx).Model(&model.JavWorkFile{}).
			Where("work_id = ?", existingWF.WorkID).
			Pluck("media_id", &groupIDs).Error
		if len(groupIDs) > 0 {
			affectedIDs = groupIDs
		}
	}

	normCode := NormalizeJavCode(req.Code)
	if req.PreviewOnly {
		return &JavRebindResponse{
			AffectedMediaIDs: affectedIDs,
			AffectedCount:    len(affectedIDs),
			WorkID:           existingWF.WorkID,
			CanonicalCode:    normCode,
			PreviewOnly:      true,
		}, nil
	}

	var outWorkID, outChangeID string
	s.txMu.Lock()
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireJavLibrary(tx, target.LibraryID); err != nil {
			return err
		}
		for _, mid := range affectedIDs {
			var m model.Media
			if err := tx.First(&m, "id = ? AND library_id = ?", mid, target.LibraryID).Error; err != nil {
				return ErrJavInvalidTarget
			}
			var wf model.JavWorkFile
			err := tx.Where("media_id = ?", m.ID).First(&wf).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				wf = model.JavWorkFile{LibraryID: m.LibraryID, MediaID: m.ID}
			}
			beforeSnap := snapshotMedia(&m, &wf)
			beforePeople := loadPeopleSnapshot(tx, m.ID)

			if req.Unbind {
				wf.WorkID = ""
				wf.CanonicalCode = ""
				wf.ManualBound = false
				wf.ParseStatus = "needs_review"
				wf.ScrapeStatus = "pending"
				m.Num = ""
				m.StackGroup = ""
				m.StackOrder = 0
				m.VersionGroup = ""
			} else if req.Ignored != nil && *req.Ignored {
				wf.Ignored = true
				wf.ParseStatus = "ignored"
				wf.ScrapeStatus = "skipped"
			} else {
				if req.Ignored != nil {
					wf.Ignored = false
				}
				if req.SplitPart {
					wf.PartIndex = 0
					wf.PartLabel = ""
					m.StackGroup = ""
					m.StackOrder = 0
				}
				if req.PartIndex != nil {
					wf.PartIndex = *req.PartIndex
					if *req.PartIndex > 0 {
						wf.PartLabel = fmt.Sprintf("CD%d", *req.PartIndex)
					} else {
						wf.PartLabel = ""
					}
				}
				if req.VersionTag != nil {
					wf.VersionTag = strings.TrimSpace(*req.VersionTag)
					m.VersionTag = wf.VersionTag
				}
				if normCode != "" {
					codeType := "standard"
					if parsed := ParseCodeDetailed(normCode, JavParseOptions{}); parsed.CodeType != "" {
						codeType = parsed.CodeType
					}
					var work model.JavWork
					wErr := tx.Where("library_id = ? AND code_type = ? AND canonical_code = ?", m.LibraryID, codeType, normCode).First(&work).Error
					if errors.Is(wErr, gorm.ErrRecordNotFound) {
						work = model.JavWork{
							LibraryID:     m.LibraryID,
							CodeType:      codeType,
							CanonicalCode: normCode,
							RawCode:       req.Code,
							Title:         m.Title,
							ScrapeStatus:  "pending",
						}
						if err := tx.Create(&work).Error; err != nil {
							return err
						}
					} else if wErr != nil {
						return wErr
					}
					wf.WorkID = work.ID
					wf.CanonicalCode = normCode
					wf.CodeType = codeType
					wf.ManualBound = true
					wf.ParseStatus = "recognized"
					m.Num = normCode
					outWorkID = work.ID
				}
			}

			wf.Revision++
			if wf.ID == "" {
				if err := tx.Create(&wf).Error; err != nil {
					return err
				}
			} else if err := tx.Save(&wf).Error; err != nil {
				return err
			}

			m.MetadataRevision++
			if err := tx.Save(&m).Error; err != nil {
				return err
			}

			if wf.WorkID != "" {
				_ = syncWorkStackAndVersionsTx(tx, wf.WorkID, wf.CanonicalCode)
			}

			afterSnap := snapshotMedia(&m, &wf)
			bJSON, _ := json.Marshal(beforeSnap)
			aJSON, _ := json.Marshal(afterSnap)
			pJSON, _ := json.Marshal(beforePeople)
			cl := &model.JavChangeLog{
				TargetType:       "media",
				TargetID:         m.ID,
				LibraryID:        m.LibraryID,
				WorkID:           wf.WorkID,
				BaseRevision:     m.MetadataRevision - 1,
				NewRevision:      m.MetadataRevision,
				Action:           "rebind",
				OperatorID:       req.AdminID,
				BeforeJSON:       string(bJSON),
				AfterJSON:        string(aJSON),
				PeopleBeforeJSON: string(pJSON),
				PeopleAfterJSON:  string(pJSON),
			}
			if err := tx.Create(cl).Error; err != nil {
				return err
			}
			if m.ID == target.ID {
				outChangeID = cl.ID
			}
		}
		return nil
	})
	s.txMu.Unlock()
	if err != nil {
		return nil, err
	}

	return &JavRebindResponse{
		AffectedMediaIDs: affectedIDs,
		AffectedCount:    len(affectedIDs),
		WorkID:           outWorkID,
		ChangeID:         outChangeID,
		CanonicalCode:    normCode,
		PreviewOnly:      false,
	}, nil
}

// SetPrimaryVersion 指定同一作品下的主版本文件
func (s *JavCommitService) SetPrimaryVersion(ctx context.Context, workID, mediaID string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.JavWorkFile{}).Where("work_id = ?", workID).Update("is_primary", false).Error; err != nil {
			return err
		}
		res := tx.Model(&model.JavWorkFile{}).Where("work_id = ? AND media_id = ?", workID, mediaID).Update("is_primary", true)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrJavInvalidTarget
		}
		return nil
	})
}

// DryParseDirectory 仅本地解析目录下前 limit 个视频文件（用于新建媒体库「先试识别 20 个」，零联网零写入）
type DryParseEntry struct {
	FilePath string          `json:"file_path"`
	FileName string          `json:"file_name"`
	Parse    *JavParseResult `json:"parse"`
}

func (s *JavCommitService) DryParseDirectory(paths []string, limit int) ([]DryParseEntry, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	videoExts := map[string]bool{
		".mp4": true, ".mkv": true, ".avi": true, ".mov": true,
		".wmv": true, ".flv": true, ".webm": true, ".ts": true,
		".m4v": true, ".rmvb": true, ".iso": true,
	}
	// 先按目录统计视频数量，确保共享目录规则一致
	dirCounts := map[string]int{}
	var collected []string
	for _, root := range paths {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(d.Name()))
			if !videoExts[ext] {
				return nil
			}
			dirCounts[filepath.Dir(p)]++
			if len(collected) < limit {
				collected = append(collected, p)
			}
			if len(collected) >= limit*4 {
				return filepath.SkipAll
			}
			return nil
		})
	}

	entries := make([]DryParseEntry, 0, len(collected))
	for _, p := range collected {
		nfoCode := s.readExactSameNameNFOCode(p)
		res := ParseCodeDetailed(p, JavParseOptions{
			NFOCode:           nfoCode,
			SiblingVideoCount: dirCounts[filepath.Dir(p)],
		})
		entries = append(entries, DryParseEntry{
			FilePath: p,
			FileName: filepath.Base(p),
			Parse:    res,
		})
	}
	return entries, nil
}

// ==================== 存量老库迁移预览与回填 ====================

type JavMigrationPreview struct {
	LibraryID   string `json:"library_id"`
	TotalMedia  int    `json:"total_media"`
	Linkable    int    `json:"linkable"`
	NeedsReview int    `json:"needs_review"`
	Skipped     int    `json:"skipped"`
	AlreadyDone int    `json:"already_done"`
}

// PreviewLegacyMigration 只读预览老库中可回填为 JavWork/JavWorkFile 的统计
func (s *JavCommitService) PreviewLegacyMigration(ctx context.Context, libraryID string) (*JavMigrationPreview, error) {
	if err := requireJavLibrary(s.db.WithContext(ctx), libraryID); err != nil {
		return nil, err
	}
	var list []model.Media
	if err := s.db.WithContext(ctx).Where("library_id = ?", libraryID).Find(&list).Error; err != nil {
		return nil, err
	}
	out := &JavMigrationPreview{LibraryID: libraryID, TotalMedia: len(list)}
	for i := range list {
		m := &list[i]
		var existing model.JavWorkFile
		if err := s.db.WithContext(ctx).Where("media_id = ?", m.ID).First(&existing).Error; err == nil && existing.WorkID != "" {
			out.AlreadyDone++
			continue
		}
		parsed := s.ResolveParseForMedia(ctx, m, m.Num)
		switch {
		case parsed.AutoBindable && parsed.CanonicalCode != "":
			out.Linkable++
		case parsed.Status == "needs_review":
			out.NeedsReview++
		default:
			out.Skipped++
		}
	}
	return out, nil
}

// ExecuteLegacyMigration 幂等分批把老库中已有 Media 回填到 JavWork/JavWorkFile（支持可重复执行与中断恢复）
func (s *JavCommitService) ExecuteLegacyMigration(ctx context.Context, libraryID string) (*JavMigrationPreview, error) {
	if err := requireJavLibrary(s.db.WithContext(ctx), libraryID); err != nil {
		return nil, err
	}
	var list []model.Media
	if err := s.db.WithContext(ctx).Where("library_id = ?", libraryID).Find(&list).Error; err != nil {
		return nil, err
	}
	res := &JavMigrationPreview{LibraryID: libraryID, TotalMedia: len(list)}
	for i := range list {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		m := &list[i]
		var existing model.JavWorkFile
		if err := s.db.WithContext(ctx).Where("media_id = ?", m.ID).First(&existing).Error; err == nil && existing.WorkID != "" {
			res.AlreadyDone++
			continue
		}
		parsed := s.ResolveParseForMedia(ctx, m, m.Num)
		if !parsed.AutoBindable || parsed.CanonicalCode == "" {
			if parsed.Status == "needs_review" {
				res.NeedsReview++
			} else {
				res.Skipped++
			}
			_ = s.EnsureWorkFileRecord(ctx, m, parsed)
			continue
		}
		// 仅使用库内已有元数据建立作品投影，绝不联网，并同步 NC-17
		meta := &AdultMetadata{
			Code:          parsed.CanonicalCode,
			Title:         m.Title,
			OriginalTitle: m.OrigTitle,
			Plot:          m.Overview,
			OriginalPlot:  m.OriginalPlot,
			Studio:        m.Studio,
			Label:         m.Label,
			ReleaseDate:   m.ReleaseDate,
			Duration:      m.Runtime,
			Rating:        m.Rating,
			RatingScale:   10,
			Source:        "legacy_migration",
		}
		err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var lib model.Library
			if err := tx.First(&lib, "id = ?", libraryID).Error; err != nil || !lib.IsJavLibrary() {
				return ErrJavInvalidTarget
			}
			work, err := upsertJavWorkTx(tx, &lib, m, meta, parsed.CanonicalCode, parsed.CodeType, "fill-missing")
			if err != nil {
				return err
			}
			if _, err := upsertJavWorkFileTx(tx, work, m, parsed, parsed.CanonicalCode, parsed.CodeType, false); err != nil {
				return err
			}
			return syncWorkStackAndVersionsTx(tx, work.ID, parsed.CanonicalCode)
		})
		if err == nil {
			res.Linkable++
		}
	}
	return res, nil
}

// EnsureWorkFileRecord 在扫描或入库时同步记录文件解析状态（无番号或待确认也落表供管理页筛选）
func (s *JavCommitService) EnsureWorkFileRecord(ctx context.Context, media *model.Media, parsed *JavParseResult) error {
	if media == nil || parsed == nil {
		return nil
	}
	candJSON, _ := json.Marshal(parsed.Candidates)
	evidJSON, _ := json.Marshal(map[string]any{
		"source":     parsed.Source,
		"raw":        parsed.RawSegment,
		"part":       parsed.PartLabel,
		"version":    parsed.VersionTag,
		"has_sub":    parsed.HasChnSub,
		"uncensored": parsed.IsUncensored,
	})
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var wf model.JavWorkFile
		err := tx.Where("media_id = ?", media.ID).First(&wf).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			wf = model.JavWorkFile{
				LibraryID: media.LibraryID,
				MediaID:   media.ID,
			}
		} else if err != nil {
			return err
		}
		// 人工绑定或忽略优先于再次扫描！
		if wf.ManualBound || wf.Ignored {
			return nil
		}
		wf.ParseStatus = parsed.Status
		wf.CanonicalCode = parsed.CanonicalCode
		wf.CodeType = parsed.CodeType
		wf.RawCode = parsed.RawSegment
		wf.PartIndex = parsed.PartIndex
		wf.PartLabel = parsed.PartLabel
		wf.VersionTag = parsed.VersionTag
		wf.HasChnSub = parsed.HasChnSub
		wf.IsUncensored = parsed.IsUncensored
		wf.CandidateCodesJSON = string(candJSON)
		wf.EvidenceJSON = string(evidJSON)
		wf.ParseReason = parsed.Reason
		if parsed.Status == "needs_review" {
			wf.ScrapeStatus = "needs_review"
			wf.ErrorCode = ""
			wf.ErrorMessage = parsed.Reason
		} else if parsed.Status == "unrecognized" {
			wf.ScrapeStatus = "failed"
			wf.ErrorCode = JavErrUnrecognized
			wf.ErrorMessage = "未识别到可靠番号"
		} else if wf.ScrapeStatus == "" {
			wf.ScrapeStatus = "pending"
		}
		if wf.ID == "" {
			return tx.Create(&wf).Error
		}
		return tx.Save(&wf).Error
	})
}

// ==================== 内部事务辅助函数 ====================

func buildFieldWhitelist(fields []string) map[string]bool {
	if len(fields) == 0 {
		return nil
	}
	m := make(map[string]bool, len(fields))
	for _, f := range fields {
		f = strings.ToLower(strings.TrimSpace(f))
		if f != "" {
			m[f] = true
		}
	}
	return m
}

func filterAdultMetadataFields(src *AdultMetadata, allow map[string]bool) *AdultMetadata {
	cp := cloneAdultMetadata(src)
	if len(allow) == 0 {
		return cp
	}
	if !allow["title"] {
		cp.Title = ""
	}
	if !allow["orig_title"] && !allow["original_title"] {
		cp.OriginalTitle = ""
	}
	if !allow["overview"] && !allow["plot"] {
		cp.Plot = ""
		cp.OriginalPlot = ""
	}
	if !allow["poster"] && !allow["cover"] {
		cp.Cover = ""
	}
	if !allow["backdrop"] && !allow["thumb"] {
		cp.Thumb = ""
	}
	if !allow["studio"] && !allow["maker"] {
		cp.Studio = ""
	}
	if !allow["label"] && !allow["publisher"] {
		cp.Label = ""
	}
	if !allow["series"] {
		cp.Series = ""
	}
	if !allow["director"] {
		cp.Director = ""
	}
	if !allow["release_date"] && !allow["year"] {
		cp.ReleaseDate = ""
	}
	if !allow["duration"] && !allow["runtime"] {
		cp.Duration = 0
	}
	if !allow["rating"] {
		cp.Rating = 0
	}
	if !allow["genres"] && !allow["tags"] {
		cp.Genres = nil
	}
	if !allow["actresses"] && !allow["actors"] {
		cp.Actresses = nil
		cp.ActorPhotos = nil
	}
	if !allow["extra_fanart"] {
		cp.ExtraFanart = nil
	}
	if !allow["trailer"] {
		cp.Trailer = ""
	}
	return cp
}

func snapshotMedia(m *model.Media, wf *model.JavWorkFile) mediaSnapshot {
	snap := mediaSnapshot{
		Title:        m.Title,
		OrigTitle:    m.OrigTitle,
		Num:          m.Num,
		Overview:     m.Overview,
		OriginalPlot: m.OriginalPlot,
		Studio:       m.Studio,
		Maker:        m.Maker,
		Label:        m.Label,
		Publisher:    m.Publisher,
		ReleaseDate:  m.ReleaseDate,
		Premiered:    m.Premiered,
		Year:         m.Year,
		Runtime:      m.Runtime,
		Rating:       m.Rating,
		Genres:       m.Genres,
		Tags:         m.Tags,
		PosterPath:   m.PosterPath,
		BackdropPath: m.BackdropPath,
		TrailerURL:   m.TrailerURL,
		Website:      m.Website,
		MPAA:         m.MPAA,
		StackGroup:   m.StackGroup,
		StackOrder:   m.StackOrder,
		VersionGroup: m.VersionGroup,
		VersionTag:   m.VersionTag,
		ScrapeStatus: m.ScrapeStatus,
	}
	if wf != nil {
		snap.WorkID = wf.WorkID
		snap.Canonical = wf.CanonicalCode
		snap.ManualBound = wf.ManualBound
		snap.Ignored = wf.Ignored
	}
	return snap
}

func loadPeopleSnapshot(tx *gorm.DB, mediaID string) []personRelSnapshot {
	var rows []model.MediaPerson
	_ = tx.Where("media_id = ?", mediaID).Order("sort_order ASC, id ASC").Find(&rows).Error
	out := make([]personRelSnapshot, 0, len(rows))
	for _, r := range rows {
		out = append(out, personRelSnapshot{
			PersonID:  r.PersonID,
			Role:      r.Role,
			Character: r.Character,
			SortOrder: r.SortOrder,
		})
	}
	return out
}

func upsertJavWorkTx(tx *gorm.DB, lib *model.Library, media *model.Media, meta *AdultMetadata, canonical, codeType, mode string) (*model.JavWork, error) {
	if codeType == "" {
		codeType = "standard"
	}
	var work model.JavWork
	err := tx.Where("library_id = ? AND code_type = ? AND canonical_code = ?", lib.ID, codeType, canonical).First(&work).Error
	isNew := errors.Is(err, gorm.ErrRecordNotFound)
	if err != nil && !isNew {
		return nil, err
	}
	fillMissing := ParseScrapeMode(mode) == ScrapeModeFillMissing
	if isNew {
		work = model.JavWork{
			LibraryID:     lib.ID,
			CodeType:      codeType,
			CanonicalCode: canonical,
			RawCode:       meta.ActualCode,
			CoverMode:     "poster",
			CropOffsetX:   1.0,
		}
	}
	setStr := func(dst *string, val string) {
		if strings.TrimSpace(val) != "" && (*dst == "" || !fillMissing) {
			*dst = strings.TrimSpace(val)
		}
	}
	setStr(&work.Title, meta.Title)
	if work.Title == "" {
		work.Title = media.Title
	}
	setStr(&work.OrigTitle, meta.OriginalTitle)
	setStr(&work.Overview, meta.Plot)
	setStr(&work.OriginalPlot, meta.OriginalPlot)
	setStr(&work.Studio, meta.Studio)
	setStr(&work.Maker, meta.Studio)
	setStr(&work.Label, meta.Label)
	setStr(&work.Publisher, meta.Label)
	setStr(&work.SeriesName, meta.Series)
	setStr(&work.ReleaseDate, meta.ReleaseDate)
	setStr(&work.TrailerURL, meta.Trailer)
	setStr(&work.Website, meta.SourceURL)
	effectiveRes := media.Resolution
	if !model.IsResolution4K(effectiveRes) && !isNew {
		var otherRes []string
		_ = tx.Table("jav_work_files wf").
			Select("m.resolution").
			Joins("JOIN media m ON m.id = wf.media_id").
			Where("wf.work_id = ? AND m.id <> ?", work.ID, media.ID).
			Pluck("m.resolution", &otherRes).Error
		for _, res := range otherRes {
			if model.IsResolution4K(res) {
				effectiveRes = res
				break
			}
		}
	}
	if filteredGenres := model.FilterGenresByResolution(meta.Genres, effectiveRes); len(filteredGenres) > 0 && (work.Genres == "" || !fillMissing) {
		work.Genres = strings.Join(filteredGenres, ",")
	}
	if meta.Duration > 0 && (work.Duration == 0 || !fillMissing) {
		work.Duration = meta.Duration
	}
	if meta.ReleaseDate != "" && len(meta.ReleaseDate) >= 4 && (work.Year == 0 || !fillMissing) {
		fmt.Sscanf(meta.ReleaseDate[:4], "%d", &work.Year)
	}
	if meta.Rating > 0 && (work.Rating == 0 || !fillMissing) {
		work.Rating = normalizeAdultRating(meta.Rating, meta.RatingScale, meta.Source)
		work.RatingScale = 10
	}
	if meta.Source != "" {
		work.PrimarySource = meta.Source
	}
	if len(meta.FieldSources) > 0 {
		mergedSrc := map[string]string{}
		if work.SourcesJSON != "" {
			_ = json.Unmarshal([]byte(work.SourcesJSON), &mergedSrc)
		}
		for k, v := range meta.FieldSources {
			if v != "" {
				mergedSrc[k] = v
			}
		}
		if raw, err := json.Marshal(mergedSrc); err == nil {
			work.SourcesJSON = string(raw)
		}
	}
	work.ScrapeStatus = "scraped"
	work.NeedsReview = false
	work.ReviewReason = ""
	work.Revision++

	if isNew {
		if err := tx.Create(&work).Error; err != nil {
			return nil, err
		}
	} else if err := tx.Save(&work).Error; err != nil {
		return nil, err
	}
	return &work, nil
}

func upsertJavWorkFileTx(tx *gorm.DB, work *model.JavWork, media *model.Media, parsed *JavParseResult, canonical, codeType string, manualBound bool) (*model.JavWorkFile, error) {
	var wf model.JavWorkFile
	err := tx.Where("media_id = ?", media.ID).First(&wf).Error
	isNew := errors.Is(err, gorm.ErrRecordNotFound)
	if err != nil && !isNew {
		return nil, err
	}
	if isNew {
		wf = model.JavWorkFile{
			LibraryID: media.LibraryID,
			MediaID:   media.ID,
		}
	}
	wf.WorkID = work.ID
	wf.CanonicalCode = canonical
	wf.CodeType = codeType
	if parsed != nil {
		if wf.PartIndex == 0 {
			wf.PartIndex = parsed.PartIndex
			wf.PartLabel = parsed.PartLabel
		}
		if wf.VersionTag == "" {
			wf.VersionTag = parsed.VersionTag
		}
		wf.HasChnSub = wf.HasChnSub || parsed.HasChnSub
		wf.IsUncensored = wf.IsUncensored || parsed.IsUncensored
		wf.RawCode = parsed.RawSegment
		wf.ParseReason = parsed.Reason
	}
	if manualBound {
		wf.ManualBound = true
	}
	wf.ParseStatus = "recognized"
	wf.ScrapeStatus = "succeeded"
	wf.ErrorCode = ""
	wf.ErrorMessage = ""
	wf.Revision++

	// 如果该作品尚无主版本，自动把首个文件标为主版本
	var primaryCount int64
	_ = tx.Model(&model.JavWorkFile{}).Where("work_id = ? AND is_primary = ?", work.ID, true).Count(&primaryCount).Error
	if primaryCount == 0 {
		wf.IsPrimary = true
	}

	if isNew {
		if err := tx.Create(&wf).Error; err != nil {
			return nil, err
		}
	} else if err := tx.Save(&wf).Error; err != nil {
		return nil, err
	}
	return &wf, nil
}

// syncWorkStackAndVersionsTx 同步同一作品下的分段（StackGroup/StackOrder）与多版本（VersionGroup/VersionTag），
// 严格区分 CD1/CD2 分段与 2160p/1080p 不同版本，绝不将不同版本误连接为上下集！
func syncWorkStackAndVersionsTx(tx *gorm.DB, workID, canonical string) error {
	var files []model.JavWorkFile
	if err := tx.Where("work_id = ?", workID).Order("part_index ASC, created_at ASC").Find(&files).Error; err != nil {
		return err
	}
	if len(files) == 0 {
		return nil
	}
	partFiles := []model.JavWorkFile{}
	versionFiles := []model.JavWorkFile{}
	for _, f := range files {
		if f.PartIndex > 0 {
			partFiles = append(partFiles, f)
		} else {
			versionFiles = append(versionFiles, f)
		}
	}

	if len(partFiles) > 1 {
		sort.Slice(partFiles, func(i, j int) bool { return partFiles[i].PartIndex < partFiles[j].PartIndex })
		stackGroup := "jav-stack:" + workID
		for _, pf := range partFiles {
			if err := tx.Model(&model.Media{}).Where("id = ?", pf.MediaID).Updates(map[string]any{
				"stack_group":   stackGroup,
				"stack_order":   pf.PartIndex,
				"version_group": "",
				"version_tag":   pf.VersionTag,
			}).Error; err != nil {
				return err
			}
		}
	} else if len(partFiles) == 1 {
		if err := tx.Model(&model.Media{}).Where("id = ?", partFiles[0].MediaID).Updates(map[string]any{
			"stack_group": "",
			"stack_order": partFiles[0].PartIndex,
		}).Error; err != nil {
			return err
		}
	}

	if len(versionFiles) > 1 {
		verGroup := "jav-ver:" + workID
		for _, vf := range versionFiles {
			tag := vf.VersionTag
			if tag == "" {
				if vf.HasChnSub {
					tag = "中字"
				} else {
					tag = canonical
				}
			}
			if err := tx.Model(&model.Media{}).Where("id = ?", vf.MediaID).Updates(map[string]any{
				"stack_group":   "",
				"stack_order":   0,
				"version_group": verGroup,
				"version_tag":   tag,
			}).Error; err != nil {
				return err
			}
		}
	} else if len(versionFiles) == 1 {
		vf := versionFiles[0]
		if err := tx.Model(&model.Media{}).Where("id = ?", vf.MediaID).Updates(map[string]any{
			"stack_group":   "",
			"stack_order":   0,
			"version_group": "",
			"version_tag":   vf.VersionTag,
		}).Error; err != nil {
			return err
		}
	}
	return nil
}

// syncJavPeopleDiffTx 差异更新 actor/director，绝不清除该媒体的其他角色（如 writer）或手工人物！
func syncJavPeopleDiffTx(tx *gorm.DB, mediaID string, meta *AdultMetadata, fillMissing bool) (map[string]string, error) {
	actorPersonIDs := map[string]string{}
	var existing []model.MediaPerson
	if err := tx.Where("media_id = ?", mediaID).Find(&existing).Error; err != nil {
		return nil, err
	}
	existingByRole := map[string]map[string]bool{
		"actor":    {},
		"director": {},
	}
	for _, mp := range existing {
		if existingByRole[mp.Role] != nil {
			existingByRole[mp.Role][mp.PersonID] = true
		}
	}

	findOrCreatePerson := func(name string) (*model.Person, error) {
		name = strings.TrimSpace(name)
		var p model.Person
		err := tx.Where("name = ? OR orig_name = ?", name, name).First(&p).Error
		if err == nil {
			return &p, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		p = model.Person{Name: name}
		if err := tx.Create(&p).Error; err != nil {
			return nil, err
		}
		return &p, nil
	}

	// A previous NFO import may already have supplied the cast. Keep these
	// associations but still allow an exact name match to fill a missing photo.
	if fillMissing && len(existingByRole["actor"]) > 0 && len(meta.ActorPhotos) > 0 {
		var cast []model.Person
		if err := tx.Table("people p").Select("p.id, p.name, p.orig_name").
			Joins("JOIN media_people mp ON mp.person_id = p.id").
			Where("mp.media_id = ? AND mp.role = 'actor'", mediaID).Scan(&cast).Error; err != nil {
			return nil, err
		}
		for _, actor := range cast {
			for _, key := range []string{actor.Name, actor.OrigName} {
				key = strings.TrimSpace(key)
				if key == "" {
					continue
				}
				if id, exists := actorPersonIDs[key]; exists && id != actor.ID {
					actorPersonIDs[key] = "" // ambiguous names are not a reliable match
				} else {
					actorPersonIDs[key] = actor.ID
				}
			}
		}
	}

	if len(meta.Actresses) > 0 && (!fillMissing || len(existingByRole["actor"]) == 0) {
		for idx, name := range meta.Actresses {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			p, err := findOrCreatePerson(name)
			if err != nil {
				return nil, err
			}
			upsertOfflineIdolProfileTx(tx, p.ID, p.Name, p.OrigName)
			actorPersonIDs[name] = p.ID
			if !existingByRole["actor"][p.ID] {
				mp := &model.MediaPerson{
					MediaID:   mediaID,
					PersonID:  p.ID,
					Role:      "actor",
					SortOrder: idx,
				}
				if err := tx.Create(mp).Error; err != nil {
					return nil, err
				}
				existingByRole["actor"][p.ID] = true
			}
		}
	}

	if dirName := strings.TrimSpace(meta.Director); dirName != "" && (!fillMissing || len(existingByRole["director"]) == 0) {
		p, err := findOrCreatePerson(dirName)
		if err != nil {
			return nil, err
		}
		if !existingByRole["director"][p.ID] {
			mp := &model.MediaPerson{
				MediaID:   mediaID,
				PersonID:  p.ID,
				Role:      "director",
				SortOrder: 0,
			}
			if err := tx.Create(mp).Error; err != nil {
				return nil, err
			}
		}
	}
	return actorPersonIDs, nil
}

func enqueueJavAssetTasksTx(tx *gorm.DB, work *model.JavWork, media *model.Media, meta *AdultMetadata, actorIDs map[string]string, cfg *config.Config) int {
	queued := 0
	locked := ParseLockedFields(media.LockedFields)

	if meta.Cover != "" && !locked["poster"] {
		t := &model.JavAssetTask{
			WorkID:       work.ID,
			MediaID:      media.ID,
			LibraryID:    media.LibraryID,
			AssetType:    "cover",
			SourceURL:    meta.Cover,
			WorkRevision: work.Revision,
			Status:       "queued",
		}
		if tx.Create(t).Error == nil {
			queued++
		}
	} else if work.CoverPath == "" && media.PosterPath == "" && !locked["poster"] && media.FilePath != "" {
		// 无封面时入队 FFmpeg 按需截帧兜底
		t := &model.JavAssetTask{
			WorkID:       work.ID,
			MediaID:      media.ID,
			LibraryID:    media.LibraryID,
			AssetType:    "ffmpeg_thumb",
			WorkRevision: work.Revision,
			Status:       "queued",
		}
		if tx.Create(t).Error == nil {
			queued++
		}
	}

	if meta.Thumb != "" && !locked["backdrop"] {
		t := &model.JavAssetTask{
			WorkID:       work.ID,
			MediaID:      media.ID,
			LibraryID:    media.LibraryID,
			AssetType:    "backdrop",
			SourceURL:    meta.Thumb,
			WorkRevision: work.Revision,
			Status:       "queued",
		}
		if tx.Create(t).Error == nil {
			queued++
		}
	}

	if cfg != nil && cfg.AdultScraper.DownloadExtraFanart && len(meta.ExtraFanart) > 0 {
		limit := cfg.AdultScraper.MaxExtraFanart
		if limit <= 0 || limit > 20 {
			limit = 10
		}
		for i, u := range meta.ExtraFanart {
			if i >= limit {
				break
			}
			t := &model.JavAssetTask{
				WorkID:       work.ID,
				MediaID:      media.ID,
				LibraryID:    media.LibraryID,
				AssetType:    "extrafanart",
				SourceURL:    u,
				TargetKey:    fmt.Sprintf("fanart-%02d", i+1),
				WorkRevision: work.Revision,
				Status:       "queued",
			}
			if tx.Create(t).Error == nil {
				queued++
			}
		}
	}

	if len(meta.ActorPhotos) > 0 && len(actorIDs) > 0 {
		// A shared image cannot disambiguate two people in an ensemble.
		owners := map[string]string{}
		for name, photoURL := range meta.ActorPhotos {
			pid := actorIDs[strings.TrimSpace(name)]
			photoURL = strings.TrimSpace(photoURL)
			if owner, seen := owners[photoURL]; seen && owner != pid {
				owners[photoURL] = ""
			} else {
				owners[photoURL] = pid
			}
		}
		for _, artwork := range append([]string{meta.Cover, meta.Thumb}, meta.ExtraFanart...) {
			delete(owners, strings.TrimSpace(artwork))
		}
		for photoURL, pid := range owners {
			if pid == "" || photoURL == "" {
				continue
			}
			t := &model.JavAssetTask{
				WorkID:       work.ID,
				MediaID:      media.ID,
				LibraryID:    media.LibraryID,
				AssetType:    "actor_photo",
				SourceURL:    photoURL,
				PersonID:     pid,
				WorkRevision: work.Revision,
				Status:       "queued",
			}
			if tx.Create(t).Error == nil {
				queued++
			}
		}
	}
	return queued
}

// Unused import safeguard
var _ = repository.NewLibraryCatalog
