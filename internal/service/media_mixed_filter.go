package service

import (
	"sort"
	"strings"
	"time"

	"github.com/nowen-video/nowen-video/internal/model"
)

// MixedListFilter 描述电影与剧集合集混合列表的稳定筛选和排序条件。
// 默认值与历史 ListMixed 行为一致：全部类型、按新增时间倒序。
type MixedListFilter struct {
	LibraryID     string
	ContentType   string
	Genre         string
	Genres        string
	Country       string
	MinRating     float64
	IncludeFacets bool
	Query         string
	YearFrom      int
	YearTo        int
	Sort          string
	Order         string
}

func (f MixedListFilter) normalized() MixedListFilter {
	f.LibraryID = strings.TrimSpace(f.LibraryID)
	f.ContentType = strings.ToLower(strings.TrimSpace(f.ContentType))
	switch f.ContentType {
	case "movie", "series":
	default:
		f.ContentType = "all"
	}
	f.Genre = strings.TrimSpace(f.Genre)
	f.Query = strings.TrimSpace(f.Query)
	f.Sort = strings.ToLower(strings.TrimSpace(f.Sort))
	switch f.Sort {
	case "title", "year", "rating", "relevance":
	default:
		f.Sort = "added"
	}
	f.Order = strings.ToLower(strings.TrimSpace(f.Order))
	if f.Order != "asc" {
		f.Order = "desc"
	}
	if f.YearFrom < 0 {
		f.YearFrom = 0
	}
	if f.YearTo < 0 {
		f.YearTo = 0
	}
	if f.YearFrom > 0 && f.YearTo > 0 && f.YearFrom > f.YearTo {
		f.YearFrom, f.YearTo = f.YearTo, f.YearFrom
	}
	return f
}

// ListMixedFiltered 返回服务端稳定分页的混合媒体列表。
// 筛选和排序必须在分页前执行，否则客户端翻页时会出现重复、漏项或空页。
func (s *MediaService) ListMixedFiltered(page, size int, rawFilter MixedListFilter) (*MixedListResult, error) {
	filter := rawFilter.normalized()
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 2000 {
		size = 20
	}

	// Only the library view opts into this path; older global clients retain
	// their previous contract and relevance ranking.
	if filter.IncludeFacets && filter.Sort != "relevance" {
		return s.listLibraryMixedSQL(page, size, filter)
	}

	movies, err := s.mediaRepo.RecentNonEpisodeAll(filter.LibraryID)
	if err != nil {
		return nil, err
	}
	seriesList, err := s.seriesRepo.ListAll(filter.LibraryID)
	if err != nil {
		return nil, err
	}

	items := make([]MixedItem, 0, len(movies)+len(seriesList))
	for i := range movies {
		items = append(items, MixedItem{Type: "movie", Media: &movies[i]})
	}
	for i := range seriesList {
		items = append(items, MixedItem{Type: "series", Series: &seriesList[i]})
	}

	var facets *MixedListFacets
	if filter.IncludeFacets {
		rows := make([]mixedFacetRow, 0, len(items))
		for _, item := range items {
			rows = append(rows, mixedFacetRow{Genres: mixedItemGenres(item), Country: mixedItemCountry(item)})
		}
		facets = mixedFacets(rows, len(items), len(seriesList))
	}
	items = applyMixedListFilter(items, filter)
	movieCount, seriesCount := countMixedItemTypes(items)
	total := int64(len(items))
	if page-1 > len(items)/size {
		return &MixedListResult{Items: []MixedItem{}, Total: total, MovieCount: movieCount, SeriesCount: seriesCount,
			Facets: facets}, nil
	}
	start := (page - 1) * size
	if start >= len(items) {
		return &MixedListResult{
			Items:       []MixedItem{},
			Total:       total,
			MovieCount:  movieCount,
			SeriesCount: seriesCount,
			Facets:      facets,
		}, nil
	}
	end := start + size
	if end > len(items) {
		end = len(items)
	}
	return &MixedListResult{
		Items:       items[start:end],
		Total:       total,
		MovieCount:  movieCount,
		SeriesCount: seriesCount,
		Facets:      facets,
	}, nil
}

func applyMixedListFilter(items []MixedItem, rawFilter MixedListFilter) []MixedItem {
	filter := rawFilter.normalized()
	filtered := make([]MixedItem, 0, len(items))
	for _, item := range items {
		if !mixedItemMatches(item, filter) {
			continue
		}
		filtered = append(filtered, item)
	}
	sortMixedItemsWithFilter(filtered, filter)
	return filtered
}

