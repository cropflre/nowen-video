package emby

import (
	"math/rand"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/model"
	"gorm.io/gorm"
)

// ==================== Library Views ====================

// UserViewsHandler 对应 /Users/{userId}/Views 与 /UserViews。
func (h *Handler) UserViewsHandler(c *gin.Context) {
	h = h.browse(c)
	libs, err := h.libraryRepo.List()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"Error": "Failed to load libraries"})
		return
	}
	items := make([]BaseItemDto, 0, len(libs))
	for i := range libs {
		items = append(items, h.mapLibraryToView(&libs[i]))
	}
	c.JSON(http.StatusOK, QueryResult[BaseItemDto]{
		Items:            items,
		TotalRecordCount: len(items),
		StartIndex:       0,
	})
}

// MediaFoldersHandler 对应 /Library/MediaFolders。
func (h *Handler) MediaFoldersHandler(c *gin.Context) {
	h.UserViewsHandler(c)
}

// ==================== 通用 Items 查询 ====================

type providerIDFilter struct {
	provider string // 小写，例如 "tmdb" / "imdb" / "douban" / "bangumi"
	value    string // 小写
}

type itemsQuery struct {
	parentUUID       string
	ids              []string // 已解析为内部 UUID
	excludeUUIDs     map[string]bool
	includeTypes     []string
	excludeTypes     map[string]bool
	recursive        bool
	sortBy           []string
	sortOrder        string
	startIndex       int
	limit            int
	searchTerm       string
	nameStartsWith   string
	nameStartsOrGt   string
	nameLessThan     string
	filterIsFav      bool
	filterIsPlayed   *bool
	filterIsResume   bool
	genres           []string
	years            map[int]bool
	personUUIDs      []string
	personName       string
	studios          []string
	officialRatings  map[string]bool
	minRating        float64
	hasSubtitles     *bool
	isFolder         *bool
	providerIDs      []providerIDFilter
}

func (h *Handler) parseItemsQuery(c *gin.Context) itemsQuery {
	q := itemsQuery{
		parentUUID:     h.resolveID(queryInsensitive(c, "ParentId")),
		recursive:      boolQuery(c, "Recursive"),
		startIndex:     getIntQuery(c, "StartIndex", 0),
		limit:          getIntQuery(c, "Limit", 200),
		searchTerm:     strings.TrimSpace(queryInsensitive(c, "SearchTerm")),
		nameStartsWith: strings.TrimSpace(queryInsensitive(c, "NameStartsWith")),
		nameStartsOrGt: strings.TrimSpace(queryInsensitive(c, "NameStartsWithOrGreater")),
		nameLessThan:   strings.TrimSpace(queryInsensitive(c, "NameLessThan")),
		sortOrder:      queryInsensitive(c, "SortOrder"),
		personName:     strings.TrimSpace(queryInsensitive(c, "Person")),
	}
	if q.limit <= 0 {
		q.limit = 200
	} else if q.limit > 5000 {
		q.limit = 5000
	}
	if rawIDs := queryInsensitive(c, "Ids"); rawIDs != "" {
		for _, id := range splitMulti(rawIDs) {
			if resolved := h.resolveID(id); resolved != "" {
				q.ids = append(q.ids, resolved)
			}
		}
	}
	if rawExcl := queryInsensitive(c, "ExcludeItemIds"); rawExcl != "" {
		q.excludeUUIDs = make(map[string]bool)
		for _, id := range splitMulti(rawExcl) {
			if resolved := h.resolveID(id); resolved != "" {
				q.excludeUUIDs[resolved] = true
			}
		}
	}
	if it := queryInsensitive(c, "IncludeItemTypes"); it != "" {
		q.includeTypes = splitMulti(it)
	}
	if et := queryInsensitive(c, "ExcludeItemTypes"); et != "" {
		q.excludeTypes = make(map[string]bool)
		for _, t := range splitMulti(et) {
			q.excludeTypes[strings.ToLower(t)] = true
		}
	}
	if sb := queryInsensitive(c, "SortBy"); sb != "" {
		q.sortBy = splitMulti(sb)
	}
	if f := queryInsensitive(c, "Filters"); f != "" {
		for _, v := range splitMulti(f) {
			switch strings.ToLower(v) {
			case "isfavorite", "likes":
				q.filterIsFav = true
			case "isplayed":
				b := true
				q.filterIsPlayed = &b
			case "isunplayed", "isnotplayed":
				b := false
				q.filterIsPlayed = &b
			case "isresumable":
				q.filterIsResume = true
			}
		}
	}
	if strings.EqualFold(queryInsensitive(c, "IsFavorite"), "true") {
		q.filterIsFav = true
	}
	if v := strings.ToLower(queryInsensitive(c, "IsPlayed")); v == "true" || v == "false" {
		b := v == "true"
		q.filterIsPlayed = &b
	}
	if rawGenres := queryInsensitive(c, "Genres"); rawGenres != "" {
		for _, g := range splitMultiPipe(rawGenres) {
			q.genres = append(q.genres, strings.ToLower(g))
		}
	}
	if rawGenreIDs := queryInsensitive(c, "GenreIds"); rawGenreIDs != "" {
		for _, gid := range splitMulti(rawGenreIDs) {
			resolved := h.resolveID(gid)
			if strings.HasPrefix(resolved, "genre:") {
				q.genres = append(q.genres, strings.ToLower(strings.TrimPrefix(resolved, "genre:")))
			} else {
				// 未能反解为有效 genre 时写入不可匹配哨兵，避免静默忽略筛选而返回全库
				q.genres = append(q.genres, "\x00unresolved-genre:"+gid)
			}
		}
	}
	if rawYears := queryInsensitive(c, "Years"); rawYears != "" {
		q.years = make(map[int]bool)
		for _, ys := range splitMulti(rawYears) {
			if y, err := strconv.Atoi(ys); err == nil && y > 0 {
				q.years[y] = true
			}
		}
	}
	if rawPersonIDs := queryInsensitive(c, "PersonIds"); rawPersonIDs != "" {
		for _, pid := range splitMulti(rawPersonIDs) {
			if resolved := h.resolveID(pid); resolved != "" {
				q.personUUIDs = append(q.personUUIDs, resolved)
			}
		}
	}
	if rawStudios := queryInsensitive(c, "Studios"); rawStudios != "" {
		for _, s := range splitMultiPipe(rawStudios) {
			q.studios = append(q.studios, strings.ToLower(s))
		}
	}
	if rawStudioIDs := queryInsensitive(c, "StudioIds"); rawStudioIDs != "" {
		for _, sid := range splitMulti(rawStudioIDs) {
			resolved := h.resolveID(sid)
			if strings.HasPrefix(resolved, "studio:") {
				q.studios = append(q.studios, strings.ToLower(strings.TrimPrefix(resolved, "studio:")))
			} else {
				q.studios = append(q.studios, "\x00unresolved-studio:"+sid)
			}
		}
	}
	if rawRatings := queryInsensitive(c, "OfficialRatings"); rawRatings != "" {
		q.officialRatings = make(map[string]bool)
		for _, r := range splitMultiPipe(rawRatings) {
			q.officialRatings[strings.ToLower(r)] = true
		}
	}
	if mr := queryInsensitive(c, "MinCommunityRating"); mr != "" {
		if v, err := strconv.ParseFloat(mr, 64); err == nil {
			q.minRating = v
		}
	}
	if hs := strings.ToLower(queryInsensitive(c, "HasSubtitles")); hs == "true" || hs == "false" {
		b := hs == "true"
		q.hasSubtitles = &b
	}
	if isf := strings.ToLower(queryInsensitive(c, "IsFolder")); isf == "true" || isf == "false" {
		b := isf == "true"
		q.isFolder = &b
	}
	if rawProv := queryInsensitive(c, "AnyProviderIdEquals"); rawProv != "" {
		for _, pair := range splitMulti(rawProv) {
			sep := strings.IndexAny(pair, ".:")
			if sep <= 0 || sep >= len(pair)-1 {
				continue
			}
			prov := strings.ToLower(strings.TrimSpace(pair[:sep]))
			val := strings.ToLower(strings.TrimSpace(pair[sep+1:]))
			if prov != "" && val != "" {
				q.providerIDs = append(q.providerIDs, providerIDFilter{provider: prov, value: val})
			}
		}
	}
	return q
}

