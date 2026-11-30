package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseOptions(t *testing.T) {
	opts, err := parseOptions([]string{
		"--source", "source", "--out", "output", "--profile", "minimal",
		"--expected-commit", strings.Repeat("a", 40),
	})
	if err != nil {
		t.Fatal(err)
	}
	if opts.source != "source" || opts.out != "output" || opts.profile != "minimal" {
		t.Fatalf("unexpected options: %+v", opts)
	}
	if _, err := parseOptions([]string{"--source", "source", "--out", "output"}); err == nil {
		t.Fatal("missing expected commit was accepted")
	}
	if _, err := parseOptions([]string{"--source", "source", "--out", "output", "--expected-commit", "bad"}); err == nil {
		t.Fatal("invalid expected commit was accepted")
	}
}

func TestVerifyInventoryGoldenCounts(t *testing.T) {
	counts := inventoryCounts{
		TrackedFiles: 794, Agents: 49, Workers: 38, GovernanceRoles: 11,
		Skills: 78, SkillAliases: 3, SkillSupport: 131, TeamWorkflows: 9,
		Templates: 70, TemplateSupport: 4, Hooks: 18, PathRules: 14,
		Scripts: 54, EngineAssets: 28, GenreAssets: 74,
		MinimalAgents: 5, MinimalTeams: 2, FullAgents: 38, FullTeams: 12,
		GeneratedSkills: 79, TeamsGenerated: 14,
	}
	if err := verifyInventory(counts); err != nil {
		t.Fatal(err)
	}
	counts.Skills++
	if err := verifyInventory(counts); err == nil {
		t.Fatal("inventory mismatch was accepted")
	}
}

func TestValidateOutputTargetRefusesUnknownFiles(t *testing.T) {
	root := t.TempDir()
	out := filepath.Join(root, "assets")
	if err := os.MkdirAll(filepath.Join(out, "minimal"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "minimal", "pack.arpack"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := validateOutputTarget(out, strings.Repeat("a", 40), false); err == nil {
		t.Fatal("non-empty output was accepted without force")
	}
	if err := validateOutputTarget(out, strings.Repeat("a", 40), true); err == nil {
		t.Fatal("unrecognized output was accepted with force")
	}
	packSum, err := fileSHA256(filepath.Join(out, "minimal", "pack.arpack"))
	if err != nil {
		t.Fatal(err)
	}
	metadata := generatorMetadata{
		Upstream: upstreamRepo, Commit: strings.Repeat("a", 40), GeneratorVersion: generatorVersion,
		Artifacts: []artifactRecord{{Path: "minimal/pack.arpack", SHA256: packSum, Size: 3}},
	}
	data, err := json.Marshal(metadata)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "generator.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "unrelated.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := validateOutputTarget(out, strings.Repeat("a", 40), true); err == nil {
		t.Fatal("unknown file in generated output was accepted")
	}
	if err := os.Remove(filepath.Join(out, "unrelated.txt")); err != nil {
		t.Fatal(err)
	}
	if err := validateOutputTarget(out, strings.Repeat("a", 40), true); err != nil {
		t.Fatalf("previous generated output rejected: %v", err)
	}
}

func TestClassifyEngineReferencesSeparatelyFromEngineAssets(t *testing.T) {
	reference := classifySourceFile(&sourceFile{Path: "docs/engine-reference/godot/VERSION.md", risks: []string{"none"}})
	if reference.Type != "engine-reference" || reference.Owner != "ccgs-setup-engine" || reference.Disposition != "support-file" {
		t.Fatalf("unexpected engine reference classification: %+v", reference)
	}
	if len(reference.Artifacts) != 1 || reference.Artifacts[0] != "skills/ccgs-setup-engine.zip#references/engine-reference/godot/VERSION.md" {
		t.Fatalf("unexpected engine reference artifact: %v", reference.Artifacts)
	}
	asset := classifySourceFile(&sourceFile{Path: ".claude/engines/web/README.md", risks: []string{"none"}})
	if asset.Type != "engine-asset" || asset.Owner != "ccgs-template-library" {
		t.Fatalf("unexpected engine asset classification: %+v", asset)
	}
}

func TestPathsOverlap(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	out := filepath.Join(root, "assets")
	if !pathsOverlap(source, filepath.Join(source, "generated")) {
		t.Fatal("child output was not rejected")
	}
	if !pathsOverlap(filepath.Join(source, "child"), source) {
		t.Fatal("parent output was not rejected")
	}
	if pathsOverlap(source, out) {
		t.Fatal("independent paths reported as overlapping")
	}
}

func TestResolveOutputPathResolvesSymlinkedParent(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "source-link")
	if err := os.Symlink(source, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	resolved, err := resolveOutputPath(filepath.Join(link, "generated", "assets"))
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(source, "generated", "assets")
	if !samePath(resolved, want) {
		t.Fatalf("resolved output = %q, want %q", resolved, want)
	}
	if !pathsOverlap(source, resolved) {
		t.Fatal("symlinked output parent bypassed source overlap check")
	}
}

func TestResolveOutputPathRejectsSymlinkTarget(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "output")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := resolveOutputPath(link); err == nil {
		t.Fatal("symlink output target was accepted")
	}
}

func TestSelectedProfiles(t *testing.T) {
	if got := selectedProfiles("all"); !reflect.DeepEqual(got, []string{"minimal", "full"}) {
		t.Fatalf("profiles = %v", got)
	}
}
