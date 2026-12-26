package config

import (
	cryptoRand "crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	secretcrypto "github.com/nowen-video/nowen-video/internal/crypto"
	"github.com/spf13/viper"
)

// ==================== 子配置结构体 ====================

// DatabaseConfig 数据库连接参数
type DatabaseConfig struct {
	// 数据库文件路径，默认 ./data/nowen.db
	DBPath string `mapstructure:"db_path"`
	// SQLite WAL 模式，默认 true
	WALMode bool `mapstructure:"wal_mode"`
	// 繁忙超时（毫秒），默认 5000
	BusyTimeout int `mapstructure:"busy_timeout"`
	// 缓存大小（负数为KB），默认 -20000
	CacheSize int `mapstructure:"cache_size"`
	// 最大打开连接数，默认 1（SQLite 建议）
	MaxOpenConns int `mapstructure:"max_open_conns"`
	// 最大空闲连接数，默认 1
	MaxIdleConns int `mapstructure:"max_idle_conns"`
}

// SecretsConfig 敏感信息/第三方服务 API 密钥
type SecretsConfig struct {
	// JWT 签名密钥（必须修改默认值）
	JWTSecret string `mapstructure:"jwt_secret"`
	// TMDb API Key，用于元数据刮削
	TMDbAPIKey string `mapstructure:"tmdb_api_key"`
	// TMDb API 反向代理 Base URL。程序会自动拼接 /3/...，不是 HTTP forward proxy。
	TMDbAPIProxy string `mapstructure:"tmdb_api_proxy"`
	// TMDb 图片反向代理 Base URL。程序会自动拼接 /t/p/...，不是 HTTP forward proxy。
	TMDbImageProxy string `mapstructure:"tmdb_image_proxy"`
	// TMDb 网络出口代理，支持 http/https/socks5/socks5h。
	TMDbNetworkProxy string `mapstructure:"tmdb_network_proxy"`
	// 全局网络代理模式：auto（读取系统/环境变量）/ manual（使用手动配置）/ none（强制直连）
	NetworkProxyMode string `mapstructure:"network_proxy_mode"`
	// Bangumi Access Token（用于提高 API 请求速率限制，可选）
	// 获取地址: https://next.bgm.tv/demo/access-token
	// 留空也可使用（匿名请求，速率较低）
	BangumiAccessToken string `mapstructure:"bangumi_access_token"`
	// TheTVDB API Key（用于获取电视剧集的详细元数据）
	// 申请地址: https://thetvdb.com/api-information
	// 留空则跳过 TheTVDB 数据源
	TheTVDBAPIKey string `mapstructure:"thetvdb_api_key"`
	// Fanart.tv API Key（用于获取高质量图片资源：ClearLogo、背景图、光碟封面等）
	// 申请地址: https://fanart.tv/get-an-api-key/
	// 留空则跳过 Fanart.tv 图片增强
	FanartTVAPIKey string `mapstructure:"fanart_tv_api_key"`
	// 豆瓣登录 Cookie（可选，用于提升豆瓣刮削成功率和降低风控概率）
	// 从浏览器登录豆瓣后 F12 -> Network -> Request Headers 中复制完整 Cookie 字符串
	// 关键字段：bid / dbcl2 / ck。留空则以匿名方式访问豆瓣，仍可工作但成功率较低。
	// 注意：Cookie 有效期约 1 个月，失效时需重新获取。仅供个人使用，请勿分享。
	DoubanCookie string `mapstructure:"douban_cookie"`
	// 预留：其他第三方服务密钥可在此扩展
}

// AppConfig 应用运行环境配置
type AppConfig struct {
	// 服务器监听端口，默认 8080
	Port int `mapstructure:"port"`
	// 调试模式，默认 false
	Debug bool `mapstructure:"debug"`
	// 运行环境标识：development / production / testing
	Env string `mapstructure:"env"`
	// 数据目录，默认 ./data
	DataDir string `mapstructure:"data_dir"`
	// 前端静态文件目录，默认 ./web/dist
	WebDir string `mapstructure:"web_dir"`
	// FFmpeg 可执行文件路径
	FFmpegPath string `mapstructure:"ffmpeg_path"`
	// FFprobe 可执行文件路径
	FFprobePath string `mapstructure:"ffprobe_path"`
	// VAAPI 设备路径，如 /dev/dri/renderD128
	// 保留该字段作为 Linux Intel 核显的逃生门，不在 UI 暴露。
	VAAPIDevice string `mapstructure:"vaapi_device"`
	// 允许的跨域来源列表
	CORSOrigins []string `mapstructure:"cors_origins"`
}

// LoggingConfig 日志记录设置
type LoggingConfig struct {
	// 日志级别: debug / info / warn / error
	Level string `mapstructure:"level"`
	// 日志输出格式: json / console
	Format string `mapstructure:"format"`
	// 日志输出文件路径，留空则输出到 stdout
	OutputPath string `mapstructure:"output_path"`
	// 错误日志输出路径，留空则输出到 stderr
	ErrorOutputPath string `mapstructure:"error_output_path"`
	// 是否启用日志文件轮转
	EnableRotation bool `mapstructure:"enable_rotation"`
	// 单个日志文件最大大小（MB），默认 100
	MaxSizeMB int `mapstructure:"max_size_mb"`
	// 日志文件最大保留天数，默认 30
	MaxAgeDays int `mapstructure:"max_age_days"`
	// 日志文件最大保留个数，默认 10
	MaxBackups int `mapstructure:"max_backups"`
}

// CacheConfig 缓存配置参数
type CacheConfig struct {
	// 转码缓存目录，默认 ./cache
	CacheDir string `mapstructure:"cache_dir"`
	// 缓存最大占用磁盘空间（MB），0 为不限制
	MaxDiskUsageMB int `mapstructure:"max_disk_usage_mb"`
	// 缓存文件过期时间（小时），0 为不过期
	TTLHours int `mapstructure:"ttl_hours"`
	// 是否启用自动清理过期缓存
	AutoCleanup bool `mapstructure:"auto_cleanup"`
	// 自动清理间隔（分钟），默认 60
	CleanupIntervalMin int `mapstructure:"cleanup_interval_min"`
}

// ==================== 主配置结构体 ====================

// AIProviderProfile 单个 LLM 提供商的配置档案
// 用于在不同 provider 之间切换时分别记忆 api_base / api_key / model
//
// API Key 在持久化（写 yaml）时会经 internal/crypto.Encrypt 包装为 "ENC:..."。
// Load 时按需解密；旧明文在解密阶段直接透传，保证向后兼容。
type AIProviderProfile struct {
	APIBase string `mapstructure:"api_base" yaml:"api_base"`
	APIKey  string `mapstructure:"api_key" yaml:"api_key"`
	Model   string `mapstructure:"model" yaml:"model"`
	// Enabled 是否参与 AIRouter 智能切换链路；为 false 时即使在链路中也会被跳过。
	// 默认 true（允许使用），仅当用户在 UI 上显式禁用时为 false。
	Enabled bool `mapstructure:"enabled" yaml:"enabled,omitempty"`

	// ModelChain 模型级故障转移链（V8）。
	//
	// 当本 provider 调用某个模型遭遇"模型粒度的配额耗尽"（如阿里云百炼
	// AllocationQuota.FreeTierOnly / Free allocated quota exceeded / HTTP 403 quota）
	// 时，AIRouter 会按此链顺序在**同一 provider 内**切换到下一个模型继续服务，
	// 直到链尾全部用尽再退化到 provider 级 Failover.Chain。
	//
	// 数组语义：
	//   - 第 0 位通常等于 Model（不是必须，AIRouter 会自动把当前 Model 视为起点）
	//   - 列表中重复 / 空字符串会被忽略
	//   - 留空表示禁用模型级故障转移（仅 provider 级生效）
	ModelChain []string `mapstructure:"model_chain" yaml:"model_chain,omitempty"`

	// CurrentModel 当前实际生效的模型 ID（由 AIRouter 维护并落盘）。
	// 与 Model 的关系：
	//   - Model        = 用户偏好的"主模型"
	//   - CurrentModel = 此刻真正在用的模型（可能因模型级 failover 切换）
	// 留空时视为 == Model。
	CurrentModel string `mapstructure:"current_model" yaml:"current_model,omitempty"`
}

// AIFailoverConfig AI 智能切换 / 故障转移策略
//
// 当主 provider（cfg.AI.Provider）出现配额耗尽 / 持续 429 / 连续 5xx 时，
// AIRouter 会按照 Chain 顺序自动切换到下一个 enabled=true 的备用 provider；
// 主 provider 在 AutoRecoverAfterMin 分钟后会被尝试恢复（轻量探测 + 切回）。
type AIFailoverConfig struct {
	// Enabled 是否启用故障转移；关闭后任何错误都直接抛给调用方
	Enabled bool `mapstructure:"enabled" yaml:"enabled"`
	// Chain 切换链：按数组顺序尝试。例如 ["qwen", "deepseek", "zhipu"]
	// 链中 provider 必须在 cfg.AI.Profiles 中有对应档案，否则跳过。
	Chain []string `mapstructure:"chain" yaml:"chain,omitempty"`
	// AutoRecoverAfterMin 自动恢复主 provider 的窗口（分钟）。0 表示不自动恢复（需手动 Restore）
	AutoRecoverAfterMin int `mapstructure:"auto_recover_after_min" yaml:"auto_recover_after_min"`
	// ConsecutiveErrorThreshold 主 provider 连续错误多少次后判定不可用（默认 3）
	ConsecutiveErrorThreshold int `mapstructure:"consecutive_error_threshold" yaml:"consecutive_error_threshold"`
	// CurrentActive 当前实际生效的 provider id（运行时由 AIRouter 维护并落盘）。
	// 与 cfg.AI.Provider 的关系：
	//   - cfg.AI.Provider          = 用户偏好的"主 provider"
	//   - cfg.AI.Failover.CurrentActive = 此刻真正在用的 provider（可能因故障转移变化）
	CurrentActive string `mapstructure:"current_active" yaml:"current_active,omitempty"`
	// LastSwitchedAt 最近一次切换时间（Unix 秒，0 表示从未切换）
	LastSwitchedAt int64 `mapstructure:"last_switched_at" yaml:"last_switched_at,omitempty"`
}