func matchesAnyProviderID(itemProviders map[string]string, filters []providerIDFilter) bool {
	if len(filters) == 0 {
		return true
	}
	if len(itemProviders) == 0 {
		return false
	}
	for _, want := range filters {
		for k, v := range itemProviders {
			if strings.EqualFold(k, want.provider) && strings.EqualFold(strings.TrimSpace(v), want.value) {
				return true
			}
		}
	}
	return false
}

// ItemsHandler 对应 GET /Users/{userId}/Items 与 GET /Items。
func (h *Handler) ItemsHandler(c *gin.Context) {
	h = h.browse(c)
	userID := c.GetString("user_id")
	q := h.parseItemsQuery(c)

	// 1. 批量按 Ids 查询（Infuse / VidHub / Kodi 增量同步核心路径）
	if len(q.ids) > 0 {
		h.listItemsByIDs(c, userID, q)
		return
	}

	// 2. 按演职员筛选（点击演员进入作品页：Infuse / VidHub / Hills / Yamby / SenPlayer / Emby 必用）
	if len(q.personUUIDs) > 0 || q.personName != "" {
		h.listItemsByPerson(c, userID, q)
		return
	}

	// 3. 指定了 ParentId → 判断它是 Library / Series / Virtual Season / BoxSet / Playlist
	if q.parentUUID != "" {
		// 虚拟 Season（seriesUUID|season|N）：直接返回该季集列表！
		if seriesUUID, seasonNum, ok := parseVirtualSeasonUUID(q.parentUUID); ok {
			h.listSeasonEpisodes(c, userID, q, seriesUUID, seasonNum)
			return
		}
		if _, err := h.libraryRepo.FindByID(q.parentUUID); err == nil {
			h.listLibraryChildren(c, userID, q)
			return
		}
		if _, err := h.seriesRepo.FindByIDOnly(q.parentUUID); err == nil {
			want := h.decideTypes(q.includeTypes)
			if want.season && !want.episode {
				h.listSeriesSeasonsAsItems(c, userID, q, q.parentUUID)
				return
			}
			h.listSeriesEpisodes(c, userID, q, q.parentUUID)
			return
		}
		if h.collectionRepo != nil {
			if _, err := h.collectionRepo.FindByID(q.parentUUID); err == nil {
				h.listCollectionChildren(c, userID, q, q.parentUUID)
				return
			}
		}
		if h.playlistRepo != nil {
			if pl, err := h.playlistRepo.FindByID(q.parentUUID); err == nil && pl.UserID == userID {
				h.listPlaylistChildren(c, userID, q, pl)
				return
			}
		}
		// 若 ParentId 不存在（或无权限访问），返回空结果而不是退化成全库泄漏
		c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}, TotalRecordCount: 0, StartIndex: q.startIndex})
		return
	}

	// 4. 无 ParentId → 跨库全局查询
	h.listGlobalItems(c, userID, q)
}

func (h *Handler) listItemsByIDs(c *gin.Context, userID string, q itemsQuery) {
	items := make([]BaseItemDto, 0, len(q.ids))
	for _, uuid := range q.ids {
		if q.excludeUUIDs[uuid] {
			continue
		}
		if dto, ok := h.loadSingleItemDTO(c, userID, uuid, false); ok {
			if h.matchesPostFilters(dto, uuid, q) {
				items = append(items, dto)
			}
		}
	}
	h.writeItemsResult(c, items, q)
}

func (h *Handler) listItemsByPerson(c *gin.Context, userID string, q itemsQuery) {
	personIDs := append([]string(nil), q.personUUIDs...)
	if len(personIDs) == 0 && q.personName != "" && h.personRepo != nil {
		if p, err := h.personRepo.FindByName(q.personName); err == nil && p != nil {
			personIDs = append(personIDs, p.ID)
		}
	}
	if len(personIDs) == 0 || h.mediaPersonRepo == nil {
		c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
		return
	}
	want := h.decideTypes(q.includeTypes)
	seen := make(map[string]bool)
	var items []BaseItemDto
	for _, pid := range personIDs {
		if want.movie || want.episode || len(q.includeTypes) == 0 {
			if medias, err := h.mediaPersonRepo.ListMediaByPersonID(pid); err == nil {
				filtered := make([]model.Media, 0, len(medias))
				for i := range medias {
					if q.parentUUID != "" && medias[i].LibraryID != q.parentUUID {
						continue
					}
					if !seen[medias[i].ID] {
						seen[medias[i].ID] = true
						filtered = append(filtered, medias[i])
					}
				}
				items = append(items, h.filterAndMapMedia(filtered, userID, q)...)
			}
		}
		if want.series || len(q.includeTypes) == 0 {
			if seriesList, err := h.mediaPersonRepo.ListSeriesByPersonID(pid); err == nil {
				filtered := make([]model.Series, 0, len(seriesList))
				for i := range seriesList {
					if q.parentUUID != "" && seriesList[i].LibraryID != q.parentUUID {
						continue
					}
					if !seen[seriesList[i].ID] {
						seen[seriesList[i].ID] = true
						filtered = append(filtered, seriesList[i])
					}
				}
				items = append(items, h.filterAndMapSeries(filtered, userID, q)...)
			}
		}
	}
	h.writeItemsResult(c, items, q)
}

func (h *Handler) listSeasonEpisodes(c *gin.Context, userID string, q itemsQuery, seriesUUID string, seasonNum int) {
	eps, err := h.mediaRepo.ListBySeriesAndSeason(seriesUUID, seasonNum)
	if err != nil {
		c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
		return
	}
	// 默认按集号升序
	if len(q.sortBy) == 0 {
		q.sortBy = []string{"IndexNumber", "SortName"}
	}
	items := h.filterAndMapMedia(eps, userID, q)
	h.writeItemsResult(c, items, q)
}

func (h *Handler) listSeriesSeasonsAsItems(c *gin.Context, userID string, q itemsQuery, seriesUUID string) {
	series, err := h.seriesRepo.FindByIDOnly(seriesUUID)
	if err != nil {
		c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
		return
	}
	items := h.buildSeasonDTOs(userID, series)
	h.writeItemsResult(c, items, q)
}

func (h *Handler) listCollectionChildren(c *gin.Context, userID string, q itemsQuery, collUUID string) {
	medias, err := h.collectionRepo.GetMediaByCollectionID(collUUID)
	if err != nil {
		c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
		return
	}
	items := h.filterAndMapMedia(medias, userID, q)
	h.writeItemsResult(c, items, q)
}

func (h *Handler) listPlaylistChildren(c *gin.Context, userID string, q itemsQuery, pl *model.Playlist) {
	medias := make([]model.Media, 0, len(pl.Items))
	for i := range pl.Items {
		if pl.Items[i].Media.ID != "" {
			medias = append(medias, pl.Items[i].Media)
		}
	}
	items := h.filterAndMapMedia(medias, userID, q)
	h.writeItemsResult(c, items, q)
}

