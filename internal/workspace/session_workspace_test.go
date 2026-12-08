package workspace

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestSessionWorkspaceContext(t *testing.T) {
	if _, ok := SessionWorkspaceFromContext(context.Background()); ok {
		t.Fatal("empty context must not return a session workspace")
	}
	dir := t.TempDir()
	ctx := WithSessionWorkspace(context.Background(), SessionWorkspace{
		LibraryID: "lib-1",
		Name:      "teamwork",
		RootDir:   dir,
	})
	got, ok := SessionWorkspaceFromContext(ctx)
	if !ok {
		t.Fatal("expected session workspace from context")
	}
	if got.Name != "teamwork" || got.RootDir != filepath.Clean(dir) || got.LibraryID != "lib-1" {
		t.Fatalf("unexpected session workspace: %+v", got)
	}
}

func TestResolveSessionSubdir(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "games")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	gotRoot, err := ResolveSessionSubdir(root, "")
	if err != nil || gotRoot != filepath.Clean(root) {
		t.Fatalf("empty subdir = (%q, %v), want %q", gotRoot, err, root)
	}
	gotSub, err := ResolveSessionSubdir(root, "games")
	if err != nil || gotSub != filepath.Clean(sub) {
		t.Fatalf("valid subdir = (%q, %v), want %q", gotSub, err, sub)
	}
	if _, err := ResolveSessionSubdir(root, "../outside"); err == nil {
		t.Fatal("traversal subdir must be rejected")
	}
	if _, err := ResolveSessionSubdir(root, filepath.Join(t.TempDir(), "abs")); err == nil {
		t.Fatal("absolute subdir must be rejected")
	}
}
