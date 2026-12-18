package service

import (
	"fmt"
	"testing"
	"time"

	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestMixedListFilterNormalizesDefaultsAndYearRange(t *testing.T) {
	filter := (MixedListFilter{
		ContentType: "invalid",
		YearFrom:    2024,
		YearTo:      1990,
		Sort:        "unknown",
		Order:       "sideways",
	}).normalized()

	require.Equal(t, "all", filter.ContentType)
	require.Equal(t, 1990, filter.YearFrom)
	require.Equal(t, 2024, filter.YearTo)
	require.Equal(t, "added", filter.Sort)
	require.Equal(t, "desc", filter.Order)
}

func TestApplyMixedListFilterBeforePagination(t *testing.T) {
	older := time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC)
	newer := time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC)
	movie := model.Media{
		ID:        "movie-1",
		Title:     "星际远征",
		OrigTitle: "Interstellar Journey",
		Year:      2024,
		Genres:    "科幻,冒险",
		Rating:    8.7,
		CreatedAt: newer,
	}
	drama := model.Series{
		ID:        "series-1",
		Title:     "城市故事",
		Year:      2018,
		Genres:    "剧情",
		Rating:    9.1,
		CreatedAt: older,
	}
	items := []MixedItem{
		{Type: "series", Series: &drama},
		{Type: "movie", Media: &movie},
	}

	filtered := applyMixedListFilter(items, MixedListFilter{
		ContentType: "movie",
		Genre:       "科幻",
		Query:       "interstellar",
		YearFrom:    2020,
		Sort:        "rating",
		Order:       "desc",
	})

	require.Len(t, filtered, 1)
	require.Equal(t, "movie-1", filtered[0].Media.ID)
}

func TestApplyMixedListFilterSortsAcrossMoviesAndSeries(t *testing.T) {
	movie := model.Media{ID: "movie", Title: "Beta", Year: 2020, Rating: 7.5}
	series := model.Series{ID: "series", Title: "Alpha", Year: 2024, Rating: 9.0}
	items := []MixedItem{
		{Type: "movie", Media: &movie},
		{Type: "series", Series: &series},
	}

	byYear := applyMixedListFilter(items, MixedListFilter{Sort: "year", Order: "desc"})
	require.Equal(t, "series", byYear[0].Type)

	byTitle := applyMixedListFilter(items, MixedListFilter{Sort: "title", Order: "asc"})
	require.Equal(t, "series", byTitle[0].Type)

	byRating := applyMixedListFilter(items, MixedListFilter{Sort: "rating", Order: "desc"})
	require.Equal(t, "series", byRating[0].Type)
}

func TestCountMixedItemTypesUsesFilteredResult(t *testing.T) {
	movie := model.Media{ID: "movie", Title: "Movie"}
	series := model.Series{ID: "series", Title: "Series"}
	movieCount, seriesCount := countMixedItemTypes([]MixedItem{
		{Type: "movie", Media: &movie},
		{Type: "series", Series: &series},
	})

	require.Equal(t, 1, movieCount)
	require.Equal(t, 1, seriesCount)
}

func TestMixedYearSortLeavesUnknownLastInBothDirections(t *testing.T) {
	newMovie := model.Media{ID: "new", Title: "New", Year: 2025}
	unknownMovie := model.Media{ID: "unknown", Title: "A"}
	oldSeries := model.Series{ID: "old", Title: "Old", Year: 1958}
	invalidSeries := model.Series{ID: "invalid", Title: "B", Year: -1}
	items := []MixedItem{
		{Type: "movie", Media: &newMovie}, {Type: "movie", Media: &unknownMovie},
		{Type: "series", Series: &oldSeries}, {Type: "series", Series: &invalidSeries},
	}
	for _, tc := range []struct {
		order string
		years []int
	}{{"asc", []int{1958, 2025}}, {"desc", []int{2025, 1958}}} {
		t.Run(tc.order, func(t *testing.T) {
			rows := applyMixedListFilter(items, MixedListFilter{Sort: "year", Order: tc.order})
			var years []int
			for _, item := range rows {
				years = append(years, mixedItemYear(item))
			}
			require.Len(t, years, 4)
			require.Equal(t, tc.years, years[:2])
			require.ElementsMatch(t, []int{0, -1}, years[2:])
		})
	}
}

