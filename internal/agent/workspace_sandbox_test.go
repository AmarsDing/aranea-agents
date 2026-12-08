package agent

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/workspace"

	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

func sandboxAgent(profile, allowJSON string) biz.Agent {
	return biz.Agent{
		AgentKey: "coder",
		Settings: &biz.AgentRuntimeSettings{
			ToolsEnabled:   true,
			ToolsProfile:   profile,
			ToolsAllowJSON: allowJSON,
		},
	}
}

func TestWorkspaceSandbox_ReadOnlyBlocksWrite(t *testing.T) {
	hook := newWorkspaceSandboxBeforeHook(sandboxAgent("read_only", ""), TRPCBuilderDeps{})
	res, err := hook.HandleBeforeTool(context.Background(), &trpctool.BeforeToolArgs{
		ToolName:  "save_file",
		Arguments: []byte(`{"path":"notes.md","content":"x"}`),
	})
	if err != nil {
		t.Fatalf("hook err: %v", err)
	}
	msg, _ := res.CustomResult.(string)
	if !strings.Contains(msg, "read-only") {
		t.Fatalf("CustomResult = %q, want read-only reason", res.CustomResult)
	}
}

func TestWorkspaceSandbox_ReadOnlyAllowsRead(t *testing.T) {
	base := t.TempDir()
	t.Setenv("ARANEA_WORKSPACE_ROOT", base)
	hook := newWorkspaceSandboxBeforeHook(sandboxAgent("read_only", ""), TRPCBuilderDeps{})
	res, err := hook.HandleBeforeTool(context.Background(), &trpctool.BeforeToolArgs{
		ToolName:  "read_file",
		Arguments: []byte(`{"path":"notes.md"}`),
	})
	if err != nil {
		t.Fatalf("hook err: %v", err)
	}
	if res != nil && res.CustomResult != nil {
		t.Fatalf("read must pass, got CustomResult=%v", res.CustomResult)
	}
}

func TestWorkspaceSandbox_WriteOutsideRootRejected(t *testing.T) {
	base := t.TempDir()
	t.Setenv("ARANEA_WORKSPACE_ROOT", base)
	outside := filepath.Join(t.TempDir(), "escape.txt")
	hook := newWorkspaceSandboxBeforeHook(sandboxAgent("research", `["save_file"]`), TRPCBuilderDeps{})
	args, _ := json.Marshal(map[string]any{"path": outside, "content": "x"})
	res, err := hook.HandleBeforeTool(context.Background(), &trpctool.BeforeToolArgs{
		ToolName:  "save_file",
		Arguments: args,
	})
	if err != nil {
		t.Fatalf("hook err: %v", err)
	}
	msg, _ := res.CustomResult.(string)
	if !strings.Contains(msg, "outside workspace") {
		t.Fatalf("CustomResult = %q, want outside-workspace reason", res.CustomResult)
	}
}

func TestWorkspaceSandbox_WriteInsideRootAllowed(t *testing.T) {
	base := t.TempDir()
	t.Setenv("ARANEA_WORKSPACE_ROOT", base)
	hook := newWorkspaceSandboxBeforeHook(sandboxAgent("research", `["save_file"]`), TRPCBuilderDeps{})
	res, err := hook.HandleBeforeTool(context.Background(), &trpctool.BeforeToolArgs{
		ToolName:  "save_file",
		Arguments: []byte(`{"path":"notes.md","content":"x"}`),
	})
	if err != nil {
		t.Fatalf("hook err: %v", err)
	}
	if res != nil && res.CustomResult != nil {
		t.Fatalf("in-root write must pass, got CustomResult=%v", res.CustomResult)
	}
}

func TestWorkspaceSandbox_ShellBlockedInReadOnly(t *testing.T) {
	hook := newWorkspaceSandboxBeforeHook(sandboxAgent("read_only", ""), TRPCBuilderDeps{})
	res, err := hook.HandleBeforeTool(context.Background(), &trpctool.BeforeToolArgs{
		ToolName:  "shell_exec",
		Arguments: []byte(`{"command":"echo hi"}`),
	})
	if err != nil {
		t.Fatalf("hook err: %v", err)
	}
	msg, _ := res.CustomResult.(string)
	if !strings.Contains(msg, "read-only") {
		t.Fatalf("CustomResult = %q", res.CustomResult)
	}
}

