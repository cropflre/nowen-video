package service

import (
	"bytes"
	"context"
	"errors"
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

// ErrManagedRemuxAudioUnverified 在客户端显式要求直拷音频（audioCopy=1）
// 但无法通过有效探测确认目标音轨编码时返回，避免静默输出未声明编码。
var ErrManagedRemuxAudioUnverified = errors.New("unable to verify audio codec for remux audio copy")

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

// MP4 audio copy is deliberately conservative for Web browsers. Everything else
// is converted to AAC-LC while video remains bit-for-bit copied. When a native
// Emby client explicitly negotiates AC-3/EAC-3 passthrough in MP4 (audioCopy=1),
// ISOBMFF supports copying AC-3/EAC-3 directly without transcoding to AAC.
var mp4CopyAudioCodecs = map[string]bool{
	"":    true,
	"aac": true,
	"mp3": true,
}

var mp4ClientAudioCopyCodecs = map[string]bool{
	"":     true,
	"aac":  true,
	"mp3":  true,
	"ac3":  true,
	"eac3": true,
}

func managedRemuxMode(media *model.Media) (ManagedRemuxMode, bool) {
	return managedRemuxModeForAudioCodec(media, "", false)
}

func managedRemuxModeForAudioCodec(media *model.Media, overrideAudioCodec string, allowClientAudioCopy bool) (ManagedRemuxMode, bool) {
	if media == nil || media.StreamURL != "" {
		return "", false
	}
	videoCodec := strings.ToLower(strings.TrimSpace(media.VideoCodec))
	if !managedRemuxVideoCodecs[videoCodec] {
		return "", false
	}
	audioCodec := strings.ToLower(strings.TrimSpace(overrideAudioCodec))
	if audioCodec == "" {
		audioCodec = strings.ToLower(strings.TrimSpace(media.AudioCodec))
	}
	if mp4CopyAudioCodecs[audioCodec] {
		return ManagedRemuxCopyAudio, true
	}
	if allowClientAudioCopy && mp4ClientAudioCopyCodecs[audioCodec] {
		return ManagedRemuxCopyAudio, true
	}
	return ManagedRemuxTranscodeAudio, true
}

// HasManagedRemuxRuntime 报告当前 StreamService 是否已挂载受管执行 Runtime。
func (s *StreamService) HasManagedRemuxRuntime() bool {
	return s != nil && s.execution != nil && s.execution.ExecutionRuntime() != nil
}

// ProbeMedia 获取指纹校验有效的媒体探测记录（缓存失效时按需单飞重探并落库）。
func (s *StreamService) ProbeMedia(ctx context.Context, media *model.Media) *model.MediaProbeRecord {
	if s == nil || s.execution == nil || media == nil {
		return nil
	}
	if cached := s.execution.GetCachedMediaProbe(media); cached != nil {
		return cached
	}
	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	record, err := s.execution.ProbeMedia(probeCtx, media)
	if err != nil {
		return nil
	}
	return record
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

// buildManagedRemuxFFmpegArgs 构造保证音画 0ms 对齐且低首屏缓冲的 fMP4 Smart Remux 参数：
//  1. 使用 delay_moov 替代 empty_moov，写入正确的首帧音频/视频偏移，消除 H.264 B 帧解码重排与
//     AAC 编码 priming 导致的“画面慢半拍”。
//  2. 使用 -frag_duration 1000000 配合 frag_keyframe，把单个 8~10 秒（10~14MB）的长 GOP 拆成
//     约 1 秒（~1.5MB）的小分片，防止首个音频包被拖到整段 GOP 末尾导致起播卡顿。
//  3. 使用 -map_chapters -1 丢弃 MKV 章节轨，避免 fMP4 生成多余的 bin_data 轨道干扰播放器时钟。
//  4. 在 start > 0 时使用 -noaccurate_seek，让转码音频与 copy 视频严格从同一关键帧起播，
//     避免视频回退到上一个关键帧而音频从精确秒数开始造成的数秒音画错位。
func buildManagedRemuxFFmpegArgs(inputPath, start string, mode ManagedRemuxMode) []string {
	return buildManagedRemuxFFmpegArgsWithAudio(inputPath, start, mode, 0)
}

func buildManagedRemuxFFmpegArgsWithAudio(inputPath, start string, mode ManagedRemuxMode, audioTrack int) []string {
	if audioTrack < 0 {
		audioTrack = 0
	}
	args := make([]string, 0, 36)
	start = strings.TrimSpace(start)
	if start != "" && start != "0" {
		if parsed, err := strconv.ParseFloat(start, 64); err == nil && parsed > 0 {
			args = append(args, "-noaccurate_seek", "-ss", start)
		}
	}
	args = append(args,
		"-i", inputPath,
		"-map", "0:v:0",
		"-map", fmt.Sprintf("0:a:%d?", audioTrack),
		"-map_chapters", "-1",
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
		"-frag_duration", "1000000",
		"-avoid_negative_ts", "make_zero",
		"-f", "mp4",
		"pipe:1",
	)
	return args
}

// parseFramehashFirstVideoAnchor 解析 `ffmpeg -copyts -frames:v 1 -f framehash -` 输出，
// 返回首帧在源文件中的 DTS/PTS 时间锚点（用于与 -avoid_negative_ts make_zero 后的
// video.currentTime 精确相加得到源时间轴，误差在毫秒级）。
func parseFramehashFirstVideoAnchor(output string) (float64, bool) {
	tbNum := 1.0
	tbDen := 1000.0
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#tb 0:") {
			tbSpec := strings.TrimSpace(strings.TrimPrefix(line, "#tb 0:"))
			parts := strings.Split(tbSpec, "/")
			if len(parts) == 2 {
				num, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
				den, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
				if err1 == nil && err2 == nil && num > 0 && den > 0 {
					tbNum, tbDen = num, den
				}
			}
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) < 3 {
			continue
		}
		scale := tbNum / tbDen
		dtsStr := strings.TrimSpace(parts[1])
		ptsStr := strings.TrimSpace(parts[2])
		ptsVal, ptsErr := strconv.ParseFloat(ptsStr, 64)
		if ptsErr != nil || math.IsNaN(ptsVal) {
			continue
		}
		ptsSec := ptsVal * scale
		if dtsVal, dtsErr := strconv.ParseFloat(dtsStr, 64); dtsErr == nil && !math.IsNaN(dtsVal) {
			dtsSec := dtsVal * scale
			// make_zero 会把首帧 DTS 归零（PTS 变为 ptsSec - dtsSec），因此
			// actualMediaTime = dtsSec + video.currentTime 能精确抵消 B 帧初始 CTS 偏移。
			if dtsSec >= 0 && ptsSec-dtsSec >= 0 && ptsSec-dtsSec <= 0.5 {
				return dtsSec, true
			}
		}
		if ptsSec >= 0 {
			return ptsSec, true
		}
	}
	return 0, false
}

