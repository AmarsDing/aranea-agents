package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"aranea-agents/internal/biz"
	bizmonitor "aranea-agents/internal/biz/monitor"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"

	"github.com/google/uuid"
)

type monitorRepo struct {
	data           *Data
	firingColsOnce sync.Once // H-04: run schema migration only once per process
}

var _ bizmonitor.AuditRepo = (*monitorRepo)(nil)
var _ bizmonitor.EventRepo = (*monitorRepo)(nil)
var _ bizmonitor.TraceRepo = (*monitorRepo)(nil)
var _ bizmonitor.TraceUsageRepo = (*monitorRepo)(nil)
var _ bizmonitor.TraceSpanReader = (*monitorRepo)(nil)
var _ bizmonitor.AlertRepo = (*monitorRepo)(nil)
var _ bizmonitor.RunnerCompletionRepo = (*monitorRepo)(nil)

func NewMonitorAuditRepo(d *Data) biz.MonitorAuditRepo {
	return &monitorRepo{data: d}
}

func NewMonitorEventRepo(d *Data) biz.MonitorEventRepo {
	return &monitorRepo{data: d}
}

func NewMonitorTraceRepo(d *Data) biz.MonitorTraceRepo {
	return &monitorRepo{data: d}
}

func NewMonitorTraceUsageRepo(d *Data) biz.MonitorTraceUsageRepo {
	return &monitorRepo{data: d}
}

func NewMonitorTraceSpanReader(d *Data) biz.MonitorTraceSpanReader {
	return &monitorRepo{data: d}
}

func NewMonitorAlertRepo(d *Data) biz.MonitorAlertRepo {
	return &monitorRepo{data: d}
}

func NewMonitorRunnerCompletionRepo(d *Data) biz.MonitorRunnerCompletionRepo {
	return &monitorRepo{data: d}
}

