package heal

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"aranea-agents/internal/biz/monitor/alert"
	"aranea-agents/internal/conf"
	"aranea-agents/internal/event/contract"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"
)

// observerCleanupInterval controls how often stale cooldowns and heal events are pruned.
const observerCleanupInterval = 5 * time.Minute

// healPersistErrInterval throttles the heal-record persist-failure Error log.
// When the DB is down, every error flow event produces one failed insert;
// unthrottled, that is one Error log per event for the whole outage.
const healPersistErrInterval = 10 * time.Second

// SelfHealObserver is the self-healing implementation with circuit breaker.
//
// It observes FlowLog events, tracks auto-heal outcomes,
// fires alerts for repeated failures, and persists HealRecords.
//
// ADR-4（2026-08-20）：legacy SelfHealUsecase（Phase 1 执行器）已下线，本组件
// 为唯一自愈组件；真正的修复执行由 trpc-agent-go runtime 承担，本组件只观测与告警。
type SelfHealObserver struct {
	repo       HealRecordRepo
	engine     *RootCauseEngine
	notifier   alert.AlertNotifier
	eventSink  alert.EventSink
	monitorBus contract.MonitorBus
	lg         loggateway.Logger
	healConf   conf.RuntimeSelfHealConfig

	// healErrThrottle limits the persist-failure Error log. Only the log
	// line is throttled — every record still attempts the insert.
	healErrThrottle *loggateway.Throttle

	mu         sync.Mutex
	cooldowns  map[string]time.Time   // ruleID → last alert time
	healEvents map[string][]time.Time // stepID → timestamps of recent heal events (sliding window)
}

// SetEventSink wires an optional monitor_events writer for self-heal alerts.
func (o *SelfHealObserver) SetEventSink(sink alert.EventSink) {
	if o == nil {
		return
	}
	o.mu.Lock()
	o.eventSink = sink
	o.mu.Unlock()
}

// SetMonitorBus wires an optional MonitorBus used to emit alert notifications
// when no AlertNotifier is configured.
func (o *SelfHealObserver) SetMonitorBus(bus contract.MonitorBus) {
	if o == nil {
		return
	}
	o.mu.Lock()
	o.monitorBus = bus
	o.mu.Unlock()
}

// NewSelfHealObserver creates a new SelfHealObserver. // WIRE: needs *conf.Runtime
func NewSelfHealObserver(runtimeConf *conf.Runtime, repo HealRecordRepo, engine *RootCauseEngine, notifier alert.AlertNotifier, lg loggateway.Logger) (*SelfHealObserver, error) {
	if repo == nil {
		return nil, apierror.Internal("MONITOR", "HealRecordRepo is required")
	}
	if engine == nil {
		return nil, apierror.Internal("MONITOR", "RootCauseEngine is required")
	}
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &SelfHealObserver{
		repo:            repo,
		engine:          engine,
		notifier:        notifier,
		lg:              lg,
		healConf:        runtimeConf.SelfHealConfig(),
		healErrThrottle: loggateway.NewThrottle(healPersistErrInterval),
		cooldowns:       make(map[string]time.Time),
		healEvents:      make(map[string][]time.Time),
	}, nil
}

