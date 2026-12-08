package service

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	chatagent "aranea-agents/internal/agent"
	v2 "aranea-agents/internal/agent/v2"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/decision"
	sessstatus "aranea-agents/internal/biz/session"
	"aranea-agents/internal/chatactivity"
	"aranea-agents/internal/event/contract"
	"aranea-agents/internal/graph"
	"aranea-agents/internal/outbound"
	rt "aranea-agents/internal/runtime"
	"aranea-agents/internal/runtime/lifecycle"
	"aranea-agents/internal/runtime/turn"
	araneasession "aranea-agents/internal/session"
	"aranea-agents/internal/tools"
	"aranea-agents/internal/tools/security"
	subagenttool "aranea-agents/internal/tools/subagent"
	"aranea-agents/internal/voice"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/appctx"
	"aranea-agents/pkg/ctxuser"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"

	trpcrunner "trpc.group/trpc-go/trpc-agent-go/runner"
	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

const (
	orchMapMaxIdle     = 30 * time.Minute
	orchMapSweepPeriod = 5 * time.Minute
)

// sessionStateTransitor is the interface for session status transitions.
// *biz.TurnLifecycleUsecase satisfies this interface, allowing the service
// layer to delegate session state management to the biz layer.
type sessionStateTransitor interface {
	TransitionStatus(ctx context.Context, sessionID string, targetStatus sessstatus.SessionStatus, reason sessstatus.SessionStatusReason)
}

// Compile-time check: *biz.TurnLifecycleUsecase satisfies sessionStateTransitor.
var _ sessionStateTransitor = (*biz.TurnLifecycleUsecase)(nil)

// TeamOrchestrationDeps groups team execution and graph compilation dependencies.
// These are only used when a session is owned by a team or when graph execution
// is triggered from the chat orchestrator.
type TeamOrchestrationDeps struct {
	TeamUC           *biz.TeamUsecase
	TeamsNative      biz.TeamRunnerWirePort
	GraphFactory     biz.GraphBuilderFactory
	Graphs           *biz.GraphUsecase
	Tasks            *biz.TaskUsecase
	TeamGraphCoord   biz.TeamGraphCoordPort
	TeamMediator     biz.TeamMediatorPort
	SpiritUC         biz.SpiritTeamController
	TaskPlanner      biz.TaskPlannerPort
	AgentAllocator   biz.AgentAllocatorPort
	TaskOrchestrator biz.TaskOrchestratorPort
	// P1 fix (2026-06-18): Previously-orphan graph components now wired into
	// production via TeamOrchestrationDeps. NL2GraphConverter enables natural
	// language → graph build config conversion; RuntimeReplanner enables
	// automatic replanning on graph node failures.
	NL2GraphConverter graph.NL2GraphConverter
	RuntimeReplanner  graph.RuntimeReplanner
}

// ChannelTurnJobDeps groups channel turn job tracking and session run management.
// These are used for channel async job lifecycle.
type ChannelTurnJobDeps struct {
	TurnJobs    *biz.ChannelTurnJobUsecase
	SessionRuns *biz.SessionRunUsecase
	Channels    *biz.ChannelUsecase
}

// ChannelNotifierDeps groups notification dependencies for session run escalation.
type ChannelNotifierDeps struct {
	RunEscalation SessionRunEscalationNotifier
}

// ChatChannelDeps groups channel turn job and notification dependencies.
type ChatChannelDeps struct {
	ChJobs   ChannelTurnJobDeps
	ChNotify ChannelNotifierDeps
}

// chatTurnCoreDeps groups core turn execution dependencies: TurnDeps, RuntimeTooling,
// admission gate, admission usecase, and turn timeout. Consolidating these into a
// single struct reduces ChatOrchestrator's field count (AS-COG-01).
type chatTurnCoreDeps struct {
	TD          rt.TurnDeps
	RT          RuntimeTooling
	AdmitGate   *turn.AdmissionGate
	Admission   *biz.TurnAdmissionUsecase
	TurnTimeout time.Duration
	StepReader  biz.StepV2Reader
	StepWriter  biz.StepV2Writer
	TurnReader  biz.TurnV2Reader
	TaskV2      biz.TaskV2Repo
}

// chatTurnLifecycle combines session state transition, turn metrics recording,
// and turn event publishing into a single composite interface.
// Merging 3 sub-manager interfaces into 1 reduces ChatOrchestrator's field count (AS-COG-01).
type chatTurnLifecycle interface {
	sessionStateTransitor
	turnRecorder
	turnEventPublisher
}

// chatRunManager combines run status tracking, pending queue management,
// await coordination, and session run lifecycle into a single composite interface.
// Merging 4 sub-manager interfaces into 1 reduces ChatOrchestrator's field count (AS-COG-01).
type chatRunManager interface {
	runStatusTracker
	pendingQueueManager
	awaitCoordinator
	sessionRunLifecycle
}

// ChatOrchestrator owns the turn lifecycle: admission, execution, status tracking,
// and post-turn side effects. ChatService delegates all orchestration work here.
//
// Field count: 13 (well under AS-COG-01 limit of 15).
type ChatOrchestrator struct {
	core         chatTurnCoreDeps
	channelDeps  ChatChannelDeps
	usageDeps    ChatUsageDeps
	teamExecDeps ChatTeamDeps
	evoDeps      ChatEvolutionDeps
	infraDeps    ChatInfraDeps

	runs       *rt.RunRegistry
	chatUC     *biz.ChatUsecase
	turnLC     chatTurnLifecycle
	runMgr     chatRunManager
	agentBuild agentBuildDirector

	// cmdSafetyChecker enforces command safety rules (protected paths like
	// .aws/.ssh/.env) on every tool call via the framework's per-run
	// permission policy. Non-protected tools pass through with zero overhead.
	cmdSafetyChecker *security.CommandSafetyPermissionChecker

	// v2Seq is the v2 Sequencer (persist + WS) extracted from V2ProjectorFactory.
	v2Seq rt.EventPublisher

	// planBoardOrch resolves check_progress/cancel by PlanBoard.ID when the
	// legacy OrchestrationRepository has no row (C-18). May be nil.
	planBoardOrch tools.PlanBoardOrchFallback

	// immediateFactWriter persists <fact> tags from agent responses to memory_fact
	// immediately after each turn, bridging the async gap to Sleep-time consolidation.
	immediateFactWriter *biz.ImmediateFactWriter

	// pendingClarifications is a process-local hot cache of in-flight
	// clarification resume state. Source of truth is the persisted clarify
	// Step envelope; cache miss (restart / other replica) rebuilds from it.
	pendingClarifications clarificationPendingCache

	// voiceDelegationGw 是 delegate_to_spirit 工具的 turn 提交网关（M74 V9）。
	// ProvideChatService 启动期回填（Wire 环：ChatService → orch → gateway →
	// ChatService；SetPlanBoardOrch 先例）。启动后只读，无需锁。
	voiceDelegationGw biz.TurnExecutorGateway

	// resumeAwaitFn is a test seam for submitAwaitReply's restart-recovery
	// branch. Nil in production → resumeAwaitAfterRestart.
	resumeAwaitFn func(ctx context.Context, sessionID, reply, runID string) error

	// turnIdem 是提交幂等键登记表（P3）：按 session+request_id 去重，
	// 客户端重试/双击/断连重发不产生重复消息与重复 turn。
	turnIdem *turnIdemRegistry

	// pendingLoops 是 pending-queue 排空循环的 per-session single-flight
	// 登记表（P0 FR-1）：processPendingQueue 入口同步 LoadOrStore，重复触发
	// 合并；goroutine 退出时 Delete 并按需接力。替代
	// drainPendingAfterDispatchTeamTurn 的 inPendingLoop(appctx.Ctx()) 死守卫
	//（appctx.Ctx() 为全局生命周期 ctx，永不携带 pendingQueueLoopKey）。
	pendingLoops sync.Map

	// gateHysteresis 是预规划门控的会话级滞回热缓存（P2-⑤ R4-Q9）：
	// 连续 2 轮同向越阈才切档，压住话题漂移引起的档位抖动。
	gateHysteresis *gateHysteresisStore

	sweepStop chan struct{}
	// closeOnce makes Close idempotent (review #1, 2026-10-18): Close used to
	// do a non-blocking send on sweepStop, which was silently dropped whenever
	// sweepLoop was busy inside sweepStaleMaps — the sweeper goroutine leaked
	// and Close returned as if it had succeeded.
	closeOnce sync.Once
}

