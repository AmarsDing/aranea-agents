package data

// SQL fragments shared by usage aggregates and quota SUM.

const (
	sqlUsageStatusSuccess = `status IN ('success', 'ok')`
	sqlUsageStatusFailed  = `status IN ('failed', 'timeout', 'error')`

	// sqlUsageBillableKind excludes team_turn from platform/agent aggregates.
	// Team billable usage is attributed via team_member rows; team_turn is run-level reconciliation only.
	sqlUsageBillableKind = `(usage_kind IS NULL OR usage_kind = '' OR usage_kind <> 'team_turn')`

	// Exclude non-positive latency / TTFT / TPS sentinel rows (e.g. failed/unmeasured calls) from averages.
	sqlUsageAvgLatency = `COALESCE(AVG(CASE WHEN latency_ms > 0 THEN latency_ms END), 0)`
	sqlUsageAvgTTFT    = `COALESCE(AVG(CASE WHEN time_to_first_token_ms > 0 THEN time_to_first_token_ms END), 0)`
	sqlUsageAvgTPS     = `COALESCE(AVG(CASE WHEN tokens_per_second > 0 THEN tokens_per_second END), 0)`
)

// computeCacheHitRate returns cached_input_tokens / input_tokens clamped to [0, 1].
// Matches usage_cache_hit.go semantics: InputTokens already includes CachedInputTokens.
func computeCacheHitRate(cachedInputTokens, inputTokens int) float64 {
	if inputTokens <= 0 || cachedInputTokens <= 0 {
		return 0
	}
	r := float64(cachedInputTokens) / float64(inputTokens)
	if r > 1 {
		return 1
	}
	return r
}
