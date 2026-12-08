package biz

import (
	"fmt"
	"sort"
	"strings"
	"sync/atomic"
)

// --- 1. MemCo Dual-Layer Multi-Agent Coding Memory Lifecycle (Wave D) ---

const (
	// CodeMemoryLifecycleBranchLocal marks coding experience discovered on an
	// unmerged feature/worktree branch. Visible to the same branch/workspace,
	// isolated from main-branch recalls of other concurrent agents.
	CodeMemoryLifecycleBranchLocal = "branch_local"
	// CodeMemoryLifecycleRepoVerified marks coding experience promoted after
	// PR merge / CI pass / human review approval. Shared across the whole repo.
	CodeMemoryLifecycleRepoVerified = "repo_verified"
)

// FilterCodingHitsByLifecycle enforces MemCo branch-local isolation: when a
// recall targets a specific branch (or default main), branch_local hits from
// OTHER unmerged branches are excluded so concurrent agents do not cross-pollute.
func FilterCodingHitsByLifecycle(hits []CodingMemoryHit, currentBranch string) []CodingMemoryHit {
	if len(hits) == 0 {
		return hits
	}
	cur := strings.TrimSpace(currentBranch)
	out := make([]CodingMemoryHit, 0, len(hits))
	for _, h := range hits {
		env := ParseFactMetadataEnvelope(h.MetadataJSON)
		lc := strings.TrimSpace(env.Lifecycle)
		if lc == "" || lc == CodeMemoryLifecycleRepoVerified {
			out = append(out, h)
			continue
		}
		if lc == CodeMemoryLifecycleBranchLocal {
			hitBranch := ""
			if env.Code != nil {
				hitBranch = strings.TrimSpace(env.Code.Branch)
			}
			// Allow when targeting the exact same branch, or when caller did not specify a branch.
			if cur == "" || (hitBranch != "" && strings.EqualFold(hitBranch, cur)) {
				out = append(out, h)
			}
			continue
		}
		out = append(out, h)
	}
	return out
}

// PromoteBranchLocalMetadata upgrades a branch_local coding fact's metadata JSON
// to repo_verified with verified_exec trust upon merge or review approval.
func PromoteBranchLocalMetadata(metadataJSON, mergedCommitSHA string) string {
	env := ParseFactMetadataEnvelope(metadataJSON)
	patch := FactMetadataEnvelope{
		SchemaVersion: 1,
		Modality:      MemoryModalityCode,
		Domain:        MemoryDomainCode,
		TrustTier:     TrustTierVerifiedExec,
		Lifecycle:     CodeMemoryLifecycleRepoVerified,
	}
	if env.Code != nil {
		cp := *env.Code
		if sha := strings.TrimSpace(mergedCommitSHA); sha != "" {
			cp.CommitSHA = sha
		}
		cp.VerificationStatus = "passed"
		patch.Code = &cp
	}
	return MergeFactMetadataJSON(metadataJSON, patch)
}

// --- 2. SkillRL Experience-to-Skill Proposal Distillation (Wave D) ---

// CodingSkillProposal is a structured reusable Skill candidate distilled from
// recurring verified code_fix / code_pitfall memories within a repository
// (SkillRL / Devin Skills paradigm). Designed for downstream ingestion by
// skill_evolution_suggestions.
type CodingSkillProposal struct {
	Slug          string
	Repo          string
	Anchor        string
	Title         string
	Summary       string
	MarkdownBody  string
	SourceFactIDs []string
	EvidenceCount int
}

// DistillCodingSkillProposals groups recurring coding memories by
// (repo, primary file or symbol) and emits structured Markdown Skill proposals
// whenever a cluster reaches minCluster (>= 2 by default) distinct facts.
func DistillCodingSkillProposals(hits []CodingMemoryHit, minCluster int) []CodingSkillProposal {
	if len(hits) == 0 {
		return nil
	}
	if minCluster < 2 {
		minCluster = 2
	}
	type cluster struct {
		repo   string
		anchor string
		items  []CodingMemoryHit
	}
	clusters := map[string]*cluster{}
	for _, h := range hits {
		if h.FactKind != FactKindCodeFix && h.FactKind != FactKindCodePitfall && h.FactKind != FactKindCodeArchitecture {
			continue
		}
		env := ParseFactMetadataEnvelope(h.MetadataJSON)
		if env.Code == nil {
			continue
		}
		repo := NormalizeLogicalRepoID(env.Code.Repo)
		if repo == "" {
			repo = "workspace"
		}
		anchor := ""
		if len(env.Code.Symbols) > 0 {
			anchor = strings.TrimSpace(env.Code.Symbols[0])
		} else if len(env.Code.FilePaths) > 0 {
			anchor = strings.TrimSpace(env.Code.FilePaths[0])
		} else if sig := strings.TrimSpace(env.Code.ErrorSignature); sig != "" {
			anchor = truncateCodeRunes(sig, 48)
		}
		if anchor == "" {
			continue
		}
		key := strings.ToLower(repo + "::" + anchor)
		cl := clusters[key]
		if cl == nil {
			cl = &cluster{repo: repo, anchor: anchor}
			clusters[key] = cl
		}
		cl.items = append(cl.items, h)
	}

	var proposals []CodingSkillProposal
	for _, cl := range clusters {
		if len(cl.items) < minCluster {
			continue
		}
		factIDs := make([]string, 0, len(cl.items))
		var body strings.Builder
		fmt.Fprintf(&body, "# Skill: %s — %s\n\n", cl.repo, cl.anchor)
		body.WriteString("## When to Apply\n")
		fmt.Fprintf(&body, "Use when modifying or debugging `%s` in `%s`.\n\n", cl.anchor, cl.repo)
		body.WriteString("## Distilled Rules & Pitfalls\n")
		for _, it := range cl.items {
			if it.ID != "" {
				factIDs = appendUniqueStr(factIDs, it.ID)
			}
			tag := "Fix"
			if it.FactKind == FactKindCodePitfall {
				tag = "Pitfall"
			} else if it.FactKind == FactKindCodeArchitecture {
				tag = "Contract"
			}
			fmt.Fprintf(&body, "- **[%s]** %s\n", tag, strings.TrimSpace(it.Statement))
			env := ParseFactMetadataEnvelope(it.MetadataJSON)
			if env.Code != nil && env.Code.VerificationCmd != "" {
				fmt.Fprintf(&body, "  - Verify: `%s`\n", env.Code.VerificationCmd)
			}
		}
		slug := sanitizeSkillSlug(cl.repo + "-" + cl.anchor)
		proposals = append(proposals, CodingSkillProposal{
			Slug:          slug,
			Repo:          cl.repo,
			Anchor:        cl.anchor,
			Title:         fmt.Sprintf("%s: %s playbook", cl.repo, cl.anchor),
			Summary:       fmt.Sprintf("Distilled from %d recurring verified coding memories on %s", len(cl.items), cl.anchor),
			MarkdownBody:  body.String(),
			SourceFactIDs: factIDs,
			EvidenceCount: len(cl.items),
		})
	}
	sort.Slice(proposals, func(i, j int) bool {
		if proposals[i].EvidenceCount != proposals[j].EvidenceCount {
			return proposals[i].EvidenceCount > proposals[j].EvidenceCount
		}
		return proposals[i].Slug < proposals[j].Slug
	})
	return proposals
}

