package fleet

import (
	"testing"
	"time"
)

func TestEvaluateWindowPaceAndRanking(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	week := 7 * 24 * time.Hour

	// 50% elapsed, 80% used -> projected 160% -> fast
	fast := EvaluateWindowPace(QuotaWindow{
		Label: "7d", UsedPercent: 80, WindowLength: week, ResetsAt: now.Add(week / 2),
	}, now)
	if fast.Verdict != VerdictFast || fast.ProjectedDepleteAt == nil || fast.ElapsedPercent != 50 {
		t.Fatalf("expected fast verdict with deplete estimate, got %+v", fast)
	}

	// 80% elapsed (<25% time left), 40% used -> projected 50% <= 75% -> underused
	under := EvaluateWindowPace(QuotaWindow{
		Label: "7d", UsedPercent: 40, WindowLength: week, ResetsAt: now.Add(week / 5),
	}, now)
	if under.Verdict != VerdictUnderused {
		t.Fatalf("expected underused verdict, got %+v", under)
	}

	// Exhausted at 50% elapsed must report real ElapsedPercent=50, not hardcoded 100.
	exh := EvaluateWindowPace(QuotaWindow{
		Label: "7d", UsedPercent: 100, WindowLength: week, ResetsAt: now.Add(week / 2),
	}, now)
	if exh.Verdict != VerdictExhausted || exh.ElapsedPercent != 50 {
		t.Fatalf("expected exhausted with elapsed=50, got %+v", exh)
	}

	ranked := RankAgentsByQuota([]AgentQuotaSnapshot{
		{AgentID: "a-exhausted", Window: QuotaWindow{UsedPercent: 100, WindowLength: week, ResetsAt: now.Add(2 * time.Hour)}},
		{AgentID: "a-fast", Window: QuotaWindow{UsedPercent: 80, WindowLength: week, ResetsAt: now.Add(week / 2)}},
		{AgentID: "a-under", Window: QuotaWindow{UsedPercent: 40, WindowLength: week, ResetsAt: now.Add(week / 5)}},
		{AgentID: "a-track", Window: QuotaWindow{UsedPercent: 45, WindowLength: week, ResetsAt: now.Add(week / 2)}},
	}, now)
	if ranked[0].AgentID != "a-under" || ranked[1].AgentID != "a-track" || ranked[2].AgentID != "a-fast" || ranked[3].AgentID != "a-exhausted" {
		t.Fatalf("unexpected ranking order: %+v", ranked)
	}
}

func TestSmallModelSavingsLedger(t *testing.T) {
	ledger := NewSmallModelSavingsLedger()
	rec := ledger.Record(SmallModelJob{
		ID: "j1", Purpose: "routing", SmallModel: "jev-mini", MainModel: "opus",
		InputTokens: 2000, OutputTokens: 100, MainContextTokens: 100_000,
		SmallCostMicroUSD: 50, MainEquivCostMicroUSD: 1200,
	}, 1_500_000, true) // 1.5 USD / 1M cache read -> 100k tokens saves 150,000 micro-USD
	if rec.ContextSavedMicroUSD != 150_000 || rec.TotalSavedMicroUSD != 151_150 {
		t.Fatalf("unexpected savings calculation: %+v", rec)
	}
	sum := ledger.Summary()
	if sum.JobCount != 1 || sum.TotalSavedMicroUSD != 151_150 || sum.ByPurposeMicroUSD["routing"] != 151_150 {
		t.Fatalf("unexpected summary: %+v", sum)
	}
}
