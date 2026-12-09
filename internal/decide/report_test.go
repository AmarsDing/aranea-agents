package decide

import (
	"testing"

	"aranea-agents/internal/biz/decision"
)

func shadowRecord(corr, q, inc string, primary, reversed *Answer, createdAt string) decision.Record {
	sh := map[string]any{
		"correlation_id": corr,
		"question":       q,
		"incumbent":      Incumbent{Key: inc, Method: "rule"},
		"live":           map[string]any{"source": "rule", "reason": "live_gate_inactive"},
	}
	if primary != nil {
		sh["jev"] = *primary
	}
	if reversed != nil {
		sh["jev_reversed"] = *reversed
	}
	return decision.Record{Category: decision.CategoryMemoryShadow, CreatedAt: createdAt, Metadata: map[string]any{"shadow": sh}}
}

func TestBuildShadowReport_AgreementShuffleAndOutcomes(t *testing.T) {
	noRecall := &Answer{Probabilities: map[string]float64{"recall": 0.1, "no_recall": 0.9}, Source: AnswerSourceSystemOne, LatencyMS: 30, Epoch: "gen-a"}
	recall := &Answer{Probabilities: map[string]float64{"recall": 0.8, "no_recall": 0.2}, Source: AnswerSourceSystemOne, LatencyMS: 50, Epoch: "gen-a"}
	recs := []decision.Record{
		shadowRecord("a", RecallNeedQuestionID, "recall", noRecall, noRecall, "2026-12-08T01:00:00Z"),
		shadowRecord("b", RecallNeedQuestionID, "recall", recall, noRecall, "2026-12-08T02:00:00Z"),
		shadowRecord("c", RecallNeedQuestionID, "no_recall", noRecall, nil, "2026-12-09T02:00:00Z"),
		shadowRecord("d", RecallNeedQuestionID, "recall", nil, nil, "2026-12-09T03:00:00Z"),
		{Category: decision.CategoryJEVOutcome, CreatedAt: "2026-12-09T04:00:00Z", Metadata: map[string]any{"outcome": map[string]any{"kind": OutcomeMemoryUse, "correlation_ids": []string{"b", "zzz"}}}},
		{Category: decision.CategorySystemGuard},
	}
	rep := BuildShadowReport(recs)
	if rep.TotalRecords != 6 || rep.ShadowRecords != 4 || rep.OutcomeRecords != 1 {
		t.Fatalf("counts: %+v", rep)
	}
	q := rep.Questions[RecallNeedQuestionID]
	if q == nil || q.Records != 4 || q.WithModel != 3 || q.WithBothOrders != 2 {
		t.Fatalf("question counts: %+v", q)
	}
	// a: no_recall vs recall (disagree); b: recall vs recall (agree); c: no_recall vs no_recall (agree).
	if q.AgreeWithIncumbent == nil || *q.AgreeWithIncumbent != 0.667 {
		t.Fatalf("agreement = %v", q.AgreeWithIncumbent)
	}
	// a: consistent; b: flips under reordering.
	if q.ShuffleAgreement == nil || *q.ShuffleAgreement != 0.5 {
		t.Fatalf("shuffle agreement = %v", q.ShuffleAgreement)
	}
	if q.WithOutcome != 1 || q.LiveReasons["live_gate_inactive"] != 4 || q.Epochs["gen-a"] != 3 {
		t.Fatalf("outcome/live/epoch: %+v", q)
	}
	if q.LatencyP50MS != 30 || q.LatencyP95MS != 50 {
		t.Fatalf("latency p50=%d p95=%d", q.LatencyP50MS, q.LatencyP95MS)
	}
	none := BuildShadowReport([]decision.Record{shadowRecord("x", RecallNeedQuestionID, "", nil, nil, "")}).Questions[RecallNeedQuestionID]
	if none.AgreeWithIncumbent != nil || none.ShuffleAgreement != nil {
		t.Fatalf("ratios without data must be nil: %+v", none)
	}
	if rep.Days["2026-12-08"].Shadow != 2 || rep.Days["2026-12-09"].Outcomes != 1 {
		t.Fatalf("days: %+v %+v", rep.Days["2026-12-08"], rep.Days["2026-12-09"])
	}
}
