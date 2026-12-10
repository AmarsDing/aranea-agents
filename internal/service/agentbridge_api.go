package service

import (
	"context"
	"encoding/json"
	nethttp "net/http"
	"strings"

	v1 "aranea-agents/api/kratos/agentbridge/v1"
	"aranea-agents/internal/biz/agentbridge"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/auth"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	kratoshttp "github.com/go-kratos/kratos/v2/transport/http"
	emptypb "google.golang.org/protobuf/types/known/emptypb"
)

// AgentBridgeAPI 是 kratos agentbridge.v1 的 gRPC/HTTP 处理器，
// 包装 AgentBridgeService 做 proto ↔ biz 转换（域名方法与 RPC 签名
// 存在冲突——GetTask/CancelTask/ProbeAgent——故不直接内嵌实现）。
type AgentBridgeAPI struct {
	v1.UnimplementedAgentBridgeServiceServer

	svc *AgentBridgeService
}

// NewAgentBridgeAPI 构造 proto 处理器。
func NewAgentBridgeAPI(svc *AgentBridgeService) *AgentBridgeAPI {
	return &AgentBridgeAPI{svc: svc}
}

// --- agents ---

func (a *AgentBridgeAPI) UpsertAgent(ctx context.Context, req *v1.UpsertAgentRequest) (*v1.CodingAgent, error) {
	if strings.TrimSpace(req.AgentKey) == "" {
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "agent_key is required")
	}
	agent := &agentbridge.CodingAgent{
		Workspace:   agentBridgeCallerWorkspace(ctx),
		AgentKey:    strings.TrimSpace(req.AgentKey),
		DisplayName: req.DisplayName,
		Command:     strings.TrimSpace(req.Command),
		Args:        req.Args,
		Env:         req.Env,
		Enabled:     req.Enabled,
		// 03 P0：extras 透传（省略=保留旧值；capabilities 空数组=清空）
		IconURL:         strings.TrimSpace(req.IconUrl),
		Capabilities:    req.Capabilities,
		DefaultAutonomy: strings.TrimSpace(req.DefaultAutonomy),
	}
	// M4 P3-6：liveness_override JSON 文本透传（省略=保留旧值；"{}"=显式清空回全局默认）。
	if s := strings.TrimSpace(req.LivenessOverrideJson); s != "" {
		var ov map[string]any
		if err := json.Unmarshal([]byte(s), &ov); err != nil {
			return nil, apierror.BadRequest(apierror.DomainAgentBridge, "liveness_override_json is not valid JSON")
		}
		agent.LivenessOverride = ov
	}
	// 列表接口把密钥类 env 掩码成 "***" 返回；前端编辑或启停时会原样回传。
	// 落库是整体覆盖 env，所以这里把仍是掩码的值换回库里的旧值，否则一次启停就把真实密钥写成 "***"。
	if err := a.restoreMaskedEnv(ctx, agent); err != nil {
		return nil, err
	}
	// E9/M4 §B: known keys（codebuddy/workbuddy 归一 / claude_code / codex / deepseek / grok）
	// fill argv when omitted.
	agentbridge.ApplyDefaultLaunch(agent)
	if strings.TrimSpace(agent.Command) == "" {
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "command is required")
	}
	if agent.DisplayName == "" {
		agent.DisplayName = agent.AgentKey
	}
	if err := a.svc.UpsertAgent(ctx, agent); err != nil {
		return nil, err
	}
	stored, err := a.svc.agents.GetByKey(ctx, agentBridgeCallerWorkspace(ctx), agent.AgentKey)
	if err != nil {
		return nil, err
	}
	return agentToProto(stored), nil
}

func (a *AgentBridgeAPI) ListAgents(ctx context.Context, _ *emptypb.Empty) (*v1.ListAgentsResponse, error) {
	agents, err := a.svc.ListAgents(ctx, agentBridgeCallerWorkspace(ctx))
	if err != nil {
		return nil, err
	}
	out := &v1.ListAgentsResponse{Items: make([]*v1.CodingAgent, 0, len(agents))}
	for _, agent := range agents {
		out.Items = append(out.Items, agentToProto(agent))
	}
	return out, nil
}

