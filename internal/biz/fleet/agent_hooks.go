package fleet

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"aranea-agents/pkg/loggateway"
)

// 状态钩子：让支持钩子的命令行在每一步主动报「在做 / 等你 / 做完了」，取代看终端画面猜。
//   - Claude Code：--settings 里加 hooks（UserPromptSubmit / PostToolUse → 在做；
//     Notification 的权限 / 提问 → 等你；Stop → 做完了）。设置写成文件再传路径，命令行里不出现引号，
//     经 cmd.exe 转给 .cmd 垫片也不会被拆坏。
//   - Codex：-c notify=[...]（一轮结束时调用，带一段 JSON）。用 TOML 单引号字符串，同样没有双引号。
// 钩子命令是 fleetctl hook-status：它从终端环境里拿回连地址和令牌，静默、限时、永远以 0 退出，
// 不会卡住或打断 agent。fleetctl 不在、用户自己传了设置文件时不注入，照旧看画面。

// hookCommandPath 返回钩子里调用的 fleetctl 绝对路径（正斜杠，bash / cmd 都认）；找不到返回空。
func (u *Usecase) hookCommandPath() string {
	if u.opts.CLIDir == "" {
		return ""
	}
	p := filepath.Join(u.opts.CLIDir, fleetctlName())
	if info, err := os.Stat(p); err != nil || info.IsDir() {
		return ""
	}
	p = filepath.ToSlash(p)
	if strings.ContainsAny(p, "'\"`$%!^&|<>\r\n") {
		return ""
	}
	return p
}

// hooksDir 存放生成的 Claude 设置文件（内容按哈希命名，同样的设置只写一次；不含令牌）。
func hooksDir() string { return filepath.Join(os.TempDir(), "aranea-fleet-hooks") }

// withStatusHooks 给支持钩子的 agent 注入状态回报参数；不支持或条件不满足时原样返回。
func (u *Usecase) withStatusHooks(agent string, args []string) []string {
	exe := u.hookCommandPath()
	if exe == "" {
		return args
	}
	switch normalizeNativeMemoryAgent(agent) {
	case "claude":
		out, err := claudeHookArgs(args, exe, hooksDir())
		if err != nil {
			u.lg.Warn("fleet status hooks skipped for claude", loggateway.Err(err))
			return args
		}
		return out
	case "codex":
		return codexHookArgs(args, exe)
	}
	return args
}

func claudeHookSettings(exe string) map[string]any {
	cmd := `"` + exe + `" hook-status --source claude --stdin`
	entry := func(matcher string) []any {
		e := map[string]any{"hooks": []any{map[string]any{"type": "command", "command": cmd, "timeout": 5}}}
		if matcher != "" {
			e["matcher"] = matcher
		}
		return []any{e}
	}
	return map[string]any{
		"UserPromptSubmit": entry(""),
		"PostToolUse":      entry("*"),
		"Notification":     entry(""),
		"Stop":             entry(""),
	}
}

// claudeHookArgs 把 hooks 合进最后一个 --settings（Claude 只认最后一个），写成文件后传路径。
// 最后一个 --settings 是用户自己的文件路径时不动它。
func claudeHookArgs(args []string, exe, dir string) ([]string, error) {
	settings := map[string]any{}
	idx, inline := -1, false
	for i := len(args) - 1; i >= 0; i-- {
		raw, isEq := "", false
		switch {
		case args[i] == "--settings" && i+1 < len(args):
			raw = args[i+1]
		case strings.HasPrefix(args[i], "--settings="):
			raw, isEq = strings.TrimPrefix(args[i], "--settings="), true
		default:
			continue
		}
		trimmed := strings.TrimSpace(raw)
		if !strings.HasPrefix(trimmed, "{") {
			return args, nil // 用户自己的设置文件：不替换
		}
		if err := json.Unmarshal([]byte(trimmed), &settings); err != nil {
			return args, nil
		}
		idx, inline = i, isEq
		break
	}
	hooks, _ := settings["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
	}
	for event, entries := range claudeHookSettings(exe) {
		if prev, ok := hooks[event].([]any); ok {
			hooks[event] = append(prev, entries.([]any)...)
		} else {
			hooks[event] = entries
		}
	}
	settings["hooks"] = hooks
	body, err := json.Marshal(settings)
	if err != nil {
		return args, err
	}
	sum := sha256.Sum256(body)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return args, err
	}
	path := filepath.Join(dir, fmt.Sprintf("claude-settings-%x.json", sum[:8]))
	if _, err := os.Stat(path); err != nil {
		if err := atomicWriteFile(path, body, 0o600); err != nil {
			return args, err
		}
	}
	out := append([]string(nil), args...)
	switch {
	case idx < 0:
		out = append(out, "--settings", path)
	case inline:
		out[idx] = "--settings=" + path
	default:
		out[idx+1] = path
	}
	return out, nil
}

// codexHookArgs 追加 notify 覆盖；调用方已经自己配了 notify 时不动。
func codexHookArgs(args []string, exe string) []string {
	for i, a := range args {
		v := ""
		switch {
		case a == "-c" && i+1 < len(args):
			v = args[i+1]
		case strings.HasPrefix(a, "-c="):
			v = strings.TrimPrefix(a, "-c=")
		case strings.HasPrefix(a, "--config="):
			v = strings.TrimPrefix(a, "--config=")
		}
		if strings.HasPrefix(strings.TrimSpace(v), "notify") {
			return args
		}
	}
	return append(append([]string(nil), args...), "-c",
		"notify=['"+exe+"','hook-status','--source','codex','--payload']")
}

// MapAgentHookPayload 把命令行钩子带来的原始数据翻成终端状态；ok=false 表示这条不改状态。
func MapAgentHookPayload(source, payload string) (status, detail string, ok bool) {
	var m map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(payload)), &m); err != nil {
		return "", "", false
	}
	str := func(k string) string { s, _ := m[k].(string); return strings.TrimSpace(s) }
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "claude":
		switch str("hook_event_name") {
		case "UserPromptSubmit", "PreToolUse", "PostToolUse":
			return StatusWorking, "", true
		case "Stop":
			return StatusDone, "", true
		case "Notification":
			msg := str("message")
			switch str("notification_type") {
			case "permission_prompt", "elicitation_dialog":
				return StatusNeedsInput, msg, true
			case "idle_prompt", "auth_success":
				return "", "", false
			}
			if strings.Contains(strings.ToLower(msg), "permission") {
				return StatusNeedsInput, msg, true
			}
		}
	case "codex":
		switch str("type") {
		case "agent-turn-complete":
			return StatusDone, "", true
		case "approval-requested":
			return StatusNeedsInput, "", true
		}
	}
	return "", "", false
}
