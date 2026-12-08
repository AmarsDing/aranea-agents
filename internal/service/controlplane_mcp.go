package service

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"aranea-agents/internal/biz/agentbridge"
	"aranea-agents/internal/biz/automation"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/auth"

	tmcp "trpc.group/trpc-go/trpc-mcp-go"
)

type automationIdentityKey struct{}

type automationIdentity struct {
	device    automation.Device
	principal *auth.Auth
}

func (s *ControlPlaneService) mcpHTTP(w http.ResponseWriter, r *http.Request) {
	identity, err := s.authenticateAutomation(r.Context(), r.Header.Get("Authorization"))
	if err != nil {
		w.Header().Set("WWW-Authenticate", `Bearer realm="aranea", error="invalid_token"`)
		writeControlPlaneError(w, apierror.Unauthorized(controlPlaneDomain, "invalid automation token"))
		return
	}
	ctx := context.WithValue(r.Context(), automationIdentityKey{}, identity)
	ctx = auth.NewContext(ctx, identity.principal)
	ctx = workspace.WithContext(ctx, identity.device.WorkspaceID)
	s.mcp.HTTPHandler().ServeHTTP(w, r.WithContext(ctx))
}

func (s *ControlPlaneService) authenticateAutomation(ctx context.Context, authorization string) (automationIdentity, error) {
	if s.devices == nil || s.admins == nil {
		return automationIdentity{}, errAutomationUnauthorized
	}
	token, ok := automationBearerToken(authorization)
	if !ok {
		return automationIdentity{}, errAutomationUnauthorized
	}
	device, err := s.devices.GetActiveByTokenHash(ctx, hashAutomationSecret(token))
	if err != nil {
		return automationIdentity{}, errAutomationUnauthorized
	}
	admin, err := s.admins.GetAdmin(ctx, device.CreatedBy)
	if err != nil || admin == nil || !admin.IsActive() || admin.ForceReset ||
		admin.TokenVersion != device.TokenVersion || admin.WorkspaceID != device.WorkspaceID {
		return automationIdentity{}, errAutomationUnauthorized
	}
	principal := &auth.Auth{UserID: admin.ID, Access: admin.Access, WorkspaceID: device.WorkspaceID,
		Roles: append([]string(nil), admin.Roles...), Clearance: admin.Clearance,
		TokenVersion: admin.TokenVersion, ForceReset: admin.ForceReset}
	return automationIdentity{device: device, principal: principal}, nil
}

func automationBearerToken(authorization string) (string, bool) {
	fields := strings.Fields(authorization)
	if len(fields) != 2 || !strings.EqualFold(fields[0], "Bearer") || len(fields[1]) > 512 {
		return "", false
	}
	return fields[1], true
}

func automationIdentityFromContext(ctx context.Context) (automationIdentity, bool) {
	identity, ok := ctx.Value(automationIdentityKey{}).(automationIdentity)
	return identity, ok
}

func requireAutomationScope(ctx context.Context, scopes ...string) (automationIdentity, error) {
	identity, ok := automationIdentityFromContext(ctx)
	if !ok || identity.principal == nil || !sHasScope(identity.device, scopes...) {
		return automationIdentity{}, apierror.Forbidden(controlPlaneDomain, "automation scope required")
	}
	for _, scope := range scopes {
		if scope != automation.ScopeRead && scope != automation.ScopeWrite && !identity.principal.HasPermission(scope) {
			return automationIdentity{}, apierror.Forbidden(controlPlaneDomain, scope+" required")
		}
	}
	return identity, nil
}

func sHasScope(device automation.Device, scopes ...string) bool {
	have := make(map[string]bool, len(device.Scopes))
	for _, scope := range device.Scopes {
		have[scope] = true
	}
	for _, scope := range scopes {
		if !have[scope] {
			return false
		}
	}
	return true
}

