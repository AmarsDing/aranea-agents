package memoryexplore

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"aranea-agents/internal/biz"

	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

type fakeL3Recall struct {
	rows [][]byte
}

func (f fakeL3Recall) RecallFacts(_ context.Context, _ biz.L3RecallQuery) ([][]byte, error) {
	return f.rows, nil
}
func (f fakeL3Recall) RecallFactsFused(_ context.Context, _ biz.L3FusedRecallQuery) ([][]byte, error) {
	return f.rows, nil
}

type fakeSceneStore struct {
	scenes []biz.MemoryScene
}

func (f fakeSceneStore) UpsertScene(_ context.Context, _, _, _, _ string, _ biz.MemoryScene) error {
	return nil
}
func (f fakeSceneStore) GetSceneByTopic(_ context.Context, _, _, topic string) (biz.MemoryScene, bool, error) {
	for _, sc := range f.scenes {
		if sc.Topic == topic {
			return sc, true, nil
		}
	}
	return biz.MemoryScene{}, false, nil
}
func (f fakeSceneStore) ListScenes(_ context.Context, _, _ string, _ int) ([]biz.MemoryScene, error) {
	return f.scenes, nil
}

type fakeTraverser struct {
	trav *biz.MemoryGraphTraversal
}

func (f fakeTraverser) GraphTraverseCTE(_ context.Context, _ string, _, _ int) (*biz.MemoryGraphTraversal, error) {
	return f.trav, nil
}

type fakeBridge struct {
	links map[string][]string
}

func (f fakeBridge) LinkEntityFact(_ context.Context, _, _, _ string) error { return nil }
func (f fakeBridge) ListFactIDsByEntityIDs(_ context.Context, _ []string, _ int) (map[string][]string, error) {
	return f.links, nil
}

type fakeFactReader struct {
	rows [][]byte
}

func (f fakeFactReader) GetFactRowsByIDs(_ context.Context, _ []string) ([][]byte, error) {
	return f.rows, nil
}

func findTool(t *testing.T, ts *ToolSet, name string) trpctool.CallableTool {
	t.Helper()
	for _, tl := range ts.Tools(context.Background()) {
		if tl.Declaration().Name == name {
			return tl.(trpctool.CallableTool)
		}
	}
	t.Fatalf("tool %s not found", name)
	return nil
}

