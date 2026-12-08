package data

import (
	"context"
	"time"

	bizcu "aranea-agents/internal/biz/computeruse"
	"aranea-agents/internal/data/ent"
	"aranea-agents/internal/data/ent/computeruseaudit"
	"aranea-agents/pkg/loggateway"
)

// ComputerUseAuditRepo 实现 bizcu.AuditStore（75-computer-use 审计落库）。
type ComputerUseAuditRepo struct {
	data *Data
	lg   loggateway.Logger
}

// NewComputerUseAuditRepo 构造（独立持有 Logger 模式）。
func NewComputerUseAuditRepo(d *Data, lg loggateway.Logger) *ComputerUseAuditRepo {
	return &ComputerUseAuditRepo{data: d, lg: lg.With(loggateway.Domain("computeruse_audit"))}
}

var _ bizcu.AuditStore = (*ComputerUseAuditRepo)(nil)
var _ bizcu.SessionLister = (*ComputerUseAuditRepo)(nil)

// RecordStep 落库一步审计记录；ID 由 DB 自增（entry.ID 忽略）。
func (r *ComputerUseAuditRepo) RecordStep(ctx context.Context, entry bizcu.AuditEntry) error {
	params := entry.Params
	if params == nil {
		params = map[string]any{}
	}
	err := r.data.RW().Write(ctx).ComputerUseAudit.Create().
		SetSessionID(entry.SessionID).
		SetAgentKey(entry.AgentKey).
		SetStepIndex(entry.Index).
		SetTarget(entry.Target).
		SetPath(string(entry.Path)).
		SetAction(string(entry.Action)).
		SetParams(params).
		SetResult(string(entry.Result)).
		SetError(entry.Error).
		SetDurationMs(entry.DurationMs).
		SetConfirmedBy(entry.ConfirmedBy).
		SetDanger(entry.Danger).
		SetScreenshotRef(entry.ScreenshotRef).
		SetCreatedAt(entry.CreatedAt).
		Exec(ctx)
	return entErrToBizErr(err, "computeruse_audit")
}

// ListSteps 按 step_index 升序返回会话的全部审计步骤。
func (r *ComputerUseAuditRepo) ListSteps(ctx context.Context, sessionID string) ([]bizcu.AuditEntry, error) {
	rows, err := r.data.RW().Read(ctx).ComputerUseAudit.Query().
		Where(computeruseaudit.SessionID(sessionID)).
		Order(ent.Asc(computeruseaudit.FieldStepIndex)).
		All(ctx)
	if err != nil {
		return nil, entErrToBizErr(err, "computeruse_audit")
	}
	out := make([]bizcu.AuditEntry, 0, len(rows))
	for _, row := range rows {
		out = append(out, bizcu.AuditEntry{
			ID:            int64(row.ID),
			SessionID:     row.SessionID,
			AgentKey:      row.AgentKey,
			Index:         row.StepIndex,
			Target:        row.Target,
			Path:          bizcu.GroundingPath(row.Path),
			Action:        bizcu.ActionType(row.Action),
			Params:        row.Params,
			Result:        bizcu.StepResult(row.Result),
			Error:         row.Error,
			DurationMs:    row.DurationMs,
			ConfirmedBy:   row.ConfirmedBy,
			Danger:        row.Danger,
			Degraded:      bizcu.GroundingPath(row.Path) == bizcu.PathVLMDirect,
			ScreenshotRef: row.ScreenshotRef,
			CreatedAt:     row.CreatedAt,
		})
	}
	return out, nil
}

// ListSessions 按 session_id 聚合最近落库的桌面会话摘要，按最新步骤时间倒序。
func (r *ComputerUseAuditRepo) ListSessions(ctx context.Context, limit int) ([]bizcu.SessionSummary, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	query := r.data.Dialect().RenumberPlaceholders(`SELECT
		a.session_id,
		COALESCE(MAX(a.agent_key), '') AS agent_key,
		COUNT(*) AS step_count,
		SUM(CASE WHEN a.result = 'failed' THEN 1 ELSE 0 END) AS failed_count,
		SUM(CASE WHEN a.danger THEN 1 ELSE 0 END) AS danger_count,
		MIN(a.created_at) AS created_at,
		MAX(a.created_at) AS updated_at,
		COALESCE((SELECT b.target FROM computer_use_audit b WHERE b.session_id = a.session_id ORDER BY b.step_index DESC, b.id DESC LIMIT 1), '') AS last_target,
		COALESCE((SELECT b.result FROM computer_use_audit b WHERE b.session_id = a.session_id ORDER BY b.step_index DESC, b.id DESC LIMIT 1), '') AS last_result
	FROM computer_use_audit a
	GROUP BY a.session_id
	ORDER BY MAX(a.created_at) DESC
	LIMIT ?`)

	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, query, limit)
	if err != nil {
		return nil, entErrToBizErr(err, "computeruse_audit")
	}
	defer rows.Close()

	var out []bizcu.SessionSummary
	for rows.Next() {
		var (
			s                    bizcu.SessionSummary
			createdAt, updatedAt time.Time
		)
		if err := rows.Scan(
			&s.SessionID, &s.AgentKey, &s.StepCount, &s.FailedCount, &s.DangerCount,
			&createdAt, &updatedAt, &s.LastTarget, &s.LastResult,
		); err != nil {
			return nil, entErrToBizErr(err, "computeruse_audit")
		}
		s.CreatedAt = createdAt
		s.UpdatedAt = updatedAt
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, entErrToBizErr(err, "computeruse_audit")
	}
	return out, nil
}
