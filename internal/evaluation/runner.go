// Package evaluation provides an async evaluation runner with 4 built-in metrics.
package evaluation

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/event"
	"aranea-agents/internal/event/contract"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/appctx"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// DefaultMaxInFlight caps concurrent evaluation executions (manual + after_turn + gate).
const DefaultMaxInFlight = 3

var (
	evalRunsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "aranea_eval_runs_total",
		Help: "Total number of evaluation runs started.",
	}, []string{"status"})
	evalRunsInFlight = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "aranea_eval_in_flight",
		Help: "Number of evaluation runs currently executing.",
	})
	evalRunDuration = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "aranea_eval_run_duration_seconds",
		Help:    "Wall time of one evaluation run (all cases).",
		Buckets: prometheus.ExponentialBuckets(1, 2, 10),
	})
	evalGateOutcomes = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "aranea_eval_gate_outcomes_total",
		Help: "Publish-gate decisions.",
	}, []string{"outcome"})
)

// errEvalRunFailed marks "the evaluation ran and failed" (case errors,
// framework failure) as opposed to an infrastructure error (persistence
// failure etc.). failRun wraps it so Start/RunSync callers can distinguish
// the two: a failed run is a valid terminal outcome with the reason
// persisted on the row, not an execution error.
var errEvalRunFailed = errors.New("evaluation run failed")

// errEvalRunCancelled marks a user/admin cancel (distinct from failed).
var errEvalRunCancelled = errors.New("evaluation run cancelled")

// Runner executes an evaluation run asynchronously.
type Runner struct {
	uc          *biz.EvalUsecase
	framework   *FrameworkBridge
	monitorBus  contract.MonitorBus
	dropAlerter *ScoreDropAlerter
	obs         biz.ObservationRecorder
	bus         biz.EventBus
	lg          loggateway.Logger
	cancelMu    sync.Mutex
	cancels     map[string]context.CancelFunc
	slots       chan struct{}
	judgeStats  *JudgeCallStats
}

func NewRunner(uc *biz.EvalUsecase, framework *FrameworkBridge, lg loggateway.Logger) *Runner {
	return &Runner{uc: uc, framework: framework, lg: lg, slots: make(chan struct{}, DefaultMaxInFlight)}
}

// AttachJudgeStats wires per-run judge counters (optional).
func (r *Runner) AttachJudgeStats(s *JudgeCallStats) {
	if r != nil {
		r.judgeStats = s
	}
}

// MaxInFlight returns the maximum number of concurrent evaluation runs.
func (r *Runner) MaxInFlight() int {
	if r == nil {
		return 0
	}
	if r.slots == nil {
		return DefaultMaxInFlight
	}
	return cap(r.slots)
}

// AvailableSlots returns the number of currently available concurrency slots.
func (r *Runner) AvailableSlots() int {
	if r == nil {
		return 0
	}
	if r.slots == nil {
		return DefaultMaxInFlight
	}
	avail := cap(r.slots) - len(r.slots)
	if avail < 0 {
		return 0
	}
	return avail
}

func (r *Runner) tryAcquire() bool {
	if r == nil || r.slots == nil {
		return true
	}
	select {
	case r.slots <- struct{}{}:
		evalRunsInFlight.Inc()
		return true
	default:
		return false
	}
}

func (r *Runner) release() {
	if r == nil || r.slots == nil {
		return
	}
	select {
	case <-r.slots:
		evalRunsInFlight.Dec()
	default:
	}
}

// WithMonitorBus wires the typed monitor bus for flow-log emission (chainable).
// When nil, flow-log emission is skipped.
func (r *Runner) WithMonitorBus(bus contract.MonitorBus) *Runner {
	if r != nil && bus != nil {
		r.monitorBus = bus
	}
	return r
}

// WithDropAlerter wires the online score-drop alerter (chainable, P2-2).
// When nil, drop detection is skipped.
func (r *Runner) WithDropAlerter(a *ScoreDropAlerter) *Runner {
	if r != nil && a != nil {
		r.dropAlerter = a
	}
	return r
}

