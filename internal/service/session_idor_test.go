package service

import (
	"context"
	"testing"

	v1 "aranea-agents/api/kratos/session/v1"
	"aranea-agents/internal/biz"
	bizsession "aranea-agents/internal/biz/session"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/ctxuser"
)

type stubV2TaskReader struct {
	tasks map[string]biz.Task
}

func (s *stubV2TaskReader) GetTask(_ context.Context, id string) (biz.Task, error) {
	if t, ok := s.tasks[id]; ok {
		return t, nil
	}
	return biz.Task{}, apierror.NotFound(apierror.DomainSession, "task not found")
}
func (s *stubV2TaskReader) ListTasksBySession(_ context.Context, sessionID string) ([]biz.Task, error) {
	var out []biz.Task
	for _, t := range s.tasks {
		if t.SessionID == sessionID {
			out = append(out, t)
		}
	}
	return out, nil
}
func (s *stubV2TaskReader) MaxSeqBySession(context.Context, string) (int64, error) { return 0, nil }

type stubV2TurnReader struct {
	turns map[string]biz.Turn
}

func (s *stubV2TurnReader) GetTurn(_ context.Context, id string) (biz.Turn, error) {
	if t, ok := s.turns[id]; ok {
		return t, nil
	}
	return biz.Turn{}, apierror.NotFound(apierror.DomainSession, "turn not found")
}
func (s *stubV2TurnReader) ListTurnsByTask(_ context.Context, taskID string) ([]biz.Turn, error) {
	var out []biz.Turn
	for _, t := range s.turns {
		if t.TaskID == taskID {
			out = append(out, t)
		}
	}
	return out, nil
}
func (s *stubV2TurnReader) ListTurnsBySessionAfterSeq(context.Context, string, int64) ([]biz.Turn, error) {
	return nil, nil
}
func (s *stubV2TurnReader) MaxSeqBySession(context.Context, string) (int64, error) { return 0, nil }

type stubV2StepReader struct {
	steps map[string]biz.Step
}

func (s *stubV2StepReader) GetStep(_ context.Context, id string) (biz.Step, error) {
	if st, ok := s.steps[id]; ok {
		return st, nil
	}
	return biz.Step{}, apierror.NotFound(apierror.DomainSession, "step not found")
}
func (s *stubV2StepReader) ListStepsByTurn(_ context.Context, turnID string) ([]biz.Step, error) {
	var out []biz.Step
	for _, st := range s.steps {
		if st.TurnID == turnID {
			out = append(out, st)
		}
	}
	return out, nil
}
func (s *stubV2StepReader) ListStepsByTask(_ context.Context, taskID string) ([]biz.Step, error) {
	var out []biz.Step
	for _, st := range s.steps {
		if st.TaskID == taskID {
			out = append(out, st)
		}
	}
	return out, nil
}
func (s *stubV2StepReader) ListStepsBySession(_ context.Context, sessionID string) ([]biz.Step, error) {
	var out []biz.Step
	for _, st := range s.steps {
		if st.SessionID == sessionID {
			out = append(out, st)
		}
	}
	return out, nil
}
func (s *stubV2StepReader) ListStepsBySessionID(ctx context.Context, sessionID string) ([]biz.Step, error) {
	return s.ListStepsBySession(ctx, sessionID)
}
func (s *stubV2StepReader) ListStepsBySpiritSession(ctx context.Context, sessionID string) ([]biz.Step, error) {
	return s.ListStepsBySession(ctx, sessionID)
}
func (s *stubV2StepReader) ListStepsBySessionPaged(ctx context.Context, sessionID string, _ biz.StepListOptions) ([]biz.Step, bool, error) {
	st, err := s.ListStepsBySession(ctx, sessionID)
	return st, false, err
}
func (s *stubV2StepReader) ListStepsBySessionAfterSeq(context.Context, string, int64) ([]biz.Step, error) {
	return nil, nil
}
func (s *stubV2StepReader) MaxSeqBySession(context.Context, string) (int64, error)       { return 0, nil }
func (s *stubV2StepReader) MaxSeqBySpiritSession(context.Context, string) (int64, error) { return 0, nil }

type stubSessionWorkspaceReader struct {
	sessions map[string]bizsession.Session
}

func (s *stubSessionWorkspaceReader) Get(_ context.Context, id string) (bizsession.Session, error) {
	if sess, ok := s.sessions[id]; ok {
		return sess, nil
	}
	return bizsession.Session{}, apierror.NotFound(apierror.DomainSession, "session not found")
}

func sessionIDORCtx(wsID string, userID int64, isAdmin bool) context.Context {
	ctx := workspace.WithContext(context.Background(), wsID)
	access := "member"
	roles := []string{"member"}
	if isAdmin {
		access = "admin"
		roles = []string{"superadmin"}
	}
	ctx = auth.NewContext(ctx, &auth.Auth{
		UserID:      userID,
		Access:      access,
		WorkspaceID: wsID,
		Roles:       roles,
	})
	return ctxuser.WithUserID(ctx, string(rune('0'+userID)))
}

