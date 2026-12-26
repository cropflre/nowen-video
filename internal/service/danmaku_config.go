package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/google/uuid"
)

const danmakuSettingsKey = "danmaku.config"

const (
	DanmakuProviderTypeDanDanPlayV2 = "dandanplay_v2"
	DanmakuProviderTypeWebhook      = "webhook"

	ReviewDanmakuModeAlways   = "always"   // 始终融合站内评论与豆瓣短评
	ReviewDanmakuModeFallback = "fallback" // 仅当无外部弹幕时自动降级展示短评弹幕
	ReviewDanmakuModeOff      = "off"      // 关闭短评转弹幕
)

// DanmakuProviderConfig 描述一个外部弹幕上游节点配置。
type DanmakuProviderConfig struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Type       string `json:"type"` // dandanplay_v2 / webhook
	BaseURL    string `json:"base_url"`
	Token      string `json:"token,omitempty"`
	AppID      string `json:"app_id,omitempty"`
	AppSecret  string `json:"app_secret,omitempty"`
	Enabled    bool   `json:"enabled"`
	Priority   int    `json:"priority"`
	UseProxy   bool   `json:"use_proxy"`
	TimeoutSec int    `json:"timeout_sec,omitempty"`
}

// DanmakuProviderView 返回给前端的脱敏视图（避免明文回传密钥）。
type DanmakuProviderView struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Type         string `json:"type"`
	BaseURL      string `json:"base_url"`
	AppID        string `json:"app_id,omitempty"`
	HasToken     bool   `json:"has_token"`
	HasAppSecret bool   `json:"has_app_secret"`
	Enabled      bool   `json:"enabled"`
	Priority     int    `json:"priority"`
	UseProxy     bool   `json:"use_proxy"`
	TimeoutSec   int    `json:"timeout_sec"`
}

// DanmakuSettings 系统级弹幕配置，保存在 SystemSetting(key="danmaku.config")。
type DanmakuSettings struct {
	AutoMatchOnPlay       bool                    `json:"auto_match_on_play"`
	AutoScanSidecar       bool                    `json:"auto_scan_sidecar"`
	BuiltinSourcesEnabled *bool                   `json:"builtin_sources_enabled,omitempty"` // 默认 true：零配置直连 B站/腾讯/爱奇艺
	ReviewDanmakuMode     string                  `json:"review_danmaku_mode"`               // always / fallback / off
	MaxPerFiveSec         int                     `json:"max_per_five_sec"`
	MaxComments           int                     `json:"max_comments"`
	BlockKeywords         []string                `json:"block_keywords"`
	Providers             []DanmakuProviderConfig `json:"providers"`
}

func (s DanmakuSettings) IsBuiltinEnabled() bool {
	if s.BuiltinSourcesEnabled == nil {
		return true
	}
	return *s.BuiltinSourcesEnabled
}

// DanmakuSettingsView 返回给管理后台的脱敏配置。
type DanmakuSettingsView struct {
	AutoMatchOnPlay       bool                  `json:"auto_match_on_play"`
	AutoScanSidecar       bool                  `json:"auto_scan_sidecar"`
	BuiltinSourcesEnabled bool                  `json:"builtin_sources_enabled"`
	ReviewDanmakuMode     string                `json:"review_danmaku_mode"`
	MaxPerFiveSec         int                   `json:"max_per_five_sec"`
	MaxComments           int                   `json:"max_comments"`
	BlockKeywords         []string              `json:"block_keywords"`
	Providers             []DanmakuProviderView `json:"providers"`
}

// DanmakuProviderInput 用于前端提交/测试弹幕源；当保留原有密钥时可不传 token/app_secret。
type DanmakuProviderInput struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Type           string `json:"type"`
	BaseURL        string `json:"base_url"`
	Token          string `json:"token"`
	ClearToken     bool   `json:"clear_token"`
	AppID          string `json:"app_id"`
	AppSecret      string `json:"app_secret"`
	ClearAppSecret bool   `json:"clear_app_secret"`
	Enabled        bool   `json:"enabled"`
	Priority       int    `json:"priority"`
	UseProxy       bool   `json:"use_proxy"`
	TimeoutSec     int    `json:"timeout_sec"`
}

