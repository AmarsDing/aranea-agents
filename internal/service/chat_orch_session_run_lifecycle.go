package service

import (
	"context"
	"errors"
	"strings"

	"aranea-agents/internal/biz"
	sessstatus "aranea-agents/internal/biz/session"
	"aranea-agents/internal/event"
	rt "aranea-agents/internal/runtime"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/appctx"
	"aranea-agents/pkg/loggateway"
)

// SessionRunStartParams aggregates the parameters for starting a session run lifecycle.
// Introduced to satisfy BI1 (parameter count ≤ 5) while preserving call-site clarity.
// Stability:evolving
type SessionRunStartParams struct {
	Emitter      *event.TraceEmitter
	Session      biz.Session
	Agent        biz.Agent
	TurnID       string
	RuntimeRunID string
	UserContent  string
	DialogMode   string
	Provider     string
	Model        string
}

// sessionRunLifecycle manages the session run lifecycle: begin, finish, and escalate to durable.
// Stability:evolving
type sessionRunLifecycle interface {
	// BeginSessionRunLifecycle starts a session run and stores the binding.
	// FR-13（89 批次3）准入 fail-closed：StartInteractive 真冲突且 awaiting
	// 收养未命中时返回 error（调用方终止 turn 并 Warn），不再静默吞绑丢定。
	BeginSessionRunLifecycle(ctx context.Context, p SessionRunStartParams) (context.Context, string, error)
	// FinishSessionRunLifecycle ends a session run and cleans up the binding.
	FinishSessionRunLifecycle(ctx context.Context, sessionID, sessionRunID string, turnErr error)
	// CompleteHeldSessionRun finalizes the session's parked interactive run
	// (phase=completed) when a clarification hold resolves and the runner is
	// already gone. The resume turn then starts a fresh run instead of being
	// fail-closed by StartInteractive's concurrency guard. Genuine conflicts
	// (no clarify resolution) never reach this path and still fail closed.
	CompleteHeldSessionRun(ctx context.Context, sessionID string)
	// EscalateToDurableByUser escalates a session run from interactive to durable mode by user action.
	EscalateToDurableByUser(ctx context.Context, sessionID, sessionRunID string)
	// EscalateToDurableOnShutdown escalates an interactive session run to durable mode
	// during server shutdown, so the durable worker auto-resumes it after restart.
	// Returns true only when the durable transition was actually applied
	// (review #7: shutdown callers must not count silent no-ops).
	EscalateToDurableOnShutdown(ctx context.Context, sessionID, sessionRunID string) bool
	// ResolveChannelLongTaskConfig resolves the channel long task config for a session.
	ResolveChannelLongTaskConfig(ctx context.Context, sess biz.Session) biz.ChannelLongTaskConfig
}

// chatSessionRunLifecycle implements sessionRunLifecycle.
//
// Part of the TECH-DEBT(BL8) resolution: extracting session run lifecycle
// management from ChatOrchestrator to reduce cognitive complexity (AS-COG-01).
type chatSessionRunLifecycle struct {
	sessionRuns  *biz.SessionRunUsecase
	channels     *biz.ChannelUsecase
	sessions     biz.SessionStatePort
	runStatus    runStatusTracker
	sessionState sessionStateTransitor
	runs         *rt.RunRegistry
	escalation   SessionRunEscalationNotifier
	plans        biz.TaskPlannerPort
	lg           loggateway.Logger
}

// chatSessionRunLifecycleDeps aggregates constructor dependencies for chatSessionRunLifecycle.
// Introduced to satisfy BI1 (parameter count ≤ 5) for the constructor.
// Stability:internal
type chatSessionRunLifecycleDeps struct {
	SessionRuns  *biz.SessionRunUsecase
	Channels     *biz.ChannelUsecase
	Sessions     biz.SessionStatePort
	RunStatus    runStatusTracker
	SessionState sessionStateTransitor
	Runs         *rt.RunRegistry
	Escalation   SessionRunEscalationNotifier
	Plans        biz.TaskPlannerPort
	Logger       loggateway.Logger
}

