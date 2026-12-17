package service

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"unicode"

	"github.com/nowen-video/nowen-video/internal/matcher"
	"github.com/nowen-video/nowen-video/internal/model"
)

// 按元数据生成系列合集（第一版：只使用明确证据）。
//
// 证据来源：
//   - TMDb 刮削详情里的 belongs_to_collection.id（复用已有详情请求，不额外联网）
//   - 本地 NFO：<collectionnumber>/<tmdbcollectionid>（明确的 TMDb 合集 ID），
//     或仅有名称的 <set>（身份限定在当前媒体库）
//
// 中文名只用于展示，绝不参与身份判断。

var seriesSyncMu sync.Mutex

// SeriesPending 是后台没有自动处理、需要人工关注的条目。
type SeriesPending struct {
	MediaID             string `json:"media_id"`
	CurrentCollectionID string `json:"current_collection_id,omitempty"`
	SeriesKey           string `json:"series_key,omitempty"`
	Reason              string `json:"reason"`
}

// SeriesSyncResult 一次元数据归组的结果。
type SeriesSyncResult struct {
	Created   int             `json:"created"`
	Linked    int             `json:"linked"`
	Conflicts int             `json:"conflicts"`
	Pending   []SeriesPending `json:"pending,omitempty"`
}

// seriesIdentity 由证据推导出的外部系列身份。
func seriesIdentity(e model.MediaSeriesEvidence, m model.Media) (key, source string, collID int, conflict string) {
	tmdbID := 0
	if e.TMDbCollID > 0 && e.TMDbMovieID > 0 && e.TMDbMovieID == m.TMDbID {
		tmdbID = e.TMDbCollID // 仅当影片仍匹配同一部 TMDb 电影时证据才有效
	}
	if tmdbID > 0 && e.NFOCollID > 0 && tmdbID != e.NFOCollID {
		return "", "", 0, fmt.Sprintf("TMDb 合集 ID %d 与 NFO 合集 ID %d 冲突", tmdbID, e.NFOCollID)
	}
	id := tmdbID
	if id == 0 {
		id = e.NFOCollID
	}
	if id > 0 {
		return fmt.Sprintf("tmdb:%d", id), model.CollectionSourceTMDb, id, ""
	}
	if norm := matcher.NormalizeForCompare(e.NFOSetName); norm != "" && m.LibraryID != "" {
		return fmt.Sprintf("nfo_set:%s:%s", m.LibraryID, norm), model.CollectionSourceNFOSet, 0, ""
	}
	return "", "", 0, ""
}

func hasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// pickSeriesName 展示名：刮削源中文名 / NFO 明确名（含汉字者优先），否则回退到来源原名。
// 不使用任何单部影片的标题。
func pickSeriesName(names []string) string {
	count := map[string]int{}
	for _, n := range names {
		if n = strings.TrimSpace(n); n != "" {
			count[n]++
		}
	}
	best := func(onlyHan bool) string {
		cands := make([]string, 0, len(count))
		for n := range count {
			if !onlyHan || hasHan(n) {
				cands = append(cands, n)
			}
		}
		sort.Slice(cands, func(i, j int) bool {
			if count[cands[i]] != count[cands[j]] {
				return count[cands[i]] > count[cands[j]]
			}
			return cands[i] < cands[j]
		})
		if len(cands) == 0 {
			return ""
		}
		return cands[0]
	}
	if n := best(true); n != "" {
		return n
	}
	return best(false)
}

// RecordTMDbCollection 刮削成功后记录 belongs_to_collection；缺失/失败时什么都不做。
func (s *CollectionService) RecordTMDbCollection(mediaID string, tmdbMovieID, collID int, collName string) {
	if s == nil || s.collRepo == nil {
		return
	}
	if err := s.collRepo.UpsertTMDbEvidence(mediaID, tmdbMovieID, collID, collName); err != nil {
		s.logger.Warnf("记录 TMDb 合集证据失败 media=%s: %v", mediaID, err)
	}
}

// RecordNFOSeries 扫描入库后记录 NFO 的系列线索。
func (s *CollectionService) RecordNFOSeries(mediaID string, collID int, setName string) {
	if s == nil || s.collRepo == nil || (collID <= 0 && strings.TrimSpace(setName) == "") {
		return
	}
	if err := s.collRepo.UpsertNFOEvidence(mediaID, collID, setName); err != nil {
		s.logger.Warnf("记录 NFO 合集证据失败 media=%s: %v", mediaID, err)
	}
}

// SetNFOService 注入 NFO 服务（用于一次性回填旧库的 NFO 系列线索）。
func (s *CollectionService) SetNFOService(nfo *NFOService) { s.nfo = nfo }

// BackfillNFOEvidence 老库迁移：对尚未读过 NFO 的电影读取一次系列线索。
// 文件不可达时不标记，下次再试；确认无 NFO 才标记已读取。
func (s *CollectionService) BackfillNFOEvidence() int {
	if s.nfo == nil {
		return 0
	}
	list, err := s.collRepo.ListMoviesNeedingNFOCheck()
	if err != nil {
		s.logger.Warnf("NFO 系列线索回填：读取影片失败: %v", err)
		return 0
	}
	n := 0
	for _, m := range list {
		if _, err := s.nfo.statPath(m.FilePath); err != nil {
			continue // 存储不可达，别误判为没有 NFO
		}
		path := s.nfo.FindNFOForMedia(m.FilePath)
		if path == "" {
			_ = s.collRepo.UpsertNFOEvidence(m.ID, 0, "")
			continue
		}
		id, name, err := s.nfo.ParseSeriesHint(path)
		if err != nil {
			continue
		}
		if s.collRepo.UpsertNFOEvidence(m.ID, id, name) == nil {
			n++
		}
	}
	return n
}

