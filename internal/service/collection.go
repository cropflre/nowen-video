package service

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/nowen-video/nowen-video/internal/matcher"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"go.uber.org/zap"
)

// CollectionService 电影系列合集服务
type CollectionService struct {
	collRepo  *repository.MovieCollectionRepo
	mediaRepo *repository.MediaRepo
	logger    *zap.SugaredLogger
	nfo       *NFOService // 可选：回填旧库 NFO 系列线索
}

// NewCollectionService 创建合集服务
func NewCollectionService(
	collRepo *repository.MovieCollectionRepo,
	mediaRepo *repository.MediaRepo,
	logger *zap.SugaredLogger,
) *CollectionService {
	return &CollectionService{
		collRepo:  collRepo,
		mediaRepo: mediaRepo,
		logger:    logger,
	}
}

// ForLibrary returns a request-local collection reader scoped to one library.
func (s *CollectionService) ForLibrary(libraryID string) *CollectionService {
	if libraryID == "" {
		return s
	}
	scoped := NewCollectionService(s.collRepo.ForLibrary(libraryID), s.mediaRepo, s.logger)
	scoped.nfo = s.nfo
	return scoped
}

// CollectionWithMedia 合集及其包含的电影
type CollectionWithMedia struct {
	Collection *model.MovieCollection `json:"collection"`
	Media      []CollectionMediaItem  `json:"media"`
}

// CollectionMediaItem 合集中的电影项
type CollectionMediaItem struct {
	ID           string  `json:"id"`
	Title        string  `json:"title"`
	OrigTitle    string  `json:"orig_title"`
	Year         int     `json:"year"`
	Premiered    string  `json:"premiered"`
	Rating       float64 `json:"rating"`
	PosterPath   string  `json:"poster_path"`
	Runtime      int     `json:"runtime"`
	Overview     string  `json:"overview"`
	Genres       string  `json:"genres"`
	IsCurrent    bool    `json:"is_current"`    // 是否为当前正在查看的电影
	TMDbID       int     `json:"tmdb_id"`       // TMDB ID（用于前端折叠同片多版本）
	VersionGroup string  `json:"version_group"` // 同一部电影的不同版本共享此 ID
	VersionTag   string  `json:"version_tag"`   // 版本标识（"4K"/"Director's Cut" 等）
	FileSize     int64   `json:"file_size"`     // 文件大小（字节），用于版本选择
	Resolution   string  `json:"resolution"`    // 分辨率（"1080p"/"2160p" 等）
	VideoCodec   string  `json:"video_codec"`   // 视频编码
}

// GetCollectionByMediaID 根据媒体 ID 获取其所属的合集信息
func (s *CollectionService) GetCollectionByMediaID(mediaID string) (*CollectionWithMedia, error) {
	coll, err := s.collRepo.FindCollectionByMediaID(mediaID)
	if err != nil {
		return nil, err
	}

	result := &CollectionWithMedia{
		Collection: coll,
		Media:      make([]CollectionMediaItem, 0, len(coll.Media)),
	}

	for _, m := range coll.Media {
		result.Media = append(result.Media, CollectionMediaItem{
			ID:           m.ID,
			Title:        m.Title,
			OrigTitle:    m.OrigTitle,
			Year:         m.Year,
			Premiered:    m.Premiered,
			Rating:       m.Rating,
			PosterPath:   m.PosterPath,
			Runtime:      m.Runtime,
			Overview:     m.Overview,
			Genres:       m.Genres,
			IsCurrent:    m.ID == mediaID,
			TMDbID:       m.TMDbID,
			VersionGroup: m.VersionGroup,
			VersionTag:   m.VersionTag,
			FileSize:     m.FileSize,
			Resolution:   m.Resolution,
			VideoCodec:   m.VideoCodec,
		})
	}

	// 清空 Preload 填充的 Media 字段，避免 JSON 序列化时 collection 内部重复包含 media 数组
	coll.NameZh = localizedCollectionName(*coll, coll.Media)
	coll.Media = nil

	return result, nil
}

