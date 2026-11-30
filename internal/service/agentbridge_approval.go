package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	chatagent "aranea-agents/internal/agent"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/agentbridge"
	"aranea-agents/internal/biz/decision"
	"aranea-agents/internal/event"
	"aranea-agents/internal/tools/preview"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/ctxuser"
	"aranea-agents/pkg/loggateway"

	"github.com/google/uuid"
)

const (
	noticeCodingTaskApproval = "coding_task_approval"
	defaultApprovalTimeout   = 5 * time.Minute
	approvalCleanupTimeout   = 5 * time.Second
	maxApprovalTitleRunes    = 500
)

// approvalDecision is one user (or timeout) resolution of a pending ACP permission.
type approvalDecision struct {
	optionID string
	err      error
}

type pendingApproval struct {
	approvalID  string
	taskID      string
	sessionID   string
	stepID      string
	agentKey    string
	title       string
	decisionKey string
	options     []agentbridge.PermissionOption
	done        chan approvalDecision
}

// ConfirmSink persists companion confirm steps so HoloConfirmCard can render
// source=external_coding. Durable approval requires a non-nil sink.
type ConfirmSink interface {
	CreateStep(ctx context.Context, s biz.Step) (biz.Step, error)
	UpdateStep(ctx context.Context, s biz.Step) (biz.Step, error)
}

// SetConfirmSink wires step persistence after ChatService exists
// (newApp BeforeStart). Safe to call once.
func (s *AgentBridgeService) SetConfirmSink(w ConfirmSink) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.confirmSink = w
}

func (s *AgentBridgeService) SetApprovalRepo(repo agentbridge.ApprovalRepo) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.approvals = repo
}

func (s *AgentBridgeService) approvalRepo() agentbridge.ApprovalRepo {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.approvals
}

func (s *AgentBridgeService) ListPendingApprovals(ctx context.Context, limit int) ([]agentbridge.Approval, error) {
	if err := s.waitForRecovery(ctx); err != nil {
		return nil, err
	}
	principal, ok := auth.FromContext(ctx)
	if !ok || principal == nil {
		return nil, nil
	}
	repo := s.approvalRepo()
	if repo == nil {
		return nil, nil
	}
	if limit <= 0 {
		limit = 50
	}
	now, err := repo.Now(ctx)
	if err != nil {
		return nil, err
	}
	return repo.ListPending(ctx, principal.EffectiveWorkspaceID(), now, limit)
}

func (s *AgentBridgeService) CountPendingApprovals(ctx context.Context) (int64, error) {
	if err := s.waitForRecovery(ctx); err != nil {
		return 0, err
	}
	principal, ok := auth.FromContext(ctx)
	if !ok || principal == nil {
		return 0, nil
	}
	repo := s.approvalRepo()
	if repo == nil {
		return 0, nil
	}
	now, err := repo.Now(ctx)
	if err != nil {
		return 0, err
	}
	return repo.CountPending(ctx, principal.EffectiveWorkspaceID(), now)
}

// SetDecisionCollector wires the M80 decision record collector after the
// collector exists (newApp BeforeStart, same pattern as SetConfirmSink).
// Safe to call once; nil collector disables decision dual-write.
func (s *AgentBridgeService) SetDecisionCollector(c decision.Collector) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.decisions = c
}

func (s *AgentBridgeService) decisionCollector() decision.Collector {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.decisions
}

// SetApprovalTimeout overrides the 5-minute default (tests).
func (s *AgentBridgeService) SetApprovalTimeout(d time.Duration) {
	if s == nil || d <= 0 {
		return
	}
	s.mu.Lock()
	s.approvalTimeout = d
	s.mu.Unlock()
}

func (s *AgentBridgeService) approvalWait() time.Duration {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.approvalTimeout > 0 {
		return s.approvalTimeout
	}
	return defaultApprovalTimeout
}

