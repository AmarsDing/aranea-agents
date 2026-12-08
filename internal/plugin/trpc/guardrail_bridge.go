package plugintrpc

import (
	"context"
	"strings"

	trpcguardrail "trpc.group/trpc-go/trpc-agent-go/plugin/guardrail"
	trpcpromptinjection "trpc.group/trpc-go/trpc-agent-go/plugin/guardrail/promptinjection"
	trpcpromptreview "trpc.group/trpc-go/trpc-agent-go/plugin/guardrail/promptinjection/review"
	trpcunsafeintent "trpc.group/trpc-go/trpc-agent-go/plugin/guardrail/unsafeintent"
	trpcunsafereview "trpc.group/trpc-go/trpc-agent-go/plugin/guardrail/unsafeintent/review"
)

func buildTranscriptInput(lastInput string, transcript []trpcpromptreview.TranscriptEntry) string {
	if len(transcript) == 0 {
		return lastInput
	}
	var b strings.Builder
	b.WriteString(lastInput)
	for _, t := range transcript {
		b.WriteByte(' ')
		b.WriteString(t.Content)
	}
	return b.String()
}

func buildUnsafeTranscriptInput(lastInput string, transcript []trpcunsafereview.TranscriptEntry) string {
	if len(transcript) == 0 {
		return lastInput
	}
	var b strings.Builder
	b.WriteString(lastInput)
	for _, t := range transcript {
		b.WriteByte(' ')
		b.WriteString(t.Content)
	}
	return b.String()
}

type ruleBasedPromptInjectionReviewer struct{}

var _ trpcpromptreview.Reviewer = (*ruleBasedPromptInjectionReviewer)(nil)

func (r *ruleBasedPromptInjectionReviewer) Review(_ context.Context, req *trpcpromptreview.Request) (*trpcpromptreview.Decision, error) {
	if req == nil {
		return &trpcpromptreview.Decision{Blocked: false}, nil
	}
	input := buildTranscriptInput(req.LastUserInput, req.Transcript)
	if cat, reason := detectPromptInjection(input); cat != "" {
		return &trpcpromptreview.Decision{
			Blocked:  true,
			Category: cat,
			Reason:   reason,
		}, nil
	}
	return &trpcpromptreview.Decision{Blocked: false}, nil
}

type ruleBasedUnsafeIntentReviewer struct{}

var _ trpcunsafereview.Reviewer = (*ruleBasedUnsafeIntentReviewer)(nil)

func (r *ruleBasedUnsafeIntentReviewer) Review(_ context.Context, req *trpcunsafereview.Request) (*trpcunsafereview.Decision, error) {
	if req == nil {
		return &trpcunsafereview.Decision{Blocked: false}, nil
	}
	input := buildUnsafeTranscriptInput(req.LastUserInput, req.Transcript)
	if cat, reason := detectUnsafeIntent(input); cat != "" {
		return &trpcunsafereview.Decision{
			Blocked:  true,
			Category: cat,
			Reason:   reason,
		}, nil
	}
	return &trpcunsafereview.Decision{Blocked: false}, nil
}

// chainedPromptInjectionReviewer chains a rule-based reviewer with an optional deep reviewer.
// NOTE: Cannot be unified with chainedUnsafeIntentReviewer via generics because
// trpcpromptreview.Reviewer and trpcunsafereview.Reviewer are distinct framework interfaces
// with different Request/Decision types.
type chainedPromptInjectionReviewer struct {
	rule trpcpromptreview.Reviewer
	deep trpcpromptreview.Reviewer
}

var _ trpcpromptreview.Reviewer = (*chainedPromptInjectionReviewer)(nil)

func (c *chainedPromptInjectionReviewer) Review(ctx context.Context, req *trpcpromptreview.Request) (*trpcpromptreview.Decision, error) {
	dec, err := c.rule.Review(ctx, req)
	if err != nil {
		return dec, err
	}
	if dec != nil && dec.Blocked {
		return dec, nil
	}
	if c.deep != nil {
		return c.deep.Review(ctx, req)
	}
	return dec, nil
}

// chainedUnsafeIntentReviewer chains a rule-based reviewer with an optional deep reviewer.
// Same pattern as chainedPromptInjectionReviewer — cannot unify due to distinct framework interfaces.
type chainedUnsafeIntentReviewer struct {
	rule trpcunsafereview.Reviewer
	deep trpcunsafereview.Reviewer
}

var _ trpcunsafereview.Reviewer = (*chainedUnsafeIntentReviewer)(nil)

func (c *chainedUnsafeIntentReviewer) Review(ctx context.Context, req *trpcunsafereview.Request) (*trpcunsafereview.Decision, error) {
	dec, err := c.rule.Review(ctx, req)
	if err != nil {
		return dec, err
	}
	if dec != nil && dec.Blocked {
		return dec, nil
	}
	if c.deep != nil {
		return c.deep.Review(ctx, req)
	}
	return dec, nil
}

func newChainedPromptInjectionReviewer(rule, deep trpcpromptreview.Reviewer) *chainedPromptInjectionReviewer {
	return &chainedPromptInjectionReviewer{rule: rule, deep: deep}
}

func newChainedUnsafeIntentReviewer(rule, deep trpcunsafereview.Reviewer) *chainedUnsafeIntentReviewer {
	return &chainedUnsafeIntentReviewer{rule: rule, deep: deep}
}

type GuardrailReviewers struct {
	PromptInjectionDeep trpcpromptreview.Reviewer
	UnsafeIntentDeep    trpcunsafereview.Reviewer
}

func BuildGuardrailPluginWithReviewers(reviewers *GuardrailReviewers) (*trpcguardrail.Plugin, error) {
	piReviewer := trpcpromptreview.Reviewer(&ruleBasedPromptInjectionReviewer{})
	if reviewers != nil && reviewers.PromptInjectionDeep != nil {
		piReviewer = newChainedPromptInjectionReviewer(&ruleBasedPromptInjectionReviewer{}, reviewers.PromptInjectionDeep)
	}

	uiReviewer := trpcunsafereview.Reviewer(&ruleBasedUnsafeIntentReviewer{})
	if reviewers != nil && reviewers.UnsafeIntentDeep != nil {
		uiReviewer = newChainedUnsafeIntentReviewer(&ruleBasedUnsafeIntentReviewer{}, reviewers.UnsafeIntentDeep)
	}

	piPlugin, err := trpcpromptinjection.New(
		trpcpromptinjection.WithReviewer(piReviewer),
	)
	if err != nil {
		return nil, err
	}
	uiPlugin, err := trpcunsafeintent.New(
		trpcunsafeintent.WithReviewer(uiReviewer),
	)
	if err != nil {
		return nil, err
	}
	return trpcguardrail.New(
		trpcguardrail.WithPromptInjection(piPlugin),
		trpcguardrail.WithUnsafeIntent(uiPlugin),
	)
}

func BuildGuardrailPlugin() (*trpcguardrail.Plugin, error) {
	return BuildGuardrailPluginWithReviewers(nil)
}
