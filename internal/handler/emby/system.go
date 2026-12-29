package emby

import (
	"net/http"
	"os"
	"runtime"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/service"
)

// 当前实现版本（声明我们兼容到 Emby 4.x 客户端）
const (
	embyServerVersion = "4.8.0.0"
	embyProductName   = "Emby Server"
)

// PingHandler 对应 /System/Ping 和 /emby/System/Ping。
// Emby 官方端这个接口返回单纯的字符串 "Emby Server"。
// Infuse 会用这个接口 (或 /System/Info/Public) 做服务器可达性探测。
func (h *Handler) PingHandler(c *gin.Context) {
	c.Header("Content-Type", "text/plain; charset=utf-8")
	c.String(http.StatusOK, embyProductName)
}

// SystemInfoPublicHandler 对应 /System/Info/Public，无需认证。
// 重要：Infuse 在添加服务器时首先打这个端点来识别服务。
func (h *Handler) SystemInfoPublicHandler(c *gin.Context) {
	info := SystemInfoPublic{
		LocalAddress:           resolveLocalAddress(c),
		ServerName:             h.resolveServerName(),
		Version:                embyServerVersion,
		ProductName:            embyProductName,
		OperatingSystem:        runtime.GOOS,
		Id:                     h.serverID,
		StartupWizardCompleted: true,
	}
	c.JSON(http.StatusOK, info)
}

// SystemInfoHandler 对应 /System/Info，需要认证。
func (h *Handler) SystemInfoHandler(c *gin.Context) {
	pub := SystemInfoPublic{
		LocalAddress:           resolveLocalAddress(c),
		ServerName:             h.resolveServerName(),
		Version:                embyServerVersion,
		ProductName:            embyProductName,
		OperatingSystem:        runtime.GOOS,
		Id:                     h.serverID,
		StartupWizardCompleted: true,
	}
	info := SystemInfo{
		SystemInfoPublic:           pub,
		OperatingSystemDisplayName: runtime.GOOS + "/" + runtime.GOARCH,
		HttpServerPortNumber:       h.cfg.App.Port,
		WebSocketPortNumber:        h.cfg.App.Port,
		SupportsLibraryMonitor:     true,
		CanSelfRestart:             false,
		CanSelfUpdate:              false,
		SystemArchitecture:         runtime.GOARCH,
		EncoderLocation:            "System",
		CompletedInstallations:     []string{},
	}
	c.JSON(http.StatusOK, info)
}

// SystemEndpointHandler 对应 /System/Endpoint，返回客户端的网络信息。
// Infuse 有时用这个端点判断是本地还是远程连接。
func (h *Handler) SystemEndpointHandler(c *gin.Context) {
	remote := c.ClientIP()
	isLocal := strings.HasPrefix(remote, "127.") ||
		strings.HasPrefix(remote, "10.") ||
		strings.HasPrefix(remote, "192.168.") ||
		remote == "::1"
	c.JSON(http.StatusOK, gin.H{
		"IsLocal":     isLocal,
		"IsInNetwork": isLocal,
	})
}

// ==================== 用户与认证 ====================

// PublicUsersHandler 对应 /Users/Public，返回可选用户列表（无需认证）。
//
// 行为取决于配置 Emby.PublicUserListEnabled：
//   - false（默认）：返回空数组，客户端走"手动输入用户名密码"流程，保护用户名隐私；
//   - true：         返回所有非隐藏、未禁用的用户，登录页可点击头像直接进入。
//
// 注意：仅返回用户标识信息，不含 Policy / Configuration 等详情。
func (h *Handler) PublicUsersHandler(c *gin.Context) {
	if !h.cfg.Emby.PublicUserListEnabled {
		c.JSON(http.StatusOK, []EmbyUser{})
		return
	}
	users, err := h.userRepo.List()
	if err != nil {
		c.JSON(http.StatusOK, []EmbyUser{})
		return
	}
	out := make([]EmbyUser, 0, len(users))
	for i := range users {
		u := &users[i]
		// 跳过已禁用的用户
		if u.Disabled || u.ChildMode {
			continue
		}
		out = append(out, EmbyUser{
			Name:                  u.Username,
			ServerId:              h.serverID,
			Id:                    h.idMap.ToEmbyID(u.ID),
			HasPassword:           true,
			HasConfiguredPassword: true,
		})
	}
	c.JSON(http.StatusOK, out)
}

