package biz

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type stubCodingL3Recaller struct {
	lastQuery L3RecallQuery
	rows      [][]byte
}

func (s *stubCodingL3Recaller) RecallFacts(_ context.Context, q L3RecallQuery) ([][]byte, error) {
	s.lastQuery = q
	return s.rows, nil
}

func (s *stubCodingL3Recaller) RecallFactsFused(_ context.Context, _ L3FusedRecallQuery) ([][]byte, error) {
	return s.rows, nil
}

type stubBatchIndexSync struct {
	batchCalls int
	rowCount   int
}

func (s *stubBatchIndexSync) SyncFactIndex(_ context.Context, _, _, _, _ string) error { return nil }
func (s *stubBatchIndexSync) SyncFactIndexFromRow(_ context.Context, _ []byte) error   { return nil }
func (s *stubBatchIndexSync) SyncFactIndexBatchFromRows(_ context.Context, raws [][]byte) (int, error) {
	s.batchCalls++
	s.rowCount += len(raws)
	return len(raws), nil
}

func TestCodingMemoryUsecase_RecordAndRecallEndToEnd(t *testing.T) {
	writer := &captureFactWriter{}
	pipeline := NewFactWritePipeline(FactWritePipelineDeps{Writer: writer})
	idxSync := &stubBatchIndexSync{}
	recaller := &stubCodingL3Recaller{}
	uc := NewCodingMemoryUsecase(pipeline, recaller, idxSync, nil)

	res, err := uc.RecordTaskOutcome(context.Background(), CodingTaskOutcome{
		CodingTaskID:    "ct-100",
		Repo:            `E:\teamwork\aranea-agents`,
		Branch:          "dev",
		Prompt:          "fix memory_facts metadata loss in FactWritePipeline",
		Summary:         "Pass MetadataJSON and DetailsMarkdown in buildFactUpsertFromCandidate",
		RootCause:       "buildFactUpsertFromCandidate omitted MetadataJSON",
		TestOutput:      "--- PASS: TestFactWritePipeline (0.01s)\nok aranea-agents/internal/biz",
		VerificationCmd: "go test ./internal/biz/...",
		ChangedFiles:    []string{"internal/biz/memory_write_pipeline_exec.go"},
		Symbols:         []string{"buildFactUpsertFromCandidate"},
		DiffExcerpt:     "+ MetadataJSON: metaJSON,",
		ScopeType:       "workspace",
		ScopeID:         "ws-1",
		UserID:          "u-1",
	})
	if err != nil {
		t.Fatalf("RecordTaskOutcome: %v", err)
	}
	if res.Added != 1 || idxSync.batchCalls != 1 || idxSync.rowCount != 1 {
		t.Fatalf("unexpected write/sync counts: res=%+v idx=%+v", res, idxSync)
	}

	// Feed the persisted fact + one unrelated text fact + one foreign-repo code fact into recaller.
	u := writer.upserts[0]
	rowJSON, _ := json.Marshal(map[string]any{
		"id":               u.ID,
		"fact_kind":        u.FactKind,
		"statement":        u.Statement,
		"details_markdown": u.DetailsMarkdown,
		"metadata_json":    u.MetadataJSON,
		"score":            0.78,
	})
	textFactJSON, _ := json.Marshal(map[string]any{
		"id":        "text-1",
		"fact_kind": "preference",
		"statement": "User likes dark mode",
		"score":     0.95,
	})
	otherRepoJSON, _ := json.Marshal(map[string]any{
		"id":            "other-1",
		"fact_kind":     FactKindCodeFix,
		"statement":     "[other-repo] fix pipeline",
		"metadata_json": `{"code":{"repo":"other-repo","verification_status":"passed"}}`,
		"score":         0.99,
	})
	recaller.rows = [][]byte{textFactJSON, otherRepoJSON, rowJSON}

	got, err := uc.RecallTaskCue(context.Background(), CodingTaskRecallInput{
		Request: CodingRecallRequest{
			Repo:      "aranea-agents",
			FilePaths: []string{"internal/biz/memory_write_pipeline_exec.go"},
			Symbols:   []string{"buildFactUpsertFromCandidate"},
			Prompt:    "check FactWritePipeline metadata handling",
		},
		ScopeType: "workspace",
		ScopeID:   "ws-1",
		UserID:    "u-1",
		Limit:     3,
		MaxRunes:  2000,
	})
	if err != nil {
		t.Fatalf("RecallTaskCue: %v", err)
	}
	if len(got.Hits) != 1 || got.Hits[0].ID != u.ID {
		t.Fatalf("expected only aranea-agents code hit, got %+v", got.Hits)
	}
	if !strings.Contains(got.Cue, "<coding_memory>") || !strings.Contains(got.Cue, "MetadataJSON") {
		t.Fatalf("unexpected cue: %q", got.Cue)
	}
}
