package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	v1 "aranea-agents/api/kratos/team/v1"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/decision"
	bizusage "aranea-agents/internal/biz/usage"
	"aranea-agents/internal/event/contract"
	rt "aranea-agents/internal/runtime"
	"aranea-agents/internal/team"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"

	emptypb "google.golang.org/protobuf/types/known/emptypb"
)

type TeamService struct {
	v1.UnimplementedTeamServiceServer

	uc              *biz.TeamUsecase
	graphUC         *biz.GraphUsecase
	agents          *biz.AgentUsecase
	sessions        *biz.SessionUsecase
	teamRunner      biz.TeamTurnRunnerPort
	runs            biz.RunRegistryPort
	eventBus        biz.EventBus // Phase 3b-D Task 9: migrated from v1 ActivityEventBus to v2 EventBus
	lg              loggateway.Logger
	synthesis       *SpiritSynthesisService
	teamStageReader biz.TeamStageV2Reader
	stepReader      biz.StepV2Reader
	stepWriter      biz.StepV2Writer
	teamRunV2       biz.TeamRunV2Repo
	memberSessionV2 biz.MemberSessionV2Repo
	v2Seq           rt.EventPublisher
	mon             *biz.MonitorUsecase
	usageUC         *bizusage.Usecase // 79-runtime-governance 0.1：run 级 cache_hit_ratio
	// decisionQuery：79-runtime-governance R7 stats 的 system_guard 聚合源
	// （nil = 闸统计段零值透出，单测/精简装配）。
	decisionQuery *decision.QueryUsecase
	workspaceDeps teamWorkspaceDeps
	// decisions/decisionBus 是 P1-④（2026-08-30）HITL 恢复留痕通道：
	// ResumeTeamRunExecution 成功后双写 hitl_approval 决策记录 + flowlog。
	// 经 SetDecisionEvidence 后置注入（对齐 AgentBridgeService 先例），
	// 避免拉长 NewTeamService 参数表。nil = 决策记录静默降级。
	decisions       decision.Collector
	decisionBus     contract.MonitorBus
	teamGraphResume interface {
		OnTeamRunGraphResumed(ctx context.Context, execID string)
	}
}

// SetTeamGraphResumer injects the TeamGraphRunCoordinator callback so
// ResumeTeamRunExecution transitions waiting_human -> running and starts the
// graph completion watch.
func (s *TeamService) SetTeamGraphResumer(r interface {
	OnTeamRunGraphResumed(ctx context.Context, execID string)
}) {
	if s == nil {
		return
	}
	s.teamGraphResume = r
}

func NewTeamService(
	uc *biz.TeamUsecase,
	graphUC *biz.GraphUsecase,
	agents *biz.AgentUsecase,
	sessions *biz.SessionUsecase,
	teamRunner biz.TeamTurnRunnerPort,
	runs biz.RunRegistryPort,
	eventBus biz.EventBus,
	lg loggateway.Logger,
	synthesis *SpiritSynthesisService,
	teamStageReader biz.TeamStageV2Reader,
	stepReader biz.StepV2Reader,
	stepWriter biz.StepV2Writer,
	teamRunV2 biz.TeamRunV2Repo,
	memberSessionV2 biz.MemberSessionV2Repo,
	v2Seq rt.EventPublisher,
	mon *biz.MonitorUsecase,
	usageUC *bizusage.Usecase,
	decisionQuery *decision.QueryUsecase,
) *TeamService {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &TeamService{
		uc: uc, graphUC: graphUC, agents: agents, sessions: sessions,
		teamRunner: teamRunner, runs: runs, eventBus: eventBus, lg: lg,
		synthesis:       synthesis,
		teamStageReader: teamStageReader,
		stepReader:      stepReader,
		stepWriter:      stepWriter,
		teamRunV2:       teamRunV2,
		memberSessionV2: memberSessionV2,
		v2Seq:           v2Seq,
		mon:             mon,
		usageUC:         usageUC,
		decisionQuery:   decisionQuery,
	}
}

// assertTeamAccess 验证 caller 是否可读取目标 team（P2-B IDOR 防护）。
// 共享 team（workspace_id=""）对所有租户可读；变更须用 assertTeamMutateAccess。
func (s *TeamService) assertTeamAccess(ctx context.Context, teamID string) error {
	return s.checkTeamAccess(ctx, teamID, false)
}

