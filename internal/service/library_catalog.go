package service

import "github.com/nowen-video/nowen-video/internal/repository"

// Use the regular browse/search algorithms with request-scoped repositories.
// Never mutate shared services, copy MediaService's locks or share recommendation
// snapshots across changes to a user's library permissions.
func (s *MediaService) ForCatalog(c *repository.LibraryCatalog) *MediaService {
	if c == nil {
		return s
	}
	return NewMediaService(c.Media, c.Series, c.History, c.Favorites, s.libRepo, s.statsRepo, s.cfg, s.logger)
}

func (s *SeriesService) ForCatalog(c *repository.LibraryCatalog) *SeriesService {
	if c == nil {
		return s
	}
	return NewSeriesService(c.Series, c.Media, s.logger)
}

func (s *RecommendService) ForCatalog(c *repository.LibraryCatalog) *RecommendService {
	if c == nil {
		return s
	}
	scoped := NewRecommendService(c.Media, c.Series, c.History, c.Favorites, nil, s.logger)
	scoped.SetAIService(s.ai)
	return scoped
}

func (s *CollectionService) ForCatalog(c *repository.LibraryCatalog) *CollectionService {
	if c == nil {
		return s
	}
	return NewCollectionService(c.Collections, c.Media, s.logger)
}

func (s *PlaylistService) ForCatalog(c *repository.LibraryCatalog) *PlaylistService {
	if c == nil {
		return s
	}
	return NewPlaylistService(c.Playlists, s.logger)
}

func (s *BookmarkService) ForCatalog(c *repository.LibraryCatalog) *BookmarkService {
	if c == nil {
		return s
	}
	return NewBookmarkService(c.Bookmarks, c.Media, s.logger)
}

func (s *StatsService) ForCatalog(c *repository.LibraryCatalog) *StatsService {
	if c == nil {
		return s
	}
	return NewStatsService(c.Stats, c.Media, s.logger)
}