// chatTurnLifecycleImpl combines sessionStateTransitor, turnRecorder, and
// turnEventPublisher into a single struct satisfying chatTurnLifecycle.
type chatTurnLifecycleImpl struct {
	sessionStateTransitor
	turnRecorder
	turnEventPublisher
}

var _ chatTurnLifecycle = (*chatTurnLifecycleImpl)(nil)

// chatRunManagerImpl combines runStatusTracker, pendingQueueManager,
// awaitCoordinator, and sessionRunLifecycle into a single struct satisfying chatRunManager.
type chatRunManagerImpl struct {
	runStatusTracker
	pendingQueueManager
	awaitCoordinator
	sessionRunLifecycle
}

// Sweep resolves the ambiguity between runStatusTracker.Sweep and
// awaitCoordinator.Sweep by delegating to both.
func (m *chatRunManagerImpl) Sweep() {
	m.runStatusTracker.Sweep()
	m.awaitCoordinator.Sweep()
}

var _ chatRunManager = (*chatRunManagerImpl)(nil)

// Accessor methods preserve call-site compatibility after field grouping (AS-COG-01).
func (o *ChatOrchestrator) td() rt.TurnDeps                      { return o.core.TD }
func (o *ChatOrchestrator) tdPtr() *rt.TurnDeps                  { return &o.core.TD }
func (o *ChatOrchestrator) rt() RuntimeTooling                   { return o.core.RT }
func (o *ChatOrchestrator) admitGate() *turn.AdmissionGate       { return o.core.AdmitGate }
func (o *ChatOrchestrator) admission() *biz.TurnAdmissionUsecase { return o.core.Admission }
func (o *ChatOrchestrator) turnTimeout() time.Duration           { return o.core.TurnTimeout }
func (o *ChatOrchestrator) stepReader() biz.StepV2Reader         { return o.core.StepReader }
func (o *ChatOrchestrator) stepWriter() biz.StepV2Writer         { return o.core.StepWriter }
func (o *ChatOrchestrator) turnReader() biz.TurnV2Reader         { return o.core.TurnReader }
func (o *ChatOrchestrator) taskReader() biz.TaskV2Reader         { return o.core.TaskV2 }
func (o *ChatOrchestrator) taskV2Writer() biz.TaskV2Writer       { return o.core.TaskV2 }

// restoredSharedSeqMax 折入三处持久水位（steps_v2 / tasks_v2 /
// event_delivery_outbox）取共享计数器恢复基线（FR-9）。B-06 仅取 steps 位
// 会在"最后几次共享计数分配是关键事件"时把 SeqAssigner 重启到 outbox 水位
// 之下，随后 critical insert 静默撞 UNIQUE(session_id, seq) 整批丢帧；
// H2 折入 tasks，FR-9 再折入 outbox。各位独立容错，任一读到即恢复
// （全失败 ok=false → 沿用出厂 1 起始，与 B-06 前行为一致）。outbox 经
// EventOutboxWatermarkReader 窄口断言——fakes/旧 repo 未实现即静默跳过。
func (o *ChatOrchestrator) restoredSharedSeqMax(ctx context.Context, sessionID string) (int64, bool) {
	var maxSeq int64
	found := false
	if sr := o.stepReader(); sr != nil {
		if v, err := sr.MaxSeqBySpiritSession(ctx, sessionID); err == nil {
			maxSeq, found = v, true
		}
	}
	if tr := o.taskReader(); tr != nil {
		if v, err := tr.MaxSeqBySession(ctx, sessionID); err == nil {
			found = true
			if v > maxSeq {
				maxSeq = v
			}
		}
	}
	if ob, ok := o.infraDeps.EventOutbox.(biz.EventOutboxWatermarkReader); ok {
		if v, err := ob.MaxSeqBySession(ctx, sessionID); err == nil {
			found = true
			if v > maxSeq {
				maxSeq = v
			}
		}
	}
	return maxSeq, found
}

// loadSeqWatermarks 供共享发号器首次取号时自恢复：共享水位取步骤 / 任务 /
// outbox 三处最大值（同 restoredSharedSeqMax），turn 水位取 turns_v2。共享水位
// 一处都读不到时返回错误，让发号器稍后重试，而不是当成 0 从 1 发号。
func (o *ChatOrchestrator) loadSeqWatermarks(ctx context.Context, sessionID string) (int64, int64, error) {
	// 以系统身份读：水位要覆盖会话的全部行，不能被调用方工作区的可见性谓词过滤掉
	ctx = workspace.WithContext(ctx, workspace.SystemWorkspaceID)
	shared, ok := o.restoredSharedSeqMax(ctx, sessionID)
	if !ok {
		return 0, 0, fmt.Errorf("seq watermark unavailable for session %s", sessionID)
	}
	var turn int64
	if tr := o.turnReader(); tr != nil {
		v, err := tr.MaxSeqBySession(ctx, sessionID)
		if err != nil {
			return 0, 0, err
		}
		turn = v
	}
	return shared, turn, nil
}

// restoreV2SeqIfNeeded 在任意 V2 事件发布或任务/步骤建档前，幂等恢复
// 会话共享 seq 计数器与 turn seq 计数器至持久层水位之上。
// 必须在 turn 早期（admit / 澄清门 / sequencer 发布前）调用，避免重启后首轮
// 命中澄清门或发出 system.run_status 时从 1 起号导致时间线倒挂及 outbox seq 冲突。
func (o *ChatOrchestrator) restoreV2SeqIfNeeded(ctx context.Context, sessionID string) {
	f := o.infraDeps.V2ProjectorFactory
	if f == nil || sessionID == "" {
		return
	}
	if maxSeq, ok := o.restoredSharedSeqMax(ctx, sessionID); ok {
		f.RestoreSeqIfNeeded(sessionID, maxSeq)
	}
	if tr := o.turnReader(); tr != nil {
		if maxTurnSeq, err := tr.MaxSeqBySession(ctx, sessionID); err == nil {
			f.RestoreTurnSeqIfNeeded(sessionID, maxTurnSeq)
		}
	}
}

