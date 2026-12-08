package runtime

import (
	"context"
	"errors"
	"sync"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/runtime/lifecycle"
	"aranea-agents/pkg/loggateway"

	trpcmodel "trpc.group/trpc-go/trpc-agent-go/model"
	trpcrunner "trpc.group/trpc-go/trpc-agent-go/runner"
)

// RunStatusEntry holds the lifecycle state of a single runtime run.
type RunStatusEntry struct {
	RunID     string
	Status    string // idle | pending | running | awaiting_user | completed | failed | cancelled
	ErrMsg    string
	UpdatedAt time.Time
}

type activeRun struct {
	runID       string
	runner      trpcrunner.Runner
	cancel      context.CancelFunc
	placeholder bool
	// cancelling is set true by Cancel after invoking the cancel func.
	// The entry is NOT deleted immediately so that HasActive continues
	// to block new turns until the old Runner's defer calls Finish.
	// A subsequent Cancel on a cancelling entry force-deletes it as a
	// safety valve for stuck Runners.
	// P1-01 fix: previously Cancel deleted the entry immediately, allowing
	// a new turn to start before the old Runner had drained/exited.
	cancelling bool
	// cancelIntent records a Cancel that arrived while the slot was a
	// placeholder / runner-less (M3, 2026-10-18): previously the intent was
	// dropped and a runner landing in the upgrade window right after became
	// a zombie. StoreRunner/StoreCancelable propagate the flag and apply the
	// cancellation to the freshly stored runner immediately.
	cancelIntent bool
}

// cancelMap wraps sync.Map for context.CancelFunc storage.
type cancelMap struct {
	m sync.Map
}

func (c *cancelMap) load(key string) (context.CancelFunc, bool) {
	v, ok := c.m.Load(key)
	if !ok {
		return nil, false
	}
	cf, ok := v.(context.CancelFunc)
	return cf, ok
}

func (c *cancelMap) store(key string, val context.CancelFunc) { c.m.Store(key, val) }
func (c *cancelMap) loadAndDelete(key string) (context.CancelFunc, bool) {
	v, ok := c.m.LoadAndDelete(key)
	if !ok {
		return nil, false
	}
	cf, ok := v.(context.CancelFunc)
	return cf, ok
}
func (c *cancelMap) delete(key string) { c.m.Delete(key) }

// statusMap wraps sync.Map for *RunStatusEntry storage.
type statusMap struct {
	m sync.Map
}

func (s *statusMap) load(key string) (*RunStatusEntry, bool) {
	v, ok := s.m.Load(key)
	if !ok {
		return nil, false
	}
	e, ok := v.(*RunStatusEntry)
	return e, ok
}

func (s *statusMap) store(key string, val *RunStatusEntry) { s.m.Store(key, val) }
func (s *statusMap) delete(key string)                     { s.m.Delete(key) }

// TerminalStatusTTL 是终态 run status 在 Finish 后仍可被 run-status 轮询
// 查询到的保留窗口（R4-Q2：run 完成即删导致轮询客户端 404 空转超时）。
// 过期后由 GetStatus 惰性清除。
const TerminalStatusTTL = 10 * time.Minute

// PausedStatusTTL 是 paused 生命周期持有的保留窗口（V 桶 minor：B1 修复后
// paused 条目永不过期，长跑进程内存随暂停会话数单调增长）。过期由 GetStatus
// 惰性清除；过期后 ResumeSession 走 S-3 的会话状态水合回退，语义不破。
const PausedStatusTTL = 24 * time.Hour

// RunRegistry owns per-session runtime state shared by chat, websocket, team,
// cron, channel, and gateway ingress.
//
// trpc runner request_id is the session_id (see trpcagent.WithRequestID in chat/team turns).
//
// A1: activeRuns uses lifecycle.ManagedMap (ttl=0, terminal-state cleanup via
// Finish) instead of a hand-rolled sync.Map+mutex wrapper. The ManagedMap's
// built-in UpdateOrStore provides the same TOCTOU protection as the previous
// updateOrStore, without the bespoke mutex.
type RunRegistry struct {
	activeRuns     *lifecycle.ManagedMap[string, activeRun]
	pendingCancels cancelMap
	runStatuses    statusMap
	lg             loggateway.Logger
	cancelMu       sync.Mutex // serializes Cancel/Finish to prevent double-close races
	// steerTrack: sessionID → *steerTracker。trpc 出库（2026-11-03）：fork 的
	// UnconsumedQueuedUserMessagesHandler 补丁移除后的应用层对账——
	// EnqueueUserMessage 成功即记账，stream 消费端嗅探到框架 steer 消费事件
	// 经 MarkSteerConsumed 核销，turn 收尾 defer 在 runner.Close 后
	// DrainUnconsumedSteer 取回未消费内容回 pending 队列（对齐 fork 在 run
	// 全部退出路径 deliver 的语义）。条目在 Drain 时删除，无泄漏。
	steerTrack sync.Map
}

