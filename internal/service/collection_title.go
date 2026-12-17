package service

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/nowen-video/nowen-video/internal/matcher"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
)

func hasHanOnlyTitle(title string) bool {
	hasHan := false
	for _, r := range title {
		if unicode.IsOneOf([]*unicode.RangeTable{unicode.Hiragana, unicode.Katakana, unicode.Hangul}, r) || (r >= 0xFF66 && r <= 0xFF9F) {
			return false
		}
		hasHan = hasHan || unicode.Is(unicode.Han, r)
	}
	return hasHan
}

func collectionNeedsChineseName(c model.MovieCollection) bool {
	// 元数据系列的展示名来自刮削源/NFO，不从单部影片标题推断；仅旧版自动归组可推断
	return c.AutoMatched && !c.NameLocked && c.Source == model.CollectionSourceLegacy && !hasHanOnlyTitle(c.Name)
}

func titleParts(title string) []string {
	return strings.FieldsFunc(title, func(r rune) bool { return strings.ContainsRune("/／|｜", r) })
}

func seriesStem(title string) string {
	title = strings.TrimSpace(title)
	if base := matcher.ExtractBaseNameDeep(title); base != "" {
		return base
	}
	if base := matcher.ExtractSeriesBaseName(title); base != "" {
		return base
	}
	return title
}

// Infer a display name only when distinct films independently use the same
// Chinese series stem alongside the stored series name. Never change matching
// keys, invent translations, use a synopsis, or rename user-created groups.
func collectionChineseName(c model.MovieCollection, members []model.Media) string {
	if !collectionNeedsChineseName(c) {
		return ""
	}
	key := matcher.NormalizeForCompare(c.Name)
	if key == "" {
		return ""
	}
	var alias, aliasKey string
	films := make(map[string]struct{})
	sourceTitles := make(map[string]struct{})
	for _, m := range members {
		chineseTitles := map[string]string{}
		var sourceTitle string
		for _, name := range append(titleParts(m.Title), titleParts(m.OrigTitle)...) {
			stem := seriesStem(name)
			if !hasHanOnlyTitle(name) && (matcher.NormalizeForCompare(stem) == key || matcher.NormalizeForCompare(name) == key) {
				sourceTitle = matcher.NormalizeForCompare(name)
			}
			if hasHanOnlyTitle(name) {
				chineseTitles[matcher.NormalizeForCompare(stem)] = stem
			}
		}
		if sourceTitle == "" || len(chineseTitles) == 0 {
			continue
		}
		if len(chineseTitles) != 1 {
			return ""
		}
		for nameKey, name := range chineseTitles {
			if aliasKey != "" && nameKey != aliasKey {
				return ""
			}
			if alias == "" || name < alias {
				alias, aliasKey = name, nameKey
			}
		}
		// Require distinct full titles as well as distinct identities, so unknown versions cannot create consensus.
		filmKey := sourceTitle
		if m.TMDbID > 0 {
			filmKey = "tmdb:" + strconv.Itoa(m.TMDbID)
		} else if m.VersionGroup != "" {
			filmKey = "version:" + m.VersionGroup
		}
		films[filmKey] = struct{}{}
		sourceTitles[sourceTitle] = struct{}{}
	}
	if len(films) < 2 || len(sourceTitles) < 2 {
		return ""
	}
	return alias
}

// Numbered aliases from local animation metadata often include a per-episode
// subtitle. Only strip explicit numbering, never an arbitrary common prefix.
var numberedChineseAlias = regexp.MustCompile(`^(.*?)\s*(?:第\s*([0-9０-９一二三四五六七八九十百]+)\s*[话話集部篇季卷]|[[:space:]_.-]+(?:[Vv][Oo][Ll]\.?)?\s*([0-9０-９]+))(?:$|[[:space:][:punct:]：－～　].*)$`)

func numberedAliasChineseName(members []model.Media) string {
	type evidence struct {
		name     string
		episodes map[string]struct{}
		votes    map[string]struct{}
	}
	groups := map[string]*evidence{}
	unique := map[string]struct{}{}
	for _, m := range members {
		key := matcher.NormalizeForCompare(m.Title)
		if m.TMDbID > 0 {
			key = "tmdb:" + strconv.Itoa(m.TMDbID)
		} else if m.VersionGroup != "" {
			key = "version:" + m.VersionGroup
		}
		if key == "" {
			continue
		}
		unique[key] = struct{}{}
		for _, title := range append(titleParts(m.Title), titleParts(m.OrigTitle)...) {
			if !hasHanOnlyTitle(title) {
				continue
			}
			match := numberedChineseAlias.FindStringSubmatch(strings.TrimSpace(title))
			if match == nil {
				continue
			}
			name := strings.Trim(strings.TrimSpace(match[1]), " ·—–-_.：:　")
			nameKey := matcher.NormalizeForCompare(name)
			if len([]rune(nameKey)) < 2 || !hasHanOnlyTitle(name) {
				continue
			}
			group := groups[nameKey]
			if group == nil {
				group = &evidence{name: name, episodes: map[string]struct{}{}, votes: map[string]struct{}{}}
				groups[nameKey] = group
			}
			if name < group.name {
				group.name = name
			}
			episode := matcher.NormalizeForCompare(match[2] + match[3])
			episode = strings.TrimLeft(episode, "0")
			group.episodes[episode] = struct{}{}
			group.votes[key] = struct{}{}
		}
	}

	result := ""
	for _, group := range groups {
		// A pair of related titles inside an unrelated legacy group is not enough.
		if len(group.votes) < 2 || len(group.episodes) < 2 || 3*len(group.votes) < 2*len(unique) {
			continue
		}
		if result != "" {
			return ""
		}
		result = group.name
	}
	return result
}

func localizedCollectionName(c model.MovieCollection, members []model.Media) string {
	if !collectionNeedsChineseName(c) {
		return ""
	}
	if name := collectionChineseName(c, members); name != "" {
		return name
	}
	return numberedAliasChineseName(members)
}

func (s *CollectionService) localizeCollectionPage(repo *repository.MovieCollectionRepo, colls []model.MovieCollection) {
	ids := make([]string, 0, len(colls))
	for _, coll := range colls {
		if collectionNeedsChineseName(coll) {
			ids = append(ids, coll.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	members, err := repo.ListTitleMetadata(ids)
	if err != nil {
		s.logger.Debugw("collection title aliases unavailable", "error", err)
		return
	}
	byCollection := make(map[string][]model.Media, len(ids))
	for _, m := range members {
		byCollection[m.CollectionID] = append(byCollection[m.CollectionID], m)
	}
	for i := range colls {
		colls[i].NameZh = localizedCollectionName(colls[i], byCollection[colls[i].ID])
	}
}
