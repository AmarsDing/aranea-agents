package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"aranea-agents/internal/biz/shared"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/ctxuser"
	"aranea-agents/pkg/loggateway"

	"github.com/google/uuid"
)

// Session mirrors legacy conversation sessions row.
type Session struct {
	ID                         string
	WorkspaceID                string
	UserID                     string
	OwnerType                  string
	AgentID                    string
	TeamID                     string
	Title                      string
	Summary                    string
	TagsJSON                   string
	DialogMode                 string
	DefaultProvider            string
	DefaultModel               string
	DefaultContextWindowTokens int
	LastProvider               string
	LastModel                  string
	LastContextWindowTokens    int
	Status                     string
	StatusReason               string
	StatusChangedAt            string
	Visibility                 string
	MessageCount               int
	RunCount                   int
	ModelCallCount             int
	ToolCallCount              int
	SkillCallCount             int
	MCPCallCount               int
	InputTokens                int
	OutputTokens               int
	TotalTokens                int
	TotalCostMicroUSD          int64
	AvgLatencyMs               float64
	ErrorCount                 int
	ContextUsedTokens          int
	ContextUsedRatio           float64
	MaxContextUsedRatio        float64
	ContextStatus              string
	FirstMessageAt             string
	LastMessageAt              string
	LastRunAt                  string
	CreatedAt                  string
	UpdatedAt                  string
	ArchivedAt                 string
	DeletedAt                  string
	PinnedAt                   string
	RunnerSnapshotJSON         string
	StateJSON                  string
	MetadataJSON               string
	SessionRevision            int64
	CompressVersion            int64
	ParentSessionID            string
	RootSessionID              string
	AgentDepth                 int
	// ForkFromTurnID 记录 Fork-from-Turn 分叉点（79-runtime-governance R6）：
	// v2 turn id（= invocation id）。空 = 非 fork 会话。
	ForkFromTurnID string

	// === Session tree hierarchy (Phase 2 additive) ===
	// SessionType classifies the session's role in the tree:
	// spirit (root), team, agent (member or sub-agent), standalone.
	SessionType string
	// MemberAgentKey identifies the executing agent for agent-type sessions.
	MemberAgentKey string
	// MemberRole is the agent's role within a team (e.g. coordinator/worker).
	MemberRole string

	// === Execution progress (Phase 2 additive) ===
	// ExecutionStage tracks the current stage:
	// idle/planning/allocating/executing/completed/failed.
	ExecutionStage string
	CompletedSteps int
	TotalSteps     int
	ProgressPct    float64
}

// MaxSessionSearchLimit 是 SearchSessions 单页允许的最大返回条数。
// 超过上限时截断到该值（历史实现是重置为默认值 20，会把前端 limit=200
// 的会话列表请求静默截成 20 条，导致侧边栏只能看到最近 20 个会话）。
const MaxSessionSearchLimit = 500

// SessionSearchQuery filters sessions（对齐遗留 REST query）.
type SessionSearchQuery struct {
	OwnerType     string
	AgentID       string
	TeamID        string
	Status        string
	ContextStatus string
	Keyword       string
	UserID        string
	// WorkspaceID filters by tenant workspace. Empty = no workspace filter
	// (used for system callers that bypass tenancy). Set by service layer
	// via workspace.IDFromContext(ctx); never trust client-supplied values.
	WorkspaceID string
	// RootOnly=true 时只返回根会话（侧边栏/管理列表）：parent_session_id 为空，
	// 或 fork 会话（parent_session_id 记来源但属根级对话，79 R6）；
	// 排除团队成员会话等编排子会话；默认 false 保持兼容（内部调用方按需查询子会话）。
	RootOnly  bool
	// Lightweight=true 时数据层不取 runner_snapshot_json / state_json 两个大字段
	// （B5 列表瘦身）；内部调用方默认 false，拿到完整行。
	Lightweight bool
	Limit       int
	Offset    int
	Page      int
	PageSize  int
	SortBy    string
	SortOrder string
}

// SessionListResult is paged session search output.
type SessionListResult struct {
	Items  []Session
	Total  int
	Limit  int
	Offset int
}

// MessageSearchQuery filters message full-text search.
type MessageSearchQuery struct {
	SessionID string
	Keyword   string
	Limit     int
	Offset    int
}

// MessageSearchHit is one search result row.
type MessageSearchHit struct {
	ID              string
	SessionID       string
	Role            string
	ContentMarkdown string
	Highlight       string
	CreatedAt       string
}

// MessageSearchResult is paginated message search output.
type MessageSearchResult struct {
	Items []MessageSearchHit
	Total int
}

// MessageListResult is paginated session messages (DB limit/offset).
type MessageListResult struct {
	Items []ChatMessage
	Total int
}

// ChatMessage is one messages row for timeline assembly.
type ChatMessage struct {
	ID              string
	SessionID       string
	ParentMessageID string
	TurnID          string
	TurnNumber      int
	SeqInTurn       int
	Role            string
	ContentMarkdown string
	ModelName       string
	TokenIn         int
	TokenOut        int
	// TokenCached is the prompt-cache-hit portion of TokenIn (in-memory only;
	// carried from the stream result to the session_turn recorder). Zero means
	// no cache hit or provider without caching.
	TokenCached      int
	LatencyMS        int
	Status           string
	AttachmentsCount int
	OptionsJSON      string
	ErrorMessage     string
	CreatedAt        string
}

