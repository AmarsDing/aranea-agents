package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"aranea-agents/internal/agentbridge/acp"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/agentbridge"
	"aranea-agents/internal/biz/decision"
	"aranea-agents/internal/biz/fleet"
	"aranea-agents/internal/event"
	"aranea-agents/internal/tools/preview"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/loggateway"
)

// bridgeProgressWindow 进度事件限流窗口（每任务 leading-edge，设计 §11：
// session/update 每任务 5s 窗口聚合 1 条，禁止每事件一条）。
const bridgeProgressWindow = 5 * time.Second

func agentBridgeCallerWorkspace(ctx context.Context) string {
	if ctx != nil {
		if principal, ok := auth.FromContext(ctx); ok && principal != nil {
			return principal.EffectiveWorkspaceID()
		}
		if id, ok := workspace.FromContext(ctx); ok {
			return id
		}
	}
	return workspace.DefaultWorkspaceID
}

func withAgentBridgeWorkspace(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return workspace.WithContext(ctx, agentBridgeCallerWorkspace(ctx))
}

func redactCodingTask(t *agentbridge.CodingTask) *agentbridge.CodingTask {
	if t == nil {
		return nil
	}
	cp := *t
	cp.Summary = preview.RedactAndTruncate(cp.Summary, acpSummaryLimit)
	cp.Error = preview.RedactAndTruncate(cp.Error, acpSummaryLimit)
	cp.LastExcerpt = preview.RedactAndTruncate(cp.LastExcerpt, acpSummaryLimit)
	return &cp
}

func redactCodingTaskEvents(events []*agentbridge.CodingTaskEvent) []*agentbridge.CodingTaskEvent {
	out := make([]*agentbridge.CodingTaskEvent, len(events))
	for i, ev := range events {
		if ev == nil {
			continue
		}
		cp := *ev
		cp.Title = preview.RedactAndTruncate(cp.Title, acpSummaryLimit)
		cp.Text = preview.RedactAndTruncate(cp.Text, acpSummaryLimit)
		out[i] = &cp
	}
	return out
}

// 前端 WS 通知类型（设计 §9：coding_task_progress / coding_task_completed 等）。
const (
	noticeCodingTaskProgress  = "coding_task_progress"
	noticeCodingTaskCompleted = "coding_task_completed"
	noticeCodingTaskFailed    = "coding_task_failed"
	noticeCodingTaskCancelled = "coding_task_cancelled"
	// noticeCodingTaskReviewed 03 P0：验收结果通知。
	noticeCodingTaskReviewed = "coding_task_reviewed"
)

// AgentBridgeServiceDeps 是 AgentBridgeService 的构造依赖。
// 用例经 BindUsecase 二次绑定（构造环：usecase 的 TaskListener 是 service 自身）。
type AgentBridgeServiceDeps struct {
	Agents    agentbridge.AgentRepo
	Projects  agentbridge.ProjectRepo
	Approvals agentbridge.ApprovalRepo
	// Events 03 P0 ④：统一步骤事件持久化（可选：nil 时仅 WS 进度通知不落库回放）。
	Events agentbridge.TaskEventRepo
	Bus    biz.EventBus
	Infra  *event.Infra      // 可选：nil 时流程日志仅落进程日志
	Clock  func() time.Time  // 可选：默认 time.Now（测试注入假时钟）
	Logger loggateway.Logger // 可选：默认 Noop
}

type taskLockEntry struct {
	mu   sync.Mutex
	refs int
}

type taskLockRegistry struct {
	mu    sync.Mutex
	locks map[string]*taskLockEntry
}

func (r *taskLockRegistry) Lock(taskID string) func() {
	r.mu.Lock()
	if r.locks == nil {
		r.locks = make(map[string]*taskLockEntry)
	}
	entry := r.locks[taskID]
	if entry == nil {
		entry = &taskLockEntry{}
		r.locks[taskID] = entry
	}
	entry.refs++
	r.mu.Unlock()
	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		r.mu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(r.locks, taskID)
		}
		r.mu.Unlock()
	}
}

// AgentBridgeService 对 tools/proto 暴露编程桥接用例，并负责：
//   - 进度事件限流聚合（每任务 5s 窗口 leading-edge）
//   - 终态事件发射（实现 agentbridge.TaskListener）
//   - 流程日志（agentbridge.task.* / agentbridge.probe.degraded）
type AgentBridgeService struct {
	agents   agentbridge.AgentRepo
	projects agentbridge.ProjectRepo
	events   agentbridge.TaskEventRepo
	bus      biz.EventBus
	infra    *event.Infra
	clock    func() time.Time
	lg       loggateway.Logger

	mu sync.RWMutex
	uc *agentbridge.AgentBridgeUsecase

	recoveryMu      sync.Mutex
	recoveryDone    chan struct{}
	recoveryErr     error
	recoveryStarted bool

	pending         sync.Map // approvalID → *pendingApproval
	pendingLiv      sync.Map // taskID → *pendingLiveness（M4 P3-5：失联确认卡）
	always          sync.Map // taskID → true (本任务 allow_always)
	permissionLocks taskLockRegistry
	reviewLocks     taskLockRegistry
	confirmSink     ConfirmSink
	approvals       agentbridge.ApprovalRepo
	approvalTimeout time.Duration
	// decisions 是 M80 决策记录采集器（设计 §3.2 row 2 AgentBridge 链）。
	// 可选：nil 时审批决议不双写 decision_records。
	decisions decision.Collector
	// codingMemory 是统一编程记忆用例（可选：nil 时不注入/不沉淀）。
	codingMemory *biz.CodingMemoryUsecase
}