func TestExtractSandboxPath(t *testing.T) {
	t.Parallel()
	if got := extractSandboxPath([]byte(`{"path":" a.md "}`)); got != "a.md" {
		t.Fatalf("path = %q", got)
	}
	if got := extractSandboxPath([]byte(`{"cwd":"C:\\tmp"}`)); !strings.Contains(got, "tmp") {
		t.Fatalf("cwd = %q", got)
	}
	if got := extractSandboxPath([]byte(`{"target":"weixin"}`)); got != "" {
		t.Fatalf("target must not be treated as a filesystem path, got %q", got)
	}
	// Whitespace-only shell command must not panic on fields[1:].
	if got := extractSandboxPaths([]byte(`{"command":"   "}`), "shell_exec"); len(got) != 0 {
		t.Fatalf("whitespace command should yield no paths, got %v", got)
	}
}

func TestWorkspaceSandbox_ClaudeCodeToolsRecognized(t *testing.T) {
	for _, name := range []string{"Bash", "Write", "Edit", "NotebookEdit"} {
		hook := newWorkspaceSandboxBeforeHook(sandboxAgent("read_only", ""), TRPCBuilderDeps{})
		res, err := hook.HandleBeforeTool(context.Background(), &trpctool.BeforeToolArgs{
			ToolName:  name,
			Arguments: []byte(`{"file_path":"notes.md","command":"pwd"}`),
		})
		if err != nil {
			t.Fatalf("%s hook err: %v", name, err)
		}
		msg, _ := res.CustomResult.(string)
		if !strings.Contains(msg, "read-only") {
			t.Fatalf("%s CustomResult = %q, want read-only reason", name, res.CustomResult)
		}
	}
}

func TestWorkspaceSandbox_ClaudeCodeFilePathOutsideRejected(t *testing.T) {
	base := t.TempDir()
	t.Setenv("ARANEA_WORKSPACE_ROOT", base)
	outside := filepath.Join(t.TempDir(), "escape.md")
	args, _ := json.Marshal(map[string]string{"file_path": outside, "content": "x"})
	hook := newWorkspaceSandboxBeforeHook(sandboxAgent("coding", ""), TRPCBuilderDeps{})
	res, err := hook.HandleBeforeTool(context.Background(), &trpctool.BeforeToolArgs{ToolName: "Write", Arguments: args})
	if err != nil {
		t.Fatalf("hook err: %v", err)
	}
	msg, _ := res.CustomResult.(string)
	if !strings.Contains(msg, "outside workspace") {
		t.Fatalf("CustomResult = %q, want outside-workspace reason", res.CustomResult)
	}
}

func TestWorkspaceSandbox_BashOutsidePathRejected(t *testing.T) {
	base := t.TempDir()
	t.Setenv("ARANEA_WORKSPACE_ROOT", base)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	args, _ := json.Marshal(map[string]string{"command": "cat " + outside})
	hook := newWorkspaceSandboxBeforeHook(sandboxAgent("coding", ""), TRPCBuilderDeps{})
	res, err := hook.HandleBeforeTool(context.Background(), &trpctool.BeforeToolArgs{ToolName: "Bash", Arguments: args})
	if err != nil {
		t.Fatalf("hook err: %v", err)
	}
	msg, _ := res.CustomResult.(string)
	if !strings.Contains(msg, "outside workspace") {
		t.Fatalf("CustomResult = %q, want outside-workspace reason", res.CustomResult)
	}
}

