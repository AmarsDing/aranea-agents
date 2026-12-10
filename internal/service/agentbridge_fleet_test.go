package service

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"aranea-agents/internal/agentbridge/acp"
	"aranea-agents/internal/biz/agentbridge"
	"aranea-agents/pkg/apierror"
)

// 装在运行台 CLI 根目录里的 ACP 适配器（如 claude-agent-acp）不依赖 PATH 也能解析成全路径；
// 不在根目录里的命令（npx 等）原样交 PATH，不改 Codex 现有的启动方式。
func TestResolveLaunchCommandFindsCLIRoot(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ARANEA_FLEET_CLI_ROOT", root)
	name := "claude-agent-acp"
	if runtime.GOOS == "windows" {
		name += ".cmd"
	}
	_ = os.MkdirAll(filepath.Join(root, "npm"), 0o755)
	if err := os.WriteFile(filepath.Join(root, "npm", name), []byte("@echo off\r\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := resolveLaunchCommand("claude-agent-acp"); !strings.HasPrefix(got, root) {
		t.Fatalf("adapter in CLI root should resolve to full path, got %q", got)
	}
	if got := resolveLaunchCommand("npx"); got != "npx" {
		t.Fatalf("commands outside CLI root must stay bare, got %q", got)
	}
}

// fleet:<工具 id> 的编码 agent 不走 ACP：运行台没登记时明确报不可用，而不是去 spawn 一个叫 "fleet:x" 的进程。
func TestACPSessionFactoryRoutesFleetAgents(t *testing.T) {
	prev := fleetBridge.Load()
	fleetBridge.Store(nil)
	t.Cleanup(func() { fleetBridge.Store(prev) })
	_, err := NewACPSessionFactory().Spawn(context.Background(), &agentbridge.CodingAgent{Command: "fleet:cursor"})
	if !apierror.IsCode(err, apierror.CodeUnavailable) {
		t.Fatalf("want Unavailable without fleet bridge, got %v", err)
	}
}

func TestResolveCodingProjectPath_VaultPathMapFallback(t *testing.T) {
	mounted := t.TempDir()
	fakeHostPath := `Z:\nonexistent-aranea-host\teamwork\docs`
	t.Setenv("ARANEA_VAULT_PATH_MAPS", fakeHostPath+"="+mounted)

	if got := resolveCodingProjectPath(fakeHostPath); got != mounted {
		t.Fatalf("resolveCodingProjectPath(%q) = %q, want mapped %q", fakeHostPath, got, mounted)
	}
	// 本机已存在的目录优先原样返回
	direct := t.TempDir()
	if got := resolveCodingProjectPath(direct); got != direct {
		t.Fatalf("resolveCodingProjectPath(%q) = %q, want direct %q", direct, got, direct)
	}
}

type recordACPHandler struct {
	updates [][2]string
}

func (r *recordACPHandler) OnUpdate(kind, text string) {
	r.updates = append(r.updates, [2]string{kind, text})
}

func (r *recordACPHandler) OnPermission(context.Context, string, []agentbridge.PermissionOption) (string, error) {
	return "", nil
}

func TestACPEventCollectorDecodesArrayContentAndReplacesPlaceholderTitles(t *testing.T) {
	rec := &recordACPHandler{}
	col := &acpEventCollector{h: rec}

	var n1 acp.SessionNotification
	raw1 := `{"sessionId":"s1","update":{"sessionUpdate":"tool_call","toolCallId":"tc-1","title":"继续处理任务中","kind":"execute","rawInput":{"command":"fleetctl mail-list --today"},"content":[{"type":"content","content":{"type":"text","text":"running"}}]}}`
	if err := json.Unmarshal([]byte(raw1), &n1); err != nil {
		t.Fatalf("unmarshal array tool_call content: %v", err)
	}
	col.OnUpdate(context.Background(), n1)

	// 同一 toolCallId 的空壳 tool_call_update 不应重复刷屏
	var n2 acp.SessionNotification
	raw2 := `{"sessionId":"s1","update":{"sessionUpdate":"tool_call_update","toolCallId":"tc-1","title":"继续处理任务中","status":"in_progress"}}`
	if err := json.Unmarshal([]byte(raw2), &n2); err != nil {
		t.Fatalf("unmarshal tool_call_update: %v", err)
	}
	col.OnUpdate(context.Background(), n2)

	if len(rec.updates) != 1 {
		t.Fatalf("expected 1 deduplicated tool_call update, got %d: %+v", len(rec.updates), rec.updates)
	}
	if rec.updates[0][0] != "tool_call" || !strings.Contains(rec.updates[0][1], "$ fleetctl mail-list --today") {
		t.Fatalf("expected extracted command in tool_call text, got %+v", rec.updates[0])
	}
}
