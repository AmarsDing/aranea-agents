package main

import (
	"strings"
	"testing"

	"aranea-agents/internal/biz/pack"
)

func syntheticAgentTree(t *testing.T, slug, body string) *sourceTree {
	t.Helper()
	rel := ".claude/agents/" + slug + ".md"
	data := []byte("---\nname: " + slug + "\ndescription: Test role\ntools: Read, Glob, Grep, Write, Edit, Bash, Agent, WebFetch\nmodel: inherit\nmaxTurns: 20\nfuture-field: kept\n---\n" + body)
	tree := &sourceTree{Version: upstreamVersion, Commit: strings.Repeat("a", 40), ByPath: map[string]*sourceFile{}}
	tree.ByPath[rel] = &sourceFile{Path: rel, Data: data, SHA256: strings.Repeat("b", 64), Size: int64(len(data))}
	tree.Files = []*sourceFile{tree.ByPath[rel]}
	return tree
}

func TestParseAgentFlattensDepartmentKey(t *testing.T) {
	tree := syntheticAgentTree(t, "analytics-engineer", "You analyze data.\n")
	agent, err := parseAgent(tree, "analytics-engineer")
	if err != nil {
		t.Fatal(err)
	}
	if agent.PositionKey != "ccgs-game-studio/engineering-data/ccgs-analytics-engineer" {
		t.Fatalf("PositionKey = %q", agent.PositionKey)
	}
	company, department, position, err := pack.ParseOrgKeyPath(agent.PositionKey)
	if err != nil || company != studioCompanyKey || department != "engineering-data" || position != "ccgs-analytics-engineer" {
		t.Fatalf("unexpected taxonomy path: %q %q %q %v", company, department, position, err)
	}
}