func (a *AgentBridgeAPI) ProbeAgent(ctx context.Context, req *v1.ProbeAgentRequest) (*v1.ProbeAgentResponse, error) {
	if strings.TrimSpace(req.AgentKey) == "" {
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "agent_key is required")
	}
	if err := a.svc.ProbeAgent(ctx, agentBridgeCallerWorkspace(ctx), req.AgentKey); err != nil {
		return nil, err
	}
	stored, err := a.svc.agents.GetByKey(ctx, agentBridgeCallerWorkspace(ctx), req.AgentKey)
	if err != nil {
		return nil, err
	}
	return &v1.ProbeAgentResponse{Ok: stored.LastProbeOK, Error: stored.LastProbeError}, nil
}

// --- projects ---

func (a *AgentBridgeAPI) UpsertProject(ctx context.Context, req *v1.UpsertProjectRequest) (*v1.CodingProject, error) {
	if strings.TrimSpace(req.Name) == "" {
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "name is required")
	}
	if strings.TrimSpace(req.Path) == "" {
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "path is required")
	}
	p := &agentbridge.CodingProject{
		Workspace:   agentBridgeCallerWorkspace(ctx),
		Name:        strings.TrimSpace(req.Name),
		Path:        strings.TrimSpace(req.Path),
		Description: req.Description,
	}
	if err := a.svc.UpsertProject(ctx, p); err != nil {
		return nil, err
	}
	stored, err := a.svc.projects.GetByName(ctx, agentBridgeCallerWorkspace(ctx), p.Name)
	if err != nil {
		return nil, err
	}
	return projectToProto(stored), nil
}

func (a *AgentBridgeAPI) ListProjects(ctx context.Context, _ *emptypb.Empty) (*v1.ListProjectsResponse, error) {
	projects, err := a.svc.ListProjects(ctx, agentBridgeCallerWorkspace(ctx))
	if err != nil {
		return nil, err
	}
	out := &v1.ListProjectsResponse{Items: make([]*v1.CodingProject, 0, len(projects))}
	for _, p := range projects {
		out.Items = append(out.Items, projectToProto(p))
	}
	return out, nil
}

