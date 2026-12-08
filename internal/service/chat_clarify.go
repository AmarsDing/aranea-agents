package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	chatv1 "aranea-agents/api/kratos/chat/v1"
	"aranea-agents/internal/agent/intent"
	"aranea-agents/internal/biz"
	sessstatus "aranea-agents/internal/biz/session"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/ctxuser"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"
)

// errClarifyOriginalInputMissing 信封缺少 original_input，无法在 cache 缺失
// （重启 / 其他副本）时重建续跑输入。
var errClarifyOriginalInputMissing = errors.New("clarification envelope missing original_input")

// pendingClarification holds the state needed to resume a turn after the user
// submits clarification answers. Process-local cache only; persist via Step envelope.
type pendingClarification struct {
	Input     biz.TurnInput
	StepID    string
	TaskID    string
	CreatedAt time.Time
	// Artifact 是触发澄清门前的 Intent Pass 产物。续跑（卡片提交/自由回复）
	// 时经 ctx 复用，避免为重写后的输入重跑 Intent Pass LLM。
	Artifact *intent.Artifact
}

// clarificationPendingMaxIdle bounds how long a pending clarification entry
// may sit in the hot cache before the periodic sweep drops it (review #8).
// Dropping is safe: a cache miss falls back to rebuilding the resume input
// from the persisted clarify-Step envelope (errClarifyOriginalInputMissing
// path), at the cost of re-running the Intent Pass. 24h keeps overnight
// clarify cards hot while still bounding memory for cards never answered.
const clarificationPendingMaxIdle = 24 * time.Hour

// clarificationPendingCache is a process-local hot cache of in-flight
// clarification resume state. The persisted clarify Step envelope is the
// source of truth; this cache must not be required after restart or across
// replicas (P0-3 admin multi-instance).
type clarificationPendingCache struct {
	m sync.Map // sessionID → pendingClarification
}

func (c *clarificationPendingCache) Load(sessionID string) (pendingClarification, bool) {
	if c == nil {
		return pendingClarification{}, false
	}
	v, ok := c.m.Load(sessionID)
	if !ok {
		return pendingClarification{}, false
	}
	pc, ok := v.(pendingClarification)
	return pc, ok
}

func (c *clarificationPendingCache) Store(sessionID string, pc pendingClarification) {
	if c == nil {
		return
	}
	c.m.Store(sessionID, pc)
}

func (c *clarificationPendingCache) Delete(sessionID string) {
	if c == nil {
		return
	}
	c.m.Delete(sessionID)
}

// Sweep drops entries idle longer than clarificationPendingMaxIdle. Called
// from the orchestrator sweep loop so never-answered clarify cards cannot
// leak cache entries forever (review #8).
func (c *clarificationPendingCache) Sweep() {
	if c == nil {
		return
	}
	c.m.Range(func(key, value any) bool {
		pc, ok := value.(pendingClarification)
		if !ok || time.Since(pc.CreatedAt) > clarificationPendingMaxIdle {
			c.m.Delete(key)
		}
		return true
	})
}

