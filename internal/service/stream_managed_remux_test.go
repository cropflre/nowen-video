package service

import (
	"testing"

	"github.com/nowen-video/nowen-video/internal/model"
)

func TestManagedRemuxModeCopiesCompatibleAudio(t *testing.T) {
	for _, codec := range []string{"", "aac", "mp3"} {
		mode, ok := managedRemuxMode(&model.Media{VideoCodec: "h264", AudioCodec: codec})
		if !ok || mode != ManagedRemuxCopyAudio {
			t.Fatalf("audio=%q mode=%q ok=%v", codec, mode, ok)
		}
	}
}

func TestManagedRemuxModeTranscodesOnlyIncompatibleAudio(t *testing.T) {
	for _, codec := range []string{"dts", "truehd", "flac", "opus", "ac3", "eac3"} {
		mode, ok := managedRemuxMode(&model.Media{VideoCodec: "h264", AudioCodec: codec})
		if !ok || mode != ManagedRemuxTranscodeAudio {
			t.Fatalf("audio=%q mode=%q ok=%v", codec, mode, ok)
		}
	}
}

func TestManagedRemuxRejectsVideoReencodeSources(t *testing.T) {
	for _, codec := range []string{"mpeg2video", "vc1", "wmv3", "vp9", "av1", ""} {
		if mode, ok := managedRemuxMode(&model.Media{VideoCodec: codec, AudioCodec: "aac"}); ok {
			t.Fatalf("video=%q unexpectedly accepted as %q", codec, mode)
		}
	}
	if _, ok := managedRemuxMode(&model.Media{VideoCodec: "h264", StreamURL: "https://example.invalid/video"}); ok {
		t.Fatal("STRM media must not enter local managed remux")
	}
}

func TestBuildManagedRemuxFFmpegArgs_SyncFlags(t *testing.T) {
	args0 := buildManagedRemuxFFmpegArgs("/tmp/demo.mkv", "", ManagedRemuxTranscodeAudio)
	joined0 := ""
	for _, a := range args0 {
		joined0 += a + " "
	}
	if !containsSubstr(joined0, "frag_keyframe+delay_moov+default_base_moof") {
		t.Fatalf("expected delay_moov for edit-list A/V sync, got: %s", joined0)
	}
	if !containsSubstr(joined0, "-frag_duration 1000000") || !containsSubstr(joined0, "-map_chapters -1") {
		t.Fatalf("expected 1s frag_duration and chapter stripping, got: %s", joined0)
	}
	if containsSubstr(joined0, "empty_moov") || containsSubstr(joined0, "faststart") {
		t.Fatalf("unexpected empty_moov or faststart on pipe fMP4: %s", joined0)
	}
	if containsSubstr(joined0, "-noaccurate_seek") || containsSubstr(joined0, "-ss ") {
		t.Fatalf("unexpected seek args when start=0: %s", joined0)
	}

	argsSeek := buildManagedRemuxFFmpegArgs("/tmp/demo.mkv", "94.603", ManagedRemuxTranscodeAudio)
	joinedSeek := ""
	for _, a := range argsSeek {
		joinedSeek += a + " "
	}
	if !containsSubstr(joinedSeek, "-noaccurate_seek -ss 94.603 -i /tmp/demo.mkv") {
		t.Fatalf("expected -noaccurate_seek before -ss for A/V keyframe sync, got: %s", joinedSeek)
	}
}

func TestParseFramehashFirstVideoAnchor(t *testing.T) {
	sample := `#format: frame checksums
#version: 2
#tb 0: 1/1000
#media_type 0: video
#stream#, dts, pts, duration, size, hash
0, 2672128, 2672211, 41, 100991, abcdef
`
	anchor, ok := parseFramehashFirstVideoAnchor(sample)
	if !ok {
		t.Fatal("expected anchor to parse")
	}
	if anchor < 2672.127 || anchor > 2672.129 {
		t.Fatalf("expected dts anchor ~2672.128, got %.6f", anchor)
	}

	noptsSample := `#tb 0: 1/1000
0, NOPTS, 2649021, 41, 100991, abcdef
`
	anchor2, ok2 := parseFramehashFirstVideoAnchor(noptsSample)
	if !ok2 || anchor2 < 2649.020 || anchor2 > 2649.022 {
		t.Fatalf("expected pts fallback ~2649.021, got %.6f (ok=%v)", anchor2, ok2)
	}
}

func containsSubstr(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexSubstr(s, sub) >= 0)
}

func indexSubstr(s, sub string) int {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
