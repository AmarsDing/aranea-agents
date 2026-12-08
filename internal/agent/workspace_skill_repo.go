package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"aranea-agents/internal/agent/reposkills"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/skill/manifest"

	trpcskill "trpc.group/trpc-go/trpc-agent-go/skill"
)

// workspaceSkillRepo overlays trusted-workspace SKILL.md trees onto the
// platform skill repository so skill_load / $slug can read repo-local
// manuals without importing them into the DB (F3).
type workspaceSkillRepo struct {
	inner trpcskill.Repository
	cwd   string
	roots []string
}

func wrapWorkspaceSkillsRepo(ctx context.Context, ag biz.Agent, deps TRPCBuilderDeps, inner trpcskill.Repository) trpcskill.Repository {
	if inner == nil || !ShouldAttachWorkingContract(ag) {
		return inner
	}
	cwd, err := resolveToolWorkspaceRoot(ctx, ag, deps, "")
	if err != nil || cwd == "" {
		return inner
	}
	return &workspaceSkillRepo{inner: inner, cwd: cwd, roots: []string{cwd}}
}

func workspaceSkillEntries(ctx context.Context, ag biz.Agent, deps TRPCBuilderDeps) []reposkills.Entry {
	if !ShouldAttachWorkingContract(ag) {
		return nil
	}
	cwd, err := resolveToolWorkspaceRoot(ctx, ag, deps, "")
	if err != nil || cwd == "" {
		return nil
	}
	return reposkills.Scan(cwd, []string{cwd})
}

func (r *workspaceSkillRepo) entries() []reposkills.Entry {
	if r == nil {
		return nil
	}
	return reposkills.Scan(r.cwd, r.roots)
}

func (r *workspaceSkillRepo) Summaries() []trpcskill.Summary {
	out := r.inner.Summaries()
	return mergeWorkspaceSummaries(out, r.entries())
}

func innerOwnsSkill(summaries []trpcskill.Summary, name string) bool {
	targetLow := strings.ToLower(strings.TrimSpace(name))
	targetNorm := biz.NormalizeSkillSlug(name)
	if targetLow == "" && targetNorm == "" {
		return false
	}
	for _, s := range summaries {
		sLow := strings.ToLower(strings.TrimSpace(s.Name))
		if targetLow != "" && sLow == targetLow {
			return true
		}
		if targetNorm != "" && biz.NormalizeSkillSlug(s.Name) == targetNorm {
			return true
		}
	}
	return false
}

func (r *workspaceSkillRepo) Get(name string) (*trpcskill.Skill, error) {
	sk, err := r.inner.Get(name)
	if err == nil {
		return sk, nil
	}
	summaries := r.inner.Summaries()
	// If the platform repo owns this skill (e.g. a TrustGate-blocked platform
	// skill retained in Summaries()), preserve its rejection instead of
	// falling through to an untrusted workspace copy with the same slug.
	if innerOwnsSkill(summaries, name) {
		return nil, err
	}
	return r.getWorkspaceGuarded(name, summaries, err)
}

func (r *workspaceSkillRepo) workspacePathGuarded(name string, summaries []trpcskill.Summary, innerErr error) (string, error) {
	e, ok := reposkills.Lookup(r.entries(), name)
	if !ok || strings.TrimSpace(e.Dir) == "" {
		return "", fmt.Errorf("skill %q not found", name)
	}
	if innerOwnsSkill(summaries, e.Slug) {
		if innerErr != nil {
			return "", innerErr
		}
		return "", nil
	}
	return e.Dir, nil
}

func (r *workspaceSkillRepo) Path(name string) (string, error) {
	p, err := r.inner.Path(name)
	if err == nil && strings.TrimSpace(p) != "" {
		return p, nil
	}
	summaries := r.inner.Summaries()
	// If the platform repo owns this skill (either DB-only with no local path
	// or blocked by TrustGate), never fall through to an untrusted workspace
	// directory carrying the same slug.
	if innerOwnsSkill(summaries, name) {
		if err != nil {
			return "", err
		}
		return "", nil
	}
	if _, getErr := r.inner.Get(name); getErr == nil {
		return "", nil
	}
	return r.workspacePathGuarded(name, summaries, err)
}

func (r *workspaceSkillRepo) SummariesForContext(ctx context.Context) []trpcskill.Summary {
	return mergeWorkspaceSummaries(trpcskill.SummariesForContext(ctx, r.inner), r.entries())
}