// steerTracker 记录单会话已投进框架 run 队列、尚未观察到消费的 steer 内容。
type steerTracker struct {
	mu       sync.Mutex
	contents []string
}

func NewRunRegistry() *RunRegistry {
	return &RunRegistry{
		activeRuns: lifecycle.NewManagedMap[string, activeRun](0),
	}
}

// WithLogger sets the logger for the registry. Returns the same registry for chaining.
func (r *RunRegistry) WithLogger(lg loggateway.Logger) *RunRegistry {
	if r != nil {
		r.lg = lg.With(loggateway.Domain("run_registry"))
	}
	return r
}

func (r *RunRegistry) HasActive(sessionID string) bool {
	if r == nil {
		return false
	}
	_, ok := r.activeRuns.Load(sessionID)
	return ok
}

func (r *RunRegistry) StorePlaceholder(sessionID string) {
	if r == nil {
		return
	}
	r.activeRuns.Store(sessionID, activeRun{placeholder: true})
}

// StorePlaceholderIfVacant 仅在槽位为空时原子的登记占位（P0 FR-4 durable
// resume claim 窗口）。并发 turn 抢先占槽时返回 false 且绝不触碰既有
// 条目——裸 Store 会冲掉真实条目的 cancel 函数（M3 取消语义）。占位本身
// 不携 runID；resume turn 在会话锁内经 StoreCancelable 原地升级采用。
// registry 为 nil 时返回 true（退化接线下无可保护槽位，呼叫方照常继续）。
func (r *RunRegistry) StorePlaceholderIfVacant(sessionID string) bool {
	if r == nil {
		return true
	}
	stored := false
	r.activeRuns.UpdateOrStore(sessionID, func(existing activeRun, ok bool) activeRun {
		if ok {
			return existing
		}
		stored = true
		return activeRun{placeholder: true}
	})
	return stored
}

// IsPlaceholderOnly 报告槽位是否仍为未触碰的占位（无 runner/cancel/runID）。
// 供 FR-4 采用判定：仅当占位未被升级时，携 DurableResume 标记的 turn 才可
// 在锁内继续走向 StoreCancelable 采用，其余 turn 按 HasActive 拒绝。
func (r *RunRegistry) IsPlaceholderOnly(sessionID string) bool {
	if r == nil {
		return false
	}
	run, ok := r.activeRuns.Load(sessionID)
	return ok && run.placeholder && run.runner == nil && run.cancel == nil && run.runID == ""
}

// FinishPlaceholder 仅在槽位仍是未触碰占位时移除（CAS）。resume goroutine
// 退出时用于清理未被采用的占位；已被真实 turn 采用的条目（含 runID/cancel）
// 谓词失配不删，由该 turn 自身收尾 defer 负责。
func (r *RunRegistry) FinishPlaceholder(sessionID string) {
	if r == nil {
		return
	}
	r.activeRuns.DeleteIf(sessionID, func(existing activeRun) bool {
		return existing.placeholder && existing.runner == nil && existing.cancel == nil && existing.runID == ""
	})
}

func (r *RunRegistry) StoreRunner(sessionID, runID string, runner trpcrunner.Runner) {
	if r == nil {
		return
	}
	// A1: use ManagedMap.UpdateOrStore for atomic load-modify-store. Previously
	// load+store was non-atomic: a concurrent StoreCancelable could
	// overwrite the runner reference, or a concurrent StoreRunner could
	// lose the cancel func.
	intent := false
	r.activeRuns.UpdateOrStore(sessionID, func(existing activeRun, ok bool) activeRun {
		ar := activeRun{runID: runID, runner: runner}
		if ok {
			ar.cancel = existing.cancel
			if ar.runID == "" {
				ar.runID = existing.runID
			}
			// M3: a Cancel recorded its intent while this slot was a
			// placeholder — capture it and apply the cancellation below,
			// outside the shard lock.
			if existing.cancelIntent {
				intent = true
			}
		}
		return ar
	})
	if intent {
		r.applyRecordedCancelIntent(sessionID, runID)
	}
}

