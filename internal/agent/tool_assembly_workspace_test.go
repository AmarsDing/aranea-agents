package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aranea-agents/internal/biz"
	tooltrpc "aranea-agents/internal/tools/trpc"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/loggateway"
)

func TestResolveAgentFilesystemDir_IncludesWorkspaceID(t *testing.T) {
	base := t.TempDir()
	t.Setenv("ARANEA_WORKSPACE_ROOT", base)
	t.Setenv("WORKSPACE_ROOT", "")

	ctx := workspace.WithContext(context.Background(), "ws-tenant-a")
	ag := biz.Agent{ID: "a1", AgentKey: "coder"}
	deps := TRPCBuilderDeps{}
	deps.LG = loggateway.NewNoop()

	got, err := resolveAgentFilesystemDir(ctx, ag, deps, "")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	want := filepath.Join(base, "workspace", "ws-tenant-a", "coder")
	wantAbs, _ := filepath.Abs(want)
	gotAbs, _ := filepath.Abs(got)
	if gotAbs != wantAbs {
		t.Fatalf("got %q, want %q", gotAbs, wantAbs)
	}
	if st, err := os.Stat(got); err != nil || !st.IsDir() {
		t.Fatalf("safe root not created: %v", err)
	}
}

func TestResolveAgentFilesystemDir_DefaultWorkspaceWhenMissing(t *testing.T) {
	base := t.TempDir()
	t.Setenv("ARANEA_WORKSPACE_ROOT", base)
	t.Setenv("WORKSPACE_ROOT", "")

	ag := biz.Agent{ID: "a1", AgentKey: "bot"}
	deps := TRPCBuilderDeps{}
	deps.LG = loggateway.NewNoop()

	got, err := resolveAgentFilesystemDir(context.Background(), ag, deps, "")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	want := filepath.Join(base, "workspace", workspace.DefaultWorkspaceID, "bot")
	wantAbs, _ := filepath.Abs(want)
	gotAbs, _ := filepath.Abs(got)
	if gotAbs != wantAbs {
		t.Fatalf("got %q, want %q (default workspace)", gotAbs, wantAbs)
	}
}

func TestResolveAgentFilesystemDir_RejectsHostAbsOutsideRoot(t *testing.T) {
	base := t.TempDir()
	t.Setenv("ARANEA_WORKSPACE_ROOT", base)
	t.Setenv("WORKSPACE_ROOT", "")

	outside := t.TempDir() // host abs path outside tenant root
	ctx := workspace.WithContext(context.Background(), "ws-a")
	ag := biz.Agent{ID: "a1", AgentKey: "agent-x"}
	deps := TRPCBuilderDeps{}
	deps.LG = loggateway.NewNoop()

	got, err := resolveAgentFilesystemDir(ctx, ag, deps, outside)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	want := filepath.Join(base, "workspace", "ws-a", "agent-x")
	wantAbs, _ := filepath.Abs(want)
	gotAbs, _ := filepath.Abs(got)
	if gotAbs != wantAbs {
		t.Fatalf("expected fallback to safe root %q, got %q", wantAbs, gotAbs)
	}
	if strings.HasPrefix(gotAbs, filepath.Clean(outside)) {
		t.Fatalf("must not accept host path outside root: %q", gotAbs)
	}
}

func TestResolveAgentFilesystemDir_AcceptsPathUnderTenantRoot(t *testing.T) {
	base := t.TempDir()
	t.Setenv("ARANEA_WORKSPACE_ROOT", base)
	t.Setenv("WORKSPACE_ROOT", "")

	ctx := workspace.WithContext(context.Background(), "ws-b")
	ag := biz.Agent{ID: "a1", AgentKey: "writer"}
	deps := TRPCBuilderDeps{}
	deps.LG = loggateway.NewNoop()

	subdir := filepath.Join(base, "workspace", "ws-b", "custom-subdir")
	if err := os.MkdirAll(subdir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	got, err := resolveAgentFilesystemDir(ctx, ag, deps, subdir)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	gotAbs, _ := filepath.Abs(got)
	wantAbs, _ := filepath.Abs(subdir)
	// Windows TempDir may return 8.3 short paths; Abs forms can differ.
	gi, err1 := os.Stat(gotAbs)
	wi, err2 := os.Stat(wantAbs)
	if err1 != nil || err2 != nil || !os.SameFile(gi, wi) {
		t.Fatalf("got %q, want same path as %q (stat err %v / %v)", gotAbs, wantAbs, err1, err2)
	}
}

func TestContainPathUnderRoot_RejectsEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if _, err := containPathUnderRoot(outside, root); err == nil {
		t.Fatal("expected rejection for path outside root")
	}
}

