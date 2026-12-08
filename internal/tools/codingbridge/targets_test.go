package codingbridge

import (
	"context"
	"testing"

	"aranea-agents/internal/biz/agentbridge"

	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

// richBridgeService 额外实现精灵派单增强、可派对象与接着做。
type richBridgeService struct {
	fakeBridgeService
	chatCallID, chatAgent string
	targets               *Targets
	continued             ContinueArgs
	continueCallID        string
}

func (f *richBridgeService) DispatchFromChat(_ context.Context, sessionID, toolCallID, agentKey, projectQuery, prompt string) (*agentbridge.DispatchResult, error) {
	f.gotSession, f.chatCallID, f.chatAgent, f.gotProject, f.gotPrompt = sessionID, toolCallID, agentKey, projectQuery, prompt
	return &agentbridge.DispatchResult{Task: &agentbridge.CodingTask{ID: "task-9", Status: agentbridge.StatusRunning},
		RouteReason: "选了 Codex：已登录，能直接干活"}, nil
}

func (f *richBridgeService) CodingTargetsForChat(context.Context, string) (*Targets, error) {
	return f.targets, nil
}

func (f *richBridgeService) ContinueTaskFromChat(_ context.Context, _ string, toolCallID string, args ContinueArgs) (*agentbridge.DispatchResult, error) {
	f.continued, f.continueCallID = args, toolCallID
	return &agentbridge.DispatchResult{Task: &agentbridge.CodingTask{ID: "task-10", Status: agentbridge.StatusRunning}}, nil
}

func withCallID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, trpctool.ContextKeyToolCallID{}, id)
}

func TestToolSet_RichServiceAddsTargetsAndContinue(t *testing.T) {
	ts := NewToolSet(&richBridgeService{})
	names := map[string]bool{}
	for _, tl := range ts.Tools(context.Background()) {
		names[tl.Declaration().Name] = true
	}
	for _, want := range []string{"dispatch_task", "check_task", "cancel_task", "list_targets", "continue_task"} {
		if !names[want] {
			t.Fatalf("tools = %v, missing %s", names, want)
		}
	}
}

func TestDispatchTask_AgentKeyOptionalAndCallIDForwarded(t *testing.T) {
	svc := &richBridgeService{}
	ts := NewToolSet(svc)
	res, err := toolByName(t, ts, "dispatch_task").Call(withCallID(invocationCtx("sess-1"), "call-7"),
		[]byte(`{"project_name":"aranea","task":"修复样式"}`))
	if err != nil {
		t.Fatal(err)
	}
	if svc.chatCallID != "call-7" || svc.chatAgent != "" || svc.gotProject != "aranea" {
		t.Fatalf("chat dispatch args = %q/%q/%q", svc.chatCallID, svc.chatAgent, svc.gotProject)
	}
	m := asMap(t, res)
	if m["task_id"] != "task-9" || m["route_reason"] != "选了 Codex：已登录，能直接干活" {
		t.Fatalf("result = %v", m)
	}
}

func TestListTargets_Envelope(t *testing.T) {
	svc := &richBridgeService{targets: &Targets{
		Agents: []Target{
			{AgentKey: "codex", Name: "Codex", Enabled: true, Readiness: "ready", Quota: "on_track", QuotaUsedPct: 30, QuotaWindow: "5h", ActiveTasks: 2},
			{AgentKey: "gemini", Name: "Gemini", Enabled: true, Readiness: "need_login", Quota: "unknown", QuotaUsedPct: -1},
		},
		Projects:         []Project{{Name: "aranea", Path: `E:\aranea`}},
		RecommendedAgent: "codex", RecommendReason: "选了 Codex",
	}}
	res, err := toolByName(t, NewToolSet(svc), "list_targets").Call(invocationCtx("sess-1"), []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	m := asMap(t, res)
	agents, _ := m["agents"].([]map[string]any)
	if len(agents) != 2 || m["recommended_agent_key"] != "codex" {
		t.Fatalf("envelope = %v", m)
	}
	if agents[0]["readiness"] != "已登录，能直接干活" || agents[0]["quota"] != "额度正常（5h 窗口已用 30%）" || agents[0]["busy"] != true {
		t.Fatalf("codex view = %v", agents[0])
	}
	if agents[1]["readiness"] != "需要先登录" || agents[1]["quota"] != nil {
		t.Fatalf("gemini view = %v", agents[1])
	}
}

func TestContinueTask_ArgsAndValidation(t *testing.T) {
	svc := &richBridgeService{}
	tool := toolByName(t, NewToolSet(svc), "continue_task")
	res, err := tool.Call(withCallID(invocationCtx("sess-1"), "call-8"),
		[]byte(`{"agent_key":"claude_code","task":"额度用完了，接着把测试补完"}`))
	if err != nil {
		t.Fatal(err)
	}
	if svc.continueCallID != "call-8" || svc.continued.AgentKey != "claude_code" || svc.continued.TaskID != "" {
		t.Fatalf("continue args = %+v %q", svc.continued, svc.continueCallID)
	}
	if m := asMap(t, res); m["task_id"] != "task-10" {
		t.Fatalf("result = %v", m)
	}
	bad, err := tool.Call(invocationCtx("sess-1"), []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if m := asMap(t, bad); m["error_code"] != errCodeInvalidArgs {
		t.Fatalf("missing task should be INVALID_ARGS: %v", m)
	}
}