// OnPermission implements agentbridge.EventHandler: M2 审批中继。
// allow_always 仅缓存本任务（设计 §8），不落 tool-grants。
func (h *bridgeProgressHandler) OnPermission(ctx context.Context, title string, opts []agentbridge.PermissionOption) (string, error) {
	<-h.ready
	if h.taskID == "" {
		return "", apierror.Internal(apierror.DomainAgentBridge, "permission before task bind")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := h.svc.waitForRecovery(ctx); err != nil {
		return "", err
	}
	unlock := h.svc.permissionLocks.Lock(h.taskID)
	defer unlock()
	uc, err := h.svc.usecase()
	if err != nil {
		return "", err
	}
	task, err := uc.GetTask(ctx, h.taskID)
	if err != nil {
		return "", err
	}
	if task.Status.IsTerminal() || task.Status == agentbridge.StatusCancelling {
		return "", apierror.Unavailable(apierror.DomainAgentBridge, "task is not awaiting approval")
	}
	if id, ok := h.svc.cachedAlwaysOption(h.taskID, opts); ok {
		return id, nil
	}
	repo := h.svc.approvalRepo()
	if repo == nil {
		return "", apierror.Unavailable(apierror.DomainAgentBridge, "approval store unavailable")
	}
	title = preview.RedactAndTruncate(title, maxApprovalTitleRunes)
	optionsJSON, err := json.Marshal(approvalOptionsForStorage(opts))
	if err != nil {
		return "", err
	}
	now, err := repo.Now(ctx)
	if err != nil {
		return "", err
	}
	approval, err := repo.Create(ctx, agentbridge.Approval{
		ID:          uuid.NewString(),
		WorkspaceID: task.Workspace,
		TaskID:      h.taskID,
		SessionID:   h.sessionID,
		StepID:      "bridge-confirm-" + uuid.NewString(),
		AgentKey:    h.agentKey,
		Title:       title,
		OptionsJSON: optionsJSON,
		Status:      agentbridge.ApprovalStatusPending,
		DecisionKey: uuid.NewString(),
		RequestedBy: bridgeActorKey(ctx),
		RequestedAt: now,
		ExpiresAt:   now.Add(h.svc.approvalWait()),
	})
	if err != nil {
		return "", err
	}
	if err := uc.MarkAwaitingApproval(h.taskID); err != nil {
		return h.abortApproval(ctx, uc, approval, "task_state_transition_failed", err)
	}

	pending := &pendingApproval{
		approvalID:  approval.ID,
		taskID:      h.taskID,
		sessionID:   h.sessionID,
		stepID:      approval.StepID,
		agentKey:    h.agentKey,
		title:       approval.Title,
		decisionKey: approval.DecisionKey,
		options:     opts,
		done:        make(chan approvalDecision, 1),
	}
	h.svc.storePending(pending)
	h.persistEvent("permission", pending.title)
	if err := h.svc.emitApprovalRequest(ctx, h, pending); err != nil {
		h.svc.clearPending(pending.approvalID)
		return h.abortApproval(ctx, uc, approval, "approval_event_publish_failed", err)
	}

	if t, terr := uc.GetTask(ctx, h.taskID); terr == nil && t.Status == agentbridge.StatusCancelling {
		h.svc.clearPending(pending.approvalID)
		return h.abortApproval(ctx, uc, approval, "task_cancelled_during_approval_setup",
			apierror.Unavailable(apierror.DomainAgentBridge, "task cancelled during approval setup"))
	}

	timerNow, err := repo.Now(ctx)
	if err != nil {
		h.svc.clearPending(pending.approvalID)
		return h.abortApproval(ctx, uc, approval, "approval_clock_unavailable", err)
	}
	wait := approval.ExpiresAt.Sub(timerNow)
	if wait < 0 {
		wait = 0
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	waitStart := time.Now()
	defer func() { chatagent.AddConfirmWaitMS(ctx, int(time.Since(waitStart).Milliseconds())) }()
	select {
	case dec := <-pending.done:
		h.svc.clearPending(pending.approvalID)
		return h.finishApprovalWait(ctx, uc, pending, dec)
	case <-timer.C:
		h.svc.clearPending(pending.approvalID)
		select {
		case dec := <-pending.done:
			return h.finishApprovalWait(ctx, uc, pending, dec)
		default:
		}
		now, err := repo.Now(ctx)
		if err != nil {
			return h.abortApproval(ctx, uc, approval, "approval_clock_unavailable", err)
		}
		_, changed, err := repo.Expire(ctx, pending.approvalID, now)
		if err != nil {
			if errors.Is(err, agentbridge.ErrApprovalConflict) {
				stored, getErr := repo.Get(ctx, pending.approvalID)
				if getErr == nil && (stored.Status == agentbridge.ApprovalStatusApproved || stored.Status == agentbridge.ApprovalStatusDenied) {
					select {
					case dec := <-pending.done:
						return h.finishApprovalWait(ctx, uc, pending, dec)
					case <-ctx.Done():
						return h.abortApproval(ctx, uc, approval, "approval_context_cancelled", ctx.Err())
					}
				}
			}
			return h.abortApproval(ctx, uc, approval, "approval_expiry_failed", err)
		}
		if !changed {
			stored, getErr := repo.Get(ctx, pending.approvalID)
			if getErr == nil && (stored.Status == agentbridge.ApprovalStatusApproved || stored.Status == agentbridge.ApprovalStatusDenied) {
				select {
				case dec := <-pending.done:
					return h.finishApprovalWait(ctx, uc, pending, dec)
				case <-ctx.Done():
					return h.abortApproval(ctx, uc, approval, "approval_context_cancelled", ctx.Err())
				}
			}
			return h.abortApproval(ctx, uc, approval, "approval_not_pending", agentbridge.ErrApprovalConflict)
		}
		h.svc.emitBridgeDecisionRecord(context.Background(), pending, "timeout", "")
		if err := uc.CancelFromApprovalTimeout(h.taskID); err != nil {
			return "", errors.Join(apierror.Unavailable(apierror.DomainAgentBridge, "approval timed out"), err)
		}
		h.svc.emitApprovalTimeout(h.sessionID, h.taskID, h.agentKey)
		return "", apierror.Unavailable(apierror.DomainAgentBridge, "approval timed out")
	case <-ctx.Done():
		h.svc.clearPending(pending.approvalID)
		return h.abortApproval(ctx, uc, approval, "approval_context_cancelled", ctx.Err())
	}
}

func approvalOptionsForStorage(opts []agentbridge.PermissionOption) []agentbridge.PermissionOption {
	out := make([]agentbridge.PermissionOption, len(opts))
	for i, opt := range opts {
		out[i] = agentbridge.PermissionOption{OptionID: opt.OptionID, Kind: opt.Kind}
	}
	return out
}

func (h *bridgeProgressHandler) abortApproval(ctx context.Context, uc *agentbridge.AgentBridgeUsecase, approval agentbridge.Approval, reason string, cause error) (string, error) {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), approvalCleanupTimeout)
	defer cancel()
	errs := []error{cause}
	if err := h.svc.cancelApproval(cleanupCtx, approval, reason); err != nil {
		errs = append(errs, fmt.Errorf("cancel approval: %w", err))
	}
	if err := uc.CancelFromApprovalFailure(h.taskID, reason); err != nil {
		errs = append(errs, fmt.Errorf("cancel task: %w", err))
	}
	return "", errors.Join(errs...)
}

