package pack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"aranea-agents/internal/biz"
)

type exporterTestRepo struct {
	agents      map[string]biz.Agent
	teams       map[string]biz.Team
	graphs      map[string]*biz.GraphDefinition
	searchErr   error
	ancestorErr error
}

func (r *exporterTestRepo) GetAgent(_ context.Context, id string) (biz.Agent, error) {
	agent, ok := r.agents[id]
	if !ok {
		return biz.Agent{}, errors.New("agent not found")
	}
	return agent, nil
}

func (r *exporterTestRepo) GetAgentByAgentKey(_ context.Context, key string) (biz.Agent, error) {
	for _, agent := range r.agents {
		if agent.AgentKey == key {
			return agent, nil
		}
	}
	return biz.Agent{}, errors.New("agent not found")
}

func (r *exporterTestRepo) SearchAgents(context.Context, biz.AgentListQuery) (biz.AgentListResult, error) {
	return biz.AgentListResult{}, r.searchErr
}

func (r *exporterTestRepo) GetTeam(_ context.Context, id string) (biz.Team, error) {
	team, ok := r.teams[id]
	if !ok {
		return biz.Team{}, errors.New("team not found")
	}
	return team, nil
}

func (r *exporterTestRepo) ListTeams(context.Context) ([]biz.Team, error) {
	teams := make([]biz.Team, 0, len(r.teams))
	for _, team := range r.teams {
		teams = append(teams, team)
	}
	return teams, nil
}

func (r *exporterTestRepo) GetOrganizationNode(context.Context, string) (biz.OrganizationNode, error) {
	return biz.OrganizationNode{}, errors.New("organization not found")
}

func (r *exporterTestRepo) GetOrgAncestors(context.Context, string) (biz.OrgAncestors, error) {
	return biz.OrgAncestors{}, r.ancestorErr
}

func (r *exporterTestRepo) ListOrganizationNodesByParentID(context.Context, string) ([]biz.OrganizationNode, error) {
	return nil, nil
}

func (r *exporterTestRepo) ListOrganizationNodesByLevel(context.Context, string) ([]biz.OrganizationNode, error) {
	return nil, nil
}

func (r *exporterTestRepo) GetGraph(_ context.Context, id string) (*biz.GraphDefinition, error) {
	graph, ok := r.graphs[id]
	if !ok {
		return nil, errors.New("graph not found")
	}
	return graph, nil
}

