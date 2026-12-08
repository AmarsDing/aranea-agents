package data

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/monitor"
	"aranea-agents/pkg/loggateway"

	"github.com/google/uuid"
)

// ensureMonitorAlertFiringStateCols adds the MON-OPT-02 columns to monitor_alert_rules
// exactly once per process lifetime (H-04: was running PRAGMA on every ListAlertRules call).
func (r *monitorRepo) ensureMonitorAlertFiringStateCols(ctx context.Context) {
	r.firingColsOnce.Do(func() {
		d := r.data.Dialect()
		db := r.data.RWDB().WriteDB(ctx)

		alters := []struct {
			col string
			ddl string
		}{
			// 毫秒时间戳列必须 BIGINT：读径按 UnixMilli 解释，PG INTEGER（int4）
			// 放不下 ms epoch（≈1.7e12）→ 写入 22003 越界（2026-08-17 真机事故）。
			{"last_fired_at", `ALTER TABLE monitor_alert_rules ADD COLUMN last_fired_at BIGINT`},
			{"last_fired_value", `ALTER TABLE monitor_alert_rules ADD COLUMN last_fired_value REAL NOT NULL DEFAULT 0`},
			{"last_fired_window_start", `ALTER TABLE monitor_alert_rules ADD COLUMN last_fired_window_start BIGINT`},
			{"firing_state", `ALTER TABLE monitor_alert_rules ADD COLUMN firing_state TEXT NOT NULL DEFAULT 'idle'`},
			{"recovered_at", `ALTER TABLE monitor_alert_rules ADD COLUMN recovered_at BIGINT`},
			{"reminder_minutes", `ALTER TABLE monitor_alert_rules ADD COLUMN reminder_minutes INTEGER NOT NULL DEFAULT 0`},
		}
		for _, a := range alters {
			has, err := columnExistsWithDialect(ctx, db, "monitor_alert_rules", a.col, d)
			if err != nil {
				r.data.lg.Warn("ensureMonitorAlertFiringStateCols: column check failed", loggateway.StepID("monitor.alert_count_fail"), loggateway.Str("col", a.col), loggateway.Err(err))
				return
			}
			if has {
				continue
			}
			if _, err := db.ExecContext(ctx, a.ddl); err != nil {
				if d.AlreadyExistsErr(err) {
					continue
				}
				r.data.lg.Warn("ensureMonitorAlertFiringStateCols: ALTER TABLE failed", loggateway.StepID("monitor.alert_count_fail"), loggateway.Str("col", a.col), loggateway.Err(err))
			}
		}
	})
}

