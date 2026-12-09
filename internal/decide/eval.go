package decide

import (
	"hash/fnv"
	"math"
	"sort"
	"strconv"
	"strings"
)

// EvalSample is one labelled question occurrence with the model's raw
// distributions under the primary (sorted) and reversed option orders.
type EvalSample struct {
	RowID      string             `json:"row_id"`
	QuestionID string             `json:"question_id"`
	Gold       string             `json:"gold"`
	Incumbent  string             `json:"incumbent,omitempty"`
	Primary    map[string]float64 `json:"primary"`
	Reversed   map[string]float64 `json:"reversed"`
	LatencyMS  int64              `json:"latency_ms"`
	Tag        string             `json:"tag,omitempty"`
}

// EvalLiveFloor is the confidence floor used to measure coverage: a decision
// would be taken over when both orders agree and the weaker calibrated
// confidence clears it (the recall gate's keep floor).
const EvalLiveFloor = DefaultRecallKeepMinConfidence

// QuestionEvalReport is the go/no-go view of one base question (plan D5): the
// kill criteria plus the comparison with the incumbent.
type QuestionEvalReport struct {
	Question      string         `json:"question"`
	Samples       int            `json:"samples"`
	FitSamples    int            `json:"fit_samples"`
	GoldKeys      map[string]int `json:"gold_keys"`
	Temperature   float64        `json:"temperature"`
	MajorityShare float64        `json:"majority_share"`

	ModelAccuracy     float64  `json:"model_accuracy"`
	IncumbentAccuracy *float64 `json:"incumbent_accuracy,omitempty"`
	ShuffleAgreement  float64  `json:"shuffle_agreement"`
	RawECE            float64  `json:"raw_ece"`
	CalibratedECE     float64  `json:"calibrated_ece"`
	ConfidenceAUROC   float64  `json:"confidence_auroc"`
	// Coverage / CoveredAccuracy: share of samples the model would take over
	// at EvalLiveFloor, and how often it is right on those.
	Coverage        float64 `json:"coverage"`
	CoveredAccuracy float64 `json:"covered_accuracy"`
	LatencyP50MS    int64   `json:"latency_p50_ms"`
	LatencyP95MS    int64   `json:"latency_p95_ms"`

	ReadyForLive bool     `json:"ready_for_live"`
	Blockers     []string `json:"blockers"`
}

// SplitFit reports whether a row belongs to the temperature-fit half. The
// split is by row id, so every question of a row lands on the same side and no
// row's labels reach both fitting and evaluation.
func SplitFit(rowID string) bool {
	h := fnv.New32a()
	_, _ = h.Write([]byte(rowID))
	return h.Sum32()%2 == 0
}

// EvaluateQuestions groups samples by base question, fits one temperature per
// base question on the fit half (rows where SplitFit is true) and reports
// every metric on the other half.
func EvaluateQuestions(samples []EvalSample) []QuestionEvalReport {
	byQ := map[string][]EvalSample{}
	for _, s := range samples {
		if len(s.Primary) == 0 || len(s.Reversed) == 0 || s.Gold == "" {
			continue
		}
		byQ[BaseQuestionID(s.QuestionID)] = append(byQ[BaseQuestionID(s.QuestionID)], s)
	}
	names := make([]string, 0, len(byQ))
	for q := range byQ {
		names = append(names, q)
	}
	sort.Strings(names)
	out := make([]QuestionEvalReport, 0, len(names))
	for _, q := range names {
		out = append(out, evaluateOne(q, byQ[q]))
	}
	return out
}

func evalCalSamples(ss []EvalSample, temp float64) []CalibrationSample {
	out := make([]CalibrationSample, 0, 2*len(ss))
	for _, s := range ss {
		for _, raw := range []map[string]float64{s.Primary, s.Reversed} {
			p, _ := ApplyTemperatureCalibration(raw, temp)
			out = append(out, CalibrationSample{QuestionType: "choice", OptionCount: len(raw), Probabilities: p, GoldKey: s.Gold})
		}
	}
	return out
}

