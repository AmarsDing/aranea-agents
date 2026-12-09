// Command knowledgeruler measures knowledge-base retrieval on a real
// collection with a labelled question set: for each question, did the
// production retrieval stack (AdaptiveRouter → HybridRetriever → Retriever,
// graph expansion, graph cards, optional reranker) bring back a document the
// set marks as the answer, at which rank, and how fast. It never writes: the
// session is opened with default_transaction_read_only=on, and access-log /
// co-activation hooks are not wired. No generative model is called.
//
// Question set (JSON array):
//
//	[{"id":"k1","kind":"keyword","q":"…","expect":["rel/path/a.md","rel/path/b.md"]}]
//
// A hit is any returned chunk whose document rel_path is in expect; ranks are
// counted over distinct documents in result order.
//
//	go run -tags pgvector ./cmd/knowledgeruler -dsn "$DSN" -collection <id> \
//	    -queries q.json -modes auto,sparse,dense -rerank infinity -report out.json
//
// -iterative sets KRATOS_KNOWLEDGE_HNSW_ITERATIVE_SCAN for this process (off,
// relaxed_order, strict_order); -path-prefix restricts every query to one
// directory, which is how the over-filtering of HNSW candidates shows up.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"aranea-agents/internal/biz"
	bizknowledge "aranea-agents/internal/biz/knowledge"
	"aranea-agents/internal/data"
	"aranea-agents/internal/data/vector"
	"aranea-agents/internal/knowledge"
	"aranea-agents/pkg/loggateway"

	_ "github.com/lib/pq"
)

type question struct {
	ID     string   `json:"id"`
	Kind   string   `json:"kind"`
	Q      string   `json:"q"`
	Expect []string `json:"expect"`
}

type queryResult struct {
	ID        string   `json:"id"`
	Kind      string   `json:"kind"`
	Rank      int      `json:"rank"` // 1-based rank of the first expected doc; 0 = miss
	Results   int      `json:"results"`
	LatencyMS float64  `json:"latency_ms"`
	TopDocs   []string `json:"top_docs"`
	Error     string   `json:"error,omitempty"`
	// Agentic 多轮模式的步数与 token（-agentic）。
	Agentic *agenticTrace `json:"agentic,omitempty"`
}

type summary struct {
	Questions  int     `json:"questions"`
	Hit1       float64 `json:"hit_at_1"`
	Hit5       float64 `json:"hit_at_5"`
	Hit10      float64 `json:"hit_at_10"`
	MRR10      float64 `json:"mrr_at_10"`
	AvgResults float64 `json:"avg_results"`
	P50MS      float64 `json:"p50_ms"`
	P95MS      float64 `json:"p95_ms"`
	Errors     int     `json:"errors"`
}

type modeReport struct {
	Mode    string             `json:"mode"`
	All     summary            `json:"all"`
	ByKind  map[string]summary `json:"by_kind"`
	Queries []queryResult      `json:"queries"`
}

type report struct {
	When       string `json:"when"`
	Collection string `json:"collection"`
	Semantic   bool   `json:"semantic_layer"`
	// AssumedSemantic 集合在库里仍是词法库，本次按 -assume-semantic 当作已绑定测量。
	AssumedSemantic bool         `json:"assumed_semantic,omitempty"`
	Vectors         int          `json:"chunk_vectors"`
	Rerank          string       `json:"rerank"`
	Iterative       string       `json:"iterative_scan"`
	PathPrefix      string       `json:"path_prefix,omitempty"`
	TopK            int          `json:"top_k"`
	Modes           []modeReport `json:"modes"`
}

