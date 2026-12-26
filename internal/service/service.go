package service

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"go.uber.org/zap"
)

// Services 聚合所有服务
type Services struct {
	User                *UserService
	Auth                *AuthService
	Library             *LibraryService
	Media               *MediaService
	Series              *SeriesService
	Stream              *StreamService
	MediaExecution      *MediaExecutionService
	ArtifactMaintenance *ArtifactMaintenanceService
	Metadata            *MetadataService
	Scanner             *ScannerService
	Playlist            *PlaylistService
	Recommend           *RecommendService
	Cast                *CastService
	Bookmark            *BookmarkService
	Comment             *CommentService
	Danmaku             *DanmakuService
	Permission          *PermissionService
	FileWatcher         *FileWatcherService
	NFO                 *NFOService
	Stats               *StatsService
	Webhook             *WebhookService
	VFS                 *VFSManager
	WebDAV              *WebDAVService
	RemoteStorage       *RemoteStorageService // V2.3: Alist / S3 统一管理
	WSHub               *WSHub
	AI                  *AIService
	ScrapeManager       *ScrapeManagerService
	FileManager         *FileManagerService
	AIAssistant         *AIAssistantService
	TheTVDB             *TheTVDBService
	Fanart              *FanartService
	ProviderChain       *ProviderChain
	Notification        *NotificationService
	SubtitleSearch      *SubtitleSearchService
	BatchMetadata       *BatchMetadataService
	ImportExport        *MediaImportExportService
	EmbyCompat          *EmbyCompatService
	// V2: 中期发展规划服务
	UserProfile     *UserProfileService
	OfflineDownload *OfflineDownloadService
	ABR             *ABRService
	Plugin          *PluginService
	Music           *MusicService
	Photo           *PhotoService
	Federation      *FederationService
	// V3: 新增服务
	AIScene *AISceneService
	// V6: P1~P3 新增功能
	ASR                *ASRService
	Preprocess         *PreprocessService
	SubtitlePreprocess *SubtitlePreprocessService
	GPUMonitor         *GPUMonitor
	// 电影系列合集
	Collection *CollectionService
	// 番号刮削服务（混合架构：Go 原生爬虫 + Python 微服务）
	AdultScraper *AdultScraperService
	// P3：番号批量刮削 + 进度推送
	AdultBatch *AdultBatchService
	// P3：智能镜像管理（多数据源可用性检测 + 熔断）
	AdultProxy *AdultProxyManager
	// P3：任务持久化存储
	AdultTaskStore *AdultTaskStore
	// 文件夹懒人刮削任务持久化存储
	AdultFolderTaskStore *AdultFolderTaskStore
	// P5：定时调度器（每日自动补刮）
	AdultScheduler *AdultScheduler
	// P5：元数据缓存（LRU+TTL，避免重复抓取）
	AdultCache *AdultMetadataCache
	// 自定义文件夹批量刮削（参考 mdcx：用户自选任意路径进行扫描+刮削）
	AdultFolderBatch *AdultFolderBatchService
	// 智能扫描重命名（独立子系统，不复用 FileManager）
	SmartRename *SmartRenameService
	// 扫描后处理：虚拟归类与命名映射（仅 DB 层；不动磁盘）
	ScanPostProcess *ScanPostProcessService
	// 懒人入库：源目录 → AI 自动分类/命名 → 建库 → 扫描
	LazyIngest *LazyIngestService
	// AI 成本：模型 catalog + 估价 + 累计花费
	AICost *AICostService
	// V7: AI 智能路由器（故障转移 / 用量监控 / 阈值预警）
	AIRouter *AIRouter
	// 正式版 AV / JAV 番号刮削与作品库子系统
	JavAssets  *JavAssetService
	JavCommit  *JavCommitService
	JavQueue   *JavQueueService
	JavCatalog *JavCatalogService
	// 全链路报错日志服务
	ErrorLog *ErrorLogService
}