// SubmitClarification handles user submission of clarification answers.
// It loads the clarify step, validates kind=clarify + status=awaiting_input,
// updates the step with answers, publishes system.notice, and resumes the turn.
func (s *ChatService) SubmitClarification(ctx context.Context, req *chatv1.SubmitClarificationRequest) (*chatv1.SubmitClarificationResponse, error) {
	if s == nil || s.orch == nil {
		return nil, apierror.Internal(apierror.DomainChat, "service unavailable")
	}

	sessionID := strings.TrimSpace(req.GetSessionId())
	stepID := strings.TrimSpace(req.GetStepId())
	if sessionID == "" || stepID == "" {
		return nil, apierror.BadRequest(apierror.DomainChat, "session_id and step_id are required")
	}

	// Authenticate and verify session workspace + ownership BEFORE reading the
	// clarify step so unauthorized callers cannot probe step existence or state.
	userID := ctxuser.FromContext(ctx)
	if userID == ctxuser.DefaultUserID {
		return nil, apierror.Unauthorized(apierror.DomainChat, "user authentication required for clarification")
	}
	sessions := s.orch.td().Sessions
	if sessions == nil {
		return nil, apierror.Internal(apierror.DomainChat, "session store unavailable, cannot verify ownership")
	}
	session, err := sessions.Get(ctx, sessionID)
	if err != nil {
		return nil, apierror.NotFound(apierror.DomainChat, "session not found")
	}
	if !workspace.IsSystem(ctx) {
		if err := workspace.AssertWorkspace(workspace.IDFromContext(ctx), session.WorkspaceID); err != nil {
			return nil, apierror.Forbidden(apierror.DomainChat, "session does not belong to the active workspace")
		}
	}
	if session.UserID != "" && session.UserID != userID {
		s.lg.Warn("submit clarification ownership denied",
			loggateway.Str("session_id", sessionID),
			loggateway.Str("step_id", stepID),
			loggateway.Str("user_id", userID),
			loggateway.Str("owner_id", session.UserID),
		)
		return nil, apierror.Forbidden(apierror.DomainChat, "only the session owner can submit clarification")
	}

	stepReader := s.orch.stepReader()
	stepWriter := s.orch.stepWriter()
	if stepReader == nil || stepWriter == nil {
		return nil, apierror.Internal(apierror.DomainChat, "step store unavailable")
	}

	step, err := stepReader.GetStep(ctx, stepID)
	if err != nil {
		return nil, err
	}
	if step.SessionID != sessionID {
		return nil, apierror.NotFound(apierror.DomainChat, "step not found")
	}

	if step.Kind != biz.StepKindClarify {
		return nil, apierror.BadRequest(apierror.DomainChat, "expected clarify kind, got %s", step.Kind)
	}
	if step.Status != biz.StepStatusAwaitingInput {
		return nil, apierror.Conflict(apierror.DomainChat, "clarification already submitted (current status: %s)", step.Status)
	}

	// Convert proto answers to biz answers.
	answers := make([]biz.ClarificationAnswer, len(req.GetAnswers()))
	for i, a := range req.GetAnswers() {
		answers[i] = biz.ClarificationAnswer{
			Selected: a.GetSelected(),
			Other:    strings.TrimSpace(a.GetOther()),
		}
	}

	clarifiedContext, err := s.submitClarification(ctx, step, answers)
	if err != nil {
		return nil, err
	}

	return &chatv1.SubmitClarificationResponse{
		Accepted:         true,
		Status:           string(biz.StepStatusCompleted),
		ClarifiedContext: clarifiedContext,
	}, nil
}

// SubmitClarificationForCard 实现 biz.TurnControlGateway：渠道卡片回调的澄清提交入口。
// 归属校验已由渠道 peer 绑定（resolveCardActionSessionID）完成，此处不复查 ctxuser。
func (s *ChatService) SubmitClarificationForCard(ctx context.Context, sessionID, stepID string, answers []biz.ClarificationAnswer) (string, error) {
	if s == nil || s.orch == nil {
		return "", apierror.Internal(apierror.DomainChat, "service unavailable")
	}
	stepReader := s.orch.stepReader()
	if stepReader == nil {
		return "", apierror.Internal(apierror.DomainChat, "step store unavailable")
	}
	step, err := stepReader.GetStep(ctx, strings.TrimSpace(stepID))
	if err != nil {
		return "", err
	}
	if step.SessionID != strings.TrimSpace(sessionID) {
		return "", apierror.BadRequest(apierror.DomainChat, "step does not belong to session %s", sessionID)
	}
	if step.Kind != biz.StepKindClarify || step.Status != biz.StepStatusAwaitingInput {
		return "", apierror.Conflict(apierror.DomainChat, "clarification already submitted or expired (current status: %s)", step.Status)
	}
	if _, err := s.submitClarification(ctx, step, answers); err != nil {
		return "", err
	}
	return "已提交澄清回答", nil
}

