// Command memoryruler measures evidence recall of the production verbatim
// evidence layer on a labelled long-conversation set: did the retrieval bring
// back the turns the dataset marks as evidence? It never answers a question
// and never calls a generative model, so a run takes minutes and is
// repeatable — the ruler every memory change is compared on.
//
// Input formats:
//
//	-format locomo  the public LoCoMo JSON (list of samples with conversation
//	                sessions, session_N_date_time and qa[].evidence dia_ids)
//	-format simple  JSONL, one conversation per line:
//	                {"id","sessions":[{"id","date","turns":[{"id","speaker","text"}]}],
//	                 "questions":[{"q","evidence":["turn id"],"category"}]}
//
// Data goes into a throwaway schema of the database at -dsn (default
// ARANEA_TEST_PG_DSN), dropped at the end unless -keep is set. Never point it
// at a production database.
//
//	go run ./cmd/memoryruler -dataset smoke.jsonl -format simple -report out.json
//	go run ./cmd/memoryruler -dataset locomo10.json -format locomo -embed-url http://192.168.1.79:8101 -embed-model BAAI/bge-m3 -dim 1024
package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/data"
	"aranea-agents/pkg/loggateway"

	"github.com/lib/pq"
)

type turn struct {
	ID      string
	Speaker string
	Text    string
}

type session struct {
	ID    string
	Date  time.Time
	Turns []turn
}

type question struct {
	Q        string
	Evidence []string
	Category string
}

type conversation struct {
	ID        string
	Sessions  []session
	Questions []question
}

type categoryStats struct {
	Questions int     `json:"questions"`
	Any10     float64 `json:"any_hit_at_10"`
	Any100    float64 `json:"any_hit_at_100"`
	All100    float64 `json:"all_hit_at_100"`
}

type report struct {
	Dataset        string                    `json:"dataset"`
	Conversations  int                       `json:"conversations"`
	Turns          int                       `json:"turns"`
	ChunksWritten  int                       `json:"chunks_written"`
	Questions      int                       `json:"questions"`
	VectorLane     bool                      `json:"vector_lane"`
	Any10          float64                   `json:"any_hit_at_10"`
	Any100         float64                   `json:"any_hit_at_100"`
	All10          float64                   `json:"all_hit_at_10"`
	All100         float64                   `json:"all_hit_at_100"`
	ByCategory     map[string]*categoryStats `json:"by_category"`
	RecallP50MS    int64                     `json:"recall_p50_ms"`
	RecallP95MS    int64                     `json:"recall_p95_ms"`
	Misses         []miss                    `json:"misses_at_10,omitempty"`
	ElapsedSeconds float64                   `json:"elapsed_seconds"`
}

type miss struct {
	Conversation string   `json:"conversation"`
	Question     string   `json:"question"`
	Evidence     []string `json:"evidence"`
	Got          []string `json:"got_turns"`
}

func main() {
	dataset := flag.String("dataset", "", "dataset path")
	format := flag.String("format", "simple", "locomo | simple")
	dsn := flag.String("dsn", os.Getenv("ARANEA_TEST_PG_DSN"), "Postgres DSN of a TEST database")
	embedURL := flag.String("embed-url", "", "OpenAI-compatible embeddings base URL (optional; empty = lexical lanes only)")
	embedModel := flag.String("embed-model", "BAAI/bge-m3", "embedding model name")
	dim := flag.Int("dim", 1024, "embedding dimension (used only with -embed-url)")
	reportPath := flag.String("report", "", "write the JSON report here (empty = stdout)")
	keep := flag.Bool("keep", false, "keep the throwaway schema for inspection")
	maxConv := flag.Int("max-conversations", 0, "limit conversations (0 = all)")
	flag.Parse()
	if err := run(*dataset, *format, *dsn, *embedURL, *embedModel, *dim, *reportPath, *keep, *maxConv); err != nil {
		fmt.Fprintln(os.Stderr, "memoryruler:", err)
		os.Exit(1)
	}
}