// ResolveRemuxSeekAnchor 使用与 ManagedRemuxStream 完全一致的 `ffmpeg -noaccurate_seek -ss`
// 探测实际落点的第一帧时间戳，保证 MKV Cues 跳转后视频、音频、字幕、弹幕四条时间轴严格对齐。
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
	ffmpegPath := "ffmpeg"
	if s.cfg != nil && strings.TrimSpace(s.cfg.App.FFmpegPath) != "" {
		ffmpegPath = s.cfg.App.FFmpegPath
	}

	probeCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()

	// 保持与前端 URL `start=xxx.xxx` 相同的三位小数字符串，确保本次探测与后续
	// ManagedRemuxStream 传入 -ss 的参数完全一致，命中同一个 MKV Cluster Cue。
	seekStr := fmt.Sprintf("%.3f", targetSec)
	normalizedSeek, _ := strconv.ParseFloat(seekStr, 64)

	cmd := exec.CommandContext(
		probeCtx,
		ffmpegPath,
		"-v", "error",
		"-noaccurate_seek", "-ss", seekStr,
		"-copyts",
		"-i", media.FilePath,
		"-map", "0:v:0",
		"-c:v", "copy",
		"-frames:v", "1",
		"-f", "framehash",
		"-",
	)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return normalizedSeek, normalizedSeek, false
	}

	anchor, ok := parseFramehashFirstVideoAnchor(out.String())
	if !ok {
		return normalizedSeek, normalizedSeek, false
	}
	return anchor, normalizedSeek, true
}

// ManagedRemuxStream is the production remux path used by all first-party
// clients. It runs inside the shared media execution runtime and automatically
// selects either zero-copy audio or AAC audio conversion while always copying
// compatible video.
func (s *StreamService) ManagedRemuxStream(mediaID string, w http.ResponseWriter, r *http.Request) error {
	if s.execution == nil || s.execution.ExecutionRuntime() == nil {
		return fmt.Errorf("媒体执行 Runtime 不可用")
	}
	media, err := s.mediaRepo.FindByID(mediaID)
	if err != nil {
		return ErrMediaNotFound
	}
	audioTrack := 0
	if rawTrack := strings.TrimSpace(r.URL.Query().Get("audioTrack")); rawTrack != "" {
		if parsed, err := strconv.Atoi(rawTrack); err == nil && parsed >= 0 {
			audioTrack = parsed
		}
	} else if rawTrack := strings.TrimSpace(r.URL.Query().Get("audio_track")); rawTrack != "" {
		if parsed, err := strconv.Atoi(rawTrack); err == nil && parsed >= 0 {
			audioTrack = parsed
		}
	}

	selectedAudioCodec := ""
	probeFound := false
	if probe := s.ProbeMedia(r.Context(), media); probe != nil {
		if audios := probe.AudioStreams(); audioTrack >= 0 && audioTrack < len(audios) {
			selectedAudioCodec = audios[audioTrack].Codec
			probeFound = true
		}
	}

	allowClientAudioCopy := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("audioCopy")), "1") ||
		strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("audioCopy")), "true")

	var mode ManagedRemuxMode
	var ok bool
	if !probeFound {
		if allowClientAudioCopy {
			// 客户端明确要求音频直拷（如仅支持 AC-3/EAC-3），但当前文件无法通过有效探测验证音轨编码：
			// 绝不借用可能已过期的数据库记录盲目直拷，直接拒绝。
			return fmt.Errorf("%w: media=%s audioTrack=%d", ErrManagedRemuxAudioUnverified, mediaID, audioTrack)
		}
		// 无法通过有效探测确认目标音轨真实编码时，绝不盲目直拷音频，安全降级为转码 AAC
		if _, canVideoCopy := managedRemuxModeForAudioCodec(media, "", false); canVideoCopy {
			mode, ok = ManagedRemuxTranscodeAudio, true
		}
	} else {
		mode, ok = managedRemuxModeForAudioCodec(media, selectedAudioCodec, allowClientAudioCopy)
	}
	if !ok {
		return fmt.Errorf("媒体视频编码不适合 Remux: %s", media.VideoCodec)
	}

	inputPath := media.FilePath
	if IsWebDAVPath(inputPath) {
		inputPath = ResolveRemoteFFmpegURL(s.cfg, inputPath)
	} else if _, err := os.Stat(inputPath); err != nil {
		return fmt.Errorf("媒体文件不可访问: %w", err)
	}

	args := buildManagedRemuxFFmpegArgsWithAudio(inputPath, r.URL.Query().Get("start"), mode, audioTrack)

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
