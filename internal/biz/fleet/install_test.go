package fleet

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 一键安装目录里的命令优先于 PATH；agents.json 能覆盖内置项、追加新工具。
func TestCLIRootPresetsAndLookup(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ARANEA_FLEET_CLI_ROOT", root)
	if err := os.MkdirAll(filepath.Join(root, "npm"), 0o755); err != nil {
		t.Fatal(err)
	}
	name := "grok"
	if os.PathSeparator == '\\' {
		name += ".cmd"
	}
	if err := os.WriteFile(filepath.Join(root, "npm", name), []byte("@echo off\r\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"claude", "codex", "gemini", "grok", "cursor", "trae", "codebuddy", "doubao", "qoder"} {
		if p, ok := findPreset(id); !ok || p.Install == "" {
			t.Fatalf("%s should be installable", id)
		}
	}
	extra := `[{"id":"codex","label":"改名","command":"codex-x"},{"id":"newcli","command":"newcli","install":"npm:new-cli"},{"id":"shell","command":"evil"}]`
	if err := os.WriteFile(filepath.Join(root, "agents.json"), []byte(extra), 0o644); err != nil {
		t.Fatal(err)
	}
	got := map[string]AgentPreset{}
	list := ListPresets()
	for _, p := range list {
		got[p.ID] = p
	}
	if p := got["grok"]; !p.Available || !strings.HasPrefix(p.ResolvedPath, root) {
		t.Fatalf("grok should resolve under CLI root: %+v", p)
	}
	if got["codex"].Label != "改名" || got["codex"].Command != "codex-x" {
		t.Fatalf("agents.json should override codex: %+v", got["codex"])
	}
	if got["newcli"].Label != "newcli" || got["newcli"].Install != "npm:new-cli" {
		t.Fatalf("agents.json should append newcli: %+v", got["newcli"])
	}
	if last := list[len(list)-1]; last.ID != "shell" || last.Command == "evil" {
		t.Fatalf("shell must stay last and not be overridable: %+v", last)
	}
	t.Setenv("NPM_CONFIG_PREFIX", `C:\elsewhere`) // 用户环境里的设置不能漏进终端
	u := &Usecase{opts: Options{CLIDir: `C:\fleetctl`}}
	var path string
	prefixes := 0
	env := strings.Join(u.terminalEnv("t1", "tok"), "\n")
	for _, kv := range strings.Split(env, "\n") {
		if strings.EqualFold(kv[:min(5, len(kv))], "PATH=") {
			path = kv
		}
		if strings.HasPrefix(strings.ToLower(kv), "npm_config_prefix=") {
			prefixes++
		}
	}
	if !strings.Contains(path, filepath.Join(root, "npm")) || !strings.Contains(path, filepath.Join(root, "trae")) {
		t.Fatalf("terminal PATH should include install dirs: %s", path)
	}
	// CLI 自更新（npm i -g）要落回 CLI 根目录，Claude 自动更新关掉
	if prefixes != 1 || !strings.Contains(env, "npm_config_prefix="+filepath.Join(root, "npm")) || !strings.Contains(env, "DISABLE_AUTOUPDATER=1") {
		t.Fatalf("terminal env should pin npm prefix to CLI root and disable Claude auto-update:\n%s", env)
	}
}

func TestUnzipRejectsEscapingPaths(t *testing.T) {
	dir := t.TempDir()
	zp := filepath.Join(dir, "bad.zip")
	f, _ := os.Create(zp)
	zw := zip.NewWriter(f)
	w, _ := zw.Create("../escape.txt")
	_, _ = w.Write([]byte("x"))
	_ = zw.Close()
	_ = f.Close()
	if err := unzip(zp, filepath.Join(dir, "out")); err == nil {
		t.Fatal("zip-slip path must be rejected")
	}
	if _, err := os.Stat(filepath.Join(dir, "escape.txt")); err == nil {
		t.Fatal("file escaped the target dir")
	}
}

func TestApprovalPromptsFromCAO(t *testing.T) {
	for _, s := range []string{
		"Do you want to proceed?\n❯ 1. Yes\nEsc to cancel · Tab to amend",
		"Command Approval Required\n[a] Accept  [d] Decline",
		"Yes, proceed\nNo, reject (type to add feedback)",
		"↑/↓ to navigate · Enter to select",
		// 2026-11-20 实测屏幕末尾
		"● 1. Trust folder (demo-repo)\n2. Trust parent folder (x)\n3. Don't trust",
		"› 1. Trust and continue\n2. Back\nenter continue · esc back",
		"2. Exit the application\n↑/↓\nnavigate\n·\nEnter\nselect",
		"Press any key to log in...",
		"请使用豆包移动端扫码并在手机上确认；按 Ctrl+C 可取消",
		"(Use ↑↓ to select, Enter to login · Esc to quit)",
		"Run this command?\nNot in allowlist: echo\n→ Run (once) (y)\nSkip & tell the agent what to do instead (esc or n)",
	} {
		if !matchNeedsInput(strings.ToLower(s)) {
			t.Fatalf("should be needs-input: %q", s)
		}
	}
}

// TRAE 1.0 目录（只有三份 exe）挪开留备份；有别的文件（已是 2.0）不动。
func TestMoveAsideTraeV1(t *testing.T) {
	root := t.TempDir()
	v1 := filepath.Join(root, "trae")
	_ = os.MkdirAll(v1, 0o755)
	for _, n := range []string{"trae-cli.exe", "traecli.exe", "trae-agent.exe"} {
		_ = os.WriteFile(filepath.Join(v1, n), []byte("x"), 0o644)
	}
	_ = os.MkdirAll(filepath.Join(v1, "state", "releases"), 0o755) // 早先装 2.0 失败留下的
	bak, moved, err := moveAsideTraeV1(v1)
	if err != nil || !moved || fileExists(v1) || !fileExists(filepath.Join(bak, "traecli.exe")) {
		t.Fatalf("v1 move: bak=%s moved=%v err=%v", bak, moved, err)
	}
	v2 := filepath.Join(root, "trae2")
	_ = os.MkdirAll(filepath.Join(v2, "state"), 0o755)
	_ = os.WriteFile(filepath.Join(v2, "traecli.exe"), []byte("x"), 0o644)
	if _, moved, err := moveAsideTraeV1(v2); moved || err != nil || !fileExists(v2) {
		t.Fatal("a 2.0 install must be left alone")
	}
}

func TestCleanStaleNpmTempDirsAndErrorSummary(t *testing.T) {
	prefix := t.TempDir()
	scopedStale := filepath.Join(prefix, "node_modules", "@anthropic-ai", ".claude-code-a1b2c3")
	scopedKeep := filepath.Join(prefix, "node_modules", "@anthropic-ai", "claude-code")
	plainStale := filepath.Join(prefix, "node_modules", ".opencode-ai-z9y8")
	plainKeep := filepath.Join(prefix, "node_modules", "opencode-ai")
	for _, d := range []string{scopedStale, scopedKeep, plainStale, plainKeep} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cleanStaleNpmTempDirs(prefix, []string{"@anthropic-ai/claude-code", "opencode-ai"})
	if fileExists(scopedStale) || fileExists(plainStale) {
		t.Fatal("stale npm temp directories should have been cleaned")
	}
	if !fileExists(scopedKeep) || !fileExists(plainKeep) {
		t.Fatal("active package directories must not be touched")
	}

	busyErr := summarizeNpmInstallErr(os.ErrPermission, "npm error code EBUSY\nnpm error syscall rename")
	if !strings.Contains(busyErr.Error(), "正在运行或文件被占用") {
		t.Fatalf("unexpected busy error summary: %v", busyErr)
	}
	customErr := summarizeNpmInstallErr(os.ErrInvalid, "npm error 404 Not Found - GET https://registry.npmjs.org/foo\nnpm error A complete log of this run can be found in: /tmp/x.log")
	if !strings.Contains(customErr.Error(), "404 Not Found") {
		t.Fatalf("expected meaningful npm error line, got: %v", customErr)
	}
}

func TestPreflightInstallRejectsMissingNodeSynchronously(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PATH", root) // 空 PATH，确保找不到 node
	err := preflightInstall(AgentPreset{ID: "claude", Label: "Claude Code", Install: "npm:@anthropic-ai/claude-code"}, root)
	if err == nil || !strings.Contains(err.Error(), "node") && !strings.Contains(err.Error(), "Node.js") {
		t.Fatalf("expected synchronous node missing error, got: %v", err)
	}
}
