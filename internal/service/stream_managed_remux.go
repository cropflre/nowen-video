package service

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/nowen-video/nowen-video/internal/model"
	transcodeexecutor "github.com/nowen-video/nowen-video/internal/transcode/executor"
	transcodegovernor "github.com/nowen-video/nowen-video/internal/transcode/governor"
)

type ManagedRemuxMode string

const (
	ManagedRemuxCopyAudio      ManagedRemuxMode = "remux"
	ManagedRemuxTranscodeAudio ManagedRemuxMode = "smart_remux"
)

// managedRemuxVideoCodecs are safe to copy into fragmented MP4 for the broad
// Web/desktop/mobile playback contract. HEVC remains capability-gated by the
// playback planner; H.264 is the universal smart-remux path.
var managedRemuxVideoCodecs = map[string]bool{
	"h264": true,
	"avc":  true,
	"avc1": true,
	"h265": true,
	"hevc": true,
}

// MP4 audio copy is deliberately conservative. Everything else is converted to
// AAC-LC while video remains bit-for-bit copied, covering DTS/TrueHD/FLAC/Opus
// sources without the startup cost of full video transcoding.
var mp4CopyAudioCodecs = map[string]bool{
	"":    true,
	"aac": true,
	"mp3": true,
}

func managedRemuxMode(media *model.Media) (ManagedRemuxMode, bool) {
	if media == nil || media.StreamURL != "" {
		return "", false
	}
	videoCodec := strings.ToLower(strings.TrimSpace(media.VideoCodec))
	if !managedRemuxVideoCodecs[videoCodec] {
		return "", false
	}
	audioCodec := strings.ToLower(strings.TrimSpace(media.AudioCodec))
	if mp4CopyAudioCodecs[audioCodec] {
		return ManagedRemuxCopyAudio, true
	}
	return ManagedRemuxTranscodeAudio, true
}

// CanManagedRemuxByID reports whether video can be copied into fragmented MP4.
// Full video transcoding remains the fallback for incompatible video codecs.
func (s *StreamService) CanManagedRemuxByID(mediaID string) (ManagedRemuxMode, bool, error) {
	media, err := s.mediaRepo.FindByID(mediaID)
	if err != nil {
		return "", false, ErrMediaNotFound
	}
	mode, ok := managedRemuxMode(media)
	return mode, ok, nil
}

// buildManagedRemuxFFmpegArgs 构造保证音画 0ms 对齐的 fMP4 Smart Remux 参数：
//  1. 使用 delay_moov 替代 empty_moov，让 FFmpeg 写入正确的 MP4 elst Edit List，
//     彻底消除 H.264 B 帧解码延迟与 AAC 编码首帧延迟导致的“画面慢半拍”。
//  2. 在 start > 0 时使用 -noaccurate_seek，让转码音频与 copy 视频严格从同一关键帧起播，
//     避免视频回退到上一个关键帧而音频从精确秒数开始造成的数秒音画错位。
func buildManagedRemuxFFmpegArgs(inputPath, start string, mode ManagedRemuxMode) []string {
	args := make([]string, 0, 32)
	start = strings.TrimSpace(start)
	if start != "" && start != "0" {
		if parsed, err := strconv.ParseFloat(start, 64); err == nil && parsed > 0 {
			args = append(args, "-noaccurate_seek", "-ss", start)
		}
	}
	args = append(args,
		"-i", inputPath,
		"-map", "0:v:0",
		"-map", "0:a:0?",
		"-c:v", "copy",
	)
	if mode == ManagedRemuxTranscodeAudio {
		args = append(args,
			"-c:a", "aac",
			"-profile:a", "aac_low",
			"-b:a", "192k",
			"-ac", "2",
		)
	} else {
		args = append(args, "-c:a", "copy")
	}
	args = append(args,
		"-sn",
		"-dn",
		"-movflags", "frag_keyframe+delay_moov+default_base_moof",
		"-avoid_negative_ts", "make_zero",
		"-f", "mp4",
		"pipe:1",
	)
	return args
}

