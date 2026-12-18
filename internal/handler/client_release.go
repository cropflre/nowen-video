package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const officialClientReleaseURL = "https://api.github.com/repos/cropflre/nowen-video/releases/latest"

type clientReleaseAsset struct {
	Name               string `json:"name"`
	State              string `json:"state"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type clientRelease struct {
	Tag        string               `json:"tag_name"`
	Draft      bool                 `json:"draft"`
	Prerelease bool                 `json:"prerelease"`
	Assets     []clientReleaseAsset `json:"assets"`
}

var officialReleaseHTTP = &http.Client{
	Timeout:       5 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}
var releaseCache struct {
	sync.Mutex
	at      time.Time
	release clientRelease
}

// ClientRelease reads public, official release metadata only. Caller headers,
// credentials and URLs are never forwarded to GitHub.
func ClientRelease(c *gin.Context) {
	releaseCache.Lock()
	defer releaseCache.Unlock()
	if time.Since(releaseCache.at) < 5*time.Minute {
		c.JSON(http.StatusOK, releaseCache.release)
		return
	}
	req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodGet, officialClientReleaseURL, nil)
	if err == nil {
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "Nowen-Video-Client-Downloads")
		var resp *http.Response
		resp, err = officialReleaseHTTP.Do(req)
		if err == nil {
			defer resp.Body.Close()
			var release clientRelease
			if resp.StatusCode == http.StatusOK &&
				json.NewDecoder(io.LimitReader(resp.Body, 512<<10)).Decode(&release) == nil &&
				release.Tag != "" && !release.Draft && !release.Prerelease {
				releaseCache.at, releaseCache.release = time.Now(), release
				c.JSON(http.StatusOK, release)
				return
			}
		}
	}
	c.JSON(http.StatusBadGateway, gin.H{"error": "Official release information is temporarily unavailable"})
}
