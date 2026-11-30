package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/agentbridge"
	"aranea-agents/internal/biz/decision"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/auth"
)

type abFakeApprovals struct {
	mu         sync.Mutex
	rows       map[string]agentbridge.Approval
	records    map[string]decision.Record
	nextID     int64
	now        func() time.Time
	nowHook    func() (time.Time, error)
	expireHook func(string) error
	decideHook func(agentbridge.ApprovalDecision) error
}

func newABFakeApprovals() *abFakeApprovals {
	return &abFakeApprovals{rows: map[string]agentbridge.Approval{}, records: map[string]decision.Record{}}
}

func (f *abFakeApprovals) Now(context.Context) (time.Time, error) {
	if f.nowHook != nil {
		return f.nowHook()
	}
	if f.now != nil {
		return f.now(), nil
	}
	return time.Now(), nil
}

func (f *abFakeApprovals) Create(_ context.Context, approval agentbridge.Approval) (agentbridge.Approval, error) {
	if err := approval.Validate(); err != nil {
		return agentbridge.Approval{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, stored := range f.rows {
		if stored.TaskID == approval.TaskID && stored.Status == agentbridge.ApprovalStatusPending {
			return agentbridge.Approval{}, errors.New("task already has a pending approval")
		}
	}
	f.rows[approval.ID] = approval
	return approval, nil
}

func (f *abFakeApprovals) Get(_ context.Context, id string) (agentbridge.Approval, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	approval, ok := f.rows[id]
	if !ok {
		return agentbridge.Approval{}, agentbridge.ErrApprovalNotFound
	}
	return approval, nil
}

func (f *abFakeApprovals) GetByStepID(_ context.Context, stepID string) (agentbridge.Approval, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, approval := range f.rows {
		if approval.StepID == stepID {
			return approval, nil
		}
	}
	return agentbridge.Approval{}, agentbridge.ErrApprovalNotFound
}

func (f *abFakeApprovals) GetLatestByTask(_ context.Context, taskID string) (agentbridge.Approval, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var latest agentbridge.Approval
	found := false
	for _, approval := range f.rows {
		if approval.TaskID != taskID {
			continue
		}
		if !found || approval.RequestedAt.After(latest.RequestedAt) ||
			(approval.RequestedAt.Equal(latest.RequestedAt) && approval.ID > latest.ID) {
			latest = approval
			found = true
		}
	}
	if !found {
		return agentbridge.Approval{}, agentbridge.ErrApprovalNotFound
	}
	return latest, nil
}

func (f *abFakeApprovals) ListPendingByTask(_ context.Context, taskID string) ([]agentbridge.Approval, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]agentbridge.Approval, 0)
	for _, approval := range f.rows {
		if approval.TaskID == taskID && approval.Status == agentbridge.ApprovalStatusPending {
			out = append(out, approval)
		}
	}
	return out, nil
}

func (f *abFakeApprovals) ListPending(_ context.Context, workspaceID string, now time.Time, limit int) ([]agentbridge.Approval, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]agentbridge.Approval, 0)
	for _, approval := range f.rows {
		if approval.WorkspaceID == workspaceID && approval.Status == agentbridge.ApprovalStatusPending && approval.ExpiresAt.After(now) {
			out = append(out, approval)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].RequestedAt.Equal(out[j].RequestedAt) {
			return out[i].RequestedAt.After(out[j].RequestedAt)
		}
		return out[i].ID < out[j].ID
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *abFakeApprovals) CountPending(_ context.Context, workspaceID string, now time.Time) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var count int64
	for _, approval := range f.rows {
		if approval.WorkspaceID == workspaceID && approval.Status == agentbridge.ApprovalStatusPending && approval.ExpiresAt.After(now) {
			count++
		}
	}
	return count, nil
}