// assertTeamMutateAccess 验证 caller 是否可变更目标 team。
// 共享 team（workspace_id=""）对租户只读（fail-closed）。
func (s *TeamService) assertTeamMutateAccess(ctx context.Context, teamID string) error {
	return s.checkTeamAccess(ctx, teamID, true)
}

func (s *TeamService) checkTeamAccess(ctx context.Context, teamID string, mutate bool) error {
	if teamID == "" {
		return nil
	}
	t, err := s.uc.Get(ctx, teamID)
	if err != nil {
		if apierror.IsCode(err, apierror.CodeNotFound) {
			return apierror.NotFound("TEAM", "team not found")
		}
		return err
	}
	callerWS := workspace.IDFromContext(ctx)
	if mutate {
		err = workspace.AssertWorkspaceMutate(callerWS, t.WorkspaceID)
		if err != nil && t.WorkspaceID == "" && canMutateSharedResource(ctx, callerWS) {
			err = nil
		}
	} else {
		err = workspace.AssertWorkspaceOrShared(callerWS, t.WorkspaceID)
	}
	if err != nil {
		s.lg.Warn("team access denied: workspace mismatch",
			loggateway.StepID("team.idor"),
			loggateway.Str("team_id", teamID),
			loggateway.Str("caller_ws", callerWS))
		return apierror.NotFound("TEAM", "team not found")
	}
	return nil
}

// assertRunTeamAccess 验证 caller 是否可读取目标 team run（P2-B IDOR 防护）。
// 通过 run.team_id 查找归属 team，再校验 team 的 workspace。
func (s *TeamService) assertRunTeamAccess(ctx context.Context, runID string) error {
	return s.checkRunTeamAccess(ctx, runID, false)
}

// assertRunTeamMutateAccess 验证 caller 是否可变更目标 team run。
func (s *TeamService) assertRunTeamMutateAccess(ctx context.Context, runID string) error {
	return s.checkRunTeamAccess(ctx, runID, true)
}

func (s *TeamService) checkRunTeamAccess(ctx context.Context, runID string, mutate bool) error {
	if runID == "" {
		return nil
	}
	run, err := s.uc.GetRun(ctx, runID)
	if err != nil {
		if apierror.IsCode(err, apierror.CodeNotFound) {
			return apierror.NotFound("TEAM", "team run not found")
		}
		return err
	}
	if !workspace.IsSystem(ctx) && strings.TrimSpace(run.WorkspaceID) != "" {
		if err := workspace.AssertWorkspace(workspace.IDFromContext(ctx), run.WorkspaceID); err != nil {
			return apierror.NotFound("TEAM", "team run not found")
		}
	}
	if run.TeamID != "" {
		t, err := s.uc.Get(ctx, run.TeamID)
		if err != nil {
			if apierror.IsCode(err, apierror.CodeNotFound) {
				return apierror.NotFound("TEAM", "team not found")
			}
			return err
		}
		// Runs executed against a shared team (workspace_id == "") belong to
		// the owning workspace/session, preventing cross-tenant read leaks
		// while allowing a tenant to mutate its own run.
		if t.WorkspaceID == "" && !workspace.IsSystem(ctx) {
			if strings.TrimSpace(run.WorkspaceID) != "" {
				return nil
			}
			if s.sessions != nil && strings.TrimSpace(run.SessionID) != "" {
				return s.assertSpiritSessionAccess(ctx, run.SessionID)
			}
		}
	}
	return s.checkTeamAccess(ctx, run.TeamID, mutate)
}

