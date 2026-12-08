// Command memorye2e runs an end-to-end memory test with LOCAL models only:
// conversations are written through the production write path (V3 extraction
// prompt -> FactWritePipeline with LLM adjudication and the slot ledger ->
// fact index sync; plus the verbatim evidence layer), then each question is
// answered by the local model under four memory conditions and graded by the
// local model against a gold answer:
//
//	none      no memory
//	facts     L3 facts only (user + agent scope, hybrid recall)
//	evidence  verbatim evidence only
//	both      facts then evidence (production order)
//
// Everything lives in a throwaway schema of a TEST database, dropped at the
// end unless -keep is set. The LLM key is read from MEMORYE2E_LLM_KEY so it
// never appears on a command line.
package main

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/compress"
	"aranea-agents/internal/data"
	"aranea-agents/internal/data/ent"
	"aranea-agents/pkg/loggateway"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/lib/pq"
)

type turnIn struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

type sessionIn struct {
	ID    string   `json:"id"`
	Date  string   `json:"date"`
	Turns []turnIn `json:"turns"`
}

type questionIn struct {
	Q        string `json:"q"`
	Answer   string `json:"answer"`
	Category string `json:"category"`
}

type convIn struct {
	ID        string       `json:"id"`
	AsOf      string       `json:"asof"`
	Sessions  []sessionIn  `json:"sessions"`
	Questions []questionIn `json:"questions"`
}

var conditions = []string{"none", "facts", "evidence", "both"}

type qResult struct {
	Conversation string            `json:"conversation"`
	Question     string            `json:"question"`
	Gold         string            `json:"gold"`
	Category     string            `json:"category"`
	Answers      map[string]string `json:"answers"`
	Correct      map[string]bool   `json:"correct"`
	MemoryChars  map[string]int    `json:"memory_chars"`
	Facts        []string          `json:"facts_shown,omitempty"`
	Evidence     string            `json:"evidence_shown,omitempty"`
}

type writeStats struct {
	Added, Updated, Deleted, Merged, Pended, Dropped, WriteErrs, Candidates, DanglingDropped int
	ExtractFailures                                                                          int
}

