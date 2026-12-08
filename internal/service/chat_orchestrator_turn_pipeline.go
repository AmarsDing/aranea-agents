package service

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	chatagent "aranea-agents/internal/agent"
	"aranea-agents/internal/agent/v2"
	"aranea-agents/internal/biz"
	artifactbiz "aranea-agents/internal/biz/artifact"
	"aranea-agents/internal/conf"
	"aranea-agents/internal/event"
	"aranea-agents/internal/telemetry/turntrace"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	trpcrunner "trpc.group/trpc-go/trpc-agent-go/runner"

	"github.com/google/uuid"
)

// turnAdmissionResult holds the outputs of the ADMISSION phase.
// Stability:internal
type turnAdmissionResult struct {
	runID      string
	dialogMode string
	provider   string
	model      string
	durableCtx durableResumeTurnCtx
}

// turnExecuteResult holds the outputs of the EXECUTE phase.
// Stability:internal
type turnExecuteResult struct {
	userMsg             biz.ChatMessage
	userMsgPersisted    bool
	result              chatagent.EventStreamResult
	resultPromptTok     int
	resultCompletionTok int
	sessionRunID        string
	turnArtCollector    *artifactbiz.TurnCollector
	// turnProjector is the per-turn v2 projector (nil when the v2 factory is
	// not wired). Carried into PERSIST so the empty-reply failure path can
	// persist an error step via ProjectTurnFailure (2026-08-19 no-reply fix).
	turnProjector *v2.ActivityProjector
	// cancelled is true when the stream consumer detected runCtx cancellation
	// (c.canceled=true → turns_v2.status=cancelled). The outer ctx in the
	// FinishSessionRunLifecycle defer may not carry the signal (cancellation
	// propagates parent→child, not child→parent), so we propagate it
	// explicitly to keep session_runs.phase consistent with turns_v2.status.
	cancelled bool
}

// turnPersistResult holds the outputs of the PERSIST phase.
// Stability:internal
type turnPersistResult struct {
	assistantMsg  biz.ChatMessage
	promptTok     int
	completionTok int
	cachedTok     int
	// cacheWriteTok is the Anthropic cache-write portion of promptTok (0 for
	// OpenAI/DeepSeek); reasoningTok is the thinking portion of completionTok.
	cacheWriteTok int
	reasoningTok  int
	// lastRound* are the final LLM round's tokens = current context-window
	// occupancy (distinct from promptTok/completionTok which are billing
	// totals summed across rounds).
	lastRoundPromptTok     int
	lastRoundCompletionTok int
	// usageSource records how promptTok/completionTok were obtained
	// ("streaming"/"runner_completion"/"estimated"); persisted into the
	// usage event metadata so estimated rows stay identifiable.
	usageSource string
}

// turnPhases encapsulates the core ADMISSION → EXECUTE → PERSIST turn phases.
// It embeds *ChatOrchestrator so that implementation helpers (run status, event
// publishing, stream consumption, etc.) remain accessible without duplication.
//
// 命名说明（Y1 修复）：本类型原名 turnPipeline，与同包 service 级 canonical
// 管线 TurnPipeline（turn_pipeline.go，Ingress→Service→Executor→Projector）
// 同名不同义，极易混淆，故改名 turnPhases。
// Stability:internal
type turnPhases struct {
	*ChatOrchestrator
}

// phases returns the turn phase executor for this orchestrator.
func (o *ChatOrchestrator) phases() *turnPhases {
	return &turnPhases{ChatOrchestrator: o}
}

// ────────────────────────────────────────────────────────────
// ADMISSION phase
// ────────────────────────────────────────────────────────────

