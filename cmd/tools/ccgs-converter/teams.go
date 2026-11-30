package main

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/pack"
	graphadapter "aranea-agents/internal/graph/adapter"
	"aranea-agents/internal/team"
	"aranea-agents/pkg/loggateway"
)

type teamStage struct {
	Agent       string
	Label       string
	Input       string
	Task        string
	Deliverable string
}

type teamDefinition struct {
	Key         string
	DisplayName string
	Description string
	Source      string
	Stages      []teamStage
}

func minimalTeamDefinitions() []teamDefinition {
	return []teamDefinition{
		{
			Key:         "ccgs-team-combat-safe",
			DisplayName: "CCGS Combat Safe",
			Description: "Safe linear combat design, implementation and validation workflow.",
			Source:      "team-combat",
			Stages: []teamStage{
				{Agent: "systems-designer", Label: "Combat design", Input: "Approved feature request and existing project context", Task: "Define mechanic rules, formulas, edge cases, tuning bounds and acceptance criteria", Deliverable: "design/gdd/combat-feature.md"},
				{Agent: "technical-artist", Label: "Combat presentation", Input: "Approved combat design", Task: "Specify visual feedback, VFX, shader and asset requirements without executing host tools", Deliverable: "production/combat/visual-plan.md"},
				{Agent: "gameplay-programmer", Label: "Combat implementation", Input: "Approved design and visual plan", Task: "Implement the combat mechanic and data-driven tuning in the pooled sandbox", Deliverable: "Game source changes and production/combat/implementation.md"},
				{Agent: "qa-tester", Label: "Combat validation", Input: "Implementation and acceptance criteria", Task: "Exercise acceptance criteria and edge cases, record evidence and file concrete defects", Deliverable: "production/qa/combat-validation.md"},
			},
		},
		{
			Key:         "ccgs-team-polish-safe",
			DisplayName: "CCGS Polish Safe",
			Description: "Safe linear performance, visual and QA polish workflow.",
			Source:      "team-polish",
			Stages: []teamStage{
				{Agent: "performance-analyst", Label: "Performance baseline", Input: "Current game build and performance targets", Task: "Measure frame time, memory and load costs; identify the highest-impact bottlenecks", Deliverable: "production/polish/performance-baseline.md"},
				{Agent: "technical-artist", Label: "Visual polish", Input: "Performance baseline and approved art direction", Task: "Apply budget-aware visual polish and document asset or shader changes", Deliverable: "production/polish/visual-changes.md"},
				{Agent: "qa-tester", Label: "Polish validation", Input: "Polished build and performance targets", Task: "Run regression and browser QA, retain screenshots and verify performance did not regress", Deliverable: "production/qa/polish-validation.md"},
			},
		},
	}
}