func (r *RunRegistry) StoreCancelable(sessionID, runID string, cancel context.CancelFunc) {
	if r == nil {
		return
	}
	// A1: use ManagedMap.UpdateOrStore for atomic load-modify-store. Previously
	// load+store was non-atomic: a concurrent StoreRunner could
	// overwrite the cancel func, or a concurrent StoreCancelable could
	// lose the runner reference.
	intent := false
	r.activeRuns.UpdateOrStore(sessionID, func(existing activeRun, ok bool) activeRun {
		ar := activeRun{runID: runID, cancel: cancel}
		if ok {
			ar.runner = existing.runner
			if ar.runID == "" {
				ar.runID = existing.runID
			}
			if existing.cancelIntent {
				intent = true
			}
		}
		return ar
	})
	if intent {
		r.applyRecordedCancelIntent(sessionID, runID)
	}
}

// applyRecordedCancelIntent cancels the run that just landed on a slot a
// previous Cancel (placeholder window) had marked with cancelIntent (M3).
// Mirrors Cancel's paths 1/3/4 in priority order.
func (r *RunRegistry) applyRecordedCancelIntent(sessionID, runID string) {
	run, ok := r.activeRuns.Load(sessionID)
	if !ok || run.runID != runID {
		return
	}
	cancelled := false
	switch {
	case run.cancel != nil:
		run.cancel()
		cancelled = true
	case run.runner != nil:
		if mr, ok := run.runner.(trpcrunner.ManagedRunner); ok {
			cancelled = mr.Cancel(sessionID)
		}
		if !cancelled {
			if err := run.runner.Close(); err != nil && r.lg != nil {
				r.lg.Warn("runner close error applying recorded cancel intent",
					loggateway.SessionID(sessionID), loggateway.Err(err))
			}
			cancelled = true
		}
	}
	if !cancelled {
		return
	}
	// Consistent with Cancel paths 1/3: keep the entry as "cancelling" so
	// HasActive blocks new turns until the runner's defer calls Finish.
	r.activeRuns.UpdateOrStore(sessionID, func(existing activeRun, ok bool) activeRun {
		if !ok || existing.runID != runID {
			return existing
		}
		existing.cancelling = true
		return existing
	})
}

func (r *RunRegistry) Finish(sessionID, runID string) {
	if r == nil {
		return
	}
	r.cancelMu.Lock()
	defer r.cancelMu.Unlock()

	// C-09: CAS delete — only remove the entry when runID matches (or runID
	// is empty for backward-compat "delete any"). Prevents a stale Finish
	// from wiping a newer run after Cancel → force-Cancel → StoreRunner.
	deleted := r.activeRuns.DeleteIf(sessionID, func(existing activeRun) bool {
		if runID == "" {
			return true
		}
		return existing.runID == "" || existing.runID == runID
	})
	if !deleted {
		if _, ok := r.activeRuns.Load(sessionID); ok {
			// Stale Finish: a newer run occupies the slot — leave it alone.
			if r.lg != nil {
				r.lg.Debug("stale Finish skipped", loggateway.SessionID(sessionID), loggateway.Str("run_id", runID))
			}
			return
		}
	}
	// R4-Q2: terminal statuses are KEPT for TerminalStatusTTL so run-status
	// polling can observe the terminal state instead of getting 404. Non-terminal
	// entries at Finish time (abnormal path) are dropped immediately. Expired
	// terminal entries are lazily removed by GetStatus.
	// E2E-B1: two non-terminal survivors. (1) A "paused" entry must outlive the
	// cancelled runner's deferred Finish — PauseSession cancels the active run
	// and then re-marks the session paused, so teardown arrives AFTER the paused
	// marker and used to wipe it, leaving ResumeSession's registry gate
	// conflicted (409) forever. (2) An entry tagged with a different runID
	// belongs to a newer run lifecycle; a stale Finish must not wipe it either.
	if entry, ok := r.runStatuses.load(sessionID); ok {
		switch {
		case IsRunStatusTerminal(entry.Status):
			// keep for the polling window
		case entry.Status == RunStatusPaused || entry.Status == string(biz.RunStateAwaitingUser):
			// keep: lifecycle hold (paused / awaiting_user) survives teardown of the run that entered it
		case runID != "" && entry.RunID != "" && entry.RunID != runID:
			// keep: belongs to a newer run than the one finishing
		default:
			r.runStatuses.delete(sessionID)
		}
	}
	r.pendingCancels.delete(sessionID)
}

func (r *RunRegistry) SetPendingCancel(sessionID string, cancel context.CancelFunc) {
	if r == nil || cancel == nil {
		return
	}
	r.pendingCancels.store(sessionID, cancel)
}

