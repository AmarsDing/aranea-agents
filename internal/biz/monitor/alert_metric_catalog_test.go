package monitor_test

import (
	"context"
	"math"
	"testing"
	"time"

	"aranea-agents/internal/biz/monitor"
	"aranea-agents/internal/biz/monitor/alert"
)

type stubCatalogMetric struct {
	keyVal  string
	descVal string
	info    monitor.AlertMetricInfo
	value   float64
	evalErr error
}

func (m *stubCatalogMetric) Key() string         { return m.keyVal }
func (m *stubCatalogMetric) Description() string { return m.descVal }
func (m *stubCatalogMetric) Evaluate(ctx context.Context, window time.Duration) (float64, error) {
	return m.value, m.evalErr
}
func (m *stubCatalogMetric) Catalog() monitor.AlertMetricInfo { return m.info }

func TestAlertMetricRegistry_ListCatalog_WithProvider(t *testing.T) {
	r := monitor.NewAlertMetricRegistry()
	r.Register(&stubCatalogMetric{
		keyVal: "runner.error_rate",
		info: monitor.AlertMetricInfo{
			Key: "runner.error_rate", Name: "Runner error rate", Unit: "ratio",
			DefaultWindowMinutes: 60, SuggestedThreshold: 0.25,
		},
	})
	// Metric without Catalog() falls back to Key/Description.
	r.Register(&stubAlertMetric{keyVal: "legacy.metric", descVal: "Legacy desc"})

	infos := r.ListCatalog()
	if len(infos) != 2 {
		t.Fatalf("ListCatalog() = %d items, want 2", len(infos))
	}
	// Sorted by key: legacy.metric first.
	if infos[0].Key != "legacy.metric" || infos[0].Description != "Legacy desc" {
		t.Errorf("fallback entry = %+v", infos[0])
	}
	if infos[1].Key != "runner.error_rate" || infos[1].Unit != "ratio" || infos[1].SuggestedThreshold != 0.25 {
		t.Errorf("catalog entry = %+v", infos[1])
	}
}

func TestUsecase_ListAlertMetricCatalog(t *testing.T) {
	reg := monitor.NewAlertMetricRegistry()
	reg.Register(&stubCatalogMetric{
		keyVal: "runner.error_rate",
		info: monitor.AlertMetricInfo{
			Key: "runner.error_rate", Name: "Runner error rate", Unit: "ratio",
			DefaultWindowMinutes: 60, SuggestedThreshold: 0.25,
		},
		value: 0.12,
	})
	uc := monitor.NewUsecase(nil, nil, nil, nil, nil, nil, monitor.WithRegistry(reg))

	entries := uc.ListAlertMetricCatalog(context.Background())
	if len(entries) != 1 {
		t.Fatalf("entries=%d want 1", len(entries))
	}
	e := entries[0]
	if e.Key != "runner.error_rate" || e.CurrentValue != 0.12 {
		t.Errorf("entry = %+v", e)
	}
	if e.EvaluatedAt.IsZero() {
		t.Error("EvaluatedAt is zero")
	}
}

func TestUsecase_ListAlertMetricCatalog_EvalErrorKeepsZero(t *testing.T) {
	reg := monitor.NewAlertMetricRegistry()
	reg.Register(&stubCatalogMetric{
		keyVal:  "broken.metric",
		info:    monitor.AlertMetricInfo{Key: "broken.metric", Name: "Broken", Unit: "count"},
		evalErr: context.DeadlineExceeded,
	})
	uc := monitor.NewUsecase(nil, nil, nil, nil, nil, nil, monitor.WithRegistry(reg))

	entries := uc.ListAlertMetricCatalog(context.Background())
	if len(entries) != 1 {
		t.Fatalf("entries=%d want 1", len(entries))
	}
	if entries[0].CurrentValue != 0 {
		t.Errorf("CurrentValue=%v want 0 on eval error", entries[0].CurrentValue)
	}
}

func TestUsecase_ListAlertMetricCatalog_NilUsecase(t *testing.T) {
	var uc *monitor.Usecase
	if got := uc.ListAlertMetricCatalog(context.Background()); got != nil {
		t.Errorf("nil usecase = %v, want nil", got)
	}
}

func TestBuiltinMetrics_HaveCatalog(t *testing.T) {
	// All built-in metrics must expose catalog metadata so the Alerts page
	// can render a human-readable metric directory.
	reg := monitor.NewAlertMetricRegistry()
	reg.Register(monitor.NewRunnerErrorRateMetric(nil, nil))
	reg.Register(monitor.NewSkillFilesystemMissingMetric(nil))
	reg.Register(monitor.NewSequencerDeadLetterMetric(nil))

	for _, info := range reg.ListCatalog() {
		if info.Name == "" {
			t.Errorf("metric %q missing catalog Name", info.Key)
		}
		if info.Unit == "" {
			t.Errorf("metric %q missing catalog Unit", info.Key)
		}
		if info.Description == "" {
			t.Errorf("metric %q missing catalog Description", info.Key)
		}
	}
}

