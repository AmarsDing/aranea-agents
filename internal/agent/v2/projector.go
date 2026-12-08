package v2

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/event"
	"aranea-agents/internal/streamgen"
	"aranea-agents/pkg/loggateway"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	trpcevent "trpc.group/trpc-go/trpc-agent-go/event"
	trpcmodel "trpc.group/trpc-go/trpc-agent-go/model"
)

// SequencerPublisher is the publish sink for v2 events.
// Implemented by *Sequencer and the test capturingSequencer.
type SequencerPublisher interface {
	Publish(ctx context.Context, e biz.Event)
}

// SeqAssigner allocates monotonic Seq values per spirit session.
// Implemented by *defaultSeqAssigner in this package.
type SeqAssigner interface {
	NextSeq(spiritSessionID string) int64
	// RestoreAtLeast raises the counter so the next NextSeq is > minSeq.
	// Used after process restart to avoid reusing Seq values already in DB (B-06).
	RestoreAtLeast(spiritSessionID string, minSeq int64)
	// NextTurnSeq allocates the per-session TURN seq (R4-Q3: turns_v2.seq is a
	// per-session turn counter 1,2,3…, independent of the shared step counter).
	NextTurnSeq(spiritSessionID string) int64
	// RestoreTurnSeqAtLeast raises the turn counter so the next NextTurnSeq is
	// > minSeq. Call with MAX(seq) from turns_v2 after process restart.
	RestoreTurnSeqAtLeast(spiritSessionID string, minSeq int64)
}

// stepCheckpointInterval 流式 checkpoint 节流间隔：每个 step 至多每秒广播一次
// 携带累积内容的 step.updated。
const stepCheckpointInterval = time.Second

// stepCheckpointState 记录单 step 的 checkpoint 节流状态。
type stepCheckpointState struct {
	lastAt  time.Time
	pending int // 距上次 checkpoint 新累积的字节数
}

// ActivityProjector projects runtime callbacks into v2 events.
//
// It owns the BeginStep lifecycle: a step is created via BeginStep, streamed
// via OnReasoningDelta/OnTextDelta, and finalized via OnReasoningDone/OnTextDone
// or OnToolResult. All events are constructed via biz factory functions
// (internal/biz/event_factory.go) — struct literals are forbidden because the
// event fields are unexported.
//
// The projector is single-threaded per turn: callers must not invoke callbacks
// for the same turn concurrently. The mutex only protects the activeStep map
// (which may be read by ProcessEvent from a different goroutine).
type ActivityProjector struct {
	seq        SequencerPublisher
	seqAsg     SeqAssigner
	lg         loggateway.Logger
	mu         sync.Mutex
	activeStep map[string]*biz.Step // stepID → step
	// stepCkpt 流式 checkpoint 节流状态（stepID → 节流状态）。
	// P3-resume（2026-08-20 流式文本空洞修复）：流式期间把 delta 累积进
	// step 实体并按节流广播 step.updated（携带累积 Content/Reasoning、
	// Version++），经 sequencer 常管异步落库。此前流式期间 DB 中 step 内容
	// 恒为空（仅 completeStep 一次性落库），前端刷新后 hydrate 到空壳、
	// 只剩刷新后的 delta 尾巴，直到 step.completed 才自愈。checkpoint 让
	// 刷新后 hydrate 拿到 ≤1s 前的快照，且下一次 checkpoint 的全量快照
	// 会纠正重连后 delta 续传的错位。
	stepCkpt    map[string]*stepCheckpointState
	activeTurn  map[string]*biz.Turn // turnID → turn (for OnTurnEnd)
	activeTask  map[string]*biz.Task // taskID → task (root only, for OnTurnEnd)
	stepCounter atomic.Int64
	// turnStarted/turnEnded/errorProjected track the per-turn projection
	// lifecycle for ProjectTurnFailure (2026-08-19 no-reply incident fix):
	// failure paths outside the stream consumer must be able to materialize
	// task+turn (when the consumer never ran), emit exactly one error step,
	// and finalize an open turn — without duplicating what the consumer
	// already projected. All three are guarded by mu.
	turnStarted    bool
	turnEnded      bool
	errorProjected bool
	// turnFailed is set by ProjectTurnFailure when it (rather than the stream
	// consumer) finalizes the turn: OnTurnEnd then emits the terminal events
	// with failed status instead of completed. Set/read under mu.
	turnFailed bool
	// factory 是创建此 projector 的 ProjectorFactory 引用（可能为 nil）。
	// 用于 OnTurnEnd 查询 HasTeamDispatch 决定是否延迟 task.completed。
	// 2026-07-04 问题 P5/D1 修复。
	factory *ProjectorFactory

	// === Per-turn ProcessEvent state ===
	// meta is the ProjectMeta for the current turn, set by OnTurnStart.
	// NOTE (M5, 2026-10-18): ProcessEvent must never write to p.meta — it is
	// read concurrently by ActivityEmitter methods (EmitNotice/EmitConfirm)
	// running on plugin goroutines during the LLM call. The resolved event
	// author lives in eventAgentKey below; use eventMeta()/currentAgentKey()
	// inside the dispatch subtree.
	meta ProjectMeta
	// eventAgentKey is the resolved member-agent key for the event currently
	// being dispatched by ProcessEvent (graph mode: events from several
	// member agents flow through one projector). Written only by the stream
	// consumer goroutine (sequential), so no lock is required; reset to "" on
	// ProcessEvent exit. Replaces the old p.meta.AgentKey swap+defer-restore,
	// which data-raced with ActivityEmitter readers.
	eventAgentKey string
	// runtimeInvocationID 是本 turn 对应框架 run 的真实 invocation id
	// （trpc 出库后框架 uuid ≠ 应用 turn id），由 ProcessEvent 自首条根事件
	// 捕获（mu 保护），随 turn 终态 Upsert 落库 turns_v2.runtime_invocation_id，
	// 供 session fork 的 FindTurnEventBoundary 匹配事件边界。
	runtimeInvocationID string
	// thinkingStepIDs maps agentKey → stepID of the current thinking step
	// (lazily created on the first reasoning delta, finalized on OnReasoningDone).
	//
	// 2026-07-04 问题 1 根因 2 修复：Graph 模式下多个 member agent 共享同一
	// turn，per-turn 单值 thinkingStepID 会导致后续 member 复用首个 member 的
	// thinking step。改为 per-agentKey map 让每个 member agent 拥有独立的
	// thinking step。
	thinkingStepIDs map[string]string
	// replyStepIDs maps agentKey → stepID of the current reply step
	// (lazily created on the first text delta, finalized on OnTextDone).
	// 同 thinkingStepIDs，per-agentKey 隔离避免 member 间复用。
	replyStepIDs map[string]string
	// toolCallSteps maps model tool_call_id → v2 stepID, for correlating
	// tool response events back to the action step created by OnToolCall.
	toolCallSteps map[string]string
	// memberToolCalls tracks per-member tool call counts observed during the
	// turn. Used by stream_consumer for team run step persistence.
	memberToolCalls map[string]int
	// stepGeneration 记录每个流式 step 最近应用的 LLM 代际标记（W-1，
	// 2026-10-26 评审二轮）：活性重连的新 attempt 携带新 GenerationID 从头
	// 重发内容，代际变化时截断该 step 已累积的半截文本并强制发布一次
	// step.updated 快照（否则同一 step 上两个 attempt 的片段纯 append 成
	// 整段重复，checkpoint 落库/前端展示双重污染）。
	stepGeneration map[string]string
}

// NewActivityProjector constructs an ActivityProjector.
// seq and seqAsg may be nil for compile-check scenarios (e.g. the Task 13
// skipped test); callbacks no-op when the sequencer is nil.
func NewActivityProjector(seq SequencerPublisher, seqAsg SeqAssigner, lg loggateway.Logger) *ActivityProjector {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &ActivityProjector{
		seq:             seq,
		seqAsg:          seqAsg,
		lg:              lg.With(loggateway.Domain("projector_v2")),
		activeStep:      make(map[string]*biz.Step),
		activeTurn:      make(map[string]*biz.Turn),
		activeTask:      make(map[string]*biz.Task),
		thinkingStepIDs: make(map[string]string),
		replyStepIDs:    make(map[string]string),
		toolCallSteps:   make(map[string]string),
		memberToolCalls: make(map[string]int),
		stepCkpt:        make(map[string]*stepCheckpointState),
		stepGeneration:  make(map[string]string),
	}
}

// ProjectorFactory creates per-turn ActivityProjector instances that share
// the singleton Sequencer + SeqAssigner (so Seq allocation remains globally
// monotonic per spirit session) while isolating per-turn streaming state.
//
// 2026-07-04 问题 4 根因修复：spirit turn 和 team member turn 是并发关系
// （team AutoStart 通过 safego.Go 异步启动），共享单个 ActivityProjector
// 单例时，team member turn 的 Reset()+Configure() 会清空 spirit turn 进行
// 中的活跃状态（activeStep/activeTurn/activeTask/meta/thinkingStepIDs 等），
// 导致 spirit turn 后续事件（reply delta）被错误归因到 member session。
// 改为每次 turn 创建独立 Projector 实例，Sequencer 仍为单例（共享发布管道
// 与全局 SeqAssigner）。
//
// 2026-07-04 问题 P5/D1 修复：新增 teamDispatched 跟踪表，记录哪些 task
// 已派发了 team。OnTurnEnd 据此决定是否延迟 task.completed（等 synthesis
// turn 完成后再发）。
type ProjectorFactory struct {
	seq    SequencerPublisher
	seqAsg SeqAssigner
	lg     loggateway.Logger
	// taskReader 用于 synthesis/cancelled 兜底路径回读父 Task 的
	// CreatedAt/Seq/UserMessage/SessionID（见 terminalTask）。可为 nil
	// （测试/编译检查场景），读取失败时回退最小载荷。
	taskReader biz.TaskV2Reader
	// teamDispatched 跟踪哪些 taskID 已派发 team（system-push 模式）。
	// key=taskID, value=true。由 PlanExecutor.dispatchStep 调用 MarkTeamDispatched。
	// OnTurnEnd 检查此表决定是否延迟 task.completed。
	teamDispatched sync.Map
	// seqRestored tracks spirit sessions whose SeqAssigner was restored from DB
	// in this process (B-06). Avoids re-querying MaxSeq on every turn.
	seqRestored sync.Map
}