func (r *monitorRepo) ListAlertRules(ctx context.Context) ([]biz.MonitorAlertRule, error) {
	r.ensureMonitorAlertFiringStateCols(ctx)
	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, `
SELECT id, name, metric_key, threshold, window_minutes, enabled, severity,
       COALESCE(notify_webhook_url,''), COALESCE(notify_channel_id,''), COALESCE(cooldown_minutes,60),
       COALESCE(reminder_minutes,0),
       created_at, updated_at,
       COALESCE(firing_state,'idle'), last_fired_at, COALESCE(last_fired_value,0),
       last_fired_window_start, recovered_at
FROM monitor_alert_rules ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []biz.MonitorAlertRule
	for rows.Next() {
		var rule biz.MonitorAlertRule
		var enabled int
		var firingState string
		var lastFiredAtMs, lastFiredWindowStartMs, recoveredAtMs sql.NullInt64
		if err := rows.Scan(
			&rule.ID, &rule.Name, &rule.MetricKey, &rule.Threshold, &rule.WindowMinutes, &enabled, &rule.Severity,
			&rule.NotifyWebhookURL, &rule.NotifyChannelID, &rule.CooldownMinutes, &rule.ReminderMinutes,
			&rule.CreatedAt, &rule.UpdatedAt,
			&firingState, &lastFiredAtMs, &rule.LastFiredValue,
			&lastFiredWindowStartMs, &recoveredAtMs,
		); err != nil {
			return nil, err
		}
		rule.Enabled = enabled != 0
		rule.FiringState = monitor.AlertFiringState(firingState)
		if lastFiredAtMs.Valid {
			t := time.UnixMilli(lastFiredAtMs.Int64).UTC()
			rule.LastFiredAt = &t
		}
		if lastFiredWindowStartMs.Valid {
			t := time.UnixMilli(lastFiredWindowStartMs.Int64).UTC()
			rule.LastFiredWindowStart = &t
		}
		if recoveredAtMs.Valid {
			t := time.UnixMilli(recoveredAtMs.Int64).UTC()
			rule.RecoveredAt = &t
		}
		out = append(out, rule)
	}
	return out, rows.Err()
}

func (r *monitorRepo) ReplaceAlertRules(ctx context.Context, rules []biz.MonitorAlertRule) error {
	r.ensureMonitorAlertFiringStateCols(ctx)
	d := r.data.Dialect()
	return r.data.ExecInTx(ctx, func(txCtx context.Context) error {
		e := TxExecerFromCtx(txCtx, r.data.RWDB().WriteHandle())

		existingRows, err := e.QueryContext(txCtx, `SELECT id, metric_key, threshold, window_minutes, enabled FROM monitor_alert_rules`)
		if err != nil {
			return entErrToBizErr(err, "MONITOR_ALERT")
		}
		type existingAlertState struct {
			metricKey     string
			threshold     float64
			windowMinutes int
			enabled       bool
		}
		existingMap := map[string]existingAlertState{}
		for existingRows.Next() {
			var (
				id        string
				st        existingAlertState
				enabledIn int
			)
			if err := existingRows.Scan(&id, &st.metricKey, &st.threshold, &st.windowMinutes, &enabledIn); err != nil {
				continue
			}
			st.enabled = enabledIn != 0
			existingMap[id] = st
		}
		existingRows.Close()

		newIDs := map[string]struct{}{}
		now := time.Now().UTC().Format(time.RFC3339)
		for _, rule := range rules {
			id := strings.TrimSpace(rule.ID)
			if id == "" {
				id = uuid.NewString()
			}
			newIDs[id] = struct{}{}
			enabled := 0
			if rule.Enabled {
				enabled = 1
			}
			if prev, exists := existingMap[id]; exists {
				resetState := !rule.Enabled ||
					prev.metricKey != rule.MetricKey ||
					prev.threshold != rule.Threshold ||
					prev.windowMinutes != rule.WindowMinutes
				if resetState {
					_, err = e.ExecContext(txCtx, d.RenumberPlaceholders(`
UPDATE monitor_alert_rules
SET name = ?, metric_key = ?, threshold = ?, window_minutes = ?, enabled = ?, severity = ?,
    notify_webhook_url = ?, notify_channel_id = ?, cooldown_minutes = ?, reminder_minutes = ?, updated_at = ?,
    firing_state = 'idle', last_fired_at = NULL, last_fired_value = 0,
    last_fired_window_start = NULL, recovered_at = NULL
WHERE id = ?`),
						rule.Name, rule.MetricKey, rule.Threshold, rule.WindowMinutes, enabled, rule.Severity,
						rule.NotifyWebhookURL, rule.NotifyChannelID, rule.CooldownMinutes, rule.ReminderMinutes, now, id,
					)
				} else {
					_, err = e.ExecContext(txCtx, d.RenumberPlaceholders(`
UPDATE monitor_alert_rules
SET name = ?, metric_key = ?, threshold = ?, window_minutes = ?, enabled = ?, severity = ?,
    notify_webhook_url = ?, notify_channel_id = ?, cooldown_minutes = ?, reminder_minutes = ?, updated_at = ?
WHERE id = ?`),
						rule.Name, rule.MetricKey, rule.Threshold, rule.WindowMinutes, enabled, rule.Severity,
						rule.NotifyWebhookURL, rule.NotifyChannelID, rule.CooldownMinutes, rule.ReminderMinutes, now, id,
					)
				}
				if err != nil {
					return entErrToBizErr(err, "MONITOR_ALERT")
				}
			} else {
				_, err := e.ExecContext(txCtx, d.RenumberPlaceholders(`
INSERT INTO monitor_alert_rules
  (id, name, metric_key, threshold, window_minutes, enabled, severity,
   notify_webhook_url, notify_channel_id, cooldown_minutes, reminder_minutes, created_at, updated_at,
   firing_state)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,'idle')`),
					id, rule.Name, rule.MetricKey, rule.Threshold, rule.WindowMinutes, enabled, rule.Severity,
					rule.NotifyWebhookURL, rule.NotifyChannelID, rule.CooldownMinutes, rule.ReminderMinutes, now, now,
				)
				if err != nil {
					return entErrToBizErr(err, "MONITOR_ALERT")
				}
			}
		}

		for id := range existingMap {
			if _, exists := newIDs[id]; !exists {
				if _, err := e.ExecContext(txCtx, d.RenumberPlaceholders(`DELETE FROM monitor_alert_rules WHERE id = ?`), id); err != nil {
					return entErrToBizErr(err, "MONITOR_ALERT")
				}
			}
		}

		return nil
	})
}

// UpdateAlertFiringState persists the firing state machine columns (MON-OPT-02).
//
// C-27 fix: use BeginTx instead of manual BEGIN/COMMIT statements. The previous
// implementation executed "BEGIN IMMEDIATE" and "COMMIT" as separate ExecContext
// calls on a *sql.DB (connection pool). Each ExecContext may acquire a DIFFERENT
// connection from the pool, so the BEGIN/UPDATE/COMMIT were not guaranteed to run
// on the same connection, breaking the transaction boundary and allowing duplicate
// alerts to slip through.
//
// BeginTx acquires a single connection and binds it to the returned *sql.Tx; all
// subsequent ExecContext calls on the tx use that same connection, guaranteeing
// the transaction is atomic.
func (r *monitorRepo) UpdateAlertFiringState(
	ctx context.Context,
	id string,
	state monitor.AlertFiringState,
	lastFiredAt *time.Time,
	lastFiredValue float64,
	recoveredAt *time.Time,
) error {
	r.ensureMonitorAlertFiringStateCols(ctx)
	rawDB := r.data.RWDB().WriteHandle()
	d := r.data.Dialect()

	tx, err := rawDB.BeginTx(ctx, nil)
	if err != nil {
		return entErrToBizErr(err, "MONITOR_ALERT")
	}
	committed := false
	defer func() {
		if !committed {
			tx.Rollback() //nolint:errcheck
		}
	}()

	var lastFiredAtMs sql.NullInt64
	if lastFiredAt != nil {
		lastFiredAtMs = sql.NullInt64{Int64: lastFiredAt.UnixMilli(), Valid: true}
	}
	var recoveredAtMs sql.NullInt64
	if recoveredAt != nil {
		recoveredAtMs = sql.NullInt64{Int64: recoveredAt.UnixMilli(), Valid: true}
	}

	updateSQL := d.RenumberPlaceholders(`
