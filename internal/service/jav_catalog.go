package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/nowen-video/nowen-video/internal/model"
	"gorm.io/gorm"
)

// javJobToUnifiedTask 把持久化 JavScrapeJob 适配为 TaskCenter 统一视图
func javJobToUnifiedTask(job *model.JavScrapeJob) UnifiedTask {
	done := job.Succeeded + job.Partial + job.NeedsReview + job.Failed + job.Skipped + job.Cancelled
	progress := 0.0
	if job.Total > 0 {
		progress = float64(done) / float64(job.Total) * 100
	} else if job.Status == "completed" {
		progress = 100
	}
	status := TaskStatusQueued
	switch job.Status {
	case "running", "paused":
		status = TaskStatusRunning
	case "completed":
		status = TaskStatusCompleted
	case "failed":
		status = TaskStatusFailed
	case "cancelled":
		status = TaskStatusCancelled
	}
	created := job.CreatedAt
	updated := job.UpdatedAt
	return UnifiedTask{
		ID:          job.ID,
		Kind:        TaskKindJavScrape,
		Status:      status,
		Title:       fmt.Sprintf("番号刮削任务 (%s)", job.Mode),
		Subtitle:    fmt.Sprintf("成功 %d · 部分 %d · 待确认 %d · 失败 %d / 共 %d", job.Succeeded, job.Partial, job.NeedsReview, job.Failed, job.Total),
		Message:     job.ErrorMessage,
		Progress:    progress,
		SourceID:    job.LibraryID,
		CreatedAt:   &created,
		UpdatedAt:   &updated,
		StartedAt:   job.StartedAt,
		CompletedAt: job.FinishedAt,
	}
}

// ==================== M3: 番号作品库查询、组合检索、聚合计数与详情服务 ====================

type JavWorksFilter struct {
	UserID       string
	AllowedLibs  []string // nil 表示管理员无限制；非 nil 表示严格白名单（含空切片=零结果）
	LibraryID    string
	Query        string // 支持有无连字符番号、标题、原名、演员/别名、片商、系列、标签
	Prefix       string // 番号前缀 (SSIS / SNOS 等)
	Actor        string
	Actors       []string // 多演员 AND 联查
	Maker        string
	Studio       string
	Series       string
	Tag          string
	Tags         []string // 刮削标签多选 AND
	UserTags     []string // 用户自定义标签多选 AND
	Year         int
	Censor       string // "" / "censored" / "uncensored"
	SoloOnly     bool
	ActorCount   string // "" / "1" / "2" / "3plus"
	HasChnSub    *bool
	Quality      string // 4k / 2160p / 1080p / 720p
	Unwatched    bool
	MissingCover bool
	NeedsReview  bool
	FavoriteOnly bool
	MinFavRating float64
	Sort         string // created_desc / created_asc / release_desc / release_asc / rating_desc / recent_play / code_asc / code_desc / fav_desc / random
	Page         int
	Size         int
}

type JavUserTagRef struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
}

type JavWorkActorRef struct {
	PersonID    string `json:"person_id"`
	Name        string `json:"name"`
	ChineseName string `json:"chinese_name,omitempty"`
	WorkCount   int64  `json:"work_count,omitempty"`
}

type JavWorkListItem struct {
	ID              string            `json:"id"`
	LibraryID       string            `json:"library_id"`
	CodeType        string            `json:"code_type"`
	CanonicalCode   string            `json:"canonical_code"`
	Title           string            `json:"title"`
	OrigTitle       string            `json:"orig_title"`
	TranslatedTitle string            `json:"translated_title"`
	Maker           string            `json:"maker"`
	Studio          string            `json:"studio"`
	Label           string            `json:"label"`
	SeriesName      string            `json:"series_name"`
	SeriesChinese   string            `json:"series_chinese,omitempty"`
	ReleaseDate     string            `json:"release_date"`
	Year            int               `json:"year"`
	Duration        int               `json:"duration"`
	Rating          float64           `json:"rating"`
	CoverMode       string            `json:"cover_mode"`
	CropOffsetX     float64           `json:"crop_offset_x"`
	HasCover        bool              `json:"has_cover"`
	HasPoster       bool              `json:"has_poster"`
	Genres          string            `json:"genres"`
	UserTags        []JavUserTagRef   `json:"user_tags"`
	ScrapeStatus    string            `json:"scrape_status"`
	NeedsReview     bool              `json:"needs_review"`
	IsUncensored    bool              `json:"is_uncensored"`
	PrimaryMediaID  string            `json:"primary_media_id"`
	FileCount       int               `json:"file_count"`
	VersionCount    int               `json:"version_count"`
	PartCount       int               `json:"part_count"`
	SampleCount     int               `json:"sample_count"`
	HasChnSub       bool              `json:"has_chn_sub"`
	QualityTag      string            `json:"quality_tag"`
	FavoriteRating  float64           `json:"favorite_rating"`
	FavoriteGroup   string            `json:"favorite_group,omitempty"`
	Actresses       []string          `json:"actresses"`
	ActorDetails    []JavWorkActorRef `json:"actor_details,omitempty"`
	WatchPosition   float64           `json:"watch_position"`
	WatchDuration   float64           `json:"watch_duration"`
	WatchCompleted  bool              `json:"watch_completed"`
	CreatedAt       time.Time         `json:"created_at"`
	UpdatedAt       time.Time         `json:"updated_at"`
}

