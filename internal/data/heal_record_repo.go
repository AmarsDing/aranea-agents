package data

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"aranea-agents/internal/biz/monitor/alert"
	"aranea-agents/internal/biz/monitor/heal"
	"aranea-agents/pkg/apierror"

	"github.com/google/uuid"
)

type healRecordRepo struct {
	data *Data
}

var _ heal.HealRecordRepo = (*healRecordRepo)(nil)
var _ heal.HealStatsAggregator = (*healRecordRepo)(nil)
var _ alert.EventSink = (*healRecordRepo)(nil)

// NewHealRecordRepo creates a new HealRecordRepo backed by raw SQL.
func NewHealRecordRepo(d *Data) heal.HealRecordRepo {
	return &healRecordRepo{data: d}
}

func (r *healRecordRepo) InsertHealRecord(ctx context.Context, record heal.HealRecord) error {
	if r == nil || r.data == nil {
		return apierror.Internal("HEAL_RECORD", "database not configured")
	}

	metadataJSON := "{}"
	if record.Metadata != nil {
		if raw, err := json.Marshal(record.Metadata); err == nil {
			metadataJSON = string(raw)
		}
	}

	d := r.data.Dialect()
	columns := "id, rule_id, trigger_type, trace_id, session_id, step_id, fix_action_type, confidence, status, runtime_auto_healed, runtime_heal_attempts, reason, created_at, metadata"
	placeholders := d.Placeholders(14)
	// Postgres: INSERT INTO heal_records (...) VALUES (...) ON CONFLICT (id) DO NOTHING
	stmt := d.BuildInsertOrIgnore("heal_records", columns, placeholders, "id")
	_, err := r.data.RWDB().WriteDB(ctx).ExecContext(ctx, stmt,
		record.ID,
		record.RuleID,
		record.TriggerType,
		record.TraceID,
		record.SessionID,
		record.StepID,
		record.FixAction.Type,
		record.Confidence,
		record.Status,
		record.RuntimeAutoHealed,
		record.RuntimeHealAttempts,
		record.Reason,
		record.CreatedAt,
		metadataJSON,
	)
	return err
}

func (r *healRecordRepo) ListHealRecords(ctx context.Context, query heal.HealRecordQuery) (heal.HealRecordListResult, error) {
	if r == nil || r.data == nil {
		return heal.HealRecordListResult{}, apierror.Internal("HEAL_RECORD", "database not configured")
	}

	limit := query.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	offset := query.Offset
	if offset < 0 {
		offset = 0
	}

	where, args := healRecordWhere(query)
	d := r.data.Dialect()
	countSQL := d.RenumberPlaceholders(`SELECT COUNT(*) FROM heal_records` + where)
	listSQL := d.RenumberPlaceholders(`SELECT id, rule_id, trigger_type, trace_id, session_id, step_id,
		fix_action_type, confidence, status, runtime_auto_healed, runtime_heal_attempts, reason, created_at, metadata
		FROM heal_records` + where + ` ORDER BY created_at DESC LIMIT ? OFFSET ?`)
	args = append(args, limit, offset)

	var total int
	if err := queryRowScan(ctx, r.data.RWDB().ReadDB(ctx), countSQL, args[:len(args)-2], &total); err != nil {
		return heal.HealRecordListResult{}, entErrToBizErr(err, "HEAL_RECORD")
	}

	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, listSQL, args...)
	if err != nil {
		return heal.HealRecordListResult{}, entErrToBizErr(err, "HEAL_RECORD")
	}
	defer rows.Close()

	var items []heal.HealRecord
	for rows.Next() {
		var (
			id, ruleID, triggerType, traceID, sessionID, stepID string
			fixActionType, status, reason, createdAt            string
			confidence                                          float64
			runtimeAutoHealed                                   bool
			runtimeHealAttempts                                 int
			metadataJSON                                        string
		)
		if err := rows.Scan(&id, &ruleID, &triggerType, &traceID, &sessionID, &stepID,
			&fixActionType, &confidence, &status, &runtimeAutoHealed, &runtimeHealAttempts, &reason, &createdAt, &metadataJSON); err != nil {
			return heal.HealRecordListResult{}, entErrToBizErr(err, "HEAL_RECORD")
		}
		var metadata map[string]any
		if metadataJSON != "" && metadataJSON != "{}" {
			_ = json.Unmarshal([]byte(metadataJSON), &metadata)
		}
		items = append(items, heal.HealRecord{
			ID: id, RuleID: ruleID, TriggerType: triggerType,
			TraceID: traceID, SessionID: sessionID, StepID: stepID,
			FixAction:           heal.FixAction{Type: fixActionType},
			Confidence:          confidence,
			Status:              status,
			RuntimeAutoHealed:   runtimeAutoHealed,
			RuntimeHealAttempts: runtimeHealAttempts,
			Reason:              reason,
			CreatedAt:           createdAt,
			Metadata:            metadata,
		})
	}
	if err := rows.Err(); err != nil {
		return heal.HealRecordListResult{}, entErrToBizErr(err, "HEAL_RECORD")
	}

	return heal.HealRecordListResult{Items: items, Total: total}, nil
}

