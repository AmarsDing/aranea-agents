package data

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"aranea-agents/internal/biz/agentbridge"
	"aranea-agents/internal/biz/decision"
	"aranea-agents/pkg/apierror"
)

const agentBridgeApprovalColumns = `id, workspace_id, task_id, session_id, step_id, agent_key, title,
	options_json, status, decision_key, decision_record_id, requested_by, decided_by,
	requested_at, decided_at, expires_at, cancel_reason`

type agentBridgeApprovalRepo struct {
	data *Data
}

var _ agentbridge.ApprovalRepo = (*agentBridgeApprovalRepo)(nil)

func NewAgentBridgeApprovalRepo(data *Data) agentbridge.ApprovalRepo {
	if data == nil || data.RWDB() == nil {
		return nil
	}
	return &agentBridgeApprovalRepo{data: data}
}

func NewAgentBridgeApprovalRepoFromData(data *Data) agentbridge.ApprovalRepo {
	return NewAgentBridgeApprovalRepo(data)
}

func approvalClockSQL(d Dialect) string {
	if d == DialectPostgres {
		return "clock_timestamp()"
	}
	return "CURRENT_TIMESTAMP"
}

func (r *agentBridgeApprovalRepo) Now(ctx context.Context) (time.Time, error) {
	db, err := r.writeDB()
	if err != nil {
		return time.Time{}, err
	}
	var now time.Time
	if err := db.QueryRowContext(ctx, `SELECT `+approvalClockSQL(r.data.Dialect())).Scan(&now); err != nil {
		return time.Time{}, entErrToBizErr(err, "AGENT_BRIDGE_APPROVAL")
	}
	return now, nil
}

func (r *agentBridgeApprovalRepo) ListForThread(ctx context.Context, sessionID, workspaceID string, limit int) ([]agentbridge.Approval, error) {
	if limit <= 0 || limit > 200 {
		limit = 200
	}
	if _, err := r.writeDB(); err != nil {
		return nil, err
	}
	q := r.data.Dialect().RenumberPlaceholders(`SELECT ` + agentBridgeApprovalColumns + `
		FROM agent_bridge_approval WHERE session_id=? AND workspace_id=?
		ORDER BY requested_at DESC, id DESC LIMIT ?`)
	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, q, sessionID, workspaceID, limit)
	if err != nil {
		return nil, entErrToBizErr(err, "AGENT_BRIDGE_APPROVAL")
	}
	defer func() { _ = rows.Close() }()
	var out []agentbridge.Approval
	for rows.Next() {
		item, err := scanAgentBridgeApprovalRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, entErrToBizErr(rows.Err(), "AGENT_BRIDGE_APPROVAL")
}

func (r *agentBridgeApprovalRepo) Create(ctx context.Context, approval agentbridge.Approval) (agentbridge.Approval, error) {
	if err := approval.Validate(); err != nil {
		return agentbridge.Approval{}, err
	}
	db, err := r.writeDB()
	if err != nil {
		return agentbridge.Approval{}, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return agentbridge.Approval{}, entErrToBizErr(err, "AGENT_BRIDGE_APPROVAL")
	}
	defer func() { _ = tx.Rollback() }()
	d := r.data.Dialect()
	q := d.RenumberPlaceholders(`INSERT INTO agent_bridge_approval
		(id, workspace_id, task_id, session_id, step_id, agent_key, title, options_json,
		 status, decision_key, requested_by, requested_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?, ?, ?, ?)`)
	_, err = tx.ExecContext(ctx, q, approval.ID, approval.WorkspaceID, approval.TaskID,
		approval.SessionID, approval.StepID, approval.AgentKey, approval.Title,
		string(approval.OptionsJSON), approval.DecisionKey, approval.RequestedBy,
		approval.RequestedAt, approval.ExpiresAt)
	if err != nil {
		return agentbridge.Approval{}, entErrToBizErr(err, "AGENT_BRIDGE_APPROVAL")
	}
	stored, err := scanAgentBridgeApproval(tx, ctx, d.RenumberPlaceholders(`SELECT `+agentBridgeApprovalColumns+`
		FROM agent_bridge_approval WHERE id=?`), approval.ID)
	if err != nil {
		return agentbridge.Approval{}, err
	}
	if err := tx.Commit(); err != nil {
		return agentbridge.Approval{}, entErrToBizErr(err, "AGENT_BRIDGE_APPROVAL")
	}
	return stored, nil
}

