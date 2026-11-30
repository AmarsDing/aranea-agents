package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	generatorVersion = "1.0.0"
	upstreamVersion  = "1.3.0"
	upstreamRepo     = "Donchitos/Claude-Code-Game-Studios"
)

type sourceTree struct {
	Root    string
	Commit  string
	Version string
	Files   []*sourceFile
	ByPath  map[string]*sourceFile
}

type sourceFile struct {
	Path   string
	Data   []byte
	SHA256 string
	Size   int64
	Mode   fs.FileMode
	risks  []string
}

type inventoryCounts struct {
	TrackedFiles    int `yaml:"tracked_files"`
	Agents          int `yaml:"agents"`
	Workers         int `yaml:"workers"`
	GovernanceRoles int `yaml:"governance_roles"`
	Skills          int `yaml:"skills"`
	SkillAliases    int `yaml:"skill_aliases"`
	SkillSupport    int `yaml:"skill_support_files"`
	TeamWorkflows   int `yaml:"team_workflows"`
	TeamsGenerated  int `yaml:"teams_generated"`
	Templates       int `yaml:"templates"`
	TemplateSupport int `yaml:"template_support_files"`
	Hooks           int `yaml:"hooks"`
	PathRules       int `yaml:"path_rules"`
	Scripts         int `yaml:"scripts"`
	EngineAssets    int `yaml:"engine_assets"`
	GenreAssets     int `yaml:"genre_assets"`
	MinimalAgents   int `yaml:"minimal_agents"`
	MinimalTeams    int `yaml:"minimal_teams"`
	FullAgents      int `yaml:"full_agents"`
	FullTeams       int `yaml:"full_teams"`
	GeneratedSkills int `yaml:"generated_skills"`
	Unclassified    int `yaml:"unclassified"`
}

type sourceCatalog struct {
	SchemaVersion    int                  `yaml:"schema_version"`
	Upstream         string               `yaml:"upstream"`
	Version          string               `yaml:"version"`
	Commit           string               `yaml:"commit"`
	License          string               `yaml:"license"`
	GeneratorVersion string               `yaml:"generator_version"`
	GoVersion        string               `yaml:"go_version"`
	Counts           inventoryCounts      `yaml:"counts"`
	Files            []catalogEntry       `yaml:"files"`
	TeamLowering     []teamLoweringRecord `yaml:"team_lowering"`
	Governance       []governanceRecord   `yaml:"governance"`
	Exclusions       []exclusionRecord    `yaml:"exclusions"`
}

type catalogEntry struct {
	Path        string   `yaml:"path"`
	SHA256      string   `yaml:"sha256"`
	Size        int64    `yaml:"size"`
	Type        string   `yaml:"type"`
	Owner       string   `yaml:"owner,omitempty"`
	Disposition string   `yaml:"disposition"`
	Risks       []string `yaml:"risks"`
	Artifacts   []string `yaml:"artifacts,omitempty"`
}

type governanceRecord struct {
	Role       string `yaml:"role"`
	Department string `yaml:"department"`
	Policy     string `yaml:"policy"`
	Source     string `yaml:"source"`
}

type exclusionRecord struct {
	Path   string `yaml:"path"`
	Reason string `yaml:"reason"`
}

type teamLoweringRecord struct {
	Source     string   `yaml:"source"`
	Generated  []string `yaml:"generated"`
	Strategies []string `yaml:"strategies"`
}

var scriptReferencePattern = regexp.MustCompile(`\.claude/scripts/[A-Za-z0-9_.\-/]+`)