func (r *healRecordRepo) DeleteHealRecordsOlderThan(ctx context.Context, olderThan time.Time) (int, error) {
	if r == nil || r.data == nil {
		return 0, apierror.Internal("HEAL_RECORD", "database not configured")
	}

	cutoff := olderThan.Format(time.RFC3339)
	res, err := r.data.RWDB().WriteDB(ctx).ExecContext(ctx,
		r.data.Dialect().RenumberPlaceholders(`DELETE FROM heal_records WHERE created_at < ?`), cutoff)
	if err != nil {
		return 0, entErrToBizErr(err, "HEAL_RECORD")
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// AggregateHealStats computes heal totals, success rate, and top-5 failing rules
// directly in SQL to avoid paginating the entire heal_records table in Go.
func (r *healRecordRepo) AggregateHealStats(ctx context.Context) (heal.HealStats, error) {
	if r == nil || r.data == nil {
		return heal.HealStats{}, apierror.Internal("HEAL_RECORD", "database not configured")
	}

	var total, success int
	const summarySQL = `SELECT COUNT(*), COALESCE(SUM(CASE WHEN status IN ('observed_healed', 'applied') THEN 1 ELSE 0 END), 0) FROM heal_records`
	if err := queryRowScan(ctx, r.data.RWDB().ReadDB(ctx), summarySQL, nil, &total, &success); err != nil {
		return heal.HealStats{}, entErrToBizErr(err, "HEAL_RECORD")
	}

	stats := heal.HealStats{TotalHeals: total}
	if total > 0 {
		stats.SuccessRate = float64(success) / float64(total)
		if stats.SuccessRate > 1 {
			stats.SuccessRate = 1
		}
	}

	const topFailSQL = `SELECT rule_id, COUNT(*) AS cnt
		FROM heal_records
		WHERE status IN ('observed_failed', 'failed') AND rule_id <> ''
		GROUP BY rule_id
		ORDER BY cnt DESC, rule_id ASC
		LIMIT 5`
	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, topFailSQL)
	if err != nil {
		return heal.HealStats{}, entErrToBizErr(err, "HEAL_RECORD")
	}
	defer rows.Close()

	for rows.Next() {
		var item heal.RuleFailCount
		if err := rows.Scan(&item.RuleID, &item.Count); err != nil {
			return heal.HealStats{}, entErrToBizErr(err, "HEAL_RECORD")
		}
		stats.TopFailRules = append(stats.TopFailRules, item)
	}
	if err := rows.Err(); err != nil {
		return heal.HealStats{}, entErrToBizErr(err, "HEAL_RECORD")
	}
	return stats, nil
}

// RecordAlertEvent persists a self-heal alert.fired monitor_events row so
// alerts remain visible in the Monitor Events/Alerts stream even when no
// external webhook or channel is configured.
func (r *healRecordRepo) RecordAlertEvent(ctx context.Context, key, name, description, status, metadataJSON string) error {
	if r == nil || r.data == nil {
		return nil
	}
	if strings.TrimSpace(status) == "" {
		status = "error"
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := r.data.RWDB().WriteDB(ctx).ExecContext(ctx,
		r.data.Dialect().RenumberPlaceholders(`INSERT INTO monitor_events (id, event_key, name, description, status, metadata_json, created_at, updated_at, deleted_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, '')`),
		uuid.NewString(), key, name, description, status, metadataJSON, now, now,
	)
	return entErrToBizErr(err, "MONITOR")
}

func healRecordWhere(q heal.HealRecordQuery) (string, []any) {
	var conds []string
	var args []any
	if q.RuleID != "" {
		conds = append(conds, "rule_id = ?")
		args = append(args, q.RuleID)
	}
	if q.Status != "" {
		conds = append(conds, "status = ?")
		args = append(args, q.Status)
	}
	if q.SessionID != "" {
		conds = append(conds, "session_id = ?")
		args = append(args, q.SessionID)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + joinConds(conds, " AND ")
	}
	return where, args
}

func joinConds(conds []string, sep string) string {
	if len(conds) == 0 {
		return ""
	}
	result := conds[0]
	for _, c := range conds[1:] {
		result += sep + c
	}
	return result
}