// AIConfig AI 功能配置
type AIConfig struct {
	// 是否启用 AI 功能（总开关）
	Enabled bool `mapstructure:"enabled"`
	// 🚀 全自动托管模式（AutoPilot）：开启后由系统自动串联
	// 「扫描入库 → AI 识别 → 归类 → 命名 → 元数据刮削 → AI 兜底」全流程，
	// 无需用户干预；同时强制启用所有 AI 子功能并提升识别阈值（强制每条都过 AI）。
	// 仅写入数据库，不动磁盘任何原始文件。
	AutoPilot bool `mapstructure:"auto_pilot"`
	// 是否禁止使用本地 AI（如 ollama），强制走云端 LLM 服务商
	// 默认 true：满足「禁用本地 AI 处理，全部调用服务商提供的 AI API」的产品要求
	BlockLocalAI bool `mapstructure:"block_local_ai"`
	// LLM 提供商: openai / deepseek / qwen / ollama
	Provider string `mapstructure:"provider"`
	// API 基础地址（当前激活 provider 的 api_base，与 profiles[provider].api_base 保持一致）
	APIBase string `mapstructure:"api_base"`
	// API 密钥（当前激活 provider 的 api_key，与 profiles[provider].api_key 保持一致）
	APIKey string `mapstructure:"api_key"`
	// 模型名称（当前激活 provider 的 model，与 profiles[provider].model 保持一致）
	Model string `mapstructure:"model"`
	// 各 provider 的配置档案（按 provider id 索引，如 openai/deepseek/qwen/ollama/custom）
	// 切换 provider 时从此表恢复对应配置，避免重新填 key/base/model
	Profiles map[string]AIProviderProfile `mapstructure:"profiles" yaml:"profiles,omitempty"`
	// 请求超时（秒）
	Timeout int `mapstructure:"timeout"`
	// 功能开关
	EnableSmartSearch     bool `mapstructure:"enable_smart_search"`
	EnableRecommendReason bool `mapstructure:"enable_recommend_reason"`
	EnableMetadataEnhance bool `mapstructure:"enable_metadata_enhance"`
	// 高级设置
	MonthlyBudget     int `mapstructure:"monthly_budget"`
	CacheTTLHours     int `mapstructure:"cache_ttl_hours"`
	MaxConcurrent     int `mapstructure:"max_concurrent"`
	RequestIntervalMs int `mapstructure:"request_interval_ms"`

	// ==================== Token 用量预算（V7：智能切换机制） ====================
	// MonthlyTokenBudget 月度 token 预算（prompt + completion 之和）。
	//   0 表示不限制；> 0 时，AIRouter 会在用量达到 WarningThresholdPct 时发出预警，
	//   达到 100% 时拒绝请求或触发故障转移到链路上的下一个 provider。
	MonthlyTokenBudget int64 `mapstructure:"monthly_token_budget" yaml:"monthly_token_budget,omitempty"`
	// WarningThresholdPct 用量预警阈值（百分比，0~100）。默认 80。
	WarningThresholdPct int `mapstructure:"warning_threshold_pct" yaml:"warning_threshold_pct,omitempty"`

	// Failover 智能切换 / 故障转移配置（V7）
	Failover AIFailoverConfig `mapstructure:"failover" yaml:"failover,omitempty"`

	// ==================== ASR / Whisper 云端 API 独立配置 ====================
	// Whisper API 独立地址（留空则复用 APIBase）
	WhisperAPIBase string `mapstructure:"whisper_api_base"`
	// Whisper API 独立密钥（留空则复用 APIKey）
	WhisperAPIKey string `mapstructure:"whisper_api_key"`
	// Whisper 模型名称（留空则使用默认 whisper-1）
	WhisperModel string `mapstructure:"whisper_model"`
	// Whisper API 请求超时（秒，0 则使用默认 300）
	WhisperTimeout int `mapstructure:"whisper_timeout"`

	// ==================== ASR / 本地 whisper.cpp 配置 ====================
	// 本地 whisper.cpp 可执行文件路径（留空则仅使用云端 API）
	WhisperCppPath string `mapstructure:"whisper_cpp_path"`
	// 本地 Whisper 模型文件路径（如 ggml-large-v3.bin）
	WhisperModelPath string `mapstructure:"whisper_model_path"`
	// 本地 Whisper 线程数（默认 4）
	WhisperThreads int `mapstructure:"whisper_threads"`
	// 是否优先使用本地引擎（默认 false，优先云端）
	PreferLocalWhisper bool `mapstructure:"prefer_local_whisper"`

	// ==================== 字幕预处理配置 ====================
	// 是否在媒体库扫描后自动触发字幕预处理
	AutoSubtitlePreprocess bool `mapstructure:"auto_subtitle_preprocess"`
	// 自动预处理的目标翻译语言列表（逗号分隔，如 "zh,en"，留空则不翻译）
	SubtitleTargetLangs string `mapstructure:"subtitle_target_langs"`
	// 字幕预处理最大并发数（默认 1）
	SubtitlePreprocessWorkers int `mapstructure:"subtitle_preprocess_workers"`
	// 是否优先使用已有字幕（内嵌/外挂），而非重新 AI 生成（默认 true）
	PreferExistingSubtitle bool `mapstructure:"prefer_existing_subtitle"`

	// ==================== 图形字幕 OCR 配置 ====================
	// 是否启用图形字幕 OCR 识别（PGS/VobSub 等）
	OCREnabled bool `mapstructure:"ocr_enabled"`
	// Tesseract 可执行文件路径（留空则使用系统 PATH 中的 tesseract）
	TesseractPath string `mapstructure:"tesseract_path"`
	// Tesseract OCR 语言包（如 "chi_sim+eng"，默认 "eng"）
	TesseractLang string `mapstructure:"tesseract_lang"`
	// 图形字幕导出图片 DPI（默认 150）
	OCRDPI int `mapstructure:"ocr_dpi"`

	// ==================== 字幕清洗配置 ====================
	// 是否启用字幕内容清洗（在字幕提取/转换后、翻译前执行）
	SubCleanEnabled bool `mapstructure:"sub_clean_enabled"`
	// 去除 HTML 标签（<i>, <b>, <font> 等）
	SubCleanRemoveHTML bool `mapstructure:"sub_clean_remove_html"`
	// 去除 ASS 样式标签（{\an8}, {\pos()} 等）
	SubCleanRemoveASSStyle bool `mapstructure:"sub_clean_remove_ass_style"`
	// 统一标点符号（全角→半角，仅对非 CJK 文本生效）
	SubCleanNormalizePunct bool `mapstructure:"sub_clean_normalize_punct"`
	// 去除 SDH 标注（[音乐], (笑声), [门铃响] 等听障辅助描述）
	SubCleanRemoveSDH bool `mapstructure:"sub_clean_remove_sdh"`
	// 去除广告水印字幕（字幕组署名、网站地址等）
	SubCleanRemoveAds bool `mapstructure:"sub_clean_remove_ads"`
	// 合并过短的字幕条目（显示时长低于阈值时与相邻条目合并）
	SubCleanMergeShort bool `mapstructure:"sub_clean_merge_short"`
	// 拆分过长的字幕条目（超过最大字符数时按时间均分拆分）
	SubCleanSplitLong bool `mapstructure:"sub_clean_split_long"`
	// 处理前备份原始字幕文件（生成 .bak 文件）
	SubCleanBackup bool `mapstructure:"sub_clean_backup"`
	// 编码检测失败时的回退编码（如 "gbk"、"big5"、"shift_jis"）
	SubCleanFallbackEnc string `mapstructure:"sub_clean_fallback_enc"`
	// 全局时间轴偏移（毫秒，正数延后、负数提前）
	SubCleanTimeOffsetMs int64 `mapstructure:"sub_clean_time_offset_ms"`
	// 最小字幕显示时长（毫秒，低于此值的条目将被合并，默认 500）
	SubCleanMinDurationMs int64 `mapstructure:"sub_clean_min_duration_ms"`
	// 最大字幕显示时长（毫秒，超过此值的条目将被截断，默认 10000）
	SubCleanMaxDurationMs int64 `mapstructure:"sub_clean_max_duration_ms"`
	// 合并间隔阈值（毫秒，两条字幕间隔小于此值时可合并，默认 200）
	SubCleanMinGapMs int64 `mapstructure:"sub_clean_min_gap_ms"`
	// 每行最大字符数（用于拆分过长字幕，默认 42）
	SubCleanMaxCharsPerLine int `mapstructure:"sub_clean_max_chars_per_line"`
	// 每条字幕最大行数（默认 2）
	SubCleanMaxLinesPerCue int `mapstructure:"sub_clean_max_lines_per_cue"`
}

// MCPConfig MCP 服务配置（第一阶段：仅 stdio 传输，无远程 HTTP）。
type MCPConfig struct {
	// AllowDirectRating 是否允许 MCP 客户端直接写家长确认分级。
	// 默认 false：此时 set_family_rating / clear_family_rating 拒绝执行，
	// AI 只能通过 suggest_family_rating 给建议，由家长在管理端确认。
	// 开启方式：config.yaml 写 mcp.allow_direct_rating: true，
	// 或环境变量 NOWEN_MCP_ALLOW_DIRECT_RATING=true。
	AllowDirectRating bool `mapstructure:"allow_direct_rating"`
}

// RegistrationConfig 注册控制配置
type RegistrationConfig struct {
	// 是否允许公开注册，默认 false（仅管理员可创建用户）
	Enabled bool `mapstructure:"enabled"`
	// 邀请码（设置后注册时需提供正确的邀请码）
	InviteCode string `mapstructure:"invite_code"`
}

// EmbyConfig Emby/Jellyfin 兼容层配置（供移动端/桌面 Emby/Infuse/Jellyfin 客户端登录与播放）
type EmbyConfig struct {
	// 是否启用 Emby/Jellyfin 兼容层。Hills / Yamby / Infuse 等第三方客户端
	// 依赖该层完成登录、媒体库浏览与播放协商；默认 true。
	// 置为 false 可退回 lite profile 的历史行为（完全不挂载兼容路由）。
	EnableCompat bool `mapstructure:"enable_compat"`
	// 服务器对外显示名称（留空则使用主机名或 "nowen-video"）
	ServerName string `mapstructure:"server_name"`
	// 是否启用 UDP 7359 局域网服务器自动发现（Emby / Jellyfin 标准协议）
	// 开启后同网段的客户端会在"添加服务器"时自动发现本机
	EnableAutoDiscovery bool `mapstructure:"enable_auto_discovery"`
	// UDP 自动发现监听端口，默认 7359（Emby/Jellyfin 标准）
	AutoDiscoveryPort int `mapstructure:"auto_discovery_port"`
	// 是否在 /Users/Public 暴露用户列表（登录页展示用户头像点击登录）
	// 默认 false 以保护用户名隐私；开启更适合家庭共享场景
	PublicUserListEnabled bool `mapstructure:"public_user_list_enabled"`
	// 是否启用 WebSocket（/embywebsocket），消除客户端连接失败告警
	EnableWebSocket bool `mapstructure:"enable_websocket"`
	// 登录品牌自定义文案（Jellyfin 客户端 /Branding/Configuration 使用）
	// 登录页顶部欢迎语
	LoginDisclaimer string `mapstructure:"login_disclaimer"`
	// 自定义 CSS（Jellyfin Web 客户端 /Branding/Css）
	CustomCss string `mapstructure:"custom_css"`
	// 是否允许 query 参数登录（默认关闭，更安全）
	// 某些旧版客户端（如 EmbyCon）可能需要 query 登录
	AllowQueryLogin bool `mapstructure:"allow_query_login"`
	// 是否要求图片端点（/Items/:id/Images/*）携带认证 Token。
	// 默认 false（遵循 Emby/Jellyfin 标准协议，兼容 Infuse/VidHub/SenPlayer/Fileball/
	// Hills/Yamby/AfuseKt/Tsukimi/Kodi 等匿名拉图的第三方客户端）。
	// 置为 true 时拒绝未携带 Token 的图片请求。
	RequireImageAuth bool `mapstructure:"require_image_auth"`
}