func (h *bridgeProgressHandler) finishApprovalWait(ctx context.Context, uc *agentbridge.AgentBridgeUsecase, p *pendingApproval, dec approvalDecision) (string, error) {
	approval := agentbridge.Approval{
		ID: p.approvalID, TaskID: p.taskID, SessionID: p.sessionID,
		StepID: p.stepID, AgentKey: p.agentKey, Title: p.title, DecisionKey: p.decisionKey,
	}
	if dec.err != nil {
		return h.abortApproval(ctx, uc, approval, "approval_decision_failed", dec.err)
	}
	if err := uc.ResumeFromApproval(p.taskID); err != nil {
		h.svc.always.Delete(p.taskID)
		return h.abortApproval(ctx, uc, approval, "approval_resume_failed", err)
	}
	return dec.optionID, nil
}

func (s *AgentBridgeService) cachedAlwaysOption(taskID string, opts []agentbridge.PermissionOption) (string, bool) {
	if _, ok := s.always.Load(taskID); !ok {
		return "", false
	}
	id, _, err := agentbridge.ResolvePermissionOption(opts, agentbridge.DecisionApprove, true)
	if err != nil {
		return "", false
	}
	return id, true
}

func (s *AgentBridgeService) storePending(p *pendingApproval) {
	s.pending.Store(p.approvalID, p)
}

