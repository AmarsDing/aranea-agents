package data

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/google/uuid"

	"aranea-agents/internal/biz/fleet"
	"aranea-agents/pkg/apierror"
)

// ============================================================================
// Harness 多任务运行台状态存储（DDL 迁移 20261332：fleet_records 单表 JSON 文档）。
// 查询走 RWDB().ReadDB/WriteDB（事务感知），upsert 用 ON CONFLICT DO UPDATE。
// ============================================================================

type fleetStore struct {
	data *Data
}

var _ fleet.Store = (*fleetStore)(nil)

// NewFleetStore 装配运行台存储；d 为空返回 nil（运行台停用）。
func NewFleetStore(d *Data) fleet.Store {
	if d == nil {
		return nil
	}
	return &fleetStore{data: d}
}

func (s *fleetStore) Put(ctx context.Context, kind, id string, doc []byte) error {
	db := s.data.RWDB().WriteDB(ctx)
	if db == nil {
		return apierror.Internal("FLEET", "repository unavailable")
	}
	_, err := db.ExecContext(ctx, s.data.Dialect().RenumberPlaceholders(`INSERT INTO fleet_records (kind, id, data, created_at, updated_at)
		VALUES (?, ?, ?, NOW(), NOW())
		ON CONFLICT (kind, id) DO UPDATE SET data = EXCLUDED.data, updated_at = NOW()`), kind, id, string(doc))
	return entErrToBizErr(err, "FLEET")
}

// BeginCodingReviewHandoff reopens the same task and records the repair intent atomically.
func (s *fleetStore) BeginCodingReviewHandoff(ctx context.Context, taskID, projectID, previousID string, handoff fleet.ReviewHandoff) error {
	return s.data.ExecInTx(ctx, func(txCtx context.Context) error {
		db := s.data.RWDB().WriteDB(txCtx)
		dialect := s.data.Dialect()
		rows, err := db.QueryContext(txCtx, dialect.RenumberPlaceholders(`
			UPDATE coding_tasks SET review_status='rework', updated_at=?
			WHERE id=? AND project_id=? AND status='done' AND review_status IN ('','approved','rework')
			RETURNING review_evidence_id, reviewed_at
		`), nowRFC3339(), taskID, projectID)
		if err != nil {
			return err
		}
		found, err := scanFleetReviewRow(rows, &handoff.PreviousEvidenceID, &handoff.PreviousReviewedAt)
		if err != nil {
			return err
		}
		if !found {
			return apierror.Conflict("FLEET", "编码任务当前无法送修")
		}
		raw, err := json.Marshal(handoff)
		if err != nil {
			return err
		}
		res, err := db.ExecContext(txCtx, dialect.RenumberPlaceholders(`
			INSERT INTO fleet_records (kind,id,data)
			SELECT 'review_handoff',?,? WHERE ?='' OR EXISTS (
				SELECT 1 FROM fleet_records WHERE kind='review_handoff' AND id=? AND data::jsonb->>'id'=?
			)
			ON CONFLICT (kind,id) DO UPDATE SET data=EXCLUDED.data, updated_at=NOW()
			WHERE fleet_records.data::jsonb->>'id'=?
		`), handoff.WorkspaceID, string(raw), previousID, handoff.WorkspaceID, previousID, previousID)
		if err != nil {
			return err
		}
		if count, err := res.RowsAffected(); err != nil || count != 1 {
			if err != nil {
				return err
			}
			return apierror.Conflict("FLEET", "送修轮次已变化，请刷新")
		}
		return s.Put(txCtx, "review_round", handoff.ID, raw)
	})
}

func (s *fleetStore) SettleCodingReviewHandoff(ctx context.Context, handoff fleet.ReviewHandoff) error {
	raw, err := json.Marshal(handoff)
	if err != nil {
		return err
	}
	return s.data.ExecInTx(ctx, func(txCtx context.Context) error {
		db := s.data.RWDB().WriteDB(txCtx)
		var updated string
		rows, err := db.QueryContext(txCtx, s.data.Dialect().RenumberPlaceholders(`
			UPDATE fleet_records SET data=(data::jsonb || ?::jsonb)::text, updated_at=NOW()
			WHERE kind='review_handoff' AND id=? AND data::jsonb->>'id'=? RETURNING data
		`), string(raw), handoff.WorkspaceID, handoff.ID)
		if err != nil {
			return err
		}
		found, err := scanFleetReviewRow(rows, &updated)
		if err != nil {
			return err
		}
		if !found {
			return apierror.Conflict("FLEET", "送修轮次已被替换")
		}
		return s.Put(txCtx, "review_round", handoff.ID, []byte(updated))
	})
}

