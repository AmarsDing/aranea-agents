package decide

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// orderStubDecider answers recall_need differently per presented option order,
// so tests can model an order-sensitive (shuffle-inconsistent) decision model.
type orderStubDecider struct {
	// byFirst maps the first presented option key -> answer.
	byFirst map[string]Answer
	err     error
	delay   time.Duration
	calls   atomic.Int32
}

func (s *orderStubDecider) Decide(ctx context.Context, _ map[string]any, qs []Question) (map[string]Answer, error) {
	s.calls.Add(1)
	if s.delay > 0 {
		select {
		case <-time.After(s.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if s.err != nil {
		return nil, s.err
	}
	out := make(map[string]Answer, len(qs))
	for _, q := range qs {
		first := ""
		if len(q.OptionOrder) > 0 {
			first = q.OptionOrder[0]
		}
		out[q.ID] = s.byFirst[first]
	}
	return out, nil
}

func realAnswer(recall, conf float64) Answer {
	return Answer{
		Probabilities: map[string]float64{RecallKeyRecall: recall, RecallKeyNoRecall: 1 - recall},
		Confidence:    conf,
		Source:        AnswerSourceSystemOne,
		Calibrated:    true,
	}
}

func bothOrders(a Answer) map[string]Answer {
	return map[string]Answer{RecallKeyRecall: a, RecallKeyNoRecall: a}
}

func liveGate(dec Decider) *LiveRecallGate {
	return &LiveRecallGate{
		Enabled:             true,
		HasCalibration:      true,
		MinSkipConfidence:   DefaultRecallSkipMinConfidence,
		MinRecallConfidence: DefaultRecallKeepMinConfidence,
		Timeout:             time.Second,
		Decider:             dec,
	}
}

func TestRecallNeedQuestionRegistered(t *testing.T) {
	q, ok := QuestionDef(RecallNeedQuestionID)
	if !ok {
		t.Fatal("recall_need must be a registered question")
	}
	if q.Plane != "read" || q.Type != "choice" || len(q.Criteria) != 2 {
		t.Fatalf("unexpected recall_need def: %+v", q)
	}
	for _, k := range []string{RecallKeyRecall, RecallKeyNoRecall} {
		if q.Criteria[k] == "" {
			t.Fatalf("option %q missing rubric", k)
		}
	}
}

func TestLiveRecallGate_OffOrUncalibratedNeverCallsModel(t *testing.T) {
	stub := &orderStubDecider{byFirst: bothOrders(realAnswer(0.01, 0.97))}

	off := liveGate(stub)
	off.Enabled = false
	if dec := off.Evaluate(context.Background(), "你好"); dec.UseJEV || dec.Reason != "live_flag_off" {
		t.Fatalf("flag off must keep incumbent, got %+v", dec)
	}

	uncal := liveGate(stub)
	uncal.HasCalibration = false
	if dec := uncal.Evaluate(context.Background(), "你好"); dec.UseJEV || dec.Reason != "uncalibrated_model_blocked" {
		t.Fatalf("uncalibrated model must be blocked, got %+v", dec)
	}

	if dec := liveGate(stub).Evaluate(context.Background(), "   "); dec.UseJEV || dec.Reason != "empty_message" {
		t.Fatalf("empty message must keep incumbent, got %+v", dec)
	}
	if dec := liveGate(nil).Evaluate(context.Background(), "你好"); dec.UseJEV || dec.Reason != "decider_unavailable" {
		t.Fatalf("nil decider must keep incumbent, got %+v", dec)
	}
	if n := stub.calls.Load(); n != 0 {
		t.Fatalf("no model call expected on blocked paths, got %d", n)
	}
}

func TestLiveRecallGate_SkipNeedsHighConfidenceInBothOrders(t *testing.T) {
	// Both orders confidently say no_recall -> JEV may skip recall.
	ok := &orderStubDecider{byFirst: bothOrders(realAnswer(0.004, 0.96))}
	dec := liveGate(ok).Evaluate(context.Background(), "哈哈好的，辛苦了")
	if !dec.UseJEV || dec.Recall || dec.Key != RecallKeyNoRecall {
		t.Fatalf("expected confident skip, got %+v", dec)
	}
	if dec.Answer == nil || dec.Confidence < DefaultRecallSkipMinConfidence {
		t.Fatalf("decision must carry the primary answer and floor-passing confidence: %+v", dec)
	}
	if n := ok.calls.Load(); n != 2 {
		t.Fatalf("both option orders must be asked, got %d calls", n)
	}

	// One order is only moderately confident -> incumbent keeps control.
	weak := &orderStubDecider{byFirst: map[string]Answer{
		RecallKeyRecall:   realAnswer(0.004, 0.96),
		RecallKeyNoRecall: realAnswer(0.05, 0.71),
	}}
	if dec := liveGate(weak).Evaluate(context.Background(), "法国的首都是哪里"); dec.UseJEV || dec.Reason != "below_confidence_floor" {
		t.Fatalf("weak order must fail open, got %+v", dec)
	}
}

func TestLiveRecallGate_ShuffleDisagreementFailsOpen(t *testing.T) {
	flip := &orderStubDecider{byFirst: map[string]Answer{
		RecallKeyRecall:   realAnswer(0.99, 0.93),
		RecallKeyNoRecall: realAnswer(0.01, 0.93),
	}}
	dec := liveGate(flip).Evaluate(context.Background(), "张三是谁")
	if dec.UseJEV || dec.Reason != "shuffle_disagreement" {
		t.Fatalf("order-dependent verdict must fail open, got %+v", dec)
	}
}

func TestLiveRecallGate_RecallDirectionUsesLowerFloor(t *testing.T) {
	// 0.80 is below the skip floor (0.90) but above the keep-recall floor (0.78).
	stub := &orderStubDecider{byFirst: bothOrders(realAnswer(0.97, 0.80))}
	dec := liveGate(stub).Evaluate(context.Background(), "按老规矩出一份周报")
	if !dec.UseJEV || !dec.Recall {
		t.Fatalf("expected recall takeover at lower floor, got %+v", dec)
	}

	low := &orderStubDecider{byFirst: bothOrders(realAnswer(0.90, 0.53))}
	if dec := liveGate(low).Evaluate(context.Background(), "按老规矩出一份周报"); dec.UseJEV || dec.Reason != "below_confidence_floor" {
		t.Fatalf("expected fail open below recall floor, got %+v", dec)
	}
}

func TestLiveRecallGate_RejectsSyntheticOrInflatedConfidence(t *testing.T) {
	// Lettered chat fallback fabricates a 0.95 one-hot; it is not a probability.
	lettered := Answer{
		Probabilities: map[string]float64{RecallKeyNoRecall: 0.95, RecallKeyRecall: 0.05},
		Confidence:    0.95,
		Source:        AnswerSourceLettered,
	}
	if dec := liveGate(&orderStubDecider{byFirst: bothOrders(lettered)}).Evaluate(context.Background(), "你好"); dec.UseJEV || dec.Reason != "no_real_probabilities" {
		t.Fatalf("lettered fallback must never drive a live decision, got %+v", dec)
	}

	// Reported confidence above the winning probability is clamped.
	inflated := Answer{
		Probabilities: map[string]float64{RecallKeyNoRecall: 0.60, RecallKeyRecall: 0.40},
		Confidence:    0.99,
		Source:        AnswerSourceSystemOne,
	}
	if dec := liveGate(&orderStubDecider{byFirst: bothOrders(inflated)}).Evaluate(context.Background(), "你好"); dec.UseJEV || dec.Reason != "below_confidence_floor" {
		t.Fatalf("inflated confidence must be clamped to winning probability, got %+v", dec)
	}

	unknown := Answer{
		Probabilities: map[string]float64{"purge": 0.99, RecallKeyRecall: 0.01},
		Confidence:    0.99,
		Source:        AnswerSourceSystemOne,
	}
	if dec := liveGate(&orderStubDecider{byFirst: bothOrders(unknown)}).Evaluate(context.Background(), "你好"); dec.UseJEV || dec.Reason != "unknown_option" {
		t.Fatalf("unknown option key must fail open, got %+v", dec)
	}
}

func TestLiveRecallGate_ErrorAndTimeoutFailOpen(t *testing.T) {
	failing := &orderStubDecider{err: errors.New("boom")}
	if dec := liveGate(failing).Evaluate(context.Background(), "你好"); dec.UseJEV || dec.Reason != "decider_error" {
		t.Fatalf("decider error must fail open, got %+v", dec)
	}

	slow := &orderStubDecider{byFirst: bothOrders(realAnswer(0.004, 0.96)), delay: 300 * time.Millisecond}
	g := liveGate(slow)
	g.Timeout = 40 * time.Millisecond
	start := time.Now()
	dec := g.Evaluate(context.Background(), "你好")
	if dec.UseJEV || dec.Reason != "decider_timeout" {
		t.Fatalf("slow decider must fail open with timeout, got %+v", dec)
	}
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("gate must not wait past its budget, waited %s", elapsed)
	}
}

func TestNewLiveRecallGateFromEnv_RequiresPerQuestionCalibration(t *testing.T) {
	stub := &orderStubDecider{}

	t.Setenv(EnvJEVLiveRecallGate, "on")
	t.Setenv(envJEVEpoch, "gen-a")
	t.Setenv(envJEVTempsJSON, `{"epoch":"gen-a","temperatures":{"choice:2":1.3}}`)
	if g := NewLiveRecallGateFromEnv(stub); !g.Enabled || g.HasCalibration {
		t.Fatalf("bucket-only temperature must not count as recall_need calibration: %+v", g)
	}

	t.Setenv(envJEVTempsJSON, `{"epoch":"gen-a","temperatures":{"q:recall_need":1.8}}`)
	g := NewLiveRecallGateFromEnv(stub)
	if !g.Enabled || !g.HasCalibration {
		t.Fatalf("per-question temperature must enable the gate: %+v", g)
	}
	if g.MinSkipConfidence != DefaultRecallSkipMinConfidence || g.MinRecallConfidence != DefaultRecallKeepMinConfidence {
		t.Fatalf("unexpected default floors: %+v", g)
	}

	t.Setenv(EnvJEVLiveRecallGate, "")
	if g := NewLiveRecallGateFromEnv(stub); g.Enabled {
		t.Fatalf("gate must default to off: %+v", g)
	}
}

func TestLiveRecallGate_BreakerOpensAfterConsecutiveFailures(t *testing.T) {
	failing := &orderStubDecider{err: errors.New("host down")}
	g := liveGate(failing)
	for i := 0; i < recallGateBreakerThreshold; i++ {
		if dec := g.Evaluate(context.Background(), "你好"); dec.Reason != "decider_error" {
			t.Fatalf("attempt %d: want decider_error, got %+v", i, dec)
		}
	}
	before := failing.calls.Load()
	if dec := g.Evaluate(context.Background(), "你好"); dec.UseJEV || dec.Reason != "breaker_open" {
		t.Fatalf("breaker must open after %d failures, got %+v", recallGateBreakerThreshold, dec)
	}
	if failing.calls.Load() != before {
		t.Fatal("an open breaker must not call the model")
	}
	// After the cooldown the gate tries again.
	g.breakerMu.Lock()
	g.breakerOpen = time.Now().Add(-time.Second)
	g.breakerMu.Unlock()
	if dec := g.Evaluate(context.Background(), "你好"); dec.Reason != "decider_error" {
		t.Fatalf("half-open retry expected, got %+v", dec)
	}
}

func TestLiveRecallGate_UncalibratedAnswersFailOpen(t *testing.T) {
	raw := realAnswer(0.004, 0.96)
	raw.Calibrated = false
	stub := &orderStubDecider{byFirst: bothOrders(raw)}
	dec := liveGate(stub).Evaluate(context.Background(), "哈哈好的，辛苦了")
	if dec.UseJEV || dec.Reason != "uncalibrated_answer" {
		t.Fatalf("answers without a bound temperature must not decide, got %+v", dec)
	}
	if dec.Answer == nil || dec.Reversed == nil {
		t.Fatalf("both answers must be kept for the shadow record: %+v", dec)
	}
}

func TestLiveMonitor_TripsOnFlipsAndStaysOff(t *testing.T) {
	m := &LiveMonitor{}
	for i := 0; i < liveMonitorMinEvents-1; i++ {
		if now, _ := m.Record(true, false); now {
			t.Fatal("must not trip before the minimum window")
		}
	}
	now, reason := m.Record(true, false)
	if !now || reason != "shuffle_disagreement_rate" || !m.Tripped() {
		t.Fatalf("all-flip window must trip, got now=%v reason=%q", now, reason)
	}
	if again, _ := m.Record(false, false); again {
		t.Fatal("trip is reported once")
	}

	fails := &LiveMonitor{}
	for i := 0; i < liveMonitorMinEvents; i++ {
		fails.Record(false, i%3 == 0) // 34% failures
	}
	if !fails.Tripped() {
		t.Fatal("a 1-in-3 failure rate must trip")
	}
	healthy := &LiveMonitor{}
	for i := 0; i < 300; i++ {
		healthy.Record(i%20 == 0, i%25 == 0)
	}
	if healthy.Tripped() {
		t.Fatal("low flip and failure rates must not trip")
	}
}

func TestLiveRecallGate_MonitorSwitchesGateOff(t *testing.T) {
	flip := &orderStubDecider{byFirst: map[string]Answer{
		RecallKeyRecall:   realAnswer(0.99, 0.93),
		RecallKeyNoRecall: realAnswer(0.01, 0.93),
	}}
	g := liveGate(flip)
	g.Monitor = &LiveMonitor{}
	var tripped string
	g.OnTrip = func(r string) { tripped = r }
	for i := 0; i < liveMonitorMinEvents; i++ {
		g.Evaluate(context.Background(), "张三是谁")
	}
	if tripped == "" {
		t.Fatal("persistent order flips must trip the monitor")
	}
	before := flip.calls.Load()
	if dec := g.Evaluate(context.Background(), "张三是谁"); dec.Reason != "monitor_tripped" || flip.calls.Load() != before {
		t.Fatalf("a tripped gate must not call the model: %+v", dec)
	}
}