type JavWorkFileDetail struct {
	MediaID          string `json:"media_id"`
	Title            string `json:"title"`
	FilePath         string `json:"file_path"`
	FileSize         int64  `json:"file_size"`
	Duration         int    `json:"duration"`
	Resolution       string `json:"resolution"`
	Width            int    `json:"width"`
	Height           int    `json:"height"`
	VideoCodec       string `json:"video_codec"`
	PartIndex        int    `json:"part_index"`
	PartLabel        string `json:"part_label"`
	VersionTag       string `json:"version_tag"`
	IsPrimary        bool   `json:"is_primary"`
	HasChnSub        bool   `json:"has_chn_sub"`
	IsUncensored     bool   `json:"is_uncensored"`
	ManualBound      bool   `json:"manual_bound"`
	Ignored          bool   `json:"ignored"`
	ParseStatus      string `json:"parse_status"`
	ScrapeStatus     string `json:"scrape_status"`
	ErrorCode        string `json:"error_code"`
	ErrorMessage     string `json:"error_message"`
	MetadataRevision int    `json:"metadata_revision"`
}

type JavWorkPersonDetail struct {
	PersonID   string `json:"person_id"`
	Name       string `json:"name"`
	OrigName   string `json:"orig_name"`
	Role       string `json:"role"`
	ProfileURL string `json:"profile_url"`
	WorkCount  int64  `json:"work_count"`
}

type JavWorkDetail struct {
	Work           model.JavWork         `json:"work"`
	FieldSources   map[string]string     `json:"field_sources"`
	ExtraFanart    []string              `json:"extra_fanart"`
	UserTags       []JavUserTagRef       `json:"user_tags"`
	FavoriteRating float64               `json:"favorite_rating"`
	FavoriteGroup  string                `json:"favorite_group,omitempty"`
	SeriesChinese  string                `json:"series_chinese,omitempty"`
	Files          []JavWorkFileDetail   `json:"files"`
	Parts          []JavWorkFileDetail   `json:"parts"`
	Versions       []JavWorkFileDetail   `json:"versions"`
	People         []JavWorkPersonDetail `json:"people"`
	RecentLogs     []model.JavChangeLog  `json:"recent_logs,omitempty"`
}

type JavFacetBucket struct {
	Value string `json:"value"`
	Count int64  `json:"count"`
}

type JavFacetsResponse struct {
	TotalWorks   int64            `json:"total_works"`
	MissingCover int64            `json:"missing_cover"`
	NeedsReview  int64            `json:"needs_review"`
	WithChnSub   int64            `json:"with_chn_sub"`
	Actors       []JavFacetBucket `json:"actors"`
	Makers       []JavFacetBucket `json:"makers"`
	Series       []JavFacetBucket `json:"series"`
	Years        []JavFacetBucket `json:"years"`
	Tags         []JavFacetBucket `json:"tags"`
}

type JavCatalogService struct {
	db *gorm.DB
}

func NewJavCatalogService(db *gorm.DB) *JavCatalogService {
	SanitizeCorruptedActorProfiles(db)
	BackfillOfflineIdolProfiles(db)
	return &JavCatalogService{db: db}
}

func (s *JavCatalogService) applyLibraryScope(q *gorm.DB, table string, allowed []string, libraryID string) *gorm.DB {
	col := table + ".library_id"
	if allowed != nil {
		if len(allowed) == 0 {
			return q.Where("1 = 0")
		}
		q = q.Where(col+" IN ?", allowed)
	}
	if libraryID != "" {
		q = q.Where(col+" = ?", libraryID)
	}
	return q
}

