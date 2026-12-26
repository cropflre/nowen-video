package repository

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/nowen-video/nowen-video/internal/model"
	"gorm.io/gorm"
)

// ==================== MovieCollectionRepo ====================

// MovieCollectionRepo 电影系列合集仓储
type MovieCollectionRepo struct {
	visibleMedia *gorm.DB
	db           *gorm.DB
}

func (r *MovieCollectionRepo) mediaQuery() *gorm.DB {
	if r.visibleMedia != nil {
		return r.visibleMedia
	}
	return r.db
}

// ForLibrary narrows the existing visibility filter; it never grants access.
func (r *MovieCollectionRepo) ForLibrary(libraryID string) *MovieCollectionRepo {
	if libraryID == "" {
		return r
	}
	return &MovieCollectionRepo{db: r.db, visibleMedia: r.mediaQuery().Where("library_id = ?", libraryID).Session(&gorm.Session{})}
}

// Collections can span libraries. Derive counts, years and artwork from
// visible members only, without saving a user's view as the global summary.
func (r *MovieCollectionRepo) collectionQuery() *gorm.DB {
	if r.visibleMedia == nil {
		return r.db
	}
	return r.groupedCollectionQuery(false, 0)
}

// LibraryCollection is a read-only projection of a collection in one library.
// The same collection ID can appear in more than one library without merging counts.
type LibraryCollection struct {
	model.MovieCollection `gorm:"embedded"`
	LibraryID             string   `json:"library_id"`
	Genres                []string `json:"genres,omitempty" gorm:"-"`
}

func (r *MovieCollectionRepo) groupedCollectionQuery(byLibrary bool, decade int) *gorm.DB {
	group, identity, libraryColumn := "collection_id", "collection_id", ""
	members := r.mediaQuery().Model(&model.Media{}).Where("collection_id <> ''")
	if byLibrary {
		group, identity, libraryColumn = "collection_id, library_id", "collection_id, library_id", ", v.library_id, v.top_rating, v.first_year, v.last_year"
		members = members.Where("library_id IN (?)", r.db.Model(&model.Library{}).Select("id"))
	}
	members = members.Select(identity + `, COUNT(*) AS file_count,
		COUNT(DISTINCT COALESCE(NULLIF(work_key, ''), NULLIF(version_group, ''), id)) AS media_count,
		MIN(NULLIF(year, 0)) AS first_year, MAX(NULLIF(year, 0)) AS last_year, MAX(NULLIF(rating, 0)) AS top_rating,
		MIN(NULLIF(poster_path, '')) AS poster_path`).Group(group)
	if decade > 0 {
		// Qualify the group by at least one real film in the decade, but
		// keep the counts and artwork based on all visible members.
		members = members.Having("MAX(CASE WHEN year BETWEEN ? AND ? THEN 1 ELSE 0 END) = 1", decade, decade+9)
	}
	collections := r.db.Model(&model.MovieCollection{}).Omit("media_count", "file_count", "poster_path", "year_range")
	visible := r.db.Table("(?) AS c", collections).Joins("JOIN (?) v ON c.id = v.collection_id", members).
		Select(`c.*, v.media_count, v.file_count, v.poster_path,
			CASE WHEN v.first_year = v.last_year THEN CAST(v.first_year AS TEXT)
			ELSE v.first_year || '-' || v.last_year END AS year_range` + libraryColumn)
	// 元数据系列需要本库可见的至少两部不同影片才展示；旧版/手动合集保持原行为。
	return r.db.Table("(?) AS movie_collections", visible).Where(metadataThresholdSQL)
}

// ListLibraryCollections groups visible members before sorting and paginating.
// Page zero returns candidates for localized name search before pagination.
func (r *MovieCollectionRepo) ListLibraryCollections(page, size, decade, minCount int, sortKey string) ([]LibraryCollection, int64, error) {
	rows := make([]LibraryCollection, 0)
	query := r.groupedCollectionQuery(true, decade)
	if minCount > 0 {
		query = query.Where("media_count >= ?", minCount)
	}
	var total int64
	if page > 0 {
		if err := query.Count(&total).Error; err != nil {
			return nil, 0, err
		}
		query = query.Offset((page - 1) * size).Limit(size)
	}
	order := "created_at DESC"
	switch sortKey {
	case "rating_desc":
		order = "top_rating DESC"
	case "year_desc":
		order = "last_year DESC"
	case "year_asc":
		order = "first_year IS NULL, first_year ASC"
	}
	err := query.Order(order + ", id ASC, library_id ASC").Scan(&rows).Error
	if page == 0 {
		total = int64(len(rows))
	}
	return rows, total, err
}

