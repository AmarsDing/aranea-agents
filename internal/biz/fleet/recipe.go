package fleet

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	recipeMaxFileBytes      = 256 * 1024 // 256 KiB hard file cap (Orca spec)
	recipeMaxFieldBytes     = 64 * 1024  // 64 KiB per string field
	recipeMaxSharedDirs     = 100
	recipeMaxTabs           = 256
	recipeMaxEnvRecipes     = 256
	copyBudgetMaxBytes      = 2 << 30 // 2 GiB total .worktreeinclude budget
	copyBudgetMaxEntries    = 50_000
	copyBudgetMaxCandidates = 1_000
)

// RepoRecipe defines declarative worktree setup/archive/shared-directory rules
// loaded from aranea.yaml (with fallback compatibility for orca.yaml).
type RepoRecipe struct {
	SourceFile              string              `json:"source_file"`
	ContentSHA256           string              `json:"content_sha256"`
	Scripts                 RecipeScripts       `json:"scripts"`
	SetupAgentStartupPolicy string              `json:"setup_agent_startup_policy"` // start-immediately | wait-for-setup
	IssueCommand            string              `json:"issue_command,omitempty"`
	DefaultTabs             []RecipeTab         `json:"default_tabs,omitempty"`
	Worktree                RecipeWorktree      `json:"worktree"`
	EnvironmentRecipes      []EnvironmentRecipe `json:"environment_recipes,omitempty"`
}

// RecipeScripts holds lifecycle shell commands executed inside a worktree.
type RecipeScripts struct {
	Setup   string `yaml:"setup" json:"setup,omitempty"`
	Archive string `yaml:"archive" json:"archive,omitempty"`
}

// RecipeTab defines an initial workspace terminal tab.
type RecipeTab struct {
	Title   string `yaml:"title" json:"title,omitempty"`
	Command string `yaml:"command" json:"command,omitempty"`
	Color   string `yaml:"color" json:"color,omitempty"`
}

// RecipeWorktree configures gitignored directories shared across worktrees.
type RecipeWorktree struct {
	SharedDirectories []string `yaml:"sharedDirectories" json:"shared_directories,omitempty"`
}

// EnvironmentRecipe declares an optional containerized/remote worktree environment.
type EnvironmentRecipe struct {
	Name    string            `yaml:"name" json:"name"`
	Image   string            `yaml:"image" json:"image,omitempty"`
	Setup   string            `yaml:"setup" json:"setup,omitempty"`
	EnvVars map[string]string `yaml:"env" json:"env,omitempty"`
}

// LoadRepoRecipe reads and strictly validates aranea.yaml (or orca.yaml) in repoDir.
// Rejects symlinks, oversized files (bounded read), duplicate YAML keys, and alias bombs.
func LoadRepoRecipe(repoDir string) (*RepoRecipe, error) {
	var target string
	for _, name := range []string{"aranea.yaml", "orca.yaml"} {
		cand := filepath.Join(repoDir, name)
		info, err := os.Lstat(cand)
		if err != nil {
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("recipe %s must not be a symlink", name)
		}
		if !info.Mode().IsRegular() {
			continue
		}
		target = cand
		break
	}
	if target == "" {
		return nil, nil
	}
	f, err := os.Open(target)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, recipeMaxFileBytes+1))
	if err != nil {
		return nil, err
	}
	return ParseRepoRecipe(raw, filepath.Base(target))
}