func TestMemoryExploreToolSet_AllFourTools(t *testing.T) {
	f1, _ := json.Marshal(map[string]any{"id": "f1", "fact_kind": "preference", "statement": "Prefers dark mode", "valid_from": "2026-10-01T00:00:00Z", "updated_at": "2026-10-01T00:00:00Z", "score": 0.9})
	f2, _ := json.Marshal(map[string]any{"id": "f2", "fact_kind": "preference", "statement": "Prefers light mode", "status": "superseded", "valid_from": "2025-01-01T00:00:00Z", "valid_until": "2025-12-31T23:59:59Z", "updated_at": "2025-01-01T00:00:00Z", "score": 0.8})
	codeRow, _ := json.Marshal(map[string]any{
		"id":               "f-code-1",
		"fact_kind":        biz.FactKindCodeFix,
		"statement":        "Fixed pgvector HNSW dim mismatch",
		"details_markdown": "## Root Cause\nDimension 768 vs 1024",
		"confidence":       0.92,
		"metadata_json":    `{"trust_tier":"verified_exec","code":{"repo":"aranea-agents","commit_sha":"deadbeef"}}`,
	})
	ts := NewToolSet(Dependencies{
		L3Recall: fakeL3Recall{rows: [][]byte{f1, f2}},
		SceneStore: fakeSceneStore{scenes: []biz.MemoryScene{
			{
				SceneID:        "sc-1",
				Topic:          "user_preferences",
				Domain:         biz.MemoryDomainText,
				SummaryBullets: []biz.SceneBullet{{Text: "Dark mode & concise responses", SourceFactID: "f1"}},
				SourceFactIDs:  []string{"f1"},
				UpdatedAt:      time.Now().UTC(),
			},
		}},
		L4Traverser: fakeTraverser{trav: &biz.MemoryGraphTraversal{
			Nodes: []biz.MemoryGraphNode{
				{ID: "e1", Name: "Alice", EntityType: "person"},
				{ID: "e2", Name: "Aranea", EntityType: "project"},
			},
			Edges: []biz.MemoryGraphEdge{
				{SourceID: "e1", TargetID: "e2", RelationType: "works_on", Weight: 0.9},
			},
		}},
		EntityBridge: fakeBridge{links: map[string][]string{"e2": {"f-code-1"}}},
		FactReader:   fakeFactReader{rows: [][]byte{codeRow}},
		DefaultAgent: "ag1",
		DefaultUser:  "u1",
	})

	// 1. memory_timeline filters by valid_from.
	res1, err := findTool(t, ts, "memory_timeline").Call(context.Background(), []byte(`{"query":"theme","valid_from":"2026-01-01"}`))
	if err != nil {
		t.Fatalf("memory_timeline failed: %v", err)
	}
	m1 := res1.(map[string]any)
	if m1["ok"] != true || m1["count"] != 1 {
		t.Fatalf("expected 1 fact after 2026-01-01, got %+v", m1)
	}

	// 2. memory_scene_read loads topic.
	res2, err := findTool(t, ts, "memory_scene_read").Call(context.Background(), []byte(`{"topic":"user_preferences"}`))
	if err != nil {
		t.Fatalf("memory_scene_read failed: %v", err)
	}
	m2 := res2.(map[string]any)
	if m2["ok"] != true || m2["topic"] != "user_preferences" {
		t.Fatalf("unexpected scene read result: %+v", m2)
	}

	// 3. memory_graph_hop runs HippoRAG 2 PPR and returns linked facts.
	res3, err := findTool(t, ts, "memory_graph_hop").Call(context.Background(), []byte(`{"seed_entity_ids":["e1"],"max_hops":2}`))
	if err != nil {
		t.Fatalf("memory_graph_hop failed: %v", err)
	}
	m3 := res3.(map[string]any)
	if m3["ok"] != true || len(m3["linked_facts"].([]map[string]any)) == 0 {
		t.Fatalf("expected linked facts from PPR, got %+v", m3)
	}

	// 4. coding_memory_inspect returns full markdown details + trust_tier.
	res4, err := findTool(t, ts, "coding_memory_inspect").Call(context.Background(), []byte(`{"fact_ids":["f-code-1"]}`))
	if err != nil {
		t.Fatalf("coding_memory_inspect failed: %v", err)
	}
	m4 := res4.(map[string]any)
	if m4["ok"] != true || m4["count"] != 1 {
		t.Fatalf("unexpected inspect result: %+v", m4)
	}
}

