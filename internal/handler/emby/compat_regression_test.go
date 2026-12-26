package emby

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/nowen-video/nowen-video/internal/middleware"
	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/service"
	"gorm.io/gorm/logger"
)

// ==================== 长期回归套件（汇总三轮复核边界用例） ====================

func requireFFmpegTools(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not found in PATH")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not found in PATH")
	}
}

func getItemsQueryResult(t *testing.T, e *thirdPartyTestEnv, path string) QueryResult[BaseItemDto] {
	t.Helper()
	w := e.do(http.MethodGet, path, "", e.authHeaders())
	var q QueryResult[BaseItemDto]
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &q) != nil {
		t.Fatalf("GET %s failed: status=%d body=%s", path, w.Code, w.Body.String())
	}
	return q
}

func postPlaybackPrimarySource(t *testing.T, e *thirdPartyTestEnv, body string) MediaSourceInfo {
	t.Helper()
	w := e.do(http.MethodPost, "/emby/Items/"+e.h.idMap.ToEmbyID(e.movie1ID)+"/PlaybackInfo", body, e.authHeaders())
	var pb PlaybackInfoResponse
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &pb) != nil || len(pb.MediaSources) == 0 {
		t.Fatalf("PlaybackInfo failed: status=%d body=%s", w.Code, w.Body.String())
	}
	return pb.MediaSources[0]
}

func TestRegressionMixedCaseRoutesAndPublicUsers(t *testing.T) {
	e := setupThirdPartyTestEnv(t)

	// 混写字面量与动态 :id/:userId 路由共存
	for _, suffix := range []string{"Users/Me", "Items/Counts", "Items/Latest", "Items/Resume", "Users/" + e.h.idMap.ToEmbyID(e.userID) + "/Items/Latest"} {
		path := "/emby/" + suffix
		p := []byte(path)
		for j := len(p) - 1; j >= 0; j-- {
			if p[j] >= 'A' && p[j] <= 'Z' {
				p[j] += 32
				break
			}
		}
		w := e.do(http.MethodGet, string(p), "", e.authHeaders())
		if w.Code != http.StatusOK || !json.Valid(w.Body.Bytes()) {
			t.Errorf("mixed-case route %s -> status=%d body=%s", p, w.Code, w.Body.String())
		}
	}

	// 匿名访问公开用户列表的任意大小写
	for _, p := range []string{"/emby/Users/Public", "/emby/users/public", "/emby/Users/public", "/Users/PUBLIC"} {
		w := e.do(http.MethodGet, p, "", nil)
		if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != "[]" {
			t.Errorf("public users route %s -> status=%d body=%s", p, w.Code, w.Body.String())
		}
	}
}

func TestRegressionGlobalCORSPreflightAllowsEmbyToken(t *testing.T) {
	e := setupThirdPartyTestEnv(t)
	r := gin.New()
	const origin = "https://web-client.example"
	r.Use(middleware.CORS(origin))
	RegisterRoutes(r, e.h, e.cfg.Secrets.JWTSecret)

	req := httptest.NewRequest(http.MethodOptions, "/emby/Items", nil)
	req.Header.Set("Origin", origin)
	req.Header.Set("Access-Control-Request-Method", "GET")
	req.Header.Set("Access-Control-Request-Headers", "x-emby-token")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	allowed := strings.ToLower(w.Header().Get("Access-Control-Allow-Headers"))
	if w.Code != http.StatusNoContent || !strings.Contains(allowed, "x-emby-token") {
		t.Fatalf("global CORS preflight failed: status=%d allow-headers=%s", w.Code, allowed)
	}
}