func TestExportRoundTripPreservesPoliciesAndGraphState(t *testing.T) {
	disabled := false
	repo := &exporterTestRepo{
		agents: map[string]biz.Agent{
			"a1": {
				ID: "a1", AgentKey: "agent", DisplayName: "Agent", Kind: "system_builtin", Source: "imported",
				Settings: &biz.AgentRuntimeSettings{
					ToolsAllowJSON: `["read_file"]`, ToolsDenyJSON: `["shell_exec"]`,
					SkillRuntimeJSON: `{"allowed_slugs":["ccgs-demo"],"denied_slugs":["ccgs-other"]}`,
					SkillLoadMode:    "once",
				},
				Files: []biz.AgentPromptFile{{Name: "IDENTITY.md", Body: "identity\n"}},
			},
		},
	}
	exporter := NewExporter(repo)
	agentSpec, agentFiles, err := exporter.buildAgentSpec(context.Background(), repo.agents["a1"])
	if err != nil {
		t.Fatal(err)
	}
	if agentSpec.Source != "imported" || agentSpec.OwnershipKind != "system_builtin" {
		t.Fatalf("agent provenance lost: %#v", agentSpec)
	}
	if agentSpec.Skills == nil || agentSpec.Skills.LoadMode != "once" || len(agentSpec.Skills.Allowed) != 1 || len(agentSpec.Skills.Denied) != 1 {
		t.Fatalf("skill policy lost: %#v", agentSpec.Skills)
	}

	definition, err := json.Marshal(biz.OrchestrationSpec{
		Mode:    "sequential",
		Members: []biz.OrchestrationMember{{AgentID: "a1", Role: "worker", TaskPrompt: "member task", EnabledPtr: &disabled}},
		Graph:   &biz.EmbeddedGraphSpec{Nodes: []biz.EmbeddedGraphNodeSpec{{ID: "work", Type: "agent", AgentID: "a1", TaskPrompt: "node task", Enabled: &disabled}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	teamSpec, err := exporter.buildTeamSpec(context.Background(), biz.Team{TeamKey: "team", DisplayName: "Team", Kind: "system_builtin", Source: "imported", DefinitionJSON: string(definition)})
	if err != nil {
		t.Fatal(err)
	}
	if teamSpec.Source != "imported" || teamSpec.OwnershipKind != "system_builtin" {
		t.Fatalf("team provenance lost: %#v", teamSpec)
	}
	if len(teamSpec.Members) != 1 || teamSpec.Members[0].TaskPrompt != "member task" || teamSpec.Members[0].Enabled == nil || *teamSpec.Members[0].Enabled {
		t.Fatalf("member state lost: %#v", teamSpec.Members)
	}
	if teamSpec.Graph == nil || len(teamSpec.Graph.Nodes) != 1 || teamSpec.Graph.Nodes[0].TaskPrompt != "node task" || teamSpec.Graph.Nodes[0].Enabled == nil || *teamSpec.Graph.Nodes[0].Enabled {
		t.Fatalf("graph node state lost: %#v", teamSpec.Graph)
	}

	pack := &Pack{Manifest: ManifestSpec{APIVersion: "v1", Kind: "team", Name: "Team"}, Agents: []AgentPackSpec{agentSpec}, Teams: []TeamPackSpec{teamSpec}, AgentFiles: agentFiles}
	var archive bytes.Buffer
	if err := WritePackDeterministic(pack, &archive); err != nil {
		t.Fatal(err)
	}
	roundTrip, err := ReadPack(bytes.NewReader(archive.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if roundTrip.Agents[0].Skills.LoadMode != "once" || roundTrip.Teams[0].Graph.Nodes[0].TaskPrompt != "node task" {
		t.Fatalf("archive round trip lost fields: %#v", roundTrip)
	}
}

func TestExporterPropagatesFailures(t *testing.T) {
	baseAgent := biz.Agent{ID: "a1", AgentKey: "agent", DisplayName: "Agent"}
	missingMember := `{"mode":"sequential","members":[{"agent_id":"missing","role":"worker"}]}`
	missingNode := `{"mode":"sequential","members":[],"graph":{"nodes":[{"id":"work","type":"agent","agent_id":"missing"}]}}`
	tests := []struct {
		name string
		run  func(*Exporter) error
	}{
		{name: "position", run: func(e *Exporter) error {
			_, _, err := e.buildAgentSpec(context.Background(), biz.Agent{ID: "a1", AgentKey: "agent", PositionID: "missing"})
			return err
		}},
		{name: "tool policy", run: func(e *Exporter) error {
			_, _, err := e.buildAgentSpec(context.Background(), biz.Agent{ID: "a1", AgentKey: "agent", Settings: &biz.AgentRuntimeSettings{ToolsAllowJSON: "{"}})
			return err
		}},
		{name: "skill policy", run: func(e *Exporter) error {
			_, _, err := e.buildAgentSpec(context.Background(), biz.Agent{ID: "a1", AgentKey: "agent", Settings: &biz.AgentRuntimeSettings{SkillRuntimeJSON: "{"}})
			return err
		}},
		{name: "team member", run: func(e *Exporter) error {
			_, err := e.buildTeamSpec(context.Background(), biz.Team{TeamKey: "team", DefinitionJSON: missingMember})
			return err
		}},
		{name: "graph node", run: func(e *Exporter) error {
			_, err := e.buildTeamSpec(context.Background(), biz.Team{TeamKey: "team", DefinitionJSON: missingNode})
			return err
		}},
		{name: "team agent", run: func(e *Exporter) error {
			_, _, err := e.collectTeamAgentSpecs(context.Background(), biz.Team{DefinitionJSON: missingMember})
			return err
		}},
		{name: "linked graph", run: func(e *Exporter) error {
			_, err := e.collectGraphSpecs(context.Background(), []TeamPackSpec{{Graph: &TeamGraphPackSpec{Linked: true, LinkedGraphID: "missing"}}})
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &exporterTestRepo{agents: map[string]biz.Agent{"a1": baseAgent}, ancestorErr: errors.New("ancestor lookup failed")}
			if err := tt.run(NewExporter(repo)); err == nil {
				t.Fatal("expected export failure")
			}
		})
	}
}