// ResolveRemuxSeekAnchor 探测目标时间之前最近的视频关键帧时间戳，供前端同步字幕/弹幕偏移，
// 使视频、音频、字幕、弹幕四条时间轴在拖动进度条与续播时严格对齐到同一关键帧。
func (s *StreamService) ResolveRemuxSeekAnchor(ctx context.Context, mediaID string, targetSec float64) (actualStart float64, seekStart float64, probed bool) {
	if targetSec <= 0 || math.IsNaN(targetSec) || math.IsInf(targetSec, 0) {
		return 0, 0, false
	}
	media, err := s.mediaRepo.FindByID(mediaID)
	if err != nil || media == nil || media.StreamURL != "" || IsWebDAVPath(media.FilePath) {
		return targetSec, targetSec, false
	}
	if _, err := os.Stat(media.FilePath); err != nil {
		return targetSec, targetSec, false
	}
	ffprobePath := "ffprobe"
	if s.cfg != nil && strings.TrimSpace(s.cfg.App.FFprobePath) != "" {
		ffprobePath = s.cfg.App.FFprobePath
	}

	probeCtx, cancel := context.WithTimeout(ctx, 700*time.Millisecond)
	defer cancel()

	windowStart := math.Max(0, targetSec-14.0)
	windowEnd := targetSec + 0.5
	interval := fmt.Sprintf("%.3f%%%.3f", windowStart, windowEnd)

	cmd := exec.CommandContext(
		probeCtx,
		ffprobePath,
		"-v", "error",
		"-select_streams", "v:0",
		"-read_intervals", interval,
		"-show_entries", "packet=pts_time,flags",
		"-print_format", "csv=p=0",
		media.FilePath,
	)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return targetSec, targetSec, false
	}

	bestKF := -1.0
	for _, line := range strings.Split(out.String(), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) < 2 || !strings.Contains(parts[1], "K") {
			continue
		}
		pts, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		if err != nil || math.IsNaN(pts) {
			continue
		}
		if pts <= targetSec+0.02 && pts > bestKF {
			bestKF = pts
		}
	}
	if bestKF < 0 {
		return targetSec, targetSec, false
	}
	// +0.05s 确保 FFmpeg -noaccurate_seek -ss 稳定落在 bestKF 关键帧上，不回退到更早的 GOP
	return bestKF, bestKF + 0.05, true
}

// ManagedRemuxStream is the production remux path used by all first-party
// clients. It runs inside the shared media execution runtime and automatically
// selects either zero-copy audio or AAC audio conversion while always copying
// compatible video.
func (s *StreamService) ManagedRemuxStream(mediaID string, w http.ResponseWriter, r *http.Request) error {
	media, err := s.mediaRepo.FindByID(mediaID)
	if err != nil {
		return ErrMediaNotFound
	}
	mode, ok := managedRemuxMode(media)
	if !ok {
		return fmt.Errorf("媒体视频编码不适合 Remux: %s", media.VideoCodec)
	}
	if s.execution == nil || s.execution.ExecutionRuntime() == nil {
		return fmt.Errorf("媒体执行 Runtime 不可用")
	}

	inputPath := media.FilePath
	if IsWebDAVPath(inputPath) {
		inputPath = ResolveRemoteFFmpegURL(s.cfg, inputPath)
	} else if _, err := os.Stat(inputPath); err != nil {
		return fmt.Errorf("媒体文件不可访问: %w", err)
	}

	args := buildManagedRemuxFFmpegArgs(inputPath, r.URL.Query().Get("start"), mode)

	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Accept-Ranges", "none")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Stream-Mode", string(mode))
	w.Header().Set("X-Video-Codec", "copy")
	if mode == ManagedRemuxTranscodeAudio {
		w.Header().Set("X-Audio-Codec", "aac")
	} else {
		w.Header().Set("X-Audio-Codec", "copy")
	}

	ctx := r.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	result := s.execution.ExecutionRuntime().Run(ctx, transcodegovernor.KindRemux, transcodeexecutor.Command{
		Path:       s.cfg.App.FFmpegPath,
		Args:       args,
		Stdout:     w,
		StderrTail: 60,
		Prepare: func(cmd *exec.Cmd) {
			setLowPriority(cmd)
		},
	}, transcodeexecutor.Callbacks{})

	if ctx.Err() != nil || result.Cancelled {
		s.logger.Debugf("Managed Remux 客户端已断开 media=%s mode=%s", mediaID, mode)
		return nil
	}
	if result.Err != nil {
		return fmt.Errorf("managed remux 失败 mode=%s: %s", mode, result.ErrorText())
	}
	return nil
}
