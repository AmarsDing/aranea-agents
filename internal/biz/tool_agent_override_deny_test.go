package biz

import (
	"testing"

	"aranea-agents/pkg/loggateway"
)

func TestApplyAgentToolOverrides_DenyAlwaysWins(t *testing.T) {
	catalog := []Tool{
		{Key: "shell_exec", DisplayName: "Shell", Category: "runtime", Source: "builtin", Enabled: true},
		{Key: "claude_code", DisplayName: "Claude Code", Category: "runtime", Source: "builtin", Enabled: true},
		{Key: "read_file", DisplayName: "Read", Category: "filesystem", Source: "builtin", Enabled: true},
	}
	eff := buildAgentEffectiveTools(AgentRuntimeSettings{
		ToolsEnabled:   true,
		ToolsProfile:   "coding",
		ToolsAllowJSON: `["shell_exec","claude_code","read_file"]`,
		ToolsDenyJSON:  `["group:runtime"]`,
	}, catalog, loggateway.NewNoop())

	ApplyAgentToolOverrides(&eff, catalog, []ToolAgentOverride{
		{ToolKey: "shell_exec", Mode: "allow"},
		{ToolKey: "claude_code", Mode: "override"},
	})

	for _, key := range []string{"shell_exec", "claude_code"} {
		item := findEffectiveItem(eff, key)
		if item == nil || item.Enabled || item.EffectiveState != "denied" || item.Reason != "agent_deny" || item.Origin != "" {
			t.Fatalf("%s override defeated deny: %+v", key, item)
		}
	}
	if item := findEffectiveItem(eff, "read_file"); item == nil || !item.Enabled {
		t.Fatalf("unrelated tool was disabled: %+v", item)
	}
}