// GetCollectionDetail 获取合集详情
func (s *CollectionService) GetCollectionDetail(collectionID string) (*CollectionWithMedia, error) {
	coll, err := s.collRepo.FindByIDWithMedia(collectionID)
	if err != nil {
		return nil, err
	}

	result := &CollectionWithMedia{
		Collection: coll,
		Media:      make([]CollectionMediaItem, 0, len(coll.Media)),
	}

	for _, m := range coll.Media {
		result.Media = append(result.Media, CollectionMediaItem{
			ID:           m.ID,
			Title:        m.Title,
			OrigTitle:    m.OrigTitle,
			Year:         m.Year,
			Premiered:    m.Premiered,
			Rating:       m.Rating,
			PosterPath:   m.PosterPath,
			Runtime:      m.Runtime,
			Overview:     m.Overview,
			Genres:       m.Genres,
			TMDbID:       m.TMDbID,
			VersionGroup: m.VersionGroup,
			VersionTag:   m.VersionTag,
			FileSize:     m.FileSize,
			Resolution:   m.Resolution,
			VideoCodec:   m.VideoCodec,
		})
	}

	// 清空 Preload 填充的 Media 字段，避免 JSON 序列化时 collection 内部重复包含 media 数组
	coll.NameZh = localizedCollectionName(*coll, coll.Media)
	coll.Media = nil

	return result, nil
}

// ListCollections 分页获取合集列表
// 同时确保每个合集都有封面海报（使用第一部电影的海报）
func (s *CollectionService) ListCollections(page, size int) ([]model.MovieCollection, int64, error) {
	return s.ListCollectionsWithOptions(page, size, "created_desc", "", "")
}

// ListCollectionsWithOptions 支持排序和来源筛选的分页查询
func (s *CollectionService) ListCollectionsWithOptions(page, size int, sort, autoFilter, libraryID string) ([]model.MovieCollection, int64, error) {
	repo := s.collRepo.ForLibrary(libraryID)
	colls, total, err := repo.ListWithOptions(page, size, sort, autoFilter, "")
	if err != nil {
		return nil, 0, err
	}
	s.localizeCollectionPage(repo, colls)
	if libraryID != "" {
		return colls, total, err
	}

	// 为没有海报的合集自动设置第一部电影的海报
	for i := range colls {
		if colls[i].PosterPath == "" {
			s.ensureCollectionPoster(&colls[i])
		}
	}

	return colls, total, nil
}

// ListLibraryCollections returns one card per visible (library, collection) pair.
func (s *CollectionService) ListLibraryCollections(page, size int, libraryID, keyword string, decade, minCount int, sortKey, locale string) ([]repository.LibraryCollection, int64, error) {
	repo := s.collRepo.ForLibrary(libraryID)
	keyword = strings.ToLower(strings.TrimSpace(keyword))
	queryPage := page
	sortByTitle := sortKey == "title_asc" || sortKey == "title_desc"
	if keyword != "" || sortByTitle {
		queryPage = 0 // Resolve display aliases before slicing search or title-sorted results.
	}
	rows, total, err := repo.ListLibraryCollections(queryPage, size, decade, minCount, sortKey)
	if err != nil || len(rows) == 0 {
		return rows, total, err
	}
	type key struct{ libraryID, collectionID string }
	pairs := make(map[key][]model.Media, len(rows))
	ids := make([]string, 0, len(rows))
	seen := make(map[string]bool)
	for _, row := range rows {
		if !collectionNeedsChineseName(row.MovieCollection) {
			continue
		}
		pairs[key{row.LibraryID, row.ID}] = nil
		if !seen[row.ID] {
			seen[row.ID] = true
			ids = append(ids, row.ID)
		}
	}
	// Keep each batch below SQLite's parameter limit even in a large library.
	for start := 0; start < len(ids); start += 400 {
		members, err := repo.ListLibraryTitleMetadata(ids[start:min(start+400, len(ids))])
		if err != nil {
			return nil, 0, err
		}
		for _, m := range members {
			k := key{m.LibraryID, m.CollectionID}
			if _, wanted := pairs[k]; wanted {
				pairs[k] = append(pairs[k], m)
			}
		}
	}
	for i := range rows {
		row := &rows[i]
		row.NameZh = localizedCollectionName(row.MovieCollection, pairs[key{row.LibraryID, row.ID}])
	}
	if keyword == "" && !sortByTitle {
		return rows, total, nil
	}
	matches := rows[:0]
	for _, row := range rows {
		if strings.Contains(strings.ToLower(row.Name), keyword) || strings.Contains(strings.ToLower(row.NameZh), keyword) {
			matches = append(matches, row)
		}
	}
	if sortByTitle {
		displayName := func(row repository.LibraryCollection) string {
			if strings.HasPrefix(locale, "zh") && row.NameZh != "" {
				return row.NameZh
			}
			return row.Name
		}
		sort.SliceStable(matches, func(i, j int) bool {
			diff := strings.Compare(strings.ToLower(displayName(matches[i])), strings.ToLower(displayName(matches[j])))
			if sortKey == "title_desc" {
				return diff > 0
			}
			return diff < 0
		})
	}
	start := min((page-1)*size, len(matches))
	return matches[start:min(start+size, len(matches))], int64(len(matches)), nil
}