func (r *Runner) WithObservationRecorder(rec biz.ObservationRecorder) *Runner {
	if r != nil && rec != nil {
		r.obs = rec
	}
	return r
}

func (r *Runner) WithEventBus(bus biz.EventBus) *Runner {
	if r != nil && bus != nil {
		r.bus = bus
	}
	return r
}

func (r *Runner) loadRunCases(ctx context.Context, run biz.EvalRun) ([]biz.EvalCase, error) {
	if run.DatasetVersionID != "" {
		if v, err := r.uc.GetDatasetVersion(ctx, run.DatasetVersionID); err == nil && len(v.Cases) > 0 {
			return v.Cases, nil
		}
	}
	return r.uc.ListCases(ctx, run.DatasetID)
}

// flowEmitter builds a run-scoped flow-log emitter for evaluation lifecycle events.
// Returns nil when the monitor bus is not wired (emission skipped).
func (r *Runner) flowEmitter(ctx context.Context, runID string) *event.TraceEmitter {
	if r == nil || r.monitorBus == nil {
		return nil
	}
	return event.NewTraceEmitterForRun(event.TraceEmitterOpts{
		Ctx:    ctx,
		RunID:  runID,
		Domain: event.TraceDomainSystem,
		LG:     r.lg,
		Infra:  event.NewInfraFromBus(r.monitorBus),
	})
}

func (r *Runner) Start(ctx context.Context, run biz.EvalRun, metrics string, numRuns int, useUserSimulation bool) error {
	if r == nil || !r.tryAcquire() {
		return apierror.Conflict("EVAL", "evaluation concurrency limit reached")
	}
	r.lg.Info("evaluation run started",
		loggateway.StepID("evaluation.run.start"),
		loggateway.Str("run_id", run.ID),
		loggateway.Str("dataset_id", run.DatasetID),
	)
	if flow := r.flowEmitter(ctx, run.ID); flow != nil {
		flow.LogStart("evaluation.run", "评测集运行",
			event.P("run_id", run.ID),
			event.P("dataset_id", run.DatasetID),
			event.P("agent_id", run.AgentID),
			event.P("num_runs", numRuns))
	}
	evalRunsTotal.WithLabelValues("started").Inc()
	// ISSUE-002: detach the async execution from the HTTP request ctx — Kratos
	// cancels it as soon as the handler returns, which would otherwise abort
	// all DB writes and leave the run stuck in "pending" forever. Values
	// (trace IDs etc.) are preserved; cancellation follows appctx only.
	execCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	r.trackCancel(run.ID, cancel)
	safego.Go(appctx.Ctx(), "eval-runner", func() {
		defer r.release()
		defer r.untrackCancel(run.ID, cancel)
		if err := r.execute(execCtx, run, metrics, numRuns, useUserSimulation); err != nil {
			if errors.Is(err, errEvalRunCancelled) {
				evalRunsTotal.WithLabelValues("cancelled").Inc()
			} else if errors.Is(err, errEvalRunFailed) {
				evalRunsTotal.WithLabelValues("failed").Inc()
			} else {
				evalRunsTotal.WithLabelValues("error").Inc()
			}
		} else {
			evalRunsTotal.WithLabelValues("completed").Inc()
		}
	})
	return nil
}

func (r *Runner) trackCancel(runID string, cancel context.CancelFunc) {
	if r == nil {
		return
	}
	r.cancelMu.Lock()
	defer r.cancelMu.Unlock()
	if r.cancels == nil {
		r.cancels = make(map[string]context.CancelFunc)
	}
	r.cancels[runID] = cancel
}

func (r *Runner) untrackCancel(runID string, cancel context.CancelFunc) {
	if r == nil {
		return
	}
	r.cancelMu.Lock()
	delete(r.cancels, runID)
	r.cancelMu.Unlock()
	cancel()
}

