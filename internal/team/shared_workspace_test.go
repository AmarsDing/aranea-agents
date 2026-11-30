package team

import (
	"context"
	"errors"
	"testing"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/sandbox"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/loggateway"
)

type staticWorkspaceRoots string

func (r staticWorkspaceRoots) GetRootDirectory(context.Context) (string, error) {
	return string(r), nil
}

func TestTeamGraphRunSessionResumeContextSharedWorkspace(t *testing.T) {
	base := t.TempDir()
	root, err := workspace.DeriveProjectRoot(base, "ws-1", "team-1", "sess-1")
	if err != nil {
		t.Fatal(err)
	}
	sess := &teamGraphRunSession{
		teamID:         "team-id-1",
		teamKey:        "team-1",
		sessionID:      "sess-1",
		workspaceID:    "ws-1",
		projectRoot:    root,
		definitionJSON: `{"shared_project_workspace":true}`,
	}
	coord := NewTeamGraphRunCoordinator(nil, nil, nil, nil, nil, nil, nil, nil, loggateway.NewNoop())
	coord.SetWorkspaceRootResolver(staticWorkspaceRoots(base))
	ctx, err := coord.resumeContext(workspace.WithContext(context.Background(), "ws-other"), sess)
	if err != nil {
		t.Fatal(err)
	}
	if got := workspace.IDFromContext(ctx); got != "ws-1" {
		t.Fatalf("workspace ID = %q, want ws-1", got)
	}
	if got, ok := workspace.ProjectRootFromContext(ctx); !ok || got != root {
		t.Fatalf("project root = %q, %v; want %q, true", got, ok, root)
	}
}

func TestTeamGraphRunSessionResumeContextRejectsIdentityMismatch(t *testing.T) {
	base := t.TempDir()
	root, err := workspace.DeriveProjectRoot(base, "ws-1", "team-1", "sess-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, team, session string }{
		{name: "wrong team", team: "team-2", session: "sess-1"},
		{name: "wrong session", team: "team-1", session: "sess-2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sess := &teamGraphRunSession{teamID: tc.team, teamKey: tc.team, sessionID: tc.session, workspaceID: "ws-1", projectRoot: root, definitionJSON: `{"shared_project_workspace":true}`}
			coord := NewTeamGraphRunCoordinator(nil, nil, nil, nil, nil, nil, nil, nil, loggateway.NewNoop())
			coord.SetWorkspaceRootResolver(staticWorkspaceRoots(base))
			ctx, err := coord.resumeContext(context.Background(), sess)
			if err == nil {
				t.Fatal("identity mismatch was accepted")
			}
			if _, ok := workspace.ProjectRootFromContext(ctx); ok {
				t.Fatal("invalid root was installed in context")
			}
		})
	}
}

func TestWithCCGSGameWebProfile(t *testing.T) {
	base := t.TempDir()
	ccgsRoot, err := workspace.DeriveProjectRoot(base, "ws-1", "ccgs-team-combat", "sess-1")
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithCCGSGameWebProfile(context.Background(), ccgsRoot)
	if profile, ok := sandbox.ProfileFromContext(ctx); !ok || profile != sandbox.GameWebProfileName {
		t.Fatalf("CCGS resume profile=(%q, %v), want game-web", profile, ok)
	}
	otherRoot, err := workspace.DeriveProjectRoot(base, "ws-1", "team-1", "sess-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := sandbox.ProfileFromContext(WithCCGSGameWebProfile(context.Background(), otherRoot)); ok {
		t.Fatal("non-CCGS shared team must not gain game-web routing")
	}
}

func TestTeamGraphRunSessionResumeContextRejectsIncompleteWorkspace(t *testing.T) {
	tests := []struct {
		name string
		sess teamGraphRunSession
	}{
		{name: "missing root", sess: teamGraphRunSession{workspaceID: "ws-1", definitionJSON: `{"shared_project_workspace":true}`}},
		{name: "missing workspace", sess: teamGraphRunSession{projectRoot: "root", definitionJSON: `{"shared_project_workspace":true}`}},
		{name: "malformed definition", sess: teamGraphRunSession{workspaceID: "ws-1", projectRoot: "root", definitionJSON: `{`}},
		{name: "root without workspace", sess: teamGraphRunSession{projectRoot: "root", definitionJSON: `{}`}},
		{name: "workspace without root", sess: teamGraphRunSession{workspaceID: "ws-1", definitionJSON: `{}`}},
		{name: "empty definition with workspace", sess: teamGraphRunSession{workspaceID: "ws-1", projectRoot: "root"}},
		{name: "empty definition with root", sess: teamGraphRunSession{projectRoot: "root"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			coord := NewTeamGraphRunCoordinator(nil, nil, nil, nil, nil, nil, nil, nil, loggateway.NewNoop())
			if _, err := coord.resumeContext(context.Background(), &tt.sess); err == nil {
				t.Fatal("expected workspace validation error")
			}
		})
	}
}

