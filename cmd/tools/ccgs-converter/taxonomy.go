package main

import (
	"fmt"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

var minimalAgentSlugs = []string{
	"systems-designer",
	"gameplay-programmer",
	"qa-tester",
	"technical-artist",
	"performance-analyst",
}

var governanceRoles = map[string]string{
	"producer":           "company",
	"creative-director":  "design",
	"technical-director": "engineering",
	"game-designer":      "design",
	"lead-programmer":    "engineering",
	"art-director":       "art",
	"audio-director":     "audio",
	"narrative-director": "narrative",
	"qa-lead":            "quality",
	"release-manager":    "release",
	"localization-lead":  "localization",
}

var workerDepartments = map[string]string{
	"accessibility-specialist":      "quality",
	"ai-programmer":                 "engineering",
	"analytics-engineer":            "engineering/data",
	"community-manager":             "community",
	"devops-engineer":               "engineering",
	"economy-designer":              "design",
	"engine-programmer":             "engineering",
	"gameplay-programmer":           "engineering",
	"godot-csharp-specialist":       "engine/godot",
	"godot-gdextension-specialist":  "engine/godot",
	"godot-gdscript-specialist":     "engine/godot",
	"godot-shader-specialist":       "engine/godot",
	"godot-specialist":              "engine/godot",
	"level-designer":                "design",
	"live-ops-designer":             "community",
	"network-programmer":            "engineering",
	"performance-analyst":           "engineering",
	"prototyper":                    "engineering",
	"qa-tester":                     "quality",
	"security-engineer":             "engineering",
	"sound-designer":                "audio",
	"systems-designer":              "design",
	"technical-artist":              "art",
	"tools-programmer":              "engineering",
	"ue-blueprint-specialist":       "engine/unreal",
	"ue-gas-specialist":             "engine/unreal",
	"ue-replication-specialist":     "engine/unreal",
	"ue-umg-specialist":             "engine/unreal",
	"ui-programmer":                 "engineering",
	"unity-addressables-specialist": "engine/unity",
	"unity-dots-specialist":         "engine/unity",
	"unity-shader-specialist":       "engine/unity",
	"unity-specialist":              "engine/unity",
	"unity-ui-specialist":           "engine/unity",
	"unreal-specialist":             "engine/unreal",
	"ux-designer":                   "design",
	"world-builder":                 "design",
	"writer":                        "narrative",
}

type agentSpec struct {
	Slug          string
	AgentKey      string
	PositionKey   string
	Department    string
	DepartmentKey string
	Description   string
	Body          string
	ToolsAllow    []string
	ToolsDeny     []string
	ModelTier     string
	MaxTurns      int
	Skills        []string
	Memory        string
	Isolation     string
	Unmapped      map[string]any
	SourcePath    string
	SourceSHA256  string
}

func isGovernanceRole(slug string) bool {
	_, ok := governanceRoles[slug]
	return ok
}

func isMinimalAgent(slug string) bool {
	for _, candidate := range minimalAgentSlugs {
		if candidate == slug {
			return true
		}
	}
	return false
}

func departmentKey(department string) string {
	return strings.ReplaceAll(strings.TrimSpace(department), "/", "-")
}

func parseAgent(tree *sourceTree, slug string) (*agentSpec, error) {
	rel := ".claude/agents/" + slug + ".md"
	file := tree.ByPath[rel]
	if file == nil {
		return nil, fmt.Errorf("agent source %s is missing", rel)
	}
	doc, err := parseSourceDocument(file.Data)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", rel, err)
	}
	if name := frontString(doc.Frontmatter, "name"); name != "" && name != slug {
		return nil, fmt.Errorf("agent %s declares mismatched name %q", rel, name)
	}
	department, ok := workerDepartments[slug]
	if !ok {
		return nil, fmt.Errorf("agent %s has no department mapping", slug)
	}
	allow := mapClaudeTools(frontStrings(doc.Frontmatter, "tools"))
	deny := mapClaudeTools(frontStrings(doc.Frontmatter, "disallowedTools"))
	allow = subtractTools(allow, deny)
	modelTier := "default"
	switch strings.ToLower(frontString(doc.Frontmatter, "model")) {
	case "sonnet", "haiku":
		modelTier = "fast"
	case "opus":
		modelTier = "strong"
	}
	maxTurns := frontInt(doc.Frontmatter, "maxTurns", 20)
	if maxTurns < 1 {
		maxTurns = 1
	}
	if maxTurns > 50 {
		maxTurns = 50
	}
	known := map[string]bool{
		"name": true, "description": true, "tools": true, "disallowedTools": true,
		"model": true, "maxTurns": true, "memory": true, "skills": true, "isolation": true,
	}
	unmapped := make(map[string]any)
	for key, value := range doc.Frontmatter {
		if !known[key] {
			unmapped[key] = value
		}
	}
	body := strings.TrimSpace(doc.Body)
	body += "\n\n## aranea execution boundary\n\nGame code and upstream helper scripts run only in the pooled sandbox. CCGS Team execution uses the cold-only game-web profile: the authoritative host shared workspace is staged one-way to /tmp/game-web-project, and sandbox-side source edits are not written back automatically. Persist source changes with host file tools; invoke node /opt/aranea/run-qa.mjs for browser QA and deliver the fixed game-web-qa.zip artifact. Claude Code Hooks, settings, statusline, host shell access, automatic git push/tag, deployment and publishing are not available.\n"
	return &agentSpec{
		Slug:          slug,
		AgentKey:      "ccgs-" + slug + "__general",
		PositionKey:   "ccgs-game-studio/" + departmentKey(department) + "/ccgs-" + slug,
		Department:    department,
		DepartmentKey: departmentKey(department),
		Description:   frontString(doc.Frontmatter, "description"),
		Body:          body,
		ToolsAllow:    allow,
		ToolsDeny:     deny,
		ModelTier:     modelTier,
		MaxTurns:      maxTurns,
		Skills:        frontStrings(doc.Frontmatter, "skills"),
		Memory:        frontString(doc.Frontmatter, "memory"),
		Isolation:     frontString(doc.Frontmatter, "isolation"),
		Unmapped:      unmapped,
		SourcePath:    rel,
		SourceSHA256:  file.SHA256,
	}, nil
}

