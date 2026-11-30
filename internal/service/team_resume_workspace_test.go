package service

import (
	"context"
	"errors"
	"testing"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/sandbox"
	"aranea-agents/internal/workspace"
)

type resumeWorkspaceSessionReader struct {
	sess biz.TeamGraphSession
	err  error
}

func (r *resumeWorkspaceSessionReader) GetSession(context.Context, string) (biz.TeamGraphSession, error) {
	return r.sess, r.err
}

func (r *resumeWorkspaceSessionReader) ListActiveSessions(context.Context) ([]biz.TeamGraphSession, error) {
	return []biz.TeamGraphSession{r.sess}, r.err
}

type staticResumeWorkspaceRoots string

func (r staticResumeWorkspaceRoots) GetRootDirectory(context.Context) (string, error) {
	return string(r), nil
}

func TestRestoreTeamResumeWorkspaceMarksCCGSGameWeb(t *testing.T) {
	base := t.TempDir()
	root, err := workspace.DeriveProjectRoot(base, "ws-1", "ccgs-team-combat", "sess-1")
	if err != nil {
		t.Fatal(err)
	}
	run := biz.TeamRunRecord{
		ID: "run-1", TeamID: "ccgs-team-id", SessionID: "sess-1", GraphExecutionID: "exec-1",
		DefinitionSnapshotJSON: `{"shared_project_workspace":true}`,
	}
	reader := &resumeWorkspaceSessionReader{sess: biz.TeamGraphSession{
		ExecID: "exec-1", TeamRunID: "run-1", TeamID: "ccgs-team-id", TeamKey: "ccgs-team-combat", SessionID: "sess-1", WorkspaceID: "ws-1", ProjectRoot: root,
	}}
	ctx, err := restoreTeamResumeWorkspace(workspace.WithContext(context.Background(), "ws-1"), run, reader, staticResumeWorkspaceRoots(base))
	if err != nil {
		t.Fatal(err)
	}
	if profile, ok := sandbox.ProfileFromContext(ctx); !ok || profile != sandbox.GameWebProfileName {
		t.Fatalf("resume profile=(%q, %v), want game-web", profile, ok)
	}
}