func fullTeamDefinitions() []teamDefinition {
	return []teamDefinition{
		{
			Key: "ccgs-team-combat", DisplayName: "CCGS Combat", Description: "Design, implement and validate a combat feature through a deterministic worker pipeline.", Source: "team-combat",
			Stages: []teamStage{
				{Agent: "systems-designer", Label: "Combat design", Input: "Feature request and project context", Task: "Define mechanic rules, formulas, edge cases, tuning bounds and acceptance criteria", Deliverable: "design/gdd/combat-feature.md"},
				{Agent: "engine-programmer", Label: "Engine architecture", Input: "Combat design", Task: "Validate engine-native architecture, interfaces and integration points", Deliverable: "docs/architecture/combat-engine-notes.md"},
				{Agent: "technical-artist", Label: "Combat VFX", Input: "Approved architecture", Task: "Implement or specify VFX, shaders and visual feedback within the asset budget", Deliverable: "Combat visual assets and production/combat/visual-notes.md"},
				{Agent: "sound-designer", Label: "Combat audio", Input: "Approved mechanic and visual plan", Task: "Define audio events, impact sounds and mix requirements", Deliverable: "production/combat/audio-events.md"},
				{Agent: "ai-programmer", Label: "Combat AI", Input: "Approved mechanic and architecture", Task: "Implement NPC or enemy reactions and document AI states and tuning", Deliverable: "Combat AI source and production/combat/ai-notes.md"},
				{Agent: "gameplay-programmer", Label: "Combat integration", Input: "Design, architecture, VFX, audio and AI outputs", Task: "Integrate the combat mechanic, expose tuning knobs and verify existing-system compatibility", Deliverable: "Integrated game source and production/combat/implementation.md"},
				{Agent: "qa-tester", Label: "Combat QA", Input: "Integrated implementation and acceptance criteria", Task: "Write and execute tests for acceptance criteria and edge cases; retain evidence and defects", Deliverable: "production/qa/combat-validation.md"},
			},
		},
		{
			Key: "ccgs-team-qa-plan", DisplayName: "CCGS QA Plan", Description: "Turn in-scope stories into a risk-based QA strategy and test matrix.", Source: "team-qa",
			Stages: []teamStage{
				{Agent: "qa-tester", Label: "Scope and evidence inventory", Input: "Sprint or feature scope and current project files", Task: "Inventory stories, acceptance criteria, existing evidence and open defects; identify missing inputs", Deliverable: "production/qa/scope-inventory.md"},
				{Agent: "systems-designer", Label: "Acceptance review", Input: "Scope inventory", Task: "Review acceptance criteria for ambiguity and identify system risks that require explicit tests", Deliverable: "production/qa/acceptance-review.md"},
				{Agent: "analytics-engineer", Label: "Test matrix", Input: "Scope and acceptance review", Task: "Build a traceable automated and manual test matrix with entry and exit criteria", Deliverable: "production/qa/qa-plan.md"},
			},
		},
		{
			Key: "ccgs-team-qa-execute", DisplayName: "CCGS QA Execute", Description: "Execute the QA matrix, automate regression checks and assemble evidence.", Source: "team-qa",
			Stages: []teamStage{
				{Agent: "analytics-engineer", Label: "Test instrumentation", Input: "Approved QA plan and current build", Task: "Prepare deterministic test instrumentation and result collection in the sandbox", Deliverable: "production/qa/test-harness-notes.md"},
				{Agent: "qa-tester", Label: "Functional QA", Input: "Test harness and QA plan", Task: "Execute functional, integration and edge-case checks; record actual results and defects", Deliverable: "production/qa/execution-results.md"},
				{Agent: "tools-programmer", Label: "Regression automation", Input: "Execution results and reproducible failures", Task: "Automate repeatable regression checks without weakening test assertions", Deliverable: "tests/ and production/qa/regression-notes.md"},
				{Agent: "performance-analyst", Label: "QA evidence", Input: "Functional results, regression checks and performance targets", Task: "Measure performance impact and assemble screenshots, logs and a traceable evidence summary", Deliverable: "production/qa/evidence-summary.md"},
			},
		},
		{
			Key: "ccgs-team-release-candidate", DisplayName: "CCGS Release Candidate", Description: "Build and verify a release candidate without tagging, pushing, deploying or publishing.", Source: "team-release",
			Stages: []teamStage{
				{Agent: "security-engineer", Label: "Security review", Input: "Candidate scope and project manifests", Task: "Review dependencies, secrets handling, input boundaries and network exposure; do not exploit external systems", Deliverable: "production/releases/security-review.md"},
				{Agent: "devops-engineer", Label: "Candidate build", Input: "Security review and approved source", Task: "Build reproducible local candidate artifacts in the pooled sandbox and record checksums", Deliverable: "artifacts/release-candidate/ and production/releases/build.md"},
				{Agent: "qa-tester", Label: "Artifact verification", Input: "Candidate artifacts and checksums", Task: "Verify artifact integrity, smoke behavior and regression results without release side effects", Deliverable: "production/releases/artifact-verification.md"},
			},
		},
		{
			Key: "ccgs-team-release-review", DisplayName: "CCGS Release Review", Description: "Produce a release recommendation only; all publication and deployment remain human actions.", Source: "team-release",
			Stages: []teamStage{
				{Agent: "qa-tester", Label: "Quality review", Input: "Candidate verification and known defects", Task: "Assess regression evidence and open defects against the release quality gate", Deliverable: "production/releases/quality-review.md"},
				{Agent: "security-engineer", Label: "Risk review", Input: "Quality review and security findings", Task: "Assess unresolved security and privacy risks and state blocking conditions", Deliverable: "production/releases/risk-review.md"},
				{Agent: "performance-analyst", Label: "Release recommendation", Input: "Quality, risk and performance evidence", Task: "Compare benchmarks with targets and draft GO, CONCERNS or NO-GO rationale", Deliverable: "production/releases/release-recommendation.md"},
			},
		},
		{
			Key: "ccgs-team-ui", DisplayName: "CCGS UI", Description: "Design, implement and validate an accessible game UI flow.", Source: "team-ui",
			Stages: []teamStage{
				{Agent: "ux-designer", Label: "UX flow", Input: "Feature request and player journey", Task: "Define user flow, states, error recovery and interaction requirements", Deliverable: "design/ui/ux-flow.md"},
				{Agent: "ui-programmer", Label: "Engine UI", Input: "Approved UX flow", Task: "Implement engine-native UI structure, bindings and state transitions", Deliverable: "UI source and production/ui/engine-notes.md"},
				{Agent: "gameplay-programmer", Label: "UI integration", Input: "Engine UI implementation", Task: "Connect UI actions to gameplay systems and preserve existing behavior", Deliverable: "production/ui/integration.md"},
				{Agent: "accessibility-specialist", Label: "Accessibility review", Input: "Integrated UI flow", Task: "Check keyboard access, focus order, contrast, target size and readable state feedback", Deliverable: "production/ui/accessibility-review.md"},
				{Agent: "technical-artist", Label: "Visual QA", Input: "Accessible integrated UI", Task: "Capture visual evidence and verify layout, hierarchy and asset consistency", Deliverable: "production/qa/ui-visual-evidence.md"},
			},
		},
		{
			Key: "ccgs-team-audio-design", DisplayName: "CCGS Audio Design", Description: "Create an audio direction and implementation-ready sound plan.", Source: "team-audio",
			Stages: []teamStage{
				{Agent: "sound-designer", Label: "Audio direction", Input: "Game brief and audio references", Task: "Define the audio direction, event taxonomy and priority rules", Deliverable: "design/audio/audio-direction.md"},
				{Agent: "technical-artist", Label: "Sound assets", Input: "Audio direction", Task: "Prepare or specify sound assets, naming, formats and asset-budget constraints", Deliverable: "assets/audio/ and production/audio/asset-notes.md"},
				{Agent: "performance-analyst", Label: "Mix and budget plan", Input: "Audio direction and assets", Task: "Define mix targets, voice limits, memory budgets and validation measurements", Deliverable: "production/audio/mix-budget.md"},
			},
		},
		{
			Key: "ccgs-team-audio-integration", DisplayName: "CCGS Audio Integration", Description: "Integrate audio events and validate runtime behavior and cost.", Source: "team-audio",
			Stages: []teamStage{
				{Agent: "performance-analyst", Label: "Runtime audio baseline", Input: "Current build and audio budget", Task: "Measure active voices, decode cost and memory before integration", Deliverable: "production/audio/runtime-baseline.md"},
				{Agent: "gameplay-programmer", Label: "Audio integration", Input: "Mix plan and runtime baseline", Task: "Wire audio events to gameplay state and implement volume and priority controls", Deliverable: "Audio integration source and production/audio/integration.md"},
				{Agent: "qa-tester", Label: "Audio QA", Input: "Integrated build and event list", Task: "Verify event triggering, interruption, looping, mute behavior and runtime budgets", Deliverable: "production/qa/audio-validation.md"},
			},
		},
		{
			Key: "ccgs-team-level", DisplayName: "CCGS Level", Description: "Build and validate a level from world and systems constraints.", Source: "team-level",
			Stages: []teamStage{
				{Agent: "world-builder", Label: "World layout", Input: "Level brief and world constraints", Task: "Block out navigation, landmarks, encounters and pacing", Deliverable: "design/levels/world-layout.md"},
				{Agent: "systems-designer", Label: "Systems review", Input: "World layout", Task: "Validate progression, difficulty, resource loops and system dependencies", Deliverable: "design/levels/systems-review.md"},
				{Agent: "accessibility-specialist", Label: "Accessibility constraints", Input: "World and systems review", Task: "Define navigation, readability, input and difficulty-accessibility requirements", Deliverable: "design/levels/accessibility-requirements.md"},
				{Agent: "level-designer", Label: "Level implementation", Input: "Approved layout and constraints", Task: "Implement the level, encounters, tuning and navigation in the sandbox", Deliverable: "Level source and production/levels/implementation.md"},
				{Agent: "qa-tester", Label: "Level QA", Input: "Implemented level and acceptance criteria", Task: "Test completion paths, failure recovery, navigation, performance and accessibility requirements", Deliverable: "production/qa/level-validation.md"},
			},
		},
		{
			Key: "ccgs-team-live-ops", DisplayName: "CCGS Live Ops", Description: "Prepare an evidence-based live-ops plan without contacting players or publishing content.", Source: "team-live-ops",
			Stages: []teamStage{
				{Agent: "economy-designer", Label: "Economy plan", Input: "Game economy and live-ops objective", Task: "Define rewards, sinks, safeguards and expected player impact", Deliverable: "design/live-ops/economy-plan.md"},
				{Agent: "analytics-engineer", Label: "Measurement plan", Input: "Economy plan", Task: "Define event instrumentation, metrics, cohorts and rollback thresholds", Deliverable: "production/live-ops/measurement-plan.md"},
				{Agent: "writer", Label: "Player content", Input: "Approved live-ops plan", Task: "Draft clear player-facing content as an unpublished workspace artifact", Deliverable: "production/live-ops/content-draft.md"},
				{Agent: "community-manager", Label: "Community review", Input: "Unpublished content draft", Task: "Review clarity, support impact and community risks; do not send or post messages", Deliverable: "production/live-ops/community-review.md"},
				{Agent: "live-ops-designer", Label: "Launch recommendation", Input: "Economy, measurement, content and community reviews", Task: "Assemble a rollout plan with owners, monitoring and rollback criteria; do not publish", Deliverable: "production/live-ops/rollout-plan.md"},
			},
		},
		{
			Key: "ccgs-team-narrative", DisplayName: "CCGS Narrative", Description: "Develop and integrate narrative content through a linear writing workflow.", Source: "team-narrative",
			Stages: []teamStage{
				{Agent: "world-builder", Label: "Narrative world", Input: "World brief and canon constraints", Task: "Define locations, factions, history and narrative constraints", Deliverable: "design/narrative/world-bible.md"},
				{Agent: "level-designer", Label: "Narrative integration", Input: "World bible and level context", Task: "Map story beats to playable spaces, progression and interaction points", Deliverable: "design/narrative/level-integration.md"},
				{Agent: "writer", Label: "Narrative draft", Input: "World bible and integration map", Task: "Write dialogue, quests and environmental narrative with consistent canon and clear player choices", Deliverable: "production/narrative/draft.md"},
			},
		},
		{
			Key: "ccgs-team-polish", DisplayName: "CCGS Polish", Description: "Profile, polish and validate a release-ready game build.", Source: "team-polish",
			Stages: []teamStage{
				{Agent: "performance-analyst", Label: "Performance profile", Input: "Current build and target budgets", Task: "Profile CPU, GPU, memory and load costs and rank concrete bottlenecks", Deliverable: "production/polish/performance-profile.md"},
				{Agent: "technical-artist", Label: "Visual polish", Input: "Performance profile and art direction", Task: "Apply visual polish within measured performance and asset budgets", Deliverable: "production/polish/visual-changes.md"},
				{Agent: "sound-designer", Label: "Audio polish", Input: "Visual changes and audio direction", Task: "Refine audio events, mix and feedback within the audio budget", Deliverable: "production/polish/audio-changes.md"},
				{Agent: "engine-programmer", Label: "Engine optimization", Input: "Ranked bottlenecks and polished build", Task: "Implement targeted engine or tools optimizations and document before/after measurements", Deliverable: "production/polish/engine-optimizations.md"},
				{Agent: "qa-tester", Label: "Polish regression", Input: "Optimized build and target budgets", Task: "Run full regression, browser QA and performance verification; retain evidence", Deliverable: "production/qa/polish-validation.md"},
			},
		},
	}
}

