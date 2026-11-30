package team

import (
	"context"
	"testing"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/loggateway"
)

type workspaceRecoveryBackend struct {
	TeamGraphExecutionBackend
	recover func(context.Context, string) (*biz.GraphExecution, error)
}

func (b *workspaceRecoveryBackend) RecoverOrphanedExecution(ctx context.Context, executionID string) (*biz.GraphExecution, error) {
	return b.recover(ctx, executionID)
}

func TestRecoverSessionsRestoresSharedWorkspace(t *testing.T) {
	base := t.TempDir()
	root, err := workspace.DeriveProjectRoot(base, "ws-1", "team-1", "sess-1")
	if err != nil {
		t.Fatal(err)
	}
	var called bool
	backend := &workspaceRecoveryBackend{
		TeamGraphExecutionBackend: newCoordTestBackend(),
		recover: func(ctx context.Context, executionID string) (*biz.GraphExecution, error) {
			called = true
			if executionID != "exec-1" || workspace.IDFromContext(ctx) != "ws-1" {
				t.Fatalf("recovery identity = %q/%q", executionID, workspace.IDFromContext(ctx))
			}
			if got, ok := workspace.ProjectRootFromContext(ctx); !ok || got != root {
				t.Fatalf("recovery project root = %q, %v; want %q, true", got, ok, root)
			}
			return &biz.GraphExecution{ID: executionID, Status: biz.TeamRunStatusRunning}, nil
		},
	}
	repo := &memTeamRunRepoCoord{runs: map[string]biz.TeamRunRecord{
		"run-1": {ID: "run-1", TeamID: "team-id-1", SessionID: "sess-1", Status: biz.TeamRunStatusRunning, DefinitionSnapshotJSON: `{"shared_project_workspace":true}`},
	}}
	sessRepo := newMemSessionRepo()
	if err := sessRepo.SaveSession(context.Background(), biz.TeamGraphSession{
		ExecID: "exec-1", TeamRunID: "run-1", TeamID: "team-id-1", TeamKey: "team-1", SessionID: "sess-1",
		WorkspaceID: "ws-1", ProjectRoot: root, Status: biz.TeamRunStatusRunning,
		DefinitionJSON: `{"shared_project_workspace":true}`,
	}); err != nil {
		t.Fatal(err)
	}
	coord := NewTeamGraphRunCoordinator(backend, repo, repo, repo, nil, nil, sessRepo, nil, loggateway.NewNoop())
	coord.SetWorkspaceRootResolver(staticWorkspaceRoots(base))
	coord.RecoverSessions(context.Background())
	t.Cleanup(func() { coord.stopWatch("exec-1") })
	if !called {
		t.Fatal("orphan recovery was not called")
	}
	if !coord.WasStartupResumed("run-1") {
		t.Fatal("successfully recovered run must be marked startup-resumed")
	}
	stored, err := sessRepo.GetSession(context.Background(), "exec-1")
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != biz.TeamRunStatusRunning {
		t.Fatalf("crash-resumed session status=%q, want running", stored.Status)
	}
}

func TestRecoverSessionsRejectsWaitingSharedSessionWithoutRoot(t *testing.T) {
	repo := &memTeamRunRepoCoord{runs: map[string]biz.TeamRunRecord{
		"run-1": {ID: "run-1", TeamID: "team-1", SessionID: "sess-1", Status: biz.TeamRunStatusWaitingHuman, DefinitionSnapshotJSON: `{"shared_project_workspace":true}`},
	}}
	sessRepo := newMemSessionRepo()
	if err := sessRepo.SaveSession(context.Background(), biz.TeamGraphSession{
		ExecID: "exec-1", TeamRunID: "run-1", TeamID: "team-1", SessionID: "sess-1",
		WorkspaceID: "ws-1", Status: biz.TeamRunStatusWaitingHuman,
		DefinitionJSON: `{"shared_project_workspace":true}`,
	}); err != nil {
		t.Fatal(err)
	}
	coord := NewTeamGraphRunCoordinator(newCoordTestBackend(), repo, repo, repo, nil, nil, sessRepo, nil, loggateway.NewNoop())
	coord.RecoverSessions(context.Background())
	if coord.session("exec-1") != nil {
		t.Fatal("waiting session with missing workspace must not be restored")
	}
	run, err := repo.GetTeamRunByID(context.Background(), "run-1")
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != biz.TeamRunStatusFailed {
		t.Fatalf("run status = %q, want failed", run.Status)
	}
}