// ToolInvocationView loads fields needed for session timeline tool rows.
type ToolInvocationView struct {
	ID               string
	ToolKey          string
	ToolDisplayName  string
	AgentID          string
	AgentDisplayName string
	SessionID        string
	Source           string
	Status           string
	StartedAt        string
	EndedAt          string
	DurationMS       int
	InputPreview     string
	OutputPreview    string
	ErrorCode        string
	ErrorMessage     string
	MetadataJSON     string
	CreatedAt        string
}

// SkillInvocationView loads skill_invocation + resolved skill display name.
type SkillInvocationView struct {
	ID               string
	SkillID          string
	SkillName        string
	SkillVersion     string
	AgentID          string
	AgentDisplayName string
	SessionID        string
	Status           string
	DurationMS       int
	StartedAt        string
	EndedAt          string
	InputPreview     string
	OutputPreview    string
	ErrorCode        string
	ErrorMessage     string
}

// SessionTimelineItem matches legacy JSON timeline item shape.
type SessionTimelineItem struct {
	ID              string
	Kind            string
	Side            string
	Title           string
	TitleKey        string
	Subtitle        string
	ActorID         string
	ActorName       string
	Status          string
	OccurredAt      string
	DurationMS      int
	ContentMarkdown string
	Preview         string
	DetailJSON      string
	Tags            []string
}

// SessionTimelineSummary aggregates timeline counts.
type SessionTimelineSummary struct {
	Total        int
	MessageCount int
	ToolCount    int
	SkillCount   int
	MCPCount     int
}

// SessionTimeline merges messages / tools / skills for GET timeline API.
type SessionTimeline struct {
	SessionID string
	Items     []SessionTimelineItem
	Summary   SessionTimelineSummary
}

// SessionUpdateFields holds optional fields for a partial session update.
type SessionUpdateFields struct {
	Title           *string
	TagsJSON        *string
	Visibility      *string
	MetadataJSON    *string
	DialogMode      *string
	DefaultProvider *string
	DefaultModel    *string
	Status          *string
	StatusReason    *string
	StatusChangedAt *string
}

// TimelineQuery holds optional pagination and filter parameters for timeline.
type TimelineQuery struct {
	Limit      int
	Offset     int
	KindFilter string
	SortOrder  string
}

// TimelineEventRef is one row key from the merged timeline UNION query.
type TimelineEventRef struct {
	Kind       string
	ID         string
	OccurredAt string
}

type SessionTurn struct {
	ID                  string
	SessionID           string
	RunID               string
	TurnNumber          int
	UserMessageID       string
	AssistantMessageID  string
	OwnerType           string
	AgentID             string
	TeamID              string
	Status              string
	StartedAt           string
	EndedAt             string
	DurationMs          int
	FirstTokenMs        int
	ModelCallCount      int
	ToolCallCount       int
	SkillCallCount      int
	MCPCallCount        int
	InputTokens         int
	OutputTokens        int
	TotalTokens         int
	CachedInputTokens   int
	TotalCostMicroUSD   int64
	FinalProvider       string
	FinalModel          string
	FinalContentPreview string
	ErrorCode           string
	ErrorMessage        string
	MetadataJSON        string
	IdempotencyKey      string
	CreatedAt           string
	UpdatedAt           string
}

type SessionTurnListResult struct {
	Items []SessionTurn
	Total int
}

type SessionTurnUpdateFields struct {
	Status              *string
	EndedAt             *string
	UserMessageID       *string
	AssistantMessageID  *string
	OwnerType           *string
	AgentID             *string
	TeamID              *string
	DurationMs          *int
	FirstTokenMs        *int
	ModelCallCount      *int
	ToolCallCount       *int
	SkillCallCount      *int
	MCPCallCount        *int
	InputTokens         *int
	OutputTokens        *int
	TotalTokens         *int
	CachedInputTokens   *int
	TotalCostMicroUSD   *int64
	FinalProvider       *string
	FinalModel          *string
	FinalContentPreview *string
	ErrorCode           *string
	ErrorMessage        *string
	MetadataJSON        *string
}

// AgentUserKey is a distinct (agent_id, user_id) pair derived from session
// activity. Used by the Sleep-time worker to enumerate consolidation targets.
type AgentUserKey struct {
	AgentID string
	UserID  string
}

// Stability:stable
type SessionReader interface {
	SearchSessions(ctx context.Context, q SessionSearchQuery) (SessionListResult, error)
	GetSessionByID(ctx context.Context, id string) (Session, error)
	GetSessionRevision(ctx context.Context, sessionID string) (int64, error)
	ListSessionsForBatch(ctx context.Context, q SessionSearchQuery) ([]Session, error)
	ListSessionsByIDs(ctx context.Context, ids []string) ([]Session, error)
	// ListActiveAgentUserKeys returns distinct (agent_id, user_id) pairs for
	// sessions that had activity (last_message_at or last_run_at) within the
	// given lookback window. Only non-archived, non-deleted sessions with a
	// non-empty agent_id and user_id are considered. Used by the Sleep-time
	// worker to derive consolidation targets from real session activity
	// instead of env-var configuration.
	ListActiveAgentUserKeys(ctx context.Context, lookbackDays int) ([]AgentUserKey, error)
}

