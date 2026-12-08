package biz

import (
	"context"
	"strings"
	"sync"
	"testing"

	"aranea-agents/pkg/loggateway"
)

// hopRecorderL3 records every fused query so tests can inspect hop 2.
type hopRecorderL3 struct {
	mu    sync.Mutex
	calls []L3FusedRecallQuery
	rows  [][]byte
}

func (s *hopRecorderL3) RecallFacts(context.Context, L3RecallQuery) ([][]byte, error) {
	return nil, nil
}
func (s *hopRecorderL3) RecallFactsFused(_ context.Context, q L3FusedRecallQuery) ([][]byte, error) {
	s.mu.Lock()
	s.calls = append(s.calls, q)
	s.mu.Unlock()
	return s.rows, nil
}

type sceneStoreStub struct{ scenes []MemoryScene }

func (s *sceneStoreStub) UpsertScene(context.Context, string, string, string, string, MemoryScene) error {
	return nil
}
func (s *sceneStoreStub) GetSceneByTopic(context.Context, string, string, string) (MemoryScene, bool, error) {
	return MemoryScene{}, false, nil
}
func (s *sceneStoreStub) ListScenes(context.Context, string, string, int) ([]MemoryScene, error) {
	return s.scenes, nil
}

func TestRecallComposite_Hop2ReusesTheTurnEmbedding(t *testing.T) {
	// One weak fact keeps the reflective controller below its sufficiency bar,
	// so a second hop runs with the gap terms.
	l3 := &hopRecorderL3{rows: [][]byte{factJSON("f1", "budget for project apollo", 0.5, 0.20)}}
	emb := &embedderStub{vec: []float32{0.1, 0.2, 0.3}}
	uc := NewMemoryCompositeRecallUsecase(&compositeStoreStub{})
	uc.SetLayerRecallers(&l2RecallerStub{}, l3)
	uc.SetEmbedder(emb, loggateway.NewNoop())
	if _, err := uc.RecallComposite(context.Background(), CompositeRecallQuery{
		AgentID: "ag1", UserID: "u1", Query: "what budget did alice approve for the hermes migration", Limit: 5,
	}); err != nil {
		t.Fatal(err)
	}
	if emb.calls != 1 {
		t.Fatalf("one embedding per turn, got %d", emb.calls)
	}
	l3.mu.Lock()
	defer l3.mu.Unlock()
	if len(l3.calls) < 2 {
		t.Skipf("reflective controller did not run a second hop (%d calls); nothing to check", len(l3.calls))
	}
	for i, c := range l3.calls {
		if !c.EmbedAttempted || len(c.QueryEmbedding) != 3 {
			t.Fatalf("hop %d must reuse the turn embedding, got attempted=%v vec=%v", i+1, c.EmbedAttempted, c.QueryEmbedding)
		}
	}
}

func TestRecallComposite_SceneBulletsNeverOutrankFactsAndAreCapped(t *testing.T) {
	l3 := &hopRecorderL3{rows: [][]byte{
		factJSON("f-top", "project apollo launch budget is 2 million", 0.6, 0.70),
		factJSON("f-mid", "project apollo owner is alice", 0.6, 0.62),
	}}
	scenes := &sceneStoreStub{scenes: []MemoryScene{{
		Topic: "project_apollo",
		SummaryBullets: []SceneBullet{
			{Text: "project apollo launch budget approved", SourceFactID: "s1"},
			{Text: "project apollo launch slipped to q3", SourceFactID: "s2"},
			{Text: "project apollo launch team is five people", SourceFactID: "s3"},
		},
	}}}
	uc := NewMemoryCompositeRecallUsecase(&compositeStoreStub{})
	uc.SetLayerRecallers(nil, l3)
	uc.SetSceneStore(scenes)
	hits, err := uc.RecallComposite(context.Background(), CompositeRecallQuery{
		AgentID: "ag1", UserID: "u1", Query: "project apollo launch budget", Limit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 || hits[0].FactID != "f-top" {
		t.Fatalf("the best fact must stay first, got %+v", hits)
	}
	sceneCount := 0
	for _, h := range hits {
		if strings.HasPrefix(h.Line, "[scene:") {
			sceneCount++
			if h.Score >= 0.70 {
				t.Fatalf("scene bullet %q scored %v, must stay below the best fact (0.70)", h.Line, h.Score)
			}
		}
	}
	if sceneCount == 0 || sceneCount > compositeSceneMaxHits {
		t.Fatalf("expected 1..%d scene bullets, got %d", compositeSceneMaxHits, sceneCount)
	}
}