func TestSessionV2Service_IDORProtection(t *testing.T) {
	sessReader := &stubSessionWorkspaceReader{
		sessions: map[string]bizsession.Session{
			"sess-a1": {ID: "sess-a1", WorkspaceID: "ws-a", UserID: "1"},
			"sess-b2": {ID: "sess-b2", WorkspaceID: "ws-b", UserID: "2"},
		},
	}
	taskReader := &stubV2TaskReader{
		tasks: map[string]biz.Task{
			"task-a1": {ID: "task-a1", SessionID: "sess-a1"},
		},
	}
	turnReader := &stubV2TurnReader{
		turns: map[string]biz.Turn{
			"turn-a1": {ID: "turn-a1", TaskID: "task-a1", SessionID: "sess-a1", SpiritSessionID: "sess-a1"},
		},
	}
	stepReader := &stubV2StepReader{
		steps: map[string]biz.Step{
			"step-a1": {ID: "step-a1", SessionID: "sess-a1", TaskID: "task-a1", TurnID: "turn-a1", Content: "secret"},
		},
	}

	svc := NewSessionV2Service(
		taskReader, turnReader, stepReader,
		nil, nil, nil, nil, nil, nil, nil, nil,
		sessReader,
	)

	ownerCtx := sessionIDORCtx("ws-a", 1, false)
	sameWSOtherUserCtx := sessionIDORCtx("ws-a", 2, false)
	otherWSCtx := sessionIDORCtx("ws-b", 2, false)
	sameWSAdminCtx := sessionIDORCtx("ws-a", 9, true)

	// 1. ListSteps by session_id
	if res, err := svc.ListSteps(ownerCtx, &v1.ListStepsV2Request{SessionId: "sess-a1"}); err != nil || len(res.Steps) != 1 {
		t.Fatalf("owner should read own steps, got res=%v err=%v", res, err)
	}
	if _, err := svc.ListSteps(sameWSOtherUserCtx, &v1.ListStepsV2Request{SessionId: "sess-a1"}); !apierror.IsCode(err, apierror.CodeForbidden) {
		t.Fatalf("same-workspace other user must get Forbidden, got %v", err)
	}
	if _, err := svc.ListSteps(otherWSCtx, &v1.ListStepsV2Request{SessionId: "sess-a1"}); !apierror.IsCode(err, apierror.CodeNotFound) {
		t.Fatalf("cross-workspace user must get NotFound, got %v", err)
	}
	if res, err := svc.ListSteps(sameWSAdminCtx, &v1.ListStepsV2Request{SessionId: "sess-a1"}); err != nil || len(res.Steps) != 1 {
		t.Fatalf("same-workspace admin should read steps, got res=%v err=%v", res, err)
	}

	// 2. ListSteps by turn_id / task_id
	if _, err := svc.ListSteps(sameWSOtherUserCtx, &v1.ListStepsV2Request{TurnId: "turn-a1"}); !apierror.IsCode(err, apierror.CodeForbidden) {
		t.Fatalf("ListSteps by turn_id must reject other user with Forbidden, got %v", err)
	}
	if _, err := svc.ListSteps(otherWSCtx, &v1.ListStepsV2Request{TaskId: "task-a1"}); !apierror.IsCode(err, apierror.CodeNotFound) {
		t.Fatalf("ListSteps by task_id must reject cross-workspace with NotFound, got %v", err)
	}

	// 3. GetStep
	if _, err := svc.GetStep(sameWSOtherUserCtx, &v1.GetStepV2Request{StepId: "step-a1"}); !apierror.IsCode(err, apierror.CodeForbidden) {
		t.Fatalf("GetStep must reject other user with Forbidden, got %v", err)
	}
	if _, err := svc.GetStep(otherWSCtx, &v1.GetStepV2Request{StepId: "step-a1"}); !apierror.IsCode(err, apierror.CodeNotFound) {
		t.Fatalf("GetStep must reject cross-workspace with NotFound, got %v", err)
	}
	if res, err := svc.GetStep(ownerCtx, &v1.GetStepV2Request{StepId: "step-a1"}); err != nil || res.Step.GetId() != "step-a1" {
		t.Fatalf("owner should GetStep, got res=%v err=%v", res, err)
	}

	// 4. ListTasks / ListTurns
	if _, err := svc.ListTasks(otherWSCtx, &v1.ListTasksV2Request{SessionId: "sess-a1"}); !apierror.IsCode(err, apierror.CodeNotFound) {
		t.Fatalf("ListTasks cross-workspace must get NotFound, got %v", err)
	}
	if _, err := svc.ListTurns(sameWSOtherUserCtx, &v1.ListTurnsV2Request{TaskId: "task-a1"}); !apierror.IsCode(err, apierror.CodeForbidden) {
		t.Fatalf("ListTurns same-workspace other user must get Forbidden, got %v", err)
	}
}

func TestEnforceBatchScope(t *testing.T) {
	// Non-admin user: workspace and user_id both locked to caller.
	memberCtx := sessionIDORCtx("ws-a", 3, false)
	got := enforceBatchScope(memberCtx, biz.SessionBatchScope{UserID: "999", WorkspaceID: "ws-evil"})
	if got.WorkspaceID != "ws-a" || got.UserID != "3" {
		t.Fatalf("non-admin batch scope must lock ws & user, got %+v", got)
	}

	// Admin user: workspace locked, user_id filter remains optional.
	adminCtx := sessionIDORCtx("ws-a", 1, true)
	gotAdmin := enforceBatchScope(adminCtx, biz.SessionBatchScope{UserID: "2", WorkspaceID: "ws-evil"})
	if gotAdmin.WorkspaceID != "ws-a" || gotAdmin.UserID != "2" {
		t.Fatalf("admin batch scope must lock workspace only, got %+v", gotAdmin)
	}

	// System caller: untouched.
	sysCtx := workspace.WithSystemWorkspace(context.Background())
	gotSys := enforceBatchScope(sysCtx, biz.SessionBatchScope{WorkspaceID: "ws-b", UserID: "2"})
	if gotSys.WorkspaceID != "ws-b" || gotSys.UserID != "2" {
		t.Fatalf("system batch scope should pass through, got %+v", gotSys)
	}
}