func (f *abFakeApprovals) ListAllPending(_ context.Context, after time.Time, afterID string, limit int) ([]agentbridge.Approval, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]agentbridge.Approval, 0)
	for _, approval := range f.rows {
		if approval.Status != agentbridge.ApprovalStatusPending {
			continue
		}
		if !after.IsZero() && (approval.RequestedAt.Before(after) ||
			(approval.RequestedAt.Equal(after) && approval.ID <= afterID)) {
			continue
		}
		out = append(out, approval)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].RequestedAt.Equal(out[j].RequestedAt) {
			return out[i].RequestedAt.Before(out[j].RequestedAt)
		}
		return out[i].ID < out[j].ID
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *abFakeApprovals) Decide(_ context.Context, id string, input agentbridge.ApprovalDecision) (agentbridge.Approval, bool, error) {
	if f.decideHook != nil {
		if err := f.decideHook(input); err != nil {
			return agentbridge.Approval{}, false, err
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	approval, ok := f.rows[id]
	if !ok {
		return agentbridge.Approval{}, false, agentbridge.ErrApprovalNotFound
	}
	if approval.Status.IsTerminal() {
		if approval.Status != input.Status {
			return approval, false, agentbridge.ErrApprovalConflict
		}
		return approval, false, nil
	}
	if (input.Status == agentbridge.ApprovalStatusApproved || input.Status == agentbridge.ApprovalStatusDenied) &&
		!input.DecidedAt.Before(approval.ExpiresAt) {
		return agentbridge.Approval{}, false, agentbridge.ErrApprovalConflict
	}
	record, err := approval.DecisionRecord(input)
	if err != nil {
		return agentbridge.Approval{}, false, err
	}
	f.nextID++
	recordID := f.nextID
	approval.Status = input.Status
	approval.DecisionRecordID = &recordID
	approval.DecidedBy = input.DecidedBy
	approval.DecidedAt = &input.DecidedAt
	approval.CancelReason = input.CancelReason
	f.rows[id] = approval
	f.records[record.DecisionKey] = record
	return approval, true, nil
}

func (f *abFakeApprovals) Expire(ctx context.Context, id string, now time.Time) (agentbridge.Approval, bool, error) {
	if f.expireHook != nil {
		if err := f.expireHook(id); err != nil {
			return agentbridge.Approval{}, false, err
		}
	}
	return f.Decide(ctx, id, agentbridge.ApprovalDecision{
		Status: agentbridge.ApprovalStatusExpired, ActorKey: "system", DecidedBy: "system:approval_timeout",
		DecidedAt: now, CancelReason: "approval_timeout",
	})
}

func (f *abFakeApprovals) ExpirePending(_ context.Context, now time.Time, limit int) ([]agentbridge.Approval, error) {
	f.mu.Lock()
	pending := make([]agentbridge.Approval, 0)
	for _, approval := range f.rows {
		if approval.Status == agentbridge.ApprovalStatusPending && !approval.ExpiresAt.After(now) {
			pending = append(pending, approval)
		}
	}
	sort.Slice(pending, func(i, j int) bool {
		if !pending[i].ExpiresAt.Equal(pending[j].ExpiresAt) {
			return pending[i].ExpiresAt.Before(pending[j].ExpiresAt)
		}
		return pending[i].ID < pending[j].ID
	})
	if limit > 0 && len(pending) > limit {
		pending = pending[:limit]
	}
	f.mu.Unlock()
	out := make([]agentbridge.Approval, 0, len(pending))
	for _, approval := range pending {
		expired, changed, err := f.Expire(context.Background(), approval.ID, now)
		if err != nil {
			return nil, err
		}
		if changed {
			out = append(out, expired)
		}
	}
	return out, nil
}

type abFakeConfirmSink struct {
	mu        sync.Mutex
	steps     map[string]biz.Step
	createErr error
	updateErr error
}

func newABFakeConfirmSink() *abFakeConfirmSink {
	return &abFakeConfirmSink{steps: map[string]biz.Step{}}
}

func (f *abFakeConfirmSink) CreateStep(_ context.Context, step biz.Step) (biz.Step, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return biz.Step{}, f.createErr
	}
	f.steps[step.ID] = step
	return step, nil
}

func (f *abFakeConfirmSink) UpdateStep(_ context.Context, step biz.Step) (biz.Step, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.updateErr != nil {
		return biz.Step{}, f.updateErr
	}
	f.steps[step.ID] = step
	return step, nil
}

func requireApproval(t *testing.T, repo *abFakeApprovals, id string) agentbridge.Approval {
	t.Helper()
	approval, err := repo.Get(context.Background(), id)
	if err != nil {
		t.Fatalf("get approval: %v", err)
	}
	return approval
}

func TestAgentBridgeApproval_DurableBeforeNotice(t *testing.T) {
	e := newABSvcEnv()
	e.seedAgent("codex")
	e.seedProject("aranea", `F:\aranea`)
	taskID := dispatchPermissionTask(t, e, bridgePermOpts)
	notices := e.bus.waitNoticeType(t, noticeCodingTaskApproval, 1)
	pending, err := e.approvals.ListPendingByTask(context.Background(), taskID)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending approvals = %+v, err=%v", pending, err)
	}
	approval := pending[0]
	if approval.StepID != notices[0].Meta["step_id"] {
		t.Fatalf("durable step = %q, notice step = %v", approval.StepID, notices[0].Meta["step_id"])
	}
	if _, ok := e.steps.steps[approval.StepID]; !ok {
		t.Fatal("confirm Step was not persisted before notice")
	}
	var options []agentbridge.PermissionOption
	if err := json.Unmarshal(approval.OptionsJSON, &options); err != nil || len(options) != len(bridgePermOpts) {
		t.Fatalf("stored options = %+v, err=%v", options, err)
	}
	for i := range options {
		if options[i].OptionID != bridgePermOpts[i].OptionID || options[i].Kind != bridgePermOpts[i].Kind {
			t.Fatalf("option %d did not round-trip: %+v", i, options[i])
		}
	}
	if err := e.svc.ConfirmBridgePermission(context.Background(), taskID, agentbridge.DecisionApprove); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	decided := requireApproval(t, e.approvals, approval.ID)
	if decided.Status != agentbridge.ApprovalStatusApproved || decided.DecisionRecordID == nil {
		t.Fatalf("decided approval = %+v", decided)
	}
	record, ok := e.approvals.records[approval.DecisionKey]
	if !ok || record.SourceRef.StepID != approval.StepID || record.Outcome != "approved" {
		t.Fatalf("decision audit = %+v, exists=%v", record, ok)
	}
	e.bus.waitNoticeType(t, noticeCodingTaskCompleted, 1)
	if err := e.svc.ConfirmBridgePermission(context.Background(), taskID, agentbridge.DecisionApprove); err != nil {
		t.Fatalf("duplicate confirmation must be idempotent: %v", err)
	}
	if err := e.svc.ConfirmBridgePermission(context.Background(), taskID, agentbridge.DecisionDeny); !errors.Is(err, agentbridge.ErrApprovalConflict) {
		t.Fatalf("conflicting duplicate decision = %v", err)
	}
	if got := len(e.approvals.records); got != 1 {
		t.Fatalf("duplicate confirmations wrote %d audits", got)
	}
}