// submitClarification 是澄清提交的状态机核心：信封作答、落库、事件发布、续跑。
// 调用方负责鉴权（RPC 路径：ctxuser + 归属；卡片路径：peer 绑定）。
// 返回注入 LLM 的澄清上下文。
func (s *ChatService) submitClarification(ctx context.Context, step biz.Step, answers []biz.ClarificationAnswer) (string, error) {
	stepWriter := s.orch.stepWriter()
	if stepWriter == nil {
		return "", apierror.Internal(apierror.DomainChat, "step store unavailable")
	}
	sessionID := step.SessionID

	// 上下文有效性守卫：若该提问所属任务之后已有更新的对话任务，说明用户已跳过
	// 此提问进入新对话，自动将旧提问标记为 cancelled 而不触发旧上下文续跑。
	if s.orch.isClarificationSuperseded(ctx, sessionID, step) {
		now := time.Now().UTC()
		step.Status = biz.StepStatusCancelled
		step.CompletedAt = &now
		if updated, updErr := stepWriter.CompleteClarificationStep(ctx, step); updErr == nil && updated {
			if s.orch.v2Seq != nil {
				s.orch.v2Seq.Publish(ctx, biz.NewStepUpdatedEvent(step))
			}
		}
		s.orch.pendingClarifications.Delete(sessionID)
		s.orch.completeHeldSessionRun(ctx, sessionID)
		s.lg.Info("clarification superseded by newer conversation task, marked skipped",
			loggateway.SessionID(sessionID),
			loggateway.Str("step_id", step.ID),
			loggateway.Str("task_id", step.TaskID),
		)
		return "", nil
	}

	// Parse the clarification envelope from step content.
	var envelope biz.ClarificationEnvelope
	if err := json.Unmarshal([]byte(step.Content), &envelope); err != nil {
		return "", apierror.Internal(apierror.DomainChat, "failed to parse clarification envelope: %v", err)
	}
	envelope.Answers = answers

	// Legacy-envelope heal (residual risk fix, 2026-10-19): envelopes written
	// before original_input existed carry an empty value; fall back to the
	// owning task's UserMessage so a restart + cache miss cannot brick the
	// submission. The healed value is persisted below with the completed
	// envelope, self-repairing the row.
	envelope.OriginalInput = s.orch.clarifyOriginalInput(ctx, step, envelope.OriginalInput)

	// Cache miss（重启 / 其他副本）时必须能从信封重建续跑输入。
	// 在 CAS 完成 step 之前失败，避免卡片已收口却无法续跑。
	if _, ok := s.orch.pendingClarifications.Load(sessionID); !ok {
		if strings.TrimSpace(envelope.OriginalInput) == "" {
			return "", apierror.FailedPrecondition(apierror.DomainChat,
				"clarification envelope missing original_input and task content fallback unavailable; cannot resume after restart")
		}
	}

	// Build clarified context for turn resumption.
	clarifiedContext := envelope.BuildClarifiedContext()

	// Update step: awaiting_input → completed, write back answers.
	now := time.Now().UTC()
	step.Status = biz.StepStatusCompleted
	step.CompletedAt = &now
	updatedContent, err := json.Marshal(envelope)
	if err != nil {
		return "", apierror.Internal(apierror.DomainChat, "failed to marshal clarification envelope: %v", err)
	}
	step.Content = string(updatedContent)

	// Guarded completion (review #4): the UPDATE carries
	// WHERE id+status=awaiting_input, so a concurrent double submit loses on
	// the row predicate instead of overwriting the winner's answers and
	// double-resuming the turn. Loser degrades to idempotent success.
	updated, err := stepWriter.CompleteClarificationStep(ctx, step)
	if err != nil {
		return "", err
	}
	if !updated {
		s.lg.Info("clarification already completed by a concurrent submit, skipping duplicate resume",
			loggateway.SessionID(sessionID),
			loggateway.Str("step_id", step.ID),
			loggateway.Str("task_id", step.TaskID),
		)
		return clarifiedContext, nil
	}

	// Publish step updated event.
	if s.orch.v2Seq != nil {
		s.orch.v2Seq.Publish(ctx, biz.NewStepUpdatedEvent(step))
	}

	// Publish system.notice for clarification submission.
	if bus := s.orch.td().Pipeline.EventBus; bus != nil {
		meta := map[string]any{
			"step_id":  step.ID,
			"task_id":  step.TaskID,
			"status":   string(step.Status),
			"kind":     string(step.Kind),
			"answered": len(answers),
			"total":    len(envelope.Questions),
		}
		bus.Publish(ctx, biz.NewSystemNoticeEvent(step.SessionID, "clarification_submitted", "", meta))
	}

	// Transition session back to running.
	s.orch.transitionSessionStatus(ctx, sessionID, sessstatus.SessionStatusRunning, "")

	// 挂起 run 让位：澄清解除后收尾挂起的 interactive session_run，续跑
	// turn 开新 run——否则 Begin 撞 StartInteractive 并发守卫被 fail-closed
	// CONFLICT，用户答复从未落库（live44 2026-10-29 十轮复测 P1）。
	s.orch.completeHeldSessionRun(ctx, sessionID)

	// Resume the turn with clarified context.
	// The clarified context is injected as a user-perspective message.
	// envelope.OriginalInput 用于 cache 缺失时从信封重建续跑输入。
	// envelope.IntentArtifactJSON 用于重启后恢复意图产物，续跑复用而不重跑 Intent Pass。
	// step.AuthorAgentKey 补齐重建 TurnInput 的 AgentKey（信封未单列该字段）。
	// 异步执行：agent turn 可能持续数分钟，HTTP 必须立即返回；续跑过程通过 WS 事件呈现。
	fallbackArt := parseIntentArtifactJSON(envelope.IntentArtifactJSON)
	resumeCtx := context.WithoutCancel(ctx)
	safego.Go(resumeCtx, "chat.clarify.resume", func() {
		if resumeErr := s.orch.resumeTurnWithClarification(resumeCtx, sessionID, step.TaskID, clarifiedContext, envelope.OriginalInput, step.AuthorAgentKey, fallbackArt); resumeErr != nil {
			s.lg.Warn("failed to resume turn with clarification",
				loggateway.Str("session_id", sessionID),
				loggateway.Str("step_id", step.ID),
				loggateway.Err(resumeErr),
			)
			// Non-fatal: the step is already marked completed, so the user can
			// continue by sending a new message.
		}
	})

	return clarifiedContext, nil
}