// admitTurn validates the turn request and generates run metadata.
// Stability:internal
func (p *turnPhases) admitTurn(
	ctx context.Context,
	sess biz.Session,
	input biz.TurnInput,
	ag biz.Agent,
	dialogMode, prov, mod string,
) (turnAdmissionResult, error) {
	sessionID := strings.TrimSpace(input.SessionID)
	if ak := strings.TrimSpace(input.AgentKey); ak != "" && !strings.EqualFold(ak, ag.AgentKey) {
		te := TurnError(TurnErrAgentForbidden, "")
		p.publishTurnFailure(sessionID, "", "chat-service", te, "")
		return turnAdmissionResult{}, te
	}

	runID := uuid.NewString()
	durableCtx := durableResumeTurnCtxFrom(ctx, runID, dialogMode, prov, mod)
	runID = durableCtx.runID
	dialogMode = durableCtx.dialogMode
	prov = durableCtx.provider
	mod = durableCtx.model
	if durableCtx.active {
		if comp, ok := p.td().Compress.(biz.DurableTurnCompressor); ok {
			if err := comp.BeforeDurableTurn(ctx, sessionID, ag); err != nil {
				p.lg().Warn("BeforeDurableTurn failed", loggateway.StepID("chat.turn.before_durable"), loggateway.Err(err))
			}
		}
	}
	// D4-b seat① durable 压缩预检（deferred 战役 2026-10-25，就绪不翻；F1
	// 登记 feature-flags-registry §1）。判读=上一轮权威读数
	// （sess.ContextUsedTokens，零查询），join 键 run_id；off 全静默，
	// observe（缺省）只落观测步骤，on 且判级越软带时按正常触发语义调
	// AfterNativeTurn（flight-guarded、非 forced、不绕 suppress）。空/坏
	// 值已由 conf 访问器回落 observe（坏值另在 wire 起机 Warn 一次）。
	if mode, _ := conf.DurablePrecheckMode(); mode != "off" {
		if pre, ok := p.td().Compress.(biz.DurableTurnPrecheck); ok {
			rep := pre.PrecheckVerdict(sess, ag)
			p.lg().Info("durable compress precheck verdict",
				loggateway.StepID("session.compress.precheck"),
				loggateway.SessionID(sessionID),
				loggateway.Str("run_id", runID),
				loggateway.Int("used_tokens", rep.UsedTokens),
				loggateway.Int("soft_tokens", rep.SoftTokens),
				loggateway.Int("hard_tokens", rep.HardTokens),
				loggateway.Int("context_window", rep.ContextWindow),
				loggateway.Str("verdict", string(rep.Verdict)),
				loggateway.Str("mode", mode),
				loggateway.Bool("durable_turn", durableCtx.active))
			if mode == "on" && rep.AtOrAboveSoft() {
				pre.AfterNativeTurn(ctx, sessionID, ag)
			}
		}
	}
	return turnAdmissionResult{
		runID:      runID,
		dialogMode: dialogMode,
		provider:   prov,
		model:      mod,
		durableCtx: durableCtx,
	}, nil
}

// ────────────────────────────────────────────────────────────
// EXECUTE phase (orchestrator + sub-methods)
// ────────────────────────────────────────────────────────────

// executeTurn orchestrates the EXECUTE phase: user options, intent pass,
// user message persistence, LLM invocation, and stream consumption.
// Stability:internal
func (p *turnPhases) executeTurn(
	ctx context.Context,
	sess biz.Session,
	input biz.TurnInput,
	ag biz.Agent,
	admit turnAdmissionResult,
	emitter *event.TraceEmitter,
	traceBridge *turntrace.Bridge,
	deps chatagent.TRPCBuilderDeps,
	runner trpcrunner.Runner,
	attachmentRefs []artifactbiz.Ref,
	intentRunOpts []trpcagent.RunOption,
	turnStart time.Time,
) (turnExecuteResult, error) {
	// Step 1: Build user options (with attachments, no intent pass — it ran in parallel with BUILD)
	userOpts, err := p.prepareTurnUserOptions(ctx, input, ag, admit, emitter, attachmentRefs, sess)
	if err != nil {
		return turnExecuteResult{}, err
	}
	attN := len(attachmentRefs)

	// Step 1.5: 巨型用户输入落地 blob（单轮超限治理）；后续持久化与 LLM 调用均使用 preview。
	gatedContent, err := p.gateTurnUserInput(ctx, strings.TrimSpace(input.SessionID), input.Content)
	if err != nil {
		return turnExecuteResult{}, err
	}
	input.Content = gatedContent

	// Step 2: Persist user message
	userMsg, userMsgPersisted, err := p.persistTurnUserMessage(ctx, input, ag, admit, emitter, userOpts, attN)
	if err != nil {
		return turnExecuteResult{}, err
	}

	// Step 3: Session run lifecycle + run options + LLM call + stream
	return p.invokeTurnLLMAndStream(ctx, sess, input, ag, admit, emitter, traceBridge, deps, runner,
		userMsg, userMsgPersisted, userOpts, intentRunOpts, turnStart)
}