// GetCollectionPosterPath 获取合集封面海报的文件路径
// 策略：
// 1. 优先使用合集自身的 PosterPath
// 2. 如果为空，使用合集中第一部电影（按年份排序）的海报
func (s *CollectionService) GetCollectionPosterPath(collectionID string) (string, error) {
	coll, err := s.collRepo.FindByID(collectionID)
	if err != nil {
		return "", err
	}

	// 1. 尝试合集自身的海报路径
	if coll.PosterPath != "" {
		return coll.PosterPath, nil
	}

	// 2. 获取合集中第一部电影的海报
	media, err := s.collRepo.GetMediaByCollectionID(collectionID)
	if err != nil || len(media) == 0 {
		return "", nil
	}

	// 使用第一部电影的海报路径，并同步更新到合集记录中
	firstMedia := media[0]
	if firstMedia.PosterPath != "" {
		// 只在内存里使用：这里读到的是当前用户可见成员，绝不能写回全局合集行
		return firstMedia.PosterPath, nil
	}

	// 返回第一部电影的 ID，让 handler 层通过 StreamService 获取海报
	return "", nil
}

// GetFirstMediaID 获取合集中第一部电影的 ID（用于海报回退）
func (s *CollectionService) GetFirstMediaID(collectionID string) (string, error) {
	media, err := s.collRepo.GetMediaByCollectionID(collectionID)
	if err != nil || len(media) == 0 {
		return "", err
	}
	return media[0].ID, nil
}

// ensureCollectionPoster 确保合集有封面海报
func (s *CollectionService) ensureCollectionPoster(coll *model.MovieCollection) {
	media, err := s.collRepo.GetMediaByCollectionID(coll.ID)
	if err != nil || len(media) == 0 {
		return
	}

	// 使用第一部电影的海报
	for _, m := range media {
		if m.PosterPath != "" {
			coll.PosterPath = m.PosterPath // 仅内存展示，不写回（避免把某个用户的可见视图存成全局摘要）
			return
		}
	}
}

// AutoMatchCollections 扫描/重刮削/旧「重建合集」接口共用入口。
//
// 不再按片名猜测写入合集（弱匹配改为第二版的「待确认合集」）；
// 只合并旧版同名重复合集（仅限旧版来源），然后按元数据证据（TMDb 合集 ID、NFO）归组。
// 返回本次新建的元数据系列数量。
func (s *CollectionService) AutoMatchCollections() (int, error) {
	res, err := s.AutoMatchCollectionsDetailed()
	if err != nil {
		return 0, err
	}
	return res.Created, nil
}

// AutoMatchCollectionsDetailed 同 AutoMatchCollections，并返回待处理（冲突/旧版不一致）明细。
func (s *CollectionService) AutoMatchCollectionsDetailed() (*SeriesSyncResult, error) {
	merged, err := s.MergeDuplicateCollections()
	if err != nil {
		s.logger.Warnf("合并同名合集时出错（继续执行）: %v", err)
	} else if merged > 0 {
		s.logger.Infof("已合并 %d 组旧版同名重复合集", merged)
	}

	res, err := s.SyncMetadataCollections()
	if err != nil {
		return nil, err
	}

	if cleaned, cleanErr := s.CleanupEmptyCollections(); cleanErr != nil {
		s.logger.Warnf("清理空壳合集时出错: %v", cleanErr)
	} else if cleaned > 0 {
		s.logger.Infof("已清理 %d 个空壳合集", cleaned)
	}
	return res, nil
}

