package biz

import "strings"

// AgentRuntimeSettings mirrors the agent_runtime_settings row.
// Fields are kept flat for Ent/DB compatibility; domain accessors are provided
// via the methods below (see agent_settings.go for domain sub-struct types).
//
// Domains:
//   - Identity  : AgentID, ChannelID, ChatID, Workspace, VariablesJSON, ModelInstructionsJSON
//   - Reasoning : ReasoningMode, ReasoningLevel
//   - Memory    : MemoryEnabled, MemoryMax*, HeartbeatEnabled, L0–L4 fields
//   - Tools     : ToolsEnabled, ToolsProfile, ToolsToolCallPrefix, ToolsAllow/Deny, ToolsRetry*, ToolsParallel*, ToolsStreaming*
//   - Skills    : SkillRuntimeJSON, IntentPassEnabled, SkillLoadMode, CodeExecutorType
//   - Plugins   : (reserved)
//   - Evolution : SelfEvolve, Subagents*, Evolution*, Guardrail*, Evo*
//   - Context   : ContextCompactionEnabled, SessionSummaryEnabled, OutputSchemaJSON, ModelSelector, PlannerKind
type AgentRuntimeSettings struct {
	AgentID string
	// Deprecated: use EvolutionSelfEvolve
	SelfEvolve                        bool
	SubagentsEnabled                  bool
	SubagentsMaxConcurrency           int
	SubagentsMaxGenerationDepth       int
	SubagentsMaxChildrenPerAgent      int
	SubagentsArchiveAfterMinutes      int
	SubagentsMaxRetries               int
	SubagentsModelOverride            string
	SubagentsStoredResultRunes        int
	SubagentsStoredSummaryRunes       int
	ToolsEnabled                      bool
	ToolsProfile                      string
	ToolsToolCallPrefix               string
	ToolsAllowJSON                    string
	ToolsDenyJSON                     string
	ToolsConcurrentAllowJSON          string
	MemoryEnabled                     bool
	MemoryMaxChunkLength              int
	MemoryMaxResults                  int
	MemoryMinScore                    float64
	HeartbeatEnabled                  bool
	HeartbeatIntervalMinutes          int
	EvolutionSelfEvolve               bool
	EvolutionSkillEvolve              bool
	EvolutionMetricsEnabled           bool
	EvolutionSuggestionsEnabled       bool
	GuardrailMaxChangePerPeriod       float64
	GuardrailMinDataPoints            int
	GuardrailRollbackOnDeclinePercent int
	L0RecentWindowTurns               int
	L0RecentWindowTokens              int
	L0SummaryThreshold                float64
	L0SummaryKeepTurns                int
	// L0CompressMinGapSec is the minimum seconds between automatic session compressions (0 → default 600).
	L0CompressMinGapSec int
	// L0CompressProvider / L0CompressModel select a cheaper catalog model for session summarization; empty → use agent/session chat model.
	L0CompressProvider string
	L0CompressModel    string
	// MemoryWorkerProvider / MemoryWorkerModel select the LLM for async memory extraction; empty → L0 compress, then chat model.
	MemoryWorkerProvider      string
	MemoryWorkerModel         string
	L0TruncateStrategy        string
	L0InjectL1                bool
	L0InjectL3                bool
	L0InjectL4                bool
	L0L3MaxChunks             int
	L0L4MaxPaths              int
	L0SnapshotMode            string
	L0SnapshotEnabled         bool
	L1Enabled                 bool
	L1BudgetTokens            int
	L1FieldMaxTokens          int
	L1HistoryKeepRevisions    int
	L1DefaultSchemaID         string
	L1HistoryEnabled          bool
	L1ArchiveOnIdleMinutes    int
	L2EpisodeEnabled          bool
	L2EpisodeMinImportance    float64
	L2IndexEnabled            bool
	L2IndexEmbeddingModel     string
	L2RecallEnabled           bool
	L2RecallMax               int
	L2RetentionDays           int
	L2ArchiveAfterDays        int
	L3Enabled                 bool
	L3RecallTopK              int
	L3RecallMinScore          float64
	L3RecallScopesJSON        string
	L3EmbeddingModel          string
	L3DecayIntervalHours      int
	L3ArchiveThreshold        float64
	L3MaxPerRecallChars       int
	L3RecallBudgetTokens      int
	L2RecallBudgetTokens      int
	L3InjectProvenance        bool
	// L3InjectProvenanceSet marks that the caller explicitly provided
	// l3_inject_provenance on the wire (proto optional bool), distinguishing an
	// explicit false from an omitted field that should inherit the persisted value.
	L3InjectProvenanceSet     bool `json:"-"`
	L4Enabled                 bool
	L4GraphInjectNeighbors    bool
	L4GraphMaxNeighbors       int
	L4GraphMaxHops            int
	L4IdentityInject          bool
	L4StrategyInject          bool
	L4DecayIntervalHours      int
	L4DecayOverridesJSON      string
	EvoEnabled                bool
	EvoAutoApply              bool
	EvoMinEpisodes            int
	EvoMinNegativeFeedback    int
	EvoThrottleHours          int
	EvoProposalTTLDays        int
	EvoPersonaMaxChars        int
	EvoSystemPromptMaxAppends int
	// SkillRuntimeJSON is agent_runtime_settings.skill_runtime_json (whitelist/deny/tags + routing caps).
	SkillRuntimeJSON string
	// IntentPassEnabled runs the optional pre-turn intent classification pass (see intent package); default true for new agents (P1-1).
	IntentPassEnabled bool
	// IntentSkipEnabled allows the simple-turn skip fast path in shouldSkipIntentPass
	// (包B, session-eval-20260825 B1). Default true (现状); management-layer agents
	// (3 GM + dept leads + spirit) are configured false via SQL — task messages
	// misjudged as "simple" skipped the intent pass and broke org routing
	// (P-INTENT-SKIP; 宁重勿轻, R4 RouteLLM asymmetric cost).
	IntentSkipEnabled bool
	ChannelID         string
	ChatID            string
	Workspace         string
	ReasoningMode     string
	ReasoningLevel    string
	VariablesJSON     string
	// ModelInstructionsJSON holds per-model instruction overrides: {"gpt-4o": "...", "claude-3": "..."}.
	ModelInstructionsJSON string
	// ContextCompactionEnabled enables automatic context compaction when tokens approach the limit.
	ContextCompactionEnabled bool
	// MemoryCompactEnabled enables MemoryCompact (reuse extracted memory facts) as the second compression tier.
	MemoryCompactEnabled       bool
	ToolResultGateEnabled      bool
	CompressLLMCacheEnabled    bool
	CompressLLMCacheMaxEntries int
	CompressLLMCacheTTLSec     int
	// L0CompressMaxTriggerTokens is the absolute token ceiling at which
	// context compaction fires regardless of window-ratio thresholds (P3).
	// 0 = fall back to global default (currently 32768).
	L0CompressMaxTriggerTokens int
	// CompressionBufferRatio is the fraction of contextWindow reserved as compression buffer (default 0.15, range 0.10–0.25).
	CompressionBufferRatio float64
	// CompressionBufferAdaptive enables adaptive buffer ratio adjustment based on token increment patterns (default true).
	CompressionBufferAdaptive bool
	// SoftTriggerRatio is the fraction of effective_budget at which async compression triggers (default 0.70).
	SoftTriggerRatio float64
	// HardTriggerRatio is the fraction of effective_budget at which sync compression triggers (default 0.90).
	HardTriggerRatio float64
	// AssemblyBudgetSoftTokens / AssemblyBudgetHardTokens are the per-model-call
	// assembly budget in estimated tokens (包A, session-eval-20260825 A1/A4):
	// an ABSOLUTE ceiling on the fully-injected request, complementary to the
	// window-ratio compression gate. hard<0 = force off; hard=0 = profile
	// default (Spirit/chat 40K/60K, named specialists 64K/96K); hard>0 = explicit.
	// Over soft: a once-per-turn capacity-warning cue asks the LLM to actively
	// preserve state (R2, MemGPT paradigm). Over hard: lowest-protection tail
	// cues are dropped first, then oldest history evicted; the static head is
	// never touched (骨架永保). Gate-side CJK rune floor (FIT-BUDGET-1).
	AssemblyBudgetSoftTokens int
	AssemblyBudgetHardTokens int
	// SessionSummaryEnabled enables session summary injection so new sessions can inherit old context.
	SessionSummaryEnabled bool
	// SkillLoadMode controls skill loading strategy: "progressive" (default,
	// Aranea composite: framework turn + routed-slug cue + directory hints,
	// bodies loaded on demand via skill_load) | "turn" | "once" | "session"
	// (framework modes) | "auto" (legacy alias for framework default).
	SkillLoadMode string
	// CodeExecutorType selects the Skill code execution backend: local | docker | e2b | container | sandbox | auto (empty = auto).
	CodeExecutorType string
	// OutputSchemaJSON is a JSON Schema that forces the LLM to produce structured output.
	OutputSchemaJSON string
	// ModelSelector controls dynamic model selection: "default" | "auto".
	ModelSelector string
	// ToolsRetryEnabled enables automatic retry for transient tool call failures.
	// Default true: SelectiveRetryOn retries ConcurrentSafe reads on EOF/network
	// timeout, wrapped search errors, and result-level HTTP 429/5xx (web_fetch);
	// hostexec and file writes never retry. Existing DB rows are not migrated.
	ToolsRetryEnabled bool
	// ToolsRetryMaxAttempts is the total number of attempts including the first try.
	ToolsRetryMaxAttempts int
	// ToolsRetryInitialIntervalMs is the delay in ms before the second attempt.
	ToolsRetryInitialIntervalMs int
	// ToolsRetryBackoffFactor controls how the delay grows after each failed attempt.
	ToolsRetryBackoffFactor float64
	// ToolsRetryMaxIntervalMs caps the computed retry delay.
	ToolsRetryMaxIntervalMs int
	// ToolsRetryJitter enables additive random jitter on the computed delay.
	ToolsRetryJitter bool
	// ToolsParallelEnabled enables parallel tool execution when the model issues multiple tool calls.
	ToolsParallelEnabled bool
	// ToolsStreamingEnabled enables StreamableTool support for tools that implement StreamableCall.
	ToolsStreamingEnabled            bool
	ToolsCircuitBreakerEnabled       bool
	ToolsCircuitBreakerOverridesJSON string
	ToolsDeferredJSON                string
	ToolsCommandSafetyEnabled        bool
	// ToolsExecutionTimeoutSec is the per-tool execution timeout in seconds (0 = use default).
	// This covers BeforeTool callbacks, actual execution, and AfterTool callbacks.
	// A safety-net default is applied in the agent layer when this is zero.
	ToolsExecutionTimeoutSec int
	// 79-runtime-governance 二轮 Q1（S02「合法失控」根修）：行为模式闸阈值。
	// 0 = 跟随 agent 层内置常量默认（装载配额 8 / 软闸 240s / 硬闸 600s），>0 覆盖。
	// 经 PolicyResolver 每调用读取（resolverManagedPolicyFields），变更零重建生效。
	// LoopGuardToolLoadMax limits successful tool_load activations per node (repeat loads
	// of an already-active tool are blocked independently of this quota).
	LoopGuardToolLoadMax int
	// LoopGuardWallSoftSec injects a degradation cue once a node runs longer than this.
	LoopGuardWallSoftSec int
	// LoopGuardWallHardSec force-terminates the node (StopError) beyond this elapsed time.
	LoopGuardWallHardSec int
	// MaxLLMCalls limits the number of LLM calls per turn (0 = unlimited).
	// Maps to framework llmagent.WithMaxLLMCalls.
	MaxLLMCalls int
	// MaxToolIterations limits the number of tool-call iterations per turn (0 = unlimited).
	// Maps to framework llmagent.WithMaxToolIterations.
	MaxToolIterations int
	// EnableTokenTailoring enables automatic token tailoring for the model's context window.
	EnableTokenTailoring bool
	// TokenTailoringStrategy selects the tailoring strategy: "middle_out" (default), "head_out", "tail_out".
	// Maps to framework trpcmodel.TailoringStrategy implementations.
	TokenTailoringStrategy string
	// TokenTailoringSafetyMargin is the safety margin ratio for token counting inaccuracies (0.0–1.0).
	// Maps to framework trpcmodel.TokenTailoringConfig.SafetyMarginRatio.
	TokenTailoringSafetyMargin float64
	// PlannerKind selects the planning strategy: "" | "builtin" | "react" | "a2ui".
	// Empty string inherits the legacy dialog-mode based selection (builtin when dialogMode="plan").
	PlannerKind string
	// PlannerConfigJSON holds planner-specific options; shape depends on PlannerKind.
	PlannerConfigJSON string
	// Ralph Loop: enabled when any of MaxIterations / CompletionPromise / VerifyCommand is set;
	// persistence requires CompletionPromise and/or VerifyCommand (see ValidateRalphLoopSettings).
	RalphLoopMaxIterations        int
	RalphLoopCompletionPromise    string
	RalphLoopVerifyCommand        string
	RalphLoopVerifyTimeoutSeconds int
	RalphLoopPromiseTagOpen       string
	RalphLoopPromiseTagClose      string
	RalphLoopVerifyWorkDir        string
	// ForgetPolicyJSON stores the memory butler's forget policy configuration.
	ForgetConfigJSON string `json:"forget_policy_json,omitempty"`
	// ToolWeightJSON stores tool weight analysis results for prompt priority hints.
	ToolWeightJSON string `json:"tool_weight_json,omitempty"`
	// DreamSnapshotJSON stores dream_cycle execution snapshots for rollback.
	DreamSnapshotJSON string `json:"dream_snapshot_json,omitempty"`
	// VerificationTruncateChars is the max character count for truncating team output in verification gate prompts (default 2000).
	VerificationTruncateChars int
	// ClarificationEnabled enables the clarification gate: when the intent pass
	// detects blocking ambiguities, the turn pauses and asks the user for
	// clarification before proceeding. Default true for new agents.
	ClarificationEnabled bool
	// ReplyReminderEnabled enables the "已完成+下一步" reply reminder injected
	// after each tool call (Problem 6 方案B). Default true; set false for
	// evaluation/single-tool agents to skip the extra LLM summary call.
	ReplyReminderEnabled bool
	CreatedAt            string
	UpdatedAt            string
}

