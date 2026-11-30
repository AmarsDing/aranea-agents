package main

import (
	"bytes"
	"context"
	"fmt"
	"path"
	"sort"
	"strings"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/pack"
	"gopkg.in/yaml.v3"
)

const studioCompanyKey = "ccgs-game-studio"

var minimalAgentSkills = map[string][]string{
	"systems-designer":    {"quick-design", "map-systems", "balance-check", "team-combat", "team-polish"},
	"gameplay-programmer": {"prototype", "dev-story", "code-review", "team-combat"},
	"qa-tester":           {"qa-plan", "bug-report", "playtest-report", "smoke-check", "team-combat", "team-polish"},
	"technical-artist":    {"asset-spec", "asset-audit", "art-bible", "team-combat", "team-polish"},
	"performance-analyst": {"perf-profile", "test-evidence-review", "team-polish"},
}

func parseAgentSet(tree *sourceTree) ([]*agentSpec, error) {
	slugs := make([]string, 0)
	for _, file := range tree.Files {
		if path.Dir(file.Path) != ".claude/agents" || !strings.HasSuffix(file.Path, ".md") {
			continue
		}
		slugs = append(slugs, strings.TrimSuffix(path.Base(file.Path), ".md"))
	}
	sort.Strings(slugs)
	if len(slugs) != 49 {
		return nil, fmt.Errorf("expected 49 upstream agents, got %d", len(slugs))
	}
	workers := make([]*agentSpec, 0, len(workerDepartments))
	governanceCount := 0
	for _, slug := range slugs {
		if isGovernanceRole(slug) {
			governanceCount++
			continue
		}
		if _, ok := workerDepartments[slug]; !ok {
			return nil, fmt.Errorf("agent %s has no worker or governance taxonomy", slug)
		}
		agent, err := parseAgent(tree, slug)
		if err != nil {
			return nil, err
		}
		workers = append(workers, agent)
	}
	if governanceCount != 11 || len(workers) != 38 {
		return nil, fmt.Errorf("expected 38 workers and 11 governance roles, got %d and %d", len(workers), governanceCount)
	}
	sort.Slice(workers, func(i, j int) bool { return workers[i].Slug < workers[j].Slug })
	return workers, nil
}

func buildGameStudioPacks(tree *sourceTree, packages []*skillPackage) (map[string]*pack.Pack, error) {
	workers, err := parseAgentSet(tree)
	if err != nil {
		return nil, err
	}
	bySlug := make(map[string]*agentSpec, len(workers))
	for _, agent := range workers {
		bySlug[agent.Slug] = agent
	}
	minimalAgents := make([]*agentSpec, 0, len(minimalAgentSlugs))
	for _, slug := range minimalAgentSlugs {
		agent := bySlug[slug]
		if agent == nil {
			return nil, fmt.Errorf("minimal agent %s is missing", slug)
		}
		minimalAgents = append(minimalAgents, agent)
	}
	allSkillSlugs := make([]string, 0, len(packages))
	for _, pkg := range packages {
		allSkillSlugs = append(allSkillSlugs, pkg.Slug)
	}
	sort.Strings(allSkillSlugs)
	minimal, err := buildPack(tree, "minimal", minimalAgents, minimalTeamDefinitions(), nil)
	if err != nil {
		return nil, err
	}
	full, err := buildPack(tree, "full", workers, fullTeamDefinitions(), allSkillSlugs)
	if err != nil {
		return nil, err
	}
	return map[string]*pack.Pack{"minimal": minimal, "full": full}, nil
}

