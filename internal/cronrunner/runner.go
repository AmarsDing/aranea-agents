package cronrunner

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/event"
	"aranea-agents/internal/event/contract"
	"aranea-agents/internal/mvp"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"
	"aranea-agents/pkg/strutil"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// defaultRetryBackoff is the 3-step backoff schedule: 30s, 2m, 10m.
var defaultRetryBackoff = []time.Duration{30 * time.Second, 2 * time.Minute, 10 * time.Minute}

// maxDeadFailures is the consecutive-failure threshold before a job enters the dead state.
const maxDeadFailures = 3

var (
	cronJobRunsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "aranea_cron_job_runs_total",
		Help: "Number of cron job executions by job_id and status.",
	}, []string{"job_id", "status"})

	cronJobDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "aranea_cron_job_duration_seconds",
		Help:    "Duration of cron job executions.",
		Buckets: []float64{0.5, 1, 5, 15, 30, 60, 120, 300, 600},
	}, []string{"job_id"})

	cronJobDeadTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "aranea_cron_job_dead_total",
		Help: "Number of cron jobs that reached the dead-letter state.",
	}, []string{"job_id"})
)

// CronChatRunner dispatches a single cron-triggered chat turn via the in-process
// agent runner (EP-RT-07). Implemented by *service.ChatService.
type CronChatRunner interface {
	RunCronTurn(ctx context.Context, sessionID, content, teamID string) (userMsgID, agentMsgID string, err error)
}

// SessionRunControl is optionally implemented by CronChatRunner to respect
// active runs on the shared RunGateway before dispatch.
type SessionRunControl interface {
	HasActiveRun(sessionID string) bool
}

// Deps wires cron execution to Ent repos + session create + chat HTTP POST.
type Deps struct {
	Cron              biz.CronRepo
	Session           *biz.SessionUsecase
	Teams             biz.TeamReader
	Agents            biz.AgentRepository
	EventBus          biz.EventBus        // v2 unified bus for chat/system events
	MonitorBus        contract.MonitorBus // typed monitor bus (cron.dead_letter)
	Chat              CronChatRunner
	RegistrySyncAgent CronRegistrySyncAgent
	// GM 执行总经理巡视 / 汇报（内置目标 gm_patrol / gm_report）；装配晚于 Runner，经 WithGM 注入。
	GM CronGMRunner
	// DB is optional. When set (Postgres), Runner uses pg_try_advisory_lock
	// for cross-instance exclusive task execution (C-26).
	DB *sql.DB
}

type CronRegistrySyncAgent interface {
	RunSync(ctx context.Context) error
}

// CronGMRunner 执行总经理巡视 / 汇报（*service.GMRunner 实现），返回承载会话 id 与要并进运行记录的输出。
type CronGMRunner interface {
	RunGM(ctx context.Context, task biz.CronTask, target string) (sessionID string, output map[string]any, err error)
}

// cronGMSeeder 可选：Start 时给每家有总经理的公司补建巡视 / 汇报任务。
type cronGMSeeder interface {
	EnsureGMTasks(ctx context.Context)
}

// WithGM 注入总经理执行器（看板服务装配在 Runner 之后，Start 之前）。
func (r *Runner) WithGM(gm CronGMRunner) *Runner {
	if r != nil {
		r.deps.GM = gm
	}
	return r
}

// Runner executes due cron_task rows on an interval (ported from pkg/backend CronRunner).
type Runner struct {
	deps         Deps
	lg           loggateway.Logger
	mu           sync.Mutex
	taskMu       taskMutexRegistry
	lease        taskLease
	tickInterval time.Duration
	running      inflightSet // 正在执行的定时触发：下个 tick 不重复触发，也不误记错过补跑
}

// inflightSet 记录正在执行的任务；wg 让测试能等这一批执行跑完。
type inflightSet struct {
	mu  sync.Mutex
	ids map[string]bool
	wg  sync.WaitGroup
}

// tryStart 登记任务开始执行；已在执行返回 false。
func (s *inflightSet) tryStart(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ids[id] {
		return false
	}
	if s.ids == nil {
		s.ids = map[string]bool{}
	}
	s.ids[id] = true
	s.wg.Add(1)
	return true
}

