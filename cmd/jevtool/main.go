// Command jevtool harvests JEV shadow decision_records into laya.train JSONL
// and fits per-bucket calibration temperatures for HTTPDecider (ARANEA_JEV_TEMPS_JSON).
//
// Usage:
//
//	go run ./cmd/jevtool harvest   -dsn "$ARANEA_PG_DSN" -since 2026-12-01 -out shadow_v1.jsonl
//	go run ./cmd/jevtool report    -dsn "$ARANEA_PG_DSN" -since 2026-12-08
//	go run ./cmd/jevtool label     -in rows.jsonl -base-url http://192.168.1.79:8102/v1 -out labelled.jsonl  (key in JEV_TEACHER_KEY)
//	go run ./cmd/jevtool eval      -in labelled.jsonl -url http://192.168.1.79:8101 -report eval.json [-variant zh.json]
//	go run ./cmd/jevtool calibrate -in eval_preds.jsonl -epoch spark:laya-multilingual:v1 -out temps.json
//	go run ./cmd/jevtool gate-eval -in recall_need_labelled.jsonl -epoch spark:laya-multilingual:v1 -report report.json -out-temps temps.json
//
// Temperature files carry the model generation they were fitted on
// ({"epoch", "temperatures"}); live gates ignore them on any other generation.
//
// gate-eval measures the recall_need live gate offline: it asks the decision
// model under both option orders, fits the per-question temperature on half
// the rows, and reports the kill-criteria verdict on the other half.
package main

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"aranea-agents/internal/biz/decision"
	"aranea-agents/internal/decide"

	_ "github.com/lib/pq"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "harvest":
		if err := runHarvest(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "jevtool harvest: %v\n", err)
			os.Exit(1)
		}
	case "calibrate":
		if err := runCalibrate(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "jevtool calibrate: %v\n", err)
			os.Exit(1)
		}
	case "report":
		if err := runReport(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "jevtool report: %v\n", err)
			os.Exit(1)
		}
	case "eval":
		if err := runEval(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "jevtool eval: %v\n", err)
			os.Exit(1)
		}
	case "label":
		if err := runLabel(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "jevtool label: %v\n", err)
			os.Exit(1)
		}
	case "train-rows":
		if err := runTrainRows(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "jevtool train-rows:", err)
			os.Exit(1)
		}
	case "prune":
		if err := runPrune(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "jevtool prune:", err)
			os.Exit(1)
		}
	case "gate-eval":
		if err := runGateEval(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "jevtool gate-eval: %v\n", err)
			os.Exit(1)
		}
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "Usage: jevtool <harvest|report|eval|label|train-rows|prune|calibrate|gate-eval> [flags]")
}

// recordWindow is the -since / -until filter shared by harvest and report.
type recordWindow struct {
	dsn, since, until string
	limit             int
}

func (w *recordWindow) bind(fs *flag.FlagSet) {
	fs.StringVar(&w.dsn, "dsn", os.Getenv("ARANEA_PG_DSN"), "Postgres DSN (default ARANEA_PG_DSN)")
	fs.StringVar(&w.since, "since", "", "Only records created at or after this time (RFC3339 or YYYY-MM-DD, UTC)")
	fs.StringVar(&w.until, "until", "", "Only records created before this time (RFC3339 or YYYY-MM-DD, UTC)")
	fs.IntVar(&w.limit, "limit", 20000, "Max decision_records rows to scan")
}

// normalizeBound accepts RFC3339 or a bare UTC date and returns the string
// form stored in decision_records.created_at (RFC3339, UTC), which sorts
// lexically.
func normalizeBound(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	if t, err := time.Parse("2006-01-02", v); err == nil {
		return t.UTC().Format(time.RFC3339), nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return "", fmt.Errorf("time %q: want RFC3339 or YYYY-MM-DD", v)
	}
	return t.UTC().Format(time.RFC3339), nil
}

