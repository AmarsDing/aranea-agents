package biz

import (
	"context"
	"strings"
	"testing"
)

type stubCrossModalEmbedder struct{}

func (stubCrossModalEmbedder) EmbedCrossModalText(_ context.Context, _ string) ([]float32, error) {
	return []float32{0.6, 0.8}, nil
}

func (stubCrossModalEmbedder) EmbedCrossModalImage(_ context.Context, _ []byte, _ string) ([]float32, error) {
	return []float32{0.8, 0.6}, nil
}

func (stubCrossModalEmbedder) CrossModalModelID() string { return "siglip2-stub" }

type stubCrossModalStore struct {
	upserted []string
	hits     []CrossModalVectorHit
}

func (s *stubCrossModalStore) UpsertVisualVector(_ context.Context, factID, _, _, _, _ string, _ []float32) error {
	s.upserted = append(s.upserted, factID)
	return nil
}

func (s *stubCrossModalStore) SearchVisualVectors(_ context.Context, _, _ string, _ []float32, _ int) ([]CrossModalVectorHit, error) {
	return s.hits, nil
}

func TestCrossModalRecallUsecase_IndexAndDualTrackRRF(t *testing.T) {
	store := &stubCrossModalStore{
		hits: []CrossModalVectorHit{
			{FactID: "f-img-1", ArtifactID: "art-1", Statement: "[chart.png] Q4 revenue bar chart", Score: 0.91},
			{FactID: "f-img-2", ArtifactID: "art-2", Statement: "[err.png] Red 502 error toast", Score: 0.78},
		},
	}
	uc := NewCrossModalRecallUsecase(stubCrossModalEmbedder{}, store)

	if err := uc.IndexVisualFact(context.Background(), "f-img-1", "u-1", "ag-1", "art-1", "Q4 chart", []byte{1, 2, 3}, "image/png"); err != nil {
		t.Fatalf("IndexVisualFact: %v", err)
	}
	if len(store.upserted) != 1 || store.upserted[0] != "f-img-1" {
		t.Fatalf("unexpected upserted: %v", store.upserted)
	}

	// f-img-2 appears in BOTH caption track and cross-modal vector tracks -> boosted by RRF.
	cue, fused, err := uc.SearchDualTrack(context.Background(), DualTrackVisualRecallRequest{
		UserID:         "u-1",
		AgentID:        "ag-1",
		QueryText:      "red 502 error banner",
		QueryImage:     []byte{9, 8, 7},
		QueryImageMime: "image/png",
		CaptionHits: []MultimodalMemoryHit{
			{
				ID:           "f-img-2",
				FactKind:     FactKindVisualObs,
				Statement:    "[err.png] Red 502 error toast",
				MetadataJSON: `{"media":[{"artifact_id":"art-2","type":"image","index":0}]}`,
			},
		},
		SupportsVision: true,
		TopK:           5,
		MaxImages:      2,
	})
	if err != nil {
		t.Fatalf("SearchDualTrack: %v", err)
	}
	if len(fused) != 2 {
		t.Fatalf("want 2 deduplicated hits, got %d", len(fused))
	}
	if fused[0].ID != "f-img-2" {
		t.Fatalf("multi-track corroborated hit f-img-2 should rank first, got %q", fused[0].ID)
	}
	if len(cue.ArtifactIDs) != 2 || cue.ArtifactIDs[0] != "art-2" {
		t.Fatalf("vision model should receive ranked ArtifactIDs starting with art-2, got %v", cue.ArtifactIDs)
	}
	if !strings.Contains(cue.TextCue, "<multimodal_memory>") {
		t.Fatalf("missing multimodal_memory block: %q", cue.TextCue)
	}
}
