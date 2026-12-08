package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"strings"
	"time"

	v2 "aranea-agents/internal/agent/v2"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/metrics"
	"aranea-agents/internal/provider"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"

	trpcevent "trpc.group/trpc-go/trpc-agent-go/event"
)

// steerConsumedExtKey 是框架 llmflow steer 消费事件的 extension key
// （上游 internal/state/steer.ExtensionKeyQueuedUserMessage；应用无法 import
// 框架 internal 包，以字面量对齐——若上游改 key，对账退化为"全部未消费"
// 即多回 pending 队列一次（重复执行一轮），不会丢消息——升级框架版本时需
// 复核该 key 是否漂移）。
const steerConsumedExtKey = "trpc_agent.steer.queued_user_message"

// turnStreamConsumer projects trpc events to envelopes, aggregates reply text, and tracks tool state.
type turnStreamConsumer struct {
	firstByteCtx      context.Context
	turnCtx           context.Context
	projectMeta       ProjectMeta
	opts              *StreamConsumeOptions
	result            EventStreamResult
	firstByteReceived *bool
	received          bool
	lg                loggateway.Logger
	consumeStart      time.Time
	// canceled tracks whether the turn was cancelled (context cancellation
	// or first-byte timeout). Set in consume(), read in finalize() to
	// propagate the correct terminal status to OnTurnEnd.
	canceled bool

	// v2Projector is the per-turn v2 ActivityProjector. When non-nil, all
	// trpc events are projected into v2 events (Step/Task/Turn). The v1
	// dual-path has been removed; v2 is the sole projection path.
	// 2026-07-04 问题 4 修复：每个 turn（spirit + 每个 team member）由
	// ProjectorFactory.NewProjector() 创建独立实例，避免共享单例的竞态。
	v2Projector *v2.ActivityProjector

	// doomDetector watches streamed reply deltas for repetitive output.
	// On detection the turn aborts early (result.DoomLoopDetected=true)
	// instead of streaming an unbounded repetitive response.
	doomDetector *DoomLoopDetector

	// chunkEvents 计数高频 chunk 类事件（text_delta/response），用于
	// stream.event 日志采样节流。consume 循环单 goroutine 访问，无需 atomic。
	chunkEvents int64

	// seenResponseIDs / seenToolCallIDs 去重计数 LLM 轮次与工具调用
	// （session_turns.model_call_count / tool_call_count）。consume 循环单
	// goroutine 访问，无需锁。
	seenResponseIDs map[string]struct{}
	seenToolCallIDs map[string]struct{}

	// ── P0-4（A9）invalid 分类观测（consume 循环单 goroutine 访问）──
	// sawFinishReason / lastFinishReason 记录流期间是否观察到 finish_reason
	// 及其最后取值；lastErrorType 记录最后一个错误事件的 Type。三者只在此
	// 处累积事实，分类决策全部留给纯函数 ClassifyInvalidStream。
	sawFinishReason  bool
	lastFinishReason string
	lastErrorType    string
}

// streamEventSampleInterval 是高频流式事件日志的采样间隔（首条 + 每 N 条）。
// 00:52 会话补充取证：consume 循环对每个 event 写一条 stream.event Info
// （实测 8287 条/4min），违反「高频路径计数器限流」红线。
const streamEventSampleInterval = 200

// shouldLogStreamEvent 决定第 count 次（1 起）的 evType 事件是否写日志：
// chunk 类（text_delta/response）单条审计价值近零，采样；tool_call /
// runner_completion / response_error 等重要事件逐条保留。
func shouldLogStreamEvent(evType string, count int64) bool {
	switch evType {
	case "text_delta", "response":
		return count == 1 || count%streamEventSampleInterval == 0
	default:
		return true
	}
}

