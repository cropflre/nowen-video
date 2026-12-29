package emby

import (
	"crypto/sha1"
	"crypto/subtle"
	"encoding/hex"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"github.com/nowen-video/nowen-video/internal/service"
	"go.uber.org/zap"
)

// LibraryScanner 抽象媒体库扫描触发器，便于 Emby 兼容层响应 /Library/Refresh 等刷新请求并在单测中替身注入。
type LibraryScanner interface {
	Scan(id string) error
}

// Handler 聚合 Emby 兼容层所需的全部依赖。
type Handler struct {
	cfg    *config.Config
	logger *zap.SugaredLogger
	idMap  *IDMapper

	// 业务服务（只复用，不新建）
	auth           *service.AuthService
	stream         *service.StreamService
	libraryScanner LibraryScanner

	// 仓储（只读为主）
	userRepo        *repository.UserRepo
	libraryRepo     *repository.LibraryRepo
	mediaRepo       *repository.MediaRepo
	seriesRepo      *repository.SeriesRepo
	watchRepo       *repository.WatchHistoryRepo
	favoriteRepo    *repository.FavoriteRepo
	personRepo      *repository.PersonRepo
	mediaPersonRepo *repository.MediaPersonRepo
	collectionRepo  *repository.MovieCollectionRepo
	playlistRepo    *repository.PlaylistRepo
	mediaProbeRepo  *repository.MediaProbeRepo
	apiKeyRepo      *repository.EmbyAPIKeyRepo

	// 固定的 ServerId（基于 JWTSecret 派生，重启稳定）
	serverID string

	// 客户端上报的播放能力（Hills / Yamby 等会在登录后 POST
	// /Sessions/Capabilities/Full 上报 DeviceProfile）。进程内内存态即可。
	caps *clientCapabilityStore

	// 懒加载预热节流（服务重启或新扫描入库后，避免客户端持旧数字 ID 404）
	warmupMu   *sync.Mutex
	lastWarmup *time.Time

	// WebSocket 集线器（用于推送播放状态与媒体库变更）
	wsHub *WSHub
}

// NewHandler 构造 Emby 兼容层。
// 复用现有 service / repository 层，不做侵入性改动。
func NewHandler(
	cfg *config.Config,
	logger *zap.SugaredLogger,
	auth *service.AuthService,
	stream *service.StreamService,
	repos *repository.Repositories,
) *Handler {
	var zero time.Time
	h := &Handler{
		cfg:             cfg,
		logger:          logger,
		idMap:           NewIDMapper(),
		auth:            auth,
		stream:          stream,
		userRepo:        repos.User,
		libraryRepo:     repos.Library,
		mediaRepo:       repos.Media,
		seriesRepo:      repos.Series,
		watchRepo:       repos.WatchHistory,
		favoriteRepo:    repos.Favorite,
		personRepo:      repos.Person,
		mediaPersonRepo: repos.MediaPerson,
		collectionRepo:  repos.MovieCollection,
		playlistRepo:    repos.Playlist,
		mediaProbeRepo:  repos.MediaProbe,
		apiKeyRepo:      repos.EmbyAPIKey,
		serverID:        deriveServerID(cfg),
		caps:            newClientCapabilityStore(),
		warmupMu:        &sync.Mutex{},
		lastWarmup:      &zero,
	}
	return h
}