func (a *AgentBridgeAPI) DeleteProject(ctx context.Context, req *v1.DeleteProjectRequest) (*emptypb.Empty, error) {
	if strings.TrimSpace(req.Id) == "" {
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "id is required")
	}
	workspaceID := agentBridgeCallerWorkspace(ctx)
	projects, err := a.svc.ListProjects(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	found := false
	for _, project := range projects {
		if project.ID == req.Id {
			found = true
			break
		}
	}
	if !found {
		return nil, apierror.NotFound(apierror.DomainAgentBridge, "coding project not found")
	}
	if err := a.svc.DeleteProject(ctx, req.Id); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// --- tasks ---

func (a *AgentBridgeAPI) ListTasks(ctx context.Context, req *v1.ListTasksRequest) (*v1.ListTasksResponse, error) {
	ctx = withAgentBridgeWorkspace(ctx)
	// 03 P0：session_id 空=跨会话看板视图（按创建时间倒序，可按 agent_key 过滤）。
	if strings.TrimSpace(req.SessionId) == "" {
		tasks, err := a.svc.ListRecentTasks(ctx, int(req.Limit), strings.TrimSpace(req.AgentKey))
		if err != nil {
			return nil, err
		}
		out := &v1.ListTasksResponse{Items: make([]*v1.CodingTask, 0, len(tasks))}
		for _, t := range tasks {
			out.Items = append(out.Items, a.taskWithCheckout(ctx, t))
		}
		return out, nil
	}
	tasks, err := a.svc.ListSessionTasks(ctx, req.SessionId, int(req.Limit))
	if err != nil {
		return nil, err
	}
	out := &v1.ListTasksResponse{Items: make([]*v1.CodingTask, 0, len(tasks))}
	for _, t := range tasks {
		out.Items = append(out.Items, a.taskWithCheckout(ctx, t))
	}
	return out, nil
}

func (a *AgentBridgeAPI) GetTask(ctx context.Context, req *v1.GetTaskRequest) (*v1.CodingTask, error) {
	ctx = withAgentBridgeWorkspace(ctx)
	if strings.TrimSpace(req.Id) == "" {
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "id is required")
	}
	t, err := a.svc.GetTask(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	out := a.taskWithCheckout(ctx, t)
	if fl := fleetBridge.Load(); fl != nil && out.WorktreeId != "" && t.Status == agentbridge.StatusDone {
		out.EvidenceId, _ = fl.CommittedCodingEvidence(ctx, t.ID, t.ProjectID)
		if progress, err := fl.CodingReviewProgress(ctx, t.ID, t.ProjectID); err == nil {
			if t.ReviewStatus == "approved" && out.EvidenceId != "" && out.EvidenceId == t.ReviewedEvidenceID && progress.OpenNotes == 0 {
				progress.Stage = ""
			}
			out.ReviewProgress = &v1.CodingReviewProgress{Stage: progress.Stage, OpenNotes: int32(progress.OpenNotes), Agent: progress.Agent, RequestedAt: progress.RequestedAt}
		} else {
			out.ReviewProgress = &v1.CodingReviewProgress{Stage: "unavailable"}
		}
		if principal, ok := auth.FromContext(ctx); ok && principal != nil && principal.HasPermission("coding.manage") &&
			(t.ReviewStatus == "approved" || t.ReviewStatus == "rework") && t.ReviewedEvidenceID != "" {
			repository, receipt := fl.CodingDraftPRInfo(ctx, principal.EffectiveWorkspaceID(), t.ID, t.ProjectID, t.ReviewedEvidenceID)
			if receipt != "" || (t.ReviewStatus == "approved" && out.EvidenceId == t.ReviewedEvidenceID && out.GetReviewProgress().GetStage() == "") {
				out.DraftPullRequestRepository, out.DraftPullRequestUrl = repository, receipt
			}
		}
	}
	if t.Status == agentbridge.StatusAwaitingApproval {
		out.PendingApprovalId, err = a.svc.PendingApprovalID(ctx, t.ID)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// DeleteTaskHTTP 提供 DELETE /v1/agentbridge/tasks/{id}，用于会话中心清理编码任务记录。
func (a *AgentBridgeAPI) DeleteTaskHTTP() kratoshttp.HandlerFunc {
	return func(ctx kratoshttp.Context) error {
		w := ctx.Response()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		reqCtx := ctx.Request().Context()
		principal, ok := auth.FromContext(reqCtx)
		if !ok || principal == nil {
			w.WriteHeader(nethttp.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 401, "reason": "UNAUTHORIZED", "message": "authentication required"})
			return nil
		}
		if !principal.HasAdminAccess() && !principal.HasPermission("coding.dispatch") && !principal.HasPermission("coding.manage") {
			w.WriteHeader(nethttp.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 403, "reason": "AUTH_FORBIDDEN", "message": "permission denied"})
			return nil
		}
		taskID := strings.TrimSpace(ctx.Vars().Get("id"))
		if taskID == "" {
			w.WriteHeader(nethttp.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 400, "reason": "BAD_REQUEST", "message": "id is required"})
			return nil
		}
		if err := a.svc.DeleteTask(reqCtx, principal.EffectiveWorkspaceID(), taskID); err != nil {
			if apierror.IsCode(err, apierror.CodeNotFound) {
				w.WriteHeader(nethttp.StatusNotFound)
			} else {
				w.WriteHeader(nethttp.StatusInternalServerError)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"message": err.Error()})
			return nil
		}
		w.WriteHeader(nethttp.StatusOK)
		return json.NewEncoder(w).Encode(map[string]any{"ok": true})
	}
}

// ConfirmTaskPermission 对话里的确认卡：和审批中心、聊天确认卡走同一个 ConfirmBridgePermission。
func (a *AgentBridgeAPI) ConfirmTaskPermission(ctx context.Context, req *v1.ConfirmTaskPermissionRequest) (*v1.CodingTask, error) {
	ctx = withAgentBridgeWorkspace(ctx)
	if strings.TrimSpace(req.Id) == "" || strings.TrimSpace(req.ApprovalId) == "" {
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "id and approval_id are required")
	}
	// 先确认任务存在且可见，再解除挂起的确认
	if _, err := a.svc.GetTask(ctx, req.Id); err != nil {
		return nil, err
	}
	if err := a.svc.ConfirmBridgePermission(ctx, req.Id, req.ApprovalId, req.Decision); err != nil {
		return nil, err
	}
	t, err := a.svc.GetTask(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return a.taskToProto(t), nil
}