func allTeamDefinitions() []teamDefinition {
	defs := append(minimalTeamDefinitions(), fullTeamDefinitions()...)
	sort.Slice(defs, func(i, j int) bool { return defs[i].Key < defs[j].Key })
	return defs
}

func teamSourcePath(def teamDefinition) string {
	return ".claude/skills/" + def.Source + "/SKILL.md"
}

func (def teamDefinition) packSpec() pack.TeamPackSpec {
	enabled := true
	spec := pack.TeamPackSpec{
		Key:                    def.Key,
		DisplayName:            def.DisplayName,
		Description:            def.Description,
		Mode:                   "sequential",
		MaxConcurrency:         1,
		RunTimeoutSec:          1800,
		TurnTimeoutSec:         600,
		EnableCheckpoint:       true,
		RuntimeEngine:          "graph",
		TeamGraphRuntime:       true,
		SharedProjectWorkspace: true,
		OwnershipKind:          "ecosystem_preset",
		Source:                 "imported",
		Graph: &pack.TeamGraphPackSpec{
			Layout: "sequential",
			Nodes:  make([]pack.TeamGraphNodeSpec, 0, len(def.Stages)+2),
		},
	}
	spec.Graph.Nodes = append(spec.Graph.Nodes, pack.TeamGraphNodeSpec{ID: "start", Type: "start", Label: "Start"})
	for i, stage := range def.Stages {
		order := i + 1
		nodeID := fmt.Sprintf("stage-%d", order)
		agentKey := "ccgs-" + stage.Agent + "__general"
		prompt := renderStagePrompt(def, stage)
		spec.Members = append(spec.Members, pack.TeamMemberPackSpec{
			AgentKey: agentKey, Role: "worker", Name: stage.Label, TaskPrompt: prompt, Enabled: &enabled, SortOrder: order,
		})
		spec.Graph.Nodes = append(spec.Graph.Nodes, pack.TeamGraphNodeSpec{ID: nodeID, Type: "agent", Label: stage.Label, AgentKey: agentKey, Role: "worker"})
	}
	spec.Graph.Nodes = append(spec.Graph.Nodes, pack.TeamGraphNodeSpec{ID: "end", Type: "end", Label: "End"})
	spec.Graph.Edges = append(spec.Graph.Edges, pack.TeamGraphEdgeSpec{ID: "start-to-1", Source: "start", Target: "stage-1"})
	for i := 1; i < len(def.Stages); i++ {
		spec.Graph.Edges = append(spec.Graph.Edges, pack.TeamGraphEdgeSpec{ID: fmt.Sprintf("flow-%d", i), Source: fmt.Sprintf("stage-%d", i), Target: fmt.Sprintf("stage-%d", i+1)})
	}
	spec.Graph.Edges = append(spec.Graph.Edges, pack.TeamGraphEdgeSpec{ID: "last-to-end", Source: fmt.Sprintf("stage-%d", len(def.Stages)), Target: "end"})
	return spec
}