func newTurnStreamConsumer(
	firstByteCtx, turnCtx context.Context,
	projectMeta ProjectMeta,
	firstByteReceived *bool,
	opts *StreamConsumeOptions,
	lg loggateway.Logger,
) *turnStreamConsumer {
	// 带上 session_id：TTFT/stream 事件可按会话关联（语音延迟分段排查）。
	if projectMeta.SessionID != "" {
		lg = lg.With(loggateway.SessionID(projectMeta.SessionID))
	}
	c := &turnStreamConsumer{
		firstByteCtx:      firstByteCtx,
		turnCtx:           turnCtx,
		projectMeta:       projectMeta,
		opts:              opts,
		firstByteReceived: firstByteReceived,
		lg:                lg,
		// 5 consecutive near-identical substantial deltas (≥20 chars) signals a
		// doom loop. Short structural deltas ("]", "\n", "1.") repeat legitimately
		// and are filtered at observation time.
		doomDetector: NewDoomLoopDetector(5, 0.95),
	}
	// v2 path: wire the v2 projector from opts and start the v2 turn.
	// The v2 projector was pre-configured (Configure) by the chat_orchestrator
	// or team runner before LLM invocation. Each turn gets its own projector
	// instance via ProjectorFactory.NewProjector() (per-turn isolation).
	// OnTurnStart emits task.created + turn.started, preserving any early
	// notice/confirm steps emitted by plugins during the LLM call.
	if opts != nil && opts.V2Projector != nil {
		c.v2Projector = opts.V2Projector
		v2Meta := V2ProjectMetaFromV1(projectMeta)
		c.v2Projector.OnTurnStart(turnCtx, v2Meta)
	}
	return c
}

// V2ProjectMetaFromV1 converts a v1 ProjectMeta to a v2 ProjectMeta.
// The v2 ProjectMeta is a subset of v1's fields (the v2 model has fewer
// session-tree fields; the rest are derived at the team/graph layer).
// Exported so chat_orchestrator and team runner can construct v2 meta
// without duplicating the field mapping.
func V2ProjectMetaFromV1(m ProjectMeta) v2.ProjectMeta {
	return v2.ProjectMeta{
		SessionID:       m.SessionID,
		SpiritSessionID: m.SpiritSessionID,
		TaskID:          m.RequestID,
		TurnID:          m.InvocationID,
		ParentTurnID:    m.ParentInvocationID,
		// 2026-07-05 P1 #7 修复：使用 m.TeamStageID（派生自 NewTeamStageActivityID(teamID)），
		// 而非 m.TeamID。Turn.TeamStageID 应指向 TeamStage.ID，与 TeamStage.TeamID 不同。
		// 旧代码 TeamStageID: m.TeamID 导致 Turn.TeamStageID == Turn.TeamID，
		// 前端无法通过 TeamStageID 精确匹配 member steps。
		TeamStageID:      m.TeamStageID,
		TeamRunID:        "",
		TeamID:           m.TeamID,
		MemberSessionID:  m.ParentSessionID,
		AgentKey:         m.AgentID,
		AgentName:        m.AgentDisplayName,
		MemberAgentKeys:  m.MemberAgentKeys,
		TaskContent:      m.TaskContent,
		ParentTaskID:     m.ParentTaskID,
		Synthesis:        m.Synthesis,
		NodeIDToAgentKey: m.NodeIDToAgentKey,
	}
}