func (a *AgentBridgeAPI) CancelTask(ctx context.Context, req *v1.CancelTaskRequest) (*v1.CodingTask, error) {
	ctx = withAgentBridgeWorkspace(ctx)
	if strings.TrimSpace(req.Id) == "" {
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "id is required")
	}
	if _, err := a.svc.GetTask(ctx, req.Id); err != nil {
		return nil, err
	}
	if err := a.svc.CancelTask(ctx, req.Id); err != nil {
		return nil, err
	}
	t, err := a.svc.GetTask(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return a.taskToProto(t), nil
}

// DispatchTask 03 P0：工作台表单直发（不经 LLM）。agent_key 空=自动路由；
// 项目名歧义时不落任务、返回 candidates 由前端消歧重发。
func (a *AgentBridgeAPI) DispatchTask(ctx context.Context, req *v1.DispatchTaskRequest) (*v1.DispatchTaskResponse, error) {
	ctx = withAgentBridgeWorkspace(ctx)
	if strings.TrimSpace(req.ProjectQuery) == "" {
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "project_query is required")
	}
	if strings.TrimSpace(req.Prompt) == "" {
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "prompt is required")
	}
	origin := strings.TrimSpace(req.Origin)
	if origin == "" {
		origin = "workbench"
	}
	input := agentbridge.DispatchInput{SessionID: req.SessionId, AgentKey: strings.TrimSpace(req.AgentKey), AutoRouteAgent: a.svc.RouteAgent, ProjectQuery: req.ProjectQuery,
		Prompt: req.Prompt, Origin: origin, RequestID: strings.TrimSpace(req.GetRequestId()), OfficeTaskID: strings.TrimSpace(req.GetOfficeTaskId()),
		TaskChoice: agentbridge.TaskChoice{
			WorkspaceMode: strings.TrimSpace(req.GetWorkspaceMode()), Permission: strings.TrimSpace(req.GetPermission()),
			Model: strings.TrimSpace(req.GetModel()), Effort: strings.TrimSpace(req.GetEffort()),
		}}
	if err := a.svc.checkTaskChoice(ctx, input.AgentKey, input.TaskChoice); err != nil {
		return nil, err
	}
	if input.OfficeTaskID != "" && input.RequestID == "" {
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "office_task_id requires request_id")
	}
	if input.RequestID != "" {
		actor, _, err := officeSubject(ctx)
		if err != nil {
			return nil, err
		}
		input.RequestActor = actor
	}
	res, err := a.svc.dispatchCodingInput(ctx, input)
	if err != nil {
		return nil, err
	}
	if res != nil && res.Task != nil && res.Task.ID != "" {
		if actor, _, err := officeSubject(ctx); err == nil && actor != "" {
			rememberCodingTaskOwner(res.Task.ID, actor)
		}
	}
	out := &v1.DispatchTaskResponse{}
	if len(res.Candidates) > 0 {
		out.Candidates = make([]*v1.ProjectCandidate, 0, len(res.Candidates))
		for _, c := range res.Candidates {
			out.Candidates = append(out.Candidates, &v1.ProjectCandidate{
				Id: c.ID, Name: c.Name, Path: c.Path, Description: c.Description,
			})
		}
		return out, nil
	}
	out.Task = a.taskToProto(res.Task)
	out.RouteReason = res.RouteReason
	return out, nil
}

// ListTaskEvents 03 P0 ④：任务步骤事件增量拉取（after_seq 回放游标）。
func (a *AgentBridgeAPI) ListTaskEvents(ctx context.Context, req *v1.ListTaskEventsRequest) (*v1.ListTaskEventsResponse, error) {
	ctx = withAgentBridgeWorkspace(ctx)
	if strings.TrimSpace(req.TaskId) == "" {
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "task_id is required")
	}
	if _, err := a.svc.GetTask(ctx, req.TaskId); err != nil {
		return nil, err
	}
	events, err := a.svc.ListTaskEvents(ctx, req.TaskId, req.AfterSeq, int(req.Limit))
	if err != nil {
		return nil, err
	}
	out := &v1.ListTaskEventsResponse{Items: make([]*v1.CodingTaskEvent, 0, len(events))}
	for _, ev := range events {
		out.Items = append(out.Items, &v1.CodingTaskEvent{
			Id:        ev.ID,
			TaskId:    ev.TaskID,
			Seq:       ev.Seq,
			Kind:      ev.Kind,
			Title:     ev.Title,
			Text:      ev.Text,
			CreatedAt: ev.CreatedAt,
		})
	}
	return out, nil
}