func (s *ControlPlaneService) newMCPServer() *tmcp.Server {
	readOnly := true
	openWorld := true
	annotations := func(read bool) *tmcp.ToolAnnotations {
		destructive := !read
		return &tmcp.ToolAnnotations{ReadOnlyHint: &read, DestructiveHint: &destructive, OpenWorldHint: &openWorld}
	}
	server := tmcp.NewServer("aranea-control-plane", "1.0.0", tmcp.WithServerPath("/mcp"),
		tmcp.WithToolListFilter(func(ctx context.Context, tools []*tmcp.Tool) []*tmcp.Tool {
			identity, ok := automationIdentityFromContext(ctx)
			if !ok {
				return nil
			}
			out := make([]*tmcp.Tool, 0, len(tools))
			for _, tool := range tools {
				if automationToolAllowed(identity, tool.Name) {
					out = append(out, tool)
				}
			}
			return out
		}))

	server.RegisterTool(tmcp.NewTool("thread.get", tmcp.WithDescription("Read a unified thread with executions and approvals"),
		tmcp.WithInputStruct[threadGetInput](), tmcp.WithToolAnnotations(annotations(readOnly))),
		tmcp.NewTypedToolHandler(func(ctx context.Context, _ *tmcp.CallToolRequest, in threadGetInput) (ThreadView, error) {
			if _, err := requireAutomationScope(ctx, automation.ScopeRead); err != nil {
				return ThreadView{}, safeAutomationToolError(err)
			}
			view, err := s.Thread(ctx, in.SessionID, in.ExecutionLimit, in.ApprovalLimit)
			return view, safeAutomationToolError(err)
		}))

	server.RegisterTool(tmcp.NewTool("execution.get", tmcp.WithDescription("Read one execution"),
		tmcp.WithInputStruct[executionGetInput](), tmcp.WithToolAnnotations(annotations(readOnly))),
		tmcp.NewTypedToolHandler(func(ctx context.Context, _ *tmcp.CallToolRequest, in executionGetInput) (ExecutionView, error) {
			if _, err := requireAutomationScope(ctx, automation.ScopeRead); err != nil {
				return ExecutionView{}, safeAutomationToolError(err)
			}
			view, err := s.Execution(ctx, in.ExecutionID)
			return view, safeAutomationToolError(err)
		}))

	server.RegisterTool(tmcp.NewTool("execution.events", tmcp.WithDescription("Read execution events after a sequence cursor"),
		tmcp.WithInputStruct[executionEventsInput](), tmcp.WithToolAnnotations(annotations(readOnly))),
		tmcp.NewTypedToolHandler(func(ctx context.Context, _ *tmcp.CallToolRequest, in executionEventsInput) (executionEventsOutput, error) {
			if _, err := requireAutomationScope(ctx, automation.ScopeRead); err != nil {
				return executionEventsOutput{}, safeAutomationToolError(err)
			}
			events, err := s.ExecutionEvents(ctx, in.ExecutionID, in.AfterSeq, in.Limit)
			return executionEventsOutput{ExecutionID: in.ExecutionID, Events: events}, safeAutomationToolError(err)
		}))

	server.RegisterTool(tmcp.NewTool("approval.list", tmcp.WithDescription("List durable approvals for a thread"),
		tmcp.WithInputStruct[approvalListInput](), tmcp.WithToolAnnotations(annotations(readOnly))),
		tmcp.NewTypedToolHandler(func(ctx context.Context, _ *tmcp.CallToolRequest, in approvalListInput) (approvalListOutput, error) {
			if _, err := requireAutomationScope(ctx, automation.ScopeRead); err != nil {
				return approvalListOutput{}, safeAutomationToolError(err)
			}
			approvals, err := s.ApprovalList(ctx, in.SessionID, in.Limit)
			return approvalListOutput{SessionID: in.SessionID, Approvals: approvals}, safeAutomationToolError(err)
		}))

	server.RegisterTool(tmcp.NewTool("approval.decide", tmcp.WithDescription("Approve or deny one pending execution approval (always is not permitted)"),
		tmcp.WithInputStruct[approvalDecideInput](), tmcp.WithToolAnnotations(annotations(false))),
		tmcp.NewTypedToolHandler(func(ctx context.Context, _ *tmcp.CallToolRequest, in approvalDecideInput) (approvalDecideOutput, error) {
			if _, err := requireAutomationScope(ctx, automation.ScopeWrite, automation.ScopeApprove); err != nil {
				return approvalDecideOutput{}, safeAutomationToolError(err)
			}
			decision := strings.TrimSpace(in.Decision)
			if decision != agentbridge.DecisionApprove && decision != agentbridge.DecisionDeny {
				return approvalDecideOutput{}, safeAutomationToolError(apierror.BadRequest(controlPlaneDomain, "decision must be approve or deny"))
			}
			if err := s.bridge.ConfirmBridgePermission(ctx, strings.TrimSpace(in.TaskID), strings.TrimSpace(in.ApprovalID), decision); err != nil {
				return approvalDecideOutput{}, safeAutomationToolError(err)
			}
			return approvalDecideOutput{ApprovalID: in.ApprovalID, Decision: decision}, nil
		}))

	server.RegisterTool(tmcp.NewTool("task.dispatch", tmcp.WithDescription("Dispatch a coding task in an accessible session (supports non-blocking wait_ms / async to avoid MCP client timeouts)"),
		tmcp.WithInputStruct[taskDispatchInput](), tmcp.WithToolAnnotations(annotations(false))),
		tmcp.NewTypedToolHandler(func(ctx context.Context, _ *tmcp.CallToolRequest, in taskDispatchInput) (taskDispatchOutput, error) {
			if _, err := requireAutomationScope(ctx, automation.ScopeWrite, automation.ScopeDispatch); err != nil {
				return taskDispatchOutput{}, safeAutomationToolError(err)
			}
			if _, err := s.session(ctx, in.SessionID); err != nil {
				return taskDispatchOutput{}, safeAutomationToolError(err)
			}
			result, err := s.bridge.DispatchTaskWithOrigin(ctx, in.SessionID, strings.TrimSpace(in.AgentKey), strings.TrimSpace(in.ProjectQuery), in.Prompt, "mcp")
			if err != nil {
				return taskDispatchOutput{}, safeAutomationToolError(err)
			}
			if result == nil || result.Task == nil {
				return taskDispatchOutput{}, errors.New("operation failed")
			}
			waitMs := clampMCPWaitMs(in.WaitMs, in.Async)
			if waitMs > 0 {
				waited, werr := s.waitExecutionSlice(ctx, result.Task.ID, waitMs)
				if werr != nil {
					return taskDispatchOutput{}, safeAutomationToolError(werr)
				}
				return taskDispatchOutput{
					TaskID:       waited.TaskID,
					Status:       waited.Status,
					StillRunning: waited.StillRunning,
					DurationMs:   waited.DurationMs,
				}, nil
			}
			return taskDispatchOutput{
				TaskID:       result.Task.ID,
				Status:       string(result.Task.Status),
				StillRunning: isExecutionStillRunning(string(result.Task.Status)),
			}, nil
		}))

	server.RegisterTool(tmcp.NewTool("task.wait", tmcp.WithDescription("Wait up to wait_ms (max 150000ms) for a background execution without aborting it on timeout; returns still_running=true if active"),
		tmcp.WithInputStruct[taskWaitInput](), tmcp.WithToolAnnotations(annotations(readOnly))),
		tmcp.NewTypedToolHandler(func(ctx context.Context, _ *tmcp.CallToolRequest, in taskWaitInput) (taskWaitOutput, error) {
			if _, err := requireAutomationScope(ctx, automation.ScopeRead); err != nil {
				return taskWaitOutput{}, safeAutomationToolError(err)
			}
			waitMs := clampMCPWaitMs(in.WaitMs, false)
			out, err := s.waitExecutionSlice(ctx, strings.TrimSpace(in.TaskID), waitMs)
			return out, safeAutomationToolError(err)
		}))

	server.RegisterTool(tmcp.NewTool("task.cancel", tmcp.WithDescription("Cancel a running or awaiting-approval execution"),
		tmcp.WithInputStruct[taskCancelInput](), tmcp.WithToolAnnotations(annotations(false))),
		tmcp.NewTypedToolHandler(func(ctx context.Context, _ *tmcp.CallToolRequest, in taskCancelInput) (taskCancelOutput, error) {
			if _, err := requireAutomationScope(ctx, automation.ScopeWrite, automation.ScopeDispatch); err != nil {
				return taskCancelOutput{}, safeAutomationToolError(err)
			}
			if _, err := s.execution(ctx, in.TaskID); err != nil {
				return taskCancelOutput{}, safeAutomationToolError(err)
			}
			if err := s.bridge.CancelTask(ctx, in.TaskID); err != nil {
				return taskCancelOutput{}, safeAutomationToolError(err)
			}
			return taskCancelOutput{TaskID: in.TaskID, Status: "cancelled"}, nil
		}))
	return server
}

