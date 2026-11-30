package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	skillimporter "aranea-agents/internal/skill/importer"
)

const (
	maxSkillZipBytes   int64 = 20 * 1024 * 1024
	maxSkillFileBytes  int64 = 2 * 1024 * 1024
	maxSkillTotalBytes int64 = 100 * 1024 * 1024
	maxSkillFiles            = 200
)

var skillAliases = map[string]string{
	"changelog": "write-changelog",
	"help":      "next-step",
	"settings":  "project-settings",
}

type skillPackage struct {
	Slug      string
	Source    string
	AliasFor  string
	Files     map[string][]byte
	Zip       []byte
	FileCount int
	TotalSize int64
}

func buildSkillPackages(tree *sourceTree, scriptOwners map[string][]string) ([]*skillPackage, error) {
	slugs := make([]string, 0)
	for _, file := range tree.Files {
		if strings.HasPrefix(file.Path, ".claude/skills/") && path.Base(file.Path) == "SKILL.md" {
			slugs = append(slugs, skillSlugFromPath(file.Path))
		}
	}
	sort.Strings(slugs)
	if len(slugs) != 78 {
		return nil, fmt.Errorf("expected 78 upstream skills, got %d", len(slugs))
	}
	packages := make([]*skillPackage, 0, len(slugs)+1)
	for _, slug := range slugs {
		pkg, err := buildSkillPackage(tree, slug, scriptOwners)
		if err != nil {
			return nil, err
		}
		packages = append(packages, pkg)
	}
	template, err := buildTemplateLibrary(tree, scriptOwners)
	if err != nil {
		return nil, err
	}
	packages = append(packages, template)
	return packages, nil
}

func buildSkillPackage(tree *sourceTree, slug string, scriptOwners map[string][]string) (*skillPackage, error) {
	rel := ".claude/skills/" + slug + "/SKILL.md"
	file := tree.ByPath[rel]
	if file == nil {
		return nil, fmt.Errorf("skill source %s is missing", rel)
	}
	doc, err := parseSourceDocument(file.Data)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", rel, err)
	}
	name := frontString(doc.Frontmatter, "name")
	if name == "" {
		name = slug
	}
	if name != slug {
		return nil, fmt.Errorf("skill %s declares mismatched name %q", rel, name)
	}
	description := frontString(doc.Frontmatter, "description")
	if description == "" {
		return nil, fmt.Errorf("skill %s has no description", rel)
	}
	aliasFor := skillAliases[slug]
	body := strings.TrimSpace(doc.Body)
	if aliasFor != "" {
		body += "\n\n## aranea alias mapping\n\nInvoke `ccgs-" + aliasFor + "` in aranea. The original alias name is `" + slug + "`.\n"
	}
	if slug == "setup-engine" {
		body += "\n\n## aranea reference mapping\n\nUpstream `docs/engine-reference/` files are packaged under `references/engine-reference/`. Read the packaged copy when the project workspace does not already contain verified engine references.\n"
	}
	body += "\n\n## aranea execution boundary\n\nUpstream Claude Code Hooks and dynamic shell snippets are not executed. Helper scripts require the pooled sandbox; CCGS browser QA uses /tmp/game-web-project and /opt/aranea/run-qa.mjs. Host shell, automatic git push/tag, deployment and publishing are not granted by this Skill.\n"
	front := renderSkillFrontmatter("ccgs-"+slug, description, doc.Frontmatter)
	files := map[string][]byte{
		"SKILL.md": []byte(front + body + "\n"),
	}
	prefix := ".claude/skills/" + slug + "/"
	for _, source := range tree.Files {
		if !strings.HasPrefix(source.Path, prefix) || source.Path == rel {
			continue
		}
		files[strings.TrimPrefix(source.Path, prefix)] = source.Data
	}
	if slug == "setup-engine" {
		for _, source := range tree.Files {
			if strings.HasPrefix(source.Path, "docs/engine-reference/") {
				files["references/engine-reference/"+strings.TrimPrefix(source.Path, "docs/engine-reference/")] = source.Data
			}
		}
	}
	addReferencedScripts(files, tree, scriptOwners, "skill:"+slug)
	provenance, err := renderSkillProvenance(tree, file, doc.Frontmatter, aliasFor, files)
	if err != nil {
		return nil, err
	}
	files["CCGS-PROVENANCE.md"] = provenance
	return finishSkillPackage("ccgs-"+slug, rel, aliasFor, files)
}

