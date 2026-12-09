package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"hash/fnv"
	"os"
	"sort"
	"strings"
	"time"

	"aranea-agents/internal/agent/intent"
	"aranea-agents/internal/decide"
)

// gateEvalRow is one labelled message of the recall_need evaluation set.
type gateEvalRow struct {
	ID          string `json:"id"`
	UserMessage string `json:"user_message"`
	GoldKey     string `json:"gold_key"`
	Lang        string `json:"lang,omitempty"`
	Tag         string `json:"tag,omitempty"`
	LabelSource string `json:"label_source,omitempty"`
}

type gateEvalMiss struct {
	ID          string  `json:"id"`
	Tag         string  `json:"tag,omitempty"`
	UserMessage string  `json:"user_message"`
	GoldKey     string  `json:"gold_key"`
	ModelKey    string  `json:"model_key"`
	Confidence  float64 `json:"confidence"`
	Incumbent   string  `json:"incumbent_key"`
}

type gateEvalSweepPoint struct {
	MinSkip           float64 `json:"min_skip"`
	Coverage          float64 `json:"coverage"`
	TakeoverPrecision float64 `json:"takeover_precision"`
	PolicyAccuracy    float64 `json:"policy_accuracy"`
	FalseSkipsByModel int     `json:"false_skips_by_model"`
	HelpfulOverrides  int     `json:"helpful_overrides"`
}

type gateEvalOutput struct {
	Endpoint     string         `json:"endpoint"`
	Model        string         `json:"model"`
	LabelSources map[string]int `json:"label_sources"`
	FitSamples   int            `json:"fit_samples"`
	EvalSamples  int            `json:"eval_samples"`
	// Temperature is fitted on the fit split only; every report below is
	// measured on the held-out eval split.
	Temperature float64                 `json:"temperature"`
	Raw         decide.RecallGateReport `json:"raw"`
	Calibrated  decide.RecallGateReport `json:"calibrated"`
	Sweep       []gateEvalSweepPoint    `json:"skip_floor_sweep"`
	ByTag       map[string][2]int       `json:"model_correct_by_tag"`
	Misses      []gateEvalMiss          `json:"model_misses"`
}

