package transcode

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	playbacksession "github.com/nowen-video/nowen-video/internal/playback/session"
	"github.com/nowen-video/nowen-video/internal/service/ffmpeg"
	transcodeexecutor "github.com/nowen-video/nowen-video/internal/transcode/executor"
	transcodegovernor "github.com/nowen-video/nowen-video/internal/transcode/governor"
	transcodeprofile "github.com/nowen-video/nowen-video/internal/transcode/profile"
	transcoderuntime "github.com/nowen-video/nowen-video/internal/transcode/runtime"
	"go.uber.org/zap"
)

const (
	defaultSegmentDuration     = 2
	defaultPlaylistWindow      = 30
	defaultDeleteThreshold     = 10
	defaultFirstSegmentTimeout = 12 * time.Second
	defaultHardwareStartBudget = 4 * time.Second
	defaultFirstSegmentPoll    = 50 * time.Millisecond
	defaultX264Preset          = "veryfast"
	defaultQSVPreset           = "faster"
)

type Config struct {
	FFmpegPath  string
	HWAccel     string
	VAAPIDevice string
	Threads     int

	SegmentDuration     int
	PlaylistWindow      int
	DeleteThreshold     int
	FirstSegmentTimeout time.Duration
	HardwareStartBudget time.Duration
	FirstSegmentPoll    time.Duration

	X264Preset string
	QSVPreset  string
}

func DefaultConfig(ffmpegPath, hwAccel, vaapiDevice string, threads int) Config {
	return Config{
		FFmpegPath:          ffmpegPath,
		HWAccel:             hwAccel,
		VAAPIDevice:         vaapiDevice,
		Threads:             threads,
		SegmentDuration:     defaultSegmentDuration,
		PlaylistWindow:      defaultPlaylistWindow,
		DeleteThreshold:     defaultDeleteThreshold,
		FirstSegmentTimeout: defaultFirstSegmentTimeout,
		HardwareStartBudget: defaultHardwareStartBudget,
		FirstSegmentPoll:    defaultFirstSegmentPoll,
		X264Preset:          defaultX264Preset,
		QSVPreset:           defaultQSVPreset,
	}
}

type Runtime interface {
	Run(context.Context, transcodegovernor.Kind, transcodeexecutor.Command, transcodeexecutor.Callbacks) transcodeexecutor.Result
}

var _ Runtime = (*transcoderuntime.Runtime)(nil)

type Runner struct {
	sessions *playbacksession.Manager
	runtime  Runtime
	cfg      Config
	logger   *zap.SugaredLogger
}

type StartRequest struct {
	SessionID       string
	GenerationID    uint64
	InputPath       string
	ExtraInput      []string
	ProfileID       string
	StartPositionMS int64
	FPS             float64
	Backend         string
	VideoFilter     string
}

type ReadyResult struct {
	Session    playbacksession.SessionSnapshot
	Generation playbacksession.GenerationSnapshot
	StartupMS  int64
	Err        error
}

type Execution struct {
	ready     chan ReadyResult
	done      chan transcodeexecutor.Result
	readyOnce sync.Once
	doneOnce  sync.Once
}

func (e *Execution) Ready() <-chan ReadyResult             { return e.ready }
func (e *Execution) Done() <-chan transcodeexecutor.Result { return e.done }

func (e *Execution) WaitReady(ctx context.Context) (ReadyResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case result, ok := <-e.ready:
		if !ok {
			return ReadyResult{}, errors.New("playback readiness result is unavailable")
		}
		return result, result.Err
	case <-ctx.Done():
		return ReadyResult{}, ctx.Err()
	}
}

