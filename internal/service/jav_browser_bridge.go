package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nowen-video/nowen-video/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ==================== 浏览器扩展零服务端外网直传：封面 / 剧照 / 女优档案与头像 ====================

// SaveInlineImage 解码浏览器扩展直传的 base64/DataURI 图片，完成格式与尺寸校验后原子落盘（零服务端网络请求）。
func (s *JavAssetService) SaveInlineImage(rawData, dir, baseName string) (string, error) {
	trimmed := strings.TrimSpace(rawData)
	if trimmed == "" {
		return "", errors.New("图片数据为空")
	}
	declaredExt := ""
	b64Payload := trimmed
	if strings.HasPrefix(strings.ToLower(trimmed), "data:") {
		comma := strings.IndexByte(trimmed, ',')
		if comma < 0 {
			return "", errors.New("无效的 DataURI 图片格式")
		}
		header := strings.ToLower(trimmed[:comma])
		if !strings.Contains(header, ";base64") {
			return "", errors.New("仅支持 base64 编码的 DataURI 图片")
		}
		switch {
		case strings.Contains(header, "image/png"):
			declaredExt = ".png"
		case strings.Contains(header, "image/webp"):
			declaredExt = ".webp"
		case strings.Contains(header, "image/jpeg"), strings.Contains(header, "image/jpg"):
			declaredExt = ".jpg"
		}
		b64Payload = trimmed[comma+1:]
	}
	// 先做粗略长度保护，避免极端大载荷 OOM
	if len(b64Payload) > int(maxJavImageBytes*4/3)+1024 {
		return "", fmt.Errorf("图片体积超过上限 (%d MB)", maxJavImageBytes>>20)
	}
	rawBytes, err := base64.StdEncoding.DecodeString(b64Payload)
	if err != nil {
		rawBytes, err = base64.RawStdEncoding.DecodeString(b64Payload)
		if err != nil {
			return "", fmt.Errorf("图片 base64 解码失败: %w", err)
		}
	}
	if len(rawBytes) == 0 || int64(len(rawBytes)) > maxJavImageBytes {
		return "", fmt.Errorf("图片体积越界 (%d bytes)", len(rawBytes))
	}

	detected := strings.ToLower(http.DetectContentType(rawBytes))
	ext := declaredExt
	switch {
	case strings.Contains(detected, "image/png"):
		ext = ".png"
	case strings.Contains(detected, "image/webp"):
		ext = ".webp"
	case strings.Contains(detected, "image/jpeg"):
		ext = ".jpg"
	default:
		if !strings.HasPrefix(detected, "image/") {
			return "", fmt.Errorf("非法图片内容类型: %s", detected)
		}
		if ext == "" {
			ext = ".jpg"
		}
	}

	if ext != ".webp" {
		cfg, _, decErr := image.DecodeConfig(bytes.NewReader(rawBytes))
		if decErr != nil {
			return "", fmt.Errorf("图片格式损坏: %w", decErr)
		}
		if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxJavImageDimension || cfg.Height > maxJavImageDimension {
			return "", fmt.Errorf("图片尺寸越界: %dx%d", cfg.Width, cfg.Height)
		}
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	targetPath := filepath.Join(dir, baseName+ext)
	tmp, err := os.CreateTemp(dir, ".inline-*.tmp")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(rawBytes); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return "", err
	}
	return targetPath, nil
}

// BrowserInlineWorkAssetsResult 浏览器扩展直传作品素材的落盘结果。
type BrowserInlineWorkAssetsResult struct {
	CoverPath    string `json:"cover_path,omitempty"`
	PosterPath   string `json:"poster_path,omitempty"`
	SavedSamples int    `json:"saved_samples"`
	SavedActors  int    `json:"saved_actors"`
}