func TestTeamGraphRunCoordinatorPersistsSharedWorkspace(t *testing.T) {
	base := t.TempDir()
	root, err := workspace.DeriveProjectRoot(base, "ws-1", "team-1", "sess-1")
	if err != nil {
		t.Fatal(err)
	}
	repo := &memTeamRunRepoCoord{runs: map[string]biz.TeamRunRecord{
		"run-1": {ID: "run-1", TeamID: "team-id-1", SessionID: "sess-1", DefinitionSnapshotJSON: `{"shared_project_workspace":true}`},
	}}
	sessRepo := newMemSessionRepo()
	coord := NewTeamGraphRunCoordinator(newCoordTestBackend(), repo, repo, repo, nil, nil, sessRepo, nil, loggateway.NewNoop())
	coord.SetWorkspaceRootResolver(staticWorkspaceRoots(base))
	ctx := workspace.WithContext(context.Background(), "ws-1")
	ctx = workspace.WithProjectRoot(ctx, root)
	ct := biz.NewCompiledTeam(biz.GraphBuildConfig{Nodes: []biz.NodeDef{{ID: "review-1", Type: "review"}}}, nil, nil, nil)
	if err := coord.RegisterTeamGraphExecution(ctx, "exec-1", "sess-1", "sess-1", "team-id-1", "team-1", "run-1", "", ct); err != nil {
		t.Fatal(err)
	}
	stored, err := sessRepo.GetSession(ctx, "exec-1")
	if err != nil {
		t.Fatal(err)
	}
	if stored.TeamID != "team-id-1" || stored.TeamKey != "team-1" || stored.WorkspaceID != "ws-1" || stored.ProjectRoot != root {
		t.Fatalf("stored identity/workspace = %q/%q/%q/%q, want team-id-1/team-1/ws-1/%q", stored.TeamID, stored.TeamKey, stored.WorkspaceID, stored.ProjectRoot, root)
	}
	restored := coord.restoreSession(stored)
	if restored.teamID != "team-id-1" || restored.teamKey != "team-1" || restored.workspaceID != "ws-1" || restored.projectRoot != root {
		t.Fatalf("restored identity/workspace = %q/%q/%q/%q, want team-id-1/team-1/ws-1/%q", restored.teamID, restored.teamKey, restored.workspaceID, restored.projectRoot, root)
	}
}

func TestTeamGraphRunCoordinatorRejectsSharedRegistrationWithoutRoot(t *testing.T) {
	repo := &memTeamRunRepoCoord{runs: map[string]biz.TeamRunRecord{
		"run-1": {ID: "run-1", SessionID: "sess-1", DefinitionSnapshotJSON: `{"shared_project_workspace":true}`},
	}}
	coord := NewTeamGraphRunCoordinator(newCoordTestBackend(), repo, repo, repo, nil, nil, newMemSessionRepo(), nil, loggateway.NewNoop())
	ct := biz.NewCompiledTeam(biz.GraphBuildConfig{Nodes: []biz.NodeDef{{ID: "review-1", Type: "review"}}}, nil, nil, nil)
	if err := coord.RegisterTeamGraphExecution(context.Background(), "exec-1", "sess-1", "sess-1", "team-1", "team-1", "run-1", "", ct); err == nil {
		t.Fatal("shared registration without project root must fail")
	}
	if coord.session("exec-1") != nil {
		t.Fatal("failed registration must not create an in-memory session")
	}
}

func TestTeamGraphRegistrationFailsClosedBeforeBackend(t *testing.T) {
	tests := []struct {
		name   string
		run    biz.TeamRunRecord
		getErr error
	}{
		{name: "reader error", getErr: errors.New("read failed")},
		{name: "malformed definition", run: biz.TeamRunRecord{ID: "run-1", DefinitionSnapshotJSON: `{`}},
		{name: "empty definition with workspace", run: biz.TeamRunRecord{ID: "run-1"}},
		{name: "non-shared definition with workspace", run: biz.TeamRunRecord{ID: "run-1", DefinitionSnapshotJSON: `{}`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &memTeamRunRepoCoord{runs: map[string]biz.TeamRunRecord{"run-1": tt.run}, getErr: tt.getErr}
			backend := newCoordTestBackend()
			sessRepo := newMemSessionRepo()
			coord := NewTeamGraphRunCoordinator(backend, repo, repo, repo, nil, nil, sessRepo, nil, loggateway.NewNoop())
			ctx := workspace.WithContext(context.Background(), "ws-1")
			ctx = workspace.WithProjectRoot(ctx, "project-root")
			ct := biz.NewCompiledTeam(biz.GraphBuildConfig{Nodes: []biz.NodeDef{{ID: "review-1", Type: "review"}}}, nil, nil, nil)
			if err := coord.RegisterTeamGraphExecution(ctx, "exec-1", "sess-1", "sess-1", "team-1", "team-1", "run-1", "", ct); err == nil {
				t.Fatal("invalid workspace metadata must fail registration")
			}
			if len(backend.repo.runs) != 0 || coord.session("exec-1") != nil || len(sessRepo.sessions) != 0 {
				t.Fatalf("failed registration reached backend or created session: runs=%d session=%v", len(backend.repo.runs), coord.session("exec-1"))
			}
		})
	}
}

