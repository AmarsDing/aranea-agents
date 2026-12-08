package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/skill/storage"
	tooltrpc "aranea-agents/internal/tools/trpc"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/loggateway"
)

func applyToolWorkspaceDirs(ctx context.Context, ag biz.Agent, deps TRPCBuilderDeps, cfg *tooltrpc.ToolsetConfig) error {
	if cfg == nil {
		return nil
	}
	if !cfg.Filesystem && !cfg.ShellExec && !cfg.ClaudeCode {
		return nil
	}
	configured := strings.TrimSpace(cfg.FilesystemDir)
	root, err := resolveToolWorkspaceRoot(ctx, ag, deps, configured)
	if err != nil {
		return err
	}
	if cfg.Filesystem {
		cfg.FilesystemDir = root
	}
	if cfg.ShellExec {
		shellDir := strings.TrimSpace(cfg.ShellExecDir)
		if shellDir == "" {
			cfg.ShellExecDir = root
		} else {
			shellRoot, shellErr := resolveAgentFilesystemDir(ctx, ag, deps, shellDir)
			if shellErr != nil {
				deps.Logger().Warn("Shell 工作目录无效，回退到统一工作区",
					loggateway.StepID("agent.tool_build"), loggateway.Str("agent_id", ag.ID), loggateway.Str("configured_dir", shellDir), loggateway.Err(shellErr))
				cfg.ShellExecDir = root
			} else {
				cfg.ShellExecDir = shellRoot
			}
		}
	}
	if cfg.ClaudeCode {
		claudeDir := strings.TrimSpace(cfg.ClaudeCodeDir)
		if claudeDir == "" {
			cfg.ClaudeCodeDir = root
		} else {
			claudeRoot, claudeErr := resolveAgentFilesystemDir(ctx, ag, deps, claudeDir)
			if claudeErr != nil {
				deps.Logger().Warn("Claude Code 工作目录无效，回退到统一工作区",
					loggateway.StepID("agent.tool_build"), loggateway.Str("agent_id", ag.ID), loggateway.Str("configured_dir", claudeDir), loggateway.Err(claudeErr))
				cfg.ClaudeCodeDir = root
			} else {
				cfg.ClaudeCodeDir = claudeRoot
			}
		}
	}
	return nil
}

func resolveToolWorkspaceRoot(ctx context.Context, ag biz.Agent, deps TRPCBuilderDeps, configured string) (string, error) {
	return resolveAgentFilesystemDir(ctx, ag, deps, configured)
}

// resolveAgentFilesystemDir returns the agent tool filesystem root.
// Canonical layout: {base}/workspace/{workspaceID}/{agentKey}
// Configured absolute (or any) paths must stay under the tenant root after
// Abs+EvalSymlinks; host paths outside the root are rejected and fall back
// to the safe agent root (C-04).
func resolveAgentFilesystemDir(ctx context.Context, ag biz.Agent, deps TRPCBuilderDeps, configured string) (string, error) {
	base := toolWorkspaceBase(ctx, deps)
	wsID := workspace.IDFromContext(ctx)
	if projectRoot, ok := workspace.ProjectRootFromContext(ctx); ok {
		root, err := workspace.ValidateProjectRoot(projectRoot, base, wsID)
		if err != nil {
			return "", fmt.Errorf("invalid shared project workspace: %w", err)
		}
		if err := ensureFilesystemWorkspaceDir(root); err != nil {
			return "", err
		}
		return root, nil
	}
	if sw, ok := workspace.SessionWorkspaceFromContext(ctx); ok && sw.RootDir != "" {
		root := filepath.Clean(sw.RootDir)
		if err := ensureFilesystemWorkspaceDir(root); err != nil {
			return "", err
		}
		return root, nil
	}
	if strings.TrimSpace(wsID) == "" {
		wsID = workspace.DefaultWorkspaceID
	}
	tenantRoot := filepath.Join(base, "workspace", wsID)
	agentKey := strings.TrimSpace(ag.AgentKey)
	safeRoot := tenantRoot
	if agentKey != "" {
		safeRoot = filepath.Join(tenantRoot, agentKey)
	}

	configured = strings.TrimSpace(configured)
	if configured != "" {
		contained, err := containPathUnderRoot(configured, tenantRoot)
		if err != nil {
			deps.Logger().Warn("工具工作区路径越界或无效，回退到安全根目录",
				loggateway.StepID("agent.tool_build"),
				loggateway.Str("agent_id", ag.ID),
				loggateway.Str("configured_dir", configured),
				loggateway.Str("tenant_root", tenantRoot),
				loggateway.Err(err))
		} else if err := ensureFilesystemWorkspaceDir(contained); err != nil {
			deps.Logger().Warn("工具工作区路径无效，回退到安全根目录",
				loggateway.StepID("agent.tool_build"),
				loggateway.Str("agent_id", ag.ID),
				loggateway.Str("configured_dir", configured),
				loggateway.Err(err))
		} else {
			return contained, nil
		}
	}

	if err := ensureFilesystemWorkspaceDir(safeRoot); err != nil {
		return "", err
	}
	return safeRoot, nil
}