func (s *inflightSet) done(id string) {
	s.mu.Lock()
	delete(s.ids, id)
	s.mu.Unlock()
	s.wg.Done()
}

func (s *inflightSet) has(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ids[id]
}

func NewRunner(deps Deps, lg loggateway.Logger) *Runner {
	return &Runner{
		deps:  deps,
		lg:    lg,
		lease: resolveTaskLease(deps.DB, lg),
	}
}

// WithLease overrides the cross-instance lease implementation (tests).
func (r *Runner) WithLease(lease taskLease) *Runner {
	if r != nil && lease != nil {
		r.lease = lease
	}
	return r
}

// WithTickInterval overrides the tick interval used by missed-run grace budgets (tests).
func (r *Runner) WithTickInterval(d time.Duration) *Runner {
	if r != nil {
		r.tickInterval = d
	}
	return r
}

// tick returns the effective tick interval (default 1m when unset/invalid).
func (r *Runner) tick() time.Duration {
	if r == nil || r.tickInterval <= 0 {
		return time.Minute
	}
	return r.tickInterval
}

// flowEmitter builds a run-scoped flow-log emitter for cron lifecycle events.
// Returns nil when the monitor bus is not wired (emission skipped).
func (r *Runner) flowEmitter(ctx context.Context, sessionID, runID string) *event.TraceEmitter {
	if r == nil || r.deps.MonitorBus == nil {
		return nil
	}
	return event.NewTraceEmitterForRun(event.TraceEmitterOpts{
		Ctx:       ctx,
		SessionID: sessionID,
		RunID:     runID,
		Domain:    event.TraceDomainSystem,
		LG:        r.lg,
		Infra:     event.NewInfraFromBus(r.deps.MonitorBus),
	})
}

// DefaultInterval reads CRON_RUNNER_INTERVAL (default 1m); values <=0 fall back to 1m.
func DefaultInterval() time.Duration {
	raw := strings.TrimSpace(os.Getenv("CRON_RUNNER_INTERVAL"))
	if raw == "" {
		return time.Minute
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return time.Minute
	}
	return d
}

// Start blocks until ctx cancelled; runs an initial tick then ticks every interval.
func (r *Runner) Start(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Minute
	}
	r.tickInterval = interval
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	r.sweepStalePending(ctx, time.Now().UTC())
	if seeder, ok := r.deps.GM.(cronGMSeeder); ok {
		seeder.EnsureGMTasks(ctx)
	}
	r.runDue(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.runDue(ctx)
		}
	}
}

