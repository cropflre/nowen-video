package emby

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/middleware"
)

// RegisterRoutes 把 Emby 兼容层的所有路由挂到给定的 gin.Engine 上。
//
// 兼容策略：
//  1. 同时挂载根路径 `/*` 与 `/emby/*` 双前缀；
//  2. 注册全局大小写不敏感兜底中间件（仅在主路由未命中时触发，位于 SPA fallback 之前），
//     自动兼容 /Emby/*、/EMBY/*、全小写路径、混写路径及多余斜杠，彻底避免第三方客户端
//     因大小写差异掉入前端 index.html；
//  3. 图片端点遵循方案 A：默认允许匿名拉取（兼容 Infuse/VidHub/SenPlayer/Fileball/
//     Hills/Yamby/AfuseKt/Tsukimi/Kodi 等原生图片加载器），若请求携带 Token 则仍严格
//     校验撤权/儿童账号/分库权限；配置 emby.require_image_auth=true 可切换为强制鉴权。
func RegisterRoutes(r *gin.Engine, h *Handler, jwtSecret string) {
	corsMW := EmbyCORS()
	var validator middleware.TokenVersionProvider
	var deviceValidator middleware.DeviceSessionProvider
	if h.auth != nil {
		deviceValidator = h.auth.ValidateDeviceSession
		validator = func(userID string) (int, bool, error) {
			version, disabled, err := h.auth.ValidateTokenVersion(userID)
			if err != nil {
				return version, disabled, err
			}
			user, err := h.userRepo.FindByID(userID)
			if err != nil {
				return 0, true, err
			}
			return version, disabled || user.ChildMode, nil
		}
	}

	var wsHub *WSHub
	if h.cfg.Emby.EnableWebSocket {
		wsHub = NewWSHub(h.logger)
		wsHub.SetLibraryVisibilityChecker(h.canUserViewLibrary)
		h.wsHub = wsHub
	}

	authMW := EmbyAuthWithAPIKey(jwtSecret, validator, deviceValidator, h.authenticateAPIKey)
	imageAuthMW := embyImageOptionalAuthMiddleware(h, authMW)
	imageAccessMW := embyImageLibraryAccessMiddleware(h)

	// 1. 挂载标准 PascalCase 路由到主 gin.Engine（快路径）
	mountBothPrefixes(r, h, corsMW, authMW, imageAuthMW, imageAccessMW, wsHub, jwtSecret, validator, deviceValidator, false)

	// 2. 构建内部全小写 Emby 子路由器，兜底所有非标准大小写 / /Emby/ / 双斜杠变体
	subRouter := gin.New()
	mountBothPrefixes(subRouter, h, corsMW, authMW, imageAuthMW, imageAccessMW, wsHub, jwtSecret, validator, deviceValidator, true)
	matcher := buildEmbyRouteMatcher(subRouter.Routes())

	// 3. 在主引擎上注册全局未命中拦截器（早于后续挂载的 SPAFallback 执行）
	r.Use(embyCaseInsensitiveMiddleware(subRouter, matcher, corsMW))
}

type embyCompiledRoute struct {
	segments []string
}

type embyRouteMatcher struct {
	byMethod map[string][]embyCompiledRoute
}

func buildEmbyRouteMatcher(routes gin.RoutesInfo) *embyRouteMatcher {
	m := &embyRouteMatcher{byMethod: make(map[string][]embyCompiledRoute)}
	for _, rt := range routes {
		segs := splitCleanPath(rt.Path)
		m.byMethod[rt.Method] = append(m.byMethod[rt.Method], embyCompiledRoute{segments: segs})
	}
	return m
}

