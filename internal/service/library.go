package service

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"go.uber.org/zap"
)

// LibraryService 媒体库服务
type LibraryService struct {
	directoryJobs   sync.Map // one short-lived preview or result per library
	directoryWrites sync.Map // serialize directory operations with library edits and removals

	repo                   *repository.LibraryRepo
	mediaRepo              *repository.MediaRepo
	seriesRepo             *repository.SeriesRepo
	favRepo                *repository.FavoriteRepo           // 收藏仓储（用于级联清理）
	historyRepo            *repository.WatchHistoryRepo       // 观看历史仓储（用于级联清理）
	mediaPersonRepo        *repository.MediaPersonRepo        // 演职人员关联仓储（用于级联清理刮削数据）
	scanClassificationRepo *repository.ScanClassificationRepo // 扫描归类仓储（用于级联清理分类记录）
	recommendCacheRepo     *repository.RecommendCacheRepo     // 推荐快照（媒体集合变化时全量失效）
	playbackStatsRepo      *repository.PlaybackStatsRepo      // 播放统计（用于清理被删媒体的派生数据）
	mediaProbeRepo         *repository.MediaProbeRepo         // 媒体探测缓存
	movieCollectionRepo    *repository.MovieCollectionRepo    // 电影合集（用于清理删除后产生的空合集）
	cfg                    *config.Config                     // 用于访问 CacheDir 以清理磁盘上的刮削缓存
	scanner                *ScannerService
	metadata               *MetadataService
	seriesService          *SeriesService          // 剧集合集服务（用于扫描后自动合并）
	collectionService      *CollectionService      // 电影系列合集服务（用于扫描后自动匹配）
	scanPostProcess        *ScanPostProcessService // AI 自动整理：虚拟归类与命名（扫描后同步执行）
	javQueue               *JavQueueService        // 番号库异步补全队列（与普通影视刮削严格隔离）
	logger                 *zap.SugaredLogger
	scanning               sync.Map            // 记录正在扫描的媒体库ID
	scanStates             sync.Map            // 持久化当前扫描阶段：libraryID -> *ScanPhaseData
	wsHub                  *WSHub              // WebSocket事件广播
	fileWatcher            *FileWatcherService // 文件监听服务
}

func NewLibraryService(
	repo *repository.LibraryRepo,
	mediaRepo *repository.MediaRepo,
	seriesRepo *repository.SeriesRepo,
	favRepo *repository.FavoriteRepo,
	historyRepo *repository.WatchHistoryRepo,
	mediaPersonRepo *repository.MediaPersonRepo,
	scanClassificationRepo *repository.ScanClassificationRepo,
	recommendCacheRepo *repository.RecommendCacheRepo,
	playbackStatsRepo *repository.PlaybackStatsRepo,
	mediaProbeRepo *repository.MediaProbeRepo,
	movieCollectionRepo *repository.MovieCollectionRepo,
	cfg *config.Config,
	scanner *ScannerService,
	metadata *MetadataService,
	logger *zap.SugaredLogger,
) *LibraryService {
	return &LibraryService{
		repo:                   repo,
		mediaRepo:              mediaRepo,
		seriesRepo:             seriesRepo,
		favRepo:                favRepo,
		historyRepo:            historyRepo,
		mediaPersonRepo:        mediaPersonRepo,
		scanClassificationRepo: scanClassificationRepo,
		recommendCacheRepo:     recommendCacheRepo,
		playbackStatsRepo:      playbackStatsRepo,
		mediaProbeRepo:         mediaProbeRepo,
		movieCollectionRepo:    movieCollectionRepo,
		cfg:                    cfg,
		scanner:                scanner,
		metadata:               metadata,
		logger:                 logger,
	}
}

// SetWSHub 设置WebSocket Hub（延迟注入，避免循环依赖）
func (s *LibraryService) SetWSHub(hub *WSHub) {
	s.wsHub = hub
}

// SetFileWatcher 设置文件监听服务（延迟注入）
func (s *LibraryService) SetFileWatcher(fw *FileWatcherService) {
	s.fileWatcher = fw
	if fw != nil {
		fw.scanLock = &s.scanning
	}
}

// SetSeriesService 设置剧集合集服务（延迟注入，用于扫描后自动合并重复剧集）
func (s *LibraryService) SetSeriesService(ss *SeriesService) {
	s.seriesService = ss
}

// SetCollectionService 设置电影系列合集服务（延迟注入，用于扫描后自动匹配系列电影）
func (s *LibraryService) SetCollectionService(cs *CollectionService) {
	s.collectionService = cs
}

// SetScanPostProcessService 设置扫描后处理服务（延迟注入，用于扫描后同步执行 AI 自动整理）
func (s *LibraryService) SetScanPostProcessService(spp *ScanPostProcessService) {
	s.scanPostProcess = spp
}

// SetJavQueueService 注入番号库异步补全队列
func (s *LibraryService) SetJavQueueService(q *JavQueueService) {
	s.javQueue = q
}

// CleanOrphanedData 清理孤立数据：删除 library_id 指向已不存在的媒体库的 Media 和 Series 记录
// 用于处理历史遗留的数据不一致问题（旧版本删除媒体库时未级联清理关联数据）
func (s *LibraryService) CleanOrphanedData() {
	libs, err := s.repo.List()
	if err != nil {
		s.logger.Errorf("清理孤立数据失败（获取媒体库列表出错）: %v", err)
		return
	}

	// 收集所有有效的媒体库 ID
	var validIDs []string
	for _, lib := range libs {
		validIDs = append(validIDs, lib.ID)
	}

	// 清理孤立的 Media 记录
	mediaCount, err := s.mediaRepo.CleanOrphanedByLibraryIDs(validIDs)
	if err != nil {
		s.logger.Errorf("清理孤立媒体数据失败: %v", err)
	} else if mediaCount > 0 {
		s.logger.Infof("已清理 %d 条孤立媒体记录", mediaCount)
	}

	// 清理幽灵 Media 记录（library_id 为空的无主记录，由豆瓣刮削 Series 时误创建）
	ghostCount, err := s.mediaRepo.CleanGhostMedia()
	if err != nil {
		s.logger.Errorf("清理幽灵媒体数据失败: %v", err)
	} else if ghostCount > 0 {
		s.logger.Infof("已清理 %d 条幽灵媒体记录（library_id 为空）", ghostCount)
	}

	// 清理孤立的 Series 记录
	seriesCount, err := s.seriesRepo.CleanOrphanedByLibraryIDs(validIDs)
	if err != nil {
		s.logger.Errorf("清理孤立剧集合集数据失败: %v", err)
	} else if seriesCount > 0 {
		s.logger.Infof("已清理 %d 条孤立剧集合集记录", seriesCount)
	}

	// 清理空合集（episode_count 为 0 的合集记录，通常是文件被删除后的残留）
	emptyCount, err := s.seriesRepo.CleanEmptySeries()
	if err != nil {
		s.logger.Errorf("清理空合集数据失败: %v", err)
	} else if emptyCount > 0 {
		s.logger.Infof("已清理 %d 条空合集记录（episode_count = 0）", emptyCount)
	}

	if mediaCount > 0 || ghostCount > 0 || seriesCount > 0 || emptyCount > 0 {
		s.logger.Infof("数据清理完成（孤立媒体: %d, 幽灵媒体: %d, 孤立合集: %d, 空合集: %d）", mediaCount, ghostCount, seriesCount, emptyCount)
	}

	// 清理孤立的收藏记录（media_id 指向的媒体已不存在）
	if s.favRepo != nil {
		favCount, err := s.favRepo.CleanOrphaned()
		if err != nil {
			s.logger.Errorf("清理孤立收藏数据失败: %v", err)
		} else if favCount > 0 {
			s.logger.Infof("已清理 %d 条孤立收藏记录", favCount)
		}
	}

	// 清理孤立的观看历史记录（media_id 指向的媒体已不存在）
	if s.historyRepo != nil {
		historyCount, err := s.historyRepo.CleanOrphaned()
		if err != nil {
			s.logger.Errorf("清理孤立观看历史数据失败: %v", err)
		} else if historyCount > 0 {
			s.logger.Infof("已清理 %d 条孤立观看历史记录", historyCount)
		}
	}
}