func renderStagePrompt(def teamDefinition, stage teamStage) string {
	prompt := fmt.Sprintf("Stage: %s\nInput: %s\nTask: %s\nDeliverable: %s\nWork only in the shared Team project workspace. Read predecessor artifacts before producing output. Game code and helper scripts run only in the pooled sandbox. The host shared workspace is staged one-way to /tmp/game-web-project; persist source edits with host file tools and run browser QA with node /opt/aranea/run-qa.mjs. Claude Code Hooks, host shell, direct browser tools and dynamic subagents are unavailable.", stage.Label, stage.Input, stage.Task, stage.Deliverable)
	if def.Source == "team-release" || def.Source == "team-live-ops" {
		prompt += "\nRelease/live-ops boundary: do not create git tags, push commits, deploy, publish, contact players or send external messages. Produce local review artifacts only."
	}
	return prompt
}

func validateTeamDefinitions(ctx context.Context, defs []teamDefinition, availableAgents map[string]bool) error {
	seenTeams := make(map[string]bool, len(defs))
	for _, def := range defs {
		if seenTeams[def.Key] {
			return fmt.Errorf("duplicate team key %s", def.Key)
		}
		seenTeams[def.Key] = true
		if len(def.Stages) < 2 {
			return fmt.Errorf("team %s must contain at least two stages", def.Key)
		}
		seenAgents := make(map[string]bool, len(def.Stages))
		for _, stage := range def.Stages {
			if isGovernanceRole(stage.Agent) {
				return fmt.Errorf("team %s uses governance role %s as worker", def.Key, stage.Agent)
			}
			if _, ok := workerDepartments[stage.Agent]; !ok {
				return fmt.Errorf("team %s uses unknown worker %s", def.Key, stage.Agent)
			}
			if seenAgents[stage.Agent] {
				return fmt.Errorf("team %s repeats worker %s", def.Key, stage.Agent)
			}
			seenAgents[stage.Agent] = true
			if !availableAgents["ccgs-"+stage.Agent+"__general"] {
				return fmt.Errorf("team %s references unavailable agent %s", def.Key, stage.Agent)
			}
		}
		spec := def.packSpec()
		if len(spec.Graph.Nodes) != len(def.Stages)+2 || len(spec.Graph.Edges) != len(def.Stages)+1 {
			return fmt.Errorf("team %s graph shape is not linear", def.Key)
		}
		ospec := biz.OrchestrationSpec{
			Version: 2, Mode: spec.Mode, MaxConcurrency: spec.MaxConcurrency, RunTimeoutSec: spec.RunTimeoutSec,
			TurnTimeoutSec: spec.TurnTimeoutSec, EnableCheckpoint: spec.EnableCheckpoint,
			RuntimeEngine: spec.RuntimeEngine, TeamGraphRuntime: spec.TeamGraphRuntime,
			Graph: &biz.EmbeddedGraphSpec{Version: 1, Layout: spec.Graph.Layout},
		}
		for _, member := range spec.Members {
			ospec.Members = append(ospec.Members, biz.OrchestrationMember{AgentID: member.AgentKey, Role: member.Role, Name: member.Name, TaskPrompt: member.TaskPrompt, EnabledPtr: member.Enabled, SortOrder: member.SortOrder})
		}
		for _, node := range spec.Graph.Nodes {
			ospec.Graph.Nodes = append(ospec.Graph.Nodes, biz.EmbeddedGraphNodeSpec{ID: node.ID, Type: node.Type, Label: node.Label, AgentID: node.AgentKey, Role: node.Role})
		}
		for _, edge := range spec.Graph.Edges {
			ospec.Graph.Edges = append(ospec.Graph.Edges, biz.EmbeddedGraphEdgeSpec{ID: edge.ID, Source: edge.Source, Target: edge.Target})
		}
		raw, err := biz.OrchestrationSpecToDefinitionJSON(ospec)
		if err != nil {
			return fmt.Errorf("serialize team %s: %w", def.Key, err)
		}
		parsed, err := team.ParseDefinition(raw)
		if err != nil {
			return fmt.Errorf("parse team %s: %w", def.Key, err)
		}
		cfg, _, err := team.CompileToGraphBuildConfigFromJSON(parsed, raw, func(id string) string { return id }, loggateway.NewNoop())
		if err != nil {
			return fmt.Errorf("compile team %s: %w", def.Key, err)
		}
		validation := graphadapter.ValidateBizGraphBuildConfig(ctx, cfg, func(context.Context, string) bool { return true })
		if len(validation.Errors) > 0 {
			return fmt.Errorf("validate team %s graph: %v", def.Key, validation.Errors)
		}
		if len(cfg.Nodes) != len(def.Stages) || cfg.EntryPoint != "stage-1" || cfg.FinishPoint != fmt.Sprintf("stage-%d", len(def.Stages)) {
			return fmt.Errorf("team %s compiled graph does not match declared stages", def.Key)
		}
		for i, stage := range def.Stages {
			if cfg.Nodes[i].AgentName != "ccgs-"+stage.Agent+"__general" {
				return fmt.Errorf("team %s stage %d resolves wrong agent", def.Key, i+1)
			}
		}
	}
	return nil
}

