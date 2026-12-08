package biz

import (
	"context"
	"strings"
	"testing"
	"time"

	"aranea-agents/pkg/loggateway"
)

type fakeFlowErrorReader struct {
	bundles []SIEvidenceBundle
	err     error
}

func (f *fakeFlowErrorReader) ListFlowErrorClusters(_ context.Context, _ time.Time, _ int) ([]SIEvidenceBundle, error) {
	return f.bundles, f.err
}

type fakeAgentEvoSink struct {
	called int
	last   *Diagnosis
}

func (f *fakeAgentEvoSink) DelegateAgentEvolution(_ context.Context, _ *SelfImprovementRun, diag *Diagnosis) error {
	f.called++
	f.last = diag
	return nil
}

type triageAnalystFake struct{ diag *Diagnosis }

func (f *triageAnalystFake) Analyze(_ context.Context, _ *SelfImprovementRun, _ *UnifiedEvolutionSuggestion) (*Diagnosis, error) {
	return f.diag, nil
}

type triagePatcherFake struct{ calls int }

func (f *triagePatcherFake) Patch(_ context.Context, _ SIPatchRequest) (*PatcherOutput, error) {
	f.calls++
	return &PatcherOutput{Diff: "diff --git a/a.go b/a.go\n+x\n", Kind: PatchKindCode}, nil
}

func TestFlowErrorClusterTrigger_EmitsEvidenceBundle(t *testing.T) {
	tr := NewFlowErrorClusterTrigger(&fakeFlowErrorReader{
		bundles: []SIEvidenceBundle{
			{
				Fingerprint: "si:fp:aaa",
				Source:      TriggerSourceFlowError,
				Occurrences: 5,
				Domain:      "mcp_client",
				StepID:      "tool.invoke",
				TopFrame:    "internal/service/mcp_client.go:184",
				SampleTraces: []SIEvidenceTraceSample{
					{TraceID: "tr-1", ErrorMessage: "nil pointer dereference"},
				},
			},
		},
	}, 24, 3, 5, loggateway.NewNoop())

	sugs, err := tr.Check(context.Background(), SIPlatformScanTargetID)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if len(sugs) != 1 {
		t.Fatalf("len(sugs) = %d, want 1", len(sugs))
	}
	if sugs[0].TriggerSource != TriggerSourceFlowError {
		t.Fatalf("trigger_source = %q", sugs[0].TriggerSource)
	}
	if !strings.Contains(string(sugs[0].Metadata), `"evidence_bundle"`) {
		t.Fatalf("metadata missing evidence_bundle: %s", string(sugs[0].Metadata))
	}
}

func TestParseDiagnosisJSON_TriageFields(t *testing.T) {
	raw := `{
		"root_cause": "上游模型 429 限流",
		"root_cause_category": "external_transient",
		"problem_points": ["Provider spark 返回 429"],
		"solution_steps": ["1. 启用备用 Provider", "2. 调低并发"],
		"recommended_action": "alert_ops",
		"affected_files": [],
		"impact_scope": "local",
		"fix_strategy": "运维切换模型",
		"confidence": 0.92
	}`
	d, err := ParseDiagnosisJSON(raw)
	if err != nil {
		t.Fatalf("ParseDiagnosisJSON: %v", err)
	}
	if d.RootCauseCategory != SIRootCauseExternalTransient || d.RecommendedAction != SIActionAlertOps {
		t.Fatalf("triage = %q/%q", d.RootCauseCategory, d.RecommendedAction)
	}
	if len(d.ProblemPoints) != 1 || len(d.SolutionSteps) != 2 {
		t.Fatalf("points/steps = %v / %v", d.ProblemPoints, d.SolutionSteps)
	}
}

