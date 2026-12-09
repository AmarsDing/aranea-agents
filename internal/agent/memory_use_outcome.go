package agent

import (
	"context"
	"math"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"aranea-agents/internal/agent/callbacks"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/decide"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	trpcmodel "trpc.group/trpc-go/trpc-agent-go/model"
)

// Invocation state for the memory-use outcome label (JEV A7).
const (
	memoryUseLabelStateKey        = "aranea.jev.memory_use_label"
	maxOutcomeFacts               = 40
	memoryUseOutcomeHookPriority  = 11
	memoryUseOverlapRoundingScale = 1000
)

// injectedFactLine is one injected fact as the model saw it.
type injectedFactLine struct {
	FactID string
	Line   string
}

// memoryUseLabel is this turn's label state. It is stored as a pointer so
// cloned invocations (sub-agents, parallel worker views) share one emitted
// flag, and it names the invocation that owns the turn: only that
// invocation's final answer may label the turn's shadow pairs.
type memoryUseLabel struct {
	owner   string
	mu      sync.Mutex
	corrIDs []string
	facts   []injectedFactLine
	// factsWithoutText counts injected facts that had no line to measure
	// (profile card, pinned preferences, standalone L3 path).
	factsWithoutText int
	emitted          atomic.Bool
}

// memoryUseLabelFor returns the invocation's label state, creating it with
// the invocation as owner. Nil without an invocation.
func memoryUseLabelFor(ctx context.Context) *memoryUseLabel {
	inv, ok := trpcagent.InvocationFromContext(ctx)
	if !ok || inv == nil {
		return nil
	}
	if v, ok := inv.GetState(memoryUseLabelStateKey); ok {
		if l, ok := v.(*memoryUseLabel); ok && l != nil {
			return l
		}
	}
	l := &memoryUseLabel{owner: inv.InvocationID}
	inv.SetState(memoryUseLabelStateKey, l)
	return l
}

// rememberMemoryShadowCorrIDs keeps this turn's memory shadow correlation ids
// so the outcome emitted after the answer can label them.
func rememberMemoryShadowCorrIDs(ctx context.Context, ids ...string) {
	keep := make([]string, 0, len(ids))
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			keep = append(keep, id)
		}
	}
	if len(keep) == 0 {
		return
	}
	l := memoryUseLabelFor(ctx)
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, id := range keep {
		dup := false
		for _, have := range l.corrIDs {
			if have == id {
				dup = true
				break
			}
		}
		if !dup {
			l.corrIDs = append(l.corrIDs, id)
		}
	}
}

// rememberInjectedFactLines keeps the text of the facts that survived the
// token budget this turn. Facts with no composite recall line (profile card,
// pinned preferences, standalone L3 path) are counted in factsWithoutText so
// the label shows the gap instead of hiding it.
func rememberInjectedFactLines(ctx context.Context, hits []biz.CompositeRecallHit, survived []string) {
	if len(survived) == 0 {
		return
	}
	l := memoryUseLabelFor(ctx)
	if l == nil {
		return
	}
	want := make(map[string]struct{}, len(survived))
	for _, id := range survived {
		want[strings.TrimSpace(id)] = struct{}{}
	}
	lines := make([]injectedFactLine, 0, len(survived))
	for _, h := range hits {
		id := strings.TrimSpace(h.FactID)
		if id == "" {
			continue
		}
		if _, ok := want[id]; !ok {
			continue
		}
		delete(want, id)
		lines = append(lines, injectedFactLine{FactID: id, Line: h.Line})
		if len(lines) == maxOutcomeFacts {
			break
		}
	}
	l.mu.Lock()
	l.facts = lines
	l.factsWithoutText = len(want)
	l.mu.Unlock()
}

