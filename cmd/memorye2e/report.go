package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"
)

type httpClientT = http.Client

func newHTTP() *http.Client { return &http.Client{Timeout: 30 * time.Second} }

type condStats struct {
	Correct  int     `json:"correct"`
	Total    int     `json:"total"`
	Accuracy float64 `json:"accuracy"`
	AvgChars float64 `json:"avg_memory_chars"`
}

type pairStats struct {
	Fixed  int `json:"fixed"`  // wrong in the baseline, right in the variant
	Broken int `json:"broken"` // right in the baseline, wrong in the variant
}

type report struct {
	Dataset      string                           `json:"dataset"`
	Model        string                           `json:"model"`
	Approve      string                           `json:"approve"`
	Questions    int                              `json:"questions"`
	Overall      map[string]*condStats            `json:"overall"`
	ByCategory   map[string]map[string]*condStats `json:"by_category"`
	Paired       map[string]pairStats             `json:"paired"`
	Writes       writeStats                       `json:"writes"`
	ActiveFacts  int                              `json:"active_facts"`
	Superseded   int                              `json:"superseded_facts"`
	LLMCalls     int64                            `json:"llm_calls"`
	PromptTokens int64                            `json:"llm_prompt_tokens"`
	OutputTokens int64                            `json:"llm_completion_tokens"`
	Elapsed      string                           `json:"elapsed"`
}

func writeReport(outDir, dataset, approve, model string, results []*qResult, ws writeStats, active, superseded int, llm *llmClient, elapsed time.Duration) error {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	rep := report{
		Dataset: dataset, Model: model, Approve: approve, Questions: len(results),
		Overall: map[string]*condStats{}, ByCategory: map[string]map[string]*condStats{},
		Paired: map[string]pairStats{}, Writes: ws, ActiveFacts: active, Superseded: superseded,
		LLMCalls: llm.calls.Load(), PromptTokens: llm.promptTokens.Load(), OutputTokens: llm.completionTokens.Load(),
		Elapsed: elapsed.Round(time.Second).String(),
	}
	add := func(m map[string]*condStats, cond string, ok bool, chars int) {
		s := m[cond]
		if s == nil {
			s = &condStats{}
			m[cond] = s
		}
		s.Total++
		if ok {
			s.Correct++
		}
		s.AvgChars += float64(chars)
	}
	for _, r := range results {
		if rep.ByCategory[r.Category] == nil {
			rep.ByCategory[r.Category] = map[string]*condStats{}
		}
		for _, cond := range conditions {
			add(rep.Overall, cond, r.Correct[cond], r.MemoryChars[cond])
			add(rep.ByCategory[r.Category], cond, r.Correct[cond], r.MemoryChars[cond])
		}
		for _, pair := range [][2]string{{"none", "facts"}, {"facts", "both"}, {"evidence", "both"}, {"facts", "evidence"}} {
			key := pair[0] + "->" + pair[1]
			p := rep.Paired[key]
			a, b := r.Correct[pair[0]], r.Correct[pair[1]]
			if !a && b {
				p.Fixed++
			}
			if a && !b {
				p.Broken++
			}
			rep.Paired[key] = p
		}
	}
	finish := func(m map[string]*condStats) {
		for _, s := range m {
			if s.Total > 0 {
				s.Accuracy = float64(s.Correct) / float64(s.Total)
				s.AvgChars /= float64(s.Total)
			}
		}
	}
	finish(rep.Overall)
	for _, m := range rep.ByCategory {
		finish(m)
	}
	body, _ := json.MarshalIndent(rep, "", "  ")
	if err := os.WriteFile(filepath.Join(outDir, "report.json"), body, 0o644); err != nil {
		return err
	}
	f, err := os.Create(filepath.Join(outDir, "answers.jsonl"))
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetEscapeHTML(false)
	for _, r := range results {
		_ = enc.Encode(r)
	}
	cats := make([]string, 0, len(rep.ByCategory))
	for c := range rep.ByCategory {
		cats = append(cats, c)
	}
	sort.Strings(cats)
	fmt.Fprintf(os.Stderr, "\nquestions=%d  active_facts=%d superseded=%d  writes=%+v\n", rep.Questions, active, superseded, ws)
	for _, cond := range conditions {
		s := rep.Overall[cond]
		fmt.Fprintf(os.Stderr, "%-9s %2d/%2d = %.3f  avg_mem=%.0f chars\n", cond, s.Correct, s.Total, s.Accuracy, s.AvgChars)
	}
	for _, c := range cats {
		line := fmt.Sprintf("  %-10s", c)
		for _, cond := range conditions {
			s := rep.ByCategory[c][cond]
			line += fmt.Sprintf(" %s=%d/%d", cond, s.Correct, s.Total)
		}
		fmt.Fprintln(os.Stderr, line)
	}
	fmt.Fprintf(os.Stderr, "paired: %+v\nllm calls=%d prompt=%d out=%d elapsed=%s\n", rep.Paired, rep.LLMCalls, rep.PromptTokens, rep.OutputTokens, rep.Elapsed)
	return nil
}