func loadSourceTree(source, expectedCommit, declaredCommit string) (*sourceTree, error) {
	root, err := filepathAbsEval(source)
	if err != nil {
		return nil, fmt.Errorf("resolve source: %w", err)
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("source is not a directory: %s", source)
	}
	paths, commit, err := sourcePathsAndCommit(root, declaredCommit)
	if err != nil {
		return nil, err
	}
	if expectedCommit == "" {
		return nil, fmt.Errorf("--expected-commit is required")
	}
	if commit != expectedCommit {
		return nil, fmt.Errorf("source commit %s does not match expected %s", commit, expectedCommit)
	}
	tree := &sourceTree{Root: root, Commit: commit, ByPath: make(map[string]*sourceFile, len(paths))}
	for _, rel := range paths {
		clean := path.Clean(strings.ReplaceAll(rel, "\\", "/"))
		if clean == "." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) {
			return nil, fmt.Errorf("unsafe source path %q", rel)
		}
		full := filepath.Join(root, filepath.FromSlash(clean))
		st, err := os.Lstat(full)
		if err != nil {
			return nil, fmt.Errorf("stat source file %s: %w", clean, err)
		}
		if !st.Mode().IsRegular() {
			return nil, fmt.Errorf("source file %s is not regular", clean)
		}
		if st.Size() > 16*1024*1024 {
			return nil, fmt.Errorf("source file %s exceeds 16 MiB", clean)
		}
		data, err := os.ReadFile(full)
		if err != nil {
			return nil, fmt.Errorf("read source file %s: %w", clean, err)
		}
		sum := sha256.Sum256(data)
		file := &sourceFile{Path: clean, Data: data, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(data)), Mode: st.Mode().Perm(), risks: fileRisks(clean, data)}
		tree.Files = append(tree.Files, file)
		tree.ByPath[clean] = file
	}
	sort.Slice(tree.Files, func(i, j int) bool { return tree.Files[i].Path < tree.Files[j].Path })
	versionData, ok := tree.ByPath["project.yaml"]
	if !ok {
		return nil, fmt.Errorf("source project.yaml is missing")
	}
	var project struct {
		Framework struct {
			Version string `yaml:"version"`
		} `yaml:"framework"`
	}
	if err := yaml.Unmarshal(versionData.Data, &project); err != nil {
		return nil, fmt.Errorf("parse project.yaml: %w", err)
	}
	tree.Version = project.Framework.Version
	if tree.Version != upstreamVersion {
		return nil, fmt.Errorf("unsupported upstream version %q", tree.Version)
	}
	return tree, nil
}

func sourcePathsAndCommit(root, declaredCommit string) ([]string, string, error) {
	gitDir := filepath.Join(root, ".git")
	if _, err := os.Stat(gitDir); err == nil {
		commit, err := runGit(root, "rev-parse", "HEAD")
		if err != nil {
			return nil, "", err
		}
		status, err := runGit(root, "status", "--porcelain")
		if err != nil {
			return nil, "", err
		}
		if strings.TrimSpace(status) != "" {
			return nil, "", fmt.Errorf("source worktree must be clean")
		}
		stdout, err := gitOutput(root, "ls-files", "-z")
		if err != nil {
			return nil, "", err
		}
		paths := strings.Split(strings.TrimSuffix(string(stdout), "\x00"), "\x00")
		if len(paths) == 1 && paths[0] == "" {
			paths = nil
		}
		return paths, strings.TrimSpace(commit), nil
	}
	if strings.TrimSpace(declaredCommit) == "" {
		return nil, "", fmt.Errorf("source has no .git; --source-commit is required")
	}
	paths := make([]string, 0)
	err := filepath.WalkDir(root, func(full string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if entry.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, full)
		if err != nil {
			return err
		}
		paths = append(paths, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, "", fmt.Errorf("walk source: %w", err)
	}
	return paths, strings.TrimSpace(declaredCommit), nil
}

func runGit(root string, args ...string) (string, error) {
	stdout, err := gitOutput(root, args...)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(stdout)), nil
}

func gitOutput(root string, args ...string) ([]byte, error) {
	cmdArgs := append([]string{"-C", root}, args...)
	cmd := exec.Command("git", cmdArgs...)
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	output, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("git %s: %s", strings.Join(args, " "), strings.TrimSpace(string(exitErr.Stderr)))
		}
		return nil, fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return output, nil
}

func fileRisks(rel string, data []byte) []string {
	risks := make([]string, 0)
	add := func(risk string) {
		for _, existing := range risks {
			if existing == risk {
				return
			}
		}
		risks = append(risks, risk)
	}
	lowerRel := strings.ToLower(rel)
	lowerData := strings.ToLower(string(data))
	if strings.HasSuffix(lowerRel, ".sh") || strings.Contains(lowerRel, "/hooks/") {
		add("host-shell")
	}
	if strings.Contains(lowerData, "curl ") || strings.Contains(lowerData, "wget ") || strings.Contains(lowerData, "https://") || strings.Contains(lowerData, "http://") {
		add("network")
	}
	if strings.Contains(lowerData, "git push") || strings.Contains(lowerData, "git tag") || strings.Contains(lowerData, "deploy") || strings.Contains(lowerData, "publish") {
		add("publish")
	}
	if strings.Contains(lowerData, "sendemail") || strings.Contains(lowerData, "slack") || strings.Contains(lowerData, "webhook") {
		add("external-side-effect")
	}
	if len(risks) == 0 {
		add("none")
	}
	return risks
}

