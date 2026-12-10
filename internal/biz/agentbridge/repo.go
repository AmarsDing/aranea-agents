package agentbridge

import (
	"context"
	"errors"
)

// ErrProviderSessionUnsupported 表示当前会话实现不支持 ACP ProviderSession 恢复。
var ErrProviderSessionUnsupported = errors.New("agentbridge: provider session recovery unsupported")

// AgentRepo 编程工具注册表读写。
// Stability:evolving
type AgentRepo interface {
	GetByKey(ctx context.Context, workspace, key string) (*CodingAgent, error)
	List(ctx context.Context, workspace string) ([]*CodingAgent, error)
	Upsert(ctx context.Context, agent *CodingAgent) error
	UpdateProbe(ctx context.Context, id string, ok bool, errMsg string) error
	// Delete 物理删除一条登记；调用方负责先确认它没有任务记录
	Delete(ctx context.Context, workspace, key string) error
}

// ProjectRepo 项目目录注册表读写。
// Stability:evolving
type ProjectRepo interface {
	GetByName(ctx context.Context, workspace, name string) (*CodingProject, error)
	// Match 按 精确 → 前缀 → 包含 顺序返回候选（消歧用）。
	Match(ctx context.Context, workspace, query string) ([]*CodingProject, error)
	List(ctx context.Context, workspace string) ([]*CodingProject, error)
	Upsert(ctx context.Context, p *CodingProject) error
	Delete(ctx context.Context, id string) error
}

// TaskRepo 任务记录读写。
// Stability:evolving
type TaskRepo interface {
	Create(ctx context.Context, t *CodingTask) error
	Get(ctx context.Context, id string) (*CodingTask, error)
	// UpdateStatus 以 CAS 方式转换状态：当前状态不等于 from 时返回冲突错误。
	UpdateStatus(ctx context.Context, id string, from, to TaskStatus, patch TaskPatch) error
	ListBySession(ctx context.Context, sessionID string, limit int) ([]*CodingTask, error)
	// ListRecent 03 P0：跨会话看板（按创建时间倒序；agentKey 空=全部工具）。
	ListRecent(ctx context.Context, limit int, agentKey string) ([]*CodingTask, error)
	// ListActive 返回所有非终态任务（服务重启恢复用）。
	ListActive(ctx context.Context) ([]*CodingTask, error)
	// ListPendingReview E 阶段 W1b：统一审批中心任务验收源——待验收
	// （review_status 为 '' 或 rework）的终态任务，按创建时间倒序；workspaceID 非空时按
	// 租户过滤（「不返回无权对象」的租户维度在源内 SQL 完成）。
	ListPendingReview(ctx context.Context, workspaceID string, limit int) ([]*CodingTask, int, error)
	// UpdateReview 03 P0：验收三动作落库（status: approved/rejected/archived）。
	// CAS 仅对首次待验收或已重新开启的任务生效，已被决议的任务返回
	// 409 冲突（并发决议恰一个成功）。
	UpdateReview(ctx context.Context, id, status, comment, reviewedAt string) error
}

// TaskDeleter 可选删除扩展：清理单条编码任务及其事件和交办关联行。
// Stability:internal
type TaskDeleter interface {
	DeleteTask(ctx context.Context, workspace, id string) error
}

type DispatchIdentity struct {
	Fingerprint  string
	Actor        string
	OfficeTaskID string
}

// DispatchRepo reserves the task, request fingerprint, and optional Office
// association together. A replay returns the existing task, never a new launch.
// Stability:internal
type DispatchRepo interface {
	FindDispatch(context.Context, string, string) (*CodingTask, error)
	CreateDispatch(context.Context, *CodingTask, DispatchIdentity) (replay bool, err error)
}

// OfficeLinkRepo is optional: finds the workbench task (office_tasks) that a
// coding run or a chat session is registered under. Empty ID = none.
type OfficeLinkRepo interface {
	OfficeTaskOfCodingTask(ctx context.Context, codingTaskID string) (string, error)
	OfficeTaskOfSession(ctx context.Context, workspaceID, userID, sessionID string) (string, error)
	// DispatchActorOf 返回带请求号派单时记下的发起人（没有回执 = 空）。
	DispatchActorOf(ctx context.Context, codingTaskID string) (string, error)
}

// TaskEventRepo 03 P0 ④：统一步骤事件持久化（回放游标=任务内单调 seq）。
type TaskEventRepo interface {
	Append(ctx context.Context, ev *CodingTaskEvent) error
	List(ctx context.Context, taskID string, afterSeq int64, limit int) ([]*CodingTaskEvent, error)
}

// ACPSession 是 biz 对 ACP 协议层的端口（service 层实现注入，便于 mock）。
// Stability:internal
type ACPSession interface {
	// Prompt 阻塞执行至 agent 完成，返回结果摘要。
	Prompt(ctx context.Context, cwd, prompt string, h EventHandler) (string, error)
	Cancel(ctx context.Context) error
	// Kill M4：cancel 宽限期后强制终止进程组（Windows taskkill /T /F，Unix 负 pgid）。
	// 语义=「动作发出即成功」，不允许永久阻塞调用方（ctx Done 兜底返回）。
	Kill(ctx context.Context) error
	// Ping M4（设计「活跃性监管」§A L-protocol）：`_aranea/ping` 主动探测。
	// 任何合法 JSON-RPC 响应（含 Method not found）即 pong——证明传输+协议存活。
	Ping(ctx context.Context) error
	// ProcessPID M4 P0-2b：返回子进程 PID（Windows 组根），供任务行持久化与重启收割。
	ProcessPID() int
	Close() error
}

// SessionCapabilities 是 ACP initialize 协商结果；未知能力保持 false。
type SessionCapabilities struct {
	LoadSession      bool
	ForkSession      bool
	ModelSwitch      bool
	NativeResume     bool
	ProviderRollback bool
	ActiveSteering   bool
}

// ACPSessionPreparer 创建真实 ProviderSession；调用方必须在发送 prompt 前持久化返回的 ID。
type ACPSessionPreparer interface {
	Prepare(ctx context.Context, cwd string, h EventHandler) (sessionID string, err error)
}

// ACPSessionLoader 显式加载既有 ProviderSession，不重放 prompt。
type ACPSessionLoader interface {
	Load(ctx context.Context, cwd, sessionID string) error
}

// ACPSessionCapabilities 返回当前进程协商的 ACP 能力。
type ACPSessionCapabilities interface {
	Capabilities() SessionCapabilities
}

// ACPSessionIdentifier 返回当前进程已建立或加载的 ProviderSession ID。
type ACPSessionIdentifier interface {
	SessionID() string
}

// ProviderSession 是支持显式恢复的 ACP 会话可选契约。Fleet 终端不实现此接口。
type ProviderSession interface {
	ACPSessionPreparer
	ACPSessionLoader
	ACPSessionCapabilities
	ACPSessionIdentifier
}

// EventHandler 接收 ACP 流式事件（service 层注入实现）。
// OnPermission 可阻塞等待用户审批，但实现必须带超时。
type EventHandler interface {
	OnUpdate(kind, text string)
	OnPermission(ctx context.Context, title string, options []PermissionOption) (optionID string, err error)
}

// TaskListener 接收任务终态快照（service 层注入：事件发射/播报）。
// 实现必须快速返回（在状态机推进路径上同步调用）。
// Stability:internal
type TaskListener interface {
	OnTaskTerminal(t *CodingTask)
}

// PermissionOption 是审批可选项（映射 ACP permission options）。
type PermissionOption struct {
	OptionID string
	Name     string
	Kind     string // allow_once / allow_always / reject_once / reject_always
}