func main() {
	dsn := flag.String("dsn", os.Getenv("ARANEA_KNOWLEDGE_RULER_DSN"), "PostgreSQL DSN (opened read-only)")
	collection := flag.String("collection", "", "collection id")
	queriesPath := flag.String("queries", "", "question set JSON")
	modes := flag.String("modes", "auto", "comma list of auto|sparse|dense|rrf")
	topK := flag.Int("topk", 10, "chunks requested per query")
	embedURL := flag.String("embed-url", "http://192.168.1.79:8101", "OpenAI-compatible embedding base URL")
	embedModel := flag.String("embed-model", "BAAI/bge-m3", "embedding model")
	embedKey := flag.String("embed-key", "offline-spark", "embedding API key")
	dim := flag.Int("dim", 1024, "embedding dimension")
	rerank := flag.String("rerank", "off", "off | infinity")
	rerankURL := flag.String("rerank-url", "http://192.168.1.79:8101/rerank", "Infinity-compatible /rerank endpoint")
	rerankModel := flag.String("rerank-model", "BAAI/bge-reranker-v2-m3", "rerank model")
	iterative := flag.String("iterative", "", "override hnsw.iterative_scan: off | relaxed_order | strict_order")
	assumeSemantic := flag.Bool("assume-semantic", false,
		"treat the collection as bound to -embed-model/-dim even if the DB row is still lexical (what-if run on pre-filled vectors)")
	pathPrefix := flag.String("path-prefix", "", "restrict every query to this vault directory")
	reportPath := flag.String("report", "", "write the JSON report here")
	flag.StringVar(&opts.layer, "layer", "router",
		"router (production: AdaptiveRouter + graph expansion) | hybrid (HybridRetriever only) | retriever (dense leg + rerank only); for locating where quality is lost")
	flag.BoolVar(&opts.noExpander, "no-expander", false, "do not wire graph expansion into the router")
	flag.StringVar(&opts.debugQID, "debug", "", "print every hit with its score breakdown for this question id")
	agenticOn := flag.Bool("agentic", false,
		"multi-round mode: an LLM drives search/open/answer over the router and its cited docs are scored (key from KNOWLEDGE_RULER_LLM_KEY)")
	llmURL := flag.String("llm-url", "http://192.168.1.79:8102/v1", "OpenAI-compatible chat endpoint for -agentic")
	llmModel := flag.String("llm-model", "qwen3.5-35b-a3b", "chat model for -agentic")
	agenticSteps := flag.Int("agentic-steps", 4, "max LLM steps per question for -agentic")
	flag.Parse()
	if *agenticOn {
		cfg := agenticConfigFromFlags(*llmURL, *llmModel, *agenticSteps)
		opts.agentic = &cfg
	}
	switch opts.layer {
	case "router", "hybrid", "retriever":
	default:
		fmt.Fprintln(os.Stderr, "knowledgeruler: -layer must be router, hybrid or retriever")
		os.Exit(2)
	}

	if *dsn == "" || *collection == "" || *queriesPath == "" {
		fmt.Fprintln(os.Stderr, "knowledgeruler: -dsn, -collection and -queries are required")
		os.Exit(2)
	}
	if *iterative != "" {
		_ = os.Setenv(vector.EnvHNSWIterativeScan, *iterative)
	}
	if *rerank == "infinity" {
		_ = os.Setenv("KRATOS_KNOWLEDGE_RERANKER", "infinity")
		_ = os.Setenv("INFINITY_RERANK_ENDPOINT", *rerankURL)
		_ = os.Setenv("INFINITY_RERANK_MODEL", *rerankModel)
	} else {
		_ = os.Setenv("KRATOS_KNOWLEDGE_RERANKER", "off")
	}
	assumed := ""
	if *assumeSemantic {
		assumed = *embedModel
	}
	if err := run(context.Background(), *dsn, *collection, *queriesPath, *modes, *topK,
		*embedURL, *embedModel, *embedKey, *dim, *rerank, *pathPrefix, *reportPath, assumed); err != nil {
		fmt.Fprintln(os.Stderr, "knowledgeruler:", err)
		os.Exit(1)
	}
}

// opts 诊断开关（定位质量在哪一层丢的）。
var opts struct {
	layer      string
	noExpander bool
	debugQID   string
	agentic    *agenticConfig
}

func readOnlyDSN(dsn string) string {
	opt := "options='-c default_transaction_read_only=on'"
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		sep := "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
		return dsn + sep + "options=-c%20default_transaction_read_only%3Don"
	}
	return dsn + " " + opt
}

// assumedSemanticRepo 让检索链把一个仍是词法库的集合当作已绑定语义层（只改
// GetCollection 的返回，其余直通）。用于绑定前对预先补好的向量做效果测量。
type assumedSemanticRepo struct {
	biz.KnowledgeRepo
	sparse knowledge.SparseSearcher
	model  string
	dim    int
}

func (r assumedSemanticRepo) GetCollection(ctx context.Context, id string) (biz.KnowledgeCollection, error) {
	c, err := r.KnowledgeRepo.GetCollection(ctx, id)
	if err == nil && strings.TrimSpace(c.EmbeddingModel) == "" {
		c.EmbeddingModel, c.Dim = r.model, r.dim
	}
	return c, err
}

func (r assumedSemanticRepo) SearchChunksBM25(ctx context.Context, q biz.KnowledgeSearchQuery) ([]biz.KnowledgeChunk, error) {
	return r.sparse.SearchChunksBM25(ctx, q)
}

