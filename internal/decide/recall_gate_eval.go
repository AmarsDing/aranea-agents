package decide

import (
	"math"
	"sort"
)

// Kill-criteria thresholds for taking the recall gate live (kill_criteria.md
// A1-A3 and B1, plus the two checks added for this point on 2026-12-07:
// shuffle consistency per arXiv 2610.35826 and zero model-caused false skips).
const (
	KillCriteriaMinAccuracyGain     = 0.05
	KillCriteriaMinConfidenceAUROC  = 0.75
	KillCriteriaMaxLatencyP95MS     = 200
	KillCriteriaMinShuffleAgreement = 0.95
)

// RecallGateSample is one labelled user message with the model's RAW
// (uncalibrated) distributions under both option orders.
type RecallGateSample struct {
	ID      string `json:"id,omitempty"`
	Message string `json:"user_message,omitempty"`
	// GoldKey is the verified label: RecallKeyRecall or RecallKeyNoRecall.
	GoldKey string `json:"gold_key"`
	// IncumbentSkip is the production rule's verdict for the same message.
	IncumbentSkip bool `json:"incumbent_skip"`
	// Primary is asked with (recall, no_recall), Reversed with (no_recall, recall).
	Primary   map[string]float64 `json:"primary"`
	Reversed  map[string]float64 `json:"reversed"`
	LatencyMS int64              `json:"latency_ms"`
}

// RecallGateReport is the offline verdict for one (temperature, thresholds)
// setting: how good the model is on its own, how good the combined
// "incumbent + gated takeover" policy is, and whether it may go live.
type RecallGateReport struct {
	Samples      int `json:"samples"`
	GoldRecall   int `json:"gold_recall"`
	GoldNoRecall int `json:"gold_no_recall"`

	Temperature float64              `json:"temperature"`
	Thresholds  RecallGateThresholds `json:"thresholds"`

	// Model on its own (primary order argmax).
	ModelAccuracy    float64 `json:"model_accuracy"`
	ShuffleAgreement float64 `json:"shuffle_agreement"`
	RawECE           float64 `json:"raw_ece"`
	CalibratedECE    float64 `json:"calibrated_ece"`
	ConfidenceAUROC  float64 `json:"confidence_auroc"`

	// Incumbent rule vs combined policy.
	IncumbentAccuracy   float64 `json:"incumbent_accuracy"`
	PolicyAccuracy      float64 `json:"policy_accuracy"`
	Coverage            float64 `json:"coverage"`
	TakeoverPrecision   float64 `json:"takeover_precision"`
	HelpfulOverrides    int     `json:"helpful_overrides"`
	HarmfulOverrides    int     `json:"harmful_overrides"`
	IncumbentFalseSkips int     `json:"incumbent_false_skips"`
	PolicyFalseSkips    int     `json:"policy_false_skips"`
	// FalseSkipsByModel counts turns that needed memory and lost it because
	// the model took the decision over. This is the only way the gate can lose
	// information; it must be zero to go live.
	FalseSkipsByModel int `json:"false_skips_by_model"`

	LatencyP50MS int64 `json:"latency_p50_ms"`
	LatencyP95MS int64 `json:"latency_p95_ms"`

	ReadyForLive bool     `json:"ready_for_live"`
	Blockers     []string `json:"blockers"`
}

// FitRecallTemperature fits one temperature for recall_need by minimizing NLL
// over both option orders (both are served in production). Returns 1 when
// there is nothing to fit.
func FitRecallTemperature(samples []RecallGateSample) float64 {
	cal := recallCalibrationSamples(samples, 1.0)
	if len(cal) == 0 {
		return 1.0
	}
	return optimizeTemperatureNLL(cal)
}

func recallCalibrationSamples(samples []RecallGateSample, temp float64) []CalibrationSample {
	out := make([]CalibrationSample, 0, 2*len(samples))
	for _, s := range samples {
		for _, raw := range []map[string]float64{s.Primary, s.Reversed} {
			if len(raw) == 0 || s.GoldKey == "" {
				continue
			}
			p, _ := ApplyTemperatureCalibration(raw, temp)
			out = append(out, CalibrationSample{QuestionType: "choice", OptionCount: 2, Probabilities: p, GoldKey: s.GoldKey})
		}
	}
	return out
}

