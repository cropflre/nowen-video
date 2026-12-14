package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"go.uber.org/zap"
)

func TestBrowserInlineWorkAssetsAndIdolImportOffline(t *testing.T) {
	db := openSerializedTestJavDB(t)
	cfg := &config.Config{}
	cfg.App.DataDir = t.TempDir()
	logger := zap.NewNop().Sugar()
	scraper := NewAdultScraperService(cfg, repository.NewRepositories(db).Media, logger)
	assets := NewJavAssetService(db, cfg, scraper, nil, logger)

	lib := model.Library{ID: "lib-ext", Name: "JAV", Path: t.TempDir(), Type: "movie", ContentMode: "jav", AllowAdultContent: true}
	media := model.Media{ID: "m-ext", LibraryID: lib.ID, MediaType: "movie", Title: "SONE-720", FilePath: filepath.Join(lib.Path, "SONE-720.mp4")}
	work := model.JavWork{ID: "w-ext", LibraryID: lib.ID, CanonicalCode: "SONE-720", CropOffsetX: 0.57}
	link := model.JavWorkFile{WorkID: work.ID, MediaID: media.ID, LibraryID: lib.ID}
	person := model.Person{ID: "p-ext", Name: "瀬戸環奈"}
	mp := model.MediaPerson{MediaID: media.ID, PersonID: person.ID, Role: "actor"}
	for _, v := range []any{&lib, &media, &work, &link, &person, &mp} {
		if err := db.Create(v).Error; err != nil {
			t.Fatalf("seed failed: %v", err)
		}
	}

	jpegBytes := makeTestJPEGBytes(t, 400, 260)
	dataURI := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpegBytes)

	workRes, err := assets.ApplyBrowserInlineWorkAssets(
		context.Background(),
		work.ID,
		dataURI,
		[]string{dataURI},
		map[string]string{"瀬戸環奈": dataURI},
	)
	if err != nil {
		t.Fatalf("ApplyBrowserInlineWorkAssets failed: %v", err)
	}
	if workRes.CoverPath == "" || workRes.PosterPath == "" || workRes.SavedSamples != 1 || workRes.SavedActors != 1 {
		t.Fatalf("unexpected inline work assets result: %+v", workRes)
	}
	if raw, err := os.ReadFile(workRes.CoverPath); err != nil || !bytes.Equal(raw, jpegBytes) {
		t.Fatalf("cover file mismatch or unreadable: %v", err)
	}

	idolRes, err := assets.ImportBrowserIdolProfile(context.Background(), BrowserIdolImportInput{
		Name:        "瀬戸環奈",
		ChineseName: "濑户环奈",
		RomanName:   "Seto Kanna",
		Aliases:     []string{"せとかんな", "セトカン"},
		BirthDate:   "2004年05月10日",
		HeightCM:    170,
		Bust:        101,
		Waist:       59,
		Hips:        91,
		Cup:         "Jカップ",
		AvatarData:  dataURI,
		Source:      "minnano-av",
		Mode:        "replace",
	})
	if err != nil {
		t.Fatalf("ImportBrowserIdolProfile failed: %v", err)
	}
	if !idolRes.AvatarSaved || !idolRes.ProfileUpdated || idolRes.Cup != "J" || idolRes.ChineseName != "濑户环奈" || idolRes.BirthDate != "2004-05-10" {
		t.Fatalf("unexpected idol import result: %+v", idolRes)
	}
	resolvedAvatar, err := assets.ResolveIdolAvatar(context.Background(), person.ID, []string{lib.ID})
	if err != nil {
		t.Fatalf("ResolveIdolAvatar failed: %v", err)
	}
	if raw, err := os.ReadFile(resolvedAvatar); err != nil || !bytes.Equal(raw, jpegBytes) {
		t.Fatalf("saved inline avatar mismatch: %v", err)
	}
}
