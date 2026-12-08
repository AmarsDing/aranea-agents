package service

import (
	"context"
	"strings"

	"aranea-agents/internal/biz"
	sessstatus "aranea-agents/internal/biz/session"
	"aranea-agents/pkg/loggateway"
)

// shutdownEscalateBatchLimit caps how many interactive runs are escalated to
// durable during a single shutdown. In practice a single-process server hosts
// a handful of active runs; the cap is a defensive bound.
const shutdownEscalateBatchLimit = 64

// EscalateAllActiveToDurable escalates every interactive SessionRun to durable
// mode during server shutdown (L2 crash protection, 2026-07-22).
//
// For each active run it writes a durable checkpoint (Postgres-backed
// SessionRunCheckpoint), transitions the phase to durable, and cancels the
// in-process runner. After restart, SessionRunDurableWorker picks up the
// durable runs and resumes them automatically — the user reopens the app to
// find the task already continuing.
//
// Best-effort: per-run failures are logged and skipped so one bad run does not
// block the shutdown path. Returns the number of runs successfully escalated.
func (s *ChatService) EscalateAllActiveToDurable(ctx context.Context) int {
	if s == nil || s.orch == nil || s.orch.chJobs().SessionRuns == nil {
		return 0
	}
	runs, err := s.orch.chJobs().SessionRuns.ListByPhase(ctx, biz.PhaseInteractive, shutdownEscalateBatchLimit)
	if err != nil {
		s.lg.Warn("shutdown durable escalate: list interactive runs failed",
			loggateway.StepID("chat.durable_escalate_all"),
			loggateway.Err(err))
		return 0
	}
	escalated := 0
	for _, run := range runs {
		if run.ID == "" || run.SessionID == "" {
			continue
		}
		// 处于 awaiting_confirmation（澄清/审批挂起）的会话并无在跑 runner，
		// 停机时应收尾挂起 run 而非升级为 durable，防止重启后永久卡死 SESSION_RUN/CONFLICT。
		if sessions := s.orch.td().Sessions; sessions != nil {
			if sess, sErr := sessions.Get(ctx, run.SessionID); sErr == nil &&
				strings.EqualFold(strings.TrimSpace(sess.Status), string(sessstatus.SessionStatusAwaitingConfirmation)) {
				s.orch.completeHeldSessionRun(ctx, run.SessionID)
				continue
			}
		}
		// Only count runs whose durable transition actually applied (review #7):
		// a silent no-op (run already finished, checkpoint write failed, CAS
		// lost) must not inflate the shutdown metric.
		if s.orch.sessionRunLC().EscalateToDurableOnShutdown(ctx, run.SessionID, run.ID) {
			escalated++
		}
	}
	if escalated > 0 {
		s.lg.Info("shutdown durable escalate: interactive runs escalated",
			loggateway.StepID("chat.durable_escalate_all"),
			loggateway.Int("count", escalated))
	}
	return escalated
}