func (r *Runner) runDue(ctx context.Context) {
	if !r.mu.TryLock() {
		return
	}
	defer r.mu.Unlock()

	tasks, err := r.deps.Cron.ListCronTasks(ctx)
	if err != nil {
		r.lg.Error("定时任务 tick 扫描失败",
			loggateway.StepID("cron.tick.scan_fail"),
			loggateway.Err(err))
		return
	}
	now := time.Now().UTC()
	for _, task := range tasks {
		if ctx.Err() != nil {
			return
		}
		if !task.Enabled || task.Status != "active" || task.DeletedAt != "" {
			continue
		}
		cfg, err := parseCronTaskConfig(task.ConfigJSON)
		if err != nil || strings.TrimSpace(cfg.Message) == "" {
			badCfg, _ := parseCronTaskConfig(task.ConfigJSON)
			// 配置不可求值：记 skipped 原地等修复（连续同字节折叠），不推进死信（H11）。
			r.recordUnevaluable(ctx, task, badCfg, now, strutil.FirstNonEmpty(errString(err), "cron message is required"))
			continue
		}
		meta := parseCronTaskMetadata(task.MetadataJSON, r.lg)
		dueAt, due, err := cronTaskDueAt(task.UpdatedAt, cfg, meta, now)
		if err != nil {
			r.recordUnevaluable(ctx, task, cfg, now, err.Error())
			continue
		}
		if !due {
			if meta.NextRunAt == "" && !dueAt.IsZero() {
				meta.NextRunAt = dueAt.Format(time.RFC3339)
				r.persistMetadata(ctx, task, meta)
			}
			continue
		}
		// 上一次定时触发还在跑（含重试退避）：下次时间尚未翻页，这里不能再触发、也不能记成错过。
		if r.running.has(task.ID) {
			continue
		}
		// 宕机补跑宽限（H10/orca dispatch-refusal）：周期任务滞后超过 grace+2×tick 时
		// 记 skipped_missed 并直接翻页（finalizeRun 内 advance NextRunAt），不补跑。
		// once 任务豁免：一次性任务错过窗口仍应补跑，由用户显式处置。
		if cfg.ScheduleType != "once" {
			if lateBy, beyond := missedBeyondGrace(cfg, dueAt, now, r.tick()); beyond {
				r.lg.Warn("定时任务错过补跑窗口，记 skipped_missed 并翻页",
					loggateway.StepID("cron.skipped_missed"),
					loggateway.Str("job_id", task.ID),
					loggateway.Str("due_at", dueAt.Format(time.RFC3339)),
					loggateway.Str("late_by", lateBy.String()))
				if flow := r.flowEmitter(ctx, "", ""); flow != nil {
					flow.LogSkip("system.cron.skipped_missed", "定时任务错过补跑窗口，跳过",
						event.P("job_id", task.ID),
						event.P("due_at", dueAt.Format(time.RFC3339)),
						event.P("late_by", lateBy.String()),
						event.P("tick", r.tick().String()))
				}
				r.recordPreExecuteOutcome(ctx, task, cfg, now, cronRunStatusSkippedMissed, errCronSkippedMissed.Error())
				continue
			}
		}
		if flow := r.flowEmitter(ctx, "", ""); flow != nil {
			flow.LogStart("cron.job.trigger", "定时任务触发",
				event.P("job_id", task.ID),
				event.P("job_type", cronTargetType(cfg)),
				event.P("trigger", "schedule"))
		}
		// 每个到期任务各跑各的：此前在 tick 里串行执行（失败重试退避长达 12 分钟多），
		// 一个失败的任务会让其它任务整段时间既不执行、也算不出下次时间。
		if !r.running.tryStart(task.ID) {
			continue
		}
		task, cfg, meta := task, cfg, meta
		safego.Go(ctx, "cron.scheduled_run", func() {
			defer r.running.done(task.ID)
			r.executeTask(ctx, task, cfg, meta, now, "schedule")
		})
	}
}

// waitRunning 等本轮发出的定时执行跑完（测试用；生产路径不等）。
func (r *Runner) waitRunning() { r.running.wg.Wait() }

// stalePendingAfter：执行行停在 pending 超过这么久，视为进程重启时被打断（手动触发上限 30 分钟，
// 定时执行含重试退避也远低于此），留着会在界面上永远显示「执行中」。
const stalePendingAfter = 2 * time.Hour

const stalePendingMessage = "执行中断：服务重启时这次执行还没结束，没有拿到结果"

// sweepStalePending 启动时把被打断的 pending 执行行收尾为 failure（只改执行行，不动任务的
// 连续失败计数，不会因此进死信）。
func (r *Runner) sweepStalePending(ctx context.Context, now time.Time) {
	runs, _, err := r.deps.Cron.ListCronTaskRuns(ctx, biz.CronTaskRunQuery{Status: "pending", Limit: 500, IncludeResolved: true})
	if err != nil {
		r.lg.Warn("扫描中断的定时任务执行失败", loggateway.StepID("cron.sweep_pending"), loggateway.Err(err))
		return
	}
	finished := now.Format(time.RFC3339)
	for _, run := range runs {
		started, perr := time.Parse(time.RFC3339, strutil.FirstNonEmpty(run.StartedAt, run.CreatedAt))
		if perr != nil || now.Sub(started) < stalePendingAfter {
			continue
		}
		if uerr := r.deps.Cron.UpdateCronTaskRun(ctx, run.ID, "failure", finished, defaultJSON(run.OutputJSON), stalePendingMessage); uerr != nil {
			r.lg.Warn("收尾中断的定时任务执行失败", loggateway.Str("run_id", run.ID), loggateway.Err(uerr))
		}
	}
}

