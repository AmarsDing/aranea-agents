package file

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCopyFile_CopiesWithoutOverwrite(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srcContent := "<!doctype html><html><body>Snake</body></html>"
	if err := os.WriteFile(filepath.Join(dir, "3d_snake.html"), []byte(srcContent), 0o600); err != nil {
		t.Fatal(err)
	}

	ts, err := NewToolSet(WithBaseDir(dir))
	if err != nil {
		t.Fatal(err)
	}
	ft := ts.(*fileToolSet)

	// 1. Copy to new destination succeeds.
	rsp, err := ft.copyFile(context.Background(), &copyFileRequest{
		SourceFile: "3d_snake.html",
		DestFile:   "3d_snake_v2.html",
	})
	if err != nil {
		t.Fatalf("copyFile err: %v", err)
	}
	if rsp.BytesCopied != int64(len(srcContent)) || rsp.FileName != "3d_snake_v2.html" {
		t.Fatalf("unexpected response: %+v", rsp)
	}
	got, err := os.ReadFile(filepath.Join(dir, "3d_snake_v2.html"))
	if err != nil || string(got) != srcContent {
		t.Fatalf("copied file mismatch: got=%q err=%v", string(got), err)
	}

	// 2. Copy to existing destination with overwrite=false fails safely.
	rsp2, err := ft.copyFile(context.Background(), &copyFileRequest{
		SourceFile: "3d_snake.html",
		DestFile:   "3d_snake_v2.html",
		Overwrite:  false,
	})
	if err == nil || !strings.Contains(rsp2.Message, "overwrite=false") {
		t.Fatalf("expected overwrite=false error, got rsp=%+v err=%v", rsp2, err)
	}
}