// ObserveFlowLogEvent processes a FlowLog event.
// REQ-SO-01: For each event with flow_phase=error, evaluate root causes and record.
// REQ-SO-02: auto_healed=true + heal_success=true → observed_healed.
// REQ-SO-03: auto_healed=true + heal_success=false → observed_failed, alert if 3+ consecutive.
// REQ-SO-04: auto_healed=false + phase=error → root cause analysis, alert if confidence >= 0.7.
func (o *SelfHealObserver) ObserveFlowLogEvent(ctx context.Context, meta map[string]any) {
	if o == nil || meta == nil {
		return
	}

	phase, _ := meta["flow_phase"].(string)
	if !strings.EqualFold(phase, "error") {
		return
	}

	stepID, _ := meta["step_id"].(string)
	traceID, _ := meta["trace_id"].(string)
	sessionID, _ := meta["session_id"].(string)
	if stepID == "" {
		return
	}

	autoHealed, _ := meta["auto_healed"].(bool)
	healSuccess, _ := meta["heal_success"].(bool)
	healStrategy, _ := meta["heal_strategy"].(string)
	healAttempts := metaInt(meta, "heal_attempts")

	now := time.Now().UTC()

	if autoHealed {
		if healSuccess {
			// REQ-SO-02: Runtime auto-heal succeeded → observed_healed
			o.recordObservation(ctx, HealRecord{
				ID:                  generateHealID(),
				TriggerType:         "auto_error_event",
				TraceID:             traceID,
				SessionID:           sessionID,
				StepID:              stepID,
				Status:              string(HealStatusObservedHealed),
				RuntimeAutoHealed:   true,
				RuntimeHealAttempts: healAttempts,
				Reason:              "runtime auto-heal succeeded",
				CreatedAt:           now.Format(time.RFC3339),
				Metadata:            meta,
			})
			// Reset consecutive failure count for this step
			o.mu.Lock()
			delete(o.healEvents, stepID)
			o.mu.Unlock()
		} else {
			// REQ-SO-03: Runtime auto-heal failed → observed_failed
			o.recordObservation(ctx, HealRecord{
				ID:                  generateHealID(),
				TriggerType:         "auto_error_event",
				TraceID:             traceID,
				SessionID:           sessionID,
				StepID:              stepID,
				Status:              string(HealStatusObservedFailed),
				RuntimeAutoHealed:   true,
				RuntimeHealAttempts: healAttempts,
				Reason:              "runtime auto-heal failed",
				CreatedAt:           now.Format(time.RFC3339),
				Metadata:            meta,
			})

			// Track heal events in sliding window and fire alert if threshold exceeded
			o.mu.Lock()
			o.healEvents[stepID] = append(o.healEvents[stepID], now)
			// Prune events outside the window
			windowStart := now.Add(-o.healConf.CircuitBreakerWindow)
			pruned := make([]time.Time, 0, len(o.healEvents[stepID]))
			for _, t := range o.healEvents[stepID] {
				if !t.Before(windowStart) {
					pruned = append(pruned, t)
				}
			}
			o.healEvents[stepID] = pruned
			// Remove stepID key if empty to prevent map growth
			if len(pruned) == 0 {
				delete(o.healEvents, stepID)
			}
			countInWindow := len(pruned)
			o.mu.Unlock()

			if countInWindow >= int(o.healConf.CircuitBreakerThreshold) {
				ruleID := "rc-repeated-auto-heal-failure"
				if o.checkAndSetCooldown(ruleID, "critical") {
					o.fireCircuitOpenAlert(ctx, ruleID, stepID, sessionID, "Runtime auto-heal has failed repeatedly in sliding window ("+healStrategy+")", "critical", meta)
				}
			}
		}
		return
	}

	// REQ-SO-04: Runtime did not attempt heal → run root cause analysis
	causes := o.engine.Evaluate(ctx, stepID, "error", meta)
	if len(causes) == 0 {
		return
	}

	best := o.pickBestCause(causes)
	if best == nil {
		return
	}

	o.recordObservation(ctx, HealRecord{
		ID:                  generateHealID(),
		RuleID:              best.RuleID,
		TriggerType:         "auto_error_event",
		TraceID:             traceID,
		SessionID:           sessionID,
		StepID:              stepID,
		FixAction:           best.FixAction,
		Confidence:          best.Confidence,
		Status:              string(HealStatusObservedFailed),
		RuntimeAutoHealed:   false,
		RuntimeHealAttempts: 0,
		Reason:              best.RootCause,
		CreatedAt:           now.Format(time.RFC3339),
		Metadata:            meta,
	})

	if best.Confidence >= o.healConf.MinConfidence {
		if o.checkAndSetCooldown(best.RuleID, best.Severity) {
			o.fireAlert(ctx, best.RuleID, stepID, sessionID, best.RootCause, best.Severity, meta)
		}
	}
}