func (s *AgentBridgeService) clearPending(approvalID string) {
	s.pending.Delete(approvalID)
}

func (s *AgentBridgeService) loadPending(approvalID string) *pendingApproval {
	v, ok := s.pending.Load(approvalID)
	if !ok {
		return nil
	}
	p, _ := v.(*pendingApproval)
	return p
}

func (s *AgentBridgeService) loadPendingForTask(taskID string) (*pendingApproval, error) {
	var found *pendingApproval
	ambiguous := false
	s.pending.Range(func(_, value any) bool {
		p, _ := value.(*pendingApproval)
		if p == nil || p.taskID != taskID {
			return true
		}
		if found != nil {
			ambiguous = true
			return false
		}
		found = p
		return true
	})
	if ambiguous {
		return nil, apierror.Conflict(apierror.DomainAgentBridge, "multiple pending approvals for task %s", taskID)
	}
	return found, nil
}

func bridgeActorKey(ctx context.Context) string {
	if id := cardActionActorFromContext(ctx); id != "" {
		return "feishu:" + id
	}
	if a, ok := auth.FromContext(ctx); ok && a != nil && a.UserID > 0 {
		return fmt.Sprintf("%d", a.UserID)
	}
	if id := strings.TrimSpace(ctxuser.FromContext(ctx)); id != "" {
		return id
	}
	return "unknown"
}

func (s *AgentBridgeService) cancelApproval(ctx context.Context, approval agentbridge.Approval, reason string) error {
	repo := s.approvalRepo()
	if repo == nil {
		return nil
	}
	stored, err := repo.Get(ctx, approval.ID)
	if err != nil {
		return err
	}
	if stored.Status.IsTerminal() {
		return nil
	}
	now, err := repo.Now(ctx)
	if err != nil {
		return err
	}
	decided, changed, err := repo.Decide(ctx, approval.ID, agentbridge.ApprovalDecision{
		Status:       agentbridge.ApprovalStatusCancelled,
		ActorKey:     "system",
		DecidedBy:    "system:agentbridge",
		DecidedAt:    now,
		CancelReason: reason,
	})
	if err != nil {
		return err
	}
	if changed {
		s.emitStoredApprovalDecision(ctx, decided)
	}
	return nil
}

func (s *AgentBridgeService) rejectPending(taskID string, err error) {
	s.pending.Range(func(_, value any) bool {
		p, _ := value.(*pendingApproval)
		if p == nil || p.taskID != taskID {
			return true
		}
		select {
		case p.done <- approvalDecision{err: err}:
			s.lg.Info("agentbridge pending approval rejected on task terminal path",
				loggateway.Str("task_id", taskID))
		default:
		}
		return true
	})
}

