package data

import (
	"sort"
	"strings"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/modelregistry"
)

func mergeUsageBreakdownByAlias(rows []biz.UsageBreakdownRow) []biz.UsageBreakdownRow {
	return mergeUsageBreakdownByAliasSorted(rows, "total_cost_micro_usd", "desc")
}

// mergeUsageBreakdownByAliasSorted merges rows sharing a canonical provider/model
// alias and sorts the merged result according to sortField/sortDir so dynamic
// server-side sorting in ListAllModelsBreakdown* is never clobbered by a hardcoded
// cost sort.
func mergeUsageBreakdownByAliasSorted(rows []biz.UsageBreakdownRow, sortField, sortDir string) []biz.UsageBreakdownRow {
	if len(rows) == 0 {
		return rows
	}
	type key struct {
		provider string
		model    string
	}
	merged := make(map[key]*biz.UsageBreakdownRow, len(rows))
	order := make([]key, 0, len(rows))
	for _, row := range rows {
		p, m := modelregistry.UsageDisplayAlias(row.ProviderCode, row.ModelAPIID)
		k := key{provider: p, model: m}
		if ex, ok := merged[k]; ok {
			prevCalls := ex.CallCount
			newCalls := prevCalls + row.CallCount
			if newCalls > 0 {
				ex.AvgLatencyMS = (ex.AvgLatencyMS*float64(prevCalls) + row.AvgLatencyMS*float64(row.CallCount)) / float64(newCalls)
				ex.AvgTTFTMS = (ex.AvgTTFTMS*float64(prevCalls) + row.AvgTTFTMS*float64(row.CallCount)) / float64(newCalls)
				ex.AvgTokensPerSecond = (ex.AvgTokensPerSecond*float64(prevCalls) + row.AvgTokensPerSecond*float64(row.CallCount)) / float64(newCalls)
				ex.SuccessRate = (ex.SuccessRate*float64(prevCalls) + row.SuccessRate*float64(row.CallCount)) / float64(newCalls)
			}
			ex.CallCount = newCalls
			ex.FailedCount += row.FailedCount
			ex.InputTokens += row.InputTokens
			ex.OutputTokens += row.OutputTokens
			ex.CachedInputTokens += row.CachedInputTokens
			ex.CacheWriteTokens += row.CacheWriteTokens
			ex.TotalTokens += row.TotalTokens
			ex.TotalCostMicroUSD += row.TotalCostMicroUSD
			ex.CacheHitRate = computeCacheHitRate(ex.CachedInputTokens, ex.InputTokens)
			if row.ModelDisplayName != "" {
				ex.ModelDisplayName = row.ModelDisplayName
			}
			if row.LastActiveDate > ex.LastActiveDate {
				ex.LastActiveDate = row.LastActiveDate
			}
			continue
		}
		cp := row
		cp.ProviderCode = p
		cp.ModelAPIID = m
		merged[k] = &cp
		order = append(order, k)
	}
	out := make([]biz.UsageBreakdownRow, 0, len(order))
	for _, k := range order {
		out = append(out, *merged[k])
	}
	field := strings.ToLower(strings.TrimSpace(sortField))
	asc := strings.EqualFold(strings.TrimSpace(sortDir), "asc")
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		cmp := 0
		switch field {
		case "total_tokens":
			if a.TotalTokens < b.TotalTokens {
				cmp = -1
			} else if a.TotalTokens > b.TotalTokens {
				cmp = 1
			}
		case "total_cost_micro_usd":
			if a.TotalCostMicroUSD < b.TotalCostMicroUSD {
				cmp = -1
			} else if a.TotalCostMicroUSD > b.TotalCostMicroUSD {
				cmp = 1
			}
		case "success_rate":
			if a.SuccessRate < b.SuccessRate {
				cmp = -1
			} else if a.SuccessRate > b.SuccessRate {
				cmp = 1
			}
		case "avg_latency_ms":
			if a.AvgLatencyMS < b.AvgLatencyMS {
				cmp = -1
			} else if a.AvgLatencyMS > b.AvgLatencyMS {
				cmp = 1
			}
		default: // "call_count" or unknown
			if a.CallCount < b.CallCount {
				cmp = -1
			} else if a.CallCount > b.CallCount {
				cmp = 1
			}
		}
		if cmp != 0 {
			if asc {
				return cmp < 0
			}
			return cmp > 0
		}
		if field == "call_count" || field == "" {
			return a.TotalCostMicroUSD > b.TotalCostMicroUSD
		}
		return a.CallCount > b.CallCount
	})
	return out
}

func aliasUsageEvent(event biz.TokenUsageEvent) biz.TokenUsageEvent {
	provider := strings.TrimSpace(event.CanonicalProviderCode)
	if provider == "" {
		provider, _ = modelregistry.UsageDisplayAlias(event.ProviderCode, event.ModelAPIID)
	}
	event.ProviderCode = provider
	return event
}

func usageProviderWhere(provider string) (string, []any) {
	codes := modelregistry.ProviderUsageQueryCodes(provider)
	if len(codes) == 0 {
		return "provider_code = ?", []any{provider}
	}
	if len(codes) == 1 {
		return "provider_code = ?", []any{codes[0]}
	}
	placeholders := strings.Repeat("?,", len(codes)-1) + "?"
	args := make([]any, len(codes))
	for i, c := range codes {
		args[i] = c
	}
	return "provider_code IN (" + placeholders + ")", args
}