// ParseRepoRecipe parses YAML bytes with strict duplicate-key and size validation.
func ParseRepoRecipe(raw []byte, sourceFile string) (*RepoRecipe, error) {
	if len(raw) > recipeMaxFileBytes {
		return nil, fmt.Errorf("recipe %s exceeds %d byte limit", sourceFile, recipeMaxFileBytes)
	}
	var root yaml.Node
	if err := yaml.Unmarshal(raw, &root); err != nil {
		return nil, fmt.Errorf("invalid recipe YAML: %w", err)
	}
	if len(root.Content) == 0 {
		return nil, nil
	}
	doc := root.Content[0]
	if doc.Kind != yaml.MappingNode {
		return nil, errors.New("recipe root must be a YAML mapping")
	}
	aliasCount := 0
	if err := validateYAMLNode(doc, &aliasCount); err != nil {
		return nil, err
	}

	var wire struct {
		Scripts                 RecipeScripts       `yaml:"scripts"`
		SetupAgentStartupPolicy string              `yaml:"setupAgentStartupPolicy"`
		IssueCommand            string              `yaml:"issueCommand"`
		DefaultTabs             []RecipeTab         `yaml:"defaultTabs"`
		Worktree                RecipeWorktree      `yaml:"worktree"`
		EnvironmentRecipes      []EnvironmentRecipe `yaml:"environmentRecipes"`
	}
	if err := doc.Decode(&wire); err != nil {
		return nil, err
	}

	sum := sha256.Sum256(raw)
	policy := strings.TrimSpace(wire.SetupAgentStartupPolicy)
	if policy != "wait-for-setup" {
		policy = "start-immediately"
	}

	setupScript, err := validateBoundedField("scripts.setup", wire.Scripts.Setup)
	if err != nil {
		return nil, err
	}
	archiveScript, err := validateBoundedField("scripts.archive", wire.Scripts.Archive)
	if err != nil {
		return nil, err
	}
	issueCmd, err := validateBoundedField("issueCommand", wire.IssueCommand)
	if err != nil {
		return nil, err
	}

	if len(wire.DefaultTabs) > recipeMaxTabs {
		return nil, fmt.Errorf("defaultTabs exceeds limit of %d", recipeMaxTabs)
	}
	var tabs []RecipeTab
	for _, tb := range wire.DefaultTabs {
		title, err := validateBoundedField("defaultTabs.title", tb.Title)
		if err != nil {
			return nil, err
		}
		cmd, err := validateBoundedField("defaultTabs.command", tb.Command)
		if err != nil {
			return nil, err
		}
		color, err := validateBoundedField("defaultTabs.color", tb.Color)
		if err != nil {
			return nil, err
		}
		if title != "" || cmd != "" || color != "" {
			tabs = append(tabs, RecipeTab{Title: title, Command: cmd, Color: color})
		}
	}

	if len(wire.EnvironmentRecipes) > recipeMaxEnvRecipes {
		return nil, fmt.Errorf("environmentRecipes exceeds limit of %d", recipeMaxEnvRecipes)
	}
	var envs []EnvironmentRecipe
	for _, er := range wire.EnvironmentRecipes {
		name, err := validateBoundedField("environmentRecipes.name", er.Name)
		if err != nil {
			return nil, err
		}
		img, err := validateBoundedField("environmentRecipes.image", er.Image)
		if err != nil {
			return nil, err
		}
		setup, err := validateBoundedField("environmentRecipes.setup", er.Setup)
		if err != nil {
			return nil, err
		}
		er.Name, er.Image, er.Setup = name, img, setup
		envs = append(envs, er)
	}

	if len(wire.Worktree.SharedDirectories) > recipeMaxSharedDirs {
		return nil, fmt.Errorf("worktree.sharedDirectories exceeds limit of %d", recipeMaxSharedDirs)
	}
	shared := normalizeSafeRelPaths(wire.Worktree.SharedDirectories, recipeMaxSharedDirs)

	return &RepoRecipe{
		SourceFile:              sourceFile,
		ContentSHA256:           hex.EncodeToString(sum[:]),
		Scripts:                 RecipeScripts{Setup: setupScript, Archive: archiveScript},
		SetupAgentStartupPolicy: policy,
		IssueCommand:            issueCmd,
		DefaultTabs:             tabs,
		Worktree:                RecipeWorktree{SharedDirectories: shared},
		EnvironmentRecipes:      envs,
	}, nil
}

// VerifyRecipeTrust returns true only when the repo recipe's SHA-256 matches
// the human-approved trust digest whenever ANY executable surface is present
// (scripts.setup/archive, issueCommand, defaultTabs[].command, environmentRecipes[].setup).
func VerifyRecipeTrust(recipe *RepoRecipe, approvedSHA256 string) bool {
	if recipe == nil {
		return true
	}
	hasExec := recipe.Scripts.Setup != "" || recipe.Scripts.Archive != "" || recipe.IssueCommand != ""
	for _, tb := range recipe.DefaultTabs {
		if strings.TrimSpace(tb.Command) != "" {
			hasExec = true
			break
		}
	}
	if !hasExec {
		for _, er := range recipe.EnvironmentRecipes {
			if strings.TrimSpace(er.Setup) != "" || strings.TrimSpace(er.Image) != "" || len(er.EnvVars) > 0 {
				hasExec = true
				break
			}
		}
	}
	if !hasExec {
		return true
	}
	return approvedSHA256 != "" && strings.EqualFold(strings.TrimSpace(approvedSHA256), recipe.ContentSHA256)
}

// CopyBudgetReport summarizes the admission check for .worktreeinclude copying.
type CopyBudgetReport struct {
	AllowedPaths []string `json:"allowed_paths"`
	SkippedPaths []string `json:"skipped_paths,omitempty"`
	TotalBytes   int64    `json:"total_bytes"`
	TotalEntries int      `json:"total_entries"`
}

