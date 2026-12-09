package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"aranea-agents/internal/agent/callbacks"
	"aranea-agents/internal/agent/reposkills"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/decide"
	"aranea-agents/internal/provider"
	"aranea-agents/internal/skill/manifest"
	"aranea-agents/internal/skill/render"
	"aranea-agents/internal/tools/skillruntime"
	"aranea-agents/pkg/loggateway"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	trpcmodel "trpc.group/trpc-go/trpc-agent-go/model"
	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

const maxSkillGuidanceChars = 4000

// skillSelectionReasonStateKey is the invocation state key for skill selection reasons.
const skillSelectionReasonStateKey = "aranea.skill_selection_reasons"

// skillRoutedSlugsStateKey is the invocation state key for routed skill slugs.
const skillRoutedSlugsStateKey = "aranea.skill_routed_slugs"

// skillLoadedSlugStateKey is the invocation state key for the slug loaded by
// skill_load or skill_run. Set by the after-tool hook so the invocation
// recorder can persist it.
const skillLoadedSlugStateKey = "aranea.skill_loaded_slug"

// skillResolveMemoStateKey memoizes the per-invocation ResolveResult. The
// BeforeModel hook fires on every model call (tool-call loops), but the
// routing inputs (turn query, agent policy) are invariant within one
// invocation — without memoization each model call re-runs the candidates
// DB query plus embedding/health-metrics queries.
const skillResolveMemoStateKey = "aranea.skill_resolve_memo"

// skillGuidanceCueMemoStateKey memoizes the rendered full-profile guidance
// cue per invocation (N4, 2026-08-13 链路审查): BatchGetSkillGuidance is a DB
// query and the manifest render is deterministic given the same slugs, so
// every tool-loop model call after the first reuses the cached cue. The
// cached value is a string; "" means "computed, nothing to inject" and IS
// cached, while transient DB errors are not cached (retried next call).
const skillGuidanceCueMemoStateKey = "aranea.skill_guidance_cue_memo"

// skillTokenUsageStateKey is the invocation state key for accumulated token usage.
const skillTokenUsageStateKey = "aranea.skill_token_usage"

// tokenUsageSnapshot stores accumulated prompt/completion/total token counts.
type tokenUsageSnapshot struct {
	PromptTokens     int `json:"prompt"`
	CompletionTokens int `json:"completion"`
	TotalTokens      int `json:"total"`
}

func newSkillGuidanceBeforeHook(ag biz.Agent, deps TRPCBuilderDeps) callbacks.Callback {
	if ag.Settings == nil || deps.SkillUC == nil {
		return nil
	}
	// Progressive mode takes precedence over Full Profile: it works in both
	// "task" and "complete" prompt modes. Without this, "task" + progressive
	// would never write routed slugs, breaking health metrics observability.
	if biz.IsProgressiveSkillLoad(ag.Settings.GetSkillLoadMode()) {
		return newProgressiveSkillGuidanceHook(ag, deps)
	}
	// Full Profile mode (non-progressive): inject full skill guidance.
	// Only active in "complete" prompt mode.
	if !SkillsUseFullProfile(ag.SystemPromptMode) {
		// Q4 (2026-08-13 最终复查): non-complete prompt mode + non-progressive
		// load mode still needs routed slugs persisted for health-metrics
		// observability (routed-vs-run correlation), but task mode's
		// minimal-prompt contract forbids injecting any cue. Register a
		// route-only hook: resolve + write invocation state, never touch
		// messages. The resolve memo keeps the cost at one DB pass per
		// invocation.
		return callbacks.NewBeforeModelHook(5, callbacks.LayerDynamic, func(ctx context.Context, args *trpcmodel.BeforeModelArgs) (*trpcmodel.BeforeModelResult, error) {
			if args == nil || args.Request == nil {
				return &trpcmodel.BeforeModelResult{Context: ctx}, nil
			}
			resolveAndWriteSkillState(ctx, ag, deps)
			return &trpcmodel.BeforeModelResult{Context: ctx}, nil
		})
	}
	// Routed slugs are resolved per turn from the user query, so this cue is
	// LayerDynamic and appends at the END of the message list — inserting it
	// after the system block would invalidate the prompt-cache prefix for the
	// entire session history on every routing change (N1 fix).
	return callbacks.NewBeforeModelHook(5, callbacks.LayerDynamic, func(ctx context.Context, args *trpcmodel.BeforeModelArgs) (*trpcmodel.BeforeModelResult, error) {
		if args == nil || args.Request == nil {
			return &trpcmodel.BeforeModelResult{Context: ctx}, nil
		}
		result := resolveAndWriteSkillState(ctx, ag, deps)
		if result == nil {
			return &trpcmodel.BeforeModelResult{Context: ctx}, nil
		}
		cue, ok := fullSkillGuidanceCue(ctx, ag, deps, result.Slugs)
		if !ok || cue == "" {
			return &trpcmodel.BeforeModelResult{Context: ctx}, nil
		}
		// 上下文预算台账（29-token §9.6）：仅计量，不改注入逻辑。
		recordContextBudgetOnce(ctx, ContextBudgetCategorySkillGuidance, utf8.RuneCountInString(cue))
		args.Request.Messages = replaceDynamicCue(args.Request.Messages, skillGuidanceCueMarker, skillGuidanceCueMarker+cue)
		return &trpcmodel.BeforeModelResult{Context: ctx}, nil
	})
}