func TestMemoryExploreToolSet_ReviewFixes_TimelineInterval_PIIGate_MetricCompare(t *testing.T) {
	// 1. P1-4: Active fact created in 2025 (valid_until="") must STILL match 2026 window;
	// superseded fact ended in 2025-06-01 must be excluded.
	activeOld, _ := json.Marshal(map[string]any{
		"id": "f-active-2025", "fact_kind": "preference", "statement": "Still active preference",
		"valid_from": "2025-01-01T00:00:00Z", "valid_until": "", "status": "active",
	})
	endedOld, _ := json.Marshal(map[string]any{
		"id": "f-ended-2025", "fact_kind": "preference", "statement": "Old superseded preference",
		"valid_from": "2025-01-01T00:00:00Z", "valid_until": "2025-06-01T00:00:00Z", "status": "superseded",
	})
	// 2. P0-2: User-scope PII fact must be blocked by coding_memory_inspect.
	piiUserRow, _ := json.Marshal(map[string]any{
		"id": "f-pii", "fact_kind": "profile", "statement": "SSN 123-45-6789",
		"scope_type": "user", "scope_id": "u1", "user_id": "u1", "pii_flag": true,
	})
	safeCodeRow, _ := json.Marshal(map[string]any{
		"id": "f-safe", "fact_kind": biz.FactKindCodeFix, "statement": "Safe fix",
		"scope_type": "agent", "scope_id": "ag1", "pii_flag": false,
	})
	// 3. P2-8c: ADAMM metric comparison across two timestamps.
	mRow1, _ := json.Marshal(map[string]any{
		"id": "m1", "statement": "CPU Usage: 40%", "valid_from": "2026-11-20T10:00:00Z",
	})
	mRow2, _ := json.Marshal(map[string]any{
		"id": "m2", "statement": "CPU Usage: 60%", "valid_from": "2026-12-01T10:00:00Z",
	})

	tsTimeline := NewToolSet(Dependencies{
		L3Recall:     fakeL3Recall{rows: [][]byte{activeOld, endedOld}},
		FactReader:   fakeFactReader{rows: [][]byte{piiUserRow, safeCodeRow}},
		DefaultAgent: "ag1",
		DefaultUser:  "u1",
	})
	resT, err := findTool(t, tsTimeline, "memory_timeline").Call(context.Background(), []byte(`{"query":"preference","valid_from":"2026-01-01"}`))
	if err != nil {
		t.Fatalf("memory_timeline failed: %v", err)
	}
	mt := resT.(map[string]any)
	if mt["count"] != 1 {
		t.Fatalf("expected active 2025 fact retained and ended 2025 fact excluded, got %+v", mt)
	}
	facts := mt["facts"].([]map[string]any)
	if facts[0]["id"] != "f-active-2025" {
		t.Fatalf("expected f-active-2025, got %+v", facts)
	}

	resI, err := findTool(t, tsTimeline, "coding_memory_inspect").Call(context.Background(), []byte(`{"fact_ids":["f-pii","f-safe"]}`))
	if err != nil {
		t.Fatalf("coding_memory_inspect failed: %v", err)
	}
	mi := resI.(map[string]any)
	if mi["count"] != 1 {
		t.Fatalf("expected user-scope PII fact blocked and only f-safe returned, got %+v", mi)
	}

	tsMetric := NewToolSet(Dependencies{
		L3Recall:     fakeL3Recall{rows: [][]byte{mRow1, mRow2}},
		DefaultAgent: "ag1",
		DefaultUser:  "u1",
	})
	resM, err := findTool(t, tsMetric, "memory_metric_compare").Call(context.Background(), []byte(`{"query":"CPU","metric":"cpu"}`))
	if err != nil {
		t.Fatalf("memory_metric_compare failed: %v", err)
	}
	mm := resM.(map[string]any)
	if mm["ok"] != true || mm["delta_count"] != 1 {
		t.Fatalf("expected 1 CPU delta, got %+v", mm)
	}

	// 4. Pass 1 fix: memory_graph_hop filters linked_facts through FactReader
	// (blocking foreign-user and user-scope PII facts).
	foreignFact, _ := json.Marshal(map[string]any{
		"id": "f-other-user", "statement": "Other user secret",
		"scope_type": "user", "scope_id": "u2", "user_id": "u2",
	})
	tsHop := NewToolSet(Dependencies{
		L4Traverser: fakeTraverser{trav: &biz.MemoryGraphTraversal{
			Nodes: []biz.MemoryGraphNode{
				{ID: "e1", Name: "Alice", EntityType: "person"},
				{ID: "e2", Name: "Aranea", EntityType: "project"},
			},
			Edges: []biz.MemoryGraphEdge{{SourceID: "e1", TargetID: "e2", RelationType: "works_on", Weight: 0.9}},
		}},
		EntityBridge: fakeBridge{links: map[string][]string{"e2": {"f-safe", "f-pii", "f-other-user"}}},
		FactReader:   fakeFactReader{rows: [][]byte{safeCodeRow, piiUserRow, foreignFact}},
		DefaultAgent: "ag1",
		DefaultUser:  "u1",
	})
	resHop, err := findTool(t, tsHop, "memory_graph_hop").Call(context.Background(), []byte(`{"seed_entity_ids":["e1"],"max_hops":2}`))
	if err != nil {
		t.Fatalf("memory_graph_hop failed: %v", err)
	}
	mh := resHop.(map[string]any)
	lf := mh["linked_facts"].([]map[string]any)
	if len(lf) != 1 || lf[0]["fact_id"] != "f-safe" {
		t.Fatalf("expected only f-safe in linked_facts after isolation+PII filter, got %+v", lf)
	}
}
