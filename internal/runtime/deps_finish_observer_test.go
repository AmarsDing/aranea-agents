package runtime

// deps_finish_observer_test.go —— Q5 批 D3 漏斗钉板（94 三件套）：
//  1. LLMFinishObserver 经 RoundTrip/RoundTripForSession 透挂到
//     rt.OnAbnormalFinish；零值 hooks=pass-through（零行为变更）。
//  2. session 绑定在漏斗一次性完成——wrapper 侧恒空 session、emit 侧不
//     线程化 session 装配；且绑定发生在 EventBus 早退分支之前（决策记录
//     的 session 归属不依赖事件总线装配与否）。

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/provider"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	trpcsession "trpc.group/trpc-go/trpc-agent-go/session"
)

func TestRoundTrip_FinishObserverHookPassThrough(t *testing.T) {
	called := 0
	hooks := provider.FinishObserverHooks{
		OnAbnormalFinish: func(context.Context, provider.FinishObservation) { called++ },
	}
	d := TurnDeps{LLMHTTP: &http.Client{}, LLMFinishObserver: hooks}
	rt := d.RoundTrip()
	if rt.OnAbnormalFinish == nil {
		t.Fatal("RoundTrip must carry LLMFinishObserver.OnAbnormalFinish")
	}
	rt.OnAbnormalFinish(context.Background(), provider.FinishObservation{FinishReason: "length"})
	if called != 1 {
		t.Fatalf("hook called %d times, want 1", called)
	}
}

func TestRoundTrip_NilFinishObserverPassThrough(t *testing.T) {
	d := TurnDeps{}
	if rt := d.RoundTrip(); rt.OnAbnormalFinish != nil {
		t.Fatal("零值 hooks 必须 pass-through（OnAbnormalFinish 保持 nil）")
	}
	if rt := d.RoundTripForSession("s-1"); rt.OnAbnormalFinish != nil {
		t.Fatal("零值 hooks 的 RoundTripForSession 同样 pass-through")
	}
}

func TestRoundTripForSession_StampsSessionOnceAtFunnel(t *testing.T) {
	var got provider.FinishObservation
	calls := 0
	hooks := provider.FinishObserverHooks{
		OnAbnormalFinish: func(_ context.Context, o provider.FinishObservation) {
			got = o
			calls++
		},
	}
	// EventBus nil 早退分支：hook 绑定不依赖事件总线装配（钉 D3 设计条款）。
	d := TurnDeps{LLMHTTP: &http.Client{}, LLMFinishObserver: hooks}
	rt := d.RoundTripForSession("sess-42")
	if rt.OnAbnormalFinish == nil {
		t.Fatal("hook must survive the EventBus-nil early return")
	}
	rt.OnAbnormalFinish(context.Background(), provider.FinishObservation{
		SawFinishReason: true, FinishReason: "length",
	})
	if calls != 1 {
		t.Fatalf("hook called %d times, want 1", calls)
	}
	if got.SessionID != "sess-42" {
		t.Errorf("SessionID = %q, want sess-42（漏斗一次性绑定）", got.SessionID)
	}
	if got.FinishReason != "length" || !got.SawFinishReason {
		t.Errorf("原始事实必须保留, got finish=(%v,%q)", got.SawFinishReason, got.FinishReason)
	}
}

type captureNoticeBus struct {
	events []biz.Event
}

func (b *captureNoticeBus) Publish(_ context.Context, e biz.Event) {
	b.events = append(b.events, e)
}

func (b *captureNoticeBus) Subscribe(biz.EventSubscribeOptions) (<-chan biz.Event, func()) {
	return make(<-chan biz.Event), func() {}
}

func TestRoundTripForSession_PrefersLiveContextSessionOverBuildPrewarm(t *testing.T) {
	var gotObs provider.FinishObservation
	bus := &captureNoticeBus{}
	d := TurnDeps{
		LLMHTTP:  &http.Client{},
		Pipeline: EventPipeline{EventBus: bus},
		LLMFinishObserver: provider.FinishObserverHooks{
			OnAbnormalFinish: func(_ context.Context, o provider.FinishObservation) {
				gotObs = o
			},
		},
	}
	// Simulate BuildCache cold-build during startup prewarm.
	rt := d.RoundTripForSession("startup-prewarm")

	// Case 1: trpc Invocation carries the real user session.
	invCtx := trpcagent.NewInvocationContext(context.Background(), &trpcagent.Invocation{
		Session: &trpcsession.Session{ID: "sess-live-inv"},
	})
	rt.OnAbnormalFinish(invCtx, provider.FinishObservation{FinishReason: "length"})
	if gotObs.SessionID != "sess-live-inv" {
		t.Fatalf("OnAbnormalFinish SessionID = %q, want sess-live-inv", gotObs.SessionID)
	}
	req1, _ := http.NewRequestWithContext(invCtx, http.MethodPost, "https://example.com", nil)
	rt.OnRetry(req1, 1, 3, errors.New("502"), 100*time.Millisecond)
	if len(bus.events) != 1 || bus.events[0].SpiritSessionID() != "sess-live-inv" {
		t.Fatalf("OnRetry target session = %v, want sess-live-inv", bus.events)
	}

	// Case 2: explicit WithSessionID overrides Invocation / prewarm.
	explicitCtx := WithSessionID(invCtx, "sess-explicit-root")
	rt.OnAbnormalFinish(explicitCtx, provider.FinishObservation{FinishReason: "length"})
	if gotObs.SessionID != "sess-explicit-root" {
		t.Fatalf("OnAbnormalFinish explicit SessionID = %q, want sess-explicit-root", gotObs.SessionID)
	}
	req2, _ := http.NewRequestWithContext(explicitCtx, http.MethodPost, "https://example.com", nil)
	rt.OnRetry(req2, 2, 3, errors.New("503"), 200*time.Millisecond)
	if len(bus.events) != 2 || bus.events[1].SpiritSessionID() != "sess-explicit-root" {
		t.Fatalf("OnRetry explicit target session = %q, want sess-explicit-root", bus.events[1].SpiritSessionID())
	}
}
