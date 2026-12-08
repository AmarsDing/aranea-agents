package service

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	v1 "aranea-agents/api/kratos/team/v1"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/team"
	"aranea-agents/pkg/loggateway"
)

func compileSnapshotToProto(snap team.CompileSnapshot) *v1.CompileTeamGraphResponse {
	resp := &v1.CompileTeamGraphResponse{
		TemplateId:  snap.TemplateID,
		Mode:        snap.Mode,
		EntryPoint:  snap.EntryPoint,
		FinishPoint: snap.FinishPoint,
		GraphJson:   snap.GraphJSON,
		Valid:       snap.Valid,
	}
	if snap.CompileError != "" {
		resp.Issues = append(resp.Issues, &v1.CompileTeamGraphValidationIssue{
			Code:    "compile_error",
			Message: snap.CompileError,
		})
	}
	for _, n := range snap.Nodes {
		role := ""
		if m, ok := snap.TaskMeta[n.ID]; ok {
			role = m.RequiredRole
		}
		resp.Nodes = append(resp.Nodes, &v1.CompiledGraphNodeView{
			Id:               n.ID,
			Type:             n.Type,
			AgentName:        n.AgentName,
			Role:             role,
			Description:      n.Description,
			AgentDisplayName: n.Description,
			TaskPrompt:       n.Instruction,
		})
	}
	for _, e := range snap.Edges {
		resp.Edges = append(resp.Edges, &v1.CompiledGraphEdgeView{From: e.From, To: e.To, EdgeKind: e.Kind})
	}
	for _, ce := range snap.ConditionalEdges {
		resp.ConditionalEdges = append(resp.ConditionalEdges, &v1.CompiledGraphConditionalEdgeView{
			From:    ce.From,
			PathMap: ce.PathMap,
		})
	}
	return resp
}

func (s *TeamService) buildObservatoryCompiledTopology(ctx context.Context, definitionJSON string) *v1.CompileTeamGraphResponse {
	def, err := team.ParseDefinition(definitionJSON)
	if err != nil {
		return &v1.CompileTeamGraphResponse{
			Valid: false,
			Issues: []*v1.CompileTeamGraphValidationIssue{{
				Code:    "invalid_definition",
				Message: err.Error(),
			}},
		}
	}
	resp, compileErr := s.buildCompileTeamGraphResponse(ctx, def, definitionJSON)
	if compileErr != nil {
		s.lg.Warn("compile team graph failed", loggateway.Err(compileErr))
	}
	return resp
}

// observatoryPayloadMaxBytes caps ArgumentsJson / ResultJson in Observatory
// responses.  The agent layer already sanitises key names (api_key, token, …)
// and trims to 256 KB; this second boundary keeps Observatory payloads compact
// and prevents large IM-message bodies from leaking verbatim to monitoring UIs.
const observatoryPayloadMaxBytes = 4 * 1024

func truncateObservatoryPayload(s string) string {
	if len(s) <= observatoryPayloadMaxBytes {
		return s
	}
	cut := observatoryPayloadMaxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…[truncated]"
}

func toProtoActivitySnapshot(a *biz.ActivitySnapshot) *v1.ActivitySnapshotView {
	if a == nil {
		return nil
	}
	return &v1.ActivitySnapshotView{
		Kind:          a.Kind,
		DisplayLabel:  a.DisplayLabel,
		ToolName:      a.ToolName,
		Status:        a.Status,
		Summary:       a.Summary,
		ArgumentsJson: truncateObservatoryPayload(a.ArgumentsJSON),
		ResultJson:    truncateObservatoryPayload(a.ResultJSON),
		StartedAt:     a.StartedAt,
		FinishedAt:    a.FinishedAt,
		DurationMs:    a.DurationMS,
		ErrorCode:     a.ErrorCode,
	}
}

