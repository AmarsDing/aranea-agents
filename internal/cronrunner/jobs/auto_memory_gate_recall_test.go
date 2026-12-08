package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"aranea-agents/internal/biz"
)

type gateRecallerStub struct {
	byScope map[string][]string
	err     error
	queries []biz.L3RecallQuery
}

func (s *gateRecallerStub) RecallFacts(_ context.Context, q biz.L3RecallQuery) ([][]byte, error) {
	s.queries = append(s.queries, q)
	if s.err != nil {
		return nil, s.err
	}
	var out [][]byte
	for _, stmt := range s.byScope[q.ScopeType] {
		b, _ := json.Marshal(map[string]any{"statement": stmt})
		out = append(out, b)
	}
	return out, nil
}

func (s *gateRecallerStub) RecallFactsFused(context.Context, biz.L3FusedRecallQuery) ([][]byte, error) {
	return nil, nil
}

type gateListerStub struct{ stmts []string }

func (s *gateListerStub) ListActivePreferenceFacts(context.Context, string, string, []string, int32) ([][]byte, error) {
	var out [][]byte
	for _, stmt := range s.stmts {
		b, _ := json.Marshal(map[string]any{"statement": stmt})
		out = append(out, b)
	}
	return out, nil
}

func TestPredictionGateStatements_RecallsForTheIncomingTurn(t *testing.T) {
	w := &AutoMemoryWorker{}
	rec := &gateRecallerStub{byScope: map[string][]string{
		"user":  {"用户在杭州工作", "用户偏好周报三段式"},
		"agent": {"用户偏好周报三段式", "项目 apollo 预算 200 万"},
	}}
	w.SetPredictionGateRecaller(rec)
	w.SetPredictionGateFactLister(&gateListerStub{stmts: []string{"unrelated first-page preference"}})

	got := w.predictionGateStatements(context.Background(), "app-1", "u-1", "我在杭州工作，周报按三段式写")
	if len(got) != 3 {
		t.Fatalf("want 3 deduplicated recalled statements, got %v", got)
	}
	for _, s := range got {
		if s == "unrelated first-page preference" {
			t.Fatalf("lister must not be consulted when recall works: %v", got)
		}
	}
	if len(rec.queries) != 2 || rec.queries[0].Query == "" || rec.queries[0].UserID != "u-1" {
		t.Fatalf("recall must be keyed by the incoming text and user: %+v", rec.queries)
	}
}

func TestPredictionGateStatements_FallsBackToListerWhenRecallFails(t *testing.T) {
	w := &AutoMemoryWorker{}
	w.SetPredictionGateRecaller(&gateRecallerStub{err: errors.New("db down")})
	w.SetPredictionGateFactLister(&gateListerStub{stmts: []string{"用户在杭州工作"}})
	got := w.predictionGateStatements(context.Background(), "app-1", "u-1", "我在杭州工作")
	if len(got) != 1 || got[0] != "用户在杭州工作" {
		t.Fatalf("lister fallback expected, got %v", got)
	}
}