// MergeDuplicateCollections 合并所有同名重复合集
// 对于每组同名合集，保留最早创建的那个，将其他合集的电影迁移过来，然后删除重复的空壳
// 返回合并的组数
func (s *CollectionService) MergeDuplicateCollections() (int, error) {
	duplicateNames, err := s.collRepo.FindDuplicateNames()
	if err != nil {
		return 0, err
	}

	mergedGroups := 0
	for _, name := range duplicateNames {
		colls, err := s.collRepo.FindAllByName(name)
		if err != nil || len(colls) < 2 {
			continue
		}

		// 保留第一个（最早创建的）作为目标合集
		target := colls[0]
		sourceIDs := make([]string, 0, len(colls)-1)
		for _, c := range colls[1:] {
			sourceIDs = append(sourceIDs, c.ID)
		}

		// 如果目标合集没有海报，尝试从源合集中获取
		if target.PosterPath == "" {
			for _, c := range colls[1:] {
				if c.PosterPath != "" {
					target.PosterPath = c.PosterPath
					s.collRepo.Update(&target)
					break
				}
			}
		}

		// 合并：将源合集的电影迁移到目标合集，然后删除源合集
		if err := s.collRepo.MergeCollections(target.ID, sourceIDs); err != nil {
			s.logger.Warnf("合并同名合集 '%s' 失败: %v", name, err)
			continue
		}

		s.logger.Infof("已合并同名合集 '%s'：%d 个重复合集合并到 %s", name, len(sourceIDs), target.ID)
		mergedGroups++
	}

	return mergedGroups, nil
}

// CleanupEmptyCollections 清理所有无关联电影的空壳合集
// 返回被清理的合集数量
func (s *CollectionService) CleanupEmptyCollections() (int64, error) {
	cleaned, err := s.collRepo.CleanupEmptyCollections()
	if err != nil {
		return 0, err
	}
	if cleaned > 0 {
		s.logger.Infof("已清理 %d 个空壳合集", cleaned)
	}
	return cleaned, nil
}

// AddMediaToCollection 手动将电影添加到合集
func (s *CollectionService) AddMediaToCollection(collectionID, mediaID string) error {
	// 验证合集存在
	if _, err := s.collRepo.FindRawByID(collectionID); err != nil {
		return err
	}

	// 更新电影的合集关联（用户手动归组，后台不得覆盖）
	if err := s.mediaRepo.UpdateFields(mediaID, map[string]interface{}{
		"collection_id":     collectionID,
		"collection_origin": model.CollectionOriginManual,
	}); err != nil {
		return err
	}
	if coll, err := s.collRepo.FindRawByID(collectionID); err == nil && coll.SeriesKey != "" {
		_ = s.collRepo.RemoveExclusion(mediaID, coll.SeriesKey) // 用户明确加入，撤销旧的排除
	}

	// 更新合集计数
	return s.collRepo.UpdateMediaCount(collectionID)
}

// RemoveMediaFromCollection 从合集中移除电影
func (s *CollectionService) RemoveMediaFromCollection(collectionID, mediaID string) error {
	// 元数据系列：记录排除，避免下一次扫描又被加回
	if coll, err := s.collRepo.FindRawByID(collectionID); err == nil && coll.SeriesKey != "" {
		if err := s.collRepo.AddExclusion(mediaID, coll.SeriesKey); err != nil {
			return err
		}
	}
	if err := s.mediaRepo.UpdateFields(mediaID, map[string]interface{}{
		"collection_id":     "",
		"collection_origin": "",
	}); err != nil {
		return err
	}
	return s.collRepo.UpdateMediaCount(collectionID)
}

// CreateCollection 手动创建合集
func (s *CollectionService) CreateCollection(name string, mediaIDs []string) (*model.MovieCollection, error) {
	coll := &model.MovieCollection{
		Name:        name,
		Source:      model.CollectionSourceManual,
		NameLocked:  true,
		MediaCount:  len(mediaIDs),
		AutoMatched: false,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}

	if err := s.collRepo.Create(coll); err != nil {
		return nil, err
	}

	// 关联电影
	for _, mid := range mediaIDs {
		s.mediaRepo.UpdateFields(mid, map[string]interface{}{
			"collection_id":     coll.ID,
			"collection_origin": model.CollectionOriginManual,
		})
	}

	// 使用第一部电影的海报
	if len(mediaIDs) > 0 {
		if media, err := s.mediaRepo.FindByID(mediaIDs[0]); err == nil {
			coll.PosterPath = media.PosterPath
		}
	}

	// 同步更新电影数量和年份范围
	s.collRepo.UpdateMediaCount(coll.ID)

	return coll, nil
}

