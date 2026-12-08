package mail

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"aranea-agents/internal/biz/decision"
	"aranea-agents/pkg/apierror"

	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

// TaskView 是个人任务（office_tasks）的工具结果投影（仅用户展示字段，不含内部租户列）。
type TaskView struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	Body         string `json:"body,omitempty"`
	Source       string `json:"source"`
	Status       string `json:"status"`
	AssigneeKind string `json:"assignee_kind,omitempty"`
	AssigneeName string `json:"assignee_name,omitempty"`
	SessionID    string `json:"session_id,omitempty"`
	DueAt        string `json:"due_at,omitempty"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

// CreateTaskInput 是新建个人任务或随手记录的工具入参。
type CreateTaskInput struct {
	Title  string     `json:"title"`
	Body   string     `json:"body,omitempty"`
	Source string     `json:"source,omitempty"`
	DueAt  *time.Time `json:"due_at,omitempty"`
}

// TaskService 是个人任务工具的服务端可选窄口（由 officeMailTool 实现）。
// 身份从 GateSessionID 解析，agent 不可自报用户身份。
type TaskService interface {
	ListMyTasks(ctx context.Context, sessionID, status, source string, limit int) ([]TaskView, error)
	CreateMyTask(ctx context.Context, sessionID string, in CreateTaskInput) (*TaskView, error)
	UpdateMyTaskStatus(ctx context.Context, sessionID, taskID, status string) (*TaskView, error)
}

// NewOfficeTaskToolset 构造个人任务三动词工具集（office_task_list /
// office_task_create / office_task_update）；svc 未实现 TaskService 时返回 nil。
func NewOfficeTaskToolset(svc Service) []trpctool.CallableTool {
	ts, ok := svc.(TaskService)
	if !ok || ts == nil {
		return nil
	}
	return []trpctool.CallableTool{
		&taskListTool{svc: ts},
		&taskCreateTool{svc: ts},
		&taskUpdateTool{svc: ts},
	}
}

// ---------- office_task_list ----------

type taskListTool struct{ svc TaskService }

func (t *taskListTool) Declaration() *trpctool.Declaration {
	return &trpctool.Declaration{
		Name: "office_task_list",
		Description: "List the current user's personal tasks, AI-delegated tasks, or quick notes in Workbench. " +
			"status: active (open+doing, default), open, doing, or done. " +
			"source: empty string for My tasks, 'delegate' for tasks delegated to AI, 'note' for quick notes. Read-only.",
		InputSchema: &trpctool.Schema{
			Type:        "object",
			Description: "List user tasks in Workbench",
			Properties: map[string]*trpctool.Schema{
				"status": {Type: "string", Description: "Status filter: active (default), open, doing, or done"},
				"source": {Type: "string", Description: "Scope filter: '' (My tasks, default), 'delegate' (delegated to AI), or 'note' (notes)"},
				"limit":  {Type: "integer", Description: "Max items to return (default 30, max 100)"},
			},
		},
	}
}

func (t *taskListTool) Call(ctx context.Context, args []byte) (any, error) {
	var in struct {
		Status string `json:"status"`
		Source string `json:"source"`
		Limit  int    `json:"limit"`
	}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &in); err != nil {
			return nil, apierror.BadRequest(apierror.DomainTool, "office_task_list: invalid args: "+err.Error())
		}
	}
	status := strings.TrimSpace(in.Status)
	if status == "" {
		status = "active"
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 30
	}
	if limit > 100 {
		limit = 100
	}
	sessionID := decision.GateSessionIDFromContext(ctx)
	if sessionID == "" {
		return nil, apierror.BadRequest(apierror.DomainTool, "office_task_list: session context unavailable")
	}
	items, err := t.svc.ListMyTasks(ctx, sessionID, status, strings.TrimSpace(in.Source), limit)
	if err != nil {
		return nil, err
	}
	return map[string]any{"tasks": items, "count": len(items)}, nil
}

func (t *taskListTool) StreamableCall(ctx context.Context, _ []byte) (*trpctool.StreamReader, error) {
	return nil, apierror.BadRequest(apierror.DomainTool, "office_task_list: not streamable")
}

// ---------- office_task_create ----------

type taskCreateTool struct{ svc TaskService }

func (t *taskCreateTool) Declaration() *trpctool.Declaration {
	return &trpctool.Declaration{
		Name: "office_task_create",
		Description: "Create a personal task (to-do) or quick note in the current user's Workbench. " +
			"source: 'manual' (default, My tasks) or 'note' (quick note). Optional due_at in RFC3339.",
		InputSchema: &trpctool.Schema{
			Type:        "object",
			Description: "Create a personal task or note",
			Properties: map[string]*trpctool.Schema{
				"title":  {Type: "string", Description: "Task title (required)"},
				"body":   {Type: "string", Description: "Optional detailed description or checklist"},
				"source": {Type: "string", Description: "'manual' (default) or 'note'"},
				"due_at": {Type: "string", Description: "Optional due time in RFC3339"},
			},
			Required: []string{"title"},
		},
	}
}

func (t *taskCreateTool) Call(ctx context.Context, args []byte) (any, error) {
	var in struct {
		Title  string `json:"title"`
		Body   string `json:"body"`
		Source string `json:"source"`
		DueAt  string `json:"due_at"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, apierror.BadRequest(apierror.DomainTool, "office_task_create: invalid args: "+err.Error())
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return nil, apierror.BadRequest(apierror.DomainTool, "office_task_create: title is required")
	}
	var due *time.Time
	if rawDue := strings.TrimSpace(in.DueAt); rawDue != "" {
		parsed, err := time.Parse(time.RFC3339, rawDue)
		if err != nil {
			return nil, apierror.BadRequest(apierror.DomainTool, "office_task_create: invalid due_at RFC3339: "+err.Error())
		}
		due = &parsed
	}
	sessionID := decision.GateSessionIDFromContext(ctx)
	if sessionID == "" {
		return nil, apierror.BadRequest(apierror.DomainTool, "office_task_create: session context unavailable")
	}
	created, err := t.svc.CreateMyTask(ctx, sessionID, CreateTaskInput{
		Title:  title,
		Body:   strings.TrimSpace(in.Body),
		Source: strings.TrimSpace(in.Source),
		DueAt:  due,
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"task": created}, nil
}

