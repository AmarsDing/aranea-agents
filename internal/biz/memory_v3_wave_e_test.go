package biz

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestWaveE1_ReflectiveRecallFiltersCJKStopwords(t *testing.T) {
	ev := HeuristicSufficiencyEvaluator{MinTopScore: 0.55}
	verdict := ev.EvaluateSufficiency(context.Background(), EvidenceGapState{
		Query: "请问我现在应该用什么数据库",
		Evidence: []ReflectiveEvidence{
			{ID: "f1", Content: "用户决定生产环境使用 PostgreSQL 数据库", Score: 0.78},
		},
	})
	if verdict.Action != ReflectiveActionAnswer {
		t.Fatalf("expected early stop on covered Chinese query, got action=%s gaps=%v followup=%q",
			verdict.Action, verdict.MissingGaps, verdict.FollowupQuery)
	}
}

func TestWaveE1_PruneSceneByActiveFacts(t *testing.T) {
	scene := MemoryScene{
		Topic: "preferences",
		SummaryBullets: []SceneBullet{
			{Text: "prefers Postgres", SourceFactID: "f-alive", Confidence: 0.9},
			{Text: "prefers MySQL", SourceFactID: "f-deleted", Confidence: 0.8},
		},
		SourceFactIDs: []string{"f-alive", "f-deleted"},
	}
	pruned := PruneSceneByActiveFacts(&scene, map[string]struct{}{"f-alive": {}})
	if pruned != 1 {
		t.Fatalf("expected 1 pruned bullet, got %d", pruned)
	}
	if len(scene.SourceFactIDs) != 1 || scene.SourceFactIDs[0] != "f-alive" {
		t.Fatalf("expected only f-alive remaining, got %v", scene.SourceFactIDs)
	}
}

func TestWaveE1_ExtractErrorSignatureNoFalsePositiveOnFeaturePrompt(t *testing.T) {
	if sig := ExtractErrorSignature("Please add a new health check endpoint to the admin server"); sig != "" {
		t.Fatalf("expected empty signature for normal feature prompt, got %q", sig)
	}
	if sig := ExtractErrorSignature("step 1\npanic: nil pointer dereference in pgvector.go:42\n"); !strings.Contains(sig, "panic:") {
		t.Fatalf("expected panic signature, got %q", sig)
	}
}

// A short server reply with no error keyword is still the signature when it
// arrives as error output, and the recall gate then anchors on it.
func TestErrorOutputSignatureFallbackAnchorsRecall(t *testing.T) {
	const reply = "NO Unsafe Login. Please contact kefu@188.com for help"
	if sig := ExtractErrorSignature(reply); sig != "" {
		t.Fatalf("prompt-side extraction must stay keyword-only, got %q", sig)
	}
	if sig := errorSignatureFromErrorOutput(reply); sig != reply {
		t.Fatalf("write-side signature = %q", sig)
	}
	if sig := errorSignatureFromErrorOutput("line one of a log\nline two\nline three"); sig != "" {
		t.Fatalf("long output without an error line must not become a signature: %q", sig)
	}
	bridge := NewCodeMemoryBridge()
	cands := bridge.BuildWriteCandidates(CodingTaskOutcome{
		Repo: "aranea-agents", Branch: "dev", TaskType: "bug_fix",
		Summary: "send IMAP ID before LOGIN", RootCause: "server requires ID before LOGIN",
		ErrorOutput: reply, TestOutput: "--- PASS: TestIMAP (0.01s)\nok x 0.1s",
		ChangedFiles: []string{"internal/service/mail_imap.go"},
	})
	if len(cands) != 1 {
		t.Fatalf("candidates = %d", len(cands))
	}
	env := ParseFactMetadataEnvelope(cands[0].MetadataJSON)
	if env.Code == nil || env.Code.ErrorSignature != reply {
		t.Fatalf("stored signature = %+v", env.Code)
	}
	hits := bridge.FilterAndRankHits(CodingRecallRequest{Repo: "aranea-agents", ErrorSignature: reply},
		[]CodingMemoryHit{{ID: "f1", FactKind: FactKindCodeFix, Statement: cands[0].Statement, MetadataJSON: cands[0].MetadataJSON, Score: 0.3}}, 3)
	if len(hits) != 1 {
		t.Fatalf("error-anchored request dropped the matching memory: %+v", hits)
	}
}

