package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/agentbridge"
	"aranea-agents/internal/biz/automation"
	"aranea-agents/internal/biz/session"
	"aranea-agents/internal/tools/preview"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/auth"
	loggateway "aranea-agents/pkg/loggateway"

	tmcp "trpc.group/trpc-go/trpc-mcp-go"
)

const (
	controlPlaneDomain      = "CONTROL_PLANE"
	controlPlaneTokenTTL    = 90 * 24 * time.Hour
	controlPlanePairingTTL  = 10 * time.Minute
	controlPlaneCodeTTL     = 5 * time.Minute
	controlPlanePreviewRunes = 2000
)

type controlPlaneSessions interface {
	Get(ctx context.Context, id string) (session.Session, error)
}

type controlPlaneBridge interface {
	GetTask(ctx context.Context, id string) (*agentbridge.CodingTask, error)
	ListSessionTasks(ctx context.Context, sessionID string, limit int) ([]*agentbridge.CodingTask, error)
	ListTaskEvents(ctx context.Context, taskID string, afterSeq int64, limit int) ([]*agentbridge.CodingTaskEvent, error)
	ListThreadApprovals(ctx context.Context, sessionID, workspaceID string, limit int) ([]agentbridge.Approval, error)
	ConfirmBridgePermission(ctx context.Context, taskID, approvalID, decision string) error
	DispatchTaskWithOrigin(ctx context.Context, sessionID, agentKey, projectQuery, prompt, origin string) (*agentbridge.DispatchResult, error)
	CancelTask(ctx context.Context, id string) error
}

type controlPlaneAdmins interface {
	GetAdmin(ctx context.Context, id int64) (*biz.Admin, error)
}

// OAuthClient is a registered public MCP client. No client secret is used; PKCE is mandatory.
type OAuthClient struct {
	ClientID    string   `json:"client_id"`
	RedirectURIs []string `json:"redirect_uris"`
}

type ControlPlaneDeps struct {
	Sessions controlPlaneSessions
	Bridge   controlPlaneBridge
	Admins   controlPlaneAdmins
	Devices  automation.DeviceRepo
	Clients  []OAuthClient
	Logger   loggateway.Logger
}

type ControlPlaneService struct {
	sessions controlPlaneSessions
	bridge   controlPlaneBridge
	admins   controlPlaneAdmins
	devices  automation.DeviceRepo
	clients  []OAuthClient
	mcp      *tmcp.Server
	lg       loggateway.Logger
}

type SessionView struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	Title       string `json:"title"`
	Status      string `json:"status"`
	AgentID     string `json:"agent_id,omitempty"`
	TeamID      string `json:"team_id,omitempty"`
	UpdatedAt   string `json:"updated_at"`
}

