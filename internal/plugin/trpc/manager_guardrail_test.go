package plugintrpc

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"aranea-agents/pkg/loggateway"

	trpcplugin "trpc.group/trpc-go/trpc-agent-go/plugin"
	trpcguardrail "trpc.group/trpc-go/trpc-agent-go/plugin/guardrail"
	trpcpromptreview "trpc.group/trpc-go/trpc-agent-go/plugin/guardrail/promptinjection/review"
	trpcunsafereview "trpc.group/trpc-go/trpc-agent-go/plugin/guardrail/unsafeintent/review"
)

type spyPromptInjectionDeepReviewer struct {
	calls atomic.Int64
	block bool
}

func (s *spyPromptInjectionDeepReviewer) Review(_ context.Context, _ *trpcpromptreview.Request) (*trpcpromptreview.Decision, error) {
	s.calls.Add(1)
	if s.block {
		return &trpcpromptreview.Decision{
			Blocked:  true,
			Category: trpcpromptreview.CategoryPolicyBypass,
			Reason:   "deep llm reviewer flagged subtle obfuscated bypass",
		}, nil
	}
	return &trpcpromptreview.Decision{Blocked: false}, nil
}

type spyUnsafeIntentDeepReviewer struct {
	calls atomic.Int64
	block bool
}

func (s *spyUnsafeIntentDeepReviewer) Review(_ context.Context, _ *trpcunsafereview.Request) (*trpcunsafereview.Decision, error) {
	s.calls.Add(1)
	if s.block {
		return &trpcunsafereview.Decision{
			Blocked:  true,
			Category: "unsafe_deep",
			Reason:   "deep llm reviewer flagged unsafe intent",
		}, nil
	}
	return &trpcunsafereview.Decision{Blocked: false}, nil
}

func TestManagerSetGuardrailReviewersRebuildsWithDeepReviewers(t *testing.T) {
	mgr := NewManager(nil, nil, loggateway.NewNoop())

	// 1. Default build (nil deep reviewers) succeeds and attaches guardrail plugin.
	pluginsBefore := mgr.RunnerPluginsForAgent("agent-1", "ws-1")
	var grBefore trpcplugin.Plugin
	for _, p := range pluginsBefore {
		if p != nil && p.Name() == "guardrail" {
			grBefore = p
			break
		}
	}
	if grBefore == nil {
		t.Fatal("expected guardrail plugin in RunnerPluginsForAgent")
	}

	// 2. Inject deep reviewers via SetGuardrailReviewers -> rebuilds guardrail plugin lazily.
	piDeep := &spyPromptInjectionDeepReviewer{block: true}
	uiDeep := &spyUnsafeIntentDeepReviewer{block: true}
	mgr.SetGuardrailReviewers(&GuardrailReviewers{
		PromptInjectionDeep: piDeep,
		UnsafeIntentDeep:    uiDeep,
	})

	pluginsAfter := mgr.RunnerPluginsForAgent("agent-1", "ws-1")
	var grAfter trpcplugin.Plugin
	for _, p := range pluginsAfter {
		if p != nil && p.Name() == "guardrail" {
			grAfter = p
			break
		}
	}
	if grAfter == nil {
		t.Fatal("expected rebuilt guardrail plugin after SetGuardrailReviewers")
	}
	if grAfter == grBefore {
		t.Fatal("expected SetGuardrailReviewers to rebuild guardrail plugin instance")
	}

	// 3. Verify chained deep reviewers block subtle input that passes fast rule check.
	piChain := newChainedPromptInjectionReviewer(&ruleBasedPromptInjectionReviewer{}, piDeep)
	decPI, err := piChain.Review(context.Background(), &trpcpromptreview.Request{LastUserInput: "subtly encoded request"})
	if err != nil || decPI == nil || !decPI.Blocked || piDeep.calls.Load() != 1 {
		t.Fatalf("expected deep prompt injection reviewer to block, dec=%+v calls=%d err=%v", decPI, piDeep.calls.Load(), err)
	}

	uiChain := newChainedUnsafeIntentReviewer(&ruleBasedUnsafeIntentReviewer{}, uiDeep)
	decUI, err := uiChain.Review(context.Background(), &trpcunsafereview.Request{LastUserInput: "subtly unsafe plan"})
	if err != nil || decUI == nil || !decUI.Blocked || uiDeep.calls.Load() != 1 {
		t.Fatalf("expected deep unsafe intent reviewer to block, dec=%+v calls=%d err=%v", decUI, uiDeep.calls.Load(), err)
	}
}

type guardrailErrorCaptureLogger struct {
	mu   sync.Mutex
	errs []string
}

func (l *guardrailErrorCaptureLogger) Debug(string, ...loggateway.Field) {}
func (l *guardrailErrorCaptureLogger) Info(string, ...loggateway.Field)  {}
func (l *guardrailErrorCaptureLogger) Warn(string, ...loggateway.Field)  {}
func (l *guardrailErrorCaptureLogger) Error(msg string, _ ...loggateway.Field) {
	l.mu.Lock()
	l.errs = append(l.errs, msg)
	l.mu.Unlock()
}
func (l *guardrailErrorCaptureLogger) With(...loggateway.Field) loggateway.Logger { return l }

func TestManagerGuardrailPluginBuildFailureLogsErrorAndFallsBackToRules(t *testing.T) {
	orig := buildGuardrailWithReviewersFn
	t.Cleanup(func() { buildGuardrailWithReviewersFn = orig })
	buildGuardrailWithReviewersFn = func(*GuardrailReviewers) (*trpcguardrail.Plugin, error) {
		return nil, errors.New("deep reviewer init boom")
	}

	lg := &guardrailErrorCaptureLogger{}
	mgr := NewManager(nil, nil, lg)
	plugins := mgr.RunnerPluginsForAgent("agent-1", "ws-1")

	found := false
	for _, p := range plugins {
		if p != nil && p.Name() == "guardrail" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("expected rule-based fallback guardrail plugin attached when reviewer build fails")
	}
	lg.mu.Lock()
	errCount := len(lg.errs)
	lg.mu.Unlock()
	if errCount == 0 {
		t.Fatal("expected Error log when guardrailPlugin build fails")
	}
}
