package repository

import (
	"strings"
	"time"

	"github.com/nowen-video/nowen-video/internal/model"
	"gorm.io/gorm"
)

// ErrorLogFilter 多维报错日志查询条件
type ErrorLogFilter struct {
	Page        int
	Size        int
	Level       string
	Source      string
	Category    string
	Status      string
	Keyword     string
	User        string
	RequestID   string
	Fingerprint string
	MediaID     string
	StatusCode  int
	From        *time.Time
	To          *time.Time
	Sort        string // latest / occurrences / oldest
}

// ErrorLogGroup 按指纹聚合的问题视图
type ErrorLogGroup struct {
	Fingerprint      string         `json:"fingerprint"`
	EventCount       int64          `json:"event_count"`
	TotalOccurrences int64          `json:"total_occurrences"`
	AffectedUsers    int64          `json:"affected_users"`
	OpenCount        int64          `json:"open_count"`
	FirstSeenAt      time.Time      `json:"first_seen_at"`
	LastSeenAt       time.Time      `json:"last_seen_at"`
	Latest           model.ErrorLog `json:"latest"`
}

// ErrorLogTimeBucket 时间趋势桶
type ErrorLogTimeBucket struct {
	Hour  string `json:"hour"`
	Total int64  `json:"total"`
	Fatal int64  `json:"fatal"`
	Error int64  `json:"error"`
	Warn  int64  `json:"warn"`
}

// ErrorLogCategoryCount 分类聚合计数
type ErrorLogCategoryCount struct {
	Category string `json:"category"`
	Count    int64  `json:"count"`
}

// ErrorLogStats 报错日志仪表盘统计
type ErrorLogStats struct {
	Total             int64                   `json:"total"`
	TotalOccurrences  int64                   `json:"total_occurrences"`
	Last24h           int64                   `json:"last_24h"`
	TodayCount        int64                   `json:"today_count"`
	OpenIssues        int64                   `json:"open_issues"`
	OpenEvents        int64                   `json:"open_events"`
	FatalLast24h      int64                   `json:"fatal_last_24h"`
	ErrorLast24h      int64                   `json:"error_last_24h"`
	WarnLast24h       int64                   `json:"warn_last_24h"`
	ClientLast24h     int64                   `json:"client_last_24h"`
	ServerLast24h     int64                   `json:"server_last_24h"`
	LevelCounts       map[string]int64        `json:"level_counts"`
	SourceCounts      map[string]int64        `json:"source_counts"`
	StatusCounts      map[string]int64        `json:"status_counts"`
	TopCategories     []ErrorLogCategoryCount `json:"top_categories"`
	HourlyTrend       []ErrorLogTimeBucket    `json:"hourly_trend"`
	TopIssues         []ErrorLogGroup         `json:"top_issues"`
}

// ErrorLogCleanupOptions 日志清理条件
type ErrorLogCleanupOptions struct {
	OlderThanDays int
	Status        string
	ClearAll      bool
}

// ErrorLogRepo 报错日志数据仓储
type ErrorLogRepo struct {
	db *gorm.DB
}

func NewErrorLogRepo(db *gorm.DB) *ErrorLogRepo {
	return &ErrorLogRepo{db: db}
}

func (r *ErrorLogRepo) Create(entry *model.ErrorLog) error {
	return r.db.Create(entry).Error
}

func (r *ErrorLogRepo) CreateBatch(entries []*model.ErrorLog) error {
	if len(entries) == 0 {
		return nil
	}
	return r.db.Transaction(func(tx *gorm.DB) error {
		return tx.CreateInBatches(entries, 50).Error
	})
}

// IncrementRecentOccurrence 防风暴合并：更新最近一条同指纹记录的次数与最近时间
func (r *ErrorLogRepo) IncrementRecentOccurrence(fingerprint string, since time.Time, delta int, lastSeen time.Time) (bool, error) {
	if fingerprint == "" || delta <= 0 {
		return false, nil
	}
	var latest model.ErrorLog
	err := r.db.Select("id").
		Where("fingerprint = ? AND last_seen_at >= ?", fingerprint, since).
		Order("last_seen_at DESC").
		First(&latest).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return false, nil
		}
		return false, err
	}
	res := r.db.Model(&model.ErrorLog{}).
		Where("id = ?", latest.ID).
		Updates(map[string]any{
			"occurrence_count": gorm.Expr("occurrence_count + ?", delta),
			"last_seen_at":     lastSeen,
		})
	return res.RowsAffected > 0, res.Error
}

