package service

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/glebarez/sqlite"
	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/model"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func TestNormalizeCupAndParseIdolMeasurements(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"d", "D"},
		{"D", "D"},
		{"D杯", "D"},
		{"D Cup", "D"},
		{"Gカップ", "G"},
		{"  j cup  ", "J"},
		{"T〇-B〇-W〇-H〇", ""},
		{"T170 / B101-W59-H91", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := NormalizeCupLetter(tc.in); got != tc.want {
			t.Fatalf("NormalizeCupLetter(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	h, b, w, hi, cup := parseIdolMeasurements("T165 / B92(Gカップ) / W58 / H88")
	if h != 165 || b != 92 || w != 58 || hi != 88 || cup != "G" {
		t.Fatalf("unexpected parseIdolMeasurements: h=%d b=%d w=%d hi=%d cup=%q", h, b, w, hi, cup)
	}

	h, b, w, hi, cup = parseIdolMeasurements("T170 / B101( Jカップ ) / W59 / H91 / S")
	if h != 170 || b != 101 || w != 59 || hi != 91 || cup != "J" {
		t.Fatalf("unexpected minnano measurements: h=%d b=%d w=%d hi=%d cup=%q", h, b, w, hi, cup)
	}

	h, b, w, hi, cup = parseIdolMeasurements("T〇-B〇-W〇-H〇")
	if h != 0 || b != 0 || w != 0 || hi != 0 || cup != "" {
		t.Fatalf("expected empty measurements for placeholder, got h=%d b=%d w=%d hi=%d cup=%q", h, b, w, hi, cup)
	}

	if d := parseIdolBirthDateString("2001年08月07日"); d != "2001-08-07" {
		t.Fatalf("unexpected birth date: %q", d)
	}
}

func TestAVWikiNameExtractionAndUTF8Sanitize(t *testing.T) {
	reading, roman := extractAVWikiNameParts("瀬戸環奈（せとかんな）- kanna seto")
	if reading != "せとかんな" || roman != "kanna seto" || !utf8.ValidString(roman) {
		t.Fatalf("extractAVWikiNameParts failed: reading=%q roman=%q", reading, roman)
	}

	reading2, roman2 := extractAVWikiNameParts("白上咲花（しらかみえみか）- emika shirakami")
	if reading2 != "しらかみえみか" || roman2 != "emika shirakami" {
		t.Fatalf("extractAVWikiNameParts #2 failed: reading=%q roman=%q", reading2, roman2)
	}

	// Simulate legacy corrupted bytes (\xbc\x89 = tail of fullwidth '）') and replacement char
	if got := cleanCorruptedRomanName("\xbc\x89- kanna seto"); got != "kanna seto" {
		t.Fatalf("cleanCorruptedRomanName raw bytes = %q, want %q", got, "kanna seto")
	}
	if got := cleanCorruptedRomanName("\uFFFD- emika shirakami"); got != "emika shirakami" {
		t.Fatalf("cleanCorruptedRomanName FFFD = %q, want %q", got, "emika shirakami")
	}
}

func TestSanitizeCorruptedActorProfiles(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.JavActorProfile{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	seed := []model.JavActorProfile{
		{PersonID: "p1", Name: "瀬戸環奈", RomanName: "\xbc\x89- kanna seto", HeightCM: 170, Bust: 101},
		{PersonID: "p2", Name: "白上咲花", RomanName: "\uFFFD- emika shirakami", Cup: "T"},
		{PersonID: "p3", Name: "未歩なな", RomanName: "nana miho", Cup: "D", Bust: 86},
	}
	for _, p := range seed {
		if err := db.Create(&p).Error; err != nil {
			t.Fatalf("seed %s: %v", p.PersonID, err)
		}
	}

	SanitizeCorruptedActorProfiles(db)

	var got1, got2, got3 model.JavActorProfile
	_ = db.First(&got1, "person_id = ?", "p1").Error
	_ = db.First(&got2, "person_id = ?", "p2").Error
	_ = db.First(&got3, "person_id = ?", "p3").Error

	if got1.RomanName != "kanna seto" || !utf8.ValidString(got1.RomanName) {
		t.Fatalf("p1 not sanitized: %q", got1.RomanName)
	}
	if got2.RomanName != "emika shirakami" || got2.Cup != "" {
		t.Fatalf("p2 not sanitized: roman=%q cup=%q", got2.RomanName, got2.Cup)
	}
	if got3.RomanName != "nana miho" || got3.Cup != "D" {
		t.Fatalf("p3 should remain untouched: roman=%q cup=%q", got3.RomanName, got3.Cup)
	}
}

func TestCleanWikiValueAndAliases(t *testing.T) {
	raw := "Setokan（{{lang|ja|セトカン}}）<ref name=\"n1\">{{Cite news|title=foo}}</ref><br/>萌名"
	cleaned := cleanWikiValue(raw)
	if cleaned == "" || cleaned == raw {
		t.Fatalf("unexpected cleanWikiValue: %q", cleaned)
	}
	aliases := splitIdolAliases("しらかみ えみか、えみえみ、 - - - 、白上咲花", "白上咲花")
	if len(aliases) != 2 || aliases[0] != "しらかみ えみか" || aliases[1] != "えみえみ" {
		t.Fatalf("unexpected splitIdolAliases: %#v", aliases)
	}
}

func TestOfflineIdolIndexLookupAndBackfill(t *testing.T) {
	var fixture bytes.Buffer
	zw := gzip.NewWriter(&fixture)
	if _, err := zw.Write([]byte(`[{"name":"架空テスト","roman_name":"fictional test","chinese_name":"虚构测试","aliases":["虚构测试"],"birth_date":"2004-05-10","height_cm":170,"bust":100,"waist":55,"hips":90}]`)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	old := offlineIdolsGZ
	offlineIdolsGZ = fixture.Bytes()
	offlineIdolOnce = sync.Once{}
	t.Cleanup(func() { offlineIdolsGZ = old; offlineIdolOnce = sync.Once{}; offlineIdolIndex = nil })
	p1 := lookupIdolProfileOffline("架空テスト")
	if p1 == nil || p1.ChineseName != "虚构测试" || p1.HeightCM != 170 || p1.RomanName != "fictional test" {
		t.Fatalf("unexpected offline lookup by jp name: %+v", p1)
	}
	p2 := lookupIdolProfileOffline("虚构测试")
	if p2 == nil || p2.JapaneseName != "架空テスト" {
		t.Fatalf("unexpected offline lookup by zh name: %+v", p2)
	}
	p3 := lookupIdolProfileOffline("fictional test")
	if p3 == nil {
		t.Fatalf("unexpected offline lookup by roman name: %+v", p3)
	}

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.Library{}, &model.Media{}, &model.Person{}, &model.MediaPerson{}, &model.JavActorProfile{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	_ = db.Create(&model.Library{ID: "lib-1", Name: "JAV", Path: "/jav", Type: "movie", ContentMode: "jav"}).Error
	_ = db.Create(&model.Media{ID: "m-1", LibraryID: "lib-1", Title: "SONE-720", FilePath: "/jav/SONE-720.mp4"}).Error
	_ = db.Create(&model.Person{ID: "per-1", Name: "架空テスト"}).Error
	_ = db.Create(&model.MediaPerson{MediaID: "m-1", PersonID: "per-1", Role: "actor"}).Error

	BackfillOfflineIdolProfiles(db)

	var prof model.JavActorProfile
	if err := db.First(&prof, "person_id = ?", "per-1").Error; err != nil {
		t.Fatalf("expected backfilled profile: %v", err)
	}
	if prof.ChineseName != "虚构测试" || prof.HeightCM != 170 || prof.BirthDate != "2004-05-10" {
		t.Fatalf("unexpected backfilled profile values: %+v", prof)
	}
}

func TestGfriendsExpandMirrorURLsAndAutoProxy(t *testing.T) {
	gc := &GfriendsClient{activeBase: gfriendsBaseURL}
	urls := gc.expandMirrorURLs([]string{gfriendsBaseURL + "Content/0-STUDIO/test.jpg"})
	if len(urls) != len(gfriendsMirrorBases) {
		t.Fatalf("expected %d mirror urls, got %d: %v", len(gfriendsMirrorBases), len(urls), urls)
	}

	custom := &GfriendsClient{}
	customOut := custom.expandMirrorURLs([]string{"http://127.0.0.1:9999/Content/test.jpg"})
	if len(customOut) != 1 || customOut[0] != "http://127.0.0.1:9999/Content/test.jpg" {
		t.Fatalf("custom url should stay untouched: %v", customOut)
	}

	cfg := &config.Config{}
	cfg.Secrets.TMDbNetworkProxy = "http://127.0.0.1:7890"
	scraper := NewAdultScraperService(cfg, nil, zap.NewNop().Sugar())
	c := scraper.getEffectiveHTTPClient()
	tr, ok := c.Transport.(*http.Transport)
	if !ok || tr.Proxy == nil {
		t.Fatal("expected inherited TMDb proxy transport")
	}
	req, _ := http.NewRequest(http.MethodGet, "https://example.com", nil)
	pu, err := tr.Proxy(req)
	if err != nil || pu == nil || pu.String() != "http://127.0.0.1:7890" {
		t.Fatalf("expected proxy http://127.0.0.1:7890, got %v err=%v", pu, err)
	}
}