func buildTemplateLibrary(tree *sourceTree, scriptOwners map[string][]string) (*skillPackage, error) {
	files := map[string][]byte{
		"SKILL.md": []byte(renderTemplateLibrarySkill()),
	}
	prefix := ".claude/docs/templates/"
	for _, source := range tree.Files {
		if !strings.HasPrefix(source.Path, prefix) {
			continue
		}
		files["templates/"+strings.TrimPrefix(source.Path, prefix)] = source.Data
	}
	for _, source := range tree.Files {
		switch {
		case strings.HasPrefix(source.Path, ".claude/engines/"):
			files["references/engines/"+strings.TrimPrefix(source.Path, ".claude/engines/")] = source.Data
		case strings.HasPrefix(source.Path, ".claude/genres/"):
			files["references/genres/"+strings.TrimPrefix(source.Path, ".claude/genres/")] = source.Data
		}
	}
	addReferencedScripts(files, tree, scriptOwners, "skill:ccgs-template-library")
	provenance, err := renderTemplateProvenance(tree, files)
	if err != nil {
		return nil, err
	}
	files["CCGS-PROVENANCE.md"] = provenance
	return finishSkillPackage("ccgs-template-library", prefix, "", files)
}

func renderSkillFrontmatter(name, description string, upstream map[string]any) string {
	tools := mapClaudeTools(frontStrings(upstream, "allowed-tools"))
	var out strings.Builder
	out.WriteString("---\n")
	out.WriteString("name: " + strconv.Quote(name) + "\n")
	out.WriteString("description: " + strconv.Quote(description) + "\n")
	out.WriteString("tags: [ccgs, game-development]\n")
	out.WriteString("tools: [" + strings.Join(tools, ", ") + "]\n")
	out.WriteString("source: imported\n")
	out.WriteString("trust_level: T4\n")
	out.WriteString("---\n\n")
	return out.String()
}

func renderTemplateLibrarySkill() string {
	return `---
name: "ccgs-template-library"
description: "Browse and adapt the complete Claude Code Game Studios templates and engine/genre references, including game design, architecture, QA, release, audio, narrative and one-shot web templates."
tags: [ccgs, game-development, templates]
tools: [read_file, search_file, search_content, save_file, diff_edit]
source: imported
trust_level: T4
---

# CCGS Template Library

Use the files under templates/ and references/ as source material. Copy only the template or reference needed into the shared Team project workspace and adapt it to the approved game design. Preserve licensing and provenance. JavaScript and HTML templates are assets, not permission to execute host commands or access the network.
`
}

func linkScriptReferences(tree *sourceTree, owners map[string][]string, file *sourceFile, owner string) {
	for _, match := range scriptReferencePattern.FindAllString(string(file.Data), -1) {
		match = strings.TrimRight(match, ".,;:)")
		if tree.ByPath[match] != nil {
			owners[match] = appendUnique(owners[match], owner)
		}
	}
}

func propagateScriptOwners(tree *sourceTree, owners map[string][]string) {
	for range tree.Files {
		for _, file := range tree.Files {
			for _, owner := range owners[file.Path] {
				linkScriptReferences(tree, owners, file, owner)
			}
		}
	}
}