func mapClaudeTools(tools []string) []string {
	out := make([]string, 0, len(tools))
	for _, tool := range tools {
		name := strings.TrimSpace(tool)
		if strings.HasPrefix(strings.ToLower(name), "bash") {
			name = "Bash"
		}
		mapped := ""
		switch name {
		case "Read":
			mapped = "read_file"
		case "Glob":
			mapped = "search_file"
		case "Grep":
			mapped = "search_content"
		case "Write":
			mapped = "save_file"
		case "Edit":
			mapped = "diff_edit"
		case "Bash":
			mapped = "codeexec"
		case "WebFetch":
			mapped = "web_fetch"
		case "WebSearch":
			mapped = "web_research"
		case "Skill":
			mapped = "use_skill"
		case "AskUserQuestion":
			mapped = "await_user_reply"
		case "Agent":
			mapped = "subagents_spawn"
		case "TodoWrite", "TodoRead":
			mapped = "todo_write"
		default:
			continue
		}
		out = appendUnique(out, mapped)
	}
	return out
}

func subtractTools(tools, denied []string) []string {
	out := make([]string, 0, len(tools))
	for _, tool := range tools {
		allowed := true
		for _, deny := range denied {
			if tool == deny {
				allowed = false
				break
			}
		}
		if allowed {
			out = append(out, tool)
		}
	}
	return out
}

func governancePolicies(tree *sourceTree) ([]byte, []governanceRecord, error) {
	var out strings.Builder
	out.WriteString("# CCGS governance policies\n\n")
	out.WriteString("These roles govern aranea organization departments; they are not ordinary Team workers and do not duplicate company_lead or dept_lead.\n\n")
	records := make([]governanceRecord, 0, len(governanceRoles))
	slugs := make([]string, 0, len(governanceRoles))
	for slug := range governanceRoles {
		slugs = append(slugs, slug)
	}
	sort.Strings(slugs)
	for _, slug := range slugs {
		file := tree.ByPath[".claude/agents/"+slug+".md"]
		if file == nil {
			return nil, nil, fmt.Errorf("governance source %s is missing", slug)
		}
		doc, err := parseSourceDocument(file.Data)
		if err != nil {
			return nil, nil, fmt.Errorf("parse governance %s: %w", slug, err)
		}
		department := governanceRoles[slug]
		fmt.Fprintf(&out, "## %s (%s governance)\n\n", slug, department)
		out.WriteString(strings.TrimSpace(doc.Body))
		out.WriteString("\n\n")
		records = append(records, governanceRecord{Role: slug, Department: department, Policy: department + " governance policy", Source: file.Path})
	}
	rules := make([]string, 0)
	for _, file := range tree.Files {
		if strings.HasPrefix(file.Path, ".claude/rules/") && strings.HasSuffix(file.Path, ".md") {
			rules = append(rules, file.Path)
		}
	}
	sort.Strings(rules)
	for _, rel := range rules {
		fmt.Fprintf(&out, "## Upstream path rule: %s\n\n", rel)
		out.WriteString(strings.TrimSpace(string(tree.ByPath[rel].Data)))
		out.WriteString("\n\n")
	}
	return []byte(strings.TrimRight(out.String(), "\n") + "\n"), records, nil
}

func marshalYAML(value any) ([]byte, error) {
	data, err := yaml.Marshal(value)
	if err != nil {
		return nil, err
	}
	return data, nil
}