// NewAgentBridgeService 构造服务。
func NewAgentBridgeService(deps AgentBridgeServiceDeps) *AgentBridgeService {
	clock := deps.Clock
	if clock == nil {
		clock = time.Now
	}
	lg := deps.Logger
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &AgentBridgeService{
		agents:    deps.Agents,
		projects:  deps.Projects,
		approvals: deps.Approvals,
		events:    deps.Events,
		bus:       deps.Bus,
		infra:     deps.Infra,
		clock:     clock,
		lg:        lg.With(loggateway.Domain("agentbridge")),
	}
}

// ProvideAgentBridgeService 是 Wire provider：装配 service + usecase 构造环
// （usecase 的 TaskListener 是 service 自身，须 NewAgentBridgeService →
// NewAgentBridgeUsecase(Listener) → BindUsecase 二次绑定，wire 无法表达）。
func ProvideAgentBridgeService(agents agentbridge.AgentRepo, projects agentbridge.ProjectRepo, tasks agentbridge.TaskRepo, events agentbridge.TaskEventRepo, factory agentbridge.SessionFactory, bus biz.EventBus, infra *event.Infra, lg loggateway.Logger) *AgentBridgeService {
	svc := NewAgentBridgeService(AgentBridgeServiceDeps{
		Agents:   agents,
		Projects: projects,
		Events:   events,
		Bus:      bus,
		Infra:    infra,
		Logger:   lg,
	})
	uc := agentbridge.NewAgentBridgeUsecase(agentbridge.UsecaseDeps{
		Agents:   agents,
		Projects: projects,
		Tasks:    tasks,
		Sessions: factory,
		Listener: svc,
		Logger:   lg,
		// M4 P0-4（S4）：重启恢复按 child_pid 收割孤儿子进程树（Windows taskkill /T /F）
		Reaper: acp.ReapOrphanPID,
		// M4 P3（活跃性监管）：G3 失联确认卡 + 阶梯流程日志/提示均由 service 出口。
		Decider: svc,
		Hints:   svc,
	})
	svc.BindUsecase(uc)
	fleet.SetCodingDelegator(svc) // 运行台终端里的编码任务可 fleetctl delegate 转派给别的工具
	return svc
}

// BindUsecase 绑定用例（Wire/测试装配顺序：NewAgentBridgeService →
// NewAgentBridgeUsecase(Listener: svc) → BindUsecase）。
func (s *AgentBridgeService) BindUsecase(uc *agentbridge.AgentBridgeUsecase) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.uc = uc
}

// BeginRecovery closes the startup window before HTTP traffic is admitted.
func (s *AgentBridgeService) BeginRecovery() error {
	if s == nil {
		return nil
	}
	s.recoveryMu.Lock()
	defer s.recoveryMu.Unlock()
	if s.recoveryDone == nil {
		s.recoveryDone = make(chan struct{})
	}
	return nil
}

func (s *AgentBridgeService) startRecovery() error {
	s.recoveryMu.Lock()
	defer s.recoveryMu.Unlock()
	if s.recoveryStarted {
		return apierror.Internal(apierror.DomainAgentBridge, "agentbridge recovery already started")
	}
	s.recoveryStarted = true
	if s.recoveryDone == nil {
		s.recoveryDone = make(chan struct{})
	}
	return nil
}

func (s *AgentBridgeService) finishRecovery(err error) {
	s.recoveryMu.Lock()
	defer s.recoveryMu.Unlock()
	if s.recoveryDone == nil {
		return
	}
	s.recoveryErr = err
	close(s.recoveryDone)
	s.recoveryDone = nil
}