func mixedItemMatches(item MixedItem, filter MixedListFilter) bool {
	if filter.ContentType != "all" && item.Type != filter.ContentType {
		return false
	}
	year := mixedItemYear(item)
	if (filter.YearFrom > 0 || filter.YearTo > 0) && year <= 0 {
		return false
	}
	if filter.YearFrom > 0 && year < filter.YearFrom {
		return false
	}
	if filter.YearTo > 0 && year > filter.YearTo {
		return false
	}
	if filter.Genre != "" && !containsFold(mixedItemGenres(item), filter.Genre) {
		return false
	}
	for _, genre := range splitMixedFacet(filter.Genres) {
		if !hasMixedFacet(mixedItemGenres(item), genre) {
			return false
		}
	}
	if filter.Country != "" && !hasMixedFacet(mixedItemCountry(item), filter.Country) {
		return false
	}
	if filter.MinRating > 0 && mixedItemRating(item) < filter.MinRating {
		return false
	}
	if filter.Query != "" {
		if containsFold(mixedItemTitle(item)+" "+mixedItemOriginalTitle(item), filter.Query) || containsFold(mixedItemOverview(item), filter.Query) || (filter.Sort == "relevance" && containsFold(mixedItemGenres(item), filter.Query)) {
			return true
		}
		if item.Media != nil {
			compact := mixedCodeCleaner
			if code := compact.Replace(filter.Query); code != "" && containsFold(compact.Replace(item.Media.Num), code) {
				return true
			}
		}
		return false
	}
	return true
}

func sortMixedItemsWithFilter(items []MixedItem, filter MixedListFilter) {
	descending := filter.Order == "desc"
	var scores map[string]int
	if filter.Sort == "relevance" {
		scores = make(map[string]int, len(items))
		for _, item := range items {
			scores[mixedItemID(item)] = mixedRelevance(item, filter.Query)
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if scores != nil {
			left, right := items[i], items[j]
			if a, b := scores[mixedItemID(left)], scores[mixedItemID(right)]; a != b {
				return a > b
			}
			if r := compareFloat(mixedItemRating(left), mixedItemRating(right)); r != 0 {
				return r > 0
			}
			if d := compareTime(mixedItemCreatedAt(left), mixedItemCreatedAt(right)); d != 0 {
				return d > 0
			}
			return mixedItemID(left) < mixedItemID(right)
		}
		if filter.Sort == "year" {
			leftKnown := mixedItemYear(items[i]) > 0
			rightKnown := mixedItemYear(items[j]) > 0
			if leftKnown != rightKnown {
				return leftKnown
			}
		}
		comparison := compareMixedItems(items[i], items[j], filter.Sort)
		if comparison == 0 {
			comparison = strings.Compare(
				strings.ToLower(mixedItemTitle(items[i])),
				strings.ToLower(mixedItemTitle(items[j])),
			)
		}
		if comparison == 0 {
			return mixedItemID(items[i]) < mixedItemID(items[j])
		}
		if descending {
			return comparison > 0
		}
		return comparison < 0
	})
}

var mixedCodeCleaner = strings.NewReplacer("-", "", "_", "", " ", "")

func mixedItemID(item MixedItem) string {
	if item.Media != nil {
		return "movie:" + item.Media.ID
	}
	if item.Series != nil {
		return "series:" + item.Series.ID
	}
	return item.Type
}

func mixedRelevance(item MixedItem, query string) int {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return 0
	}
	if item.Media != nil {
		if code := mixedCodeCleaner.Replace(q); code != "" && mixedCodeCleaner.Replace(strings.ToLower(item.Media.Num)) == code {
			return 120
		}
	}
	title := strings.ToLower(strings.TrimSpace(mixedItemTitle(item)))
	original := strings.ToLower(strings.TrimSpace(mixedItemOriginalTitle(item)))
	switch {
	case title == q:
		return 100
	case original == q:
		return 95
	case strings.HasPrefix(title, q):
		return 85
	case strings.HasPrefix(original, q):
		return 80
	case strings.Contains(title, q):
		return 70
	case strings.Contains(original, q):
		return 65
	case containsFold(mixedItemGenres(item), q):
		return 40
	default:
		return 25
	}
}
func compareMixedItems(left, right MixedItem, sortBy string) int {
	switch sortBy {
	case "title":
		return strings.Compare(
			strings.ToLower(mixedItemTitle(left)),
			strings.ToLower(mixedItemTitle(right)),
		)
	case "year":
		return compareInt(mixedItemYear(left), mixedItemYear(right))
	case "rating":
		return compareFloat(mixedItemRating(left), mixedItemRating(right))
	default:
		return compareTime(mixedItemCreatedAt(left), mixedItemCreatedAt(right))
	}
}