func TestAgentBridgeApproval_ConcurrentDecisionHasSingleAudit(t *testing.T) {
	e := newABSvcEnv()
	e.seedAgent("codex")
	e.seedProject("aranea", `F:\aranea`)
	taskID := dispatchPermissionTask(t, e, bridgePermOpts)
	pending, err := e.approvals.ListPendingByTask(context.Background(), taskID)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending approvals = %+v, err=%v", pending, err)
	}
	p := e.svc.loadPending(pending[0].ID)
	if p == nil {
		t.Fatal("live waiter not found by approval id")
	}
	var wg sync.WaitGroup
	changedIDs := make(chan string, 16)
	errs := make(chan error, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			decision := agentbridge.DecisionApprove
			if i%2 == 1 {
				decision = agentbridge.DecisionDeny
			}
			optionID, changed, err := e.svc.decidePendingApproval(context.Background(), p, decision)
			if err != nil {
				errs <- err
				return
			}
			if changed {
				changedIDs <- optionID
			}
		}(i)
	}
	wg.Wait()
	close(changedIDs)
	close(errs)
	conflicts := 0
	for err := range errs {
		if errors.Is(err, agentbridge.ErrApprovalConflict) {
			conflicts++
			continue
		}
		t.Errorf("concurrent decision: %v", err)
	}
	if conflicts == 0 {
		t.Fatal("conflicting terminal decision was reported as idempotent success")
	}
	winners := 0
	for optionID := range changedIDs {
		winners++
		e.svc.releasePending(p, optionID)
	}
	if winners != 1 {
		t.Fatalf("decision winners = %d, want 1", winners)
	}
	if len(e.approvals.records) != 1 {
		t.Fatalf("decision audits = %d, want 1", len(e.approvals.records))
	}
}

func TestAgentBridgeApproval_StepFailureCancelsWithoutNotice(t *testing.T) {
	e := newABSvcEnv()
	e.seedAgent("codex")
	e.seedProject("aranea", `F:\aranea`)
	e.steps.createErr = errors.New("step store unavailable")
	done := make(chan error, 1)
	e.factory.sessions = []*abFakeSession{{
		promptFn: func(ctx context.Context, _, _ string, h agentbridge.EventHandler) (string, error) {
			_, err := h.OnPermission(ctx, "write file", bridgePermOpts)
			done <- err
			return "", err
		},
	}}
	res, err := e.svc.DispatchTask(context.Background(), "sess-1", "codex", "aranea", "改文件")
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("permission must fail closed when Step persistence fails")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("permission did not fail closed")
	}
	pending, err := e.approvals.ListPendingByTask(context.Background(), res.Task.ID)
	if err != nil {
		t.Fatalf("list pending: %v", err)
	}
	if len(pending) != 0 {
		t.Fatalf("failed setup left pending approvals: %+v", pending)
	}
	if got := len(e.bus.noticesByType(noticeCodingTaskApproval)); got != 0 {
		t.Fatalf("failed setup published %d approval notices", got)
	}
}

func TestAgentBridgeApproval_TimeoutWinsLateConfirm(t *testing.T) {
	e := newABSvcEnv()
	e.seedAgent("codex")
	e.seedProject("aranea", `F:\aranea`)
	e.svc.SetApprovalTimeout(20 * time.Millisecond)
	done := make(chan error, 1)
	e.factory.sessions = []*abFakeSession{{
		promptFn: func(ctx context.Context, _, _ string, h agentbridge.EventHandler) (string, error) {
			_, err := h.OnPermission(ctx, "write file", bridgePermOpts)
			done <- err
			return "", err
		},
	}}
	res, err := e.svc.DispatchTask(context.Background(), "sess-1", "codex", "aranea", "改文件")
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("approval did not time out")
	}
	if err := e.svc.ConfirmBridgePermission(context.Background(), res.Task.ID, agentbridge.DecisionApprove); err == nil {
		t.Fatal("late confirmation must not release or approve an expired approval")
	}
	pending, err := e.approvals.ListPendingByTask(context.Background(), res.Task.ID)
	if err != nil || len(pending) != 0 {
		t.Fatalf("pending after timeout = %+v, err=%v", pending, err)
	}
	var expired int
	for _, approval := range e.approvals.rows {
		if approval.TaskID == res.Task.ID && approval.Status == agentbridge.ApprovalStatusExpired {
			expired++
			if record := e.approvals.records[approval.DecisionKey]; record.Outcome != "timeout" {
				t.Fatalf("expiry audit outcome = %q", record.Outcome)
			}
		}
	}
	if expired != 1 {
		t.Fatalf("expired approvals = %d, want 1", expired)
	}
}

func TestAgentBridgeApproval_ConfirmStepReleaseAfterCommit(t *testing.T) {
	e := newABSvcEnv()
	e.seedAgent("codex")
	e.seedProject("aranea", `F:\aranea`)
	taskID := dispatchPermissionTask(t, e, bridgePermOpts)
	pending, err := e.approvals.ListPendingByTask(context.Background(), taskID)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending approvals = %+v, err=%v", pending, err)
	}
	p := e.svc.loadPending(pending[0].ID)
	step := e.steps.steps[p.stepID]
	release, err := e.svc.prepareBridgePermissionFromStep(context.Background(), step, "", true)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if got := requireApproval(t, e.approvals, p.approvalID).Status; got != agentbridge.ApprovalStatusApproved {
		t.Fatalf("status before Step update = %q", got)
	}
	if len(p.done) != 0 {
		t.Fatal("ACP waiter released before caller persisted the Step update")
	}
	release()
	e.bus.waitNoticeType(t, noticeCodingTaskCompleted, 1)
}