func TestBuildAgentPackPreservesEverySectionAndAppliesSafePolicy(t *testing.T) {
	body := "You are the test agent.\n\n### Collaboration Protocol\n\nCoordinate explicitly.\n\n## Unknown Specialist Section\n\nRetain this uncommon heading.\n\n## Core Responsibilities\n\nOwn the result.\n\n## Code Standards\n\nFollow the approved design.\n"
	tree := syntheticAgentTree(t, "gameplay-programmer", body)
	source, err := parseAgent(tree, "gameplay-programmer")
	if err != nil {
		t.Fatal(err)
	}
	p, err := buildPack(tree, "minimal", []*agentSpec{source}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := validatePackRoundTrip(p); err != nil {
		t.Fatal(err)
	}
	if len(p.Agents) != 1 || len(p.Agents[0].Skills.Allowed) == 0 {
		t.Fatalf("unexpected pack contents: %+v", p.Agents)
	}
	spec := p.Agents[0]
	if spec.CodeExecutor != "sandbox" || spec.ToolsProfile != "coding" || spec.SystemPromptMode != "complete" {
		t.Fatalf("unsafe execution settings: %+v", spec)
	}
	for _, tool := range spec.ToolsAllow {
		switch tool {
		case "read_file", "search_file", "search_content", "save_file", "diff_edit", "codeexec", "use_skill", "todo_write":
		default:
			t.Fatalf("minimal pack granted unexpected tool %q", tool)
		}
	}
	denied := strings.Join(spec.ToolsDeny, ",")
	for _, want := range []string{"group:runtime", "shell_exec", "claude_code", "group:browser", "group:subagent", "group:messaging", "group:web"} {
		if !strings.Contains(denied, want) {
			t.Fatalf("minimal pack does not deny %q: %s", want, denied)
		}
	}
	files := p.AgentFiles[spec.Key]
	var combined strings.Builder
	for _, name := range []string{"IDENTITY.md", "COMMUNICATION.md", "EXTRA.md", "MISSION.md", "RULE.md", "CCGS-PROVENANCE.md"} {
		if strings.TrimSpace(files[name]) == "" {
			t.Fatalf("missing prompt file %s", name)
		}
	}
	for _, content := range files {
		combined.WriteString(content)
	}
	for _, section := range splitMarkdownSections(source.Body) {
		if strings.TrimSpace(section.Body) != "" && !strings.Contains(combined.String(), strings.TrimSpace(section.Body)) {
			t.Fatalf("source section %q was lost", section.Heading)
		}
	}
	if !strings.Contains(files["EXTRA.md"], "Unknown Specialist Section") || !strings.Contains(files["CCGS-PROVENANCE.md"], "future-field: kept") {
		t.Fatal("unknown section or frontmatter was not preserved")
	}
}

func TestBuildPackRoundTripPreservesSharedWorkspaceTeam(t *testing.T) {
	tree := syntheticAgentTree(t, "systems-designer", "Design systems.\n")
	designer, err := parseAgent(tree, "systems-designer")
	if err != nil {
		t.Fatal(err)
	}
	qaRel := ".claude/agents/qa-tester.md"
	qaData := []byte("---\nname: qa-tester\ndescription: Test QA\ntools: Read, Write, Bash\n---\nValidate systems.\n")
	tree.ByPath[qaRel] = &sourceFile{Path: qaRel, Data: qaData, SHA256: strings.Repeat("c", 64), Size: int64(len(qaData))}
	tree.Files = append(tree.Files, tree.ByPath[qaRel])
	qa, err := parseAgent(tree, "qa-tester")
	if err != nil {
		t.Fatal(err)
	}
	defs := []teamDefinition{{
		Key: "ccgs-team-test", DisplayName: "Test", Description: "Test linear team", Source: "team-qa",
		Stages: []teamStage{
			{Agent: "systems-designer", Label: "Design", Task: "Design", Deliverable: "design.md"},
			{Agent: "qa-tester", Label: "QA", Task: "Validate", Deliverable: "qa.md"},
		},
	}}
	p, err := buildPack(tree, "full", []*agentSpec{designer, qa}, defs, []string{"ccgs-template-library"})
	if err != nil {
		t.Fatal(err)
	}
	if err := validatePackRoundTrip(p); err != nil {
		t.Fatal(err)
	}
	if len(p.Teams) != 1 || !p.Teams[0].SharedProjectWorkspace || len(p.Teams[0].Members) != 2 {
		t.Fatalf("shared workspace team was not preserved: %+v", p.Teams)
	}
	if p.Teams[0].Graph.Nodes[0].ID != "start" || p.Teams[0].Graph.Nodes[len(p.Teams[0].Graph.Nodes)-1].ID != "end" {
		t.Fatal("team graph is missing explicit decorations")
	}
}

func TestBuildAgentPack_WebFetchDoesNotGrantEntireWebGroup(t *testing.T) {
	tree := syntheticAgentTree(t, "gameplay-programmer", "Build the game.\n")
	source, err := parseAgent(tree, "gameplay-programmer")
	if err != nil {
		t.Fatal(err)
	}
	spec, _, err := buildAgentPack(tree, source, "full", nil)
	if err != nil {
		t.Fatal(err)
	}
	allow := make(map[string]bool, len(spec.ToolsAllow))
	for _, key := range spec.ToolsAllow {
		allow[key] = true
	}
	if !allow["web_fetch"] {
		t.Fatalf("web_fetch missing from allow list: %v", spec.ToolsAllow)
	}
	deny := make(map[string]bool, len(spec.ToolsDeny))
	for _, key := range spec.ToolsDeny {
		deny[key] = true
	}
	if deny["group:web"] {
		t.Fatalf("explicit web_fetch must not be blocked by group:web: %v", spec.ToolsDeny)
	}
	for _, key := range []string{"web_research", "duckduckgo_search", "gemini_web_fetch", "google_search", "arxiv_search", "wikipedia_search"} {
		if !deny[key] {
			t.Errorf("non-explicit web tool %q is not denied: %v", key, spec.ToolsDeny)
		}
	}
}

func TestPromptFileClassification(t *testing.T) {
	cases := map[string]string{
		"Collaboration Protocol":        "COMMUNICATION.md",
		"Drafting Workflow":             "WORKFLOW.md",
		"Accessibility Audit Checklist": "DELIVERABLES.md",
		"Core Responsibilities":         "MISSION.md",
		"What This Agent Must NOT Do":   "RULE.md",
		"Engine Version Safety":         "RULE.md",
		"Technical Expertise":           "CAPABILITIES.md",
		"Identity":                      "IDENTITY.md",
		"Completely New Section":        "EXTRA.md",
	}
	for heading, want := range cases {
		if got := promptFileForHeading(heading); got != want {
			t.Errorf("promptFileForHeading(%q) = %q, want %q", heading, got, want)
		}
	}
}