// resumeTurnWithClarification resumes a paused turn after the user submits
// clarification answers. It resolves the original input (in-memory pending
// state, or lazily rebuilt from envelope.OriginalInput after a restart),
// injects the clarified context, and executes the turn.
// fallbackArt 是信封中持久化的意图产物（服务重启 pending 丢失时使用）；
// 解析出的产物经 ctx 传入续跑 turn，复用而不重跑 Intent Pass。
func (o *ChatOrchestrator) resumeTurnWithClarification(ctx context.Context, sessionID, taskID, clarifiedContext, originalInput, agentKey string, fallbackArt *intent.Artifact) error {
	input, intentArt, err := o.resolveResumeInput(sessionID, taskID, originalInput, agentKey, fallbackArt)
	if err != nil {
		return err
	}

	// 续跑 turn 挂接到澄清门创建的 Task：同一任务卡片下展示澄清+执行，
	// 且 runClarificationGate 见 ParentTaskID 非空会跳过，防止澄清循环。
	input.ParentTaskID = taskID

	// Inject the clarified context into the original input.
	// The clarified context is prepended to the original content as a user-perspective message.
	input.Content = clarifiedContext + "\n\n原始需求：" + input.Content

	o.lg().Info("resuming turn with clarification",
		loggateway.SessionID(sessionID),
		loggateway.Str("task_id", taskID),
		loggateway.Int("clarified_context_len", len(clarifiedContext)),
		loggateway.Bool("intent_artifact_reused", intentArt != nil),
	)

	// Execute the turn with the clarified input.
	// Detach HTTP cancellation while preserving caller user/workspace context values.
	turnCtx := context.Background()
	if ctx != nil {
		turnCtx = context.WithoutCancel(ctx)
	}
	if intentArt != nil {
		turnCtx = intent.WithArtifact(turnCtx, intentArt)
	}
	_, err = o.Execute(turnCtx, input)
	return err
}

// resolveResumeInput 解析续跑所需的原始输入与意图产物：优先进程内 cache，
// 缺失（重启 / 其他副本）则从信封 OriginalInput 惰性重建最小 TurnInput，
// AgentKey 取 clarify Step.AuthorAgentKey，意图产物取信封 fallback。
func (o *ChatOrchestrator) resolveResumeInput(sessionID, taskID, originalInput, agentKey string, fallbackArt *intent.Artifact) (biz.TurnInput, *intent.Artifact, error) {
	if pc, ok := o.pendingClarifications.Load(sessionID); ok {
		if pc.TaskID != taskID {
			return biz.TurnInput{}, nil, apierror.BadRequest(apierror.DomainChat, "task ID mismatch: expected %s, got %s", pc.TaskID, taskID)
		}
		o.pendingClarifications.Delete(sessionID)
		return pc.Input, pc.Artifact, nil
	}
	if strings.TrimSpace(originalInput) == "" {
		return biz.TurnInput{}, nil, apierror.FailedPrecondition(apierror.DomainChat,
			"clarification envelope missing original_input; cannot resume after restart")
	}
	return biz.TurnInput{
		SessionID: sessionID,
		Content:   originalInput,
		AgentKey:  agentKey,
	}, fallbackArt, nil
}