// Create 创建媒体库（单路径，兼容旧调用）
func (s *LibraryService) Create(name, path, libType string) (*model.Library, error) {
	return s.CreateWithPaths(name, []string{path}, libType)
}

// CreateWithPaths 创建媒体库（支持多个路径）
// paths[0] 作为主路径写入 Path，其余写入 ExtraPaths
func (s *LibraryService) CreateWithPaths(name string, paths []string, libType string) (*model.Library, error) {
	return s.CreateConfigured(name, paths, libType, nil)
}

func (s *LibraryService) CreateConfigured(name string, paths []string, libType string, configure func(*model.Library)) (*model.Library, error) {
	if len(paths) == 0 {
		return nil, fmt.Errorf("至少需要一个媒体文件夹路径")
	}
	lib := &model.Library{
		Name: name,
		Type: libType,
	}
	lib.SetAllPaths(paths)
	var err error
	if configure == nil {
		err = s.repo.Create(lib)
	} else {
		err = s.repo.CreateConfigured(lib, configure)
	}
	if err != nil {
		return nil, err
	}
	if len(paths) > 1 {
		s.logger.Infof("创建媒体库: %s -> %d 个路径 (主: %s)", name, len(paths), lib.Path)
	} else {
		s.logger.Infof("创建媒体库: %s -> %s", name, lib.Path)
	}

	// 如果启用了文件监控，后台异步注册监听（避免大目录遍历阻塞新建媒体库响应）
	if lib.EnableFileWatch && s.fileWatcher != nil {
		libCopy := *lib
		go s.fileWatcher.WatchLibrary(&libCopy)
	}

	return lib, nil
}

// List 获取所有媒体库
func (s *LibraryService) List() ([]model.Library, error) {
	return s.repo.List()
}

// ActiveScanPhases 返回当前仍在运行的扫描阶段状态。
// 该状态保存在服务内存中，用于前端切换 Tab / 刷新页面后恢复进度展示。
func (s *LibraryService) ActiveScanPhases() []ScanPhaseData {
	states := make([]ScanPhaseData, 0)
	s.scanStates.Range(func(_, value any) bool {
		if v, ok := value.(*ScanPhaseData); ok && v != nil {
			states = append(states, *v)
		}
		return true
	})
	return states
}

func (s *LibraryService) setScanPhaseState(data *ScanPhaseData) {
	if data == nil || data.LibraryID == "" {
		return
	}
	s.scanStates.Store(data.LibraryID, data)
}

func (s *LibraryService) clearScanPhaseState(libraryID string) {
	if libraryID != "" {
		s.scanStates.Delete(libraryID)
	}
}

// RecentScanFailures returns the latest failed update, if any, for each library.
func (s *LibraryService) RecentScanFailures() (map[string]string, error) {
	return s.repo.ScanFailures()
}

func (s *LibraryService) saveScanFailure(libraryID, message string) {
	if err := s.repo.SetScanFailure(libraryID, message); err != nil {
		s.logger.Warnf("保存影片库更新状态失败: %s: %v", libraryID, err)
	}
}

func (s *LibraryService) beginScan(lib *model.Library) {
	s.setScanPhaseState(&ScanPhaseData{
		LibraryID: lib.ID, LibraryName: lib.Name, Phase: "scanning",
		StepCurrent: 1, StepTotal: 3, Message: "正在检查影片文件夹",
	})
}

func (s *LibraryService) reportScanFailure(lib *model.Library, message string) {
	s.saveScanFailure(lib.ID, message)
	s.clearScanPhaseState(lib.ID)
	if s.wsHub != nil {
		s.wsHub.BroadcastEvent(EventScanFailed, &ScanProgressData{
			LibraryID: lib.ID, LibraryName: lib.Name, Phase: "scanning", Message: message,
		})
	}
}

func (s *LibraryService) checkScanFolders(lib *model.Library) bool {
	paths := lib.AllPaths()
	if len(paths) == 0 {
		s.logger.Errorf("媒体库未配置任何路径 (媒体库: %s)", lib.Name)
		s.reportScanFailure(lib, "还没有配置影片文件夹")
		return false
	}
	for _, path := range paths {
		info, err := os.Stat(path)
		if err == nil && !info.IsDir() {
			s.logger.Errorf("媒体库路径不是目录: %s (媒体库: %s)", path, lib.Name)
			s.reportScanFailure(lib, "配置的路径不是文件夹")
			return false
		}
		if err == nil {
			var dir *os.File
			dir, err = os.Open(path)
			if err == nil {
				// 检查目录能否实际读取，避免只凭 stat 成功就清理旧索引。
				_, err = dir.Readdirnames(1)
				_ = dir.Close()
			}
		}
		if err != nil && err != io.EOF {
			s.logger.Errorf("媒体库路径不可访问: %s (媒体库: %s) err=%v", path, lib.Name, err)
			s.reportScanFailure(lib, "文件夹无法访问。请确认已挂载，并允许服务读取。")
			return false
		}
	}
	return true
}

