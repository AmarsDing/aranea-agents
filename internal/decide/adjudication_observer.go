package decide

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"

	"aranea-agents/internal/biz"
)

// FactAdjudicationShadowObserver bridges production FactWritePipeline
// adjudication verdicts into the M80 JEV shadow recorder (question:
// consolidation_adjudicate). It implements biz.FactAdjudicationObserver and is
// nil-safe / non-blocking when backed by an async Recorder.
type FactAdjudicationShadowObserver struct {
	rec *Recorder
	sb  *StateBuilder
}

// NewFactAdjudicationShadowObserver returns an observer that records contested
// production fact write adjudications for JEV gold harvesting. Returns nil when
// rec is disabled.
func NewFactAdjudicationShadowObserver(rec *Recorder) *FactAdjudicationShadowObserver {
	if !rec.Enabled() {
		return nil
	}
	return &FactAdjudicationShadowObserver{
		rec: rec,
		sb:  NewStateBuilder(DefaultStateMaxTokens),
	}
}

// ObserveFactAdjudication implements biz.FactAdjudicationObserver.
func (o *FactAdjudicationShadowObserver) ObserveFactAdjudication(ctx context.Context, item biz.FactAdjudicationItem, d biz.FactWriteDecision) {
	if o == nil || !o.rec.Enabled() {
		return
	}
	op := strings.ToLower(strings.TrimSpace(string(d.Operation)))
	switch op {
	case "add", "update", "delete", "noop":
	default:
		return
	}
	modality := string(item.Candidate.Modality)
	if modality == "" {
		modality = string(biz.DefaultModalityForFactKind(item.Candidate.FactKind))
	}
	neighbors := make([]AdjudicationNeighborSlot, 0, len(item.Neighbors))
	for i, n := range item.Neighbors {
		neighbors = append(neighbors, AdjudicationNeighborSlot{
			Ordinal:   i,
			Statement: n.Statement,
			FactKind:  n.FactKind,
		})
	}
	state := o.sb.BuildAdjudicationState(AdjudicationCandidateSlot{
		Statement: item.Candidate.Statement,
		FactKind:  item.Candidate.FactKind,
		Modality:  modality,
	}, neighbors)

	method := "llm_adjudicator"
	if !d.Adjudicated {
		method = "heuristic_fallback"
	}
	score := 0.5
	if d.Adjudicated {
		score = 0.9
	}
	o.rec.Emit(ctx, ShadowEvent{
		CorrelationID: adjudicationCorrID(item.Candidate),
		QuestionID:    "consolidation_adjudicate",
		State:         state,
		Incumbent: Incumbent{
			Key:     op,
			Scores:  map[string]float64{op: score},
			Method:  method,
			Matched: d.Adjudicated,
		},
		SessionID: item.Candidate.SourceSessionID,
		UserID:    item.Candidate.UserID,
	})
	o.emitPairBatch(ctx, item, d, op)
}

// maxPairNeighbors bounds the neighbors compared pairwise in one batch.
const maxPairNeighbors = 3

// emitPairBatch asks the pairwise consolidation questions (plan B3) for the
// candidate against each neighbor: does it replace, repeat or contradict it.
// Incumbent verdicts come from the adjudicator where its operation speaks to
// a pair: update -> replaces the target; noop -> repeats the target; delete ->
// contradicts the target; add -> neither replaces nor repeats any neighbor.
func (o *FactAdjudicationShadowObserver) emitPairBatch(ctx context.Context, item biz.FactAdjudicationItem, d biz.FactWriteDecision, op string) {
	if len(item.Neighbors) == 0 {
		return
	}
	slots := map[string]any{"new_fact": SanitizeUntrustedText(item.Candidate.Statement, 400)}
	priority := []string{"new_fact"}
	var ids, neighborIDs []string
	inc := map[string]Incumbent{}
	target := strings.TrimSpace(d.TargetFactID)
	method := "llm_adjudicator"
	if !d.Adjudicated {
		method = "heuristic_fallback"
	}
	set := func(qid, key string) {
		inc[qid] = Incumbent{Key: key, Scores: map[string]float64{key: 1}, Method: method, Matched: d.Adjudicated}
	}
	for i, n := range item.Neighbors {
		if i >= maxPairNeighbors {
			break
		}
		key := "old_fact_" + strconv.Itoa(i)
		slots[key] = SanitizeUntrustedText(n.Statement, 400)
		priority = append(priority, key)
		sup := InstanceID(QFactSupersedes, i)
		dup := InstanceID(QFactDuplicate, i)
		con := InstanceID(QFactContradicts, i)
		ids = append(ids, sup, dup, con)
		neighborIDs = append(neighborIDs, strings.TrimSpace(n.FactID))
		isTarget := target != "" && strings.TrimSpace(n.FactID) == target
		switch {
		case op == "add":
			set(sup, "coexists")
			set(dup, "different_info")
		case op == "update" && isTarget:
			set(sup, "replaces")
			set(dup, "different_info")
		case op == "noop" && isTarget:
			set(dup, "same_info")
			set(sup, "coexists")
		case op == "delete" && isTarget:
			set(con, "conflicts")
		}
	}
	o.rec.EmitBatch(ctx, BatchShadowEvent{
		CorrelationID: "pair-" + strings.TrimPrefix(adjudicationCorrID(item.Candidate), "adj-"),
		Kind:          BatchKindPair,
		State:         BuildBatchState(slots, priority),
		QuestionIDs:   ids,
		Incumbent:     inc,
		Live: map[string]any{
			"neighbor_fact_ids": neighborIDs,
			"operation":         op,
			"target_fact_id":    target,
		},
		SessionID: item.Candidate.SourceSessionID,
		UserID:    item.Candidate.UserID,
	})
}

func adjudicationCorrID(c biz.FactWriteCandidate) string {
	h := sha256.Sum256([]byte(
		"consolidation_adjudicate|" +
			strings.TrimSpace(c.ScopeType) + "|" +
			strings.TrimSpace(c.ScopeID) + "|" +
			strings.TrimSpace(c.SourceSessionID) + "|" +
			strings.TrimSpace(c.Statement),
	))
	return "adj-" + hex.EncodeToString(h[:12])
}