// assertSpiritSessionAccess 验证 caller 是否可访问目标 spirit session（N5 IDOR 防护）。
// session 是 tenant-owned 私有数据（AssertWorkspace：空 resourceWS = default workspace，私有）。
// 系统 caller 绕过（cron/admin 后台任务）；失败返回 NotFound（不泄露存在性）。
func (s *TeamService) assertSpiritSessionAccess(ctx context.Context, sessionID string) error {
	if sessionID == "" || workspace.IsSystem(ctx) {
		return nil
	}
	if s.sessions == nil {
		return apierror.NotFound("TEAM", "session not found")
	}
	sess, err := s.sessions.Get(ctx, sessionID)
	if err != nil {
		if apierror.IsCode(err, apierror.CodeNotFound) {
			return apierror.NotFound("TEAM", "session not found")
		}
		return err
	}
	if err := workspace.AssertWorkspace(workspace.IDFromContext(ctx), sess.WorkspaceID); err != nil {
		s.lg.Warn("spirit session access denied: workspace mismatch",
			loggateway.StepID("team.idor"),
			loggateway.Str("session_id", sessionID),
			loggateway.Str("caller_ws", workspace.IDFromContext(ctx)))
		return apierror.NotFound("TEAM", "session not found")
	}
	return nil
}

// assertDeadLetterAccess 验证 caller 是否可变更目标死信（N5 IDOR 防护）。
// 死信通过 TeamID 归属 team，再校验 team 的 workspace（变更语义，fail-closed）。
func (s *TeamService) assertDeadLetterAccess(ctx context.Context, id string) error {
	if id == "" {
		return nil
	}
	dl, err := s.uc.GetTaskDeadLetter(ctx, id)
	if err != nil {
		if apierror.IsCode(err, apierror.CodeNotFound) {
			return apierror.NotFound("TEAM", "task dead letter not found")
		}
		return err
	}
	if !workspace.IsSystem(ctx) && strings.TrimSpace(dl.WorkspaceID) != "" {
		if err := workspace.AssertWorkspace(workspace.IDFromContext(ctx), dl.WorkspaceID); err != nil {
			return apierror.NotFound("TEAM", "task dead letter not found")
		}
		if dl.TeamID == "" && dl.SessionID == "" {
			return nil
		}
		if dl.TeamID != "" {
			if t, tErr := s.uc.Get(ctx, dl.TeamID); tErr == nil && t.WorkspaceID == "" {
				return nil
			}
		}
	}
	if dl.TeamID != "" {
		if t, tErr := s.uc.Get(ctx, dl.TeamID); tErr == nil && t.WorkspaceID == "" && !workspace.IsSystem(ctx) && strings.TrimSpace(dl.SessionID) != "" && s.sessions != nil {
			return s.assertSpiritSessionAccess(ctx, dl.SessionID)
		}
		return s.checkTeamAccess(ctx, dl.TeamID, true)
	}
	if dl.SessionID != "" {
		return s.assertSpiritSessionAccess(ctx, dl.SessionID)
	}
	if !workspace.IsSystem(ctx) {
		return apierror.NotFound("TEAM", "task dead letter not found")
	}
	return nil
}

func toProtoTeam(t biz.Team) *v1.Team {
	return &v1.Team{
		Id:                 t.ID,
		TeamKey:            t.TeamKey,
		DisplayName:        t.DisplayName,
		Status:             t.Status,
		IsDefault:          t.IsDefault,
		DefinitionJson:     t.DefinitionJSON,
		OrchestrationSpec:  toProtoOrchestrationSpec(t.DefinitionJSON),
		AdkAppName:         t.ADKAppName,
		CreatedAt:          t.CreatedAt,
		UpdatedAt:          t.UpdatedAt,
		DeletedAt:          t.DeletedAt,
		LinkedGraphId:      team.LinkedGraphIDFromDefinition(t.DefinitionJSON),
		DepartmentId:       t.DepartmentID,
		SpiritSessionId:    t.SpiritSessionID,
		TaskDescription:    t.TaskDescription,
		AutoCreated:        t.AutoCreated,
		DagNodeId:          t.DagNodeID,
		DependsOn:          t.DependsOn,
		ParallelConfigJson: t.ParallelConfigJSON,
		Readonly:           t.Readonly,
		Source:             t.Source,
		Kind:               t.Kind,
		Deliverables:       t.Deliverables,
		InputContract:      t.InputContract,
		DeptLeadAgentId:    t.DeptLeadAgentID,
		CrossDeptMemberIds: t.CrossDeptMemberIDs,
	}
}