// Scan 触发扫描（异步）- 包含文件扫描和元数据刮削
func (s *LibraryService) Scan(id string) error {
	lib, err := s.repo.FindByID(id)
	if err != nil {
		return ErrLibraryNotFound
	}

	// 防止重复扫描
	if task, scanning := s.scanning.LoadOrStore(id, true); scanning {
		if _, ok := task.(*directoryJob); ok {
			return ErrDirectoryBusy
		}
		return ErrScanInProgress
	}

	s.beginScan(lib)
	go func() {
		defer s.scanning.Delete(id)
		defer s.clearScanPhaseState(id)

		if !s.checkScanFolders(lib) {
			return
		}

		// 先清理已不在当前媒体库目录下的历史残留媒体与关联缓存（如更换媒体库目录后的旧片记录）
		if purged, purgeErr := s.PurgeOutOfRootMedia(lib); purgeErr != nil {
			s.logger.Warnf("媒体库 %s 清理越界旧媒体失败: %v", lib.Name, purgeErr)
		} else if purged > 0 {
			s.logger.Infof("媒体库 %s 扫描前已清理 %d 条旧目录残留媒体记录及关联缓存", lib.Name, purged)
		}

		// 用户可感知的主阶段固定为：1. 入库进度 → 2. AI 整理进度 → 3. 元数据刮削进度。
		// 合并/匹配等收尾任务不单独占主进度阶段，避免刷新后进度条顺序混乱。
		stepTotal := 3
		needAIOrganize := !lib.IsJavLibrary() && s.scanPostProcess != nil && lib.AutoOrganizeMode != model.AutoOrganizeOff
		stepCurrent := 0

		// 广播阶段事件的辅助函数
		broadcastPhase := func(phase, message string) {
			stepCurrent++
			data := &ScanPhaseData{
				LibraryID:   id,
				LibraryName: lib.Name,
				Phase:       phase,
				StepCurrent: stepCurrent,
				StepTotal:   stepTotal,
				Message:     message,
			}
			s.setScanPhaseState(data)
			if s.wsHub != nil {
				s.wsHub.BroadcastEvent(EventScanPhase, data)
			}
		}
		updatePhaseProgress := func(phase string, current, total int, message string) {
			data := &ScanPhaseData{
				LibraryID:   id,
				LibraryName: lib.Name,
				Phase:       phase,
				StepCurrent: stepCurrent,
				StepTotal:   stepTotal,
				Current:     current,
				Total:       total,
				Message:     message,
			}
			s.setScanPhaseState(data)
			if s.wsHub != nil {
				s.wsHub.BroadcastEvent(EventScanPhase, data)
			}
		}

		// 第一步：扫描文件。scan_completed / onScanComplete 由完整多阶段流程结束时统一发送，避免前端提前刷新。
		broadcastPhase("scanning", fmt.Sprintf("正在扫描媒体文件: %s", lib.Name))
		count, err := s.scanner.ScanLibraryWithOptions(lib, ScanLibraryOptions{SuppressCompletedEvent: true, SuppressCompletionCallback: true, SuppressFailedEvent: true})
		if err != nil {
			s.logger.Errorf("扫描媒体库失败: %s, 错误: %v", lib.Name, err)
			s.reportScanFailure(lib, "读取影片时出错。请检查文件夹后重试。")
			return
		}

		if err := s.repo.MarkScanned(id); err != nil {
			s.logger.Warnf("记录扫描时间失败: %v", err)
		}

		s.logger.Infof("媒体库 %s 文件扫描完成，新增 %d 个媒体", lib.Name, count)
		updatePhaseProgress("scanning", count, count, fmt.Sprintf("入库完成: 新增 %d 个媒体", count))

		// 第二步：AI 自动整理 — 识别、归类、命名与可选硬链接。
		broadcastPhase("ai_organizing", fmt.Sprintf("正在 AI 整理: %s", lib.Name))
		if needAIOrganize {
			okCount, totalAI, err := s.scanPostProcess.ProcessUnprocessedLibraryWithProgress(id, func(current, total, okCount int) {
				updatePhaseProgress("ai_organizing", current, total, fmt.Sprintf("AI 整理进度: [%d/%d] 成功 %d", current, total, okCount))
			})
			if err != nil {
				s.logger.Warnf("媒体库 %s AI 自动整理失败: %v", lib.Name, err)
			} else if totalAI == 0 {
				updatePhaseProgress("ai_organizing", 1, 1, fmt.Sprintf("媒体库 %s 无新增待 AI 整理媒体，已跳过", lib.Name))
				s.logger.Infof("媒体库 %s 无新增待 AI 整理媒体，跳过 AI 调用", lib.Name)
			} else {
				s.logger.Infof("媒体库 %s AI 自动整理完成: 成功 %d / 待整理 %d", lib.Name, okCount, totalAI)
				s.syncSeriesTitlesFromEpisodes(id)
			}
		} else {
			updatePhaseProgress("ai_organizing", 1, 1, fmt.Sprintf("媒体库 %s 已跳过 AI 整理", lib.Name))
		}

		// 第三步：自动刮削元数据（按库模式严格分流：番号库绝不走通用影视源或云端 AI）
		if lib.IsJavLibrary() {
			if s.javQueue != nil {
				updatePhaseProgress("scraping", 1, 1, fmt.Sprintf("媒体库 %s 已入库，后台按番号补全中", lib.Name))
				if job, qErr := s.javQueue.EnqueueLibraryScan(id, "scan"); qErr != nil {
					s.logger.Warnf("番号库 %s 后台补全入队失败: %v", lib.Name, qErr)
				} else if job != nil {
					s.logger.Infof("番号库 %s 已入库，后台补全任务已创建 job_id=%s total=%d", lib.Name, job.ID, job.Total)
				}
			} else {
				updatePhaseProgress("scraping", 1, 1, fmt.Sprintf("媒体库 %s 已入库", lib.Name))
			}
		} else if lib.AutoScrapeMetadata {
			broadcastPhase("scraping", fmt.Sprintf("正在刮削元数据: %s", lib.Name))
			if lib.Type == "tvshow" || lib.Type == "mixed" {
				// 剧集库/混合库：优先刮削合集元数据，然后同步到各集
				seriesSuccess, seriesFailed := s.metadata.ScrapeAllSeries(id)
				if seriesSuccess > 0 || seriesFailed > 0 {
					s.logger.Infof("媒体库 %s 剧集合集刮削: 成功 %d, 失败 %d", lib.Name, seriesSuccess, seriesFailed)
				}
			}
			if lib.Type != "tvshow" {
				// 电影库/混合库：刮削电影类型的媒体
				mediaList, err := s.mediaRepo.ListByLibraryID(id)
				if err == nil && len(mediaList) > 0 {
					// 混合库只刮削电影类型的媒体，剧集已由上面的合集刮削处理
					if lib.Type == "mixed" {
						var movieList []model.Media
						for _, m := range mediaList {
							if m.MediaType == "movie" {
								movieList = append(movieList, m)
							}
						}
						mediaList = movieList
					}
					if len(mediaList) > 0 {
						success, failed := s.metadata.ScrapeLibrary(id, mediaList)
						if success > 0 || failed > 0 {
							s.logger.Infof("媒体库 %s 元数据刮削: 成功 %d, 失败 %d", lib.Name, success, failed)
						}
					}
				}
			}
		} else {
			s.logger.Infof("媒体库 %s 已关闭自动刮削，跳过元数据识别", lib.Name)
			updatePhaseProgress("scraping", 1, 1, fmt.Sprintf("媒体库 %s 已跳过元数据刮削", lib.Name))
		}

		// 收尾：自动合并同名剧集（如「女神咖啡厅 第一季」和「女神咖啡厅 第二季」）
		if s.seriesService != nil && (lib.Type == "tvshow" || lib.Type == "mixed") {
			results, err := s.seriesService.AutoMergeDuplicates()
			if err != nil {
				s.logger.Warnf("媒体库 %s 自动合并剧集失败: %v", lib.Name, err)
			} else if len(results) > 0 {
				totalMerged := 0
				for _, r := range results {
					totalMerged += r.MergedCount
				}
				s.logger.Infof("媒体库 %s 自动合并完成: %d 组, 共合并 %d 条重复记录", lib.Name, len(results), totalMerged)
			}
		}

		// 收尾：自动匹配电影系列合集（在刮削完成后执行，确保标题已更新）
		if s.collectionService != nil && lib.Type != "tvshow" && !lib.IsJavLibrary() {
			collCount, err := s.collectionService.AutoMatchCollections()
			if err != nil {
				s.logger.Warnf("媒体库 %s 自动匹配合集失败: %v", lib.Name, err)
			} else if collCount > 0 {
				s.logger.Infof("媒体库 %s 自动创建 %d 个电影系列合集", lib.Name, collCount)
			}

			// 同片多版本折叠：将同一部电影的不同版本标记为 duplicate_of，
			// 让前端列表默认只展示主版本，避免同一部片占据 N 张卡片。
			if marked, err := s.scanner.MarkDuplicates(id); err != nil {
				s.logger.Warnf("媒体库 %s 标记重复版本失败: %v", lib.Name, err)
			} else if marked > 0 {
				s.logger.Infof("媒体库 %s 标记 %d 个同片副本（列表默认隐藏）", lib.Name, marked)
			}
		}

		s.saveScanFailure(id, "")

		// 广播全部完成事件
		if s.wsHub != nil {
			s.wsHub.BroadcastEvent(EventScanPhase, &ScanPhaseData{
				LibraryID:   id,
				LibraryName: lib.Name,
				Phase:       "completed",
				StepCurrent: stepTotal,
				StepTotal:   stepTotal,
				Message:     fmt.Sprintf("媒体库 %s 处理完成", lib.Name),
			})
			s.wsHub.BroadcastEvent(EventScanCompleted, &ScanProgressData{
				LibraryID:   id,
				LibraryName: lib.Name,
				Phase:       "scanning",
				NewFound:    count,
				Message:     fmt.Sprintf("媒体库 %s 处理完成，新增 %d 个媒体", lib.Name, count),
			})
		}
		s.logger.Infof("媒体库 %s 处理完成，共新增 %d 个媒体", lib.Name, count)
		s.scanner.NotifyScanComplete(id)
	}()

	return nil
}

