package service

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

type seriesEnv struct {
	t     *testing.T
	db    *gorm.DB
	repos *repository.Repositories
	svc   *CollectionService
}

func newSeriesEnv(t *testing.T) *seriesEnv {
	t.Helper()
	db := setupTestDB(t)
	repos := repository.NewRepositories(db)
	logger := zap.NewNop().Sugar()
	e := &seriesEnv{t: t, db: db, repos: repos, svc: NewCollectionService(repos.MovieCollection, repos.Media, logger)}
	for _, id := range []string{"libA", "libB"} {
		if err := db.Create(&model.Library{ID: id, Name: id, Path: "/" + id, Type: "movie"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	return e
}

func (e *seriesEnv) movie(id, lib, title string, tmdbID int) {
	e.t.Helper()
	m := model.Media{ID: id, LibraryID: lib, Title: title, MediaType: "movie", TMDbID: tmdbID,
		FilePath: "/" + lib + "/" + id + ".mkv", FileSize: 100, Year: 2005, PosterPath: "/p/" + id + ".jpg"}
	if err := e.db.Create(&m).Error; err != nil {
		e.t.Fatal(err)
	}
}

func (e *seriesEnv) tmdb(id string, movieID, collID int, name string) {
	e.svc.RecordTMDbCollection(id, movieID, collID, name)
}

func (e *seriesEnv) sync() *SeriesSyncResult {
	e.t.Helper()
	res, err := e.svc.SyncMetadataCollections()
	if err != nil {
		e.t.Fatal(err)
	}
	return res
}

func (e *seriesEnv) collections() []model.MovieCollection {
	var out []model.MovieCollection
	e.db.Order("series_key").Find(&out)
	return out
}

func (e *seriesEnv) media(id string) model.Media {
	var m model.Media
	e.db.First(&m, "id = ?", id)
	return m
}

func TestSeriesSameTMDbCollectionGroupsDifferentTitles(t *testing.T) {
	e := newSeriesEnv(t)
	e.movie("bb", "libA", "蝙蝠侠：侠影之谜", 272)
	e.movie("dk", "libA", "黑暗骑士", 155)
	e.movie("bat89", "libA", "蝙蝠侠：侠影之谜 重制", 268) // 片名相似，但合集 ID 不同
	e.tmdb("bb", 272, 263, "黑暗骑士三部曲")
	e.tmdb("dk", 155, 263, "黑暗骑士三部曲")
	e.tmdb("bat89", 268, 948, "蝙蝠侠合集")

	res := e.sync()
	colls := e.collections()
	if res.Created != 1 || len(colls) != 1 {
		t.Fatalf("应只建一个系列，created=%d colls=%+v", res.Created, colls)
	}
	c := colls[0]
	if c.SeriesKey != "tmdb:263" || c.Source != model.CollectionSourceTMDb || c.TMDbCollID != 263 || c.Name != "黑暗骑士三部曲" {
		t.Fatalf("系列身份/名称不对: %+v", c)
	}
	if e.media("bb").CollectionID != c.ID || e.media("dk").CollectionID != c.ID {
		t.Fatal("两部影片应归入同一组")
	}
	if m := e.media("bat89"); m.CollectionID != "" {
		t.Fatalf("合集 ID 不同不应合并: %+v", m)
	}
	if e.media("bb").CollectionOrigin != model.CollectionOriginMetadata {
		t.Fatal("应标记为元数据写入")
	}
}

func TestSeriesSyncIsIdempotentAndFailuresNeverUnlink(t *testing.T) {
	e := newSeriesEnv(t)
	e.movie("a", "libA", "A", 1)
	e.movie("b", "libA", "B", 2)
	e.tmdb("a", 1, 10, "系列")
	e.tmdb("b", 2, 10, "系列")
	e.sync()
	first := e.collections()
	e.sync()
	e.sync()
	if got := e.collections(); len(got) != 1 || got[0].ID != first[0].ID {
		t.Fatalf("重复运行不应重复建组: %+v", got)
	}
	// 临时刮削失败 / 限流 / 空响应 / 字段缺失：都表现为「没有新证据」，不得解除
	e.tmdb("a", 1, 0, "")
	e.tmdb("a", 0, 0, "")
	res := e.sync()
	if e.media("a").CollectionID != first[0].ID || e.media("b").CollectionID != first[0].ID || res.Created != 0 {
		t.Fatal("缺失证据不应解除既有关系")
	}
}

func TestSeriesVersionsOfSameFilmCountOnce(t *testing.T) {
	e := newSeriesEnv(t)
	e.movie("v1", "libA", "Film One", 7)
	e.movie("v2", "libA", "Film One 4K", 7) // 同 TMDb 电影 ID 的另一个版本
	e.tmdb("v1", 7, 99, "Collection")
	e.tmdb("v2", 7, 99, "Collection")
	e.sync()
	if len(e.collections()) != 0 {
		t.Fatal("同片双版本不应凑够两部")
	}
	e.movie("other", "libA", "Film Two", 8)
	e.tmdb("other", 8, 99, "Collection")
	e.sync()
	colls := e.collections()
	if len(colls) != 1 {
		t.Fatalf("应建组: %+v", colls)
	}
	c := colls[0]
	if got, _ := e.repos.MovieCollection.FindRawByID(c.ID); got.MediaCount != 2 || got.FileCount != 3 {
		t.Fatalf("应 2 部 / 3 个文件, got media=%d file=%d", got.MediaCount, got.FileCount)
	}
}

func writeNFO(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestNFOSeriesHintFormats(t *testing.T) {
	dir := t.TempDir()
	nfo := NewNFOService(zap.NewNop().Sugar())
	cases := []struct {
		body string
		id   int
		name string
	}{
		{`<movie><title>x</title><set><name>系列甲</name></set><collectionnumber>263</collectionnumber></movie>`, 263, "系列甲"},
		{`<movie><set>Text Set</set></movie>`, 0, "Text Set"},
		{`<movie><tmdbcollectionid>5</tmdbcollectionid></movie>`, 5, ""},
		{`<movie><set tmdbcolid="9"><name>N</name></set></movie>`, 9, "N"},
		{`<movie><title>x</title><collectionnumber>oops</collectionnumber></movie>`, 0, ""},
	}
	for i, c := range cases {
		p := writeNFO(t, dir, fmt.Sprintf("%d.nfo", i), c.body)
		id, name, err := nfo.ParseSeriesHint(p)
		if err != nil || id != c.id || name != c.name {
			t.Fatalf("case %d: id=%d name=%q err=%v", i, id, name, err)
		}
		var m model.Media
		if err := nfo.ParseMovieNFO(p, &m); err != nil || m.NFOCollID != c.id || m.NFOSetName != c.name {
			t.Fatalf("case %d ParseMovieNFO: %+v %v", i, m, err)
		}
	}
}

func TestNFOWorksOfflineAndSetNamesStayInLibrary(t *testing.T) {
	e := newSeriesEnv(t)
	// 无网：只有 NFO 证据
	for _, id := range []string{"a1", "a2"} {
		e.movie(id, "libA", "T-"+id, 0)
		e.svc.RecordNFOSeries(id, 0, "My Saga")
	}
	e.movie("b1", "libB", "T-b1", 0)
	e.svc.RecordNFOSeries("b1", 0, "My Saga") // 另一库同名，仅 1 部
	e.movie("t1", "libA", "T-t1", 50)
	e.movie("t2", "libA", "T-t2", 51)
	e.tmdb("t1", 50, 700, "My Saga") // 同名 TMDb 合集
	e.tmdb("t2", 51, 700, "My Saga")
	e.sync()

	byKey := map[string]model.MovieCollection{}
	for _, c := range e.collections() {
		byKey[c.SeriesKey] = c
	}
	if len(byKey) != 2 {
		t.Fatalf("应有 nfo_set(libA) 与 tmdb:700 两个，got %+v", byKey)
	}
	nfoColl := byKey["nfo_set:libA:mysaga"]
	if nfoColl.ID == "" || nfoColl.Source != model.CollectionSourceNFOSet || nfoColl.Name != "My Saga" {
		t.Fatalf("nfo_set 系列不对: %+v", nfoColl)
	}
	if e.media("b1").CollectionID != "" {
		t.Fatal("同名 set 不得跨库合并")
	}
	if e.media("a1").CollectionID == e.media("t1").CollectionID {
		t.Fatal("同名 NFO set 与 TMDb 合集不得自动合并")
	}
}

func TestNFOExplicitIDGroupsAndConflictKeepsState(t *testing.T) {
	e := newSeriesEnv(t)
	e.movie("n1", "libA", "N1", 0)
	e.movie("n2", "libA", "N2", 0)
	e.svc.RecordNFOSeries("n1", 321, "")
	e.svc.RecordNFOSeries("n2", 321, "")
	e.sync()
	colls := e.collections()
	if len(colls) != 1 || colls[0].SeriesKey != "tmdb:321" {
		t.Fatalf("NFO 明确 ID 应归组: %+v", colls)
	}
	// TMDb 与 NFO 的明确 ID 冲突：保持现状并记录
	e.movie("c1", "libA", "C1", 60)
	e.svc.RecordNFOSeries("c1", 321, "")
	e.tmdb("c1", 60, 999, "Other")
	res := e.sync()
	if res.Conflicts != 1 || e.media("c1").CollectionID != "" {
		t.Fatalf("冲突不应写入: %+v", res)
	}
	var ev model.MediaSeriesEvidence
	e.db.First(&ev, "media_id = ?", "c1")
	if ev.ConflictNote == "" {
		t.Fatal("冲突应被记录")
	}
	// 已经归组的影片后来出现冲突：不迁移
	cur := e.media("n1").CollectionID
	e.tmdb("n1", 0, 0, "")
	e.db.Model(&model.Media{}).Where("id = ?", "n1").Update("TMDbID", 70)
	e.tmdb("n1", 70, 888, "X")
	e.sync()
	if e.media("n1").CollectionID != cur {
		t.Fatal("冲突时不得静默迁移已有关系")
	}
}

func TestStaleTMDbEvidenceIgnoredAfterRematch(t *testing.T) {
	e := newSeriesEnv(t)
	e.movie("a", "libA", "A", 1)
	e.movie("b", "libA", "B", 2)
	e.tmdb("a", 1, 5, "S")
	e.tmdb("b", 2, 5, "S")
	e.db.Model(&model.Media{}).Where("id = ?", "b").Update("TMDbID", 3) // 重新匹配到另一部电影
	e.sync()
	if len(e.collections()) != 0 {
		t.Fatal("影片已换成别的 TMDb 电影，旧证据不应再使用")
	}
}

func TestManualEditsAndLegacyCollectionsSurviveRescan(t *testing.T) {
	e := newSeriesEnv(t)
	for i, id := range []string{"a", "b", "c"} {
		e.movie(id, "libA", "F"+id, i+1)
		e.tmdb(id, i+1, 40, "Original Series")
	}
	e.sync()
	coll := e.collections()[0]

	// 用户改名
	if err := e.svc.UpdateCollection(coll.ID, "我的系列", "简介"); err != nil {
		t.Fatal(err)
	}
	// 用户移除 c
	if err := e.svc.RemoveMediaFromCollection(coll.ID, "c"); err != nil {
		t.Fatal(err)
	}
	e.tmdb("a", 1, 40, "Renamed By Source")
	e.sync()
	e.sync()
	got, _ := e.repos.MovieCollection.FindRawByID(coll.ID)
	if got.Name != "我的系列" || !got.NameLocked {
		t.Fatalf("用户改名被覆盖: %+v", got)
	}
	if e.media("c").CollectionID != "" {
		t.Fatal("用户移除的关联被加回")
	}

	// 手动合集 + 手动加入 + 旧版合集
	manual, err := e.svc.CreateCollection("手动", []string{"c"})
	if err != nil {
		t.Fatal(err)
	}
	e.movie("legacyfilm", "libA", "Legacy 1", 100)
	e.movie("legacyfilm2", "libA", "Legacy 2", 101)
	legacy := model.MovieCollection{ID: "legacy", Name: "旧版按片名", AutoMatched: true, MediaCount: 2}
	e.db.Create(&legacy)
	e.db.Model(&model.Media{}).Where("id IN ?", []string{"legacyfilm", "legacyfilm2"}).Update("collection_id", "legacy")
	e.tmdb("legacyfilm", 100, 77, "新元数据系列")
	e.tmdb("legacyfilm2", 101, 77, "新元数据系列")
	e.tmdb("c", 3, 40, "Original Series")
	res, _ := e.svc.ReMatchCollectionsDetailed() // 旧「重建合集」
	if e.media("c").CollectionID != manual.ID {
		t.Fatal("手动归组被后台覆盖")
	}
	if e.media("legacyfilm").CollectionID != "legacy" {
		t.Fatal("旧版合集成员被改动")
	}
	var legacyStill model.MovieCollection
	if e.db.First(&legacyStill, "id = ?", "legacy").Error != nil || legacyStill.Source != model.CollectionSourceLegacy {
		t.Fatal("旧版合集应保留且来源为旧版")
	}
	foundPending := false
	for _, p := range res.Pending {
		if p.MediaID == "legacyfilm" && p.CurrentCollectionID == "legacy" {
			foundPending = true
		}
	}
	if !foundPending {
		t.Fatalf("旧版与新元数据冲突应输出待处理: %+v", res.Pending)
	}

	// 用户手动加回后再被排除撤销
	if err := e.svc.AddMediaToCollection(coll.ID, "c"); err != nil {
		t.Fatal(err)
	}
	e.sync()
	if e.media("c").CollectionID != coll.ID || e.media("c").CollectionOrigin != model.CollectionOriginManual {
		t.Fatal("手动加入应保留")
	}
}

func TestDeletingMetadataSeriesIsNotRecreated(t *testing.T) {
	e := newSeriesEnv(t)
	e.movie("a", "libA", "A", 1)
	e.movie("b", "libA", "B", 2)
	e.tmdb("a", 1, 3, "S")
	e.tmdb("b", 2, 3, "S")
	e.sync()
	if err := e.svc.DeleteCollection(e.collections()[0].ID); err != nil {
		t.Fatal(err)
	}
	e.sync()
	if len(e.collections()) != 0 {
		t.Fatal("用户删除后不应自动重建")
	}
}

func TestNameFallbackAndNoTitleInference(t *testing.T) {
	if got := pickSeriesName([]string{"Dark Knight Collection", "黑暗骑士三部曲", ""}); got != "黑暗骑士三部曲" {
		t.Fatalf("应优先中文名: %q", got)
	}
	if got := pickSeriesName([]string{"Dark Knight Collection", ""}); got != "Dark Knight Collection" {
		t.Fatalf("无中文名应回退原名: %q", got)
	}
	e := newSeriesEnv(t)
	e.movie("a", "libA", "蝙蝠侠：侠影之谜", 1)
	e.movie("b", "libA", "蝙蝠侠：黑暗骑士", 2)
	e.tmdb("a", 1, 8, "Dark Knight Collection")
	e.tmdb("b", 2, 8, "Dark Knight Collection")
	e.sync()
	colls := e.collections()
	if len(colls) != 1 || colls[0].Name != "Dark Knight Collection" {
		t.Fatalf("应回退到来源原名: %+v", colls)
	}
	list, _, _ := e.svc.ListCollectionsWithOptions(1, 20, "", "", "libA")
	if len(list) != 1 || list[0].NameZh != "" {
		t.Fatalf("不得用单部影片中文名冒充系列名: %+v", list)
	}
}

func TestSeriesVisibilityPerLibraryAndPermission(t *testing.T) {
	e := newSeriesEnv(t)
	// 同一 TMDb 合集：libA 两部，libB 一部
	e.movie("a1", "libA", "A1", 1)
	e.movie("a2", "libA", "A2", 2)
	e.movie("b1", "libB", "B1", 3)
	for i, id := range []string{"a1", "a2", "b1"} {
		e.tmdb(id, i+1, 600, "共享系列")
	}
	e.sync()
	coll := e.collections()[0]

	onlyA := e.svc.ForCatalog(repository.NewLibraryCatalog(e.db, []string{"libA"}))
	onlyB := e.svc.ForCatalog(repository.NewLibraryCatalog(e.db, []string{"libB"}))
	both := e.svc.ForCatalog(repository.NewLibraryCatalog(e.db, []string{"libA", "libB"}))

	list, total, err := onlyA.ListCollectionsWithOptions(1, 20, "", "", "libA")
	if err != nil || total != 1 || list[0].MediaCount != 2 {
		t.Fatalf("libA 用户应看到 2 部: total=%d %+v err=%v", total, list, err)
	}
	if d, err := onlyA.ForLibrary("libA").GetCollectionDetail(coll.ID); err != nil || len(d.Media) != 2 {
		t.Fatalf("libA 详情应只含 libA 成员: %+v %v", d, err)
	}
	// 只有 libB 权限：本库仅 1 部，不展示；详情与封面不可见
	if _, total, _ := onlyB.ListCollectionsWithOptions(1, 20, "", "", "libB"); total != 0 {
		t.Fatalf("libB 单部不应展示，total=%d", total)
	}
	if _, err := onlyB.ForLibrary("libB").GetCollectionDetail(coll.ID); err == nil {
		t.Fatal("libB 用户不应取到详情")
	}
	if p, _ := onlyB.ForLibrary("libB").GetCollectionPosterPath(coll.ID); p != "" {
		t.Fatalf("不得泄露封面: %q", p)
	}
	// 无 libA 权限的用户用 libA 的 library_id 也拿不到
	if _, total, _ := onlyB.ListCollectionsWithOptions(1, 20, "", "", "libA"); total != 0 {
		t.Fatal("未授权库不得列出")
	}
	if _, err := onlyB.ForLibrary("libA").GetCollectionDetail(coll.ID); err == nil {
		t.Fatal("未授权库详情不得返回")
	}
	// 两库都授权：在不限定库时才合并计数
	if d, err := both.GetCollectionDetail(coll.ID); err != nil || len(d.Media) != 3 {
		t.Fatalf("both: %+v %v", d, err)
	}
	if _, err := onlyB.GetCollectionByMediaID("a1"); err == nil {
		t.Fatal("未授权影片的合集入口不得返回")
	}
}

func TestExistingDatabaseUpgradeKeepsCollections(t *testing.T) {
	db, err := openRawSQLite(t)
	if err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`CREATE TABLE movie_collections (id text PRIMARY KEY, name text NOT NULL, overview text, poster_path text, tmdb_coll_id integer, media_count integer, file_count integer, auto_matched numeric DEFAULT true, year_range text, created_at datetime, updated_at datetime)`,
		`INSERT INTO movie_collections (id,name,media_count,file_count,auto_matched) VALUES ('old','逃学威龙',2,2,1)`,
		`INSERT INTO movie_collections (id,name,media_count,file_count,auto_matched) VALUES ('hand','手动',1,1,0)`,
	}
	for _, s := range stmts {
		if err := db.Exec(s).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := model.AutoMigrate(db); err != nil {
		t.Fatalf("升级迁移失败: %v", err)
	}
	if err := model.AutoMigrate(db); err != nil {
		t.Fatalf("重复迁移失败: %v", err)
	}
	var old model.MovieCollection
	db.First(&old, "id = ?", "old")
	if old.Name != "逃学威龙" || old.Source != "" || old.SeriesKey != "" || old.NameLocked {
		t.Fatalf("旧合集应原样保留为旧版自动归组: %+v", old)
	}
	if !db.Migrator().HasTable(&model.MediaSeriesEvidence{}) || !db.Migrator().HasColumn(&model.Media{}, "collection_origin") {
		t.Fatal("新表/新列未创建")
	}
}

func openRawSQLite(t *testing.T) (*gorm.DB, error) {
	t.Helper()
	return gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
}
