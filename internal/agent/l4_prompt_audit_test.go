package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"aranea-agents/internal/biz"
	"aranea-agents/pkg/loggateway"
)

type stubL4EntityStoreAudit struct {
	biz.L4EntityStore
	rows [][]byte
}

func (s stubL4EntityStoreAudit) ListEntityRows(_ context.Context, _, _, _, _, _, _, _ string, _, _ int32) ([][]byte, int32, error) {
	return s.rows, int32(len(s.rows)), nil
}

type stubL4TraverserAudit struct {
	trav *biz.MemoryGraphTraversal
}

func (s stubL4TraverserAudit) GraphTraverseCTE(_ context.Context, _ string, _, _ int) (*biz.MemoryGraphTraversal, error) {
	return s.trav, nil
}

type stubEntityBridgeAudit struct {
	links map[string][]string
}

func (s stubEntityBridgeAudit) LinkEntityFact(_ context.Context, _, _, _ string) error { return nil }
func (s stubEntityBridgeAudit) ListFactIDsByEntityIDs(_ context.Context, _ []string, _ int) (map[string][]string, error) {
	return s.links, nil
}

type stubL4FactReaderAudit struct {
	rows [][]byte
}

func (s stubL4FactReaderAudit) GetFactRowsByIDs(_ context.Context, _ []string) ([][]byte, error) {
	return s.rows, nil
}

func TestAuditFix_L4MemoryCueWithPPRAndFacts_ResolvesGroundedFactsAndFiltersPIIAndForeignUser(t *testing.T) {
	e1, _ := json.Marshal(map[string]any{"id": "e1", "name": "Alice", "entity_type": "person", "confidence": 0.95})
	e2, _ := json.Marshal(map[string]any{"id": "e2", "name": "Aranea", "entity_type": "project", "confidence": 0.90})
	fGood, _ := json.Marshal(map[string]any{"id": "f-good", "statement": "Aranea uses Postgres 18 on port 5436", "status": "active", "user_id": "u-alice"})
	fDup, _ := json.Marshal(map[string]any{"id": "f-dup", "statement": "Already injected fact", "status": "active", "user_id": "u-alice"})
	fPII, _ := json.Marshal(map[string]any{"id": "f-pii", "statement": "SSN 123-45-6789", "status": "active", "user_id": "u-alice", "pii_flag": true})
	fForeign, _ := json.Marshal(map[string]any{"id": "f-foreign", "statement": "Bob secret", "status": "active", "user_id": "u-bob"})

	policy := biz.MemoryRuntimePolicy{
		InjectL4:               true,
		L0L4MaxPaths:           0, // verify maxPaths<=0 no longer breaks on i=0!
		L4GraphInjectNeighbors: true,
		L4GraphMaxHops:         2,
		L4GraphMaxNeighbors:    6,
	}
	cue, entIDs, factIDs := L4MemoryCueWithPPRAndFacts(
		context.Background(),
		stubL4EntityStoreAudit{rows: [][]byte{e1, e2}},
		stubL4TraverserAudit{trav: &biz.MemoryGraphTraversal{
			Nodes: []biz.MemoryGraphNode{
				{ID: "e1", Name: "Alice", EntityType: "person"},
				{ID: "e2", Name: "Aranea", EntityType: "project"},
				{ID: "e3", Name: "Postgres", EntityType: "system"},
			},
			Edges: []biz.MemoryGraphEdge{
				{SourceID: "e1", TargetID: "e2", RelationType: "works_on", Weight: 0.9},
				{SourceID: "e2", TargetID: "e3", RelationType: "uses", Weight: 0.9},
			},
		}},
		stubEntityBridgeAudit{links: map[string][]string{
			"e2": {"f-good", "f-dup", "f-pii", "f-foreign"},
			"e3": {"f-good"},
		}},
		stubL4FactReaderAudit{rows: [][]byte{fGood, fDup, fPII, fForeign}},
		biz.Agent{ID: "ag1"},
		policy,
		"",
		"u-alice",
		"Alice Aranea",
		[]string{"f-dup"},
		loggateway.NewNoop(),
	)

	if !strings.Contains(cue, "<l4_facts>") || !strings.Contains(cue, "Aranea uses Postgres 18 on port 5436") {
		t.Fatalf("expected grounded <l4_facts> statement in cue, got:\n%s", cue)
	}
	if strings.Contains(cue, "Already injected fact") || strings.Contains(cue, "SSN") || strings.Contains(cue, "Bob secret") {
		t.Fatalf("must filter duplicate, PII, and foreign-user facts from <l4_facts>, got:\n%s", cue)
	}
	if len(factIDs) != 1 || factIDs[0] != "f-good" {
		t.Fatalf("expected only [f-good] injected, got %v", factIDs)
	}
	// Verify e2 (already listed in top rows) was NOT duplicated in recalled entity IDs.
	seen := map[string]int{}
	for _, id := range entIDs {
		seen[id]++
		if seen[id] > 1 {
			t.Fatalf("duplicate recalled entity ID %q in %v", id, entIDs)
		}
	}
}
