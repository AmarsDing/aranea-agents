package service

import (
	"context"
	"testing"
	"time"

	v1 "aranea-agents/api/kratos/session/v1"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/apierror"
)

// TestSessionV2Service_ListSteps verifies ListSteps delegates to the v2
// StepV2Reader and converts biz.Step → proto StepV2 correctly.
func TestSessionV2Service_ListSteps(t *testing.T) {
	svc := &SessionV2Service{
		stepReader: &stubStepV2Reader{
			steps: []biz.Step{
				{ID: "s1", SessionID: "sess1", Kind: biz.StepKindReply, Content: "hello"},
			},
		},
	}
	resp, err := svc.ListSteps(v2SysCtx(), &v1.ListStepsV2Request{SessionId: "sess1"})
	if err != nil {
		t.Fatalf("ListSteps: %v", err)
	}
	if len(resp.Steps) != 1 || resp.Steps[0].Id != "s1" {
		t.Fatalf("unexpected: %+v", resp.Steps)
	}
	if resp.Steps[0].Kind != string(biz.StepKindReply) {
		t.Fatalf("kind mismatch: got %q want %q", resp.Steps[0].Kind, biz.StepKindReply)
	}
}

// TestSessionV2Service_ListSteps_DangerMapping 75 review S3：confirm 步骤的
// 高危标记 Danger 必须经 REST 路径（bizStepToProto）携带——页面刷新后前端
// 重载历史，高危徽标不得丢失（WS 事件路径已带，见 ws_v2_wire.go）。
func TestSessionV2Service_ListSteps_DangerMapping(t *testing.T) {
	svc := &SessionV2Service{
		stepReader: &stubStepV2Reader{
			steps: []biz.Step{
				{ID: "c1", SessionID: "sess1", Kind: biz.StepKindConfirm, Danger: true},
				{ID: "c2", SessionID: "sess1", Kind: biz.StepKindConfirm},
			},
		},
	}
	resp, err := svc.ListSteps(v2SysCtx(), &v1.ListStepsV2Request{SessionId: "sess1"})
	if err != nil {
		t.Fatalf("ListSteps: %v", err)
	}
	if len(resp.Steps) != 2 {
		t.Fatalf("unexpected: %+v", resp.Steps)
	}
	if !resp.Steps[0].Danger {
		t.Error("danger step: Danger = false, want true")
	}
	if resp.Steps[1].Danger {
		t.Error("normal step: Danger = true, want false")
	}
}

// TestSessionV2Service_GetStep verifies GetStep returns the step by ID.
func TestSessionV2Service_GetStep(t *testing.T) {
	svc := &SessionV2Service{
		stepReader: &stubStepV2Reader{
			steps: []biz.Step{
				{ID: "s1", SessionID: "sess1", Kind: biz.StepKindReply, Content: "hello"},
			},
		},
	}
	resp, err := svc.GetStep(v2SysCtx(), &v1.GetStepV2Request{StepId: "s1"})
	if err != nil {
		t.Fatalf("GetStep: %v", err)
	}
	if resp.Step == nil || resp.Step.Id != "s1" {
		t.Fatalf("unexpected: %+v", resp.Step)
	}
}

// TestSessionV2Service_GetStep_NotFound verifies GetStep returns biz.ErrNotFound
// when the step does not exist.
func TestSessionV2Service_GetStep_NotFound(t *testing.T) {
	svc := &SessionV2Service{
		stepReader: &stubStepV2Reader{steps: nil},
	}
	_, err := svc.GetStep(context.Background(), &v1.GetStepV2Request{StepId: "missing"})
	if err == nil {
		t.Fatal("expected error for missing step, got nil")
	}
}

// stubStepV2Reader embeds biz.StepV2Reader so only the methods exercised by
// the tests need to be stubbed. Calling an unstubbed method panics — acceptable
// for these focused unit tests.
type stubStepV2Reader struct {
	biz.StepV2Reader
	steps        []biz.Step
	pagedOpts    *biz.StepListOptions // records last paged call opts
	pagedHasMore bool
}

func (s *stubStepV2Reader) ListStepsBySessionPaged(_ context.Context, _ string, opts biz.StepListOptions) ([]biz.Step, bool, error) {
	o := opts
	s.pagedOpts = &o
	return s.steps, s.pagedHasMore, nil
}

func (s *stubStepV2Reader) ListStepsByTask(_ context.Context, _ string) ([]biz.Step, error) {
	return s.steps, nil
}

