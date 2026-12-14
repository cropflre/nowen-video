// Package service 番号多数据源聚合器
// 借鉴自 mdcx-master 的 core_main.py get_data 函数
// 思路：不同数据源各有优劣，通过并发调用 + 字段优先级合并，获取最完整元数据
//
// 策略：
//  1. 按各字段优先级从不同数据源取值（如封面优先 Fanza，简介优先 JAV321）
//  2. 支持并发调用（大幅降低总耗时）
//  3. 失败源自动跳过，不影响其他源
package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// ==================== 字段优先级配置 ====================

// defaultAdultFieldPriority 各字段的数据源优先级配置。
// 借鉴 mdcx 的 field_priority 设计；用户可通过 adult_scraper.field_priority 覆盖部分字段。
var defaultAdultFieldPriority = map[string][]string{
	"title":          {"fanza", "javdb", "javbus", "jav321", "freejavbt", "mgstage", "fc2hub"},
	"original_title": {"fanza", "javdb", "javbus", "mgstage"},
	"plot":           {"jav321", "fanza", "javdb", "javbus", "freejavbt", "mgstage", "fc2hub"},
	"cover":          {"fanza", "javbus", "mgstage", "freejavbt", "javdb", "jav321", "fc2hub"},
	"thumb":          {"fanza", "freejavbt", "javbus", "javdb"},
	"trailer":        {"fanza", "mgstage", "javdb", "freejavbt", "javbus", "jav321"},
	"release_date":   {"fanza", "javbus", "javdb", "mgstage", "freejavbt", "jav321"},
	"duration":       {"fanza", "javbus", "mgstage", "javdb", "freejavbt", "jav321"},
	"studio":         {"fanza", "javbus", "mgstage", "freejavbt", "javdb", "jav321"},
	"label":          {"fanza", "mgstage", "javbus", "freejavbt"},
	"series":         {"fanza", "javbus", "javdb", "mgstage", "freejavbt", "jav321"},
	"director":       {"fanza", "mgstage", "freejavbt", "javbus", "javdb"},
	"rating":         {"javdb", "fanza", "jav321", "freejavbt"},
	"actresses":      {"fanza", "javbus", "javdb", "mgstage", "freejavbt", "jav321"},
	"actor_photos":   {"javbus", "javdb", "freejavbt"},
	"genres":         {"javbus", "fanza", "javdb", "freejavbt", "jav321", "mgstage"},
	"extra_fanart":   {"fanza", "javbus", "javdb", "freejavbt", "jav321", "mgstage"},
}

func DefaultAdultFieldPriority() map[string][]string {
	out := make(map[string][]string, len(defaultAdultFieldPriority))
	for k, v := range defaultAdultFieldPriority {
		out[k] = append([]string(nil), v...)
	}
	return out
}

func adultFieldPriorityWithOverrides(overrides map[string][]string) map[string][]string {
	out := DefaultAdultFieldPriority()
	for field, sources := range overrides {
		field = strings.ToLower(strings.TrimSpace(field))
		if field == "" || len(sources) == 0 {
			continue
		}
		cleaned := make([]string, 0, len(sources))
		seen := make(map[string]bool)
		for _, source := range sources {
			source = strings.ToLower(strings.TrimSpace(source))
			if source == "" || seen[source] {
				continue
			}
			seen[source] = true
			cleaned = append(cleaned, source)
		}
		if len(cleaned) > 0 {
			out[field] = cleaned
		}
	}
	return out
}

// ==================== 聚合刮削 ====================

// ScrapeByCodeAggregated 多数据源并发刮削并聚合（兼容旧签名）
func (s *AdultScraperService) ScrapeByCodeAggregated(code string) (*AdultMetadata, map[string]*AdultMetadata, error) {
	return s.ScrapeByCodeAggregatedCtx(context.Background(), code, false)
}