// ApplyBrowserInlineWorkAssets 将浏览器扩展直传的封面、剧照与女优头像直接落盘并关联至作品（零服务端外网请求）。
func (s *JavAssetService) ApplyBrowserInlineWorkAssets(
	ctx context.Context,
	workID string,
	coverData string,
	sampleData []string,
	actorPhotoData map[string]string,
	fillMissing ...bool,
) (*BrowserInlineWorkAssetsResult, error) {
	if s == nil || s.db == nil || workID == "" {
		return nil, errors.New("资产服务不可用")
	}
	var work model.JavWork
	if err := s.db.WithContext(ctx).First(&work, "id = ?", workID).Error; err != nil {
		return nil, err
	}

	res := &BrowserInlineWorkAssetsResult{}
	workDir := s.WorkAssetDir(workID)

	missingOnly := len(fillMissing) > 0 && fillMissing[0]
	if strings.TrimSpace(coverData) != "" && (!missingOnly || (work.CoverPath == "" && work.PosterPath == "" && work.BackdropPath == "" && !browserBatchWorkHasMediaArt(s.db.WithContext(ctx), workID))) {
		coverDir := workDir
		saved := false
		if missingOnly {
			if err := os.MkdirAll(workDir, 0o755); err != nil {
				return nil, err
			}
			var err error
			coverDir, err = os.MkdirTemp(workDir, "browser-batch-")
			if err != nil {
				return nil, err
			}
			defer func() {
				if !saved {
					_ = os.RemoveAll(coverDir)
				}
			}()
		}
		coverPath, err := s.SaveInlineImage(coverData, coverDir, "cover")
		if err != nil {
			return nil, fmt.Errorf("保存浏览器直传封面失败: %w", err)
		}
		posterPath := filepath.Join(coverDir, "poster.jpg")
		cropX := work.CropOffsetX
		if cropX <= 0 {
			cropX = 0.57
		}
		if err := cropCoverToPoster(coverPath, posterPath, cropX); err != nil {
			posterPath = coverPath
		}
		if err := s.applyWorkImagesChecked(ctx, workID, work.Revision, coverPath, posterPath, coverPath, missingOnly); err != nil {
			return nil, err
		}
		saved = true
		res.CoverPath = coverPath
		res.PosterPath = posterPath
	}

	if len(sampleData) > 0 {
		limit := len(sampleData)
		if limit > 12 {
			limit = 12
		}
		for i := 0; i < limit; i++ {
			if strings.TrimSpace(sampleData[i]) == "" {
				continue
			}
			localPath, err := s.SaveInlineImage(sampleData[i], workDir, fmt.Sprintf("sample_%02d", i+1))
			if err != nil {
				continue
			}
			s.appendWorkExtraFanart(ctx, workID, localPath)
			res.SavedSamples++
		}
	}

	if len(actorPhotoData) > 0 {
		for actorName, rawImg := range actorPhotoData {
			actorName = strings.TrimSpace(actorName)
			if actorName == "" || strings.TrimSpace(rawImg) == "" {
				continue
			}
			personID := s.findJavPersonIDByNames(ctx, actorName)
			if personID == "" {
				continue
			}
			if _, err := s.saveInlineActorAvatar(ctx, personID, actorName, rawImg); err == nil {
				res.SavedActors++
			}
		}
	}
	return res, nil
}

func (s *JavAssetService) saveInlineActorAvatar(ctx context.Context, personID, actorName, rawImg string) (string, error) {
	dir := s.ActorAssetDir(personID)
	localPath, err := s.SaveInlineImage(rawImg, dir, "avatar")
	if err != nil {
		return "", err
	}
	now := time.Now()
	updates := map[string]any{
		"avatar_path":      localPath,
		"cover_work_id":    "",
		"profile_enriched": true,
		"updated_at":       now,
	}
	err = s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "person_id"}},
		DoUpdates: clause.Assignments(updates),
	}).Create(&model.JavActorProfile{
		PersonID:        personID,
		Name:            actorName,
		AvatarPath:      localPath,
		CoverCropLeft:   0.57,
		ProfileEnriched: true,
	}).Error
	if err != nil {
		return "", err
	}
	return localPath, nil
}

func (s *JavAssetService) findJavPersonIDByNames(ctx context.Context, names ...string) string {
	wants := map[string]bool{}
	for _, raw := range names {
		if n := normalizeOfflineIdolKey(raw); n != "" {
			wants[n] = true
		}
	}
	if len(wants) == 0 {
		return ""
	}
	var rows []struct {
		PersonID    string
		Name        string
		OrigName    string
		ChineseName string
		RomanName   string
		AliasesJSON string
	}
	_ = s.db.WithContext(ctx).Table("people p").
		Joins("JOIN media_people mp ON mp.person_id = p.id AND mp.role = 'actor'").
		Joins("JOIN media m ON m.id = mp.media_id AND m.deleted_at IS NULL").
		Joins("JOIN libraries l ON l.id = m.library_id AND LOWER(l.content_mode) = 'jav'").
		Joins("LEFT JOIN jav_actor_profiles ap ON ap.person_id = p.id").
		Select("p.id AS person_id, p.name, p.orig_name, COALESCE(ap.chinese_name,'') AS chinese_name, COALESCE(ap.roman_name,'') AS roman_name, COALESCE(ap.aliases_json,'') AS aliases_json").
		Group("p.id").
		Scan(&rows).Error

	for _, r := range rows {
		candidates := []string{r.Name, r.OrigName, r.ChineseName, r.RomanName}
		if r.AliasesJSON != "" {
			var al []string
			if json.Unmarshal([]byte(r.AliasesJSON), &al) == nil {
				candidates = append(candidates, al...)
			}
		}
		for _, c := range candidates {
			if nk := normalizeOfflineIdolKey(c); nk != "" && wants[nk] {
				return r.PersonID
			}
		}
	}
	return ""
}