// listLibraryChildren 列出指定媒体库下的子条目（无固定上限截断）。
func (h *Handler) listLibraryChildren(c *gin.Context, userID string, q itemsQuery) {
	want := h.decideTypes(q.includeTypes)
	var items []BaseItemDto

	if want.movie || len(q.includeTypes) == 0 {
		if list, err := h.listAllNonEpisodeMedia(q.parentUUID); err == nil {
			items = append(items, h.filterAndMapMedia(list, userID, q)...)
		}
	}
	if want.series || len(q.includeTypes) == 0 {
		if seriesList, err := h.listAllSeries(q.parentUUID); err == nil {
			items = append(items, h.filterAndMapSeries(seriesList, userID, q)...)
		}
	}
	if want.season && q.recursive {
		if seriesList, err := h.listAllSeries(q.parentUUID); err == nil {
			for i := range seriesList {
				for _, dto := range h.buildSeasonDTOs(userID, &seriesList[i]) {
					if h.matchesPostFilters(dto, virtualSeasonUUID(seriesList[i].ID, dto.IndexNumber), q) {
						items = append(items, dto)
					}
				}
			}
		}
	}
	if want.episode && q.recursive {
		epList, err := h.mediaRepo.ListByLibraryID(q.parentUUID)
		if err == nil {
			filtered := make([]model.Media, 0, len(epList))
			for i := range epList {
				if epList[i].MediaType == "episode" {
					filtered = append(filtered, epList[i])
				}
			}
			items = append(items, h.filterAndMapMedia(filtered, userID, q)...)
		}
	}
	if want.boxSet && h.collectionRepo != nil {
		if colls, _, err := h.collectionRepo.ForLibrary(q.parentUUID).ListLibraryCollections(0, 0, 0, 0, ""); err == nil {
			for i := range colls {
				dto := h.mapCollectionToItem(&colls[i].MovieCollection)
				dto.ParentId = h.idMap.ToEmbyID(q.parentUUID)
				if h.matchesPostFilters(dto, colls[i].ID, q) {
					items = append(items, dto)
				}
			}
		}
	}

	h.writeItemsResult(c, items, q)
}

// listSeriesEpisodes 列出某个 Series 的全部 Episode。
func (h *Handler) listSeriesEpisodes(c *gin.Context, userID string, q itemsQuery, seriesUUID string) {
	eps, err := h.mediaRepo.ListBySeriesID(seriesUUID)
	if err != nil {
		c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
		return
	}
	if len(q.sortBy) == 0 {
		q.sortBy = []string{"ParentIndexNumber", "IndexNumber", "SortName"}
	}
	items := h.filterAndMapMedia(eps, userID, q)
	h.writeItemsResult(c, items, q)
}

// listGlobalItems 跨所有媒体库查询（对完整结果集计数和排序后再分页，不提前截断）。
func (h *Handler) listGlobalItems(c *gin.Context, userID string, q itemsQuery) {
	want := h.decideTypes(q.includeTypes)
	var items []BaseItemDto

	// 搜索路径（完整检索后统一过滤、排序、分页）
	if q.searchTerm != "" {
		if want.movie || want.episode || len(q.includeTypes) == 0 {
			if res, err := h.searchAllMedia(q.searchTerm); err == nil {
				items = append(items, h.filterAndMapMedia(res, userID, q)...)
			}
		}
		if want.series || len(q.includeTypes) == 0 {
			if res, err := h.searchAllSeries(q.searchTerm); err == nil {
				items = append(items, h.filterAndMapSeries(res, userID, q)...)
			}
		}
		if want.boxSet && h.collectionRepo != nil {
			if colls, err := h.collectionRepo.Search(q.searchTerm, 0); err == nil {
				for i := range colls {
					dto := h.mapCollectionToItem(&colls[i])
					if h.matchesPostFilters(dto, colls[i].ID, q) {
						items = append(items, dto)
					}
				}
			}
		}
		if want.person && h.personRepo != nil {
			if people, _, err := h.personRepo.SearchPaged(q.searchTerm, 0, 0); err == nil {
				for i := range people {
					dto := h.mapPersonToItem(&people[i])
					if h.matchesPostFilters(dto, people[i].ID, q) {
						items = append(items, dto)
					}
				}
			}
		}
		h.writeItemsResult(c, items, q)
		return
	}

	if want.movie || len(q.includeTypes) == 0 {
		if res, err := h.listAllNonEpisodeMedia(""); err == nil {
			items = append(items, h.filterAndMapMedia(res, userID, q)...)
		}
	}
	if want.series || len(q.includeTypes) == 0 {
		if res, err := h.listAllSeries(""); err == nil {
			items = append(items, h.filterAndMapSeries(res, userID, q)...)
		}
	}
	if want.season {
		if res, err := h.listAllSeries(""); err == nil {
			for i := range res {
				for _, dto := range h.buildSeasonDTOs(userID, &res[i]) {
					if h.matchesPostFilters(dto, virtualSeasonUUID(res[i].ID, dto.IndexNumber), q) {
						items = append(items, dto)
					}
				}
			}
		}
	}
	if want.episode {
		eps, err := h.mediaRepo.ListByMediaType("episode")
		if err == nil {
			items = append(items, h.filterAndMapMedia(eps, userID, q)...)
		}
	}
	if want.boxSet && h.collectionRepo != nil {
		if colls, err := h.collectionRepo.ListAll(); err == nil {
			for i := range colls {
				dto := h.mapCollectionToItem(&colls[i])
				if h.matchesPostFilters(dto, colls[i].ID, q) {
					items = append(items, dto)
				}
			}
		}
	}
	if want.playlist && h.playlistRepo != nil && userID != "" {
		if pls, err := h.playlistRepo.ListByUserID(userID); err == nil {
			for i := range pls {
				dto := h.mapPlaylistToItem(&pls[i])
				if h.matchesPostFilters(dto, pls[i].ID, q) {
					items = append(items, dto)
				}
			}
		}
	}
	if want.folder && len(q.includeTypes) > 0 && !want.movie && !want.series && !want.episode {
		if libs, err := h.libraryRepo.List(); err == nil {
			for i := range libs {
				items = append(items, h.mapLibraryToView(&libs[i]))
			}
		}
	}

	h.writeItemsResult(c, items, q)
}

func (h *Handler) listAllNonEpisodeMedia(libraryID string) ([]model.Media, error) {
	if h.mediaRepo == nil {
		return nil, nil
	}
	return h.mediaRepo.RecentNonEpisodeAll(libraryID)
}

func (h *Handler) listAllSeries(libraryID string) ([]model.Series, error) {
	if h.seriesRepo == nil {
		return nil, nil
	}
	var list []model.Series
	query := h.seriesRepo.DB().Model(&model.Series{})
	if libraryID != "" {
		query = query.Where("library_id = ?", libraryID)
	}
	err := query.Order("title ASC, id ASC").Find(&list).Error
	return list, err
}

func (h *Handler) searchAllMedia(keyword string) ([]model.Media, error) {
	if h.mediaRepo == nil || h.mediaRepo.DB() == nil {
		return nil, nil
	}
	pattern := "%" + keyword + "%"
	var list []model.Media
	err := h.mediaRepo.DB().Model(&model.Media{}).
		Where("title LIKE ? OR orig_title LIKE ? OR episode_title LIKE ? OR genres LIKE ?", pattern, pattern, pattern, pattern).
		Order("created_at DESC, id ASC").
		Find(&list).Error
	return list, err
}

func (h *Handler) searchAllSeries(keyword string) ([]model.Series, error) {
	if h.seriesRepo == nil || h.seriesRepo.DB() == nil {
		return nil, nil
	}
	pattern := "%" + keyword + "%"
	var list []model.Series
	err := h.seriesRepo.DB().Model(&model.Series{}).
		Where("title LIKE ? OR orig_title LIKE ? OR genres LIKE ?", pattern, pattern, pattern).
		Order("created_at DESC, id ASC").
		Find(&list).Error
	return list, err
}