// StartEventDrivenObservation subscribes to FlowLog error events and observes them.
// It subscribes to the provided MonitorBuses and processes FlowLog events through
// ObserveFlowLogEvent.
//
// Phase 5 Blocker F: migrated from legacy Envelope-based contract.Bus to typed
// contract.MonitorBus. The filter at the bus level accepts only FlowLog events,
// preventing non-matching events from filling the queue.
func (o *SelfHealObserver) StartEventDrivenObservation(ctx context.Context, buses ...contract.MonitorBus) {
	// Periodic cleanup of stale cooldowns and heal events to prevent unbounded map growth.
	safego.Go(ctx, "self-heal-observer-cleanup", func() {
		ticker := time.NewTicker(observerCleanupInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				o.pruneStaleCooldowns()
				o.pruneStaleHealEvents()
			}
		}
	})

	opts := contract.MonitorSubscribeOptions{
		BufferSize: 1024,
		GlobalMode: true,
		Filter: func(ev contract.MonitorEvent) bool {
			return ev.Type == contract.MonitorEventTypeFlowLog
		},
	}
	for i, bus := range buses {
		if bus == nil {
			continue
		}
		o.mu.Lock()
		if o.monitorBus == nil {
			o.monitorBus = bus
		}
		o.mu.Unlock()
		name := "self-heal-observer"
		if len(buses) > 1 {
			name = fmt.Sprintf("self-heal-observer-%d", i)
		}
		ch, unsub := bus.Subscribe(opts)
		safego.Go(ctx, name, func() {
			defer unsub()
			for {
				select {
				case <-ctx.Done():
					return
				case ev, ok := <-ch:
					if !ok {
						return
					}
					o.ObserveFlowLogEvent(ctx, ev.Metadata)
				}
			}
		})
	}
}

// GetHealStats returns aggregated heal statistics.
// Uses pagination to iterate all records, ensuring accurate rates even when
// total records exceed a single page. The previous implementation used
// Limit:1000 which caused SuccessRate to be understated when TotalHeals > 1000
// (successCount was from truncated Items but TotalHeals reflected the full count).
func (o *SelfHealObserver) GetHealStats(ctx context.Context) (HealStats, error) {
	if o == nil || o.repo == nil {
		return HealStats{}, nil
	}
	if agg, ok := o.repo.(HealStatsAggregator); ok {
		return agg.AggregateHealStats(ctx)
	}

	const pageSize = 500
	var stats HealStats
	successCount := 0
	failByRule := make(map[string]int)
	offset := 0

	for {
		result, err := o.repo.ListHealRecords(ctx, HealRecordQuery{
			Limit:  pageSize,
			Offset: offset,
		})
		if err != nil {
			return HealStats{}, err
		}

		// Set total from the first page (repo returns actual total count)
		if offset == 0 {
			stats.TotalHeals = result.Total
		}

		for _, r := range result.Items {
			if r.Status == string(HealStatusObservedHealed) || r.Status == string(HealStatusApplied) {
				successCount++
			}
			if r.Status == string(HealStatusObservedFailed) || r.Status == string(HealStatusFailed) {
				if r.RuleID != "" {
					failByRule[r.RuleID]++
				}
			}
		}

		if len(result.Items) < pageSize {
			break
		}
		offset += pageSize
	}

	if stats.TotalHeals > 0 {
		stats.SuccessRate = float64(successCount) / float64(stats.TotalHeals)
		if stats.SuccessRate > 1 {
			stats.SuccessRate = 1
		}
	}

	// Top 5 failing rules
	for ruleID, count := range failByRule {
		stats.TopFailRules = append(stats.TopFailRules, RuleFailCount{RuleID: ruleID, Count: count})
	}
	// Sort by count descending, keep top 5
	for i := 0; i < len(stats.TopFailRules); i++ {
		for j := i + 1; j < len(stats.TopFailRules); j++ {
			if stats.TopFailRules[j].Count > stats.TopFailRules[i].Count {
				stats.TopFailRules[i], stats.TopFailRules[j] = stats.TopFailRules[j], stats.TopFailRules[i]
			}
		}
	}
	if len(stats.TopFailRules) > 5 {
		stats.TopFailRules = stats.TopFailRules[:5]
	}

	return stats, nil
}

// ListHealRecords returns paginated heal records from persistent storage.
func (o *SelfHealObserver) ListHealRecords(ctx context.Context, query HealRecordQuery) (HealRecordListResult, error) {
	if o == nil || o.repo == nil {
		return HealRecordListResult{}, nil
	}
	return o.repo.ListHealRecords(ctx, query)
}