func (s *AgentBridgeService) emitApprovalRequest(ctx context.Context, h *bridgeProgressHandler, p *pendingApproval) error {
	spoken := approvalSpokenPrompt(h.agentKey, h.project, p.title)
	args, _ := json.Marshal(map[string]any{
		"source":       agentbridge.ToolExternalCoding,
		"agent_key":    h.agentKey,
		"project_name": h.project,
		"task_id":      h.taskID,
		"approval_id":  p.approvalID,
		"title":        p.title,
		"target":       p.title,
	})
	step := biz.Step{
		ID:              p.stepID,
		TurnID:          p.stepID,
		TaskID:          h.taskID,
		SessionID:       h.sessionID,
		SpiritSessionID: h.sessionID,
		Kind:            biz.StepKindConfirm,
		AuthorAgentKey:  h.agentKey,
		Seq:             1,
		Version:         1,
		Content:         spoken,
		ToolName:        agentbridge.ToolExternalCoding,
		ToolArgs:        args,
		Status:          biz.StepStatusToolBlocked,
		StartedAt:       s.clock(),
		Danger:          approvalLooksDangerous(p.title),
	}
	sink := s.confirmWriter()
	if sink == nil {
		return apierror.Unavailable(apierror.DomainAgentBridge, "confirm step store unavailable")
	}
	created, err := sink.CreateStep(ctx, step)
	if err != nil {
		return err
	}
	if created.ID != p.stepID {
		return apierror.Internal(apierror.DomainAgentBridge, "confirm step id mismatch")
	}
	step = created
	s.publish(biz.NewSystemNoticeEvent(h.sessionID, noticeCodingTaskApproval, spoken, map[string]any{
		"task_id":      h.taskID,
		"approval_id":  p.approvalID,
		"agent_key":    h.agentKey,
		"project_name": h.project,
		"session_id":   h.sessionID,
		"step_id":      step.ID,
		"title":        p.title,
		"source":       agentbridge.ToolExternalCoding,
		"speak":        true,
	}))
	s.publish(biz.NewStepCreatedEvent(step))
	s.emitter(ctx, h.sessionID).LogDone("agentbridge.approval.request", spoken,
		event.P("task_id", h.taskID),
		event.P("approval_id", p.approvalID),
		event.P("agent_key", h.agentKey),
		event.P("title", p.title))
	return nil
}

func (s *AgentBridgeService) emitApprovalTimeout(sessionID, taskID, agentKey string) {
	msg := "编程工具审批已超时，任务已取消"
	s.publish(biz.NewSystemNoticeEvent(sessionID, noticeCodingTaskCancelled, msg, map[string]any{
		"task_id":    taskID,
		"agent_key":  agentKey,
		"session_id": sessionID,
		"reason":     "approval_timeout",
		"speak":      true,
	}))
	s.emitter(context.Background(), sessionID).LogWarn("agentbridge.approval.timeout", "", msg,
		event.P("task_id", taskID), event.P("agent_key", agentKey))
}

func (s *AgentBridgeService) confirmWriter() ConfirmSink {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.confirmSink
}

// ConfirmBridgePermission unblocks a waiting OnPermission after the durable
// approval CAS and decision audit have committed.
func (s *AgentBridgeService) ConfirmBridgePermission(ctx context.Context, taskID, decision string) error {
	if s == nil {
		return apierror.Internal(apierror.DomainAgentBridge, "service unavailable")
	}
	if err := s.waitForRecovery(ctx); err != nil {
		return err
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return apierror.BadRequest(apierror.DomainAgentBridge, "task_id is required")
	}
	p, err := s.loadPendingForTask(taskID)
	if err != nil {
		return err
	}
	if p == nil {
		repo := s.approvalRepo()
		if repo == nil {
			return apierror.Unavailable(apierror.DomainAgentBridge, "approval store unavailable")
		}
		approval, err := repo.GetLatestByTask(ctx, taskID)
		if err != nil {
			if errors.Is(err, agentbridge.ErrApprovalNotFound) {
				return apierror.Conflict(apierror.DomainAgentBridge, "no pending approval for task %s", taskID)
			}
			return err
		}
		if err := workspace.AssertWorkspace(agentBridgeCallerWorkspace(ctx), approval.WorkspaceID); err != nil {
			return err
		}
		decision = normalizeBridgeDecision(decision)
		want := agentbridge.ApprovalStatusDenied
		if decision == agentbridge.DecisionApprove || decision == agentbridge.DecisionAlways {
			want = agentbridge.ApprovalStatusApproved
		}
		if approval.Status != want {
			return agentbridge.ErrApprovalConflict
		}
		return nil
	}
	decision = normalizeBridgeDecision(decision)
	optionID, changed, err := s.decidePendingApproval(ctx, p, decision)
	if err != nil {
		return err
	}
	if changed {
		s.releasePending(p, optionID)
	}
	return nil
}