// ReviewTask 03 P0：验收三动作（approve/reject/archive）。
func (a *AgentBridgeAPI) ReviewTask(ctx context.Context, req *v1.ReviewTaskRequest) (*v1.CodingTask, error) {
	ctx = withAgentBridgeWorkspace(ctx)
	if strings.TrimSpace(req.Id) == "" {
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "id is required")
	}
	if strings.TrimSpace(req.Action) == "" {
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "action is required")
	}
	if _, err := a.svc.GetTask(ctx, req.Id); err != nil {
		return nil, err
	}
	t, err := a.svc.ReviewTaskWithEvidence(ctx, req.Id, req.Action, req.Comment, req.EvidenceId)
	if err != nil {
		return nil, err
	}
	return a.taskToProto(t), nil
}

func (a *AgentBridgeAPI) CreateDraftPullRequest(ctx context.Context, req *v1.CreateDraftPullRequestRequest) (*v1.DraftPullRequest, error) {
	principal, ok := auth.FromContext(ctx)
	if !ok || principal == nil || !principal.HasPermission("coding.manage") {
		return nil, apierror.Forbidden(apierror.DomainAgentBridge, "coding.manage permission required")
	}
	id, evidence := strings.TrimSpace(req.GetId()), strings.TrimSpace(req.GetEvidenceId())
	if id == "" || evidence == "" {
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "task id and evidence id are required")
	}
	unlock := a.svc.reviewLocks.Lock(id)
	defer unlock()
	task, err := a.svc.GetTask(ctx, id)
	if err != nil {
		return nil, err
	}
	if task.Status != agentbridge.StatusDone || task.ReviewStatus != "approved" || task.ReviewedEvidenceID != evidence {
		return nil, apierror.Conflict(apierror.DomainAgentBridge, "task needs approval for the requested evidence")
	}
	fleet := fleetBridge.Load()
	if fleet == nil {
		return nil, apierror.FailedPrecondition(apierror.DomainAgentBridge, "Fleet delivery is not configured")
	}
	receipt, err := fleet.CreateCodingDraftPR(withAgentBridgeWorkspace(ctx), principal.EffectiveWorkspaceID(), task.ID,
		task.ProjectID, evidence, req.GetTitle(), req.GetBody())
	if err != nil {
		return nil, err
	}
	return &v1.DraftPullRequest{Repository: receipt.Repository, Number: receipt.Number, Url: receipt.URL,
		HeadSha: receipt.HeadSHA, BaseSha: receipt.BaseSHA, State: receipt.State}, nil
}

func (a *AgentBridgeAPI) GetDraftPullRequestStatus(ctx context.Context, req *v1.GetTaskRequest) (*v1.DraftPullRequestStatus, error) {
	principal, ok := auth.FromContext(ctx)
	if !ok || principal == nil || !principal.HasPermission("coding.manage") {
		return nil, apierror.Forbidden(apierror.DomainAgentBridge, "coding.manage permission required")
	}
	ctx = withAgentBridgeWorkspace(ctx)
	task, err := a.svc.GetTask(ctx, strings.TrimSpace(req.GetId()))
	if err != nil {
		return nil, err
	}
	if (task.ReviewStatus != "approved" && task.ReviewStatus != "rework") || task.ReviewedEvidenceID == "" {
		return nil, apierror.NotFound(apierror.DomainAgentBridge, "no GitHub delivery for this task")
	}
	fl := fleetBridge.Load()
	if fl == nil {
		return nil, apierror.FailedPrecondition(apierror.DomainAgentBridge, "Fleet delivery is not configured")
	}
	status, err := fl.CodingDraftPRStatus(ctx, principal.EffectiveWorkspaceID(), task.ID, task.ProjectID, task.ReviewedEvidenceID)
	if err != nil {
		return nil, err
	}
	return &v1.DraftPullRequestStatus{State: status.State, ChecksState: status.Checks,
		FailingChecks: status.FailingChecks, TotalChecks: int32(status.TotalChecks)}, nil
}