// gateTurnUserInput 对超阈值的用户输入落地 blob 并返回 preview。
// 超硬上限（biz.UserInputHardLimitChars）直接拒绝——与 attachments.go 团队路径对齐，
// 避免 API/WS 绕过前端校验时静默转存（2026-07-27 review 修复）。
// 未超限 / gate 未配置 / 落地失败时返回原文（不阻断对话）。幂等键：
// messageID 取 RootTaskActivityID（与持久化的用户消息 ID 一致），重试复用 replacement。
// Stability:internal
func (p *turnPhases) gateTurnUserInput(ctx context.Context, sessionID, content string) (string, error) {
	if n := utf8.RuneCountInString(content); n > biz.UserInputHardLimitChars {
		return "", apierror.BadRequest("CHAT_INPUT",
			"user input %d chars exceeds hard limit %d", n, biz.UserInputHardLimitChars)
	}
	gate := p.rt().Extensions.ToolResultGate
	if gate == nil || utf8.RuneCountInString(content) <= biz.ToolResultSizeThreshold {
		return content, nil
	}
	msgID := string(chatagent.RootTaskActivityIDFromCtx(ctx))
	if msgID == "" {
		msgID = uuid.NewString()
	}
	res, err := gate.CheckUserInput(ctx, sessionID, msgID, biz.ToolResultSourceUserInput, content)
	if err != nil {
		p.lg().Warn("用户输入落地 blob 失败，使用原文继续",
			loggateway.StepID("chat.turn.user_input_gate"),
			loggateway.Err(err))
		return content, nil
	}
	if !res.DidPersist {
		return content, nil
	}
	return res.PreviewText, nil
}

// ────────────────────────────────────────────────────────────
// PERSIST phase
// ────────────────────────────────────────────────────────────