func TestRegressionLargeLibraryAndBoxSetPaging(t *testing.T) {
	e := setupThirdPartyTestEnv(t)
	e.db.Config.Logger = logger.Default.LogMode(logger.Silent)

	movies := make([]model.Media, 4999)
	for i := range movies {
		movies[i] = model.Media{
			ID:        fmt.Sprintf("large-%05d", i),
			Title:     fmt.Sprintf("Large Movie %05d", i),
			FilePath:  fmt.Sprintf("%s/large_%d.mkv", e.tempDir, i),
			LibraryID: e.movieLibID,
			MediaType: "movie",
		}
	}
	if err := e.db.CreateInBatches(movies, 50).Error; err != nil {
		t.Fatal(err)
	}
	q := getItemsQueryResult(t, e, "/emby/Items?IncludeItemTypes=Movie&StartIndex=5000&Limit=1")
	if q.TotalRecordCount != 5001 || len(q.Items) != 1 {
		t.Fatalf("5001-movie paging failed: total=%d page=%d", q.TotalRecordCount, len(q.Items))
	}

	colls := make([]model.MovieCollection, 501)
	for i := range colls {
		colls[i] = model.MovieCollection{
			ID:         fmt.Sprintf("boxset-%03d", i),
			Name:       fmt.Sprintf("BulkSet%03d", i),
			Source:     model.CollectionSourceManual,
			MediaCount: 2,
		}
	}
	if err := e.db.CreateInBatches(colls, 100).Error; err != nil {
		t.Fatal(err)
	}
	bq := getItemsQueryResult(t, e, "/emby/Items?SearchTerm=BulkSet&IncludeItemTypes=BoxSet&StartIndex=500&Limit=1")
	if bq.TotalRecordCount != 501 || len(bq.Items) != 1 {
		t.Fatalf("501-BoxSet search paging failed: total=%d page=%d", bq.TotalRecordCount, len(bq.Items))
	}
}

func TestRegressionFilterRestoreCombinedPlaylistsPersonsAndAudioDefault(t *testing.T) {
	e := setupThirdPartyTestEnv(t)

	// 1. GenreIds / StudioIds 重启预热后不失效
	for _, pair := range [][2]string{{"Genres/Drama", "GenreIds"}, {"Studios/AMC", "StudioIds"}} {
		w := e.do(http.MethodGet, "/emby/"+pair[0], "", e.authHeaders())
		var meta BaseItemDto
		if err := json.Unmarshal(w.Body.Bytes(), &meta); err != nil || meta.Id == "" {
			t.Fatalf("fetch %s failed: %d", pair[0], w.Code)
		}
		path := "/emby/Items?" + pair[1] + "=" + meta.Id
		before := getItemsQueryResult(t, e, path)
		e.h.idMap = NewIDMapper()
		e.h.WarmupAllFromDB()
		after := getItemsQueryResult(t, e, path)
		if len(before.Items) != 1 || len(after.Items) != 1 {
			t.Fatalf("%s restore failed: before=%d after=%d", pair[1], len(before.Items), len(after.Items))
		}
	}

	// 2. Ids 叠加筛选条件全部生效
	movieID := e.h.idMap.ToEmbyID(e.movie1ID)
	ids := movieID + "," + e.h.idMap.ToEmbyID(e.seriesID)
	for _, filter := range []string{"ExcludeItemIds=" + movieID, "IncludeItemTypes=Movie", "Years=2024", "MinCommunityRating=9"} {
		q := getItemsQueryResult(t, e, "/emby/Items?Ids="+ids+"&"+filter)
		if len(q.Items) != 1 {
			t.Fatalf("Ids + %s expected 1, got %d", filter, len(q.Items))
		}
	}

	// 3. GET /emby/Playlists 仅返回 Playlist
	w := e.do(http.MethodPost, "/emby/Playlists", `{"Name":"RegList","Ids":["`+movieID+`"]}`, e.authHeaders())
	var created struct{ Id string }
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil || created.Id == "" {
		t.Fatal("create playlist failed")
	}
	plRes := getItemsQueryResult(t, e, "/emby/Playlists")
	if len(plRes.Items) != 1 || plRes.Items[0].Type != "Playlist" || plRes.Items[0].Id != created.Id {
		t.Fatalf("GET /emby/Playlists invalid: %+v", plRes.Items)
	}

	// 4. Persons 分页 TotalRecordCount 准确
	if err := e.db.Create(&model.Person{ID: "reg-actor-2", Name: "Zoe"}).Error; err != nil {
		t.Fatal(err)
	}
	pq := getItemsQueryResult(t, e, "/emby/Persons?Limit=1")
	if pq.TotalRecordCount != 2 || len(pq.Items) != 1 {
		t.Fatalf("Persons total=%d page=%d, want 2/1", pq.TotalRecordCount, len(pq.Items))
	}

	// 5. 第 2 音轨为默认时仅标记第 2 轨默认
	var probe model.MediaProbeRecord
	if err := e.db.First(&probe, "media_id = ?", e.movie1ID).Error; err != nil {
		t.Fatal(err)
	}
	audios := probe.AudioStreams()
	audios[0].Default = false
	audios[1].Default = true
	_ = probe.SetAudioStreams(audios)
	if err := e.db.Save(&probe).Error; err != nil {
		t.Fatal(err)
	}
	src := postPlaybackPrimarySource(t, e, `{}`)
	defaults := 0
	for _, st := range src.MediaStreams {
		if st.Type == "Audio" && st.IsDefault {
			defaults++
		}
	}
	if src.DefaultAudioStreamIndex == nil || *src.DefaultAudioStreamIndex != 2 || defaults != 1 {
		t.Fatalf("default audio mismatch: selected=%v defaults=%d", src.DefaultAudioStreamIndex, defaults)
	}
}