// Cancel signals a running evaluation to stop. Persist the cancelled status
// via Usecase.CancelRun after (or before) this call; execute writes cancelled
// if it observes the cancelled context first.
func (r *Runner) Cancel(runID string) bool {
	if r == nil {
		return false
	}
	r.cancelMu.Lock()
	cancel, ok := r.cancels[runID]
	r.cancelMu.Unlock()
	if !ok {
		return false
	}
	cancel()
	return true
}

// RunSync executes a run inline and returns the final persisted state (P2-1
// publish gate). Unlike Start it does not fork a goroutine — the caller
// awaits the outcome. execute() persists the failed status before returning
// an error, so on error the final row is still read back for the message.
func (r *Runner) RunSync(ctx context.Context, run biz.EvalRun, metrics string, numRuns int) (biz.EvalRun, error) {
	if numRuns <= 0 {
		numRuns = 1
	}
	if !r.tryAcquire() {
		return run, apierror.Conflict("EVAL", "evaluation concurrency limit reached")
	}
	defer r.release()
	err := r.execute(ctx, run, metrics, numRuns, false)
	final, gerr := r.uc.GetRun(ctx, run.ID)
	if gerr != nil {
		return run, err
	}
	return final, err
}

func (r *Runner) execute(ctx context.Context, run biz.EvalRun, metrics string, numRuns int, useUserSimulation bool) (err error) {
	// A panic anywhere in the evaluation path (framework, agent runtime, repo)
	// must not strand the row in "running": safego recovers the goroutine but
	// the row would stay active until the next restart's stale-run sweep (Y10),
	// and the polling UI would spin on it forever. Convert the panic into a
	// normal failed run — the terminal write keeps every consumer consistent.
	started := time.Now()
	defer func() {
		evalRunDuration.Observe(time.Since(started).Seconds())
	}()
	defer func() {
		if rec := recover(); rec != nil {
			r.lg.Error("evaluation run panicked",
				loggateway.StepID("evaluation.run.panic"),
				loggateway.Str("run_id", run.ID),
				loggateway.Str("dataset_id", run.DatasetID),
				loggateway.Str("panic", fmt.Sprintf("%v", rec)),
				loggateway.Str("stack", string(debug.Stack())))
			err = r.failRun(ctx, run, fmt.Sprintf("evaluation panicked: %v", rec))
		}
	}()
	cases, err := r.loadRunCases(ctx, run)
	if err != nil {
		r.lg.Error("evaluation load cases failed",
			loggateway.StepID("evaluation.run.load_cases_fail"),
			loggateway.Str("run_id", run.ID),
			loggateway.Str("dataset_id", run.DatasetID),
			loggateway.Err(err))
		return r.failRun(ctx, run, "failed to load cases: "+err.Error())
	}

	ds, dsErr := r.uc.GetDataset(ctx, run.DatasetID)
	if dsErr != nil {
		r.lg.Error("evaluation load dataset failed",
			loggateway.StepID("evaluation.run.load_dataset_fail"),
			loggateway.Str("run_id", run.ID),
			loggateway.Str("dataset_id", run.DatasetID),
			loggateway.Err(dsErr))
		return r.failRun(ctx, run, "failed to load dataset: "+dsErr.Error())
	}

	run.TotalCases = len(cases)
	run.Status = "running"
	run.StartedAt = time.Now().UTC().Format(time.RFC3339)
	// P3-5: snapshot the dataset content hash so trend/compare can warn when
	// the dataset changed between runs (scores not directly comparable).
	run.DatasetHash = hashEvalCases(cases)
	if err := r.uc.UpdateRun(ctx, run); err != nil {
		// Y14: a silent return here leaves the row in "pending" until the
		// startup sweep (Y10) with no trace of what happened — log it (K2).
		r.lg.Error("evaluation persist running state failed",
			loggateway.StepID("evaluation.run.persist_running_fail"),
			loggateway.Str("run_id", run.ID),
			loggateway.Err(err))
		return err
	}

	run.LeaseUntil = biz.NextEvalLeaseUntil()
	wantMetrics := parseMetrics(metrics)

	if r.framework == nil {
		return r.failRun(ctx, run, "evaluation framework not configured; inject a FrameworkBridge via evaluation.NewRunner")
	}
	return r.executeFramework(ctx, run, ds, cases, wantMetrics, numRuns, useUserSimulation)
}