func (o *ChatOrchestrator) team() TeamOrchestrationDeps   { return o.teamExecDeps.Team }
func (o *ChatOrchestrator) chJobs() ChannelTurnJobDeps    { return o.channelDeps.ChJobs }
func (o *ChatOrchestrator) chNotify() ChannelNotifierDeps { return o.channelDeps.ChNotify }

func (o *ChatOrchestrator) artifacts() *biz.ArtifactUsecase            { return o.usageDeps.Artifacts }
func (o *ChatOrchestrator) skillStats() biz.SkillInvocationStatsReader { return o.usageDeps.SkillStats }
func (o *ChatOrchestrator) expAnalytics() *biz.ExperienceAnalyticsUsecase {
	return o.usageDeps.ExpAnalytics
}

func (o *ChatOrchestrator) spiritAssembler() *SpiritTeamAssembler {
	return o.teamExecDeps.SpiritAssembler
}
func (o *ChatOrchestrator) spiritSynthesis() *SpiritSynthesisService {
	return o.teamExecDeps.SpiritSynthesis
}
func (o *ChatOrchestrator) teamStarter() biz.TeamStarterPort { return o.teamExecDeps.TeamStarter }
func (o *ChatOrchestrator) graphExec() biz.GraphExecutor     { return o.teamExecDeps.GraphExec }

func (o *ChatOrchestrator) skillIntel() *biz.SkillIntelligenceUsecase { return o.evoDeps.SkillIntel }
func (o *ChatOrchestrator) evolution() *biz.EvolutionUsecase          { return o.evoDeps.Evolution }

func (o *ChatOrchestrator) a2aUC() *biz.A2AUsecase           { return o.infraDeps.A2AUC }
func (o *ChatOrchestrator) outboundRouter() *outbound.Router { return o.infraDeps.OutboundRouter }
func (o *ChatOrchestrator) subAgentService() *subagenttool.Service {
	return o.infraDeps.SubAgentService
}
func (o *ChatOrchestrator) lg() loggateway.Logger { return o.infraDeps.LG }

// immediateFactWriter returns the ImmediateFactWriter for persisting <fact> tags.
// Returns nil when memory consolidation writer is not wired (graceful degradation).
func (o *ChatOrchestrator) factWriter() *biz.ImmediateFactWriter { return o.immediateFactWriter }

// profileResolver returns the Wire-injected ProfileResolver, or nil when not
// configured. Callers must nil-check before use.
func (o *ChatOrchestrator) profileResolver() *chatagent.ProfileResolver {
	return o.infraDeps.ProfileResolver
}

// heartbeatEmitter returns the Wire-injected RunHeartbeatEmitter, or nil when
// not configured. Callers must nil-check before use.
func (o *ChatOrchestrator) heartbeatEmitter() *RunHeartbeatEmitter {
	return o.infraDeps.HeartbeatEmitter
}

// deadLetterQueue returns the Wire-injected DeadLetterQueue for pending-queue
// failures (A4), or nil when not configured. Callers must nil-check before use.
func (o *ChatOrchestrator) deadLetterQueue() *lifecycle.DeadLetterQueue {
	return o.infraDeps.DeadLetterQueue
}

// memberSessions returns the Wire-injected MemberSessionV2Repo, or nil when
// not configured. Used by PauseSession/ResumeSession to sync v2 status.
func (o *ChatOrchestrator) memberSessions() biz.MemberSessionV2Repo {
	return o.infraDeps.MemberSessions
}

// Sub-manager accessors delegate to the composite interfaces.
func (o *ChatOrchestrator) sessionStateMgr() sessionStateTransitor { return o.turnLC }
func (o *ChatOrchestrator) turnMetrics() turnRecorder              { return o.turnLC }
func (o *ChatOrchestrator) eventPublisher() turnEventPublisher     { return o.turnLC }
func (o *ChatOrchestrator) runStatus() runStatusTracker            { return o.runMgr }
func (o *ChatOrchestrator) pendingQ() pendingQueueManager          { return o.runMgr }
func (o *ChatOrchestrator) awaitCoord() awaitCoordinator           { return o.runMgr }
func (o *ChatOrchestrator) sessionRunLC() sessionRunLifecycle      { return o.runMgr }

// ChatTurnDeps groups turn execution lifecycle dependencies: session pipeline,
// run registry, runtime tooling, admission control, and turn timeout.
type ChatTurnDeps struct {
	rt.TurnDeps
	Runs         *rt.RunRegistry
	PendingQueue *rt.PendingMessageQueue
	RT           RuntimeTooling
	TurnTimeout  time.Duration
	Admission    *biz.TurnAdmissionUsecase
	StepReader   biz.StepV2Reader
	StepWriter   biz.StepV2Writer
	// TurnReader backs the R4-Q3 per-session turn-seq restore after process
	// restart (MaxSeqBySession). Nil = restore skipped (fresh counter from 1).
	TurnReader biz.TurnV2Reader
	// TaskV2 backs interrupted-task resume (L3): GetTask pre-check +
	// ResumeInterruptedTask CAS. Nil = resume unavailable (Internal error).
	TaskV2 biz.TaskV2Repo
}

// ChatUsageDeps groups usage tracking, monitoring, artifact, and analytics dependencies.
type ChatUsageDeps struct {
	Usage        *biz.UsageUsecase
	Monitor      *biz.MonitorUsecase
	Artifacts    *biz.ArtifactUsecase
	SkillStats   biz.SkillInvocationStatsReader
	ExpAnalytics *biz.ExperienceAnalyticsUsecase
}

// ChatTeamDeps groups team orchestration, graph execution, and spirit assembly dependencies.
type ChatTeamDeps struct {
	Team            TeamOrchestrationDeps
	TeamStarter     biz.TeamStarterPort
	GraphExec       biz.GraphExecutor
	SpiritAssembler *SpiritTeamAssembler
	SpiritSynthesis *SpiritSynthesisService
}

// ChatEvolutionDeps groups skill evolution and agent evolution dependencies.
type ChatEvolutionDeps struct {
	// SkillIntel is the ADR-3 unified evolution-suggestion entry point
	// (skills_butler tools route here; the legacy SkillEvolutionUsecase
	// proposal view was deleted in ADR-3-C5).
	SkillIntel *biz.SkillIntelligenceUsecase
	Evolution  *biz.EvolutionUsecase
}

