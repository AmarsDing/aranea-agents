package channellockdown

import (
	"strings"
	"testing"
)

func TestBuildCleanEnvDeduplicatesHomeAndCapabilitiesMatch(t *testing.T) {
	if CapabilitiesFor("pi").Supported {
		t.Fatal("pi has no lockdown builder and must report Supported=false")
	}
	spec, err := BuildLockdownLaunch("claude", `{}`, "sys", nil,
		[]string{"HOME=/Users/host", "USERPROFILE=C:\\Users\\host", "PATH=/usr/bin", "AWS_SECRET_ACCESS_KEY=leak"},
		"/tmp/private-home")
	if err != nil {
		t.Fatalf("BuildLockdownLaunch failed: %v", err)
	}
	homeCount := 0
	for _, kv := range spec.Env {
		if strings.HasPrefix(strings.ToUpper(kv), "HOME=") {
			homeCount++
			if kv != "HOME=/tmp/private-home" {
				t.Fatalf("host HOME leaked into lockdown env: %s", kv)
			}
		}
		if strings.HasPrefix(strings.ToUpper(kv), "USERPROFILE=") && kv != "USERPROFILE=/tmp/private-home" {
			t.Fatalf("host USERPROFILE leaked into lockdown env: %s", kv)
		}
		if strings.Contains(kv, "AWS_SECRET") {
			t.Fatalf("host secret leaked into lockdown env: %s", kv)
		}
	}
	if homeCount != 1 {
		t.Fatalf("expected exactly 1 HOME entry, got %d (%v)", homeCount, spec.Env)
	}
	// Cross-tenant EventID must NOT poison seen map for legitimate tenant.
	g := NewIngestGuard(ChannelACLConfig{
		ChannelID: "ch1", TenantID: "t-legit", AllowedUsers: map[string]bool{"u1": true}, AllowedPlaces: map[string]bool{"p1": true},
	})
	if dec := g.Evaluate(InboundMessage{EventID: "ev-1", TenantID: "t-evil", AskerID: "u1", PlaceID: "p1", Text: "hi"}); dec.Outcome != "dropped:tenant" {
		t.Fatalf("expected dropped:tenant, got %+v", dec)
	}
	if dec := g.Evaluate(InboundMessage{EventID: "ev-1", TenantID: "t-legit", AskerID: "u1", PlaceID: "p1", Text: "hi"}); !dec.Accepted {
		t.Fatalf("cross-tenant EventID poisoned legitimate tenant: %+v", dec)
	}
}
