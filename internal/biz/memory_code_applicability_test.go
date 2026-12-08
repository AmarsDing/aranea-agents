package biz

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func codeHit(id, kind string, score float64, meta string) CodingMemoryHit {
	return CodingMemoryHit{ID: id, FactKind: kind, Statement: "[repo] " + id, MetadataJSON: meta, Score: score}
}

func hitIDs(hits []CodingMemoryHit) []string {
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = h.ID
	}
	return out
}

func TestFilterAndRankHits_AnchoredRequestDropsUnanchoredDistractors(t *testing.T) {
	b := NewCodeMemoryBridge()
	req := CodingRecallRequest{
		Repo:           "repo",
		FilePaths:      []string{"internal/data/vector/pgvector.go"},
		ErrorSignature: "panic: nil pointer dereference in SearchFiltered",
	}
	hits := []CodingMemoryHit{
		// Same file: applicable.
		codeHit("same-file", FactKindCodeFix, 0.55, `{"code":{"repo":"repo","verification_status":"passed","file_paths":["internal/data/vector/pgvector.go"]}}`),
		// Same error signature, other file: applicable.
		codeHit("same-err", FactKindCodeFix, 0.50, `{"code":{"repo":"repo","verification_status":"passed","error_signature":"panic: nil pointer dereference in SearchFiltered","file_paths":["internal/data/other.go"]}}`),
		// Highly similar text but no shared file/symbol/error: a distractor.
		codeHit("lookalike", FactKindCodeFix, 0.95, `{"code":{"repo":"repo","verification_status":"passed","file_paths":["web/src/pages/Login.vue"]}}`),
		// One architecture memory may pass on relevance alone.
		codeHit("arch-1", FactKindCodeArchitecture, 0.70, `{"code":{"repo":"repo","verification_status":"passed"}}`),
		codeHit("arch-2", FactKindCodeArchitecture, 0.68, `{"code":{"repo":"repo","verification_status":"passed"}}`),
	}
	got := hitIDs(b.FilterAndRankHits(req, hits, 5))
	joined := strings.Join(got, ",")
	if strings.Contains(joined, "lookalike") {
		t.Fatalf("unanchored lookalike must not be injected: %v", got)
	}
	if !strings.Contains(joined, "same-file") || !strings.Contains(joined, "same-err") {
		t.Fatalf("anchored hits must be kept: %v", got)
	}
	if strings.Count(joined, "arch-") != 1 {
		t.Fatalf("at most one unanchored architecture memory: %v", got)
	}
}

func TestFilterAndRankHits_PromptOnlyRequestNeedsRelevanceAndIsCapped(t *testing.T) {
	b := NewCodeMemoryBridge()
	req := CodingRecallRequest{Repo: "repo", Prompt: "add CSV export to the report page"}
	hits := []CodingMemoryHit{
		codeHit("strong-1", FactKindCodeFeature, 0.82, `{"code":{"repo":"repo","verification_status":"passed"}}`),
		codeHit("strong-2", FactKindCodeFeature, 0.78, `{"code":{"repo":"repo","verification_status":"passed"}}`),
		codeHit("strong-3", FactKindCodeFeature, 0.76, `{"code":{"repo":"repo","verification_status":"passed"}}`),
		// Below the base relevance floor: bonuses must not rescue it.
		codeHit("weak", FactKindCodeFeature, 0.30, `{"code":{"repo":"repo","verification_status":"passed"}}`),
	}
	got := hitIDs(b.FilterAndRankHits(req, hits, 5))
	if len(got) != 2 || got[0] != "strong-1" || got[1] != "strong-2" {
		t.Fatalf("prompt-only request must keep the top 2 relevant hits, got %v", got)
	}
}

func TestFilterAndRankHits_NothingApplicableInjectsNothing(t *testing.T) {
	b := NewCodeMemoryBridge()
	req := CodingRecallRequest{Repo: "repo", FilePaths: []string{"cmd/app/main.go"}}
	hits := []CodingMemoryHit{
		codeHit("other-file", FactKindCodeFix, 0.9, `{"code":{"repo":"repo","verification_status":"passed","file_paths":["pkg/util/strings.go"]}}`),
	}
	if got := b.FilterAndRankHits(req, hits, 5); len(got) != 0 {
		t.Fatalf("no applicable memory must mean no injection, got %v", hitIDs(got))
	}
}

