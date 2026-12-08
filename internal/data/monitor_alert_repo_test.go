package data

import (
	"context"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/monitor"
	"aranea-agents/internal/data/testhelper"
	"aranea-agents/pkg/loggateway"
)

// setupMonitorAlertRepo builds a Data with the production monitor_alert_rules DDL
// on a real Postgres schema (regression: ReplaceAlertRules used SQLite-style ?
// placeholders which fail with pq syntax error 42601 on Postgres).
func setupMonitorAlertRepo(t *testing.T) *monitorRepo {
	t.Helper()
	client, db := testhelper.SetupTestPG(t)
	ctx := context.Background()
	if err := EnsureMonitorAlertSchema(ctx, client, DialectPostgres); err != nil {
		t.Fatalf("ensure monitor alert schema: %v", err)
	}
	d := &Data{
		entClient:  client,
		readClient: client,
		rw:         NewReadWriteClient(client, client),
		rawDB:      db,
		readDB:     db,
		rwDB:       NewReadWriteDB(db, db),
		lg:         loggateway.NewNoop(),
		dialect:    DialectPostgres,
	}
	return &monitorRepo{data: d}
}

func TestReplaceAlertRulesInsertUpdateDeleteOnPostgres(t *testing.T) {
	ctx := context.Background()
	repo := setupMonitorAlertRepo(t)

	// Insert two rules.
	err := repo.ReplaceAlertRules(ctx, []biz.MonitorAlertRule{
		{ID: "r1", Name: "Runner error rate", MetricKey: "runner.error_rate", Threshold: 0.25, WindowMinutes: 60, Enabled: true, Severity: "warning", CooldownMinutes: 60},
		{ID: "r2", Name: "Dead letters", MetricKey: "sequencer.dead_letter_count", Threshold: 1, WindowMinutes: 5, Enabled: true, Severity: "critical", CooldownMinutes: 30},
	})
	if err != nil {
		t.Fatalf("insert rules: %v", err)
	}
	rules, err := repo.ListAlertRules(ctx)
	if err != nil {
		t.Fatalf("list after insert: %v", err)
	}
	if len(rules) != 2 {
		t.Fatalf("expected 2 rules, got %d", len(rules))
	}

	// Update r1, delete r2 (stale id not in new set).
	err = repo.ReplaceAlertRules(ctx, []biz.MonitorAlertRule{
		{ID: "r1", Name: "Runner error rate v2", MetricKey: "runner.error_rate", Threshold: 0.5, WindowMinutes: 30, Enabled: false, Severity: "critical", CooldownMinutes: 15},
	})
	if err != nil {
		t.Fatalf("update/delete rules: %v", err)
	}
	rules, err = repo.ListAlertRules(ctx)
	if err != nil {
		t.Fatalf("list after update: %v", err)
	}
	if len(rules) != 1 {
		t.Fatalf("expected 1 rule after delete, got %d", len(rules))
	}
	got := rules[0]
	if got.ID != "r1" || got.Name != "Runner error rate v2" || got.Threshold != 0.5 || got.WindowMinutes != 30 {
		t.Fatalf("unexpected updated rule: %+v", got)
	}
	if got.Enabled {
		t.Fatal("expected rule disabled after update")
	}
	if got.Severity != "critical" || got.CooldownMinutes != 15 {
		t.Fatalf("unexpected severity/cooldown: %+v", got)
	}
}

func TestReplaceAlertRulesResetsOrPreservesFiringStateOnPostgres(t *testing.T) {
	ctx := context.Background()
	repo := setupMonitorAlertRepo(t)

	err := repo.ReplaceAlertRules(ctx, []biz.MonitorAlertRule{
		{ID: "keep", Name: "Keep", MetricKey: "runner.error_rate", Threshold: 0.25, WindowMinutes: 60, Enabled: true, Severity: "warning", CooldownMinutes: 60, ReminderMinutes: 15},
		{ID: "disable", Name: "Disable", MetricKey: "runner.error_rate", Threshold: 0.25, WindowMinutes: 60, Enabled: true, Severity: "warning", CooldownMinutes: 60},
		{ID: "thresh", Name: "Thresh", MetricKey: "runner.error_rate", Threshold: 0.25, WindowMinutes: 60, Enabled: true, Severity: "warning", CooldownMinutes: 60},
	})
	if err != nil {
		t.Fatalf("insert rules: %v", err)
	}

	firedAt := time.Now().UTC().Truncate(time.Millisecond)
	for _, id := range []string{"keep", "disable", "thresh"} {
		if err := repo.UpdateAlertFiringState(ctx, id, monitor.AlertFiringStateFiring, &firedAt, 0.8, nil); err != nil {
			t.Fatalf("mark %s firing: %v", id, err)
		}
	}

	// Keep: only name/cooldown changed (still enabled, same metric/threshold/window) -> preserve firing state.
	// Disable: enabled=false -> reset firing state.
	// Thresh: threshold changed -> reset firing state.
	err = repo.ReplaceAlertRules(ctx, []biz.MonitorAlertRule{
		{ID: "keep", Name: "Keep Renamed", MetricKey: "runner.error_rate", Threshold: 0.25, WindowMinutes: 60, Enabled: true, Severity: "critical", CooldownMinutes: 30, ReminderMinutes: 20},
		{ID: "disable", Name: "Disable", MetricKey: "runner.error_rate", Threshold: 0.25, WindowMinutes: 60, Enabled: false, Severity: "warning", CooldownMinutes: 60},
		{ID: "thresh", Name: "Thresh", MetricKey: "runner.error_rate", Threshold: 0.5, WindowMinutes: 60, Enabled: true, Severity: "warning", CooldownMinutes: 60},
	})
	if err != nil {
		t.Fatalf("replace rules: %v", err)
	}

	rules, err := repo.ListAlertRules(ctx)
	if err != nil {
		t.Fatalf("list rules: %v", err)
	}
	byID := map[string]biz.MonitorAlertRule{}
	for _, r := range rules {
		byID[r.ID] = r
	}

	if got := byID["keep"]; got.FiringState != monitor.AlertFiringStateFiring || got.LastFiredAt == nil || got.LastFiredValue != 0.8 || got.ReminderMinutes != 20 {
		t.Fatalf("keep rule should preserve firing state and persist reminder_minutes=20, got %+v", got)
	}
	for _, id := range []string{"disable", "thresh"} {
		got := byID[id]
		if got.FiringState != monitor.AlertFiringStateIdle || got.LastFiredAt != nil || got.LastFiredValue != 0 || got.RecoveredAt != nil {
			t.Fatalf("rule %s should reset firing state, got %+v", id, got)
		}
	}
}