// DanmakuSettingsUpdateRequest 管理后台更新弹幕配置请求。
type DanmakuSettingsUpdateRequest struct {
	AutoMatchOnPlay       bool                   `json:"auto_match_on_play"`
	AutoScanSidecar       bool                   `json:"auto_scan_sidecar"`
	BuiltinSourcesEnabled *bool                  `json:"builtin_sources_enabled,omitempty"`
	ReviewDanmakuMode     string                 `json:"review_danmaku_mode"`
	MaxPerFiveSec         int                    `json:"max_per_five_sec"`
	MaxComments           int                    `json:"max_comments"`
	BlockKeywords         []string               `json:"block_keywords"`
	Providers             []DanmakuProviderInput `json:"providers"`
}

func boolPtr(v bool) *bool { return &v }

// DefaultDanmakuSettings 返回开箱默认弹幕配置（默认启用内置零配置三平台直采源）。
func DefaultDanmakuSettings() DanmakuSettings {
	return DanmakuSettings{
		AutoMatchOnPlay:       true,
		AutoScanSidecar:       true,
		BuiltinSourcesEnabled: boolPtr(true),
		ReviewDanmakuMode:     ReviewDanmakuModeAlways,
		MaxPerFiveSec:         18,
		MaxComments:           5000,
		BlockKeywords:         []string{},
		Providers:             []DanmakuProviderConfig{},
	}
}

func normalizeDanmakuSettings(cfg DanmakuSettings) DanmakuSettings {
	if cfg.BuiltinSourcesEnabled == nil {
		cfg.BuiltinSourcesEnabled = boolPtr(true)
	}
	switch strings.ToLower(strings.TrimSpace(cfg.ReviewDanmakuMode)) {
	case ReviewDanmakuModeFallback:
		cfg.ReviewDanmakuMode = ReviewDanmakuModeFallback
	case ReviewDanmakuModeOff:
		cfg.ReviewDanmakuMode = ReviewDanmakuModeOff
	default:
		cfg.ReviewDanmakuMode = ReviewDanmakuModeAlways
	}
	if cfg.MaxPerFiveSec < 0 {
		cfg.MaxPerFiveSec = 0
	}
	if cfg.MaxPerFiveSec > 200 {
		cfg.MaxPerFiveSec = 200
	}
	if cfg.MaxComments <= 0 {
		cfg.MaxComments = 5000
	}
	if cfg.MaxComments > 15000 {
		cfg.MaxComments = 15000
	}
	if cfg.BlockKeywords == nil {
		cfg.BlockKeywords = []string{}
	} else {
		seen := make(map[string]struct{}, len(cfg.BlockKeywords))
		clean := make([]string, 0, len(cfg.BlockKeywords))
		for _, kw := range cfg.BlockKeywords {
			kw = strings.TrimSpace(kw)
			if kw == "" {
				continue
			}
			key := strings.ToLower(kw)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			clean = append(clean, kw)
		}
		cfg.BlockKeywords = clean
	}
	if cfg.Providers == nil {
		cfg.Providers = []DanmakuProviderConfig{}
	}
	for i := range cfg.Providers {
		p := &cfg.Providers[i]
		p.ID = strings.TrimSpace(p.ID)
		if p.ID == "" {
			p.ID = "dm-" + uuid.New().String()[:8]
		}
		p.Name = strings.TrimSpace(p.Name)
		p.Type = strings.ToLower(strings.TrimSpace(p.Type))
		if p.Type == "" {
			p.Type = DanmakuProviderTypeDanDanPlayV2
		}
		p.BaseURL = strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
		p.Token = strings.TrimSpace(p.Token)
		p.AppID = strings.TrimSpace(p.AppID)
		p.AppSecret = strings.TrimSpace(p.AppSecret)
		if p.TimeoutSec <= 0 {
			p.TimeoutSec = 15
		}
		if p.TimeoutSec > 60 {
			p.TimeoutSec = 60
		}
		if p.Priority <= 0 {
			p.Priority = (i + 1) * 10
		}
	}
	sort.SliceStable(cfg.Providers, func(i, j int) bool {
		if cfg.Providers[i].Priority == cfg.Providers[j].Priority {
			return cfg.Providers[i].Name < cfg.Providers[j].Name
		}
		return cfg.Providers[i].Priority < cfg.Providers[j].Priority
	})
	return cfg
}