func NewRunner(sessions *playbacksession.Manager, runtime Runtime, cfg Config, logger *zap.SugaredLogger) (*Runner, error) {
	if sessions == nil {
		return nil, fmt.Errorf("playback session manager is required")
	}
	if runtime == nil {
		return nil, fmt.Errorf("media execution runtime is required")
	}
	if logger == nil {
		logger = zap.NewNop().Sugar()
	}
	if cfg.FFmpegPath == "" {
		cfg.FFmpegPath = "ffmpeg"
	}
	if cfg.SegmentDuration <= 0 {
		cfg.SegmentDuration = defaultSegmentDuration
	}
	if cfg.PlaylistWindow <= 0 {
		cfg.PlaylistWindow = defaultPlaylistWindow
	}
	if cfg.DeleteThreshold <= 0 {
		cfg.DeleteThreshold = defaultDeleteThreshold
	}
	if cfg.FirstSegmentTimeout <= 0 {
		cfg.FirstSegmentTimeout = defaultFirstSegmentTimeout
	}
	if cfg.HardwareStartBudget <= 0 {
		cfg.HardwareStartBudget = defaultHardwareStartBudget
	}
	if cfg.FirstSegmentPoll <= 0 {
		cfg.FirstSegmentPoll = defaultFirstSegmentPoll
	}
	if cfg.X264Preset == "" {
		cfg.X264Preset = defaultX264Preset
	}
	if cfg.QSVPreset == "" {
		cfg.QSVPreset = defaultQSVPreset
	}
	if err := ffmpeg.ValidateRollingHLSOptions(ffmpeg.RollingHLSOptions{
		ListSize:        cfg.PlaylistWindow,
		DeleteThreshold: cfg.DeleteThreshold,
	}); err != nil {
		return nil, err
	}
	return &Runner{sessions: sessions, runtime: runtime, cfg: cfg, logger: logger}, nil
}

func (r *Runner) Start(ctx context.Context, request StartRequest) (*Execution, error) {
	if ctx != nil {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
	}
	if strings.TrimSpace(request.SessionID) == "" || request.GenerationID == 0 {
		return nil, fmt.Errorf("session id and generation id are required")
	}
	if strings.TrimSpace(request.InputPath) == "" {
		return nil, fmt.Errorf("transcode input path is required")
	}

	runtimeView, err := r.sessions.Runtime(request.SessionID, request.GenerationID)
	if err != nil {
		return nil, err
	}
	if request.ProfileID == "" {
		request.ProfileID = runtimeView.Snapshot.ProfileID
	}
	if request.StartPositionMS <= 0 {
		request.StartPositionMS = runtimeView.Snapshot.StartPositionMS
	}
	if _, ok := transcodeprofile.Runtime(request.ProfileID); !ok {
		return nil, fmt.Errorf("unknown runtime transcode profile %q", request.ProfileID)
	}
	processLease, err := r.sessions.AcquireProcess(request.SessionID, request.GenerationID)
	if err != nil {
		return nil, err
	}

	execution := &Execution{
		ready: make(chan ReadyResult, 1),
		done:  make(chan transcodeexecutor.Result, 1),
	}
	go func() {
		defer processLease.Release()
		r.run(runtimeView, request, execution)
	}()
	return execution, nil
}

