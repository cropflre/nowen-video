package service

import (
	"fmt"

	"github.com/nowen-video/nowen-video/internal/model"
	"github.com/nowen-video/nowen-video/internal/repository"
	"go.uber.org/zap"
)

// ==================== AdultProvider：成人内容数据源适配器 ====================
// 实现 MetadataProvider 接口，注册到 ProviderChain 中
// 仅当媒体被识别为成人内容时激活（通过文件名番号特征判断）

// AdultProvider 成人内容元数据数据源适配器
type AdultProvider struct {
	scraper     *AdultScraperService
	libraryRepo *repository.LibraryRepo
	logger      *zap.SugaredLogger
}

// NewAdultProvider 创建成人内容 Provider
func NewAdultProvider(scraper *AdultScraperService, libraryRepo *repository.LibraryRepo) *AdultProvider {
	return &AdultProvider{
		scraper:     scraper,
		libraryRepo: libraryRepo,
		logger:      scraper.logger,
	}
}

// Name 返回数据源名称
func (p *AdultProvider) Name() string { return "Adult" }

// IsEnabled 检查数据源是否可用
func (p *AdultProvider) IsEnabled() bool {
	return p.scraper != nil && p.scraper.IsEnabled()
}

// Priority 返回数据源优先级
// 设置为 5，比 TMDb（10）更高，因为对于番号内容，TMDb 基本无法匹配
// 番号内容应优先使用专业数据源
func (p *AdultProvider) Priority() int { return 5 }

// SupportedTypes 返回支持的媒体类型
func (p *AdultProvider) SupportedTypes() []string { return []string{"adult"} }

// ScrapeMedia 为单个媒体刮削元数据（仅对专用番号库生效，绝不污染普通影视库）
func (p *AdultProvider) ScrapeMedia(media *model.Media, searchTitle string, year int, mode string) error {
	if p.libraryRepo != nil && media.LibraryID != "" {
		lib, err := p.libraryRepo.FindByID(media.LibraryID)
		if err != nil || lib == nil || !lib.IsJavLibrary() {
			return fmt.Errorf("非专用番号库，跳过 AdultProvider")
		}
	}
	if !IsAdultContent(media) {
		return fmt.Errorf("非成人内容，跳过 AdultProvider")
	}

	parsed := ParseCodeDetailed(media.FilePath, JavParseOptions{ManualCode: media.Num})
	if !parsed.AutoBindable || parsed.CanonicalCode == "" {
		return fmt.Errorf("未识别到可靠番号，跳过 AdultProvider")
	}

	p.logger.Infof("识别到番号 [%s] (类型: %s)，开始刮削: %s", parsed.CanonicalCode, parsed.CodeType, media.FilePath)
	meta, err := p.scraper.ScrapeByCode(parsed.CanonicalCode)
	if err != nil {
		return err
	}
	return p.scraper.ApplyToMedia(media, meta, mode)
}

// ScrapeSeries 为剧集合集刮削元数据（成人内容通常不是剧集，直接跳过）
func (p *AdultProvider) ScrapeSeries(series *model.Series, searchTitle string, year int, mode string) error {
	// 成人内容通常不以剧集形式存在，直接返回
	return nil
}