func TestLibraryMixedGlobalFiltersAndSeriesPagination(t *testing.T) {
	db := setupTestDB(t)
	movies := make([]model.Media, 0, 2010)
	for i := 0; i < 2004; i++ {
		id := fmt.Sprintf("movie-%04d", i)
		m := model.Media{ID: id, Title: id, LibraryID: "visible", FilePath: "/" + id, MediaType: "movie", Rating: 5, Year: 2020, Genres: "Action", Country: "US"}
		if i == 2001 {
			m.Title = "Rare Film"
			m.Overview = "unique phrase"
			m.Year = 1998
			m.Rating = 9
			m.Genres = "Drama, Adventure"
			m.Country = "HK"
			m.Num = "TEST-042"
		}
		movies = append(movies, m)
	}
	movies = append(movies, model.Media{ID: "private", Title: "Rare Film", Overview: "unique phrase", LibraryID: "private", FilePath: "/private-movie", MediaType: "movie", Rating: 9, Year: 1998, Genres: "Drama, Secret", Country: "HK"})
	require.NoError(t, db.CreateInBatches(&movies, 15).Error)
	for i := 0; i < 45; i++ {
		id := fmt.Sprintf("series-%03d", i)
		require.NoError(t, db.Create(&model.Series{ID: id, Title: id, EpisodeCount: 1, LibraryID: "visible", FolderPath: "/" + id}).Error)
	}
	scoped := repository.NewLibraryCatalog(db, []string{"visible"})
	// Use the ordinary series repo in this fixture so the zero-episode synthetic
	// shows need not be backfilled with a separate episode per row.
	repos := repository.NewRepositories(db)
	s := NewMediaService(scoped.Media, repos.Series, nil, nil, nil, nil, nil, zap.NewNop().Sugar())
	out, err := s.ListMixedFiltered(1, 30, MixedListFilter{LibraryID: "visible", Query: "unique phrase", Genres: "Drama,Adventure", Country: "HK", MinRating: 8, YearFrom: 1990, YearTo: 1999, IncludeFacets: true})
	require.NoError(t, err)
	require.EqualValues(t, 1, out.Total)
	require.Equal(t, "movie-2001", out.Items[0].Media.ID)
	require.Contains(t, out.Facets.Genres, "Action")
	require.NotContains(t, out.Facets.Genres, "Secret")
	require.Equal(t, 45, out.Facets.SeriesCount)
	res, err := s.ListMixedFiltered(2, 20, MixedListFilter{LibraryID: "visible", ContentType: "series", Sort: "title", Order: "asc", IncludeFacets: true})
	require.NoError(t, err)
	require.EqualValues(t, 45, res.Total)
	require.Len(t, res.Items, 20)
	require.Equal(t, "series-020", res.Items[0].Series.ID)
	code, err := s.ListMixedFiltered(1, 10, MixedListFilter{LibraryID: "visible", Query: "test042", IncludeFacets: true})
	require.NoError(t, err)
	require.Len(t, code.Items, 1)
	require.Equal(t, "movie-2001", code.Items[0].Media.ID)
	unfiltered, err := s.ListMixedFiltered(1, 30, MixedListFilter{LibraryID: "visible", IncludeFacets: true})
	require.NoError(t, err)
	require.EqualValues(t, 2049, unfiltered.Total)
	require.Len(t, unfiltered.Items, 30)
	empty, err := s.ListMixedFiltered(1<<30, 30, MixedListFilter{LibraryID: "visible", IncludeFacets: true})
	require.NoError(t, err)
	require.Empty(t, empty.Items)
	require.EqualValues(t, 2049, empty.Total)
	scopedService := NewMediaService(scoped.Media, scoped.Series, nil, nil, nil, nil, nil, zap.NewNop().Sugar())
	result, err := scopedService.ListMixedFiltered(1, 30, MixedListFilter{Query: "unique phrase", Genres: "Drama,Adventure", Country: "HK", MinRating: 8, IncludeFacets: true})
	require.NoError(t, err)
	require.EqualValues(t, 1, result.Total)
	require.Equal(t, "movie-2001", result.Items[0].Media.ID)
	require.NotContains(t, result.Facets.Genres, "Secret")

}