func teamLoweringRecords() []teamLoweringRecord {
	bySource := make(map[string]*teamLoweringRecord)
	for _, def := range allTeamDefinitions() {
		record := bySource[def.Source]
		if record == nil {
			record = &teamLoweringRecord{Source: teamSourcePath(def)}
			bySource[def.Source] = record
		}
		record.Generated = appendUnique(record.Generated, def.Key)
		for _, strategy := range []string{"linear-sequential", "explicit-start-end", "worker-only", "shared-project-workspace"} {
			record.Strategies = appendUnique(record.Strategies, strategy)
		}
		if def.Source == "team-release" || def.Source == "team-live-ops" {
			record.Strategies = appendUnique(record.Strategies, "external-side-effects-disabled")
		}
	}
	keys := make([]string, 0, len(bySource))
	for source := range bySource {
		keys = append(keys, source)
	}
	sort.Strings(keys)
	out := make([]teamLoweringRecord, 0, len(keys))
	for _, source := range keys {
		sort.Strings(bySource[source].Generated)
		sort.Strings(bySource[source].Strategies)
		out = append(out, *bySource[source])
	}
	return out
}

func validateTeamPackSpecs(defs []teamDefinition) error {
	for _, def := range defs {
		spec := def.packSpec()
		data, err := json.Marshal(spec)
		if err != nil {
			return fmt.Errorf("marshal team %s: %w", def.Key, err)
		}
		var roundTrip pack.TeamPackSpec
		if err := json.Unmarshal(data, &roundTrip); err != nil {
			return fmt.Errorf("round-trip team %s: %w", def.Key, err)
		}
		if len(roundTrip.Members) != len(def.Stages) || len(roundTrip.Graph.Nodes) != len(def.Stages)+2 {
			return fmt.Errorf("team %s pack round-trip lost stages", def.Key)
		}
		for i, stage := range def.Stages {
			if !strings.Contains(roundTrip.Members[i].TaskPrompt, stage.Deliverable) {
				return fmt.Errorf("team %s stage %d lost deliverable contract", def.Key, i+1)
			}
		}
	}
	return nil
}