// UpdateCollection 更新合集信息
func (s *CollectionService) UpdateCollection(id string, name, overview string) error {
	coll, err := s.collRepo.FindRawByID(id)
	if err != nil {
		return err
	}
	fields := map[string]interface{}{"overview": overview, "updated_at": time.Now()}
	if strings.TrimSpace(name) != "" && name != coll.Name {
		fields["name"] = name
		fields["name_locked"] = true // 用户自定义名优先，后台刮削不再覆盖
	}
	return s.collRepo.UpdateNameOverview(id, fields)
}

// DeleteCollection 删除合集
func (s *CollectionService) DeleteCollection(id string) error {
	// 用户删除元数据系列：把由元数据写入的成员记为排除，扫描不再重建
	if coll, err := s.collRepo.FindRawByID(id); err == nil && coll.SeriesKey != "" {
		if ids, err := s.collRepo.ListMetadataMemberIDs(id); err == nil {
			for _, mid := range ids {
				_ = s.collRepo.AddExclusion(mid, coll.SeriesKey)
			}
		}
	}
	return s.collRepo.Delete(id)
}

// SearchCollections 搜索合集
func (s *CollectionService) SearchCollections(keyword string, limit int) ([]model.MovieCollection, error) {
	colls, err := s.collRepo.Search(keyword, limit)
	if err == nil {
		s.localizeCollectionPage(s.collRepo, colls)
	}
	return colls, err
}

// GetDuplicateCollectionStats 获取重复合集统计信息
func (s *CollectionService) GetDuplicateCollectionStats() (map[string]int, error) {
	duplicateNames, err := s.collRepo.FindDuplicateNames()
	if err != nil {
		return nil, err
	}

	stats := make(map[string]int)
	for _, name := range duplicateNames {
		colls, err := s.collRepo.FindAllByName(name)
		if err == nil {
			stats[name] = len(colls)
		}
	}
	return stats, nil
}

// ReMatchCollections 旧「重建合集」接口。
// 不再清空任何合集或关联：旧版合集、手动合集和用户编辑全部保留，
// 仅重新执行元数据归组（与扫描同一套规则，不会写入片名猜测）。
func (s *CollectionService) ReMatchCollections() (int, error) {
	return s.AutoMatchCollections()
}

// ReMatchCollectionsDetailed 同上，并返回待处理明细。
func (s *CollectionService) ReMatchCollectionsDetailed() (*SeriesSyncResult, error) {
	return s.AutoMatchCollectionsDetailed()
}

// ==================== 同片多版本去重 ====================