func TestMixedRelevancePrioritizesExactNumberAndTitle(t *testing.T) {
	items := []MixedItem{
		{Type: "movie", Media: &model.Media{ID: "code", Title: "Release Title", Num: "AB-123"}},
		{Type: "movie", Media: &model.Media{ID: "prefix", Title: "AB123 Adventures", Rating: 10}},
		{Type: "series", Series: &model.Series{ID: "exact", Title: "AB123", Rating: 1}},
	}
	out := applyMixedListFilter(items, MixedListFilter{Query: "ab123", Sort: "relevance"})
	require.Len(t, out, 3)
	require.Equal(t, "movie:code", mixedItemID(out[0]))
	require.Equal(t, "series:exact", mixedItemID(out[1]))
}

func TestMixedCatalogKeepsIndependentSeriesWithSameTitle(t *testing.T) {
	db := setupTestDB(t)
	shows := []model.Series{
		{ID: "original", LibraryID: "visible", Title: "Example Show", Year: 1995, TMDbID: 1, EpisodeCount: 2, Genres: "Drama", FolderPath: "/original"},
		{ID: "remake", LibraryID: "visible", Title: "Example Show", Year: 2025, TMDbID: 2, EpisodeCount: 1, Genres: "Adventure", FolderPath: "/remake"},
		{ID: "season2", LibraryID: "visible", Title: "Example Show Season 2", Year: 2001, EpisodeCount: 1, FolderPath: "/season2"},
		{ID: "private-show", LibraryID: "hidden", Title: "Example Show", Year: 2026, EpisodeCount: 1, Genres: "Hidden", FolderPath: "/private-show"},
	}
	for _, show := range shows {
		require.NoError(t, db.Create(&show).Error)
		for ep := 1; ep <= show.EpisodeCount; ep++ {
			id := fmt.Sprintf("%s-ep-%d", show.ID, ep)
			require.NoError(t, db.Create(&model.Media{ID: id, Title: id, FilePath: "/" + id, LibraryID: show.LibraryID,
				MediaType: "episode", SeriesID: show.ID, SeasonNum: 1, EpisodeNum: ep}).Error)
		}
	}
	scope := repository.NewLibraryCatalog(db, []string{"visible"})
	s := NewMediaService(scope.Media, scope.Series, nil, nil, nil, nil, nil, zap.NewNop().Sugar())
	details := NewSeriesService(scope.Series, scope.Media, zap.NewNop().Sugar())
	for _, facets := range []bool{true, false} {
		for _, libraryID := range []string{"", "visible"} {
			filter := MixedListFilter{LibraryID: libraryID, ContentType: "series", Sort: "year", Order: "asc", IncludeFacets: facets}
			for i, id := range []string{"original", "season2", "remake"} {
				result, err := s.ListMixedFiltered(i+1, 1, filter)
				require.NoError(t, err)
				require.EqualValues(t, 3, result.Total)
				require.Equal(t, 3, result.SeriesCount)
				require.Len(t, result.Items, 1)
				row := result.Items[0].Series
				require.NotNil(t, row)
				require.Equal(t, id, row.ID)
				detail, err := details.GetSeriesDetail(id)
				require.NoError(t, err)
				require.Len(t, detail.Episodes, row.EpisodeCount)
			}
			filter.YearFrom = 2025
			filter.Genres = "Adventure"
			result, err := s.ListMixedFiltered(1, 20, filter)
			require.NoError(t, err)
			require.EqualValues(t, 1, result.Total)
			require.Equal(t, "remake", result.Items[0].Series.ID)
			if facets {
				require.NotContains(t, result.Facets.Genres, "Hidden")
			}
		}
	}
}
