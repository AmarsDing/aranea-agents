package decide

import (
	"context"
	"strings"

	"aranea-agents/internal/biz/decision"
	"aranea-agents/pkg/loggateway"

	"github.com/google/uuid"
)

// Outcome kinds: what was observed after a shadowed decision.
const (
	// OutcomeMemoryUse: which injected memories the final answer drew on.
	// Detail: {"facts": [{"fact_id", "overlap"}], "reply_runes"}.
	OutcomeMemoryUse = "memory_use"
	// OutcomeToolCalls: which tools the turn actually called.
	// Detail: {"tools": [names], "mcp_tools": [names]}.
	OutcomeToolCalls = "tool_calls"
	// OutcomeCodingResult: how a coding task that received memories ended.
	// Detail: {"status", "fact_ids"}.
	OutcomeCodingResult = "coding_result"
)

// OutcomeEvent labels earlier shadow occurrences with what actually happened
// afterwards. It is the label source the shadow pairs lack on their own: the
// incumbent's verdict says what was decided, the outcome says whether it
// helped. Detail must never carry raw user or reply text.
type OutcomeEvent struct {
	// CorrelationIDs are the shadow occurrences this outcome labels.
	CorrelationIDs []string
	Kind           string
	Detail         map[string]any
	SessionID      string
	WorkspaceID    string
}

// EmitOutcome records one outcome into the decision layer (category
// jev_outcome). It never asks the decision model and never fails the caller:
// a disabled recorder or an invalid event is dropped.
func (r *Recorder) EmitOutcome(ctx context.Context, ev OutcomeEvent) {
	if !r.Enabled() {
		return
	}
	rec, err := buildOutcomeRecord(ev)
	if err != nil {
		r.lg.Warn("outcome record dropped", loggateway.Err(err), loggateway.StepID("jev.outcome"))
		return
	}
	r.c.Emit(ctx, rec)
}

func buildOutcomeRecord(ev OutcomeEvent) (decision.Record, error) {
	kind := strings.TrimSpace(ev.Kind)
	if kind == "" {
		return decision.Record{}, errString("decide: outcome kind is required")
	}
	ids := make([]string, 0, len(ev.CorrelationIDs))
	seen := make(map[string]struct{}, len(ev.CorrelationIDs))
	for _, id := range ev.CorrelationIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return decision.Record{}, errString("decide: outcome needs at least one correlation_id")
	}
	payload := map[string]any{
		"kind":            kind,
		"correlation_ids": ids,
	}
	if len(ev.Detail) > 0 {
		payload["detail"] = ev.Detail
	}
	return decision.Record{
		DecisionKey: uuid.NewString(),
		Category:    decision.CategoryJEVOutcome,
		Scenario:    "jev outcome " + kind + " for " + strings.Join(ids, ","),
		Reasoning:   "observed after the shadowed decision; label source only",
		Outcome:     "o=" + kind,
		ActorType:   decision.ActorSystem,
		ActorKey:    "system:jev_outcome",
		SourceRef: decision.SourceRef{
			SessionID: strings.TrimSpace(ev.SessionID),
		},
		Metadata:    map[string]any{"outcome": payload},
		WorkspaceID: strings.TrimSpace(ev.WorkspaceID),
	}, nil
}