func buildSourceCatalog(tree *sourceTree, scriptOwners map[string][]string, generatedTeams []teamDefinition) *sourceCatalog {
	catalog := &sourceCatalog{
		SchemaVersion:    1,
		Upstream:         upstreamRepo,
		Version:          tree.Version,
		Commit:           tree.Commit,
		License:          "MIT",
		GeneratorVersion: generatorVersion,
		GoVersion:        runtime.Version(),
		Files:            make([]catalogEntry, 0, len(tree.Files)),
	}
	for _, file := range tree.Files {
		entry := classifySourceFile(file)
		if owners := scriptOwners[file.Path]; len(owners) > 0 && entry.Disposition != "excluded-runtime-hook" {
			entry.Disposition = "support-file"
			entry.Owner = strings.Join(owners, ",")
			for _, owner := range owners {
				if !strings.HasPrefix(owner, "skill:") {
					continue
				}
				entry.Artifacts = appendUnique(entry.Artifacts, "skills/ccgs-"+strings.TrimPrefix(owner, "skill:")+".zip#"+file.Path)
			}
		}
		catalog.Files = append(catalog.Files, entry)
	}
	catalog.Counts = countInventory(tree, catalog.Files, generatedTeams)
	return catalog
}

func classifySourceFile(file *sourceFile) catalogEntry {
	rel := file.Path
	entry := catalogEntry{Path: rel, SHA256: file.SHA256, Size: file.Size, Risks: append([]string(nil), file.risks...), Disposition: "source-reference"}
	switch {
	case strings.HasPrefix(rel, ".claude/agents/"):
		entry.Type = "agent"
		entry.Owner = strings.TrimSuffix(path.Base(rel), ".md")
		entry.Disposition = "converted"
		switch {
		case isGovernanceRole(entry.Owner):
			entry.Artifacts = []string{"governance-policies.md"}
		case isMinimalAgent(entry.Owner):
			entry.Artifacts = []string{"minimal/ccgs-game-studio-minimal.arpack", "full/ccgs-game-studio-full.arpack"}
		default:
			entry.Artifacts = []string{"full/ccgs-game-studio-full.arpack"}
		}
	case strings.HasPrefix(rel, ".claude/skills/team-") && path.Base(rel) == "SKILL.md":
		entry.Type = "team-skill"
		entry.Owner = path.Base(path.Dir(rel))
		entry.Disposition = "converted"
		entry.Artifacts = []string{"skills/ccgs-" + entry.Owner + ".zip", "full/ccgs-game-studio-full.arpack"}
	case strings.HasPrefix(rel, ".claude/skills/"):
		entry.Type = "skill"
		entry.Owner = skillSlugFromPath(rel)
		if path.Base(rel) == "SKILL.md" {
			entry.Disposition = "converted"
		} else {
			entry.Disposition = "support-file"
		}
		entry.Artifacts = []string{"skills/ccgs-" + entry.Owner + ".zip"}
	case strings.HasPrefix(rel, ".claude/docs/templates/"):
		entry.Type = "template"
		if strings.HasSuffix(rel, ".md") {
			entry.Type = "template"
		} else {
			entry.Type = "template-support"
		}
		entry.Owner = "ccgs-template-library"
		entry.Disposition = "support-file"
		entry.Artifacts = []string{"skills/ccgs-template-library.zip"}
	case strings.HasPrefix(rel, ".claude/hooks/"):
		entry.Type = "hook"
		entry.Disposition = "excluded-runtime-hook"
	case strings.HasPrefix(rel, ".claude/rules/"):
		entry.Type = "path-rule"
		entry.Disposition = "converted"
		entry.Artifacts = []string{"governance-policies.md"}
	case strings.HasPrefix(rel, ".claude/scripts/"):
		entry.Type = "script"
	case strings.HasPrefix(rel, "docs/engine-reference/"):
		entry.Type = "engine-reference"
		entry.Owner = "ccgs-setup-engine"
		entry.Disposition = "support-file"
		entry.Artifacts = []string{"skills/ccgs-setup-engine.zip#references/engine-reference/" + strings.TrimPrefix(rel, "docs/engine-reference/")}
	case strings.HasPrefix(rel, ".claude/engines/"):
		entry.Type = "engine-asset"
		entry.Owner = "ccgs-template-library"
		entry.Disposition = "support-file"
		entry.Artifacts = []string{"skills/ccgs-template-library.zip#references/engines/" + strings.TrimPrefix(rel, ".claude/engines/")}
	case strings.HasPrefix(rel, ".claude/genres/"):
		entry.Type = "genre-asset"
		entry.Owner = "ccgs-template-library"
		entry.Disposition = "support-file"
		entry.Artifacts = []string{"skills/ccgs-template-library.zip#references/genres/" + strings.TrimPrefix(rel, ".claude/genres/")}
	case strings.HasPrefix(rel, ".claude/") && (path.Base(rel) == "settings.json" || strings.HasPrefix(path.Base(rel), "statusline")):
		entry.Type = "claude-settings"
		entry.Disposition = "excluded-claude-settings"
	default:
		entry.Type = "source-reference"
	}
	return entry
}