// fullSkillGuidanceCue returns the rendered full-profile guidance cue for the
// routed slugs, memoized per invocation (skillGuidanceCueMemoStateKey).
// Returns (cue, ok): ok=false on transient DB error — the caller skips
// injection and retries on the next model call; cue=="" with ok=true means
// the empty outcome was computed (and cached), skip injection.
func fullSkillGuidanceCue(ctx context.Context, ag biz.Agent, deps TRPCBuilderDeps, slugs []string) (string, bool) {
	inv, invOK := trpcagent.InvocationFromContext(ctx)
	if invOK && inv != nil {
		if cached, hit := inv.GetState(skillGuidanceCueMemoStateKey); hit {
			if cue, ok := cached.(string); ok {
				return cue, true
			}
		}
	}
	entries, err := deps.SkillUC.BatchGetSkillGuidance(ctx, slugs)
	if err != nil {
		return "", false
	}
	// Supplement DB guidance with repo-local workspace skills (e.g. $workspace-skill
	// mentions attached by attachWorkspaceSkillMentions that do not exist in DB).
	if wsEntries := workspaceSkillEntries(ctx, ag, deps); len(wsEntries) > 0 && len(slugs) > 0 {
		found := make(map[string]bool, len(entries))
		for _, e := range entries {
			found[strings.ToLower(strings.TrimSpace(e.Slug))] = true
		}
		for _, slug := range slugs {
			key := strings.ToLower(strings.TrimSpace(slug))
			if key == "" || found[key] {
				continue
			}
			ws, ok := reposkills.Lookup(wsEntries, slug)
			if !ok {
				continue
			}
			if body, ok := readWorkspaceSkillMD(ws.Dir); ok {
				found[key] = true
				entries = append(entries, biz.SkillGuidanceEntry{Slug: ws.Slug, Guidance: body})
			}
		}
	}
	cue := renderSkillGuidanceCue(entries)
	if invOK && inv != nil {
		inv.SetState(skillGuidanceCueMemoStateKey, cue)
	}
	return cue, true
}

// renderSkillGuidanceCue renders the "## Available Skills" cue from guidance
// entries, capped at maxSkillGuidanceChars. Returns "" when nothing renders.
func renderSkillGuidanceCue(entries []biz.SkillGuidanceEntry) string {
	if len(entries) == 0 {
		return ""
	}
	const header = "## Available Skills\n\nThe following skills are routed for this turn. Use the skill_run tool to invoke them, or skill_load to load additional skills.\n\n"
	var b strings.Builder
	b.WriteString(header)
	totalChars := utf8.RuneCountInString(header)
	written := 0
	for _, e := range entries {
		m := manifest.Parse(e.Guidance)
		guidance := render.SkillGuidance(m, render.RenderOptions{Mode: render.ModeAIOptimized})
		entry := fmt.Sprintf("### %s\n%s\n\n", e.Slug, guidance)
		entryChars := utf8.RuneCountInString(entry)
		if totalChars+entryChars > maxSkillGuidanceChars {
			if written == 0 {
				// Never drop the #1 highest-ranked/mentioned skill just because its
				// guidance alone exceeds maxSkillGuidanceChars: include a boundary-
				// truncated slice instead of returning "".
				avail := maxSkillGuidanceChars - totalChars - 64
				if avail > 0 {
					b.WriteString(truncateAtMarkdownBoundary(entry, avail))
					b.WriteByte('\n')
					written = 1
				}
			}
			remaining := len(entries) - written
			if remaining > 0 {
				b.WriteString(fmt.Sprintf("... and %d more skills (truncated)\n", remaining))
			}
			break
		}
		b.WriteString(entry)
		totalChars += entryChars
		written++
	}
	if written == 0 {
		return ""
	}
	if written < len(entries) {
		b.WriteString("\n> Other available skills can be loaded on demand using the skill_load tool.\n")
	}
	return truncateAtMarkdownBoundary(b.String(), maxSkillGuidanceChars)
}