func (a *AgentBridgeAPI) ResumeCodingSession(ctx context.Context, req *v1.ResumeCodingSessionRequest) (*v1.CodingTask, error) {
	principal, ok := auth.FromContext(ctx)
	if !ok || principal == nil || !principal.HasPermission("coding.manage") {
		return nil, apierror.Forbidden(apierror.DomainAgentBridge, "coding.manage permission required")
	}
	id, continuation := strings.TrimSpace(req.GetId()), strings.TrimSpace(req.GetContinuation())
	if id == "" || continuation == "" || len(continuation) > 16000 {
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "task id and continuation are required")
	}
	ctx = withAgentBridgeWorkspace(ctx)
	if err := a.svc.resumeCodingSession(ctx, id, continuation); err != nil {
		return nil, err
	}
	return a.GetTask(ctx, &v1.GetTaskRequest{Id: id})
}

// --- converters ---

// sensitiveEnvMark S1（M4 P0-1，AC-11）：API 响应中密钥形态 env 值一律掩码，
// 落库值不受影响。非敏感键（PATH 等）保留原值便于管理页展示。
func maskAgentEnv(env map[string]string) map[string]string {
	if len(env) == 0 {
		return env
	}
	out := make(map[string]string, len(env))
	for k, v := range env {
		if isSensitiveEnvKey(k) {
			out[k] = "***"
		} else {
			out[k] = v
		}
	}
	return out
}

// DeleteAgent 删除一条编码工具登记。跑过任务的工具不删（任务历史要能对上工具），只能停用。
func (a *AgentBridgeAPI) DeleteAgent(ctx context.Context, req *v1.DeleteAgentRequest) (*emptypb.Empty, error) {
	key := strings.TrimSpace(req.GetAgentKey())
	if key == "" {
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "agent_key is required")
	}
	if _, err := a.svc.agents.GetByKey(ctx, agentBridgeCallerWorkspace(ctx), key); err != nil {
		return nil, err
	}
	tasks, err := a.svc.ListRecentTasks(ctx, 1, key)
	if err != nil {
		return nil, err
	}
	if len(tasks) > 0 {
		return nil, apierror.Conflict(apierror.DomainAgentBridge, "这个编码工具已经有任务记录，删除会让历史任务对不上工具；请改为停用")
	}
	if err := a.svc.agents.Delete(ctx, agentBridgeCallerWorkspace(ctx), key); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// maskedEnvValue 是 maskAgentEnv 给密钥类 env 的占位值。
const maskedEnvValue = "***"

// restoreMaskedEnv 把入参里仍是掩码占位的密钥值换回库里的旧值；库里没有这个键时丢掉该键
// （不能把 "***" 当真实值写进去）。没有掩码值时不读库。
func (a *AgentBridgeAPI) restoreMaskedEnv(ctx context.Context, agent *agentbridge.CodingAgent) error {
	hasMask := false
	for k, v := range agent.Env {
		if v == maskedEnvValue && isSensitiveEnvKey(k) {
			hasMask = true
			break
		}
	}
	if !hasMask {
		return nil
	}
	var stored map[string]string
	if old, err := a.svc.agents.GetByKey(ctx, agent.Workspace, agent.AgentKey); err == nil && old != nil {
		stored = old.Env
	} else if err != nil && !kerrors.IsNotFound(err) {
		return err
	}
	env := make(map[string]string, len(agent.Env))
	for k, v := range agent.Env {
		if v == maskedEnvValue && isSensitiveEnvKey(k) {
			if prev, ok := stored[k]; ok {
				env[k] = prev
			}
			continue
		}
		env[k] = v
	}
	agent.Env = env
	return nil
}

// isSensitiveEnvKey 判定密钥形态键：KEY/TOKEN/SECRET/PASSWORD/CREDENTIAL（大小写不敏感）。
func isSensitiveEnvKey(key string) bool {
	up := strings.ToUpper(key)
	for _, tok := range []string{"KEY", "TOKEN", "SECRET", "PASSWORD", "CREDENTIAL"} {
		if strings.Contains(up, tok) {
			return true
		}
	}
	return false
}

