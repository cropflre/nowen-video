package service

import (
	"testing"

	"github.com/nowen-video/nowen-video/internal/model"
)

func TestLegacyAnimationCollectionChineseName(t *testing.T) {
	coll := model.MovieCollection{Name: "月のポニー", AutoMatched: true}
	members := []model.Media{
		{Title: "月のポニー Vol.1 旅立ち", OrigTitle: "月光小马 第1话：启程 / 月のポニー Vol.1 / Moon Pony"},
		{Title: "月のポニー Vol.2 おかえり", OrigTitle: "月光小马 第2话 归来 / 月のポニー Vol.2 / Moon Pony"},
	}
	if got := localizedCollectionName(coll, members); got != "月光小马" {
		t.Fatalf("Chinese display title = %q, want 月光小马", got)
	}
	members[0].VersionGroup = "same"
	members[1].VersionGroup = "same"
	if got := localizedCollectionName(coll, members); got != "" {
		t.Fatalf("versions of one film were used as evidence: %q", got)
	}
	members[0].VersionGroup = ""
	members[1].VersionGroup = ""
	coll.NameLocked = true
	if got := localizedCollectionName(coll, members); got != "" {
		t.Fatalf("renamed collection should keep its own name: %q", got)
	}
	coll.NameLocked = false
	members = append(members,
		model.Media{Title: "Unrelated One", OrigTitle: "老城故事 1"},
		model.Media{Title: "Unrelated Two", OrigTitle: "森林故事 4"})
	if got := localizedCollectionName(coll, members); got != "" {
		t.Fatalf("minority should not be used to rename unrelated group: %q", got)
	}
}
