package service

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/nowen-video/nowen-video/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ==================== JavBoss 1:1 实体目录服务：女优 / 片商 / 系列 / 前缀 / 双色标签 / 偏好 / 轻量编辑 ====================

type JavIdolSummary struct {
	PersonID      string   `json:"person_id"`
	Name          string   `json:"name"`
	ChineseName   string   `json:"chinese_name"`
	RomanName     string   `json:"roman_name"`
	Aliases       []string `json:"aliases"`
	HeightCM      int      `json:"height_cm"`
	Cup           string   `json:"cup"`
	Bust          int      `json:"bust"`
	Waist         int      `json:"waist"`
	Hips          int      `json:"hips"`
	BirthDate     string   `json:"birth_date"`
	WorkCount     int64    `json:"work_count"`
	SampleWorkID  string   `json:"sample_work_id"`
	SampleCode    string   `json:"sample_code"`
	CoverWorkID   string   `json:"cover_work_id"`
	CoverCropLeft float64  `json:"cover_crop_left"`
	HasAvatar     bool     `json:"has_avatar"`
	IsFavorite    bool     `json:"is_favorite"`
	FavoriteOrder int      `json:"favorite_order"`
}

type JavIdolsFilter struct {
	UserID       string
	AllowedLibs  []string
	LibraryID    string
	Query        string
	FavoriteOnly bool
	Cup          string
	MinHeight    int
	MaxHeight    int
	Sort         string // works_desc / works_asc / name_asc / name_desc / favorite_order / random
	Page         int
	Size         int
}

type JavStudioPrefixCount struct {
	Prefix    string `json:"prefix"`
	WorkCount int64  `json:"work_count"`
}

type JavStudioSummary struct {
	Name         string                 `json:"name"`
	DisplayName  string                 `json:"display_name"`
	Aliases      []string               `json:"aliases"`
	WorkCount    int64                  `json:"work_count"`
	SampleWorkID string                 `json:"sample_work_id"`
	SampleCode   string                 `json:"sample_code"`
	Prefixes     []JavStudioPrefixCount `json:"prefixes"`
	Series       []string               `json:"series"`
	IsFavorite   bool                   `json:"is_favorite"`
}

type JavSeriesSummary struct {
	Name         string `json:"name"`
	ChineseName  string `json:"chinese_name"`
	StudioName   string `json:"studio_name"`
	WorkCount    int64  `json:"work_count"`
	SampleWorkID string `json:"sample_work_id"`
	SampleCode   string `json:"sample_code"`
	IsFavorite   bool   `json:"is_favorite"`
}

type JavPrefixSummary struct {
	Prefix       string   `json:"prefix"`
	Studios      []string `json:"studios"`
	StudioName   string   `json:"studio_name"`
	CensorMode   string   `json:"censor_mode"` // censored / uncensored / mixed
	WorkCount    int64    `json:"work_count"`
	SampleWorkID string   `json:"sample_work_id"`
	SampleCode   string   `json:"sample_code"`
}

type JavTagFacetItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Kind     string `json:"kind"` // custom / scraped
	Count    int64  `json:"count"`
}

type JavIdolUpdateInput struct {
	ChineseName   *string  `json:"chinese_name"`
	RomanName     *string  `json:"roman_name"`
	Aliases       []string `json:"aliases"`
	HeightCM      *int     `json:"height_cm"`
	Cup           *string  `json:"cup"`
	Bust          *int     `json:"bust"`
	Waist         *int     `json:"waist"`
	Hips          *int     `json:"hips"`
	BirthDate     *string  `json:"birth_date"`
	CoverWorkID   *string  `json:"cover_work_id"`
	CoverCropLeft *float64 `json:"cover_crop_left"`
}

type JavWorkQuickEditInput struct {
	Title           *string  `json:"title"`
	TranslatedTitle *string  `json:"translated_title"`
	Maker           *string  `json:"maker"`
	Studio          *string  `json:"studio"`
	SeriesName      *string  `json:"series_name"`
	ReleaseDate     *string  `json:"release_date"`
	Duration        *int     `json:"duration"`
	IsUncensored    *bool    `json:"is_uncensored"`
	Genres          *string  `json:"genres"`
	CropOffsetX     *float64 `json:"crop_offset_x"`
	CoverMode       *string  `json:"cover_mode"`
}

func javExtractCodePrefix(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		return ""
	}
	if strings.HasPrefix(code, "FC2-PPV-") {
		return "FC2-PPV"
	}
	if idx := strings.IndexAny(code, "-_"); idx > 0 {
		return code[:idx]
	}
	// 无连字符时取开头字母
	i := 0
	for i < len(code) && ((code[i] >= 'A' && code[i] <= 'Z') || (code[i] >= '0' && code[i] <= '9')) {
		if code[i] >= '0' && code[i] <= '9' && i > 0 {
			break
		}
		i++
	}
	if i >= 2 {
		return code[:i]
	}
	return code
}

