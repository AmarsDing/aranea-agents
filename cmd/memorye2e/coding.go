package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/data"
	"aranea-agents/pkg/loggateway"
)

type codingQuery struct {
	ID       string                  `json:"id"`
	Request  biz.CodingRecallRequest `json:"request"`
	Expect   []string                `json:"expect"`
	Forbid   []string                `json:"forbid"`
	Question string                  `json:"question"`
	Answer   string                  `json:"answer"`
}

type codingSet struct {
	Outcomes []biz.CodingTaskOutcome `json:"outcomes"`
	Queries  []codingQuery           `json:"queries"`
}

type codingQResult struct {
	ID          string            `json:"id"`
	Repo        string            `json:"repo"`
	Branch      string            `json:"branch"`
	Expect      []string          `json:"expect"`
	Got         []string          `json:"got"`
	GotScores   []float64         `json:"got_scores"`
	Leaked      []string          `json:"cross_repo"`
	Forbidden   []string          `json:"forbidden_hits"`
	AllExpected bool              `json:"all_expected"`
	CueRunes    int               `json:"cue_runes"`
	LatencyMs   int64             `json:"recall_ms"`
	Answers     map[string]string `json:"answers,omitempty"`
	Correct     map[string]bool   `json:"correct,omitempty"`
	Cue         string            `json:"cue,omitempty"`
}

const codingAnswerSystem = `你是这个代码仓库的编码助手。下面可能附有从编码记忆里取回的历史修复记录，也可能没有。
根据记录简短回答问题；没有相关记录又无法确定时，直接回答“不知道”，不要猜。`