func (r *ErrorLogRepo) GetByID(id string) (*model.ErrorLog, error) {
	var entry model.ErrorLog
	if err := r.db.Where("id = ?", id).First(&entry).Error; err != nil {
		return nil, err
	}
	return &entry, nil
}

func (r *ErrorLogRepo) ListByRequestID(requestID, excludeID string, limit int) ([]model.ErrorLog, error) {
	if strings.TrimSpace(requestID) == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	q := r.db.Where("request_id = ?", requestID)
	if excludeID != "" {
		q = q.Where("id != ?", excludeID)
	}
	var logs []model.ErrorLog
	err := q.Order("created_at ASC").Limit(limit).Find(&logs).Error
	return logs, err
}

func (r *ErrorLogRepo) ListByFingerprint(fingerprint, excludeID string, limit int) ([]model.ErrorLog, error) {
	if strings.TrimSpace(fingerprint) == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 50 {
		limit = 15
	}
	q := r.db.Where("fingerprint = ?", fingerprint)
	if excludeID != "" {
		q = q.Where("id != ?", excludeID)
	}
	var logs []model.ErrorLog
	err := q.Order("last_seen_at DESC, created_at DESC").Limit(limit).Find(&logs).Error
	return logs, err
}

func (r *ErrorLogRepo) applyFilter(q *gorm.DB, filter ErrorLogFilter) *gorm.DB {
	if lvl := strings.TrimSpace(strings.ToLower(filter.Level)); lvl != "" && lvl != "all" {
		if lvl == "severe" {
			q = q.Where("level IN ?", []string{model.ErrorLevelFatal, model.ErrorLevelError})
		} else {
			q = q.Where("level = ?", lvl)
		}
	}
	if src := strings.TrimSpace(strings.ToLower(filter.Source)); src != "" && src != "all" {
		if src == "client" {
			q = q.Where("source IN ?", []string{model.ErrorSourceFrontend, model.ErrorSourcePlayer})
		} else if src == "server" {
			q = q.Where("source IN ?", []string{model.ErrorSourceBackend, model.ErrorSourceHTTP, model.ErrorSourceDatabase, model.ErrorSourcePanic})
		} else {
			q = q.Where("source = ?", src)
		}
	}
	if cat := strings.TrimSpace(strings.ToLower(filter.Category)); cat != "" && cat != "all" {
		q = q.Where("category = ?", cat)
	}
	if status := strings.TrimSpace(strings.ToLower(filter.Status)); status != "" && status != "all" {
		q = q.Where("status = ?", status)
	}
	if reqID := strings.TrimSpace(filter.RequestID); reqID != "" {
		q = q.Where("request_id = ?", reqID)
	}
	if fp := strings.TrimSpace(filter.Fingerprint); fp != "" {
		q = q.Where("fingerprint = ?", fp)
	}
	if mediaID := strings.TrimSpace(filter.MediaID); mediaID != "" {
		q = q.Where("media_id = ?", mediaID)
	}
	if filter.StatusCode > 0 {
		q = q.Where("status_code = ?", filter.StatusCode)
	}
	if user := strings.TrimSpace(filter.User); user != "" {
		like := "%" + user + "%"
		q = q.Where("username LIKE ? OR user_id = ? OR client_ip LIKE ?", like, user, like)
	}
	if filter.From != nil {
		q = q.Where("last_seen_at >= ?", *filter.From)
	}
	if filter.To != nil {
		q = q.Where("last_seen_at <= ?", *filter.To)
	}
	if kw := strings.TrimSpace(filter.Keyword); kw != "" {
		like := "%" + kw + "%"
		q = q.Where(
			"title LIKE ? OR message LIKE ? OR path LIKE ? OR page_url LIKE ? OR error_code LIKE ? OR request_id LIKE ? OR fingerprint LIKE ? OR username LIKE ? OR media_title LIKE ? OR caller LIKE ? OR stack_trace LIKE ? OR response_body LIKE ?",
			like, like, like, like, like, like, like, like, like, like, like, like,
		)
	}
	return q
}

