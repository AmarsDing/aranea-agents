package decide

import (
	"context"
	"os"
	"strings"
)

const (
	// EnvJEVLiveAdjudicate gates Phase-3 live JEV control of FactWriteAdjudicator.
	// Remains OFF by default until domain fine-tuning + calibration pass kill_criteria.
	EnvJEVLiveAdjudicate = "ARANEA_JEV_LIVE_ADJUDICATE"
	// DefaultLiveMinConfidence enforces a calibrated confidence floor before JEV
	// may replace an incumbent LLM verdict; below this floor we fail-open to LLM.
	DefaultLiveMinConfidence = 0.78
)

// LiveAdjudicationDecision is the safety-checked output of LiveAdjudicationGate.
type LiveAdjudicationDecision struct {
	UseJEV     bool
	Operation  string // add | update | delete | noop
	Confidence float64
	Reason     string
}

// LiveAdjudicationGate enforces P11-② and kill_criteria safety invariants before
// allowing a local System-One decision model to take live control over memory
// write adjudication:
//  1. Explicit live feature flag (`ARANEA_JEV_LIVE_ADJUDICATE=on`) AND non-empty
//     temperature calibration map (`HasCalibration`) required.
//  2. Calibrated confidence must meet MinConfidence (default 0.78); otherwise
//     fail-open to the incumbent LLM adjudicator.
//  3. Dual-evidence non-deletion invariant (P11-②): a single-question `delete`
//     verdict is NEVER executed autonomously — it requires corroboration from
//     an independent contradiction/obsolete signal, else falls back to LLM/R3.
type LiveAdjudicationGate struct {
	Enabled        bool
	HasCalibration bool
	MinConfidence  float64
	Decider        Decider
	StateBuilder   *StateBuilder
}

// AdjudicationQuestionID is the question the write-adjudication gate asks.
const AdjudicationQuestionID = "consolidation_adjudicate"

// NewLiveAdjudicationGateFromEnv constructs a live gate honoring env kill switches.
// Calibration counts only when ARANEA_JEV_TEMPS_JSON carries a temperature for
// this question fitted on the configured model generation: a file that merely
// exists (for example one written for recall_need) does not qualify.
func NewLiveAdjudicationGateFromEnv(dec Decider) *LiveAdjudicationGate {
	enabled := strings.EqualFold(strings.TrimSpace(os.Getenv(EnvJEVLiveAdjudicate)), "on")
	hasCal := CalibrationConfiguredFor(AdjudicationQuestionID)
	return &LiveAdjudicationGate{
		Enabled:        enabled,
		HasCalibration: hasCal,
		MinConfidence:  DefaultLiveMinConfidence,
		Decider:        dec,
		StateBuilder:   NewStateBuilder(DefaultStateMaxTokens),
	}
}

// Evaluate queries the local System-One decider for `consolidation_adjudicate`
// and applies all safety gates. When UseJEV is false, callers MUST fall back to
// the incumbent LLM adjudicator (fail-open).
func (g *LiveAdjudicationGate) Evaluate(
	ctx context.Context,
	cand AdjudicationCandidateSlot,
	neighbors []AdjudicationNeighborSlot,
	corroboratedDelete bool,
) LiveAdjudicationDecision {
	if g == nil || !g.Enabled {
		return LiveAdjudicationDecision{UseJEV: false, Reason: "live_flag_off"}
	}
	if !g.HasCalibration {
		return LiveAdjudicationDecision{UseJEV: false, Reason: "uncalibrated_model_blocked"}
	}
	if g.Decider == nil {
		return LiveAdjudicationDecision{UseJEV: false, Reason: "decider_unavailable"}
	}
	qdef, ok := QuestionDef(AdjudicationQuestionID)
	if !ok {
		return LiveAdjudicationDecision{UseJEV: false, Reason: "question_unregistered"}
	}
	sb := g.StateBuilder
	if sb == nil {
		sb = NewStateBuilder(DefaultStateMaxTokens)
	}
	state := sb.BuildAdjudicationState(cand, neighbors)
	answers, err := g.Decider.Decide(ctx, state, []Question{qdef})
	if err != nil {
		return LiveAdjudicationDecision{UseJEV: false, Reason: "decider_error"}
	}
	ans, ok := answers[qdef.ID]
	if !ok || len(ans.Probabilities) == 0 {
		return LiveAdjudicationDecision{UseJEV: false, Reason: "empty_answer"}
	}
	// The lettered-chat fallback fabricates a fixed 0.95 one-hot from a single
	// generated letter. It clears any confidence floor without being a
	// probability, so it must never take a live write decision.
	if ans.Source == AnswerSourceLettered {
		return LiveAdjudicationDecision{UseJEV: false, Reason: "no_real_probabilities"}
	}
	// The temperature must have been applied to this answer by the generation
	// it was fitted on; an env flag alone proves nothing about the weights
	// actually serving.
	if !ans.Calibrated {
		return LiveAdjudicationDecision{UseJEV: false, Reason: "uncalibrated_answer"}
	}
	winKey, winProb := argmaxProb(ans.Probabilities)
	if strings.TrimSpace(winKey) == "" {
		return LiveAdjudicationDecision{UseJEV: false, Reason: "empty_answer"}
	}
	conf := ans.Confidence
	if conf <= 0 {
		conf = winProb
	} else if winProb > 0 && winProb < conf {
		conf = winProb
	}
	minConf := g.MinConfidence
	if minConf <= 0 {
		minConf = DefaultLiveMinConfidence
	}
	if conf < minConf {
		return LiveAdjudicationDecision{
			UseJEV:     false,
			Operation:  winKey,
			Confidence: conf,
			Reason:     "below_confidence_floor",
		}
	}
	op := strings.ToLower(strings.TrimSpace(winKey))
	switch op {
	case "add", "update", "delete", "noop":
	default:
		return LiveAdjudicationDecision{
			UseJEV:     false,
			Operation:  op,
			Confidence: conf,
			Reason:     "unknown_operation",
		}
	}
	// P11-② hard safety invariant: never trigger DELETE from a single question.
	if op == "delete" && !corroboratedDelete {
		return LiveAdjudicationDecision{
			UseJEV:     false,
			Operation:  op,
			Confidence: conf,
			Reason:     "delete_requires_dual_evidence",
		}
	}
	return LiveAdjudicationDecision{
		UseJEV:     true,
		Operation:  op,
		Confidence: conf,
		Reason:     "jev_live_approved",
	}
}