// BrowserIdolImportInput 浏览器扩展回传的女优档案与头像数据。
type BrowserIdolImportInput struct {
	PersonID     string   `json:"person_id"`
	Name         string   `json:"name"`
	JapaneseName string   `json:"japanese_name"`
	ChineseName  string   `json:"chinese_name"`
	RomanName    string   `json:"roman_name"`
	Aliases      []string `json:"aliases"`
	BirthDate    string   `json:"birth_date"`
	HeightCM     int      `json:"height_cm"`
	Bust         int      `json:"bust"`
	Waist        int      `json:"waist"`
	Hips         int      `json:"hips"`
	Cup          string   `json:"cup"`
	AvatarData   string   `json:"avatar_data"` // 浏览器端直抓的 base64 DataURI（零服务端网络要求）
	AvatarURL    string   `json:"avatar_url"`  // 兜底图片 URL
	Source       string   `json:"source"`
	Mode         string   `json:"mode"` // fill-missing (default) / replace
}

// BrowserIdolImportResult 浏览器扩展回传女优档案的写入结果。
type BrowserIdolImportResult struct {
	PersonID       string   `json:"person_id"`
	Name           string   `json:"name"`
	ChineseName    string   `json:"chinese_name"`
	RomanName      string   `json:"roman_name"`
	Aliases        []string `json:"aliases"`
	BirthDate      string   `json:"birth_date"`
	HeightCM       int      `json:"height_cm"`
	Bust           int      `json:"bust"`
	Waist          int      `json:"waist"`
	Hips           int      `json:"hips"`
	Cup            string   `json:"cup"`
	AvatarSaved    bool     `json:"avatar_saved"`
	ProfileUpdated bool     `json:"profile_updated"`
	Source         string   `json:"source"`
}