// ScrapeByCodeAggregatedCtx 带 context 取消、缓存与稳定排序的多数据源并发聚合刮削
func (s *AdultScraperService) ScrapeByCodeAggregatedCtx(ctx context.Context, code string, bypassCache bool) (*AdultMetadata, map[string]*AdultMetadata, error) {
	if !s.IsEnabled() {
		return nil, nil, newJavError(JavErrDisabled, "", "番号刮削功能未启用", nil)
	}
	normCode := NormalizeJavCode(code)
	if normCode == "" {
		return nil, nil, newJavError(JavErrUnrecognized, "", "番号不能为空", nil)
	}

	sources := s.selectSourcesForCode(normCode)
	if len(sources) == 0 {
		return nil, nil, newJavError(JavErrDisabled, "", "未启用任何数据源", nil)
	}

	timeoutSec := s.cfg.AdultScraper.RequestTimeout
	if timeoutSec <= 0 {
		timeoutSec = 15
	}
	perSourceTimeout := time.Duration(timeoutSec+5) * time.Second

	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		results = make(map[string]*AdultMetadata, len(sources))
		lastErr error
		start   = time.Now()
	)
	for _, name := range sources {
		if s.isSourceCircuitOpen(name) {
			continue
		}
		name := name
		wg.Add(1)
		go func() {
			defer wg.Done()
			srcCtx, cancel := context.WithTimeout(ctx, perSourceTimeout)
			defer cancel()
			meta, err := s.scrapeSingleSourceCtx(srcCtx, name, normCode, bypassCache)
			mu.Lock()
			defer mu.Unlock()
			if err == nil && meta != nil {
				results[name] = meta
				s.logger.Debugf("聚合刮削 %s 成功: %s", name, normCode)
			} else if err != nil {
				lastErr = err
				s.logger.Debugf("聚合刮削 %s 失败: %s - %v", name, normCode, err)
			}
		}()
	}
	wg.Wait()

	s.logger.Infof("聚合刮削完成: %s, 成功源数 %d/%d, 耗时 %v",
		normCode, len(results), len(sources), time.Since(start))

	if len(results) == 0 {
		if lastErr != nil {
			return nil, nil, lastErr
		}
		return nil, nil, newJavError(JavErrNotFound, "", fmt.Sprintf("所有数据源均未找到番号 %s", normCode), nil)
	}

	// 按字段优先级稳定合并（响应先后顺序绝不影响合并结果）
	merged := mergeAdultMetadata(normCode, results, adultFieldPriorityWithOverrides(s.cfg.AdultScraper.FieldPriority))

	// 统一执行规范化和翻译
	NormalizeMetadata(merged)
	s.TranslateAdultMetadata(merged)

	return merged, results, nil
}

