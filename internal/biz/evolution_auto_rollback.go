package biz

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"
)

const (
	// EvoMetaAutoRollbackReason records the deterministic audit reason when a
	// guardrail auto-rollback reverts an applied evolution suggestion.
	EvoMetaAutoRollbackReason = "auto_rollback_reason"
	// EvoMetaPreApplyQualityBaseline records the agent's pre-apply quality baseline
	// JSON snapshot captured at ApplySuggestion time.
	EvoMetaPreApplyQualityBaseline = "pre_apply_quality_baseline"

	autoRollbackActor            = "system:evolution_guardrail"
	autoRollbackPreWindowDays    = 30
	autoRollbackMaxAppliedScan   = 500
	defaultGuardrailMinSamples   = 100
)

// preApplyQualityBaseline is stored in EvoMetaPreApplyQualityBaseline when available.
type preApplyQualityBaseline struct {
	ToolSuccessRate  float64 `json:"tool_success_rate"`
	RetrievalQuality float64 `json:"retrieval_quality"`
	CapturedAt       string  `json:"captured_at"`
}

// AutoRollbackResult summarizes a single applied suggestion's guardrail evaluation.
type AutoRollbackResult struct {
	AgentID          string  `json:"agent_id"`
	SuggestionID     string  `json:"suggestion_id"`
	PreQuality       float64 `json:"pre_quality"`
	PostQuality      float64 `json:"post_quality"`
	DeclinePercent   float64 `json:"decline_percent"`
	ThresholdPercent int     `json:"threshold_percent"`
	PostSamples      int     `json:"post_samples"`
	MinSamples       int     `json:"min_samples"`
	RolledBack       bool    `json:"rolled_back"`
	Reason           string  `json:"reason"`
}

// rollbackSuggestionWithAudit restores pre-apply prompt files and transitions the
// suggestion to rolled_back while recording actor and audit reason on the CAS update.
func (uc *EvolutionUsecase) rollbackSuggestionWithAudit(
	ctx context.Context,
	agentID string,
	suggestionID string,
	actor string,
	reason string,
) (EvolutionSuggestion, error) {
	agentID = strings.TrimSpace(agentID)
	suggestionID = strings.TrimSpace(suggestionID)
	if agentID == "" || suggestionID == "" {
		return EvolutionSuggestion{}, apierror.BadRequest("EVOLUTION", "agent_id and suggestion_id are required")
	}
	s, err := uc.GetSuggestionByID(ctx, suggestionID)
	if err != nil {
		return EvolutionSuggestion{}, err
	}
	if s.AgentID != agentID {
		return EvolutionSuggestion{}, apierror.NotFound("EVOLUTION", "suggestion not found for this agent")
	}
	if s.Status != EvolutionStatusApplied {
		return EvolutionSuggestion{}, apierror.BadRequest("EVOLUTION", "only applied suggestions can be rolled back")
	}
	if _, err := uc.evolutionSM.Transition(ParseEvolutionState(s.Status), EvolutionEventRollback); err != nil {
		return EvolutionSuggestion{}, apierror.BadRequest("EVOLUTION", "invalid status transition from "+s.Status+" to rolled_back")
	}
	if s.PreApplySnapshot == "" {
		return EvolutionSuggestion{}, apierror.BadRequest("EVOLUTION", "no pre-apply snapshot available for rollback")
	}
	var snapshot map[string]string
	if err := json.Unmarshal([]byte(s.PreApplySnapshot), &snapshot); err != nil {
		return EvolutionSuggestion{}, apierror.BadRequest("EVOLUTION", "invalid pre-apply snapshot data")
	}
	createdByApply := map[string]bool{}
	for _, n := range s.CreatedFiles {
		createdByApply[n] = true
	}
	files, err := uc.agents.ListAgentPromptFiles(ctx, agentID)
	if err != nil {
		return EvolutionSuggestion{}, err
	}
	kept := files[:0]
	present := make(map[string]bool, len(files))
	for _, f := range files {
		if createdByApply[f.Name] {
			continue
		}
		if content, ok := snapshot[f.Name]; ok {
			f.Body = content
		}
		present[f.Name] = true
		kept = append(kept, f)
	}
	files = kept
	// Restore snapshot files that were deleted after apply in deterministic order.
	var missingNames []string
	for name := range snapshot {
		if !present[name] && !createdByApply[name] {
			missingNames = append(missingNames, name)
		}
	}
	sort.Strings(missingNames)
	nextSort := len(files) * 10
	for _, name := range missingNames {
		nextSort += 10
		files = append(files, AgentPromptFile{
			AgentID:   agentID,
			Name:      name,
			Body:      snapshot[name],
			SortOrder: nextSort,
		})
	}
	markRolledBack := func(c context.Context) error {
		ok, err := uc.store.UpdateStatusCAS(c, suggestionID, []string{EvolutionStatusApplied}, EvolutionStatusRolledBack, actor, reason)
		if err != nil {
			return err
		}
		if !ok {
			return apierror.Conflict("EVOLUTION", "suggestion %s status changed concurrently; retry", suggestionID)
		}
		if strings.TrimSpace(reason) != "" {
			if merr := uc.store.UpdateMetadataKey(c, suggestionID, EvoMetaAutoRollbackReason, reason); merr != nil && uc.lg != nil {
				uc.lg.Warn("failed to record auto-rollback reason metadata", loggateway.Str("suggestion_id", suggestionID), loggateway.Err(merr))
			}
		}
		return nil
	}
	if uc.txProvider != nil {
		err := uc.txProvider.ExecInTx(ctx, func(txCtx context.Context) error {
			if _, err := uc.agents.ReplaceAgentPromptFiles(txCtx, agentID, files); err != nil {
				return err
			}
			return markRolledBack(txCtx)
		})
		if err != nil {
			return EvolutionSuggestion{}, err
		}
		return uc.GetSuggestionByID(ctx, suggestionID)
	}
	// Non-transactional path: claim the CAS transition BEFORE mutating prompt files
	// so a concurrent rollback loser never overwrites files with a stale snapshot.
	if err := markRolledBack(ctx); err != nil {
		return EvolutionSuggestion{}, err
	}
	if _, err := uc.agents.ReplaceAgentPromptFiles(ctx, agentID, files); err != nil {
		return EvolutionSuggestion{}, err
	}
	return uc.GetSuggestionByID(ctx, suggestionID)
}

