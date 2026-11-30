package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"aranea-agents/pkg/apierror"

	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

// ClaudeCodeSandboxConfig defines security constraints for ClaudeCode tools.
type ClaudeCodeSandboxConfig struct {
	// BaseDir restricts file operations to this directory.
	// When set, path traversal outside BaseDir is blocked.
	BaseDir string
	// ReadOnly disables shell and file mutation tools.
	ReadOnly bool
	// CommandAllowList restricts shell commands to this list.
	// An empty list disables shell execution.
	CommandAllowList []string
}

func SandboxedToolSet(ts trpctool.ToolSet, cfg ClaudeCodeSandboxConfig) trpctool.ToolSet {
	baseDir := strings.TrimSpace(cfg.BaseDir)
	if baseDir == "" {
		baseDir = "."
	}
	out := make([]trpctool.Tool, 0, len(ts.Tools(context.Background())))
	for _, tool := range ts.Tools(context.Background()) {
		decl := tool.Declaration()
		if decl == nil {
			out = append(out, tool)
			continue
		}
		name := decl.Name
		if cfg.ReadOnly && isClaudeWriteTool(name) {
			continue
		}
		if strings.EqualFold(name, "Bash") {
			if len(cfg.CommandAllowList) == 0 {
				continue
			}
			callable, ok := tool.(trpctool.CallableTool)
			if !ok {
				continue
			}
			out = append(out, &whitelistedBashTool{inner: callable, allowList: cfg.CommandAllowList, baseDir: baseDir})
			continue
		}
		if pathKey, ok := claudeFilePathKey(name); ok {
			if callable, ok := tool.(trpctool.CallableTool); ok {
				out = append(out, &guardedClaudeFileTool{inner: callable, baseDir: baseDir, pathKey: pathKey, toolName: name})
				continue
			}
		}
		out = append(out, tool)
	}
	return &sandboxedToolSet{inner: ts, tools: out}
}

func isClaudeWriteTool(name string) bool {
	switch {
	case strings.EqualFold(name, "Bash"), strings.EqualFold(name, "Write"),
		strings.EqualFold(name, "Edit"), strings.EqualFold(name, "NotebookEdit"):
		return true
	default:
		return false
	}
}

func claudeFilePathKey(name string) (string, bool) {
	switch {
	case strings.EqualFold(name, "Read"), strings.EqualFold(name, "Write"),
		strings.EqualFold(name, "Edit"):
		return "file_path", true
	case strings.EqualFold(name, "NotebookEdit"):
		return "notebook_path", true
	case strings.EqualFold(name, "Glob"), strings.EqualFold(name, "Grep"):
		return "path", true
	default:
		return "", false
	}
}

type sandboxedToolSet struct {
	inner trpctool.ToolSet
	tools []trpctool.Tool
}

func (s *sandboxedToolSet) Tools(_ context.Context) []trpctool.Tool {
	return append([]trpctool.Tool(nil), s.tools...)
}
func (s *sandboxedToolSet) Name() string { return s.inner.Name() }
func (s *sandboxedToolSet) Close() error { return s.inner.Close() }

type whitelistedBashTool struct {
	inner     trpctool.CallableTool
	allowList []string
	baseDir   string
}

func (w *whitelistedBashTool) Declaration() *trpctool.Declaration { return w.inner.Declaration() }

