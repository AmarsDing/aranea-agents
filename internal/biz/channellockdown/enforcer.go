package channellockdown

import (
	"context"
	"encoding/json"
	"os"
	"sort"
	"strings"
	"sync"
)

const maxEnforcerGuards = 2048

// LockdownPolicy configures optional zero-trust inbound/outbound enforcement for
// a channel or chat. Disabled by default (Enabled == false -> zero behavior change).
type LockdownPolicy struct {
	Enabled         bool              `json:"enabled"`
	ReadOnly        bool              `json:"read_only,omitempty"`
	ACL             ChannelACLConfig  `json:"-"`
	HomeDir         string            `json:"home_dir,omitempty"`
	ProjectRoots    map[string]string `json:"project_roots,omitempty"`
	BlockedCommands []string          `json:"blocked_commands,omitempty"`
}

// LockdownPolicyProvider resolves an optional LockdownPolicy for a given channel and chat.
// Returning (policy, false) or policy.Enabled == false disables lockdown for that target.
type LockdownPolicyProvider interface {
	LockdownPolicyForChannel(ctx context.Context, channelID, chatID string) (LockdownPolicy, bool)
}

var defaultReadOnlyBlockedPrefixes = []string{
	"/exec", "/run", "/deploy", "/delete", "/rm", "/write", "/edit", "/apply",
}

// EvaluateInbound enforces lockdown policy (read-only command block + ACL/group/quota gate).
// When policy.Enabled is false, the message is immediately accepted without mutation.
func EvaluateInbound(guard *IngestGuard, policy LockdownPolicy, msg InboundMessage) IngestDecision {
	if !policy.Enabled {
		return IngestDecision{Accepted: true, Outcome: "bypassed"}
	}
	if policy.ReadOnly && violatesReadOnlyCommand(msg.Text, policy.BlockedCommands) {
		return IngestDecision{Accepted: false, Outcome: "refused:read_only"}
	}
	if guard == nil {
		guard = NewIngestGuard(policy.ACL)
	}
	return guard.Evaluate(msg)
}

// SanitizeOutbound applies secret redaction, host path stripping, platform mention
// neutralization, and length capping when policy.Enabled is true.
func SanitizeOutbound(platform, text string, policy LockdownPolicy) (string, bool) {
	if !policy.Enabled {
		return text, false
	}
	homeDir := strings.TrimSpace(policy.HomeDir)
	if homeDir == "" {
		if h, err := os.UserHomeDir(); err == nil {
			homeDir = h
		}
	}
	return SanitizeOutboundReply(platform, text, homeDir, policy.ProjectRoots)
}

func violatesReadOnlyCommand(text string, extraBlocked []string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(text))
	if trimmed == "" {
		return false
	}
	fields := strings.Fields(trimmed)
	cmdTok := ""
	for _, tok := range fields {
		// Skip leading @bot or platform mention tokens (e.g. "@bot /exec", "<@U123> /exec").
		if strings.HasPrefix(tok, "@") || (strings.HasPrefix(tok, "<@") && strings.HasSuffix(tok, ">")) {
			continue
		}
		cmdTok = tok
		break
	}
	if cmdTok == "" {
		return false
	}
	// Normalize "/exec@bot" -> "/exec".
	if strings.HasPrefix(cmdTok, "/") {
		if idx := strings.IndexByte(cmdTok, '@'); idx > 1 {
			cmdTok = cmdTok[:idx]
		}
	}
	for _, p := range defaultReadOnlyBlockedPrefixes {
		if cmdTok == p {
			return true
		}
	}
	for _, raw := range extraBlocked {
		p := strings.ToLower(strings.TrimSpace(raw))
		if p != "" && cmdTok == p {
			return true
		}
	}
	return false
}

type enforcerGuardEntry struct {
	guard    *IngestGuard
	lastUsed uint64
}

// LockdownEnforcer coordinates LockdownPolicyProvider lookups and stateful per-channel
// IngestGuard instances (thread-safe via sync.Mutex, never sync.Map).
type LockdownEnforcer struct {
	provider LockdownPolicyProvider
	mu       sync.Mutex
	guards   map[string]*enforcerGuardEntry
	useSeq   uint64
}

// NewLockdownEnforcer constructs an enforcer backed by provider (nil disables provider lookups).
func NewLockdownEnforcer(provider LockdownPolicyProvider) *LockdownEnforcer {
	return &LockdownEnforcer{
		provider: provider,
		guards:   make(map[string]*enforcerGuardEntry),
	}
}

// EvaluateInbound evaluates msg under the resolved policy for (channelID, chatID).
// If fallbackPolicy.Enabled is true and provider does not return an enabled policy,
// fallbackPolicy is used.
func (e *LockdownEnforcer) EvaluateInbound(
	ctx context.Context,
	channelID, chatID string,
	fallbackPolicy LockdownPolicy,
	msg InboundMessage,
) IngestDecision {
	policy, ok := e.resolvePolicy(ctx, channelID, chatID, fallbackPolicy)
	if !ok || !policy.Enabled {
		return IngestDecision{Accepted: true, Outcome: "bypassed"}
	}
	guard := e.guardFor(channelID, chatID, policy.ACL)
	return EvaluateInbound(guard, policy, msg)
}