func TestAgentBridgeApproval_RestartCancelsWithoutReplay(t *testing.T) {
	e := newABSvcEnv()
	task := &agentbridge.CodingTask{Workspace: "default", SessionID: "sess-1", Status: agentbridge.StatusDispatched}
	if err := e.tasks.Create(context.Background(), task); err != nil {
		t.Fatalf("seed task: %v", err)
	}
	now := e.clock.Now()
	approval := agentbridge.Approval{
		ID: "approval-restart", WorkspaceID: "default", TaskID: task.ID, SessionID: "sess-1",
		StepID: "bridge-confirm-restart", AgentKey: "codex", Title: "write file",
		OptionsJSON: json.RawMessage(`[{"OptionID":"allow","Kind":"allow_once"}]`),
		Status:      agentbridge.ApprovalStatusPending, DecisionKey: "decision-restart", RequestedBy: "system",
		RequestedAt: now, ExpiresAt: now.Add(time.Hour),
	}
	if _, err := e.approvals.Create(context.Background(), approval); err != nil {
		t.Fatalf("seed approval: %v", err)
	}
	if err := e.svc.RecoverActiveTasks(context.Background()); err != nil {
		t.Fatalf("recover: %v", err)
	}
	decided := requireApproval(t, e.approvals, approval.ID)
	if decided.Status != agentbridge.ApprovalStatusCancelled || decided.CancelReason != "task_terminated_after_restart" {
		t.Fatalf("restart decision = %+v", decided)
	}
	if record := e.approvals.records[approval.DecisionKey]; record.Outcome != "cancelled" || record.ActorType != decision.ActorSystem {
		t.Fatalf("restart audit = %+v", record)
	}
	recovered, err := e.svc.GetTask(context.Background(), task.ID)
	if err != nil || recovered.Status != agentbridge.StatusFailed {
		t.Fatalf("recovered task = %+v, err=%v", recovered, err)
	}
	if got := len(e.bus.noticesByType(noticeCodingTaskApproval)); got != 0 {
		t.Fatalf("restart replayed %d approval notices", got)
	}
}

func TestAgentBridgeApproval_RestartCancelsLostAwaitingApproval(t *testing.T) {
	e := newABSvcEnv()
	task := &agentbridge.CodingTask{Workspace: "default", SessionID: "sess-awaiting", Status: agentbridge.StatusAwaitingApproval}
	if err := e.tasks.Create(context.Background(), task); err != nil {
		t.Fatalf("seed task: %v", err)
	}
	now := e.clock.Now()
	approval := agentbridge.Approval{
		ID: "approval-awaiting-restart", WorkspaceID: "default", TaskID: task.ID, SessionID: task.SessionID,
		StepID: "bridge-confirm-awaiting-restart", AgentKey: "codex", Title: "write file",
		OptionsJSON: json.RawMessage(`[{"OptionID":"allow","Kind":"allow_once"}]`),
		Status:      agentbridge.ApprovalStatusPending, DecisionKey: "decision-awaiting-restart", RequestedBy: "system",
		RequestedAt: now, ExpiresAt: now.Add(time.Hour),
	}
	if _, err := e.approvals.Create(context.Background(), approval); err != nil {
		t.Fatalf("seed approval: %v", err)
	}
	if err := e.svc.RecoverActiveTasks(context.Background()); err != nil {
		t.Fatalf("recover: %v", err)
	}
	decided := requireApproval(t, e.approvals, approval.ID)
	if decided.Status != agentbridge.ApprovalStatusCancelled || decided.CancelReason != "acp_process_lost_after_restart" {
		t.Fatalf("restart decision = %+v", decided)
	}
	if got := len(e.bus.noticesByType(noticeCodingTaskApproval)); got != 0 {
		t.Fatalf("restart replayed %d approval notices", got)
	}
}

func TestAgentBridgeApproval_RestartReconcilesEveryPendingPage(t *testing.T) {
	e := newABSvcEnv()
	now := e.clock.Now()
	const total = 1001
	for i := 0; i < total; i++ {
		task := &agentbridge.CodingTask{
			Workspace: "default", SessionID: fmt.Sprintf("sess-recovery-%04d", i), Status: agentbridge.StatusDone,
		}
		if err := e.tasks.Create(context.Background(), task); err != nil {
			t.Fatalf("seed task %d: %v", i, err)
		}
		approval := agentbridge.Approval{
			ID:          fmt.Sprintf("approval-recovery-%04d", i),
			WorkspaceID: "default",
			TaskID:      task.ID,
			SessionID:   task.SessionID,
			StepID:      fmt.Sprintf("bridge-confirm-recovery-%04d", i),
			AgentKey:    "codex",
			Title:       "write file",
			OptionsJSON: json.RawMessage(`[{"OptionID":"allow","Kind":"allow_once"}]`),
			Status:      agentbridge.ApprovalStatusPending,
			DecisionKey: fmt.Sprintf("decision-recovery-%04d", i),
			RequestedBy: "system",
			RequestedAt: now.Add(time.Duration(i) * time.Nanosecond),
			ExpiresAt:   now.Add(time.Hour),
		}
		if _, err := e.approvals.Create(context.Background(), approval); err != nil {
			t.Fatalf("seed approval %d: %v", i, err)
		}
	}
	if err := e.svc.RecoverActiveTasks(context.Background()); err != nil {
		t.Fatalf("recover: %v", err)
	}
	for i := 0; i < total; i++ {
		id := fmt.Sprintf("approval-recovery-%04d", i)
		decided := requireApproval(t, e.approvals, id)
		if decided.Status != agentbridge.ApprovalStatusCancelled || decided.CancelReason != "task_terminated_after_restart" {
			t.Fatalf("approval %s = %+v", id, decided)
		}
	}
}