// TriggerTask enqueues a manual run (async). Returns the pending cron_task_run row immediately.
func (r *Runner) TriggerTask(ctx context.Context, taskID string) (biz.CronTaskRun, error) {
	if r == nil {
		return biz.CronTaskRun{}, biz.ErrCronRunnerDisabled
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return biz.CronTaskRun{}, validationErr("task id is required")
	}
	task, err := r.deps.Cron.GetCronTask(ctx, taskID)
	if err != nil {
		return biz.CronTaskRun{}, err
	}
	if task.DeletedAt != "" {
		return biz.CronTaskRun{}, biz.ErrCronTaskDeleted
	}
	cfg, err := parseCronTaskConfig(task.ConfigJSON)
	if err != nil {
		return biz.CronTaskRun{}, err
	}
	if strings.TrimSpace(cfg.Message) == "" {
		return biz.CronTaskRun{}, validationErr("cron message is required")
	}
	now := time.Now().UTC()
	unlock := r.lockTask(taskID)
	runID, started, ok := r.insertPendingRun(ctx, task.ID, "manual", now)
	unlock()
	if !ok {
		return biz.CronTaskRun{}, errors.New("cron trigger failed to create run record")
	}
	cfgSnapshot := cfg
	// E2E-H5: 手动触发的异步执行不得挂在 HTTP 请求 ctx 上——handler 返回即
	// 取消，秒级~分钟级 turn 必以 context canceled 夭折、finalize 回写同死
	// ctx 失败、cron_task_run 行永久 pending。参照样板
	// channel_ingress_async.go:205 以 WithoutCancel 剥离取消传播（保留值）。
	// H5 修复（V 桶）：WithoutCancel 连父 deadline 一起剥掉，PG stall 时
	// goroutine 无界悬挂——detach 后叠 manualTriggerMaxDuration 上限兜底。
	bgCtx, bgCancel := detachManualTriggerCtx(ctx)
	safego.Go(bgCtx, "cron.manual_trigger", func() {
		defer bgCancel()
		r.runManualTask(bgCtx, taskID, runID, started, cfgSnapshot)
	})
	return r.deps.Cron.GetCronTaskRun(ctx, runID)
}

// manualTriggerMaxDuration 是手动触发异步 turn 的兜底上限（V 桶 H5）：
// WithoutCancel 剥离取消传播的同时连父 deadline 一起剥掉，PG stall 等
// 下游悬挂会使 goroutine 无界驻留。正常手动 turn 时长远低于 30min。
const manualTriggerMaxDuration = 30 * time.Minute

// detachManualTriggerCtx 返回脱离请求取消传播、但带 manualTriggerMaxDuration
// 上限的后台 ctx（值保留）。调用方负责在 goroutine 退出时 cancel。
func detachManualTriggerCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), manualTriggerMaxDuration)
}

// cronDispatchState carries session-creation state across retry attempts so
// retries reuse the same session instead of leaking orphan sessions.
//
// Background: dispatchCronTask creates a new Session before invoking Chat.RunCronTurn.
// Without state threading, dispatchWithRetry would call dispatchCronTask again on
// each retry, creating N orphan sessions for N attempts. With state threading,
// the session is created on the first attempt and reused on every retry.
type cronDispatchState struct {
	sessID string
}

// dispatchWithRetry runs dispatchCronTask with exponential back-off retries (30s/2m/10m).
// It recovers from panics on each attempt via safego.RecoverFunc.
//
// Session creation is idempotent across retries: the first attempt that creates
// a session stores its ID in cronDispatchState, and subsequent attempts reuse
// that ID instead of creating another session.
func (r *Runner) dispatchWithRetry(ctx context.Context, task biz.CronTask, cfg cronTaskConfig) (res cronDispatchResult, err error) {
	state := &cronDispatchState{}
	attempts, backoff := retryPlan(effectiveRetryMaxAttempts(cfg))
	for attempt := 0; attempt < attempts; attempt++ {
		res, err = r.dispatchSafe(ctx, task, cfg, state)
		if err == nil {
			return res, nil
		}
		if attempt < len(backoff) {
			delay := backoff[attempt]
			r.lg.Warn("定时任务重试",
				loggateway.StepID("cron.retry"),
				loggateway.Str("job_id", task.ID),
				loggateway.Int("attempt", attempt+1),
				loggateway.Str("delay", delay.String()),
				loggateway.Err(err))
			if flow := r.flowEmitter(ctx, state.sessID, ""); flow != nil {
				flow.LogWarn("system.cron.retry", "定时任务重试", "",
					event.P("job_id", task.ID),
					event.P("attempt", attempt+1),
					event.P("delay", delay.String()),
					event.P("error", err.Error()))
			}
			select {
			case <-ctx.Done():
				return cronDispatchResult{}, ctx.Err()
			case <-time.After(delay):
			}
		}
	}
	return cronDispatchResult{}, err
}