// deduplicateVersions 对一个合集候选分组内的电影做"同片多版本"折叠。
//
// 判定"是否为同一部电影"的优先级：
//  1. 两部都有 TMDB ID 且相等 → 同一部
//  2. 归一化标题相同 且 年份相同（且年份非 0）→ 同一部
//  3. 归一化标题相同 且 一方年份为 0 → 同一部（兜底，避免年份缺失导致漏合）
//
// 返回：
//   - uniqueMovies：每"部"电影只保留 1 条代表（选择有 TMDB ID / 有海报 / 文件更大的版本）
//   - versionMap：  被折叠的副本 → 主版本 ID 的映射（用于写入 version_group 字段）
//
// 注意：本函数不会修改数据库，只做内存计算。
func (s *CollectionService) deduplicateVersions(mediaList []model.Media) ([]model.Media, map[string]string) {
	if len(mediaList) <= 1 {
		return mediaList, nil
	}

	// 为了让"代表版本"的选择稳定，先按质量排序：
	//   - 有 TMDB ID 的优先
	//   - 有海报的优先
	//   - 文件体积大的优先（通常质量更高）
	//   - 最后按 ID 字典序兜底
	sorted := make([]model.Media, len(mediaList))
	copy(sorted, mediaList)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if (a.TMDbID > 0) != (b.TMDbID > 0) {
			return a.TMDbID > 0
		}
		if (a.PosterPath != "") != (b.PosterPath != "") {
			return a.PosterPath != ""
		}
		if a.FileSize != b.FileSize {
			return a.FileSize > b.FileSize
		}
		return a.ID < b.ID
	})

	// 两级 key：
	//   - tmdbKey：   "tmdb:<id>"
	//   - titleKey： "title:<归一化标题>|<year>"
	tmdbPrimary := make(map[string]string)  // tmdbKey  -> 主版本 ID
	titlePrimary := make(map[string]string) // titleKey -> 主版本 ID

	var uniqueMovies []model.Media
	versionMap := make(map[string]string) // 副本 media ID -> 主版本 media ID

	for _, m := range sorted {
		var primaryID string

		// 1) TMDB 强匹配
		if m.TMDbID > 0 {
			key := fmt.Sprintf("tmdb:%d", m.TMDbID)
			if pid, ok := tmdbPrimary[key]; ok {
				primaryID = pid
			} else {
				tmdbPrimary[key] = m.ID
			}
		}

		// 2) 标题 + 年份兜底
		if primaryID == "" {
			norm := matcher.NormalizeForCompare(m.Title)
			if norm != "" {
				// 先用精确年份 key
				if m.Year > 0 {
					key := fmt.Sprintf("title:%s|%d", norm, m.Year)
					if pid, ok := titlePrimary[key]; ok {
						primaryID = pid
					} else {
						titlePrimary[key] = m.ID
					}
				}
				// 再尝试"无年份" key（兜底，供年份缺失的副本匹配）
				if primaryID == "" {
					key := fmt.Sprintf("title:%s|0", norm)
					if pid, ok := titlePrimary[key]; ok {
						primaryID = pid
					} else {
						titlePrimary[key] = m.ID
					}
				}
			}
		}

		if primaryID != "" && primaryID != m.ID {
			// 被识别为已有主版本的副本
			versionMap[m.ID] = primaryID
		} else {
			// 自己就是主版本
			uniqueMovies = append(uniqueMovies, m)
		}
	}

	return uniqueMovies, versionMap
}

// persistVersionGroups 把 deduplicateVersions 识别出的"主-副版本关系"
// 写回到 media.version_group 字段（同一部电影的所有版本共享同一个 group ID）。
// group ID 直接使用主版本的 media.ID，无需额外生成 UUID。
func (s *CollectionService) persistVersionGroups(versionMap map[string]string) {
	if len(versionMap) == 0 {
		return
	}
	// 按主版本 ID 聚合所有成员
	groupMembers := make(map[string][]string)
	for copyID, primaryID := range versionMap {
		groupMembers[primaryID] = append(groupMembers[primaryID], copyID)
	}
	for primaryID, copies := range groupMembers {
		// 主版本自己也要写入同样的 group ID
		if err := s.mediaRepo.UpdateFields(primaryID, map[string]interface{}{
			"version_group": primaryID,
		}); err != nil {
			s.logger.Warnf("写入主版本 version_group 失败 id=%s: %v", primaryID, err)
		}
		for _, cid := range copies {
			if err := s.mediaRepo.UpdateFields(cid, map[string]interface{}{
				"version_group": primaryID,
			}); err != nil {
				s.logger.Warnf("写入副版本 version_group 失败 id=%s: %v", cid, err)
			}
		}
	}
}

// ==================== 标题匹配算法（薄包装） ====================
// 核心算法已抽取到 internal/matcher 包，供本服务和诊断脚本共同使用。
// 这里保留包级别的包装函数名称，以最小化对现有调用点的影响。

// extractSeriesBaseName 第一层：精确续集模式匹配。详见 matcher.ExtractSeriesBaseName。
func extractSeriesBaseName(title string) string {
	return matcher.ExtractSeriesBaseName(title)
}

// extractPrefixByDelimiter 第二层：连接词/人名后缀分割。详见 matcher.ExtractPrefixByDelimiter。
func extractPrefixByDelimiter(title string) string {
	return matcher.ExtractPrefixByDelimiter(title)
}

// extractBaseNameBySpaceSplit 第三层：通用空格分割兜底。详见 matcher.ExtractBaseNameBySpaceSplit。
func extractBaseNameBySpaceSplit(title string) string {
	return matcher.ExtractBaseNameBySpaceSplit(title)
}
