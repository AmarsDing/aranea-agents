package biz

import (
	"context"
	"sort"
	"strings"
	"time"

	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"

	"github.com/bmatcuk/doublestar/v4"
)

// ── Admin manual entries (73-self-iteration-v3, design D7 / §7, T4.3) ───────
//
// SelfImprovementAdminUsecase is the operator-facing manual control surface:
//
//	Approve  — awaiting_governance → applying（记 ApprovedBy，挂钩 ApplyDriver）
//	Reject   — awaiting_governance → rejected（reason 必填）
//	Rollback — applied/observing → rolled_back（经 SIApplier 实际回退后 CAS 迁移）
//	Close    — observing → closed（提前确认有效；applied 须先入观察窗）
//
// P4 仅落 biz 用例（管理 API 内部路径由 service 绑定）；P5 落 Proto
// （ApproveRun/RejectRun/RollbackRun/CloseRun，design §7）。状态机校验 +
// CAS Update 与自动路径（Watchdog/Drive）天然互斥：迁移冲突即「他入口已
// 推进」，向外返回 Conflict。

// SITraceEvidenceBuilder builds a redacted SIEvidenceBundle from a trace_id
// for operator-initiated AI diagnosis (Phase 2: TriggerFromTrace).
// Stability:evolving
type SITraceEvidenceBuilder interface {
	BuildEvidenceBundleForTrace(ctx context.Context, traceID, stepID string) (*SIEvidenceBundle, error)
}

// SelfImprovementAdminDeps carries the admin usecase's injected deps.
type SelfImprovementAdminDeps struct {
	RunReader SelfImprovementRunReader
	RunWriter SelfImprovementRunWriter
	Applier   SIApplier
	// ApplyDriver nil → approve 迁移到 applying 后由 drive worker 接管。
	ApplyDriver SIApplyDriver
	// StatsReader nil → OutcomeStats 返回 Internal（console 部分降级）。
	StatsReader PatchOutcomeStatsReader
	// RiskRules nil → GetRiskRules 返回代码默认、UpdateRiskRules 返回 Internal。
	RiskRules SIRiskRuleRepo
	// LiveRiskRules, when set, is hot-reloaded on every UpdateRiskRules call
	// so Pipeline/Router/Apply pick up new rules immediately without restart.
	LiveRiskRules *LiveSIRiskRules
	// TraceEvidence builds sanitized bundles for manual TriggerFromTrace.
	TraceEvidence SITraceEvidenceBuilder
	// ObserveWindow ≤0 → defaultSIObserveWindow (24h).
	ObserveWindow time.Duration
	Lg            loggateway.Logger
}

// SelfImprovementAdminUsecase executes operator manual actions on runs.
type SelfImprovementAdminUsecase struct {
	runReader     SelfImprovementRunReader
	runWriter     SelfImprovementRunWriter
	applier       SIApplier
	applyDrive    SIApplyDriver
	stats         PatchOutcomeStatsReader
	riskRules     SIRiskRuleRepo
	liveRiskRules *LiveSIRiskRules
	traceEvidence SITraceEvidenceBuilder
	observeWindow time.Duration
	lg            loggateway.Logger
}

// NewSelfImprovementAdminUsecase wires the admin usecase.
func NewSelfImprovementAdminUsecase(deps SelfImprovementAdminDeps) (*SelfImprovementAdminUsecase, error) {
	if deps.RunReader == nil || deps.RunWriter == nil || deps.Applier == nil {
		return nil, apierror.BadRequest("SELF_IMPROVEMENT", "run reader/writer and applier are required")
	}
	window := deps.ObserveWindow
	if window <= 0 {
		window = defaultSIObserveWindow
	}
	lg := deps.Lg
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &SelfImprovementAdminUsecase{
		runReader: deps.RunReader, runWriter: deps.RunWriter,
		applier: deps.Applier, applyDrive: deps.ApplyDriver,
		stats: deps.StatsReader, riskRules: deps.RiskRules,
		liveRiskRules: deps.LiveRiskRules,
		traceEvidence: deps.TraceEvidence,
		observeWindow: window,
		lg:            lg.With(loggateway.Domain("self_improve_admin")),
	}, nil
}

