package fleet

import (
	"context"
	"testing"
)

func TestGitDiff_NonGitDirectoryReturnsEmpty(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	res, err := gitDiff(context.Background(), dir, "HEAD")
	if err != nil {
		t.Fatalf("gitDiff on non-git dir returned error: %v", err)
	}
	if len(res.Files) != 0 || res.Additions != 0 || res.Deletions != 0 {
		t.Fatalf("expected empty DiffResult for non-git dir, got %+v", res)
	}
}