// ListLibraryTitleMetadata includes the library so a title alias cannot be
// inferred from movies in a different library, even for a shared collection ID.
func (r *MovieCollectionRepo) ListLibraryTitleMetadata(ids []string) ([]model.Media, error) {
	var rows []model.Media
	err := r.mediaQuery().Model(&model.Media{}).
		Select("library_id", "collection_id", "title", "orig_title", "tmdb_id", "version_group").
		Where("collection_id IN ?", ids).Find(&rows).Error
	return rows, err
}

const metadataThresholdSQL = "(COALESCE(source, '') NOT IN ('tmdb', 'nfo_set', 'bangumi') OR media_count >= 2)"

// ListTitleMetadata loads just the titles for a page of visible collections.
func (r *MovieCollectionRepo) ListTitleMetadata(ids []string) ([]model.Media, error) {
	var media []model.Media
	err := r.mediaQuery().Model(&model.Media{}).
		Select("collection_id", "title", "orig_title", "tmdb_id", "version_group").
		Where("collection_id IN ?", ids).Find(&media).Error
	return media, err
}

// ListLibraryGenreMetadata only reads tagged films in the existing catalog scope.
func (r *MovieCollectionRepo) ListLibraryGenreMetadata(ids []string) ([]model.Media, error) {
	var rows []model.Media
	err := r.mediaQuery().Model(&model.Media{}).
		Select("id", "library_id", "collection_id", "work_key", "version_group", "genres").
		Where("collection_id IN ? AND genres <> ''", ids).Find(&rows).Error
	return rows, err
}

// Create 创建合集
func (r *MovieCollectionRepo) Create(coll *model.MovieCollection) error {
	return r.db.Create(coll).Error
}

// Update 更新合集
func (r *MovieCollectionRepo) Update(coll *model.MovieCollection) error {
	return r.db.Save(coll).Error
}

// FindByID 根据 ID 查找合集
func (r *MovieCollectionRepo) FindByID(id string) (*model.MovieCollection, error) {
	var coll model.MovieCollection
	err := r.collectionQuery().First(&coll, "id = ?", id).Error
	return &coll, err
}

// FindRawByID 读取合集原始行（不套用可见性/统计），仅供写路径使用。
func (r *MovieCollectionRepo) FindRawByID(id string) (*model.MovieCollection, error) {
	var coll model.MovieCollection
	err := r.db.First(&coll, "id = ?", id).Error
	return &coll, err
}

// UpdateNameOverview 只更新用户可编辑的字段，避免把某个用户视角的统计写回。
func (r *MovieCollectionRepo) UpdateNameOverview(id string, fields map[string]interface{}) error {
	return r.db.Model(&model.MovieCollection{}).Where("id = ?", id).Updates(fields).Error
}

// FindByIDWithMedia 根据 ID 查找合集并预加载关联的电影（按首映日期排序）
func (r *MovieCollectionRepo) FindByIDWithMedia(id string) (*model.MovieCollection, error) {
	var coll model.MovieCollection
	err := r.collectionQuery().Preload("Media", func(db *gorm.DB) *gorm.DB {
		if r.visibleMedia != nil {
			db = db.Where("id IN (?)", r.visibleMedia.Model(&model.Media{}).Select("id"))
		}
		return db.Order("CASE WHEN premiered != '' THEN 0 ELSE 1 END ASC, premiered ASC, year ASC, title ASC")
	}).First(&coll, "id = ?", id).Error
	return &coll, err
}

// FindByName 根据名称精确查找合集（返回第一个匹配的）
func (r *MovieCollectionRepo) FindByName(name string) (*model.MovieCollection, error) {
	var coll model.MovieCollection
	err := r.db.Where("name = ? AND COALESCE(source, '') = ''", name).First(&coll).Error
	return &coll, err
}

