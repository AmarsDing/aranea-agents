package fleet

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUsecasePrepareWorkspaceRecipeTrustAndDefaults(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	u := newTestUsecase(t, tmp)

	// 1. No recipe file -> safe default (trusted=true, no setup executed).
	emptyRepo := filepath.Join(tmp, "repo-no-recipe")
	_ = os.MkdirAll(emptyRepo, 0o755)
	rep, err := u.PrepareWorkspaceRecipe(ctx, "proj-empty", emptyRepo, emptyRepo, nil)
	if err != nil || !rep.Trusted || rep.SetupExecuted || rep.Recipe != nil {
		t.Fatalf("expected safe default with no recipe, got rep=%+v err=%v", rep, err)
	}

	// 2. Repo with unapproved aranea.yaml setup script -> blocked safely!
	repoWithRecipe := filepath.Join(tmp, "repo-with-recipe")
	_ = os.MkdirAll(filepath.Join(repoWithRecipe, ".cache"), 0o755)
	recipeBytes := []byte("scripts:\n  setup: echo setup-ran\nworktree:\n  sharedDirectories:\n    - .cache\n")
	if err := os.WriteFile(filepath.Join(repoWithRecipe, "aranea.yaml"), recipeBytes, 0o600); err != nil {
		t.Fatalf("write aranea.yaml: %v", err)
	}
	var ranScript string
	runner := func(_ context.Context, _ string, script string) error {
		ranScript = script
		return nil
	}
	repUnapproved, err := u.PrepareWorkspaceRecipe(ctx, "proj-1", repoWithRecipe, repoWithRecipe, runner)
	if err != nil || repUnapproved.Trusted || repUnapproved.SetupExecuted || ranScript != "" {
		t.Fatalf("unapproved recipe must not execute setup: rep=%+v err=%v ran=%q", repUnapproved, err, ranScript)
	}

	// 3. Approve SHA-256 -> trusted & setup executes cleanly!
	if err := u.ApproveRepoRecipe(ctx, "proj-1", repUnapproved.Recipe.ContentSHA256); err != nil {
		t.Fatalf("ApproveRepoRecipe: %v", err)
	}
	repApproved, err := u.PrepareWorkspaceRecipe(ctx, "proj-1", repoWithRecipe, repoWithRecipe, runner)
	if err != nil || !repApproved.Trusted || !repApproved.SetupExecuted || ranScript != "echo setup-ran" {
		t.Fatalf("approved recipe should execute setup: rep=%+v err=%v ran=%q", repApproved, err, ranScript)
	}
	if len(repApproved.SharedDirsUsed) != 1 || repApproved.SharedDirsUsed[0] != ".cache" {
		t.Fatalf("expected .cache in SharedDirsUsed, got %+v", repApproved.SharedDirsUsed)
	}
}

