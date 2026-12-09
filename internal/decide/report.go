package decide

import (
	"math"
	"sort"
	"strings"

	"aranea-agents/internal/biz/decision"
)

// ShadowReport summarizes shadow and outcome records for one time window: is
// the decision model answering, does it agree with the incumbent, is it stable
// under option reordering, how fast is it, and how many pairs carry labels.
type ShadowReport struct {
	TotalRecords   int                       `json:"total_records"`
	ShadowRecords  int                       `json:"shadow_records"`
	OutcomeRecords int                       `json:"outcome_records"`
	Questions      map[string]*QuestionStats `json:"questions"`
	// Days maps YYYY-MM-DD (UTC) to the shadow count and the largest
	// cumulative recorder_dropped value seen that day.
	Days map[string]*DayStats `json:"days"`
}

// QuestionStats is the per-question part of ShadowReport. Ratios are nil
// (JSON null) when nothing could be compared, so "no data" never reads as 0.
type QuestionStats struct {
	Records            int            `json:"records"`
	WithModel          int            `json:"with_model"`
	WithBothOrders     int            `json:"with_both_orders"`
	Calibrated         int            `json:"calibrated"`
	Sources            map[string]int `json:"sources"`
	Epochs             map[string]int `json:"epochs"`
	IncumbentKeys      map[string]int `json:"incumbent_keys"`
	ModelKeys          map[string]int `json:"model_keys"`
	AgreeWithIncumbent *float64       `json:"agree_with_incumbent"`
	ShuffleAgreement   *float64       `json:"shuffle_agreement"`
	ConfidenceP10      float64        `json:"confidence_p10"`
	ConfidenceP50      float64        `json:"confidence_p50"`
	ConfidenceP90      float64        `json:"confidence_p90"`
	LatencyP50MS       int64          `json:"latency_p50_ms"`
	LatencyP95MS       int64          `json:"latency_p95_ms"`
	LiveReasons        map[string]int `json:"live_reasons,omitempty"`
	LiveSources        map[string]int `json:"live_sources,omitempty"`
	WithOutcome        int            `json:"with_outcome"`

	agree, compared, shuffleAgree int
	confidences                   []float64
	latencies                     []int64
	// corrIDs maps each occurrence to its outcome alias ("" when none).
	corrIDs map[string]string
}

// DayStats is the per-day part of ShadowReport.
type DayStats struct {
	Shadow          int   `json:"shadow"`
	Outcomes        int   `json:"outcomes"`
	RecorderDropped int64 `json:"recorder_dropped_max"`
}

// BuildShadowReport aggregates memory_shadow, jev_shadow and jev_outcome
// records. Other categories are counted in TotalRecords and otherwise ignored.
func BuildShadowReport(records []decision.Record) ShadowReport {
	rep := ShadowReport{
		TotalRecords: len(records),
		Questions:    map[string]*QuestionStats{},
		Days:         map[string]*DayStats{},
	}
	day := func(createdAt string) *DayStats {
		d := "unknown"
		if len(createdAt) >= 10 {
			d = createdAt[:10]
		}
		ds, ok := rep.Days[d]
		if !ok {
			ds = &DayStats{}
			rep.Days[d] = ds
		}
		return ds
	}
	var outcomeIDs []string
	for _, rec := range records {
		switch rec.Category {
		case decision.CategoryJEVOutcome:
			ids, _, ok := outcomePayload(rec)
			if !ok {
				continue
			}
			rep.OutcomeRecords++
			day(rec.CreatedAt).Outcomes++
			outcomeIDs = append(outcomeIDs, ids...)
			continue
		case decision.CategoryMemoryShadow, decision.CategoryJEVShadow:
		default:
			continue
		}
		items := decodeShadowItems(rec)
		if len(items) == 0 {
			continue
		}
		rep.ShadowRecords++
		ds := day(rec.CreatedAt)
		ds.Shadow++
		if items[0].Dropped > ds.RecorderDropped {
			ds.RecorderDropped = items[0].Dropped
		}
		for _, it := range items {
			rep.addItem(it)
		}
	}
	labelled := map[string]struct{}{}
	for _, id := range outcomeIDs {
		labelled[id] = struct{}{}
	}
	for _, qs := range rep.Questions {
		for id, alias := range qs.corrIDs {
			_, direct := labelled[id]
			_, viaAlias := labelled[alias]
			if direct || (alias != "" && viaAlias) {
				qs.WithOutcome++
			}
		}
		if qs.compared > 0 {
			v := round3(float64(qs.agree) / float64(qs.compared))
			qs.AgreeWithIncumbent = &v
		}
		if qs.WithBothOrders > 0 {
			v := round3(float64(qs.shuffleAgree) / float64(qs.WithBothOrders))
			qs.ShuffleAgreement = &v
		}
		qs.ConfidenceP10 = round3(percentileFloat(qs.confidences, 0.10))
		qs.ConfidenceP50 = round3(percentileFloat(qs.confidences, 0.50))
		qs.ConfidenceP90 = round3(percentileFloat(qs.confidences, 0.90))
		qs.LatencyP50MS = percentileInt64(qs.latencies, 0.50)
		qs.LatencyP95MS = percentileInt64(qs.latencies, 0.95)
	}
	return rep
}