// AdultScraperConfig 番号刮削配置（混合架构：Go 原生爬虫 + Python 微服务）
type AdultScraperConfig struct {
	// 是否启用番号刮削功能（总开关）
	Enabled bool `mapstructure:"enabled"`
	// 是否启用 JavBus 数据源（Go 原生爬虫）
	EnableJavBus bool `mapstructure:"enable_javbus"`
	// JavBus 镜像地址（留空使用默认 https://www.javbus.com）
	JavBusURL string `mapstructure:"javbus_url"`
	// 是否启用 JavDB 数据源（Go 原生爬虫）
	EnableJavDB bool `mapstructure:"enable_javdb"`
	// JavDB 镜像地址（留空使用默认 https://javdb.com）
	JavDBURL string `mapstructure:"javdb_url"`

	// ==================== P1 扩展：更多数据源 ====================
	// 是否启用 Freejavbt 数据源（Go 原生爬虫，中文元数据优秀）
	EnableFreejavbt bool `mapstructure:"enable_freejavbt"`
	// Freejavbt 镜像地址（留空使用默认 https://freejavbt.com）
	FreejavbtURL string `mapstructure:"freejavbt_url"`
	// 是否启用 JAV321 数据源（Go 原生爬虫，中文简介丰富）
	EnableJav321 bool `mapstructure:"enable_jav321"`
	// JAV321 镜像地址（留空使用默认 https://www.jav321.com）
	Jav321URL string `mapstructure:"jav321_url"`

	// ==================== P2 扩展：更多数据源 ====================
	// 是否启用 Fanza (DMM) 官方数据源（数据最权威，封面最清晰）
	EnableFanza bool `mapstructure:"enable_fanza"`
	// Fanza 站点地址（留空使用默认 https://www.dmm.co.jp）
	FanzaURL string `mapstructure:"fanza_url"`
	// 是否启用 MGStage 数据源（MGS 系列和 200GANA 等素人番号专用）
	EnableMGStage bool `mapstructure:"enable_mgstage"`
	// MGStage 站点地址（留空使用默认 https://www.mgstage.com）
	MGStageURL string `mapstructure:"mgstage_url"`
	// 是否启用 FC2Hub 数据源（FC2-PPV 无码作品专用）
	EnableFC2Hub bool `mapstructure:"enable_fc2hub"`
	// FC2Hub 站点地址（留空使用默认 https://fc2hub.com）
	FC2HubURL string `mapstructure:"fc2hub_url"`

	// ==================== P2 扩展：聚合模式 + 封面处理 ====================
	// 聚合刮削模式：并发调用所有启用的数据源，按字段优先级合并最完整结果
	// 开启后耗时变长但数据最完整，适合精刮场景
	EnableAggregatedMode bool `mapstructure:"enable_aggregated_mode"`
	// 封面裁剪：把横版大图裁剪成 2:3 竖版 poster（Emby 媒体墙更美观）
	EnablePosterCrop bool `mapstructure:"enable_poster_crop"`
	// 聚合刮削字段优先级（key=字段名, value=数据源顺序）。为空时使用内置默认值。
	FieldPriority map[string][]string `mapstructure:"field_priority"`

	// ==================== P1 扩展：多媒体资源下载 ====================
	// 是否下载剧照（ExtraFanart，供 Emby/Jellyfin 显示多张剧照）
	DownloadExtraFanart bool `mapstructure:"download_extra_fanart"`
	// 最多下载多少张剧照（0 = 全部，默认 10）
	MaxExtraFanart int `mapstructure:"max_extra_fanart"`
	// 是否下载演员头像（写入 .actors/ 目录供 Emby 使用）
	DownloadActorPhoto bool `mapstructure:"download_actor_photo"`
	// 是否抓取 Trailer 预告片 URL（写入 NFO）
	FetchTrailer bool `mapstructure:"fetch_trailer"`

	// ==================== P1 扩展：翻译配置 ====================
	// 是否启用标题/简介翻译（日文 -> 中文）
	EnableTranslate bool `mapstructure:"enable_translate"`
	// 翻译服务提供商：google / baidu / youdao / deeplx / disabled
	TranslateProvider string `mapstructure:"translate_provider"`
	// 翻译服务接口地址（自建 deeplx 时必填，格式 http://host:port/translate）
	TranslateEndpoint string `mapstructure:"translate_endpoint"`
	// 翻译服务 API Key（百度/有道等商业服务需要）
	TranslateAPIKey string `mapstructure:"translate_api_key"`
	// 翻译服务 API Secret（百度/有道需要）
	TranslateAPISecret string `mapstructure:"translate_api_secret"`
	// 翻译目标语言（默认 zh-CN）
	TranslateTargetLang string `mapstructure:"translate_target_lang"`

	// Python 刮削微服务地址（用于 Cloudflare 等强反爬场景的 fallback）
	// 留空则不使用 Python 微服务
	// 示例: http://localhost:5000
	PythonServiceURL string `mapstructure:"python_service_url"`
	// Python 微服务 API Key（可选，用于认证）
	PythonServiceAPIKey string `mapstructure:"python_service_api_key"`
	// 是否在 Go 后端启动时自动拉起 Python 微服务子进程
	// 为 true 时，Go 进程会 fork 出一个 python app.py 子进程，并在主服务关闭时一并回收
	AutoStartPython bool `mapstructure:"auto_start_python"`
	// Python 可执行文件路径（留空自动探测 python3/python/py）
	PythonExecutable string `mapstructure:"python_executable"`
	// Python 微服务脚本目录（留空使用默认 scripts/adult-scraper）
	PythonServiceDir string `mapstructure:"python_service_dir"`
	// 请求间隔最小值（毫秒，默认 1500，防止被封 IP）
	MinRequestInterval int `mapstructure:"min_request_interval"`
	// 请求间隔最大值（毫秒，默认 3000）
	MaxRequestInterval int `mapstructure:"max_request_interval"`

	// ==================== Cookie 登录配置（参考 mdcx）====================
	// 某些站点（尤其 JavDB）非登录态内容受限，通过设置登录后的 Cookie 头
	// 可解锁：高清封面、完整演员信息、评分、预告片等
	// 格式：浏览器复制的完整 Cookie 字符串，如 "locale=zh; _jdb_session=abc..."
	//
	// 获取方法：登录网站 → F12 → Network → 任一请求 → 复制 Cookie 头
	CookieJavBus    string `mapstructure:"cookie_javbus"`
	CookieJavDB     string `mapstructure:"cookie_javdb"`
	CookieFreejavbt string `mapstructure:"cookie_freejavbt"`
	CookieJav321    string `mapstructure:"cookie_jav321"`
	CookieFanza     string `mapstructure:"cookie_fanza"`
	CookieMGStage   string `mapstructure:"cookie_mgstage"`
	CookieFC2Hub    string `mapstructure:"cookie_fc2hub"`

	// ==================== 正式版治理：只读保护、网络代理、限速与调度 ====================
	// 默认 false：禁止直接向媒体源目录写 NFO/图片，所有资产存于应用数据目录。
	// 仅在管理员显式导出或显式开启侧车写入时才允许写盘。
	WriteSidecarFiles bool `mapstructure:"write_sidecar_files"`
	// 可选 HTTP/SOCKS5 代理地址（仅用于已启用的番号数据源域名）
	ProxyURL string `mapstructure:"proxy_url"`
	// 全局最大并行任务数（NAS 默认 2）
	Concurrency int `mapstructure:"concurrency"`
	// 单次请求超时秒数（默认 15）
	RequestTimeout int `mapstructure:"request_timeout"`
	// 暂时性错误最大额外重试次数（默认 2）
	MaxRetries int `mapstructure:"max_retries"`
	// 定时调度持久化配置
	SchedulerEnabled    bool     `mapstructure:"scheduler_enabled"`
	SchedulerHour       int      `mapstructure:"scheduler_hour"`
	SchedulerMinute     int      `mapstructure:"scheduler_minute"`
	SchedulerLibraryIDs []string `mapstructure:"scheduler_library_ids"`
}

// StorageConfig 存储配置（支持本地、WebDAV、网盘等多种存储后端）
type StorageConfig struct {
	// ==================== WebDAV 存储配置 ====================
	WebDAV WebDAVConfig `mapstructure:"webdav"`

	// ==================== V2.3: Alist 聚合网盘配置 ====================
	// 通过 Alist HTTP API 对接阿里云盘 / 115 / 夸克 / 百度网盘 / OneDrive 等 20+ 网盘
	Alist AlistConfig `mapstructure:"alist"`

	// ==================== V2.3: S3 兼容对象存储配置 ====================
	// 对接 AWS S3 / MinIO / Cloudflare R2 / 阿里云 OSS / 腾讯云 COS 等
	S3 S3Config `mapstructure:"s3"`

	// ==================== 预留：未来扩展 ====================
	// OneDrive    OneDriveConfig    `mapstructure:"onedrive"`
}

// AlistConfig Alist 聚合网盘配置（V2.3）
//
// Alist 官网: https://alist.nn.ci/
// 认证模式：
//  1. Token 模式（推荐）：预先获取长期 Token，直接填入 Token 字段
//  2. 用户名密码模式：首次请求时调用 /api/auth/login 换取 Token
type AlistConfig struct {
	// 是否启用 Alist 存储
	Enabled bool `mapstructure:"enabled"`
	// Alist 服务器地址（如 https://alist.example.com）
	ServerURL string `mapstructure:"server_url"`
	// 用户名（Token 模式可不填）
	Username string `mapstructure:"username"`
	// 密码（Token 模式可不填）
	Password string `mapstructure:"password"`
	// 长期 Token（优先于用户名密码）
	Token string `mapstructure:"token"`
	// 基础路径（Alist 内的根目录，如 /aliyun/movies）
	BasePath string `mapstructure:"base_path"`
	// 连接超时（秒，默认 30）
	Timeout int `mapstructure:"timeout"`
	// 是否启用元数据缓存
	EnableCache bool `mapstructure:"enable_cache"`
	// 元数据缓存 TTL（小时，默认 12）
	CacheTTLHours int `mapstructure:"cache_ttl_hours"`
	// ReadAt 块缓存大小（MiB，默认 8，<=0 禁用）
	ReadBlockSizeMB int `mapstructure:"read_block_size_mb"`
	// ReadAt 块缓存最大块数（每文件，默认 4，<=0 禁用）
	ReadBlockCount int `mapstructure:"read_block_count"`
}