func (s *stubStepV2Reader) ListStepsBySession(_ context.Context, _ string) ([]biz.Step, error) {
	return s.steps, nil
}

func (s *stubStepV2Reader) ListStepsBySpiritSession(_ context.Context, _ string) ([]biz.Step, error) {
	return s.steps, nil
}

func (s *stubStepV2Reader) MaxSeqBySpiritSession(_ context.Context, _ string) (int64, error) {
	var max int64
	for _, st := range s.steps {
		if st.Seq > max {
			max = st.Seq
		}
	}
	return max, nil
}

func (s *stubStepV2Reader) GetStep(_ context.Context, id string) (biz.Step, error) {
	for _, st := range s.steps {
		if st.ID == id {
			return st, nil
		}
	}
	return biz.Step{}, biz.ErrNotFound
}

// TestSessionService_ListActivities_DelegatesToV2 verifies that after the
// Phase 3b-D Task 4 migration, SessionService.ListActivities delegates to
// SessionV2Service.ListSteps and converts v2 StepV2 → v1 Activity.
func TestSessionService_ListActivities_DelegatesToV2(t *testing.T) {
	v2Svc := &SessionV2Service{
		stepReader: &stubStepV2Reader{
			steps: []biz.Step{
				{
					ID:             "step-1",
					SessionID:      "sess1",
					TurnID:         "turn1",
					Kind:           biz.StepKindReply,
					Content:        "hello world",
					IsFinal:        true,
					NoticeType:     "model_router",
					AuthorAgentKey: "agent-1",
				},
			},
		},
	}
	svc := &SessionService{sessionV2: v2Svc}

	// P2-C: 系统 caller bypass IDOR 校验，让本测试聚焦于 v2 delegation 逻辑（StepV2 → Activity 字段映射），不依赖 SessionUsecase。
	ctx := workspace.WithSystemWorkspace(context.Background())
	resp, err := svc.ListActivities(ctx, &v1.ListActivitiesRequest{SessionId: "sess1"})
	if err != nil {
		t.Fatalf("ListActivities: %v", err)
	}
	if len(resp.GetItems()) != 1 {
		t.Fatalf("expected 1 activity, got %d", len(resp.GetItems()))
	}
	act := resp.GetItems()[0]
	if act.Id != "step-1" || act.Kind != string(biz.StepKindReply) || act.Content != "hello world" {
		t.Fatalf("activity field mapping mismatch: %+v", act)
	}
	if act.SessionId != "sess1" || act.TurnId != "turn1" {
		t.Fatalf("session/turn mapping mismatch: %+v", act)
	}
	if act.AgentKey != "agent-1" {
		t.Fatalf("agent_key mapping mismatch: %q", act.AgentKey)
	}
	// MetaJson should contain is_final + notice_type + agent_key.
	if act.MetaJson == "" {
		t.Fatal("expected non-empty meta_json with is_final/notice_type/agent_key")
	}
}

// TestSessionService_ListActivities_RequiresSessionID verifies that empty
// session_id is rejected with BadRequest (Phase 3b-D Task 4 validation).
func TestSessionService_ListActivities_RequiresSessionID(t *testing.T) {
	svc := &SessionService{sessionV2: &SessionV2Service{}}
	_, err := svc.ListActivities(context.Background(), &v1.ListActivitiesRequest{SessionId: ""})
	if err == nil {
		t.Fatal("expected error for empty session_id, got nil")
	}
	if !apierror.IsCode(err, apierror.CodeBadRequest) {
		t.Fatalf("expected BadRequest, got %v", err)
	}
}

// TestSessionService_ListActivities_NotConfigured verifies that a nil
// sessionV2 returns an Internal error (defensive guard for misconfigured Wire).
func TestSessionService_ListActivities_NotConfigured(t *testing.T) {
	svc := &SessionService{}
	ctx := workspace.WithSystemWorkspace(context.Background())
	_, err := svc.ListActivities(ctx, &v1.ListActivitiesRequest{SessionId: "sess1"})
	if err == nil {
		t.Fatal("expected error for unconfigured service, got nil")
	}
	if !apierror.IsCode(err, apierror.CodeInternal) {
		t.Fatalf("expected Internal, got %v", err)
	}
}