func automationToolAllowed(identity automationIdentity, toolName string) bool {
	switch toolName {
	case "thread.get", "execution.get", "execution.events", "approval.list", "task.wait":
		return sHasScope(identity.device, automation.ScopeRead)
	case "approval.decide":
		return sHasScope(identity.device, automation.ScopeWrite, automation.ScopeApprove) && identity.principal.HasPermission(automation.ScopeApprove)
	case "task.dispatch", "task.cancel":
		return sHasScope(identity.device, automation.ScopeWrite, automation.ScopeDispatch) && identity.principal.HasPermission(automation.ScopeDispatch)
	default:
		return false
	}
}

func safeAutomationToolError(err error) error {
	if err == nil {
		return nil
	}
	if apiErr, ok := apierror.From(err); ok && apiErr.Code != apierror.CodeInternal && apiErr.Code != apierror.CodeUnavailable {
		return errors.New(apiErr.Message)
	}
	return errors.New("operation failed")
}

type threadGetInput struct {
	SessionID      string `json:"session_id" jsonschema:"required,description=Thread session ID"`
	ExecutionLimit int    `json:"execution_limit,omitempty" jsonschema:"description=Max executions (default 100, max 200)"`
	ApprovalLimit  int    `json:"approval_limit,omitempty" jsonschema:"description=Max approvals (default 100, max 200)"`
}