func main() {
	dataset := flag.String("dataset", "", "e2e JSONL dataset")
	dsn := flag.String("dsn", os.Getenv("ARANEA_TEST_PG_DSN"), "Postgres DSN of a TEST database")
	llmBase := flag.String("llm-base", "http://192.168.1.79:8102/v1", "local OpenAI-compatible base URL")
	llmModel := flag.String("llm-model", "qwen3.5-35b-a3b", "local model id")
	embedBase := flag.String("embed-base", "http://192.168.1.79:8101", "embeddings base URL")
	embedModel := flag.String("embed-model", "BAAI/bge-m3", "embedding model")
	dim := flag.Int("dim", 1024, "embedding dimension")
	parallel := flag.Int("parallel", 6, "concurrent LLM calls")
	approve := flag.String("approve", "all", "R3 approval simulation: all (user approves every withheld write) | none (nothing approved)")
	out := flag.String("out", "", "output directory for report.json and answers.jsonl")
	keep := flag.Bool("keep", false, "keep the throwaway schema")
	mode := flag.String("mode", "chat", "chat (conversation memory) | coding (coding memory)")
	flag.Parse()
	if *mode == "coding" {
		if err := runCoding(*dataset, *dsn, *llmBase, *llmModel, *embedBase, *embedModel, *dim, *parallel, *out, *keep); err != nil {
			fmt.Fprintln(os.Stderr, "memorye2e coding:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(*dataset, *dsn, *llmBase, *llmModel, *embedBase, *embedModel, *dim, *parallel, *approve, *out, *keep); err != nil {
		fmt.Fprintln(os.Stderr, "memorye2e:", err)
		os.Exit(1)
	}
}

func run(path, dsn, llmBase, llmModel, embedBase, embedModel string, dim, parallel int, approve, outDir string, keep bool) error {
	if path == "" || dsn == "" || outDir == "" {
		return fmt.Errorf("-dataset, -dsn (or ARANEA_TEST_PG_DSN) and -out are required")
	}
	convs, err := loadConvs(path)
	if err != nil {
		return err
	}
	ctx := context.Background()
	start := time.Now()
	lg := loggateway.NewNoop()

	db, d, cleanup, err := openStore(ctx, dsn, dim, keep, lg)
	if err != nil {
		return err
	}
	defer cleanup()

	llm := newLLMClient(llmBase, llmModel, os.Getenv("MEMORYE2E_LLM_KEY"), parallel)
	emb := &httpEmbedder{base: embedBase, model: embedModel, client: newHTTPClient()}
	vec := biz.NewMemoryUsecase(data.NewMemoryRepo(d), emb)
	indexSync := data.NewMemoryFactIndexSync(vec, d, lg)
	deps := biz.FactWritePipelineDeps{
		Searcher:    data.NewMemoryConflictNeighborSearcher(d),
		Reader:      data.NewL3FactReaderForUser(d),
		Writer:      data.NewL3FactWriterAdapter(d, d.VectorStore()),
		Access:      data.NewL3FactAccessCounter(d),
		Adjudicator: &localAdjudicator{llm: llm},
		SlotLookup:  data.NewFactSlotLookup(d),
		Embedder:    vec,
		LG:          lg,
	}
	if approve == "all" {
		deps.AllowRules = allowAll{}
	}
	pipeline := biz.NewFactWritePipeline(deps)
	evidence := biz.NewEvidenceUsecase(data.NewMemoryEvidenceStore(d), emb, lg)
	reader := data.NewL3FactReaderForUser(d)

	// ---- write phase: sessions in time order per conversation ----
	var ws writeStats
	for _, c := range convs {
		user, agent := "e2e-"+c.ID, "e2e-agent"
		for si, s := range c.Sessions {
			date, err := time.Parse(time.RFC3339, s.Date)
			if err != nil {
				return fmt.Errorf("%s/%s date: %w", c.ID, s.ID, err)
			}
			sessionID := user + "-" + s.ID
			msgs := make([]biz.EvidenceMessage, 0, len(s.Turns))
			var lines []struct{ Role, Content string }
			for ti, t := range s.Turns {
				msgs = append(msgs, biz.EvidenceMessage{
					ID: fmt.Sprintf("%s-m%d", sessionID, ti), Role: t.Role, Content: t.Text,
					TurnOrder: (si+1)*1000 + ti, CreatedAt: date.Add(time.Duration(ti) * time.Minute).UTC().Format(time.RFC3339),
				})
				lines = append(lines, struct{ Role, Content string }{Role: t.Role, Content: t.Text})
			}
			if _, err := evidence.IndexMessages(ctx, user, agent, sessionID, msgs); err != nil {
				return fmt.Errorf("evidence %s: %w", sessionID, err)
			}
			cands, dangling, err := extractCandidates(ctx, llm, user, agent, sessionID, date, lines)
			ws.DanglingDropped += dangling
			if err != nil {
				ws.ExtractFailures++
				fmt.Fprintf(os.Stderr, "extract %s failed: %v\n", sessionID, err)
				continue
			}
			ws.Candidates += len(cands)
			res := pipeline.Apply(ctx, cands)
			ws.Added += res.Added
			ws.Updated += res.Updated
			ws.Deleted += res.Deleted
			ws.Merged += res.Merged
			ws.Pended += res.Pended
			ws.Dropped += res.Dropped
			ws.WriteErrs += res.WriteErrs
			if len(res.FactRows) > 0 {
				if b, ok := indexSync.(biz.MemoryFactIndexBatchSyncer); ok {
					_, _ = b.SyncFactIndexBatchFromRows(ctx, res.FactRows)
				}
			}
			// Facts are written right after each conversation in production;
			// stamp them with the session time so recency and "N days ago"
			// behave as they would have.
			stamp := date.UTC().Format(time.RFC3339Nano)
			if _, err := db.ExecContext(ctx, `UPDATE memory_facts SET valid_from = $1, created_at = $1 WHERE source_session_id = $2 AND valid_until = ''`, stamp, sessionID); err != nil {
				return err
			}
			if _, err := db.ExecContext(ctx, `UPDATE memory_facts SET valid_until = $1 WHERE source_session_id <> $2 AND valid_until <> '' AND valid_until > $1 AND user_id = $3`, stamp, sessionID, user); err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "%s/%s: %d candidates, +%d ~%d =%d pend %d drop %d\n", c.ID, s.ID, len(cands), res.Added, res.Updated, res.Merged, res.Pended, res.Dropped)
		}
	}
	var active, superseded int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FILTER (WHERE status='active' AND valid_until=''), COUNT(*) FILTER (WHERE valid_until<>'') FROM memory_facts`).Scan(&active, &superseded)

	// ---- QA phase ----
	var results []*qResult
	var mu sync.Mutex
	var wg sync.WaitGroup
	errCh := make(chan error, 1)
	for _, c := range convs {
		asOf, _ := time.Parse("2006-01-02", c.AsOf)
		asOf = asOf.Add(10 * time.Hour)
		user, agent := "e2e-"+c.ID, "e2e-agent"
		for _, q := range c.Questions {
			c, q := c, q
			wg.Add(1)
			go func() {
				defer wg.Done()
				r, err := answerQuestion(ctx, llm, emb, reader, evidence, c.ID, user, agent, asOf, q)
				if err != nil {
					select {
					case errCh <- err:
					default:
					}
					return
				}
				mu.Lock()
				results = append(results, r)
				mu.Unlock()
			}()
		}
	}
	wg.Wait()
	select {
	case err := <-errCh:
		return err
	default:
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].Conversation != results[j].Conversation {
			return results[i].Conversation < results[j].Conversation
		}
		return results[i].Question < results[j].Question
	})
	return writeReport(outDir, path, approve, llmModel, results, ws, active, superseded, llm, time.Since(start))
}

func newHTTPClient() *httpClientT { return newHTTP() }

func extractCandidates(ctx context.Context, llm *llmClient, user, agent, sessionID string, date time.Time, lines []struct{ Role, Content string }) ([]biz.FactWriteCandidate, int, error) {
	transcript := compress.BuildMemoryExtractTranscript(lines)
	header := fmt.Sprintf("Conversation date: %s (%s). Resolve relative dates against it.\n\nConversation excerpt:\n\n", date.Format("2006-01-02"), date.Weekday())
	raw, err := llm.chat(ctx, compress.MemoryExtractSystemPromptV3+"\nRespond with the JSON object only, no prose.", header+transcript, 1500)
	if err != nil {
		return nil, 0, err
	}
	facts, err := compress.ParseMemoryExtractJSON(raw)
	if err != nil {
		return nil, 0, fmt.Errorf("parse: %w (%s)", err, truncate(raw, 160))
	}
	var out []biz.FactWriteCandidate
	dangling := 0
	for _, f := range facts {
		stmt := strings.TrimSpace(f.Statement)
		if stmt == "" {
			continue
		}
		if biz.HasDanglingSubject(stmt) {
			dangling++
			continue
		}
		scopeType, scopeID := "agent", agent
		if strings.TrimSpace(f.Scope) == "user" {
			scopeType, scopeID = "user", user
		}
		conf := f.Confidence
		if conf <= 0 {
			conf = 0.85
		}
		var meta string
		if slot := biz.NormalizeFactSlotKey(f.Slot); slot != "" {
			meta = biz.MergeFactMetadataJSON("", biz.FactMetadataEnvelope{SlotKey: slot})
		}
		out = append(out, biz.FactWriteCandidate{
			Statement: stmt, MetadataJSON: meta,
			FactKind:   biz.CanonicalizeFactKind(biz.FactKindForSubjectType(f.SubjectType), stmt),
			Confidence: conf, Importance: 0.6,
			ScopeType: scopeType, ScopeID: scopeID, UserID: user, AgentID: agent,
			SourceKind: "auto_memory", SourceSessionID: sessionID,
		})
	}
	return out, dangling, nil
}

const answerSystem = `你是用户的个人助理。下面给出从长期记忆里检索到的资料，可能不完整，也可能有过时的内容（以较新的为准）。
只根据资料回答用户的问题，回答要简短直接。资料里没有答案时，直接回答“不知道”，不要编造。
今天是 %s。`

const judgeSystem = `你是严格的评分员。给你一个问题、标准答案和待评回答。
待评回答与标准答案的关键信息一致就判对（措辞不同、多给了正确的补充信息也算对；日期只要指向同一天或同一时间段就算对）。
标准答案是“不知道/没有提到/Unknown”时，待评回答明确表示不知道或没有相关信息才算对，编造了答案算错。
待评回答遗漏关键信息、给出错误或过时的信息，判错。
只输出 JSON：{"correct": true} 或 {"correct": false}`

func answerQuestion(ctx context.Context, llm *llmClient, emb *httpEmbedder, reader biz.L3FactReader, ev *biz.EvidenceUsecase, convID, user, agent string, asOf time.Time, q questionIn) (*qResult, error) {
	qvec, _ := emb.Embed(ctx, q.Q)
	facts := recallFacts(ctx, reader, user, agent, q.Q, qvec, asOf)
	hits, err := ev.Recall(ctx, biz.EvidenceQuery{UserID: user, AgentID: agent, Query: q.Q, QueryEmbedding: qvec, Limit: 5, NeighborRadius: 1})
	if err != nil {
		return nil, err
	}
	evidenceCue := biz.FormatEvidenceCue(hits, asOf, biz.MemoryLocation(), 2400)
	factCue := ""
	if len(facts) > 0 {
		factCue = "<memory_facts>\n" + strings.Join(facts, "\n") + "\n</memory_facts>"
	}
	memory := map[string]string{
		"none":     "",
		"facts":    factCue,
		"evidence": evidenceCue,
		"both":     strings.TrimSpace(factCue + "\n\n" + evidenceCue),
	}
	r := &qResult{Conversation: convID, Question: q.Q, Gold: q.Answer, Category: q.Category,
		Answers: map[string]string{}, Correct: map[string]bool{}, MemoryChars: map[string]int{}, Facts: facts, Evidence: evidenceCue}
	sys := fmt.Sprintf(answerSystem, asOf.Format("2006-01-02 Monday"))
	for _, cond := range conditions {
		mem := memory[cond]
		user := q.Q
		if mem != "" {
			user = mem + "\n\n问题：" + q.Q
		} else {
			user = "（没有检索到任何记忆资料）\n\n问题：" + q.Q
		}
		ans, err := llm.chat(ctx, sys, user, 256)
		if err != nil {
			return nil, err
		}
		verdict, err := llm.chat(ctx, judgeSystem, fmt.Sprintf("问题：%s\n标准答案：%s\n待评回答：%s", q.Q, q.Answer, ans), 32)
		if err != nil {
			return nil, err
		}
		r.Answers[cond] = ans
		r.Correct[cond] = strings.Contains(strings.ReplaceAll(strings.ToLower(verdict), " ", ""), `"correct":true`)
		r.MemoryChars[cond] = len([]rune(mem))
	}
	return r, nil
}

// recallFacts mirrors the composite read path for L3: user- and agent-scope
// hybrid recall, merged by score, rendered with "recorded N days ago".
func recallFacts(ctx context.Context, reader biz.L3FactReader, user, agent, query string, qvec []float32, asOf time.Time) []string {
	type hit struct {
		id, line string
		score    float64
	}
	seen := map[string]bool{}
	var hits []hit
	for _, scope := range [][2]string{{"user", user}, {"agent", agent}} {
		rows, err := reader.RecallL3Facts(ctx, scope[0], scope[1], user, query, qvec, 8, 0)
		if err != nil {
			continue
		}
		for _, raw := range rows {
			var m struct {
				ID        string `json:"id"`
				Statement string `json:"statement"`
				ValidFrom string `json:"valid_from"`
				Scores    struct {
					Total float64 `json:"total"`
				} `json:"scores"`
			}
			if json.Unmarshal(raw, &m) != nil || m.ID == "" || seen[m.ID] {
				continue
			}
			seen[m.ID] = true
			line := "- [L3] " + m.Statement
			if rec := biz.FormatRecordedAt(m.ValidFrom, asOf, biz.MemoryLocation()); rec != "" {
				line += " (" + rec + ")"
			}
			hits = append(hits, hit{id: m.ID, line: line, score: m.Scores.Total})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	if len(hits) > 8 {
		hits = hits[:8]
	}
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = h.line
	}
	return out
}

// localAdjudicator is the production adjudication prompt on the local model.
type localAdjudicator struct{ llm *llmClient }

func (a *localAdjudicator) AdjudicateFactWrites(ctx context.Context, _, _ string, items []biz.FactAdjudicationItem) ([]biz.FactAdjudicationVerdict, error) {
	prompt := make([]compress.FactAdjudicationPromptItem, 0, len(items))
	for _, it := range items {
		var nbs []compress.FactAdjudicationPromptNeighbor
		for _, n := range it.Neighbors {
			nbs = append(nbs, compress.FactAdjudicationPromptNeighbor{ID: n.FactID, Statement: n.Statement, Kind: n.FactKind})
		}
		prompt = append(prompt, compress.FactAdjudicationPromptItem{Statement: it.Candidate.Statement, Kind: it.Candidate.FactKind, Neighbors: nbs})
	}
	raw, err := a.llm.chat(ctx, compress.FactAdjudicationSystemPrompt, compress.BuildFactAdjudicationPrompt(prompt), 800)
	if err != nil {
		return nil, err
	}
	vs, err := compress.ParseFactAdjudicationResponse(raw)
	if err != nil {
		return nil, err
	}
	out := make([]biz.FactAdjudicationVerdict, 0, len(vs))
	for _, v := range vs {
		out = append(out, biz.FactAdjudicationVerdict{Ordinal: v.Ordinal, Statement: v.Statement, Operation: biz.FactWriteOperation(v.Operation), TargetFactID: v.TargetID})
	}
	return out, nil
}

// allowAll simulates a user who approves every withheld write (R3).
type allowAll struct{}

func (allowAll) GrantAllowRule(context.Context, string, string, string) error { return nil }
func (allowAll) HasAllowRule(context.Context, string, string) (bool, error)   { return true, nil }
func (allowAll) RevokeAllowRule(context.Context, string, string) (bool, error) {
	return false, nil
}
func (allowAll) ListAllowRules(context.Context, string, int) ([]biz.MemoryFactAllowRule, error) {
	return nil, nil
}

func loadConvs(path string) ([]convIn, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []convIn
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 16<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var c convIn
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, sc.Err()
}

// openStore creates a throwaway schema in the TEST database with the full ent
// schema plus the evidence tables. cleanup drops it unless keep is set.
func openStore(ctx context.Context, dsn string, dim int, keep bool, lg loggateway.Logger) (*sql.DB, *data.Data, func(), error) {
	schema := "memorye2e_" + strconv.FormatInt(time.Now().UnixNano(), 36)
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, nil, nil, err
	}
	if _, err := admin.ExecContext(ctx, `CREATE SCHEMA `+pq.QuoteIdentifier(schema)); err != nil {
		admin.Close()
		return nil, nil, nil, fmt.Errorf("create schema: %w", err)
	}
	db, err := sql.Open("postgres", withSearchPath(dsn, schema))
	if err != nil {
		admin.Close()
		return nil, nil, nil, err
	}
	db.SetMaxOpenConns(8)
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	cleanup := func() {
		client.Close()
		db.Close()
		if keep {
			fmt.Fprintln(os.Stderr, "kept schema", schema)
		} else {
			_, _ = admin.ExecContext(context.Background(), `DROP SCHEMA `+pq.QuoteIdentifier(schema)+` CASCADE`)
		}
		admin.Close()
	}
	fail := func(err error) (*sql.DB, *data.Data, func(), error) {
		cleanup()
		return nil, nil, nil, err
	}
	if err := client.Schema.Create(ctx); err != nil {
		return fail(fmt.Errorf("ent schema: %w", err))
	}
	// memory_facts and the other memory tables live in SQL migrations, not
	// ent. Without them here, search_path would fall through to the test
	// database's public tables; run the production DDL registry in-schema.
	if err := data.RunDDLMigrationsExternal(db, client, data.DialectPostgres, lg); err != nil {
		return fail(fmt.Errorf("ddl migrations: %w", err))
	}
	for _, tbl := range []string{"memory_facts", "memory_fact_index", "memory_evidence_chunks"} {
		var inSchema bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = $1 AND table_name = $2)`, schema, tbl).Scan(&inSchema); err != nil || !inSchema {
			if tbl != "memory_evidence_chunks" {
				return fail(fmt.Errorf("table %s not created in schema %s", tbl, schema))
			}
		}
	}
	if err := data.ApplyMemoryEvidenceSchema(ctx, db, lg); err != nil {
		return fail(err)
	}
	d, err := data.NewDataForMemoryTool(db, dim, lg)
	if err != nil {
		return fail(err)
	}
	d.SetEntClientForTest(client, db, lg)
	return db, d, cleanup, nil
}

func withSearchPath(dsn, schema string) string {
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	return dsn + sep + "search_path=" + schema + ",public"
}
