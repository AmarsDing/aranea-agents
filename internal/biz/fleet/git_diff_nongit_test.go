package fleet

import (
	"context"
	"os"
	"path/filepath"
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

// 大仓库下的文档子目录（如 E:\gamework\Docs）虽然位于父级 Git 工作树内，但自身不是仓库根目录：
// isGitRepo 应返回 false，PrepareCodingCheckout 应直接使用该子目录（返回空 Workspace）而不去检出整个母仓。
func TestPrepareCodingCheckout_GitSubdirectoryUsesDirectDir(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repoRoot := gitInit(t)
	subDir := filepath.Join(repoRoot, "Docs")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if !isGitRepo(ctx, repoRoot) {
		t.Fatalf("expected repoRoot %q to be recognized as git repo root", repoRoot)
	}
	if isGitRepo(ctx, subDir) {
		t.Fatalf("expected subdirectory %q NOT to be treated as standalone git repo root", subDir)
	}
	u := newTestUsecase(t, t.TempDir())
	ws, err := u.PrepareCodingCheckout(ctx, "task-subdir", "proj-docs", subDir)
	if err != nil {
		t.Fatalf("PrepareCodingCheckout on git subdirectory failed: %v", err)
	}
	if ws.ID != "" {
		t.Fatalf("expected empty Workspace (direct directory mode) for git subdirectory, got %+v", ws)
	}
}