func run(ctx context.Context, dsn, collectionID, queriesPath, modeList string, topK int,
	embedURL, embedModel, embedKey string, dim int, rerankName, pathPrefix, reportPath, assumedModel string) error {
	raw, err := os.ReadFile(queriesPath)
	if err != nil {
		return err
	}
	var questions []question
	if err := json.Unmarshal(raw, &questions); err != nil {
		return fmt.Errorf("parse %s: %w", queriesPath, err)
	}

	db, err := sql.Open("postgres", readOnlyDSN(dsn))
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		return err
	}
	lg := loggateway.NewNoop()
	d, err := data.NewDataForMemoryTool(db, 0, lg)
	if err != nil {
		return err
	}
	repo := data.NewKnowledgeRepo(d, lg)

	docPath := map[string]string{}
	rows, err := db.QueryContext(ctx, `SELECT id, rel_path FROM knowledge_documents WHERE collection_id = $1`, collectionID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, p string
		if err := rows.Scan(&id, &p); err != nil {
			rows.Close()
			return err
		}
		docPath[id] = p
	}
	rows.Close()
	rep := report{When: time.Now().Format(time.RFC3339), Collection: collectionID, Rerank: rerankName,
		Iterative: vector.HNSWIterativeScanMode(), PathPrefix: pathPrefix, TopK: topK}
	var model string
	if err := db.QueryRowContext(ctx, `SELECT embedding_model FROM knowledge_collections WHERE id = $1`, collectionID).Scan(&model); err != nil {
		return err
	}
	rep.Semantic = strings.TrimSpace(model) != ""
	_ = db.QueryRowContext(ctx, `SELECT count(*) FROM chunk_embeddings WHERE collection_id = $1`, collectionID).Scan(&rep.Vectors)

	embedder := knowledge.NewMultiProviderEmbedder("openai", embedURL, embedKey, embedModel, dim, lg)
	rr, err := knowledge.NewRerankerFromEnv()
	if err != nil {
		return err
	}
	sparse, _ := repo.(knowledge.SparseSearcher)
	retrieverRepo := repo
	if assumedModel != "" && !rep.Semantic {
		if sparse == nil {
			return fmt.Errorf("repo has no BM25 searcher")
		}
		retrieverRepo = assumedSemanticRepo{KnowledgeRepo: repo, sparse: sparse, model: assumedModel, dim: dim}
		rep.Semantic, rep.AssumedSemantic = true, true
	}
	retriever := knowledge.NewRetriever(embedder, retrieverRepo, rr, lg)
	hybrid := knowledge.NewHybridRetriever(retriever, sparse, lg)
	if dense, ok1 := repo.(bizknowledge.GraphCardVectorSearcher); ok1 {
		lexical, ok2 := repo.(bizknowledge.GraphCardLexicalSearcher)
		hosts, ok3 := repo.(bizknowledge.GraphCardHostDocLister)
		if ok2 && ok3 {
			hybrid.SetGraphCardSearcher(knowledge.NewGraphCardSearcher(dense, lexical, hosts, lg))
		}
	}
	router := knowledge.NewAdaptiveRouter(hybrid, nil, lg)
	links, _ := repo.(knowledge.NeighborLinkReader)
	chunks, _ := repo.(knowledge.NeighborChunkLister)
	if links != nil && chunks != nil && !opts.noExpander {
		expander := knowledge.NewGraphExpander(links, chunks, lg)
		if active, ok := repo.(bizknowledge.ActiveLinkReader); ok {
			expander.SetActiveLinks(active)
		}
		router.SetGraphExpander(expander)
	}
	if parents, ok := repo.(knowledge.ParentContextResolver); ok {
		router.SetParentContextResolver(parents)
	}

	// Warm the embedder / reranker connections so the first query's latency is comparable.
	_, _ = router.Search(ctx, biz.KnowledgeSearchQuery{CollectionID: collectionID, Query: "warm up", TopK: 3}, nil, knowledge.HybridAuto)

	for _, m := range strings.Split(modeList, ",") {
		mode := knowledge.ParseHybridSearchMode(strings.TrimSpace(m))
		name := string(mode)
		if opts.layer != "router" {
			name = opts.layer + "/" + name
		}
		if opts.noExpander {
			name += "/no-expander"
		}
		if opts.agentic != nil {
			name = "agentic/" + name
		}
		mr := modeReport{Mode: name, ByKind: map[string]summary{}}
		for _, qu := range questions {
			q := biz.KnowledgeSearchQuery{CollectionID: collectionID, Query: qu.Q, TopK: topK, PathPrefix: pathPrefix}
			start := time.Now()
			if opts.agentic != nil {
				cited, tr, err := runAgentic(ctx, *opts.agentic, router, db, docPath, collectionID, qu.Q, topK)
				res := queryResult{ID: qu.ID, Kind: qu.Kind, LatencyMS: float64(time.Since(start).Microseconds()) / 1000,
					Results: len(cited), TopDocs: cited, Rank: rankOf(cited, qu.Expect), Agentic: &tr}
				if err != nil {
					res.Error = err.Error()
				}
				mr.Queries = append(mr.Queries, res)
				continue
			}
			var hits []biz.KnowledgeChunk
			var err error
			switch opts.layer {
			case "retriever":
				hits, err = retriever.Search(ctx, q)
			case "hybrid":
				hits, err = hybrid.Search(ctx, q, mode)
			default:
				hits, err = router.Search(ctx, q, nil, mode)
			}
			if opts.debugQID == qu.ID {
				for i, h := range hits {
					fmt.Printf("  [%s %s #%d] %s score=%.4f dense=%.4f sparse=%.4f rrf=%.4f rerank=%.4f\n",
						name, qu.ID, i+1, docPath[h.DocID], h.Score, h.DenseScore, h.SparseScore, h.RRFScore, h.RerankScore)
				}
			}
			res := queryResult{ID: qu.ID, Kind: qu.Kind, LatencyMS: float64(time.Since(start).Microseconds()) / 1000, Results: len(hits)}
			if err != nil {
				res.Error = err.Error()
			}
			res.TopDocs, res.Rank = rankDocs(hits, docPath, qu.Expect)
			mr.Queries = append(mr.Queries, res)
		}
		mr.All = summarize(mr.Queries)
		kinds := map[string][]queryResult{}
		for _, r := range mr.Queries {
			kinds[r.Kind] = append(kinds[r.Kind], r)
		}
		for k, rs := range kinds {
			mr.ByKind[k] = summarize(rs)
		}
		rep.Modes = append(rep.Modes, mr)
		printMode(rep, mr)
	}
	if reportPath != "" {
		out, _ := json.MarshalIndent(rep, "", "  ")
		return os.WriteFile(reportPath, out, 0o644)
	}
	return nil
}

