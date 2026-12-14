package service

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/nowen-video/nowen-video/internal/config"
	"go.uber.org/zap"
)

// TestLiveDataSourcesProbe 仅在显式设置 NOWEN_LIVE_SOURCE_PROBE=1 时执行真实外网探测，
// 默认 go test ./... 跳过以保证单元测试 100% 离线确定性。
func TestLiveDataSourcesProbe(t *testing.T) {
	if os.Getenv("NOWEN_LIVE_SOURCE_PROBE") != "1" {
		t.Skip("set NOWEN_LIVE_SOURCE_PROBE=1 to run live data source availability probe")
	}
	cfg := config.AdultScraperConfig{
		Enabled:          true,
		EnableJavBus:     true,
		JavBusURL:        "https://www.javbus.com",
		EnableJavDB:      true,
		JavDBURL:         "https://javdb.com",
		EnableFanza:      true,
		FanzaURL:         "https://www.dmm.co.jp",
		EnableMGStage:    true,
		MGStageURL:       "https://www.mgstage.com",
		EnableFC2Hub:     true,
		FC2HubURL:        "https://fc2hub.com",
		EnableJav321:     true,
		Jav321URL:        "https://www.jav321.com",
		EnableFreejavbt:  true,
		FreejavbtURL:     "https://freejavbt.com",
		RequestTimeout:   12,
		MaxRetries:       1,
		Concurrency:      2,
	}
	scraper := NewAdultScraperService(&config.Config{AdultScraper: cfg}, nil, zap.NewNop().Sugar())
	scraper.SetProxyManager(NewAdultProxyManager())

	cases := []struct {
		source string
		code   string
	}{
		{"javbus", "SSIS-001"},
		{"javdb", "SSIS-001"},
		{"fanza", "SSIS-001"},
		{"mgstage", "300MIUM-001"},
		{"fc2hub", "FC2-PPV-1234567"},
		{"jav321", "SSIS-001"},
		{"freejavbt", "SSIS-001"},
	}

	for _, tc := range cases {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		res := scraper.TestSource(ctx, tc.source, tc.code)
		cancel()
		b, _ := json.Marshal(res)
		t.Logf("LIVE_PROBE %s (%s): %s", tc.source, tc.code, string(b))
	}
}