func run(path, format, dsn, embedURL, embedModel string, dim int, reportPath string, keep bool, maxConv int) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("-dataset is required")
	}
	if strings.TrimSpace(dsn) == "" {
		return fmt.Errorf("-dsn or ARANEA_TEST_PG_DSN is required (use a test database)")
	}
	convs, err := loadDataset(path, format)
	if err != nil {
		return err
	}
	if maxConv > 0 && len(convs) > maxConv {
		convs = convs[:maxConv]
	}
	start := time.Now()
	ctx := context.Background()

	schema := "memoryruler_" + strconv.FormatInt(time.Now().UnixNano(), 36)
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		return err
	}
	defer admin.Close()
	if _, err := admin.ExecContext(ctx, `CREATE SCHEMA `+pq.QuoteIdentifier(schema)); err != nil {
		return fmt.Errorf("create schema: %w", err)
	}
	if !keep {
		defer func() {
			_, _ = admin.ExecContext(context.Background(), `DROP SCHEMA `+pq.QuoteIdentifier(schema)+` CASCADE`)
		}()
	}
	scoped, err := sql.Open("postgres", withSearchPath(dsn, schema))
	if err != nil {
		return err
	}
	defer scoped.Close()
	scoped.SetMaxOpenConns(4)
	lg := loggateway.NewNoop()
	if _, err := scoped.ExecContext(ctx, `CREATE TABLE sessions (id TEXT PRIMARY KEY, deleted_at TEXT NOT NULL DEFAULT '')`); err != nil {
		return fmt.Errorf("create sessions stub: %w", err)
	}
	if err := data.ApplyMemoryEvidenceSchema(ctx, scoped, lg); err != nil {
		return err
	}
	vecDim := 0
	var embedder biz.EvidenceEmbedder
	if strings.TrimSpace(embedURL) != "" {
		vecDim = dim
		embedder = &httpEmbedder{base: strings.TrimRight(embedURL, "/"), model: embedModel, client: &http.Client{Timeout: 30 * time.Second}}
	}
	d, err := data.NewDataForMemoryTool(scoped, vecDim, lg)
	if err != nil {
		return err
	}
	uc := biz.NewEvidenceUsecase(data.NewMemoryEvidenceStore(d), embedder, lg)

	rep := report{Dataset: path, Conversations: len(convs), VectorLane: embedder != nil, ByCategory: map[string]*categoryStats{}}
	var latencies []int64
	var any10, any100, all10, all100 int
	for ci, c := range convs {
		user := "ruler-" + c.ID
		for si, s := range c.Sessions {
			msgs := make([]biz.EvidenceMessage, 0, len(s.Turns))
			for ti, t := range s.Turns {
				role := "user"
				if ti%2 == 1 {
					role = "assistant"
				}
				msgs = append(msgs, biz.EvidenceMessage{
					ID: t.ID, Role: role, Content: t.Speaker + ": " + t.Text,
					TurnOrder: (si+1)*100000 + ti, CreatedAt: s.Date.UTC().Format(time.RFC3339),
				})
			}
			rep.Turns += len(msgs)
			n, err := uc.IndexMessages(ctx, user, "ruler", user+"-"+s.ID, msgs)
			if err != nil {
				return fmt.Errorf("index %s/%s: %w", c.ID, s.ID, err)
			}
			rep.ChunksWritten += n
		}
		for _, q := range c.Questions {
			if len(q.Evidence) == 0 {
				continue
			}
			t0 := time.Now()
			hits, err := uc.Recall(ctx, biz.EvidenceQuery{UserID: user, AgentID: "ruler", Query: q.Q, Limit: 100})
			if err != nil {
				return fmt.Errorf("recall: %w", err)
			}
			latencies = append(latencies, time.Since(t0).Milliseconds())
			got := make([]string, 0, len(hits))
			for _, h := range hits {
				got = append(got, h.MessageID)
			}
			a10, l10 := hitAt(got, q.Evidence, 10)
			a100, l100 := hitAt(got, q.Evidence, 100)
			rep.Questions++
			cat := q.Category
			if cat == "" {
				cat = "all"
			}
			cs := rep.ByCategory[cat]
			if cs == nil {
				cs = &categoryStats{}
				rep.ByCategory[cat] = cs
			}
			cs.Questions++
			if a10 {
				any10++
				cs.Any10++
			} else if len(rep.Misses) < 40 {
				top := got
				if len(top) > 10 {
					top = top[:10]
				}
				rep.Misses = append(rep.Misses, miss{Conversation: c.ID, Question: q.Q, Evidence: q.Evidence, Got: top})
			}
			if a100 {
				any100++
				cs.Any100++
			}
			if l10 {
				all10++
			}
			if l100 {
				all100++
				cs.All100++
			}
		}
		fmt.Fprintf(os.Stderr, "conversation %d/%d done\n", ci+1, len(convs))
	}
	if rep.Questions > 0 {
		n := float64(rep.Questions)
		rep.Any10, rep.Any100 = float64(any10)/n, float64(any100)/n
		rep.All10, rep.All100 = float64(all10)/n, float64(all100)/n
	}
	for _, cs := range rep.ByCategory {
		if cs.Questions > 0 {
			n := float64(cs.Questions)
			cs.Any10, cs.Any100, cs.All100 = cs.Any10/n, cs.Any100/n, cs.All100/n
		}
	}
	rep.RecallP50MS, rep.RecallP95MS = pct(latencies, 0.5), pct(latencies, 0.95)
	rep.ElapsedSeconds = time.Since(start).Seconds()
	body, _ := json.MarshalIndent(rep, "", "  ")
	if reportPath != "" {
		if err := os.WriteFile(reportPath, body, 0o644); err != nil {
			return err
		}
	} else {
		fmt.Println(string(body))
	}
	fmt.Fprintf(os.Stderr, "memoryruler: questions=%d any@10=%.3f any@100=%.3f all@100=%.3f vector=%v p95=%dms\n",
		rep.Questions, rep.Any10, rep.Any100, rep.All100, rep.VectorLane, rep.RecallP95MS)
	return nil
}

// hitAt reports whether any / all evidence turns appear in the first k results.
func hitAt(got, evidence []string, k int) (anyHit, allHit bool) {
	if len(got) > k {
		got = got[:k]
	}
	set := make(map[string]bool, len(got))
	for _, g := range got {
		set[g] = true
	}
	allHit = true
	for _, e := range evidence {
		if set[e] {
			anyHit = true
		} else {
			allHit = false
		}
	}
	return anyHit, allHit && len(evidence) > 0
}

func pct(v []int64, p float64) int64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]int64(nil), v...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	i := int(p*float64(len(s))+0.5) - 1
	if i < 0 {
		i = 0
	}
	if i >= len(s) {
		i = len(s) - 1
	}
	return s[i]
}

func withSearchPath(dsn, schema string) string {
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	return dsn + sep + "search_path=" + schema + ",public"
}

type httpEmbedder struct {
	base, model string
	client      *http.Client
}

func (e *httpEmbedder) Embed(ctx context.Context, text string) ([]float32, error) {
	body, _ := json.Marshal(map[string]any{"model": e.model, "input": text})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.base+"/v1/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out struct {
		Data []struct {
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if len(out.Data) == 0 {
		return nil, fmt.Errorf("embeddings: empty response (HTTP %d)", resp.StatusCode)
	}
	return out.Data[0].Embedding, nil
}