// WarmupAllFromDB 同步预热全量实体的 Emby ID 映射（Library / Media / Series / Season /
// User / Person / MovieCollection / Playlist），避免服务重启后第三方客户端缓存数字 ID 404。
func (h *Handler) WarmupAllFromDB() {
	if h == nil || h.idMap == nil {
		return
	}
	if h.warmupMu != nil {
		h.warmupMu.Lock()
		defer h.warmupMu.Unlock()
		*h.lastWarmup = time.Now()
	}

	var libCount, mediaCount, seriesCount, seasonCount, userCount, personCount, collCount int

	if h.libraryRepo != nil {
		if libs, err := h.libraryRepo.List(); err == nil {
			for i := range libs {
				_ = h.idMap.ToEmbyID(libs[i].ID)
			}
			libCount = len(libs)
		}
	}
	if h.userRepo != nil {
		if users, err := h.userRepo.List(); err == nil {
			for i := range users {
				_ = h.idMap.ToEmbyID(users[i].ID)
			}
			userCount = len(users)
		}
	}
	if h.mediaRepo != nil && h.mediaRepo.DB() != nil {
		var ids []string
		if err := h.mediaRepo.DB().Model(&model.Media{}).Pluck("id", &ids).Error; err == nil {
			h.idMap.RegisterMany(ids)
			mediaCount = len(ids)
		}
		// 同时预热剧集的虚拟 Season ID（seriesID|season|N）
		type seasonPair struct {
			SeriesID  string
			SeasonNum int
		}
		var pairs []seasonPair
		if err := h.mediaRepo.DB().Model(&model.Media{}).
			Select("DISTINCT series_id, season_num").
			Where("series_id != ''").
			Scan(&pairs).Error; err == nil {
			for _, p := range pairs {
				_ = h.idMap.ToEmbyID(virtualSeasonUUID(p.SeriesID, p.SeasonNum))
			}
			seasonCount = len(pairs)
		}
		// 预热 Media 的 Genre / Studio 派生 ID（确保重启后 GenreIds / StudioIds 筛选不失效）
		type mediaMeta struct {
			Genres string
			Studio string
		}
		var mMeta []mediaMeta
		if err := h.mediaRepo.DB().Model(&model.Media{}).
			Select("genres, studio").
			Where("genres != '' OR studio != ''").
			Scan(&mMeta).Error; err == nil {
			for _, mm := range mMeta {
				for _, g := range splitGenres(mm.Genres) {
					_ = h.idMap.ToEmbyID("genre:" + g)
				}
				if st := strings.TrimSpace(mm.Studio); st != "" {
					_ = h.idMap.ToEmbyID("studio:" + st)
				}
			}
		}
	}
	if h.seriesRepo != nil && h.seriesRepo.DB() != nil {
		var ids []string
		if err := h.seriesRepo.DB().Model(&model.Series{}).Pluck("id", &ids).Error; err == nil {
			h.idMap.RegisterMany(ids)
			seriesCount = len(ids)
		}
		type seriesMeta struct {
			Genres string
			Studio string
		}
		var sMeta []seriesMeta
		if err := h.seriesRepo.DB().Model(&model.Series{}).
			Select("genres, studio").
			Where("genres != '' OR studio != ''").
			Scan(&sMeta).Error; err == nil {
			for _, sm := range sMeta {
				for _, g := range splitGenres(sm.Genres) {
					_ = h.idMap.ToEmbyID("genre:" + g)
				}
				if st := strings.TrimSpace(sm.Studio); st != "" {
					_ = h.idMap.ToEmbyID("studio:" + st)
				}
			}
		}
	}
	if h.personRepo != nil && h.userRepo != nil && h.userRepo.DB() != nil {
		var ids []string
		if err := h.userRepo.DB().Model(&model.Person{}).Pluck("id", &ids).Error; err == nil {
			h.idMap.RegisterMany(ids)
			personCount = len(ids)
		}
	}
	if h.collectionRepo != nil && h.userRepo != nil && h.userRepo.DB() != nil {
		var ids []string
		if err := h.userRepo.DB().Model(&model.MovieCollection{}).Pluck("id", &ids).Error; err == nil {
			h.idMap.RegisterMany(ids)
			collCount = len(ids)
		}
	}
	if h.playlistRepo != nil && h.userRepo != nil && h.userRepo.DB() != nil {
		var ids []string
		if err := h.userRepo.DB().Model(&model.Playlist{}).Pluck("id", &ids).Error; err == nil {
			h.idMap.RegisterMany(ids)
		}
	}

	if h.logger != nil {
		h.logger.Infof("[emby] ID 映射预热完成: Library=%d Media=%d Series=%d Season=%d User=%d Person=%d Collection=%d",
			libCount, mediaCount, seriesCount, seasonCount, userCount, personCount, collCount)
	}
}