func (r *Runner) run(runtimeView playbacksession.GenerationRuntime, request StartRequest, execution *Execution) {
	startedAt := time.Now()
	deadline := startedAt.Add(r.cfg.FirstSegmentTimeout)
	preferredBackend := request.Backend
	if preferredBackend == "" {
		preferredBackend = r.cfg.HWAccel
	}
	if preferredBackend == "" {
		preferredBackend = ffmpeg.HWAccelNone
	}
	backends := []string{preferredBackend}
	if preferredBackend != ffmpeg.HWAccelNone {
		backends = append(backends, ffmpeg.HWAccelNone)
	}

	var readyMu sync.Mutex
	readyPublished := false
	publishReady := func() error {
		readyMu.Lock()
		defer readyMu.Unlock()
		if readyPublished {
			return nil
		}
		if err := r.publishReady(request, execution, startedAt); err != nil {
			return err
		}
		readyPublished = true
		return nil
	}
	isReady := func() bool {
		readyMu.Lock()
		defer readyMu.Unlock()
		return readyPublished
	}

	var finalResult transcodeexecutor.Result
	var lastWatchErr error
	for attemptIndex, backend := range backends {
		if runtimeView.Context.Err() != nil {
			finalResult = transcodeexecutor.Result{Err: runtimeView.Context.Err(), Cancelled: true}
			break
		}
		if time.Now().After(deadline) {
			finalResult = transcodeexecutor.Result{Err: context.DeadlineExceeded, TimedOut: true}
			lastWatchErr = context.DeadlineExceeded
			break
		}
		if attemptIndex > 0 {
			if err := resetOutputDirectory(runtimeView.OutputDir); err != nil {
				finalResult = transcodeexecutor.Result{Err: fmt.Errorf("reset generation output: %w", err)}
				break
			}
		}
		_ = r.sessions.ResetGenerationAttempt(request.SessionID, request.GenerationID, backend)

		attemptDeadline := deadline
		if backend != ffmpeg.HWAccelNone {
			hardwareDeadline := time.Now().Add(r.cfg.HardwareStartBudget)
			if hardwareDeadline.Before(attemptDeadline) {
				attemptDeadline = hardwareDeadline
			}
		}
		attemptCtx, cancelAttempt := context.WithCancel(runtimeView.Context)
		watchCtx, cancelWatch := context.WithDeadline(runtimeView.Context, attemptDeadline)
		watchDone := make(chan error, 1)
		go func() {
			err := r.waitForFirstSegment(watchCtx, runtimeView.OutputDir)
			if err == nil {
				err = publishReady()
			}
			if err != nil {
				cancelAttempt()
			}
			watchDone <- err
		}()

		args, err := r.buildArgs(runtimeView, request, backend)
		if err != nil {
			cancelAttempt()
			cancelWatch()
			lastWatchErr = <-watchDone
			finalResult = transcodeexecutor.Result{Err: err}
			break
		}
		kind := transcodegovernor.KindSoftwareTranscode
		if backend != ffmpeg.HWAccelNone {
			kind = transcodegovernor.KindHardwareTranscode
		}
		finalResult = r.runtime.Run(attemptCtx, kind, transcodeexecutor.Command{
			Path:       r.cfg.FFmpegPath,
			Args:       args,
			StderrTail: 80,
		}, transcodeexecutor.Callbacks{
			OnStarted: func(process *os.Process) {
				pid := 0
				if process != nil {
					pid = process.Pid
				}
				_ = r.sessions.MarkGenerationStarted(request.SessionID, request.GenerationID, backend, pid)
			},
			OnProgress: func(progress transcodeexecutor.Progress) {
				_ = r.sessions.MarkGenerationProgress(request.SessionID, request.GenerationID, progress.OutTimeMS, progress.Speed)
			},
		})
		cancelAttempt()
		cancelWatch()
		lastWatchErr = <-watchDone

		if !isReady() {
			if available, availableErr := firstSegmentAvailable(runtimeView.OutputDir); availableErr == nil && available {
				if err := publishReady(); err != nil && finalResult.Err == nil {
					finalResult.Err = err
				}
			}
		}
		if isReady() {
			if finalResult.Err == nil {
				_ = r.sessions.MarkGenerationCompleted(request.SessionID, request.GenerationID)
			} else if runtimeView.Context.Err() == nil {
				_ = r.sessions.MarkGenerationFailed(request.SessionID, request.GenerationID, "ffmpeg_failed", finalResult.ErrorText())
			}
			break
		}

		if lastWatchErr != nil && !errors.Is(lastWatchErr, context.Canceled) && !errors.Is(lastWatchErr, context.DeadlineExceeded) {
			if finalResult.Err == nil {
				finalResult.Err = lastWatchErr
			}
			break
		}
		canFallback := backend != ffmpeg.HWAccelNone && runtimeView.Context.Err() == nil && time.Now().Before(deadline)
		if canFallback {
			r.logger.Warnw("playback hardware startup failed; falling back to software",
				"session_id", request.SessionID,
				"generation_id", request.GenerationID,
				"backend", backend,
				"error", finalResult.ErrorText(),
				"watch_error", lastWatchErr,
			)
			continue
		}
		break
	}

	if !isReady() {
		errorCode := "ffmpeg_failed"
		if finalResult.TimedOut || errors.Is(finalResult.Err, context.DeadlineExceeded) || errors.Is(lastWatchErr, context.DeadlineExceeded) {
			errorCode = "first_segment_timeout"
		}
		if runtimeView.Context.Err() != nil || (finalResult.Cancelled && !errors.Is(lastWatchErr, context.DeadlineExceeded)) {
			errorCode = "session_cancelled"
		}
		message := finalResult.ErrorText()
		if message == "" && lastWatchErr != nil {
			message = lastWatchErr.Error()
		}
		if message == "" {
			message = errorCode
		}
		_ = r.sessions.MarkGenerationFailed(request.SessionID, request.GenerationID, errorCode, message)
		execution.signalReady(ReadyResult{StartupMS: time.Since(startedAt).Milliseconds(), Err: finalResult.Err})
	}
	execution.signalDone(finalResult)
}