func (c *turnStreamConsumer) consume(events <-chan *trpcevent.Event) (result EventStreamResult) {
	c.consumeStart = time.Now()
	// Y2: panic 兜底。consume 在投影/处理链路上经过 projector、metrics、
	// provider 等大量代码，任何一处 panic 若向上穿透，finalize 不会执行——
	// turn/task 永远停在 running，前端卡死。recover 后按 Cancelled 收尾并
	// 照常发布终态事件。
	defer func() {
		if r := recover(); r != nil {
			c.lg.Error("stream consume panic recovered",
				loggateway.StepID("stream.consume_panic"),
				loggateway.Any("panic", r),
				loggateway.Str("stack", string(debug.Stack())))
			c.result.HasError = true
			c.result.LastError = fmt.Sprintf("stream consumer panic: %v", r)
			c.canceled = true
			c.drainEventsAsync(events)
			c.finalize()
			result = c.result
		}
	}()
	evIdx := 0
	for {
		ev, ok := c.nextEvent(events)
		if c.result.FirstByteTimedOut {
			return c.result
		}
		if !ok {
			if !c.canceled && c.turnCtx.Err() != nil {
				c.canceled = true
			}
			c.lg.With(loggateway.StepID("stream.consume_done")).Info("stream consume: channel closed",
				loggateway.Any("ev_count", evIdx))
			c.finalize()
			return c.result
		}
		evIdx++
		if !c.canceled && c.turnCtx.Err() != nil {
			c.canceled = true
			c.lg.With(loggateway.StepID("stream.consume_exit")).Info("stream consume: turnCtx canceled, draining important events",
				loggateway.Any("ev_count", evIdx))
			// Do NOT return immediately — continue draining to ensure
			// Important events (ToolResult, Error, RunnerCompletion)
			// are projected and published before exiting.
		}
		if ev == nil {
			continue
		}
		// Log each event for debugging
		evType := "unknown"
		if ev.IsRunnerCompletion() {
			evType = "runner_completion"
		} else if ev.Response != nil && ev.Response.Error != nil {
			evType = "response_error"
		} else if ev.Response != nil {
			evType = "response"
			if len(ev.Response.Choices) > 0 {
				ch := ev.Response.Choices[0]
				if len(ch.Message.ToolCalls) > 0 {
					evType = "tool_call"
				} else if ch.Message.Content != "" {
					evType = "text_delta"
				}
			}
		}
		// 高频 chunk 类事件采样节流：首条 + 每 streamEventSampleInterval 条
		// 记录一次并附累计计数；重要事件（tool_call/runner_completion/
		// response_error）逐条保留。
		if evType == "text_delta" || evType == "response" {
			c.chunkEvents++
		}
		if shouldLogStreamEvent(evType, c.chunkEvents) {
			c.lg.With(loggateway.StepID("stream.event")).Info("stream event",
				loggateway.Any("idx", evIdx),
				loggateway.Any("type", evType),
				loggateway.Any("author", ev.Author),
				loggateway.Any("chunk_count", c.chunkEvents))
		}
		c.markFirstByte(ev)
		c.countCalls(ev)
		if c.opts != nil && c.opts.OnStreamActivity != nil {
			// P2-1 团队心跳：任何流式事件都是活性证据（LangGraph progress
			// signal 语义）。钩子内需自行节流——本调用逐事件触发。
			c.opts.OnStreamActivity()
		}
		if !c.handleEvent(ev) {
			// Y1: 早退（doom-loop）必须后台排干 events channel——trpc runner
			// 生产者 goroutine 仍在写入，不排干会在 buffer 满后永久阻塞泄漏
			// （LLM 流也持续烧 token）。canceled 已在检测点置位（终态 Cancelled）。
			c.drainEventsAsync(events)
			c.finalize()
			return c.result
		}
		// After first-byte timeout or context cancellation, stop once we see
		// RunnerCompletion (the terminal event) to avoid draining indefinitely.
		if c.canceled && ev.IsRunnerCompletion() {
			c.lg.With(loggateway.StepID("stream.consume_exit")).Info("stream consume: drained to RunnerCompletion",
				loggateway.Any("ev_count", evIdx),
				loggateway.Any("reason", func() string {
					if c.turnCtx.Err() != nil {
						return "turnCtx_canceled"
					}
					return "firstByte_timeout"
				}()))
			c.finalize()
			return c.result
		}
	}
}

// nextEvent waits for the next stream event. Before the first meaningful
// model byte it also selects on firstByteCtx so a silent provider can be
// aborted instead of blocking on a muted channel until the HTTP timeout.
func (c *turnStreamConsumer) nextEvent(events <-chan *trpcevent.Event) (*trpcevent.Event, bool) {
	if c.received || c.firstByteCtx == nil {
		ev, ok := <-events
		return ev, ok
	}
	select {
	case ev, ok := <-events:
		return ev, ok
	case <-c.firstByteCtx.Done():
		if c.shouldAbortForStall() {
			c.abortForStall(events)
			return nil, false
		}
		ev, ok := <-events
		return ev, ok
	}
}

func (c *turnStreamConsumer) shouldAbortForStall() bool {
	if c.received || c.firstByteCtx == nil {
		return false
	}
	if !errors.Is(c.firstByteCtx.Err(), context.DeadlineExceeded) {
		return false
	}
	// Parent deadline (turnCtx) firing makes the child timer DeadlineExceeded
	// as well; that is a caller timeout, not the first-byte stall guard.
	if errors.Is(c.turnCtx.Err(), context.DeadlineExceeded) {
		return false
	}
	return true
}

func (c *turnStreamConsumer) abortForStall(events <-chan *trpcevent.Event) {
	c.result.FirstByteTimedOut = true
	c.result.HasError = true
	c.result.LastError = ErrFirstByteTimeout.Error()
	c.canceled = true
	c.lg.With(loggateway.StepID("stream.first_byte_timeout")).Info("stream consume: first-byte stall, aborting LLM request",
		loggateway.Any("elapsed_ms", time.Since(c.consumeStart).Milliseconds()))
	if c.opts != nil && c.opts.AbortOnStall != nil {
		c.opts.AbortOnStall()
	}
	c.drainEventsAsync(events)
	c.finalize()
}