// parseIntentArtifactJSON 反序列化信封中持久化的意图产物；空串或解析失败返回 nil
// （产物复用是性能优化，缺失时续跑退化为重跑 Intent Pass，不影响正确性）。
func parseIntentArtifactJSON(raw string) *intent.Artifact {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var art intent.Artifact
	if err := json.Unmarshal([]byte(raw), &art); err != nil {
		return nil
	}
	return &art
}

// resolveClarificationFreeText 检查会话是否处于澄清等待态；如是，将消息视为
// 自由回复。进程内 cache 优先；缺失时从持久化 clarify Step 信封重建。
// 单测与无会话快照的调用走本入口（cache miss 时直接 ListSteps）。
func (o *ChatOrchestrator) resolveClarificationFreeText(ctx context.Context, input biz.TurnInput) (biz.TurnInput, *intent.Artifact) {
	return o.resolveClarificationFreeTextHint(ctx, input, nil)
}

// resolveClarificationFreeTextHint 与 resolveClarificationFreeText 相同，但可
// 传入已加载的会话快照：非 awaiting_confirmation(reason=clarification) 时跳过
// ListSteps，供 runNativeAgentTurnBody 在 Sessions.Get 之后零额外查询重建。
func (o *ChatOrchestrator) resolveClarificationFreeTextHint(ctx context.Context, input biz.TurnInput, sess *biz.Session) (biz.TurnInput, *intent.Artifact) {
	sessionID := input.SessionID
	content := strings.TrimSpace(input.Content)
	if content == "" {
		return input, nil
	}

	pc, ok := o.loadPendingClarification(ctx, sessionID, sess)
	if !ok {
		return input, nil
	}

	reader := o.stepReader()
	writer := o.stepWriter()
	if reader == nil || writer == nil {
		return input, nil
	}

	// 加载澄清 step，必须仍处于 awaiting_input
	step, err := reader.GetStep(ctx, pc.StepID)
	if err != nil || step.Status != biz.StepStatusAwaitingInput {
		o.pendingClarifications.Delete(sessionID)
		return input, nil
	}

	var envelope biz.ClarificationEnvelope
	if err := json.Unmarshal([]byte(step.Content), &envelope); err != nil {
		o.lg().Warn("failed to unmarshal clarification envelope", loggateway.Err(err))
		return input, nil
	}
	envelope.FreeText = content
	envelope.Answers = make([]biz.ClarificationAnswer, len(envelope.Questions))
	for i, q := range envelope.Questions {
		if len(q.Recommended) > 0 {
			envelope.Answers[i].Selected = q.Recommended
		}
	}

	now := time.Now().UTC()
	step.Status = biz.StepStatusCompleted
	step.CompletedAt = &now
	updatedContent, err := json.Marshal(envelope)
	if err != nil {
		o.lg().Warn("failed to marshal clarification envelope", loggateway.Err(err))
		return input, nil
	}
	step.Content = string(updatedContent)
	// Guarded completion (review #4): loses to a concurrent submit on the row
	// predicate; the winner consumed the clarification, so this message
	// proceeds as a normal followup (input returned unchanged).
	updated, err := writer.CompleteClarificationStep(ctx, step)
	if err != nil {
		o.lg().Warn("failed to complete clarification step", loggateway.Err(err))
		return input, nil
	}
	if !updated {
		return input, nil
	}

	if o.v2Seq != nil {
		o.v2Seq.Publish(ctx, biz.NewStepUpdatedEvent(step))
	}

	// 若旧任务仅因等待该澄清卡而处于运行中，用户改用新消息作答后将其收尾为已完成，
	// 避免旧任务卡片滞留运行态，同时让用户本次自由输入独立成新任务卡片。
	if tr, tw := o.taskReader(), o.taskV2Writer(); tr != nil && tw != nil && pc.TaskID != "" {
		if oldTask, getErr := tr.GetTask(ctx, pc.TaskID); getErr == nil &&
			(oldTask.Status == biz.TaskStatusRunning || oldTask.Status == biz.TaskStatusPending) {
			oldTask.Status = biz.TaskStatusCompleted
			oldTask.CompletedAt = &now
			oldTask.UpdatedAt = now
			oldTask.Version++
			if saved, saveErr := tw.UpsertTask(ctx, oldTask); saveErr == nil && o.v2Seq != nil {
				o.v2Seq.Publish(ctx, biz.NewTaskCompletedEvent(saved))
			}
		}
	}

	o.transitionSessionStatus(ctx, sessionID, sessstatus.SessionStatusRunning, "")
	o.pendingClarifications.Delete(sessionID)

	// 挂起 run 让位（与卡片作答同口径）：收尾挂起的 interactive
	// session_run，本 turn 后续 Begin 开新 run，不再 fail-closed CONFLICT。
	o.completeHeldSessionRun(ctx, sessionID)

	o.lg().Info("clarification resolved via free text",
		loggateway.SessionID(sessionID),
		loggateway.Str("step_id", pc.StepID),
		loggateway.Str("task_id", pc.TaskID),
	)

	// 用户绕过提问卡片直接在聊天输入框发送新消息时，必须保留其作为独立用户任务
	// （ParentTaskID 为空，保留本次 RequestID / Options / DisplayContent），
	// 让 AI 回复渲染在用户最新消息下方且刷新后不丢失，同时用 SkipClarification 防止澄清循环。
	resolved := input
	if strings.TrimSpace(resolved.AgentKey) == "" {
		resolved.AgentKey = pc.Input.AgentKey
	}
	if strings.TrimSpace(resolved.TeamID) == "" {
		resolved.TeamID = pc.Input.TeamID
	}
	resolved.ParentTaskID = ""
	resolved.SkipClarification = true
	resolved.DisplayContent = content
	if strings.HasSuffix(pc.StepID, "-clarify-post") {
		resolved.Content = content
	} else {
		resolved.Content = envelope.BuildClarifiedContext() + "\n\n原始需求：" + pc.Input.Content
	}
	return resolved, pc.Artifact
}