func (r *Runner) publishReady(request StartRequest, execution *Execution, startedAt time.Time) error {
	if err := r.sessions.MarkFirstSegmentReady(request.SessionID, request.GenerationID); err != nil {
		return err
	}
	sessionSnapshot, err := r.sessions.ActivateGeneration(request.SessionID, request.GenerationID)
	if err != nil {
		return err
	}
	generation := playbacksession.GenerationSnapshot{}
	if sessionSnapshot.Generation != nil {
		generation = *sessionSnapshot.Generation
	}
	execution.signalReady(ReadyResult{
		Session:    sessionSnapshot,
		Generation: generation,
		StartupMS:  time.Since(startedAt).Milliseconds(),
	})
	return nil
}

func (r *Runner) buildArgs(runtimeView playbacksession.GenerationRuntime, request StartRequest, backend string) ([]string, error) {
	profile, ok := transcodeprofile.Runtime(request.ProfileID)
	if !ok {
		return nil, fmt.Errorf("unknown runtime transcode profile %q", request.ProfileID)
	}
	fps := request.FPS
	if fps <= 0 {
		fps = 25
	}
	qsvGlobalQuality := 0
	if backend == ffmpeg.HWAccelQSV {
		qsvGlobalQuality = 23
	}
	ffProfile := ffmpeg.Profile{
		Width:        profile.Width,
		Height:       profile.Height,
		VideoBitrate: profile.VideoBitrate,
		AudioBitrate: profile.AudioBitrate,
	}
	maxTotalBps := runtimeView.Snapshot.MaxBitrate
	var fpsFilter string
	if maxTotalBps > 0 {
		ffProfile = applyMaxBitrateBudget(ffProfile, maxTotalBps)
		// 显式限速时 QSV 切回码率模式，确保硬件编码同样遵守上限
		qsvGlobalQuality = 0
		// 极低码率档位（<= 500 kbps）将高帧率源（如 60fps）收敛到 30fps，
		// 避免高频帧头与 MPEG-TS PES 封装开销导致 10s/30s 平均码率轻微越界，同时提升单帧画质。
		if maxTotalBps <= 500_000 && backend == ffmpeg.HWAccelNone {
			switch {
			case request.FPS <= 0:
				// FFprobe 不可用时让 FFmpeg 读取实际输入帧率，避免将 24/25 fps 素材升帧。
				// GOP 取上界，低帧率由按分片时间强制关键帧的规则对齐。
				fps = 30
				fpsFilter = "fps='if(gt(source_fps,0),min(source_fps,30),30)'"
			case fps > 30.5:
				fps = 30
				fpsFilter = "fps=30"
			}
		}
	}
	gopSize := int(math.Round(fps * float64(r.cfg.SegmentDuration)))
	if gopSize < 1 {
		gopSize = r.cfg.SegmentDuration * 25
	}
	videoFilter := request.VideoFilter
	if videoFilter == "" && backend == ffmpeg.HWAccelNone {
		videoFilter = fitScaleFilter(ffProfile.Width, ffProfile.Height)
	}
	if fpsFilter != "" {
		if videoFilter != "" {
			videoFilter += ","
		}
		videoFilter += fpsFilter
	}
	args := ffmpeg.BuildRollingHLSArgs(ffmpeg.BuildOptions{
		InputPath:             request.InputPath,
		OutputDir:             runtimeView.OutputDir,
		ExtraInput:            request.ExtraInput,
		HWAccel:               backend,
		Profile:               ffProfile,
		VAAPIDevice:           r.cfg.VAAPIDevice,
		X264Preset:            r.cfg.X264Preset,
		QSVPreset:             r.cfg.QSVPreset,
		Threads:               r.cfg.Threads,
		UseCRF:                backend == ffmpeg.HWAccelNone,
		CRF:                   23,
		SoftwareTune:          "zerolatency",
		NvencTune:             "ll",
		QSVAttachOutputFormat: false,
		QSVGlobalQuality:      qsvGlobalQuality,
		VideoFilter:           videoFilter,
		HLSTime:               r.cfg.SegmentDuration,
		HLSFlags:              "delete_segments+temp_file+independent_segments+program_date_time",
		ForceKeyFrames:        true,
		StartOffsetSec:        float64(request.StartPositionMS) / 1000,
		GOPSize:               gopSize,
	}, ffmpeg.RollingHLSOptions{
		ListSize:        r.cfg.PlaylistWindow,
		DeleteThreshold: r.cfg.DeleteThreshold,
		SegmentPattern:  "seg_%06d.ts",
		MapAudioTrack:   true,
		AudioTrack:      runtimeView.Snapshot.AudioTrack,
	})
	return withMachineProgress(args), nil
}

