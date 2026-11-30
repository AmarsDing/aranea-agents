package team_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/pack"
	"aranea-agents/internal/biz/shared"
	graphtrpc "aranea-agents/internal/graph/trpc"
	"aranea-agents/internal/team"
	"aranea-agents/pkg/loggateway"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	"trpc.group/trpc-go/trpc-agent-go/agent/llmagent"
	"trpc.group/trpc-go/trpc-agent-go/model"
	"trpc.group/trpc-go/trpc-agent-go/runner"
	"trpc.group/trpc-go/trpc-agent-go/session/inmemory"
)

type ccgsImporterRepo struct {
	pack.ImporterRepo
	agents   map[string]biz.Agent
	teams    map[string]biz.Team
	settings map[string]biz.AgentRuntimeSettings
}

func (r *ccgsImporterRepo) ExecInTx(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

func (r *ccgsImporterRepo) CreateOrganizationNode(_ context.Context, node biz.OrganizationNode) (biz.OrganizationNode, error) {
	return node, nil
}

func (r *ccgsImporterRepo) UpdateOrganizationNode(_ context.Context, node biz.OrganizationNode) (biz.OrganizationNode, error) {
	return node, nil
}

func (r *ccgsImporterRepo) GetOrganizationNodeByKey(context.Context, string) (biz.OrganizationNode, error) {
	return biz.OrganizationNode{}, shared.ErrNotFound
}

func (r *ccgsImporterRepo) GetOrganizationNodeByKeyAnyState(context.Context, string) (biz.OrganizationNode, error) {
	return biz.OrganizationNode{}, shared.ErrNotFound
}

func (r *ccgsImporterRepo) ListOrganizationNodesByParentID(context.Context, string) ([]biz.OrganizationNode, error) {
	return nil, nil
}

func (r *ccgsImporterRepo) ListOrganizationNodesByLevel(context.Context, string) ([]biz.OrganizationNode, error) {
	return nil, nil
}

func (r *ccgsImporterRepo) GetAgentByAgentKey(_ context.Context, key string) (biz.Agent, error) {
	agent, ok := r.agents[key]
	if !ok {
		return biz.Agent{}, shared.ErrNotFound
	}
	return agent, nil
}

func (r *ccgsImporterRepo) CreateAgentAtomic(_ context.Context, agent biz.Agent, _ []biz.AgentPromptFile, settings biz.AgentRuntimeSettings) (biz.Agent, error) {
	if agent.ID == "" {
		agent.ID = "agent-" + agent.AgentKey
	}
	r.agents[agent.AgentKey] = agent
	if settings.AgentID == "" {
		settings.AgentID = agent.ID
	}
	r.settings[agent.AgentKey] = settings
	return agent, nil
}

func (r *ccgsImporterRepo) UpdateAgentAtomic(_ context.Context, agent biz.Agent, _ []biz.AgentPromptFile, settings *biz.AgentRuntimeSettings) (biz.Agent, error) {
	r.agents[agent.AgentKey] = agent
	return agent, nil
}

func (r *ccgsImporterRepo) ReplaceAgentPromptFiles(_ context.Context, _ string, files []biz.AgentPromptFile) ([]biz.AgentPromptFile, error) {
	return files, nil
}

func (r *ccgsImporterRepo) GetTeamByKey(_ context.Context, key string) (biz.Team, error) {
	teamRow, ok := r.teams[key]
	if !ok {
		return biz.Team{}, shared.ErrNotFound
	}
	return teamRow, nil
}

func (r *ccgsImporterRepo) GetTeamByID(context.Context, string) (biz.Team, error) {
	return biz.Team{}, shared.ErrNotFound
}

func (r *ccgsImporterRepo) CreateTeam(_ context.Context, teamRow biz.Team) (biz.Team, error) {
	if teamRow.ID == "" {
		teamRow.ID = "team-" + teamRow.TeamKey
	}
	r.teams[teamRow.TeamKey] = teamRow
	return teamRow, nil
}

func (r *ccgsImporterRepo) UpdateTeam(_ context.Context, teamRow biz.Team) (biz.Team, error) {
	r.teams[teamRow.TeamKey] = teamRow
	return teamRow, nil
}

type ccgsRuntimeRecorder struct {
	mu       sync.Mutex
	calls    []string
	requests map[string][]string
}

func (r *ccgsRuntimeRecorder) record(name string, req *model.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, name)
	var text strings.Builder
	for _, msg := range req.Messages {
		text.WriteString(msg.Content)
		text.WriteByte('\n')
	}
	r.requests[name] = append(r.requests[name], text.String())
}

type ccgsRuntimeModel struct {
	name     string
	recorder *ccgsRuntimeRecorder
}

func (m *ccgsRuntimeModel) GenerateContent(_ context.Context, req *model.Request) (<-chan *model.Response, error) {
	m.recorder.record(m.name, req)
	ch := make(chan *model.Response, 1)
	ch <- &model.Response{
		Object: model.ObjectTypeChatCompletion,
		Done:   true,
		Choices: []model.Choice{{
			Message: model.Message{Role: model.RoleAssistant, Content: m.name + " done"},
		}},
	}
	close(ch)
	return ch, nil
}

func (m *ccgsRuntimeModel) Info() model.Info { return model.Info{Name: m.name} }

type ccgsRuntimeResolver struct {
	agents map[string]trpcagent.Agent
}

