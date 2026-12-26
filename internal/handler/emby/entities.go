package emby

import (
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/model"
)

// ==================== Persons / Studios / Genres ====================

// PersonsHandler 对应 GET /Persons。
// Infuse / VidHub / Hills / Yamby / SenPlayer / Tsukimi / Kodi 浏览演职员列表与搜索演员使用。
// 通过 PersonRepo 分页查询：既严格遵循 LibraryCatalog 分库范围，也返回真实的 SQL TotalRecordCount。
func (h *Handler) PersonsHandler(c *gin.Context) {
	h = h.browse(c)
	if h.personRepo == nil {
		c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
		return
	}
	searchTerm := strings.TrimSpace(queryInsensitive(c, "SearchTerm"))
	startIndex := getIntQuery(c, "StartIndex", 0)
	if startIndex < 0 {
		startIndex = 0
	}
	limit := getIntQuery(c, "Limit", 100)
	if limit <= 0 || limit > 500 {
		limit = 100
	}

	var (
		people []model.Person
		total  int64
		err    error
	)
	if searchTerm != "" {
		people, total, err = h.personRepo.SearchPaged(searchTerm, startIndex, limit)
	} else {
		people, total, err = h.personRepo.ListPaged(startIndex, limit)
	}
	if err != nil {
		c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}, TotalRecordCount: 0, StartIndex: startIndex})
		return
	}

	items := make([]BaseItemDto, 0, len(people))
	for i := range people {
		items = append(items, h.mapPersonToItem(&people[i]))
	}
	c.JSON(http.StatusOK, QueryResult[BaseItemDto]{
		Items:            items,
		TotalRecordCount: int(total),
		StartIndex:       startIndex,
	})
}

// PersonByNameHandler 对应 GET /Persons/:name。
func (h *Handler) PersonByNameHandler(c *gin.Context) {
	h = h.browse(c)
	if h.personRepo == nil {
		c.JSON(http.StatusNotFound, gin.H{"Error": "Person not found"})
		return
	}
	rawName := c.Param("name")
	if decoded, err := url.PathUnescape(rawName); err == nil {
		rawName = decoded
	}
	rawName = strings.TrimSpace(rawName)
	if p, err := h.personRepo.FindByName(rawName); err == nil && p != nil {
		c.JSON(http.StatusOK, h.mapPersonToItem(p))
		return
	}
	if p, err := h.personRepo.FindByID(h.resolveID(rawName)); err == nil && p != nil {
		c.JSON(http.StatusOK, h.mapPersonToItem(p))
		return
	}
	c.JSON(http.StatusNotFound, gin.H{"Error": "Person not found"})
}

