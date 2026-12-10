package agentbridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"
)

// MaxConcurrentPerAgent 同 agent_key 活跃任务上限（设计 §10：M1 超限直接拒绝）。
const MaxConcurrentPerAgent = 2

// SessionFactory 按 agent 注册信息 spawn ACP 会话（service 层实现注入）。
// Stability:internal
type SessionFactory interface {
	Spawn(ctx context.Context, agent *CodingAgent) (ACPSession, error)
}

// CheckoutRuntime is the optional host-side isolated checkout capability.
type CheckoutRuntime interface {
	PrepareCheckout(context.Context, *CodingTask, *CodingProject) (string, error)
	ResumeCheckout(context.Context, *CodingTask, *CodingProject) (string, error)
	FinishCheckout(context.Context, string) error
}

// 接着做的三种方式（新任务从另一任务的某个快照起步，原任务与它的工作树都不动）。
const (
	ContinueFollowUp = "follow_up" // 同一个工具在当前进度上接着做
	ContinueHandoff  = "handoff"   // 换一个工具在当前进度上接着做
	ContinueRedo     = "redo"      // 回到某个检查点重新做
	ContinueDelegate = "delegate"  // 运行中的任务把一块活转派给另一个工具（在它当前进度的副本上做）
)

// CheckoutStart 让新任务的隔离工作树从另一任务的快照提交起步。
type CheckoutStart struct {
	FromTaskID string
	CommitSHA  string
	Kind       string
	Checkpoint string // 起点检查点引用（redo）；空 = 来源任务的当前进度
}

// CheckoutFromRuntime is optional: prepares a task checkout that starts at
// another task's snapshot commit instead of the project's default branch.
type CheckoutFromRuntime interface {
	PrepareCheckoutFrom(context.Context, *CodingTask, *CodingProject, CheckoutStart) (string, error)
}

// 派单的工作位置与权限档位（用户在确认卡上明确选的）。
const (
	WorkspaceIsolated   = "isolated_worktree"
	WorkspaceProjectDir = "project_dir"
	PermissionManual    = "manual"
	PermissionAutoEdit  = "auto_edit"
	PermissionFull      = "full"
)

// 检查点种类：每次运行前后各记一个工作树快照。
const (
	CheckpointRunStart = "run_start"
	CheckpointRunEnd   = "run_end"
)

// CheckpointRuntime is optional: snapshots a task's isolated checkout around
// each run so the user can later restart from any of those points.
type CheckpointRuntime interface {
	CheckpointTask(ctx context.Context, taskID, kind, label string) error
}

// UsecaseDeps 是 AgentBridgeUsecase 的构造依赖。
type UsecaseDeps struct {
	Agents   AgentRepo
	Projects ProjectRepo
	Tasks    TaskRepo
	Sessions SessionFactory
	Listener TaskListener      // 可选：终态通知（事件发射/播报）
	Logger   loggateway.Logger // 可选，nil 时 Noop
	// Reaper 可选（M4 P0-4）：按 child_pid（进程组根）收割孤儿子进程树，
	// 服务重启恢复用；nil 时退化为仅标记 failed（旧行为）。
	// 生产装配 = acp.ReapOrphanPID（Windows taskkill /T /F）。
	Reaper func(pid int) error
	// Liveness M4 P3（活跃性监管，设计 §E）：全局阈值默认；零字段回落 §E 默认。
	// 按 key 覆盖经 coding_agents.liveness_override 在派发时解析（ResolveLivenessConfig）。
	Liveness LivenessConfig
	// Decider 可选（M4 P3）：G3 失联确认卡（service 实现，复用审批卡通道）；
	// nil 时失联停留 G3 观望（活动信号可救回，不自动杀）。
	Decider LivenessDecider
	// Hints 可选（M4 P3）：阶梯迁移/用户提示出口（service 流程日志 + 进度面板）。
	Hints LivenessListener
}

// AgentBridgeUsecase 编排外部编程任务的生命周期：派发/取消/消歧/恢复。
type AgentBridgeUsecase struct {
	agents      AgentRepo
	projects    ProjectRepo
	tasks       TaskRepo
	sessions    SessionFactory
	listener    TaskListener
	reaper      func(pid int) error
	livenessCfg LivenessConfig
	decider     LivenessDecider
	hints       LivenessListener
	lg          loggateway.Logger

	mu       sync.Mutex
	running  map[string]ACPSession          // taskID → 活跃会话（取消用）
	resuming map[string]bool                // taskID → 显式 resume 正在进行
	sups     map[string]*livenessSupervisor // taskID → 活跃性监管器（M4）
}

// NewAgentBridgeUsecase 构造用例。
func NewAgentBridgeUsecase(deps UsecaseDeps) *AgentBridgeUsecase {
	lg := deps.Logger
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &AgentBridgeUsecase{
		agents:      deps.Agents,
		projects:    deps.Projects,
		tasks:       deps.Tasks,
		sessions:    deps.Sessions,
		listener:    deps.Listener,
		reaper:      deps.Reaper,
		livenessCfg: deps.Liveness.withDefaults(),
		decider:     deps.Decider,
		hints:       deps.Hints,
		lg:          lg.With(loggateway.Domain("agentbridge")),
		running:     map[string]ACPSession{},
		resuming:    map[string]bool{},
		sups:        map[string]*livenessSupervisor{},
	}
}

// DispatchInput 是派发入参。
type DispatchInput struct {
	SessionID string // 精灵会话 ID（审批卡片路由目标）
	Workspace string // 缺省 default
	AgentKey  string
	// AutoRouteAgent 在 AgentKey 为空时挑工具并给出理由（service 注入；nil = 必须指定工具）。
	AutoRouteAgent func(context.Context, string) (RouteDecision, error)
	ProjectQuery   string // 项目名（语音解析键）
	Prompt         string
	RequestID      string
	RequestActor   string
	RawPrompt      string
	OfficeTaskID   string
	// Origin 03 P0：发起来源（chat=会话内 LLM 派发 / workbench=看板表单直发）；空=chat。
	Origin  string
	Handler EventHandler // 进度/审批回调（service 注入）；nil 时丢弃
	// ContinueFrom 非空 = 新任务的工作树从另一任务的快照起步（接着做 / 换工具 / 从这里重来）。
	ContinueFrom *CheckoutStart
	// CheckpointLabel 是这次运行的检查点说明（给人看的那句要求）；空 = RawPrompt，再空 = Prompt。
	// Prompt 可能已补了编码记忆或是一整份交接说明，不适合拿来当「从这里重来」的预填。
	CheckpointLabel string
	// TaskChoice 是用户给这一个任务选的在哪做 / 权限 / 模型（确认卡、输入框或表单），模型给的参数不进这里。
	TaskChoice
}