// AuthenticateByNameRequest 对应 Emby 登录请求体。
type AuthenticateByNameRequest struct {
	Username string `json:"Username"`
	Pw       string `json:"Pw"`       // 新版字段
	Password string `json:"Password"` // 旧版 MD5 字段（大部分客户端仍发送 Pw）
}

// AuthenticateByNameHandler 对应 /Users/AuthenticateByName。
// 这是 Infuse 登录入口。成功后返回 AuthenticationResult，其中 AccessToken 即为 JWT。
//
// 支持多种登录格式：
//   - JSON body: {"Username": "xxx", "Pw": "xxx"}
//   - Form body: Username=xxx&Pw=xxx
//   - Query params: ?Username=xxx&Pw=xxx（需要配置 emby.allow_query_login=true）
//
// 字段大小写兼容：Username/username, Pw/pw, Password/password
func (h *Handler) AuthenticateByNameHandler(c *gin.Context) {
	var username, password string

	// 1. 尝试 JSON body
	var jsonReq AuthenticateByNameRequest
	if err := c.ShouldBindJSON(&jsonReq); err == nil {
		username = jsonReq.Username
		password = jsonReq.Pw
		if password == "" {
			password = jsonReq.Password
		}
	}

	// 2. 尝试 form body（application/x-www-form-urlencoded）
	if username == "" {
		username = c.PostForm("Username")
		if username == "" {
			username = c.PostForm("username")
		}
		password = c.PostForm("Pw")
		if password == "" {
			password = c.PostForm("pw")
		}
		if password == "" {
			password = c.PostForm("Password")
		}
		if password == "" {
			password = c.PostForm("password")
		}
	}

	// 3. 尝试 query 参数（需要配置开关）
	if username == "" && h.cfg.Emby.AllowQueryLogin {
		username = c.Query("Username")
		if username == "" {
			username = c.Query("username")
		}
		password = c.Query("Pw")
		if password == "" {
			password = c.Query("pw")
		}
		if password == "" {
			password = c.Query("Password")
		}
		if password == "" {
			password = c.Query("password")
		}
	}

	// 4. 验证用户名和密码
	if username == "" || password == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"Error": "Username or password missing"})
		return
	}

	authHdr := extractAuthHeader(c)
	loginReq := &service.LoginRequest{Username: username, Password: password, CompatibilityClient: true, DeviceName: authHdr.Device}
	tok, err := h.auth.Login(loginReq, c.ClientIP(), c.GetHeader("User-Agent"))
	if err != nil {
		if err == service.ErrForbidden {
			c.JSON(http.StatusForbidden, gin.H{"Error": "儿童账号请使用 Nowen Video 网页端"})
			return
		}
		h.logger.Infof("[emby] 登录失败 user=%s err=%v", username, err)
		c.JSON(http.StatusUnauthorized, gin.H{"Error": "Invalid username or password"})
		return
	}

	if tok.User.ChildMode {
		c.JSON(http.StatusForbidden, gin.H{"Error": "儿童账号请使用 Nowen Video 网页端"})
		return
	}
	embyUser := h.buildEmbyUser(tok.User.ID, tok.User.Username, tok.User.Role == "admin")
	if tok.User.Avatar != "" {
		embyUser.PrimaryImageTag = shortTag(tok.User.ID + "|" + tok.User.Avatar)
	}
	sess := SessionInfo{
		Id:                 newSessionID(tok.User.ID, authHdr.DeviceId),
		UserId:             embyUser.Id,
		UserName:           embyUser.Name,
		Client:             authHdr.Client,
		DeviceName:         authHdr.Device,
		DeviceId:           authHdr.DeviceId,
		ApplicationVersion: authHdr.Version,
		ServerId:           h.serverID,
		IsActive:           true,
		PlayableMediaTypes: []string{"Video", "Audio"},
		SupportedCommands:  []string{},
		LastActivityDate:   formatEmbyTime(nowUTC()),
	}
	c.JSON(http.StatusOK, AuthenticationResult{
		User:        embyUser,
		AccessToken: tok.Token,
		ServerId:    h.serverID,
		SessionInfo: sess,
	})
}