// resolveID 将客户端传回的 Emby ID 还原为内部 UUID。
// 若遇到未知数字 ID（例如重启后或新扫描入库的条目），节流触发一次增量 DB 预热后再解析。
func (h *Handler) resolveID(embyID string) string {
	if h == nil || h.idMap == nil {
		return embyID
	}
	resolved := h.idMap.Resolve(embyID)
	if resolved != embyID || !isAllDigits(embyID) {
		return resolved
	}
	// 数字 ID 未命中缓存：节流触发一次 DB 预热（最多 5 秒一次）
	if h.warmupMu != nil && h.lastWarmup != nil {
		h.warmupMu.Lock()
		needWarmup := time.Since(*h.lastWarmup) > 5*time.Second
		h.warmupMu.Unlock()
		if needWarmup {
			h.WarmupAllFromDB()
			return h.idMap.Resolve(embyID)
		}
	}
	return resolved
}

// ServerID 派生稳定的 ServerId（Emby 客户端会把 ServerId 存入本地缓存，
// 重启后仍需保持一致以免用户反复重新配对）。
func (h *Handler) ServerID() string { return h.serverID }

// DeriveServerID 暴露稳定的 ServerId 派生逻辑给进程启动代码（例如 UDP 7359
// 自动发现需要与兼容层使用同一个 Id）。同一份配置下结果恒定。
func DeriveServerID(cfg *config.Config) string { return deriveServerID(cfg) }

// IDMapper 提供给其他包使用的映射器（例如路由层需要反向解析）。
func (h *Handler) IDMapper() *IDMapper { return h.idMap }

// SetLibraryService 注入媒体库扫描服务，用于响应 MoviePilot 等外部工具的 /Library/Refresh 刷新请求。
func (h *Handler) SetLibraryService(svc LibraryScanner) {
	if h == nil {
		return
	}
	h.libraryScanner = svc
}

// SetAPIKeyRepo 允许在单测或定制装配中注入静态 Emby API 密钥仓储。
func (h *Handler) SetAPIKeyRepo(repo *repository.EmbyAPIKeyRepo) {
	if h == nil {
		return
	}
	h.apiKeyRepo = repo
}

// authenticateAPIKey 校验 Emby 兼容静态 API 密钥并返回绑定用户身份。
// 校验规则：哈希恒定时间比对 -> 密钥未吊销且未过期 -> 绑定用户存在、未禁用且非儿童账号。
func (h *Handler) authenticateAPIKey(rawKey, clientIP string) (*EmbyAPIKeyIdentity, bool) {
	if h == nil || h.apiKeyRepo == nil || h.userRepo == nil {
		return nil, false
	}
	trimmed := strings.TrimSpace(rawKey)
	if trimmed == "" {
		return nil, false
	}
	keyHash := model.HashEmbyAPIKey(trimmed)
	rec, err := h.apiKeyRepo.FindByHash(keyHash)
	if err != nil || rec == nil {
		return nil, false
	}
	if subtle.ConstantTimeCompare([]byte(keyHash), []byte(rec.KeyHash)) != 1 {
		return nil, false
	}
	now := time.Now()
	if !rec.IsActive(now) {
		return nil, false
	}
	user, err := h.userRepo.FindByID(rec.UserID)
	if err != nil || user == nil || user.Disabled || user.ChildMode {
		return nil, false
	}
	h.apiKeyRepo.TouchUsage(rec.ID, clientIP, now)
	return &EmbyAPIKeyIdentity{
		KeyID:    rec.ID,
		AppName:  nvl(rec.AppName, rec.Name),
		UserID:   user.ID,
		Username: user.Username,
		Role:     user.Role,
	}, true
}

// isAPIKeyStillValid 供 WebSocket 长连接按消息实时复核静态 API 密钥与绑定账号状态。
func (h *Handler) isAPIKeyStillValid(keyID, userID string) bool {
	if h == nil || h.apiKeyRepo == nil || h.userRepo == nil || keyID == "" || userID == "" {
		return false
	}
	rec, err := h.apiKeyRepo.FindByID(keyID)
	if err != nil || rec == nil || !rec.IsActive(time.Now()) || rec.UserID != userID {
		return false
	}
	user, err := h.userRepo.FindByID(userID)
	return err == nil && user != nil && !user.Disabled && !user.ChildMode
}