func toProtoTeamRun(r biz.TeamRunRecord) *v1.TeamRun {
	return &v1.TeamRun{
		Id:                     r.ID,
		TeamId:                 r.TeamID,
		SessionId:              r.SessionID,
		MessageId:              r.MessageID,
		Mode:                   r.Mode,
		Status:                 r.Status,
		InputPreview:           r.InputPreview,
		OutputPreview:          r.OutputPreview,
		TokenIn:                int32(r.TokenIn),
		TokenOut:               int32(r.TokenOut),
		CostMicroUsd:           r.CostMicroUSD,
		DurationMs:             int32(r.DurationMS),
		ErrorMessage:           r.ErrorMessage,
		TopologyJson:           r.TopologyJSON,
		GraphExecutionId:       r.GraphExecutionID,
		DefinitionSnapshotJson: r.DefinitionSnapshotJSON,
		TraceId:                r.TraceID,
		StartedAt:              r.StartedAt,
		FinishedAt:             r.FinishedAt,
		CreatedAt:              r.CreatedAt,
		UpdatedAt:              r.UpdatedAt,
	}
}

func toProtoTeamRunSummary(data biz.TeamRunSummaryData) *v1.TeamRunSummary {
	out := &v1.TeamRunSummary{
		RunId:         data.RunID,
		TeamId:        data.TeamID,
		SessionId:     data.SessionID,
		Mode:          data.Mode,
		Status:        data.Status,
		DurationMs:    int32(data.DurationMS),
		TokenIn:       int32(data.TokenIn),
		TokenOut:      int32(data.TokenOut),
		CostMicroUsd:  data.CostMicroUSD,
		MemberCount:   int32(data.MemberCount),
		ToolCallCount: int32(data.ToolCallCount),
		OutputPreview: data.OutputPreview,
		ErrorMessage:  data.ErrorMessage,
	}
	for _, m := range data.Members {
		out.Members = append(out.Members, &v1.TeamRunMemberSummary{
			AgentId:       m.AgentID,
			AgentKey:      m.AgentKey,
			AgentName:     m.AgentName,
			Role:          m.Role,
			SortOrder:     int32(m.SortOrder),
			Status:        m.Status,
			TokenIn:       int32(m.TokenIn),
			TokenOut:      int32(m.TokenOut),
			DurationMs:    int32(m.DurationMS),
			CostMicroUsd:  m.CostMicroUSD,
			OutputPreview: m.OutputPreview,
			ToolCallCount: int32(m.ToolCallCount),
		})
	}
	return out
}

func toProtoTeamRunStep(s biz.TeamRunStep) *v1.TeamRunStep {
	return &v1.TeamRunStep{
		Id:            s.ID,
		RunId:         s.RunID,
		TeamId:        s.TeamID,
		AgentId:       s.AgentID,
		AgentKey:      s.AgentKey,
		AgentName:     s.AgentName,
		Role:          s.Role,
		SortOrder:     int32(s.SortOrder),
		Status:        s.Status,
		InputPreview:  s.InputPreview,
		OutputPreview: s.OutputPreview,
		TokenIn:       int32(s.TokenIn),
		TokenOut:      int32(s.TokenOut),
		CostMicroUsd:  s.CostMicroUSD,
		DurationMs:    int32(s.DurationMS),
		ErrorMessage:  s.ErrorMessage,
		StartedAt:     s.StartedAt,
		FinishedAt:    s.FinishedAt,
		CreatedAt:     s.CreatedAt,
		ToolCallCount: int32(s.ToolCallCount),
	}
}

func teamFromProto(pb *v1.Team) biz.Team {
	if pb == nil {
		return biz.Team{}
	}
	return biz.Team{
		ID:                 pb.GetId(),
		TeamKey:            pb.GetTeamKey(),
		DisplayName:        pb.GetDisplayName(),
		Status:             pb.GetStatus(),
		IsDefault:          pb.GetIsDefault(),
		DefinitionJSON:     pb.GetDefinitionJson(),
		ADKAppName:         pb.GetAdkAppName(),
		DepartmentID:       pb.GetDepartmentId(),
		Deliverables:       pb.GetDeliverables(),
		InputContract:      pb.GetInputContract(),
		DeptLeadAgentID:    pb.GetDeptLeadAgentId(),
		CrossDeptMemberIDs: pb.GetCrossDeptMemberIds(),
		SpiritSessionID:    pb.GetSpiritSessionId(),
		TaskDescription:    pb.GetTaskDescription(),
		AutoCreated:        pb.GetAutoCreated(),
		CreatedAt:          pb.GetCreatedAt(),
		UpdatedAt:          pb.GetUpdatedAt(),
		DeletedAt:          pb.GetDeletedAt(),
	}
}