// mergeAdultMetadata 按字段优先级稳定合并多个数据源的结果，并记录字段出处 FieldSources
func mergeAdultMetadata(code string, results map[string]*AdultMetadata, priority map[string][]string) *AdultMetadata {
	merged := &AdultMetadata{
		Code:         code,
		Genres:       []string{},
		Actresses:    []string{},
		ActorPhotos:  make(map[string]string),
		ExtraFanart:  []string{},
		FieldSources: make(map[string]string),
		Source:       "aggregated",
	}

	// 确定排序后的所有结果来源名，确保 fallback 遍历稳定可复现
	sortedSources := make([]string, 0, len(results))
	for k := range results {
		sortedSources = append(sortedSources, k)
	}
	sort.Strings(sortedSources)

	// 单值字段按优先级稳定填充并记录出处
	pickString := func(field string, getter func(*AdultMetadata) string, setter func(string)) {
		prio := priority[field]
		for _, src := range prio {
			if meta, ok := results[src]; ok && meta != nil {
				if v := strings.TrimSpace(getter(meta)); v != "" {
					setter(v)
					merged.FieldSources[field] = src
					return
				}
			}
		}
		for _, src := range sortedSources {
			meta := results[src]
			if meta != nil {
				if v := strings.TrimSpace(getter(meta)); v != "" {
					setter(v)
					merged.FieldSources[field] = src
					return
				}
			}
		}
	}
	pickString("title", func(m *AdultMetadata) string { return m.Title }, func(v string) { merged.Title = v })
	pickString("original_title", func(m *AdultMetadata) string { return m.OriginalTitle }, func(v string) { merged.OriginalTitle = v })
	pickString("plot", func(m *AdultMetadata) string { return m.Plot }, func(v string) { merged.Plot = v })
	pickString("cover", func(m *AdultMetadata) string { return m.Cover }, func(v string) { merged.Cover = v })
	pickString("thumb", func(m *AdultMetadata) string { return m.Thumb }, func(v string) { merged.Thumb = v })
	pickString("trailer", func(m *AdultMetadata) string { return m.Trailer }, func(v string) { merged.Trailer = v })
	pickString("release_date", func(m *AdultMetadata) string { return m.ReleaseDate }, func(v string) { merged.ReleaseDate = v })
	pickString("studio", func(m *AdultMetadata) string { return m.Studio }, func(v string) { merged.Studio = v })
	pickString("label", func(m *AdultMetadata) string { return m.Label }, func(v string) { merged.Label = v })
	pickString("series", func(m *AdultMetadata) string { return m.Series }, func(v string) { merged.Series = v })
	pickString("director", func(m *AdultMetadata) string { return m.Director }, func(v string) { merged.Director = v })

	// ActualCode / SourceURL 保留首个高优先来源证据
	for _, src := range sortedSources {
		if meta := results[src]; meta != nil {
			if merged.ActualCode == "" && meta.ActualCode != "" {
				merged.ActualCode = meta.ActualCode
			}
			if merged.SourceURL == "" && meta.SourceURL != "" {
				merged.SourceURL = meta.SourceURL
			}
		}
	}

	// Duration：按优先级取第一个非零值
	{
		prio := priority["duration"]
		for _, src := range prio {
			if meta, ok := results[src]; ok && meta != nil && meta.Duration > 0 {
				merged.Duration = meta.Duration
				merged.FieldSources["duration"] = src
				break
			}
		}
		if merged.Duration == 0 {
			for _, src := range sortedSources {
				if meta := results[src]; meta != nil && meta.Duration > 0 {
					merged.Duration = meta.Duration
					merged.FieldSources["duration"] = src
					break
				}
			}
		}
	}
	// Rating：按优先级取第一个非零值，并按该源原始量表统一换算为 10 分制一次
	{
		prio := priority["rating"]
		for _, src := range prio {
			if meta, ok := results[src]; ok && meta != nil && meta.Rating > 0 {
				merged.Rating = normalizeAdultRating(meta.Rating, meta.RatingScale, src)
				merged.RatingScale = 10
				merged.FieldSources["rating"] = src
				break
			}
		}
		if merged.Rating == 0 {
			for _, src := range sortedSources {
				if meta := results[src]; meta != nil && meta.Rating > 0 {
					merged.Rating = normalizeAdultRating(meta.Rating, meta.RatingScale, src)
					merged.RatingScale = 10
					merged.FieldSources["rating"] = src
					break
				}
			}
		}
	}

	// 演员：合并去重（按优先级稳定排序）
	{
		prio := append([]string(nil), priority["actresses"]...)
		prio = append(prio, sortedSources...)
		seen := make(map[string]struct{})
		for _, src := range prio {
			if meta, ok := results[src]; ok && meta != nil {
				for _, a := range meta.Actresses {
					a = strings.TrimSpace(a)
					if a == "" {
						continue
					}
					if _, exist := seen[a]; !exist {
						seen[a] = struct{}{}
						merged.Actresses = append(merged.Actresses, a)
						if merged.FieldSources["actresses"] == "" {
							merged.FieldSources["actresses"] = src
						}
					}
				}
			}
		}
	}

	// 演员头像：合并（按优先级覆盖）
	{
		prio := priority["actor_photos"]
		// 倒序遍历：低优先级先写入，高优先级覆盖
		for i := len(prio) - 1; i >= 0; i-- {
			src := prio[i]
			if meta, ok := results[src]; ok && meta != nil {
				for k, v := range meta.ActorPhotos {
					if v != "" {
						merged.ActorPhotos[k] = v
					}
				}
			}
		}
	}

	// 类型标签：合并去重
	{
		prio := priority["genres"]
		seen := make(map[string]struct{})
		for _, src := range prio {
			if meta, ok := results[src]; ok && meta != nil {
				for _, g := range meta.Genres {
					g = strings.TrimSpace(g)
					if g == "" {
						continue
					}
					if _, exist := seen[g]; !exist {
						seen[g] = struct{}{}
						merged.Genres = append(merged.Genres, g)
					}
				}
			}
		}
	}

	// 剧照：合并去重（最多保留 30 张）
	{
		prio := priority["extra_fanart"]
		seen := make(map[string]struct{})
		for _, src := range prio {
			if meta, ok := results[src]; ok && meta != nil {
				for _, f := range meta.ExtraFanart {
					if f == "" {
						continue
					}
					if _, exist := seen[f]; !exist {
						seen[f] = struct{}{}
						merged.ExtraFanart = append(merged.ExtraFanart, f)
						if len(merged.ExtraFanart) >= 30 {
							break
						}
					}
				}
			}
			if len(merged.ExtraFanart) >= 30 {
				break
			}
		}
	}

	// 记录参与的数据源列表到 Source 字段
	srcNames := make([]string, 0, len(results))
	for k := range results {
		srcNames = append(srcNames, k)
	}
	sort.Strings(srcNames)
	merged.Source = "aggregated:" + strings.Join(srcNames, "+")

	return merged
}

// fmtErrf 使用 fmt.Errorf 的快捷别名
func fmtErrf(format string, args ...interface{}) error {
	return fmt.Errorf(format, args...)
}
