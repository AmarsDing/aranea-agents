package leasekey

import (
	"context"
	"testing"

	"aranea-agents/internal/sandbox"
)

func TestFromContextGameWebUsesSeparateNamespace(t *testing.T) {
	base := ctxWithInvocation("worker-a")
	plain := FromContext(base, "exec-1")
	gameWeb := FromContext(sandbox.WithGameWebProfile(base), "exec-1")
	if gameWeb != plain+"#profile:game-web" {
		t.Fatalf("game-web key=%q, want %q", gameWeb, plain+"#profile:game-web")
	}
	if plain != "app/user/sess-1" {
		t.Fatalf("default key changed: %q", plain)
	}
}

func TestFromContextForProfilePinsGameWebToTrustedMarker(t *testing.T) {
	base := ctxWithInvocation("worker-a")
	got := FromContextForProfile(base, "exec-1", sandbox.GameWebProfileName)
	want := "app/user/sess-1#profile:game-web"
	if got != want {
		t.Fatalf("key=%q, want %q", got, want)
	}
	if got := FromContextForProfile(context.Background(), "exec-1", sandbox.DefaultProfileName); got != "exec-1" {
		t.Fatalf("default no-invocation key=%q", got)
	}
}
