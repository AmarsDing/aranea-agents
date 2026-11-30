package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestBuildSkillPackage_PreservesAliasSupportAndScript(t *testing.T) {
	skillBody := []byte("---\nname: changelog\ndescription: Old name of write-changelog\nallowed-tools:\n  - Read\n  - Bash(bash .claude/scripts/helper.sh *)\nuser-invocable: true\ndisable-model-invocation: true\nfuture-field: kept\n---\n# Changelog\n")
	tree := &sourceTree{Version: upstreamVersion, Commit: "abc0de7", ByPath: map[string]*sourceFile{}}
	tree.ByPath[".claude/skills/changelog/SKILL.md"] = &sourceFile{Path: ".claude/skills/changelog/SKILL.md", Data: skillBody, SHA256: "skill"}
	tree.ByPath[".claude/skills/changelog/references/guide.md"] = &sourceFile{Path: ".claude/skills/changelog/references/guide.md", Data: []byte("guide\n"), SHA256: "guide"}
	tree.ByPath[".claude/scripts/helper.sh"] = &sourceFile{Path: ".claude/scripts/helper.sh", Data: []byte("#!/bin/sh\n"), SHA256: "script"}
	tree.Files = []*sourceFile{
		tree.ByPath[".claude/skills/changelog/SKILL.md"],
		tree.ByPath[".claude/skills/changelog/references/guide.md"],
		tree.ByPath[".claude/scripts/helper.sh"],
	}
	owners := collectScriptOwners(tree)
	pkg, err := buildSkillPackage(tree, "changelog", owners)
	if err != nil {
		t.Fatalf("buildSkillPackage: %v", err)
	}
	if pkg.AliasFor != "write-changelog" {
		t.Fatalf("AliasFor = %q", pkg.AliasFor)
	}
	if string(pkg.Files["references/guide.md"]) != "guide\n" {
		t.Fatal("support file not preserved")
	}
	if _, ok := pkg.Files[".claude/scripts/helper.sh"]; !ok {
		t.Fatal("referenced script not packaged")
	}
	normalized := string(pkg.Files["SKILL.md"])
	for _, want := range []string{"name: \"ccgs-changelog\"", "tools: [read_file, codeexec]", "trust_level: T4", "ccgs-write-changelog"} {
		if !strings.Contains(normalized, want) {
			t.Fatalf("normalized SKILL.md missing %q", want)
		}
	}
	provenance := string(pkg.Files["CCGS-PROVENANCE.md"])
	if !strings.Contains(provenance, "future-field: kept") || !strings.Contains(provenance, "Legacy alias") {
		t.Fatalf("provenance incomplete: %s", provenance)
	}
	if !strings.Contains(provenance, "merged with the selected aranea tools profile") || !strings.Contains(provenance, "deny rules always win") {
		t.Fatalf("provenance does not describe tool policy semantics: %s", provenance)
	}
	if strings.Contains(provenance, "is intersected") {
		t.Fatalf("provenance retains incorrect intersection semantics: %s", provenance)
	}
	second, err := deterministicZip(pkg.Files)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pkg.Zip, second) {
		t.Fatal("skill zip is not deterministic")
	}
}

func TestBuildSkillPackage_PackagesEngineReferenceDocs(t *testing.T) {
	skillBody := []byte("---\nname: setup-engine\ndescription: Set up an engine\nallowed-tools: Read\n---\n# Engine setup\n")
	tree := &sourceTree{Version: upstreamVersion, Commit: "abc0de7", ByPath: map[string]*sourceFile{}}
	tree.ByPath[".claude/skills/setup-engine/SKILL.md"] = &sourceFile{Path: ".claude/skills/setup-engine/SKILL.md", Data: skillBody, SHA256: "skill"}
	tree.ByPath["docs/engine-reference/godot/VERSION.md"] = &sourceFile{Path: "docs/engine-reference/godot/VERSION.md", Data: []byte("Godot 4.7\n"), SHA256: "version"}
	tree.Files = []*sourceFile{tree.ByPath[".claude/skills/setup-engine/SKILL.md"], tree.ByPath["docs/engine-reference/godot/VERSION.md"]}
	pkg, err := buildSkillPackage(tree, "setup-engine", nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(pkg.Files["references/engine-reference/godot/VERSION.md"]) != "Godot 4.7\n" {
		t.Fatal("engine reference was not preserved")
	}
	if !strings.Contains(string(pkg.Files["SKILL.md"]), "references/engine-reference/") {
		t.Fatal("normalized skill does not explain the packaged reference path")
	}
}

func TestReferencedAssetScriptsArePackaged(t *testing.T) {
	tree := &sourceTree{Version: upstreamVersion, Commit: "abc0de7", ByPath: map[string]*sourceFile{}}
	files := map[string]string{
		".claude/skills/setup-engine/SKILL.md":   "---\nname: setup-engine\ndescription: Engine\n---\n",
		"docs/engine-reference/godot/VERSION.md": "Run .claude/scripts/engine-check.sh\n",
		".claude/engines/web/README.md":          "Run .claude/scripts/vendor-three.sh\n",
		".claude/scripts/engine-check.sh":        "#!/bin/sh\n",
		".claude/scripts/vendor-three.sh":        "#!/bin/sh\n",
		".claude/scripts/project-coherence.sh":   "bash .claude/scripts/web-detect.sh\n",
		".claude/scripts/web-detect.sh":          "#!/bin/sh\n",
	}
	for rel, data := range files {
		tree.ByPath[rel] = &sourceFile{Path: rel, Data: []byte(data), SHA256: rel}
		tree.Files = append(tree.Files, tree.ByPath[rel])
	}
	tree.ByPath[".claude/engines/web/README.md"].Data = []byte("Run .claude/scripts/vendor-three.sh and .claude/scripts/project-coherence.sh\n")
	owners := collectScriptOwners(tree)
	engine, err := buildSkillPackage(tree, "setup-engine", owners)
	if err != nil {
		t.Fatal(err)
	}
	if string(engine.Files[".claude/scripts/engine-check.sh"]) != "#!/bin/sh\n" {
		t.Fatal("engine-reference script was not packaged")
	}
	template, err := buildTemplateLibrary(tree, owners)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{".claude/scripts/vendor-three.sh", ".claude/scripts/project-coherence.sh", ".claude/scripts/web-detect.sh"} {
		if _, ok := template.Files[rel]; !ok {
			t.Fatalf("template library missing %s", rel)
		}
	}
}

func TestSafeArchivePath(t *testing.T) {
	for _, value := range []string{"../escape", "/absolute", "a/../b", "a\\b", "."} {
		if safeArchivePath(value) {
			t.Errorf("safeArchivePath(%q) = true", value)
		}
	}
	if !safeArchivePath("references/guide.md") {
		t.Fatal("safe relative path rejected")
	}
}
