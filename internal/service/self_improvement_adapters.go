package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"aranea-agents/internal/biz"
	bizmonitor "aranea-agents/internal/biz/monitor"
	"aranea-agents/internal/biz/monitor/heal"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"
)

// ── Self-improvement port adapters (73-self-iteration-v3, P3 偏差回收 / W6) ──
//
// Service-layer adapters bridging the biz self-improvement ports to platform
// infrastructure:
//
//	SINotifier            → SIMonitorNotifier        （Monitor Events，Events 页可见）
//	SIApprovalSink        → SIMonitorApprovalSink    （Monitor Events 审批请求，幂等）
//	SIActivitySink        → SIMonitorActivitySink    （Meta Team 阶段树 → Monitor Events）
//	SINegativePatternSink → SIKBNegativePatternSink  （FailurePattern KB，D8 负面样本）
//	SITriggerFeedbackSink → SIOrchestratorFeedbackSink（统一编排器冷却乘数，D8 降频）
//
// 聊天审批 activity / 前端审批决议属 P5（Proto + 控制台）；P4 经 Monitor
// Events 暴露待审批项，操作员用 Operator usecase 内部路径决议。

const (
	// siEventKeyNotify / siEventKeyApproval / siEventKeyStage are the monitor
	// event keys emitted by the adapters (Events 页 event_type 过滤用）。
	siEventKeyNotify   = "self_improvement.notify"
	siEventKeyApproval = "self_improvement.approval_request"
	siEventKeyStage    = "self_improvement.stage"
	// siApprovalScanLimit bounds the idempotency scan of recent approval
	// requests (awaiting_governance runs are few; 100 足够覆盖）。
	siApprovalScanLimit = 100
)

// siRunEventMetadata packs the common run identity into event metadata.
func siRunEventMetadata(run *biz.SelfImprovementRun) map[string]any {
	m := map[string]any{}
	if run == nil {
		return m
	}
	m["run_id"] = run.ID
	m["suggestion_id"] = run.SuggestionID
	m["trigger_source"] = run.TriggerSource
	m["risk_level"] = string(run.RiskLevel)
	m["patch_kind"] = string(run.PatchKind)
	m["diff_additions"] = run.DiffStats.Additions
	m["diff_deletions"] = run.DiffStats.Deletions
	return m
}

func siMarshalMetadata(m map[string]any) string {
	data, err := json.Marshal(m)
	if err != nil {
		return "{}"
	}
	return string(data)
}

// SIMonitorNotifier delivers operator-facing self-improvement notifications
// as monitor events (biz.SINotifier).
type SIMonitorNotifier struct {
	events biz.MonitorEventRepo
	lg     loggateway.Logger
}

// NewSIMonitorNotifier wires the notifier adapter.
func NewSIMonitorNotifier(events biz.MonitorEventRepo, lg loggateway.Logger) *SIMonitorNotifier {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &SIMonitorNotifier{events: events, lg: lg.With(loggateway.Domain("si_notifier"))}
}

// NotifySelfImprovement implements biz.SINotifier.
func (n *SIMonitorNotifier) NotifySelfImprovement(ctx context.Context, run *biz.SelfImprovementRun, message string) error {
	if n == nil || n.events == nil {
		return apierror.Internal("SELF_IMPROVEMENT", "monitor notifier not initialized")
	}
	return n.events.InsertMonitorEvent(ctx, bizmonitor.EventWrite{
		EventKey:     siEventKeyNotify,
		Name:         "自改进通知",
		Description:  message,
		Status:       "warn",
		MetadataJSON: siMarshalMetadata(siRunEventMetadata(run)),
	})
}

// SIMonitorApprovalSink files manual-approval requests as monitor events
// (biz.SIApprovalSink). Submission is idempotent per run: a recent approval
// request carrying the same run_id suppresses re-insertion (drive 重启后
// re-route 不产生重复请求）。
type SIMonitorApprovalSink struct {
	events biz.MonitorEventRepo
	lg     loggateway.Logger
}