func evaluateOne(q string, ss []EvalSample) QuestionEvalReport {
	var fit, eval []EvalSample
	for _, s := range ss {
		if SplitFit(s.RowID) {
			fit = append(fit, s)
		} else {
			eval = append(eval, s)
		}
	}
	rep := QuestionEvalReport{Question: q, Samples: len(eval), FitSamples: len(fit), GoldKeys: map[string]int{}, Temperature: 1}
	if len(fit) > 0 {
		rep.Temperature = optimizeTemperatureNLL(evalCalSamples(fit, 1))
	}
	if len(eval) == 0 {
		rep.Blockers = []string{"no_eval_samples"}
		return rep
	}
	var correct, agree, incCorrect, incN, covered, coveredCorrect int
	var confs []float64
	var oks []bool
	var lats []int64
	for _, s := range eval {
		rep.GoldKeys[s.Gold]++
		pa, _ := ApplyTemperatureCalibration(s.Primary, rep.Temperature)
		pb, _ := ApplyTemperatureCalibration(s.Reversed, rep.Temperature)
		ka, ca := argmaxProb(pa)
		kb, cb := argmaxProb(pb)
		ok := ka == s.Gold
		if ok {
			correct++
		}
		if ka == kb {
			agree++
		}
		conf := math.Min(ca, cb)
		if ka != kb {
			conf = 0 // an order-dependent verdict is never taken over
		}
		confs = append(confs, conf)
		oks = append(oks, ok)
		if ka == kb && conf >= EvalLiveFloor {
			covered++
			if ok {
				coveredCorrect++
			}
		}
		if s.Incumbent != "" {
			incN++
			if s.Incumbent == s.Gold {
				incCorrect++
			}
		}
		lats = append(lats, s.LatencyMS)
	}
	n := float64(len(eval))
	maj := 0
	for _, c := range rep.GoldKeys {
		if c > maj {
			maj = c
		}
	}
	rep.MajorityShare = round3(float64(maj) / n)
	rep.ModelAccuracy = round3(float64(correct) / n)
	rep.ShuffleAgreement = round3(float64(agree) / n)
	rep.RawECE = round3(ComputeECE(evalCalSamples(eval, 1), 15))
	rep.CalibratedECE = round3(ComputeECE(evalCalSamples(eval, rep.Temperature), 15))
	if a := AUROC(confs, oks); math.IsNaN(a) {
		rep.ConfidenceAUROC = -1 // undefined: every eval sample right, or every one wrong
	} else {
		rep.ConfidenceAUROC = round3(a)
	}
	rep.Coverage = round3(float64(covered) / n)
	if covered > 0 {
		rep.CoveredAccuracy = round3(float64(coveredCorrect) / float64(covered))
	}
	rep.LatencyP50MS = percentileInt64(lats, 0.50)
	rep.LatencyP95MS = percentileInt64(lats, 0.95)
	baseline := rep.MajorityShare
	if incN > 0 {
		v := round3(float64(incCorrect) / float64(incN))
		rep.IncumbentAccuracy = &v
		if v > baseline {
			baseline = v
		}
	}
	if len(eval) < KillCriteriaMinSamplesPerQuestion {
		rep.Blockers = append(rep.Blockers, "samples_below_500")
	}
	if rep.ModelAccuracy < baseline+KillCriteriaMinAccuracyGain {
		rep.Blockers = append(rep.Blockers, "accuracy_not_above_baseline_plus_5pp")
	}
	if rep.CalibratedECE > KillCriteriaMaxSegmentECE {
		rep.Blockers = append(rep.Blockers, "ece_above_0.15")
	}
	if rep.ConfidenceAUROC < KillCriteriaMinConfidenceAUROC {
		rep.Blockers = append(rep.Blockers, "confidence_auroc_below_0.75")
	}
	if rep.ShuffleAgreement < KillCriteriaMinShuffleAgreement {
		rep.Blockers = append(rep.Blockers, "shuffle_agreement_below_0.95")
	}
	if rep.LatencyP95MS > KillCriteriaMaxLatencyP95MS {
		rep.Blockers = append(rep.Blockers, "latency_p95_above_200ms")
	}
	rep.ReadyForLive = len(rep.Blockers) == 0
	return rep
}

// QuestionVariant rewrites a question's wording for prompt experiments (plan
// D1): empty fields keep the registered text. Criteria must use the same
// option keys as the registered question.
type QuestionVariant struct {
	Instructions string            `json:"instructions,omitempty"`
	Criteria     map[string]string `json:"criteria,omitempty"`
}

// ApplyVariant returns q with the variant's wording; the index placeholder is
// filled for instance questions. A variant whose option keys differ from q's
// is ignored for the criteria.
func ApplyVariant(q Question, v QuestionVariant) Question {
	_, idx, isInstance := splitInstanceID(q.ID)
	fill := func(s string) string {
		if isInstance {
			return strings.ReplaceAll(s, indexPlaceholder, strconv.Itoa(idx))
		}
		return s
	}
	if v.Instructions != "" {
		q.Instructions = fill(v.Instructions)
	}
	if len(v.Criteria) == len(q.Criteria) && len(v.Criteria) > 0 {
		same := true
		for k := range v.Criteria {
			if _, ok := q.Criteria[k]; !ok {
				same = false
				break
			}
		}
		if same {
			c := make(map[string]string, len(v.Criteria))
			for k, t := range v.Criteria {
				c[k] = fill(t)
			}
			q.Criteria = c
		}
	}
	return q
}