// canUserViewLibrary 检查用户是否有权查看指定媒体库（供 WebSocket LibraryChanged 分库隔离使用）。
func (h *Handler) canUserViewLibrary(userID, libraryID string) bool {
	if userID == "" || libraryID == "" || h.userRepo == nil || h.userRepo.DB() == nil {
		return false
	}
	policy, err := service.NewChildCatalog(h.userRepo.DB()).Policy(userID)
	if err != nil || policy.ChildMode {
		return false
	}
	if policy.Libraries == nil {
		return true
	}
	return slices.Contains(policy.Libraries, libraryID)
}

// AttachLibraryEvents 订阅主服务 WSHub 的媒体库变更与扫描完成事件
// （EventLibraryUpdated / EventLibraryDeleted / EventScanCompleted），
// 按用户分库权限转发为 Emby 协议的 LibraryChanged WebSocket 推送，并节流刷新 IDMapper。
func (h *Handler) AttachLibraryEvents(appHub *service.WSHub) func() {
	if h == nil || appHub == nil {
		return func() {}
	}
	var dedupMu sync.Mutex
	lastNotified := make(map[string]time.Time)
	shouldEmit := func(key string) bool {
		dedupMu.Lock()
		defer dedupMu.Unlock()
		now := time.Now()
		if prev, ok := lastNotified[key]; ok && now.Sub(prev) < 200*time.Millisecond {
			return false
		}
		lastNotified[key] = now
		return true
	}
	triggerWarmupThrottled := func() {
		if h.warmupMu == nil || h.lastWarmup == nil {
			go h.WarmupAllFromDB()
			return
		}
		h.warmupMu.Lock()
		need := time.Since(*h.lastWarmup) > 5*time.Second
		h.warmupMu.Unlock()
		if need {
			go h.WarmupAllFromDB()
		}
	}

	handleLibraryEvent := func(evt service.WSEvent) {
		var data service.LibraryChangedData
		switch v := evt.Data.(type) {
		case *service.LibraryChangedData:
			if v != nil {
				data = *v
			}
		case service.LibraryChangedData:
			data = v
		}
		if data.LibraryID == "" {
			return
		}
		embyLibID := h.idMap.ToEmbyID(data.LibraryID)
		if evt.Type == service.EventLibraryDeleted || strings.EqualFold(data.Action, "deleted") {
			if shouldEmit("del|" + data.LibraryID) {
				if h.wsHub != nil {
					h.wsHub.BroadcastLibraryChangedForLibrary(data.LibraryID, nil, nil, []string{embyLibID})
				}
			}
			return
		}
		triggerWarmupThrottled()
		if !shouldEmit("upd|" + data.LibraryID) {
			return
		}
		if h.wsHub != nil {
			if strings.EqualFold(data.Action, "added") || strings.EqualFold(data.Action, "created") {
				h.wsHub.BroadcastLibraryChangedForLibrary(data.LibraryID, []string{embyLibID}, nil, nil)
			} else {
				h.wsHub.BroadcastLibraryChangedForLibrary(data.LibraryID, nil, []string{embyLibID}, nil)
			}
		}
	}

	handleScanCompleted := func(evt service.WSEvent) {
		var data service.ScanProgressData
		switch v := evt.Data.(type) {
		case *service.ScanProgressData:
			if v != nil {
				data = *v
			}
		case service.ScanProgressData:
			data = v
		}
		if data.LibraryID == "" {
			return
		}
		triggerWarmupThrottled()
		if !shouldEmit("upd|" + data.LibraryID) {
			return
		}
		embyLibID := h.idMap.ToEmbyID(data.LibraryID)
		if h.wsHub != nil {
			h.wsHub.BroadcastLibraryChangedForLibrary(data.LibraryID, nil, []string{embyLibID}, nil)
		}
	}

	unsubUpdated := appHub.SubscribeInternal(service.EventLibraryUpdated, handleLibraryEvent)
	unsubDeleted := appHub.SubscribeInternal(service.EventLibraryDeleted, handleLibraryEvent)
	unsubScan := appHub.SubscribeInternal(service.EventScanCompleted, handleScanCompleted)
	return func() {
		unsubUpdated()
		unsubDeleted()
		unsubScan()
	}
}

