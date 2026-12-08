package alert

import (
	"context"
	"math"
	"sync"
	"testing"
	"time"
)

type memAlertRepo struct {
	mu           sync.Mutex
	rules        []AlertRule
	replaceCalls int
}

func (r *memAlertRepo) ListAlertRules(_ context.Context) ([]AlertRule, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]AlertRule, len(r.rules))
	copy(out, r.rules)
	return out, nil
}

func (r *memAlertRepo) ReplaceAlertRules(_ context.Context, rules []AlertRule) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.replaceCalls++
	r.rules = make([]AlertRule, len(rules))
	copy(r.rules, rules)
	return nil
}

func (r *memAlertRepo) UpdateAlertFiringState(_ context.Context, id string, state AlertFiringState, lastFiredAt *time.Time, lastFiredValue float64, recoveredAt *time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.rules {
		if r.rules[i].ID == id {
			r.rules[i].FiringState = state
			r.rules[i].LastFiredAt = lastFiredAt
			r.rules[i].LastFiredValue = lastFiredValue
			r.rules[i].RecoveredAt = recoveredAt
		}
	}
	return nil
}

type staticMetric struct {
	key string
	val float64
}

func (m staticMetric) Key() string                                          { return m.key }
func (m staticMetric) Description() string                                  { return m.key }
func (m staticMetric) Evaluate(_ context.Context, _ time.Duration) (float64, error) { return m.val, nil }

func TestEvaluateAlerts_ColdStartSeedsDefaultsOnceAndRespectsClear(t *testing.T) {
	repo := &memAlertRepo{}
	reg := NewAlertMetricRegistry()
	reg.Register(staticMetric{key: "sequencer.dead_letter_count", val: 2})
	eng := NewEngine(repo, nil, nil, WithRegistry(reg))

	// Cold start: EvaluateAlerts should seed defaults and fire sequencer.dead_letter_count.
	eng.EvaluateAlerts(context.Background())

	rules, _ := repo.ListAlertRules(context.Background())
	if len(rules) == 0 {
		t.Fatal("expected cold-start EvaluateAlerts to seed default rules")
	}
	var foundFiring bool
	for _, r := range rules {
		if r.MetricKey == "sequencer.dead_letter_count" && r.FiringState == AlertFiringStateFiring {
			foundFiring = true
		}
	}
	if !foundFiring {
		t.Fatalf("expected default sequencer.dead_letter_count rule to fire on cold start, got %+v", rules)
	}

	// Explicit clear: subsequent EvaluateAlerts must NOT resurrect default rules.
	if err := eng.ReplaceAlertRules(context.Background(), []AlertRule{}); err != nil {
		t.Fatalf("ReplaceAlertRules empty failed: %v", err)
	}
	eng.EvaluateAlerts(context.Background())
	rules, _ = repo.ListAlertRules(context.Background())
	if len(rules) != 0 {
		t.Fatalf("expected cleared rules to stay empty after EvaluateAlerts, got %d", len(rules))
	}
}

func TestReplaceAlertRules_NormalizesAndValidates(t *testing.T) {
	repo := &memAlertRepo{}
	eng := NewEngine(repo, nil, nil)

	err := eng.ReplaceAlertRules(context.Background(), []AlertRule{{
		ID:               "  r-1  ",
		Name:             "  Error Rate  ",
		MetricKey:        "  runner.error_rate  ",
		Threshold:        0.25,
		WindowMinutes:    60,
		Enabled:          true,
		Severity:         "CRITICAL",
		NotifyWebhookURL: "  https://hooks.example.com/alert  ",
		NotifyChannelID:  "  ch-1  ",
		CooldownMinutes:  15,
		ReminderMinutes:  45,
	}})
	if err != nil {
		t.Fatalf("expected valid rule to save, got %v", err)
	}
	got, _ := repo.ListAlertRules(context.Background())
	if len(got) != 1 {
		t.Fatalf("expected 1 rule, got %d", len(got))
	}
	r := got[0]
	if r.ID != "r-1" || r.Name != "Error Rate" || r.MetricKey != "runner.error_rate" ||
		r.Severity != "critical" || r.NotifyWebhookURL != "https://hooks.example.com/alert" ||
		r.NotifyChannelID != "ch-1" || r.ReminderMinutes != 45 {
		t.Fatalf("unexpected normalized rule: %+v", r)
	}

	invalidCases := []struct {
		name string
		rule AlertRule
	}{
		{"empty name", AlertRule{Name: "  ", MetricKey: "m", Threshold: 1, WindowMinutes: 5}},
		{"empty metric", AlertRule{Name: "n", MetricKey: " ", Threshold: 1, WindowMinutes: 5}},
		{"zero threshold", AlertRule{Name: "n", MetricKey: "m", Threshold: 0, WindowMinutes: 5}},
		{"nan threshold", AlertRule{Name: "n", MetricKey: "m", Threshold: math.NaN(), WindowMinutes: 5}},
		{"inf threshold", AlertRule{Name: "n", MetricKey: "m", Threshold: math.Inf(1), WindowMinutes: 5}},
		{"window too small", AlertRule{Name: "n", MetricKey: "m", Threshold: 1, WindowMinutes: 0}},
		{"window too large", AlertRule{Name: "n", MetricKey: "m", Threshold: 1, WindowMinutes: 10081}},
		{"negative cooldown", AlertRule{Name: "n", MetricKey: "m", Threshold: 1, WindowMinutes: 5, CooldownMinutes: -1}},
		{"negative reminder", AlertRule{Name: "n", MetricKey: "m", Threshold: 1, WindowMinutes: 5, ReminderMinutes: -1}},
		{"bad severity", AlertRule{Name: "n", MetricKey: "m", Threshold: 1, WindowMinutes: 5, Severity: "urgent"}},
		{"bad webhook scheme", AlertRule{Name: "n", MetricKey: "m", Threshold: 1, WindowMinutes: 5, NotifyWebhookURL: "ftp://example.com"}},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			if err := eng.ReplaceAlertRules(context.Background(), []AlertRule{tc.rule}); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}