func (m *embyRouteMatcher) matches(method, path string) bool {
	routes := m.byMethod[method]
	if len(routes) == 0 {
		return false
	}
	segs := splitCleanPath(path)
	for _, rt := range routes {
		if len(rt.segments) != len(segs) {
			continue
		}
		ok := true
		for i, pat := range rt.segments {
			actual := segs[i]
			if strings.HasPrefix(pat, ":") {
				if actual == "" {
					ok = false
					break
				}
				continue
			}
			if idx := strings.IndexByte(pat, ':'); idx > 0 {
				prefix := pat[:idx]
				if !strings.HasPrefix(actual, prefix) || len(actual) <= len(prefix) {
					ok = false
					break
				}
				continue
			}
			if pat != actual {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func splitCleanPath(p string) []string {
	p = strings.Trim(p, "/")
	if p == "" {
		return nil
	}
	return strings.Split(p, "/")
}

func mountBothPrefixes(
	engine *gin.Engine,
	h *Handler,
	corsMW, authMW, imageAuthMW, imageAccessMW gin.HandlerFunc,
	wsHub *WSHub,
	jwtSecret string,
	validator middleware.TokenVersionProvider,
	deviceValidator middleware.DeviceSessionProvider,
	lowercase bool,
) {
	for _, prefix := range []string{"", "/emby"} {
		var grp *gin.RouterGroup
		if prefix == "" {
			grp = engine.Group("", corsMW)
		} else {
			grp = engine.Group(prefix, corsMW)
		}
		registerEmbyPublic(grp, h, lowercase)
		registerEmbyImages(grp, h, imageAuthMW, imageAccessMW, lowercase)

		// 公开用户列表的混写大小写变体（如 /emby/Users/public、/Users/PUBLIC）会被动态路由
		// /Users/:userId 匹配，必须在 authMW 之前放行，避免匿名访问返回 401。
		publicUserCaseGuard := func(c *gin.Context) {
			if c.Request.Method == http.MethodGet && strings.EqualFold(c.Param("userId"), "public") {
				fp := strings.ToLower(c.FullPath())
				if fp == "/users/:userid" || fp == "/emby/users/:userid" {
					h.PublicUsersHandler(c)
					c.Abort()
					return
				}
			}
			c.Next()
		}

		secured := grp.Group("", publicUserCaseGuard, authMW, h.libraryAccess)
		registerEmbyAuthedWithOptions(secured, h, lowercase, prefix != "")

		if wsHub != nil {
			wsHandler := wsHub.HandlerWithAuth(jwtSecret, validator, deviceValidator, h.authenticateAPIKey, h.isAPIKeyStillValid)
			grp.GET(routePath("/embywebsocket", lowercase), wsHandler)
			grp.GET(routePath("/socket", lowercase), wsHandler)
		}
	}
}

// embyImageOptionalAuthMiddleware 与 embyImageLibraryAccessMiddleware 串联在 Gin 中间件链中：
// 必须拆分为两个顺序中间件，避免在单个中间件内调用 authMW（其内部会 c.Next() 直接执行 handler）
// 导致 libraryAccess 落到 ImageHandler 之后。
//
// 方案 A 策略：
//   - emby.require_image_auth=true：强制要求有效 Token；
//   - emby.require_image_auth=false（默认）：未带 Token 时放行匿名拉图；
//     带了 Token 时先完整校验 Token/撤权/儿童账号，再由下一个中间件强制执行分库权限隔离。
func embyImageOptionalAuthMiddleware(h *Handler, authMW gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, _ := extractToken(c)
		if !h.cfg.Emby.RequireImageAuth && token == "" {
			c.Next()
			return
		}
		authMW(c)
	}
}

func embyImageLibraryAccessMiddleware(h *Handler) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetString("user_id") == "" {
			c.Next()
			return
		}
		h.libraryAccess(c)
	}
}

// embyCaseInsensitiveMiddleware 在主路由未命中（c.FullPath() == ""）时，
// 将静态 Emby 路径段归一化为小写并精确检查是否命中 subRouter；
// 未命中则不触碰 ResponseWriter，透明放行给 SPAFallback。
func embyCaseInsensitiveMiddleware(subRouter *gin.Engine, matcher *embyRouteMatcher, corsMW gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.FullPath() != "" {
			c.Next()
			return
		}
		rawPath := c.Request.URL.Path
		lowerRaw := strings.ToLower(rawPath)
		if strings.HasPrefix(lowerRaw, "/api/") || strings.HasPrefix(lowerRaw, "/assets/") || rawPath == "/" {
			c.Next()
			return
		}

		canonical := canonicalizeEmbyPath(rawPath)
		if canonical == "" {
			c.Next()
			return
		}

		// 处理带 /emby/ 前缀的 CORS 预检请求（任意大小写如 /Emby/...）
		if c.Request.Method == http.MethodOptions && strings.HasPrefix(canonical, "/emby/") {
			corsMW(c)
			return
		}

		if !matcher.matches(c.Request.Method, canonical) {
			c.Next()
			return
		}

		reqClone := c.Request.Clone(c.Request.Context())
		urlCopy := *c.Request.URL
		urlCopy.Path = canonical
		urlCopy.RawPath = ""
		reqClone.URL = &urlCopy

		subRouter.ServeHTTP(c.Writer, reqClone)
		c.Abort()
	}
}

