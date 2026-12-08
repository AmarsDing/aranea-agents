package biz

import (
	"context"
	"strings"
	"testing"
	"time"
)

type stubCompositeAnalyticStore struct {
	rows []CompositeRecallStoreRow
}

func (s stubCompositeAnalyticStore) CompositeSearchMemories(_ context.Context, _, _, _, _ string, _ int32) ([]CompositeRecallStoreRow, error) {
	return s.rows, nil
}

func TestCompositeRecallAppendsADAMMAnalyticComparisonCue(t *testing.T) {
	t1 := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	meta1 := MergeFactMetadataJSON("", FactMetadataEnvelope{
		SchemaVersion: 1,
		Modality:      MemoryModalityImage,
		Domain:        MemoryDomainMultimodal,
		Observations:  ExtractAnalyticObservations("CPU Usage: 40%\nP95 Latency: 120ms", "art-1", t1),
	})
	meta2 := MergeFactMetadataJSON("", FactMetadataEnvelope{
		SchemaVersion: 1,
		Modality:      MemoryModalityImage,
		Domain:        MemoryDomainMultimodal,
		Observations:  ExtractAnalyticObservations("CPU Usage: 60%\nP95 Latency: 90ms", "art-2", t2),
	})

	store := stubCompositeAnalyticStore{
		rows: []CompositeRecallStoreRow{
			{Layer: "L3", FactID: "f1", Statement: "Nov 20 dashboard snapshot", Score: 0.90, FactKind: FactKindVisualObs, MetadataJSON: meta1},
			{Layer: "L3", FactID: "f2", Statement: "Dec 1 dashboard snapshot", Score: 0.88, FactKind: FactKindVisualObs, MetadataJSON: meta2},
		},
	}
	uc := NewMemoryCompositeRecallUsecase(store)

	// 1. Analytic/comparison query (CJK + EN) appends structured ADAMM comparison cue.
	for _, q := range []string{"CPU和延迟有什么变化对比？", "compare CPU trend"} {
		hits, err := uc.RecallComposite(context.Background(), CompositeRecallQuery{
			AgentID: "agent-1",
			Query:   q,
			Limit:   8,
		})
		if err != nil {
			t.Fatalf("RecallComposite(%q) failed: %v", q, err)
		}
		if len(hits) != 3 {
			t.Fatalf("RecallComposite(%q): expected 3 hits (2 facts + 1 analytic cue), got %d: %+v", q, len(hits), hits)
		}
		cue := hits[2]
		if cue.FactKind != "analytic_comparison" ||
			!strings.Contains(cue.Line, "[analytic_comparison]") ||
			!strings.Contains(cue.Line, "cpu usage: 40% -> 60%") ||
			!strings.Contains(cue.Line, "p95 latency: 120ms -> 90ms") {
			t.Fatalf("unexpected analytic cue for %q: %+v", q, cue)
		}
	}

	// 2. Non-analytic query must NOT append spurious analytic comparison cue.
	plainHits, err := uc.RecallComposite(context.Background(), CompositeRecallQuery{
		AgentID: "agent-1",
		Query:   "where is the dashboard hosted?",
		Limit:   8,
	})
	if err != nil {
		t.Fatalf("plain RecallComposite failed: %v", err)
	}
	if len(plainHits) != 2 {
		t.Fatalf("expected 2 hits without analytic cue for non-comparison query, got %d: %+v", len(plainHits), plainHits)
	}
}
