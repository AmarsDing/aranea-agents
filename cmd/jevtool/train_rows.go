package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"aranea-agents/internal/decide"
)

// trainRow is the laya fine-tuning row ({state, questions, gold}, see
// laya.train.items_from_rows): questions keyed by id, gold as probabilities.
type trainRow struct {
	ID        string                                   `json:"id"`
	State     map[string]any                           `json:"state"`
	Questions map[string]trainQuestion                 `json:"questions"`
	Gold      map[string]map[string]map[string]float64 `json:"gold"`
}

type trainQuestion struct {
	Type         string            `json:"type"`
	Instructions string            `json:"instructions"`
	Criteria     map[string]string `json:"criteria"`
}

// runTrainRows exports labelled eval rows as laya training rows, keeping only
// the chosen side of the SplitFit split so evaluation rows never leak into
// training. Soft teacher labels are used when present, else one-hot gold.
func runTrainRows(args []string) error {
	fs := flag.NewFlagSet("train-rows", flag.ExitOnError)
	inPaths := fs.String("in", "", "Comma-separated labelled rows JSONL files")
	outPath := fs.String("out", "", "Output laya training JSONL")
	split := fs.String("split", "fit", "Which side to export: fit (training), eval or all")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *inPaths == "" || *outPath == "" {
		return fmt.Errorf("-in and -out are required")
	}
	var out []trainRow
	questions := 0
	for _, p := range strings.Split(*inPaths, ",") {
		rows, err := readEvalRows(strings.TrimSpace(p))
		if err != nil {
			return err
		}
		for _, r := range rows {
			fit := decide.SplitFit(r.splitKey())
			if (*split == "fit" && !fit) || (*split == "eval" && fit) {
				continue
			}
			tr, n, err := toTrainRow(r)
			if err != nil {
				return fmt.Errorf("row %s: %w", r.ID, err)
			}
			if n == 0 {
				continue
			}
			out = append(out, tr)
			questions += n
		}
	}
	if err := writeJSONL(*outPath, out); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "train-rows: split=%s rows=%d questions=%d\n", *split, len(out), questions)
	return nil
}

func toTrainRow(r evalRow) (trainRow, int, error) {
	tr := trainRow{ID: r.ID, State: r.State, Questions: map[string]trainQuestion{}, Gold: map[string]map[string]map[string]float64{}}
	for id, key := range r.Gold {
		q, ok := decide.QuestionDef(id)
		if !ok {
			return tr, 0, fmt.Errorf("unknown question %q", id)
		}
		if _, ok := q.Criteria[key]; !ok {
			return tr, 0, fmt.Errorf("gold %q is not an option of %s", key, id)
		}
		probs := map[string]float64{}
		if tp := r.TeacherProbs[id]; len(tp) > 0 {
			for k := range q.Criteria {
				probs[k] = tp[k]
			}
		} else {
			for k := range q.Criteria {
				probs[k] = 0
			}
			probs[key] = 1
		}
		tr.Questions[id] = trainQuestion{Type: "choice", Instructions: q.Instructions, Criteria: q.Criteria}
		tr.Gold[id] = map[string]map[string]float64{"probabilities": probs}
	}
	return tr, len(tr.Questions), nil
}