// NewProjectorFactory constructs a factory that produces per-turn
// ActivityProjector instances. seq and seqAsg are shared across all turns
// produced by this factory; taskReader is used by OnTurnEnd fallback paths to
// read back immutable parent-task fields; lg may be nil (defaults to Noop).
func NewProjectorFactory(seq SequencerPublisher, seqAsg SeqAssigner, taskReader biz.TaskV2Reader, lg loggateway.Logger) *ProjectorFactory {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &ProjectorFactory{seq: seq, seqAsg: seqAsg, taskReader: taskReader, lg: lg}
}

// MarkTeamDispatched 标记一个 task 已派发 team。
// 由 PlanExecutor.dispatchStep 在 Orchestrate 成功后调用。
// 2026-07-04 问题 P5/D1 修复：让 OnTurnEnd 知道此 task 有 team 在异步执行，
// 不应立即发 task.completed，而应等 synthesis turn 完成后再发。
func (f *ProjectorFactory) MarkTeamDispatched(taskID string) {
	if f == nil || taskID == "" {
		return
	}
	f.teamDispatched.Store(taskID, true)
}

// HasTeamDispatch 检查一个 task 是否已派发 team。
// 由 ActivityProjector.OnTurnEnd 调用决定是否延迟 task.completed。
func (f *ProjectorFactory) HasTeamDispatch(taskID string) bool {
	if f == nil || taskID == "" {
		return false
	}
	v, ok := f.teamDispatched.Load(taskID)
	return ok && v.(bool)
}

// ClearTeamDispatch 清除 task 的 team 派发标记。
// 由 synthesis turn 的 OnTurnEnd 在发出 task.completed 后调用。
func (f *ProjectorFactory) ClearTeamDispatch(taskID string) {
	if f == nil || taskID == "" {
		return
	}
	f.teamDispatched.Delete(taskID)
}

// NewProjector returns a fresh ActivityProjector bound to the factory's
// singleton Sequencer + SeqAssigner. Per-turn state (activeStep/meta/etc)
// is isolated per instance. Returns nil when the factory itself is nil
// (callers must handle nil gracefully).
func (f *ProjectorFactory) NewProjector() *ActivityProjector {
	if f == nil {
		return nil
	}
	p := NewActivityProjector(f.seq, f.seqAsg, f.lg)
	p.factory = f // 2026-07-04 问题 P5/D1: 注入 factory 引用供 OnTurnEnd 查询
	return p
}

// Seq returns the underlying SequencerPublisher (may be nil).
// Allows service-layer structs to publish v2 events via the sequencer
// (persist + WS) instead of bare eventBus.Publish (WS only).
// 2026-07-04 问题 C5 修复：暴露 seq 让 service 层的 Notice step 事件
// 经过 sequencer 持久化，避免刷新后丢失。
func (f *ProjectorFactory) Seq() SequencerPublisher {
	if f == nil {
		return nil
	}
	return f.seq
}

// SetSeqWatermarkLoader lets the shared SeqAssigner restore each session's
// counters from persisted high-water marks on first allocation, so no entry
// point (clarify gate, notices, resumed members…) can allocate from 1 after a
// restart by forgetting RestoreSeqIfNeeded. No-op for assigners without
// SeqWatermarkAware.
func (f *ProjectorFactory) SetSeqWatermarkLoader(loader SeqWatermarkLoader) {
	if f == nil || f.seqAsg == nil {
		return
	}
	if aw, ok := f.seqAsg.(SeqWatermarkAware); ok {
		aw.SetWatermarkLoader(loader)
	}
}

// RestoreSeqIfNeeded raises the shared SeqAssigner so the next NextSeq for
// spiritSessionID is > maxSeqFromDB. Idempotent per process/session (B-06).
func (f *ProjectorFactory) RestoreSeqIfNeeded(spiritSessionID string, maxSeqFromDB int64) {
	if f == nil || f.seqAsg == nil || spiritSessionID == "" || maxSeqFromDB <= 0 {
		return
	}
	if _, loaded := f.seqRestored.LoadOrStore(spiritSessionID, true); loaded {
		return
	}
	f.seqAsg.RestoreAtLeast(spiritSessionID, maxSeqFromDB)
}

// AllocateNextSeq allocates the next shared per-session domain seq from the
// same counter used for steps/tasks inside the projector. Exposed for
// service-layer entity creation that bypasses the projector (the clarification
// gate creates its Task/Step directly). H2 (2026-10-18): replaces the
// hardcoded Seq=1 so task/step seqs stay session-monotonic.
func (f *ProjectorFactory) AllocateNextSeq(spiritSessionID string) int64 {
	if f == nil || f.seqAsg == nil {
		return 0
	}
	return f.seqAsg.NextSeq(spiritSessionID)
}

// RestoreTurnSeqIfNeeded raises the dedicated turn counter so the next
// NextTurnSeq for spiritSessionID is > maxTurnSeqFromDB (R4-Q3, mirrors
// RestoreSeqIfNeeded for the shared counter). Shares the per-process
// seqRestored gate: turn and step maxima are restored at the same call site.
func (f *ProjectorFactory) RestoreTurnSeqIfNeeded(spiritSessionID string, maxTurnSeqFromDB int64) {
	if f == nil || f.seqAsg == nil || spiritSessionID == "" || maxTurnSeqFromDB <= 0 {
		return
	}
	f.seqAsg.RestoreTurnSeqAtLeast(spiritSessionID, maxTurnSeqFromDB)
}

// OnTurnStart emits task.created (root turns only) followed by turn.started.
// A "root turn" is one with an empty TeamStageID (i.e. the spirit-level turn,
// not a team member sub-turn). Root turns own the Task entity lifecycle.
//
// OnTurnStart also stores the ProjectMeta for ProcessEvent and resets per-turn
// ProcessEvent state (thinkingStepID, replyStepID, toolCallSteps).
//
// System-push continuation turns (meta.ParentTaskID != "") attach the new Turn
// to the existing Task ID without creating a new Task or emitting task events.
// The existing Task's state machine is owned by the original user-input turn.
func (p *ActivityProjector) OnTurnStart(ctx context.Context, meta ProjectMeta) {
	// System-push continuation: point TaskID at the inherited parent so
	// subsequent step/turn emission correctly parents child steps under the
	// existing Task. Resolve before publishing p.meta under p.mu so concurrent
	// readers never observe a half-initialized meta.
	if meta.ParentTaskID != "" {
		meta.TaskID = meta.ParentTaskID
	}
	// Store meta + reset per-turn ProcessEvent state under p.mu regardless of
	// seq, so that a projector with a nil sequencer still accepts configuration
	// without panicking and concurrent readers never race with map resets.
	p.mu.Lock()
	p.thinkingStepIDs = make(map[string]string)
	p.replyStepIDs = make(map[string]string)
	p.toolCallSteps = make(map[string]string)
	p.memberToolCalls = make(map[string]int)
	p.meta = meta
	p.turnStarted = true
	p.turnEnded = false
	p.errorProjected = false
	p.runtimeInvocationID = ""
	p.mu.Unlock()

	if p.seq == nil {
		return
	}
	// System-push continuation: attach the Turn to the existing Task without
	// creating a new Task or emitting task.created. The new Turn will be
	// parented under meta.ParentTaskID (resolved above).
	if meta.ParentTaskID != "" {
		// ParentTaskID already assigned to meta.TaskID above.
	} else if meta.TeamStageID == "" {
		task := meta.newTask(meta.TaskID, biz.TaskStatusRunning, meta.TaskContent)
		if p.seqAsg != nil {
			// H2 (2026-10-18 review): fresh tasks take a domain Seq from the
			// shared per-session counter (same space as steps). Seq was always
			// 0 before, breaking Seq-ordered consumers (frontend getSessionTasks
			// sort, biz/task_resume.go ordering) per the schema's stated intent
			// ("Sequence within session, monotonic").
			task.Seq = p.seqAsg.NextSeq(meta.SpiritSessionID)
		}
		p.mu.Lock()
		p.activeTask[meta.TaskID] = &task
		p.mu.Unlock()
		p.seq.Publish(ctx, biz.NewTaskCreatedEvent(task))
	}
	var seq int64
	if p.seqAsg != nil {
		// R4-Q3: turn seq comes from the dedicated per-session turn counter,
		// not the shared counter consumed by steps — turns within one session
		// are numbered 1,2,3… regardless of how many steps each turn emits.
		// Keyed by session_id (member turns count in their own member
		// session); falls back to spirit session when SessionID is empty.
		turnSeqKey := meta.SessionID
		if turnSeqKey == "" {
			turnSeqKey = meta.SpiritSessionID
		}
		seq = p.seqAsg.NextTurnSeq(turnSeqKey)
	}
	turn := meta.newTurn(meta.TurnID, seq)
	p.mu.Lock()
	p.activeTurn[meta.TurnID] = &turn
	p.mu.Unlock()
	p.seq.Publish(ctx, biz.NewTurnStartedEvent(turn))
}

// captureRuntimeInvocationID 记录本 turn 框架 run 的真实 invocation id
// （仅首条根事件生效），写入 activeTurn 使后续 turn 终态 Upsert 携带落库。
// 空 activeTurn（OnTurnStart 之前的乱序事件）安全 no-op。
func (p *ActivityProjector) captureRuntimeInvocationID(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.runtimeInvocationID != "" {
		return
	}
	p.runtimeInvocationID = id
	if t := p.activeTurn[p.meta.TurnID]; t != nil {
		t.RuntimeInvocationID = id
	}
}