func countMixedItemTypes(items []MixedItem) (movieCount, seriesCount int) {
	for _, item := range items {
		switch item.Type {
		case "movie":
			movieCount++
		case "series":
			seriesCount++
		}
	}
	return movieCount, seriesCount
}

func mixedItemTitle(item MixedItem) string {
	if item.Media != nil {
		return item.Media.Title
	}
	if item.Series != nil {
		return item.Series.Title
	}
	return ""
}

func mixedItemOriginalTitle(item MixedItem) string {
	if item.Media != nil {
		return item.Media.OrigTitle
	}
	if item.Series != nil {
		return item.Series.OrigTitle
	}
	return ""
}

func mixedItemGenres(item MixedItem) string {
	if item.Media != nil {
		return item.Media.Genres
	}
	if item.Series != nil {
		return item.Series.Genres
	}
	return ""
}

type MixedListFacets struct {
	Genres      []string `json:"genres"`
	Countries   []string `json:"countries"`
	Total       int      `json:"total"`
	SeriesCount int      `json:"series_count"`
}
type mixedFacetRow struct{ Genres, Country string }

func splitMixedFacet(raw string) []string {
	out := []string{}
	for _, item := range strings.Split(raw, ",") {
		if value := strings.TrimSpace(item); value != "" {
			out = append(out, value)
		}
	}
	return out
}
func hasMixedFacet(raw, expected string) bool {
	for _, item := range splitMixedFacet(raw) {
		if strings.EqualFold(item, expected) {
			return true
		}
	}
	return false
}
func mixedFacets(rows []mixedFacetRow, total, series int) *MixedListFacets {
	f := &MixedListFacets{Genres: []string{}, Countries: []string{}, Total: total, SeriesCount: series}
	genres, countries := map[string]bool{}, map[string]bool{}
	for _, row := range rows {
		for _, g := range splitMixedFacet(row.Genres) {
			genres[g] = true
		}
		for _, c := range splitMixedFacet(row.Country) {
			countries[c] = true
		}
	}
	for g := range genres {
		f.Genres = append(f.Genres, g)
	}
	for c := range countries {
		f.Countries = append(f.Countries, c)
	}
	sort.Strings(f.Genres)
	sort.Strings(f.Countries)
	return f
}
func mixedItemCountry(item MixedItem) string {
	if item.Media != nil {
		return item.Media.Country
	}
	if item.Series != nil {
		return item.Series.Country
	}
	return ""
}
func mixedItemOverview(item MixedItem) string {
	if item.Media != nil {
		return item.Media.Overview
	}
	if item.Series != nil {
		return item.Series.Overview
	}
	return ""
}
func mixedItemYear(item MixedItem) int {
	if item.Media != nil {
		return item.Media.Year
	}
	if item.Series != nil {
		return item.Series.Year
	}
	return 0
}

func mixedItemRating(item MixedItem) float64 {
	if item.Media != nil {
		return item.Media.Rating
	}
	if item.Series != nil {
		return item.Series.Rating
	}
	return 0
}

func mixedItemCreatedAt(item MixedItem) time.Time {
	if item.Media != nil {
		return item.Media.CreatedAt
	}
	if item.Series != nil {
		return item.Series.CreatedAt
	}
	return time.Time{}
}

func containsFold(value, query string) bool {
	return strings.Contains(strings.ToLower(value), strings.ToLower(query))
}

func compareInt(left, right int) int {
	switch {
	case left < right:
		return -1
	case left > right:
		return 1
	default:
		return 0
	}
}

func compareFloat(left, right float64) int {
	switch {
	case left < right:
		return -1
	case left > right:
		return 1
	default:
		return 0
	}
}

func compareTime(left, right time.Time) int {
	switch {
	case left.Before(right):
		return -1
	case left.After(right):
		return 1
	default:
		return 0
	}
}

var _ = model.Media{}