// --- Domain view accessors (Q-22: sub-struct API, flat fields as source of truth) ---

// GetIdentity returns the Identity domain view.
func (s *AgentRuntimeSettings) GetIdentity() IdentityCfg {
	return IdentityCfg{
		AgentID:               s.AgentID,
		ChannelID:             s.ChannelID,
		ChatID:                s.ChatID,
		Workspace:             s.Workspace,
		VariablesJSON:         s.VariablesJSON,
		ModelInstructionsJSON: s.ModelInstructionsJSON,
	}
}

// GetReasoning returns the Reasoning domain view.
func (s *AgentRuntimeSettings) GetReasoning() ReasoningCfg {
	return ReasoningCfg{Mode: s.ReasoningMode, Level: s.ReasoningLevel}
}

// GetMemory returns the Memory domain view (L0–L4).
func (s *AgentRuntimeSettings) GetMemory() MemoryCfg {
	return MemoryCfg{
		Enabled:                  s.MemoryEnabled,
		MaxChunkLength:           s.MemoryMaxChunkLength,
		MaxResults:               s.MemoryMaxResults,
		MinScore:                 s.MemoryMinScore,
		HeartbeatEnabled:         s.HeartbeatEnabled,
		HeartbeatIntervalMinutes: s.HeartbeatIntervalMinutes,
		L0RecentWindowTurns:      s.L0RecentWindowTurns,
		L0RecentWindowTokens:     s.L0RecentWindowTokens,
		L0SummaryThreshold:       s.L0SummaryThreshold,
		L0SummaryKeepTurns:       s.L0SummaryKeepTurns,
		L0CompressMinGapSec:      s.L0CompressMinGapSec,
		L0CompressProvider:       s.L0CompressProvider,
		L0CompressModel:          s.L0CompressModel,
		MemoryWorkerProvider:     s.MemoryWorkerProvider,
		MemoryWorkerModel:        s.MemoryWorkerModel,
		L0TruncateStrategy:       s.L0TruncateStrategy,
		L0InjectL1:               s.L0InjectL1,
		L0InjectL3:               s.L0InjectL3,
		L0InjectL4:               s.L0InjectL4,
		L0L3MaxChunks:            s.L0L3MaxChunks,
		L0L4MaxPaths:             s.L0L4MaxPaths,
		L0SnapshotMode:           s.L0SnapshotMode,
		L0SnapshotEnabled:        s.L0SnapshotEnabled,
		L1Enabled:                s.L1Enabled,
		L1BudgetTokens:           s.L1BudgetTokens,
		L1FieldMaxTokens:         s.L1FieldMaxTokens,
		L1HistoryKeepRevisions:   s.L1HistoryKeepRevisions,
		L1HistoryEnabled:         s.L1HistoryEnabled,
		L1DefaultSchemaID:        s.L1DefaultSchemaID,
		L1ArchiveOnIdleMinutes:   s.L1ArchiveOnIdleMinutes,
		L2EpisodeEnabled:         s.L2EpisodeEnabled,
		L2EpisodeMinImportance:   s.L2EpisodeMinImportance,
		L2IndexEnabled:           s.L2IndexEnabled,
		L2IndexEmbeddingModel:    s.L2IndexEmbeddingModel,
		L2RecallEnabled:          s.L2RecallEnabled,
		L2RecallMax:              s.L2RecallMax,
		L2RetentionDays:          s.L2RetentionDays,
		L2ArchiveAfterDays:       s.L2ArchiveAfterDays,
		L3Enabled:                s.L3Enabled,
		L3RecallTopK:             s.L3RecallTopK,
		L3RecallMinScore:         s.L3RecallMinScore,
		L3RecallScopesJSON:       s.L3RecallScopesJSON,
		L3EmbeddingModel:         s.L3EmbeddingModel,
		L3DecayIntervalHours:     s.L3DecayIntervalHours,
		L3ArchiveThreshold:       s.L3ArchiveThreshold,
		L3MaxPerRecallChars:      s.L3MaxPerRecallChars,
		L3RecallBudgetTokens:     s.L3RecallBudgetTokens,
		L2RecallBudgetTokens:     s.L2RecallBudgetTokens,
		L3InjectProvenance:       s.L3InjectProvenance,
		L4Enabled:                s.L4Enabled,
		L4GraphInjectNeighbors:   s.L4GraphInjectNeighbors,
		L4GraphMaxNeighbors:      s.L4GraphMaxNeighbors,
		L4GraphMaxHops:           s.L4GraphMaxHops,
		L4IdentityInject:         s.L4IdentityInject,
		L4StrategyInject:         s.L4StrategyInject,
		L4DecayIntervalHours:     s.L4DecayIntervalHours,
		L4DecayOverridesJSON:     s.L4DecayOverridesJSON,
		ForgetConfigJSON:         s.ForgetConfigJSON,
	}
}