// Stability:stable
type SessionTreeReader interface {
	ListByParentSessionID(ctx context.Context, parentSessionID string) ([]Session, error)

	// GetSessionTree returns the complete session tree (arbitrary depth) rooted
	// at the given spirit session ID. Implementation strategy: one query on
	// root_session_id index, then build the recursive tree in memory.
	GetSessionTree(ctx context.Context, spiritSessionID string) (*SessionTree, error)

	// ListChildSessions returns direct child sessions (single level, non-recursive).
	ListChildSessions(ctx context.Context, parentSessionID string) ([]Session, error)

	// ListTeamAgentSessions returns all agent-type sessions under a team
	// (members and their sub-agents).
	ListTeamAgentSessions(ctx context.Context, teamID string) ([]Session, error)
}

// Stability:stable
type SessionWriter interface {
	CreateSession(ctx context.Context, s Session) (Session, error)
	UpdateSessionTitle(ctx context.Context, id, title string) (Session, error)
	UpdateSession(ctx context.Context, id string, fields SessionUpdateFields) (Session, error)
	RestoreSession(ctx context.Context, id string) (Session, error)
	BumpSessionRevision(ctx context.Context, sessionID string) (int64, error)
	// UpdateSessionMetadataKey atomically sets one key in metadata_json via
	// jsonb_set (S6 swarm CAS): full-document UpdateSession loses concurrent
	// writes to unrelated metadata keys.
	UpdateSessionMetadataKey(ctx context.Context, id, key, value string) error
}

// Stability:evolving（FR-13，2026-10-22：DeleteSessionsByAgentID 返回 skipped）
type SessionMutator interface {
	ArchiveSession(ctx context.Context, id string) (int, error)
	DeleteSession(ctx context.Context, id string) (int, error)
	// DeleteSessionsByAgentID soft-deletes non-active sessions of an agent;
	// running/awaiting_confirmation sessions are skipped and returned.
	DeleteSessionsByAgentID(ctx context.Context, agentID string) (processed int, skipped []string, err error)
	PinSession(ctx context.Context, id string) (Session, error)
	UnpinSession(ctx context.Context, id string) (Session, error)
}

// Stability:stable
type SessionBatchMutator interface {
	ArchiveSessionsByIDs(ctx context.Context, ids []string) (processed int, failed []string, err error)
	DeleteSessionsByIDs(ctx context.Context, ids []string) (processed int, failed []string, err error)
}

// Stability:stable
type MessageReader interface {
	CountMessagesBySession(ctx context.Context, sessionID string) (int, error)
	ListMessagesBySession(ctx context.Context, sessionID string, limit, offset int) ([]ChatMessage, error)
	ListMessagesAfterTurn(ctx context.Context, sessionID string, afterTurn int) ([]ChatMessage, error)
	ListMessagesRecent(ctx context.Context, sessionID string, limit int) ([]ChatMessage, error)
	ListMessagesByIDs(ctx context.Context, sessionID string, ids []string) ([]ChatMessage, error)
}

// Stability:stable
type MessageSearchReader interface {
	ListMessagesByStatus(ctx context.Context, sessionID, status string, limit int) ([]ChatMessage, error)
	SearchMessages(ctx context.Context, q MessageSearchQuery) (MessageSearchResult, error)
	ListMessagesAfterRevision(ctx context.Context, sessionID string, afterRevision int64) ([]ChatMessage, error)
}

// Stability:stable
type MessageWriter interface {
	AppendChatTurn(ctx context.Context, sessionID string, user, assistant ChatMessage) error
	AppendChatMessage(ctx context.Context, sessionID string, msg ChatMessage, bumpModelCall bool) error
	UpdateMessageFeedbackJSON(ctx context.Context, sessionID, messageID, rating, comment string) error
	UpsertChatActivityMessage(ctx context.Context, sessionID string, msg ChatMessage) (bool, error)
}

// Stability:stable
type TimelineReader interface {
	ListTimelineEventRefsPaged(ctx context.Context, sessionID string, q TimelineQuery) ([]TimelineEventRef, int, error)
	ListToolInvocationsByIDs(ctx context.Context, sessionID string, ids []string) ([]ToolInvocationView, error)
	ListSkillInvocationsByIDs(ctx context.Context, sessionID string, ids []string) ([]SkillInvocationView, error)
	LookupAgentDisplayNames(ctx context.Context, agentIDs []string) (map[string]string, error)
}

// Stability:stable
type InvocationReader interface {
	ListToolInvocationsBySession(ctx context.Context, sessionID string, limit int) ([]ToolInvocationView, error)
	ListSkillInvocationsBySession(ctx context.Context, sessionID string, limit int) ([]SkillInvocationView, error)
}

// Stability:stable
type SummaryReader interface {
	MaxSessionSummaryToTurn(ctx context.Context, sessionID string) (int, error)
	ListSessionSummaries(ctx context.Context, sessionID string) ([]SessionSummary, error)
	LatestSessionSummaryTime(ctx context.Context, sessionID string) (string, error)
}

// Stability:stable
type SummaryWriter interface {
	InsertSessionSummary(ctx context.Context, row SessionSummary) error
	// DeleteSessionSummaries removes all rolling summary rows for the session.
	// Used by recursive-merge compression: absorbed prior rows are replaced by
	// a single merged row inside the same transaction.
	DeleteSessionSummaries(ctx context.Context, sessionID string) error
	UpdateSessionListSummary(ctx context.Context, sessionID, summary string) error
	SessionSummaryExists(ctx context.Context, sessionID string, fromTurn, toTurn int) (bool, error)
}