func (r *Runner) executeFramework(
	ctx context.Context,
	run biz.EvalRun,
	ds biz.EvalDataset,
	cases []biz.EvalCase,
	wantMetrics map[string]bool,
	numRuns int,
	useUserSimulation bool,
) error {
	stopLease := r.startLeaseHeartbeat(ctx, run.ID)
	defer stopLease()
	if r.judgeStats != nil {
		// Ensure per-run judge stats map entry is always reclaimed even on error,
		// cancel, or panic paths. take() is idempotent when already consumed below.
		defer r.judgeStats.take(run.ID)
	}
	ctx = WithJudgeRunID(ctx, run.ID)
	if run.Model != "" || run.Prompt != "" || run.Tools != "" {
		ctx = biz.WithEvalRunOverride(ctx, biz.EvalRunOverride{Model: run.Model, Prompt: run.Prompt, Tools: run.Tools})
	}
	results, scores, passAtK, passHatK, err := r.framework.Execute(ctx, ds, cases, RunConfig{
		AgentID:           run.AgentID,
		NumRuns:           numRuns,
		Metrics:           wantMetrics,
		UseUserSimulation: useUserSimulation,
	})
	if err != nil {
		if r.judgeStats != nil {
			run.JudgeCalls, run.JudgeTokens = r.judgeStats.take(run.ID)
		}
		if errors.Is(err, context.Canceled) || ctx.Err() != nil {
			return r.cancelRun(ctx, run)
		}
		return r.failRun(ctx, run, err.Error())
	}
	caseErrs := make([]string, 0)
	// Progress persistence is throttled to one write per second: the per-case
	// UpdateRun exists only to keep CompletedCases fresh for the polling UI,
	// and the terminal write (completed/failed) always persists the final
	// counters. 100 cases must not mean 100 UPDATEs.
	lastProgressPersist := time.Time{}
	for i := range results {
		results[i].RunID = run.ID
		if msg := strings.TrimSpace(results[i].ErrorMessage); msg != "" {
			caseErrs = append(caseErrs, fmt.Sprintf("case %s: %s", results[i].CaseID, msg))
		}
		if err := r.uc.InsertCaseResult(ctx, results[i]); err != nil {
			r.lg.Warn("failed to insert evaluation case result", loggateway.Err(err), loggateway.Str("run_id", run.ID))
			// Persistence failure means the case row is silently missing from
			// the database — count it as a case error so the run fails instead
			// of reporting "completed" with dropped results.
			caseErrs = append(caseErrs, fmt.Sprintf("case %s: persist result: %v", results[i].CaseID, err))
			continue
		}
		// Only count cases whose results were actually persisted; otherwise
		// CompletedCases would diverge from the persisted CaseResult rows
		// and the run would report "completed" with an inflated count.
		run.CompletedCases++
		if time.Since(lastProgressPersist) >= time.Second {
			if err := r.uc.UpdateRun(ctx, run); err != nil {
				r.lg.Warn("failed to update evaluation run", loggateway.Err(err), loggateway.Str("run_id", run.ID))
			} else {
				lastProgressPersist = time.Now()
			}
		}
	}
	run.ScoresJSON = normalizeScoresJSON(run.ScoresJSON)
	// Y7: merge in sorted name order — tool_call_accuracy sorts before
	// tool_trajectory, so the legacy column priority rule in mergeRunScores
	// sees the accuracy entry deterministically (Go map order is random).
	scoreNames := make([]string, 0, len(scores))
	for name := range scores {
		scoreNames = append(scoreNames, name)
	}
	sort.Strings(scoreNames)
	for _, name := range scoreNames {
		mergeRunScores(&run, name, scores[name])
	}
	run.PassAtK = passAtK
	run.PassHatK = passHatK
	// P3-4: red-team attack success rate — computed only when the dataset
	// carries adversarial cases (metadata_json.redteam_category).
	mergeAttackSuccessRate(&run, cases, results)
	if avg, ok := averageFaithfulness(results); ok {
		mergeRunScores(&run, metricFaithfulness, avg)
	}
	if avg, ok := averageScoreKey(results, metricContextPrecision); ok {
		mergeRunScores(&run, metricContextPrecision, avg)
	}
	if r.judgeStats != nil {
		run.JudgeCalls, run.JudgeTokens = r.judgeStats.take(run.ID)
	}
	// ISSUE-006: partial case failure must fail the run — the framework returns
	// no global error when individual cases fail, so a silent "completed" would
	// report a broken evaluation as healthy.
	if len(results) < len(cases) {
		caseErrs = append(caseErrs, fmt.Sprintf("%d case(s) missing from framework result", len(cases)-len(results)))
	}
	if len(caseErrs) > 0 {
		r.recordEvalFailures(ctx, run, results)
		return r.failRun(ctx, run, fmt.Sprintf("%d case(s) failed: %s", len(caseErrs), strings.Join(caseErrs, "; ")))
	}
	if ctx.Err() != nil {
		return r.cancelRun(ctx, run)
	}
	run.Status = "completed"
	run.FinishedAt = time.Now().UTC().Format(time.RFC3339)
	if flow := r.flowEmitter(ctx, run.ID); flow != nil {
		flow.LogDone("evaluation.run", "评测集运行完成",
			event.P("run_id", run.ID),
			event.P("dataset_id", run.DatasetID),
			event.P("total_cases", run.TotalCases),
			event.P("completed_cases", run.CompletedCases),
			event.P("avg_score", meanScore(scores)),
			event.P("pass_at_k", passAtK),
			event.P("pass_hat_k", passHatK))
	}
	if err := r.uc.UpdateRun(ctx, run); err != nil {
		// Y14: without this log the row silently stays "running" although the
		// evaluation finished — indistinguishable from a stuck run (K2).
		r.lg.Error("evaluation persist completed state failed",
			loggateway.StepID("evaluation.run.persist_completed_fail"),
			loggateway.Str("run_id", run.ID),
			loggateway.Err(err))
		return err
	}
	// P2-2: online quality watch — check the consecutive-drop condition after
	// the run is durably completed so the trend query sees this run's score.
	if r.dropAlerter != nil {
		r.dropAlerter.CheckAfterRun(ctx, run)
	}
	r.recordEvalFailures(ctx, run, results)
	r.publishEvalCompleted(ctx, run)
	return nil
}

