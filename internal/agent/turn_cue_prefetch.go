package agent

import (
	"context"
	"strings"

	"aranea-agents/internal/biz"
	knowledgetool "aranea-agents/internal/tools/knowledge"
	"aranea-agents/pkg/loggateway"

	"golang.org/x/sync/errgroup"
	trpcmodel "trpc.group/trpc-go/trpc-agent-go/model"
)

type turnCuePrefetchKey struct{}

// TurnCuePrefetch holds memory/knowledge cues built during BUILD so the
// first BeforeModel hook can skip the DB+embed round trip.
type TurnCuePrefetch struct {
	knowledge *prefetchedKnowledgeCue
	memory    *prefetchedMemoryCue
	// recallGate is the turn's "consult long-term memory?" verdict, computed
	// here so the first BeforeModel hook reuses it instead of asking the
	// decision model a second time.
	recallGate *recallGateVerdict
}

type prefetchedKnowledgeCue struct {
	query       string
	collections []biz.KnowledgeCollection
	chunks      []biz.KnowledgeChunk
	hasRaw      bool
	cue         string
	cited       []biz.KnowledgeChunk
}

type prefetchedMemoryCue struct {
	keyword            string
	profileAttempted   bool
	profileCue         string
	usedPinnedFallback bool
	profileFactIDs     []string
	recallAttempted    bool
	recallCue          string
	recallHits         []biz.CompositeRecallHit
	recallFactIDs      []string
}

// WithTurnCuePrefetch attaches BUILD-time cue prefetch to ctx.
func WithTurnCuePrefetch(ctx context.Context, p *TurnCuePrefetch) context.Context {
	if p == nil || ctx == nil {
		return ctx
	}
	if p.knowledge == nil && p.memory == nil && p.recallGate == nil {
		return ctx
	}
	return context.WithValue(ctx, turnCuePrefetchKey{}, p)
}

func turnCuePrefetchFromContext(ctx context.Context) *TurnCuePrefetch {
	if ctx == nil {
		return nil
	}
	p, _ := ctx.Value(turnCuePrefetchKey{}).(*TurnCuePrefetch)
	return p
}

// PrefetchTurnCues runs knowledge ListCollections+search and memory
// profile/composite recall in parallel so a 2s knowledge miss cannot starve
// the 4s BUILD prefetch budget. Failures are non-fatal: BeforeModel hooks
// rebuild on cache miss.
func PrefetchTurnCues(ctx context.Context, deps TRPCBuilderDeps, ag biz.Agent, userContent, sessionID, userID, teamID string) *TurnCuePrefetch {
	out := &TurnCuePrefetch{}
	query := strings.TrimSpace(userContent)
	if query != "" {
		query = cleanRecallQuery(query)
	}
	toolsEnabled := ag.Settings != nil && ag.Settings.ToolsEnabled
	kbTools := agentHasKnowledgeSearch(ag)
	groundedOnly := biz.ParseAgentKnowledgeConfig(ag.ConfigJSON).GroundedOnly
	policy := biz.ResolveMemoryRuntimePolicy(ag.Settings)
	biz.ClampSpecialistL3Scopes(&policy, ag)
	biz.ApplyPersonalAssistantL3RecallDefault(&policy, ag)

	eg, egCtx := errgroup.WithContext(ctx)
	if deps.KnowledgeUsecase != nil {
		eg.Go(func() error {
			lg := deps.Logger()
			if lg == nil {
				lg = loggateway.NewNoop()
			}
			filtered, chunks, ok := prefetchKnowledgeRaw(egCtx, deps.KnowledgeUsecase, lg, query)
			if ok {
				cue, cited := formatKnowledgeCue(filtered, chunks, toolsEnabled, kbTools, groundedOnly, knowledgetool.MemoryL3GroundedFromContext(egCtx))
				out.knowledge = &prefetchedKnowledgeCue{
					query:       query,
					collections: filtered,
					chunks:      chunks,
					hasRaw:      true,
					cue:         cue,
					cited:       cited,
				}
			}
			return nil
		})
	}
	// P6-N7：直复闲聊轮跳过记忆预取。裁决与注入侧同口径且只算一次：规则
	// （SkipForDirectReply）为默认，JEV 实时闸开启时由 resolveRecallGate 接管；
	// 结果随 prefetch 带给首个 BeforeModel hook 复用。闸在协程内求值，不拖慢
	// 并行的知识预取。
	if policy.MasterEnabled {
		eg.Go(func() error {
			verdict := resolveRecallGate(egCtx, recallGateFor(deps), userContent)
			out.recallGate = &verdict
			if verdict.skip {
				return nil
			}
			keyword := RecallKeywordFromMessages([]trpcmodel.Message{trpcmodel.NewUserMessage(userContent)})
			mem := &prefetchedMemoryCue{keyword: keyword}
			rt := biz.MemoryRuntimeContext{
				AgentID: strings.TrimSpace(ag.ID),
				UserID:  strings.TrimSpace(userID),
				TeamID:  strings.TrimSpace(teamID),
			}
			if ag.Settings != nil {
				rt.Workspace = strings.TrimSpace(ag.Settings.Workspace)
			}
			if policy.InjectL3 {
				mem.profileAttempted = true
				summary, fallbackIDs, usedPinned := MemorySummaryCue(egCtx, deps.MemoryProfileCardReader, deps.MemoryPreferenceLister, rt.AgentID, rt.UserID)
				mem.profileCue = summary
				mem.usedPinnedFallback = usedPinned
				if usedPinned {
					mem.profileFactIDs = append(mem.profileFactIDs, fallbackIDs...)
				}
			}
			if policy.RecallL2 && policy.InjectL3 && deps.MemoryCompositeRecall != nil {
				mem.recallAttempted = true
				if composite, hits := CompositeMemoryCueWithHits(egCtx, deps.MemoryCompositeRecall, ag, policy, rt, sessionID, keyword, 0, ProactiveHitsFromContext(egCtx)); composite != "" {
					mem.recallCue = composite
					mem.recallHits = hits
					for _, h := range hits {
						if h.Layer == "L3" && strings.TrimSpace(h.FactID) != "" {
							mem.recallFactIDs = append(mem.recallFactIDs, strings.TrimSpace(h.FactID))
						}
					}
				}
			}
			if mem.profileCue != "" || mem.recallCue != "" {
				out.memory = mem
			}
			return nil
		})
	}
	_ = eg.Wait()
	return out
}
