package biz

import (
	"path"
	"strings"
	"sync"

	"github.com/bmatcuk/doublestar/v4"
)

// ── RiskClassifier (design D6, 73-self-iteration-v3) ────────────────────────
//
// Pure-code risk classification of a Patcher patch + Critic report into a
// GovernanceDecision (risk level + apply channel). No ctx, no IO — the same
// input always yields the same decision (table-driven rules R1-R5).

// Default rule thresholds (D6).
const (
	siRiskLowMaxLines    = 100 // R1: soft-kind single-file diff line cap
	siRiskMediumMaxLines = 300 // R2/R3: business-code single-file line cap
)

// siRiskCorePathGlobs are the default R3 core paths (D6): any hit escalates
// to high. Used when SIRiskRules.CorePathGlobs is empty.
var siRiskCorePathGlobs = []string{
	"internal/service/chat*",          // 聊天服务核心
	"internal/agent/**",               // Agent 运行时
	"internal/data/ent/schema/**",     // 数据模型
	"**/*.proto",                      // Proto 契约
	"internal/data/sql/migrations/**", // DDL 迁移（含新增）
}

// SIRiskRules is the admin-configurable view of the D6 risk-classification
// rule set (P5 console, UpdateRiskRules). Line-cap / glob zero fields mean
// "inherit the code default". DailyAutoQuota ≤0 means auto-apply is off
// (production default) — it does not inherit the D10 recommended cap of 5.
type SIRiskRules struct {
	LowMaxLines    int      // R1 soft-kind single-file diff line cap; ≤0 → 100
	MediumMaxLines int      // R2/R3 single-file line cap; ≤0 → 300
	CorePathGlobs  []string // R3 core path globs; empty → default D6 set
	DailyAutoQuota int32    // D10 daily auto-apply quota; ≤0 → auto-apply disabled
}

// DefaultSIRiskRules returns the code-default D6/D10 rule set.
func DefaultSIRiskRules() SIRiskRules {
	return SIRiskRules{
		LowMaxLines:    siRiskLowMaxLines,
		MediumMaxLines: siRiskMediumMaxLines,
		CorePathGlobs:  append([]string(nil), siRiskCorePathGlobs...),
		DailyAutoQuota: 0, // production / zero-value default: auto-apply off
	}
}

// NormalizeSIRiskRules fills zero/empty fields with the code defaults so
// consumers never branch on "unset".
func NormalizeSIRiskRules(r SIRiskRules) SIRiskRules {
	d := DefaultSIRiskRules()
	if r.LowMaxLines <= 0 {
		r.LowMaxLines = d.LowMaxLines
	}
	if r.MediumMaxLines <= 0 {
		r.MediumMaxLines = d.MediumMaxLines
	}
	if len(r.CorePathGlobs) == 0 {
		r.CorePathGlobs = d.CorePathGlobs
	}
	// DailyAutoQuota ≤0 stays 0 (auto-apply off). Do not inherit a positive
	// D10 cap — that would silently re-enable auto-apply after restart.
	return r
}

// LiveSIRiskRules is a thread-safe, hot-reloadable container for SIRiskRules.
// Pipeline (Classifier), GovernanceRouter (dailyMax), and ApplyUsecase
// (corePathGlobs) read from it dynamically so UpdateRiskRules takes effect
// immediately without restarting the server.
type LiveSIRiskRules struct {
	mu      sync.RWMutex
	rules   SIRiskRules
	updated bool
}

// NewLiveSIRiskRules initializes a LiveSIRiskRules container with the startup rules.
func NewLiveSIRiskRules(initial SIRiskRules) *LiveSIRiskRules {
	if len(initial.CorePathGlobs) > 0 {
		initial.CorePathGlobs = append([]string(nil), initial.CorePathGlobs...)
	}
	return &LiveSIRiskRules{rules: initial}
}

// Get returns a defensive copy of the current raw (un-normalized) risk rules.
func (l *LiveSIRiskRules) Get() SIRiskRules {
	r, _ := l.GetWithFlag()
	return r
}

// GetWithFlag returns the current rules and whether Set has been called since startup.
func (l *LiveSIRiskRules) GetWithFlag() (SIRiskRules, bool) {
	if l == nil {
		return SIRiskRules{}, false
	}
	l.mu.RLock()
	r := l.rules
	updated := l.updated
	if len(r.CorePathGlobs) > 0 {
		r.CorePathGlobs = append([]string(nil), r.CorePathGlobs...)
	}
	l.mu.RUnlock()
	return r, updated
}