func classifyScrapedTag(tag string) string {
	t := strings.ToLower(strings.TrimSpace(tag))
	switch {
	case strings.Contains(t, "4k") || strings.Contains(t, "画质") || strings.Contains(t, "畫質") || strings.Contains(t, "独家") || strings.Contains(t, "獨家") || strings.Contains(t, "单体") || strings.Contains(t, "單體") || strings.Contains(t, "高清") || strings.Contains(t, "中字") || strings.Contains(t, "有码") || strings.Contains(t, "无码"):
		return "规格与发行"
	case strings.Contains(t, "巨乳") || strings.Contains(t, "美少女") || strings.Contains(t, "苗条") || strings.Contains(t, "苗條") || strings.Contains(t, "美乳") || strings.Contains(t, "长身") || strings.Contains(t, "美脚") || strings.Contains(t, "熟女") || strings.Contains(t, "萝莉") || strings.Contains(t, "人妻"):
		return "身材与形象"
	case strings.Contains(t, "ol") || strings.Contains(t, "制服") || strings.Contains(t, "护士") || strings.Contains(t, "女教师") || strings.Contains(t, "女仆") || strings.Contains(t, "泳装") || strings.Contains(t, "丝袜") || strings.Contains(t, "水手服") || strings.Contains(t, "和服"):
		return "角色与服装"
	case strings.Contains(t, "剧情") || strings.Contains(t, "感謝") || strings.Contains(t, "感谢") || strings.Contains(t, "ntr") || strings.Contains(t, "出轨") || strings.Contains(t, "温泉") || strings.Contains(t, "按摩") || strings.Contains(t, "エステ") || strings.Contains(t, "痴女") || strings.Contains(t, "拘束"):
		return "题材与情境"
	default:
		return "其他标签"
	}
}

type JavIdolsListMeta struct {
	Items     []JavIdolSummary
	Total     int64
	CupCounts map[string]int64
}

// ListIdols 演员列表查询（严格按授权范围聚合，不跨库泄露）
func (s *JavCatalogService) ListIdols(ctx context.Context, f JavIdolsFilter) ([]JavIdolSummary, int64, error) {
	res, err := s.ListIdolsWithFacets(ctx, f)
	if err != nil {
		return nil, 0, err
	}
	return res.Items, res.Total, nil
}

