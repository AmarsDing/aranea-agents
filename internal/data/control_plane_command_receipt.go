package data

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/pkg/apierror"

	"github.com/google/uuid"
)

const (
	defaultCommandClaimLimit = 20
	maxCommandClaimLimit     = 100
	maxCommandErrorLength    = 512
	commandReceiptColumns    = `id, session_id, request_id, request_hash, intent_json, command_type,
		aggregate_id, status, intent_event_seq, result_event_seq, error, dispatch_attempts, accepted_at, updated_at, dispatch_token`
)

type commandReceiptRepo struct {
	data *Data
}

var _ biz.CommandStore = (*commandReceiptRepo)(nil)

func NewCommandReceiptRepo(data *Data) biz.CommandStore {
	if data == nil || data.RWDB() == nil {
		return nil
	}
	return &commandReceiptRepo{data: data}
}

func NewCommandReceiptRepoFromData(data *Data) biz.CommandStore {
	return NewCommandReceiptRepo(data)
}

func (r *commandReceiptRepo) Accept(ctx context.Context, intent biz.CommandIntent, build biz.CommandEventBuilder) (biz.CommandReceipt, bool, error) {
	intent = intent.Canonicalize()
	if err := intent.Validate(); err != nil {
		return biz.CommandReceipt{}, false, err
	}
	if build == nil {
		return biz.CommandReceipt{}, false, apierror.BadRequest("CONTROL_PLANE", "command intent builder is required")
	}
	db, err := r.writeDB()
	if err != nil {
		return biz.CommandReceipt{}, false, err
	}
	intentJSON, err := intent.CanonicalJSON()
	if err != nil {
		return biz.CommandReceipt{}, false, err
	}
	requestHash := biz.HashCommandIntent(intentJSON)
	now := time.Now().UTC()
	receipt := biz.CommandReceipt{
		ID:          uuid.NewString(),
		SessionID:   intent.SessionID,
		RequestID:   intent.RequestID,
		RequestHash: requestHash,
		IntentJSON:  intentJSON,
		Type:        intent.Type,
		AggregateID: intent.AggregateID,
		Status:      biz.CommandStatusAccepted,
		AcceptedAt:  now,
		UpdatedAt:   now,
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return biz.CommandReceipt{}, false, entErrToBizErr(err, "CONTROL_PLANE")
	}
	defer func() { _ = tx.Rollback() }()
	d := r.data.Dialect()
	res, err := tx.ExecContext(ctx, d.RenumberPlaceholders(
		`INSERT INTO control_plane_command_receipt
		 (id, session_id, request_id, request_hash, intent_json, command_type, aggregate_id, status, accepted_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, 'accepted', ?, ?)
		 ON CONFLICT (session_id, request_id) DO NOTHING`),
		receipt.ID, receipt.SessionID, receipt.RequestID, receipt.RequestHash, receipt.IntentJSON,
		receipt.Type, receipt.AggregateID, now, now,
	)
	if err != nil {
		return biz.CommandReceipt{}, false, entErrToBizErr(err, "CONTROL_PLANE")
	}
	n, rerr := res.RowsAffected()
	if rerr != nil {
		return biz.CommandReceipt{}, false, entErrToBizErr(rerr, "CONTROL_PLANE")
	}
	if n == 0 {
		existing, gerr := getCommandReceiptInTx(ctx, d, tx, receipt.SessionID, receipt.RequestID)
		if gerr != nil {
			return biz.CommandReceipt{}, false, gerr
		}
		if existing.RequestHash != requestHash {
			return biz.CommandReceipt{}, false, biz.ErrCommandReceiptConflict
		}
		return existing, true, nil
	}
	if n != 1 {
		return biz.CommandReceipt{}, false, apierror.Internal("CONTROL_PLANE", "command receipt insert returned an unexpected row count")
	}
	for attempt := 0; attempt < maxOutboxSeqAllocAttempts; attempt++ {
		conflict, seq, allocErr := insertAllocatingSeqInTx(ctx, d, tx, receipt.SessionID, func(seq int64) (biz.EventDeliveryOutboxRow, error) {
			receipt.IntentEventSeq = seq
			return build(receipt, seq)
		})
		if allocErr == nil {
			receipt.IntentEventSeq = seq
			break
		}
		if !conflict {
			return biz.CommandReceipt{}, false, allocErr
		}
		if bumpErr := bumpSessionSeqCounterPastWatermarkInTx(ctx, d, tx, receipt.SessionID); bumpErr != nil {
			return biz.CommandReceipt{}, false, bumpErr
		}
		if attempt == maxOutboxSeqAllocAttempts-1 {
			return biz.CommandReceipt{}, false, allocErr
		}
	}
	updated, err := tx.ExecContext(ctx, d.RenumberPlaceholders(
		`UPDATE control_plane_command_receipt SET intent_event_seq=?, updated_at=? WHERE id=?`),
		receipt.IntentEventSeq, now, receipt.ID,
	)
	if err != nil {
		return biz.CommandReceipt{}, false, entErrToBizErr(err, "CONTROL_PLANE")
	}
	if n, rerr := updated.RowsAffected(); rerr != nil || n != 1 {
		if rerr != nil {
			return biz.CommandReceipt{}, false, entErrToBizErr(rerr, "CONTROL_PLANE")
		}
		return biz.CommandReceipt{}, false, apierror.Internal("CONTROL_PLANE", "command receipt intent update returned an unexpected row count")
	}
	if err := ctx.Err(); err != nil {
		return biz.CommandReceipt{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return biz.CommandReceipt{}, false, entErrToBizErr(err, "CONTROL_PLANE")
	}
	return receipt, false, nil
}

func (r *commandReceiptRepo) Get(ctx context.Context, sessionID, requestID string) (biz.CommandReceipt, error) {
	sessionID, requestID = strings.TrimSpace(sessionID), strings.TrimSpace(requestID)
	if sessionID == "" || requestID == "" {
		return biz.CommandReceipt{}, apierror.BadRequest("CONTROL_PLANE", "session_id and request_id are required")
	}
	if r == nil || r.data == nil || r.data.RWDB() == nil {
		return biz.CommandReceipt{}, apierror.Unavailable("CONTROL_PLANE", "command receipt store unavailable")
	}
	q := r.data.Dialect().RenumberPlaceholders(`SELECT ` + commandReceiptColumns + ` FROM control_plane_command_receipt WHERE session_id=? AND request_id=?`)
	receipt, err := scanCommandReceipt(r.data.RWDB().ReadDB(ctx), ctx, q, sessionID, requestID)
	if errors.Is(err, sql.ErrNoRows) || apierror.IsCode(err, apierror.CodeNotFound) {
		return biz.CommandReceipt{}, biz.ErrCommandReceiptNotFound
	}
	return receipt, err
}

func (r *commandReceiptRepo) GetByID(ctx context.Context, id string) (biz.CommandReceipt, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return biz.CommandReceipt{}, apierror.BadRequest("CONTROL_PLANE", "receipt id is required")
	}
	if r == nil || r.data == nil || r.data.RWDB() == nil {
		return biz.CommandReceipt{}, apierror.Unavailable("CONTROL_PLANE", "command receipt store unavailable")
	}
	q := r.data.Dialect().RenumberPlaceholders(`SELECT ` + commandReceiptColumns + ` FROM control_plane_command_receipt WHERE id=?`)
	receipt, err := scanCommandReceipt(r.data.RWDB().ReadDB(ctx), ctx, q, id)
	if errors.Is(err, sql.ErrNoRows) || apierror.IsCode(err, apierror.CodeNotFound) {
		return biz.CommandReceipt{}, biz.ErrCommandReceiptNotFound
	}
	return receipt, err
}

