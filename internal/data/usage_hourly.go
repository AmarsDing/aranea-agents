package data

import (
	"context"
	"strings"

	"aranea-agents/internal/biz"
)

func (r *usageRepo) ListModelUsageHourlyTrends(ctx context.Context, query biz.UsageQuery) ([]biz.UsageTrendPoint, error) {
	// If filters unsupported by the hourly rollup table are active, query raw events directly.
	if query.TeamID != "" || query.Status != "" || query.Effort != "" || query.SessionID != "" {
		return r.listModelUsageHourlyTrendsFromEvents(ctx, query)
	}
	where, args := usageHourlyWhere(query)
	q := r.data.Dialect().RenumberPlaceholders(`SELECT hour_key,
		 COALESCE(SUM(call_count), 0),
		 COALESCE(SUM(input_tokens), 0), COALESCE(SUM(output_tokens), 0),
		 COALESCE(SUM(cached_input_tokens), 0),
		 COALESCE(SUM(total_tokens), 0),
		 COALESCE(SUM(total_cost_micro_usd), 0),
		 COALESCE(SUM(success_count), 0),
		 COALESCE(SUM(failed_count), 0),
		 COALESCE(SUM(cancelled_count), 0),
		 COALESCE(AVG(avg_latency_ms), 0), COALESCE(AVG(avg_tokens_per_second), 0)
		 FROM model_token_usage_hourly` + where + ` GROUP BY hour_key ORDER BY hour_key ASC`)
	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []biz.UsageTrendPoint
	for rows.Next() {
		var point biz.UsageTrendPoint
		if err = rows.Scan(&point.DateKey, &point.CallCount, &point.InputTokens, &point.OutputTokens, &point.CachedInputTokens, &point.TotalTokens, &point.TotalCostMicroUSD, &point.SuccessCount, &point.FailedCount, &point.CancelledCount, &point.AvgLatencyMS, &point.AvgTokensPerSecond); err != nil {
			return nil, err
		}
		point.CacheHitRate = computeCacheHitRate(point.CachedInputTokens, point.InputTokens)
		result = append(result, point)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(result) == 0 {
		return r.listModelUsageHourlyTrendsFromEvents(ctx, query)
	}
	return result, nil
}

func (r *usageRepo) listModelUsageHourlyTrendsFromEvents(ctx context.Context, query biz.UsageQuery) ([]biz.UsageTrendPoint, error) {
	where, args := usageWhere(r.data.Dialect(), query, true)
	q := r.data.Dialect().RenumberPlaceholders(`SELECT hour_key,
		 COALESCE(SUM(call_count), 0),
		 COALESCE(SUM(input_tokens), 0), COALESCE(SUM(output_tokens), 0),
		 COALESCE(SUM(cached_input_tokens), 0), COALESCE(SUM(COALESCE(cache_write_tokens, 0)), 0),
		 COALESCE(SUM(total_tokens), 0),
		 COALESCE(SUM(total_cost_micro_usd), 0),
		 COALESCE(SUM(CASE WHEN ` + sqlUsageStatusSuccess + ` THEN 1 ELSE 0 END), 0),
		 COALESCE(SUM(CASE WHEN ` + sqlUsageStatusFailed + ` THEN 1 ELSE 0 END), 0),
		 COALESCE(SUM(CASE WHEN status = 'cancelled' THEN 1 ELSE 0 END), 0),
		 ` + sqlUsageAvgLatency + `, ` + sqlUsageAvgTTFT + `, ` + sqlUsageAvgTPS + `
		 FROM model_token_usage_events` + where + ` GROUP BY hour_key ORDER BY hour_key ASC`)
	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []biz.UsageTrendPoint
	for rows.Next() {
		var point biz.UsageTrendPoint
		if err = rows.Scan(&point.DateKey, &point.CallCount, &point.InputTokens, &point.OutputTokens, &point.CachedInputTokens, &point.CacheWriteTokens, &point.TotalTokens, &point.TotalCostMicroUSD, &point.SuccessCount, &point.FailedCount, &point.CancelledCount, &point.AvgLatencyMS, &point.AvgTTFTMS, &point.AvgTokensPerSecond); err != nil {
			return nil, err
		}
		point.CacheHitRate = computeCacheHitRate(point.CachedInputTokens, point.InputTokens)
		result = append(result, point)
	}
	return result, rows.Err()
}

func usageHourlyWhere(query biz.UsageQuery) (string, []any) {
	parts := []string{}
	if query.UsageKind != biz.UsageKindTeamTurn {
		parts = append(parts, sqlUsageBillableKind)
	}
	args := []any{}
	if query.StartDate != "" {
		parts = append(parts, "hour_key >= ?")
		args = append(args, query.StartDate)
	}
	if query.EndDate != "" {
		parts = append(parts, "hour_key <= ?")
		args = append(args, query.EndDate+"T23")
	}
	if query.ProviderCode != "" {
		parts = append(parts, "provider_code = ?")
		args = append(args, query.ProviderCode)
	}
	if query.ModelAPIID != "" {
		parts = append(parts, "model_api_id = ?")
		args = append(args, query.ModelAPIID)
	}
	if query.AgentID != "" {
		parts = append(parts, "agent_id = ?")
		args = append(args, query.AgentID)
	}
	if query.UsageKind != "" {
		parts = append(parts, "usage_kind = ?")
		args = append(args, query.UsageKind)
	}
	if clause, wsArgs := usageWorkspaceClause(query.WorkspaceID); clause != "" {
		parts = append(parts, clause)
		args = append(args, wsArgs...)
	}
	if len(parts) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(parts, " AND "), args
}