func (w *whitelistedBashTool) Call(ctx context.Context, args []byte) (any, error) {
	var input struct {
		Command         string `json:"command"`
		RunInBackground bool   `json:"run_in_background"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return nil, apierror.BadRequest(apierror.DomainTool, "failed to parse command arguments: "+err.Error())
	}
	if input.RunInBackground {
		return nil, apierror.Forbidden(apierror.DomainTool, "background shell execution is not allowed")
	}
	cmdName, cmdArgs, ok := parseSimpleCommand(input.Command)
	if !ok {
		return nil, apierror.Forbidden(apierror.DomainTool, "command must be a non-empty simple command without shell syntax: "+truncate(input.Command, 64))
	}
	allowed := false
	for _, entry := range w.allowList {
		if strings.TrimSpace(entry) == cmdName {
			allowed = true
			break
		}
	}
	if !allowed {
		return nil, apierror.Forbidden(apierror.DomainTool, "command not in allowlist: "+truncate(input.Command, 64))
	}
	if err := validateAllowedCommandArgs(cmdName, cmdArgs); err != nil {
		return nil, apierror.Forbidden(apierror.DomainTool, err.Error())
	}
	root, err := canonicalExistingRoot(w.baseDir)
	if err != nil {
		return nil, apierror.Forbidden(apierror.DomainTool, "shell workspace is unavailable: "+err.Error())
	}
	for _, arg := range cmdArgs {
		pathArg := arg
		if strings.HasPrefix(pathArg, "-") {
			if _, value, found := strings.Cut(pathArg, "="); found {
				pathArg = value
			} else {
				continue
			}
		}
		if _, err := resolvePathWithinRoot(root, pathArg); err != nil {
			return nil, apierror.Forbidden(apierror.DomainTool, "command argument escapes shell workspace: "+truncate(arg, 64))
		}
	}
	return w.inner.Call(ctx, args)
}

func validateAllowedCommandArgs(cmdName string, args []string) error {
	if cmdName == "env" || cmdName == "xargs" {
		return fmt.Errorf("command %q can bypass the executable allowlist", cmdName)
	}
	for _, arg := range args {
		if strings.Contains(arg, "=") {
			return fmt.Errorf("command assignments and option=value arguments are not allowed")
		}
		switch arg {
		case "-c", "--config", "--config-env", "--exec", "--exec-path", "--git-dir", "--work-tree",
			"--upload-pack", "--receive-pack", "-exec", "-execdir", "-ok", "-okdir":
			return fmt.Errorf("command argument %q can bypass workspace execution policy", truncate(arg, 64))
		}
	}
	if cmdName != "git" || len(args) == 0 {
		return nil
	}
	safeGlobal := map[string]bool{"--no-pager": true, "--no-optional-locks": true, "--literal-pathspecs": true}
	i := 0
	for i < len(args) && safeGlobal[args[i]] {
		i++
	}
	if i >= len(args) {
		return fmt.Errorf("git subcommand is required")
	}
	safeSubcommands := map[string]bool{
		"status": true, "log": true, "show": true, "diff": true, "add": true, "commit": true,
		"pull": true, "push": true, "fetch": true, "checkout": true, "switch": true, "restore": true,
		"reset": true, "merge": true, "rebase": true, "branch": true, "tag": true, "stash": true,
		"remote": true, "init": true, "clone": true, "rev-parse": true, "ls-files": true,
		"ls-tree": true, "cat-file": true, "grep": true, "describe": true, "blame": true,
	}
	if !safeSubcommands[args[i]] {
		return fmt.Errorf("git subcommand %q is not allowed", truncate(args[i], 64))
	}
	return nil
}

func parseSimpleCommand(cmd string) (string, []string, bool) {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return "", nil, false
	}
	for _, r := range cmd {
		if !isSimpleCommandRune(r) {
			return "", nil, false
		}
	}
	fields := strings.Fields(cmd)
	if len(fields) == 0 || !isSimpleCommandName(fields[0]) {
		return "", nil, false
	}
	for _, arg := range fields[1:] {
		if !isSimpleCommandArg(arg) {
			return "", nil, false
		}
	}
	return fields[0], fields[1:], true
}

func isSimpleCommandRune(r rune) bool {
	if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
		return true
	}
	return strings.ContainsRune(" _-./:=,+@%", r)
}

func isSimpleCommandName(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '.' || r == '-' {
			if i == 0 && (r == '.' || r == '-') {
				return false
			}
			continue
		}
		return false
	}
	return true
}

func isSimpleCommandArg(arg string) bool {
	if arg == "" || strings.Contains(arg, "..") || strings.ContainsAny(arg, `/\`) || strings.HasPrefix(arg, "~") {
		return false
	}
	if arg == "-c" || arg == "-C" || strings.HasPrefix(arg, "--git-dir") || strings.HasPrefix(arg, "--work-tree") ||
		strings.HasPrefix(arg, "--exec-path") || strings.HasPrefix(arg, "--namespace") || strings.HasPrefix(arg, "--config-env") {
		return false
	}
	return true
}

type guardedClaudeFileTool struct {
	inner    trpctool.CallableTool
	baseDir  string
	pathKey  string
	toolName string
}

func (g *guardedClaudeFileTool) Declaration() *trpctool.Declaration { return g.inner.Declaration() }

func (g *guardedClaudeFileTool) Call(ctx context.Context, args []byte) (any, error) {
	var input map[string]json.RawMessage
	if err := json.Unmarshal(args, &input); err != nil {
		return nil, apierror.BadRequest(apierror.DomainTool, "failed to parse file arguments: "+err.Error())
	}
	root, err := canonicalExistingRoot(g.baseDir)
	if err != nil {
		return nil, apierror.Forbidden(apierror.DomainTool, "file workspace is unavailable: "+err.Error())
	}
	rawPath := strings.TrimSpace(string(input[g.pathKey]))
	if rawPath != "" && rawPath != `""` {
		var path string
		if err := json.Unmarshal(input[g.pathKey], &path); err != nil {
			return nil, apierror.BadRequest(apierror.DomainTool, "invalid file path")
		}
		resolved, err := resolvePathWithinRoot(root, path)
		if err != nil {
			return nil, apierror.Forbidden(apierror.DomainTool, "file path escapes workspace: "+truncate(path, 64))
		}
		if strings.EqualFold(g.toolName, "Grep") {
			if err := validateSymlinkTree(resolved); err != nil {
				return nil, apierror.Forbidden(apierror.DomainTool, "search path contains an escaping symlink: "+err.Error())
			}
		}
	} else if strings.EqualFold(g.toolName, "Grep") {
		if err := validateSymlinkTree(root); err != nil {
			return nil, apierror.Forbidden(apierror.DomainTool, "search workspace contains an escaping symlink: "+err.Error())
		}
	}
	return g.inner.Call(ctx, args)
}

func canonicalExistingRoot(root string) (string, error) {
	abs, err := filepath.Abs(filepath.Clean(root))
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("resolve workspace root: %w", err)
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		if err == nil {
			err = fmt.Errorf("workspace root is not a directory")
		}
		return "", err
	}
	return resolved, nil
}

func resolvePathWithinRoot(root, raw string) (string, error) {
	root, err := canonicalExistingRoot(root)
	if err != nil {
		return "", err
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("path is empty")
	}
	candidate := raw
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(root, candidate)
	}
	candidate = filepath.Clean(candidate)
	if !pathWithinRoot(candidate, root) {
		return "", fmt.Errorf("path %q is outside workspace", raw)
	}
	ancestor := candidate
	var missing []string
	for {
		_, statErr := os.Lstat(ancestor)
		if statErr == nil {
			break
		}
		if !os.IsNotExist(statErr) {
			return "", statErr
		}
		parent := filepath.Dir(ancestor)
		if parent == ancestor {
			return "", fmt.Errorf("cannot resolve path %q", raw)
		}
		missing = append(missing, filepath.Base(ancestor))
		ancestor = parent
	}
	resolved, err := filepath.EvalSymlinks(ancestor)
	if err != nil {
		return "", fmt.Errorf("resolve path ancestor: %w", err)
	}
	for i := len(missing) - 1; i >= 0; i-- {
		resolved = filepath.Join(resolved, missing[i])
	}
	if !pathWithinRoot(resolved, root) {
		return "", fmt.Errorf("path %q resolves outside workspace", raw)
	}
	return resolved, nil
}

func pathWithinRoot(candidate, root string) bool {
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func validateSymlinkTree(root string) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&fs.ModeSymlink == 0 {
			return nil
		}
		_, err := resolvePathWithinRoot(root, path)
		return err
	})
}

func firstCommandToken(cmd string) (string, bool) {
	name, _, ok := parseSimpleCommand(cmd)
	return name, ok
}

func truncate(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "..."
}
