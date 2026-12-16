package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"

	ph "github.com/nowen-video/nowen-video/internal/playerhelper"
)

func (h *helper) mpvArgs(job ph.Command) []string {
	args := []string{"--no-config", "--no-load-scripts", "--no-ytdl", "--no-input-terminal", "--term-osd=force", "--term-status-msg=NV:${=time-pos}:${=duration}", "--msg-level=all=status", "--volume=" + strconv.Itoa(job.Volume)}
	if job.Start > 0 {
		args = append(args, "--start="+strconv.FormatFloat(job.Start, 'f', 3, 64))
	}
	if job.Fullscreen {
		args = append(args, "--fullscreen")
	}
	if job.OnTop {
		args = append(args, "--ontop")
	}
	switch job.Language {
	case "off":
		args = append(args, "--sid=no")
	case "zh", "en", "ja":
		args = append(args, "--slang="+job.Language)
	}
	if job.Subtitle && job.Language != "off" {
		args = append(args, "--sub-file="+h.endpoint(job, "subtitle"))
	}
	return append(args, "--", h.endpoint(job, "video"))
}

func statusLine(data []byte, atEOF bool) (int, []byte, error) {
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		return i + 1, data[:i], nil
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

func readProgress(r io.Reader, send func(ph.Report)) {
	scanner := bufio.NewScanner(r)
	scanner.Split(statusLine)
	last := ph.Report{}
	started := false
	var next time.Time
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "NV:") {
			continue
		}
		var pos, dur float64
		if n, _ := fmt.Sscanf(line, "NV:%f:%f", &pos, &dur); n < 1 || pos < 0 {
			continue
		}
		last = ph.Report{Position: pos, Duration: dur}
		if !started {
			send(ph.Report{State: "started"})
			started = true
			next = time.Now().Add(10 * time.Second)
		}
		if last.HasProgress() && time.Now().After(next) {
			last.State = "progress"
			send(last)
			next = time.Now().Add(10 * time.Second)
		}
	}
	if !started {
		send(ph.Report{State: "failed"})
		return
	}
	last.State = "ended"
	send(last)
}

func (h *helper) playMPV(job ph.Command) {
	cmd := exec.Command(h.mpv, h.mpvArgs(job)...)
	out, err := cmd.StdoutPipe()
	if err == nil {
		cmd.Stderr = cmd.Stdout
		err = cmd.Start()
	}
	if err != nil {
		fmt.Println("无法启动 MPV，请检查安装。")
		h.report(job, ph.Report{State: "failed"})
		return
	}
	readProgress(out, func(r ph.Report) {
		if !h.report(job, r) {
			fmt.Println("播放状态未同步，请检查服务器连接。")
		}
		if r.State == "failed" {
			fmt.Println("MPV 未能打开影片。")
		}
	})
	_ = cmd.Wait()
}
