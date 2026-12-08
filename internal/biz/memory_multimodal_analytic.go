package biz

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// AnalyticObservation is a provenance-linked structured attribute-value record
// extracted from visual memories (dashboards, charts, receipts, UI states),
// implementing ADAMM ("Beyond Retrieval: Analytic Memory for Multimodal Agents").
type AnalyticObservation struct {
	Metric     string    `json:"metric"`
	Value      float64   `json:"value"`
	Unit       string    `json:"unit,omitempty"`
	ObservedAt time.Time `json:"observed_at,omitempty"`
	ArtifactID string    `json:"artifact_id,omitempty"`
	RawLine    string    `json:"raw_line,omitempty"`
}

// AnalyticDelta summarizes a temporal comparison between the earliest and latest
// observations of the same metric across multimodal artifacts.
type AnalyticDelta struct {
	Metric      string  `json:"metric"`
	Unit        string  `json:"unit,omitempty"`
	FromValue   float64 `json:"from_value"`
	ToValue     float64 `json:"to_value"`
	AbsDelta    float64 `json:"abs_delta"`
	PctDelta    float64 `json:"pct_delta"`
	FromArtID   string  `json:"from_artifact_id,omitempty"`
	ToArtID     string  `json:"to_artifact_id,omitempty"`
	SampleCount int     `json:"sample_count"`
}

var analyticMetricLineRe = regexp.MustCompile(`(?i)([a-zA-Z\p{Han}][a-zA-Z0-9_\-\p{Han}\s]{1,28}?)\s*[:=：]\s*([¥$€]?\s*-?\d+(?:\.\d+)?)\s*(%|ms|s|sec|qps|rps|mb|gb|tb|kb|元|块|万|次|个)?`)

// ExtractAnalyticObservations parses structured numeric metric observations
// from VLM captions or OCR text so multimodal memories support aggregation and
// cross-time comparison rather than vector similarity alone.
func ExtractAnalyticObservations(text, artifactID string, observedAt time.Time) []AnalyticObservation {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	var out []AnalyticObservation
	seen := map[string]struct{}{}
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		for _, m := range analyticMetricLineRe.FindAllStringSubmatch(line, -1) {
			if len(m) < 4 {
				continue
			}
			metric := strings.ToLower(strings.TrimSpace(m[1]))
			metric = strings.TrimLeft(metric, "-*•# ")
			if metric == "" || len([]rune(metric)) > 24 {
				continue
			}
			numStr := strings.TrimSpace(m[2])
			unit := strings.TrimSpace(m[3])
			for _, sym := range []string{"¥", "$", "€"} {
				if strings.HasPrefix(numStr, sym) {
					if unit == "" {
						unit = sym
					}
					numStr = strings.TrimSpace(strings.TrimPrefix(numStr, sym))
				}
			}
			val, err := strconv.ParseFloat(numStr, 64)
			if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
				continue
			}
			key := fmt.Sprintf("%s|%.4f|%s", metric, val, unit)
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, AnalyticObservation{
				Metric:     metric,
				Value:      val,
				Unit:       unit,
				ObservedAt: observedAt,
				ArtifactID: strings.TrimSpace(artifactID),
				RawLine:    truncateCodeRunes(line, 120),
			})
			if len(out) >= 12 {
				return out
			}
		}
	}
	return out
}

// CompareAnalyticObservations groups observations by metric, sorts chronologically,
// and computes cross-time deltas for metrics observed >= 2 times.
func CompareAnalyticObservations(obs []AnalyticObservation, metricFilter string) []AnalyticDelta {
	filter := strings.ToLower(strings.TrimSpace(metricFilter))
	grouped := map[string][]AnalyticObservation{}
	for _, o := range obs {
		m := strings.ToLower(strings.TrimSpace(o.Metric))
		if m == "" {
			continue
		}
		if filter != "" && !strings.Contains(m, filter) {
			continue
		}
		grouped[m] = append(grouped[m], o)
	}
	var deltas []AnalyticDelta
	for metric, list := range grouped {
		if len(list) < 2 {
			continue
		}
		sort.SliceStable(list, func(i, j int) bool {
			return list[i].ObservedAt.Before(list[j].ObservedAt)
		})
		first := list[0]
		last := list[len(list)-1]
		absDelta := last.Value - first.Value
		pctDelta := 0.0
		if math.Abs(first.Value) > 1e-9 {
			pctDelta = (absDelta / math.Abs(first.Value)) * 100.0
		}
		deltas = append(deltas, AnalyticDelta{
			Metric:      metric,
			Unit:        last.Unit,
			FromValue:   first.Value,
			ToValue:     last.Value,
			AbsDelta:    absDelta,
			PctDelta:    pctDelta,
			FromArtID:   first.ArtifactID,
			ToArtID:     last.ArtifactID,
			SampleCount: len(list),
		})
	}
	sort.Slice(deltas, func(i, j int) bool { return deltas[i].Metric < deltas[j].Metric })
	return deltas
}
