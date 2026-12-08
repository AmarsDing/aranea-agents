package biz

import (
	"context"
	"strings"
	"testing"
)

func TestUnifiedMemoryModel_DomainAndGovernance(t *testing.T) {
	if got := MemoryDomainForFactKind(FactKindCodeFix); got != MemoryDomainCode {
		t.Fatalf("code_fix domain = %q, want code", got)
	}
	if got := MemoryDomainForFactKind(FactKindVisualObs); got != MemoryDomainMultimodal {
		t.Fatalf("visual_observation domain = %q, want multimodal", got)
	}
	if got := MemoryDomainForFactKind("preference"); got != MemoryDomainText {
		t.Fatalf("preference domain = %q, want text", got)
	}

	// Code, multimodal, and note must pass Gate 1 whitelist, but MUST NOT be
	// globally contested (prevents new code fixes or screenshots from
	// superseding unrelated older ones).
	for _, k := range []string{
		FactKindNote,
		FactKindCodeFix,
		FactKindCodeFeature,
		FactKindCodePitfall,
		FactKindCodeArchitecture,
		FactKindVisualObs,
		FactKindVisualEntity,
		FactKindMediaTranscript,
	} {
		if !IsFactKindWhitelisted(k) {
			t.Errorf("kind %q should be whitelisted in unified pipeline", k)
		}
		if IsFactKindGloballyGovernable(k) {
			t.Errorf("kind %q must not be globally governable", k)
		}
		neighbors := []MemoryConflictNeighbor{{FactID: "f1", FactKind: k, Score: 0.86}}
		if FactWriteIsContested(k, neighbors) {
			t.Errorf("kind %q should never enter global contested adjudication", k)
		}
	}

	// Text governable kinds still enter contested band normally.
	if !FactWriteIsContested("preference", []MemoryConflictNeighbor{{FactID: "f1", FactKind: "preference", Score: 0.86}}) {
		t.Fatal("preference in [0.80, 0.92) must remain contested")
	}
}

func TestNormalizeLogicalRepoAndMetadataMerge(t *testing.T) {
	cases := map[string]string{
		`E:\teamwork\aranea-agents`:             "aranea-agents",
		"https://github.com/Acme/Aranea.git":    "acme/aranea",
		"git@github.com:Acme/Aranea-Agents.git": "acme/aranea-agents",
		"/home/dev/work/my-service/":            "my-service",
	}
	for in, want := range cases {
		if got := NormalizeLogicalRepoID(in); got != want {
			t.Errorf("NormalizeLogicalRepoID(%q) = %q, want %q", in, got, want)
		}
	}
	if got := NormalizeRepoRelativePath(`E:\teamwork\aranea-agents\internal\biz\memory.go`); got != "internal/biz/memory.go" {
		t.Fatalf("NormalizeRepoRelativePath = %q", got)
	}

	existing := `{"case_scope":"vector","legacy":true}`
	merged := MergeFactMetadataJSON(existing, FactMetadataEnvelope{
		SchemaVersion: 1,
		Modality:      MemoryModalityCode,
		Domain:        MemoryDomainCode,
		EmbedderEpoch: "ollama:bge-m3:1024:v1",
		Code: &CodeExperienceMeta{
			Repo:      `E:\teamwork\aranea-agents`,
			FilePaths: []string{`E:\teamwork\aranea-agents\internal\data\vector\pgvector.go`, `internal/data/vector/pgvector.go`},
		},
	})
	if !strings.Contains(merged, `"legacy":true`) {
		t.Fatalf("merge clobbered existing key: %s", merged)
	}
	env := ParseFactMetadataEnvelope(merged)
	if env.Modality != MemoryModalityCode || env.Domain != MemoryDomainCode || env.Code == nil {
		t.Fatalf("unexpected envelope: %+v", env)
	}
	if env.Code.Repo != "aranea-agents" {
		t.Fatalf("repo not normalized: %q", env.Code.Repo)
	}
	if strings.Contains(merged, "E:\\") || strings.Contains(merged, "E:/") {
		t.Fatalf("host drive prefix leaked into metadata: %s", merged)
	}
}

type captureFactWriter struct {
	upserts []FactUpsert
}

func (w *captureFactWriter) UpsertFactRow(_ context.Context, in FactUpsert) ([]byte, error) {
	w.upserts = append(w.upserts, in)
	return []byte(`{"id":"` + in.ID + `"}`), nil
}

func (w *captureFactWriter) DeleteFactRow(_ context.Context, _ string) error { return nil }

func (w *captureFactWriter) DeleteFactRowsByIDs(_ context.Context, _ []string) (int, error) {
	return 0, nil
}

func (w *captureFactWriter) ClearFactsByScope(_ context.Context, _, _, _ string) ([]string, error) {
	return nil, nil
}

func (w *captureFactWriter) InvalidateFact(_ context.Context, id string) ([]byte, error) {
	return []byte(`{"id":"` + id + `"}`), nil
}

func (w *captureFactWriter) InvalidateAndUpsertFactTx(_ context.Context, _ string, in FactUpsert) ([]byte, error) {
	w.upserts = append(w.upserts, in)
	return []byte(`{"id":"` + in.ID + `"}`), nil
}

func TestFactWritePipeline_PreservesDetailsAndMetadataForCodeAndMultimodal(t *testing.T) {
	w := &captureFactWriter{}
	p := NewFactWritePipeline(FactWritePipelineDeps{Writer: w})
	res := p.Apply(context.Background(), []FactWriteCandidate{{
		Statement:       "[aranea-agents] code_fix(pgvector.go): filter by user_id before top-K [passed]",
		DetailsMarkdown: "Full diff:\n```diff\n+ WHERE meta->>'user_id' = $1\n```",
		FactKind:        FactKindCodeFix,
		Modality:        MemoryModalityCode,
		MetadataJSON:    `{"code":{"repo":"aranea-agents","verification_status":"passed"}}`,
		Confidence:      0.92,
		Importance:      0.80,
		ScopeType:       "workspace",
		ScopeID:         "ws-1",
	}})
	if res.Added != 1 || res.Dropped != 0 || res.WriteErrs != 0 {
		t.Fatalf("unexpected batch result: %+v", res)
	}
	if len(w.upserts) != 1 {
		t.Fatalf("want 1 upsert, got %d", len(w.upserts))
	}
	u := w.upserts[0]
	if !strings.Contains(u.DetailsMarkdown, "Full diff:") {
		t.Fatalf("details markdown lost: %q", u.DetailsMarkdown)
	}
	env := ParseFactMetadataEnvelope(u.MetadataJSON)
	if env.Domain != MemoryDomainCode || env.Modality != MemoryModalityCode || env.Code == nil || env.Code.Repo != "aranea-agents" {
		t.Fatalf("metadata envelope not preserved: %s", u.MetadataJSON)
	}
}
