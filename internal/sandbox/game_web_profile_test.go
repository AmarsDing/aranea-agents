package sandbox

import (
	"context"
	"errors"
	"testing"
)

func TestGameWebProfileContext(t *testing.T) {
	ctx := WithGameWebProfile(context.Background())
	profile, ok := ProfileFromContext(ctx)
	if !ok || profile != GameWebProfileName {
		t.Fatalf("ProfileFromContext=(%q, %v), want (%q, true)", profile, ok, GameWebProfileName)
	}
	if _, ok := ProfileFromContext(context.Background()); ok {
		t.Fatal("background context must not select game-web")
	}
}

func TestGameWebProfileDefaultsAndInvariants(t *testing.T) {
	cfg := Config{Profiles: map[string]Profile{
		DefaultProfileName: {Image: "base:test"},
		GameWebProfileName: {
			Image:                "game:test",
			User:                 "0:0",
			Network:              NetworkFull,
			ReadOnlyRootfs:       false,
			RequiresConfirmation: true,
			EgressNetwork:        "unsafe-network",
			EgressProxy:          "http://unsafe-proxy:3128",
		},
	}}.normalize()
	p := cfg.Profiles[GameWebProfileName]
	if p.Network != NetworkNone || !p.ReadOnlyRootfs || p.RequiresConfirmation {
		t.Fatalf("game-web invariants not enforced: %+v", p)
	}
	if p.User != GameWebUser {
		t.Fatalf("game-web User=%q, want %q", p.User, GameWebUser)
	}
	if p.EgressNetwork != "" || p.EgressProxy != "" {
		t.Fatalf("game-web must not carry egress settings: %+v", p)
	}
	if cfg.DefaultProfile != DefaultProfileName {
		t.Fatalf("DefaultProfile=%q, want %q", cfg.DefaultProfile, DefaultProfileName)
	}
}

func TestGameWebProfileIsColdOnly(t *testing.T) {
	eng := newFakeEngine()
	m := newTestManager(t, eng, func(c *Config) {
		c.Pool.MinReady = 2
		c.Pool.MaxReady = 2
	})
	m.replenish(context.Background())
	if got := m.registry.countReady(GameWebProfileName); got != 0 {
		t.Fatalf("game-web ready=%d, want 0", got)
	}
	if got := m.registry.countReady(DefaultProfileName); got != 2 {
		t.Fatalf("codeexec ready=%d, want 2", got)
	}
}

func TestManagerHasProfile(t *testing.T) {
	m := newTestManager(t, newFakeEngine(), nil)
	if !m.HasProfile(GameWebProfileName) || !m.HasProfile(" "+GameWebProfileName+" ") {
		t.Fatal("configured game-web profile was not found")
	}
	if m.HasProfile("missing") {
		t.Fatal("unknown profile reported as configured")
	}
}

func TestSessionLeasesRejectProfileMismatch(t *testing.T) {
	m := newTestManager(t, newFakeEngine(), nil)
	store := NewSessionLeases(m)
	ctx := context.Background()
	lease, err := store.AcquireWithProfile(ctx, "session-1", "agent-1", DefaultProfileName)
	if err != nil {
		t.Fatalf("AcquireWithProfile default: %v", err)
	}
	if _, err := store.AcquireWithProfile(ctx, "session-1", "agent-1", GameWebProfileName); !errors.Is(err, ErrProfileMismatch) {
		t.Fatalf("profile mismatch error=%v, want ErrProfileMismatch", err)
	}
	again, err := store.AcquireWithProfile(ctx, "session-1", "agent-1", "")
	if err != nil || again != lease {
		t.Fatalf("default lease changed after mismatch: lease=%p again=%p err=%v", lease, again, err)
	}
}
