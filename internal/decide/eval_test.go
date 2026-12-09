package decide

import (
	"fmt"
	"strings"
	"testing"
)

func TestEvaluateQuestions_SplitsFitsAndJudges(t *testing.T) {
	var ss []EvalSample
	for i := 0; i < 400; i++ {
		gold := "time_order"
		if i%2 == 0 {
			gold = "no_time_order"
		}
		other := "no_time_order"
		if gold == "no_time_order" {
			other = "time_order"
		}
		// A confident, order-stable model that is right 90% of the time.
		pred := gold
		if i%10 == 0 {
			pred = other
		}
		pp := map[string]float64{pred: 0.93, map[bool]string{true: "time_order", false: "no_time_order"}[pred != "time_order"]: 0.07}
		ss = append(ss, EvalSample{RowID: fmt.Sprintf("r%d", i), QuestionID: QRouteTime, Gold: gold, Incumbent: "no_time_order",
			Primary: pp, Reversed: pp, LatencyMS: 30})
	}
	reps := EvaluateQuestions(ss)
	if len(reps) != 1 {
		t.Fatalf("one base question expected, got %d", len(reps))
	}
	r := reps[0]
	if r.Samples+r.FitSamples != 400 || r.Samples == 0 || r.FitSamples == 0 {
		t.Fatalf("split: eval=%d fit=%d", r.Samples, r.FitSamples)
	}
	if r.ModelAccuracy < 0.85 || r.ShuffleAgreement != 1 {
		t.Fatalf("metrics: %+v", r)
	}
	if r.IncumbentAccuracy == nil || *r.IncumbentAccuracy > 0.6 {
		t.Fatalf("incumbent accuracy: %+v", r.IncumbentAccuracy)
	}
	for _, b := range r.Blockers {
		if b == "accuracy_not_above_baseline_plus_5pp" || b == "shuffle_agreement_below_0.95" {
			t.Fatalf("a strong stable model must not hit %s: %+v", b, r)
		}
	}
	if !strings.Contains(strings.Join(r.Blockers, ","), "samples_below_500") {
		t.Fatalf("~200 eval samples must be flagged as too few: %v", r.Blockers)
	}
}

func TestEvaluateQuestions_OrderFlipsAreNeverCovered(t *testing.T) {
	var ss []EvalSample
	for i := 0; i < 50; i++ {
		ss = append(ss, EvalSample{RowID: fmt.Sprintf("r%d", i), QuestionID: InstanceID(QEvidenceRelevant, i%3), Gold: "relevant",
			Primary:  map[string]float64{"relevant": 0.99, "off_topic": 0.01},
			Reversed: map[string]float64{"relevant": 0.01, "off_topic": 0.99}})
	}
	r := EvaluateQuestions(ss)[0]
	if r.Question != QEvidenceRelevant || r.Coverage != 0 || r.ShuffleAgreement != 0 {
		t.Fatalf("order-dependent answers must never be taken over: %+v", r)
	}
	if r.ConfidenceAUROC != -1 && r.ConfidenceAUROC >= 0.75 {
		t.Fatalf("auroc: %v", r.ConfidenceAUROC)
	}
}

func TestApplyVariant(t *testing.T) {
	q, _ := QuestionDef(InstanceID(QEvidenceRelevant, 2))
	v := QuestionVariant{
		Instructions: "记忆 `candidate_{i}` 对回答有用吗？",
		Criteria:     map[string]string{"relevant": "有用", "off_topic": "无关"},
	}
	got := ApplyVariant(q, v)
	if got.Instructions != "记忆 `candidate_2` 对回答有用吗？" || got.Criteria["relevant"] != "有用" {
		t.Fatalf("variant not applied: %+v", got)
	}
	bad := ApplyVariant(q, QuestionVariant{Criteria: map[string]string{"yes": "a", "no": "b"}})
	if bad.Criteria["relevant"] == "" {
		t.Fatal("criteria with different keys must be ignored")
	}
}