// EvaluateWorktreeCopyBudget checks literal paths from .worktreeinclude against
// the 2 GiB / 50,000 entries admission cap while rejecting symlink escapes.
func EvaluateWorktreeCopyBudget(primaryRepo string, candidates []string) CopyBudgetReport {
	clean := normalizeSafeRelPaths(candidates, copyBudgetMaxCandidates)
	var report CopyBudgetReport
	realRoot, err := filepath.EvalSymlinks(primaryRepo)
	if err != nil {
		report.SkippedPaths = append(report.SkippedPaths, clean...)
		return report
	}
	realRoot = filepath.Clean(realRoot)

	for _, rel := range clean {
		if strings.ContainsAny(rel, "*?") || strings.HasPrefix(rel, "!") {
			report.SkippedPaths = append(report.SkippedPaths, rel)
			continue
		}
		abs := filepath.Join(realRoot, filepath.FromSlash(rel))
		linfo, err := os.Lstat(abs)
		if err != nil || linfo.Mode()&os.ModeSymlink != 0 {
			report.SkippedPaths = append(report.SkippedPaths, rel)
			continue
		}
		resolved, rerr := filepath.EvalSymlinks(abs)
		if rerr != nil {
			report.SkippedPaths = append(report.SkippedPaths, rel)
			continue
		}
		if relCheck, err := filepath.Rel(realRoot, resolved); err != nil || !filepath.IsLocal(relCheck) {
			report.SkippedPaths = append(report.SkippedPaths, rel)
			continue
		}
		var itemBytes int64
		var itemEntries int
		exceeded := false
		if !linfo.IsDir() {
			itemBytes = linfo.Size()
			itemEntries = 1
		} else {
			_ = filepath.WalkDir(resolved, func(_ string, d fs.DirEntry, werr error) error {
				if werr != nil || d.Type()&fs.ModeSymlink != 0 {
					return nil // skip unreadable or nested symlinks
				}
				itemEntries++
				if report.TotalEntries+itemEntries > copyBudgetMaxEntries {
					exceeded = true
					return fs.SkipAll
				}
				if !d.IsDir() {
					if fi, serr := d.Info(); serr == nil {
						itemBytes += fi.Size()
						if report.TotalBytes+itemBytes > copyBudgetMaxBytes {
							exceeded = true
							return fs.SkipAll
						}
					}
				}
				return nil
			})
		}
		if exceeded || report.TotalBytes+itemBytes > copyBudgetMaxBytes || report.TotalEntries+itemEntries > copyBudgetMaxEntries {
			report.SkippedPaths = append(report.SkippedPaths, rel)
			continue
		}
		report.TotalBytes += itemBytes
		report.TotalEntries += itemEntries
		report.AllowedPaths = append(report.AllowedPaths, rel)
	}
	return report
}

func validateYAMLNode(n *yaml.Node, aliasCount *int) error {
	if n == nil {
		return nil
	}
	if n.Kind == yaml.AliasNode {
		*aliasCount++
		if *aliasCount > 100 {
			return errors.New("recipe YAML alias expansion limit exceeded")
		}
	}
	if n.Kind == yaml.MappingNode {
		seen := make(map[string]bool, len(n.Content)/2)
		for i := 0; i+1 < len(n.Content); i += 2 {
			key := n.Content[i].Value
			if seen[key] {
				return fmt.Errorf("duplicate YAML key %q rejected", key)
			}
			seen[key] = true
			if err := validateYAMLNode(n.Content[i+1], aliasCount); err != nil {
				return err
			}
		}
		return nil
	}
	for _, child := range n.Content {
		if err := validateYAMLNode(child, aliasCount); err != nil {
			return err
		}
	}
	return nil
}

func validateBoundedField(field, s string) (string, error) {
	if len(s) > recipeMaxFieldBytes {
		return "", fmt.Errorf("recipe field %s exceeds %d byte limit", field, recipeMaxFieldBytes)
	}
	return strings.TrimSpace(s), nil
}

func normalizeSafeRelPaths(in []string, limit int) []string {
	seen := make(map[string]bool)
	var out []string
	for i, raw := range in {
		if i >= limit {
			break
		}
		p := strings.TrimSpace(strings.ReplaceAll(raw, `\`, `/`))
		p = strings.TrimPrefix(p, "./")
		p = strings.TrimRight(p, "/")
		if p == "" || strings.HasPrefix(p, "/") || (len(p) >= 2 && p[1] == ':') {
			continue
		}
		segs := strings.Split(p, "/")
		bad := false
		for _, seg := range segs {
			if seg == "" || seg == "." || seg == ".." || strings.EqualFold(seg, ".git") {
				bad = true
				break
			}
		}
		if bad || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}