// Configure sets the ProjectMeta for the current turn WITHOUT emitting events.
// Used by chat_orchestrator to pre-configure the projector before LLM invocation
// so that plugins/hooks can emit notice/confirm events during the call.
// OnTurnStart (called later by the stream consumer) will emit task.created and
// turn.started events and reset per-turn streaming state.
func (p *ActivityProjector) Configure(meta ProjectMeta) {
	p.mu.Lock()
	p.meta = meta
	p.mu.Unlock()
}

// snapshotMeta returns a race-free copy of p.meta under p.mu.
func (p *ActivityProjector) snapshotMeta() ProjectMeta {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.meta
}

// === ActivityEmitter interface (biz.ActivityEmitter) ===
//
// These methods allow plugins/hooks (cost_guard, model_router, tool_confirmation)
// to emit notice/confirm events via the projector without importing the agent
// package. The projector is injected into the context via biz.WithActivityEmitter.

// EmitNotice creates a notice step and immediately completes it. The step
// carries NoticeType metadata for frontend rendering. Implements biz.ActivityEmitter.
func (p *ActivityProjector) EmitNotice(ctx context.Context, content, noticeType string) error {
	if p == nil || p.seq == nil {
		return nil
	}
	meta := p.snapshotMeta()
	if meta.TaskID == "" {
		return nil
	}
	// Inline step creation (instead of BeginStep) so NoticeType is set before
	// the StepCreatedEvent is published — the frontend needs it for rendering.
	// Seq is allocated immediately from SeqAssigner to ensure notice steps get
	// a monotonic Seq (consistent with BeginStep) for correct frontend ordering.
	n := p.stepCounter.Add(1)
	stepID := meta.TurnID + "-s" + strconv.Itoa(int(n))
	var seq int64
	if p.seqAsg != nil {
		seq = p.seqAsg.NextSeq(meta.SpiritSessionID)
	}
	step := meta.newStep(stepID, biz.StepKindNotice, seq)
	step.NoticeType = noticeType
	step.Content = content
	p.mu.Lock()
	p.activeStep[stepID] = &step
	p.mu.Unlock()
	p.seq.Publish(ctx, biz.NewStepCreatedEvent(step))
	p.completeStep(ctx, stepID, "", nil)
	return nil
}

// EmitConfirmRequest creates a confirm step with status=tool_blocked and
// returns the step ID for later result correlation via EmitConfirmResult.
// The step stays in tool_blocked until the user responds. Implements
// biz.ActivityEmitter.
func (p *ActivityProjector) EmitConfirmRequest(ctx context.Context, params biz.ActivityConfirmParams) (string, error) {
	if p == nil || p.seq == nil {
		return "", nil
	}
	meta := p.snapshotMeta()
	if meta.TaskID == "" {
		return "", nil
	}
	stepID := p.BeginStep(ctx, meta, biz.StepKindConfirm)
	p.mu.Lock()
	step, ok := p.activeStep[stepID]
	var stepCopy biz.Step
	if ok {
		step.ToolName = params.ToolName
		step.ToolArgs = sanitizeRawJSON([]byte(params.ToolArguments))
		step.Content = params.Content
		step.Danger = params.Danger
		// Stored so ConfirmActivity routes the decision to this specific
		// tool call's await channel when parallel confirmations are in
		// flight (BUG-02, chat-e2e-20260823).
		step.ToolCallID = params.ToolCallID
		step.Status = biz.StepStatusToolBlocked
		// Team mode: attribute the confirm step to the member agent that
		// triggered it (hook passes its own agent key); otherwise the step
		// would inherit the anchor key from the base meta and the frontend
		// could not attach it to the member's activity panel.
		if k := strings.TrimSpace(params.AuthorAgentKey); k != "" {
			step.AuthorAgentKey = k
		}
		step.Version++
		stepCopy = *step
	}
	p.mu.Unlock()
	if ok {
		p.seq.Publish(ctx, biz.NewStepUpdatedEvent(stepCopy))
	}
	return stepID, nil
}

// EmitConfirmResult updates a confirm step with the user's response:
// approved → completed, denied → cancelled. Returns an error if the step ID
// is not found or is not a confirm step. Implements biz.ActivityEmitter.
func (p *ActivityProjector) EmitConfirmResult(ctx context.Context, stepID string, approved bool) error {
	if p == nil || p.seq == nil {
		return nil
	}
	now := time.Now()
	p.mu.Lock()
	step, ok := p.activeStep[stepID]
	if !ok {
		p.mu.Unlock()
		return fmt.Errorf("confirm step not found: %s", stepID)
	}
	if step.Kind != biz.StepKindConfirm {
		p.mu.Unlock()
		return fmt.Errorf("expected confirm kind, got %s", step.Kind)
	}
	if approved {
		step.Status = biz.StepStatusCompleted
	} else {
		step.Status = biz.StepStatusCancelled
	}
	step.CompletedAt = &now
	step.Version++
	delete(p.activeStep, stepID)
	p.mu.Unlock()
	p.seq.Publish(ctx, biz.NewStepCompletedEvent(*step))
	return nil
}

// ConfirmTimeoutErrorCode is the ToolErrorCode set on confirm steps that
// expired without a user response. The frontend renders these as "已超时"
// instead of "已拒绝".
const ConfirmTimeoutErrorCode = "confirm_timeout"

// ConfirmTimeoutRetryErrorCode is set when the first confirmation wait expired
// and the runtime is re-issuing the card. The UI must not treat this as a
// silent cancel of the whole step.
const ConfirmTimeoutRetryErrorCode = "confirm_timeout_retry"

// EmitConfirmTimeout marks a confirm step as cancelled due to confirmation
// deadline expiry. Implements biz.ActivityEmitter.
func (p *ActivityProjector) EmitConfirmTimeout(ctx context.Context, stepID string) error {
	if p == nil || p.seq == nil {
		return nil
	}
	now := time.Now()
	p.mu.Lock()
	step, ok := p.activeStep[stepID]
	if !ok {
		p.mu.Unlock()
		return fmt.Errorf("confirm step not found: %s", stepID)
	}
	if step.Kind != biz.StepKindConfirm {
		p.mu.Unlock()
		return fmt.Errorf("expected confirm kind, got %s", step.Kind)
	}
	step.Status = biz.StepStatusCancelled
	if biz.ConfirmTimeoutRetrying(ctx) {
		step.ToolErrorCode = ConfirmTimeoutRetryErrorCode
	} else {
		step.ToolErrorCode = ConfirmTimeoutErrorCode
	}
	step.CompletedAt = &now
	step.Version++
	delete(p.activeStep, stepID)
	p.mu.Unlock()
	p.seq.Publish(ctx, biz.NewStepCompletedEvent(*step))
	return nil
}

// compile-time interface check
var _ biz.ActivityEmitter = (*ActivityProjector)(nil)

// === Tier 2: v1 parity callbacks ===

// stuckToolErrorCode is the ToolErrorCode set on action steps that never
// received a tool_result when the turn finalizes (OnStuckTools).
const stuckToolErrorCode = "tool_timeout"

// toolLimitMsgFragment 是 vendored 框架 functioncall 处理器在达到
// MaxToolIterations 时发出的 flow_error 消息片段（"max tool iterations
// (%d) exceeded"）。镜像 graph/adapter/agent_summary_fallback.go 的
// isToolLimitTerminalEvent——两处判定同一框架事件，语义必须一致。
const toolLimitMsgFragment = "max tool iterations"

// toolLimitUndispatchedNote 是工具上限硬停时关闭未执行调用步骤的说明文案。
const toolLimitUndispatchedNote = "达到工具调用次数上限，本次调用未实际执行"

// isToolLimitTerminalEvent reports whether ev is the framework's
// tool-iteration hard-stop event (flow_error, "max tool iterations …").
func isToolLimitTerminalEvent(ev *trpcevent.Event) bool {
	if ev == nil || ev.Response == nil || ev.Response.Error == nil {
		return false
	}
	return ev.Response.Object == trpcmodel.ObjectTypeError &&
		ev.Response.Error.Type == trpcmodel.ErrorTypeFlowError &&
		strings.Contains(ev.Response.Error.Message, toolLimitMsgFragment)
}

