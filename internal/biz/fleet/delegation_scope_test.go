package fleet

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveDelegationScopeAndOverlap(t *testing.T) {
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "api", "v1"), 0o755)
	_ = os.MkdirAll(filepath.Join(root, "web", "src"), 0o755)

	// Overlapping nested scopes collapse to outermost.
	sA, err := ResolveDelegationScope(root, []string{"api/v1", "api", "./api/"})
	if err != nil || len(sA) != 1 || sA[0] != "api" {
		t.Fatalf("expected collapsed scope [api], got %v err=%v", sA, err)
	}
	sB, err := ResolveDelegationScope(root, []string{"web/src"})
	if err != nil || len(sB) != 1 || sB[0] != "web/src" {
		t.Fatalf("unexpected scope B: %v err=%v", sB, err)
	}
	if WritableRootsOverlap(sA, sB) {
		t.Fatal("disjoint scopes api and web/src must not overlap")
	}
	if !WritableRootsOverlap(sA, []string{"api/v1"}) {
		t.Fatal("nested scope api/v1 must overlap with api")
	}
	if !WritableRootsOverlap(sA, nil) {
		t.Fatal("empty whole-project scope must overlap with any scoped writer")
	}
	if _, err := ResolveDelegationScope(root, []string{"../escape"}); err == nil {
		t.Fatal("path escape must be rejected")
	}
	for _, bad := range []string{"", ".", "..", `C:foo`, `/abs/path`} {
		if _, err := ResolveDelegationScope(root, []string{bad}); err == nil {
			t.Fatalf("invalid scope %q must be rejected instead of escalating to whole repo", bad)
		}
	}
}

func TestPlanMidTurnCorrection(t *testing.T) {
	if act, err := PlanMidTurnCorrection("codex", StatusWorking, false); err != nil || act != ActionLiveSteer {
		t.Fatalf("codex working should live steer, got %s err=%v", act, err)
	}
	if act, err := PlanMidTurnCorrection("cursor", StatusWorking, false); err != nil || act != ActionInterruptRedirect {
		t.Fatalf("cursor working should interrupt_redirect, got %s err=%v", act, err)
	}
	if _, err := PlanMidTurnCorrection("codex", StatusDone, false); err == nil {
		t.Fatal("done subagent must reject mid-turn correction")
	}
}
