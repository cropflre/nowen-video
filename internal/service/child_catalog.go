package service

import (
	"context"
	"strings"

	"github.com/nowen-video/nowen-video/internal/model"
	"gorm.io/gorm"
)

// ChildCatalog is a query boundary: visibility is applied before counting,
// ordering or pagination. Adult requests continue through the ordinary services.
type ChildCatalog struct{ db *gorm.DB }
type ChildPolicy struct {
	UserID    string
	ChildMode bool
	Libraries []string
	Ratings   []string
}

func NewChildCatalog(db *gorm.DB) *ChildCatalog { return &ChildCatalog{db: db} }
func (s *ChildCatalog) WithContext(ctx context.Context) *ChildCatalog {
	return NewChildCatalog(s.db.WithContext(ctx))
}
func (s *ChildCatalog) Policy(userID string) (ChildPolicy, error) {
	p := ChildPolicy{UserID: userID}
	var permission struct {
		Role             string
		ChildMode        bool
		AllowedLibraries string
		MaxRatingLevel   string
	}
	err := s.db.Model(&model.User{}).
		Select("users.role, users.child_mode, p.allowed_libraries, p.max_rating_level").
		Joins("LEFT JOIN user_permissions p ON p.user_id = users.id").
		Where("users.id = ?", userID).Take(&permission).Error
	if err != nil {
		return p, err
	}
	p.ChildMode = permission.ChildMode
	if permission.Role == "admin" {
		if p.ChildMode {
			return p, ErrForbidden
		}
		return p, nil
	}
	p.Libraries = libraryIDs(permission.AllowedLibraries)
	if !p.ChildMode {
		// 普通账号“全部库”默认值（AllowedLibraries==""）绝不能隐式包含私密库或番号库。
		// 仅当系统存在私密库/番号库且该用户未显式配置允许列表时，收缩为所有非私密库列表；
		// 若用户已获显式库授权（AllowedLibraries!=""），则遵循显式白名单。
		if p.Libraries == nil {
			var privateCount int64
			if err := s.db.Model(&model.Library{}).
				Where("is_private = ? OR LOWER(TRIM(content_mode)) = ?", true, "jav").
				Count(&privateCount).Error; err != nil {
				return p, err
			}
			if privateCount > 0 {
				publicIDs := []string{}
				if err := s.db.Model(&model.Library{}).
					Where("is_private = ? AND LOWER(TRIM(COALESCE(content_mode, 'standard'))) <> ?", false, "jav").
					Pluck("id", &publicIDs).Error; err != nil {
					return p, err
				}
				p.Libraries = publicIDs
			}
		}
		return p, nil
	}
	// 儿童账号硬隔离：无论 AllowedLibraries 是否误勾选，始终剔除私密库、番号库和允许成人内容的库。
	if len(p.Libraries) > 0 {
		safeIDs := []string{}
		if err := s.db.Model(&model.Library{}).
			Where("id IN ?", p.Libraries).
			Where("is_private = ? AND LOWER(TRIM(COALESCE(content_mode, 'standard'))) <> ? AND allow_adult_content = ?", false, "jav", false).
			Pluck("id", &safeIDs).Error; err != nil {
			return p, err
		}
		p.Libraries = safeIDs
	}
	max, ok := ratingLevels[permission.MaxRatingLevel]
	if !ok || max > ratingLevels["PG-13"] {
		return p, nil
	}
	for _, rating := range []string{"G", "PG", "PG-13"} {
		if ratingLevels[rating] <= max {
			p.Ratings = append(p.Ratings, rating)
		}
	}
	return p, nil
}
func (s *ChildCatalog) SeriesQuery(p ChildPolicy) *gorm.DB {
	q := s.db.Model(&model.Series{})
	if len(p.Libraries) == 0 || len(p.Ratings) == 0 {
		return q.Where("1 = 0")
	}
	// A show's artwork and synopsis are shared by every episode. Expose the show
	// only after all current episodes have been reviewed, including library scope.
	return q.Where("series.library_id IN ?", p.Libraries).
		Where("EXISTS (SELECT 1 FROM media m WHERE m.series_id = series.id AND m.deleted_at IS NULL)").
		Where(`NOT EXISTS (SELECT 1 FROM media m WHERE m.series_id = series.id AND m.deleted_at IS NULL AND
   (m.library_id NOT IN ? OR NOT EXISTS (SELECT 1 FROM content_ratings cr WHERE cr.media_id = m.id AND cr.level IN ?)))`, p.Libraries, p.Ratings)
}
func (s *ChildCatalog) MediaQuery(p ChildPolicy) *gorm.DB {
	q := s.db.Model(&model.Media{})
	if len(p.Libraries) == 0 || len(p.Ratings) == 0 {
		return q.Where("1 = 0")
	}
	return q.Where("media.library_id IN ?", p.Libraries).
		Where("media.id IN (?)", s.db.Model(&model.ContentRating{}).Select("media_id").Where("level IN ?", p.Ratings)).
		Where("media.media_type <> ? OR media.series_id IN (?)", "episode", s.SeriesQuery(p).Select("series.id"))
}
func (s *ChildCatalog) CheckMedia(p ChildPolicy, id string) error {
	var count int64
	if err := s.MediaQuery(p).Where("media.id = ?", id).Count(&count).Error; err != nil {
		return err
	}
	if count != 1 {
		return ErrContentRestricted
	}
	return nil
}
func (s *ChildCatalog) CheckSeries(p ChildPolicy, id string) error {
	var count int64
	if err := s.SeriesQuery(p).Where("series.id = ?", id).Count(&count).Error; err != nil {
		return err
	}
	if count != 1 {
		return ErrContentRestricted
	}
	return nil
}