// Stability:stable
type StateRepo interface {
	GetSessionState(ctx context.Context, sessionID string) (map[string]string, error)
	SaveSessionState(ctx context.Context, sessionID string, state map[string]string) error
	PatchSessionState(ctx context.Context, sessionID string, sets map[string]string, deletes []string) error
}

// Stability:stable
type TurnRepo interface {
	CreateSessionTurn(ctx context.Context, turn SessionTurn) (SessionTurn, error)
	UpdateSessionTurn(ctx context.Context, id string, fields SessionTurnUpdateFields) (SessionTurn, error)
	ListSessionTurns(ctx context.Context, sessionID string, limit, offset int) (SessionTurnListResult, error)
	GetSessionTurn(ctx context.Context, id string) (SessionTurn, error)
}

// Stability:evolving
type ContextUpdater interface {
	UpdateRunnerSnapshotJSON(ctx context.Context, sessionID string, snapshotJSON string) error
	UpdateSessionContextFromLLMUsage(ctx context.Context, sessionID string, promptTokens, completionTokens, contextWindow int) error
	UpdateSessionContextAfterCompression(ctx context.Context, sessionID string, estimatedPromptTokens int, contextWindow int) error
	IncrementInvocationCounts(ctx context.Context, sessionID string, toolDelta, mcpDelta, skillDelta int) error
	ApplyMetricsDelta(ctx context.Context, d *SessionMetricsDelta) error
}

// Stability:stable
type CompressRepo interface {
	TryIncrementCompressVersion(ctx context.Context, sessionID string) (oldVersion int64, err error)
	CompressSessionInTx(ctx context.Context, sessionID string, fn func(ctx context.Context) error) error
}

// SessionRepo aggregates all session sub-repositories for Wire binding only.
// Consumers should depend on the specific sub-interface they need.
// 拆分已完成（2026-08-20 注记更正）：子接口（SessionReader / SessionWriter /
// MessageReader / ContextUpdater / CompressRepo 等）已就绪，新代码一律依赖窄接口；
// 本聚合接口仅为 Wire 绑定便利保留，不再计入 COG 债务。
//
// Deprecated: Use fine-grained sub-interfaces (SessionReader, SessionWriter, MessageReader, etc.)
// instead of this aggregate. This interface is retained only for Wire binding convenience.
// Stability:evolving
type SessionRepo interface {
	SessionReader
	SessionTreeReader
	SessionWriter
	SessionMutator
	SessionBatchMutator
	TimelineReader
	InvocationReader
	SummaryReader
	SummaryWriter
	StateRepo
	TurnRepo
	ContextUpdater
	CompressRepo
}

// AgentLookup checks agent existence (decoupled from biz.AgentRepository).
// Stability:evolving
type AgentLookup interface {
	GetAgentByID(ctx context.Context, id string) (struct{}, error)
}

// TeamLookup checks team existence (decoupled from biz.TeamReader).
// Stability:stable
type TeamLookup interface {
	GetTeamByID(ctx context.Context, id string) (struct{}, error)
}

// SessionStatusPublisher emits session status change events to realtime observers (WS).
// Implemented in service layer; injected via constructor.
// Stability:evolving
type SessionStatusPublisher interface {
	PublishSessionStatusChanged(sessionID string, status string, statusReason string, statusChangedAt string)
}

// LogPair is a key-value pair for flow log extra metadata. It mirrors
// biz.LogPair but is declared locally because internal/biz re-exports this
// package (session_reexport.go), so importing internal/biz here would create
// an import cycle.
type LogPair struct {
	Key   string
	Value any
}

// FlowLogWriter abstracts user-visible flow log (流程日志) emission so this
// package does not depend on internal/event (and cannot depend on
// internal/biz's FlowLogWriter due to the re-export import cycle). It mirrors
// biz.FlowLogWriter; the service layer adapts its ProvideFlowLogWriter output
// to this interface. Nil-safe: callers must nil-check before use (tests may
// pass nil).
// Stability:evolving
type FlowLogWriter interface {
	LogFlowStart(ctx context.Context, sessionID, stepID, message string, pairs ...LogPair)
	LogFlowDone(ctx context.Context, sessionID, stepID, message string, pairs ...LogPair)
	LogFlowError(ctx context.Context, sessionID, stepID, message string, pairs ...LogPair)
}

// MetricsUpdatedPublisher emits metrics_updated events to realtime observers (WS).
// Implemented in service layer; injected via constructor.
// Stability:evolving
type MetricsUpdatedPublisher interface {
	PublishMetricsUpdated(sessionID string)
}