// dispatchSafe wraps dispatchCronTask with panic recovery.
func (r *Runner) dispatchSafe(ctx context.Context, task biz.CronTask, cfg cronTaskConfig, state *cronDispatchState) (res cronDispatchResult, retErr error) {
	defer func() {
		if rec := recover(); rec != nil {
			retErr = fmt.Errorf("cron panic: %v", rec)
			r.lg.Error("定时任务 panic",
				loggateway.StepID("cron.panic"),
				loggateway.Str("job_id", task.ID),
				loggateway.Any("panic", rec))
			sessID := ""
			if state != nil {
				sessID = state.sessID
			}
			if flow := r.flowEmitter(ctx, sessID, ""); flow != nil {
				flow.LogError("system.cron.panic", "定时任务 panic",
					event.P("job_id", task.ID),
					event.P("panic", fmt.Sprint(rec)))
			}
		}
	}()
	return r.dispatchCronTask(ctx, task, cfg, state)
}

// publishDeadLetterEvent emits a dead-letter admin alert event via the typed MonitorBus.
func (r *Runner) publishDeadLetterEvent(ctx context.Context, task biz.CronTask) {
	if r.deps.MonitorBus == nil {
		return
	}
	safego.Go(ctx, "cron.dead_letter.publish", func() {
		ev := contract.NewMonitorEvent(contract.MonitorEventTypeCronDeadLetter, "cron")
		ev.Metadata = map[string]any{
			"job_id":   task.ID,
			"task_key": task.TaskKey,
			"name":     task.Name,
		}
		r.deps.MonitorBus.Publish(context.Background(), ev)
	})
}

type cronDispatchResult struct {
	SessionID      string
	UserMessageID  string
	AgentMessageID string
	// Output 并进运行记录的 output_json（内置目标的执行结果，如总经理巡视的 gm 段）。
	Output map[string]any
}

func (r *Runner) dispatchCronTask(ctx context.Context, task biz.CronTask, cfg cronTaskConfig, state *cronDispatchState) (cronDispatchResult, error) {
	targetType := cronTargetType(cfg)
	switch targetType {
	case "model_registry_sync":
		if r.deps.RegistrySyncAgent == nil {
			return cronDispatchResult{}, validationErr("model registry sync agent not available")
		}
		if err := r.deps.RegistrySyncAgent.RunSync(ctx); err != nil {
			return cronDispatchResult{}, err
		}
		return cronDispatchResult{}, nil
	case "gm_patrol", "gm_report":
		if r.deps.GM == nil {
			return cronDispatchResult{}, validationErr("gm runner not available")
		}
		sessID, out, err := r.deps.GM.RunGM(ctx, task, targetType)
		if err != nil {
			return cronDispatchResult{}, err
		}
		return cronDispatchResult{SessionID: sessID, Output: out}, nil
	case "mvp_rss_ingest":
		if len(cfg.FeedURLs) == 0 {
			return cronDispatchResult{}, validationErr("feed_urls required for mvp_rss_ingest")
		}
		if _, err := mvp.IngestRSSFeeds(ctx, cfg.FeedURLs, cfg.WorkspaceID); err != nil {
			return cronDispatchResult{}, err
		}
		return cronDispatchResult{}, nil
	case "team":
		teamID := strings.TrimSpace(cfg.TeamID)
		if teamID == "" {
			return cronDispatchResult{}, validationErr("team_id is required for team cron target")
		}
		if _, err := r.deps.Teams.GetTeamByID(ctx, teamID); err != nil {
			return cronDispatchResult{}, err
		}
		sessID, err := r.ensureCronSession(ctx, state, biz.Session{
			OwnerType:  "team",
			TeamID:     teamID,
			Title:      task.Name,
			DialogMode: "cron",
			Status:     "active",
		})
		if err != nil {
			return cronDispatchResult{}, err
		}
		var res cronDispatchResult
		if r.deps.Chat != nil {
			if err := r.sessionBusyErr(ctx, sessID); err != nil {
				return cronDispatchResult{SessionID: sessID}, err
			}
			// EP-RT-07: in-process dispatch via plugin runtime.
			uid, aid, rerr := r.deps.Chat.RunCronTurn(ctx, sessID, cfg.Message, teamID)
			if rerr != nil {
				return cronDispatchResult{}, rerr
			}
			res = cronDispatchResult{SessionID: sessID, UserMessageID: uid, AgentMessageID: aid}
		} else {
			res, err = r.postChat(ctx, sendMessagePayload{
				SessionID: sessID,
				TeamID:    teamID,
				Content:   cfg.Message,
				Options:   sendMessageOptions{DialogMode: "cron"},
			})
			if err != nil {
				return cronDispatchResult{}, err
			}
		}
		r.publishTeamCronMaybe(ctx, teamID)
		return res, nil
	default:
		agent, err := r.resolveCronAgent(ctx, task)
		if err != nil {
			return cronDispatchResult{}, err
		}
		sessID, err := r.ensureCronSession(ctx, state, biz.Session{
			OwnerType:   "agent",
			AgentID:     agent.ID,
			WorkspaceID: agent.WorkspaceID,
			Title:       task.Name,
			DialogMode:  "cron",
			Status:      "active",
		})
		if err != nil {
			return cronDispatchResult{}, err
		}
		if r.deps.Chat != nil {
			if err := r.sessionBusyErr(ctx, sessID); err != nil {
				return cronDispatchResult{SessionID: sessID}, err
			}
			// EP-RT-07: in-process dispatch via plugin runtime.
			uid, aid, rerr := r.deps.Chat.RunCronTurn(ctx, sessID, cfg.Message, "")
			if rerr != nil {
				return cronDispatchResult{}, rerr
			}
			return cronDispatchResult{SessionID: sessID, UserMessageID: uid, AgentMessageID: aid}, nil
		}
		return r.postChat(ctx, sendMessagePayload{
			SessionID: sessID,
			AgentKey:  agent.AgentKey,
			Content:   cfg.Message,
			Options:   sendMessageOptions{DialogMode: "cron"},
		})
	}
}