// newProgressiveSkillGuidanceHook returns a BeforeModel hook that:
//  1. Resolves routed skill slugs and writes them to invocation state (for
//     health metrics persistence by the invocation recorder).
//  2. Injects a compact system message listing routed slugs so the LLM knows
//     which skills were routed for this turn.
//
// The framework's SkillsRequestProcessor.injectOverview lists ALL skills with
// descriptions but does not distinguish routed ones. This message complements
// the overview by highlighting routed slugs, guiding the LLM's skill_load
// decisions. This is the progressive mode's [routed] marker equivalent.
//
// Routed slugs change per turn, so this cue is LayerDynamic and appends at
// the END of the message list (N1 fix: same cache-prefix rationale as the
// full-profile hook above).
func newProgressiveSkillGuidanceHook(ag biz.Agent, deps TRPCBuilderDeps) callbacks.Callback {
	return callbacks.NewBeforeModelHook(5, callbacks.LayerDynamic, func(ctx context.Context, args *trpcmodel.BeforeModelArgs) (*trpcmodel.BeforeModelResult, error) {
		if args == nil || args.Request == nil {
			return &trpcmodel.BeforeModelResult{Context: ctx}, nil
		}
		result := resolveAndWriteSkillState(ctx, ag, deps)
		if result == nil || len(result.Slugs) == 0 {
			return &trpcmodel.BeforeModelResult{Context: ctx}, nil
		}
		// Inject routed slugs as a compact trailing cue. The framework's
		// injectOverview still lists all skills (names+descriptions) on the
		// system message; this tail cue highlights routed skills so the
		// LLM can prioritize loading them via skill_load.
		var b strings.Builder
		b.WriteString("## Routed Skills\n\n")
		b.WriteString("The following skills are routed for this turn. ")
		b.WriteString("Prefer loading these with the skill_load tool before invoking skill_run.\n\n")
		for _, slug := range result.Slugs {
			b.WriteString(fmt.Sprintf("- %s\n", slug))
		}
		// 上下文预算台账（29-token §9.6）：仅计量，不改注入逻辑。
		recordContextBudgetOnce(ctx, ContextBudgetCategorySkillGuidance, utf8.RuneCountInString(b.String()))
		args.Request.Messages = replaceDynamicCue(args.Request.Messages, skillGuidanceCueMarker, skillGuidanceCueMarker+b.String())
		return &trpcmodel.BeforeModelResult{Context: ctx}, nil
	})
}