type executionGetInput struct {
	ExecutionID string `json:"execution_id" jsonschema:"required,description=Execution task ID"`
}

type executionEventsInput struct {
	ExecutionID string `json:"execution_id" jsonschema:"required,description=Execution task ID"`
	AfterSeq    int64  `json:"after_seq,omitempty" jsonschema:"description=Return events with seq greater than this cursor"`
	Limit       int    `json:"limit,omitempty" jsonschema:"description=Max events (default 100, max 200)"`
}

type executionEventsOutput struct {
	ExecutionID string                 `json:"execution_id"`
	Events      []ExecutionEventView   `json:"events"`
}

type approvalListInput struct {
	SessionID string `json:"session_id" jsonschema:"required,description=Thread session ID"`
	Limit     int    `json:"limit,omitempty" jsonschema:"description=Max approvals (default 100, max 200)"`
}

type approvalListOutput struct {
	SessionID string         `json:"session_id"`
	Approvals []ApprovalView `json:"approvals"`
}

type approvalDecideInput struct {
	TaskID     string `json:"task_id" jsonschema:"required,description=Execution task ID"`
	ApprovalID string `json:"approval_id" jsonschema:"required,description=Durable approval ID"`
	Decision   string `json:"decision" jsonschema:"required,description=approve or deny"`
}

type approvalDecideOutput struct {
	ApprovalID string `json:"approval_id"`
	Decision   string `json:"decision"`
}

type taskDispatchInput struct {
	SessionID    string `json:"session_id" jsonschema:"required,description=Accessible session ID"`
	AgentKey     string `json:"agent_key" jsonschema:"required,description=Coding agent key"`
	ProjectQuery string `json:"project_query,omitempty" jsonschema:"description=Project name or path disambiguator"`
	Prompt       string `json:"prompt" jsonschema:"required,description=Task prompt"`
	WaitMs       int    `json:"wait_ms,omitempty" jsonschema:"description=Optional per-call wait slice in ms (0..150000); yields still_running=true without aborting"`
	Async        bool   `json:"async,omitempty" jsonschema:"description=Return immediately without waiting"`
}

type taskDispatchOutput struct {
	TaskID       string `json:"task_id"`
	Status       string `json:"status"`
	StillRunning bool   `json:"still_running"`
	DurationMs   int64  `json:"duration_ms,omitempty"`
}

type taskWaitInput struct {
	TaskID string `json:"task_id" jsonschema:"required,description=Execution task ID"`
	WaitMs int    `json:"wait_ms,omitempty" jsonschema:"description=Max wait slice in ms (0..150000, 0 returns status immediately)"`
}

type taskWaitOutput struct {
	TaskID       string `json:"task_id"`
	Status       string `json:"status"`
	StillRunning bool   `json:"still_running"`
	DurationMs   int64  `json:"duration_ms"`
}

const maxMCPWaitSliceMs = 150_000

func clampMCPWaitMs(waitMs int, async bool) int {
	if async || waitMs <= 0 {
		return 0
	}
	if waitMs > maxMCPWaitSliceMs {
		return maxMCPWaitSliceMs
	}
	return waitMs
}

func isExecutionStillRunning(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "pending", "queued", "running", "working", "awaiting_approval", "needs_input":
		return true
	default:
		return false
	}
}

func (s *ControlPlaneService) waitExecutionSlice(ctx context.Context, taskID string, waitMs int) (taskWaitOutput, error) {
	started := time.Now()
	deadline := started.Add(time.Duration(waitMs) * time.Millisecond)
	var timer *time.Timer
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	for {
		view, err := s.Execution(ctx, taskID)
		if err != nil {
			return taskWaitOutput{}, err
		}
		running := isExecutionStillRunning(view.Status)
		if !running || waitMs <= 0 || !time.Now().Before(deadline) {
			return taskWaitOutput{
				TaskID:       taskID,
				Status:       view.Status,
				StillRunning: running,
				DurationMs:   time.Since(started).Milliseconds(),
			}, nil
		}
		sleep := 250 * time.Millisecond
		if rem := time.Until(deadline); rem < sleep {
			sleep = rem
		}
		if timer == nil {
			timer = time.NewTimer(sleep)
		} else {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(sleep)
		}
		select {
		case <-ctx.Done():
			return taskWaitOutput{}, ctx.Err()
		case <-timer.C:
		}
	}
}

type taskCancelInput struct {
	TaskID string `json:"task_id" jsonschema:"required,description=Execution task ID"`
}

type taskCancelOutput struct {
	TaskID string `json:"task_id"`
	Status string `json:"status"`
}
