package service

import (
	"context"
	"strings"
	"testing"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/channellockdown"
	"aranea-agents/internal/channel/port"
	"aranea-agents/pkg/loggateway"
)

type stubLockdownProvider struct {
	policies map[string]channellockdown.LockdownPolicy
}

func (p stubLockdownProvider) LockdownPolicyForChannel(_ context.Context, channelID, _ string) (channellockdown.LockdownPolicy, bool) {
	pol, ok := p.policies[channelID]
	return pol, ok
}

func TestChannelIngressLockdownHookInboundAndOutbound(t *testing.T) {
	ctx := context.Background()
	ing := &ChannelIngress{lg: loggateway.NewNoop()}

	// 1. Default (disabled): allows normal inbound and leaves outbound untouched.
	chOpen := biz.Channel{ID: "ch-open", ConfigJSON: `{"type":"feishu"}`}
	evOpen := port.InboundEvent{
		PlatformType:   "feishu",
		PeerID:         "u-anyone",
		Text:           "/deploy now",
		IdempotencyKey: "msg-1",
		OutboundMeta:   map[string]string{port.MetaChatType: "group", port.MetaChatID: "g-1"},
	}
	allowed, reason, err := ing.checkInboundAccess(ctx, chOpen, evOpen)
	if err != nil || !allowed || reason != "" {
		t.Fatalf("disabled lockdown must allow inbound: allowed=%v reason=%q err=%v", allowed, reason, err)
	}
	raw := "key sk-proj-SampleSecretToken1234567890 <at user_id=\"all\">"
	if got := ing.sanitizeChannelLockdownOutbound(ctx, chOpen, "feishu", "g-1", raw, evOpen.OutboundMeta); got != raw {
		t.Fatalf("disabled lockdown must not alter outbound reply: got %q", got)
	}

	// 2. Enabled via LockdownPolicyProvider: enforces ACL + read-only and sanitizes outbound.
	ing.SetLockdownPolicyProvider(stubLockdownProvider{
		policies: map[string]channellockdown.LockdownPolicy{
			"ch-locked": {
				Enabled:  true,
				ReadOnly: true,
				ACL: channellockdown.ChannelACLConfig{
					ChannelID:     "ch-locked",
					Platform:      "feishu",
					AllowedUsers:  map[string]bool{"u-alice": true},
					AllowedPlaces: map[string]bool{"g-prod": true},
					AllowDirect:   false,
				},
			},
		},
	})

	chLocked := biz.Channel{ID: "ch-locked", ConfigJSON: `{"type":"feishu"}`}
	evDeniedUser := port.InboundEvent{
		PlatformType:   "feishu",
		PeerID:         "u-stranger",
		Text:           "what is the architecture?",
		IdempotencyKey: "msg-2",
		OutboundMeta:   map[string]string{port.MetaChatType: "group", port.MetaChatID: "g-prod"},
	}
	allowed, reason, err = ing.checkInboundAccess(ctx, chLocked, evDeniedUser)
	if err != nil || allowed || !strings.Contains(reason, "refused:acl") {
		t.Fatalf("expected lockdown ACL refusal, got allowed=%v reason=%q err=%v", allowed, reason, err)
	}

	evReadOnlyDenied := port.InboundEvent{
		PlatformType:   "feishu",
		PeerID:         "u-alice",
		Text:           "/exec rm -rf /",
		IdempotencyKey: "msg-3",
		OutboundMeta:   map[string]string{port.MetaChatType: "group", port.MetaChatID: "g-prod"},
	}
	allowed, reason, err = ing.checkInboundAccess(ctx, chLocked, evReadOnlyDenied)
	if err != nil || allowed || !strings.Contains(reason, "refused:read_only") {
		t.Fatalf("expected lockdown read-only refusal, got allowed=%v reason=%q err=%v", allowed, reason, err)
	}

	evAllowed := port.InboundEvent{
		PlatformType:   "feishu",
		PeerID:         "u-alice",
		Text:           "explain gateway routing",
		IdempotencyKey: "msg-4",
		OutboundMeta:   map[string]string{port.MetaChatType: "group", port.MetaChatID: "g-prod"},
	}
	allowed, reason, err = ing.checkInboundAccess(ctx, chLocked, evAllowed)
	if err != nil || !allowed {
		t.Fatalf("expected authorized read-only question to pass, got allowed=%v reason=%q err=%v", allowed, reason, err)
	}

	sanitized := ing.sanitizeChannelLockdownOutbound(ctx, chLocked, "feishu", "g-prod", raw, evAllowed.OutboundMeta)
	if strings.Contains(sanitized, "sk-proj-") || strings.Contains(sanitized, "<at ") {
		t.Fatalf("expected lockdown outbound sanitization, got %q", sanitized)
	}
}