// ItemPrefixesHandler 对应 /Items/Prefixes。
func (h *Handler) ItemPrefixesHandler(c *gin.Context) {
	h = h.browse(c)
	q := h.parseItemsQuery(c)
	want := h.decideTypes(q.includeTypes)

	prefixes := map[string]struct{}{}
	addPrefix := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		r := []rune(strings.ToUpper(name))[0]
		if r >= 'A' && r <= 'Z' {
			prefixes[string(r)] = struct{}{}
			return
		}
		prefixes["#"] = struct{}{}
	}

	if want.movie || len(q.includeTypes) == 0 {
		if list, err := h.listAllNonEpisodeMedia(q.parentUUID); err == nil {
			for i := range list {
				addPrefix(list[i].Title)
			}
		}
	}
	if want.series || len(q.includeTypes) == 0 {
		if list, err := h.listAllSeries(q.parentUUID); err == nil {
			for i := range list {
				addPrefix(list[i].Title)
			}
		}
	}

	names := make([]string, 0, len(prefixes))
	for name := range prefixes {
		names = append(names, name)
	}
	sort.Strings(names)

	out := make([]gin.H, 0, len(names))
	for _, name := range names {
		out = append(out, gin.H{"Name": name})
	}
	c.JSON(http.StatusOK, out)
}

type itemTypeFlags struct {
	movie    bool
	series   bool
	season   bool
	episode  bool
	boxSet   bool
	playlist bool
	person   bool
	folder   bool
}

func (h *Handler) decideTypes(types []string) itemTypeFlags {
	if len(types) == 0 {
		return itemTypeFlags{movie: true, series: true}
	}
	var f itemTypeFlags
	for _, t := range types {
		switch strings.ToLower(t) {
		case "movie":
			f.movie = true
		case "series":
			f.series = true
		case "season":
			f.season = true
		case "episode":
			f.episode = true
		case "video":
			f.movie = true
			f.episode = true
		case "boxset":
			f.boxSet = true
		case "playlist":
			f.playlist = true
		case "person":
			f.person = true
		case "folder", "collectionfolder":
			f.folder = true
		}
	}
	return f
}

type userStateCache struct {
	watches map[string]*model.WatchHistory
	favs    map[string]bool
}

func (h *Handler) loadUserStateCache(userID string) *userStateCache {
	cache := &userStateCache{
		watches: make(map[string]*model.WatchHistory),
		favs:    make(map[string]bool),
	}
	if userID == "" {
		return cache
	}
	if h.watchRepo != nil {
		if all, err := h.watchRepo.GetAllByUserID(userID); err == nil {
			for i := range all {
				rec := all[i]
				cache.watches[rec.MediaID] = &rec
			}
		}
	}
	if h.favoriteRepo != nil && h.mediaRepo != nil && h.mediaRepo.DB() != nil {
		var favMediaIDs []string
		if err := h.userRepo.DB().Model(&model.Favorite{}).
			Where("user_id = ?", userID).
			Pluck("media_id", &favMediaIDs).Error; err == nil {
			for _, id := range favMediaIDs {
				cache.favs[id] = true
			}
		}
	}
	return cache
}

func (c *userStateCache) userDataForMedia(m *model.Media) *UserItemData {
	if m == nil {
		return nil
	}
	ud := &UserItemData{Key: m.ID}
	if hst, ok := c.watches[m.ID]; ok && hst != nil {
		ud.PlaybackPositionTicks = secondsToTicks(hst.Position)
		ud.Played = hst.Completed
		if hst.Duration > 0 {
			ud.PlayedPercentage = hst.Position / hst.Duration * 100.0
		}
		ud.LastPlayedDate = formatEmbyTime(hst.UpdatedAt)
		if hst.Completed || hst.Position > 0 {
			ud.PlayCount = 1
		}
	}
	ud.IsFavorite = c.favs[m.ID]
	return ud
}

func (h *Handler) filterAndMapMedia(list []model.Media, userID string, q itemsQuery) []BaseItemDto {
	want := h.decideTypes(q.includeTypes)
	state := h.loadUserStateCache(userID)
	out := make([]BaseItemDto, 0, len(list))
	for i := range list {
		m := &list[i]
		if q.excludeUUIDs[m.ID] {
			continue
		}
		if len(q.includeTypes) > 0 {
			if m.MediaType == "episode" {
				if !want.episode {
					continue
				}
			} else {
				if !want.movie {
					continue
				}
			}
		}
		if q.excludeTypes[strings.ToLower(m.MediaType)] {
			continue
		}
		if len(q.years) > 0 && !q.years[m.Year] {
			continue
		}
		if len(q.genres) > 0 && !matchesAnyGenre(m.Genres, q.genres) {
			continue
		}
		if len(q.studios) > 0 && !matchesAnyStudio(m.Studio, q.studios) {
			continue
		}
		if len(q.officialRatings) > 0 && !q.officialRatings[strings.ToLower(strings.TrimSpace(m.MPAA))] {
			continue
		}
		if q.minRating > 0 && m.Rating < q.minRating {
			continue
		}
		if q.hasSubtitles != nil {
			hasSub := strings.TrimSpace(m.SubtitlePaths) != ""
			if hasSub != *q.hasSubtitles {
				continue
			}
		}
		if q.isFolder != nil && *q.isFolder {
			continue
		}
		if len(q.providerIDs) > 0 && !matchesAnyProviderID(buildProviderIds(m), q.providerIDs) {
			continue
		}
		if q.searchTerm != "" {
			needle := strings.ToLower(q.searchTerm)
			if !strings.Contains(strings.ToLower(m.Title), needle) &&
				!strings.Contains(strings.ToLower(m.OrigTitle), needle) &&
				!strings.Contains(strings.ToLower(m.EpisodeTitle), needle) {
				continue
			}
		}
		if !matchesNameBounds(m.Title, q.nameStartsWith, q.nameStartsOrGt, q.nameLessThan) {
			continue
		}

		ud := state.userDataForMedia(m)
		if q.filterIsFav && (ud == nil || !ud.IsFavorite) {
			continue
		}
		if q.filterIsResume && (ud == nil || ud.PlaybackPositionTicks <= 0 || ud.Played) {
			continue
		}
		if q.filterIsPlayed != nil {
			played := ud != nil && ud.Played
			if played != *q.filterIsPlayed {
				continue
			}
		}

		out = append(out, h.mapMediaToItem(m, ud))
	}
	return out
}

func (h *Handler) filterAndMapSeries(list []model.Series, userID string, q itemsQuery) []BaseItemDto {
	if q.excludeTypes["series"] {
		return nil
	}
	if q.isFolder != nil && !*q.isFolder {
		return nil
	}
	out := make([]BaseItemDto, 0, len(list))
	for i := range list {
		s := &list[i]
		if q.excludeUUIDs[s.ID] {
			continue
		}
		if len(q.years) > 0 && !q.years[s.Year] {
			continue
		}
		if len(q.genres) > 0 && !matchesAnyGenre(s.Genres, q.genres) {
			continue
		}
		if len(q.studios) > 0 && !matchesAnyStudio(s.Studio, q.studios) {
			continue
		}
		if q.minRating > 0 && s.Rating < q.minRating {
			continue
		}
		if len(q.providerIDs) > 0 && !matchesAnyProviderID(buildSeriesProviderIds(s), q.providerIDs) {
			continue
		}
		if q.searchTerm != "" {
			needle := strings.ToLower(q.searchTerm)
			if !strings.Contains(strings.ToLower(s.Title), needle) &&
				!strings.Contains(strings.ToLower(s.OrigTitle), needle) {
				continue
			}
		}
		if !matchesNameBounds(s.Title, q.nameStartsWith, q.nameStartsOrGt, q.nameLessThan) {
			continue
		}
		ud := h.buildSeriesUserItemData(userID, s)
		if q.filterIsFav && (ud == nil || !ud.IsFavorite) {
			continue
		}
		if q.filterIsPlayed != nil {
			played := ud != nil && ud.Played
			if played != *q.filterIsPlayed {
				continue
			}
		}
		out = append(out, h.mapSeriesToItem(s, ud))
	}
	return out
}

