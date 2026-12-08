package decide

import (
	"encoding/json"
	"math"
	"sort"
	"strings"

	"aranea-agents/internal/biz/decision"
)

// KillCriteriaMinSamplesPerQuestion is the minimum verified gold sample count
// per question required by kill_criteria.md before A-group fine-tuning verdict.
const KillCriteriaMinSamplesPerQuestion = 500

// KillCriteriaMaxSegmentECE is the upper bound for segment-wise ECE (P32).
const KillCriteriaMaxSegmentECE = 0.15

// HarvestRow matches the row-level JSONL training/evaluation contract of
// laya.train.finetune ({state, questions, gold}).
type HarvestRow struct {
	CorrelationID string                        `json:"correlation_id,omitempty"`
	Plane         string                        `json:"plane,omitempty"`
	State         map[string]any                `json:"state"`
	Questions     []Question                    `json:"questions"`
	Gold          map[string]map[string]float64 `json:"gold"`
	PseudoGold    bool                          `json:"pseudo_gold"`
}

// HarvestStats summarizes harvested shadow sample counts and readiness per question.
type HarvestStats struct {
	TotalRecords      int            `json:"total_records"`
	HarvestedRows     int            `json:"harvested_rows"`
	SkippedRecords    int            `json:"skipped_records"`
	CountsByQuestion  map[string]int `json:"counts_by_question"`
	ReadyForGroupA    map[string]bool `json:"ready_for_group_a"`
}

// HarvestFromShadowRecords converts M80 decision_records (memory_shadow /
// jev_shadow) into laya-compatible HarvestRows grouped by correlation_id.
// Output probabilities are incumbent pseudo-gold distributions and must be
// human/consensus verified before formal A-group go/no-go裁决 (P33).
func HarvestFromShadowRecords(records []decision.Record) ([]HarvestRow, HarvestStats) {
	stats := HarvestStats{
		TotalRecords:     len(records),
		CountsByQuestion: map[string]int{},
		ReadyForGroupA:   map[string]bool{},
	}
	type group struct {
		corrID    string
		plane     string
		state     map[string]any
		questions map[string]Question
		gold      map[string]map[string]float64
	}
	groups := map[string]*group{}
	var order []string

	for _, rec := range records {
		if rec.Category != decision.CategoryMemoryShadow && rec.Category != decision.CategoryJEVShadow {
			stats.SkippedRecords++
			continue
		}
		shadowRaw, ok := rec.Metadata["shadow"]
		if !ok || shadowRaw == nil {
			stats.SkippedRecords++
			continue
		}
		b, err := json.Marshal(shadowRaw)
		if err != nil {
			stats.SkippedRecords++
			continue
		}
		var payload struct {
			CorrelationID string         `json:"correlation_id"`
			Plane         string         `json:"plane"`
			Question      string         `json:"question"`
			QuestionDef   Question       `json:"question_def"`
			State         map[string]any `json:"state"`
			Incumbent     Incumbent      `json:"incumbent"`
		}
		if err := json.Unmarshal(b, &payload); err != nil || strings.TrimSpace(payload.CorrelationID) == "" || strings.TrimSpace(payload.Question) == "" {
			stats.SkippedRecords++
			continue
		}
		qdef := payload.QuestionDef
		if qdef.ID == "" {
			if def, found := QuestionDef(payload.Question); found {
				qdef = def
			} else {
				qdef.ID = payload.Question
				qdef.Plane = payload.Plane
				qdef.Type = "choice"
			}
		}
		dist := normalizeIncumbentPseudoGold(qdef, payload.Incumbent)
		if len(dist) == 0 {
			stats.SkippedRecords++
			continue
		}
		g, exists := groups[payload.CorrelationID]
		if !exists {
			g = &group{
				corrID:    payload.CorrelationID,
				plane:     qdef.Plane,
				state:     payload.State,
				questions: map[string]Question{},
				gold:      map[string]map[string]float64{},
			}
			groups[payload.CorrelationID] = g
			order = append(order, payload.CorrelationID)
		}
		g.questions[qdef.ID] = qdef
		g.gold[qdef.ID] = dist
	}

	rows := make([]HarvestRow, 0, len(order))
	for _, cid := range order {
		g := groups[cid]
		qids := make([]string, 0, len(g.questions))
		for qid := range g.questions {
			qids = append(qids, qid)
		}
		sort.Strings(qids)
		qs := make([]Question, 0, len(qids))
		for _, qid := range qids {
			qs = append(qs, g.questions[qid])
			stats.CountsByQuestion[qid]++
		}
		rows = append(rows, HarvestRow{
			CorrelationID: g.corrID,
			Plane:         g.plane,
			State:         g.state,
			Questions:     qs,
			Gold:          g.gold,
			PseudoGold:    true,
		})
	}
	stats.HarvestedRows = len(rows)
	for qid, n := range stats.CountsByQuestion {
		stats.ReadyForGroupA[qid] = n >= KillCriteriaMinSamplesPerQuestion
	}
	return rows, stats
}

