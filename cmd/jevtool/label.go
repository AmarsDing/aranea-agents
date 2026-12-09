package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"aranea-agents/internal/agent/intent"
	"aranea-agents/internal/decide"
)

// runLabel asks a teacher LLM (OpenAI-compatible chat endpoint, for example
// the local Spark Qwen) every question of every row several times and writes
// soft labels: teacher_probs is the vote share per option, gold is the
// majority option when at least -min-agree of the votes agree. Rows keep their
// incumbent verdicts so disagreements can be listed for human review.
func runLabel(args []string) error {
	fs := flag.NewFlagSet("label", flag.ExitOnError)
	inPath := fs.String("in", "", "Rows JSONL ({id, state, questions[, incumbent, tag]})")
	outPath := fs.String("out", "", "Labelled rows JSONL")
	baseURL := fs.String("base-url", "", "Teacher OpenAI-compatible base URL, e.g. http://192.168.1.79:8102/v1")
	model := fs.String("model", "qwen3.5-35b-a3b", "Teacher model name")
	keyEnv := fs.String("key-env", "JEV_TEACHER_KEY", "Environment variable holding the teacher API key (never a flag)")
	votes := fs.Int("samples", 3, "Votes per row")
	temp := fs.Float64("temperature", 0.7, "Teacher sampling temperature")
	minAgree := fs.Float64("min-agree", 0.66, "Vote share needed to accept a gold label")
	workers := fs.Int("concurrency", 2, "Parallel teacher calls (the teacher may be serving live chat; raise off-hours)")
	timeout := fs.Duration("timeout", 90*time.Second, "Per-call budget")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *inPath == "" || *outPath == "" || *baseURL == "" {
		return fmt.Errorf("-in, -out and -base-url are required")
	}
	rows, err := readEvalRows(*inPath)
	if err != nil {
		return err
	}
	t := &teacher{
		base: strings.TrimRight(*baseURL, "/"), model: *model, key: os.Getenv(*keyEnv),
		temp: *temp, client: &http.Client{Timeout: *timeout},
	}
	out := make([]evalRow, len(rows))
	var mu sync.Mutex
	var failures, accepted, rejected int
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < max(1, *workers); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				r, err := labelRow(t, rows[i], *votes, *minAgree)
				mu.Lock()
				if err != nil {
					failures++
					fmt.Fprintf(os.Stderr, "row %s: %v\n", rows[i].ID, err)
				}
				for _, id := range rows[i].questionIDs() {
					if _, ok := r.Gold[id]; ok {
						accepted++
					} else {
						rejected++
					}
				}
				out[i] = r
				mu.Unlock()
			}
		}()
	}
	for i := range rows {
		jobs <- i
		if (i+1)%25 == 0 {
			fmt.Fprintf(os.Stderr, "labelled %d/%d\n", i+1, len(rows))
		}
	}
	close(jobs)
	wg.Wait()
	if err := writeJSONL(*outPath, out); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "label: rows=%d accepted=%d below_agreement=%d failed_rows=%d\n", len(rows), accepted, rejected, failures)
	return nil
}

type teacher struct {
	base, model, key string
	temp             float64
	client           *http.Client
}

// labelRow collects the votes for one row. A vote that fails to parse counts
// as an abstention for every question.
func labelRow(t *teacher, r evalRow, votes int, minAgree float64) (evalRow, error) {
	fillIncumbents(&r)
	ids := r.questionIDs()
	// Alternate the option order between votes so a teacher's preference for
	// the first-listed option cannot masquerade as agreement.
	orders := [2][]decide.Question{}
	for i, rev := range []bool{false, true} {
		built, err := buildQuestions(ids, nil, rev)
		if err != nil {
			return r, err
		}
		orders[i] = built
	}
	qs := orders[0]
	counts := map[string]map[string]int{}
	var lastErr error
	for v := 0; v < votes; v++ {
		ans, err := t.ask(teacherPrompt(r.State, orders[v%2]))
		if err != nil {
			lastErr = err
			continue
		}
		for _, q := range qs {
			k := strings.TrimSpace(ans[q.ID])
			if _, ok := q.Criteria[k]; !ok {
				continue
			}
			if counts[q.ID] == nil {
				counts[q.ID] = map[string]int{}
			}
			counts[q.ID][k]++
		}
	}
	r.Gold = map[string]string{}
	r.TeacherProbs = map[string]map[string]float64{}
	for _, q := range qs {
		c := counts[q.ID]
		if len(c) == 0 {
			continue
		}
		probs := map[string]float64{}
		best, bestN := "", 0
		for k := range q.Criteria {
			probs[k] = float64(c[k]) / float64(votes)
			if c[k] > bestN || (c[k] == bestN && k < best) {
				best, bestN = k, c[k]
			}
		}
		r.TeacherProbs[q.ID] = probs
		if float64(bestN)/float64(votes) >= minAgree {
			r.Gold[q.ID] = best
		}
	}
	if len(r.Gold) == 0 && lastErr != nil {
		return r, lastErr
	}
	return r, nil
}

