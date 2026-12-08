package data

import (
	"testing"

	"aranea-agents/internal/biz"
)

func TestEvalEvidenceUnits_MergesMediaAcrossAtomsAndDedupsBySHA(t *testing.T) {
	rawA := []byte(`{"id":"f1","source_message_id":"m-1"}`)
	rawB := []byte(`{"id":"f2","source_message_id":"m-1"}`)
	rawC := []byte(`{"id":"f3","source_message_id":"m-1"}`)

	items := []evalCollectedItem{
		{
			item:      biz.EvalMemoryItem{ID: "f1", Content: "first text atom", Score: 0.8},
			raw:       rawA,
			sess:      "s1",
			atomIndex: 0,
		},
		{
			item: biz.EvalMemoryItem{
				ID:      "f2",
				Content: "second atom with image",
				Score:   0.9,
				Media: []biz.EvalContentPart{{
					Type:   "image_url",
					Index:  1,
					Mime:   "image/png",
					Bytes:  100,
					SHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
				}},
			},
			raw:       rawB,
			sess:      "s1",
			atomIndex: 1,
			hasMedia:  true,
		},
		{
			item: biz.EvalMemoryItem{
				ID:      "f3",
				Content: "third atom with duplicate sha and second image",
				Score:   0.7,
				Media: []biz.EvalContentPart{
					{
						Type:   "image_url",
						Index:  1,
						Mime:   "image/png",
						Bytes:  100,
						SHA256: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
					},
					{
						Type:   "image_url",
						Index:  2,
						Mime:   "image/jpeg",
						Bytes:  200,
						SHA256: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
					},
				},
			},
			raw:       rawC,
			sess:      "s1",
			atomIndex: 2,
			hasMedia:  true,
		},
	}

	merged := evalEvidenceUnits(items, biz.EvalQueryAnalysis{Aggregate: true})
	if len(merged) != 1 {
		t.Fatalf("expected 1 merged evidence unit, got %d", len(merged))
	}
	if !merged[0].hasMedia {
		t.Fatalf("expected merged unit to preserve hasMedia=true")
	}
	if len(merged[0].item.Media) != 2 {
		t.Fatalf("expected 2 deduplicated media parts from non-first atoms, got %+v", merged[0].item.Media)
	}
}