// deriveServerID 基于 JWTSecret 派生一个 40 位 hex 字符串作为 ServerId。
// 不直接暴露 secret。
func deriveServerID(cfg *config.Config) string {
	seed := cfg.Secrets.JWTSecret
	if seed == "" {
		seed = "nowen-video-server"
	}
	sum := sha1.Sum([]byte("nowen-video-server-id|" + seed))
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

// ==================== Library → View 映射 ====================

// mapLibraryToView 把 nowen Library 转成 Emby 左侧导航里的 "View"（CollectionFolder）。
func (h *Handler) mapLibraryToView(lib *model.Library) BaseItemDto {
	collType := "movies"
	childCount := 0
	switch strings.ToLower(lib.Type) {
	case "tvshow", "tvshows", "series":
		collType = "tvshows"
		if n, err := h.seriesRepo.CountByLibrary(lib.ID); err == nil {
			childCount = int(n)
		}
	case "music":
		collType = "music"
	case "photo", "photos":
		collType = "photos"
	case "mixed":
		collType = "mixed"
	default:
		if n, err := h.mediaRepo.CountNonEpisodeByLibrary(lib.ID); err == nil {
			childCount = int(n)
		}
	}
	return BaseItemDto{
		Name:               lib.Name,
		ServerId:           h.serverID,
		Id:                 h.idMap.ToEmbyID(lib.ID),
		IsFolder:           true,
		Type:               "CollectionFolder",
		CollectionType:     collType,
		LocationType:       "FileSystem",
		Path:               lib.Path,
		DateCreated:        formatEmbyTime(lib.CreatedAt),
		ChildCount:         childCount,
		RecursiveItemCount: childCount,
		ImageTags:          map[string]string{},
		BackdropImageTags:  []string{},
		UserData:           defaultUserData(lib.ID),
	}
}

// mapMediaToItem 将 Media（电影或剧集单集）转成 Emby BaseItemDto。
// kind = "Movie" / "Episode" / "Video"。
func (h *Handler) mapMediaToItem(m *model.Media, userData *UserItemData) BaseItemDto {
	itemType := "Movie"
	mediaType := "Video"
	if m.MediaType == "episode" {
		itemType = "Episode"
	}
	if userData == nil {
		userData = defaultUserData(m.ID)
	}

	sortName := m.SortTitle
	if sortName == "" {
		sortName = m.Title
	}
	width := parseResolutionWidth(m.Resolution)
	height := parseResolutionHeight(m.Resolution)
	isHD := height >= 720 || width >= 1280

	item := BaseItemDto{
		Name:                    m.Title,
		OriginalTitle:           m.OrigTitle,
		ServerId:                h.serverID,
		Id:                      h.idMap.ToEmbyID(m.ID),
		Etag:                    shortTag(m.ID + "|" + m.UpdatedAt.UTC().String()),
		CanDownload:             true,
		PlayAccess:              "Full",
		SortName:                sortName,
		Overview:                m.Overview,
		OfficialRating:          m.MPAA,
		ProductionYear:          m.Year,
		PremiereDate:            m.Premiered,
		CommunityRating:         m.Rating,
		RunTimeTicks:            secondsToTicks(m.Duration),
		IsFolder:                false,
		Type:                    itemType,
		MediaType:               mediaType,
		VideoType:               "VideoFile",
		LocationType:            "FileSystem",
		Path:                    m.FilePath,
		DateCreated:             formatEmbyTime(m.CreatedAt),
		ParentId:                h.idMap.ToEmbyID(m.LibraryID),
		ProviderIds:             buildProviderIds(m),
		Genres:                  splitGenres(m.Genres),
		GenreItems:              h.genresToNameIdPairs(splitGenres(m.Genres)),
		ImageTags:               ensureImageTags(buildImageTags(m)),
		BackdropImageTags:       buildBackdropImageTags(m),
		UserData:                userData,
		Width:                   width,
		Height:                  height,
		IsHD:                    isHD,
		HasSubtitles:            strings.TrimSpace(m.SubtitlePaths) != "",
		Container:               containerFromPath(m.FilePath),
		PrimaryImageAspectRatio: 0.6666667,
	}

	// 时长 fallback：如果没有秒级时长但有分钟级 Runtime，使用它
	if item.RunTimeTicks == 0 && m.Runtime > 0 {
		item.RunTimeTicks = minutesToTicks(m.Runtime)
	}

	if m.Tagline != "" {
		item.Taglines = []string{m.Tagline}
	}
	if m.Studio != "" {
		item.Studios = []NameIdPair{{Name: m.Studio, Id: h.idMap.ToEmbyID("studio:" + m.Studio)}}
	}

	// 剧集字段：补全 SeriesName / SeasonId / SeasonName / SeriesPrimaryImageTag / ParentBackdrop
	if itemType == "Episode" {
		item.IndexNumber = m.EpisodeNum
		item.ParentIndexNumber = m.SeasonNum
		item.PrimaryImageAspectRatio = 1.7777778
		if m.EpisodeTitle != "" {
			item.Name = m.EpisodeTitle
		}
		if m.SeriesID != "" {
			seriesEmbyID := h.idMap.ToEmbyID(m.SeriesID)
			seasonEmbyID := h.idMap.ToEmbyID(virtualSeasonUUID(m.SeriesID, m.SeasonNum))
			item.SeriesId = seriesEmbyID
			item.SeasonId = seasonEmbyID
			item.ParentId = seasonEmbyID
			item.SeasonName = seasonName(m.SeasonNum)
			if m.Series != nil && m.Series.ID != "" {
				item.SeriesName = m.Series.Title
				seriesTags := buildSeriesImageTags(m.Series)
				if tag := seriesTags["Primary"]; tag != "" {
					item.SeriesPrimaryImageTag = tag
				}
				if bgs := buildSeriesBackdropImageTags(m.Series); len(bgs) > 0 {
					item.ParentBackdropImageTags = bgs
					item.ParentBackdropItemId = seriesEmbyID
				}
			} else if h.seriesRepo != nil {
				if s, err := h.seriesRepo.FindByIDOnly(m.SeriesID); err == nil {
					item.SeriesName = s.Title
					seriesTags := buildSeriesImageTags(s)
					if tag := seriesTags["Primary"]; tag != "" {
						item.SeriesPrimaryImageTag = tag
					}
					if bgs := buildSeriesBackdropImageTags(s); len(bgs) > 0 {
						item.ParentBackdropImageTags = bgs
						item.ParentBackdropItemId = seriesEmbyID
					}
				}
			}
		}
	}
	return item
}

// mapSeriesToItem 将 Series 转成 Emby "Series" 条目。
func (h *Handler) mapSeriesToItem(s *model.Series, userData *UserItemData) BaseItemDto {
	if userData == nil {
		userData = defaultUserData(s.ID)
	}
	item := BaseItemDto{
		Name:                    s.Title,
		OriginalTitle:           s.OrigTitle,
		ServerId:                h.serverID,
		Id:                      h.idMap.ToEmbyID(s.ID),
		Etag:                    shortTag(s.ID + "|" + s.UpdatedAt.UTC().String()),
		PlayAccess:              "Full",
		SortName:                s.Title,
		Overview:                s.Overview,
		ProductionYear:          s.Year,
		CommunityRating:         s.Rating,
		IsFolder:                true,
		Type:                    "Series",
		MediaType:               "",
		LocationType:            "FileSystem",
		Path:                    s.FolderPath,
		DateCreated:             formatEmbyTime(s.CreatedAt),
		ParentId:                h.idMap.ToEmbyID(s.LibraryID),
		ProviderIds:             buildSeriesProviderIds(s),
		Genres:                  splitGenres(s.Genres),
		GenreItems:              h.genresToNameIdPairs(splitGenres(s.Genres)),
		ImageTags:               ensureImageTags(buildSeriesImageTags(s)),
		BackdropImageTags:       buildSeriesBackdropImageTags(s),
		ChildCount:              s.SeasonCount,
		RecursiveItemCount:      s.EpisodeCount,
		UserData:                userData,
		PrimaryImageAspectRatio: 0.6666667,
	}
	if item.ChildCount <= 0 && s.EpisodeCount > 0 {
		item.ChildCount = 1
	}
	if s.Studio != "" {
		item.Studios = []NameIdPair{{Name: s.Studio, Id: h.idMap.ToEmbyID("studio:" + s.Studio)}}
	}
	return item
}

// mapCollectionToItem 将 MovieCollection 转成 Emby "BoxSet" 条目。
func (h *Handler) mapCollectionToItem(coll *model.MovieCollection) BaseItemDto {
	name := coll.NameZh
	if name == "" {
		name = coll.Name
	}
	tags := map[string]string{}
	if coll.PosterPath != "" || coll.ID != "" {
		tags["Primary"] = shortTag(coll.ID + "|" + coll.PosterPath)
	}
	providerIds := map[string]string{}
	if coll.TMDbCollID > 0 {
		providerIds["Tmdb"] = itoa(coll.TMDbCollID)
	}
	if len(providerIds) == 0 {
		providerIds = nil
	}
	return BaseItemDto{
		Name:                    name,
		OriginalTitle:           coll.Name,
		ServerId:                h.serverID,
		Id:                      h.idMap.ToEmbyID(coll.ID),
		SortName:                name,
		Overview:                coll.Overview,
		DateCreated:             formatEmbyTime(coll.CreatedAt),
		IsFolder:                true,
		Type:                    "BoxSet",
		PlayAccess:              "Full",
		LocationType:            "FileSystem",
		ProviderIds:             providerIds,
		ChildCount:              coll.MediaCount,
		RecursiveItemCount:      coll.MediaCount,
		ImageTags:               tags,
		BackdropImageTags:       []string{},
		UserData:                defaultUserData(coll.ID),
		PrimaryImageAspectRatio: 0.6666667,
	}
}

// mapPlaylistToItem 将 Playlist 转成 Emby "Playlist" 条目。
func (h *Handler) mapPlaylistToItem(pl *model.Playlist) BaseItemDto {
	return BaseItemDto{
		Name:               pl.Name,
		ServerId:           h.serverID,
		Id:                 h.idMap.ToEmbyID(pl.ID),
		SortName:           pl.Name,
		DateCreated:        formatEmbyTime(pl.CreatedAt),
		IsFolder:           true,
		Type:               "Playlist",
		MediaType:          "Video",
		PlayAccess:         "Full",
		ChildCount:         len(pl.Items),
		RecursiveItemCount: len(pl.Items),
		ImageTags:          map[string]string{},
		BackdropImageTags:  []string{},
		UserData:           defaultUserData(pl.ID),
	}
}

// mapPersonToItem 将 Person 转成 Emby "Person" BaseItemDto。
func (h *Handler) mapPersonToItem(p *model.Person) BaseItemDto {
	tags := map[string]string{}
	if p.ProfileURL != "" {
		tags["Primary"] = shortTag(p.ID + "|" + p.ProfileURL)
	}
	providerIds := map[string]string{}
	if p.TMDbID > 0 {
		providerIds["Tmdb"] = itoa(p.TMDbID)
	}
	if len(providerIds) == 0 {
		providerIds = nil
	}
	return BaseItemDto{
		Name:                    p.Name,
		OriginalTitle:           p.OrigName,
		ServerId:                h.serverID,
		Id:                      h.idMap.ToEmbyID(p.ID),
		SortName:                p.Name,
		DateCreated:             formatEmbyTime(p.CreatedAt),
		Type:                    "Person",
		IsFolder:                false,
		ProviderIds:             providerIds,
		ImageTags:               tags,
		BackdropImageTags:       []string{},
		UserData:                defaultUserData(p.ID),
		PrimaryImageAspectRatio: 0.6666667,
	}
}

// genresToNameIdPairs 使用全局 idMap 注册 genre:<name>，确保按 GenreIds 筛选时能反解。
func (h *Handler) genresToNameIdPairs(genres []string) []NameIdPair {
	if len(genres) == 0 {
		return nil
	}
	out := make([]NameIdPair, 0, len(genres))
	for _, g := range genres {
		out = append(out, NameIdPair{Name: g, Id: h.idMap.ToEmbyID("genre:" + g)})
	}
	return out
}