// ChatInfraDeps groups cross-cutting infrastructure dependencies: logging,
// orchestration cache, A2A, MCP, outbound routing, sub-agent service, and
// the biz-layer turn lifecycle usecase.
type ChatInfraDeps struct {
	LG              loggateway.Logger
	OrchCache       *biz.OrchestrationCache
	A2AUC           *biz.A2AUsecase
	MCPServers      *biz.MCPServerUsecase
	OutboundRouter  *outbound.Router
	SubAgentService *subagenttool.Service
	TurnLifecycle   *biz.TurnLifecycleUsecase
	// HeartbeatEmitter publishes run_heartbeat events so the frontend can
	// detect stale runs within 30s (P1-7). When nil, no heartbeats are
	// emitted and stale detection degrades gracefully.
	HeartbeatEmitter *RunHeartbeatEmitter
	// DeadLetterQueue holds pending-queue messages that failed processing
	// (A4). When nil, failed messages are only logged (legacy behavior).
	DeadLetterQueue *lifecycle.DeadLetterQueue
	// ProfileResolver resolves the active runtime profile for an agent
	// and converts it to framework RunOptions applied per turn. When nil,
	// no profile overrides are applied (graceful degradation).
	ProfileResolver *chatagent.ProfileResolver
	// V2ProjectorFactory creates per-turn v2 ActivityProjector instances.
	// Each turn (spirit + each team member) gets its own instance, isolating
	// per-turn streaming state. The factory shares the singleton Sequencer +
	// SeqAssigner so Seq allocation remains globally monotonic per spirit
	// session. Wired via Wire DI; nil = v2 disabled.
	V2ProjectorFactory *v2.ProjectorFactory
	// EventOutbox 是 B-06 关键事件持久出口（FR-9）：恢复共享计数器时折入
	// outbox 水位（restoredSharedSeqMax 经窄口 EventOutboxWatermarkReader
	// 断言取 MaxSeqBySession）。nil = 不折入（退回 steps+tasks 两位水位）。
	EventOutbox biz.EventDeliveryOutboxRepo
	// MemberSessions looks up/upserts v2 MemberSession rows (PauseSession /
	// ResumeSession sync). Optional: nil disables member pause projection.
	MemberSessions biz.MemberSessionV2Repo
	// MemoryConsolidationWriter persists facts to memory_fact. Used to create
	// ImmediateFactWriter for <fact> tag extraction. When nil, immediate fact
	// extraction is disabled (graceful degradation).
	MemoryConsolidationWriter biz.MemoryConsolidationWriter
	// FactIndexSync 即时事实写入后的 embedding 索引回采（P2-2，对齐 auto_memory
	// 范式）。nil 时跳过即时同步，由 reconciler cron 最终一致兜底。
	FactIndexSync biz.MemoryFactIndexSyncer
	// SkillEmbedder 供 memory_butler selective_remember 语义判重（P2-3）等
	// 场景使用（生产为 MultiProviderEmbedder）。nil 时相关工具降级字符串判重。
	SkillEmbedder biz.SkillEmbedder
	// MemoryConflictDetector arbitrates governable fact kinds for the
	// memory_remember explicit-memory tool (FR-M4). Optional: nil disables
	// conflict governance (writes still succeed).
	MemoryConflictDetector biz.MemoryConflictDetector
	// OrgReader 是 G-08（ADR-KN-20261020-D/F）runCtx org scope 解析的组织读取端口：
	// prepareRunContext 按当前 Agent 挂岗解析 {position, department} 并 stamp 进
	// runCtx，shared 档知识文档据此判定部门/岗位级可见性。nil = 不 stamp
	// （fail-closed：shared 档仅属主可见）。
	OrgReader biz.OrganizationReader
	// MemoryConflictStore applies supersede/mark-conflict decisions for the
	// memory_remember tool (FR-M4). Optional: nil skips governance application.
	MemoryConflictStore biz.L3ConflictStore
	// MemoryPreferenceLister lists active preference/identity facts so
	// ImmediateFactWriter can supersede same-slot updates in the chat turn
	// (no Sleep-time wait). Optional: nil skips slot governance.
	MemoryPreferenceLister biz.MemoryPreferenceLister
	// VoiceDelegation 是语音委派登记表单例（M74 V9，设计 74 §15.4-C）。
	// Wire 提供；voiceButlerTools 注入 delegate_to_spirit 工具。
	// nil = 委派工具不挂载（语音助手退化为纯快答）。
	VoiceDelegation *voice.DelegationRegistry
	// DecisionCollector 是 M80 决策记录入口（HITL 工具确认 hitl_approval 双写）。
	// 必须经本字段透传到 chatAgentBuildDirector——BuildTRPCDeps 每轮自建
	// TRPCBuilderDeps，不读 wire 的 provideTRPCBuilderDeps 产物（2026-08-27
	// 验收3 根修：漏接则 emitToolConfirmDecisionRecord 遇 nil 静默跳过）。
	// nil 时决策记录静默降级（测试/CLI）。
	DecisionCollector decision.Collector
	// TurnSubmitClaimer persists chat submit/enqueue idempotency keys
	// (chat_turn_submit_claim). Optional: nil keeps memory-only 30min registry.
	TurnSubmitClaimer TurnSubmitClaimer
}

// ChatOrchestratorDeps groups all dependencies for ChatOrchestrator construction.
// Sub-aggregates (ChatTurnDeps, ChatUsageDeps, ChatTeamDeps, ChatEvolutionDeps,
// ChatInfraDeps, ChatChannelDeps) reduce the flat parameter count and make
// responsibility boundaries explicit.
type ChatOrchestratorDeps struct {
	Turn      ChatTurnDeps
	Usage     ChatUsageDeps
	Channel   ChatChannelDeps
	Team      ChatTeamDeps
	Evolution ChatEvolutionDeps
	Infra     ChatInfraDeps
}

func coalesceRunRegistry(r *rt.RunRegistry) *rt.RunRegistry {
	if r != nil {
		return r
	}
	return rt.NewRunRegistry()
}

func coalescePendingQueue(q *rt.PendingMessageQueue) *rt.PendingMessageQueue {
	if q != nil {
		return q
	}
	return rt.NewPendingMessageQueue()
}

func newImmediateFactWriterWithSlotGovernor(infra ChatInfraDeps) *biz.ImmediateFactWriter {
	w := biz.NewImmediateFactWriter(infra.MemoryConsolidationWriter, infra.FactIndexSync, infra.LG)
	if w != nil {
		w.SetSlotGovernor(infra.MemoryPreferenceLister, infra.MemoryConflictStore)
	}
	return w
}