func (o *SelfHealObserver) recordObservation(ctx context.Context, record HealRecord) {
	if o == nil || o.repo == nil {
		return
	}
	if err := o.repo.InsertHealRecord(ctx, record); err != nil {
		ok, suppressed := o.healErrThrottle.Allow()
		if !ok {
			return
		}
		fields := []loggateway.Field{
			loggateway.StepID("monitor.heal_record_persist_fail"),
			loggateway.Str("rule_id", record.RuleID),
			loggateway.Err(err),
		}
		if suppressed > 0 {
			fields = append(fields, loggateway.Int("suppressed", suppressed))
		}
		o.lg.Error("SelfHealObserver: failed to persist heal record", fields...)
	}
}

func (o *SelfHealObserver) fireAlert(ctx context.Context, ruleID, stepID, sessionID, rootCause, severity string, meta map[string]any) {
	o.lg.Warn("SelfHealObserver: firing alert for unhealed/repeated-failure error",
		loggateway.StepID("monitor.heal_alert_fired"),
		loggateway.Str("rule_id", ruleID),
		loggateway.Str("step_id", stepID),
		loggateway.Str("severity", severity))

	// Record alert_fired status
	now := time.Now().UTC()
	o.recordObservation(ctx, HealRecord{
		ID:          generateHealID(),
		RuleID:      ruleID,
		TriggerType: "auto_repeated_failure",
		TraceID:     metaStr(meta, "trace_id"),
		SessionID:   sessionID,
		StepID:      stepID,
		Status:      string(HealStatusAlertFired),
		Reason:      rootCause,
		CreatedAt:   now.Format(time.RFC3339),
		Metadata:    meta,
	})

	// Cooldown is set atomically by checkAndSetCooldown before calling fireAlert.

	payload := map[string]any{
		"source":     "self_heal",
		"rule_id":    ruleID,
		"step_id":    stepID,
		"session_id": sessionID,
		"root_cause": rootCause,
		"severity":   severity,
	}
	name := "Self-heal alert: " + ruleID
	o.emitAlertEvent(ctx, ruleID, name, rootCause, payload)

	// Notify via AlertNotifier
	if o.notifier != nil {
		o.notifier.Notify(ctx, alert.AlertRule{
			ID:       ruleID,
			Name:     name,
			Severity: severity,
		}, payload)
	}
}

// fireCircuitOpenAlert fires a circuit-open alert and emits a heal_circuit_open FlowLog event.
func (o *SelfHealObserver) fireCircuitOpenAlert(ctx context.Context, ruleID, stepID, sessionID, rootCause, severity string, meta map[string]any) {
	o.lg.Warn("SelfHealObserver: circuit breaker open - too many heal events in sliding window",
		loggateway.StepID("monitor.heal_circuit_open"),
		loggateway.Str("rule_id", ruleID),
		loggateway.Str("step_id", stepID),
		loggateway.Str("severity", severity),
		loggateway.Int("threshold", int(o.healConf.CircuitBreakerThreshold)),
		loggateway.Int64("window_ms", o.healConf.CircuitBreakerWindow.Milliseconds()))

	// Record circuit_open status
	now := time.Now().UTC()
	o.recordObservation(ctx, HealRecord{
		ID:          generateHealID(),
		RuleID:      ruleID,
		TriggerType: "circuit_breaker_open",
		TraceID:     metaStr(meta, "trace_id"),
		SessionID:   sessionID,
		StepID:      stepID,
		Status:      string(HealStatusAlertFired),
		Reason:      "circuit breaker open: " + rootCause,
		CreatedAt:   now.Format(time.RFC3339),
		Metadata:    meta,
	})

	// Cooldown is set atomically by checkAndSetCooldown before calling fireCircuitOpenAlert.

	payload := map[string]any{
		"source":           "self_heal",
		"rule_id":          ruleID,
		"step_id":          stepID,
		"session_id":       sessionID,
		"root_cause":       rootCause,
		"severity":         severity,
		"circuit_breaker":  true,
		"window":           o.healConf.CircuitBreakerWindow.String(),
		"threshold":        o.healConf.CircuitBreakerThreshold,
		"auto_reset_after": o.healConf.CircuitBreakerResetAfter.String(),
	}
	name := "Circuit breaker open: " + ruleID
	o.emitAlertEvent(ctx, ruleID, name, "circuit breaker open: "+rootCause, payload)

	// Notify via AlertNotifier
	if o.notifier != nil {
		o.notifier.Notify(ctx, alert.AlertRule{
			ID:       ruleID,
			Name:     name,
			Severity: severity,
		}, payload)
	}
}

