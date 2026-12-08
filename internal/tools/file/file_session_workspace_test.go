package file

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"aranea-agents/internal/workspace"
)

func TestFileToolSet_SessionWorkspaceOverride(t *testing.T) {
	defaultDir := t.TempDir()
	boundDir := t.TempDir()

	raw, err := NewToolSet(WithBaseDir(defaultDir))
	if err != nil {
		t.Fatalf("NewToolSet: %v", err)
	}
	fts := raw.(*fileToolSet)

	ctx := workspace.WithSessionWorkspace(context.Background(), workspace.SessionWorkspace{
		LibraryID: "lib-teamwork",
		Name:      "teamwork",
		RootDir:   boundDir,
	})

	saveResp, err := fts.saveFile(ctx, &saveFileRequest{
		FileName:  "3d_snake.html",
		Contents:  "<!DOCTYPE html><title>Snake</title>",
		Overwrite: true,
	})
	if err != nil {
		t.Fatalf("saveFile: %v", err)
	}
	if saveResp.BaseDirectory != filepath.Clean(boundDir) {
		t.Fatalf("BaseDirectory = %q, want %q", saveResp.BaseDirectory, boundDir)
	}

	// File must be written into boundDir, NOT defaultDir.
	data, err := os.ReadFile(filepath.Join(boundDir, "3d_snake.html"))
	if err != nil {
		t.Fatalf("expected file in boundDir: %v", err)
	}
	if string(data) != "<!DOCTYPE html><title>Snake</title>" {
		t.Fatalf("unexpected file content: %q", string(data))
	}
	if _, err := os.Stat(filepath.Join(defaultDir, "3d_snake.html")); !os.IsNotExist(err) {
		t.Fatalf("file must not be written to defaultDir")
	}

	readResp, err := fts.readFile(ctx, &readFileRequest{FileName: "3d_snake.html"})
	if err != nil {
		t.Fatalf("readFile: %v", err)
	}
	if readResp.Contents != "<!DOCTYPE html><title>Snake</title>" {
		t.Fatalf("readFile content = %q", readResp.Contents)
	}
}
