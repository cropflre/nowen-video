package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/nowen-video/nowen-video/internal/model"
	"gorm.io/gorm"
)

var ErrDirectoryBusy = errors.New("影片库目录正在变更，请稍后重试")

// A preview lives on the server. Apply accepts only indices in that preview,
// never paths, destinations or arbitrary commands from the client.
type DirectoryRequest struct {
	Root  string `json:"root"`
	Tool  string `json:"tool"`
	Group string `json:"group"`
}
type DirectoryResult struct {
	ID string `json:"id"`
	DirectoryRequest
	State   string          `json:"state"`
	Items   []DirectoryItem `json:"items,omitempty"`
	Done    int             `json:"done"`
	Total   int             `json:"total"`
	Failed  int             `json:"failed"`
	Message string          `json:"message,omitempty"`
}
type DirectoryItem struct {
	Path     string   `json:"path"`
	Keep     string   `json:"keep,omitempty"`
	Target   string   `json:"target,omitempty"`
	Files    []string `json:"files,omitempty"`
	Generate []string `json:"generate,omitempty"`
	Size     int64    `json:"size"`
	mediaID  string
	revision int
	stamps   map[string]fs.FileInfo
	digest   [32]byte
}
type directoryJob struct {
	mu       sync.Mutex
	owner    string
	result   DirectoryResult
	rootInfo fs.FileInfo
}

func (j *directoryJob) snapshot() DirectoryResult {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.result
}

func (s *LibraryService) DirectoryStatus(id, owner string) *DirectoryResult {
	v, ok := s.directoryJobs.Load(id)
	if !ok {
		return nil
	}
	j := v.(*directoryJob)
	if j.owner != owner {
		return nil
	}
	result := j.snapshot()
	if result.State != "ready" {
		result.Items = nil
	}
	return &result
}

func (s *LibraryService) directoryRoot(id, path string) (*os.Root, error) {
	lib, err := s.repo.FindByID(id)
	if err != nil || !lib.IsJavLibrary() || !slices.Contains(lib.AllPaths(), path) || !filepath.IsAbs(path) || IsWebDAVPath(path) {
		return nil, errors.New("请选择当前番号库中的本地目录")
	}
	return os.OpenRoot(path)
}

func (s *LibraryService) PreviewDirectory(id, owner string, req DirectoryRequest) error {
	if s.javQueue == nil || owner == "" {
		return ErrJavInvalidTarget
	}
	switch req.Tool {
	case "duplicates", "cleanup", "export":
	case "organize", "organize_export":
		if req.Group != "code" && req.Group != "maker" && req.Group != "year" {
			return errors.New("请选择整理方式")
		}
	default:
		return errors.New("未知目录工具")
	}
	root, err := s.directoryRoot(id, req.Root)
	if err != nil {
		return err
	}
	defer root.Close()
	info, err := root.Stat(".")
	if err != nil {
		return err
	}
	j := &directoryJob{owner: owner, rootInfo: info, result: DirectoryResult{ID: uuid.NewString(), DirectoryRequest: req, State: "previewing"}}
	for {
		old, loaded := s.directoryJobs.LoadOrStore(id, j)
		if !loaded {
			break
		}
		previous := old.(*directoryJob)
		previous.mu.Lock()
		state := previous.result.State
		if state == "working" || state == "previewing" {
			previous.mu.Unlock()
			return errors.New("目录工具正在运行")
		}
		replaced := s.directoryJobs.CompareAndSwap(id, old, j)
		if replaced {
			previous.result.State = "expired"
			previous.result.Items = nil
		}
		previous.mu.Unlock()
		if replaced {
			break
		}
	}
	s.runDirectoryJob(id, j, nil)
	return nil
}

func (s *LibraryService) ApplyDirectory(id, owner, token string, indices []int) error {
	v, ok := s.directoryJobs.Load(id)
	if !ok || len(indices) == 0 {
		return errors.New("请重新预览并选择文件")
	}
	j := v.(*directoryJob)
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.owner != owner || j.result.ID != token || j.result.State != "ready" {
		return errors.New("预览已失效，请重新检查")
	}
	seen := map[int]bool{}
	for _, n := range indices {
		if n < 0 || n >= len(j.result.Items) || seen[n] {
			return errors.New("选择的文件无效")
		}
		seen[n] = true
	}
	if _, busy := s.directoryWrites.LoadOrStore(id, true); busy {
		return ErrDirectoryBusy
	}
	if _, busy := s.scanning.LoadOrStore(id, j); busy {
		s.directoryWrites.Delete(id)
		return errors.New("目录正在扫描，请稍后重试")
	}
	j.result.State = "working"
	j.result.Total = len(indices)
	s.runDirectoryJob(id, j, indices)
	return nil
}

