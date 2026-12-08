package biz

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestAuditFix_EvaluateCodeStaleness_AllFilesDeletedReturnsStale(t *testing.T) {
	meta := CodeExperienceMeta{
		Repo:               "aranea-agents",
		FilePaths:          []string{"internal/biz/old_file.go"},
		VerificationStatus: "passed",
	}
	// Empty non-nil map means caller checked existence and 0 files were found.
	if got := EvaluateCodeStaleness(meta, 0, map[string]bool{}); got != "stale" {
		t.Fatalf("expected stale when existingFiles is empty non-nil map, got %q", got)
	}
	// Explicit false entries must also return stale.
	if got := EvaluateCodeStaleness(meta, 0, map[string]bool{"internal/biz/old_file.go": false}); got != "stale" {
		t.Fatalf("expected stale when all referenced files are false, got %q", got)
	}
	// Nil map means caller did not inspect file existence -> preserve status.
	if got := EvaluateCodeStaleness(meta, 0, nil); got != "passed" {
		t.Fatalf("expected passed when existingFiles is nil, got %q", got)
	}
}

func TestAuditFix_PruneSceneByActiveFacts_EmptyNonNilMapPrunesAll(t *testing.T) {
	sc := MemoryScene{
		Topic: "user_preferences",
		SummaryBullets: []SceneBullet{
			{Text: "Prefers dark mode", SourceFactID: "f1"},
			{Text: "Prefers Go", SourceFactID: "f2"},
		},
		SourceFactIDs: []string{"f1", "f2"},
	}
	// nil map skips pruning.
	if pruned := PruneSceneByActiveFacts(&sc, nil); pruned != 0 {
		t.Fatalf("nil activeFactIDs must skip pruning, got pruned=%d", pruned)
	}
	// Empty non-nil map means 0 active facts remain -> prune every fact-backed bullet.
	if pruned := PruneSceneByActiveFacts(&sc, map[string]struct{}{}); pruned != 2 {
		t.Fatalf("expected 2 bullets pruned on empty active set, got %d", pruned)
	}
	if len(sc.SourceFactIDs) != 0 {
		t.Fatalf("expected SourceFactIDs cleared, got %v", sc.SourceFactIDs)
	}
}

func TestAuditFix_ReflectiveRecall_ChineseCrossWordBigramDoesNotTriggerHop2(t *testing.T) {
	eval := HeuristicSufficiencyEvaluator{MinTopScore: 0.55}
	st := EvidenceGapState{
		Query: "生产环境数据库端口",
		Evidence: []ReflectiveEvidence{
			{
				ID:      "f1",
				Domain:  MemoryDomainText,
				Content: "生产环境的数据库使用 5436 端口",
				Score:   0.92,
			},
		},
	}
	verdict := eval.EvaluateSufficiency(context.Background(), st)
	if verdict.Action != ReflectiveActionAnswer {
		t.Fatalf("expected early stop on covered Chinese query, got action=%s followup=%q gaps=%v",
			verdict.Action, verdict.FollowupQuery, verdict.MissingGaps)
	}
}

func TestAuditFix_PredictionErrorGate_SkipsZeroSalientFillerWithoutPriorMemory(t *testing.T) {
	for _, filler := range []string{"好的", "ok", "谢谢吗", "嗯"} {
		dec := EvaluatePredictionErrorGate(filler, nil, 0.35)
		if dec.ShouldExtract {
			t.Fatalf("expected filler %q to be skipped even with nil prior memory, got %+v", filler, dec)
		}
	}
	// Real novel content with nil prior memory must still extract.
	dec := EvaluatePredictionErrorGate("我把主数据库切换到了 PostgreSQL 18", nil, 0.35)
	if !dec.ShouldExtract {
		t.Fatalf("expected substantive turn to extract, got %+v", dec)
	}
}

func TestAuditFix_CompositeRecall_TemporalAsOfFiltersAndAnnotatesSuperseded(t *testing.T) {
	oldRow, _ := json.Marshal(map[string]any{
		"id":          "f-old",
		"statement":   "User lived in Shanghai",
		"status":      "superseded",
		"valid_from":  "2025-01-01T00:00:00Z",
		"valid_until": "2026-06-01T00:00:00Z",
		"scores":      map[string]any{"total": 0.8},
	})
	futureRow, _ := json.Marshal(map[string]any{
		"id":         "f-new",
		"statement":  "User lives in Beijing",
		"status":     "active",
		"valid_from": "2026-06-01T00:00:00Z",
		"scores":     map[string]any{"total": 0.9},
	})
	asOf := time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)
	filtered := filterFactRowsAsOf([][]byte{oldRow, futureRow}, asOf)
	if len(filtered) != 1 {
		t.Fatalf("expected only fact valid as of 2026-03-15, got %d", len(filtered))
	}
	hit := compositeHitFromFactJSON(filtered[0])
	if !strings.Contains(hit.Line, "[historical, superseded 2026-06-01]") {
		t.Fatalf("expected superseded annotation in line, got %q", hit.Line)
	}
}

