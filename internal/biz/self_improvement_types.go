package biz

import (
	"encoding/json"
	"time"
)

// ── Platform self-improvement enums (V3) ─────────────────────────────────────
//
// The unified evolution enums are extended for the platform target. The
// suggestions table stores these as plain TEXT (no CHECK constraint), so the
// extension is code-only.

const (
	// EvolutionTargetPlatform marks a suggestion produced by the platform
	// self-improvement (V3) pipeline.
	EvolutionTargetPlatform EvolutionTargetType = "platform"
)

const (
	EvolutionActionPatchCode   EvolutionActionType = "patch_code"
	EvolutionActionTuneConfig  EvolutionActionType = "tune_config"
	EvolutionActionPatchPrompt EvolutionActionType = "patch_prompt"
)

// Platform trigger sources (UnifiedEvolutionSuggestion.TriggerSource).
const (
	TriggerSourceErrorCluster   = "error_cluster"
	TriggerSourcePerfBottleneck = "perf_bottleneck"
	TriggerSourceEvalRegression = "eval_regression"
	TriggerSourceTestFailure    = "test_failure"
	// TriggerSourceFlowError fires from sanitized flow_log_events / heal_records clusters.
	TriggerSourceFlowError = "flow_error_cluster"
	// TriggerSourceManualTrace fires when an operator submits a trace/log directly for AI diagnosis.
	TriggerSourceManualTrace = "manual_trace"
)

// Root-cause triage categories (Phase 1: 4-way triage before patching).
const (
	SIRootCauseExternalTransient = "external_transient" // 上游模型 429/502、网络/外部依赖故障（禁改源码）
	SIRootCauseAgentOrSkill      = "agent_or_skill"     // 单个 Agent 提示词/技能/参数问题（转 Agent 进化）
	SIRootCausePlatformConfig    = "platform_config"    // 平台热配置/模板/规则调优（快轨热重载）
	SIRootCausePlatformCode      = "platform_code"      // 平台自身 Go/Vue 源码缺陷（慢轨 Worktree + 分支）
)

// Recommended next action produced by Analyst triage.
const (
	SIActionAlertOps        = "alert_ops"
	SIActionEvolveAgent     = "evolve_agent"
	SIActionHotReloadConfig = "hot_reload_config"
	SIActionPatchRepoCode   = "patch_repo_code"
	SIActionRecordOnly      = "record_only"
)

// Shared run.Metadata keys for evidence & modes.
const (
	SIMetaEvidenceBundle = "evidence_bundle"
	SIMetaDiagnoseOnly   = "diagnose_only"
)

// EvoMetaTriggerSignature is the metadata key holding the dedup signature hash
// of a platform suggestion. The pending-dedup unique index reads
// metadata.pattern_hash, so platform suggestions mirror the signature into
// EvoMetaPatternHash as well (per-signature dedup for free).
const EvoMetaTriggerSignature = "trigger_signature"

// ── Patch classification ─────────────────────────────────────────────────────

// SelfImprovementPatchKind classifies a patch for the apply channel.
type SelfImprovementPatchKind string

const (
	PatchKindCode   SelfImprovementPatchKind = "code"
	PatchKindConfig SelfImprovementPatchKind = "config"
	PatchKindPrompt SelfImprovementPatchKind = "prompt"
	PatchKindDocs   SelfImprovementPatchKind = "docs"
	PatchKindTest   SelfImprovementPatchKind = "test"
)

// SelfImprovementRiskLevel is the governance risk tier (design D6).
type SelfImprovementRiskLevel string

const (
	RiskLevelLow    SelfImprovementRiskLevel = "low"
	RiskLevelMedium SelfImprovementRiskLevel = "medium"
	RiskLevelHigh   SelfImprovementRiskLevel = "high"
)

// SelfImprovementVerdict is the outcome attribution of a closed run (D8).
type SelfImprovementVerdict string

const (
	VerdictEffective SelfImprovementVerdict = "effective"
	VerdictNeutral   SelfImprovementVerdict = "neutral"
	VerdictRegressed SelfImprovementVerdict = "regressed"
)

// ── JSON sub-structures ──────────────────────────────────────────────────────

// DiffStats summarizes a unified diff.
type DiffStats struct {
	Files     int `json:"files"`
	Additions int `json:"additions"`
	Deletions int `json:"deletions"`
}

// Diagnosis is the Analyst Agent structured output (D5 + Phase 1 Triage).
type Diagnosis struct {
	RootCause         string   `json:"root_cause"`
	AffectedFiles     []string `json:"affected_files"`
	ImpactScope       string   `json:"impact_scope"` // local / module / global
	FixStrategy       string   `json:"fix_strategy"`
	Confidence        float64  `json:"confidence"` // 0-1；<0.5 降级为仅记录
	RootCauseCategory string   `json:"root_cause_category,omitempty"`
	ProblemPoints     []string `json:"problem_points,omitempty"`
	SolutionSteps     []string `json:"solution_steps,omitempty"`
	RecommendedAction string   `json:"recommended_action,omitempty"`
}

// SIEvidenceStepExcerpt is one sanitized step inside a sample trace.
type SIEvidenceStepExcerpt struct {
	StepID     string `json:"step_id"`
	Phase      string `json:"phase,omitempty"`
	Severity   string `json:"severity,omitempty"`
	Message    string `json:"message,omitempty"`
	OccurredAt string `json:"occurred_at,omitempty"`
}

