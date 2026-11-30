package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"aranea-agents/internal/biz/pack"
)

type converterOptions struct {
	source         string
	out            string
	profile        string
	expectedCommit string
	sourceCommit   string
	force          bool
}

type generatorMetadata struct {
	SchemaVersion    int              `json:"schema_version"`
	Upstream         string           `json:"upstream"`
	Version          string           `json:"version"`
	Commit           string           `json:"commit"`
	License          string           `json:"license"`
	GeneratorVersion string           `json:"generator_version"`
	GoVersion        string           `json:"go_version"`
	Profiles         []string         `json:"profiles"`
	Counts           inventoryCounts  `json:"counts"`
	Artifacts        []artifactRecord `json:"artifacts"`
}

type artifactRecord struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "ccgs-converter:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	opts, err := parseOptions(args)
	if err != nil {
		return err
	}
	tree, err := loadSourceTree(opts.source, opts.expectedCommit, opts.sourceCommit)
	if err != nil {
		return err
	}
	out, err := resolveOutputPath(opts.out)
	if err != nil {
		return err
	}
	if pathsOverlap(tree.Root, out) {
		return fmt.Errorf("output directory must not overlap the source tree")
	}
	if err := validateOutputTarget(out, tree.Commit, opts.force); err != nil {
		return err
	}
	scriptOwners := collectScriptOwners(tree)
	packages, err := buildSkillPackages(tree, scriptOwners)
	if err != nil {
		return err
	}
	packs, err := buildGameStudioPacks(tree, packages)
	if err != nil {
		return err
	}
	governance, governanceRecords, err := governancePolicies(tree)
	if err != nil {
		return err
	}
	catalog := buildSourceCatalog(tree, scriptOwners, fullTeamDefinitions())
	catalog.TeamLowering = teamLoweringRecords()
	catalog.Governance = governanceRecords
	catalog.Exclusions = buildExclusions(catalog.Files)
	catalog.Counts.TeamsGenerated = len(allTeamDefinitions())
	catalog.Counts.GeneratedSkills = len(packages)
	if err := verifyInventory(catalog.Counts); err != nil {
		return err
	}
	license, err := requiredSourceFile(tree, "LICENSE")
	if err != nil {
		return err
	}
	profiles := selectedProfiles(opts.profile)
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return fmt.Errorf("create output parent: %w", err)
	}
	temp, err := os.MkdirTemp(filepath.Dir(out), "."+filepath.Base(out)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temporary output: %w", err)
	}
	defer os.RemoveAll(temp)
	for _, profile := range profiles {
		p := packs[profile]
		if err := validatePackRoundTrip(p); err != nil {
			return fmt.Errorf("validate %s profile: %w", profile, err)
		}
		var buffer bytes.Buffer
		if err := pack.WritePackDeterministic(p, &buffer); err != nil {
			return err
		}
		data := buffer.Bytes()
		rel := profile + "/ccgs-game-studio-" + profile + ".arpack"
		if err := writeGeneratedFile(temp, rel, data); err != nil {
			return err
		}
	}
	for _, pkg := range packages {
		if err := writeGeneratedFile(temp, "skills/"+pkg.Slug+".zip", pkg.Zip); err != nil {
			return err
		}
	}
	if err := writeGeneratedFile(temp, "governance-policies.md", governance); err != nil {
		return err
	}
	if err := writeGeneratedFile(temp, "LICENSE", license); err != nil {
		return err
	}
	catalogYAML, err := marshalYAML(catalog)
	if err != nil {
		return fmt.Errorf("serialize source catalog: %w", err)
	}
	if err := writeGeneratedFile(temp, "source-catalog.yaml", catalogYAML); err != nil {
		return err
	}
	artifacts, err := collectArtifacts(temp)
	if err != nil {
		return err
	}
	metadata := generatorMetadata{
		SchemaVersion: 1, Upstream: upstreamRepo, Version: tree.Version, Commit: tree.Commit,
		License: "MIT", GeneratorVersion: generatorVersion, GoVersion: runtime.Version(),
		Profiles: profiles, Counts: catalog.Counts, Artifacts: artifacts,
	}
	metadataJSON, err := json.MarshalIndent(metadata, "", "  ")
	if err != nil {
		return fmt.Errorf("serialize generator metadata: %w", err)
	}
	metadataJSON = append(metadataJSON, '\n')
	if err := writeGeneratedFile(temp, "generator.json", metadataJSON); err != nil {
		return err
	}
	checksums, err := renderChecksums(temp)
	if err != nil {
		return err
	}
	if err := writeGeneratedFile(temp, "SHA256SUMS", checksums); err != nil {
		return err
	}
	if err := installOutput(temp, out); err != nil {
		return err
	}
	fmt.Printf("generated CCGS %s at %s (profiles: %s, skills: %d)\n", tree.Version, out, strings.Join(profiles, ","), len(packages))
	return nil
}