// TestSessionV2Service_ListSteps_Paged verifies limit>0 routes to the paged
// repo method, clamps to the server cap, and propagates has_more.
func TestSessionV2Service_ListSteps_Paged(t *testing.T) {
	stub := &stubStepV2Reader{
		steps: []biz.Step{
			{ID: "s1", SessionID: "sess1", Kind: biz.StepKindReply, Content: "hello"},
		},
		pagedHasMore: true,
	}
	svc := &SessionV2Service{stepReader: stub}
	resp, err := svc.ListSteps(v2SysCtx(), &v1.ListStepsV2Request{
		SessionId: "sess1",
		Limit:     100,
		BeforeSeq: 42,
	})
	if err != nil {
		t.Fatalf("ListSteps: %v", err)
	}
	if stub.pagedOpts == nil {
		t.Fatal("paged repo method not called")
	}
	if stub.pagedOpts.Limit != 100 || stub.pagedOpts.BeforeSeq != 42 {
		t.Errorf("opts=%+v, want {Limit:100 BeforeSeq:42}", stub.pagedOpts)
	}
	if !resp.GetHasMore() {
		t.Error("has_more=false, want true")
	}
}

// TestSessionV2Service_ListSteps_PagedLimitClamp verifies limit>500 is clamped.
func TestSessionV2Service_ListSteps_PagedLimitClamp(t *testing.T) {
	stub := &stubStepV2Reader{}
	svc := &SessionV2Service{stepReader: stub}
	if _, err := svc.ListSteps(v2SysCtx(), &v1.ListStepsV2Request{SessionId: "sess1", Limit: 99999}); err != nil {
		t.Fatalf("ListSteps: %v", err)
	}
	if stub.pagedOpts == nil || stub.pagedOpts.Limit != 500 {
		t.Errorf("opts=%+v, want Limit clamped to 500", stub.pagedOpts)
	}
}

// TestSessionV2Service_ListSteps_LegacyWhenNoLimit verifies limit=0 keeps the
// legacy full-list path and never touches the paged method.
func TestSessionV2Service_ListSteps_LegacyWhenNoLimit(t *testing.T) {
	stub := &stubStepV2Reader{steps: []biz.Step{{ID: "s1", SessionID: "sess1"}}}
	svc := &SessionV2Service{stepReader: stub}
	resp, err := svc.ListSteps(v2SysCtx(), &v1.ListStepsV2Request{SessionId: "sess1"})
	if err != nil {
		t.Fatalf("ListSteps: %v", err)
	}
	if stub.pagedOpts != nil {
		t.Error("paged method must not be called when limit=0")
	}
	if resp.GetHasMore() {
		t.Error("has_more=true, want false on legacy path")
	}
}

// TestSessionV2Service_ListSteps_RejectsNegativeParams verifies 400 on negative
// limit / before_seq.
func TestSessionV2Service_ListSteps_RejectsNegativeParams(t *testing.T) {
	svc := &SessionV2Service{stepReader: &stubStepV2Reader{}}
	if _, err := svc.ListSteps(context.Background(), &v1.ListStepsV2Request{SessionId: "s", Limit: -1}); !apierror.IsCode(err, apierror.CodeBadRequest) {
		t.Errorf("limit=-1: want BadRequest, got %v", err)
	}
	if _, err := svc.ListSteps(context.Background(), &v1.ListStepsV2Request{SessionId: "s", BeforeSeq: -1}); !apierror.IsCode(err, apierror.CodeBadRequest) {
		t.Errorf("before_seq=-1: want BadRequest, got %v", err)
	}
}

// TestSessionV2Service_ListSteps_TaskBranchIgnoresPaging verifies task_id branch
// keeps the legacy per-task full list (design: 单 task 有界，不分页).
func TestSessionV2Service_ListSteps_TaskBranchIgnoresPaging(t *testing.T) {
	stub := &stubStepV2Reader{steps: []biz.Step{{ID: "s1", TaskID: "t1"}}}
	svc := &SessionV2Service{stepReader: stub}
	if _, err := svc.ListSteps(v2SysCtx(), &v1.ListStepsV2Request{SessionId: "sess1", TaskId: "t1", Limit: 5}); err != nil {
		t.Fatalf("ListSteps: %v", err)
	}
	if stub.pagedOpts != nil {
		t.Error("paged method must not be called for task_id branch")
	}
}

type stubTaskSituationReader struct {
	page biz.TaskSituationPage
	opts *biz.TaskSituationListOptions
}

func (s *stubTaskSituationReader) ListTaskSituations(_ context.Context, opts biz.TaskSituationListOptions) (biz.TaskSituationPage, error) {
	s.opts = &opts
	return s.page, nil
}