func TestPipeline_FourWayTriageSkipsPatcherForExternalAndAgent(t *testing.T) {
	t.Run("external_transient closes as neutral without calling patcher", func(t *testing.T) {
		patcher := &triagePatcherFake{}
		uc, store, _, _ := siPipelineFixture(3, func(d *SelfImprovementPipelineDeps) {
			d.Analyst = &triageAnalystFake{diag: &Diagnosis{
				RootCause:         "upstream 502",
				RootCauseCategory: SIRootCauseExternalTransient,
				RecommendedAction: SIActionAlertOps,
				ImpactScope:       "local",
				FixStrategy:       "failover provider",
				Confidence:        0.9,
			}}
			d.Patcher = patcher
		})
		if err := uc.Execute(context.Background(), "run-1"); err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if patcher.calls != 0 {
			t.Fatalf("patcher must not be called for external_transient, got %d", patcher.calls)
		}
		run := store.run
		if run.Status != RunStatusClosed || !strings.HasPrefix(run.ClosedReason, siClosedReasonExternalPrefix) {
			t.Fatalf("run = %s / %q", run.Status, run.ClosedReason)
		}
		if v := SIVerdictForStatus(run.Status, run.ClosedReason); v != VerdictNeutral {
			t.Fatalf("verdict = %s, want neutral", v)
		}
	})

	t.Run("agent_or_skill delegates to AgentEvoSink and skips repo patcher", func(t *testing.T) {
		patcher := &triagePatcherFake{}
		sink := &fakeAgentEvoSink{}
		uc, store, _, _ := siPipelineFixture(3, func(d *SelfImprovementPipelineDeps) {
			d.AgentEvoSink = sink
			d.Analyst = &triageAnalystFake{diag: &Diagnosis{
				RootCause:         "agent prompt missing JSON rule",
				RootCauseCategory: SIRootCauseAgentOrSkill,
				RecommendedAction: SIActionEvolveAgent,
				ImpactScope:       "local",
				FixStrategy:       "update agent prompt",
				Confidence:        0.88,
			}}
			d.Patcher = patcher
		})
		if err := uc.Execute(context.Background(), "run-1"); err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if patcher.calls != 0 || sink.called != 1 {
			t.Fatalf("patchCalls=%d sink.called=%d", patcher.calls, sink.called)
		}
		run := store.run
		if run.Status != RunStatusClosed || !strings.HasPrefix(run.ClosedReason, siClosedReasonDelegatedAgentPrefix) {
			t.Fatalf("run = %s / %q", run.Status, run.ClosedReason)
		}
		if v := SIVerdictForStatus(run.Status, run.ClosedReason); v != VerdictNeutral {
			t.Fatalf("verdict = %s, want neutral", v)
		}
	})
}

func TestPipeline_DiagnoseOnlyPausesAtAwaitingPatchAndReusesDiagnosis(t *testing.T) {
	analystCalls := 0
	patcher := &triagePatcherFake{}
	uc, store, _, _ := siPipelineFixture(3, func(d *SelfImprovementPipelineDeps) {
		d.Analyst = siAnalystFn(func(_ context.Context, _ *SelfImprovementRun, _ *UnifiedEvolutionSuggestion) (*Diagnosis, error) {
			analystCalls++
			return &Diagnosis{
				RootCause:         "nil check missing",
				RootCauseCategory: SIRootCausePlatformCode,
				ProblemPoints:     []string{"internal/biz/x.go:42"},
				SolutionSteps:     []string{"add nil guard"},
				RecommendedAction: SIActionPatchRepoCode,
				AffectedFiles:     []string{"internal/biz/x.go"},
				ImpactScope:       "local",
				FixStrategy:       "guard nil",
				Confidence:        0.9,
			}, nil
		})
		d.Patcher = patcher
	})
	store.run.Metadata = siWatchMetaMerge(nil, SIMetaDiagnoseOnly, true)

	if err := uc.Execute(context.Background(), "run-1"); err != nil {
		t.Fatalf("Execute(diagnose_only): %v", err)
	}
	if store.run.Status != RunStatusAwaitingPatch {
		t.Fatalf("status = %s, want awaiting_patch", store.run.Status)
	}
	if patcher.calls != 0 || analystCalls != 1 {
		t.Fatalf("patcher=%d analyst=%d", patcher.calls, analystCalls)
	}
}

type fakeRecurrenceReader struct{ count int }

func (f *fakeRecurrenceReader) CountFingerprintSince(_ context.Context, _ string, _ time.Time) (int, error) {
	return f.count, nil
}

func TestWatchdog_FingerprintRecurrenceMarksIneffectiveNeutral(t *testing.T) {
	past := time.Now().UTC().Add(-time.Minute)
	meta := siWatchMetaMerge(nil, siMetaObserveBaseline, &MetricsSnapshot{ErrorRate: 0.05, P95MS: 100})
	meta = siWatchMetaMerge(meta, SIMetaEvidenceBundle, &SIEvidenceBundle{Fingerprint: "si:fp:boom"})
	store := &siRunStore{run: &SelfImprovementRun{
		ID:           "run-w1",
		Status:       RunStatusObserving,
		ObserveUntil: &past,
		Metadata:     meta,
	}}
	uc, err := NewSelfImprovementWatchdogUsecase(SelfImprovementWatchdogDeps{
		RunReader:  store,
		RunWriter:  store,
		Metrics:    &siWatchMetricsFake{snap: &MetricsSnapshot{ErrorRate: 0.04, P95MS: 95}},
		Applier:    &siWatchApplierFake{},
		Recurrence: &fakeRecurrenceReader{count: 4},
		Lg:         loggateway.NewNoop(),
	})
	if err != nil {
		t.Fatalf("NewSelfImprovementWatchdogUsecase: %v", err)
	}
	if err := uc.ScanOnce(context.Background()); err != nil {
		t.Fatalf("ScanOnce: %v", err)
	}
	if store.run.Status != RunStatusClosed || !strings.HasPrefix(store.run.ClosedReason, siClosedReasonIneffectivePrefix) {
		t.Fatalf("run = %s / %q", store.run.Status, store.run.ClosedReason)
	}
	if v := SIVerdictForStatus(store.run.Status, store.run.ClosedReason); v != VerdictNeutral {
		t.Fatalf("verdict = %s, want neutral", v)
	}
}