// FindByNameFuzzy 根据名称模糊查找合集
// 先尝试精确匹配，失败后通过标准化名称（去除空格、标点、全半角差异）进行匹配
// 这样 "逃学威龙" 和 "逃学威龙 " 或 "逃学威龙·" 都能匹配到同一合集
func (r *MovieCollectionRepo) FindByNameFuzzy(name string) (*model.MovieCollection, error) {
	// 1. 先尝试精确匹配
	if coll, err := r.FindByName(name); err == nil {
		return coll, nil
	}

	// 2. 精确匹配失败，使用标准化名称在所有合集中查找
	var allColls []model.MovieCollection
	if err := r.db.Where("COALESCE(source, '') = ''").Find(&allColls).Error; err != nil {
		return nil, err
	}

	normalized := normalizeForMatch(name)
	for i := range allColls {
		if normalizeForMatch(allColls[i].Name) == normalized {
			return &allColls[i], nil
		}
	}

	return nil, gorm.ErrRecordNotFound
}

// normalizeForMatch 标准化名称用于模糊匹配
// 去除空格、常见标点、全半角差异，统一为小写
func normalizeForMatch(name string) string {
	var b strings.Builder
	b.Grow(len(name))
	for _, r := range name {
		// 跳过空格和常见标点
		if unicode.IsSpace(r) || isIgnoredPunct(r) {
			continue
		}
		// 全角转半角
		switch {
		case r >= 'Ａ' && r <= 'Ｚ':
			r = r - 'Ａ' + 'A'
		case r >= 'ａ' && r <= 'ｚ':
			r = r - 'ａ' + 'a'
		case r >= '０' && r <= '９':
			r = r - '０' + '0'
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// isIgnoredPunct 判断是否为在比较时应忽略的标点符号
// 使用 unicode.IsPunct 判断，覆盖所有标点类别
func isIgnoredPunct(r rune) bool {
	return unicode.IsPunct(r)
}

// FindAllByName 根据名称精确查找所有同名合集
func (r *MovieCollectionRepo) FindAllByName(name string) ([]model.MovieCollection, error) {
	var colls []model.MovieCollection
	err := r.db.Where("name = ? AND COALESCE(source, '') = ''", name).Order("created_at ASC").Find(&colls).Error
	return colls, err
}

// MergeCollections 将多个合集合并到目标合集（将源合集的电影迁移到目标合集，然后删除源合集）
func (r *MovieCollectionRepo) MergeCollections(targetID string, sourceIDs []string) error {
	if len(sourceIDs) == 0 {
		return nil
	}
	// 将源合集下的所有电影迁移到目标合集
	if err := r.db.Model(&model.Media{}).Where("collection_id IN ?", sourceIDs).
		Update("collection_id", targetID).Error; err != nil {
		return err
	}
	// 删除源合集记录
	if err := r.db.Where("id IN ?", sourceIDs).Delete(&model.MovieCollection{}).Error; err != nil {
		return err
	}
	// 更新目标合集的电影数量
	return r.UpdateMediaCount(targetID)
}

// CleanupEmptyCollections 清理所有 media_count 为 0 的空壳合集
// 返回被清理的合集数量
func (r *MovieCollectionRepo) CleanupEmptyCollections() (int64, error) {
	// 先重新统计所有合集的实际电影数量（防止 media_count 字段不准确）
	var allColls []model.MovieCollection
	if err := r.db.Find(&allColls).Error; err != nil {
		return 0, err
	}
	for _, c := range allColls {
		r.UpdateMediaCount(c.ID)
	}

	// 删除实际无关联电影的空壳合集
	// 只清理旧版/手动空壳；元数据系列保留身份，避免被用户移除的关联在重建后加回。
	result := r.db.Where("media_count = 0 AND COALESCE(source, '') NOT IN ('tmdb', 'nfo_set', 'bangumi')").Delete(&model.MovieCollection{})
	return result.RowsAffected, result.Error
}

// FindDuplicateNames 查找所有存在重复的合集名称
func (r *MovieCollectionRepo) FindDuplicateNames() ([]string, error) {
	var names []string
	err := r.db.Model(&model.MovieCollection{}).
		Select("name").
		Where("COALESCE(source, '') = ''").
		Group("name").
		Having("COUNT(*) > 1").
		Pluck("name", &names).Error
	return names, err
}

// FindByTMDbCollID 根据 TMDb Collection ID 查找
func (r *MovieCollectionRepo) FindByTMDbCollID(tmdbCollID int) (*model.MovieCollection, error) {
	var coll model.MovieCollection
	err := r.db.Where("tmdb_coll_id = ?", tmdbCollID).First(&coll).Error
	return &coll, err
}

// List 分页获取合集列表（排除空壳合集）
func (r *MovieCollectionRepo) List(page, size int) ([]model.MovieCollection, int64, error) {
	return r.ListWithOptions(page, size, "created_desc", "", "")
}

// ListWithOptions 支持排序和来源筛选的分页查询
// sort: created_desc | created_asc | updated_desc | updated_asc | name_asc | name_desc | count_desc | count_asc
// autoFilter: "" 全部 | "true" 自动匹配 | "false" 手动创建
// libraryID: "" 全部 | 指定媒体库 ID（通过子查询关联 media 表筛选）
func (r *MovieCollectionRepo) ListWithOptions(page, size int, sort, autoFilter, libraryID string) ([]model.MovieCollection, int64, error) {
	var colls []model.MovieCollection
	var total int64

	query := r.collectionQuery().Model(&model.MovieCollection{}).Where("media_count > 0").Where(metadataThresholdSQL)
	if autoFilter == "true" {
		query = query.Where("auto_matched = ?", true)
	} else if autoFilter == "false" {
		query = query.Where("auto_matched = ?", false)
	}
	if libraryID != "" {
		query = query.Where("id IN (SELECT DISTINCT collection_id FROM media WHERE library_id = ? AND collection_id != '' AND collection_id IS NOT NULL)", libraryID)
	}

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	// 白名单映射：防止 SQL 注入
	orderExpr := "created_at DESC"
	switch sort {
	case "created_asc":
		orderExpr = "created_at ASC"
	case "updated_desc":
		orderExpr = "updated_at DESC"
	case "updated_asc":
		orderExpr = "updated_at ASC"
	case "name_asc":
		orderExpr = "name ASC"
	case "name_desc":
		orderExpr = "name DESC"
	case "count_desc":
		orderExpr = "media_count DESC"
	case "count_asc":
		orderExpr = "media_count ASC"
	case "created_desc":
		fallthrough
	default:
		orderExpr = "created_at DESC"
	}

	err := query.
		Order(orderExpr).
		Offset((page - 1) * size).Limit(size).
		Find(&colls).Error
	return colls, total, err
}

// ListAll 获取所有合集（用于后台管理）
func (r *MovieCollectionRepo) ListAll() ([]model.MovieCollection, error) {
	var colls []model.MovieCollection
	err := r.db.Order("name ASC").Find(&colls).Error
	return colls, err
}

// Delete 删除合集（不删除关联的电影，只清除关联关系）
func (r *MovieCollectionRepo) Delete(id string) error {
	// 先清除所有关联电影的 collection_id
	r.db.Model(&model.Media{}).Where("collection_id = ?", id).Updates(map[string]interface{}{"collection_id": "", "collection_origin": ""})
	return r.db.Delete(&model.MovieCollection{}, "id = ?", id).Error
}

// GetMediaByCollectionID 获取合集下的所有电影（按首映日期排序）
func (r *MovieCollectionRepo) GetMediaByCollectionID(collectionID string) ([]model.Media, error) {
	var media []model.Media
	err := r.mediaQuery().Where("collection_id = ?", collectionID).
		Order("CASE WHEN premiered != '' THEN 0 ELSE 1 END ASC, premiered ASC, year ASC, title ASC").
		Find(&media).Error
	return media, err
}

// FindCollectionByMediaID 根据媒体 ID 查找其所属的合集
func (r *MovieCollectionRepo) FindCollectionByMediaID(mediaID string) (*model.MovieCollection, error) {
	var media model.Media
	if err := r.mediaQuery().Select("collection_id").First(&media, "id = ?", mediaID).Error; err != nil {
		return nil, err
	}
	if media.CollectionID == "" {
		return nil, gorm.ErrRecordNotFound
	}
	return r.FindByIDWithMedia(media.CollectionID)
}

// UpdateMediaCount 更新合集的电影数量和年份范围
// media_count 按 version_group 去重（同一部电影的不同版本算 1 部），贴合前端"系列里有几部电影"的语义；
// file_count 为原始文件总数（每个版本各算一个）。
func (r *MovieCollectionRepo) UpdateMediaCount(collectionID string) error {
	var fileCount int64
	r.db.Model(&model.Media{}).Where("collection_id = ?", collectionID).Count(&fileCount)

	// 去重电影数：有 version_group 的按 version_group 聚合成 1 部；
	// 无 version_group（空字符串）的每条独立算 1 部，用 id 兜底保证互不合并。
	var movieCount int64
	r.db.Raw(`SELECT COUNT(DISTINCT CASE WHEN work_key IS NOT NULL AND work_key <> '' THEN work_key WHEN version_group IS NULL OR version_group = '' THEN id ELSE version_group END)
		FROM media WHERE collection_id = ? AND deleted_at IS NULL`, collectionID).Scan(&movieCount)

	// 计算年份范围
	yearRange := r.computeYearRange(collectionID)

	return r.db.Model(&model.MovieCollection{}).Where("id = ?", collectionID).
		Updates(map[string]interface{}{
			"media_count": movieCount,
			"file_count":  fileCount,
			"year_range":  yearRange,
		}).Error
}

// computeYearRange 根据合集中电影的年份计算年份范围
// 如果所有电影同年返回 "2020"，否则返回 "1991-1993"
func (r *MovieCollectionRepo) computeYearRange(collectionID string) string {
	var minYear, maxYear int
	// 使用 sql.NullInt64 兜底，避免合集内无有效年份数据时 Scan 失败
	row := r.db.Model(&model.Media{}).
		Where("collection_id = ? AND year > 0", collectionID).
		Select("MIN(year), MAX(year)").
		Row()
	if err := row.Scan(&minYear, &maxYear); err != nil {
		// 没有数据或 Scan 出错时，直接返回空字符串（不抛出异常，让上层使用默认值）
		return ""
	}

	if minYear == 0 && maxYear == 0 {
		return ""
	}
	if minYear == maxYear {
		return fmt.Sprintf("%d", minYear)
	}
	return fmt.Sprintf("%d-%d", minYear, maxYear)
}

// ListMoviesWithoutCollection 获取没有合集的电影列表（用于自动匹配）
func (r *MovieCollectionRepo) ListMoviesWithoutCollection() ([]model.Media, error) {
	// Auto-matching runs across libraries. Code-based works have their own
	// series and version bindings and must not join title-based collections.
	codeLibraries := r.db.Model(&model.Library{}).Select("id").Where("LOWER(TRIM(content_mode)) = ?", "jav")
	var media []model.Media
	err := r.db.Where("media_type = 'movie' AND (collection_id = '' OR collection_id IS NULL)").
		Where("library_id NOT IN (?)", codeLibraries).
		Where("title != ''").
		Order("title ASC").
		Find(&media).Error
	return media, err
}

// Search 搜索合集（排除空壳合集；limit <= 0 时不截断）
func (r *MovieCollectionRepo) Search(keyword string, limit int) ([]model.MovieCollection, error) {
	var colls []model.MovieCollection
	q := r.collectionQuery().Where("name LIKE ? AND media_count > 0", "%"+keyword+"%").Where(metadataThresholdSQL).
		Order("media_count DESC")
	if limit > 0 {
		q = q.Limit(limit)
	}
	err := q.Find(&colls).Error
	return colls, err
}

// ClearAutoMatchedAssociations 清除所有自动匹配合集的电影关联（将 collection_id 置空）
// 保留手动创建的合集（auto_matched = false）及其关联
func (r *MovieCollectionRepo) ClearAutoMatchedAssociations() (int64, error) {
	// 获取所有自动匹配的合集 ID
	var autoMatchedIDs []string
	if err := r.db.Model(&model.MovieCollection{}).
		Where("auto_matched = true AND COALESCE(source, '') = ''").
		Pluck("id", &autoMatchedIDs).Error; err != nil {
		return 0, err
	}

	if len(autoMatchedIDs) == 0 {
		return 0, nil
	}

	// 清除这些合集下电影的 collection_id
	result := r.db.Model(&model.Media{}).
		Where("collection_id IN ?", autoMatchedIDs).
		Update("collection_id", "")
	return result.RowsAffected, result.Error
}

// DeleteAutoMatchedCollections 删除所有自动匹配的合集记录
// 仅删除 auto_matched = true 的合集，保留手动创建的
func (r *MovieCollectionRepo) DeleteAutoMatchedCollections() (int64, error) {
	result := r.db.Where("auto_matched = true AND COALESCE(source, '') = ''").Delete(&model.MovieCollection{})
	return result.RowsAffected, result.Error
}

// ==================== 元数据系列：证据 / 身份 / 排除 ====================

// FindBySeriesKey 按外部系列身份查找合集。
func (r *MovieCollectionRepo) FindBySeriesKey(key string) (*model.MovieCollection, error) {
	var coll model.MovieCollection
	err := r.db.Where("series_key = ?", key).Order("created_at ASC").First(&coll).Error
	return &coll, err
}

// UpsertTMDbEvidence 只在刮削成功且返回了合集 ID 时调用；不会清除已有证据。
func (r *MovieCollectionRepo) UpsertTMDbEvidence(mediaID string, tmdbMovieID, collID int, collName string) error {
	if mediaID == "" || collID <= 0 || tmdbMovieID <= 0 {
		return nil
	}
	return r.mutateEvidence(mediaID, func(e *model.MediaSeriesEvidence) {
		e.TMDbMovieID, e.TMDbCollID, e.TMDbCollName = tmdbMovieID, collID, strings.TrimSpace(collName)
	})
}

// UpsertNFOEvidence 记录 NFO 的明确系列线索；空线索只标记 NFO 已读取，不会清除旧值。
func (r *MovieCollectionRepo) UpsertNFOEvidence(mediaID string, collID int, setName string) error {
	if mediaID == "" {
		return nil
	}
	return r.mutateEvidence(mediaID, func(e *model.MediaSeriesEvidence) {
		e.NFOChecked = true
		if collID > 0 {
			e.NFOCollID = collID
		}
		if n := strings.TrimSpace(setName); n != "" {
			e.NFOSetName = n
		}
	})
}

func (r *MovieCollectionRepo) mutateEvidence(mediaID string, fn func(*model.MediaSeriesEvidence)) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		var e model.MediaSeriesEvidence
		if err := tx.Limit(1).Find(&e, "media_id = ?", mediaID).Error; err != nil {
			return err
		}
		e.MediaID = mediaID
		fn(&e)
		e.UpdatedAt = time.Now()
		return tx.Save(&e).Error
	})
}

