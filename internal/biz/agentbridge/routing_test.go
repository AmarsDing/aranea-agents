package agentbridge

import (
	"context"
	"strings"
	"sync"
	"testing"

	"aranea-agents/pkg/apierror"
)

func TestRouteAgent_PrefersReadyThenQuotaThenStructured(t *testing.T) {
	cands := []RouteCandidate{
		{AgentKey: "codex", DisplayName: "Codex", Enabled: true, Readiness: ReadinessNeedLogin, Quota: QuotaUnderused},
		{AgentKey: "claude_code", DisplayName: "Claude Code", Enabled: true, Readiness: ReadinessReady, Quota: QuotaFast, QuotaUsed: 80, QuotaWindow: "5h"},
		{AgentKey: "gemini", DisplayName: "Gemini", Enabled: true, Readiness: ReadinessReady, Quota: QuotaOnTrack, QuotaUsed: 20, QuotaWindow: "7d"},
		{AgentKey: "off", Enabled: false, Readiness: ReadinessReady, Quota: QuotaUnderused},
	}
	d, err := RouteAgent(cands, []string{"codex", "claude_code"})
	if err != nil {
		t.Fatal(err)
	}
	if d.AgentKey != "gemini" {
		t.Fatalf("picked %s, want gemini (ready + on-track quota beats ready + fast quota and a tool that needs login)", d.AgentKey)
	}
	for _, want := range []string{"Gemini", "已登录", "额度正常（7d 窗口已用 20%）", "Codex需要先登录", "Claude Code额度用得偏快"} {
		if !strings.Contains(d.Reason, want) {
			t.Fatalf("reason %q missing %q", d.Reason, want)
		}
	}
}

func TestRouteAgent_TieBreaksByStructuredThenPreference(t *testing.T) {
	base := RouteCandidate{Enabled: true, Readiness: ReadinessReady, Quota: QuotaUnknown, QuotaUsed: -1}
	a, b, c := base, base, base
	a.AgentKey, b.AgentKey, c.AgentKey = "grok", "codex", "claude_code"
	c.Structured = true
	d, err := RouteAgent([]RouteCandidate{a, b, c}, []string{"codex", "claude_code"})
	if err != nil || d.AgentKey != "claude_code" {
		t.Fatalf("structured should win ties: %+v %v", d, err)
	}
	c.Structured = false
	d, err = RouteAgent([]RouteCandidate{a, b, c}, []string{"codex", "claude_code"})
	if err != nil || d.AgentKey != "codex" {
		t.Fatalf("preference should break remaining ties: %+v %v", d, err)
	}
}

func TestRouteAgent_SkipsBusyAndReportsErrors(t *testing.T) {
	busy := RouteCandidate{AgentKey: "codex", Enabled: true, Readiness: ReadinessReady, Active: MaxConcurrentPerAgent}
	free := RouteCandidate{AgentKey: "claude_code", Enabled: true, Readiness: ReadinessNeedLogin, Quota: QuotaExhausted, QuotaUsed: 100, QuotaWindow: "5h"}
	d, err := RouteAgent([]RouteCandidate{busy, free}, nil)
	if err != nil || d.AgentKey != "claude_code" {
		t.Fatalf("busy agent must be skipped: %+v %v", d, err)
	}
	if !strings.Contains(d.Reason, "codex手上任务已满") || !strings.Contains(d.Reason, "额度已用完") {
		t.Fatalf("reason should explain the trade-off honestly: %q", d.Reason)
	}
	if _, err := RouteAgent([]RouteCandidate{busy}, nil); !apierror.IsCode(err, apierror.CodeConflict) {
		t.Fatalf("all busy → conflict, got %v", err)
	}
	if _, err := RouteAgent([]RouteCandidate{{AgentKey: "x"}}, nil); !apierror.IsCode(err, apierror.CodeNotFound) {
		t.Fatalf("none enabled → not found, got %v", err)
	}
}

// checkoutRecorder 记录「接着做」的工作树准备与每次运行前后的检查点。
type checkoutRecorder struct {
	*mockSessionFactory
	mu          sync.Mutex
	from        []CheckoutStart
	checkpoints []string
}