func TestUsecaseSweepIdleTerminalsHibernationAndResumeArgs(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	u := newTestUsecase(t, tmp)
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

	// Eligible idle claude session (done 45m ago, no clients, has providerSessionID).
	idleSess := newSession("t-idle", "tok-idle", sessionSpec{WorkspaceID: "ws-1", Agent: "claude", Mode: PermManual}, nil)
	idleSess.mu.Lock()
	idleSess.status = StatusDone
	idleSess.statusChangedAt = now.Add(-45 * time.Minute)
	idleSess.providerSessionID = "claude-sess-77"
	idleSess.mu.Unlock()

	// Active visible session (has subscriber -> must NOT hibernate).
	visSess := newSession("t-vis", "tok-vis", sessionSpec{WorkspaceID: "ws-2", Agent: "claude"}, nil)
	visSess.mu.Lock()
	visSess.status = StatusDone
	visSess.statusChangedAt = now.Add(-60 * time.Minute)
	visSess.providerSessionID = "claude-sess-88"
	visSess.subs[1] = make(chan Frame, 1)
	visSess.mu.Unlock()

	// Recent done session (only 5m ago < 30m idle window -> must NOT hibernate).
	freshSess := newSession("t-fresh", "tok-fresh", sessionSpec{WorkspaceID: "ws-3", Agent: "codex"}, nil)
	freshSess.mu.Lock()
	freshSess.status = StatusDone
	freshSess.statusChangedAt = now.Add(-5 * time.Minute)
	freshSess.providerSessionID = "codex-thr-99"
	freshSess.mu.Unlock()

	u.mu.Lock()
	u.sessions["t-idle"] = idleSess
	u.byToken["tok-idle"] = idleSess
	u.order = append(u.order, "t-idle", "t-vis", "t-fresh")
	u.wake["t-idle"] = true
	u.sessions["t-vis"] = visSess
	u.byToken["tok-vis"] = visSess
	u.sessions["t-fresh"] = freshSess
	u.byToken["tok-fresh"] = freshSess
	u.mu.Unlock()

	hibernated, err := u.SweepIdleTerminalsAt(ctx, now)
	if err != nil {
		t.Fatalf("SweepIdleTerminalsAt failed: %v", err)
	}
	if len(hibernated) != 1 || hibernated[0].SessionID != "t-idle" || hibernated[0].TeardownState != TeardownEnded {
		t.Fatalf("expected only t-idle to hibernate, got %+v", hibernated)
	}

	// Verify idle session removed from live sessions, u.order, and u.wake while visible/fresh remain.
	if _, ok := u.Session("t-idle"); ok {
		t.Fatal("hibernated session t-idle should be removed from active sessions")
	}
	u.mu.Lock()
	_, stillWake := u.wake["t-idle"]
	stillInOrder := false
	for _, id := range u.order {
		if id == "t-idle" {
			stillInOrder = true
		}
	}
	u.mu.Unlock()
	if stillWake || stillInOrder {
		t.Fatalf("hibernated session leaked in wake=%v or order=%v", stillWake, stillInOrder)
	}
	// Once hibernating, Subscribe returns an exit frame and Write fails.
	_, ch, unsub := idleSess.Subscribe()
	defer unsub()
	if fr, ok := <-ch; !ok || !fr.Exit {
		t.Fatalf("expected immediate exit frame on hibernating session Subscribe, got ok=%v fr=%+v", ok, fr)
	}
	if err := idleSess.Write([]byte("ls\n")); err == nil {
		t.Fatal("expected Write to reject hibernating session")
	}
	if _, ok := u.Session("t-vis"); !ok {
		t.Fatal("visible session t-vis must remain active")
	}
	if _, ok := u.Session("t-fresh"); !ok {
		t.Fatal("fresh session t-fresh must remain active")
	}

	// Verify resume args can be reconstructed via BuildResumeArgs from persisted metadata.
	args, rec, err := u.ResumeArgsForHibernated(ctx, "t-idle")
	if err != nil {
		t.Fatalf("ResumeArgsForHibernated: %v", err)
	}
	if rec.ProviderSessionID != "claude-sess-77" || len(args) != 2 || args[0] != "--resume" || args[1] != "claude-sess-77" {
		t.Fatalf("unexpected resume args=%v rec=%+v", args, rec)
	}
}

func TestUsecaseRecommendAgentForDispatchQuotaPace(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	u := newTestUsecase(t, tmp)
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

	// Seed deterministic cached agent usage:
	// - claude: 7d window, 1d left (<25% left), only 40% used -> VerdictUnderused (top priority!)
	// - codex:  5h window, 2h left (60% elapsed), 50% used  -> VerdictOnTrack
	// - gemini: 5h window, 3h left (40% elapsed), 70% used  -> VerdictFast (projected 175%)
	u.usageMu.Lock()
	u.usageAt = now
	u.usageCache = []AgentUsage{
		{
			Agent: "gemini", UpdatedAt: now.Format(time.RFC3339),
			Windows: []UsageWindow{{Label: "5h", Percent: 70, ResetsAt: now.Add(3 * time.Hour).Format(time.RFC3339)}},
		},
		{
			Agent: "codex", UpdatedAt: now.Format(time.RFC3339),
			Windows: []UsageWindow{{Label: "5h", Percent: 50, ResetsAt: now.Add(2 * time.Hour).Format(time.RFC3339)}},
		},
		{
			Agent: "claude", UpdatedAt: now.Format(time.RFC3339),
			Windows: []UsageWindow{{Label: "7d", Percent: 40, ResetsAt: now.Add(24 * time.Hour).Format(time.RFC3339)}},
		},
	}
	u.usageMu.Unlock()

	best, ranked := u.RecommendAgentForDispatchAt(ctx, []string{"gemini", "codex", "claude"}, now)
	if len(ranked) != 3 {
		t.Fatalf("expected 3 ranked agents, got %d", len(ranked))
	}
	if best.AgentID != "claude" || best.Eval.Verdict != VerdictUnderused {
		t.Fatalf("expected claude (underused) as top pick, got %+v", best)
	}
	if ranked[1].AgentID != "codex" || ranked[1].Eval.Verdict != VerdictOnTrack {
		t.Fatalf("expected codex (on_track) second, got %+v", ranked[1])
	}
	if ranked[2].AgentID != "gemini" || ranked[2].Eval.Verdict != VerdictFast {
		t.Fatalf("expected gemini (fast) third, got %+v", ranked[2])
	}
}