UPDATE monitor_alert_rules
SET firing_state = ?, last_fired_at = ?, last_fired_value = ?, recovered_at = ?,
    updated_at = ?
WHERE id = ?`)
	if _, err := tx.ExecContext(ctx, updateSQL,
		string(state), lastFiredAtMs, lastFiredValue, recoveredAtMs,
		time.Now().UTC().Format(time.RFC3339), id,
	); err != nil {
		return entErrToBizErr(err, "MONITOR_ALERT")
	}
	if err := tx.Commit(); err != nil {
		return entErrToBizErr(err, "MONITOR_ALERT")
	}
	committed = true
	return nil
}

func (r *monitorRepo) CountMonitorEventsSince(ctx context.Context, eventKey, status string, sinceRFC3339, untilRFC3339 string) (int32, error) {
	q := `SELECT COUNT(*) FROM monitor_events WHERE deleted_at = '' AND event_key = ? AND created_at >= ?`
	args := []any{eventKey, sinceRFC3339}
	if strings.TrimSpace(untilRFC3339) != "" {
		q += ` AND created_at < ?`
		args = append(args, untilRFC3339)
	}
	if st := strings.TrimSpace(status); st != "" {
		if strings.Contains(st, ",") {
			var statuses []string
			for _, part := range strings.Split(st, ",") {
				if s := strings.TrimSpace(part); s != "" {
					statuses = append(statuses, s)
				}
			}
			if len(statuses) == 1 {
				q += ` AND status = ?`
				args = append(args, statuses[0])
			} else if len(statuses) > 1 {
				placeholders := make([]string, len(statuses))
				for i, s := range statuses {
					placeholders[i] = "?"
					args = append(args, s)
				}
				q += ` AND status IN (` + strings.Join(placeholders, ",") + `)`
			}
		} else {
			q += ` AND status = ?`
			args = append(args, st)
		}
	}
	q = r.data.Dialect().RenumberPlaceholders(q)
	var n int32
	err := queryRowScan(ctx, r.data.RWDB().ReadDB(ctx), q, args, &n)
	return n, err
}

func (r *monitorRepo) AvgRunnerCompletionDurationMsSince(ctx context.Context, sinceRFC3339 string) (float64, error) {
	var avg sql.NullFloat64
	d := r.data.Dialect()
	durExpr := d.JSONExtractNumeric("metadata_json", "duration_ms")
	query := d.RenumberPlaceholders(`
