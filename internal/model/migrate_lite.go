package model

import "gorm.io/gorm"

// AutoMigrateLite migrates only tables used by the NAS-oriented lite profile.
// Optional modules must opt in at startup before their persistence tables are
// created. Existing full-profile tables are left untouched, so deployments can
// switch between Lite and Full without destructive migrations.
func AutoMigrateLite(db *gorm.DB, enableAI bool) error {
	models := []any{
		&User{},
		&LoginLog{},
		&AuditLog{},
		&InviteCode{},
		&Library{},
		&SystemSetting{},
		&Series{},
		&Media{},
		&Person{},
		&MediaPerson{},
		&WatchHistory{},
		&Favorite{},
		&Playlist{},
		&PlaylistItem{},
		&Bookmark{},
		&Comment{},
		&DanmakuComment{},
		&DanmakuBinding{},
		&JavDanmakuRebuild{},
		&ContentRating{},
		&UserPermission{},
		&FamilyViewingDay{},
		&FamilyViewingLease{},
		&DeviceSession{},
		&DevicePairing{},
		&EmbyAPIKey{},
		&PlaybackStats{},
		&ScrapeTask{},
		&ScrapeHistory{},
		&GenreMapping{},
		&RecommendCache{},
		// 扫描收尾会回填 NFO 系列证据并应用手动排除记录，即使未启用 AI。
		&MovieCollection{},
		&MediaSeriesEvidence{},
		&CollectionExclusion{},
		&SystemLog{},
		&ErrorLog{},
		&FileOperationLog{},

		// Local Media Analysis 是 Lite 核心能力，不依赖 AI 配置。
		// 保留历史表模型名以兼容 Full / 旧数据库，但运行语义已与 AI 解耦。
		&VideoChapter{},
		&VideoHighlight{},
		&AIAnalysisTask{},
		&CoverCandidate{},

		// AV / JAV 番号刮削与作品库（正式版核心按需能力持久化表）
		&JavWork{},
		&JavWorkFile{},
		&JavChangeLog{},
		&JavScrapeJob{},
		&JavScrapeItem{},
		&JavAssetTask{},
		&JavIdempotencyRecord{},
		&JavActorProfile{},
		&JavUserTag{},
		&JavWorkUserTag{},
		&JavWorkPreference{},
		&JavEntityPreference{},
		&JavSeriesTranslation{},
		&JavStudioAlias{},
	}

	if enableAI {
		models = append(models,
			&AICacheEntry{},
			&AIUsageRecord{},
			&AIFailoverLog{},
		)
	}

	if err := db.AutoMigrate(models...); err != nil {
		return err
	}

	// The safety net only adds columns to core tables that already exist. It
	// never creates tables belonging to disabled optional modules.
	ensureSQLiteColumns(db)
	CleanupMismatched4KGenres(db)
	return nil
}
