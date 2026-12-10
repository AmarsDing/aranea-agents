package service

import (
	"context"
	"strings"
	"time"

	v1 "aranea-agents/api/kratos/agentbridge/v1"
	"aranea-agents/internal/biz/agentbridge"
	"aranea-agents/pkg/apierror"

	"google.golang.org/protobuf/types/known/emptypb"
)

// 可派对象、派单预览、确认卡改选、检查点、接着做（agentbridge.v1 新增 RPC）。

func dispatchTargetToProto(t DispatchTarget) *v1.DispatchTarget {
	return &v1.DispatchTarget{
		AgentKey: t.AgentKey, DisplayName: t.DisplayName, Enabled: t.Enabled, Readiness: t.Readiness,
		Quota: t.Quota, QuotaUsedPct: t.QuotaUsed, QuotaWindow: t.QuotaWindow, Structured: t.Structured,
		ActiveTasks: int32(t.Active), PermissionMode: t.PermissionMode, Model: t.Model,
		PermissionModes: t.PermissionModes, Effort: t.Effort, PresetId: t.PresetID,
	}
}

func codingProjectsToProto(items []*agentbridge.CodingProject) []*v1.CodingProject {
	out := make([]*v1.CodingProject, 0, len(items))
	for _, p := range items {
		if p != nil {
			out = append(out, projectToProto(p))
		}
	}
	return out
}

// ListDispatchTargets 返回可派的编码工具与项目，附系统推荐。
func (a *AgentBridgeAPI) ListDispatchTargets(ctx context.Context, _ *emptypb.Empty) (*v1.ListDispatchTargetsResponse, error) {
	v, err := a.svc.ListDispatchTargets(ctx)
	if err != nil {
		return nil, err
	}
	out := &v1.ListDispatchTargetsResponse{
		Projects:            codingProjectsToProto(v.Projects),
		RecommendedAgentKey: v.Recommended.AgentKey,
		RecommendReason:     v.Recommended.Reason,
		RouteError:          v.RouteError,
	}
	for _, t := range v.Agents {
		out.Agents = append(out.Agents, dispatchTargetToProto(t))
	}
	return out, nil
}

// PreviewDispatch 预览一次派单会交给谁、为什么、在哪做。
func (a *AgentBridgeAPI) PreviewDispatch(ctx context.Context, req *v1.PreviewDispatchRequest) (*v1.PreviewDispatchResponse, error) {
	p, err := a.svc.PreviewDispatch(ctx, req.GetAgentKey(), req.GetProjectQuery())
	if err != nil {
		return nil, err
	}
	out := &v1.PreviewDispatchResponse{
		Reason: p.Reason, AutoRouted: p.AutoRouted, WorkspaceMode: p.WorkspaceMode, Problem: p.Problem,
		Projects: codingProjectsToProto(p.Projects),
	}
	if p.Agent != nil {
		out.Agent = dispatchTargetToProto(*p.Agent)
	}
	if p.Project != nil {
		out.Project = projectToProto(p.Project)
	}
	for _, c := range p.Candidates {
		out.Candidates = append(out.Candidates, &v1.ProjectCandidate{Id: c.ID, Name: c.Name, Path: c.Path, Description: c.Description})
	}
	for _, t := range p.Targets {
		out.Agents = append(out.Agents, dispatchTargetToProto(t))
	}
	return out, nil
}