// applyMaxBitrateBudget 按请求的总码率上限（bps）为完整 MPEG-TS 分片（视频 + 音频 + TS 封装开销）
// 分配严格受控的编码预算，并在极低带宽档位自动下调分辨率与 VBV 缓冲区大小，
// 确保短片（10s）与长片（30s+）的完整 TS 平均码率均严格不超过目标上限。
func applyMaxBitrateBudget(base ffmpeg.Profile, maxTotalBps int) ffmpeg.Profile {
	if maxTotalBps <= 0 {
		return base
	}
	audioBps := parseBitrateString(base.AudioBitrate)
	if audioBps <= 0 {
		audioBps = 128_000
	}
	switch {
	case maxTotalBps <= 192_000 && audioBps > 32_000:
		audioBps = 32_000
	case maxTotalBps <= 350_000 && audioBps > 48_000:
		audioBps = 48_000
	case maxTotalBps <= 600_000 && audioBps > 64_000:
		audioBps = 64_000
	case maxTotalBps <= 1_000_000 && audioBps > 96_000:
		audioBps = 96_000
	}

	// MPEG-TS 封装 + PCR/PAT/PMT/PES 固定开销 + 短窗 VBV 余量：
	// 高码率预留 ~16%，中低码率预留 ~18%-26%（低码率至少预留 68 kbps 覆盖 TS 封包底噪）
	overheadRatio := 0.16
	minOverhead := 56_000
	switch {
	case maxTotalBps <= 350_000:
		overheadRatio = 0.26
		minOverhead = 68_000
	case maxTotalBps <= 600_000:
		overheadRatio = 0.22
	case maxTotalBps <= 1_600_000:
		overheadRatio = 0.18
	}
	overheadBps := int(float64(maxTotalBps) * overheadRatio)
	if overheadBps < minOverhead && maxTotalBps > 160_000 {
		overheadBps = minOverhead
	}

	videoBps := maxTotalBps - audioBps - overheadBps
	if videoBps < 64_000 {
		videoBps = 64_000
	}
	videoK := videoBps / 1000
	// 使用 1x 缓冲区（约 1s VBV 窗口），防止短片初期因大 VBV 预充导致平均码率越过上限
	bufK := videoK
	if maxTotalBps > 4_000_000 {
		bufK = videoK * 2
	}
	audioK := audioBps / 1000

	out := base
	// 低码率档位同步下调最大目标分辨率，避免高分辨率下 x264 撞到 QP=51 下限导致码率压不住
	switch {
	case maxTotalBps <= 350_000:
		if out.Width > 320 || out.Height > 180 {
			out.Width, out.Height = 320, 180
		}
	case maxTotalBps <= 700_000:
		if out.Width > 640 || out.Height > 360 {
			out.Width, out.Height = 640, 360
		}
	case maxTotalBps <= 1_200_000:
		if out.Width > 854 || out.Height > 480 {
			out.Width, out.Height = 854, 480
		}
	}
	out.VideoBitrate = fmt.Sprintf("%dk", videoK)
	out.MaxBitrate = fmt.Sprintf("%dk", videoK)
	out.BufSize = fmt.Sprintf("%dk", bufK)
	out.AudioBitrate = fmt.Sprintf("%dk", audioK)
	return out
}