type auditFailEmbedder struct{}

func (auditFailEmbedder) Embed(_ context.Context, _ string) ([]float32, error) {
	return nil, errors.New("embed offline")
}

type auditStubL3Store struct{}

func (auditStubL3Store) RecallL3Facts(_ context.Context, _, _, _, _ string, _ []float32, _ int32, _ float64) ([][]byte, error) {
	return nil, nil
}

func TestAuditFix_MemoryL3RecallUsecase_NilLoggerDoesNotPanicOnEmbedError(t *testing.T) {
	uc := NewMemoryL3RecallUsecase(auditStubL3Store{}, nil, auditFailEmbedder{}, nil)
	if _, err := uc.RecallFacts(context.Background(), L3RecallQuery{Query: "test"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

type auditPatchEmbedder struct{}

func (auditPatchEmbedder) EmbedCrossModalText(_ context.Context, _ string) ([]float32, error) {
	return []float32{1, 0}, nil
}
func (auditPatchEmbedder) EmbedCrossModalImage(_ context.Context, _ []byte, _ string) ([]float32, error) {
	return []float32{1, 0}, nil
}
func (auditPatchEmbedder) CrossModalModelID() string { return "siglip2" }
func (auditPatchEmbedder) EmbedVisualPatches(_ context.Context, _ []byte, _ string) ([]string, error) {
	return []string{"1010"}, nil
}
func (auditPatchEmbedder) EmbedTextPatches(_ context.Context, _ string) ([]string, error) {
	return []string{"1010"}, nil
}

type auditPatchStore struct {
	called  int
	deleted []string
}

func (s *auditPatchStore) UpsertVisualPatches(_ context.Context, _, _, _, _ string, _ []VisualPatchRecord) error {
	return nil
}
func (s *auditPatchStore) ScoreFactsMaxSim(_ context.Context, _, _ string, _ []string, _ []string) (map[string]float64, error) {
	s.called++
	return map[string]float64{"f2": 0.4}, nil
}
func (s *auditPatchStore) DeleteVisualPatches(_ context.Context, factID string) error {
	s.deleted = append(s.deleted, factID)
	return nil
}

func TestAuditFix_CrossModalLateInteractionGateAndNeutralPrior(t *testing.T) {
	ps := &auditPatchStore{}
	uc := NewCrossModalRecallUsecase(auditPatchEmbedder{}, nil).
		WithVisualPatchStore(auditPatchEmbedder{}, ps).
		WithLateInteractionEnabled(false)

	hits := []MultimodalMemoryHit{
		{ID: "f1", FactKind: FactKindVisualObs, Statement: "top unpatched", Score: 0.9},
		{ID: "f2", FactKind: FactKindVisualObs, Statement: "second patched", Score: 0.5},
	}
	_, out, err := uc.SearchDualTrack(context.Background(), DualTrackVisualRecallRequest{
		UserID:      "u1",
		QueryText:   "diagram",
		CaptionHits: hits,
	})
	if err != nil {
		t.Fatalf("SearchDualTrack failed: %v", err)
	}
	if ps.called != 0 {
		t.Fatalf("expected MaxSim skipped when lateInteractionEnabled=false, called=%d", ps.called)
	}
	if len(out) != 2 || out[0].ID != "f1" {
		t.Fatalf("unexpected order: %+v", out)
	}

	// When enabled, top unpatched hit f1 (normRRF=1.0, neutral MS=0.5 -> 0.725)
	// must NOT be crushed below lower-ranked f2 (normRRF=0.0, MS=0.4 -> 0.22).
	uc.WithLateInteractionEnabled(true)
	_, out2, err := uc.SearchDualTrack(context.Background(), DualTrackVisualRecallRequest{
		UserID:      "u1",
		QueryText:   "diagram",
		CaptionHits: hits,
	})
	if err != nil {
		t.Fatalf("SearchDualTrack enabled failed: %v", err)
	}
	if ps.called != 1 || out2[0].ID != "f1" {
		t.Fatalf("expected f1 to remain rank-1 over weak patched f2, got %+v (called=%d)", out2, ps.called)
	}

	if err := uc.DeleteVisualFact(context.Background(), "f2"); err != nil {
		t.Fatalf("DeleteVisualFact: %v", err)
	}
	if len(ps.deleted) != 1 || ps.deleted[0] != "f2" {
		t.Fatalf("expected patch cascade deletion for f2, got %v", ps.deleted)
	}
}

type auditHashingCaptioner struct{}

func (auditHashingCaptioner) HashAttachment(_ context.Context, _ ConsolidateAttachment) string {
	return "ABCDEF123456"
}
func (auditHashingCaptioner) CaptionAttachment(_ context.Context, _ ConsolidateAttachment) (MediaCaptionResult, error) {
	return MediaCaptionResult{Caption: "Dashboard CPU 95%", Model: "vl", Version: 1}, nil
}

func TestAuditFix_MultimodalBridgePersistsComputedSHA256(t *testing.T) {
	bridge := NewMultimodalMemoryBridge(auditHashingCaptioner{}, nil)
	cands := bridge.BuildWriteCandidates(context.Background(), MultimodalIngestInput{
		UserID: "u1",
		Messages: []ConsolidateMessage{{
			Role: "user",
			Attachments: []ConsolidateAttachment{{
				ArtifactID: "art-1",
				MimeType:   "image/png",
				SHA256:     "", // omitted upstream
			}},
		}},
	})
	if len(cands) != 1 {
		t.Fatalf("expected 1 candidate, got %d", len(cands))
	}
	env := ParseFactMetadataEnvelope(cands[0].MetadataJSON)
	if len(env.Media) != 1 || env.Media[0].SHA256 != "abcdef123456" {
		t.Fatalf("expected computed sha256 persisted in metadata, got %+v", env.Media)
	}
}

type auditStubSceneStore struct {
	scenes []MemoryScene
}

func (s auditStubSceneStore) UpsertScene(_ context.Context, _, _, _, _ string, _ MemoryScene) error {
	return nil
}
func (s auditStubSceneStore) GetSceneByTopic(_ context.Context, _, _, _ string) (MemoryScene, bool, error) {
	return MemoryScene{}, false, nil
}
func (s auditStubSceneStore) ListScenes(_ context.Context, _, _ string, _ int) ([]MemoryScene, error) {
	return s.scenes, nil
}

type auditStubCompositeL3 struct{}

func (auditStubCompositeL3) RecallFacts(_ context.Context, _ L3RecallQuery) ([][]byte, error) {
	return nil, nil
}
func (auditStubCompositeL3) RecallFactsFused(_ context.Context, _ L3FusedRecallQuery) ([][]byte, error) {
	return nil, nil
}

type auditStubCompositeStore struct{}

func (auditStubCompositeStore) CompositeSearchMemories(_ context.Context, _, _, _, _ string, _ int32) ([]CompositeRecallStoreRow, error) {
	return nil, nil
}

func TestAuditFix_CompositeRecall_MemScenesSurfacesCuratedBullets(t *testing.T) {
	uc := NewMemoryCompositeRecallUsecase(auditStubCompositeStore{})
	uc.SetLayerRecallers(nil, auditStubCompositeL3{})
	uc.SetSceneStore(auditStubSceneStore{scenes: []MemoryScene{
		{
			Topic:  "engineering_experience",
			Domain: MemoryDomainCode,
			SummaryBullets: []SceneBullet{
				{Text: "pgvector HNSW index requires fixed vector dimensions", SourceFactID: "f-scene-1", Confidence: 0.9},
				{Text: "Old superseded note about pgvector", SourceFactID: "f-scene-old", Confidence: 0.5, Superseded: true},
			},
		},
	}})

	hits, err := uc.RecallComposite(context.Background(), CompositeRecallQuery{
		AgentID: "ag1",
		UserID:  "u1",
		Query:   "pgvector HNSW vector dimensions",
		Limit:   5,
	})
	if err != nil {
		t.Fatalf("RecallComposite failed: %v", err)
	}
	if len(hits) != 1 || hits[0].FactID != "f-scene-1" || !strings.Contains(hits[0].Line, "[scene:engineering_experience]") {
		t.Fatalf("expected 1 active MemScene hit, got %+v", hits)
	}
}

func TestAuditFix_CodeGraph_QualifiedFileSymbolAndTypedEdgeWeights(t *testing.T) {
	raw := []byte(`{
		"nodes": [
			{"id":"n1","label":"New","source_file":"internal/auth/service.go"},
			{"id":"n2","label":"ValidateToken","source_file":"internal/auth/token.go"},
			{"id":"n3","label":"AuthConfig","source_file":"internal/auth/config.go"},
			{"id":"n4","label":"New","source_file":"internal/billing/invoice.go"},
			{"id":"n5","label":"ChargeCard","source_file":"internal/billing/charge.go"}
		],
		"edges": [
			{"source":"n1","target":"n3","relation":"imports"},
			{"source":"n1","target":"n2","relation":"calls"},
			{"source":"n4","target":"n5","relation":"calls"}
		]
	}`)
	idx, err := ParseCodeGraphJSON(raw)
	if err != nil {
		t.Fatalf("ParseCodeGraphJSON: %v", err)
	}
	syms, files := idx.ExpandOneHopAffectedWithFiles([]string{"New"}, []string{"internal/auth/service.go"}, 5)
	if len(syms) != 2 {
		t.Fatalf("expected 2 auth neighbors (no billing collision), got syms=%v files=%v", syms, files)
	}
	// calls (1.0) must rank ahead of imports (0.65), and ChargeCard from billing must NOT appear.
	if syms[0] != "ValidateToken" || syms[1] != "AuthConfig" {
		t.Fatalf("expected [ValidateToken AuthConfig], got %v", syms)
	}
}
