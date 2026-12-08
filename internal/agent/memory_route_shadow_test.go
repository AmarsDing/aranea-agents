package agent

import (
	"context"
	"strings"
	"sync"
	"testing"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/decision"
	"aranea-agents/internal/decide"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	trpcmodel "trpc.group/trpc-go/trpc-agent-go/model"
	trpcsession "trpc.group/trpc-go/trpc-agent-go/session"
)

type routeShadowCaptureCollector struct {
	mu   sync.Mutex
	recs []decision.Record
}

func (c *routeShadowCaptureCollector) Emit(_ context.Context, r decision.Record) {
	c.mu.Lock()
	c.recs = append(c.recs, r)
	c.mu.Unlock()
}

func TestProdRouteModeFromQuery_MapsAllCoreModes(t *testing.T) {
	key, _, _ := prodRouteModeFromQuery("你好", true)
	if key != "no_recall" {
		t.Fatalf("chitchat key = %q, want no_recall", key)
	}
	key, _, _ = prodRouteModeFromQuery("按时间顺序列出我去年换工作的经历", false)
	if key != "chronological" {
		t.Fatalf("chronological key = %q", key)
	}
	key, _, _ = prodRouteModeFromQuery("我一共去过多少个城市？", false)
	if key != "aggregate" {
		t.Fatalf("aggregate key = %q", key)
	}
	key, _, modes := prodRouteModeFromQuery("我叫什么名字", false)
	if key != "direct_lookup" || len(modes) != 0 {
		t.Fatalf("direct_lookup key=%q modes=%v", key, modes)
	}
}

func TestEmitProdMemoryRouteShadow_GatedByEnvAndValidM80(t *testing.T) {
	c := &routeShadowCaptureCollector{}
	rec := decide.NewRecorder(c, nil)
	rt := biz.MemoryRuntimeContext{AgentID: "ag-1", UserID: "u-1", Workspace: "ws-1"}

	// Default off: emits nothing.
	t.Setenv("ARANEA_MEM_SHADOW", "")
	emitProdMemoryRouteShadow(context.Background(), rec, rt, "sess-1", "你好", true)
	if len(c.recs) != 0 {
		t.Fatalf("expected 0 records when env off, got %d", len(c.recs))
	}

	// Enabled: emits valid M80 memory_shadow record.
	t.Setenv("ARANEA_MEM_SHADOW", "on")
	emitProdMemoryRouteShadow(context.Background(), rec, rt, "sess-1", "按时间顺序告诉我上次报错是什么时候", false)
	if len(c.recs) != 1 {
		t.Fatalf("expected 1 record when env on, got %d", len(c.recs))
	}
	r := c.recs[0]
	if err := r.Validate(); err != nil {
		t.Fatalf("invalid M80 record: %v", err)
	}
	if r.Category != decision.CategoryMemoryShadow {
		t.Fatalf("category = %q, want memory_shadow", r.Category)
	}
	if !strings.HasPrefix(r.Outcome, "q=route_mode;k=") {
		t.Fatalf("unexpected outcome: %q", r.Outcome)
	}
}

func TestMultimodalMemoryOriginalImageInjectionAndVisionGuard(t *testing.T) {
	if !modelSupportsVision("openai", "gpt-4o-mini") || !modelSupportsVision("google", "gemini-2.5-pro") {
		t.Fatalf("expected vision models detected as vision-capable")
	}
	if modelSupportsVision("deepseek", "deepseek-chat") || modelSupportsVision("deepseek", "deepseek-reasoner") {
		t.Fatalf("expected text-only deepseek models rejected for vision ContentParts")
	}

	// Build a trailing dynamic memory cue and verify original image bytes attach cleanly.
	msgs := []trpcmodel.Message{trpcmodel.NewUserMessage("上次那个架构图长什么样")}
	msgs = replaceDynamicCue(msgs, memoryInjectMarker, memoryInjectCueContent("<multimodal_memory>\n- [visual_observation artifact=art-1] 架构图\n</multimodal_memory>"))
	loader := func(_ context.Context, id string, _ int) (string, []byte, error) {
		if id == "art-1" {
			return "image/png", []byte{0x89, 0x50, 0x4e, 0x47}, nil
		}
		return "", nil, nil
	}
	attachMultimodalMemoryImages(context.Background(), msgs, []string{"art-1"}, loader, nil)
	last := msgs[len(msgs)-1]
	if len(last.ContentParts) != 2 || last.ContentParts[1].Type != trpcmodel.ContentTypeImage || last.ContentParts[1].Image == nil {
		t.Fatalf("expected text + original image ContentParts attached, got %+v", last.ContentParts)
	}
	if last.ContentParts[1].Image.Format != "png" || last.ContentParts[1].Image.Detail != "low" {
		t.Fatalf("unexpected image part metadata: %+v", last.ContentParts[1].Image)
	}
}

func TestBuildRuntimeMemoryCue_NoDuplicateMultimodalTextFromCompositeRecall(t *testing.T) {
	meta := biz.MergeFactMetadataJSON("", biz.FactMetadataEnvelope{
		SchemaVersion: 1,
		Modality:      biz.MemoryModalityImage,
		Domain:        biz.MemoryDomainMultimodal,
		Media:         []biz.MediaAttachmentMeta{{ArtifactID: "art-dup-1", Type: "image", Mime: "image/png", Index: 0}},
	})
	stub := compositeRecallStub{
		hits: []biz.CompositeRecallHit{{
			Layer:        "L3",
			Line:         "Q3 延迟告警截图显示 p95 飙升至 1850ms",
			Score:        0.92,
			FactID:       "fact-vis-1",
			FactKind:     biz.FactKindVisualObs,
			MetadataJSON: meta,
		}},
	}
	ag := biz.Agent{
		ID: "ag-mm-dedup",
		Settings: &biz.AgentRuntimeSettings{
			MemoryEnabled:   true,
			L2RecallEnabled: true,
			L3Enabled:       true,
			L0InjectL3:      true,
		},
	}
	deps := TRPCBuilderDeps{
		TRPCModelRouteDeps: TRPCModelRouteDeps{
			Provider: "openai",
			Model:    "gpt-4o-mini",
		},
		TRPCMemoryKnowledgeDeps: TRPCMemoryKnowledgeDeps{
			MemoryCompositeRecall: stub,
		},
	}
	inv := &trpcagent.Invocation{
		Session: &trpcsession.Session{ID: "sess-mm-1", UserID: "u-mm-1"},
	}
	ctx := trpcagent.NewInvocationContext(context.Background(), inv)
	msgs := []trpcmodel.Message{trpcmodel.NewUserMessage("上次 Q3 延迟告警截图里 p95 是多少？")}

	res, fresh := buildRuntimeMemoryCue(ctx, deps, ag, msgs)
	if !fresh {
		t.Fatal("expected fresh recall")
	}
	if len(res.MultimodalArtifactIDs) != 1 || res.MultimodalArtifactIDs[0] != "art-dup-1" {
		t.Fatalf("expected ArtifactID preserved for VLM image attachment, got %v", res.MultimodalArtifactIDs)
	}
	if strings.Count(res.RecallCue, "1850ms") != 1 {
		t.Fatalf("expected visual fact text injected exactly once (no duplicate <multimodal_memory>), got:\n%s", res.RecallCue)
	}
	if strings.Contains(res.RecallCue, "<multimodal_memory>") {
		t.Fatalf("expected no redundant <multimodal_memory> wrapper when all hits already came from composite recall, got:\n%s", res.RecallCue)
	}
}
