package data

import (
	"context"
	"fmt"
	"strings"

	"aranea-agents/internal/biz"
	"aranea-agents/pkg/apierror"
)

type teamGraphSessionRepo struct {
	data *Data
}

var _ biz.TeamGraphSessionRepo = (*teamGraphSessionRepo)(nil)

func NewTeamGraphSessionRepo(d *Data) biz.TeamGraphSessionRepo {
	return &teamGraphSessionRepo{data: d}
}

func (r *teamGraphSessionRepo) readDB(ctx context.Context) execer {
	if r == nil || r.data == nil {
		return nil
	}
	return r.data.RWDB().ReadDB(ctx)
}

func (r *teamGraphSessionRepo) writeDB(ctx context.Context) execer {
	if r == nil || r.data == nil {
		return nil
	}
	return r.data.RWDB().WriteDB(ctx)
}

const teamGraphSessionSelectSQL = `
SELECT exec_id, team_run_id, team_id, team_key, session_id, spirit_session_id, input_preview, definition_json,
  workspace_id, project_root, status, registered_at, last_activity_at, created_at, updated_at
FROM team_graph_sessions`

func scanTeamGraphSessionRow(scanner interface {
	Scan(dest ...any) error
}) (biz.TeamGraphSession, error) {
	var s biz.TeamGraphSession
	err := scanner.Scan(
		&s.ExecID, &s.TeamRunID, &s.TeamID, &s.TeamKey, &s.SessionID, &s.SpiritSessionID,
		&s.InputPreview, &s.DefinitionJSON, &s.WorkspaceID, &s.ProjectRoot,
		&s.Status, &s.RegisteredAt, &s.LastActivityAt,
		&s.CreatedAt, &s.UpdatedAt,
	)
	return s, err
}

func (r *teamGraphSessionRepo) SaveSession(ctx context.Context, sess biz.TeamGraphSession) error {
	db := r.writeDB(ctx)
	if db == nil {
		return nil
	}
	now := nowRFC3339()
	if sess.CreatedAt == "" {
		sess.CreatedAt = now
	}
	if sess.UpdatedAt == "" {
		sess.UpdatedAt = now
	}
	if sess.RegisteredAt == "" {
		sess.RegisteredAt = now
	}
	if sess.LastActivityAt == "" {
		sess.LastActivityAt = now
	}
	_, err := db.ExecContext(ctx, r.data.Dialect().RenumberPlaceholders(`
INSERT INTO team_graph_sessions
  (exec_id, team_run_id, team_id, team_key, session_id, spirit_session_id, input_preview, definition_json,
   workspace_id, project_root, status, registered_at, last_activity_at, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(exec_id) DO UPDATE SET
  team_run_id=excluded.team_run_id,
  team_id=excluded.team_id,
  team_key=excluded.team_key,
  session_id=excluded.session_id,
  spirit_session_id=excluded.spirit_session_id,
  input_preview=excluded.input_preview,
  definition_json=excluded.definition_json,
  workspace_id=excluded.workspace_id,
  project_root=excluded.project_root,
  status=excluded.status,
  registered_at=excluded.registered_at,
  last_activity_at=excluded.last_activity_at,
  updated_at=excluded.updated_at`),
		sess.ExecID, sess.TeamRunID, sess.TeamID, sess.TeamKey, sess.SessionID, sess.SpiritSessionID,
		sess.InputPreview, sess.DefinitionJSON, sess.WorkspaceID, sess.ProjectRoot,
		sess.Status, sess.RegisteredAt, sess.LastActivityAt,
		sess.CreatedAt, sess.UpdatedAt,
	)
	return entErrToBizErr(err, "TEAM_GRAPH_SESSION")
}