func TestWaveE1_CompileCodingGuideAtomicAndFactIDPointer(t *testing.T) {
	bridge := NewCodeMemoryBridge()
	hits := []CodingMemoryHit{
		{ID: "fact-1111", FactKind: FactKindCodeFix, Statement: "Fixed nil pointer in pgvector search"},
		{ID: "fact-2222", FactKind: FactKindCodePitfall, Statement: "Avoid unfiltered top-k vector query"},
	}
	cue := bridge.CompileCodingGuide(hits, CodingRecallRequest{Repo: "aranea-agents"}, 4000)
	if !strings.Contains(cue, "[fact_id=fact-1111]") || !strings.Contains(cue, "[fact_id=fact-2222]") {
		t.Fatalf("expected fact_id pointers in compiled guide, got:\n%s", cue)
	}
	// Tiny budget should drop excess items atomically rather than mid-line truncating.
	tight := bridge.CompileCodingGuide(hits, CodingRecallRequest{Repo: "aranea-agents"}, 170)
	if tight != "" && !strings.HasSuffix(tight, "</coding_memory>") {
		t.Fatalf("expected intact closing tag without mid-line truncation, got:\n%s", tight)
	}
}

func TestWaveE1_MemCoBranchLocalLifecycle(t *testing.T) {
	bridge := NewCodeMemoryBridge()
	cands := bridge.BuildWriteCandidates(CodingTaskOutcome{
		Repo:       "aranea-agents",
		Branch:     "feat/experimental-cache",
		Summary:    "Added cache layer",
		TestOutput: "--- PASS: TestCache (0.01s)",
	})
	if len(cands) != 1 {
		t.Fatalf("expected 1 candidate, got %d", len(cands))
	}
	env := ParseFactMetadataEnvelope(cands[0].MetadataJSON)
	if env.Lifecycle != CodeMemoryLifecycleBranchLocal {
		t.Fatalf("expected branch_local lifecycle on feature branch, got %q", env.Lifecycle)
	}
}

type stubHashingCaptioner struct {
	hashCalls    int
	captionCalls int
}

func (s *stubHashingCaptioner) HashAttachment(_ context.Context, _ ConsolidateAttachment) string {
	s.hashCalls++
	return "deadbeef1234"
}

func (s *stubHashingCaptioner) CaptionAttachment(_ context.Context, _ ConsolidateAttachment) (MediaCaptionResult, error) {
	s.captionCalls++
	return MediaCaptionResult{Caption: "Dashboard screenshot showing latency 42ms", Model: "vision"}, nil
}

func TestWaveE1_MultimodalOnDemandSHA256ActivatesCache(t *testing.T) {
	capper := &stubHashingCaptioner{}
	bridge := NewMultimodalMemoryBridge(capper, nil)
	att := ConsolidateAttachment{ArtifactID: "art-1", Name: "dash.png", MimeType: "image/png"}
	in := MultimodalIngestInput{
		AgentID:         "agent-1",
		UserID:          "user-1",
		SourceSessionID: "s1",
		Messages:        []ConsolidateMessage{{Role: "user", Attachments: []ConsolidateAttachment{att}}},
	}
	// Call twice with empty SHA256: second call must hit in-memory SHA256 cache.
	_ = bridge.BuildWriteCandidates(context.Background(), in)
	_ = bridge.BuildWriteCandidates(context.Background(), in)
	if capper.captionCalls != 1 {
		t.Fatalf("expected 1 caption call due to on-demand SHA256 cache hit, got %d", capper.captionCalls)
	}
}

func TestWaveE1_PatchRawHitDecayedTotal(t *testing.T) {
	raw := []byte(`{"id":"f1","statement":"x","scores":{"total":0.9}}`)
	patched := patchRawHitDecayedTotal(raw, 0.63)
	var m map[string]any
	if err := json.Unmarshal(patched, &m); err != nil {
		t.Fatalf("unmarshal patched: %v", err)
	}
	sc := m["scores"].(map[string]any)
	if got := sc["total"].(float64); got != 0.63 {
		t.Fatalf("expected decayed total 0.63, got %v", got)
	}
}

func TestWaveE2_NemoriPredictionErrorGate(t *testing.T) {
	existing := []string{"User prefers PostgreSQL for backend storage and Go for services"}
	redundant := EvaluatePredictionErrorGate("user prefers postgresql for backend storage", existing, 0.35)
	if redundant.ShouldExtract {
		t.Fatalf("expected redundant turn to be skipped, got %+v", redundant)
	}
	novel := EvaluatePredictionErrorGate("We migrated latency target to 15ms on DGX Spark", existing, 0.35)
	if !novel.ShouldExtract {
		t.Fatalf("expected novel numeric turn to extract, got %+v", novel)
	}
}