// ListWorks 作品墙分页检索（先按授权过滤，再组合筛选、排序与分页计数）
func (s *JavCatalogService) ListWorks(ctx context.Context, f JavWorksFilter) ([]JavWorkListItem, int64, error) {
	if f.Page < 1 {
		f.Page = 1
	}
	if f.Size <= 0 || f.Size > 100 {
		f.Size = 30
	}

	q := s.applyLibraryScope(s.db.WithContext(ctx).Model(&model.JavWork{}), "jav_works", f.AllowedLibs, f.LibraryID)
	// 只返回仍有有效关联文件的作品
	q = q.Where("EXISTS (SELECT 1 FROM jav_work_files wf JOIN media m ON m.id = wf.media_id WHERE wf.work_id = jav_works.id AND m.deleted_at IS NULL AND wf.ignored = 0)")

	if f.Query != "" {
		rawQ := strings.TrimSpace(f.Query)
		like := "%" + rawQ + "%"
		noHyphen := "%" + strings.ReplaceAll(strings.ToUpper(rawQ), "-", "") + "%"
		q = q.Where(`(
			UPPER(REPLACE(jav_works.canonical_code, '-', '')) LIKE ?
			OR jav_works.canonical_code LIKE ?
			OR jav_works.title LIKE ?
			OR jav_works.orig_title LIKE ?
			OR jav_works.translated_title LIKE ?
			OR jav_works.maker LIKE ?
			OR jav_works.studio LIKE ?
			OR jav_works.series_name LIKE ?
			OR jav_works.genres LIKE ?
			OR jav_works.tags LIKE ?
			OR EXISTS (
				SELECT 1 FROM jav_work_user_tags wut
				JOIN jav_user_tags ut ON ut.id = wut.tag_id
				WHERE wut.work_id = jav_works.id AND ut.name LIKE ?
			)
			OR EXISTS (
				SELECT 1 FROM jav_series_translations st
				WHERE st.name = jav_works.series_name AND st.chinese_name LIKE ?
			)
			OR EXISTS (
				SELECT 1 FROM jav_work_files wf
				JOIN media_people mp ON mp.media_id = wf.media_id
				JOIN people p ON p.id = mp.person_id
				WHERE wf.work_id = jav_works.id
				AND (p.name LIKE ? OR p.orig_name LIKE ? OR p.aliases LIKE ?)
			)
		)`, noHyphen, like, like, like, like, like, like, like, like, like, like, like, like, like, like)
	}
	if f.Prefix != "" {
		pref := strings.ToUpper(strings.TrimSpace(f.Prefix))
		q = q.Where("(UPPER(jav_works.canonical_code) LIKE ? OR UPPER(jav_works.canonical_code) LIKE ?)", pref+"-%", pref+"_%")
	}
	if f.Actor != "" {
		actorLike := "%" + strings.TrimSpace(f.Actor) + "%"
		q = q.Where(`EXISTS (
			SELECT 1 FROM jav_work_files wf
			JOIN media_people mp ON mp.media_id = wf.media_id
			JOIN people p ON p.id = mp.person_id
			WHERE wf.work_id = jav_works.id AND mp.role = 'actor'
			AND (p.name = ? OR p.id = ? OR p.name LIKE ? OR p.aliases LIKE ?
				OR EXISTS (SELECT 1 FROM jav_actor_profiles ap WHERE ap.person_id = p.id AND (ap.chinese_name LIKE ? OR ap.aliases_json LIKE ?)))
		)`, f.Actor, f.Actor, actorLike, actorLike, actorLike, actorLike)
	}
	for _, act := range f.Actors {
		act = strings.TrimSpace(act)
		if act == "" {
			continue
		}
		actorLike := "%" + act + "%"
		q = q.Where(`EXISTS (
			SELECT 1 FROM jav_work_files wf
			JOIN media_people mp ON mp.media_id = wf.media_id
			JOIN people p ON p.id = mp.person_id
			WHERE wf.work_id = jav_works.id AND mp.role = 'actor'
			AND (p.name = ? OR p.id = ? OR p.name LIKE ? OR p.aliases LIKE ?)
		)`, act, act, actorLike, actorLike)
	}
	if f.Maker != "" {
		q = q.Where("(jav_works.maker = ? OR jav_works.studio = ?)", f.Maker, f.Maker)
	}
	if f.Studio != "" {
		q = q.Where("(jav_works.studio = ? OR jav_works.maker = ?)", f.Studio, f.Studio)
	}
	if f.Series != "" {
		q = q.Where("jav_works.series_name = ?", f.Series)
	}
	if f.Tag != "" {
		like := "%" + strings.TrimSpace(f.Tag) + "%"
		q = q.Where(`(jav_works.genres LIKE ? OR jav_works.tags LIKE ? OR EXISTS (
			SELECT 1 FROM jav_work_user_tags wut JOIN jav_user_tags ut ON ut.id = wut.tag_id
			WHERE wut.work_id = jav_works.id AND ut.name = ?
		))`, like, like, strings.TrimSpace(f.Tag))
	}
	for _, tg := range f.Tags {
		tg = strings.TrimSpace(tg)
		if tg == "" {
			continue
		}
		like := "%" + tg + "%"
		q = q.Where("(jav_works.genres LIKE ? OR jav_works.tags LIKE ?)", like, like)
	}
	for _, ut := range f.UserTags {
		ut = strings.TrimSpace(ut)
		if ut == "" {
			continue
		}
		q = q.Where(`EXISTS (
			SELECT 1 FROM jav_work_user_tags wut JOIN jav_user_tags ut ON ut.id = wut.tag_id
			WHERE wut.work_id = jav_works.id AND (ut.id = ? OR ut.name = ?)
		)`, ut, ut)
	}
	switch strings.ToLower(strings.TrimSpace(f.Censor)) {
	case "censored":
		q = q.Where("(jav_works.is_uncensored = 0 AND jav_works.code_type <> 'uncensored' AND jav_works.code_type <> 'fc2')")
	case "uncensored":
		q = q.Where("(jav_works.is_uncensored = 1 OR jav_works.code_type IN ('uncensored','fc2') OR EXISTS (SELECT 1 FROM jav_work_files wf WHERE wf.work_id = jav_works.id AND wf.is_uncensored = 1))")
	}
	if f.SoloOnly || f.ActorCount == "1" {
		q = q.Where(`(
			SELECT COUNT(DISTINCT mp.person_id) FROM jav_work_files wf
			JOIN media_people mp ON mp.media_id = wf.media_id AND mp.role = 'actor'
			WHERE wf.work_id = jav_works.id
		) = 1`)
	} else if f.ActorCount == "2" {
		q = q.Where(`(
			SELECT COUNT(DISTINCT mp.person_id) FROM jav_work_files wf
			JOIN media_people mp ON mp.media_id = wf.media_id AND mp.role = 'actor'
			WHERE wf.work_id = jav_works.id
		) = 2`)
	} else if f.ActorCount == "3plus" {
		q = q.Where(`(
			SELECT COUNT(DISTINCT mp.person_id) FROM jav_work_files wf
			JOIN media_people mp ON mp.media_id = wf.media_id AND mp.role = 'actor'
			WHERE wf.work_id = jav_works.id
		) >= 3`)
	}
	if f.FavoriteOnly && f.UserID != "" {
		q = q.Where(`(
			EXISTS (SELECT 1 FROM jav_work_preferences wp WHERE wp.work_id = jav_works.id AND wp.user_id = ? AND wp.favorite_rating > 0)
			OR EXISTS (SELECT 1 FROM jav_work_files wf JOIN comments cm ON cm.media_id = wf.media_id WHERE wf.work_id = jav_works.id AND cm.user_id = ? AND cm.rating > 0 AND cm.deleted_at IS NULL)
		)`, f.UserID, f.UserID)
	}
	if f.MinFavRating > 0 && f.UserID != "" {
		q = q.Where(`(
			EXISTS (SELECT 1 FROM jav_work_preferences wp WHERE wp.work_id = jav_works.id AND wp.user_id = ? AND wp.favorite_rating >= ?)
			OR EXISTS (SELECT 1 FROM jav_work_files wf JOIN comments cm ON cm.media_id = wf.media_id WHERE wf.work_id = jav_works.id AND cm.user_id = ? AND (cm.rating / 2.0) >= ? AND cm.deleted_at IS NULL)
		)`, f.UserID, f.MinFavRating, f.UserID, f.MinFavRating)
	}
	if f.Year > 0 {
		q = q.Where("jav_works.year = ?", f.Year)
	}
	if f.HasChnSub != nil && *f.HasChnSub {
		q = q.Where("EXISTS (SELECT 1 FROM jav_work_files wf WHERE wf.work_id = jav_works.id AND wf.has_chn_sub = 1)")
	}
	if f.Quality != "" {
		ql := strings.ToLower(strings.TrimSpace(f.Quality))
		switch ql {
		case "4k", "2160p":
			q = q.Where("EXISTS (SELECT 1 FROM jav_work_files wf JOIN media m ON m.id = wf.media_id WHERE wf.work_id = jav_works.id AND (LOWER(wf.version_tag) IN ('4k','2160p') OR LOWER(m.resolution) LIKE '%4k%' OR LOWER(m.resolution) LIKE '%2160%'))")
		case "1080p":
			q = q.Where("EXISTS (SELECT 1 FROM jav_work_files wf JOIN media m ON m.id = wf.media_id WHERE wf.work_id = jav_works.id AND (LOWER(wf.version_tag) = '1080p' OR LOWER(m.resolution) LIKE '%1080%'))")
		default:
			q = q.Where("EXISTS (SELECT 1 FROM jav_work_files wf WHERE wf.work_id = jav_works.id AND LOWER(wf.version_tag) LIKE ?)", "%"+ql+"%")
		}
	}
	if f.MissingCover {
		q = q.Where("(jav_works.cover_path = '' AND jav_works.poster_path = '')")
	}
	if f.NeedsReview {
		q = q.Where("(jav_works.needs_review = 1 OR EXISTS (SELECT 1 FROM jav_work_files wf WHERE wf.work_id = jav_works.id AND wf.scrape_status = 'needs_review'))")
	}
	if f.Unwatched && f.UserID != "" {
		q = q.Where(`NOT EXISTS (
			SELECT 1 FROM jav_work_files wf
			JOIN watch_histories wh ON wh.media_id = wf.media_id AND wh.user_id = ?
			WHERE wf.work_id = jav_works.id AND (wh.completed = 1 OR wh.position > 60)
		)`, f.UserID)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	orderExpr := "jav_works.created_at DESC, jav_works.id ASC"
	switch f.Sort {
	case "created_asc":
		orderExpr = "jav_works.created_at ASC, jav_works.id ASC"
	case "release_desc":
		orderExpr = "jav_works.release_date DESC, jav_works.year DESC, jav_works.id ASC"
	case "release_asc":
		orderExpr = "jav_works.release_date ASC, jav_works.year ASC, jav_works.id ASC"
	case "rating_desc":
		orderExpr = "jav_works.rating DESC, jav_works.release_date DESC, jav_works.id ASC"
	case "code_asc":
		orderExpr = "jav_works.canonical_code ASC, jav_works.id ASC"
	case "code_desc":
		orderExpr = "jav_works.canonical_code DESC, jav_works.id ASC"
	case "fav_desc":
		if f.UserID != "" {
			safeUID := strings.ReplaceAll(f.UserID, "'", "")
			orderExpr = fmt.Sprintf(`MAX(
				COALESCE((SELECT wp.favorite_rating FROM jav_work_preferences wp WHERE wp.work_id = jav_works.id AND wp.user_id = '%s' LIMIT 1), 0),
				COALESCE((SELECT cm.rating / 2.0 FROM jav_work_files wf JOIN comments cm ON cm.media_id = wf.media_id WHERE wf.work_id = jav_works.id AND cm.user_id = '%s' AND cm.rating > 0 AND cm.deleted_at IS NULL ORDER BY cm.created_at DESC LIMIT 1), 0)
			) DESC, jav_works.release_date DESC`, safeUID, safeUID)
		}
	case "random":
		orderExpr = "RANDOM()"
	case "recent_play":
		if f.UserID != "" {
			orderExpr = fmt.Sprintf("(SELECT MAX(wh.updated_at) FROM jav_work_files wf JOIN watch_histories wh ON wh.media_id = wf.media_id WHERE wf.work_id = jav_works.id AND wh.user_id = '%s') DESC, jav_works.updated_at DESC", strings.ReplaceAll(f.UserID, "'", ""))
		}
	}

	var works []model.JavWork
	if err := q.Order(orderExpr).Offset((f.Page - 1) * f.Size).Limit(f.Size).Find(&works).Error; err != nil {
		return nil, 0, err
	}

	items := make([]JavWorkListItem, 0, len(works))
	if len(works) == 0 {
		return items, total, nil
	}

	workIDs := make([]string, len(works))
	for i, w := range works {
		workIDs[i] = w.ID
	}

	// 批量查文件聚合、演员与观看进度，避免 N+1 查询
	var files []model.JavWorkFile
	_ = s.db.WithContext(ctx).Where("work_id IN ? AND ignored = 0", workIDs).Order("is_primary DESC, part_index ASC, created_at ASC").Find(&files).Error
	filesByWork := map[string][]model.JavWorkFile{}
	mediaIDs := make([]string, 0, len(files))
	for _, fl := range files {
		filesByWork[fl.WorkID] = append(filesByWork[fl.WorkID], fl)
		mediaIDs = append(mediaIDs, fl.MediaID)
	}

	actorsByWork := map[string][]string{}
	actorDetailsByWork := map[string][]JavWorkActorRef{}
	if len(mediaIDs) > 0 {
		var actorRows []struct {
			WorkID      string
			PersonID    string
			Name        string
			ChineseName string
		}
		_ = s.db.WithContext(ctx).Table("jav_work_files wf").
			Select("wf.work_id, p.id AS person_id, p.name, COALESCE(ap.chinese_name, '') AS chinese_name").
			Joins("JOIN media_people mp ON mp.media_id = wf.media_id AND mp.role = 'actor'").
			Joins("JOIN people p ON p.id = mp.person_id").
			Joins("LEFT JOIN jav_actor_profiles ap ON ap.person_id = p.id").
			Where("wf.work_id IN ?", workIDs).
			Order("mp.sort_order ASC").
			Scan(&actorRows).Error
		seen := map[string]map[string]bool{}
		for _, r := range actorRows {
			if seen[r.WorkID] == nil {
				seen[r.WorkID] = map[string]bool{}
			}
			if !seen[r.WorkID][r.PersonID] {
				seen[r.WorkID][r.PersonID] = true
				actorsByWork[r.WorkID] = append(actorsByWork[r.WorkID], r.Name)
				actorDetailsByWork[r.WorkID] = append(actorDetailsByWork[r.WorkID], JavWorkActorRef{
					PersonID:    r.PersonID,
					Name:        r.Name,
					ChineseName: r.ChineseName,
				})
			}
		}
	}

	userTagsByWork := map[string][]JavUserTagRef{}
	{
		var utRows []struct {
			WorkID   string
			ID       string
			Name     string
			Category string
		}
		_ = s.db.WithContext(ctx).Table("jav_work_user_tags wut").
			Select("wut.work_id, ut.id, ut.name, ut.category").
			Joins("JOIN jav_user_tags ut ON ut.id = wut.tag_id").
			Where("wut.work_id IN ?", workIDs).
			Order("ut.name ASC").
			Scan(&utRows).Error
		for _, r := range utRows {
			userTagsByWork[r.WorkID] = append(userTagsByWork[r.WorkID], JavUserTagRef{
				ID:       r.ID,
				Name:     r.Name,
				Category: r.Category,
			})
		}
	}

	prefsByWork := map[string]model.JavWorkPreference{}
	commentRatingByWork := map[string]float64{}
	if f.UserID != "" {
		var prefs []model.JavWorkPreference
		_ = s.db.WithContext(ctx).Where("user_id = ? AND work_id IN ?", f.UserID, workIDs).Find(&prefs).Error
		for _, p := range prefs {
			prefsByWork[p.WorkID] = p
		}
		var cmRows []struct {
			WorkID string
			Rating float64
		}
		_ = s.db.WithContext(ctx).Table("comments cm").
			Select("wf.work_id, cm.rating").
			Joins("JOIN jav_work_files wf ON wf.media_id = cm.media_id").
			Where("wf.work_id IN ? AND cm.user_id = ? AND cm.rating > 0 AND cm.deleted_at IS NULL", workIDs, f.UserID).
			Order("cm.created_at DESC").
			Scan(&cmRows).Error
		for _, r := range cmRows {
			if _, exists := commentRatingByWork[r.WorkID]; !exists {
				commentRatingByWork[r.WorkID] = r.Rating / 2.0
			}
		}
	}

	seriesTrMap := map[string]string{}
	{
		var trs []model.JavSeriesTranslation
		_ = s.db.WithContext(ctx).Find(&trs).Error
		for _, tr := range trs {
			seriesTrMap[tr.Name] = tr.ChineseName
		}
	}

	historyByMedia := map[string]model.WatchHistory{}
	if f.UserID != "" && len(mediaIDs) > 0 {
		var hist []model.WatchHistory
		_ = s.db.WithContext(ctx).Where("user_id = ? AND media_id IN ?", f.UserID, mediaIDs).Find(&hist).Error
		for _, h := range hist {
			historyByMedia[h.MediaID] = h
		}
	}

	for _, w := range works {
		wFiles := filesByWork[w.ID]
		primaryID := ""
		hasSub := false
		partCnt := 0
		verCnt := 0
		quality := ""
		var bestHist model.WatchHistory
		isUncensored := w.IsUncensored || w.CodeType == "uncensored" || w.CodeType == "fc2"
		for _, fl := range wFiles {
			if primaryID == "" || fl.IsPrimary {
				primaryID = fl.MediaID
			}
			if fl.HasChnSub {
				hasSub = true
			}
			if fl.IsUncensored {
				isUncensored = true
			}
			if fl.PartIndex > 0 {
				partCnt++
			} else {
				verCnt++
			}
			if quality == "" && fl.VersionTag != "" {
				quality = fl.VersionTag
			}
			if h, ok := historyByMedia[fl.MediaID]; ok && h.UpdatedAt.After(bestHist.UpdatedAt) {
				bestHist = h
			}
		}
		sampleCnt := 0
		if w.ExtraFanartJSON != "" {
			var fan []string
			if json.Unmarshal([]byte(w.ExtraFanartJSON), &fan) == nil {
				sampleCnt = len(fan)
			}
		}
		pref := prefsByWork[w.ID]
		effectiveFavRating := pref.FavoriteRating
		if cmStar := commentRatingByWork[w.ID]; cmStar > effectiveFavRating {
			effectiveFavRating = cmStar
		}
		uTags := userTagsByWork[w.ID]
		if uTags == nil {
			uTags = []JavUserTagRef{}
		}
		items = append(items, JavWorkListItem{
			ID:              w.ID,
			LibraryID:       w.LibraryID,
			CodeType:        w.CodeType,
			CanonicalCode:   w.CanonicalCode,
			Title:           w.Title,
			OrigTitle:       w.OrigTitle,
			TranslatedTitle: w.TranslatedTitle,
			Maker:           w.Maker,
			Studio:          w.Studio,
			Label:           w.Label,
			SeriesName:      w.SeriesName,
			SeriesChinese:   seriesTrMap[w.SeriesName],
			ReleaseDate:     w.ReleaseDate,
			Year:            w.Year,
			Duration:        w.Duration,
			Rating:          w.Rating,
			CoverMode:       w.CoverMode,
			CropOffsetX:     w.CropOffsetX,
			HasCover:        w.CoverPath != "",
			HasPoster:       w.PosterPath != "",
			Genres:          w.Genres,
			UserTags:        uTags,
			ScrapeStatus:    w.ScrapeStatus,
			NeedsReview:     w.NeedsReview,
			IsUncensored:    isUncensored,
			PrimaryMediaID:  primaryID,
			FileCount:       len(wFiles),
			VersionCount:    verCnt,
			PartCount:       partCnt,
			SampleCount:     sampleCnt,
			HasChnSub:       hasSub,
			QualityTag:      quality,
			FavoriteRating:  effectiveFavRating,
			FavoriteGroup:   pref.FavoriteGroup,
			Actresses:       actorsByWork[w.ID],
			ActorDetails:    actorDetailsByWork[w.ID],
			WatchPosition:   bestHist.Position,
			WatchDuration:   bestHist.Duration,
			WatchCompleted:  bestHist.Completed,
			CreatedAt:       w.CreatedAt,
			UpdatedAt:       w.UpdatedAt,
		})
	}
	return items, total, nil
}

// GetWorkDetail 获取作品详情（严格检查授权库，非管理员不返回管理变更日志）
func (s *JavCatalogService) GetWorkDetail(ctx context.Context, workID string, allowedLibs []string, isAdmin bool) (*JavWorkDetail, error) {
	q := s.applyLibraryScope(s.db.WithContext(ctx).Model(&model.JavWork{}), "jav_works", allowedLibs, "")
	var work model.JavWork
	if err := q.Where("jav_works.id = ?", workID).First(&work).Error; err != nil {
		return nil, err
	}

	rows := make([]JavWorkFileDetail, 0)
	_ = s.db.WithContext(ctx).Table("jav_work_files wf").
		Select(`m.id AS media_id, m.title, m.file_path, m.file_size, m.duration, m.resolution, m.video_codec,
			wf.part_index, wf.part_label, COALESCE(NULLIF(wf.version_tag, ''), m.version_tag) AS version_tag,
			wf.is_primary, wf.has_chn_sub, wf.is_uncensored, wf.manual_bound, wf.ignored,
			wf.parse_status, wf.scrape_status, wf.error_code, wf.error_message, m.metadata_revision`).
		Joins("JOIN media m ON m.id = wf.media_id").
		Where("wf.work_id = ? AND m.deleted_at IS NULL", work.ID).
		Order("wf.is_primary DESC, wf.part_index ASC, m.created_at ASC").
		Scan(&rows).Error

	parts := []JavWorkFileDetail{}
	versions := []JavWorkFileDetail{}
	mediaIDs := make([]string, 0, len(rows))
	for _, r := range rows {
		mediaIDs = append(mediaIDs, r.MediaID)
		if r.PartIndex > 0 {
			parts = append(parts, r)
		} else {
			versions = append(versions, r)
		}
	}

	// 查询本库内该作品的演员和导演（仅统计当前用户授权范围内的作品数，防止跨库泄露）
	people := []JavWorkPersonDetail{}
	if len(mediaIDs) > 0 {
		var pRows []struct {
			PersonID   string
			Name       string
			OrigName   string
			Role       string
			ProfileURL string
		}
		_ = s.db.WithContext(ctx).Table("media_people mp").
			Select("DISTINCT p.id AS person_id, p.name, p.orig_name, mp.role, p.profile_url").
			Joins("JOIN people p ON p.id = mp.person_id").
			Where("mp.media_id IN ?", mediaIDs).
			Order("mp.role ASC, mp.sort_order ASC").
			Scan(&pRows).Error

		for _, pr := range pRows {
			var cnt int64
			cq := s.db.WithContext(ctx).Table("jav_work_files wf").
				Joins("JOIN media_people mp ON mp.media_id = wf.media_id").
				Where("mp.person_id = ? AND wf.library_id = ? AND wf.work_id <> ''", pr.PersonID, work.LibraryID)
			_ = cq.Distinct("wf.work_id").Count(&cnt).Error
			people = append(people, JavWorkPersonDetail{
				PersonID:   pr.PersonID,
				Name:       pr.Name,
				OrigName:   pr.OrigName,
				Role:       pr.Role,
				ProfileURL: pr.ProfileURL,
				WorkCount:  cnt,
			})
		}
	}

	sources := map[string]string{}
	if work.SourcesJSON != "" {
		_ = json.Unmarshal([]byte(work.SourcesJSON), &sources)
	}
	fanart := []string{}
	if work.ExtraFanartJSON != "" {
		_ = json.Unmarshal([]byte(work.ExtraFanartJSON), &fanart)
	}

	userTags := []JavUserTagRef{}
	_ = s.db.WithContext(ctx).Table("jav_work_user_tags wut").
		Select("ut.id, ut.name, ut.category").
		Joins("JOIN jav_user_tags ut ON ut.id = wut.tag_id").
		Where("wut.work_id = ?", work.ID).
		Order("ut.name ASC").
		Scan(&userTags).Error

	seriesChinese := ""
	if work.SeriesName != "" {
		var tr model.JavSeriesTranslation
		if s.db.WithContext(ctx).First(&tr, "name = ?", work.SeriesName).Error == nil {
			seriesChinese = tr.ChineseName
		}
	}

	detail := &JavWorkDetail{
		Work:          work,
		FieldSources:  sources,
		ExtraFanart:   fanart,
		UserTags:      userTags,
		SeriesChinese: seriesChinese,
		Files:         rows,
		Parts:         parts,
		Versions:      versions,
		People:        people,
	}
	if isAdmin {
		var logs []model.JavChangeLog
		_ = s.db.WithContext(ctx).Where("work_id = ?", work.ID).Order("created_at DESC").Limit(15).Find(&logs).Error
		detail.RecentLogs = logs
	}
	return detail, nil
}

// GetWorkByMediaID 根据 MediaID 反查所属作品详情（供现有 MediaDetailPage 无缝联动）
func (s *JavCatalogService) GetWorkByMediaID(ctx context.Context, mediaID string, allowedLibs []string, isAdmin bool) (*JavWorkDetail, error) {
	var wf model.JavWorkFile
	if err := s.db.WithContext(ctx).Where("media_id = ? AND work_id <> ''", mediaID).First(&wf).Error; err != nil {
		return nil, err
	}
	return s.GetWorkDetail(ctx, wf.WorkID, allowedLibs, isAdmin)
}

// Facets 返回授权范围内的聚合计数（演员、片商、系列、年份、标签，先过滤再聚合，绝不泄露其他库）
func (s *JavCatalogService) Facets(ctx context.Context, allowedLibs []string, libraryID string) (*JavFacetsResponse, error) {
	base := s.applyLibraryScope(s.db.WithContext(ctx).Model(&model.JavWork{}), "jav_works", allowedLibs, libraryID)
	out := &JavFacetsResponse{
		Actors: []JavFacetBucket{},
		Makers: []JavFacetBucket{},
		Series: []JavFacetBucket{},
		Years:  []JavFacetBucket{},
		Tags:   []JavFacetBucket{},
	}
	_ = base.Count(&out.TotalWorks).Error
	_ = s.applyLibraryScope(s.db.WithContext(ctx).Model(&model.JavWork{}), "jav_works", allowedLibs, libraryID).
		Where("cover_path = '' AND poster_path = ''").Count(&out.MissingCover).Error
	_ = s.applyLibraryScope(s.db.WithContext(ctx).Model(&model.JavWork{}), "jav_works", allowedLibs, libraryID).
		Where("needs_review = 1").Count(&out.NeedsReview).Error
	_ = s.applyLibraryScope(s.db.WithContext(ctx).Model(&model.JavWorkFile{}), "jav_work_files", allowedLibs, libraryID).
		Where("has_chn_sub = 1 AND work_id <> ''").Distinct("work_id").Count(&out.WithChnSub).Error

	_ = s.applyLibraryScope(s.db.WithContext(ctx).Model(&model.JavWork{}), "jav_works", allowedLibs, libraryID).
		Select("maker AS value, COUNT(*) AS count").Where("maker <> ''").Group("maker").Order("count DESC").Limit(50).Scan(&out.Makers).Error
	_ = s.applyLibraryScope(s.db.WithContext(ctx).Model(&model.JavWork{}), "jav_works", allowedLibs, libraryID).
		Select("series_name AS value, COUNT(*) AS count").Where("series_name <> ''").Group("series_name").Order("count DESC").Limit(50).Scan(&out.Series).Error
	_ = s.applyLibraryScope(s.db.WithContext(ctx).Model(&model.JavWork{}), "jav_works", allowedLibs, libraryID).
		Select("CAST(year AS TEXT) AS value, COUNT(*) AS count").Where("year > 0").Group("year").Order("year DESC").Limit(30).Scan(&out.Years).Error

	// 演员聚合（按授权库严格过滤）
	aq := s.db.WithContext(ctx).Table("jav_work_files wf").
		Select("p.name AS value, COUNT(DISTINCT wf.work_id) AS count").
		Joins("JOIN media_people mp ON mp.media_id = wf.media_id AND mp.role = 'actor'").
		Joins("JOIN people p ON p.id = mp.person_id").
		Where("wf.work_id <> '' AND wf.ignored = 0")
	aq = s.applyLibraryScope(aq, "wf", allowedLibs, libraryID)
	_ = aq.Group("p.name").Order("count DESC").Limit(60).Scan(&out.Actors).Error

	// 标签聚合（展开逗号分隔 Genres）
	var genreStrings []string
	_ = s.applyLibraryScope(s.db.WithContext(ctx).Model(&model.JavWork{}), "jav_works", allowedLibs, libraryID).
		Where("genres <> ''").Pluck("genres", &genreStrings).Error
	tagCounts := map[string]int64{}
	for _, gs := range genreStrings {
		seen := map[string]bool{}
		for _, g := range strings.Split(gs, ",") {
			g = strings.TrimSpace(g)
			if g != "" && !seen[g] {
				seen[g] = true
				tagCounts[g]++
			}
		}
	}
	type kv struct {
		k string
		v int64
	}
	pairs := make([]kv, 0, len(tagCounts))
	for k, v := range tagCounts {
		pairs = append(pairs, kv{k, v})
	}
	for i := 0; i < len(pairs); i++ {
		for j := i + 1; j < len(pairs); j++ {
			if pairs[j].v > pairs[i].v {
				pairs[i], pairs[j] = pairs[j], pairs[i]
			}
		}
	}
	for i := 0; i < len(pairs) && i < 60; i++ {
		out.Tags = append(out.Tags, JavFacetBucket{Value: pairs[i].k, Count: pairs[i].v})
	}
	return out, nil
}
