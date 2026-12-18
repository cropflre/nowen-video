package service

import (
	"sort"
	"strings"

	"github.com/nowen-video/nowen-video/internal/repository"
)

// PopulateLibraryCollectionGenres decorates only this page using visible films
// in each card's own library. Versions of a film get one vote per tag.
func (s *CollectionService) PopulateLibraryCollectionGenres(rows []repository.LibraryCollection, libraryID string) error {
	if len(rows) == 0 {
		return nil
	}
	type pair struct{ library, collection string }
	type genre struct {
		label string
		films map[string]struct{}
	}
	wanted := make(map[pair]map[string]*genre, len(rows))
	seenIDs := make(map[string]bool, len(rows))
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		wanted[pair{row.LibraryID, row.ID}] = make(map[string]*genre)
		if !seenIDs[row.ID] {
			seenIDs[row.ID] = true
			ids = append(ids, row.ID)
		}
	}
	members, err := s.collRepo.ForLibrary(libraryID).ListLibraryGenreMetadata(ids)
	if err != nil {
		return err
	}
	for _, m := range members {
		bucket, ok := wanted[pair{m.LibraryID, m.CollectionID}]
		if !ok {
			continue
		}
		work := m.WorkKey
		if work == "" {
			work = m.VersionGroup
		}
		if work == "" {
			work = m.ID
		}
		for _, raw := range strings.Split(m.Genres, ",") {
			label := strings.TrimSpace(raw)
			if label == "" {
				continue
			}
			key := strings.ToLower(label)
			entry := bucket[key]
			if entry == nil {
				entry = &genre{label: label, films: make(map[string]struct{})}
				bucket[key] = entry
			} else if label < entry.label {
				entry.label = label
			}
			entry.films[work] = struct{}{}
		}
	}
	for i := range rows {
		bucket := wanted[pair{rows[i].LibraryID, rows[i].ID}]
		keys := make([]string, 0, len(bucket))
		for key := range bucket {
			keys = append(keys, key)
		}
		sort.Slice(keys, func(i, j int) bool {
			a, b := len(bucket[keys[i]].films), len(bucket[keys[j]].films)
			if a != b {
				return a > b
			}
			return keys[i] < keys[j]
		})
		rows[i].Genres = make([]string, 0, len(keys))
		for _, key := range keys {
			rows[i].Genres = append(rows[i].Genres, bucket[key].label)
		}
	}
	return nil
}