func agentToProto(agent *agentbridge.CodingAgent) *v1.CodingAgent {
	return &v1.CodingAgent{
		Id:             agent.ID,
		AgentKey:       agent.AgentKey,
		DisplayName:    agent.DisplayName,
		Command:        agent.Command,
		Args:           agent.Args,
		Env:            maskAgentEnv(agent.Env),
		Enabled:        agent.Enabled,
		LastProbeOk:    agent.LastProbeOK,
		LastProbeError: agent.LastProbeError,
		CreatedAt:      agent.CreatedAt,
		UpdatedAt:      agent.UpdatedAt,
		// M4 P3-6：liveness_override 透传（空=未配置，全局默认生效）
		LivenessOverrideJson: marshalLivenessOverride(agent.LivenessOverride),
		// 03 P0：注册表驱动前端渲染
		IconUrl:         agent.IconURL,
		Capabilities:    agent.Capabilities,
		DefaultAutonomy: agent.DefaultAutonomy,
	}
}

// marshalLivenessOverride 序列化阈值为 JSON 文本；未配置/空表回落空串。
func marshalLivenessOverride(ov map[string]any) string {
	if len(ov) == 0 {
		return ""
	}
	data, err := json.Marshal(ov)
	if err != nil {
		return ""
	}
	return string(data)
}

func projectToProto(p *agentbridge.CodingProject) *v1.CodingProject {
	return &v1.CodingProject{
		Id:          p.ID,
		Name:        p.Name,
		Path:        p.Path,
		Description: p.Description,
		CreatedAt:   p.CreatedAt,
		UpdatedAt:   p.UpdatedAt,
	}
}

func (a *AgentBridgeAPI) taskToProto(t *agentbridge.CodingTask) *v1.CodingTask {
	t = redactCodingTask(t)
	agentKey, projectName := a.svc.resolveNames(t.Workspace, t.AgentID, t.ProjectID)
	return &v1.CodingTask{
		Id:            t.ID,
		SessionId:     t.SessionID,
		AgentKey:      agentKey,
		ProjectName:   projectName,
		Prompt:        t.Prompt,
		Status:        string(t.Status),
		Summary:       t.Summary,
		Error:         t.Error,
		ProgressCount: int32(t.ProgressCount),
		CreatedAt:     t.CreatedAt,
		CompletedAt:   t.CompletedAt,
		// M4：活跃性徽标数据源（设计 §B/§F）
		ChildPid:      int32(t.ChildPID),
		LastActiveAt:  t.LastActiveAt,
		LastExcerpt:   t.LastExcerpt,
		HeartbeatMiss: int32(t.HeartbeatMiss),
		LivenessState: t.LivenessState,
		// 03 P0：发起来源与验收
		Origin:             t.Origin,
		ReviewStatus:       t.ReviewStatus,
		ReviewComment:      t.ReviewComment,
		ReviewedAt:         t.ReviewedAt,
		ReviewedEvidenceId: t.ReviewedEvidenceID,
	}
}

func (a *AgentBridgeAPI) taskWithCheckout(ctx context.Context, t *agentbridge.CodingTask) *v1.CodingTask {
	out := a.taskToProto(t)
	if principal, ok := auth.FromContext(ctx); ok && principal != nil && principal.HasPermission("coding.manage") {
		out.SessionResumeAvailable = agentbridge.SessionCanResume(t)
	}
	if fl := fleetBridge.Load(); fl != nil {
		if w, err := fl.CodingWorkspace(ctx, t.ID, t.ProjectID); err == nil {
			out.WorktreeId, out.BaseSha, out.WorktreeBranch = w.ID, w.BaseSHA, w.Branch
		}
		if lin, ok, err := fl.CodingLineageOf(ctx, t.ID); err == nil && ok {
			out.ContinuedFromTaskId, out.ContinueKind = lin.FromTaskID, lin.Kind
		}
	}
	return out
}

// --- interface guards ---

var _ v1.AgentBridgeServiceServer = (*AgentBridgeAPI)(nil)
