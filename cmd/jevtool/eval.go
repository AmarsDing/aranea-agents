package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"aranea-agents/internal/decide"
)

// evalRow is one labelled row for `jevtool eval` and `jevtool label`: a model
// input state, the questions asked about it with their gold keys, and the
// incumbent's verdicts where one exists.
type evalRow struct {
	ID        string            `json:"id"`
	State     map[string]any    `json:"state"`
	Questions []string          `json:"questions,omitempty"`
	Gold      map[string]string `json:"gold,omitempty"`
	Incumbent map[string]string `json:"incumbent,omitempty"`
	Tag       string            `json:"tag,omitempty"`
	// Group keeps related rows (for example variants of one coding task) on
	// the same side of the fit / evaluation split; empty means the row id.
	Group string `json:"group,omitempty"`
	// TeacherProbs is filled by `jevtool label`: the teacher's vote share per
	// option, per question.
	TeacherProbs map[string]map[string]float64 `json:"teacher_probs,omitempty"`
}

// splitKey is the key SplitFit uses for this row.
func (r evalRow) splitKey() string {
	if g := strings.TrimSpace(r.Group); g != "" {
		return g
	}
	return r.ID
}

func (r evalRow) questionIDs() []string {
	if len(r.Gold) > 0 {
		ids := make([]string, 0, len(r.Gold))
		for id := range r.Gold {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		return ids
	}
	return append([]string(nil), r.Questions...)
}

func readEvalRows(path string) ([]evalRow, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var rows []evalRow
	seen := map[string]struct{}{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8<<20)
	line := 0
	for sc.Scan() {
		line++
		text := strings.TrimSpace(sc.Text())
		if text == "" {
			continue
		}
		var r evalRow
		if err := json.Unmarshal([]byte(text), &r); err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		if r.ID == "" || len(r.State) == 0 {
			return nil, fmt.Errorf("line %d: id and state are required", line)
		}
		if _, dup := seen[r.ID]; dup {
			return nil, fmt.Errorf("line %d: duplicate id %q", line, r.ID)
		}
		seen[r.ID] = struct{}{}
		rows = append(rows, r)
	}
	return rows, sc.Err()
}

func readVariants(path string) (map[string]decide.QuestionVariant, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var v map[string]decide.QuestionVariant
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, fmt.Errorf("variant file: %w", err)
	}
	return v, nil
}

