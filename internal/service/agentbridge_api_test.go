package service

import (
	"context"
	"testing"

	v1 "aranea-agents/api/kratos/agentbridge/v1"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/agentbridge"
	"aranea-agents/internal/workspace"
)

// ---------- M1-10 管理 API（proto 处理器） ----------

func TestAgentBridgeAPI_UpsertAgentValidation(t *testing.T) {
	e := newABSvcEnv()
	if _, err := e.api.UpsertAgent(context.Background(), &v1.UpsertAgentRequest{Command: "x"}); err == nil {
		t.Fatal("missing agent_key must error")
	}
	if _, err := e.api.UpsertAgent(context.Background(), &v1.UpsertAgentRequest{AgentKey: "x"}); err == nil {
		t.Fatal("missing command must error for unknown agent_key")
	}
}

func TestAgentBridgeAPI_UpsertAgentDefaultLaunch(t *testing.T) {
	e := newABSvcEnv()
	agent, err := e.api.UpsertAgent(context.Background(), &v1.UpsertAgentRequest{
		AgentKey: "codebuddy",
		Enabled:  true,
	})
	if err != nil {
		t.Fatalf("known key may omit command: %v", err)
	}
	if agent.Command != "codebuddy" || len(agent.Args) != 1 || agent.Args[0] != "--acp" {
		t.Fatalf("codebuddy default launch = %+v", agent)
	}
}