// loadDecisionRecords reads shadow and outcome records in the window, oldest
// first.
func loadDecisionRecords(w recordWindow) ([]decision.Record, error) {
	if strings.TrimSpace(w.dsn) == "" {
		return nil, fmt.Errorf("postgres DSN required (-dsn or ARANEA_PG_DSN)")
	}
	since, err := normalizeBound(w.since)
	if err != nil {
		return nil, err
	}
	until, err := normalizeBound(w.until)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("postgres", w.dsn)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rows, err := db.QueryContext(ctx, `
SELECT category, outcome, reasoning, metadata, created_at
FROM decision_records
WHERE category IN ('memory_shadow', 'jev_shadow', 'jev_outcome')
  AND ($1 = '' OR created_at >= $1)
  AND ($2 = '' OR created_at < $2)
ORDER BY created_at ASC
LIMIT $3`, since, until, w.limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var recs []decision.Record
	for rows.Next() {
		var cat, outcome, reasoning, metaRaw, createdAt string
		if err := rows.Scan(&cat, &outcome, &reasoning, &metaRaw, &createdAt); err != nil {
			return nil, err
		}
		meta := map[string]any{}
		_ = json.Unmarshal([]byte(metaRaw), &meta)
		recs = append(recs, decision.Record{
			Category:  decision.Category(cat),
			Outcome:   outcome,
			Reasoning: reasoning,
			Metadata:  meta,
			CreatedAt: createdAt,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(recs) == w.limit {
		fmt.Fprintf(os.Stderr, "warning: hit -limit %d; records after %s are missing. Narrow -since/-until or raise -limit.\n", w.limit, recs[len(recs)-1].CreatedAt)
	}
	return recs, nil
}

func runHarvest(args []string) error {
	fs := flag.NewFlagSet("harvest", flag.ExitOnError)
	var w recordWindow
	w.bind(fs)
	outPath := fs.String("out", "", "Output JSONL path (empty = stdout)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	recs, err := loadDecisionRecords(w)
	if err != nil {
		return err
	}

	harvested, stats := decide.HarvestFromShadowRecords(recs)
	out := os.Stdout
	if strings.TrimSpace(*outPath) != "" {
		f, err := os.Create(*outPath)
		if err != nil {
			return err
		}
		defer f.Close()
		out = f
	}
	enc := json.NewEncoder(out)
	for _, r := range harvested {
		if err := enc.Encode(r); err != nil {
			return err
		}
	}
	summary, _ := json.MarshalIndent(stats, "", "  ")
	fmt.Fprintf(os.Stderr, "Harvest summary:\n%s\n", summary)
	return nil
}

func runCalibrate(args []string) error {
	fs := flag.NewFlagSet("calibrate", flag.ExitOnError)
	inPath := fs.String("in", "", "Input prediction JSONL path ({question_type, option_count, probabilities, gold_key})")
	outPath := fs.String("out", "", "Output temperatures JSON path (empty = stdout)")
	epoch := fs.String("epoch", os.Getenv("ARANEA_JEV_EPOCH"), "Model generation the predictions came from (default ARANEA_JEV_EPOCH); written into the file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*inPath) == "" {
		return fmt.Errorf("-in path required")
	}
	if strings.TrimSpace(*epoch) == "" {
		return fmt.Errorf("-epoch required: temperatures are only valid for the model generation they were fitted on")
	}
	f, err := os.Open(*inPath)
	if err != nil {
		return err
	}
	defer f.Close()

	var samples []decide.CalibrationSample
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var row struct {
			QuestionType  string             `json:"question_type"`
			OptionCount   int                `json:"option_count"`
			Probabilities map[string]float64 `json:"probabilities"`
			GoldKey       string             `json:"gold_key"`
		}
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return err
		}
		samples = append(samples, decide.CalibrationSample{
			QuestionType:  row.QuestionType,
			OptionCount:   row.OptionCount,
			Probabilities: row.Probabilities,
			GoldKey:       row.GoldKey,
		})
	}
	if err := sc.Err(); err != nil {
		return err
	}
	temps, reports := decide.FitBucketTemperatures(samples)
	outBytes, _ := json.MarshalIndent(decide.CalibrationFile{Epoch: strings.TrimSpace(*epoch), Temperatures: temps}, "", "  ")
	if strings.TrimSpace(*outPath) != "" {
		if err := os.WriteFile(*outPath, outBytes, 0o644); err != nil {
			return err
		}
	} else {
		fmt.Println(string(outBytes))
	}
	repBytes, _ := json.MarshalIndent(reports, "", "  ")
	fmt.Fprintf(os.Stderr, "Calibration reports:\n%s\n", repBytes)
	return nil
}
