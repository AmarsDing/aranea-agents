package memoryexplore

import (
	"context"
	"encoding/json"
	"testing"

	"aranea-agents/internal/biz"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	trpcsession "trpc.group/trpc-go/trpc-agent-go/session"
)

type spyL3Recall struct {
	lastQuery biz.L3RecallQuery
	rows      [][]byte
}

func (s *spyL3Recall) RecallFacts(_ context.Context, q biz.L3RecallQuery) ([][]byte, error) {
	s.lastQuery = q
	return s.rows, nil
}
func (s *spyL3Recall) RecallFactsFused(_ context.Context, _ biz.L3FusedRecallQuery) ([][]byte, error) {
	return s.rows, nil
}

type fakeL4EntityStore struct {
	biz.L4EntityStore
	rows [][]byte
}

func (f fakeL4EntityStore) ListEntityRows(_ context.Context, _, _, _, _, _, _, _ string, _, _ int32) ([][]byte, int32, error) {
	return f.rows, int32(len(f.rows)), nil
}

func TestAuditFix_CodingMemoryInspect_EnforcesInvocationUserIsolation(t *testing.T) {
	ownRow, _ := json.Marshal(map[string]any{
		"id": "f-own", "scope_type": "user", "scope_id": "u-alice", "user_id": "u-alice",
		"fact_kind": biz.FactKindCodeFix, "statement": "Alice fix",
	})
	victimRow, _ := json.Marshal(map[string]any{
		"id": "f-victim", "scope_type": "user", "scope_id": "u-bob", "user_id": "u-bob",
		"fact_kind": biz.FactKindCodeFix, "statement": "Bob secret fix",
	})
	// Production shard_plan leaves DefaultUser == ""!
	ts := NewToolSet(Dependencies{
		FactReader:   fakeFactReader{rows: [][]byte{ownRow, victimRow}},
		DefaultAgent: "ag1",
		DefaultUser:  "",
	})
	inv := trpcagent.NewInvocation()
	inv.Session = &trpcsession.Session{ID: "s1", AppName: "ag1", UserID: "u-alice"}
	ctx := trpcagent.NewInvocationContext(context.Background(), inv)

	res, err := findTool(t, ts, "coding_memory_inspect").Call(ctx, []byte(`{"fact_ids":["f-own","f-victim"]}`))
	if err != nil {
		t.Fatalf("call failed: %v", err)
	}
	m := res.(map[string]any)
	if m["count"] != 1 {
		t.Fatalf("expected only Alice's own fact, got %+v", m)
	}
	items := m["items"].([]map[string]any)
	if items[0]["id"] != "f-own" {
		t.Fatalf("leaked victim fact: %+v", items)
	}
}

func TestAuditFix_MemoryGraphHop_BlocksUnownedSeedEntityID(t *testing.T) {
	ownedEnt, _ := json.Marshal(map[string]any{"id": "e-owned", "name": "Alice"})
	ts := NewToolSet(Dependencies{
		L4EntityStore: fakeL4EntityStore{rows: [][]byte{ownedEnt}},
		L4Traverser: fakeTraverser{trav: &biz.MemoryGraphTraversal{
			Nodes: []biz.MemoryGraphNode{{ID: "e-foreign", Name: "Secret"}},
		}},
		DefaultAgent: "ag1",
		DefaultUser:  "u-alice",
	})
	res, err := findTool(t, ts, "memory_graph_hop").Call(context.Background(), []byte(`{"seed_entity_ids":["e-foreign"]}`))
	if err != nil {
		t.Fatalf("call failed: %v", err)
	}
	m := res.(map[string]any)
	if m["ok"] != false {
		t.Fatalf("expected unowned seed_entity_id to be rejected, got %+v", m)
	}
}

func TestAuditFix_MemoryTimeline_IncludesSupersededAndReadsNestedScore(t *testing.T) {
	row, _ := json.Marshal(map[string]any{
		"id":          "f-hist",
		"fact_kind":   "preference",
		"statement":   "Used MySQL before migration",
		"status":      "superseded",
		"valid_from":  "2026-02-01T00:00:00Z",
		"valid_until": "2026-06-01T00:00:00Z",
		"scores":      map[string]any{"total": 0.87},
	})
	spy := &spyL3Recall{rows: [][]byte{row}}
	ts := NewToolSet(Dependencies{
		L3Recall:     spy,
		DefaultAgent: "ag1",
		DefaultUser:  "u1",
	})
	res, err := findTool(t, ts, "memory_timeline").Call(context.Background(), []byte(`{"query":"database","valid_from":"2026-01-01"}`))
	if err != nil {
		t.Fatalf("call failed: %v", err)
	}
	if !spy.lastQuery.IncludeSuperseded {
		t.Fatal("memory_timeline must pass IncludeSuperseded=true")
	}
	m := res.(map[string]any)
	facts := m["facts"].([]map[string]any)
	if len(facts) != 1 || facts[0]["score"] != 0.87 || facts[0]["status"] != "superseded" {
		t.Fatalf("unexpected timeline output: %+v", facts)
	}
}