func (uc *EvolutionUsecase) capturePreApplyQualityBaseline(ctx context.Context, agentID, suggestionID string) {
	if uc.metricsRepo == nil || strings.TrimSpace(agentID) == "" || strings.TrimSpace(suggestionID) == "" {
		return
	}
	since := time.Now().UTC().AddDate(0, 0, -autoRollbackPreWindowDays)
	toolRate, _, err1 := uc.metricsRepo.GetToolSuccessRate(ctx, agentID, since)
	retRate, _, err2 := uc.metricsRepo.GetRetrievalQuality(ctx, agentID, since)
	if err1 != nil && err2 != nil {
		return
	}
	if toolRate <= 0 && retRate <= 0 {
		return
	}
	raw, err := json.Marshal(preApplyQualityBaseline{
		ToolSuccessRate:  toolRate,
		RetrievalQuality: retRate,
		CapturedAt:       time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		return
	}
	_ = uc.store.UpdateMetadataKey(ctx, suggestionID, EvoMetaPreApplyQualityBaseline, string(raw))
}

// CheckAndAutoRollbackDeclinedSuggestions scans all currently applied agent evolution
// suggestions, evaluates each against its agent's GuardrailRollbackOnDeclinePercent
// and GuardrailMinDataPoints, and automatically rolls back any suggestion whose
// post-apply quality declined at or beyond the configured threshold.
func (uc *EvolutionUsecase) CheckAndAutoRollbackDeclinedSuggestions(ctx context.Context) ([]AutoRollbackResult, error) {
	if uc == nil || uc.store == nil || uc.metricsRepo == nil || uc.agents == nil {
		return nil, nil
	}
	appliedRows, err := uc.store.ListByTargetAndAction(
		ctx,
		string(EvolutionTargetAgent),
		"",
		string(EvolutionActionEvolve),
		"",
		EvolutionStatusApplied,
		autoRollbackMaxAppliedScan,
		0,
	)
	if err != nil {
		return nil, err
	}
	// Sort newest applied suggestion first so LIFO rollback order is preserved per agent.
	sort.SliceStable(appliedRows, func(i, j int) bool {
		ti := effectiveAppliedAt(appliedRows[i])
		tj := effectiveAppliedAt(appliedRows[j])
		if !ti.Equal(tj) {
			return ti.After(tj)
		}
		if !appliedRows[i].CreatedAt.Equal(appliedRows[j].CreatedAt) {
			return appliedRows[i].CreatedAt.After(appliedRows[j].CreatedAt)
		}
		return appliedRows[i].ID > appliedRows[j].ID
	})

	results := make([]AutoRollbackResult, 0, len(appliedRows))
	rolledBackAgents := make(map[string]bool)
	for i := range appliedRows {
		agentID := strings.TrimSpace(appliedRows[i].TargetID)
		if agentID != "" && rolledBackAgents[agentID] {
			results = append(results, AutoRollbackResult{
				AgentID:      agentID,
				SuggestionID: appliedRows[i].ID,
				Reason:       "newer_suggestion_rolled_back",
			})
			continue
		}
		res, evalErr := uc.EvaluateAppliedSuggestionGuardrail(ctx, appliedRows[i])
		if evalErr != nil {
			if uc.lg != nil {
				uc.lg.Warn("evolution guardrail evaluation failed",
					loggateway.StepID("evolution.auto_rollback"),
					loggateway.Str("agent_id", appliedRows[i].TargetID),
					loggateway.Str("suggestion_id", appliedRows[i].ID),
					loggateway.Err(evalErr))
			}
			continue
		}
		if res.RolledBack && agentID != "" {
			rolledBackAgents[agentID] = true
		}
		results = append(results, res)
	}
	return results, nil
}

func effectiveAppliedAt(row UnifiedEvolutionSuggestion) time.Time {
	if row.AppliedAt != nil && !row.AppliedAt.IsZero() {
		return *row.AppliedAt
	}
	return row.CreatedAt
}

// EvaluateAppliedSuggestionGuardrail compares post-apply vs pre-apply quality metrics
// for one applied suggestion and invokes Rollback when decline >= GuardrailRollbackOnDeclinePercent.
func (uc *EvolutionUsecase) EvaluateAppliedSuggestionGuardrail(
	ctx context.Context,
	row UnifiedEvolutionSuggestion,
) (AutoRollbackResult, error) {
	agentID := strings.TrimSpace(row.TargetID)
	res := AutoRollbackResult{
		AgentID:      agentID,
		SuggestionID: row.ID,
	}
	if agentID == "" || row.Status != EvolutionStatusApplied {
		res.Reason = "not_applied"
		return res, nil
	}

	settings, err := uc.agents.GetAgentRuntimeSettings(ctx, agentID)
	if err != nil {
		settings = DefaultAgentRuntimeSettings()
	}
	threshold := settings.GuardrailRollbackOnDeclinePercent
	if threshold <= 0 {
		res.Reason = "guardrail_disabled"
		return res, nil
	}
	minSamples := settings.GuardrailMinDataPoints
	if minSamples <= 0 {
		minSamples = defaultGuardrailMinSamples
	}
	res.ThresholdPercent = threshold
	res.MinSamples = minSamples

	appliedAt := row.CreatedAt
	if row.AppliedAt != nil && !row.AppliedAt.IsZero() {
		appliedAt = *row.AppliedAt
	}
	if appliedAt.IsZero() {
		appliedAt = time.Now().UTC()
	}

	postEpisodes, err := uc.metricsRepo.GetEpisodeCount(ctx, agentID, appliedAt)
	if err != nil {
		return res, err
	}
	res.PostSamples = postEpisodes
	if postEpisodes < minSamples {
		res.Reason = "insufficient_samples"
		return res, nil
	}

	preQuality, okPre, preHasTool, preHasRet, err := uc.computePreApplyQuality(ctx, row, agentID, appliedAt)
	if err != nil {
		return res, err
	}
	postQuality, okPost, err := uc.computePostApplyQuality(ctx, agentID, appliedAt, preHasTool, preHasRet)
	if err != nil {
		return res, err
	}
	res.PreQuality = preQuality
	res.PostQuality = postQuality
	if !okPre || !okPost || preQuality <= 0 {
		res.Reason = "insufficient_quality_baseline"
		return res, nil
	}

	declinePct := ((preQuality - postQuality) / preQuality) * 100.0
	declinePct = math.Round(declinePct*10) / 10
	res.DeclinePercent = declinePct

	if declinePct < float64(threshold) {
		res.Reason = "within_guardrail"
		return res, nil
	}

	auditReason := fmt.Sprintf("auto_rollback: quality declined by %.1f%% >= threshold %d%%", declinePct, threshold)
	if _, rbErr := uc.rollbackSuggestionWithAudit(ctx, agentID, row.ID, autoRollbackActor, auditReason); rbErr != nil {
		return res, rbErr
	}
	res.RolledBack = true
	res.Reason = auditReason
	if uc.lg != nil {
		uc.lg.Warn("evolution suggestion auto-rolled back by guardrail",
			loggateway.StepID("evolution.auto_rollback"),
			loggateway.Str("agent_id", agentID),
			loggateway.Str("suggestion_id", row.ID),
			loggateway.Str("reason", auditReason))
	}
	return res, nil
}

func (uc *EvolutionUsecase) computePostApplyQuality(ctx context.Context, agentID string, appliedAt time.Time, allowZeroTool, allowZeroRet bool) (float64, bool, error) {
	toolRate, toolSeries, err1 := uc.metricsRepo.GetToolSuccessRate(ctx, agentID, appliedAt)
	retRate, retSeries, err2 := uc.metricsRepo.GetRetrievalQuality(ctx, agentID, appliedAt)
	if err1 != nil && err2 != nil {
		return 0, false, err1
	}
	appliedDate := appliedAt.UTC().Format("2006-01-02")
	tVal, tOK := metricRateOrSeries(toolRate, toolSeries, func(d string) bool { return d >= appliedDate }, err1 == nil, allowZeroTool)
	rVal, rOK := metricRateOrSeries(retRate, retSeries, func(d string) bool { return d >= appliedDate }, err2 == nil, allowZeroRet)
	q, ok := combineQualityMetrics(tVal, tOK, rVal, rOK)
	return q, ok, nil
}

func (uc *EvolutionUsecase) computePreApplyQuality(ctx context.Context, row UnifiedEvolutionSuggestion, agentID string, appliedAt time.Time) (float64, bool, bool, bool, error) {
	if raw := strings.TrimSpace(row.MetaString(EvoMetaPreApplyQualityBaseline)); raw != "" {
		var b preApplyQualityBaseline
		if json.Unmarshal([]byte(raw), &b) == nil {
			hasTool := b.ToolSuccessRate > 0
			hasRet := b.RetrievalQuality > 0
			if q, ok := combineQualityMetrics(b.ToolSuccessRate, hasTool, b.RetrievalQuality, hasRet); ok {
				return q, true, hasTool, hasRet, nil
			}
		}
	}
	preSince := appliedAt.AddDate(0, 0, -autoRollbackPreWindowDays)
	toolRate, toolSeries, err1 := uc.metricsRepo.GetToolSuccessRate(ctx, agentID, preSince)
	retRate, retSeries, err2 := uc.metricsRepo.GetRetrievalQuality(ctx, agentID, preSince)
	if err1 != nil && err2 != nil {
		return 0, false, false, false, err1
	}
	appliedDate := appliedAt.UTC().Format("2006-01-02")
	tVal, tOK := seriesAverageOrFallback(toolSeries, func(d string) bool { return d < appliedDate }, toolRate, err1 == nil)
	rVal, rOK := seriesAverageOrFallback(retSeries, func(d string) bool { return d < appliedDate }, retRate, err2 == nil)
	q, ok := combineQualityMetrics(tVal, tOK, rVal, rOK)
	return q, ok, tOK, rOK, nil
}

func metricRateOrSeries(rate float64, series []MetricDataPoint, match func(string) bool, ok bool, allowZero bool) (float64, bool) {
	if !ok {
		return 0, false
	}
	if rate > 0 {
		return rate, true
	}
	if avg, found := seriesAverage(series, match); found {
		return avg, true
	}
	if allowZero && rate >= 0 {
		return rate, true
	}
	return 0, false
}

func seriesAverageOrFallback(series []MetricDataPoint, match func(string) bool, fallback float64, ok bool) (float64, bool) {
	if !ok {
		return 0, false
	}
	if avg, found := seriesAverage(series, match); found {
		return avg, true
	}
	if fallback > 0 {
		return fallback, true
	}
	return 0, false
}

func seriesAverage(series []MetricDataPoint, match func(string) bool) (float64, bool) {
	var sum float64
	var count int
	for _, pt := range series {
		if match != nil && pt.Date != "" && !match(pt.Date) {
			continue
		}
		sum += pt.Value
		count++
	}
	if count == 0 {
		return 0, false
	}
	return sum / float64(count), true
}

func combineQualityMetrics(toolVal float64, toolOK bool, retVal float64, retOK bool) (float64, bool) {
	switch {
	case toolOK && retOK:
		return (toolVal + retVal) / 2.0, true
	case toolOK:
		return toolVal, true
	case retOK:
		return retVal, true
	default:
		return 0, false
	}
}
