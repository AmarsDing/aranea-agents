package service

import (
	"context"
	"testing"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/channel/lark"
	"aranea-agents/pkg/loggateway"
)

func TestResolvePeerSession_prefersOperatorOpenID(t *testing.T) {
	const (
		channelID = "ch-feishu"
		agentID   = "agent-1"
		openID    = "ou_user"
		chatID    = "oc_dm"
		sessionID = "sess-bound"
	)
	peerRepo := &ingressPeerSessionRepo{
		byKey: map[string]biz.ChannelPeerSession{
			peerMapKey(channelID, openID): {
				ChannelID: channelID,
				PeerKey:   openID,
				SessionID: sessionID,
			},
		},
	}
	sessRepo := &ingressSessionRepo{
		sessions: map[string]biz.Session{
			sessionID: {ID: sessionID, AgentID: agentID, OwnerType: "agent"},
		},
	}
	agents := ingressAgentRepo{id: agentID}
	h := &ChannelIngress{
		channels: biz.NewChannelUsecase(nil, nil, nil, nil, biz.NewChannelPeerUsecase(peerRepo, nil, loggateway.NewNoop()), agents, nil, nil, nil),
		sessions: biz.NewSessionUsecase(sessRepo, biz.NewSessionAgentLookup(agents), nil, nil, nil, nil, nil, nil, nil, loggateway.NewNoop(), nil),
		lg:       loggateway.NewNoop(),
	}
	ch := biz.Channel{
		ID:         channelID,
		ConfigJSON: `{"type":"feishu","routing":{"default_agent_id":"` + agentID + `"}}`,
	}
	action := lark.CardActionPayload{
		OperatorOpenID: openID,
		OpenChatID:     chatID,
		SessionID:      sessionID,
	}
	got, ok := h.resolvePeerSession(context.Background(), ch, action)
	if !ok || got.ID != sessionID {
		t.Fatalf("resolvePeerSession = (%+v, %v), want session %q", got, ok, sessionID)
	}
}

func TestResolveCardActionSession_deniedWhenOnlyChatIDBindMissing(t *testing.T) {
	const (
		channelID = "ch-feishu"
		agentID   = "agent-1"
		openID    = "ou_user"
		chatID    = "oc_dm"
		sessionID = "sess-bound"
	)
	peerRepo := &ingressPeerSessionRepo{
		byKey: map[string]biz.ChannelPeerSession{
			peerMapKey(channelID, openID): {
				ChannelID: channelID,
				PeerKey:   openID,
				SessionID: sessionID,
			},
		},
	}
	sessRepo := &ingressSessionRepo{
		sessions: map[string]biz.Session{
			sessionID: {ID: sessionID, AgentID: agentID, OwnerType: "agent"},
		},
	}
	agents := ingressAgentRepo{id: agentID}
	h := &ChannelIngress{
		channels: biz.NewChannelUsecase(nil, nil, nil, nil, biz.NewChannelPeerUsecase(peerRepo, nil, loggateway.NewNoop()), agents, nil, nil, nil),
		sessions: biz.NewSessionUsecase(sessRepo, biz.NewSessionAgentLookup(agents), nil, nil, nil, nil, nil, nil, nil, loggateway.NewNoop(), nil),
		lg:       loggateway.NewNoop(),
	}
	ch := biz.Channel{
		ID:         channelID,
		ConfigJSON: `{"type":"feishu","routing":{"default_agent_id":"` + agentID + `"}}`,
	}
	action := lark.CardActionPayload{
		OperatorOpenID: openID,
		OpenChatID:     chatID,
	}
	got, ok := h.resolveCardActionSession(context.Background(), ch, action)
	if !ok || got.ID != sessionID {
		t.Fatalf("resolveCardActionSession = (%+v, %v), want session %q", got, ok, sessionID)
	}
}

type workspaceCaptureGateChat struct {
	workspaceID string
	actorKey    string
	calls       int
}

func (g *workspaceCaptureGateChat) ConfirmToolGateForCard(ctx context.Context, _, _, _ string) (bool, string) {
	g.calls++
	g.workspaceID = agentBridgeCallerWorkspace(ctx)
	g.actorKey = bridgeActorKey(ctx)
	return true, "已批准执行"
}

func (g *workspaceCaptureGateChat) SubmitClarificationForCard(context.Context, string, string, []biz.ClarificationAnswer) (string, error) {
	return "", nil
}

