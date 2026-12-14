package service

import "testing"

func TestJavParserSection42Matrix(t *testing.T) {
	t.Run("ssis001 with leading zero and chinese sub", func(t *testing.T) {
		res := ParseCodeDetailed("/media/[Group] ssis001-C.1080p.mkv", JavParseOptions{})
		if res.Status != "recognized" || !res.AutoBindable {
			t.Fatalf("expected recognized auto-bindable, got %+v", res)
		}
		if res.CanonicalCode != "SSIS-001" {
			t.Fatalf("expected SSIS-001, got %q", res.CanonicalCode)
		}
		if !res.HasChnSub {
			t.Fatalf("expected HasChnSub=true, got %+v", res)
		}
		if res.VersionTag != "1080p" {
			t.Fatalf("expected VersionTag=1080p, got %q", res.VersionTag)
		}
	})

	t.Run("multi-part CD1 and part2", func(t *testing.T) {
		r1 := ParseCodeDetailed("/media/MIDV_123-CD1.mp4", JavParseOptions{})
		r2 := ParseCodeDetailed("/media/MIDV-123.part2.mkv", JavParseOptions{})
		if r1.CanonicalCode != "MIDV-123" || r1.PartIndex != 1 {
			t.Fatalf("unexpected part 1: %+v", r1)
		}
		if r2.CanonicalCode != "MIDV-123" || r2.PartIndex != 2 {
			t.Fatalf("unexpected part 2: %+v", r2)
		}
	})

	t.Run("multi-version 2160p and 1080p not stacked as parts", func(t *testing.T) {
		r1 := ParseCodeDetailed("/media/MIDV-123.2160p.mp4", JavParseOptions{})
		r2 := ParseCodeDetailed("/media/MIDV-123.1080p.mkv", JavParseOptions{})
		if r1.CanonicalCode != "MIDV-123" || r2.CanonicalCode != "MIDV-123" {
			t.Fatalf("expected MIDV-123 for both versions: %+v %+v", r1, r2)
		}
		if r1.PartIndex != 0 || r2.PartIndex != 0 {
			t.Fatalf("versions must not be treated as parts: %+v %+v", r1, r2)
		}
		if r1.VersionTag != "2160p" || r2.VersionTag != "1080p" {
			t.Fatalf("expected distinct version tags: %q vs %q", r1.VersionTag, r2.VersionTag)
		}
	})

	t.Run("FC2PPV normalized to FC2-PPV", func(t *testing.T) {
		res := ParseCodeDetailed("/media/FC2PPV-1234567.mp4", JavParseOptions{})
		if res.CanonicalCode != "FC2-PPV-1234567" || res.CodeType != "fc2" {
			t.Fatalf("unexpected FC2 result: %+v", res)
		}
	})

	t.Run("HEYZO and 259LUXU preserve full prefix", func(t *testing.T) {
		r1 := ParseCodeDetailed("/media/HEYZO-1234.mp4", JavParseOptions{})
		r2 := ParseCodeDetailed("/media/259LUXU-1456.mkv", JavParseOptions{})
		if r1.CanonicalCode != "HEYZO-1234" || !r1.AutoBindable {
			t.Fatalf("unexpected HEYZO result: %+v", r1)
		}
		if r2.CanonicalCode != "259LUXU-1456" || !r2.AutoBindable {
			t.Fatalf("unexpected 259LUXU result: %+v", r2)
		}
		// 同步核对 ParseCodeEnhanced 不再误删 HEYZO
		enh := ParseCodeEnhanced("HEYZO-1234.mp4")
		if enh.Number != "HEYZO-1234" {
			t.Fatalf("ParseCodeEnhanced broke HEYZO: %+v", enh)
		}
	})

	t.Run("numeric 123456_789 requires review without source evidence", func(t *testing.T) {
		res := ParseCodeDetailed("/media/123456_789.mp4", JavParseOptions{})
		if res.Status != "needs_review" || res.AutoBindable {
			t.Fatalf("numeric code should require review: %+v", res)
		}
		if res.CanonicalCode != "123456-789" || res.CodeType != "numeric" {
			t.Fatalf("unexpected numeric code: %+v", res)
		}
	})

	t.Run("multiple codes return two candidates and forbid auto-bind", func(t *testing.T) {
		res := ParseCodeDetailed("/media/ABC-123 XYZ-456.mp4", JavParseOptions{})
		if res.Status != "needs_review" || res.AutoBindable {
			t.Fatalf("multiple codes must not auto-bind: %+v", res)
		}
		if len(res.Candidates) != 2 {
			t.Fatalf("expected 2 candidates, got %+v", res.Candidates)
		}
	})

	t.Run("exact code equivalence rejects ABC-123 vs ABC-1234", func(t *testing.T) {
		if CodesEquivalent("ABC-123", "ABC-1234") {
			t.Fatal("ABC-123 must never match ABC-1234")
		}
		if !CodesEquivalent("SSIS-001", "ssis001") {
			t.Fatal("SSIS-001 should match ssis001")
		}
		if !CodesEquivalent("FC2-PPV-1234567", "FC2-1234567") {
			t.Fatal("FC2-PPV-1234567 should match FC2-1234567")
		}
	})

	t.Run("normal movies, tv episodes, camera files zero hit", func(t *testing.T) {
		samples := []string{
			"/media/Travel/Avatar.2009.1080p.BluRay.x265.mkv",
			"/media/Show.S01E02.mkv",
			"/media/IMG_20251201.mp4",
		}
		for _, sample := range samples {
			res := ParseCodeDetailed(sample, JavParseOptions{})
			if res.Status != "unrecognized" || res.AutoBindable || res.CanonicalCode != "" {
				t.Fatalf("non-jav sample %q should be unrecognized, got %+v", sample, res)
			}
			enh := ParseCodeEnhanced(sample)
			if enh.IsAdult || enh.Number != "" {
				t.Fatalf("ParseCodeEnhanced false positive on %q: %+v", sample, enh)
			}
		}
	})

	t.Run("parent directory fallback only when unique", func(t *testing.T) {
		unique := ParseCodeDetailed("C:\\NAS\\ABC-123\\clip.mp4", JavParseOptions{SiblingVideoCount: 1})
		if unique.Status != "recognized" || !unique.AutoBindable || unique.CanonicalCode != "ABC-123" || unique.Source != "parent_dir" {
			t.Fatalf("unique parent dir should resolve ABC-123: %+v", unique)
		}
		shared := ParseCodeDetailed("webdav://nas/jav/ABC-123/clip.mp4", JavParseOptions{SiblingVideoCount: 3})
		if shared.Status != "needs_review" || shared.AutoBindable || shared.Reason != "shared_parent_dir" {
			t.Fatalf("shared parent dir must stay needs_review: %+v", shared)
		}
	})
}
