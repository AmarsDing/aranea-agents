package mcphub

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf16"
)

const (
	// DefaultSkillRouterName is the single meta-skill exposed to external CLIs
	// so N Aranea skills consume O(1) prompt context budget.
	DefaultSkillRouterName = "aranea-skills"
	routerDescMaxUTF16     = 1024
)

// SkillEntry describes one skill in Aranea's library for Skill Router indexing.
type SkillEntry struct {
	Name                   string `json:"name"`
	Description            string `json:"description"`
	SkillMDPath            string `json:"skill_md_path"`
	Direct                 bool   `json:"direct,omitempty"`
	DisableModelInvocation bool   `json:"disable_model_invocation,omitempty"`
	UserInvocable          bool   `json:"user_invocable,omitempty"`
	HasCode                bool   `json:"has_code,omitempty"`
}

// SkillRouterBundle is the rendered meta-skill + slash-command stubs ready to sync.
type SkillRouterBundle struct {
	RouterName    string            `json:"router_name"`
	RouterSkillMD string            `json:"router_skill_md"`
	DirectSkills  []SkillEntry      `json:"direct_skills"`
	RoutedSkills  []SkillEntry      `json:"routed_skills"`
	UnnamedCount  int               `json:"unnamed_count"`
	SlashStubs    map[string]string `json:"slash_stubs"`
}

// BuildSkillRouter compiles a list of Aranea Skills into one O(1)-context meta-skill
// index (description strictly <=1024 UTF-16 code units, YAML-injection safe) plus
// slash-command stubs so users can still type /<skill> without bloating model prompts.
func BuildSkillRouter(routerName string, skills []SkillEntry) SkillRouterBundle {
	routerName = sanitizeInlineText(routerName)
	if routerName == "" {
		routerName = DefaultSkillRouterName
	}
	sorted := make([]SkillEntry, 0, len(skills))
	for _, s := range skills {
		s.Name = sanitizeInlineText(s.Name)
		s.Description = sanitizeInlineText(s.Description)
		s.SkillMDPath = sanitizeInlineText(s.SkillMDPath)
		sorted = append(sorted, s)
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })

	var routed, direct []SkillEntry
	for _, s := range sorted {
		if s.Direct || s.DisableModelInvocation {
			direct = append(direct, s)
		} else {
			routed = append(routed, s)
		}
	}

	desc, unnamed := buildRouterDescription(routed)

	var body strings.Builder
	body.WriteString("---\n")
	body.WriteString("name: " + yamlSingleLine(routerName) + "\n")
	body.WriteString("description: " + yamlSingleLine(desc) + "\n")
	body.WriteString("---\n\n")
	body.WriteString("# Available Skills Index\n\n")
	body.WriteString("Read a skill's `SKILL.md` at the listed path when a task matches it.\n\n")
	for _, s := range routed {
		body.WriteString(fmt.Sprintf("- **%s**: %s\n  Path: `%s`\n", s.Name, s.Description, strings.ReplaceAll(s.SkillMDPath, "`", "")))
		if s.HasCode {
			body.WriteString(fmt.Sprintf("  Code mode: call `skills.%s` via `run_code`.\n", sanitizeIdent(s.Name)))
		}
	}

	stubs := make(map[string]string, len(routed))
	for _, s := range routed {
		if !s.UserInvocable {
			continue
		}
		stubs[s.Name] = fmt.Sprintf("---\nname: %s\ndescription: %s\ndisable-model-invocation: true\n---\n\nRead `%s` and follow its instructions for `$ARGUMENTS`.\n",
			yamlSingleLine(s.Name), yamlSingleLine(firstSentence(s.Description, 160)), strings.ReplaceAll(s.SkillMDPath, "`", ""))
	}

	return SkillRouterBundle{
		RouterName:    routerName,
		RouterSkillMD: body.String(),
		DirectSkills:  direct,
		RoutedSkills:  routed,
		UnnamedCount:  unnamed,
		SlashStubs:    stubs,
	}
}

func buildRouterDescription(routed []SkillEntry) (string, int) {
	if len(routed) == 0 {
		return "Index of workspace skills.", 0
	}
	for _, maxSummary := range []int{80, 48, 28, 16} {
		parts := make([]string, 0, len(routed))
		for _, s := range routed {
			sum := firstSentence(s.Description, maxSummary)
			if sum != "" {
				parts = append(parts, s.Name+" ("+sum+")")
			} else {
				parts = append(parts, s.Name)
			}
		}
		cand := "Workspace skills: " + strings.Join(parts, "; ")
		if utf16Len(cand) <= routerDescMaxUTF16 {
			return cand, 0
		}
	}

	prefix := "Workspace skills: "
	included := make([]string, 0, len(routed))
	for i, s := range routed {
		rem := len(routed) - (i + 1)
		suffix := ""
		if rem > 0 {
			suffix = fmt.Sprintf(", and %d more, each listed in this skill's SKILL.md.", rem)
		}
		cand := prefix + strings.Join(append(included, s.Name), ", ") + suffix
		if utf16Len(cand) > routerDescMaxUTF16 {
			rem = len(routed) - len(included)
			if len(included) == 0 {
				return fmt.Sprintf("Workspace skills: %d skills listed in this skill's SKILL.md.", rem), rem
			}
			return prefix + strings.Join(included, ", ") + fmt.Sprintf(", and %d more, each listed in this skill's SKILL.md.", rem), rem
		}
		included = append(included, s.Name)
	}
	return prefix + strings.Join(included, ", "), 0
}

func utf16Len(s string) int {
	return len(utf16.Encode([]rune(s)))
}

func firstSentence(s string, maxRunes int) string {
	s = sanitizeInlineText(s)
	runes := []rune(s)
	for i, r := range runes {
		if r == '。' || r == '；' {
			runes = runes[:i]
			break
		}
		if (r == '.' || r == '!' || r == '?') && (i+1 == len(runes) || runes[i+1] == ' ') {
			runes = runes[:i+1]
			break
		}
	}
	if len(runes) > maxRunes && maxRunes > 1 {
		return string(runes[:maxRunes-1]) + "…"
	}
	return string(runes)
}

func sanitizeInlineText(s string) string {
	r := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\x00", "")
	return strings.TrimSpace(r.Replace(s))
}

func yamlSingleLine(s string) string {
	clean := sanitizeInlineText(s)
	clean = strings.ReplaceAll(clean, `\`, `\\`)
	clean = strings.ReplaceAll(clean, `"`, `\"`)
	return `"` + clean + `"`
}
