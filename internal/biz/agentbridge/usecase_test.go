package agentbridge

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"aranea-agents/pkg/apierror"
)

// ---------- 内存 mock ----------

type mockAgentRepo struct {
	byKey map[string]*CodingAgent
}

func (m *mockAgentRepo) GetByKey(_ context.Context, workspace, key string) (*CodingAgent, error) {
	a, ok := m.byKey[workspace+"/"+key]
	if !ok {
		return nil, errTestNotFound
	}
	cp := *a
	return &cp, nil
}

func (m *mockAgentRepo) List(_ context.Context, workspace string) ([]*CodingAgent, error) {
	var out []*CodingAgent
	for k, a := range m.byKey {
		if k[:len(workspace)+1] == workspace+"/" {
			cp := *a
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (m *mockAgentRepo) Upsert(_ context.Context, agent *CodingAgent) error {
	if m.byKey == nil {
		m.byKey = map[string]*CodingAgent{}
	}
	cp := *agent
	m.byKey[agent.Workspace+"/"+agent.AgentKey] = &cp
	return nil
}

func (m *mockAgentRepo) UpdateProbe(_ context.Context, id string, ok bool, errMsg string) error {
	return nil
}

func (m *mockAgentRepo) Delete(context.Context, string, string) error { return nil }

type mockProjectRepo struct {
	byName map[string]*CodingProject
}

func (m *mockProjectRepo) GetByName(_ context.Context, workspace, name string) (*CodingProject, error) {
	p, ok := m.byName[workspace+"/"+name]
	if !ok {
		return nil, errTestNotFound
	}
	cp := *p
	return &cp, nil
}

func (m *mockProjectRepo) Match(_ context.Context, workspace, query string) ([]*CodingProject, error) {
	var out []*CodingProject
	for k, p := range m.byName {
		if k[:len(workspace)+1] != workspace+"/" {
			continue
		}
		if containsFold(p.Name, query) {
			cp := *p
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (m *mockProjectRepo) List(_ context.Context, workspace string) ([]*CodingProject, error) {
	var out []*CodingProject
	for k, p := range m.byName {
		if k[:len(workspace)+1] == workspace+"/" {
			cp := *p
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (m *mockProjectRepo) Upsert(_ context.Context, p *CodingProject) error { return nil }
func (m *mockProjectRepo) Delete(_ context.Context, id string) error        { return nil }

func containsFold(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexFold(s, sub) >= 0)
}

func indexFold(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if equalFoldAt(s, i, sub) {
			return i
		}
	}
	return -1
}

func equalFoldAt(s string, off int, sub string) bool {
	for i := 0; i < len(sub); i++ {
		a, b := s[off+i], sub[i]
		if a >= 'A' && a <= 'Z' {
			a += 32
		}
		if b >= 'A' && b <= 'Z' {
			b += 32
		}
		if a != b {
			return false
		}
	}
	return true
}

type mockTaskRepo struct {
	mu               sync.Mutex
	byID             map[string]*CodingTask
	seq              int
	updateStatusHook func(string) error
}

func newMockTaskRepo() *mockTaskRepo { return &mockTaskRepo{byID: map[string]*CodingTask{}} }

func (m *mockTaskRepo) Create(_ context.Context, t *CodingTask) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.seq++
	t.ID = fmt.Sprintf("task-%d", m.seq)
	t.CreatedAt = fmt.Sprintf("2026-08-12T00:00:%02dZ", m.seq)
	t.UpdatedAt = t.CreatedAt
	cp := *t
	m.byID[t.ID] = &cp
	return nil
}

func (m *mockTaskRepo) Get(_ context.Context, id string) (*CodingTask, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.byID[id]
	if !ok {
		return nil, errTestNotFound
	}
	cp := *t
	return &cp, nil
}

func (m *mockTaskRepo) UpdateStatus(_ context.Context, id string, from, to TaskStatus, patch TaskPatch) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.byID[id]
	if !ok {
		return errTestNotFound
	}
	if m.updateStatusHook != nil {
		if err := m.updateStatusHook(id); err != nil {
			return err
		}
	}
	if t.Status != from {
		return errTestConflict
	}
	t.Status = to
	if patch.ACPSessionID != nil {
		t.ACPSessionID = *patch.ACPSessionID
	}
	if patch.Summary != nil {
		t.Summary = *patch.Summary
	}
	if patch.Error != nil {
		t.Error = *patch.Error
	}
	if patch.CompletedAt != nil {
		t.CompletedAt = *patch.CompletedAt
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

func (m *mockTaskRepo) ListBySession(_ context.Context, sessionID string, limit int) ([]*CodingTask, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*CodingTask
	for _, t := range m.byID {
		if t.SessionID == sessionID {
			cp := *t
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (m *mockTaskRepo) ListActive(_ context.Context) ([]*CodingTask, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*CodingTask
	for _, t := range m.byID {
		if !t.Status.IsTerminal() {
			cp := *t
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// ListRecent 03 P0：按创建时间倒序返回全部（mock 无 agent 过滤需求）。
func (m *mockTaskRepo) ListRecent(_ context.Context, limit int, _ string) ([]*CodingTask, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*CodingTask, 0, len(m.byID))
	for _, t := range m.byID {
		cp := *t
		out = append(out, &cp)
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// ListPendingReview W1b：待验收终态任务（mock 无租户过滤需求）。
func (m *mockTaskRepo) ListPendingReview(_ context.Context, _ string, limit int) ([]*CodingTask, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*CodingTask, 0)
	for _, t := range m.byID {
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

// UpdateReview 03 P0：验收落库。W1b CAS 防线：已被决议的任务返回冲突。
func (m *mockTaskRepo) UpdateReview(_ context.Context, id, status, comment, reviewedAt string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.byID[id]
	if !ok {
		return errTestNotFound
	}
	if t.ReviewStatus != "" {
		return errTestConflict
	}
	t.ReviewStatus = status
	t.ReviewComment = comment
	t.ReviewedAt = reviewedAt
	return nil
}

var errTestNotFound = apierror.NotFound(apierror.DomainAgentBridge, "not found")
var errTestConflict = apierror.Conflict(apierror.DomainAgentBridge, "conflict")

// mockListener 记录终态通知（TaskListener）。
type mockListener struct {
	mu    sync.Mutex
	tasks []*CodingTask
}

func (l *mockListener) OnTaskTerminal(t *CodingTask) {
	l.mu.Lock()
	defer l.mu.Unlock()
	cp := *t
	l.tasks = append(l.tasks, &cp)
}

func (l *mockListener) waitN(t *testing.T, n int) []*CodingTask {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		if len(l.tasks) >= n {
			out := l.tasks
			l.mu.Unlock()
			return out
		}
		l.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("listener notifications < %d", n)
	return nil
}

// ---------- ACP mock ----------

type mockACPSession struct {
	mu        sync.Mutex
	promptFn  func(ctx context.Context, cwd, prompt string, h EventHandler) (string, error)
	prepareFn func(ctx context.Context, cwd string, h EventHandler) (string, error)
	loadFn    func(ctx context.Context, cwd, sessionID string) error
	killFn    func()
	caps      SessionCapabilities
	sessionID string
	// cancelCh 模拟真实 ACPSession.Cancel 中断进行中的 Prompt。
	cancelCh chan struct{}
	closed   bool
	pid      int   // M4 P0-2b：模拟子进程 PID（0 时 ProcessPID 返回默认 4321）
	pingErr  error // M4 P3：`_aranea/ping` 探测注入错误（nil=pong）
	killed   bool  // M4 P3：取消宽限升级链强杀标记
}

func (s *mockACPSession) Prepare(ctx context.Context, cwd string, h EventHandler) (string, error) {
	if s.prepareFn != nil {
		return s.prepareFn(ctx, cwd, h)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessionID == "" {
		s.sessionID = "acp-session"
	}
	return s.sessionID, nil
}

func (s *mockACPSession) Load(ctx context.Context, cwd, sessionID string) error {
	var err error
	if s.loadFn != nil {
		err = s.loadFn(ctx, cwd, sessionID)
	}
	if err == nil {
		s.mu.Lock()
		s.sessionID = sessionID
		s.mu.Unlock()
	}
	return err
}

func (s *mockACPSession) Capabilities() SessionCapabilities { return s.caps }
func (s *mockACPSession) SessionID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessionID
}

func (s *mockACPSession) Prompt(ctx context.Context, cwd, prompt string, h EventHandler) (string, error) {
	return s.promptFn(ctx, cwd, prompt, h)
}

func (s *mockACPSession) Cancel(_ context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancelCh != nil {
		close(s.cancelCh)
	}
	return nil
}

func (s *mockACPSession) Kill(_ context.Context) error {
	if s.killFn != nil {
		s.killFn()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.killed = true
	return nil
}

func (s *mockACPSession) Ping(_ context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pingErr
}

func (s *mockACPSession) wasKilled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.killed
}

func (s *mockACPSession) ProcessPID() int {
	if s.pid == 0 {
		return 4321
	}
	return s.pid
}

func (s *mockACPSession) Close() error { s.closed = true; return nil }

type mockSessionFactory struct {
	mu       sync.Mutex
	sessions []*mockACPSession
	spawnErr error
	spawnCtx context.Context // 最近一次 Spawn 收到的 ctx
}

func (f *mockSessionFactory) Spawn(ctx context.Context, agent *CodingAgent) (ACPSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.spawnCtx = ctx
	if f.spawnErr != nil {
		return nil, f.spawnErr
	}
	if len(f.sessions) == 0 {
		return nil, errors.New("no mock session left")
	}
	s := f.sessions[0]
	f.sessions = f.sessions[1:]
	return s, nil
}

// ---------- 测试辅助 ----------

type testEnv struct {
	agents   *mockAgentRepo
	projects *mockProjectRepo
	tasks    *mockTaskRepo
	factory  *mockSessionFactory
	uc       *AgentBridgeUsecase
}

func newTestEnv() *testEnv {
	e := &testEnv{
		agents:   &mockAgentRepo{byKey: map[string]*CodingAgent{}},
		projects: &mockProjectRepo{byName: map[string]*CodingProject{}},
		tasks:    newMockTaskRepo(),
		factory:  &mockSessionFactory{},
	}
	e.uc = NewAgentBridgeUsecase(UsecaseDeps{
		Agents:   e.agents,
		Projects: e.projects,
		Tasks:    e.tasks,
		Sessions: e.factory,
	})
	return e
}

func (e *testEnv) seedAgent(key string, enabled bool) {
	e.agents.byKey["default/"+key] = &CodingAgent{
		ID: "agent-" + key, Workspace: "default", AgentKey: key,
		DisplayName: key, Command: key, Enabled: enabled,
	}
}

func (e *testEnv) seedProject(name, path string) {
	e.projects.byName["default/"+name] = &CodingProject{
		ID: "proj-" + name, Workspace: "default", Name: name, Path: path,
	}
}

func waitStatus(t *testing.T, repo *mockTaskRepo, id string, want TaskStatus) *CodingTask {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		task, err := repo.Get(context.Background(), id)
		if err == nil && task.Status == want {
			return task
		}
		time.Sleep(5 * time.Millisecond)
	}
	task, _ := repo.Get(context.Background(), id)
	t.Fatalf("task %s did not reach %s (current=%v)", id, want, task)
	return nil
}

func noopHandler() EventHandler { return discardHandler{} }

type discardHandler struct{}

func (discardHandler) OnUpdate(_, _ string) {}
func (discardHandler) OnPermission(_ context.Context, _ string, opts []PermissionOption) (string, error) {
	if len(opts) == 0 {
		return "", errors.New("no options")
	}
	return opts[0].OptionID, nil
}

// ---------- Dispatch 测试 ----------

func TestUsecase_DispatchAgentNotFound(t *testing.T) {
	e := newTestEnv()
	e.seedProject("proj", `F:\proj`)
	_, err := e.uc.Dispatch(context.Background(), DispatchInput{
		SessionID: "s1", AgentKey: "ghost", ProjectQuery: "proj", Prompt: "x", Handler: noopHandler(),
	})
	if err == nil {
		t.Fatal("expected error for missing agent")
	}
}

func TestUsecase_DispatchAgentDisabled(t *testing.T) {
	e := newTestEnv()
	e.seedAgent("codebuddy", false)
	e.seedProject("proj", `F:\proj`)
	_, err := e.uc.Dispatch(context.Background(), DispatchInput{
		SessionID: "s1", AgentKey: "codebuddy", ProjectQuery: "proj", Prompt: "x", Handler: noopHandler(),
	})
	if err == nil {
		t.Fatal("expected error for disabled agent")
	}
}

func TestUsecase_DispatchProjectZeroCandidates(t *testing.T) {
	e := newTestEnv()
	e.seedAgent("codebuddy", true)
	e.seedProject("aranea-agents", `F:\aranea-agents`)
	_, err := e.uc.Dispatch(context.Background(), DispatchInput{
		SessionID: "s1", AgentKey: "codebuddy", ProjectQuery: "nothing", Prompt: "x", Handler: noopHandler(),
	})
	if err == nil {
		t.Fatal("expected error for zero candidates")
	}
}

func TestUsecase_DispatchProjectMultipleCandidates(t *testing.T) {
	e := newTestEnv()
	e.seedAgent("codebuddy", true)
	e.seedProject("aranea-agents", `F:\aranea-agents`)
	e.seedProject("aranea-web", `F:\aranea-web`)
	res, err := e.uc.Dispatch(context.Background(), DispatchInput{
		SessionID: "s1", AgentKey: "codebuddy", ProjectQuery: "aranea", Prompt: "x", Handler: noopHandler(),
	})
	if err != nil {
		t.Fatalf("multiple candidates must not error, got %v", err)
	}
	if len(res.Candidates) != 2 {
		t.Fatalf("candidates = %d, want 2", len(res.Candidates))
	}
	if res.Task != nil {
		t.Fatal("no task must be persisted when ambiguous")
	}
	if n := len(e.tasks.byID); n != 0 {
		t.Fatalf("tasks persisted = %d, want 0", n)
	}
}

// 派发请求结束（调用方 ctx 取消）后会话进程必须还活着：Spawn 拿到的 ctx 不能随调用方取消。
func TestUsecase_DispatchSpawnOutlivesCallerContext(t *testing.T) {
	e := newTestEnv()
	e.seedAgent("codebuddy", true)
	e.seedProject("aranea-agents", `F:\aranea-agents`)
	release := make(chan struct{})
	e.factory.sessions = []*mockACPSession{{
		promptFn: func(ctx context.Context, _, _ string, _ EventHandler) (string, error) {
			<-release
			return "ok", nil
		},
	}}
	ctx, cancel := context.WithCancel(context.Background())
	res, err := e.uc.Dispatch(ctx, DispatchInput{SessionID: "s1", AgentKey: "codebuddy", ProjectQuery: "aranea-agents", Prompt: "p", Handler: noopHandler()})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	cancel() // 模拟 HTTP 请求返回
	e.factory.mu.Lock()
	spawnCtx := e.factory.spawnCtx
	e.factory.mu.Unlock()
	if spawnCtx == nil || spawnCtx.Err() != nil {
		t.Fatalf("spawn ctx must not be cancelled with the caller's ctx: %v", spawnCtx)
	}
	close(release)
	waitStatus(t, e.tasks, res.Task.ID, StatusDone)
}

func TestUsecase_DispatchSuccessRunsToDone(t *testing.T) {
	e := newTestEnv()
	e.seedAgent("codebuddy", true)
	e.seedProject("aranea-agents", `F:\aranea-agents`)

	sess := &mockACPSession{
		promptFn: func(ctx context.Context, cwd, prompt string, h EventHandler) (string, error) {
			if cwd != `F:\aranea-agents` {
				t.Errorf("cwd = %q", cwd)
			}
			h.OnUpdate("agent_message_chunk", "工作中")
			return "完成了 3 处修改", nil
		},
	}
	e.factory.sessions = []*mockACPSession{sess}

	res, err := e.uc.Dispatch(context.Background(), DispatchInput{
		SessionID: "s1", AgentKey: "codebuddy", ProjectQuery: "aranea-agents",
		Prompt: "修复样式", Handler: noopHandler(),
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if res.Task == nil || res.Task.Status != StatusRunning {
		t.Fatalf("task = %+v, want running", res.Task)
	}
	if len(res.Candidates) != 0 {
		t.Fatalf("unexpected candidates: %+v", res.Candidates)
	}

	done := waitStatus(t, e.tasks, res.Task.ID, StatusDone)
	if done.Summary != "完成了 3 处修改" {
		t.Fatalf("summary = %q", done.Summary)
	}
	if done.CompletedAt == "" {
		t.Fatal("completed_at must be set")
	}
	// M4 P0-2b（S4）：派发后子进程 PID 已持久化，且跨状态迁移存续。
	if done.ChildPID != 4321 {
		t.Fatalf("child_pid = %d, want persisted 4321 from mock session", done.ChildPID)
	}
}

func TestUsecase_DispatchSpawnFailMarksTaskFailed(t *testing.T) {
	e := newTestEnv()
	e.seedAgent("codebuddy", true)
	e.seedProject("proj", `F:\proj`)
	e.factory.spawnErr = errors.New("spawn: executable file not found in %PATH%")

	_, err := e.uc.Dispatch(context.Background(), DispatchInput{
		SessionID: "s1", AgentKey: "codebuddy", ProjectQuery: "proj", Prompt: "x", Handler: noopHandler(),
	})
	if err == nil {
		t.Fatal("expected spawn error")
	}
	// 任务已落库为 failed（无僵死 dispatched）。
	for _, tk := range e.tasks.byID {
		if tk.Status != StatusFailed {
			t.Fatalf("task status = %s, want failed", tk.Status)
		}
		if tk.Error == "" {
			t.Fatal("error must be recorded")
		}
	}
}

func TestUsecase_DispatchPromptErrorMarksFailed(t *testing.T) {
	e := newTestEnv()
	e.seedAgent("codebuddy", true)
	e.seedProject("proj", `F:\proj`)
	e.factory.sessions = []*mockACPSession{{
		promptFn: func(ctx context.Context, _, _ string, _ EventHandler) (string, error) {
			return "", errors.New("agent crashed: exit status 1")
		},
	}}

	res, err := e.uc.Dispatch(context.Background(), DispatchInput{
		SessionID: "s1", AgentKey: "codebuddy", ProjectQuery: "proj", Prompt: "x", Handler: noopHandler(),
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	failed := waitStatus(t, e.tasks, res.Task.ID, StatusFailed)
	if failed.Error == "" {
		t.Fatal("error must be recorded")
	}
}

func TestUsecase_DispatchConcurrencyLimit(t *testing.T) {
	e := newTestEnv()
	e.seedAgent("codebuddy", true)
	e.seedProject("proj", `F:\proj`)

	// 两个同 agent 活跃任务（running）。
	for i := 0; i < 2; i++ {
		tk := &CodingTask{
			Workspace: "default", SessionID: "s1", AgentID: "agent-codebuddy",
			ProjectID: "proj-proj", Prompt: "x", Status: StatusRunning,
		}
		if err := e.tasks.Create(context.Background(), tk); err != nil {
			t.Fatal(err)
		}
	}
	e.factory.sessions = []*mockACPSession{{
		promptFn: func(ctx context.Context, _, _ string, _ EventHandler) (string, error) { return "ok", nil },
	}}

	_, err := e.uc.Dispatch(context.Background(), DispatchInput{
		SessionID: "s1", AgentKey: "codebuddy", ProjectQuery: "proj", Prompt: "x", Handler: noopHandler(),
	})
	if err == nil {
		t.Fatal("expected concurrency limit error")
	}
}

// ---------- Cancel 测试 ----------

func TestUsecase_CancelRunningTask(t *testing.T) {
	e := newTestEnv()
	e.seedAgent("codebuddy", true)
	e.seedProject("proj", `F:\proj`)

	promptBlocked := make(chan struct{})
	cancelCh := make(chan struct{})
	sess := &mockACPSession{
		cancelCh: cancelCh,
		promptFn: func(ctx context.Context, _, _ string, _ EventHandler) (string, error) {
			close(promptBlocked)
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-cancelCh: // 真实实现：Cancel 中断进行中的 Prompt
				return "", context.Canceled
			}
		},
	}
	e.factory.sessions = []*mockACPSession{sess}

	res, err := e.uc.Dispatch(context.Background(), DispatchInput{
		SessionID: "s1", AgentKey: "codebuddy", ProjectQuery: "proj", Prompt: "x", Handler: noopHandler(),
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	<-promptBlocked // 确认 Prompt 已在执行

	if err := e.uc.Cancel(context.Background(), res.Task.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	cancelled := waitStatus(t, e.tasks, res.Task.ID, StatusCancelled)
	if cancelled.CompletedAt == "" {
		t.Fatal("completed_at must be set on cancel")
	}
}

// TestUsecase_CancelAwaitingApprovalTask M4 P0-3（S5）：审批中取消走
// awaiting_approval→cancelling 合法边（不再 Conflict），run 收尾 cancelled。
func TestUsecase_CancelAwaitingApprovalTask(t *testing.T) {
	e := newTestEnv()
	e.seedAgent("codebuddy", true)
	e.seedProject("proj", `F:\proj`)

	promptBlocked := make(chan struct{})
	cancelCh := make(chan struct{})
	e.factory.sessions = []*mockACPSession{{
		cancelCh: cancelCh,
		promptFn: func(ctx context.Context, _, _ string, _ EventHandler) (string, error) {
			close(promptBlocked)
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-cancelCh:
				return "", context.Canceled
			}
		},
	}}
	res, err := e.uc.Dispatch(context.Background(), DispatchInput{
		SessionID: "s1", AgentKey: "codebuddy", ProjectQuery: "proj", Prompt: "x", Handler: noopHandler(),
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	<-promptBlocked
	if err := e.uc.MarkAwaitingApproval(res.Task.ID); err != nil {
		t.Fatalf("mark awaiting: %v", err)
	}
	if err := e.uc.Cancel(context.Background(), res.Task.ID); err != nil {
		t.Fatalf("cancel under awaiting_approval must not conflict: %v", err)
	}
	waitStatus(t, e.tasks, res.Task.ID, StatusCancelled)
}

func TestUsecase_CancelTerminalTaskConflicts(t *testing.T) {
	e := newTestEnv()
	tk := &CodingTask{
		Workspace: "default", SessionID: "s", AgentID: "a", ProjectID: "p",
		Prompt: "x", Status: StatusDone,
	}
	if err := e.tasks.Create(context.Background(), tk); err != nil {
		t.Fatal(err)
	}
	if err := e.uc.Cancel(context.Background(), tk.ID); err == nil {
		t.Fatal("expected conflict cancelling terminal task")
	}
}

// ---------- 终态监听（TaskListener） ----------

func TestUsecase_ListenerNotifiedOnDone(t *testing.T) {
	e := newTestEnv()
	lis := &mockListener{}
	e.uc = NewAgentBridgeUsecase(UsecaseDeps{
		Agents: e.agents, Projects: e.projects, Tasks: e.tasks,
		Sessions: e.factory, Listener: lis,
	})
	e.seedAgent("codebuddy", true)
	e.seedProject("proj", `F:\proj`)
	e.factory.sessions = []*mockACPSession{{
		promptFn: func(_ context.Context, _, _ string, h EventHandler) (string, error) {
			h.OnUpdate("agent_message_chunk", "a")
			h.OnUpdate("agent_message_chunk", "b")
			return "done-summary", nil
		},
	}}

	res, err := e.uc.Dispatch(context.Background(), DispatchInput{
		SessionID: "s1", AgentKey: "codebuddy", ProjectQuery: "proj", Prompt: "x", Handler: noopHandler(),
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	got := lis.waitN(t, 1)[0]
	if got.ID != res.Task.ID || got.Status != StatusDone {
		t.Fatalf("notified task = %s/%s, want %s/done", got.ID, got.Status, res.Task.ID)
	}
	if got.Summary != "done-summary" {
		t.Fatalf("summary = %q", got.Summary)
	}
	if got.ProgressCount != 2 {
		t.Fatalf("progress_count = %d, want 2", got.ProgressCount)
	}
}

func TestUsecase_ListenerNotifiedOnFailureAndCancel(t *testing.T) {
	e := newTestEnv()
	lis := &mockListener{}
	e.uc = NewAgentBridgeUsecase(UsecaseDeps{
		Agents: e.agents, Projects: e.projects, Tasks: e.tasks,
		Sessions: e.factory, Listener: lis,
	})
	e.seedAgent("codebuddy", true)
	e.seedProject("proj", `F:\proj`)

	// 失败路径
	e.factory.sessions = []*mockACPSession{{
		promptFn: func(context.Context, string, string, EventHandler) (string, error) {
			return "", errors.New("boom")
		},
	}}
	res, err := e.uc.Dispatch(context.Background(), DispatchInput{
		SessionID: "s1", AgentKey: "codebuddy", ProjectQuery: "proj", Prompt: "x", Handler: noopHandler(),
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	_ = res
	got := lis.waitN(t, 1)[0]
	if got.Status != StatusFailed || got.Error == "" {
		t.Fatalf("notified = %s/%q, want failed with error", got.Status, got.Error)
	}

	// 取消路径
	cancelCh := make(chan struct{})
	blocked := make(chan struct{})
	e.factory.sessions = []*mockACPSession{{
		cancelCh: cancelCh,
		promptFn: func(ctx context.Context, _, _ string, _ EventHandler) (string, error) {
			close(blocked)
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-cancelCh:
				return "", context.Canceled
			}
		},
	}}
	res2, err := e.uc.Dispatch(context.Background(), DispatchInput{
		SessionID: "s1", AgentKey: "codebuddy", ProjectQuery: "proj", Prompt: "y", Handler: noopHandler(),
	})
	if err != nil {
		t.Fatalf("dispatch2: %v", err)
	}
	<-blocked
	if err := e.uc.Cancel(context.Background(), res2.Task.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	got2 := lis.waitN(t, 2)[1]
	if got2.ID != res2.Task.ID || got2.Status != StatusCancelled {
		t.Fatalf("notified = %s/%s, want %s/cancelled", got2.ID, got2.Status, res2.Task.ID)
	}
}

func TestUsecase_ListenerNotifiedOnSpawnFailure(t *testing.T) {
	e := newTestEnv()
	lis := &mockListener{}
	e.uc = NewAgentBridgeUsecase(UsecaseDeps{
		Agents: e.agents, Projects: e.projects, Tasks: e.tasks,
		Sessions: e.factory, Listener: lis,
	})
	e.seedAgent("codebuddy", true)
	e.seedProject("proj", `F:\proj`)
	e.factory.spawnErr = errors.New("command not found")

	_, err := e.uc.Dispatch(context.Background(), DispatchInput{
		SessionID: "s1", AgentKey: "codebuddy", ProjectQuery: "proj", Prompt: "x", Handler: noopHandler(),
	})
	if err == nil {
		t.Fatal("expected spawn error")
	}
	got := lis.waitN(t, 1)[0]
	if got.Status != StatusFailed {
		t.Fatalf("notified = %s, want failed", got.Status)
	}
}

// TestUsecase_PromptPanicRecovered：run goroutine 内 Prompt panic 必须被 recover，
// 任务推进 failed 并通知 listener（K7：后台 goroutine panic 恢复必须留痕）。
func TestUsecase_PromptPanicRecovered(t *testing.T) {
	e := newTestEnv()
	lis := &mockListener{}
	e.uc = NewAgentBridgeUsecase(UsecaseDeps{
		Agents: e.agents, Projects: e.projects, Tasks: e.tasks,
		Sessions: e.factory, Listener: lis,
	})
	e.seedAgent("codebuddy", true)
	e.seedProject("proj", `F:\proj`)
	e.factory.sessions = []*mockACPSession{{
		promptFn: func(context.Context, string, string, EventHandler) (string, error) {
			panic("acp conn exploded")
		},
	}}

	res, err := e.uc.Dispatch(context.Background(), DispatchInput{
		SessionID: "s1", AgentKey: "codebuddy", ProjectQuery: "proj", Prompt: "x", Handler: noopHandler(),
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	got := lis.waitN(t, 1)[0]
	if got.ID != res.Task.ID || got.Status != StatusFailed {
		t.Fatalf("notified = %s/%s, want %s/failed", got.ID, got.Status, res.Task.ID)
	}
	if !strings.Contains(got.Error, "panic") {
		t.Fatalf("panic task error = %q, want contains panic", got.Error)
	}
}

// ---------- 启动恢复 ----------

func TestUsecase_RecoverActiveTasksReportsUpdateFailures(t *testing.T) {
	e := newTestEnv()
	failed := &CodingTask{Workspace: "default", SessionID: "s", AgentID: "a", ProjectID: "p", Status: StatusRunning}
	recovered := &CodingTask{Workspace: "default", SessionID: "s", AgentID: "a", ProjectID: "p", Status: StatusAwaitingApproval}
	for _, task := range []*CodingTask{failed, recovered} {
		if err := e.tasks.Create(context.Background(), task); err != nil {
			t.Fatal(err)
		}
	}
	updateErr := errors.New("task update unavailable")
	e.tasks.updateStatusHook = func(id string) error {
		if id == failed.ID {
			return updateErr
		}
		return nil
	}
	err := e.uc.RecoverActiveTasks(context.Background())
	if !errors.Is(err, updateErr) || !strings.Contains(err.Error(), failed.ID) {
		t.Fatalf("recover error = %v, want task-wrapped update failure", err)
	}
	if got := e.tasks.byID[failed.ID].Status; got != StatusRunning {
		t.Fatalf("failed task status = %s, want still running", got)
	}
	if got := e.tasks.byID[recovered.ID].Status; got != StatusFailed {
		t.Fatalf("other task status = %s, want recovered as failed", got)
	}
}

// TestUsecase_RecoverReapsOrphanPIDs M4 P0-4（S4）：重启恢复先按 child_pid
// 收割孤儿进程树再标记 failed；未配 reaper 时保持旧行为（仅标记）。
func TestUsecase_RecoverReapsOrphanPIDs(t *testing.T) {
	reaped := make(chan int, 4)
	e := newTestEnv()
	e.uc = NewAgentBridgeUsecase(UsecaseDeps{
		Agents: e.agents, Projects: e.projects, Tasks: e.tasks,
		Sessions: e.factory,
		Reaper:   func(pid int) error { reaped <- pid; return nil },
	})
	// ①活跃任务带 child_pid → 收割并标记 failed
	tk1 := &CodingTask{Workspace: "default", SessionID: "s", AgentID: "a", ProjectID: "p",
		Prompt: "x", Status: StatusRunning, ChildPID: 9911}
	// ②活跃任务无 child_pid（从未 spawn 成功）→ 不收割，仅标记
	tk2 := &CodingTask{Workspace: "default", SessionID: "s", AgentID: "a", ProjectID: "p",
		Prompt: "y", Status: StatusAwaitingApproval}
	for _, tk := range []*CodingTask{tk1, tk2} {
		if err := e.tasks.Create(context.Background(), tk); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.uc.RecoverActiveTasks(context.Background()); err != nil {
		t.Fatalf("recover: %v", err)
	}
	select {
	case pid := <-reaped:
		if pid != 9911 {
			t.Fatalf("reaped pid = %d, want 9911", pid)
		}
	case <-time.After(time.Second):
		t.Fatal("orphan pid was not reaped")
	}
	select {
	case pid := <-reaped:
		t.Fatalf("unexpected extra reap: pid=%d", pid)
	case <-time.After(50 * time.Millisecond):
	}
	for _, tk := range e.tasks.byID {
		if tk.Status != StatusFailed {
			t.Fatalf("task %s = %s, want failed", tk.ID, tk.Status)
		}
	}
	// 无 reaper：旧行为（仅标记，不 panic）
	e2 := newTestEnv()
	tk := &CodingTask{Workspace: "default", SessionID: "s", AgentID: "a", ProjectID: "p",
		Prompt: "z", Status: StatusRunning, ChildPID: 9922}
	if err := e2.tasks.Create(context.Background(), tk); err != nil {
		t.Fatal(err)
	}
	if err := e2.uc.RecoverActiveTasks(context.Background()); err != nil {
		t.Fatalf("recover without reaper: %v", err)
	}
	if got := e2.tasks.byID[tk.ID].Status; got != StatusFailed {
		t.Fatalf("task = %s, want failed", got)
	}
}

func TestUsecase_DispatchPersistsRealSessionBeforePrompt(t *testing.T) {
	e := newTestEnv()
	e.seedAgent("codebuddy", true)
	e.seedProject("proj", `F:\proj`)
	sess := &mockACPSession{
		prepareFn: func(context.Context, string, EventHandler) (string, error) { return "real-provider-session", nil },
		promptFn: func(_ context.Context, _, _ string, _ EventHandler) (string, error) {
			active, err := e.tasks.ListActive(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if len(active) != 1 || active[0].ACPSessionID != "real-provider-session" {
				t.Fatalf("prompt observed tasks = %+v, want persisted real session", active)
			}
			return "done", nil
		},
	}
	e.factory.sessions = []*mockACPSession{sess}
	if _, err := e.uc.Dispatch(context.Background(), DispatchInput{
		SessionID: "s1", AgentKey: "codebuddy", ProjectQuery: "proj", Prompt: "original", Handler: noopHandler(),
	}); err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	waitStatus(t, e.tasks, "task-1", StatusDone)
}

func TestUsecase_DispatchRejectsPlaceholderSessionID(t *testing.T) {
	e := newTestEnv()
	e.seedAgent("codebuddy", true)
	e.seedProject("proj", `F:\proj`)
	sess := &mockACPSession{
		prepareFn: func(context.Context, string, EventHandler) (string, error) {
			active, err := e.tasks.ListActive(context.Background())
			if err != nil {
				return "", err
			}
			return active[0].ID, nil
		},
		promptFn: func(context.Context, string, string, EventHandler) (string, error) {
			t.Fatal("prompt must not run with a placeholder session ID")
			return "", nil
		},
	}
	e.factory.sessions = []*mockACPSession{sess}
	if _, err := e.uc.Dispatch(context.Background(), DispatchInput{
		SessionID: "s1", AgentKey: "codebuddy", ProjectQuery: "proj", Prompt: "original", Handler: noopHandler(),
	}); err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	got := waitStatus(t, e.tasks, "task-1", StatusFailed)
	if !strings.Contains(got.Error, "invalid session ID") {
		t.Fatalf("task error = %q", got.Error)
	}
}

func TestUsecase_RecoverActiveTasksCapabilityMatrix(t *testing.T) {
	e := newTestEnv()
	e.seedAgent("codebuddy", true)
	e.seedProject("proj", `F:\proj`)
	loadCalls := 0
	promptCalls := 0
	newSession := func(caps SessionCapabilities) *mockACPSession {
		return &mockACPSession{
			caps: caps,
			loadFn: func(context.Context, string, string) error {
				loadCalls++
				return nil
			},
			promptFn: func(context.Context, string, string, EventHandler) (string, error) {
				promptCalls++
				return "", nil
			},
		}
	}
	e.factory.sessions = []*mockACPSession{newSession(SessionCapabilities{LoadSession: true}), newSession(SessionCapabilities{})}
	resumable := &CodingTask{Workspace: "default", SessionID: "s", AgentID: "agent-codebuddy", ProjectID: "proj-proj", Status: StatusRunning, ACPSessionID: "real-a", ChildPID: 9911}
	unsupported := &CodingTask{Workspace: "default", SessionID: "s", AgentID: "agent-codebuddy", ProjectID: "proj-proj", Status: StatusRunning, ACPSessionID: "real-b"}
	placeholder := &CodingTask{Workspace: "default", SessionID: "s", AgentID: "agent-codebuddy", ProjectID: "proj-proj", Status: StatusRunning}
	awaiting := &CodingTask{Workspace: "default", SessionID: "s", AgentID: "agent-codebuddy", ProjectID: "proj-proj", Status: StatusAwaitingApproval, ACPSessionID: "real-c"}
	for _, task := range []*CodingTask{resumable, unsupported, placeholder, awaiting} {
		if err := e.tasks.Create(context.Background(), task); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.tasks.UpdateStatus(context.Background(), placeholder.ID, StatusRunning, StatusRunning, TaskPatch{ACPSessionID: stringPtr(placeholder.ID)}); err != nil {
		t.Fatal(err)
	}
	if err := e.uc.RecoverActiveTasks(context.Background()); err != nil {
		t.Fatalf("recover: %v", err)
	}
	got, _ := e.tasks.Get(context.Background(), resumable.ID)
	if got.Status != StatusRunning || got.ChildPID != 0 || got.LivenessState != "lost" {
		t.Fatalf("resumable task = %+v", got)
	}
	for _, task := range []*CodingTask{unsupported, placeholder, awaiting} {
		got, _ := e.tasks.Get(context.Background(), task.ID)
		if got.Status != StatusFailed || got.Error == "" {
			t.Fatalf("task %s = %+v, want failed with reason", task.ID, got)
		}
	}
	if loadCalls != 0 || promptCalls != 0 {
		t.Fatalf("recovery replayed provider actions: load=%d prompt=%d", loadCalls, promptCalls)
	}
}

func TestUsecase_ResumeTaskUnsupportedDoesNotCreateTaskOrReplay(t *testing.T) {
	e := newTestEnv()
	e.seedAgent("codebuddy", true)
	e.seedProject("proj", `F:\proj`)
	task := &CodingTask{Workspace: "default", SessionID: "s", AgentID: "agent-codebuddy", ProjectID: "proj-proj", Prompt: "original", Status: StatusRunning, ACPSessionID: "real-session"}
	if err := e.tasks.Create(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	sess := &mockACPSession{promptFn: func(context.Context, string, string, EventHandler) (string, error) {
		t.Fatal("unsupported resume must not prompt")
		return "", nil
	}}
	e.factory.sessions = []*mockACPSession{sess}
	if err := e.uc.ResumeTask(context.Background(), task.ID, "continue", noopHandler()); err == nil {
		t.Fatal("expected unsupported resume error")
	}
	got, _ := e.tasks.Get(context.Background(), task.ID)
	if got.Status != StatusFailed {
		t.Fatalf("task status = %s, want failed", got.Status)
	}
	active, _ := e.tasks.ListActive(context.Background())
	all, _ := e.tasks.ListRecent(context.Background(), 100, "")
	if len(active) != 0 || len(all) != 1 {
		t.Fatalf("resume created duplicate task: active=%d all=%d", len(active), len(all))
	}
}

func TestUsecase_ResumeTaskLoadsPersistedSessionAndSendsOnlyContinuation(t *testing.T) {
	e := newTestEnv()
	e.seedAgent("codebuddy", true)
	e.seedProject("proj", `F:\proj`)
	task := &CodingTask{Workspace: "default", SessionID: "s", AgentID: "agent-codebuddy", ProjectID: "proj-proj", Prompt: "original", Status: StatusRunning, ACPSessionID: "real-session"}
	if err := e.tasks.Create(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	loaded := make(chan [2]string, 1)
	prompted := make(chan string, 1)
	sess := &mockACPSession{
		caps: SessionCapabilities{LoadSession: true},
		loadFn: func(_ context.Context, cwd, sessionID string) error {
			loaded <- [2]string{cwd, sessionID}
			return nil
		},
		promptFn: func(_ context.Context, _, prompt string, _ EventHandler) (string, error) {
			prompted <- prompt
			return "done", nil
		},
	}
	e.factory.sessions = []*mockACPSession{sess}
	if err := e.uc.ResumeTask(context.Background(), task.ID, "continue", noopHandler()); err != nil {
		t.Fatalf("resume: %v", err)
	}
	select {
	case got := <-loaded:
		if got != [2]string{`F:\proj`, "real-session"} {
			t.Fatalf("loaded = %v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("session/load was not called")
	}
	select {
	case got := <-prompted:
		if got != "continue" {
			t.Fatalf("prompt = %q, want only explicit continuation", got)
		}
	case <-time.After(time.Second):
		t.Fatal("continuation prompt was not sent")
	}
	waitStatus(t, e.tasks, task.ID, StatusDone)
}

func TestUsecase_ResumeTaskLoadFailureMarksNonResumable(t *testing.T) {
	e := newTestEnv()
	e.seedAgent("codebuddy", true)
	e.seedProject("proj", `F:\proj`)
	task := &CodingTask{Workspace: "default", SessionID: "s", AgentID: "agent-codebuddy", ProjectID: "proj-proj", Prompt: "original", Status: StatusRunning, ACPSessionID: "stale-session"}
	if err := e.tasks.Create(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	sess := &mockACPSession{caps: SessionCapabilities{LoadSession: true}, loadFn: func(context.Context, string, string) error {
		return errors.New("stale session")
	}}
	e.factory.sessions = []*mockACPSession{sess}
	if err := e.uc.ResumeTask(context.Background(), task.ID, "continue", noopHandler()); err == nil {
		t.Fatal("expected load failure")
	}
	got, _ := e.tasks.Get(context.Background(), task.ID)
	if got.Status != StatusFailed || !strings.Contains(got.Error, "stale or unavailable") {
		t.Fatalf("task = %+v", got)
	}
}

func TestUsecase_DispatchAllowsNonProviderSessions(t *testing.T) {
	e := newTestEnv()
	e.seedAgent("fleet:tool", true)
	e.seedProject("proj", `F:\proj`)
	prompted := false
	sess := &mockACPSession{
		prepareFn: func(context.Context, string, EventHandler) (string, error) {
			return "", ErrProviderSessionUnsupported
		},
		promptFn: func(context.Context, string, string, EventHandler) (string, error) {
			prompted = true
			return "done", nil
		},
	}
	e.factory.sessions = []*mockACPSession{sess}
	if _, err := e.uc.Dispatch(context.Background(), DispatchInput{
		SessionID: "s", AgentKey: "fleet:tool", ProjectQuery: "proj", Prompt: "run", Handler: noopHandler(),
	}); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e.tasks, "task-1", StatusDone)
	if !prompted {
		t.Fatal("non-provider session was not prompted")
	}
}

func TestUsecase_ResumeTaskCancelDuringLoadTerminatesProvider(t *testing.T) {
	e := newTestEnv()
	e.uc.livenessCfg.CancelGrace = time.Millisecond
	e.seedAgent("codebuddy", true)
	e.seedProject("proj", `F:\proj`)
	task := &CodingTask{Workspace: "default", SessionID: "s", AgentID: "agent-codebuddy", ProjectID: "proj-proj", Status: StatusRunning, ACPSessionID: "real-session"}
	if err := e.tasks.Create(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	var killOnce sync.Once
	killed := make(chan struct{})
	sess := &mockACPSession{caps: SessionCapabilities{LoadSession: true}}
	sess.loadFn = func(context.Context, string, string) error {
		close(started)
		<-killed
		return context.Canceled
	}
	sess.killFn = func() { killOnce.Do(func() { close(killed) }) }
	e.factory.sessions = []*mockACPSession{sess}
	done := make(chan error, 1)
	go func() { done <- e.uc.ResumeTask(context.Background(), task.ID, "continue", noopHandler()) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("load did not start")
	}
	if err := e.uc.Cancel(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("resume did not unblock on cancellation")
	}
	waitStatus(t, e.tasks, task.ID, StatusCancelled)
	if !sess.wasKilled() {
		t.Fatal("provider was not killed after cancelled load")
	}
}

func TestUsecase_RecoverActiveTasks(t *testing.T) {
	e := newTestEnv()
	for i, st := range []TaskStatus{StatusDispatched, StatusRunning, StatusAwaitingApproval, StatusCancelling, StatusDone} {
		tk := &CodingTask{
			Workspace: "default", SessionID: "s", AgentID: "a", ProjectID: "p",
			Prompt: fmt.Sprint(i), Status: st,
		}
		if err := e.tasks.Create(context.Background(), tk); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.uc.RecoverActiveTasks(context.Background()); err != nil {
		t.Fatalf("recover: %v", err)
	}
	active, err := e.tasks.ListActive(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 0 {
		t.Fatalf("active after recover = %d, want 0", len(active))
	}
	for _, tk := range e.tasks.byID {
		if tk.Status == StatusDone {
			continue // 原终态不动
		}
		if tk.Status != StatusFailed || tk.Error == "" {
			t.Fatalf("task %s = %s/%q, want failed with reason", tk.ID, tk.Status, tk.Error)
		}
	}
}