// StudiosHandler 对应 GET /Studios。
func (h *Handler) StudiosHandler(c *gin.Context) {
	h = h.browse(c)
	parentUUID := h.resolveID(queryInsensitive(c, "ParentId"))
	searchTerm := strings.ToLower(strings.TrimSpace(queryInsensitive(c, "SearchTerm")))
	startIndex := getIntQuery(c, "StartIndex", 0)
	limit := getIntQuery(c, "Limit", 200)

	set := make(map[string]struct{}, 64)
	if medias, err := h.listAllNonEpisodeMedia(parentUUID); err == nil {
		for _, m := range medias {
			if s := strings.TrimSpace(m.Studio); s != "" {
				set[s] = struct{}{}
			}
		}
	}
	if seriesList, err := h.listAllSeries(parentUUID); err == nil {
		for _, s := range seriesList {
			if st := strings.TrimSpace(s.Studio); st != "" {
				set[st] = struct{}{}
			}
		}
	}

	items := make([]BaseItemDto, 0, len(set))
	for name := range set {
		if searchTerm != "" && !strings.Contains(strings.ToLower(name), searchTerm) {
			continue
		}
		items = append(items, BaseItemDto{
			Name:              name,
			Id:                h.idMap.ToEmbyID("studio:" + name),
			Type:              "Studio",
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

// StudioByNameHandler 对应 GET /Studios/:name。
func (h *Handler) StudioByNameHandler(c *gin.Context) {
	name := c.Param("name")
	if decoded, err := url.PathUnescape(name); err == nil {
		name = decoded
	}
	name = strings.TrimSpace(name)
	c.JSON(http.StatusOK, BaseItemDto{
		Name:              name,
		Id:                h.idMap.ToEmbyID("studio:" + name),
		Type:              "Studio",
		ServerId:          h.serverID,
		IsFolder:          true,
		ImageTags:         map[string]string{},
		BackdropImageTags: []string{},
	})
}

// GenreByNameHandler 对应 GET /Genres/:name。
func (h *Handler) GenreByNameHandler(c *gin.Context) {
	name := c.Param("name")
	if decoded, err := url.PathUnescape(name); err == nil {
		name = decoded
	}
	name = strings.TrimSpace(name)
	c.JSON(http.StatusOK, BaseItemDto{
		Name:              name,
		Id:                h.idMap.ToEmbyID("genre:" + name),
		Type:              "Genre",
		ServerId:          h.serverID,
		IsFolder:          true,
		ImageTags:         map[string]string{},
		BackdropImageTags: []string{},
	})
}

// ==================== Counts / Ancestors / Recommendations / Suggestions ====================

// ItemCountsHandler 对应 GET /Items/Counts。
// Kodi / VidHub / Yamby / Emby 客户端在连接后或仪表盘拉取各类型媒体数量。
func (h *Handler) ItemCountsHandler(c *gin.Context) {
	h = h.browse(c)
	movieCount, _ := h.mediaRepo.CountNonEpisode("")
	episodeCount, _ := h.mediaRepo.CountByMediaType("episode")
	seriesCount, _ := h.seriesRepo.CountByLibrary("")
	var boxSetCount int64
	if h.collectionRepo != nil {
		if colls, err := h.collectionRepo.ListAll(); err == nil {
			boxSetCount = int64(len(colls))
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"MovieCount":      movieCount,
		"SeriesCount":     seriesCount,
		"EpisodeCount":    episodeCount,
		"ArtistCount":     0,
		"ProgramCount":    0,
		"TrailerCount":    0,
		"SongCount":       0,
		"AlbumCount":      0,
		"MusicVideoCount": 0,
		"BoxSetCount":     boxSetCount,
		"BookCount":       0,
		"ItemCount":       movieCount + seriesCount + episodeCount + boxSetCount,
	})
}

// AncestorsHandler 对应 GET /Items/:id/Ancestors 与 /Users/:userId/Items/:id/Ancestors。
func (h *Handler) AncestorsHandler(c *gin.Context) {
	h = h.browse(c)
	userID := c.GetString("user_id")
	uuid := h.resolveID(c.Param("id"))
	ancestors := make([]BaseItemDto, 0, 4)

	// Virtual Season → Series → Library
	if seriesUUID, _, ok := parseVirtualSeasonUUID(uuid); ok {
		if s, err := h.seriesRepo.FindByIDOnly(seriesUUID); err == nil {
			ancestors = append(ancestors, h.mapSeriesToItem(s, h.buildSeriesUserItemData(userID, s)))
			if lib, err := h.libraryRepo.FindByID(s.LibraryID); err == nil {
				ancestors = append(ancestors, h.mapLibraryToView(lib))
			}
		}
		c.JSON(http.StatusOK, ancestors)
		return
	}

	// Media → (Season → Series →) Library
	if m, err := h.mediaRepo.FindByID(uuid); err == nil {
		if m.MediaType == "episode" && m.SeriesID != "" {
			if s, err := h.seriesRepo.FindByIDOnly(m.SeriesID); err == nil {
				ancestors = append(ancestors, h.buildSingleSeasonDTO(userID, s, m.SeasonNum))
				ancestors = append(ancestors, h.mapSeriesToItem(s, h.buildSeriesUserItemData(userID, s)))
			}
		}
		if lib, err := h.libraryRepo.FindByID(m.LibraryID); err == nil {
			ancestors = append(ancestors, h.mapLibraryToView(lib))
		}
		c.JSON(http.StatusOK, ancestors)
		return
	}

	// Series → Library
	if s, err := h.seriesRepo.FindByIDOnly(uuid); err == nil {
		if lib, err := h.libraryRepo.FindByID(s.LibraryID); err == nil {
			ancestors = append(ancestors, h.mapLibraryToView(lib))
		}
	}
	c.JSON(http.StatusOK, ancestors)
}

// MoviesRecommendationsHandler 对应 GET /Movies/Recommendations。
func (h *Handler) MoviesRecommendationsHandler(c *gin.Context) {
	h = h.browse(c)
	userID := c.GetString("user_id")
	itemLimit := getIntQuery(c, "ItemLimit", 8)
	if itemLimit <= 0 || itemLimit > 50 {
		itemLimit = 8
	}
	out := make([]gin.H, 0, 2)
	if highRated, err := h.mediaRepo.ListHighRated(itemLimit, 7.0); err == nil && len(highRated) > 0 {
		items := make([]BaseItemDto, 0, len(highRated))
		for i := range highRated {
			items = append(items, h.mapMediaToItem(&highRated[i], h.buildUserItemData(userID, &highRated[i])))
		}
		out = append(out, gin.H{
			"Items":              items,
			"RecommendationType": "SimilarToRecentlyPlayed",
			"BaselineItemName":   "高分佳片",
			"CategoryId":         h.idMap.ToEmbyID("rec:high_rated"),
		})
	}
	if recent, err := h.mediaRepo.RecentNonEpisode(itemLimit); err == nil && len(recent) > 0 {
		items := make([]BaseItemDto, 0, len(recent))
		for i := range recent {
			items = append(items, h.mapMediaToItem(&recent[i], h.buildUserItemData(userID, &recent[i])))
		}
		out = append(out, gin.H{
			"Items":              items,
			"RecommendationType": "SimilarToLikedItem",
			"BaselineItemName":   "近期上新",
			"CategoryId":         h.idMap.ToEmbyID("rec:recent"),
		})
	}
	c.JSON(http.StatusOK, out)
}

// SuggestionsHandler 对应 GET /Users/:userId/Suggestions 与 GET /Items/Suggestions。
func (h *Handler) SuggestionsHandler(c *gin.Context) {
	h = h.browse(c)
	userID := c.GetString("user_id")
	limit := getIntQuery(c, "Limit", 20)
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	items := make([]BaseItemDto, 0, limit)
	if medias, err := h.mediaRepo.ListHighRated(limit, 0); err == nil {
		for i := range medias {
			items = append(items, h.mapMediaToItem(&medias[i], h.buildUserItemData(userID, &medias[i])))
		}
	}
	if len(items) < limit {
		if seriesList, err := h.seriesRepo.RecentUpdated(limit - len(items)); err == nil {
			for i := range seriesList {
				items = append(items, h.mapSeriesToItem(&seriesList[i], h.buildSeriesUserItemData(userID, &seriesList[i])))
			}
		}
	}
	if len(items) > limit {
		items = items[:limit]
	}
	c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: items, TotalRecordCount: len(items)})
}

// ==================== Playlists ====================

// ListPlaylistsHandler 对应 GET /emby/Playlists，仅返回当前用户的播放列表。
func (h *Handler) ListPlaylistsHandler(c *gin.Context) {
	h = h.browse(c)
	if h.playlistRepo == nil {
		c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
		return
	}
	userID := c.GetString("user_id")
	q := h.parseItemsQuery(c)
	q.includeTypes = []string{"Playlist"}
	pls, err := h.playlistRepo.ListByUserID(userID)
	if err != nil {
		c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
		return
	}
	items := make([]BaseItemDto, 0, len(pls))
	for i := range pls {
		dto := h.mapPlaylistToItem(&pls[i])
		if h.matchesPostFilters(dto, pls[i].ID, q) {
			items = append(items, dto)
		}
	}
	h.writeItemsResult(c, items, q)
}

// CreatePlaylistHandler 对应 POST /Playlists。
func (h *Handler) CreatePlaylistHandler(c *gin.Context) {
	h = h.browse(c)
	if h.playlistRepo == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"Error": "Playlists unavailable"})
		return
	}
	userID := c.GetString("user_id")
	var req struct {
		Name string   `json:"Name"`
		Ids  []string `json:"Ids"`
	}
	_ = c.ShouldBindJSON(&req)
	name := strings.TrimSpace(nvl(req.Name, queryInsensitive(c, "Name")))
	if name == "" {
		name = "新建播放列表"
	}
	pl := &model.Playlist{UserID: userID, Name: name}
	if err := h.playlistRepo.Create(pl); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"Error": err.Error()})
		return
	}
	ids := req.Ids
	if rawIDs := queryInsensitive(c, "Ids"); rawIDs != "" {
		ids = append(ids, splitMulti(rawIDs)...)
	}
	for idx, rawID := range ids {
		mediaUUID := h.resolveID(rawID)
		if _, err := h.mediaRepo.FindByID(mediaUUID); err == nil {
			_ = h.playlistRepo.AddItem(&model.PlaylistItem{
				PlaylistID: pl.ID,
				MediaID:    mediaUUID,
				SortOrder:  idx + 1,
			})
		}
	}
	c.JSON(http.StatusOK, gin.H{"Id": h.idMap.ToEmbyID(pl.ID)})
}