// 列表返回的密钥 env 是 "***"；前端启停 / 编辑时原样回传，不能把真实密钥覆盖成占位值。
func TestAgentBridgeAPI_UpsertKeepsMaskedSecrets(t *testing.T) {
	e := newABSvcEnv()
	ctx := context.Background()
	if _, err := e.api.UpsertAgent(ctx, &v1.UpsertAgentRequest{
		AgentKey: "shim", Command: "@self", Enabled: true,
		Env: map[string]string{"OPENAI_API_KEY": "sk-real", "BASE_URL": "https://a"},
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	listed, err := e.api.ListAgents(ctx, nil)
	if err != nil || listed.Items[0].Env["OPENAI_API_KEY"] != "***" {
		t.Fatalf("list must mask secret: %+v %v", listed, err)
	}
	// 启停：把列表里拿到的（已掩码）env 原样回传，同时改一个普通键、加一个新密钥、带一个库里没有的掩码键
	if _, err := e.api.UpsertAgent(ctx, &v1.UpsertAgentRequest{
		AgentKey: "shim", Command: "@self", Enabled: false,
		Env: map[string]string{"OPENAI_API_KEY": "***", "BASE_URL": "https://b", "NEW_TOKEN": "t-1", "GHOST_KEY": "***"},
	}); err != nil {
		t.Fatalf("toggle: %v", err)
	}
	stored := e.agents.byKey[workspace.DefaultWorkspaceID+"/shim"].Env
	if stored["OPENAI_API_KEY"] != "sk-real" {
		t.Fatalf("secret overwritten: %+v", stored)
	}
	if stored["BASE_URL"] != "https://b" || stored["NEW_TOKEN"] != "t-1" {
		t.Fatalf("plain / new values not applied: %+v", stored)
	}
	if _, ok := stored["GHOST_KEY"]; ok {
		t.Fatalf("masked placeholder without a stored value must be dropped: %+v", stored)
	}
}

func TestAgentBridgeAPI_UpsertAndListAgents(t *testing.T) {
	e := newABSvcEnv()
	agent, err := e.api.UpsertAgent(context.Background(), &v1.UpsertAgentRequest{
		AgentKey:    "codebuddy",
		DisplayName: "CodeBuddy",
		Command:     "codebuddy",
		Args:        []string{"--acp"},
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if agent.AgentKey != "codebuddy" || !agent.Enabled {
		t.Fatalf("agent = %+v", agent)
	}

	res, err := e.api.ListAgents(context.Background(), nil)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(res.Items) != 1 || res.Items[0].AgentKey != "codebuddy" {
		t.Fatalf("items = %+v", res.Items)
	}
	if res.Items[0].DisplayName != "CodeBuddy" || len(res.Items[0].Args) != 1 {
		t.Fatalf("item = %+v", res.Items[0])
	}
}

func TestAgentBridgeAPI_UpsertProjectValidation(t *testing.T) {
	e := newABSvcEnv()
	if _, err := e.api.UpsertProject(context.Background(), &v1.UpsertProjectRequest{Path: `F:\x`}); err == nil {
		t.Fatal("missing name must error")
	}
	if _, err := e.api.UpsertProject(context.Background(), &v1.UpsertProjectRequest{Name: "x"}); err == nil {
		t.Fatal("missing path must error")
	}
}

func TestAgentBridgeAPI_ProjectCRUD(t *testing.T) {
	e := newABSvcEnv()
	if _, err := e.api.UpsertProject(context.Background(), &v1.UpsertProjectRequest{
		Name: "aranea", Path: `F:\aranea`, Description: "主仓",
	}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	list, err := e.api.ListProjects(context.Background(), nil)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list.Items) != 1 || list.Items[0].Name != "aranea" || list.Items[0].Path != `F:\aranea` {
		t.Fatalf("items = %+v", list.Items)
	}
	if list.Items[0].Description != "主仓" {
		t.Fatalf("description = %q", list.Items[0].Description)
	}
	if _, err := e.api.DeleteProject(context.Background(), &v1.DeleteProjectRequest{Id: list.Items[0].Id}); err != nil {
		t.Fatalf("delete: %v", err)
	}
	list, _ = e.api.ListProjects(context.Background(), nil)
	if len(list.Items) != 0 {
		t.Fatalf("after delete items = %+v", list.Items)
	}
}

func TestAgentBridgeAPI_DeleteProjectCannotCrossWorkspace(t *testing.T) {
	e := newABSvcEnv()
	foreign := &agentbridge.CodingProject{Workspace: "other", Name: "foreign", Path: `F:\foreign`}
	if err := e.projects.Upsert(context.Background(), foreign); err != nil {
		t.Fatalf("seed foreign project: %v", err)
	}
	if _, err := e.api.DeleteProject(context.Background(), &v1.DeleteProjectRequest{Id: foreign.ID}); err == nil {
		t.Fatal("cross-workspace project delete must be rejected")
	}
	if _, err := e.projects.GetByName(context.Background(), "other", "foreign"); err != nil {
		t.Fatalf("foreign project was deleted: %v", err)
	}
}

func TestAgentBridgeAPI_ListTasksResolvesNames(t *testing.T) {
	e := newABSvcEnv()
	e.seedAgent("codebuddy")
	e.seedProject("aranea", `F:\aranea`)
	e.factory.sessions = []*abFakeSession{{
		promptFn: func(context.Context, string, string, agentbridge.EventHandler) (string, error) {
			return "done", nil
		},
	}}
	if _, err := e.svc.DispatchTask(context.Background(), "sess-1", "codebuddy", "aranea", "x"); err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	res, err := e.api.ListTasks(context.Background(), &v1.ListTasksRequest{SessionId: "sess-1"})
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if len(res.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(res.Items))
	}
	item := res.Items[0]
	if item.AgentKey != "codebuddy" || item.ProjectName != "aranea" {
		t.Fatalf("resolved names = %q/%q", item.AgentKey, item.ProjectName)
	}
	if item.SessionId != "sess-1" || item.Prompt != "x" {
		t.Fatalf("item = %+v", item)
	}
}

func TestAgentBridgeAPI_TaskAccessIsWorkspaceScoped(t *testing.T) {
	e := newABSvcEnv()
	own := &agentbridge.CodingTask{Workspace: "default", SessionID: "shared-session", Status: agentbridge.StatusRunning}
	foreign := &agentbridge.CodingTask{Workspace: "other", SessionID: "shared-session", Status: agentbridge.StatusRunning}
	for _, task := range []*agentbridge.CodingTask{own, foreign} {
		if err := e.tasks.Create(context.Background(), task); err != nil {
			t.Fatalf("seed task: %v", err)
		}
	}
	other := workspace.WithContext(context.Background(), "other")
	if _, err := e.api.GetTask(other, &v1.GetTaskRequest{Id: own.ID}); err == nil {
		t.Fatal("cross-workspace GetTask must be rejected")
	}
	if _, err := e.api.CancelTask(other, &v1.CancelTaskRequest{Id: own.ID}); err == nil {
		t.Fatal("cross-workspace CancelTask must be rejected")
	}
	if _, err := e.api.ReviewTask(other, &v1.ReviewTaskRequest{Id: own.ID, Action: "approve"}); err == nil {
		t.Fatal("cross-workspace ReviewTask must be rejected")
	}
	if _, err := e.api.ConfirmTaskPermission(other, &v1.ConfirmTaskPermissionRequest{Id: own.ID, ApprovalId: "approval-other", Decision: "approve"}); err == nil {
		t.Fatal("cross-workspace ConfirmTaskPermission must be rejected")
	}
	if _, err := e.api.ListTaskEvents(other, &v1.ListTaskEventsRequest{TaskId: own.ID}); err == nil {
		t.Fatal("cross-workspace ListTaskEvents must be rejected")
	}
	listed, err := e.api.ListTasks(other, &v1.ListTasksRequest{SessionId: "shared-session"})
	if err != nil || len(listed.Items) != 1 || listed.Items[0].Id != foreign.ID {
		t.Fatalf("workspace task list = %+v, err=%v", listed, err)
	}
	stored, err := e.tasks.Get(context.Background(), own.ID)
	if err != nil || stored.Status != agentbridge.StatusRunning || stored.ReviewStatus != "" {
		t.Fatalf("cross-workspace request mutated task: %+v, err=%v", stored, err)
	}
}

// ---------- M4 P0-1 S1（AC-11）：API 响应 env 掩码 ----------

func TestAgentBridgeAPI_EnvMasking(t *testing.T) {
	e := newABSvcEnv()
	if _, err := e.api.UpsertAgent(context.Background(), &v1.UpsertAgentRequest{
		AgentKey: "deepseek",
		Command:  `bin\acp-shim-deepseek.exe`,
		Env: map[string]string{
			"DEEPSEEK_API_KEY":     "sk-plaintext-12345",
			"AUTH_TOKEN":           "tok-plaintext",
			"WILL_NOT_LEAK_SECRET": "sec-plaintext",
			"DB_PASSWORD":          "pw-plaintext",
			"APP_CREDENTIAL":       "cred-plaintext",
			"NO_PROXY":             "127.0.0.1", // 非敏感键保留
		},
		Enabled: true,
	}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	res, err := e.api.ListAgents(context.Background(), nil)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(res.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(res.Items))
	}
	envMap := res.Items[0].Env
	for _, k := range []string{"DEEPSEEK_API_KEY", "AUTH_TOKEN", "WILL_NOT_LEAK_SECRET", "DB_PASSWORD", "APP_CREDENTIAL"} {
		if v := envMap[k]; v != "***" {
			t.Fatalf("sensitive key %s leaked: %q", k, v)
		}
	}
	if envMap["NO_PROXY"] != "127.0.0.1" {
		t.Fatalf("non-sensitive key must keep value, got %q", envMap["NO_PROXY"])
	}
}

func TestMaskAgentEnv_Idempotent(t *testing.T) {
	in := map[string]string{"X_KEY": "abc"}
	out := maskAgentEnv(in)
	if out["X_KEY"] != "***" {
		t.Fatalf("mask = %q", out["X_KEY"])
	}
	if in["X_KEY"] != "abc" {
		t.Fatal("input map must not be mutated")
	}
	if got := maskAgentEnv(nil); got != nil {
		t.Fatalf("nil env must stay nil, got %v", got)
	}
}

func TestAgentBridgeAPI_ConfirmTaskPermissionClosesExactStep(t *testing.T) {
	e := newABSvcEnv()
	e.seedAgent("codex")
	e.seedProject("aranea", `F:\aranea`)
	taskID := dispatchPermissionTask(t, e, bridgePermOpts)
	approvalID := requirePendingApprovalID(t, e, taskID)
	got, err := e.api.GetTask(context.Background(), &v1.GetTaskRequest{Id: taskID})
	if err != nil || got.PendingApprovalId != approvalID {
		t.Fatalf("pending approval projection = %+v, err=%v", got, err)
	}
	if _, err := e.api.ConfirmTaskPermission(context.Background(), &v1.ConfirmTaskPermissionRequest{
		Id: taskID, ApprovalId: approvalID, Decision: agentbridge.DecisionApprove,
	}); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	approval := requireApproval(t, e.approvals, approvalID)
	if step := e.steps.steps[approval.StepID]; step.Status != biz.StepStatusCompleted {
		t.Fatalf("confirm Step after direct API decision = %+v", step)
	}
}

func TestAgentBridgeAPI_GetAndCancelTask(t *testing.T) {
	e := newABSvcEnv()
	e.seedAgent("codebuddy")
	e.seedProject("aranea", `F:\aranea`)
	started := make(chan struct{})
	release := make(chan struct{})
	e.factory.sessions = []*abFakeSession{{
		promptFn: func(context.Context, string, string, agentbridge.EventHandler) (string, error) {
			close(started)
			<-release // 挂起，直到测试取消后放行
			return "", nil
		},
	}}
	res, err := e.svc.DispatchTask(context.Background(), "sess-1", "codebuddy", "aranea", "x")
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	<-started

	got, err := e.api.GetTask(context.Background(), &v1.GetTaskRequest{Id: res.Task.ID})
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Status != "running" {
		t.Fatalf("status = %q, want running", got.Status)
	}

	if _, err := e.api.CancelTask(context.Background(), &v1.CancelTaskRequest{Id: res.Task.ID}); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	close(release)
	e.bus.waitNoticeType(t, "coding_task_cancelled", 1)
}

// 没跑过任务的登记可以删；有任务记录的只能停用（删了历史任务就对不上工具）。
func TestAgentBridgeAPI_DeleteAgentGuardsHistory(t *testing.T) {
	e := newABSvcEnv()
	ctx := context.Background()
	for _, key := range []string{"typo", "used"} {
		if _, err := e.api.UpsertAgent(ctx, &v1.UpsertAgentRequest{AgentKey: key, Command: "x", Enabled: true}); err != nil {
			t.Fatalf("seed %s: %v", key, err)
		}
	}
	if _, err := e.api.DeleteAgent(ctx, &v1.DeleteAgentRequest{AgentKey: "typo"}); err != nil {
		t.Fatalf("delete unused: %v", err)
	}
	if _, ok := e.agents.byKey[workspace.DefaultWorkspaceID+"/typo"]; ok {
		t.Fatal("unused agent should be gone")
	}
	if err := e.tasks.Create(ctx, &agentbridge.CodingTask{ID: "t1", AgentID: "agent-used"}); err != nil {
		t.Fatalf("seed task: %v", err)
	}
	if _, err := e.api.DeleteAgent(ctx, &v1.DeleteAgentRequest{AgentKey: "used"}); err == nil {
		t.Fatal("agent with task history must not be deleted")
	}
	if _, ok := e.agents.byKey[workspace.DefaultWorkspaceID+"/used"]; !ok {
		t.Fatal("agent with history must survive")
	}
	if _, err := e.api.DeleteAgent(ctx, &v1.DeleteAgentRequest{AgentKey: "missing"}); err == nil {
		t.Fatal("unknown agent must error")
	}
}
