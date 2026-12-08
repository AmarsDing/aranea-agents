package heal_test

import (
	"context"
	"strings"
	"testing"

	"aranea-agents/internal/biz/monitor/heal"
	"aranea-agents/pkg/loggateway"
)

type mockAggHealRepo struct {
	mockHealRecordRepo
	aggStats  heal.HealStats
	aggCalled bool
	listCalls int
}

func (m *mockAggHealRepo) ListHealRecords(ctx context.Context, query heal.HealRecordQuery) (heal.HealRecordListResult, error) {
	m.listCalls++
	return m.mockHealRecordRepo.ListHealRecords(ctx, query)
}

func (m *mockAggHealRepo) AggregateHealStats(context.Context) (heal.HealStats, error) {
	m.aggCalled = true
	return m.aggStats, nil
}

type captureEventSink struct {
	calls []struct {
		key, name, desc, status, meta string
	}
}

func (c *captureEventSink) RecordAlertEvent(_ context.Context, key, name, desc, status, meta string) error {
	c.calls = append(c.calls, struct{ key, name, desc, status, meta string }{key, name, desc, status, meta})
	return nil
}

func TestSelfHealObserver_GetHealStatsUsesSQLAggregatorWhenSupported(t *testing.T) {
	repo := &mockAggHealRepo{
		aggStats: heal.HealStats{
			TotalHeals:   42,
			SuccessRate:  0.75,
			TopFailRules: []heal.RuleFailCount{{RuleID: "r-top", Count: 7}},
		},
	}
	o := newTestObserver(repo, nil)
	got, err := o.GetHealStats(context.Background())
	if err != nil {
		t.Fatalf("GetHealStats error: %v", err)
	}
	if !repo.aggCalled {
		t.Fatal("expected AggregateHealStats fast path to be invoked")
	}
	if repo.listCalls != 0 {
		t.Fatalf("expected 0 ListHealRecords pagination calls, got %d", repo.listCalls)
	}
	if got.TotalHeals != 42 || got.SuccessRate != 0.75 || len(got.TopFailRules) != 1 || got.TopFailRules[0].RuleID != "r-top" {
		t.Fatalf("unexpected stats: %+v", got)
	}
}

func TestSelfHealObserver_FireAlertPersistsMonitorEventWhenSinkWired(t *testing.T) {
	repo := &mockHealRecordRepo{}
	engine := heal.NewRootCauseEngine(loggateway.NewNoop())
	o, err := heal.NewSelfHealObserver(nil, repo, engine, nil, loggateway.NewNoop())
	if err != nil {
		t.Fatalf("NewSelfHealObserver: %v", err)
	}
	sink := &captureEventSink{}
	o.SetEventSink(sink)

	o.ObserveFlowLogEvent(context.Background(), errorMeta("mcp-connect", map[string]any{
		"auto_healed":   false,
		"error_message": "connection refused",
	}))

	if len(sink.calls) != 1 {
		t.Fatalf("expected 1 persisted alert.fired monitor event, got %d", len(sink.calls))
	}
	ev := sink.calls[0]
	if ev.key != "alert.fired" || ev.status != "error" || !strings.Contains(ev.meta, `"source":"self_heal"`) {
		t.Fatalf("unexpected alert event: %+v", ev)
	}
}