// SetEvidenceConflict 记录冲突说明（仅用于排查，不改变关系）。
func (r *MovieCollectionRepo) SetEvidenceConflict(mediaID, note string) {
	r.db.Model(&model.MediaSeriesEvidence{}).Where("media_id = ?", mediaID).Update("conflict_note", note)
}

// ListEvidence 返回所有证据。
func (r *MovieCollectionRepo) ListEvidence() ([]model.MediaSeriesEvidence, error) {
	var list []model.MediaSeriesEvidence
	err := r.db.Order("media_id ASC").Find(&list).Error
	return list, err
}

// ListMoviesNeedingNFOCheck 返回尚未读取过 NFO 的电影（跳过 JAV 库）。
func (r *MovieCollectionRepo) ListMoviesNeedingNFOCheck() ([]model.Media, error) {
	codeLibraries := r.db.Model(&model.Library{}).Select("id").Where("LOWER(TRIM(content_mode)) = ?", "jav")
	checked := r.db.Model(&model.MediaSeriesEvidence{}).Select("media_id").Where("nfo_checked = ?", true)
	var media []model.Media
	err := r.db.Select("id", "file_path", "library_id").
		Where("media_type = 'movie' AND file_path <> ''").
		Where("library_id NOT IN (?)", codeLibraries).
		Where("id NOT IN (?)", checked).Find(&media).Error
	return media, err
}

