package service

import (
	"context"
	"encoding/json"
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
