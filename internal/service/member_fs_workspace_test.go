package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"aranea-agents/internal/workspace"
)

func TestMemberDirResolverSharedProjectRoot(t *testing.T) {
	base := t.TempDir()
	t.Setenv("ARANEA_WORKSPACE_ROOT", base)
	root, err := workspace.DeriveProjectRoot(base, "ws-1", "team-1", "sess-1")
	if err != nil {
		t.Fatal(err)
	}
	resolver := &memberDirResolver{}
	ctx := workspace.WithContext(context.Background(), "ws-1")
	ctx = workspace.WithProjectRoot(ctx, root)
	got, err := resolver.ResolveDir(ctx, "agent-1")
	if err != nil {
		t.Fatal(err)
	}
	if got != root {
		t.Fatalf("shared member dir = %q, want %q", got, root)
	}
}

func TestMemberDirResolverKeepsDefaultWorkspaceLayout(t *testing.T) {
	base := t.TempDir()
	t.Setenv("ARANEA_WORKSPACE_ROOT", base)
	want := filepath.Join(base, "workspace", "ws-1", "agent-1")
	if err := os.MkdirAll(want, 0o755); err != nil {
		t.Fatal(err)
	}
	resolver := &memberDirResolver{}
	got, err := resolver.ResolveDir(workspace.WithContext(context.Background(), "ws-1"), "agent-1")
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("default member dir = %q, want %q", got, want)
	}
}

func TestMemberDirResolverRejectsInvalidSharedRoot(t *testing.T) {
	base := t.TempDir()
	t.Setenv("ARANEA_WORKSPACE_ROOT", base)
	resolver := &memberDirResolver{}
	ctx := workspace.WithContext(context.Background(), "ws-1")
	ctx = workspace.WithProjectRoot(ctx, filepath.Join(base, "outside"))
	if _, err := resolver.ResolveDir(ctx, "agent-1"); err == nil {
		t.Fatal("expected invalid shared project root error")
	}
}