func validateDanmakuProviderConfig(p DanmakuProviderConfig) error {
	if p.Name == "" {
		return errors.New("弹幕源名称不能为空")
	}
	switch p.Type {
	case DanmakuProviderTypeDanDanPlayV2, DanmakuProviderTypeWebhook:
	default:
		return fmt.Errorf("不支持的弹幕源类型: %s", p.Type)
	}
	if p.BaseURL == "" {
		return fmt.Errorf("弹幕源 %q 缺少服务地址", p.Name)
	}
	parsed, err := url.Parse(p.BaseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("弹幕源 %q 服务地址无效（仅支持 http:// 或 https://）", p.Name)
	}
	return nil
}

func toDanmakuSettingsView(cfg DanmakuSettings) DanmakuSettingsView {
	providers := make([]DanmakuProviderView, 0, len(cfg.Providers))
	for _, p := range cfg.Providers {
		providers = append(providers, DanmakuProviderView{
			ID:           p.ID,
			Name:         p.Name,
			Type:         p.Type,
			BaseURL:      p.BaseURL,
			AppID:        p.AppID,
			HasToken:     p.Token != "",
			HasAppSecret: p.AppSecret != "",
			Enabled:      p.Enabled,
			Priority:     p.Priority,
			UseProxy:     p.UseProxy,
			TimeoutSec:   p.TimeoutSec,
		})
	}
	return DanmakuSettingsView{
		AutoMatchOnPlay:       cfg.AutoMatchOnPlay,
		AutoScanSidecar:       cfg.AutoScanSidecar,
		BuiltinSourcesEnabled: cfg.IsBuiltinEnabled(),
		ReviewDanmakuMode:     cfg.ReviewDanmakuMode,
		MaxPerFiveSec:         cfg.MaxPerFiveSec,
		MaxComments:           cfg.MaxComments,
		BlockKeywords:         cfg.BlockKeywords,
		Providers:             providers,
	}
}

func (s *DanmakuService) loadSettings() DanmakuSettings {
	def := DefaultDanmakuSettings()
	if s.settingRepo == nil {
		return def
	}
	raw, err := s.settingRepo.Get(danmakuSettingsKey)
	if err != nil || strings.TrimSpace(raw) == "" {
		return def
	}
	var parsed DanmakuSettings
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		if s.logger != nil {
			s.logger.Warnf("解析弹幕配置失败，回落默认值: %v", err)
		}
		return def
	}
	return normalizeDanmakuSettings(parsed)
}

// GetDanmakuSettings 返回供管理后台展示的脱敏弹幕配置。
func (s *DanmakuService) GetDanmakuSettings() DanmakuSettingsView {
	return toDanmakuSettingsView(s.loadSettings())
}