func TestFilterAndRankHits_RelativeCutDropsTail(t *testing.T) {
	b := NewCodeMemoryBridge()
	req := CodingRecallRequest{Repo: "repo", Symbols: []string{"SearchFiltered"}}
	hits := []CodingMemoryHit{
		codeHit("top", FactKindCodeFix, 0.9, `{"code":{"repo":"repo","verification_status":"passed","symbols":["SearchFiltered"]}}`),
		// Same symbol but failed non-pitfall attempt with a low base score.
		codeHit("tail", FactKindCodeFix, 0.05, `{"code":{"repo":"repo","verification_status":"failed","symbols":["SearchFiltered"]}}`),
	}
	got := hitIDs(b.FilterAndRankHits(req, hits, 5))
	if len(got) != 1 || got[0] != "top" {
		t.Fatalf("hits below half the best score must be dropped, got %v", got)
	}
}

func TestBuildWriteCandidates_HumanApprovalIsNotATestPass(t *testing.T) {
	b := NewCodeMemoryBridge()
	out := CodingTaskOutcome{
		Repo:          "repo",
		Branch:        "feature/x",
		Summary:       "guarded nil pointer in pgvector.go",
		ChangedFiles:  []string{"internal/data/vector/pgvector.go"},
		HumanApproved: true,
	}
	cands := b.BuildWriteCandidates(out)
	if len(cands) != 1 {
		t.Fatalf("human-approved outcome must be recorded, got %d candidates", len(cands))
	}
	env := ParseFactMetadataEnvelope(cands[0].MetadataJSON)
	if env.Code == nil || env.Code.VerificationStatus != CodeVerificationHumanApproved {
		t.Fatalf("verification status must be human_approved, got %+v", env.Code)
	}
	if strings.Contains(cands[0].Statement, "[passed]") {
		t.Fatalf("statement must not claim a test pass: %q", cands[0].Statement)
	}
	if env.Lifecycle == CodeMemoryLifecycleBranchLocal {
		t.Fatalf("human approval must promote past branch_local, got %q", env.Lifecycle)
	}

	// Real test output still wins over the approval flag.
	out.TestOutput = "--- PASS: TestPgVector (0.01s)\nok repo/internal/data 0.1s"
	cands = b.BuildWriteCandidates(out)
	env = ParseFactMetadataEnvelope(cands[0].MetadataJSON)
	if env.Code.VerificationStatus != CodeVerificationPassed {
		t.Fatalf("a real test pass must stay passed, got %q", env.Code.VerificationStatus)
	}

	// Without approval or tests, an outcome with only a summary is still noise.
	if c := b.BuildWriteCandidates(CodingTaskOutcome{Repo: "repo", Summary: "did stuff"}); len(c) != 0 {
		t.Fatalf("unverified outcome must be dropped, got %d", len(c))
	}
}

func TestCodingMemoryCueCarriesApplicabilityNote(t *testing.T) {
	b := NewCodeMemoryBridge()
	hits := []CodingMemoryHit{codeHit("h", FactKindCodeFix, 0.9, `{"code":{"repo":"repo","verification_status":"passed"}}`)}
	for name, cue := range map[string]string{
		"format":  b.FormatCodingMemoryCue(hits, 2000),
		"compile": b.CompileCodingGuide(hits, CodingRecallRequest{Repo: "repo"}, 2000),
	} {
		if !strings.HasPrefix(cue, "<coding_memory>\n") || !strings.Contains(cue, "不一定适用于当前任务") {
			t.Fatalf("%s: cue must carry the applicability note, got %q", name, cue)
		}
	}
}

