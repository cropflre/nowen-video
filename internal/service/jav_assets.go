package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/nowen-video/nowen-video/internal/config"
	"github.com/nowen-video/nowen-video/internal/model"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	maxJavImageDimension = 16384 // 单边最大像素上限，防止解压炸弹
)

// JavAssetService 管理作品封面原图、竖版海报衍生图、背景图、剧照、演员头像与按需 FFmpeg 截帧。
// 所有资产默认保存在 <DataDir>/jav-assets/ 下，独立于临时缓存，且默认对视频源目录零写入。
type JavAssetService struct {
	portraits GfriendsClient
	db        *gorm.DB
	cfg       *config.Config
	scraper   *AdultScraperService
	nfo       *NFOService
	logger    *zap.SugaredLogger
}

func NewJavAssetService(db *gorm.DB, cfg *config.Config, scraper *AdultScraperService, nfo *NFOService, logger *zap.SugaredLogger) *JavAssetService {
	return &JavAssetService{
		db:      db,
		cfg:     cfg,
		scraper: scraper,
		nfo:     nfo,
		logger:  logger,
	}
}

func (s *JavAssetService) assetRootDir() string {
	dir := strings.TrimSpace(s.cfg.App.DataDir)
	if dir == "" {
		dir = "./data"
	}
	return filepath.Join(dir, "jav-assets")
}

func (s *JavAssetService) WorkAssetDir(workID string) string {
	return filepath.Join(s.assetRootDir(), "works", filepath.Base(workID))
}

func (s *JavAssetService) ActorAssetDir(personID string) string {
	return filepath.Join(s.assetRootDir(), "actors", filepath.Base(personID))
}