// AuthenticateByIDHandler 对应旧版 POST /Users/:userId/Authenticate。
// 部分老版 Emby/Kodi 客户端通过公开用户列表中选中的 UserId 发起登录。
func (h *Handler) AuthenticateByIDHandler(c *gin.Context) {
	rawUserID := c.Param("userId")
	if rawUserID == "" {
		rawUserID = c.Param("id")
	}
	targetID := h.resolveID(rawUserID)
	user, err := h.userRepo.FindByID(targetID)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"Error": "Invalid username or password"})
		return
	}
	var password string
	var jsonReq AuthenticateByNameRequest
	if err := c.ShouldBindJSON(&jsonReq); err == nil {
		password = nvl(jsonReq.Pw, jsonReq.Password)
	}
	if password == "" {
		password = nvl(c.PostForm("Pw"), nvl(c.PostForm("pw"), nvl(c.PostForm("Password"), c.PostForm("password"))))
	}
	if password == "" && h.cfg.Emby.AllowQueryLogin {
		password = queryInsensitive(c, "Pw", "Password")
	}
	if password == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"Error": "Password missing"})
		return
	}
	authHdr := extractAuthHeader(c)
	tok, err := h.auth.Login(&service.LoginRequest{
		Username:            user.Username,
		Password:            password,
		CompatibilityClient: true,
		DeviceName:          authHdr.Device,
	}, c.ClientIP(), c.GetHeader("User-Agent"))
	if err != nil {
		if err == service.ErrForbidden {
			c.JSON(http.StatusForbidden, gin.H{"Error": "儿童账号请使用 Nowen Video 网页端"})
			return
		}
		c.JSON(http.StatusUnauthorized, gin.H{"Error": "Invalid username or password"})
		return
	}
	if tok.User.ChildMode {
		c.JSON(http.StatusForbidden, gin.H{"Error": "儿童账号请使用 Nowen Video 网页端"})
		return
	}
	embyUser := h.buildEmbyUser(tok.User.ID, tok.User.Username, tok.User.Role == "admin")
	if tok.User.Avatar != "" {
		embyUser.PrimaryImageTag = shortTag(tok.User.ID + "|" + tok.User.Avatar)
	}
	sess := SessionInfo{
		Id:                 newSessionID(tok.User.ID, authHdr.DeviceId),
		UserId:             embyUser.Id,
		UserName:           embyUser.Name,
		Client:             authHdr.Client,
		DeviceName:         authHdr.Device,
		DeviceId:           authHdr.DeviceId,
		ApplicationVersion: authHdr.Version,
		ServerId:           h.serverID,
		IsActive:           true,
		PlayableMediaTypes: []string{"Video", "Audio"},
		SupportedCommands:  []string{},
		LastActivityDate:   formatEmbyTime(nowUTC()),
	}
	c.JSON(http.StatusOK, AuthenticationResult{
		User:        embyUser,
		AccessToken: tok.Token,
		ServerId:    h.serverID,
		SessionInfo: sess,
	})
}

// LogoutHandler 对应 /Sessions/Logout，Emby 客户端退出时调用。
// nowen 的 JWT 本身无状态，只需返回 204。
func (h *Handler) LogoutHandler(c *gin.Context) {
	c.Status(http.StatusNoContent)
}

