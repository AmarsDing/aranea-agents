package biz

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"aranea-agents/pkg/loggateway"
)

type failSaveRunRepo struct {
	*memGraphRunRepo
	saveErr error
}

func (r *failSaveRunRepo) SaveRun(context.Context, *GraphExecution) error {
	return r.saveErr
}

type cancelTrackingRuntime struct {
	GraphRuntime
	cancelled atomic.Int32
}

func (r *cancelTrackingRuntime) Cancel() error {
	r.cancelled.Add(1)
	return nil
}
func (r *cancelTrackingRuntime) GetLineageID() string { return "lineage-1" }

type cancelTrackingFactory struct {
	GraphRunnerFactory
	rt *cancelTrackingRuntime
}

func (f *cancelTrackingFactory) BuildAndRun(context.Context, GraphBuildConfig, string, string, string, string, map[string]any) (GraphRuntime, <-chan GraphRuntimeEvent, error) {
	ch := make(chan GraphRuntimeEvent)
	return f.rt, ch, nil
}

// P1-7: when SaveRun fails in ExecuteGraph or ExecuteGraphBuildConfig, the
// already-started runtime must be cancelled to prevent background goroutine leaks.
func TestExecuteGraph_SaveRunFails_CancelsRuntime(t *testing.T) {
	t.Parallel()
	rt := &cancelTrackingRuntime{}
	repo := &failSaveRunRepo{
		memGraphRunRepo: &memGraphRunRepo{runs: map[string]*GraphExecution{}},
		saveErr:         errors.New("db down"),
	}
	def := &GraphDefinition{ID: "g-1", Name: "ok"}
	uc := NewGraphExecutionUsecase(repo, &cancelTrackingFactory{rt: rt}, nil,
		NewGraphCacheManager(nil, nil, nil, loggateway.NewNoop()),
		&stubGraphDefProvider{def: def}, loggateway.NewNoop(), DefaultGraphGCConfig())

	if _, err := uc.ExecuteGraph(context.Background(), "g-1", "sess-1", "exec-save-fail-1", nil); err == nil {
		t.Fatal("expected SaveRun error")
	}
	if got := rt.cancelled.Load(); got != 1 {
		t.Fatalf("ExecuteGraph: runtime.Cancel() calls = %d, want 1", got)
	}

	rt2 := &cancelTrackingRuntime{}
	uc2 := NewGraphExecutionUsecase(repo, &cancelTrackingFactory{rt: rt2}, nil,
		NewGraphCacheManager(nil, nil, nil, loggateway.NewNoop()),
		&stubGraphDefProvider{def: def}, loggateway.NewNoop(), DefaultGraphGCConfig())
	if _, err := uc2.ExecuteGraphBuildConfig(context.Background(), "g-1", "sess-1", "exec-save-fail-2", GraphBuildConfig{}, nil); err == nil {
		t.Fatal("expected SaveRun error")
	}
	if got := rt2.cancelled.Load(); got != 1 {
		t.Fatalf("ExecuteGraphBuildConfig: runtime.Cancel() calls = %d, want 1", got)
	}
}