// OnError marks the root Task as failed and creates an error Step carrying
// the error message + classification. If no root task exists (error before
// OnTurnStart), the error is logged but no event is emitted.
//
// System-push continuation turns (ParentTaskID set) skip the task.failed
// emission — the original Task's state machine is owned by the original
// user-input turn, and a synthesis-trigger failure should not mark the user's
// original Task as failed (team execution results remain valid).
//
// The error Step uses Kind=error with Content=errMsg and ToolErrorCode=errType,
// providing the frontend with error details without requiring schema changes
// to the Task entity (v2 architecture: everything is a Step).
func (p *ActivityProjector) OnError(ctx context.Context, errMsg, errType, errCode string) {
	if p == nil || p.seq == nil {
		return
	}
	meta := p.snapshotMeta()
	if meta.TaskID == "" {
		return
	}
	now := time.Now()
	p.mu.Lock()
	p.errorProjected = true
	// FR-12（89 批次3）+ 澄清/续跑任务收尾修复：无论 task 是否在 activeTask 中
	// （ParentTaskID != "" 的澄清续跑 / synthesis turn 不会在 activeTask 中建档），
	// 只要本轮进入 OnError 即标记 turnFailed=true，防止 OnTurnEnd 将失败的续跑
	// 误收尾为 completed（且仍阻止 root turn 的 cancel fallback 补发第二个终态）。
	p.turnFailed = true
	task, ok := p.activeTask[meta.TaskID]
	if ok {
		task.Status = biz.TaskStatusFailed
		task.CompletedAt = &now
		task.UpdatedAt = now
		task.Version++
		delete(p.activeTask, meta.TaskID)
	}
	p.mu.Unlock()
	// System-push continuation: skip task.failed emission (preserve original
	// Task's state machine). Still emit the error Step below so the frontend
	// surfaces the synthesis failure.
	if meta.ParentTaskID != "" {
		p.lg.Info("projector_v2: OnError in system-push turn, skipping task.failed",
			loggateway.Str("parent_task_id", meta.ParentTaskID),
			loggateway.Str("err_msg", errMsg),
			loggateway.Str("err_type", errType))
	} else if !ok {
		p.lg.Warn("projector_v2: OnError with no active task",
			loggateway.Str("task_id", meta.TaskID),
			loggateway.Str("err_msg", errMsg),
			loggateway.Str("err_type", errType))
	}
	// Emit error Step (carries error details for the frontend).
	// Seq is allocated immediately from SeqAssigner so error steps sort after
	// prior steps (thinking/action/reply) in the frontend's Seq ASC ordering.
	n := p.stepCounter.Add(1)
	errStepID := meta.TurnID + "-s" + strconv.Itoa(int(n))
	var errSeq int64
	if p.seqAsg != nil {
		errSeq = p.seqAsg.NextSeq(meta.SpiritSessionID)
	}
	errStep := meta.newStep(errStepID, biz.StepKindError, errSeq)
	errStep.Content = errMsg
	errStep.ToolErrorCode = errType
	if errCode != "" && errType == "" {
		errStep.ToolErrorCode = errCode
	}
	errStep.Status = biz.StepStatusCompleted
	errStep.CompletedAt = &now
	errStep.Version++
	// Already terminal — do NOT insert into p.activeStep, otherwise
	// OnTurnEndEnhanced would emit a duplicate StepCompletedEvent and overwrite
	// Status on cancellation.
	p.seq.Publish(ctx, biz.NewStepCreatedEvent(errStep))
	p.seq.Publish(ctx, biz.NewStepCompletedEvent(errStep))
	// Safety-limit hard stop (framework MaxLLMCalls StopError killed the turn
	// before the model could produce a final summary): emit a fallback final
	// reply step so the user sees a graceful closing message instead of a
	// bare hard stop.
	if isSafetyLimitHardStop(errType, errMsg) {
		p.emitSafetyLimitFallbackReply(ctx, now)
	}
	// Emit TaskFailedEvent (carries the Task with status=failed).
	// Skipped for system-push continuation turns (ParentTaskID set) — the
	// original Task's state machine is owned by the original user-input turn.
	if meta.ParentTaskID == "" && task != nil {
		p.seq.Publish(ctx, biz.NewTaskFailedEvent(*task))
	}
}

// ProjectTurnFailure persists a turn-level failure as an error Step (plus
// task.failed when the task is still open) so the failure survives reload.
//
// 2026-08-19 00:48 no-reply incident: the LLM-call failure paths only
// published transient WS notices (system.notice / turn.failed); the v2
// activity store — the only conversation history since the messages table
// removal (Phase 1c-3) — recorded nothing, so after a reload the failed
// turn left zero trace. This method is the persistent counterpart invoked
// by the chat orchestrator's three turn failure paths: LLM call error
// (stream consumer never ran), stream error (first-byte timeout etc.), and
// empty reply.
//
// Behavior:
//   - If OnTurnStart never ran (LLM call failed before any stream event),
//     task.created + turn.started are emitted first so the error step has
//     parents in the activity tree (p.meta was set by Configure before the
//     LLM invocation).
//   - If an error step was already projected for this turn (an in-stream
//     Response.Error routed through OnError), the error-step emission is
//     skipped to avoid duplicate error steps.
//   - If the turn is still open, it is finalized after the error step so no
//     turn hangs in "running". The task keeps the failed status set by
//     OnError — OnTurnEnd's task branch no-ops because OnError already
//     removed the task from activeTask.
func (p *ActivityProjector) ProjectTurnFailure(ctx context.Context, errMsg, errType, errCode string) {
	if p == nil || p.seq == nil {
		return
	}
	meta := p.snapshotMeta()
	if meta.TaskID == "" {
		return
	}
	p.mu.Lock()
	started, ended, projected := p.turnStarted, p.turnEnded, p.errorProjected
	if !ended {
		// The consumer never finalized this turn (LLM call error before any
		// stream event): ProjectTurnFailure is the finalizer, so the terminal
		// events must carry failed status, not completed.
		p.turnFailed = true
	}
	p.mu.Unlock()
	if !started {
		p.OnTurnStart(ctx, meta)
	}
	if !projected {
		p.OnError(ctx, errMsg, errType, errCode)
	}
	if !ended {
		p.OnTurnEnd(ctx, meta, false)
	}
}

// safetyLimitStopMsgPrefix is the message prefix produced by the vendored
// framework's Invocation.IncLLMCallCount StopError
// (pkg/trpc-agent-go/agent/invocation.go). A stop_agent_error carrying this
// message means the turn was hard-stopped by the MaxLLMCalls safety limit
// before the model could produce a final summary. Intentional stops (ralph
// loop completion, plugin/human interrupts) carry different messages.
const safetyLimitStopMsgPrefix = "max LLM calls"

// safetyLimitFallbackContent is the user-visible closing text of the fallback
// reply emitted when a safety-limit hard stop prevented a final summary.
const safetyLimitFallbackContent = "本轮回复已达到 LLM 调用次数安全上限，已提前收尾。以上为本轮已产生的部分内容；如需继续，请发送新消息。"

// isSafetyLimitHardStop reports whether an error routed to OnError is the
// framework's MaxLLMCalls hard stop (vs. an intentional controlled stop).
func isSafetyLimitHardStop(errType, errMsg string) bool {
	return errType == trpcagent.ErrorTypeStopAgentError && strings.HasPrefix(errMsg, safetyLimitStopMsgPrefix)
}

// emitSafetyLimitFallbackReply emits a completed, final reply step carrying a
// graceful closing message. The step sorts after the error step via a fresh
// Seq from the SeqAssigner.
func (p *ActivityProjector) emitSafetyLimitFallbackReply(ctx context.Context, now time.Time) {
	meta := p.snapshotMeta()
	n := p.stepCounter.Add(1)
	stepID := meta.TurnID + "-s" + strconv.Itoa(int(n))
	var seq int64
	if p.seqAsg != nil {
		seq = p.seqAsg.NextSeq(meta.SpiritSessionID)
	}
	step := meta.newStep(stepID, biz.StepKindReply, seq)
	step.Content = safetyLimitFallbackContent
	step.IsFinal = true
	step.Status = biz.StepStatusCompleted
	step.CompletedAt = &now
	step.Version++
	// Already terminal — do NOT register in p.activeStep (avoids duplicate
	// terminal events and status overwrite in OnTurnEndEnhanced).
	p.lg.Warn("safety limit hard stop, fallback final reply emitted",
		loggateway.StepID("agent.v2.projector.safety_limit_fallback"),
		loggateway.Str("task_id", meta.TaskID),
		loggateway.Str("step_id", stepID))
	// K3 降级：流程日志（ctx 无 TraceEmitter 时静默跳过，同 llm_caller 约定）。
	if em := event.TraceEmitterFromContext(ctx); em != nil {
		em.LogWarn("chat.turn.safety_limit_stop", "触发安全调用上限，降级收尾",
			"本轮回复达到 LLM 调用次数安全上限，已生成兜底收尾消息",
			event.P("task_id", meta.TaskID),
			event.P("fallback_step_id", stepID))
	}
	p.seq.Publish(ctx, biz.NewStepCreatedEvent(step))
	p.seq.Publish(ctx, biz.NewStepCompletedEvent(step))
}

// OnStuckTools marks all tool_running steps as failed. Called from
// OnTurnEndEnhanced when the turn ends with pending tool calls that never
// received a tool_result.
func (p *ActivityProjector) OnStuckTools(ctx context.Context) {
	if p == nil || p.seq == nil {
		return
	}
	now := time.Now()
	p.mu.Lock()
	var stuck []*biz.Step
	for id, step := range p.activeStep {
		if step.Status == biz.StepStatusToolRunning {
			step.Status = biz.StepStatusFailed
			step.CompletedAt = &now
			step.ToolErrorCode = stuckToolErrorCode
			step.Version++
			stuck = append(stuck, step)
			delete(p.activeStep, id)
		}
	}
	p.mu.Unlock()
	for _, step := range stuck {
		p.lg.Warn("stuck tool detected at turn finalization",
			loggateway.StepID("agent.v2.projector.stuck_tool"),
			loggateway.Str("step_id", step.ID),
			loggateway.Str("tool_name", step.ToolName),
		)
		p.seq.Publish(ctx, biz.NewStepFailedEvent(*step))
	}
}