// ensureCronSession returns the session ID to use for this dispatch invocation.
// If state already carries a session ID (set by a previous retry attempt), it is
// reused — this prevents retries from creating N orphan sessions for N attempts.
// Otherwise a new session is created via Session.Create and its ID is stored in
// state so subsequent retries reuse it.
func (r *Runner) ensureCronSession(ctx context.Context, state *cronDispatchState, template biz.Session) (string, error) {
	if state != nil && state.sessID != "" {
		return state.sessID, nil
	}
	// C7：定时会话写入工作区（此前为空，按编号访问得到、列表过滤列不出来）。
	if strings.TrimSpace(template.WorkspaceID) == "" {
		template.WorkspaceID = workspace.DefaultWorkspaceID
	}
	sess, err := r.deps.Session.Create(ctx, template)
	if err != nil {
		return "", err
	}
	if state != nil {
		state.sessID = sess.ID
	}
	return sess.ID, nil
}

func (r *Runner) resolveCronAgent(ctx context.Context, task biz.CronTask) (biz.Agent, error) {
	if strings.TrimSpace(task.AgentID) != "" {
		return r.deps.Agents.GetAgentByID(ctx, task.AgentID)
	}
	res, err := r.deps.Agents.SearchAgents(ctx, biz.AgentListQuery{Limit: 500, Offset: 0})
	if err != nil {
		return biz.Agent{}, err
	}
	for _, agent := range res.Items {
		if biz.BoolVal(agent.IsDefault) {
			return agent, nil
		}
	}
	if len(res.Items) > 0 {
		return res.Items[0], nil
	}
	return biz.Agent{}, validationErr("no agent available for cron task")
}

func (r *Runner) persistMetadata(ctx context.Context, task biz.CronTask, meta cronTaskMetadata) {
	raw, err := json.Marshal(meta)
	if err != nil {
		r.lg.Warn("marshal metadata failed", loggateway.Str("task_id", task.ID), loggateway.Err(err))
		return
	}
	// Per-task lock avoids racing with finalizeRun; tick 路径不等锁（任务在跑就留给下个 tick）。
	unlock, ok := r.taskMu.tryLock(task.ID)
	if !ok {
		return
	}
	defer unlock()
	// Reload task to avoid overwriting concurrent updates (e.g. from TriggerTask).
	current, err := r.deps.Cron.GetCronTask(ctx, task.ID)
	if err != nil {
		r.lg.Warn("reload task for metadata persist failed", loggateway.Str("task_id", task.ID), loggateway.Err(err))
		return
	}
	current.MetadataJSON = string(raw)
	if _, err := r.deps.Cron.UpdateCronTask(ctx, current); err != nil {
		r.lg.Warn("persist cron metadata failed", loggateway.Str("task_id", task.ID), loggateway.Err(err))
	}
}

