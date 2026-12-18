package handler

import (
	"net/http"
	"strconv"
	"strings"
	"unicode"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/model"
)

type libraryHealthIssue string

const (
	healthYear       libraryHealthIssue = "missing_year"
	healthTitle      libraryHealthIssue = "missing_chinese_title"
	healthPoster     libraryHealthIssue = "missing_poster"
	healthMetadata   libraryHealthIssue = "incomplete_metadata"
	healthCollection libraryHealthIssue = "broken_collection"
)

var libraryHealthIssues = []libraryHealthIssue{healthYear, healthTitle, healthPoster, healthMetadata, healthCollection}

type libraryHealthItem struct {
	ID        string               `json:"id"`
	LibraryID string               `json:"library_id"`
	Kind      string               `json:"kind"`
	Title     string               `json:"title"`
	Year      int                  `json:"year"`
	Issues    []libraryHealthIssue `json:"issues"`
}

// Catalog-only and read-only: never traverse the library mount or call scrapers.
// Stream the narrow projection and retain only the requested page in memory.
func (h *AdminHandler) LibraryHealth(c *gin.Context) {
	issue := libraryHealthIssue(c.Query("issue"))
	if issue != "" {
		valid := false
		for _, candidate := range libraryHealthIssues {
			valid = valid || issue == candidate
		}
		if !valid {
			c.JSON(http.StatusBadRequest, gin.H{"error": "无效的体检项目"})
			return
		}
	}
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 || page > 1000000 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的页码"})
		return
	}
	const size = 20
	libraryID := strings.TrimSpace(c.Query("library_id"))
	db := h.db.WithContext(c.Request.Context())
	movies := db.Model(&model.Media{}).
		Where("coalesce(media.media_type, '') <> ?", "episode").
		Select(`media.id, media.library_id, 'movie' AS kind, coalesce(media.title,'') AS title,
coalesce(media.orig_title,'') AS original, coalesce(media.year,0) AS year,
coalesce(media.poster_path,'') AS poster, coalesce(media.scrape_status,'') AS status,
CASE WHEN coalesce(media.collection_id,'') <> '' AND NOT EXISTS (
 SELECT 1 FROM movie_collections mc WHERE mc.id = media.collection_id
) THEN 1 ELSE 0 END AS broken_collection`)
	shows := db.Model(&model.Series{}).Where("series.episode_count > 0").
		Select(`series.id, series.library_id, 'series' AS kind, coalesce(series.title,'') AS title,
coalesce(series.orig_title,'') AS original, coalesce(series.year,0) AS year,
coalesce(series.poster_path,'') AS poster, coalesce(series.scrape_status,'') AS status,
0 AS broken_collection`)
	if libraryID != "" {
		movies = movies.Where("media.library_id = ?", libraryID)
		shows = shows.Where("series.library_id = ?", libraryID)
	}
	rows, err := db.Table("(? UNION ALL ?) AS catalog", movies, shows).
		Select("id, library_id, kind, title, original, year, poster, status, broken_collection").
		Order("lower(title) ASC, kind ASC, id ASC").Rows()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "无法读取片库体检结果"})
		return
	}
	defer rows.Close()

	counts := make(map[libraryHealthIssue]int, len(libraryHealthIssues))
	for _, candidate := range libraryHealthIssues {
		counts[candidate] = 0
	}
	items := make([]libraryHealthItem, 0, size)
	total, checked, affected := 0, 0, 0
	offset := (page - 1) * size
	for rows.Next() {
		var item libraryHealthItem
		var original, poster, status string
		var broken bool
		if err := rows.Scan(&item.ID, &item.LibraryID, &item.Kind, &item.Title, &original, &item.Year, &poster, &status, &broken); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "无法读取片库体检结果"})
			return
		}
		checked++
		item.Title = strings.TrimSpace(item.Title)
		chineseTitle := libraryHealthChineseTitle(item.Title, original)
		status = strings.ToLower(strings.TrimSpace(status))
		flags := [...]bool{item.Year <= 0, chineseTitle == "", strings.TrimSpace(poster) == "",
			status == "" || status == "pending" || status == "partial" || status == "failed", broken}
		matches, hasIssues := false, false
		for i, flag := range flags {
			if !flag {
				continue
			}
			hasIssues = true
			key := libraryHealthIssues[i]
			counts[key]++
			matches = matches || issue == "" || issue == key
		}
		if hasIssues {
			affected++
		}
		if !matches {
			continue
		}
		total++
		if total <= offset || len(items) >= size {
			continue
		}
		if chineseTitle != "" {
			item.Title = chineseTitle
		}
		for i, flag := range flags {
			if flag {
				item.Issues = append(item.Issues, libraryHealthIssues[i])
			}
		}
		items = append(items, item)
	}
	if rows.Err() != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "无法读取片库体检结果"})
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"data": items, "total": total, "checked": checked,
		"affected": affected, "counts": counts, "page": page, "size": size})
}

// Use the same stored-alias heuristic as the Chinese title display. This is a
// review suggestion, not language detection or permission to invent a title.
func libraryHealthChineseTitle(title, aliases string) string {
	isCandidate := func(candidate string) bool {
		hasHan := false
		for _, r := range candidate {
			if unicode.In(r, unicode.Hiragana, unicode.Katakana, unicode.Hangul) || r >= 0xff66 && r <= 0xff9f {
				return false
			}
			hasHan = hasHan || unicode.Is(unicode.Han, r)
		}
		return hasHan
	}
	if isCandidate(title) {
		return title
	}
	for _, candidate := range strings.FieldsFunc(aliases, func(r rune) bool { return strings.ContainsRune("/／|｜", r) }) {
		if candidate = strings.TrimSpace(candidate); isCandidate(candidate) {
			return candidate
		}
	}
	return ""
}