// EvaluateRecallGate replays the live gate's exact decision rule
// (JudgeRecallAnswers) over labelled samples at one temperature.
func EvaluateRecallGate(samples []RecallGateSample, temp float64, th RecallGateThresholds) RecallGateReport {
	if temp <= 0 {
		temp = 1.0
	}
	rep := RecallGateReport{Temperature: temp, Thresholds: th}
	var (
		modelCorrect, incumbentCorrect, policyCorrect int
		agree, takeover, takeoverCorrect              int
		confidences                                   []float64
		correctness                                   []bool
		latencies                                     []int64
	)
	for _, s := range samples {
		if len(s.Primary) == 0 || len(s.Reversed) == 0 || (s.GoldKey != RecallKeyRecall && s.GoldKey != RecallKeyNoRecall) {
			continue
		}
		rep.Samples++
		if s.GoldKey == RecallKeyRecall {
			rep.GoldRecall++
		} else {
			rep.GoldNoRecall++
		}
		pa, ca := ApplyTemperatureCalibration(s.Primary, temp)
		pb, cb := ApplyTemperatureCalibration(s.Reversed, temp)
		a := Answer{Probabilities: pa, Confidence: ca, Source: AnswerSourceSystemOne}
		b := Answer{Probabilities: pb, Confidence: cb, Source: AnswerSourceSystemOne}
		keyA, _ := argmaxProb(pa)
		keyB, _ := argmaxProb(pb)
		if keyA == keyB {
			agree++
		}
		isCorrect := keyA == s.GoldKey
		if isCorrect {
			modelCorrect++
		}
		dec := JudgeRecallAnswers(a, b, th)
		confidences = append(confidences, dec.Confidence)
		correctness = append(correctness, isCorrect)

		incumbentKey := RecallKeyRecall
		if s.IncumbentSkip {
			incumbentKey = RecallKeyNoRecall
		}
		if incumbentKey == s.GoldKey {
			incumbentCorrect++
		} else if s.IncumbentSkip {
			rep.IncumbentFalseSkips++
		}
		finalKey := incumbentKey
		if dec.UseJEV {
			takeover++
			finalKey = RecallKeyNoRecall
			if dec.Recall {
				finalKey = RecallKeyRecall
			}
			if finalKey == s.GoldKey {
				takeoverCorrect++
			}
			if finalKey != incumbentKey {
				if finalKey == s.GoldKey {
					rep.HelpfulOverrides++
				} else {
					rep.HarmfulOverrides++
				}
			}
			if !dec.Recall && s.GoldKey == RecallKeyRecall {
				rep.FalseSkipsByModel++
			}
		}
		if finalKey == s.GoldKey {
			policyCorrect++
		} else if finalKey == RecallKeyNoRecall {
			rep.PolicyFalseSkips++
		}
		latencies = append(latencies, s.LatencyMS)
	}
	if rep.Samples == 0 {
		rep.Blockers = []string{"no_samples"}
		return rep
	}
	n := float64(rep.Samples)
	rep.ModelAccuracy = float64(modelCorrect) / n
	rep.IncumbentAccuracy = float64(incumbentCorrect) / n
	rep.PolicyAccuracy = float64(policyCorrect) / n
	rep.ShuffleAgreement = float64(agree) / n
	rep.Coverage = float64(takeover) / n
	if takeover > 0 {
		rep.TakeoverPrecision = float64(takeoverCorrect) / float64(takeover)
	}
	rep.RawECE = ComputeECE(recallCalibrationSamples(samples, 1.0), 15)
	rep.CalibratedECE = ComputeECE(recallCalibrationSamples(samples, temp), 15)
	rep.ConfidenceAUROC = AUROC(confidences, correctness)
	rep.LatencyP50MS = percentileInt64(latencies, 0.50)
	rep.LatencyP95MS = percentileInt64(latencies, 0.95)

	if rep.Samples < KillCriteriaMinSamplesPerQuestion {
		rep.Blockers = append(rep.Blockers, "samples_below_500")
	}
	if rep.ModelAccuracy < rep.IncumbentAccuracy+KillCriteriaMinAccuracyGain {
		rep.Blockers = append(rep.Blockers, "accuracy_not_above_baseline_plus_5pp")
	}
	if rep.CalibratedECE > KillCriteriaMaxSegmentECE {
		rep.Blockers = append(rep.Blockers, "ece_above_0.15")
	}
	if math.IsNaN(rep.ConfidenceAUROC) || rep.ConfidenceAUROC < KillCriteriaMinConfidenceAUROC {
		rep.Blockers = append(rep.Blockers, "confidence_auroc_below_0.75")
	}
	if rep.LatencyP95MS > KillCriteriaMaxLatencyP95MS {
		rep.Blockers = append(rep.Blockers, "latency_p95_above_200ms")
	}
	if rep.ShuffleAgreement < KillCriteriaMinShuffleAgreement {
		rep.Blockers = append(rep.Blockers, "shuffle_agreement_below_0.95")
	}
	if rep.FalseSkipsByModel > 0 {
		rep.Blockers = append(rep.Blockers, "false_skips_by_model")
	}
	rep.ReadyForLive = len(rep.Blockers) == 0
	return rep
}

// AUROC is the probability that a correct prediction carries a higher score
// than an incorrect one (ties count half). NaN when one class is absent.
func AUROC(scores []float64, positive []bool) float64 {
	if len(scores) != len(positive) || len(scores) == 0 {
		return math.NaN()
	}
	idx := make([]int, len(scores))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return scores[idx[a]] < scores[idx[b]] })
	// Average ranks over tie groups (Mann-Whitney U).
	ranks := make([]float64, len(scores))
	for i := 0; i < len(idx); {
		j := i
		for j+1 < len(idx) && scores[idx[j+1]] == scores[idx[i]] {
			j++
		}
		avg := float64(i+j)/2 + 1
		for k := i; k <= j; k++ {
			ranks[idx[k]] = avg
		}
		i = j + 1
	}
	var pos, neg, rankSum float64
	for i, p := range positive {
		if p {
			pos++
			rankSum += ranks[i]
		} else {
			neg++
		}
	}
	if pos == 0 || neg == 0 {
		return math.NaN()
	}
	return (rankSum - pos*(pos+1)/2) / (pos * neg)
}

func percentileInt64(values []int64, p float64) int64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]int64(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	rank := int(math.Ceil(p*float64(len(sorted)))) - 1
	if rank < 0 {
		rank = 0
	}
	if rank >= len(sorted) {
		rank = len(sorted) - 1
	}
	return sorted[rank]
}