func (r *agentBridgeApprovalRepo) Get(ctx context.Context, id string) (agentbridge.Approval, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return agentbridge.Approval{}, apierror.BadRequest("AGENT_BRIDGE_APPROVAL", "approval id is required")
	}
	if _, err := r.writeDB(); err != nil {
		return agentbridge.Approval{}, err
	}
	q := r.data.Dialect().RenumberPlaceholders(`SELECT ` + agentBridgeApprovalColumns + `
		FROM agent_bridge_approval WHERE id=?`)
	return scanAgentBridgeApproval(r.data.RWDB().ReadDB(ctx), ctx, q, id)
}

func (r *agentBridgeApprovalRepo) GetByStepID(ctx context.Context, stepID string) (agentbridge.Approval, error) {
	stepID = strings.TrimSpace(stepID)
	if stepID == "" {
		return agentbridge.Approval{}, apierror.BadRequest("AGENT_BRIDGE_APPROVAL", "step id is required")
	}
	if _, err := r.writeDB(); err != nil {
		return agentbridge.Approval{}, err
	}
	q := r.data.Dialect().RenumberPlaceholders(`SELECT ` + agentBridgeApprovalColumns + `
		FROM agent_bridge_approval WHERE step_id=?`)
	return scanAgentBridgeApproval(r.data.RWDB().ReadDB(ctx), ctx, q, stepID)
}

func (r *agentBridgeApprovalRepo) GetLatestByTask(ctx context.Context, taskID string) (agentbridge.Approval, error) {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return agentbridge.Approval{}, apierror.BadRequest("AGENT_BRIDGE_APPROVAL", "task id is required")
	}
	if _, err := r.writeDB(); err != nil {
		return agentbridge.Approval{}, err
	}
	q := r.data.Dialect().RenumberPlaceholders(`SELECT ` + agentBridgeApprovalColumns + `
		FROM agent_bridge_approval WHERE task_id=? ORDER BY requested_at DESC, id DESC LIMIT 1`)
	return scanAgentBridgeApproval(r.data.RWDB().ReadDB(ctx), ctx, q, taskID)
}

func (r *agentBridgeApprovalRepo) ListPendingByTask(ctx context.Context, taskID string) ([]agentbridge.Approval, error) {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return nil, apierror.BadRequest("AGENT_BRIDGE_APPROVAL", "task id is required")
	}
	if _, err := r.writeDB(); err != nil {
		return nil, err
	}
	q := r.data.Dialect().RenumberPlaceholders(`SELECT ` + agentBridgeApprovalColumns + `
		FROM agent_bridge_approval WHERE task_id=? AND status='pending' AND expires_at>clock_timestamp() ORDER BY requested_at ASC`)
	return scanAgentBridgeApprovals(r.data.RWDB().ReadDB(ctx), ctx, q, taskID)
}

func (r *agentBridgeApprovalRepo) ListPending(ctx context.Context, workspaceID string, now time.Time, limit int) ([]agentbridge.Approval, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	if _, err := r.writeDB(); err != nil {
		return nil, err
	}
	q := r.data.Dialect().RenumberPlaceholders(`SELECT ` + agentBridgeApprovalColumns + `
		FROM agent_bridge_approval WHERE workspace_id=? AND status='pending' AND expires_at>?
		ORDER BY requested_at DESC, id ASC LIMIT ?`)
	return scanAgentBridgeApprovals(r.data.RWDB().ReadDB(ctx), ctx, q, workspaceID, now, limit)
}

func (r *agentBridgeApprovalRepo) CountPending(ctx context.Context, workspaceID string, now time.Time) (int64, error) {
	if _, err := r.writeDB(); err != nil {
		return 0, err
	}
	q := `SELECT COUNT(*) FROM agent_bridge_approval WHERE workspace_id=? AND status='pending' AND expires_at>?`
	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, r.data.Dialect().RenumberPlaceholders(q), workspaceID, now)
	if err != nil {
		return 0, entErrToBizErr(err, "AGENT_BRIDGE_APPROVAL")
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, entErrToBizErr(rows.Err(), "AGENT_BRIDGE_APPROVAL")
	}
	var count int64
	if err := rows.Scan(&count); err != nil {
		return 0, entErrToBizErr(err, "AGENT_BRIDGE_APPROVAL")
	}
	if err := rows.Err(); err != nil {
		return 0, entErrToBizErr(err, "AGENT_BRIDGE_APPROVAL")
	}
	return count, nil
}

