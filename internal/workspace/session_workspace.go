package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SessionWorkspace describes the user-selected local library workspace bound
// to a chat session (via sessions.metadata_json.cc_workspace_lib_id /
// cc_workspace_dir). When present in context, filesystem tools operate directly
// inside RootDir and write operations go through HITL permission confirmation.
type SessionWorkspace struct {
	LibraryID string
	Name      string
	RootDir   string
}

type sessionWorkspaceCtxKey struct{}

// WithSessionWorkspace attaches a server-validated session workspace binding to ctx.
func WithSessionWorkspace(ctx context.Context, sw SessionWorkspace) context.Context {
	sw.LibraryID = strings.TrimSpace(sw.LibraryID)
	sw.Name = strings.TrimSpace(sw.Name)
	sw.RootDir = strings.TrimSpace(sw.RootDir)
	if sw.RootDir == "" {
		return ctx
	}
	sw.RootDir = filepath.Clean(sw.RootDir)
	return context.WithValue(ctx, sessionWorkspaceCtxKey{}, sw)
}

// SessionWorkspaceFromContext returns the bound session workspace if present.
func SessionWorkspaceFromContext(ctx context.Context) (SessionWorkspace, bool) {
	if ctx == nil {
		return SessionWorkspace{}, false
	}
	sw, ok := ctx.Value(sessionWorkspaceCtxKey{}).(SessionWorkspace)
	if !ok || strings.TrimSpace(sw.RootDir) == "" {
		return SessionWorkspace{}, false
	}
	return sw, true
}

// ResolveSessionSubdir validates rootPath as an existing local directory and
// optionally joins a relative sub-directory relDir, rejecting traversal outside rootPath.
func ResolveSessionSubdir(rootPath, relDir string) (string, error) {
	root := strings.TrimSpace(rootPath)
	if root == "" {
		return "", fmt.Errorf("empty workspace root path")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve workspace root: %w", err)
	}
	absRoot = filepath.Clean(absRoot)
	st, err := os.Stat(absRoot)
	if err != nil {
		return "", fmt.Errorf("stat workspace root %q: %w", absRoot, err)
	}
	if !st.IsDir() {
		return "", fmt.Errorf("workspace root %q is not a directory", absRoot)
	}

	sub := strings.TrimSpace(strings.ReplaceAll(relDir, "\\", "/"))
	sub = strings.TrimPrefix(sub, "/")
	if sub == "" || sub == "." {
		return absRoot, nil
	}
	if filepath.IsAbs(sub) || filepath.VolumeName(sub) != "" {
		return "", fmt.Errorf("invalid session workspace subdir %q", relDir)
	}
	target := filepath.Clean(filepath.Join(absRoot, filepath.FromSlash(sub)))
	rel, err := filepath.Rel(absRoot, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("session workspace subdir %q escapes root %q", relDir, absRoot)
	}
	stSub, err := os.Stat(target)
	if err != nil {
		return "", fmt.Errorf("stat workspace subdir %q: %w", target, err)
	}
	if !stSub.IsDir() {
		return "", fmt.Errorf("workspace subdir %q is not a directory", target)
	}
	return target, nil
}