// resolveAndWriteSkillState resolves routed skill slugs and writes them to
// invocation state. Routed slugs are stored under skillRoutedSlugsStateKey in
// both load modes (R2, 2026-08-13): the invocation recorder persists them for
// health metrics regardless of how guidance is injected. Returns nil when no
// skills are resolved or on error.
//
// The result is memoized per invocation (skillResolveMemoStateKey): routing
// inputs are invariant within one invocation, and errors are NOT memoized so
// a transient failure does not suppress routing for the rest of the turn.
func resolveAndWriteSkillState(ctx context.Context, ag biz.Agent, deps TRPCBuilderDeps) *skillruntime.ResolveResult {
	runtime := ag.Settings
	inv, invOK := trpcagent.InvocationFromContext(ctx)
	if invOK && inv != nil {
		if cached, ok := inv.GetState(skillResolveMemoStateKey); ok {
			if result, ok := cached.(*skillruntime.ResolveResult); ok {
				if len(result.Slugs) == 0 {
					return nil
				}
				writeSkillRouteState(inv, result)
				return result
			}
		}
	}
	opts := &skillruntime.SkillToolsetOptions{UserQuery: skillruntime.TurnQueryFromContext(ctx)}
	// R1: wire historical-performance ranking. Nil provider → fusion branch
	// skipped inside ResolveSkillSlugsDetailed.
	if deps.SkillHealthProvider != nil {
		opts.HealthProvider = deps.SkillHealthProvider
	}
	// JEV Phase-1 skill_intent shadow (ARANEA_JEV_SHADOW=on). Nil recorder
	// path is byte-identical; Emit never changes the returned slug set.
	if os.Getenv("ARANEA_JEV_SHADOW") == "on" && deps.DecisionCollector != nil {
		opts.Shadow = decide.SharedRecorder(deps.DecisionCollector, deps.Logger())
	}
	// Avoid typed-nil interface: only set Runtime if runtime is non-nil,
	// otherwise the nil *biz.AgentRuntimeSettings creates a non-nil interface
	// wrapping a nil pointer, causing panic in ResolveSkillSlugsDetailed.
	if runtime != nil {
		opts.Runtime = runtime
	}
	result, err := skillruntime.ResolveSkillSlugsDetailed(ctx, deps.SkillUC, opts, deps.Logger())
	if err != nil {
		deps.Logger().Warn("resolveAndWriteSkillState: ResolveSkillSlugsDetailed failed",
			loggateway.StepID("agent.skill_guidance"),
			loggateway.Err(err))
		return nil
	}
	result = attachWorkspaceSkillMentions(ctx, ag, deps, result)
	if result == nil {
		return nil
	}
	if !invOK || inv == nil {
		if len(result.Slugs) == 0 {
			return nil
		}
		return result
	}
	// Memoize successful resolutions (including legitimately empty ones) for
	// the remaining model calls of this invocation.
	inv.SetState(skillResolveMemoStateKey, result)
	if len(result.Slugs) == 0 {
		return nil
	}
	writeSkillRouteState(inv, result)
	return result
}

// writeSkillRouteState records routed slugs (for health-metrics persistence
// by the invocation recorder) and selection reasons into invocation state.
func attachWorkspaceSkillMentions(ctx context.Context, ag biz.Agent, deps TRPCBuilderDeps, result *skillruntime.ResolveResult) *skillruntime.ResolveResult {
	entries := workspaceSkillEntries(ctx, ag, deps)
	if len(entries) == 0 {
		return result
	}
	mentions := skillruntime.ParseSkillMentions(skillruntime.TurnQueryFromContext(ctx))
	if len(mentions) == 0 {
		return result
	}
	if result == nil {
		result = &skillruntime.ResolveResult{Reasons: map[string]string{}}
	}
	if result.Reasons == nil {
		result.Reasons = map[string]string{}
	}
	denied := map[string]bool{}
	if ag.Settings != nil && strings.TrimSpace(ag.Settings.GetSkillRuntimeJSON()) != "" {
		policy := biz.ParseSkillRuntimePolicy(ag.Settings.GetSkillRuntimeJSON())
		for _, d := range policy.DeniedSlugs {
			if k := strings.ToLower(strings.TrimSpace(d)); k != "" {
				denied[k] = true
			}
		}
	}
	seen := make(map[string]bool, len(result.Slugs)+len(mentions))
	for _, s := range result.Slugs {
		seen[strings.ToLower(strings.TrimSpace(s))] = true
	}
	var extra []string
	for _, m := range mentions {
		e, ok := reposkills.Lookup(entries, m)
		if !ok {
			continue
		}
		slug := strings.ToLower(strings.TrimSpace(e.Slug))
		if denied[slug] {
			result.Reasons[slug] = "denied by skill runtime policy"
			continue
		}
		result.Reasons[slug] = "user mention"
		if seen[slug] {
			continue
		}
		seen[slug] = true
		extra = append(extra, e.Slug)
	}
	if len(extra) > 0 {
		result.Slugs = append(extra, result.Slugs...)
	}
	return result
}

