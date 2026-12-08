package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/agentbridge"
)

type stubABRecaller struct {
	rows [][]byte
}

func (s *stubABRecaller) RecallFacts(_ context.Context, _ biz.L3RecallQuery) ([][]byte, error) {
	return s.rows, nil
}

func (s *stubABRecaller) RecallFactsFused(_ context.Context, _ biz.L3FusedRecallQuery) ([][]byte, error) {
	return s.rows, nil
}

func TestAgentBridgeService_EnrichPromptWithCodingMemory(t *testing.T) {
	row, _ := json.Marshal(map[string]any{
		"id":               "cm-1",
		"fact_kind":        biz.FactKindCodeFix,
		"statement":        "[aranea-agents] code_fix(pgvector.go): filter user_id before top-K [passed]",
		"details_markdown": "[aranea-agents] code_fix(pgvector.go): filter user_id before top-K [passed]",
		"metadata_json":    `{"domain":"code","modality":"code","code":{"repo":"aranea-agents","verification_status":"passed"}}`,
		"score":            0.88,
	})
	uc := biz.NewCodingMemoryUsecase(nil, &stubABRecaller{rows: [][]byte{row}}, nil, nil)
	svc := &AgentBridgeService{}
	svc.SetCodingMemory(uc)

	enriched := svc.enrichPromptWithCodingMemory(context.Background(), "ws-1", "aranea-agents", "fix pgvector recall")
	if !strings.HasPrefix(enriched, "<coding_memory>\n") || !strings.Contains(enriched, "filter user_id before top-K") {
		t.Fatalf("expected coding_memory block prepended, got: %q", enriched)
	}
	if !strings.HasSuffix(enriched, "fix pgvector recall") {
		t.Fatalf("original prompt altered: %q", enriched)
	}

	// Nil codingMemory returns prompt unchanged.
	bare := &AgentBridgeService{}
	if got := bare.enrichPromptWithCodingMemory(context.Background(), "ws-1", "aranea-agents", "fix bug"); got != "fix bug" {
		t.Fatalf("expected unchanged prompt, got %q", got)
	}
}

func TestResolveUniqueProjectForCodingMemory_ExactBeatsSubstringAndRejectsAmbiguous(t *testing.T) {
	projs := []*agentbridge.CodingProject{
		{ID: "p1", Name: "api-gateway", Path: "/repos/api-gateway"},
		{ID: "p2", Name: "api", Path: "/repos/api"},
		{ID: "p3", Name: "api-worker", Path: "/repos/api-worker"},
	}
	// Exact match "api" must win even when "api-gateway" appears earlier.
	name, path, amb := resolveUniqueProjectForCodingMemory(projs, "api")
	if amb || name != "api" || path != "/repos/api" {
		t.Fatalf("expected exact match api, got name=%q path=%q amb=%v", name, path, amb)
	}
	// Ambiguous substring ("api-") matches multiple projects -> must refuse recall.
	_, _, amb = resolveUniqueProjectForCodingMemory(projs, "api-")
	if !amb {
		t.Fatalf("expected ambiguous=true for multi-match substring 'api-'")
	}
	// Unique substring ("worker") resolves unambiguously.
	name, path, amb = resolveUniqueProjectForCodingMemory(projs, "worker")
	if amb || name != "api-worker" || path != "/repos/api-worker" {
		t.Fatalf("expected unique substring match api-worker, got name=%q path=%q amb=%v", name, path, amb)
	}
}

func TestShouldTriggerRepoWarmStart_Cooldown(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	ws := "ws-cooldown-test"
	repo := "repo-cooldown-test"
	if !shouldTriggerRepoWarmStart(ws, repo, now) {
		t.Fatal("first warm-start trigger should be allowed")
	}
	if shouldTriggerRepoWarmStart(ws, repo, now.Add(5*time.Minute)) {
		t.Fatal("second trigger within cooldown should be suppressed")
	}
	if !shouldTriggerRepoWarmStart(ws, repo, now.Add(codingMemoryWarmCooldown+time.Second)) {
		t.Fatal("trigger after cooldown expiry should be allowed")
	}
}

type stubTaskEventRepo struct {
	events []*agentbridge.CodingTaskEvent
}

func (s *stubTaskEventRepo) Append(_ context.Context, ev *agentbridge.CodingTaskEvent) error {
	s.events = append(s.events, ev)
	return nil
}

func (s *stubTaskEventRepo) List(_ context.Context, _ string, afterSeq int64, limit int) ([]*agentbridge.CodingTaskEvent, error) {
	var out []*agentbridge.CodingTaskEvent
	for _, ev := range s.events {
		if ev.Seq > afterSeq {
			out = append(out, ev)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func TestBuildCodingTaskOutcome_TDDFailThenPassUsesLatestVerification(t *testing.T) {
	svc := &AgentBridgeService{
		events: &stubTaskEventRepo{
			events: []*agentbridge.CodingTaskEvent{
				{Seq: 1, TaskID: "t-tdd", Kind: "tool_call", Title: "go test ./internal/data/...", Text: "--- FAIL: TestPgVectorIsolation (0.01s)\npanic: nil pointer dereference"},
				{Seq: 2, TaskID: "t-tdd", Kind: "tool_call", Title: "go test ./internal/data/...", Text: "--- PASS: TestPgVectorIsolation (0.02s)\nok aranea-agents/internal/data 0.05s"},
			},
		},
	}
	outcome := svc.buildCodingTaskOutcome(context.Background(), &agentbridge.CodingTask{
		ID:        "t-tdd",
		Workspace: "ws-1",
		ProjectID: "aranea-agents",
		Prompt:    "fix nil pointer in pgvector.go",
		Summary:   "guarded nil pointer in pgvector.go",
		Status:    agentbridge.StatusDone,
	}, "aranea-agents")

	if got := biz.DetectVerificationStatus(outcome.TestOutput); got != "passed" {
		t.Fatalf("expected final TDD verification status=passed, got %q (TestOutput=%q)", got, outcome.TestOutput)
	}
	if !strings.Contains(outcome.ErrorOutput, "nil pointer dereference") {
		t.Fatalf("expected initial failure preserved in ErrorOutput for ErrorSignature extraction, got %q", outcome.ErrorOutput)
	}
}
