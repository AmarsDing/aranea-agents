package decide

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"aranea-agents/pkg/loggateway"
)

const (
	// RecallNeedQuestionID is the binary "does this turn need long-term
	// memory" question asked by LiveRecallGate.
	RecallNeedQuestionID = "recall_need"
	// RecallKeyRecall / RecallKeyNoRecall are the neutral option keys.
	RecallKeyRecall   = "recall"
	RecallKeyNoRecall = "no_recall"

	// EnvJEVLiveRecallGate turns on live JEV control of the per-turn recall
	// gate. Off by default; it also needs a per-question calibration
	// temperature (CalibrationConfiguredFor) before any decision is taken over.
	EnvJEVLiveRecallGate = "ARANEA_JEV_LIVE_RECALL_GATE"

	// DefaultRecallSkipMinConfidence is the floor for the risky direction:
	// skipping memory on a turn the incumbent rule would have recalled for.
	DefaultRecallSkipMinConfidence = 0.90
	// DefaultRecallKeepMinConfidence is the floor for the safe direction:
	// recalling on a turn the incumbent rule would have skipped.
	DefaultRecallKeepMinConfidence = 0.78
	// DefaultRecallGateTimeout bounds the gate on the time-to-first-token path.
	DefaultRecallGateTimeout = 250 * time.Millisecond

	recallGateMessageMaxTokens = 512
)

// RecallGateThresholds are the confidence floors applied to a pair of answers.
type RecallGateThresholds struct {
	MinSkip   float64
	MinRecall float64
}

// DefaultRecallGateThresholds returns the production floors.
func DefaultRecallGateThresholds() RecallGateThresholds {
	return RecallGateThresholds{MinSkip: DefaultRecallSkipMinConfidence, MinRecall: DefaultRecallKeepMinConfidence}
}

// LiveRecallDecision is the safety-checked output of LiveRecallGate. When
// UseJEV is false the caller MUST keep the incumbent rule's verdict.
type LiveRecallDecision struct {
	UseJEV bool
	// Recall is the model verdict; meaningful only when UseJEV is true.
	Recall bool
	// Key is the winning option of the primary order, set whenever the model
	// answered (also on fail-open paths, for audit).
	Key        string
	Confidence float64
	Reason     string
	LatencyMS  int64
	// Answer is the primary-order answer, kept for shadow pairing so the
	// audit record does not need a second model call. Nil when not asked.
	Answer *Answer
	// Reversed is the answer under the reversed option order, kept for the
	// same reason. Nil when not asked.
	Reversed *Answer
}

// LiveRecallGate lets a local System-One decision model decide, per turn,
// whether long-term memory should be consulted. It only takes a decision over
// from the incumbent rule when every safety condition holds:
//  1. the live flag is on and this question has its own fitted temperature;
//  2. the answers are real model probabilities (not the lettered-chat fallback);
//  3. the verdict is the same under both option orders (shuffle consistency);
//  4. the weaker of the two confidences clears the direction's floor - a higher
//     floor for skipping memory than for keeping it.
//
// Anything else (flag off, model down, timeout, disagreement, low confidence)
// fails open to the incumbent. Skipping the lookup is the only way this gate
// can lose information, hence the asymmetric floors.
type LiveRecallGate struct {
	Enabled             bool
	HasCalibration      bool
	MinSkipConfidence   float64
	MinRecallConfidence float64
	Timeout             time.Duration
	Decider             Decider
	// Monitor switches the gate off when the model drifts (plan G1); nil
	// disables monitoring. OnTrip is told once, with the reason.
	Monitor *LiveMonitor
	OnTrip  func(reason string)

	// breaker stops consulting the model for a cooldown after consecutive
	// failures, so a model host that is down costs one timeout per cooldown
	// instead of one per turn.
	breakerMu   sync.Mutex
	failures    int
	breakerOpen time.Time
}

const (
	recallGateBreakerThreshold = 3
	recallGateBreakerCooldown  = 60 * time.Second
)

func (g *LiveRecallGate) breakerIsOpen(now time.Time) bool {
	g.breakerMu.Lock()
	defer g.breakerMu.Unlock()
	return now.Before(g.breakerOpen)
}

func (g *LiveRecallGate) recordOutcome(failed bool, now time.Time) {
	g.breakerMu.Lock()
	defer g.breakerMu.Unlock()
	if !failed {
		g.failures = 0
		return
	}
	g.failures++
	if g.failures >= recallGateBreakerThreshold {
		g.breakerOpen = now.Add(recallGateBreakerCooldown)
		g.failures = 0
	}
}

