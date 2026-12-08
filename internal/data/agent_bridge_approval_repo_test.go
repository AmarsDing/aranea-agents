package data

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"aranea-agents/internal/biz/agentbridge"
	"aranea-agents/internal/biz/decision"
	"aranea-agents/internal/data/testhelper"
	"aranea-agents/pkg/loggateway"
)

func newAgentBridgeApprovalTestStore(t *testing.T) (agentbridge.ApprovalRepo, *sql.DB) {
	t.Helper()
	ctx := context.Background()
	requireCommandTestPostgres(t)
	db := testhelper.SetupTestPGRaw(t)
	lg := loggateway.NewNoop()
	for _, path := range []string{
		"sql/migrations/20261250_decision_records.sql",
		"sql/migrations/20261344_agent_bridge_approval.sql",
	} {
		if err := executeSQLFileWithDialect(ctx, db, path, DialectPostgres, lg); err != nil {
			t.Fatalf("apply %s: %v", path, err)
		}
	}
	d := &Data{rawDB: db, readDB: db, rwDB: NewReadWriteDB(db, db), lg: lg, dialect: DialectPostgres}
	if _, err := db.ExecContext(ctx, `CREATE TABLE coding_tasks (id TEXT PRIMARY KEY, status TEXT NOT NULL)`); err != nil {
		t.Fatalf("create coding_tasks: %v", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE steps_v2 (id TEXT PRIMARY KEY, status TEXT NOT NULL)`); err != nil {
		t.Fatalf("create steps_v2: %v", err)
	}
	return NewAgentBridgeApprovalRepoFromData(d), db
}

func createApprovalForTest(t *testing.T, ctx context.Context, store agentbridge.ApprovalRepo, db *sql.DB, approval agentbridge.Approval) {
	t.Helper()
	if _, err := store.Create(ctx, approval); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO coding_tasks (id, status) VALUES ($1, $2)`,
		approval.TaskID, string(agentbridge.StatusAwaitingApproval)); err != nil {
		t.Fatalf("create task: %v", err)
	}
}

func approvalFixture(id string) agentbridge.Approval {
	now := time.Now().UTC().Truncate(time.Microsecond)
	return agentbridge.Approval{
		ID:          id,
		WorkspaceID: "default",
		TaskID:      "task-" + id,
		SessionID:   "session-" + id,
		StepID:      "bridge-confirm-" + id,
		AgentKey:    "codex",
		Title:       "go test ./...",
		OptionsJSON: []byte(`[{"OptionID":"allow","Name":"allow","Kind":"allow_once"}]`),
		Status:      agentbridge.ApprovalStatusPending,
		DecisionKey: "decision-" + id,
		RequestedBy: "agent:codex",
		RequestedAt: now,
		ExpiresAt:   now.Add(time.Minute),
	}
}

func TestAgentBridgeApprovalCreateReadbackFailureRollsBackInsert(t *testing.T) {
	ctx := context.Background()
	store, db := newAgentBridgeApprovalTestStore(t)
	a := approvalFixture("readback-failure")
	if _, err := db.ExecContext(ctx, `
		ALTER TABLE agent_bridge_approval ENABLE ROW LEVEL SECURITY;
		ALTER TABLE agent_bridge_approval FORCE ROW LEVEL SECURITY;
		CREATE POLICY approval_create_insert_only ON agent_bridge_approval FOR INSERT WITH CHECK (true);
	`); err != nil {
		t.Fatalf("restrict approval reads: %v", err)
	}
	if _, err := store.Create(ctx, a); !errors.Is(err, agentbridge.ErrApprovalNotFound) {
		t.Fatalf("create with unreadable row = %v, want not found", err)
	}
	if _, err := db.ExecContext(ctx, `ALTER TABLE agent_bridge_approval DISABLE ROW LEVEL SECURITY`); err != nil {
		t.Fatalf("disable row security: %v", err)
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM agent_bridge_approval WHERE id=$1`, a.ID).Scan(&count); err != nil {
		t.Fatalf("count approval: %v", err)
	}
	if count != 0 {
		t.Fatalf("failed readback left %d orphan approval rows", count)
	}
}

func TestAgentBridgeApprovalAllowsOnlyOnePendingPerTask(t *testing.T) {
	ctx := context.Background()
	store, db := newAgentBridgeApprovalTestStore(t)
	first := approvalFixture("one-pending")
	createApprovalForTest(t, ctx, store, db, first)
	second := approvalFixture("one-pending-second")
	second.TaskID = first.TaskID
	if _, err := store.Create(ctx, second); err == nil {
		t.Fatal("second pending approval for the same task was accepted")
	}
	if _, changed, err := store.Decide(ctx, first.ID, agentbridge.ApprovalDecision{
		Status: agentbridge.ApprovalStatusApproved, ActorKey: "42", DecidedBy: "user:42", DecidedAt: first.RequestedAt,
	}); err != nil || !changed {
		t.Fatalf("decide first approval changed=%v err=%v", changed, err)
	}
	if _, err := store.Create(ctx, second); err != nil {
		t.Fatalf("new pending approval after terminal decision: %v", err)
	}
	pending, err := store.ListPendingByTask(ctx, first.TaskID)
	if err != nil || len(pending) != 1 || pending[0].ID != second.ID {
		t.Fatalf("pending approvals = %+v, err=%v", pending, err)
	}
}

func TestAgentBridgeApprovalPendingByTaskExcludesExpired(t *testing.T) {
	ctx := context.Background()
	store, db := newAgentBridgeApprovalTestStore(t)
	a := approvalFixture("pending-expired")
	createApprovalForTest(t, ctx, store, db, a)
	if _, err := db.ExecContext(ctx, `UPDATE agent_bridge_approval SET expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`, a.ID); err != nil {
		t.Fatalf("expire approval: %v", err)
	}
	pending, err := store.ListPendingByTask(ctx, a.TaskID)
	if err != nil {
		t.Fatalf("list pending: %v", err)
	}
	if len(pending) != 0 {
		t.Fatalf("expired pending approvals returned: %+v", pending)
	}
}

func TestAgentBridgeApprovalListsOnlyTerminalWithBlockedSteps(t *testing.T) {
	ctx := context.Background()
	store, db := newAgentBridgeApprovalTestStore(t)
	approved := approvalFixture("terminal-blocked")
	createApprovalForTest(t, ctx, store, db, approved)
	if _, _, err := store.Decide(ctx, approved.ID, agentbridge.ApprovalDecision{
		Status: agentbridge.ApprovalStatusApproved, ActorKey: "42", DecidedBy: "user:42", DecidedAt: approved.RequestedAt,
	}); err != nil {
		t.Fatalf("approve: %v", err)
	}
	pending := approvalFixture("pending-blocked")
	createApprovalForTest(t, ctx, store, db, pending)
	if _, err := db.ExecContext(ctx, `INSERT INTO steps_v2 (id, status) VALUES ($1, 'tool_blocked'), ($2, 'tool_blocked')`,
		approved.StepID, pending.StepID); err != nil {
		t.Fatalf("create blocked steps: %v", err)
	}
	rows, err := store.ListTerminalWithBlockedSteps(ctx, 10)
	if err != nil || len(rows) != 1 || rows[0].ID != approved.ID {
		t.Fatalf("terminal blocked approvals = %+v, err=%v", rows, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE steps_v2 SET status='completed' WHERE id=$1`, approved.StepID); err != nil {
		t.Fatalf("complete step: %v", err)
	}
	rows, err = store.ListTerminalWithBlockedSteps(ctx, 10)
	if err != nil || len(rows) != 0 {
		t.Fatalf("completed-step approvals = %+v, err=%v", rows, err)
	}
}

func TestAgentBridgeApprovalConcurrentDecisionWritesOneAudit(t *testing.T) {
	ctx := context.Background()
	store, db := newAgentBridgeApprovalTestStore(t)
	a := approvalFixture("concurrent")
	createApprovalForTest(t, ctx, store, db, a)

	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	type result struct {
		changed bool
		err     error
	}
	results := make(chan result, 2)
	for _, status := range []agentbridge.ApprovalStatus{agentbridge.ApprovalStatusApproved, agentbridge.ApprovalStatusDenied} {
		status := status
		go func() {
			defer wg.Done()
			<-start
			_, changed, err := store.Decide(ctx, a.ID, agentbridge.ApprovalDecision{
				Status:    status,
				ActorKey:  "42",
				DecidedBy: "user:42",
				DecidedAt: a.RequestedAt,
			})
			results <- result{changed: changed, err: err}
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	winners := 0
	for res := range results {
		if res.changed {
			winners++
		} else if res.err != nil && !errors.Is(res.err, agentbridge.ErrApprovalConflict) {
			t.Fatalf("unexpected decision error: %v", res.err)
		}
	}
	if winners != 1 {
		t.Fatalf("decision winners = %d, want 1", winners)
	}
	stored, err := store.Get(ctx, a.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if !stored.Status.IsTerminal() || stored.DecisionRecordID == nil {
		t.Fatalf("terminal approval missing audit link: %+v", stored)
	}
	var audits int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM decision_records WHERE decision_key=$1`, a.DecisionKey).Scan(&audits); err != nil {
		t.Fatalf("count audits: %v", err)
	}
	if audits != 1 {
		t.Fatalf("audit rows = %d, want 1", audits)
	}
	if _, changed, err := store.Decide(ctx, a.ID, agentbridge.ApprovalDecision{
		Status: stored.Status, ActorKey: "42", DecidedBy: "user:42", DecidedAt: a.RequestedAt,
	}); err != nil || changed {
		t.Fatalf("duplicate decision changed=%v err=%v", changed, err)
	}
}

func TestAgentBridgeApprovalExpiryRejectsLateHumanDecision(t *testing.T) {
	ctx := context.Background()
	store, db := newAgentBridgeApprovalTestStore(t)
	a := approvalFixture("expired")
	createApprovalForTest(t, ctx, store, db, a)
	expired, changed, err := store.Expire(ctx, a.ID, a.ExpiresAt.Add(time.Second))
	if err != nil || !changed || expired.Status != agentbridge.ApprovalStatusExpired {
		t.Fatalf("expire: approval=%+v changed=%v err=%v", expired, changed, err)
	}
	if _, changed, err := store.Decide(ctx, a.ID, agentbridge.ApprovalDecision{
		Status: agentbridge.ApprovalStatusApproved, ActorKey: "42", DecidedBy: "user:42", DecidedAt: a.RequestedAt,
	}); changed || !errors.Is(err, agentbridge.ErrApprovalConflict) {
		t.Fatalf("late decision changed=%v err=%v", changed, err)
	}
	var outcome string
	if err := db.QueryRowContext(ctx, `SELECT outcome FROM decision_records WHERE decision_key=$1`, a.DecisionKey).Scan(&outcome); err != nil {
		t.Fatalf("read audit: %v", err)
	}
	if outcome != "timeout" {
		t.Fatalf("audit outcome = %q, want timeout", outcome)
	}
}

func TestAgentBridgeApprovalDatabaseClockRejectsBackdatedHumanDecision(t *testing.T) {
	ctx := context.Background()
	store, db := newAgentBridgeApprovalTestStore(t)
	a := approvalFixture("backdated")
	a.RequestedAt = time.Now().UTC().Add(-2 * time.Minute)
	a.ExpiresAt = a.RequestedAt.Add(time.Minute)
	createApprovalForTest(t, ctx, store, db, a)
	if _, changed, err := store.Decide(ctx, a.ID, agentbridge.ApprovalDecision{
		Status: agentbridge.ApprovalStatusApproved, ActorKey: "42", DecidedBy: "user:42", DecidedAt: a.RequestedAt,
	}); changed || !errors.Is(err, agentbridge.ErrApprovalConflict) {
		t.Fatalf("backdated decision changed=%v err=%v", changed, err)
	}
	stored, err := store.Get(ctx, a.ID)
	if err != nil || stored.Status != agentbridge.ApprovalStatusPending {
		t.Fatalf("approval after rejected decision = %+v, err=%v", stored, err)
	}
	var audits int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM decision_records WHERE decision_key=$1`, a.DecisionKey).Scan(&audits); err != nil {
		t.Fatalf("count audits: %v", err)
	}
	if audits != 0 {
		t.Fatalf("backdated decision wrote %d audits", audits)
	}
}

func TestAgentBridgeApprovalPendingCursorPagesWithoutDuplicates(t *testing.T) {
	ctx := context.Background()
	store, db := newAgentBridgeApprovalTestStore(t)
	first := approvalFixture("cursor-a")
	second := approvalFixture("cursor-b")
	for _, approval := range []agentbridge.Approval{first, second} {
		createApprovalForTest(t, ctx, store, db, approval)
	}
	page, err := store.ListAllPending(ctx, time.Time{}, "", 1)
	if err != nil || len(page) != 1 || page[0].ID != first.ID {
		t.Fatalf("first page=%+v err=%v", page, err)
	}
	last := page[0]
	page, err = store.ListAllPending(ctx, last.RequestedAt, last.ID, 1)
	if err != nil || len(page) != 1 || page[0].ID != second.ID {
		t.Fatalf("second page=%+v err=%v", page, err)
	}
}

func TestAgentBridgeApprovalLookupBindingsAndWorkspaceFilter(t *testing.T) {
	ctx := context.Background()
	store, db := newAgentBridgeApprovalTestStore(t)
	a := approvalFixture("binding")
	createApprovalForTest(t, ctx, store, db, a)
	byStep, err := store.GetByStepID(ctx, a.StepID)
	if err != nil || byStep.ID != a.ID {
		t.Fatalf("GetByStepID: approval=%+v err=%v", byStep, err)
	}
	byTask, err := store.ListPendingByTask(ctx, a.TaskID)
	if err != nil || len(byTask) != 1 || byTask[0].SessionID != a.SessionID || byTask[0].AgentKey != a.AgentKey {
		t.Fatalf("ListPendingByTask: rows=%+v err=%v", byTask, err)
	}
	visible, err := store.ListPending(ctx, "default", a.RequestedAt, 10)
	if err != nil || len(visible) != 1 {
		t.Fatalf("ListPending default: rows=%+v err=%v", visible, err)
	}
	count, err := store.CountPending(ctx, "default", a.RequestedAt)
	if err != nil || count != 1 {
		t.Fatalf("CountPending default: count=%d err=%v", count, err)
	}
	expired, err := store.ListPending(ctx, "default", a.ExpiresAt, 10)
	if err != nil || len(expired) != 0 {
		t.Fatalf("ListPending expired: rows=%+v err=%v", expired, err)
	}
	hidden, err := store.ListPending(ctx, "other", a.RequestedAt, 10)
	if err != nil || len(hidden) != 0 {
		t.Fatalf("ListPending other leaked rows=%+v err=%v", hidden, err)
	}
}

func TestAgentBridgeApprovalRowLockWaitCannotApproveExpired(t *testing.T) {
	ctx := context.Background()
	store, db := newAgentBridgeApprovalTestStore(t)
	now, err := store.Now(ctx)
	if err != nil {
		t.Fatalf("database clock: %v", err)
	}
	a := approvalFixture("row-lock-expiry")
	a.ExpiresAt = now.Add(500 * time.Millisecond)
	createApprovalForTest(t, ctx, store, db, a)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin lock transaction: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT id FROM agent_bridge_approval WHERE id=$1 FOR UPDATE`, a.ID); err != nil {
		t.Fatalf("lock approval: %v", err)
	}
	decisionStarted := make(chan struct{})
	decisionDone := make(chan error, 1)
	go func() {
		close(decisionStarted)
		_, _, err := store.Decide(ctx, a.ID, agentbridge.ApprovalDecision{
			Status: agentbridge.ApprovalStatusApproved, ActorKey: "42", DecidedBy: "user:42", DecidedAt: a.RequestedAt,
		})
		decisionDone <- err
	}()
	<-decisionStarted
	time.Sleep(600 * time.Millisecond)
	if err := tx.Commit(); err != nil {
		t.Fatalf("unlock approval: %v", err)
	}
	if err := <-decisionDone; !errors.Is(err, agentbridge.ErrApprovalConflict) {
		t.Fatalf("decision after lock wait = %v, want expiry conflict", err)
	}
	stored, err := store.Get(ctx, a.ID)
	if err != nil || stored.Status != agentbridge.ApprovalStatusPending {
		t.Fatalf("approval after rejected lock-wait decision = %+v, err=%v", stored, err)
	}
	var audits int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM decision_records WHERE decision_key=$1`, a.DecisionKey).Scan(&audits); err != nil {
		t.Fatalf("count audits: %v", err)
	}
	if audits != 0 {
		t.Fatalf("expired lock-wait decision wrote %d audits", audits)
	}
}

func TestAgentBridgeApprovalRejectsSemanticallyDifferentDecisionKey(t *testing.T) {
	ctx := context.Background()
	store, db := newAgentBridgeApprovalTestStore(t)
	a := approvalFixture("decision-key-conflict")
	createApprovalForTest(t, ctx, store, db, a)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	existing := decision.Record{
		DecisionKey: a.DecisionKey, Category: decision.CategoryHITLApproval,
		Scenario: "different audit", Outcome: "rejected", ActorType: decision.ActorHuman, ActorKey: "99",
		RelatedEntities: []decision.EntityRef{{Type: "tool", Key: agentbridge.ToolExternalCoding}},
		SourceRef:       decision.SourceRef{TaskID: "other-task", SessionID: "other-session", StepID: "other-step"},
		Metadata:        map[string]any{"approval_id": "other-approval"}, WorkspaceID: "other",
		CreatedAt: now, UpdatedAt: now,
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin audit transaction: %v", err)
	}
	q := DialectPostgres.RenumberPlaceholders(`INSERT INTO decision_records (` + decisionRecordCols + `) VALUES (` + DialectPostgres.Placeholders(15) + `)`)
	stmt, err := tx.PrepareContext(ctx, q)
	if err != nil {
		_ = tx.Rollback()
		t.Fatalf("prepare audit insert: %v", err)
	}
	if err := execDecisionRecordInsert(ctx, stmt, existing); err != nil {
		_ = stmt.Close()
		_ = tx.Rollback()
		t.Fatalf("insert existing audit: %v", err)
	}
	_ = stmt.Close()
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit existing audit: %v", err)
	}
	if _, changed, err := store.Decide(ctx, a.ID, agentbridge.ApprovalDecision{
		Status: agentbridge.ApprovalStatusApproved, ActorKey: "42", DecidedBy: "user:42", DecidedAt: a.RequestedAt,
	}); changed || !errors.Is(err, agentbridge.ErrApprovalConflict) {
		t.Fatalf("semantic decision_key conflict changed=%v err=%v", changed, err)
	}
	stored, err := store.Get(ctx, a.ID)
	if err != nil || stored.Status != agentbridge.ApprovalStatusPending || stored.DecisionRecordID != nil {
		t.Fatalf("approval after semantic conflict = %+v, err=%v", stored, err)
	}
	var scenario string
	if err := db.QueryRowContext(ctx, `SELECT scenario FROM decision_records WHERE decision_key=$1`, a.DecisionKey).Scan(&scenario); err != nil {
		t.Fatalf("read existing audit: %v", err)
	}
	if scenario != existing.Scenario {
		t.Fatalf("existing audit was overwritten: %q", scenario)
	}
}

func TestAgentBridgeApprovalCancellingTaskRejectsHumanDecision(t *testing.T) {
	ctx := context.Background()
	store, db := newAgentBridgeApprovalTestStore(t)
	a := approvalFixture("task-cancelling")
	createApprovalForTest(t, ctx, store, db, a)
	if _, err := db.ExecContext(ctx, `UPDATE coding_tasks SET status=$1 WHERE id=$2`,
		string(agentbridge.StatusCancelling), a.TaskID); err != nil {
		t.Fatalf("cancel task: %v", err)
	}
	if _, changed, err := store.Decide(ctx, a.ID, agentbridge.ApprovalDecision{
		Status: agentbridge.ApprovalStatusApproved, ActorKey: "42", DecidedBy: "user:42", DecidedAt: a.RequestedAt,
	}); changed || !errors.Is(err, agentbridge.ErrApprovalConflict) {
		t.Fatalf("decision after cancellation changed=%v err=%v", changed, err)
	}
	stored, err := store.Get(ctx, a.ID)
	if err != nil || stored.Status != agentbridge.ApprovalStatusPending || stored.DecisionRecordID != nil {
		t.Fatalf("approval after cancelled-task decision = %+v, err=%v", stored, err)
	}
	var audits int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM decision_records WHERE decision_key=$1`, a.DecisionKey).Scan(&audits); err != nil {
		t.Fatalf("count audits: %v", err)
	}
	if audits != 0 {
		t.Fatalf("cancelled-task decision wrote %d audits", audits)
	}
}

func TestAgentBridgeApprovalTaskCancelCommitWinsConcurrentDecision(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	store, db := newAgentBridgeApprovalTestStore(t)
	a := approvalFixture("task-cancel-race")
	createApprovalForTest(t, ctx, store, db, a)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin task lock: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT id FROM coding_tasks WHERE id=$1 FOR UPDATE`, a.TaskID); err != nil {
		t.Fatalf("lock task: %v", err)
	}
	decisionStarted := make(chan struct{})
	decisionDone := make(chan error, 1)
	go func() {
		close(decisionStarted)
		_, _, err := store.Decide(ctx, a.ID, agentbridge.ApprovalDecision{
			Status: agentbridge.ApprovalStatusApproved, ActorKey: "42", DecidedBy: "user:42", DecidedAt: a.RequestedAt,
		})
		decisionDone <- err
	}()
	<-decisionStarted
	time.Sleep(150 * time.Millisecond)
	if _, err := tx.ExecContext(ctx, `UPDATE coding_tasks SET status=$1 WHERE id=$2`,
		string(agentbridge.StatusCancelling), a.TaskID); err != nil {
		t.Fatalf("commit cancellation: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit cancellation: %v", err)
	}
	select {
	case err := <-decisionDone:
		if !errors.Is(err, agentbridge.ErrApprovalConflict) {
			t.Fatalf("decision after cancellation commit = %v, want conflict", err)
		}
	case <-ctx.Done():
		t.Fatal("decision remained blocked after cancellation commit")
	}
	stored, err := store.Get(ctx, a.ID)
	if err != nil || stored.Status != agentbridge.ApprovalStatusPending || stored.DecisionRecordID != nil {
		t.Fatalf("approval after cancellation race = %+v, err=%v", stored, err)
	}
	var audits int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM decision_records WHERE decision_key=$1`, a.DecisionKey).Scan(&audits); err != nil {
		t.Fatalf("count audits: %v", err)
	}
	if audits != 0 {
		t.Fatalf("cancellation race wrote %d audits", audits)
	}
}
