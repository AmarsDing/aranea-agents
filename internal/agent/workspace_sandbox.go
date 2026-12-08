package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"aranea-agents/internal/agent/callbacks"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/loggateway"

	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

const workspaceSandboxHookPriority = 8 // before tool confirmation (10)

// newWorkspaceSandboxBeforeHook enforces the session permission posture and
// workspace path policy before a tool runs. Read-only agents cannot write;
// any path/file/cwd argument must stay under the agent workspace root. Shared
// project workspaces reject host shell tools because the hostexec process
// sandbox bounds process lifetime, not filesystem access.
func newWorkspaceSandboxBeforeHook(ag biz.Agent, deps TRPCBuilderDeps) callbacks.BeforeToolHook {
	lg := deps.Logger()
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return callbacks.NewBeforeToolHook(workspaceSandboxHookPriority, func(ctx context.Context, args *trpctool.BeforeToolArgs) (*trpctool.BeforeToolResult, error) {
		if args == nil || strings.TrimSpace(args.ToolName) == "" {
			return callbacks.Pass().BeforeToolResult(ctx), nil
		}
		name := strings.TrimSpace(args.ToolName)
		if _, shared := workspace.ProjectRootFromContext(ctx); shared && isHostShellToolName(name) {
			reason := fmt.Sprintf("workspace sandbox: host shell tool %q is disabled in a shared project workspace. Use the sandboxed code execution tool instead.", name)
			lg.Info("workspace sandbox blocked host shell in shared workspace",
				loggateway.StepID("agent.workspace_sandbox"),
				loggateway.Str("tool", name))
			return callbacks.Reject(reason).BeforeToolResult(ctx), nil
		}
		mode := InferPermissionMode(ag)
		if mode == PermissionReadOnly && (writeToolSignals[name] || isHostShellToolName(name)) {
			reason := fmt.Sprintf("read-only mode: tool %q cannot create, edit, or delete files, run shell commands, or operate the desktop. Switch this agent's tool profile if the user needs a write.", name)
			lg.Info("workspace sandbox blocked write in read-only mode",
				loggateway.StepID("agent.workspace_sandbox"),
				loggateway.Str("tool", name),
				loggateway.Str("mode", string(mode)))
			return callbacks.Reject(reason).BeforeToolResult(ctx), nil
		}

		candidates := extractSandboxPaths(args.Arguments, name)
		if len(candidates) == 0 {
			return callbacks.Pass().BeforeToolResult(ctx), nil
		}
		root := sandboxWorkspaceRoot(ctx, ag, deps)
		for _, candidate := range candidates {
			resolved := candidate
			if !filepath.IsAbs(candidate) {
				resolved = filepath.Join(root, candidate)
			}
			if _, err := containPathUnderRoot(resolved, root); err != nil {
				reason := fmt.Sprintf("workspace sandbox: path %q is outside workspace root %q. You may only read or edit files under the workspace.", candidate, root)
				lg.Info("workspace sandbox blocked path escape",
					loggateway.StepID("agent.workspace_sandbox"),
					loggateway.Str("tool", name),
					loggateway.Str("path", candidate),
					loggateway.Err(err))
				return callbacks.Reject(reason).BeforeToolResult(ctx), nil
			}
		}
		return callbacks.Pass().BeforeToolResult(ctx), nil
	})
}

func sandboxWorkspaceRoot(ctx context.Context, ag biz.Agent, deps TRPCBuilderDeps) string {
	base := toolWorkspaceBase(ctx, deps)
	wsID := workspace.IDFromContext(ctx)
	if projectRoot, ok := workspace.ProjectRootFromContext(ctx); ok {
		root, err := workspace.ValidateProjectRoot(projectRoot, base, wsID)
		if err != nil {
			return ""
		}
		return root
	}
	if sw, ok := workspace.SessionWorkspaceFromContext(ctx); ok && sw.RootDir != "" {
		return filepath.Clean(sw.RootDir)
	}
	if strings.TrimSpace(wsID) == "" {
		wsID = workspace.DefaultWorkspaceID
	}
	root := filepath.Join(base, "workspace", wsID)
	if k := strings.TrimSpace(ag.AgentKey); k != "" {
		root = filepath.Join(root, k)
	}
	return root
}

func isHostShellToolName(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "bash" || name == "shell" || name == "shell_exec" || name == "exec_command" || name == "write_stdin" || name == "kill_session" {
		return true
	}
	return strings.HasSuffix(name, "_exec_command") || strings.HasSuffix(name, "_shell_exec") ||
		strings.HasSuffix(name, "_write_stdin") || strings.HasSuffix(name, "_kill_session")
}

func extractSandboxPath(raw []byte) string {
	paths := extractSandboxPaths(raw, "")
	if len(paths) == 0 {
		return ""
	}
	return paths[0]
}

func extractSandboxPaths(raw []byte, toolName string) []string {
	if len(raw) == 0 {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	var paths []string
	seen := make(map[string]bool)
	add := func(value string) {
		value = strings.TrimSpace(value)
		if value != "" && !seen[value] {
			seen[value] = true
			paths = append(paths, value)
		}
	}
	for _, key := range []string{"dest_file", "path", "file", "file_name", "file_path", "source_file", "notebook_path", "cwd", "workdir"} {
		if value, ok := m[key].(string); ok {
			add(value)
		}
	}
	if isHostShellToolName(toolName) {
		command, _ := m["command"].(string)
		if strings.TrimSpace(command) == "" {
			command, _ = m["cmd"].(string)
		}
		if command != "" {
			fields := strings.Fields(command)
			if len(fields) > 1 {
				for _, field := range fields[1:] {
					field = strings.Trim(field, `"'`)
					field = strings.TrimRight(field, ";|&)")
					if _, value, found := strings.Cut(field, "="); found {
						field = value
					}
					if strings.HasPrefix(field, "-") || field == "" {
						continue
					}
					add(field)
				}
			}
		}
	}
	return paths
}
