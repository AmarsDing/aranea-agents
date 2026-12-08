package biz

import (
	"strings"
	"testing"
)

func TestCodeMemoryBridge_MultiLanguageVerificationAndExtraction(t *testing.T) {
	if got := DetectVerificationStatus("--- PASS: TestSearchFiltered (0.01s)\nok  aranea-agents/internal/data/vector 0.2s"); got != "passed" {
		t.Fatalf("go test status = %q, want passed", got)
	}
	if got := DetectVerificationStatus("collected 12 items\n12 passed in 1.42s"); got != "passed" {
		t.Fatalf("pytest status = %q, want passed", got)
	}
	if got := DetectVerificationStatus("Test Suites: 3 passed\nTests: 18 passed"); got != "passed" {
		t.Fatalf("jest/vitest status = %q, want passed", got)
	}
	if got := DetectVerificationStatus("test result: ok. 7 passed; 0 failed"); got != "passed" {
		t.Fatalf("cargo test status = %q, want passed", got)
	}
	if got := DetectVerificationStatus("--- PASS: TestA\n--- FAIL: TestB\nFAIL"); got != "failed" {
		t.Fatalf("mixed fail status = %q, want failed", got)
	}

	b := NewCodeMemoryBridge()

	// Unverified draft without pitfall/root cause must be dropped (anti-noise).
	if cands := b.BuildWriteCandidates(CodingTaskOutcome{
		Repo:    "aranea-agents",
		Summary: "WIP refactor",
	}); len(cands) != 0 {
		t.Fatalf("unverified draft must drop, got %d", len(cands))
	}

	// Verified bug fix produces a high-confidence code_fix candidate with structured meta.
	cands := b.BuildWriteCandidates(CodingTaskOutcome{
		CodingTaskID:    "ct-42",
		Repo:            `E:\teamwork\aranea-agents`,
		Branch:          "dev",
		CommitSHA:       "14a4c10b5",
		Prompt:          "fix multi-tenant pgvector eviction",
		Summary:         "Add user_id filter before vector top-K",
		RootCause:       "global vector search evicted target user rows",
		ErrorOutput:     "error: target user facts missing under 380k rows",
		TestOutput:      "--- PASS: TestPgVectorFiltered (0.02s)\nok aranea-agents/internal/data/vector",
		VerificationCmd: "go test ./internal/data/vector/...",
		ChangedFiles:    []string{`E:\teamwork\aranea-agents\internal\data\vector\pgvector.go`},
		Symbols:         []string{"SearchFiltered"},
		DiffExcerpt:     "+ WHERE meta->>'user_id' = $1",
		ScopeType:       "workspace",
		ScopeID:         "ws-1",
		UserID:          "u-1",
	})
	if len(cands) != 1 {
		t.Fatalf("want 1 candidate, got %d", len(cands))
	}
	c := cands[0]
	if c.FactKind != FactKindCodeFix || c.Modality != MemoryModalityCode {
		t.Fatalf("kind/modality = %q/%q", c.FactKind, c.Modality)
	}
	if d := GateFactWriteCandidate(c); d.DropReason != "" {
		t.Fatalf("candidate rejected by write pipeline gate: %s", d.DropReason)
	}
	env := ParseFactMetadataEnvelope(c.MetadataJSON)
	if env.Code == nil || env.Code.Repo != "aranea-agents" || env.Code.VerificationStatus != "passed" {
		t.Fatalf("unexpected code meta: %+v", env.Code)
	}
}

func TestCodeMemoryBridge_RepoIsolationAndWholeBlockFormatting(t *testing.T) {
	b := NewCodeMemoryBridge()
	req := CodingRecallRequest{
		Repo:      "aranea-agents",
		FilePaths: []string{"internal/data/vector/pgvector.go"},
		Symbols:   []string{"SearchFiltered"},
	}
	hits := []CodingMemoryHit{
		{
			ID:           "other-repo",
			FactKind:     FactKindCodeFix,
			Statement:    "[other-repo] fix pgvector",
			MetadataJSON: `{"code":{"repo":"other-repo","verification_status":"passed","file_paths":["internal/data/vector/pgvector.go"]}}`,
			Score:        0.99,
		},
		{
			ID:           "same-repo-unverified",
			FactKind:     FactKindCodeFix,
			Statement:    "[aranea-agents] partial attempt",
			MetadataJSON: `{"code":{"repo":"aranea-agents","verification_status":"failed"}}`,
			Score:        0.80,
		},
		{
			ID:              "same-repo-verified",
			FactKind:        FactKindCodeFix,
			Statement:       "[aranea-agents] SearchFiltered fix",
			DetailsMarkdown: "[aranea-agents] SearchFiltered fix\n```diff\n+ filter user_id\n```",
			MetadataJSON:    `{"code":{"repo":"aranea-agents","verification_status":"passed","file_paths":["internal/data/vector/pgvector.go"],"symbols":["SearchFiltered"]}}`,
			Score:           0.70,
		},
	}

	ranked := b.FilterAndRankHits(req, hits, 5)
	// other-repo is isolated out; same-repo-unverified shares no file, symbol
	// or error signature with an anchored request, so the applicability gate
	// drops it too (2026-12-07).
	if len(ranked) != 1 {
		t.Fatalf("only the applicable same-repo hit may remain; got %d hits", len(ranked))
	}
	if ranked[0].ID != "same-repo-verified" {
		t.Fatalf("verified matching-file hit must rank first, got %q", ranked[0].ID)
	}

	cue := b.FormatCodingMemoryCue(ranked, 500)
	if !strings.HasPrefix(cue, "<coding_memory>\n") || !strings.HasSuffix(cue, "</coding_memory>") {
		t.Fatalf("unexpected cue wrapper: %q", cue)
	}
	if !strings.Contains(cue, "+ filter user_id") {
		t.Fatalf("expected intact diff block in cue: %q", cue)
	}
}
