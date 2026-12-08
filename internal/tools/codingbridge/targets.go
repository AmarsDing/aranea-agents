package codingbridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"aranea-agents/internal/biz/agentbridge"

	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

// ChatDispatcher 是精灵派单的增强入口（可选）：带请求号（同一工具调用重试不重复派）、
// 登记到工作台交办、不指定工具时由系统挑选并给出理由。
// Stability:internal
type ChatDispatcher interface {
	DispatchFromChat(ctx context.Context, sessionID, toolCallID, agentKey, projectQuery, prompt string) (*agentbridge.DispatchResult, error)
}

// Target 是一个可派的编码工具此刻的状况。
type Target struct {
	AgentKey       string
	Name           string
	Enabled        bool
	Readiness      string // ready / need_login / need_trust / 空
	Quota          string // underused / on_track / unknown / fast / exhausted
	QuotaUsedPct   float64
	QuotaWindow    string
	Structured     bool
	ActiveTasks    int
	PermissionMode string // manual / auto_edit / full
	Model          string
}

// Project 是一个已登记、可派活的项目。
type Project struct {
	Name, Path, Description string
}

// Targets 是可派对象清单与系统推荐。
type Targets struct {
	Agents           []Target
	Projects         []Project
	RecommendedAgent string
	RecommendReason  string
	RouteError       string
}

// TargetLister 列可派对象（可选）。
// Stability:internal
type TargetLister interface {
	CodingTargetsForChat(ctx context.Context, sessionID string) (*Targets, error)
}

// ContinueArgs 是「接着做」的入参。
type ContinueArgs struct {
	TaskID     string
	AgentKey   string
	Prompt     string
	Checkpoint string
}

// TaskContinuer 在已结束的任务上接着做（可选）。
// Stability:internal
type TaskContinuer interface {
	ContinueTaskFromChat(ctx context.Context, sessionID, toolCallID string, args ContinueArgs) (*agentbridge.DispatchResult, error)
}

// --- list_targets ---

type listTargetsTool struct{ svc TargetLister }

func (t *listTargetsTool) Declaration() *trpctool.Declaration {
	return &trpctool.Declaration{
		Name: "list_targets",
		Description: "List the coding agents you can dispatch to (enabled or not, whether they can work right now, " +
			"quota pace, active tasks, permission mode) and the registered projects, plus the system's recommendation. " +
			"Call this before dispatch_task when the user did not name a tool, or to explain the choice. Read-only.",
		InputSchema: &trpctool.Schema{Type: "object", Properties: map[string]*trpctool.Schema{}},
	}
}

func targetView(a Target) map[string]any {
	m := envelope("agent_key", a.AgentKey, "name", a.Name, "enabled", a.Enabled,
		"readiness", agentbridge.ReadinessPhrase(a.Readiness), "active_tasks", a.ActiveTasks,
		"structured", a.Structured, "permission_mode", a.PermissionMode)
	if q := agentbridge.QuotaPhrase(agentbridge.RouteCandidate{Quota: a.Quota, QuotaUsed: a.QuotaUsedPct, QuotaWindow: a.QuotaWindow}); q != "" {
		m["quota"] = q
	}
	if a.Model != "" {
		m["model"] = a.Model
	}
	if a.ActiveTasks >= agentbridge.MaxConcurrentPerAgent {
		m["busy"] = true
	}
	return m
}

func (t *listTargetsTool) Call(ctx context.Context, _ []byte) (any, error) {
	if t.svc == nil {
		return nil, errors.New("codingbridge: toolset has no service")
	}
	sessionID, err := sessionIDFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	v, err := t.svc.CodingTargetsForChat(ctx, sessionID)
	if err != nil {
		return errEnvelope("LIST_FAILED", err.Error()), nil
	}
	agents := make([]map[string]any, 0, len(v.Agents))
	for _, a := range v.Agents {
		agents = append(agents, targetView(a))
	}
	projects := make([]map[string]any, 0, len(v.Projects))
	for _, p := range v.Projects {
		projects = append(projects, envelope("name", p.Name, "path", p.Path, "description", p.Description))
	}
	out := envelope("ok", true, "agents", agents, "projects", projects)
	if v.RecommendedAgent != "" {
		out["recommended_agent_key"] = v.RecommendedAgent
		out["recommend_reason"] = v.RecommendReason
	}
	if v.RouteError != "" {
		out["route_error"] = v.RouteError
	}
	return out, nil
}

// --- continue_task ---

type continueTool struct{ svc TaskContinuer }

func (t *continueTool) Declaration() *trpctool.Declaration {
	return &trpctool.Declaration{
		Name: "continue_task",
		Description: "Continue a finished coding task as a new task whose isolated worktree starts from the old task's progress: " +
			"same agent keeps going (omit agent_key), a different agent takes over (agent_key), or redo from one of its " +
			"checkpoints (checkpoint). The old task and its worktree stay untouched. Use it for follow-ups like " +
			"'接着改…', '换 Codex 接手', '额度用完了换一个'. Returns the new task_id immediately.",
		InputSchema: &trpctool.Schema{
			Type:     "object",
			Required: []string{"task"},
			Properties: map[string]*trpctool.Schema{
				"task_id":    {Type: "string", Description: "Finished coding task to continue; omit for the latest coding task of this session."},
				"agent_key":  {Type: "string", Description: "Coding agent to take over (see list_targets); omit to keep the same agent."},
				"task":       {Type: "string", Description: "What to do this time, in natural language."},
				"checkpoint": {Type: "string", Description: "Checkpoint ref to restart from (redo); omit to continue from the current progress."},
			},
		},
	}
}

func (t *continueTool) Call(ctx context.Context, jsonArgs []byte) (any, error) {
	if t.svc == nil {
		return nil, errors.New("codingbridge: toolset has no service")
	}
	sessionID, err := sessionIDFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	var args struct {
		TaskID     string `json:"task_id"`
		AgentKey   string `json:"agent_key"`
		Task       string `json:"task"`
		Checkpoint string `json:"checkpoint"`
	}
	if err := json.Unmarshal(jsonArgs, &args); err != nil {
		return errEnvelope(errCodeInvalidArgs, fmt.Sprintf("invalid JSON args: %v", err)), nil
	}
	if strings.TrimSpace(args.Task) == "" && strings.TrimSpace(args.Checkpoint) == "" {
		return errEnvelope(errCodeInvalidArgs, "task is required"), nil
	}
	callID, _ := trpctool.ToolCallIDFromContext(ctx)
	res, err := t.svc.ContinueTaskFromChat(ctx, sessionID, callID, ContinueArgs{
		TaskID: strings.TrimSpace(args.TaskID), AgentKey: strings.TrimSpace(args.AgentKey),
		Prompt: strings.TrimSpace(args.Task), Checkpoint: strings.TrimSpace(args.Checkpoint),
	})
	if err != nil {
		return errEnvelope(errCodeDispatchFailed, err.Error()), nil
	}
	if res == nil || res.Task == nil {
		return errEnvelope(errCodeDispatchFailed, "continue returned no task"), nil
	}
	out := envelope("ok", true, "task_id", res.Task.ID, "status", string(res.Task.Status))
	if res.Replayed {
		out["replayed"] = true
	}
	return out, nil
}