func sessionAwaitingClarification(sess biz.Session) bool {
	return sess.Status == string(sessstatus.SessionStatusAwaitingConfirmation) &&
		sess.StatusReason == string(sessstatus.StatusReasonClarification)
}

// loadPendingClarification 优先进程内 cache；miss 时从持久化 clarify Step 重建。
// sess 非 nil 且并非澄清等待态时跳过 ListSteps（热路径零额外查询）。
func (o *ChatOrchestrator) loadPendingClarification(ctx context.Context, sessionID string, sess *biz.Session) (pendingClarification, bool) {
	if pc, ok := o.pendingClarifications.Load(sessionID); ok {
		return pc, true
	}
	if sess != nil && !sessionAwaitingClarification(*sess) {
		return pendingClarification{}, false
	}
	return o.rebuildPendingFromSteps(ctx, sessionID)
}

func (o *ChatOrchestrator) rebuildPendingFromSteps(ctx context.Context, sessionID string) (pendingClarification, bool) {
	reader := o.stepReader()
	if reader == nil {
		return pendingClarification{}, false
	}
	steps, err := reader.ListStepsBySession(ctx, sessionID)
	if err != nil {
		o.lg().Warn("list steps for clarification rebuild failed",
			loggateway.SessionID(sessionID),
			loggateway.Err(err))
		return pendingClarification{}, false
	}
	step, ok := latestAwaitingClarifyStep(steps)
	if !ok {
		return pendingClarification{}, false
	}
	pc, err := pendingFromClarifyStep(step, "")
	if errors.Is(err, errClarifyOriginalInputMissing) {
		// Legacy-envelope heal (residual risk fix, 2026-10-19): retry with
		// the owning task's UserMessage as original_input.
		pc, err = pendingFromClarifyStep(step, o.clarifyOriginalInput(ctx, step, ""))
	}
	if err != nil {
		o.lg().Warn("rebuild pending clarification from envelope failed",
			loggateway.SessionID(sessionID),
			loggateway.Str("step_id", step.ID),
			loggateway.Err(err))
		return pendingClarification{}, false
	}
	return pc, true
}

func latestAwaitingClarifyStep(steps []biz.Step) (biz.Step, bool) {
	var best biz.Step
	found := false
	for _, s := range steps {
		if s.Kind != biz.StepKindClarify || s.Status != biz.StepStatusAwaitingInput {
			continue
		}
		if !found || s.StartedAt.After(best.StartedAt) {
			best = s
			found = true
		}
	}
	return best, found
}