func (r *commandReceiptRepo) Complete(ctx context.Context, id, token string, result biz.CommandResult, build biz.CommandEventBuilder) (biz.CommandReceipt, bool, error) {
	result.AggregateID = strings.TrimSpace(result.AggregateID)
	if err := result.Validate(); err != nil {
		return biz.CommandReceipt{}, false, err
	}
	return r.finish(ctx, id, token, biz.CommandStatusCompleted, "", true, &result, build)
}

func (r *commandReceiptRepo) Fail(ctx context.Context, id, token, errorSummary string, build biz.CommandEventBuilder) (biz.CommandReceipt, bool, error) {
	return r.finish(ctx, id, token, biz.CommandStatusFailed, errorSummary, true, nil, build)
}

func (r *commandReceiptRepo) Reject(ctx context.Context, id, errorSummary string, build biz.CommandEventBuilder) (biz.CommandReceipt, bool, error) {
	return r.finish(ctx, id, "", biz.CommandStatusRejected, errorSummary, false, nil, build)
}

func (r *commandReceiptRepo) finish(ctx context.Context, id, token string, status biz.CommandStatus, errorSummary string, requireToken bool, result *biz.CommandResult, build biz.CommandEventBuilder) (biz.CommandReceipt, bool, error) {
	id = strings.TrimSpace(id)
	if id == "" || build == nil || (requireToken && strings.TrimSpace(token) == "") {
		return biz.CommandReceipt{}, false, apierror.BadRequest("CONTROL_PLANE", "receipt id, dispatch token and event builder are required")
	}
	if !status.IsTerminal() {
		return biz.CommandReceipt{}, false, apierror.BadRequest("CONTROL_PLANE", "command terminal status is invalid")
	}
	db, err := r.writeDB()
	if err != nil {
		return biz.CommandReceipt{}, false, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return biz.CommandReceipt{}, false, entErrToBizErr(err, "CONTROL_PLANE")
	}
	defer func() { _ = tx.Rollback() }()
	d := r.data.Dialect()
	receipt, currentToken, attempts, err := getCommandReceiptForUpdateInTx(ctx, d, tx, id)
	if err != nil {
		return biz.CommandReceipt{}, false, err
	}
	if receipt.Status == status {
		return receipt, false, nil
	}
	if receipt.Status != biz.CommandStatusAccepted || (requireToken && currentToken != token) || (!requireToken && attempts != 0) {
		return biz.CommandReceipt{}, false, biz.ErrCommandReceiptConflict
	}
	errorSummary = summarizeCommandError(errorSummary)
	if result != nil && result.AggregateID != "" {
		receipt.AggregateID = result.AggregateID
	}
	receipt.Status = status
	receipt.Error = errorSummary
	for attempt := 0; attempt < maxOutboxSeqAllocAttempts; attempt++ {
		conflict, seq, allocErr := insertAllocatingSeqInTx(ctx, d, tx, receipt.SessionID, func(seq int64) (biz.EventDeliveryOutboxRow, error) {
			receipt.ResultEventSeq = seq
			return build(receipt, seq)
		})
		if allocErr == nil {
			receipt.ResultEventSeq = seq
			break
		}
		if !conflict {
			return biz.CommandReceipt{}, false, allocErr
		}
		if bumpErr := bumpSessionSeqCounterPastWatermarkInTx(ctx, d, tx, receipt.SessionID); bumpErr != nil {
			return biz.CommandReceipt{}, false, bumpErr
		}
		if attempt == maxOutboxSeqAllocAttempts-1 {
			return biz.CommandReceipt{}, false, allocErr
		}
	}
	now := time.Now().UTC()
	receipt.UpdatedAt = now
	updateSQL := `UPDATE control_plane_command_receipt
	 SET status=?, aggregate_id=?, result_event_seq=?, error=?, dispatch_token='', dispatch_lease_until=NULL, updated_at=clock_timestamp()
	 WHERE id=? AND status='accepted' AND `
	args := []any{status, receipt.AggregateID, receipt.ResultEventSeq, errorSummary, id}
	if requireToken {
		updateSQL += `dispatch_token=? AND dispatch_lease_until>clock_timestamp()`
		args = append(args, token)
	} else {
		updateSQL += `dispatch_attempts=0`
	}
	updated, err := tx.ExecContext(ctx, d.RenumberPlaceholders(updateSQL), args...)
	if err != nil {
		return biz.CommandReceipt{}, false, entErrToBizErr(err, "CONTROL_PLANE")
	}
	if n, rerr := updated.RowsAffected(); rerr != nil || n != 1 {
		if rerr != nil {
			return biz.CommandReceipt{}, false, entErrToBizErr(rerr, "CONTROL_PLANE")
		}
		return biz.CommandReceipt{}, false, biz.ErrCommandReceiptConflict
	}
	if err := ctx.Err(); err != nil {
		return biz.CommandReceipt{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return biz.CommandReceipt{}, false, entErrToBizErr(err, "CONTROL_PLANE")
	}
	return receipt, true, nil
}

func (r *commandReceiptRepo) Claim(ctx context.Context, workerID string, types []biz.CommandType, leaseTTL time.Duration, limit int) ([]biz.CommandDispatch, error) {
	workerID = strings.TrimSpace(workerID)
	if workerID == "" || len(workerID) > 128 {
		return nil, apierror.BadRequest("CONTROL_PLANE", "worker id is required and must be at most 128 characters")
	}
	if len(types) == 0 {
		return nil, nil
	}
	if len(types) > 64 {
		return nil, apierror.BadRequest("CONTROL_PLANE", "too many command types in one claim")
	}
	seen := make(map[biz.CommandType]struct{}, len(types))
	args := make([]any, 0, len(types)+4)
	placeholders := make([]string, 0, len(types))
	for _, commandType := range types {
		commandType = biz.CommandType(strings.TrimSpace(string(commandType)))
		if commandType == "" {
			return nil, apierror.BadRequest("CONTROL_PLANE", "command type filter is required")
		}
		if _, ok := seen[commandType]; ok {
			continue
		}
		seen[commandType] = struct{}{}
		placeholders = append(placeholders, "?")
		args = append(args, commandType)
	}
	if leaseTTL <= 0 {
		return nil, apierror.BadRequest("CONTROL_PLANE", "command dispatch lease duration must be positive")
	}
	if limit <= 0 {
		limit = defaultCommandClaimLimit
	} else if limit > maxCommandClaimLimit {
		limit = maxCommandClaimLimit
	}
	db, err := r.writeDB()
	if err != nil {
		return nil, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, entErrToBizErr(err, "CONTROL_PLANE")
	}
	defer func() { _ = tx.Rollback() }()
	q := r.data.Dialect().RenumberPlaceholders(
		`WITH picked AS (
		   SELECT id FROM control_plane_command_receipt
		   WHERE status='accepted' AND command_type IN (` + strings.Join(placeholders, ",") + `)
		     AND (dispatch_lease_until IS NULL OR dispatch_lease_until<=clock_timestamp())
		   ORDER BY accepted_at ASC
		   LIMIT ?
		   FOR UPDATE SKIP LOCKED
		 )
		 UPDATE control_plane_command_receipt AS r
		 SET dispatch_attempts=r.dispatch_attempts+1,
		     dispatch_token=gen_random_uuid()::text,
		     dispatch_lease_until=clock_timestamp()+(? * INTERVAL '1 second'), updated_at=clock_timestamp()
		 FROM picked
		 WHERE r.id=picked.id
		 RETURNING r.id, r.session_id, r.request_id, r.request_hash, r.intent_json, r.command_type,
		   r.aggregate_id, r.status, r.intent_event_seq, r.result_event_seq, r.error,
		   r.dispatch_attempts, r.accepted_at, r.updated_at, r.dispatch_token`)
	args = append(args, limit, float64(leaseTTL)/float64(time.Second))
	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, entErrToBizErr(err, "CONTROL_PLANE")
	}
	claims := make([]biz.CommandDispatch, 0, limit)
	for rows.Next() {
		receipt, token, err := scanCommandReceiptWithScanner(rows.Scan)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		intent, err := biz.DecodeCommandIntent(receipt.IntentJSON)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		claims = append(claims, biz.CommandDispatch{Receipt: receipt, Intent: intent, Token: token})
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, entErrToBizErr(err, "CONTROL_PLANE")
	}
	if err := rows.Close(); err != nil {
		return nil, entErrToBizErr(err, "CONTROL_PLANE")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, entErrToBizErr(err, "CONTROL_PLANE")
	}
	return claims, nil
}

