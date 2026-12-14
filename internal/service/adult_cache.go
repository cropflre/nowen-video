// Package service 番号元数据缓存（LRU + TTL）
// 借鉴自 mdcx-master 的缓存设计，避免短时间重复抓取同一番号
// 缓存落盘，服务重启后保留
package service

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	cacheFileName        = "adult_metadata_cache.json"
	defaultCacheTTL      = 7 * 24 * time.Hour // 默认 7 天
	defaultNegativeTTL   = 10 * time.Minute   // 明确未命中短缓存（超时/限流不写入）
	defaultCacheLimit    = 5000
	javParserCacheVer    = "v2"
)

// adultCacheEntry 缓存条目
type adultCacheEntry struct {
	Meta      *AdultMetadata `json:"meta,omitempty"`
	NotFound  bool           `json:"not_found,omitempty"`
	ExpiresAt time.Time      `json:"expires_at"`
	Hit       int            `json:"hit"`
}

// BuildJavCacheKey 使用作用域、来源、规范番号、语言、解析版本与配置版本构造缓存键
func BuildJavCacheKey(scope, source, canonicalCode, lang, configVer string) string {
	return fmt.Sprintf("%s|%s|%s|%s|%s|%s",
		strings.ToLower(strings.TrimSpace(scope)),
		strings.ToLower(strings.TrimSpace(source)),
		NormalizeJavCode(canonicalCode),
		strings.ToLower(strings.TrimSpace(lang)),
		javParserCacheVer,
		strings.TrimSpace(configVer),
	)
}

// AdultMetadataCache 番号元数据缓存
type AdultMetadataCache struct {
	mu        sync.RWMutex
	filePath  string
	entries   map[string]*adultCacheEntry // key = 番号
	ttl       time.Duration
	maxItems  int
	lastPurge time.Time
}

// NewAdultMetadataCache 创建缓存
func NewAdultMetadataCache(dir string) *AdultMetadataCache {
	if dir == "" {
		dir = "./data"
	}
	_ = os.MkdirAll(dir, 0o755)
	c := &AdultMetadataCache{
		filePath: filepath.Join(dir, cacheFileName),
		entries:  make(map[string]*adultCacheEntry),
		ttl:      defaultCacheTTL,
		maxItems: defaultCacheLimit,
	}
	_ = c.load()
	return c
}

// SetTTL 调整 TTL
func (c *AdultMetadataCache) SetTTL(ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ttl > 0 {
		c.ttl = ttl
	}
}

// Get 从缓存取元数据（命中正缓存返回 (meta, true)；负缓存请使用 GetEntry）
func (c *AdultMetadataCache) Get(code string) (*AdultMetadata, bool) {
	meta, _, hit := c.GetEntry(code)
	if !hit || meta == nil {
		return nil, false
	}
	return meta, true
}

// GetEntry 返回 (meta, isNegativeNotFound, hit)
func (c *AdultMetadataCache) GetEntry(key string) (*AdultMetadata, bool, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok {
		return nil, false, false
	}
	if time.Now().After(entry.ExpiresAt) {
		delete(c.entries, key)
		return nil, false, false
	}
	entry.Hit++
	if entry.NotFound {
		return nil, true, true
	}
	return cloneAdultMetadata(entry.Meta), false, true
}