// S3Config S3 兼容对象存储配置（V2.3）
type S3Config struct {
	// 是否启用 S3 存储
	Enabled bool `mapstructure:"enabled"`
	// S3 Endpoint（如 https://s3.amazonaws.com、https://minio.example.com:9000）
	Endpoint string `mapstructure:"endpoint"`
	// 区域（AWS 必填，MinIO 可留空或 us-east-1）
	Region string `mapstructure:"region"`
	// Access Key
	AccessKey string `mapstructure:"access_key"`
	// Secret Key
	SecretKey string `mapstructure:"secret_key"`
	// Bucket 名称
	Bucket string `mapstructure:"bucket"`
	// 基础路径前缀（Object Key 前缀，如 media/）
	BasePath string `mapstructure:"base_path"`
	// 是否使用 Path-Style 寻址（MinIO 必开，AWS 默认 Virtual-Host-Style）
	PathStyle bool `mapstructure:"path_style"`
	// 连接超时（秒，默认 30）
	Timeout int `mapstructure:"timeout"`
	// 是否启用元数据缓存
	EnableCache bool `mapstructure:"enable_cache"`
	// 元数据缓存 TTL（小时，默认 24）
	CacheTTLHours int `mapstructure:"cache_ttl_hours"`
	// ReadAt 块缓存大小（MiB，默认 8，<=0 禁用）
	ReadBlockSizeMB int `mapstructure:"read_block_size_mb"`
	// ReadAt 块缓存最大块数（每文件，默认 4，<=0 禁用）
	ReadBlockCount int `mapstructure:"read_block_count"`
}

// WebDAVConfig WebDAV 远程存储配置
type WebDAVConfig struct {
	// 是否启用 WebDAV 存储
	Enabled bool `mapstructure:"enabled"`
	// WebDAV 服务器地址（如 https://dav.example.com）
	ServerURL string `mapstructure:"server_url"`
	// 用户名
	Username string `mapstructure:"username"`
	// 密码
	Password string `mapstructure:"password"`
	// 基础路径（服务器上的根目录，如 /media）
	BasePath string `mapstructure:"base_path"`
	// 连接超时（秒，默认 30）
	Timeout int `mapstructure:"timeout"`
	// 是否启用连接池
	EnablePool bool `mapstructure:"enable_pool"`
	// 连接池大小（默认 5）
	PoolSize int `mapstructure:"pool_size"`
	// 是否启用缓存（本地缓存远程文件元数据）
	EnableCache bool `mapstructure:"enable_cache"`
	// 缓存过期时间（小时，默认 24）
	CacheTTLHours int `mapstructure:"cache_ttl_hours"`
	// 最大重试次数（默认 3）
	MaxRetries int `mapstructure:"max_retries"`
	// 重试间隔（秒，默认 2）
	RetryInterval int `mapstructure:"retry_interval"`
	// V2.1: ReadAt 块缓存大小（MiB，默认 8，<=0 禁用）
	ReadBlockSizeMB int `mapstructure:"read_block_size_mb"`
	// V2.1: ReadAt 块缓存最大块数（每文件，默认 4，<=0 禁用）
	ReadBlockCount int `mapstructure:"read_block_count"`
}

// STRMConfig .strm 远程流全局配置
type STRMConfig struct {
	// 默认 User-Agent（Media 自身无 UA 时使用），留空则使用内置值
	DefaultUserAgent string `mapstructure:"default_user_agent"`
	// 默认 Referer（留空=不发送）
	DefaultReferer string `mapstructure:"default_referer"`
	// 代理远程流时的连接超时（秒，默认 30，仅影响首包握手；读取阶段不超时）
	ConnectTimeout int `mapstructure:"connect_timeout"`
	// 对 HLS (.m3u8) 子清单做 URL 重写，让分片继续走后端代理（解决跨域/鉴权透传）
	RewriteHLS bool `mapstructure:"rewrite_hls"`
	// 扫描时是否对直链 mp4/mkv 启动远程 FFprobe 拉元数据（慢但能得到真实时长/分辨率）
	RemoteProbe bool `mapstructure:"remote_probe"`
	// 远程 FFprobe 超时秒数（默认 8）
	RemoteProbeTimeout int `mapstructure:"remote_probe_timeout"`
	// 按域名白名单追加 UA，例如：{"115.com":"Mozilla/5.0 ..."}
	DomainUserAgents map[string]string `mapstructure:"domain_user_agents"`
	// 按域名白名单追加 Referer，例如：{"115.com":"https://115.com/"}
	DomainReferers map[string]string `mapstructure:"domain_referers"`
}

// Config 应用主配置（聚合所有子模块）
type Config struct {
	mu sync.RWMutex `mapstructure:"-"`

	// 启动时实际加载的主配置文件路径（空表示未加载到任何 config.yaml）。
	// 配置保存优先原地覆写该文件；它是以只读方式挂载/非当前用户所有时，
	// 回退到数据目录。记录在结构体上而不是每次查询 viper，避免受
	// viper.WriteConfigAs 内部状态影响。
	loadedConfigFile string `mapstructure:"-"`

	// 子模块配置
	Database     DatabaseConfig     `mapstructure:"database"`
	Secrets      SecretsConfig      `mapstructure:"secrets"`
	App          AppConfig          `mapstructure:"app"`
	Logging      LoggingConfig      `mapstructure:"logging"`
	Cache        CacheConfig        `mapstructure:"cache"`
	AI           AIConfig           `mapstructure:"ai"`
	MCP          MCPConfig          `mapstructure:"mcp"`
	Registration RegistrationConfig `mapstructure:"registration"`
	Storage      StorageConfig      `mapstructure:"storage"`
	Emby         EmbyConfig         `mapstructure:"emby"`
	AdultScraper AdultScraperConfig `mapstructure:"adult_scraper"`
	STRM         STRMConfig         `mapstructure:"strm"`

	// ==================== 兼容性字段（向后兼容旧的扁平配置） ====================
	// 以下字段用于兼容旧版 config.yaml 中的扁平 key，
	// 加载后会自动合并到对应的子模块中。

	// 旧版兼容 - 数据库
	DBPath string `mapstructure:"db_path"`
	// 旧版兼容 - 密钥
	JWTSecret  string `mapstructure:"jwt_secret"`
	TMDbAPIKey string `mapstructure:"tmdb_api_key"`
	// 旧版兼容 - 应用
	Port        int      `mapstructure:"port"`
	Debug       bool     `mapstructure:"debug"`
	DataDir     string   `mapstructure:"data_dir"`
	WebDir      string   `mapstructure:"web_dir"`
	CacheDir    string   `mapstructure:"cache_dir"`
	FFmpegPath  string   `mapstructure:"ffmpeg_path"`
	FFprobePath string   `mapstructure:"ffprobe_path"`
	VAAPIDevice string   `mapstructure:"vaapi_device"`
	CORSOrigins []string `mapstructure:"cors_origins"`
}

// ==================== 加载逻辑 ====================

// Load 加载配置，支持以下方式（优先级从低到高）：
//  1. 内置默认值
//  2. 主配置文件 config.yaml（兼容旧版扁平格式）
//  3. 数据目录中的主配置副本（覆盖只读部署模板）
//  4. 部署分片配置（database.yaml, secrets.yaml 等）
//  5. 数据目录中的分片配置（通过管理界面保存）
//  6. 环境变量（NOWEN_ 前缀）
func Load() (*Config, error) {
	// 设置默认值
	setDefaults()

	// 配置文件搜索路径。
	//
	// 数据目录可能由 NOWEN_APP_DATA_DIR 指定（正式镜像为 /data），而"配置保存"在
	// 无法原地覆写时会兜底写到 <DataDir>/config.yaml。该路径必须纳入搜索，
	// 否则保存成功的配置在下次启动不会被加载（表现为"改了设置，重启后又变回去"）。
	dataDirForSearch := strings.TrimSpace(os.Getenv("NOWEN_APP_DATA_DIR"))
	if dataDirForSearch == "" {
		dataDirForSearch = "./data"
	}
	viper.SetConfigName("config")
	viper.SetConfigType("yaml")
	viper.AddConfigPath(".")
	viper.AddConfigPath("./data")
	viper.AddConfigPath(dataDirForSearch)
	viper.AddConfigPath("/etc/nowen-video")

	// 环境变量
	viper.SetEnvPrefix("NOWEN")
	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	viper.AutomaticEnv()

	// 1. 读取主配置文件（不存在也不报错）
	if err := viper.ReadInConfig(); err != nil {
		if _, missing := err.(viper.ConfigFileNotFoundError); !missing {
			return nil, fmt.Errorf("读取主配置失败: %w", err)
		}
	}
	// 记录实际命中的主配置文件路径，供后续保存时优先原地覆写。
	loadedConfigFile := viper.ConfigFileUsed()
	dataDir := configDataDir(viper.GetString("app.data_dir"))
	// app.yaml 也可以配置 data_dir，先解析旧分片以定位持久化目录。
	if err := mergeConfigDir(dataDir); err != nil {
		return nil, fmt.Errorf("加载分片配置文件失败: %w", err)
	}
	dataDir = configDataDir(viper.GetString("app.data_dir"))
	// 数据目录中的持久化副本覆盖只读的部署模板，但分片和环境变量仍有更高优先级。
	persistedFile := filepath.Join(dataDir, "config.yaml")
	if !sameConfigPath(persistedFile, loadedConfigFile) {
		persisted := viper.New()
		persisted.SetConfigFile(persistedFile)
		if err := persisted.ReadInConfig(); err == nil {
			if err := viper.MergeConfigMap(persisted.AllSettings()); err != nil {
				return nil, fmt.Errorf("合并持久化配置失败: %w", err)
			}
			loadedConfigFile = persistedFile
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("读取持久化配置失败: %w", err)
		}
	}

	// 2. 合并 config/ 目录下的分片配置文件
	if err := mergeConfigDir(dataDir); err != nil {
		return nil, fmt.Errorf("加载分片配置文件失败: %w", err)
	}

	// 3. 反序列化
	cfg := &Config{}
	if err := viper.Unmarshal(cfg); err != nil {
		return nil, fmt.Errorf("解析配置失败: %w", err)
	}
	cfg.loadedConfigFile = loadedConfigFile

	// 4. 向后兼容：将旧版扁平字段合并到子模块
	cfg.migrateFromFlatConfig()

	// 5. 确保目录存在
	for _, dir := range []string{cfg.App.DataDir, cfg.Cache.CacheDir} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return nil, fmt.Errorf("创建目录 %s 失败: %w", dir, err)
		}
	}

	// 6. 处理 db_path 相对路径
	if !filepath.IsAbs(cfg.Database.DBPath) {
		cfg.Database.DBPath = filepath.Join(cfg.App.DataDir, filepath.Base(cfg.Database.DBPath))
	}

	// 7. 自动生成 JWT Secret（如果仍为默认值）
	//    为避免容器/进程每次重启导致已签发 token 全部失效（用户被踢回登录页），
	//    这里将自动生成的 secret 持久化到 data 目录，后续启动优先读取该文件。
	if cfg.Secrets.JWTSecret == "nowen-video-secret-change-me" {
		cfg.Secrets.JWTSecret = loadOrCreatePersistedSecret(cfg.App.DataDir)
	}

	// 8. 解密 AI API Key（兼容老明文：未加密的字段会被 Decrypt 直接返回）
	//    解密失败仅记录警告，不阻断启动；用户可通过前端重新填写 key 来修复。
	if dec, err := secretcrypto.Decrypt(cfg.AI.APIKey); err == nil {
		cfg.AI.APIKey = dec
	}
	if cfg.AI.Profiles != nil {
		decProfiles := make(map[string]AIProviderProfile, len(cfg.AI.Profiles))
		for k, p := range cfg.AI.Profiles {
			if dec, err := secretcrypto.Decrypt(p.APIKey); err == nil {
				p.APIKey = dec
			}
			decProfiles[k] = p
		}
		cfg.AI.Profiles = decProfiles
	}

	// 9. AI Failover 默认值兜底
	if cfg.AI.WarningThresholdPct <= 0 || cfg.AI.WarningThresholdPct > 100 {
		cfg.AI.WarningThresholdPct = 80
	}
	if cfg.AI.Failover.ConsecutiveErrorThreshold <= 0 {
		cfg.AI.Failover.ConsecutiveErrorThreshold = 3
	}
	if cfg.AI.Failover.AutoRecoverAfterMin < 0 {
		cfg.AI.Failover.AutoRecoverAfterMin = 0
	}

	return cfg, nil
}

