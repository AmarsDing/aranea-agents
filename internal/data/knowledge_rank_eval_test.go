package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	bizknowledge "aranea-agents/internal/biz/knowledge"
	"aranea-agents/pkg/loggateway"

	_ "github.com/lib/pq"
)

// TestKnowledgeLexicalRankEval 中文词法排序评测（只读）：对指定库跑一组金标问题，统计命中率。
// 默认跳过；设置以下环境变量后运行：
//
//	KB_RANK_EVAL_DSN         只读连接串（如开发库）
//	KB_RANK_EVAL_COLLECTION  库 ID
//	KB_RANK_EVAL_GOLD        金标 JSON：[{"q":"问题","expect":["相对路径", ...]}]
//
// 指标按文档去重后的排名计算：命中@1、命中@5、MRR@10（期望文档任一出现即算命中）。
func TestKnowledgeLexicalRankEval(t *testing.T) {
	dsn, col, goldPath := os.Getenv("KB_RANK_EVAL_DSN"), os.Getenv("KB_RANK_EVAL_COLLECTION"), os.Getenv("KB_RANK_EVAL_GOLD")
	if dsn == "" || col == "" || goldPath == "" {
		t.Skip("set KB_RANK_EVAL_DSN / KB_RANK_EVAL_COLLECTION / KB_RANK_EVAL_GOLD to run")
	}
	raw, err := os.ReadFile(goldPath)
	if err != nil {
		t.Fatal(err)
	}
	var gold []struct {
		Q      string   `json:"q"`
		Expect []string `json:"expect"`
	}
	if err := json.Unmarshal(raw, &gold); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	d := &Data{rawDB: db, readDB: db, pg: db, pgRead: db, rwDB: NewReadWriteDB(db, db), lg: loggateway.NewNoop(), dialect: DialectPostgres}
	repo := &knowledgeRepo{data: d, lg: loggateway.NewNoop()}
	ctx := context.Background()

	relOf := map[string]string{}
	var hit1, hit5 int
	var mrr float64
	var latencies []time.Duration
	for _, g := range gold {
		started := time.Now()
		chunks, err := repo.SearchChunksBM25(ctx, biz.KnowledgeSearchQuery{CollectionID: col, Query: g.Q, TopK: 30})
		elapsed := time.Since(started)
		latencies = append(latencies, elapsed)
		if err != nil {
			t.Fatalf("%s: %v", g.Q, err)
		}
		var docs []string
		seen := map[string]bool{}
		for _, c := range chunks {
			if seen[c.DocID] {
				continue
			}
			seen[c.DocID] = true
			docs = append(docs, c.DocID)
		}
		rank := 0
		var top []string
		for i, id := range docs {
			rel, ok := relOf[id]
			if !ok {
				_ = db.QueryRowContext(ctx, `SELECT COALESCE(NULLIF(rel_path,''), source) FROM knowledge_documents WHERE id = $1`, id).Scan(&rel)
				relOf[id] = rel
			}
			if i < 3 {
				top = append(top, rel)
			}
			for _, e := range g.Expect {
				if rank == 0 && strings.EqualFold(rel, e) {
					rank = i + 1
				}
			}
		}
		if rank == 1 {
			hit1++
		}
		if rank >= 1 && rank <= 5 {
			hit5++
		}
		if rank >= 1 && rank <= 10 {
			mrr += 1 / float64(rank)
		}
		t.Logf("rank=%-3s %5dms %s | top3=%v", rankLabel(rank), elapsed.Milliseconds(), g.Q, top)
		if os.Getenv("KB_RANK_EVAL_BRANCHES") != "" {
			logLexicalBranchTimings(t, repo, col, g.Q)
		}
	}
	n := float64(len(gold))
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	t.Logf("SUMMARY n=%d hit@1=%.2f hit@5=%.2f MRR@10=%.3f latency p50=%v max=%v", len(gold), float64(hit1)/n, float64(hit5)/n, mrr/n,
		latencies[len(latencies)/2].Round(time.Millisecond), latencies[len(latencies)-1].Round(time.Millisecond))
}

// logLexicalBranchTimings 按生产方式并发跑全部变体 × 各路（KB_RANK_EVAL_BRANCHES=1 时，不设超时），
// 逐路打印耗时，找出拖满 1.5s 超时的那一路。
func logLexicalBranchTimings(t *testing.T, repo *knowledgeRepo, col, query string) {
	ctx := context.Background()
	type branch struct {
		label string
		run   func() ([]biz.KnowledgeChunk, error)
	}
	var branches []branch
	for _, v := range bizknowledge.LexicalSearchQueries(query) {
		one := biz.KnowledgeSearchQuery{CollectionID: col, Query: v, TopK: 30}
		toks := bizknowledge.SearchQueryTokens(v)
		branches = append(branches,
			branch{fmt.Sprintf("%q tokens", v), func() ([]biz.KnowledgeChunk, error) {
				return repo.searchChunksSearchTokens(ctx, one, toks, nil, "", nil)
			}},
			branch{fmt.Sprintf("%q tsvector", v), func() ([]biz.KnowledgeChunk, error) { return repo.searchChunksTsvector(ctx, one, "", nil) }},
			branch{fmt.Sprintf("%q trigram", v), func() ([]biz.KnowledgeChunk, error) { return repo.searchChunksTrigram(ctx, one, "", nil) }},
		)
	}
	took := make([]time.Duration, len(branches))
	rows := make([]int, len(branches))
	errs := make([]error, len(branches))
	var wg sync.WaitGroup
	for i := range branches {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			started := time.Now()
			got, err := branches[i].run()
			took[i], rows[i], errs[i] = time.Since(started), len(got), err
		}(i)
	}
	wg.Wait()
	for i, b := range branches {
		t.Logf("    %-40s %5dms rows=%d err=%v", b.label, took[i].Milliseconds(), rows[i], errs[i])
	}
}

func rankLabel(r int) string {
	if r == 0 {
		return "-"
	}
	return fmt.Sprint(r)
}
