package adapter

import (
	"context"
	"testing"

	"aranea-agents/internal/biz"
	"aranea-agents/pkg/loggateway"

	trpcevent "trpc.group/trpc-go/trpc-agent-go/event"
	trpcgraph "trpc.group/trpc-go/trpc-agent-go/graph"
	"trpc.group/trpc-go/trpc-agent-go/model"
)

// N1: framework fatal errors (panic / max steps / executeGraph failures) arrive
// as Pregel error events (Object=graph.pregel.step). convertTrpcEvent must
// surface them as execution-level failures — dropping them lets the execution
// converge to Completed (false success).
func TestConvertTrpcEvent_PregelError_MapsToExecutionError(t *testing.T) {
	t.Parallel()
	e := trpcgraph.NewPregelErrorEvent(
		trpcgraph.WithPregelEventInvocationID("inv-1"),
		trpcgraph.WithPregelEventStepNumber(-1),
		trpcgraph.WithPregelEventError("graph execution exceeded max steps"),
	)
	got := convertTrpcEvent(context.Background(), e, nil, loggateway.NewNoop())
	if got.Type != biz.DomainEventGraphExecutionError {
		t.Fatalf("Type = %q, want %q", got.Type, biz.DomainEventGraphExecutionError)
	}
	if got.Error == "" {
		t.Fatal("Error must carry the pregel error message")
	}
}

// N2: HITL interrupts arrive as Pregel interrupt events — the checkpoint
// interrupt event requires StreamModeCheckpoints which the biz adapter does not
// enable, so Pregel interrupt is the only reachable interrupt carrier.
func TestConvertTrpcEvent_PregelInterrupt_MapsToInterrupt(t *testing.T) {
	t.Parallel()
	e := trpcgraph.NewPregelInterruptEvent(
		trpcgraph.WithPregelEventInvocationID("inv-1"),
		trpcgraph.WithPregelEventStepNumber(3),
		trpcgraph.WithPregelEventNodeID("review-1"),
		trpcgraph.WithPregelEventInterruptKey("hitl"),
		trpcgraph.WithPregelEventInterruptValue(map[string]any{"prompt": "approve?"}),
		trpcgraph.WithPregelEventLineageID("lineage-1"),
	)
	got := convertTrpcEvent(context.Background(), e, nil, loggateway.NewNoop())
	if got.Type != biz.DomainEventGraphInterrupt {
		t.Fatalf("Type = %q, want %q", got.Type, biz.DomainEventGraphInterrupt)
	}
	if got.NodeID != "review-1" {
		t.Fatalf("NodeID = %q, want review-1", got.NodeID)
	}
}

// Plain pregel step progress events must NOT produce a runtime event type.
func TestConvertTrpcEvent_PregelStepProgress_NoType(t *testing.T) {
	t.Parallel()
	e := trpcgraph.NewPregelStepEvent(
		trpcgraph.WithPregelEventInvocationID("inv-1"),
		trpcgraph.WithPregelEventStepNumber(1),
	)
	got := convertTrpcEvent(context.Background(), e, nil, loggateway.NewNoop())
	if got.Type != "" {
		t.Fatalf("progress step must not map to a domain event, got %q", got.Type)
	}
}

// N1 follow-up: execution completion must be explicit (done-driven) — the
// framework's terminal graph.execution event maps to DomainEventGraphDone.
func TestConvertTrpcEvent_GraphExecutionDone_MapsToDone(t *testing.T) {
	t.Parallel()
	e := &trpcevent.Event{Response: &model.Response{Object: trpcgraph.ObjectTypeGraphExecution, Done: true}}
	got := convertTrpcEvent(context.Background(), e, nil, loggateway.NewNoop())
	if got.Type != biz.DomainEventGraphDone {
		t.Fatalf("Type = %q, want %q", got.Type, biz.DomainEventGraphDone)
	}
}

// Non-terminal graph.execution events (running updates) must stay untyped.
func TestConvertTrpcEvent_GraphExecutionNotDone_NoType(t *testing.T) {
	t.Parallel()
	e := &trpcevent.Event{Response: &model.Response{Object: trpcgraph.ObjectTypeGraphExecution, Done: false}}
	got := convertTrpcEvent(context.Background(), e, nil, loggateway.NewNoop())
	if got.Type != "" {
		t.Fatalf("non-done execution event must not map, got %q", got.Type)
	}
}

// P1-8: forwardEvents must detect Pregel interrupt carriers (ObjectTypeGraphPregelStep
// with InterruptKey != "") as sawInterrupt=true and flush usage with a detached
// context even when the caller ctx is already cancelled.
func TestForwardEvents_PregelInterruptAndWithoutCancelFlush(t *testing.T) {
	t.Parallel()
	var gotStatus string
	var gotCtxErr error
	rec := biz.GraphUsageRecorderFunc(func(ctx context.Context, in biz.GraphRunUsageInput) error {
		gotStatus = in.Status
		gotCtxErr = ctx.Err()
		return nil
	})
	acc := newGraphUsageAccumulator("sess-1", "exec-1", "g-1", rec, loggateway.NewNoop())
	r := &trpcGraphRuntime{
		graphID:  "g-1",
		execID:   "exec-1",
		lg:       loggateway.NewNoop(),
		usageAcc: acc,
	}
	in := make(chan *trpcevent.Event, 2)
	in <- usageEvent("resp-1", "gpt-test", 10, 5)
	in <- trpcgraph.NewPregelInterruptEvent(
		trpcgraph.WithPregelEventInvocationID("inv-1"),
		trpcgraph.WithPregelEventStepNumber(2),
		trpcgraph.WithPregelEventNodeID("review-1"),
		trpcgraph.WithPregelEventInterruptKey("hitl"),
		trpcgraph.WithPregelEventLineageID("lineage-1"),
	)
	close(in)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out := make(chan biz.GraphRuntimeEvent, 8)
	r.forwardEvents(ctx, in, out, nil)

	if gotStatus != "interrupted" {
		t.Fatalf("usage flush status = %q, want interrupted", gotStatus)
	}
	if gotCtxErr != nil {
		t.Fatalf("usage flush ctx should be detached from cancelled caller ctx, got %v", gotCtxErr)
	}
}
