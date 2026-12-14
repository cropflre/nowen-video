package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/nowen-video/nowen-video/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const gfriendsBaseURL = "https://raw.githubusercontent.com/gfriends/gfriends/master/"

// gfriendsMirrorBases 优先官方源，若中国大陆直连 GitHub Raw 失败则自动依次故障转移到 jsDelivr 多 CDN 节点。
var gfriendsMirrorBases = []string{
	gfriendsBaseURL,
	"https://cdn.jsdelivr.net/gh/gfriends/gfriends@master/",
	"https://fastly.jsdelivr.net/gh/gfriends/gfriends@master/",
	"https://gcore.jsdelivr.net/gh/gfriends/gfriends@master/",
}

// GfriendsClient 轻量级 Gfriends 女优头像索引客户端（带 24h 内存缓存、多 CDN 镜像自动回退、支持代理）
type GfriendsClient struct {
	mu         sync.Mutex
	index      map[string][]string
	activeBase string
	loadedAt   time.Time
}

func (c *GfriendsClient) loadIndex(ctx context.Context, client *http.Client) (map[string][]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.index != nil && time.Since(c.loadedAt) < 24*time.Hour {
		return c.index, nil
	}
	var lastErr error
	for _, base := range gfriendsMirrorBases {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, base+"Filetree.json", nil)
		if err != nil {
			cancel()
			lastErr = err
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			lastErr = err
			continue
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			cancel()
			lastErr = fmt.Errorf("gfriends %s status %d", base, resp.StatusCode)
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		resp.Body.Close()
		cancel()
		if err != nil {
			lastErr = err
			continue
		}
		idx, err := parseGfriendsIndex(raw, base)
		if err != nil {
			lastErr = err
			continue
		}
		c.index = idx
		c.activeBase = base
		c.loadedAt = time.Now()
		return idx, nil
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, errors.New("gfriends mirrors unavailable")
}

func parseGfriendsIndex(raw []byte, base string) (map[string][]string, error) {
	var tree struct {
		Content json.RawMessage `json:"Content"`
	}
	if err := json.Unmarshal(raw, &tree); err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(tree.Content))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, errors.New("missing gfriends Content")
	}
	index := make(map[string][]string)
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		folder, ok := tok.(string)
		if !ok {
			continue
		}
		var files map[string]string
		if err := dec.Decode(&files); err != nil {
			return nil, err
		}
		for displayName, rel := range files {
			name := strings.TrimSuffix(displayName, path.Ext(displayName))
			key := strings.ToLower(strings.TrimSpace(name))
			if key == "" || rel == "" {
				continue
			}
			// Filetree values contain a cache version (?t=...). Escaping it
			// as part of the filename makes the raw content server return 404.
			filename, query, _ := strings.Cut(rel, "?")
			if filename == "" || filename == "." || filename == ".." || strings.ContainsAny(filename, "/\\") {
				continue
			}
			fullURL := base + "Content/" + url.PathEscape(folder) + "/" + url.PathEscape(filename)
			if query != "" {
				fullURL += "?" + query
			}
			index[key] = append(index[key], fullURL)
		}
	}
	return index, nil
}

func (c *GfriendsClient) expandMirrorURLs(urls []string) []string {
	c.mu.Lock()
	base := c.activeBase
	c.mu.Unlock()
	if base == "" {
		return urls
	}
	seen := map[string]bool{}
	var out []string
	add := func(u string) {
		if u != "" && !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	for _, u := range urls {
		add(u)
		if strings.HasPrefix(u, base) {
			suffix := strings.TrimPrefix(u, base)
			for _, mirror := range gfriendsMirrorBases {
				add(mirror + suffix)
			}
		}
	}
	return out
}

func (c *GfriendsClient) Lookup(ctx context.Context, client *http.Client, names ...string) ([]string, error) {
	idx, err := c.loadIndex(ctx, client)
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		key := strings.ToLower(strings.TrimSpace(n))
		if key == "" {
			continue
		}
		if urls := idx[key]; len(urls) > 0 {
			seen := map[string]bool{}
			out := make([]string, 0, len(urls))
			for i := len(urls) - 1; i >= 0; i-- {
				if !seen[urls[i]] {
					seen[urls[i]] = true
					out = append(out, urls[i])
				}
			}
			return c.expandMirrorURLs(out), nil
		}
	}
	return nil, nil
}

// The list, avatar and crop editor must agree on which credits are visible.
func javActorCredits(db *gorm.DB, allowed []string) *gorm.DB {
	q := db.Table("jav_work_files wf").
		Joins("JOIN jav_works w ON w.id = wf.work_id AND w.library_id = wf.library_id").
		Joins("JOIN media m ON m.id = wf.media_id AND m.library_id = wf.library_id AND m.deleted_at IS NULL").
		Joins("JOIN media_people mp ON mp.media_id = wf.media_id AND mp.role = 'actor'").
		Where("wf.ignored = 0 AND wf.library_id IN (?)", JavLibraryIDs(db))
	if allowed != nil {
		q = q.Where("wf.library_id IN ?", allowed)
	}
	return q
}

