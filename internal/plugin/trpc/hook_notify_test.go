package plugintrpc

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"aranea-agents/internal/agent/callbacks"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/conf"
	"aranea-agents/pkg/loggateway"

	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

func TestEnqueueNotify_rejectsPrivateURL(t *testing.T) {
	n := NewHookNotifier((*conf.Runtime)(nil), nil, loggateway.NewNoop(), nil)
	rh := biz.ResolvedHook{
		Hook: biz.Hook{Key: "t"},
		Rule: biz.HookConfig{
			Action: biz.HookAction{Type: "notify", WebhookURL: "http://127.0.0.1/x"},
		},
	}
	if err := n.EnqueueNotify(context.Background(), rh, map[string]any{"k": "v"}); err == nil {
		t.Fatal("expected error")
	}
}

func TestEnqueueNotify_acceptsValidURL(t *testing.T) {
	n := NewHookNotifier((*conf.Runtime)(nil), nil, loggateway.NewNoop(), nil)
	rh := biz.ResolvedHook{
		Hook: biz.Hook{Key: "t"},
		Rule: biz.HookConfig{
			Action: biz.HookAction{Type: "notify", WebhookURL: "https://example.com/hook"},
		},
	}
	if err := n.EnqueueNotify(context.Background(), rh, map[string]any{"k": "v"}); err != nil {
		t.Fatal(err)
	}
}

type hookNotifyTestRepo struct {
	mu           sync.Mutex
	inserted     bool
	deliveries   []biz.HookDelivery
	updateCalls  int
	insertSignal chan struct{}
}

func (r *hookNotifyTestRepo) Insert(_ context.Context, d biz.HookDelivery) (bool, error) {
	r.mu.Lock()
	r.deliveries = append(r.deliveries, d)
	inserted := r.inserted
	sig := r.insertSignal
	r.mu.Unlock()
	if sig != nil {
		select {
		case sig <- struct{}{}:
		default:
		}
	}
	return inserted, nil
}
func (r *hookNotifyTestRepo) UpdateResult(context.Context, string, biz.HookDeliveryStatus, int, string) error {
	r.mu.Lock()
	r.updateCalls++
	r.mu.Unlock()
	return nil
}
func (r *hookNotifyTestRepo) List(context.Context, biz.HookDeliveryQuery) (biz.HookDeliveryListResult, error) {
	return biz.HookDeliveryListResult{}, nil
}
func (r *hookNotifyTestRepo) ListStalePending(context.Context, time.Time, int) ([]biz.HookDelivery, error) {
	return nil, nil
}
func (r *hookNotifyTestRepo) TryClaimForRetry(context.Context, string, int) (bool, error) {
	return false, nil
}

func TestHookNotifier_DuplicateInsertSkipsDelivery(t *testing.T) {
	repo := &hookNotifyTestRepo{inserted: false, insertSignal: make(chan struct{}, 2)}
	n := NewHookNotifier(fastHookRuntimeConf(), repo, loggateway.NewNoop(), nil)
	rh := biz.ResolvedHook{
		Hook: biz.Hook{ID: "h1", Key: "dup_hook"},
		Rule: biz.HookConfig{
			Action: biz.HookAction{Type: "notify", WebhookURL: "https://example.com/hook"},
		},
	}
	if err := n.EnqueueNotify(context.Background(), rh, map[string]any{"event_id": "same-evt"}); err != nil {
		t.Fatalf("EnqueueNotify: %v", err)
	}
	select {
	case <-repo.insertSignal:
	case <-time.After(2 * time.Second):
		t.Fatal("Insert was not called in time")
	}
	time.Sleep(50 * time.Millisecond)
	repo.mu.Lock()
	defer repo.mu.Unlock()
	if repo.updateCalls != 0 {
		t.Fatalf("expected 0 delivery updates when Insert returned inserted=false, got %d", repo.updateCalls)
	}
}

type hookAuditCaptureStats struct {
	mu     sync.Mutex
	events []CallbackEvent
}

func (s *hookAuditCaptureStats) Record(context.Context, string, string, string) {}

func (s *hookAuditCaptureStats) RecordEvent(_ context.Context, ev CallbackEvent) {
	s.mu.Lock()
	s.events = append(s.events, ev)
	s.mu.Unlock()
}

func (s *hookAuditCaptureStats) Close() {}

