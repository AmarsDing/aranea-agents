package jobs

import (
	"context"
	"sync"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/loggateway"
)

func TestNewSelfImproveWatchdogWorker_Defaults(t *testing.T) {
	w := NewSelfImproveWatchdogWorker(0, nil, loggateway.NewNoop())
	if w.interval != 5*time.Minute {
		t.Errorf("interval = %v, want 5m（design §5）", w.interval)
	}
	w2 := NewSelfImproveWatchdogWorker(2*time.Minute, nil, loggateway.NewNoop())
	if w2.interval != 2*time.Minute {
		t.Errorf("interval = %v, want 2m", w2.interval)
	}
}

func TestSelfImproveWatchdogWorker_StartNilUsecaseNoop(t *testing.T) {
	w := NewSelfImproveWatchdogWorker(time.Minute, nil, loggateway.NewNoop())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.Start(ctx); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Start 应在 ctx 取消后返回")
	}
}

// Start 首 tick 即执行一次扫描（与 SelfImproveObserveWorker 一致）。
// 扫描在 async safego goroutine 中执行：测试轮询等待首次扫描完成后取消。
func TestSelfImproveWatchdogWorker_RunsOnceImmediately(t *testing.T) {
	store := &siDriveRunStoreStub{}
	uc, err := biz.NewSelfImprovementWatchdogUsecase(biz.SelfImprovementWatchdogDeps{
		RunReader: store, RunWriter: store,
		Metrics: &siWatchdogMetricsStub{}, Applier: &siWatchdogApplierStub{},
		Lg: loggateway.NewNoop(),
	})
	if err != nil {
		t.Fatalf("NewSelfImprovementWatchdogUsecase: %v", err)
	}
	w := NewSelfImproveWatchdogWorker(10*time.Millisecond, uc, loggateway.NewNoop())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { w.Start(ctx); close(done) }()
	deadline := time.Now().Add(2 * time.Second)
	for store.getListCalls() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("worker 至少执行一次 ScanOnce（List）")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
}

type siWatchdogMetricsStub struct {
	mu          sync.Mutex
	sawSystemWS bool
	calls       int
}

func (s *siWatchdogMetricsStub) Snapshot(ctx context.Context, _ time.Duration) (*biz.MetricsSnapshot, error) {
	s.mu.Lock()
	s.calls++
	if workspace.IsSystem(ctx) {
		s.sawSystemWS = true
	}
	s.mu.Unlock()
	return &biz.MetricsSnapshot{}, nil
}

type siWatchdogRunStoreStub struct {
	*siDriveRunStoreStub
	runs []biz.SelfImprovementRun
}

func (s *siWatchdogRunStoreStub) List(_ context.Context, _ biz.RunFilter) ([]biz.SelfImprovementRun, error) {
	return append([]biz.SelfImprovementRun(nil), s.runs...), nil
}

func TestSelfImproveWatchdogWorker_UsesSystemWorkspace(t *testing.T) {
	past := time.Now().Add(-time.Minute)
	store := &siWatchdogRunStoreStub{
		siDriveRunStoreStub: &siDriveRunStoreStub{},
		runs: []biz.SelfImprovementRun{
			{ID: "run-sys", Status: biz.RunStatusObserving, ObserveUntil: &past},
		},
	}
	metrics := &siWatchdogMetricsStub{}
	uc, err := biz.NewSelfImprovementWatchdogUsecase(biz.SelfImprovementWatchdogDeps{
		RunReader: store, RunWriter: store,
		Metrics: metrics, Applier: &siWatchdogApplierStub{},
		Lg: loggateway.NewNoop(),
	})
	if err != nil {
		t.Fatalf("NewSelfImprovementWatchdogUsecase: %v", err)
	}
	w := NewSelfImproveWatchdogWorker(time.Hour, uc, loggateway.NewNoop())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { w.Start(ctx); close(done) }()
	deadline := time.Now().Add(2 * time.Second)
	for {
		metrics.mu.Lock()
		c := metrics.calls
		saw := metrics.sawSystemWS
		metrics.mu.Unlock()
		if c > 0 {
			if !saw {
				t.Fatal("worker must run ScanOnce with SystemWorkspace context")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for watchdog Snapshot call")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
}

type siWatchdogApplierStub struct{}

func (siWatchdogApplierStub) ApplyHotReload(context.Context, *biz.SelfImprovementRun) (string, error) {
	return "", nil
}
func (siWatchdogApplierStub) ApplyCodeMerge(context.Context, *biz.SelfImprovementRun) (string, error) {
	return "", nil
}
func (siWatchdogApplierStub) Rollback(context.Context, *biz.SelfImprovementRun, string) error {
	return nil
}