func mapTeamErr(err error) error {
	if err == nil {
		return nil
	}
	if apierror.IsCode(err, apierror.CodeNotFound) {
		return apierror.NotFound("TEAM", "team not found")
	}
	if apierror.IsCode(err, apierror.CodeConflict) {
		return apierror.Conflict("TEAM", "team conflict")
	}
	return err
}

func (s *TeamService) ListTeams(ctx context.Context, req *v1.ListTeamsRequest) (*v1.ListTeamsResponse, error) {
	// P2-B: 系统 caller（workspace_id="")看全部；租户 caller 看 shared + own。
	callerWS := workspace.IDFromContext(ctx)
	if workspace.IsSystem(ctx) {
		callerWS = ""
	}
	if req.GetCountOnly() {
		n, err := s.uc.CountByWorkspace(ctx, callerWS)
		if err != nil {
			return nil, err
		}
		return &v1.ListTeamsResponse{Items: []*v1.Team{}, Total: int32(n)}, nil
	}
	items, err := s.uc.ListByWorkspace(ctx, callerWS)
	if err != nil {
		return nil, err
	}
	total := int32(len(items))
	if n, cerr := s.uc.CountByWorkspace(ctx, callerWS); cerr == nil {
		total = int32(n)
	}
	out := &v1.ListTeamsResponse{Items: make([]*v1.Team, 0, len(items)), Total: total}
	ids := make([]string, 0, len(items))
	for i := range items {
		ids = append(ids, items[i].ID)
	}
	// Batch active-run lookup (one query); fall back to per-team checks on error.
	activeByID, aerr := s.uc.ListActiveRunTeamIDs(ctx, ids)
	for i := range items {
		pb := toProtoTeam(items[i])
		if aerr == nil {
			pb.HasActiveRun = activeByID[items[i].ID]
		} else if active, serr := s.uc.HasActiveRun(ctx, items[i].ID); serr == nil {
			pb.HasActiveRun = active
		}
		out.Items = append(out.Items, pb)
	}
	return out, nil
}

func (s *TeamService) CreateTeam(ctx context.Context, req *v1.CreateTeamRequest) (*v1.Team, error) {
	defJSON := req.GetDefinitionJson()
	if strings.TrimSpace(defJSON) == "" {
		defJSON = biz.EnsureGraphRuntimeDefault("")
	} else {
		defJSON = biz.EnsureGraphRuntimeDefault(defJSON)
	}
	in := biz.Team{
		TeamKey:        req.GetTeamKey(),
		DisplayName:    req.GetDisplayName(),
		Status:         req.GetStatus(),
		DefinitionJSON: defJSON,
		ADKAppName:     req.GetAdkAppName(),
		DepartmentID:   req.GetDepartmentId(),
	}
	// P2-B: 租户 caller 创建的 team 绑定到 caller workspace；系统 caller 创建共享 team。
	if !workspace.IsSystem(ctx) {
		in.WorkspaceID = workspace.IDFromContext(ctx)
	}
	created, err := s.uc.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	recordAudit(ctx, s.mon, biz.AdminAuditEntry{
		Action:     biz.AuditAction(biz.AuditVerbCreate, "team"),
		Resource:   "team",
		ResourceID: created.ID,
		Summary:    fmt.Sprintf("key=%s", created.TeamKey),
	})
	return toProtoTeam(created), nil
}

func (s *TeamService) GetTeam(ctx context.Context, req *v1.GetTeamRequest) (*v1.Team, error) {
	if err := s.assertTeamAccess(ctx, req.GetId()); err != nil {
		return nil, err
	}
	t, err := s.uc.Get(ctx, req.GetId())
	if err != nil {
		return nil, mapTeamErr(err)
	}
	out := toProtoTeam(t)
	if active, aerr := s.uc.HasActiveRun(ctx, t.ID); aerr == nil {
		out.HasActiveRun = active
	}
	return out, nil
}

