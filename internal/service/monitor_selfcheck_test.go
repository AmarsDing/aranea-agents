package service

import (
	"context"
	"testing"
	"time"

	v1 "aranea-agents/api/kratos/monitor/v1"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/monitor"
	"aranea-agents/internal/biz/types"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"
)

type blockingChecker struct {
	started chan struct{}
	release chan struct{}
}

func (c *blockingChecker) Name() string { return "blocking" }
func (c *blockingChecker) Check(ctx context.Context) types.SelfCheckResult {
	close(c.started)
	select {
	case <-c.release:
	case <-ctx.Done():
	}
	return types.SelfCheckResult{Checker: c.Name(), Status: types.SelfCheckStatusPassed, CheckedAt: time.Now().UTC()}
}

func TestTriggerSelfCheck_ReturnsConflictWhenInProgress(t *testing.T) {
	chk := &blockingChecker{started: make(chan struct{}), release: make(chan struct{})}
	sched := monitor.NewSelfCheckScheduler([]monitor.SelfChecker{chk}, nil, nil, nil, loggateway.NewNoop(), nil)
	svc := NewMonitorService(nil, nil, nil, nil, nil, nil, sched, nil, loggateway.NewNoop())

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = svc.TriggerSelfCheck(context.Background(), &v1.TriggerSelfCheckRequest{})
	}()

	<-chk.started
	_, err := svc.TriggerSelfCheck(context.Background(), &v1.TriggerSelfCheckRequest{})
	close(chk.release)
	<-done

	if err == nil {
		t.Fatal("expected conflict error while self-check is already in progress")
	}
	if !apierror.IsCode(err, apierror.CodeConflict) {
		t.Fatalf("expected CodeConflict (409), got %v", err)
	}
}

type captureMonitorEventRepo struct {
	events []biz.MonitorEventWrite
}

func (c *captureMonitorEventRepo) InsertMonitorEvent(_ context.Context, ev biz.MonitorEventWrite) error {
	c.events = append(c.events, ev)
	return nil
}
func (c *captureMonitorEventRepo) ListMonitorEvents(context.Context, biz.MonitorEventsQuery) (biz.MonitorListResult, error) {
	return biz.MonitorListResult{}, nil
}
func (c *captureMonitorEventRepo) GetMonitorEvent(context.Context, string) (biz.MonitorPlatformRow, error) {
	return biz.MonitorPlatformRow{}, nil
}
func (c *captureMonitorEventRepo) CountMonitorEventsSince(context.Context, string, string, string, string) (int32, error) {
	return 0, nil
}
func (c *captureMonitorEventRepo) DeleteMonitorEventsOlderThan(context.Context, time.Time) (int, error) {
	return 0, nil
}

func TestChatTurnMetrics_RecordRunnerCompletion_ErrorStatusParity(t *testing.T) {
	repo := &captureMonitorEventRepo{}
	uc := monitor.NewUsecase(nil, repo, nil, nil, nil, nil)
	m := newChatTurnMetrics(nil, nil, uc, loggateway.NewNoop())

	for _, status := range []string{"error", "failed", "timeout", "ok"} {
		m.recordRunnerCompletion(context.Background(), TurnUsageParams{
			SessionID: "s1",
			RunID:     "r-" + status,
			Status:    status,
			ErrMsg:    "boom-" + status,
		}, "trace-"+status)
	}

	if len(repo.events) != 4 {
		t.Fatalf("expected 4 monitor events, got %d", len(repo.events))
	}
	want := []string{"error", "error", "error", "ok"}
	for i, w := range want {
		if repo.events[i].Status != w {
			t.Errorf("event[%d] status = %q, want %q", i, repo.events[i].Status, w)
		}
	}
}