func (h *Handler) matchesPostFilters(dto BaseItemDto, uuid string, q itemsQuery) bool {
	if uuid != "" && q.excludeUUIDs[uuid] {
		return false
	}
	if len(q.includeTypes) > 0 {
		matchedType := false
		dtoTypeLower := strings.ToLower(dto.Type)
		for _, wantType := range q.includeTypes {
			wt := strings.ToLower(wantType)
			if wt == dtoTypeLower || (wt == "video" && (dtoTypeLower == "movie" || dtoTypeLower == "episode")) {
				matchedType = true
				break
			}
		}
		if !matchedType {
			return false
		}
	}
	if q.excludeTypes[strings.ToLower(dto.Type)] {
		return false
	}
	if len(q.years) > 0 && !q.years[dto.ProductionYear] {
		return false
	}
	if q.minRating > 0 && dto.CommunityRating < q.minRating {
		return false
	}
	if len(q.genres) > 0 && !matchesAnyGenre(strings.Join(dto.Genres, ","), q.genres) {
		return false
	}
	if len(q.studios) > 0 {
		studioNames := make([]string, 0, len(dto.Studios))
		for _, st := range dto.Studios {
			studioNames = append(studioNames, st.Name)
		}
		if !matchesAnyStudio(strings.Join(studioNames, ","), q.studios) {
			return false
		}
	}
	if len(q.officialRatings) > 0 && !q.officialRatings[strings.ToLower(strings.TrimSpace(dto.OfficialRating))] {
		return false
	}
	if q.hasSubtitles != nil && dto.HasSubtitles != *q.hasSubtitles {
		return false
	}
	if q.isFolder != nil && dto.IsFolder != *q.isFolder {
		return false
	}
	if len(q.providerIDs) > 0 && !matchesAnyProviderID(dto.ProviderIds, q.providerIDs) {
		return false
	}
	if q.searchTerm != "" {
		needle := strings.ToLower(q.searchTerm)
		if !strings.Contains(strings.ToLower(dto.Name), needle) &&
			!strings.Contains(strings.ToLower(dto.OriginalTitle), needle) {
			return false
		}
	}
	if !matchesNameBounds(dto.Name, q.nameStartsWith, q.nameStartsOrGt, q.nameLessThan) {
		return false
	}
	if q.filterIsFav && (dto.UserData == nil || !dto.UserData.IsFavorite) {
		return false
	}
	if q.filterIsResume && (dto.UserData == nil || dto.UserData.PlaybackPositionTicks <= 0 || dto.UserData.Played) {
		return false
	}
	if q.filterIsPlayed != nil {
		played := dto.UserData != nil && dto.UserData.Played
		if played != *q.filterIsPlayed {
			return false
		}
	}
	return true
}

func matchesAnyGenre(raw string, want []string) bool {
	lower := strings.ToLower(raw)
	for _, g := range want {
		if g != "" && strings.Contains(lower, g) {
			return true
		}
	}
	return false
}

func matchesAnyStudio(raw string, want []string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	for _, s := range want {
		if s != "" && strings.Contains(lower, s) {
			return true
		}
	}
	return false
}

func (h *Handler) writeItemsResult(c *gin.Context, items []BaseItemDto, q itemsQuery) {
	sortItems(items, q.sortBy, q.sortOrder)

	total := len(items)
	start := q.startIndex
	if start < 0 {
		start = 0
	}
	if start > total {
		start = total
	}
	end := start + q.limit
	if q.limit <= 0 || end > total {
		end = total
	}
	paged := items[start:end]
	if paged == nil {
		paged = []BaseItemDto{}
	}

	c.JSON(http.StatusOK, QueryResult[BaseItemDto]{
		Items:            paged,
		TotalRecordCount: total,
		StartIndex:       start,
	})
}

func sortItems(items []BaseItemDto, sortBy []string, order string) {
	if len(sortBy) == 0 {
		sortBy = []string{"SortName"}
	}
	if len(sortBy) == 1 && strings.EqualFold(strings.TrimSpace(sortBy[0]), "random") {
		rand.Shuffle(len(items), func(i, j int) { items[i], items[j] = items[j], items[i] })
		return
	}
	asc := !strings.EqualFold(order, "Descending")

	sort.SliceStable(items, func(i, j int) bool {
		for _, key := range sortBy {
			ci := compareBy(items[i], items[j], key)
			if ci == 0 {
				continue
			}
			if asc {
				return ci < 0
			}
			return ci > 0
		}
		return false
	})
}

func compareBy(a, b BaseItemDto, key string) int {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "sortname", "name":
		return strings.Compare(strings.ToLower(nvl(a.SortName, a.Name)), strings.ToLower(nvl(b.SortName, b.Name)))
	case "productionyear", "year":
		return intCompare(a.ProductionYear, b.ProductionYear)
	case "premieredate":
		if a.PremiereDate != "" || b.PremiereDate != "" {
			return strings.Compare(a.PremiereDate, b.PremiereDate)
		}
		return intCompare(a.ProductionYear, b.ProductionYear)
	case "communityrating", "rating", "criticrating":
		return floatCompare(a.CommunityRating, b.CommunityRating)
	case "runtime":
		return int64Compare(a.RunTimeTicks, b.RunTimeTicks)
	case "datecreated", "dateadded", "datelastcontentadded", "datemodified":
		return strings.Compare(a.DateCreated, b.DateCreated)
	case "dateplayed":
		ad, bd := "", ""
		if a.UserData != nil {
			ad = a.UserData.LastPlayedDate
		}
		if b.UserData != nil {
			bd = b.UserData.LastPlayedDate
		}
		return strings.Compare(ad, bd)
	case "playcount":
		ac, bc := 0, 0
		if a.UserData != nil {
			ac = a.UserData.PlayCount
		}
		if b.UserData != nil {
			bc = b.UserData.PlayCount
		}
		return intCompare(ac, bc)
	case "parentindexnumber":
		return intCompare(a.ParentIndexNumber, b.ParentIndexNumber)
	case "indexnumber":
		return intCompare(a.IndexNumber, b.IndexNumber)
	case "random":
		return 0
	}
	return 0
}

