package service

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/agentbridge"
	"aranea-agents/internal/event"
	"aranea-agents/internal/event/contract"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/apierror"
)

// ---------- 内存 fake（窄接口实现） ----------

type abFakeAgents struct {
	byKey  map[string]*agentbridge.CodingAgent
	probes []abProbe
}

type abProbe struct {
	id     string
	ok     bool
	errMsg string
}

func (f *abFakeAgents) GetByKey(_ context.Context, workspace, key string) (*agentbridge.CodingAgent, error) {
	a, ok := f.byKey[workspace+"/"+key]
	if !ok {
		return nil, apierror.NotFound(apierror.DomainAgentBridge, "agent not found")
	}
	cp := *a
	return &cp, nil
}

func (f *abFakeAgents) List(_ context.Context, workspace string) ([]*agentbridge.CodingAgent, error) {
	var out []*agentbridge.CodingAgent
	for k, a := range f.byKey {
		if k[:len(workspace)+1] == workspace+"/" {
			cp := *a
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (f *abFakeAgents) Upsert(_ context.Context, agent *agentbridge.CodingAgent) error {
	if f.byKey == nil {
		f.byKey = map[string]*agentbridge.CodingAgent{}
	}
	cp := *agent
	if cp.ID == "" {
		cp.ID = "agent-" + cp.AgentKey
	}
	f.byKey[agent.Workspace+"/"+agent.AgentKey] = &cp
	return nil
}

func (f *abFakeAgents) UpdateProbe(_ context.Context, id string, ok bool, errMsg string) error {
	f.probes = append(f.probes, abProbe{id: id, ok: ok, errMsg: errMsg})
	for _, a := range f.byKey {
		if a.ID == id {
			a.LastProbeOK = ok
			a.LastProbeError = errMsg
		}
	}
	return nil
}

func (f *abFakeAgents) Delete(_ context.Context, workspace, key string) error {
	delete(f.byKey, workspace+"/"+key)
	return nil
}

type abFakeProjects struct {
	byName map[string]*agentbridge.CodingProject
}

func (f *abFakeProjects) GetByName(_ context.Context, workspace, name string) (*agentbridge.CodingProject, error) {
	p, ok := f.byName[workspace+"/"+name]
	if !ok {
		return nil, apierror.NotFound(apierror.DomainAgentBridge, "project not found")
	}
	cp := *p
	return &cp, nil
}

func (f *abFakeProjects) Match(_ context.Context, workspace, query string) ([]*agentbridge.CodingProject, error) {
	var out []*agentbridge.CodingProject
	for k, p := range f.byName {
		if k[:len(workspace)+1] != workspace+"/" {
			continue
		}
		if len(query) > 0 && len(p.Name) >= len(query) && containsFoldAB(p.Name, query) {
			cp := *p
			out = append(out, &cp)
		}
	}
	return out, nil
}

func containsFoldAB(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		match := true
		for j := 0; j < len(sub); j++ {
			a, b := s[i+j], sub[j]
			if a >= 'A' && a <= 'Z' {
				a += 32
			}
			if b >= 'A' && b <= 'Z' {
				b += 32
			}
			if a != b {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func (f *abFakeProjects) List(_ context.Context, workspace string) ([]*agentbridge.CodingProject, error) {
	var out []*agentbridge.CodingProject
	for k, p := range f.byName {
		if k[:len(workspace)+1] == workspace+"/" {
			cp := *p
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (f *abFakeProjects) Upsert(_ context.Context, p *agentbridge.CodingProject) error {
	if f.byName == nil {
		f.byName = map[string]*agentbridge.CodingProject{}
	}
	cp := *p
	if cp.ID == "" {
		cp.ID = "proj-" + cp.Name
	}
	f.byName[p.Workspace+"/"+p.Name] = &cp
	return nil
}

func (f *abFakeProjects) Delete(_ context.Context, id string) error {
	for k, p := range f.byName {
		if p.ID == id {
			delete(f.byName, k)
		}
	}
	return nil
}

type abFakeTasks struct {
	mu               sync.Mutex
	byID             map[string]*agentbridge.CodingTask
	seq              int
	listActiveHook   func()
	updateStatusHook func(id string, from, to agentbridge.TaskStatus) error
}

func newABFakeTasks() *abFakeTasks { return &abFakeTasks{byID: map[string]*agentbridge.CodingTask{}} }

func (f *abFakeTasks) Create(_ context.Context, t *agentbridge.CodingTask) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t.Workspace == "" {
		t.Workspace = workspace.DefaultWorkspaceID
	}
	f.seq++
	t.ID = fmt.Sprintf("task-%d", f.seq)
	cp := *t
	f.byID[t.ID] = &cp
	return nil
}

func (f *abFakeTasks) Get(ctx context.Context, id string) (*agentbridge.CodingTask, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.byID[id]
	if !ok || !abFakeTaskVisible(ctx, t) {
		return nil, apierror.NotFound(apierror.DomainAgentBridge, "task not found")
	}
	cp := *t
	return &cp, nil
}

func (f *abFakeTasks) UpdateStatus(_ context.Context, id string, from, to agentbridge.TaskStatus, patch agentbridge.TaskPatch) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.byID[id]
	if !ok {
		return apierror.NotFound(apierror.DomainAgentBridge, "task not found")
	}
	if f.updateStatusHook != nil {
		if err := f.updateStatusHook(id, from, to); err != nil {
			return err
		}
	}
	if t.Status != from {
		return apierror.Conflict(apierror.DomainAgentBridge, "status conflict")
	}
	t.Status = to
	if patch.Summary != nil {
		t.Summary = *patch.Summary
	}
	if patch.Error != nil {
		t.Error = *patch.Error
	}
	if patch.CompletedAt != nil {
		t.CompletedAt = *patch.CompletedAt
	}
	if patch.ACPSessionID != nil {
		t.ACPSessionID = *patch.ACPSessionID
	}
	if patch.ProgressCount != nil {
		t.ProgressCount = *patch.ProgressCount
	}
	if patch.ChildPID != nil {
		t.ChildPID = *patch.ChildPID
	}
	if patch.LastActiveAt != nil {
		t.LastActiveAt = *patch.LastActiveAt
	}
	if patch.LastExcerpt != nil {
		t.LastExcerpt = *patch.LastExcerpt
	}
	if patch.HeartbeatMiss != nil {
		t.HeartbeatMiss = *patch.HeartbeatMiss
	}
	if patch.LivenessState != nil {
		t.LivenessState = *patch.LivenessState
	}
	return nil
}

func (f *abFakeTasks) ListBySession(ctx context.Context, sessionID string, limit int) ([]*agentbridge.CodingTask, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*agentbridge.CodingTask
	for _, t := range f.byID {
		if t.SessionID == sessionID && abFakeTaskVisible(ctx, t) {
			cp := *t
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (f *abFakeTasks) ListActive(_ context.Context) ([]*agentbridge.CodingTask, error) {
	f.mu.Lock()
	var out []*agentbridge.CodingTask
	for _, t := range f.byID {
		if !t.Status.IsTerminal() {
			cp := *t
			out = append(out, &cp)
		}
	}
	hook := f.listActiveHook
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	return out, nil
}

// ListRecent 03 P0：按创建时间倒序返回全部（fake 无 agent 过滤需求）。
func (f *abFakeTasks) ListRecent(ctx context.Context, limit int, _ string) ([]*agentbridge.CodingTask, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*agentbridge.CodingTask, 0, len(f.byID))
	for _, t := range f.byID {
		if abFakeTaskVisible(ctx, t) {
			cp := *t
			out = append(out, &cp)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func abFakeTaskVisible(ctx context.Context, task *agentbridge.CodingTask) bool {
	workspaceID, scoped := workspace.FromContext(ctx)
	return !scoped || workspaceID == workspace.SystemWorkspaceID || task.Workspace == workspaceID
}

// UpdateReview 03 P0：验收落库。W1b CAS 防线：已被决议的任务返回冲突。
func (f *abFakeTasks) UpdateReview(_ context.Context, id, status, comment, reviewedAt string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.byID[id]
	if !ok {
		return apierror.NotFound(apierror.DomainAgentBridge, "task not found")
	}
	if t.ReviewStatus != "" {
		return apierror.Conflict(apierror.DomainAgentBridge, "task already reviewed")
	}
	t.ReviewStatus = status
	t.ReviewComment = comment
	t.ReviewedAt = reviewedAt
	return nil
}

// ListPendingReview W1b：待验收终态任务（fake 无租户过滤需求）。
func (f *abFakeTasks) ListPendingReview(_ context.Context, _ string, limit int) ([]*agentbridge.CodingTask, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*agentbridge.CodingTask, 0)
	for _, t := range f.byID {
		if t.ReviewStatus == "" && t.Status.IsTerminal() {
			cp := *t
			out = append(out, &cp)
		}
	}
	total := len(out)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, total, nil
}

type abFakeFactory struct {
	sessions []*abFakeSession
}

func (f *abFakeFactory) Spawn(_ context.Context, _ *agentbridge.CodingAgent) (agentbridge.ACPSession, error) {
	if len(f.sessions) == 0 {
		return nil, errors.New("no fake session left")
	}
	s := f.sessions[0]
	f.sessions = f.sessions[1:]
	return s, nil
}

type abFakeSession struct {
	promptFn func(ctx context.Context, cwd, prompt string, h agentbridge.EventHandler) (string, error)
}

func (s *abFakeSession) Prompt(ctx context.Context, cwd, prompt string, h agentbridge.EventHandler) (string, error) {
	return s.promptFn(ctx, cwd, prompt, h)
}
func (s *abFakeSession) Cancel(context.Context) error { return nil }
func (s *abFakeSession) Kill(context.Context) error   { return nil }
func (s *abFakeSession) Ping(context.Context) error   { return nil }
func (s *abFakeSession) ProcessPID() int              { return 4242 }
func (s *abFakeSession) Close() error                 { return nil }

type abFakeTaskEvents struct {
	mu   sync.Mutex
	rows []*agentbridge.CodingTaskEvent
}

func (f *abFakeTaskEvents) Append(_ context.Context, ev *agentbridge.CodingTaskEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := *ev
	if cp.ID == "" {
		cp.ID = fmt.Sprintf("event-%d", len(f.rows)+1)
	}
	f.rows = append(f.rows, &cp)
	return nil
}

func (f *abFakeTaskEvents) List(_ context.Context, taskID string, afterSeq int64, limit int) ([]*agentbridge.CodingTaskEvent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*agentbridge.CodingTaskEvent, 0)
	for _, ev := range f.rows {
		if ev.TaskID == taskID && ev.Seq > afterSeq {
			cp := *ev
			out = append(out, &cp)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

type abRedactionHandler struct {
	updates    []string
	permission string
	options    []agentbridge.PermissionOption
}

func (h *abRedactionHandler) OnUpdate(_, text string) {
	h.updates = append(h.updates, text)
}

func (h *abRedactionHandler) OnPermission(_ context.Context, title string, opts []agentbridge.PermissionOption) (string, error) {
	h.permission = title
	h.options = append([]agentbridge.PermissionOption(nil), opts...)
	return "allow", nil
}

func TestSanitizedBridgeSessionRedactsProviderOutput(t *testing.T) {
	const canary = "canary-secret-123456789"
	cause := errors.New("provider token=" + canary)
	inner := &abFakeSession{promptFn: func(_ context.Context, _, _ string, h agentbridge.EventHandler) (string, error) {
		h.OnUpdate("tool_call", "curl Authorization: Bearer "+canary)
		h.OnUpdate("agent_message_chunk", "summary password="+canary)
		if _, err := h.OnPermission(context.Background(), "token="+canary, []agentbridge.PermissionOption{
			{OptionID: "allow", Name: canary, Kind: "allow_once"},
		}); err != nil {
			return "", err
		}
		return "result secret=" + canary, cause
	}}
	handler := &abRedactionHandler{}
	summary, err := (sanitizedBridgeSession{ACPSession: inner}).Prompt(context.Background(), ".", "task", handler)
	if !errors.Is(err, cause) {
		t.Fatalf("sanitized error lost its cause: %v", err)
	}
	for name, payload := range map[string]string{
		"summary": summary, "error": err.Error(), "permission": handler.permission,
		"update": strings.Join(handler.updates, "\n"),
		"option": fmt.Sprintf("%+v", handler.options),
	} {
		if strings.Contains(payload, canary) {
			t.Fatalf("%s retained provider secret: %q", name, payload)
		}
	}
	if !strings.Contains(summary, "[secret redacted]") || !strings.Contains(handler.updates[0], "[secret redacted]") {
		t.Fatalf("provider output was not redacted: summary=%q updates=%q", summary, handler.updates)
	}
	for _, opt := range handler.options {
		if opt.Name != "" {
			t.Fatalf("permission option retained display name: %+v", opt)
		}
	}
}

type abFakeProviderSession struct {
	*abFakeSession
	caps      agentbridge.SessionCapabilities
	sessionID string
	loaded    [2]string
}

func (s *abFakeProviderSession) Prepare(context.Context, string, agentbridge.EventHandler) (string, error) {
	return "provider-session", nil
}
func (s *abFakeProviderSession) Load(_ context.Context, cwd, sessionID string) error {
	s.loaded = [2]string{cwd, sessionID}
	s.sessionID = sessionID
	return nil
}
func (s *abFakeProviderSession) Capabilities() agentbridge.SessionCapabilities { return s.caps }
func (s *abFakeProviderSession) SessionID() string                             { return s.sessionID }

func TestSanitizedBridgeSessionForwardsProviderSessionContract(t *testing.T) {
	inner := &abFakeProviderSession{
		abFakeSession: &abFakeSession{},
		caps:          agentbridge.SessionCapabilities{LoadSession: true},
	}
	wrapped := sanitizedBridgeSession{ACPSession: inner}
	id, err := wrapped.Prepare(context.Background(), ".", nil)
	if err != nil || id != "provider-session" {
		t.Fatalf("Prepare = %q, %v", id, err)
	}
	if err := wrapped.Load(context.Background(), `F:\proj`, id); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if inner.loaded != [2]string{`F:\proj`, "provider-session"} || wrapped.SessionID() != id {
		t.Fatalf("provider identity forwarding failed: loaded=%v id=%q", inner.loaded, wrapped.SessionID())
	}
	if !wrapped.Capabilities().LoadSession {
		t.Fatal("capability forwarding lost loadSession")
	}
	unsupported := sanitizedBridgeSession{ACPSession: &abFakeSession{}}
	if unsupported.Capabilities() != (agentbridge.SessionCapabilities{}) {
		t.Fatal("unsupported session must expose zero capabilities")
	}
	if _, err := unsupported.Prepare(context.Background(), ".", nil); !errors.Is(err, agentbridge.ErrProviderSessionUnsupported) {
		t.Fatalf("unsupported Prepare error = %v", err)
	}
}

type abFakeBus struct {
	mu     sync.Mutex
	events []biz.Event
}

func (b *abFakeBus) Publish(_ context.Context, e biz.Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.events = append(b.events, e)
}

func (b *abFakeBus) Subscribe(biz.EventSubscribeOptions) (<-chan biz.Event, func()) {
	return make(chan biz.Event), func() {}
}

func (b *abFakeBus) notices() []*biz.SystemNoticeEvent {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []*biz.SystemNoticeEvent
	for _, e := range b.events {
		if n, ok := e.(*biz.SystemNoticeEvent); ok {
			out = append(out, n)
		}
	}
	return out
}

func (b *abFakeBus) noticesByType(typ string) []*biz.SystemNoticeEvent {
	var out []*biz.SystemNoticeEvent
	for _, n := range b.notices() {
		if n.NoticeType == typ {
			out = append(out, n)
		}
	}
	return out
}

func (b *abFakeBus) waitNoticeType(t *testing.T, typ string, n int) []*biz.SystemNoticeEvent {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if got := b.noticesByType(typ); len(got) >= n {
			return got
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("notices[%s] < %d, got %v", typ, n, b.notices())
	return nil
}

// ---------- 测试环境 ----------

type abSvcEnv struct {
	agents    *abFakeAgents
	projects  *abFakeProjects
	tasks     *abFakeTasks
	factory   *abFakeFactory
	bus       *abFakeBus
	clock     *abFakeClock
	approvals *abFakeApprovals
	steps     *abFakeConfirmSink
	events    *abFakeTaskEvents
	svc       *AgentBridgeService
	api       *AgentBridgeAPI
}

type abFakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *abFakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *abFakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func newABSvcEnv() *abSvcEnv { return newABSvcEnvWithInfra(nil) }

func newABSvcEnvWithInfra(infra *event.Infra) *abSvcEnv {
	e := &abSvcEnv{
		agents:    &abFakeAgents{byKey: map[string]*agentbridge.CodingAgent{}},
		projects:  &abFakeProjects{byName: map[string]*agentbridge.CodingProject{}},
		tasks:     newABFakeTasks(),
		factory:   &abFakeFactory{},
		bus:       &abFakeBus{},
		clock:     &abFakeClock{now: time.Now()},
		approvals: newABFakeApprovals(),
		steps:     newABFakeConfirmSink(),
		events:    &abFakeTaskEvents{},
	}
	e.approvals.now = e.clock.Now
	e.svc = NewAgentBridgeService(AgentBridgeServiceDeps{
		Agents:    e.agents,
		Projects:  e.projects,
		Approvals: e.approvals,
		Events:    e.events,
		Bus:       e.bus,
		Infra:     infra,
		Clock:     e.clock.Now,
	})
	e.svc.SetConfirmSink(e.steps)
	uc := agentbridge.NewAgentBridgeUsecase(agentbridge.UsecaseDeps{
		Agents:   e.agents,
		Projects: e.projects,
		Tasks:    e.tasks,
		Sessions: e.factory,
		Listener: e.svc,
	})
	e.svc.BindUsecase(uc)
	e.api = NewAgentBridgeAPI(e.svc)
	return e
}

func (e *abSvcEnv) seedAgent(key string) {
	e.agents.byKey["default/"+key] = &agentbridge.CodingAgent{
		ID: "agent-" + key, Workspace: "default", AgentKey: key,
		DisplayName: key + " 助手", Command: key, Enabled: true,
	}
}

func (e *abSvcEnv) seedProject(name, path string) {
	e.projects.byName["default/"+name] = &agentbridge.CodingProject{
		ID: "proj-" + name, Workspace: "default", Name: name, Path: path,
	}
}

// ---------- M1-8 测试：限流窗口与事件负载 ----------

func TestAgentBridgeService_ProgressThrottledByWindow(t *testing.T) {
	e := newABSvcEnv()
	e.seedAgent("codebuddy")
	e.seedProject("aranea", `F:\aranea`)

	emitted := make(chan struct{})
	e.factory.sessions = []*abFakeSession{{
		promptFn: func(_ context.Context, _, _ string, h agentbridge.EventHandler) (string, error) {
			h.OnUpdate("agent_message_chunk", "第一段")
			h.OnUpdate("agent_message_chunk", "第二段")
			h.OnUpdate("tool_call", "执行 go test")
			close(emitted)
			return "收尾", nil
		},
	}}

	res, err := e.svc.DispatchTask(context.Background(), "sess-1", "codebuddy", "aranea", "修复样式")
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	<-emitted // 三次 OnUpdate 已调用

	// 窗口内三次更新 → 仅 1 条进度事件（leading edge）
	progress := e.bus.noticesByType("coding_task_progress")
	if len(progress) != 1 {
		t.Fatalf("progress events in window = %d, want 1", len(progress))
	}
	n := progress[0]
	if n.Meta["task_id"] != res.Task.ID {
		t.Fatalf("task_id = %v, want %s", n.Meta["task_id"], res.Task.ID)
	}
	if n.Meta["agent_key"] != "codebuddy" || n.Meta["project_name"] != "aranea" {
		t.Fatalf("meta agent/project = %v/%v", n.Meta["agent_key"], n.Meta["project_name"])
	}
	if n.Meta["session_id"] != "sess-1" {
		t.Fatalf("session_id = %v", n.Meta["session_id"])
	}
}

func TestAgentBridgeService_ProgressResumesAfterWindow(t *testing.T) {
	e := newABSvcEnv()
	e.seedAgent("codebuddy")
	e.seedProject("aranea", `F:\aranea`)

	second := make(chan struct{})
	e.factory.sessions = []*abFakeSession{{
		promptFn: func(_ context.Context, _, _ string, h agentbridge.EventHandler) (string, error) {
			h.OnUpdate("agent_message_chunk", "首条") // leading edge 立即发射
			e.clock.Advance(6 * time.Second)
			h.OnUpdate("agent_message_chunk", "窗口后") // 窗口已过 → 再发射
			close(second)
			return "ok", nil
		},
	}}

	_, err := e.svc.DispatchTask(context.Background(), "sess-1", "codebuddy", "aranea", "x")
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	<-second
	progress := e.bus.noticesByType("coding_task_progress")
	if len(progress) != 2 {
		t.Fatalf("progress events = %d, want 2", len(progress))
	}
	if progress[1].Message == "" {
		t.Fatal("second event must carry latest text")
	}
}

func TestAgentBridgeService_TerminalCompletedNotice(t *testing.T) {
	e := newABSvcEnv()
	e.seedAgent("codebuddy")
	e.seedProject("aranea", `F:\aranea`)
	e.factory.sessions = []*abFakeSession{{
		promptFn: func(context.Context, string, string, agentbridge.EventHandler) (string, error) {
			return "修复完成，改了 3 个文件", nil
		},
	}}

	res, err := e.svc.DispatchTask(context.Background(), "sess-1", "codebuddy", "aranea", "修复样式")
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	notices := e.bus.waitNoticeType(t, "coding_task_completed", 1)
	n := notices[0]
	if n.Meta["task_id"] != res.Task.ID {
		t.Fatalf("task_id = %v", n.Meta["task_id"])
	}
	if n.Meta["summary"] != "修复完成，改了 3 个文件" {
		t.Fatalf("summary = %v", n.Meta["summary"])
	}
	if n.Meta["agent_key"] != "codebuddy" || n.Meta["project_name"] != "aranea" {
		t.Fatalf("agent/project = %v/%v", n.Meta["agent_key"], n.Meta["project_name"])
	}
	if n.SpiritSessionID() != "sess-1" {
		t.Fatalf("event session = %q", n.SpiritSessionID())
	}
}

func TestAgentBridgeService_TerminalFailedNotice(t *testing.T) {
	e := newABSvcEnv()
	e.seedAgent("codebuddy")
	e.seedProject("aranea", `F:\aranea`)
	e.factory.sessions = []*abFakeSession{{
		promptFn: func(context.Context, string, string, agentbridge.EventHandler) (string, error) {
			return "", errors.New("agent crashed")
		},
	}}

	_, err := e.svc.DispatchTask(context.Background(), "sess-1", "codebuddy", "aranea", "x")
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	notices := e.bus.waitNoticeType(t, "coding_task_failed", 1)
	n := notices[0]
	if n.Meta["error"] == nil || n.Meta["error"] == "" {
		t.Fatal("failed notice must carry error")
	}
}

func TestAgentBridgeService_DispatchCandidatesNoEvents(t *testing.T) {
	e := newABSvcEnv()
	e.seedAgent("codebuddy")
	e.seedProject("aranea-agents", `F:\aranea-agents`)
	e.seedProject("aranea-web", `F:\aranea-web`)

	res, err := e.svc.DispatchTask(context.Background(), "sess-1", "codebuddy", "aranea", "x")
	if err != nil {
		t.Fatalf("ambiguous dispatch must not error, got %v", err)
	}
	if len(res.Candidates) != 2 {
		t.Fatalf("candidates = %d, want 2", len(res.Candidates))
	}
	if got := e.bus.notices(); len(got) != 0 {
		t.Fatalf("ambiguous dispatch must not emit events, got %d", len(got))
	}
}

func TestAgentBridgeService_ProbeAgent(t *testing.T) {
	e := newABSvcEnv()
	e.seedAgent("codebuddy-not-installed")
	e.seedAgent("ghost")

	if err := e.svc.ProbeAgent(context.Background(), "default", "codebuddy-not-installed"); err != nil {
		t.Fatalf("probe: %v", err)
	}
	// L1：fake agent command = key（用一定不存在的命令名：本机可能真装了 codebuddy → not_installed）
	if len(e.agents.probes) != 1 || e.agents.probes[0].ok {
		t.Fatalf("probe for nonexistent command must be ok=false: %+v", e.agents.probes)
	}
	if got := e.agents.probes[0].errMsg; !strings.HasPrefix(got, "not_installed:") {
		t.Fatalf("分级失败态须以 not_installed: 前缀落库，got %q", got)
	}

	// 命令存在但非 ACP agent：进程首屏即退 / 握手无应答 → 分级失败而非「可用」
	//（go 必然在开发机 PATH；P4-2 前 LookPath 命中即误报可用的行为已废止）。
	e.agents.byKey["default/go"] = &agentbridge.CodingAgent{
		ID: "agent-go", Workspace: "default", AgentKey: "go",
		DisplayName: "go", Command: "go", Enabled: true,
	}
	if err := e.svc.ProbeAgent(context.Background(), "default", "go"); err != nil {
		t.Fatalf("probe go: %v", err)
	}
	last := e.agents.probes[len(e.agents.probes)-1]
	if last.ok {
		t.Fatalf("非 ACP 命令不得判可用: %+v", last)
	}
	if !strings.HasPrefix(last.errMsg, "spawn_failed:") && !strings.HasPrefix(last.errMsg, "handshake_failed:") {
		t.Fatalf("非 ACP 命令须判 spawn_failed/handshake_failed，got %q", last.errMsg)
	}

	// 真正 ACP agent（自测试二进制 fake，initialize 即时应答）→ ok=true、errMsg 清空。
	e.agents.byKey["default/fakeacp"] = &agentbridge.CodingAgent{
		ID: "agent-fakeacp", Workspace: "default", AgentKey: "fakeacp",
		DisplayName: "fake ACP", Enabled: true,
		Command: os.Args[0],
		Args:    []string{"-test.run=^TestAgentBridgeService_FakeACPAgent$"},
		Env:     map[string]string{"GO_WANT_AB_SVC_FAKE_ACP": "1"},
	}
	if err := e.svc.ProbeAgent(context.Background(), "default", "fakeacp"); err != nil {
		t.Fatalf("probe fakeacp: %v", err)
	}
	last = e.agents.probes[len(e.agents.probes)-1]
	if !last.ok || last.errMsg != "" {
		t.Fatalf("真 ACP agent 须 ok=true 且 errMsg 清空: %+v", last)
	}
}

// TestAgentBridgeService_FakeACPAgent 探针 e2e 素材：仅应答 initialize 的最小 ACP agent。
func TestAgentBridgeService_FakeACPAgent(t *testing.T) {
	if os.Getenv("GO_WANT_AB_SVC_FAKE_ACP") != "1" {
		return
	}
	rd := bufio.NewReader(os.Stdin)
	for {
		line, err := rd.ReadString('\n')
		if err != nil {
			os.Exit(0)
		}
		if !strings.Contains(line, `"initialize"`) {
			continue
		}
		var f map[string]json.RawMessage
		_ = json.Unmarshal([]byte(strings.TrimSpace(line)), &f)
		fmt.Printf(`{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1,"agentCapabilities":{}}}`+"\n", f["id"])
	}
}

// ---------- M1-12 测试：进程生命周期流程日志（设计 §11 K7） ----------

// abCaptureMonBus 捕获 flow_log MonitorEvent（复刻 event 包 captureMonitorBus 模式）。
type abCaptureMonBus struct {
	mu  sync.Mutex
	evs []contract.MonitorEvent
}

func (b *abCaptureMonBus) Publish(_ context.Context, ev contract.MonitorEvent) {
	b.mu.Lock()
	b.evs = append(b.evs, ev)
	b.mu.Unlock()
}

func (b *abCaptureMonBus) Subscribe(_ contract.MonitorSubscribeOptions) (<-chan contract.MonitorEvent, func()) {
	return nil, func() {}
}

func (b *abCaptureMonBus) DropCount() uint64 { return 0 }

func (b *abCaptureMonBus) flowSteps() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	for _, ev := range b.evs {
		if ev.Type != contract.MonitorEventTypeFlowLog {
			continue
		}
		if sid, _ := ev.Metadata["step_id"].(string); sid != "" {
			out = append(out, sid)
		}
	}
	return out
}

func (b *abCaptureMonBus) waitFlowStep(t *testing.T, step string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, s := range b.flowSteps() {
			if s == step {
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("flow step %s not emitted, got %v", step, b.flowSteps())
}

func TestAgentBridgeService_ProcessLifecycleFlowLogs(t *testing.T) {
	mon := &abCaptureMonBus{}
	e := newABSvcEnvWithInfra(event.NewInfraFromBus(mon))
	e.seedAgent("codebuddy")
	e.seedProject("aranea", `F:\aranea`)
	e.factory.sessions = []*abFakeSession{{
		promptFn: func(context.Context, string, string, agentbridge.EventHandler) (string, error) {
			return "搞定", nil
		},
	}}

	if _, err := e.svc.DispatchTask(context.Background(), "sess-1", "codebuddy", "aranea", "修复样式"); err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	e.bus.waitNoticeType(t, "coding_task_completed", 1)

	// K7：进程启动/退出各一条流程日志
	mon.waitFlowStep(t, "agentbridge.process.spawn")
	mon.waitFlowStep(t, "agentbridge.process.exit")
}

func TestAgentBridgeService_SpawnFailSkipsProcessFlowLogs(t *testing.T) {
	mon := &abCaptureMonBus{}
	e := newABSvcEnvWithInfra(event.NewInfraFromBus(mon))
	e.seedAgent("codebuddy")
	e.seedProject("aranea", `F:\aranea`)
	// 不投放 fake session → Spawn 返回错误

	if _, err := e.svc.DispatchTask(context.Background(), "sess-1", "codebuddy", "aranea", "x"); err == nil {
		t.Fatal("want spawn error")
	}
	e.bus.waitNoticeType(t, "coding_task_failed", 1)

	// spawn 失败：task.failed 必须有，process.spawn/exit 不得发射（进程从未启动）
	mon.waitFlowStep(t, "agentbridge.task.failed")
	for _, s := range mon.flowSteps() {
		if s == "agentbridge.process.spawn" || s == "agentbridge.process.exit" {
			t.Fatalf("unexpected process flow step %s on spawn failure", s)
		}
	}
}
