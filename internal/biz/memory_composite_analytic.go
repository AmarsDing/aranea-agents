package biz

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

var analyticIntentRe = regexp.MustCompile(`(?i)\b(trend|trends|compare|comparison|change|changed|changes|delta|growth|drop|dropped|increase|increased|decrease|decreased|vs\.?|versus|diff|difference|higher|lower|faster|slower)\b|变化|对比|比较|趋势|增长|下降|波动|涨幅|跌幅|差值|同比|环比|升了|降了|高了|低了`)

// QueryHasAnalyticIntent reports whether query expresses trend/comparison/change intent
// suitable for ADAMM cross-time multimodal metric aggregation.
func QueryHasAnalyticIntent(query string) bool {
	return analyticIntentRe.MatchString(strings.TrimSpace(query))
}

// appendAnalyticComparisonCue inspects retrieved composite hits for ADAMM
// AnalyticObservations in MetadataJSON when query carries analytic/comparison intent,
// runs CompareAnalyticObservations, and appends a concise structured comparison cue.
func appendAnalyticComparisonCue(query string, hits []CompositeRecallHit, limit int) []CompositeRecallHit {
	if !QueryHasAnalyticIntent(query) || len(hits) < 2 {
		return hits
	}
	var allObs []AnalyticObservation
	var topScore float64
	for _, h := range hits {
		if h.Score > topScore {
			topScore = h.Score
		}
		if strings.TrimSpace(h.MetadataJSON) == "" {
			continue
		}
		var env FactMetadataEnvelope
		if json.Unmarshal([]byte(h.MetadataJSON), &env) != nil || len(env.Observations) == 0 {
			continue
		}
		fallbackTS, hasFallback := parseOptionalObservationTime(h.ValidFrom)
		for _, o := range env.Observations {
			if o.ObservedAt.IsZero() && hasFallback {
				o.ObservedAt = fallbackTS
			}
			allObs = append(allObs, o)
		}
	}
	if len(allObs) < 2 {
		return hits
	}
	deltas := CompareAnalyticObservations(allObs, "")
	if len(deltas) == 0 {
		return hits
	}
	cue := formatAnalyticComparisonCue(deltas)
	if cue == "" {
		return hits
	}
	if topScore <= 0 {
		topScore = 0.85
	}
	analyticHit := CompositeRecallHit{
		Layer:    "L3",
		Line:     cue,
		Score:    topScore,
		FactKind: "analytic_comparison",
	}
	if limit > 0 && len(hits) >= limit {
		out := make([]CompositeRecallHit, limit)
		copy(out, hits[:limit-1])
		out[limit-1] = analyticHit
		return out
	}
	return append(hits, analyticHit)
}

func formatAnalyticComparisonCue(deltas []AnalyticDelta) string {
	const maxItems = 5
	parts := make([]string, 0, min(len(deltas), maxItems))
	for i, d := range deltas {
		if i >= maxItems {
			break
		}
		sign := "+"
		if d.AbsDelta < 0 {
			sign = ""
		}
		parts = append(parts, fmt.Sprintf(
			"%s: %g%s -> %g%s (%s%g%s, %s%.1f%%, n=%d)",
			d.Metric, d.FromValue, d.Unit, d.ToValue, d.Unit,
			sign, d.AbsDelta, d.Unit, sign, d.PctDelta, d.SampleCount,
		))
	}
	if len(parts) == 0 {
		return ""
	}
	return "[analytic_comparison] " + strings.Join(parts, "; ")
}

func parseOptionalObservationTime(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	ts, err := parseTemporalTimestamp(s)
	if err != nil {
		return time.Time{}, false
	}
	return ts, true
}