func (r *commandReceiptRepo) ValidateDispatch(ctx context.Context, id, token string) (biz.CommandDispatch, bool, error) {
	id, token = strings.TrimSpace(id), strings.TrimSpace(token)
	if id == "" || token == "" {
		return biz.CommandDispatch{}, false, apierror.BadRequest("CONTROL_PLANE", "receipt id and dispatch token are required")
	}
	db, err := r.writeDB()
	if err != nil {
		return biz.CommandDispatch{}, false, err
	}
	q := r.data.Dialect().RenumberPlaceholders(`SELECT ` + commandReceiptColumns + ` FROM control_plane_command_receipt
	 WHERE id=? AND dispatch_token=? AND status='accepted' AND dispatch_lease_until>clock_timestamp()`)
	receipt, err := scanCommandReceipt(db, ctx, q, id, token)
	if errors.Is(err, sql.ErrNoRows) {
		return biz.CommandDispatch{}, false, nil
	}
	if err != nil {
		return biz.CommandDispatch{}, false, err
	}
	intent, err := biz.DecodeCommandIntent(receipt.IntentJSON)
	if err != nil {
		return biz.CommandDispatch{}, false, err
	}
	if receipt.RequestHash != biz.HashCommandIntent(receipt.IntentJSON) || receipt.IntentEventSeq <= 0 || receipt.DispatchAttempts <= 0 ||
		receipt.SessionID != intent.SessionID || receipt.RequestID != intent.RequestID || receipt.Type != intent.Type || receipt.AggregateID != intent.AggregateID {
		return biz.CommandDispatch{}, false, apierror.Internal("CONTROL_PLANE", "stored command dispatch does not match its receipt")
	}
	return biz.CommandDispatch{Receipt: receipt, Intent: intent, Token: token}, true, nil
}