// Delete 删除媒体库
// Delete 删除媒体库（级联清理关联的媒体和剧集合集数据）
func (s *LibraryService) Delete(id string) error {
	if _, busy := s.directoryWrites.LoadOrStore(id, true); busy {
		return ErrDirectoryBusy
	}
	defer s.directoryWrites.Delete(id)

	// 先获取媒体库信息（用于日志和事件通知）
	lib, err := s.repo.FindByID(id)
	if err != nil {
		return err
	}
	libName := lib.Name

	// 取消文件监听（逐个路径）
	if lib != nil && s.fileWatcher != nil {
		for _, p := range lib.AllPaths() {
			s.fileWatcher.UnwatchLibrary(p)
		}
	}

	// 先收集该媒体库下所有 media_id 和 series_id，用于后续删除磁盘上的刮削缓存（图片、缩略图、转码等）
	var mediaIDs []string
	var seriesIDs []string
	mediaList, err := s.mediaRepo.ListByLibraryID(id)
	if err != nil {
		return fmt.Errorf("读取媒体库 %s 的媒体失败: %w", libName, err)
	}
	for _, m := range mediaList {
		mediaIDs = append(mediaIDs, m.ID)
	}
	seriesList, err := s.seriesRepo.ListByLibraryID(id)
	if err != nil {
		return fmt.Errorf("读取媒体库 %s 的剧集失败: %w", libName, err)
	}
	for _, se := range seriesList {
		seriesIDs = append(seriesIDs, se.ID)
	}

	// 推荐结果保存的是完整媒体快照。媒体候选集一旦变化，所有用户的快照都必须失效。
	if s.recommendCacheRepo != nil {
		if _, err := s.recommendCacheRepo.InvalidateAll(); err != nil {
			return fmt.Errorf("清理媒体库 %s 的推荐缓存失败: %w", libName, err)
		}
	}

	// 清理不会由媒体表自动级联的派生数据，避免留下孤立缓存和统计记录。
	if s.mediaProbeRepo != nil {
		if _, err := s.mediaProbeRepo.DeleteByMediaIDs(mediaIDs); err != nil {
			return fmt.Errorf("清理媒体库 %s 的探测缓存失败: %w", libName, err)
		}
	}
	if s.playbackStatsRepo != nil {
		if _, err := s.playbackStatsRepo.DeleteByMediaIDs(mediaIDs); err != nil {
			return fmt.Errorf("清理媒体库 %s 的播放统计失败: %w", libName, err)
		}
	}

	// 级联删除关联数据（先清理收藏和观看历史，再删除媒体和合集）
	if s.favRepo != nil {
		if err := s.favRepo.DeleteByLibraryMediaIDs(id); err != nil {
			return fmt.Errorf("删除媒体库 %s 的收藏数据失败: %w", libName, err)
		}
	}
	if s.historyRepo != nil {
		if err := s.historyRepo.DeleteByLibraryMediaIDs(id); err != nil {
			return fmt.Errorf("删除媒体库 %s 的观看历史数据失败: %w", libName, err)
		}
	}
	// 清理演职人员关联（刮削产生的元数据）
	if s.mediaPersonRepo != nil {
		if err := s.mediaPersonRepo.DeleteByLibraryMediaIDs(id); err != nil {
			return fmt.Errorf("删除媒体库 %s 的演职人员关联(media)失败: %w", libName, err)
		}
		if err := s.mediaPersonRepo.DeleteByLibrarySeriesIDs(id); err != nil {
			return fmt.Errorf("删除媒体库 %s 的演职人员关联(series)失败: %w", libName, err)
		}
	}
	// 清理扫描归类记录（虚拟归类与命名映射）
	if s.scanClassificationRepo != nil {
		if deleted, err := s.scanClassificationRepo.DeleteByLibraryID(id); err != nil {
			return fmt.Errorf("删除媒体库 %s 的扫描归类记录失败: %w", libName, err)
		} else if deleted > 0 {
			s.logger.Debugf("已清理 %d 条扫描归类记录（媒体库 %s）", deleted, libName)
		}
	}
	if err := s.mediaRepo.DeleteByLibraryID(id); err != nil {
		return fmt.Errorf("删除媒体库 %s 的媒体数据失败: %w", libName, err)
	}
	if err := s.seriesRepo.DeleteByLibraryID(id); err != nil {
		return fmt.Errorf("删除媒体库 %s 的剧集合集数据失败: %w", libName, err)
	}

	if s.movieCollectionRepo != nil {
		if _, err := s.movieCollectionRepo.CleanupEmptyCollections(); err != nil {
			return fmt.Errorf("清理媒体库 %s 产生的空电影合集失败: %w", libName, err)
		}
	}

	// 删除媒体库记录本身
	if err := s.repo.Delete(id); err != nil {
		return err
	}

	// 海报、缩略图、转码、预处理等均属于可重建磁盘缓存。
	// 主数据已经删除后立即返回，避免大量 os.Stat / RemoveAll 继续占用 DELETE 请求。
	mediaIDsForCleanup := append([]string(nil), mediaIDs...)
	seriesIDsForCleanup := append([]string(nil), seriesIDs...)
	go s.cleanScrapedCacheFiles(mediaIDsForCleanup, seriesIDsForCleanup, libName)

	s.logger.Infof("媒体库 %s 已删除（关联数据已清理，刮削缓存后台回收中）", libName)

	// 广播媒体库删除事件，通知前端刷新
	if s.wsHub != nil {
		s.wsHub.BroadcastEvent(EventLibraryDeleted, &LibraryChangedData{
			LibraryID:   id,
			LibraryName: libName,
			Action:      "deleted",
			Message:     fmt.Sprintf("媒体库「%s」已删除", libName),
		})
	}

	return nil
}

