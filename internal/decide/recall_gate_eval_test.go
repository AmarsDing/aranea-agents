package decide

import (
	"math"
	"testing"
)

func probs(recall float64) map[string]float64 {
	return map[string]float64{RecallKeyRecall: recall, RecallKeyNoRecall: 1 - recall}
}

func TestAUROC(t *testing.T) {
	// Perfect separation, perfect inversion, and ties.
	if got := AUROC([]float64{0.9, 0.8, 0.2, 0.1}, []bool{true, true, false, false}); math.Abs(got-1) > 1e-9 {
		t.Fatalf("perfect separation AUROC = %v", got)
	}
	if got := AUROC([]float64{0.1, 0.2, 0.8, 0.9}, []bool{true, true, false, false}); math.Abs(got) > 1e-9 {
		t.Fatalf("inverted AUROC = %v", got)
	}
	if got := AUROC([]float64{0.5, 0.5, 0.5, 0.5}, []bool{true, false, true, false}); math.Abs(got-0.5) > 1e-9 {
		t.Fatalf("all-tied AUROC = %v", got)
	}
	// One class only: undefined, reported as NaN.
	if got := AUROC([]float64{0.5, 0.6}, []bool{true, true}); !math.IsNaN(got) {
		t.Fatalf("single-class AUROC must be NaN, got %v", got)
	}
}

func TestEvaluateRecallGate_PolicyNeverWorseThanIncumbentWhenModelAgrees(t *testing.T) {
	samples := []RecallGateSample{
		// Rule misses a chit-chat variant; model is confident and consistent -> helpful skip.
		{ID: "1", GoldKey: RecallKeyNoRecall, IncumbentSkip: false, Primary: probs(0.001), Reversed: probs(0.002), LatencyMS: 30},
		// Rule wrongly skips a personal question; model confidently recalls -> helpful recall.
		{ID: "2", GoldKey: RecallKeyRecall, IncumbentSkip: true, Primary: probs(0.995), Reversed: probs(0.99), LatencyMS: 35},
		// Both right; model also confident.
		{ID: "3", GoldKey: RecallKeyRecall, IncumbentSkip: false, Primary: probs(0.999), Reversed: probs(0.998), LatencyMS: 40},
		// Model unsure -> incumbent kept (and incumbent is right).
		{ID: "4", GoldKey: RecallKeyRecall, IncumbentSkip: false, Primary: probs(0.6), Reversed: probs(0.55), LatencyMS: 45},
	}
	rep := EvaluateRecallGate(samples, 1.0, DefaultRecallGateThresholds())
	if rep.Samples != 4 || rep.GoldRecall != 3 || rep.GoldNoRecall != 1 {
		t.Fatalf("counts wrong: %+v", rep)
	}
	if math.Abs(rep.IncumbentAccuracy-0.5) > 1e-9 {
		t.Fatalf("incumbent accuracy = %v, want 0.5", rep.IncumbentAccuracy)
	}
	if math.Abs(rep.PolicyAccuracy-1.0) > 1e-9 {
		t.Fatalf("policy accuracy = %v, want 1.0", rep.PolicyAccuracy)
	}
	if rep.HelpfulOverrides != 2 || rep.HarmfulOverrides != 0 || rep.FalseSkipsByModel != 0 {
		t.Fatalf("override accounting wrong: %+v", rep)
	}
	if math.Abs(rep.Coverage-0.75) > 1e-9 || math.Abs(rep.TakeoverPrecision-1.0) > 1e-9 {
		t.Fatalf("coverage/precision wrong: %+v", rep)
	}
	if math.Abs(rep.ShuffleAgreement-1.0) > 1e-9 {
		t.Fatalf("shuffle agreement = %v", rep.ShuffleAgreement)
	}
}

func TestEvaluateRecallGate_CountsHarmfulFalseSkipAndBlocksLive(t *testing.T) {
	samples := []RecallGateSample{
		// Model confidently skips a turn that needed memory, in both orders: the
		// one failure mode that loses information.
		{ID: "bad", GoldKey: RecallKeyRecall, IncumbentSkip: false, Primary: probs(0.001), Reversed: probs(0.001), LatencyMS: 30},
		// Order-dependent verdict -> not taken over, counted against agreement.
		{ID: "flip", GoldKey: RecallKeyRecall, IncumbentSkip: false, Primary: probs(0.99), Reversed: probs(0.01), LatencyMS: 30},
	}
	rep := EvaluateRecallGate(samples, 1.0, DefaultRecallGateThresholds())
	if rep.FalseSkipsByModel != 1 || rep.HarmfulOverrides != 1 {
		t.Fatalf("false skip must be counted: %+v", rep)
	}
	if math.Abs(rep.ShuffleAgreement-0.5) > 1e-9 {
		t.Fatalf("shuffle agreement = %v, want 0.5", rep.ShuffleAgreement)
	}
	if rep.ReadyForLive {
		t.Fatalf("a model that falsely skips must not be ready for live: %+v", rep)
	}
	found := map[string]bool{}
	for _, b := range rep.Blockers {
		found[b] = true
	}
	for _, want := range []string{"false_skips_by_model", "shuffle_agreement_below_0.95", "samples_below_500"} {
		if !found[want] {
			t.Fatalf("blocker %q missing from %v", want, rep.Blockers)
		}
	}
}

func TestEvaluateRecallGate_TemperatureSoftensOverconfidence(t *testing.T) {
	// Overconfident and wrong half the time: raising T must lower takeover
	// coverage (fewer samples clear the floors).
	var samples []RecallGateSample
	for i := 0; i < 40; i++ {
		gold := RecallKeyRecall
		if i%2 == 0 {
			gold = RecallKeyNoRecall
		}
		samples = append(samples, RecallGateSample{GoldKey: gold, IncumbentSkip: false, Primary: probs(0.002), Reversed: probs(0.002), LatencyMS: 20})
	}
	raw := EvaluateRecallGate(samples, 1.0, DefaultRecallGateThresholds())
	soft := EvaluateRecallGate(samples, 4.0, DefaultRecallGateThresholds())
	if raw.Coverage <= soft.Coverage {
		t.Fatalf("higher temperature must reduce takeover coverage: raw=%v soft=%v", raw.Coverage, soft.Coverage)
	}
	if soft.FalseSkipsByModel != 0 {
		t.Fatalf("softened model must stop taking over: %+v", soft)
	}
}

func TestFitRecallTemperature(t *testing.T) {
	// Half the confident answers are wrong -> fitted T must be well above 1.
	var samples []RecallGateSample
	for i := 0; i < 60; i++ {
		gold := RecallKeyNoRecall
		if i%2 == 0 {
			gold = RecallKeyRecall
		}
		samples = append(samples, RecallGateSample{GoldKey: gold, Primary: probs(0.03), Reversed: probs(0.03)})
	}
	if temp := FitRecallTemperature(samples); temp < 2 {
		t.Fatalf("overconfident model must get T >> 1, got %v", temp)
	}
	if temp := FitRecallTemperature(nil); temp != 1 {
		t.Fatalf("no samples -> T=1, got %v", temp)
	}
}