// GetTools returns the Tools domain view.
func (s *AgentRuntimeSettings) GetTools() ToolsCfg {
	return ToolsCfg{
		Enabled:                     s.ToolsEnabled,
		Profile:                     s.ToolsProfile,
		ToolCallPrefix:              s.ToolsToolCallPrefix,
		AllowJSON:                   s.ToolsAllowJSON,
		DenyJSON:                    s.ToolsDenyJSON,
		ConcurrentAllowJSON:         s.ToolsConcurrentAllowJSON,
		RetryEnabled:                s.ToolsRetryEnabled,
		RetryMaxAttempts:            s.ToolsRetryMaxAttempts,
		RetryInitialIntervalMs:      s.ToolsRetryInitialIntervalMs,
		RetryBackoffFactor:          s.ToolsRetryBackoffFactor,
		RetryMaxIntervalMs:          s.ToolsRetryMaxIntervalMs,
		RetryJitter:                 s.ToolsRetryJitter,
		ParallelEnabled:             s.ToolsParallelEnabled,
		StreamingEnabled:            s.ToolsStreamingEnabled,
		CircuitBreakerEnabled:       s.ToolsCircuitBreakerEnabled,
		CircuitBreakerOverridesJSON: s.ToolsCircuitBreakerOverridesJSON,
		DeferredJSON:                s.ToolsDeferredJSON,
		CommandSafetyEnabled:        s.ToolsCommandSafetyEnabled,
		ExecutionTimeoutSec:         s.ToolsExecutionTimeoutSec,
		ToolWeightJSON:              s.ToolWeightJSON,
		MaxLLMCalls:                 s.MaxLLMCalls,
		MaxToolIterations:           s.MaxToolIterations,
		EnableTokenTailoring:        s.EnableTokenTailoring,
		TokenTailoringStrategy:      s.TokenTailoringStrategy,
		TokenTailoringSafetyMargin:  s.TokenTailoringSafetyMargin,
	}
}