type windowAwareBreachMetric struct {
	keyVal    string
	evalFn    func(window time.Duration) (float64, error)
	summary   string
	extra     map[string]any
	lastWin   time.Duration
}

func (m *windowAwareBreachMetric) Key() string         { return m.keyVal }
func (m *windowAwareBreachMetric) Description() string { return "window-aware metric" }
func (m *windowAwareBreachMetric) Catalog() monitor.AlertMetricInfo {
	return monitor.AlertMetricInfo{Key: m.keyVal, Name: "Window aware", Unit: "ratio", DefaultWindowMinutes: 60}
}
func (m *windowAwareBreachMetric) Evaluate(_ context.Context, window time.Duration) (float64, error) {
	m.lastWin = window
	return m.evalFn(window)
}
func (m *windowAwareBreachMetric) BreachDetails() (string, map[string]any) {
	return m.summary, m.extra
}

func TestUsecase_EvaluateAlertRule_UsesRuleWindowAndHandlesNoData(t *testing.T) {
	m := &windowAwareBreachMetric{
		keyVal: "runner.error_rate",
		evalFn: func(w time.Duration) (float64, error) {
			if w == 10*time.Minute {
				return 0.6, nil
			}
			return 0, alert.ErrAlertMetricNoData
		},
	}
	reg := monitor.NewAlertMetricRegistry()
	reg.Register(m)
	uc := monitor.NewUsecase(nil, nil, nil, nil, nil, nil, monitor.WithRegistry(reg))

	entry, ok := uc.EvaluateAlertRule(context.Background(), monitor.AlertRule{
		ID:            "r-10m",
		MetricKey:     "runner.error_rate",
		WindowMinutes: 10,
	})
	if !ok || entry.CurrentValue != 0.6 || entry.Unit != "ratio" {
		t.Fatalf("EvaluateAlertRule(10m) = (%+v, %v), want value=0.6, ok=true", entry, ok)
	}
	if m.lastWin != 10*time.Minute {
		t.Fatalf("evaluated window = %v, want 10m", m.lastWin)
	}

	// Default window (60m) returns ErrAlertMetricNoData → ok=false.
	if _, ok := uc.EvaluateAlertRule(context.Background(), monitor.AlertRule{
		ID:            "r-default",
		MetricKey:     "runner.error_rate",
		WindowMinutes: 0,
	}); ok {
		t.Fatalf("EvaluateAlertRule(NoData) = true, want false")
	}
}

func TestReplaceAlertRules_RejectsNaNAndInfThreshold(t *testing.T) {
	repo := &mockRepo{}
	uc := monitor.NewUsecase(repo, repo, repo, repo, repo, nil)
	for name, th := range map[string]float64{
		"NaN":  math.NaN(),
		"+Inf": math.Inf(1),
		"-Inf": math.Inf(-1),
	} {
		err := uc.ReplaceAlertRules(context.Background(), []monitor.AlertRule{{
			Name: "r", MetricKey: "runner.error_rate", Threshold: th, WindowMinutes: 5,
		}})
		if err == nil {
			t.Errorf("%s threshold should be rejected", name)
		}
	}
}

func TestEvaluateAlerts_ReminderIncludesBreachPayload(t *testing.T) {
	firedAt := time.Now().UTC().Add(-2 * time.Hour)
	var notifiedPayload map[string]any
	repo := &mockRepo{
		listAlertRulesFn: func(context.Context) ([]monitor.AlertRule, error) {
			return []monitor.AlertRule{{
				ID:              "r-rem",
				Name:            "Cache low",
				MetricKey:       "llm.cache_hit_ratio_low",
				Threshold:       1,
				WindowMinutes:   60,
				Enabled:         true,
				Severity:        "warning",
				ReminderMinutes: 30,
				FiringState:     alert.AlertFiringStateFiring,
				LastFiredAt:     &firedAt,
			}}, nil
		},
	}
	notifier := &mockNotifier{
		notifyFn: func(_ context.Context, _ monitor.AlertRule, payload map[string]any) {
			notifiedPayload = payload
		},
	}
	reg := monitor.NewAlertMetricRegistry()
	reg.Register(&windowAwareBreachMetric{
		keyVal:  "llm.cache_hit_ratio_low",
		evalFn:  func(time.Duration) (float64, error) { return 2, nil },
		summary: "agent-a hit ratio 10%",
		extra:   map[string]any{"agent_key": "agent-a"},
	})
	uc := monitor.NewUsecase(repo, repo, repo, repo, repo, notifier, monitor.WithRegistry(reg))
	uc.EvaluateAlerts(context.Background())

	if notifiedPayload == nil {
		t.Fatal("expected reminder notification")
	}
	if notifiedPayload["reminder"] != true {
		t.Errorf("reminder = %v, want true", notifiedPayload["reminder"])
	}
	if notifiedPayload["breach_summary"] != "agent-a hit ratio 10%" {
		t.Errorf("breach_summary = %v, want breach summary included in reminder", notifiedPayload["breach_summary"])
	}
	if notifiedPayload["agent_key"] != "agent-a" {
		t.Errorf("agent_key = %v, want breach payload merged in reminder", notifiedPayload["agent_key"])
	}
}