// Update 更新媒体库信息；当媒体库目录变更时，自动清理旧目录残留媒体、观看历史、收藏、推荐快照与磁盘缓存
func (s *LibraryService) Update(lib *model.Library) error {
	if _, busy := s.directoryWrites.LoadOrStore(lib.ID, true); busy {
		return ErrDirectoryBusy
	}
	defer s.directoryWrites.Delete(lib.ID)

	var oldPaths []string
	if oldLib, err := s.repo.FindByID(lib.ID); err == nil && oldLib != nil {
		oldPaths = oldLib.AllPaths()
	}

	if err := s.repo.Update(lib); err != nil {
		return err
	}

	newPaths := lib.AllPaths()
	pathsChanged := len(oldPaths) != len(newPaths)
	if !pathsChanged {
		for i := range newPaths {
			if filepath.Clean(oldPaths[i]) != filepath.Clean(newPaths[i]) {
				pathsChanged = true
				break
			}
		}
	}

	if pathsChanged {
		// 同步文件监听：取消旧目录监听，重新注册新目录监听
		if s.fileWatcher != nil {
			for _, p := range oldPaths {
				s.fileWatcher.UnwatchLibrary(p)
			}
			if lib.EnableFileWatch {
				s.fileWatcher.WatchLibrary(lib)
			}
		}

		if purged, err := s.PurgeOutOfRootMedia(lib); err != nil {
			s.logger.Warnf("媒体库 %s 目录变更后清理旧数据失败: %v", lib.Name, err)
		} else if purged > 0 {
			s.logger.Infof("媒体库 %s 目录已更换，已清理 %d 条旧目录媒体及关联缓存", lib.Name, purged)
		}

		if s.wsHub != nil {
			s.wsHub.BroadcastEvent(EventLibraryUpdated, &LibraryChangedData{
				LibraryID:   lib.ID,
				LibraryName: lib.Name,
				Action:      "updated",
				Message:     fmt.Sprintf("媒体库「%s」目录已更新并清理旧缓存", lib.Name),
			})
		}
	}

	return nil
}

// PurgeOutOfRootMedia 清理指定媒体库中所有文件路径已不在当前根目录（及 AI 整理输出目录）下的旧媒体与剧集记录，
// 并级联清理对应的观看历史、收藏、演职员关联、推荐快照、JAV 作品关联与磁盘图片缓存（绝不触碰任何源视频文件）。
func (s *LibraryService) PurgeOutOfRootMedia(lib *model.Library) (int, error) {
	if lib == nil || s.mediaRepo == nil {
		return 0, nil
	}
	mediaList, err := s.mediaRepo.ListByLibraryID(lib.ID)
	if err != nil {
		return 0, err
	}

	var staleMediaIDs []string
	for _, m := range mediaList {
		if !isPathWithinLibraryRoots(lib, m.FilePath) {
			staleMediaIDs = append(staleMediaIDs, m.ID)
		}
	}

	var staleSeriesIDs []string
	if s.seriesRepo != nil {
		if seriesList, sErr := s.seriesRepo.ListByLibraryID(lib.ID); sErr == nil {
			for _, se := range seriesList {
				if se.FolderPath != "" && !isPathWithinLibraryRoots(lib, se.FolderPath) {
					staleSeriesIDs = append(staleSeriesIDs, se.ID)
				}
			}
		}
	}

	if len(staleMediaIDs) == 0 && len(staleSeriesIDs) == 0 {
		return 0, nil
	}

	// 1. 推荐快照全量失效（防止首页"今天可以看"继续展示旧目录影片）
	if s.recommendCacheRepo != nil {
		if _, err := s.recommendCacheRepo.InvalidateAll(); err != nil {
			s.logger.Warnf("清理推荐缓存失败: %v", err)
		}
	}

	// 2. 批量清理探测缓存与播放统计
	if len(staleMediaIDs) > 0 {
		if s.mediaProbeRepo != nil {
			_, _ = s.mediaProbeRepo.DeleteByMediaIDs(staleMediaIDs)
		}
		if s.playbackStatsRepo != nil {
			_, _ = s.playbackStatsRepo.DeleteByMediaIDs(staleMediaIDs)
		}
	}

	// 3. 逐条清理关联的观看历史、收藏、演职员、扫描归类与媒体记录本身
	for _, mid := range staleMediaIDs {
		if s.favRepo != nil {
			_ = s.favRepo.DeleteByMediaID(mid)
		}
		if s.historyRepo != nil {
			_ = s.historyRepo.DeleteByMediaID(mid)
		}
		if s.mediaPersonRepo != nil {
			_ = s.mediaPersonRepo.DeleteByMediaID(mid)
		}
		if s.scanClassificationRepo != nil {
			_ = s.scanClassificationRepo.DeleteByMediaID(mid)
		}
		_ = s.mediaRepo.DeleteByID(mid)
	}

	// 4. 清理 JAV 作品关联及变成空壳的作品记录
	if len(staleMediaIDs) > 0 && s.javQueue != nil && s.javQueue.db != nil {
		_ = s.javQueue.db.Where("media_id IN ?", staleMediaIDs).Delete(&model.JavWorkFile{}).Error
		_ = s.javQueue.db.Where("library_id = ? AND NOT EXISTS (SELECT 1 FROM jav_work_files wf WHERE wf.work_id = jav_works.id)", lib.ID).
			Delete(&model.JavWork{}).Error
	}

	// 5. 清理已越界的剧集合集及其演职员关联
	for _, sid := range staleSeriesIDs {
		if s.mediaPersonRepo != nil {
			_ = s.mediaPersonRepo.DeleteBySeriesID(sid)
		}
		if s.seriesRepo != nil {
			_ = s.seriesRepo.Delete(sid)
		}
	}

	// 6. 清理因此变空的电影合集
	if s.movieCollectionRepo != nil {
		_, _ = s.movieCollectionRepo.CleanupEmptyCollections()
	}

	// 7. 后台清理旧媒体的磁盘海报/背景图/缩略图/转码缓存
	mediaIDsCopy := append([]string(nil), staleMediaIDs...)
	seriesIDsCopy := append([]string(nil), staleSeriesIDs...)
	go s.cleanScrapedCacheFiles(mediaIDsCopy, seriesIDsCopy, lib.Name)

	return len(staleMediaIDs), nil
}