// SIEvidenceTraceSample is one redacted representative failure trace.
type SIEvidenceTraceSample struct {
	TraceID          string                  `json:"trace_id"`
	SessionID        string                  `json:"session_id,omitempty"`
	AgentKey         string                  `json:"agent_key,omitempty"`
	OccurredAt       string                  `json:"occurred_at,omitempty"`
	PrecedingSteps   []SIEvidenceStepExcerpt `json:"preceding_steps,omitempty"`
	ErrorMessage     string                  `json:"error_message"`
	SanitizedPayload string                  `json:"sanitized_payload,omitempty"`
	StackExcerpt     string                  `json:"stack_excerpt,omitempty"`
}

// SIEvidenceBundle is the sanitized, bounded (<=12KB) incident evidence snapshot
// attached to a suggestion/run for both AI Analyst triage and human inspection.
type SIEvidenceBundle struct {
	Fingerprint    string                  `json:"fingerprint"`
	Source         string                  `json:"source"`
	Window         string                  `json:"window,omitempty"`
	Occurrences    int                     `json:"occurrences"`
	Domain         string                  `json:"domain,omitempty"`
	StepID         string                  `json:"step_id,omitempty"`
	ErrorCode      string                  `json:"error_code,omitempty"`
	TopFrame       string                  `json:"top_frame,omitempty"`
	AffectedAgents []string                `json:"affected_agents,omitempty"`
	SampleTraces   []SIEvidenceTraceSample `json:"sample_traces,omitempty"`
	RecentCommits  []string                `json:"recent_commits,omitempty"`
}

// SandboxGateKind identifies one sandbox verification gate.
// (Prefixed to avoid collision with verification_gate.go's GateResult.)
type SandboxGateKind string

const (
	SandboxGateBuild  SandboxGateKind = "g1_build"
	SandboxGateTest   SandboxGateKind = "g2_test"
	SandboxGateLint   SandboxGateKind = "g3_lint"
	SandboxGateCritic SandboxGateKind = "g4_critic"
	// SandboxGateWebLint is the frontend lint gate (pnpm lint in web/).
	SandboxGateWebLint SandboxGateKind = "g3_web_lint"
	// SandboxGateEvalBase（G5 评估基线）当前未真实执行：pipeline 恒落一条
	// Skipped=true 记录（Passed=false，不计入 allPass）。
	SandboxGateEvalBase SandboxGateKind = "g5_eval"
)

// SandboxGateResult is the outcome of a single verification gate.
type SandboxGateResult struct {
	Gate       SandboxGateKind `json:"gate"`
	Passed     bool            `json:"passed"`
	Skipped    bool            `json:"skipped,omitempty"`
	Output     string          `json:"output"` // 截断 64KB
	DurationMS int64           `json:"duration_ms"`
}

// Failed reports an executed gate that did not pass. Skipped gates are not failures.
func (r SandboxGateResult) Failed() bool {
	return !r.Skipped && !r.Passed
}

// NewSkippedSandboxGate records a gate that was not executed.
func NewSkippedSandboxGate(gate SandboxGateKind, reason string) SandboxGateResult {
	return SandboxGateResult{Gate: gate, Passed: false, Skipped: true, Output: reason}
}

// CriticReport is the Critic Agent structured review (V2 契约复用).
type CriticReport struct {
	IsSafe     bool     `json:"is_safe"`
	RiskLevel  string   `json:"risk_level"` // low / medium / high
	Concerns   []string `json:"concerns"`
	Suggestion string   `json:"suggestion"`
}

// GovernanceDecision is the RiskClassifier output (D6).
type GovernanceDecision struct {
	RiskLevel SelfImprovementRiskLevel `json:"risk_level"`
	Channel   string                   `json:"channel"` // auto / notify / approval / reject
	RuleHits  []string                 `json:"rule_hits"`
}

// MetricsSnapshot is a 1h sliding-window metrics view for the observe window.
type MetricsSnapshot struct {
	ErrorRate  float64 `json:"error_rate"`
	P95MS      float64 `json:"p95_ms"`
	AlertCount int     `json:"alert_count"`
}

// ── SelfImprovementRun ───────────────────────────────────────────────────────

// SelfImprovementRun is one execution instance of the seven-stage loop, bound
// 1:1 to a UnifiedEvolutionSuggestion (target_type=platform).
type SelfImprovementRun struct {
	ID                 string
	SuggestionID       string
	Status             SelfImprovementRunStatus
	TriggerSource      string
	PatchKind          SelfImprovementPatchKind
	RiskLevel          SelfImprovementRiskLevel
	BaseRef            string
	Branch             string
	WorktreePath       string
	Diff               string
	DiffStats          DiffStats
	Diagnosis          *Diagnosis
	VerificationReport []SandboxGateResult
	CriticReport       *CriticReport
	Governance         *GovernanceDecision
	Attempts           int
	ApprovedBy         string
	AppliedCommit      string
	RollbackPointer    string
	ObserveUntil       *time.Time
	ClosedReason       string
	Metadata           json.RawMessage
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// PatchOutcome is the terminal attribution record of a run (D8).
type PatchOutcome struct {
	ID             string
	RunID          string
	SuggestionID   string
	Verdict        SelfImprovementVerdict
	MetricsBefore  *MetricsSnapshot
	MetricsAfter   *MetricsSnapshot
	RollbackReason string
	PatternHash    string
	CreatedAt      time.Time
}

// RunFilter filters the run list query.
type RunFilter struct {
	Status SelfImprovementRunStatus
	// Statuses 多状态 IN 过滤（worker 侧按职责域圈选，如 drive 只驱动 6 个
	// 中途态，避免每 tick 全表扫描含重 JSON 字段的终态行）。与 Status 叠加（AND）。
	Statuses      []SelfImprovementRunStatus
	RiskLevel     SelfImprovementRiskLevel
	TriggerSource string
	Limit         int
	Offset        int
}