func NewChatOrchestrator(deps ChatOrchestratorDeps) *ChatOrchestrator {
	runs := coalesceRunRegistry(deps.Turn.Runs)
	pending := coalescePendingQueue(deps.Turn.PendingQueue)
	sessionLocks := biz.NewSessionLockManager()
	var v2Seq rt.EventPublisher
	if pf := deps.Infra.V2ProjectorFactory; pf != nil {
		v2Seq = pf.Seq()
	}
	chatUC := NewChatUsecaseFromDeps(runs, pending, sessionLocks, deps.Turn.Sessions, deps.Turn.Pipeline.EventBus, v2Seq, deps.Infra.LG)
	// Wire provider/model resolution ports (BA4): biz-layer methods need
	// access to RefineLLM config, LLM catalog, and session updates.
	chatUC.SetRefineLLMLookup(deps.Turn.ReadDeps.Settings)
	chatUC.SetModelLister(deps.Turn.ReadDeps.LLM)
	chatUC.SetSessionUpdater(deps.Turn.Sessions)

	// Build individual sub-managers first.
	stateMgr := sessionStateTransitor(deps.Infra.TurnLifecycle)
	metrics := turnRecorder(newChatTurnMetrics(deps.Turn.Sessions, deps.Usage.Usage, deps.Usage.Monitor, deps.Infra.LG))
	evtPub := turnEventPublisher(newChatTurnEventPublisher(deps.Turn.Sessions, deps.Turn.Pipeline.EventBus, v2Seq, deps.Infra.LG))
	rStatus := runStatusTracker(newChatRunStatusTracker(runs, deps.Turn.Sessions, deps.Turn.Pipeline.EventBus, deps.Infra.LG))
	pendQ := pendingQueueManager(newChatPendingQueueManager(chatUC))
	awaitCoord := awaitCoordinator(newChatAwaitCoordinator(chatAwaitCoordinatorDeps{
		ChatUC:       chatUC,
		RunStatus:    rStatus,
		SessionState: stateMgr,
		SessionRT: func() *araneasession.Runtime {
			if deps.Turn.SessionRT != nil {
				return deps.Turn.SessionRT
			}
			if deps.Turn.Persist.Session == nil {
				return nil
			}
			return araneasession.NewRuntime(deps.Turn.Persist.Session, deps.Infra.LG)
		},
		EventBus: deps.Turn.Pipeline.EventBus,
		Seq:      v2Seq,
		Logger:   deps.Infra.LG,
	}))
	sessRunLC := sessionRunLifecycle(newChatSessionRunLifecycle(chatSessionRunLifecycleDeps{
		SessionRuns:  deps.Channel.ChJobs.SessionRuns,
		Channels:     deps.Channel.ChJobs.Channels,
		Sessions:     deps.Turn.Sessions,
		RunStatus:    rStatus,
		SessionState: stateMgr,
		Runs:         runs,
		Escalation:   deps.Channel.ChNotify.RunEscalation,
		Plans:        deps.Team.Team.TaskPlanner,
		Logger:       deps.Infra.LG,
	}))

	turnTimeout := deps.Turn.TurnTimeout
	if turnTimeout <= 0 {
		turnTimeout = chatagent.DefaultTurnTimeout
	}

	o := &ChatOrchestrator{
		core: chatTurnCoreDeps{
			TD:          deps.Turn.TurnDeps,
			RT:          deps.Turn.RT,
			Admission:   deps.Turn.Admission,
			TurnTimeout: turnTimeout,
			TurnReader:  deps.Turn.TurnReader,
			StepReader:  deps.Turn.StepReader,
			StepWriter:  deps.Turn.StepWriter,
			TaskV2:      deps.Turn.TaskV2,
		},
		channelDeps:         deps.Channel,
		usageDeps:           deps.Usage,
		teamExecDeps:        deps.Team,
		evoDeps:             deps.Evolution,
		infraDeps:           deps.Infra,
		runs:                runs,
		chatUC:              chatUC,
		v2Seq:               v2Seq,
		immediateFactWriter: newImmediateFactWriterWithSlotGovernor(deps.Infra),
		turnIdem:            newTurnIdemRegistry(),
		gateHysteresis:      newGateHysteresisStore(),
		turnLC: &chatTurnLifecycleImpl{
			sessionStateTransitor: stateMgr,
			turnRecorder:          metrics,
			turnEventPublisher:    evtPub,
		},
		runMgr: &chatRunManagerImpl{
			runStatusTracker:    rStatus,
			pendingQueueManager: pendQ,
			awaitCoordinator:    awaitCoord,
			sessionRunLifecycle: sessRunLC,
		},
		cmdSafetyChecker: security.NewCommandSafetyPermissionChecker(deps.Infra.LG),
	}
	// 发号器自恢复（对话页检查报告 §7.5 第三步）：任何入口首次为某会话取号前，
	// 计数器自己读持久水位，不再依赖各入口记得先调 restoreV2SeqIfNeeded。
	// 必须在下面的 RecoverSessions 等启动恢复之前装上，否则恢复出来的会话仍从 1 发号。
	if pf := deps.Infra.V2ProjectorFactory; pf != nil {
		pf.SetSeqWatermarkLoader(o.loadSeqWatermarks)
	}
	if deps.Infra.TurnSubmitClaimer != nil {
		o.turnIdem.setDurable(deps.Infra.TurnSubmitClaimer, deps.Infra.LG)
	}
	o.agentBuild = newChatAgentBuildDirector(chatAgentBuildDirectorDeps{
		TurnDeps:       deps.Turn.TurnDeps,
		RT:             deps.Turn.RT,
		AwaitCoord:     awaitCoord,
		SubAgentSvc:    deps.Infra.SubAgentService,
		OutboundRouter: deps.Infra.OutboundRouter,
		A2AEnabled:     deps.Infra.A2AUC != nil,
		Decisions:      deps.Infra.DecisionCollector,
		CustomToolFunc: func(ctx context.Context, ag biz.Agent) []trpctool.Tool {
			var tools []trpctool.Tool
			tools = append(tools, o.cliAdminTools(ctx, ag)...)
			tools = append(tools, o.spiritCustomTools(ag)...)
			tools = append(tools, o.skillsButlerTools(ctx, ag)...)
			tools = append(tools, o.memoryButlerTools(ctx, ag)...)
			tools = append(tools, o.voiceButlerTools(ctx, ag)...)
			tools = append(tools, o.memoryRememberTools(ag)...)
			tools = append(tools, o.deliverableReaderTools()...)
			tools = append(tools, o.memberFSDeptMailTools(ag)...)
			tools = append(tools, o.orgInspectTools(ag)...)
			tools = append(tools, o.sessionAccessTools(ag)...)
			return tools
		},
		Logger: deps.Infra.LG,
	})
	o.core.AdmitGate = newTurnAdmissionGate(turn.RunRegistryAdapter{Registry: runs}, chatUC, pendQ.SessionPendingMergeFollowup)

	// Wire the threshold resolver so that TurnAdmissionUsecase.EvaluateContextPressure
	// uses the orchestrator's channel-aware threshold lookup policy.
	if o.admission() != nil {
		o.admission().SetThresholdResolver(biz.ThresholdResolverFunc(o.resolveContextAdmissionThresholdForSession))
		// Wire the channel config resolver so channel entry points use the
		// long-task config threshold directly instead of the agent L0 threshold.
		if o.sessionRunLC() != nil {
			o.admission().SetChannelConfigResolver(biz.ChannelLongTaskConfigResolverFunc(o.sessionRunLC().ResolveChannelLongTaskConfig))
		}
	}

	if deps.Team.Team.TeamsNative != nil {
		deps.Team.Team.TeamsNative.SetAwaitHookProvider(func(runCtx context.Context, sessionID, runID string) biz.AwaitReplyFunc {
			return o.awaitCoord().MakeAwaitReplyFunc(runCtx, sessionID, runID)
		})
		// 2026-07-28 修复3：装配 runner 侧真实产出闸门——DAG 团队无
		// set_deliverable 交付物时 veto run success（FSM 终态不可逆，
		// 必须在 success 转换前拦截）。与 HandleTeamTurnResult 的
		// service 闸门互为双保险。
		if deps.Team.Team.SpiritUC != nil {
			deps.Team.Team.TeamsNative.SetDeliverableGate(deps.Team.Team.SpiritUC.HasRealDeliverable)
			// 2026-08-08 问题3c：装配上游交付物种子——DAG 下游团队 turn 启动时
			// 注入 graph 初始 state，成员 get_deliverable 直接读上游 topic。
			deps.Team.Team.TeamsNative.SetUpstreamDeliverableSeed(deps.Team.Team.SpiritUC.UpstreamDeliverableSeed)
			// G3+G4（ADR-G 2026-08-14）：装配交付物质量门 + 修订 followup 通道。
			// 质量门在二元门之后评估内容质量（pass/revise，J2 充分性 / J3 占位
			// 拒答 / J4 成员异常）；打回反馈经 P2-3 followup 路基入队，当前 turn
			// 结束后作为新 turn 输入驱动团队修订。拒收（无活动 run/队列满）转为
			// error → runner 侧 fail-open 放行（不得出现「打回了却没人修」）。
			deps.Team.Team.TeamsNative.SetQualityGate(deps.Team.Team.SpiritUC.EvaluateDeliverableQuality)
			deps.Team.Team.TeamsNative.SetRevisionEnqueuer(func(_ context.Context, sessionID, content string) error {
				accepted, _, _, reason, err := chatUC.EnqueueUserMessageWithKind(sessionID, content, biz.ChatEnqueueKindFollowup, false)
				if err != nil {
					return err
				}
				if !accepted {
					return fmt.Errorf("质量门修订 followup 入队被拒: %s", reason)
				}
				return nil
			})
			// R5 无进展审计纠偏注记（79-runtime-governance）：与修订同一 followup
			// 通道入队，当前 turn 结束后作为新 turn 输入，成员携历史上下文读到。
			// 拒收同样转 error——runner 侧仅记日志不阻断审计计数与 Cancel 裁决。
			deps.Team.Team.TeamsNative.SetNoProgressEnqueuer(func(_ context.Context, sessionID, content string) error {
				accepted, _, _, reason, err := chatUC.EnqueueUserMessageWithKind(sessionID, content, biz.ChatEnqueueKindFollowup, false)
				if err != nil {
					return err
				}
				if !accepted {
					return fmt.Errorf("无进展纠偏注记 followup 入队被拒: %s", reason)
				}
				return nil
			})
		}
		if deps.Team.Team.TeamMediator != nil {
			deps.Team.Team.TeamsNative.SetMediator(deps.Team.Team.TeamMediator)
			deps.Team.Team.TeamMediator.SetFinisher(deps.Team.Team.TeamsNative)
			if deps.Team.Team.TeamGraphCoord != nil {
				deps.Team.Team.TeamGraphCoord.SetFinisher(deps.Team.Team.TeamMediator)
				// Runner → Mediator → Coordinator → Mediator.SetCoordinator
				// （team/runner.go 约定顺序）：缺这一步会导致 RegisterTeamGraphExecution
				// 等协调调用全部跳过，graph_executions 不落库。
				deps.Team.Team.TeamMediator.SetCoordinator(deps.Team.Team.TeamGraphCoord)
				deps.Team.Team.TeamGraphCoord.RecoverSessions(context.Background())
			}
		}
	}

	o.sweepStop = make(chan struct{})
	safego.GoBackground("orch-map-sweep", o.sweepLoop)
	return o
}

