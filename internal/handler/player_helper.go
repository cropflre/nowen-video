package handler

import (
	"crypto/rand"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	ph "github.com/nowen-video/nowen-video/internal/playerhelper"
	"github.com/nowen-video/nowen-video/internal/repository"
	"github.com/nowen-video/nowen-video/internal/service"
)

// The helper only makes outbound requests. A browser knows the pairing code,
// never the random polling secret. The player receives a single-media ticket,
// never an account JWT. All state expires on restart.
type playerBroker struct {
	mu      sync.Mutex
	waiting map[string]*playerWaiter
	tickets map[string]*playerTicket
}
type playerWaiter struct {
	mpv      bool
	commands chan ph.Command
}
type playerTicket struct {
	user, device, media, code, subtitle, player string
	version                                     int
	expires                                     time.Time
	ack                                         chan string
}

func newPlayerBroker() *playerBroker {
	return &playerBroker{waiting: make(map[string]*playerWaiter), tickets: make(map[string]*playerTicket)}
}

func RegisterPlayerHelper(r *gin.Engine, api *gin.RouterGroup, h *Handlers, repos *repository.Repositories, services *service.Services, guard gin.HandlerFunc) {
	b := newPlayerBroker()
	r.POST("/api/player-helper/poll", b.poll)
	api.POST("/player-helper/status", b.status)
	api.POST("/stream/:id/player-helper", guard, b.launch(h.Subtitle))
	api.POST("/stream/:id/system-player", guard, b.systemPlayer)

	session := r.Group("/api/stream/:id/player-helper", b.authorize(repos, services), ChildAccessGate(repos.DB()), guard)
	session.GET("/video", h.Stream.Direct)
	session.HEAD("/video", h.Stream.Direct)
	session.GET("/subtitle", func(c *gin.Context) {
		t := c.MustGet("player_ticket").(*playerTicket)
		if t.subtitle == "" || !h.Subtitle.ownsSidecar(t.media, t.subtitle) {
			c.Status(404)
			return
		}
		h.Subtitle.serveSidecar(c, t.subtitle, true)
	})
	session.POST("/report", b.report(h.User.mediaService.UpdateProgress))
}

func (b *playerBroker) poll(c *gin.Context) {
	secret := c.GetHeader("X-Player-Key")
	if len(secret) != 52 {
		c.Status(400)
		return
	}
	code := ph.Code(secret)
	w := &playerWaiter{mpv: c.GetHeader("X-Player-MPV") == "1", commands: make(chan ph.Command, 1)}
	b.mu.Lock()
	if len(b.waiting) >= 1024 || b.waiting[code] != nil {
		b.mu.Unlock()
		c.Status(409)
		return
	}
	b.waiting[code] = w
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		if b.waiting[code] == w {
			delete(b.waiting, code)
		}
		b.mu.Unlock()
	}()
	c.Header("Cache-Control", "no-store")
	select {
	case cmd := <-w.commands:
		c.JSON(200, cmd)
	case <-time.After(15 * time.Second):
		c.Status(204)
	case <-c.Request.Context().Done():
	}
}

func (b *playerBroker) status(c *gin.Context) {
	var req struct {
		Code string `json:"code"`
	}
	if c.ShouldBindJSON(&req) != nil || len(req.Code) != 16 {
		c.Status(400)
		return
	}
	b.mu.Lock()
	w := b.waiting[req.Code]
	b.mu.Unlock()
	c.JSON(200, gin.H{"online": w != nil, "mpv": w != nil && w.mpv})
}

func (h *SubtitleHandler) ownsSidecar(id, path string) bool {
	file, _, err := h.streamService.GetDirectStreamInfo(id)
	if err != nil || file == "__strm__" || service.IsWebDAVPath(file) {
		return false
	}
	for _, track := range h.scanner.GetExternalSubtitles(file) {
		if track.Path == path {
			stat, err := os.Lstat(path)
			return err == nil && stat.Mode().IsRegular()
		}
	}
	return false
}

func newPlayerTicket(c *gin.Context) *playerTicket {
	return &playerTicket{
		user: c.GetString("user_id"), device: c.GetString("device_session_id"),
		version: c.GetInt("token_version"), media: c.Param("id"),
		expires: time.Now().Add(8 * time.Hour),
	}
}

// Desktop IPC and downloaded playlists only need read access to one stream.
// Keep repeated Range requests valid, with a bounded number of recent links
// per device. A new play must not invalidate another device's active stream.
func (b *playerBroker) systemPlayer(c *gin.Context) {
	t := newPlayerTicket(c)
	t.player = "system"
	key := rand.Text()
	b.mu.Lock()
	count := 0
	oldest := ""
	now := time.Now()
	for k, old := range b.tickets {
		if !now.Before(old.expires) {
			delete(b.tickets, k)
		} else if old.code == "" && old.user == t.user && old.device == t.device {
			count++
			if oldest == "" || old.expires.Before(b.tickets[oldest].expires) {
				oldest = k
			}
		}
	}
	if count >= 16 {
		delete(b.tickets, oldest)
	}
	if len(b.tickets) >= 4096 {
		b.mu.Unlock()
		c.Status(http.StatusServiceUnavailable)
		return
	}
	b.tickets[key] = t
	b.mu.Unlock()
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, gin.H{"ticket": key})
}