// NewLiveRecallGateFromEnv builds the gate from process environment.
func NewLiveRecallGateFromEnv(dec Decider) *LiveRecallGate {
	return &LiveRecallGate{
		Enabled:             strings.EqualFold(strings.TrimSpace(os.Getenv(EnvJEVLiveRecallGate)), "on"),
		HasCalibration:      CalibrationConfiguredFor(RecallNeedQuestionID),
		MinSkipConfidence:   DefaultRecallSkipMinConfidence,
		MinRecallConfidence: DefaultRecallKeepMinConfidence,
		Timeout:             DefaultRecallGateTimeout,
		Decider:             dec,
	}
}

var envRecallGateCache struct {
	mu  sync.Mutex
	key string
	val *LiveRecallGate
}

// LiveRecallGateFromEnv returns a process-cached gate built from environment,
// rebuilt only when the relevant variables change. Hot paths call it every
// turn; with the flag off it costs one mutex and a string compare. A
// temperature file edited in place is picked up on the next process start.
func LiveRecallGateFromEnv(lg loggateway.Logger) *LiveRecallGate {
	key := strings.Join([]string{
		os.Getenv(EnvJEVLiveRecallGate),
		os.Getenv(envJEVTempsJSON),
		os.Getenv(envJEVURL),
		os.Getenv(envJEVModel),
		os.Getenv(envJEVTimeout),
		os.Getenv(envJEVBackend),
		os.Getenv(envJEVEpoch),
	}, "|")
	envRecallGateCache.mu.Lock()
	defer envRecallGateCache.mu.Unlock()
	if envRecallGateCache.val != nil && envRecallGateCache.key == key {
		return envRecallGateCache.val
	}
	g := NewLiveRecallGateFromEnv(DeciderFromEnv(lg))
	g.Monitor = &LiveMonitor{}
	if lg != nil {
		glg := lg.With(loggateway.Domain("jev_recall_gate"))
		g.OnTrip = func(reason string) {
			glg.Warn("live recall gate switched off by its monitor; restart to re-enable",
				loggateway.StepID("jev.live_monitor.tripped"), loggateway.Str("reason", reason))
		}
	}
	envRecallGateCache.key = key
	envRecallGateCache.val = g
	return g
}

// Active reports whether Evaluate would consult the model at all. Callers use
// it to skip state building on the hot path when the gate is off.
func (g *LiveRecallGate) Active() bool {
	return g != nil && g.Enabled && g.HasCalibration && g.Decider != nil
}

// Evaluate asks recall_need under both option orders concurrently and applies
// the safety conditions. It never blocks longer than Timeout.
func (g *LiveRecallGate) Evaluate(ctx context.Context, userMessage string) LiveRecallDecision {
	if g == nil || !g.Enabled {
		return LiveRecallDecision{Reason: "live_flag_off"}
	}
	if !g.HasCalibration {
		return LiveRecallDecision{Reason: "uncalibrated_model_blocked"}
	}
	msg := TruncateToTokenBudget(SanitizeUntrustedText(userMessage, 0), recallGateMessageMaxTokens)
	if msg == "" {
		return LiveRecallDecision{Reason: "empty_message"}
	}
	if g.Decider == nil {
		return LiveRecallDecision{Reason: "decider_unavailable"}
	}
	if g.breakerIsOpen(time.Now()) {
		return LiveRecallDecision{Reason: "breaker_open"}
	}
	if g.Monitor.Tripped() {
		return LiveRecallDecision{Reason: "monitor_tripped"}
	}
	timeout := g.Timeout
	if timeout <= 0 {
		timeout = DefaultRecallGateTimeout
	}
	primaryAns, reversedAns, latency, err := AskRecallNeed(ctx, g.Decider, msg, timeout)
	failed := err != nil && ctx.Err() == nil
	g.recordOutcome(failed, time.Now())
	if failed || err == nil {
		flip := false
		if err == nil {
			ka, _ := argmaxProb(primaryAns.Probabilities)
			kb, _ := argmaxProb(reversedAns.Probabilities)
			flip = ka != kb
		}
		if now, reason := g.Monitor.Record(flip, failed); now && g.OnTrip != nil {
			g.OnTrip(reason)
		}
	}
	if err != nil {
		reason := "decider_error"
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			reason = "decider_timeout"
		case errors.Is(err, errEmptyRecallAnswer):
			reason = "empty_answer"
		case errors.Is(err, errRecallQuestionMissing):
			reason = "question_unregistered"
		}
		return LiveRecallDecision{Reason: reason, LatencyMS: latency}
	}
	dec := JudgeRecallAnswers(primaryAns, reversedAns, RecallGateThresholds{MinSkip: g.MinSkipConfidence, MinRecall: g.MinRecallConfidence})
	dec.LatencyMS = latency
	dec.Answer = &primaryAns
	dec.Reversed = &reversedAns
	// The env flag says a temperature exists; the answers must show it was
	// applied by the generation it was fitted on (weights swapped on the model
	// host without refitting leave answers uncalibrated).
	if dec.UseJEV && (!primaryAns.Calibrated || !reversedAns.Calibrated) {
		dec.UseJEV = false
		dec.Recall = false
		dec.Reason = "uncalibrated_answer"
	}
	return dec
}