// TaskChoice 是只对这一个任务生效的用户选择；空 = 工具默认。
type TaskChoice struct {
	// WorkspaceMode：空 / isolated_worktree = Git 项目建隔离工作树（默认）；project_dir = 直接在项目目录里改。
	WorkspaceMode string
	// Permission：manual / auto_edit / full。
	Permission string
	// Model / Effort：这次用的模型与思考强度（运行台终端按启动参数，ACP 按会话配置项）。
	Model  string
	Effort string
}

// DispatchResult 是派发出参。Candidates 非空表示项目名歧义（未落任务）。
type DispatchResult struct {
	Task       *CodingTask
	Candidates []ProjectCandidate
	Replayed   bool
	// RouteReason 是自动选工具时的理由（指定了工具时为空）。
	RouteReason string
}

// DispatchTaskID 是带请求号的派单落库时用的任务 ID（同一工作区、同一发起人、同一请求号恒定）。
func DispatchTaskID(workspaceID, actor, requestID string) string {
	key := sha256.Sum256([]byte(workspaceID + "\x00" + actor + "\x00" + requestID))
	return fmt.Sprintf("codingtask_%x", key[:16])
}

// LookupDispatch 查同一请求号是否已经派过（不比对入参指纹）：调用方据此决定要不要先建关联对象。
func (u *AgentBridgeUsecase) LookupDispatch(ctx context.Context, workspaceID, actor, requestID string) (*CodingTask, error) {
	if workspaceID == "" {
		workspaceID = "default"
	}
	if strings.TrimSpace(actor) == "" || strings.TrimSpace(requestID) == "" {
		return nil, nil
	}
	task, err := u.tasks.Get(ctx, DispatchTaskID(workspaceID, actor, requestID))
	if err != nil {
		if apierror.IsCode(err, apierror.CodeNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return task, nil
}

// Dispatch 解析项目 → 校验并发 → 落任务 → spawn ACP 会话 → 异步执行 Prompt。
// 返回时任务已处于 running（spawn 失败则落 failed 并返回错误）。
func (u *AgentBridgeUsecase) Dispatch(ctx context.Context, in DispatchInput) (*DispatchResult, error) {
	if in.Workspace == "" {
		in.Workspace = "default"
	}
	if in.Handler == nil {
		in.Handler = discardEvents{}
	}
	if in.Origin == "" {
		in.Origin = "chat"
	}
	var request DispatchIdentity
	var taskID string
	if in.RequestID != "" {
		if in.RequestActor == "" || len(in.RequestID) > 128 {
			return nil, apierror.BadRequest(apierror.DomainAgentBridge, "invalid coding request identity")
		}
		taskID = DispatchTaskID(in.Workspace, in.RequestActor, in.RequestID)
		raw := in.RawPrompt
		if raw == "" {
			raw = in.Prompt
		}
		fields := []string{in.SessionID, in.ProjectQuery, in.AgentKey, raw, in.Origin, in.OfficeTaskID}
		// 老请求不带这几项，指纹保持原样。快照提交不进指纹：同一次「接着做」重试时会重新存快照，
		// 提交号每次都不同，但仍是同一个请求。
		if c := in.ContinueFrom; c != nil {
			fields = append(fields, c.FromTaskID, c.Kind, c.Checkpoint)
		}
		if in.WorkspaceMode != "" || in.Permission != "" {
			fields = append(fields, "ws="+in.WorkspaceMode, "perm="+in.Permission)
		}
		if in.Model != "" || in.Effort != "" {
			fields = append(fields, "model="+in.Model, "effort="+in.Effort)
		}
		payload, _ := json.Marshal(fields)
		request = DispatchIdentity{Fingerprint: fmt.Sprintf("%x", sha256.Sum256(payload)), Actor: in.RequestActor, OfficeTaskID: in.OfficeTaskID}
	}
	switch in.WorkspaceMode {
	case "", WorkspaceIsolated:
	case WorkspaceProjectDir:
		if in.ContinueFrom != nil {
			return nil, apierror.BadRequest(apierror.DomainAgentBridge, "接着做只能在隔离工作树里进行")
		}
	default:
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "unknown workspace mode: %s", in.WorkspaceMode)
	}
	switch in.Permission {
	case "", PermissionManual, PermissionAutoEdit, PermissionFull:
	default:
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "unknown permission: %s", in.Permission)
	}
	if (in.Model != "" && !modelNameRe.MatchString(in.Model)) || (in.Effort != "" && !effortNameRe.MatchString(in.Effort)) {
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "模型名或思考强度不对")
	}
	var repository DispatchRepo
	if request.Fingerprint != "" {
		var ok bool
		repository, ok = u.tasks.(DispatchRepo)
		if !ok {
			return nil, apierror.Internal(apierror.DomainAgentBridge, "coding dispatch repository unavailable")
		}
		prior, err := repository.FindDispatch(ctx, taskID, request.Fingerprint)
		if err != nil || prior != nil {
			if err != nil {
				return nil, err
			}
			return &DispatchResult{Task: prior, Replayed: true}, nil
		}
	}
	routeReason := ""
	if in.AgentKey == "" && in.AutoRouteAgent != nil {
		decision, err := in.AutoRouteAgent(ctx, in.Workspace)
		if err != nil {
			return nil, err
		}
		in.AgentKey, routeReason = decision.AgentKey, decision.Reason
	}
	agent, project, candidates, err := u.resolveTarget(ctx, in)
	if err != nil || candidates != nil {
		return &DispatchResult{Candidates: candidates}, err
	}
	if in.ContinueFrom != nil {
		if _, ok := u.sessions.(CheckoutFromRuntime); !ok {
			return nil, apierror.FailedPrecondition(apierror.DomainAgentBridge, "接着做需要运行台的工作树服务")
		}
	}
	// 落库保存用户实际输入的干净提示词（CheckpointLabel / RawPrompt），不在 UI 和后续接力里暴露内部注入的 <coding_memory> 或长交接模板；
	// 真正发给编码工具进程的完整提示词仍使用下方 u.run(..., in.Prompt, ...)。
	displayPrompt := strings.TrimSpace(in.CheckpointLabel)
	if displayPrompt == "" {
		displayPrompt = strings.TrimSpace(in.RawPrompt)
	}
	if displayPrompt == "" {
		displayPrompt = in.Prompt
	}
	task := &CodingTask{
		Workspace: in.Workspace,
		SessionID: in.SessionID,
		AgentID:   agent.ID,
		ProjectID: project.ID,
		Prompt:    displayPrompt,
		Status:    StatusDispatched,
		Origin:    in.Origin,
	}
	task.ID = taskID
	var replay bool
	if repository != nil {
		if err := u.checkConcurrency(ctx, agent.ID); err != nil {
			if prior, lookupErr := repository.FindDispatch(ctx, task.ID, request.Fingerprint); lookupErr != nil {
				return nil, lookupErr
			} else if prior != nil {
				return &DispatchResult{Task: prior, Replayed: true}, nil
			}
			return nil, err
		}
		replay, err = repository.CreateDispatch(ctx, task, request)
		if err != nil {
			return nil, err
		}
	} else {
		if err := u.checkConcurrency(ctx, agent.ID); err != nil {
			return nil, err
		}
		if err := u.tasks.Create(ctx, task); err != nil {
			return nil, err
		}
	}
	if replay {
		return &DispatchResult{Task: task, Replayed: true}, nil
	}
	cwd := project.Path
	prepareCtx, cancelPrepare := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancelPrepare()
	if in.WorkspaceMode == WorkspaceProjectDir {
		// 用户明确选了直接在项目目录里改：不建隔离工作树
	} else if from, ok := u.sessions.(CheckoutFromRuntime); ok && in.ContinueFrom != nil {
		cwd, err = from.PrepareCheckoutFrom(prepareCtx, task, project, *in.ContinueFrom)
		if err != nil {
			u.failTaskFrom(StatusDispatched, task.ID, fmt.Sprintf("workspace preparation failed: %v", err))
			u.finishCheckout(task.ID)
			u.notifyTerminal(task.ID)
			return u.dispatchFailure(prepareCtx, task.ID, err, repository != nil)
		}
	} else if checkout, ok := u.sessions.(CheckoutRuntime); ok {
		cwd, err = checkout.PrepareCheckout(prepareCtx, task, project)
		if err != nil {
			u.failTaskFrom(StatusDispatched, task.ID, fmt.Sprintf("workspace preparation failed: %v", err))
			u.finishCheckout(task.ID)
			u.notifyTerminal(task.ID)
			return u.dispatchFailure(prepareCtx, task.ID, err, repository != nil)
		}
	}

	current, getErr := u.tasks.Get(prepareCtx, task.ID)
	if getErr != nil {
		u.failTaskFrom(StatusDispatched, task.ID, "unable to verify coding task state before launch")
		u.finishCheckout(task.ID)
		u.notifyTerminal(task.ID)
		return nil, getErr
	}
	if current.Status != StatusDispatched {
		u.finishCheckout(task.ID)
		return &DispatchResult{Task: current, Replayed: true}, nil
	}

	// 子进程活到任务结束（Close / Kill 收尾），不能挂在调用方 ctx 上：ACP 会话用 exec.CommandContext 起进程，
	// 派发请求一返回 ctx 就取消，适配器随即被杀，session/new 读到「管道已关闭」（2026-11-20 实测 claude-agent-acp）。
	spawnCtx := WithTaskModel(WithTaskID(context.WithoutCancel(ctx), task.ID), in.Model, in.Effort)
	sess, err := u.sessions.Spawn(spawnCtx, agentWithPermission(agent, in.Permission))
	if err != nil {
		u.failTaskFrom(StatusDispatched, task.ID, fmt.Sprintf("spawn failed: %v", err))
		u.finishCheckout(task.ID)
		u.notifyTerminal(task.ID)
		return u.dispatchFailure(prepareCtx, task.ID, apierror.BadRequest(apierror.DomainAgentBridge,
			"start agent %s failed: %v（可在编程工具设置页对该工具执行「探测」获取分级诊断）", agent.AgentKey, err), repository != nil)
	}
	// M4 P0-2b（S4）：任务行持久化子进程 PID（Windows 为进程组根），重启收割用。
	// 真实 ACP session ID 由 run 在 session/new 后、prompt 前通过同状态 CAS 持久化。
	pid := sess.ProcessPID()
	if err := u.transition(task.ID, StatusDispatched, StatusRunning, TaskPatch{ChildPID: &pid}); err != nil {
		_ = sess.Close()
		u.finishCheckout(task.ID)
		return nil, err
	}
	task.Status = StatusRunning
	task.ChildPID = pid

	u.track(task.ID, sess)
	u.lg.Info("agentbridge process spawned",
		loggateway.Str("task_id", task.ID),
		loggateway.Str("agent_key", agent.AgentKey),
		loggateway.Int("child_pid", pid))
	// M4 P3（活跃性监管）：派发即开监管器（阈值按 agent.liveness_override 解析）。
	sup := u.trackSuper(newLivenessSupervisor(u, task, sess,
		ResolveLivenessConfig(u.livenessCfg, agent.LivenessOverride)))
	safego.GoBackground("agentbridge.liveness.watch", sup.run)
	label := in.CheckpointLabel
	if label == "" {
		label = in.RawPrompt
	}
	if label == "" {
		label = in.Prompt
	}
	safego.GoBackground("agentbridge.task.run", func() { u.run(task, sess, sup, cwd, in.Prompt, label, in.Handler) })
	return &DispatchResult{Task: task, RouteReason: routeReason}, nil
}