func intCompare(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
func int64Compare(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
func floatCompare(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func matchesNameBounds(name, startsWith, startsOrGt, lessThan string) bool {
	if startsWith == "" && startsOrGt == "" && lessThan == "" {
		return true
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	folded := strings.ToUpper(name)
	if startsWith != "" && !strings.HasPrefix(folded, strings.ToUpper(startsWith)) {
		return false
	}
	if startsOrGt != "" && strings.Compare(folded, strings.ToUpper(startsOrGt)) < 0 {
		return false
	}
	if lessThan != "" && strings.Compare(folded, strings.ToUpper(lessThan)) >= 0 {
		return false
	}
	return true
}

// ==================== 单个 Item 详情 ====================

func (h *Handler) loadSingleItemDTO(c *gin.Context, userID, uuid string, fullDetail bool) (BaseItemDto, bool) {
	// 1. 虚拟 Season
	if seriesUUID, seasonNum, ok := parseVirtualSeasonUUID(uuid); ok {
		if series, err := h.seriesRepo.FindByIDOnly(seriesUUID); err == nil {
			return h.buildSingleSeasonDTO(userID, series, seasonNum), true
		}
		return BaseItemDto{}, false
	}

	// 2. Library
	if lib, err := h.libraryRepo.FindByID(uuid); err == nil {
		return h.mapLibraryToView(lib), true
	}

	// 3. Series
	if s, err := h.seriesRepo.FindByIDOnly(uuid); err == nil {
		ud := h.buildSeriesUserItemData(userID, s)
		item := h.mapSeriesToItem(s, ud)
		if fullDetail {
			item.People = h.loadPeopleForSeries(uuid)
		}
		return item, true
	}

	// 4. Media
	if m, err := h.mediaRepo.FindByID(uuid); err == nil {
		ud := h.buildUserItemData(userID, m)
		item := h.mapMediaToItem(m, ud)
		if fullDetail {
			item.People = h.loadPeopleForMedia(m.ID)
			item.MediaSources = h.buildMediaSources(m, c)
			if len(item.MediaSources) > 0 {
				item.MediaStreams = item.MediaSources[0].MediaStreams
			}
		}
		return item, true
	}

	// 5. MovieCollection (BoxSet)
	if h.collectionRepo != nil {
		if coll, err := h.collectionRepo.FindByID(uuid); err == nil {
			return h.mapCollectionToItem(coll), true
		}
	}

	// 6. Playlist
	if h.playlistRepo != nil {
		if pl, err := h.playlistRepo.FindByID(uuid); err == nil && pl.UserID == userID {
			return h.mapPlaylistToItem(pl), true
		}
	}

	// 7. Person
	if h.personRepo != nil {
		if p, err := h.personRepo.FindByID(uuid); err == nil {
			return h.mapPersonToItem(p), true
		}
	}

	return BaseItemDto{}, false
}

// ItemHandler 对应 GET /Users/{userId}/Items/{itemId} 与 GET /Items/{itemId}。
func (h *Handler) ItemHandler(c *gin.Context) {
	h = h.browse(c)
	userID := c.GetString("user_id")
	uuid := h.resolveID(c.Param("id"))

	if dto, ok := h.loadSingleItemDTO(c, userID, uuid, true); ok {
		c.JSON(http.StatusOK, dto)
		return
	}
	c.JSON(http.StatusNotFound, gin.H{"Error": "Item not found"})
}

// SimilarItemsHandler 对应 /Items/{id}/Similar、/Shows/{seriesId}/Similar、/Movies/{id}/Similar。
func (h *Handler) SimilarItemsHandler(c *gin.Context) {
	h = h.browse(c)
	userID := c.GetString("user_id")
	rawID := c.Param("id")
	if rawID == "" {
		rawID = c.Param("seriesId")
	}
	uuid := h.resolveID(rawID)
	limit := getIntQuery(c, "Limit", 12)
	if limit <= 0 || limit > 100 {
		limit = 12
	}

	// 先尝试 Media
	if m, err := h.mediaRepo.FindByID(uuid); err == nil {
		genres := splitGenres(m.Genres)
		list, err := h.mediaRepo.ListByGenres(genres, []string{m.ID}, limit)
		if err != nil {
			c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
			return
		}
		items := make([]BaseItemDto, 0, len(list))
		for i := range list {
			items = append(items, h.mapMediaToItem(&list[i], h.buildUserItemData(userID, &list[i])))
		}
		c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: items, TotalRecordCount: len(items)})
		return
	}

	// 再尝试 Series
	if s, err := h.seriesRepo.FindByIDOnly(uuid); err == nil {
		targetGenres := make([]string, 0)
		for _, g := range splitGenres(s.Genres) {
			targetGenres = append(targetGenres, strings.ToLower(g))
		}
		allSeries, _, err := h.seriesRepo.List(1, 500, "")
		if err != nil {
			c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
			return
		}
		items := make([]BaseItemDto, 0, limit)
		for i := range allSeries {
			cand := &allSeries[i]
			if cand.ID == s.ID {
				continue
			}
			if len(targetGenres) == 0 || matchesAnyGenre(cand.Genres, targetGenres) {
				items = append(items, h.mapSeriesToItem(cand, h.buildSeriesUserItemData(userID, cand)))
				if len(items) >= limit {
					break
				}
			}
		}
		c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: items, TotalRecordCount: len(items)})
		return
	}

	c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
}

// ==================== Series / Seasons / Episodes ====================

func (h *Handler) buildSeasonDTOs(userID string, series *model.Series) []BaseItemDto {
	seasonNums, err := h.seriesRepo.GetSeasonNumbers(series.ID)
	if err != nil {
		return []BaseItemDto{}
	}
	items := make([]BaseItemDto, 0, len(seasonNums))
	for _, sn := range seasonNums {
		items = append(items, h.buildSingleSeasonDTO(userID, series, sn))
	}
	return items
}

func (h *Handler) buildSingleSeasonDTO(userID string, series *model.Series, sn int) BaseItemDto {
	seriesEmbyID := h.idMap.ToEmbyID(series.ID)
	seasonID := h.idMap.ToEmbyID(virtualSeasonUUID(series.ID, sn))
	eps, _ := h.mediaRepo.ListBySeriesAndSeason(series.ID, sn)

	unplayed := 0
	fav := false
	for i := range eps {
		ud := h.buildUserItemData(userID, &eps[i])
		if ud == nil || !ud.Played {
			unplayed++
		}
		if ud != nil && ud.IsFavorite {
			fav = true
		}
	}
	ud := &UserItemData{
		UnplayedItemCount: unplayed,
		Played:            len(eps) > 0 && unplayed == 0,
		IsFavorite:        fav,
		Key:               virtualSeasonUUID(series.ID, sn),
	}

	seriesTags := ensureImageTags(buildSeriesImageTags(series))
	return BaseItemDto{
		Name:                    seasonName(sn),
		ServerId:                h.serverID,
		Id:                      seasonID,
		IsFolder:                true,
		Type:                    "Season",
		PlayAccess:              "Full",
		ParentId:                seriesEmbyID,
		SeriesId:                seriesEmbyID,
		SeriesName:              series.Title,
		SeriesPrimaryImageTag:   seriesTags["Primary"],
		IndexNumber:             sn,
		ProductionYear:          series.Year,
		ChildCount:              len(eps),
		RecursiveItemCount:      len(eps),
		ImageTags:               seriesTags,
		BackdropImageTags:       []string{},
		ParentBackdropImageTags: buildSeriesBackdropImageTags(series),
		ParentBackdropItemId:    seriesEmbyID,
		UserData:                ud,
		LocationType:            "FileSystem",
		PrimaryImageAspectRatio: 0.6666667,
	}
}

// SeasonsHandler 对应 /Shows/{seriesId}/Seasons。
func (h *Handler) SeasonsHandler(c *gin.Context) {
	h = h.browse(c)
	userID := c.GetString("user_id")
	seriesUUID := h.resolveID(c.Param("seriesId"))
	series, err := h.seriesRepo.FindByIDOnly(seriesUUID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"Error": "Series not found"})
		return
	}
	items := h.buildSeasonDTOs(userID, series)
	c.JSON(http.StatusOK, QueryResult[BaseItemDto]{
		Items:            items,
		TotalRecordCount: len(items),
	})
}