func (r *teamGraphSessionRepo) UpdateSessionStatus(ctx context.Context, execID, status string) error {
	db := r.writeDB(ctx)
	if db == nil {
		return nil
	}
	now := nowRFC3339()
	_, err := db.ExecContext(ctx,
		r.data.Dialect().RenumberPlaceholders(`
UPDATE team_graph_sessions SET status=?, last_activity_at=?, updated_at=?
WHERE exec_id=?`),
		status, now, now, strings.TrimSpace(execID),
	)
	return entErrToBizErr(err, "TEAM_GRAPH_SESSION")
}

func (r *teamGraphSessionRepo) GetSession(ctx context.Context, execID string) (biz.TeamGraphSession, error) {
	db := r.readDB(ctx)
	if db == nil {
		return biz.TeamGraphSession{}, apierror.NotFound(apierror.DomainTeam, "not found")
	}
	rows, err := db.QueryContext(ctx,
		r.data.Dialect().RenumberPlaceholders(teamGraphSessionSelectSQL+` WHERE exec_id=? LIMIT 1`),
		strings.TrimSpace(execID))
	if err != nil {
		return biz.TeamGraphSession{}, entErrToBizErr(err, "TEAM_GRAPH_SESSION")
	}
	defer rows.Close()
	if !rows.Next() {
		return biz.TeamGraphSession{}, apierror.NotFound(apierror.DomainTeam, "not found")
	}
	return scanTeamGraphSessionRow(rows)
}

func (r *teamGraphSessionRepo) ListActiveSessions(ctx context.Context) ([]biz.TeamGraphSession, error) {
	db := r.readDB(ctx)
	if db == nil {
		return nil, nil
	}
	rows, err := db.QueryContext(ctx,
		r.data.Dialect().RenumberPlaceholders(teamGraphSessionSelectSQL+
			` WHERE status IN (?, ?) ORDER BY created_at ASC`),
		biz.TeamRunStatusRunning, biz.TeamRunStatusWaitingHuman)
	if err != nil {
		return nil, entErrToBizErr(err, "TEAM_GRAPH_SESSION")
	}
	defer rows.Close()
	var out []biz.TeamGraphSession
	for rows.Next() {
		s, err := scanTeamGraphSessionRow(rows)
		if err != nil {
			return nil, entErrToBizErr(err, "TEAM_GRAPH_SESSION")
		}
		out = append(out, s)
	}
	return out, nil
}

func (r *teamGraphSessionRepo) DeleteSession(ctx context.Context, execID string) error {
	db := r.writeDB(ctx)
	if db == nil {
		return nil
	}
	_, err := db.ExecContext(ctx,
		r.data.Dialect().RenumberPlaceholders(`DELETE FROM team_graph_sessions WHERE exec_id=?`),
		strings.TrimSpace(execID))
	return entErrToBizErr(err, "TEAM_GRAPH_SESSION")
}

func (r *teamGraphSessionRepo) MarkOrphanedSessionsTerminal(ctx context.Context, execIDs []string) (int, error) {
	db := r.writeDB(ctx)
	if db == nil {
		return 0, nil
	}
	ids := make([]string, 0, len(execIDs))
	seen := make(map[string]struct{}, len(execIDs))
	for _, execID := range execIDs {
		execID = strings.TrimSpace(execID)
		if execID == "" {
			continue
		}
		if _, ok := seen[execID]; ok {
			continue
		}
		seen[execID] = struct{}{}
		ids = append(ids, execID)
	}
	if len(ids) == 0 {
		return 0, nil
	}
	now := nowRFC3339()
	args := make([]any, 0, len(ids)+4)
	args = append(args, biz.TeamRunStatusCancelled, now, now, biz.TeamRunStatusRunning)
	for _, execID := range ids {
		args = append(args, execID)
	}
	query := r.data.Dialect().RenumberPlaceholders(fmt.Sprintf(`
UPDATE team_graph_sessions
SET status=?, last_activity_at=?, updated_at=?
WHERE status=? AND exec_id IN (%s)`, strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")))
	res, err := db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, entErrToBizErr(err, "TEAM_GRAPH_SESSION")
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}