func normalizeIncumbentPseudoGold(q Question, inc Incumbent) map[string]float64 {
	win := strings.TrimSpace(inc.Key)
	if win == "" {
		return nil
	}
	optionKeys := make(map[string]struct{}, len(q.Criteria)+len(inc.Scores)+1)
	for k := range q.Criteria {
		optionKeys[k] = struct{}{}
	}
	for k := range inc.Scores {
		if len(q.Criteria) == 0 {
			optionKeys[k] = struct{}{}
		}
	}
	optionKeys[win] = struct{}{}

	out := make(map[string]float64, len(optionKeys))
	sum := 0.0
	for k := range optionKeys {
		if s, ok := inc.Scores[k]; ok && s > 0 {
			out[k] = s
			sum += s
		}
	}
	if sum <= 0 {
		for k := range optionKeys {
			out[k] = 0
		}
		out[win] = 1.0
		return out
	}
	for k := range optionKeys {
		out[k] = out[k] / sum
	}
	return out
}

// CalibrationSample represents one evaluated prediction against a verified gold
// option key, used to compute segment-wise ECE and fit per-bucket temperatures.
type CalibrationSample struct {
	QuestionType  string
	OptionCount   int
	Probabilities map[string]float64
	GoldKey       string
}

// CalibrationReport records pre/post temperature fitting metrics for one bucket.
type CalibrationReport struct {
	Bucket        string  `json:"bucket"`
	SampleCount   int     `json:"sample_count"`
	Temperature   float64 `json:"temperature"`
	RawECE        float64 `json:"raw_ece"`
	CalibratedECE float64 `json:"calibrated_ece"`
	RawNLL        float64 `json:"raw_nll"`
	CalibratedNLL float64 `json:"calibrated_nll"`
	PassesGate    bool    `json:"passes_gate"`
}

// ComputeECE computes standard equal-width Expected Calibration Error over
// numBins (default 15, matching laya rl_common.py).
func ComputeECE(samples []CalibrationSample, numBins int) float64 {
	if len(samples) == 0 {
		return 0
	}
	if numBins <= 0 {
		numBins = 15
	}
	type bin struct {
		count int
		conf  float64
		acc   float64
	}
	bins := make([]bin, numBins)
	for _, s := range samples {
		predKey, predProb := argmaxProb(s.Probabilities)
		idx := int(predProb * float64(numBins))
		if idx >= numBins {
			idx = numBins - 1
		}
		if idx < 0 {
			idx = 0
		}
		bins[idx].count++
		bins[idx].conf += predProb
		if predKey == s.GoldKey {
			bins[idx].acc += 1.0
		}
	}
	n := float64(len(samples))
	ece := 0.0
	for _, b := range bins {
		if b.count == 0 {
			continue
		}
		avgConf := b.conf / float64(b.count)
		avgAcc := b.acc / float64(b.count)
		ece += (float64(b.count) / n) * math.Abs(avgAcc-avgConf)
	}
	return ece
}

