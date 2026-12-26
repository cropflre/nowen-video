package handler

import "testing"

// #97 回归：字幕文件必须属于 ?media_id= 对应的媒体，不能拿任意路径读被屏蔽媒体库的字幕。
func TestIsExternalSubtitleForMedia(t *testing.T) {
	media := "/media/kids/Movie.2024.mkv"
	cache := "/data/cache/subtitles"
	cases := []struct {
		sub  string
		want bool
	}{
		{"/media/kids/Movie.2024.zh.srt", true},
		{"/media/kids/movie.2024.srt", true},
		{"/data/cache/subtitles/Movie.2024.srt", true}, // 在线下载回退缓存目录
		{"/media/adult/Movie.2024.srt", false},         // 其他媒体库同名字幕
		{"/media/kids/Other.zh.srt", false},
		{"/media/kids/../adult/Movie.2024.srt", false}, // 路径穿越
		{"/etc/Movie.2024.srt", false},
	}
	for _, tc := range cases {
		if got := isExternalSubtitleForMedia(media, tc.sub, cache); got != tc.want {
			t.Errorf("isExternalSubtitleForMedia(%q) = %v, want %v", tc.sub, got, tc.want)
		}
	}
}

func TestIsExtractedSubtitleForMedia(t *testing.T) {
	media := "/media/kids/Movie.2024.mkv"
	cache := "/data/cache/subtitles"
	cases := []struct {
		file string
		want bool
	}{
		{"/data/cache/subtitles/Movie.2024_2.srt", true},
		{"/data/cache/subtitles/Movie.2024_0.vtt", true},
		{"/data/cache/subtitles/Adult_2.srt", false},
		{"/data/cache/subtitles/Movie.2024_ext.vtt", false},
		{"/media/kids/Movie.2024_2.srt", false}, // 不在缓存目录
		{"/data/cache/subtitles/../Movie.2024_2.srt", false},
	}
	for _, tc := range cases {
		if got := isExtractedSubtitleForMedia(media, tc.file, cache); got != tc.want {
			t.Errorf("isExtractedSubtitleForMedia(%q) = %v, want %v", tc.file, got, tc.want)
		}
	}
}
