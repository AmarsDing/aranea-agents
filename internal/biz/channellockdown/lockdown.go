package channellockdown

import (
	"encoding/json"
	"fmt"
	"strings"
)

// LockdownCapabilities declares whether an external CLI can be launched in
// zero-trust lockdown mode (no built-in host tools, no user config/skills/MCP/memory).
type LockdownCapabilities struct {
	Supported bool `json:"supported"`
	Images    bool `json:"images"` // whether screenshots can be sent as model blocks without file read tools
}

// CapabilitiesFor reports lockdown readiness per external CLI adapter.
// Strictly matches BuildLockdownLaunch so Supported=true never fails at launch (P0-4).
func CapabilitiesFor(agent string) LockdownCapabilities {
	switch strings.ToLower(strings.TrimSpace(agent)) {
	case "claude", "claude_code", "codex":
		return LockdownCapabilities{Supported: true, Images: true}
	default:
		return LockdownCapabilities{Supported: false, Images: false}
	}
}

// LaunchSpec is the exact argv and clean minimal env for a zero-trust channel session.
type LaunchSpec struct {
	Command string
	Args    []string
	Env     []string
}

// CleanEnvKeys defines the strict allowlist of host environment variables passed
// to a locked-down channel CLI process (no backend secrets, no user tokens).
var CleanEnvKeys = map[string]bool{
	"PATH": true, "HOME": true, "USERPROFILE": true, "SYSTEMROOT": true, "COMSPEC": true,
	"TEMP": true, "TMP": true, "LANG": true, "LC_ALL": true, "TZ": true,
	"HTTP_PROXY": true, "HTTPS_PROXY": true, "NO_PROXY": true, "SSL_CERT_FILE": true,
}

// BuildCleanEnv filters hostEnv to CleanEnvKeys and overlays explicit entries,
// deduplicating keys case-insensitively so host HOME/USERPROFILE never shadow
// privateHome overrides on Linux/macOS/Windows (P0-4).
func BuildCleanEnv(hostEnv []string, explicit map[string]string) []string {
	overrideUpper := make(map[string]bool, len(explicit))
	for k := range explicit {
		overrideUpper[strings.ToUpper(strings.TrimSpace(k))] = true
	}
	seen := make(map[string]bool, len(CleanEnvKeys)+len(explicit))
	out := make([]string, 0, len(CleanEnvKeys)+len(explicit))
	for _, kv := range hostEnv {
		idx := strings.IndexByte(kv, '=')
		if idx <= 0 {
			continue
		}
		kUpper := strings.ToUpper(kv[:idx])
		if !CleanEnvKeys[kUpper] || overrideUpper[kUpper] || seen[kUpper] {
			continue
		}
		seen[kUpper] = true
		out = append(out, kv)
	}
	for k, v := range explicit {
		kTrim := strings.TrimSpace(k)
		if kTrim == "" {
			continue
		}
		out = append(out, kTrim+"="+v)
	}
	return out
}

// BuildLockdownLaunch constructs a strictly locked-down CLI launch command with
// zero host tools, isolated privateHome across all OS profile dirs, and only
// the 3 restricted Aranea channel project-read MCP tools.
func BuildLockdownLaunch(agent, mcpConfigJSON, systemPrompt string, allowedMCPTools []string, hostEnv []string, privateHome string) (LaunchSpec, error) {
	if !CapabilitiesFor(agent).Supported {
		return LaunchSpec{}, fmt.Errorf("agent %q does not support zero-trust lockdown", agent)
	}
	if strings.TrimSpace(privateHome) == "" {
		return LaunchSpec{}, fmt.Errorf("privateHome is required for zero-trust lockdown")
	}
	if len(allowedMCPTools) == 0 {
		allowedMCPTools = []string{"project_list", "project_search", "project_read"}
	}

	homeEnv := map[string]string{
		"HOME":            privateHome,
		"USERPROFILE":     privateHome,
		"APPDATA":         privateHome,
		"LOCALAPPDATA":    privateHome,
		"XDG_CONFIG_HOME": privateHome,
	}

	switch strings.ToLower(strings.TrimSpace(agent)) {
	case "claude", "claude_code":
		prefixed := make([]string, 0, len(allowedMCPTools))
		for _, t := range allowedMCPTools {
			prefixed = append(prefixed, "mcp__aranea_channel__"+t)
		}
		args := []string{
			"-p", "--verbose", "--output-format", "stream-json", "--input-format", "stream-json",
			"--permission-mode", "default",
			"--restricted", "--tools", "", "--strict-mcp-config", "--setting-sources", "",
			"--disable-slash-commands", "--no-chrome",
			"--settings", `{"autoMemoryEnabled":false,"env":{"CLAUDE_CODE_DISABLE_AUTO_MEMORY":"1"}}`,
			"--mcp-config", mcpConfigJSON,
			"--allowedTools", strings.Join(prefixed, ","),
			"--system-prompt", systemPrompt,
		}
		homeEnv["CLAUDE_CODE_DISABLE_AUTO_MEMORY"] = "1"
		return LaunchSpec{Command: "claude", Args: args, Env: BuildCleanEnv(hostEnv, homeEnv)}, nil

	case "codex":
		args := []string{
			"--strict-config",
			"-c", "features.shell_tool=false",
			"-c", "features.unified_exec=false",
			"-c", "features.memories=false",
			"-c", "memories.generate_memories=false",
			"-c", "memories.use_memories=false",
			"-c", `approval_policy="never"`,
			"-c", `sandbox_mode="read-only"`,
		}
		if toolsJSON, err := json.Marshal(allowedMCPTools); err == nil {
			args = append(args, "-c", "mcp_servers.aranea_channel.enabled_tools="+string(toolsJSON))
		}
		if strings.TrimSpace(systemPrompt) != "" {
			if promptJSON, err := json.Marshal(systemPrompt); err == nil {
				args = append(args, "-c", "developer_instructions="+string(promptJSON))
			}
		}
		homeEnv["CODEX_HOME"] = privateHome
		if strings.TrimSpace(mcpConfigJSON) != "" {
			homeEnv["ARANEA_LOCKDOWN_MCP_CONFIG"] = mcpConfigJSON
		}
		return LaunchSpec{Command: "codex", Args: args, Env: BuildCleanEnv(hostEnv, homeEnv)}, nil

	default:
		return LaunchSpec{}, fmt.Errorf("agent %q lockdown builder not configured", agent)
	}
}