func TestRegressionProfilePairAndChunkedBody(t *testing.T) {
	e := setupThirdPartyTestEnv(t)

	// 跨 Profile 组合不得误判为可 DirectStream
	s := postPlaybackPrimarySource(t, e, `{"DeviceProfile":{"DirectPlayProfiles":[{"Type":"Video","Container":"mp4","VideoCodec":"hevc","AudioCodec":"aac"},{"Type":"Video","Container":"mkv","VideoCodec":"h264","AudioCodec":"dts"}]}}`)
	if s.SupportsDirectPlay || s.SupportsDirectStream {
		t.Fatalf("cross-profile HEVC+DTS should disable direct play & direct stream: dp=%v ds=%v", s.SupportsDirectPlay, s.SupportsDirectStream)
	}

	// 分块请求体（ContentLength = -1）必须被正常解析
	req := httptest.NewRequest(http.MethodPost, "/emby/Items/"+e.h.idMap.ToEmbyID(e.movie1ID)+"/PlaybackInfo", strings.NewReader(`{"EnableDirectPlay":false,"EnableDirectStream":false}`))
	req.ContentLength = -1
	req.TransferEncoding = []string{"chunked"}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range e.authHeaders() {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	e.r.ServeHTTP(w, req)
	var pb PlaybackInfoResponse
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &pb) != nil || len(pb.MediaSources) == 0 {
		t.Fatalf("chunked PlaybackInfo failed: %d", w.Code)
	}
	if pb.MediaSources[0].SupportsDirectPlay || pb.MediaSources[0].SupportsDirectStream {
		t.Fatalf("chunked JSON flags ignored: dp=%v ds=%v", pb.MediaSources[0].SupportsDirectPlay, pb.MediaSources[0].SupportsDirectStream)
	}
}