// PlaylistItemsHandler 对应 GET /Playlists/:id/Items。
func (h *Handler) PlaylistItemsHandler(c *gin.Context) {
	h = h.browse(c)
	if h.playlistRepo == nil {
		c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
		return
	}
	userID := c.GetString("user_id")
	uuid := h.resolveID(c.Param("id"))
	pl, err := h.playlistRepo.FindByID(uuid)
	if err != nil || pl.UserID != userID {
		c.JSON(http.StatusNotFound, gin.H{"Error": "Playlist not found"})
		return
	}
	q := h.parseItemsQuery(c)
	h.listPlaylistChildren(c, userID, q, pl)
}

// AddToPlaylistHandler 对应 POST /Playlists/:id/Items。
func (h *Handler) AddToPlaylistHandler(c *gin.Context) {
	h = h.browse(c)
	if h.playlistRepo == nil {
		c.Status(http.StatusNoContent)
		return
	}
	userID := c.GetString("user_id")
	uuid := h.resolveID(c.Param("id"))
	pl, err := h.playlistRepo.FindByID(uuid)
	if err != nil || pl.UserID != userID {
		c.JSON(http.StatusNotFound, gin.H{"Error": "Playlist not found"})
		return
	}
	order := h.playlistRepo.GetMaxSortOrder(pl.ID)
	for _, rawID := range splitMulti(queryInsensitive(c, "Ids")) {
		mediaUUID := h.resolveID(rawID)
		if _, err := h.mediaRepo.FindByID(mediaUUID); err == nil {
			order++
			_ = h.playlistRepo.AddItem(&model.PlaylistItem{
				PlaylistID: pl.ID,
				MediaID:    mediaUUID,
				SortOrder:  order,
			})
		}
	}
	c.Status(http.StatusNoContent)
}