func (r *agentBridgeApprovalRepo) ListAllPending(ctx context.Context, after time.Time, afterID string, limit int) ([]agentbridge.Approval, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	if _, err := r.writeDB(); err != nil {
		return nil, err
	}
	args := []any{limit}
	where := "status='pending'"
	if !after.IsZero() {
		where += ` AND (requested_at>? OR (requested_at=? AND id>?))`
		args = []any{after, after, strings.TrimSpace(afterID), limit}
	}
	q := r.data.Dialect().RenumberPlaceholders(`SELECT ` + agentBridgeApprovalColumns + `
		FROM agent_bridge_approval WHERE ` + where + `
		ORDER BY requested_at ASC, id ASC LIMIT ?`)
	return scanAgentBridgeApprovals(r.data.RWDB().ReadDB(ctx), ctx, q, args...)
}

func (r *agentBridgeApprovalRepo) ListTerminalWithBlockedSteps(ctx context.Context, limit int) ([]agentbridge.Approval, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	db, err := r.writeDB()
	if err != nil {
		return nil, err
	}
	q := r.data.Dialect().RenumberPlaceholders(`SELECT a.id, a.workspace_id, a.task_id, a.session_id,
		a.step_id, a.agent_key, a.title, a.options_json, a.status, a.decision_key,
		a.decision_record_id, a.requested_by, a.decided_by, a.requested_at, a.decided_at,
		a.expires_at, a.cancel_reason
		FROM agent_bridge_approval a
		JOIN steps_v2 s ON s.id=a.step_id
		WHERE a.status IN ('approved', 'denied', 'cancelled', 'expired')
		  AND s.status='tool_blocked'
		ORDER BY a.decided_at ASC, a.id ASC LIMIT ?`)
	return scanAgentBridgeApprovals(db, ctx, q, limit)
}

func (r *agentBridgeApprovalRepo) Decide(ctx context.Context, id string, decision agentbridge.ApprovalDecision) (agentbridge.Approval, bool, error) {
	id = strings.TrimSpace(id)
	if id == "" || !decision.Status.IsTerminal() || strings.TrimSpace(decision.ActorKey) == "" || decision.DecidedAt.IsZero() {
		return agentbridge.Approval{}, false, apierror.BadRequest("AGENT_BRIDGE_APPROVAL", "invalid approval decision")
	}
	db, err := r.writeDB()
	if err != nil {
		return agentbridge.Approval{}, false, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return agentbridge.Approval{}, false, entErrToBizErr(err, "AGENT_BRIDGE_APPROVAL")
	}
	defer func() { _ = tx.Rollback() }()
	d := r.data.Dialect()
	approval, err := getAgentBridgeApprovalInTx(ctx, d, tx, id, true)
	if err != nil {
		return agentbridge.Approval{}, false, err
	}
	if approval.Status.IsTerminal() {
		if approval.Status != decision.Status {
			return approval, false, agentbridge.ErrApprovalConflict
		}
		return approval, false, nil
	}
	if approval.Status != agentbridge.ApprovalStatusPending {
		return agentbridge.Approval{}, false, agentbridge.ErrApprovalConflict
	}
	var now time.Time
	if err := tx.QueryRowContext(ctx, `SELECT `+approvalClockSQL(d)).Scan(&now); err != nil {
		return agentbridge.Approval{}, false, entErrToBizErr(err, "AGENT_BRIDGE_APPROVAL")
	}
	if (decision.Status == agentbridge.ApprovalStatusApproved || decision.Status == agentbridge.ApprovalStatusDenied) &&
		!now.Before(approval.ExpiresAt) {
		return agentbridge.Approval{}, false, agentbridge.ErrApprovalConflict
	}
	if decision.Status == agentbridge.ApprovalStatusApproved || decision.Status == agentbridge.ApprovalStatusDenied {
		taskQuery := `SELECT status FROM coding_tasks WHERE id=?`
		if d == DialectPostgres {
			taskQuery += ` FOR UPDATE`
		}
		var taskStatus string
		if err := tx.QueryRowContext(ctx, d.RenumberPlaceholders(taskQuery), approval.TaskID).Scan(&taskStatus); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return agentbridge.Approval{}, false, agentbridge.ErrApprovalConflict
			}
			return agentbridge.Approval{}, false, entErrToBizErr(err, "AGENT_BRIDGE_APPROVAL")
		}
		if taskStatus != string(agentbridge.StatusAwaitingApproval) {
			return agentbridge.Approval{}, false, agentbridge.ErrApprovalConflict
		}
	}
	decision.DecidedAt = now
	record, err := approval.DecisionRecord(decision)
	if err != nil {
		return agentbridge.Approval{}, false, err
	}
	recordID, err := insertAgentBridgeDecisionRecordInTx(ctx, d, tx, record)
	if err != nil {
		return agentbridge.Approval{}, false, err
	}
	approval.Status = decision.Status
	approval.DecisionRecordID = &recordID
	approval.DecidedBy = strings.TrimSpace(decision.DecidedBy)
	approval.DecidedAt = &decision.DecidedAt
	approval.CancelReason = strings.TrimSpace(decision.CancelReason)
	updateSQL := `UPDATE agent_bridge_approval
		SET status=?, decision_record_id=?, decided_by=?, decided_at=?, cancel_reason=? WHERE id=?`
	updateArgs := []any{approval.Status, recordID, approval.DecidedBy, approval.DecidedAt, approval.CancelReason, approval.ID}
	if decision.Status == agentbridge.ApprovalStatusApproved || decision.Status == agentbridge.ApprovalStatusDenied {
		updateSQL += ` AND expires_at>` + approvalClockSQL(d)
		updateSQL += ` AND EXISTS (
			SELECT 1 FROM coding_tasks
			WHERE coding_tasks.id=agent_bridge_approval.task_id AND coding_tasks.status=?
		)`
		updateArgs = append(updateArgs, string(agentbridge.StatusAwaitingApproval))
	}
	res, err := tx.ExecContext(ctx, d.RenumberPlaceholders(updateSQL), updateArgs...)
	if err != nil {
		return agentbridge.Approval{}, false, entErrToBizErr(err, "AGENT_BRIDGE_APPROVAL")
	}
	if n, rerr := res.RowsAffected(); rerr != nil || n != 1 {
		if rerr != nil {
			return agentbridge.Approval{}, false, entErrToBizErr(rerr, "AGENT_BRIDGE_APPROVAL")
		}
		return agentbridge.Approval{}, false, agentbridge.ErrApprovalConflict
	}
	if err := tx.Commit(); err != nil {
		return agentbridge.Approval{}, false, entErrToBizErr(err, "AGENT_BRIDGE_APPROVAL")
	}
	return approval, true, nil
}