// persistTurn handles timeout degradation, empty reply detection, and message persistence.
// Stability:internal
func (p *turnPhases) persistTurn(
	ctx *context.Context,
	sess biz.Session,
	ag biz.Agent,
	admit turnAdmissionResult,
	execResult turnExecuteResult,
	emitter *event.TraceEmitter,
	turnStart time.Time,
	turnStatus *string,
	turnErr *error,
	turnErrMsg *string,
) (turnPersistResult, error) {
	sessionID := strings.TrimSpace(execResult.userMsg.SessionID)
	result := execResult.result
	persistCtx := *ctx

	// Timeout degradation: has content but turn deadline actually exceeded.
	// ctx.Err() != nil alone is insufficient — stream completion, HTTP request
	// end, or framework cancel all set ctx.Err without a real timeout. Only
	// DeadlineExceeded indicates the turn timeout actually fired.
	// Keep bgCtx scoped to persistTurn and derive via context.WithoutCancel(*ctx)
	// so context values (inPendingLoop, RootTaskActivityID, ctxuser, workspace,
	// etc.) are preserved and *ctx is never mutated to an already-cancelled ctx.
	if errors.Is(persistCtx.Err(), context.DeadlineExceeded) && result.HasContent {
		*turnStatus = "timeout_degraded"
		emitter.LogWarn("chat.turn.timeout_with_reply", "对话超时但模型已输出，保存回复", "", event.P("timeout", p.turnTimeout().String()), event.P("reply_len", result.Reply.Len()))
		bgCtx, bgCancel := context.WithTimeout(context.WithoutCancel(persistCtx), 30*time.Second)
		defer bgCancel()
		persistCtx = bgCtx
	}

	// Terminal stream failure guard（2026-10-29 44 实测缺口）：流中段
	// response_error（如 "Context size has been exceeded"）只置 HasError/
	// LastError 不中止消费；若 reasoning 非空，DisplayMarkdownFromStream 的
	// reasoning 回退会让 displayMarkdown 非空 → 真实失败被持久化为成功
	// （实测：343 chunks/189s、has_error=true、outcome=completed、用户看不到
	// 任何失败）。先判失败再判空回复，让 handleEmptyReply 以真实错误诚实收敛。
	if chatagent.IsTerminalStreamFailure(result) {
		return turnPersistResult{}, p.handleEmptyReply(persistCtx, ag, admit, emitter, result, turnStart, turnStatus, turnErr, turnErrMsg, sessionID, execResult.turnProjector)
	}

	// Empty reply detection
	displayMarkdown, reasoningAsDisplay := chatagent.DisplayMarkdownFromStream(result)
	if displayMarkdown == "" {
		return turnPersistResult{}, p.handleEmptyReply(persistCtx, ag, admit, emitter, result, turnStart, turnStatus, turnErr, turnErrMsg, sessionID, execResult.turnProjector)
	}

	// Immediate fact extraction: detect <fact> tags in agent response and persist to memory_fact.
	// This bridges the async gap between conversation and Sleep-time consolidation.
	// The tags are removed from the display text sent to the user.
	cleanDisplay, facts := biz.ParseFactMarks(displayMarkdown)
	if len(facts) > 0 {
		p.lg().Info("即时事实提取",
			loggateway.StepID("chat.immediate_fact"),
			loggateway.SessionID(sessionID),
			loggateway.Int("fact_count", len(facts)),
			loggateway.Str("facts_preview", func() string {
				if len(cleanDisplay) > 200 {
					return cleanDisplay[:200] + "..."
				}
				return cleanDisplay
			}()))
		// Use the cleaned display text (without fact tags) for user display
		displayMarkdown = cleanDisplay
		// Fire-and-forget: write facts asynchronously
		if fw := p.factWriter(); fw != nil {
			userID := strings.TrimSpace(sess.UserID)
			fw.WriteFacts(persistCtx, sessionID, ag.ID, userID, execResult.userMsg.ID, facts)
		}
	}

	// Pass user content as inputPreview so prompt token estimation works when the
	// model omits usage. Previously passed "" which suppressed estimation and caused
	// the buggy fallback to estimate prompt from output (prompt≈completion tokens).
	promptTok, completionTok := chatagent.EstimateTokensIfMissing(execResult.resultPromptTok, execResult.resultCompletionTok, strings.TrimSpace(execResult.userMsg.ContentMarkdown), displayMarkdown)

	// usage_source observability: log when tokens came from estimation or were missing.
	// Helps diagnose TECH-DEBT(usage-source): framework suppresses usage on stream error
	// (pkg/trpc-agent-go/model/openai/openai.go:emitStreamingFinalResponse), leaving
	// UsageSource="" and tokens=0 until EstimateTokensIfMissing fills them.
	usageSource := execResult.result.UsageSource
	if promptTok != execResult.resultPromptTok || completionTok != execResult.resultCompletionTok {
		usageSource = chatagent.UsageSourceEstimated
	}
	if usageSource == "" || usageSource == chatagent.UsageSourceEstimated {
		emitter.LogDone("chat.turn.usage_source",
			"token 使用来源追踪",
			event.P("usage_source", usageSource),
			event.P("prompt_tok", promptTok),
			event.P("completion_tok", completionTok),
			event.P("has_error", execResult.result.HasError))
	}

	// Context occupancy = final round tokens. When usage came from text
	// estimation (UsageSource "estimated"), LastRound* are 0 — fall back to
	// the estimated turn totals so occupancy stays approximately correct.
	lastRoundPrompt := execResult.result.LastRoundPromptTok
	lastRoundCompletion := execResult.result.LastRoundCompletionTok
	if lastRoundPrompt <= 0 && promptTok > 0 {
		lastRoundPrompt = promptTok
		lastRoundCompletion = completionTok
	}

	// Build and persist assistant message
	assistantMsg, err := p.buildAndPersistAssistantMessage(persistCtx, ag, admit, execResult, emitter, displayMarkdown, reasoningAsDisplay, promptTok, completionTok, turnStatus, turnErr, turnErrMsg, turnStart)
	if err != nil {
		return turnPersistResult{}, err
	}

	emitter.LogDone("chat.assistant_msg_persist", "助手消息已持久化", event.P("reply_len", len(displayMarkdown)))
	p.patchSessionContextUsage(persistCtx, sessionID, sess, ag, admit.provider, admit.model, lastRoundPrompt, lastRoundCompletion)

	return turnPersistResult{
		assistantMsg:           assistantMsg,
		promptTok:              promptTok,
		completionTok:          completionTok,
		cachedTok:              execResult.result.CachedTok,
		cacheWriteTok:          execResult.result.CacheWriteTok,
		reasoningTok:           execResult.result.ReasoningTok,
		lastRoundPromptTok:     lastRoundPrompt,
		lastRoundCompletionTok: lastRoundCompletion,
		usageSource:            usageSource,
	}, nil
}