func localPortrait(path string) bool {
	if path == "" || strings.Contains(path, "://") || strings.HasPrefix(filepath.Base(path), "cover_") {
		return false
	}
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular() && st.Size() > 0
}

// ResolveIdolAvatar only crops a cover when the user explicitly chose that
// work. An arbitrary work (especially an ensemble) cannot identify a face.
func (s *JavAssetService) ResolveIdolAvatar(ctx context.Context, personID string, allowedLibs []string) (string, error) {
	if s == nil || personID == "" {
		return "", os.ErrNotExist
	}
	db := s.db.WithContext(ctx)
	var person model.Person
	credits := javActorCredits(db, allowedLibs).Select("mp.person_id").Where("mp.person_id = ?", personID)
	if err := db.Where("id IN (?)", credits).Take(&person).Error; err != nil {
		return "", os.ErrNotExist
	}
	var prof model.JavActorProfile
	if err := db.Where("person_id = ?", personID).Limit(1).Find(&prof).Error; err != nil {
		return "", err
	}
	if prof.CoverWorkID != "" {
		var work model.JavWork
		err := javActorCredits(db, allowedLibs).Select("w.*").
			Where("mp.person_id = ? AND w.id = ?", personID, prof.CoverWorkID).Take(&work).Error
		if err == nil {
			if path, err := s.cropIdolAvatar(&prof, &work); err == nil {
				return path, nil
			}
		}
	}
	if localPortrait(prof.AvatarPath) {
		return prof.AvatarPath, nil
	}
	// Older builds sometimes downloaded a shared cover as "profile.jpg".
	// Do not serve it, but leave the original and any user edits intact.
	if localPortrait(person.ProfileURL) {
		if filepath.Dir(person.ProfileURL) == s.ActorAssetDir(personID) {
			var shared int64
			err := db.Table("jav_asset_tasks photo").
				Joins("JOIN jav_asset_tasks other ON other.work_id = photo.work_id AND other.source_url = photo.source_url").
				Where("photo.person_id = ? AND photo.asset_type = 'actor_photo' AND photo.target_key = ?", personID, person.ProfileURL).
				Where("other.asset_type <> 'actor_photo' OR other.person_id <> photo.person_id").Count(&shared).Error
			if err != nil || shared > 0 {
				return "", os.ErrNotExist
			}
		}
		return person.ProfileURL, nil
	}
	return "", os.ErrNotExist
}

