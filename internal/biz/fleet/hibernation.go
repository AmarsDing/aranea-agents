package fleet

import (
	"fmt"
	"strings"
	"time"
)

// DefaultHibernationIdleWindow is the default wait after a resumable agent
// finishes before Orca-style hibernation pauses its idle PTY process.
const DefaultHibernationIdleWindow = 30 * time.Minute

// TeardownState strictly distinguishes logical completion from verified process exit.
type TeardownState string

const (
	TeardownSettled   TeardownState = "settled"   // task has an outcome (succeeded/failed)
	TeardownEnded     TeardownState = "ended"     // session dormant/hibernated, resumable
	TeardownDestroyed TeardownState = "destroyed" // OS process confirmed exited/gone
)

// HibernationInput captures the 8 safety invariants required before hibernating an idle agent.
type HibernationInput struct {
	Agent             string
	Status            string
	HasVisibleClients bool // active WebSocket subscriber or split view
	HasInputSinceDone bool
	DoneSince         time.Time
	IdleWindow        time.Duration
	MobileAttached    bool
	HasUnsettledOrch  bool // pending/dispatched orchestration dispatch
	HasLiveSubagents  bool
	ProviderSessionID string
	Now               time.Time
}

// HibernationDecision explains whether an agent session may safely hibernate.
type HibernationDecision struct {
	Eligible bool   `json:"eligible"`
	Reason   string `json:"reason"`
}

// resumeFlagBuilders is the single source of truth for both IsResumableAgent and
// BuildResumeArgs so an agent can never hibernate without a valid resume command (P2-2).
var resumeFlagBuilders = map[string]func(sid string) []string{
	"claude":      func(sid string) []string { return []string{"--resume", sid} },
	"codex":       func(sid string) []string { return []string{"resume", sid} },
	"gemini":      func(sid string) []string { return []string{"--resume", sid} },
	"opencode":    func(sid string) []string { return []string{"--session", sid} },
	"antigravity": func(sid string) []string { return []string{"--resume", sid} },
}

// IsResumableAgent reports whether the CLI preset supports native resume flags.
func IsResumableAgent(agent string) bool {
	_, ok := resumeFlagBuilders[strings.ToLower(strings.TrimSpace(agent))]
	return ok
}

// EvaluateHibernation enforces all 8 Orca safety invariants before pausing an idle PTY.
func EvaluateHibernation(in HibernationInput) HibernationDecision {
	if in.Status != StatusDone {
		return HibernationDecision{Eligible: false, Reason: "agent_not_done"}
	}
	if in.HasVisibleClients {
		return HibernationDecision{Eligible: false, Reason: "terminal_visible"}
	}
	if in.HasInputSinceDone {
		return HibernationDecision{Eligible: false, Reason: "recent_keystrokes"}
	}
	if !IsResumableAgent(in.Agent) {
		return HibernationDecision{Eligible: false, Reason: "agent_not_resumable"}
	}
	if strings.TrimSpace(in.ProviderSessionID) == "" {
		return HibernationDecision{Eligible: false, Reason: "missing_resume_session_id"}
	}
	if in.MobileAttached {
		return HibernationDecision{Eligible: false, Reason: "mobile_attached"}
	}
	if in.HasUnsettledOrch {
		return HibernationDecision{Eligible: false, Reason: "unsettled_orchestration_dispatch"}
	}
	if in.HasLiveSubagents {
		return HibernationDecision{Eligible: false, Reason: "live_subagents_attached"}
	}
	win := in.IdleWindow
	if win <= 0 {
		win = DefaultHibernationIdleWindow
	}
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}
	if in.DoneSince.IsZero() || now.Sub(in.DoneSince) < win {
		return HibernationDecision{Eligible: false, Reason: "idle_window_not_elapsed"}
	}
	return HibernationDecision{Eligible: true, Reason: "eligible"}
}

// BuildResumeArgs produces the CLI resume flags to transparently restore a hibernated session.
func BuildResumeArgs(agent, providerSessionID string) ([]string, error) {
	sid := strings.TrimSpace(providerSessionID)
	if sid == "" {
		return nil, fmt.Errorf("provider session id required")
	}
	builder, ok := resumeFlagBuilders[strings.ToLower(strings.TrimSpace(agent))]
	if !ok {
		return nil, fmt.Errorf("agent %q has no resume flag mapping", agent)
	}
	return builder(sid), nil
}

// HibernatedRecord stores the persisted metadata required to auto-resume a paused session.
type HibernatedRecord struct {
	SessionID         string        `json:"session_id"`
	WorkspaceID       string        `json:"workspace_id"`
	Agent             string        `json:"agent"`
	ProviderSessionID string        `json:"provider_session_id"`
	Mode              string        `json:"mode"`
	TeardownState     TeardownState `json:"teardown_state"`
	HibernatedAt      string        `json:"hibernated_at"`
}
