package service

import (
	"context"
	"strings"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/channellockdown"
	"aranea-agents/internal/channel/port"
	"aranea-agents/pkg/loggateway"
)

// SetLockdownEnforcer attaches an optional channellockdown.LockdownEnforcer to
// the channel ingress pipeline. When nil and no channel config enables lockdown,
// inbound and outbound flows remain completely unchanged (zero regression).
func (h *ChannelIngress) SetLockdownEnforcer(enforcer *channellockdown.LockdownEnforcer) {
	if h == nil {
		return
	}
	h.lockdownMu.Lock()
	h.lockdownEnforcer = enforcer
	h.lockdownMu.Unlock()
}

// SetLockdownPolicyProvider attaches an optional LockdownPolicyProvider by wrapping
// it in a stateful LockdownEnforcer.
func (h *ChannelIngress) SetLockdownPolicyProvider(provider channellockdown.LockdownPolicyProvider) {
	if h == nil {
		return
	}
	if provider == nil {
		h.SetLockdownEnforcer(nil)
		return
	}
	h.SetLockdownEnforcer(channellockdown.NewLockdownEnforcer(provider))
}

func (h *ChannelIngress) activeLockdownEnforcer() *channellockdown.LockdownEnforcer {
	if h == nil {
		return nil
	}
	h.lockdownMu.Lock()
	defer h.lockdownMu.Unlock()
	if h.lockdownEnforcer == nil {
		h.lockdownEnforcer = channellockdown.NewLockdownEnforcer(nil)
	}
	return h.lockdownEnforcer
}

func (h *ChannelIngress) evaluateChannelLockdownInbound(ctx context.Context, chRow biz.Channel, ev port.InboundEvent) (bool, string) {
	if h == nil {
		return true, ""
	}
	platform := strings.TrimSpace(ev.PlatformType)
	if platform == "" {
		platform = biz.ChannelTypeFromConfig(chRow.ConfigJSON)
	}
	fallback, _ := channellockdown.ParseLockdownPolicyFromConfigJSON(chRow.ID, platform, chRow.ConfigJSON)

	h.lockdownMu.Lock()
	hasEnforcer := h.lockdownEnforcer != nil
	h.lockdownMu.Unlock()
	if !hasEnforcer && !fallback.Enabled {
		return true, ""
	}

	accessCtx := inboundAccessContextFromEvent(ev)
	askerID := strings.TrimSpace(ev.PeerID)
	if len(accessCtx.UserIDs) > 0 {
		askerID = accessCtx.UserIDs[0]
	}
	chatID := accessCtx.GroupID
	if chatID == "" {
		chatID = strings.TrimSpace(ev.OutboundMeta[port.MetaChatID])
	}
	threadKey := strings.TrimSpace(ev.OutboundMeta[port.MetaThreadID])
	if threadKey == "" {
		threadKey = chatID
	}
	if threadKey == "" {
		threadKey = askerID
	}

	msg := channellockdown.InboundMessage{
		EventID:   strings.TrimSpace(ev.IdempotencyKey),
		TenantID:  strings.TrimSpace(ev.OutboundMeta["tenant_id"]),
		PlaceID:   chatID,
		ThreadKey: threadKey,
		AskerID:   askerID,
		Direct:    !accessCtx.IsGroup,
		IsBot:     metaBool(ev.OutboundMeta["is_bot"]),
		Text:      ev.Text,
		At:        time.Now().UTC(),
	}

	decision := h.activeLockdownEnforcer().EvaluateInbound(ctx, chRow.ID, chatID, fallback, msg)
	if !decision.Accepted {
		if h.lg != nil {
			h.lg.Warn("channel ingress blocked by lockdown policy",
				loggateway.StepID("channel.ingress.lockdown"),
				loggateway.Str("channel_id", chRow.ID),
				loggateway.Str("outcome", decision.Outcome))
		}
		return false, "lockdown:" + decision.Outcome
	}
	return true, ""
}

func (h *ChannelIngress) sanitizeChannelLockdownOutbound(
	ctx context.Context,
	chRow biz.Channel,
	platform string,
	recipient string,
	reply string,
	extra map[string]string,
) string {
	if h == nil || reply == "" {
		return reply
	}
	fallback, _ := channellockdown.ParseLockdownPolicyFromConfigJSON(chRow.ID, platform, chRow.ConfigJSON)
	h.lockdownMu.Lock()
	hasEnforcer := h.lockdownEnforcer != nil
	h.lockdownMu.Unlock()
	if !hasEnforcer && !fallback.Enabled {
		return reply
	}

	chatID := strings.TrimSpace(extra[port.MetaChatID])
	if chatID == "" {
		chatID = strings.TrimSpace(recipient)
	}
	sanitized, redacted := h.activeLockdownEnforcer().SanitizeOutbound(ctx, chRow.ID, chatID, platform, reply, fallback)
	if redacted && h.lg != nil {
		h.lg.Warn("channel outbound reply redacted by lockdown sanitizer",
			loggateway.StepID("channel.outbound.lockdown_sanitize"),
			loggateway.Str("channel_id", chRow.ID),
			loggateway.Str("platform", platform))
	}
	return sanitized
}
