package agent

import (
	"context"
	"os"
	"strconv"
	"strings"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/decide"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
)

// recallBatchCandidateRunes bounds each candidate's text in the batch state.
const recallBatchCandidateRunes = 220

// emitRecallBatchShadow records the post-recall batch (plan B1/B2, A6): one
// model request per option order asks, over this turn's message and recalled
// candidates, the four retrieval-mode questions, whether the answer needs
// several facts, whether each candidate is relevant and adds something new,
// and whether the candidates are enough. Nothing here changes the turn.
//
// Incumbent verdicts are recorded where the live code has one: the lexical
// query analysis for the retrieval-mode questions, "relevant" for candidates
// the recall pipeline selected for injection, and the top-score threshold
// (0.55, the reflective-recall heuristic) for enough. Novelty has no incumbent;
// teacher labels and the memory_use outcome supply it.
//
// turnKey identifies this turn (the invocation id) so a message repeated in
// the same session never shares a batch with an earlier turn. injected tells
// whether a hit actually reached the model after the token budget; only those
// get the incumbent verdict "relevant".
//
// It returns the batch correlation id, or "" when nothing was emitted.
func emitRecallBatchShadow(ctx context.Context, rec *decide.Recorder, rt biz.MemoryRuntimeContext, sessionID, turnKey, userMsg string, hits []biz.CompositeRecallHit, injected func(biz.CompositeRecallHit) bool) string {
	if rec == nil || !rec.Enabled() || os.Getenv("ARANEA_MEM_SHADOW") != "on" {
		return ""
	}
	msg := strings.TrimSpace(userMsg)
	if msg == "" {
		return ""
	}
	ids := []string{decide.QRouteTime, decide.QRouteCount, decide.QRouteList, decide.QRouteRelation, decide.QMultiHopNeed}
	inc := decide.LexicalRouteIncumbents(msg, time.Now().UTC())
	slots := map[string]any{"user_message": msg}
	priority := []string{"user_message"}
	var factIDs []string
	var scores []float64
	var kept []bool
	top := 0.0
	for _, h := range hits {
		line := strings.TrimSpace(stripFactAnnotations(h.Line))
		if line == "" {
			continue
		}
		i := len(factIDs)
		if i >= decide.MaxBatchCandidates {
			break
		}
		key := "candidate_" + strconv.Itoa(i)
		slots[key] = truncateRunes(line, recallBatchCandidateRunes)
		priority = append(priority, key)
		factIDs = append(factIDs, strings.TrimSpace(h.FactID))
		scores = append(scores, h.Score)
		if h.Score > top {
			top = h.Score
		}
		rel := decide.InstanceID(decide.QEvidenceRelevant, i)
		ids = append(ids, rel, decide.InstanceID(decide.QEvidenceNovel, i))
		wasInjected := injected != nil && injected(h)
		kept = append(kept, wasInjected)
		if !wasInjected {
			// Dropped by the token budget: the incumbent never judged it.
			continue
		}
		inc[rel] = decide.Incumbent{
			Key:     "relevant",
			Scores:  map[string]float64{"relevant": h.Score},
			Method:  "prod_injected",
			Matched: true,
		}
	}
	if len(factIDs) > 0 {
		ids = append(ids, decide.QEvidenceEnough)
		enough := top >= biz.HeuristicSufficiencyTopScore
		key := "missing"
		if enough {
			key = "enough"
		}
		inc[decide.QEvidenceEnough] = decide.Incumbent{
			Key:       key,
			Scores:    map[string]float64{key: top},
			Threshold: biz.HeuristicSufficiencyTopScore,
			Method:    "top_score",
			Matched:   enough,
		}
	}
	corrID := decide.BatchCorrID("rb", sessionID, turnKey, msg)
	rec.EmitBatch(ctx, decide.BatchShadowEvent{
		CorrelationID: corrID,
		Kind:          decide.BatchKindRecall,
		State:         decide.BuildBatchState(slots, priority),
		QuestionIDs:   ids,
		Incumbent:     inc,
		Live: map[string]any{
			"candidate_fact_ids": factIDs,
			"candidate_scores":   scores,
			"candidate_injected": kept,
		},
		SessionID:   sessionID,
		UserID:      rt.UserID,
		WorkspaceID: rt.Workspace,
	})
	return corrID
}

// invocationIDFromContext returns the current invocation id, or "".
func invocationIDFromContext(ctx context.Context) string {
	if inv, ok := trpcagent.InvocationFromContext(ctx); ok && inv != nil {
		return inv.InvocationID
	}
	return ""
}