func TestTeamGraphRegistrationRejectsWrongWorkspaceIdentity(t *testing.T) {
	base := t.TempDir()
	root, err := workspace.DeriveProjectRoot(base, "ws-1", "team-1", "sess-1")
	if err != nil {
		t.Fatal(err)
	}
	repo := &memTeamRunRepoCoord{runs: map[string]biz.TeamRunRecord{
		"run-1": {ID: "run-1", TeamID: "team-1", SessionID: "sess-1", DefinitionSnapshotJSON: `{"shared_project_workspace":true}`},
	}}
	backend := newCoordTestBackend()
	coord := NewTeamGraphRunCoordinator(backend, repo, repo, repo, nil, nil, newMemSessionRepo(), nil, loggateway.NewNoop())
	coord.SetWorkspaceRootResolver(staticWorkspaceRoots(base))
	ctx := workspace.WithContext(context.Background(), "ws-1")
	ctx = workspace.WithProjectRoot(ctx, root)
	ct := biz.NewCompiledTeam(biz.GraphBuildConfig{Nodes: []biz.NodeDef{{ID: "review-1", Type: "review"}}}, nil, nil, nil)
	if err := coord.RegisterTeamGraphExecution(ctx, "exec-1", "sess-1", "sess-1", "team-other", "team-1", "run-1", "", ct); err == nil {
		t.Fatal("wrong team identity must fail registration")
	}
	if len(backend.repo.runs) != 0 || coord.session("exec-1") != nil {
		t.Fatal("invalid registration reached backend")
	}
}

type failingWorkspaceSessionRepo struct {
	*memSessionRepo
	err error
}

func (r *failingWorkspaceSessionRepo) SaveSession(context.Context, biz.TeamGraphSession) error {
	return r.err
}

func TestTeamGraphRegistrationRequiresDurableSharedSession(t *testing.T) {
	base := t.TempDir()
	root, err := workspace.DeriveProjectRoot(base, "ws-1", "team-1", "sess-1")
	if err != nil {
		t.Fatal(err)
	}
	repo := &memTeamRunRepoCoord{runs: map[string]biz.TeamRunRecord{
		"run-1": {ID: "run-1", TeamID: "team-id-1", SessionID: "sess-1", DefinitionSnapshotJSON: `{"shared_project_workspace":true}`},
	}}
	for _, tc := range []struct {
		name string
		repo biz.TeamGraphSessionRepo
	}{
		{name: "repository unavailable"},
		{name: "save failed", repo: &failingWorkspaceSessionRepo{memSessionRepo: newMemSessionRepo(), err: errors.New("save failed")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := newCoordTestBackend()
			coord := NewTeamGraphRunCoordinator(backend, repo, repo, repo, nil, nil, tc.repo, nil, loggateway.NewNoop())
			coord.SetWorkspaceRootResolver(staticWorkspaceRoots(base))
			ctx := workspace.WithContext(context.Background(), "ws-1")
			ctx = workspace.WithProjectRoot(ctx, root)
			ct := biz.NewCompiledTeam(biz.GraphBuildConfig{Nodes: []biz.NodeDef{{ID: "review-1", Type: "review"}}}, nil, nil, nil)
			if err := coord.RegisterTeamGraphExecution(ctx, "exec-1", "sess-1", "sess-1", "team-id-1", "team-1", "run-1", "", ct); err == nil {
				t.Fatal("shared registration without durable session metadata must fail")
			}
			if len(backend.repo.runs) != 0 || coord.session("exec-1") != nil {
				t.Fatal("failed session persistence reached backend or created an in-memory session")
			}
		})
	}
}

