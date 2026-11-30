package team

import (
	"context"
	"fmt"
	"strings"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/decision"
	"aranea-agents/internal/sandbox"
	"aranea-agents/pkg/loggateway"

	"github.com/google/uuid"
)

// 83-长时运行韧性：TeamRun 崩溃续跑（checkpoint-based crash resume）。
// 本文件集中 RecoverSessions / tryResumeOrphanedRun 与 startupResumed marker
// 查询，从 team_graph_run_coordinator.go 拆出（AS-COG-01 行数纪律）。

// SetCrashResumeEnabled toggles checkpoint-based crash resume for orphaned
// running team runs (83). Wired from TEAM_RUN_CRASH_RESUME_DISABLED at startup.
func (c *TeamGraphRunCoordinator) SetCrashResumeEnabled(enabled bool) {
	if c == nil {
		return
	}
	c.crashResumeEnabled = enabled
}

// WasStartupResumed implements biz.TeamRunStartupResumeMarker：报告 run 是否在
// 本次启动对账中已从 checkpoint 成功续跑（team 级判死据此跳过）。
func (c *TeamGraphRunCoordinator) WasStartupResumed(runID string) bool {
	if c == nil {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	_, ok := c.startupResumed[strings.TrimSpace(runID)]
	return ok
}

// RecoverSessions rebuilds in-memory sessions from DB after process restart (BL-04b).
// Waiting_human sessions are re-registered so that HITL task completion can resume them.
// Running sessions (83-长时运行韧性)：默认逐个尝试从 graph checkpoint 崩溃续跑
// （RecoverOrphanedExecution 安全闸：无 checkpoint / 定义 hash 变更拒绝），成功则
// 重建 watch 并记入 startupResumed（team 级判死跳过）；失败回退 finalizeTeamRun
// (failed)。开关关闭或恢复路径外的残留 running 行由 MarkOrphanedSessionsTerminal
// 后置兜底清理（旧行为）。
func (c *TeamGraphRunCoordinator) RecoverSessions(ctx context.Context) {
	if c == nil || c.sessionRepo == nil {
		return
	}
	active, err := c.sessionRepo.ListActiveSessions(ctx)
	if err != nil {
		c.lg.Warn("RecoverSessions: ListActiveSessions failed",
			loggateway.StepID("team.session.recover_fail"),
			loggateway.Err(err))
		return
	}
	recovered := 0
	resumed := 0
	orphaned := make([]string, 0, len(active))
	for _, dbSess := range active {
		if dbSess.Status == biz.TeamRunStatusRunning {
			// 开关关闭时走旧判死路径（下方 MarkOrphanedSessionsTerminal 兜底）。
			if c.crashResumeEnabled && c.graphs != nil {
				if c.tryResumeOrphanedRun(ctx, dbSess) {
					resumed++
					continue
				}
			}
			orphaned = append(orphaned, dbSess.ExecID)
			continue
		}
		sess := c.restoreSession(dbSess)
		if _, err := c.resumeContext(ctx, sess); err != nil {
			reason := fmt.Sprintf("workspace restore failed: %v", err)
			c.lg.Warn("RecoverSessions: shared workspace restore failed, finalize as failed",
				loggateway.StepID("team.session.recover_fail"),
				loggateway.Str("exec_id", dbSess.ExecID),
				loggateway.Err(err))
			c.finalizeTeamRun(ctx, sess, true, reason)
			c.emitRecoveryAudit(ctx, sess, false, reason)
			continue
		}
		c.mu.Lock()
		c.sessions[dbSess.ExecID] = sess
		c.mu.Unlock()
		if dbSess.Status == biz.TeamRunStatusWaitingHuman {
			c.startCompletionWatch(ctx, sess)
		}
		recovered++
	}
	// 仅清理本次启动快照中未成功接管的 running 行，避免误杀已续跑会话
	// 或恢复期间新注册的执行。
	cancelled, err := c.sessionRepo.MarkOrphanedSessionsTerminal(ctx, orphaned)
	if err != nil {
		c.lg.Warn("RecoverSessions: MarkOrphanedSessionsTerminal failed",
			loggateway.StepID("team.session.recover_fail"),
			loggateway.Err(err))
	}
	if cancelled > 0 {
		c.lg.Warn("RecoverSessions: cancelled orphaned running sessions",
			loggateway.StepID("team.session.orphan_cancelled"), // 原 step_id 保留
			loggateway.Int("count", cancelled))
	}
	if recovered > 0 || resumed > 0 {
		c.lg.Warn("RecoverSessions: recovered sessions from DB",
			loggateway.StepID("team.session.recovered"),
			loggateway.Int("recovered", recovered),
			loggateway.Int("crash_resumed", resumed))
	}
}

// tryResumeOrphanedRun 尝试从 checkpoint 续跑一个孤儿 running 会话（83-长时运行
// 韧性）。成功：重建内存会话 + watch + startupResumed 记忆，返回 true；失败：
// finalizeTeamRun(failed)（幂等收敛 graph_executions + 删除会话行），返回 false。
func (c *TeamGraphRunCoordinator) tryResumeOrphanedRun(ctx context.Context, dbSess biz.TeamGraphSession) bool {
	sess := c.restoreSession(dbSess)
	// 79-runtime-governance 同款重注（team_resume.go:43-48）：恢复执行的成员闸
	// 事件 run 归属 + 沙箱创建预算 run 口径，否则随原执行终结丢失。
	resumeCtx, ctxErr := c.resumeContext(ctx, sess)
	if ctxErr != nil {
		reason := fmt.Sprintf("crash resume failed: %v", ctxErr)
		c.lg.Warn("RecoverSessions: shared workspace restore failed, finalize as failed",
			loggateway.StepID("team.session.crash_resume_fail"),
			loggateway.Str("exec_id", dbSess.ExecID), loggateway.Err(ctxErr))
		c.finalizeTeamRun(ctx, sess, true, reason)
		c.emitRecoveryAudit(ctx, sess, false, reason)
		return false
	}
	resumeCtx = decision.WithGateRunID(resumeCtx, dbSess.TeamRunID)
	resumeCtx = decision.WithGateSessionID(resumeCtx, dbSess.SessionID)
	resumeCtx = sandbox.WithRunID(resumeCtx, dbSess.TeamRunID)
	if _, err := c.graphs.RecoverOrphanedExecution(resumeCtx, dbSess.ExecID); err != nil {
		reason := fmt.Sprintf("crash resume failed: %v", err)
		c.lg.Warn("RecoverSessions: crash resume failed, finalize as failed",
			loggateway.StepID("team.session.crash_resume_fail"),
			loggateway.Str("exec_id", dbSess.ExecID),
			loggateway.Str("team_run_id", dbSess.TeamRunID),
			loggateway.Err(err))
		c.finalizeTeamRun(ctx, sess, true, reason)
		c.emitRecoveryAudit(ctx, sess, false, reason)
		return false
	}
	c.mu.Lock()
	c.sessions[dbSess.ExecID] = sess
	c.startupResumed[strings.TrimSpace(dbSess.TeamRunID)] = struct{}{}
	c.mu.Unlock()
	// 续跑成功视同新活动：防止 lastActivityAt 沿用崩溃前时间被 stale 对账误杀。
	c.touchSessionActivity(dbSess.ExecID)
	c.startCompletionWatch(ctx, sess)
	c.lg.Info("RecoverSessions: resumed orphaned running session from checkpoint",
		loggateway.StepID("team.session.crash_resumed"),
		loggateway.Str("exec_id", dbSess.ExecID),
		loggateway.Str("team_run_id", dbSess.TeamRunID))
	c.emitRecoveryAudit(ctx, sess, true, "resumed from graph checkpoint after process restart")
	return true
}

// SetRecoveryAudit 注入恢复审计通道（83 §4.1）：用户可见 flowlog + 决策
// collector。wire 装配（ProvideFlowLogWriter / provideDecisionCollector）。
func (c *TeamGraphRunCoordinator) SetRecoveryAudit(flowLog biz.FlowLogWriter, decisions decision.Collector) {
	if c == nil {
		return
	}
	c.flowLog = flowLog
	c.decisions = decisions
}

// emitRecoveryAudit 崩溃续跑审计双写（83 §4.1，对齐 emitResumeDecision 范式）：
// decision_records（CategorySystemGuard，actor=system:crash_recovery）+ flowlog
// （team.run.crash_resume / team.run.crash_resume_fail）。启动对账 ctx 无 turn
// TraceEmitter，flowlog 走 coordinator 持有的 biz.FlowLogWriter 端口；两侧
// nil-safe（未注入仅进程日志，collector nil 记 collector_nil 告警日志）。
func (c *TeamGraphRunCoordinator) emitRecoveryAudit(ctx context.Context, sess *teamGraphRunSession, resumed bool, reason string) {
	if c == nil || sess == nil {
		return
	}
	outcome := "resumed"
	if !resumed {
		outcome = "failed"
	}
	runID, sessionID, execID := sess.teamRunID, sess.sessionID, sess.execID
	if c.decisions != nil {
		c.decisions.Emit(ctx, decision.Record{
			DecisionKey: uuid.NewString(),
			Category:    decision.CategorySystemGuard,
			Scenario:    "团队运行崩溃续跑",
			Reasoning:   reason,
			Outcome:     outcome,
			ActorType:   decision.ActorSystem,
			ActorKey:    "system:crash_recovery",
			SourceRef:   decision.SourceRef{RunID: runID, SessionID: sessionID},
			Metadata:    map[string]any{"run_id": runID, "session_id": sessionID, "graph_execution_id": execID},
		})
	} else {
		c.lg.Warn("recovery audit: decision collector is nil, record skipped",
			loggateway.StepID("system.gate.collector_nil"),
			loggateway.Str("trigger", "crash_recovery"),
			loggateway.Str("run_id", runID))
	}
	if c.flowLog == nil {
		return
	}
	if resumed {
		c.flowLog.LogFlowDone(ctx, sessionID, "team.run.crash_resume", "服务器重启后从检查点恢复运行",
			biz.LogPair{Key: "run_id", Value: runID},
			biz.LogPair{Key: "graph_execution_id", Value: execID})
		return
	}
	c.flowLog.LogFlowError(ctx, sessionID, "team.run.crash_resume_fail", "崩溃续跑失败，运行已终结",
		biz.LogPair{Key: "run_id", Value: runID},
		biz.LogPair{Key: "graph_execution_id", Value: execID},
		biz.LogPair{Key: "reason", Value: reason})
}