type sendMessagePayload struct {
	SessionID string             `json:"session_id"`
	AgentKey  string             `json:"agent_key,omitempty"`
	TeamID    string             `json:"team_id,omitempty"`
	Content   string             `json:"content"`
	Options   sendMessageOptions `json:"options"`
}

type sendMessageOptions struct {
	DialogMode string `json:"dialog_mode"`
}

func cronChatPOSTRoot() string {
	return strings.TrimRight(strings.TrimSpace(os.Getenv("CRON_CHAT_DISPATCH_ORIGIN")), "/")
}

func (r *Runner) publishTeamCronMaybe(ctx context.Context, teamID string) {
	if r.deps.EventBus == nil {
		return
	}
	// Cron "team finished" hint: published as a v2 SystemNoticeEvent so the
	// frontend WS subscribers receive it. The v1 kind=team_stage/status=completed
	// hint is flattened into noticeType + meta (no real TeamStage entity exists).
	meta := map[string]any{
		"hint":      true,
		"stage":     "finished",
		"team_id":   teamID,
		"agent_key": "cron",
	}
	r.deps.EventBus.Publish(ctx, biz.NewSystemNoticeEvent("", "cron_team_finished", "cron team finished", meta))
}

func (r *Runner) postChat(ctx context.Context, in sendMessagePayload) (cronDispatchResult, error) {
	base := cronChatPOSTRoot()
	if base == "" {
		return cronDispatchResult{}, errors.New(`cron chat: set CRON_CHAT_DISPATCH_ORIGIN (-> admin /v1/chat/messages)`)
	}
	pu, err := url.Parse(base)
	if err != nil || pu.Scheme == "" || pu.Host == "" {
		return cronDispatchResult{}, fmt.Errorf("invalid cron chat dispatch URL base")
	}
	endpoint := base + "/v1/chat/messages"
	body, err := json.Marshal(in)
	if err != nil {
		return cronDispatchResult{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return cronDispatchResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 600 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return cronDispatchResult{}, err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return cronDispatchResult{}, fmt.Errorf("chat POST %s: %s %s", endpoint, resp.Status, strings.TrimSpace(string(respBody)))
	}
	var out struct {
		UserMessage struct {
			ID string `json:"id"`
		} `json:"user_message"`
		AgentMessage struct {
			ID string `json:"id"`
		} `json:"agent_message"`
	}
	if err := json.Unmarshal(respBody, &out); err != nil {
		r.lg.Warn("解析 cron dispatch 响应失败", loggateway.StepID("cron.dispatch"), loggateway.Err(err))
		return cronDispatchResult{}, err
	}
	return cronDispatchResult{
		SessionID:      in.SessionID,
		UserMessageID:  out.UserMessage.ID,
		AgentMessageID: out.AgentMessage.ID,
	}, nil
}

func (r *Runner) sessionBusyErr(ctx context.Context, sessionID string) error {
	if r == nil || r.deps.Chat == nil {
		return nil
	}
	ctrl, ok := r.deps.Chat.(SessionRunControl)
	if !ok || !ctrl.HasActiveRun(sessionID) {
		return nil
	}
	r.lg.With(loggateway.SessionID(sessionID)).Warn("定时任务跳过：会话有活跃 Run",
		loggateway.StepID("cron.dispatch_skipped"))
	if flow := r.flowEmitter(ctx, sessionID, ""); flow != nil {
		flow.LogSkip("system.cron.dispatch_skipped", "定时任务跳过：会话有活跃 Run",
			event.P("session_id", sessionID))
	}
	return biz.ErrCronSessionBusy
}

func validationErr(format string, args ...any) error {
	return apierror.BadRequest(apierror.DomainCron, fmt.Sprintf(format, args...))
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