type ChildCatalogFilter struct {
	Query, LibraryID, Genre, Type, Sort, Order string
	YearMin, YearMax                           int
	MinRating                                  float64
	Genres, Country                            string
	IncludeFacets                              bool
}

func childFilter(q *gorm.DB, table string, f ChildCatalogFilter) *gorm.DB {
	if f.LibraryID != "" {
		q = q.Where(table+".library_id = ?", f.LibraryID)
	}
	if keyword := strings.TrimSpace(f.Query); keyword != "" {
		match := "instr(lower(coalesce(" + table + ".title,'')), ?) > 0 OR instr(lower(coalesce(" + table + ".orig_title,'')), ?) > 0 OR instr(lower(coalesce(" + table + ".overview,'')), ?) > 0"
		keyword = strings.ToLower(keyword)
		params := []interface{}{keyword, keyword, keyword}
		if table == "media" {
			if compact := strings.NewReplacer("-", "", "_", "", " ", "").Replace(keyword); compact != "" {
				match += " OR instr(replace(replace(replace(lower(coalesce(media.num,'')), '-', ''), '_', ''), ' ', ''), ?) > 0"
				params = append(params, compact)
			}
		}
		if f.Sort == "relevance" {
			match += " OR instr(lower(coalesce(" + table + ".genres,'')), ?) > 0"
			params = append(params, keyword)
		}
		q = q.Where("("+match+")", params...)
	}
	for _, g := range splitMixedFacet(f.Genres) {
		q = childExactFacet(q, table+".genres", g)
	}
	if f.Country != "" {
		q = childExactFacet(q, table+".country", f.Country)
	}
	if f.YearMin > 0 || f.YearMax > 0 {
		q = q.Where(table + ".year > 0")
	}
	if f.Genre != "" {
		q = q.Where(table+".genres LIKE ?", "%"+f.Genre+"%")
	}
	if f.YearMin > 0 {
		q = q.Where(table+".year >= ?", f.YearMin)
	}
	if f.YearMax > 0 {
		q = q.Where(table+".year <= ?", f.YearMax)
	}
	if f.MinRating > 0 {
		q = q.Where(table+".rating >= ?", f.MinRating)
	}
	return q
}
func childExactFacet(q *gorm.DB, column, value string) *gorm.DB {
	// json_quote escapes embedded quotes before commas become array separators.
	return q.Where("EXISTS (SELECT 1 FROM json_each('[' || replace(json_quote(coalesce("+column+", '')), ',', char(34) || ',' || char(34)) || ']') AS facet WHERE lower(trim(facet.value)) = ?)", strings.ToLower(value))
}
func childSort(f ChildCatalogFilter, prefix string) string {
	field := "created_at"
	switch f.Sort {
	case "title", "title_asc":
		field = "title"
	case "year", "year_desc", "year_asc":
		field = "year"
	case "rating", "rating_desc":
		field = "rating"
	}
	direction := "DESC"
	if f.Order == "asc" || strings.HasSuffix(f.Sort, "_asc") {
		direction = "ASC"
	}
	order := prefix + field + " " + direction + ", " + prefix + "id ASC"
	if field == "year" {
		order = "CASE WHEN " + prefix + "year > 0 THEN 0 ELSE 1 END ASC, " + order
	}
	return order
}
func (s *ChildCatalog) Media(p ChildPolicy, f ChildCatalogFilter, page, size int) ([]model.Media, int64, error) {
	q := childFilter(s.MediaQuery(p), "media", f)
	if f.Type == "movie" {
		q = q.Where("media.media_type <> ?", "episode")
	}
	if f.Type == "episode" {
		q = q.Where("media.media_type = ?", "episode")
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	items := []model.Media{}
	err := q.Order(childSort(f, "media.")).Limit(size).Offset((page - 1) * size).Preload("Series").Find(&items).Error
	return items, total, err
}
func (s *ChildCatalog) Series(p ChildPolicy, f ChildCatalogFilter, page, size int) ([]model.Series, int64, error) {
	q := childFilter(s.SeriesQuery(p), "series", f)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	items := []model.Series{}
	err := q.Order(childSort(f, "series.")).Limit(size).Offset((page - 1) * size).Find(&items).Error
	return items, total, err
}
func (s *ChildCatalog) Mixed(p ChildPolicy, f ChildCatalogFilter, page, size int) (*MixedListResult, error) {
	movies := childFilter(s.MediaQuery(p), "media", f).Where("media.media_type <> ?", "episode")
	shows := childFilter(s.SeriesQuery(p), "series", f)
	if f.Type == "series" || f.Type == "episode" {
		movies = movies.Where("1 = 0")
	}
	if f.Type == "movie" {
		shows = shows.Where("1 = 0")
	}
	var movieCount, seriesCount int64
	if err := movies.Count(&movieCount).Error; err != nil {
		return nil, err
	}
	if err := shows.Count(&seriesCount).Error; err != nil {
		return nil, err
	}
	projection := "id,title,year,rating,created_at"
	rows := []struct {
		ID   string
		Kind string
	}{}
	movieProjection, showProjection := projection+", 'movie' AS kind", projection+", 'series' AS kind"
	var movieArgs, showArgs []interface{}
	order := childSort(f, "catalog.")
	if f.Sort == "relevance" {
		q := strings.ToLower(strings.TrimSpace(f.Query))
		rank := " CASE WHEN lower(trim(coalesce(title,''))) = ? THEN 100 WHEN lower(trim(coalesce(orig_title,''))) = ? THEN 95" +
			" WHEN instr(lower(coalesce(title,'')),?) = 1 THEN 85 WHEN instr(lower(coalesce(orig_title,'')),?) = 1 THEN 80" +
			" WHEN instr(lower(coalesce(title,'')),?) > 0 THEN 70 WHEN instr(lower(coalesce(orig_title,'')),?) > 0 THEN 65" +
			" WHEN instr(lower(coalesce(genres,'')),?) > 0 THEN 40 ELSE 25 END AS relevance"
		rankArgs := []interface{}{q, q, q, q, q, q, q}
		showProjection += "," + rank
		showArgs = rankArgs
		if code := mixedCodeCleaner.Replace(q); code != "" {
			movieProjection += "," + strings.Replace(rank, "CASE WHEN", "CASE WHEN replace(replace(replace(lower(coalesce(num,'')), '-', ''),'_', ''),' ', '') = ? THEN 120 WHEN", 1)
			movieArgs = append([]interface{}{code}, rankArgs...)
		} else {
			movieProjection += "," + rank
			movieArgs = rankArgs
		}
		order = "catalog.relevance DESC, catalog.rating DESC, catalog.created_at DESC, catalog.kind ASC, catalog.id ASC"
	}
	err := s.db.Table("(? UNION ALL ?) AS catalog", movies.Select(movieProjection, movieArgs...), shows.Select(showProjection, showArgs...)).
		Order(order).Limit(size).Offset((page - 1) * size).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	result := &MixedListResult{Items: []MixedItem{}, Total: movieCount + seriesCount, MovieCount: int(movieCount), SeriesCount: int(seriesCount)}
	if f.IncludeFacets {
		raw := ChildCatalogFilter{LibraryID: f.LibraryID}
		visibleMovies := childFilter(s.MediaQuery(p), "media", raw).Where("media.media_type <> ?", "episode")
		visibleShows := childFilter(s.SeriesQuery(p), "series", raw)
		var moviesN, showsN int64
		if err := visibleMovies.Count(&moviesN).Error; err != nil {
			return nil, err
		}
		if err := visibleShows.Count(&showsN).Error; err != nil {
			return nil, err
		}
		var movieFacets, showFacets []mixedFacetRow
		if err := visibleMovies.Distinct("media.genres, media.country").Scan(&movieFacets).Error; err != nil {
			return nil, err
		}
		if err := visibleShows.Distinct("series.genres, series.country").Scan(&showFacets).Error; err != nil {
			return nil, err
		}
		result.Facets = mixedFacets(append(movieFacets, showFacets...), int(moviesN+showsN), int(showsN))
	}
	movieIDs, seriesIDs := []string{}, []string{}
	for _, row := range rows {
		if row.Kind == "movie" {
			movieIDs = append(movieIDs, row.ID)
		} else {
			seriesIDs = append(seriesIDs, row.ID)
		}
	}
	media := []model.Media{}
	series := []model.Series{}
	if len(movieIDs) > 0 {
		if err := s.MediaQuery(p).Where("media.id IN ?", movieIDs).Find(&media).Error; err != nil {
			return nil, err
		}
	}
	if len(seriesIDs) > 0 {
		if err := s.SeriesQuery(p).Where("series.id IN ?", seriesIDs).Find(&series).Error; err != nil {
			return nil, err
		}
	}
	mediaMap := map[string]*model.Media{}
	seriesMap := map[string]*model.Series{}
	for i := range media {
		mediaMap[media[i].ID] = &media[i]
	}
	for i := range series {
		seriesMap[series[i].ID] = &series[i]
	}
	for _, row := range rows {
		if row.Kind == "movie" {
			if m := mediaMap[row.ID]; m != nil {
				result.Items = append(result.Items, MixedItem{Type: "movie", Media: m})
			}
		} else if show := seriesMap[row.ID]; show != nil {
			result.Items = append(result.Items, MixedItem{Type: "series", Series: show})
		}
	}
	return result, nil
}
func (s *ChildCatalog) Libraries(p ChildPolicy) ([]model.Library, error) {
	items := []model.Library{}
	if len(p.Libraries) == 0 {
		return items, nil
	}
	err := s.db.Where("id IN ?", p.Libraries).
		Where("is_private = ? AND LOWER(TRIM(COALESCE(content_mode, 'standard'))) <> ? AND allow_adult_content = ?", false, "jav", false).
		Find(&items).Error
	return items, err
}
func (s *ChildCatalog) History(p ChildPolicy, continuing bool, page, size int) ([]model.WatchHistory, int64, error) {
	q := s.db.Model(&model.WatchHistory{}).Where("user_id = ? AND media_id IN (?)", p.UserID, s.MediaQuery(p).Select("media.id"))
	if continuing {
		q = q.Where("completed = ? AND position > 0", false)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	items := []model.WatchHistory{}
	err := q.Order("updated_at DESC, id ASC").Limit(size).Offset((page - 1) * size).Preload("Media").Preload("Media.Series").Find(&items).Error
	return items, total, err
}
func (s *ChildCatalog) Favorites(p ChildPolicy, page, size int) ([]model.Favorite, int64, error) {
	q := s.db.Model(&model.Favorite{}).Where("user_id = ? AND media_id IN (?)", p.UserID, s.MediaQuery(p).Select("media.id"))
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	items := []model.Favorite{}
	err := q.Order("created_at DESC, id ASC").Limit(size).Offset((page - 1) * size).Preload("Media").Preload("Media.Series").Find(&items).Error
	return items, total, err
}