// NewSIMonitorApprovalSink wires the approval sink adapter.
func NewSIMonitorApprovalSink(events biz.MonitorEventRepo, lg loggateway.Logger) *SIMonitorApprovalSink {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &SIMonitorApprovalSink{events: events, lg: lg.With(loggateway.Domain("si_approval"))}
}

// SubmitApproval implements biz.SIApprovalSink. The returned approval ID is
// deterministic ("si-approval:<runID>"); the router currently discards it.
func (s *SIMonitorApprovalSink) SubmitApproval(ctx context.Context, run *biz.SelfImprovementRun) (string, error) {
	if s == nil || s.events == nil {
		return "", apierror.Internal("SELF_IMPROVEMENT", "approval sink not initialized")
	}
	if run == nil {
		return "", apierror.BadRequest("SELF_IMPROVEMENT", "run is required")
	}
	approvalID := "si-approval:" + run.ID
	dup, err := s.hasPendingRequest(ctx, run.ID)
	if err != nil {
		// 幂等扫描失败不阻断提交（宁可重复事件，不可丢审批）。
		s.lg.Warn("si approval idempotency scan degraded",
			loggateway.StepID("si_approval.scan"),
			loggateway.Str("run_id", run.ID), loggateway.Err(err))
	} else if dup {
		return approvalID, nil
	}
	meta := siRunEventMetadata(run)
	meta["approval_id"] = approvalID
	if run.Governance != nil {
		meta["rule_hits"] = run.Governance.RuleHits
	}
	desc := fmt.Sprintf("自改进补丁待审批（%s 风险）: run=%s kind=%s +%d/-%d",
		run.RiskLevel, run.ID, run.PatchKind, run.DiffStats.Additions, run.DiffStats.Deletions)
	if err := s.events.InsertMonitorEvent(ctx, bizmonitor.EventWrite{
		EventKey:     siEventKeyApproval,
		Name:         "自改进审批请求",
		Description:  desc,
		Status:       "warn",
		MetadataJSON: siMarshalMetadata(meta),
	}); err != nil {
		return "", err
	}
	return approvalID, nil
}

// hasPendingRequest reports whether a recent approval request already carries
// this run ID (restart idempotency, see biz drive `routed` 注释）。
func (s *SIMonitorApprovalSink) hasPendingRequest(ctx context.Context, runID string) (bool, error) {
	res, err := s.events.ListMonitorEvents(ctx, bizmonitor.EventsQuery{
		Limit:     siApprovalScanLimit,
		EventType: siEventKeyApproval,
	})
	if err != nil {
		return false, err
	}
	needle := `"run_id":"` + runID + `"`
	for i := range res.Items {
		ev := &res.Items[i]
		if strings.Contains(ev.MetadataJSON, needle) {
			return true, nil
		}
	}
	return false, nil
}

// SIMonitorActivitySink mounts the Meta Team stage tree as monitor events
// (biz.SIActivitySink）。平台级 run 无会话上下文，Activity/WS 树属 P5 控制台；
// P4 先落 Events 页可视。
type SIMonitorActivitySink struct {
	events biz.MonitorEventRepo
	lg     loggateway.Logger
}

// NewSIMonitorActivitySink wires the activity sink adapter.
func NewSIMonitorActivitySink(events biz.MonitorEventRepo, lg loggateway.Logger) *SIMonitorActivitySink {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &SIMonitorActivitySink{events: events, lg: lg.With(loggateway.Domain("si_activity"))}
}

// EmitSIActivity implements biz.SIActivitySink.
func (s *SIMonitorActivitySink) EmitSIActivity(ctx context.Context, a biz.SIActivityRecord) error {
	if s == nil || s.events == nil {
		return nil // 可观测性降级不阻断闭环（与 pipeline nil-sink 语义一致）。
	}
	status := string(a.Status)
	desc := a.Summary
	if desc == "" {
		desc = fmt.Sprintf("自改进阶段 %s → %s", a.Stage, a.Status)
	}
	return s.events.InsertMonitorEvent(ctx, bizmonitor.EventWrite{
		EventKey:    siEventKeyStage,
		Name:        "自改进阶段",
		Description: desc,
		Status:      status,
		MetadataJSON: siMarshalMetadata(map[string]any{
			"activity_id":        a.ID,
			"parent_activity_id": a.ParentActivityID,
			"run_id":             a.RunID,
			"stage":              a.Stage,
			"attempt":            a.Attempt,
		}),
	})
}