func newChatSessionRunLifecycle(d chatSessionRunLifecycleDeps) *chatSessionRunLifecycle {
	return &chatSessionRunLifecycle{
		sessionRuns:  d.SessionRuns,
		channels:     d.Channels,
		sessions:     d.Sessions,
		runStatus:    d.RunStatus,
		sessionState: d.SessionState,
		runs:         d.Runs,
		escalation:   d.Escalation,
		plans:        d.Plans,
		lg:           d.Logger,
	}
}

// Compile-time interface check.
var _ sessionRunLifecycle = (*chatSessionRunLifecycle)(nil)

// ResolveChannelLongTaskConfig resolves the channel long task config for a session.
func (l *chatSessionRunLifecycle) ResolveChannelLongTaskConfig(ctx context.Context, sess biz.Session) biz.ChannelLongTaskConfig {
	if l == nil || l.channels == nil {
		return biz.ChannelLongTaskConfig{}
	}
	meta, ok := biz.ParseChannelSessionMeta(sess.MetadataJSON)
	if !ok || strings.TrimSpace(meta.ChannelID) == "" {
		return biz.ChannelLongTaskConfig{}
	}
	ch, err := l.channels.Get(ctx, meta.ChannelID)
	if err != nil {
		return biz.ChannelLongTaskConfig{}
	}
	return biz.ParseChannelLongTaskConfig(ch.ConfigJSON)
}

// BeginSessionRunLifecycle starts a session run and stores the binding.
func (l *chatSessionRunLifecycle) BeginSessionRunLifecycle(
	ctx context.Context, p SessionRunStartParams,
) (context.Context, string, error) {
	if l == nil || l.sessionRuns == nil {
		return ctx, "", apierror.Internal("SESSION_RUN", "session run lifecycle unavailable")
	}
	sessionID := strings.TrimSpace(p.Session.ID)
	ltCfg := l.ResolveChannelLongTaskConfig(ctx, p.Session)
	run, err := l.sessionRuns.StartInteractive(
		ctx,
		sessionID,
		p.TurnID,
		p.RuntimeRunID,
		event.EnvelopeSourceFromContext(ctx),
		strings.TrimSpace(p.Agent.ID),
	)
	if err != nil || run.ID == "" {
		// G2 续跑认领：澄清/HITL 挂起（awaiting_user）时 session_runs 行保持
		// interactive 不落终态（见 FinishSessionRunLifecycle），用户作答后的
		// 续跑 turn 会撞 StartInteractive 并发守卫。此时认领既有 run 继续挂接，
		// 而非静默丢绑定（否则续跑 turn 无 session_run，旧行只能靠孤儿清扫兜底）。
		if adopted, ok := l.adoptAwaitingRun(ctx, sessionID); ok {
			run = adopted
		} else {
			// FR-13（89 批次3）fail-closed：真冲突不再静默丢绑让 turn 裸跑；Warn
			// 留证（会话存活状态审计），调用方终止本轮 turn。
			l.lg.Warn("begin session run blocked: genuine conflict, fail closed",
				loggateway.StepID("chat.session_run_begin"),
				loggateway.SessionID(sessionID),
				loggateway.Err(err),
			)
			return ctx, "", apierror.Conflict("SESSION_RUN",
				"begin session run blocked: another active run exists for session %s (err=%v)", sessionID, err)
		}
	}
	ctx = event.WithSessionRunID(ctx, run.ID)
	ctx = event.WithTurnID(ctx, p.TurnID)
	if p.Session.DefaultContextWindowTokens > 0 {
		ctx = event.WithSessionDefaultContextWindow(ctx, p.Session.DefaultContextWindowTokens)
	}
	l.runStatus.StoreBinding(sessionID, sessionRunTurnBinding{
		sessionRunID: run.ID,
		turnID:       p.TurnID,
		agentID:      strings.TrimSpace(p.Agent.ID),
		userContent:  strings.TrimSpace(p.UserContent),
		dialogMode:   strings.TrimSpace(p.DialogMode),
		provider:     strings.TrimSpace(p.Provider),
		model:        strings.TrimSpace(p.Model),
		runtimeRunID: strings.TrimSpace(p.RuntimeRunID),
		ltCfg:        ltCfg,
	})
	if p.Emitter != nil {
		p.Emitter.LogDone("run.start", "Session Run 已创建",
			event.P("session_run_id", run.ID),
			event.P("run.phase", run.Phase),
			event.P("turn_id", p.TurnID),
		)
	}
	return ctx, run.ID, nil
}