// ListIdolsWithFacets 返回演员分页列表与当前过滤范围下的罩杯分布统计
func (s *JavCatalogService) ListIdolsWithFacets(ctx context.Context, f JavIdolsFilter) (*JavIdolsListMeta, error) {
	if f.Page < 1 {
		f.Page = 1
	}
	if f.Size <= 0 || f.Size > 500 {
		f.Size = 48
	}

	type rawActor struct {
		PersonID       string
		Name           string
		OrigName       string
		Aliases        string
		ProfileURL     string
		WorkCount      int64
		SampleWorkID   string
		SampleCode     string
		CropWorkID     string
		SelectedWorkID string
	}
	q := javActorCredits(s.db.WithContext(ctx), f.AllowedLibs).
		Select(`p.id AS person_id, p.name, p.orig_name, p.aliases, p.profile_url,
			COUNT(DISTINCT wf.work_id) AS work_count,
			MAX(w.id) AS sample_work_id,
			MAX(w.canonical_code) AS sample_code,
			MAX(CASE WHEN w.cover_path <> '' OR w.poster_path <> '' THEN w.id ELSE '' END) AS crop_work_id,
			MAX(CASE WHEN w.id = ap.cover_work_id AND (w.cover_path <> '' OR w.poster_path <> '') THEN w.id ELSE '' END) AS selected_work_id`).
		Joins("JOIN people p ON p.id = mp.person_id").
		Joins("LEFT JOIN jav_actor_profiles ap ON ap.person_id = p.id")
	if f.LibraryID != "" {
		q = q.Where("wf.library_id = ?", f.LibraryID)
	}

	var rows []rawActor
	if err := q.Group("p.id").Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return &JavIdolsListMeta{Items: []JavIdolSummary{}, Total: 0, CupCounts: map[string]int64{}}, nil
	}

	personIDs := make([]string, len(rows))
	profiles := make(map[string]string, len(rows))
	for i, r := range rows {
		personIDs[i] = r.PersonID
		profiles[r.PersonID] = r.ProfileURL
	}

	profMap := map[string]model.JavActorProfile{}
	var profs []model.JavActorProfile
	_ = s.db.WithContext(ctx).Where("person_id IN ?", personIDs).Find(&profs).Error
	for _, p := range profs {
		profMap[p.PersonID] = p
	}

	favMap := map[string]model.JavEntityPreference{}
	if f.UserID != "" {
		var favs []model.JavEntityPreference
		_ = s.db.WithContext(ctx).Where("user_id = ? AND entity_type = 'idol' AND is_favorite = 1", f.UserID).Find(&favs).Error
		for _, fv := range favs {
			favMap[fv.EntityKey] = fv
		}
	}

	qLower := strings.ToLower(strings.TrimSpace(f.Query))
	cupFilter := NormalizeCupLetter(f.Cup)
	if cupFilter == "" && strings.TrimSpace(f.Cup) != "" {
		cupFilter = strings.ToUpper(strings.TrimSpace(f.Cup))
	}
	cupCounts := map[string]int64{}

	all := make([]JavIdolSummary, 0, len(rows))
	for _, r := range rows {
		prof := profMap[r.PersonID]
		aliases := parseAliasesList(r.Aliases, prof.AliasesJSON)
		fav, isFav := favMap[r.PersonID]
		if !isFav {
			fav, isFav = favMap[r.Name]
		}

		cropLeft := prof.CoverCropLeft
		if prof.ID == "" {
			cropLeft = 0.57
		}
		coverWorkID := r.SelectedWorkID
		if coverWorkID == "" {
			coverWorkID = r.CropWorkID
		}

		normCup := NormalizeCupLetter(prof.Cup)
		if normCup == "" {
			normCup = strings.ToUpper(strings.TrimSpace(prof.Cup))
		}
		item := JavIdolSummary{
			PersonID:      r.PersonID,
			Name:          r.Name,
			ChineseName:   prof.ChineseName,
			RomanName:     prof.RomanName,
			Aliases:       aliases,
			HeightCM:      prof.HeightCM,
			Cup:           normCup,
			Bust:          prof.Bust,
			Waist:         prof.Waist,
			Hips:          prof.Hips,
			BirthDate:     prof.BirthDate,
			WorkCount:     r.WorkCount,
			SampleWorkID:  r.SampleWorkID,
			SampleCode:    r.SampleCode,
			CoverWorkID:   coverWorkID,
			CoverCropLeft: cropLeft,
			HasAvatar:     r.SelectedWorkID != "",
			IsFavorite:    isFav && fav.IsFavorite,
			FavoriteOrder: fav.FavoriteOrder,
		}

		if f.FavoriteOnly && !item.IsFavorite {
			continue
		}
		if f.MinHeight > 0 && (item.HeightCM == 0 || item.HeightCM < f.MinHeight) {
			continue
		}
		if f.MaxHeight > 0 && (item.HeightCM == 0 || item.HeightCM > f.MaxHeight) {
			continue
		}
		if qLower != "" {
			matched := strings.Contains(strings.ToLower(item.Name), qLower) ||
				strings.Contains(strings.ToLower(item.ChineseName), qLower) ||
				strings.Contains(strings.ToLower(item.RomanName), qLower)
			if !matched {
				for _, al := range item.Aliases {
					if strings.Contains(strings.ToLower(al), qLower) {
						matched = true
						break
					}
				}
			}
			if !matched {
				continue
			}
		}
		if item.Cup != "" {
			cupCounts[item.Cup]++
		}
		if cupFilter != "" && item.Cup != cupFilter {
			continue
		}
		all = append(all, item)
	}

	switch f.Sort {
	case "works_asc":
		sort.Slice(all, func(i, j int) bool {
			if all[i].WorkCount != all[j].WorkCount {
				return all[i].WorkCount < all[j].WorkCount
			}
			return all[i].Name < all[j].Name
		})
	case "name_asc":
		sort.Slice(all, func(i, j int) bool { return all[i].Name < all[j].Name })
	case "name_desc":
		sort.Slice(all, func(i, j int) bool { return all[i].Name > all[j].Name })
	case "favorite_order":
		sort.Slice(all, func(i, j int) bool {
			if all[i].IsFavorite != all[j].IsFavorite {
				return all[i].IsFavorite
			}
			if all[i].FavoriteOrder != all[j].FavoriteOrder {
				return all[i].FavoriteOrder < all[j].FavoriteOrder
			}
			return all[i].WorkCount > all[j].WorkCount
		})
	default: // works_desc
		sort.Slice(all, func(i, j int) bool {
			if all[i].WorkCount != all[j].WorkCount {
				return all[i].WorkCount > all[j].WorkCount
			}
			return all[i].Name < all[j].Name
		})
	}

	total := int64(len(all))
	start := (f.Page - 1) * f.Size
	if start >= len(all) {
		return &JavIdolsListMeta{Items: []JavIdolSummary{}, Total: total, CupCounts: cupCounts}, nil
	}
	end := start + f.Size
	if end > len(all) {
		end = len(all)
	}
	// Only stat portraits on the requested page, not the whole NAS catalog.
	page := all[start:end]
	for i := range page {
		id := page[i].PersonID
		page[i].HasAvatar = page[i].HasAvatar || localPortrait(profMap[id].AvatarPath) || localPortrait(profiles[id])
	}
	return &JavIdolsListMeta{Items: page, Total: total, CupCounts: cupCounts}, nil
}

func parseAliasesList(personAliases, profAliasesJSON string) []string {
	seen := map[string]bool{}
	out := []string{}
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	if profAliasesJSON != "" {
		var list []string
		if json.Unmarshal([]byte(profAliasesJSON), &list) == nil {
			for _, v := range list {
				add(v)
			}
		}
	}
	if personAliases != "" {
		var list []string
		if json.Unmarshal([]byte(personAliases), &list) == nil {
			for _, v := range list {
				add(v)
			}
		} else {
			for _, v := range strings.Split(personAliases, ",") {
				add(v)
			}
		}
	}
	return out
}