func TestLoadCodeGraphFromFile_RefusesOversizeFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "graph.json")
	if err := os.WriteFile(path, []byte(`{"nodes":[],"links":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARANEA_GRAPHIFY_MAX_BYTES", "8")
	if _, err := LoadCodeGraphFromFile(path); !errors.Is(err, ErrCodeGraphTooLarge) {
		t.Fatalf("oversize graph must be refused, got %v", err)
	}
	t.Setenv("ARANEA_GRAPHIFY_MAX_BYTES", "")
	if g, err := LoadCodeGraphFromFile(path); err != nil || g == nil {
		t.Fatalf("small graph must load, got %v", err)
	}
}

func TestCodeGraphForRepo_DispatchPathNeverParsesInline(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "demo", "generated", "graphify-out")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "graph.json"), []byte(`{"nodes":[],"links":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARANEA_GRAPHIFY_ROOT", root)
	uc := NewCodingMemoryUsecase(nil, nil, nil, nil)

	// First dispatch-path call returns immediately with nothing cached and
	// starts a background load.
	if g := uc.codeGraphForRepo("demo", false); g != nil {
		t.Fatal("dispatch path must not parse the graph inline")
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if g := uc.codeGraphForRepo("demo", false); g != nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("background load never populated the cache")
}

func TestCodeGraphForRepo_OversizeFileIsSkippedAndRemembered(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "big", "generated", "graphify-out")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "graph.json"), []byte(`{"nodes":[],"links":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARANEA_GRAPHIFY_ROOT", root)
	t.Setenv("ARANEA_GRAPHIFY_MAX_BYTES", "8")
	uc := NewCodingMemoryUsecase(nil, nil, nil, nil)
	if g := uc.codeGraphForRepo("big", true); g != nil {
		t.Fatal("oversize graph must not load")
	}
	uc.graphMu.RLock()
	_, remembered := uc.codeGraphMtime["big"]
	uc.graphMu.RUnlock()
	if !remembered {
		t.Fatal("oversize file must be remembered so it is not re-read every dispatch")
	}
	// The dispatch path must not schedule a reload for a remembered oversize file.
	_ = uc.codeGraphForRepo("big", false)
	uc.graphMu.RLock()
	loading := uc.graphLoading["big"]
	uc.graphMu.RUnlock()
	if loading {
		t.Fatal("remembered oversize file must not be reloaded")
	}
}

func TestExpandCodeIdentifiers(t *testing.T) {
	got := ExpandCodeIdentifiers("vector.SearchFiltered parse_http_request parseHTTPRequest")
	for _, want := range []string{"vector.SearchFiltered", "SearchFiltered", "search", "filtered", "parse_http_request", "http", "request", "parseHTTPRequest"} {
		if !strings.Contains(" "+got+" ", " "+want+" ") {
			t.Fatalf("expansion %q lacks %q", got, want)
		}
	}
	if ExpandCodeIdentifiers("  ") != "" {
		t.Fatal("blank input must expand to nothing")
	}
}

type laneRecorder struct {
	queries []L3RecallQuery
	rows    map[string][][]byte
}

func (l *laneRecorder) RecallFacts(_ context.Context, q L3RecallQuery) ([][]byte, error) {
	l.queries = append(l.queries, q)
	for needle, rows := range l.rows {
		if strings.Contains(q.Query, needle) {
			return rows, nil
		}
	}
	return nil, nil
}

func (l *laneRecorder) RecallFactsFused(context.Context, L3FusedRecallQuery) ([][]byte, error) {
	return nil, nil
}

func codeFactRow(id string, score float64, meta string) []byte {
	b, _ := json.Marshal(map[string]any{
		"id": id, "fact_kind": FactKindCodeFix, "statement": "[repo] " + id,
		"metadata_json": meta, "score": score,
	})
	return b
}

func TestRecallTaskCue_AnchorLaneFindsWhatTheBlendedQueryMisses(t *testing.T) {
	// The blended main query returns nothing; the file-path lane finds the fix.
	rec := &laneRecorder{rows: map[string][][]byte{
		"internal/data/vector/pgvector.go pgvector.go": {codeFactRow("fix-1", 0.3,
			`{"code":{"repo":"repo","verification_status":"passed","file_paths":["internal/data/vector/pgvector.go"]}}`)},
	}}
	uc := NewCodingMemoryUsecase(nil, rec, nil, nil)
	res, err := uc.RecallTaskCue(context.Background(), CodingTaskRecallInput{
		Request: CodingRecallRequest{
			Repo:      "repo",
			Prompt:    "fix the recall isolation bug",
			FilePaths: []string{"internal/data/vector/pgvector.go"},
		},
		ScopeType: "workspace", ScopeID: "ws-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Hits) != 1 || res.Hits[0].ID != "fix-1" {
		t.Fatalf("anchor lane hit expected, got %+v", res.Hits)
	}
	lanes := 0
	for _, q := range rec.queries {
		if q.EmbedAttempted && q.QueryEmbedding == nil {
			lanes++
			if q.CodeRepo != "repo" || q.FactKindPrefix != "code_" {
				t.Fatalf("lane must keep repo isolation: %+v", q)
			}
		}
	}
	if lanes == 0 {
		t.Fatal("anchor lanes must run lexical-only (no embedding)")
	}
}

func TestTaskCardKeepsProcessAndTopHitShowsIt(t *testing.T) {
	b := NewCodeMemoryBridge()
	cands := b.BuildWriteCandidates(CodingTaskOutcome{
		Repo:         "repo",
		Prompt:       "fix nil pointer when recall runs without a user id",
		Summary:      "guarded nil user in SearchFiltered",
		ErrorOutput:  "panic: runtime error: invalid memory address or nil pointer dereference",
		TestOutput:   "--- PASS: TestIso (0.02s)\nok repo/internal/data 0.1s",
		ChangedFiles: []string{"internal/data/vector/pgvector.go"},
	})
	if len(cands) != 1 {
		t.Fatalf("want 1 candidate, got %d", len(cands))
	}
	card := cands[0].DetailsMarkdown
	for _, want := range []string{"Task: fix nil pointer", "Final test output:", "ok repo/internal/data"} {
		if !strings.Contains(card, want) {
			t.Fatalf("card lacks %q:\n%s", want, card)
		}
	}

	hits := []CodingMemoryHit{
		{ID: "top", FactKind: FactKindCodeFix, Statement: cands[0].Statement, DetailsMarkdown: card, MetadataJSON: cands[0].MetadataJSON, Score: 0.9},
		{ID: "second", FactKind: FactKindCodeFix, Statement: "[repo] second fix", DetailsMarkdown: "[repo] second fix\nTask: other", Score: 0.5},
	}
	guide := b.CompileCodingGuide(hits, CodingRecallRequest{Repo: "repo"}, 4000)
	if !strings.Contains(guide, "  Task: fix nil pointer") {
		t.Fatalf("top hit must carry its card inline:\n%s", guide)
	}
	if strings.Contains(guide, "Task: other") {
		t.Fatalf("only the top hit carries a card:\n%s", guide)
	}
}

func TestInjectedCodingFactIDsAndOutcomeRanking(t *testing.T) {
	prompt := "<coding_memory>\n- a [fact_id=f-1]\n- b [fact_id=f-2]\n- a again [fact_id=f-1]\n</coding_memory>\n\nfix it"
	ids := InjectedCodingFactIDs(prompt)
	if len(ids) != 2 || ids[0] != "f-1" || ids[1] != "f-2" {
		t.Fatalf("ids = %v", ids)
	}

	meta := `{"code":{"repo":"repo","verification_status":"passed","file_paths":["a.go"]}}`
	for i := 0; i < 3; i++ {
		meta = ApplyMemoryOutcome(meta, false, "2026-12-07T00:00:00Z")
	}
	env := ParseFactMetadataEnvelope(meta)
	if env.Outcome == nil || env.Outcome.Used != 3 || env.Outcome.Failed != 3 || env.Code == nil {
		t.Fatalf("outcome not recorded or code meta lost: %+v", env)
	}
	b := NewCodeMemoryBridge()
	req := CodingRecallRequest{Repo: "repo", FilePaths: []string{"a.go"}}
	hits := []CodingMemoryHit{
		{ID: "keeps-failing", FactKind: FactKindCodeFix, MetadataJSON: meta, Score: 0.60},
		{ID: "fresh", FactKind: FactKindCodeFix, MetadataJSON: `{"code":{"repo":"repo","verification_status":"passed","file_paths":["a.go"]}}`, Score: 0.58},
	}
	got := b.FilterAndRankHits(req, hits, 5)
	if len(got) != 2 || got[0].ID != "fresh" {
		t.Fatalf("a memory that keeps accompanying failures must sink, got %v", hitIDs(got))
	}
}

type outcomeStoreStub struct {
	ids       []string
	succeeded bool
}

func (s *outcomeStoreStub) RecordMemoryOutcome(_ context.Context, ids []string, ok bool) error {
	s.ids, s.succeeded = ids, ok
	return nil
}

func TestRecordInjectedOutcome(t *testing.T) {
	uc := NewCodingMemoryUsecase(nil, nil, nil, nil)
	st := &outcomeStoreStub{}
	uc.SetOutcomeStore(st)
	if err := uc.RecordInjectedOutcome(context.Background(), "no memory here", true); err != nil || st.ids != nil {
		t.Fatalf("no injected ids must be a no-op, got %v %v", st.ids, err)
	}
	if err := uc.RecordInjectedOutcome(context.Background(), "x [fact_id=f-9]", false); err != nil {
		t.Fatal(err)
	}
	if len(st.ids) != 1 || st.ids[0] != "f-9" || st.succeeded {
		t.Fatalf("outcome not forwarded: %+v", st)
	}
}