func TestTeamGraphRegistrationRollsBackSessionWhenBackendFails(t *testing.T) {
	base := t.TempDir()
	root, err := workspace.DeriveProjectRoot(base, "ws-1", "team-1", "sess-1")
	if err != nil {
		t.Fatal(err)
	}
	repo := &memTeamRunRepoCoord{runs: map[string]biz.TeamRunRecord{
		"run-1": {ID: "run-1", TeamID: "team-id-1", SessionID: "sess-1", DefinitionSnapshotJSON: `{"shared_project_workspace":true}`},
	}}
	backend := newCoordTestBackend()
	backend.registerErr = errors.New("backend registration failed")
	sessRepo := newMemSessionRepo()
	coord := NewTeamGraphRunCoordinator(backend, repo, repo, repo, nil, nil, sessRepo, nil, loggateway.NewNoop())
	coord.SetWorkspaceRootResolver(staticWorkspaceRoots(base))
	ctx := workspace.WithContext(context.Background(), "ws-1")
	ctx = workspace.WithProjectRoot(ctx, root)
	ct := biz.NewCompiledTeam(biz.GraphBuildConfig{Nodes: []biz.NodeDef{{ID: "review-1", Type: "review"}}}, nil, nil, nil)
	if err := coord.RegisterTeamGraphExecution(ctx, "exec-1", "sess-1", "sess-1", "team-id-1", "team-1", "run-1", "", ct); err == nil {
		t.Fatal("backend registration failure must be propagated")
	}
	if _, err := sessRepo.GetSession(ctx, "exec-1"); err == nil {
		t.Fatal("failed backend registration must roll back the durable session")
	}
	if coord.session("exec-1") != nil {
		t.Fatal("failed backend registration must not create an in-memory session")
	}
}

type workspaceResumeBackend struct {
	TeamGraphExecutionBackend
	resume func(context.Context, string, map[string]any) (*biz.GraphExecution, error)
}

func (b *workspaceResumeBackend) ResumeExecution(ctx context.Context, executionID string, value map[string]any) (*biz.GraphExecution, error) {
	return b.resume(ctx, executionID, value)
}

func TestTeamGraphTaskResumeRestoresSharedWorkspace(t *testing.T) {
	base := t.TempDir()
	root, err := workspace.DeriveProjectRoot(base, "ws-1", "team-1", "sess-1")
	if err != nil {
		t.Fatal(err)
	}
	inner := newCoordTestBackend()
	var resumed bool
	backend := &workspaceResumeBackend{
		TeamGraphExecutionBackend: inner,
		resume: func(ctx context.Context, executionID string, _ map[string]any) (*biz.GraphExecution, error) {
			resumed = true
			if executionID != "exec-1" || workspace.IDFromContext(ctx) != "ws-1" {
				t.Fatalf("resume identity = %q/%q", executionID, workspace.IDFromContext(ctx))
			}
			if got, ok := workspace.ProjectRootFromContext(ctx); !ok || got != root {
				t.Fatalf("resume project root = %q, %v; want %q, true", got, ok, root)
			}
			return &biz.GraphExecution{ID: executionID, Status: biz.TeamRunStatusRunning}, nil
		},
	}
	repo := &memTeamRunRepoCoord{runs: map[string]biz.TeamRunRecord{
		"run-1": {ID: "run-1", TeamID: "team-1", SessionID: "sess-1", Status: biz.TeamRunStatusRunning, DefinitionSnapshotJSON: `{"shared_project_workspace":true}`},
	}}
	coord := NewTeamGraphRunCoordinator(backend, repo, repo, repo, nil, nil, newMemSessionRepo(), nil, loggateway.NewNoop())
	coord.SetWorkspaceRootResolver(staticWorkspaceRoots(base))
	ctx := workspace.WithContext(context.Background(), "ws-1")
	ctx = workspace.WithProjectRoot(ctx, root)
	ct := biz.NewCompiledTeam(biz.GraphBuildConfig{Nodes: []biz.NodeDef{{ID: "review-1", Type: "review"}}}, nil, nil, nil)
	if err := coord.RegisterTeamGraphExecution(ctx, "exec-1", "sess-1", "sess-1", "team-1", "team-1", "run-1", "", ct); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { coord.stopWatch("exec-1") })
	if err := coord.MarkTeamGraphInterrupt(ctx, "exec-1", "review-1", "lineage-1"); err != nil {
		t.Fatal(err)
	}
	handled, err := coord.HandleTeamGraphTaskCompleted(context.Background(), &biz.GraphTask{TaskID: "task-1", ExecutionID: "exec-1", NodeID: "review-1"}, nil)
	if err != nil || !handled || !resumed {
		t.Fatalf("task resume handled=%v resumed=%v err=%v", handled, resumed, err)
	}
}
