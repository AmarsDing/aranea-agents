package fleet

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

// NativeMemoryIsolation returns CLI args and environment variables that disable
// an external coding CLI's built-in personal memory when running a managed
// Aranea role, task, team, or channel session.
func NativeMemoryIsolation(agentID string, existingArgs []string, existingEnv []string) (args []string, env []string) {
	args = append([]string(nil), existingArgs...)
	env = append([]string(nil), existingEnv...)

	switch normalizeNativeMemoryAgent(agentID) {
	case "claude":
		args = applyClaudeDisableAutoMemory(args)
		env = setOrReplaceEnv(env, "CLAUDE_CODE_DISABLE_AUTO_MEMORY", "1")
	case "codex", "trae":
		args = appendCodexMemoryDisableFlags(args)
	case "grok":
		if !containsString(args, "--no-memory") {
			args = append(args, "--no-memory")
		}
	}
	return args, env
}

func containsString(items []string, target string) bool {
	for _, s := range items {
		if s == target {
			return true
		}
	}
	return false
}

// NativeMemoryIsolationForCommand applies NativeMemoryIsolation by inferring
// the CLI family from a command path or binary name (handles .exe/.cmd/.bat shims).
func NativeMemoryIsolationForCommand(command string, existingArgs []string, existingEnv []string) (args []string, env []string) {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(command)))
	for _, ext := range []string{".exe", ".cmd", ".bat", ".ps1"} {
		base = strings.TrimSuffix(base, ext)
	}
	switch {
	case strings.Contains(base, "claude"):
		if base == "claude" {
			return NativeMemoryIsolation("claude", existingArgs, existingEnv)
		}
		env = setOrReplaceEnv(append([]string(nil), existingEnv...), "CLAUDE_CODE_DISABLE_AUTO_MEMORY", "1")
		return append([]string(nil), existingArgs...), env
	case base == "codex":
		return NativeMemoryIsolation("codex", existingArgs, existingEnv)
	case base == "traecli" || base == "trae":
		return NativeMemoryIsolation("trae", existingArgs, existingEnv)
	case base == "grok":
		return NativeMemoryIsolation("grok", existingArgs, existingEnv)
	default:
		return append([]string(nil), existingArgs...), append([]string(nil), existingEnv...)
	}
}

// NativeMemoryIsolationForACPMap applies NativeMemoryIsolationForCommand using
// AgentBridge's map[string]string env representation.
func NativeMemoryIsolationForACPMap(command string, existingArgs []string, existingEnv map[string]string) ([]string, map[string]string) {
	envSlice := make([]string, 0, len(existingEnv))
	for k, v := range existingEnv {
		envSlice = append(envSlice, k+"="+v)
	}
	args, outSlice := NativeMemoryIsolationForCommand(command, existingArgs, envSlice)
	outMap := make(map[string]string, len(outSlice))
	for _, kv := range outSlice {
		parts := strings.SplitN(kv, "=", 2)
		if len(parts) == 2 {
			outMap[parts[0]] = parts[1]
		}
	}
	return args, outMap
}

func normalizeNativeMemoryAgent(id string) string {
	k := strings.ToLower(strings.TrimSpace(id))
	k = strings.ReplaceAll(k, "-", "_")
	switch k {
	case "claude", "claude_code", "claudecode":
		return "claude"
	case "codex", "openai_codex":
		return "codex"
	case "trae", "traecli", "trae_cli":
		return "trae"
	default:
		return k
	}
}

// applyClaudeDisableAutoMemory iterates backward so it merges into the LAST
// --settings JSON flag (the one Claude CLI honors), or appends a new one.
func applyClaudeDisableAutoMemory(args []string) []string {
	for i := len(args) - 1; i >= 0; i-- {
		if args[i] == "--settings" && i+1 < len(args) {
			if merged, ok := mergeClaudeSettingsJSON(args[i+1]); ok {
				out := append([]string(nil), args...)
				out[i+1] = merged
				return out
			}
			// Non-JSON settings file path: leave user's file intact and rely on env.
			return args
		}
		if strings.HasPrefix(args[i], "--settings=") {
			raw := strings.TrimPrefix(args[i], "--settings=")
			if merged, ok := mergeClaudeSettingsJSON(raw); ok {
				out := append([]string(nil), args...)
				out[i] = "--settings=" + merged
				return out
			}
			return args
		}
	}
	return append(args, "--settings", `{"autoMemoryEnabled":false,"env":{"CLAUDE_CODE_DISABLE_AUTO_MEMORY":"1"}}`)
}

func mergeClaudeSettingsJSON(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "{") {
		return "", false
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil || obj == nil {
		return "", false
	}
	obj["autoMemoryEnabled"] = false
	envMap, _ := obj["env"].(map[string]any)
	if envMap == nil {
		envMap = map[string]any{}
	}
	envMap["CLAUDE_CODE_DISABLE_AUTO_MEMORY"] = "1"
	obj["env"] = envMap
	b, err := json.Marshal(obj)
	if err != nil {
		return "", false
	}
	return string(b), true
}

// appendCodexMemoryDisableFlags strips any conflicting caller-supplied memory
// overrides (e.g. features.memories=true) and appends deterministic =false flags.
func appendCodexMemoryDisableFlags(args []string) []string {
	overrides := []struct {
		key string
		val string
	}{
		{"features.memories", "features.memories=false"},
		{"memories.generate_memories", "memories.generate_memories=false"},
		{"memories.use_memories", "memories.use_memories=false"},
	}
	isMemKey := func(spec string) bool {
		k := strings.TrimSpace(strings.SplitN(spec, "=", 2)[0])
		for _, ov := range overrides {
			if k == ov.key {
				return true
			}
		}
		return false
	}
	out := make([]string, 0, len(args)+len(overrides)*2)
	for i := 0; i < len(args); i++ {
		if args[i] == "-c" && i+1 < len(args) && isMemKey(args[i+1]) {
			i++ // skip overridden pair
			continue
		}
		if strings.HasPrefix(args[i], "-c=") && isMemKey(strings.TrimPrefix(args[i], "-c=")) {
			continue
		}
		out = append(out, args[i])
	}
	for _, ov := range overrides {
		out = append(out, "-c", ov.val)
	}
	return out
}

func setOrReplaceEnv(env []string, key, value string) []string {
	prefix := strings.ToUpper(key) + "="
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, kv := range env {
		if strings.HasPrefix(strings.ToUpper(kv), prefix) {
			if !replaced {
				out = append(out, key+"="+value)
				replaced = true
			}
			continue
		}
		out = append(out, kv)
	}
	if !replaced {
		out = append(out, key+"="+value)
	}
	return out
}