// EscalateToDurableByUser escalates a session run from interactive to durable mode by user action.
func (l *chatSessionRunLifecycle) EscalateToDurableByUser(ctx context.Context, sessionID, sessionRunID string) {
	l.escalateToDurable(ctx, sessionID, sessionRunID, sessstatus.StatusReasonUserEscalated)
}

// EscalateToDurableOnShutdown escalates an interactive session run to durable mode
// during server shutdown, so the durable worker auto-resumes it after restart.
// Sessions parked in awaiting_user (clarification/HITL) have no active runner
// to resume: finalize the held run instead of creating a zombie durable row
// that would block subsequent turns with SESSION_RUN/CONFLICT.
func (l *chatSessionRunLifecycle) EscalateToDurableOnShutdown(ctx context.Context, sessionID, sessionRunID string) bool {
	if l != nil && l.runs != nil && strings.TrimSpace(sessionID) != "" {
		if entry, ok := l.runs.GetStatus(strings.TrimSpace(sessionID)); ok &&
			strings.EqualFold(strings.TrimSpace(entry.Status), string(biz.RunStateAwaitingUser)) {
			l.CompleteHeldSessionRun(ctx, sessionID)
			return false
		}
	}
	return l.escalateToDurable(ctx, sessionID, sessionRunID, sessstatus.StatusReasonServerShutdown)
}

// escalateToDurable is the shared escalation path: snapshot checkpoint, transition
// phase, cancel the runtime runner, and mark the session interrupted with reason.
// Returns true only when the durable transition was applied end to end.
func (l *chatSessionRunLifecycle) escalateToDurable(ctx context.Context, sessionID, sessionRunID string, reason sessstatus.SessionStatusReason) bool {
	if l == nil || l.sessionRuns == nil {
		return false
	}
	sessionRunID = strings.TrimSpace(sessionRunID)
	sessionID = strings.TrimSpace(sessionID)
	if sessionRunID == "" || sessionID == "" {
		return false
	}
	bind, hasBind := l.runStatus.LoadBinding(sessionID)
	run, err := l.sessionRuns.Get(ctx, sessionRunID)
	if err != nil || run.ID == "" {
		l.lg.Warn("session run not found for escalate",
			loggateway.StepID(flowStepRunEscalate),
			loggateway.Str("session_run_id", sessionRunID),
			loggateway.Str("session_id", sessionID),
		)
		return false
	}
	if run.Phase == biz.SessionRunPhaseCompleted || run.Phase == biz.SessionRunPhaseFailed {
		return false
	}
	if run.Phase == biz.SessionRunPhaseDurable && strings.TrimSpace(run.CheckpointID) != "" {
		return false
	}
	agentID, userContent, dialogMode, provider, model, runtimeRunID := l.resolveEscalationFields(ctx, sessionRunID, run, bind, hasBind)
	var sessionRevision int64
	if l.sessions != nil {
		if rev, err := l.sessions.GetSessionRevision(ctx, sessionID); err == nil {
			sessionRevision = rev
		}
	}
	cp, err := l.sessionRuns.CreateDurableCheckpoint(ctx, biz.DurableCheckpointSnapshot{
		Run:              run,
		AgentID:          agentID,
		UserContent:      userContent,
		SessionRevision:  sessionRevision,
		DialogMode:       dialogMode,
		Provider:         provider,
		Model:            model,
		TrpcInvocationID: firstNonEmptyString(runtimeRunID, run.RuntimeRunID),
		Org:              l.orgCheckpointForSession(ctx, sessionID),
	})
	if err != nil || cp.ID == "" {
		l.lg.Warn("durable checkpoint create failed",
			loggateway.StepID(flowStepRunEscalate),
			loggateway.Str("session_run_id", sessionRunID),
			loggateway.Str("session_id", sessionID),
			loggateway.Err(err),
		)
		return false
	}
	return l.applyDurableTransition(ctx, sessionID, sessionRunID, run, cp, reason)
}