// DeleteMedia 删除单个媒体记录（仅从数据库移除，不删除文件）
// 同时级联清理关联的收藏和观看历史记录
func (s *LibraryService) DeleteMedia(mediaID string) error {
	media, err := s.mediaRepo.FindByID(mediaID)
	if err != nil {
		return fmt.Errorf("影片不存在")
	}
	s.logger.Infof("删除影片: %s (%s)", media.Title, mediaID)

	// 级联清理关联的收藏和观看历史
	if s.favRepo != nil {
		if err := s.favRepo.DeleteByMediaID(mediaID); err != nil {
			s.logger.Errorf("删除影片 %s 的收藏数据失败: %v", media.Title, err)
		}
	}
	if s.historyRepo != nil {
		if err := s.historyRepo.DeleteByMediaID(mediaID); err != nil {
			s.logger.Errorf("删除影片 %s 的观看历史数据失败: %v", media.Title, err)
		}
	}

	return s.mediaRepo.DeleteByID(mediaID)
}

// UpdateMedia 更新媒体信息
func (s *LibraryService) UpdateMedia(media *model.Media) error {
	return s.mediaRepo.Update(media)
}

// GetMediaByID 获取单个媒体（用于管理操作）
func (s *LibraryService) GetMediaByID(id string) (*model.Media, error) {
	return s.mediaRepo.FindByID(id)
}

// DeleteSeries 删除剧集合集记录（仅从数据库移除，不删除文件）
func (s *LibraryService) DeleteSeries(seriesID string) error {
	series, err := s.seriesRepo.FindByID(seriesID)
	if err != nil {
		return fmt.Errorf("剧集合集不存在")
	}
	s.logger.Infof("删除剧集合集: %s (%s)", series.Title, seriesID)
	return s.seriesRepo.Delete(seriesID)
}

// UpdateSeries 更新剧集合集信息
func (s *LibraryService) UpdateSeries(series *model.Series) error {
	return s.seriesRepo.Update(series)
}

// GetSeriesByID 获取剧集合集信息
func (s *LibraryService) GetSeriesByID(id string) (*model.Series, error) {
	return s.seriesRepo.FindByID(id)
}

// FindByID 查找媒体库
func (s *LibraryService) FindByID(id string) (*model.Library, error) {
	return s.repo.FindByID(id)
}

func (s *LibraryService) cleanLibraryIndexData(libraryID string) error {
	// 关联表必须在 media/series 删除前清理，因为多数清理语句依赖子查询 media.library_id / series.library_id。
	if s.scanClassificationRepo != nil {
		if _, err := s.scanClassificationRepo.DeleteByLibraryID(libraryID); err != nil {
			return fmt.Errorf("清理分类记录失败: %w", err)
		}
	}
	if s.mediaPersonRepo != nil {
		if err := s.mediaPersonRepo.DeleteByLibraryMediaIDs(libraryID); err != nil {
			return fmt.Errorf("清理媒体演职员关联失败: %w", err)
		}
		if err := s.mediaPersonRepo.DeleteByLibrarySeriesIDs(libraryID); err != nil {
			return fmt.Errorf("清理剧集演职员关联失败: %w", err)
		}
	}
	if s.favRepo != nil {
		if err := s.favRepo.DeleteByLibraryMediaIDs(libraryID); err != nil {
			return fmt.Errorf("清理收藏记录失败: %w", err)
		}
	}
	if s.historyRepo != nil {
		if err := s.historyRepo.DeleteByLibraryMediaIDs(libraryID); err != nil {
			return fmt.Errorf("清理观看历史失败: %w", err)
		}
	}
	if err := s.mediaRepo.DeleteByLibraryID(libraryID); err != nil {
		return fmt.Errorf("清理媒体记录失败: %w", err)
	}
	if err := s.seriesRepo.DeleteByLibraryID(libraryID); err != nil {
		return fmt.Errorf("清理剧集合集记录失败: %w", err)
	}
	return nil
}

func (s *LibraryService) cleanOrganizeOutputDir(lib *model.Library) {
	if lib == nil {
		return
	}
	outputDir := strings.TrimSpace(lib.OrganizeOutputDir)
	if outputDir == "" {
		return
	}
	for _, p := range lib.AllPaths() {
		if pathEqual(outputDir, p) {
			s.logger.Warnf("跳过清理硬链接输出目录：输出目录与媒体源目录相同 path=%s", outputDir)
			return
		}
	}
	for _, sub := range []string{"Movies", "TV Shows", "_unsorted"} {
		p := filepath.Join(outputDir, sub)
		if err := os.RemoveAll(p); err != nil {
			s.logger.Warnf("清理硬链接输出子目录失败: %s err=%v", p, err)
		}
	}
	s.logger.Infof("硬链接输出目录已清理: %s", outputDir)
}