// ListMediaByIDs 取得归组所需的影片字段（已排除软删除）。
func (r *MovieCollectionRepo) ListMediaByIDs(ids []string) ([]model.Media, error) {
	var out []model.Media
	for i := 0; i < len(ids); i += 500 {
		end := i + 500
		if end > len(ids) {
			end = len(ids)
		}
		var part []model.Media
		// 不手写列名：Media.TMDbID 的实际列名由 gorm 命名策略决定（tm_db_id），整行读取最稳妥
		err := r.db.Where("id IN ? AND media_type = 'movie'", ids[i:end]).Find(&part).Error
		if err != nil {
			return nil, err
		}
		out = append(out, part...)
	}
	return out, nil
}

// JavLibraryIDs 返回按番号管理的库（不参与元数据归组）。
func (r *MovieCollectionRepo) JavLibraryIDs() map[string]bool {
	var ids []string
	r.db.Model(&model.Library{}).Where("LOWER(TRIM(content_mode)) = ?", "jav").Pluck("id", &ids)
	out := map[string]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out
}

// ListExclusions 返回 media_id|series_key 集合。
func (r *MovieCollectionRepo) ListExclusions() (map[string]bool, error) {
	var list []model.CollectionExclusion
	if err := r.db.Find(&list).Error; err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(list))
	for _, e := range list {
		out[e.MediaID+"|"+e.SeriesKey] = true
	}
	return out, nil
}

