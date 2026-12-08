package channellockdown

import (
	"context"
	"strings"
	"testing"
	"time"
)

type staticPolicyProvider struct {
	policies map[string]LockdownPolicy
}

func (p staticPolicyProvider) LockdownPolicyForChannel(_ context.Context, channelID, chatID string) (LockdownPolicy, bool) {
	if pol, ok := p.policies[channelID+":"+chatID]; ok {
		return pol, true
	}
	if pol, ok := p.policies[channelID]; ok {
		return pol, true
	}
	return LockdownPolicy{}, false
}

func TestLockdownEnforcerDisabledByDefaultAndEnabledEnforcement(t *testing.T) {
	enforcer := NewLockdownEnforcer(staticPolicyProvider{
		policies: map[string]LockdownPolicy{
			"ch-locked": {
				Enabled:  true,
				ReadOnly: true,
				ACL: ChannelACLConfig{
					ChannelID:     "ch-locked",
					Platform:      "feishu",
					AllowedUsers:  map[string]bool{"u-alice": true},
					AllowedPlaces: map[string]bool{"g-eng": true},
					AllowDirect:   false,
					DailyPerUser:  2,
					DailyTotal:    5,
				},
				HomeDir:      "/home/runner",
				ProjectRoots: map[string]string{"aranea": "/srv/aranea"},
			},
		},
	})
	ctx := context.Background()

	// 1. Channel without policy -> bypassed (zero regression).
	decOff := enforcer.EvaluateInbound(ctx, "ch-open", "g-any", LockdownPolicy{}, InboundMessage{
		EventID: "ev-open", AskerID: "stranger", PlaceID: "g-any", Text: "/deploy prod",
	})
	if !decOff.Accepted || decOff.Outcome != "bypassed" {
		t.Fatalf("expected bypassed for non-lockdown channel, got %+v", decOff)
	}
	rawReply := "secret sk-proj-TestSecretKey1234567890 <at user_id=\"all\">"
	outOff, redOff := enforcer.SanitizeOutbound(ctx, "ch-open", "g-any", "feishu", rawReply, LockdownPolicy{})
	if redOff || outOff != rawReply {
		t.Fatalf("expected untouched reply when lockdown disabled, got red=%v out=%q", redOff, outOff)
	}

	// 2. Enabled channel enforces read-only command blocking.
	decRO := enforcer.EvaluateInbound(ctx, "ch-locked", "g-eng", LockdownPolicy{}, InboundMessage{
		EventID: "ev-ro", AskerID: "u-alice", PlaceID: "g-eng", ThreadKey: "t1", Text: "/deploy prod", At: time.Now(),
	})
	if decRO.Accepted || decRO.Outcome != "refused:read_only" {
		t.Fatalf("expected refused:read_only, got %+v", decRO)
	}

	// 3. Enabled channel enforces ACL (unauthorized user / unauthorized group / DM denied).
	decACL := enforcer.EvaluateInbound(ctx, "ch-locked", "g-eng", LockdownPolicy{}, InboundMessage{
		EventID: "ev-acl", AskerID: "u-mallory", PlaceID: "g-eng", ThreadKey: "t1", Text: "how does auth work?", At: time.Now(),
	})
	if decACL.Accepted || decACL.Outcome != "refused:acl" {
		t.Fatalf("expected refused:acl for unauthorized user, got %+v", decACL)
	}

	// 4. Allowed user in allowed group with read-only query succeeds.
	decOK := enforcer.EvaluateInbound(ctx, "ch-locked", "g-eng", LockdownPolicy{}, InboundMessage{
		EventID: "ev-ok", AskerID: "u-alice", PlaceID: "g-eng", ThreadKey: "t1", Text: "explain auth flow", At: time.Now(),
	})
	if !decOK.Accepted || decOK.Outcome != "accepted" {
		t.Fatalf("expected accepted for authorized user, got %+v", decOK)
	}

	// 5. Outbound reply on locked channel redacts secrets, paths, and Feishu mass-mention tags.
	san, redacted := enforcer.SanitizeOutbound(ctx, "ch-locked", "g-eng", "feishu",
		"key sk-proj-TestSecretKey1234567890 at /srv/aranea/main.go <at user_id=\"all\">", LockdownPolicy{})
	if !redacted || strings.Contains(san, "sk-proj-") || strings.Contains(san, "/srv/aranea") || strings.Contains(san, "<at ") {
		t.Fatalf("outbound sanitizer failed: redacted=%v out=%q", redacted, san)
	}
}

func TestParseLockdownPolicyFromConfigJSON(t *testing.T) {
	if _, ok := ParseLockdownPolicyFromConfigJSON("ch1", "feishu", `{"type":"feishu"}`); ok {
		t.Fatal("expected disabled by default when lockdown block absent")
	}
	if _, ok := ParseLockdownPolicyFromConfigJSON("ch1", "feishu", `{"lockdown":{"enabled":false}}`); ok {
		t.Fatal("expected disabled when enabled=false")
	}
	pol, ok := ParseLockdownPolicyFromConfigJSON("ch1", "feishu", `{
		"lockdown": {
			"enabled": true,
			"read_only": true,
			"allowed_users": ["u1"],
			"allowed_places": ["g1"],
			"allow_direct": false
		}
	}`)
	if !ok || !pol.Enabled || !pol.ReadOnly || !pol.ACL.AllowedUsers["u1"] || !pol.ACL.AllowedPlaces["g1"] {
		t.Fatalf("unexpected parsed policy: ok=%v pol=%+v", ok, pol)
	}
}