func (s *AgentBridgeService) waitForRecovery(ctx context.Context) error {
	if s == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	s.recoveryMu.Lock()
	done := s.recoveryDone
	s.recoveryMu.Unlock()
	if done == nil {
		s.recoveryMu.Lock()
		defer s.recoveryMu.Unlock()
		return s.recoveryErr
	}
	select {
	case <-done:
		s.recoveryMu.Lock()
		defer s.recoveryMu.Unlock()
		return s.recoveryErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *AgentBridgeService) usecase() (*agentbridge.AgentBridgeUsecase, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.uc == nil {
		return nil, apierror.Internal(apierror.DomainAgentBridge, "agentbridge usecase not bound")
	}
	return s.uc, nil
}

// DispatchTask 派发编程任务：解析项目（歧义返回候选，不发事件）→ 落任务 →
// spawn ACP 会话异步执行。进度经限流 handler 转发，终态经 OnTaskTerminal 发射。
func (s *AgentBridgeService) DispatchTask(ctx context.Context, sessionID, agentKey, projectQuery, prompt string) (*agentbridge.DispatchResult, error) {
	return s.DispatchTaskWithOrigin(ctx, sessionID, agentKey, projectQuery, prompt, "chat")
}

// DispatchTaskWithOrigin 03 P0：同 DispatchTask，额外落发起来源
// （chat=会话内 LLM 派发 / workbench=看板表单直发）。
func (s *AgentBridgeService) DispatchTaskWithOrigin(ctx context.Context, sessionID, agentKey, projectQuery, prompt, origin string) (*agentbridge.DispatchResult, error) {
	return s.dispatchCodingInput(ctx, agentbridge.DispatchInput{SessionID: sessionID, AgentKey: agentKey, ProjectQuery: projectQuery, Prompt: prompt, Origin: origin})
}

// dispatchCodingInput 派单；notes 是写在任务过程最前面的平台说明（为什么选这个工具、接着谁做的）。
func (s *AgentBridgeService) dispatchCodingInput(ctx context.Context, input agentbridge.DispatchInput, notes ...string) (*agentbridge.DispatchResult, error) {
	if err := s.waitForRecovery(ctx); err != nil {
		return nil, err
	}
	ctx = withAgentBridgeWorkspace(ctx)
	uc, err := s.usecase()
	if err != nil {
		return nil, err
	}
	wsID := workspace.IDFromContext(ctx)
	sessionID := input.SessionID
	input.RawPrompt = input.Prompt
	input.Prompt = s.enrichPromptWithCodingMemory(ctx, wsID, input.ProjectQuery, input.Prompt)
	input.Workspace = wsID
	h := newBridgeProgressHandler(s, sessionID)
	input.Handler = h
	res, err := uc.Dispatch(ctx, input)
	if res == nil || res.Task == nil {
		// 歧义/错误路径：无任务实体，释放 handler 等待者且不发任何事件。
		h.bind("", "", "")
		return res, err
	}
	agentKeyResolved, projectName := s.resolveNames(res.Task.Workspace, res.Task.AgentID, res.Task.ProjectID)
	if !res.Replayed {
		// 用户给这个任务选了完全放权：工具的确认请求一律按「这个任务里都允许」答（确认请求要等绑定后才处理，这里先记上不会漏）
		if input.Permission == agentbridge.PermissionFull {
			s.always.Store(res.Task.ID, true)
		}
		if res.RouteReason != "" {
			notes = append(notes, res.RouteReason)
		}
		h.bindWithNotes(res.Task.ID, agentKeyResolved, projectName, notes)
	} else {
		h.bind(res.Task.ID, agentKeyResolved, projectName)
	}
	if res.Replayed || res.Task.Status != agentbridge.StatusRunning {
		return res, nil
	}
	ctx = taskTraceCtx(ctx, res.Task.ID)
	s.emitter(ctx, sessionID).LogDone("agentbridge.task.dispatch", "编程任务已派发",
		event.P("task_id", res.Task.ID),
		event.P("agent_key", agentKeyResolved),
		event.P("project_name", projectName))
	// K7：进程生命周期流程日志。uc.Dispatch 返回成功即 ACP 进程已 spawn。
	s.emitter(ctx, sessionID).LogDone("agentbridge.process.spawn", "编程 Agent 进程已启动",
		event.P("task_id", res.Task.ID),
		event.P("agent_key", agentKeyResolved),
		event.P("project_name", projectName))
	return res, nil
}

// GetTask 查询单个任务。
func (s *AgentBridgeService) GetTask(ctx context.Context, id string) (*agentbridge.CodingTask, error) {
	if err := s.waitForRecovery(ctx); err != nil {
		return nil, err
	}
	ctx = withAgentBridgeWorkspace(ctx)
	uc, err := s.usecase()
	if err != nil {
		return nil, err
	}
	task, err := uc.GetTask(ctx, id)
	if err != nil {
		return nil, err
	}
	return redactCodingTask(task), nil
}

// DeleteTask 删除一条编码任务（若在运行则先终止进程与工作树关联）。
func (s *AgentBridgeService) DeleteTask(ctx context.Context, workspaceID, id string) error {
	if err := s.waitForRecovery(ctx); err != nil {
		return err
	}
	ctx = withAgentBridgeWorkspace(ctx)
	uc, err := s.usecase()
	if err != nil {
		return err
	}
	return uc.DeleteTask(ctx, workspaceID, strings.TrimSpace(id))
}

func (s *AgentBridgeService) resumeCodingSession(ctx context.Context, id, continuation string) error {
	if err := s.waitForRecovery(ctx); err != nil {
		return err
	}
	uc, err := s.usecase()
	if err != nil {
		return err
	}
	task, err := uc.GetTask(ctx, id)
	if err != nil {
		return err
	}
	if !agentbridge.SessionCanResume(task) {
		return apierror.Conflict(apierror.DomainAgentBridge, "task session cannot be resumed")
	}
	agent, project := s.resolveNames(task.Workspace, task.AgentID, task.ProjectID)
	handler := newBridgeProgressHandler(s, task.SessionID)
	handler.bind(task.ID, agent, project)
	return uc.ResumeTask(ctx, task.ID, continuation, handler)
}

// ListSessionTasks 列出会话任务（按创建时间倒序）。
func (s *AgentBridgeService) ListSessionTasks(ctx context.Context, sessionID string, limit int) ([]*agentbridge.CodingTask, error) {
	if err := s.waitForRecovery(ctx); err != nil {
		return nil, err
	}
	ctx = withAgentBridgeWorkspace(ctx)
	uc, err := s.usecase()
	if err != nil {
		return nil, err
	}
	tasks, err := uc.ListSessionTasks(ctx, sessionID, limit)
	if err != nil {
		return nil, err
	}
	for i, task := range tasks {
		tasks[i] = redactCodingTask(task)
	}
	return tasks, nil
}

// ListRecentTasks 03 P0：跨会话看板（agentKey 空=全部工具）。
func (s *AgentBridgeService) ListRecentTasks(ctx context.Context, limit int, agentKey string) ([]*agentbridge.CodingTask, error) {
	if err := s.waitForRecovery(ctx); err != nil {
		return nil, err
	}
	ctx = withAgentBridgeWorkspace(ctx)
	uc, err := s.usecase()
	if err != nil {
		return nil, err
	}
	tasks, err := uc.ListRecentTasks(ctx, limit, agentKey)
	if err != nil {
		return nil, err
	}
	for i, task := range tasks {
		tasks[i] = redactCodingTask(task)
	}
	return tasks, nil
}

// ListTaskEvents 03 P0 ④：任务步骤事件增量拉取（afterSeq 回放游标）。
func (s *AgentBridgeService) ListTaskEvents(ctx context.Context, taskID string, afterSeq int64, limit int) ([]*agentbridge.CodingTaskEvent, error) {
	if err := s.waitForRecovery(ctx); err != nil {
		return nil, err
	}
	if s.events == nil {
		return []*agentbridge.CodingTaskEvent{}, nil
	}
	events, err := s.events.List(ctx, taskID, afterSeq, limit)
	if err != nil {
		return nil, err
	}
	return redactCodingTaskEvents(events), nil
}

// ReviewTask 03 P0：验收三动作（approve/reject/archive），落库后向发起会话
// 发 WS 通知（看板/会话即时刷新）。
func (s *AgentBridgeService) ReviewTask(ctx context.Context, id, action, comment string) (*agentbridge.CodingTask, error) {
	return s.ReviewTaskWithEvidence(ctx, id, action, comment, "")
}

func (s *AgentBridgeService) ReviewTaskWithEvidence(ctx context.Context, id, action, comment, evidence string) (*agentbridge.CodingTask, error) {
	if err := s.waitForRecovery(ctx); err != nil {
		return nil, err
	}
	ctx = withAgentBridgeWorkspace(ctx)
	uc, err := s.usecase()
	if err != nil {
		return nil, err
	}
	action = strings.TrimSpace(action)
	unlock := s.reviewLocks.Lock(id)
	defer unlock()
	var reviewed *agentbridge.CodingTask
	apply := func(verified string) error {
		var reviewErr error
		reviewed, reviewErr = uc.ReviewTaskWithEvidence(ctx, id, action, comment, verified)
		return reviewErr
	}
	if fl := fleetBridge.Load(); fl != nil && action == "approve" {
		task, err := uc.GetTask(ctx, id)
		if err != nil {
			return nil, err
		}
		w, err := fl.CodingWorkspace(ctx, task.ID, task.ProjectID)
		if err != nil {
			return nil, err
		}
		if w.ID != "" {
			if task.Status != agentbridge.StatusDone || evidence == "" {
				return nil, apierror.FailedPrecondition(apierror.DomainAgentBridge, "open the finished coding task and inspect its checkout evidence before approval")
			}
			if err := fl.WithCodingApproval(ctx, task.ID, task.ProjectID, evidence, apply); err != nil {
				return nil, err
			}
		}
	}
	if reviewed == nil {
		if err = apply(""); err != nil {
			return nil, err
		}
	}
	task := reviewed
	agentKey, projectName := s.resolveNames(task.Workspace, task.AgentID, task.ProjectID)
	s.publish(biz.NewSystemNoticeEvent(task.SessionID, noticeCodingTaskReviewed, comment, map[string]any{
		"task_id":       task.ID,
		"agent_key":     agentKey,
		"project_name":  projectName,
		"session_id":    task.SessionID,
		"review_status": task.ReviewStatus,
		"evidence_id":   task.ReviewedEvidenceID,
	}))
	s.emitter(ctx, task.SessionID).LogDone("agentbridge.task.review", "编程任务验收",
		event.P("task_id", task.ID), event.P("review_status", task.ReviewStatus))
	s.recordReviewedCodingMemory(ctx, task, action, comment, projectName)
	return redactCodingTask(task), nil
}

// CancelTask 取消任务（running/awaiting_approval → cancelling → cancelled）。
// S5（M4 P0-3）：取消落地后解除挂起审批（拒成语义），OnPermission 不再僵等到超时。
func (s *AgentBridgeService) CancelTask(ctx context.Context, id string) error {
	if err := s.waitForRecovery(ctx); err != nil {
		return err
	}
	ctx = withAgentBridgeWorkspace(ctx)
	uc, err := s.usecase()
	if err != nil {
		return err
	}
	if err := uc.Cancel(ctx, id); err != nil {
		return err
	}
	s.rejectPending(id, apierror.Unavailable(apierror.DomainAgentBridge, "task cancelled"))
	s.rejectPendingLiveness(id, apierror.Unavailable(apierror.DomainAgentBridge, "task cancelled"))
	return nil
}

// OnTaskTerminal 实现 agentbridge.TaskListener：终态事件 + 流程日志。
// 在状态机推进路径上同步调用，必须快速返回（仅内存解析 + 异步总线发布）。
func (s *AgentBridgeService) OnTaskTerminal(t *agentbridge.CodingTask) {
	if t == nil {
		return
	}
	t = redactCodingTask(t)
	s.always.Delete(t.ID)
	agentKey, projectName := s.resolveNames(t.Workspace, t.AgentID, t.ProjectID)
	meta := map[string]any{
		"task_id":      t.ID,
		"agent_key":    agentKey,
		"project_name": projectName,
		"session_id":   t.SessionID,
		"status":       string(t.Status),
	}
	ctx := taskTraceCtx(context.Background(), t.ID)
	switch t.Status {
	case agentbridge.StatusDone:
		meta["summary"] = t.Summary
		s.publish(biz.NewSystemNoticeEvent(t.SessionID, noticeCodingTaskCompleted, t.Summary, meta))
		s.emitter(ctx, t.SessionID).LogDone("agentbridge.task.done", "编程任务完成",
			event.P("task_id", t.ID), event.P("agent_key", agentKey))
		s.emitter(ctx, t.SessionID).LogDone("agentbridge.process.exit", "编程 Agent 进程已退出",
			event.P("task_id", t.ID), event.P("agent_key", agentKey))
		s.recordTerminalCodingMemory(ctx, t, projectName)
	case agentbridge.StatusFailed:
		meta["error"] = t.Error
		s.publish(biz.NewSystemNoticeEvent(t.SessionID, noticeCodingTaskFailed, t.Error, meta))
		s.emitter(ctx, t.SessionID).LogError("agentbridge.task.failed", "编程任务失败",
			event.P("task_id", t.ID), event.P("agent_key", agentKey), event.P("error", t.Error))
		// 仅明确 spawn 失败且从未拿到进程 PID 时不发 process.exit。
		if t.ChildPID > 0 || t.ACPSessionID != "" || !strings.HasPrefix(t.Error, "spawn failed:") {
			s.emitter(ctx, t.SessionID).LogError("agentbridge.process.exit", "编程 Agent 进程异常退出",
				event.P("task_id", t.ID), event.P("agent_key", agentKey), event.P("error", t.Error))
		}
		s.recordTerminalCodingMemory(ctx, t, projectName)
	case agentbridge.StatusCancelled:
		s.publish(biz.NewSystemNoticeEvent(t.SessionID, noticeCodingTaskCancelled, "编程任务已取消", meta))
		s.emitter(ctx, t.SessionID).LogDone("agentbridge.task.cancelled", "编程任务取消",
			event.P("task_id", t.ID), event.P("agent_key", agentKey))
		s.emitter(ctx, t.SessionID).LogDone("agentbridge.process.exit", "编程 Agent 进程已退出",
			event.P("task_id", t.ID), event.P("agent_key", agentKey))
	}
	// S5：任务抵终态时解除可能残存的挂起审批（如审批中直接判失败/外部取消）。
	if t.Status == agentbridge.StatusFailed || t.Status == agentbridge.StatusCancelled {
		s.rejectPending(t.ID, apierror.Unavailable(apierror.DomainAgentBridge,
			"task reached %s", t.Status))
		s.rejectPendingLiveness(t.ID, apierror.Unavailable(apierror.DomainAgentBridge,
			"task reached %s", t.Status))
	}
}

// ProbeAgent 分级探测工具可用性（M4 P4-2，设计 §G：L1 未安装 / L2 启动失败 /
// L3 握手失败 / L4 版本不兼容 / L5 预热中——分级逻辑在 acp.Probe）。
// 级别与中文引导经 last_probe_error 以 "<level>: <引导语>" 扩枚举形态落库；
// 探测失败是业务结果而非系统错误，返回 nil（设计 §10）。
func (s *AgentBridgeService) ProbeAgent(ctx context.Context, workspace, agentKey string) error {
	agent, err := s.agents.GetByKey(ctx, workspace, agentKey)
	if err != nil {
		return err
	}
	if fleet.IsBridgeCommand(agent.Command) { // 运行台终端：不走 ACP 握手，查命令是否装好
		p, ok := fleet.FindPreset(strings.TrimPrefix(strings.TrimSpace(agent.Command), fleet.BridgeCommandPrefix))
		if !ok || !p.Available {
			return s.agents.UpdateProbe(ctx, agent.ID, false, "not_installed: 运行台「CLI 工具」里还没装这个命令行")
		}
		return s.agents.UpdateProbe(ctx, agent.ID, true, "")
	}
	level, detail := acp.Probe(ctx, acp.SpawnOptions{
		Command: resolveLaunchCommand(agent.Command),
		Args:    agent.Args,
		Env:     agent.Env, // shim 启动即读 API key（缺则退出进程）——探针必须注入
	}, acp.DefaultProbeWarmTimeout)
	if level.OKish() {
		errMsg := ""
		if level == acp.ProbeWarming {
			errMsg = string(level) + ": " + detail // 预热提示入档，派发不阻断
		}
		return s.agents.UpdateProbe(ctx, agent.ID, true, errMsg)
	}
	msg := preview.RedactAndTruncate(string(level)+": "+detail, acpSummaryLimit)
	if uerr := s.agents.UpdateProbe(ctx, agent.ID, false, msg); uerr != nil {
		return uerr
	}
	s.lg.Warn("agentbridge probe degraded",
		loggateway.Str("agent_key", agentKey), loggateway.Str("command", agent.Command),
		loggateway.Str("probe_level", string(level)))
	s.emitter(ctx, "").LogWarn("agentbridge.probe.degraded", "", msg,
		event.P("agent_key", agentKey), event.P("command", agent.Command),
		event.P("probe_level", string(level)))
	return nil
}

// RecoverActiveTasks expires or cancels durable approvals left by a restart,
// reconciles already-decided approvals with their confirm steps, then fails
// orphaned tasks. It never approves a permission or replays ACP.
func (s *AgentBridgeService) RecoverActiveTasks(ctx context.Context) (retErr error) {
	if err := s.startRecovery(); err != nil {
		return err
	}
	defer func() { s.finishRecovery(retErr) }()
	uc, err := s.usecase()
	if err != nil {
		return err
	}
	repo := s.approvalRepo()
	if repo == nil {
		return uc.RecoverActiveTasks(ctx)
	}
	var recoveryErr error
	for {
		now, err := repo.Now(ctx)
		if err != nil {
			recoveryErr = errors.Join(recoveryErr, err)
			break
		}
		expired, err := repo.ExpirePending(ctx, now, 1000)
		for _, approval := range expired {
			s.emitStoredApprovalDecision(ctx, approval)
			if stepErr := s.closeBridgeApprovalStep(ctx, approval); stepErr != nil {
				recoveryErr = errors.Join(recoveryErr, fmt.Errorf("close expired approval step %s: %w", approval.StepID, stepErr))
			}
		}
		if err != nil {
			recoveryErr = errors.Join(recoveryErr, err)
			break
		}
		if len(expired) < 1000 {
			break
		}
	}
	reconcilePending := func(awaitingLostOnly bool) {
		var after time.Time
		var afterID string
		for {
			pending, err := repo.ListAllPending(ctx, after, afterID, 1000)
			if err != nil {
				recoveryErr = errors.Join(recoveryErr, err)
				break
			}
			for _, approval := range pending {
				task, err := uc.GetTask(ctx, approval.TaskID)
				if err != nil {
					recoveryErr = errors.Join(recoveryErr, err)
					continue
				}
				reason := ""
				if awaitingLostOnly {
					if task.Status == agentbridge.StatusAwaitingApproval && s.loadPending(approval.ID) == nil {
						reason = "acp_process_lost_after_restart"
					}
				} else {
					switch {
					case task.Status.IsTerminal():
						reason = "task_terminated_after_restart"
					case task.Status == agentbridge.StatusAwaitingApproval && s.loadPending(approval.ID) == nil:
						reason = "acp_process_lost_after_restart"
					}
				}
				if reason == "" {
					continue
				}
				now, err := repo.Now(ctx)
				if err != nil {
					recoveryErr = errors.Join(recoveryErr, err)
					continue
				}
				decided, changed, err := repo.Decide(ctx, approval.ID, agentbridge.ApprovalDecision{
					Status:       agentbridge.ApprovalStatusCancelled,
					ActorKey:     "system",
					DecidedBy:    "system:service_restart",
					DecidedAt:    now,
					CancelReason: reason,
				})
				if err != nil {
					recoveryErr = errors.Join(recoveryErr, err)
					continue
				}
				if changed {
					s.emitStoredApprovalDecision(ctx, decided)
					if stepErr := s.closeBridgeApprovalStep(ctx, decided); stepErr != nil {
						recoveryErr = errors.Join(recoveryErr, fmt.Errorf("close recovered approval step %s: %w", decided.StepID, stepErr))
					}
				}
			}
			if len(pending) < 1000 {
				break
			}
			last := pending[len(pending)-1]
			after, afterID = last.RequestedAt, last.ID
		}
	}
	reconcilePending(true)
	if err := uc.RecoverActiveTasks(ctx); err != nil {
		recoveryErr = errors.Join(recoveryErr, err)
	}
	reconcilePending(false)

reconcileTerminal:
	for {
		terminal, err := repo.ListTerminalWithBlockedSteps(ctx, 1000)
		if err != nil {
			recoveryErr = errors.Join(recoveryErr, err)
			break
		}
		for _, approval := range terminal {
			var stepErr error
			switch approval.Status {
			case agentbridge.ApprovalStatusApproved, agentbridge.ApprovalStatusDenied:
				stepErr = s.completeBridgeApprovalStep(ctx, approval, approval.Status)
			default:
				stepErr = s.closeBridgeApprovalStep(ctx, approval)
			}
			if stepErr != nil {
				recoveryErr = errors.Join(recoveryErr,
					fmt.Errorf("reconcile decided approval step %s: %w", approval.StepID, stepErr))
				break reconcileTerminal
			}
		}
		if len(terminal) < 1000 {
			break
		}
	}
	return recoveryErr
}

// --- 管理 API 支撑（agentbridge_api.go 的 proto 处理器调用） ---

// UpsertAgent 注册/更新编程工具（删除经 enabled=false，M1 不提供物理删除）。
func (s *AgentBridgeService) UpsertAgent(ctx context.Context, agent *agentbridge.CodingAgent) error {
	return s.agents.Upsert(ctx, agent)
}

// ListAgents 列出工作区编程工具。
func (s *AgentBridgeService) ListAgents(ctx context.Context, workspace string) ([]*agentbridge.CodingAgent, error) {
	return s.agents.List(ctx, workspace)
}

// UpsertProject 注册/更新项目目录（cwd 白名单）。
func (s *AgentBridgeService) UpsertProject(ctx context.Context, p *agentbridge.CodingProject) error {
	return s.projects.Upsert(ctx, p)
}

// ListProjects 列出工作区项目目录。
func (s *AgentBridgeService) ListProjects(ctx context.Context, workspace string) ([]*agentbridge.CodingProject, error) {
	return s.projects.List(ctx, workspace)
}

// DeleteProject 删除项目目录。
func (s *AgentBridgeService) DeleteProject(ctx context.Context, id string) error {
	return s.projects.Delete(ctx, id)
}

// resolveNames 由任务外键解析展示用 agent_key / project_name（best-effort，
// 解析失败留空串，不阻断事件发射）。
func (s *AgentBridgeService) resolveNames(workspace, agentID, projectID string) (agentKey, projectName string) {
	if agents, err := s.agents.List(context.Background(), workspace); err == nil {
		for _, a := range agents {
			if a.ID == agentID {
				agentKey = a.AgentKey
				break
			}
		}
	}
	if projects, err := s.projects.List(context.Background(), workspace); err == nil {
		for _, p := range projects {
			if p.ID == projectID {
				projectName = p.Name
				break
			}
		}
	}
	return agentKey, projectName
}

func (s *AgentBridgeService) publish(e biz.Event) {
	if s.bus == nil {
		return
	}
	s.bus.Publish(context.Background(), e)
}

// taskTraceCtx 让同一个编程任务的流程日志（派发、进程、完成 / 失败 / 取消）落在同一条追踪上（验收是事后的人工动作，单独一条）：
// 追踪 ID 取任务 ID 去掉连字符（正好是 32 位十六进制）。否则每条日志各起一条追踪，
// 「运行追踪」里一个任务会变成好几条只有一步的「运行」。
func taskTraceCtx(ctx context.Context, taskID string) context.Context {
	if taskID == "" {
		return ctx
	}
	return event.ContextWithTraceID(ctx, strings.ReplaceAll(taskID, "-", ""))
}

func (s *AgentBridgeService) emitter(ctx context.Context, sessionID string) *event.TraceEmitter {
	return event.NewTraceEmitterForRun(event.TraceEmitterOpts{
		Ctx:       ctx,
		SessionID: sessionID,
		Domain:    event.TraceDomainAgentBridge,
		LG:        s.lg,
		Infra:     s.infra,
	})
}

// bridgeProgressHandler 是单任务的进度回调：OnUpdate 限流（5s 窗口
// leading-edge）后经 EventBus 发射 coding_task_progress。
// 03 P0 ④：同时把步骤事件持久化到 coding_task_events（seq 任务内单调，
// 回放/刷新后回看）。agent_message_chunk 节流落库（全文摘要在 task.summary，
// 避免 token 流打爆事件表）；`_aranea/heartbeat` 心跳不落库（仅活跃性证据）。
// taskID 等元数据在 Dispatch 返回后由 bind 填充（任务 ID 由 data 层分配），
// OnUpdate 在 bind 前阻塞等待，保证事件必带 task_id。
type bridgeProgressHandler struct {
	svc       *AgentBridgeService
	sessionID string

	ready    chan struct{}
	bindOnce sync.Once
	taskID   string
	agentKey string
	project  string
	mu       sync.Mutex
	lastEmit time.Time
	// 03 P0 ④：事件 seq 计数与 chunk 节流游标（OnUpdate 仅在 conn 读循环调用）。
	seq              int64
	lastChunkPersist time.Time
}

// chunkPersistWindow 03 P0：agent_message_chunk 落库节流窗口（其余 kind 全量落库）。
const chunkPersistWindow = 1500 * time.Millisecond

// acpHeartbeatKind 与 biz liveness.go heartbeatKind 同值（避免跨包导出常量）。
const acpHeartbeatKind = "_aranea/heartbeat"

// screenKind 运行台终端的画面快照（fleet bridge 发出）：刷新任务的「最近一句」，不落成事件。
const screenKind = "_aranea/screen"

func newBridgeProgressHandler(svc *AgentBridgeService, sessionID string) *bridgeProgressHandler {
	return &bridgeProgressHandler{svc: svc, sessionID: sessionID, ready: make(chan struct{})}
}

func (h *bridgeProgressHandler) bind(taskID, agentKey, projectName string) {
	h.bindWithNotes(taskID, agentKey, projectName, nil)
}

// bindWithNotes 绑定任务，并在放行进度事件之前先落平台说明（它们因此排在过程最前面）。
func (h *bridgeProgressHandler) bindWithNotes(taskID, agentKey, projectName string, notes []string) {
	h.bindOnce.Do(func() {
		h.taskID = taskID
		h.agentKey = agentKey
		h.project = projectName
		if taskID != "" {
			for _, n := range notes {
				if n = strings.TrimSpace(n); n != "" {
					h.persistEvent(araneaNoteKind, preview.RedactAndTruncate(n, acpSummaryLimit))
				}
			}
		}
		close(h.ready)
	})
}

// araneaNoteKind 是平台自己的说明（会话中心按「说明」显示，不算 agent 的进展）。
const araneaNoteKind = "_aranea/note"

// OnUpdate 实现 agentbridge.EventHandler（在 run goroutine 上调用）。
func (h *bridgeProgressHandler) OnUpdate(kind, text string) {
	<-h.ready
	if h.taskID == "" {
		return
	}
	text = preview.RedactAndTruncate(text, acpSummaryLimit)
	h.persistEvent(kind, text)
	h.mu.Lock()
	now := h.svc.clock()
	if now.Sub(h.lastEmit) < bridgeProgressWindow {
		h.mu.Unlock()
		return
	}
	h.lastEmit = now
	h.mu.Unlock()
	h.svc.publish(biz.NewSystemNoticeEvent(h.sessionID, noticeCodingTaskProgress, text, map[string]any{
		"task_id":      h.taskID,
		"agent_key":    h.agentKey,
		"project_name": h.project,
		"session_id":   h.sessionID,
		"update_kind":  kind,
	}))
}

// persistEvent 03 P0 ④：步骤事件落库（best-effort，失败仅告警不阻断任务）。
func (h *bridgeProgressHandler) persistEvent(kind, text string) {
	events := h.svc.events
	if events == nil || kind == acpHeartbeatKind || kind == screenKind {
		return
	}
	h.mu.Lock()
	now := h.svc.clock()
	if kind == "agent_message_chunk" {
		if now.Sub(h.lastChunkPersist) < chunkPersistWindow {
			h.mu.Unlock()
			return
		}
		h.lastChunkPersist = now
	}
	h.seq++
	seq := h.seq
	h.mu.Unlock()
	// tool_call 的 text 由采集器合成（首行=工具标题，余下=详情），拆回 title/text。
	title, body := "", text
	if kind == "tool_call" {
		title, body = splitFirstLine(text)
	}
	if err := events.Append(context.Background(), &agentbridge.CodingTaskEvent{
		TaskID:    h.taskID,
		Seq:       seq,
		Kind:      kind,
		Title:     title,
		Text:      body,
		CreatedAt: now.UTC().Format(time.RFC3339),
	}); err != nil {
		h.svc.lg.Warn("agentbridge task event persist failed",
			loggateway.Str("task_id", h.taskID), loggateway.Err(err))
	}
}

// splitFirstLine 拆分首行与其余内容（无换行时 body 为空）。
func splitFirstLine(s string) (first, rest string) {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i], s[i+1:]
	}
	return s, ""
}

// OnPermission 实现见 agentbridge_approval.go（M2 审批中继）。

// --- interface guards ---

var _ agentbridge.TaskListener = (*AgentBridgeService)(nil)
