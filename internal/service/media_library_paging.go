package service

import (
	"encoding/json"

	"github.com/nowen-video/nowen-video/internal/model"
	"gorm.io/gorm"
)

// listLibraryMixedSQL keeps the request-scoped repositories as the only row
// sources. SQL filters and pages catalog rows before hydrating either type.
// Each series ID leads to its own episodes; identical titles must not hide
// another series or inflate the episode count on the surviving card.
func (s *MediaService) listLibraryMixedSQL(page, size int, filter MixedListFilter) (*MixedListResult, error) {
	movieBase := s.mediaRepo.NonEpisodeCatalogQuery(filter.LibraryID)
	seriesBase := s.seriesRepo.CatalogQuery(filter.LibraryID)

	var allMovies, allShows int64
	if err := movieBase.Count(&allMovies).Error; err != nil {
		return nil, err
	}
	if err := seriesBase.Count(&allShows).Error; err != nil {
		return nil, err
	}
	var movieFacets, showFacets []mixedFacetRow
	if err := movieBase.Distinct("media.genres, media.country").Scan(&movieFacets).Error; err != nil {
		return nil, err
	}
	if err := seriesBase.Distinct("series.genres, series.country").Scan(&showFacets).Error; err != nil {
		return nil, err
	}

	f := ChildCatalogFilter{
		Query: filter.Query, Genre: filter.Genre, Genres: filter.Genres, Country: filter.Country,
		YearMin: filter.YearFrom, YearMax: filter.YearTo, MinRating: filter.MinRating,
		Sort: filter.Sort, Order: filter.Order,
	}
	movies := childFilter(movieBase, "media", f).Session(&gorm.Session{})
	series := childFilter(seriesBase, "series", f).Session(&gorm.Session{})
	if filter.ContentType == "series" {
		movies = movies.Where("1 = 0").Session(&gorm.Session{})
	}
	if filter.ContentType == "movie" {
		series = series.Where("1 = 0").Session(&gorm.Session{})
	}
	var movieCount, seriesCount int64
	if err := movies.Count(&movieCount).Error; err != nil {
		return nil, err
	}
	if err := series.Count(&seriesCount).Error; err != nil {
		return nil, err
	}
	result := &MixedListResult{
		Items: []MixedItem{}, Total: movieCount + seriesCount, MovieCount: int(movieCount),
		SeriesCount: int(seriesCount), Facets: mixedFacets(append(movieFacets, showFacets...), int(allMovies+allShows), int(allShows)),
	}
	if int64(page-1) > result.Total/int64(size) || int64(page-1)*int64(size) >= result.Total {
		return result, nil
	}

	rows := []struct{ ID, Kind string }{}
	const projection = "id, title, year, rating, created_at"
	// The union's outer query has no catalog columns of its own. Both inner
	// queries (and movie hydration below) retain every permission predicate.
	db := s.mediaRepo.DB().Session(&gorm.Session{NewDB: true})
	if err := db.Table("(? UNION ALL ?) AS catalog",
		movies.Select(projection+", 'movie' AS kind"),
		series.Select(projection+", 'series' AS kind")).
		Order(libraryMixedOrder(filter)).Limit(size).Offset((page - 1) * size).Scan(&rows).Error; err != nil {
		return nil, err
	}

	movieIDs, seriesIDs := []string{}, []string{}
	for _, row := range rows {
		if row.Kind == "movie" {
			movieIDs = append(movieIDs, row.ID)
		} else {
			seriesIDs = append(seriesIDs, row.ID)
		}
	}
	movieByID := map[string]*model.Media{}
	if len(movieIDs) > 0 {
		var hydrated []model.Media
		if err := movieBase.Where("media.id IN ?", movieIDs).Find(&hydrated).Error; err != nil {
			return nil, err
		}
		for i := range hydrated {
			movieByID[hydrated[i].ID] = &hydrated[i]
		}
	}
	showByID := map[string]*model.Series{}
	if len(seriesIDs) > 0 {
		var hydrated []model.Series
		ids, _ := json.Marshal(seriesIDs) // []string is always serializable.
		if err := seriesBase.Where("series.id IN (SELECT value FROM json_each(?))", string(ids)).Find(&hydrated).Error; err != nil {
			return nil, err
		}
		for i := range hydrated {
			showByID[hydrated[i].ID] = &hydrated[i]
		}
	}
	for _, row := range rows {
		if row.Kind == "movie" {
			if movie := movieByID[row.ID]; movie != nil {
				result.Items = append(result.Items, MixedItem{Type: "movie", Media: movie})
			}
		} else if show := showByID[row.ID]; show != nil {
			result.Items = append(result.Items, MixedItem{Type: "series", Series: show})
		}
	}
	return result, nil
}

func libraryMixedOrder(f MixedListFilter) string {
	dir := " DESC"
	if f.Order == "asc" {
		dir = " ASC"
	}
	var field string
	switch f.Sort {
	case "year":
		field = "CASE WHEN catalog.year > 0 THEN 0 ELSE 1 END ASC, coalesce(catalog.year, 0)"
	case "rating":
		field = "coalesce(catalog.rating, 0)"
	case "title":
		field = "lower(catalog.title)"
	default:
		field = "catalog.created_at"
	}
	return field + dir + ", lower(catalog.title)" + dir + ", catalog.kind ASC, catalog.id ASC"
}