// loadOrCreatePersistedSecret 读取/生成持久化的 JWT Secret。
// 优先从 <dataDir>/.jwt_secret 读取；若不存在或内容为空，则生成 32 字节随机值并写盘。
// 写盘失败时回退到仅内存持有（打印告警但不终止进程）。
func loadOrCreatePersistedSecret(dataDir string) string {
	secretFile := filepath.Join(dataDir, ".jwt_secret")
	if b, err := os.ReadFile(secretFile); err == nil {
		s := strings.TrimSpace(string(b))
		if len(s) >= 16 {
			return s
		}
	}
	secret := generateRandomSecret(32)
	// 确保目录存在（loadConfig 已经 MkdirAll，但这里再兜底一次）
	_ = os.MkdirAll(dataDir, 0755)
	if err := os.WriteFile(secretFile, []byte(secret), 0600); err != nil {
		fmt.Fprintf(os.Stderr, "⚠️  JWT Secret 持久化失败（%v），本次使用内存随机值，下次重启将重新生成并导致所有登录态失效！\n", err)
	}
	return secret
}

// setDefaults 设置所有默认值
func setDefaults() {
	// ---- 数据库 ----
	viper.SetDefault("database.db_path", "./data/nowen.db")
	viper.SetDefault("database.wal_mode", true)
	viper.SetDefault("database.busy_timeout", 5000)
	viper.SetDefault("database.cache_size", -20000)
	viper.SetDefault("database.max_open_conns", 4)
	viper.SetDefault("database.max_idle_conns", 2)

	// ---- 密钥 ----
	viper.SetDefault("secrets.jwt_secret", "nowen-video-secret-change-me")
	viper.SetDefault("secrets.tmdb_api_key", "")
	viper.SetDefault("secrets.tmdb_api_proxy", "")
	viper.SetDefault("secrets.tmdb_image_proxy", "")
	viper.SetDefault("secrets.tmdb_network_proxy", "")
	viper.SetDefault("secrets.bangumi_access_token", "")
	viper.SetDefault("secrets.thetvdb_api_key", "")
	viper.SetDefault("secrets.fanart_tv_api_key", "")
	viper.SetDefault("secrets.douban_cookie", "")

	// ---- 应用 ----
	viper.SetDefault("app.port", 8080)
	viper.SetDefault("app.debug", false)
	viper.SetDefault("app.env", "production")
	viper.SetDefault("app.data_dir", "./data")
	viper.SetDefault("app.web_dir", "./web/dist")
	viper.SetDefault("app.ffmpeg_path", "ffmpeg")
	viper.SetDefault("app.ffprobe_path", "ffprobe")
	viper.SetDefault("app.vaapi_device", "/dev/dri/renderD128")
	viper.SetDefault("app.cors_origins", []string{})

	// ---- 日志 ----
	viper.SetDefault("logging.level", "info")
	viper.SetDefault("logging.format", "console")
	viper.SetDefault("logging.output_path", "")
	viper.SetDefault("logging.error_output_path", "")
	viper.SetDefault("logging.enable_rotation", false)
	viper.SetDefault("logging.max_size_mb", 100)
	viper.SetDefault("logging.max_age_days", 30)
	viper.SetDefault("logging.max_backups", 10)

	// ---- MCP ----
	// 默认不允许 MCP 直接写家长确认分级：AI 只能给建议，家长确认后才生效。
	viper.SetDefault("mcp.allow_direct_rating", false)

	// ---- AI ----
	viper.SetDefault("ai.enabled", false)
	// AutoPilot 默认关闭：保留老用户行为不变；新用户在 UI 一键开启即可
	viper.SetDefault("ai.auto_pilot", false)
	// 默认禁止本地 AI（ollama）：强制使用云端 LLM 服务商
	viper.SetDefault("ai.block_local_ai", true)
	viper.SetDefault("ai.provider", "deepseek")
	viper.SetDefault("ai.api_base", "https://api.deepseek.com/v1")
	viper.SetDefault("ai.api_key", "")
	viper.SetDefault("ai.model", "deepseek-chat")
	viper.SetDefault("ai.timeout", 30)
	viper.SetDefault("ai.enable_smart_search", true)
	viper.SetDefault("ai.enable_recommend_reason", true)
	viper.SetDefault("ai.enable_metadata_enhance", true)
	viper.SetDefault("ai.monthly_budget", 0)
	viper.SetDefault("ai.cache_ttl_hours", 168)
	// 默认偏保守：单并发 + 1.1s 间隔，对齐主流云端 LLM 服务（OpenAI/阿里云百炼/DeepSeek）
	// 免费档 60 QPM 上限，避免 429。用户可在前端 AI 高级设置里手动调高。
	viper.SetDefault("ai.max_concurrent", 1)
	viper.SetDefault("ai.request_interval_ms", 1100)

	// ---- 字幕预处理（ASR/OCR/清洗）默认值 ----
	viper.SetDefault("ai.subtitle_preprocess_workers", 1)
	viper.SetDefault("ai.ocr_enabled", false)
	viper.SetDefault("ai.tesseract_path", "tesseract")
	viper.SetDefault("ai.tesseract_lang", "chi_sim+eng")

	// 字幕清洗：默认行为偏保守，开启后也不会误杀
	viper.SetDefault("ai.sub_clean_enabled", false)
	viper.SetDefault("ai.sub_clean_remove_html", true)
	viper.SetDefault("ai.sub_clean_remove_ass_style", true)
	viper.SetDefault("ai.sub_clean_normalize_punct", false)
	viper.SetDefault("ai.sub_clean_remove_sdh", true)
	viper.SetDefault("ai.sub_clean_remove_ads", true)
	viper.SetDefault("ai.sub_clean_merge_short", true)
	viper.SetDefault("ai.sub_clean_split_long", true)
	viper.SetDefault("ai.sub_clean_backup", true)
	viper.SetDefault("ai.sub_clean_fallback_enc", "gbk")
	viper.SetDefault("ai.sub_clean_time_offset_ms", 0)
	viper.SetDefault("ai.sub_clean_min_duration_ms", 500)
	viper.SetDefault("ai.sub_clean_max_duration_ms", 10000)
	viper.SetDefault("ai.sub_clean_min_gap_ms", 200)
	viper.SetDefault("ai.sub_clean_max_chars_per_line", 42)
	viper.SetDefault("ai.sub_clean_max_lines_per_cue", 2)

	// ---- 缓存 ----
	viper.SetDefault("cache.cache_dir", "./cache")
	viper.SetDefault("cache.max_disk_usage_mb", 0)
	viper.SetDefault("cache.ttl_hours", 0)
	viper.SetDefault("cache.auto_cleanup", false)
	viper.SetDefault("cache.cleanup_interval_min", 60)

	// ---- 注册控制 ----
	viper.SetDefault("registration.enabled", false)
	viper.SetDefault("registration.invite_code", "")

	// ---- Emby 兼容层 ----
	viper.SetDefault("emby.enable_compat", true)
	viper.SetDefault("emby.server_name", "")
	viper.SetDefault("emby.enable_auto_discovery", true)
	viper.SetDefault("emby.auto_discovery_port", 7359)
	viper.SetDefault("emby.public_user_list_enabled", false)
	viper.SetDefault("emby.enable_websocket", true)
	viper.SetDefault("emby.login_disclaimer", "")
	viper.SetDefault("emby.custom_css", "")
	viper.SetDefault("emby.allow_query_login", false)
	viper.SetDefault("emby.require_image_auth", false)

	// ---- 存储配置 ----
	// WebDAV 存储配置
	viper.SetDefault("storage.webdav.enabled", false)
	viper.SetDefault("storage.webdav.server_url", "")
	viper.SetDefault("storage.webdav.username", "")
	viper.SetDefault("storage.webdav.password", "")
	viper.SetDefault("storage.webdav.base_path", "")
	viper.SetDefault("storage.webdav.timeout", 30)
	viper.SetDefault("storage.webdav.enable_pool", true)
	viper.SetDefault("storage.webdav.pool_size", 5)
	viper.SetDefault("storage.webdav.enable_cache", true)
	viper.SetDefault("storage.webdav.cache_ttl_hours", 24)
	viper.SetDefault("storage.webdav.max_retries", 3)
	viper.SetDefault("storage.webdav.retry_interval", 2)
	// V2.1: ReadAt 块缓存（播放器 seek 加速）
	viper.SetDefault("storage.webdav.read_block_size_mb", 8)
	viper.SetDefault("storage.webdav.read_block_count", 4)

	// V2.3: Alist 聚合网盘默认值
	viper.SetDefault("storage.alist.enabled", false)
	viper.SetDefault("storage.alist.server_url", "")
	viper.SetDefault("storage.alist.base_path", "/")
	viper.SetDefault("storage.alist.timeout", 30)
	viper.SetDefault("storage.alist.enable_cache", true)
	viper.SetDefault("storage.alist.cache_ttl_hours", 12)
	viper.SetDefault("storage.alist.read_block_size_mb", 8)
	viper.SetDefault("storage.alist.read_block_count", 4)

	// V2.3: S3 兼容对象存储默认值
	viper.SetDefault("storage.s3.enabled", false)
	viper.SetDefault("storage.s3.endpoint", "")
	viper.SetDefault("storage.s3.region", "us-east-1")
	viper.SetDefault("storage.s3.bucket", "")
	viper.SetDefault("storage.s3.base_path", "")
	viper.SetDefault("storage.s3.path_style", true)
	viper.SetDefault("storage.s3.timeout", 30)
	viper.SetDefault("storage.s3.enable_cache", true)
	viper.SetDefault("storage.s3.cache_ttl_hours", 24)
	viper.SetDefault("storage.s3.read_block_size_mb", 8)
	viper.SetDefault("storage.s3.read_block_count", 4)

	// ---- STRM 远程流 ----
	viper.SetDefault("strm.default_user_agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36")
	viper.SetDefault("strm.default_referer", "")
	viper.SetDefault("strm.connect_timeout", 30)
	viper.SetDefault("strm.rewrite_hls", true)
	viper.SetDefault("strm.remote_probe", true)
	viper.SetDefault("strm.remote_probe_timeout", 8)

	// ---- 番号刮削 ----
	viper.SetDefault("adult_scraper.enabled", false)
	viper.SetDefault("adult_scraper.enable_javbus", true)
	viper.SetDefault("adult_scraper.javbus_url", "")
	viper.SetDefault("adult_scraper.enable_javdb", true)
	viper.SetDefault("adult_scraper.javdb_url", "")
	viper.SetDefault("adult_scraper.python_service_url", "")
	viper.SetDefault("adult_scraper.python_service_api_key", "")
	viper.SetDefault("adult_scraper.auto_start_python", false)
	viper.SetDefault("adult_scraper.python_executable", "")
	viper.SetDefault("adult_scraper.python_service_dir", "scripts/adult-scraper")
	viper.SetDefault("adult_scraper.min_request_interval", 1500)
	viper.SetDefault("adult_scraper.max_request_interval", 3000)
	viper.SetDefault("adult_scraper.field_priority", map[string][]string{})
	viper.SetDefault("adult_scraper.write_sidecar_files", false)
	viper.SetDefault("adult_scraper.proxy_url", "")
	viper.SetDefault("adult_scraper.concurrency", 2)
	viper.SetDefault("adult_scraper.request_timeout", 15)
	viper.SetDefault("adult_scraper.max_retries", 2)
	viper.SetDefault("adult_scraper.enable_translate", false)
	viper.SetDefault("adult_scraper.scheduler_enabled", false)
	viper.SetDefault("adult_scraper.scheduler_hour", 3)
	viper.SetDefault("adult_scraper.scheduler_minute", 30)
	viper.SetDefault("adult_scraper.scheduler_library_ids", []string{})

	// ---- 旧版兼容默认值（当使用扁平 key 时） ----
	viper.SetDefault("port", 8080)
	viper.SetDefault("debug", false)
	viper.SetDefault("data_dir", "./data")
	viper.SetDefault("cache_dir", "./cache")
	viper.SetDefault("web_dir", "./web/dist")
	viper.SetDefault("db_path", "./data/nowen.db")
	viper.SetDefault("jwt_secret", "nowen-video-secret-change-me")
	viper.SetDefault("ffmpeg_path", "ffmpeg")
	viper.SetDefault("ffprobe_path", "ffprobe")
	viper.SetDefault("vaapi_device", "/dev/dri/renderD128")
	viper.SetDefault("tmdb_api_key", "")
}