func (s *AgentBridgeService) decidePendingApproval(ctx context.Context, p *pendingApproval, decision string) (string, bool, error) {
	repo := s.approvalRepo()
	if repo == nil {
		return "", false, apierror.Unavailable(apierror.DomainAgentBridge, "approval store unavailable")
	}
	approval, err := repo.Get(ctx, p.approvalID)
	if err != nil {
		s.releasePendingError(p, err)
		return "", false, err
	}
	if err := workspace.AssertWorkspace(agentBridgeCallerWorkspace(ctx), approval.WorkspaceID); err != nil {
		return "", false, err
	}
	if approval.TaskID != p.taskID || approval.SessionID != p.sessionID ||
		approval.StepID != p.stepID || approval.AgentKey != p.agentKey {
		return "", false, apierror.Internal(apierror.DomainAgentBridge, "pending approval binding mismatch")
	}
	var options []agentbridge.PermissionOption
	if err := json.Unmarshal(approval.OptionsJSON, &options); err != nil {
		return "", false, apierror.Internal(apierror.DomainAgentBridge, "stored approval options are invalid")
	}
	optionID, remember, err := agentbridge.ResolvePermissionOption(options, decision, false)
	if err != nil {
		return "", false, err
	}
	status := agentbridge.ApprovalStatusDenied
	outcome := "rejected"
	grantScope := ""
	if decision == agentbridge.DecisionApprove || decision == agentbridge.DecisionAlways {
		status = agentbridge.ApprovalStatusApproved
		outcome = "approved"
		grantScope = "once"
		if decision == agentbridge.DecisionAlways {
			grantScope = "always"
		}
	}
	if approval.Status == agentbridge.ApprovalStatusApproved || approval.Status == agentbridge.ApprovalStatusDenied {
		if approval.Status != status {
			return "", false, agentbridge.ErrApprovalConflict
		}
		return optionID, false, nil
	}
	if approval.Status != agentbridge.ApprovalStatusPending {
		return "", false, agentbridge.ErrApprovalConflict
	}
	uc, err := s.usecase()
	if err != nil {
		return "", false, err
	}
	task, err := uc.GetTask(withAgentBridgeWorkspace(ctx), p.taskID)
	if err != nil {
		return "", false, err
	}
	if task.Status != agentbridge.StatusAwaitingApproval {
		return "", false, agentbridge.ErrApprovalConflict
	}
	now, err := repo.Now(ctx)
	if err != nil {
		s.releasePendingError(p, err)
		return "", false, err
	}
	_, changed, err := repo.Decide(ctx, p.approvalID, agentbridge.ApprovalDecision{
		Status:     status,
		ActorKey:   bridgeActorKey(ctx),
		DecidedBy:  bridgeActorKey(ctx),
		DecidedAt:  now,
		GrantScope: grantScope,
	})
	if err != nil {
		if !errors.Is(err, agentbridge.ErrApprovalConflict) {
			s.releasePendingError(p, err)
		}
		return "", false, err
	}
	if changed {
		if remember {
			s.always.Store(p.taskID, true)
		}
		s.emitBridgeDecisionRecord(ctx, p, outcome, grantScope)
	}
	return optionID, changed, nil
}

func (s *AgentBridgeService) releasePending(p *pendingApproval, optionID string) {
	select {
	case p.done <- approvalDecision{optionID: optionID}:
	default:
	}
}

func (s *AgentBridgeService) releasePendingError(p *pendingApproval, err error) {
	select {
	case p.done <- approvalDecision{err: err}:
	default:
	}
}

func (s *AgentBridgeService) emitStoredApprovalDecision(ctx context.Context, approval agentbridge.Approval) {
	outcome := map[agentbridge.ApprovalStatus]string{
		agentbridge.ApprovalStatusApproved:  "approved",
		agentbridge.ApprovalStatusDenied:    "rejected",
		agentbridge.ApprovalStatusCancelled: "cancelled",
		agentbridge.ApprovalStatusExpired:   "timeout",
	}[approval.Status]
	if outcome == "" {
		return
	}
	s.emitBridgeDecisionRecord(ctx, &pendingApproval{
		approvalID: approval.ID, taskID: approval.TaskID, sessionID: approval.SessionID,
		stepID: approval.StepID, agentKey: approval.AgentKey, title: approval.Title,
		decisionKey: approval.DecisionKey,
	}, outcome, "")
}