func runCoding(path, dsn, llmBase, llmModel, embedBase, embedModel string, dim, parallel int, outDir string, keep bool) error {
	if path == "" || dsn == "" || outDir == "" {
		return fmt.Errorf("-dataset, -dsn and -out are required")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var set codingSet
	if err := json.Unmarshal(raw, &set); err != nil {
		return err
	}
	ctx := context.Background()
	lg := loggateway.NewNoop()
	_, d, cleanup, err := openStore(ctx, dsn, dim, keep, lg)
	if err != nil {
		return err
	}
	defer cleanup()

	llm := newLLMClient(llmBase, llmModel, os.Getenv("MEMORYE2E_LLM_KEY"), parallel)
	emb := &httpEmbedder{base: embedBase, model: embedModel, client: newHTTPClient()}
	vec := biz.NewMemoryUsecase(data.NewMemoryRepo(d), emb)
	// Same wiring as cmd/admin/app.go for the coding memory usecase.
	pipeline := biz.NewFactWritePipeline(biz.FactWritePipelineDeps{
		Searcher: data.NewMemoryConflictNeighborSearcher(d),
		Reader:   data.NewL3FactReaderForUser(d),
		Writer:   data.NewL3FactWriterAdapter(d, d.VectorStore()),
		Access:   data.NewL3FactAccessCounter(d),
		Embedder: vec,
		LG:       lg,
	})
	recaller := biz.NewMemoryL3RecallUsecase(data.NewSessionL3RecallStore(d, d.VectorStore()), data.NewL3ScoredRecallAdapter(d), vec, lg)
	uc := biz.NewCodingMemoryUsecase(pipeline, recaller, data.NewMemoryFactIndexSync(vec, d, lg), lg)
	uc.SetOutcomeStore(data.NewCodingMemoryOutcomeStore(d))

	written := 0
	for _, o := range set.Outcomes {
		res, err := uc.RecordTaskOutcome(ctx, o)
		if err != nil {
			return fmt.Errorf("record %s: %w", o.CodingTaskID, err)
		}
		written += res.Added + res.Updated + res.Merged
		if res.Added+res.Updated+res.Merged == 0 {
			fmt.Fprintf(os.Stderr, "outcome %s wrote nothing: %+v\n", o.CodingTaskID, res)
		}
	}

	results := make([]*codingQResult, len(set.Queries))
	var wg sync.WaitGroup
	var firstErr error
	var mu sync.Mutex
	for i, q := range set.Queries {
		start := time.Now()
		rec, err := uc.RecallTaskCue(ctx, biz.CodingTaskRecallInput{
			Request: q.Request, ScopeType: "workspace", ScopeID: "ws-e2e", UserID: "e2e-coder",
			Limit: 3, MaxRunes: 2000,
		})
		if err != nil {
			return fmt.Errorf("recall %s: %w", q.ID, err)
		}
		r := &codingQResult{ID: q.ID, Repo: q.Request.Repo, Branch: q.Request.Branch, Expect: q.Expect,
			CueRunes: len([]rune(rec.Cue)), LatencyMs: time.Since(start).Milliseconds(), Cue: rec.Cue}
		want := biz.NormalizeLogicalRepoID(q.Request.Repo)
		got := map[string]bool{}
		for _, h := range rec.Hits {
			env := biz.ParseFactMetadataEnvelope(h.MetadataJSON)
			id, repo := h.ID, ""
			if env.Code != nil {
				if env.Code.CodingTaskID != "" {
					id = env.Code.CodingTaskID
				}
				repo = env.Code.Repo
			}
			r.Got = append(r.Got, id)
			r.GotScores = append(r.GotScores, h.Score)
			got[id] = true
			if repo != "" && repo != want {
				r.Leaked = append(r.Leaked, id)
			}
			for _, f := range q.Forbid {
				if f == id {
					r.Forbidden = append(r.Forbidden, id)
				}
			}
		}
		r.AllExpected = true
		for _, e := range q.Expect {
			if !got[e] {
				r.AllExpected = false
			}
		}
		results[i] = r
		if q.Question == "" {
			continue
		}
		wg.Add(1)
		go func(q codingQuery, r *codingQResult, cue string) {
			defer wg.Done()
			r.Answers, r.Correct = map[string]string{}, map[string]bool{}
			for _, cond := range []string{"none", "cue"} {
				user := "任务：" + q.Request.Prompt + "\n\n问题：" + q.Question
				if cond == "cue" && cue != "" {
					user = cue + "\n\n" + user
				}
				ans, err := llm.chat(ctx, codingAnswerSystem, user, 200)
				if err == nil {
					var verdict string
					verdict, err = llm.chat(ctx, judgeSystem, fmt.Sprintf("问题：%s\n标准答案：%s\n待评回答：%s", q.Question, q.Answer, ans), 32)
					r.Correct[cond] = strings.Contains(strings.ReplaceAll(strings.ToLower(verdict), " ", ""), `"correct":true`)
				}
				if err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					mu.Unlock()
					return
				}
				r.Answers[cond] = ans
			}
		}(q, r, rec.Cue)
	}
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}

	// ---- metrics ----
	var hitAll, expectQ, emptyOK, emptyQ, leaks, forbidden, gotTotal, gotRelevant int
	var ansNone, ansCue, ansQ int
	for i, r := range results {
		q := set.Queries[i]
		exp := map[string]bool{}
		for _, e := range q.Expect {
			exp[e] = true
		}
		for _, g := range r.Got {
			gotTotal++
			if exp[g] {
				gotRelevant++
			}
		}
		if len(q.Expect) == 0 {
			emptyQ++
			if len(r.Got) == 0 {
				emptyOK++
			}
		} else {
			expectQ++
			if r.AllExpected {
				hitAll++
			}
		}
		leaks += len(r.Leaked)
		forbidden += len(r.Forbidden)
		if r.Correct != nil {
			ansQ++
			if r.Correct["none"] {
				ansNone++
			}
			if r.Correct["cue"] {
				ansCue++
			}
		}
	}
	precision := 0.0
	if gotTotal > 0 {
		precision = float64(gotRelevant) / float64(gotTotal)
	}
	summary := map[string]any{
		"dataset": path, "outcomes": len(set.Outcomes), "facts_written": written, "queries": len(set.Queries),
		"recall_all_expected":     fmt.Sprintf("%d/%d", hitAll, expectQ),
		"no_memory_queries_empty": fmt.Sprintf("%d/%d", emptyOK, emptyQ),
		"injected_precision":      precision, "injected_total": gotTotal,
		"cross_repo_hits": leaks, "forbidden_hits": forbidden,
		"answer_accuracy_no_memory": fmt.Sprintf("%d/%d", ansNone, ansQ),
		"answer_accuracy_with_cue":  fmt.Sprintf("%d/%d", ansCue, ansQ),
		"llm_calls":                 llm.calls.Load(),
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	body, _ := json.MarshalIndent(map[string]any{"summary": summary, "queries": results}, "", "  ")
	if err := os.WriteFile(filepath.Join(outDir, "coding_report.json"), body, 0o644); err != nil {
		return err
	}
	s, _ := json.MarshalIndent(summary, "", "  ")
	fmt.Fprintln(os.Stderr, string(s))
	for _, r := range results {
		fmt.Fprintf(os.Stderr, "%-4s expect=%v got=%v scores=%.2f leak=%v forbid=%v ok=%v ans=%v\n", r.ID, r.Expect, r.Got, r.GotScores, r.Leaked, r.Forbidden, r.AllExpected, r.Correct)
	}
	return nil
}
