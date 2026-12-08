package mcphub

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"aranea-agents/pkg/loggateway"
)

func TestHubOnDemandSearchAndAlwaysLoad(t *testing.T) {
	hub := New(loggateway.NewNoop())
	// Register 12 tools (> DefaultOnDemandThreshold 10)
	for i := 0; i < 10; i++ {
		name := fmt.Sprintf("item_%d", i)
		_ = hub.Register(ToolSpec{
			Server: "misc", Name: name, Description: "Generic utility tool",
			Handler: func(_ context.Context, args map[string]any) (any, error) { return map[string]any{"ok": true}, nil },
		})
	}
	_ = hub.Register(ToolSpec{
		Server: "memory", Name: "memory_search", Description: "Search long-term workspace memory", AlwaysLoad: true,
		Handler: func(_ context.Context, args map[string]any) (any, error) { return map[string]any{"hits": []string{"m1"}}, nil },
	})
	_ = hub.Register(ToolSpec{
		Server: "feishu", Name: "send_message", Description: "发送飞书群聊消息给同事",
		Handler: func(_ context.Context, args map[string]any) (any, error) {
			return map[string]any{"sent": args["text"]}, nil
		},
	})
	_ = hub.Register(ToolSpec{
		Server: "media", Name: "generate_image", Description: "Generate an image from text prompt",
		Handler: func(_ context.Context, args map[string]any) (any, error) { return map[string]any{"url": "img.png"}, nil },
	})

	// Non-self-searching client gets compact on-demand list: find_tools, call_tool, run_code, + alwaysLoad (memory_search).
	listed := hub.ListForClient(false)
	if len(listed) != 4 {
		t.Fatalf("expected 4 tools in on-demand mode, got %d: %+v", len(listed), listed)
	}

	// English stemming: "image generation" must find media__generate_image.
	resEng := hub.SearchTools("image generation", "")
	bEng, _ := json.Marshal(resEng)
	if !strings.Contains(string(bEng), "media__generate_image") {
		t.Fatalf("expected English stem search to match media__generate_image, got %s", string(bEng))
	}

	// CJK bigram search: "帮我发送飞书消息" must find feishu__send_message.
	resCJK := hub.SearchTools("帮我发送飞书消息", "")
	bCJK, _ := json.Marshal(resCJK)
	if !strings.Contains(string(bCJK), "feishu__send_message") {
		t.Fatalf("expected CJK search to match feishu__send_message, got %s", string(bCJK))
	}

	// call_tool invokes matched tool via suffix or router name.
	out, err := hub.CallTool(context.Background(), "call_tool", map[string]any{
		"name":      "feishu__send_message",
		"arguments": map[string]any{"text": "hello"},
	})
	if err != nil {
		t.Fatalf("call_tool failed: %v", err)
	}
	if m, _ := out.(map[string]any); m["sent"] != "hello" {
		t.Fatalf("unexpected call_tool output: %+v", out)
	}
}

func TestHubRunCodePipelineParallelAndInterpolation(t *testing.T) {
	hub := New(loggateway.NewNoop())
	_ = hub.Register(ToolSpec{
		Server: "repo", Name: "read_ver", Description: "Read version",
		Handler: func(_ context.Context, _ map[string]any) (any, error) {
			return map[string]any{"version": "2.5.0"}, nil
		},
	})
	_ = hub.Register(ToolSpec{
		Server: "repo", Name: "tag_release", Description: "Tag version",
		Handler: func(_ context.Context, args map[string]any) (any, error) {
			return map[string]any{"tagged": args["ver"]}, nil
		},
	})

	res, err := hub.CallTool(context.Background(), "run_code", map[string]any{
		"steps": []map[string]any{
			{"id": "s1", "tool": "repo__read_ver", "parallel": true},
			{"id": "s2", "tool": "repo__read_ver", "parallel": true},
			{"id": "s3", "tool": "repo__tag_release", "arguments": map[string]any{"ver": "$s1.version"}},
		},
	})
	if err != nil {
		t.Fatalf("run_code failed: %v", err)
	}
	b, _ := json.Marshal(res)
	if !strings.Contains(string(b), `"tagged":"2.5.0"`) {
		t.Fatalf("expected interpolated version 2.5.0 in result, got %s", string(b))
	}

	// Verify HTTP JSON-RPC endpoint works end-to-end.
	req := httptest.NewRequest(http.MethodPost, "/mcp/hub/claude", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	rec := httptest.NewRecorder()
	hub.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "run_code") {
		t.Fatalf("unexpected HTTP MCP response: %d %s", rec.Code, rec.Body.String())
	}
}