func (r *ErrorLogRepo) List(filter ErrorLogFilter) ([]model.ErrorLog, int64, error) {
	page := filter.Page
	if page < 1 {
		page = 1
	}
	size := filter.Size
	if size < 1 || size > 500 {
		size = 30
	}

	q := r.applyFilter(r.db.Model(&model.ErrorLog{}), filter)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	orderClause := "last_seen_at DESC, created_at DESC"
	switch strings.ToLower(strings.TrimSpace(filter.Sort)) {
	case "occurrences":
		orderClause = "occurrence_count DESC, last_seen_at DESC"
	case "oldest":
		orderClause = "created_at ASC"
	}

	var logs []model.ErrorLog
	err := q.Order(orderClause).
		Offset((page - 1) * size).
		Limit(size).
		Find(&logs).Error
	return logs, total, err
}

func (r *ErrorLogRepo) ListGroups(filter ErrorLogFilter) ([]ErrorLogGroup, int64, error) {
	page := filter.Page
	if page < 1 {
		page = 1
	}
	size := filter.Size
	if size < 1 || size > 200 {
		size = 30
	}

	baseQ := r.applyFilter(r.db.Model(&model.ErrorLog{}), filter)

	var total int64
	if err := baseQ.Session(&gorm.Session{}).
		Distinct("fingerprint").
		Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []ErrorLogGroup{}, 0, nil
	}

	type groupAggRow struct {
		Fingerprint      string
		EventCount       int64
		TotalOccurrences int64
		AffectedUsers    int64
		OpenCount        int64
		FirstSeenAt      string
		LastSeenAt       string
	}

	orderClause := "MAX(last_seen_at) DESC"
	if strings.ToLower(strings.TrimSpace(filter.Sort)) == "occurrences" {
		orderClause = "SUM(occurrence_count) DESC, MAX(last_seen_at) DESC"
	}

	var rows []groupAggRow
	err := baseQ.Session(&gorm.Session{}).
		Select(`fingerprint,
			COUNT(*) AS event_count,
			COALESCE(SUM(occurrence_count), COUNT(*)) AS total_occurrences,
			COUNT(DISTINCT CASE WHEN username != '' THEN username WHEN client_ip != '' THEN client_ip END) AS affected_users,
			SUM(CASE WHEN status = 'open' THEN 1 ELSE 0 END) AS open_count,
			MIN(first_seen_at) AS first_seen_at,
			MAX(last_seen_at) AS last_seen_at`).
		Group("fingerprint").
		Order(orderClause).
		Offset((page - 1) * size).
		Limit(size).
		Scan(&rows).Error
	if err != nil {
		return nil, 0, err
	}

	groups := make([]ErrorLogGroup, 0, len(rows))
	for _, row := range rows {
		var latest model.ErrorLog
		latestQ := r.applyFilter(r.db.Model(&model.ErrorLog{}), filter).
			Where("fingerprint = ?", row.Fingerprint).
			Order("last_seen_at DESC, created_at DESC")
		if err := latestQ.First(&latest).Error; err != nil {
			continue
		}
		firstSeen := parseSQLiteTime(row.FirstSeenAt, latest.FirstSeenAt)
		lastSeen := parseSQLiteTime(row.LastSeenAt, latest.LastSeenAt)
		groups = append(groups, ErrorLogGroup{
			Fingerprint:      row.Fingerprint,
			EventCount:       row.EventCount,
			TotalOccurrences: row.TotalOccurrences,
			AffectedUsers:    row.AffectedUsers,
			OpenCount:        row.OpenCount,
			FirstSeenAt:      firstSeen,
			LastSeenAt:       lastSeen,
			Latest:           latest,
		})
	}
	return groups, total, nil
}