func (r *checkoutRecorder) PrepareCheckout(context.Context, *CodingTask, *CodingProject) (string, error) {
	return "/plain", nil
}
func (r *checkoutRecorder) ResumeCheckout(context.Context, *CodingTask, *CodingProject) (string, error) {
	return "/plain", nil
}
func (r *checkoutRecorder) FinishCheckout(context.Context, string) error { return nil }
func (r *checkoutRecorder) PrepareCheckoutFrom(_ context.Context, _ *CodingTask, _ *CodingProject, start CheckoutStart) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.from = append(r.from, start)
	return "/continued", nil
}
func (r *checkoutRecorder) CheckpointTask(_ context.Context, taskID, kind, label string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.checkpoints = append(r.checkpoints, kind+":"+label)
	return nil
}

func TestDispatch_ContinueFromAndCheckpointsAroundRun(t *testing.T) {
	e := newTestEnv()
	rec := &checkoutRecorder{mockSessionFactory: e.factory}
	e.uc = NewAgentBridgeUsecase(UsecaseDeps{Agents: e.agents, Projects: e.projects, Tasks: e.tasks, Sessions: rec})
	e.seedAgent("codex", true)
	e.seedProject("demo", "/repo")
	var gotCwd string
	e.factory.sessions = []*mockACPSession{{promptFn: func(_ context.Context, cwd, _ string, _ EventHandler) (string, error) {
		gotCwd = cwd
		return "改好了", nil
	}}}
	start := &CheckoutStart{FromTaskID: "t0", CommitSHA: "abc", Kind: ContinueHandoff}
	res, err := e.uc.Dispatch(context.Background(), DispatchInput{SessionID: "s1", AgentKey: "codex", ProjectQuery: "demo",
		Prompt: "接着做", Handler: noopHandler(), ContinueFrom: start})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e.tasks, res.Task.ID, StatusDone)
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.from) != 1 || rec.from[0] != *start {
		t.Fatalf("continue-from not passed to runtime: %+v", rec.from)
	}
	if gotCwd != "/continued" {
		t.Fatalf("agent ran in %q, want the continued checkout", gotCwd)
	}
	if len(rec.checkpoints) != 2 || rec.checkpoints[0] != CheckpointRunStart+":接着做" || rec.checkpoints[1] != CheckpointRunEnd+":改好了" {
		t.Fatalf("checkpoints = %v", rec.checkpoints)
	}
}

func TestDispatch_ContinueFromNeedsRuntime(t *testing.T) {
	e := newTestEnv() // 工厂不支持 CheckoutFromRuntime
	e.seedAgent("codex", true)
	e.seedProject("demo", "/repo")
	_, err := e.uc.Dispatch(context.Background(), DispatchInput{SessionID: "s1", AgentKey: "codex", ProjectQuery: "demo",
		Prompt: "x", Handler: noopHandler(), ContinueFrom: &CheckoutStart{FromTaskID: "t0", CommitSHA: "abc"}})
	if !apierror.IsCode(err, apierror.CodeFailedPrecondition) {
		t.Fatalf("want failed precondition, got %v", err)
	}
}