// mergeConfigDir 合并 config/ 目录下的分片配置文件
func mergeConfigDir(dataDir string) error {
	// 搜索配置目录
	configDirs := configFragmentDirs(dataDir)

	for _, dir := range configDirs {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			continue
		}

		// 按照固定顺序加载分片文件，确保优先级可预测
		configFiles := []struct {
			name   string // 文件名（不含扩展名）
			prefix string // 在 viper 中的 key 前缀
		}{
			{name: "database", prefix: "database"},
			{name: "secrets", prefix: "secrets"},
			{name: "app", prefix: "app"},
			{name: "logging", prefix: "logging"},
			{name: "cache", prefix: "cache"},
			{name: "ai", prefix: "ai"},
			{name: "storage", prefix: "storage"},
		}

		for _, cf := range configFiles {
			filePath := filepath.Join(dir, cf.name+".yaml")
			if _, err := os.Stat(filePath); os.IsNotExist(err) {
				continue
			}

			subViper := viper.New()
			subViper.SetConfigFile(filePath)
			if err := subViper.ReadInConfig(); err != nil {
				return fmt.Errorf("读取 %s 失败: %w", filePath, err)
			}

			// 将分片配置写入主 viper 的对应前缀下
			// 注意：分片配置中的空值不应覆盖主配置文件中已存在的非空值，
			// 避免 config/secrets.yaml 中的空 tmdb_api_key 覆盖 config.yaml 中用户已保存的值
			fragment := viper.New()
			allowEmpty := subViper.GetBool("_nowen_saved")
			for _, key := range subViper.AllKeys() {
				if key == "_nowen_saved" {
					continue
				}
				fullKey := cf.prefix + "." + key
				newVal := subViper.Get(key)
				existingVal := viper.Get(fullKey)
				// 仅当分片配置的值非空，或主配置中尚无该值时，才进行覆盖
				if allowEmpty || !isEmptyValue(newVal) || existingVal == nil || isEmptyValue(existingVal) {
					fragment.Set(key, newVal)
				}
			}
			// 使用配置层合并，避免 viper.Set 的运行时覆盖层遮蔽 NOWEN_* 环境变量。
			if err := viper.MergeConfigMap(map[string]interface{}{cf.prefix: fragment.AllSettings()}); err != nil {
				return err
			}
		}
	}

	return nil
}

func configDataDir(dir string) string {
	if dir = strings.TrimSpace(dir); dir != "" {
		return dir
	}
	return "./data"
}

func sameConfigPath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	aAbs, aErr := filepath.Abs(a)
	bAbs, bErr := filepath.Abs(b)
	return aErr == nil && bErr == nil && aAbs == bAbs
}

// 保留旧分片路径；运行时写入的数据目录最后读取，覆盖只读部署模板。
func configFragmentDirs(dataDir string) []string {
	persisted := filepath.Join(configDataDir(dataDir), "config")
	dirs := make([]string, 0, 4)
	for _, dir := range []string{"./config", "./data/config", "/etc/nowen-video/config"} {
		if !sameConfigPath(dir, persisted) {
			dirs = append(dirs, dir)
		}
	}
	return append(dirs, persisted)
}

// isEmptyValue 判断配置值是否为"空"（空字符串、nil、空切片等）
// 用于 mergeConfigDir 中避免分片配置的空值覆盖主配置中已有的非空值
func isEmptyValue(v interface{}) bool {
	if v == nil {
		return true
	}
	switch val := v.(type) {
	case string:
		return val == ""
	case []interface{}:
		return len(val) == 0
	default:
		return false
	}
}

// migrateFromFlatConfig 将旧版扁平字段值合并到子模块配置中
// 规则：如果旧版字段有值且子模块字段为默认值，则使用旧版字段的值
func (c *Config) migrateFromFlatConfig() {
	// 数据库
	if c.DBPath != "" && c.DBPath != "./data/nowen.db" {
		c.Database.DBPath = c.DBPath
	}
	if c.Database.DBPath == "" {
		c.Database.DBPath = "./data/nowen.db"
	}

	// 密钥
	if c.JWTSecret != "" && c.JWTSecret != "nowen-video-secret-change-me" {
		c.Secrets.JWTSecret = c.JWTSecret
	}
	if c.Secrets.JWTSecret == "" {
		c.Secrets.JWTSecret = "nowen-video-secret-change-me"
	}
	if c.TMDbAPIKey != "" {
		c.Secrets.TMDbAPIKey = c.TMDbAPIKey
	}

	// 应用
	// 注意：扁平字段仅在嵌套字段为零值/默认值时才生效（向后兼容）
	// 如果嵌套字段已有非默认值（说明用户通过新版格式或 API 设置过），则以嵌套字段为准
	if c.App.Port == 0 {
		if c.Port != 0 {
			c.App.Port = c.Port
		} else {
			c.App.Port = 8080
		}
	}
	if c.Debug && !c.App.Debug {
		c.App.Debug = true
	}
	if c.App.DataDir == "" {
		if c.DataDir != "" && c.DataDir != "./data" {
			c.App.DataDir = c.DataDir
		} else {
			c.App.DataDir = "./data"
		}
	}
	if c.App.WebDir == "" {
		if c.WebDir != "" && c.WebDir != "./web/dist" {
			c.App.WebDir = c.WebDir
		} else {
			c.App.WebDir = "./web/dist"
		}
	}
	if c.App.FFmpegPath == "" {
		if c.FFmpegPath != "" && c.FFmpegPath != "ffmpeg" {
			c.App.FFmpegPath = c.FFmpegPath
		} else {
			c.App.FFmpegPath = "ffmpeg"
		}
	}
	if c.App.FFprobePath == "" {
		if c.FFprobePath != "" && c.FFprobePath != "ffprobe" {
			c.App.FFprobePath = c.FFprobePath
		} else {
			c.App.FFprobePath = "ffprobe"
		}
	}
	if c.App.VAAPIDevice == "" {
		if c.VAAPIDevice != "" {
			c.App.VAAPIDevice = c.VAAPIDevice
		} else {
			c.App.VAAPIDevice = "/dev/dri/renderD128"
		}
	}

	// 缓存
	if c.CacheDir != "" && c.CacheDir != "./cache" {
		c.Cache.CacheDir = c.CacheDir
	}
	if c.Cache.CacheDir == "" {
		c.Cache.CacheDir = "./cache"
	}
}

// ==================== 便捷访问方法（保持已有 API 兼容） ====================

// IsDefaultJWTSecret 检查是否使用自动生成的 JWT Secret（未在配置文件中显式设置）
// 注意：由于 Load() 中会自动替换默认值，此方法现在检查是否为用户显式配置
func (c *Config) IsDefaultJWTSecret() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	// 如果 viper 中原始值仍为默认值，说明用户未显式配置
	return viper.GetString("secrets.jwt_secret") == "nowen-video-secret-change-me"
}

// GetTMDbAPIKey 获取 TMDb API Key（线程安全）
func (c *Config) GetTMDbAPIKey() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Secrets.TMDbAPIKey
}

// GetTMDbAPIKeyMasked 获取掩码后的 TMDb API Key（用于前端展示）
func (c *Config) GetTMDbAPIKeyMasked() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	key := c.Secrets.TMDbAPIKey
	if key == "" {
		return ""
	}
	if len(key) <= 8 {
		return strings.Repeat("*", len(key))
	}
	return key[:4] + strings.Repeat("*", len(key)-8) + key[len(key)-4:]
}

// SetTMDbAPIKey 设置 TMDb API Key 并持久化到配置文件
func (c *Config) SetTMDbAPIKey(key string) error {
	c.mu.Lock()
	c.Secrets.TMDbAPIKey = key
	c.mu.Unlock()

	viper.Set("secrets.tmdb_api_key", key)

	// 同时更新分片配置文件（如果存在），确保重启后不会被旧的空值覆盖
	if err := c.updateSecretsFile("tmdb_api_key", key); err != nil {
		return err
	}

	return c.saveConfig()
}