func writeSkillRouteState(inv *trpcagent.Invocation, result *skillruntime.ResolveResult) {
	inv.SetState(skillRoutedSlugsStateKey, result.Slugs)
	inv.SetState(skillSelectionReasonStateKey, result.Reasons)
}

// newTokenUsageAccumulatorAfterHook returns an AfterModel hook that accumulates
// token usage from each model call into invocation state. The skill invocation
// recorder reads this state to populate the token_usage field.
func newTokenUsageAccumulatorAfterHook() callbacks.Callback {
	return callbacks.NewAfterModelHook(0, func(ctx context.Context, args *trpcmodel.AfterModelArgs) (*trpcmodel.AfterModelResult, error) {
		if args == nil || args.Response == nil || args.Response.Usage == nil {
			return &trpcmodel.AfterModelResult{Context: ctx}, nil
		}
		inv, ok := trpcagent.InvocationFromContext(ctx)
		if !ok || inv == nil {
			return &trpcmodel.AfterModelResult{Context: ctx}, nil
		}
		in, out, _, _, _ := provider.NormalizeUsageTokens(args.Response.Usage)
		prev, _ := inv.GetState(skillTokenUsageStateKey)
		snap := tokenUsageSnapshot{}
		if p, ok := prev.(tokenUsageSnapshot); ok {
			snap = p
		}
		snap.PromptTokens += in
		snap.CompletionTokens += out
		snap.TotalTokens += in + out
		inv.SetState(skillTokenUsageStateKey, snap)
		return &trpcmodel.AfterModelResult{Context: ctx}, nil
	})
}

// newSkillLoadCaptureAfterHook returns an AfterTool hook that captures the slug
// from skill_load/skill_run tool calls and writes it to invocation state.
// The invocation recorder reads this state to populate the loaded_slug field.
func newSkillLoadCaptureAfterHook() callbacks.AfterToolHook {
	return callbacks.NewAfterToolHook(0, func(ctx context.Context, args *trpctool.AfterToolArgs) (*trpctool.AfterToolResult, error) {
		if args == nil {
			return &trpctool.AfterToolResult{}, nil
		}
		toolName := strings.ToLower(strings.TrimSpace(args.ToolName))
		if toolName != "skill_load" && toolName != "skill_run" {
			return &trpctool.AfterToolResult{}, nil
		}
		// Extract slug from tool arguments (JSON: {"slug": "xxx"} or {"skill_slug": "xxx"}).
		slug := extractSlugFromArgs(args.Arguments)
		if slug == "" {
			return &trpctool.AfterToolResult{}, nil
		}
		inv, ok := trpcagent.InvocationFromContext(ctx)
		if !ok || inv == nil {
			return &trpctool.AfterToolResult{}, nil
		}
		inv.SetState(skillLoadedSlugStateKey, slug)
		return &trpctool.AfterToolResult{}, nil
	})
}

// extractSlugFromArgs parses tool arguments to extract the skill slug.
func extractSlugFromArgs(args []byte) string {
	if len(args) == 0 {
		return ""
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(args, &obj); err != nil {
		return ""
	}
	for _, key := range []string{"slug", "skill_slug", "skill"} {
		if raw, ok := obj[key]; ok {
			var s string
			if err := json.Unmarshal(raw, &s); err == nil {
				return s
			}
		}
	}
	return ""
}

// truncateAtMarkdownBoundary truncates content to at most limit runes, preferring
// to cut at a Markdown boundary (heading, horizontal rule, or blank line) rather
// than in the middle of a paragraph.
func truncateAtMarkdownBoundary(content string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(content)
	if len(runes) <= limit {
		return content
	}
	boundaries := []string{"\n### ", "\n---", "\n\n"}
	bestPos := -1
	for _, sep := range boundaries {
		searchStart := limit - limit/4
		if searchStart < 0 {
			searchStart = 0
		}
		sepRunes := []rune(sep)
		// Search backwards from limit for the separator
		for i := limit - len(sepRunes); i >= searchStart; i-- {
			if i < 0 {
				break
			}
			match := true
			for j, sr := range sepRunes {
				if runes[i+j] != sr {
					match = false
					break
				}
			}
			if match && i > bestPos {
				bestPos = i
				break
			}
		}
	}
	if bestPos > 0 {
		return string(runes[:bestPos]) + "\n..."
	}
	return string(runes[:limit]) + "\n..."
}