// routePath 当 lowercase=true 时仅将静态路径段转为小写，保留 :param 参数名原样。
func routePath(p string, lowercase bool) string {
	if !lowercase {
		return p
	}
	parts := strings.Split(p, "/")
	for i, seg := range parts {
		if seg == "" || strings.HasPrefix(seg, ":") || strings.HasPrefix(seg, "*") {
			continue
		}
		// 处理诸如 stream.:container / Stream.:ext 的混合段
		if idx := strings.IndexByte(seg, ':'); idx > 0 {
			parts[i] = strings.ToLower(seg[:idx]) + seg[idx:]
			continue
		}
		parts[i] = strings.ToLower(seg)
	}
	return strings.Join(parts, "/")
}

// canonicalizeEmbyPath 清理多余斜杠并将已知 Emby 静态路径段转为小写，
// 同时保留动态参数（如 :name、:id、:segment、:playSessionID）的原始大小写。
func canonicalizeEmbyPath(rawPath string) string {
	// 折叠连续斜杠
	var b strings.Builder
	b.Grow(len(rawPath))
	prevSlash := false
	for i := 0; i < len(rawPath); i++ {
		ch := rawPath[i]
		if ch == '/' {
			if prevSlash {
				continue
			}
			prevSlash = true
		} else {
			prevSlash = false
		}
		b.WriteByte(ch)
	}
	cleaned := b.String()
	if len(cleaned) > 1 && strings.HasSuffix(cleaned, "/") {
		cleaned = strings.TrimRight(cleaned, "/")
	}
	if cleaned == "" || cleaned == "/" {
		return ""
	}

	parts := strings.Split(cleaned, "/")
	prevStatic := ""
	for i := 1; i < len(parts); i++ {
		seg := parts[i]
		lower := strings.ToLower(seg)

		// 若前一段是 persons / genres / studios，则当前段是 :name 动态参数，保留原大小写
		if prevStatic == "persons" || prevStatic == "genres" || prevStatic == "studios" {
			prevStatic = ""
			continue
		}
		// 若前一段是 displaypreferences，当前段是 :id，保留原大小写
		if prevStatic == "displaypreferences" {
			prevStatic = ""
			continue
		}

		// 处理带扩展名的固定前缀段：stream.<ext> / original.<ext> / Stream.<ext>
		if strings.HasPrefix(lower, "stream.") || strings.HasPrefix(lower, "original.") {
			parts[i] = lower
			prevStatic = ""
			continue
		}

		if embyStaticSegments[lower] {
			parts[i] = lower
			prevStatic = lower
		} else {
			prevStatic = ""
		}
	}
	return strings.Join(parts, "/")
}

var embyStaticSegments = map[string]bool{
	"emby": true, "system": true, "ping": true, "info": true, "public": true,
	"endpoint": true, "configuration": true, "wakeonlaninfo": true, "logs": true,
	"users": true, "me": true, "query": true, "authenticatebyname": true, "authenticate": true,
	"views": true, "userviews": true, "groupingoptions": true, "policy": true,
	"items": true, "counts": true, "prefixes": true, "filters": true, "filters2": true,
	"latest": true, "resume": true, "similar": true, "ancestors": true, "download": true,
	"intros": true, "localtrailers": true, "additionalparts": true, "specialfeatures": true,
	"thememedia": true, "themesongs": true, "themevideos": true, "criticreviews": true,
	"externalidinfos": true, "playbackinfo": true, "userdata": true, "refresh": true,
	"favoriteitems": true, "playeditems": true, "playingitems": true, "images": true,
	"shows": true, "seasons": true, "episodes": true, "nextup": true,
	"movies": true, "recommendations": true, "suggestions": true,
	"videos": true, "stream": true, "original": true, "subtitles": true,
	"master.m3u8": true, "main.m3u8": true, "session": true, "stream.m3u8": true,
	"hls1": true, "activeencodings": true,
	"sessions": true, "logout": true, "capabilities": true, "full": true,
	"playing": true, "progress": true, "stopped": true,
	"search": true, "hints": true,
	"library": true, "mediafolders": true, "virtualfolders": true, "media": true, "updated": true,
	"genres": true, "persons": true, "studios": true,
	"playlists": true, "collections": true,
	"displaypreferences": true,
	"branding": true, "css": true, "css.css": true,
	"localization": true, "cultures": true, "countries": true, "options": true, "parentalratings": true,
	"quickconnect": true, "enabled": true,
	"playback": true, "bitratetest": true,
	"web": true, "manifest.json": true,
	"syncplay": true, "list": true,
	"livetv": true, "channels": true,
	"devices": true, "plugins": true, "scheduledtasks": true,
	"embywebsocket": true, "socket": true,
}