// processToolLimitHardStop 处理工具迭代上限硬停事件（2026-08-15）：框架在
// 达到 MaxToolIterations 时拒绝派发本批 tool_calls 并直接终止循环——这些
// 调用永远不会产生 tool_result。它们不是「执行失败」：按失败投影会留下
// 幻影故障证据（OnStuckTools 补标 tool_timeout + OnError 落 error step），
// 被交付物质量门 J4（MemberExecutionEvidence）误判为成员执行失败，把已被
// summaryFallbackAgent 兜底完成的团队打回修订。此处按真实语义投影：
//  1. 关闭全部 tool_running steps 为 completed（Content 注明「未执行」）；
//  2. 以 notice（非 error）记录终止原因，不 fail 根 Task——图节点侧的
//     summaryFallbackAgent 会追加兜底总结事件，让 turn 正常完成。
//
// 序列保证：agent 循环是串行的（LLM 响应 → 派发工具 → 收结果 → 下一次
// LLM 调用），硬停事件到达时该成员处于 tool_running 的步骤恰好就是被拒
// 派发的本批调用；真实已派发但悬挂的工具不会走到这里（其循环不会推进到
// 下一次 LLM 响应）。关闭按事件作者（ProcessEvent 已把 p.meta.AgentKey
// 切换为终止事件所属成员）限定范围——graph 并行成员共享同一 projector，
// 不得误关其他成员正在执行的工具步骤。
func (p *ActivityProjector) processToolLimitHardStop(ctx context.Context, message string) {
	now := time.Now()
	authorKey := p.currentAgentKey() // resolved event author (M5)
	p.mu.Lock()
	var closed []*biz.Step
	for id, step := range p.activeStep {
		if step.Status != biz.StepStatusToolRunning {
			continue
		}
		if step.AuthorAgentKey != authorKey {
			continue
		}
		step.Status = biz.StepStatusCompleted
		step.Content = toolLimitUndispatchedNote
		step.CompletedAt = &now
		step.Version++
		closed = append(closed, step)
		delete(p.activeStep, id)
	}
	if len(closed) > 0 {
		closedIDs := make(map[string]struct{}, len(closed))
		for _, s := range closed {
			closedIDs[s.ID] = struct{}{}
		}
		// 清掉 toolCallID → stepID 映射：这些调用不会收到 tool_result，
		// 残留映射会让迟到的同名结果事件查到已关闭步骤。
		for callID, stepID := range p.toolCallSteps {
			if _, ok := closedIDs[stepID]; ok {
				delete(p.toolCallSteps, callID)
			}
		}
	}
	p.mu.Unlock()
	for _, step := range closed {
		p.lg.Info("工具上限硬停：关闭未执行的工具调用步骤",
			loggateway.StepID("agent.v2.projector.tool_limit_close"),
			loggateway.Str("step_id", step.ID),
			loggateway.Str("tool_name", step.ToolName),
		)
		p.seq.Publish(ctx, biz.NewStepCompletedEvent(*step))
	}
	_ = p.EmitNotice(ctx, message, "tool_iteration_limit")
}

// EmitSystemEvent emits a notice step for system-level notifications
// (e.g. context_usage token counts). Delegates to EmitNotice with noticeType
// derived from meta["type"] or the content itself. The kind parameter is
// accepted for v1 compatibility but v2 always uses StepKindNotice.
func (p *ActivityProjector) EmitSystemEvent(ctx context.Context, kind biz.ActivityKind, content string, meta map[string]any) {
	if p == nil || p.seq == nil {
		return
	}
	pm := p.snapshotMeta()
	if pm.TaskID == "" {
		return
	}
	noticeType := content
	if t, ok := meta["type"].(string); ok && t != "" {
		noticeType = t
	}
	contentText := content
	if contentText == "" {
		if data, err := json.Marshal(meta); err == nil {
			contentText = string(data)
		}
	}
	_ = p.EmitNotice(ctx, contentText, noticeType)
	// Fan out a meta-preserving system.notice alongside the notice Step: the
	// Step carries only plain-text content, while WS consumers (chat UI
	// context_usage budget breakdown, token metrics) need the structured meta.
	p.seq.Publish(ctx, biz.NewSystemNoticeEvent(pm.SpiritSessionID, noticeType, contentText, meta))
}

// MemberToolCalls returns per-member tool call counts observed during the
// turn. Used by stream_consumer for team run step persistence.
func (p *ActivityProjector) MemberToolCalls() map[string]int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.memberToolCalls) == 0 {
		return nil
	}
	out := make(map[string]int, len(p.memberToolCalls))
	for k, v := range p.memberToolCalls {
		out[k] = v
	}
	return out
}

// Close is a no-op for the singleton v2 projector. Per-turn cleanup is
// handled by OnTurnEndEnhanced and Reset. The v2 Sequencer is a singleton
// and must NOT be closed per-turn (it would break other concurrent turns).
func (p *ActivityProjector) Close() {
	// no-op: sequencer is a singleton, not closed per-turn
}

// ActivityUsage holds token usage for a turn. Mirrors agent.ActivityUsage.
type ActivityUsage struct {
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
}

// OnTurnEndEnhanced is the v1-compatible OnTurnEnd that also handles stuck
// tools, token usage, and cancellation. This is the method the stream_consumer
// should call instead of OnTurnEnd.
//
// Sequence: OnStuckTools → finalize remaining active steps → OnTurnEnd.
// Usage is NOT attached to the Task entity (the stream_consumer attaches it
// to EventStreamResult, which is consumed by the team runner for persistence).
func (p *ActivityProjector) OnTurnEndEnhanced(ctx context.Context, meta ProjectMeta, usage *ActivityUsage, canceled bool) {
	if p == nil || p.seq == nil {
		return
	}
	// 1. Mark stuck tools as failed (before finalizing turn).
	p.OnStuckTools(ctx)

	// 2. Finalize remaining active steps with terminal status.
	now := time.Now()
	terminalStatus := biz.StepStatusCompleted
	if canceled {
		terminalStatus = biz.StepStatusCancelled
	}
	p.mu.Lock()
	var remaining []*biz.Step
	for id, step := range p.activeStep {
		step.Status = terminalStatus
		step.CompletedAt = &now
		step.Version++
		remaining = append(remaining, step)
		delete(p.activeStep, id)
	}
	p.mu.Unlock()
	for _, step := range remaining {
		p.seq.Publish(ctx, biz.NewStepCompletedEvent(*step))
	}

	// 3. Emit turn.completed + task.completed (delegates to OnTurnEnd).
	// P1-02 fix: propagate the canceled flag so the Turn/Task entities receive
	// the correct terminal status (Cancelled) instead of Completed.
	p.OnTurnEnd(ctx, meta, canceled)

	// Usage is intentionally not attached to the Task entity — the
	// stream_consumer attaches usage to EventStreamResult for team run
	// persistence. This keeps the Task struct lean.
	_ = usage
}

// BeginStep creates a new step of the given kind, stores it in the active map,
// emits step.created, and returns the step ID.
//
// The step ID is derived from the turn ID with a "-s<N>" suffix where N is a
// per-projector counter. The step's Seq is allocated immediately from the
// SeqAssigner so that all step kinds (thinking/action/reply/notice/confirm/error)
// have a monotonic Seq for correct frontend ordering. Previously Seq was
// lazily assigned only for streaming steps (thinking/reply), causing action/
// notice steps to have Seq=0 and sort before thinking steps.
func (p *ActivityProjector) BeginStep(ctx context.Context, meta ProjectMeta, kind biz.StepKind) string {
	if p.seq == nil {
		return ""
	}
	n := p.stepCounter.Add(1)
	stepID := meta.TurnID + "-s" + strconv.Itoa(int(n))
	var seq int64
	if p.seqAsg != nil {
		seq = p.seqAsg.NextSeq(meta.SpiritSessionID)
	}
	step := meta.newStep(stepID, kind, seq)
	p.mu.Lock()
	p.activeStep[stepID] = &step
	p.mu.Unlock()
	p.seq.Publish(ctx, biz.NewStepCreatedEvent(step))
	return stepID
}

// OnReasoningDelta emits a step.streaming event with DeltaField="reasoning".
// generation 携带 LLM 响应代际标记（W-1，2026-10-26 评审二轮）：活性重连的
// 新 attempt 从头重发内容，代际变化触发该 step 已累积文本的截断；
// 空 = 首发 attempt / 旧生产端（行为与历史一致）。
func (p *ActivityProjector) OnReasoningDelta(ctx context.Context, stepID, delta, generation string) {
	p.emitStreaming(ctx, stepID, "reasoning", delta, generation)
}

// OnTextDelta emits a step.streaming event with DeltaField="content".
// generation 语义同 OnReasoningDelta。
func (p *ActivityProjector) OnTextDelta(ctx context.Context, stepID, delta, generation string) {
	p.emitStreaming(ctx, stepID, "content", delta, generation)
}