func TestAgentBridgeApproval_WorkspaceCannotConfirmByTaskOrStep(t *testing.T) {
	e := newABSvcEnv()
	e.seedAgent("codex")
	e.seedProject("aranea", `F:\aranea`)
	taskID := dispatchPermissionTask(t, e, bridgePermOpts)
	pending, err := e.approvals.ListPendingByTask(context.Background(), taskID)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending approvals = %+v, err=%v", pending, err)
	}
	approval := pending[0]
	p := e.svc.loadPending(approval.ID)
	step := e.steps.steps[approval.StepID]
	other := workspace.WithContext(context.Background(), "other")

	if err := e.svc.ConfirmBridgePermission(other, taskID, agentbridge.DecisionApprove); err == nil {
		t.Fatal("cross-workspace task confirmation must be rejected")
	}
	if _, err := e.svc.prepareBridgePermissionFromStep(other, step, "", true); err == nil {
		t.Fatal("cross-workspace confirm Step must be rejected")
	}
	if got := requireApproval(t, e.approvals, approval.ID).Status; got != agentbridge.ApprovalStatusPending {
		t.Fatalf("cross-workspace confirmation changed status to %q", got)
	}

	e.svc.clearPending(approval.ID)
	if err := e.svc.ConfirmBridgePermission(other, taskID, agentbridge.DecisionApprove); err == nil {
		t.Fatal("cross-workspace confirmation without a live waiter must be rejected")
	}
	e.svc.storePending(p)
	if err := e.svc.ConfirmBridgePermission(context.Background(), taskID, agentbridge.DecisionApprove); err != nil {
		t.Fatalf("owner workspace confirmation: %v", err)
	}
	e.bus.waitNoticeType(t, noticeCodingTaskCompleted, 1)
}

func TestAgentBridgeApproval_TerminalTaskIgnoresAlwaysCache(t *testing.T) {
	e := newABSvcEnv()
	task := &agentbridge.CodingTask{Workspace: "default", SessionID: "sess-terminal", Status: agentbridge.StatusDone}
	if err := e.tasks.Create(context.Background(), task); err != nil {
		t.Fatalf("seed task: %v", err)
	}
	e.svc.always.Store(task.ID, true)
	h := newBridgeProgressHandler(e.svc, task.SessionID)
	h.bind(task.ID, "codex", "aranea")
	option, err := h.OnPermission(context.Background(), "write file", bridgePermOpts)
	if err == nil || option != "" {
		t.Fatalf("terminal task permission option=%q err=%v, want fail-closed", option, err)
	}
	if got := len(e.approvals.rows); got != 0 {
		t.Fatalf("terminal task created %d approvals", got)
	}
}

func TestAgentBridgeApproval_ResumeFailureDoesNotReturnAllowedOption(t *testing.T) {
	e := newABSvcEnv()
	e.seedAgent("codex")
	e.seedProject("aranea", `F:\aranea`)
	e.svc.SetApprovalTimeout(2 * time.Second)
	optionCh := make(chan string, 1)
	done := make(chan error, 1)
	e.factory.sessions = []*abFakeSession{{
		promptFn: func(ctx context.Context, _, _ string, h agentbridge.EventHandler) (string, error) {
			option, err := h.OnPermission(ctx, "write file", bridgePermOpts)
			optionCh <- option
			done <- err
			return "", err
		},
	}}
	res, err := e.svc.DispatchTask(context.Background(), "sess-resume", "codex", "aranea", "改文件")
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	e.bus.waitNoticeType(t, noticeCodingTaskApproval, 1)
	pending, err := e.approvals.ListPendingByTask(context.Background(), res.Task.ID)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending approvals = %+v, err=%v", pending, err)
	}
	p := e.svc.loadPending(pending[0].ID)
	release, err := e.svc.prepareBridgePermissionFromStep(context.Background(), e.steps.steps[p.stepID], "", true)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	resumeErr := errors.New("resume update unavailable")
	e.tasks.updateStatusHook = func(_ string, from, to agentbridge.TaskStatus) error {
		if from == agentbridge.StatusAwaitingApproval && to == agentbridge.StatusRunning {
			return resumeErr
		}
		return nil
	}
	release()
	select {
	case err := <-done:
		if !errors.Is(err, resumeErr) {
			t.Fatalf("permission error = %v, want resume failure", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("permission waiter did not observe resume failure")
	}
	if option := <-optionCh; option != "" {
		t.Fatalf("resume failure returned allowed option %q", option)
	}
	task, err := e.tasks.Get(context.Background(), res.Task.ID)
	if err != nil || task.Status != agentbridge.StatusCancelled {
		t.Fatalf("task after resume failure = %+v, err=%v", task, err)
	}
	if got := requireApproval(t, e.approvals, p.approvalID).Status; got != agentbridge.ApprovalStatusApproved {
		t.Fatalf("committed approval was rewritten to %q", got)
	}
}

func TestAgentBridgeApproval_TimerWaitsForCommittedApprovalRelease(t *testing.T) {
	e := newABSvcEnv()
	e.seedAgent("codex")
	e.seedProject("aranea", `F:\aranea`)
	e.svc.SetApprovalTimeout(500 * time.Millisecond)
	expireStarted := make(chan struct{})
	expireProceed := make(chan struct{})
	e.approvals.expireHook = func(string) error {
		close(expireStarted)
		<-expireProceed
		return nil
	}
	optionCh := make(chan string, 1)
	done := make(chan error, 1)
	e.factory.sessions = []*abFakeSession{{
		promptFn: func(ctx context.Context, _, _ string, h agentbridge.EventHandler) (string, error) {
			option, err := h.OnPermission(ctx, "write file", bridgePermOpts)
			optionCh <- option
			done <- err
			return "", err
		},
	}}
	res, err := e.svc.DispatchTask(context.Background(), "sess-timer-race", "codex", "aranea", "改文件")
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	e.bus.waitNoticeType(t, noticeCodingTaskApproval, 1)
	pending, err := e.approvals.ListPendingByTask(context.Background(), res.Task.ID)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending approvals = %+v, err=%v", pending, err)
	}
	p := e.svc.loadPending(pending[0].ID)
	release, err := e.svc.prepareBridgePermissionFromStep(context.Background(), e.steps.steps[p.stepID], "", true)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	select {
	case <-expireStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("approval timer did not fire")
	}
	select {
	case err := <-done:
		t.Fatalf("timer returned before committed approval release: %v", err)
	default:
	}
	close(expireProceed)
	release()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("committed approval was converted to timer error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("permission waiter did not resume after release")
	}
	if option := <-optionCh; option != "allow" {
		t.Fatalf("option = %q, want allow", option)
	}
	if got := requireApproval(t, e.approvals, p.approvalID).Status; got != agentbridge.ApprovalStatusApproved {
		t.Fatalf("status = %q, want approved", got)
	}
}