// ActiveTaskCounts 返回每个工具（按 agent ID）手上没结束的任务数。
func (u *AgentBridgeUsecase) ActiveTaskCounts(ctx context.Context) (map[string]int, error) {
	active, err := u.tasks.ListActive(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, t := range active {
		out[t.AgentID]++
	}
	return out, nil
}

// OfficeTaskOfCodingTask 返回编码任务登记所在的工作台任务（没有 / 仓储不支持 = 空）。
func (u *AgentBridgeUsecase) OfficeTaskOfCodingTask(ctx context.Context, codingTaskID string) (string, error) {
	if link, ok := u.tasks.(OfficeLinkRepo); ok {
		return link.OfficeTaskOfCodingTask(ctx, codingTaskID)
	}
	return "", nil
}

// DispatchActorOf 返回任务派单回执里的发起人（没有 / 仓储不支持 = 空）。
func (u *AgentBridgeUsecase) DispatchActorOf(ctx context.Context, codingTaskID string) (string, error) {
	if link, ok := u.tasks.(OfficeLinkRepo); ok {
		return link.DispatchActorOf(ctx, codingTaskID)
	}
	return "", nil
}

// OfficeTaskOfSession 返回以这段会话为承载的交办登记（没有 / 仓储不支持 = 空）。
func (u *AgentBridgeUsecase) OfficeTaskOfSession(ctx context.Context, workspaceID, userID, sessionID string) (string, error) {
	if link, ok := u.tasks.(OfficeLinkRepo); ok {
		return link.OfficeTaskOfSession(ctx, workspaceID, userID, sessionID)
	}
	return "", nil
}

// checkpoint 记一个工作树快照（没有隔离工作树的任务由运行时自己跳过）。失败只记日志：
// 检查点是「能回到这里」的便利，不能因为它让任务失败。
func (u *AgentBridgeUsecase) checkpoint(taskID, kind, label string) {
	cp, ok := u.sessions.(CheckpointRuntime)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := cp.CheckpointTask(ctx, taskID, kind, label); err != nil {
		u.lg.Warn("agentbridge checkpoint failed", loggateway.Str("task_id", taskID),
			loggateway.Str("kind", kind), loggateway.Err(err))
	}
}

// agentWithPermission 把这次任务的权限档位写进启动用的工具登记副本（运行台终端按它选启动参数）；空 = 工具默认。
func agentWithPermission(agent *CodingAgent, permission string) *CodingAgent {
	if permission == "" || agent == nil {
		return agent
	}
	cp := *agent
	switch permission {
	case PermissionFull:
		cp.DefaultAutonomy = "full"
	case PermissionAutoEdit:
		cp.DefaultAutonomy = "workspace"
	case PermissionManual:
		cp.DefaultAutonomy = "manual"
	}
	return &cp
}

// A durable request can return its recorded failure. A caller can inspect it
// before using a new request ID for a deliberate retry.
func (u *AgentBridgeUsecase) dispatchFailure(ctx context.Context, id string, cause error, durable bool) (*DispatchResult, error) {
	if durable {
		if task, err := u.tasks.Get(ctx, id); err == nil && task.Status.IsTerminal() {
			return &DispatchResult{Task: task}, nil
		}
	}
	return nil, cause
}

// resolveTarget 解析 agent + 项目（消歧三分支）。
func (u *AgentBridgeUsecase) resolveTarget(ctx context.Context, in DispatchInput) (*CodingAgent, *CodingProject, []ProjectCandidate, error) {
	agent, err := u.agents.GetByKey(ctx, in.Workspace, in.AgentKey)
	if err != nil {
		return nil, nil, nil, err
	}
	if !agent.Enabled {
		return nil, nil, nil, apierror.BadRequest(apierror.DomainAgentBridge,
			"agent %s is disabled", in.AgentKey)
	}

	project, err := u.projects.GetByName(ctx, in.Workspace, in.ProjectQuery)
	if err == nil {
		return agent, project, nil, nil
	}
	if !apierror.IsCode(err, apierror.CodeNotFound) {
		return nil, nil, nil, err
	}
	matches, err := u.projects.Match(ctx, in.Workspace, in.ProjectQuery)
	if err != nil {
		return nil, nil, nil, err
	}
	switch len(matches) {
	case 0:
		return nil, nil, nil, apierror.NotFound(apierror.DomainAgentBridge,
			"no registered project matches %q", in.ProjectQuery)
	case 1:
		return agent, matches[0], nil, nil
	}
	candidates := make([]ProjectCandidate, 0, len(matches))
	for _, m := range matches {
		candidates = append(candidates, ProjectCandidate{
			ID: m.ID, Name: m.Name, Path: m.Path, Description: m.Description,
		})
	}
	return nil, nil, candidates, nil
}

// checkConcurrency 拒绝同 agent 活跃任务超上限的派发（M1：直接报错，不入队）。
func (u *AgentBridgeUsecase) checkConcurrency(ctx context.Context, agentID string) error {
	active, err := u.tasks.ListActive(ctx)
	if err != nil {
		return err
	}
	n := 0
	for _, t := range active {
		if t.AgentID == agentID {
			n++
		}
	}
	if n >= MaxConcurrentPerAgent {
		return apierror.Conflict(apierror.DomainAgentBridge,
			"agent already has %d active tasks (limit %d), retry later", n, MaxConcurrentPerAgent)
	}
	return nil
}

// run 在独立 ctx 中执行 Prompt 至结束，按结果推进终态。
// 调用方 ctx 随工具调用返回即取消，任务必须脱离之运行。M4 P3-6（ADR-88）：
// 单任务硬超时已废除——长任务合法性由活跃性阶梯保障（liveness.go，
// 静默→探测→失联处置），ctx 仅随 cancel/kill 经 ACP 会话作用于 Prompt。
func (u *AgentBridgeUsecase) run(task *CodingTask, sess ACPSession, sup *livenessSupervisor, cwd, prompt, label string, h EventHandler) {
	// 退出时先关闭会话并释放工作树，再发布终态通知。
	// recover 必须先于 notifyTerminal：panic 路径在此推进 failed，listener 才能收到终态。
	defer func() {
		u.lg.Info("agentbridge process exited", loggateway.Str("task_id", task.ID))
	}()
	defer u.untrackSuper(task.ID)
	defer sup.stop()
	defer u.untrack(task.ID)
	defer u.notifyTerminal(task.ID)
	defer u.finishCheckout(task.ID)
	defer sess.Close()
	defer func() {
		if r := recover(); r != nil {
			u.lg.Error("agentbridge run goroutine panic recovered",
				loggateway.Str("task_id", task.ID),
				loggateway.Err(fmt.Errorf("%v", r)))
			cur, getErr := u.tasks.Get(context.Background(), task.ID)
			if getErr == nil && !cur.Status.IsTerminal() {
				u.failTaskFrom(cur.Status, task.ID, fmt.Sprintf("internal panic: %v", r))
			}
		}
	}()

	ctx := workspace.WithContext(context.Background(), task.Workspace)
	if current, err := u.tasks.Get(ctx, task.ID); err == nil && current.Status == StatusCancelling {
		u.finishCancelledPreparation(task.ID, sess)
		return
	}

	counter := &countingHandler{inner: h, onActivity: sup.noteActivity}
	if !validACPSessionID(task.ID, task.ACPSessionID) {
		if preparer, ok := sess.(ACPSessionPreparer); ok {
			sessionID, err := preparer.Prepare(ctx, cwd, counter)
			if err != nil {
				if errors.Is(err, ErrProviderSessionUnsupported) {
					goto prompt
				}
				if current, getErr := u.tasks.Get(ctx, task.ID); getErr == nil && current.Status == StatusCancelling {
					u.finishCancelledPreparation(task.ID, sess)
				} else {
					u.failTaskFrom(StatusRunning, task.ID, fmt.Sprintf("acp session preparation failed: %v", err))
				}
				return
			}
			if !validACPSessionID(task.ID, sessionID) {
				u.failTaskFrom(StatusRunning, task.ID, "acp session preparation returned invalid session ID")
				return
			}
			if err := u.transition(task.ID, StatusRunning, StatusRunning, TaskPatch{ACPSessionID: &sessionID}); err != nil {
				u.lg.Warn("agentbridge persist acp session failed", loggateway.Str("task_id", task.ID), loggateway.Err(err))
				current, getErr := u.tasks.Get(context.Background(), task.ID)
				if getErr == nil && current.Status == StatusCancelling {
					u.finishCancelledPreparation(task.ID, sess)
					return
				}
				if getErr == nil && !current.Status.IsTerminal() {
					u.failTaskFrom(current.Status, task.ID, fmt.Sprintf("persist acp session failed: %v", err))
				}
				return
			}
		}
	}
prompt:
	u.checkpoint(task.ID, CheckpointRunStart, label)
	summary, err := sess.Prompt(ctx, cwd, prompt, counter)
	endLabel := summary
	if err != nil {
		endLabel = err.Error()
	}
	u.checkpoint(task.ID, CheckpointRunEnd, endLabel)
	now := nowRFC3339()
	progress := counter.count

	current, getErr := u.tasks.Get(context.Background(), task.ID)
	if getErr != nil {
		u.lg.Error("agentbridge task lost during run", loggateway.Str("task_id", task.ID), loggateway.Err(getErr))
		return
	}
	// 取消优先：Cancel() 已推进到 cancelling，这里收尾到 cancelled。
	if current.Status == StatusCancelling {
		if uerr := u.transition(task.ID, StatusCancelling, StatusCancelled, TaskPatch{
			CompletedAt: &now, ProgressCount: &progress,
		}); uerr != nil {
			u.lg.Warn("agentbridge cancel finalize failed", loggateway.Str("task_id", task.ID), loggateway.Err(uerr))
		}
		return
	}
	if err != nil {
		u.failTaskFrom(current.Status, task.ID, err.Error())
		return
	}
	if uerr := u.transition(task.ID, current.Status, StatusDone, TaskPatch{
		Summary: &summary, CompletedAt: &now, ProgressCount: &progress,
	}); uerr != nil {
		u.lg.Warn("agentbridge done transition failed", loggateway.Str("task_id", task.ID), loggateway.Err(uerr))
	}
}

func (u *AgentBridgeUsecase) finishCancelledPreparation(taskID string, sess ACPSession) {
	grace := u.cancelGraceOf(taskID)
	if grace > 0 {
		timer := time.NewTimer(grace)
		<-timer.C
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := sess.Kill(ctx); err != nil {
		u.lg.Warn("agentbridge cancel kill failed", loggateway.Str("task_id", taskID), loggateway.Err(err))
	}
	now := nowRFC3339()
	if err := u.transition(taskID, StatusCancelling, StatusCancelled, TaskPatch{CompletedAt: &now}); err != nil {
		u.lg.Warn("agentbridge cancel finalize failed", loggateway.Str("task_id", taskID), loggateway.Err(err))
	}
}

// countingHandler 统计进度事件数（终态落库 ProgressCount）。
// M4 §F：`_aranea/heartbeat` 心跳只算活跃性证据，不计入 progress_count。
type countingHandler struct {
	inner EventHandler
	count int
	// onActivity M4：活跃性信号上报（含心跳，由监管器消费）。
	onActivity func(kind, text string)
}

func (c *countingHandler) OnUpdate(kind, text string) {
	// _aranea/ 开头的是平台自己的信号（心跳、运行台画面快照、说明），不是 agent 的一轮进展
	if !strings.HasPrefix(kind, "_aranea/") {
		c.count++
	}
	if c.onActivity != nil {
		c.onActivity(kind, text)
	}
	c.inner.OnUpdate(kind, text)
}

func (c *countingHandler) OnPermission(ctx context.Context, title string, opts []PermissionOption) (string, error) {
	return c.inner.OnPermission(ctx, title, opts)
}

// notifyTerminal 任务到终态后通知 listener（best-effort，空 listener 跳过）。
func (u *AgentBridgeUsecase) notifyTerminal(taskID string) {
	if u.listener == nil {
		return
	}
	task, err := u.tasks.Get(context.Background(), taskID)
	if err != nil || !task.Status.IsTerminal() {
		return
	}
	u.listener.OnTaskTerminal(task)
}

// MarkAwaitingApproval 将 running 任务推进 awaiting_approval（审批中继开始）。
func (u *AgentBridgeUsecase) MarkAwaitingApproval(taskID string) error {
	if u == nil {
		return apierror.Internal(apierror.DomainAgentBridge, "usecase not bound")
	}
	task, err := u.tasks.Get(context.Background(), taskID)
	if err != nil {
		return err
	}
	if task.Status == StatusAwaitingApproval {
		return nil
	}
	return u.transition(taskID, StatusRunning, StatusAwaitingApproval, TaskPatch{})
}

// ResumeFromApproval 将 awaiting_approval 任务推回 running（用户已决议）。
func (u *AgentBridgeUsecase) ResumeFromApproval(taskID string) error {
	if u == nil {
		return apierror.Internal(apierror.DomainAgentBridge, "usecase not bound")
	}
	return u.transition(taskID, StatusAwaitingApproval, StatusRunning, TaskPatch{})
}

// CancelFromApprovalTimeout 审批超时：awaiting_approval → cancelled。
func (u *AgentBridgeUsecase) CancelFromApprovalTimeout(taskID string) error {
	return u.CancelFromApprovalFailure(taskID, "approval_timeout")
}

func (u *AgentBridgeUsecase) CancelFromApprovalFailure(taskID, reason string) error {
	if u == nil {
		return apierror.Internal(apierror.DomainAgentBridge, "usecase not bound")
	}
	task, err := u.tasks.Get(context.Background(), taskID)
	if err != nil {
		return err
	}
	if task.Status.IsTerminal() || task.Status == StatusCancelling {
		return nil
	}
	if task.Status == StatusRunning {
		return u.Cancel(context.Background(), taskID)
	}
	if task.Status != StatusAwaitingApproval {
		return apierror.Conflict(apierror.DomainAgentBridge,
			"task %s in status %s cannot be cancelled after approval failure", taskID, task.Status)
	}
	if reason == "" {
		reason = "approval_failed"
	}
	now := nowRFC3339()
	if err := u.transition(taskID, StatusAwaitingApproval, StatusCancelled, TaskPatch{
		Error: &reason, CompletedAt: &now,
	}); err != nil {
		return err
	}
	var cancelErr error
	if sess := u.sessionOf(taskID); sess != nil {
		cancelErr = sess.Cancel(context.Background())
	}
	u.notifyTerminal(taskID)
	return cancelErr
}

// Cancel 推进 running/awaiting_approval → cancelling 并向 ACP 会话发取消。
// M4 §D（统一升级链）：session/cancel 发出后进入宽限升级——宽限期内会话未
// 退出则强制 Kill 进程组（宽限取该任务监管器的 cancel_grace 配置）。
func (u *AgentBridgeUsecase) Cancel(ctx context.Context, taskID string) error {
	task, err := u.tasks.Get(ctx, taskID)
	if err != nil {
		return err
	}
	if err := Transition(task.Status, StatusCancelling); err != nil {
		return apierror.Conflict(apierror.DomainAgentBridge,
			"task %s in status %s cannot be cancelled", taskID, task.Status)
	}
	if err := u.transition(taskID, task.Status, StatusCancelling, TaskPatch{}); err != nil {
		return err
	}
	if sess := u.sessionOf(taskID); sess != nil {
		u.escalateCancel(taskID, sess, u.cancelGraceOf(taskID))
		if ctx == nil {
			ctx = context.Background()
		}
		cancelCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		safego.GoBackground("agentbridge.cancel.request", func() {
			defer cancel()
			if err := sess.Cancel(cancelCtx); err != nil {
				u.lg.Warn("agentbridge acp cancel failed", loggateway.Str("task_id", taskID), loggateway.Err(err))
			}
		})
		return nil // run goroutine 或升级链收尾到 cancelled
	}
	// 无活跃会话（如 awaiting_approval 但会话已丢）：直接收尾。
	now := nowRFC3339()
	err = u.transition(taskID, StatusCancelling, StatusCancelled, TaskPatch{CompletedAt: &now})
	u.notifyTerminal(taskID)
	return err
}

// DeleteTask 删除编码任务；若任务仍在运行或等待审批，先终止底层会话与工作树占用再清理记录。
func (u *AgentBridgeUsecase) DeleteTask(ctx context.Context, workspaceID, taskID string) error {
	deleter, ok := u.tasks.(TaskDeleter)
	if !ok {
		return apierror.Internal(apierror.DomainAgentBridge, "task deletion not supported by repository")
	}
	task, err := u.tasks.Get(ctx, taskID)
	if err != nil {
		return err
	}
	if workspaceID != "" && task.Workspace != "" && task.Workspace != workspaceID {
		return apierror.NotFound(apierror.DomainAgentBridge, "coding task %s not found", taskID)
	}
	if !task.Status.IsTerminal() {
		if sess := u.sessionOf(taskID); sess != nil {
			killCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = sess.Cancel(killCtx)
			_ = sess.Kill(killCtx)
			_ = sess.Close()
			cancel()
		}
		u.finishCheckout(taskID)
	}
	return deleter.DeleteTask(ctx, task.Workspace, taskID)
}

// GetTask 查询单个任务。
func (u *AgentBridgeUsecase) GetTask(ctx context.Context, id string) (*CodingTask, error) {
	return u.tasks.Get(ctx, id)
}

// ListSessionTasks 列出会话任务（播报/查询用）。
func (u *AgentBridgeUsecase) ListSessionTasks(ctx context.Context, sessionID string, limit int) ([]*CodingTask, error) {
	return u.tasks.ListBySession(ctx, sessionID, limit)
}

// ListRecentTasks 03 P0：跨会话看板（按创建时间倒序；agentKey 空=全部工具）。
func (u *AgentBridgeUsecase) ListRecentTasks(ctx context.Context, limit int, agentKey string) ([]*CodingTask, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	return u.tasks.ListRecent(ctx, limit, agentKey)
}

// ReviewTask 03 P0：验收三动作（approve/reject/archive）。仅终态任务可验收；
// reject 必须附意见（重做由前端以原 prompt+意见重新派发，不在这里分叉）。
func (u *AgentBridgeUsecase) ReviewTask(ctx context.Context, id, action, comment string) (*CodingTask, error) {
	return u.ReviewTaskWithEvidence(ctx, id, action, comment, "")
}

func (u *AgentBridgeUsecase) ReviewTaskWithEvidence(ctx context.Context, id, action, comment, evidence string) (*CodingTask, error) {
	task, err := u.tasks.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !task.Status.IsTerminal() {
		return nil, apierror.Conflict(apierror.DomainAgentBridge,
			"task %s is not terminal (%s)", id, task.Status)
	}
	var status string
	switch strings.TrimSpace(action) {
	case "approve":
		status = "approved"
	case "reject":
		if strings.TrimSpace(comment) == "" {
			return nil, apierror.BadRequest(apierror.DomainAgentBridge, "reject requires comment")
		}
		status = "rejected"
	case "archive":
		status = "archived"
	default:
		return nil, apierror.BadRequest(apierror.DomainAgentBridge,
			"action must be approve/reject/archive")
	}
	comment, reviewedAt := strings.TrimSpace(comment), nowRFC3339()
	if evidence != "" {
		repo, ok := u.tasks.(interface {
			UpdateReviewWithEvidence(context.Context, string, string, string, string, string) error
		})
		if !ok {
			return nil, apierror.FailedPrecondition(apierror.DomainAgentBridge, "review evidence store unavailable")
		}
		if err := repo.UpdateReviewWithEvidence(ctx, id, status, comment, reviewedAt, evidence); err != nil {
			return nil, err
		}
	} else if err := u.tasks.UpdateReview(ctx, id, status, comment, reviewedAt); err != nil {
		return nil, err
	}
	return u.tasks.Get(ctx, id)
}

// RecoverActiveTasks 服务重启恢复：先收割孤儿子进程，再按持久 ProviderSession
// 与当前 ACP 能力分流。可恢复的 running 任务保留原状态，但不自动 load 或重放 prompt。
func (u *AgentBridgeUsecase) RecoverActiveTasks(ctx context.Context) error {
	active, err := u.tasks.ListActive(ctx)
	if err != nil {
		return err
	}
	now := nowRFC3339()
	var recoveryErr error
	failed, resumable := 0, 0
	for _, t := range active {
		if t.ChildPID > 0 && u.reaper != nil {
			if rerr := u.reaper(t.ChildPID); rerr != nil {
				u.lg.Warn("agentbridge orphan reap failed",
					loggateway.Str("task_id", t.ID),
					loggateway.Int("child_pid", t.ChildPID),
					loggateway.Err(rerr))
			}
		}
		if t.Status != StatusRunning {
			if err := u.failRecoveredTask(ctx, t, now, "service_restart: task requires a new execution"); err != nil {
				recoveryErr = errors.Join(recoveryErr, err)
			} else {
				failed++
			}
			continue
		}
		if !validACPSessionID(t.ID, t.ACPSessionID) {
			if err := u.failRecoveredTask(ctx, t, now, "service_restart: provider session unavailable"); err != nil {
				recoveryErr = errors.Join(recoveryErr, err)
			} else {
				failed++
			}
			continue
		}
		agent, project, err := u.taskTarget(ctx, t)
		if err != nil {
			if apierror.IsCode(err, apierror.CodeNotFound) {
				if uerr := u.failRecoveredTask(ctx, t, now, "service_restart: provider target unavailable"); uerr != nil {
					recoveryErr = errors.Join(recoveryErr, uerr)
				} else {
					failed++
				}
				continue
			}
			recoveryErr = errors.Join(recoveryErr, fmt.Errorf("resolve recovery target for task %s: %w", t.ID, err))
			continue
		}
		sess, spawnErr := u.sessions.Spawn(ctx, agent)
		if spawnErr != nil {
			u.lg.Warn("agentbridge recovery capability probe failed",
				loggateway.Str("task_id", t.ID), loggateway.Err(spawnErr))
			if err := u.failRecoveredTask(ctx, t, now, "service_restart: provider unavailable"); err != nil {
				recoveryErr = errors.Join(recoveryErr, err)
			} else {
				failed++
			}
			continue
		}
		caps, ok := sess.(ACPSessionCapabilities)
		supported := ok && caps.Capabilities().LoadSession
		_ = sess.Close()
		if !supported || strings.TrimSpace(project.Path) == "" {
			if err := u.failRecoveredTask(ctx, t, now, "service_restart: provider session is non-resumable"); err != nil {
				recoveryErr = errors.Join(recoveryErr, err)
			} else {
				failed++
			}
			continue
		}
		zero := 0
		if err := u.tasks.UpdateStatus(ctx, t.ID, StatusRunning, StatusRunning, TaskPatch{
			ChildPID:      &zero,
			LivenessState: stringPtr("lost"),
		}); err != nil {
			recoveryErr = errors.Join(recoveryErr, fmt.Errorf("preserve resumable task %s: %w", t.ID, err))
			continue
		}
		resumable++
	}
	if failed > 0 || resumable > 0 {
		u.lg.Info("agentbridge recovered active tasks",
			loggateway.Int("failed", failed), loggateway.Int("resumable", resumable))
	}
	return recoveryErr
}

func validACPSessionID(taskID, sessionID string) bool {
	sessionID = strings.TrimSpace(sessionID)
	return sessionID != "" && sessionID != taskID
}

// SessionCanResume identifies tasks left waiting for an explicit post-restart continuation.
func SessionCanResume(task *CodingTask) bool {
	return task != nil && task.Status == StatusRunning && task.LivenessState == "lost" && task.ChildPID == 0 &&
		validACPSessionID(task.ID, task.ACPSessionID)
}

func (u *AgentBridgeUsecase) taskTarget(ctx context.Context, task *CodingTask) (*CodingAgent, *CodingProject, error) {
	agents, err := u.agents.List(ctx, task.Workspace)
	if err != nil {
		return nil, nil, err
	}
	var agent *CodingAgent
	for _, candidate := range agents {
		if candidate.ID == task.AgentID {
			agent = candidate
			break
		}
	}
	if agent == nil || !agent.Enabled {
		return nil, nil, apierror.NotFound(apierror.DomainAgentBridge, "coding agent unavailable")
	}
	projects, err := u.projects.List(ctx, task.Workspace)
	if err != nil {
		return nil, nil, err
	}
	for _, project := range projects {
		if project.ID == task.ProjectID {
			return agent, project, nil
		}
	}
	return nil, nil, apierror.NotFound(apierror.DomainAgentBridge, "coding project unavailable")
}

func (u *AgentBridgeUsecase) failRecoveredTask(ctx context.Context, task *CodingTask, now, reason string) error {
	zero := 0
	if err := u.tasks.UpdateStatus(ctx, task.ID, task.Status, StatusFailed, TaskPatch{
		Error:       &reason,
		CompletedAt: &now,
		ChildPID:    &zero,
	}); err != nil {
		return fmt.Errorf("recover task %s: %w", task.ID, err)
	}
	u.finishCheckout(task.ID)
	return nil
}

// ResumeTask 是内部显式恢复入口：协商 load 能力、加载持久 ProviderSession，并只发送
// 调用方提供的新 continuation prompt。它不创建新任务，也不自动重放原 prompt。
func (u *AgentBridgeUsecase) ResumeTask(ctx context.Context, taskID, continuation string, handler EventHandler) error {
	continuation = strings.TrimSpace(continuation)
	if continuation == "" {
		return apierror.BadRequest(apierror.DomainAgentBridge, "resume continuation is required")
	}
	task, err := u.tasks.Get(ctx, taskID)
	if err != nil {
		return err
	}
	if task.Status != StatusRunning || !validACPSessionID(task.ID, task.ACPSessionID) {
		return apierror.Conflict(apierror.DomainAgentBridge, "task %s is not resumable", taskID)
	}
	u.mu.Lock()
	if u.running[taskID] != nil || u.resuming[taskID] {
		u.mu.Unlock()
		return apierror.Conflict(apierror.DomainAgentBridge, "task %s is already active", taskID)
	}
	u.resuming[taskID] = true
	u.mu.Unlock()
	defer func() {
		u.mu.Lock()
		delete(u.resuming, taskID)
		u.mu.Unlock()
	}()

	agent, project, err := u.taskTarget(ctx, task)
	if err != nil {
		return err
	}
	cwd := project.Path
	if checkout, ok := u.sessions.(CheckoutRuntime); ok {
		cwd, err = checkout.ResumeCheckout(ctx, task, project)
		if err != nil {
			return err
		}
	}
	taskResumeCtx, cancelResume := context.WithTimeout(ctx, 30*time.Second)
	defer cancelResume()
	sess, err := u.sessions.Spawn(WithTaskID(taskResumeCtx, taskID), agent)
	if err != nil {
		u.failTaskFrom(StatusRunning, taskID, "acp resume provider unavailable")
		u.notifyTerminal(taskID)
		return apierror.FailedPrecondition(apierror.DomainAgentBridge, "provider is unavailable for resume")
	}
	u.track(taskID, sess)
	prepared := false
	defer func() {
		if prepared {
			return
		}
		killCtx, killCancel := context.WithTimeout(context.Background(), 30*time.Second)
		_ = sess.Kill(killCtx)
		killCancel()
		_ = sess.Close()
		u.untrack(taskID)
		current, getErr := u.tasks.Get(context.Background(), taskID)
		if getErr == nil && current.Status == StatusCancelling {
			now := nowRFC3339()
			_ = u.transition(taskID, StatusCancelling, StatusCancelled, TaskPatch{CompletedAt: &now})
			u.notifyTerminal(taskID)
		}
	}()
	if current, getErr := u.tasks.Get(taskResumeCtx, taskID); getErr == nil && current.Status == StatusCancelling {
		return apierror.Conflict(apierror.DomainAgentBridge, "task %s was cancelled during resume", taskID)
	}
	caps, ok := sess.(ACPSessionCapabilities)
	if !ok || !caps.Capabilities().LoadSession {
		_ = sess.Close()
		u.failTaskFrom(StatusRunning, taskID, "acp resume unsupported by provider")
		u.notifyTerminal(taskID)
		return apierror.FailedPrecondition(apierror.DomainAgentBridge, "provider does not support session/load")
	}
	loader, ok := sess.(ACPSessionLoader)
	if !ok {
		_ = sess.Close()
		u.failTaskFrom(StatusRunning, taskID, "acp resume loader unavailable")
		u.notifyTerminal(taskID)
		return apierror.FailedPrecondition(apierror.DomainAgentBridge, "provider session/load is unavailable")
	}
	if err := loader.Load(taskResumeCtx, cwd, task.ACPSessionID); err != nil {
		_ = sess.Close()
		u.failTaskFrom(StatusRunning, taskID, "acp resume failed: provider session is stale or unavailable")
		u.notifyTerminal(taskID)
		return apierror.FailedPrecondition(apierror.DomainAgentBridge, "provider session could not be loaded")
	}
	if identity, ok := sess.(ACPSessionIdentifier); ok && identity.SessionID() != task.ACPSessionID {
		_ = sess.Close()
		u.failTaskFrom(StatusRunning, taskID, "acp resume returned a different provider session")
		u.notifyTerminal(taskID)
		return apierror.FailedPrecondition(apierror.DomainAgentBridge, "provider session identity mismatch")
	}
	pid := sess.ProcessPID()
	if err := u.transition(taskID, StatusRunning, StatusRunning, TaskPatch{
		ChildPID:      &pid,
		LivenessState: stringPtr("healthy"),
	}); err != nil {
		_ = sess.Close()
		return err
	}
	prepared = true
	if handler == nil {
		handler = discardEvents{}
	}
	sup := u.trackSuper(newLivenessSupervisor(u, task, sess,
		ResolveLivenessConfig(u.livenessCfg, agent.LivenessOverride)))
	safego.GoBackground("agentbridge.liveness.watch", sup.run)
	safego.GoBackground("agentbridge.task.run", func() { u.run(task, sess, sup, cwd, continuation, continuation, handler) })
	return nil
}

func (u *AgentBridgeUsecase) finishCheckout(taskID string) {
	if checkout, ok := u.sessions.(CheckoutRuntime); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := checkout.FinishCheckout(ctx, taskID); err != nil {
			u.lg.Warn("release coding checkout", loggateway.Str("task_id", taskID), loggateway.Err(err))
		}
	}
}

func stringPtr(value string) *string { return &value }

// transition 先校验状态机再 CAS 落库。
func (u *AgentBridgeUsecase) transition(id string, from, to TaskStatus, patch TaskPatch) error {
	if err := Transition(from, to); err != nil {
		return apierror.Conflict(apierror.DomainAgentBridge, "%v", err)
	}
	return u.tasks.UpdateStatus(context.Background(), id, from, to, patch)
}

// failTaskFrom 将任务从 from 推进 failed（best-effort，不覆盖错误给调用方）。
func (u *AgentBridgeUsecase) failTaskFrom(from TaskStatus, id, reason string) {
	now := nowRFC3339()
	if err := u.transition(id, from, StatusFailed, TaskPatch{Error: &reason, CompletedAt: &now}); err != nil {
		u.lg.Warn("agentbridge fail transition failed", loggateway.Str("task_id", id), loggateway.Err(err))
	}
}

func (u *AgentBridgeUsecase) track(taskID string, sess ACPSession) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.running[taskID] = sess
}