func (r *agentBridgeApprovalRepo) Expire(ctx context.Context, id string, now time.Time) (agentbridge.Approval, bool, error) {
	return r.Decide(ctx, id, agentbridge.ApprovalDecision{
		Status:       agentbridge.ApprovalStatusExpired,
		ActorKey:     "system",
		DecidedBy:    "system:approval_timeout",
		DecidedAt:    now,
		CancelReason: "approval_timeout",
	})
}

func (r *agentBridgeApprovalRepo) ExpirePending(ctx context.Context, now time.Time, limit int) ([]agentbridge.Approval, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	if _, err := r.writeDB(); err != nil {
		return nil, err
	}
	q := r.data.Dialect().RenumberPlaceholders(`SELECT id FROM agent_bridge_approval
		WHERE status='pending' AND expires_at<=? ORDER BY expires_at ASC LIMIT ?`)
	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, q, now, limit)
	if err != nil {
		return nil, entErrToBizErr(err, "AGENT_BRIDGE_APPROVAL")
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, entErrToBizErr(err, "AGENT_BRIDGE_APPROVAL")
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, entErrToBizErr(err, "AGENT_BRIDGE_APPROVAL")
	}
	if err := rows.Close(); err != nil {
		return nil, entErrToBizErr(err, "AGENT_BRIDGE_APPROVAL")
	}
	expired := make([]agentbridge.Approval, 0, len(ids))
	for _, id := range ids {
		approval, changed, err := r.Expire(ctx, id, now)
		if err != nil {
			return nil, err
		}
		if changed {
			expired = append(expired, approval)
		}
	}
	return expired, nil
}

func (r *agentBridgeApprovalRepo) writeDB() (*sql.DB, error) {
	if r == nil || r.data == nil || r.data.RWDB() == nil {
		return nil, apierror.Unavailable("AGENT_BRIDGE_APPROVAL", "approval store unavailable")
	}
	return r.data.RWDB().WriteHandle(), nil
}

func getAgentBridgeApprovalInTx(ctx context.Context, d Dialect, tx *sql.Tx, id string, lock bool) (agentbridge.Approval, error) {
	q := `SELECT ` + agentBridgeApprovalColumns + ` FROM agent_bridge_approval WHERE id=?`
	if lock && d == DialectPostgres {
		q += " FOR UPDATE"
	}
	return scanAgentBridgeApproval(tx, ctx, d.RenumberPlaceholders(q), id)
}

type agentBridgeApprovalQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func scanAgentBridgeApproval(db agentBridgeApprovalQuerier, ctx context.Context, q string, args ...any) (agentbridge.Approval, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return agentbridge.Approval{}, entErrToBizErr(err, "AGENT_BRIDGE_APPROVAL")
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return agentbridge.Approval{}, entErrToBizErr(err, "AGENT_BRIDGE_APPROVAL")
		}
		return agentbridge.Approval{}, agentbridge.ErrApprovalNotFound
	}
	approval, err := scanAgentBridgeApprovalRow(rows)
	if err != nil {
		return agentbridge.Approval{}, err
	}
	if rows.Next() {
		return agentbridge.Approval{}, apierror.Internal("AGENT_BRIDGE_APPROVAL", "approval lookup returned multiple rows")
	}
	return approval, rows.Err()
}

func scanAgentBridgeApprovals(db agentBridgeApprovalQuerier, ctx context.Context, q string, args ...any) ([]agentbridge.Approval, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, entErrToBizErr(err, "AGENT_BRIDGE_APPROVAL")
	}
	defer rows.Close()
	out := make([]agentbridge.Approval, 0)
	for rows.Next() {
		approval, err := scanAgentBridgeApprovalRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, approval)
	}
	if err := rows.Err(); err != nil {
		return nil, entErrToBizErr(err, "AGENT_BRIDGE_APPROVAL")
	}
	return out, nil
}

func scanAgentBridgeApprovalRow(rows *sql.Rows) (agentbridge.Approval, error) {
	var approval agentbridge.Approval
	var options []byte
	var recordID sql.NullInt64
	var decidedBy sql.NullString
	var requestedAt, expiresAt, decidedAt any
	if err := rows.Scan(&approval.ID, &approval.WorkspaceID, &approval.TaskID, &approval.SessionID,
		&approval.StepID, &approval.AgentKey, &approval.Title, &options, &approval.Status,
		&approval.DecisionKey, &recordID, &approval.RequestedBy, &decidedBy,
		&requestedAt, &decidedAt, &expiresAt, &approval.CancelReason); err != nil {
		return agentbridge.Approval{}, entErrToBizErr(err, "AGENT_BRIDGE_APPROVAL")
	}
	var err error
	if approval.RequestedAt, err = approvalTime(requestedAt); err != nil {
		return agentbridge.Approval{}, err
	}
	if approval.ExpiresAt, err = approvalTime(expiresAt); err != nil {
		return agentbridge.Approval{}, err
	}
	if decidedAt != nil {
		parsed, err := approvalTime(decidedAt)
		if err != nil {
			return agentbridge.Approval{}, err
		}
		approval.DecidedAt = &parsed
	}
	if recordID.Valid {
		value := recordID.Int64
		approval.DecisionRecordID = &value
	}
	if decidedBy.Valid {
		approval.DecidedBy = decidedBy.String
	}
	approval.OptionsJSON = options
	return approval, nil
}

func approvalTime(value any) (time.Time, error) {
	switch v := value.(type) {
	case time.Time:
		return v, nil
	case string:
		return parseRFC3339Loose(v), nil
	case []byte:
		return parseRFC3339Loose(string(v)), nil
	default:
		return time.Time{}, fmt.Errorf("agentbridge approval: unsupported timestamp %T", value)
	}
}

func insertAgentBridgeDecisionRecordInTx(ctx context.Context, d Dialect, tx *sql.Tx, rec decision.Record) (int64, error) {
	q := d.BuildInsertOrIgnore("decision_records", decisionRecordCols, d.Placeholders(15), "decision_key")
	stmt, err := tx.PrepareContext(ctx, q)
	if err != nil {
		return 0, entErrToBizErr(err, "AGENT_BRIDGE_APPROVAL")
	}
	defer stmt.Close()
	if err := execDecisionRecordInsert(ctx, stmt, rec); err != nil {
		return 0, err
	}
	stored, err := scanDecisionRecord(tx.QueryRowContext(ctx, d.RenumberPlaceholders(
		`SELECT `+decisionRecordSelectCols+` FROM decision_records WHERE decision_key=?`), rec.DecisionKey))
	if errors.Is(err, sql.ErrNoRows) {
		return 0, apierror.Internal("AGENT_BRIDGE_APPROVAL", "decision audit insert did not persist")
	}
	if err != nil {
		return 0, entErrToBizErr(err, "AGENT_BRIDGE_APPROVAL")
	}
	expected := rec
	expected.ID = stored.ID
	if !reflect.DeepEqual(expected, *stored) {
		return 0, agentbridge.ErrApprovalConflict
	}
	return stored.ID, nil
}