func (s *TeamService) UpdateTeam(ctx context.Context, req *v1.UpdateTeamRequest) (*v1.Team, error) {
	if req.GetTeam() == nil {
		return nil, apierror.BadRequest("TEAM", "team body is required")
	}
	if err := s.assertTeamMutateAccess(ctx, req.GetId()); err != nil {
		return nil, err
	}
	patch := teamFromProto(req.GetTeam())
	patch.WorkspaceID = "" // P2-B: workspace_id immutable on update
	if pb := req.GetTeam(); pb != nil {
		base := patch.DefinitionJSON
		if strings.TrimSpace(base) == "" {
			current, err := s.uc.Get(ctx, req.GetId())
			if err != nil {
				return nil, mapTeamErr(err)
			}
			base = current.DefinitionJSON
		}
		if merged, err := mergeTeamDefinitionFromRequest(base, pb); err != nil {
			return nil, apierror.BadRequest("TEAM", "invalid orchestration_spec: "+err.Error())
		} else {
			patch.DefinitionJSON = merged
		}
	}
	t, err := s.uc.Update(ctx, req.GetId(), patch)
	if err != nil {
		return nil, mapTeamErr(err)
	}
	recordAudit(ctx, s.mon, biz.AdminAuditEntry{
		Action:     biz.AuditAction(biz.AuditVerbUpdate, "team"),
		Resource:   "team",
		ResourceID: t.ID,
		Summary:    fmt.Sprintf("key=%s", t.TeamKey),
	})
	return toProtoTeam(t), nil
}

func (s *TeamService) DeleteTeam(ctx context.Context, req *v1.DeleteTeamRequest) (*emptypb.Empty, error) {
	if err := s.assertTeamMutateAccess(ctx, req.GetId()); err != nil {
		return nil, err
	}
	// 先取 key 供审计 summary 使用（best-effort，取不到不阻断删除）。
	summary := ""
	if t, err := s.uc.Get(ctx, req.GetId()); err == nil {
		summary = fmt.Sprintf("key=%s", t.TeamKey)
	}
	if err := s.uc.Delete(ctx, req.GetId()); err != nil {
		return nil, mapTeamErr(err)
	}
	recordAudit(ctx, s.mon, biz.AdminAuditEntry{
		Action:     biz.AuditAction(biz.AuditVerbDelete, "team"),
		Resource:   "team",
		ResourceID: req.GetId(),
		Summary:    summary,
	})
	return &emptypb.Empty{}, nil
}

func (s *TeamService) DuplicateTeam(ctx context.Context, req *v1.DuplicateTeamRequest) (*v1.Team, error) {
	if err := s.assertTeamAccess(ctx, req.GetId()); err != nil {
		return nil, err
	}
	// P2-B: the copy belongs to the caller (same rule as CreateTeam); system callers keep the source workspace.
	ws := workspace.IDFromContext(ctx)
	if workspace.IsSystem(ctx) {
		src, err := s.uc.Get(ctx, req.GetId())
		if err != nil {
			return nil, mapTeamErr(err)
		}
		ws = src.WorkspaceID
	}
	t, err := s.uc.Duplicate(ctx, req.GetId(), ws)
	if err != nil {
		return nil, mapTeamErr(err)
	}
	recordAudit(ctx, s.mon, biz.AdminAuditEntry{
		Action:     biz.AuditAction(biz.AuditVerbCreate, "team"),
		Resource:   "team",
		ResourceID: t.ID,
		Summary:    fmt.Sprintf("key=%s src=%s", t.TeamKey, req.GetId()),
	})
	return toProtoTeam(t), nil
}

