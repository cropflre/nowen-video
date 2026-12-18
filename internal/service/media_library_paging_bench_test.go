package service

import (
	"fmt"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func BenchmarkLibraryMixedPage10k(b *testing.B) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		b.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Media{}, &model.Series{}); err != nil {
		b.Fatal(err)
	}
	rows := make([]model.Media, 10000)
	overview := strings.Repeat("Example film description. ", 16)
	for i := range rows {
		id := fmt.Sprintf("film-%05d", i)
		rows[i] = model.Media{ID: id, Title: id, LibraryID: "sample", FilePath: "/" + id, MediaType: "movie", Genres: "Drama,Adventure", Country: "HK", Year: 1980 + i%45, Rating: 7.5, Overview: overview}
	}
	if err := db.CreateInBatches(&rows, 15).Error; err != nil {
		b.Fatal(err)
	}
	repos := repository.NewRepositories(db)
	service := NewMediaService(repos.Media, repos.Series, nil, nil, nil, nil, nil, zap.NewNop().Sugar())
	for _, c := range []struct{ name, lib string }{{"full_rows", ""}, {"sqlite_page", "sample"}} {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				page, err := service.ListMixedFiltered(25, 30, MixedListFilter{LibraryID: c.lib, Sort: "year", Order: "asc", Genres: "Drama,Adventure", IncludeFacets: c.lib != ""})
				if err != nil || page.Total != 10000 || len(page.Items) != 30 {
					b.Fatalf("unexpected result: %v %v", page, err)
				}
			}
		})
	}
}
