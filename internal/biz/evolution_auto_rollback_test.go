package biz_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/pkg/loggateway"
)

type autoRollbackAgentRepo struct {
	biz.AgentRepository
	settings map[string]biz.AgentRuntimeSettings
	files    map[string][]biz.AgentPromptFile
}

func (r *autoRollbackAgentRepo) GetAgentRuntimeSettings(_ context.Context, agentID string) (biz.AgentRuntimeSettings, error) {
	if s, ok := r.settings[agentID]; ok {
		return s, nil
	}
	return biz.DefaultAgentRuntimeSettings(), nil
}

func (r *autoRollbackAgentRepo) ListAgentPromptFiles(_ context.Context, agentID string) ([]biz.AgentPromptFile, error) {
	return append([]biz.AgentPromptFile(nil), r.files[agentID]...), nil
}

func (r *autoRollbackAgentRepo) ReplaceAgentPromptFiles(_ context.Context, agentID string, files []biz.AgentPromptFile) ([]biz.AgentPromptFile, error) {
	cp := append([]biz.AgentPromptFile(nil), files...)
	r.files[agentID] = cp
	return cp, nil
}

type autoRollbackMetricsRepo struct {
	postEpisodes map[string]int
	toolSeries   map[string][]biz.MetricDataPoint
	retSeries    map[string][]biz.MetricDataPoint
	postToolRate map[string]float64
	postRetRate  map[string]float64
	appliedAt    time.Time
}

func (m *autoRollbackMetricsRepo) GetToolSuccessRate(_ context.Context, agentID string, since time.Time) (float64, []biz.MetricDataPoint, error) {
	if !since.Before(m.appliedAt) {
		return m.postToolRate[agentID], m.toolSeries[agentID], nil
	}
	return 0, m.toolSeries[agentID], nil
}

func (m *autoRollbackMetricsRepo) GetRetrievalQuality(_ context.Context, agentID string, since time.Time) (float64, []biz.MetricDataPoint, error) {
	if !since.Before(m.appliedAt) {
		return m.postRetRate[agentID], m.retSeries[agentID], nil
	}
	return 0, m.retSeries[agentID], nil
}

func (m *autoRollbackMetricsRepo) GetEpisodeCount(_ context.Context, agentID string, _ time.Time) (int, error) {
	return m.postEpisodes[agentID], nil
}

func (m *autoRollbackMetricsRepo) GetNegativeFeedbackCount(_ context.Context, _ string, _ time.Time) (int, error) {
	return 0, nil
}

type autoRollbackStore struct {
	biz.UnifiedEvolutionStore
	rows    map[string]*biz.UnifiedEvolutionSuggestion
	reasons map[string]string
	actors  map[string]string
}

func (s *autoRollbackStore) GetByID(_ context.Context, id string) (*biz.UnifiedEvolutionSuggestion, error) {
	r := s.rows[id]
	if r == nil {
		return nil, nil
	}
	cp := *r
	return &cp, nil
}

func (s *autoRollbackStore) ListByTargetAndAction(_ context.Context, targetType, targetID, actionType, _, status string, _, _ int) ([]biz.UnifiedEvolutionSuggestion, error) {
	var out []biz.UnifiedEvolutionSuggestion
	for _, r := range s.rows {
		if r.TargetType != biz.EvolutionTargetType(targetType) || r.ActionType != biz.EvolutionActionType(actionType) {
			continue
		}
		if targetID != "" && r.TargetID != targetID {
			continue
		}
		if status != "" && r.Status != status {
			continue
		}
		out = append(out, *r)
	}
	return out, nil
}

func (s *autoRollbackStore) UpdateStatusCAS(_ context.Context, id string, from []string, to, actor, reason string) (bool, error) {
	r := s.rows[id]
	if r == nil {
		return false, nil
	}
	matched := len(from) == 0
	for _, f := range from {
		if r.Status == f {
			matched = true
			break
		}
	}
	if !matched {
		return false, nil
	}
	r.Status = to
	s.actors[id] = actor
	s.reasons[id] = reason
	return true, nil
}

func (s *autoRollbackStore) UpdateMetadataKey(_ context.Context, id, key, value string) error {
	r := s.rows[id]
	if r == nil {
		return nil
	}
	m := r.MetadataMap()
	raw, _ := json.Marshal(value)
	m[key] = raw
	b, _ := json.Marshal(m)
	r.Metadata = b
	return nil
}