// Compile-time interface assertions.
var (
	_ biz.TurnExecutor          = (*ChatOrchestrator)(nil)
	_ biz.ChannelTurnGateway    = (*ChatService)(nil)
	_ biz.TurnExecutorGateway   = (*ChatService)(nil)
	_ biz.TurnRunControlGateway = (*ChatService)(nil)
	_ biz.TurnGateway           = (*ChatService)(nil)
	_ biz.TurnControlGateway    = (*ChatService)(nil)
	_ biz.DurableResumeGateway  = (*ChatService)(nil)
	_ biz.PendingQueueGateway   = (*ChatService)(nil)
	_ biz.A2ARunnerFactory      = (*ChatService)(nil)
)

// Execute implements biz.TurnExecutor — the shared entry point for all turn
// execution paths (Web, WS, Channel, Cron, A2A).
//
// 澄清等待态的自由回复拦截在 runNativeAgentTurnBody（Sessions.Get 之后）：
// 内存 cache 命中走热路径；重启/其他副本 cache 缺失时用会话状态门闩 +
// 持久化 clarify Step 信封重建，避免每个 turn 额外查库。
func (o *ChatOrchestrator) Execute(ctx context.Context, input biz.TurnInput) (biz.TurnResult, error) {
	return o.RunNativeAgentTurnWithOutcome(ctx, input)
}

// SetPlanBoardOrch injects the PlanBoard-backed progress/cancel fallback (C-18).
// Called from ProvideChatService after PlanExecutor construction.
func (o *ChatOrchestrator) SetPlanBoardOrch(f tools.PlanBoardOrchFallback) {
	if o == nil {
		return
	}
	o.planBoardOrch = f
}

func (o *ChatOrchestrator) planBoardOrchFallback() tools.PlanBoardOrchFallback {
	if o == nil {
		return nil
	}
	return o.planBoardOrch
}

// SetVoiceDelegationGateway 回填 delegate_to_spirit 的 turn 提交网关
// （M74 V9）。ProvideChatService 构造后调用，打破 Wire 环（SetPlanBoardOrch 同款）。
func (o *ChatOrchestrator) SetVoiceDelegationGateway(gw biz.TurnExecutorGateway) {
	if o == nil {
		return
	}
	o.voiceDelegationGw = gw
}

func (o *ChatOrchestrator) voiceDelegationGateway() biz.TurnExecutorGateway {
	if o == nil {
		return nil
	}
	return o.voiceDelegationGw
}

// RunGateway exposes the shared session run registry.
func (o *ChatOrchestrator) RunGateway() rt.RunGateway {
	return o.runs
}

// HasActiveRun reports whether a session has an in-flight run.
func (o *ChatOrchestrator) HasActiveRun(sessionID string) bool {
	return o.runs.HasActive(sessionID)
}

// HasActiveRunner reports whether the active run has a live trpc runner (steer-ready).
func (o *ChatOrchestrator) HasActiveRunner(sessionID string) bool {
	if o == nil || o.runs == nil {
		return false
	}
	_, _, ok := o.runs.ActiveRunner(sessionID)
	return ok
}