// FitBucketTemperatures fits one optimal temperature T per TempBucketKey by
// minimizing Negative Log-Likelihood (strict proper scoring rule) over
// T ∈ [0.1, 8.0], returning per-bucket reports and a temperature map directly
// consumable by HTTPDecider.WithTemperatures.
func FitBucketTemperatures(samples []CalibrationSample) (map[string]float64, map[string]CalibrationReport) {
	byBucket := map[string][]CalibrationSample{}
	for _, s := range samples {
		optN := s.OptionCount
		if optN <= 0 {
			optN = len(s.Probabilities)
		}
		bk := TempBucketKey(s.QuestionType, optN)
		byBucket[bk] = append(byBucket[bk], s)
	}
	temps := make(map[string]float64, len(byBucket))
	reports := make(map[string]CalibrationReport, len(byBucket))
	for bk, list := range byBucket {
		rawECE := ComputeECE(list, 15)
		rawNLL := evalBucketNLL(list, 1.0)
		bestT := optimizeTemperatureNLL(list)
		calList := make([]CalibrationSample, len(list))
		for i, s := range list {
			calProbs, _ := ApplyTemperatureCalibration(s.Probabilities, bestT)
			calList[i] = CalibrationSample{
				QuestionType:  s.QuestionType,
				OptionCount:   s.OptionCount,
				Probabilities: calProbs,
				GoldKey:       s.GoldKey,
			}
		}
		calECE := ComputeECE(calList, 15)
		calNLL := evalBucketNLL(list, bestT)
		temps[bk] = bestT
		reports[bk] = CalibrationReport{
			Bucket:        bk,
			SampleCount:   len(list),
			Temperature:   bestT,
			RawECE:        rawECE,
			CalibratedECE: calECE,
			RawNLL:        rawNLL,
			CalibratedNLL: calNLL,
			PassesGate:    calECE <= KillCriteriaMaxSegmentECE,
		}
	}
	return temps, reports
}

func evalBucketNLL(samples []CalibrationSample, temp float64) float64 {
	if len(samples) == 0 {
		return 0
	}
	const eps = 1e-12
	total := 0.0
	for _, s := range samples {
		probs, _ := ApplyTemperatureCalibration(s.Probabilities, temp)
		p := probs[s.GoldKey]
		if p < eps {
			p = eps
		}
		total -= math.Log(p)
	}
	return total / float64(len(samples))
}

func optimizeTemperatureNLL(samples []CalibrationSample) float64 {
	// Coarse log-spaced grid + golden-section refinement on T ∈ [0.1, 8.0].
	bestT := 1.0
	bestLoss := evalBucketNLL(samples, 1.0)
	const steps = 40
	loLog, hiLog := math.Log(0.1), math.Log(8.0)
	bestIdx := -1
	for i := 0; i <= steps; i++ {
		t := math.Exp(loLog + (hiLog-loLog)*float64(i)/float64(steps))
		loss := evalBucketNLL(samples, t)
		if loss < bestLoss {
			bestLoss = loss
			bestT = t
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return bestT
	}
	aIdx := bestIdx - 1
	if aIdx < 0 {
		aIdx = 0
	}
	bIdx := bestIdx + 1
	if bIdx > steps {
		bIdx = steps
	}
	a := math.Exp(loLog + (hiLog-loLog)*float64(aIdx)/float64(steps))
	b := math.Exp(loLog + (hiLog-loLog)*float64(bIdx)/float64(steps))
	const phi = 0.6180339887498949
	for iter := 0; iter < 24; iter++ {
		c := b - phi*(b-a)
		d := a + phi*(b-a)
		if evalBucketNLL(samples, c) < evalBucketNLL(samples, d) {
			b = d
		} else {
			a = c
		}
	}
	cand := 0.5 * (a + b)
	if evalBucketNLL(samples, cand) < bestLoss {
		return cand
	}
	return bestT
}

func argmaxProb(probs map[string]float64) (string, float64) {
	bestKey := ""
	bestVal := -1.0
	for k, v := range probs {
		if v > bestVal || (v == bestVal && k < bestKey) {
			bestKey = k
			bestVal = v
		}
	}
	if bestVal < 0 {
		return "", 0
	}
	return bestKey, bestVal
}