func (s *TeamService) ListTeamRuns(ctx context.Context, req *v1.ListTeamRunsRequest) (*v1.ListTeamRunsResponse, error) {
	teamID := strings.TrimSpace(req.GetTeamId())
	limit := int(req.GetLimit())
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var (
		items       []biz.TeamRunRecord
		sharedTeams = map[string]bool{}
		err         error
	)
	if teamID != "" {
		if err := s.assertTeamAccess(ctx, teamID); err != nil {
			return nil, err
		}
		if t, gErr := s.uc.Get(ctx, teamID); gErr == nil && t.WorkspaceID == "" {
			sharedTeams[teamID] = true
		}
		items, err = s.uc.ListRuns(ctx, teamID, limit)
		if err != nil {
			return nil, err
		}
	} else if workspace.IsSystem(ctx) {
		items, err = s.uc.ListRuns(ctx, "", limit)
		if err != nil {
			return nil, err
		}
	} else {
		// Scope cross-team run listing to caller-visible teams (P0 IDOR fix).
		teams, tErr := s.uc.ListByWorkspace(ctx, workspace.ReadableFilterID(ctx))
		if tErr != nil {
			return nil, tErr
		}
		teamIDs := make([]string, 0, len(teams))
		for _, t := range teams {
			teamIDs = append(teamIDs, t.ID)
			if t.WorkspaceID == "" {
				sharedTeams[t.ID] = true
			}
		}
		if len(teamIDs) == 0 {
			return &v1.ListTeamRunsResponse{Items: []*v1.TeamRun{}}, nil
		}
		byTeam, lErr := s.uc.ListRunsByTeamIDs(ctx, teamIDs, limit)
		if lErr != nil {
			return nil, lErr
		}
		for _, list := range byTeam {
			items = append(items, list...)
		}
		sort.Slice(items, func(i, j int) bool {
			if items[i].CreatedAt != items[j].CreatedAt {
				return items[i].CreatedAt > items[j].CreatedAt
			}
			return items[i].ID > items[j].ID
		})
	}
	out := &v1.ListTeamRunsResponse{Items: make([]*v1.TeamRun, 0, len(items))}
	for i := range items {
		if !workspace.IsSystem(ctx) {
			if strings.TrimSpace(items[i].WorkspaceID) != "" {
				if workspace.AssertWorkspace(workspace.IDFromContext(ctx), items[i].WorkspaceID) != nil {
					continue
				}
			} else if sharedTeams[items[i].TeamID] && s.sessions != nil {
				// Legacy/system run on a shared team without workspace_id:
				// require verified session ownership; fail closed if unattributable.
				if strings.TrimSpace(items[i].SessionID) == "" || s.assertSpiritSessionAccess(ctx, items[i].SessionID) != nil {
					continue
				}
			}
		}
		out.Items = append(out.Items, toProtoTeamRun(items[i]))
		if len(out.Items) >= limit {
			break
		}
	}
	return out, nil
}

func (s *TeamService) GetTeamRun(ctx context.Context, req *v1.GetTeamRunRequest) (*v1.TeamRun, error) {
	if err := s.assertRunTeamAccess(ctx, req.GetId()); err != nil {
		return nil, err
	}
	r, err := s.uc.GetRun(ctx, req.GetId())
	if err != nil {
		return nil, mapTeamErr(err)
	}
	out := toProtoTeamRun(r)
	// 79-runtime-governance 0.1：run 级 cache_hit_ratio 读时从 usage 事件面派生。
	// fail-soft：查询失败/无数据不影响 run 详情主返回（命中率是增强字段）。
	if s.usageUC != nil {
		if hit, herr := s.usageUC.RunCacheHitRatio(ctx, r.ID); herr != nil {
			s.lg.Warn("run cache hit ratio query failed", loggateway.Str("run_id", r.ID), loggateway.Err(herr))
		} else if hit.Found {
			out.CacheHitRatio = &hit.Ratio
		}
	}
	return out, nil
}

func (s *TeamService) CancelTeamRun(ctx context.Context, req *v1.CancelTeamRunRequest) (*v1.TeamRun, error) {
	if err := s.assertRunTeamMutateAccess(ctx, req.GetId()); err != nil {
		return nil, err
	}
	r, err := s.uc.CancelRun(ctx, req.GetId())
	if err != nil {
		return nil, mapTeamErr(err)
	}
	if s.runs != nil && strings.TrimSpace(r.SessionID) != "" {
		if cancelled, reason := s.runs.Cancel(r.SessionID, "team_cancel"); !cancelled && reason != "" {
			s.lg.Warn("cancel team run session failed", loggateway.Str("session_id", r.SessionID), loggateway.Str("reason", reason))
		}
		runID := strings.TrimSpace(r.ID)
		if entry, ok := s.runs.GetStatus(r.SessionID); ok && strings.TrimSpace(entry.RunID) != "" {
			runID = entry.RunID
		}
		CancelSessionRunSideEffects(ctx, s.eventBus, s.stepReader, s.stepWriter, r.SessionID, runID, s.lg)
	}
	if s.graphUC != nil && strings.TrimSpace(r.GraphExecutionID) != "" {
		if gErr := s.graphUC.CancelExecution(ctx, r.GraphExecutionID); gErr != nil {
			s.lg.Warn("cancel team run graph execution failed",
				loggateway.Str("run_id", r.ID),
				loggateway.Str("graph_execution_id", r.GraphExecutionID),
				loggateway.Err(gErr))
		}
	}
	s.syncV2TeamRunStatus(ctx, r, biz.TeamRunV2StatusCancelled, biz.MemberSessionStatusFailed)
	return toProtoTeamRun(r), nil
}