// CancelRun stops the active run for a session.
func (o *ChatOrchestrator) CancelRun(ctx context.Context, sessionID string) bool {
	// P0-01 fix: verify session ownership before cancelling (fail closed on lookup error).
	authUserID := ctxuser.FromContext(ctx)
	if authUserID != ctxuser.DefaultUserID {
		if o.td().Sessions == nil {
			o.lg().Warn("cancel denied: session store unavailable",
				loggateway.StepID("chat.cancel_ownership"),
				loggateway.SessionID(sessionID),
				loggateway.Str("auth_user", authUserID))
			return false
		}
		sess, err := o.td().Sessions.Get(ctx, sessionID)
		if err != nil {
			o.lg().Warn("cancel denied: session lookup failed",
				loggateway.StepID("chat.cancel_ownership"),
				loggateway.SessionID(sessionID),
				loggateway.Str("auth_user", authUserID),
				loggateway.Err(err))
			return false
		}
		if !workspace.IsSystem(ctx) {
			if err := workspace.AssertWorkspace(workspace.IDFromContext(ctx), sess.WorkspaceID); err != nil {
				o.lg().Warn("cancel denied: workspace isolation mismatch",
					loggateway.StepID("chat.cancel_ownership"),
					loggateway.SessionID(sessionID),
					loggateway.Str("auth_user", authUserID),
					loggateway.Err(err))
				return false
			}
		}
		if sess.UserID != "" && authUserID != sess.UserID {
			o.lg().Warn("cancel denied: session ownership mismatch",
				loggateway.StepID("chat.cancel_ownership"),
				loggateway.SessionID(sessionID),
				loggateway.Str("auth_user", authUserID),
				loggateway.Str("session_user", sess.UserID))
			return false
		}
	}
	return o.cancelActiveRun(ctx, sessionID)
}

// LastPendingMessageID returns the most recently enqueued pending message id.
func (o *ChatOrchestrator) LastPendingMessageID(sessionID string) string {
	return o.pendingQ().LastPendingMessageID(sessionID)
}

// GetPendingMessages returns pending messages for a session.
func (o *ChatOrchestrator) GetPendingMessages(sessionID string) []biz.PendingQueueEntry {
	return o.pendingQ().GetPendingMessages(sessionID)
}

// CancelPendingMessage cancels a pending message.
func (o *ChatOrchestrator) CancelPendingMessage(sessionID, pendingID string) bool {
	return o.pendingQ().CancelPendingMessage(sessionID, pendingID)
}

// UpdatePendingMessage updates a pending message's content.
func (o *ChatOrchestrator) UpdatePendingMessage(sessionID, pendingID, content string) bool {
	return o.pendingQ().UpdatePendingMessage(sessionID, pendingID, content)
}

// EnqueueUserMessage enqueues a user message when a turn is active.
func (o *ChatOrchestrator) EnqueueUserMessage(sessionID, content string) (accepted, queued bool, pendingID, rejectReason string, err error) {
	return o.pendingQ().EnqueueUserMessage(sessionID, content)
}

// EnqueueUserMessageWithKind enqueues with an explicit injection level (P2-3:
// steer / followup / inject). Callers that do not care should use
// EnqueueUserMessage (defaults to steer-first auto behavior).
func (o *ChatOrchestrator) EnqueueUserMessageWithKind(sessionID, content, kind string) (accepted, queued bool, pendingID, rejectReason string, err error) {
	return o.pendingQ().EnqueueUserMessageWithKind(sessionID, content, kind)
}

// SetSessionPendingMergeFollowup toggles followup merge for pending queue enqueues (CH-BOR-01).
func (o *ChatOrchestrator) SetSessionPendingMergeFollowup(sessionID string, merge bool) {
	o.pendingQ().SetSessionPendingMergeFollowup(sessionID, merge)
}

// InterruptAndSendMessage promotes a pending message to the front, marks it high priority,
// and cancels the current turn so the pending queue processor picks it up next.
func (o *ChatOrchestrator) InterruptAndSendMessage(ctx context.Context, sessionID, pendingEntryID string) error {
	if o == nil || o.chatUC == nil {
		return nil
	}
	if err := o.chatUC.InterruptAndSendMessage(ctx, sessionID, pendingEntryID); err != nil {
		return err
	}
	// P0 FR-5/M-4：取消落空（会话此刻无活跃 run——排队后 run 已结束或进程
	// 重启）时不得将提升后的消息留在队列里搁浅。语义退化为"正常发送"：
	// 会话空闲即触发 pending 排空，被提升的消息按 FIFO 队首先行派发，消息
	// 必达。有 run 时维持原打断语义——取消收账的 EXECUTE 收尾 defer 负责
	// 排空，这里不另起循环（single-flight 亦天然合并重复触发）。
	if o.runs != nil && !o.runs.HasActive(sessionID) {
		o.triggerPendingDrainFromIdle(ctx, sessionID)
	}
	return nil
}

// triggerPendingDrainFromIdle 在无活跃 run 的会话上触发 pending 排空（P0
// FR-5 打断退化发送 / P1 FR-7 恢复队列惰性排空 共用）。会话/Agent 解析失败
// 只记录不阻断——调用方状态不依赖本触发成败。
func (o *ChatOrchestrator) triggerPendingDrainFromIdle(ctx context.Context, sessionID string) {
	if o == nil || o.chatUC == nil || sessionID == "" {
		return
	}
	if len(o.chatUC.GetPendingMessages(sessionID)) == 0 {
		return
	}
	sess, err := o.td().Sessions.Get(ctx, sessionID)
	if err != nil {
		o.lg().Warn("pending drain from idle: get session failed",
			loggateway.SessionID(sessionID), loggateway.Err(err))
		return
	}
	var ag biz.Agent
	if agentID := strings.TrimSpace(sess.AgentID); agentID != "" {
		a, herr := o.hydratedAgent(ctx, agentID)
		if herr != nil {
			o.lg().Warn("pending drain from idle: hydrate agent failed",
				loggateway.SessionID(sessionID), loggateway.Err(herr))
			return
		}
		ag = a
	}
	dialogMode := strings.TrimSpace(sess.DialogMode)
	if dialogMode == "" {
		dialogMode = "default"
	}
	prov, mod := resolveAgentTurnProviderModel("", "", ag, sess)
	o.processPendingQueue(sessionID, sess, ag, dialogMode, prov, mod, "")
}

// DequeuePendingMessage dequeues the next pending message.
func (o *ChatOrchestrator) DequeuePendingMessage(sessionID string) (biz.PendingQueueEntry, bool) {
	return o.pendingQ().DequeuePendingMessage(sessionID)
}

// GetRunStatus returns the current run lifecycle state for a session.
func (o *ChatOrchestrator) GetRunStatus(ctx context.Context, sessionID string) (runID, status, errMsg string, updatedAt string, ok bool) {
	return o.runStatus().GetRunStatus(ctx, sessionID)
}

// ActiveRunner returns the active runner for a session, if any.
func (o *ChatOrchestrator) ActiveRunner(sessionID string) (runner trpcrunner.Runner, requestID string, active bool) {
	return o.runs.ActiveRunner(sessionID)
}