func (b *playerBroker) launch(sub *SubtitleHandler) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			ph.Options
			Code     string `json:"code"`
			Subtitle string `json:"subtitle"`
		}
		id := c.Param("id")
		if c.ShouldBindJSON(&req) != nil || len(req.Code) != 16 || !req.Valid() || id == "" || id == "." || id == ".." {
			c.Status(400)
			return
		}
		if req.Subtitle != "" && (req.Language == "off" || req.Player != "mpv" || !sub.ownsSidecar(id, req.Subtitle)) {
			c.Status(400)
			return
		}
		t := newPlayerTicket(c)
		t.code, t.subtitle, t.player = req.Code, req.Subtitle, req.Player
		t.ack = make(chan string, 1)
		cmd := ph.Command{Options: req.Options, ID: id, Ticket: rand.Text(), Subtitle: req.Subtitle != ""}
		b.mu.Lock()
		w := b.waiting[req.Code]
		if w == nil {
			b.mu.Unlock()
			c.JSON(409, gin.H{"code": "offline"})
			return
		}
		if !w.mpv && req.Player == "mpv" {
			b.mu.Unlock()
			c.JSON(409, gin.H{"code": "missingMPV"})
			return
		}
		for key, old := range b.tickets {
			if old.code == req.Code || time.Now().After(old.expires) {
				delete(b.tickets, key)
			}
		}
		if len(b.tickets) >= 4096 {
			b.mu.Unlock()
			c.Status(503)
			return
		}
		b.tickets[cmd.Ticket] = t
		delete(b.waiting, req.Code)
		w.commands <- cmd
		b.mu.Unlock()
		select {
		case state := <-t.ack:
			if state == "started" {
				c.JSON(200, gin.H{"started": true})
				return
			}
		case <-time.After(20 * time.Second):
		case <-c.Request.Context().Done():
		}
		b.remove(cmd.Ticket)
		c.JSON(502, gin.H{"code": "launchFailed"})
	}
}

func (b *playerBroker) remove(key string) {
	b.mu.Lock()
	delete(b.tickets, key)
	b.mu.Unlock()
}

func (b *playerBroker) authorize(repos *repository.Repositories, services *service.Services) gin.HandlerFunc {
	return func(c *gin.Context) {
		key := c.Request.URL.Query().Get("ticket")
		b.mu.Lock()
		t := b.tickets[key]
		b.mu.Unlock()
		if t == nil || !time.Now().Before(t.expires) || t.media != c.Param("id") ||
			(t.code == "" && c.FullPath() != "/api/stream/:id/player-helper/video") ||
			(c.Request.Method == "POST" && ph.Code(c.GetHeader("X-Player-Key")) != t.code) {
			c.AbortWithStatus(403)
			return
		}
		u, err := repos.User.FindByID(t.user)
		if err != nil || u.ChildMode || u.Disabled || u.TokenVersion != t.version || services.Auth.ValidateDeviceSession(t.user, t.device) != nil {
			c.AbortWithStatus(403)
			return
		}
		c.Set("user_id", t.user)
		c.Set("role", u.Role)
		c.Set("player_ticket", t)
		c.Set("player_key", key)
		// Do not forward credentials, arbitrary query parameters or headers to STRM.
		c.Request.URL.RawQuery = ""
		c.Request.RequestURI = c.Request.URL.RequestURI()
		c.Request.Header.Del("X-Player-Key")
		c.Request.Header.Del("Authorization")
		c.Request.Header.Del("Cookie")
		c.Request.Header.Del("Referer")
		c.Writer = childResponseWriter{ResponseWriter: c.Writer}
		c.Next()
	}
}

func (b *playerBroker) report(save func(string, string, float64, float64) error) gin.HandlerFunc {
	return func(c *gin.Context) {
		t := c.MustGet("player_ticket").(*playerTicket)
		var report ph.Report
		if c.ShouldBindJSON(&report) != nil {
			c.Status(400)
			return
		}
		switch report.State {
		case "started", "failed":
			select {
			case t.ack <- report.State:
			default:
			}
		case "progress", "ended":
			if t.player != "mpv" {
				c.Status(400)
				return
			}
		default:
			c.Status(400)
			return
		}
		if report.State == "failed" || report.State == "ended" {
			b.remove(c.GetString("player_key"))
		}
		if t.player == "mpv" && report.HasProgress() && (report.State == "ended" || report.State == "progress") {
			if err := save(t.user, t.media, report.Position, report.Duration); err != nil {
				c.Status(500)
				return
			}
		}
		c.Status(http.StatusNoContent)
	}
}