// registerEmbyPublic 注册无需认证的 Emby 端点。
func registerEmbyPublic(g *gin.RouterGroup, h *Handler, lc bool) {
	p := func(s string) string { return routePath(s, lc) }

	// System / Ping
	g.GET(p("/System/Ping"), h.PingHandler)
	g.HEAD(p("/System/Ping"), h.PingHandler)
	g.POST(p("/System/Ping"), h.PingHandler)
	g.GET(p("/System/Info/Public"), h.SystemInfoPublicHandler)

	// 用户登录与公开用户列表
	g.POST(p("/Users/AuthenticateByName"), h.AuthenticateByNameHandler)
	g.POST(p("/Users/:userId/Authenticate"), h.AuthenticateByIDHandler)
	g.GET(p("/Users/Public"), h.PublicUsersHandler)

	// 官方客户端辅助探测端点
	g.GET(p("/System/WakeOnLanInfo"), h.WakeOnLanInfoHandler)
	g.GET(p("/Playback/BitrateTest"), h.BitrateTestHandler)
	g.GET(p("/web/manifest.json"), h.WebManifestHandler)

	// Branding / Localization / QuickConnect
	g.GET(p("/Branding/Configuration"), h.BrandingConfigHandler)
	g.GET(p("/Branding/Css"), h.BrandingCssHandler)
	g.GET(p("/Branding/Css.css"), h.BrandingCssHandler)
	g.GET(p("/Localization/Cultures"), h.LocalizationCulturesHandler)
	g.GET(p("/Localization/Countries"), h.LocalizationCountriesHandler)
	g.GET(p("/Localization/Options"), h.LocalizationOptionsHandler)
	g.GET(p("/Localization/ParentalRatings"), h.LocalizationParentalRatingsHandler)
	g.GET(p("/QuickConnect/Enabled"), h.QuickConnectEnabledHandler)
}

// registerEmbyImages 注册图片端点（方案 A：默认支持匿名拉图，带 Token 时严格校验并先执行分库隔离）。
func registerEmbyImages(g *gin.RouterGroup, h *Handler, imageAuthMW, imageAccessMW gin.HandlerFunc, lc bool) {
	p := func(s string) string { return routePath(s, lc) }
	img := g.Group("", imageAuthMW, imageAccessMW)

	img.GET(p("/Items/:id/Images/:type"), h.ImageHandler)
	img.GET(p("/Items/:id/Images/:type/:index"), h.ImageHandler)
	img.HEAD(p("/Items/:id/Images/:type"), h.ImageHandler)
	img.HEAD(p("/Items/:id/Images/:type/:index"), h.ImageHandler)

	img.GET(p("/Persons/:name/Images/:type"), h.PersonImageByNameHandler)
	img.GET(p("/Persons/:name/Images/:type/:index"), h.PersonImageByNameHandler)
	img.HEAD(p("/Persons/:name/Images/:type"), h.PersonImageByNameHandler)
	img.HEAD(p("/Persons/:name/Images/:type/:index"), h.PersonImageByNameHandler)

	img.GET(p("/Users/:userId/Images/:type"), h.UserImageHandler)
	img.GET(p("/Users/:userId/Images/:type/:index"), h.UserImageHandler)
	img.HEAD(p("/Users/:userId/Images/:type"), h.UserImageHandler)
	img.HEAD(p("/Users/:userId/Images/:type/:index"), h.UserImageHandler)
}

// registerEmbyAuthed 保留兼容签名供既有单测调用。
func registerEmbyAuthed(g *gin.RouterGroup, h *Handler) {
	registerEmbyAuthedWithOptions(g, h, false, false)
}