// GetSkills returns the Skills domain view.
func (s *AgentRuntimeSettings) GetSkills() SkillsCfg {
	return SkillsCfg{
		RuntimeJSON:       s.SkillRuntimeJSON,
		LoadMode:          s.SkillLoadMode,
		IntentPassEnabled: s.IntentPassEnabled,
		IntentSkipEnabled: s.IntentSkipEnabled,
	}
}

func (s *AgentRuntimeSettings) GetSkillRuntimeJSON() string {
	return s.SkillRuntimeJSON
}

// GetCodeExecutor returns the code executor domain view.
func (s *AgentRuntimeSettings) GetCodeExecutor() CodeExecutorCfg {
	if s == nil {
		return CodeExecutorCfg{Type: "local"}
	}
	t := strings.TrimSpace(s.CodeExecutorType)
	if t == "" {
		t = "local"
	}
	return CodeExecutorCfg{Type: t}
}

// GetEvolution returns the Evolution domain view.
func (s *AgentRuntimeSettings) GetEvolution() EvolutionCfg {
	return EvolutionCfg{
		SelfEvolve:                        s.EvolutionSelfEvolve,
		SubagentsEnabled:                  s.SubagentsEnabled,
		SubagentsMaxConcurrency:           s.SubagentsMaxConcurrency,
		SubagentsMaxGenerationDepth:       s.SubagentsMaxGenerationDepth,
		SubagentsMaxChildrenPerAgent:      s.SubagentsMaxChildrenPerAgent,
		SubagentsArchiveAfterMinutes:      s.SubagentsArchiveAfterMinutes,
		SubagentsMaxRetries:               s.SubagentsMaxRetries,
		SubagentsModelOverride:            s.SubagentsModelOverride,
		SubagentsStoredResultRunes:        s.SubagentsStoredResultRunes,
		SubagentsStoredSummaryRunes:       s.SubagentsStoredSummaryRunes,
		SkillEvolve:                       s.EvolutionSkillEvolve,
		MetricsEnabled:                    s.EvolutionMetricsEnabled,
		SuggestionsEnabled:                s.EvolutionSuggestionsEnabled,
		GuardrailMaxChangePerPeriod:       s.GuardrailMaxChangePerPeriod,
		GuardrailMinDataPoints:            s.GuardrailMinDataPoints,
		GuardrailRollbackOnDeclinePercent: s.GuardrailRollbackOnDeclinePercent,
		EvoEnabled:                        s.EvoEnabled,
		EvoAutoApply:                      s.EvoAutoApply,
		EvoMinEpisodes:                    s.EvoMinEpisodes,
		EvoMinNegativeFeedback:            s.EvoMinNegativeFeedback,
		EvoThrottleHours:                  s.EvoThrottleHours,
		EvoProposalTTLDays:                s.EvoProposalTTLDays,
		EvoPersonaMaxChars:                s.EvoPersonaMaxChars,
		EvoSystemPromptMaxAppends:         s.EvoSystemPromptMaxAppends,
		DreamSnapshotJSON:                 s.DreamSnapshotJSON,
	}
}