// ClearTMDbAPIKey 清除 TMDb API Key 并持久化
func (c *Config) ClearTMDbAPIKey() error {
	return c.SetTMDbAPIKey("")
}

// GetTMDbAPIProxy 获取 TMDb API 代理地址（线程安全）
func (c *Config) GetTMDbAPIProxy() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Secrets.TMDbAPIProxy
}

// SetTMDbAPIProxy 设置 TMDb API 代理地址并持久化
func (c *Config) SetTMDbAPIProxy(proxy string) error {
	c.mu.Lock()
	c.Secrets.TMDbAPIProxy = proxy
	c.mu.Unlock()

	viper.Set("secrets.tmdb_api_proxy", proxy)
	if err := c.updateSecretsFile("tmdb_api_proxy", proxy); err != nil {
		return err
	}

	return c.saveConfig()
}

// GetTMDbImageProxy 获取 TMDb 图片代理地址（线程安全）
func (c *Config) GetTMDbImageProxy() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Secrets.TMDbImageProxy
}

// SetTMDbImageProxy 设置 TMDb 图片代理地址并持久化
func (c *Config) SetTMDbImageProxy(proxy string) error {
	c.mu.Lock()
	c.Secrets.TMDbImageProxy = proxy
	c.mu.Unlock()

	viper.Set("secrets.tmdb_image_proxy", proxy)
	if err := c.updateSecretsFile("tmdb_image_proxy", proxy); err != nil {
		return err
	}

	return c.saveConfig()
}

// GetTMDbNetworkProxy 获取 TMDb HTTP/SOCKS 网络出口代理。
func (c *Config) GetTMDbNetworkProxy() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Secrets.TMDbNetworkProxy
}

// SetTMDbNetworkProxy 设置网络出口代理并持久化。
func (c *Config) SetTMDbNetworkProxy(proxy string) error {
	c.mu.Lock()
	c.Secrets.TMDbNetworkProxy = proxy
	c.mu.Unlock()
	viper.Set("secrets.tmdb_network_proxy", proxy)
	if err := c.updateSecretsFile("tmdb_network_proxy", proxy); err != nil {
		return err
	}
	return c.saveConfig()
}

// GetNetworkProxyMode 获取全局代理模式（auto / manual / none / ""）。
func (c *Config) GetNetworkProxyMode() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return strings.ToLower(strings.TrimSpace(c.Secrets.NetworkProxyMode))
}

// SetNetworkProxyMode 更新运行时全局代理模式（热生效，无需重启）。
func (c *Config) SetNetworkProxyMode(mode string) {
	normalized := strings.ToLower(strings.TrimSpace(mode))
	switch normalized {
	case "auto", "manual", "none":
	default:
		normalized = ""
	}
	c.mu.Lock()
	c.Secrets.NetworkProxyMode = normalized
	c.mu.Unlock()
}

// ==================== 豆瓣 Cookie 管理 ====================

// GetDoubanCookie 获取豆瓣登录 Cookie（线程安全）
func (c *Config) GetDoubanCookie() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Secrets.DoubanCookie
}

// GetDoubanCookieMasked 获取掩码后的豆瓣 Cookie（用于前端展示）
// 仅展示总长度和首尾几位，中间以 * 号遮蔽
func (c *Config) GetDoubanCookieMasked() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	cookie := c.Secrets.DoubanCookie
	if cookie == "" {
		return ""
	}
	if len(cookie) <= 16 {
		return strings.Repeat("*", len(cookie))
	}
	return cookie[:8] + strings.Repeat("*", 12) + cookie[len(cookie)-8:]
}

// SetDoubanCookie 设置豆瓣 Cookie 并持久化到配置文件
func (c *Config) SetDoubanCookie(cookie string) error {
	c.mu.Lock()
	c.Secrets.DoubanCookie = cookie
	c.mu.Unlock()

	viper.Set("secrets.douban_cookie", cookie)

	// 同时更新分片配置文件（如果存在），避免重启后被旧的空值覆盖
	if err := c.updateSecretsFile("douban_cookie", cookie); err != nil {
		return err
	}

	return c.saveConfig()
}

// ClearDoubanCookie 清除豆瓣 Cookie 并持久化
func (c *Config) ClearDoubanCookie() error {
	return c.SetDoubanCookie("")
}

// SaveAdultScraperConfig 将当前 AdultScraper 配置持久化到配置文件
// 调用前应先在内存中更新 c.AdultScraper 字段，本方法只负责同步到 viper 并写盘
func (c *Config) SaveAdultScraperConfig() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	ac := c.AdultScraper
	// 同步到 viper（使用 adult_scraper.* 命名空间，与 mapstructure 标签保持一致）
	viper.Set("adult_scraper.enabled", ac.Enabled)
	viper.Set("adult_scraper.enable_javbus", ac.EnableJavBus)
	viper.Set("adult_scraper.javbus_url", ac.JavBusURL)
	viper.Set("adult_scraper.enable_javdb", ac.EnableJavDB)
	viper.Set("adult_scraper.javdb_url", ac.JavDBURL)
	viper.Set("adult_scraper.python_service_url", ac.PythonServiceURL)
	viper.Set("adult_scraper.python_service_api_key", ac.PythonServiceAPIKey)
	viper.Set("adult_scraper.auto_start_python", ac.AutoStartPython)
	viper.Set("adult_scraper.python_executable", ac.PythonExecutable)
	viper.Set("adult_scraper.python_service_dir", ac.PythonServiceDir)
	viper.Set("adult_scraper.min_request_interval", ac.MinRequestInterval)
	viper.Set("adult_scraper.max_request_interval", ac.MaxRequestInterval)
	viper.Set("adult_scraper.enable_freejavbt", ac.EnableFreejavbt)
	viper.Set("adult_scraper.freejavbt_url", ac.FreejavbtURL)
	viper.Set("adult_scraper.enable_jav321", ac.EnableJav321)
	viper.Set("adult_scraper.jav321_url", ac.Jav321URL)
	viper.Set("adult_scraper.enable_fanza", ac.EnableFanza)
	viper.Set("adult_scraper.fanza_url", ac.FanzaURL)
	viper.Set("adult_scraper.enable_mgstage", ac.EnableMGStage)
	viper.Set("adult_scraper.mgstage_url", ac.MGStageURL)
	viper.Set("adult_scraper.enable_fc2hub", ac.EnableFC2Hub)
	viper.Set("adult_scraper.fc2hub_url", ac.FC2HubURL)
	viper.Set("adult_scraper.enable_aggregated_mode", ac.EnableAggregatedMode)
	viper.Set("adult_scraper.enable_poster_crop", ac.EnablePosterCrop)
	viper.Set("adult_scraper.download_extra_fanart", ac.DownloadExtraFanart)
	viper.Set("adult_scraper.max_extra_fanart", ac.MaxExtraFanart)
	viper.Set("adult_scraper.download_actor_photo", ac.DownloadActorPhoto)
	viper.Set("adult_scraper.fetch_trailer", ac.FetchTrailer)
	viper.Set("adult_scraper.enable_translate", ac.EnableTranslate)
	viper.Set("adult_scraper.translate_provider", ac.TranslateProvider)
	viper.Set("adult_scraper.translate_endpoint", ac.TranslateEndpoint)
	viper.Set("adult_scraper.translate_api_key", ac.TranslateAPIKey)
	viper.Set("adult_scraper.translate_api_secret", ac.TranslateAPISecret)
	viper.Set("adult_scraper.translate_target_lang", ac.TranslateTargetLang)
	viper.Set("adult_scraper.field_priority", ac.FieldPriority)

	// Cookie 登录（参考 mdcx 的设计，每个站点一个完整 Cookie 字符串）
	viper.Set("adult_scraper.cookie_javbus", ac.CookieJavBus)
	viper.Set("adult_scraper.cookie_javdb", ac.CookieJavDB)
	viper.Set("adult_scraper.cookie_freejavbt", ac.CookieFreejavbt)
	viper.Set("adult_scraper.cookie_jav321", ac.CookieJav321)
	viper.Set("adult_scraper.cookie_fanza", ac.CookieFanza)
	viper.Set("adult_scraper.cookie_mgstage", ac.CookieMGStage)
	viper.Set("adult_scraper.cookie_fc2hub", ac.CookieFC2Hub)
	viper.Set("adult_scraper.write_sidecar_files", ac.WriteSidecarFiles)
	viper.Set("adult_scraper.proxy_url", ac.ProxyURL)
	viper.Set("adult_scraper.concurrency", ac.Concurrency)
	viper.Set("adult_scraper.request_timeout", ac.RequestTimeout)
	viper.Set("adult_scraper.max_retries", ac.MaxRetries)
	viper.Set("adult_scraper.scheduler_enabled", ac.SchedulerEnabled)
	viper.Set("adult_scraper.scheduler_hour", ac.SchedulerHour)
	viper.Set("adult_scraper.scheduler_minute", ac.SchedulerMinute)
	viper.Set("adult_scraper.scheduler_library_ids", ac.SchedulerLibraryIDs)

	return c.saveConfig()
}

// SaveSTRMConfig 将当前 STRM 配置持久化到配置文件
func (c *Config) SaveSTRMConfig() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	sc := c.STRM
	viper.Set("strm.default_user_agent", sc.DefaultUserAgent)
	viper.Set("strm.default_referer", sc.DefaultReferer)
	viper.Set("strm.connect_timeout", sc.ConnectTimeout)
	viper.Set("strm.rewrite_hls", sc.RewriteHLS)
	viper.Set("strm.remote_probe", sc.RemoteProbe)
	viper.Set("strm.remote_probe_timeout", sc.RemoteProbeTimeout)
	viper.Set("strm.domain_user_agents", sc.DomainUserAgents)
	viper.Set("strm.domain_referers", sc.DomainReferers)
	return c.saveConfig()
}