func TestEnsureFilesystemWorkspaceDir_EmptyRejected(t *testing.T) {
	if err := ensureFilesystemWorkspaceDir(""); err == nil {
		t.Fatal("expected error for empty dir")
	}
	if err := ensureFilesystemWorkspaceDir("   "); err == nil {
		t.Fatal("expected error for whitespace dir")
	}
}

func TestApplyToolWorkspaceDirs_ClaudeCodeDirContained(t *testing.T) {
	base := t.TempDir()
	t.Setenv("ARANEA_WORKSPACE_ROOT", base)
	t.Setenv("WORKSPACE_ROOT", "")
	ctx := workspace.WithContext(context.Background(), "ws-claude")
	ag := biz.Agent{ID: "a1", AgentKey: "coder"}
	deps := TRPCBuilderDeps{}
	deps.LG = loggateway.NewNoop()
	outside := t.TempDir()
	cfg := &tooltrpc.ToolsetConfig{ClaudeCode: true, ClaudeCodeDir: outside}
	if err := applyToolWorkspaceDirs(ctx, ag, deps, cfg); err != nil {
		t.Fatalf("applyToolWorkspaceDirs: %v", err)
	}
	want := filepath.Join(base, "workspace", "ws-claude", "coder")
	if cfg.ClaudeCodeDir != want {
		t.Fatalf("ClaudeCodeDir = %q, want safe root %q", cfg.ClaudeCodeDir, want)
	}

	inside := filepath.Join(base, "workspace", "ws-claude", "shared")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg = &tooltrpc.ToolsetConfig{ClaudeCode: true, ClaudeCodeDir: inside}
	if err := applyToolWorkspaceDirs(ctx, ag, deps, cfg); err != nil {
		t.Fatalf("applyToolWorkspaceDirs inside: %v", err)
	}
	if cfg.ClaudeCodeDir != inside {
		t.Fatalf("ClaudeCodeDir = %q, want %q", cfg.ClaudeCodeDir, inside)
	}
}

func TestSharedProjectWorkspaceOverridesAllToolRoots(t *testing.T) {
	base := t.TempDir()
	t.Setenv("ARANEA_WORKSPACE_ROOT", base)
	t.Setenv("WORKSPACE_ROOT", "")
	ctx := workspace.WithContext(context.Background(), "ws-shared")
	projectRoot, err := workspace.DeriveProjectRoot(base, "ws-shared", "team-a", "session-a")
	if err != nil {
		t.Fatal(err)
	}
	ctx = workspace.WithProjectRoot(ctx, projectRoot)
	ag := biz.Agent{ID: "a1", AgentKey: "coder"}
	deps := TRPCBuilderDeps{}
	deps.LG = loggateway.NewNoop()
	cfg := &tooltrpc.ToolsetConfig{
		Filesystem: true, FilesystemDir: filepath.Join(base, "workspace", "ws-shared", "custom"),
		ShellExec: true, ShellExecDir: filepath.Join(base, "workspace", "ws-shared", "shell"),
		ClaudeCode: true, ClaudeCodeDir: filepath.Join(base, "workspace", "ws-shared", "claude"),
	}
	if err := applyToolWorkspaceDirs(ctx, ag, deps, cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.FilesystemDir != projectRoot || cfg.ShellExecDir != projectRoot || cfg.ClaudeCodeDir != projectRoot {
		t.Fatalf("tool roots not unified: %+v", cfg)
	}
	got, err := resolveAgentFilesystemDir(ctx, ag, deps, "")
	if err != nil {
		t.Fatal(err)
	}
	gi, _ := os.Stat(got)
	wi, _ := os.Stat(projectRoot)
	if gi == nil || wi == nil || !os.SameFile(gi, wi) {
		t.Fatalf("resolved root=%q, want %q", got, projectRoot)
	}
}

func TestSharedProjectWorkspaceRejectsInvalidContextRoot(t *testing.T) {
	base := t.TempDir()
	t.Setenv("ARANEA_WORKSPACE_ROOT", base)
	t.Setenv("WORKSPACE_ROOT", "")
	ctx := workspace.WithContext(context.Background(), "ws-shared")
	ctx = workspace.WithProjectRoot(ctx, t.TempDir())
	deps := TRPCBuilderDeps{}
	deps.LG = loggateway.NewNoop()
	if _, err := resolveAgentFilesystemDir(ctx, biz.Agent{AgentKey: "coder"}, deps, ""); err == nil {
		t.Fatal("expected invalid project root rejection")
	}
}

func TestContainPathUnderRoot_RejectsSymlinkParentForMissingFile(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	candidate := filepath.Join(root, "escape", "new.txt")
	if _, err := containPathUnderRoot(candidate, root); err == nil {
		t.Fatal("expected missing file under escaping symlink parent to be rejected")
	}
}