SELECT AVG(CAST(COALESCE(meta_duration_ms, ` + durExpr + `) AS REAL))
FROM monitor_events
WHERE deleted_at = '' AND event_key = 'runner.completion' AND created_at >= ?
  AND COALESCE(meta_duration_ms, ` + durExpr + `) IS NOT NULL`)
	err := queryRowScan(ctx, r.data.RWDB().ReadDB(ctx), query, []any{sinceRFC3339}, &avg)
	if err != nil {
		return 0, err
	}
	if !avg.Valid {
		return 0, nil
	}
	return avg.Float64, nil
}

func (r *monitorRepo) LatencyPercentilesSince(ctx context.Context, sinceRFC3339 string) (p50, p95, p99 float64, err error) {
	// Count total matching rows first
	d := r.data.Dialect()
	durExpr := d.JSONExtractNumeric("metadata_json", "duration_ms")
	countQuery := d.RenumberPlaceholders(`
SELECT COUNT(*)
FROM monitor_events
WHERE deleted_at = '' AND event_key = 'runner.completion' AND created_at >= ?
  AND COALESCE(meta_duration_ms, ` + durExpr + `) IS NOT NULL
  AND COALESCE(meta_duration_ms, ` + durExpr + `) > 0`)
	var n int
	if err := queryRowScan(ctx, r.data.RWDB().ReadDB(ctx), countQuery, []any{sinceRFC3339}, &n); err != nil {
		return 0, 0, 0, err
	}
	if n == 0 {
		return 0, 0, 0, nil
	}

	// Calculate percentiles using individual queries with OFFSET
	// This avoids loading all rows into memory
	p50, err = r.queryPercentile(ctx, sinceRFC3339, n, 50)
	if err != nil {
		return 0, 0, 0, err
	}
	p95, err = r.queryPercentile(ctx, sinceRFC3339, n, 95)
	if err != nil {
		return 0, 0, 0, err
	}
	p99, err = r.queryPercentile(ctx, sinceRFC3339, n, 99)
	if err != nil {
		return 0, 0, 0, err
	}
	return p50, p95, p99, nil
}

// queryPercentile fetches a single percentile value using OFFSET-based lookup.
func (r *monitorRepo) queryPercentile(ctx context.Context, sinceRFC3339 string, total, percentile int) (float64, error) {
	idx := percentileIndex(total, percentile)
	var d float64
	dialect := r.data.Dialect()
	durExpr := dialect.JSONExtractNumeric("metadata_json", "duration_ms")
	query := dialect.RenumberPlaceholders(`
SELECT CAST(COALESCE(meta_duration_ms, ` + durExpr + `) AS REAL) AS dur
FROM monitor_events
WHERE deleted_at = '' AND event_key = 'runner.completion' AND created_at >= ?
  AND COALESCE(meta_duration_ms, ` + durExpr + `) IS NOT NULL
  AND COALESCE(meta_duration_ms, ` + durExpr + `) > 0
ORDER BY dur ASC
LIMIT 1 OFFSET ?`)
	err := queryRowScan(ctx, r.data.RWDB().ReadDB(ctx), query, []any{sinceRFC3339, idx}, &d)
	if err != nil {
		return 0, err
	}
	return d, nil
}

func percentileIndex(n, percentile int) int {
	if n <= 1 {
		return 0
	}
	idx := float64(percentile) / 100.0 * float64(n-1)
	lo := int(idx)
	if lo >= n-1 {
		return n - 1
	}
	return lo
}
