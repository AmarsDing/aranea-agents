package main

import (
	"context"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/cronrunner/jobs"
	"aranea-agents/internal/service"
	"aranea-agents/pkg/loggateway"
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