// buildQuestions resolves ids to definitions with an optional wording variant
// per base question, in the given option order (reversed or sorted).
func buildQuestions(ids []string, variants map[string]decide.QuestionVariant, reversed bool) ([]decide.Question, error) {
	qs := make([]decide.Question, 0, len(ids))
	for _, id := range ids {
		q, ok := decide.QuestionDef(id)
		if !ok {
			return nil, fmt.Errorf("unknown question %q", id)
		}
		if v, ok := variants[decide.BaseQuestionID(id)]; ok {
			q = decide.ApplyVariant(q, v)
		}
		keys := make([]string, 0, len(q.Criteria))
		for k := range q.Criteria {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if reversed {
			for a, b := 0, len(keys)-1; a < b; a, b = a+1, b-1 {
				keys[a], keys[b] = keys[b], keys[a]
			}
		}
		q.OptionOrder = keys
		qs = append(qs, q)
	}
	return qs, nil
}

type evalOutput struct {
	Endpoint string                      `json:"endpoint"`
	Model    string                      `json:"model"`
	Variant  string                      `json:"variant,omitempty"`
	Rows     int                         `json:"rows"`
	Failed   int                         `json:"failed_rows"`
	Report   []decide.QuestionEvalReport `json:"questions"`
}

// runEval asks every row's questions in both option orders (one request per
// order), fits a per-question temperature on half the rows and reports the
// kill criteria on the other half.
func runEval(args []string) error {
	fs := flag.NewFlagSet("eval", flag.ExitOnError)
	inPath := fs.String("in", "", "Labelled rows JSONL ({id, state, gold, incumbent, tag})")
	url := fs.String("url", os.Getenv("ARANEA_JEV_URL"), "Decision model base URL")
	model := fs.String("model", os.Getenv("ARANEA_JEV_MODEL"), "Decision model name")
	variantPath := fs.String("variant", "", "Optional wording variants JSON ({base_question: {instructions, criteria}})")
	timeout := fs.Duration("timeout", 10*time.Second, "Per-request budget")
	workers := fs.Int("concurrency", 1, "Parallel rows (latency figures include queueing above 1)")
	reportPath := fs.String("report", "", "Write the JSON report here (empty = stdout)")
	predsPath := fs.String("out-preds", "", "Write raw per-question predictions JSONL here")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*inPath) == "" || strings.TrimSpace(*url) == "" {
		return fmt.Errorf("-in and -url (or ARANEA_JEV_URL) are required")
	}
	rows, err := readEvalRows(*inPath)
	if err != nil {
		return err
	}
	variants, err := readVariants(*variantPath)
	if err != nil {
		return err
	}
	dec := decide.NewHTTPDecider(*url, *model, *timeout, nil)

	var mu sync.Mutex
	var samples []decide.EvalSample
	failed := 0
	jobs := make(chan evalRow)
	var wg sync.WaitGroup
	if *workers < 1 {
		*workers = 1
	}
	for w := 0; w < *workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for r := range jobs {
				got, err := evalOneRow(dec, r, variants, *timeout)
				mu.Lock()
				if err != nil {
					failed++
					fmt.Fprintf(os.Stderr, "row %s: %v\n", r.ID, err)
				} else {
					samples = append(samples, got...)
				}
				mu.Unlock()
			}
		}()
	}
	for i, r := range rows {
		jobs <- r
		if (i+1)%50 == 0 {
			fmt.Fprintf(os.Stderr, "asked %d/%d\n", i+1, len(rows))
		}
	}
	close(jobs)
	wg.Wait()

	out := evalOutput{Endpoint: *url, Model: *model, Variant: *variantPath, Rows: len(rows), Failed: failed,
		Report: decide.EvaluateQuestions(samples)}
	if p := strings.TrimSpace(*predsPath); p != "" {
		sort.Slice(samples, func(i, j int) bool {
			if samples[i].RowID != samples[j].RowID {
				return samples[i].RowID < samples[j].RowID
			}
			return samples[i].QuestionID < samples[j].QuestionID
		})
		if err := writeJSONL(p, samples); err != nil {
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
	for _, q := range out.Report {
		inc := "-"
		if q.IncumbentAccuracy != nil {
			inc = fmt.Sprintf("%.3f", *q.IncumbentAccuracy)
		}
		fmt.Fprintf(os.Stderr, "%-20s n=%-4d acc=%.3f incumbent=%s majority=%.3f shuffle=%.3f ece=%.3f auroc=%.3f cover=%.3f@%.3f p95=%dms ready=%v %v\n",
			q.Question, q.Samples, q.ModelAccuracy, inc, q.MajorityShare, q.ShuffleAgreement, q.CalibratedECE,
			q.ConfidenceAUROC, q.Coverage, q.CoveredAccuracy, q.LatencyP95MS, q.ReadyForLive, q.Blockers)
	}
	return nil
}

func evalOneRow(dec decide.Decider, r evalRow, variants map[string]decide.QuestionVariant, timeout time.Duration) ([]decide.EvalSample, error) {
	fillIncumbents(&r)
	if len(r.Gold) == 0 {
		// Nothing to score: the labeller accepted no gold for this row.
		return nil, nil
	}
	ids := r.questionIDs()
	ask := func(reversed bool) (map[string]decide.Answer, int64, error) {
		qs, err := buildQuestions(ids, variants, reversed)
		if err != nil {
			return nil, 0, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		start := time.Now()
		ans, err := dec.Decide(ctx, r.State, qs)
		return ans, time.Since(start).Milliseconds(), err
	}
	pa, la, err := ask(false)
	if err != nil {
		return nil, err
	}
	pb, lb, err := ask(true)
	if err != nil {
		return nil, err
	}
	lat := la
	if lb > lat {
		lat = lb
	}
	out := make([]decide.EvalSample, 0, len(ids))
	for _, id := range ids {
		a, okA := pa[id]
		b, okB := pb[id]
		if !okA || !okB {
			continue
		}
		if a.Source != decide.AnswerSourceSystemOne || b.Source != decide.AnswerSourceSystemOne {
			return nil, fmt.Errorf("endpoint did not return real probabilities")
		}
		out = append(out, decide.EvalSample{
			RowID: r.splitKey(), QuestionID: id, Gold: r.Gold[id], Incumbent: r.Incumbent[id],
			Primary: a.Probabilities, Reversed: b.Probabilities, LatencyMS: lat, Tag: r.Tag,
		})
	}
	return out, nil
}