// syncSeriesTitlesFromEpisodes 用 AI 整理后的单集标题回填剧集合集标题。
// 扫描器建 Series 时经常拿到发布组目录名；若不回填，TMDb 剧集刮削会用 DBD-Raws 这类脏标题搜索。
func (s *LibraryService) syncSeriesTitlesFromEpisodes(libraryID string) {
	seriesList, err := s.seriesRepo.ListByLibraryID(libraryID)
	if err != nil || len(seriesList) == 0 {
		return
	}
	for i := range seriesList {
		ser := &seriesList[i]
		if isTrustedMediaTitle(ser.Title, nil) {
			continue
		}
		episodes, err := s.mediaRepo.ListBySeriesID(ser.ID)
		if err != nil || len(episodes) == 0 {
			continue
		}
		counts := map[string]int{}
		years := map[string]int{}
		for _, ep := range episodes {
			title := strings.TrimSpace(NormalizeSeriesTitle(ep.Title))
			if title == "" || !isTrustedMediaTitle(title, &ep) {
				continue
			}
			counts[title]++
			if ep.Year > 0 && years[title] == 0 {
				years[title] = ep.Year
			}
		}
		bestTitle := ""
		bestCount := 0
		for title, count := range counts {
			if count > bestCount {
				bestTitle = title
				bestCount = count
			}
		}
		if bestTitle == "" {
			continue
		}
		if strings.TrimSpace(ser.OrigTitle) == "" {
			ser.OrigTitle = ser.Title
		}
		ser.Title = bestTitle
		if y := years[bestTitle]; y > 0 && ser.Year == 0 {
			ser.Year = y
		}
		if err := s.seriesRepo.Update(ser); err != nil {
			s.logger.Warnf("同步剧集合集标题失败 series_id=%s title=%q err=%v", ser.ID, bestTitle, err)
		} else {
			s.logger.Infof("剧集合集标题已同步: %s -> %s", ser.OrigTitle, ser.Title)
		}
	}
}

// Reindex 重建媒体库索引（删除旧媒体记录后重新扫描）
func (s *LibraryService) Reindex(id string) error {
	lib, err := s.repo.FindByID(id)
	if err != nil {
		return ErrLibraryNotFound
	}

	// 防止重复操作
	if task, scanning := s.scanning.LoadOrStore(id, true); scanning {
		if _, ok := task.(*directoryJob); ok {
			return ErrDirectoryBusy
		}
		return ErrScanInProgress
	}

	s.beginScan(lib)
	go func() {
		defer s.scanning.Delete(id)
		defer s.clearScanPhaseState(id)

		if !s.checkScanFolders(lib) {
			return
		}

		// 先清理已不在当前媒体库目录下的历史残留媒体与关联缓存（如更换媒体库目录后的旧片记录）
		if purged, purgeErr := s.PurgeOutOfRootMedia(lib); purgeErr != nil {
			s.logger.Warnf("媒体库 %s 清理越界旧媒体失败: %v", lib.Name, purgeErr)
		} else if purged > 0 {
			s.logger.Infof("媒体库 %s 扫描前已清理 %d 条旧目录残留媒体记录及关联缓存", lib.Name, purged)
		}

		// 用户可感知的主阶段固定为：1. 入库进度 → 2. AI 整理进度 → 3. 元数据刮削进度。
		// 重建索引的清理、合并、匹配等属于收尾任务，不单独占主进度阶段。
		stepTotal := 3
		needAIOrganize := !lib.IsJavLibrary() && s.scanPostProcess != nil && lib.AutoOrganizeMode != model.AutoOrganizeOff
		stepCurrent := 0

		broadcastPhase := func(phase, message string) {
			stepCurrent++
			data := &ScanPhaseData{
				LibraryID:   id,
				LibraryName: lib.Name,
				Phase:       phase,
				StepCurrent: stepCurrent,
				StepTotal:   stepTotal,
				Message:     message,
			}
			s.setScanPhaseState(data)
			if s.wsHub != nil {
				s.wsHub.BroadcastEvent(EventScanPhase, data)
			}
		}
		updatePhaseProgress := func(phase string, current, total int, message string) {
			data := &ScanPhaseData{
				LibraryID:   id,
				LibraryName: lib.Name,
				Phase:       phase,
				StepCurrent: stepCurrent,
				StepTotal:   stepTotal,
				Current:     current,
				Total:       total,
				Message:     message,
			}
			s.setScanPhaseState(data)
			if s.wsHub != nil {
				s.wsHub.BroadcastEvent(EventScanPhase, data)
			}
		}

		// 清理旧索引属于重建索引准备工作，不单独占主进度阶段。
		if err := s.cleanLibraryIndexData(id); err != nil {
			s.logger.Errorf("清除媒体库旧索引数据失败: %s, 错误: %v", lib.Name, err)
			s.reportScanFailure(lib, "无法清理旧索引。请重试或查看系统日志。")
			return
		}
		s.logger.Infof("已清除媒体库 %s 的旧索引数据（含媒体、合集、分类、演职员、收藏和播放历史关联）", lib.Name)

		// 第一步：重新扫描文件。scan_completed / onScanComplete 由完整重建流程结束时统一发送，避免前端提前刷新。
		broadcastPhase("scanning", fmt.Sprintf("正在扫描媒体文件: %s", lib.Name))
		count, err := s.scanner.ScanLibraryWithOptions(lib, ScanLibraryOptions{SuppressCompletedEvent: true, SuppressCompletionCallback: true, SuppressFailedEvent: true})
		if err != nil {
			s.logger.Errorf("重建索引扫描失败: %s, 错误: %v", lib.Name, err)
			s.reportScanFailure(lib, "重新读取影片时出错。请检查文件夹后重试。")
			return
		}

		if err := s.repo.MarkScanned(id); err != nil {
			s.logger.Warnf("记录扫描时间失败: %v", err)
		}

		s.logger.Infof("媒体库 %s 文件扫描完成，共 %d 个媒体，继续执行重建后处理", lib.Name, count)
		updatePhaseProgress("scanning", count, count, fmt.Sprintf("入库完成: 共 %d 个媒体", count))

		// 第二步：AI 自动整理。必须在刮削前同步标题/路径/硬链接。
		if needAIOrganize {
			s.cleanOrganizeOutputDir(lib)
		}
		broadcastPhase("ai_organizing", fmt.Sprintf("正在 AI 整理: %s", lib.Name))
		if needAIOrganize {
			okCount, totalAI, err := s.scanPostProcess.ProcessUnprocessedLibraryWithProgress(id, func(current, total, okCount int) {
				updatePhaseProgress("ai_organizing", current, total, fmt.Sprintf("AI 整理进度: [%d/%d] 成功 %d", current, total, okCount))
			})
			if err != nil {
				s.logger.Warnf("媒体库 %s 重建索引 AI 自动整理失败: %v", lib.Name, err)
			} else if totalAI == 0 {
				updatePhaseProgress("ai_organizing", 1, 1, fmt.Sprintf("媒体库 %s 无待 AI 整理媒体，已跳过", lib.Name))
				s.logger.Infof("媒体库 %s 重建索引无待 AI 整理媒体", lib.Name)
			} else {
				s.logger.Infof("媒体库 %s 重建索引 AI 自动整理完成: 成功 %d / 待整理 %d", lib.Name, okCount, totalAI)
				s.syncSeriesTitlesFromEpisodes(id)
			}
		} else {
			updatePhaseProgress("ai_organizing", 1, 1, fmt.Sprintf("媒体库 %s 已跳过 AI 整理", lib.Name))
		}

		// 第三步：自动刮削元数据（按库模式严格分流）
		if lib.IsJavLibrary() {
			if s.javQueue != nil {
				updatePhaseProgress("scraping", 1, 1, fmt.Sprintf("媒体库 %s 重建索引完成，后台按番号补全中", lib.Name))
				if _, qErr := s.javQueue.EnqueueLibraryScan(id, "reindex"); qErr != nil {
					s.logger.Warnf("番号库 %s 重建索引后台补全入队失败: %v", lib.Name, qErr)
				}
			}
		} else if lib.AutoScrapeMetadata {
			broadcastPhase("scraping", fmt.Sprintf("正在刮削元数据: %s", lib.Name))
			if lib.Type == "tvshow" || lib.Type == "mixed" {
				seriesSuccess, seriesFailed := s.metadata.ScrapeAllSeries(id)
				if seriesSuccess > 0 || seriesFailed > 0 {
					s.logger.Infof("媒体库 %s 重建索引刮削(剧集): 成功 %d, 失败 %d", lib.Name, seriesSuccess, seriesFailed)
				}
			}
			if lib.Type != "tvshow" {
				mediaList, err := s.mediaRepo.ListByLibraryID(id)
				if err == nil && len(mediaList) > 0 {
					if lib.Type == "mixed" {
						var movieList []model.Media
						for _, m := range mediaList {
							if m.MediaType == "movie" {
								movieList = append(movieList, m)
							}
						}
						mediaList = movieList
					}
					if len(mediaList) > 0 {
						success, failed := s.metadata.ScrapeLibrary(id, mediaList)
						if success > 0 || failed > 0 {
							s.logger.Infof("媒体库 %s 重建索引刮削(电影): 成功 %d, 失败 %d", lib.Name, success, failed)
						}
					}
				}
			}
		} else {
			s.logger.Infof("媒体库 %s 已关闭自动刮削，跳过元数据识别", lib.Name)
			updatePhaseProgress("scraping", 1, 1, fmt.Sprintf("媒体库 %s 已跳过元数据刮削", lib.Name))
		}

		// 重建索引后自动合并同名剧集
		if s.seriesService != nil && (lib.Type == "tvshow" || lib.Type == "mixed") {
			results, err := s.seriesService.AutoMergeDuplicates()
			if err != nil {
				s.logger.Warnf("媒体库 %s 重建索引后自动合并失败: %v", lib.Name, err)
			} else if len(results) > 0 {
				totalMerged := 0
				for _, r := range results {
					totalMerged += r.MergedCount
				}
				s.logger.Infof("媒体库 %s 重建索引后自动合并: %d 组, 共合并 %d 条", lib.Name, len(results), totalMerged)
			}
		}

		// 重建索引后自动匹配电影系列合集
		if s.collectionService != nil && lib.Type != "tvshow" && !lib.IsJavLibrary() {
			collCount, err := s.collectionService.AutoMatchCollections()
			if err != nil {
				s.logger.Warnf("媒体库 %s 重建索引后自动匹配合集失败: %v", lib.Name, err)
			} else if collCount > 0 {
				s.logger.Infof("媒体库 %s 重建索引后自动创建 %d 个电影系列合集", lib.Name, collCount)
			}

			// 同片多版本折叠：同 Scan 流程一致
			if marked, err := s.scanner.MarkDuplicates(id); err != nil {
				s.logger.Warnf("媒体库 %s 重建索引后标记重复版本失败: %v", lib.Name, err)
			} else if marked > 0 {
				s.logger.Infof("媒体库 %s 重建索引后标记 %d 个同片副本（列表默认隐藏）", lib.Name, marked)
			}
		}

		s.saveScanFailure(id, "")

		// 广播全部完成事件
		if s.wsHub != nil {
			s.wsHub.BroadcastEvent(EventScanPhase, &ScanPhaseData{
				LibraryID:   id,
				LibraryName: lib.Name,
				Phase:       "completed",
				StepCurrent: stepTotal,
				StepTotal:   stepTotal,
				Message:     fmt.Sprintf("媒体库 %s 重建索引完成", lib.Name),
			})
			s.wsHub.BroadcastEvent(EventScanCompleted, &ScanProgressData{
				LibraryID:   id,
				LibraryName: lib.Name,
				Phase:       "scanning",
				NewFound:    count,
				Message:     fmt.Sprintf("媒体库 %s 重建索引完成，共 %d 个媒体", lib.Name, count),
			})
		}
		s.logger.Infof("媒体库 %s 重建索引完成，共 %d 个媒体", lib.Name, count)
		s.scanner.NotifyScanComplete(id)
	}()

	return nil
}

