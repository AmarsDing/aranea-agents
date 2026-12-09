package agent

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/decision"
	"aranea-agents/internal/decide"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	trpcmodel "trpc.group/trpc-go/trpc-agent-go/model"
	trpcsession "trpc.group/trpc-go/trpc-agent-go/session"
)

// recallStubDecider answers recall_need with a fixed recall probability in
// both option orders and counts model calls.
type recallStubDecider struct {
	recall float64
	calls  atomic.Int32
}

func (s *recallStubDecider) Decide(_ context.Context, _ map[string]any, qs []decide.Question) (map[string]decide.Answer, error) {
	s.calls.Add(1)
	out := make(map[string]decide.Answer, len(qs))
	for _, q := range qs {
		probs := map[string]float64{decide.RecallKeyRecall: s.recall, decide.RecallKeyNoRecall: 1 - s.recall}
		p, conf := decide.ApplyTemperatureCalibration(probs, 1.0)
		out[q.ID] = decide.Answer{Probabilities: p, Confidence: conf, Source: decide.AnswerSourceSystemOne, Backend: "stub", Calibrated: true}
	}
	return out, nil
}

func activeRecallGate(dec decide.Decider) *decide.LiveRecallGate {
	return &decide.LiveRecallGate{
		Enabled:             true,
		HasCalibration:      true,
		MinSkipConfidence:   decide.DefaultRecallSkipMinConfidence,
		MinRecallConfidence: decide.DefaultRecallKeepMinConfidence,
		Timeout:             time.Second,
		Decider:             dec,
	}
}

func TestResolveRecallGate_InactiveGateKeepsRuleAndCallsNothing(t *testing.T) {
	stub := &recallStubDecider{recall: 0.001}
	off := activeRecallGate(stub)
	off.Enabled = false
	for msg, wantSkip := range map[string]bool{"你好": true, "帮我写一份周报": false, "谢谢": false} {
		for _, g := range []*decide.LiveRecallGate{nil, off} {
			v := resolveRecallGate(context.Background(), g, msg)
			if v.skip != wantSkip || v.source != recallGateSourceRule || v.incumbent != wantSkip {
				t.Fatalf("%q: inactive gate must keep the rule verdict (%v), got %+v", msg, wantSkip, v)
			}
		}
	}
	if n := stub.calls.Load(); n != 0 {
		t.Fatalf("inactive gate must not call the model, got %d calls", n)
	}
}

func TestResolveRecallGate_JEVSkipsChitchatTheRuleMisses(t *testing.T) {
	t.Setenv(decide.EnvJEVRecallGateMode, decide.RecallGateModeBoth)
	stub := &recallStubDecider{recall: 0.001}
	v := resolveRecallGate(context.Background(), activeRecallGate(stub), "哈哈好的，辛苦了")
	if v.incumbent {
		t.Fatal("precondition: the rule does not treat this as chit-chat")
	}
	if !v.skip || v.source != recallGateSourceJEV || v.jev == nil {
		t.Fatalf("confident consistent no_recall must skip recall, got %+v", v)
	}
}

func TestResolveRecallGate_JEVMayNotSkipTaskOrExplicitMemoryTurns(t *testing.T) {
	t.Setenv(decide.EnvJEVRecallGateMode, decide.RecallGateModeBoth)
	stub := &recallStubDecider{recall: 0.001} // model insists on no_recall
	gate := activeRecallGate(stub)

	task := resolveRecallGate(context.Background(), gate, "帮我排查一下服务器告警")
	if task.skip || task.source != recallGateSourceRule || task.reason != "task_signal_guard" {
		t.Fatalf("task turns keep their memory obligation, got %+v", task)
	}
	cue := resolveRecallGate(context.Background(), gate, "还记得我上次说的预算吗")
	if cue.skip || cue.source != recallGateSourceRule || cue.reason != "explicit_memory_cue_guard" {
		t.Fatalf("explicit references to the past keep recall, got %+v", cue)
	}
}

func TestResolveRecallGate_JEVRecallsOnTurnTheRuleSkips(t *testing.T) {
	stub := &recallStubDecider{recall: 0.999}
	v := resolveRecallGate(context.Background(), activeRecallGate(stub), "我刚才提到的那个客户叫什么")
	if !v.incumbent {
		t.Fatal("precondition: the rule skips this turn")
	}
	if v.skip || v.source != recallGateSourceJEV {
		t.Fatalf("confident recall must override a rule skip, got %+v", v)
	}
}