func TestWaveE2_StateMemTemporalQueryIntent(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	plan := ParseTemporalQueryIntent("上次迁移前我们用的什么数据库？as of 2026-08-15", now)
	if !plan.IsTemporal || !plan.IncludeSuperseded || plan.AsOf == nil {
		t.Fatalf("expected temporal superseded plan with AsOf, got %+v", plan)
	}
	plain := ParseTemporalQueryIntent("What database do we use?", now)
	if plain.IsTemporal {
		t.Fatalf("expected non-temporal query, got %+v", plain)
	}
}

func TestWaveE2_RepoMemGitLogParsing(t *testing.T) {
	logOut := strings.Join([]string{
		"COMMIT|a1b2c3d|2026-11-28T10:00:00Z|fix: prevent multi-tenant pgvector eviction",
		"internal/data/vector/pgvector.go",
		"internal/data/memory_recall_vector.go",
		"COMMIT|d4e5f6a|2026-11-29T11:00:00Z|refactor: unify memory write pipeline",
		"internal/data/vector/pgvector.go",
		"internal/biz/memory_write_pipeline.go",
		"COMMIT|9999999|2026-11-30T12:00:00Z|chore: bump deps",
		"go.mod",
	}, "\n")
	cands := ParseGitLogForRepoMem("aranea-agents", "workspace", "ws-1", logOut, 10)
	if len(cands) != 3 { // 1 fix + 1 refactor + 1 hotspot summary
		t.Fatalf("expected 3 RepoMem candidates (fix+arch+hotspot), got %d", len(cands))
	}
}

func TestWaveE2_ADAMMAnalyticMultimodalObservations(t *testing.T) {
	t1 := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	obs1 := ExtractAnalyticObservations("Dashboard:\nCPU Usage: 40%\nP95 Latency: 120ms", "art-1", t1)
	obs2 := ExtractAnalyticObservations("Dashboard:\nCPU Usage: 60%\nP95 Latency: 90ms", "art-2", t2)
	all := append(obs1, obs2...)
	deltas := CompareAnalyticObservations(all, "")
	if len(deltas) != 2 {
		t.Fatalf("expected 2 metric deltas (cpu usage, p95 latency), got %+v", deltas)
	}
	if deltas[0].Metric != "cpu usage" || deltas[0].AbsDelta != 20 || deltas[0].PctDelta != 50 {
		t.Fatalf("unexpected cpu delta: %+v", deltas[0])
	}
}

func TestReviewFix_PredictionErrorGate_NewRelationBetweenKnownEntities(t *testing.T) {
	// P0-3: two separate facts contain "alice" and "postgres" individually, but
	// neither single statement covers the new relationship "Alice migrated to Postgres".
	existing := []string{
		"Alice works on Aranea backend",
		"Bob uses Postgres for analytics",
	}
	dec := EvaluatePredictionErrorGate("Alice uses Postgres", existing, 0.35)
	if !dec.ShouldExtract {
		t.Fatalf("expected new cross-entity relationship to extract, got %+v", dec)
	}
}

type stubExistingRepoRecaller struct {
	rows [][]byte
}

func (s stubExistingRepoRecaller) RecallFacts(_ context.Context, _ L3RecallQuery) ([][]byte, error) {
	return s.rows, nil
}
func (s stubExistingRepoRecaller) RecallFactsFused(_ context.Context, _ L3FusedRecallQuery) ([][]byte, error) {
	return s.rows, nil
}

func TestReviewFix_WarmStartFromGitLog_SkipsWhenRepoAlreadyPersisted(t *testing.T) {
	writer := &v2FakeWriter{}
	pipe := NewFactWritePipeline(FactWritePipelineDeps{Writer: writer})
	uc := NewCodingMemoryUsecase(
		pipe,
		stubExistingRepoRecaller{rows: [][]byte{[]byte(`{"id":"existing-1","fact_kind":"code_fix","statement":"old"}`)}},
		nil,
		nil,
	)
	logOut := "COMMIT|a1b2c3d|2026-11-28T10:00:00Z|fix: avoid nil crash\ninternal/biz/a.go\n"
	res, err := uc.WarmStartFromGitLog(context.Background(), "aranea-agents", "workspace", "ws-1", logOut)
	if err != nil {
		t.Fatalf("WarmStartFromGitLog failed: %v", err)
	}
	if res.Added != 0 || len(writer.upserted) != 0 {
		t.Fatalf("expected cross-restart warmstart skip when repo already has persisted facts, got added=%d upserted=%d", res.Added, len(writer.upserted))
	}
}
