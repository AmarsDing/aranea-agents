package data

import (
	"context"
	"os"
	"testing"
	"time"

	"aranea-agents/internal/biz"
)

func TestFactSlotLookup_ActiveFactsInScopeNewestFirst(t *testing.T) {
	if os.Getenv("ARANEA_TEST_PG_DSN") == "" {
		t.Skip("ARANEA_TEST_PG_DSN not set (run infra/Use-SharedTestPg.ps1 -Database aranea_test)")
	}
	d := newTestDataPG(t)
	ctx := context.Background()
	w := NewL3FactWriterAdapter(d, nil)
	put := func(id, stmt, slot, user, validFrom, status string) {
		t.Helper()
		meta := ""
		if slot != "" {
			meta = biz.MergeFactMetadataJSON("", biz.FactMetadataEnvelope{SlotKey: slot})
		}
		now := time.Now().UTC().Format(time.RFC3339Nano)
		if _, err := w.UpsertFactRow(ctx, biz.FactUpsert{
			ID: id, ScopeType: "user", ScopeID: user, UserID: user, AgentID: "ag1",
			Statement: stmt, Fingerprint: id, FactKind: "profile", Confidence: 0.9, Importance: 0.6,
			Status: status, MetadataJSON: meta, ValidFrom: validFrom, CreatedAt: now, UpdatedAt: now,
			SourceKind: "auto_memory",
		}); err != nil {
			t.Fatalf("upsert %s: %v", id, err)
		}
	}
	put("f-hz", "用户住在杭州", "home_city", "u1", "2026-11-01T00:00:00Z", "active")
	put("f-sh", "用户住在上海", "home_city", "u1", "2026-12-01T00:00:00Z", "active")
	put("f-other-slot", "用户在 Acme 工作", "employer", "u1", "2026-12-01T00:00:00Z", "active")
	put("f-other-user", "用户住在北京", "home_city", "u2", "2026-12-02T00:00:00Z", "active")
	// A slot key that differs only by an underscore wildcard must not match.
	put("f-wild", "用户住在广州", "homexcity", "u1", "2026-12-03T00:00:00Z", "active")

	rows, err := NewFactSlotLookup(d).ListActiveFactsBySlot(ctx, "user", "u1", "u1", "home_city", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].FactID != "f-sh" || rows[1].FactID != "f-hz" {
		t.Fatalf("want [f-sh f-hz] newest first, got %+v", rows)
	}
	if rows[0].Statement != "用户住在上海" {
		t.Fatalf("statement not loaded: %+v", rows[0])
	}
}

func TestMultimodalExactMatcher_FindsByContentHash(t *testing.T) {
	if os.Getenv("ARANEA_TEST_PG_DSN") == "" {
		t.Skip("ARANEA_TEST_PG_DSN not set")
	}
	d := newTestDataPG(t)
	ctx := context.Background()
	w := NewL3FactWriterAdapter(d, nil)
	sha := "0f343b0931126a20f133d67c2b018a3b5d2b8f8b2e8f6b6b1c6f0e5d4c3b2a19"
	meta := biz.MergeFactMetadataJSON("", biz.FactMetadataEnvelope{Media: []biz.MediaAttachmentMeta{{ArtifactID: "art-1", Type: "image", SHA256: sha}}})
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, u := range []string{"u1", "u2"} {
		if _, err := w.UpsertFactRow(ctx, biz.FactUpsert{
			ID: "img-" + u, ScopeType: "user", ScopeID: u, UserID: u, AgentID: "ag1",
			Statement: "机房布线图", Fingerprint: "img-" + u, FactKind: biz.FactKindVisualObs, Confidence: 0.9,
			Status: "active", MetadataJSON: meta, ValidFrom: now, CreatedAt: now, UpdatedAt: now, SourceKind: "multimodal_bridge",
		}); err != nil {
			t.Fatal(err)
		}
	}
	m := NewMultimodalExactMatcher(d)
	hits, err := m.FindFactsByMediaSHA(ctx, "u1", sha, 3)
	if err != nil || len(hits) != 1 || hits[0].ID != "img-u1" {
		t.Fatalf("want only u1's image, got %+v %v", hits, err)
	}
	if hits, _ := m.FindFactsByMediaSHA(ctx, "u1", "not-a-hash", 3); hits != nil {
		t.Fatal("malformed hash must match nothing")
	}
}
