package service

import (
	"testing"

	"github.com/nowen-video/nowen-video/internal/model"
)

func TestApplyAdultMetadataFields_4KGenreFollowsLocalResolution(t *testing.T) {
	meta := &AdultMetadata{
		Code:   "SONE-822",
		Title:  "SONE-822 Sample",
		Genres: []string{"4K", "DMM獨家", "出軌"},
	}

	media1080 := &model.Media{
		ID:         "m-1080",
		Resolution: "1080p",
	}
	ApplyAdultMetadataFields(media1080, meta, "replace")
	if media1080.Genres != "DMM獨家,出軌" {
		t.Fatalf("1080p media genres = %q, want %q", media1080.Genres, "DMM獨家,出軌")
	}

	media4K := &model.Media{
		ID:         "m-4k",
		Resolution: "4K",
	}
	ApplyAdultMetadataFields(media4K, meta, "replace")
	if media4K.Genres != "4K,DMM獨家,出軌" {
		t.Fatalf("4K media genres = %q, want %q", media4K.Genres, "4K,DMM獨家,出軌")
	}
}