var (
	errEmptyRecallAnswer     = errors.New("decide: empty recall_need answer")
	errRecallQuestionMissing = errors.New("decide: recall_need question is not registered")
)

// AskRecallNeed asks recall_need for one user message under both option orders
// concurrently: primary = (recall, no_recall), reversed = (no_recall, recall).
// It returns within timeout; a deadline surfaces as context.DeadlineExceeded.
// The live gate and the offline evaluation (cmd/jevtool gate-eval) both go
// through it, so offline numbers describe exactly what runs online.
func AskRecallNeed(ctx context.Context, dec Decider, userMessage string, timeout time.Duration) (primary, reversed Answer, latencyMS int64, err error) {
	qdef, ok := QuestionDef(RecallNeedQuestionID)
	if !ok {
		return Answer{}, Answer{}, 0, errRecallQuestionMissing
	}
	if timeout <= 0 {
		timeout = DefaultRecallGateTimeout
	}
	gctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	state := map[string]any{"user_message": userMessage}
	orders := [2][]string{
		{RecallKeyRecall, RecallKeyNoRecall},
		{RecallKeyNoRecall, RecallKeyRecall},
	}
	type result struct {
		ans Answer
		err error
	}
	start := time.Now()
	// Buffered so a goroutine that finishes after the deadline never blocks.
	chans := [2]chan result{make(chan result, 1), make(chan result, 1)}
	for i := range orders {
		q := qdef
		q.OptionOrder = orders[i]
		go func(ch chan<- result, q Question) {
			answers, derr := dec.Decide(gctx, state, []Question{q})
			if derr != nil {
				ch <- result{err: derr}
				return
			}
			ans, found := answers[q.ID]
			if !found || len(ans.Probabilities) == 0 {
				ch <- result{err: errEmptyRecallAnswer}
				return
			}
			ch <- result{ans: ans}
		}(chans[i], q)
	}
	var got [2]result
	for i := range chans {
		select {
		case got[i] = <-chans[i]:
		case <-gctx.Done():
			return Answer{}, Answer{}, time.Since(start).Milliseconds(), context.DeadlineExceeded
		}
	}
	latencyMS = time.Since(start).Milliseconds()
	for _, r := range got {
		if r.err == nil {
			continue
		}
		if gctx.Err() != nil {
			return Answer{}, Answer{}, latencyMS, context.DeadlineExceeded
		}
		return Answer{}, Answer{}, latencyMS, r.err
	}
	return got[0].ans, got[1].ans, latencyMS, nil
}

// JudgeRecallAnswers applies the shuffle-consistency and confidence-floor rules
// to the answers obtained under the two option orders. It is the single source
// of truth shared by the live gate and the offline evaluation (cmd/jevtool
// gate-eval), so a threshold measured offline means the same thing online.
func JudgeRecallAnswers(primary, reversed Answer, th RecallGateThresholds) LiveRecallDecision {
	if th.MinSkip <= 0 {
		th.MinSkip = DefaultRecallSkipMinConfidence
	}
	if th.MinRecall <= 0 {
		th.MinRecall = DefaultRecallKeepMinConfidence
	}
	keyA, confA := clampedVerdict(primary)
	keyB, confB := clampedVerdict(reversed)
	dec := LiveRecallDecision{Key: keyA, Confidence: confA}
	if primary.Source != AnswerSourceSystemOne || reversed.Source != AnswerSourceSystemOne {
		dec.Reason = "no_real_probabilities"
		return dec
	}
	if keyA == "" || keyB == "" {
		dec.Reason = "empty_answer"
		return dec
	}
	if keyA != RecallKeyRecall && keyA != RecallKeyNoRecall {
		dec.Reason = "unknown_option"
		return dec
	}
	if keyA != keyB {
		dec.Reason = "shuffle_disagreement"
		if confB < confA {
			dec.Confidence = confB
		}
		return dec
	}
	conf := confA
	if confB < conf {
		conf = confB
	}
	dec.Confidence = conf
	floor := th.MinRecall
	if keyA == RecallKeyNoRecall {
		floor = th.MinSkip
	}
	if conf < floor {
		dec.Reason = "below_confidence_floor"
		return dec
	}
	dec.UseJEV = true
	dec.Recall = keyA == RecallKeyRecall
	dec.Reason = "jev_live_approved"
	return dec
}

// clampedVerdict returns the winning key and a confidence that can never
// exceed the winning probability (a backend reporting more is not trusted).
func clampedVerdict(a Answer) (string, float64) {
	key, prob := argmaxProb(a.Probabilities)
	key = strings.TrimSpace(key)
	if key == "" {
		return "", 0
	}
	conf := a.Confidence
	if conf <= 0 || prob < conf {
		conf = prob
	}
	return key, conf
}