func TestSkillRouterUTF16BudgetAndStubs(t *testing.T) {
	var skills []SkillEntry
	for i := 0; i < 95; i++ {
		skills = append(skills, SkillEntry{
			Name:          fmt.Sprintf("skill-module-%03d", i),
			Description:   fmt.Sprintf("Automates workflow %d for version v2.1.0. Extra details.", i),
			SkillMDPath:   fmt.Sprintf(".skills/skill-module-%03d/SKILL.md", i),
			UserInvocable: i < 2,
		})
	}
	skills = append(skills, SkillEntry{
		Name: "direct-only", Description: "Stays direct", SkillMDPath: "direct/SKILL.md", Direct: true,
	})

	bundle := BuildSkillRouter("aranea-skills", skills)
	if len(bundle.DirectSkills) != 1 || len(bundle.RoutedSkills) != 95 {
		t.Fatalf("unexpected split: direct=%d routed=%d", len(bundle.DirectSkills), len(bundle.RoutedSkills))
	}
	if bundle.UnnamedCount == 0 {
		t.Fatalf("expected some skills to overflow 1024 UTF-16 description budget for 95 skills")
	}
	// Verify frontmatter description respects <= 1024 UTF-16 code units.
	for _, line := range strings.Split(bundle.RouterSkillMD, "\n") {
		if strings.HasPrefix(line, "description: ") {
			val := strings.Trim(strings.TrimPrefix(line, "description: "), `"`)
			if utf16Len(val) > routerDescMaxUTF16 {
				t.Fatalf("description exceeded 1024 UTF-16 units: %d", utf16Len(val))
			}
		}
	}
	if len(bundle.SlashStubs) != 2 || !strings.Contains(bundle.SlashStubs["skill-module-000"], "disable-model-invocation: true") {
		t.Fatalf("expected 2 slash stubs with disable-model-invocation: true, got %+v", bundle.SlashStubs)
	}
}

func TestHubHardeningRecursionPanicAmbiguityAndYAML(t *testing.T) {
	hub := New(loggateway.NewNoop())
	// Two >64 char tools sharing a 64-char prefix must produce distinct RouterNames.
	longPrefix := strings.Repeat("a", 50)
	t1 := ToolSpec{Server: longPrefix, Name: "very_long_tool_name_alpha", Handler: func(context.Context, map[string]any) (any, error) { return "a", nil }}
	t2 := ToolSpec{Server: longPrefix, Name: "very_long_tool_name_beta", Handler: func(context.Context, map[string]any) (any, error) { return "b", nil }}
	if t1.RouterName() == t2.RouterName() || len(t1.RouterName()) > 64 || len(t2.RouterName()) > 64 {
		t.Fatalf("expected distinct <=64 router names, got %q and %q", t1.RouterName(), t2.RouterName())
	}

	// Ambiguous short name across two servers must return an explicit error.
	_ = hub.Register(ToolSpec{Server: "s1", Name: "search", Handler: func(context.Context, map[string]any) (any, error) { return 1, nil }})
	_ = hub.Register(ToolSpec{Server: "s2", Name: "search", Handler: func(context.Context, map[string]any) (any, error) { return 2, nil }})
	if _, err := hub.CallTool(context.Background(), "search", nil); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("expected ambiguity error for short name 'search', got %v", err)
	}

	// Panicking tool in run_code must recover into step error, and call_tool -> run_code recursion must be blocked.
	_ = hub.Register(ToolSpec{Server: "bad", Name: "boom", Handler: func(context.Context, map[string]any) (any, error) { panic("kaboom") }})
	res, err := hub.CallTool(context.Background(), "run_code", map[string]any{
		"steps": []map[string]any{
			{"id": "p1", "tool": "bad__boom", "parallel": true},
			{"id": "r1", "tool": "call_tool", "arguments": map[string]any{"name": " run_code ", "arguments": map[string]any{"steps": []any{}}}},
		},
	})
	if err != nil {
		t.Fatalf("run_code should recover step errors, got top-level err: %v", err)
	}
	raw, _ := json.Marshal(res)
	if !strings.Contains(string(raw), "tool panic: kaboom") || !strings.Contains(string(raw), "not permitted") {
		t.Fatalf("expected recovered panic and blocked nested run_code, got %s", string(raw))
	}

	// YAML frontmatter injection via newline must be neutralized on a single quoted line.
	bundle := BuildSkillRouter("router\nmalicious: true", []SkillEntry{{
		Name: "evil\nfoo: bar", Description: "desc\n---\ninjected", SkillMDPath: "a/SKILL.md", UserInvocable: true,
	}})
	parts := strings.Split(bundle.RouterSkillMD, "---")
	if len(parts) < 3 || strings.Contains(parts[1], "\nmalicious:") {
		t.Fatalf("YAML frontmatter injection not neutralized:\n%s", bundle.RouterSkillMD)
	}
}
