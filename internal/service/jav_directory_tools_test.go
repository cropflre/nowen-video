package service

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"go.uber.org/zap"
)

func TestJavDirectoryTools(t *testing.T) {
	db, _ := openTestJavDB(t)
	cfg := &config.Config{}
	cfg.App.DataDir = t.TempDir()
	log := zap.NewNop().Sugar()
	assets := NewJavAssetService(db, cfg, nil, NewNFOService(log), log)
	q := NewJavQueueService(db, cfg, nil, nil, assets, log)
	defer q.Stop()
	s := &LibraryService{repo: repository.NewRepositories(db).Library, javQueue: q}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root, extra := t.TempDir(), t.TempDir()
	lib := model.Library{ID: "private", Name: "Test", Type: "movie", ContentMode: "jav", IsPrivate: true, AllowAdultContent: true}
	lib.SetAllPaths([]string{root, extra})
	check(db.Create(&lib).Error)
	normal := model.Library{ID: "normal", Name: "Normal", Type: "movie", ContentMode: "standard", AllowAdultContent: true, Path: t.TempDir()}
	check(db.Create(&normal).Error)
	for id, path := range map[string]string{lib.ID: normal.Path, normal.ID: normal.Path} {
		if s.PreviewDirectory(id, "user", DirectoryRequest{Tool: "cleanup", Root: path}) == nil {
			t.Fatal("unapproved root or library")
		}
	}
	put := func(path, data string) {
		t.Helper()
		check(os.MkdirAll(filepath.Dir(path), 0755))
		check(os.WriteFile(path, []byte(data), 0644))
	}
	read := func(path string) string {
		t.Helper()
		data, err := os.ReadFile(path)
		check(err)
		return string(data)
	}
	wait := func() *DirectoryResult {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
			v := s.DirectoryStatus(lib.ID, "user")
			if v != nil && v.State != "previewing" && v.State != "working" {
				return v
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("directory job timed out")
		return nil
	}
	preview := func(tool string, count int) *DirectoryResult {
		t.Helper()
		check(s.PreviewDirectory(lib.ID, "user", DirectoryRequest{Root: root, Tool: tool, Group: "year"}))
		if s.DirectoryStatus(lib.ID, "other") != nil {
			t.Fatal("preview leaked to another user")
		}
		r := wait()
		if r.State != "ready" || len(r.Items) != count {
			t.Fatalf("unexpected preview: %+v", r)
		}
		return r
	}
	apply := func(r *DirectoryResult, index, failures int) {
		t.Helper()
		check(s.ApplyDirectory(lib.ID, "user", r.ID, []int{index}))
		done := wait()
		if done.State != "completed" || done.Done != 1 || done.Failed != failures {
			t.Fatalf("apply failed: %+v", done)
		}
		if s.ApplyDirectory(lib.ID, "user", r.ID, []int{index}) == nil {
			t.Fatal("replayed a completed preview")
		}
	}
	junk := filepath.Join(root, ".DS_Store")
	outside := filepath.Join(extra, "广告.txt")
	put(junk, "junk")
	put(outside, "keep")
	check(os.Symlink(outside, filepath.Join(root, "广告.txt")))
	check(os.Symlink(extra, filepath.Join(root, "alias")))
	old := preview("cleanup", 1)
	put(junk, "changed")
	apply(old, 0, 1)
	first := preview("cleanup", 1)
	r := preview("cleanup", 1)
	if read(junk) != "changed" || r.Items[0].Path != ".DS_Store" {
		t.Fatal("preview modified junk or followed symlink")
	}
	if s.ApplyDirectory(lib.ID, "user", first.ID, []int{0}) == nil || s.ApplyDirectory(lib.ID, "other", r.ID, []int{0}) == nil {
		t.Fatal("invalid preview accepted")
	}
	for _, indices := range [][]int{nil, {-1}, {1}, {0, 0}} {
		if s.ApplyDirectory(lib.ID, "user", r.ID, indices) == nil {
			t.Fatalf("bad selection accepted: %v", indices)
		}
	}
	s.scanning.Store(lib.ID, true)
	if s.ApplyDirectory(lib.ID, "user", r.ID, []int{0}) == nil {
		t.Fatal("directory write started during scan")
	}
	s.scanning.Delete(lib.ID)
	s.directoryWrites.Store(lib.ID, true)
	if s.Update(&lib) != ErrDirectoryBusy || s.Delete(lib.ID) != ErrDirectoryBusy {
		t.Fatal("library changed during directory write")
	}
	s.directoryWrites.Delete(lib.ID)
	apply(r, 0, 0)
	if read(filepath.Join(root, r.Items[0].Target)) != "changed" || read(outside) != "keep" {
		t.Fatal("trash mismatch")
	}
	preview("cleanup", 0)
	art := makeTestJPEGBytes(t, 40, 60)
	poster := filepath.Join(cfg.App.DataDir, "poster.jpg")
	put(poster, string(art))
	for _, v := range []struct{ id, dir, data string }{
		{"ABC-123", root, "same"}, {"COPY-123", root, "same"}, {"DEF-123", root, "diff"}, {"OTHER-123", extra, "same"},
	} {
		path := filepath.Join(v.dir, v.id+".mp4")
		put(path, v.data)
		m := model.Media{ID: v.id, Title: v.id, Num: v.id, FilePath: path, LibraryID: lib.ID, MediaType: "movie", Year: 2024}
		if v.id == "ABC-123" {
			m.PosterPath = poster
		}
		check(db.Create(&m).Error)
	}
	r = preview("duplicates", 1)
	if r.Items[0].Keep != "ABC-123.mp4" || r.Items[0].Path != "COPY-123.mp4" {
		t.Fatal(r.Items)
	}
	apply(r, 0, 0)
	if read(filepath.Join(root, "ABC-123.mp4")) != "same" || read(filepath.Join(root, "DEF-123.mp4")) != "diff" {
		t.Fatal("unique video changed")
	}
	preview("duplicates", 0)
	put(filepath.Join(root, "ABC-123.zh.srt"), "subtitle")
	put(filepath.Join(root, "ABC-1234.srt"), "another")
	put(filepath.Join(root, "ABC-123.en.mp4"), "unindexed")
	put(filepath.Join(root, "ABC-123.en.srt"), "another edition")
	put(filepath.Join(root, "DEF-123.nfo"), "existing")
	target := filepath.Join(root, "2024", "ABC-123")
	r = preview("organize", 2)
	put(filepath.Join(target, "ABC-123.zh.srt"), "conflict")
	apply(r, 0, 1)
	if read(filepath.Join(root, "ABC-123.mp4")) != "same" || read(filepath.Join(target, "ABC-123.zh.srt")) != "conflict" {
		t.Fatal("incomplete rollback")
	}
	check(os.Remove(filepath.Join(target, "ABC-123.zh.srt")))
	r = preview("organize_export", 2)
	apply(r, 0, 0)
	if read(filepath.Join(root, "ABC-123.en.srt")) != "another edition" {
		t.Fatal("moved another video's subtitle")
	}
	if read(filepath.Join(target, "ABC-123.zh.srt")) != "subtitle" || read(filepath.Join(root, "ABC-1234.srt")) != "another" ||
		read(filepath.Join(target, "ABC-123.nfo")) == "" || !bytes.Equal([]byte(read(filepath.Join(target, "ABC-123-poster.jpg"))), art) {
		t.Fatal("sidecars mismatch")
	}
	var moved model.Media
	check(db.First(&moved, "id = ?", "ABC-123").Error)
	if moved.FilePath != filepath.Join(target, "ABC-123.mp4") {
		t.Fatal("library path not updated")
	}
	preview("export", 0)
	if read(filepath.Join(root, "DEF-123.nfo")) != "existing" {
		t.Fatal("overwrote existing metadata")
	}
	check(os.Remove(filepath.Join(root, "DEF-123.nfo")))
	r = preview("export", 1)
	apply(r, 0, 0)
	if read(filepath.Join(root, "DEF-123.nfo")) == "" {
		t.Fatal("no NFO written")
	}
}