// Set replaces the live rules atomically and marks them as explicitly updated.
func (l *LiveSIRiskRules) Set(rules SIRiskRules) {
	if l == nil {
		return
	}
	if len(rules.CorePathGlobs) > 0 {
		rules.CorePathGlobs = append([]string(nil), rules.CorePathGlobs...)
	}
	l.mu.Lock()
	l.rules = rules
	l.updated = true
	l.mu.Unlock()
}

// SIRiskClassifier classifies patches per the D6 rule matrix.
// Stability:evolving
type SIRiskClassifier struct {
	protectedRules []ProtectedFileRule
	rules          SIRiskRules
	liveRules      *LiveSIRiskRules
}

// NewSIRiskClassifier returns a classifier with the default D6 rule set.
func NewSIRiskClassifier() *SIRiskClassifier {
	return NewSIRiskClassifierWithRules(SIRiskRules{})
}

// NewSIRiskClassifierWithRules returns a classifier on the admin-configured
// rule set (P5); zero fields inherit the D6 defaults.
func NewSIRiskClassifierWithRules(rules SIRiskRules) *SIRiskClassifier {
	return &SIRiskClassifier{
		protectedRules: DefaultProtectedFileRules(),
		rules:          NormalizeSIRiskRules(rules),
	}
}

// NewSIRiskClassifierWithLiveRules returns a classifier that reads hot-reloaded
// rules from live on every Classify call.
func NewSIRiskClassifierWithLiveRules(live *LiveSIRiskRules) *SIRiskClassifier {
	if live == nil {
		return NewSIRiskClassifier()
	}
	return &SIRiskClassifier{
		protectedRules: DefaultProtectedFileRules(),
		rules:          NormalizeSIRiskRules(live.Get()),
		liveRules:      live,
	}
}

func (c *SIRiskClassifier) currentRules() SIRiskRules {
	if c.liveRules != nil {
		return NormalizeSIRiskRules(c.liveRules.Get())
	}
	return c.rules
}

// Classify evaluates R5 (protected → reject) → base tier (R3/R1/R2) → R4
// (critic force-upgrade) and maps the final tier to an apply channel.
// A nil critic skips R4 (Critic stage degraded — e.g. quota exhausted).
func (c *SIRiskClassifier) Classify(p PatcherOutput, critic *CriticReport) GovernanceDecision {
	if c == nil {
		c = NewSIRiskClassifier()
	}
	rules := c.currentRules()
	changes := ParseUnifiedDiffFiles(p.Diff)
	stats := ComputeDiffStats(p.Diff)
	lines := stats.Additions + stats.Deletions

	// R5: protected-file or unsafe-diff (binary/symlink) hit rejects before any tiering.
	if hits := CheckProtectedFiles(changes, c.protectedRules); len(hits) > 0 {
		return GovernanceDecision{
			RiskLevel: RiskLevelHigh,
			Channel:   "reject",
			RuleHits:  []string{"R5"},
		}
	}

	// Base tier: evaluate R3 BEFORE R1 so core paths, multi-file diffs, and
	// oversized diffs can NEVER be downgraded to Low regardless of PatchKind.
	var risk SelfImprovementRiskLevel
	var rule string
	switch {
	case len(changes) > 1 || lines > rules.MediumMaxLines || siRiskHitsCorePath(changes, rules.CorePathGlobs):
		risk, rule = RiskLevelHigh, "R3"
	case len(changes) == 1 && lines <= rules.LowMaxLines && siRiskSoftChange(p.Kind, changes):
		risk, rule = RiskLevelLow, "R1"
	default:
		// R2 为中位默认桶：未命中 R3/R1 的补丁按 medium 处理
		// （D6 未覆盖组合——如单文件 docs 100-300 行——的保守落点）。
		risk, rule = RiskLevelMedium, "R2"
	}
	hits := []string{rule}

	// R4: critic force-upgrade.
	if critic != nil && (!critic.IsSafe || critic.RiskLevel == string(RiskLevelHigh)) {
		if risk != RiskLevelHigh {
			risk = RiskLevelHigh
		}
		hits = append(hits, "R4")
	}

	return GovernanceDecision{
		RiskLevel: risk,
		Channel:   c.channelFor(risk),
		RuleHits:  hits,
	}
}

// channelFor maps a risk tier to its apply channel (D6):
// low→auto、medium→auto+notify、high→approval；未知等级落 approval（保守）。
func (c *SIRiskClassifier) channelFor(risk SelfImprovementRiskLevel) string {
	switch risk {
	case RiskLevelLow:
		return "auto"
	case RiskLevelMedium:
		return "notify"
	default:
		return "approval"
	}
}