func TestWorkspaceSandbox_UsesSharedProjectRoot(t *testing.T) {
	base := t.TempDir()
	t.Setenv("ARANEA_WORKSPACE_ROOT", base)
	root, err := workspace.DeriveProjectRoot(base, "ws-shared", "team-a", "session-a")
	if err != nil {
		t.Fatal(err)
	}
	ctx := workspace.WithContext(context.Background(), "ws-shared")
	ctx = workspace.WithProjectRoot(ctx, root)
	hook := newWorkspaceSandboxBeforeHook(sandboxAgent("coding", ""), TRPCBuilderDeps{})
	res, err := hook.HandleBeforeTool(ctx, &trpctool.BeforeToolArgs{
		ToolName: "Write", Arguments: []byte(`{"file_path":"shared.md","content":"x"}`),
	})
	if err != nil || res != nil && res.CustomResult != nil {
		t.Fatalf("shared-root write rejected: res=%+v err=%v", res, err)
	}
	outside := filepath.Join(base, "workspace", "ws-shared", "coder", "escape.md")
	args, _ := json.Marshal(map[string]string{"file_path": outside, "content": "x"})
	res, err = hook.HandleBeforeTool(ctx, &trpctool.BeforeToolArgs{ToolName: "Write", Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	msg, _ := res.CustomResult.(string)
	if !strings.Contains(msg, "outside workspace") {
		t.Fatalf("CustomResult=%q", res.CustomResult)
	}
}

func TestWorkspaceSandbox_NotebookPathOutsideRejected(t *testing.T) {
	base := t.TempDir()
	t.Setenv("ARANEA_WORKSPACE_ROOT", base)
	outside := filepath.Join(t.TempDir(), "escape.ipynb")
	args, _ := json.Marshal(map[string]string{"notebook_path": outside, "new_source": "x"})
	hook := newWorkspaceSandboxBeforeHook(sandboxAgent("coding", ""), TRPCBuilderDeps{})
	res, err := hook.HandleBeforeTool(context.Background(), &trpctool.BeforeToolArgs{ToolName: "NotebookEdit", Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	msg, _ := res.CustomResult.(string)
	if !strings.Contains(msg, "outside workspace") {
		t.Fatalf("CustomResult=%q, want outside workspace", msg)
	}
}

func TestWorkspaceSandbox_HostexecWorkdirOutsideRejected(t *testing.T) {
	base := t.TempDir()
	t.Setenv("ARANEA_WORKSPACE_ROOT", base)
	outside := t.TempDir()
	args, _ := json.Marshal(map[string]string{"command": "pwd", "workdir": outside})
	hook := newWorkspaceSandboxBeforeHook(sandboxAgent("coding", ""), TRPCBuilderDeps{})
	res, err := hook.HandleBeforeTool(context.Background(), &trpctool.BeforeToolArgs{ToolName: "hostexec_exec_command", Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	msg, _ := res.CustomResult.(string)
	if !strings.Contains(msg, "outside workspace") {
		t.Fatalf("CustomResult=%q, want outside workspace", msg)
	}
}

func TestWorkspaceSandbox_SharedWorkspaceRejectsHostShell(t *testing.T) {
	base := t.TempDir()
	t.Setenv("ARANEA_WORKSPACE_ROOT", base)
	root, err := workspace.DeriveProjectRoot(base, "ws-shared", "team-a", "session-a")
	if err != nil {
		t.Fatal(err)
	}
	ctx := workspace.WithProjectRoot(workspace.WithContext(context.Background(), "ws-shared"), root)
	for _, name := range []string{
		"Bash", "shell", "shell_exec", "exec_command", "hostexec_exec_command",
		"hostexec_write_stdin", "hostexec_kill_session",
	} {
		hook := newWorkspaceSandboxBeforeHook(sandboxAgent("coding", ""), TRPCBuilderDeps{})
		res, err := hook.HandleBeforeTool(ctx, &trpctool.BeforeToolArgs{
			ToolName: name, Arguments: []byte(`{"command":"pwd","cwd":"."}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		msg, _ := res.CustomResult.(string)
		if !strings.Contains(msg, "host shell") {
			t.Fatalf("%s CustomResult=%q, want host shell rejection", name, msg)
		}
	}
}

func TestWorkspaceSandboxHookPriority(t *testing.T) {
	t.Parallel()
	hook := newWorkspaceSandboxBeforeHook(sandboxAgent("read_only", ""), TRPCBuilderDeps{})
	if hook.Priority() != workspaceSandboxHookPriority {
		t.Fatalf("priority = %d, want %d", hook.Priority(), workspaceSandboxHookPriority)
	}
	if workspaceSandboxHookPriority >= 10 {
		t.Fatal("sandbox must run before tool confirmation (priority 10)")
	}
}
