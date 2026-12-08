package biz

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
)

type stubCaptioner struct {
	calls atomic.Int32
	fn    func(att ConsolidateAttachment) (MediaCaptionResult, error)
}

func (s *stubCaptioner) CaptionAttachment(_ context.Context, att ConsolidateAttachment) (MediaCaptionResult, error) {
	s.calls.Add(1)
	return s.fn(att)
}

type memCaptionCacheStub struct {
	store map[string]MediaCaptionResult
}

func (c *memCaptionCacheStub) GetMediaCaption(_ context.Context, sha string) (MediaCaptionResult, bool, error) {
	v, ok := c.store[sha]
	return v, ok, nil
}

func (c *memCaptionCacheStub) PutMediaCaption(_ context.Context, sha string, res MediaCaptionResult) error {
	c.store[sha] = res
	return nil
}

func TestMultimodalMemoryBridge_PerImageAlignmentAndSHA256Dedup(t *testing.T) {
	capStub := &stubCaptioner{
		fn: func(att ConsolidateAttachment) (MediaCaptionResult, error) {
			return MediaCaptionResult{
				Caption: "Screenshot of dashboard error",
				OCRText: "HTTP 502 Bad Gateway",
				Model:   "gpt-4o-mini",
				Version: 1,
			}, nil
		},
	}
	cache := &memCaptionCacheStub{store: map[string]MediaCaptionResult{}}
	bridge := NewMultimodalMemoryBridge(capStub, cache)

	in := MultimodalIngestInput{
		UserID:          "u-1",
		AgentID:         "ag-1",
		SourceSessionID: "sess-1",
		Messages: []ConsolidateMessage{{
			Role:      "user",
			MessageID: "m-1",
			Attachments: []ConsolidateAttachment{
				{ArtifactID: "art-1", Name: "err1.png", MimeType: "image/png", SHA256: "abc123", ByteSize: 1024},
				{ArtifactID: "art-2", Name: "err1-copy.png", MimeType: "image/png", SHA256: "abc123", ByteSize: 1024},
				{ArtifactID: "art-3", Name: "spec.pdf", MimeType: "application/pdf", SHA256: "def456", Caption: "Architecture diagram"},
			},
		}},
	}

	cands := bridge.BuildWriteCandidates(context.Background(), in)
	if len(cands) != 3 {
		t.Fatalf("want 3 independent aligned candidates, got %d", len(cands))
	}
	if got := capStub.calls.Load(); got != 1 {
		t.Fatalf("SHA-256 dedup failed: captioner called %d times, want 1", got)
	}
	// Each candidate carries ONLY its own media entry (per-atom alignment).
	env0 := ParseFactMetadataEnvelope(cands[0].MetadataJSON)
	if len(env0.Media) != 1 || env0.Media[0].ArtifactID != "art-1" || env0.Media[0].Index != 0 {
		t.Fatalf("unexpected media alignment on cand[0]: %+v", env0.Media)
	}
	if cands[2].FactKind != FactKindMediaTranscript || cands[2].Modality != MemoryModalityDocument {
		t.Fatalf("pdf kind/modality = %q/%q", cands[2].FactKind, cands[2].Modality)
	}
	for _, c := range cands {
		if d := GateFactWriteCandidate(c); d.DropReason != "" {
			t.Fatalf("multimodal candidate rejected by gate: %s", d.DropReason)
		}
	}
}

func TestMultimodalMemoryBridge_SoftDegradeAndDualTrackCue(t *testing.T) {
	failCap := &stubCaptioner{
		fn: func(_ ConsolidateAttachment) (MediaCaptionResult, error) {
			return MediaCaptionResult{}, errors.New("vlm timeout")
		},
	}
	bridge := NewMultimodalMemoryBridge(failCap, nil)
	cands := bridge.BuildWriteCandidates(context.Background(), MultimodalIngestInput{
		UserID: "u-1",
		Messages: []ConsolidateMessage{{
			Role:        "user",
			Attachments: []ConsolidateAttachment{{ArtifactID: "art-x", MimeType: "image/jpeg", SHA256: "deadbeef"}},
		}},
	})
	if len(cands) != 0 {
		t.Fatalf("failed caption must degrade softly to 0 candidates, got %d", len(cands))
	}

	hits := []MultimodalMemoryHit{
		{
			ID:           "h1",
			FactKind:     FactKindVisualObs,
			Statement:    "[ui.png] Red error banner showing 502",
			MetadataJSON: `{"modality":"image","domain":"multimodal","media":[{"artifact_id":"art-1","type":"image","mime":"image/png","index":0}]}`,
		},
		{
			ID:           "h2",
			FactKind:     FactKindMediaTranscript,
			Statement:    "[report.pdf] Q4 revenue summary",
			MetadataJSON: `{"modality":"document","domain":"multimodal","media":[{"artifact_id":"art-2","type":"document","mime":"application/pdf","index":0}]}`,
		},
	}

	textOnly := bridge.FormatMultimodalMemoryCue(hits, false, 2, 2000)
	if len(textOnly.ArtifactIDs) != 0 {
		t.Fatalf("non-vision model must not receive image artifacts: %v", textOnly.ArtifactIDs)
	}
	if !strings.Contains(textOnly.TextCue, "Red error banner") {
		t.Fatalf("missing caption text: %q", textOnly.TextCue)
	}

	visionCue := bridge.FormatMultimodalMemoryCue(hits, true, 2, 2000)
	if len(visionCue.ArtifactIDs) != 1 || visionCue.ArtifactIDs[0] != "art-1" {
		t.Fatalf("vision model should receive only image artifact art-1, got %v", visionCue.ArtifactIDs)
	}
}