func parseOptions(args []string) (converterOptions, error) {
	var opts converterOptions
	flags := flag.NewFlagSet("ccgs-converter", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	flags.StringVar(&opts.source, "source", "", "clean upstream CCGS source directory")
	flags.StringVar(&opts.out, "out", "", "output asset directory")
	flags.StringVar(&opts.out, "output", "", "alias for --out")
	flags.StringVar(&opts.profile, "profile", "all", "minimal, full, or all")
	flags.StringVar(&opts.expectedCommit, "expected-commit", "", "required upstream commit")
	flags.StringVar(&opts.sourceCommit, "source-commit", "", "declared commit for a source without .git")
	flags.BoolVar(&opts.force, "force", false, "replace a previously generated output directory")
	if err := flags.Parse(args); err != nil {
		return opts, err
	}
	if flags.NArg() != 0 {
		return opts, fmt.Errorf("unexpected positional arguments: %s", strings.Join(flags.Args(), " "))
	}
	if strings.TrimSpace(opts.source) == "" || strings.TrimSpace(opts.out) == "" || strings.TrimSpace(opts.expectedCommit) == "" {
		return opts, fmt.Errorf("--source, --out, and --expected-commit are required")
	}
	if len(opts.expectedCommit) != 40 {
		return opts, fmt.Errorf("--expected-commit must be a full 40-character commit")
	}
	if _, err := hex.DecodeString(opts.expectedCommit); err != nil {
		return opts, fmt.Errorf("--expected-commit is not hexadecimal")
	}
	if opts.profile != "minimal" && opts.profile != "full" && opts.profile != "all" {
		return opts, fmt.Errorf("--profile must be minimal, full, or all")
	}
	return opts, nil
}

func selectedProfiles(profile string) []string {
	switch profile {
	case "minimal":
		return []string{"minimal"}
	case "full":
		return []string{"full"}
	default:
		return []string{"minimal", "full"}
	}
}

func requiredSourceFile(tree *sourceTree, rel string) ([]byte, error) {
	file := tree.ByPath[rel]
	if file == nil {
		return nil, fmt.Errorf("required upstream file %s is missing", rel)
	}
	return file.Data, nil
}

func verifyInventory(counts inventoryCounts) error {
	expected := inventoryCounts{
		TrackedFiles: 794, Agents: 49, Workers: 38, GovernanceRoles: 11,
		Skills: 78, SkillAliases: 3, SkillSupport: 131, TeamWorkflows: 9,
		Templates: 70, TemplateSupport: 4, Hooks: 18, PathRules: 14,
		Scripts: 54, EngineAssets: 28, GenreAssets: 74,
		MinimalAgents: 5, MinimalTeams: 2, FullAgents: 38, FullTeams: 12,
		GeneratedSkills: 79, TeamsGenerated: 14,
	}
	if counts != expected {
		return fmt.Errorf("upstream inventory mismatch: got %+v, want %+v", counts, expected)
	}
	return nil
}

func buildExclusions(entries []catalogEntry) []exclusionRecord {
	out := make([]exclusionRecord, 0)
	for _, entry := range entries {
		switch entry.Disposition {
		case "excluded-runtime-hook":
			out = append(out, exclusionRecord{Path: entry.Path, Reason: "Claude Code runtime Hook; converted policies do not execute upstream Hook scripts."})
		case "excluded-claude-settings":
			out = append(out, exclusionRecord{Path: entry.Path, Reason: "Claude Code settings/statusline are host-client configuration and are not aranea runtime assets."})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

func validateOutputTarget(out, commit string, force bool) error {
	info, err := os.Lstat(out)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect output: %w", err)
	}
	if !info.IsDir() || info.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("output must be a real directory: %s", out)
	}
	entries, err := os.ReadDir(out)
	if err != nil {
		return fmt.Errorf("read output: %w", err)
	}
	if len(entries) == 0 {
		return nil
	}
	if !force {
		return fmt.Errorf("output directory is not empty; use --force to replace a previous CCGS generation")
	}
	data, err := os.ReadFile(filepath.Join(out, "generator.json"))
	if err != nil {
		return fmt.Errorf("refuse to replace unrecognized output directory: %w", err)
	}
	var metadata generatorMetadata
	if err := json.Unmarshal(data, &metadata); err != nil {
		return fmt.Errorf("refuse to replace unrecognized output directory: %w", err)
	}
	if metadata.Upstream != upstreamRepo || metadata.Commit != commit || metadata.GeneratorVersion != generatorVersion {
		return fmt.Errorf("refuse to replace output from a different upstream or generator")
	}
	return validateGeneratedOutput(out, metadata)
}

func validateGeneratedOutput(root string, metadata generatorMetadata) error {
	known := make(map[string]string, len(metadata.Artifacts)+2)
	for _, artifact := range metadata.Artifacts {
		known[artifact.Path] = artifact.SHA256
	}
	known["generator.json"] = ""
	known["SHA256SUMS"] = ""
	err := filepath.WalkDir(root, func(full string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("refuse to replace output containing symlink %s", full)
		}
		rel, err := filepath.Rel(root, full)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		expected, ok := known[rel]
		if !ok {
			return fmt.Errorf("refuse to replace output containing unknown file %s", rel)
		}
		if expected == "" {
			return nil
		}
		actual, err := fileSHA256(full)
		if err != nil {
			return err
		}
		if actual != expected {
			return fmt.Errorf("refuse to replace output containing modified file %s", rel)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("refuse to replace unrecognized output directory: %w", err)
	}
	return nil
}

func resolveOutputPath(raw string) (string, error) {
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", fmt.Errorf("resolve output: %w", err)
	}
	if info, err := os.Lstat(abs); err == nil {
		if info.Mode()&fs.ModeSymlink != 0 {
			return "", fmt.Errorf("output must not be a symlink: %s", abs)
		}
		resolved, err := filepath.EvalSymlinks(abs)
		if err != nil {
			return "", fmt.Errorf("resolve output symlinks: %w", err)
		}
		return resolved, nil
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("inspect output: %w", err)
	}

	current := abs
	suffix := make([]string, 0)
	for {
		parent := filepath.Dir(current)
		if parent == current {
			return "", fmt.Errorf("resolve output: no existing ancestor for %s", abs)
		}
		suffix = append(suffix, filepath.Base(current))
		current = parent
		if _, err := os.Lstat(current); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return "", fmt.Errorf("inspect output ancestor: %w", err)
		}
		resolved, err := filepath.EvalSymlinks(current)
		if err != nil {
			return "", fmt.Errorf("resolve output ancestor symlinks: %w", err)
		}
		for i := len(suffix) - 1; i >= 0; i-- {
			resolved = filepath.Join(resolved, suffix[i])
		}
		return filepath.Clean(resolved), nil
	}
}

func pathsOverlap(first, second string) bool {
	first = filepath.Clean(first)
	second = filepath.Clean(second)
	if samePath(first, second) {
		return true
	}
	for _, pair := range [][2]string{{first, second}, {second, first}} {
		rel, err := filepath.Rel(pair[0], pair[1])
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func samePath(first, second string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(first, second)
	}
	return first == second
}

func writeGeneratedFile(root, rel string, data []byte) error {
	if !safeArchivePath(rel) {
		return fmt.Errorf("unsafe generated path %q", rel)
	}
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return fmt.Errorf("create output directory for %s: %w", rel, err)
	}
	if err := os.WriteFile(full, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", rel, err)
	}
	return nil
}

func collectArtifacts(root string) ([]artifactRecord, error) {
	records := make([]artifactRecord, 0)
	err := filepath.WalkDir(root, func(full string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("generated artifact %s is not regular", full)
		}
		rel, err := filepath.Rel(root, full)
		if err != nil {
			return err
		}
		sum, err := fileSHA256(full)
		if err != nil {
			return err
		}
		records = append(records, artifactRecord{Path: filepath.ToSlash(rel), SHA256: sum, Size: info.Size()})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("collect artifacts: %w", err)
	}
	sort.Slice(records, func(i, j int) bool { return records[i].Path < records[j].Path })
	return records, nil
}

func renderChecksums(root string) ([]byte, error) {
	records, err := collectArtifacts(root)
	if err != nil {
		return nil, err
	}
	var out strings.Builder
	for _, record := range records {
		fmt.Fprintf(&out, "%s  %s\n", record.SHA256, record.Path)
	}
	return []byte(out.String()), nil
}

func fileSHA256(name string) (string, error) {
	data, err := os.ReadFile(name)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func installOutput(temp, out string) error {
	if _, err := os.Lstat(out); os.IsNotExist(err) {
		if err := os.Rename(temp, out); err != nil {
			return fmt.Errorf("install output: %w", err)
		}
		return nil
	}
	backup, err := os.MkdirTemp(filepath.Dir(out), "."+filepath.Base(out)+".backup-*")
	if err != nil {
		return fmt.Errorf("prepare output replacement: %w", err)
	}
	previous := filepath.Join(backup, "previous")
	if err := os.Rename(out, previous); err != nil {
		_ = os.Remove(backup)
		return fmt.Errorf("move previous output: %w", err)
	}
	if err := os.Rename(temp, out); err != nil {
		restoreErr := os.Rename(previous, out)
		_ = os.Remove(backup)
		if restoreErr != nil {
			return fmt.Errorf("install output: %v; restore previous output: %w", err, restoreErr)
		}
		return fmt.Errorf("install output: %w", err)
	}
	if err := os.RemoveAll(backup); err != nil {
		return fmt.Errorf("remove replaced output backup: %w", err)
	}
	return nil
}