func (o *ChatOrchestrator) transitionSessionStatus(ctx context.Context, sessionID string, targetStatus sessstatus.SessionStatus, reason sessstatus.SessionStatusReason) {
	o.sessionStateMgr().TransitionStatus(ctx, sessionID, targetStatus, reason)
}

// cancelActiveRun cancels the active run for a session.
// C-10: Cancel sets in-memory cancelled status before the turn's Finish defer
// runs; we then persist+publish cancelled so a racing failed path is refused.
func (o *ChatOrchestrator) cancelActiveRun(ctx context.Context, sessionID string) bool {
	if o == nil || sessionID == "" {
		return false
	}
	stopped, runID := o.runs.Cancel(sessionID, "user_cancel")
	if !stopped {
		return false
	}
	// Persist+publish cancelled while the status entry still exists (before
	// the turn defer calls Finish). Prefer a non-cancelled ctx so terminal
	// persist is not aborted by the turn cancellation itself.
	persistCtx := ctx
	if persistCtx == nil || persistCtx.Err() != nil {
		persistCtx = context.Background()
	}
	if err := o.runStatus().SetRunStatus(persistCtx, sessionID, runID, biz.SessionRunPhaseCancelled, ""); err != nil {
		o.lg().Warn("set run status failed on cancel",
			loggateway.StepID("chat.cancel_run"),
			loggateway.Str("session_id", sessionID),
			loggateway.Str("run_id", runID),
			loggateway.Err(err))
	}
	o.transitionSessionStatus(persistCtx, sessionID, sessstatus.SessionStatusInterrupted, sessstatus.StatusReasonUserCancelled)
	if _, err := chatactivity.CancelRunningActivityMessages(persistCtx, o.stepReader(), o.stepWriter(), sessionID, o.lg()); err != nil {
		o.lg().Warn("取消执行卡片查询失败",
			loggateway.StepID("chat.activity.cancel"),
			loggateway.Str("session_id", sessionID),
			loggateway.Err(err),
		)
	}
	return true
}

// CancelRunForPause cancels the active runner for a user-initiated PauseSession
// WITHOUT cancelling in-flight activity cards, WITHOUT transitioning the session
// to interrupted, and WITHOUT emitting a contradictory "cancelled" run status
// ahead of PauseSession's "paused" event.
func (o *ChatOrchestrator) CancelRunForPause(_ context.Context, sessionID string) bool {
	if o == nil || sessionID == "" {
		return false
	}
	stopped, _ := o.runs.Cancel(sessionID, "session_pause")
	return stopped
}

// setRunStatus delegates to the runStatus sub-manager.
func (o *ChatOrchestrator) setRunStatus(ctx context.Context, sessionID, runID, status, errMsg string) {
	if err := o.runStatus().SetRunStatus(ctx, sessionID, runID, status, errMsg); err != nil {
		o.lg().Warn("set run status failed",
			loggateway.StepID("chat.set_run_status"),
			loggateway.Str("session_id", sessionID),
			loggateway.Str("run_id", runID),
			loggateway.Str("status", status),
			loggateway.Err(err))
	}
}

// publishTurnTimeoutNotification pushes a timeout alert via WS so the user knows
// the turn is taking longer than expected, without failing the turn.
func (o *ChatOrchestrator) publishTurnTimeoutNotification(ctx context.Context, sessionID, runID string, timeout time.Duration) {
	monitorBus := o.td().Pipeline.MonitorEventBus
	if monitorBus == nil {
		return
	}
	ev := contract.NewMonitorEvent(contract.MonitorEventTypeAlertNotify, "chat-service")
	ev.SessionID = sessionID
	ev.Metadata = map[string]any{
		"alert_kind":    "turn_timeout",
		"timeout":       timeout.String(),
		"message":       "对话响应时间较长，请耐心等待或手动停止",
		"i18n_key":      "chat.turn.timeout_notify",
		"request_id":    sessionID,
		"invocation_id": runID,
	}
	monitorBus.Publish(ctx, ev)
}

func (o *ChatOrchestrator) lockSession(sessionID string) func() {
	return o.chatUC.LockSession(sessionID)
}

// lockSessionCtx 是 P1 FR-6（89-session-concurrency-hardening / M-1）的
// ctx 化变体：会话互斥上的等待随 ctx 取消解除（见 biz.LockSessionCtx）。
func (o *ChatOrchestrator) lockSessionCtx(ctx context.Context, sessionID string) (func(), error) {
	return o.chatUC.LockSessionCtx(ctx, sessionID)
}

// drainPendingAfterDispatchTeamTurn 在调度/dispatch 路径的 team turn 结束后
// 排空会话排队队列（D2-②，87-orchestration-chain-hardening）。此前排队消息
// 只有 chat 入口（executeTeamTurnViaHooks defer，team_turn_hooks.go:82-92）
// 会排干——调度链启动的 team turn 结束后队列无人消费，「等当前任务结束再
// 执行」类消息静默丢失。镜像入口 defer 语义：后台 ctx 重新读取 session
// （在飞 sess 值已过期）→ 非 pending 循环内 → processPendingQueue。
// TeamRunGuard.DrainPending 的生产回填；注册表 Finish 已由调用方完成。
func (o *ChatOrchestrator) drainPendingAfterDispatchTeamTurn(sessionID string) {
	if o == nil || strings.TrimSpace(sessionID) == "" || o.core.TD.Sessions == nil {
		return
	}
	ctx := appctx.Ctx()
	// 无 inPendingLoop 检查：appctx.Ctx() 是全局生命周期 ctx，永不携带
	// pendingQueueLoopKey，检查恒假（死代码已删，P0 FR-1）。并发排空由
	// processPendingQueue 入口的 pendingLoops single-flight 统一合并。
	sess, err := o.core.TD.Sessions.Get(ctx, sessionID)
	if err != nil {
		o.lg().Warn("drain pending after dispatch team turn: get session failed",
			loggateway.StepID("chat.dispatch_team.drain_pending_get_err"),
			loggateway.Str("session_id", sessionID),
			loggateway.Err(err))
		return
	}
	o.processPendingQueue(sessionID, sess, biz.Agent{}, "", "", "",
		string(chatagent.RootTaskActivityIDFromCtx(ctx)))
}

// AttachNativeTurnAfterHook sets the post-turn hook.
func (o *ChatOrchestrator) AttachNativeTurnAfterHook(hook biz.NativeTurnAfterHook) {
	if o == nil || hook == nil {
		return
	}
	o.core.TD.AfterTurn = hook
}

// AwaitChannel operations delegate to awaitCoord.
func (o *ChatOrchestrator) RegisterAwaitChannel(sessionID string, ch biz.AwaitChannel) {
	o.awaitCoord().RegisterAwaitChannel(sessionID, ch)
}

// Tool-scoped await channel operations (BUG-02, chat-e2e-20260823): address
// one specific parallel tool confirmation instead of the shared session slot.

// hydrateRunStatusFromSession delegates to the runStatus sub-manager.

// canResumeAwait delegates to the awaitCoord sub-manager.