// emitAlertEvent persists an alert.fired monitor_events row (so self-heal
// alerts are never silently dropped when webhook/channel targets are empty)
// and publishes a MonitorEvent when no AlertNotifier is wired.
func (o *SelfHealObserver) emitAlertEvent(ctx context.Context, ruleID, name, description string, payload map[string]any) {
	o.mu.Lock()
	sink := o.eventSink
	bus := o.monitorBus
	o.mu.Unlock()

	if sink == nil {
		if repoSink, ok := o.repo.(alert.EventSink); ok {
			sink = repoSink
		}
	}
	if sink != nil {
		metaJSON := "{}"
		if raw, err := json.Marshal(payload); err == nil {
			metaJSON = string(raw)
		}
		if err := sink.RecordAlertEvent(ctx, "alert.fired", name, description, "error", metaJSON); err != nil {
			o.lg.Warn("SelfHealObserver: failed to persist alert.fired monitor event",
				loggateway.StepID("monitor.heal_alert_event_persist_fail"),
				loggateway.Str("rule_id", ruleID),
				loggateway.Err(err))
		}
	}
	if o.notifier == nil && bus != nil {
		ev := contract.NewMonitorEvent(contract.MonitorEventTypeAlertNotify, "self_heal")
		ev.Metadata = make(map[string]any, len(payload)+3)
		for k, v := range payload {
			ev.Metadata[k] = v
		}
		ev.Metadata["event_type"] = "alert.fired"
		ev.Metadata["name"] = name
		ev.Metadata["status"] = "error"
		bus.Publish(ctx, ev)
	}
}

// checkAndSetCooldown atomically checks the cooldown and, if allowed, sets it.
// Returns true if the alert may fire (cooldown was not active and is now set).
// REQ-SO-08: Cooldown is severity-dependent.
//
// This replaces the previous checkCooldown + fireAlert.setCooldown sequence
// which had a TOCTOU race: between the unlock in checkCooldown and the re-lock
// in fireAlert, another goroutine could also pass the check and fire a
// duplicate alert before either sets the cooldown.
func (o *SelfHealObserver) checkAndSetCooldown(ruleID, severity string) bool {
	if o == nil {
		return false
	}
	o.mu.Lock()
	defer o.mu.Unlock()

	cooldown := o.severityCooldown(severity)
	if last, ok := o.cooldowns[ruleID]; ok {
		if time.Since(last) <= cooldown {
			return false
		}
	}
	o.cooldowns[ruleID] = time.Now().UTC()
	return true
}

// checkCooldown returns true if the rule can fire an alert (not in cooldown).
// REQ-SO-08: Cooldown is severity-dependent.
//
// Deprecated: Use checkAndSetCooldown to avoid the TOCTOU race between
// checking and setting the cooldown. Kept only for DiagnoseAndObserve which
// still uses the check-then-set pattern via fireAlert.
func (o *SelfHealObserver) checkCooldown(ruleID, severity string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()

	cooldown := o.severityCooldown(severity)

	if last, ok := o.cooldowns[ruleID]; ok {
		return time.Since(last) > cooldown
	}
	return true
}

// severityCooldown returns the cooldown duration for the given severity level
// using the observer's resolved config.
func (o *SelfHealObserver) severityCooldown(severity string) time.Duration {
	switch severity {
	case "critical":
		return o.healConf.SeverityCooldownCritical
	case "high":
		return o.healConf.SeverityCooldownHigh
	case "low":
		return o.healConf.SeverityCooldownLow
	default:
		return o.healConf.SeverityCooldownMedium
	}
}