func (l *chatSessionRunLifecycle) orgCheckpointForSession(ctx context.Context, sessionID string) biz.OrgCheckpointFields {
	if l == nil || l.plans == nil {
		return biz.OrgCheckpointFields{}
	}
	plans, err := l.plans.ListPlans(ctx, sessionID)
	if err != nil || len(plans) == 0 {
		return biz.OrgCheckpointFields{}
	}
	return biz.OrgCheckpointFromPlans(plans)
}

// resolveEscalationFields fills in missing escalation fields from checkpoint when binding is absent.
func (l *chatSessionRunLifecycle) resolveEscalationFields(
	ctx context.Context, sessionRunID string, run biz.SessionRun,
	bind sessionRunTurnBinding, hasBind bool,
) (agentID, userContent, dialogMode, provider, model, runtimeRunID string) {
	agentID = bind.agentID
	userContent = bind.userContent
	dialogMode = bind.dialogMode
	provider = bind.provider
	model = bind.model
	runtimeRunID = bind.runtimeRunID
	if !hasBind || (userContent == "" && dialogMode == "") {
		if cp, cpErr := l.sessionRuns.GetCheckpoint(ctx, sessionRunID); cpErr == nil && strings.TrimSpace(cp.PayloadJSON) != "" {
			if p, pErr := biz.ParseDurableCheckpointPayload(cp.PayloadJSON); pErr == nil {
				userContent = firstNonEmptyString(userContent, p.UserContent)
				dialogMode = firstNonEmptyString(dialogMode, p.DialogMode)
				provider = firstNonEmptyString(provider, p.Provider)
				model = firstNonEmptyString(model, p.Model)
				runtimeRunID = firstNonEmptyString(runtimeRunID, p.RuntimeRunID)
				agentID = firstNonEmptyString(agentID, p.AgentID)
			}
		}
	}
	if agentID == "" {
		agentID = run.AgentID
	}
	return
}

// applyDurableTransition marks the run as durable, cancels the runtime runner, and notifies escalation.
// Returns false when the phase CAS fails (run concurrently finished/cancelled elsewhere).
func (l *chatSessionRunLifecycle) applyDurableTransition(
	ctx context.Context, sessionID, sessionRunID string, run biz.SessionRun, cp biz.SessionRunCheckpoint,
	reason sessstatus.SessionStatusReason,
) bool {
	ok, err := l.sessionRuns.TransitionPhase(ctx, sessionRunID, biz.PhaseEventUserEscalate)
	if err != nil || !ok {
		l.lg.Warn("session run transition to durable failed",
			loggateway.StepID(flowStepRunEscalate),
			loggateway.Str("session_run_id", sessionRunID),
			loggateway.Bool("cas_ok", ok),
			loggateway.Err(err),
		)
		return false
	}
	stopped, runID := l.runs.Cancel(sessionID, durableEscalateCancelReason)
	if stopped {
		// Keep durable_escalate in ErrMsg — FinishSessionRunLifecycle must
		// see the handoff reason. Passing "" here previously wiped it and
		// let finishCancelledRun race TransitionPhase(interactive→durable)
		// into a cancelled row with an orphan checkpoint (live44 2026-10-29).
		if err := l.runStatus.SetRunStatus(ctx, sessionID, runID, biz.SessionRunPhaseCancelled, durableEscalateCancelReason); err != nil {
			l.lg.Warn("set run status failed on durable escalate cancel",
				loggateway.StepID(flowStepRunEscalate),
				loggateway.Str("session_id", sessionID),
				loggateway.Str("run_id", runID),
				loggateway.Err(err))
		}
	}
	l.sessionState.TransitionStatus(ctx, sessionID, sessstatus.SessionStatusInterrupted, reason)
	run.CheckpointID = cp.ID
	if l.escalation != nil {
		if err := l.escalation.NotifyDurableEscalated(ctx, run); err != nil {
			l.lg.Warn("durable escalation notify failed",
				loggateway.StepID(flowStepRunEscalate),
				loggateway.Str("session_run_id", sessionRunID),
				loggateway.Err(err),
			)
		}
	}
	return true
}