// emitStreaming looks up the active step, accumulates the delta into the step
// entity, and publishes a StepStreamingEvent. When the per-step checkpoint
// throttle fires (first delta, then at most once per stepCheckpointInterval),
// it additionally publishes a StepUpdatedEvent carrying the accumulated
// Content/Reasoning snapshot — this persists mid-stream content so a frontend
// refresh re-hydrates the latest snapshot instead of an empty step body
// (P3-resume, 2026-08-20).
//
// W-1（2026-10-26 评审二轮）：generation 非旧值时代际已切换（活性重连重发
// 同一 Request）——先截断该 field 已累积的半截文本并强制立即发布一次
// step.updated 快照，再应用新 delta；否则同一 step 上两个 attempt 的片段
// 纯 append 成整段重复。首发 attempt generation 恒空，零行为差异。
//
// Ordering: the streaming event is published before the checkpoint snapshot;
// the sequencer's single-goroutine publishLoop keeps FIFO order, so frontend
// and persist pipeline observe deltas 1..N before the snapshot covering 1..N.
// 前端对代际变化自行重置累积（appendStepDelta），快照到达顺序不影响终态
// 收敛。Seq is allocated upfront in BeginStep (no lazy allocation here).
// No-op if the step is unknown.
func (p *ActivityProjector) emitStreaming(ctx context.Context, stepID, field, delta, generation string) {
	if p.seq == nil {
		return
	}
	p.mu.Lock()
	step, ok := p.activeStep[stepID]
	if !ok {
		p.mu.Unlock()
		return
	}
	// 累积进 step 实体（镜像前端 append 语义）。unknown field 前端同样忽略，
	// 不参与累积与 checkpoint。
	var snapshot biz.Step
	ckptDue := false
	if field == "content" || field == "reasoning" {
		truncated := false
		if generation != p.stepGeneration[stepID] {
			p.stepGeneration[stepID] = generation
			if field == "content" && step.Content != "" {
				step.Content = ""
				truncated = true
			} else if field == "reasoning" && step.Reasoning != "" {
				step.Reasoning = ""
				truncated = true
			}
			if truncated {
				p.lg.Warn("LLM 重连新 attempt 重发内容，截断 step 已累积文本",
					loggateway.StepID("projector.generation_reset"),
					loggateway.SessionID(step.SpiritSessionID),
					loggateway.Str("step_id", stepID),
					loggateway.Str("field", field),
					loggateway.Str("generation", generation))
			}
		}
		if field == "content" {
			step.Content += delta
		} else {
			step.Reasoning += delta
		}
		ck := p.stepCkpt[stepID]
		if ck == nil {
			ck = &stepCheckpointState{}
			p.stepCkpt[stepID] = ck
		}
		ck.pending += len(delta)
		now := time.Now()
		// 截断必须立即快照（绕过节流窗口）：让落库/其他 tab 尽快看到纠正
		// 后的内容，不等下一个 checkpoint 周期。
		if truncated || ck.lastAt.IsZero() || now.Sub(ck.lastAt) >= stepCheckpointInterval {
			ck.lastAt = now
			ck.pending = 0
			// Version++：data 层 UpsertStep 有 VersionLT 乐观守卫，同版本
			// 更新会被丢弃（对齐 OnToolCall 的 step.updated 先例）。
			step.Version++
			snapshot = *step
			// 快照过 StripFactMarks（只影响发布副本，实体继续累积原文）：
			// <fact> 机器抽取标签约定出现在回复末尾，末段 delta 窗口恰好
			// 触发 checkpoint 时避免未剥离标签落库/推送（对齐 OnTextDone
			// 的既有纪律）。
			snapshot.Content = biz.StripFactMarks(snapshot.Content)
			ckptDue = true
		}
	}
	spiritSessionID, taskID := step.SpiritSessionID, step.TaskID
	p.mu.Unlock()
	sev := biz.NewStepStreamingEvent(spiritSessionID, taskID, stepID, field, delta)
	sev.GenerationID = generation
	p.seq.Publish(ctx, sev)
	if ckptDue {
		p.seq.Publish(ctx, biz.NewStepUpdatedEvent(snapshot))
	}
}

// OnReasoningDone finalizes the reasoning content and completes the step.
func (p *ActivityProjector) OnReasoningDone(ctx context.Context, stepID, finalContent string) {
	p.mu.Lock()
	if step, ok := p.activeStep[stepID]; ok {
		step.Reasoning = finalContent
	}
	p.mu.Unlock()
	p.completeStep(ctx, stepID, "", nil)
}

// OnTextDone finalizes the reply content and completes the step.
func (p *ActivityProjector) OnTextDone(ctx context.Context, stepID, finalContent string, isFinal bool) {
	// Strip memory <fact> machine-extraction tags (prompt.go convention) from
	// the user-visible reply before persisting. Fact extraction itself happens
	// upstream (v1 orchestrator immediateFactWriter); here we only guarantee
	// that stored/streamed reply content never carries raw tags — the v1
	// pipeline applied the same discipline to its (now removed) message store.
	finalContent = biz.StripFactMarks(finalContent)
	p.mu.Lock()
	if step, ok := p.activeStep[stepID]; ok {
		step.IsFinal = isFinal
	}
	p.mu.Unlock()
	p.completeStep(ctx, stepID, finalContent, nil)
}

// OnToolCallForID creates or updates the action step dedicated to toolCallID.
// When toolCallID is non-empty, each distinct tool_call_id receives its own
// StepKindAction so parallel tool calls from the same agent never collapse
// onto a single Step or drop sibling tool results.
func (p *ActivityProjector) OnToolCallForID(ctx context.Context, meta ProjectMeta, toolCallID, toolName string, args json.RawMessage) string {
	if p.seq == nil {
		return ""
	}
	var stepID string
	var isNewStep bool
	if toolCallID != "" {
		p.mu.Lock()
		existingID, ok := p.toolCallSteps[toolCallID]
		p.mu.Unlock()
		if ok && existingID != "" {
			stepID = existingID
		} else {
			stepID = p.BeginStep(ctx, meta, biz.StepKindAction)
			if stepID != "" {
				isNewStep = true
				p.mu.Lock()
				p.toolCallSteps[toolCallID] = stepID
				p.mu.Unlock()
			}
		}
	} else {
		stepID, isNewStep = p.findOrCreateActionStep(ctx, meta)
	}
	p.mu.Lock()
	step, ok := p.activeStep[stepID]
	var stepCopy biz.Step
	if ok {
		if strings.TrimSpace(toolName) != "" {
			step.ToolName = toolName
		}
		if toolCallID != "" {
			step.ToolCallID = toolCallID
		}
		if len(args) > 0 {
			step.ToolArgs = sanitizeRawJSON(args)
		}
		step.Status = biz.StepStatusToolRunning
		step.Version++
		stepCopy = *step
	}
	// Track per-member tool calls once per distinct tool call (not on repeated
	// streaming/final chunks for the same toolCallID). Legacy callers that omit
	// toolCallID (OnToolCall) still count each named invocation.
	countCall := isNewStep || (toolCallID == "" && strings.TrimSpace(toolName) != "")
	if countCall && meta.TeamStageID != "" && meta.AgentKey != "" {
		p.memberToolCalls[meta.AgentKey]++
	}
	p.mu.Unlock()
	if ok {
		p.seq.Publish(ctx, biz.NewStepUpdatedEvent(stepCopy))
	}
	return stepID
}

// OnToolCall ensures an action step exists for the turn (creating one via
// BeginStep if needed), records the tool name/args, transitions it to
// ToolRunning, and emits step.updated.
func (p *ActivityProjector) OnToolCall(ctx context.Context, meta ProjectMeta, toolName string, args json.RawMessage) string {
	return p.OnToolCallForID(ctx, meta, "", toolName, args)
}

// findOrCreateActionStep returns the ID of an existing action step for the
// turn and agent, or creates a new one via BeginStep. Must be called without holding p.mu.
//
// 2026-07-04 问题 1 根因 2 修复：Graph 模式下多个 member agent 共享同一
// turn，原逻辑只按 TurnID + Kind 查找会导致后续 member 复用首个 member 的
// action step。增加 AuthorAgentKey 维度让每个 member agent 拥有独立的
// action step。
func (p *ActivityProjector) findOrCreateActionStep(ctx context.Context, meta ProjectMeta) (string, bool) {
	p.mu.Lock()
	for id, s := range p.activeStep {
		if s.TurnID == meta.TurnID && s.Kind == biz.StepKindAction && s.AuthorAgentKey == meta.AgentKey {
			p.mu.Unlock()
			return id, false
		}
	}
	p.mu.Unlock()
	id := p.BeginStep(ctx, meta, biz.StepKindAction)
	return id, id != ""
}

// OnToolResult completes (success) or fails (error) the action step.
func (p *ActivityProjector) OnToolResult(ctx context.Context, stepID string, result json.RawMessage, err error) {
	if err != nil {
		p.failStep(ctx, stepID, err)
		return
	}
	p.completeStep(ctx, stepID, "", result)
}