// ProcessPendingAssetsForWork 同步或后台执行指定作品的待处理图片任务（下载失败不阻塞文本，且写入前核对 Revision）
func (s *JavAssetService) ProcessPendingAssetsForWork(ctx context.Context, workID string) error {
	var tasks []model.JavAssetTask
	if err := s.db.WithContext(ctx).
		Where("work_id = ? AND status IN ?", workID, []string{"queued", "failed"}).
		Order("created_at ASC").
		Find(&tasks).Error; err != nil {
		return err
	}
	var firstErr error
	for i := range tasks {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.executeAssetTask(ctx, &tasks[i]); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// RetryFailedAssets 重试某库或某作品的失败图片任务（无需重刮文本）
func (s *JavAssetService) RetryFailedAssets(ctx context.Context, libraryID, workID string) (int, int, error) {
	q := s.db.WithContext(ctx).Model(&model.JavAssetTask{}).Where("status = ?", "failed")
	if libraryID != "" {
		q = q.Where("library_id = ?", libraryID)
	}
	if workID != "" {
		q = q.Where("work_id = ?", workID)
	}
	var tasks []model.JavAssetTask
	if err := q.Order("updated_at ASC").Limit(200).Find(&tasks).Error; err != nil {
		return 0, 0, err
	}
	succeeded, failed := 0, 0
	for i := range tasks {
		if err := ctx.Err(); err != nil {
			return succeeded, failed, err
		}
		if err := s.executeAssetTask(ctx, &tasks[i]); err != nil {
			failed++
		} else {
			succeeded++
		}
	}
	return succeeded, failed, nil
}

// ImportLocalSiblingAssets 从视频同目录只读导入已有本地封面/海报/背景图与 extrafanart 到 DataDir 资产目录，
// 支持 JavBoss / Kodi / Emby 命名（如 <name>-poster.jpg、<name>-fanart.jpg、poster.jpg、fanart.jpg、extrafanart/）。
// 绝不修改或写入源视频目录。
func (s *JavAssetService) ImportLocalSiblingAssets(ctx context.Context, workID string, expectedRev int, videoPath string) (bool, error) {
	if s == nil || workID == "" || videoPath == "" || IsWebDAVPath(videoPath) {
		return false, nil
	}
	dir := filepath.Dir(videoPath)
	base := strings.TrimSuffix(filepath.Base(videoPath), filepath.Ext(videoPath))
	exts := []string{".jpg", ".jpeg", ".png", ".webp"}

	findFirst := func(prefixes ...string) string {
		for _, p := range prefixes {
			for _, ext := range exts {
				cand := filepath.Join(dir, p+ext)
				if info, err := os.Stat(cand); err == nil && !info.IsDir() && info.Size() > 256 {
					return cand
				}
			}
		}
		return ""
	}

	srcPoster := findFirst(base+"-poster", "poster", "folder", base+"-thumb", "thumb")
	srcCover := findFirst(base+"-fanart", base+"-backdrop", "fanart", "backdrop", "cover", "landscape")
	if srcPoster == "" && srcCover == "" {
		return false, nil
	}

	workDir := s.WorkAssetDir(workID)
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return false, err
	}

	copyLocalImg := func(srcPath, destName string) (string, error) {
		in, err := os.Open(srcPath)
		if err != nil {
			return "", err
		}
		defer in.Close()
		ext := strings.ToLower(filepath.Ext(srcPath))
		if ext == "" {
			ext = ".jpg"
		}
		destPath := filepath.Join(workDir, destName+ext)
		tmpPath := destPath + ".tmp"
		out, err := os.Create(tmpPath)
		if err != nil {
			return "", err
		}
		_, copyErr := io.Copy(out, io.LimitReader(in, 25<<20))
		closeErr := out.Close()
		if copyErr != nil || closeErr != nil {
			_ = os.Remove(tmpPath)
			if copyErr != nil {
				return "", copyErr
			}
			return "", closeErr
		}
		if err := os.Rename(tmpPath, destPath); err != nil {
			_ = os.Remove(tmpPath)
			return "", err
		}
		return destPath, nil
	}

	var localCover, localPoster, localBackdrop string
	if srcCover != "" {
		if dst, err := copyLocalImg(srcCover, "cover"); err == nil {
			localCover = dst
			localBackdrop = dst
		}
	}
	if srcPoster != "" {
		if dst, err := copyLocalImg(srcPoster, "poster"); err == nil {
			localPoster = dst
		}
	}
	if localPoster == "" && localCover != "" {
		posterDst := filepath.Join(workDir, "poster.jpg")
		var work model.JavWork
		_ = s.db.WithContext(ctx).First(&work, "id = ?", workID).Error
		if err := cropCoverToPoster(localCover, posterDst, work.CropOffsetX); err == nil {
			localPoster = posterDst
		} else {
			localPoster = localCover
		}
	}
	if localCover == "" && localPoster != "" {
		localCover = localPoster
	}

	if localCover == "" && localPoster == "" {
		return false, nil
	}
	if err := s.applyWorkImagesChecked(ctx, workID, expectedRev, localCover, localPoster, localBackdrop); err != nil {
		return false, err
	}

	// 可选导入 extrafanart/ 本地剧照（最多 12 张）
	extraDir := filepath.Join(dir, "extrafanart")
	if entries, err := os.ReadDir(extraDir); err == nil && len(entries) > 0 {
		dstExtraDir := filepath.Join(workDir, "extrafanart")
		_ = os.MkdirAll(dstExtraDir, 0o755)
		var imported []string
		for _, entry := range entries {
			if entry.IsDir() || len(imported) >= 12 {
				continue
			}
			ext := strings.ToLower(filepath.Ext(entry.Name()))
			if ext != ".jpg" && ext != ".jpeg" && ext != ".png" && ext != ".webp" {
				continue
			}
			srcPath := filepath.Join(extraDir, entry.Name())
			dstPath := filepath.Join(dstExtraDir, fmt.Sprintf("fanart_%02d%s", len(imported)+1, ext))
			if in, err := os.Open(srcPath); err == nil {
				if out, err := os.Create(dstPath); err == nil {
					_, _ = io.Copy(out, io.LimitReader(in, 15<<20))
					_ = out.Close()
					imported = append(imported, dstPath)
				}
				_ = in.Close()
			}
		}
		if len(imported) > 0 {
			if raw, err := json.Marshal(imported); err == nil {
				_ = s.db.WithContext(ctx).Model(&model.JavWork{}).Where("id = ?", workID).Update("extra_fanart_json", string(raw)).Error
			}
		}
	}

	return true, nil
}

func (s *JavAssetService) executeAssetTask(ctx context.Context, task *model.JavAssetTask) error {
	var work model.JavWork
	if err := s.db.WithContext(ctx).First(&work, "id = ?", task.WorkID).Error; err != nil {
		_ = s.db.Model(task).Updates(map[string]any{"status": "skipped", "error_message": "作品已不存在"}).Error
		return nil
	}
	var lib model.Library
	if err := s.db.WithContext(ctx).First(&lib, "id = ?", work.LibraryID).Error; err != nil ||
		!lib.IsJavLibrary() || !lib.AllowAdultContent || !lib.AdultOnlineScrape || !s.cfg.AdultScraper.Enabled {
		return newJavError(JavErrDisabled, "", "该库未启用联网补图", nil)
	}
	// 版本校验：防止旧异步任务覆盖新版本封面
	if task.WorkRevision > 0 && work.Revision > task.WorkRevision {
		_ = s.db.Model(task).Updates(map[string]any{"status": "skipped", "error_message": "作品已更新至新版本"}).Error
		return nil
	}

	_ = s.db.Model(task).Update("status", "running").Error
	workDir := s.WorkAssetDir(work.ID)
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return s.markAssetFailed(task, JavErrWriteFailed, err)
	}

	switch task.AssetType {
	case "cover":
		localCover, err := s.downloadValidatedImage(ctx, task.SourceURL, workDir, "cover", inferRefererFromSource(work.PrimarySource))
		if err != nil {
			return s.markAssetFailed(task, JavErrAssetFailed, err)
		}
		// 生成默认竖版海报衍生图（原图与衍生图分离保存）
		posterPath := filepath.Join(workDir, "poster.jpg")
		if err := cropCoverToPoster(localCover, posterPath, work.CropOffsetX); err != nil {
			posterPath = localCover
		}
		if err := s.applyWorkImagesChecked(ctx, work.ID, task.WorkRevision, localCover, posterPath, ""); err != nil {
			return s.markAssetFailed(task, JavErrWriteFailed, err)
		}
		return s.markAssetSucceeded(task, localCover)

	case "backdrop":
		localBackdrop, err := s.downloadValidatedImage(ctx, task.SourceURL, workDir, "backdrop", inferRefererFromSource(work.PrimarySource))
		if err != nil {
			return s.markAssetFailed(task, JavErrAssetFailed, err)
		}
		if err := s.applyWorkImagesChecked(ctx, work.ID, task.WorkRevision, "", "", localBackdrop); err != nil {
			return s.markAssetFailed(task, JavErrWriteFailed, err)
		}
		return s.markAssetSucceeded(task, localBackdrop)

	case "extrafanart":
		fanartDir := filepath.Join(workDir, "extrafanart")
		_ = os.MkdirAll(fanartDir, 0o755)
		name := task.TargetKey
		if name == "" {
			name = "fanart"
		}
		localPath, err := s.downloadValidatedImage(ctx, task.SourceURL, fanartDir, name, inferRefererFromSource(work.PrimarySource))
		if err != nil {
			return s.markAssetFailed(task, JavErrAssetFailed, err)
		}
		s.appendWorkExtraFanart(ctx, work.ID, localPath)
		return s.markAssetSucceeded(task, localPath)

	case "actor_photo":
		if task.PersonID == "" {
			_ = s.db.Model(task).Update("status", "skipped").Error
			return nil
		}
		var person model.Person
		if err := s.db.WithContext(ctx).Select("id", "name").Where("id = ?", task.PersonID).Take(&person).Error; err != nil {
			return s.markAssetFailed(task, JavErrWriteFailed, err)
		}
		actorDir := s.ActorAssetDir(task.PersonID)
		_ = os.MkdirAll(actorDir, 0o755)
		localPath, err := s.downloadValidatedImage(ctx, task.SourceURL, actorDir, "profile", inferRefererFromSource(work.PrimarySource))
		if err != nil {
			return s.markAssetFailed(task, JavErrAssetFailed, err)
		}
		// Keep the actor-specific portrait separate from an unrelated TMDb
		// profile. An explicit Gfriends selection or crop keeps precedence.
		profile := model.JavActorProfile{PersonID: task.PersonID, Name: person.Name, AvatarPath: localPath}
		if err := s.db.WithContext(ctx).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "person_id"}},
			DoUpdates: clause.Assignments(map[string]interface{}{"avatar_path": localPath}),
			Where:     clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "profile_enriched = false"}}},
		}).Create(&profile).Error; err != nil {
			return s.markAssetFailed(task, JavErrWriteFailed, err)
		}
		return s.markAssetSucceeded(task, localPath)

	case "ffmpeg_thumb":
		var media model.Media
		if err := s.db.WithContext(ctx).First(&media, "id = ?", task.MediaID).Error; err != nil {
			return s.markAssetFailed(task, JavErrAssetFailed, err)
		}
		thumbPath := filepath.Join(workDir, "ffmpeg_thumb.jpg")
		if err := s.generateFFmpegThumbnail(ctx, media.FilePath, thumbPath); err != nil {
			return s.markAssetFailed(task, JavErrAssetFailed, err)
		}
		if err := s.applyWorkImagesChecked(ctx, work.ID, task.WorkRevision, thumbPath, thumbPath, thumbPath); err != nil {
			return s.markAssetFailed(task, JavErrWriteFailed, err)
		}
		return s.markAssetSucceeded(task, thumbPath)

	default:
		_ = s.db.Model(task).Update("status", "skipped").Error
		return nil
	}
}

