package model

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// 报错日志级别常量
const (
	ErrorLevelFatal = "fatal"
	ErrorLevelError = "error"
	ErrorLevelWarn  = "warn"
)

// 报错日志来源常量
const (
	ErrorSourceBackend  = "backend"
	ErrorSourceHTTP     = "http"
	ErrorSourceFrontend = "frontend"
	ErrorSourcePlayer   = "player"
	ErrorSourceDatabase = "database"
	ErrorSourcePanic    = "panic"
)

// 报错日志处理状态常量
const (
	ErrorStatusOpen         = "open"
	ErrorStatusAcknowledged = "acknowledged"
	ErrorStatusResolved     = "resolved"
	ErrorStatusIgnored      = "ignored"
)

// ErrorLog 全链路详细报错日志（用于精准定位用户与系统问题）
type ErrorLog struct {
	ID             string `json:"id" gorm:"primaryKey;type:text"`
	Fingerprint    string `json:"fingerprint" gorm:"index;type:text"`     // 同类问题聚合指纹
	Source         string `json:"source" gorm:"index;type:text"`          // backend / http / frontend / player / database / panic
	Category       string `json:"category" gorm:"index;type:text"`        // playback / transcode / scanner / scraper / jav / danmaku / subtitle / storage / auth / network / database / ai / emby / ui / api / system
	Level          string `json:"level" gorm:"index;type:text"`           // fatal / error / warn
	ErrorCode      string `json:"error_code" gorm:"index;type:text"`      // HTTP状态/业务码/MediaError码/异常类型名
	Title          string `json:"title" gorm:"type:text"`                 // 简明错误摘要
	Message        string `json:"message" gorm:"type:text"`               // 完整错误信息
	StackTrace     string `json:"stack_trace" gorm:"type:text"`           // Go / JS 完整调用栈
	ComponentStack string `json:"component_stack" gorm:"type:text"`       // React 组件树堆栈
	Caller         string `json:"caller" gorm:"type:text"`                // 源码定位 file:line(:col)
	FunctionName   string `json:"function_name" gorm:"type:text"`         // 触发函数名

	// 请求与链路追踪
	RequestID      string `json:"request_id" gorm:"index;type:text"`      // X-Request-ID（前后端串联核心）
	SessionID      string `json:"session_id" gorm:"index;type:text"`      // 前端会话ID / 设备会话ID
	Method         string `json:"method" gorm:"type:text"`                // HTTP 方法
	Path           string `json:"path" gorm:"index;type:text"`            // API 路径或前端页面路由
	Route          string `json:"route" gorm:"type:text"`                 // Gin 匹配路由模板
	Query          string `json:"query" gorm:"type:text"`                 // 脱敏后的查询参数
	StatusCode     int    `json:"status_code" gorm:"index"`               // HTTP 状态码
	LatencyMs      int64  `json:"latency_ms"`                             // 请求耗时(ms)
	RequestHeaders string `json:"request_headers" gorm:"type:text"`       // JSON：脱敏后的关键请求头
	RequestBody    string `json:"request_body" gorm:"type:text"`          // 脱敏后的请求体
	ResponseBody   string `json:"response_body" gorm:"type:text"`         // 脱敏后的响应体

	// 用户与客户端现场
	UserID         string `json:"user_id" gorm:"index;type:text"`
	Username       string `json:"username" gorm:"index;type:text"`
	UserRole       string `json:"user_role" gorm:"type:text"`
	ClientIP       string `json:"client_ip" gorm:"index;type:text"`
	UserAgent      string `json:"user_agent" gorm:"type:text"`
	ClientPlatform string `json:"client_platform" gorm:"type:text"`       // web / desktop / mobile / emby / android / server
	AppVersion     string `json:"app_version" gorm:"type:text"`           // 客户端或服务端版本
	PageURL        string `json:"page_url" gorm:"type:text"`              // 前端页面完整路径

	// 关联业务对象
	MediaID    string `json:"media_id" gorm:"index;type:text"`
	MediaTitle string `json:"media_title" gorm:"type:text"`
	LibraryID  string `json:"library_id" gorm:"index;type:text"`

	// 深度诊断上下文 (JSON)
	ContextJSON     string `json:"context_json" gorm:"type:text"`         // Zap字段/播放器状态/编解码能力/业务扩展上下文
	BreadcrumbsJSON string `json:"breadcrumbs_json" gorm:"type:text"`     // JSON数组：用户出错前最近操作轨迹
	ClientEnvJSON   string `json:"client_env_json" gorm:"type:text"`      // JSON：浏览器/OS/屏幕/网络/内存快照
	ServerEnvJSON   string `json:"server_env_json" gorm:"type:text"`      // JSON：服务端版本/Go/OS/Goroutines/内存快照

	// 聚合与排查状态
	OccurrenceCount int        `json:"occurrence_count" gorm:"default:1"`
	Status          string     `json:"status" gorm:"index;type:text;default:open"` // open / acknowledged / resolved / ignored
	Note            string     `json:"note" gorm:"type:text"`
	ResolvedBy      string     `json:"resolved_by" gorm:"type:text"`
	ResolvedAt      *time.Time `json:"resolved_at"`
	FirstSeenAt     time.Time  `json:"first_seen_at" gorm:"index"`
	LastSeenAt      time.Time  `json:"last_seen_at" gorm:"index"`
	CreatedAt       time.Time  `json:"created_at" gorm:"index"`
}

func (ErrorLog) TableName() string {
	return "error_logs"
}

func (e *ErrorLog) BeforeCreate(tx *gorm.DB) error {
	now := time.Now()
	if e.ID == "" {
		e.ID = uuid.New().String()
	}
	if e.OccurrenceCount <= 0 {
		e.OccurrenceCount = 1
	}
	if e.Status == "" {
		e.Status = ErrorStatusOpen
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = now
	}
	if e.FirstSeenAt.IsZero() {
		e.FirstSeenAt = e.CreatedAt
	}
	if e.LastSeenAt.IsZero() {
		e.LastSeenAt = e.CreatedAt
	}
	return nil
}

// IsValidErrorStatus 检查报错处理状态是否合法
func IsValidErrorStatus(s string) bool {
	switch s {
	case ErrorStatusOpen, ErrorStatusAcknowledged, ErrorStatusResolved, ErrorStatusIgnored:
		return true
	default:
		return false
	}
}