// OnTurnEnd emits turn.completed and, for root turns, the terminal task event.
//
// The canceled flag controls the terminal status applied to the Turn and Task
// entities. When false (normal completion) the entities are marked Completed;
// when true (user-initiated cancellation) they are marked Cancelled. The Turn
// event kind (TurnCompletedEvent) is reused in both cases — it represents
// "lifecycle ended" while Turn.Status carries the actual terminal state.
// 2026-10-20 task.cancelled 补实现：Task 终态事件不再复用 task.completed
// 表达取消——Status=Cancelled 时发布专用 TaskCancelledEvent（kind
// "task.cancelled"），completed/failed 仍走 TaskCompletedEvent（见
// publishTerminalTask）。前端可据此对取消做针对性 UI（左侧列表标记、
// sending 复位），无需对 completed 做 Status 二值分支。
//
// System-push continuation turns (meta.ParentTaskID != "") emit turn.completed
// only — the original Task's state machine is owned by the original user-input
// turn and is not touched here. Exception: synthesis continuation turns
// (TeamStageID == "") close the parent Task.
//
// 2026-07-04 问题 P5/D1 修复：Spirit 等待 team 完成后再关闭 Task。
// - Root turn（ParentTaskID=="" && TeamStageID==""）：
//   - 若 HasTeamDispatch(meta.TaskID) == true 且未取消 → 跳过 task.completed，
//     Task 保持 Running，等 synthesis turn 完成后再发 task.completed。
//   - 若已取消 → 立即发 task.completed（Status=Cancelled），不等待 synthesis turn。
//   - 否则 → 发 task.completed（原行为，无 team 派发的普通对话）。
//
// - Synthesis continuation turn（ParentTaskID!="" && TeamStageID==""）：
//   - 发 task.completed for ParentTaskID，并 ClearTeamDispatch。
//   - 原 behavior 是跳过所有 task 事件，现在需要补发 task.completed。
func (p *ActivityProjector) OnTurnEnd(ctx context.Context, meta ProjectMeta, canceled bool) {
	if p.seq == nil {
		return
	}
	p.mu.Lock()
	p.turnEnded = true
	p.mu.Unlock()
	now := time.Now()
	// P1-02 fix: select terminal status based on the canceled flag.
	turnStatus := biz.TurnStatusCompleted
	taskStatus := biz.TaskStatusCompleted
	if canceled {
		turnStatus = biz.TurnStatusCancelled
		taskStatus = biz.TaskStatusCancelled
	}
	p.mu.Lock()
	turnFailed := p.turnFailed
	p.mu.Unlock()
	if turnFailed && !canceled {
		// ProjectTurnFailure finalization (LLM call error path): the turn
		// failed, so the terminal events must not claim completed.
		turnStatus = biz.TurnStatusFailed
		taskStatus = biz.TaskStatusFailed
	}
	p.mu.Lock()
	turn, ok := p.activeTurn[meta.TurnID]
	if ok {
		turn.CompletedAt = &now
		turn.Status = turnStatus
		turn.Version++
		delete(p.activeTurn, meta.TurnID)
	}
	p.mu.Unlock()
	if ok {
		p.seq.Publish(ctx, biz.NewTurnCompletedEvent(*turn))
	}
	// 2026-07-04 问题 P5/D1 修复：synthesis continuation turn 发 task.completed。
	// synthesis turn 是 system-push 的第二 turn（ParentTaskID!="" 且 TeamStageID==""），
	// 由 checkAllTeamsCompleted 触发，所有 team 已完成，此时关闭根 Task。
	if meta.ParentTaskID != "" {
		if meta.TeamStageID == "" {
			// Synthesis turn: complete (or cancel) the parent task.
			// 注意：synthesis turn 的 projector 是新实例，activeTask 中没有
			// parent task（它在 root turn 的 projector 中）。terminalTask 回读
			// DB 保留 CreatedAt/Seq/UserMessage。
			task := p.terminalTask(ctx, meta.ParentTaskID, meta.SpiritSessionID, taskStatus, now)
			p.publishTerminalTask(ctx, task)
			if p.factory != nil {
				p.factory.ClearTeamDispatch(meta.ParentTaskID)
			}
		}
		return
	}
	if meta.TeamStageID == "" {
		// 2026-07-04 问题 P5/D1 修复：若此 task 派发了 team，延迟 task.completed。
		// Task 保持 Running，等 synthesis turn 完成后再发 task.completed。
		// P1-02 fix: when canceled, do not delay — emit task.completed
		// (Status=Cancelled) immediately. A cancelled run will not produce
		// a synthesis turn, so waiting would leak a Running task forever.
		if !canceled && p.factory != nil && p.factory.HasTeamDispatch(meta.TaskID) {
			p.lg.Info("OnTurnEnd: task 已派发 team，延迟 task.completed（等 synthesis turn）",
				loggateway.Str("task_id", meta.TaskID),
				loggateway.Str("turn_id", meta.TurnID),
			)
			// 不删除 activeTask，不发 task.completed。
			// Task 保持 Running 状态（task.created 已设置）。
			return
		}
		p.mu.Lock()
		task, tok := p.activeTask[meta.TaskID]
		if tok {
			task.Status = taskStatus
			task.CompletedAt = &now
			task.Version++
			delete(p.activeTask, meta.TaskID)
		}
		p.mu.Unlock()
		if tok {
			p.publishTerminalTask(ctx, *task)
		} else if canceled && !turnFailed {
			// Cancelled root turn whose task is not in activeTask (e.g. team
			// dispatch path where the task was already removed). terminalTask
			// 回读 DB 保留 CreatedAt/Seq/UserMessage。
			// FR-12（89 批次3）：turnFailed==true 表示 OnError 已发布
			// task.failed——不得再补发 task.cancelled 覆写 live 结局
			// （恰好一个终态 task 事件不变量）。
			task := p.terminalTask(ctx, meta.TaskID, meta.SpiritSessionID, taskStatus, now)
			p.seq.Publish(ctx, biz.NewTaskCancelledEvent(task))
		}
	}
}

// publishTerminalTask publishes the terminal task event, picking the dedicated
// TaskCancelledEvent kind when the task ended cancelled (2026-10-20 补实现：
// 取消终态不再复用 task.completed 表达）。completed/failed（ProjectTurnFailure
// 定案）仍发布 TaskCompletedEvent，与历史兼容。
func (p *ActivityProjector) publishTerminalTask(ctx context.Context, task biz.Task) {
	if task.Status == biz.TaskStatusCancelled {
		p.seq.Publish(ctx, biz.NewTaskCancelledEvent(task))
		return
	}
	if task.Status == biz.TaskStatusFailed {
		p.seq.Publish(ctx, biz.NewTaskFailedEvent(task))
		return
	}
	p.seq.Publish(ctx, biz.NewTaskCompletedEvent(task))
}

// terminalTask constructs the task.completed payload for paths where the task
// is not in activeTask (synthesis continuation / cancelled fallback). Fields
// immutable across the task lifecycle (CreatedAt/Seq/UserMessage/SessionID)
// are read back from the DB so the event payload doesn't carry zero values:
// a zero CreatedAt serializes to "0001-01-01T00:00:00Z" (truthy), defeating
// the frontend merge guard (t.CreatedAt || ex.CreatedAt) and corrupting the
// creation time display ("01-01 08:05"). Best-effort: reader failure keeps
// the minimal payload (frontend must then rely on its own zero-time guard).
func (p *ActivityProjector) terminalTask(ctx context.Context, taskID, sessionID string, status biz.TaskStatus, now time.Time) biz.Task {
	task := biz.Task{
		ID:          taskID,
		SessionID:   sessionID,
		Status:      status,
		CompletedAt: &now,
		UpdatedAt:   now,
		Version:     2, // Version > 1 覆盖 task.created 的 Version=1
	}
	if p.factory != nil && p.factory.taskReader != nil {
		// context.WithoutCancel：synthesis OnTurnEnd 的 ctx 可能已随 turn 结束
		// 被取消，DB 回读不应被中断（与 CompleteTaskTerminal 的 detached ctx 一致）。
		readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		existing, err := p.factory.taskReader.GetTask(readCtx, taskID)
		cancel()
		if err != nil {
			p.lg.Warn("terminalTask: 回读父 Task 失败，回退最小载荷",
				loggateway.Str("task_id", taskID),
				loggateway.Err(err),
			)
			return task
		}
		task.SessionID = existing.SessionID
		task.UserMessage = existing.UserMessage
		task.Seq = existing.Seq
		task.CreatedAt = existing.CreatedAt
	}
	return task
}

// sanitizeRawJSON guards event payloads against malformed JSON from the LLM
// or tools: Step.ToolArgs/ToolResult are json.RawMessage, and RawMessage's
// MarshalJSON validates its content — one malformed tool call would make the
// whole step.updated/step.completed event fail to marshal and be dropped from
// BOTH the outbox persist path and the WS subscriber (2026-07-25 22:33
// incident: "outbox marshal failed" / "ws v2 marshal failed"). Invalid input
// is demoted to a plain JSON string so the event always stays marshalable
// and the original text remains inspectable.
func sanitizeRawJSON(b []byte) json.RawMessage {
	if len(b) == 0 {
		return nil
	}
	if json.Valid(b) {
		return json.RawMessage(b)
	}
	q, err := json.Marshal(string(b))
	if err != nil {
		return nil
	}
	return json.RawMessage(q)
}

// completeStep marks the step completed, removes it from the active map, and
// emits step.completed. content (if non-empty) overwrites step.Content; result
// (if non-nil) overwrites step.ToolResult.
func (p *ActivityProjector) completeStep(ctx context.Context, stepID, content string, result json.RawMessage) {
	if p.seq == nil {
		return
	}
	now := time.Now()
	p.mu.Lock()
	step, ok := p.activeStep[stepID]
	if !ok {
		p.mu.Unlock()
		return
	}
	if content != "" {
		step.Content = content
	}
	if result != nil {
		step.ToolResult = sanitizeRawJSON(result)
	}
	step.Status = biz.StepStatusCompleted
	step.CompletedAt = &now
	step.Version++
	delete(p.activeStep, stepID)
	delete(p.stepCkpt, stepID)
	delete(p.stepGeneration, stepID)
	p.mu.Unlock()
	p.seq.Publish(ctx, biz.NewStepCompletedEvent(*step))
}

// failStep marks the step failed, records the error code, removes it from the
// active map, and emits step.failed.
func (p *ActivityProjector) failStep(ctx context.Context, stepID string, err error) {
	if p.seq == nil {
		return
	}
	now := time.Now()
	p.mu.Lock()
	step, ok := p.activeStep[stepID]
	if !ok {
		p.mu.Unlock()
		return
	}
	step.Status = biz.StepStatusFailed
	step.CompletedAt = &now
	step.Version++
	if err != nil {
		step.ToolErrorCode = err.Error()
	}
	delete(p.activeStep, stepID)
	delete(p.stepCkpt, stepID)
	delete(p.stepGeneration, stepID)
	p.mu.Unlock()
	p.seq.Publish(ctx, biz.NewStepFailedEvent(*step))
}

// === ProcessEvent: trpc event → v2 callback dispatch ===

// eventMeta returns p.meta with AgentKey overridden by the resolved event
// author for the duration of a ProcessEvent dispatch (M5). Callers inside the
// dispatch subtree use this instead of p.meta so member steps attribute to the
// correct agent without mutating shared state.
func (p *ActivityProjector) eventMeta() ProjectMeta {
	meta := p.snapshotMeta()
	if p.eventAgentKey != "" {
		meta.AgentKey = p.eventAgentKey
	}
	return meta
}

// currentAgentKey is the AgentKey portion of eventMeta (M5).
func (p *ActivityProjector) currentAgentKey() string {
	if p.eventAgentKey != "" {
		return p.eventAgentKey
	}
	return p.snapshotMeta().AgentKey
}

