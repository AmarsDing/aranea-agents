package decide

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