func (c *turnStreamConsumer) markFirstByte(ev *trpcevent.Event) {
	if c.received || ev == nil {
		return
	}
	if !countsAsFirstByte(ev) {
		return
	}
	c.received = true
	// P0-4（A10）：首字节事实——区分「零产出」与「半截产出」的重试语义。
	c.result.PartialContentHadFirstByte = true
	ttft := time.Since(c.consumeStart)
	c.result.FirstTokenMs = int(ttft.Milliseconds())
	evType := "unknown"
	if ev.IsRunnerCompletion() {
		evType = "runner_completion"
	} else if ev.Response != nil && ev.Response.Error != nil {
		evType = "response_error"
	} else if ev.Response != nil {
		evType = "response"
		if len(ev.Response.Choices) > 0 {
			ch := ev.Response.Choices[0]
			if len(ch.Message.ToolCalls) > 0 || len(ch.Delta.ToolCalls) > 0 {
				evType = "tool_call"
			} else if ch.Message.Content != "" {
				evType = "text_delta"
			}
		}
	}
	c.lg.With(loggateway.StepID("stream.first_byte")).Info("stream first byte received (TTFT)",
		loggateway.Duration(ttft.Milliseconds()),
		loggateway.Any("ttft_ms", ttft.Milliseconds()),
		loggateway.Any("first_byte_type", evType),
		loggateway.Any("author", ev.Author))
	metrics.ChatTTFT.WithLabelValues(c.projectMeta.AgentID, evType).Observe(ttft.Seconds())
	if c.firstByteReceived != nil {
		*c.firstByteReceived = true
	}
}

func countsAsFirstByte(ev *trpcevent.Event) bool {
	if ev.Response != nil && ev.Response.Error != nil {
		return true
	}
	// RunnerCompletion after a silent hang is a cancellation artifact, not a
	// model first byte. Treating it as TTFT hid ErrFirstByteTimeout and made
	// the turn look like an empty_reply.
	if ev.IsRunnerCompletion() {
		return false
	}
	if ev.Response == nil {
		return false
	}
	if !isChatCompletionStreamObject(ev.Response.Object) {
		return false
	}
	for _, choice := range ev.Response.Choices {
		if ChoiceHasStreamContent(choice, ev.Response.IsPartial) {
			return true
		}
		if len(choice.Message.ToolCalls) > 0 || len(choice.Delta.ToolCalls) > 0 {
			return true
		}
	}
	return false
}

// countCalls 统计 LLM 轮次与工具调用次数，写入 result.ModelCallCount /
// ToolCallCount 供 session_turns 落库。判定规则：
//   - LLM 轮次：chat.completion 事件按 Response.ID 去重（每次 API 调用一个
//     ID）；无 ID 时退化为按非 partial（最终）响应计数。
//   - 工具调用：Message.ToolCalls + Delta.ToolCalls 按 tool-call ID 去重
//     （流式 delta 会跨 chunk 重复同一 ID）。无 ID 的调用无法可靠去重，不计。
func (c *turnStreamConsumer) countCalls(ev *trpcevent.Event) {
	if ev.Response == nil || !isChatCompletionStreamObject(ev.Response.Object) {
		return
	}
	if id := ev.Response.ID; id != "" {
		if c.seenResponseIDs == nil {
			c.seenResponseIDs = make(map[string]struct{})
		}
		if _, ok := c.seenResponseIDs[id]; !ok {
			c.seenResponseIDs[id] = struct{}{}
			c.result.ModelCallCount++
		}
	} else if !ev.Response.IsPartial {
		c.result.ModelCallCount++
	}
	for _, choice := range ev.Response.Choices {
		for _, tc := range choice.Message.ToolCalls {
			c.countToolCall(tc.ID)
		}
		for _, tc := range choice.Delta.ToolCalls {
			c.countToolCall(tc.ID)
		}
	}
}