func NewServices(repos *repository.Repositories, cfg *config.Config, logger *zap.SugaredLogger) *Services {
	mediaExecution, err := NewMediaExecutionService(repos.DB(), cfg, logger)
	if err != nil {
		panic(fmt.Sprintf("initialize media execution service: %v", err))
	}
	artifactMaintenance := NewArtifactMaintenanceService(repos.Transcode, cfg, logger)
	scanner := NewScannerService(repos.Media, repos.Series, cfg, logger)
	metadata := NewMetadataService(repos.Media, repos.Series, repos.Person, repos.MediaPerson, cfg, logger)

	// 创建WebSocket Hub
	wsHub := NewWSHub(logger)
	go wsHub.Run()

	// 注入WSHub到各服务
	scanner.SetWSHub(wsHub)
	artifactMaintenance.SetWSHub(wsHub)
	metadata.SetWSHub(wsHub)

	// 创建Library服务
	libService := NewLibraryService(repos.Library, repos.Media, repos.Series, repos.Favorite, repos.WatchHistory, repos.MediaPerson, repos.ScanClassification, repos.RecommendCache, repos.PlaybackStats, repos.MediaProbe, repos.MovieCollection, cfg, scanner, metadata, logger)
	libService.SetWSHub(wsHub)

	// 创建文件监听服务
	fileWatcher := NewFileWatcherService(cfg, logger, repos.Library, repos.Media, repos.Series, scanner, metadata)
	fileWatcher.SetWSHub(wsHub)
	if err := fileWatcher.Start(); err != nil {
		logger.Errorf("文件监听服务启动失败: %v", err)
	}

	// 注入文件监听到媒体库服务
	libService.SetFileWatcher(fileWatcher)

	// 创建新服务
	nfoService := NewNFOService(logger)
	metadata.SetNFOService(nfoService)
	scanner.SetCastImporter(func(m *model.Media) { metadata.ImportCastFromNFO(m) })
	scanner.SetSeriesCastImporter(func(ser *model.Series) { metadata.ImportSeriesCastFromNFO(ser) })
	go metadata.BackfillCastFromNFO()
	statsService := NewStatsService(repos.PlaybackStats, repos.Media, logger)
	webhookService := NewWebhookService(logger)
	vfsManager := NewVFSManager(logger)

	// 创建 WebDAV 存储服务
	webdavService := NewWebDAVService(cfg, logger, vfsManager)
	if err := webdavService.Initialize(); err != nil {
		logger.Warnf("WebDAV 服务初始化失败（可稍后在管理页面重新配置）: %v", err)
	}

	// V2.3: 创建远程存储统一服务（Alist + S3）
	remoteStorageService := NewRemoteStorageService(cfg, logger, vfsManager)
	if err := remoteStorageService.Initialize(); err != nil {
		logger.Warnf("远程存储服务初始化失败（可稍后在管理页面重新配置）: %v", err)
	}
	// 注入到全局 URL 解析器
	SetGlobalRemoteStorageService(remoteStorageService)

	// V2.1: 将 VFSManager 注入到 scanner 与 artifactMaintenance，支持 webdav:// 路径扫描

	// 创建 AI 服务
	aiService := NewAIService(cfg.AI, cfg, repos.Media, repos.AICache, logger)

	// 注入 AI 服务到元数据服务
	metadata.SetAIService(aiService)

	// 创建 TheTVDB 服务（剧集增强源）
	thetvdbService := NewTheTVDBService(repos.Media, repos.Series, cfg, logger)

	// 创建 Fanart.tv 服务（图片增强源）
	fanartService := NewFanartService(repos.Media, repos.Series, cfg, logger)

	// 创建番号刮削服务（混合架构：Go 原生爬虫 + Python 微服务）
	adultScraper := NewAdultScraperService(cfg, repos.Media, logger)
	adultScraper.SetAIService(aiService)
	// 注入 NFO 服务，使番号刮削成功后自动生成 .nfo 文件
	// 这样 Emby/Jellyfin/Infuse 等客户端能正确识别番号元数据
	adultScraper.SetNFOService(nfoService)
	// 注入演员仓储，使 AV 演员也能写入 Person 表并关联 MediaPerson
	adultScraper.SetPersonRepos(repos.Person, repos.MediaPerson)

	// 创建多数据源调度链（第三阶段：统一 Provider 接口）
	providerChain := NewProviderChain(logger)
	providerChain.Register(NewAdultProvider(adultScraper, repos.Library)) // 优先级 5：番号内容（最高优先级，仅匹配成人内容）
	providerChain.Register(NewTMDbProvider(metadata))                     // 优先级 10：主数据源
	providerChain.Register(NewDoubanProvider(metadata.douban))            // 优先级 20：豆瓣补充
	providerChain.Register(NewTheTVDBProvider(thetvdbService))            // 优先级 25：剧集增强
	providerChain.Register(NewBangumiProvider(metadata.bangumi))          // 优先级 30：动画专项
	providerChain.Register(NewFanartProvider(fanartService))              // 优先级 50：图片增强
	providerChain.Register(NewAIProvider(aiService))                      // 优先级 100：AI 兜底

	// 注入 ProviderChain 到元数据服务
	metadata.SetProviderChain(providerChain)

	// 注入 TheTVDB 服务到元数据服务（用于手动匹配）
	metadata.SetTheTVDBService(thetvdbService)

	// 创建推荐服务并注入 AI
	recommendService := NewRecommendService(repos.Media, repos.Series, repos.WatchHistory, repos.Favorite, repos.RecommendCache, logger)
	recommendService.SetAIService(aiService)

	// 创建刮削管理服务
	scrapeManager := NewScrapeManagerService(
		repos.ScrapeTask, repos.ScrapeHistory,
		repos.Media, repos.Series,
		metadata, aiService, logger,
	)
	scrapeManager.SetWSHub(wsHub)

	// 创建文件管理服务
	fileManager := NewFileManagerService(
		repos.Media, repos.Series, repos.FileOpLog,
		metadata, aiService, logger,
	)
	fileManager.SetWSHub(wsHub)

	// 创建AI助手服务
	aiAssistant := NewAIAssistantService(
		aiService, fileManager,
		repos.Media, repos.Series, logger,
	)
	aiAssistant.SetWSHub(wsHub)

	// 创建智能通知服务
	notificationService := NewNotificationService(logger)

	// 创建字幕在线搜索服务
	subtitleSearchService := NewSubtitleSearchService("", cfg.Cache.CacheDir, logger)

	// 创建 ASR 语音识别字幕服务
	asrService := NewASRService(cfg, repos.Media, logger)
	asrService.SetWSHub(wsHub)
	asrService.SetAIService(aiService) // Phase 4: 字幕翻译需要 AI 服务

	// 创建批量元数据编辑服务
	batchMetadataService := NewBatchMetadataService(repos.DB(), logger)

	// 创建媒体库导入/导出服务
	importExportService := NewMediaImportExportService(repos.DB(), logger)

	// 创建 EMBY 兼容服务
	embyCompatService := NewEmbyCompatService(repos.Media, repos.Series, nfoService, scanner, logger)
	embyCompatService.SetWSHub(wsHub)

	// V2: 创建多用户配置文件服务
	userProfileService := NewUserProfileService(repos.DB(), logger)

	// V2: 创建离线下载服务
	offlineDownloadService := NewOfflineDownloadService(repos.DB(), filepath.Join(cfg.Cache.CacheDir, "downloads"), logger)
	offlineDownloadService.SetWSHub(wsHub)

	// V2: 创建ABR自适应码率服务
	// 使用 MediaExecutionService 检测后的实际硬件加速模式（而非配置中的 "auto"）
	detectedHWAccel := mediaExecution.GetHWAccelInfo()
	abrService := NewABRService(cfg, detectedHWAccel, logger)
	abrService.SetWSHub(wsHub)

	// 创建 GPU 安全监控服务
	// 【最佳性能策略】GPU 安全阈值直接使用内置默认值（85% / 80℃ / 60% / 70℃），
	// 不再暴露给用户手动调节，保证硬件不过载的同时无需心智负担。
	gpuThresholdCfg := DefaultGPUThresholdConfig()
	gpuMonitor := NewGPUMonitor(detectedHWAccel, gpuThresholdCfg, logger)
	gpuMonitor.SetWSHub(wsHub)
	gpuMonitor.Start()

	// 创建视频预处理服务
	preprocessService := NewPreprocessService(cfg, repos.Preprocess, repos.Media, abrService, detectedHWAccel, logger)
	preprocessService.SetWSHub(wsHub)
	preprocessService.SetGPUMonitor(gpuMonitor)

	// 创建字幕预处理服务
	subtitlePreprocessService := NewSubtitlePreprocessService(cfg, repos.SubtitlePreprocess, repos.Media, asrService, scanner, logger)
	subtitlePreprocessService.SetWSHub(wsHub)

	// V2: 创建可扩展插件系统
	pluginService := NewPluginService(repos.DB(), filepath.Join(cfg.Cache.CacheDir, "plugins"), logger)

	// V2: 创建音乐库服务
	musicService := NewMusicService(repos.DB(), logger)

	// V2: 创建图片库服务
	photoService := NewPhotoService(repos.DB(), filepath.Join(cfg.Cache.CacheDir, "thumbnails", "photos"), logger)

	// V2: 创建多服务器联邦架构服务
	federationService := NewFederationService(repos.DB(), fmt.Sprintf("node_local_%d", cfg.App.Port), logger)
	federationService.SetWSHub(wsHub)

	// V3: 创建AI场景识别服务
	aiSceneService := NewAISceneService(
		cfg, aiService,
		repos.Media, repos.VideoChapter, repos.VideoHighlight,
		repos.AIAnalysisTask, repos.CoverCandidate, logger,
	)
	aiSceneService.SetWSHub(wsHub)

	svcs := &Services{
		User:                NewUserService(repos.User, repos.AuditLog, cfg, logger),
		Auth:                NewAuthService(repos.User, repos.InviteCode, repos.LoginLog, repos.AuditLog, cfg, logger),
		Library:             libService,
		Media:               NewMediaService(repos.Media, repos.Series, repos.WatchHistory, repos.Favorite, repos.Library, repos.PlaybackStats, cfg, logger),
		Series:              NewSeriesService(repos.Series, repos.Media, logger),
		Stream:              NewStreamService(repos.Media, repos.Series, mediaExecution, cfg, logger),
		MediaExecution:      mediaExecution,
		ArtifactMaintenance: artifactMaintenance,
		Metadata:            metadata,
		Scanner:             scanner,
		Playlist:            NewPlaylistService(repos.Playlist, logger),
		Recommend:           recommendService,
		Cast:                NewCastService(repos.Media, cfg, logger),
		Bookmark:            NewBookmarkService(repos.Bookmark, repos.Media, logger),
		Comment:             NewCommentService(repos.Comment, repos.Media, logger),
		Danmaku: func() *DanmakuService {
			d := NewDanmakuService(repos.Danmaku, repos.Media, logger)
			d.SetCommentRepo(repos.Comment)
			d.SetSettingRepo(repos.SystemSetting)
			d.SetSeriesRepo(repos.Series)
			d.SetConfig(cfg)
			return d
		}(),
		Permission:          NewPermissionService(repos.UserPermission, repos.ContentRating, repos.WatchHistory, logger, repos.DB()),
		FileWatcher:         fileWatcher,
		NFO:                 nfoService,
		Stats:               statsService,
		Webhook:             webhookService,
		VFS:                 vfsManager,
		WebDAV:              webdavService,
		RemoteStorage:       remoteStorageService,
		WSHub:               wsHub,
		AI:                  aiService,
		ScrapeManager:       scrapeManager,
		FileManager:         fileManager,
		AIAssistant:         aiAssistant,
		TheTVDB:             thetvdbService,
		Fanart:              fanartService,
		ProviderChain:       providerChain,
		Notification:        notificationService,
		SubtitleSearch:      subtitleSearchService,
		BatchMetadata:       batchMetadataService,
		ImportExport:        importExportService,
		EmbyCompat:          embyCompatService,
		// V2
		UserProfile:     userProfileService,
		OfflineDownload: offlineDownloadService,
		ABR:             abrService,
		Plugin:          pluginService,
		Music:           musicService,
		Photo:           photoService,
		Federation:      federationService,
		// V3
		AIScene: aiSceneService,
		// V6: P1~P3 新增功能
		ASR:                asrService,
		Preprocess:         preprocessService,
		SubtitlePreprocess: subtitlePreprocessService,
		GPUMonitor:         gpuMonitor,
		// 电影系列合集
		Collection: NewCollectionService(repos.MovieCollection, repos.Media, logger),
		// 番号刮削
		AdultScraper: adultScraper,
		// 全链路报错日志
		ErrorLog: NewErrorLogService(repos.ErrorLog, repos.Media),
	}

	// ==================== P3~P5：番号刮削扩展服务 ====================
	adultProxy := NewAdultProxyManager()
	adultCache := NewAdultMetadataCache(cfg.App.DataDir)
	adultTaskStore := NewAdultTaskStore(cfg.App.DataDir)
	adultFolderTaskStore := NewAdultFolderTaskStore(cfg.App.DataDir)
	adultBatch := NewAdultBatchService(adultScraper, wsHub)
	adultBatch.SetTaskStore(adultTaskStore)
	adultScheduler := NewAdultScheduler(adultBatch, adultProxy, adultScraper)
	adultFolderBatch := NewAdultFolderBatchService(adultScraper, wsHub)
	adultFolderBatch.SetTaskStore(adultFolderTaskStore)

	svcs.AdultProxy = adultProxy
	svcs.AdultCache = adultCache
	svcs.AdultTaskStore = adultTaskStore
	svcs.AdultFolderTaskStore = adultFolderTaskStore
	svcs.AdultBatch = adultBatch
	svcs.AdultScheduler = adultScheduler
	svcs.AdultFolderBatch = adultFolderBatch

	// 智能扫描重命名服务（独立于 FileManager）
	smartRenameCfg := DefaultSmartRenameConfig()
	svcs.SmartRename = NewSmartRenameService(
		repos.Rename, repos.Media, repos.Series,
		aiService, smartRenameCfg, logger,
	)

	// 扫描后处理服务：仅 DB 层的虚拟归类与命名映射
	// 与 SmartRename 完全独立，不会触发任何磁盘操作。
	scanPostCfg := DefaultScanPostProcessConfig()
	// 🚀 AutoPilot：启用「全自动托管」后，强制每条都走 AI（不依赖阈值）。
	if cfg.AI.AutoPilot {
		scanPostCfg.ForceAIIdentify = true
		scanPostCfg.EnableAIFallback = true
		scanPostCfg.AIConfidenceThreshold = 1.0
	}
	svcs.ScanPostProcess = NewScanPostProcessService(
		repos.ScanClassification, repos.Media, repos.Library,
		aiService, scanPostCfg, logger,
	)
	// 创建并注入硬链接整理服务（AI 自动整理完成后，按虚拟路径创建硬链接）
	organizeHardlink := NewOrganizeHardlinkService(repos.ScanClassification, repos.Media, repos.Library, logger)
	svcs.ScanPostProcess.SetOrganizeHardlinkService(organizeHardlink)
	svcs.ScanPostProcess.SetAdultScraperService(adultScraper)
	svcs.ScanPostProcess.SetSeriesRepo(repos.Series)
	svcs.ScanPostProcess.SetWSHub(wsHub)
	svcs.ScanPostProcess.Start()

	// 懒人入库服务（依赖 SmartRename + Library + ScanPostProcess + DB）
	svcs.LazyIngest = NewLazyIngestService(
		repos.DB(), svcs.SmartRename, svcs.Library, svcs.ScanPostProcess,
		DefaultLazyIngestConfig(), logger,
	)
	svcs.LazyIngest.SetWSHub(wsHub)

	// AI 成本估算服务（无状态，仅依赖 AIService 取累计 token）
	svcs.AICost = NewAICostService(aiService)

	// V7：AI 智能路由器（故障转移 / 用量监控 / 阈值预警）
	// 构造函数内部会调用 aiService.SetRouter(r) 进行双向注入。
	svcs.AIRouter = NewAIRouter(aiService, svcs.AICost, repos.AIUsage, repos.AIFailover, cfg, logger)
	// 启动时从库里装载当月已用 token（报表连续性）
	svcs.AIRouter.LoadMonthUsage()

	// 启动调度器（后台循环，默认未启用，需配置开启）
	adultScheduler.Start()

	// 延迟注入：SeriesService 需要 MediaPersonRepo（用于合并时迁移演职员关联）
	svcs.Series.SetMediaPersonRepo(repos.MediaPerson)

	// 延迟注入：LibraryService 需要 SeriesService（用于扫描后自动合并重复剧集）
	svcs.Library.SetSeriesService(svcs.Series)

	// 延迟注入：LibraryService 需要 CollectionService（用于扫描+刮削后自动匹配电影系列合集）
	svcs.Library.SetCollectionService(svcs.Collection)
	svcs.Collection.SetNFOService(nfoService)
	metadata.SetCollectionEvidence(svcs.Collection.RecordTMDbCollection)
	scanner.SetNFOSeriesRecorder(svcs.Collection.RecordNFOSeries)

	// 延迟注入：LibraryService / FileWatcher 需要 ScanPostProcessService（用于扫描后同步执行 AI 自动整理）
	svcs.Library.SetScanPostProcessService(svcs.ScanPostProcess)
	fileWatcher.SetScanPostProcessService(svcs.ScanPostProcess)

	// 延迟注入：StreamService 需要 PreprocessService（用于自动选择预处理内容）
	svcs.Stream.SetPreprocessService(preprocessService)

	// 延迟注入：StreamService 需要 SystemSettingRepo（用于读取播放偏好设置）
	svcs.Stream.SetSettingRepo(repos.SystemSetting)

	// 延迟注入：PreprocessService 需要 SystemSettingRepo（用于读取 ABR 策略等配置）
	preprocessService.SetSettingRepo(repos.SystemSetting)

	// V2.1 延迟注入：Scanner 与 Stream 都需要 VFSManager（支持 webdav:// 路径）
	scanner.SetVFSManager(vfsManager)
	svcs.Stream.SetVFSManager(vfsManager)
	svcs.Stream.SetScanner(scanner)
	preprocessService.SetVFSManager(vfsManager)
	nfoService.SetVFSManager(vfsManager)

	// 延迟注入：扫描完成后自动触发预处理（受系统设置控制）
	scanner.SetOnScanComplete(func(libraryID string) {
		// 检查系统设置：是否启用扫描后自动预处理
		autoPreprocess := false
		if setting, err := repos.SystemSetting.Get("auto_preprocess_on_scan"); err == nil && (setting == "true" || setting == "1") {
			autoPreprocess = true
		}

		if autoPreprocess {
			count, err := preprocessService.SubmitLibrary(libraryID, 0)
			if err != nil {
				logger.Warnf("扫描后自动提交预处理失败: %v", err)
			} else if count > 0 {
				logger.Infof("扫描后自动提交 %d 个预处理任务", count)
			}
		} else {
			logger.Info("扫描后自动预处理已关闭（可在系统设置中开启）")
		}

		// P1: 扫描后自动触发字幕预处理（如果配置启用）
		if cfg.AI.AutoSubtitlePreprocess && autoPreprocess {
			var targetLangs []string
			if cfg.AI.SubtitleTargetLangs != "" {
				for _, lang := range strings.Split(cfg.AI.SubtitleTargetLangs, ",") {
					lang = strings.TrimSpace(lang)
					if lang != "" {
						targetLangs = append(targetLangs, lang)
					}
				}
			}
			subCount, err := subtitlePreprocessService.SubmitLibrary(libraryID, targetLangs, false)
			if err != nil {
				logger.Warnf("扫描后自动提交字幕预处理失败: %v", err)
			} else if subCount > 0 {
				logger.Infof("扫描后自动提交 %d 个字幕预处理任务", subCount)
			}
		}

		// 扫描后处理不再在 onScanComplete 中异步入队。
		// 原因：LibraryService.Scan / Reindex / FileWatcher 增量扫描已经在主链路中同步执行 AI 整理，
		// 若这里再次 EnqueueLibrary，会导致同一批媒体重复 AI 识别、重复硬链接同步和额外耗时。
		logger.Infof("扫描完成回调：跳过异步 AI 整理入队 library_id=%s（主扫描链路已同步处理）", libraryID)
		// 注意：电影系列合集匹配已移至 library.go 中刮削完成后执行，确保标题已更新
	})

	return svcs
}
