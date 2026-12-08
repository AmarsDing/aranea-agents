package memory

import (
	"testing"

	"aranea-agents/internal/biz"
)

func TestHippoPPR_ConvergesWithCyclesSkipsInhibitAndScoresFacts(t *testing.T) {
	g := &biz.MemoryGraphTraversal{
		Edges: []biz.MemoryGraphEdge{
			{SourceID: "e-user", TargetID: "e-proj", RelationType: "works_on", Weight: 0.9},
			{SourceID: "e-proj", TargetID: "e-db", RelationType: "uses", Weight: 0.8},
			// Cycle edge back to user must not diverge.
			{SourceID: "e-db", TargetID: "e-user", RelationType: "related_to", Weight: 0.5},
			// INHIBIT edge must not propagate positive score.
			{SourceID: "e-user", TargetID: "e-obsolete", RelationType: biz.RelationInhibit, Weight: 0.9},
		},
	}
	entityFacts := map[string][]string{
		"e-db":       {"fact-pgvector-fix"},
		"e-obsolete": {"fact-old-wrong"},
	}
	res := RunHippoPPR(g, map[string]float64{"e-user": 1.0}, entityFacts, 0.85, 15)

	if res.EntityScores["e-proj"] <= 0 || res.EntityScores["e-db"] <= 0 {
		t.Fatalf("expected multi-hop entities activated via PPR, got %+v", res.EntityScores)
	}
	if res.EntityScores["e-obsolete"] > 0 {
		t.Fatalf("expected INHIBIT neighbor suppressed, got %v", res.EntityScores["e-obsolete"])
	}
	if res.FactScores["fact-pgvector-fix"] <= 0 {
		t.Fatalf("expected linked L3 fact activated via bipartite PPR, got %+v", res.FactScores)
	}
	if res.FactScores["fact-old-wrong"] > 0 {
		t.Fatalf("expected fact behind INHIBIT edge not activated, got %v", res.FactScores["fact-old-wrong"])
	}
}