func (r *RunRegistry) ClearPendingCancel(sessionID string) {
	if r == nil {
		return
	}
	r.pendingCancels.delete(sessionID)
}

func (r *RunRegistry) Cancel(sessionID, reason string) (bool, string) {
	if r == nil {
		return false, ""
	}
	r.cancelMu.Lock()
	defer r.cancelMu.Unlock()

	// Drain pending cancel func (if any) before touching the active run.
	if cancelFn, ok := r.pendingCancels.loadAndDelete(sessionID); ok {
		cancelFn()
	}

	// Load the run; if already gone (finished or cancelled by a concurrent
	// Cancel), there is nothing to do.
	run, ok := r.activeRuns.Load(sessionID)
	if !ok {
		return false, ""
	}

	// P1-01 fix: safety valve — if the entry is already in "cancelling" state,
	// the previous Cancel's cancel func has been invoked but the Runner has
	// not yet called Finish (it may be stuck). Force-delete the entry so the
	// user is not permanently blocked from starting a new turn.
	// Note: runStatuses is intentionally NOT deleted here — the cancelled
	// status was set by the first Cancel and should remain visible to the
	// frontend. It will be cleaned up by Finish or the next StorePlaceholder.
	if run.cancelling {
		r.activeRuns.Delete(sessionID)
		r.pendingCancels.delete(sessionID)
		if r.lg != nil {
			r.lg.Warn("force-deleting stuck cancelling run", loggateway.SessionID(sessionID), loggateway.Str("run_id", run.runID))
		}
		return true, run.runID
	}

	// Path 1: context.CancelFunc present (chat/team turns). Invoke once and
	// mark the entry as cancelling. The entry is NOT deleted — it will be
	// removed by Finish when the Runner's defer runs.
	// P1-01 fix: previously deleted immediately, allowing new turns before
	// the old Runner had drained.
	if run.cancel != nil {
		run.cancel()
		// 79-runtime-governance P2.5：取消原因（user_cancel / no_progress /
		// team_token_budget_exceeded …）记入状态条目 ErrMsg，终态落库与
		// 前端轮询可区分终止来源（此前 reason 参数被丢弃）。
		r.SetStatus(sessionID, run.runID, biz.SessionRunPhaseCancelled, reason)
		// Mark as cancelling instead of deleting. Use UpdateOrStore to
		// atomically set the flag without losing concurrent updates.
		r.activeRuns.UpdateOrStore(sessionID, func(existing activeRun, ok bool) activeRun {
			if !ok || existing.runID != run.runID {
				return existing // concurrent Finish or StoreRunner replaced it
			}
			existing.cancelling = true
			return existing
		})
		return true, run.runID
	}

	// Path 2: placeholder or no runner — nothing to cancel YET, but record the
	// intent (M3): a runner landing in the placeholder upgrade window right
	// after this Cancel would otherwise become a zombie. StoreRunner and
	// StoreCancelable pick the flag up and apply the cancellation immediately.
	if run.placeholder || run.runner == nil {
		r.activeRuns.UpdateOrStore(sessionID, func(existing activeRun, ok bool) activeRun {
			if !ok || existing.runID != run.runID || existing.placeholder != run.placeholder {
				return existing // slot replaced since our Load — intent must not leak into a new turn
			}
			existing.cancelIntent = true
			return existing
		})
		r.SetStatus(sessionID, run.runID, biz.SessionRunPhaseCancelled, reason)
		return true, run.runID
	}

	// Path 3: ManagedRunner.Cancel — idempotent within the registry.
	// P1-01 fix: mark as cancelling instead of deleting. The entry is removed
	// by Finish when the Runner's defer runs.
	if mr, ok := run.runner.(trpcrunner.ManagedRunner); ok && mr.Cancel(sessionID) {
		r.SetStatus(sessionID, run.runID, biz.SessionRunPhaseCancelled, reason)
		r.activeRuns.UpdateOrStore(sessionID, func(existing activeRun, ok bool) activeRun {
			if !ok || existing.runID != run.runID {
				return existing
			}
			existing.cancelling = true
			return existing
		})
		return true, run.runID
	}

	// Path 4: fallback to Close. Delete first so concurrent callers see the
	// run is gone and skip Close. Close() is synchronous, so deleting
	// immediately is safe here (unlike Paths 1/3 where cancel is async).
	// M2 (2026-10-18): record the cancelled status as in paths 1/3 so the
	// run-status poller observes the terminal state instead of a gap.
	r.SetStatus(sessionID, run.runID, biz.SessionRunPhaseCancelled, reason)
	if current, ok := r.activeRuns.Load(sessionID); ok && current.runID == run.runID {
		r.activeRuns.Delete(sessionID)
	}
	if err := run.runner.Close(); err != nil && r.lg != nil {
		r.lg.Warn("runner close error during cancel", loggateway.SessionID(sessionID), loggateway.Err(err))
	}
	return true, run.runID
}