func scanFleetReviewRow(rows *sql.Rows, values ...any) (bool, error) {
	defer rows.Close()
	if !rows.Next() {
		return false, rows.Err()
	}
	return true, rows.Scan(values...)
}

// CreateLinkedRun inserts the coordinator intent and its Office pointer in one transaction.
func (s *fleetStore) CreateLinkedRun(ctx context.Context, run fleet.Run, actor, tenant, officeID string) (bool, error) {
	raw, err := json.Marshal(run)
	if err != nil {
		return false, err
	}
	created := false
	err = s.data.ExecInTx(ctx, func(txCtx context.Context) error {
		exec := s.data.RWDB().WriteDB(txCtx)
		dialect := s.data.Dialect()
		res, err := exec.ExecContext(txCtx, dialect.RenumberPlaceholders(
			`INSERT INTO fleet_records (kind,id,data) VALUES ('run',?,?) ON CONFLICT (kind,id) DO NOTHING`), run.ID, string(raw))
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil || n != 1 {
			return err
		}
		created = true
		if officeID == "" {
			return nil
		}
		res, err = exec.ExecContext(txCtx, dialect.RenumberPlaceholders(`
			INSERT INTO office_task_executions (id,task_id,user_id,kind,ref_id,executor,executor_name,hand)
			SELECT ?, id,user_id,'fleet_run',?,?,assignee_name,? FROM office_tasks
			WHERE id=? AND user_id=? AND workspace_id=?
		`), uuid.NewString(), run.ID, run.Agent, run.Objective, officeID, actor, tenant)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		if err == nil && n != 1 {
			return apierror.NotFound("FLEET", "office task not found")
		}
		return err
	})
	return created && err == nil, err
}

