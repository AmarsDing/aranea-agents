package adapter

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"

	"aranea-agents/internal/biz"
	graphtrpc "aranea-agents/internal/graph/trpc"
	"aranea-agents/pkg/loggateway"

	trpcgraph "trpc.group/trpc-go/trpc-agent-go/graph"
	"trpc.group/trpc-go/trpc-agent-go/graph/checkpoint/inmemory"
)

func drainGraphEvents(t *testing.T, ch <-chan biz.GraphRuntimeEvent) (doneEvt *biz.GraphRuntimeEvent) {
	t.Helper()
	for ev := range ch {
		if ev.Type == biz.DomainEventGraphExecutionError {
			t.Fatalf("unexpected graph execution error event: %s", ev.Error)
		}
		if ev.Type == biz.DomainEventGraphDone {
			cp := ev
			doneEvt = &cp
		}
	}
	return doneEvt
}

func TestBuildAndRun_ForkFromCheckpoint_MidGraphAndTerminalReplay(t *testing.T) {
	ctx := context.Background()
	saver := inmemory.NewSaver()
	defer saver.Close()

	var step1Runs atomic.Int32
	var step2Runs atomic.Int32

	reg := graphtrpc.NewRegistry()
	reg.RegisterNodeFuncInstance("fn_step1", func(_ context.Context, state trpcgraph.State) (any, error) {
		step1Runs.Add(1)
		v, _ := state["seed"].(string)
		if v == "" {
			v = "init"
		}
		return trpcgraph.State{"draft": v + "-s1"}, nil
	})
	reg.RegisterNodeFuncInstance("fn_step2", func(_ context.Context, state trpcgraph.State) (any, error) {
		step2Runs.Add(1)
		draft, _ := state["draft"].(string)
		parentID, _ := state["parent_execution_id"].(string)
		return trpcgraph.State{
			"final":       fmt.Sprintf("%s->s2", draft),
			"seen_parent": parentID,
		}, nil
	})

	factory := NewGraphBuilderFactory(
		reg,
		saver,
		nil,
		nil,
		nil,
		graphtrpc.GraphNodeResolverSet{},
		nil,
		loggateway.NewNoop(),
		nil,
	)

	cfg := biz.GraphBuildConfig{
		EntryPoint: "step1",
		Nodes: []biz.NodeDef{
			{ID: "step1", Type: "function", FuncRef: "fn_step1"},
			{ID: "step2", Type: "function", FuncRef: "fn_step2"},
		},
		Edges: []biz.EdgeDef{
			{From: "step1", To: "step2"},
		},
		StateFields: []biz.StateFieldDef{
			{Name: "seed", Type: "string"},
			{Name: "draft", Type: "string"},
			{Name: "final", Type: "string"},
			{Name: "seen_parent", Type: "string"},
			{Name: "parent_execution_id", Type: "string"},
		},
	}

	// 1. Run original execution to populate real checkpoints in saver.
	rt1, ch1, err := factory.BuildAndRun(ctx, cfg, "sess-1", "sess-1", "graph-fork", "exec-orig", map[string]any{
		"seed": "v1",
	})
	if err != nil {
		t.Fatalf("initial BuildAndRun failed: %v", err)
	}
	done1 := drainGraphEvents(t, ch1)
	if done1 == nil {
		t.Fatal("expected initial run to emit DomainEventGraphDone")
	}
	if got := done1.FinalState["final"]; got != "v1-s1->s2" {
		t.Fatalf("unexpected initial final state: %+v", done1.FinalState)
	}
	origLineage := rt1.GetLineageID()
	if origLineage == "" {
		t.Fatal("expected non-empty original lineageID")
	}
	if step1Runs.Load() != 1 || step2Runs.Load() != 1 {
		t.Fatalf("expected step1=1 step2=1 after initial run, got step1=%d step2=%d", step1Runs.Load(), step2Runs.Load())
	}

	// Find intermediate checkpoint (NextNodes == ["step2"]) and terminal checkpoint (no remaining NextNodes).
	ckpts, err := rt1.ListCheckpoints(ctx, origLineage, "", 20)
	if err != nil {
		t.Fatalf("ListCheckpoints failed: %v", err)
	}
	origCkptCount := len(ckpts)
	origLatestCkptID := ckpts[0].Ref.CheckpointID
	var midCkptID, termCkptID string
	for _, info := range ckpts {
		st, gerr := rt1.TimeTravelGetState(ctx, origLineage, info.Ref.CheckpointID, info.Ref.Namespace)
		if gerr != nil || st == nil {
			t.Fatalf("TimeTravelGetState(%s) failed: %v", info.Ref.CheckpointID, gerr)
		}
		if len(st.NextNodes) == 1 && st.NextNodes[0] == "step2" {
			midCkptID = info.Ref.CheckpointID
		}
		if len(st.NextNodes) == 0 {
			termCkptID = info.Ref.CheckpointID
		}
	}
	if midCkptID == "" {
		t.Fatalf("did not find intermediate checkpoint with NextNodes=[step2] in %+v", ckpts)
	}
	if termCkptID == "" {
		t.Fatalf("did not find terminal checkpoint in %+v", ckpts)
	}

	// 2. Fork+replay from intermediate checkpoint with _fork_state_patch on a brand-new lineage
	// WITHOUT calling TimeTravelEditState on origLineage.
	rtForkMid, chForkMid, err := factory.BuildAndRun(ctx, cfg, "sess-1", "sess-1", "graph-fork", "exec-fork-mid", map[string]any{
		"draft":                      "patched-mid",
		"parent_execution_id":        "exec-orig",
		"_fork_state_patch":          map[string]any{"draft": "patched-mid"},
		"_forked_from_execution_id":  "exec-orig",
		"_forked_from_checkpoint_id": midCkptID,
		"_forked_from_lineage_id":    origLineage,
		"checkpoint_id":              midCkptID,
		"checkpoint_ns":              "",
	})
	if err != nil {
		t.Fatalf("mid-checkpoint fork BuildAndRun failed: %v", err)
	}
	doneMid := drainGraphEvents(t, chForkMid)
	if doneMid == nil {
		t.Fatal("expected mid-checkpoint fork run to emit DomainEventGraphDone")
	}
	fork1Lineage := rtForkMid.GetLineageID()
	if fork1Lineage == "" || fork1Lineage == origLineage {
		t.Fatalf("expected isolated new lineageID, got %q (orig=%q)", fork1Lineage, origLineage)
	}
	// Verify source lineage was NOT mutated by fork+edit+replay!
	ckptsAfter, err := rt1.ListCheckpoints(ctx, origLineage, "", 20)
	if err != nil {
		t.Fatalf("ListCheckpoints after fork failed: %v", err)
	}
	if len(ckptsAfter) != origCkptCount || ckptsAfter[0].Ref.CheckpointID != origLatestCkptID {
		t.Fatalf("source lineage was polluted by fork replay: before=%d(%s) after=%d(%s)",
			origCkptCount, origLatestCkptID, len(ckptsAfter), ckptsAfter[0].Ref.CheckpointID)
	}
	// step1 must NOT re-execute on mid-graph fork resume; only step2 runs with patched state!
	if step1Runs.Load() != 1 || step2Runs.Load() != 2 {
		t.Fatalf("expected step1=1 (not re-run) and step2=2, got step1=%d step2=%d", step1Runs.Load(), step2Runs.Load())
	}
	if got := doneMid.FinalState["final"]; got != "patched-mid->s2" {
		t.Fatalf("expected final='patched-mid->s2', got %+v", doneMid.FinalState)
	}
	if got := doneMid.FinalState["seen_parent"]; got != "exec-orig" {
		t.Fatalf("expected seen_parent='exec-orig', got %+v", doneMid.FinalState)
	}

	// 2b. Fork-of-fork (二次分叉): fork from fork1Lineage's intermediate checkpoint and verify
	// parent_execution_id is updated to exec-fork-mid (not stuck at exec-orig).
	fork1Ckpts, err := rtForkMid.ListCheckpoints(ctx, fork1Lineage, "", 20)
	if err != nil {
		t.Fatalf("ListCheckpoints(fork1) failed: %v", err)
	}
	var fork1MidCkptID string
	for _, info := range fork1Ckpts {
		st, gerr := rtForkMid.TimeTravelGetState(ctx, fork1Lineage, info.Ref.CheckpointID, info.Ref.Namespace)
		if gerr == nil && st != nil && len(st.NextNodes) == 1 && st.NextNodes[0] == "step2" {
			fork1MidCkptID = info.Ref.CheckpointID
			break
		}
	}
	if fork1MidCkptID == "" {
		t.Fatalf("did not find intermediate checkpoint on fork1Lineage in %+v", fork1Ckpts)
	}
	rtFork2, chFork2, err := factory.BuildAndRun(ctx, cfg, "sess-1", "sess-1", "graph-fork", "exec-fork-2", map[string]any{
		"draft":                      "patched-fork2",
		"parent_execution_id":        "exec-fork-mid",
		"_fork_state_patch":          map[string]any{"draft": "patched-fork2"},
		"_forked_from_execution_id":  "exec-fork-mid",
		"_forked_from_checkpoint_id": fork1MidCkptID,
		"_forked_from_lineage_id":    fork1Lineage,
		"checkpoint_id":              fork1MidCkptID,
		"checkpoint_ns":              "",
	})
	if err != nil {
		t.Fatalf("fork-of-fork BuildAndRun failed: %v", err)
	}
	doneFork2 := drainGraphEvents(t, chFork2)
	if doneFork2 == nil {
		t.Fatal("expected fork-of-fork run to emit DomainEventGraphDone")
	}
	if rtFork2.GetLineageID() == fork1Lineage || rtFork2.GetLineageID() == origLineage {
		t.Fatalf("expected distinct lineageID for fork-of-fork, got %q", rtFork2.GetLineageID())
	}
	if got := doneFork2.FinalState["final"]; got != "patched-fork2->s2" {
		t.Fatalf("expected fork-of-fork final='patched-fork2->s2', got %+v", doneFork2.FinalState)
	}
	if got := doneFork2.FinalState["seen_parent"]; got != "exec-fork-mid" {
		t.Fatalf("expected fork-of-fork seen_parent='exec-fork-mid', got %+v", doneFork2.FinalState)
	}

	// 3. Replay from terminal checkpoint (__end__): must NOT fail with ErrCheckpointNotFound,
	// instead cleanly replays from entry point on a new lineage.
	rtForkEnd, chForkEnd, err := factory.BuildAndRun(ctx, cfg, "sess-1", "sess-1", "graph-fork", "exec-fork-end", map[string]any{
		"seed":                      "v2-replayed",
		"_forked_from_execution_id": "exec-orig",
		"_forked_from_checkpoint_id": termCkptID,
		"_forked_from_lineage_id":   origLineage,
		"checkpoint_id":             termCkptID,
		"checkpoint_ns":             "",
	})
	if err != nil {
		t.Fatalf("terminal-checkpoint fork BuildAndRun failed: %v", err)
	}
	doneEnd := drainGraphEvents(t, chForkEnd)
	if doneEnd == nil {
		t.Fatal("expected terminal-checkpoint replay to emit DomainEventGraphDone")
	}
	if rtForkEnd.GetLineageID() == "" || rtForkEnd.GetLineageID() == origLineage {
		t.Fatalf("expected fresh lineageID on terminal replay, got %q", rtForkEnd.GetLineageID())
	}
	if got := doneEnd.FinalState["final"]; got != "v2-replayed-s1->s2" {
		t.Fatalf("expected clean replay final='v2-replayed-s1->s2', got %+v", doneEnd.FinalState)
	}

	// 4. Safety guard in trpcGraphRuntime.Run: stray checkpoint_id without matching lineage_id
	// must be stripped rather than crashing with ErrCheckpointNotFound.
	rtDirect, err := factory.BuildRuntime(ctx, cfg, "sess-1", "sess-1", "graph-fork", "exec-guard", "")
	if err != nil {
		t.Fatalf("BuildRuntime failed: %v", err)
	}
	chGuard, err := rtDirect.Run(ctx, map[string]any{
		"seed":          "guard",
		"checkpoint_id": "nonexistent-ckpt-from-other-lineage",
		"checkpoint_ns": "",
	})
	if err != nil {
		t.Fatalf("Run with mismatched checkpoint_id should not fail: %v", err)
	}
	doneGuard := drainGraphEvents(t, chGuard)
	if doneGuard == nil || doneGuard.FinalState["final"] != "guard-s1->s2" {
		t.Fatalf("expected guard run to complete cleanly, got %+v", doneGuard)
	}
}