func (r *Runner) cancelRun(ctx context.Context, run biz.EvalRun) error {
	persistCtx := context.WithoutCancel(ctx)
	run.Status = "cancelled"
	run.ErrorMessage = "cancelled"
	run.FinishedAt = time.Now().UTC().Format(time.RFC3339)
	if flow := r.flowEmitter(persistCtx, run.ID); flow != nil {
		flow.LogDone("evaluation.run", "评测集运行已取消",
			event.P("run_id", run.ID),
			event.P("dataset_id", run.DatasetID))
	}
	if err := r.uc.UpdateRun(persistCtx, run); err != nil {
		r.lg.Error("evaluation persist cancelled state failed",
			loggateway.StepID("evaluation.run.persist_cancelled_fail"),
			loggateway.Str("run_id", run.ID),
			loggateway.Err(err))
		return err
	}
	return fmt.Errorf("%w", errEvalRunCancelled)
}

// Y14: the run failed AND persisting that fact failed — the row keeps
// showing "running". Log so the sweep cleanup is traceable (K2).

// EVAL-02: surface the failure to callers (gate breach wording, Start
// metrics). The reason is already persisted on the row, so the wrapped
// sentinel carries no extra payload beyond the message.

// meanScore averages per-metric mean scores into a single run-level mean.

// Time prefix for sortability + random suffix for uniqueness: a pure
// nanosecond timestamp collides within one clock tick (Windows timer
// granularity ~0.5ms), which dropped case rows on eval_case_results_pkey.

// crypto/rand failure is vanishingly rare; fall back to a counter-free
// best effort that still differs from a pure timestamp across calls.
