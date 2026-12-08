// Command jevtool harvests JEV shadow decision_records into laya.train JSONL
// and fits per-bucket calibration temperatures for HTTPDecider (ARANEA_JEV_TEMPS_JSON).
//
// Usage:
//
//	go run ./cmd/jevtool harvest   -dsn "$ARANEA_PG_DSN" -out shadow_v1.jsonl
//	go run ./cmd/jevtool calibrate -in eval_preds.jsonl  -out temps.json
//	go run ./cmd/jevtool gate-eval -in recall_need_labelled.jsonl -report report.json -out-temps temps.json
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
	fmt.Fprintln(os.Stderr, "Usage: jevtool <harvest|calibrate|gate-eval> [flags]")
}

func runHarvest(args []string) error {
	fs := flag.NewFlagSet("harvest", flag.ExitOnError)
	dsn := fs.String("dsn", os.Getenv("ARANEA_PG_DSN"), "Postgres DSN (default ARANEA_PG_DSN)")
	outPath := fs.String("out", "", "Output JSONL path (empty = stdout)")
	limit := fs.Int("limit", 10000, "Max decision_records rows to scan")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*dsn) == "" {
		return fmt.Errorf("postgres DSN required (-dsn or ARANEA_PG_DSN)")
	}
	db, err := sql.Open("postgres", *dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	rows, err := db.QueryContext(ctx, `
SELECT category, outcome, reasoning, metadata
FROM decision_records
WHERE category IN ('memory_shadow', 'jev_shadow')
ORDER BY created_at ASC
LIMIT $1`, *limit)
	if err != nil {
		return err
	}
	defer rows.Close()

	var recs []decision.Record
	for rows.Next() {
		var cat, outcome, reasoning, metaRaw string
		if err := rows.Scan(&cat, &outcome, &reasoning, &metaRaw); err != nil {
			return err
		}
		meta := map[string]any{}
		_ = json.Unmarshal([]byte(metaRaw), &meta)
		recs = append(recs, decision.Record{
			Category:  decision.Category(cat),
			Outcome:   outcome,
			Reasoning: reasoning,
			Metadata:  meta,
		})
	}
	if err := rows.Err(); err != nil {
		return err
	}

	harvested, stats := decide.HarvestFromShadowRecords(recs)
	w := os.Stdout
	if strings.TrimSpace(*outPath) != "" {
		f, err := os.Create(*outPath)
		if err != nil {
			return err
		}
		defer f.Close()
		w = f
	}
	enc := json.NewEncoder(w)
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
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*inPath) == "" {
		return fmt.Errorf("-in path required")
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
	outBytes, _ := json.MarshalIndent(temps, "", "  ")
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