func buildPack(tree *sourceTree, profile string, agents []*agentSpec, teams []teamDefinition, dependencySkills []string) (*pack.Pack, error) {
	if profile != "minimal" && profile != "full" {
		return nil, fmt.Errorf("unsupported pack profile %q", profile)
	}
	sort.Slice(agents, func(i, j int) bool { return agents[i].Slug < agents[j].Slug })
	sort.Slice(teams, func(i, j int) bool { return teams[i].Key < teams[j].Key })
	available := make(map[string]bool, len(agents))
	for _, agent := range agents {
		available[agent.AgentKey] = true
	}
	if err := validateTeamDefinitions(context.Background(), teams, available); err != nil {
		return nil, err
	}
	if err := validateTeamPackSpecs(teams); err != nil {
		return nil, err
	}
	p := &pack.Pack{
		Manifest: pack.ManifestSpec{
			APIVersion:       "v1",
			Kind:             "industry",
			Name:             "ccgs-game-studio-" + profile,
			Description:      "Claude Code Game Studios " + profile + " game-development organization and safe linear workflows.",
			Version:          tree.Version,
			Author:           "Donchitos",
			Source:           upstreamRepo,
			SourceCommit:     tree.Commit,
			License:          "MIT",
			Profile:          profile,
			GeneratorVersion: generatorVersion,
			Contents:         &pack.PackContents{Organization: true},
		},
		Organization: buildOrganization(agents),
		AgentFiles:   make(map[string]map[string]string),
	}
	skillDependencies := make(map[string]bool)
	for _, source := range agents {
		spec, files, err := buildAgentPack(tree, source, profile, teams)
		if err != nil {
			return nil, err
		}
		p.Agents = append(p.Agents, spec)
		p.AgentFiles[spec.Key] = files
		p.Manifest.Contents.Agents = append(p.Manifest.Contents.Agents, pack.PackContentRef{Key: spec.Key})
		for _, skill := range spec.Skills.Allowed {
			skillDependencies[skill] = true
		}
	}
	for _, skill := range dependencySkills {
		skillDependencies[skill] = true
	}
	p.Manifest.Dependencies = &pack.PackDependencies{Skills: sortedKeys(skillDependencies)}
	for _, def := range teams {
		spec := def.packSpec()
		p.Teams = append(p.Teams, spec)
		p.Manifest.Contents.Teams = append(p.Manifest.Contents.Teams, pack.PackContentRef{Key: spec.Key})
	}
	sort.Slice(p.Manifest.Contents.Agents, func(i, j int) bool { return p.Manifest.Contents.Agents[i].Key < p.Manifest.Contents.Agents[j].Key })
	sort.Slice(p.Manifest.Contents.Teams, func(i, j int) bool { return p.Manifest.Contents.Teams[i].Key < p.Manifest.Contents.Teams[j].Key })
	result, err := pack.Validate(context.Background(), p, nil)
	if err != nil {
		return nil, fmt.Errorf("validate %s pack: %w", profile, err)
	}
	if !result.Valid || len(result.Errors) != 0 {
		return nil, fmt.Errorf("validate %s pack: valid=%t errors=%v", profile, result.Valid, result.Errors)
	}
	return p, nil
}

func buildOrganization(agents []*agentSpec) *pack.OrganizationPackSpec {
	departmentNames := make(map[string]string)
	departmentAgents := make(map[string][]*agentSpec)
	governanceByDepartment := make(map[string][]string)
	for _, agent := range agents {
		departmentAgents[agent.DepartmentKey] = append(departmentAgents[agent.DepartmentKey], agent)
		departmentNames[agent.DepartmentKey] = agent.Department
	}
	for role, department := range governanceRoles {
		if department == "company" {
			continue
		}
		key := departmentKey(department)
		governanceByDepartment[key] = append(governanceByDepartment[key], role)
		if _, ok := departmentNames[key]; !ok {
			departmentNames[key] = department
		}
	}
	org := &pack.OrganizationPackSpec{Companies: []pack.CompanySpec{{
		Key: studioCompanyKey, Name: "CCGS Game Studio", Description: "Imported Claude Code Game Studios roles and governance policies.", SortOrder: 1,
	}}}
	for _, key := range sortedKeys(departmentNames) {
		roles := governanceByDepartment[key]
		sort.Strings(roles)
		description := "CCGS " + strings.ReplaceAll(departmentNames[key], "/", " / ") + " department."
		if len(roles) > 0 {
			description += " Governance: " + strings.Join(roles, ", ") + "."
		}
		dept := pack.DepartmentSpec{Key: key, Name: displayName(departmentNames[key]), Description: description, SortOrder: len(org.Companies[0].Departments) + 1}
		for _, agent := range departmentAgents[key] {
			dept.Positions = append(dept.Positions, pack.PositionSpec{
				Key: "ccgs-" + agent.Slug, Name: displayName(agent.Slug), Description: agent.Description,
				SortOrder: len(dept.Positions) + 1, SeniorityLevel: "specialist",
				SkillsRequired:   normalizedSkillRefs(agent.Skills, treeSkillSet(nil)),
				Responsibilities: []string{agent.Description},
			})
		}
		org.Companies[0].Departments = append(org.Companies[0].Departments, dept)
	}
	return org
}