func TestAgentBridgeApproval_RecoveryGateBlocksNewDispatch(t *testing.T) {
	e := newABSvcEnv()
	e.seedAgent("codex")
	e.seedProject("aranea", `F:\aranea`)
	oldTask := &agentbridge.CodingTask{Workspace: "default", SessionID: "sess-old", Status: agentbridge.StatusRunning}
	if err := e.tasks.Create(context.Background(), oldTask); err != nil {
		t.Fatalf("seed old task: %v", err)
	}
	recoveryStarted := make(chan struct{})
	recoveryProceed := make(chan struct{})
	var recoveryHook sync.Once
	e.tasks.listActiveHook = func() {
		recoveryHook.Do(func() {
			close(recoveryStarted)
			<-recoveryProceed
		})
	}
	if err := e.svc.BeginRecovery(); err != nil {
		t.Fatalf("begin recovery: %v", err)
	}
	recoveryDone := make(chan error, 1)
	go func() { recoveryDone <- e.svc.RecoverActiveTasks(context.Background()) }()
	select {
	case <-recoveryStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("recovery did not start")
	}

	promptEntered := make(chan struct{})
	e.factory.sessions = []*abFakeSession{{
		promptFn: func(context.Context, string, string, agentbridge.EventHandler) (string, error) {
			close(promptEntered)
			return "ok", nil
		},
	}}
	type dispatchResult struct {
		task *agentbridge.CodingTask
		err  error
	}
	dispatchDone := make(chan dispatchResult, 1)
	go func() {
		res, err := e.svc.DispatchTask(context.Background(), "sess-new", "codex", "aranea", "新任务")
		if res == nil {
			dispatchDone <- dispatchResult{err: err}
			return
		}
		dispatchDone <- dispatchResult{task: res.Task, err: err}
	}()
	select {
	case <-promptEntered:
		t.Fatal("new ACP prompt started before recovery completed")
	case <-time.After(50 * time.Millisecond):
	}
	close(recoveryProceed)
	select {
	case err := <-recoveryDone:
		if err != nil {
			t.Fatalf("recover: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("recovery did not finish")
	}
	var dispatched dispatchResult
	select {
	case dispatched = <-dispatchDone:
	case <-time.After(2 * time.Second):
		t.Fatal("new dispatch remained blocked after recovery")
	}
	if dispatched.err != nil || dispatched.task == nil {
		t.Fatalf("dispatch after recovery = %+v", dispatched)
	}
	if dispatched.task.ID == oldTask.ID {
		t.Fatal("new dispatch reused the recovered task")
	}
	e.bus.waitNoticeType(t, noticeCodingTaskCompleted, 1)
	recovered, err := e.svc.GetTask(context.Background(), oldTask.ID)
	if err != nil || recovered.Status != agentbridge.StatusFailed {
		t.Fatalf("old task = %+v, err=%v", recovered, err)
	}
}

func TestAgentBridgeApproval_RecoveryUpdateFailureKeepsBarrier(t *testing.T) {
	e := newABSvcEnv()
	oldTask := &agentbridge.CodingTask{Workspace: "default", SessionID: "sess-old", Status: agentbridge.StatusRunning}
	if err := e.tasks.Create(context.Background(), oldTask); err != nil {
		t.Fatalf("seed old task: %v", err)
	}
	updateErr := errors.New("task update unavailable")
	e.tasks.updateStatusHook = func(id string, from, to agentbridge.TaskStatus) error {
		if id == oldTask.ID {
			return updateErr
		}
		return nil
	}
	if err := e.svc.BeginRecovery(); err != nil {
		t.Fatalf("begin recovery: %v", err)
	}
	if err := e.svc.RecoverActiveTasks(context.Background()); !errors.Is(err, updateErr) {
		t.Fatalf("recover error = %v, want update failure", err)
	}
	if _, err := e.svc.GetTask(context.Background(), oldTask.ID); !errors.Is(err, updateErr) {
		t.Fatalf("GetTask after failed recovery = %v, want persistent recovery error", err)
	}
	if _, err := e.svc.DispatchTask(context.Background(), "sess-new", "codex", "aranea", "新任务"); !errors.Is(err, updateErr) {
		t.Fatalf("DispatchTask after failed recovery = %v, want persistent recovery error", err)
	}
}

func TestAgentBridgeApproval_RecoveryErrorRemainsBarrier(t *testing.T) {
	e := newABSvcEnv()
	if err := e.svc.BeginRecovery(); err != nil {
		t.Fatalf("begin recovery: %v", err)
	}
	recoveryErr := errors.New("recovery failed")
	e.svc.finishRecovery(recoveryErr)
	if _, err := e.svc.GetTask(context.Background(), "missing"); !errors.Is(err, recoveryErr) {
		t.Fatalf("GetTask after recovery error = %v", err)
	}
}

func TestAgentBridgeApproval_DispatchUsesTrustedWorkspace(t *testing.T) {
	e := newABSvcEnv()
	ctx := context.Background()
	if err := e.agents.Upsert(ctx, &agentbridge.CodingAgent{Workspace: "ws-trusted", AgentKey: "codex", DisplayName: "Codex", Command: "codex", Enabled: true}); err != nil {
		t.Fatalf("seed agent: %v", err)
	}
	if err := e.projects.Upsert(ctx, &agentbridge.CodingProject{Workspace: "ws-trusted", Name: "aranea", Path: `F:\aranea`}); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	e.factory.sessions = []*abFakeSession{{
		promptFn: func(context.Context, string, string, agentbridge.EventHandler) (string, error) {
			return "ok", nil
		},
	}}
	caller := auth.NewContext(workspace.WithContext(ctx, "ws-header"), &auth.Auth{UserID: 42, WorkspaceID: "ws-trusted"})
	res, err := e.svc.DispatchTask(caller, "sess-workspace", "codex", "aranea", "改文件")
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if res.Task.Workspace != "ws-trusted" {
		t.Fatalf("task workspace = %q, want ws-trusted", res.Task.Workspace)
	}
	e.bus.waitNoticeType(t, noticeCodingTaskCompleted, 1)
}

func TestAgentBridgeApproval_RedactsSecretsAcrossDurableAndDisplaySurfaces(t *testing.T) {
	e := newABSvcEnv()
	e.seedAgent("codex")
	e.seedProject("aranea", `F:\aranea`)
	const secret = "token-123456789"
	title := `curl -H "Authorization: Bearer ` + secret + `" https://example.test`
	opts := []agentbridge.PermissionOption{
		{OptionID: "allow", Name: "display-secret-credential", Kind: "allow_once"},
		{OptionID: "deny", Name: "display-secret-credential", Kind: "reject_once"},
	}
	done := make(chan error, 1)
	e.factory.sessions = []*abFakeSession{{
		promptFn: func(ctx context.Context, _, _ string, h agentbridge.EventHandler) (string, error) {
			_, err := h.OnPermission(ctx, title, opts)
			done <- err
			return "", err
		},
	}}
	res, err := e.svc.DispatchTask(context.Background(), "sess-redaction", "codex", "aranea", "清理构建目录")
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	notices := e.bus.waitNoticeType(t, noticeCodingTaskApproval, 1)
	pending, err := e.approvals.ListPendingByTask(context.Background(), res.Task.ID)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending approvals = %+v, err=%v", pending, err)
	}
	approval := pending[0]
	if strings.Contains(approval.Title, secret) || !strings.Contains(approval.Title, "[secret redacted]") {
		t.Fatalf("stored title was not redacted: %q", approval.Title)
	}
	var storedOpts []agentbridge.PermissionOption
	if err := json.Unmarshal(approval.OptionsJSON, &storedOpts); err != nil {
		t.Fatalf("stored options: %v", err)
	}
	for _, opt := range storedOpts {
		if opt.Name != "" {
			t.Fatalf("stored permission option retained display name %q", opt.Name)
		}
	}
	step := e.steps.steps[approval.StepID]
	noticePayload, err := json.Marshal(notices[0])
	if err != nil {
		t.Fatalf("marshal notice: %v", err)
	}
	stepPayload, err := json.Marshal(step)
	if err != nil {
		t.Fatalf("marshal step: %v", err)
	}
	for _, payload := range [][]byte{[]byte(approval.Title), []byte(string(approval.OptionsJSON)), noticePayload, stepPayload} {
		if strings.Contains(string(payload), secret) || strings.Contains(string(payload), "display-secret-credential") {
			t.Fatalf("secret leaked into approval surface: %s", payload)
		}
	}
	if err := e.svc.ConfirmBridgePermission(context.Background(), res.Task.ID, agentbridge.DecisionApprove); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("permission: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("permission waiter did not finish")
	}
	record := e.approvals.records[approval.DecisionKey]
	if strings.Contains(record.Scenario+record.Reasoning, secret) || strings.Contains(record.Scenario, "curl") {
		t.Fatalf("decision audit retained raw title: %+v", record)
	}
}

func TestAgentBridgeApproval_ClockFailureCancelsTaskAndApproval(t *testing.T) {
	e := newABSvcEnv()
	e.seedAgent("codex")
	e.seedProject("aranea", `F:\aranea`)
	clockErr := errors.New("database clock unavailable")
	var calls atomic.Int32
	e.approvals.nowHook = func() (time.Time, error) {
		if calls.Add(1) == 2 {
			return time.Time{}, clockErr
		}
		return e.clock.Now(), nil
	}
	done := make(chan error, 1)
	e.factory.sessions = []*abFakeSession{{
		promptFn: func(ctx context.Context, _, _ string, h agentbridge.EventHandler) (string, error) {
			_, err := h.OnPermission(ctx, "write file", bridgePermOpts)
			done <- err
			return "", err
		},
	}}
	res, err := e.svc.DispatchTask(context.Background(), "sess-clock", "codex", "aranea", "改文件")
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	e.bus.waitNoticeType(t, noticeCodingTaskApproval, 1)
	select {
	case err := <-done:
		if !errors.Is(err, clockErr) {
			t.Fatalf("permission error = %v, want clock failure", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("clock failure stranded permission waiter")
	}
	task, err := e.tasks.Get(context.Background(), res.Task.ID)
	if err != nil || task.Status != agentbridge.StatusCancelled {
		t.Fatalf("task after clock failure = %+v, err=%v", task, err)
	}
	pending, err := e.approvals.ListPendingByTask(context.Background(), res.Task.ID)
	if err != nil || len(pending) != 0 {
		t.Fatalf("pending approvals after clock failure = %+v, err=%v", pending, err)
	}
	var approval agentbridge.Approval
	for _, row := range e.approvals.rows {
		if row.TaskID == res.Task.ID {
			approval = row
		}
	}
	if approval.Status != agentbridge.ApprovalStatusCancelled || approval.CancelReason != "approval_clock_unavailable" {
		t.Fatalf("approval after clock failure = %+v", approval)
	}
}

func TestAgentBridgeApproval_ExpiryFailureCancelsTaskAndApproval(t *testing.T) {
	e := newABSvcEnv()
	e.seedAgent("codex")
	e.seedProject("aranea", `F:\aranea`)
	e.svc.SetApprovalTimeout(20 * time.Millisecond)
	expiryErr := errors.New("approval expiry unavailable")
	e.approvals.expireHook = func(string) error { return expiryErr }
	done := make(chan error, 1)
	e.factory.sessions = []*abFakeSession{{
		promptFn: func(ctx context.Context, _, _ string, h agentbridge.EventHandler) (string, error) {
			_, err := h.OnPermission(ctx, "write file", bridgePermOpts)
			done <- err
			return "", err
		},
	}}
	res, err := e.svc.DispatchTask(context.Background(), "sess-expiry", "codex", "aranea", "改文件")
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, expiryErr) {
			t.Fatalf("permission error = %v, want expiry failure", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expiry failure stranded permission waiter")
	}
	task, err := e.tasks.Get(context.Background(), res.Task.ID)
	if err != nil || task.Status != agentbridge.StatusCancelled {
		t.Fatalf("task after expiry failure = %+v, err=%v", task, err)
	}
	pending, err := e.approvals.ListPendingByTask(context.Background(), res.Task.ID)
	if err != nil || len(pending) != 0 {
		t.Fatalf("pending approvals after expiry failure = %+v, err=%v", pending, err)
	}
}

func TestAgentBridgeApproval_AuditFailureReleasesWaiterAndCancelsTask(t *testing.T) {
	e := newABSvcEnv()
	e.seedAgent("codex")
	e.seedProject("aranea", `F:\aranea`)
	auditErr := errors.New("decision audit unavailable")
	var failAudit atomic.Bool
	failAudit.Store(true)
	e.approvals.decideHook = func(input agentbridge.ApprovalDecision) error {
		if failAudit.CompareAndSwap(true, false) {
			return auditErr
		}
		return nil
	}
	optionCh := make(chan string, 1)
	done := make(chan error, 1)
	e.factory.sessions = []*abFakeSession{{
		promptFn: func(ctx context.Context, _, _ string, h agentbridge.EventHandler) (string, error) {
			option, err := h.OnPermission(ctx, "write file", bridgePermOpts)
			optionCh <- option
			done <- err
			return "", err
		},
	}}
	res, err := e.svc.DispatchTask(context.Background(), "sess-audit", "codex", "aranea", "改文件")
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	e.bus.waitNoticeType(t, noticeCodingTaskApproval, 1)
	if err := e.svc.ConfirmBridgePermission(context.Background(), res.Task.ID, agentbridge.DecisionApprove); !errors.Is(err, auditErr) {
		t.Fatalf("confirm error = %v, want audit failure", err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, auditErr) {
			t.Fatalf("permission error = %v, want audit failure", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("audit failure stranded permission waiter")
	}
	if option := <-optionCh; option != "" {
		t.Fatalf("audit failure returned allowed option %q", option)
	}
	task, err := e.tasks.Get(context.Background(), res.Task.ID)
	if err != nil || task.Status != agentbridge.StatusCancelled {
		t.Fatalf("task after audit failure = %+v, err=%v", task, err)
	}
	pending, err := e.approvals.ListPendingByTask(context.Background(), res.Task.ID)
	if err != nil || len(pending) != 0 {
		t.Fatalf("pending approvals after audit failure = %+v, err=%v", pending, err)
	}
}

func TestAgentBridgeApproval_ConcurrentPermissionRequestsAreSerialized(t *testing.T) {
	e := newABSvcEnv()
	e.seedAgent("codex")
	e.seedProject("aranea", `F:\aranea`)
	e.svc.SetApprovalTimeout(2 * time.Second)
	started := make(chan struct{}, 2)
	errs := make(chan error, 2)
	var calls atomic.Int32
	e.factory.sessions = []*abFakeSession{{
		promptFn: func(ctx context.Context, _, _ string, h agentbridge.EventHandler) (string, error) {
			var wg sync.WaitGroup
			for i := 0; i < 2; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					call := calls.Add(1)
					started <- struct{}{}
					_, err := h.OnPermission(ctx, fmt.Sprintf("permission %d", call), bridgePermOpts)
					errs <- err
				}()
			}
			wg.Wait()
			return "ok", nil
		},
	}}
	res, err := e.svc.DispatchTask(context.Background(), "sess-concurrent", "codex", "aranea", "改文件")
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("concurrent permission request did not start")
		}
	}
	e.bus.waitNoticeType(t, noticeCodingTaskApproval, 1)
	if err := e.svc.ConfirmBridgePermission(context.Background(), res.Task.ID, agentbridge.DecisionApprove); err != nil {
		t.Fatalf("first confirm: %v", err)
	}
	e.bus.waitNoticeType(t, noticeCodingTaskApproval, 2)
	if err := e.svc.ConfirmBridgePermission(context.Background(), res.Task.ID, agentbridge.DecisionApprove); err != nil {
		t.Fatalf("second confirm: %v", err)
	}
	for i := 0; i < 2; i++ {
		select {
		case err := <-errs:
			if err != nil {
				t.Fatalf("permission request %d: %v", i+1, err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("serialized permission request did not finish")
		}
	}
	var approved int
	for _, approval := range e.approvals.rows {
		if approval.TaskID == res.Task.ID && approval.Status == agentbridge.ApprovalStatusApproved {
			approved++
		}
	}
	if approved != 2 {
		t.Fatalf("approved requests = %d, want 2", approved)
	}
}