// AddExclusion 记录用户明确移除的关联（幂等）。
func (r *MovieCollectionRepo) AddExclusion(mediaID, seriesKey string) error {
	if mediaID == "" || seriesKey == "" {
		return nil
	}
	return r.db.Save(&model.CollectionExclusion{MediaID: mediaID, SeriesKey: seriesKey, CreatedAt: time.Now()}).Error
}

// RemoveExclusion 用户重新手动加入时撤销排除。
func (r *MovieCollectionRepo) RemoveExclusion(mediaID, seriesKey string) error {
	return r.db.Where("media_id = ? AND series_key = ?", mediaID, seriesKey).Delete(&model.CollectionExclusion{}).Error
}

// ==================== 作品关系（Bangumi） ====================

// UpsertSubjectRelations 保存一次成功抓取的结果；只新增/更新，绝不删除已有关系。
func (r *MovieCollectionRepo) UpsertSubjectRelations(subj model.WorkSubject, rels []model.WorkRelation) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		subj.FetchedAt = time.Now()
		if err := tx.Save(&subj).Error; err != nil {
			return err
		}
		for _, rel := range rels {
			rel.UpdatedAt = time.Now()
			if err := tx.Save(&rel).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *MovieCollectionRepo) ListRelations() ([]model.WorkRelation, error) {
	var out []model.WorkRelation
	err := r.db.Find(&out).Error
	return out, err
}