func buildAgentPack(tree *sourceTree, source *agentSpec, profile string, teams []teamDefinition) (pack.AgentPackSpec, map[string]string, error) {
	files, err := buildAgentPromptFiles(tree, source)
	if err != nil {
		return pack.AgentPackSpec{}, nil, err
	}
	allow := append([]string(nil), source.ToolsAllow...)
	deny := append([]string(nil), source.ToolsDeny...)
	for _, denied := range pack.CCGSRequiredDeniedTools {
		deny = appendUnique(deny, denied)
	}
	if profile == "minimal" {
		safe := map[string]bool{
			"read_file": true, "search_file": true, "search_content": true,
			"save_file": true, "diff_edit": true, "codeexec": true,
			"use_skill": true, "todo_write": true,
		}
		allow = intersectTools(allow, safe)
		deny = appendUnique(deny, "group:web")
		deny = appendUnique(deny, "group:memory")
	}
	for _, denied := range biz.CCGSWebDenials(allow) {
		deny = appendUnique(deny, denied)
	}
	allow = subtractTools(allow, []string{"subagents_spawn"})
	skills := normalizedSkillRefs(source.Skills, treeSkillSet(tree))
	teamSkills := make([]string, 0)
	for _, def := range teams {
		for _, stage := range def.Stages {
			if stage.Agent == source.Slug {
				teamSkills = appendUnique(teamSkills, "ccgs-"+def.Source)
			}
		}
	}
	if profile == "minimal" {
		skills = append(skills, minimalAgentSkills[source.Slug]...)
	}
	for _, skill := range teamSkills {
		skills = appendUnique(skills, skill)
	}
	for i := range skills {
		if !strings.HasPrefix(skills[i], "ccgs-") {
			skills[i] = "ccgs-" + skills[i]
		}
	}
	sort.Strings(skills)
	parallel := false
	subagents := false
	modelTier := source.ModelTier
	if modelTier == "default" {
		modelTier = ""
	}
	spec := pack.AgentPackSpec{
		Key:              source.AgentKey,
		DisplayName:      displayName(source.Slug),
		Description:      source.Description,
		PositionKey:      source.PositionKey,
		Variant:          "general",
		MissionStatement: source.Description,
		DomainPath:       "ccgs/game-development",
		ModelTier:        modelTier,
		SystemPromptMode: "complete",
		ToolsProfile:     "coding",
		ToolsAllow:       allow,
		ToolsDeny:        deny,
		ToolsParallel:    &parallel,
		Skills:           &pack.AgentSkillsSpec{Allowed: skills, LoadMode: "progressive"},
		SubagentsEnabled: &subagents,
		CodeExecutor:     "sandbox",
		Runtime: &pack.AgentRuntimePackSpec{
			Tools:     &pack.RuntimeToolsSpec{CommandSafetyEnabled: true, ExecutionTimeoutSec: 300},
			Evolution: &pack.RuntimeEvolutionSpec{},
		},
		TeamRole:      "worker",
		Kind:          "llm",
		OwnershipKind: "ecosystem_preset",
		Source:        "imported",
	}
	for name := range files {
		spec.Files = append(spec.Files, pack.AgentFileRef{Name: name})
	}
	sort.Slice(spec.Files, func(i, j int) bool { return spec.Files[i].Name < spec.Files[j].Name })
	return spec, files, nil
}

