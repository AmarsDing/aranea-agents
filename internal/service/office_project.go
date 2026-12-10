package service

import (
	"context"

	v1 "aranea-agents/api/kratos/office/v1"
	"aranea-agents/internal/biz/office"

	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// 工作台 › 项目与里程碑 RPC（只读写登录用户本人项目，属主取自 JWT 上下文）。

func officeMilestoneToProto(m *office.OfficeProjectMilestone) *v1.OfficeProjectMilestone {
	out := &v1.OfficeProjectMilestone{
		Id:        m.ID,
		ProjectId: m.ProjectID,
		Title:     m.Title,
		Done:      m.Done,
		SortOrder: int32(m.SortOrder),
		CreatedAt: timestamppb.New(m.CreatedAt),
	}
	if m.TargetDate != nil {
		out.TargetDate = timestamppb.New(*m.TargetDate)
	}
	if m.DoneAt != nil {
		out.DoneAt = timestamppb.New(*m.DoneAt)
	}
	return out
}

func officeProjectToProto(p *office.OfficeProject) *v1.OfficeProject {
	out := &v1.OfficeProject{
		Id:                   p.ID,
		Code:                 p.Code,
		Name:                 p.Name,
		Category:             p.Category,
		Stage:                p.Stage,
		Health:               p.Health,
		EffectiveHealth:      p.EffectiveHealth,
		OverdueDays:          int32(p.OverdueDays),
		Priority:             p.Priority,
		Goal:                 p.Goal,
		RiskNote:             p.RiskNote,
		CompanyId:            p.CompanyID,
		CompanyName:          p.CompanyName,
		OwnerKind:            p.OwnerKind,
		OwnerId:              p.OwnerID,
		OwnerName:            p.OwnerName,
		CodingProjectName:    p.CodingProjectName,
		RepoPath:             p.RepoPath,
		ProgressPct:          int32(p.ProgressPct),
		EffectiveProgressPct: int32(p.EffectiveProgress),
		TaskTotal:            int32(p.TaskTotal),
		TaskDone:             int32(p.TaskDone),
		TaskDoing:            int32(p.TaskDoing),
		MilestoneTotal:       int32(p.MilestoneTotal),
		MilestoneDone:        int32(p.MilestoneDone),
		Milestones:           make([]*v1.OfficeProjectMilestone, 0, len(p.Milestones)),
		CreatedAt:            timestamppb.New(p.CreatedAt),
		UpdatedAt:            timestamppb.New(p.UpdatedAt),
	}
	if p.StartDate != nil {
		out.StartDate = timestamppb.New(*p.StartDate)
	}
	if p.TargetDate != nil {
		out.TargetDate = timestamppb.New(*p.TargetDate)
	}
	if p.CompletedAt != nil {
		out.CompletedAt = timestamppb.New(*p.CompletedAt)
	}
	for _, m := range p.Milestones {
		out.Milestones = append(out.Milestones, officeMilestoneToProto(m))
	}
	return out
}

func (s *OfficeMailService) ListOfficeProjects(ctx context.Context, req *v1.ListOfficeProjectsRequest) (*v1.ListOfficeProjectsResponse, error) {
	userID, workspaceID, err := officeSubject(ctx)
	if err != nil {
		return nil, mailErr(err)
	}
	rows, err := s.messages.ListProjects(ctx, userID, workspaceID, office.OfficeProjectFilter{
		Stage:               req.GetStage(),
		Health:              req.GetHealth(),
		CompanyID:           req.GetCompanyId(),
		Category:            req.GetCategory(),
		CompanyAssignedOnly: req.GetCompanyAssignedOnly(),
	}, int(req.GetLimit()))
	if err != nil {
		return nil, mailErr(err)
	}
	out := &v1.ListOfficeProjectsResponse{Items: make([]*v1.OfficeProject, 0, len(rows))}
	for _, p := range rows {
		out.Items = append(out.Items, officeProjectToProto(p))
	}
	return out, nil
}

func (s *OfficeMailService) GetOfficeProject(ctx context.Context, req *v1.GetOfficeProjectRequest) (*v1.OfficeProject, error) {
	userID, _, err := officeSubject(ctx)
	if err != nil {
		return nil, mailErr(err)
	}
	p, err := s.messages.GetProject(ctx, req.GetId(), userID)
	if err != nil {
		return nil, mailErr(err)
	}
	return officeProjectToProto(p), nil
}

func (s *OfficeMailService) CreateOfficeProject(ctx context.Context, req *v1.CreateOfficeProjectRequest) (*v1.OfficeProject, error) {
	userID, workspaceID, err := officeSubject(ctx)
	if err != nil {
		return nil, mailErr(err)
	}
	ms := make([]office.NewProjectMilestoneInput, 0, len(req.GetMilestones()))
	for _, m := range req.GetMilestones() {
		ms = append(ms, office.NewProjectMilestoneInput{
			Title:      m.GetTitle(),
			TargetDate: dueFromProto(m.GetTargetDate()),
			Done:       m.GetDone(),
		})
	}
	p, err := s.messages.CreateProject(ctx, userID, workspaceID, office.NewOfficeProjectInput{
		Code:              req.GetCode(),
		Name:              req.GetName(),
		Category:          req.GetCategory(),
		Stage:             req.GetStage(),
		Health:            req.GetHealth(),
		Priority:          req.GetPriority(),
		Goal:              req.GetGoal(),
		RiskNote:          req.GetRiskNote(),
		CompanyID:         req.GetCompanyId(),
		CompanyName:       req.GetCompanyName(),
		OwnerKind:         req.GetOwnerKind(),
		OwnerID:           req.GetOwnerId(),
		OwnerName:         req.GetOwnerName(),
		CodingProjectName: req.GetCodingProjectName(),
		RepoPath:          req.GetRepoPath(),
		ProgressPct:       int(req.GetProgressPct()),
		StartDate:         dueFromProto(req.GetStartDate()),
		TargetDate:        dueFromProto(req.GetTargetDate()),
		Milestones:        ms,
	})
	if err != nil {
		return nil, mailErr(err)
	}
	return officeProjectToProto(p), nil
}

func (s *OfficeMailService) UpdateOfficeProject(ctx context.Context, req *v1.UpdateOfficeProjectRequest) (*v1.OfficeProject, error) {
	userID, _, err := officeSubject(ctx)
	if err != nil {
		return nil, mailErr(err)
	}
	var progress *int
	if req.ProgressPct != nil {
		v := int(*req.ProgressPct)
		progress = &v
	}
	p, err := s.messages.UpdateProject(ctx, req.GetId(), userID, office.UpdateOfficeProjectInput{
		Code:              req.Code,
		Name:              req.Name,
		Category:          req.Category,
		Stage:             req.Stage,
		Health:            req.Health,
		Priority:          req.Priority,
		Goal:              req.Goal,
		RiskNote:          req.RiskNote,
		CompanyID:         req.CompanyId,
		CompanyName:       req.CompanyName,
		OwnerKind:         req.OwnerKind,
		OwnerID:           req.OwnerId,
		OwnerName:         req.OwnerName,
		CodingProjectName: req.CodingProjectName,
		RepoPath:          req.RepoPath,
		ProgressPct:       progress,
		StartDate:         dueFromProto(req.GetStartDate()),
		ClearStartDate:    req.GetClearStartDate(),
		TargetDate:        dueFromProto(req.GetTargetDate()),
		ClearTargetDate:   req.GetClearTargetDate(),
	})
	if err != nil {
		return nil, mailErr(err)
	}
	return officeProjectToProto(p), nil
}

func (s *OfficeMailService) SetOfficeProjectStage(ctx context.Context, req *v1.SetOfficeProjectStageRequest) (*v1.OfficeProject, error) {
	userID, _, err := officeSubject(ctx)
	if err != nil {
		return nil, mailErr(err)
	}
	p, err := s.messages.SetProjectStage(ctx, req.GetId(), userID, office.SetOfficeProjectStageInput{
		Stage:      req.GetStage(),
		Health:     req.Health,
		RiskNote:   req.RiskNote,
		TargetDate: dueFromProto(req.GetTargetDate()),
	})
	if err != nil {
		return nil, mailErr(err)
	}
	return officeProjectToProto(p), nil
}

func (s *OfficeMailService) DeleteOfficeProject(ctx context.Context, req *v1.DeleteOfficeProjectRequest) (*emptypb.Empty, error) {
	userID, _, err := officeSubject(ctx)
	if err != nil {
		return nil, mailErr(err)
	}
	if err := s.messages.DeleteProject(ctx, req.GetId(), userID); err != nil {
		return nil, mailErr(err)
	}
	return &emptypb.Empty{}, nil
}

func (s *OfficeMailService) AddOfficeProjectMilestone(ctx context.Context, req *v1.AddOfficeProjectMilestoneRequest) (*v1.OfficeProjectMilestone, error) {
	userID, _, err := officeSubject(ctx)
	if err != nil {
		return nil, mailErr(err)
	}
	m, err := s.messages.AddProjectMilestone(ctx, req.GetProjectId(), userID, req.GetTitle(), dueFromProto(req.GetTargetDate()))
	if err != nil {
		return nil, mailErr(err)
	}
	return officeMilestoneToProto(m), nil
}

func (s *OfficeMailService) UpdateOfficeProjectMilestone(ctx context.Context, req *v1.UpdateOfficeProjectMilestoneRequest) (*v1.OfficeProjectMilestone, error) {
	userID, _, err := officeSubject(ctx)
	if err != nil {
		return nil, mailErr(err)
	}
	m, err := s.messages.UpdateProjectMilestone(ctx, req.GetId(), userID, office.UpdateProjectMilestoneInput{
		Title:           req.Title,
		Done:            req.Done,
		TargetDate:      dueFromProto(req.GetTargetDate()),
		ClearTargetDate: req.GetClearTargetDate(),
	})
	if err != nil {
		return nil, mailErr(err)
	}
	return officeMilestoneToProto(m), nil
}

func (s *OfficeMailService) DeleteOfficeProjectMilestone(ctx context.Context, req *v1.DeleteOfficeProjectMilestoneRequest) (*emptypb.Empty, error) {
	userID, _, err := officeSubject(ctx)
	if err != nil {
		return nil, mailErr(err)
	}
	if err := s.messages.DeleteProjectMilestone(ctx, req.GetId(), userID); err != nil {
		return nil, mailErr(err)
	}
	return &emptypb.Empty{}, nil
}
