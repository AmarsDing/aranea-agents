package service

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/pkg/loggateway"
)

type commandDispatcherTestService struct {
	typesFn    func() []biz.CommandType
	claimFn    func(context.Context, string, int) ([]biz.CommandDispatch, error)
	dispatchFn func(context.Context, biz.CommandDispatch) (biz.CommandReceipt, error)
}

func (f *commandDispatcherTestService) RegisteredTypes() []biz.CommandType {
	if f.typesFn == nil {
		return nil
	}
	return f.typesFn()
}

func (f *commandDispatcherTestService) Claim(ctx context.Context, workerID string, limit int) ([]biz.CommandDispatch, error) {
	if f.claimFn == nil {
		return nil, errors.New("unexpected Claim")
	}
	return f.claimFn(ctx, workerID, limit)
}

func (f *commandDispatcherTestService) Dispatch(ctx context.Context, dispatch biz.CommandDispatch) (biz.CommandReceipt, error) {
	if f.dispatchFn == nil {
		return biz.CommandReceipt{}, errors.New("unexpected Dispatch")
	}
	return f.dispatchFn(ctx, dispatch)
}

func commandDispatcherTestDispatch() biz.CommandDispatch {
	return biz.CommandDispatch{
		Receipt: biz.CommandReceipt{ID: "receipt-1", SessionID: "s", RequestID: "r", Type: biz.CommandTypeChatSubmit, Status: biz.CommandStatusAccepted},
		Intent:  biz.CommandIntent{SessionID: "s", RequestID: "r", Type: biz.CommandTypeChatSubmit},
		Token:   "token-1",
	}
}

func newCommandDispatcherForTest(commands commandDispatchService) *CommandDispatcher {
	return &CommandDispatcher{
		commands:     commands,
		lg:           loggateway.NewNoop(),
		pollInterval: time.Hour,
		workerID:     "test-worker",
		done:         make(chan struct{}),
	}
}

func TestCommandDispatcherProcessOnceClaimsOneAndDispatches(t *testing.T) {
	dispatch := commandDispatcherTestDispatch()
	var claims, dispatches atomic.Int32
	commands := &commandDispatcherTestService{
		typesFn: func() []biz.CommandType { return []biz.CommandType{biz.CommandTypeChatSubmit} },
		claimFn: func(_ context.Context, workerID string, limit int) ([]biz.CommandDispatch, error) {
			claims.Add(1)
			if workerID != "test-worker" || limit != 1 {
				t.Fatalf("unexpected claim: worker=%q limit=%d", workerID, limit)
			}
			return []biz.CommandDispatch{dispatch}, nil
		},
		dispatchFn: func(_ context.Context, got biz.CommandDispatch) (biz.CommandReceipt, error) {
			dispatches.Add(1)
			if got.Token != dispatch.Token {
				t.Fatalf("dispatch token = %q", got.Token)
			}
			receipt := got.Receipt
			receipt.Status = biz.CommandStatusCompleted
			return receipt, nil
		},
	}
	dispatcher := newCommandDispatcherForTest(commands)
	dispatcher.processOnce(context.Background())
	if claims.Load() != 1 || dispatches.Load() != 1 {
		t.Fatalf("claims=%d dispatches=%d", claims.Load(), dispatches.Load())
	}
}

func TestCommandDispatcherProcessOnceIdleAndErrorsDoNotStopLoop(t *testing.T) {
	var claims atomic.Int32
	commands := &commandDispatcherTestService{
		typesFn: func() []biz.CommandType { return []biz.CommandType{biz.CommandTypeChatSubmit} },
		claimFn: func(context.Context, string, int) ([]biz.CommandDispatch, error) {
			if claims.Add(1) == 1 {
				return nil, errors.New("temporary database failure")
			}
			return nil, nil
		},
	}
	dispatcher := newCommandDispatcherForTest(commands)
	dispatcher.processOnce(context.Background())
	dispatcher.processOnce(context.Background())
	if claims.Load() != 2 {
		t.Fatalf("claim attempts = %d, want 2", claims.Load())
	}
}

func TestCommandDispatcherStartWithoutHandlersDoesNotPoll(t *testing.T) {
	var claims atomic.Int32
	commands := &commandDispatcherTestService{
		typesFn: func() []biz.CommandType { return nil },
		claimFn: func(context.Context, string, int) ([]biz.CommandDispatch, error) {
			claims.Add(1)
			return nil, nil
		},
	}
	dispatcher := newCommandDispatcherForTest(commands)
	dispatcher.Start(context.Background())
	if claims.Load() != 0 {
		t.Fatalf("dispatcher without handlers made %d claims", claims.Load())
	}
}