func (s *TeamService) RunTeamTest(ctx context.Context, req *v1.RunTeamTestRequest) (*v1.RunTeamTestResponse, error) {
	teamID := strings.TrimSpace(req.GetId())
	if teamID == "" {
		return nil, apierror.BadRequest("TEAM", "team id is required")
	}
	if s.teamRunner == nil || s.sessions == nil {
		return nil, apierror.Internal("TEAM", "team test runtime is not configured")
	}
	if err := s.assertTeamMutateAccess(ctx, teamID); err != nil {
		return nil, err
	}
	if _, err := s.uc.Get(ctx, teamID); err != nil {
		return nil, mapTeamErr(err)
	}
	active, err := s.uc.HasActiveRun(ctx, teamID)
	if err != nil {
		return nil, mapTeamErr(err)
	}
	if active {
		return nil, apierror.Conflict("TEAM", "team has an active run; test is not allowed until the run finishes")
	}

	content := strings.TrimSpace(req.GetContent())
	if content == "" {
		content = "Hello — please introduce your team briefly and respond in one short paragraph."
	}

	sess, err := s.sessions.Create(ctx, biz.Session{
		OwnerType: "team",
		TeamID:    teamID,
		Title:     fmt.Sprintf("Team test %s", time.Now().UTC().Format(time.RFC3339)),
		Status:    "active",
	})
	if err != nil {
		return nil, err
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := s.sessions.Delete(cleanupCtx, sess.ID); err != nil {
			s.lg.Warn("delete team test session failed", loggateway.Err(err), loggateway.Str("session_id", sess.ID))
		}
	}()

	testInput := biz.TurnInput{
		SessionID: sess.ID,
		Content:   content,
		TeamID:    teamID,
	}
	_, assistant, err := s.teamRunner.RunTurnFromInput(ctx, sess, testInput)
	if err != nil {
		// t-dr-1（2026-08-27）：token 预算闸 / no_progress 等守卫经 abortRun
		// 取消 run ctx 时 RunTurnFromInput 返回 context.Canceled/DeadlineExceeded，
		// 但 run 终态（failed + cancel_reason）已同步落库、handler ctx 仍存活
		// （非客户端断连）。透传裸错误会被渲染成 500 空 body；改为返回结构化
		// run 记录，调用方从 run.status/error_message 读到终止来源与原因。
		if ctx.Err() == nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
			if rec, ok := s.findTeamTestRun(ctx, teamID, sess.ID); ok && biz.IsTeamRunTerminalStatus(rec.Status) {
				return &v1.RunTeamTestResponse{
					Run:   toProtoTeamRun(rec),
					Reply: strings.TrimSpace(assistant.ContentMarkdown),
				}, nil
			}
		}
		return nil, err
	}

	run, found := s.findTeamTestRun(ctx, teamID, sess.ID)
	if !found {
		// No persisted run found for this test session; synthesize a
		// lightweight response so the caller still gets a reply.
		run = biz.TeamRunRecord{TeamID: teamID, SessionID: sess.ID, Status: biz.TeamRunStatusSuccess}
	}

	return &v1.RunTeamTestResponse{
		Run:   toProtoTeamRun(run),
		Reply: strings.TrimSpace(assistant.ContentMarkdown),
	}, nil
}

// findTeamTestRun 按测试会话 ID 在团队最近 run 列表中定位持久化 run 记录；
// 未命中或查询失败返回 ok=false（调用方回退合成轻量响应）。
