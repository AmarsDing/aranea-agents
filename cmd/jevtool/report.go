package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"

	"aranea-agents/internal/decide"
)

// runReport prints the shadow health report for a time window: per question,
// how often the decision model answered, its agreement with the incumbent,
// shuffle consistency, confidence and latency spread, live-gate reasons and
// label coverage; per day, volumes and recorder drops.
func runReport(args []string) error {
	fs := flag.NewFlagSet("report", flag.ExitOnError)
	var w recordWindow
	w.bind(fs)
	jsonOut := fs.String("json", "", "Also write the full JSON report here")
	if err := fs.Parse(args); err != nil {
		return err
	}
	recs, err := loadDecisionRecords(w)
	if err != nil {
		return err
	}
	rep := decide.BuildShadowReport(recs)
	if p := strings.TrimSpace(*jsonOut); p != "" {
		body, _ := json.MarshalIndent(rep, "", "  ")
		if err := os.WriteFile(p, body, 0o644); err != nil {
			return err
		}
	}
	printReport(w, rep)
	return nil
}

func printReport(w recordWindow, rep decide.ShadowReport) {
	window := "all time"
	if w.since != "" || w.until != "" {
		window = fmt.Sprintf("[%s, %s)", orDash(w.since), orDash(w.until))
	}
	fmt.Printf("JEV shadow report %s: %d shadow records, %d outcome records\n\n", window, rep.ShadowRecords, rep.OutcomeRecords)
	qids := make([]string, 0, len(rep.Questions))
	for q := range rep.Questions {
		qids = append(qids, q)
	}
	sort.Strings(qids)
	fmt.Printf("%-26s %6s %6s %6s %6s %7s %7s %18s %11s %7s\n",
		"question", "n", "model", "both", "calib", "agree", "shuffle", "conf p10/p50/p90", "ms p50/p95", "labels")
	for _, q := range qids {
		s := rep.Questions[q]
		fmt.Printf("%-26s %6d %6d %6d %6d %7s %7s %18s %11s %7d\n",
			q, s.Records, s.WithModel, s.WithBothOrders, s.Calibrated, ratio(s.AgreeWithIncumbent), ratio(s.ShuffleAgreement),
			fmt.Sprintf("%.2f/%.2f/%.2f", s.ConfidenceP10, s.ConfidenceP50, s.ConfidenceP90),
			fmt.Sprintf("%d/%d", s.LatencyP50MS, s.LatencyP95MS), s.WithOutcome)
	}
	fmt.Println()
	for _, q := range qids {
		s := rep.Questions[q]
		fmt.Printf("%s\n  incumbent keys: %s\n  model keys:     %s\n", q, kv(s.IncumbentKeys), kv(s.ModelKeys))
		if len(s.LiveReasons) > 0 {
			fmt.Printf("  live reasons:   %s\n", kv(s.LiveReasons))
		}
		if len(s.Epochs) > 0 {
			fmt.Printf("  epochs:         %s\n", kv(s.Epochs))
		}
	}
	days := make([]string, 0, len(rep.Days))
	for d := range rep.Days {
		days = append(days, d)
	}
	sort.Strings(days)
	fmt.Printf("\n%-10s %7s %8s %8s\n", "day", "shadow", "labels", "dropped")
	for _, d := range days {
		ds := rep.Days[d]
		fmt.Printf("%-10s %7d %8d %8d\n", d, ds.Shadow, ds.Outcomes, ds.RecorderDropped)
	}
}

func kv(m map[string]int) string {
	type pair struct {
		k string
		v int
	}
	ps := make([]pair, 0, len(m))
	for k, v := range m {
		ps = append(ps, pair{k, v})
	}
	sort.Slice(ps, func(i, j int) bool {
		if ps[i].v != ps[j].v {
			return ps[i].v > ps[j].v
		}
		return ps[i].k < ps[j].k
	})
	parts := make([]string, 0, len(ps))
	for _, p := range ps {
		k := p.k
		if k == "" {
			k = "(empty)"
		}
		parts = append(parts, fmt.Sprintf("%s=%d", k, p.v))
	}
	return strings.Join(parts, " ")
}

func ratio(v *float64) string {
	if v == nil {
		return "-"
	}
	return fmt.Sprintf("%.3f", *v)
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}