func (c *turnStreamConsumer) countToolCall(id string) {
	if id == "" {
		return
	}
	if c.seenToolCallIDs == nil {
		c.seenToolCallIDs = make(map[string]struct{})
	}
	if _, ok := c.seenToolCallIDs[id]; ok {
		return
	}
	c.seenToolCallIDs[id] = struct{}{}
	c.result.ToolCallCount++
	// P0-4（A10）：本轮流内已观察到带 ID 的 tool_call 信封——
	// invalid-retry 的重复副作用闸门（重发整轮会重复执行工具）。
	c.result.ToolCallDispatched = true
}

func (c *turnStreamConsumer) handleEvent(ev *trpcevent.Event) bool {
	// trpc 出库（2026-11-03）：steer 未消费消息的应用层对账——嗅探框架
	// llmflow 的 steer 消费事件（上游 internal/state/steer 包的
	// ExtensionKeyQueuedUserMessage，应用不可 import internal 包，key 以
	// 字面量对齐），上报 RunRegistry 核销 steer 记账。必须在
	// Response/Object 早退分支之前：该事件 Object 为空、会被跳过。
	if c.opts != nil && c.opts.OnSteerConsumed != nil && ev.Author == "user" && ev.Response != nil && len(ev.Response.Choices) > 0 {
		if raw, ok := ev.Extensions[steerConsumedExtKey]; ok {
			var sm struct {
				Status string `json:"status"`
			}
			if json.Unmarshal(raw, &sm) == nil && sm.Status == "consumed" {
				c.opts.OnSteerConsumed(ev.Response.Choices[0].Message.Content)
			}
		}
	}
	if ev.Response != nil && ev.Response.Error != nil {
		c.result.HasError = true
		c.result.LastError = ev.Response.Error.Message
		// P0-4（A9）：记录错误 Type 供 invalid 分类（EOF / stream_error /
		// content_filter 等由 ClassifyInvalidStream 统一判定）。
		c.lastErrorType = ev.Response.Error.Type
	}

	c.projectAndTrackTools(ev)

	if ev.IsRunnerCompletion() {
		if ev.Response != nil && ev.Response.Usage != nil {
			// 2026-10-20（报告 F4/F7）：统一归一化为账单输入口径——Anthropic
			// input_tokens 不含 cache_read/cache_write，需补回；OpenAI/DeepSeek
			// 语义下为 no-op。Cached 保持取其两语义下的公共子集定义
			// （provider.NormalizeUsageTokens）。
			in, out, cached, write, reasoning := provider.NormalizeUsageTokens(ev.Response.Usage)
			// Do not clobber larger accumulated multi-round totals with single-round
			// RunnerCompletion usage; only populate when zero or take max.
			if in > c.result.PromptTok {
				c.result.PromptTok = in
			}
			if out > c.result.CompletionTok {
				c.result.CompletionTok = out
			}
			if cached > c.result.CachedTok {
				c.result.CachedTok = cached
			}
			if write > c.result.CacheWriteTok {
				c.result.CacheWriteTok = write
			}
			if reasoning > c.result.ReasoningTok {
				c.result.ReasoningTok = reasoning
			}
			// Context occupancy = normalized final-round input tokens (includes
			// Anthropic cache_read + cache_write, consistent with accumulateStreamUsage).
			if in > 0 {
				c.result.LastRoundPromptTok = in
			}
			if out > 0 {
				c.result.LastRoundCompletionTok = out
			}
			c.result.UsageSource = UsageSourceRunnerCompletion
		}
		return true
	}

	if ev.Response != nil && ev.Response.Error != nil {
		// TECH-DEBT(usage-source): when the stream errors mid-flight, the framework
		// (pkg/trpc-agent-go/model/openai/openai.go:emitStreamingFinalResponse) suppresses
		// the final chat.completion event that carries the usage payload. This causes
		// PromptTok/CompletionTok to remain at 0 even though tokens were consumed.
		// Cannot fix here (red line #27 — framework source is read-only). The
		// downstream EstimateTokensIfMissing fallback estimates from text; UsageSource
		// remains "" to signal the missing usage for observability/diagnostics.
		return true
	}
	if ev.Response == nil {
		return true
	}
	if !isChatCompletionStreamObject(ev.Response.Object) {
		return true
	}
	if usage := ev.Response.Usage; usage != nil {
		prevPrompt := c.result.PromptTok
		in, out, cached, write, reasoning := provider.NormalizeUsageTokens(usage)
		accumulateStreamUsage(&c.result, ev, c.projectMeta, in, out, cached, write, reasoning)
		if delta := c.result.PromptTok - prevPrompt; delta > 0 {
			c.publishContextUsageStep()
			if c.opts != nil && c.opts.OnPromptTokensAccumulated != nil {
				c.opts.OnPromptTokensAccumulated(delta)
			}
		}
		// Streaming usage is interim; only mark as streaming if RunnerCompletion
		// hasn't already set the authoritative source.
		if c.result.UsageSource == "" {
			c.result.UsageSource = UsageSourceStreaming
		}
	}

	partial := ev.Response.IsPartial
	for _, choice := range ev.Response.Choices {
		// P0-4（A9）：跟踪 finish_reason——无效分类的权威终态信号
		// （stop/length/content_filter…），由 finalize 打标 InvalidKind。
		if choice.FinishReason != nil {
			c.sawFinishReason = true
			c.lastFinishReason = *choice.FinishReason
		}
		if c.doomDetector != nil {
			text, _ := ChoiceStreamContent(choice, partial)
			// Filter short structural deltas: they repeat legitimately and
			// would false-positive the similarity check.
			if len(text) >= 20 && c.doomDetector.Observe(text) {
				c.result.HasError = true
				c.result.DoomLoopDetected = true
				c.result.LastError = "doom loop detected: repetitive LLM output, turn aborted"
				// Y1: turn 被中止，终态必须是 Cancelled 而非 Completed——
				// finalize 以 c.canceled 决定 OnTurnEndEnhanced 的终态。
				c.canceled = true
				c.lg.Warn("doom loop detected, aborting turn stream",
					loggateway.StepID("stream.doom_loop"),
					loggateway.Str("invocation_id", c.projectMeta.InvocationID))
				return false
			}
		}
		accumulateChoiceStream(&c.result, choice, partial)
	}
	// 输出预算护栏（2026-10-29）：reasoning/reply 累计字符超限 → 自中止。
	// 与 doom loop 相同的 drain-only 语义（返回 false，调用方后台 drain）：
	// 不主动打断 HTTP——本护栏的诉求是「turn/team 立即失败收敛」，打断流
	// 不是必要条件且会打断 v2 projector 的正常收官。
	if c.exceedsOutputBudget() {
		return false
	}
	return true
}