// RemoveFromPlaylistHandler 对应 DELETE /Playlists/:id/Items。
func (h *Handler) RemoveFromPlaylistHandler(c *gin.Context) {
	h = h.browse(c)
	if h.playlistRepo == nil {
		c.Status(http.StatusNoContent)
		return
	}
	userID := c.GetString("user_id")
	uuid := h.resolveID(c.Param("id"))
	pl, err := h.playlistRepo.FindByID(uuid)
	if err != nil || pl.UserID != userID {
		c.JSON(http.StatusNotFound, gin.H{"Error": "Playlist not found"})
		return
	}
	for _, rawID := range splitMulti(queryInsensitive(c, "EntryIds", "Ids")) {
		_ = h.playlistRepo.RemoveItem(pl.ID, h.resolveID(rawID))
	}
	c.Status(http.StatusNoContent)
}

// ==================== 详情附属 & 客户端兼容性辅助端点 ====================

// ThemeMediaHandler 对应 GET /Items/:id/ThemeMedia。
func (h *Handler) ThemeMediaHandler(c *gin.Context) {
	empty := QueryResult[BaseItemDto]{Items: []BaseItemDto{}, TotalRecordCount: 0}
	c.JSON(http.StatusOK, gin.H{
		"ThemeVideosResult":     empty,
		"ThemeSongsResult":      empty,
		"SoundtrackSongsResult": empty,
	})
}

// EmptyQueryResultHandler 对应 ThemeSongs / ThemeVideos / CriticReviews / LiveTv/Channels 等。
func (h *Handler) EmptyQueryResultHandler(c *gin.Context) {
	c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}, TotalRecordCount: 0})
}

// EmptyArrayHandler 对应 SyncPlay/List / Plugins / ScheduledTasks / GroupingOptions 等。
func (h *Handler) EmptyArrayHandler(c *gin.Context) {
	c.JSON(http.StatusOK, []gin.H{})
}