func TestResolveRecallGate_LowConfidenceKeepsRule(t *testing.T) {
	t.Setenv(decide.EnvJEVRecallGateMode, decide.RecallGateModeBoth)
	stub := &recallStubDecider{recall: 0.3} // no_recall but far below the skip floor
	v := resolveRecallGate(context.Background(), activeRecallGate(stub), "哈哈好的，辛苦了")
	if v.skip || v.source != recallGateSourceRule || v.reason != "below_confidence_floor" {
		t.Fatalf("unsure model must leave the rule in charge, got %+v", v)
	}
	if v.jev == nil {
		t.Fatal("the model answer must still be kept for shadow pairing")
	}
}

func recallGateTestDeps(gate *decide.LiveRecallGate) (TRPCBuilderDeps, biz.Agent) {
	ag := biz.Agent{
		ID: "ag-recall-gate",
		Settings: &biz.AgentRuntimeSettings{
			MemoryEnabled:   true,
			L2RecallEnabled: true,
			L3Enabled:       true,
			L0InjectL3:      true,
		},
	}
	deps := TRPCBuilderDeps{
		TRPCModelRouteDeps: TRPCModelRouteDeps{Provider: "openai", Model: "gpt-4o-mini"},
		TRPCMemoryKnowledgeDeps: TRPCMemoryKnowledgeDeps{
			MemoryCompositeRecall: compositeRecallStub{hits: []biz.CompositeRecallHit{{
				Layer: "L3", Line: "用户偏好周报用三段式", Score: 0.91, FactID: "fact-pref-1", FactKind: "preference",
			}}},
			RecallGate: gate,
		},
	}
	return deps, ag
}

func recallGateTestCtx() context.Context {
	inv := &trpcagent.Invocation{Session: &trpcsession.Session{ID: "sess-rg-1", UserID: "u-rg-1"}}
	return trpcagent.NewInvocationContext(context.Background(), inv)
}

func TestBuildRuntimeMemoryCue_LiveRecallGateSuppressesRecallOnChitchat(t *testing.T) {
	t.Setenv(decide.EnvJEVRecallGateMode, decide.RecallGateModeBoth)
	msgs := []trpcmodel.Message{trpcmodel.NewUserMessage("哈哈好的，辛苦了")}

	// Control: without the live gate the rule recalls on this turn.
	depsOff, ag := recallGateTestDeps(nil)
	t.Setenv(decide.EnvJEVLiveRecallGate, "")
	resOff, fresh := buildRuntimeMemoryCue(recallGateTestCtx(), depsOff, ag, msgs)
	if !fresh || !strings.Contains(resOff.RecallCue, "三段式") {
		t.Fatalf("control: rule path must recall, got %q", resOff.RecallCue)
	}
	if resOff.recallGate == nil || resOff.recallGate.source != recallGateSourceRule {
		t.Fatalf("control: verdict must be recorded as rule, got %+v", resOff.recallGate)
	}

	stub := &recallStubDecider{recall: 0.001}
	depsOn, ag := recallGateTestDeps(activeRecallGate(stub))
	resOn, fresh := buildRuntimeMemoryCue(recallGateTestCtx(), depsOn, ag, msgs)
	if !fresh {
		t.Fatal("expected a fresh build")
	}
	if resOn.RecallCue != "" || resOn.ProfileCue != "" || len(resOn.InjectedFactIDs) != 0 {
		t.Fatalf("live gate skip must suppress long-term memory, got recall=%q profile=%q ids=%v", resOn.RecallCue, resOn.ProfileCue, resOn.InjectedFactIDs)
	}
	if resOn.recallGate == nil || resOn.recallGate.source != recallGateSourceJEV || !resOn.recallGate.skip {
		t.Fatalf("verdict must be recorded as a JEV skip, got %+v", resOn.recallGate)
	}
	if n := stub.calls.Load(); n != 2 {
		t.Fatalf("one evaluation = two option orders, got %d model calls", n)
	}
}

func TestPrefetchRecallVerdictIsReusedByInject(t *testing.T) {
	t.Setenv(decide.EnvJEVRecallGateMode, decide.RecallGateModeBoth)
	stub := &recallStubDecider{recall: 0.001}
	deps, ag := recallGateTestDeps(activeRecallGate(stub))
	const msg = "哈哈好的，辛苦了"

	prefetch := PrefetchTurnCues(context.Background(), deps, ag, msg, "sess-rg-1", "u-rg-1", "")
	if prefetch.recallGate == nil || !prefetch.recallGate.skip {
		t.Fatalf("prefetch must carry the gate verdict, got %+v", prefetch.recallGate)
	}
	if prefetch.memory != nil {
		t.Fatalf("a skipped turn must not prefetch memory, got %+v", prefetch.memory)
	}
	ctx := WithTurnCuePrefetch(recallGateTestCtx(), prefetch)
	if turnCuePrefetchFromContext(ctx) == nil {
		t.Fatal("a verdict-only prefetch must still be attached to ctx")
	}
	res, _ := buildRuntimeMemoryCue(ctx, deps, ag, []trpcmodel.Message{trpcmodel.NewUserMessage(msg)})
	if res.RecallCue != "" {
		t.Fatalf("inject must honor the prefetch verdict, got %q", res.RecallCue)
	}
	if n := stub.calls.Load(); n != 2 {
		t.Fatalf("the model must be asked once per turn (2 orders), got %d calls", n)
	}
}