func (r *monitorRepo) InsertAuditLog(ctx context.Context, entry biz.AuditLog) error {
	id := strings.TrimSpace(entry.ID)
	if id == "" {
		id = uuid.NewString()
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if strings.TrimSpace(entry.CreatedAt) == "" {
		entry.CreatedAt = now
	}
	_, err := r.data.RWDB().WriteDB(ctx).ExecContext(ctx,
		r.data.Dialect().RenumberPlaceholders(`INSERT INTO audit_logs (id, action, resource, resource_id, request_id, detail, created_at, actor, ip, user_agent, severity, metadata_json)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
		id, entry.Action, entry.Resource, entry.ResourceID, entry.RequestID, entry.Detail, entry.CreatedAt,
		entry.Actor, entry.IP, entry.UserAgent, entry.Severity, entry.MetadataJSON,
	)
	return entErrToBizErr(err, "MONITOR")
}

func (r *monitorRepo) InsertMonitorEvent(ctx context.Context, ev biz.MonitorEventWrite) error {
	id := uuid.NewString()
	now := time.Now().UTC().Format(time.RFC3339)
	status := strings.TrimSpace(ev.Status)
	if status == "" {
		status = "ok"
	}
	_, err := r.data.RWDB().WriteDB(ctx).ExecContext(ctx,
		r.data.Dialect().RenumberPlaceholders(`INSERT INTO monitor_events (id, event_key, name, description, status, metadata_json, created_at, updated_at, deleted_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, '')`),
		id, ev.EventKey, ev.Name, ev.Description, status, ev.MetadataJSON, now, now,
	)
	if err != nil && r.data.Dialect().UniqueConstraintErr(err) {
		r.data.lg.Warn("InsertMonitorEvent: duplicate event key, skipping",
			loggateway.StepID("monitor.event_duplicate"),
			loggateway.Str("event_key", ev.EventKey))
		return nil
	}
	return entErrToBizErr(err, "MONITOR")
}

const maxMonitorListLimit = 500

func (r *monitorRepo) ListAuditLogs(ctx context.Context, query biz.AuditQuery) (biz.AuditListResult, error) {
	limit := int(query.Limit)
	if limit <= 0 {
		limit = 200
	}
	if limit > maxMonitorListLimit {
		limit = maxMonitorListLimit
	}
	offset := int(query.Offset)
	if offset < 0 {
		offset = 0
	}

	d := r.data.Dialect()
	where, args := auditWhere(query)
	countSQL := d.RenumberPlaceholders(`SELECT COUNT(*) FROM audit_logs` + where)
	listSQL := d.RenumberPlaceholders(`SELECT id, action, resource, resource_id, request_id, detail, created_at,
		COALESCE(actor, '') AS actor, COALESCE(ip, '') AS ip,
		COALESCE(user_agent, '') AS user_agent, COALESCE(severity, '') AS severity,
		COALESCE(metadata_json, '') AS metadata_json
		FROM audit_logs` + where + ` ORDER BY created_at DESC LIMIT ? OFFSET ?`)
	listArgs := append(args, limit, offset)

	var total int32
	if err := queryRowScan(ctx, r.data.RWDB().ReadDB(ctx), countSQL, args, &total); err != nil {
		return biz.AuditListResult{}, entErrToBizErr(err, "MONITOR")
	}

	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, listSQL, listArgs...)
	if err != nil {
		return biz.AuditListResult{}, entErrToBizErr(err, "MONITOR")
	}
	defer rows.Close()

	var out []biz.AuditLog
	for rows.Next() {
		var v biz.AuditLog
		if err = rows.Scan(&v.ID, &v.Action, &v.Resource, &v.ResourceID, &v.RequestID, &v.Detail, &v.CreatedAt,
			&v.Actor, &v.IP, &v.UserAgent, &v.Severity, &v.MetadataJSON); err != nil {
			return biz.AuditListResult{}, entErrToBizErr(err, "MONITOR")
		}
		out = append(out, v)
	}
	if err = rows.Err(); err != nil {
		return biz.AuditListResult{}, entErrToBizErr(err, "MONITOR")
	}
	return biz.AuditListResult{Items: out, Total: total}, nil
}

func auditWhere(q biz.AuditQuery) (string, []any) {
	parts := []string{}
	args := []any{}
	if q.Action != "" {
		// 动词级过滤（如 create/delete，见 18-monitor.design.md §2.4）：
		// action 不含 "." 时按 "<verb>.%" 前缀匹配规范 action；含 "." 视为完整 action 精确匹配。
		if strings.Contains(q.Action, ".") {
			parts = append(parts, "action = ?")
			args = append(args, q.Action)
		} else {
			parts = append(parts, `action LIKE ? ESCAPE '\'`)
			args = append(args, escapeLikePattern(q.Action)+".%")
		}
	} else if q.ExcludeSystem {
		// 隐藏系统噪音（skill 文件同步等 sync.* 动作）；用户显式按动作过滤时不叠加，
		// 否则选 sync 会得到空结果。
		parts = append(parts, "action NOT LIKE ?")
		args = append(args, "sync.%")
	}
	if q.Resource != "" {
		parts = append(parts, "resource = ?")
		args = append(args, q.Resource)
	}
	if q.Actor != "" {
		parts = append(parts, "actor = ?")
		args = append(args, q.Actor)
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := "%" + escapeLikePattern(strings.ToLower(kw)) + "%"
		const esc = ` ESCAPE '\'`
		parts = append(parts, "(LOWER(action) LIKE ?"+esc+" OR LOWER(resource) LIKE ?"+esc+" OR LOWER(resource_id) LIKE ?"+esc+" OR LOWER(detail) LIKE ?"+esc+" OR LOWER(actor) LIKE ?"+esc+" OR LOWER(request_id) LIKE ?"+esc+" OR LOWER(ip) LIKE ?"+esc+")")
		args = append(args, like, like, like, like, like, like, like)
	}
	if len(parts) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(parts, " AND "), args
}

// DeleteAuditLogs hard-deletes all audit_logs rows (clear-all, no soft-delete)
// and returns the deleted count.
func (r *monitorRepo) DeleteAuditLogs(ctx context.Context) (int, error) {
	res, err := r.data.RWDB().WriteDB(ctx).ExecContext(ctx,
		r.data.Dialect().RenumberPlaceholders(`DELETE FROM audit_logs`))
	if err != nil {
		return 0, entErrToBizErr(err, "MONITOR")
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

const sqlMonitorEventsCount = `SELECT COUNT(*) FROM monitor_events WHERE deleted_at = ''`
const sqlMonitorEventsList = `SELECT id, event_key, name, description, status, metadata_json, created_at, updated_at, deleted_at
	FROM monitor_events WHERE deleted_at = ''`
const sqlMonitorEventsGet = `SELECT id, event_key, name, description, status, metadata_json, created_at, updated_at, deleted_at
	FROM monitor_events WHERE id = ? AND deleted_at = ''`

const sqlMonitorTracesCount = `SELECT COUNT(*) FROM monitor_traces WHERE deleted_at = ''`

// Trace list/get resolve agent/team display names via scalar subqueries
// (agents/teams are Ent-managed tables in the same database). Subqueries are
// used instead of JOINs so the WHERE clause columns stay unambiguous and the
// COUNT query never inflates. agent_id/team_id may carry either the row id or
// the *_key, so both are matched.
//
// agent_name has a two-level fallback:
//  1. Direct: monitor_traces.agent_id → agents.display_name
//  2. Via session: monitor_traces.session_id → sessions.agent_id → agents.display_name
//     (chat traces often have empty agent_id because the runner.completion
//     backfill path does not populate it; the session always knows its agent)
//
// session_title resolves the human-readable name for chat traces whose stored
// name column is just the domain ("chat").
const sqlMonitorTracesNames = `,
	 COALESCE(
	   (SELECT a.display_name FROM agents a WHERE (a.id = monitor_traces.agent_id OR a.agent_key = monitor_traces.agent_id) AND a.deleted_at = '' LIMIT 1),
	   (SELECT a2.display_name FROM sessions s2 JOIN agents a2 ON (a2.id = s2.agent_id OR a2.agent_key = s2.agent_id)
	     WHERE s2.id = monitor_traces.session_id AND s2.deleted_at = '' AND a2.deleted_at = '' LIMIT 1),
	   ''
	 ) AS agent_name,
	 COALESCE((SELECT tm.display_name FROM teams tm WHERE (tm.id = monitor_traces.team_id OR tm.team_key = monitor_traces.team_id) AND tm.deleted_at = '' LIMIT 1), '') AS team_name,
	 COALESCE((SELECT s3.title FROM sessions s3 WHERE s3.id = monitor_traces.session_id AND s3.deleted_at = '' LIMIT 1), '') AS session_title`

const sqlMonitorTracesList = `SELECT id, trace_key, name, description, status,
	 COALESCE(NULLIF(monitor_traces.agent_id, ''),
	   (SELECT s0.agent_id FROM sessions s0 WHERE s0.id = monitor_traces.session_id AND s0.deleted_at = '' LIMIT 1),
	   '') AS agent_id,
	 provider, model, metadata_json, created_at, updated_at, deleted_at,
	 COALESCE(duration_ms, 0), COALESCE(span_count, 0), COALESCE(error_count, 0), COALESCE(total_tokens, 0), COALESCE(total_cost_usd, 0),
	 COALESCE(session_id, ''), COALESCE(run_id, '')` +
	sqlMonitorTracesNames + `
	 FROM monitor_traces WHERE deleted_at = ''`
const sqlMonitorTracesGet = `SELECT id, trace_key, name, description, status,
	 COALESCE(NULLIF(monitor_traces.agent_id, ''),
	   (SELECT s0.agent_id FROM sessions s0 WHERE s0.id = monitor_traces.session_id AND s0.deleted_at = '' LIMIT 1),
	   '') AS agent_id,
	 provider, model, metadata_json, created_at, updated_at, deleted_at,
	 COALESCE(duration_ms, 0), COALESCE(span_count, 0), COALESCE(error_count, 0), COALESCE(total_tokens, 0), COALESCE(total_cost_usd, 0),
	 COALESCE(session_id, ''), COALESCE(run_id, '')` +
	sqlMonitorTracesNames + `
FROM monitor_traces WHERE id = ? AND deleted_at = ''`

func (r *monitorRepo) ListMonitorEvents(ctx context.Context, query biz.MonitorEventsQuery) (biz.MonitorListResult, error) {
	limit := int(query.Limit)
	if limit <= 0 {
		limit = 100
	}
	if limit > maxMonitorListLimit {
		limit = maxMonitorListLimit
	}
	offset := int(query.Offset)
	if offset < 0 {
		offset = 0
	}

	d := r.data.Dialect()
	where, args := monitorEventsWhere(query, d)
	countSQL := d.RenumberPlaceholders(sqlMonitorEventsCount + where)
	listSQL := d.RenumberPlaceholders(sqlMonitorEventsList + where + " ORDER BY created_at DESC LIMIT ? OFFSET ?")
	listArgs := append(args, limit, offset)

	var total int32
	if err := queryRowScan(ctx, r.data.RWDB().ReadDB(ctx), countSQL, args, &total); err != nil {
		return biz.MonitorListResult{}, entErrToBizErr(err, "MONITOR")
	}

	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, listSQL, listArgs...)
	if err != nil {
		return biz.MonitorListResult{}, entErrToBizErr(err, "MONITOR")
	}
	defer rows.Close()

	out, err := scanMonitorRows("monitor-events", rows)
	if err != nil {
		return biz.MonitorListResult{}, entErrToBizErr(err, "MONITOR")
	}
	return biz.MonitorListResult{Items: out, Total: total}, nil
}

func monitorEventsWhere(q biz.MonitorEventsQuery, d Dialect) (string, []any) {
	parts := []string{}
	args := []any{}
	// 前缀包含集：event_type 与 event_types 取并集（任一匹配）
	includePrefixes := make([]string, 0, 1+len(q.EventTypes))
	if strings.TrimSpace(q.EventType) != "" {
		includePrefixes = append(includePrefixes, strings.TrimSpace(q.EventType))
	}
	for _, p := range q.EventTypes {
		if s := strings.TrimSpace(p); s != "" {
			includePrefixes = append(includePrefixes, s)
		}
	}
	if len(includePrefixes) > 0 {
		ors := make([]string, 0, len(includePrefixes))
		for _, p := range includePrefixes {
			ors = append(ors, `event_key LIKE ? ESCAPE '\'`)
			args = append(args, escapeLikePattern(p)+"%")
		}
		parts = append(parts, "("+strings.Join(ors, " OR ")+")")
	}
	for _, p := range q.ExcludeEventTypes {
		if s := strings.TrimSpace(p); s != "" {
			parts = append(parts, `event_key NOT LIKE ? ESCAPE '\'`)
			args = append(args, escapeLikePattern(s)+"%")
		}
	}
	if q.AgentID != "" {
		parts = append(parts, d.JSONExtract("metadata_json", "agent_id")+" = ?")
		args = append(args, q.AgentID)
	}
	if q.SessionID != "" {
		parts = append(parts, "COALESCE(meta_session_id, "+d.JSONExtract("metadata_json", "session_id")+") = ?")
		args = append(args, q.SessionID)
	}
	if q.TraceID != "" {
		parts = append(parts, "COALESCE(meta_trace_id, "+d.JSONExtract("metadata_json", "trace_id")+") = ?")
		args = append(args, q.TraceID)
	}
	if st := strings.ToLower(strings.TrimSpace(q.Status)); st != "" {
		// Align DB status filtering with frontend severityForPersistedStatus aliases:
		// alert.fired writes rule.Severity ("warning"/"critical"), alert.recovered writes "recovered",
		// while runner/usage events write "warn"/"error"/"ok"/"info".
		switch st {
		case "error", "critical", "fatal":
			parts = append(parts, "LOWER(status) IN ('error', 'critical', 'fatal')")
		case "warn", "warning":
			parts = append(parts, "LOWER(status) IN ('warn', 'warning')")
		case "ok", "success", "recovered":
			parts = append(parts, "LOWER(status) IN ('ok', 'success', 'recovered')")
		default:
			parts = append(parts, "LOWER(status) = ?")
			args = append(args, st)
		}
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := "%" + escapeLikePattern(strings.ToLower(kw)) + "%"
		const esc = ` ESCAPE '\'`
		parts = append(parts, "(LOWER(event_key) LIKE ?"+esc+" OR LOWER(name) LIKE ?"+esc+" OR LOWER(description) LIKE ?"+esc+")")
		args = append(args, like, like, like)
	}
	if q.HideLinkedCompletions {
		// 排除已落入 Runs 的 runner.completion 行（语义对齐前端 shouldHideCompletionInEvents）：
		// usage_event_id 非空 → 该行已有 monitor_traces 真相行；或 trace_id 命中 monitor_traces
		// （trace_key 或 metadata trace_id 均可匹配）。De Morgan 展开：
		// NOT (A AND (B OR C)) ≡ !A OR (!B AND (!trace OR NOT EXISTS))。
		// 事件侧列必须带 monitor_events 限定符：子查询内 monitor_traces 同名列（metadata_json）
		// 会发生列捕获，导致相关子查询语义错误。
		usageExpr := d.JSONExtract("monitor_events.metadata_json", "usage_event_id")
		traceExpr := "COALESCE(monitor_events.meta_trace_id, " + d.JSONExtract("monitor_events.metadata_json", "trace_id") + ")"
		tTraceExpr := d.JSONExtract("t.metadata_json", "trace_id")
		parts = append(parts, "(event_key != 'runner.completion' OR ("+
			"COALESCE("+usageExpr+", '') = '' AND ("+
			"COALESCE("+traceExpr+", '') = '' OR NOT EXISTS ("+
			"SELECT 1 FROM monitor_traces t WHERE t.deleted_at = '' "+
			"AND (t.trace_key = "+traceExpr+" OR "+tTraceExpr+" = "+traceExpr+")"+
			"))))")
	}
	if len(parts) == 0 {
		return "", args
	}
	return " AND " + strings.Join(parts, " AND "), args
}

func (r *monitorRepo) GetMonitorEvent(ctx context.Context, id string) (biz.MonitorPlatformRow, error) {
	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, r.data.Dialect().RenumberPlaceholders(sqlMonitorEventsGet), id)
	if err != nil {
		return biz.MonitorPlatformRow{}, entErrToBizErr(err, "MONITOR")
	}
	defer rows.Close()
	if !rows.Next() {
		return biz.MonitorPlatformRow{}, apierror.NotFound(apierror.DomainData, "not found")
	}
	return scanMonitorPlatformRow("monitor-events", rows)
}

// DeleteMonitorEventsOlderThan hard-deletes monitor_events rows older than the
// retention cutoff ( Events 页历史表只保留近期记录；审计由 audit_logs /
// skill_invocations 承担，长期聚合由 monitor_traces / usage_events 承担 )。
func (r *monitorRepo) DeleteMonitorEventsOlderThan(ctx context.Context, olderThan time.Time) (int, error) {
	res, err := r.data.RWDB().WriteDB(ctx).ExecContext(ctx,
		r.data.Dialect().RenumberPlaceholders(`DELETE FROM monitor_events WHERE created_at < ?`),
		olderThan.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return 0, entErrToBizErr(err, "MONITOR")
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func (r *monitorRepo) ListMonitorTraces(ctx context.Context, query biz.MonitorTracesQuery) (biz.MonitorListResult, error) {
	limit := int(query.Limit)
	if limit <= 0 {
		limit = 100
	}
	if limit > maxMonitorListLimit {
		limit = maxMonitorListLimit
	}
	offset := int(query.Offset)
	if offset < 0 {
		offset = 0
	}

	d := r.data.Dialect()
	where, args := monitorTracesWhere(query, d, traceWhereOmit{})
	countSQL := d.RenumberPlaceholders(sqlMonitorTracesCount + where)
	listSQL := d.RenumberPlaceholders(sqlMonitorTracesList + where + " ORDER BY created_at DESC LIMIT ? OFFSET ?")
	listArgs := append(args, limit, offset)

	var total int32
	if err := queryRowScan(ctx, r.data.RWDB().ReadDB(ctx), countSQL, args, &total); err != nil {
		return biz.MonitorListResult{}, entErrToBizErr(err, "MONITOR")
	}

	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, listSQL, listArgs...)
	if err != nil {
		return biz.MonitorListResult{}, entErrToBizErr(err, "MONITOR")
	}
	defer rows.Close()

	out, err := scanTraceRows(rows)
	if err != nil {
		return biz.MonitorListResult{}, entErrToBizErr(err, "MONITOR")
	}
	res := biz.MonitorListResult{Items: out, Total: total}

	// Chip 计数聚合：各自忽略自身维度的过滤条件（见 traceWhereOmit）。
	if res.StatusCounts, err = r.aggregateTraceCounts(ctx, d, query, "status", traceWhereOmit{status: true}); err != nil {
		return biz.MonitorListResult{}, err
	}
	// Normalize legacy "success" rows into "ok" so the "成功" chip count matches
	// the rows returned when filtering by status="ok".
	if n, ok := res.StatusCounts["success"]; ok {
		res.StatusCounts["ok"] += n
		delete(res.StatusCounts, "success")
	}
	if res.DomainCounts, err = r.aggregateTraceCounts(ctx, d, query, "name", traceWhereOmit{domain: true}); err != nil {
		return biz.MonitorListResult{}, err
	}
	return res, nil
}

func (r *monitorRepo) ExistsRunnerCompletion(ctx context.Context, sessionID, invocationID string) (bool, error) {
	sessionID = strings.TrimSpace(sessionID)
	invocationID = strings.TrimSpace(invocationID)
	if sessionID == "" || invocationID == "" {
		return false, nil
	}
	d := r.data.Dialect()
	query := d.RenumberPlaceholders(`SELECT COUNT(*) FROM monitor_events WHERE deleted_at = '' AND event_key = 'runner.completion'
		 AND COALESCE(meta_session_id, ` + d.JSONExtract("metadata_json", "session_id") + `) = ?
		 AND COALESCE(meta_invocation_id, ` + d.JSONExtract("metadata_json", "invocation_id") + `) = ?`)
	var n int
	err := queryRowScan(ctx, r.data.RWDB().ReadDB(ctx),
		query, []any{sessionID, invocationID}, &n)
	if err != nil {
		return false, entErrToBizErr(err, "MONITOR")
	}
	return n > 0, nil
}

func (r *monitorRepo) PatchRunnerCompletionMetadata(ctx context.Context, sessionID, runID, invocationID, patchJSON string) (bool, error) {
	sessionID = strings.TrimSpace(sessionID)
	runID = strings.TrimSpace(runID)
	invocationID = strings.TrimSpace(invocationID)
	if sessionID == "" || strings.TrimSpace(patchJSON) == "" {
		return false, nil
	}
	// When both invocationID and runID are available, try combined match first for precision.
	if invocationID != "" && runID != "" && runID != invocationID {
		if patched, err := r.patchRunnerCompletionByDualKey(ctx, sessionID, invocationID, runID, patchJSON); err != nil || patched {
			return patched, err
		}
	}
	if invocationID != "" {
		if patched, err := r.patchRunnerCompletionByKey(ctx, sessionID, "invocation_id", invocationID, patchJSON); err != nil || patched {
			return patched, err
		}
	}
	if runID != "" && runID != invocationID {
		return r.patchRunnerCompletionByKey(ctx, sessionID, "run_id", runID, patchJSON)
	}
	return false, nil
}

func (r *monitorRepo) patchRunnerCompletionByDualKey(ctx context.Context, sessionID, invocationID, runID, patchJSON string) (bool, error) {
	d := r.data.Dialect()
	var id, existing string
	query := d.RenumberPlaceholders(`SELECT id, metadata_json FROM monitor_events WHERE deleted_at = '' AND event_key = 'runner.completion'
		 AND ` + d.JSONExtract("metadata_json", "session_id") + ` = ?
		 AND ` + d.JSONExtract("metadata_json", "invocation_id") + ` = ?
		 AND ` + d.JSONExtract("metadata_json", "run_id") + ` = ?
		 ORDER BY created_at DESC LIMIT 1`)
	err := queryRowScan(ctx, r.data.RWDB().ReadDB(ctx), query, []any{sessionID, invocationID, runID},
		&id, &existing)
	if ae, ok := apierror.From(err); ok && ae.Code == apierror.CodeNotFound {
		return false, nil
	}
	if err != nil {
		return false, entErrToBizErr(err, "MONITOR")
	}
	merged, err := mergeJSONMetadata(r.data.lg, existing, patchJSON)
	if err != nil {
		return false, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := r.data.RWDB().WriteDB(ctx).ExecContext(ctx,
		r.data.Dialect().RenumberPlaceholders(`UPDATE monitor_events SET metadata_json = ?, updated_at = ? WHERE id = ?`),
		merged, now, id,
	)
	if err != nil {
		return false, entErrToBizErr(err, "MONITOR")
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (r *monitorRepo) patchRunnerCompletionByKey(ctx context.Context, sessionID, jsonKey, jsonValue, patchJSON string) (bool, error) {
	jsonValue = strings.TrimSpace(jsonValue)
	if jsonValue == "" {
		return false, nil
	}
	safeKey, ok := safeJSONKey(jsonKey)
	if !ok {
		return false, nil
	}
	d := r.data.Dialect()
	var id, existing string
	query := d.RenumberPlaceholders(`SELECT id, metadata_json FROM monitor_events WHERE deleted_at = '' AND event_key = 'runner.completion'
		 AND ` + d.JSONExtract("metadata_json", "session_id") + ` = ?
		 AND ` + d.JSONExtract("metadata_json", safeKey) + ` = ?
		 ORDER BY created_at DESC LIMIT 1`)
	err := queryRowScan(ctx, r.data.RWDB().ReadDB(ctx), query, []any{sessionID, jsonValue}, &id, &existing)
	if ae, ok := apierror.From(err); ok && ae.Code == apierror.CodeNotFound {
		return false, nil
	}
	if err != nil {
		return false, entErrToBizErr(err, "MONITOR")
	}
	merged, err := mergeJSONMetadata(r.data.lg, existing, patchJSON)
	if err != nil {
		return false, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := r.data.RWDB().WriteDB(ctx).ExecContext(ctx,
		r.data.Dialect().RenumberPlaceholders(`UPDATE monitor_events SET metadata_json = ?, updated_at = ? WHERE id = ?`),
		merged, now, id,
	)
	if err != nil {
		return false, entErrToBizErr(err, "MONITOR")
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func mergeJSONMetadata(lg loggateway.Logger, existing, patch string) (string, error) {
	base := map[string]any{}
	if strings.TrimSpace(existing) != "" {
		if err := json.Unmarshal([]byte(existing), &base); err != nil {
			lg.Warn("unmarshal existing metadata failed, resetting base", loggateway.StepID("data.monitor"), loggateway.Err(err))
			base = map[string]any{}
		}
	}
	delta := map[string]any{}
	if err := json.Unmarshal([]byte(patch), &delta); err != nil {
		lg.Warn("unmarshal patch metadata failed", loggateway.StepID("data.monitor"), loggateway.Err(err))
		return existing, err
	}
	for k, v := range delta {
		base[k] = v
	}
	raw, err := json.Marshal(base)
	if err != nil {
		return existing, err
	}
	return string(raw), nil
}

func (r *monitorRepo) GetMonitorTrace(ctx context.Context, id string) (biz.MonitorPlatformRow, error) {
	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, r.data.Dialect().RenumberPlaceholders(sqlMonitorTracesGet), id)
	if err != nil {
		return biz.MonitorPlatformRow{}, entErrToBizErr(err, "MONITOR")
	}
	defer rows.Close()
	if !rows.Next() {
		return biz.MonitorPlatformRow{}, apierror.NotFound(apierror.DomainData, "not found")
	}
	return scanTracePlatformRow(rows)
}

func scanMonitorRows(resource string, rows *sql.Rows) ([]biz.MonitorPlatformRow, error) {
	var out []biz.MonitorPlatformRow
	for rows.Next() {
		item, err := scanMonitorPlatformRow(resource, rows)
		if err != nil {
			return nil, entErrToBizErr(err, "MONITOR")
		}
		out = append(out, item)
	}
	return out, entErrToBizErr(rows.Err(), "MONITOR")
}

func scanMonitorPlatformRow(resource string, row scanner) (biz.MonitorPlatformRow, error) {
	var (
		v                               biz.MonitorPlatformRow
		id, key, name                   string
		description, status             string
		metaJSON                        string
		createdAt, updatedAt, deletedAt string
	)
	v.Resource = resource
	err := row.Scan(&id, &key, &name, &description, &status, &metaJSON, &createdAt, &updatedAt, &deletedAt)
	if err != nil {
		return biz.MonitorPlatformRow{}, entErrToBizErr(err, "MONITOR")
	}
	v.ID = id
	v.Key = key
	v.Name = name
	v.Description = description
	v.Status = status
	v.Enabled = true
	v.SortOrder = 0
	v.MetadataJSON = metaJSON
	v.ConfigJSON = "{}"
	v.CreatedAt = createdAt
	v.UpdatedAt = updatedAt
	v.DeletedAt = deletedAt
	return v, nil
}

// scanTraceRows scans a batch of trace rows using the trace-specific column set.
func scanTraceRows(rows *sql.Rows) ([]biz.MonitorPlatformRow, error) {
	var out []biz.MonitorPlatformRow
	for rows.Next() {
		item, err := scanTracePlatformRow(rows)
		if err != nil {
			return nil, entErrToBizErr(err, "MONITOR")
		}
		out = append(out, item)
	}
	return out, entErrToBizErr(rows.Err(), "MONITOR")
}

// scanTracePlatformRow scans a single monitor_traces row with extended columns
// (agent_id, provider, model, duration/token aggregates) that are not present in the events table,
// plus the agent_name/team_name display names resolved by sqlMonitorTracesNames.
func scanTracePlatformRow(row scanner) (biz.MonitorPlatformRow, error) {
	var (
		v                               biz.MonitorPlatformRow
		id, key, name                   string
		description, status             string
		agentID, provider, model        string
		metaJSON                        string
		createdAt, updatedAt, deletedAt string
		durationMs                      int64
		spanCount, errorCount           int
		totalTokens                     int64
		totalCostUsd                    float64
		agentName, teamName             string
		sessionID, runID                string
		sessionTitle                    string
	)
	err := row.Scan(&id, &key, &name, &description, &status, &agentID, &provider, &model, &metaJSON, &createdAt, &updatedAt, &deletedAt,
		&durationMs, &spanCount, &errorCount, &totalTokens, &totalCostUsd, &sessionID, &runID, &agentName, &teamName, &sessionTitle)
	if err != nil {
		return biz.MonitorPlatformRow{}, entErrToBizErr(err, "MONITOR")
	}
	cfg, _ := json.Marshal(map[string]any{
		"duration_ms":    durationMs,
		"span_count":     spanCount,
		"error_count":    errorCount,
		"total_tokens":   totalTokens,
		"total_cost_usd": totalCostUsd,
		// The stored name column carries the run domain (chat/team/graph/...);
		// keep it for the type badge while Name below carries the display name.
		"domain": name,
	})
	// Display name: team run → team display name; chat run → session title
	// (the user's first message); agent run → agent display name; dangling
	// refs → stored domain so the row stays identifiable.
	displayName := name
	if teamName != "" {
		displayName = teamName
	} else if sessionTitle != "" {
		displayName = sessionTitle
	} else if agentName != "" {
		displayName = agentName
	}
	v.Resource = "monitor-traces"
	v.ID = id
	v.Key = key
	v.Name = displayName
	v.Description = description
	v.Status = status
	v.Enabled = true
	v.SortOrder = 0
	v.AgentID = agentID
	v.Provider = provider
	v.Model = model
	v.MetadataJSON = metaJSON
	v.ConfigJSON = string(cfg)
	v.CreatedAt = createdAt
	v.UpdatedAt = updatedAt
	v.DeletedAt = deletedAt
	v.AgentName = agentName
	v.TeamName = teamName
	v.SessionID = sessionID
	v.RunID = runID
	return v, nil
}

// allowedJSONKeys is a whitelist for json_extract path construction in SQL queries.
var allowedJSONKeys = map[string]string{
	"invocation_id": "invocation_id",
	"run_id":        "run_id",
}

func safeJSONKey(key string) (string, bool) {
	if k, ok := allowedJSONKeys[key]; ok {
		return k, true
	}
	return "", false
}