func toolWorkspaceBase(ctx context.Context, deps TRPCBuilderDeps) string {
	var roots workspace.RootResolver
	if deps.Sys != nil {
		roots = biz.NewSystemSettingRootAdapter(deps.Sys)
	}
	base, err := workspace.ResolveBase(ctx, roots)
	if err != nil {
		return storage.Absolute(".")
	}
	return base
}

// containPathUnderRoot Abs+EvalSymlinks candidate and requires it under root.
// Rejects host absolute paths that escape the tenant/agent sandbox (C-04).
func containPathUnderRoot(candidate, root string) (string, error) {
	candidate = strings.TrimSpace(candidate)
	root = strings.TrimSpace(root)
	if candidate == "" {
		return "", fmt.Errorf("path is empty")
	}
	if root == "" {
		return "", fmt.Errorf("root is empty")
	}
	absCand, err := filepath.Abs(filepath.Clean(candidate))
	if err != nil {
		return "", fmt.Errorf("resolve absolute path: %w", err)
	}
	absRoot, err := filepath.Abs(filepath.Clean(root))
	if err != nil {
		return "", fmt.Errorf("resolve root: %w", err)
	}
	if !pathHasPrefixDir(absCand, absRoot) {
		return "", fmt.Errorf("path %q is outside workspace root %q", absCand, absRoot)
	}
	canonicalRoot, err := canonicalPathAllowMissing(absRoot)
	if err != nil {
		return "", fmt.Errorf("resolve workspace root: %w", err)
	}
	canonicalCandidate, err := canonicalPathAllowMissing(absCand)
	if err != nil {
		return "", fmt.Errorf("resolve candidate path: %w", err)
	}
	if !pathHasPrefixDir(canonicalCandidate, canonicalRoot) {
		return "", fmt.Errorf("path %q resolves outside workspace root %q", canonicalCandidate, canonicalRoot)
	}
	return canonicalCandidate, nil
}

func canonicalPathAllowMissing(path string) (string, error) {
	ancestor := filepath.Clean(path)
	var missing []string
	for {
		_, err := os.Lstat(ancestor)
		if err == nil {
			break
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(ancestor)
		if parent == ancestor {
			return "", fmt.Errorf("cannot resolve path %q", path)
		}
		missing = append(missing, filepath.Base(ancestor))
		ancestor = parent
	}
	resolved, err := filepath.EvalSymlinks(ancestor)
	if err != nil {
		return "", err
	}
	for i := len(missing) - 1; i >= 0; i-- {
		resolved = filepath.Join(resolved, missing[i])
	}
	return resolved, nil
}

func pathHasPrefixDir(path, root string) bool {
	path = filepath.Clean(path)
	root = filepath.Clean(root)
	sep := string(filepath.Separator)
	rootWithSep := root
	if !strings.HasSuffix(rootWithSep, sep) {
		rootWithSep += sep
	}
	pathWithSep := path
	if !strings.HasSuffix(pathWithSep, sep) {
		pathWithSep += sep
	}
	if filepath.Separator == '\\' {
		return strings.HasPrefix(strings.ToLower(pathWithSep), strings.ToLower(rootWithSep)) ||
			strings.EqualFold(path, root)
	}
	return strings.HasPrefix(pathWithSep, rootWithSep) || path == root
}

func ensureToolWorkspaceDir(dir string) error {
	return ensureFilesystemWorkspaceDir(dir)
}

func ensureFilesystemWorkspaceDir(dir string) error {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return fmt.Errorf("filesystem workspace dir is empty")
	}
	abs, err := filepath.Abs(filepath.Clean(dir))
	if err != nil {
		return fmt.Errorf("resolve %q: %w", dir, err)
	}
	dir = abs
	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		return nil
	} else if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("stat %q: %w", dir, err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("mkdir %q: %w", dir, err)
	}
	return nil
}