func rankDocs(hits []biz.KnowledgeChunk, docPath map[string]string, expect []string) ([]string, int) {
	want := map[string]bool{}
	for _, e := range expect {
		want[e] = true
	}
	seen := map[string]bool{}
	var docs []string
	rank := 0
	for _, h := range hits {
		p := docPath[h.DocID]
		if p == "" {
			p = h.DocID
		}
		if seen[p] {
			continue
		}
		seen[p] = true
		docs = append(docs, p)
		if rank == 0 && want[p] {
			rank = len(docs)
		}
	}
	if len(docs) > 5 {
		docs = docs[:5]
	}
	return docs, rank
}

func summarize(rs []queryResult) summary {
	s := summary{Questions: len(rs)}
	if len(rs) == 0 {
		return s
	}
	lat := make([]float64, 0, len(rs))
	for _, r := range rs {
		if r.Error != "" {
			s.Errors++
		}
		if r.Rank == 1 {
			s.Hit1++
		}
		if r.Rank >= 1 && r.Rank <= 5 {
			s.Hit5++
		}
		if r.Rank >= 1 && r.Rank <= 10 {
			s.Hit10++
			s.MRR10 += 1 / float64(r.Rank)
		}
		s.AvgResults += float64(r.Results)
		lat = append(lat, r.LatencyMS)
	}
	n := float64(len(rs))
	s.Hit1, s.Hit5, s.Hit10, s.MRR10, s.AvgResults = s.Hit1/n, s.Hit5/n, s.Hit10/n, s.MRR10/n, s.AvgResults/n
	sort.Float64s(lat)
	s.P50MS = lat[len(lat)/2]
	s.P95MS = lat[min(len(lat)-1, int(float64(len(lat))*0.95))]
	return s
}

func printMode(rep report, mr modeReport) {
	fmt.Printf("== mode=%s rerank=%s iterative=%s semantic=%v assumed=%v vectors=%d prefix=%q\n",
		mr.Mode, rep.Rerank, rep.Iterative, rep.Semantic, rep.AssumedSemantic, rep.Vectors, rep.PathPrefix)
	line := func(name string, s summary) {
		fmt.Printf("  %-10s n=%2d hit@1=%.2f hit@5=%.2f hit@10=%.2f mrr@10=%.3f avg_results=%.1f p50=%.0fms p95=%.0fms errors=%d\n",
			name, s.Questions, s.Hit1, s.Hit5, s.Hit10, s.MRR10, s.AvgResults, s.P50MS, s.P95MS, s.Errors)
	}
	if steps, n, tok, fb := 0, 0, 0, 0; len(mr.Queries) > 0 && mr.Queries[0].Agentic != nil {
		for _, q := range mr.Queries {
			if q.Agentic != nil {
				n++
				steps += q.Agentic.Steps
				tok += q.Agentic.PromptTokens + q.Agentic.CompletionTokens
				if q.Agentic.Fallback {
					fb++
				}
			}
		}
		fmt.Printf("  agentic    avg_steps=%.1f avg_tokens=%.0f fallback=%d/%d\n", float64(steps)/float64(n), float64(tok)/float64(n), fb, n)
	}
	line("all", mr.All)
	kinds := make([]string, 0, len(mr.ByKind))
	for k := range mr.ByKind {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	for _, k := range kinds {
		line(k, mr.ByKind[k])
	}
}