// teacherPrompt renders the state and the questions with their option keys
// and asks for one JSON object mapping question id to option key.
func teacherPrompt(state map[string]any, qs []decide.Question) string {
	var b strings.Builder
	b.WriteString("You label decisions for an AI assistant's long-term memory system. Read the state, then answer every question by choosing exactly one option key.\n\nSTATE\n")
	keys := make([]string, 0, len(state))
	for k := range state {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, "%s: %v\n", k, state[k])
	}
	b.WriteString("\nQUESTIONS\n")
	for _, q := range qs {
		fmt.Fprintf(&b, "[%s] %s\n", q.ID, q.Instructions)
		for _, k := range q.OptionOrder {
			fmt.Fprintf(&b, "  - %s: %s\n", k, q.Criteria[k])
		}
	}
	b.WriteString("\nReply with only a JSON object mapping each question id in brackets to the chosen option key, e.g. {\"" + qs[0].ID + "\": \"" + qs[0].OptionOrder[0] + "\"}.")
	return b.String()
}

func (t *teacher) ask(prompt string) (map[string]string, error) {
	body, _ := json.Marshal(map[string]any{
		"model":       t.model,
		"messages":    []map[string]string{{"role": "user", "content": prompt}},
		"temperature": t.temp,
		"max_tokens":  600,
		// vLLM Qwen: answer directly, no reasoning section.
		"chat_template_kwargs": map[string]any{"enable_thinking": false},
	})
	budget := t.client.Timeout
	if budget <= 0 {
		budget = 90 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.base+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if t.key != "" {
		req.Header.Set("Authorization", "Bearer "+t.key)
	}
	resp, err := t.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("teacher status %d", resp.StatusCode)
	}
	var cr struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &cr); err != nil || len(cr.Choices) == 0 {
		return nil, fmt.Errorf("teacher response unreadable")
	}
	if out, ok := lastJSONObject(cr.Choices[0].Message.Content); ok {
		return out, nil
	}
	return nil, fmt.Errorf("teacher reply has no JSON object")
}

// lastJSONObject returns the last balanced {...} span that decodes into a
// string map. Replies sometimes echo an example object before the answer.
func lastJSONObject(text string) (map[string]string, bool) {
	var found map[string]string
	ok := false
	for start := 0; start < len(text); start++ {
		if text[start] != '{' {
			continue
		}
		depth := 0
	scan:
		for end := start; end < len(text); end++ {
			switch text[end] {
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					var m map[string]string
					if json.Unmarshal([]byte(text[start:end+1]), &m) == nil {
						found, ok = m, true
						start = end
					}
					break scan
				}
			}
		}
	}
	return found, ok
}

// fillIncumbents adds the production verdicts the row lacks, for questions
// whose incumbent can be recomputed from the state alone: the lexical
// retrieval-mode analysis and the recall rule (intent.SkipForDirectReply).
func fillIncumbents(r *evalRow) {
	msg, _ := r.State["user_message"].(string)
	if strings.TrimSpace(msg) == "" {
		return
	}
	if r.Incumbent == nil {
		r.Incumbent = map[string]string{}
	}
	lex := decide.LexicalRouteIncumbents(msg, time.Now().UTC())
	for _, id := range r.questionIDs() {
		if _, have := r.Incumbent[id]; have {
			continue
		}
		if v, ok := lex[id]; ok {
			r.Incumbent[id] = v.Key
			continue
		}
		if id == decide.RecallNeedQuestionID {
			if intent.SkipForDirectReply(msg) {
				r.Incumbent[id] = decide.RecallKeyNoRecall
			} else {
				r.Incumbent[id] = decide.RecallKeyRecall
			}
		}
	}
}