func sanitizeSkillSlug(raw string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
		if b.Len() >= 64 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

// --- 3. NeurIPS 2026 Persistent Memory Cost-Benefit Telemetry (Wave D) ---

// MemoryTelemetrySnapshot captures live token overhead vs citation utility
// counters so operators can detect "persistent memory overhead" regressions.
type MemoryTelemetrySnapshot struct {
	TotalTurns         int64
	SkippedTurns       int64
	CueTokensTotal     int64
	InjectedFactsTotal int64
	CitedFactsTotal    int64
	PoisonBlockedTotal int64
	Hop2TriggeredTotal int64
}

// CitedRate returns CitedFactsTotal / InjectedFactsTotal in [0, 1].
func (s MemoryTelemetrySnapshot) CitedRate() float64 {
	if s.InjectedFactsTotal <= 0 {
		return 0
	}
	r := float64(s.CitedFactsTotal) / float64(s.InjectedFactsTotal)
	if r > 1 {
		return 1
	}
	return r
}

// AvgCueTokensPerInjectedTurn returns average injected memory tokens on non-skipped turns.
func (s MemoryTelemetrySnapshot) AvgCueTokensPerInjectedTurn() float64 {
	active := s.TotalTurns - s.SkippedTurns
	if active <= 0 {
		return 0
	}
	return float64(s.CueTokensTotal) / float64(active)
}

// MemoryCostBenefitTracker is a lock-free atomic telemetry accumulator for the
// unified memory layer.
type MemoryCostBenefitTracker struct {
	totalTurns         atomic.Int64
	skippedTurns       atomic.Int64
	cueTokensTotal     atomic.Int64
	injectedFactsTotal atomic.Int64
	citedFactsTotal    atomic.Int64
	poisonBlockedTotal atomic.Int64
	hop2TriggeredTotal atomic.Int64
}

// GlobalMemoryTelemetry is the process-wide cost-benefit accumulator.
var GlobalMemoryTelemetry = &MemoryCostBenefitTracker{}

func (t *MemoryCostBenefitTracker) RecordTurn(skipped bool, cueTokens, injectedFacts int) {
	if t == nil {
		return
	}
	t.totalTurns.Add(1)
	if skipped {
		t.skippedTurns.Add(1)
		return
	}
	if cueTokens > 0 {
		t.cueTokensTotal.Add(int64(cueTokens))
	}
	if injectedFacts > 0 {
		t.injectedFactsTotal.Add(int64(injectedFacts))
	}
}

func (t *MemoryCostBenefitTracker) RecordCitedFacts(n int) {
	if t != nil && n > 0 {
		t.citedFactsTotal.Add(int64(n))
	}
}

func (t *MemoryCostBenefitTracker) RecordPoisonBlocked() {
	if t != nil {
		t.poisonBlockedTotal.Add(1)
	}
}

func (t *MemoryCostBenefitTracker) RecordHop2Triggered() {
	if t != nil {
		t.hop2TriggeredTotal.Add(1)
	}
}

func (t *MemoryCostBenefitTracker) Snapshot() MemoryTelemetrySnapshot {
	if t == nil {
		return MemoryTelemetrySnapshot{}
	}
	return MemoryTelemetrySnapshot{
		TotalTurns:         t.totalTurns.Load(),
		SkippedTurns:       t.skippedTurns.Load(),
		CueTokensTotal:     t.cueTokensTotal.Load(),
		InjectedFactsTotal: t.injectedFactsTotal.Load(),
		CitedFactsTotal:    t.citedFactsTotal.Load(),
		PoisonBlockedTotal: t.poisonBlockedTotal.Load(),
		Hop2TriggeredTotal: t.hop2TriggeredTotal.Load(),
	}
}