func pendingFromClarifyStep(step biz.Step, fallbackOriginal string) (pendingClarification, error) {
	var envelope biz.ClarificationEnvelope
	if err := json.Unmarshal([]byte(step.Content), &envelope); err != nil {
		return pendingClarification{}, err
	}
	original := strings.TrimSpace(envelope.OriginalInput)
	if original == "" {
		// Legacy-envelope heal (residual risk fix, 2026-10-19): envelopes
		// written before original_input existed fall back to the owning
		// task's UserMessage supplied by the caller.
		original = strings.TrimSpace(fallbackOriginal)
	}
	if original == "" {
		return pendingClarification{}, errClarifyOriginalInputMissing
	}
	return pendingClarification{
		Input: biz.TurnInput{
			SessionID: step.SessionID,
			Content:   original,
			AgentKey:  step.AuthorAgentKey,
		},
		StepID:    step.ID,
		TaskID:    step.TaskID,
		CreatedAt: step.StartedAt,
		Artifact:  parseIntentArtifactJSON(envelope.IntentArtifactJSON),
	}, nil
}

// clarifyOriginalInput resolves the original user input for a clarify step:
// the persisted envelope value first, then the owning task's UserMessage as
// the legacy-envelope fallback (residual risk fix, 2026-10-19 — envelopes
// written before original_input existed must not brick clarification after a
// restart). Returns "" when no usable source exists; callers keep their
// existing failure semantics in that case.
func (o *ChatOrchestrator) clarifyOriginalInput(ctx context.Context, step biz.Step, envelopeOriginal string) string {
	if v := strings.TrimSpace(envelopeOriginal); v != "" {
		return v
	}
	task, err := o.clarifyTask(ctx, step)
	if err != nil || strings.TrimSpace(task.UserMessage) == "" {
		return ""
	}
	o.lg().Info("healed legacy clarify envelope original_input from task content",
		loggateway.SessionID(step.SessionID),
		loggateway.Str("step_id", step.ID),
		loggateway.Str("task_id", step.TaskID),
	)
	return task.UserMessage
}

// completeHeldSessionRun 在澄清解除（卡片作答/自由回复）时收尾挂起的
// interactive session_run：挂起 turn 的 runner 已退场，行留在 interactive
// 只会让续跑 turn 撞 StartInteractive 并发守卫被 fail-closed（答复静默丢失）。
// 收尾后续跑 turn 开新 run；无澄清等待态的会话不经过本路径，真并发/泄漏
// 冲突仍由 Begin fail-closed 把关。lifecycle 缺失（部分测试 orch）时静默跳过。
func (o *ChatOrchestrator) completeHeldSessionRun(ctx context.Context, sessionID string) {
	if o == nil {
		return
	}
	if lc := o.sessionRunLC(); lc != nil {
		lc.CompleteHeldSessionRun(ctx, sessionID)
	}
}

// clarifyTask loads the task owning a clarify step; nil-safe on every
// dependency so legacy-heal never panics in partially wired test orchs.
func (o *ChatOrchestrator) clarifyTask(ctx context.Context, step biz.Step) (biz.Task, error) {
	if o == nil || step.TaskID == "" {
		return biz.Task{}, errClarifyOriginalInputMissing
	}
	tr := o.taskReader()
	if tr == nil {
		return biz.Task{}, errClarifyOriginalInputMissing
	}
	return tr.GetTask(ctx, step.TaskID)
}

// isClarificationSuperseded reports whether the session has already moved on to
// a newer task after the task owning this clarify step.
func (o *ChatOrchestrator) isClarificationSuperseded(ctx context.Context, sessionID string, step biz.Step) bool {
	if o == nil || strings.TrimSpace(step.TaskID) == "" || strings.TrimSpace(sessionID) == "" {
		return false
	}
	tr := o.taskReader()
	if tr == nil {
		return false
	}
	tasks, err := tr.ListTasksBySession(ctx, sessionID)
	if err != nil || len(tasks) <= 1 {
		return false
	}
	var ownerCreated time.Time
	foundOwner := false
	for _, tk := range tasks {
		if tk.ID == step.TaskID {
			ownerCreated = tk.CreatedAt
			foundOwner = true
			break
		}
	}
	if !foundOwner || ownerCreated.IsZero() {
		return false
	}
	for _, tk := range tasks {
		if tk.ID == step.TaskID {
			continue
		}
		if tk.CreatedAt.After(ownerCreated) {
			return true
		}
	}
	return false
}