// SanitizeOutbound sanitizes an outbound reply if lockdown is enabled for (channelID, chatID).
func (e *LockdownEnforcer) SanitizeOutbound(
	ctx context.Context,
	channelID, chatID, platform, text string,
	fallbackPolicy LockdownPolicy,
) (string, bool) {
	policy, ok := e.resolvePolicy(ctx, channelID, chatID, fallbackPolicy)
	if !ok || !policy.Enabled {
		return text, false
	}
	return SanitizeOutbound(platform, text, policy)
}

func (e *LockdownEnforcer) resolvePolicy(ctx context.Context, channelID, chatID string, fallback LockdownPolicy) (LockdownPolicy, bool) {
	if e != nil && e.provider != nil {
		if p, ok := e.provider.LockdownPolicyForChannel(ctx, channelID, chatID); ok {
			return p, p.Enabled
		}
	}
	if fallback.Enabled {
		return fallback, true
	}
	return LockdownPolicy{}, false
}

func (e *LockdownEnforcer) guardFor(channelID, chatID string, cfg ChannelACLConfig) *IngestGuard {
	if e == nil {
		return NewIngestGuard(cfg)
	}
	key := strings.TrimSpace(channelID)
	if e.provider != nil {
		key = key + "\x00" + strings.TrimSpace(chatID)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.guards == nil {
		e.guards = make(map[string]*enforcerGuardEntry)
	}
	e.useSeq++
	if ent, ok := e.guards[key]; ok {
		ent.lastUsed = e.useSeq
		ent.guard.UpdateConfig(cfg)
		return ent.guard
	}
	if len(e.guards) >= maxEnforcerGuards {
		e.evictOldestGuardsLocked(maxEnforcerGuards / 2)
	}
	g := NewIngestGuard(cfg)
	e.guards[key] = &enforcerGuardEntry{guard: g, lastUsed: e.useSeq}
	return g
}

func (e *LockdownEnforcer) evictOldestGuardsLocked(count int) {
	if count <= 0 || len(e.guards) == 0 {
		return
	}
	type keySeq struct {
		key string
		seq uint64
	}
	items := make([]keySeq, 0, len(e.guards))
	for k, ent := range e.guards {
		items = append(items, keySeq{key: k, seq: ent.lastUsed})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].seq < items[j].seq })
	if count > len(items) {
		count = len(items)
	}
	for i := 0; i < count; i++ {
		delete(e.guards, items[i].key)
	}
}

type channelLockdownConfigJSON struct {
	Lockdown *struct {
		Enabled         bool              `json:"enabled"`
		ReadOnly        bool              `json:"read_only"`
		TenantID        string            `json:"tenant_id"`
		AllowedUsers    []string          `json:"allowed_users"`
		AllowedPlaces   []string          `json:"allowed_places"`
		AllowDirect     bool              `json:"allow_direct"`
		DailyPerUser    int               `json:"daily_per_user"`
		DailyTotal      int               `json:"daily_total"`
		HomeDir         string            `json:"home_dir"`
		ProjectRoots    map[string]string `json:"project_roots"`
		BlockedCommands []string          `json:"blocked_commands"`
	} `json:"lockdown"`
}

// ParseLockdownPolicyFromConfigJSON parses an optional "lockdown" block inside a
// channel's config_json. Returns (zero, false) when absent or disabled.
func ParseLockdownPolicyFromConfigJSON(channelID, platform, configJSON string) (LockdownPolicy, bool) {
	if strings.TrimSpace(configJSON) == "" {
		return LockdownPolicy{}, false
	}
	var raw channelLockdownConfigJSON
	if err := json.Unmarshal([]byte(configJSON), &raw); err != nil || raw.Lockdown == nil || !raw.Lockdown.Enabled {
		return LockdownPolicy{}, false
	}
	ld := raw.Lockdown
	users := make(map[string]bool, len(ld.AllowedUsers))
	for _, u := range ld.AllowedUsers {
		if s := strings.TrimSpace(u); s != "" {
			users[s] = true
		}
	}
	places := make(map[string]bool, len(ld.AllowedPlaces))
	for _, p := range ld.AllowedPlaces {
		if s := strings.TrimSpace(p); s != "" {
			places[s] = true
		}
	}
	return LockdownPolicy{
		Enabled:  true,
		ReadOnly: ld.ReadOnly,
		ACL: ChannelACLConfig{
			ChannelID:     channelID,
			Platform:      platform,
			TenantID:      strings.TrimSpace(ld.TenantID),
			AllowedUsers:  users,
			AllowedPlaces: places,
			AllowDirect:   ld.AllowDirect,
			DailyPerUser:  ld.DailyPerUser,
			DailyTotal:    ld.DailyTotal,
		},
		HomeDir:         strings.TrimSpace(ld.HomeDir),
		ProjectRoots:    ld.ProjectRoots,
		BlockedCommands: ld.BlockedCommands,
	}, true
}