// EpisodesHandler 对应 /Shows/{seriesId}/Episodes。
func (h *Handler) EpisodesHandler(c *gin.Context) {
	h = h.browse(c)
	userID := c.GetString("user_id")
	seriesUUID := h.resolveID(c.Param("seriesId"))

	seasonNum := -1
	if rawSeason := queryInsensitive(c, "Season"); rawSeason != "" {
		if n, err := strconv.Atoi(rawSeason); err == nil {
			seasonNum = n
		}
	}
	if sid := queryInsensitive(c, "SeasonId"); sid != "" {
		if resolved := h.resolveID(sid); resolved != "" {
			if _, sn, ok := parseVirtualSeasonUUID(resolved); ok {
				seasonNum = sn
			}
		}
	}

	var list []model.Media
	var err error
	if seasonNum >= 0 {
		list, err = h.mediaRepo.ListBySeriesAndSeason(seriesUUID, seasonNum)
	} else {
		list, err = h.mediaRepo.ListBySeriesID(seriesUUID)
	}
	if err != nil {
		c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
		return
	}

	startIndex := getIntQuery(c, "StartIndex", 0)
	limit := getIntQuery(c, "Limit", len(list))
	if limit <= 0 {
		limit = len(list)
	}

	// 支持 StartItemId（Emby/Hills/Yamby/Infuse 播放器连播队列常用）
	if startItemID := queryInsensitive(c, "StartItemId"); startItemID != "" {
		targetUUID := h.resolveID(startItemID)
		for idx := range list {
			if list[idx].ID == targetUUID {
				startIndex = idx
				break
			}
		}
	}

	items := make([]BaseItemDto, 0, len(list))
	for i := range list {
		ud := h.buildUserItemData(userID, &list[i])
		items = append(items, h.mapMediaToItem(&list[i], ud))
	}

	total := len(items)
	if startIndex < 0 {
		startIndex = 0
	}
	if startIndex > total {
		startIndex = total
	}
	end := startIndex + limit
	if end > total {
		end = total
	}
	paged := items[startIndex:end]
	if paged == nil {
		paged = []BaseItemDto{}
	}
	c.JSON(http.StatusOK, QueryResult[BaseItemDto]{
		Items:            paged,
		TotalRecordCount: total,
		StartIndex:       startIndex,
	})
}

// NextUpHandler 对应 /Shows/NextUp。
// 推算用户正在追看的剧集的下一集：
//   - 若指定 SeriesId，返回该剧下一待看集（若全未看返回 S1E1）；
//   - 否则按最近观看记录对每个剧集取最新观看集：未看完返回当前集，已看完返回下一集。
func (h *Handler) NextUpHandler(c *gin.Context) {
	h = h.browse(c)
	userID := c.GetString("user_id")
	limit := getIntQuery(c, "Limit", 20)
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	parentUUID := h.resolveID(queryInsensitive(c, "ParentId"))
	seriesFilterUUID := h.resolveID(queryInsensitive(c, "SeriesId"))

	if seriesFilterUUID != "" {
		nextEp := h.findNextEpisodeForSeries(userID, seriesFilterUUID)
		if nextEp == nil {
			c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
			return
		}
		dto := h.mapMediaToItem(nextEp, h.buildUserItemData(userID, nextEp))
		c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{dto}, TotalRecordCount: 1})
		return
	}

	histories, _, err := h.watchRepo.ListHistory(userID, 1, 200)
	if err != nil {
		c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
		return
	}
	seenSeries := make(map[string]bool)
	items := make([]BaseItemDto, 0, limit)
	for i := range histories {
		m := &histories[i].Media
		if m.ID == "" || m.MediaType != "episode" || m.SeriesID == "" {
			continue
		}
		if parentUUID != "" && m.LibraryID != parentUUID {
			continue
		}
		if seenSeries[m.SeriesID] {
			continue
		}
		seenSeries[m.SeriesID] = true

		var target *model.Media
		if !histories[i].Completed {
			target = m
		} else {
			target = h.findEpisodeAfter(m.SeriesID, m.SeasonNum, m.EpisodeNum)
		}
		if target == nil {
			continue
		}
		ud := h.buildUserItemData(userID, target)
		items = append(items, h.mapMediaToItem(target, ud))
		if len(items) >= limit {
			break
		}
	}
	c.JSON(http.StatusOK, QueryResult[BaseItemDto]{
		Items:            items,
		TotalRecordCount: len(items),
	})
}

func (h *Handler) findNextEpisodeForSeries(userID, seriesUUID string) *model.Media {
	eps, err := h.mediaRepo.ListBySeriesID(seriesUUID)
	if err != nil || len(eps) == 0 {
		return nil
	}
	// 找到用户在该剧最近一次观看记录
	var lastHist *model.WatchHistory
	var lastIdx = -1
	for i := range eps {
		if hst, err := h.watchRepo.GetByUserAndMedia(userID, eps[i].ID); err == nil && hst != nil {
			if lastHist == nil || hst.UpdatedAt.After(lastHist.UpdatedAt) {
				lastHist = hst
				lastIdx = i
			}
		}
	}
	if lastHist == nil {
		return &eps[0]
	}
	if !lastHist.Completed {
		return &eps[lastIdx]
	}
	if lastIdx+1 < len(eps) {
		return &eps[lastIdx+1]
	}
	return nil
}

func (h *Handler) findEpisodeAfter(seriesUUID string, seasonNum, episodeNum int) *model.Media {
	eps, err := h.mediaRepo.ListBySeriesID(seriesUUID)
	if err != nil || len(eps) == 0 {
		return nil
	}
	for i := range eps {
		ep := &eps[i]
		if ep.SeasonNum > seasonNum || (ep.SeasonNum == seasonNum && ep.EpisodeNum > episodeNum) {
			return ep
		}
	}
	return nil
}

// LatestItemsHandler 对应 /Users/{userId}/Items/Latest（首页"最新添加"）。
// 兼容电影库、剧集库和混合库：剧集库返回最近更新的 Series，电影库返回最近新增 Movie，
// 混合库或全局则合并排序返回。注意 Emby 规范该端点返回裸 JSON 数组而非 QueryResult。
func (h *Handler) LatestItemsHandler(c *gin.Context) {
	h = h.browse(c)
	userID := c.GetString("user_id")
	limit := getIntQuery(c, "Limit", 20)
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	parentUUID := h.resolveID(queryInsensitive(c, "ParentId"))
	includeTypesRaw := queryInsensitive(c, "IncludeItemTypes")
	want := h.decideTypes(splitMulti(includeTypesRaw))
	onlyUnplayed := strings.EqualFold(queryInsensitive(c, "IsPlayed"), "false")

	includeMovie := want.movie || includeTypesRaw == ""
	includeSeries := want.series || includeTypesRaw == ""

	if parentUUID != "" {
		if lib, err := h.libraryRepo.FindByID(parentUUID); err == nil {
			switch strings.ToLower(lib.Type) {
			case "tvshow", "tvshows", "series":
				if includeTypesRaw == "" {
					includeMovie = false
					includeSeries = true
				}
			case "movie", "movies":
				if includeTypesRaw == "" {
					includeMovie = true
					includeSeries = false
				}
			}
		}
	}

	items := make([]BaseItemDto, 0, limit*2)

	if includeMovie {
		var medias []model.Media
		var err error
		if parentUUID != "" {
			medias, err = h.mediaRepo.RecentNonEpisodeAll(parentUUID)
		} else {
			medias, err = h.mediaRepo.RecentNonEpisode(limit * 2)
		}
		if err == nil {
			for i := range medias {
				ud := h.buildUserItemData(userID, &medias[i])
				if onlyUnplayed && ud != nil && ud.Played {
					continue
				}
				items = append(items, h.mapMediaToItem(&medias[i], ud))
			}
		}
	}

	if includeSeries {
		var seriesList []model.Series
		var err error
		if parentUUID != "" {
			seriesList, err = h.seriesRepo.RecentUpdatedByLibrary(parentUUID, limit*2)
		} else {
			seriesList, err = h.seriesRepo.RecentUpdated(limit * 2)
		}
		if err == nil {
			for i := range seriesList {
				ud := h.buildSeriesUserItemData(userID, &seriesList[i])
				if onlyUnplayed && ud != nil && ud.Played {
					continue
				}
				items = append(items, h.mapSeriesToItem(&seriesList[i], ud))
			}
		}
	}

	sort.SliceStable(items, func(i, j int) bool {
		return items[i].DateCreated > items[j].DateCreated
	})
	if len(items) > limit {
		items = items[:limit]
	}
	c.JSON(http.StatusOK, items)
}

