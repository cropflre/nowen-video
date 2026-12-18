package service

import (
	"context"
	"testing"

	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/stretchr/testify/require"
)

type subtitleOrderFixture struct {
	SubtitleProvider
	calls      []SubtitleProviderSearchRequest
	candidates [][]SubtitleSearchResult
	err        error
}

func (p *subtitleOrderFixture) Search(_ context.Context, req SubtitleProviderSearchRequest) ([]SubtitleSearchResult, error) {
	p.calls = append(p.calls, req)
	if p.err != nil {
		return nil, p.err
	}
	if i := len(p.calls) - 1; i < len(p.candidates) {
		return p.candidates[i], nil
	}
	return nil, nil
}

func TestSubtitleMediaSearchOrderAndEligibility(t *testing.T) {
	title := "Example.Show.S01E02.1080p.WEB-DL.Group"
	media := &model.Media{FilePath: "/private/example/" + title + ".mkv", Title: "示例剧集", OrigTitle: "原文かな", MediaType: "episode", Year: 2025}
	weak := SubtitleSearchResult{ID: "weak", Source: subtitleCatProviderName, Title: "Example Show S01E02 BluRay OtherGroup", MatchScore: 100}
	chinese := SubtitleSearchResult{ID: "zh", Source: subtitleCatProviderName, Title: "示例剧集", MatchScore: 100}
	exact := SubtitleSearchResult{ID: "exact", Source: subtitleCatProviderName, Title: title + ".srt", MatchScore: 81}

	t.Run("filename then original then Chinese", func(t *testing.T) {
		provider := &subtitleOrderFixture{candidates: [][]SubtitleSearchResult{{weak}, nil, {chinese}}}
		svc := SubtitleSearchService{subtitleCat: provider}
		scores, err := svc.SearchMedia(context.Background(), media, "zh-CN", "示例剧集")
		require.NoError(t, err)
		require.Len(t, provider.calls, 3)
		require.Equal(t, title+".mkv", provider.calls[0].FileName)
		require.Equal(t, "原文かな", provider.calls[1].Title)
		require.Equal(t, "示例剧集", provider.calls[2].Title)
		require.Len(t, scores, 2)
		for _, candidate := range scores {
			require.False(t, candidate.AutoEligible)
		}
	})
	t.Run("exact release skips title fallbacks", func(t *testing.T) {
		provider := &subtitleOrderFixture{candidates: [][]SubtitleSearchResult{{weak, exact}}}
		svc := SubtitleSearchService{subtitleCat: provider}
		scores, err := svc.SearchMedia(context.Background(), media, "zh-CN", "")
		require.NoError(t, err)
		require.Len(t, provider.calls, 1)
		require.False(t, scores[0].AutoEligible)
		require.True(t, scores[1].AutoEligible)
	})
	t.Run("unavailable provider does not repeat the request", func(t *testing.T) {
		provider := &subtitleOrderFixture{err: &SubtitleProviderUnavailableError{Provider: "fixture"}}
		svc := SubtitleSearchService{subtitleCat: provider}
		_, err := svc.SearchMedia(context.Background(), media, "zh-CN", "")
		require.True(t, IsSubtitleProviderUnavailable(err))
		require.Len(t, provider.calls, 1)
	})
	require.False(t, exactSubtitleRelease(media.FilePath, "Example.Show.S01E03.1080p.WEB-DL.Group.srt", "episode"))
	require.False(t, exactSubtitleRelease(media.FilePath, "Example.Show.S01E02.1080p.BluRay.Group.srt", "episode"))
	require.False(t, exactSubtitleRelease("Bare Title.mkv", "Bare Title.srt", "movie"))
	require.Equal(t, []string{"原文かな", "示例剧集"}, subtitleFallbackTitles("示例剧集 / 原文かな", "原文かな", "示例剧集"))
}