func TestFeishuCardConfirmUsesBoundSessionWorkspace(t *testing.T) {
	const (
		channelID = "ch-feishu"
		agentID   = "agent-1"
		openID    = "ou_user"
		sessionID = "sess-bound"
		stepID    = "bridge-confirm-1"
	)
	peerRepo := &ingressPeerSessionRepo{
		byKey: map[string]biz.ChannelPeerSession{
			peerMapKey(channelID, openID): {ChannelID: channelID, PeerKey: openID, SessionID: sessionID},
		},
	}
	sessRepo := &ingressSessionRepo{
		sessions: map[string]biz.Session{
			sessionID: {ID: sessionID, AgentID: agentID, OwnerType: "agent", WorkspaceID: "ws-a"},
		},
	}
	agents := ingressAgentRepo{id: agentID}
	chat := &workspaceCaptureGateChat{}
	h := &ChannelIngress{
		channels: biz.NewChannelUsecase(nil, nil, nil, &ingressChannelRepo{},
			biz.NewChannelPeerUsecase(peerRepo, nil, loggateway.NewNoop()), agents, nil, nil, loggateway.NewNoop()),
		sessions: biz.NewSessionUsecase(sessRepo, biz.NewSessionAgentLookup(agents), nil, nil, nil, nil, nil, nil, nil, loggateway.NewNoop(), nil),
		gateCards: &ChannelGateCards{
			steps: &stubGateCardStepReader{steps: map[string]biz.Step{
				stepID: {ID: stepID, SessionID: sessionID, Kind: biz.StepKindConfirm, Status: biz.StepStatusToolBlocked},
			}},
			chat: chat,
			lg:   loggateway.NewNoop(),
		},
		lg: loggateway.NewNoop(),
	}
	ch := biz.Channel{ID: channelID, ConfigJSON: `{"type":"feishu","routing":{"default_agent_id":"` + agentID + `"}}`}
	action := lark.CardActionPayload{OperatorOpenID: openID, SessionID: sessionID, StepID: stepID, Reply: "approve"}
	h.handleFeishuCardGateConfirm(context.Background(), ch, action)
	if chat.calls != 1 || chat.workspaceID != "ws-a" || chat.actorKey != "feishu:"+openID {
		t.Fatalf("confirm calls=%d workspace=%q actor=%q, want 1/ws-a/feishu:%s", chat.calls, chat.workspaceID, chat.actorKey, openID)
	}
}

func TestResolveCardActionSession_sharedChannelUsesExplicitCardOwner(t *testing.T) {
	const (
		channelID      = "ch-feishu"
		openID         = "ou_user"
		chatID         = "oc_group"
		operatorSessID = "sess-operator"
		chatSessID     = "sess-chat"
		stepID         = "bridge-confirm-shared"
	)
	peerRepo := &ingressPeerSessionRepo{byKey: map[string]biz.ChannelPeerSession{
		peerMapKey(channelID, openID): {ChannelID: channelID, PeerKey: openID, SessionID: operatorSessID},
		peerMapKey(channelID, chatID): {ChannelID: channelID, PeerKey: chatID, SessionID: chatSessID},
	}}
	sessRepo := &ingressSessionRepo{sessions: map[string]biz.Session{
		operatorSessID: {ID: operatorSessID, OwnerType: "agent"},
		chatSessID:     {ID: chatSessID, OwnerType: "agent"},
	}}
	agents := ingressAgentRepo{}
	h := &ChannelIngress{
		channels: biz.NewChannelUsecase(nil, nil, nil, nil, biz.NewChannelPeerUsecase(peerRepo, nil, loggateway.NewNoop()), agents, nil, nil, loggateway.NewNoop()),
		sessions: biz.NewSessionUsecase(sessRepo, biz.NewSessionAgentLookup(agents), nil, nil, nil, nil, nil, nil, nil, loggateway.NewNoop(), nil),
		gateCards: &ChannelGateCards{steps: &stubGateCardStepReader{steps: map[string]biz.Step{
			stepID: {ID: stepID, SessionID: chatSessID},
		}}},
		lg: loggateway.NewNoop(),
	}
	ch := biz.Channel{ID: channelID, ConfigJSON: `{"type":"feishu","routing":{"default_agent_id":"agent-1"}}`}
	for _, action := range []lark.CardActionPayload{
		{OperatorOpenID: openID, OpenChatID: chatID, SessionID: chatSessID},
		{OperatorOpenID: openID, OpenChatID: chatID, StepID: stepID},
	} {
		session, ok := h.resolveCardActionSession(context.Background(), ch, action)
		if !ok || session.ID != chatSessID {
			t.Fatalf("resolveCardActionSession(%+v) = (%+v, %v), want chat-bound session", action, session, ok)
		}
	}
}

func TestFeishuCardConfirmRejectsPrivateChannelSessionWorkspaceMismatch(t *testing.T) {
	const (
		channelID = "ch-feishu"
		agentID   = "agent-1"
		openID    = "ou_user"
		sessionID = "sess-bound"
	)
	peerRepo := &ingressPeerSessionRepo{
		byKey: map[string]biz.ChannelPeerSession{
			peerMapKey(channelID, openID): {ChannelID: channelID, PeerKey: openID, SessionID: sessionID},
		},
	}
	sessRepo := &ingressSessionRepo{
		sessions: map[string]biz.Session{
			sessionID: {ID: sessionID, AgentID: agentID, OwnerType: "agent", WorkspaceID: "ws-a"},
		},
	}
	agents := ingressAgentRepo{id: agentID}
	h := &ChannelIngress{
		channels: biz.NewChannelUsecase(nil, nil, nil, nil,
			biz.NewChannelPeerUsecase(peerRepo, nil, loggateway.NewNoop()), agents, nil, nil, loggateway.NewNoop()),
		sessions: biz.NewSessionUsecase(sessRepo, biz.NewSessionAgentLookup(agents), nil, nil, nil, nil, nil, nil, nil, loggateway.NewNoop(), nil),
		lg:       loggateway.NewNoop(),
	}
	ch := biz.Channel{ID: channelID, WorkspaceID: "ws-b", ConfigJSON: `{"type":"feishu","routing":{"default_agent_id":"` + agentID + `"}}`}
	action := lark.CardActionPayload{OperatorOpenID: openID, SessionID: sessionID}
	if _, ok := h.resolveCardActionSession(context.Background(), ch, action); ok {
		t.Fatal("private channel must reject a session from another workspace")
	}
}
