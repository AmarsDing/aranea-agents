package biz

import (
	"context"
	"strings"
	"testing"

	"aranea-agents/pkg/loggateway"
)

type fakeSlotLookup struct {
	rows  map[string][]FactSlotRow
	calls []string
}

func (f *fakeSlotLookup) ListActiveFactsBySlot(_ context.Context, _, _, _, slot string, _ int) ([]FactSlotRow, error) {
	f.calls = append(f.calls, slot)
	return f.rows[slot], nil
}

func TestNormalizeAndResolveFactSlotKey(t *testing.T) {
	if got := NormalizeFactSlotKey("  Home City "); got != "home_city" {
		t.Fatalf("got %q", got)
	}
	if got := NormalizeFactSlotKey(`project:"Apollo" budget%`); got != "project:apollo_budget" {
		t.Fatalf("unsafe characters must be stripped, got %q", got)
	}
	if got := ResolveFactSlotKey("用户住在杭州", "home_city", "profile"); got != "home_city" {
		t.Fatalf("extractor slot must win, got %q", got)
	}
	if got := ResolveFactSlotKey("如果用户搬到上海就换工作", "home_city", "profile"); got != "" {
		t.Fatalf("hypothetical statements never occupy a slot, got %q", got)
	}
	if got := ResolveFactSlotKey("修复了 pgvector", "repo_fix", FactKindCodeFix); got != "" {
		t.Fatalf("code facts never occupy a global slot, got %q", got)
	}
}

func TestFactWritePipeline_SlotSupersedesRegardlessOfSimilarity(t *testing.T) {
	writer := &fakeFactWriter{}
	pending := &fakePendingStore{}
	slots := &fakeSlotLookup{rows: map[string][]FactSlotRow{
		"home_city": {{FactID: "f-old", Statement: "用户住在杭州", MetadataJSON: `{"slot_key":"home_city"}`}},
	}}
	p := NewFactWritePipeline(FactWritePipelineDeps{
		// No neighbor above the contested band: similarity alone would ADD and
		// leave both cities active.
		Searcher:   &fakeNeighborSearcher{},
		Embedder:   &fakeEmbedder{},
		Reader:     &fakeFactRowReader{},
		Writer:     writer,
		Pending:    pending,
		SlotLookup: slots,
		LG:         loggateway.NewNoop(),
	})
	c := pipelineCandidate("用户搬到了上海")
	c.FactKind = "profile"
	c.MetadataJSON = `{"slot_key":"home_city"}`
	res := p.Apply(context.Background(), []FactWriteCandidate{c})
	if len(slots.calls) == 0 {
		t.Fatal("slot lookup must run")
	}
	// UPDATE goes through the existing R3 approval gate (withheld, not lost).
	if res.Pended != 1 || res.Added != 0 {
		t.Fatalf("slot change must become a pended update, got %+v", res)
	}
	if len(pending.recs) != 1 || pending.recs[0].Verdict != MemoryFactPendingVerdictUpdate || pending.recs[0].FactKey != "f-old" ||
		pending.recs[0].PriorBody != "用户住在杭州" {
		t.Fatalf("pending rec mismatch: %+v", pending.recs)
	}
	if !strings.Contains(pending.recs[0].PayloadJSON, "home_city") {
		t.Fatalf("withheld candidate must carry its slot for replay: %s", pending.recs[0].PayloadJSON)
	}
}

func TestFactWritePipeline_SlotSameValueIsNoop(t *testing.T) {
	writer := &fakeFactWriter{}
	slots := &fakeSlotLookup{rows: map[string][]FactSlotRow{
		"home_city": {{FactID: "f-old", Statement: "用户住在上海。"}},
	}}
	p := NewFactWritePipeline(FactWritePipelineDeps{Writer: writer, SlotLookup: slots, LG: loggateway.NewNoop()})
	c := pipelineCandidate("用户住在上海")
	c.FactKind = "profile"
	c.MetadataJSON = `{"slot_key":"home_city"}`
	res := p.Apply(context.Background(), []FactWriteCandidate{c})
	if res.Merged != 1 || len(writer.upserts) != 0 {
		t.Fatalf("same value in the same slot must merge, got %+v", res)
	}
}

func TestFactWritePipeline_EmptySlotAddsAndRecordsSlot(t *testing.T) {
	writer := &fakeFactWriter{}
	slots := &fakeSlotLookup{rows: map[string][]FactSlotRow{}}
	p := NewFactWritePipeline(FactWritePipelineDeps{Writer: writer, SlotLookup: slots, LG: loggateway.NewNoop()})
	c := pipelineCandidate("用户住在上海")
	c.FactKind = "profile"
	c.MetadataJSON = `{"slot_key":"home_city"}`
	res := p.Apply(context.Background(), []FactWriteCandidate{c})
	if res.Added != 1 || len(writer.upserts) != 1 {
		t.Fatalf("empty slot must add, got %+v", res)
	}
	if !strings.Contains(writer.upserts[0].MetadataJSON, `"slot_key":"home_city"`) {
		t.Fatalf("written row must record its slot: %s", writer.upserts[0].MetadataJSON)
	}
}

func TestHasRetractionCue(t *testing.T) {
	for s, want := range map[string]bool{
		"用户已经不在 Acme 工作了":                  true,
		"The user no longer drinks coffee": true,
		"用户现在改喝茶":                          false,
		"The user now prefers tea":         false,
	} {
		if got := HasRetractionCue(s); got != want {
			t.Errorf("HasRetractionCue(%q) = %v, want %v", s, got, want)
		}
	}
}
