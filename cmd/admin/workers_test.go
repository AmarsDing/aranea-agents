package main

import (
	"context"
	"os"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/cronrunner/jobs"
	"aranea-agents/internal/service"
	"aranea-agents/pkg/loggateway"

	"github.com/go-kratos/kratos/v2/log"
)

// TestBackgroundWorkersConfigFromOutputToolSpillGCTypedNil 钉 D2-f-7（对抗评审
// 确认）：wireOut.ToolSpillGC 为具体指针 nil（杀闸 TOOLSPILL_GC_DISABLED 路径
// provider 返回 nil）时，FromOutput 装瓶成的 cfg.ToolSpillGC 接口必须保持
// nil——若退化为 typed-nil 接口装瓶，启动块 `!= nil` 判真、goroutine 照起、
// 日志谎报 "scheduled"，与「杀闸=零注册」契约（93 三件套 FR-2）相悖。
func TestBackgroundWorkersConfigFromOutputToolSpillGCTypedNil(t *testing.T) {
	cfg := backgroundWorkersConfigFromOutput(context.Background(), &wireOut{})
	if cfg.ToolSpillGC != nil {
		t.Fatalf("期望杀闸路径 ToolSpillGC 接口为 nil，谷得 typed-nil 装箱（%T）", cfg.ToolSpillGC)
	}
}

// TestBackgroundWorkersConfigFromOutputToolSpillGCCarried 反向钉：provider
// 产出非 nil 实例时 FromOutput 正常携带同一实例。
func TestBackgroundWorkersConfigFromOutputToolSpillGCCarried(t *testing.T) {
	w := &jobs.ToolSpillGC{}
	cfg := backgroundWorkersConfigFromOutput(context.Background(), &wireOut{ToolSpillGC: w})
	if cfg.ToolSpillGC == nil {
		t.Fatal("期望非 nil ToolSpillGC 被携带，谷得 nil")
	}
	got, ok := cfg.ToolSpillGC.(*jobs.ToolSpillGC)
	if !ok || got != w {
		t.Fatalf("期望携带同一具体实例，谷得 %T %v", got, cfg.ToolSpillGC)
	}
}

type shutdownTestStore struct {
	biz.CommandStore
	dispatch biz.CommandDispatch
}

func (s *shutdownTestStore) Claim(context.Context, string, []biz.CommandType, time.Duration, int) ([]biz.CommandDispatch, error) {
	return []biz.CommandDispatch{s.dispatch}, nil
}

func (s *shutdownTestStore) ValidateDispatch(_ context.Context, _ string, token string) (biz.CommandDispatch, bool, error) {
	dispatch := s.dispatch
	dispatch.Token = token
	return dispatch, true, nil
}

func TestShutdownStartupAndCommandDispatcherCancelsBeforeWaiting(t *testing.T) {
	intent := biz.CommandIntent{SessionID: "session-1", RequestID: "request-1", Type: biz.CommandTypeChatSubmit}
	intentJSON, err := intent.CanonicalJSON()
	if err != nil {
		t.Fatalf("canonicalize intent: %v", err)
	}
	receipt := biz.CommandReceipt{
		ID: "receipt-1", SessionID: intent.SessionID, RequestID: intent.RequestID, Type: intent.Type,
		Status: biz.CommandStatusAccepted, IntentJSON: intentJSON, RequestHash: biz.HashCommandIntent(intentJSON),
		IntentEventSeq: 1, DispatchAttempts: 1,
	}
	store := &shutdownTestStore{dispatch: biz.CommandDispatch{Receipt: receipt, Intent: intent, Token: "token-1"}}
	commands := biz.NewCommandService(store)
	started := make(chan struct{})
	commands.RegisterHandler(biz.CommandTypeChatSubmit, func(ctx context.Context, _ biz.CommandIntent) (biz.CommandResult, error) {
		close(started)
		<-ctx.Done()
		return biz.CommandResult{}, ctx.Err()
	})
	dispatcher := service.NewCommandDispatcher(commands, loggateway.NewNoop())
	commandCtx, commandCancel := context.WithCancel(context.Background())
	dispatcher.Start(commandCtx)
	select {
	case <-started:
	case <-time.After(time.Second):
		commandCancel()
		t.Fatal("dispatcher did not enter blocked handler")
	}
	done := make(chan struct{})
	cancellations := 0
	postReadinessCancel := func() {
		cancellations++
		close(done)
	}
	cancelCommands := func() {
		cancellations++
		commandCancel()
	}
	clean := shutdownStartupAndCommandDispatcher(done, dispatcher, postReadinessCancel, cancelCommands, loggateway.NewNoop(), time.Second, time.Second)
	if !clean || cancellations != 2 {
		t.Fatalf("shutdown clean=%t cancellations=%d, want cancellation to release the dispatcher before waiting", clean, cancellations)
	}
}

