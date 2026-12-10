package fleet

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/loggateway"

	"aranea-agents/pkg/apierror"

	"github.com/google/uuid"
)

// 编排状态。
const (
	RunRunning     = "running"
	RunDone        = "done"
	RunStopped     = "stopped"
	RunInterrupted = "interrupted"

	TaskPending    = "pending"
	TaskReady      = "ready"
	TaskDispatched = "dispatched"
	TaskBlocked    = "blocked"
	TaskCompleted  = "completed"
	TaskFailed     = "failed"
)

func shortID(prefix string) string {
	return prefix + strings.ReplaceAll(uuid.NewString(), "-", "")[:10]
}

// RunDetail 是一次编排的全貌。
type RunDetail struct {
	Run               Run
	Tasks             []Task
	Messages          []Message
	Attempts          []Task
	RunnerConnections []RunnerConnection
}

// RunSummary 是列表里的一行。
type RunSummary struct {
	Run
	TaskCount, DoneCount, Unread int
}

// CreateRunInput 是新建编排的参数。
type CreateRunInput struct {
	ProjectID                              string
	WorkspaceID                            string
	Objective                              string
	Agent                                  string
	FullAccess                             bool
	RequestID, Actor, Tenant, OfficeTaskID string
}

// CreateRun 起一个协调者 agent，把目标和 fleetctl 用法作为首句提示交给它。
func (u *Usecase) CreateRun(ctx context.Context, in CreateRunInput) (Run, error) {
	u.orchestrationMu.Lock()
	defer u.orchestrationMu.Unlock()
	if strings.TrimSpace(in.Objective) == "" {
		return Run{}, apierror.BadRequest(domain, "目标不能为空")
	}
	wsID := in.WorkspaceID
	if wsID == "" {
		wsID = primaryID(in.ProjectID)
	}
	w, err := u.workspace(ctx, wsID)
	if err != nil {
		return Run{}, err
	}
	if in.Agent == "" {
		in.Agent = "claude"
	}
	now := nowString()
	run := Run{
		ID: shortID("run_"), Objective: strings.TrimSpace(in.Objective), ProjectID: w.ProjectID, WorkspaceID: w.ID,
		TenantWorkspaceID: runTenantWorkspace(ctx), Agent: in.Agent, FullAccess: in.FullAccess,
		Status: RunRunning, CreatedAt: now, UpdatedAt: now,
	}
	if in.RequestID != "" {
		if in.Actor == "" || in.Tenant == "" || len(in.RequestID) > 128 {
			return Run{}, apierror.BadRequest(domain, "invalid run request identity")
		}
		key := sha256.Sum256([]byte(in.Tenant + "\x00" + in.Actor + "\x00" + in.RequestID))
		run.ID = fmt.Sprintf("run_%x", key[:16])
		input, _ := json.Marshal([]any{w.ID, run.Agent, run.Objective, run.FullAccess, in.OfficeTaskID})
		sum := sha256.Sum256(input)
		run.RequestFingerprint = fmt.Sprintf("%x", sum)
		store, ok := u.store.(interface {
			CreateLinkedRun(context.Context, Run, string, string, string) (bool, error)
		})
		if !ok {
			return Run{}, apierror.FailedPrecondition(domain, "run dispatch store unavailable")
		}
		created, err := store.CreateLinkedRun(ctx, run, in.Actor, in.Tenant, in.OfficeTaskID)
		if err != nil {
			return Run{}, err
		}
		if !created {
			prior, found, err := getDoc[Run](ctx, u.store, kindRun, run.ID)
			if err != nil {
				return Run{}, err
			}
			if !found || prior.RequestFingerprint != run.RequestFingerprint {
				return Run{}, apierror.Conflict(domain, "编排请求已使用，参数不同或尚未提交")
			}
			return prior, nil
		}
	} else if err := putDoc(ctx, u.store, kindRun, run.ID, run); err != nil {
		return Run{}, err
	}
	info, err := u.startTerminal(w, sessionSpec{
		WorkspaceID: w.ID, Agent: in.Agent, FullAccess: in.FullAccess, Title: "协调者 · " + truncate(run.Objective, 24),
		Prompt: coordinatorPreamble(run), RunID: run.ID, Role: "coordinator",
	})
	ctx = context.WithoutCancel(ctx)
	if err != nil {
		run.Status, run.UpdatedAt = RunStopped, nowString()
		return Run{}, errors.Join(err, putDoc(ctx, u.store, kindRun, run.ID, run))
	}
	run.CoordinatorTerminalID = info.ID
	if err := putDoc(ctx, u.store, kindRun, run.ID, run); err != nil {
		if session, ok := u.Session(info.ID); ok {
			session.Kill()
		}
		return Run{}, err
	}
	return run, nil
}

func coordinatorPreamble(run Run) string {
	var agents []string
	for _, p := range ListPresets() {
		if p.Available && p.ID != "shell" {
			agents = append(agents, p.ID)
		}
	}
	return fmt.Sprintf(`你是本次编排的协调者（编排 %s）。目标：
%s

你可以用命令行工具 fleetctl 指挥其他编码 agent（worker）。每个 worker 在自己的 git worktree 里工作，互不干扰：
  fleetctl task-create --title "<短标题>" --spec "<完整需求与验收标准>" [--deps <任务id,任务id>]   返回任务 id
  fleetctl worker-start --task <任务id> [--agent <%s>] [--worktree new] [--name <worktree 名>] [--base <整合提交 SHA>] [--runner <经授权的 runner ID>]
  fleetctl runners                                查看此项目可用的远端 runner 和工具
  fleetctl status                                 查看全部任务与 worker 状态
  fleetctl check [--all]                          读取 worker 完成报告与提问，可查历史消息
  fleetctl worker-read --task <任务id> [--lines 60]   看 worker 终端最近的输出
  fleetctl send --task <任务id> --body "<补充说明>"     给 worker 追加指示
  fleetctl answer --message <消息id> --body "<答复>"    回答 worker 的提问
  fleetctl worker-stop --task <任务id>
  fleetctl done --summary "<结果总结>"                  全部完成后收尾
工作方式：先拆分任务并启动 worker，然后结束本轮回复等待。worker 汇报或提问时，运行台会在你的终端里输入提示，届时运行 fleetctl check 处理；不要自己循环轮询。全部任务完成后，汇总结果、运行 fleetctl done，并告诉我各 worktree 的分支名以便我审阅合并。`,
		run.ID, run.Objective, strings.Join(agents, "|"))
}