func (r *workspaceSkillRepo) GetForContext(ctx context.Context, name string) (*trpcskill.Skill, error) {
	sk, err := trpcskill.GetForContext(ctx, r.inner, name)
	if err == nil {
		return sk, nil
	}
	summaries := trpcskill.SummariesForContext(ctx, r.inner)
	if innerOwnsSkill(summaries, name) {
		return nil, err
	}
	return r.getWorkspaceGuarded(name, summaries, err)
}

func (r *workspaceSkillRepo) PathForContext(ctx context.Context, name string) (string, error) {
	p, err := trpcskill.PathForContext(ctx, r.inner, name)
	if err == nil && strings.TrimSpace(p) != "" {
		return p, nil
	}
	summaries := trpcskill.SummariesForContext(ctx, r.inner)
	if innerOwnsSkill(summaries, name) {
		if err != nil {
			return "", err
		}
		return "", nil
	}
	if _, getErr := trpcskill.GetForContext(ctx, r.inner, name); getErr == nil {
		return "", nil
	}
	return r.workspacePathGuarded(name, summaries, err)
}

func (r *workspaceSkillRepo) getWorkspaceGuarded(name string, summaries []trpcskill.Summary, innerErr error) (*trpcskill.Skill, error) {
	e, ok := reposkills.Lookup(r.entries(), name)
	if !ok {
		return nil, fmt.Errorf("skill %q not found", name)
	}
	if innerOwnsSkill(summaries, e.Slug) {
		if innerErr != nil {
			return nil, innerErr
		}
		return nil, fmt.Errorf("skill %q not found", name)
	}
	body, ok := readWorkspaceSkillMD(e.Dir)
	if !ok {
		return nil, fmt.Errorf("skill %q not found", name)
	}
	m := manifest.Parse(body)
	sum := trpcskill.Summary{
		Name:        e.Slug,
		Description: e.Description,
	}
	if sum.Description == "" {
		sum.Description = strings.TrimSpace(m.Description)
	}
	return &trpcskill.Skill{Summary: sum, Body: strings.TrimSpace(m.Body)}, nil
}

func mergeWorkspaceSummaries(inner []trpcskill.Summary, entries []reposkills.Entry) []trpcskill.Summary {
	seen := make(map[string]bool, len(inner)+len(entries))
	seenNorm := make(map[string]bool, len(inner)+len(entries))
	out := make([]trpcskill.Summary, 0, len(inner)+len(entries))
	for _, s := range inner {
		key := strings.ToLower(strings.TrimSpace(s.Name))
		norm := biz.NormalizeSkillSlug(s.Name)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		if norm != "" {
			seenNorm[norm] = true
		}
		out = append(out, s)
	}
	for _, e := range entries {
		key := strings.ToLower(strings.TrimSpace(e.Slug))
		norm := biz.NormalizeSkillSlug(e.Slug)
		if key == "" || seen[key] || (norm != "" && seenNorm[norm]) {
			continue
		}
		seen[key] = true
		if norm != "" {
			seenNorm[norm] = true
		}
		desc := strings.TrimSpace(e.Description)
		if desc == "" {
			desc = strings.TrimSpace(e.Name)
		}
		if desc != "" {
			desc += " (workspace)"
		} else {
			desc = "(workspace)"
		}
		out = append(out, trpcskill.Summary{Name: e.Slug, Description: desc})
	}
	return out
}

func readWorkspaceSkillMD(dir string) (string, bool) {
	for _, name := range []string{"SKILL.md", "skill.md"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || len(data) == 0 {
			continue
		}
		return string(data), true
	}
	return "", false
}

var _ trpcskill.Repository = (*workspaceSkillRepo)(nil)
var _ trpcskill.ContextRepository = (*workspaceSkillRepo)(nil)

// emptySkillRepo is a zero-entry trpcskill.Repository used as the base when
// DB has 0 enabled/published skills but repo-local workspace skills exist.
type emptySkillRepo struct{}

func (emptySkillRepo) Summaries() []trpcskill.Summary { return nil }
func (emptySkillRepo) Get(name string) (*trpcskill.Skill, error) {
	return nil, fmt.Errorf("skill %q not found", name)
}
func (emptySkillRepo) Path(name string) (string, error) {
	return "", fmt.Errorf("skill %q not found", name)
}