func TestSessionV2Service_ListTaskSituations_AuthoritativePresence(t *testing.T) {
	started := time.Date(2026, 11, 4, 2, 0, 0, 0, time.UTC)
	updated := started.Add(time.Minute)
	reader := &stubTaskSituationReader{page: biz.TaskSituationPage{Total: 2, Items: []biz.TaskSituation{
		{
			Task: biz.Task{ID: "task-1", SessionID: "sess-1", UserMessage: "发布生产版本", Status: biz.TaskStatusRunning, UpdatedAt: updated},
			Turns: []biz.Turn{{ID: "turn-1", TaskID: "task-1", AgentKey: "agent-release", Seq: 1}},
			Steps: []biz.Step{{ID: "step-1", TaskID: "task-1", TurnID: "turn-1", Content: "等待发布确认", Status: biz.StepStatusAwaitingInput, StartedAt: started, Seq: 1}},
		},
		{Task: biz.Task{ID: "task-2", SessionID: "sess-2", Status: biz.TaskStatusPending}},
	}}}
	svc := &SessionV2Service{situationReader: reader}
	resp, err := svc.ListTaskSituations(context.Background(), &v1.ListTaskSituationsRequest{})
	if err != nil {
		t.Fatalf("ListTaskSituations: %v", err)
	}
	if resp.GetTotal() != 2 || resp.GetLimit() != 20 || len(resp.GetItems()) != 2 {
		t.Fatalf("response metadata: %+v", resp)
	}
	if reader.opts == nil || reader.opts.Limit != 20 || reader.opts.SortBy != "updated_at" || reader.opts.SortOrder != "desc" {
		t.Fatalf("server defaults not passed to repo: %+v", reader.opts)
	}
	got := resp.GetItems()[0]
	if got.GetStatus() != "waiting" || got.GetCurrentTurnId() != "turn-1" ||
		got.GetCurrentStepId() != "step-1" || got.GetCurrentStepSummary() != "等待发布确认" ||
		got.GetExecutorSummary() != "agent-release" || got.GetWaitingSince() != started.Format(time.RFC3339) {
		t.Fatalf("authoritative projection mismatch: %+v", got)
	}
	if got.ArtifactCount != nil || got.RetryAvailable != nil || got.TakeoverAvailable != nil {
		t.Fatalf("unavailable facts must remain unknown: %+v", got)
	}
	missing := resp.GetItems()[1]
	if missing.Title != nil || missing.UpdatedAt != nil || missing.CurrentTurnId != nil || missing.ExecutorSummary != nil {
		t.Fatalf("missing source fields must not use zero-value fallbacks: %+v", missing)
	}
}

func TestSessionV2Service_ListTaskSituations_DirectedSessionAccess(t *testing.T) {
	reader := &stubTaskSituationReader{}
	sessions := &fakeSessionWorkspaceReader{byID: map[string]biz.Session{
		"sess-own": {ID: "sess-own", WorkspaceID: "ws-a"},
		"sess-other": {ID: "sess-other", WorkspaceID: "ws-b"},
	}}
	svc := &SessionV2Service{situationReader: reader, sessionReader: sessions}
	ctx := workspace.WithContext(context.Background(), "ws-a")

	if _, err := svc.ListTaskSituations(ctx, &v1.ListTaskSituationsRequest{SessionId: "sess-other"}); !apierror.IsCode(err, apierror.CodeNotFound) {
		t.Fatalf("cross-workspace directed read must be NotFound, got %v", err)
	}
	if reader.opts != nil {
		t.Fatal("projection reader must not run after denied access")
	}
	if _, err := svc.ListTaskSituations(ctx, &v1.ListTaskSituationsRequest{SessionId: "sess-own"}); err != nil {
		t.Fatalf("visible empty session must not be confused with IDOR: %v", err)
	}
	if reader.opts == nil || reader.opts.SessionID != "sess-own" {
		t.Fatalf("directed scope not propagated: %+v", reader.opts)
	}
}

// v2SysCtx：分页 / 字段映射类用例只验读取逻辑，以系统调用方身份绕过权属校验
// （A2 起 v2 读接口对租户调用方 fail-closed：没有会话读取器即视为不存在）；
// 权属校验本身由 TestSessionV2Service_IDORProtection 覆盖。
func v2SysCtx() context.Context {
	return workspace.WithContext(context.Background(), workspace.SystemWorkspaceID)
}