func (s *LibraryService) runDirectoryJob(id string, j *directoryJob, indices []int) {
	q := s.javQueue
	q.wg.Add(1)
	go func() {
		defer q.wg.Done()
		snap := j.snapshot()
		ctx := q.rootCtx
		run := func() error {
			root, err := s.directoryRoot(id, snap.Root)
			if err != nil {
				return err
			}
			defer root.Close()
			info, err := root.Stat(".")
			if err != nil || !os.SameFile(info, j.rootInfo) {
				return errors.New("目录已变化，请重新预览")
			}
			if indices == nil {
				items, err := q.previewDirectory(ctx, root, id, snap)
				if err != nil {
					return err
				}
				j.mu.Lock()
				j.result.Items = items
				j.result.Total = len(items)
				j.mu.Unlock()
				return nil
			}
			var active int64
			if err := q.db.Model(&model.JavScrapeItem{}).Where("library_id = ? AND status IN ?", id, []string{"queued", "running"}).Count(&active).Error; err != nil {
				return err
			}
			if active != 0 {
				return errors.New("目录仍在补全资料，请完成后重试")
			}
			for _, index := range indices {
				if err := ctx.Err(); err != nil {
					return err
				}
				item := snap.Items[index]
				err := q.applyDirectoryItem(ctx, root, id, snap, item)
				j.mu.Lock()
				j.result.Done++
				if err != nil {
					j.result.Failed++
					if j.result.Message == "" {
						j.result.Message = fmt.Sprintf("%s · %v", item.Path, err)
					}
				}
				j.mu.Unlock()
			}
			return nil
		}
		err := run()
		if indices != nil {
			s.scanning.Delete(id)
			s.directoryWrites.Delete(id)
			if s.wsHub != nil {
				s.wsHub.BroadcastEvent(EventLibraryUpdated, &LibraryChangedData{LibraryID: id, Action: "directory_tools"})
			}
		}
		j.mu.Lock()
		switch {
		case err != nil:
			j.result.State = "failed"
			j.result.Message = err.Error()
		case indices == nil:
			j.result.State = "ready"
		default:
			j.result.State = "completed"
		}
		if j.result.State != "ready" {
			j.result.Items = nil
		}
		finalState := j.result.State
		j.mu.Unlock()
		time.AfterFunc(30*time.Minute, func() {
			j.mu.Lock()
			defer j.mu.Unlock()
			if j.result.State == finalState {
				j.result.State = "expired"
				s.directoryJobs.CompareAndDelete(id, j)
			}
		})
	}()
}

func regularEntry(root *os.Root, name string) (fs.FileInfo, error) {
	if !filepath.IsLocal(name) {
		return nil, errors.New("路径越界")
	}
	for dir := filepath.Dir(name); dir != "."; dir = filepath.Dir(dir) {
		st, err := root.Lstat(dir)
		if err != nil || !st.IsDir() {
			return nil, errors.New("跳过符号链接或无效目录")
		}
	}
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("仅支持普通文件")
	}
	return info, nil
}

