package fleet

import (
	"context"
	"testing"
	"time"
)

func TestWorkspaceMemoryContextResolvesProjectAndBranch(t *testing.T) {
	repo := gitInit(t)
	u := newTestUsecase(t, repo)
	wc, err := u.WorkspaceMemoryContext(context.Background(), primaryID("p1"))
	if err != nil {
		t.Fatal(err)
	}
	if wc.ProjectName != "demo" || wc.ProjectPath != repo {
		t.Fatalf("project not resolved: %+v", wc)
	}
	if wc.Workspace.Branch != "main" {
		t.Fatalf("branch = %q, want main", wc.Workspace.Branch)
	}
	if _, err := u.WorkspaceMemoryContext(context.Background(), "ws-missing"); err == nil {
		t.Fatal("unknown worktree must error")
	}
}

func TestCheckpointCompletedHookFiresOncePerTransition(t *testing.T) {
	repo := gitInit(t)
	u := newTestUsecase(t, repo)
	got := make(chan WorkspaceMemoryContext, 4)
	u.SetCheckpointCompletedHook(func(_ context.Context, wc WorkspaceMemoryContext, cp WorktreeCheckpoint) {
		if cp.Status != CheckpointCompleted {
			t.Errorf("hook fired for status %q", cp.Status)
		}
		got <- wc
	})
	ctx := context.Background()
	ws := primaryID("p1")

	if _, err := u.SetCheckpoint(ctx, ws, "in-progress", "working", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := u.SetCheckpoint(ctx, ws, "done", "finished the refactor", "", ""); err != nil {
		t.Fatal(err)
	}
	select {
	case wc := <-got:
		if wc.ProjectName != "demo" || wc.Workspace.ID != ws {
			t.Fatalf("hook got wrong context: %+v", wc)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("hook did not fire on transition to completed")
	}

	// Re-saving an already completed checkpoint is not a new completion.
	if _, err := u.SetCheckpoint(ctx, ws, "completed", "edited comment", "", ""); err != nil {
		t.Fatal(err)
	}
	select {
	case wc := <-got:
		t.Fatalf("hook must fire once per transition, fired again: %+v", wc)
	case <-time.After(300 * time.Millisecond):
	}

	// Clearing the hook stops notifications.
	u.SetCheckpointCompletedHook(nil)
	if _, err := u.SetCheckpoint(ctx, ws, "in-progress", "reopened", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := u.SetCheckpoint(ctx, ws, "completed", "done again", "", ""); err != nil {
		t.Fatal(err)
	}
	select {
	case wc := <-got:
		t.Fatalf("cleared hook must not fire: %+v", wc)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestCLIMemoryLookup(t *testing.T) {
	repo := gitInit(t)
	u := newTestUsecase(t, repo)
	info := TerminalInfo{WorkspaceID: primaryID("p1")}
	ctx := context.Background()

	if _, err := u.cliMemoryLookup(ctx, info, "  "); err == nil {
		t.Fatal("empty query must be rejected")
	}
	if out, err := u.cliMemoryLookup(ctx, info, "panic: nil map"); err != nil || out != "编码记忆未启用。" {
		t.Fatalf("unwired lookup must say so, got %q %v", out, err)
	}

	var gotTenant, gotQuery string
	var gotWC WorkspaceMemoryContext
	u.SetCodingMemoryLookup(func(_ context.Context, tenant string, wc WorkspaceMemoryContext, q string) (string, error) {
		gotTenant, gotWC, gotQuery = tenant, wc, q
		return "<coding_memory>hit</coding_memory>", nil
	})
	out, err := u.cliMemoryLookup(ctx, info, "panic: nil map")
	if err != nil || out != "<coding_memory>hit</coding_memory>" {
		t.Fatalf("lookup output = %q, %v", out, err)
	}
	if gotTenant != "default" || gotWC.ProjectName != "demo" || gotQuery != "panic: nil map" {
		t.Fatalf("lookup got tenant=%q project=%q query=%q", gotTenant, gotWC.ProjectName, gotQuery)
	}

	// A checkpoint owned by a tenant scopes the lookup to that tenant.
	if _, err := u.SetCheckpointForTenant(ctx, "ws-tenant-a", primaryID("p1"), "in-progress", "x", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := u.cliMemoryLookup(ctx, info, "panic: nil map"); err != nil || gotTenant != "ws-tenant-a" {
		t.Fatalf("tenant from checkpoint expected, got %q %v", gotTenant, err)
	}
}
