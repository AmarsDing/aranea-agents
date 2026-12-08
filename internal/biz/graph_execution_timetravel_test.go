package biz

import (
	"context"
	"maps"
	"sync"
	"testing"
	"time"

	"aranea-agents/pkg/loggateway"
)

type fakeTTCheckpointRuntime struct {
	mu          sync.Mutex
	lineageID   string
	checkpoints map[string]*GraphCheckpointState
	order       GraphCheckpointList
	editCalls   int
}

func (r *fakeTTCheckpointRuntime) Run(context.Context, map[string]any) (<-chan GraphRuntimeEvent, error) {
	ch := make(chan GraphRuntimeEvent)
	close(ch)
	return ch, nil
}
func (r *fakeTTCheckpointRuntime) Resume(context.Context, string, map[string]any) (<-chan GraphRuntimeEvent, error) {
	ch := make(chan GraphRuntimeEvent)
	close(ch)
	return ch, nil
}
func (r *fakeTTCheckpointRuntime) Cancel() error        { return nil }
func (r *fakeTTCheckpointRuntime) GetLineageID() string { return r.lineageID }
func (r *fakeTTCheckpointRuntime) TimeTravelGetState(_ context.Context, _, checkpointID, _ string) (*GraphCheckpointState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	st, ok := r.checkpoints[checkpointID]
	if !ok {
		return nil, nil
	}
	cp := *st
	cp.State = cloneStateMap(st.State)
	return &cp, nil
}
func (r *fakeTTCheckpointRuntime) TimeTravelHistory(_ context.Context, _, _ string, _ int) (GraphCheckpointList, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append(GraphCheckpointList(nil), r.order...), nil
}
func (r *fakeTTCheckpointRuntime) TimeTravelEditState(_ context.Context, lineageID, checkpointID, namespace string, patch map[string]any) (*GraphEditedState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.editCalls++
	base := map[string]any{}
	if prev := r.checkpoints[checkpointID]; prev != nil && prev.State != nil {
		maps.Copy(base, prev.State)
	}
	maps.Copy(base, patch)
	newID := checkpointID + "-edited"
	r.checkpoints[newID] = &GraphCheckpointState{
		Ref:              GraphCheckpointRef{LineageID: lineageID, Namespace: namespace, CheckpointID: newID},
		ParentCheckpoint: checkpointID,
		Step:             1,
		State:            base,
		NextNodes:        []string{"node-review"},
	}
	return &GraphEditedState{Ref: GraphCheckpointRef{LineageID: lineageID, Namespace: namespace, CheckpointID: newID}}, nil
}
func (r *fakeTTCheckpointRuntime) ListCheckpoints(_ context.Context, _, _ string, _ int) (GraphCheckpointList, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append(GraphCheckpointList(nil), r.order...), nil
}

type fakeTTDefProvider struct {
	def *GraphDefinition
}

func (p fakeTTDefProvider) GetGraph(_ context.Context, _ string) (*GraphDefinition, error) {
	return p.def, nil
}

type fakeTTRunRepo struct {
	mu   sync.Mutex
	runs map[string]*GraphExecution
}

func (r *fakeTTRunRepo) SaveRun(_ context.Context, exec *GraphExecution) error {
	r.mu.Lock()
	r.runs[exec.ID] = exec
	r.mu.Unlock()
	return nil
}
func (r *fakeTTRunRepo) GetRun(_ context.Context, id string) (*GraphExecution, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e, ok := r.runs[id]; ok {
		return e, nil
	}
	return nil, ErrNotFound
}
func (r *fakeTTRunRepo) ListRunsByGraph(_ context.Context, _ string, _ int, _ string, _ ...GraphRunListOption) ([]*GraphExecution, string, error) {
	return nil, "", nil
}
func (r *fakeTTRunRepo) UpdateRun(_ context.Context, exec *GraphExecution) error {
	r.mu.Lock()
	r.runs[exec.ID] = exec
	r.mu.Unlock()
	return nil
}