// ExternalIdInfosHandler 对应 GET /Items/:id/ExternalIdInfos。
func (h *Handler) ExternalIdInfosHandler(c *gin.Context) {
	h = h.browse(c)
	uuid := h.resolveID(c.Param("id"))
	infos := make([]gin.H, 0, 2)
	if m, err := h.mediaRepo.FindByID(uuid); err == nil {
		if m.TMDbID > 0 {
			infos = append(infos, gin.H{"Name": "TheMovieDb", "Key": "Tmdb", "UrlFormatString": "https://www.themoviedb.org/movie/{0}"})
		}
		if m.IMDbID != "" {
			infos = append(infos, gin.H{"Name": "IMDb", "Key": "Imdb", "UrlFormatString": "https://www.imdb.com/title/{0}"})
		}
	} else if s, err := h.seriesRepo.FindByIDOnly(uuid); err == nil {
		if s.TMDbID > 0 {
			infos = append(infos, gin.H{"Name": "TheMovieDb", "Key": "Tmdb", "UrlFormatString": "https://www.themoviedb.org/tv/{0}"})
		}
		if s.IMDbID != "" {
			infos = append(infos, gin.H{"Name": "IMDb", "Key": "Imdb", "UrlFormatString": "https://www.imdb.com/title/{0}"})
		}
	}
	c.JSON(http.StatusOK, infos)
}

// LiveTvInfoHandler 对应 GET /LiveTv/Info。
func (h *Handler) LiveTvInfoHandler(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"Services":     []gin.H{},
		"IsEnabled":    false,
		"EnabledUsers": []string{},
	})
}

// DevicesInfoHandler 对应 GET /Devices/Info。
func (h *Handler) DevicesInfoHandler(c *gin.Context) {
	ah := extractAuthHeader(c)
	c.JSON(http.StatusOK, gin.H{
		"Id":               nvl(queryInsensitive(c, "Id"), ah.DeviceId),
		"Name":             ah.Device,
		"AppName":          ah.Client,
		"AppVersion":       ah.Version,
		"LastUserName":     c.GetString("username"),
		"LastUserId":       h.idMap.ToEmbyID(c.GetString("user_id")),
		"DateLastActivity": formatEmbyTime(nowUTC()),
	})
}

// NoContentHandler 通用 204 响应（如 Sessions/Playing/Ping、User Configuration 更新等）。
func (h *Handler) NoContentHandler(c *gin.Context) {
	c.Status(http.StatusNoContent)
}

// ==================== 进程内 DisplayPreferences 持久化 ====================

var displayPrefsStore = struct {
	mu   sync.RWMutex
	data map[string]map[string]any
}{
	data: make(map[string]map[string]any),
}

func displayPrefKey(userID, prefID, client string) string {
	return userID + "|" + strings.ToLower(prefID) + "|" + strings.ToLower(client)
}

// GetDisplayPreferencesHandler 对应 GET /DisplayPreferences/:id。
func (h *Handler) GetDisplayPreferencesHandler(c *gin.Context) {
	id := c.Param("id")
	client := nvl(queryInsensitive(c, "client"), c.GetString("emby_client"))
	key := displayPrefKey(c.GetString("user_id"), id, client)

	displayPrefsStore.mu.RLock()
	saved, ok := displayPrefsStore.data[key]
	displayPrefsStore.mu.RUnlock()

	if ok && saved != nil {
		c.JSON(http.StatusOK, saved)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"Id":                    id,
		"Client":                client,
		"SortBy":                "SortName",
		"SortOrder":             "Ascending",
		"RememberIndexing":      false,
		"RememberSorting":       false,
		"PrimaryImageHeight":    250,
		"PrimaryImageWidth":     250,
		"ShowBackdrop":          true,
		"ShowSidebar":           false,
		"ScrollDirection":       "Horizontal",
		"CustomPrefs":           gin.H{},
	})
}

// UpdateDisplayPreferencesHandler 对应 POST /DisplayPreferences/:id。
func (h *Handler) UpdateDisplayPreferencesHandler(c *gin.Context) {
	id := c.Param("id")
	client := nvl(queryInsensitive(c, "client"), c.GetString("emby_client"))
	key := displayPrefKey(c.GetString("user_id"), id, client)

	var body map[string]any
	if err := c.ShouldBindJSON(&body); err == nil && body != nil {
		body["Id"] = id
		if _, hasCustom := body["CustomPrefs"]; !hasCustom {
			body["CustomPrefs"] = map[string]any{}
		}
		displayPrefsStore.mu.Lock()
		displayPrefsStore.data[key] = body
		displayPrefsStore.mu.Unlock()
	}
	c.Status(http.StatusNoContent)
}