// SyncMetadataCollections 按证据归组。幂等；从不删除任何关联。
func (s *CollectionService) SyncMetadataCollections() (*SeriesSyncResult, error) {
	seriesSyncMu.Lock()
	defer seriesSyncMu.Unlock()

	res := &SeriesSyncResult{}
	s.BackfillNFOEvidence()

	evidence, err := s.collRepo.ListEvidence()
	if err != nil {
		return res, err
	}
	if len(evidence) == 0 {
		return res, nil
	}
	ids := make([]string, 0, len(evidence))
	for _, e := range evidence {
		ids = append(ids, e.MediaID)
	}
	mediaList, err := s.collRepo.ListMediaByIDs(ids)
	if err != nil {
		return res, err
	}
	mediaByID := make(map[string]model.Media, len(mediaList))
	for _, m := range mediaList {
		mediaByID[m.ID] = m
	}
	exclusions, err := s.collRepo.ListExclusions()
	if err != nil {
		return res, err
	}
	jav := s.collRepo.JavLibraryIDs()

	type group struct {
		source     string
		collID     int
		names      []string
		candidates []model.Media
	}
	groups := map[string]*group{}
	collKeyCache := map[string]*model.MovieCollection{}
	lookup := func(id string) *model.MovieCollection {
		if c, ok := collKeyCache[id]; ok {
			return c
		}
		c, err := s.collRepo.FindRawByID(id)
		if err != nil {
			c = nil
		}
		collKeyCache[id] = c
		return c
	}

	for _, e := range evidence {
		m, ok := mediaByID[e.MediaID]
		if !ok || jav[m.LibraryID] {
			continue
		}
		key, source, collID, conflict := seriesIdentity(e, m)
		if conflict != "" {
			s.collRepo.SetEvidenceConflict(e.MediaID, conflict)
			s.logger.Warnf("系列合集冲突，保持现状 media=%s: %s", e.MediaID, conflict)
			res.Conflicts++
			res.Pending = append(res.Pending, SeriesPending{MediaID: m.ID, CurrentCollectionID: m.CollectionID, Reason: conflict})
			continue
		}
		if key == "" {
			continue
		}
		g := groups[key]
		if g == nil {
			g = &group{source: source, collID: collID}
			groups[key] = g
		}
		if e.TMDbCollID > 0 && e.TMDbMovieID == m.TMDbID {
			g.names = append(g.names, e.TMDbCollName)
		}
		if source == model.CollectionSourceTMDb || e.NFOCollID == 0 {
			g.names = append(g.names, e.NFOSetName)
		}
		if exclusions[m.ID+"|"+key] {
			continue // 用户明确移除过
		}
		if m.CollectionID != "" {
			cur := lookup(m.CollectionID)
			switch {
			case cur == nil:
				// 指向已不存在的合集：当作未归组
			case cur.SeriesKey == key:
				continue
			case m.CollectionOrigin == model.CollectionOriginManual:
				continue // 用户手动归组，静默保留
			default:
				reason := "已在旧版自动归组中，与元数据系列不一致，保持原状待处理"
				if m.CollectionOrigin == model.CollectionOriginMetadata {
					reason = "已属于另一个元数据系列，不静默迁移"
				}
				res.Pending = append(res.Pending, SeriesPending{MediaID: m.ID, CurrentCollectionID: m.CollectionID, SeriesKey: key, Reason: reason})
				continue
			}
		}
		g.candidates = append(g.candidates, m)
	}

	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, key := range keys {
		g := groups[key]
		name := pickSeriesName(g.names)
		existing, err := s.collRepo.FindBySeriesKey(key)
		found := err == nil && existing != nil && existing.ID != ""

		var members []model.Media
		if found {
			members, _ = s.collRepo.GetMediaByCollectionID(existing.ID)
		}
		all := append(append([]model.Media{}, members...), g.candidates...)
		unique, versionMap := s.deduplicateVersions(all)

		if !found {
			if len(g.candidates) == 0 || len(unique) < 2 {
				continue // 至少两部不同影片才建组；同片多版本只算一部
			}
			if name == "" {
				name = fmt.Sprintf("TMDb Collection %d", g.collID)
			}
			coll := &model.MovieCollection{
				Name:        name,
				Source:      g.source,
				SeriesKey:   key,
				PosterPath:  unique[0].PosterPath,
				AutoMatched: true,
			}
			if g.source == model.CollectionSourceTMDb {
				coll.TMDbCollID = g.collID
			}
			if err := s.collRepo.Create(coll); err != nil {
				s.logger.Warnf("创建元数据系列 %s 失败: %v", key, err)
				continue
			}
			existing = coll
			res.Created++
		} else if len(g.candidates) == 0 && (name == "" || existing.NameLocked || name == existing.Name) {
			continue
		}

		if name != "" && !existing.NameLocked && existing.Name != name {
			_ = s.collRepo.UpdateNameOverview(existing.ID, map[string]interface{}{"name": name})
		}
		for _, m := range g.candidates {
			if err := s.mediaRepo.UpdateFields(m.ID, map[string]interface{}{
				"collection_id":     existing.ID,
				"collection_origin": model.CollectionOriginMetadata,
			}); err != nil {
				s.logger.Warnf("写入系列关联失败 media=%s: %v", m.ID, err)
				continue
			}
			res.Linked++
		}
		s.persistVersionGroups(versionMap)
		if len(g.candidates) > 0 {
			_ = s.collRepo.UpdateMediaCount(existing.ID)
		}
	}

	if len(res.Pending) > 0 {
		s.logger.Infof("元数据系列归组：%d 条待处理（保持原状）", len(res.Pending))
	}
	return res, nil
}
