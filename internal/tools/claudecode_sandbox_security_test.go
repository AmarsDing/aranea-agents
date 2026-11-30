package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
	trpcclaudecode "trpc.group/trpc-go/trpc-agent-go/tool/claudecode"
)

func TestWhitelistedBashToolRejectsArgumentIndirection(t *testing.T) {
	for _, command := range []string{"env id", "xargs id", "find . -exec id +"} {
		t.Run(command, func(t *testing.T) {
			called := false
			inner := &mockCallableTool{decl: &trpctool.Declaration{Name: "Bash"}, call: func(context.Context, []byte) (any, error) {
				called = true
				return "executed", nil
			}}
			name, _, _ := strings.Cut(command, " ")
			w := &whitelistedBashTool{inner: inner, allowList: []string{name}}
			args, _ := json.Marshal(map[string]string{"command": command})
			if _, err := w.Call(context.Background(), args); err == nil {
				t.Fatal("expected argument indirection to be rejected")
			}
			if called {
				t.Fatal("inner tool called for rejected command")
			}
		})
	}
}

func TestSandboxedToolSet_RealClaudeCodeBashName(t *testing.T) {
	base := t.TempDir()
	inner, err := trpcclaudecode.NewToolSet(trpcclaudecode.WithBaseDir(base))
	if err != nil {
		t.Fatalf("NewToolSet: %v", err)
	}
	t.Cleanup(func() { _ = inner.Close() })

	withoutShell := SandboxedToolSet(inner, ClaudeCodeSandboxConfig{BaseDir: base})
	for _, tool := range withoutShell.Tools(context.Background()) {
		if decl := tool.Declaration(); decl != nil && strings.EqualFold(decl.Name, "Bash") {
			t.Fatal("real Bash tool must be removed when allowlist is empty")
		}
	}

	wrapped := SandboxedToolSet(inner, ClaudeCodeSandboxConfig{BaseDir: base, CommandAllowList: []string{"pwd"}})
	var bash trpctool.CallableTool
	for _, tool := range wrapped.Tools(context.Background()) {
		if decl := tool.Declaration(); decl != nil && decl.Name == "Bash" {
			bash, _ = tool.(trpctool.CallableTool)
		}
	}
	if bash == nil {
		t.Fatal("real Bash tool was not wrapped")
	}
	args, _ := json.Marshal(map[string]any{"command": "pwd", "run_in_background": true})
	if _, err := bash.Call(context.Background(), args); err == nil {
		t.Fatal("real Bash background execution must be rejected")
	}
}

func TestSandboxedToolSet_ReadOnlyRealClaudeCodeRemovesBash(t *testing.T) {
	base := t.TempDir()
	inner, err := trpcclaudecode.NewToolSet(trpcclaudecode.WithBaseDir(base))
	if err != nil {
		t.Fatalf("NewToolSet: %v", err)
	}
	t.Cleanup(func() { _ = inner.Close() })
	wrapped := SandboxedToolSet(inner, ClaudeCodeSandboxConfig{BaseDir: base, ReadOnly: true, CommandAllowList: []string{"pwd"}})
	for _, tool := range wrapped.Tools(context.Background()) {
		if decl := tool.Declaration(); decl != nil && isClaudeWriteTool(decl.Name) {
			t.Fatalf("read-only wrapper retained write tool %q", decl.Name)
		}
	}
}

func TestGuardedNotebookEditRejectsNotebookPathSymlinkEscape(t *testing.T) {
	base := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "book.ipynb"), []byte(`{"cells":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(base, "escape")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	called := false
	inner := &mockCallableTool{decl: &trpctool.Declaration{Name: "NotebookEdit"}, call: func(context.Context, []byte) (any, error) {
		called = true
		return "edited", nil
	}}
	wrapped := &guardedClaudeFileTool{inner: inner, baseDir: base, pathKey: "notebook_path", toolName: "NotebookEdit"}
	args, _ := json.Marshal(map[string]string{
		"notebook_path": "escape/book.ipynb",
		"file_path":     "safe.ipynb",
		"new_source":    "x",
	})
	if _, err := wrapped.Call(context.Background(), args); err == nil {
		t.Fatal("expected notebook_path symlink escape to be rejected")
	}
	if called {
		t.Fatal("inner notebook tool called for escaping path")
	}
}

func TestClaudeFilePathKeyNotebookEdit(t *testing.T) {
	key, ok := claudeFilePathKey("NotebookEdit")
	if !ok || key != "notebook_path" {
		t.Fatalf("key=%q ok=%v, want notebook_path", key, ok)
	}
}

func TestGuardedClaudeFileTool_RejectsSymlinkEscape(t *testing.T) {
	base := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(base, "escape")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	inner, err := trpcclaudecode.NewToolSet(trpcclaudecode.WithBaseDir(base))
	if err != nil {
		t.Fatalf("NewToolSet: %v", err)
	}
	t.Cleanup(func() { _ = inner.Close() })
	wrapped := SandboxedToolSet(inner, ClaudeCodeSandboxConfig{BaseDir: base})
	for _, tool := range wrapped.Tools(context.Background()) {
		decl := tool.Declaration()
		if decl == nil || decl.Name != "Read" {
			continue
		}
		callable, ok := tool.(trpctool.CallableTool)
		if !ok {
			t.Fatal("Read tool is not callable")
		}
		args, _ := json.Marshal(map[string]string{"file_path": "escape/secret.txt"})
		if _, err := callable.Call(context.Background(), args); err == nil {
			t.Fatal("expected symlink escape to be rejected")
		}
		return
	}
	t.Fatal("Read tool not found")
}