func (s *JavAssetService) markAssetSucceeded(task *model.JavAssetTask, targetKey string) error {
	return s.db.Model(task).Updates(map[string]any{
		"status":        "succeeded",
		"target_key":    targetKey,
		"error_code":    "",
		"error_message": "",
	}).Error
}

func (s *JavAssetService) markAssetFailed(task *model.JavAssetTask, code string, err error) error {
	nextRetry := time.Now().Add(time.Duration(task.RetryCount+1) * 5 * time.Minute)
	_ = s.db.Model(task).Updates(map[string]any{
		"status":        "failed",
		"error_code":    code,
		"error_message": err.Error(),
		"retry_count":   task.RetryCount + 1,
		"next_retry_at": &nextRetry,
	}).Error
	return err
}

// applyWorkImagesChecked 写入前复查版本，同步更新 JavWork 与关联未锁定 Media 的 PosterPath/BackdropPath
func (s *JavAssetService) applyWorkImagesChecked(ctx context.Context, workID string, expectedRev int, coverPath, posterPath, backdropPath string, missingOnly ...bool) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var work model.JavWork
		if err := tx.First(&work, "id = ?", workID).Error; err != nil {
			return err
		}
		if len(missingOnly) > 0 && missingOnly[0] &&
			(work.Revision != expectedRev || work.CoverPath != "" || work.PosterPath != "" || work.BackdropPath != "" || browserBatchWorkHasMediaArt(tx, workID)) {
			return ErrJavRevisionConflict
		}
		if expectedRev > 0 && work.Revision > expectedRev {
			return nil // 已有更新版本，静默放弃旧任务写入
		}
		updates := map[string]any{}
		if coverPath != "" {
			updates["cover_path"] = coverPath
			work.CoverPath = coverPath
		}
		if posterPath != "" {
			updates["poster_path"] = posterPath
			work.PosterPath = posterPath
		}
		if backdropPath != "" {
			updates["backdrop_path"] = backdropPath
			work.BackdropPath = backdropPath
		} else if coverPath != "" && work.BackdropPath == "" {
			updates["backdrop_path"] = coverPath
			work.BackdropPath = coverPath
		}
		if len(updates) > 0 {
			if err := tx.Model(&work).Updates(updates).Error; err != nil {
				return err
			}
		}

		displayPoster := work.PosterPath
		if work.CoverMode == "cover" && work.CoverPath != "" {
			displayPoster = work.CoverPath
		}
		if displayPoster == "" {
			displayPoster = work.CoverPath
		}

		var links []model.JavWorkFile
		if err := tx.Where("work_id = ?", workID).Find(&links).Error; err != nil {
			return err
		}
		for _, link := range links {
			var m model.Media
			if err := tx.First(&m, "id = ?", link.MediaID).Error; err != nil {
				continue
			}
			locked := ParseLockedFields(m.LockedFields)
			mediaUpdates := map[string]any{}
			if displayPoster != "" && !locked["poster"] {
				mediaUpdates["poster_path"] = displayPoster
			}
			if work.BackdropPath != "" && !locked["backdrop"] {
				mediaUpdates["backdrop_path"] = work.BackdropPath
			}
			if len(mediaUpdates) > 0 {
				if err := tx.Model(&m).Updates(mediaUpdates).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func (s *JavAssetService) appendWorkExtraFanart(ctx context.Context, workID, localPath string) {
	var work model.JavWork
	if err := s.db.WithContext(ctx).First(&work, "id = ?", workID).Error; err != nil {
		return
	}
	var list []string
	if work.ExtraFanartJSON != "" {
		_ = json.Unmarshal([]byte(work.ExtraFanartJSON), &list)
	}
	for _, existing := range list {
		if existing == localPath {
			return
		}
	}
	list = append(list, localPath)
	raw, _ := json.Marshal(list)
	_ = s.db.WithContext(ctx).Model(&work).Update("extra_fanart_json", string(raw)).Error
}

// UpdateCoverMode 允许管理员切换横封面/竖海报、手调裁剪偏移或恢复原图（离线生效，不重新联网）
func (s *JavAssetService) UpdateCoverMode(ctx context.Context, workID, coverMode string, cropOffsetX *float64) (*model.JavWork, error) {
	var work model.JavWork
	if err := s.db.WithContext(ctx).First(&work, "id = ?", workID).Error; err != nil {
		return nil, err
	}
	if coverMode == "cover" || coverMode == "poster" {
		work.CoverMode = coverMode
	}
	if cropOffsetX != nil {
		offset := *cropOffsetX
		if offset < 0 {
			offset = 0
		}
		if offset > 1 {
			offset = 1
		}
		work.CropOffsetX = offset
		if work.CoverPath != "" {
			posterPath := filepath.Join(s.WorkAssetDir(work.ID), "poster.jpg")
			if err := cropCoverToPoster(work.CoverPath, posterPath, offset); err == nil {
				work.PosterPath = posterPath
			}
		}
	}
	work.Revision++
	if err := s.db.WithContext(ctx).Save(&work).Error; err != nil {
		return nil, err
	}
	_ = s.applyWorkImagesChecked(ctx, work.ID, work.Revision, work.CoverPath, work.PosterPath, work.BackdropPath)
	return &work, nil
}

// downloadValidatedImage 校验 URL、Content-Type、字节上限与像素上限后原子落盘
func (s *JavAssetService) downloadValidatedImage(ctx context.Context, rawURL, dir, baseName, referer string) (string, error) {
	clean := cleanURL(rawURL)
	if _, err := validateExternalURL(clean); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, clean, nil)
	if err != nil {
		return "", err
	}
	if s.scraper != nil {
		s.scraper.applyBrowserHeaders(req)
	} else {
		setAdultScraperHeaders(req)
	}
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	client := &http.Client{Timeout: 20 * time.Second}
	if s.scraper != nil {
		client = s.scraper.getEffectiveHTTPClient()
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("图片下载 HTTP %d", resp.StatusCode)
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if ct != "" && !strings.HasPrefix(ct, "image/") && !strings.Contains(ct, "octet-stream") {
		return "", fmt.Errorf("非法图片 Content-Type: %s", ct)
	}

	ext := ".jpg"
	if u, err := url.Parse(clean); err == nil {
		if e := strings.ToLower(filepath.Ext(u.Path)); e == ".jpg" || e == ".jpeg" || e == ".png" || e == ".webp" {
			ext = e
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	targetPath := filepath.Join(dir, baseName+ext)
	// Different versions of a work can download the same portrait concurrently.
	f, err := os.CreateTemp(dir, ".download-*.tmp")
	if err != nil {
		return "", err
	}
	tmpPath := f.Name()
	defer os.Remove(tmpPath)
	n, err := io.Copy(f, io.LimitReader(resp.Body, maxJavImageBytes+1))
	_ = f.Close()
	if err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	if n == 0 || n > maxJavImageBytes {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("图片体积越界 (%d bytes)", n)
	}

	// 校验像素尺寸（支持 jpeg/png，webp 放过标准库解码限制但仍校验非空与魔数）
	if ext != ".webp" {
		if cf, err := os.Open(tmpPath); err == nil {
			cfg, _, decErr := image.DecodeConfig(cf)
			_ = cf.Close()
			if decErr != nil {
				_ = os.Remove(tmpPath)
				return "", fmt.Errorf("图片格式损坏: %w", decErr)
			}
			if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxJavImageDimension || cfg.Height > maxJavImageDimension {
				_ = os.Remove(tmpPath)
				return "", fmt.Errorf("图片尺寸越界: %dx%d", cfg.Width, cfg.Height)
			}
		}
	}

	if err := os.Rename(tmpPath, targetPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return targetPath, nil
}

// cropCoverToPoster 将横版封面按 offsetX (0.0=最左, 1.0=最右) 裁剪为 2:3 竖版海报，保留原图不覆盖
func cropCoverToPoster(coverPath, posterPath string, offsetX float64) error {
	if offsetX < 0 {
		offsetX = 0
	}
	if offsetX > 1 {
		offsetX = 1
	}
	f, err := os.Open(coverPath)
	if err != nil {
		return err
	}
	defer f.Close()

	img, _, err := image.Decode(f)
	if err != nil {
		return err
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return errors.New("invalid image bounds")
	}

	// 与裁切预览一致，宽于 2:3 的图片都允许水平移动。
	cropW := int(float64(h) * 2.0 / 3.0)
	var rect image.Rectangle
	if w <= cropW {
		rect = bounds
	} else {
		startX := bounds.Min.X + int(float64(w-cropW)*offsetX)
		rect = image.Rect(startX, bounds.Min.Y, startX+cropW, bounds.Max.Y)
	}

	dst := image.NewRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
	for y := 0; y < rect.Dy(); y++ {
		for x := 0; x < rect.Dx(); x++ {
			dst.Set(x, y, img.At(rect.Min.X+x, rect.Min.Y+y))
		}
	}

	out, err := os.CreateTemp(filepath.Dir(posterPath), ".crop-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := out.Name()
	defer os.Remove(tmpPath)
	if err := jpeg.Encode(out, dst, &jpeg.Options{Quality: 90}); err != nil {
		_ = out.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return os.Rename(tmpPath, posterPath)
}

// generateFFmpegThumbnail 使用 FFmpeg 按需从视频截帧作为无封面兜底（仅写入应用数据目录）
func (s *JavAssetService) generateFFmpegThumbnail(ctx context.Context, videoPath, outPath string) error {
	if videoPath == "" || IsWebDAVPath(videoPath) {
		return errors.New("不支持对远程路径执行本地截帧")
	}
	if _, err := os.Stat(videoPath); err != nil {
		return err
	}
	ffmpegBin := strings.TrimSpace(s.cfg.App.FFmpegPath)
	if ffmpegBin == "" {
		ffmpegBin = "ffmpeg"
	}
	if _, err := exec.LookPath(ffmpegBin); err != nil {
		return fmt.Errorf("未找到 ffmpeg: %w", err)
	}
	tctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	tmpPath := outPath + ".tmp.jpg"
	cmd := exec.CommandContext(tctx, ffmpegBin,
		"-y", "-ss", "00:00:01", "-i", videoPath,
		"-frames:v", "1", "-q:v", "3", tmpPath,
	)
	if output, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("ffmpeg 截帧失败: %w (%s)", err, strings.TrimSpace(string(output)))
	}
	return os.Rename(tmpPath, outPath)
}

// ==================== 显式侧车导出（预览 + 安全原子写入 + 备份） ====================

type JavExportPreviewItem struct {
	MediaID     string   `json:"media_id"`
	Title       string   `json:"title"`
	Code        string   `json:"code"`
	VideoPath   string   `json:"video_path"`
	TargetFiles []string `json:"target_files"`
	Action      string   `json:"action"` // create / skip / overwrite / conflict / read_only / unsupported
	Reason      string   `json:"reason,omitempty"`
}

type JavExportPreview struct {
	LibraryID   string                 `json:"library_id"`
	Total       int                    `json:"total"`
	CreateCount int                    `json:"create_count"`
	SkipCount   int                    `json:"skip_count"`
	Overwrite   int                    `json:"overwrite_count"`
	Conflict    int                    `json:"conflict_count"`
	ReadOnly    int                    `json:"read_only_count"`
	Items       []JavExportPreviewItem `json:"items"`
}

type JavExportRequest struct {
	LibraryID  string   `json:"library_id"`
	MediaIDs   []string `json:"media_ids"`
	IncludeNFO bool     `json:"include_nfo"`
	IncludeArt bool     `json:"include_art"`
	Overwrite  bool     `json:"overwrite"`
}

type JavExportResult struct {
	Exported int                    `json:"exported"`
	Skipped  int                    `json:"skipped"`
	Failed   int                    `json:"failed"`
	Items    []JavExportPreviewItem `json:"items"`
}

// PreviewExport 预览将向媒体目录导出的侧车文件（只读检测，零磁盘写入）
func (s *JavAssetService) PreviewExport(ctx context.Context, req JavExportRequest) (*JavExportPreview, error) {
	if !req.IncludeNFO && !req.IncludeArt {
		req.IncludeNFO = true
		req.IncludeArt = true
	}
	lib, mediaList, err := s.loadExportTargets(ctx, req)
	if err != nil {
		return nil, err
	}
	dirCodeMap := s.countDirCodes(mediaList)
	preview := &JavExportPreview{
		LibraryID: lib.ID,
		Total:     len(mediaList),
		Items:     make([]JavExportPreviewItem, 0, len(mediaList)),
	}
	roots := lib.AllPaths()
	for _, m := range mediaList {
		item := s.inspectExportMedia(m, roots, dirCodeMap, req)
		switch item.Action {
		case "create":
			preview.CreateCount++
		case "skip":
			preview.SkipCount++
		case "overwrite":
			preview.Overwrite++
		case "conflict":
			preview.Conflict++
		case "read_only":
			preview.ReadOnly++
		}
		preview.Items = append(preview.Items, item)
	}
	return preview, nil
}

// ExecuteExport 显式导出同名 .nfo / -poster.jpg / -fanart.jpg（限制库根目录、防软链接逃逸、原子替换、覆盖前保留备份）
func (s *JavAssetService) ExecuteExport(ctx context.Context, req JavExportRequest) (*JavExportResult, error) {
	if !req.IncludeNFO && !req.IncludeArt {
		req.IncludeNFO = true
		req.IncludeArt = true
	}
	lib, mediaList, err := s.loadExportTargets(ctx, req)
	if err != nil {
		return nil, err
	}
	dirCodeMap := s.countDirCodes(mediaList)
	roots := lib.AllPaths()
	res := &JavExportResult{Items: make([]JavExportPreviewItem, 0, len(mediaList))}

	for _, m := range mediaList {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		item := s.inspectExportMedia(m, roots, dirCodeMap, req)
		if item.Action == "skip" {
			res.Skipped++
			res.Items = append(res.Items, item)
			continue
		}
		if item.Action == "read_only" || item.Action == "conflict" || item.Action == "unsupported" {
			res.Failed++
			res.Items = append(res.Items, item)
			continue
		}
		if err := s.writeSidecarFilesAtomically(ctx, &m, req); err != nil {
			item.Action = "failed"
			item.Reason = err.Error()
			res.Failed++
		} else {
			item.Action = "exported"
			res.Exported++
		}
		res.Items = append(res.Items, item)
	}
	return res, nil
}

func (s *JavAssetService) loadExportTargets(ctx context.Context, req JavExportRequest) (*model.Library, []model.Media, error) {
	if req.LibraryID == "" {
		return nil, nil, errors.New("请指定要导出的 library_id")
	}
	var lib model.Library
	if err := s.db.WithContext(ctx).First(&lib, "id = ?", req.LibraryID).Error; err != nil {
		return nil, nil, fmt.Errorf("媒体库不存在: %w", err)
	}
	if !lib.IsJavLibrary() {
		return nil, nil, ErrJavInvalidTarget
	}
	q := s.db.WithContext(ctx).Model(&model.Media{}).Where("library_id = ?", lib.ID)
	if len(req.MediaIDs) > 0 {
		q = q.Where("id IN ?", req.MediaIDs)
	}
	var list []model.Media
	if err := q.Order("file_path ASC").Limit(2000).Find(&list).Error; err != nil {
		return nil, nil, err
	}
	return &lib, list, nil
}

func (s *JavAssetService) countDirCodes(list []model.Media) map[string]map[string]bool {
	m := make(map[string]map[string]bool)
	for _, item := range list {
		dir := filepath.Dir(item.FilePath)
		if m[dir] == nil {
			m[dir] = make(map[string]bool)
		}
		key := NormalizeJavCode(item.Num)
		if key == "" {
			key = item.ID
		}
		m[dir][key] = true
	}
	return m
}

func (s *JavAssetService) inspectExportMedia(m model.Media, roots []string, dirCodes map[string]map[string]bool, req JavExportRequest) JavExportPreviewItem {
	item := JavExportPreviewItem{
		MediaID:   m.ID,
		Title:     m.Title,
		Code:      m.Num,
		VideoPath: m.FilePath,
	}
	if m.FilePath == "" || IsWebDAVPath(m.FilePath) {
		item.Action = "unsupported"
		item.Reason = "远程存储路径不支持本地侧车文件写入"
		return item
	}
	if !isPathWithinRoots(m.FilePath, roots) {
		item.Action = "conflict"
		item.Reason = "路径越出媒体库根目录或为非法软链接"
		return item
	}
	dir := filepath.Dir(m.FilePath)
	base := strings.TrimSuffix(filepath.Base(m.FilePath), filepath.Ext(m.FilePath))

	var targets []string
	if req.IncludeNFO {
		targets = append(targets, filepath.Join(dir, base+".nfo"))
	}
	if req.IncludeArt {
		if m.PosterPath != "" {
			targets = append(targets, filepath.Join(dir, base+"-poster.jpg"))
		}
		if m.BackdropPath != "" {
			targets = append(targets, filepath.Join(dir, base+"-fanart.jpg"))
		}
	}
	item.TargetFiles = targets
	if len(targets) == 0 {
		item.Action = "skip"
		item.Reason = "无可导出的元数据或封面"
		return item
	}
	if !isDirectoryWritable(dir) {
		item.Action = "read_only"
		item.Reason = "目标媒体目录为只读挂载或无写权限"
		return item
	}
	// 同目录多作品检查：提示但不写通用 poster.jpg，所有文件名均使用同名 <basename> 前缀
	if len(dirCodes[dir]) > 1 {
		item.Reason = "同目录存在多个作品，将严格使用视频同名前缀避免冲突"
	}
	anyExist := false
	for _, t := range targets {
		if _, err := os.Stat(t); err == nil {
			anyExist = true
			break
		}
	}
	if anyExist {
		if req.Overwrite {
			item.Action = "overwrite"
		} else {
			item.Action = "skip"
			item.Reason = "目标侧车文件已存在（默认跳过，勾选覆盖可替换并保留备份）"
		}
		return item
	}
	item.Action = "create"
	return item
}

func (s *JavAssetService) writeSidecarFilesAtomically(ctx context.Context, m *model.Media, req JavExportRequest) error {
	dir := filepath.Dir(m.FilePath)
	base := strings.TrimSuffix(filepath.Base(m.FilePath), filepath.Ext(m.FilePath))

	meta := s.exportMetadata(ctx, m)
	if req.IncludeNFO && s.nfo != nil {
		nfoTarget := filepath.Join(dir, base+".nfo")
		if err := backupIfExists(nfoTarget, req.Overwrite); err != nil {
			return err
		}
		if _, err := s.nfo.WriteAdultNFO(m.FilePath, m, meta); err != nil {
			return err
		}
	}
	if req.IncludeArt {
		if m.PosterPath != "" {
			if err := copyFileAtomicallyWithBackup(m.PosterPath, filepath.Join(dir, base+"-poster.jpg"), req.Overwrite); err != nil {
				return err
			}
		}
		if m.BackdropPath != "" {
			if err := copyFileAtomicallyWithBackup(m.BackdropPath, filepath.Join(dir, base+"-fanart.jpg"), req.Overwrite); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *JavAssetService) exportMetadata(ctx context.Context, m *model.Media) *AdultMetadata {
	// 构建完整的 AdultMetadata（含演员与系列）
	meta := &AdultMetadata{
		Code:          m.Num,
		Title:         m.Title,
		OriginalTitle: m.OrigTitle,
		Plot:          m.Overview,
		OriginalPlot:  m.OriginalPlot,
		Studio:        m.Studio,
		Label:         m.Label,
		ReleaseDate:   m.ReleaseDate,
		Duration:      m.Runtime,
		Rating:        m.Rating,
		Trailer:       m.TrailerURL,
	}
	if m.Genres != "" {
		for _, g := range strings.Split(m.Genres, ",") {
			if g = strings.TrimSpace(g); g != "" {
				meta.Genres = append(meta.Genres, g)
			}
		}
	}
	var wf model.JavWorkFile
	if err := s.db.WithContext(ctx).Where("media_id = ?", m.ID).First(&wf).Error; err == nil && wf.WorkID != "" {
		var work model.JavWork
		if err := s.db.WithContext(ctx).First(&work, "id = ?", wf.WorkID).Error; err == nil {
			meta.Series = work.SeriesName
		}
	}
	var people []struct {
		Name string
		Role string
	}
	_ = s.db.WithContext(ctx).Table("media_people mp").
		Select("p.name, mp.role").
		Joins("JOIN people p ON p.id = mp.person_id").
		Where("mp.media_id = ?", m.ID).
		Order("mp.sort_order ASC").
		Scan(&people).Error
	for _, p := range people {
		if p.Role == "director" && meta.Director == "" {
			meta.Director = p.Name
		} else if p.Role == "actor" {
			meta.Actresses = append(meta.Actresses, p.Name)
		}
	}

	return meta
}

func isPathWithinRoots(target string, roots []string) bool {
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		realTarget = filepath.Clean(target)
	}
	for _, r := range roots {
		realRoot, err := filepath.EvalSymlinks(r)
		if err != nil {
			realRoot = filepath.Clean(r)
		}
		rel, err := filepath.Rel(realRoot, realTarget)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func isDirectoryWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".nowen-ro-check-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

func backupIfExists(path string, overwrite bool) error {
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	if !overwrite {
		return nil
	}
	bak := fmt.Sprintf("%s.bak.%d", path, time.Now().Unix())
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return os.WriteFile(bak, data, 0o644)
}

func copyFileAtomicallyWithBackup(src, dst string, overwrite bool) error {
	if src == "" {
		return nil
	}
	if _, err := os.Stat(dst); err == nil {
		if !overwrite {
			return nil
		}
		if err := backupIfExists(dst, true); err != nil {
			return err
		}
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	tmp := dst + ".nowen.tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