// GetCurrentUserHandler 对应 /Users/Me 和 /Users/{id}。
// Infuse 登录后立即调用 /Users/Me 拉取当前用户详情，必须返回完整的 Policy。
func (h *Handler) GetCurrentUserHandler(c *gin.Context) {
	userID := c.GetString("user_id")
	if userID == "" {
		abortEmbyUnauthorized(c, "No user")
		return
	}
	user, err := h.userRepo.FindByID(userID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"Error": "User not found"})
		return
	}
	c.JSON(http.StatusOK, h.buildEmbyUser(user.ID, user.Username, user.Role == "admin"))
}

// GetUserByIDHandler 对应 /Users/{userId}。
// 同时兼容混写大小写（如 /emby/Users/me 或 /emby/Users/public）被 :userId 动态路由命中的情况。
// 对于非本人查询，非管理员返回 403。
func (h *Handler) GetUserByIDHandler(c *gin.Context) {
	rawID := c.Param("userId")
	if rawID == "" {
		rawID = c.Param("id")
	}
	if strings.EqualFold(rawID, "me") {
		h.GetCurrentUserHandler(c)
		return
	}
	if strings.EqualFold(rawID, "public") {
		h.PublicUsersHandler(c)
		return
	}
	if strings.EqualFold(rawID, "query") {
		h.UsersQueryHandler(c)
		return
	}
	targetID := h.resolveID(rawID)
	selfID := c.GetString("user_id")
	role := c.GetString("role")
	if targetID != selfID && role != "admin" {
		c.JSON(http.StatusForbidden, gin.H{"Error": "Forbidden"})
		return
	}
	user, err := h.userRepo.FindByID(targetID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"Error": "User not found"})
		return
	}
	out := h.buildEmbyUser(user.ID, user.Username, user.Role == "admin")
	if user.Avatar != "" {
		out.PrimaryImageTag = shortTag(user.ID + "|" + user.Avatar)
	}
	c.JSON(http.StatusOK, out)
}

// ListUsersHandler 对应 /Users，只允许管理员。
func (h *Handler) ListUsersHandler(c *gin.Context) {
	role := c.GetString("role")
	if role != "admin" {
		// 非管理员只能看到自己
		userID := c.GetString("user_id")
		u, err := h.userRepo.FindByID(userID)
		if err != nil {
			c.JSON(http.StatusOK, []EmbyUser{})
			return
		}
		c.JSON(http.StatusOK, []EmbyUser{h.buildEmbyUser(u.ID, u.Username, u.Role == "admin")})
		return
	}
	users, err := h.userRepo.List()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"Error": "Failed to list users"})
		return
	}
	out := make([]EmbyUser, 0, len(users))
	for i := range users {
		out = append(out, h.buildEmbyUser(users[i].ID, users[i].Username, users[i].Role == "admin"))
	}
	c.JSON(http.StatusOK, out)
}

// UsersQueryHandler 对应 GET /Users/Query（Emby 4.8+ 与 MoviePilot 常用的分页用户查询端点）。
func (h *Handler) UsersQueryHandler(c *gin.Context) {
	role := c.GetString("role")
	var out []EmbyUser
	if role != "admin" {
		userID := c.GetString("user_id")
		if u, err := h.userRepo.FindByID(userID); err == nil {
			out = []EmbyUser{h.buildEmbyUser(u.ID, u.Username, u.Role == "admin")}
		} else {
			out = []EmbyUser{}
		}
	} else {
		users, err := h.userRepo.List()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"Error": "Failed to list users"})
			return
		}
		out = make([]EmbyUser, 0, len(users))
		for i := range users {
			out = append(out, h.buildEmbyUser(users[i].ID, users[i].Username, users[i].Role == "admin"))
		}
	}

	total := len(out)
	startIndex := getIntQuery(c, "StartIndex", 0)
	if startIndex < 0 {
		startIndex = 0
	}
	limit := getIntQuery(c, "Limit", total)
	if startIndex > total {
		out = []EmbyUser{}
	} else {
		end := total
		if limit > 0 && startIndex+limit < end {
			end = startIndex + limit
		}
		out = out[startIndex:end]
	}

	c.JSON(http.StatusOK, QueryResult[EmbyUser]{
		Items:            out,
		TotalRecordCount: total,
		StartIndex:       startIndex,
	})
}

