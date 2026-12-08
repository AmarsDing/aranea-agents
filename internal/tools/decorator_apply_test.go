package tools

import (
	"context"
	"testing"

	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

type dynamicToolSet struct {
	tools []trpctool.Tool
}

func (d *dynamicToolSet) Name() string                      { return "dyn" }
func (d *dynamicToolSet) Close() error                      { return nil }
func (d *dynamicToolSet) Tools(context.Context) []trpctool.Tool { return d.tools }

type stubCallableTool struct {
	name string
	val  string
}

func (s *stubCallableTool) Declaration() *trpctool.Declaration {
	return &trpctool.Declaration{Name: s.name}
}
func (s *stubCallableTool) Call(context.Context, []byte) (any, error) { return s.val, nil }

type stubStreamableTool struct {
	stubCallableTool
}

func (s *stubStreamableTool) StreamableCall(context.Context, []byte) (*trpctool.StreamReader, error) {
	st := trpctool.NewStream(1)
	st.Writer.Close()
	return st.Reader, nil
}

// P1-4: decoratedToolSet must reuse the decorator when the inner tool pointer
// is unchanged, and re-wrap when the inner tool instance is replaced (e.g. MCP
// reconnect / schema refresh) for both *ToolDecorator and *streamableToolDecorator.
func TestDecoratedToolSet_RewrapsWhenInnerToolChanges(t *testing.T) {
	t.Parallel()
	t1 := &stubCallableTool{name: "mcp_ping", val: "v1"}
	s1 := &stubStreamableTool{stubCallableTool: stubCallableTool{name: "mcp_stream", val: "s1"}}
	inner := &dynamicToolSet{tools: []trpctool.Tool{t1, s1}}
	dts := newDecoratedToolSet(inner, ToolDecoratorConfig{})

	first := dts.Tools(context.Background())
	if len(first) != 2 {
		t.Fatalf("len = %d, want 2", len(first))
	}
	// Same inner instances -> decorators reused.
	second := dts.Tools(context.Background())
	if second[0] != first[0] || second[1] != first[1] {
		t.Fatal("expected decorator reuse when inner tools are unchanged")
	}

	// Replace inner instances (e.g. MCP reconnect).
	t2 := &stubCallableTool{name: "mcp_ping", val: "v2"}
	s2 := &stubStreamableTool{stubCallableTool: stubCallableTool{name: "mcp_stream", val: "s2"}}
	inner.tools = []trpctool.Tool{t2, s2}

	third := dts.Tools(context.Background())
	if third[0] == first[0] {
		t.Fatal("callable tool decorator was NOT re-wrapped after inner tool changed")
	}
	if third[1] == first[1] {
		t.Fatal("streamable tool decorator was NOT re-wrapped after inner tool changed")
	}
	got, err := third[0].(trpctool.CallableTool).Call(context.Background(), nil)
	if err != nil || got != "v2" {
		t.Fatalf("re-wrapped callable tool returned (%v, %v), want (v2, nil)", got, err)
	}
	gotS, err := third[1].(trpctool.CallableTool).Call(context.Background(), nil)
	if err != nil || gotS != "s2" {
		t.Fatalf("re-wrapped streamable tool returned (%v, %v), want (s2, nil)", gotS, err)
	}
}