func toProtoAgentNodeState(n biz.AgentNodeState) *v1.AgentNodeStateView {
	out := &v1.AgentNodeStateView{
		NodeId:          n.NodeID,
		AgentId:         n.AgentID,
		AgentKey:        n.AgentKey,
		AgentName:       n.AgentName,
		Role:            n.Role,
		Status:          string(n.Status),
		DisplayStatus:   string(n.DisplayStatus),
		Phase:           string(n.Phase),
		RetryCount:      int32(n.RetryCount),
		InputPreview:    n.InputPreview,
		OutputPreview:   n.OutputPreview,
		ErrorMessage:    n.ErrorMessage,
		CurrentActivity: toProtoActivitySnapshot(n.CurrentActivity),
	}
	for _, snap := range n.ActivityHistory {
		cp := snap
		out.ActivityHistory = append(out.ActivityHistory, toProtoActivitySnapshot(&cp))
	}
	return out
}

func (s *TeamService) GetTeamRunObservatory(ctx context.Context, req *v1.GetTeamRunObservatoryRequest) (*v1.GetTeamRunObservatoryResponse, error) {
	if err := s.assertRunTeamAccess(ctx, req.GetRunId()); err != nil { // N5: IDOR
		return nil, err
	}
	obs, err := s.uc.GetRunObservatory(ctx, req.GetRunId())
	if err != nil {
		return nil, mapTeamErr(err)
	}
	resp := &v1.GetTeamRunObservatoryResponse{
		RunId:                  obs.RunID,
		TeamId:                 obs.TeamID,
		SessionId:              obs.SessionID,
		Status:                 obs.Status,
		Mode:                   obs.Mode,
		GraphExecutionId:       obs.GraphExecutionID,
		TraceId:                obs.TraceID,
		DefinitionSnapshotJson: obs.DefinitionSnapshotJSON,
		CompiledTopology:       s.buildObservatoryCompiledTopology(ctx, obs.DefinitionSnapshotJSON),
		Nodes:                  make([]*v1.AgentNodeStateView, 0, len(obs.Nodes)),
	}
	for _, n := range obs.Nodes {
		cp := n
		resp.Nodes = append(resp.Nodes, toProtoAgentNodeState(cp))
	}
	return resp, nil
}

func (s *TeamService) GetTeamRunObservatoryTimeline(ctx context.Context, req *v1.GetTeamRunObservatoryTimelineRequest) (*v1.GetTeamRunObservatoryTimelineResponse, error) {
	if err := s.assertRunTeamAccess(ctx, req.GetRunId()); err != nil { // N5: IDOR
		return nil, err
	}
	run, err := s.uc.GetRun(ctx, req.GetRunId())
	if err != nil {
		return nil, mapTeamErr(err)
	}
	limit := int(req.GetLimit())
	steps, err := s.uc.ListRunObservatoryTimeline(ctx, req.GetRunId(), req.GetNodeId(), limit)
	if err != nil {
		return nil, mapTeamErr(err)
	}
	resp := &v1.GetTeamRunObservatoryTimelineResponse{
		TraceId: strings.TrimSpace(run.TraceID),
	}
	for _, step := range steps {
		var snap biz.ActivitySnapshot
		if raw := strings.TrimSpace(step.ActivitySnapshotJSON); raw != "" {
			if err := json.Unmarshal([]byte(raw), &snap); err != nil {
				s.lg.Warn("activity snapshot json unmarshal failed", loggateway.StepID("team.observatory.snapshot"), loggateway.Err(err))
			}
		}
		resp.Rows = append(resp.Rows, &v1.ActivityTimelineRow{
			NodeId:       step.NodeID,
			Kind:         snap.Kind,
			DisplayLabel: firstNonEmptyTimeline(snap.DisplayLabel, snap.ToolName, snap.Kind),
			Status:       firstNonEmptyTimeline(step.Status, snap.Status),
			StartedAt:    firstNonEmptyTimeline(step.StartedAt, snap.StartedAt),
			FinishedAt:   firstNonEmptyTimeline(step.FinishedAt, snap.FinishedAt),
			DurationMs:   snap.DurationMS,
			TraceId:      resp.TraceId,
		})
	}
	return resp, nil
}

func firstNonEmptyTimeline(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
