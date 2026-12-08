package v2

import (
	"context"
	"encoding/json"
	"testing"

	"aranea-agents/internal/biz"
)

func TestProjector_ParallelToolCalls_DistinctActionSteps(t *testing.T) {
	p, capture := testProjector()
	capture.events = nil

	ctx := context.Background()
	meta := ProjectMeta{SessionID: "sess-1", AgentKey: "coder"}
	stepA := p.OnToolCallForID(ctx, meta, "call-A", "read_file", json.RawMessage(`{"path":"a.go"}`))
	stepB := p.OnToolCallForID(ctx, meta, "call-B", "read_file", json.RawMessage(`{"path":"b.go"}`))

	var updated []*biz.StepUpdatedEvent
	for _, ev := range capture.events {
		if su, ok := ev.(*biz.StepUpdatedEvent); ok && su.Step.Kind == biz.StepKindAction {
			updated = append(updated, su)
		}
	}
	if len(updated) != 2 {
		t.Fatalf("expected 2 distinct action StepUpdatedEvents for parallel calls, got %d", len(updated))
	}
	if stepA == "" || stepB == "" || stepA == stepB {
		t.Fatalf("parallel tool calls collided onto step IDs (%q, %q)", stepA, stepB)
	}
	if updated[0].Step.ToolCallID != "call-A" || updated[1].Step.ToolCallID != "call-B" {
		t.Fatalf("tool call IDs = (%q, %q), want (call-A, call-B)", updated[0].Step.ToolCallID, updated[1].Step.ToolCallID)
	}

	capture.events = nil
	p.OnToolResult(ctx, stepB, json.RawMessage(`{"ok":"B"}`), nil)
	p.OnToolResult(ctx, stepA, json.RawMessage(`{"ok":"A"}`), nil)

	completed := map[string]biz.Step{}
	for _, ev := range capture.events {
		if sc, ok := ev.(*biz.StepCompletedEvent); ok && sc.Step.Kind == biz.StepKindAction {
			completed[sc.Step.ToolCallID] = sc.Step
		}
	}
	if len(completed) != 2 {
		t.Fatalf("expected 2 completed action steps, got %d", len(completed))
	}
	if completed["call-A"].ID != stepA || completed["call-B"].ID != stepB {
		t.Fatalf("tool results routed to wrong step IDs: A=%q (want %q), B=%q (want %q)",
			completed["call-A"].ID, stepA, completed["call-B"].ID, stepB)
	}
}

func TestProjector_OnError_DoesNotLeakCompletedStepIntoActiveStep(t *testing.T) {
	p, capture := testProjector()
	capture.events = nil

	p.OnError(context.Background(), "rate limit", "rate_limit", "")

	p.mu.Lock()
	activeCount := len(p.activeStep)
	p.mu.Unlock()
	if activeCount != 0 {
		t.Fatalf("activeStep len = %d after OnError, want 0 (completed error step must not remain active)", activeCount)
	}
}