func (s *JavAssetService) cropIdolAvatar(prof *model.JavActorProfile, work *model.JavWork) (string, error) {
	src := work.CoverPath
	if src == "" {
		src = work.PosterPath
	}
	st, err := os.Stat(src)
	if err != nil || !st.Mode().IsRegular() {
		return "", os.ErrNotExist
	}
	// Include the full work identity, source revision and slider precision.
	key := sha256.Sum256([]byte(fmt.Sprintf("%s/%s/%d/%d/%d/%g", work.ID, src, work.Revision, st.ModTime().UnixNano(), st.Size(), prof.CoverCropLeft)))
	dir := s.ActorAssetDir(prof.PersonID)
	out := filepath.Join(dir, fmt.Sprintf("crop_%x.jpg", key[:16]))
	if localPortrait(out) {
		return out, nil
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	if err := cropCoverToPoster(src, out, prof.CoverCropLeft); err != nil {
		return "", err
	}
	return out, nil
}

// FetchIdolAvatarFromGfriends 从 Gfriends 索引下载女优高清头像（仅在管理员手动触发或开启联网补全时调用）
func (s *JavAssetService) FetchIdolAvatarFromGfriends(ctx context.Context, personID string, names ...string) (string, error) {
	if s == nil || s.scraper == nil || personID == "" {
		return "", errors.New("asset service unavailable")
	}
	httpClient := s.scraper.getEffectiveHTTPClient()
	urls, err := s.portraits.Lookup(ctx, httpClient, names...)
	if err != nil {
		return "", err
	}
	if len(urls) == 0 {
		return "", errors.New("gfriends 未收录该女优头像")
	}
	name := ""
	if len(names) > 0 {
		name = names[0]
	}
	return s.saveGfriendsPortrait(ctx, model.JavActorProfile{PersonID: personID, Name: name}, urls, true)
}

// Use separate filenames so an in-flight automatic download cannot overwrite
// a portrait or crop that an administrator selected during the request.
func (s *JavAssetService) saveGfriendsPortrait(ctx context.Context, profile model.JavActorProfile, urls []string, manual bool) (string, error) {
	dir := s.ActorAssetDir(profile.PersonID)
	base := "gfriends"
	if manual {
		base = "avatar"
	}
	var lastErr error
	for _, u := range urls {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		localPath, err := s.downloadValidatedImage(ctx, u, dir, base, "")
		if err != nil {
			lastErr = err
			continue
		}
		updates := map[string]any{"avatar_path": localPath, "profile_enriched": true, "updated_at": time.Now()}
		conflict := clause.OnConflict{Columns: []clause.Column{{Name: "person_id"}}}
		if manual {
			updates["cover_work_id"] = ""
		} else {
			conflict.Where = clause.Where{Exprs: []clause.Expression{clause.Expr{
				SQL: "cover_work_id = '' AND avatar_path = ? AND profile_enriched = ?", Vars: []any{profile.AvatarPath, profile.ProfileEnriched},
			}}}
		}
		conflict.DoUpdates = clause.Assignments(updates)
		result := s.db.WithContext(ctx).Clauses(conflict).Create(&model.JavActorProfile{
			PersonID: profile.PersonID, Name: profile.Name, AvatarPath: localPath, ProfileEnriched: true,
		})
		if result.Error != nil {
			return "", result.Error
		}
		if result.RowsAffected == 0 {
			return "", nil
		}
		return localPath, nil
	}
	if lastErr != nil {
		return "", lastErr
	}
	return "", errors.New("头像下载失败")
}

// One cancellable worker per server, with at most one pending pass per library.
// Browsing the catalog never makes an external request.
func (q *JavQueueService) schedulePortraits(libraryID string) {
	if q.assets == nil || q.assets.scraper == nil || libraryID == "" {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.rootCtx.Err() != nil || !q.cfg.AdultScraper.Enabled {
		return
	}
	if q.portraitPending == nil {
		q.portraitPending = make(map[string]bool)
	}
	q.portraitPending[libraryID] = true
	if q.portraitCancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(q.rootCtx)
	q.portraitCancel = cancel
	q.wg.Add(1)
	go func() {
		defer q.wg.Done()
		defer cancel()
		for {
			q.mu.Lock()
			var id string
			for key := range q.portraitPending {
				id = key
				break
			}
			if id == "" || ctx.Err() != nil {
				q.portraitCancel = nil
				q.mu.Unlock()
				return
			}
			delete(q.portraitPending, id)
			q.mu.Unlock()
			q.fillMissingPortraits(ctx, id)
		}
	}()
}

func (q *JavQueueService) fillMissingPortraits(ctx context.Context, libraryID string) {
	db := q.db.WithContext(ctx)
	allowed := func() bool {
		var lib model.Library
		return ctx.Err() == nil && db.Take(&lib, "id = ?", libraryID).Error == nil && q.canAutoScrapeOnline(&lib)
	}
	if !allowed() {
		return
	}
	var actors []struct {
		PersonID, Name, OrigName, ProfileURL, ChineseName, AvatarPath string
		ProfileEnriched                                               bool
	}
	err := javActorCredits(db, []string{libraryID}).
		Joins("JOIN people p ON p.id=mp.person_id").
		Joins("LEFT JOIN jav_actor_profiles ap ON ap.person_id=p.id").
		Where("COALESCE(ap.cover_work_id,'') = ''").
		Select("p.id AS person_id,p.name,p.orig_name,p.profile_url,ap.chinese_name,ap.avatar_path,ap.profile_enriched").
		Group("p.id").Order("COUNT(DISTINCT wf.work_id) DESC, p.id").Scan(&actors).Error
	if err != nil {
		return
	}
	client := q.assets.scraper.getEffectiveHTTPClient()
	for _, a := range actors {
		if ctx.Err() != nil {
			return
		}
		if localPortrait(a.AvatarPath) || localPortrait(a.ProfileURL) {
			continue
		}
		if !allowed() {
			return
		}
		urls, err := q.assets.portraits.Lookup(ctx, client, a.Name, a.OrigName, a.ChineseName)
		if err != nil {
			return
		} // one unavailable index should not trigger a request per actor
		if len(urls) == 0 {
			continue
		}
		if len(urls) > 3 {
			urls = urls[:3]
		}
		if !allowed() {
			return
		}
		prof := model.JavActorProfile{PersonID: a.PersonID, Name: a.Name, AvatarPath: a.AvatarPath, ProfileEnriched: a.ProfileEnriched}
		_, err = q.assets.saveGfriendsPortrait(ctx, prof, urls, false)
		if err != nil && ctx.Err() == nil {
			q.logger.Debug("未能补齐演员头像，保留原资料")
		}
	}
}
