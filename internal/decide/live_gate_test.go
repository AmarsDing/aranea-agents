package decide

import (
	"context"
	"testing"
)

type stubLiveDecider struct {
	ans Answer
}

func (s stubLiveDecider) Decide(_ context.Context, _ map[string]any, qs []Question) (map[string]Answer, error) {
	out := make(map[string]Answer, len(qs))
	for _, q := range qs {
		out[q.ID] = s.ans
	}
	return out, nil
}

func TestLiveAdjudicationGate_SafetyInvariants(t *testing.T) {
	cand := AdjudicationCandidateSlot{Statement: "用户搬到了上海", FactKind: "profile"}
	nbs := []AdjudicationNeighborSlot{{Ordinal: 0, Statement: "用户住在杭州", FactKind: "profile", Score: 0.86}}

	// 1. Uncalibrated model is blocked even if live flag is on.
	gUncal := &LiveAdjudicationGate{
		Enabled:        true,
		HasCalibration: false,
		Decider:        stubLiveDecider{ans: Answer{Probabilities: map[string]float64{"update": 0.95, "add": 0.05}, Confidence: 0.95, Calibrated: true}},
	}
	if dec := gUncal.Evaluate(context.Background(), cand, nbs, false); dec.UseJEV || dec.Reason != "uncalibrated_model_blocked" {
		t.Fatalf("expected uncalibrated model blocked, got %+v", dec)
	}

	// 2. Single-question DELETE is NEVER allowed autonomously (P11-②).
	gDel := &LiveAdjudicationGate{
		Enabled:        true,
		HasCalibration: true,
		MinConfidence:  0.78,
		Decider:        stubLiveDecider{ans: Answer{Probabilities: map[string]float64{"delete": 0.96, "noop": 0.04}, Confidence: 0.96, Calibrated: true}},
	}
	if dec := gDel.Evaluate(context.Background(), cand, nbs, false); dec.UseJEV || dec.Reason != "delete_requires_dual_evidence" {
		t.Fatalf("expected single-evidence delete blocked, got %+v", dec)
	}
	if dec := gDel.Evaluate(context.Background(), cand, nbs, true); !dec.UseJEV || dec.Operation != "delete" {
		t.Fatalf("expected dual-evidence corroborated delete allowed, got %+v", dec)
	}

	// 3. Low-confidence verdict fails open to incumbent LLM.
	gLow := &LiveAdjudicationGate{
		Enabled:        true,
		HasCalibration: true,
		MinConfidence:  0.78,
		Decider:        stubLiveDecider{ans: Answer{Probabilities: map[string]float64{"update": 0.62, "add": 0.38}, Confidence: 0.62, Calibrated: true}},
	}
	if dec := gLow.Evaluate(context.Background(), cand, nbs, false); dec.UseJEV || dec.Reason != "below_confidence_floor" {
		t.Fatalf("expected low confidence to fail-open, got %+v", dec)
	}

	// 4. Calibrated high-confidence UPDATE approved.
	gOK := &LiveAdjudicationGate{
		Enabled:        true,
		HasCalibration: true,
		MinConfidence:  0.78,
		Decider:        stubLiveDecider{ans: Answer{Probabilities: map[string]float64{"update": 0.91, "add": 0.09}, Confidence: 0.91, Calibrated: true}},
	}
	if dec := gOK.Evaluate(context.Background(), cand, nbs, false); !dec.UseJEV || dec.Operation != "update" {
		t.Fatalf("expected calibrated high-confidence update approved, got %+v", dec)
	}

	// 5. Unknown operation key or inflated confidence > winProb is rejected.
	gBadOp := &LiveAdjudicationGate{
		Enabled:        true,
		HasCalibration: true,
		MinConfidence:  0.78,
		Decider:        stubLiveDecider{ans: Answer{Probabilities: map[string]float64{"purge_all": 0.99}, Confidence: 0.99, Calibrated: true}},
	}
	if dec := gBadOp.Evaluate(context.Background(), cand, nbs, false); dec.UseJEV || dec.Reason != "unknown_operation" {
		t.Fatalf("expected unknown operation blocked, got %+v", dec)
	}
	gInflated := &LiveAdjudicationGate{
		Enabled:        true,
		HasCalibration: true,
		MinConfidence:  0.78,
		Decider:        stubLiveDecider{ans: Answer{Probabilities: map[string]float64{"update": 0.55, "add": 0.45}, Confidence: 0.95, Calibrated: true}},
	}
	if dec := gInflated.Evaluate(context.Background(), cand, nbs, false); dec.UseJEV || dec.Reason != "below_confidence_floor" {
		t.Fatalf("expected inflated confidence clamped to winProb and blocked, got %+v", dec)
	}

	// 6. Lettered-chat fallback (synthetic 0.95 one-hot) never takes a live write.
	gLettered := &LiveAdjudicationGate{
		Enabled:        true,
		HasCalibration: true,
		MinConfidence:  0.78,
		Decider: stubLiveDecider{ans: Answer{
			Probabilities: map[string]float64{"update": 0.95, "add": 0.05},
			Confidence:    0.95,
			Source:        AnswerSourceLettered,
		}},
	}
	if dec := gLettered.Evaluate(context.Background(), cand, nbs, false); dec.UseJEV || dec.Reason != "no_real_probabilities" {
		t.Fatalf("expected lettered fallback blocked, got %+v", dec)
	}

	// 7. A confident answer that no bound temperature was applied to stays blocked.
	gRaw := &LiveAdjudicationGate{
		Enabled:        true,
		HasCalibration: true,
		MinConfidence:  0.78,
		Decider:        stubLiveDecider{ans: Answer{Probabilities: map[string]float64{"update": 0.97, "add": 0.03}, Confidence: 0.97, Source: AnswerSourceSystemOne}},
	}
	if dec := gRaw.Evaluate(context.Background(), cand, nbs, false); dec.UseJEV || dec.Reason != "uncalibrated_answer" {
		t.Fatalf("expected uncalibrated answer blocked, got %+v", dec)
	}
}

func TestNewLiveAdjudicationGateFromEnv_NeedsOwnBoundTemperature(t *testing.T) {
	t.Setenv(EnvJEVLiveAdjudicate, "on")
	t.Setenv(envJEVEpoch, "gen-a")
	// A temperature file written for recall_need must not unlock write adjudication.
	t.Setenv(envJEVTempsJSON, `{"epoch":"gen-a","temperatures":{"q:recall_need":2.0}}`)
	if g := NewLiveAdjudicationGateFromEnv(stubLiveDecider{}); !g.Enabled || g.HasCalibration {
		t.Fatalf("another question's temperature must not count: %+v", g)
	}
	t.Setenv(envJEVTempsJSON, `{"epoch":"gen-a","temperatures":{"q:consolidation_adjudicate":2.0}}`)
	if g := NewLiveAdjudicationGateFromEnv(stubLiveDecider{}); !g.HasCalibration {
		t.Fatalf("own bound temperature must count: %+v", g)
	}
}