// emitBridgeDecisionRecord emits the flow record and best-effort collector copy.
// The authoritative decision row is already committed by ApprovalRepo.Decide.
func (s *AgentBridgeService) emitBridgeDecisionRecord(ctx context.Context, p *pendingApproval, outcome, grantScope string) {
	if p == nil {
		return
	}
	scenario := fmt.Sprintf("工具确认: %s (external_coding_permission)", agentbridge.ToolExternalCoding)
	flowCtx := event.WithTraceEmitter(ctx, s.emitter(ctx, p.sessionID))
	actorType := decision.ActorHuman
	actorKey := bridgeActorKey(ctx)
	if outcome == "timeout" || outcome == "cancelled" {
		actorType = decision.ActorSystem
		actorKey = "system"
	}
	metadata := map[string]any{
		"decision_reason": "external_coding_permission",
		"approval_id":     p.approvalID,
	}
	if grantScope != "" {
		metadata["grant_scope"] = grantScope
	}
	entities := []decision.EntityRef{{Type: "tool", Key: agentbridge.ToolExternalCoding}}
	if p.agentKey != "" {
		entities = append(entities, decision.EntityRef{Type: "agent", Key: p.agentKey})
	}
	event.EmitDecision(flowCtx, s.decisionCollector(), decision.Record{
		DecisionKey:     p.decisionKey,
		Category:        decision.CategoryHITLApproval,
		Scenario:        scenario,
		Outcome:         outcome,
		ActorType:       actorType,
		ActorKey:        actorKey,
		RelatedEntities: entities,
		SourceRef:       decision.SourceRef{TaskID: p.taskID, SessionID: p.sessionID, StepID: p.stepID},
		Metadata:        metadata,
	}, "system.gate.hitl_approval", scenario,
		event.P("trigger", "hitl_approval"),
		event.P("outcome", outcome),
		event.P("tool_key", agentbridge.ToolExternalCoding))
}

// prepareBridgePermissionFromStep validates durable bindings and commits the
// decision. The caller must invoke the returned release only after it persists
// the confirm Step update; release is still required on an update-error retry.
func (s *AgentBridgeService) prepareBridgePermissionFromStep(ctx context.Context, step biz.Step, reply string, approved bool) (func(), error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := s.waitForRecovery(ctx); err != nil {
		return nil, err
	}
	if !strings.HasPrefix(step.ID, "bridge-confirm-") || !IsExternalCodingConfirm(step) {
		return nil, apierror.Forbidden(apierror.DomainAgentBridge, "not a coding-bridge confirm card")
	}
	args := map[string]any{}
	if len(step.ToolArgs) > 0 {
		if err := json.Unmarshal(step.ToolArgs, &args); err != nil {
			return nil, apierror.BadRequest(apierror.DomainAgentBridge, "confirm card arguments are invalid")
		}
	}
	taskID, _ := args["task_id"].(string)
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		taskID = strings.TrimSpace(step.TaskID)
	}
	if taskID == "" {
		return nil, apierror.BadRequest(apierror.DomainAgentBridge, "confirm card missing task binding")
	}
	if st := strings.TrimSpace(step.TaskID); st != "" && st != taskID {
		return nil, apierror.Forbidden(apierror.DomainAgentBridge, "confirm card task binding mismatch")
	}
	repo := s.approvalRepo()
	if repo == nil {
		return nil, apierror.Unavailable(apierror.DomainAgentBridge, "approval store unavailable")
	}
	approval, err := repo.GetByStepID(ctx, step.ID)
	if err != nil {
		return nil, err
	}
	if err := workspace.AssertWorkspace(agentBridgeCallerWorkspace(ctx), approval.WorkspaceID); err != nil {
		return nil, err
	}
	if approval.TaskID != taskID || approval.StepID != step.ID || approval.SessionID != step.SessionID {
		return nil, apierror.Forbidden(apierror.DomainAgentBridge, "confirm card durable binding mismatch")
	}
	if ak, _ := args["agent_key"].(string); ak != "" && approval.AgentKey != ak {
		return nil, apierror.Forbidden(apierror.DomainAgentBridge, "confirm card agent mismatch")
	}
	if step.AuthorAgentKey != "" && approval.AgentKey != step.AuthorAgentKey {
		return nil, apierror.Forbidden(apierror.DomainAgentBridge, "confirm card author mismatch")
	}
	if id, _ := args["approval_id"].(string); id != "" && id != approval.ID {
		return nil, apierror.Forbidden(apierror.DomainAgentBridge, "confirm card approval mismatch")
	}
	decision := decisionFromConfirmReply(reply, approved)
	p := s.loadPending(approval.ID)
	if p == nil {
		want := agentbridge.ApprovalStatusDenied
		if decision == agentbridge.DecisionApprove || decision == agentbridge.DecisionAlways {
			want = agentbridge.ApprovalStatusApproved
		}
		if approval.Status != want {
			return nil, agentbridge.ErrApprovalConflict
		}
		return func() {}, nil
	}
	if p.taskID != approval.TaskID || p.sessionID != approval.SessionID || p.stepID != approval.StepID {
		return nil, apierror.Internal(apierror.DomainAgentBridge, "pending approval binding mismatch")
	}
	optionID, changed, err := s.decidePendingApproval(ctx, p, decision)
	if err != nil {
		return nil, err
	}
	if !changed {
		return func() {}, nil
	}
	return func() { s.releasePending(p, optionID) }, nil
}