func TestRestoreTeamResumeWorkspace(t *testing.T) {
	base := t.TempDir()
	root, err := workspace.DeriveProjectRoot(base, "ws-1", "team-1", "sess-1")
	if err != nil {
		t.Fatal(err)
	}
	baseRun := biz.TeamRunRecord{
		ID:                     "run-1",
		TeamID:                 "team-id-1",
		SessionID:              "sess-1",
		GraphExecutionID:       "exec-1",
		DefinitionSnapshotJSON: `{"shared_project_workspace":true}`,
	}
	baseSession := biz.TeamGraphSession{
		ExecID:      "exec-1",
		TeamRunID:   "run-1",
		TeamID:      "team-id-1",
		TeamKey:     "team-1",
		SessionID:   "sess-1",
		WorkspaceID: "ws-1",
		ProjectRoot: root,
	}
	tests := []struct {
		name    string
		run     biz.TeamRunRecord
		reader  biz.TeamGraphSessionReader
		wantErr bool
	}{
		{name: "shared", run: baseRun, reader: &resumeWorkspaceSessionReader{sess: baseSession}},
		{name: "legacy", run: biz.TeamRunRecord{DefinitionSnapshotJSON: `{}`}},
		{name: "reader unavailable", run: baseRun, wantErr: true},
		{name: "read failed", run: baseRun, reader: &resumeWorkspaceSessionReader{err: errors.New("read failed")}, wantErr: true},
		{name: "run mismatch", run: baseRun, reader: &resumeWorkspaceSessionReader{sess: biz.TeamGraphSession{ExecID: "exec-1", TeamRunID: "other", SessionID: "sess-1", WorkspaceID: "ws-1", ProjectRoot: "project-root"}}, wantErr: true},
		{name: "session mismatch", run: baseRun, reader: &resumeWorkspaceSessionReader{sess: biz.TeamGraphSession{ExecID: "exec-1", TeamRunID: "run-1", SessionID: "other", WorkspaceID: "ws-1", ProjectRoot: "project-root"}}, wantErr: true},
		{name: "workspace mismatch", run: baseRun, reader: &resumeWorkspaceSessionReader{sess: biz.TeamGraphSession{ExecID: "exec-1", TeamRunID: "run-1", SessionID: "sess-1", WorkspaceID: "ws-2", ProjectRoot: "project-root"}}, wantErr: true},
		{name: "team identity mismatch", run: biz.TeamRunRecord{ID: "run-1", TeamID: "team-other", SessionID: "sess-1", GraphExecutionID: "exec-1", DefinitionSnapshotJSON: `{"shared_project_workspace":true}`}, reader: &resumeWorkspaceSessionReader{sess: baseSession}, wantErr: true},
		{name: "root outside workspace", run: baseRun, reader: &resumeWorkspaceSessionReader{sess: biz.TeamGraphSession{ExecID: "exec-1", TeamRunID: "run-1", SessionID: "sess-1", WorkspaceID: "ws-1", ProjectRoot: t.TempDir()}}, wantErr: true},
		{name: "missing root", run: baseRun, reader: &resumeWorkspaceSessionReader{sess: biz.TeamGraphSession{ExecID: "exec-1", TeamRunID: "run-1", SessionID: "sess-1", WorkspaceID: "ws-1"}}, wantErr: true},
		{name: "missing workspace", run: baseRun, reader: &resumeWorkspaceSessionReader{sess: biz.TeamGraphSession{ExecID: "exec-1", TeamRunID: "run-1", SessionID: "sess-1", ProjectRoot: "project-root"}}, wantErr: true},
		{name: "missing execution", run: biz.TeamRunRecord{ID: "run-1", SessionID: "sess-1", DefinitionSnapshotJSON: `{"shared_project_workspace":true}`}, reader: &resumeWorkspaceSessionReader{sess: baseSession}, wantErr: true},
		{name: "malformed definition", run: biz.TeamRunRecord{DefinitionSnapshotJSON: `{`}, reader: &resumeWorkspaceSessionReader{sess: baseSession}, wantErr: true},
		{name: "empty definition with workspace", run: biz.TeamRunRecord{ID: "run-1", SessionID: "sess-1", GraphExecutionID: "exec-1"}, reader: &resumeWorkspaceSessionReader{sess: baseSession}, wantErr: true},
		{name: "non-shared definition with workspace", run: biz.TeamRunRecord{ID: "run-1", SessionID: "sess-1", GraphExecutionID: "exec-1", DefinitionSnapshotJSON: `{}`}, reader: &resumeWorkspaceSessionReader{sess: baseSession}, wantErr: true},
		{name: "legacy graph without workspace", run: biz.TeamRunRecord{ID: "run-1", SessionID: "sess-1", GraphExecutionID: "exec-1", DefinitionSnapshotJSON: `{}`}, reader: &resumeWorkspaceSessionReader{sess: biz.TeamGraphSession{ExecID: "exec-1", TeamRunID: "run-1", SessionID: "sess-1"}}},
		{name: "legacy graph reader unavailable", run: biz.TeamRunRecord{ID: "run-1", SessionID: "sess-1", GraphExecutionID: "exec-1", DefinitionSnapshotJSON: `{}`}, wantErr: true},
		{name: "execution mismatch", run: baseRun, reader: &resumeWorkspaceSessionReader{sess: biz.TeamGraphSession{ExecID: "other", TeamRunID: "run-1", SessionID: "sess-1", WorkspaceID: "ws-1", ProjectRoot: "project-root"}}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := workspace.WithContext(context.Background(), "ws-1")
			got, err := restoreTeamResumeWorkspace(ctx, tt.run, tt.reader, staticResumeWorkspaceRoots(base))
			if (err != nil) != tt.wantErr {
				t.Fatalf("restore error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if tt.name == "shared" {
				if workspace.IDFromContext(got) != "ws-1" {
					t.Fatalf("workspace ID = %q", workspace.IDFromContext(got))
				}
				if root, ok := workspace.ProjectRootFromContext(got); !ok || root != baseSession.ProjectRoot {
					t.Fatalf("project root = %q, %v", root, ok)
				}
			} else if _, ok := workspace.ProjectRootFromContext(got); ok {
				t.Fatal("legacy run must not gain a shared project root")
			}
		})
	}
}