type ExecutionView struct {
	ID          string `json:"id"`
	SessionID   string `json:"session_id"`
	Status      string `json:"status"`
	AgentID     string `json:"agent_id,omitempty"`
	ProjectID   string `json:"project_id,omitempty"`
	Origin      string `json:"origin,omitempty"`
	Summary     string `json:"summary,omitempty"`
	Error       string `json:"error,omitempty"`
	Liveness    string `json:"liveness_state,omitempty"`
	ReviewStatus string `json:"review_status,omitempty"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
	CompletedAt string `json:"completed_at,omitempty"`
}

type ExecutionEventView struct {
	ID        string `json:"id"`
	ExecutionID string `json:"execution_id"`
	Seq       int64  `json:"seq"`
	Kind      string `json:"kind"`
	Title     string `json:"title,omitempty"`
	Text      string `json:"text,omitempty"`
	CreatedAt string `json:"created_at"`
}

type ApprovalView struct {
	ID          string `json:"id"`
	ExecutionID string `json:"execution_id"`
	SessionID   string `json:"session_id"`
	StepID      string `json:"step_id"`
	AgentKey    string `json:"agent_key"`
	Title       string `json:"title"`
	Status      string `json:"status"`
	DecisionKey string `json:"decision_key"`
	RequestedBy string `json:"requested_by"`
	DecidedBy   string `json:"decided_by,omitempty"`
	RequestedAt string `json:"requested_at"`
	DecidedAt   string `json:"decided_at,omitempty"`
	ExpiresAt   string `json:"expires_at"`
	CancelReason string `json:"cancel_reason,omitempty"`
}

type ThreadView struct {
	Session    SessionView          `json:"session"`
	Executions []ExecutionView      `json:"executions"`
	Approvals  []ApprovalView       `json:"approvals"`
}

func NewControlPlaneService(deps ControlPlaneDeps) *ControlPlaneService {
	lg := deps.Logger
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	clients := deps.Clients
	if clients == nil {
		clients = loadOAuthClients(os.Getenv("ARANEA_AUTOMATION_OAUTH_CLIENTS"))
	}
	s := &ControlPlaneService{
		sessions: deps.Sessions,
		bridge:   deps.Bridge,
		admins:   deps.Admins,
		devices:  deps.Devices,
		clients:  clients,
		lg:       lg.With(loggateway.Domain("controlplane")),
	}
	s.mcp = s.newMCPServer()
	return s
}

func loadOAuthClients(raw string) []OAuthClient {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var clients []OAuthClient
	if err := json.Unmarshal([]byte(raw), &clients); err != nil {
		return nil
	}
	return clients
}

func (s *ControlPlaneService) Thread(ctx context.Context, sessionID string, executionLimit, approvalLimit int) (ThreadView, error) {
	sess, err := s.session(ctx, sessionID)
	if err != nil {
		return ThreadView{}, err
	}
	executionLimit = clampControlPlaneLimit(executionLimit, 100)
	approvalLimit = clampControlPlaneLimit(approvalLimit, 100)
	tasks, err := s.bridge.ListSessionTasks(ctx, sess.ID, executionLimit)
	if err != nil {
		return ThreadView{}, err
	}
	approvals, err := s.bridge.ListThreadApprovals(ctx, sess.ID, sess.WorkspaceID, approvalLimit)
	if err != nil {
		return ThreadView{}, err
	}
	view := ThreadView{
		Session: SessionView{ID: sess.ID, WorkspaceID: sess.WorkspaceID, Title: preview.RedactAndTruncate(sess.Title, 500),
			Status: sess.Status, AgentID: sess.AgentID, TeamID: sess.TeamID, UpdatedAt: sess.UpdatedAt},
		Executions: make([]ExecutionView, 0, len(tasks)),
		Approvals: make([]ApprovalView, 0, len(approvals)),
	}
	for _, task := range tasks {
		if task != nil && workspaceAllowed(ctx, task.Workspace) {
			view.Executions = append(view.Executions, executionView(task))
		}
	}
	for _, approval := range approvals {
		view.Approvals = append(view.Approvals, approvalView(approval))
	}
	return view, nil
}

func (s *ControlPlaneService) Execution(ctx context.Context, executionID string) (ExecutionView, error) {
	task, err := s.execution(ctx, executionID)
	if err != nil {
		return ExecutionView{}, err
	}
	return executionView(task), nil
}

func (s *ControlPlaneService) ExecutionEvents(ctx context.Context, executionID string, afterSeq int64, limit int) ([]ExecutionEventView, error) {
	if afterSeq < 0 {
		return nil, apierror.BadRequest(controlPlaneDomain, "after_seq must be non-negative")
	}
	task, err := s.execution(ctx, executionID)
	if err != nil {
		return nil, err
	}
	events, err := s.bridge.ListTaskEvents(ctx, task.ID, afterSeq, clampControlPlaneLimit(limit, 100))
	if err != nil {
		return nil, err
	}
	out := make([]ExecutionEventView, 0, len(events))
	for _, event := range events {
		if event == nil {
			continue
		}
		out = append(out, ExecutionEventView{ID: event.ID, ExecutionID: event.TaskID, Seq: event.Seq,
			Kind: event.Kind, Title: preview.RedactAndTruncate(event.Title, 500),
			Text: preview.RedactAndTruncate(event.Text, controlPlanePreviewRunes), CreatedAt: event.CreatedAt})
	}
	return out, nil
}

func (s *ControlPlaneService) ApprovalList(ctx context.Context, sessionID string, limit int) ([]ApprovalView, error) {
	sess, err := s.session(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	approvals, err := s.bridge.ListThreadApprovals(ctx, sess.ID, sess.WorkspaceID, clampControlPlaneLimit(limit, 100))
	if err != nil {
		return nil, err
	}
	out := make([]ApprovalView, 0, len(approvals))
	for _, approval := range approvals {
		out = append(out, approvalView(approval))
	}
	return out, nil
}

func (s *ControlPlaneService) session(ctx context.Context, sessionID string) (session.Session, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return session.Session{}, apierror.BadRequest(controlPlaneDomain, "session id is required")
	}
	if s.sessions == nil {
		return session.Session{}, apierror.Unavailable(controlPlaneDomain, "session store unavailable")
	}
	sess, err := s.sessions.Get(ctx, sessionID)
	if err != nil {
		if workspace.IsSystem(ctx) {
			return session.Session{}, err
		}
		return session.Session{}, apierror.NotFound(controlPlaneDomain, "thread not found")
	}
	if err := workspace.AssertWorkspace(workspace.IDFromContext(ctx), sess.WorkspaceID); err != nil {
		return session.Session{}, apierror.NotFound(controlPlaneDomain, "thread not found")
	}
	return sess, nil
}

func (s *ControlPlaneService) execution(ctx context.Context, executionID string) (*agentbridge.CodingTask, error) {
	executionID = strings.TrimSpace(executionID)
	if executionID == "" {
		return nil, apierror.BadRequest(controlPlaneDomain, "execution id is required")
	}
	if s.bridge == nil {
		return nil, apierror.Unavailable(controlPlaneDomain, "execution store unavailable")
	}
	task, err := s.bridge.GetTask(ctx, executionID)
	if err != nil || task == nil {
		return nil, apierror.NotFound(controlPlaneDomain, "execution not found")
	}
	if !workspaceAllowed(ctx, task.Workspace) {
		return nil, apierror.NotFound(controlPlaneDomain, "execution not found")
	}
	return task, nil
}

func workspaceAllowed(ctx context.Context, resourceWorkspace string) bool {
	return workspace.IsSystem(ctx) || workspace.AssertWorkspace(workspace.IDFromContext(ctx), resourceWorkspace) == nil
}

func requireControlPlanePermission(ctx context.Context, permission string) (*auth.Auth, error) {
	principal, ok := auth.FromContext(ctx)
	if !ok || principal == nil {
		return nil, apierror.Unauthorized(controlPlaneDomain, "authentication required")
	}
	if !principal.HasPermission(permission) {
		return nil, apierror.Forbidden(controlPlaneDomain, permission+" required")
	}
	return principal, nil
}

func clampControlPlaneLimit(limit, fallback int) int {
	if limit <= 0 {
		return fallback
	}
	if limit > 200 {
		return 200
	}
	return limit
}

func executionView(task *agentbridge.CodingTask) ExecutionView {
	return ExecutionView{ID: task.ID, SessionID: task.SessionID, Status: string(task.Status),
		AgentID: task.AgentID, ProjectID: task.ProjectID, Origin: task.Origin,
		Summary: preview.RedactAndTruncate(task.Summary, controlPlanePreviewRunes),
		Error: preview.RedactAndTruncate(task.Error, controlPlanePreviewRunes), Liveness: task.LivenessState,
		ReviewStatus: task.ReviewStatus, CreatedAt: task.CreatedAt, UpdatedAt: task.UpdatedAt, CompletedAt: task.CompletedAt}
}

func approvalView(approval agentbridge.Approval) ApprovalView {
	view := ApprovalView{ID: approval.ID, ExecutionID: approval.TaskID, SessionID: approval.SessionID,
		StepID: approval.StepID, AgentKey: approval.AgentKey, Title: preview.RedactAndTruncate(approval.Title, 500),
		Status: string(approval.Status), DecisionKey: preview.RedactAndTruncate(approval.DecisionKey, 500),
		RequestedBy: approval.RequestedBy, DecidedBy: approval.DecidedBy, RequestedAt: approval.RequestedAt.Format(time.RFC3339),
		ExpiresAt: approval.ExpiresAt.Format(time.RFC3339), CancelReason: preview.RedactAndTruncate(approval.CancelReason, 500)}
	if approval.DecidedAt != nil {
		view.DecidedAt = approval.DecidedAt.Format(time.RFC3339)
	}
	return view
}

func (s *ControlPlaneService) oauthClient(clientID string) (OAuthClient, bool) {
	for _, client := range s.clients {
		if client.ClientID == clientID {
			return client, true
		}
	}
	return OAuthClient{}, false
}

func validRedirectURI(client OAuthClient, redirect string) bool {
	parsed, err := url.Parse(redirect)
	if err != nil || parsed.User != nil || parsed.Fragment != "" {
		return false
	}
	for _, registered := range client.RedirectURIs {
		expected, err := url.Parse(registered)
		if err != nil {
			continue
		}
		if expected.Scheme == parsed.Scheme && expected.Host == parsed.Host && expected.Path == parsed.Path && expected.RawQuery == parsed.RawQuery {
			return true
		}
	}
	return false
}

func normalizeScopeList(scopes []string) string {
	copyOfScopes := append([]string(nil), scopes...)
	sort.Strings(copyOfScopes)
	return strings.Join(copyOfScopes, " ")
}

var errAutomationUnauthorized = errors.New("automation authentication failed")