func (s *AgentBridgeService) ConfirmBridgePermissionFromStep(ctx context.Context, step biz.Step, reply string, approved bool) error {
	release, err := s.prepareBridgePermissionFromStep(ctx, step, reply, approved)
	if err != nil {
		return err
	}
	release()
	return nil
}

func normalizeBridgeDecision(decision string) string {
	d := strings.ToLower(strings.TrimSpace(decision))
	switch d {
	case "approve", "approved", "__aranea:tool_confirm:approve":
		return agentbridge.DecisionApprove
	case "deny", "rejected", "reject", "__aranea:tool_confirm:deny":
		return agentbridge.DecisionDeny
	case "always", "approve_always", "approve_session",
		"__aranea:tool_confirm:approve_always",
		"__aranea:tool_confirm:approve_session":
		return agentbridge.DecisionAlways
	default:
		return d
	}
}

func decisionFromConfirmReply(reply string, approved bool) string {
	if d := normalizeBridgeDecision(reply); d == agentbridge.DecisionApprove ||
		d == agentbridge.DecisionDeny || d == agentbridge.DecisionAlways {
		return d
	}
	if approved {
		return agentbridge.DecisionApprove
	}
	return agentbridge.DecisionDeny
}

func approvalSpokenPrompt(agentKey, project, title string) string {
	who := strings.TrimSpace(agentKey)
	if who == "" {
		who = "编程工具"
	}
	if p := strings.TrimSpace(project); p != "" {
		who = who + " · " + p
	}
	action := strings.TrimSpace(title)
	if action == "" {
		action = "执行一项操作"
	}
	return fmt.Sprintf("%s 想执行 %s，允许吗？", who, action)
}

func approvalLooksDangerous(title string) bool {
	t := strings.ToLower(title)
	for _, k := range []string{"rm ", "del ", "delete", "git push", "drop ", "format ", "shutdown"} {
		if strings.Contains(t, k) {
			return true
		}
	}
	return false
}

// IsExternalCodingConfirm reports whether a confirm step is a bridge relay card.
func IsExternalCodingConfirm(step biz.Step) bool {
	if step.ToolName == agentbridge.ToolExternalCoding {
		return true
	}
	if len(step.ToolArgs) == 0 {
		return false
	}
	var m map[string]any
	if json.Unmarshal(step.ToolArgs, &m) != nil {
		return false
	}
	src, _ := m["source"].(string)
	return src == agentbridge.ToolExternalCoding
}

var (
	_ agentbridge.EventHandler = (*bridgeProgressHandler)(nil)
)