// SessionUsecase handles session CRUD + timeline. Chat 写消息经 AppendChat* 等仓储方法，不经 SessionService RPC.
// TECH-DEBT(COG): struct_fields=15, limit=15 (AS-COG-01 biz layer); resolved via sub-usecase decomposition
type SessionUsecase struct {
	sessionReader       SessionReader
	sessionTreeReader   SessionTreeReader
	sessionWriter       SessionWriter
	sessionMutator      SessionMutator
	sessionBatchMutator SessionBatchMutator
	runtimeWriter       SessionRuntimeWriter
	agents              AgentLookup
	teams               TeamLookup
	lg                  loggateway.Logger
	statusPublisher     SessionStatusPublisher
	flowLog             FlowLogWriter

	// cleanup 会话删除/归档的跨模块级联清理回调集合（Stability:internal）。
	// 子字段语义：
	//  - pendingFlusher（89 FR-7）：内存 pending 队列级联清理。DB 侧级联由
	//    cascadeDeleteBySession（pending_queue_entries）负责；内存侧不清理
	//    会被批量 ReplaceAll 复活（FK 违例/幽灵行）。由 service 层注入
	//    runtime.PendingMessageQueue.FlushSession；未注入为 no-op。
	//  - attachmentPurger（T-3，2026-10-26 评审二轮）：会话附件（FS blob +
	//    sidecar）级联清理，仅 Delete 触发——Archive 为可恢复冻结，附件
	//    必须随会话存活。由 wire 注入 artifactUsecase.DeleteBySession。
	// 聚合为子 struct 以守住 AS-COG-01 字段数上限（见上 TECH-DEBT(COG)）。
	cleanup sessionCleanupHooks

	// Sub-usecases (Facade pattern — old callers delegate through these).
	metricsUsecase     *SessionMetricsUsecase
	compressionUsecase *SessionCompressionUsecase
	timelineUsecase    *SessionTimelineUsecase
	messageUsecase     *SessionMessageUsecase
}

// ActivityLister is the local interface for reading Activities.
// This mirrors the former Activity list shape without importing biz.Activity.
// Production wiring uses sessionActivityLister over StepV2Reader.
// Stability:evolving
type ActivityLister interface {
	ListBySessionTurn(ctx context.Context, sessionID, turnID string) ([]ActivityEntry, error)
	ListBySession(ctx context.Context, sessionID string) ([]ActivityEntry, error)
}

// ActivityEntry is the local mirror of biz.Activity for the session package.
// Only the fields needed for ChatMessage conversion are included.
type ActivityEntry struct {
	ID         string
	Kind       string
	Status     string
	SessionID  string
	TurnID     string
	Timestamp  time.Time
	Content    string
	Reasoning  string
	ToolName   string
	ToolResult string
	AgentKey   string
	// NoticeType classifies kind=notice entries (e.g. "memory_recalled",
	// "context_window", "model_router"). Empty for non-notice kinds and for
	// legacy notices without a type. Populated from Activity.Meta["notice_type"]
	// so consumers can filter system-internal notices from user-facing views.
	NoticeType string
}

func NewSessionUsecase(sessions SessionRepo, agents AgentLookup, teams TeamLookup, titleGenerator SessionTitleGenerator, participants SessionParticipantRepository, statusPublisher SessionStatusPublisher, metricsUsecase *SessionMetricsUsecase, runtimeWriter SessionRuntimeWriter, activityReader ActivityLister, lg loggateway.Logger, flowLog FlowLogWriter) *SessionUsecase {
	if titleGenerator == nil {
		titleGenerator = NewNoopSessionTitleGenerator()
	}
	uc := &SessionUsecase{
		sessionReader:       sessions,
		sessionTreeReader:   sessions,
		sessionWriter:       sessions,
		sessionMutator:      sessions,
		sessionBatchMutator: sessions,
		runtimeWriter:       runtimeWriter,
		agents:              agents,
		teams:               teams,
		lg:                  lg,
		statusPublisher:     statusPublisher,
		flowLog:             flowLog,
		metricsUsecase:      metricsUsecase,
	}
	// Create sub-usecases with shared repo references.
	uc.compressionUsecase = NewSessionCompressionUsecase(sessions, sessions, sessions, sessions)
	// Phase 1c-3: Message reads are backed by ActivityLister (steps_v2 adapter),
	// and writes are no-ops (ActivityProjector handles persistence). The messages table is deleted.
	// When activityReader is nil (tests/CLI), a noop lister returns empty results.
	lister := activityReader
	if lister == nil {
		lister = noopActivityLister{}
	}
	activityMsgReader := NewActivityMessageReader(lister)
	uc.timelineUsecase = NewSessionTimelineUsecase(sessions, sessions, activityMsgReader, sessions)
	noopWriter := NewNoopMessageWriter()
	noopStatusWriter := NewNoopMessageStatusWriter()
	uc.messageUsecase = NewSessionMessageUsecase(
		activityMsgReader, // MessageReader
		activityMsgReader, // MessageSearchReader
		noopWriter,        // MessageWriter
		noopStatusWriter,  // MessageStatusWriter
		titleGenerator, sessions, sessions, lg, metricsUsecase, sessions, sessions, participants, flowLog)
	return uc
}

// flowDone emits a user-visible flow log done phase (nil-safe).
func (uc *SessionUsecase) flowDone(ctx context.Context, sessionID, stepID, message string, pairs ...LogPair) {
	if uc == nil || uc.flowLog == nil {
		return
	}
	uc.flowLog.LogFlowDone(ctx, sessionID, stepID, message, pairs...)
}

// flowError emits a user-visible flow log error phase (nil-safe). The error
// message is appended as an "error" extra pair so FlowError.Message is
// populated by the emitter.
func (uc *SessionUsecase) flowError(ctx context.Context, sessionID, stepID, message string, err error, pairs ...LogPair) {
	if uc == nil || uc.flowLog == nil {
		return
	}
	if err != nil {
		pairs = append(pairs, LogPair{Key: "error", Value: err.Error()})
	}
	uc.flowLog.LogFlowError(ctx, sessionID, stepID, message, pairs...)
}

// sessionCleanupHooks 见 SessionUsecase.cleanup 字段注释。
type sessionCleanupHooks struct {
	pendingFlusher   func(sessionID string)
	attachmentPurger func(ctx context.Context, sessionID string) error
}