func (r *MovieCollectionRepo) ListSubjects() (map[int]model.WorkSubject, error) {
	var list []model.WorkSubject
	if err := r.db.Find(&list).Error; err != nil {
		return nil, err
	}
	out := make(map[int]model.WorkSubject, len(list))
	for _, s := range list {
		out[s.ID] = s
	}
	return out, nil
}

// ListBangumiWorks 返回带明确 Bangumi ID 的影片/分集（自身或所属剧集），以及相关剧集。
func (r *MovieCollectionRepo) ListBangumiWorks() ([]model.Media, map[string]model.Series, error) {
	var series []model.Series
	if err := r.db.Where("bangumi_id > 0").Find(&series).Error; err != nil {
		return nil, nil, err
	}
	seriesByID := make(map[string]model.Series, len(series))
	ids := make([]string, 0, len(series))
	for _, s := range series {
		seriesByID[s.ID] = s
		ids = append(ids, s.ID)
	}
	var media []model.Media
	q := r.db.Where("media_type IN ('movie', 'episode')")
	if len(ids) > 0 {
		q = q.Where("bangumi_id > 0 OR series_id IN ?", ids)
	} else {
		q = q.Where("bangumi_id > 0")
	}
	return media, seriesByID, q.Find(&media).Error
}

// ListEpisodicWorks 用于「建议」：没有 ID 的剧集 / 带集号的影片（只读）。
func (r *MovieCollectionRepo) ListSuggestionSources() ([]model.Media, map[string]model.Series, error) {
	var media []model.Media
	if err := r.db.Where("media_type IN ('movie','episode') AND (collection_id = '' OR collection_id IS NULL) AND (series_id <> '' OR episode_num > 0)").
		Limit(5000).Find(&media).Error; err != nil {
		return nil, nil, err
	}
	var series []model.Series
	r.db.Find(&series)
	m := make(map[string]model.Series, len(series))
	for _, s := range series {
		m[s.ID] = s
	}
	return media, m, nil
}

// ListMetadataMemberIDs 返回某合集中由元数据写入的成员。
func (r *MovieCollectionRepo) ListMetadataMemberIDs(collectionID string) ([]string, error) {
	var ids []string
	err := r.db.Model(&model.Media{}).Where("collection_id = ? AND collection_origin = ?", collectionID, model.CollectionOriginMetadata).Pluck("id", &ids).Error
	return ids, err
}