func addReferencedScripts(files map[string][]byte, tree *sourceTree, scriptOwners map[string][]string, owner string) {
	for sourcePath, owners := range scriptOwners {
		matched := false
		for _, candidate := range owners {
			if candidate == owner {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		files[sourcePath] = tree.ByPath[sourcePath].Data
	}
}

func renderSkillProvenance(tree *sourceTree, source *sourceFile, front map[string]any, aliasFor string, files map[string][]byte) ([]byte, error) {
	frontYAML, err := yaml.Marshal(front)
	if err != nil {
		return nil, err
	}
	var out strings.Builder
	out.WriteString("# CCGS provenance\n\n")
	fmt.Fprintf(&out, "- Upstream: %s\n- Version: %s\n- Commit: %s\n- License: MIT\n- Source: `%s`\n- SHA-256: `%s`\n", upstreamRepo, tree.Version, tree.Commit, source.Path, source.SHA256)
	if aliasFor != "" {
		fmt.Fprintf(&out, "- Legacy alias: `%s` → `ccgs-%s`\n", skillSlugFromPath(source.Path), aliasFor)
	}
	out.WriteString("\n## Original frontmatter\n\n```yaml\n")
	out.Write(frontYAML)
	out.WriteString("```\n\n## aranea mapping\n\n")
	out.WriteString("- Claude `allowed-tools` is merged with the selected aranea tools profile; Agent/platform deny rules always win.\n- `Bash(...)` maps only to pooled sandbox `codeexec`, never host shell.\n- Claude Hooks/settings/statusline are excluded.\n- `.sh` support files are retained as untrusted assets and are never auto-executed.\n")
	out.WriteString("\n## Packaged support files\n\n")
	names := sortedFileNames(files)
	for _, name := range names {
		fmt.Fprintf(&out, "- `%s`\n", name)
	}
	return []byte(out.String()), nil
}

func renderTemplateProvenance(tree *sourceTree, files map[string][]byte) ([]byte, error) {
	var out strings.Builder
	fmt.Fprintf(&out, "# CCGS provenance\n\n- Upstream: %s\n- Version: %s\n- Commit: %s\n- License: MIT\n- Source: `.claude/docs/templates/`\n\n", upstreamRepo, tree.Version, tree.Commit)
	out.WriteString("All upstream Markdown templates and support files are retained under `templates/`; engine and genre references are retained under `references/`. Helper scripts are untrusted sandbox-only assets; Claude Hooks are not included.\n\n## Files\n\n")
	for _, name := range sortedFileNames(files) {
		fmt.Fprintf(&out, "- `%s`\n", name)
	}
	return []byte(out.String()), nil
}

func finishSkillPackage(slug, source, aliasFor string, files map[string][]byte) (*skillPackage, error) {
	if len(files) > maxSkillFiles {
		return nil, fmt.Errorf("skill %s has %d files, limit %d", slug, len(files), maxSkillFiles)
	}
	var total int64
	for name, data := range files {
		if !safeArchivePath(name) {
			return nil, fmt.Errorf("skill %s contains unsafe path %q", slug, name)
		}
		if int64(len(data)) > maxSkillFileBytes {
			return nil, fmt.Errorf("skill %s file %s exceeds 2 MiB", slug, name)
		}
		total += int64(len(data))
	}
	if total > maxSkillTotalBytes {
		return nil, fmt.Errorf("skill %s exceeds total uncompressed limit", slug)
	}
	candidate, _, _ := skillimporter.ValidateSkillPackage(files, slug, nil, true)
	if len(candidate.Blocks) != 0 {
		return nil, fmt.Errorf("skill %s failed import validation: %v", slug, candidate.Blocks)
	}
	zipData, err := deterministicZip(files)
	if err != nil {
		return nil, fmt.Errorf("zip skill %s: %w", slug, err)
	}
	if int64(len(zipData)) > maxSkillZipBytes {
		return nil, fmt.Errorf("skill %s zip exceeds 20 MiB", slug)
	}
	if err := validateSkillZip(zipData, files); err != nil {
		return nil, fmt.Errorf("validate skill %s zip: %w", slug, err)
	}
	return &skillPackage{Slug: slug, Source: source, AliasFor: aliasFor, Files: files, Zip: zipData, FileCount: len(files), TotalSize: total}, nil
}

func deterministicZip(files map[string][]byte) ([]byte, error) {
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	names := sortedFileNames(files)
	for _, name := range names {
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		header.SetModTime(time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC))
		header.SetMode(0o644)
		entry, err := writer.CreateHeader(header)
		if err != nil {
			return nil, err
		}
		if _, err := entry.Write(files[name]); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func validateSkillZip(data []byte, expected map[string][]byte) error {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	if len(reader.File) != len(expected) {
		return fmt.Errorf("zip entry count %d does not match %d", len(reader.File), len(expected))
	}
	seen := make(map[string]bool, len(reader.File))
	for _, file := range reader.File {
		name := strings.ReplaceAll(file.Name, "\\", "/")
		if !safeArchivePath(name) || seen[name] {
			return fmt.Errorf("unsafe or duplicate zip path %q", name)
		}
		seen[name] = true
		if file.UncompressedSize64 > uint64(maxSkillFileBytes) {
			return fmt.Errorf("zip file %s exceeds 2 MiB", name)
		}
		rc, err := file.Open()
		if err != nil {
			return err
		}
		content, readErr := io.ReadAll(io.LimitReader(rc, maxSkillFileBytes+1))
		closeErr := rc.Close()
		if readErr != nil {
			return readErr
		}
		if closeErr != nil {
			return closeErr
		}
		if !bytes.Equal(content, expected[name]) {
			return fmt.Errorf("zip content mismatch for %s", name)
		}
	}
	return nil
}

func safeArchivePath(name string) bool {
	return name != "" && name != "." && !strings.Contains(name, "\\") && !path.IsAbs(name) && !strings.Contains(name, "..") && path.Clean(name) == name
}

func sortedFileNames(files map[string][]byte) []string {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
