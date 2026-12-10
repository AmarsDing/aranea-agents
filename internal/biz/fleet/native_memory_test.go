package fleet

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestNativeMemoryIsolationClaude(t *testing.T) {
	args, env := NativeMemoryIsolation("claude", []string{"--model", "sonnet"}, []string{"FOO=bar"})
	if !slices.Contains(env, "CLAUDE_CODE_DISABLE_AUTO_MEMORY=1") {
		t.Fatalf("expected CLAUDE_CODE_DISABLE_AUTO_MEMORY=1 in env, got %v", env)
	}
	idx := slices.Index(args, "--settings")
	if idx < 0 || idx+1 >= len(args) {
		t.Fatalf("expected --settings flag, got %v", args)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(args[idx+1]), &parsed); err != nil {
		t.Fatalf("invalid settings json: %v", err)
	}
	if parsed["autoMemoryEnabled"] != false {
		t.Fatalf("expected autoMemoryEnabled=false, got %v", parsed["autoMemoryEnabled"])
	}
}

func TestNativeMemoryIsolationClaudeMergesExistingSettings(t *testing.T) {
	args, _ := NativeMemoryIsolation("claude_code", []string{"--settings", `{"theme":"dark","env":{"X":"1"}}`}, nil)
	idx := slices.Index(args, "--settings")
	if idx < 0 || idx+1 >= len(args) {
		t.Fatalf("missing --settings: %v", args)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(args[idx+1]), &parsed); err != nil {
		t.Fatalf("invalid merged json: %v", err)
	}
	if parsed["theme"] != "dark" || parsed["autoMemoryEnabled"] != false {
		t.Fatalf("unexpected merged settings: %v", parsed)
	}
	envMap, _ := parsed["env"].(map[string]any)
	if envMap["X"] != "1" || envMap["CLAUDE_CODE_DISABLE_AUTO_MEMORY"] != "1" {
		t.Fatalf("unexpected merged env: %v", envMap)
	}
}

func TestNativeMemoryIsolationCodexAndTrae(t *testing.T) {
	for _, agent := range []string{"codex", "trae"} {
		args, _ := NativeMemoryIsolation(agent, []string{"-c", "features.memories=true"}, nil)
		// Conflicting features.memories=true MUST be overridden to false (P2-1).
		if slices.Contains(args, "features.memories=true") || !slices.Contains(args, "features.memories=false") {
			t.Fatalf("%s: expected features.memories=true to be overridden to false, got %v", agent, args)
		}
		if !slices.Contains(args, "memories.generate_memories=false") || !slices.Contains(args, "memories.use_memories=false") {
			t.Fatalf("%s: expected remaining memory disable overrides, got %v", agent, args)
		}
	}
	// Multiple --settings flags: Claude honors the LAST one, so we must merge the last flag.
	args, _ := NativeMemoryIsolation("claude", []string{"--settings", `{"a":1}`, "--settings", `{"b":2}`}, nil)
	if !slices.Contains(args, `{"a":1}`) || !strings.Contains(args[len(args)-1], `"autoMemoryEnabled":false`) || !strings.Contains(args[len(args)-1], `"b":2`) {
		t.Fatalf("expected last --settings to be merged, got %v", args)
	}
	// Windows .cmd npm shim support.
	shimArgs, _ := NativeMemoryIsolationForCommand(`C:\npm\codex.cmd`, nil, nil)
	if !slices.Contains(shimArgs, "features.memories=false") {
		t.Fatalf("expected codex.cmd shim to receive disable flags, got %v", shimArgs)
	}
}

func TestNativeMemoryIsolationForCommandACP(t *testing.T) {
	args, env := NativeMemoryIsolationForCommand("claude-agent-acp.exe", []string{"--acp"}, nil)
	if len(args) != 1 || args[0] != "--acp" {
		t.Fatalf("ACP wrapper args should not be mutated with claude CLI flags, got %v", args)
	}
	if !slices.Contains(env, "CLAUDE_CODE_DISABLE_AUTO_MEMORY=1") {
		t.Fatalf("expected env disable for claude-agent-acp, got %v", env)
	}
	grokArgs, _ := NativeMemoryIsolationForCommand(`D:\Program Files\CLI\npm\grok.cmd`, nil, nil)
	if !slices.Contains(grokArgs, "--no-memory") {
		t.Fatalf("expected grok.cmd to receive --no-memory, got %v", grokArgs)
	}
}