// ==================== 重复媒体检测 ====================

// DetectDuplicates 检测媒体库中的重复媒体
func (s *LibraryService) DetectDuplicates(libraryID string) ([]DuplicateGroup, error) {
	return s.scanner.DetectDuplicates(libraryID)
}

// MarkDuplicates 标记重复媒体
func (s *LibraryService) MarkDuplicates(libraryID string) (int, error) {
	return s.scanner.MarkDuplicates(libraryID)
}

// cleanScrapedCacheFiles 清理指定媒体/合集在磁盘上的刮削缓存文件
// 包括：海报/背景图、缩略图、转码分片、预处理产物
func (s *LibraryService) cleanScrapedCacheFiles(mediaIDs, seriesIDs []string, libName string) {
	if s.cfg == nil || s.cfg.Cache.CacheDir == "" {
		return
	}
	cacheDir := s.cfg.Cache.CacheDir

	removeDir := func(p string) {
		if p == "" {
			return
		}
		if _, err := os.Stat(p); err != nil {
			return
		}
		if err := os.RemoveAll(p); err != nil {
			s.logger.Debugf("清理刮削缓存目录失败 %s: %v", p, err)
		}
	}

	// 媒体级缓存：images/{media_id}、thumbnails/{media_id}、transcode/{media_id}、preprocess/{media_id}、covers/{media_id}
	for _, mid := range mediaIDs {
		if mid == "" {
			continue
		}
		removeDir(filepath.Join(cacheDir, "images", mid))
		removeDir(filepath.Join(cacheDir, "thumbnails", mid))
		removeDir(filepath.Join(cacheDir, "transcode", mid))
		removeDir(filepath.Join(cacheDir, "preprocess", mid))
		removeDir(filepath.Join(cacheDir, "covers", mid))
	}

	// 合集级缓存：images/series/{series_id}
	for _, sid := range seriesIDs {
		if sid == "" {
			continue
		}
		removeDir(filepath.Join(cacheDir, "images", "series", sid))
	}

	if len(mediaIDs) > 0 || len(seriesIDs) > 0 {
		s.logger.Infof("媒体库 %s 刮削缓存已清理（media: %d, series: %d）", libName, len(mediaIDs), len(seriesIDs))
	}
}
