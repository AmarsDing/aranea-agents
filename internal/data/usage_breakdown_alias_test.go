package data

import (
	"testing"

	"aranea-agents/internal/biz"
)

func TestMergeUsageBreakdownByAlias(t *testing.T) {
	rows := []biz.UsageBreakdownRow{
		{ProviderCode: "aliyun-qwen", ModelAPIID: "qwen-max", CallCount: 2, TotalCostMicroUSD: 100},
		{ProviderCode: "alibaba-cn", ModelAPIID: "qwen-max", CallCount: 3, TotalCostMicroUSD: 200},
	}
	out := mergeUsageBreakdownByAlias(rows)
	if len(out) != 1 {
		t.Fatalf("expected merge to 1 row, got %d", len(out))
	}
	if out[0].ProviderCode != "alibaba-cn" || out[0].CallCount != 5 || out[0].TotalCostMicroUSD != 300 {
		t.Fatalf("unexpected merge: %+v", out[0])
	}
}

func TestUsageProviderWhere_expandsLegacy(t *testing.T) {
	clause, args := usageProviderWhere("alibaba-cn")
	if clause == "" || len(args) < 2 {
		t.Fatalf("expected IN clause with legacy codes, got %q %v", clause, args)
	}
}

func TestAliasUsageEvent(t *testing.T) {
	ev := aliasUsageEvent(biz.TokenUsageEvent{ProviderCode: "gemini", ModelAPIID: "gemini-1.5"})
	if ev.ProviderCode != "google" {
		t.Fatalf("expected google alias, got %q", ev.ProviderCode)
	}
	ev2 := aliasUsageEvent(biz.TokenUsageEvent{ProviderCode: "gemini", CanonicalProviderCode: "google", ModelAPIID: "gemini-1.5"})
	if ev2.ProviderCode != "google" {
		t.Fatalf("expected canonical column, got %q", ev2.ProviderCode)
	}
}

func TestMergeUsageBreakdownByAlias_CacheAndTTFT(t *testing.T) {
	rows := []biz.UsageBreakdownRow{
		{
			ProviderCode: "aliyun-qwen", ModelAPIID: "qwen-max",
			CallCount: 2, FailedCount: 1, InputTokens: 1000, CachedInputTokens: 600, CacheWriteTokens: 100,
			AvgTTFTMS: 200, TotalCostMicroUSD: 100,
		},
		{
			ProviderCode: "alibaba-cn", ModelAPIID: "qwen-max",
			CallCount: 3, FailedCount: 0, InputTokens: 1000, CachedInputTokens: 400, CacheWriteTokens: 50,
			AvgTTFTMS: 450, TotalCostMicroUSD: 200,
		},
	}
	out := mergeUsageBreakdownByAlias(rows)
	if len(out) != 1 {
		t.Fatalf("expected merge to 1 row, got %d", len(out))
	}
	got := out[0]
	if got.FailedCount != 1 || got.CachedInputTokens != 1000 || got.CacheWriteTokens != 150 {
		t.Fatalf("unexpected token/fail merge: %+v", got)
	}
	if got.CacheHitRate < 0.499 || got.CacheHitRate > 0.501 {
		t.Fatalf("expected cache hit rate 0.5, got %v", got.CacheHitRate)
	}
	if got.AvgTTFTMS < 349.9 || got.AvgTTFTMS > 350.1 {
		t.Fatalf("expected weighted avg ttft 350, got %v", got.AvgTTFTMS)
	}
}

func TestComputeCacheHitRate(t *testing.T) {
	if r := computeCacheHitRate(0, 0); r != 0 {
		t.Fatalf("zero input: got %v", r)
	}
	if r := computeCacheHitRate(500, 1000); r != 0.5 {
		t.Fatalf("half hit: got %v", r)
	}
	if r := computeCacheHitRate(1500, 1000); r != 1 {
		t.Fatalf("clamped hit: got %v", r)
	}
}