func (r *commandReceiptRepo) Renew(ctx context.Context, id, token string, leaseTTL time.Duration) (bool, error) {
	id, token = strings.TrimSpace(id), strings.TrimSpace(token)
	if id == "" || token == "" || leaseTTL <= 0 {
		return false, apierror.BadRequest("CONTROL_PLANE", "receipt id, token and positive lease duration are required")
	}
	if r == nil || r.data == nil || r.data.RWDB() == nil {
		return false, apierror.Unavailable("CONTROL_PLANE", "command receipt store unavailable")
	}
	res, err := r.data.RWDB().WriteDB(ctx).ExecContext(ctx, r.data.Dialect().RenumberPlaceholders(
		`UPDATE control_plane_command_receipt
		 SET dispatch_lease_until=GREATEST(dispatch_lease_until, clock_timestamp())+(? * INTERVAL '1 second'), updated_at=clock_timestamp()
		 WHERE id=? AND dispatch_token=? AND status='accepted' AND dispatch_lease_until>clock_timestamp()`),
		float64(leaseTTL)/float64(time.Second), id, token,
	)
	if err != nil {
		return false, entErrToBizErr(err, "CONTROL_PLANE")
	}
	n, err := res.RowsAffected()
	return n > 0, entErrToBizErr(err, "CONTROL_PLANE")
}