func makeAppliedSuggestionRow(id, agentID string, appliedAt time.Time, preBody string) *biz.UnifiedEvolutionSuggestion {
	snap, _ := json.Marshal(map[string]string{"IDENTITY.md": preBody})
	meta, _ := json.Marshal(map[string]string{
		biz.EvoMetaLegacyType:       "persona",
		biz.EvoMetaTitle:            "Tone adjustment",
		biz.EvoMetaPreApplySnapshot: string(snap),
		biz.EvoMetaApplyPayload:     "new persona",
	})
	return &biz.UnifiedEvolutionSuggestion{
		ID:         id,
		TargetType: biz.EvolutionTargetAgent,
		TargetID:   agentID,
		ActionType: biz.EvolutionActionEvolve,
		Status:     biz.EvolutionStatusApplied,
		Metadata:   meta,
		CreatedAt:  appliedAt.Add(-time.Hour),
		AppliedAt:  &appliedAt,
	}
}

func TestEvolutionAutoRollbackGuardrail(t *testing.T) {
	appliedAt := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

	store := &autoRollbackStore{
		rows: map[string]*biz.UnifiedEvolutionSuggestion{
			"sug-decline":  makeAppliedSuggestionRow("sug-decline", "agent-decline", appliedAt, "original-decline-persona"),
			"sug-ok":       makeAppliedSuggestionRow("sug-ok", "agent-ok", appliedAt, "original-ok-persona"),
			"sug-low-data": makeAppliedSuggestionRow("sug-low-data", "agent-low-data", appliedAt, "original-low-persona"),
		},
		reasons: map[string]string{},
		actors:  map[string]string{},
	}

	agents := &autoRollbackAgentRepo{
		settings: map[string]biz.AgentRuntimeSettings{
			"agent-decline":  {GuardrailRollbackOnDeclinePercent: 20, GuardrailMinDataPoints: 50},
			"agent-ok":       {GuardrailRollbackOnDeclinePercent: 20, GuardrailMinDataPoints: 50},
			"agent-low-data": {GuardrailRollbackOnDeclinePercent: 20, GuardrailMinDataPoints: 100},
		},
		files: map[string][]biz.AgentPromptFile{
			"agent-decline":  {{AgentID: "agent-decline", Name: "IDENTITY.md", Body: "mutated-decline-persona"}},
			"agent-ok":       {{AgentID: "agent-ok", Name: "IDENTITY.md", Body: "mutated-ok-persona"}},
			"agent-low-data": {{AgentID: "agent-low-data", Name: "IDENTITY.md", Body: "mutated-low-persona"}},
		},
	}

	metrics := &autoRollbackMetricsRepo{
		appliedAt: appliedAt,
		postEpisodes: map[string]int{
			"agent-decline":  80, // >= 50
			"agent-ok":       80, // >= 50
			"agent-low-data": 40, // < 100 -> must NOT rollback
		},
		toolSeries: map[string][]biz.MetricDataPoint{
			"agent-decline":  {{Date: "2026-12-03", Value: 0.90}, {Date: "2026-12-04", Value: 0.90}},
			"agent-ok":       {{Date: "2026-12-03", Value: 0.90}, {Date: "2026-12-04", Value: 0.90}},
			"agent-low-data": {{Date: "2026-12-03", Value: 0.95}},
		},
		retSeries: map[string][]biz.MetricDataPoint{
			"agent-decline":  {{Date: "2026-12-03", Value: 0.80}, {Date: "2026-12-04", Value: 0.80}},
			"agent-ok":       {{Date: "2026-12-03", Value: 0.80}, {Date: "2026-12-04", Value: 0.80}},
			"agent-low-data": {{Date: "2026-12-03", Value: 0.95}},
		},
		// agent-decline: pre avg = 0.85, post avg = 0.60 -> decline = 29.4% >= 20% -> ROLLBACK!
		postToolRate: map[string]float64{
			"agent-decline":  0.60,
			"agent-ok":       0.80, // pre 0.85, post 0.78 -> decline 8.2% < 20% -> KEEP!
			"agent-low-data": 0.20, // huge decline, but postEpisodes=40 < min=100 -> KEEP!
		},
		postRetRate: map[string]float64{
			"agent-decline":  0.60,
			"agent-ok":       0.76,
			"agent-low-data": 0.20,
		},
	}

	uc := biz.NewEvolutionUsecase(metrics, store, agents, loggateway.NewNoop())
	results, err := uc.CheckAndAutoRollbackDeclinedSuggestions(context.Background())
	if err != nil {
		t.Fatalf("CheckAndAutoRollbackDeclinedSuggestions failed: %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("expected 3 evaluated results, got %d", len(results))
	}

	// 1. agent-decline MUST be rolled back with audit reason and restored prompt file.
	if store.rows["sug-decline"].Status != biz.EvolutionStatusRolledBack {
		t.Fatalf("sug-decline status=%q, want rolled_back", store.rows["sug-decline"].Status)
	}
	if !strings.HasPrefix(store.reasons["sug-decline"], "auto_rollback: quality declined by ") ||
		!strings.Contains(store.reasons["sug-decline"], ">= threshold 20%") {
		t.Fatalf("unexpected auto-rollback audit reason: %q", store.reasons["sug-decline"])
	}
	if agents.files["agent-decline"][0].Body != "original-decline-persona" {
		t.Fatalf("prompt file not restored: got %q", agents.files["agent-decline"][0].Body)
	}

	// 2. agent-ok decline < threshold MUST remain applied.
	if store.rows["sug-ok"].Status != biz.EvolutionStatusApplied {
		t.Fatalf("sug-ok status=%q, want applied", store.rows["sug-ok"].Status)
	}
	if agents.files["agent-ok"][0].Body != "mutated-ok-persona" {
		t.Fatalf("agent-ok prompt file unexpectedly modified")
	}

	// 3. agent-low-data respects min-samples guardrail and MUST remain applied.
	if store.rows["sug-low-data"].Status != biz.EvolutionStatusApplied {
		t.Fatalf("sug-low-data status=%q, want applied", store.rows["sug-low-data"].Status)
	}
	var lowRes biz.AutoRollbackResult
	for _, r := range results {
		if r.SuggestionID == "sug-low-data" {
			lowRes = r
		}
	}
	if lowRes.RolledBack || lowRes.Reason != "insufficient_samples" {
		t.Fatalf("expected insufficient_samples for sug-low-data, got %+v", lowRes)
	}
}

func TestEvolutionAutoRollback_ZeroPostRateDeletedFileOrderAndCASFirst(t *testing.T) {
	ctx := context.Background()
	olderAt := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	newerAt := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

	t.Run("0.0 post-apply rate triggers rollback and restores deleted snapshot file", func(t *testing.T) {
		snap, _ := json.Marshal(map[string]string{
			"IDENTITY.md": "orig-identity",
			"DELETED.md":  "must-be-restored",
		})
		meta, _ := json.Marshal(map[string]string{
			biz.EvoMetaLegacyType:       "persona",
			biz.EvoMetaPreApplySnapshot: string(snap),
		})
		store := &autoRollbackStore{
			rows: map[string]*biz.UnifiedEvolutionSuggestion{
				"sug-zero": {
					ID: "sug-zero", TargetType: biz.EvolutionTargetAgent, TargetID: "agent-zero",
					ActionType: biz.EvolutionActionEvolve, Status: biz.EvolutionStatusApplied,
					Metadata: meta, CreatedAt: newerAt.Add(-time.Hour), AppliedAt: &newerAt,
				},
			},
			reasons: map[string]string{},
			actors:  map[string]string{},
		}
		// DELETED.md was deleted after apply; only IDENTITY.md currently exists.
		agents := &autoRollbackAgentRepo{
			settings: map[string]biz.AgentRuntimeSettings{
				"agent-zero": {GuardrailRollbackOnDeclinePercent: 20, GuardrailMinDataPoints: 50},
			},
			files: map[string][]biz.AgentPromptFile{
				"agent-zero": {{AgentID: "agent-zero", Name: "IDENTITY.md", Body: "broken-persona"}},
			},
		}
		metrics := &autoRollbackMetricsRepo{
			appliedAt:    newerAt,
			postEpisodes: map[string]int{"agent-zero": 100},
			toolSeries:   map[string][]biz.MetricDataPoint{"agent-zero": {{Date: "2026-12-03", Value: 0.90}}},
			retSeries:    map[string][]biz.MetricDataPoint{"agent-zero": {{Date: "2026-12-03", Value: 0.90}}},
			// 100% failure (0.0 rate) post-apply!
			postToolRate: map[string]float64{"agent-zero": 0.0},
			postRetRate:  map[string]float64{"agent-zero": 0.0},
		}

		uc := biz.NewEvolutionUsecase(metrics, store, agents, loggateway.NewNoop())
		results, err := uc.CheckAndAutoRollbackDeclinedSuggestions(ctx)
		if err != nil {
			t.Fatalf("CheckAndAutoRollbackDeclinedSuggestions: %v", err)
		}
		if len(results) != 1 || !results[0].RolledBack || results[0].DeclinePercent != 100 {
			t.Fatalf("expected 100%% decline rollback on 0.0 post rate, got %+v", results)
		}
		restored := map[string]string{}
		for _, f := range agents.files["agent-zero"] {
			restored[f.Name] = f.Body
		}
		if restored["IDENTITY.md"] != "orig-identity" || restored["DELETED.md"] != "must-be-restored" {
			t.Fatalf("expected both modified and deleted snapshot files restored, got %+v", restored)
		}
	})

	t.Run("newest applied suggestion rolled back first per agent", func(t *testing.T) {
		store := &autoRollbackStore{
			rows: map[string]*biz.UnifiedEvolutionSuggestion{
				"sug-old": makeAppliedSuggestionRow("sug-old", "agent-multi", olderAt, "v0-oldest"),
				"sug-new": makeAppliedSuggestionRow("sug-new", "agent-multi", newerAt, "v1-before-newest"),
			},
			reasons: map[string]string{},
			actors:  map[string]string{},
		}
		agents := &autoRollbackAgentRepo{
			settings: map[string]biz.AgentRuntimeSettings{
				"agent-multi": {GuardrailRollbackOnDeclinePercent: 20, GuardrailMinDataPoints: 50},
			},
			files: map[string][]biz.AgentPromptFile{
				"agent-multi": {{AgentID: "agent-multi", Name: "IDENTITY.md", Body: "v2-broken"}},
			},
		}
		metrics := &autoRollbackMetricsRepo{
			appliedAt:    olderAt,
			postEpisodes: map[string]int{"agent-multi": 100},
			toolSeries:   map[string][]biz.MetricDataPoint{"agent-multi": {{Date: "2026-12-02", Value: 0.90}}},
			retSeries:    map[string][]biz.MetricDataPoint{"agent-multi": {{Date: "2026-12-02", Value: 0.90}}},
			postToolRate: map[string]float64{"agent-multi": 0.10},
			postRetRate:  map[string]float64{"agent-multi": 0.10},
		}
		uc := biz.NewEvolutionUsecase(metrics, store, agents, loggateway.NewNoop())
		results, err := uc.CheckAndAutoRollbackDeclinedSuggestions(ctx)
		if err != nil {
			t.Fatalf("CheckAndAutoRollbackDeclinedSuggestions: %v", err)
		}
		if len(results) != 2 || results[0].SuggestionID != "sug-new" || !results[0].RolledBack {
			t.Fatalf("expected sug-new rolled back first, got %+v", results)
		}
		if store.rows["sug-new"].Status != biz.EvolutionStatusRolledBack || store.rows["sug-old"].Status != biz.EvolutionStatusApplied {
			t.Fatalf("expected only newest suggestion rolled back: new=%q old=%q", store.rows["sug-new"].Status, store.rows["sug-old"].Status)
		}
		if agents.files["agent-multi"][0].Body != "v1-before-newest" {
			t.Fatalf("expected prompt restored to v1-before-newest, got %q", agents.files["agent-multi"][0].Body)
		}
	})

	t.Run("non-tx rollback executes UpdateStatusCAS before ReplaceAgentPromptFiles", func(t *testing.T) {
		var order []string
		store := &orderCASStore{
			autoRollbackStore: &autoRollbackStore{
				rows: map[string]*biz.UnifiedEvolutionSuggestion{
					"sug-cas": makeAppliedSuggestionRow("sug-cas", "agent-cas", newerAt, "pre-body"),
				},
				reasons: map[string]string{},
				actors:  map[string]string{},
			},
			onCAS: func() { order = append(order, "cas") },
		}
		agents := &orderReplaceAgents{
			autoRollbackAgentRepo: &autoRollbackAgentRepo{
				files: map[string][]biz.AgentPromptFile{
					"agent-cas": {{AgentID: "agent-cas", Name: "IDENTITY.md", Body: "post-body"}},
				},
			},
			onReplace: func() { order = append(order, "replace") },
		}
		uc := biz.NewEvolutionUsecase(nil, store, agents, loggateway.NewNoop())
		if _, err := uc.RollbackSuggestion(ctx, "agent-cas", "sug-cas"); err != nil {
			t.Fatalf("RollbackSuggestion: %v", err)
		}
		if len(order) != 2 || order[0] != "cas" || order[1] != "replace" {
			t.Fatalf("expected CAS before ReplaceAgentPromptFiles, got order=%v", order)
		}
	})
}

type orderCASStore struct {
	*autoRollbackStore
	onCAS func()
}

func (s *orderCASStore) UpdateStatusCAS(ctx context.Context, id string, from []string, to, actor, reason string) (bool, error) {
	if s.onCAS != nil {
		s.onCAS()
	}
	return s.autoRollbackStore.UpdateStatusCAS(ctx, id, from, to, actor, reason)
}

type orderReplaceAgents struct {
	*autoRollbackAgentRepo
	onReplace func()
}

func (r *orderReplaceAgents) ReplaceAgentPromptFiles(ctx context.Context, agentID string, files []biz.AgentPromptFile) ([]biz.AgentPromptFile, error) {
	if r.onReplace != nil {
		r.onReplace()
	}
	return r.autoRollbackAgentRepo.ReplaceAgentPromptFiles(ctx, agentID, files)
}