// siRiskSoftChange reports whether the change qualifies for R1: every touched
// file lives under an i18n directory (without backend/shell code extensions),
// OR the declared soft kind (docs/prompt/config/test) is corroborated by EVERY
// touched file's actual extension/path (preventing code files like .go/.proto/
// .sql/.ts/.tsx/.js/.sh/.ps1 from bypassing R2/R3 via a spoofed PatchKind).
func siRiskSoftChange(kind SelfImprovementPatchKind, changes []PatchFileChange) bool {
	if len(changes) == 0 {
		return false
	}
	if siAllChangePathsMatch(changes, siIsSoftI18nPath) {
		return true
	}
	switch kind {
	case PatchKindDocs:
		return siAllChangePathsMatch(changes, siIsDocsFile)
	case PatchKindPrompt:
		return siAllChangePathsMatch(changes, siIsPromptFile)
	case PatchKindConfig:
		return siAllChangePathsMatch(changes, siIsConfigFile)
	case PatchKindTest:
		return siAllChangePathsMatch(changes, siIsTestFile)
	default:
		return false
	}
}

func siAllChangePathsMatch(changes []PatchFileChange, pred func(string) bool) bool {
	if len(changes) == 0 {
		return false
	}
	for _, ch := range changes {
		hasAny := false
		for _, p := range []string{ch.Path, ch.OldPath} {
			if p == "" {
				continue
			}
			hasAny = true
			if !pred(p) {
				return false
			}
		}
		if !hasAny {
			return false
		}
	}
	return true
}

func siIsDocsFile(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".md", ".markdown", ".txt", ".rst", ".adoc":
		return true
	default:
		return false
	}
}

func siIsPromptFile(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".md", ".markdown", ".txt", ".rst", ".prompt", ".tmpl", ".yaml", ".yml", ".json":
		return true
	default:
		return false
	}
}

func siIsConfigFile(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".yaml", ".yml", ".json", ".toml", ".ini", ".conf", ".cfg", ".md", ".txt", ".rst":
		return true
	default:
		return false
	}
}

func siIsTestFile(p string) bool {
	lower := strings.ToLower(p)
	if strings.HasSuffix(lower, "_test.go") ||
		strings.HasSuffix(lower, ".test.ts") || strings.HasSuffix(lower, ".spec.ts") ||
		strings.HasSuffix(lower, ".test.tsx") || strings.HasSuffix(lower, ".spec.tsx") ||
		strings.HasSuffix(lower, ".test.js") || strings.HasSuffix(lower, ".spec.js") {
		return true
	}
	if ok, err := doublestar.Match("**/__tests__/**", p); err == nil && ok {
		switch strings.ToLower(path.Ext(p)) {
		case ".proto", ".sql", ".sh", ".bash", ".zsh", ".ps1", ".bat", ".cmd":
			return false
		default:
			return true
		}
	}
	return false
}

func siIsSoftI18nPath(p string) bool {
	ok, err := doublestar.Match("**/i18n/**", p)
	if err != nil || !ok {
		return false
	}
	switch strings.ToLower(path.Ext(p)) {
	case ".go", ".proto", ".sql", ".sh", ".bash", ".zsh", ".ps1", ".bat", ".cmd", ".py":
		return false
	default:
		return true
	}
}

// siRiskHitsCorePath reports whether any touched file matches an R3 core glob.
// An empty globs set means "no core paths" (callers pass normalized rules).
func siRiskHitsCorePath(changes []PatchFileChange, globs []string) bool {
	for _, ch := range changes {
		for _, p := range []string{ch.Path, ch.OldPath} {
			if p == "" {
				continue
			}
			for _, glob := range globs {
				if ok, err := doublestar.Match(glob, p); err == nil && ok {
					return true
				}
			}
		}
	}
	return false
}

// SICoreAreas returns the set of R3 core-path area identifiers (the matched
// glob patterns) touched by a unified diff. Two runs whose area sets
// intersect must not observe concurrently (design §九: 同核心路径补丁串行,
// D10 观察窗指标隔离). globs follows the same convention as
// siRiskHitsCorePath; pass NormalizeSIRiskRules(...).CorePathGlobs.
func SICoreAreas(diff string, globs []string) map[string]bool {
	areas := map[string]bool{}
	for _, ch := range ParseUnifiedDiffFiles(diff) {
		for _, p := range []string{ch.Path, ch.OldPath} {
			if p == "" {
				continue
			}
			for _, glob := range globs {
				if ok, err := doublestar.Match(glob, p); err == nil && ok {
					areas[glob] = true
				}
			}
		}
	}
	return areas
}

// SICoreAreasIntersect reports whether two core-area sets share an area.
func SICoreAreasIntersect(a, b map[string]bool) bool {
	for area := range a {
		if b[area] {
			return true
		}
	}
	return false
}
