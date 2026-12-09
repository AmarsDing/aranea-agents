package agent

import (
	"context"
	"strings"
	"testing"

	"aranea-agents/internal/agent/callbacks"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/decision"
	"aranea-agents/internal/decide"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	trpcmodel "trpc.group/trpc-go/trpc-agent-go/model"
	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

func TestEmitProdMemoryRouteShadow_StateCarriesOnlyModelInput(t *testing.T) {
	t.Setenv("ARANEA_MEM_SHADOW", "on")
	c := &routeShadowCaptureCollector{}
	rec := decide.NewRecorder(c, nil)
	id := emitProdMemoryRouteShadow(context.Background(), rec, biz.MemoryRuntimeContext{}, "sess-1", "按时间顺序告诉我上次报错是什么时候", false)
	if id == "" || len(c.recs) != 1 {
		t.Fatalf("expected one record and a correlation id, got id=%q recs=%d", id, len(c.recs))
	}
	shadow := c.recs[0].Metadata["shadow"].(map[string]any)
	state := shadow["state"].(map[string]any)
	if len(state) != 1 || state["user_message"] == nil {
		t.Fatalf("state must hold only user_message, got %v", state)
	}
	live, ok := shadow["live"].(map[string]any)
	if !ok || live["lexical_modes"] == nil {
		t.Fatalf("incumbent intermediates must move to the audit-only live field: %v", shadow)
	}
	if shadow["correlation_id"] != id {
		t.Fatalf("returned id %q must match the record %v", id, shadow["correlation_id"])
	}
}

func TestBigramContainment_CJKAndAnnotations(t *testing.T) {
	fact := charBigrams(stripFactAnnotations("[记于 2026-12-01 · 6 天前] 用户女儿朵朵周二周四上钢琴课"))
	used := charBigrams("朵朵的钢琴课在周二和周四。")
	unused := charBigrams("今天北京天气晴。")
	if got := bigramContainment(fact, used); got < 0.3 {
		t.Fatalf("a reply restating the fact must overlap, got %.3f", got)
	}
	if got := bigramContainment(fact, unused); got > 0.1 {
		t.Fatalf("an unrelated reply must not overlap, got %.3f", got)
	}
	if got := bigramContainment(map[string]struct{}{}, used); got != 0 {
		t.Fatalf("empty fact must score 0, got %v", got)
	}
}

func finalResponse(text string) *trpcmodel.Response {
	return &trpcmodel.Response{
		Done:    true,
		Choices: []trpcmodel.Choice{{Message: trpcmodel.Message{Role: trpcmodel.RoleAssistant, Content: text}}},
	}
}

func outcomeRecords(c *routeShadowCaptureCollector) []decision.Record {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []decision.Record
	for _, r := range c.recs {
		if r.Category == decision.CategoryJEVOutcome {
			out = append(out, r)
		}
	}
	return out
}

func TestMemoryUseOutcomeHook_LabelsShadowPairsOncePerInvocation(t *testing.T) {
	t.Setenv("ARANEA_MEM_SHADOW", "on")
	t.Setenv("ARANEA_JEV_URL", "")
	c := &routeShadowCaptureCollector{}
	hook := newMemoryUseOutcomeAfterHook(TRPCBuilderDeps{TRPCToolAssemblyDeps: TRPCToolAssemblyDeps{DecisionCollector: c}}).(callbacks.AfterModelHook)

	inv := trpcagent.NewInvocation()
	ctx := trpcagent.NewInvocationContext(context.Background(), inv)
	rememberMemoryShadowCorrIDs(ctx, "rm-1", "", "rn-1")
	rememberInjectedFactLines(ctx, []biz.CompositeRecallHit{
		{FactID: "f-1", Line: "[L3] 用户女儿朵朵周二周四上钢琴课"},
		{FactID: "f-2", Line: "[L3] 用户对花生过敏"},
		{FactID: "f-dropped", Line: "[L3] 被预算裁掉的事实"},
	}, []string{"f-1", "f-2"})

	// A tool-call response or a partial chunk is not the final answer.
	toolResp := finalResponse("")
	toolResp.Choices[0].Message.ToolCalls = []trpcmodel.ToolCall{{ID: "t1", Type: "function", Function: trpcmodel.FunctionDefinitionParam{Name: "memory_search"}}}
	_, _ = hook.HandleAfterModel(ctx, &trpcmodel.AfterModelArgs{Response: toolResp})
	partial := finalResponse("朵朵")
	partial.IsPartial = true
	_, _ = hook.HandleAfterModel(ctx, &trpcmodel.AfterModelArgs{Response: partial})
	if n := len(outcomeRecords(c)); n != 0 {
		t.Fatalf("no outcome before the final answer, got %d", n)
	}

	_, _ = hook.HandleAfterModel(ctx, &trpcmodel.AfterModelArgs{Response: finalResponse("朵朵的钢琴课在周二和周四。")})
	_, _ = hook.HandleAfterModel(ctx, &trpcmodel.AfterModelArgs{Response: finalResponse("再说一遍")})
	recs := outcomeRecords(c)
	if len(recs) != 1 {
		t.Fatalf("exactly one outcome per invocation, got %d", len(recs))
	}
	if err := recs[0].Validate(); err != nil {
		t.Fatalf("outcome record invalid: %v", err)
	}
	payload := recs[0].Metadata["outcome"].(map[string]any)
	ids := payload["correlation_ids"].([]string)
	if len(ids) != 2 || ids[0] != "rm-1" || ids[1] != "rn-1" {
		t.Fatalf("correlation ids = %v", ids)
	}
	facts := payload["detail"].(map[string]any)["facts"].([]map[string]any)
	if len(facts) != 2 {
		t.Fatalf("only budget-surviving facts are labelled, got %v", facts)
	}
	byID := map[string]float64{}
	for _, f := range facts {
		byID[f["fact_id"].(string)] = f["overlap"].(float64)
	}
	if byID["f-1"] <= byID["f-2"] || byID["f-2"] > 0.1 {
		t.Fatalf("used fact must outscore unused fact: %v", byID)
	}
}

func TestMemoryUseOutcomeHook_OffWithoutShadowEnv(t *testing.T) {
	t.Setenv("ARANEA_MEM_SHADOW", "")
	c := &routeShadowCaptureCollector{}
	hook := newMemoryUseOutcomeAfterHook(TRPCBuilderDeps{TRPCToolAssemblyDeps: TRPCToolAssemblyDeps{DecisionCollector: c}}).(callbacks.AfterModelHook)
	inv := trpcagent.NewInvocation()
	ctx := trpcagent.NewInvocationContext(context.Background(), inv)
	rememberMemoryShadowCorrIDs(ctx, "rn-1")
	rememberInjectedFactLines(ctx, []biz.CompositeRecallHit{{FactID: "f-1", Line: "x"}}, []string{"f-1"})
	_, _ = hook.HandleAfterModel(ctx, &trpcmodel.AfterModelArgs{Response: finalResponse("x")})
	if n := len(outcomeRecords(c)); n != 0 {
		t.Fatalf("shadow env off must emit nothing, got %d", n)
	}
	if newMemoryUseOutcomeAfterHook(TRPCBuilderDeps{}) != nil {
		t.Fatal("no collector, no hook")
	}
}

func TestToolCallOutcome_LabelsToolShadowWithCalledTools(t *testing.T) {
	t.Setenv("ARANEA_JEV_SHADOW", "on")
	t.Setenv("ARANEA_JEV_URL", "")
	c := &routeShadowCaptureCollector{}
	deps := TRPCBuilderDeps{TRPCToolAssemblyDeps: TRPCToolAssemblyDeps{DecisionCollector: c}}
	capture := newCalledToolsCaptureAfterHook(deps).(callbacks.AfterToolHook)
	after := newToolCallOutcomeAfterAgentHook(deps).(callbacks.AfterAgentHook)

	inv := trpcagent.NewInvocation()
	ctx := trpcagent.NewInvocationContext(context.Background(), inv)

	// Tools called before any tool shadow was emitted are not tracked.
	_, _ = capture.HandleAfterTool(ctx, &trpctool.AfterToolArgs{ToolName: "early_tool"})

	appendToolShadowCorrID(inv, "tool-corr")
	appendToolShadowCorrID(inv, "tool-corr")
	appendToolShadowCorrID(inv, "mcp-corr")
	for _, name := range []string{"knowledge_search", "web_fetch", "knowledge_search"} {
		_, _ = capture.HandleAfterTool(ctx, &trpctool.AfterToolArgs{ToolName: name})
	}
	_, _ = after.HandleAfterAgent(ctx, &trpcagent.AfterAgentArgs{})
	_, _ = after.HandleAfterAgent(ctx, &trpcagent.AfterAgentArgs{})

	recs := outcomeRecords(c)
	if len(recs) != 1 {
		t.Fatalf("exactly one tool outcome per invocation, got %d", len(recs))
	}
	payload := recs[0].Metadata["outcome"].(map[string]any)
	if ids := payload["correlation_ids"].([]string); len(ids) != 2 {
		t.Fatalf("both tool and mcp pairs must be labelled once each, got %v", ids)
	}
	tools := payload["detail"].(map[string]any)["tools"].([]string)
	if len(tools) != 2 || tools[0] != "knowledge_search" || tools[1] != "web_fetch" {
		t.Fatalf("called tools = %v", tools)
	}
}

func TestToolCallOutcome_NoShadowNoOutcome(t *testing.T) {
	t.Setenv("ARANEA_JEV_SHADOW", "on")
	c := &routeShadowCaptureCollector{}
	after := newToolCallOutcomeAfterAgentHook(TRPCBuilderDeps{TRPCToolAssemblyDeps: TRPCToolAssemblyDeps{DecisionCollector: c}}).(callbacks.AfterAgentHook)
	inv := trpcagent.NewInvocation()
	ctx := trpcagent.NewInvocationContext(context.Background(), inv)
	_, _ = after.HandleAfterAgent(ctx, &trpcagent.AfterAgentArgs{})
	if n := len(outcomeRecords(c)); n != 0 {
		t.Fatalf("an invocation without tool shadow must not emit an outcome, got %d", n)
	}
}

func TestOutcomeLabels_ClonedChildDoesNotLabelParent(t *testing.T) {
	t.Setenv("ARANEA_MEM_SHADOW", "on")
	t.Setenv("ARANEA_JEV_SHADOW", "on")
	t.Setenv("ARANEA_JEV_URL", "")
	c := &routeShadowCaptureCollector{}
	deps := TRPCBuilderDeps{TRPCToolAssemblyDeps: TRPCToolAssemblyDeps{DecisionCollector: c}}
	memHook := newMemoryUseOutcomeAfterHook(deps).(callbacks.AfterModelHook)
	capture := newCalledToolsCaptureAfterHook(deps).(callbacks.AfterToolHook)
	after := newToolCallOutcomeAfterAgentHook(deps).(callbacks.AfterAgentHook)

	parent := trpcagent.NewInvocation()
	pctx := trpcagent.NewInvocationContext(context.Background(), parent)
	rememberMemoryShadowCorrIDs(pctx, "rn-parent")
	rememberInjectedFactLines(pctx, []biz.CompositeRecallHit{{FactID: "f-1", Line: "用户对花生过敏"}}, []string{"f-1", "f-profile"})
	appendToolShadowCorrID(parent, "tool-parent")

	child := parent.Clone()
	cctx := trpcagent.NewInvocationContext(context.Background(), child)
	_, _ = capture.HandleAfterTool(cctx, &trpctool.AfterToolArgs{ToolName: "child_only_tool"})
	_, _ = memHook.HandleAfterModel(cctx, &trpcmodel.AfterModelArgs{Response: finalResponse("子任务完成")})
	_, _ = after.HandleAfterAgent(cctx, &trpcagent.AfterAgentArgs{})
	if n := len(outcomeRecords(c)); n != 0 {
		t.Fatalf("a cloned child must not label the parent's pairs, got %d", n)
	}

	_, _ = capture.HandleAfterTool(pctx, &trpctool.AfterToolArgs{ToolName: "parent_tool"})
	_, _ = memHook.HandleAfterModel(pctx, &trpcmodel.AfterModelArgs{Response: finalResponse("记得你对花生过敏。")})
	_, _ = after.HandleAfterAgent(pctx, &trpcagent.AfterAgentArgs{})
	recs := outcomeRecords(c)
	if len(recs) != 2 {
		t.Fatalf("parent must emit one memory and one tool outcome, got %d", len(recs))
	}
	for _, r := range recs {
		detail := r.Metadata["outcome"].(map[string]any)["detail"].(map[string]any)
		if tools, ok := detail["tools"].([]string); ok && (len(tools) != 1 || tools[0] != "parent_tool") {
			t.Fatalf("child tools leaked into the parent label: %v", tools)
		}
		if n, ok := detail["facts_without_text"].(int); ok && n != 1 {
			t.Fatalf("the profile-only fact must be counted as without text, got %d", n)
		}
	}
}

func TestEmitRecallBatchShadow_RouteAndCandidateQuestions(t *testing.T) {
	t.Setenv("ARANEA_MEM_SHADOW", "on")
	t.Setenv("ARANEA_JEV_URL", "")
	c := &routeShadowCaptureCollector{}
	rec := decide.NewRecorder(c, nil)
	hits := []biz.CompositeRecallHit{
		{FactID: "f-1", Line: "[L3] 用户女儿朵朵周二周四上钢琴课", Score: 0.71},
		{FactID: "f-2", Line: "[L3] 用户对花生过敏", Score: 0.31},
	}
	all := func(biz.CompositeRecallHit) bool { return true }
	id := emitRecallBatchShadow(context.Background(), rec, biz.MemoryRuntimeContext{}, "s-1", "turn-1", "按时间顺序说说朵朵的钢琴课安排", hits, all)
	if id == "" || len(c.recs) != 1 {
		t.Fatalf("want one batch, got id=%q recs=%d", id, len(c.recs))
	}
	sh := c.recs[0].Metadata["shadow"].(map[string]any)
	state := sh["state"].(map[string]any)
	if state["candidate_0"] == nil || state["candidate_1"] == nil || state["user_message"] == nil {
		t.Fatalf("state must carry message and candidates: %v", state)
	}
	if s, _ := state["candidate_0"].(string); strings.Contains(s, "[L3]") {
		t.Fatalf("annotations must be stripped from candidates: %q", s)
	}
	inc := sh["incumbent"].(map[string]decide.Incumbent)
	if inc[decide.QRouteTime].Key != "time_order" {
		t.Fatalf("lexical analysis must mark the time question: %+v", inc[decide.QRouteTime])
	}
	if inc[decide.InstanceID(decide.QEvidenceRelevant, 1)].Key != "relevant" {
		t.Fatalf("injected candidates are the incumbent's relevant set: %+v", inc)
	}
	if inc[decide.QEvidenceEnough].Key != "enough" {
		t.Fatalf("top score 0.71 is above the 0.55 threshold: %+v", inc[decide.QEvidenceEnough])
	}
	if _, ok := inc[decide.InstanceID(decide.QEvidenceNovel, 0)]; ok {
		t.Fatal("novelty has no incumbent")
	}

	// No hits: route questions only.
	c2 := &routeShadowCaptureCollector{}
	emitRecallBatchShadow(context.Background(), decide.NewRecorder(c2, nil), biz.MemoryRuntimeContext{}, "s-1", "turn-2", "你好呀", nil, nil)
	qs := c2.recs[0].Metadata["shadow"].(map[string]any)["questions"].([]decide.Question)
	if len(qs) != 5 {
		t.Fatalf("without candidates only the 5 global questions remain, got %d", len(qs))
	}

	// Same message on another turn: a different batch. A hit the budget
	// dropped is still asked about but gets no incumbent verdict.
	c3 := &routeShadowCaptureCollector{}
	onlyFirst := func(h biz.CompositeRecallHit) bool { return h.FactID == "f-1" }
	id2 := emitRecallBatchShadow(context.Background(), decide.NewRecorder(c3, nil), biz.MemoryRuntimeContext{}, "s-1", "turn-3", "按时间顺序说说朵朵的钢琴课安排", hits, onlyFirst)
	if id2 == id {
		t.Fatal("a repeated message on a new turn must get its own batch id")
	}
	inc3 := c3.recs[0].Metadata["shadow"].(map[string]any)["incumbent"].(map[string]decide.Incumbent)
	if _, ok := inc3[decide.InstanceID(decide.QEvidenceRelevant, 1)]; ok {
		t.Fatal("a budget-dropped hit must not be labelled relevant")
	}
	if inc3[decide.InstanceID(decide.QEvidenceRelevant, 0)].Key != "relevant" {
		t.Fatalf("injected hit keeps its verdict: %+v", inc3)
	}
}