func skillSlugFromPath(rel string) string {
	parts := strings.Split(rel, "/")
	if len(parts) >= 3 && parts[0] == ".claude" && parts[1] == "skills" {
		return parts[2]
	}
	return ""
}

func collectScriptOwners(tree *sourceTree) map[string][]string {
	owners := make(map[string][]string)
	for _, file := range tree.Files {
		owner := ""
		switch {
		case strings.HasPrefix(file.Path, ".claude/agents/"):
			owner = "agent:" + strings.TrimSuffix(path.Base(file.Path), ".md")
		case strings.HasPrefix(file.Path, ".claude/skills/"):
			owner = "skill:" + skillSlugFromPath(file.Path)
		case strings.HasPrefix(file.Path, ".claude/docs/templates/"):
			owner = "skill:ccgs-template-library"
		case strings.HasPrefix(file.Path, ".claude/engines/"), strings.HasPrefix(file.Path, ".claude/genres/"):
			owner = "skill:ccgs-template-library"
		case strings.HasPrefix(file.Path, "docs/engine-reference/"):
			owner = "skill:setup-engine"
		default:
			continue
		}
		linkScriptReferences(tree, owners, file, owner)
	}
	propagateScriptOwners(tree, owners)
	return owners
}

func countInventory(tree *sourceTree, entries []catalogEntry, teams []teamDefinition) inventoryCounts {
	counts := inventoryCounts{TrackedFiles: len(tree.Files), FullTeams: len(teams)}
	aliases := map[string]bool{"changelog": true, "help": true, "settings": true}
	seenSkills := make(map[string]bool)
	for _, entry := range entries {
		switch entry.Type {
		case "agent":
			counts.Agents++
			if isGovernanceRole(entry.Owner) {
				counts.GovernanceRoles++
			} else {
				counts.Workers++
			}
		case "skill":
			if !seenSkills[entry.Owner] {
				seenSkills[entry.Owner] = true
				counts.Skills++
				if aliases[entry.Owner] {
					counts.SkillAliases++
				}
			}
			if entry.Path != ".claude/skills/"+entry.Owner+"/SKILL.md" {
				counts.SkillSupport++
			}
		case "team-skill":
			counts.TeamWorkflows++
			if !seenSkills[entry.Owner] {
				seenSkills[entry.Owner] = true
				counts.Skills++
			}
		case "template":
			counts.Templates++
		case "template-support":
			counts.TemplateSupport++
		case "hook":
			counts.Hooks++
		case "path-rule":
			counts.PathRules++
		case "script":
			counts.Scripts++
		case "engine-asset":
			counts.EngineAssets++
		case "genre-asset":
			counts.GenreAssets++
		}
		if entry.Type == "" || entry.Disposition == "" {
			counts.Unclassified++
		}
	}
	counts.GeneratedSkills = counts.Skills + 1
	counts.MinimalAgents = len(minimalAgentSlugs)
	counts.MinimalTeams = len(minimalTeamDefinitions())
	counts.FullAgents = counts.Workers
	return counts
}

func appendUnique(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func filepathAbsEval(value string) (string, error) {
	abs, err := filepath.Abs(value)
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(abs); err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}