// exceedsOutputBudget 检查输出预算并在首次超限时置终态信号。
// 返回 true 表示本轮应中止消费。
func (c *turnStreamConsumer) exceedsOutputBudget() bool {
	if c.opts == nil || c.result.OutputBudgetExceeded {
		return false
	}
	var side string
	var got, limit int
	switch {
	case c.opts.MaxReasoningChars > 0 && c.result.Reasoning.Len() > c.opts.MaxReasoningChars:
		side, got, limit = "reasoning", c.result.Reasoning.Len(), c.opts.MaxReasoningChars
	case c.opts.MaxOutputChars > 0 && c.result.Reply.Len() > c.opts.MaxOutputChars:
		side, got, limit = "reply", c.result.Reply.Len(), c.opts.MaxOutputChars
	default:
		return false
	}
	c.result.HasError = true
	c.result.OutputBudgetExceeded = true
	c.result.LastError = fmt.Sprintf("output budget exceeded: %s length %d chars > limit %d chars", side, got, limit)
	// OutputBudgetExceeded is a terminal failure (not user cancellation): leave
	// c.canceled=false so finalize emits a single clean failed terminal state
	// via OnError + OnTurnEndEnhanced without conflicting task.cancelled.
	c.lg.Warn("output budget exceeded, aborting turn stream",
		loggateway.StepID("stream.output_budget"),
		loggateway.Str("invocation_id", c.projectMeta.InvocationID),
		loggateway.Str("side", side),
		loggateway.Int("chars", got),
		loggateway.Int("limit", limit))
	return true
}

func (c *turnStreamConsumer) projectAndTrackTools(ev *trpcevent.Event) {
	// v2 path: the v2 projector directly consumes trpc events and projects
	// them into v2 events (Step/Task/Turn). When nil (test scenarios without
	// a v2 projector), events are simply not projected.
	if c.v2Projector != nil {
		c.v2Projector.ProcessEvent(c.turnCtx, ev)
	}
}