// SetDispatchChoice 记下用户在精灵派单确认卡上的改选。会话须属于调用方。
func (a *AgentBridgeAPI) SetDispatchChoice(ctx context.Context, req *v1.SetDispatchChoiceRequest) (*emptypb.Empty, error) {
	userID, _, err := officeSubject(ctx)
	if err != nil {
		return nil, err
	}
	if tool := codingOfficeTool.Load(); tool != nil {
		owner, _, err := tool.resolveOwner(ctx, req.GetSessionId())
		if err != nil {
			return nil, err
		}
		if owner != userID {
			return nil, apierror.NotFound(apierror.DomainAgentBridge, "session not found")
		}
	}
	if err := a.svc.SetDispatchChoice(ctx, req.GetSessionId(), req.GetToolCallId(), DispatchChoice{
		AgentKey: req.GetAgentKey(), Project: req.GetProject(), WorkspaceMode: req.GetWorkspaceMode(), Permission: req.GetPermission(),
	}); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// ListTaskCheckpoints 列出任务隔离工作树的检查点。
func (a *AgentBridgeAPI) ListTaskCheckpoints(ctx context.Context, req *v1.GetTaskRequest) (*v1.ListTaskCheckpointsResponse, error) {
	ctx = withAgentBridgeWorkspace(ctx)
	if strings.TrimSpace(req.GetId()) == "" {
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "id is required")
	}
	items, err := a.svc.ListTaskCheckpoints(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	out := &v1.ListTaskCheckpointsResponse{Items: make([]*v1.CodingCheckpoint, 0, len(items))}
	for _, cp := range items {
		out.Items = append(out.Items, &v1.CodingCheckpoint{
			Ref: cp.Ref, Sha: cp.SHA, Seq: int32(cp.Seq), Kind: cp.Kind, Label: cp.Label, CreatedAt: cp.CreatedAt,
			FilesChanged: int32(cp.FilesChanged), Insertions: int32(cp.Insertions), Deletions: int32(cp.Deletions),
		})
	}
	return out, nil
}

// ContinueTask 在已结束的任务上接着做：同工具继续 / 换工具接手 / 从检查点重来。
func (a *AgentBridgeAPI) ContinueTask(ctx context.Context, req *v1.ContinueTaskRequest) (*v1.DispatchTaskResponse, error) {
	ctx = withAgentBridgeWorkspace(ctx)
	if strings.TrimSpace(req.GetId()) == "" {
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "id is required")
	}
	in := ContinueInput{
		TaskID: req.GetId(), Mode: req.GetMode(), AgentKey: req.GetAgentKey(), Prompt: req.GetPrompt(),
		Checkpoint: req.GetCheckpoint(), RequestID: strings.TrimSpace(req.GetRequestId()),
	}
	if in.RequestID != "" {
		actor, _, err := officeSubject(ctx)
		if err != nil {
			return nil, err
		}
		in.Actor = actor
	}
	res, err := a.svc.ContinueTask(ctx, in)
	if err != nil {
		return nil, err
	}
	if res != nil && res.Task != nil && res.Task.ID != "" {
		if actor, _, err := officeSubject(ctx); err == nil && actor != "" {
			rememberCodingTaskOwner(res.Task.ID, actor)
		}
	}
	out := &v1.DispatchTaskResponse{RouteReason: res.RouteReason}
	for _, c := range res.Candidates {
		out.Candidates = append(out.Candidates, &v1.ProjectCandidate{Id: c.ID, Name: c.Name, Path: c.Path, Description: c.Description})
	}
	if res.Task != nil {
		out.Task = a.taskToProto(res.Task)
	}
	return out, nil
}

// ListLocalSessions 列出本机最近的 Claude Code / Codex 会话。
func (a *AgentBridgeAPI) ListLocalSessions(ctx context.Context, _ *emptypb.Empty) (*v1.ListLocalSessionsResponse, error) {
	items, err := a.svc.ListLocalSessions(ctx)
	if err != nil {
		return nil, err
	}
	out := &v1.ListLocalSessionsResponse{Items: make([]*v1.LocalSession, 0, len(items))}
	for _, it := range items {
		out.Items = append(out.Items, &v1.LocalSession{
			Tool: it.Tool, NativeId: it.NativeID, Title: it.Title, Cwd: it.CWD, Turns: int32(it.Turns),
			UpdatedAt: it.UpdatedAt.UTC().Format(time.RFC3339), ProjectName: it.ProjectName,
		})
	}
	return out, nil
}

// ContinueLocalSession 把本机一段会话交给编码工具接着做。
func (a *AgentBridgeAPI) ContinueLocalSession(ctx context.Context, req *v1.ContinueLocalSessionRequest) (*v1.DispatchTaskResponse, error) {
	in := LocalContinueInput{
		Tool: req.GetTool(), NativeID: req.GetNativeId(), AgentKey: req.GetAgentKey(), Prompt: req.GetPrompt(),
		WorkspaceMode: req.GetWorkspaceMode(), Permission: req.GetPermission(), RequestID: strings.TrimSpace(req.GetRequestId()),
	}
	if in.RequestID != "" {
		actor, _, err := officeSubject(ctx)
		if err != nil {
			return nil, err
		}
		in.Actor = actor
	}
	res, err := a.svc.ContinueLocalSession(ctx, in)
	if err != nil {
		return nil, err
	}
	out := &v1.DispatchTaskResponse{RouteReason: res.RouteReason}
	if res.Task != nil {
		out.Task = a.taskToProto(res.Task)
	}
	return out, nil
}