func TestRegressionDualAudioRealFFmpegHLSRemuxSubtitleAndBitrate(t *testing.T) {
	requireFFmpegTools(t)

	e := setupThirdPartyTestEnv(t)
	dualPath := filepath.Join(e.tempDir, "dual_audio.mkv")
	cmd := exec.Command("ffmpeg", "-v", "error",
		"-f", "lavfi", "-i", "color=c=blue:s=320x180:r=25",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000",
		"-f", "lavfi", "-i", "sine=frequency=880:sample_rate=48000",
		"-map", "0:v", "-map", "1:a", "-map", "2:a",
		"-t", "6", "-g", "25", "-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac", dualPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate dual audio mkv failed: %v %s", err, string(out))
	}
	fi, err := os.Stat(dualPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.db.Model(&model.Media{}).Where("id = ?", e.movie1ID).Updates(map[string]any{
		"file_path": dualPath, "file_size": fi.Size(), "duration": 6,
		"video_codec": "h264", "audio_codec": "aac", "resolution": "320x180", "version_group": "",
	}).Error; err != nil {
		t.Fatal(err)
	}
	var probe model.MediaProbeRecord
	if err := e.db.First(&probe, "media_id = ?", e.movie1ID).Error; err != nil {
		t.Fatal(err)
	}
	probe.SourcePath = dualPath
	probe.VideoCodec = "h264"
	probe.Width, probe.Height = 320, 180
	probe.HDR = false
	probe.BitDepth = 8
	probe.FrameRateNum, probe.FrameRateDen = 25, 1
	_ = probe.SetAudioStreams([]model.MediaProbeAudioStream{
		{Index: 1, Codec: "aac", Channels: 1, Default: true},
		{Index: 2, Codec: "aac", Channels: 1},
	})
	if err := e.db.Save(&probe).Error; err != nil {
		t.Fatal(err)
	}

	e.cfg.Cache.CacheDir = filepath.Join(e.tempDir, "cache")
	e.cfg.App.FFmpegPath = "ffmpeg"
	e.cfg.App.FFprobePath = "ffprobe"
	execution, err := service.NewMediaExecutionService(e.db, e.cfg, e.h.logger)
	if err != nil {
		t.Fatal(err)
	}
	e.h.stream = service.NewStreamService(e.repos.Media, e.repos.Series, execution, e.cfg, e.h.logger)
	sessions, err := service.NewPlaybackSessionServiceWithExecution(e.repos.Media, execution, e.cfg, e.h.logger)
	if err != nil {
		t.Fatal(err)
	}
	rt := &embyPlaybackRuntime{sessions: sessions, entries: make(map[string]*embyPlaybackMapping)}
	embyPlaybackRuntimes.Store(e.h, rt)
	t.Cleanup(func() {
		embyPlaybackRuntimes.Delete(e.h)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = sessions.Shutdown(ctx)
	})

	detectTone := func(mediaBytes []byte) int {
		dec := exec.Command("ffmpeg", "-v", "error", "-i", "pipe:0", "-map", "0:a:0", "-ac", "1", "-ar", "8000", "-t", "1", "-f", "s16le", "pipe:1")
		dec.Stdin = bytes.NewReader(mediaBytes)
		pcm, err := dec.Output()
		if err != nil || len(pcm) < 4000 {
			t.Fatalf("ffmpeg decode failed: %v bytes=%d", err, len(pcm))
		}
		power := func(hz int) float64 {
			var re, im float64
			for i := 0; i < len(pcm)/2; i++ {
				v := float64(int16(binary.LittleEndian.Uint16(pcm[2*i:])))
				a := 2 * math.Pi * float64(hz*i) / 8000
				re += v * math.Cos(a)
				im += v * math.Sin(a)
			}
			return math.Hypot(re, im)
		}
		p440, p880 := power(440), power(880)
		if p440 > p880*10 {
			return 440
		}
		if p880 > p440*10 {
			return 880
		}
		return 0
	}

	// 1. MP4 Remux 双音轨实测：轨 1 = 440Hz，轨 2 = 880Hz
	for _, track := range []int{1, 2} {
		src := postPlaybackPrimarySource(t, e, fmt.Sprintf(`{"AudioStreamIndex":%d,"DeviceProfile":{"DirectPlayProfiles":[{"Type":"Video","Container":"mp4","VideoCodec":"h264","AudioCodec":"aac"}]}}`, track))
		if src.SupportsDirectPlay || !src.SupportsDirectStream || src.DirectStreamUrl == "" {
			t.Fatalf("MP4 remux negotiation failed for track %d: %+v", track, src)
		}
		resp := e.do(http.MethodGet, "/emby"+src.DirectStreamUrl, "", e.authHeaders())
		if resp.Code != http.StatusOK {
			t.Fatalf("MP4 remux track %d failed: status=%d", track, resp.Code)
		}
		if gotHz := detectTone(resp.Body.Bytes()); gotHz != 440*track {
			t.Fatalf("MP4 remux track %d expected %d Hz, got %d Hz", track, 440*track, gotHz)
		}
	}

	// 2. 同一 HLS 会话关闭字幕（3 -> -1）
	for _, subIdx := range []int{3, -1} {
		src := postPlaybackPrimarySource(t, e, fmt.Sprintf(`{"EnableDirectPlay":false,"EnableDirectStream":false,"SubtitleStreamIndex":%d}`, subIdx))
		u, err := url.Parse(src.TranscodingUrl)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		q.Set("PlaySessionId", "reg-sub")
		if w := e.do(http.MethodGet, "/emby"+u.Path+"?"+q.Encode(), "", e.authHeaders()); w.Code != http.StatusOK {
			t.Fatalf("HLS subtitle=%d failed: %d", subIdx, w.Code)
		}
		m, ok := rt.get(e.userID, "reg-sub")
		if !ok {
			t.Fatal("missing subtitle session mapping")
		}
		want := 0
		if subIdx == -1 {
			want = -1
		}
		if m.SubtitleTrack != want {
			t.Fatalf("subtitle=%d expected internal=%d, got %d", subIdx, want, m.SubtitleTrack)
		}
	}

	// 3. 同一 HLS 会话动态切换码率（8 Mbps -> 1.5 Mbps）
	base := "/emby/Videos/" + e.h.idMap.ToEmbyID(e.movie1ID) + "/master.m3u8?PlaySessionId=reg-br&maxBitrate="
	if w := e.do(http.MethodGet, base+"8000000", "", e.authHeaders()); w.Code != http.StatusOK {
		t.Fatalf("8Mbps start failed: %d", w.Code)
	}
	master := e.do(http.MethodGet, base+"1500000", "", e.authHeaders())
	if master.Code != http.StatusOK || !strings.Contains(master.Body.String(), "BANDWIDTH=1500000") {
		t.Fatalf("1.5Mbps downgrade failed: %d %s", master.Code, master.Body.String())
	}
	m, ok := rt.get(e.userID, "reg-br")
	if !ok || m.MaxBitrate != 1500000 {
		t.Fatalf("bitrate mapping not updated: %+v", m)
	}
	if st, err := rt.sessions.Status(e.userID, m.InternalID); err != nil || st.Session.Generation == nil || st.Session.Generation.MaxBitrate != 1500000 {
		t.Fatalf("live generation bitrate not updated: %+v err=%v", st, err)
	}
}

func TestRegressionScanCompletedTriggersEmbyWSLibraryChanged(t *testing.T) {
	e := setupThirdPartyTestEnv(t)
	app := service.NewWSHub(e.h.logger)
	unsub := e.h.AttachLibraryEvents(app)
	defer unsub()

	srv := httptest.NewServer(e.r)
	defer srv.Close()
	c, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/emby/socket?api_key="+url.QueryEscape(e.token), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(4 * time.Second))

	var hb struct {
		MessageType string
		Data        json.RawMessage
	}
	if err := c.ReadJSON(&hb); err != nil || hb.MessageType != "ForceKeepAlive" {
		t.Fatalf("expected ForceKeepAlive: %+v err=%v", hb, err)
	}
	app.BroadcastEvent(service.EventScanCompleted, &service.ScanProgressData{
		LibraryID: e.movieLibID,
		Phase:     "scanning",
		NewFound:  1,
	})
	var msg struct {
		MessageType string
		Data        struct {
			ItemsUpdated []string
		}
	}
	if err := c.ReadJSON(&msg); err != nil || msg.MessageType != "LibraryChanged" {
		t.Fatalf("expected LibraryChanged on EventScanCompleted: %+v err=%v", msg, err)
	}
	if len(msg.Data.ItemsUpdated) != 1 || msg.Data.ItemsUpdated[0] != e.h.idMap.ToEmbyID(e.movieLibID) {
		t.Fatalf("unexpected LibraryChanged payload: %+v", msg.Data)
	}
}