func TestLockdownEnforcerLiveACLRevocationCrossChatAndBotCommands(t *testing.T) {
	ctx := context.Background()
	provider := staticPolicyProvider{
		policies: map[string]LockdownPolicy{
			"ch1:chat-a": {
				Enabled:  true,
				ReadOnly: true,
				ACL: ChannelACLConfig{
					ChannelID:     "ch1",
					Platform:      "feishu",
					AllowedUsers:  map[string]bool{"u-alice": true, "u-bob": true},
					AllowedPlaces: map[string]bool{"chat-a": true},
					DailyPerUser:  2,
					DailyTotal:    10,
				},
			},
			"ch1:chat-b": {
				Enabled:  true,
				ReadOnly: true,
				ACL: ChannelACLConfig{
					ChannelID:     "ch1",
					Platform:      "feishu",
					AllowedUsers:  map[string]bool{"u-charlie": true},
					AllowedPlaces: map[string]bool{"chat-b": true},
					DailyPerUser:  2,
					DailyTotal:    10,
				},
			},
		},
	}
	enforcer := NewLockdownEnforcer(provider)
	now := time.Now().UTC()

	// 1. Alice initially allowed in chat-a; Charlie allowed in chat-b; cross-chat denied.
	if dec := enforcer.EvaluateInbound(ctx, "ch1", "chat-a", LockdownPolicy{}, InboundMessage{
		EventID: "ev-1", AskerID: "u-alice", PlaceID: "chat-a", ThreadKey: "t1", Text: "hello", At: now,
	}); !dec.Accepted {
		t.Fatalf("alice should be accepted in chat-a: %+v", dec)
	}
	if dec := enforcer.EvaluateInbound(ctx, "ch1", "chat-b", LockdownPolicy{}, InboundMessage{
		EventID: "ev-2", AskerID: "u-alice", PlaceID: "chat-b", ThreadKey: "t1", Text: "hello", At: now,
	}); dec.Accepted || dec.Outcome != "refused:acl" {
		t.Fatalf("alice must not inherit chat-a ACL in chat-b: %+v", dec)
	}
	if dec := enforcer.EvaluateInbound(ctx, "ch1", "chat-b", LockdownPolicy{}, InboundMessage{
		EventID: "ev-3", AskerID: "u-charlie", PlaceID: "chat-b", ThreadKey: "t1", Text: "hello", At: now,
	}); !dec.Accepted {
		t.Fatalf("charlie should be accepted in chat-b: %+v", dec)
	}

	// 2. Live ACL revocation: remove u-alice from chat-a -> immediately refused without restart!
	// Also confirm u-bob's existing quota/guard state is preserved on refresh.
	if dec := enforcer.EvaluateInbound(ctx, "ch1", "chat-a", LockdownPolicy{}, InboundMessage{
		EventID: "ev-bob-1", AskerID: "u-bob", PlaceID: "chat-a", ThreadKey: "t1", Text: "first", At: now,
	}); !dec.Accepted {
		t.Fatalf("bob first message should be accepted: %+v", dec)
	}
	polA := provider.policies["ch1:chat-a"]
	polA.ACL.AllowedUsers = map[string]bool{"u-bob": true}
	provider.policies["ch1:chat-a"] = polA

	if dec := enforcer.EvaluateInbound(ctx, "ch1", "chat-a", LockdownPolicy{}, InboundMessage{
		EventID: "ev-alice-revoked", AskerID: "u-alice", PlaceID: "chat-a", ThreadKey: "t1", Text: "after revoke", At: now,
	}); dec.Accepted || dec.Outcome != "refused:acl" {
		t.Fatalf("revoked user u-alice must be rejected immediately without restart: %+v", dec)
	}
	// Bob's quota counter preserved across UpdateConfig (DailyPerUser=2 -> 2nd succeeds, 3rd hits quota).
	if dec := enforcer.EvaluateInbound(ctx, "ch1", "chat-a", LockdownPolicy{}, InboundMessage{
		EventID: "ev-bob-2", AskerID: "u-bob", PlaceID: "chat-a", ThreadKey: "t1", Text: "second", At: now,
	}); !dec.Accepted {
		t.Fatalf("bob second message should be accepted: %+v", dec)
	}
	if dec := enforcer.EvaluateInbound(ctx, "ch1", "chat-a", LockdownPolicy{}, InboundMessage{
		EventID: "ev-bob-3", AskerID: "u-bob", PlaceID: "chat-a", ThreadKey: "t1", Text: "third", At: now,
	}); dec.Accepted || dec.Outcome != "refused:quota" {
		t.Fatalf("bob third message must hit preserved quota: %+v", dec)
	}

	// 3. @bot /exec and /exec@bot forms blocked in read-only mode.
	for _, cmd := range []string{"@bot /exec ls", "/exec@aranea_bot ls", "@aranea /deploy@bot prod", "<@U12345> /rm -rf /"} {
		dec := enforcer.EvaluateInbound(ctx, "ch1", "chat-b", LockdownPolicy{}, InboundMessage{
			EventID: "ev-cmd-" + cmd, AskerID: "u-charlie", PlaceID: "chat-b", ThreadKey: "t1", Text: cmd, At: now,
		})
		if dec.Accepted || dec.Outcome != "refused:read_only" {
			t.Fatalf("read-only command %q must be blocked, got %+v", cmd, dec)
		}
	}
}