func TestEmitRecallNeedShadow_RecordsModelInputOnlyAndLiveOutcome(t *testing.T) {
	c := &routeShadowCaptureCollector{}
	rec := decide.NewRecorder(c, nil)
	rt := biz.MemoryRuntimeContext{AgentID: "ag-1", UserID: "u-1", Workspace: "ws-1"}
	jev := decide.Answer{Probabilities: map[string]float64{"recall": 0.01, "no_recall": 0.99}, Confidence: 0.92, Backend: "stub", Source: decide.AnswerSourceSystemOne}
	v := &recallGateVerdict{message: "哈哈好的，辛苦了", skip: true, incumbent: false, source: recallGateSourceJEV, reason: "jev_live_approved", jev: &jev}

	t.Setenv("ARANEA_MEM_SHADOW", "")
	emitRecallNeedShadow(context.Background(), rec, rt, "sess-1", v)
	if len(c.recs) != 0 {
		t.Fatalf("shadow must be off by default, got %d records", len(c.recs))
	}

	t.Setenv("ARANEA_MEM_SHADOW", "on")
	emitRecallNeedShadow(context.Background(), rec, rt, "sess-1", v)
	emitRecallNeedShadow(context.Background(), rec, rt, "sess-1", nil) // nil verdict is a no-op
	if len(c.recs) != 1 {
		t.Fatalf("want exactly 1 record, got %d", len(c.recs))
	}
	r := c.recs[0]
	if err := r.Validate(); err != nil {
		t.Fatalf("invalid M80 record: %v", err)
	}
	if r.Category != decision.CategoryMemoryShadow || r.Outcome != "q=recall_need;k=recall" {
		t.Fatalf("unexpected record: category=%q outcome=%q", r.Category, r.Outcome)
	}
	shadow := r.Metadata["shadow"].(map[string]any)
	state := shadow["state"].(map[string]any)
	if len(state) != 1 || state["user_message"] != "哈哈好的，辛苦了" {
		t.Fatalf("state must be exactly the model input (no incumbent hints), got %#v", state)
	}
	if _, ok := shadow["jev"]; !ok {
		t.Fatalf("the already-computed model answer must be recorded: %#v", shadow)
	}
	live, ok := shadow["live"].(map[string]any)
	if !ok || live["source"] != recallGateSourceJEV || live["final"] != "no_recall" || live["reason"] != "jev_live_approved" {
		t.Fatalf("live outcome missing or wrong: %#v", shadow["live"])
	}
}

func TestHasExplicitMemoryCue(t *testing.T) {
	for msg, want := range map[string]bool{
		"还记得我上次说的预算吗":                    true,
		"按老规矩来":                          true,
		"What did I tell you last time?": true,
		"我的生日是哪天":                        true,
		"哈哈好的":                           false,
		"法国的首都是哪里":                       false,
		"thanks":                         false,
	} {
		if got := hasExplicitMemoryCue(msg); got != want {
			t.Errorf("hasExplicitMemoryCue(%q) = %v, want %v", msg, got, want)
		}
	}
}

func TestResolveRecallGate_AddOnlyModeNeverSkips(t *testing.T) {
	t.Setenv(decide.EnvJEVRecallGateMode, "")
	stub := &recallStubDecider{recall: 0.004}
	v := resolveRecallGate(context.Background(), activeRecallGate(stub), "哈哈好的，辛苦了")
	if v.skip || v.source != recallGateSourceRule || v.reason != "add_only_rule_recalls" {
		t.Fatalf("default add_only mode must keep recall: %+v", v)
	}
	if stub.calls.Load() != 0 {
		t.Fatal("when the rule already recalls, add_only must not ask the model")
	}
	// The model may still add recall where the rule skips.
	add := resolveRecallGate(context.Background(), activeRecallGate(&recallStubDecider{recall: 0.99}), "我刚才提到的那个客户叫什么")
	if add.skip || add.source != recallGateSourceJEV {
		t.Fatalf("add direction must stay available: %+v", add)
	}
}