// SetPendingQueueFlusher 注册可选的内存 pending 队列清理回调（89 FR-7
// 级联清理）。在 Archive/Delete 成功后同步调用；未注入时静默跳过（测试
// 与 CLI 形态的默认）。
func (uc *SessionUsecase) SetPendingQueueFlusher(fn func(sessionID string)) {
	if uc == nil {
		return
	}
	uc.cleanup.pendingFlusher = fn
}

// SetAttachmentPurger 注册可选的会话附件级联清理回调（T-3，2026-10-26
// 评审二轮）。仅在 Delete 成功后调用（Archive 为可恢复冻结，附件保留）；
// 未注入时静默跳过（测试与 CLI 形态的默认）。
func (uc *SessionUsecase) SetAttachmentPurger(fn func(ctx context.Context, sessionID string) error) {
	if uc == nil {
		return
	}
	uc.cleanup.attachmentPurger = fn
}

// flushSessionPending 级联清理内存 pending 队列（含恢复标记）。放在会话锁
// 范围外调用——回调内部（runtime.PendingMessageQueue.FlushSession）只取
// 队列自身互斥，不会与 biz 锁形成环。
func (uc *SessionUsecase) flushSessionPending(sessionID string) {
	if uc == nil || uc.cleanup.pendingFlusher == nil || sessionID == "" {
		return
	}
	uc.cleanup.pendingFlusher(sessionID)
}

// purgeSessionAttachments 级联清理会话附件（FS blob + sidecar）。DB 级联
// 成功后调用；清理失败只告警不回滚——会话行已软删，附件孤儿由后续清理
// 兜底，阻塞/回滚主流程反而放大故障面。
func (uc *SessionUsecase) purgeSessionAttachments(ctx context.Context, sessionID string) {
	if uc == nil || uc.cleanup.attachmentPurger == nil || sessionID == "" {
		return
	}
	if err := uc.cleanup.attachmentPurger(ctx, sessionID); err != nil {
		uc.lg.Warn("session attachment purge failed",
			loggateway.StepID("session.delete"),
			loggateway.Str("session_id", sessionID),
			loggateway.Err(err))
	}
}

func (uc *SessionUsecase) TransitionStatus(ctx context.Context, sessionID string, target SessionStatus, reason SessionStatusReason) error {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return validationErr("session id is required")
	}
	current, err := uc.sessionReader.GetSessionByID(ctx, sessionID)
	if err != nil {
		return err
	}
	// 同状态转换 = 幂等 no-op（目标状态已达成）：不写库、不发事件、不报错。
	// 00:52 会话取证：running→running 重复转换产生大量 Conflict 告警噪音。
	if SessionStatus(current.Status) == target {
		return nil
	}
	machine := NewSessionStatusMachine(SessionStatus(current.Status), SessionStatusReason(current.StatusReason), current.StatusChangedAt)
	if err := machine.TransitionTo(target, reason); err != nil {
		return err
	}
	newStatus := string(machine.Status())
	newReason := string(machine.StatusReason())
	changedAt := machine.ChangedAt()
	// Route status transitions through SessionRuntimeWriter when available,
	// falling back to direct sessionWriter for backward compatibility.
	if uc.runtimeWriter != nil {
		if err := uc.runtimeWriter.TransitionSessionStatus(ctx, sessionID, current.Status, newStatus, newReason, changedAt); err != nil {
			return err
		}
	} else {
		if _, err := uc.sessionWriter.UpdateSession(ctx, sessionID, SessionUpdateFields{
			Status:          &newStatus,
			StatusReason:    &newReason,
			StatusChangedAt: &changedAt,
		}); err != nil {
			return err
		}
	}
	if uc.statusPublisher != nil {
		uc.statusPublisher.PublishSessionStatusChanged(sessionID, newStatus, newReason, changedAt)
	}
	return nil
}

func (uc *SessionUsecase) Search(ctx context.Context, q SessionSearchQuery) (SessionListResult, error) {
	normalizeSessionSearch(&q)
	return uc.sessionReader.SearchSessions(ctx, q)
}

func (uc *SessionUsecase) Get(ctx context.Context, id string) (Session, error) {
	return uc.sessionReader.GetSessionByID(ctx, id)
}