// ResumeHandler 对应 /Users/{userId}/Items/Resume（"继续观看"）。
func (h *Handler) ResumeHandler(c *gin.Context) {
	h = h.browse(c)
	userID := c.GetString("user_id")
	limit := getIntQuery(c, "Limit", 20)
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	startIndex := getIntQuery(c, "StartIndex", 0)
	parentUUID := h.resolveID(queryInsensitive(c, "ParentId"))
	includeTypes := splitMulti(queryInsensitive(c, "IncludeItemTypes"))

	histories, err := h.watchRepo.ContinueWatching(userID, limit+startIndex+50)
	if err != nil {
		c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
		return
	}
	items := make([]BaseItemDto, 0, len(histories))
	for i := range histories {
		m := &histories[i].Media
		if m.ID == "" {
			continue
		}
		if parentUUID != "" && m.LibraryID != parentUUID {
			continue
		}
		if len(includeTypes) > 0 {
			want := h.decideTypes(includeTypes)
			if m.MediaType == "episode" && !want.episode {
				continue
			}
			if m.MediaType != "episode" && !want.movie {
				continue
			}
		}
		ud := &UserItemData{
			PlaybackPositionTicks: secondsToTicks(histories[i].Position),
			PlayCount:             1,
			IsFavorite:            h.favoriteRepo.Exists(userID, m.ID),
			Played:                histories[i].Completed,
			Key:                   m.ID,
			LastPlayedDate:        formatEmbyTime(histories[i].UpdatedAt),
		}
		if histories[i].Duration > 0 {
			ud.PlayedPercentage = histories[i].Position / histories[i].Duration * 100.0
		}
		items = append(items, h.mapMediaToItem(m, ud))
	}
	total := len(items)
	if startIndex < 0 {
		startIndex = 0
	}
	if startIndex > total {
		startIndex = total
	}
	end := startIndex + limit
	if end > total {
		end = total
	}
	c.JSON(http.StatusOK, QueryResult[BaseItemDto]{
		Items:            items[startIndex:end],
		TotalRecordCount: total,
		StartIndex:       startIndex,
	})
}

// GenresHandler 对应 /Genres。
func (h *Handler) GenresHandler(c *gin.Context) {
	h = h.browse(c)
	parentUUID := h.resolveID(queryInsensitive(c, "ParentId"))
	searchTerm := strings.ToLower(strings.TrimSpace(queryInsensitive(c, "SearchTerm")))
	startIndex := getIntQuery(c, "StartIndex", 0)
	limit := getIntQuery(c, "Limit", 500)

	set := make(map[string]struct{}, 64)
	if medias, err := h.listAllNonEpisodeMedia(parentUUID); err == nil {
		for _, m := range medias {
			for _, g := range splitGenres(m.Genres) {
				set[g] = struct{}{}
			}
		}
	}
	if seriesList, err := h.listAllSeries(parentUUID); err == nil {
		for _, s := range seriesList {
			for _, g := range splitGenres(s.Genres) {
				set[g] = struct{}{}
			}
		}
	}

	items := make([]BaseItemDto, 0, len(set))
	for g := range set {
		if searchTerm != "" && !strings.Contains(strings.ToLower(g), searchTerm) {
			continue
		}
		items = append(items, BaseItemDto{
			Name:              g,
			Id:                h.idMap.ToEmbyID("genre:" + g),
			Type:              "Genre",
			ServerId:          h.serverID,
			IsFolder:          true,
			ImageTags:         map[string]string{},
			BackdropImageTags: []string{},
		})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	total := len(items)
	if startIndex < 0 {
		startIndex = 0
	}
	if startIndex > total {
		startIndex = total
	}
	end := startIndex + limit
	if limit <= 0 || end > total {
		end = total
	}
	c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: items[startIndex:end], TotalRecordCount: total, StartIndex: startIndex})
}

// ==================== Helpers ====================

func (h *Handler) loadPeopleForMedia(mediaUUID string) []BaseItemPerson {
	mps, err := h.mediaPersonRepo.ListByMediaID(mediaUUID)
	if err != nil {
		return nil
	}
	return h.buildPeople(mps)
}

func (h *Handler) loadPeopleForSeries(seriesUUID string) []BaseItemPerson {
	mps, err := h.mediaPersonRepo.ListBySeriesID(seriesUUID)
	if err != nil {
		return nil
	}
	return h.buildPeople(mps)
}

func (h *Handler) buildPeople(mps []model.MediaPerson) []BaseItemPerson {
	out := make([]BaseItemPerson, 0, len(mps))
	for i := range mps {
		mp := &mps[i]
		t := "Actor"
		switch strings.ToLower(mp.Role) {
		case "director":
			t = "Director"
		case "writer":
			t = "Writer"
		case "producer":
			t = "Producer"
		}
		p := BaseItemPerson{
			Name: mp.Person.Name,
			Id:   h.idMap.ToEmbyID(mp.PersonID),
			Type: t,
			Role: mp.Character,
		}
		if mp.Person.ProfileURL != "" {
			p.PrimaryImageTag = shortTag(mp.PersonID + "|" + mp.Person.ProfileURL)
		}
		if mp.Person.TMDbID > 0 {
			p.ProviderIds = map[string]string{"Tmdb": itoa(mp.Person.TMDbID)}
		}
		out = append(out, p)
	}
	return out
}

func (h *Handler) buildUserItemData(userID string, m *model.Media) *UserItemData {
	if userID == "" || m == nil {
		return nil
	}
	ud := &UserItemData{Key: m.ID}
	if hst, err := h.watchRepo.GetByUserAndMedia(userID, m.ID); err == nil && hst != nil {
		ud.PlaybackPositionTicks = secondsToTicks(hst.Position)
		ud.Played = hst.Completed
		if hst.Duration > 0 {
			ud.PlayedPercentage = hst.Position / hst.Duration * 100.0
		}
		ud.LastPlayedDate = formatEmbyTime(hst.UpdatedAt)
		if hst.Completed || hst.Position > 0 {
			ud.PlayCount = 1
		}
	}
	ud.IsFavorite = h.favoriteRepo.Exists(userID, m.ID)
	return ud
}

// buildSeriesUserItemData 计算剧集的未播集数、已播状态与收藏状态。
func (h *Handler) buildSeriesUserItemData(userID string, s *model.Series) *UserItemData {
	if userID == "" || s == nil {
		return defaultUserData("")
	}
	ud := &UserItemData{
		Key:        s.ID,
		IsFavorite: h.favoriteRepo.Exists(userID, s.ID),
	}
	eps, err := h.mediaRepo.ListBySeriesID(s.ID)
	if err != nil || len(eps) == 0 {
		ud.UnplayedItemCount = s.EpisodeCount
		return ud
	}
	unplayed := 0
	for i := range eps {
		hst, err := h.watchRepo.GetByUserAndMedia(userID, eps[i].ID)
		if err != nil || hst == nil || !hst.Completed {
			unplayed++
		}
	}
	ud.UnplayedItemCount = unplayed
	ud.Played = unplayed == 0
	if ud.Played {
		ud.PlayCount = 1
	}
	return ud
}

func boolQuery(c *gin.Context, key string) bool {
	v := strings.ToLower(queryInsensitive(c, key))
	return v == "true" || v == "1"
}

func splitAndTrim(s string) []string {
	return splitMulti(s)
}

func splitMulti(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func splitMultiPipe(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '|' || r == ',' })
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func seasonName(n int) string {
	if n <= 0 {
		return "Specials"
	}
	return "Season " + itoa(n)
}

var _ = gorm.ErrRecordNotFound