func (u *AgentBridgeUsecase) untrack(taskID string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.running, taskID)
}

func (u *AgentBridgeUsecase) sessionOf(taskID string) ACPSession {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.running[taskID]
}

// trackSuper 登记任务监管器（M4；Dispatch 在 spawn 成功后调用）。
func (u *AgentBridgeUsecase) trackSuper(s *livenessSupervisor) *livenessSupervisor {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.sups[s.taskID] = s
	return s
}

// untrackSuper 摘除监管器（run() 退出路径）。
func (u *AgentBridgeUsecase) untrackSuper(taskID string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.sups, taskID)
}

// cancelGraceOf 取该任务监管器配置的 cancel_grace（无监管器时用全局默认）。
func (u *AgentBridgeUsecase) cancelGraceOf(taskID string) time.Duration {
	u.mu.Lock()
	s := u.sups[taskID]
	u.mu.Unlock()
	if s == nil {
		return u.livenessCfg.CancelGrace
	}
	return s.cfg.CancelGrace
}

// discardEvents 是 Handler 缺省值（丢弃进度，审批取首选项）。
type discardEvents struct{}

func (discardEvents) OnUpdate(_, _ string) {}
func (discardEvents) OnPermission(_ context.Context, _ string, opts []PermissionOption) (string, error) {
	if len(opts) == 0 {
		return "", apierror.Internal(apierror.DomainAgentBridge, "no permission options")
	}
	return opts[0].OptionID, nil
}

func nowRFC3339() string { return time.Now().UTC().Format(time.RFC3339) }
