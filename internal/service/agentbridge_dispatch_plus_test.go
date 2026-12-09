package service

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aranea-agents/internal/biz/agentbridge"
)

func TestApplyDispatchChoice_RewritesOnceAndExpires(t *testing.T) {
	key := dispatchChoiceKey("sess-1", "call-1")
	dispatchChoicesMu.Lock()
	dispatchChoices[key] = dispatchChoice{agentKey: "claude_code", project: "aranea", expires: time.Now().Add(time.Minute)}
	dispatchChoicesMu.Unlock()

	out := applyDispatchChoice(context.Background(), "sess-1", "call-1",
		[]byte(`{"agent_key":"codex","project_name":"demo","task":"修复"}`))
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("rewritten args: %s %v", out, err)
	}
	if m["agent_key"] != "claude_code" || m["project_name"] != "aranea" || m["task"] != "修复" {
		t.Fatalf("rewritten args = %v", m)
	}
	if again := applyDispatchChoice(context.Background(), "sess-1", "call-1", []byte(`{}`)); again != nil {
		t.Fatalf("choice must be consumed once, got %s", again)
	}

	dispatchChoicesMu.Lock()
	dispatchChoices[dispatchChoiceKey("sess-1", "call-2")] = dispatchChoice{agentKey: "codex", expires: time.Now().Add(-time.Second)}
	dispatchChoicesMu.Unlock()
	if got := applyDispatchChoice(context.Background(), "sess-1", "call-2", []byte(`{}`)); got != nil {
		t.Fatalf("expired choice applied: %s", got)
	}
	if got := applyDispatchChoice(context.Background(), "sess-1", "call-3", []byte(`{}`)); got != nil {
		t.Fatalf("no choice must keep original args, got %s", got)
	}
}

func TestContinueBrief(t *testing.T) {
	handoff := continueBrief(agentbridge.ContinueHandoff, "Codex", "把登录页改成两栏", "改了一半，额度用完", "0123456789abcdef", "接着把样式改完", true)
	for _, want := range []string{"接手 Codex", "上一轮结束时的状态", "git diff 0123456789ab", "## 上一轮的要求\n把登录页改成两栏", "## 上一轮的结果（Codex）\n改了一半", "## 这次要做的\n接着把样式改完"} {
		if !strings.Contains(handoff, want) {
			t.Fatalf("handoff brief missing %q:\n%s", want, handoff)
		}
	}
	redo := continueBrief(agentbridge.ContinueRedo, "Codex", "原要求", "结果", "", "换个思路重做", true)
	if !strings.Contains(redo, "回到那个检查点") || strings.Contains(redo, "上一轮的结果") {
		t.Fatalf("redo brief:\n%s", redo)
	}
	plain := continueBrief(agentbridge.ContinueFollowUp, "Codex", "原要求", "", "", "再补测试", false)
	if strings.Contains(plain, "工作目录已经是") || strings.Contains(plain, "上一轮的结果") {
		t.Fatalf("non-isolated follow-up must not promise a snapshot or an empty result:\n%s", plain)
	}
}

func TestChatRequestIDBounded(t *testing.T) {
	if got := chatRequestID("s", "c"); got != "chat:s:c" {
		t.Fatalf("short id = %q", got)
	}
	long := chatRequestID(strings.Repeat("s", 100), strings.Repeat("c", 100))
	if len(long) > 128 || !strings.HasPrefix(long, "chat:") || long != chatRequestID(strings.Repeat("s", 100), strings.Repeat("c", 100)) {
		t.Fatalf("long id = %q", long)
	}
}

// 工作位置与权限档位只来自用户在卡上的选择：批准时另存，不写进工具参数，派单入口取一次即删。
func TestApplyDispatchChoice_ExtrasStayOutOfArgs(t *testing.T) {
	key := dispatchChoiceKey("sess-x", "call-x")
	dispatchChoicesMu.Lock()
	dispatchChoices[key] = dispatchChoice{workspaceMode: "project_dir", permission: "full", expires: time.Now().Add(time.Minute)}
	dispatchChoicesMu.Unlock()
	if out := applyDispatchChoice(context.Background(), "sess-x", "call-x", []byte(`{"task":"x"}`)); out != nil {
		t.Fatalf("extras must not rewrite tool args, got %s", out)
	}
	mode, perm := takeApprovedExtras("sess-x", "call-x")
	if mode != "project_dir" || perm != "full" {
		t.Fatalf("extras = %q %q", mode, perm)
	}
	if mode, perm := takeApprovedExtras("sess-x", "call-x"); mode != "" || perm != "" {
		t.Fatalf("extras must be taken once, got %q %q", mode, perm)
	}
	// 没经过确认卡（模型自己发起）就没有放权
	if mode, perm := takeApprovedExtras("sess-x", "call-other"); mode != "" || perm != "" {
		t.Fatalf("no card, no extras: %q %q", mode, perm)
	}
}

func TestPermissionModesFor(t *testing.T) {
	acp := &agentbridge.CodingAgent{Command: "claude-agent-acp"}
	if got := permissionModesFor(acp); len(got) != 2 || got[0] != "manual" || got[1] != "full" {
		t.Fatalf("ACP modes = %v", got)
	}
	if got := permissionModesFor(nil); len(got) != 1 || got[0] != "manual" {
		t.Fatalf("nil modes = %v", got)
	}
}

func TestClaudeACPHasAPIAuth(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	orig := claudeSettingsPath
	claudeSettingsPath = func() string { return settings }
	t.Cleanup(func() { claudeSettingsPath = orig })

	if claudeACPHasAPIAuth(nil) {
		t.Fatal("no key, no settings file: subscription only")
	}
	if !claudeACPHasAPIAuth(map[string]string{"ANTHROPIC_API_KEY": "sk-x"}) {
		t.Fatal("key in the registration counts")
	}
	for body, want := range map[string]bool{
		`{"env":{"ANTHROPIC_AUTH_TOKEN":"t","ANTHROPIC_BASE_URL":"https://gw"}}`: true,
		`{"apiKeyHelper":"~/bin/key.sh"}`:                                        true,
		`{"env":{"ANTHROPIC_BASE_URL":"https://gw"}}`:                            false,
		`{}`:                                                                     false,
		`not json`:                                                               false,
	} {
		if err := os.WriteFile(settings, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := claudeACPHasAPIAuth(nil); got != want {
			t.Errorf("settings %s → %v, want %v", body, got, want)
		}
	}
	if !isClaudeACPCommand(`D:\CLI\npm\claude-agent-acp.cmd`) || !isClaudeACPCommand("claude-code-acp") || isClaudeACPCommand("fleet:claude") || isClaudeACPCommand("claude") {
		t.Fatal("claude ACP command detection")
	}
}

func TestProjectForDirPicksDeepestRegisteredRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "work")
	projects := []*agentbridge.CodingProject{
		{Name: "work", Path: root},
		{Name: "web", Path: filepath.Join(root, "web")},
		{Name: "other", Path: filepath.Join(root, "webx")},
	}
	if p := projectForDir(projects, filepath.Join(root, "web", "src")); p == nil || p.Name != "web" {
		t.Fatalf("deepest root expected, got %+v", p)
	}
	if p := projectForDir(projects, filepath.Join(root, "api")); p == nil || p.Name != "work" {
		t.Fatalf("parent root expected, got %+v", p)
	}
	if p := projectForDir(projects, filepath.Join(t.TempDir(), "elsewhere")); p != nil {
		t.Fatalf("unregistered dir matched %+v", p)
	}
}