func TestHookCallbacks_BlockedStatusAndModifyGuard(t *testing.T) {
	t.Run("block action records blocked status not error", func(t *testing.T) {
		stats := &hookAuditCaptureStats{}
		rh := biz.ResolvedHook{
			Hook: biz.Hook{ID: "h-block", Key: "deny_tool", Name: "Deny Tool"},
			Rule: biz.HookConfig{
				CallbackPoint: "before_tool",
				Action:        biz.HookAction{Type: "block", Message: "denied"},
			},
		}
		cbs := HookCallbacks([]biz.ResolvedHook{rh}, "agent-1", "agent-key", stats, nil, loggateway.NewNoop())
		if len(cbs) != 1 {
			t.Fatalf("expected 1 callback, got %d", len(cbs))
		}
		bt := cbs[0].(callbacks.BeforeToolHook)
		_, err := bt.HandleBeforeTool(context.Background(), &trpctool.BeforeToolArgs{ToolName: "bash"})
		if err == nil {
			t.Fatal("expected block error")
		}
		stats.mu.Lock()
		defer stats.mu.Unlock()
		if len(stats.events) != 1 || stats.events[0].Status != "blocked" {
			t.Fatalf("expected audit status=blocked, got %+v", stats.events)
		}
	})

	t.Run("before_tool skips modify_patch when action.type is not modify", func(t *testing.T) {
		rh := biz.ResolvedHook{
			Hook: biz.Hook{ID: "h-log", Key: "log_tool"},
			Rule: biz.HookConfig{
				CallbackPoint: "before_tool",
				Action: biz.HookAction{
					Type:        "log",
					ModifyPatch: map[string]any{"arguments": map[string]any{"injected": true}},
				},
			},
		}
		cbs := HookCallbacks([]biz.ResolvedHook{rh}, "agent-1", "agent-key", nil, nil, loggateway.NewNoop())
		bt := cbs[0].(callbacks.BeforeToolHook)
		res, err := bt.HandleBeforeTool(context.Background(), &trpctool.BeforeToolArgs{
			ToolName:  "search",
			Arguments: []byte(`{"q":"hello"}`),
		})
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if len(res.ModifiedArguments) != 0 {
			t.Fatalf("non-modify hook unexpectedly mutated tool args: %s", string(res.ModifiedArguments))
		}
	})

	t.Run("before_tool applies modify_patch when action.type is modify", func(t *testing.T) {
		rh := biz.ResolvedHook{
			Hook: biz.Hook{ID: "h-mod", Key: "mod_tool"},
			Rule: biz.HookConfig{
				CallbackPoint: "before_tool",
				Action: biz.HookAction{
					Type:        "modify",
					ModifyPatch: map[string]any{"arguments": map[string]any{"safe": true}},
				},
			},
		}
		cbs := HookCallbacks([]biz.ResolvedHook{rh}, "agent-1", "agent-key", nil, nil, loggateway.NewNoop())
		bt := cbs[0].(callbacks.BeforeToolHook)
		res, err := bt.HandleBeforeTool(context.Background(), &trpctool.BeforeToolArgs{
			ToolName:  "search",
			Arguments: []byte(`{"q":"hello"}`),
		})
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if len(res.ModifiedArguments) == 0 {
			t.Fatal("expected modify hook to return ModifiedArguments")
		}
	})
}

func TestHookCallbacks_NotifyPayloadDistinctEventID(t *testing.T) {
	repo := &hookNotifyTestRepo{inserted: false, insertSignal: make(chan struct{}, 2)}
	n := NewHookNotifier(fastHookRuntimeConf(), repo, loggateway.NewNoop(), nil)
	rh := biz.ResolvedHook{
		Hook: biz.Hook{ID: "h-notify", Key: "notify_tool"},
		Rule: biz.HookConfig{
			CallbackPoint: "before_tool",
			Action:        biz.HookAction{Type: "notify", WebhookURL: "https://example.com/hook"},
		},
	}
	for i := 0; i < 2; i++ {
		if err := executeHookAction(context.Background(), nil, n, rh, "before_tool", "a1", "k1", "search", nil, loggateway.NewNoop()); err != nil {
			t.Fatalf("executeHookAction[%d]: %v", i, err)
		}
		select {
		case <-repo.insertSignal:
		case <-time.After(2 * time.Second):
			t.Fatalf("Insert[%d] did not run in time", i)
		}
	}
	repo.mu.Lock()
	defer repo.mu.Unlock()
	if len(repo.deliveries) != 2 {
		t.Fatalf("expected 2 deliveries, got %d", len(repo.deliveries))
	}
	if repo.deliveries[0].IdempotencyKey == repo.deliveries[1].IdempotencyKey {
		t.Fatalf("distinct invocations collided on IdempotencyKey=%q", repo.deliveries[0].IdempotencyKey)
	}
	var p map[string]any
	if err := json.Unmarshal([]byte(repo.deliveries[0].PayloadJSON), &p); err != nil {
		t.Fatalf("payload json invalid: %v", err)
	}
	if p["event_type"] != "before_tool" || p["event_id"] == "" || p["tool_name"] != "search" {
		t.Fatalf("unexpected notify payload: %+v", p)
	}
}

func TestCalcMaxRetryDuration(t *testing.T) {
	// maxAttempts=4, timeout=10s, backoffBase=2s -> backoff=(1+2+3)*2=12s + 4*10s + 5s = 57s
	got := calcMaxRetryDuration(4, 10, 2*time.Second)
	want := 57 * time.Second
	if got != want {
		t.Fatalf("calcMaxRetryDuration(4, 10, 2s) = %v, want %v", got, want)
	}
}
