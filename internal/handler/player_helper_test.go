package handler

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/middleware"
	"github.com/nowen-video/nowen-video/internal/model"
	ph "github.com/nowen-video/nowen-video/internal/playerhelper"
	"github.com/nowen-video/nowen-video/internal/service"
	"go.uber.org/zap"
)

func TestSystemPlayerTicket(t *testing.T) {
	db, repos, perm := childFixture(t)
	file := filepath.Join(t.TempDir(), "movie.mp4")
	if err := os.WriteFile(file, []byte("abcdefghij"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.Media{}).Where("id = ?", "safe").Update("file_path", file).Error; err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	logger := zap.NewNop().Sugar()
	auth := service.NewAuthService(repos.User, repos.InviteCode, repos.LoginLog, repos.AuditLog, cfg, logger)
	stream := service.NewStreamService(repos.Media, repos.Series, nil, cfg, logger)
	h := &Handlers{Stream: NewArtifactStreamHandler(&StreamHandler{streamService: stream, logger: logger}), User: &UserHandler{}}
	r := gin.New()
	api := r.Group("/api", middleware.JWTAuthWithValidator(childTestSecret, auth.ValidateTokenVersion, auth.ValidateDeviceSession), ChildAccessGate(db))
	RegisterPlayerHelper(r, api, h, repos, &service.Services{Auth: auth}, MediaPermissionGuard(perm, repos.Media, "id"))
	parent, _ := repos.User.FindByID("parent")
	child, _ := repos.User.FindByID("child")
	const issue = "/api/stream/safe/system-player"
	for token, status := range map[string]int{"": 401, childToken(t, child): 403} {
		if got := performChildRequest(t, r, "POST", issue, token, "{}"); got.Code != status {
			t.Fatalf("unexpected issuance status %d", got.Code)
		}
	}
	token := childToken(t, parent)
	got := performChildRequest(t, r, "POST", issue, token, "{}")
	var data struct{ Ticket string }
	if got.Code != 200 || json.Unmarshal(got.Body.Bytes(), &data) != nil || len(data.Ticket) != 26 || strings.Contains(got.Body.String(), token) || !strings.Contains(got.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("invalid ticket response %d", got.Code)
	}
	path := "/api/stream/safe/player-helper/video?ticket=" + data.Ticket
	for _, method := range []string{"HEAD", "GET", "GET"} {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Range", "bytes=2-4")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != 206 || w.Header().Get("Content-Range") != "bytes 2-4/10" || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") || (method == "GET" && w.Body.String() != "cde") {
			t.Fatalf("invalid partial response: %d %v %q", w.Code, w.Header(), w.Body.String())
		}
	}
	for _, wrong := range []string{path + "x", strings.Replace(path, "safe", "other", 1), strings.Replace(path, "/video?", "/subtitle?", 1)} {
		if res := performChildRequest(t, r, "GET", wrong, "", ""); res.Code != 403 {
			t.Fatal("ticket used outside stream scope", res.Code)
		}
	}
	if res := performChildRequest(t, r, "POST", strings.Replace(path, "/video?", "/report?", 1), "", "{}"); res.Code != 403 {
		t.Fatal("ticket permitted progress report", res.Code)
	}
	if err := db.Model(&model.User{}).Where("id = ?", parent.ID).Update("token_version", 1).Error; err != nil {
		t.Fatal(err)
	}
	if res := performChildRequest(t, r, "GET", path, "", ""); res.Code != 403 {
		t.Fatal("revoked user still streaming", res.Code)
	}
}

func TestSystemPlayerPairedLaunch(t *testing.T) {
	b := newPlayerBroker()
	r := gin.New()
	r.POST("/launch/:id", b.launch(nil))
	secret := strings.Repeat("A", 52)
	code := ph.Code(secret)
	body := `{"player":"system","language":"auto","code":"` + code + `"}`
	if got := performChildRequest(t, r, "POST", "/launch/safe", "", body); got.Code != 409 {
		t.Fatal(got.Code)
	}
	w := &playerWaiter{commands: make(chan ph.Command, 1)}
	b.waiting[code] = w
	result := make(chan int, 1)
	go func() {
		req := httptest.NewRequest("POST", "/launch/safe", strings.NewReader(body))
		res := httptest.NewRecorder()
		r.ServeHTTP(res, req)
		result <- res.Code
	}()
	select {
	case job := <-w.commands:
		if job.Player != "system" || job.ID != "safe" || job.Ticket == "" || job.Subtitle {
			t.Fatal("unexpected job")
		}
		b.mu.Lock()
		ticket := b.tickets[job.Ticket]
		b.mu.Unlock()
		ticket.ack <- "started"
		if status := <-result; status != 200 {
			t.Fatal(status)
		}
	case <-time.After(time.Second):
		t.Fatal("no launch command")
	}
}
