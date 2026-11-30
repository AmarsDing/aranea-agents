package data

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/data/testhelper"
	"aranea-agents/pkg/loggateway"
)

func TestTeamGraphSessionRepo_ProjectWorkspaceRoundTrip(t *testing.T) {
	client, rawDB := testhelper.SetupTestPG(t)
	d := &Data{}
	d.SetEntClientForTest(client, rawDB, loggateway.NewNoop())
	repo := NewTeamGraphSessionRepo(d)
	ctx := context.Background()
	if err := EnsureTeamGraphSessionSchema(ctx, rawDB); err != nil {
		t.Fatalf("ensure team_graph_sessions schema: %v", err)
	}
	want := biz.TeamGraphSession{
		ExecID:          "exec-workspace",
		TeamRunID:       "run-workspace",
		TeamID:          "team-id-1",
		TeamKey:         "team-1",
		SessionID:       "sess-1",
		SpiritSessionID: "spirit-1",
		DefinitionJSON:  `{"shared_project_workspace":true}`,
		WorkspaceID:     "ws-1",
		ProjectRoot:     filepath.Join(t.TempDir(), "workspace", "ws-1", "projects", "team-1", "sess-1"),
		Status:          biz.TeamRunStatusRunning,
	}
	if err := repo.SaveSession(ctx, want); err != nil {
		t.Fatal(err)
	}
	got, err := repo.GetSession(ctx, want.ExecID)
	if err != nil {
		t.Fatal(err)
	}
	if got.TeamID != want.TeamID || got.TeamKey != want.TeamKey || got.WorkspaceID != want.WorkspaceID || got.ProjectRoot != want.ProjectRoot {
		t.Fatalf("identity/workspace round trip = %q/%q/%q/%q, want %q/%q/%q/%q", got.TeamID, got.TeamKey, got.WorkspaceID, got.ProjectRoot, want.TeamID, want.TeamKey, want.WorkspaceID, want.ProjectRoot)
	}
	want.ProjectRoot = filepath.Join(t.TempDir(), "workspace", "ws-1", "projects", "team-1", "sess-1")
	if err := repo.SaveSession(ctx, want); err != nil {
		t.Fatal(err)
	}
	got, err = repo.GetSession(ctx, want.ExecID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ProjectRoot != want.ProjectRoot {
		t.Fatalf("updated project root = %q, want %q", got.ProjectRoot, want.ProjectRoot)
	}
}

func TestTeamGraphSessionRepo_MarksOnlySnapshotOrphans(t *testing.T) {
	client, rawDB := testhelper.SetupTestPG(t)
	d := &Data{}
	d.SetEntClientForTest(client, rawDB, loggateway.NewNoop())
	repo := NewTeamGraphSessionRepo(d)
	ctx := context.Background()
	if err := EnsureTeamGraphSessionSchema(ctx, rawDB); err != nil {
		t.Fatal(err)
	}
	for _, sess := range []biz.TeamGraphSession{
		{ExecID: "exec-resumed", TeamRunID: "run-resumed", Status: biz.TeamRunStatusRunning},
		{ExecID: "exec-orphan", TeamRunID: "run-orphan", Status: biz.TeamRunStatusRunning},
		{ExecID: "exec-new", TeamRunID: "run-new", Status: biz.TeamRunStatusRunning},
		{ExecID: "exec-waiting", TeamRunID: "run-waiting", Status: biz.TeamRunStatusWaitingHuman},
	} {
		if err := repo.SaveSession(ctx, sess); err != nil {
			t.Fatal(err)
		}
	}
	n, err := repo.MarkOrphanedSessionsTerminal(ctx, []string{"exec-orphan", "", "exec-orphan"})
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("cancelled=%d, want 1", n)
	}
	for execID, want := range map[string]string{
		"exec-resumed": biz.TeamRunStatusRunning,
		"exec-orphan":  biz.TeamRunStatusCancelled,
		"exec-new":     biz.TeamRunStatusRunning,
		"exec-waiting": biz.TeamRunStatusWaitingHuman,
	} {
		got, err := repo.GetSession(ctx, execID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != want {
			t.Errorf("%s status=%q, want %q", execID, got.Status, want)
		}
	}
}

func TestTeamGraphProjectWorkspaceMigrationUpgradesExistingTable(t *testing.T) {
	db := testhelper.SetupTestPGRaw(t)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `CREATE TABLE team_graph_sessions (
	  exec_id TEXT PRIMARY KEY,
	  team_run_id TEXT NOT NULL DEFAULT '',
	  team_id TEXT NOT NULL DEFAULT '',
	  session_id TEXT NOT NULL DEFAULT '',
	  spirit_session_id TEXT NOT NULL DEFAULT '',
	  input_preview TEXT NOT NULL DEFAULT '',
	  definition_json TEXT NOT NULL DEFAULT '',
	  status TEXT NOT NULL DEFAULT 'running',
	  registered_at TEXT NOT NULL DEFAULT '',
	  last_activity_at TEXT NOT NULL DEFAULT '',
	  created_at TEXT NOT NULL DEFAULT '',
	  updated_at TEXT NOT NULL DEFAULT ''
	)`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO team_graph_sessions(exec_id, team_run_id, session_id) VALUES('exec-old','run-old','sess-old')`); err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile(filepath.Join("sql", "migrations", "20261343_team_graph_project_workspace.sql"))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := db.ExecContext(ctx, string(migration)); err != nil {
			t.Fatalf("apply migration pass %d: %v", i+1, err)
		}
	}
	var teamKey, workspaceID, projectRoot string
	if err := db.QueryRowContext(ctx, `SELECT team_key, workspace_id, project_root FROM team_graph_sessions WHERE exec_id='exec-old'`).Scan(&teamKey, &workspaceID, &projectRoot); err != nil {
		t.Fatal(err)
	}
	if teamKey != "" || workspaceID != "" || projectRoot != "" {
		t.Fatalf("legacy metadata=%q/%q/%q, want empty defaults", teamKey, workspaceID, projectRoot)
	}
}
