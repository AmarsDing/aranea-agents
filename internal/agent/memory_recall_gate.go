package agent

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"os"
	"strings"

	"aranea-agents/internal/agent/intent"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/decide"
)

const (
	recallGateSourceRule = "rule"
	recallGateSourceJEV  = "jev"
)

// recallGateVerdict is the per-turn answer to "should this turn consult
// long-term memory (profile card, pinned preferences, L2/L3/L4 recall)".
// It is computed once per turn - in BUILD-time prefetch when that runs, else
// on the first BeforeModel hook - and reused so prefetch and injection can
// never disagree and the decision model is asked at most once.
type recallGateVerdict struct {
	// message is the trimmed user text the verdict was computed for.
	message string
	// skip is the final decision: true suppresses long-term memory this turn.
	skip bool
	// incumbent is the rule verdict (intent.SkipForDirectReply).
	incumbent bool
	// source is who decided: recallGateSourceRule or recallGateSourceJEV.
	source string
	// reason is the live gate's reason code (also set when it failed open).
	reason string
	// jev is the model's primary-order answer when it was consulted.
	jev *decide.Answer
	// jevReversed is the reversed-order answer when it was consulted.
	jevReversed *decide.Answer
	latencyMS   int64
}

// explicitMemoryCues mark turns that point at the user's own past or
// belongings. The decision model may never turn such a turn into a skip.
var explicitMemoryCues = []string{
	"上次", "上回", "之前", "以前", "先前", "此前", "还记得", "记得", "老规矩", "照旧", "照例",
	"我的", "我们的", "咱们的",
	"last time", "previously", "earlier", "as usual", "like before", "do you remember",
	"you remember", "i told you", "i mentioned", " my ", " our ",
}

func hasExplicitMemoryCue(userText string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(userText))
	if trimmed == "" {
		return false
	}
	// Pad so word-boundary cues (" my ", " our ") also match at either end.
	t := " " + trimmed + " "
	for _, cue := range explicitMemoryCues {
		if strings.Contains(t, cue) {
			return true
		}
	}
	return false
}

// recallGateFor returns the live gate for this build: the injected one, or the
// process-wide gate from environment.
func recallGateFor(deps TRPCBuilderDeps) *decide.LiveRecallGate {
	if deps.RecallGate != nil {
		return deps.RecallGate
	}
	return decide.LiveRecallGateFromEnv(deps.Logger())
}

// resolveRecallGate decides whether this turn skips long-term memory.
//
// The incumbent rule stays in charge unless the live gate is active AND takes
// the decision over (calibrated, real probabilities, same verdict under both
// option orders, confidence above the direction's floor). Two rule guards sit
// above the model and cannot be overridden toward a skip, following ADR-79-V
// V2 (a classifier may add obligations, never remove them):
//   - a turn with a task/deliverable signal keeps its memory obligation;
//   - a turn that explicitly points at the user's past or belongings keeps it.
//
// The model may always ADD recall to a turn the rule would have skipped.
func resolveRecallGate(ctx context.Context, gate *decide.LiveRecallGate, userMsg string) recallGateVerdict {
	msg := strings.TrimSpace(userMsg)
	incumbent := intent.SkipForDirectReply(msg)
	v := recallGateVerdict{message: msg, skip: incumbent, incumbent: incumbent, source: recallGateSourceRule}
	if !gate.Active() || msg == "" {
		v.reason = "live_gate_inactive"
		return v
	}
	// add_only can only turn a rule skip into recall; when the rule already
	// recalls, asking the model would only add latency to this turn (the
	// shadow recorder still fills its answers asynchronously).
	if !incumbent && decide.RecallGateModeFromEnv() != decide.RecallGateModeBoth {
		v.reason = "add_only_rule_recalls"
		return v
	}
	dec := gate.Evaluate(ctx, msg)
	v.reason = dec.Reason
	v.jev = dec.Answer
	v.jevReversed = dec.Reversed
	v.latencyMS = dec.LatencyMS
	if !dec.UseJEV {
		return v
	}
	if !dec.Recall {
		// add_only (default): the model may add recall to a turn the rule
		// skips, never take it away (ARANEA_JEV_RECALL_GATE_MODE=both lifts this).
		if decide.RecallGateModeFromEnv() != decide.RecallGateModeBoth {
			v.reason = "add_only_mode"
			return v
		}
		if biz.HasTaskActionSignal(msg) || intent.LooksLikeUnderspecifiedTask(msg) {
			v.reason = "task_signal_guard"
			return v
		}
		if hasExplicitMemoryCue(msg) {
			v.reason = "explicit_memory_cue_guard"
			return v
		}
	}
	v.skip = !dec.Recall
	v.source = recallGateSourceJEV
	return v
}

// resolveTurnRecallGate reuses the BUILD-time prefetch verdict for the same
// user message when present, otherwise evaluates the gate now.
func resolveTurnRecallGate(ctx context.Context, deps TRPCBuilderDeps, userMsg string) recallGateVerdict {
	msg := strings.TrimSpace(userMsg)
	if p := turnCuePrefetchFromContext(ctx); p != nil && p.recallGate != nil && p.recallGate.message == msg {
		return *p.recallGate
	}
	return resolveRecallGate(ctx, recallGateFor(deps), msg)
}

// emitRecallNeedShadow records one recall_need occurrence into the M80
// memory_shadow audit (ARANEA_MEM_SHADOW=on). State holds only the model input
// (user_message): incumbent hints in State would leak the rule's verdict into
// the model's shadow answer and into training rows. When the live gate already
// asked the model, that answer is recorded as-is; otherwise the recorder fills
// it asynchronously. The live outcome rides in the audit-only Live field.
// It returns the correlation id, or "" when nothing was emitted.
func emitRecallNeedShadow(ctx context.Context, rec *decide.Recorder, rt biz.MemoryRuntimeContext, sessionID string, v *recallGateVerdict) string {
	if v == nil || rec == nil || !rec.Enabled() || os.Getenv("ARANEA_MEM_SHADOW") != "on" {
		return ""
	}
	if v.message == "" {
		return ""
	}
	incumbentKey := decide.RecallKeyRecall
	if v.incumbent {
		incumbentKey = decide.RecallKeyNoRecall
	}
	finalKey := decide.RecallKeyRecall
	if v.skip {
		finalKey = decide.RecallKeyNoRecall
	}
	state := decide.NewStateBuilder(decide.DefaultStateMaxTokens).BuildSlotState(
		map[string]any{"user_message": v.message}, []string{"user_message"})
	sum := sha1.Sum([]byte("prod_recall_need|" + sessionID + "|" + v.message))
	corrID := "rn-" + hex.EncodeToString(sum[:12])
	rec.Emit(ctx, decide.ShadowEvent{
		CorrelationID: corrID,
		QuestionID:    decide.RecallNeedQuestionID,
		State:         state,
		Incumbent: decide.Incumbent{
			Key:     incumbentKey,
			Scores:  map[string]float64{incumbentKey: 1.0},
			Method:  "prod_direct_reply_rule",
			Matched: v.incumbent,
		},
		JEV:         v.jev,
		JEVReversed: v.jevReversed,
		Live: map[string]any{
			"source":     v.source,
			"final":      finalKey,
			"reason":     v.reason,
			"latency_ms": v.latencyMS,
		},
		SessionID:   sessionID,
		UserID:      rt.UserID,
		WorkspaceID: rt.Workspace,
	})
	return corrID
}