func percentileFloat(values []float64, p float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	rank := int(math.Ceil(p*float64(len(sorted)))) - 1
	if rank < 0 {
		rank = 0
	}
	if rank >= len(sorted) {
		rank = len(sorted) - 1
	}
	return sorted[rank]
}

func round3(v float64) float64 {
	return math.Round(v*1000) / 1000
}

// addItem folds one question occurrence into its base question's stats.
// Batch instances ("evidence_relevant#3") aggregate under their base.
func (rep *ShadowReport) addItem(it shadowItem) {
	qid := BaseQuestionID(it.QuestionID)
	qs, ok := rep.Questions[qid]
	if !ok {
		qs = &QuestionStats{
			Sources:       map[string]int{},
			Epochs:        map[string]int{},
			IncumbentKeys: map[string]int{},
			ModelKeys:     map[string]int{},
			corrIDs:       map[string]string{},
		}
		rep.Questions[qid] = qs
	}
	qs.Records++
	alias, _ := it.Live[LiveInjectedSetKey].(string)
	qs.corrIDs[it.CorrelationID] = alias
	inc := ""
	if it.Incumbent != nil {
		inc = strings.TrimSpace(it.Incumbent.Key)
	}
	qs.IncumbentKeys[inc]++
	if v, ok := it.Live["reason"].(string); ok && v != "" {
		if qs.LiveReasons == nil {
			qs.LiveReasons = map[string]int{}
		}
		qs.LiveReasons[v]++
	}
	if v, ok := it.Live["source"].(string); ok && v != "" {
		if qs.LiveSources == nil {
			qs.LiveSources = map[string]int{}
		}
		qs.LiveSources[v]++
	}
	if it.JEV == nil || len(it.JEV.Probabilities) == 0 {
		return
	}
	qs.WithModel++
	src := it.JEV.Source
	if src == "" {
		src = "unspecified"
	}
	qs.Sources[src]++
	if it.JEV.Epoch != "" {
		qs.Epochs[it.JEV.Epoch]++
	}
	if it.JEV.Calibrated {
		qs.Calibrated++
	}
	key, prob := argmaxProb(it.JEV.Probabilities)
	qs.ModelKeys[key]++
	qs.confidences = append(qs.confidences, prob)
	if it.JEV.LatencyMS > 0 {
		qs.latencies = append(qs.latencies, it.JEV.LatencyMS)
	}
	if inc != "" {
		qs.compared++
		if key == inc {
			qs.agree++
		}
	}
	if it.JEVReversed != nil && len(it.JEVReversed.Probabilities) > 0 {
		qs.WithBothOrders++
		if rk, _ := argmaxProb(it.JEVReversed.Probabilities); rk == key {
			qs.shuffleAgree++
		}
	}
}