type fakeTTFactory struct {
	rt              *fakeTTCheckpointRuntime
	mu              sync.Mutex
	lastRunExecID   string
	lastRunInitData map[string]any
}

func (f *fakeTTFactory) BuildAndRun(_ context.Context, _ GraphBuildConfig, _, _, _, execID string, initialState map[string]any) (GraphRuntime, <-chan GraphRuntimeEvent, error) {
	f.mu.Lock()
	f.lastRunExecID = execID
	f.lastRunInitData = cloneStateMap(initialState)
	f.mu.Unlock()
	ch := make(chan GraphRuntimeEvent, 1)
	ch <- GraphRuntimeEvent{Type: DomainEventGraphDone, FinalState: cloneStateMap(initialState)}
	close(ch)
	return f.rt, ch, nil
}
func (f *fakeTTFactory) BuildAndResume(context.Context, GraphBuildConfig, string, string, string, string, string, map[string]any) (GraphRuntime, <-chan GraphRuntimeEvent, error) {
	ch := make(chan GraphRuntimeEvent)
	close(ch)
	return f.rt, ch, nil
}
func (f *fakeTTFactory) BuildRuntime(context.Context, GraphBuildConfig, string, string, string, string, string) (GraphRuntime, error) {
	return f.rt, nil
}
func (f *fakeTTFactory) HasCheckpoint(context.Context, string) (bool, error) { return true, nil }