// PutNegative 写入短 TTL 的明确未命中负缓存（绝不用于超时、限流或登录失效）
func (c *AdultMetadataCache) PutNegative(key string, ttl time.Duration) {
	if key == "" {
		return
	}
	if ttl <= 0 {
		ttl = defaultNegativeTTL
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= c.maxItems {
		c.evictOneLocked()
	}
	c.entries[key] = &adultCacheEntry{
		NotFound:  true,
		ExpiresAt: time.Now().Add(ttl),
	}
}

// Put 写入缓存
func (c *AdultMetadataCache) Put(code string, meta *AdultMetadata) {
	if meta == nil || code == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	// 容量检查
	if len(c.entries) >= c.maxItems {
		c.evictOneLocked()
	}

	c.entries[code] = &adultCacheEntry{
		Meta:      cloneAdultMetadata(meta),
		ExpiresAt: time.Now().Add(c.ttl),
	}
	// 定期刷盘（每 5 分钟最多一次）
	if time.Since(c.lastPurge) > 5*time.Minute {
		c.lastPurge = time.Now()
		go func() { _ = c.Save() }()
	}
}

// Invalidate 失效某个番号或复合键对应的全部缓存条目（手动刷新）
func (c *AdultMetadataCache) Invalidate(code string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, code)
	norm := NormalizeJavCode(code)
	if norm == "" {
		return
	}
	needle := "|" + norm + "|"
	for k := range c.entries {
		if k == norm || strings.Contains(k, needle) {
			delete(c.entries, k)
		}
	}
}

func cloneAdultMetadata(src *AdultMetadata) *AdultMetadata {
	if src == nil {
		return nil
	}
	cp := *src
	if src.Actresses != nil {
		cp.Actresses = append([]string(nil), src.Actresses...)
	}
	if src.Genres != nil {
		cp.Genres = append([]string(nil), src.Genres...)
	}
	if src.ExtraFanart != nil {
		cp.ExtraFanart = append([]string(nil), src.ExtraFanart...)
	}
	if src.ActorPhotos != nil {
		cp.ActorPhotos = make(map[string]string, len(src.ActorPhotos))
		for k, v := range src.ActorPhotos {
			cp.ActorPhotos[k] = v
		}
	}
	if src.FieldSources != nil {
		cp.FieldSources = make(map[string]string, len(src.FieldSources))
		for k, v := range src.FieldSources {
			cp.FieldSources[k] = v
		}
	}
	return &cp
}

// Clear 清空全部缓存
func (c *AdultMetadataCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = make(map[string]*adultCacheEntry)
	_ = os.Remove(c.filePath)
}

// Size 当前缓存数量
func (c *AdultMetadataCache) Size() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.entries)
}

// Stats 缓存统计
type AdultCacheStats struct {
	Size     int    `json:"size"`
	MaxSize  int    `json:"max_size"`
	TotalHit int    `json:"total_hit"`
	TTL      string `json:"ttl"`
}

// Stats 返回缓存统计信息
func (c *AdultMetadataCache) Stats() AdultCacheStats {
	c.mu.RLock()
	defer c.mu.RUnlock()
	totalHit := 0
	for _, e := range c.entries {
		totalHit += e.Hit
	}
	return AdultCacheStats{
		Size:     len(c.entries),
		MaxSize:  c.maxItems,
		TotalHit: totalHit,
		TTL:      c.ttl.String(),
	}
}

// Save 持久化到文件
func (c *AdultMetadataCache) Save() error {
	c.mu.RLock()
	defer c.mu.RUnlock()
	data, err := json.Marshal(c.entries)
	if err != nil {
		return err
	}
	return os.WriteFile(c.filePath, data, 0o644)
}

// load 从文件加载
func (c *AdultMetadataCache) load() error {
	raw, err := os.ReadFile(c.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var entries map[string]*adultCacheEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		return err
	}
	// 清理已过期的
	now := time.Now()
	for k, e := range entries {
		if now.After(e.ExpiresAt) {
			delete(entries, k)
		}
	}
	c.entries = entries
	return nil
}

// evictOneLocked 淘汰一条（最久未使用的），需调用方持有写锁
func (c *AdultMetadataCache) evictOneLocked() {
	var oldestKey string
	var oldestAt time.Time
	first := true
	for k, e := range c.entries {
		if first || e.ExpiresAt.Before(oldestAt) {
			oldestKey = k
			oldestAt = e.ExpiresAt
			first = false
		}
	}
	if oldestKey != "" {
		delete(c.entries, oldestKey)
	}
}