func TestCommandDispatcherStartPollsOnceAndExitsOnCancel(t *testing.T) {
	polled := make(chan struct{})
	var claims atomic.Int32
	commands := &commandDispatcherTestService{
		typesFn: func() []biz.CommandType { return []biz.CommandType{biz.CommandTypeChatSubmit} },
		claimFn: func(context.Context, string, int) ([]biz.CommandDispatch, error) {
			if claims.Add(1) == 1 {
				close(polled)
			}
			return nil, nil
		},
	}
	dispatcher := newCommandDispatcherForTest(commands)
	dispatcher.pollInterval = 5 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	dispatcher.Start(ctx)
	select {
	case <-polled:
	case <-time.After(time.Second):
		t.Fatal("dispatcher did not poll")
	}
	cancel()
	select {
	case <-dispatcher.done:
	case <-time.After(time.Second):
		t.Fatal("dispatcher did not stop after cancellation")
	}
}

func TestCommandDispatcherStartWithCanceledContextDoesNotPoll(t *testing.T) {
	var claims atomic.Int32
	commands := &commandDispatcherTestService{
		typesFn: func() []biz.CommandType { return []biz.CommandType{biz.CommandTypeChatSubmit} },
		claimFn: func(context.Context, string, int) ([]biz.CommandDispatch, error) {
			claims.Add(1)
			return nil, nil
		},
	}
	dispatcher := newCommandDispatcherForTest(commands)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	dispatcher.Start(ctx)
	if claims.Load() != 0 {
		t.Fatalf("dispatcher with canceled context made %d claims", claims.Load())
	}
	select {
	case <-dispatcher.Done():
	default:
		t.Fatal("dispatcher started with an already canceled context")
	}
}

func TestCommandDispatcherDoneBeforeStart(t *testing.T) {
	dispatcher := newCommandDispatcherForTest(&commandDispatcherTestService{})
	select {
	case <-dispatcher.Done():
	default:
		t.Fatal("unstarted dispatcher Done channel must be closed")
	}
	if err := dispatcher.Wait(context.Background()); err != nil {
		t.Fatalf("Wait before Start: %v", err)
	}
	var nilDispatcher *CommandDispatcher
	select {
	case <-nilDispatcher.Done():
	default:
		t.Fatal("nil dispatcher Done channel must be closed")
	}
}

func TestCommandDispatcherWaitAndInFlightCancellation(t *testing.T) {
	entered := make(chan struct{})
	canceled := make(chan struct{})
	commands := &commandDispatcherTestService{
		typesFn: func() []biz.CommandType { return []biz.CommandType{biz.CommandTypeChatSubmit} },
		claimFn: func(context.Context, string, int) ([]biz.CommandDispatch, error) {
			return []biz.CommandDispatch{commandDispatcherTestDispatch()}, nil
		},
		dispatchFn: func(ctx context.Context, dispatch biz.CommandDispatch) (biz.CommandReceipt, error) {
			close(entered)
			<-ctx.Done()
			close(canceled)
			return dispatch.Receipt, ctx.Err()
		},
	}
	dispatcher := newCommandDispatcherForTest(commands)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dispatcher.Start(ctx)
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("dispatcher did not enter in-flight dispatch")
	}
	cancel()
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("in-flight dispatch did not observe cancellation")
	}
	waitCtx, waitCancel := context.WithTimeout(context.Background(), time.Second)
	defer waitCancel()
	if err := dispatcher.Wait(waitCtx); err != nil {
		t.Fatalf("Wait after cancellation: %v", err)
	}
}

func TestCommandDispatcherWaitReturnsCallerDeadline(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	commands := &commandDispatcherTestService{
		typesFn: func() []biz.CommandType { return []biz.CommandType{biz.CommandTypeChatSubmit} },
		claimFn: func(context.Context, string, int) ([]biz.CommandDispatch, error) {
			return []biz.CommandDispatch{commandDispatcherTestDispatch()}, nil
		},
		dispatchFn: func(_ context.Context, dispatch biz.CommandDispatch) (biz.CommandReceipt, error) {
			close(entered)
			<-release
			return dispatch.Receipt, nil
		},
	}
	dispatcher := newCommandDispatcherForTest(commands)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dispatcher.Start(ctx)
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("dispatcher did not enter in-flight dispatch")
	}
	waitCtx, waitCancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer waitCancel()
	if err := dispatcher.Wait(waitCtx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Wait error = %v, want deadline exceeded", err)
	}
	unblock()
	cancel()
	waitCtx, waitCancel = context.WithTimeout(context.Background(), time.Second)
	defer waitCancel()
	if err := dispatcher.Wait(waitCtx); err != nil {
		t.Fatalf("Wait after unblocking: %v", err)
	}
}

func TestCommandDispatcherProcessOnceCanceledContextDoesNotClaim(t *testing.T) {
	var claims atomic.Int32
	commands := &commandDispatcherTestService{
		typesFn: func() []biz.CommandType { return []biz.CommandType{biz.CommandTypeChatSubmit} },
		claimFn: func(context.Context, string, int) ([]biz.CommandDispatch, error) {
			claims.Add(1)
			return nil, nil
		},
	}
	dispatcher := newCommandDispatcherForTest(commands)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	dispatcher.processOnce(ctx)
	if claims.Load() != 0 {
		t.Fatalf("canceled dispatcher made %d claims", claims.Load())
	}
}