func fileDigest(ctx context.Context, root *os.Root, name string) ([32]byte, error) {
	var sum [32]byte
	file, err := root.Open(name)
	if err != nil {
		return sum, err
	}
	defer file.Close()
	h := sha256.New()
	buf := make([]byte, 256<<10)
	for {
		if err := ctx.Err(); err != nil {
			return sum, err
		}
		n, err := file.Read(buf)
		h.Write(buf[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			return sum, err
		}
	}
	copy(sum[:], h.Sum(nil))
	return sum, nil
}

func cleanupCandidates(ctx context.Context, root *os.Root, jobID string) ([]DirectoryItem, error) {
	var items []DirectoryItem
	err := fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() {
			if path != "." && isHiddenOrCacheDirName(d.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		switch strings.ToLower(d.Name()) {
		case ".ds_store", "thumbs.db", "desktop.ini", "ehthumbs.db", "广告.txt", "广告.url", "advertisement.url":
		default:
			return nil
		}
		name := filepath.FromSlash(path)
		info, err := regularEntry(root, name)
		if err != nil {
			return nil
		}
		items = append(items, DirectoryItem{Path: name, Target: filepath.Join(".nowen-trash", jobID, name), Size: info.Size(), stamps: map[string]fs.FileInfo{name: info}})
		return nil
	})
	return items, err
}

func (q *JavQueueService) previewDirectory(ctx context.Context, root *os.Root, id string, job DirectoryResult) ([]DirectoryItem, error) {
	if job.Tool == "cleanup" {
		return cleanupCandidates(ctx, root, job.ID)
	}
	var videos []model.Media
	if err := q.db.WithContext(ctx).Select("id, file_path, num, maker, studio, year, poster_path, backdrop_path, metadata_revision").
		Where("library_id = ?", id).Order("file_path").Find(&videos).Error; err != nil {
		return nil, err
	}
	var items []DirectoryItem
	sizes := map[int64][]DirectoryItem{}
	directories := map[string]*companionIndex{}
	for i := range videos {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		m := &videos[i]
		name, err := filepath.Rel(job.Root, m.FilePath)
		if err != nil || !filepath.IsLocal(name) || strings.HasPrefix(name, ".nowen-trash"+string(filepath.Separator)) {
			continue
		}
		if _, video := adultVideoExtensions[strings.ToLower(filepath.Ext(name))]; !video {
			continue
		}
		st, err := regularEntry(root, name)
		if err != nil || st.Size() == 0 {
			continue
		}
		item := DirectoryItem{Path: name, Size: st.Size(), mediaID: m.ID, revision: m.MetadataRevision, stamps: map[string]fs.FileInfo{name: st}}
		if job.Tool == "duplicates" {
			sizes[item.Size] = append(sizes[item.Size], item)
			continue
		}
		if err := planVideo(root, m, job, &item, directories); err != nil {
			return nil, err
		}
		if item.Target != "" || len(item.Generate) > 0 {
			items = append(items, item)
		}
	}
	if job.Tool == "duplicates" {
		for _, group := range sizes {
			if len(group) < 2 {
				continue
			}
			keep := map[[32]byte]DirectoryItem{}
			for _, item := range group {
				sum, err := fileDigest(ctx, root, item.Path)
				if err != nil {
					return nil, err
				}
				first, ok := keep[sum]
				if !ok {
					keep[sum] = item
					continue
				}
				if item.Path == first.Path || os.SameFile(item.stamps[item.Path], first.stamps[first.Path]) {
					continue
				}
				item.Keep = first.Path
				item.stamps[item.Keep] = first.stamps[first.Path]
				item.digest = sum
				item.Target = filepath.Join(".nowen-trash", job.ID, item.Path)
				items = append(items, item)
			}
		}
		slices.SortFunc(items, func(a, b DirectoryItem) int { return strings.Compare(a.Path, b.Path) })
	}
	return items, nil
}

// Build one index per source folder, including unindexed videos. A shared
// sidecar stays in place. A longer exact stem takes priority over a language
// suffix (for example movie.en.mp4 owns movie.en.srt).
type companionIndex struct {
	counts map[string]int
	files  map[string][]string
}

func indexCompanions(root *os.Root, dir string) (*companionIndex, error) {
	entries, err := fs.ReadDir(root.FS(), filepath.ToSlash(dir))
	if err != nil {
		return nil, err
	}
	idx := &companionIndex{counts: map[string]int{}, files: map[string][]string{}}
	for _, entry := range entries {
		name := entry.Name()
		ext := filepath.Ext(name)
		if _, video := adultVideoExtensions[strings.ToLower(ext)]; video && !entry.IsDir() {
			idx.counts[strings.TrimSuffix(name, ext)]++
		}
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		name := entry.Name()
		ext := filepath.Ext(name)
		stem := strings.TrimSuffix(name, ext)
		switch strings.ToLower(ext) {
		case ".nfo":
		case ".jpg", ".jpeg", ".png", ".webp":
			if idx.counts[stem] == 0 {
				for _, suffix := range []string{"-poster", "-fanart", "-thumb"} {
					if strings.HasSuffix(strings.ToLower(stem), suffix) {
						stem = stem[:len(stem)-len(suffix)]
						break
					}
				}
			}
		case ".srt", ".ass", ".ssa", ".vtt", ".sub", ".idx", ".sup":
			for idx.counts[stem] == 0 && filepath.Ext(stem) != "" {
				stem = strings.TrimSuffix(stem, filepath.Ext(stem))
			}
		default:
			continue
		}
		if idx.counts[stem] == 1 {
			idx.files[stem] = append(idx.files[stem], filepath.Join(dir, name))
		}
	}
	return idx, nil
}

func planVideo(root *os.Root, m *model.Media, job DirectoryResult, item *DirectoryItem, directories map[string]*companionIndex) error {
	dest := item.Path
	if job.Tool != "export" {
		code := strings.ToUpper(strings.TrimSpace(m.Num))
		if code == "" {
			code = ParseCodeDetailed(item.Path, JavParseOptions{}).CanonicalCode
		}
		if code == "" || !filepath.IsLocal(code) || filepath.Base(code) != code || isHiddenOrCacheDirName(code) || strings.ContainsAny(code, "/\\:") {
			return nil
		}
		group := ""
		switch job.Group {
		case "year":
			if m.Year < 1900 || m.Year > 2200 {
				return nil
			}
			group = fmt.Sprint(m.Year)
		case "maker":
			group = strings.TrimSpace(m.Maker)
			if group == "" {
				group = strings.TrimSpace(m.Studio)
			}
			group = sanitizeFilename(group)
			if !filepath.IsLocal(group) || filepath.Base(group) != group || isHiddenOrCacheDirName(group) {
				return nil
			}
		}
		dest = filepath.Join(group, code, filepath.Base(item.Path))
		if item.Path != dest {
			item.Target = dest
			dir := filepath.Dir(item.Path)
			stem := strings.TrimSuffix(filepath.Base(item.Path), filepath.Ext(item.Path))
			idx, ok := directories[dir]
			if !ok {
				var err error
				idx, err = indexCompanions(root, dir)
				if err != nil {
					return err
				}
				directories[dir] = idx
			}
			for _, path := range idx.files[stem] {
				info, err := regularEntry(root, path)
				if err != nil {
					return err
				}
				item.Files = append(item.Files, path)
				item.stamps[path] = info
			}
		}
	}
	if job.Tool == "export" || job.Tool == "organize_export" {
		stem := strings.TrimSuffix(dest, filepath.Ext(dest))
		for _, suffix := range []string{".nfo", "-poster.jpg", "-fanart.jpg"} {
			if suffix == "-poster.jpg" && m.PosterPath == "" || suffix == "-fanart.jpg" && m.BackdropPath == "" {
				continue
			}
			path := stem + suffix
			if slices.Contains(item.Files, filepath.Join(filepath.Dir(item.Path), filepath.Base(path))) {
				continue
			}
			if _, err := root.Lstat(path); errors.Is(err, fs.ErrNotExist) {
				item.Generate = append(item.Generate, path)
			}
		}
	}
	return nil
}

func (q *JavQueueService) applyDirectoryItem(ctx context.Context, root *os.Root, id string, job DirectoryResult, item DirectoryItem) (err error) {
	for name, old := range item.stamps {
		info, e := regularEntry(root, name)
		if e != nil || !os.SameFile(info, old) || !old.ModTime().Equal(info.ModTime()) || old.Size() != info.Size() {
			return errors.New("文件已变化，请重新预览")
		}
		if item.Keep != "" {
			hash, e := fileDigest(ctx, root, name)
			if e != nil || hash != item.digest {
				return errors.New("重复文件内容已变化")
			}
		}
	}
	db := q.db.WithContext(ctx)
	var m model.Media
	if item.mediaID != "" {
		if err = db.Where("id = ? AND library_id = ? AND file_path = ? AND metadata_revision = ?", item.mediaID, id, filepath.Join(job.Root, item.Path), item.revision).First(&m).Error; err != nil {
			return errors.New("影片资料或路径已变更")
		}
	}
	type move struct{ from, to string }
	var moves []move
	if item.Target != "" {
		moves = append(moves, move{item.Path, item.Target})
		for _, path := range item.Files {
			moves = append(moves, move{path, filepath.Join(filepath.Dir(item.Target), filepath.Base(path))})
		}
		dir := "."
		for _, part := range strings.Split(filepath.Dir(item.Target), string(filepath.Separator)) {
			dir = filepath.Join(dir, part)
			if e := root.Mkdir(dir, 0755); e != nil && !errors.Is(e, fs.ErrExist) {
				return e
			}
			info, e := root.Lstat(dir)
			if e != nil || !info.IsDir() {
				return errors.New("目标目录无效或为符号链接")
			}
		}
	}
	// Create all destinations exclusively before removing any source. A NAS
	// without hard links fails safely, leaving the source untouched.
	var created []string
	removed := 0
	defer func() {
		if err == nil {
			return
		}
		for i := 0; i < removed; i++ {
			if e := root.Link(moves[i].to, moves[i].from); e != nil {
				err = fmt.Errorf("%w，保留目标文件以便恢复：%s", err, moves[i].to)
				return
			}
		}
		for _, name := range created {
			_ = root.Remove(name)
		}
	}()
	for _, mv := range moves {
		if err = root.Link(mv.from, mv.to); err != nil {
			return err
		}
		created = append(created, mv.to)
	}
	for _, name := range item.Generate {
		if err = q.writeDirectorySidecar(ctx, root, name, &m); err != nil {
			return err
		}
		created = append(created, name)
	}
	if len(moves) == 0 {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var valid int64
		if e := tx.Model(&model.Library{}).Where("id = ? AND content_mode = ?", id, "jav").Count(&valid).Error; e != nil || valid != 1 {
			return ErrJavInvalidTarget
		}
		if item.mediaID != "" {
			updates := map[string]any{"file_path": filepath.Join(job.Root, item.Target)}
			if item.Keep != "" {
				updates["deleted_at"] = time.Now()
				if e := tx.Model(&model.JavWorkFile{}).Where("media_id = ?", m.ID).Update("ignored", true).Error; e != nil {
					return e
				}
				if e := tx.Model(&model.Media{}).Where("library_id = ? AND duplicate_of = ?", id, m.ID).Update("duplicate_of", "").Error; e != nil {
					return e
				}
			} else {
				for key, raw := range map[string]string{"subtitle_paths": m.SubtitlePaths, "poster_path": m.PosterPath, "backdrop_path": m.BackdropPath, "logo_path": m.LogoPath} {
					updated := raw
					for _, mv := range moves[1:] {
						updated = strings.ReplaceAll(updated, filepath.Join(job.Root, mv.from), filepath.Join(job.Root, mv.to))
					}
					if updated != raw {
						updates[key] = updated
					}
				}
			}
			res := tx.Model(&model.Media{}).Where("id = ? AND file_path = ? AND metadata_revision = ?", m.ID, m.FilePath, item.revision).Updates(updates)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return errors.New("影片已变更")
			}
		}
		for _, mv := range moves {
			src, e := regularEntry(root, mv.from)
			dst, targetErr := regularEntry(root, mv.to)
			if e != nil || targetErr != nil || !os.SameFile(src, dst) || !os.SameFile(src, item.stamps[mv.from]) || src.Size() != item.stamps[mv.from].Size() || !src.ModTime().Equal(item.stamps[mv.from].ModTime()) {
				return errors.New("文件已发生变化，请重新预览")
			}
			if e := root.Remove(mv.from); e != nil {
				return e
			}
			removed++
		}
		return nil
	})
}