// CompleteHeldSessionRun 在澄清挂起解除（卡片作答/自由回复）时收尾挂起的
// interactive session_run。
//
// 背景（live44 2026-10-29 十轮复测 P1）：挂起 turn 的 Finish 按 G2 设计把
// session_runs 行保持 interactive（等待用户作答），但 runner 已随 turn 收尾
// 关闭、框架队列不复存在；续跑 turn 的 Begin 撞 StartInteractive 并发守卫后，
// G2 收养路径（adoptAwaitingRun）依赖的进程内 awaiting_user 标记已被
// RunRegistry.Finish 在挂起 turn teardown 时清除（续跑 turn 的 early-ack
// SetRunStatus(running) 也会在 Begin 前覆盖它）→ 收养永不命中 → fail-closed
// CONFLICT → 用户答复从未落库（静默丢失）。
//
// 问答回合在澄清解除时已闭环，此处把挂起行收尾为 completed（终态幂等），
// 续跑 turn 开新 run。runner 仍在跑（HITL-await 等在跑挂起）或行为 durable
// 时跳过——那些行各有自己的收尾路径。
func (l *chatSessionRunLifecycle) CompleteHeldSessionRun(ctx context.Context, sessionID string) {
	if l == nil || l.sessionRuns == nil {
		return
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}
	// runner 仍在跑的行由在跑 turn 自身的 Finish 收尾，禁止代收尾。
	if l.runs != nil && l.runs.HasActive(sessionID) {
		return
	}
	run, err := l.sessionRuns.GetActiveForSession(ctx, sessionID)
	if err != nil || run.ID == "" || run.Phase != biz.SessionRunPhaseInteractive {
		return
	}
	if err := l.sessionRuns.Complete(ctx, run.ID); err != nil {
		l.lg.Warn("complete held session run failed",
			loggateway.StepID("chat.session_run_complete_held"),
			loggateway.SessionID(sessionID),
			loggateway.Str("session_run_id", run.ID),
			loggateway.Err(err),
		)
		return
	}
	l.lg.Info("澄清挂起 run 已收尾，续跑 turn 将开新 run",
		loggateway.StepID("chat.session_run_complete_held"),
		loggateway.SessionID(sessionID),
		loggateway.Str("session_run_id", run.ID),
	)
}

