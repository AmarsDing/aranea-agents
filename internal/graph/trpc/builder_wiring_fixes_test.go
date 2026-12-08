package graph

import (
	"context"
	"strings"
	"testing"

	"aranea-agents/internal/biz"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	trpcevent "trpc.group/trpc-go/trpc-agent-go/event"
	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

type countingAgentResolver struct {
	calls map[string]int
}

func (r *countingAgentResolver) ResolveAgent(_ context.Context, name string) (trpcagent.Agent, error) {
	if r.calls == nil {
		r.calls = map[string]int{}
	}
	r.calls[name]++
	return &dummyNamedAgent{name: name}, nil
}

type dummyNamedAgent struct{ name string }

func (a *dummyNamedAgent) Info() trpcagent.Info        { return trpcagent.Info{Name: a.name} }
func (a *dummyNamedAgent) Tools() []trpctool.Tool      { return nil }
func (a *dummyNamedAgent) SubAgents() []trpcagent.Agent { return nil }
func (a *dummyNamedAgent) FindSubAgent(string) trpcagent.Agent { return nil }
func (a *dummyNamedAgent) Run(context.Context, *trpcagent.Invocation) (<-chan *trpcevent.Event, error) {
	ch := make(chan *trpcevent.Event)
	close(ch)
	return ch, nil
}

// P2-12: BuildStateGraph must forward deps (not nil) so agent nodes resolve.
func TestBuildStateGraph_ForwardsDeps(t *testing.T) {
	t.Parallel()
	resolver := &countingAgentResolver{}
	cfg := GraphBuildConfig{
		EntryPoint:  "n1",
		FinishPoint: "n1",
		Nodes:       []biz.NodeDef{{ID: "n1", Type: biz.NodeTypeAgent, AgentName: "worker"}},
	}
	g, err := BuildStateGraph(context.Background(), cfg, &GraphNodeResolverSet{Agents: resolver})
	if err != nil {
		t.Fatalf("BuildStateGraph with deps failed: %v", err)
	}
	if g == nil {
		t.Fatal("expected non-nil graph")
	}
	if resolver.calls["worker"] != 1 {
		t.Fatalf("worker resolve calls = %d, want 1", resolver.calls["worker"])
	}
}

// P2-12: BuildStateGraphWithRegistry with reg=nil and non-empty Subgraphs must
// not panic on nil subRbc.
func TestBuildStateGraphWithRegistry_NilRegistryWithSubgraphs_NoPanic(t *testing.T) {
	t.Parallel()
	cfg := GraphBuildConfig{
		EntryPoint:  "sub1",
		FinishPoint: "sub1",
		Subgraphs: []biz.SubgraphDef{{
			ID: "sub1",
			BuildConfig: GraphBuildConfig{
				EntryPoint:  "inner",
				FinishPoint: "inner",
				Nodes:       []biz.NodeDef{{ID: "inner", Type: biz.NodeTypeFunction, FuncRef: biz.SkipNodeFuncRef}},
			},
		}},
	}
	g, _, err := BuildStateGraphWithRegistry(context.Background(), cfg, nil, nil)
	if err != nil {
		t.Fatalf("BuildStateGraphWithRegistry(nil reg, subgraphs): %v", err)
	}
	if g == nil {
		t.Fatal("expected non-nil graph")
	}
}

// P2-13: wireNode must resolve FallbackAgent once and wrap it with
// wrapAgentNodeInstruction before passing it to failureRecoveryOptions.
func TestWireNode_FallbackAgentResolvedOnceAndWrapped(t *testing.T) {
	t.Parallel()
	resolver := &countingAgentResolver{}
	cfg := GraphBuildConfig{
		EntryPoint:  "n1",
		FinishPoint: "n1",
		Nodes: []biz.NodeDef{{
			ID:            "n1",
			Type:          biz.NodeTypeAgent,
			AgentName:     "primary",
			FallbackAgent: "backup",
			Instruction:   "follow strict format",
		}},
	}
	_, agents, err := BuildStateGraphWithAgents(context.Background(), cfg, &GraphNodeResolverSet{Agents: resolver}, nil)
	if err != nil {
		t.Fatalf("BuildStateGraphWithAgents: %v", err)
	}
	if resolver.calls["backup"] != 1 {
		t.Fatalf("fallback agent resolve calls = %d, want 1", resolver.calls["backup"])
	}
	if len(agents) != 2 {
		t.Fatalf("len(agents) = %d, want 2 (primary + fallback)", len(agents))
	}
	wrapped, ok := agents[1].(*instructionInjectAgent)
	if !ok {
		t.Fatalf("fallback agent type = %T, want *instructionInjectAgent", agents[1])
	}
	if !strings.Contains(wrapped.instruction, "follow strict format") {
		t.Fatalf("fallback instruction missing: %q", wrapped.instruction)
	}
}