func (q *JavQueueService) writeDirectorySidecar(ctx context.Context, root *os.Root, path string, m *model.Media) (err error) {
	var content io.Reader
	if filepath.Ext(path) == ".nfo" {
		meta := q.assets.exportMetadata(ctx, m)
		content = strings.NewReader(buildAdultNFOXML(m, meta))
	} else {
		src := m.PosterPath
		if strings.HasSuffix(path, "-fanart.jpg") {
			src = m.BackdropPath
		}
		dataDir := strings.TrimSpace(q.cfg.App.DataDir)
		if dataDir == "" {
			dataDir = "./data"
		}
		absSrc, e := filepath.Abs(src)
		if e != nil {
			return e
		}
		absData, e := filepath.Abs(dataDir)
		if e != nil || !isPathWithinRoots(absSrc, []string{root.Name(), absData}) {
			return errors.New("封面路径不在当前目录或应用数据目录")
		}
		file, e := os.Open(absSrc)
		if e != nil {
			return e
		}
		defer file.Close()
		info, e := file.Stat()
		if e != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > maxJavImageBytes {
			return errors.New("封面图片不可用")
		}
		if _, _, e := image.DecodeConfig(file); e != nil {
			return errors.New("封面格式不可用")
		}
		if _, e = file.Seek(0, io.SeekStart); e != nil {
			return e
		}
		content = file
	}
	f, err := root.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, content)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = root.Remove(path)
	}
	return err
}
