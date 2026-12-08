package callbacks

import (
	"context"
	"errors"
	"reflect"
	"testing"

	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

type testAbortableBeforeHook struct {
	prio    int
	fn      func(ctx context.Context, args *trpctool.BeforeToolArgs) (*trpctool.BeforeToolResult, error)
	onAbort func(ctx context.Context, args *trpctool.BeforeToolArgs)
}

func (h *testAbortableBeforeHook) Point() CallbackPoint { return PointBeforeTool }
func (h *testAbortableBeforeHook) Priority() int        { return h.prio }
func (h *testAbortableBeforeHook) HandleBeforeTool(ctx context.Context, args *trpctool.BeforeToolArgs) (*trpctool.BeforeToolResult, error) {
	return h.fn(ctx, args)
}
func (h *testAbortableBeforeHook) OnBeforeToolAborted(ctx context.Context, args *trpctool.BeforeToolArgs) {
	if h.onAbort != nil {
		h.onAbort(ctx, args)
	}
}

type testCleanupAfterHook struct {
	prio int
	fn   func(ctx context.Context, args *trpctool.AfterToolArgs) (*trpctool.AfterToolResult, error)
}

func (h *testCleanupAfterHook) Point() CallbackPoint   { return PointAfterTool }
func (h *testCleanupAfterHook) Priority() int          { return h.prio }
func (h *testCleanupAfterHook) IsCleanupAfterTool() bool { return true }
func (h *testCleanupAfterHook) HandleAfterTool(ctx context.Context, args *trpctool.AfterToolArgs) (*trpctool.AfterToolResult, error) {
	return h.fn(ctx, args)
}

func TestAdaptToolCallbacks_PreservesModifiedArgumentsAcrossDownstreamHooks(t *testing.T) {
	chain := NewChain()
	chain = chain.Append(NewBeforeToolHook(10, func(ctx context.Context, args *trpctool.BeforeToolArgs) (*trpctool.BeforeToolResult, error) {
		return &trpctool.BeforeToolResult{
			Context:           ctx,
			ModifiedArguments: []byte(`{"path":"sanitized.txt"}`),
		}, nil
	}))
	var seenArgs string
	chain = chain.Append(NewBeforeToolHook(20, func(ctx context.Context, args *trpctool.BeforeToolArgs) (*trpctool.BeforeToolResult, error) {
		seenArgs = string(args.Arguments)
		// Downstream hook returns nil result; must not wipe ModifiedArguments.
		return nil, nil
	}))

	tc := chain.AdaptToolCallbacks()
	args := &trpctool.BeforeToolArgs{ToolName: "read_file", Arguments: []byte(`{"path":"raw.txt"}`)}
	res, err := tc.RunBeforeTool(context.Background(), args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if seenArgs != `{"path":"sanitized.txt"}` {
		t.Fatalf("downstream hook saw %q, want sanitized args", seenArgs)
	}
	if res == nil || string(res.ModifiedArguments) != `{"path":"sanitized.txt"}` {
		t.Fatalf("final ModifiedArguments = %q, want sanitized args", string(res.ModifiedArguments))
	}
}

func TestAdaptToolCallbacks_BeforeToolAbortRollbackReverseOrder(t *testing.T) {
	var order []string
	chain := NewChain()
	chain = chain.Append(&testAbortableBeforeHook{
		prio: 10,
		fn: func(ctx context.Context, args *trpctool.BeforeToolArgs) (*trpctool.BeforeToolResult, error) {
			order = append(order, "run-10")
			return &trpctool.BeforeToolResult{Context: ctx}, nil
		},
		onAbort: func(ctx context.Context, args *trpctool.BeforeToolArgs) {
			order = append(order, "abort-10")
		},
	})
	chain = chain.Append(&testAbortableBeforeHook{
		prio: 20,
		fn: func(ctx context.Context, args *trpctool.BeforeToolArgs) (*trpctool.BeforeToolResult, error) {
			order = append(order, "run-20")
			return &trpctool.BeforeToolResult{Context: ctx}, nil
		},
		onAbort: func(ctx context.Context, args *trpctool.BeforeToolArgs) {
			order = append(order, "abort-20")
		},
	})
	chain = chain.Append(NewBeforeToolHook(30, func(ctx context.Context, args *trpctool.BeforeToolArgs) (*trpctool.BeforeToolResult, error) {
		order = append(order, "block-30")
		return &trpctool.BeforeToolResult{CustomResult: map[string]any{"blocked": true}}, nil
	}))

	tc := chain.AdaptToolCallbacks()
	res, err := tc.RunBeforeTool(context.Background(), &trpctool.BeforeToolArgs{ToolName: "exec_command"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res == nil || res.CustomResult == nil {
		t.Fatalf("expected blocking CustomResult, got %+v", res)
	}
	want := []string{"run-10", "run-20", "block-30", "abort-20", "abort-10"}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("execution/abort order = %v, want %v", order, want)
	}
}

func TestAdaptToolCallbacks_AfterToolCleanupLastAndDeferredPluginOverride(t *testing.T) {
	var order []string
	chain := NewChain()
	// Cleanup hook has priority 90 (lower than DB hook 300), yet MUST run last.
	chain = chain.Append(&testCleanupAfterHook{
		prio: 90,
		fn: func(ctx context.Context, args *trpctool.AfterToolArgs) (*trpctool.AfterToolResult, error) {
			order = append(order, "cleanup-90")
			return &trpctool.AfterToolResult{Context: ctx}, nil
		},
	})
	chain = chain.Append(NewAfterToolHook(50, func(ctx context.Context, args *trpctool.AfterToolArgs) (*trpctool.AfterToolResult, error) {
		order = append(order, "regular-50")
		return &trpctool.AfterToolResult{Context: ctx}, nil
	}))
	chain = chain.Append(NewAfterToolHook(300, func(ctx context.Context, args *trpctool.AfterToolArgs) (*trpctool.AfterToolResult, error) {
		order = append(order, "db-300")
		return &trpctool.AfterToolResult{Context: ctx}, nil
	}))

	tc := chain.AdaptToolCallbacks()
	// Run BeforeTool to install the plugin override slot on ctx.
	beforeRes, err := tc.RunBeforeTool(context.Background(), &trpctool.BeforeToolArgs{ToolName: "read_file"})
	if err != nil {
		t.Fatalf("RunBeforeTool failed: %v", err)
	}
	ctx := beforeRes.Context
	if !SetAfterToolPluginOverride(ctx, "plugin-reflect-override") {
		t.Fatal("expected after-tool plugin override slot to be present on ctx")
	}

	afterRes, err := tc.RunAfterTool(ctx, &trpctool.AfterToolArgs{
		ToolName: "read_file",
		Result:   "orig",
		Error:    errors.New("boom"),
	})
	if err != nil {
		t.Fatalf("RunAfterTool failed: %v", err)
	}
	wantOrder := []string{"regular-50", "db-300", "cleanup-90"}
	if !reflect.DeepEqual(order, wantOrder) {
		t.Fatalf("after-tool order = %v, want %v", order, wantOrder)
	}
	if afterRes == nil || afterRes.CustomResult != "plugin-reflect-override" {
		t.Fatalf("CustomResult = %v, want plugin-reflect-override", afterRes)
	}
}