func (r ccgsRuntimeResolver) ResolveAgent(_ context.Context, ref string) (trpcagent.Agent, error) {
	agent, ok := r.agents[ref]
	if !ok {
		return nil, fmt.Errorf("agent %q not found", ref)
	}
	return agent, nil
}

func TestCCGSImportedTeamRunsLinearGraph(t *testing.T) {
	packPath := filepath.Join("..", "..", "assets", "ccgs", "v1.3.0-abc0de7", "minimal", "ccgs-game-studio-minimal.arpack")
	f, err := os.Open(packPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	p, err := pack.ReadPack(f)
	if err != nil {
		t.Fatalf("read generated pack: %v", err)
	}

	repo := &ccgsImporterRepo{
		agents:   make(map[string]biz.Agent),
		teams:    make(map[string]biz.Team),
		settings: make(map[string]biz.AgentRuntimeSettings),
	}
	importer := pack.NewImporter(repo)
	if _, err := importer.Import(context.Background(), p, pack.ConflictOverwrite, pack.WithKindOverride("system_builtin")); err != nil {
		t.Fatalf("import generated pack: %v", err)
	}
	teamRow, ok := repo.teams["ccgs-team-combat-safe"]
	if !ok {
		t.Fatal("imported combat-safe team is missing")
	}
	def, err := team.ParseDefinition(teamRow.DefinitionJSON)
	if err != nil {
		t.Fatalf("parse imported team: %v", err)
	}
	if !def.SharedProjectWorkspace || !def.TeamGraphRuntime || def.Mode != "sequential" {
		t.Fatalf("imported team runtime settings = shared:%v graph:%v mode:%q", def.SharedProjectWorkspace, def.TeamGraphRuntime, def.Mode)
	}
	if len(def.Members) != 4 {
		t.Fatalf("imported team members = %d, want 4", len(def.Members))
	}

	agentKeys := make(map[string]string, len(repo.agents))
	for _, agent := range repo.agents {
		agentKeys[agent.ID] = agent.AgentKey
	}
	ctx := context.Background()
	compiled, err := team.CompileToGraphRuntimeConfigFromJSON(ctx, def, teamRow.DefinitionJSON, func(id string) string {
		return agentKeys[id]
	}, nil, loggateway.NewNoop())
	if err != nil {
		t.Fatalf("compile imported team: %v", err)
	}
	cfg := compiled.GraphBuildConfig
	if len(cfg.Nodes) != 4 || len(cfg.Edges) != 3 {
		t.Fatalf("compiled graph = %d nodes/%d edges, want 4/3", len(cfg.Nodes), len(cfg.Edges))
	}
	nodesByAgent := make(map[string]int, len(def.Members))
	for i, node := range cfg.Nodes {
		nodesByAgent[node.AgentName] = i
	}
	for _, member := range def.Members {
		key := agentKeys[member.AgentID]
		i, ok := nodesByAgent[key]
		if !ok {
			t.Fatalf("compiled graph is missing member %q", key)
		}
		if cfg.Nodes[i].Instruction != member.TaskPrompt {
			t.Fatalf("member %q instruction was not preserved", key)
		}
	}

	recorder := &ccgsRuntimeRecorder{requests: make(map[string][]string)}
	agents := make(map[string]trpcagent.Agent, len(def.Members))
	for _, member := range def.Members {
		name := agentKeys[member.AgentID]
		agents[name] = llmagent.New(name, llmagent.WithModel(&ccgsRuntimeModel{name: name, recorder: recorder}))
	}
	graph, runtimeAgents, nodeAgents, err := graphtrpc.BuildStateGraphWithNodeAgents(ctx, cfg, &graphtrpc.GraphNodeResolverSet{Agents: ccgsRuntimeResolver{agents: agents}}, loggateway.NewNoop())
	if err != nil {
		t.Fatalf("build imported team graph: %v", err)
	}
	graphAgent, err := graphtrpc.NewGraphAgentWithNodeAgents("ccgs-runtime-smoke", graph, false, nodeAgents, runtimeAgents...)
	if err != nil {
		t.Fatalf("create graph agent: %v", err)
	}
	r := runner.NewRunner("ccgs-smoke", graphAgent, runner.WithSessionService(inmemory.NewSessionService()))
	defer r.Close()

	events, err := r.Run(ctx, "user-1", "session-1", model.NewUserMessage("Implement and validate a combat mechanic"))
	if err != nil {
		t.Fatalf("run imported team: %v", err)
	}
	for event := range events {
		if event != nil && event.Response != nil && event.Response.Error != nil {
			t.Fatalf("graph runtime error: %+v", event.Response.Error)
		}
	}

	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	wantCalls := make([]string, 0, len(def.Members))
	for _, member := range def.Members {
		key := agentKeys[member.AgentID]
		wantCalls = append(wantCalls, key)
		requests := recorder.requests[key]
		if len(requests) != 1 {
			t.Fatalf("member %q calls = %d, want 1", key, len(requests))
		}
		if !strings.Contains(requests[0], member.TaskPrompt) {
			t.Fatalf("member %q did not receive its stage instruction", key)
		}
	}
	if !reflect.DeepEqual(recorder.calls, wantCalls) {
		t.Fatalf("runtime call order = %v, want %v", recorder.calls, wantCalls)
	}
}