// SaveAIConfig 将当前 AI 配置（含 profiles）持久化到数据目录的 config/ai.yaml。
// 调用前应先在内存中更新 c.AI 字段，本方法只负责落盘。
// 旧部署分片仍可读取；保存后的数据分片优先于旧分片。
// 同时也通过 viper.Set 同步到全局 viper，避免重启前后内存与磁盘不一致。
func (c *Config) SaveAIConfig() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	ac := c.AI

	// 加密顶层 / profiles 中的 api_key（幂等：已加密的不会重复加密）
	// 错误仅记录不阻断过程，退而存明文以保证设置不丢失
	if enc, err := secretcrypto.Encrypt(ac.APIKey); err == nil {
		ac.APIKey = enc
	}
	if ac.Profiles != nil {
		encProfiles := make(map[string]AIProviderProfile, len(ac.Profiles))
		for k, p := range ac.Profiles {
			if enc, err := secretcrypto.Encrypt(p.APIKey); err == nil {
				p.APIKey = enc
			}
			encProfiles[k] = p
		}
		ac.Profiles = encProfiles
	}

	// 1. 同步到全局 viper（ai.* 命名空间）
	viper.Set("ai.enabled", ac.Enabled)
	viper.Set("ai.auto_pilot", ac.AutoPilot)
	viper.Set("ai.block_local_ai", ac.BlockLocalAI)
	viper.Set("ai.provider", ac.Provider)
	viper.Set("ai.api_base", ac.APIBase)
	viper.Set("ai.api_key", ac.APIKey)
	viper.Set("ai.model", ac.Model)
	viper.Set("ai.timeout", ac.Timeout)
	viper.Set("ai.enable_smart_search", ac.EnableSmartSearch)
	viper.Set("ai.enable_recommend_reason", ac.EnableRecommendReason)
	viper.Set("ai.enable_metadata_enhance", ac.EnableMetadataEnhance)
	viper.Set("ai.monthly_budget", ac.MonthlyBudget)
	viper.Set("ai.cache_ttl_hours", ac.CacheTTLHours)
	viper.Set("ai.max_concurrent", ac.MaxConcurrent)
	viper.Set("ai.request_interval_ms", ac.RequestIntervalMs)
	// V7：Token 预算与智能切换
	viper.Set("ai.monthly_token_budget", ac.MonthlyTokenBudget)
	viper.Set("ai.warning_threshold_pct", ac.WarningThresholdPct)
	viper.Set("ai.failover.enabled", ac.Failover.Enabled)
	viper.Set("ai.failover.chain", ac.Failover.Chain)
	viper.Set("ai.failover.auto_recover_after_min", ac.Failover.AutoRecoverAfterMin)
	viper.Set("ai.failover.consecutive_error_threshold", ac.Failover.ConsecutiveErrorThreshold)
	viper.Set("ai.failover.current_active", ac.Failover.CurrentActive)
	viper.Set("ai.failover.last_switched_at", ac.Failover.LastSwitchedAt)
	if ac.Profiles != nil {
		// 转换为可被 yaml 序列化的 map[string]map[string]interface{} 形式
		profilesMap := make(map[string]map[string]interface{}, len(ac.Profiles))
		for k, p := range ac.Profiles {
			profilesMap[k] = map[string]interface{}{
				"api_base": p.APIBase,
				"api_key":  p.APIKey,
				"model":    p.Model,
				"enabled":  p.Enabled,
			}
		}
		viper.Set("ai.profiles", profilesMap)
	}

	// 同步加密后的值到内存双向（避免后续液态读到明文）
	c.AI.APIKey = ac.APIKey
	c.AI.Profiles = ac.Profiles

	// 2. 优先写入 config/ai.yaml 分片文件（保持原架构，不污染主 config.yaml）
	if err := c.writeAIYaml(); err != nil {
		return fmt.Errorf("写入 ai.yaml 失败: %w", err)
	}
	return nil
}

// writeAIYaml 把 c.AI 的所有字段序列化写回 config/ai.yaml 分片文件
// 不锁，调用方负责加锁
func (c *Config) writeAIYaml() error {
	ac := c.AI

	// 不覆写可能只读的部署分片；数据目录中的分片在加载时具有更高优先级。
	targetFile := filepath.Join(configDataDir(c.App.DataDir), "config", "ai.yaml")

	subViper := viper.New()
	subViper.Set("_nowen_saved", true)
	// 保留来自旧分片且未由本结构覆盖的字段（如 whisper_*, ocr_* 等）。
	if current := viper.Sub("ai"); current != nil {
		if err := subViper.MergeConfigMap(current.AllSettings()); err != nil {
			return err
		}
	}

	// 写入主字段
	subViper.Set("enabled", ac.Enabled)
	subViper.Set("auto_pilot", ac.AutoPilot)
	subViper.Set("block_local_ai", ac.BlockLocalAI)
	subViper.Set("provider", ac.Provider)
	subViper.Set("api_base", ac.APIBase)
	subViper.Set("api_key", ac.APIKey)
	subViper.Set("model", ac.Model)
	subViper.Set("timeout", ac.Timeout)
	subViper.Set("enable_smart_search", ac.EnableSmartSearch)
	subViper.Set("enable_recommend_reason", ac.EnableRecommendReason)
	subViper.Set("enable_metadata_enhance", ac.EnableMetadataEnhance)
	subViper.Set("monthly_budget", ac.MonthlyBudget)
	subViper.Set("cache_ttl_hours", ac.CacheTTLHours)
	subViper.Set("max_concurrent", ac.MaxConcurrent)
	subViper.Set("request_interval_ms", ac.RequestIntervalMs)
	// V7
	subViper.Set("monthly_token_budget", ac.MonthlyTokenBudget)
	subViper.Set("warning_threshold_pct", ac.WarningThresholdPct)
	subViper.Set("failover.enabled", ac.Failover.Enabled)
	subViper.Set("failover.chain", ac.Failover.Chain)
	subViper.Set("failover.auto_recover_after_min", ac.Failover.AutoRecoverAfterMin)
	subViper.Set("failover.consecutive_error_threshold", ac.Failover.ConsecutiveErrorThreshold)
	subViper.Set("failover.current_active", ac.Failover.CurrentActive)
	subViper.Set("failover.last_switched_at", ac.Failover.LastSwitchedAt)

	if ac.Profiles != nil {
		profilesMap := make(map[string]map[string]interface{}, len(ac.Profiles))
		for k, p := range ac.Profiles {
			profilesMap[k] = map[string]interface{}{
				"api_base": p.APIBase,
				"api_key":  p.APIKey,
				"model":    p.Model,
				"enabled":  p.Enabled,
			}
		}
		subViper.Set("profiles", profilesMap)
	}

	return writeConfigAtomically(subViper, targetFile)
}

// saveConfig 将当前配置写入配置文件。
//
// 写盘路径的选取规则（修复容器内 "open config.yaml: permission denied"）：
//  1. 启动时已成功加载某个 config.yaml，且该文件对当前进程可写 → 原地覆盖；
//  2. 否则回退到数据目录 <DataDir>/config.yaml；
//  3. 目标目录不存在时自动创建。
//
// 旧实现在 viper.ConfigFileUsed() 为空时直接写相对路径 "config.yaml"，
// 即进程 CWD（正式镜像 WORKDIR=/app）。/app 由构建阶段以 root 创建且从未 chown，
// 而运行时通过 su-exec 降到 PUID:PGID（非 root），因此 open 必然 EACCES。
func (c *Config) saveConfig() error {
	target := c.resolveConfigWritePath()
	settings := viper.New()
	if err := settings.MergeConfigMap(viper.AllSettings()); err != nil {
		return err
	}
	if err := writeConfigAtomically(settings, target); err != nil {
		// 单文件 bind mount 即使可写也可能拒绝 rename；同样回退到数据卷。
		fallback := filepath.Join(configDataDir(c.App.DataDir), "config.yaml")
		if sameConfigPath(target, fallback) {
			return err
		}
		if fallbackErr := writeConfigAtomically(settings, fallback); fallbackErr != nil {
			return fmt.Errorf("保存主配置失败: %v; 数据目录回退失败: %w", err, fallbackErr)
		}
		target = fallback
	}
	c.loadedConfigFile = target
	return nil
}

func writeConfigAtomically(settings *viper.Viper, target string) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建配置目录失败(%s): %w", dir, err)
	}

	// 原子写：先写同目录临时文件再 rename，避免写一半崩溃留下损坏的 config.yaml。
	// 保留 .yaml 扩展名，确保 viper 能推断序列化格式。
	f, err := os.CreateTemp(dir, ".nowen-config-*.yaml")
	if err != nil {
		return fmt.Errorf("创建临时配置失败(%s): %w", target, err)
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Close(); err != nil {
		return err
	}
	if err := settings.WriteConfigAs(tmp); err != nil {
		return fmt.Errorf("写入配置失败(%s): %w", target, err)
	}
	if err := os.Rename(tmp, target); err != nil {
		return fmt.Errorf("替换配置文件失败(%s): %w", target, err)
	}
	return nil
}

// resolveConfigWritePath 选择本次配置写盘的目标路径。
func (c *Config) resolveConfigWritePath() string {
	if used := c.loadedConfigFile; used != "" && isWritableFile(used) {
		return used
	}
	return filepath.Join(configDataDir(c.App.DataDir), "config.yaml")
}

// isWritableFile 探测已存在的文件对当前进程是否可写。
// 以 O_WRONLY|O_APPEND 打开不会截断内容，仅用于权限探测。
func isWritableFile(path string) bool {
	if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0o222 == 0 {
		return false
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

// updateSecretsFile 在数据目录中保存 secrets 分片，不覆写只读部署文件。
func (c *Config) updateSecretsFile(key, value string) error {
	subViper := viper.New()
	subViper.Set("_nowen_saved", true)
	if current := viper.Sub("secrets"); current != nil {
		if err := subViper.MergeConfigMap(current.AllSettings()); err != nil {
			return err
		}
	}
	subViper.Set(key, value)
	return writeConfigAtomically(subViper, filepath.Join(configDataDir(c.App.DataDir), "config", "secrets.yaml"))
}

// ==================== 数据库 DSN 构造 ====================

// generateRandomSecret 生成随机密钥字符串
func generateRandomSecret(length int) string {
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789!@#$%^&*"
	b := make([]byte, length)
	// 使用 crypto/rand 生成安全随机数
	if _, err := cryptoRand.Read(b); err != nil {
		// 降级使用时间戳（极端情况）
		for i := range b {
			b[i] = charset[i%len(charset)]
		}
		return string(b)
	}
	for i := range b {
		b[i] = charset[int(b[i])%len(charset)]
	}
	return string(b)
}

// GetDBDSN 返回 SQLite 连接字符串（含优化参数）
//
// 注意：项目使用的是 glebarez/sqlite（基于纯 Go 的 modernc.org/sqlite），
// 其 DSN 参数语法与 mattn/go-sqlite3 不同——必须使用 _pragma=name(value) 形式，
// 以前的 _journal_mode=WAL / _busy_timeout=5000 在该驱动下不会生效。
func (c *Config) GetDBDSN() string {
	dsn := c.Database.DBPath
	params := []string{}

	if c.Database.WALMode {
		params = append(params, "_pragma=journal_mode(WAL)")
		// WAL 下推荐 NORMAL，性能与持久性折中
		params = append(params, "_pragma=synchronous(NORMAL)")
	}
	if c.Database.BusyTimeout > 0 {
		params = append(params, fmt.Sprintf("_pragma=busy_timeout(%d)", c.Database.BusyTimeout))
	}
	if c.Database.CacheSize != 0 {
		params = append(params, fmt.Sprintf("_pragma=cache_size(%d)", c.Database.CacheSize))
	}

	if len(params) > 0 {
		dsn += "?" + strings.Join(params, "&")
	}
	return dsn
}