// registerEmbyAuthedWithOptions 注册需要 Emby token 的端点。
func registerEmbyAuthedWithOptions(g *gin.RouterGroup, h *Handler, lc bool, underEmbyPrefix bool) {
	p := func(s string) string { return routePath(s, lc) }

	// System（已登录视角）
	g.GET(p("/System/Info"), h.SystemInfoHandler)
	g.GET(p("/System/Endpoint"), h.SystemEndpointHandler)
	g.GET(p("/System/Configuration"), h.SystemConfigurationHandler)
	g.GET(p("/System/Logs"), h.EmptyArrayHandler)
	g.GET(p("/Plugins"), h.EmptyArrayHandler)
	g.GET(p("/ScheduledTasks"), h.EmptyArrayHandler)

	// 用户与视图
	g.POST(p("/Sessions/Logout"), h.LogoutHandler)
	g.GET(p("/Users/Me"), h.GetCurrentUserHandler)
	g.GET(p("/Users/Query"), h.UsersQueryHandler)
	g.GET(p("/Users"), h.ListUsersHandler)
	g.GET(p("/Users/:userId"), h.GetUserByIDHandler)
	g.GET(p("/Users/:userId/Views"), h.UserViewsHandler)
	g.GET(p("/Users/:userId/GroupingOptions"), h.EmptyArrayHandler)
	g.POST(p("/Users/:userId/Configuration"), h.NoContentHandler)
	g.GET(p("/Users/:userId/Suggestions"), h.SuggestionsHandler)
	g.GET(p("/UserViews"), h.UserViewsHandler)
	g.GET(p("/Library/MediaFolders"), h.MediaFoldersHandler)
	g.GET(p("/Library/VirtualFolders"), h.VirtualFoldersHandler)
	g.POST(p("/Library/Refresh"), h.LibraryRefreshHandler)
	g.POST(p("/Library/Media/Updated"), h.LibraryMediaUpdatedHandler)

	// 会话能力上报
	g.POST(p("/Sessions/Capabilities"), h.SessionsCapabilitiesHandler)
	g.POST(p("/Sessions/Capabilities/Full"), h.SessionsCapabilitiesFullHandler)
	g.GET(p("/Sessions"), h.SessionsHandler)

	// 搜索
	g.GET(p("/Search/Hints"), h.SearchHintsHandler)

	// Items（字面量路径必须位于 /Items/:id 之前）
	g.GET(p("/Items"), h.ItemsHandler)
	g.GET(p("/Users/:userId/Items"), h.ItemsHandler)
	g.GET(p("/Items/Counts"), h.ItemCountsHandler)
	g.GET(p("/Items/Prefixes"), h.ItemPrefixesHandler)
	g.GET(p("/Items/Filters"), h.FiltersHandler)
	g.GET(p("/Items/Filters2"), h.Filters2Handler)
	g.GET(p("/Items/Latest"), h.LatestItemsHandler)
	g.GET(p("/Items/Resume"), h.ResumeHandler)
	g.GET(p("/Items/Suggestions"), h.SuggestionsHandler)

	// 详情附属内容
	g.GET(p("/Items/:id/Ancestors"), h.AncestorsHandler)
	g.GET(p("/Users/:userId/Items/:id/Ancestors"), h.AncestorsHandler)
	g.GET(p("/Items/:id/Intros"), h.IntrosHandler)
	g.GET(p("/Users/:userId/Items/:id/Intros"), h.IntrosHandler)
	g.GET(p("/Items/:id/LocalTrailers"), h.LocalTrailersHandler)
	g.GET(p("/Users/:userId/Items/:id/LocalTrailers"), h.LocalTrailersHandler)
	g.GET(p("/Items/:id/AdditionalParts"), h.AdditionalPartsHandler)
	g.GET(p("/Videos/:id/AdditionalParts"), h.AdditionalPartsHandler)
	g.GET(p("/Items/:id/SpecialFeatures"), h.SpecialFeaturesHandler)
	g.GET(p("/Users/:userId/Items/:id/SpecialFeatures"), h.SpecialFeaturesHandler)
	g.GET(p("/Items/:id/ThemeMedia"), h.ThemeMediaHandler)
	g.GET(p("/Items/:id/ThemeSongs"), h.EmptyQueryResultHandler)
	g.GET(p("/Items/:id/ThemeVideos"), h.EmptyQueryResultHandler)
	g.GET(p("/Items/:id/CriticReviews"), h.EmptyQueryResultHandler)
	g.GET(p("/Items/:id/ExternalIdInfos"), h.ExternalIdInfosHandler)
	g.GET(p("/Items/:id/Download"), h.DownloadItemHandler)
	g.HEAD(p("/Items/:id/Download"), h.DownloadItemHandler)
	g.GET(p("/Items/:id/Similar"), h.SimilarItemsHandler)
	g.POST(p("/Items/:id/Refresh"), h.ItemRefreshHandler)

	g.GET(p("/Users/:userId/Items/Latest"), h.LatestItemsHandler)
	g.GET(p("/Users/:userId/Items/Resume"), h.ResumeHandler)
	g.GET(p("/Users/:userId/Items/:id/UserData"), h.GetUserDataHandler)
	g.POST(p("/Users/:userId/Items/:id/UserData"), h.UpdateUserDataHandler)
	g.GET(p("/Users/:userId/Items/:id"), wrapItemIDParam(h))
	g.GET(p("/Items/:id"), wrapItemIDParam(h))

	// 分类 / 演职员 / 厂商 / 推荐
	g.GET(p("/Genres"), h.GenresHandler)
	g.GET(p("/Genres/:name"), h.GenreByNameHandler)
	g.GET(p("/Persons"), h.PersonsHandler)
	g.GET(p("/Persons/:name"), h.PersonByNameHandler)
	g.GET(p("/Studios"), h.StudiosHandler)
	g.GET(p("/Studios/:name"), h.StudioByNameHandler)
	g.GET(p("/Movies/Recommendations"), h.MoviesRecommendationsHandler)
	g.GET(p("/Movies/:id/Similar"), h.SimilarItemsHandler)

	// Playlists（注意：不在根路径注册 GET /playlists，避免与 Web SPA /playlists 路由冲突）
	g.POST(p("/Playlists"), h.CreatePlaylistHandler)
	g.GET(p("/Playlists/:id/Items"), h.PlaylistItemsHandler)
	g.POST(p("/Playlists/:id/Items"), h.AddToPlaylistHandler)
	g.DELETE(p("/Playlists/:id/Items"), h.RemoveFromPlaylistHandler)
	if underEmbyPrefix {
		g.GET(p("/Playlists"), h.ListPlaylistsHandler)
	}

	// Shows / Seasons / Episodes
	g.GET(p("/Shows/:seriesId/Seasons"), h.SeasonsHandler)
	g.GET(p("/Shows/:seriesId/Episodes"), h.EpisodesHandler)
	g.GET(p("/Shows/:seriesId/Similar"), h.SimilarItemsHandler)
	g.GET(p("/Shows/NextUp"), h.NextUpHandler)

	// PlaybackInfo
	g.GET(p("/Items/:id/PlaybackInfo"), h.PlaybackInfoHandler)
	g.POST(p("/Items/:id/PlaybackInfo"), h.PlaybackInfoHandler)

	// Video 流与活跃转码清理
	g.DELETE(p("/Videos/ActiveEncodings"), h.ActiveEncodingsDeleteHandler)
	g.GET(p("/Videos/:id/stream"), h.StreamVideoHandler)
	g.HEAD(p("/Videos/:id/stream"), h.StreamVideoHandler)
	g.GET(p("/Videos/:id/stream.:container"), h.StreamVideoHandler)
	g.HEAD(p("/Videos/:id/stream.:container"), h.StreamVideoHandler)
	g.GET(p("/Videos/:id/original"), h.OriginalVideoHandler)
	g.HEAD(p("/Videos/:id/original"), h.OriginalVideoHandler)
	g.GET(p("/Videos/:id/original.:container"), h.OriginalVideoHandler)
	g.HEAD(p("/Videos/:id/original.:container"), h.OriginalVideoHandler)
	g.GET(p("/Videos/:id/master.m3u8"), h.HLSMasterHandler)
	g.HEAD(p("/Videos/:id/master.m3u8"), h.HLSMasterHandler)
	g.GET(p("/Videos/:id/main.m3u8"), h.HLSMasterHandler)
	g.HEAD(p("/Videos/:id/main.m3u8"), h.HLSMasterHandler)
	g.GET(p("/Videos/:id/session/:playSessionID/:generationID/stream.m3u8"), h.SessionHLSPlaylistHandler)
	g.HEAD(p("/Videos/:id/session/:playSessionID/:generationID/stream.m3u8"), h.SessionHLSPlaylistHandler)
	g.GET(p("/Videos/:id/session/:playSessionID/:generationID/:segment"), h.SessionHLSSegmentHandler)
	g.HEAD(p("/Videos/:id/session/:playSessionID/:generationID/:segment"), h.SessionHLSSegmentHandler)
	g.GET(p("/Videos/:id/hls1/:quality/main.m3u8"), h.HLSPlaylistHandler)
	g.HEAD(p("/Videos/:id/hls1/:quality/main.m3u8"), h.HLSPlaylistHandler)
	g.GET(p("/Videos/:id/hls1/:quality/:segment"), h.HLSSegmentHandler)
	g.HEAD(p("/Videos/:id/hls1/:quality/:segment"), h.HLSSegmentHandler)

	// 外挂字幕（含 Emby 4.8+ 带 startPositionTicks 路径变体）
	g.GET(p("/Videos/:id/:sourceId/Subtitles/:index/Stream.:ext"), h.SubtitleStreamHandler)
	g.GET(p("/Videos/:id/:sourceId/Subtitles/:index/:startPositionTicks/Stream.:ext"), h.SubtitleStreamHandler)
	g.GET(p("/Videos/:id/Subtitles/:index/Stream.:ext"), h.SubtitleStreamHandlerNoSource)

	// 播放会话上报
	g.POST(p("/Sessions/Playing"), h.PlayingStartHandler)
	g.POST(p("/Sessions/Playing/Progress"), h.PlayingProgressHandler)
	g.POST(p("/Sessions/Playing/Stopped"), h.PlayingStoppedHandler)
	g.POST(p("/Sessions/Playing/Ping"), h.NoContentHandler)
	g.GET(p("/Users/:userId/PlayingItems/:itemId"), h.PlayingGetStartHandler)
	g.POST(p("/Users/:userId/PlayingItems/:itemId"), h.PlayingGetStartHandler)
	g.POST(p("/Users/:userId/PlayingItems/:itemId/Progress"), h.PlayingGetProgressHandler)
	g.DELETE(p("/Users/:userId/PlayingItems/:itemId"), h.PlayingGetStoppedHandler)

	// 收藏 / 已播放
	g.POST(p("/Users/:userId/FavoriteItems/:itemId"), h.AddFavoriteHandler)
	g.DELETE(p("/Users/:userId/FavoriteItems/:itemId"), h.RemoveFavoriteHandler)
	g.POST(p("/Users/:userId/PlayedItems/:itemId"), h.MarkPlayedHandler)
	g.DELETE(p("/Users/:userId/PlayedItems/:itemId"), h.MarkUnplayedHandler)

	// SyncPlay / LiveTV / Devices / DisplayPreferences
	g.GET(p("/SyncPlay/List"), h.EmptyArrayHandler)
	g.GET(p("/LiveTv/Info"), h.LiveTvInfoHandler)
	g.GET(p("/LiveTv/Channels"), h.EmptyQueryResultHandler)
	g.GET(p("/Devices/Info"), h.DevicesInfoHandler)
	g.GET(p("/Devices/Options"), func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{}) })
	g.GET(p("/DisplayPreferences/:id"), h.GetDisplayPreferencesHandler)
	g.POST(p("/DisplayPreferences/:id"), h.UpdateDisplayPreferencesHandler)
}