func (uc *SessionUsecase) Create(ctx context.Context, in Session) (Session, error) {
	switch strings.TrimSpace(in.OwnerType) {
	case "team":
		if strings.TrimSpace(in.TeamID) == "" {
			return Session{}, validationErr("team_id is required")
		}
		if _, err := uc.teams.GetTeamByID(ctx, in.TeamID); err != nil {
			if errors.Is(err, shared.ErrNotFound) {
				return Session{}, apierror.NotFound("SESSION", "team not found")
			}
			return Session{}, err
		}
	case "agent", "":
		if strings.TrimSpace(in.AgentID) == "" {
			return Session{}, validationErr("agent_id is required")
		}
		if _, err := uc.agents.GetAgentByID(ctx, in.AgentID); err != nil {
			if errors.Is(err, shared.ErrNotFound) {
				return Session{}, apierror.NotFound("SESSION", "agent not found")
			}
			return Session{}, err
		}
		in.OwnerType = "agent"
	default:
		return Session{}, validationErr("owner_type must be agent or team")
	}
	// Ownership backfill: sessions created without an explicit UserID inherit
	// the caller principal (explicit ctxuser scope or auth user). The confirm
	// gate compares session.UserID against ctxuser.FromContext, so an empty
	// owner makes every tool confirmation fail with 403.
	if strings.TrimSpace(in.UserID) == "" {
		if uid := ctxuser.FromContext(ctx); uid != ctxuser.DefaultUserID {
			in.UserID = uid
			uc.lg.Info("session user_id backfilled from caller principal",
				loggateway.StepID("session.create"),
				loggateway.Str("user_id", uid),
				loggateway.Str("owner_type", in.OwnerType),
				loggateway.Str("agent_id", in.AgentID),
				loggateway.Str("team_id", in.TeamID),
			)
		} else {
			// K2-adjacent: an ownerless session passes creation but every tool
			// confirmation on it will 403 — surface loudly for troubleshooting.
			uc.lg.Warn("session created without owner user_id: no auth principal in context, tool confirmations will fail the ownership check",
				loggateway.StepID("session.create"),
				loggateway.Str("owner_type", in.OwnerType),
				loggateway.Str("agent_id", in.AgentID),
				loggateway.Str("team_id", in.TeamID),
			)
		}
	}
	in.ID = uuid.NewString()
	created, err := uc.sessionWriter.CreateSession(ctx, in)
	createPairs := []LogPair{
		{Key: "session_id", Value: in.ID},
		{Key: "agent_id", Value: in.AgentID},
	}
	if in.TeamID != "" {
		createPairs = append(createPairs, LogPair{Key: "team_id", Value: in.TeamID})
	}
	if err != nil {
		uc.flowError(ctx, in.ID, "session.create", "会话创建失败", err, createPairs...)
		return Session{}, err
	}
	uc.flowDone(ctx, created.ID, "session.create", "会话已创建", createPairs...)
	return created, nil
}

func (uc *SessionUsecase) Rename(ctx context.Context, id, title string) (Session, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return Session{}, validationErr("title is required")
	}
	updated, err := uc.sessionWriter.UpdateSessionTitle(ctx, id, title)
	if err != nil {
		uc.flowError(ctx, id, "session.rename", "会话重命名失败", err, LogPair{Key: "session_id", Value: id})
		return Session{}, err
	}
	uc.flowDone(ctx, id, "session.rename", "会话已重命名",
		LogPair{Key: "session_id", Value: id}, LogPair{Key: "title", Value: title})
	return updated, nil
}

func (uc *SessionUsecase) Update(ctx context.Context, id string, fields SessionUpdateFields) (Session, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Session{}, validationErr("session id is required")
	}
	if fields.Title != nil {
		v := strings.TrimSpace(*fields.Title)
		fields.Title = &v
	}
	return uc.sessionWriter.UpdateSession(ctx, id, fields)
}

// UpdateMetadataKey atomically sets a single metadata_json key (S6 swarm CAS).
// Key must be a non-empty top-level metadata field name; callers needing
// multi-key updates must keep using Update (full document).
func (uc *SessionUsecase) UpdateMetadataKey(ctx context.Context, id, key, value string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return validationErr("session id is required")
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return validationErr("metadata key is required")
	}
	return uc.sessionWriter.UpdateSessionMetadataKey(ctx, id, key, value)
}

func (uc *SessionUsecase) Restore(ctx context.Context, id string) (Session, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Session{}, validationErr("session id is required")
	}
	return uc.sessionWriter.RestoreSession(ctx, id)
}

// sessionMetadataPatcher is an optional repo extension that applies key-level
// metadata changes atomically in the database (B6).
type sessionMetadataPatcher interface {
	PatchSessionMetadata(ctx context.Context, id string, merge map[string]json.RawMessage, appendArrays map[string]json.RawMessage) error
}

// PatchMetadata merges top-level keys (mergeJSON, a JSON object) and appends to
// top-level arrays (appendJSON, a JSON object of arrays) in metadata_json
// without rewriting unrelated keys — concurrent writers no longer clobber
// each other the way read-modify-write of the whole document does (B6).
func (uc *SessionUsecase) PatchMetadata(ctx context.Context, id, mergeJSON, appendJSON string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return validationErr("session id is required")
	}
	merge, err := parseMetadataObject(mergeJSON, "metadata_merge_json")
	if err != nil {
		return err
	}
	appendArrays, err := parseMetadataObject(appendJSON, "metadata_append_json")
	if err != nil {
		return err
	}
	for k, v := range appendArrays {
		var arr []json.RawMessage
		if json.Unmarshal(v, &arr) != nil {
			return validationErr(fmt.Sprintf("metadata_append_json.%s must be an array", k))
		}
	}
	if len(merge) == 0 && len(appendArrays) == 0 {
		return nil
	}
	p, ok := uc.sessionWriter.(sessionMetadataPatcher)
	if !ok {
		return apierror.Internal("SESSION", "metadata patch not supported by session store")
	}
	return p.PatchSessionMetadata(ctx, id, merge, appendArrays)
}

func parseMetadataObject(raw, field string) (map[string]json.RawMessage, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return nil, validationErr(field + " must be a JSON object")
	}
	for k := range out {
		if strings.TrimSpace(k) == "" {
			return nil, validationErr(field + " keys must be non-empty")
		}
	}
	return out, nil
}