// siFailurePatternKB is the narrow FailurePattern KB surface the negative
// pattern sink needs (data.FailurePatternReadWriter satisfies it).
type siFailurePatternKB interface {
	GetByPatternHash(ctx context.Context, hash string) (*heal.FailurePattern, error)
	Create(ctx context.Context, pattern heal.FailurePattern) error
	IncrementFail(ctx context.Context, id string) error
}

// SIKBNegativePatternSink writes regressed-patch anti-patterns to the
// FailurePattern KB (biz.SINegativePatternSink, D8）。同哈希重复出现时转为
// IncrementFail 累加负面计数，不建行。
type SIKBNegativePatternSink struct {
	kb siFailurePatternKB
	lg loggateway.Logger
}

// NewSIKBNegativePatternSink wires the negative pattern sink adapter.
func NewSIKBNegativePatternSink(kb siFailurePatternKB, lg loggateway.Logger) *SIKBNegativePatternSink {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &SIKBNegativePatternSink{kb: kb, lg: lg.With(loggateway.Domain("si_negative_kb"))}
}

// RecordNegativePattern implements biz.SINegativePatternSink.
func (s *SIKBNegativePatternSink) RecordNegativePattern(ctx context.Context, rec biz.SINegativePatternRecord) error {
	if s == nil || s.kb == nil {
		return apierror.Internal("SELF_IMPROVEMENT", "negative pattern KB not wired")
	}
	if rec.PatternHash == "" {
		return apierror.BadRequest("SELF_IMPROVEMENT", "pattern hash is required")
	}
	existing, err := s.kb.GetByPatternHash(ctx, rec.PatternHash)
	if err != nil {
		return err
	}
	if existing != nil {
		return s.kb.IncrementFail(ctx, existing.ID)
	}
	now := time.Now().UTC()
	return s.kb.Create(ctx, heal.FailurePattern{
		ID:           uuid.NewString(),
		Source:       heal.FailurePatternSource("self_improvement"),
		Type:         rec.TriggerSource,
		PatternHash:  rec.PatternHash,
		PatternRegex: rec.PatternRegex,
		FixAction:    heal.FixAction{Type: "log_only"},
		Confidence:   0.1,
		FailCount:    1,
		Version:      1,
		IsActive:     true,
		CreatedAt:    now,
		UpdatedAt:    now,
	})
}

// SIOrchestratorFeedbackSink escalates trigger cooldowns on the unified
// evolution orchestrator (biz.SITriggerFeedbackSink, D8 触发器自适应降频）。
type SIOrchestratorFeedbackSink struct {
	orch *biz.SkillEvolutionOrchestrator
}

// NewSIOrchestratorFeedbackSink wires the trigger feedback sink adapter.
func NewSIOrchestratorFeedbackSink(orch *biz.SkillEvolutionOrchestrator) *SIOrchestratorFeedbackSink {
	return &SIOrchestratorFeedbackSink{orch: orch}
}

// EscalateTriggerCooldown implements biz.SITriggerFeedbackSink.
func (s *SIOrchestratorFeedbackSink) EscalateTriggerCooldown(_ context.Context, triggerSource string, factor float64) error {
	if s == nil || s.orch == nil {
		return apierror.Internal("SELF_IMPROVEMENT", "trigger feedback orchestrator not wired")
	}
	s.orch.SetTriggerCooldownMultiplier(triggerSource, factor)
	return nil
}

// SIAgentEvoOption configures optional dependencies on SIAgentEvoMonitorSink.
type SIAgentEvoOption func(*SIAgentEvoMonitorSink)

