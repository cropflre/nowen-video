package service

import (
	"reflect"
	"testing"

	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
)

func TestLibraryCollectionBrowseKeepsScopesAndLocalizedSearch(t *testing.T) {
	e := newSeriesEnv(t)
	for _, coll := range []model.MovieCollection{
		{ID: "shared", Name: "月のポニー", AutoMatched: true},
		{ID: "separate", Name: "月のポニー", Source: model.CollectionSourceManual},
		{ID: "below-threshold", Name: "Tiny Series", Source: model.CollectionSourceTMDb},
	} {
		if err := e.db.Create(&coll).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range []struct {
		id, library, title, aliases, collection, work string
	}{
		{"a1", "libA", "月のポニー Vol.1 旅立ち", "月光小马 第1话：启程 / 月のポニー Vol.1 / Moon Pony", "shared", "one"},
		{"a1-other-version", "libA", "月のポニー Vol.1 旅立ち", "月光小马 第1话：启程 / 月のポニー Vol.1 / Moon Pony", "shared", "one"},
		{"a2", "libA", "月のポニー Vol.2 おかえり", "月光小马 第2话 归来 / 月のポニー Vol.2 / Moon Pony", "shared", "two"},
		{"b1", "libB", "月のポニー Vol.1 旅立ち", "夜空小马 第1话：启程 / 月のポニー Vol.1", "shared", "one"},
		{"b2", "libB", "月のポニー Vol.2 おかえり", "夜空小马 第2话 归来 / 月のポニー Vol.2", "shared", "two"},
		{"standalone", "libB", "Standalone film", "", "separate", ""},
		{"tiny", "libA", "Tiny film", "", "below-threshold", ""},
		{"orphan", "missing", "Orphan film", "", "separate", ""},
	} {
		e.movie(m.id, m.library, m.title, 0)
		if err := e.db.Model(&model.Media{}).Where("id = ?", m.id).Updates(map[string]any{
			"orig_title": m.aliases, "collection_id": m.collection, "work_key": m.work,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}

	var pairs []string
	for page := 1; page <= 3; page++ {
		rows, total, err := e.svc.ListLibraryCollections(page, 1, "", "", 0, 0, "", "zh-CN")
		if err != nil || total != 3 || len(rows) != 1 {
			t.Fatalf("page %d: total=%d rows=%+v err=%v", page, total, rows, err)
		}
		r := rows[0]
		pairs = append(pairs, r.LibraryID+"/"+r.ID)
		if r.LibraryID == "libA" && (r.MediaCount != 2 || r.FileCount != 3 || r.NameZh != "月光小马") {
			t.Fatalf("incorrect scoped counts or alias: %+v", r)
		}
	}
	if want := []string{"libB/separate", "libA/shared", "libB/shared"}; !reflect.DeepEqual(pairs, want) {
		t.Fatalf("pagination/pairs: %v, want %v", pairs, want)
	}

	rows, total, err := e.svc.ListLibraryCollections(1, 1, "", " 月光小马 ", 0, 0, "", "zh-CN")
	if err != nil || total != 1 || len(rows) != 1 || rows[0].LibraryID != "libA" {
		t.Fatalf("localized search: total=%d rows=%+v err=%v", total, rows, err)
	}
	rows, total, err = e.svc.ListLibraryCollections(2, 1, "libB", "月のポニー", 0, 0, "", "zh-CN")
	if err != nil || total != 2 || len(rows) != 1 || rows[0].LibraryID != "libB" {
		t.Fatalf("scoped original search: total=%d rows=%+v err=%v", total, rows, err)
	}
	if err := e.db.Model(&model.Media{}).Where("id = ?", "a1").Update("year", 2025).Error; err != nil {
		t.Fatal(err)
	}
	rows, total, err = e.svc.ListLibraryCollections(1, 24, "libA", "月光小马", 2020, 2, "", "zh-CN")
	if err != nil || total != 1 || len(rows) != 1 || rows[0].MediaCount != 2 || rows[0].FileCount != 3 {
		t.Fatalf("filters must match before paging but keep whole-collection counts: total=%d rows=%+v err=%v", total, rows, err)
	}
	for _, f := range [][2]int{{2010, 2}, {2020, 3}} {
		if rows, total, err := e.svc.ListLibraryCollections(1, 24, "libA", "", f[0], f[1], "", "zh-CN"); err != nil || total != 0 || len(rows) != 0 {
			t.Fatalf("no film in range or not enough distinct films: filters=%v total=%d rows=%+v err=%v", f, total, rows, err)
		}
	}

	if err := e.db.Model(&model.Media{}).Where("id = ?", "b1").Update("rating", 9).Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ order, library, id string }{
		{"rating_desc", "libB", "shared"},
		{"year_desc", "libA", "shared"},
		{"title_asc", "libB", "shared"},
		{"title_desc", "libA", "shared"},
	} {
		rows, total, err := e.svc.ListLibraryCollections(1, 1, "", "", 0, 0, tc.order, "zh-CN")
		if err != nil || total != 3 || len(rows) != 1 || rows[0].LibraryID != tc.library || rows[0].ID != tc.id {
			t.Fatalf("sort %s before pagination: total=%d rows=%+v err=%v", tc.order, total, rows, err)
		}
	}

	for id, genres := range map[string]string{
		"a1": "动作, Adventures, Minor", "a1-other-version": "动作,Minor", "a2": "动作, adventures, 剧情",
		"b1": "悬疑", "b2": "悬疑, 只在乙库",
	} {
		if err := e.db.Model(&model.Media{}).Where("id = ?", id).Update("genres", genres).Error; err != nil {
			t.Fatal(err)
		}
	}
	tagged, _, err := e.svc.ListLibraryCollections(1, 24, "", "", 0, 0, "", "zh-CN")
	if err != nil || e.svc.PopulateLibraryCollectionGenres(tagged, "") != nil {
		t.Fatalf("load tags: %v", err)
	}
	wantGenres := map[string][]string{
		"libA/shared": {"Adventures", "动作", "Minor", "剧情"},
		"libB/shared": {"悬疑", "只在乙库"},
	}
	for _, row := range tagged {
		key := row.LibraryID + "/" + row.ID
		if want, ok := wantGenres[key]; ok && !reflect.DeepEqual(row.Genres, want) {
			t.Fatalf("%s: got tags %v, want %v", key, row.Genres, want)
		}
		if key == "libB/separate" && len(row.Genres) != 0 {
			t.Fatalf("untagged collection should remain untagged: %v", row.Genres)
		}
	}

	viewer := e.svc.ForCatalog(repository.NewLibraryCatalog(e.db, []string{"libB"}))
	if rows, total, err := viewer.ListLibraryCollections(1, 24, "", "月光小马", 0, 0, "", "zh-CN"); err != nil || total != 0 || len(rows) != 0 {
		t.Fatalf("hidden aliases may not match: total=%d rows=%+v err=%v", total, rows, err)
	}
	if rows, total, err := viewer.ListLibraryCollections(1, 24, "libA", "", 0, 0, "", "zh-CN"); err != nil || total != 0 || len(rows) != 0 {
		t.Fatalf("hidden library may not match: total=%d rows=%+v err=%v", total, rows, err)
	}
}