func (t *taskCreateTool) StreamableCall(ctx context.Context, _ []byte) (*trpctool.StreamReader, error) {
	return nil, apierror.BadRequest(apierror.DomainTool, "office_task_create: not streamable")
}

// ---------- office_task_update ----------

type taskUpdateTool struct{ svc TaskService }

func (t *taskUpdateTool) Declaration() *trpctool.Declaration {
	return &trpctool.Declaration{
		Name: "office_task_update",
		Description: "Update the status of a personal task owned by the current user. " +
			"status must be 'open', 'doing', or 'done'.",
		InputSchema: &trpctool.Schema{
			Type:        "object",
			Description: "Update personal task status",
			Properties: map[string]*trpctool.Schema{
				"task_id": {Type: "string", Description: "Task ID (from office_task_list)"},
				"status":  {Type: "string", Description: "New status: open, doing, or done"},
			},
			Required: []string{"task_id", "status"},
		},
	}
}

func (t *taskUpdateTool) Call(ctx context.Context, args []byte) (any, error) {
	var in struct {
		TaskID string `json:"task_id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, apierror.BadRequest(apierror.DomainTool, "office_task_update: invalid args: "+err.Error())
	}
	taskID := strings.TrimSpace(in.TaskID)
	status := strings.TrimSpace(in.Status)
	if taskID == "" || status == "" {
		return nil, apierror.BadRequest(apierror.DomainTool, "office_task_update: task_id and status are required")
	}
	sessionID := decision.GateSessionIDFromContext(ctx)
	if sessionID == "" {
		return nil, apierror.BadRequest(apierror.DomainTool, "office_task_update: session context unavailable")
	}
	updated, err := t.svc.UpdateMyTaskStatus(ctx, sessionID, taskID, status)
	if err != nil {
		return nil, err
	}
	return map[string]any{"task": updated}, nil
}

func (t *taskUpdateTool) StreamableCall(ctx context.Context, _ []byte) (*trpctool.StreamReader, error) {
	return nil, apierror.BadRequest(apierror.DomainTool, "office_task_update: not streamable")
}