// GetContext returns the Context domain view.
func (s *AgentRuntimeSettings) GetContext() ContextCfg {
	return ContextCfg{
		CompactionEnabled:          s.ContextCompactionEnabled,
		MemoryCompactEnabled:       s.MemoryCompactEnabled,
		ToolResultGateEnabled:      s.ToolResultGateEnabled,
		CompressLLMCacheEnabled:    s.CompressLLMCacheEnabled,
		CompressLLMCacheMaxEntries: s.CompressLLMCacheMaxEntries,
		CompressLLMCacheTTLSec:     s.CompressLLMCacheTTLSec,
		CompressionBufferRatio:     s.CompressionBufferRatio,
		CompressionBufferAdaptive:  s.CompressionBufferAdaptive,
		SoftTriggerRatio:           s.SoftTriggerRatio,
		HardTriggerRatio:           s.HardTriggerRatio,
		AssemblyBudgetSoftTokens:   s.AssemblyBudgetSoftTokens,
		AssemblyBudgetHardTokens:   s.AssemblyBudgetHardTokens,
		SessionSummaryEnabled:      s.SessionSummaryEnabled,
		OutputSchemaJSON:           s.OutputSchemaJSON,
		ModelSelector:              s.ModelSelector,
		PlannerKind:                s.PlannerKind,
		PlannerConfigJSON:          s.PlannerConfigJSON,
		VerificationTruncateChars:  s.VerificationTruncateChars,
		ClarificationEnabled:       s.ClarificationEnabled,
	}
}

// GetRalphLoop returns the RalphLoop domain view.
func (s *AgentRuntimeSettings) GetRalphLoop() RalphLoopCfg {
	return RalphLoopCfg{
		MaxIterations:        s.RalphLoopMaxIterations,
		CompletionPromise:    s.RalphLoopCompletionPromise,
		VerifyCommand:        s.RalphLoopVerifyCommand,
		VerifyTimeoutSeconds: s.RalphLoopVerifyTimeoutSeconds,
		PromiseTagOpen:       s.RalphLoopPromiseTagOpen,
		PromiseTagClose:      s.RalphLoopPromiseTagClose,
		VerifyWorkDir:        s.RalphLoopVerifyWorkDir,
	}
}