type fakeBackgroundWorker struct {
	started chan struct{}
	exited  atomic.Bool
}

func (f *fakeBackgroundWorker) Start(ctx context.Context) {
	close(f.started)
	<-ctx.Done()
	f.exited.Store(true)
}

func TestWorkerGroup_DrainsTrackedBackgroundWorkers(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	wg := newWorkerGroup()
	w := &fakeBackgroundWorker{started: make(chan struct{})}

	startBackgroundWorkers(ctx, &backgroundWorkersConfig{AutoMemory: w}, log.DefaultLogger, loggateway.NewNoop(), func() {}, wg)

	select {
	case <-w.started:
	case <-time.After(time.Second):
		cancel()
		t.Fatal("background worker did not start")
	}

	cancel()
	if !wg.Wait(time.Second) {
		t.Fatal("expected workerGroup.Wait to drain cleanly")
	}
	if !w.exited.Load() {
		t.Fatal("worker did not finish before Wait returned")
	}
}

func TestWorkerGroup_BoundedTimeoutOnHungWorker(t *testing.T) {
	unblock := make(chan struct{})
	defer close(unblock)
	wg := newWorkerGroup()
	wg.Go(context.Background(), "hung", func() { <-unblock })

	if wg.Wait(40 * time.Millisecond) {
		t.Fatal("expected Wait to return false when worker ignores cancellation")
	}
}

type stubStoppableApp struct {
	stopFn func() error
}

func (s stubStoppableApp) Stop() error {
	if s.stopFn != nil {
		return s.stopFn()
	}
	return nil
}

func TestShutdownSignalLoop_GracefulAndForceExitPolicy(t *testing.T) {
	if shutdownForceExit <= postReadinessShutdownTimeout+commandDispatcherShutdownTimeout {
		t.Fatalf("shutdownForceExit (%v) must exceed AfterStop budget (%v)",
			shutdownForceExit, postReadinessShutdownTimeout+commandDispatcherShutdownTimeout)
	}

	t.Run("graceful stop returns without force exit", func(t *testing.T) {
		ch := make(chan os.Signal, 2)
		var stoppedWorkers, stoppedApp, exited atomic.Bool
		ch <- syscall.SIGTERM
		runShutdownSignalLoop(
			ch,
			func() { stoppedWorkers.Store(true) },
			stubStoppableApp{stopFn: func() error { stoppedApp.Store(true); return nil }},
			log.DefaultLogger,
			time.Second,
			func(int) { exited.Store(true) },
		)
		if !stoppedWorkers.Load() || !stoppedApp.Load() || exited.Load() {
			t.Fatalf("workers=%v app=%v exited=%v", stoppedWorkers.Load(), stoppedApp.Load(), exited.Load())
		}
	})

	t.Run("timeout forces exit with code 130", func(t *testing.T) {
		ch := make(chan os.Signal, 2)
		unblock := make(chan struct{})
		defer close(unblock)
		var exitCode atomic.Int32
		ch <- syscall.SIGTERM
		runShutdownSignalLoop(
			ch,
			func() {},
			stubStoppableApp{stopFn: func() error { <-unblock; return nil }},
			log.DefaultLogger,
			40*time.Millisecond,
			func(code int) { exitCode.Store(int32(code)) },
		)
		if exitCode.Load() != 130 {
			t.Fatalf("exitCode = %d, want 130", exitCode.Load())
		}
	})

	t.Run("stops app before background workers and enforces timeout on hung workers", func(t *testing.T) {
		ch := make(chan os.Signal, 2)
		var order []string
		var mu atomic.Int32
		ch <- syscall.SIGTERM
		runShutdownSignalLoop(
			ch,
			func() {
				if mu.Add(1) == 2 {
					order = append(order, "workers")
				}
			},
			stubStoppableApp{stopFn: func() error {
				if mu.Add(1) == 1 {
					order = append(order, "app")
				}
				return nil
			}},
			log.DefaultLogger,
			time.Second,
			func(int) { t.Error("unexpected force exit") },
		)
		if len(order) != 2 || order[0] != "app" || order[1] != "workers" {
			t.Fatalf("expected app.Stop before stopBackgroundWorkers, got %v", order)
		}

		// Hung stopBackgroundWorkers must still be preempted by forceTimer (M4).
		ch2 := make(chan os.Signal, 2)
		unblock := make(chan struct{})
		defer close(unblock)
		var exitCode atomic.Int32
		ch2 <- syscall.SIGTERM
		runShutdownSignalLoop(
			ch2,
			func() { <-unblock },
			stubStoppableApp{stopFn: func() error { return nil }},
			log.DefaultLogger,
			40*time.Millisecond,
			func(code int) { exitCode.Store(int32(code)) },
		)
		if exitCode.Load() != 130 {
			t.Fatalf("exitCode on hung workers = %d, want 130", exitCode.Load())
		}
	})
}