// WithSIAgentEvoUnifiedStore wires the unified evolution store so triaged-out
// platform suggestions close cleanly and business-agent findings create real L3
// evolve_agent proposals for EvolutionDrafter.
func WithSIAgentEvoUnifiedStore(store biz.UnifiedEvolutionStore) SIAgentEvoOption {
	return func(s *SIAgentEvoMonitorSink) {
		s.store = store
	}
}

// WithSIAgentEvoAgents wires the agent catalog lookup so scope/agent_key values
// resolve to real Agent IDs (and readonly system governance agents are recognized).
func WithSIAgentEvoAgents(agents biz.AgentRepository) SIAgentEvoOption {
	return func(s *SIAgentEvoMonitorSink) {
		s.agents = agents
	}
}

// SIAgentEvoMonitorSink implements biz.SIAgentEvolutionSink: records agent/skill-scoped
// triage findings as monitor events and forwards mutable business-agent findings into
// UnifiedEvolutionStore without touching platform source code.
type SIAgentEvoMonitorSink struct {
	events biz.MonitorEventRepo
	store  biz.UnifiedEvolutionStore
	agents biz.AgentRepository
	lg     loggateway.Logger
}

func NewSIAgentEvoMonitorSink(events biz.MonitorEventRepo, lg loggateway.Logger, opts ...SIAgentEvoOption) *SIAgentEvoMonitorSink {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	sink := &SIAgentEvoMonitorSink{events: events, lg: lg.With(loggateway.Domain("si_agent_evo_sink"))}
	for _, opt := range opts {
		if opt != nil {
			opt(sink)
		}
	}
	return sink
}

func (s *SIAgentEvoMonitorSink) DelegateAgentEvolution(ctx context.Context, run *biz.SelfImprovementRun, diag *biz.Diagnosis) error {
	if s == nil || run == nil || diag == nil {
		return nil
	}
	meta := siRunEventMetadata(run)
	meta["root_cause"] = diag.RootCause
	meta["fix_strategy"] = diag.FixStrategy
	meta["problem_points"] = diag.ProblemPoints
	meta["solution_steps"] = diag.SolutionSteps

	if s.store != nil && strings.TrimSpace(run.SuggestionID) != "" {
		if sug, err := s.store.GetByID(ctx, run.SuggestionID); err == nil && sug != nil {
			if sug.Status == string(biz.UnifiedEvolutionStatePending) {
				if uerr := s.store.UpdateStatus(ctx, sug.ID, string(biz.UnifiedEvolutionStateRejected), "si_triage", "delegated_to_agent_evolution"); uerr != nil {
					s.lg.Warn("si agent evo sink: close source platform suggestion failed",
						loggateway.Str("suggestion_id", sug.ID), loggateway.Err(uerr))
				}
			}
			s.forwardToAgentEvolution(ctx, sug, diag, meta)
		}
	}

	if s.events == nil {
		return nil
	}
	return s.events.InsertMonitorEvent(ctx, bizmonitor.EventWrite{
		EventKey:     "self_improvement.delegate_agent",
		Name:         "自改进转交 Agent 进化",
		Description:  fmt.Sprintf("根因归属 Agent/技能层，已分诊转出源码修补: %s", diag.RootCause),
		Status:       "info",
		MetadataJSON: siMarshalMetadata(meta),
	})
}