// adoptAwaitingRun re-adopts the still-interactive session run of a
// clarification/HITL-suspended session when the resumed turn starts a new
// lifecycle. Returns ok=false when no awaiting run exists (genuine conflicts
// still fail closed).
func (l *chatSessionRunLifecycle) adoptAwaitingRun(ctx context.Context, sessionID string) (biz.SessionRun, bool) {
	if l == nil || l.sessionRuns == nil || l.runs == nil {
		return biz.SessionRun{}, false
	}
	entry, ok := l.runs.GetStatus(sessionID)
	if !ok || !strings.EqualFold(strings.TrimSpace(entry.Status), string(biz.RunStateAwaitingUser)) {
		return biz.SessionRun{}, false
	}
	run, err := l.sessionRuns.GetActiveForSession(ctx, sessionID)
	if err != nil || run.ID == "" || run.Phase != biz.SessionRunPhaseInteractive {
		return biz.SessionRun{}, false
	}
	l.lg.Info("adopted awaiting session run for resumed turn",
		loggateway.StepID("chat.session_run_adopt"),
		loggateway.Str("session_id", sessionID),
		loggateway.Str("session_run_id", run.ID),
	)
	return run, true
}

// FinishSessionRunLifecycle ends a session run and cleans up the binding.
func (l *chatSessionRunLifecycle) FinishSessionRunLifecycle(ctx context.Context, sessionID, sessionRunID string, turnErr error) {
	if l == nil || l.sessionRuns == nil || sessionRunID == "" {
		return
	}
	awaitingUser := false
	durableHandoff := false
	if l.runs != nil {
		if entry, ok := l.runs.GetStatus(sessionID); ok {
			if strings.EqualFold(strings.TrimSpace(entry.Status), string(biz.RunStateAwaitingUser)) {
				awaitingUser = true
			}
			if entry.Status == biz.SessionRunPhaseCancelled && isDurableEscalateReason(entry.ErrMsg) {
				durableHandoff = true
			}
		}
	}
	l.runStatus.DeleteBinding(sessionID)
	// Durable handoff owns phase CAS (interactive→durable). Finish must not
	// Complete/Fail/Cancel the row while the escalate path is in flight —
	// otherwise a checkpointed interactive row becomes cancelled/failed and
	// the durable worker never resumes it.
	if durableHandoff {
		return
	}
	// N1 取消感知必须在 Detach 前判定（session-eval-20260827 S10）：Detach
	// 用 context.WithoutCancel 剥离取消信号，之后 ctx.Err() 恒 nil。
	wasCancelled := l.finishRunWasCancelled(ctx, sessionID, turnErr)
	// run 终态迁移是计费/恢复语义的一部分：客户端断连时仍须落库，
	// 否则 run 永远停在 running，被判为中断（P1，2026-08-20）。
	ctx, cancel := appctx.Detach(ctx)
	defer cancel()
	// 取消 run 的行 phase 必须落 cancelled，与 turns_v2/API 三方一致——
	// 否则取消被下方 Complete/Fail 记成 completed/failed，成功率统计虚高、
	// 异常扫描漏网（C5-①）。
	if wasCancelled {
		l.finishCancelledRun(ctx, sessionID, sessionRunID)
		return
	}
	if awaitingUser {
		// G2：澄清/HITL 挂起时 session_runs 保持 interactive，禁止落 completed。
		return
	}
	cur, getErr := l.sessionRuns.Get(ctx, sessionRunID)
	// 终态幂等：行已被并发路径（取消落库/durable worker/孤儿清扫）写终态时
	// 不覆写、不打 Error 日志——终态竞态是预期结局，原 Error 日志属误导。
	if getErr == nil && biz.IsSessionRunPhaseTerminal(biz.ParseSessionRunPhase(cur.Phase)) {
		return
	}
	if turnErr != nil {
		if err := l.sessionRuns.Fail(ctx, sessionRunID, turnErr.Error()); err != nil {
			l.lg.Error("session run fail transition failed",
				loggateway.StepID("chat.session_run_fail"),
				loggateway.Str("session_run_id", sessionRunID),
				loggateway.Err(err))
		}
		return
	}
	if getErr == nil && cur.Phase == biz.SessionRunPhaseDurable {
		return
	}
	if err := l.sessionRuns.Complete(ctx, sessionRunID); err != nil {
		l.lg.Error("session run complete transition failed",
			loggateway.StepID("chat.session_run_complete"),
			loggateway.Str("session_run_id", sessionRunID),
			loggateway.Err(err))
	}
}