func (uc *SessionUsecase) Archive(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return validationErr("session id is required")
	}
	sess, err := uc.sessionReader.GetSessionByID(ctx, id)
	if err != nil {
		return err
	}
	if IsProtectedStatus(SessionStatus(sess.Status)) {
		return apierror.Conflict("SESSION", fmt.Sprintf("session is %s, cannot archive", sess.Status))
	}
	n, err := uc.sessionMutator.ArchiveSession(ctx, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return apierror.NotFound("SESSION", id)
	}
	// 89 FR-7：归档即冻结——内存 pending（含重启恢复标记）同步清空，未消费
	// 追问不再随下一条消息幽灵派发；持久行随队列批量 ReplaceAll 收敛删除。
	uc.flushSessionPending(id)
	return nil
}

// deletedSessionReader is an optional repo extension for reading trashed
// sessions during RestoreSession authorization checks.
type deletedSessionReader interface {
	GetSessionByIDIncludingDeleted(ctx context.Context, id string) (Session, error)
}

// sessionTrashPurger is an optional repo extension for permanently purging
// expired recycle-bin sessions.
type sessionTrashPurger interface {
	PurgeDeletedSessionsBefore(ctx context.Context, cutoffRFC3339 string, limit int) ([]string, error)
}

// GetIncludingDeleted returns a session even if it is soft-deleted in the recycle bin.
func (uc *SessionUsecase) GetIncludingDeleted(ctx context.Context, id string) (Session, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Session{}, validationErr("session id is required")
	}
	if r, ok := uc.sessionReader.(deletedSessionReader); ok {
		return r.GetSessionByIDIncludingDeleted(ctx, id)
	}
	return uc.sessionReader.GetSessionByID(ctx, id)
}

// PurgeExpiredTrash permanently deletes trashed sessions older than retentionDays
// and cleans up their attachment blobs.
func (uc *SessionUsecase) PurgeExpiredTrash(ctx context.Context, retentionDays, limit int) (int, error) {
	if retentionDays <= 0 {
		retentionDays = 30
	}
	purger, ok := uc.sessionMutator.(sessionTrashPurger)
	if !ok {
		return 0, nil
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -retentionDays).Format(time.RFC3339)
	ids, err := purger.PurgeDeletedSessionsBefore(ctx, cutoff, limit)
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		uc.purgeSessionAttachments(ctx, id)
	}
	return len(ids), nil
}

func (uc *SessionUsecase) Delete(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return validationErr("session id is required")
	}
	sess, err := uc.sessionReader.GetSessionByID(ctx, id)
	if err != nil {
		uc.flowError(ctx, id, "session.delete", "会话删除失败", err, LogPair{Key: "session_id", Value: id})
		return err
	}
	if IsProtectedStatus(SessionStatus(sess.Status)) {
		err := apierror.Conflict("SESSION", fmt.Sprintf("session is %s, cannot delete", sess.Status))
		uc.flowError(ctx, id, "session.delete", "会话删除失败", err,
			LogPair{Key: "session_id", Value: id}, LogPair{Key: "agent_id", Value: sess.AgentID})
		return err
	}
	n, err := uc.sessionMutator.DeleteSession(ctx, id)
	if err != nil {
		uc.flowError(ctx, id, "session.delete", "会话删除失败", err,
			LogPair{Key: "session_id", Value: id}, LogPair{Key: "agent_id", Value: sess.AgentID})
		return err
	}
	if n == 0 {
		err := apierror.NotFound("SESSION", id)
		uc.flowError(ctx, id, "session.delete", "会话删除失败", err,
			LogPair{Key: "session_id", Value: id}, LogPair{Key: "agent_id", Value: sess.AgentID})
		return err
	}
	// 89 FR-7：内存队列同步清空，避免软删后队列中仍有待执行条目。
	uc.flushSessionPending(id)
	// A1 真回收站语义：软删除保留会话历史与附件以便 Restore 完整恢复；
	// 附件随 PurgeExpiredTrash 永久清理时一并回收。
	uc.flowDone(ctx, id, "session.delete", "会话已移入回收站",
		LogPair{Key: "session_id", Value: id}, LogPair{Key: "agent_id", Value: sess.AgentID})
	return nil
}

// DeleteByAgent deletes all non-active sessions of an agent. FR-13：活跃
// 会话（running/awaiting_confirmation）跳删并返回 skipped，供调用方留证。
func (uc *SessionUsecase) DeleteByAgent(ctx context.Context, agentID string) (int, []string, error) {
	if strings.TrimSpace(agentID) == "" {
		return 0, nil, validationErr("agent_id is required")
	}
	return uc.sessionMutator.DeleteSessionsByAgentID(ctx, agentID)
}

func (uc *SessionUsecase) ListChildSessions(ctx context.Context, parentSessionID string) ([]Session, error) {
	parentSessionID = strings.TrimSpace(parentSessionID)
	if parentSessionID == "" {
		return nil, validationErr("parent_session_id is required")
	}
	return uc.sessionTreeReader.ListByParentSessionID(ctx, parentSessionID)
}

// GetSessionTree returns the complete recursive session tree rooted at a spirit
// session (Phase B-1). Delegates to SessionTreeReader.GetSessionTree.
func (uc *SessionUsecase) GetSessionTree(ctx context.Context, spiritSessionID string) (*SessionTree, error) {
	spiritSessionID = strings.TrimSpace(spiritSessionID)
	if spiritSessionID == "" {
		return nil, validationErr("spirit_session_id is required")
	}
	return uc.sessionTreeReader.GetSessionTree(ctx, spiritSessionID)
}
