// Command player-helper connects a local MPV or playlist application to Nowen Video.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	ph "github.com/nowen-video/nowen-video/internal/playerhelper"
)

type helper struct {
	origin, secret, mpv string
	client              *http.Client
	busy                atomic.Bool
}

func serverURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
		return "", errors.New("请输入完整的 Nowen Video 服务器地址，例如 https://video.example.com")
	}
	return u.Scheme + "://" + u.Host, nil
}

func loadSecret(origin string, rotate bool) (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "NowenPlayer")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, fmt.Sprintf("%x.key", sha256.Sum256([]byte(origin))))
	if !rotate {
		if key, err := os.ReadFile(path); err == nil && len(key) == 52 {
			return string(key), nil
		}
	}
	key := rand.Text() + rand.Text()
	return key, os.WriteFile(path, []byte(key), 0600)
}

func findMPV() string {
	if path, err := exec.LookPath("mpv"); err == nil {
		return path
	}
	paths := []string{"/opt/homebrew/bin/mpv", "/usr/local/bin/mpv", "/Applications/mpv.app/Contents/MacOS/mpv"}
	if runtime.GOOS == "windows" {
		exe, _ := os.Executable()
		paths = []string{filepath.Join(filepath.Dir(exe), "mpv.exe"), filepath.Join(os.Getenv("ProgramFiles"), "mpv", "mpv.exe")}
	}
	for _, path := range paths {
		if filepath.IsAbs(path) {
			if _, err := exec.LookPath(path); err == nil {
				return path
			}
		}
	}
	return ""
}

func main() {
	raw := ""
	if len(os.Args) > 1 {
		raw = os.Args[1]
	} else {
		fmt.Print("Nowen Video 播放助手 · 输入服务器地址并回车：")
		raw, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	}
	origin, err := serverURL(raw)
	if err != nil {
		fmt.Println(err)
		return
	}
	secret, err := loadSecret(origin, len(os.Args) > 2 && os.Args[2] == "--reset")
	if err != nil {
		fmt.Println("无法保存本机配对密钥：", err)
		return
	}
	h := &helper{origin: origin, secret: secret, mpv: findMPV(), client: &http.Client{Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	fmt.Printf("服务器 %s\n配对码 %s\n请在「个人设置 → 播放器」中输入配对码，保持此窗口运行。按 Ctrl+C 退出。\n", origin, ph.Code(secret))
	if h.mpv == "" {
		fmt.Println("未找到 mpv，可使用系统播放器。安装 mpv 后请重启助手。")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	h.run(ctx)
}

func (h *helper) run(ctx context.Context) {
	online := false
	for ctx.Err() == nil {
		cmd, err := h.poll(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			fmt.Println("未连接到播放服务，请核对地址和服务版本。5 秒后重试。")
			online = false
			select {
			case <-time.After(5 * time.Second):
			case <-ctx.Done():
				return
			}
			continue
		}
		if !online {
			fmt.Println("已连接，等待网页播放请求。")
			online = true
		}
		if cmd == nil {
			continue
		}
		if !h.busy.CompareAndSwap(false, true) {
			h.report(*cmd, ph.Report{State: "failed"})
			continue
		}
		go func(job ph.Command) {
			defer h.busy.Store(false)
			if job.Player == "mpv" {
				h.playMPV(job)
				return
			}
			state := "started"
			if err := openPlaylist(h.endpoint(job, "video")); err != nil {
				fmt.Println("无法打开播放列表，请检查 M3U8 文件关联。")
				state = "failed"
			}
			h.report(job, ph.Report{State: state})
		}(*cmd)
	}
}

func (h *helper) poll(ctx context.Context) (*ph.Command, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", h.origin+"/api/player-helper/poll", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Player-Key", h.secret)
	if h.mpv != "" {
		req.Header.Set("X-Player-MPV", "1")
	}
	if h.busy.Load() {
		req.Header.Set("X-Player-Busy", "1")
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 204 {
		return nil, nil
	}
	var cmd ph.Command
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&cmd) != nil || !cmd.Valid() || cmd.ID == "" || strings.ContainsAny(cmd.ID, "/\\") || cmd.ID == ".." || cmd.ID == "." || cmd.Ticket == "" {
		return nil, errors.New("invalid response")
	}
	return &cmd, nil
}

func (h *helper) endpoint(cmd ph.Command, kind string) string {
	return h.origin + "/api/stream/" + url.PathEscape(cmd.ID) + "/player-helper/" + kind + "?ticket=" + url.QueryEscape(cmd.Ticket)
}

func (h *helper) report(cmd ph.Command, r ph.Report) bool {
	body, _ := json.Marshal(r)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", h.endpoint(cmd, "report"), bytes.NewReader(body))
	if err != nil {
		return false
	}
	req.Header.Set("X-Player-Key", h.secret)
	req.Header.Set("Content-Type", "application/json")
	resp, err := h.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == 204
}

// Only the OS association for a generated local playlist is invoked. The
// server never supplies an executable, local path or arbitrary playlist entry.
func openPlaylist(stream string) error {
	file, err := os.CreateTemp("", "nowen-*.m3u8")
	if err != nil {
		return err
	}
	name := file.Name()
	defer time.AfterFunc(3*time.Minute, func() { _ = os.Remove(name) })
	_, err = file.WriteString("#EXTM3U\n" + stream + "\n")
	if closeErr := file.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("/usr/bin/open", name).Run()
	case "windows":
		return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", name).Run()
	default:
		return exec.Command("xdg-open", name).Run()
	}
}
