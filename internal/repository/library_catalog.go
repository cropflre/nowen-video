package repository

import (
	"github.com/nowen-video/nowen-video/internal/model"
	"gorm.io/gorm"
)

// LibraryCatalog contains request-local read repositories. A non-nil catalog
// always enforces the allowlist, including when it contains no valid IDs.
type LibraryCatalog struct {
	LibraryIDs  []string
	Libraries   *LibraryRepo
	Media       *MediaRepo
	Series      *SeriesRepo
	History     *WatchHistoryRepo
	Favorites   *FavoriteRepo
	Bookmarks   *BookmarkRepo
	Playlists   *PlaylistRepo
	Collections *MovieCollectionRepo
	Person      *PersonRepo
	MediaPerson *MediaPersonRepo
	Stats       *PlaybackStatsRepo
}

func NewLibraryCatalog(db *gorm.DB, ids []string) *LibraryCatalog {
	// Session clones the WHERE clauses for each query. Reusing an ordinary
	// chained DB here would carry limits and predicates into subsequent reads.
	allowed := db.Where("library_id IN ?", ids).Session(&gorm.Session{})
	// Cross-library merges can leave an episode pointing at a hidden show.
	// Keep that show's title out of preloads, search and recommendations.
	media := db.Where("library_id IN ?", ids).
		Where("series_id IS NULL OR series_id = '' OR series_id IN (?)", allowed.Model(&model.Series{}).Select("id")).
		Session(&gorm.Session{})
	refs := db.Where("media_id IN (?)", media.Model(&model.Media{}).Select("id")).Session(&gorm.Session{})
	// A merged show may contain episodes from multiple libraries. Replace
	// global season/episode counts everywhere the show is displayed.
	shows := allowed.Model(&model.Series{}).Omit("episode_count", "season_count")
	episodes := allowed.Model(&model.Media{}).Where("series_id = s.id").Session(&gorm.Session{})
	summary := db.Table("(?) AS s", shows).Select("s.*, (?) AS episode_count, (?) AS season_count",
		episodes.Select("COUNT(*)"), episodes.Select("COUNT(DISTINCT season_num)"))
	series := db.Table("(?) AS series", summary).Session(&gorm.Session{})
	credits := db.Where("media_id IN (?) OR (media_id = '' AND series_id IN (?))",
		media.Model(&model.Media{}).Select("id"), allowed.Model(&model.Series{}).Select("id")).Session(&gorm.Session{})
	people := db.Where("id IN (?)", credits.Model(&model.MediaPerson{}).Select("person_id")).Session(&gorm.Session{})
	return &LibraryCatalog{
		LibraryIDs:  ids,
		Libraries:   &LibraryRepo{db: db.Where("id IN ?", ids).Session(&gorm.Session{})},
		Media:       &MediaRepo{db: media},
		Series:      &SeriesRepo{db: series, visibleMedia: media},
		History:     &WatchHistoryRepo{db: refs, seriesSummary: summary},
		Favorites:   &FavoriteRepo{db: refs},
		Bookmarks:   &BookmarkRepo{db: refs},
		Playlists:   &PlaylistRepo{db: db, visibleMedia: media},
		Collections: &MovieCollectionRepo{db: db, visibleMedia: media},
		Person:      &PersonRepo{db: people},
		MediaPerson: &MediaPersonRepo{db: credits, visibleMedia: media, visibleSeries: series},
		Stats:       &PlaybackStatsRepo{db: refs, visibleMedia: media},
	}
}

// CanViewMedia and CanViewSeries check direct links without fetching metadata.
func (c *LibraryCatalog) CanViewMedia(id string) bool {
	var count int64
	return c.Media.db.Model(&model.Media{}).Where("id = ?", id).Count(&count).Error == nil && count == 1
}

func (c *LibraryCatalog) CanViewSeries(id string) bool {
	var count int64
	return c.Series.db.Model(&model.Series{}).Where("id = ?", id).Count(&count).Error == nil && count == 1
}