// buildEmbyUser 把 nowen User 构造成完整的 Emby User（含 Policy + Configuration）。
func (h *Handler) buildEmbyUser(userID, username string, isAdmin bool) EmbyUser {
	embyID := h.idMap.ToEmbyID(userID)
	allFolders := isAdmin
	folders := []string{}
	if !isAdmin {
		if policy, err := service.NewChildCatalog(h.userRepo.DB()).Policy(userID); err == nil {
			allFolders = !policy.ChildMode && policy.Libraries == nil
			for _, id := range policy.Libraries {
				folders = append(folders, h.idMap.ToEmbyID(id))
			}
		}
	}
	return EmbyUser{
		Name:                      username,
		ServerId:                  h.serverID,
		Id:                        embyID,
		HasPassword:               true,
		HasConfiguredPassword:     true,
		HasConfiguredEasyPassword: false,
		EnableAutoLogin:           false,
		LastLoginDate:             formatEmbyTime(nowUTC()),
		LastActivityDate:          formatEmbyTime(nowUTC()),
		Configuration: UserConfig{
			AudioLanguagePreference:    "",
			PlayDefaultAudioTrack:      true,
			SubtitleLanguagePreference: "",
			DisplayMissingEpisodes:     false,
			SubtitleMode:               "Default",
			EnableNextEpisodeAutoPlay:  true,
			RememberAudioSelections:    true,
			RememberSubtitleSelections: true,
			GroupedFolders:             []string{},
			OrderedViews:               []string{},
			LatestItemsExcludes:        []string{},
			MyMediaExcludes:            []string{},
		},
		Policy: UserPolicy{
			IsAdministrator:                isAdmin,
			IsHidden:                       false,
			IsDisabled:                     false,
			EnableUserPreferenceAccess:     true,
			EnableRemoteAccess:             true,
			EnableMediaPlayback:            true,
			EnableAudioPlaybackTranscoding: true,
			EnableVideoPlaybackTranscoding: true,
			EnablePlaybackRemuxing:         true,
			EnableContentDeletion:          isAdmin,
			EnableContentDownloading:       true,
			EnableSubtitleDownloading:      true,
			EnableSubtitleManagement:       isAdmin,
			EnableAllDevices:               true,
			EnableAllChannels:              true,
			EnableAllFolders:               allFolders,
			EnablePublicSharing:            false,
			EnableLiveTvAccess:             false,
			EnableLiveTvManagement:         false,
			InvalidLoginAttemptCount:       0,
			AuthenticationProviderId:       "Emby.Server.Implementations.Library.DefaultAuthenticationProvider",
			BlockedTags:                    []string{},
			EnabledChannels:                []string{},
			EnabledFolders:                 folders,
			EnabledDevices:                 []string{},
		},
	}
}

// resolveLocalAddress 构造给客户端回写的 LocalAddress（Emby 用它做跨网段切换）。
func resolveLocalAddress(c *gin.Context) string {
	scheme := "http"
	if c.Request.TLS != nil {
		scheme = "https"
	} else if xf := c.GetHeader("X-Forwarded-Proto"); xf != "" {
		scheme = xf
	}
	host := c.GetHeader("X-Forwarded-Host")
	if host == "" {
		host = c.Request.Host
	}
	return scheme + "://" + host
}

func nvl(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// resolveServerName 计算对外展示的 ServerName。
// 优先级：配置 Emby.ServerName > 主机名 > "nowen-video"。
func (h *Handler) resolveServerName() string {
	if name := strings.TrimSpace(h.cfg.Emby.ServerName); name != "" {
		return name
	}
	if hostname, err := os.Hostname(); err == nil && hostname != "" {
		return hostname
	}
	return "nowen-video"
}