// SaveDanmakuSettings 校验并持久化系统弹幕配置（空密钥默认保留原值）。
func (s *DanmakuService) SaveDanmakuSettings(req DanmakuSettingsUpdateRequest) (DanmakuSettingsView, error) {
	if s.settingRepo == nil {
		return DanmakuSettingsView{}, errors.New("系统设置仓储未初始化")
	}
	existing := s.loadSettings()
	existingByID := make(map[string]DanmakuProviderConfig, len(existing.Providers))
	for _, p := range existing.Providers {
		existingByID[p.ID] = p
	}

	nextProviders := make([]DanmakuProviderConfig, 0, len(req.Providers))
	seenIDs := make(map[string]struct{}, len(req.Providers))
	for idx, input := range req.Providers {
		id := strings.TrimSpace(input.ID)
		if id == "" {
			id = "dm-" + uuid.New().String()[:8]
		}
		if _, dup := seenIDs[id]; dup {
			id = id + "-" + uuid.New().String()[:4]
		}
		seenIDs[id] = struct{}{}

		prev, hasPrev := existingByID[id]
		token := strings.TrimSpace(input.Token)
		if token == "" && !input.ClearToken && hasPrev {
			token = prev.Token
		}
		appSecret := strings.TrimSpace(input.AppSecret)
		if appSecret == "" && !input.ClearAppSecret && hasPrev {
			appSecret = prev.AppSecret
		}

		p := DanmakuProviderConfig{
			ID:         id,
			Name:       strings.TrimSpace(input.Name),
			Type:       strings.ToLower(strings.TrimSpace(input.Type)),
			BaseURL:    strings.TrimRight(strings.TrimSpace(input.BaseURL), "/"),
			Token:      token,
			AppID:      strings.TrimSpace(input.AppID),
			AppSecret:  appSecret,
			Enabled:    input.Enabled,
			Priority:   input.Priority,
			UseProxy:   input.UseProxy,
			TimeoutSec: input.TimeoutSec,
		}
		if p.Type == "" {
			p.Type = DanmakuProviderTypeDanDanPlayV2
		}
		if p.Priority <= 0 {
			p.Priority = (idx + 1) * 10
		}
		if p.TimeoutSec <= 0 {
			p.TimeoutSec = 15
		}
		if err := validateDanmakuProviderConfig(p); err != nil {
			return DanmakuSettingsView{}, err
		}
		nextProviders = append(nextProviders, p)
	}

	builtinEnabled := existing.IsBuiltinEnabled()
	if req.BuiltinSourcesEnabled != nil {
		builtinEnabled = *req.BuiltinSourcesEnabled
	}

	next := normalizeDanmakuSettings(DanmakuSettings{
		AutoMatchOnPlay:       req.AutoMatchOnPlay,
		AutoScanSidecar:       req.AutoScanSidecar,
		BuiltinSourcesEnabled: boolPtr(builtinEnabled),
		ReviewDanmakuMode:     req.ReviewDanmakuMode,
		MaxPerFiveSec:         req.MaxPerFiveSec,
		MaxComments:           req.MaxComments,
		BlockKeywords:         req.BlockKeywords,
		Providers:             nextProviders,
	})

	payload, err := json.Marshal(next)
	if err != nil {
		return DanmakuSettingsView{}, fmt.Errorf("序列化弹幕配置失败: %w", err)
	}
	if err := s.settingRepo.Set(danmakuSettingsKey, string(payload)); err != nil {
		return DanmakuSettingsView{}, fmt.Errorf("保存弹幕配置失败: %w", err)
	}
	return toDanmakuSettingsView(next), nil
}

// resolveProviderForTest 将前端测试输入合并已有密钥，避免修改非密钥字段时丢失旧密钥。
func (s *DanmakuService) resolveProviderForTest(input DanmakuProviderInput) (DanmakuProviderConfig, error) {
	existing := s.loadSettings()
	var prev DanmakuProviderConfig
	hasPrev := false
	for _, p := range existing.Providers {
		if input.ID != "" && p.ID == input.ID {
			prev = p
			hasPrev = true
			break
		}
	}
	token := strings.TrimSpace(input.Token)
	if token == "" && !input.ClearToken && hasPrev {
		token = prev.Token
	}
	appSecret := strings.TrimSpace(input.AppSecret)
	if appSecret == "" && !input.ClearAppSecret && hasPrev {
		appSecret = prev.AppSecret
	}
	p := DanmakuProviderConfig{
		ID:         strings.TrimSpace(input.ID),
		Name:       strings.TrimSpace(input.Name),
		Type:       strings.ToLower(strings.TrimSpace(input.Type)),
		BaseURL:    strings.TrimRight(strings.TrimSpace(input.BaseURL), "/"),
		Token:      token,
		AppID:      strings.TrimSpace(input.AppID),
		AppSecret:  appSecret,
		Enabled:    true,
		Priority:   input.Priority,
		UseProxy:   input.UseProxy,
		TimeoutSec: input.TimeoutSec,
	}
	if p.Name == "" {
		p.Name = "测试弹幕源"
	}
	if p.Type == "" {
		p.Type = DanmakuProviderTypeDanDanPlayV2
	}
	if p.TimeoutSec <= 0 {
		p.TimeoutSec = 12
	}
	if err := validateDanmakuProviderConfig(p); err != nil {
		return DanmakuProviderConfig{}, err
	}
	return p, nil
}
