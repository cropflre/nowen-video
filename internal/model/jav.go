package model

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ==================== AV / JAV 作品与任务持久化模型 ====================

// JavWork 番号作品聚合实体（同一作品可关联多个分段/版本 Media 文件）
type JavWork struct {
	ID                 string    `json:"id" gorm:"primaryKey;type:text"`
	LibraryID          string    `json:"library_id" gorm:"type:text;not null;uniqueIndex:idx_jav_work_lib_code,priority:1;index:idx_jav_work_lib_status,priority:1"`
	CodeType           string    `json:"code_type" gorm:"type:text;not null;default:'censored';uniqueIndex:idx_jav_work_lib_code,priority:2"`
	CanonicalCode      string    `json:"canonical_code" gorm:"type:text;not null;uniqueIndex:idx_jav_work_lib_code,priority:3;index:idx_jav_work_code"`
	RawCode            string    `json:"raw_code" gorm:"type:text;default:''"`
	Title              string    `json:"title" gorm:"type:text;not null;default:''"`
	OrigTitle          string    `json:"orig_title" gorm:"type:text;default:''"`
	Overview           string    `json:"overview" gorm:"type:text;default:''"`
	OriginalPlot       string    `json:"original_plot" gorm:"type:text;default:''"`
	TranslatedTitle    string    `json:"translated_title" gorm:"type:text;default:''"`
	TranslatedOverview string    `json:"translated_overview" gorm:"type:text;default:''"`
	Maker              string    `json:"maker" gorm:"type:text;default:'';index:idx_jav_work_maker"`
	Studio             string    `json:"studio" gorm:"type:text;default:'';index:idx_jav_work_studio"`
	Label              string    `json:"label" gorm:"type:text;default:''"`
	Publisher          string    `json:"publisher" gorm:"type:text;default:''"`
	SeriesName         string    `json:"series_name" gorm:"type:text;default:'';index:idx_jav_work_series"`
	ReleaseDate        string    `json:"release_date" gorm:"type:text;default:'';index:idx_jav_work_release"`
	Year               int       `json:"year" gorm:"default:0;index:idx_jav_work_year"`
	Duration           int       `json:"duration" gorm:"default:0"` // 分钟
	Rating             float64   `json:"rating" gorm:"default:0"`
	RatingScale        float64   `json:"rating_scale" gorm:"default:10"` // 原始量表 (5 / 10)
	CoverPath          string    `json:"cover_path" gorm:"type:text;default:''"`
	PosterPath         string    `json:"poster_path" gorm:"type:text;default:''"`
	BackdropPath       string    `json:"backdrop_path" gorm:"type:text;default:''"`
	CoverMode          string    `json:"cover_mode" gorm:"type:text;default:'poster'"` // poster / cover
	CropOffsetX        float64   `json:"crop_offset_x" gorm:"default:1"`               // 0.0(左)~1.0(右)，默认 1.0 取右半侧
	ExtraFanartJSON    string    `json:"extra_fanart_json" gorm:"type:text;default:''"`
	TrailerURL         string    `json:"trailer_url" gorm:"type:text;default:''"`
	Website            string    `json:"website" gorm:"type:text;default:''"`
	Genres             string    `json:"genres" gorm:"type:text;default:''"`
	Tags               string    `json:"tags" gorm:"type:text;default:''"`
	SourcesJSON        string    `json:"sources_json" gorm:"type:text;default:''"` // JSON: field -> source
	PrimarySource      string    `json:"primary_source" gorm:"type:text;default:''"`
	IsUncensored       bool      `json:"is_uncensored" gorm:"default:false;index"`
	Revision           int       `json:"revision" gorm:"default:1"`
	ScrapeStatus       string    `json:"scrape_status" gorm:"type:text;default:'pending';index:idx_jav_work_lib_status,priority:2"`
	NeedsReview        bool      `json:"needs_review" gorm:"default:false;index"`
	ReviewReason       string    `json:"review_reason" gorm:"type:text;default:''"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

func (w *JavWork) BeforeCreate(tx *gorm.DB) error {
	if w.ID == "" {
		w.ID = uuid.New().String()
	}
	if w.Revision <= 0 {
		w.Revision = 1
	}
	if w.CoverMode == "" {
		w.CoverMode = "poster"
	}
	return nil
}

// JavWorkFile 真实视频文件与番号作品的映射关系（每条 Media 记录至多一条）
type JavWorkFile struct {
	ID                 string    `json:"id" gorm:"primaryKey;type:text"`
	WorkID             string    `json:"work_id" gorm:"type:text;default:'';index:idx_jav_wf_work"`
	LibraryID          string    `json:"library_id" gorm:"type:text;not null;index:idx_jav_wf_lib_status,priority:1"`
	MediaID            string    `json:"media_id" gorm:"type:text;not null;uniqueIndex:idx_jav_wf_media"`
	PartIndex          int       `json:"part_index" gorm:"default:0"`
	PartLabel          string    `json:"part_label" gorm:"type:text;default:''"`
	VersionTag         string    `json:"version_tag" gorm:"type:text;default:''"`
	IsPrimary          bool      `json:"is_primary" gorm:"default:false"`
	HasChnSub          bool      `json:"has_chn_sub" gorm:"default:false"`
	IsUncensored       bool      `json:"is_uncensored" gorm:"default:false"`
	ManualBound        bool      `json:"manual_bound" gorm:"default:false"`
	Ignored            bool      `json:"ignored" gorm:"default:false"`
	ParseStatus        string    `json:"parse_status" gorm:"type:text;default:'pending'"` // recognized / needs_review / unrecognized / ignored
	CanonicalCode      string    `json:"canonical_code" gorm:"type:text;default:'';index"`
	CodeType           string    `json:"code_type" gorm:"type:text;default:''"`
	RawCode            string    `json:"raw_code" gorm:"type:text;default:''"`
	CandidateCodesJSON string    `json:"candidate_codes_json" gorm:"type:text;default:''"`
	EvidenceJSON       string    `json:"evidence_json" gorm:"type:text;default:''"`
	ParseReason        string    `json:"parse_reason" gorm:"type:text;default:''"`
	ScrapeStatus       string    `json:"scrape_status" gorm:"type:text;default:'pending';index:idx_jav_wf_lib_status,priority:2"`
	ErrorCode          string    `json:"error_code" gorm:"type:text;default:'';index"`
	ErrorMessage       string    `json:"error_message" gorm:"type:text;default:''"`
	FileFingerprint    string    `json:"file_fingerprint" gorm:"type:text;default:'';index"`
	Revision           int       `json:"revision" gorm:"default:1"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

func (f *JavWorkFile) BeforeCreate(tx *gorm.DB) error {
	if f.ID == "" {
		f.ID = uuid.New().String()
	}
	if f.Revision <= 0 {
		f.Revision = 1
	}
	return nil
}

// JavChangeLog 作品与文件元数据变更日志（支持精确撤销与冲突检测）
type JavChangeLog struct {
	ID               string     `json:"id" gorm:"primaryKey;type:text"`
	TargetType       string     `json:"target_type" gorm:"type:text;not null;index:idx_jav_cl_target,priority:1"` // media / work
	TargetID         string     `json:"target_id" gorm:"type:text;not null;index:idx_jav_cl_target,priority:2"`
	LibraryID        string     `json:"library_id" gorm:"type:text;not null;index"`
	WorkID           string     `json:"work_id" gorm:"type:text;default:'';index"`
	BaseRevision     int        `json:"base_revision" gorm:"default:0"`
	NewRevision      int        `json:"new_revision" gorm:"default:0"`
	Source           string     `json:"source" gorm:"type:text;default:''"`
	Action           string     `json:"action" gorm:"type:text;not null"` // apply / rebind / split / cover / undo
	OperatorID       string     `json:"operator_id" gorm:"type:text;default:''"`
	TaskID           string     `json:"task_id" gorm:"type:text;default:''"`
	BeforeJSON       string     `json:"before_json" gorm:"type:text;default:''"`
	AfterJSON        string     `json:"after_json" gorm:"type:text;default:''"`
	PeopleBeforeJSON string     `json:"people_before_json" gorm:"type:text;default:''"`
	PeopleAfterJSON  string     `json:"people_after_json" gorm:"type:text;default:''"`
	Reverted         bool       `json:"reverted" gorm:"default:false"`
	RevertedAt       *time.Time `json:"reverted_at"`
	CreatedAt        time.Time  `json:"created_at" gorm:"index"`
}

func (l *JavChangeLog) BeforeCreate(tx *gorm.DB) error {
	if l.ID == "" {
		l.ID = uuid.New().String()
	}
	return nil
}

// JavScrapeJob 持久化批量/自动刮削任务（重启可恢复、与 TaskCenter 整合）
type JavScrapeJob struct {
	ID            string     `json:"id" gorm:"primaryKey;type:text"`
	LibraryID     string     `json:"library_id" gorm:"type:text;not null;index:idx_jav_job_lib_status,priority:1"`
	Kind          string     `json:"kind" gorm:"type:text;not null;default:'batch'"`        // scan / watch / scheduler / batch / retry / manual
	Mode          string     `json:"mode" gorm:"type:text;not null;default:'fill-missing'"` // fill-missing / replace / only-assets
	Status        string     `json:"status" gorm:"type:text;not null;default:'queued';index:idx_jav_job_lib_status,priority:2"`
	Total         int        `json:"total" gorm:"default:0"`
	Queued        int        `json:"queued" gorm:"default:0"`
	Running       int        `json:"running" gorm:"default:0"`
	Succeeded     int        `json:"succeeded" gorm:"default:0"`
	Partial       int        `json:"partial" gorm:"default:0"`
	NeedsReview   int        `json:"needs_review" gorm:"default:0"`
	Failed        int        `json:"failed" gorm:"default:0"`
	Skipped       int        `json:"skipped" gorm:"default:0"`
	Cancelled     int        `json:"cancelled" gorm:"default:0"`
	DryRun        bool       `json:"dry_run" gorm:"default:false"`
	OnlyUnscraped bool       `json:"only_unscraped" gorm:"default:false"`
	Aggregated    bool       `json:"aggregated" gorm:"default:false"`
	Concurrency   int        `json:"concurrency" gorm:"default:2"`
	ErrorMessage  string     `json:"error_message" gorm:"type:text;default:''"`
	CreatedBy     string     `json:"created_by" gorm:"type:text;default:''"`
	StartedAt     *time.Time `json:"started_at"`
	FinishedAt    *time.Time `json:"finished_at"`
	CreatedAt     time.Time  `json:"created_at" gorm:"index"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

func (j *JavScrapeJob) BeforeCreate(tx *gorm.DB) error {
	if j.ID == "" {
		j.ID = uuid.New().String()
	}
	return nil
}

// JavScrapeItem 任务逐项执行记录（支持租约、重试时刻与崩溃恢复）
type JavScrapeItem struct {
	ID             string     `json:"id" gorm:"primaryKey;type:text"`
	JobID          string     `json:"job_id" gorm:"type:text;not null;index:idx_jav_item_job_status,priority:1"`
	LibraryID      string     `json:"library_id" gorm:"type:text;not null;index:idx_jav_item_lib_status,priority:1"`
	MediaID        string     `json:"media_id" gorm:"type:text;not null;index"`
	WorkID         string     `json:"work_id" gorm:"type:text;default:''"`
	CanonicalCode  string     `json:"canonical_code" gorm:"type:text;default:''"`
	Status         string     `json:"status" gorm:"type:text;not null;default:'queued';index:idx_jav_item_job_status,priority:2;index:idx_jav_item_lib_status,priority:2;index:idx_jav_item_retry,priority:1"`
	ErrorCode      string     `json:"error_code" gorm:"type:text;default:'';index"`
	ErrorMessage   string     `json:"error_message" gorm:"type:text;default:''"`
	Source         string     `json:"source" gorm:"type:text;default:''"`
	RetryCount     int        `json:"retry_count" gorm:"default:0"`
	NextRetryAt    *time.Time `json:"next_retry_at" gorm:"index:idx_jav_item_retry,priority:2"`
	LeaseOwner     string     `json:"lease_owner" gorm:"type:text;default:''"`
	LeaseUntil     *time.Time `json:"lease_until"`
	AssetStatus    string     `json:"asset_status" gorm:"type:text;default:'pending'"` // pending / succeeded / failed / skipped
	BaseRevision   int        `json:"base_revision" gorm:"default:0"`
	ResultRevision int        `json:"result_revision" gorm:"default:0"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

func (i *JavScrapeItem) BeforeCreate(tx *gorm.DB) error {
	if i.ID == "" {
		i.ID = uuid.New().String()
	}
	return nil
}

// JavAssetTask 异步图片与资源补全任务（与文本落库解耦）
type JavAssetTask struct {
	ID           string     `json:"id" gorm:"primaryKey;type:text"`
	WorkID       string     `json:"work_id" gorm:"type:text;not null;index"`
	MediaID      string     `json:"media_id" gorm:"type:text;default:'';index"`
	LibraryID    string     `json:"library_id" gorm:"type:text;not null;index:idx_jav_asset_lib_status,priority:1"`
	AssetType    string     `json:"asset_type" gorm:"type:text;not null"` // cover / poster / backdrop / extrafanart / actor_photo / ffmpeg_thumb
	SourceURL    string     `json:"source_url" gorm:"type:text;default:''"`
	TargetKey    string     `json:"target_key" gorm:"type:text;default:''"`
	PersonID     string     `json:"person_id" gorm:"type:text;default:''"`
	WorkRevision int        `json:"work_revision" gorm:"default:1"`
	Status       string     `json:"status" gorm:"type:text;not null;default:'queued';index:idx_jav_asset_lib_status,priority:2;index:idx_jav_asset_retry,priority:1"`
	RetryCount   int        `json:"retry_count" gorm:"default:0"`
	NextRetryAt  *time.Time `json:"next_retry_at" gorm:"index:idx_jav_asset_retry,priority:2"`
	ErrorCode    string     `json:"error_code" gorm:"type:text;default:''"`
	ErrorMessage string     `json:"error_message" gorm:"type:text;default:''"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

func (t *JavAssetTask) BeforeCreate(tx *gorm.DB) error {
	if t.ID == "" {
		t.ID = uuid.New().String()
	}
	return nil
}

// JavIdempotencyRecord 确认提交幂等记录（同键重放只产生一次变更）
type JavIdempotencyRecord struct {
	Key          string    `json:"key" gorm:"primaryKey;type:text"`
	AdminID      string    `json:"admin_id" gorm:"type:text;not null"`
	MediaID      string    `json:"media_id" gorm:"type:text;not null"`
	ChangeID     string    `json:"change_id" gorm:"type:text;default:''"`
	ResponseJSON string    `json:"response_json" gorm:"type:text;default:''"`
	CreatedAt    time.Time `json:"created_at" gorm:"index"`
}

// ==================== JavBoss 1:1 增强表：女优/自定义标签/喜爱度/译名别名 ====================

// JavActorProfile 女优/导演扩展档案（对齐 JavBoss idols 表，数据保存在本地，不改视频源目录）
type JavActorProfile struct {
	ID              string    `json:"id" gorm:"primaryKey;type:text"`
	PersonID        string    `json:"person_id" gorm:"type:text;not null;uniqueIndex:idx_jav_actor_person"`
	Name            string    `json:"name" gorm:"type:text;not null;default:'';index"`
	ChineseName     string    `json:"chinese_name" gorm:"type:text;default:''"`
	RomanName       string    `json:"roman_name" gorm:"type:text;default:''"`
	AliasesJSON     string    `json:"aliases_json" gorm:"type:text;default:''"` // JSON string array
	HeightCM        int       `json:"height_cm" gorm:"default:0"`
	Cup             string    `json:"cup" gorm:"type:text;default:''"`
	Bust            int       `json:"bust" gorm:"default:0"`
	Waist           int       `json:"waist" gorm:"default:0"`
	Hips            int       `json:"hips" gorm:"default:0"`
	BirthDate       string    `json:"birth_date" gorm:"type:text;default:''"` // YYYY-MM-DD
	AvatarPath      string    `json:"avatar_path" gorm:"type:text;default:''"`
	CoverWorkID     string    `json:"cover_work_id" gorm:"type:text;default:''"`
	CoverCropLeft   float64   `json:"cover_crop_left" gorm:"default:0.57"` // 右半边封面裁剪左偏移 0~1
	ProfileEnriched bool      `json:"profile_enriched" gorm:"default:false"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (p *JavActorProfile) BeforeCreate(tx *gorm.DB) error {
	if p.ID == "" {
		p.ID = uuid.New().String()
	}
	return nil
}

// JavUserTag 用户自定义标签（区别于刮削标签，UI 以绿色标识）
type JavUserTag struct {
	ID        string    `json:"id" gorm:"primaryKey;type:text"`
	Name      string    `json:"name" gorm:"type:text;not null;uniqueIndex"`
	Category  string    `json:"category" gorm:"type:text;default:'自定义'"`
	CreatedBy string    `json:"created_by" gorm:"type:text;default:''"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (t *JavUserTag) BeforeCreate(tx *gorm.DB) error {
	if t.ID == "" {
		t.ID = uuid.New().String()
	}
	return nil
}

// JavWorkUserTag 作品与用户自定义标签多对多关联
type JavWorkUserTag struct {
	ID        string    `json:"id" gorm:"primaryKey;type:text"`
	WorkID    string    `json:"work_id" gorm:"type:text;not null;uniqueIndex:idx_jav_wut_pair,priority:1;index"`
	TagID     string    `json:"tag_id" gorm:"type:text;not null;uniqueIndex:idx_jav_wut_pair,priority:2;index"`
	CreatedAt time.Time `json:"created_at"`
}

func (r *JavWorkUserTag) BeforeCreate(tx *gorm.DB) error {
	if r.ID == "" {
		r.ID = uuid.New().String()
	}
	return nil
}

// JavWorkPreference 用户级作品喜爱度评分 (0.5~5.0) 与收藏夹分组
type JavWorkPreference struct {
	ID             string    `json:"id" gorm:"primaryKey;type:text"`
	UserID         string    `json:"user_id" gorm:"type:text;not null;uniqueIndex:idx_jav_work_pref_user_work,priority:1"`
	WorkID         string    `json:"work_id" gorm:"type:text;not null;uniqueIndex:idx_jav_work_pref_user_work,priority:2;index"`
	FavoriteRating float64   `json:"favorite_rating" gorm:"default:0"` // 0 / 0.5 ~ 5.0
	FavoriteGroup  string    `json:"favorite_group" gorm:"type:text;default:''"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func (p *JavWorkPreference) BeforeCreate(tx *gorm.DB) error {
	if p.ID == "" {
		p.ID = uuid.New().String()
	}
	return nil
}

// JavEntityPreference 用户级实体收藏（女优/片商/系列）
type JavEntityPreference struct {
	ID            string    `json:"id" gorm:"primaryKey;type:text"`
	UserID        string    `json:"user_id" gorm:"type:text;not null;uniqueIndex:idx_jav_ent_pref,priority:1"`
	EntityType    string    `json:"entity_type" gorm:"type:text;not null;uniqueIndex:idx_jav_ent_pref,priority:2"` // idol / studio / series
	EntityKey     string    `json:"entity_key" gorm:"type:text;not null;uniqueIndex:idx_jav_ent_pref,priority:3"`
	IsFavorite    bool      `json:"is_favorite" gorm:"default:false"`
	FavoriteOrder int       `json:"favorite_order" gorm:"default:0"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func (p *JavEntityPreference) BeforeCreate(tx *gorm.DB) error {
	if p.ID == "" {
		p.ID = uuid.New().String()
	}
	return nil
}

// JavSeriesTranslation 系列中文译名表（支持列表与详情自动显示中文并手动编辑）
type JavSeriesTranslation struct {
	Name        string    `json:"name" gorm:"primaryKey;type:text"`
	ChineseName string    `json:"chinese_name" gorm:"type:text;default:''"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// JavStudioAlias 片商别名与合并映射
type JavStudioAlias struct {
	ID          string    `json:"id" gorm:"primaryKey;type:text"`
	StudioName  string    `json:"studio_name" gorm:"type:text;not null;uniqueIndex"`
	DisplayName string    `json:"display_name" gorm:"type:text;default:''"`
	AliasesJSON string    `json:"aliases_json" gorm:"type:text;default:''"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (a *JavStudioAlias) BeforeCreate(tx *gorm.DB) error {
	if a.ID == "" {
		a.ID = uuid.New().String()
	}
	return nil
}