// newMemoryUseOutcomeAfterHook labels this turn's memory shadow pairs with
// which injected facts the final answer drew on. It runs once per invocation,
// on the final model response (not partial, not a tool call), and records
// only fact ids and overlap scores, never the reply text. Off unless
// ARANEA_MEM_SHADOW=on and a decision collector is wired.
//
// The overlap score is a lexical proxy for use (share of a fact's character
// bigrams that appear in the reply). It is a weak label: label tooling
// decides the threshold, and paraphrased use scores low.
func newMemoryUseOutcomeAfterHook(deps TRPCBuilderDeps) callbacks.Callback {
	if deps.DecisionCollector == nil {
		return nil
	}
	return callbacks.NewAfterModelHook(memoryUseOutcomeHookPriority, func(ctx context.Context, args *trpcmodel.AfterModelArgs) (*trpcmodel.AfterModelResult, error) {
		if os.Getenv("ARANEA_MEM_SHADOW") != "on" || args == nil {
			return nil, nil
		}
		resp := args.Response
		if resp == nil || resp.IsPartial || !resp.Done || resp.Error != nil || resp.IsToolCallResponse() {
			return nil, nil
		}
		inv, ok := trpcagent.InvocationFromContext(ctx)
		if !ok || inv == nil {
			return nil, nil
		}
		v, ok := inv.GetState(memoryUseLabelStateKey)
		if !ok {
			return nil, nil
		}
		label, ok := v.(*memoryUseLabel)
		// A cloned child (sub-agent) inherits the pointer; only the owning
		// invocation's answer labels the turn.
		if !ok || label == nil || label.owner != inv.InvocationID || label.emitted.Load() {
			return nil, nil
		}
		label.mu.Lock()
		corrIDs := append([]string(nil), label.corrIDs...)
		lines := append([]injectedFactLine(nil), label.facts...)
		withoutText := label.factsWithoutText
		label.mu.Unlock()
		if len(corrIDs) == 0 || len(lines)+withoutText == 0 {
			return nil, nil
		}
		reply := finalResponseText(resp)
		if strings.TrimSpace(reply) == "" {
			return nil, nil
		}
		if !label.emitted.CompareAndSwap(false, true) {
			return nil, nil
		}
		facts := make([]map[string]any, 0, len(lines))
		replyGrams := charBigrams(reply)
		for _, l := range lines {
			facts = append(facts, map[string]any{
				"fact_id": l.FactID,
				"overlap": roundOverlap(bigramContainment(charBigrams(stripFactAnnotations(l.Line)), replyGrams)),
			})
		}
		sessionID := ""
		if inv.Session != nil {
			sessionID = strings.TrimSpace(inv.Session.ID)
		}
		decide.SharedRecorder(deps.DecisionCollector, deps.Logger()).EmitOutcome(ctx, decide.OutcomeEvent{
			CorrelationIDs: corrIDs,
			Kind:           decide.OutcomeMemoryUse,
			Detail: map[string]any{
				"facts":              facts,
				"facts_without_text": withoutText,
				"reply_runes":        utf8.RuneCountInString(reply),
			},
			SessionID: sessionID,
		})
		return nil, nil
	})
}

func finalResponseText(resp *trpcmodel.Response) string {
	var b strings.Builder
	for _, c := range resp.Choices {
		b.WriteString(c.Message.Content)
	}
	return b.String()
}

// factAnnotationRe removes bracketed provenance such as "[记于 2026-12-01 · 6 天前]"
// or "(L3)" so annotation characters do not count as content overlap.
var factAnnotationRe = regexp.MustCompile(`[\[【（(][^\]】）)]{0,60}[\]】）)]`)

func stripFactAnnotations(line string) string {
	return factAnnotationRe.ReplaceAllString(line, " ")
}

// charBigrams returns the set of adjacent letter/digit rune pairs (lower-cased)
// within each run of letters and digits. It works for CJK and Latin text
// without a tokenizer.
func charBigrams(s string) map[string]struct{} {
	out := map[string]struct{}{}
	var prev rune
	for _, r := range strings.ToLower(s) {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			prev = 0
			continue
		}
		if prev != 0 {
			out[string([]rune{prev, r})] = struct{}{}
		}
		prev = r
	}
	return out
}

// bigramContainment is |fact ∩ reply| / |fact|; 0 when the fact has no bigrams.
func bigramContainment(fact, reply map[string]struct{}) float64 {
	if len(fact) == 0 {
		return 0
	}
	hit := 0
	for g := range fact {
		if _, ok := reply[g]; ok {
			hit++
		}
	}
	return float64(hit) / float64(len(fact))
}

func roundOverlap(v float64) float64 {
	return math.Round(v*memoryUseOverlapRoundingScale) / memoryUseOverlapRoundingScale
}
