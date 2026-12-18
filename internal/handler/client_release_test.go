package handler

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

type clientReleaseTestTransport func(*http.Request) (*http.Response, error)

func (f clientReleaseTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestClientReleaseUsesOnlyOfficialSource(t *testing.T) {
	old := officialReleaseHTTP
	officialReleaseHTTP = &http.Client{Transport: clientReleaseTestTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.URL.String() != officialClientReleaseURL || req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
			t.Fatalf("unexpected outbound request: %s %s", req.Method, req.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"tag_name":"v1.3.8","assets":[{"name":"nowen-video-android-1.3.8.apk","state":"uploaded","size":42,"browser_download_url":"https://github.com/cropflre/nowen-video/releases/download/v1.3.8/nowen-video-android-1.3.8.apk","secret":"ignore_me"}],"secret":"ignore_me"}`))}, nil
	})}
	releaseCache.at = time.Time{}
	t.Cleanup(func() { officialReleaseHTTP = old; releaseCache.at = time.Time{} })
	r := gin.New()
	r.GET("/release", ClientRelease)
	req := httptest.NewRequest(http.MethodGet, "/release?url=https://example.invalid", nil)
	req.Header.Set("Authorization", "Bearer fixture")
	req.Header.Set("Cookie", "session=fixture")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "nowen-video-android-1.3.8.apk") || strings.Contains(w.Body.String(), "ignore_me") {
		t.Fatalf("status=%d body=%s", w.Code, w.Body)
	}
}