// DiagnoseAndObserve runs diagnose → root-cause analysis → observe cycle.
// Instead of applying fix actions (which the runtime handles), it observes
// the outcome and fires alerts for unhealed errors.
func (o *SelfHealObserver) DiagnoseAndObserve(ctx context.Context, traceID, sessionID, stepID, triggerType string, contextMinutes int32) (*HealRecord, error) {
	if o == nil {
		return nil, apierror.Internal("MONITOR", "SelfHealObserver is nil")
	}

	// Run root cause analysis using the engine
	causes := o.engine.Evaluate(ctx, stepID, "error", map[string]any{
		"trace_id":   traceID,
		"session_id": sessionID,
		"step_id":    stepID,
	})

	now := time.Now().UTC()
	record := &HealRecord{
		ID:          generateHealID(),
		TriggerType: triggerType,
		TraceID:     traceID,
		SessionID:   sessionID,
		StepID:      stepID,
		CreatedAt:   now.Format(time.RFC3339),
	}

	if len(causes) == 0 {
		record.Status = string(HealStatusSkippedNoAction)
		record.Reason = "no root causes identified"
		o.recordObservation(ctx, *record)
		return record, nil
	}

	best := o.pickBestCause(causes)
	if best == nil {
		record.Status = string(HealStatusSkippedNoAction)
		record.Reason = "no actionable root cause found"
		o.recordObservation(ctx, *record)
		return record, nil
	}

	record.RuleID = best.RuleID
	record.Confidence = best.Confidence
	record.FixAction = best.FixAction
	record.Metadata = best.Metadata
	record.RuntimeAutoHealed = best.RuntimeAutoHealed
	record.RuntimeHealAttempts = best.RuntimeHealAttempts

	if best.RuntimeAutoHealed {
		// Runtime already attempted auto-heal
		if best.Confidence >= o.healConf.MinConfidence {
			record.Status = string(HealStatusObservedHealed)
			record.Reason = "runtime auto-heal observed, root cause identified"
		} else {
			record.Status = string(HealStatusObservedFailed)
			record.Reason = "runtime auto-heal observed but low confidence"
		}
	} else {
		// No runtime auto-heal attempted → observe as failed
		record.Status = string(HealStatusObservedFailed)
		record.Reason = best.RootCause

		// Fire alert for unhealed error if confidence is high enough
		if best.Confidence >= o.healConf.MinConfidence {
			if o.checkAndSetCooldown(best.RuleID, best.Severity) {
				o.fireAlert(ctx, best.RuleID, stepID, sessionID, best.RootCause, best.Severity, best.Metadata)
			}
		}
	}

	o.recordObservation(ctx, *record)
	return record, nil
}

func (o *SelfHealObserver) pickBestCause(causes []RootCauseResult) *RootCauseResult {
	var best *RootCauseResult
	for i := range causes {
		c := &causes[i]
		if best == nil || c.Confidence > best.Confidence {
			best = c
		}
	}
	return best
}

// pruneStaleCooldowns removes cooldown entries that have expired more than
// twice the maximum cooldown duration (critical=30min), preventing unbounded
// map growth while ensuring no active cooldown is prematurely deleted.
func (o *SelfHealObserver) pruneStaleCooldowns() {
	if o == nil {
		return
	}
	now := time.Now().UTC()
	// Use the true longest cooldown across all severities so longer low/medium
	// cooldowns are not prematurely deleted when critical has a shorter cooldown.
	maxCooldown := o.severityCooldown("critical")
	for _, sev := range []string{"high", "medium", "low"} {
		if d := o.severityCooldown(sev); d > maxCooldown {
			maxCooldown = d
		}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	for ruleID, lastTime := range o.cooldowns {
		if now.Sub(lastTime) > maxCooldown*2 {
			delete(o.cooldowns, ruleID)
		}
	}
}

func metaInt(meta map[string]any, key string) int {
	switch v := meta[key].(type) {
	case int:
		return v
	case int32:
		return int(v)
	case int64:
		return int(v)
	case float64:
		return int(v)
	default:
		return 0
	}
}

// pruneStaleHealEvents removes heal event timestamps outside the circuit
// breaker window and deletes empty stepID keys.
func (o *SelfHealObserver) pruneStaleHealEvents() {
	if o == nil {
		return
	}
	now := time.Now().UTC()
	o.mu.Lock()
	defer o.mu.Unlock()
	windowStart := now.Add(-o.healConf.CircuitBreakerWindow)
	for stepID, events := range o.healEvents {
		pruned := make([]time.Time, 0, len(events))
		for _, t := range events {
			if !t.Before(windowStart) {
				pruned = append(pruned, t)
			}
		}
		if len(pruned) == 0 {
			delete(o.healEvents, stepID)
		} else {
			o.healEvents[stepID] = pruned
		}
	}
}