func TestDispatch_AutoRouteCarriesReason(t *testing.T) {
	e := newTestEnv()
	e.seedAgent("codex", true)
	e.seedProject("demo", "/repo")
	e.factory.sessions = []*mockACPSession{{promptFn: func(context.Context, string, string, EventHandler) (string, error) { return "ok", nil }}}
	res, err := e.uc.Dispatch(context.Background(), DispatchInput{SessionID: "s1", ProjectQuery: "demo", Prompt: "x", Handler: noopHandler(),
		AutoRouteAgent: func(context.Context, string) (RouteDecision, error) {
			return RouteDecision{AgentKey: "codex", Reason: "选了 codex：测试"}, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if res.RouteReason != "选了 codex：测试" || res.Task.AgentID != "agent-codex" {
		t.Fatalf("route result = %+v", res)
	}
	waitStatus(t, e.tasks, res.Task.ID, StatusDone)
}

func TestDispatch_ProjectDirAndPermissionChoices(t *testing.T) {
	e := newTestEnv()
	rec := &checkoutRecorder{mockSessionFactory: e.factory}
	e.uc = NewAgentBridgeUsecase(UsecaseDeps{Agents: e.agents, Projects: e.projects, Tasks: e.tasks, Sessions: rec})
	e.seedAgent("codex", true)
	e.seedProject("demo", "/repo")
	var gotCwd string
	e.factory.sessions = []*mockACPSession{{promptFn: func(_ context.Context, cwd, _ string, _ EventHandler) (string, error) {
		gotCwd = cwd
		return "ok", nil
	}}}
	res, err := e.uc.Dispatch(context.Background(), DispatchInput{SessionID: "s1", AgentKey: "codex", ProjectQuery: "demo",
		Prompt: "x", Handler: noopHandler(), TaskChoice: TaskChoice{WorkspaceMode: WorkspaceProjectDir, Permission: PermissionFull}})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e.tasks, res.Task.ID, StatusDone)
	if gotCwd != "/repo" {
		t.Fatalf("project_dir must run in the project itself, got %q", gotCwd)
	}
	for _, bad := range []DispatchInput{
		{AgentKey: "codex", ProjectQuery: "demo", Prompt: "x", TaskChoice: TaskChoice{Permission: "root"}},
		{AgentKey: "codex", ProjectQuery: "demo", Prompt: "x", TaskChoice: TaskChoice{WorkspaceMode: "elsewhere"}},
		{AgentKey: "codex", ProjectQuery: "demo", Prompt: "x", TaskChoice: TaskChoice{WorkspaceMode: WorkspaceProjectDir}, ContinueFrom: &CheckoutStart{FromTaskID: "t", CommitSHA: "c"}},
	} {
		bad.Handler = noopHandler()
		if _, err := e.uc.Dispatch(context.Background(), bad); !apierror.IsCode(err, apierror.CodeBadRequest) {
			t.Fatalf("%+v: want bad request, got %v", bad, err)
		}
	}
}

func TestAgentWithPermission(t *testing.T) {
	base := &CodingAgent{AgentKey: "codex", DefaultAutonomy: "full"}
	if got := agentWithPermission(base, ""); got != base {
		t.Fatal("no choice must keep the registration as is")
	}
	if got := agentWithPermission(base, PermissionManual); got.DefaultAutonomy != "manual" || base.DefaultAutonomy != "full" {
		t.Fatalf("manual must override a full-access default on a copy, got %q (base %q)", got.DefaultAutonomy, base.DefaultAutonomy)
	}
	if got := agentWithPermission(base, PermissionAutoEdit); got.DefaultAutonomy != "workspace" {
		t.Fatalf("auto_edit → workspace, got %q", got.DefaultAutonomy)
	}
}

func TestDispatch_TaskModelReachesSessionFactory(t *testing.T) {
	e := newTestEnv()
	e.seedAgent("codex", true)
	e.seedProject("demo", "/repo")
	e.factory.sessions = []*mockACPSession{{promptFn: func(context.Context, string, string, EventHandler) (string, error) { return "ok", nil }}}
	res, err := e.uc.Dispatch(context.Background(), DispatchInput{SessionID: "s1", AgentKey: "codex", ProjectQuery: "demo",
		Prompt: "x", Handler: noopHandler(), TaskChoice: TaskChoice{Model: "gpt-6-luna", Effort: "medium"}})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e.tasks, res.Task.ID, StatusDone)
	e.factory.mu.Lock()
	got := TaskModelFromContext(e.factory.spawnCtx)
	e.factory.mu.Unlock()
	if got != (TaskModel{Model: "gpt-6-luna", Effort: "medium"}) {
		t.Fatalf("task model = %+v", got)
	}
	for _, bad := range []TaskChoice{{Model: "gpt; rm -rf /"}, {Effort: "High Effort"}, {Model: "-x"}} {
		if _, err := e.uc.Dispatch(context.Background(), DispatchInput{AgentKey: "codex", ProjectQuery: "demo", Prompt: "x",
			Handler: noopHandler(), TaskChoice: bad}); !apierror.IsCode(err, apierror.CodeBadRequest) {
			t.Fatalf("%+v: want bad request, got %v", bad, err)
		}
	}
	if m := TaskModelFromContext(WithTaskModel(context.Background(), "", "")); m != (TaskModel{}) {
		t.Fatalf("empty choice must not be carried: %+v", m)
	}
}