func runGateEval(args []string) error {
	fs := flag.NewFlagSet("gate-eval", flag.ExitOnError)
	inPath := fs.String("in", "", "Labelled JSONL ({id, user_message, gold_key[, lang, tag, label_source]})")
	url := fs.String("url", os.Getenv("ARANEA_JEV_URL"), "Decision model base URL (default ARANEA_JEV_URL)")
	model := fs.String("model", os.Getenv("ARANEA_JEV_MODEL"), "Decision model name (default ARANEA_JEV_MODEL)")
	timeout := fs.Duration("timeout", 5*time.Second, "Per-message budget for both option orders")
	minSkip := fs.Float64("min-skip", decide.DefaultRecallSkipMinConfidence, "Confidence floor for skipping recall")
	minRecall := fs.Float64("min-recall", decide.DefaultRecallKeepMinConfidence, "Confidence floor for keeping recall")
	reportPath := fs.String("report", "", "Write the JSON report here (empty = stdout)")
	predsPath := fs.String("out-preds", "", "Write per-message raw predictions JSONL here")
	tempsPath := fs.String("out-temps", "", "Merge the fitted q:recall_need temperature into this JSON file")
	epoch := fs.String("epoch", os.Getenv("ARANEA_JEV_EPOCH"), "Model generation being evaluated (default ARANEA_JEV_EPOCH); required with -out-temps")
	trainPath := fs.String("out-train", "", "Write the fit split as training rows ({state, questions, gold}) here")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*inPath) == "" {
		return fmt.Errorf("-in path required")
	}
	if strings.TrimSpace(*url) == "" {
		return fmt.Errorf("decision model URL required (-url or ARANEA_JEV_URL)")
	}
	if strings.TrimSpace(*tempsPath) != "" && strings.TrimSpace(*epoch) == "" {
		return fmt.Errorf("-epoch required with -out-temps: temperatures are only valid for the generation they were fitted on")
	}
	rows, err := readGateEvalRows(*inPath)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return fmt.Errorf("no labelled rows in %s", *inPath)
	}

	// Raw distributions only: no calibration temperature may be attached here.
	dec := decide.NewHTTPDecider(*url, *model, *timeout, nil)
	th := decide.RecallGateThresholds{MinSkip: *minSkip, MinRecall: *minRecall}

	samples := make([]decide.RecallGateSample, 0, len(rows))
	tags := make(map[string]string, len(rows))
	sources := map[string]int{}
	for i, r := range rows {
		primary, reversed, latency, err := decide.AskRecallNeed(context.Background(), dec, r.UserMessage, *timeout)
		if err != nil {
			return fmt.Errorf("row %d (%s): %w", i+1, r.ID, err)
		}
		if primary.Source != decide.AnswerSourceSystemOne || reversed.Source != decide.AnswerSourceSystemOne {
			return fmt.Errorf("row %d (%s): endpoint did not return real probabilities (/v1/systemone unavailable)", i+1, r.ID)
		}
		samples = append(samples, decide.RecallGateSample{
			ID:            r.ID,
			Message:       r.UserMessage,
			GoldKey:       r.GoldKey,
			IncumbentSkip: intent.SkipForDirectReply(r.UserMessage),
			Primary:       primary.Probabilities,
			Reversed:      reversed.Probabilities,
			LatencyMS:     latency,
		})
		tags[r.ID] = r.Tag
		src := r.LabelSource
		if src == "" {
			src = "unspecified"
		}
		sources[src]++
		if (i+1)%50 == 0 {
			fmt.Fprintf(os.Stderr, "asked %d/%d\n", i+1, len(rows))
		}
	}

	// Stable, label-agnostic split by id hash: temperature is fitted on one
	// half and every reported number comes from the other half.
	var fit, eval []decide.RecallGateSample
	for _, s := range samples {
		h := fnv.New32a()
		_, _ = h.Write([]byte(s.ID))
		if h.Sum32()%2 == 0 {
			fit = append(fit, s)
		} else {
			eval = append(eval, s)
		}
	}
	temp := decide.FitRecallTemperature(fit)

	out := gateEvalOutput{
		Endpoint:     *url,
		Model:        *model,
		LabelSources: sources,
		FitSamples:   len(fit),
		EvalSamples:  len(eval),
		Temperature:  temp,
		Raw:          decide.EvaluateRecallGate(eval, 1.0, th),
		Calibrated:   decide.EvaluateRecallGate(eval, temp, th),
		ByTag:        map[string][2]int{},
	}
	for _, floor := range []float64{0.70, 0.80, 0.85, 0.90, 0.95, 0.98} {
		rep := decide.EvaluateRecallGate(eval, temp, decide.RecallGateThresholds{MinSkip: floor, MinRecall: *minRecall})
		out.Sweep = append(out.Sweep, gateEvalSweepPoint{
			MinSkip:           floor,
			Coverage:          rep.Coverage,
			TakeoverPrecision: rep.TakeoverPrecision,
			PolicyAccuracy:    rep.PolicyAccuracy,
			FalseSkipsByModel: rep.FalseSkipsByModel,
			HelpfulOverrides:  rep.HelpfulOverrides,
		})
	}
	for _, s := range eval {
		pa, ca := decide.ApplyTemperatureCalibration(s.Primary, temp)
		pb, cb := decide.ApplyTemperatureCalibration(s.Reversed, temp)
		verdict := decide.JudgeRecallAnswers(
			decide.Answer{Probabilities: pa, Confidence: ca, Source: decide.AnswerSourceSystemOne},
			decide.Answer{Probabilities: pb, Confidence: cb, Source: decide.AnswerSourceSystemOne}, th)
		tag := tags[s.ID]
		counts := out.ByTag[tag]
		counts[1]++
		if verdict.Key == s.GoldKey {
			counts[0]++
		} else {
			incumbent := decide.RecallKeyRecall
			if s.IncumbentSkip {
				incumbent = decide.RecallKeyNoRecall
			}
			out.Misses = append(out.Misses, gateEvalMiss{
				ID: s.ID, Tag: tag, UserMessage: s.Message, GoldKey: s.GoldKey,
				ModelKey: verdict.Key, Confidence: verdict.Confidence, Incumbent: incumbent,
			})
		}
		out.ByTag[tag] = counts
	}
	sort.Slice(out.Misses, func(i, j int) bool { return out.Misses[i].Confidence > out.Misses[j].Confidence })

	if p := strings.TrimSpace(*predsPath); p != "" {
		if err := writeJSONL(p, samples); err != nil {
			return err
		}
	}
	if p := strings.TrimSpace(*trainPath); p != "" {
		if err := writeGateTrainRows(p, fit); err != nil {
			return err
		}
	}
	if p := strings.TrimSpace(*tempsPath); p != "" {
		if err := mergeTemperature(p, strings.TrimSpace(*epoch), decide.TempQuestionKey(decide.RecallNeedQuestionID), temp); err != nil {
			return err
		}
	}
	body, _ := json.MarshalIndent(out, "", "  ")
	if p := strings.TrimSpace(*reportPath); p != "" {
		if err := os.WriteFile(p, body, 0o644); err != nil {
			return err
		}
	} else {
		fmt.Println(string(body))
	}
	c := out.Calibrated
	fmt.Fprintf(os.Stderr,
		"recall_need gate-eval: eval=%d T=%.3f model_acc=%.3f incumbent_acc=%.3f policy_acc=%.3f shuffle=%.3f ece=%.3f auroc=%.3f coverage=%.3f false_skips_by_model=%d p95=%dms ready_for_live=%v blockers=%v\n",
		c.Samples, temp, c.ModelAccuracy, c.IncumbentAccuracy, c.PolicyAccuracy, c.ShuffleAgreement,
		c.CalibratedECE, c.ConfidenceAUROC, c.Coverage, c.FalseSkipsByModel, c.LatencyP95MS, c.ReadyForLive, c.Blockers)
	return nil
}