func (r *commandReceiptRepo) writeDB() (*sql.DB, error) {
	if r == nil || r.data == nil || r.data.RWDB() == nil || r.data.RWDB().WriteHandle() == nil {
		return nil, apierror.Unavailable("CONTROL_PLANE", "command receipt store unavailable")
	}
	return r.data.RWDB().WriteHandle(), nil
}

func getCommandReceiptInTx(ctx context.Context, d Dialect, tx *sql.Tx, sessionID, requestID string) (biz.CommandReceipt, error) {
	q := d.RenumberPlaceholders(`SELECT ` + commandReceiptColumns + ` FROM control_plane_command_receipt WHERE session_id=? AND request_id=?`)
	receipt, err := scanCommandReceipt(tx, ctx, q, sessionID, requestID)
	if errors.Is(err, sql.ErrNoRows) || apierror.IsCode(err, apierror.CodeNotFound) {
		return biz.CommandReceipt{}, biz.ErrCommandReceiptNotFound
	}
	return receipt, err
}

func getCommandReceiptForUpdateInTx(ctx context.Context, d Dialect, tx *sql.Tx, id string) (biz.CommandReceipt, string, int, error) {
	q := d.RenumberPlaceholders(`SELECT ` + commandReceiptColumns + ` FROM control_plane_command_receipt WHERE id=? FOR UPDATE`)
	receipt, token, err := scanCommandReceiptWithScanner(tx.QueryRowContext(ctx, q, id).Scan)
	if errors.Is(err, sql.ErrNoRows) || apierror.IsCode(err, apierror.CodeNotFound) {
		return biz.CommandReceipt{}, "", 0, biz.ErrCommandReceiptNotFound
	}
	return receipt, token, receipt.DispatchAttempts, err
}

type commandReceiptQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func scanCommandReceipt(db commandReceiptQuerier, ctx context.Context, query string, args ...any) (biz.CommandReceipt, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return biz.CommandReceipt{}, entErrToBizErr(err, "CONTROL_PLANE")
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return biz.CommandReceipt{}, entErrToBizErr(err, "CONTROL_PLANE")
		}
		return biz.CommandReceipt{}, sql.ErrNoRows
	}
	receipt, _, err := scanCommandReceiptWithScanner(rows.Scan)
	if err != nil {
		return biz.CommandReceipt{}, err
	}
	if err := rows.Err(); err != nil {
		return biz.CommandReceipt{}, entErrToBizErr(err, "CONTROL_PLANE")
	}
	return receipt, nil
}

func scanCommandReceiptWithScanner(scan func(...any) error) (biz.CommandReceipt, string, error) {
	var receipt biz.CommandReceipt
	var token string
	if err := scan(
		&receipt.ID, &receipt.SessionID, &receipt.RequestID, &receipt.RequestHash, &receipt.IntentJSON,
		&receipt.Type, &receipt.AggregateID, &receipt.Status, &receipt.IntentEventSeq, &receipt.ResultEventSeq,
		&receipt.Error, &receipt.DispatchAttempts, &receipt.AcceptedAt, &receipt.UpdatedAt, &token,
	); err != nil {
		return biz.CommandReceipt{}, "", entErrToBizErr(err, "CONTROL_PLANE")
	}
	return receipt, token, nil
}

func summarizeCommandError(summary string) string {
	summary = strings.TrimSpace(summary)
	runes := []rune(summary)
	if len(runes) > maxCommandErrorLength {
		summary = string(runes[:maxCommandErrorLength])
	}
	return summary
}