// ClaimWorker atomically records the claim and its attempt before process startup.
func (s *fleetStore) ClaimWorker(ctx context.Context, taskID, previousStatus, previousDispatch string, doc []byte) (bool, error) {
	db := s.data.RWDB().WriteDB(ctx)
	if db == nil {
		return false, apierror.Internal("FLEET", "repository unavailable")
	}
	result, err := db.ExecContext(ctx, s.data.Dialect().RenumberPlaceholders(`
		WITH claimed AS (
			UPDATE fleet_records SET data=?, updated_at=NOW()
			WHERE kind='task' AND id=? AND data::jsonb->>'status'=?
			  AND COALESCE(data::jsonb->>'dispatch_id', '')=?
			RETURNING data
		)
		INSERT INTO fleet_records (kind,id,data,created_at,updated_at)
		SELECT 'dispatch', data::jsonb->>'dispatch_id', data, NOW(), NOW() FROM claimed
	`), string(doc), taskID, previousStatus, previousDispatch)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

func (s *fleetStore) SaveWorkerAttempt(ctx context.Context, task fleet.Task) error {
	return s.saveWorkerAttempt(ctx, "", task)
}

// SaveWorkerTransition keeps the attempt, task and corresponding mail in one transaction.
func (s *fleetStore) SaveWorkerTransition(ctx context.Context, previousStatus string, task fleet.Task, mail fleet.Message) error {
	return s.data.ExecInTx(ctx, func(txCtx context.Context) error {
		if err := s.saveWorkerAttempt(txCtx, previousStatus, task); err != nil {
			return err
		}
		doc, err := json.Marshal(mail)
		if err != nil {
			return err
		}
		exec := s.data.RWDB().WriteDB(txCtx)
		dialect := s.data.Dialect()
		if mail.Answer == "" {
			_, err := exec.ExecContext(txCtx, dialect.RenumberPlaceholders(
				"INSERT INTO fleet_records (kind,id,data) VALUES ('message',?,?)"), mail.ID, string(doc))
			return entErrToBizErr(err, "FLEET")
		}
		res, err := exec.ExecContext(txCtx, dialect.RenumberPlaceholders(
			"UPDATE fleet_records SET data=?, updated_at=NOW() WHERE kind='message' AND id=? AND data::jsonb->>'dispatch_id'=? AND COALESCE(data::jsonb->>'answer','')=''"),
			string(doc), mail.ID, task.DispatchID)
		if err != nil {
			return entErrToBizErr(err, "FLEET")
		}
		n, err := res.RowsAffected()
		if err == nil && n != 1 {
			return apierror.Conflict("FLEET", "worker question has already been answered or replaced")
		}
		return err
	})
}

func (s *fleetStore) saveWorkerAttempt(ctx context.Context, previousStatus string, task fleet.Task) error {
	raw, err := json.Marshal(task)
	if err != nil {
		return err
	}
	exec := s.data.RWDB().WriteDB(ctx)
	res, err := exec.ExecContext(ctx, s.data.Dialect().RenumberPlaceholders(`
		WITH settled AS (
			UPDATE fleet_records SET data=?, updated_at=NOW()
			WHERE kind='task' AND id=? AND data::jsonb->>'dispatch_id'=?
			  AND (?='' OR data::jsonb->>'status'=?)
			RETURNING data
		)
		INSERT INTO fleet_records (kind,id,data)
		SELECT 'dispatch',?,data FROM settled
		ON CONFLICT (kind,id) DO UPDATE SET data=EXCLUDED.data, updated_at=NOW()
	`), string(raw), task.ID, task.DispatchID, previousStatus, previousStatus, task.DispatchID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return apierror.Conflict("FLEET", "worker dispatch changed")
	}
	return err
}

func (s *fleetStore) ApprovedCodingEvidence(ctx context.Context, taskID, projectID string) (string, error) {
	db := s.data.RWDB().WriteDB(ctx)
	rows, err := db.QueryContext(ctx, s.data.Dialect().RenumberPlaceholders(
		`SELECT review_evidence_id FROM coding_tasks WHERE id=? AND project_id=? AND review_status='approved'`), taskID, projectID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	if !rows.Next() {
		return "", rows.Err()
	}
	var evidence string
	err = rows.Scan(&evidence)
	return evidence, err
}

func (s *fleetStore) Get(ctx context.Context, kind, id string) ([]byte, bool, error) {
	rows, err := s.data.RWDB().ReadDB(ctx).QueryContext(ctx,
		s.data.Dialect().RenumberPlaceholders(`SELECT data FROM fleet_records WHERE kind = ? AND id = ?`), kind, id)
	if err != nil {
		return nil, false, entErrToBizErr(err, "FLEET")
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, false, entErrToBizErr(rows.Err(), "FLEET")
	}
	var doc string
	if err := rows.Scan(&doc); err != nil {
		return nil, false, entErrToBizErr(err, "FLEET")
	}
	return []byte(doc), true, nil
}

func (s *fleetStore) List(ctx context.Context, kind string) ([][]byte, error) {
	rows, err := s.data.RWDB().ReadDB(ctx).QueryContext(ctx,
		s.data.Dialect().RenumberPlaceholders(`SELECT data FROM fleet_records WHERE kind = ? ORDER BY created_at ASC`), kind)
	if err != nil {
		return nil, entErrToBizErr(err, "FLEET")
	}
	defer rows.Close()
	var out [][]byte
	for rows.Next() {
		var doc string
		if err := rows.Scan(&doc); err != nil {
			return nil, entErrToBizErr(err, "FLEET")
		}
		out = append(out, []byte(doc))
	}
	return out, entErrToBizErr(rows.Err(), "FLEET")
}

func (s *fleetStore) Delete(ctx context.Context, kind, id string) error {
	db := s.data.RWDB().WriteDB(ctx)
	if db == nil {
		return apierror.Internal("FLEET", "repository unavailable")
	}
	_, err := db.ExecContext(ctx, s.data.Dialect().RenumberPlaceholders(`DELETE FROM fleet_records WHERE kind = ? AND id = ?`), kind, id)
	return entErrToBizErr(err, "FLEET")
}
