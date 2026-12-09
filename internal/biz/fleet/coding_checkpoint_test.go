package fleet

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

// 检查点存下工作树的全部内容（含未暂存、未跟踪），不动分支、HEAD 和真实暂存区；
// 从检查点接着做的新任务拿到当时的内容，基线沿用原工作树；删除工作树和分支后检查点引用一起清掉。
func TestCodingCheckpointsAndContinueFrom(t *testing.T) {
	ctx := context.Background()
	main := gitInit(t)
	u := newTestUsecase(t, main)
	src, err := u.PrepareCodingCheckout(ctx, "task-a", "p1", main)
	if err != nil || src.ID == "" {
		t.Fatalf("prepare: %+v %v", src, err)
	}
	headBefore, _ := runGit(ctx, src.Path, "rev-parse", "HEAD")

	cp1, err := u.CheckpointCodingTask(ctx, "task-a", "run_start", "把 A 改成 2")
	if err != nil || cp1.Seq != 1 || cp1.SHA == "" {
		t.Fatalf("checkpoint 1: %+v %v", cp1, err)
	}
	if err := os.WriteFile(filepath.Join(src.Path, "app.go"), []byte("package app\n\nfunc A() int { return 2 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src.Path, "notes.md"), []byte("untracked work\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, src.Path, "add", "notes.md"); err != nil { // 一个暂存、一个未暂存
		t.Fatal(err)
	}
	stagedBefore, _ := runGit(ctx, src.Path, "diff", "--cached", "--name-only")
	cp2, err := u.CheckpointCodingTask(ctx, "task-a", "run_end", "改好了")
	if err != nil || cp2.Seq != 2 {
		t.Fatalf("checkpoint 2: %+v %v", cp2, err)
	}
	headAfter, _ := runGit(ctx, src.Path, "rev-parse", "HEAD")
	stagedAfter, _ := runGit(ctx, src.Path, "diff", "--cached", "--name-only")
	if headBefore != headAfter || stagedBefore != stagedAfter || currentBranch(ctx, src.Path) != src.Branch {
		t.Fatalf("checkpoint touched HEAD / index / branch: %q→%q, %q→%q", headBefore, headAfter, stagedBefore, stagedAfter)
	}

	items, err := u.ListCodingCheckpoints(ctx, "task-a")
	if err != nil || len(items) != 2 {
		t.Fatalf("list: %+v %v", items, err)
	}
	if items[0].Kind != "run_start" || items[0].Label != "把 A 改成 2" || items[1].Kind != "run_end" {
		t.Fatalf("checkpoint metadata: %+v", items)
	}
	if items[1].FilesChanged != 2 || items[1].Insertions < 2 {
		t.Fatalf("run_end diffstat = %+v, want 2 files", items[1])
	}

	if _, err := u.ResolveCodingCheckpoint(ctx, "task-a", "refs/heads/main"); err == nil {
		t.Fatal("foreign ref accepted as checkpoint")
	}
	sha2, err := u.ResolveCodingCheckpoint(ctx, "task-a", items[1].Ref)
	if err != nil || sha2 != cp2.SHA {
		t.Fatalf("resolve: %q %v", sha2, err)
	}

	// 接着做：新任务从 run_end 快照起步，内容含未提交改动；原任务不动
	if err := u.FinishCodingCheckout(ctx, "task-a"); err != nil {
		t.Fatal(err)
	}
	cont, err := u.PrepareCodingCheckoutFrom(ctx, "task-b", "p1", main, CodingLineage{FromTaskID: "task-a", Kind: "handoff", CommitSHA: sha2})
	if err != nil {
		t.Fatalf("continue from: %v", err)
	}
	if cont.Path == src.Path || cont.BaseSHA != src.BaseSHA || cont.ParentID != src.ID {
		t.Fatalf("continued checkout binding: %+v (src %+v)", cont, src)
	}
	if got := readFile(t, filepath.Join(cont.Path, "app.go")); !strings.Contains(got, "return 2") {
		t.Fatalf("continued app.go = %q", got)
	}
	// Windows 上 core.autocrlf 会在检出时改换行，只比内容
	if got := strings.ReplaceAll(readFile(t, filepath.Join(cont.Path, "notes.md")), "\r\n", "\n"); got != "untracked work\n" {
		t.Fatalf("continued notes.md = %q", got)
	}
	lin, ok, err := u.CodingLineageOf(ctx, "task-b")
	if err != nil || !ok || lin.FromTaskID != "task-a" || lin.Kind != "handoff" {
		t.Fatalf("lineage: %+v %v %v", lin, ok, err)
	}
	again, err := u.PrepareCodingCheckoutFrom(ctx, "task-b", "p1", main, CodingLineage{FromTaskID: "task-a", Kind: "handoff", CommitSHA: cp1.SHA})
	if err != nil || again.Path != cont.Path {
		t.Fatalf("continue replay: %+v %v", again, err)
	}

	// 从这里重来：从 run_start 快照起步，回到改之前
	redo, err := u.PrepareCodingCheckoutFrom(ctx, "task-c", "p1", main, CodingLineage{FromTaskID: "task-a", Kind: "redo", CommitSHA: cp1.SHA})
	if err != nil {
		t.Fatalf("redo: %v", err)
	}
	if got := readFile(t, filepath.Join(redo.Path, "app.go")); !strings.Contains(got, "return 1") {
		t.Fatalf("redo app.go = %q", got)
	}
	if _, err := os.Stat(filepath.Join(redo.Path, "notes.md")); !os.IsNotExist(err) {
		t.Fatalf("redo should not have later files: %v", err)
	}
	// 快照里没有未提交改动时从父提交起步，新分支不多一个空提交
	if parent, _ := runGit(ctx, main, "rev-parse", cp1.SHA+"^"); strings.TrimSpace(parent) != strings.TrimSpace(mustGit(t, redo.Path, "rev-parse", "HEAD")) {
		t.Fatalf("redo did not start from the parent of an empty snapshot")
	}

	// 来源不属于同一项目 / 没有隔离工作树时拒绝
	if _, err := u.PrepareCodingCheckoutFrom(ctx, "task-d", "p1", main, CodingLineage{FromTaskID: "missing", CommitSHA: cp1.SHA}); err == nil {
		t.Fatal("continued from a task without checkout")
	}

	// 原工作树清干净后删除：检查点引用随分支一起清掉
	if _, err := runGit(ctx, src.Path, "add", "-A"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, src.Path, "commit", "-q", "-m", "work"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := u.DeleteWorkspace(ctx, src.ID, true); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if left, _ := runGit(ctx, main, "for-each-ref", checkpointPrefix(src.ID)); strings.TrimSpace(left) != "" {
		t.Fatalf("checkpoint refs left after delete: %q", left)
	}
}

func mustGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := runGit(context.Background(), dir, args...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return out
}

// 没有隔离工作树（非 Git 项目 / 旧任务）的任务：检查点什么也不做、列表为空；快照返回 ok=false。
func TestCodingCheckpointWithoutWorktree(t *testing.T) {
	ctx := context.Background()
	main := gitInit(t)
	u := newTestUsecase(t, main)
	if cp, err := u.CheckpointCodingTask(ctx, "legacy", "run_start", "x"); err != nil || cp.SHA != "" {
		t.Fatalf("checkpoint without worktree: %+v %v", cp, err)
	}
	if items, err := u.ListCodingCheckpoints(ctx, "legacy"); err != nil || len(items) != 0 {
		t.Fatalf("list without worktree: %+v %v", items, err)
	}
	if _, ok, err := u.SnapshotCodingTask(ctx, "legacy", "continue_from", "x"); err != nil || ok {
		t.Fatalf("snapshot without worktree: ok=%v err=%v", ok, err)
	}
	if _, err := u.PrepareCodingCheckout(ctx, "running", "p1", main); err != nil {
		t.Fatal(err)
	}
	if _, _, err := u.SnapshotCodingTask(ctx, "running", "continue_from", "x"); err == nil {
		t.Fatal("snapshot of a running task allowed")
	}
}

func TestParseShortstat(t *testing.T) {
	f, i, d := parseShortstat(" 3 files changed, 10 insertions(+), 2 deletions(-)\n")
	if f != 3 || i != 10 || d != 2 {
		t.Fatalf("got %d %d %d", f, i, d)
	}
	if f, i, d := parseShortstat(" 1 file changed, 1 deletion(-)"); f != 1 || i != 0 || d != 1 {
		t.Fatalf("got %d %d %d", f, i, d)
	}
}

// ---------- 状态钩子 ----------

func TestClaudeHookArgsMergesNativeMemorySettings(t *testing.T) {
	dir := t.TempDir()
	args, _ := NativeMemoryIsolation("claude", []string{"--model", "opus"}, nil)
	out, err := claudeHookArgs(args, "C:/cli/fleetctl.exe", dir)
	if err != nil {
		t.Fatal(err)
	}
	idx := -1
	for i, a := range out {
		if a == "--settings" {
			idx = i
		}
	}
	if idx < 0 || strings.Contains(out[idx+1], "{") || strings.Contains(strings.Join(out, " "), `"`) {
		t.Fatalf("settings must be passed as a file path without quotes: %q", out)
	}
	var settings map[string]any
	if err := json.Unmarshal([]byte(readFile(t, out[idx+1])), &settings); err != nil {
		t.Fatal(err)
	}
	if settings["autoMemoryEnabled"] != false {
		t.Fatalf("native memory setting lost: %v", settings)
	}
	hooks, _ := settings["hooks"].(map[string]any)
	for _, ev := range []string{"UserPromptSubmit", "PostToolUse", "Notification", "Stop"} {
		raw, _ := json.Marshal(hooks[ev])
		if !strings.Contains(string(raw), `hook-status --source claude --stdin`) || !strings.Contains(string(raw), "C:/cli/fleetctl.exe") {
			t.Fatalf("hook %s = %s", ev, raw)
		}
	}
	// 用户自己的设置文件不替换
	user := []string{"--settings", `C:\me\settings.json`}
	if got, _ := claudeHookArgs(user, "C:/cli/fleetctl.exe", dir); strings.Join(got, " ") != strings.Join(user, " ") {
		t.Fatalf("user settings file replaced: %q", got)
	}
	// 没有 --settings 时追加
	if got, _ := claudeHookArgs(nil, "C:/cli/fleetctl.exe", dir); len(got) != 2 || got[0] != "--settings" {
		t.Fatalf("append settings: %q", got)
	}
}

func TestCodexHookArgs(t *testing.T) {
	got := codexHookArgs([]string{"-m", "gpt"}, "C:/cli/fleetctl.exe")
	want := "notify=['C:/cli/fleetctl.exe','hook-status','--source','codex','--payload']"
	if len(got) != 4 || got[2] != "-c" || got[3] != want {
		t.Fatalf("codex hook args = %q", got)
	}
	if strings.Contains(got[3], `"`) {
		t.Fatal("codex notify must not contain double quotes")
	}
	mine := []string{"-c", "notify=['my-notifier']"}
	if again := codexHookArgs(mine, "C:/cli/fleetctl.exe"); len(again) != 2 {
		t.Fatalf("user notify overridden: %q", again)
	}
}

func TestMapAgentHookPayload(t *testing.T) {
	cases := []struct {
		source, payload, status string
		ok                      bool
	}{
		{"claude", `{"hook_event_name":"UserPromptSubmit"}`, StatusWorking, true},
		{"claude", `{"hook_event_name":"PostToolUse","tool_name":"Edit"}`, StatusWorking, true},
		{"claude", `{"hook_event_name":"Stop"}`, StatusDone, true},
		{"claude", `{"hook_event_name":"Notification","notification_type":"permission_prompt","message":"Claude needs your permission to use Bash"}`, StatusNeedsInput, true},
		{"claude", `{"hook_event_name":"Notification","notification_type":"idle_prompt","message":"Claude is waiting for your input"}`, "", false},
		{"claude", `{"hook_event_name":"Notification","message":"Claude needs your permission to use Write"}`, StatusNeedsInput, true},
		{"claude", `{"hook_event_name":"SessionStart"}`, "", false},
		{"codex", `{"type":"agent-turn-complete","last-assistant-message":"done"}`, StatusDone, true},
		{"codex", `not json`, "", false},
		{"gemini", `{"type":"agent-turn-complete"}`, "", false},
	}
	for _, c := range cases {
		status, _, ok := MapAgentHookPayload(c.source, c.payload)
		if status != c.status || ok != c.ok {
			t.Errorf("%s %s → %q %v, want %q %v", c.source, c.payload, status, ok, c.status, c.ok)
		}
	}
}

func TestPresetIDForCodingCommand(t *testing.T) {
	cases := map[string]string{
		"fleet:codex":       "codex",
		"claude-agent-acp":  "claude",
		`D:\CLI\codex.cmd`:  "codex",
		"gemini":            "gemini",
		"unknown-acp-agent": "",
	}
	for cmd, want := range cases {
		if got := PresetIDForCodingCommand(cmd); got != want {
			t.Errorf("%s → %q, want %q", cmd, got, want)
		}
	}
}

type fakeDelegator struct{ got []string }

func (f *fakeDelegator) Delegate(_ context.Context, parent, agent, prompt string) (string, error) {
	f.got = append(f.got, parent+"|"+agent+"|"+prompt)
	return "child-1", nil
}
func (f *fakeDelegator) DelegateStatus(_ context.Context, parent, child string) (string, error) {
	return "状态：done", nil
}

// ACP 方式运行的任务拿任务级令牌回连：只能 delegate / delegate-status，任务结束收回。
func TestTaskCLIEnvAllowsOnlyDelegate(t *testing.T) {
	u := newTestUsecase(t, gitInit(t))
	if env := u.TaskCLIEnv("task-1", "C:/Windows"); env != nil {
		t.Fatalf("no delegator registered: no env, got %v", env)
	}
	fd := &fakeDelegator{}
	SetCodingDelegator(fd)
	t.Cleanup(func() { SetCodingDelegator(nil) })
	env := u.TaskCLIEnv("task-1", "C:/Windows")
	token := env["ARANEA_FLEET_TOKEN"]
	if token == "" || !strings.HasSuffix(env["ARANEA_FLEET_URL"], "/v1/fleet/cli") || !strings.HasPrefix(env["PATH"], u.opts.CLIDir) {
		t.Fatalf("env = %v", env)
	}
	ctx := context.Background()
	out, err := u.HandleCLI(ctx, token, "delegate", map[string]string{"agent": "codex", "task": "复核一下"})
	if err != nil || !strings.Contains(out, "child-1") || len(fd.got) != 1 || fd.got[0] != "task-1|codex|复核一下" {
		t.Fatalf("delegate via task token: %q %v %v", out, err, fd.got)
	}
	if _, err := u.HandleCLI(ctx, token, "report", map[string]string{"outcome": "succeeded"}); err == nil {
		t.Fatal("task token must not report")
	}
	RevokeTaskTokens("task-1")
	if _, err := u.HandleCLI(ctx, token, "delegate-status", map[string]string{"task": "child-1"}); err == nil {
		t.Fatal("revoked token still accepted")
	}
}
