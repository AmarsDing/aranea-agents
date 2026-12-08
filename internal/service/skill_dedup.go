package service

import (
	"context"
	"fmt"

	v1 "aranea-agents/api/kratos/skill_dedup/v1"
	"aranea-agents/internal/biz"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"
)

type SkillDedupService struct {
	v1.UnimplementedSkillDedupServiceServer

	uc    *biz.SkillDedupUsecase
	merge *biz.SkillMergeUsecase
	lg    loggateway.Logger
}

func NewSkillDedupService(uc *biz.SkillDedupUsecase, merge *biz.SkillMergeUsecase, lg loggateway.Logger) *SkillDedupService {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &SkillDedupService{uc: uc, merge: merge, lg: lg}
}

func (s *SkillDedupService) ListSkillDuplicateGroups(ctx context.Context, req *v1.ListSkillDuplicateGroupsRequest) (*v1.ListSkillDuplicateGroupsResponse, error) {
	groups, err := s.uc.DetectDuplicateGroups(ctx)
	if err != nil {
		return nil, err
	}

	// Apply pagination safely (avoid int32 multiplication overflow).
	total := int64(len(groups))
	limit, offset, _, _ := biz.PageToLimitOffset(req.GetPage(), req.GetPageSize())
	start := offset
	if start > len(groups) {
		start = len(groups)
	}
	end := start + limit
	if end > len(groups) {
		end = len(groups)
	}

	resp := &v1.ListSkillDuplicateGroupsResponse{
		Total: total,
	}
	for _, g := range groups[start:end] {
		resp.Groups = append(resp.Groups, toProtoSkillDuplicateGroup(g))
	}
	return resp, nil
}

func (s *SkillDedupService) MergeSkills(ctx context.Context, req *v1.MergeSkillsRequest) (*v1.MergeSkillsResponse, error) {
	if s.merge == nil {
		return nil, apierror.Unavailable("SKILL_DEDUP", "skill merge usecase not available: transactional merge is required")
	}
	if req.GetStrategy() == "ai_fuse" {
		return nil, apierror.BadRequest("SKILL_DEDUP", "ai_fuse strategy is deprecated, use rule_fuse instead")
	}
	strategy := mapMergeStrategy(req.GetStrategy())
	result, err := s.merge.Merge(ctx, biz.SkillMergeRequest{
		SourceID:   req.GetSourceSkillId(),
		TargetID:   req.GetTargetSkillId(),
		Strategy:   strategy,
		ManualBody: req.GetManualBody(),
	})
	if err != nil {
		return nil, err
	}
	if s.uc != nil {
		s.uc.InvalidateCache()
	}
	invalidateAllAgentBuildCaches()
	return &v1.MergeSkillsResponse{
		Message: fmt.Sprintf("skills merged successfully (new version: %s, transferred: %d)", result.NewVersionID, result.TransferredCount),
	}, nil
}

// mapMergeStrategy maps a proto strategy string to a biz MergeStrategy.
// Empty or "append" defaults to MergeStrategyAppend.
// Note: "ai_fuse" is rejected earlier in MergeSkills (deprecated).
func mapMergeStrategy(s string) biz.MergeStrategy {
	switch s {
	case "rule_fuse":
		return biz.MergeStrategyRuleFuse
	case "manual_pick":
		return biz.MergeStrategyManualPick
	default:
		return biz.MergeStrategyAppend
	}
}

func toProtoSkillDuplicateGroup(g biz.SkillDuplicateGroup) *v1.SkillDuplicateGroup {
	pb := &v1.SkillDuplicateGroup{
		GroupId:        g.GroupID,
		OverlapType:    g.OverlapType,
		OverlapScore:   float32(g.OverlapScore),
		ConflictRisk:   g.ConflictRisk,
		Recommendation: g.Recommendation,
	}
	for _, s := range g.Skills {
		pb.Skills = append(pb.Skills, toProtoSkillSummary(s))
	}
	for _, d := range g.Dimensions {
		pb.Dimensions = append(pb.Dimensions, &v1.DimensionScore{
			Dimension: string(d.Dimension),
			Score:     d.Score,
			Method:    d.Method,
		})
	}
	return pb
}

func toProtoSkillSummary(s biz.SkillSummary) *v1.SkillSummary {
	return &v1.SkillSummary{
		Id:          s.ID,
		Name:        s.Name,
		Slug:        s.Slug,
		Description: s.Description,
		BodyPreview: s.BodyPreview,
		Tags:        s.Tags,
	}
}