func (r *RunRegistry) EnqueueUserMessage(sessionID, content string) (bool, error) {
	if r == nil {
		return false, nil
	}
	run, ok := r.activeRuns.Load(sessionID)
	if !ok || run.placeholder || run.runner == nil {
		return false, nil
	}
	err := trpcrunner.EnqueueUserMessage(run.runner, sessionID, trpcmodel.NewUserMessage(content))
	if err == nil {
		r.trackSteer(sessionID, content)
		return true, nil
	}
	if errors.Is(err, trpcrunner.ErrQueuedUserMessageUnsupported) || errors.Is(err, trpcrunner.ErrRunNotFound) {
		return false, nil
	}
	return false, err
}

// trackSteer 记账一条已被框架 run 队列接受的 steer 消息（见 steerTrack 注释）。
func (r *RunRegistry) trackSteer(sessionID, content string) {
	v, _ := r.steerTrack.LoadOrStore(sessionID, &steerTracker{})
	t := v.(*steerTracker)
	t.mu.Lock()
	t.contents = append(t.contents, content)
	t.mu.Unlock()
}

// MarkSteerConsumed 核销一条 steer 消息（FIFO 匹配首个等值内容；重复内容
// 按序各核销一次）。session 无记账条目时 no-op。由 stream 消费端在嗅探到
// 框架 steer 消费事件时调用。
func (r *RunRegistry) MarkSteerConsumed(sessionID, content string) {
	if r == nil {
		return
	}
	v, ok := r.steerTrack.Load(sessionID)
	if !ok {
		return
	}
	t := v.(*steerTracker)
	t.mu.Lock()
	defer t.mu.Unlock()
	for i, c := range t.contents {
		if c == content {
			t.contents = append(t.contents[:i], t.contents[i+1:]...)
			return
		}
	}
}

// DrainUnconsumedSteer 取回并删除 session 的全部未消费 steer 内容（turn 收尾
// 一次性调用，调用点须在框架 run 事件循环终结、runner.Close 之后）。
func (r *RunRegistry) DrainUnconsumedSteer(sessionID string) []string {
	if r == nil {
		return nil
	}
	v, ok := r.steerTrack.LoadAndDelete(sessionID)
	if !ok {
		return nil
	}
	t := v.(*steerTracker)
	t.mu.Lock()
	defer t.mu.Unlock()
	out := t.contents
	t.contents = nil
	return out
}

func (r *RunRegistry) SetStatus(sessionID, runID, status, errMsg string) {
	if r == nil {
		return
	}
	r.runStatuses.store(sessionID, &RunStatusEntry{
		RunID:     runID,
		Status:    status,
		ErrMsg:    errMsg,
		UpdatedAt: time.Now(),
	})
}

// ActiveRunner returns the in-flight runner and service run id when present.
func (r *RunRegistry) ActiveRunner(sessionID string) (trpcrunner.Runner, string, bool) {
	if r == nil {
		return nil, "", false
	}
	run, ok := r.activeRuns.Load(sessionID)
	if !ok || run.placeholder || run.runner == nil {
		return nil, "", false
	}
	return run.runner, run.runID, true
}

func (r *RunRegistry) GetStatus(sessionID string) (RunStatusEntry, bool) {
	if r == nil {
		return RunStatusEntry{}, false
	}
	entry, ok := r.runStatuses.load(sessionID)
	if !ok || entry == nil {
		return RunStatusEntry{}, false
	}
	// R4-Q2: lazy-expire retained terminal statuses after TerminalStatusTTL.
	if IsRunStatusTerminal(entry.Status) && time.Since(entry.UpdatedAt) > TerminalStatusTTL {
		r.runStatuses.delete(sessionID)
		return RunStatusEntry{}, false
	}
	// V 桶：paused / awaiting_user 持有同样有界（ResumeSession / DB 水合兜底）。
	if (entry.Status == RunStatusPaused || entry.Status == string(biz.RunStateAwaitingUser)) && time.Since(entry.UpdatedAt) > PausedStatusTTL {
		r.runStatuses.delete(sessionID)
		return RunStatusEntry{}, false
	}
	return *entry, true
}