func (c *turnStreamConsumer) publishContextUsageStep() {
	// Context occupancy uses the LAST round's prompt (the current window
	// fill), not the billing total summed across rounds.
	occupancy := c.result.LastRoundPromptTok
	if c.projectMeta.ContextWindow <= 0 || occupancy <= 0 {
		return
	}
	if c.v2Projector == nil {
		return
	}
	turnTotal := c.result.PromptTok + c.result.CompletionTok
	author := strings.TrimSpace(c.projectMeta.AgentDisplayName)
	if author == "" {
		author = "agent"
	}
	meta := map[string]any{
		"context_prompt_tokens": occupancy,
		"prompt_tokens":         occupancy,
		"completion_tokens":     c.result.LastRoundCompletionTok,
		"total_tokens":          occupancy + c.result.LastRoundCompletionTok,
		"turn_total_tokens":     turnTotal,
		"max_tokens":            c.projectMeta.ContextWindow,
		"request_id":            c.projectMeta.RequestID,
		"invocation_id":         c.projectMeta.InvocationID,
		"team_id":               c.projectMeta.TeamID,
		"author":                author,
	}
	// Per-part prompt-assembly breakdown (29-token §9.6): the BeforeModel
	// budget hooks have fired by the time streaming usage arrives, so the
	// snapshot is stable. Lets the chat UI render the Cursor-style
	// "Context Usage" composition without an extra fetch.
	if cb := ContextBudgetPayload(c.turnCtx); cb != nil {
		meta["context_budget"] = cb
	}
	c.v2Projector.EmitSystemEvent(c.turnCtx, biz.ActivityKindNotice, "context_usage", meta)
}

// drainEventsAsync 在后台排干剩余 trpc 事件。consume 早退（doom-loop /
// panic recover）后，runner 生产者 goroutine 仍在向 channel 写入；不排干
// 会在 buffer 满后永久阻塞（goroutine 泄漏 + LLM 流持续消耗）。生产者
// 完成 run 后关闭 channel，drainer 随之退出。红线 #13：走 safego。
func (c *turnStreamConsumer) drainEventsAsync(events <-chan *trpcevent.Event) {
	safego.GoBackground("stream-consumer-drain", func() {
		for range events {
		}
	})
}

func (c *turnStreamConsumer) finalize() {
	// P0-4（A9）：单一打标点——所有终止路径（正常收官/doom 早退/首字节
	// 守卫判死/panic 兜底）都汇入 finalize，此处把 consume 期间收集的事实
	// 交给纯分类器，结果写入 result.InvalidKind。消费端本身不做任何处置
	// 决策（处置在 turn_invalid_retry.go 的表驱动判定）。
	c.result.InvalidKind = ClassifyInvalidStream(StreamInvalidObs{
		SawFinishReason:    c.sawFinishReason,
		FinishReason:       c.lastFinishReason,
		HasContent:         c.result.HasContent,
		ToolCallDispatched: c.result.ToolCallDispatched,
		DoomLoopDetected:   c.result.DoomLoopDetected,
		FirstByteTimedOut:  c.result.FirstByteTimedOut,
		Canceled:           c.canceled,
		HasError:           c.result.HasError,
		LastError:          c.result.LastError,
		LastErrorType:      c.lastErrorType,
	})
	// v2 path: finalize the v2 turn. OnTurnEndEnhanced handles stuck-tool
	// detection, remaining-step finalization, and emits turn.completed +
	// task.completed. Close is a no-op for the per-turn v2 projector.
	if c.v2Projector != nil {
		v2Meta := V2ProjectMetaFromV1(c.projectMeta)
		usage := &v2.ActivityUsage{
			PromptTokens:     c.result.PromptTok,
			CompletionTokens: c.result.CompletionTok,
			TotalTokens:      c.result.PromptTok + c.result.CompletionTok,
		}
		if c.result.OutputBudgetExceeded && !c.canceled {
			c.v2Projector.OnError(c.turnCtx, c.result.LastError, "output_budget_exceeded", "")
		}
		c.v2Projector.OnTurnEndEnhanced(c.turnCtx, v2Meta, usage, c.canceled)
		c.v2Projector.Close()
		if mtc := c.v2Projector.MemberToolCalls(); len(mtc) > 0 {
			c.result.MemberToolCalls = mtc
		}
	}
}

// Non-partial (final aggregated) events carry the full message, not a
// delta. Appending it to the already-accumulated deltas would
// duplicate the text — reset and replace instead (aligned with
// llmcompat.go final-response semantics).
