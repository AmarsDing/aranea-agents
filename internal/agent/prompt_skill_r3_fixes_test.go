package agent

import (
	"context"
	"strings"
	"testing"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/llmcontext"

	trpcmodel "trpc.group/trpc-go/trpc-agent-go/model"
)

func TestRenderSkillGuidanceCue_OversizedFirstSkillTruncatesInsteadOfDroppingAll(t *testing.T) {
	t.Parallel()
	huge := strings.Repeat("Step details for big skill.\n\n", 250) // > 4000 chars
	got := renderSkillGuidanceCue([]biz.SkillGuidanceEntry{
		{Slug: "big-skill", Guidance: huge},
		{Slug: "second-skill", Guidance: "small"},
	})
	if got == "" {
		t.Fatal("renderSkillGuidanceCue must not drop all skills when #1 skill exceeds maxSkillGuidanceChars")
	}
	if !strings.Contains(got, "### big-skill") {
		t.Fatalf("expected truncated #1 skill heading in cue, got len=%d", len(got))
	}
}

func TestKnowledgeCueFromPrefetch_ReformatsWithLiveKbToolsAndMemoryGrounded(t *testing.T) {
	t.Parallel()
	prefetch := &TurnCuePrefetch{
		knowledge: &prefetchedKnowledgeCue{
			query: "deployment checklist",
			collections: []biz.KnowledgeCollection{
				{ID: "col-1", Name: "Ops", DocumentCount: 3, ChunkCount: 10},
			},
			chunks: nil,
			hasRaw: true,
			cue:    emptyRetrievalNoHuntPointer,
		},
	}
	ctx := WithTurnCuePrefetch(context.Background(), prefetch)

	// When knowledge_intent promotes knowledge_search onto the tool face (kbTools=true),
	// prefetched raw data must re-format to emptyRetrievalToolPointer instead of stale NoHuntPointer.
	cueTool, _, hit := knowledgeCueFromPrefetch(ctx, "deployment checklist", true, true, false, false)
	if !hit || cueTool != emptyRetrievalToolPointer {
		t.Fatalf("expected emptyRetrievalToolPointer when kbTools=true, hit=%v cue=%q", hit, cueTool)
	}

	// When MemoryInject grounds L3 memory (memoryGrounded=true), re-format must mention L2+L3 memory.
	cueMem, _, hit := knowledgeCueFromPrefetch(ctx, "deployment checklist", true, false, false, true)
	if !hit || !strings.Contains(cueMem, "Matching memory facts were already injected") {
		t.Fatalf("expected memory-grounded note, hit=%v cue=%q", hit, cueMem)
	}
}

func TestContextCompressionHook_DropsOversizedTailCuesBeforeEvictingCurrentUserTurn(t *testing.T) {
	t.Parallel()
	ag := biz.Agent{
		ID:            "ag-1",
		AgentKey:      "specialist",
		ContextWindow: 200,
		Settings:      &biz.AgentRuntimeSettings{HardTriggerRatio: 0.8},
	}
	hook := newContextCompressionBeforeHook(ag, TRPCBuilderDeps{})
	if hook == nil {
		t.Fatal("expected compression hook")
	}
	bigTail := strings.Repeat("reference context block ", 60) // ~360 tokens > 200 window
	args := &trpcmodel.BeforeModelArgs{
		Request: &trpcmodel.Request{
			Messages: []trpcmodel.Message{
				trpcmodel.NewSystemMessage("You are a helpful assistant."),
				trpcmodel.NewUserMessage("Please answer my current question."),
				asDynamicCue(knowledgeCueMarker + bigTail),
			},
		},
	}
	ctx := llmcontext.ContextWithWindow(context.Background(), 200)
	runCompressionHook(t, hook, ctx, ag, args)

	foundUser := false
	for _, m := range args.Request.Messages {
		if m.Role == trpcmodel.RoleUser && !isDynamicCueMessage(m) && strings.Contains(m.Content, "current question") {
			foundUser = true
		}
	}
	if !foundUser {
		t.Fatalf("current user turn was evicted despite droppable tail cues: %+v", args.Request.Messages)
	}
}
