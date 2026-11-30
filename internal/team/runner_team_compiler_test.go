package team

import (
	"context"
	"errors"
	"testing"

	"aranea-agents/internal/biz"
	graphadapter "aranea-agents/internal/graph/adapter"
	"aranea-agents/pkg/loggateway"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
)

type compilerGraphRootStub struct {
	graphadapter.TeamGraphRootBuilder
}

func (compilerGraphRootStub) BuildTeamGraphRoot(context.Context, biz.GraphBuildConfig) (trpcagent.Agent, error) {
	return stubCatalogAgent{}, nil
}

type compilerRegistrationCoordinator struct {
	TeamGraphCoordAccess
	err   error
	calls int
}

func (c *compilerRegistrationCoordinator) RegisterTeamGraphExecution(context.Context, string, string, string, string, string, string, string, *biz.CompiledTeam) error {
	c.calls++
	return c.err
}

func TestCompileTeamRuntimePropagatesRegistrationFailure(t *testing.T) {
	raw := `{
		"mode":"sequential",
		"members":[],
		"graph":{
			"nodes":[
				{"id":"start","type":"start"},
				{"id":"review-1","type":"review","label":"Review"},
				{"id":"end","type":"end"}
			],
			"edges":[
				{"source":"start","target":"review-1"},
				{"source":"review-1","target":"end"}
			]
		}
	}`
	def, err := ParseDefinition(raw)
	if err != nil {
		t.Fatal(err)
	}
	registerErr := errors.New("registration unavailable")
	coord := &compilerRegistrationCoordinator{err: registerErr}
	mediator := NewTeamRunMediator(loggateway.NewNoop())
	mediator.SetCoordinator(coord)
	runner := &Runner{
		cfg:      RunnerConfig{GraphRoot: compilerGraphRootStub{}},
		mediator: mediator,
		lg:       loggateway.NewNoop(),
	}

	_, _, _, _, err = runner.compileTeamRuntime(
		context.Background(),
		biz.Session{ID: "sess-1"},
		biz.Team{ID: "team-1", DefinitionJSON: raw},
		def,
		"sequential",
		TRPCTeamBuilderDeps{},
		nil,
		"run-1",
	)
	if !errors.Is(err, registerErr) {
		t.Fatalf("compile error = %v, want registration failure", err)
	}
	if coord.calls != 1 {
		t.Fatalf("registration calls = %d, want 1", coord.calls)
	}
}