// ImportBrowserIdolProfile 将浏览器扩展在 Minnano-AV / JavDB / JavBus / AV-Wiki / 中文维基采集的女优档案与头像直接回填至数据库与本地资产目录。
func (s *JavAssetService) ImportBrowserIdolProfile(ctx context.Context, in BrowserIdolImportInput) (*BrowserIdolImportResult, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("资产服务不可用")
	}
	personID := strings.TrimSpace(in.PersonID)
	var person model.Person
	if personID != "" {
		if err := s.db.WithContext(ctx).First(&person, "id = ?", personID).Error; err != nil {
			return nil, errors.New("指定的女优不存在")
		}
	} else {
		matchNames := append([]string{in.Name, in.JapaneseName, in.ChineseName, in.RomanName}, in.Aliases...)
		personID = s.findJavPersonIDByNames(ctx, matchNames...)
		if personID == "" {
			return nil, fmt.Errorf("媒体库中未找到匹配的女优「%s」，请先扫描包含该女优作品的目录或在弹窗手动选择目标女优", firstNonEmpty(in.Name, in.JapaneseName, in.ChineseName))
		}
		if err := s.db.WithContext(ctx).First(&person, "id = ?", personID).Error; err != nil {
			return nil, errors.New("女优记录不存在")
		}
	}

	primaryName := firstNonEmpty(person.Name, in.Name, in.JapaneseName)
	scraped := &javScrapedIdolProfile{
		JapaneseName: primaryName,
		ChineseName:  sanitizeIdolUTF8(in.ChineseName),
		RomanName:    cleanCorruptedRomanName(in.RomanName),
		HeightCM:     in.HeightCM,
		Bust:         in.Bust,
		Waist:        in.Waist,
		Hips:         in.Hips,
		Cup:          NormalizeCupLetter(in.Cup),
		BirthDate:    strings.TrimSpace(in.BirthDate),
	}
	if scraped.BirthDate != "" && strings.Contains(scraped.BirthDate, "年") {
		scraped.BirthDate = parseIdolBirthDateString(scraped.BirthDate)
	}
	extraAliases := append([]string{}, in.Aliases...)
	if in.Name != "" && normalizeOfflineIdolKey(in.Name) != normalizeOfflineIdolKey(primaryName) {
		extraAliases = append(extraAliases, in.Name)
	}
	if in.JapaneseName != "" && normalizeOfflineIdolKey(in.JapaneseName) != normalizeOfflineIdolKey(primaryName) {
		extraAliases = append(extraAliases, in.JapaneseName)
	}
	scraped.Aliases = mergeAliasLists(extraAliases, nil, primaryName, scraped.ChineseName, scraped.RomanName)

	replaceMode := strings.EqualFold(strings.TrimSpace(in.Mode), "replace")
	profileUpdated := false
	if replaceMode {
		updated, err := s.replaceIdolMetaDB(ctx, personID, primaryName, scraped)
		if err != nil {
			return nil, err
		}
		profileUpdated = updated
	} else {
		updated, err := upsertIdolMetaDB(s.db.WithContext(ctx), personID, primaryName, scraped, true)
		if err != nil {
			return nil, err
		}
		profileUpdated = updated
	}

	avatarSaved := false
	if strings.TrimSpace(in.AvatarData) != "" {
		if _, err := s.saveInlineActorAvatar(ctx, personID, primaryName, in.AvatarData); err == nil {
			avatarSaved = true
		} else {
			return nil, fmt.Errorf("保存浏览器直传头像失败: %w", err)
		}
	} else if strings.TrimSpace(in.AvatarURL) != "" {
		// 仅在浏览器未直传 base64 时做一次尽最大努力的 URL 兜底，失败不影响文本档案导入
		if _, err := s.saveGfriendsPortrait(ctx, model.JavActorProfile{PersonID: personID, Name: primaryName}, []string{in.AvatarURL}, true); err == nil {
			avatarSaved = true
		}
	}

	var finalProf model.JavActorProfile
	_ = s.db.WithContext(ctx).Where("person_id = ?", personID).First(&finalProf).Error
	var finalAliases []string
	if finalProf.AliasesJSON != "" {
		_ = json.Unmarshal([]byte(finalProf.AliasesJSON), &finalAliases)
	}
	if finalAliases == nil {
		finalAliases = []string{}
	}

	return &BrowserIdolImportResult{
		PersonID:       personID,
		Name:           primaryName,
		ChineseName:    finalProf.ChineseName,
		RomanName:      finalProf.RomanName,
		Aliases:        finalAliases,
		BirthDate:      finalProf.BirthDate,
		HeightCM:       finalProf.HeightCM,
		Bust:           finalProf.Bust,
		Waist:          finalProf.Waist,
		Hips:           finalProf.Hips,
		Cup:            NormalizeCupLetter(finalProf.Cup),
		AvatarSaved:    avatarSaved,
		ProfileUpdated: profileUpdated || avatarSaved,
		Source:         firstNonEmpty(in.Source, "browser_extension"),
	}, nil
}

func (s *JavAssetService) replaceIdolMetaDB(ctx context.Context, personID, primaryName string, merged *javScrapedIdolProfile) (bool, error) {
	db := s.db.WithContext(ctx)
	var prof model.JavActorProfile
	err := db.Where("person_id = ?", personID).First(&prof).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return upsertIdolMetaDB(db, personID, primaryName, merged, true)
	}
	if err != nil {
		return false, err
	}
	updates := map[string]any{"profile_enriched": true}
	if merged.ChineseName != "" {
		updates["chinese_name"] = merged.ChineseName
	}
	if merged.RomanName != "" {
		updates["roman_name"] = merged.RomanName
	}
	if len(merged.Aliases) > 0 {
		var existing []string
		if prof.AliasesJSON != "" {
			_ = json.Unmarshal([]byte(prof.AliasesJSON), &existing)
		}
		combined := mergeAliasLists(existing, merged.Aliases, primaryName, firstNonEmpty(merged.ChineseName, prof.ChineseName), firstNonEmpty(merged.RomanName, prof.RomanName))
		if raw, e := json.Marshal(combined); e == nil {
			updates["aliases_json"] = string(raw)
		}
	}
	if merged.HeightCM > 0 {
		updates["height_cm"] = merged.HeightCM
	}
	if merged.Bust > 0 {
		updates["bust"] = merged.Bust
	}
	if merged.Waist > 0 {
		updates["waist"] = merged.Waist
	}
	if merged.Hips > 0 {
		updates["hips"] = merged.Hips
	}
	if merged.Cup != "" {
		updates["cup"] = merged.Cup
	}
	if merged.BirthDate != "" {
		updates["birth_date"] = merged.BirthDate
	}
	updates["updated_at"] = time.Now()
	if err := db.Model(&prof).Updates(updates).Error; err != nil {
		return false, err
	}
	return true, nil
}