// ProcessEvent dispatches a trpc runtime event to the appropriate v2 callbacks.
// It is the v2 equivalent of v1 ActivityProjector.ProcessEvent.
//
// The projector must have OnTurnStart called (to set ProjectMeta) before
// ProcessEvent is invoked. ProcessEvent owns the BeginStep lifecycle for
// thinking/reply steps: it lazily creates them on the first delta and
// finalizes them on the Done (non-partial) chunk.
//
// Error handling: error-bearing events that are NOT tool responses are logged
// but do not trigger a v2 callback (v2 baseline has no OnError). Tool response
// errors are routed through OnToolResult's err path so the action step is
// marked failed.
func (p *ActivityProjector) ProcessEvent(ctx context.Context, ev *trpcevent.Event) {
	if ev == nil || p.seq == nil {
		return
	}
	pm := p.snapshotMeta()
	if pm.TaskID == "" {
		return
	}
	// trpc 出库（2026-11-03）：框架 invocation id 不再等于应用 turn id
	//（fork 的 WithRunInvocationID 补丁随出库移除）。捕获首条根事件的
	// InvocationID 写入 activeTurn，随 turn 终态落库
	// turns_v2.runtime_invocation_id（FindTurnEventBoundary 据此匹配
	// trpc_session_events 的 event->>'invocationId'）。子调用
	//（AgentTool/graph member）事件经 ParentInvocationID 排除。必须在
	// ev.Response == nil 早退之前捕获：run 首事件（runner 生命周期）无
	// Response。
	if ev.InvocationID != "" && ev.ParentInvocationID == "" {
		p.captureRuntimeInvocationID(ev.InvocationID)
	}
	if ev.Response == nil {
		return
	}

	// 2026-07-04 问题 1 根因 1 修复：Graph 模式下多个 member agent 的事件
	// 通过同一 projector 处理。ev.Author 有两种格式：
	//   1. graph node 主动 emit 的事件（lifecycle）：ev.Author = node ID
	//      （如 "member-1"，由 emitter.go:130-132 设置）
	//   2. member agent LLM 流式事件（ChatCompletionChunk 等）：ev.Author =
	//      agent key（如 "spirit-worker-a"，由 content.go:569 + llm_agent.go:1552
	//      设置 invocation.AgentName = a.name = agent key）
	// 之前的修复只处理 case 1，对 case 2（LLM 事件）lookup 失败，所有 member
	// agent 的 Step 被错误归到 anchor agent 名下，前端匹配不到成员活动。
	//
	// 修复策略：两种 lookup 都尝试
	//   - 先查 NodeIDToAgentKey（case 1：node ID → agent key）
	//   - 再检查 MemberAgentKeys 集合（case 2：author 本身就是 agent key）
	// ProcessEvent 由 stream consumer 顺序调用，无并发风险。
	if author := strings.TrimSpace(ev.Author); author != "" {
		var resolvedKey string
		// Case 1: author 是 node ID，查 NodeIDToAgentKey
		if pm.NodeIDToAgentKey != nil {
			if k, ok := pm.NodeIDToAgentKey[author]; ok && k != "" {
				resolvedKey = k
			}
		}
		// Case 2: author 本身就是 agent key，检查是否在 MemberAgentKeys 集合中
		if resolvedKey == "" && len(pm.MemberAgentKeys) > 0 {
			if _, ok := pm.MemberAgentKeys[author]; ok {
				resolvedKey = author
			}
		}
		// 记录本事件的归属 member，让 BeginStep 创建的 Step.AuthorAgentKey 归属到
		// 正确的 member agent。写专用字段而非改 p.meta（M5：消除与
		// ActivityEmitter 读者的数据竞争），ProcessEvent 退出时复位。
		if resolvedKey != "" && resolvedKey != pm.AgentKey {
			p.eventAgentKey = resolvedKey
			defer func() { p.eventAgentKey = "" }()
		}
	}

	// Tool responses carrying errors are handled by processToolResponse
	// (failStep path), not short-circuited here. Other error events are
	// routed to OnError which marks the root Task as failed.
	if ev.Response.Error != nil && ev.Response.Object != trpcmodel.ObjectTypeToolResponse {
		// 工具迭代上限硬停不是执行失败：框架拒绝派发本批调用并终止循环，
		// 走专门投影路径（关闭未执行步骤 + notice），避免产生幻影失败证据
		// （见 processToolLimitHardStop 注释）。
		if isToolLimitTerminalEvent(ev) {
			p.processToolLimitHardStop(ctx, ev.Response.Error.Message)
			return
		}
		errType := ev.Response.Error.Type
		if errType == "" {
			errType = "run_error"
		}
		p.OnError(ctx, ev.Response.Error.Message, errType, "")
		return
	}

	switch ev.Response.Object {
	case trpcmodel.ObjectTypeChatCompletionChunk:
		p.processChatChunk(ctx, ev)
	case trpcmodel.ObjectTypeChatCompletion:
		p.processChatCompletion(ctx, ev)
	case trpcmodel.ObjectTypeToolResponse:
		p.processToolResponse(ctx, ev)
	}
}

// processChatChunk handles streaming chat completion chunks.
// Partial chunks emit deltas; non-partial (final) chunks finalize the step.
func (p *ActivityProjector) processChatChunk(ctx context.Context, ev *trpcevent.Event) {
	for _, choice := range ev.Response.Choices {
		// Tool calls (iterate Message and Delta separately to avoid mutating
		// choice.Message.ToolCalls's backing array via append).
		for _, tc := range choice.Message.ToolCalls {
			p.handleToolCall(ctx, tc.ID, tc.Function.Name, json.RawMessage(tc.Function.Arguments))
		}
		for _, tc := range choice.Delta.ToolCalls {
			p.handleToolCall(ctx, tc.ID, tc.Function.Name, json.RawMessage(tc.Function.Arguments))
		}

		// Text and reasoning content
		text, reasoning := choiceStreamContent(choice, ev.Response.IsPartial)
		if ev.Response.IsPartial {
			// 代际标记（2026-11-03 应用层恢复）：活性守卫重连时按框架
			// invocation Bump streamgen 计数器；此处按事件的 InvocationID
			// 读取当前代际标签，与守卫侧同源（模型调用 ctx 的
			// agent.Invocation == 事件 inv.InvocationID）。未重连恒 ""，
			// 零行为差异；竞态窗口见 internal/streamgen 包注释。
			gen := streamgen.Label(ev.InvocationID)
			if reasoning != "" {
				p.handleReasoningDelta(ctx, reasoning, gen)
			}
			if text != "" {
				p.handleTextDelta(ctx, text, gen)
			}
		} else {
			// Final chunk: finalize the step even if content is empty.
			p.handleReasoningDone(ctx, reasoning)
			p.handleTextDone(ctx, text)
		}
	}
}

// processChatCompletion handles non-streaming chat completion events.
func (p *ActivityProjector) processChatCompletion(ctx context.Context, ev *trpcevent.Event) {
	for _, choice := range ev.Response.Choices {
		msg := choice.Message

		for _, tc := range msg.ToolCalls {
			p.handleToolCall(ctx, tc.ID, tc.Function.Name, json.RawMessage(tc.Function.Arguments))
		}

		text := strings.TrimSpace(msg.Content)
		reasoning := strings.TrimSpace(msg.ReasoningContent)
		p.handleReasoningDone(ctx, reasoning)
		p.handleTextDone(ctx, text)
	}
}

// processToolResponse handles tool result events.

// Tool result without a prior OnToolCall — nothing to complete.

// toolResponseError wraps a trpc ResponseError as a Go error so it can be
// passed to OnToolResult's err parameter. failStep records err.Error() as
// ToolErrorCode.

// handleToolCall records the tool_call_id → stepID mapping and delegates to OnToolCall.

// handleReasoningDelta lazily creates a thinking step on the first delta,
// then emits the streaming delta.
//
// 2026-07-04 问题 1 根因 2 修复：使用 per-agentKey map 隔离不同 member
// agent 的 thinking step，避免 graph 模式下后续 member 复用首个 member
// 的 thinking step。

// handleTextDelta lazily creates a reply step on the first non-blank delta,
// then emits the streaming delta.
//
// Pure-whitespace leading deltas (e.g. "\n", " ") do NOT create a step —
// LLM frameworks often emit these as separators. Creating a step for them
// would leave an empty ReplyStep when no real content follows, producing
// empty ReplyBlocks in the frontend. Once a step exists, subsequent
// whitespace deltas are streamed normally (whitespace is meaningful content
// mid-stream).
//
// Spec: docs/superpowers/specs/2026-07-04-empty-reply-step-cleanup-design.md §4.1.1
//
// 2026-07-04 问题 1 根因 2 修复：使用 per-agentKey map 隔离不同 member
// agent 的 reply step。

// 防止 LLM 输出引导空白（"\n", " "）导致创建空 ReplyStep。
// 仅在 delta 含非空白字符时才创建 step；纯空白 delta 丢弃。

// handleReasoningDone finalizes the thinking step. If no thinking step was
// created (no prior delta) and the content is empty, this is a no-op.

// No thinking step was started. If there's reasoning content, create
// and immediately complete a step for it; otherwise skip.

// handleTextDone finalizes the reply step. If no reply step was created and
// the content is empty, this is a no-op. If a reply step was created (e.g.
// by an earlier delta) but both accumulated Content and finalContent are
// blank, the step is finalized with Status=cancelled (not completed) so the
// frontend can filter out empty ReplyBlocks.
//
// Spec: docs/superpowers/specs/2026-07-04-empty-reply-step-cleanup-design.md §4.1.2

// 检查 step 是否为空（已创建但 finalContent 为空白）。
// P3-resume 注：流式 checkpoint 让 step.Content 在流式期间累积 delta，
// 不再恒空；空回复判定须只看 finalContent（2026-07-04 既定语义：
// 最终无可见内容 → cancelled，前端过滤空 ReplyBlock）。

// 空 reply 取消而非完成，前端按 status=cancelled 过滤

// isFinal=true for the root turn's reply so the frontend can mark it.

// choiceStreamContent extracts text and reasoning from a streaming choice.
// Mirrors internal/agent.ChoiceStreamContent but is duplicated here to avoid
// importing internal/agent (which would re-introduce the circular dependency).

// firstNonEmpty returns the first non-empty string after trimming.
