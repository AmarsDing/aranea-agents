package service

import (
	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/decision"
	"aranea-agents/internal/event/contract"
	"aranea-agents/internal/workspace"
)

type teamWorkspaceDeps struct {
	teamGraphSessions biz.TeamGraphSessionReader
	workspaceRoots    workspace.RootResolver
}

// SetDecisionEvidence 注入 P1-④ HITL 恢复留痕通道（决策 collector +
// monitor 总线）。对齐 AgentBridgeService.SetDecisionCollector 后置注入
// 先例，由 newApp BeforeStart 接线。
func (s *TeamService) SetDecisionEvidence(c decision.Collector, bus contract.MonitorBus) {
	if s == nil {
		return
	}
	s.decisions = c
	s.decisionBus = bus
}

// SetTeamGraphSessionReader wires persisted Team workspace metadata for resume.
func (s *TeamService) SetTeamGraphSessionReader(reader biz.TeamGraphSessionReader) {
	if s != nil {
		s.workspaceDeps.teamGraphSessions = reader
	}
}

func (s *TeamService) SetWorkspaceRootResolver(roots workspace.RootResolver) {
	if s != nil {
		s.workspaceDeps.workspaceRoots = roots
	}
}