// ── Console query surface (P5, design §7 ListRuns/GetRun/GetOutcomeStats) ────

// SITriggerOutcomeStats aggregates verdicts of one trigger source.
type SITriggerOutcomeStats struct {
	TriggerSource string
	Total         int
	Effective     int
	Neutral       int
	Regressed     int
}

// SIOutcomeStats is the console outcome-stats view (GetOutcomeStats RPC).
type SIOutcomeStats struct {
	Total         int
	Effective     int
	Neutral       int
	Regressed     int
	EffectiveRate float64 // effective / total（total=0 → 0）
	RollbackRate  float64 // regressed / total（total=0 → 0）
	ByTrigger     []SITriggerOutcomeStats
}

// List returns runs matching the filter plus the un-paginated total
// (console list, design §7 ListRuns).
func (uc *SelfImprovementAdminUsecase) List(ctx context.Context, filter RunFilter) ([]SelfImprovementRun, int, error) {
	runs, err := uc.runReader.List(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	total, err := uc.runReader.Count(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	return runs, total, nil
}

// Get returns one run's full detail or NotFound (design §7 GetRun).
func (uc *SelfImprovementAdminUsecase) Get(ctx context.Context, runID string) (*SelfImprovementRun, error) {
	return uc.mustGet(ctx, runID)
}

// OutcomeStats aggregates terminal attribution records into the console stats
// view (design §7 GetOutcomeStats): totals + per-trigger breakdown + rates.
// ByTrigger is sorted by trigger source for deterministic rendering.
func (uc *SelfImprovementAdminUsecase) OutcomeStats(ctx context.Context) (*SIOutcomeStats, error) {
	if uc.stats == nil {
		return nil, apierror.Internal("SELF_IMPROVEMENT", "outcome stats reader not wired")
	}
	rows, err := uc.stats.AggregateOutcomeStats(ctx)
	if err != nil {
		return nil, err
	}
	out := &SIOutcomeStats{}
	byTrigger := map[string]*SITriggerOutcomeStats{}
	for _, row := range rows {
		out.Total += row.Count
		trg, ok := byTrigger[row.TriggerSource]
		if !ok {
			trg = &SITriggerOutcomeStats{TriggerSource: row.TriggerSource}
			byTrigger[row.TriggerSource] = trg
		}
		trg.Total += row.Count
		switch row.Verdict {
		case VerdictEffective:
			out.Effective += row.Count
			trg.Effective += row.Count
		case VerdictNeutral:
			out.Neutral += row.Count
			trg.Neutral += row.Count
		case VerdictRegressed:
			out.Regressed += row.Count
			trg.Regressed += row.Count
		}
	}
	if out.Total > 0 {
		out.EffectiveRate = float64(out.Effective) / float64(out.Total)
		out.RollbackRate = float64(out.Regressed) / float64(out.Total)
	}
	out.ByTrigger = make([]SITriggerOutcomeStats, 0, len(byTrigger))
	for _, trg := range byTrigger {
		out.ByTrigger = append(out.ByTrigger, *trg)
	}
	sort.Slice(out.ByTrigger, func(i, j int) bool {
		return out.ByTrigger[i].TriggerSource < out.ByTrigger[j].TriggerSource
	})
	return out, nil
}

// ── Risk rules (P5, design §7 UpdateRiskRules) ───────────────────────────────

// GetRiskRules returns the configured risk rules. Line-cap / glob zeros
// inherit code defaults; DailyAutoQuota ≤0 means auto-apply is off. When
// the repo is not wired the code defaults are returned directly.
func (uc *SelfImprovementAdminUsecase) GetRiskRules(ctx context.Context) (SIRiskRules, error) {
	if uc.riskRules == nil {
		return DefaultSIRiskRules(), nil
	}
	return uc.riskRules.GetSIRiskRules(ctx)
}

// UpdateRiskRules validates and persists the admin-configured rule set.
// Zero-valued fields reset to the code defaults on next load (storage keeps
// the raw values; consumers normalize).
func (uc *SelfImprovementAdminUsecase) UpdateRiskRules(ctx context.Context, operator string, rules SIRiskRules) (SIRiskRules, error) {
	if uc.riskRules == nil {
		return SIRiskRules{}, apierror.Internal("SELF_IMPROVEMENT", "risk rule repo not wired")
	}
	if err := validateSIRiskRules(rules); err != nil {
		return SIRiskRules{}, err
	}
	saved, err := uc.riskRules.UpdateSIRiskRules(ctx, rules)
	if err != nil {
		return SIRiskRules{}, err
	}
	if uc.liveRiskRules != nil {
		uc.liveRiskRules.Set(saved)
	}
	uc.lg.Info("self-improve risk rules updated by operator",
		loggateway.StepID("si_admin.risk_rules"),
		loggateway.Str("operator", operator),
		loggateway.Int("low_max_lines", rules.LowMaxLines),
		loggateway.Int("medium_max_lines", rules.MediumMaxLines),
		loggateway.Int("daily_auto_quota", int(rules.DailyAutoQuota)),
		loggateway.Int("core_path_globs", len(rules.CorePathGlobs)))
	return saved, nil
}

// validateSIRiskRules enforces the console-boundary invariants: thresholds
// are either 0 (inherit default) or positive, effective low ≤ effective medium
// after normalization, quota non-negative, and every glob is a valid doublestar pattern.
func validateSIRiskRules(rules SIRiskRules) error {
	if rules.LowMaxLines < 0 || rules.MediumMaxLines < 0 || rules.DailyAutoQuota < 0 {
		return apierror.BadRequest("SELF_IMPROVEMENT", "risk rule thresholds must be >= 0 (0 line cap = inherit default; 0 quota disables auto-apply)")
	}
	eff := NormalizeSIRiskRules(rules)
	if eff.LowMaxLines > eff.MediumMaxLines {
		return apierror.BadRequest("SELF_IMPROVEMENT", "effective low_max_lines (%d) must be <= medium_max_lines (%d)", eff.LowMaxLines, eff.MediumMaxLines)
	}
	for _, glob := range rules.CorePathGlobs {
		if strings.TrimSpace(glob) == "" {
			return apierror.BadRequest("SELF_IMPROVEMENT", "core_path_globs must not contain blank entries")
		}
		if !doublestar.ValidatePattern(glob) {
			return apierror.BadRequest("SELF_IMPROVEMENT", "invalid core_path_globs pattern %q", glob)
		}
	}
	return nil
}

// Approve transitions an awaiting_governance run to applying (operator
// approval of the high-risk channel) and kicks the apply driver.
func (uc *SelfImprovementAdminUsecase) Approve(ctx context.Context, runID, operator, reason string) error {
	run, err := uc.mustGet(ctx, runID)
	if err != nil {
		return err
	}
	if run.Status != RunStatusAwaitingGovernance {
		return apierror.Conflict("SELF_IMPROVEMENT", "run %s not awaiting_governance (current %s)", runID, run.Status)
	}
	to, err := NewSelfImprovementRunStateMachine().Transition(run.Status, RunEventApply)
	if err != nil {
		return apierror.Internal("SELF_IMPROVEMENT", "illegal run transition %s --apply--> ?: %s", run.Status, err)
	}
	reason = strings.TrimSpace(reason)
	run.Status = to
	run.ApprovedBy = operator
	if reason != "" {
		run.Metadata = siWatchMetaMerge(run.Metadata, "approval_reason", reason)
	}
	run.UpdatedAt = time.Now().UTC()
	if err := uc.runWriter.Update(ctx, run, RunStatusAwaitingGovernance); err != nil {
		return err
	}
	uc.lg.Info("self-improve run approved by operator",
		loggateway.StepID("si_admin.approve"),
		loggateway.Str("run_id", run.ID),
		loggateway.Str("operator", operator),
		loggateway.Str("reason", reason))
	if uc.applyDrive != nil {
		// S2 修复：迁移已生效（applying），apply 失败不再向操作员返回错误
		// （状态与反馈矛盾的误导），仅记日志——drive worker 下 tick 经
		// driveApplying 重驱动兜底。
		if err := uc.applyDrive.Apply(ctx, run.ID); err != nil {
			uc.lg.Warn("self-improve approve: apply drive failed, drive worker will retry",
				loggateway.StepID("si_admin.approve"),
				loggateway.Str("run_id", run.ID),
				loggateway.Err(err))
		}
	}
	return nil
}

// Reject terminates an awaiting_governance or awaiting_patch run as rejected
// (reason required, design §7 RejectRun).
func (uc *SelfImprovementAdminUsecase) Reject(ctx context.Context, runID, operator, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return apierror.BadRequest("SELF_IMPROVEMENT", "reject reason is required")
	}
	run, err := uc.mustGet(ctx, runID)
	if err != nil {
		return err
	}
	if run.Status != RunStatusAwaitingGovernance && run.Status != RunStatusAwaitingPatch {
		return apierror.Conflict("SELF_IMPROVEMENT", "run %s not awaiting_governance/awaiting_patch (current %s)", runID, run.Status)
	}
	from := run.Status
	to, err := NewSelfImprovementRunStateMachine().Transition(from, RunEventReject)
	if err != nil {
		return apierror.Internal("SELF_IMPROVEMENT", "illegal run transition %s --reject--> ?: %s", from, err)
	}
	run.Status = to
	run.ClosedReason = siTruncateClosedReason("rejected by " + operator + ": " + reason)
	run.UpdatedAt = time.Now().UTC()
	if err := uc.runWriter.Update(ctx, run, from); err != nil {
		return err
	}
	uc.lg.Info("self-improve run rejected by operator",
		loggateway.StepID("si_admin.reject"),
		loggateway.Str("run_id", run.ID),
		loggateway.Str("operator", operator))
	return nil
}

// Rollback manually reverts an applied/observing run (D7 手动控制).
// To avoid racing with Watchdog close/rollback (which could leave DB=closed
// while the branch/snapshot was already destroyed), we atomically claim the
// rolled_back status via CAS FIRST, then invoke the applier. If the applier
// fails, a compensating CAS restores the prior status so the operator can retry.
func (uc *SelfImprovementAdminUsecase) Rollback(ctx context.Context, runID, operator, reason string) error {
	trimmedReason := strings.TrimSpace(reason)
	applierReason := trimmedReason
	if applierReason == "" {
		applierReason = "manual rollback"
	}
	closedMsg := "manual rollback by " + operator
	if trimmedReason != "" {
		closedMsg += ": " + trimmedReason
	}

	var run *SelfImprovementRun
	var from SelfImprovementRunStatus
	var prevClosedReason string
	for attempt := 0; attempt < 2; attempt++ {
		var err error
		run, err = uc.mustGet(ctx, runID)
		if err != nil {
			return err
		}
		if run.Status != RunStatusApplied && run.Status != RunStatusBranchReady && run.Status != RunStatusObserving {
			return apierror.Conflict("SELF_IMPROVEMENT", "run %s not applied/branch_ready/observing (current %s)", runID, run.Status)
		}
		from = run.Status
		prevClosedReason = run.ClosedReason
		to, err := NewSelfImprovementRunStateMachine().Transition(from, RunEventRollback)
		if err != nil {
			return apierror.Internal("SELF_IMPROVEMENT", "illegal run transition %s --rollback--> ?: %s", from, err)
		}
		run.Status = to
		run.ClosedReason = siTruncateClosedReason(closedMsg)
		run.UpdatedAt = time.Now().UTC()
		err = uc.runWriter.Update(ctx, run, from)
		if err == nil {
			break
		}
		// If run was applied and PromoteEligible moved it to observing mid-flight, retry once on observing.
		if attempt == 0 && from == RunStatusApplied && apierror.IsCode(err, apierror.CodeConflict) {
			continue
		}
		return err
	}

	if err := uc.applier.Rollback(ctx, run, applierReason); err != nil {
		// Compensate: restore previous non-terminal status so operator can retry.
		run.Status = from
		run.ClosedReason = prevClosedReason
		run.UpdatedAt = time.Now().UTC()
		if cerr := uc.runWriter.Update(ctx, run, RunStatusRolledBack); cerr != nil {
			uc.lg.Error("self-improve rollback: failed to restore run status after applier error",
				loggateway.StepID("si_admin.rollback"),
				loggateway.Str("run_id", run.ID),
				loggateway.Err(cerr))
		}
		return err
	}
	uc.lg.Info("self-improve run rolled back by operator",
		loggateway.StepID("si_admin.rollback"),
		loggateway.Str("run_id", run.ID),
		loggateway.Str("operator", operator),
		loggateway.Str("reason", applierReason))
	return nil
}

// Close terminates an observing run early (提前确认有效, D7 手动控制).
func (uc *SelfImprovementAdminUsecase) Close(ctx context.Context, runID, operator, reason string) error {
	run, err := uc.mustGet(ctx, runID)
	if err != nil {
		return err
	}
	if run.Status != RunStatusObserving {
		return apierror.Conflict("SELF_IMPROVEMENT", "run %s not observing (current %s)", runID, run.Status)
	}
	to, err := NewSelfImprovementRunStateMachine().Transition(run.Status, RunEventClose)
	if err != nil {
		return apierror.Internal("SELF_IMPROVEMENT", "illegal run transition %s --close--> ?: %s", run.Status, err)
	}
	trimmedReason := strings.TrimSpace(reason)
	closedMsg := "manual close by " + operator
	if trimmedReason != "" {
		closedMsg += ": " + trimmedReason
	}
	run.Status = to
	run.ClosedReason = siTruncateClosedReason(closedMsg)
	run.UpdatedAt = time.Now().UTC()
	if err := uc.runWriter.Update(ctx, run, RunStatusObserving); err != nil {
		return err
	}
	uc.lg.Info("self-improve run closed by operator",
		loggateway.StepID("si_admin.close"),
		loggateway.Str("run_id", run.ID),
		loggateway.Str("operator", operator),
		loggateway.Str("reason", trimmedReason))
	return nil
}

// ConfirmDeployed transitions a branch_ready code/test run into observing
// after the operator confirms the branch has been merged and deployed live.
func (uc *SelfImprovementAdminUsecase) ConfirmDeployed(ctx context.Context, runID, operator, reason string) error {
	run, err := uc.mustGet(ctx, runID)
	if err != nil {
		return err
	}
	if run.Status != RunStatusBranchReady {
		return apierror.Conflict("SELF_IMPROVEMENT", "run %s not branch_ready (current %s)", runID, run.Status)
	}
	to, err := NewSelfImprovementRunStateMachine().Transition(run.Status, RunEventDeployConfirm)
	if err != nil {
		return apierror.Internal("SELF_IMPROVEMENT", "illegal run transition %s --deploy_confirm--> ?: %s", run.Status, err)
	}
	until := time.Now().UTC().Add(uc.observeWindow)
	run.ObserveUntil = &until
	run.Status = to
	run.Metadata = siWatchMetaMerge(run.Metadata, "deploy_confirmed_by", operator)
	if r := strings.TrimSpace(reason); r != "" {
		run.Metadata = siWatchMetaMerge(run.Metadata, "deploy_confirm_reason", r)
	}
	run.UpdatedAt = time.Now().UTC()
	if err := uc.runWriter.Update(ctx, run, RunStatusBranchReady); err != nil {
		return err
	}
	uc.lg.Info("self-improve branch confirmed deployed, entering 24h observing",
		loggateway.StepID("si_admin.confirm_deployed"),
		loggateway.Str("run_id", run.ID),
		loggateway.Str("operator", operator))
	return nil
}

// ProceedToPatch promotes a diagnose_only run (awaiting_patch) back to detected
// with diagnose_only=false so the drive worker skips straight to Patching while
// reusing the already-computed Diagnosis.
func (uc *SelfImprovementAdminUsecase) ProceedToPatch(ctx context.Context, runID, operator string) error {
	run, err := uc.mustGet(ctx, runID)
	if err != nil {
		return err
	}
	if run.Status != RunStatusAwaitingPatch {
		return apierror.Conflict("SELF_IMPROVEMENT", "run %s not awaiting_patch (current %s)", runID, run.Status)
	}
	to, err := NewSelfImprovementRunStateMachine().Transition(run.Status, RunEventRecover)
	if err != nil {
		return apierror.Internal("SELF_IMPROVEMENT", "illegal run transition %s --recover--> ?: %s", run.Status, err)
	}
	run.Status = to
	run.Metadata = siWatchMetaMerge(run.Metadata, SIMetaDiagnoseOnly, false)
	run.Metadata = siWatchMetaMerge(run.Metadata, "patch_approved_by", operator)
	run.UpdatedAt = time.Now().UTC()
	if err := uc.runWriter.Update(ctx, run, RunStatusAwaitingPatch); err != nil {
		return err
	}
	uc.lg.Info("self-improve run promoted from awaiting_patch to patching",
		loggateway.StepID("si_admin.proceed_patch"),
		loggateway.Str("run_id", run.ID),
		loggateway.Str("operator", operator))
	return nil
}

// TriggerFromTrace creates a new detected self-improvement run directly from an
// operator-selected trace_id (building a sanitized SIEvidenceBundle on the fly).
func (uc *SelfImprovementAdminUsecase) TriggerFromTrace(ctx context.Context, traceID, stepID, operator string, diagnoseOnly bool) (*SelfImprovementRun, error) {
	tid := strings.TrimSpace(traceID)
	if tid == "" {
		return nil, apierror.BadRequest("SELF_IMPROVEMENT", "trace_id is required")
	}
	var bundle *SIEvidenceBundle
	if uc.traceEvidence != nil {
		b, err := uc.traceEvidence.BuildEvidenceBundleForTrace(ctx, tid, strings.TrimSpace(stepID))
		if err != nil {
			return nil, err
		}
		bundle = b
	} else {
		bundle = &SIEvidenceBundle{
			Fingerprint: "si:manual:" + tid,
			Source:      TriggerSourceManualTrace,
			Occurrences: 1,
			StepID:      strings.TrimSpace(stepID),
			ErrorCode:   "MANUAL_TRACE",
			SampleTraces: []SIEvidenceTraceSample{{
				TraceID:      tid,
				OccurredAt:   time.Now().UTC().Format(time.RFC3339),
				ErrorMessage: "手动提交的 Trace",
			}},
		}
	}
	now := time.Now().UTC()
	var meta []byte
	meta = siWatchMetaMerge(meta, SIMetaEvidenceBundle, bundle)
	meta = siWatchMetaMerge(meta, SIMetaDiagnoseOnly, diagnoseOnly)
	meta = siWatchMetaMerge(meta, "triggered_by", operator)
	run := &SelfImprovementRun{
		ID:            newBizID(),
		SuggestionID:  "manual:" + tid,
		Status:        RunStatusDetected,
		TriggerSource: TriggerSourceManualTrace,
		Metadata:      meta,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := uc.runWriter.Create(ctx, run); err != nil {
		return nil, err
	}
	uc.lg.Info("self-improve run triggered manually from trace",
		loggateway.StepID("si_admin.trigger_trace"),
		loggateway.Str("run_id", run.ID),
		loggateway.Str("trace_id", tid),
		loggateway.Bool("diagnose_only", diagnoseOnly),
		loggateway.Str("operator", operator))
	return run, nil
}

// mustGet loads a run or maps absence to NotFound.
func (uc *SelfImprovementAdminUsecase) mustGet(ctx context.Context, runID string) (*SelfImprovementRun, error) {
	run, err := uc.runReader.GetByID(ctx, runID)
	if err != nil {
		return nil, err
	}
	if run == nil {
		return nil, apierror.NotFound("SELF_IMPROVEMENT", "run %s not found", runID)
	}
	return run, nil
}