func parseBitrateString(raw string) int {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return 0
	}
	mul := 1
	switch {
	case strings.HasSuffix(s, "k"):
		mul = 1000
		s = strings.TrimSuffix(s, "k")
	case strings.HasSuffix(s, "m"):
		mul = 1_000_000
		s = strings.TrimSuffix(s, "m")
	}
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n <= 0 {
		return 0
	}
	return n * mul
}

func (r *Runner) waitForFirstSegment(ctx context.Context, outputDir string) error {
	ticker := time.NewTicker(r.cfg.FirstSegmentPoll)
	defer ticker.Stop()
	for {
		available, err := firstSegmentAvailable(outputDir)
		if err == nil && available {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func firstSegmentAvailable(outputDir string) (bool, error) {
	manifestPath := filepath.Join(outputDir, "stream.m3u8")
	content, err := os.ReadFile(manifestPath)
	if err != nil {
		return false, err
	}
	for _, rawLine := range strings.Split(string(content), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if filepath.Base(line) != line || strings.ContainsAny(line, `/\\`) {
			return false, fmt.Errorf("unsafe segment path in generated manifest: %q", line)
		}
		info, err := os.Stat(filepath.Join(outputDir, line))
		if err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			return true, nil
		}
	}
	return false, nil
}

func resetOutputDirectory(outputDir string) error {
	entries, err := os.ReadDir(outputDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(outputDir, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

func withMachineProgress(args []string) []string {
	if len(args) == 0 {
		return nil
	}
	outputIndex := len(args) - 1
	result := make([]string, 0, len(args)+3)
	result = append(result, args[:outputIndex]...)
	result = append(result, "-progress", "pipe:2", "-nostats")
	result = append(result, args[outputIndex])
	return result
}

func fitScaleFilter(width, height int) string {
	return fmt.Sprintf(
		"scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:color=black,setsar=1",
		width,
		height,
		width,
		height,
	)
}

func (e *Execution) signalReady(result ReadyResult) {
	e.readyOnce.Do(func() {
		e.ready <- result
		close(e.ready)
	})
}

func (e *Execution) signalDone(result transcodeexecutor.Result) {
	e.doneOnce.Do(func() {
		e.done <- result
		close(e.done)
	})
}
