package browser

import (
	"context"
	"testing"

	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

func TestNavigationGuardedToolSet_GuardsTabCreationURLs(t *testing.T) {
	for _, toolName := range []string{
		"browser_tab_create", "browser_tab_new", "browser_tabs", "bw_browser_tab_create",
	} {
		t.Run(toolName, func(t *testing.T) {
			called := false
			innerTool := &mockCallableTool{
				declFn: func() *trpctool.Declaration { return &trpctool.Declaration{Name: toolName} },
				callFn: func(context.Context, []byte) (any, error) {
					called = true
					return "ok", nil
				},
			}
			inner := &mockToolSet{toolsFn: func(context.Context) []trpctool.Tool {
				return []trpctool.Tool{innerTool}
			}}
			guarded := NewNavigationGuardedToolSet(inner, NavigationPolicy{})
			tools := guarded.Tools(context.Background())
			if len(tools) != 1 {
				t.Fatalf("guarded tools = %d, want 1", len(tools))
			}
			ct, ok := tools[0].(trpctool.CallableTool)
			if !ok {
				t.Fatal("tab creation tool is not callable")
			}
			if _, err := ct.Call(context.Background(), []byte(`{"action":"new","url":"http://127.0.0.1"}`)); err == nil {
				t.Fatal("expected tab creation URL to be blocked")
			}
			if called {
				t.Fatal("inner tab creation tool called for blocked URL")
			}
			if _, err := ct.Call(context.Background(), []byte(`{"action":"new","url":"https://example.com"}`)); err != nil {
				t.Fatalf("allowed tab creation URL rejected: %v", err)
			}
		})
	}
}

func TestNavigationGuardedToolSet_RemovesArbitraryCodeTools(t *testing.T) {
	for _, toolName := range []string{
		"browser_run_code", "browser_run_code_unsafe", "browser_evaluate", "bw_browser_run_code_unsafe",
	} {
		t.Run(toolName, func(t *testing.T) {
			unsafeTool := &mockCallableTool{declFn: func() *trpctool.Declaration {
				return &trpctool.Declaration{Name: toolName}
			}}
			clickTool := &mockCallableTool{declFn: func() *trpctool.Declaration {
				return &trpctool.Declaration{Name: "browser_click"}
			}}
			inner := &mockToolSet{toolsFn: func(context.Context) []trpctool.Tool {
				return []trpctool.Tool{unsafeTool, clickTool}
			}}
			tools := NewNavigationGuardedToolSet(inner, NavigationPolicy{}).Tools(context.Background())
			if len(tools) != 1 || tools[0] != clickTool {
				t.Fatalf("arbitrary code tool was not removed: %#v", tools)
			}
		})
	}
}

func TestUrlValidatingCallable_RejectsMalformedURLField(t *testing.T) {
	called := false
	inner := &mockCallableTool{callFn: func(context.Context, []byte) (any, error) {
		called = true
		return "ok", nil
	}}
	guarded := &urlValidatingCallable{inner: inner, policy: NavigationPolicy{}}
	for _, args := range []string{`{"url":123}`, `{"url":null}`, `{"url":{}}`} {
		if _, err := guarded.Call(context.Background(), []byte(args)); err == nil {
			t.Fatalf("expected malformed URL field %s to fail closed", args)
		}
	}
	if called {
		t.Fatal("inner tool called for malformed URL field")
	}
}