func workerPreamble(t Task, branch string) string {
	return fmt.Sprintf(`你是编排中的 worker，负责任务 %s「%s」。
任务说明：
%s

你在独立的 git worktree 里工作（分支 %s），只改与任务相关的文件，改完自行提交到这个分支。
完成后（无论成功还是失败）必须运行一次：
  fleetctl report --outcome succeeded|failed --body "<做了什么、发现了什么、还剩什么>" [--files "改动的文件,逗号分隔"]
需要协调者决定时运行：fleetctl ask --question "<问题>" [--options "选项A,选项B"] [--human]，然后结束本轮回复。也可用 fleetctl check 查询本次派发的答复。
测试失败或遇到看不懂的报错时，可运行 fleetctl memory --query "<报错首行>" 查本仓库是否有同类问题的已验证修法；查到的做法要先对照当前代码确认再用。`,
		t.ID, t.Title, t.Spec, branch)
}

// ListRuns 返回全部编排（新的在前）。
func (u *Usecase) ListRuns(ctx context.Context) ([]RunSummary, error) {
	runs, err := listDocs[Run](ctx, u.store, kindRun)
	if err != nil {
		return nil, err
	}
	tasks, _ := listDocs[Task](ctx, u.store, kindTask)
	msgs, _ := listDocs[Message](ctx, u.store, kindMessage)
	out := make([]RunSummary, 0, len(runs))
	for _, r := range runs {
		if err := u.checkRunAccess(ctx, r); err != nil {
			continue
		}
		s := RunSummary{Run: r}
		active := make(map[string]string)
		for _, t := range tasks {
			if t.RunID == r.ID {
				s.TaskCount++
				if t.Status == TaskCompleted || t.Status == TaskFailed {
					s.DoneCount++
				}
				if t.Status == TaskDispatched || t.Status == TaskBlocked {
					active[t.ID] = t.DispatchID
				}
			}
		}
		if r.Status == RunRunning {
			for _, m := range msgs {
				if dispatch, ok := active[m.TaskID]; ok && dispatch == m.DispatchID && m.RunID == r.ID && m.Type == "question" && m.Answer == "" {
					s.Unread++
				}
			}
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out, nil
}

// GetRun 返回编排详情。
func (u *Usecase) GetRun(ctx context.Context, id string) (RunDetail, error) {
	run, ok, err := getDoc[Run](ctx, u.store, kindRun, id)
	if err != nil {
		return RunDetail{}, err
	}
	if !ok {
		return RunDetail{}, apierror.NotFound(domain, "run not found")
	}
	if err := u.checkRunAccess(ctx, run); err != nil {
		return RunDetail{}, err
	}
	d := RunDetail{Run: run}
	d.RunnerConnections = u.runnerConnections(ctx, run)
	tasks, err := listDocs[Task](ctx, u.store, kindTask)
	if err != nil {
		return RunDetail{}, err
	}
	for _, t := range tasks {
		if t.RunID == id {
			d.Tasks = append(d.Tasks, t)
		}
	}
	msgs, err := listDocs[Message](ctx, u.store, kindMessage)
	if err != nil {
		return RunDetail{}, err
	}
	for _, m := range msgs {
		if m.RunID == id {
			d.Messages = append(d.Messages, m)
		}
	}
	attempts, err := listDocs[Task](ctx, u.store, kindDispatch)
	if err != nil {
		return RunDetail{}, err
	}
	for _, attempt := range attempts {
		if attempt.RunID == id {
			d.Attempts = append(d.Attempts, attempt)
		}
	}
	sortByCreated(d.Attempts, func(t Task) string { return t.UpdatedAt })
	sortByCreated(d.Tasks, func(t Task) string { return t.CreatedAt })
	sortByCreated(d.Messages, func(m Message) string { return m.CreatedAt })
	return d, nil
}

func runTenantWorkspace(ctx context.Context) string {
	if caller, _ := auth.FromContext(ctx); caller != nil {
		return caller.EffectiveWorkspaceID()
	}
	if workspace.IsSystem(ctx) {
		return workspace.DefaultWorkspaceID
	}
	return workspace.IDFromContext(ctx)
}

func (u *Usecase) checkRunAccess(ctx context.Context, run Run) error {
	if caller, _ := auth.FromContext(ctx); caller == nil {
		return nil
	}
	if run.TenantWorkspaceID != "" && run.TenantWorkspaceID != runTenantWorkspace(ctx) {
		return apierror.NotFound(domain, "run not found")
	}
	_, err := u.workspace(ctx, run.WorkspaceID)
	return err
}

// StopRun 结束协调者与仍在跑的 worker 进程（标签保留，可查看输出）。
func (u *Usecase) StopRun(ctx context.Context, id string) (Run, error) {
	u.orchestrationMu.Lock()
	defer u.orchestrationMu.Unlock()
	d, err := u.GetRun(ctx, id)
	if err != nil {
		return Run{}, err
	}
	return u.endRun(ctx, d, RunStopped)
}

// ResumeRun starts a new coordinator for the same run. Previous dispatches and
// their worktrees stay in the history, and no worker is respawned here.
func (u *Usecase) ResumeRun(ctx context.Context, id string) (Run, error) {
	u.orchestrationMu.Lock()
	defer u.orchestrationMu.Unlock()
	d, err := u.GetRun(ctx, id)
	if err != nil {
		return Run{}, err
	}
	switch d.Run.Status {
	case RunRunning:
		if s, ok := u.Session(d.Run.CoordinatorTerminalID); ok {
			if status := s.Info().Status; status != StatusExited && status != StatusFailed {
				return d.Run, nil
			}
		}
		return Run{}, apierror.Conflict(domain, "协调者不可用，请刷新编排状态")
	case RunStopped, RunInterrupted:
	default:
		return Run{}, apierror.Conflict(domain, "只能继续已停止或中断的编排")
	}
	w, err := u.workspace(ctx, d.Run.WorkspaceID)
	if err != nil {
		return Run{}, err
	}
	if w.Archived {
		return Run{}, apierror.FailedPrecondition(domain, "请先恢复协调者所在的工作树")
	}
	// Finish any cleanup that previously failed before granting a new coordinator authority.
	if _, err := u.endRun(ctx, d, d.Run.Status); err != nil {
		return Run{}, err
	}
	run := d.Run
	if run.TenantWorkspaceID == "" {
		run.TenantWorkspaceID = runTenantWorkspace(ctx)
	}
	run.FullAccess = false
	prompt := "你正在续办已有编排。先运行 fleetctl status 和 fleetctl check --all，核对原任务、答复和已交付提交。" +
		"复用已有任务，不要重新拆分已存在的工作。已中断派发的工作树仍可审阅，重新派发前先核对其改动并向负责人说明。\n\n" +
		coordinatorPreamble(run)
	info, err := u.startTerminal(w, sessionSpec{
		WorkspaceID: w.ID, Agent: run.Agent, Title: "协调者 · " + truncate(run.Objective, 24),
		Prompt: prompt, RunID: run.ID, Role: "coordinator", Mode: PermManual, Args: []string{},
	})
	if err != nil {
		return Run{}, err
	}
	run.Status, run.CoordinatorTerminalID, run.UpdatedAt = RunRunning, info.ID, nowString()
	if err := putDoc(context.WithoutCancel(ctx), u.store, kindRun, run.ID, run); err != nil {
		if s, ok := u.Session(info.ID); ok {
			s.Kill()
		}
		return Run{}, err
	}
	return run, nil
}

func (u *Usecase) endRun(ctx context.Context, d RunDetail, status string) (Run, error) {
	if d.Run.Status == RunDone {
		return d.Run, nil
	}
	if d.Run.Status != status {
		d.Run.Status, d.Run.UpdatedAt = status, nowString()
		if err := putDoc(ctx, u.store, kindRun, d.Run.ID, d.Run); err != nil {
			return Run{}, err
		}
	}
	var failures error
	summary := "编排已停止"
	if status == RunInterrupted {
		summary = "协调者连接中断，原工作树已保留"
	}
	for _, t := range d.Tasks {
		if t.Status == TaskDispatched || t.Status == TaskBlocked {
			t.Status, t.Outcome, t.Summary, t.UpdatedAt = TaskFailed, "interrupted", summary, nowString()
			failures = errors.Join(failures, u.saveWorkerAttempt(ctx, t))
		}
		if s, ok := u.Session(t.WorkerTerminalID); ok {
			s.Kill()
		}
	}
	if s, ok := u.Session(d.Run.CoordinatorTerminalID); ok {
		s.Kill()
	}
	return d.Run, failures
}

func (u *Usecase) recoverLocalRuns() {
	ctx, cancel := context.WithTimeout(u.ctx, 5*time.Second)
	defer cancel()
	runs, err := listDocs[Run](ctx, u.store, kindRun)
	if err != nil {
		u.lg.Warn("fleet run recovery read failed", loggateway.Err(err))
		return
	}
	tasks, err := listDocs[Task](ctx, u.store, kindTask)
	if err != nil {
		u.lg.Warn("fleet worker recovery read failed", loggateway.Err(err))
	}
	active := make(map[string][]Task)
	for _, task := range tasks {
		if task.Status == TaskDispatched || task.Status == TaskBlocked {
			active[task.RunID] = append(active[task.RunID], task)
		}
	}
	for _, run := range runs {
		status := run.Status
		if status == RunRunning {
			status = RunInterrupted
		} else if (status != RunStopped && status != RunInterrupted) || len(active[run.ID]) == 0 {
			continue
		}
		if _, err := u.endRun(ctx, RunDetail{Run: run, Tasks: active[run.ID]}, status); err != nil {
			u.lg.Warn("fleet run recovery failed", loggateway.Str("run_id", run.ID), loggateway.Err(err))
		}
	}
}

// AnswerQuestion 由人在界面上回答 worker 的提问，答复输入到 worker 终端。
func (u *Usecase) AnswerQuestion(ctx context.Context, messageID, answer string) (Message, error) {
	u.orchestrationMu.Lock()
	defer u.orchestrationMu.Unlock()
	m, ok, err := getDoc[Message](ctx, u.store, kindMessage, messageID)
	if err != nil {
		return Message{}, err
	}
	if !ok {
		return Message{}, apierror.NotFound(domain, "message not found")
	}
	if strings.TrimSpace(answer) == "" {
		return Message{}, apierror.BadRequest(domain, "答复不能为空")
	}
	detail, err := u.GetRun(ctx, m.RunID)
	if err != nil {
		return Message{}, err
	}
	if detail.Run.Status != RunRunning && m.Answer == "" {
		return Message{}, apierror.Conflict(domain, "编排已经结束")
	}
	return u.answer(ctx, m, answer, "我")
}

func (u *Usecase) answer(ctx context.Context, m Message, answer, by string) (Message, error) {
	answer = strings.TrimSpace(answer)
	if m.Type != "question" || answer == "" {
		return Message{}, apierror.BadRequest(domain, "需要有效的问题与答复")
	}
	if m.Answer != "" {
		if m.Answer != answer {
			return Message{}, apierror.Conflict(domain, "此问题已经答复")
		}
		return m, nil
	}
	if m.HumanOnly && by != "我" {
		return Message{}, apierror.Forbidden(domain, "需要项目负责人在运行台答复")
	}
	t, err := u.runTask(ctx, m.RunID, m.TaskID)
	if err != nil || t.DispatchID != m.DispatchID || (t.Status != TaskDispatched && t.Status != TaskBlocked) {
		return Message{}, apierror.Conflict(domain, "问题所属派发已结束")
	}
	m.Answer, m.Read = answer, true
	previousStatus := t.Status
	if m.HumanOnly && t.Status == TaskBlocked {
		t.Status, t.UpdatedAt = TaskDispatched, nowString()
	}
	if err := u.saveWorkerTransition(ctx, previousStatus, t, m); err != nil {
		return Message{}, err
	}
	if s, ok := u.Session(t.WorkerTerminalID); ok {
		_ = s.Paste(fmt.Sprintf("[%s对你的提问「%s」的答复] %s", by, truncate(m.Subject, 40), m.Answer), true)
	}
	return m, nil
}

func workerResultMessage(t Task) Message {
	return Message{
		ID: shortID("msg_"), RunID: t.RunID, From: "task:" + t.ID,
		To: "coordinator", Type: "worker_done", Subject: t.Title, Body: t.Summary,
		TaskID: t.ID, DispatchID: t.DispatchID, CreatedAt: nowString(),
	}
}

// wakeCoordinator 记下「有新消息」；协调者空闲时立刻提醒，忙时等它停下再提醒。
func (u *Usecase) wakeCoordinator(run Run) {
	if run.CoordinatorTerminalID == "" || run.Status != RunRunning {
		return
	}
	u.mu.Lock()
	u.wake[run.CoordinatorTerminalID] = true
	u.mu.Unlock()
	u.maybeWake(run.CoordinatorTerminalID)
}

func (u *Usecase) maybeWake(terminalID string) {
	u.mu.Lock()
	pending := u.wake[terminalID]
	s, ok := u.sessions[terminalID]
	u.mu.Unlock()
	if !pending || !ok {
		return
	}
	if st := s.Info().Status; st != StatusDone && st != StatusIdle {
		return
	}
	u.mu.Lock()
	if !u.wake[terminalID] {
		u.mu.Unlock()
		return
	}
	delete(u.wake, terminalID)
	u.mu.Unlock()
	if err := s.Paste("[运行台] 有新的 worker 消息，请运行 fleetctl check 查看并处理。", true); err != nil {
		u.mu.Lock()
		if u.sessions[terminalID] == s {
			u.wake[terminalID] = true
		}
		u.mu.Unlock()
	}
}

// onWorkerExit：worker 没汇报就退出，按失败处理并通知协调者。
// 协调者自己退出时，将编排标为中断并留待人工续办。
func (u *Usecase) onWorkerExit(info TerminalInfo) {
	u.orchestrationMu.Lock()
	defer u.orchestrationMu.Unlock()
	ctx := u.ctx
	if info.Role == "coordinator" && info.RunID != "" {
		detail, err := u.GetRun(ctx, info.RunID)
		if err == nil && detail.Run.Status == RunRunning && detail.Run.CoordinatorTerminalID == info.ID {
			_, err = u.endRun(ctx, detail, RunInterrupted)
		}
		if err != nil {
			u.lg.Warn("fleet could not stop run after coordinator exit", loggateway.Str("run_id", info.RunID), loggateway.Err(err))
		}
		return
	}
	if info.Role != "worker" || info.TaskID == "" {
		return
	}
	t, ok, _ := getDoc[Task](ctx, u.store, kindTask, info.TaskID)
	if !ok || (t.Status != TaskDispatched && t.Status != TaskBlocked) || t.DispatchID != info.DispatchID ||
		(t.WorkerTerminalID != "" && t.WorkerTerminalID != info.ID) {
		return
	}
	previousStatus := t.Status
	t.WorkerTerminalID, t.WorkerWorkspaceID = info.ID, info.WorkspaceID
	t.Status, t.Outcome, t.Summary, t.UpdatedAt = TaskFailed, "failed", "worker 进程退出，未汇报结果", nowString()
	if err := u.saveWorkerTransition(ctx, previousStatus, t, workerResultMessage(t)); err != nil {
		u.lg.Warn("fleet worker exit could not be recorded", loggateway.Str("dispatch_id", t.DispatchID), loggateway.Err(err))
		return
	}
	run, ok, _ := getDoc[Run](ctx, u.store, kindRun, t.RunID)
	if !ok {
		return
	}
	u.wakeCoordinator(run)
}

// ---------- fleetctl 命令 ----------

// HandleCLI 执行 agent 终端里 fleetctl 发来的命令，按终端令牌识别身份。
func (u *Usecase) HandleCLI(ctx context.Context, token, cmd string, args map[string]string) (string, error) {
	s, ok := u.sessionByToken(token)
	if !ok {
		// ACP 方式运行的编码任务：支持转派与只读工作台邮件查询
		if taskID, isTask := taskOfToken(token); isTask {
			if cmd == "delegate" || cmd == "delegate-status" {
				return u.cliDelegate(ctx, TerminalInfo{Role: "coding", TaskID: taskID}, cmd, args)
			}
			if cmd == "mail-list" || cmd == "mail-read" {
				return u.cliWorkbenchMail(ctx, TerminalInfo{Role: "coding", TaskID: taskID}, cmd, args)
			}
		}
		return "", apierror.Unauthorized(domain, "invalid fleet token")
	}
	info := s.Info()
	if cmd == "mail-list" || cmd == "mail-read" {
		return u.cliWorkbenchMail(ctx, info, cmd, args)
	}
	if cmd == "hook-status" {
		status, detail := args["status"], args["detail"]
		if payload := args["payload"]; payload != "" {
			mapped, d, ok := MapAgentHookPayload(args["source"], payload)
			if !ok {
				return "", nil // 这类钩子事件不改状态
			}
			status, detail = mapped, d
		}
		if _, err := u.ReportHookStatus(token, status, detail); err != nil {
			return "", apierror.BadRequest(domain, err.Error())
		}
		return "状态已同步", nil
	}
	if cmd == "checkpoint" {
		if args["read"] == "true" {
			cp, ok, err := u.GetCheckpoint(ctx, info.WorkspaceID)
			if err != nil {
				return "", err
			}
			if !ok {
				return "暂无进展检查点", nil
			}
			return formatCheckpointSummary(cp), nil
		}
		cp, err := u.SetCheckpoint(ctx, info.WorkspaceID, args["status"], args["comment"], info.ID, info.Agent)
		if err != nil {
			return "", err
		}
		return "已更新进展检查点：" + formatCheckpointSummary(cp), nil
	}
	if cmd == "memory" {
		return u.cliMemoryLookup(ctx, info, args["query"])
	}
	if info.Role == "coding" && info.TaskID != "" && (cmd == "delegate" || cmd == "delegate-status") {
		return u.cliDelegate(ctx, info, cmd, args)
	}
	if info.Role == "coding" && info.TaskID != "" && cmd == "report" {
		outcome := strings.TrimSpace(args["outcome"])
		if outcome != "succeeded" && outcome != "failed" {
			return "", apierror.BadRequest(domain, "report requires --outcome succeeded or failed")
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.codingOutcome != "" && s.codingOutcome != outcome {
			return "", apierror.Conflict(domain, "编码任务已有执行结果")
		}
		if s.codingOutcome == "" {
			s.codingOutcome = outcome
			s.codingSummary = truncate(strings.TrimSpace(args["body"]), 4000)
		}
		return "已记录编码执行结果", nil
	}
	if info.RunID == "" {
		return "", apierror.FailedPrecondition(domain, "这个终端不在编排中（只有协调者与 worker 能用 fleetctl）")
	}
	u.orchestrationMu.Lock()
	defer u.orchestrationMu.Unlock()
	run, ok, err := getDoc[Run](ctx, u.store, kindRun, info.RunID)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", apierror.NotFound(domain, "run not found")
	}
	if run.TenantWorkspaceID != "" {
		ctx = workspace.WithContext(ctx, run.TenantWorkspaceID)
	}
	arg := func(k string) string { return strings.TrimSpace(args[k]) }
	switch info.Role {
	case "coordinator":
		if run.CoordinatorTerminalID != info.ID {
			return "", apierror.Forbidden(domain, "终端不是当前协调者")
		}
		if run.Status != RunRunning && cmd != "status" && cmd != "check" {
			return "", apierror.Conflict(domain, "编排已经结束")
		}
		return u.coordinatorCmd(ctx, run, info, cmd, arg)
	case "worker":
		return u.workerCmd(ctx, run, info, cmd, arg)
	}
	return "", apierror.Forbidden(domain, "unknown role")
}

func (u *Usecase) coordinatorCmd(ctx context.Context, run Run, info TerminalInfo, cmd string, arg func(string) string) (string, error) {
	switch cmd {
	case "task-create":
		if arg("spec") == "" {
			return "", apierror.BadRequest(domain, "--spec 必填")
		}
		title := arg("title")
		if title == "" {
			title = truncate(arg("spec"), 30)
		}
		var deps []string
		seen := make(map[string]bool)
		for _, d := range strings.Split(arg("deps"), ",") {
			d = strings.TrimSpace(d)
			if d == "" || seen[d] {
				continue
			}
			if _, err := u.runTask(ctx, run.ID, d); err != nil {
				return "", err
			}
			seen[d] = true
			deps = append(deps, d)
		}
		now := nowString()
		t := Task{ID: shortID("task_"), RunID: run.ID, Title: title, Spec: arg("spec"), Status: TaskReady, Deps: deps, CreatedAt: now, UpdatedAt: now}
		if len(deps) > 0 {
			t.Status = TaskPending
		}
		if err := putDoc(ctx, u.store, kindTask, t.ID, t); err != nil {
			return "", err
		}
		u.promoteReady(ctx, run.ID)
		return fmt.Sprintf("已创建任务 %s「%s」（%s）。下一步：fleetctl worker-start --task %s", t.ID, t.Title, t.Status, t.ID), nil
	case "worker-start":
		return u.workerStart(ctx, run, info, arg)
	case "runners":
		return u.remoteRunnerDescriptions(ctx, run)
	case "status":
		return u.statusText(ctx, run.ID)
	case "check":
		return u.checkInbox(ctx, run.ID, arg("all") == "true")
	case "worker-read":
		t, err := u.runTask(ctx, run.ID, arg("task"))
		if err != nil {
			return "", err
		}
		if t.RunnerID != "" {
			return t.RunnerLog, nil
		}
		s, ok := u.Session(t.WorkerTerminalID)
		if !ok {
			return "", apierror.FailedPrecondition(domain, "该任务还没有 worker 终端")
		}
		n, _ := strconv.Atoi(arg("lines"))
		if n <= 0 || n > 400 {
			n = 60
		}
		return s.ReadText(n), nil
	case "send":
		t, err := u.runTask(ctx, run.ID, arg("task"))
		if err != nil {
			return "", err
		}
		s, ok := u.Session(t.WorkerTerminalID)
		if !ok || arg("body") == "" {
			return "", apierror.FailedPrecondition(domain, "worker 终端不存在或 --body 为空")
		}
		return "已发送。", s.Paste("[协调者] "+arg("body"), true)
	case "answer":
		m, ok, err := getDoc[Message](ctx, u.store, kindMessage, arg("message"))
		if err != nil || !ok || m.RunID != run.ID {
			return "", apierror.NotFound(domain, "message not found")
		}
		if _, err := u.answer(ctx, m, arg("body"), "协调者"); err != nil {
			return "", err
		}
		return "已答复并输入到 worker 终端。", nil
	case "worker-stop":
		t, err := u.runTask(ctx, run.ID, arg("task"))
		if err != nil {
			return "", err
		}
		if t.Status != TaskDispatched && t.Status != TaskBlocked {
			return "", apierror.Conflict(domain, "此任务没有活动 worker")
		}
		t.Status, t.Outcome, t.Summary, t.UpdatedAt = TaskFailed, "failed", "协调者停止了 worker", nowString()
		if err := u.saveWorkerAttempt(ctx, t); err != nil {
			return "", err
		}
		if s, ok := u.Session(t.WorkerTerminalID); ok {
			s.Kill()
		}
		return "已停止。", nil
	case "done":
		detail, err := u.GetRun(ctx, run.ID)
		if err != nil {
			return "", err
		}
		for _, task := range detail.Tasks {
			if task.Status != TaskCompleted && task.Status != TaskFailed {
				return "", apierror.FailedPrecondition(domain, "编排仍有未结束任务："+task.ID)
			}
		}
		run.Status, run.UpdatedAt = RunDone, nowString()
		if err := putDoc(ctx, u.store, kindRun, run.ID, run); err != nil {
			return "", err
		}
		u.addEvent(Event{Kind: EventWorkerDone, Title: "编排完成：" + truncate(run.Objective, 30), Body: arg("summary"), WorkspaceID: run.WorkspaceID, TerminalID: info.ID, RunID: run.ID})
		return "编排已标记完成。", nil
	}
	return "", apierror.BadRequest(domain, "未知命令："+cmd+"（可用：task-create worker-start status check worker-read send answer worker-stop done）")
}

const (
	kindDispatch           = "dispatch"
	maxWorkerAttempts      = 3
	maxActiveWorkersPerRun = 4
)

type workerClaimStore interface {
	ClaimWorker(context.Context, string, string, string, []byte) (bool, error)
}

func (u *Usecase) claimWorker(ctx context.Context, prior, next Task) error {
	doc, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if store, ok := u.store.(workerClaimStore); ok {
		claimed, err := store.ClaimWorker(ctx, prior.ID, prior.Status, prior.DispatchID, doc)
		if err != nil {
			return err
		}
		if !claimed {
			return apierror.Conflict(domain, "任务已被其他派发认领")
		}
		return nil
	}
	return u.saveWorkerAttempt(ctx, next)
}

func (u *Usecase) saveWorkerAttempt(ctx context.Context, task Task) error {
	if store, ok := u.store.(interface {
		SaveWorkerAttempt(context.Context, Task) error
	}); ok && task.DispatchID != "" {
		return store.SaveWorkerAttempt(ctx, task)
	}
	if err := putDoc(ctx, u.store, kindTask, task.ID, task); err != nil {
		return err
	}
	if task.DispatchID == "" {
		return nil
	}
	return putDoc(ctx, u.store, kindDispatch, task.DispatchID, task)
}

func (u *Usecase) saveWorkerTransition(ctx context.Context, previousStatus string, task Task, message Message) error {
	if store, ok := u.store.(interface {
		SaveWorkerTransition(context.Context, string, Task, Message) error
	}); ok && task.DispatchID != "" {
		return store.SaveWorkerTransition(ctx, previousStatus, task, message)
	}
	if err := u.saveWorkerAttempt(ctx, task); err != nil {
		return err
	}
	return putDoc(ctx, u.store, kindMessage, message.ID, message)
}

func (u *Usecase) workerStart(ctx context.Context, run Run, info TerminalInfo, arg func(string) string) (string, error) {
	t, err := u.runTask(ctx, run.ID, arg("task"))
	if err != nil {
		return "", err
	}
	if t.Status != TaskReady && t.Status != TaskFailed && t.Status != TaskPending {
		return "", apierror.Conflict(domain, "任务当前不可派发："+t.Status)
	}
	detail, err := u.GetRun(ctx, run.ID)
	if err != nil {
		return "", err
	}
	attempts, active := 0, 0
	for _, attempt := range detail.Attempts {
		if attempt.ID == t.ID {
			attempts++
		}
	}
	for _, task := range detail.Tasks {
		if task.Status == TaskDispatched || task.Status == TaskBlocked {
			active++
		}
	}
	if attempts >= maxWorkerAttempts || active >= maxActiveWorkersPerRun {
		return "", apierror.FailedPrecondition(domain, "已达到编排的派发上限")
	}
	agent := arg("agent")
	if agent == "" {
		agent = run.Agent
	}
	runnerID := arg("runner")
	var runnerState remoteRunnerHeartbeat
	if runnerID == "" {
		if p, ok := findPreset(agent); !ok || !p.Available || p.ID == "shell" {
			return "", apierror.BadRequest(domain, "agent 不可用："+agent)
		}
	} else {
		if run.FullAccess {
			return "", apierror.FailedPrecondition(domain, "remote runner requires the standard approval mode")
		}
		runnerState, err = u.remoteRunnerAvailable(ctx, runnerID, run.TenantWorkspaceID, run.ProjectID, agent)
		if err != nil {
			return "", err
		}
	}
	project, err := u.project(ctx, run.ProjectID)
	if err != nil {
		return "", err
	}
	base := project.DefaultBranch
	mergeBase := arg("base")
	if mergeBase != "" {
		resolved, err := runGit(ctx, project.Path, "rev-parse", "--verify", "--end-of-options", mergeBase+"^{commit}")
		if err != nil || strings.TrimSpace(resolved) != mergeBase {
			return "", apierror.BadRequest(domain, "--base 必须为完整提交 SHA")
		}
		base = mergeBase
	}
	for index, id := range t.Deps {
		dep, err := u.runTask(ctx, run.ID, id)
		if err != nil {
			return "", err
		}
		if dep.Status != TaskCompleted || dep.ResultSHA == "" {
			return "", apierror.FailedPrecondition(domain, "依赖 "+id+" 未交付可检出的提交")
		}
		if mergeBase != "" {
			if _, err := runGit(ctx, project.Path, "merge-base", "--is-ancestor", dep.ResultSHA, mergeBase); err != nil {
				return "", apierror.FailedPrecondition(domain, "整合提交未包含依赖 "+id)
			}
		} else if index == 0 {
			base = dep.ResultSHA
		} else if base != dep.ResultSHA {
			return "", apierror.FailedPrecondition(domain, "依赖提供不同提交，请通过 --base 指定已验证的整合提交")
		}
	}
	if arg("worktree") == "current" {
		return "", apierror.FailedPrecondition(domain, "worker 必须使用独立工作树")
	}
	sha, err := runGit(ctx, project.Path, "rev-parse", "--verify", "--end-of-options", base+"^{commit}")
	if err != nil {
		return "", err
	}
	prior := t
	t.Status, t.WorkerAgent, t.DispatchID, t.UpdatedAt = TaskDispatched, agent, shortID("disp_"), nowString()
	t.WorkerTerminalID, t.WorkerWorkspaceID, t.Outcome, t.Summary = "", "", "", ""
	t.RunnerID, t.RunnerGeneration, t.RunnerAnchorSHA, t.RunnerLog = "", "", "", ""
	t.BaseSHA, t.ResultSHA, t.FilesModified = strings.TrimSpace(sha), "", nil
	if runnerID != "" {
		anchor, err := runGit(ctx, project.Path, "merge-base", project.DefaultBranch, t.BaseSHA)
		if err != nil {
			return "", apierror.FailedPrecondition(domain, "could not determine the remote runner's repository baseline")
		}
		t.RunnerID, t.RunnerGeneration, t.RunnerAnchorSHA = runnerID, runnerState.Generation, strings.TrimSpace(anchor)
	}
	if err := u.claimWorker(ctx, prior, t); err != nil {
		return "", err
	}
	if runnerID != "" {
		return fmt.Sprintf("任务 %s 已派发到远端 Runner %s。", t.ID, runnerID), nil
	}
	name := arg("name")
	if name == "" {
		name = t.Title
	}
	taskID, dispatchID := t.ID, t.DispatchID
	settleStartup := func(w Workspace, ti TerminalInfo, cause error) {
		u.orchestrationMu.Lock()
		defer u.orchestrationMu.Unlock()
		currentRun, found, runErr := getDoc[Run](u.ctx, u.store, kindRun, run.ID)
		current, err := u.runTask(u.ctx, run.ID, taskID)
		if runErr != nil || !found || currentRun.Status != RunRunning ||
			err != nil || current.DispatchID != dispatchID || (current.Status != TaskDispatched && current.Status != TaskBlocked) {
			if session, ok := u.Session(ti.ID); ok {
				session.Kill()
			}
			return
		}
		current.WorkerWorkspaceID, current.WorkerTerminalID, current.UpdatedAt = w.ID, ti.ID, nowString()
		if cause != nil {
			current.Status, current.Outcome, current.Summary = TaskFailed, "failed", truncate(cause.Error(), 2000)
		}
		if err := u.saveWorkerAttempt(u.ctx, current); err != nil {
			if session, ok := u.Session(ti.ID); ok {
				session.Kill()
			}
		}
	}
	branch := "aranea/worker-" + dispatchID
	w, err := u.CreateWorkspace(ctx, CreateWorkspaceInput{
		ProjectID: run.ProjectID, Name: name, Branch: branch, StartFrom: t.BaseSHA, ParentID: run.WorkspaceID, Origin: "orchestration",
		Agent: agent, FullAccess: run.FullAccess, Prompt: workerPreamble(t, branch),
		RunID: run.ID, TaskID: t.ID, Role: "worker", DispatchID: t.DispatchID,
		onReady:  func(w Workspace, ti TerminalInfo) { settleStartup(w, ti, nil) },
		onFailed: func(w Workspace, err error) { settleStartup(w, TerminalInfo{}, err) },
	})
	if err != nil {
		t.Status, t.Outcome, t.Summary = TaskFailed, "failed", truncate(err.Error(), 2000)
		return "", errors.Join(err, u.saveWorkerAttempt(context.WithoutCancel(ctx), t))
	}
	t.WorkerWorkspaceID = w.ID
	if err := u.saveWorkerAttempt(context.WithoutCancel(ctx), t); err != nil {
		return "", err
	}
	return fmt.Sprintf("正在为任务 %s 创建工作树「%s」并启动 %s。", t.ID, w.Name, agent), nil
}

func (u *Usecase) workerCmd(ctx context.Context, run Run, info TerminalInfo, cmd string, arg func(string) string) (string, error) {
	t, ok, err := getDoc[Task](ctx, u.store, kindTask, info.TaskID)
	if err != nil {
		return "", err
	}
	if !ok || t.RunID != run.ID || t.DispatchID != info.DispatchID ||
		(t.WorkerTerminalID != "" && t.WorkerTerminalID != info.ID) {
		return "", apierror.NotFound(domain, "worker 不属于当前派发")
	}
	if cmd == "status" {
		return fmt.Sprintf("任务 %s「%s」：%s", t.ID, t.Title, t.Status), nil
	}
	if cmd == "check" {
		return u.workerAnswers(ctx, t)
	}
	if (t.Status != TaskDispatched && t.Status != TaskBlocked) || run.Status != RunRunning {
		if (cmd == "report" || cmd == "worker_done") && t.Outcome != "" && t.Outcome == arg("outcome") {
			return "已汇报给协调者。", nil
		}
		return "", apierror.Conflict(domain, "派发已结束")
	}
	previousStatus := t.Status
	t.WorkerTerminalID, t.WorkerWorkspaceID = info.ID, info.WorkspaceID
	switch cmd {
	case "report", "worker_done":
		outcome := arg("outcome")
		if outcome == "succeeded" {
			messages, err := listDocs[Message](ctx, u.store, kindMessage)
			if err != nil {
				return "", err
			}
			for _, m := range messages {
				if m.DispatchID == t.DispatchID && m.HumanOnly && m.Answer == "" {
					return "", apierror.FailedPrecondition(domain, "人工决策尚未答复")
				}
			}
		}
		if outcome != "succeeded" && outcome != "failed" {
			return "", apierror.BadRequest(domain, "--outcome 必须是 succeeded 或 failed")
		}
		t.Outcome, t.Summary, t.UpdatedAt = outcome, arg("body"), nowString()
		t.Status = TaskCompleted
		if outcome == "failed" {
			t.Status = TaskFailed
		} else if w, err := u.workspace(ctx, info.WorkspaceID); err == nil && currentBranch(ctx, w.Path) == w.Branch {
			if sha, err := runGit(ctx, w.Path, "rev-parse", "--verify", "HEAD"); err == nil {
				result := strings.TrimSpace(sha)
				if result != t.BaseSHA {
					if _, err := runGit(ctx, w.Path, "merge-base", "--is-ancestor", t.BaseSHA, result); err == nil {
						t.ResultSHA = result
					}
				}
			}
		}
		t.FilesModified = nil
		for _, f := range strings.Split(arg("files"), ",") {
			if f = strings.TrimSpace(f); f != "" {
				t.FilesModified = append(t.FilesModified, f)
			}
		}
		if err := u.saveWorkerTransition(ctx, previousStatus, t, workerResultMessage(t)); err != nil {
			return "", err
		}
		u.promoteReady(ctx, run.ID)
		u.addEvent(Event{Kind: EventWorkerDone, Title: "worker 汇报（" + outcome + "）：" + t.Title, Body: t.Summary, WorkspaceID: info.WorkspaceID, TerminalID: info.ID, RunID: run.ID})
		u.wakeCoordinator(run)
		return "已汇报给协调者。你的任务到此结束。", nil
	case "ask":
		q := arg("question")
		if q == "" {
			return "", apierror.BadRequest(domain, "--question 必填")
		}
		var opts []string
		for _, o := range strings.Split(arg("options"), ",") {
			if o = strings.TrimSpace(o); o != "" {
				opts = append(opts, o)
			}
		}
		human := arg("human") == "true"
		sum := sha256.Sum256([]byte(t.DispatchID + "\x00" + q + "\x00" + strings.Join(opts, "\x00") + "\x00" + strconv.FormatBool(human)))
		id := fmt.Sprintf("msg_%x", sum[:16])
		if prior, ok, err := getDoc[Message](ctx, u.store, kindMessage, id); err != nil {
			return "", err
		} else if ok {
			return "问题已提交（" + prior.ID + "）。", nil
		}
		if t.Status == TaskBlocked {
			return "", apierror.Conflict(domain, "请先等待现有人工决策")
		}
		m := Message{ID: id, RunID: run.ID, From: "task:" + t.ID, To: "coordinator", Type: "question", Subject: q, Body: q, Options: opts, TaskID: t.ID, DispatchID: t.DispatchID, HumanOnly: human, CreatedAt: nowString()}
		if human {
			t.Status, t.UpdatedAt = TaskBlocked, nowString()
		}
		if err := u.saveWorkerTransition(ctx, previousStatus, t, m); err != nil {
			return "", err
		}
		u.addEvent(Event{Kind: EventQuestion, Title: "worker 提问：" + truncate(q, 40), Body: t.Title, WorkspaceID: info.WorkspaceID, TerminalID: info.ID, RunID: run.ID})
		u.wakeCoordinator(run)
		return "问题已提交（" + m.ID + "）。请结束本轮回复，答复会输入到你的终端。", nil
	}
	return "", apierror.BadRequest(domain, "worker 可用命令：report ask check status")
}

// workerAnswers is scoped to the same dispatch as the worker's terminal token.
func (u *Usecase) workerAnswers(ctx context.Context, task Task) (string, error) {
	messages, err := listDocs[Message](ctx, u.store, kindMessage)
	if err != nil {
		return "", err
	}
	var result strings.Builder
	for _, message := range messages {
		if message.Type == "question" && message.TaskID == task.ID && message.DispatchID == task.DispatchID && message.Answer != "" {
			fmt.Fprintf(&result, "[%s] %s\n%s\n", message.ID, message.Subject, message.Answer)
		}
	}
	if result.Len() == 0 {
		return "当前派发还没有答复。", nil
	}
	return result.String(), nil
}

// promoteReady：依赖全部完成的 pending 任务转 ready。
func (u *Usecase) promoteReady(ctx context.Context, runID string) {
	tasks, _ := listDocs[Task](ctx, u.store, kindTask)
	done := map[string]bool{}
	for _, t := range tasks {
		if t.RunID == runID && t.Status == TaskCompleted {
			done[t.ID] = true
		}
	}
	for _, t := range tasks {
		if t.RunID != runID || t.Status != TaskPending {
			continue
		}
		ready := true
		for _, d := range t.Deps {
			ready = ready && done[d]
		}
		if ready {
			t.Status, t.UpdatedAt = TaskReady, nowString()
			_ = putDoc(ctx, u.store, kindTask, t.ID, t)
		}
	}
}

func (u *Usecase) runTask(ctx context.Context, runID, id string) (Task, error) {
	t, ok, err := getDoc[Task](ctx, u.store, kindTask, id)
	if err != nil {
		return Task{}, err
	}
	if !ok || t.RunID != runID {
		return Task{}, apierror.NotFound(domain, "任务不存在："+id)
	}
	return t, nil
}

func (u *Usecase) statusText(ctx context.Context, runID string) (string, error) {
	d, err := u.GetRun(ctx, runID)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "编排 %s（%s）：%s\n", d.Run.ID, d.Run.Status, d.Run.Objective)
	if len(d.Tasks) == 0 {
		b.WriteString("还没有任务。用 fleetctl task-create 创建。\n")
	}
	for _, t := range d.Tasks {
		worker := "-"
		if t.RunnerID != "" {
			worker = t.WorkerAgent + " / " + t.RunnerID
		} else if t.WorkerTerminalID != "" {
			worker = t.WorkerAgent
			if s, ok := u.Session(t.WorkerTerminalID); ok {
				worker += "/" + s.Info().Status
			}
		}
		fmt.Fprintf(&b, "- %s [%s] %s  worker=%s", t.ID, t.Status, t.Title, worker)
		if len(t.Deps) > 0 {
			fmt.Fprintf(&b, " deps=%s", strings.Join(t.Deps, ","))
		}
		if t.Summary != "" {
			fmt.Fprintf(&b, "\n    结果：%s", truncate(t.Summary, 200))
		}
		b.WriteString("\n")
	}
	return b.String(), nil
}

func (u *Usecase) checkInbox(ctx context.Context, runID string, all bool) (string, error) {
	msgs, err := listDocs[Message](ctx, u.store, kindMessage)
	if err != nil {
		return "", err
	}
	sortByCreated(msgs, func(m Message) string { return m.CreatedAt })
	var b strings.Builder
	n := 0
	for _, m := range msgs {
		if m.RunID != runID || m.To != "coordinator" || (m.Read && !all) {
			continue
		}
		answerable := false
		if m.Type == "question" && m.Answer == "" {
			task, exists, err := getDoc[Task](ctx, u.store, kindTask, m.TaskID)
			if err != nil {
				return "", err
			}
			answerable = exists && task.RunID == runID && task.DispatchID == m.DispatchID &&
				(task.Status == TaskDispatched || task.Status == TaskBlocked)
			if !answerable && !all {
				continue
			}
		}
		n++
		fmt.Fprintf(&b, "[%s] %s 来自 %s：%s\n", m.ID, m.Type, m.From, m.Subject)
		if m.Body != "" && m.Body != m.Subject {
			fmt.Fprintf(&b, "  %s\n", strings.ReplaceAll(m.Body, "\n", "\n  "))
		}
		if m.Answer != "" {
			fmt.Fprintf(&b, "  已答复：%s\n", m.Answer)
		} else if m.Type == "question" && !answerable {
			b.WriteString("  此派发已结束，问题保留为历史。\n")
		} else if m.HumanOnly {
			fmt.Fprintf(&b, "  等待人在运行台决定。选项：%s\n", strings.Join(m.Options, " / "))
		} else if len(m.Options) > 0 {
			fmt.Fprintf(&b, "  选项：%s（用 fleetctl answer --message %s --body <答复> 回答）\n", strings.Join(m.Options, " / "), m.ID)
		} else if m.Type == "question" {
			fmt.Fprintf(&b, "  （用 fleetctl answer --message %s --body <答复> 回答）\n", m.ID)
		}
		if !all && m.Type != "question" {
			m.Read = true
			_ = putDoc(ctx, u.store, kindMessage, m.ID, m)
		}
	}
	if n == 0 {
		return "没有新消息。", nil
	}
	return b.String(), nil
}

func truncate(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}
