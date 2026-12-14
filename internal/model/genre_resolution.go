package model

import (
	"strconv"
	"strings"

	"gorm.io/gorm"
)

// IsResolution4K 判断本地媒体探测分辨率是否为 4K（2160p）。
// 仅当明确识别为 4K / 2160p 时返回 true；空值或 1080p/2K/720p 等均返回 false。
func IsResolution4K(resolution string) bool {
	res := strings.ToLower(strings.TrimSpace(resolution))
	if res == "" {
		return false
	}
	if res == "4k" || strings.Contains(res, "4k") || strings.Contains(res, "2160") {
		return true
	}
	if strings.HasSuffix(res, "p") {
		if h, err := strconv.Atoi(strings.TrimSuffix(res, "p")); err == nil && h >= 2160 && h < 4320 {
			return true
		}
	}
	return false
}

// Is4KGenreTag 判断单个分类/标签文本是否为“4K”标签（兼容大小写与全角字符）。
func Is4KGenreTag(tag string) bool {
	normalized := strings.TrimSpace(tag)
	if normalized == "" {
		return false
	}
	replacer := strings.NewReplacer("４", "4", "Ｋ", "k", "ｋ", "k")
	return strings.ToLower(replacer.Replace(normalized)) == "4k"
}

// FilterGenresByResolution 仅在本地分辨率为 4K 时保留标签列表中的 4K 标签。
func FilterGenresByResolution(genres []string, resolution string) []string {
	if len(genres) == 0 {
		return genres
	}
	allow4K := IsResolution4K(resolution)
	out := make([]string, 0, len(genres))
	for _, raw := range genres {
		g := strings.TrimSpace(raw)
		if g == "" {
			continue
		}
		if !allow4K && Is4KGenreTag(g) {
			continue
		}
		out = append(out, g)
	}
	return out
}

// FilterGenreStringByResolution 过滤逗号分隔的 genres/tags 字符串：
// 当本地分辨率不为 4K 时移除其中的 4K 标签。
func FilterGenreStringByResolution(raw string, resolution string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	if IsResolution4K(resolution) {
		return raw
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	changed := false
	for _, part := range parts {
		g := strings.TrimSpace(part)
		if g == "" {
			continue
		}
		if Is4KGenreTag(g) {
			changed = true
			continue
		}
		out = append(out, g)
	}
	if !changed {
		return raw
	}
	return strings.Join(out, ",")
}

// CleanupMismatched4KGenres 幂等清理存量数据中本地分辨率非 4K 却带有 4K 标签的记录。
func CleanupMismatched4KGenres(db *gorm.DB) {
	if db == nil {
		return
	}

	if !db.Migrator().HasTable(&Library{}) {
		return
	}
	codeLibraries := db.Model(&Library{}).Select("id").Where("LOWER(content_mode) = ?", "jav")
	likeClause := "LOWER(genres) LIKE '%4k%' OR genres LIKE '%４Ｋ%' OR genres LIKE '%４ｋ%' OR LOWER(tags) LIKE '%4k%' OR tags LIKE '%４Ｋ%' OR tags LIKE '%４ｋ%'"

	if db.Migrator().HasTable(&Media{}) {
		type mediaRow struct {
			ID         string
			Resolution string
			Genres     string
			Tags       string
		}
		var rows []mediaRow
		if err := db.Model(&Media{}).
			Select("id, resolution, genres, tags").
			Where("library_id IN (?)", codeLibraries).
			Where(likeClause).
			Find(&rows).Error; err == nil {
			for _, row := range rows {
				if IsResolution4K(row.Resolution) {
					continue
				}
				newGenres := FilterGenreStringByResolution(row.Genres, row.Resolution)
				newTags := FilterGenreStringByResolution(row.Tags, row.Resolution)
				if newGenres == row.Genres && newTags == row.Tags {
					continue
				}
				_ = db.Model(&Media{}).
					Where("id = ?", row.ID).
					Updates(map[string]any{
						"genres": newGenres,
						"tags":   newTags,
					}).Error
			}
		}
	}

	if db.Migrator().HasTable(&JavWork{}) && db.Migrator().HasTable(&JavWorkFile{}) {
		type workRow struct {
			ID     string
			Genres string
			Tags   string
		}
		var works []workRow
		if err := db.Model(&JavWork{}).
			Select("id, genres, tags").
			Where("library_id IN (?)", codeLibraries).
			Where(likeClause).
			Find(&works).Error; err == nil {
			for _, w := range works {
				var resolutions []string
				_ = db.Table("jav_work_files wf").
					Select("m.resolution").
					Joins("JOIN media m ON m.id = wf.media_id").
					Where("wf.work_id = ?", w.ID).
					Pluck("m.resolution", &resolutions).Error

				has4K := false
				for _, res := range resolutions {
					if IsResolution4K(res) {
						has4K = true
						break
					}
				}
				if has4K {
					continue
				}
				newGenres := FilterGenreStringByResolution(w.Genres, "")
				newTags := FilterGenreStringByResolution(w.Tags, "")
				if newGenres == w.Genres && newTags == w.Tags {
					continue
				}
				_ = db.Model(&JavWork{}).
					Where("id = ?", w.ID).
					Updates(map[string]any{
						"genres": newGenres,
						"tags":   newTags,
					}).Error
			}
		}
	}
}
