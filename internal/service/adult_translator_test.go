package service

import (
	"testing"

	"github.com/nowen-video/nowen-video/internal/config"
	"go.uber.org/zap"
)

func TestIsChineseTextExcludesJapaneseKana(t *testing.T) {
	if IsChineseText("新人 専属 20歳 爽やか美少女 AVデビュー") {
		t.Fatal("Japanese title containing katakana must not be treated as Chinese")
	}
	if IsChineseText("あの某お嬢様大学文学部1年 箱入りウブカワ美少女") {
		t.Fatal("Japanese title containing hiragana/katakana must not be treated as Chinese")
	}
	if !IsChineseText("新人专属 20岁 清爽美少女出道作品") {
		t.Fatal("Chinese title should be detected as Chinese")
	}
}

func TestParseBatchTranslationLines(t *testing.T) {
	raw := "1. 新人专属 清爽美少女\n2) 温泉旅行物语\n[3]: 校园纯爱物语"
	got := parseBatchTranslationLines(raw, 3)
	want := []string{"新人专属 清爽美少女", "温泉旅行物语", "校园纯爱物语"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("item %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestTranslateSmartAIOnlyRequiresEnabledAI(t *testing.T) {
	svc := NewAdultScraperService(&config.Config{}, nil, zap.NewNop().Sugar())
	if enabled, _, _ := svc.AITranslateInfo(); enabled {
		t.Fatal("expected AI to be disabled when not injected")
	}
	if _, _, err := svc.TranslateSmart("テスト", "title", "ai", "zh-CN"); err == nil {
		t.Fatal("expected error when mode=ai and AI service is disabled")
	}
}