// UpdateIdol 更新女优档案、别名、三围与封面裁剪位置（管理员）
func (s *JavCatalogService) UpdateIdol(ctx context.Context, personID string, in JavIdolUpdateInput) (*model.JavActorProfile, error) {
	var person model.Person
	if err := s.db.WithContext(ctx).First(&person, "id = ?", personID).Error; err != nil {
		return nil, err
	}
	if in.CoverWorkID != nil && strings.TrimSpace(*in.CoverWorkID) != "" {
		var count int64
		err := javActorCredits(s.db.WithContext(ctx), nil).
			Where("mp.person_id = ? AND w.id = ?", personID, strings.TrimSpace(*in.CoverWorkID)).
			Where("w.cover_path <> '' OR w.poster_path <> ''").Count(&count).Error
		if err != nil || count == 0 {
			return nil, errors.New("请选择该演员参演且有封面的作品")
		}
	}
	var prof model.JavActorProfile
	err := s.db.WithContext(ctx).Where("person_id = ?", personID).First(&prof).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		prof = model.JavActorProfile{
			PersonID:      personID,
			Name:          person.Name,
			CoverCropLeft: 0.57,
		}
	} else if err != nil {
		return nil, err
	}
	if in.ChineseName != nil {
		prof.ChineseName = strings.TrimSpace(*in.ChineseName)
	}
	if in.RomanName != nil {
		prof.RomanName = strings.TrimSpace(*in.RomanName)
	}
	if in.Aliases != nil {
		clean := []string{}
		for _, a := range in.Aliases {
			if a = strings.TrimSpace(a); a != "" {
				clean = append(clean, a)
			}
		}
		if raw, err := json.Marshal(clean); err == nil {
			prof.AliasesJSON = string(raw)
			_ = s.db.WithContext(ctx).Model(&person).Update("aliases", strings.Join(clean, ",")).Error
		}
	}
	if in.HeightCM != nil {
		prof.HeightCM = *in.HeightCM
	}
	if in.Cup != nil {
		if norm := NormalizeCupLetter(*in.Cup); norm != "" {
			prof.Cup = norm
		} else {
			prof.Cup = strings.ToUpper(strings.TrimSpace(*in.Cup))
		}
	}
	if in.Bust != nil {
		prof.Bust = *in.Bust
	}
	if in.Waist != nil {
		prof.Waist = *in.Waist
	}
	if in.Hips != nil {
		prof.Hips = *in.Hips
	}
	if in.BirthDate != nil {
		prof.BirthDate = strings.TrimSpace(*in.BirthDate)
	}
	if in.CoverWorkID != nil {
		prof.CoverWorkID = strings.TrimSpace(*in.CoverWorkID)
	}
	if in.CoverCropLeft != nil {
		v := *in.CoverCropLeft
		if v < 0 {
			v = 0
		}
		if v > 1 {
			v = 1
		}
		prof.CoverCropLeft = v
	}
	if prof.ID == "" {
		// GORM applies the database default (0.57) to a zero on insert.
		left := prof.CoverCropLeft
		if err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := tx.Create(&prof).Error; err != nil {
				return err
			}
			if left == 0 {
				return tx.Model(&prof).Update("cover_crop_left", left).Error
			}
			return nil
		}); err != nil {
			return nil, err
		}
	} else {
		if err := s.db.WithContext(ctx).Save(&prof).Error; err != nil {
			return nil, err
		}
	}
	return &prof, nil
}

// MergeIdols 合并重复女优：把 sourcePersonID 的全部关联作品迁移到 targetPersonID，并保留原名作为别名
func (s *JavCatalogService) MergeIdols(ctx context.Context, sourceID, targetID string) error {
	if sourceID == "" || targetID == "" || sourceID == targetID {
		return errors.New("无效的合并女优 ID")
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var src, dst model.Person
		if err := tx.First(&src, "id = ?", sourceID).Error; err != nil {
			return err
		}
		if err := tx.First(&dst, "id = ?", targetID).Error; err != nil {
			return err
		}
		// 迁移 media_people（跳过已存在的重复关系）
		var links []model.MediaPerson
		_ = tx.Where("person_id = ?", sourceID).Find(&links).Error
		for _, lk := range links {
			var cnt int64
			_ = tx.Model(&model.MediaPerson{}).Where("media_id = ? AND person_id = ? AND role = ?", lk.MediaID, targetID, lk.Role).Count(&cnt).Error
			if cnt == 0 {
				_ = tx.Model(&model.MediaPerson{}).Where("id = ?", lk.ID).Update("person_id", targetID).Error
			} else {
				_ = tx.Delete(&model.MediaPerson{}, "id = ?", lk.ID).Error
			}
		}
		// 将原名记录到目标别名
		aliases := parseAliasesList(dst.Aliases, "")
		aliases = append(aliases, src.Name)
		if raw, err := json.Marshal(parseAliasesList(strings.Join(aliases, ","), "")); err == nil {
			var dstProf model.JavActorProfile
			if tx.Where("person_id = ?", targetID).First(&dstProf).Error == nil {
				_ = tx.Model(&dstProf).Update("aliases_json", string(raw)).Error
			} else {
				_ = tx.Create(&model.JavActorProfile{PersonID: targetID, Name: dst.Name, AliasesJSON: string(raw), CoverCropLeft: 0.57}).Error
			}
			_ = tx.Model(&dst).Update("aliases", strings.Join(parseAliasesList(strings.Join(aliases, ","), ""), ",")).Error
		}
		_ = tx.Delete(&model.JavActorProfile{}, "person_id = ?", sourceID).Error
		return nil
	})
}

