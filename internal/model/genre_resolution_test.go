package model

import (
	"reflect"
	"testing"
)

func TestIsResolution4K(t *testing.T) {
	cases := []struct {
		res  string
		want bool
	}{
		{"4K", true},
		{"4k", true},
		{"2160p", true},
		{"3840x2160", true},
		{"1080p", false},
		{"2K", false},
		{"720p", false},
		{"480p", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := IsResolution4K(tc.res); got != tc.want {
			t.Errorf("IsResolution4K(%q) = %v, want %v", tc.res, got, tc.want)
		}
	}
}

func TestFilterGenresByResolution(t *testing.T) {
	input := []string{"4K", "DMM獨家", "４Ｋ", "出軌", "4k", "高畫質"}

	got1080 := FilterGenresByResolution(input, "1080p")
	want1080 := []string{"DMM獨家", "出軌", "高畫質"}
	if !reflect.DeepEqual(got1080, want1080) {
		t.Fatalf("1080p genres = %v, want %v", got1080, want1080)
	}

	gotEmpty := FilterGenresByResolution(input, "")
	if !reflect.DeepEqual(gotEmpty, want1080) {
		t.Fatalf("empty resolution genres = %v, want %v", gotEmpty, want1080)
	}

	got4K := FilterGenresByResolution(input, "4K")
	if !reflect.DeepEqual(got4K, input) {
		t.Fatalf("4K genres = %v, want %v", got4K, input)
	}
}

func TestFilterGenreStringByResolution(t *testing.T) {
	raw := "4K,DMM獨家,出軌,高畫質"
	if got := FilterGenreStringByResolution(raw, "1080p"); got != "DMM獨家,出軌,高畫質" {
		t.Fatalf("1080p filtered = %q", got)
	}
	if got := FilterGenreStringByResolution(raw, "4K"); got != raw {
		t.Fatalf("4K filtered = %q, want %q", got, raw)
	}
	if got := FilterGenreStringByResolution("DMM獨家,出軌", "1080p"); got != "DMM獨家,出軌" {
		t.Fatalf("no-4k filtered = %q", got)
	}
}

func TestCleanupMismatched4KGenres(t *testing.T) {
	db := openProfileDB(t, t.TempDir()+"/cleanup-4k.db")
	defer closeProfileDB(t, db)
	if err := AutoMigrateLite(db, false); err != nil {
		t.Fatalf("AutoMigrateLite: %v", err)
	}
	if err := db.Create(&Library{ID: "lib-1", Name: "Test", Path: "/media", Type: "movie", ContentMode: "jav"}).Error; err != nil {
		t.Fatalf("create library: %v", err)
	}
	if err := db.Create(&MovieCollection{ID: "col-1", Name: "Test Collection"}).Error; err != nil {
		t.Fatalf("create collection: %v", err)
	}
	if err := db.Create(&Series{ID: "ser-1", LibraryID: "lib-1", Title: "Test Series", FolderPath: "/media/s"}).Error; err != nil {
		t.Fatalf("create series: %v", err)
	}

	m1080 := Media{
		ID:           "m-1080",
		LibraryID:    "lib-1",
		CollectionID: "col-1",
		SeriesID:     "ser-1",
		Title:        "SONE-822",
		FilePath:     "/media/SONE-822.mp4",
		Resolution:   "1080p",
		Genres:       "4K,DMM獨家,出軌",
		Tags:         "4K,中字",
	}
	m4K := Media{
		ID:           "m-4k",
		LibraryID:    "lib-1",
		CollectionID: "col-1",
		SeriesID:     "ser-1",
		Title:        "SONE-999",
		FilePath:     "/media/SONE-999.mp4",
		Resolution:   "4K",
		Genres:       "4K,DMM獨家",
		Tags:         "4K",
	}
	if err := db.Create(&m1080).Error; err != nil {
		t.Fatalf("create m1080: %v", err)
	}
	if err := db.Create(&m4K).Error; err != nil {
		t.Fatalf("create m4k: %v", err)
	}

	work1080 := JavWork{
		ID:            "w-1080",
		LibraryID:     "lib-1",
		CodeType:      "standard",
		CanonicalCode: "SONE-822",
		Genres:        "4K,DMM獨家",
		Tags:          "4K",
	}
	work4K := JavWork{
		ID:            "w-4k",
		LibraryID:     "lib-1",
		CodeType:      "standard",
		CanonicalCode: "SONE-999",
		Genres:        "4K,DMM獨家",
		Tags:          "4K",
	}
	if err := db.Create(&work1080).Error; err != nil {
		t.Fatalf("create work1080: %v", err)
	}
	if err := db.Create(&work4K).Error; err != nil {
		t.Fatalf("create work4k: %v", err)
	}
	if err := db.Create(&JavWorkFile{ID: "wf-1", WorkID: work1080.ID, LibraryID: "lib-1", MediaID: m1080.ID}).Error; err != nil {
		t.Fatalf("create wf-1: %v", err)
	}
	if err := db.Create(&JavWorkFile{ID: "wf-2", WorkID: work4K.ID, LibraryID: "lib-1", MediaID: m4K.ID}).Error; err != nil {
		t.Fatalf("create wf-2: %v", err)
	}

	if err := db.Create(&Library{ID: "normal", Name: "Movies", Path: "/movies", Type: "movie"}).Error; err != nil {
		t.Fatal(err)
	}
	ordinary := m1080
	ordinary.ID, ordinary.LibraryID, ordinary.FilePath = "normal-film", "normal", "/movies/film.mp4"
	if err := db.Create(&ordinary).Error; err != nil {
		t.Fatal(err)
	}

	CleanupMismatched4KGenres(db)

	var saved Media
	if err := db.First(&saved, "id = ?", ordinary.ID).Error; err != nil || saved.Genres != ordinary.Genres || saved.Tags != ordinary.Tags {
		t.Fatalf("standard library tags changed: %+v, err: %v", saved, err)
	}

	var got1080, got4K Media
	db.First(&got1080, "id = ?", m1080.ID)
	db.First(&got4K, "id = ?", m4K.ID)
	if got1080.Genres != "DMM獨家,出軌" || got1080.Tags != "中字" {
		t.Fatalf("m1080 after cleanup = genres:%q tags:%q", got1080.Genres, got1080.Tags)
	}
	if got4K.Genres != "4K,DMM獨家" || got4K.Tags != "4K" {
		t.Fatalf("m4k after cleanup = genres:%q tags:%q", got4K.Genres, got4K.Tags)
	}

	var gotWork1080, gotWork4K JavWork
	db.First(&gotWork1080, "id = ?", work1080.ID)
	db.First(&gotWork4K, "id = ?", work4K.ID)
	if gotWork1080.Genres != "DMM獨家" || gotWork1080.Tags != "" {
		t.Fatalf("work1080 after cleanup = genres:%q tags:%q", gotWork1080.Genres, gotWork1080.Tags)
	}
	if gotWork4K.Genres != "4K,DMM獨家" || gotWork4K.Tags != "4K" {
		t.Fatalf("work4k after cleanup = genres:%q tags:%q", gotWork4K.Genres, gotWork4K.Tags)
	}
}