func readGateEvalRows(path string) ([]gateEvalRow, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var rows []gateEvalRow
	seen := map[string]struct{}{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4<<20)
	line := 0
	for sc.Scan() {
		line++
		text := strings.TrimSpace(sc.Text())
		if text == "" {
			continue
		}
		var r gateEvalRow
		if err := json.Unmarshal([]byte(text), &r); err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		r.UserMessage = strings.TrimSpace(r.UserMessage)
		if r.ID == "" || r.UserMessage == "" {
			return nil, fmt.Errorf("line %d: id and user_message are required", line)
		}
		if r.GoldKey != decide.RecallKeyRecall && r.GoldKey != decide.RecallKeyNoRecall {
			return nil, fmt.Errorf("line %d: gold_key must be %q or %q", line, decide.RecallKeyRecall, decide.RecallKeyNoRecall)
		}
		if _, dup := seen[r.ID]; dup {
			return nil, fmt.Errorf("line %d: duplicate id %q", line, r.ID)
		}
		seen[r.ID] = struct{}{}
		rows = append(rows, r)
	}
	return rows, sc.Err()
}

func writeJSONL[T any](path string, rows []T) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	for _, r := range rows {
		if err := enc.Encode(r); err != nil {
			return err
		}
	}
	return nil
}

// writeGateTrainRows emits the fit split in the same row shape as
// `jevtool harvest` ({state, questions, gold}). Labels in the evaluation set are
// not human-verified gold unless its label_source says so, hence pseudo_gold.
func writeGateTrainRows(path string, fit []decide.RecallGateSample) error {
	qdef, ok := decide.QuestionDef(decide.RecallNeedQuestionID)
	if !ok {
		return fmt.Errorf("recall_need question is not registered")
	}
	rows := make([]decide.HarvestRow, 0, len(fit))
	for _, s := range fit {
		other := decide.RecallKeyNoRecall
		if s.GoldKey == decide.RecallKeyNoRecall {
			other = decide.RecallKeyRecall
		}
		rows = append(rows, decide.HarvestRow{
			CorrelationID: s.ID,
			Plane:         qdef.Plane,
			State:         map[string]any{"user_message": s.Message},
			Questions:     []decide.Question{qdef},
			Gold:          map[string]map[string]float64{qdef.ID: {s.GoldKey: 1.0, other: 0.0}},
			PseudoGold:    true,
		})
	}
	return writeJSONL(path, rows)
}

// mergeTemperature writes key=temp into a bound temperature file for epoch,
// keeping the other temperatures already there. A file fitted on another
// generation is refused rather than mixed; a legacy unbound file is upgraded.
func mergeTemperature(path, epoch, key string, temp float64) error {
	cf := decide.CalibrationFile{Epoch: epoch, Temperatures: map[string]float64{}}
	if b, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(b))) > 0 {
		existing, err := decide.ParseCalibration(b)
		if err != nil {
			return fmt.Errorf("existing %s is not a temperature file: %w", path, err)
		}
		if existing.Epoch != "" && existing.Epoch != epoch {
			return fmt.Errorf("existing %s was fitted on %q, not %q; write a new file", path, existing.Epoch, epoch)
		}
		for k, v := range existing.Temperatures {
			cf.Temperatures[k] = v
		}
	}
	cf.Temperatures[key] = temp
	body, _ := json.MarshalIndent(cf, "", "  ")
	return os.WriteFile(path, body, 0o644)
}