// ListStudios 片商墙查询（含下属前缀、系列与代表作品封面）
func (s *JavCatalogService) ListStudios(ctx context.Context, userID string, allowedLibs []string, libraryID, query string, favOnly bool) ([]JavStudioSummary, error) {
	q := s.applyLibraryScope(s.db.WithContext(ctx).Model(&model.JavWork{}), "jav_works", allowedLibs, libraryID)
	q = q.Where("EXISTS (SELECT 1 FROM jav_work_files wf JOIN media m ON m.id = wf.media_id WHERE wf.work_id = jav_works.id AND m.deleted_at IS NULL AND wf.ignored = 0)")
	var works []model.JavWork
	if err := q.Order("release_date DESC, created_at DESC").Find(&works).Error; err != nil {
		return nil, err
	}

	aliasMap := map[string]model.JavStudioAlias{}
	var aliases []model.JavStudioAlias
	_ = s.db.WithContext(ctx).Find(&aliases).Error
	for _, a := range aliases {
		aliasMap[a.StudioName] = a
	}

	favMap := map[string]bool{}
	if userID != "" {
		var favs []model.JavEntityPreference
		_ = s.db.WithContext(ctx).Where("user_id = ? AND entity_type = 'studio' AND is_favorite = 1", userID).Find(&favs).Error
		for _, fv := range favs {
			favMap[fv.EntityKey] = true
		}
	}

	type acc struct {
		name         string
		count        int64
		sampleWorkID string
		sampleCode   string
		prefixes     map[string]int64
		series       map[string]bool
	}
	byStudio := map[string]*acc{}
	for _, w := range works {
		studio := strings.TrimSpace(w.Maker)
		if studio == "" {
			studio = strings.TrimSpace(w.Studio)
		}
		if studio == "" {
			continue
		}
		entry := byStudio[studio]
		if entry == nil {
			entry = &acc{name: studio, prefixes: map[string]int64{}, series: map[string]bool{}}
			byStudio[studio] = entry
		}
		entry.count++
		if entry.sampleWorkID == "" && (w.CoverPath != "" || w.PosterPath != "") {
			entry.sampleWorkID = w.ID
			entry.sampleCode = w.CanonicalCode
		}
		if pref := javExtractCodePrefix(w.CanonicalCode); pref != "" {
			entry.prefixes[pref]++
		}
		if sn := strings.TrimSpace(w.SeriesName); sn != "" {
			entry.series[sn] = true
		}
	}

	qLower := strings.ToLower(strings.TrimSpace(query))
	out := make([]JavStudioSummary, 0, len(byStudio))
	for _, e := range byStudio {
		al := aliasMap[e.name]
		display := e.name
		if al.DisplayName != "" {
			display = al.DisplayName
		}
		isFav := favMap[e.name]
		if favOnly && !isFav {
			continue
		}
		if qLower != "" && !strings.Contains(strings.ToLower(e.name), qLower) && !strings.Contains(strings.ToLower(display), qLower) {
			continue
		}
		prefs := make([]JavStudioPrefixCount, 0, len(e.prefixes))
		for p, c := range e.prefixes {
			prefs = append(prefs, JavStudioPrefixCount{Prefix: p, WorkCount: c})
		}
		sort.Slice(prefs, func(i, j int) bool {
			if prefs[i].WorkCount != prefs[j].WorkCount {
				return prefs[i].WorkCount > prefs[j].WorkCount
			}
			return prefs[i].Prefix < prefs[j].Prefix
		})
		if len(prefs) > 10 {
			prefs = prefs[:10]
		}
		ser := make([]string, 0, len(e.series))
		for sn := range e.series {
			ser = append(ser, sn)
		}
		sort.Strings(ser)
		if len(ser) > 8 {
			ser = ser[:8]
		}
		out = append(out, JavStudioSummary{
			Name:         e.name,
			DisplayName:  display,
			Aliases:      parseAliasesList("", al.AliasesJSON),
			WorkCount:    e.count,
			SampleWorkID: e.sampleWorkID,
			SampleCode:   e.sampleCode,
			Prefixes:     prefs,
			Series:       ser,
			IsFavorite:   isFav,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].WorkCount != out[j].WorkCount {
			return out[i].WorkCount > out[j].WorkCount
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// MergeStudios 合并重复片商名称（如 "S1 Number One Style" -> "S1 NO.1 STYLE"）
func (s *JavCatalogService) MergeStudios(ctx context.Context, sourceName, targetName string) (int64, error) {
	sourceName = strings.TrimSpace(sourceName)
	targetName = strings.TrimSpace(targetName)
	if sourceName == "" || targetName == "" || sourceName == targetName {
		return 0, errors.New("片商名称无效")
	}
	res := s.db.WithContext(ctx).Model(&model.JavWork{}).
		Where("maker = ? OR studio = ?", sourceName, sourceName).
		Updates(map[string]any{"maker": targetName, "studio": targetName})
	_ = s.db.WithContext(ctx).Model(&model.Media{}).
		Where("maker = ? OR studio = ?", sourceName, sourceName).
		Updates(map[string]any{"maker": targetName, "studio": targetName}).Error
	return res.RowsAffected, res.Error
}

// ListSeries 系列墙查询（含中文译名、关联片商、作品数与代表封面）
func (s *JavCatalogService) ListSeries(ctx context.Context, userID string, allowedLibs []string, libraryID, query string, favOnly bool) ([]JavSeriesSummary, error) {
	q := s.applyLibraryScope(s.db.WithContext(ctx).Model(&model.JavWork{}), "jav_works", allowedLibs, libraryID)
	q = q.Where("series_name <> '' AND EXISTS (SELECT 1 FROM jav_work_files wf JOIN media m ON m.id = wf.media_id WHERE wf.work_id = jav_works.id AND m.deleted_at IS NULL AND wf.ignored = 0)")
	var works []model.JavWork
	if err := q.Order("release_date DESC, created_at DESC").Find(&works).Error; err != nil {
		return nil, err
	}

	trMap := map[string]string{}
	var trs []model.JavSeriesTranslation
	_ = s.db.WithContext(ctx).Find(&trs).Error
	for _, tr := range trs {
		trMap[tr.Name] = tr.ChineseName
	}

	favMap := map[string]bool{}
	if userID != "" {
		var favs []model.JavEntityPreference
		_ = s.db.WithContext(ctx).Where("user_id = ? AND entity_type = 'series' AND is_favorite = 1", userID).Find(&favs).Error
		for _, fv := range favs {
			favMap[fv.EntityKey] = true
		}
	}

	bySeries := map[string]*JavSeriesSummary{}
	for _, w := range works {
		sn := strings.TrimSpace(w.SeriesName)
		if sn == "" {
			continue
		}
		entry := bySeries[sn]
		if entry == nil {
			studio := w.Maker
			if studio == "" {
				studio = w.Studio
			}
			entry = &JavSeriesSummary{
				Name:        sn,
				ChineseName: trMap[sn],
				StudioName:  studio,
				IsFavorite:  favMap[sn],
			}
			bySeries[sn] = entry
		}
		entry.WorkCount++
		if entry.SampleWorkID == "" && (w.CoverPath != "" || w.PosterPath != "") {
			entry.SampleWorkID = w.ID
			entry.SampleCode = w.CanonicalCode
		}
	}

	qLower := strings.ToLower(strings.TrimSpace(query))
	out := make([]JavSeriesSummary, 0, len(bySeries))
	for _, item := range bySeries {
		if favOnly && !item.IsFavorite {
			continue
		}
		if qLower != "" && !strings.Contains(strings.ToLower(item.Name), qLower) && !strings.Contains(strings.ToLower(item.ChineseName), qLower) {
			continue
		}
		out = append(out, *item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].WorkCount != out[j].WorkCount {
			return out[i].WorkCount > out[j].WorkCount
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// UpdateSeriesTranslation 保存系列中文译名
func (s *JavCatalogService) UpdateSeriesTranslation(ctx context.Context, name, chineseName string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("系列名称不能为空")
	}
	rec := model.JavSeriesTranslation{Name: name, ChineseName: strings.TrimSpace(chineseName), UpdatedAt: time.Now()}
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{UpdateAll: true}).Create(&rec).Error
}

// ListPrefixes 番号前缀百科汇总（对齐 JavBoss JavPrefixModal）
func (s *JavCatalogService) ListPrefixes(ctx context.Context, allowedLibs []string, libraryID string) ([]JavPrefixSummary, error) {
	q := s.applyLibraryScope(s.db.WithContext(ctx).Model(&model.JavWork{}), "jav_works", allowedLibs, libraryID)
	q = q.Where("EXISTS (SELECT 1 FROM jav_work_files wf JOIN media m ON m.id = wf.media_id WHERE wf.work_id = jav_works.id AND m.deleted_at IS NULL AND wf.ignored = 0)")
	var works []model.JavWork
	if err := q.Order("release_date DESC").Find(&works).Error; err != nil {
		return nil, err
	}

	type acc struct {
		prefix        string
		count         int64
		studios       map[string]int64
		hasCensored   bool
		hasUncensored bool
		sampleWorkID  string
		sampleCode    string
	}
	byPref := map[string]*acc{}
	for _, w := range works {
		pref := javExtractCodePrefix(w.CanonicalCode)
		if pref == "" {
			continue
		}
		entry := byPref[pref]
		if entry == nil {
			entry = &acc{prefix: pref, studios: map[string]int64{}, sampleWorkID: w.ID, sampleCode: w.CanonicalCode}
			byPref[pref] = entry
		}
		entry.count++
		if w.IsUncensored || w.CodeType == "uncensored" || w.CodeType == "fc2" {
			entry.hasUncensored = true
		} else {
			entry.hasCensored = true
		}
		st := strings.TrimSpace(w.Maker)
		if st == "" {
			st = strings.TrimSpace(w.Studio)
		}
		if st != "" {
			entry.studios[st]++
		}
	}

	out := make([]JavPrefixSummary, 0, len(byPref))
	for _, e := range byPref {
		type sc struct {
			name string
			cnt  int64
		}
		slist := make([]sc, 0, len(e.studios))
		for k, v := range e.studios {
			slist = append(slist, sc{k, v})
		}
		sort.Slice(slist, func(i, j int) bool {
			if slist[i].cnt != slist[j].cnt {
				return slist[i].cnt > slist[j].cnt
			}
			return slist[i].name < slist[j].name
		})
		studioNames := make([]string, 0, len(slist))
		for _, item := range slist {
			studioNames = append(studioNames, item.name)
		}
		censor := "censored"
		if e.hasUncensored && e.hasCensored {
			censor = "mixed"
		} else if e.hasUncensored {
			censor = "uncensored"
		}
		out = append(out, JavPrefixSummary{
			Prefix:       e.prefix,
			Studios:      studioNames,
			StudioName:   strings.Join(studioNames, "、"),
			CensorMode:   censor,
			WorkCount:    e.count,
			SampleWorkID: e.sampleWorkID,
			SampleCode:   e.sampleCode,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].WorkCount != out[j].WorkCount {
			return out[i].WorkCount > out[j].WorkCount
		}
		return out[i].Prefix < out[j].Prefix
	})
	return out, nil
}

// ListTagFacets 分色分类标签汇总（绿色自定义标签 + 橙色分组刮削标签）
func (s *JavCatalogService) ListTagFacets(ctx context.Context, allowedLibs []string, libraryID string) ([]JavTagFacetItem, error) {
	out := []JavTagFacetItem{}

	// 1. 用户自定义标签
	var userTags []model.JavUserTag
	_ = s.db.WithContext(ctx).Order("name ASC").Find(&userTags).Error
	utCounts := map[string]int64{}
	if len(userTags) > 0 {
		var rows []struct {
			TagID string
			Cnt   int64
		}
		cq := s.db.WithContext(ctx).Table("jav_work_user_tags wut").
			Select("wut.tag_id, COUNT(DISTINCT wut.work_id) AS cnt").
			Joins("JOIN jav_works w ON w.id = wut.work_id")
		cq = s.applyLibraryScope(cq, "w", allowedLibs, libraryID)
		_ = cq.Group("wut.tag_id").Scan(&rows).Error
		for _, r := range rows {
			utCounts[r.TagID] = r.Cnt
		}
		for _, ut := range userTags {
			cat := ut.Category
			if cat == "" {
				cat = "自定义标签"
			}
			out = append(out, JavTagFacetItem{
				ID:       ut.ID,
				Name:     ut.Name,
				Category: cat,
				Kind:     "custom",
				Count:    utCounts[ut.ID],
			})
		}
	}

	// 2. 刮削标签（从授权库 JavWork.Genres 展开并分类）
	var genreStrings []string
	_ = s.applyLibraryScope(s.db.WithContext(ctx).Model(&model.JavWork{}), "jav_works", allowedLibs, libraryID).
		Where("genres <> '' AND EXISTS (SELECT 1 FROM jav_work_files wf JOIN media m ON m.id = wf.media_id WHERE wf.work_id = jav_works.id AND m.deleted_at IS NULL AND wf.ignored = 0)").
		Pluck("genres", &genreStrings).Error
	counts := map[string]int64{}
	for _, gs := range genreStrings {
		seen := map[string]bool{}
		for _, g := range strings.Split(gs, ",") {
			g = strings.TrimSpace(g)
			if g != "" && !seen[g] {
				seen[g] = true
				counts[g]++
			}
		}
	}
	scraped := make([]JavTagFacetItem, 0, len(counts))
	for name, cnt := range counts {
		scraped = append(scraped, JavTagFacetItem{
			ID:       "scraped:" + name,
			Name:     name,
			Category: classifyScrapedTag(name),
			Kind:     "scraped",
			Count:    cnt,
		})
	}
	sort.Slice(scraped, func(i, j int) bool {
		if scraped[i].Count != scraped[j].Count {
			return scraped[i].Count > scraped[j].Count
		}
		return scraped[i].Name < scraped[j].Name
	})
	out = append(out, scraped...)
	return out, nil
}

// SetWorkPreference 保存当前用户对某作品的喜爱度评分 (0 / 0.5~5.0) 与收藏分组
func (s *JavCatalogService) SetWorkPreference(ctx context.Context, userID, workID string, rating float64, group string) (*model.JavWorkPreference, error) {
	if userID == "" || workID == "" {
		return nil, errors.New("参数无效")
	}
	// 对齐 0.5 步进，限制 [0, 5]
	rating = math.Round(rating*2) / 2
	if rating < 0 {
		rating = 0
	}
	if rating > 5 {
		rating = 5
	}
	var pref model.JavWorkPreference
	err := s.db.WithContext(ctx).Where("user_id = ? AND work_id = ?", userID, workID).First(&pref).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		pref = model.JavWorkPreference{
			UserID:         userID,
			WorkID:         workID,
			FavoriteRating: rating,
			FavoriteGroup:  strings.TrimSpace(group),
		}
		if err := s.db.WithContext(ctx).Create(&pref).Error; err != nil {
			return nil, err
		}
		return &pref, nil
	} else if err != nil {
		return nil, err
	}
	pref.FavoriteRating = rating
	if group != "" || rating == 0 {
		pref.FavoriteGroup = strings.TrimSpace(group)
	}
	if err := s.db.WithContext(ctx).Save(&pref).Error; err != nil {
		return nil, err
	}
	return &pref, nil
}

// SetEntityPreference 保存当前用户对女优/片商/系列的收藏状态
func (s *JavCatalogService) SetEntityPreference(ctx context.Context, userID, entityType, entityKey string, isFav bool) error {
	entityType = strings.ToLower(strings.TrimSpace(entityType))
	entityKey = strings.TrimSpace(entityKey)
	if userID == "" || entityKey == "" || (entityType != "idol" && entityType != "studio" && entityType != "series") {
		return errors.New("实体收藏参数无效")
	}
	var pref model.JavEntityPreference
	err := s.db.WithContext(ctx).Where("user_id = ? AND entity_type = ? AND entity_key = ?", userID, entityType, entityKey).First(&pref).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		pref = model.JavEntityPreference{UserID: userID, EntityType: entityType, EntityKey: entityKey, IsFavorite: isFav}
		return s.db.WithContext(ctx).Create(&pref).Error
	} else if err != nil {
		return err
	}
	return s.db.WithContext(ctx).Model(&pref).Update("is_favorite", isFav).Error
}

// CreateUserTag 创建用户自定义标签
func (s *JavCatalogService) CreateUserTag(ctx context.Context, userID, name, category string) (*model.JavUserTag, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("标签名称不能为空")
	}
	if strings.TrimSpace(category) == "" {
		category = "自定义标签"
	}
	var existing model.JavUserTag
	if s.db.WithContext(ctx).Where("name = ?", name).First(&existing).Error == nil {
		return &existing, nil
	}
	tag := &model.JavUserTag{Name: name, Category: strings.TrimSpace(category), CreatedBy: userID}
	if err := s.db.WithContext(ctx).Create(tag).Error; err != nil {
		return nil, err
	}
	return tag, nil
}

// SetWorkUserTags 批量设置作品关联的用户自定义标签
func (s *JavCatalogService) SetWorkUserTags(ctx context.Context, workID string, tagIDs []string) ([]JavUserTagRef, error) {
	if workID == "" {
		return nil, errors.New("work_id 不能为空")
	}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("work_id = ?", workID).Delete(&model.JavWorkUserTag{}).Error; err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, tid := range tagIDs {
			tid = strings.TrimSpace(tid)
			if tid == "" || seen[tid] {
				continue
			}
			seen[tid] = true
			if err := tx.Create(&model.JavWorkUserTag{WorkID: workID, TagID: tid}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	refs := []JavUserTagRef{}
	_ = s.db.WithContext(ctx).Table("jav_work_user_tags wut").
		Select("ut.id, ut.name, ut.category").
		Joins("JOIN jav_user_tags ut ON ut.id = wut.tag_id").
		Where("wut.work_id = ?", workID).
		Order("ut.name ASC").
		Scan(&refs).Error
	return refs, nil
}

// UpdateWorkMeta 管理员快速编辑作品元数据（支持修改标题/中文译名/片商/系列/发行日/时长/有码无码/标签/封面裁剪位置）
func (s *JavCatalogService) UpdateWorkMeta(ctx context.Context, workID string, in JavWorkQuickEditInput, assets *JavAssetService) (*model.JavWork, error) {
	var work model.JavWork
	if err := s.db.WithContext(ctx).First(&work, "id = ?", workID).Error; err != nil {
		return nil, err
	}
	updates := map[string]any{}
	mediaUpdates := map[string]any{}
	if in.Title != nil {
		v := strings.TrimSpace(*in.Title)
		updates["title"] = v
		mediaUpdates["title"] = v
	}
	if in.TranslatedTitle != nil {
		updates["translated_title"] = strings.TrimSpace(*in.TranslatedTitle)
	}
	if in.Maker != nil {
		v := strings.TrimSpace(*in.Maker)
		updates["maker"] = v
		updates["studio"] = v
		mediaUpdates["maker"] = v
		mediaUpdates["studio"] = v
	}
	if in.Studio != nil && in.Maker == nil {
		v := strings.TrimSpace(*in.Studio)
		updates["studio"] = v
		mediaUpdates["studio"] = v
	}
	if in.SeriesName != nil {
		updates["series_name"] = strings.TrimSpace(*in.SeriesName)
	}
	if in.ReleaseDate != nil {
		v := strings.TrimSpace(*in.ReleaseDate)
		updates["release_date"] = v
		mediaUpdates["release_date"] = v
		mediaUpdates["premiered"] = v
		if len(v) >= 4 {
			if y, err := time.Parse("2006", v[:4]); err == nil {
				updates["year"] = y.Year()
				mediaUpdates["year"] = y.Year()
			}
		}
	}
	if in.Duration != nil && *in.Duration >= 0 {
		updates["duration"] = *in.Duration
		mediaUpdates["runtime"] = *in.Duration
	}
	if in.IsUncensored != nil {
		updates["is_uncensored"] = *in.IsUncensored
	}
	if in.Genres != nil {
		v := strings.TrimSpace(*in.Genres)
		updates["genres"] = v
		mediaUpdates["genres"] = v
	}
	if len(updates) > 0 {
		updates["revision"] = work.Revision + 1
		if err := s.db.WithContext(ctx).Model(&work).Updates(updates).Error; err != nil {
			return nil, err
		}
		if len(mediaUpdates) > 0 {
			var mediaIDs []string
			_ = s.db.WithContext(ctx).Model(&model.JavWorkFile{}).Where("work_id = ?", work.ID).Pluck("media_id", &mediaIDs).Error
			if len(mediaIDs) > 0 {
				_ = s.db.WithContext(ctx).Model(&model.Media{}).Where("id IN ?", mediaIDs).Updates(mediaUpdates).Error
			}
		}
	}
	if (in.CoverMode != nil || in.CropOffsetX != nil) && assets != nil {
		mode := work.CoverMode
		if in.CoverMode != nil {
			mode = *in.CoverMode
		}
		if updated, err := assets.UpdateCoverMode(ctx, workID, mode, in.CropOffsetX); err == nil {
			return updated, nil
		}
	}
	_ = s.db.WithContext(ctx).First(&work, "id = ?", workID).Error
	return &work, nil
}