func buildAgentPromptFiles(tree *sourceTree, source *agentSpec) (map[string]string, error) {
	file := tree.ByPath[source.SourcePath]
	if file == nil {
		return nil, fmt.Errorf("agent source %s is missing", source.SourcePath)
	}
	doc, err := parseSourceDocument(file.Data)
	if err != nil {
		return nil, err
	}
	sections := splitMarkdownSections(source.Body)
	content := make(map[string]string)
	mappings := make(map[string][]string)
	for _, section := range sections {
		name := promptFileForHeading(section.Heading)
		if content[name] == "" {
			content[name] = "# " + strings.TrimSuffix(name, ".md") + "\n\n"
		}
		if section.Heading != "" {
			content[name] += "## " + section.Heading + "\n\n"
		}
		content[name] += strings.TrimSpace(section.Body) + "\n\n"
		heading := section.Heading
		if heading == "" {
			heading = "(preamble)"
		}
		mappings[name] = appendUnique(mappings[name], heading)
	}
	provenance, err := renderAgentProvenance(tree, source, doc.Frontmatter, mappings)
	if err != nil {
		return nil, err
	}
	content["CCGS-PROVENANCE.md"] = string(provenance)
	return content, nil
}

func promptFileForHeading(heading string) string {
	heading = strings.ToLower(strings.TrimSpace(heading))
	switch {
	case strings.Contains(heading, "collabor"), strings.Contains(heading, "coordinat"), strings.Contains(heading, "delegat"), strings.Contains(heading, "communicat"), strings.Contains(heading, "report"):
		return "COMMUNICATION.md"
	case strings.Contains(heading, "workflow"), strings.Contains(heading, "process"), strings.Contains(heading, "procedure"):
		return "WORKFLOW.md"
	case strings.Contains(heading, "deliverable"), strings.Contains(heading, "output"), strings.Contains(heading, "format"), strings.Contains(heading, "checklist"), strings.Contains(heading, "artifact"):
		return "DELIVERABLES.md"
	case strings.Contains(heading, "responsibilit"), strings.Contains(heading, "mission"), strings.Contains(heading, "purpose"):
		return "MISSION.md"
	case strings.Contains(heading, "rule"), strings.Contains(heading, "standard"), strings.Contains(heading, "boundary"), strings.Contains(heading, "must not"), strings.Contains(heading, "constraint"), strings.Contains(heading, "safety"):
		return "RULE.md"
	case strings.Contains(heading, "capabilit"), strings.Contains(heading, "expertise"), strings.Contains(heading, "technical"), strings.Contains(heading, "tool"), strings.Contains(heading, "engine"):
		return "CAPABILITIES.md"
	case strings.Contains(heading, "identity"), heading == "":
		return "IDENTITY.md"
	default:
		return "EXTRA.md"
	}
}

func renderAgentProvenance(tree *sourceTree, source *agentSpec, front map[string]any, mappings map[string][]string) ([]byte, error) {
	frontYAML, err := yaml.Marshal(front)
	if err != nil {
		return nil, err
	}
	unmappedYAML, err := yaml.Marshal(source.Unmapped)
	if err != nil {
		return nil, err
	}
	var out strings.Builder
	fmt.Fprintf(&out, "# CCGS agent provenance\n\n- Upstream: %s\n- Version: %s\n- Commit: %s\n- License: MIT\n- Source: `%s`\n- SHA-256: `%s`\n", upstreamRepo, tree.Version, tree.Commit, source.SourcePath, source.SourceSHA256)
	fmt.Fprintf(&out, "- Upstream maxTurns: %d (preserved as guidance; aranea Team turn timeout is authoritative)\n- Upstream memory: `%s`\n- Upstream isolation: `%s` (shared Team workspace takes precedence)\n", source.MaxTurns, source.Memory, source.Isolation)
	out.WriteString("\n## Original frontmatter\n\n```yaml\n")
	out.Write(frontYAML)
	out.WriteString("```\n\n## Unmapped frontmatter\n\n```yaml\n")
	out.Write(unmappedYAML)
	out.WriteString("```\n\n## Section mapping\n\n")
	for _, name := range sortedKeys(mappings) {
		fmt.Fprintf(&out, "- `%s`: %s\n", name, strings.Join(mappings[name], "; "))
	}
	out.WriteString("\n## Security mapping\n\n- Host Bash is not granted. Pooled sandbox `codeexec` is selected through `code_executor: sandbox`; CCGS Teams use the fail-closed game-web profile.\n- Browser, Claude Code host runtime, dynamic subagents, messaging and external integration groups are denied.\n- Team Graph execution is explicit and linear; upstream Hooks and settings are excluded.\n")
	return []byte(out.String()), nil
}