// durableEscalateCancelReason is the RunRegistry ErrMsg written when shutdown
// / user escalate hands an interactive run to the durable worker.
const durableEscalateCancelReason = "durable_escalate"

// finishRunWasCancelled 判定 run 是否应按用户取消落库（N1）。与 C-10
// runWasCancelled 同源三信号：runtime 注册表 cancelled 状态、turnErr 的
// context.Canceled、原始 ctx 的取消信号（含 cause）。
// durable_escalate 交棒信号显式排除——否则 Finish 与 TransitionPhase→durable
// 竞态会把行写成 cancelled，检查点变孤儿、worker 永不续跑。
func (l *chatSessionRunLifecycle) finishRunWasCancelled(ctx context.Context, sessionID string, turnErr error) bool {
	if l.runs != nil {
		if entry, ok := l.runs.GetStatus(sessionID); ok && entry.Status == biz.SessionRunPhaseCancelled {
			if isDurableEscalateReason(entry.ErrMsg) {
				return false
			}
			return true
		}
	}
	if turnErr != nil && errors.Is(turnErr, context.Canceled) {
		return true
	}
	if ctx == nil {
		return false
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return true
	}
	if cause := context.Cause(ctx); cause != nil && errors.Is(cause, context.Canceled) {
		return true
	}
	return false
}

func isDurableEscalateReason(reason string) bool {
	return strings.EqualFold(strings.TrimSpace(reason), durableEscalateCancelReason)
}

// finishCancelledRun 将取消 run 的行 phase 迁移为 cancelled（状态机校验
// interactive→cancelled）。行已被并发路径写终态时尊重既有终态，不覆写
// （CAS 语义：首个终态写入胜出）。
//
// durable 行必须跳过：durable 升级路径（applyDurableTransition）自身会
// runs.Cancel + SetRunStatus(cancelled) 作为「交棒给 durable worker」的
// 信号——若此处把 durable 行迁 cancelled，长效任务将永不被 resume。取消
// durable run 另有专用路径，不经过 Finish。
func (l *chatSessionRunLifecycle) finishCancelledRun(ctx context.Context, sessionID, sessionRunID string) {
	cur, err := l.sessionRuns.Get(ctx, sessionRunID)
	if err != nil {
		l.lg.Warn("cancelled run finish: get session run failed",
			loggateway.StepID("chat.session_run_cancel"),
			loggateway.Str("session_run_id", sessionRunID),
			loggateway.Err(err))
		return
	}
	phase := biz.ParseSessionRunPhase(cur.Phase)
	if biz.IsSessionRunPhaseTerminal(phase) || phase == biz.PhaseDurable {
		return
	}
	// Checkpoint without durable phase means escalate won the Create but
	// Finish is about to stamp cancelled — refuse and leave the row for
	// escalate's TransitionPhase (or startup repair).
	if strings.TrimSpace(cur.CheckpointID) != "" {
		l.lg.Warn("cancelled run finish: skip cancel — durable checkpoint present",
			loggateway.StepID("chat.session_run_cancel"),
			loggateway.Str("session_run_id", sessionRunID),
			loggateway.Str("checkpoint_id", cur.CheckpointID),
		)
		return
	}
	if _, err := l.sessionRuns.TransitionPhase(ctx, sessionRunID, biz.PhaseEventCancel); err != nil {
		// Warn 而非 Error：runtime 状态与 turns_v2 已落 cancelled，行滞留
		// interactive 会由孤儿清扫（MarkOrphanedRunsCancelled）兜底自愈。
		l.lg.Warn("cancelled run finish: cancel transition failed",
			loggateway.StepID("chat.session_run_cancel"),
			loggateway.Str("session_id", sessionID),
			loggateway.Str("session_run_id", sessionRunID),
			loggateway.Err(err))
	}
}