// SubtitleStreamHandlerNoSource 兼容无 sourceId 变体。
func (h *Handler) SubtitleStreamHandlerNoSource(c *gin.Context) {
	h.SubtitleStreamHandler(c)
}

func wrapItemIDParam(h *Handler) gin.HandlerFunc {
	return func(c *gin.Context) {
		if dispatchItemLiteralKeyword(c, h) {
			return
		}
		h.ItemHandler(c)
	}
}

// dispatchItemLiteralKeyword 处理混写大小写命中的动态 :id 路由（如 /emby/Items/latest、
// /emby/Items/counts、/emby/Items/resume、/emby/Users/:u/Items/latest 等），
// 防止因 Gin 静态段大小写敏感而被 :id 通配符误吞为 404。
func dispatchItemLiteralKeyword(c *gin.Context, h *Handler) bool {
	switch strings.ToLower(strings.TrimSpace(c.Param("id"))) {
	case "latest":
		h.LatestItemsHandler(c)
		return true
	case "resume":
		h.ResumeHandler(c)
		return true
	case "counts":
		h.ItemCountsHandler(c)
		return true
	case "prefixes":
		h.ItemPrefixesHandler(c)
		return true
	case "filters":
		h.FiltersHandler(c)
		return true
	case "filters2":
		h.Filters2Handler(c)
		return true
	case "suggestions":
		h.SuggestionsHandler(c)
		return true
	}
	return false
}