func (r *ErrorLogRepo) Stats(hours int) (*ErrorLogStats, error) {
	if hours <= 0 || hours > 24*30 {
		hours = 24
	}
	now := time.Now()
	sinceWindow := now.Add(-time.Duration(hours) * time.Hour)
	startOfToday := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())

	stats := &ErrorLogStats{
		LevelCounts:   map[string]int64{"fatal": 0, "error": 0, "warn": 0},
		SourceCounts:  map[string]int64{},
		StatusCounts:  map[string]int64{"open": 0, "acknowledged": 0, "resolved": 0, "ignored": 0},
		TopCategories: []ErrorLogCategoryCount{},
		HourlyTrend:   []ErrorLogTimeBucket{},
		TopIssues:     []ErrorLogGroup{},
	}

	if err := r.db.Model(&model.ErrorLog{}).Count(&stats.Total).Error; err != nil {
		return nil, err
	}
	var sumOcc struct{ Sum int64 }
	_ = r.db.Model(&model.ErrorLog{}).Select("COALESCE(SUM(occurrence_count), 0) AS sum").Scan(&sumOcc).Error
	stats.TotalOccurrences = sumOcc.Sum

	_ = r.db.Model(&model.ErrorLog{}).Where("last_seen_at >= ?", sinceWindow).Count(&stats.Last24h).Error
	_ = r.db.Model(&model.ErrorLog{}).Where("last_seen_at >= ?", startOfToday).Count(&stats.TodayCount).Error
	_ = r.db.Model(&model.ErrorLog{}).Where("status = ?", model.ErrorStatusOpen).Count(&stats.OpenEvents).Error
	_ = r.db.Model(&model.ErrorLog{}).Where("status = ?", model.ErrorStatusOpen).Distinct("fingerprint").Count(&stats.OpenIssues).Error

	type kvCount struct {
		Key   string
		Count int64
	}

	var levelRows []kvCount
	if err := r.db.Model(&model.ErrorLog{}).
		Select("level AS key, COUNT(*) AS count").
		Group("level").
		Scan(&levelRows).Error; err == nil {
		for _, row := range levelRows {
			if row.Key != "" {
				stats.LevelCounts[row.Key] = row.Count
			}
		}
	}

	var level24Rows []kvCount
	if err := r.db.Model(&model.ErrorLog{}).
		Where("last_seen_at >= ?", sinceWindow).
		Select("level AS key, COUNT(*) AS count").
		Group("level").
		Scan(&level24Rows).Error; err == nil {
		for _, row := range level24Rows {
			switch row.Key {
			case model.ErrorLevelFatal:
				stats.FatalLast24h = row.Count
			case model.ErrorLevelError:
				stats.ErrorLast24h = row.Count
			case model.ErrorLevelWarn:
				stats.WarnLast24h = row.Count
			}
		}
	}

	var sourceRows []kvCount
	if err := r.db.Model(&model.ErrorLog{}).
		Select("source AS key, COUNT(*) AS count").
		Group("source").
		Scan(&sourceRows).Error; err == nil {
		for _, row := range sourceRows {
			if row.Key != "" {
				stats.SourceCounts[row.Key] = row.Count
			}
		}
	}

	var source24Rows []kvCount
	if err := r.db.Model(&model.ErrorLog{}).
		Where("last_seen_at >= ?", sinceWindow).
		Select("source AS key, COUNT(*) AS count").
		Group("source").
		Scan(&source24Rows).Error; err == nil {
		for _, row := range source24Rows {
			if row.Key == model.ErrorSourceFrontend || row.Key == model.ErrorSourcePlayer {
				stats.ClientLast24h += row.Count
			} else {
				stats.ServerLast24h += row.Count
			}
		}
	}

	var statusRows []kvCount
	if err := r.db.Model(&model.ErrorLog{}).
		Select("status AS key, COUNT(*) AS count").
		Group("status").
		Scan(&statusRows).Error; err == nil {
		for _, row := range statusRows {
			if row.Key != "" {
				stats.StatusCounts[row.Key] = row.Count
			}
		}
	}

	var catRows []ErrorLogCategoryCount
	if err := r.db.Model(&model.ErrorLog{}).
		Select("category, COUNT(*) AS count").
		Where("category != ''").
		Group("category").
		Order("count DESC").
		Limit(10).
		Scan(&catRows).Error; err == nil {
		stats.TopCategories = catRows
	}

	// 近 24 小时按小时统计趋势
	bucketHours := hours
	if bucketHours > 24 {
		bucketHours = 24
	}
	startBucket := now.Truncate(time.Hour).Add(-time.Duration(bucketHours-1) * time.Hour)
	bucketMap := make(map[string]*ErrorLogTimeBucket, bucketHours)
	orderedKeys := make([]string, 0, bucketHours)
	for i := 0; i < bucketHours; i++ {
		t := startBucket.Add(time.Duration(i) * time.Hour)
		key := t.Format("15:00")
		fullKey := t.Format("2006-01-02 15")
		orderedKeys = append(orderedKeys, fullKey)
		bucketMap[fullKey] = &ErrorLogTimeBucket{Hour: key}
	}

	type recentRow struct {
		Level      string
		LastSeenAt time.Time
	}
	var recentRows []recentRow
	if err := r.db.Model(&model.ErrorLog{}).
		Select("level, last_seen_at").
		Where("last_seen_at >= ?", startBucket).
		Scan(&recentRows).Error; err == nil {
		for _, row := range recentRows {
			fullKey := row.LastSeenAt.In(now.Location()).Format("2006-01-02 15")
			if b, ok := bucketMap[fullKey]; ok {
				b.Total++
				switch row.Level {
				case model.ErrorLevelFatal:
					b.Fatal++
				case model.ErrorLevelError:
					b.Error++
				case model.ErrorLevelWarn:
					b.Warn++
				}
			}
		}
	}
	for _, fullKey := range orderedKeys {
		stats.HourlyTrend = append(stats.HourlyTrend, *bucketMap[fullKey])
	}

	// 近 24 小时高频未解决问题 Top 5
	topIssues, _, err := r.ListGroups(ErrorLogFilter{
		Page:   1,
		Size:   5,
		Status: model.ErrorStatusOpen,
		From:   &sinceWindow,
		Sort:   "occurrences",
	})
	if err == nil {
		stats.TopIssues = topIssues
	}

	return stats, nil
}