func (s *SIAgentEvoMonitorSink) forwardToAgentEvolution(ctx context.Context, sug *biz.UnifiedEvolutionSuggestion, diag *biz.Diagnosis, meta map[string]any) {
	if s.store == nil || s.agents == nil || sug == nil {
		return
	}
	sugMeta := siSuggestionMeta(sug)
	candidate := strings.TrimSpace(firstNonEmpty(
		metaString(sugMeta, "agent_id"),
		metaString(sugMeta, "scope"),
		metaString(sugMeta, "component"),
	))
	if candidate == "" {
		return
	}
	ag, err := s.agents.GetAgentByID(ctx, candidate)
	if err != nil || ag.ID == "" {
		ag, err = s.agents.GetAgentByAgentKey(ctx, candidate)
	}
	if err != nil || ag.ID == "" {
		meta["delegated_action"] = "unresolved_target"
		meta["delegated_candidate"] = candidate
		return
	}
	meta["target_agent_id"] = ag.ID
	meta["target_agent_key"] = ag.AgentKey
	if ag.Readonly || strings.HasPrefix(ag.AgentKey, "__") {
		meta["delegated_action"] = "skipped_readonly_system_agent"
		return
	}
	if pending, perr := s.store.HasPendingForTarget(ctx, string(biz.EvolutionTargetAgent), ag.ID); perr == nil && pending {
		meta["delegated_action"] = "existing_pending_proposal"
		return
	}
	title := fmt.Sprintf("自改进转交诊断：%s", ag.DisplayName)
	if strings.TrimSpace(ag.DisplayName) == "" {
		title = fmt.Sprintf("自改进转交诊断：%s", ag.AgentKey)
	}
	var body strings.Builder
	body.WriteString("根因诊断：")
	body.WriteString(strings.TrimSpace(diag.RootCause))
	if fs := strings.TrimSpace(diag.FixStrategy); fs != "" {
		body.WriteString("\n优化策略：")
		body.WriteString(fs)
	}
	if len(diag.SolutionSteps) > 0 {
		body.WriteString("\n建议步骤：\n- ")
		body.WriteString(strings.Join(diag.SolutionSteps, "\n- "))
	}
	propMeta, _ := json.Marshal(map[string]any{
		biz.EvoMetaLegacyType: "prompt_optimization",
		biz.EvoMetaTitle:      title,
		"source_si_sug_id":    sug.ID,
	})
	proposal := biz.UnifiedEvolutionSuggestion{
		ID:              uuid.NewString(),
		TargetType:      biz.EvolutionTargetAgent,
		TargetID:        ag.ID,
		ActionType:      biz.EvolutionActionEvolve,
		TriggerSource:   "agent_config",
		TriggerReason:   title,
		Status:          string(biz.UnifiedEvolutionStatePending),
		Priority:        1,
		DraftBody:       body.String(),
		LifecycleStatus: "draft",
		Metadata:        propMeta,
		CreatedAt:       time.Now().UTC(),
	}
	if cerr := s.store.Create(ctx, proposal); cerr != nil {
		s.lg.Warn("si agent evo sink: create agent evolution proposal failed",
			loggateway.Str("agent_id", ag.ID), loggateway.Err(cerr))
		return
	}
	meta["delegated_action"] = "created_agent_proposal"
	meta["delegated_proposal_id"] = proposal.ID
}

// SIRepoRuntimeReloader implements biz.SIRuntimeReloader: notifies the runtime
// event stream when working-tree config/prompt/docs patches are applied or rolled
// back so hot-reload subscribers refresh immediately.
type SIRepoRuntimeReloader struct {
	events biz.MonitorEventRepo
	lg     loggateway.Logger
}

func NewSIRepoRuntimeReloader(events biz.MonitorEventRepo, lg loggateway.Logger) *SIRepoRuntimeReloader {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &SIRepoRuntimeReloader{events: events, lg: lg.With(loggateway.Domain("si_reloader"))}
}

func (r *SIRepoRuntimeReloader) ReloadAfterWorkingTreeApply(ctx context.Context, run *biz.SelfImprovementRun) error {
	if r == nil || run == nil {
		return nil
	}
	r.lg.Info("self-improvement working-tree runtime reload triggered",
		loggateway.StepID("si_reloader.reload"),
		loggateway.Str("run_id", run.ID),
		loggateway.Str("patch_kind", string(run.PatchKind)),
		loggateway.Str("status", string(run.Status)))
	if r.events != nil {
		_ = r.events.InsertMonitorEvent(ctx, bizmonitor.EventWrite{
			EventKey:     "self_improvement.runtime_reload",
			Name:         "自改进热配置重载",
			Description:  fmt.Sprintf("已触发 %s 类补丁运行时热重载 (run=%s)", run.PatchKind, run.ID),
			Status:       "info",
			MetadataJSON: siMarshalMetadata(siRunEventMetadata(run)),
		})
	}
	return nil
}