func TestForkFromCheckpointLoadsEditsAndReplays(t *testing.T) {
	ctx := context.Background()
	rt := &fakeTTCheckpointRuntime{
		lineageID: "lin-tt-1",
		checkpoints: map[string]*GraphCheckpointState{
			"ckpt-0": {
				Ref:       GraphCheckpointRef{LineageID: "lin-tt-1", CheckpointID: "ckpt-0"},
				Step:      0,
				State:     map[string]any{"draft": "v1", "approved": false},
				NextNodes: []string{"node-draft"},
			},
			"ckpt-1": {
				Ref:       GraphCheckpointRef{LineageID: "lin-tt-1", CheckpointID: "ckpt-1"},
				Step:      1,
				State:     map[string]any{"draft": "v2-from-ckpt", "approved": false},
				NextNodes: []string{"node-review"},
			},
		},
		order: GraphCheckpointList{
			{Ref: GraphCheckpointRef{LineageID: "lin-tt-1", CheckpointID: "ckpt-1"}, Step: 1, Timestamp: time.Now()},
			{Ref: GraphCheckpointRef{LineageID: "lin-tt-1", CheckpointID: "ckpt-0"}, Step: 0, Timestamp: time.Now().Add(-time.Minute)},
		},
	}

	def := &GraphDefinition{ID: "graph-tt", Name: "TT", EntryPoint: "node-draft"}
	factory := &fakeTTFactory{rt: rt}
	cacheMgr := NewGraphCacheManager(nil, nil, nil, loggateway.NewNoop())
	cacheMgr.SetTeamBuildConfig("exec-src", NewCompiledTeam(GraphBuildConfig{}, nil, nil, nil))

	runRepo := &fakeTTRunRepo{runs: map[string]*GraphExecution{}}
	uc := NewGraphExecutionUsecase(runRepo, factory, nil, cacheMgr, fakeTTDefProvider{def: def}, loggateway.NewNoop(), DefaultGraphGCConfig())
	defer uc.Close()

	exec := NewGraphExecution(ctx, "exec-src", "graph-tt", "sess-tt", string(GraphExecCompleted))
	exec.LineageID = "lin-tt-1"
	exec.Steps = []GraphStepSnapshot{
		{NodeID: "node-draft", OutputState: map[string]any{"draft": "stale-step-0"}},
		{NodeID: "node-review", OutputState: map[string]any{"draft": "stale-step-1"}},
	}
	uc.mu.Lock()
	uc.executions["exec-src"] = exec
	uc.mu.Unlock()

	// 1. Step-based time travel prefers real persisted checkpoint state over step snapshot.
	inspected, err := uc.ForkFromCheckpoint(ctx, GraphForkInput{
		SourceExecutionID: "exec-src",
		StepIndex:         1,
	})
	if err != nil {
		t.Fatalf("ForkFromCheckpoint inspect failed: %v", err)
	}
	if !inspected.FromCheckpoint || inspected.CheckpointID != "ckpt-1" || inspected.StateSnapshot["draft"] != "v2-from-ckpt" {
		t.Fatalf("expected persisted checkpoint state, got %+v", inspected)
	}

	// 2. EditState + Replay MUST NOT call TimeTravelEditState (must not mutate source lineage);
	// instead it passes _fork_state_patch and launches a forked execution from the original checkpoint.
	forked, err := uc.ForkFromCheckpoint(ctx, GraphForkInput{
		SourceExecutionID: "exec-src",
		CheckpointID:      "ckpt-1",
		EditState:         map[string]any{"approved": true, "reviewer": "alice"},
		Replay:            true,
		NewExecutionID:    "exec-fork-1",
	})
	if err != nil {
		t.Fatalf("ForkFromCheckpoint replay failed: %v", err)
	}
	if rt.editCalls != 0 || forked.EditedCheckpoint != "" {
		t.Fatalf("Replay=true must NOT call TimeTravelEditState on source lineage, calls=%d edited=%q", rt.editCalls, forked.EditedCheckpoint)
	}
	if forked.ExecutionID != "exec-fork-1" || forked.ForkedExecution == nil {
		t.Fatalf("expected forked execution exec-fork-1, got %+v", forked)
	}
	if forked.NodeID != "node-review" || forked.CheckpointID != "ckpt-1" || forked.StepIndex != 1 {
		t.Fatalf("expected NodeID=node-review CheckpointID=ckpt-1 StepIndex=1, got NodeID=%q CheckpointID=%q StepIndex=%d",
			forked.NodeID, forked.CheckpointID, forked.StepIndex)
	}
	if forked.StateSnapshot["approved"] != true || forked.StateSnapshot["reviewer"] != "alice" {
		t.Fatalf("expected StateSnapshot to reflect EditState, got %+v", forked.StateSnapshot)
	}
	factory.mu.Lock()
	gotInit := cloneStateMap(factory.lastRunInitData)
	factory.mu.Unlock()
	if gotInit["approved"] != true || gotInit["reviewer"] != "alice" || gotInit["_forked_from_checkpoint_id"] != "ckpt-1" {
		t.Fatalf("unexpected forked initial state: %+v", gotInit)
	}
	patchMap, ok := gotInit["_fork_state_patch"].(map[string]any)
	if !ok || patchMap["approved"] != true || patchMap["reviewer"] != "alice" {
		t.Fatalf("expected _fork_state_patch in replay state, got %+v", gotInit["_fork_state_patch"])
	}
	if gotInit["parent_execution_id"] != "exec-src" || gotInit["checkpoint_id"] != "ckpt-1" {
		t.Fatalf("expected parent_execution_id=exec-src and original checkpoint_id=ckpt-1, got %+v", gotInit)
	}
	if gotInit["_forked_from_lineage_id"] != "lin-tt-1" {
		t.Fatalf("expected _forked_from_lineage_id=lin-tt-1, got %+v", gotInit)
	}
	if _, hasNS := gotInit["checkpoint_ns"]; !hasNS {
		t.Fatalf("expected checkpoint_ns metadata key in replay state: %+v", gotInit)
	}

	// 2a. EditState with Replay=false (in-place edit) DOES call TimeTravelEditState.
	inPlaceEdited, err := uc.ForkFromCheckpoint(ctx, GraphForkInput{
		SourceExecutionID: "exec-src",
		CheckpointID:      "ckpt-1",
		EditState:         map[string]any{"approved": true},
		Replay:            false,
	})
	if err != nil {
		t.Fatalf("ForkFromCheckpoint in-place edit failed: %v", err)
	}
	if rt.editCalls != 1 || inPlaceEdited.EditedCheckpoint != "ckpt-1-edited" {
		t.Fatalf("expected in-place edit to call TimeTravelEditState, calls=%d edited=%q", rt.editCalls, inPlaceEdited.EditedCheckpoint)
	}

	// 2b. Non-zero checkpoint without NextNodes resolves NodeID via st.Step match instead of Steps[0].
	rt.mu.Lock()
	rt.checkpoints["ckpt-step1-nonext"] = &GraphCheckpointState{
		Ref:       GraphCheckpointRef{LineageID: "lin-tt-1", Namespace: "ns-review", CheckpointID: "ckpt-step1-nonext"},
		Step:      1,
		State:     map[string]any{"draft": "v2-no-next"},
		NextNodes: nil,
	}
	rt.mu.Unlock()
	noNextRes, err := uc.ForkFromCheckpoint(ctx, GraphForkInput{
		SourceExecutionID: "exec-src",
		CheckpointID:      "ckpt-step1-nonext",
		Namespace:         "ns-review",
		Replay:            true,
		NewExecutionID:    "exec-fork-2",
	})
	if err != nil {
		t.Fatalf("ForkFromCheckpoint nonext failed: %v", err)
	}
	if noNextRes.NodeID != "node-review" || noNextRes.CheckpointID != "ckpt-step1-nonext" {
		t.Fatalf("expected NodeID=node-review via st.Step match (not Steps[0]), got %+v", noNextRes)
	}
	factory.mu.Lock()
	gotInit2 := cloneStateMap(factory.lastRunInitData)
	factory.mu.Unlock()
	if gotInit2["checkpoint_ns"] != "ns-review" || gotInit2["checkpoint_id"] != "ckpt-step1-nonext" {
		t.Fatalf("expected checkpoint_ns=ns-review checkpoint_id=ckpt-step1-nonext, got %+v", gotInit2)
	}

	// 3. Fallback to step snapshot when no checkpoint lineage exists (and strip stale checkpoint keys on replay).
	noCkptExec := NewGraphExecution(ctx, "exec-nockpt", "graph-tt", "sess-tt", string(GraphExecCompleted))
	noCkptExec.Steps = []GraphStepSnapshot{
		{NodeID: "node-only", OutputState: map[string]any{
			"fallback":      "ok",
			"checkpoint_id": "stale-ckpt-id",
			"checkpoint_ns": "stale-ns",
		}},
	}
	cacheMgr.SetTeamBuildConfig("exec-nockpt", NewCompiledTeam(GraphBuildConfig{}, nil, nil, nil))
	uc.mu.Lock()
	uc.executions["exec-nockpt"] = noCkptExec
	uc.mu.Unlock()

	fallback, err := uc.ForkFromCheckpoint(ctx, GraphForkInput{
		SourceExecutionID: "exec-nockpt",
		StepIndex:         0,
		Replay:            true,
		NewExecutionID:    "exec-nockpt-replay",
	})
	if err != nil {
		t.Fatalf("fallback time-travel failed: %v", err)
	}
	if fallback.FromCheckpoint || fallback.NodeID != "node-only" || fallback.StateSnapshot["fallback"] != "ok" {
		t.Fatalf("unexpected fallback result: %+v", fallback)
	}
	factory.mu.Lock()
	gotFallbackInit := cloneStateMap(factory.lastRunInitData)
	factory.mu.Unlock()
	if _, hasCkpt := gotFallbackInit["checkpoint_id"]; hasCkpt {
		t.Fatalf("expected stale checkpoint_id stripped on step-snapshot fallback, got %+v", gotFallbackInit)
	}
	if _, hasNS := gotFallbackInit["checkpoint_ns"]; hasNS {
		t.Fatalf("expected stale checkpoint_ns stripped on step-snapshot fallback, got %+v", gotFallbackInit)
	}
}