func (r *ErrorLogRepo) UpdateStatus(id, status, note, resolvedBy string) (*model.ErrorLog, error) {
	updates := map[string]any{
		"status": status,
		"note":   note,
	}
	if status == model.ErrorStatusResolved || status == model.ErrorStatusIgnored {
		now := time.Now()
		updates["resolved_by"] = resolvedBy
		updates["resolved_at"] = &now
	} else {
		updates["resolved_by"] = ""
		updates["resolved_at"] = nil
	}
	res := r.db.Model(&model.ErrorLog{}).Where("id = ?", id).Updates(updates)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return r.GetByID(id)
}

func (r *ErrorLogRepo) UpdateStatusByFingerprint(fingerprint, status, note, resolvedBy string) (int64, error) {
	updates := map[string]any{
		"status": status,
	}
	if note != "" {
		updates["note"] = note
	}
	if status == model.ErrorStatusResolved || status == model.ErrorStatusIgnored {
		now := time.Now()
		updates["resolved_by"] = resolvedBy
		updates["resolved_at"] = &now
	} else {
		updates["resolved_by"] = ""
		updates["resolved_at"] = nil
	}
	res := r.db.Model(&model.ErrorLog{}).Where("fingerprint = ?", fingerprint).Updates(updates)
	return res.RowsAffected, res.Error
}

func (r *ErrorLogRepo) DeleteByID(id string) error {
	return r.db.Where("id = ?", id).Delete(&model.ErrorLog{}).Error
}

func (r *ErrorLogRepo) Cleanup(opts ErrorLogCleanupOptions) (int64, error) {
	q := r.db.Model(&model.ErrorLog{})
	if opts.ClearAll {
		res := q.Where("1 = 1").Delete(&model.ErrorLog{})
		return res.RowsAffected, res.Error
	}
	applied := false
	if opts.OlderThanDays > 0 {
		threshold := time.Now().AddDate(0, 0, -opts.OlderThanDays)
		q = q.Where("last_seen_at < ?", threshold)
		applied = true
	}
	if s := strings.TrimSpace(strings.ToLower(opts.Status)); s != "" && s != "all" {
		q = q.Where("status = ?", s)
		applied = true
	}
	if !applied {
		return 0, nil
	}
	res := q.Delete(&model.ErrorLog{})
	return res.RowsAffected, res.Error
}

// TrimMaxRows 保留最新 maxRows 条记录，防止极端情况下报错日志表无限膨胀
func (r *ErrorLogRepo) TrimMaxRows(maxRows int) (int64, error) {
	if maxRows <= 0 {
		return 0, nil
	}
	var total int64
	if err := r.db.Model(&model.ErrorLog{}).Count(&total).Error; err != nil {
		return 0, err
	}
	if total <= int64(maxRows) {
		return 0, nil
	}
	var cutoff model.ErrorLog
	if err := r.db.Select("last_seen_at, id").
		Order("last_seen_at DESC, created_at DESC").
		Offset(maxRows - 1).
		Limit(1).
		First(&cutoff).Error; err != nil {
		return 0, err
	}
	res := r.db.Where("last_seen_at < ?", cutoff.LastSeenAt).Delete(&model.ErrorLog{})
	return res.RowsAffected, res.Error
}

func parseSQLiteTime(raw string, fallback time.Time) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999999+00:00",
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05-07:00",
		"2006-01-02 15:04:05",
	}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed
		}
	}
	return fallback
}