func normalizedSkillRefs(refs []string, available map[string]bool) []string {
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		slug := strings.TrimSpace(ref)
		if slug == "" {
			continue
		}
		slug = strings.TrimPrefix(slug, "ccgs-")
		if available != nil && !available[slug] {
			continue
		}
		out = appendUnique(out, "ccgs-"+slug)
	}
	sort.Strings(out)
	return out
}

func treeSkillSet(tree *sourceTree) map[string]bool {
	if tree == nil {
		return nil
	}
	skills := make(map[string]bool)
	for _, file := range tree.Files {
		if strings.HasPrefix(file.Path, ".claude/skills/") && path.Base(file.Path) == "SKILL.md" {
			skills[skillSlugFromPath(file.Path)] = true
		}
	}
	return skills
}

func intersectTools(tools []string, allowed map[string]bool) []string {
	out := make([]string, 0, len(tools))
	for _, tool := range tools {
		if allowed[tool] {
			out = appendUnique(out, tool)
		}
	}
	return out
}

func displayName(slug string) string {
	parts := strings.Split(strings.ReplaceAll(slug, "/", " "), "-")
	for i, part := range parts {
		if part != "" {
			parts[i] = strings.ToUpper(part[:1]) + part[1:]
		}
	}
	return strings.Join(parts, " ")
}

func sortedKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func validatePackRoundTrip(p *pack.Pack) error {
	var first bytes.Buffer
	if err := pack.WritePackDeterministic(p, &first); err != nil {
		return err
	}
	var second bytes.Buffer
	if err := pack.WritePackDeterministic(p, &second); err != nil {
		return err
	}
	if !bytes.Equal(first.Bytes(), second.Bytes()) {
		return fmt.Errorf("pack %s is not deterministic", p.Manifest.Name)
	}
	roundTrip, err := pack.ReadPack(bytes.NewReader(first.Bytes()))
	if err != nil {
		return fmt.Errorf("read pack %s: %w", p.Manifest.Name, err)
	}
	if len(roundTrip.Agents) != len(p.Agents) || len(roundTrip.Teams) != len(p.Teams) {
		return fmt.Errorf("pack %s round-trip lost entities", p.Manifest.Name)
	}
	if roundTrip.Manifest.SourceCommit != p.Manifest.SourceCommit || roundTrip.Manifest.Profile != p.Manifest.Profile {
		return fmt.Errorf("pack %s round-trip lost provenance", p.Manifest.Name)
	}
	for _, agent := range p.Agents {
		files := roundTrip.AgentFiles[agent.Key]
		if len(files) != len(p.AgentFiles[agent.Key]) {
			return fmt.Errorf("pack %s round-trip lost files for %s", p.Manifest.Name, agent.Key)
		}
	}
	for _, expected := range p.Teams {
		found := false
		for _, actual := range roundTrip.Teams {
			if actual.Key == expected.Key {
				found = true
				if !actual.SharedProjectWorkspace || len(actual.Members) != len(expected.Members) {
					return fmt.Errorf("pack %s round-trip changed team %s", p.Manifest.Name, expected.Key)
				}
			}
		}
		if !found {
			return fmt.Errorf("pack %s round-trip lost team %s", p.Manifest.Name, expected.Key)
		}
	}
	return nil
}
