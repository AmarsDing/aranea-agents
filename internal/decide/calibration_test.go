package decide

import (
	"context"
	"testing"

	"aranea-agents/internal/biz/decision"
)

func TestHarvestFromShadowRecords_GroupsAndComputesReadiness(t *testing.T) {
	t.Parallel()
	c := &syncCaptureCollector{}
	r := NewRecorder(c, nil)

	r.Emit(context.Background(), ShadowEvent{
		CorrelationID: "corr-A",
		QuestionID:    "route_mode",
		State:         map[string]any{"user_message": "按时间列出记录"},
		Incumbent: Incumbent{
			Key:    "chronological",
			Scores: map[string]float64{"chronological": 0.80, "aggregate": 0.20},
			Method: "vir",
		},
	})
	r.Emit(context.Background(), ShadowEvent{
		CorrelationID: "corr-B",
		QuestionID:    "consolidation_adjudicate",
		State:         map[string]any{"new_memory": map[string]any{"statement": "用户换到上海"}},
		Incumbent: Incumbent{
			Key:     "update",
			Scores:  map[string]float64{"update": 0.9},
			Method:  "llm_adjudicator",
			Matched: true,
		},
	})
	// Non-shadow record should be skipped cleanly.
	c.Emit(context.Background(), decision.Record{Category: decision.CategorySystemGuard})

	rows, stats := HarvestFromShadowRecords(c.recs)
	if stats.HarvestedRows != 2 || stats.SkippedRecords != 1 {
		t.Fatalf("unexpected harvest stats: %+v", stats)
	}
	if stats.CountsByQuestion["route_mode"] != 1 || stats.CountsByQuestion["consolidation_adjudicate"] != 1 {
		t.Fatalf("unexpected counts: %+v", stats.CountsByQuestion)
	}
	if stats.ReadyForGroupA["route_mode"] {
		t.Fatal("1 sample must not satisfy 500-sample kill criterion")
	}
	if !rows[0].PseudoGold || rows[0].Gold["route_mode"]["chronological"] != 0.8 {
		t.Fatalf("unexpected gold dist: %+v", rows[0])
	}
}

func TestFitBucketTemperatures_ReducesOverconfidentECE(t *testing.T) {
	t.Parallel()
	// Synthetic overconfident binary predictions: model outputs 0.99 / 0.01
	// when true accuracy is only 70% (raw ECE ≈ 0.29 > 0.15 gate).
	var samples []CalibrationSample
	for i := 0; i < 100; i++ {
		gold := "a"
		if i >= 70 {
			gold = "b"
		}
		samples = append(samples, CalibrationSample{
			QuestionType:  "choice",
			OptionCount:   2,
			Probabilities: map[string]float64{"a": 0.99, "b": 0.01},
			GoldKey:       gold,
		})
	}

	temps, reports := FitBucketTemperatures(samples)
	rep, ok := reports["choice:2"]
	if !ok {
		t.Fatalf("missing choice:2 report: %+v", reports)
	}
	if rep.RawECE < 0.20 {
		t.Fatalf("expected overconfident raw ECE >= 0.20, got %f", rep.RawECE)
	}
	if temps["choice:2"] <= 1.5 {
		t.Fatalf("expected softening temperature > 1.5, got %f", temps["choice:2"])
	}
	if rep.CalibratedECE >= rep.RawECE || !rep.PassesGate {
		t.Fatalf("temperature calibration failed to meet <=0.15 ECE gate: %+v", rep)
	}
	if rep.CalibratedNLL >= rep.RawNLL {
		t.Fatalf("calibrated NLL did not improve: %+v", rep)
	}
}
