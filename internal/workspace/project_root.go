package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type projectRootCtxKey struct{}

// WithProjectRoot stores a server-derived shared Team workspace root.
func WithProjectRoot(ctx context.Context, root string) context.Context {
	return context.WithValue(ctx, projectRootCtxKey{}, strings.TrimSpace(root))
}

// ProjectRootFromContext returns the trusted shared Team workspace root, if any.
func ProjectRootFromContext(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}
	root, ok := ctx.Value(projectRootCtxKey{}).(string)
	root = strings.TrimSpace(root)
	return root, ok && root != ""
}

type RootResolver interface {
	GetRootDirectory(ctx context.Context) (string, error)
}

func ResolveBase(ctx context.Context, roots RootResolver) (string, error) {
	if value := strings.TrimSpace(os.Getenv("ARANEA_WORKSPACE_ROOT")); value != "" {
		return absoluteWorkspacePath(value), nil
	}
	if value := strings.TrimSpace(os.Getenv("WORKSPACE_ROOT")); value != "" {
		return absoluteWorkspacePath(value), nil
	}
	base := "."
	if roots != nil {
		value, err := roots.GetRootDirectory(ctx)
		if err != nil {
			return "", fmt.Errorf("resolve workspace base: %w", err)
		}
		if strings.TrimSpace(value) != "" {
			base = value
		}
	}
	return absoluteWorkspacePath(base), nil
}

func absoluteWorkspacePath(value string) string {
	value = strings.TrimSpace(value)
	if value == "~" || strings.HasPrefix(value, "~"+string(filepath.Separator)) || strings.HasPrefix(value, "~/") {
		if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
			value = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(value, "~"+string(filepath.Separator)), "~/"))
		}
	}
	if absolute, err := filepath.Abs(value); err == nil {
		return absolute
	}
	return value
}

// ValidateProjectRootIdentity also binds the persisted path to authoritative
// workspace, team and session identifiers instead of trusting its layout alone.
func ValidateProjectRootIdentity(base, workspaceID, teamKey, sessionID, root string) (string, error) {
	canonical, err := ValidateProjectRoot(root, base, workspaceID)
	if err != nil {
		return "", err
	}
	expected := filepath.Join(base, "workspace", SafePathSegment(workspaceID), "projects", SafePathSegment(teamKey), SafePathSegment(sessionID))
	canonicalExpected, err := ValidateProjectRoot(expected, base, workspaceID)
	if err != nil {
		return "", fmt.Errorf("derive expected project root: %w", err)
	}
	if canonical != canonicalExpected && !(runtime.GOOS == "windows" && strings.EqualFold(canonical, canonicalExpected)) {
		return "", fmt.Errorf("project root %q does not match team/session identity %q", canonical, canonicalExpected)
	}
	return canonical, nil
}

// SafePathSegment returns a bounded cross-platform path segment. Unsafe input
// is replaced by a deterministic digest rather than silently cleaned.
func SafePathSegment(value string) string {
	value = strings.TrimSpace(value)
	if isSafePathSegment(value) {
		return value
	}
	sum := sha256.Sum256([]byte(value))
	return "sha256-" + hex.EncodeToString(sum[:])
}

func isSafePathSegment(value string) bool {
	if strings.HasPrefix(value, "sha256-") && len(value) == 71 {
		if _, err := hex.DecodeString(strings.TrimPrefix(value, "sha256-")); err == nil {
			return true
		}
	}
	if value == "" || value == "." || value == ".." || len(value) > 64 {
		return false
	}
	for i, r := range value {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			continue
		}
		if i > 0 && (r == '-' || r == '_' || r == '.') {
			continue
		}
		return false
	}
	if strings.HasSuffix(value, ".") || strings.HasSuffix(value, " ") {
		return false
	}
	switch strings.ToUpper(value) {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return false
	}
	return true
}

// DeriveProjectRoot creates {base}/workspace/{workspaceID}/projects/{team}/{session}.
func DeriveProjectRoot(base, workspaceID, teamKey, sessionID string) (string, error) {
	base = strings.TrimSpace(base)
	if base == "" {
		return "", fmt.Errorf("workspace base is empty")
	}
	root := filepath.Join(base, "workspace", SafePathSegment(workspaceID), "projects", SafePathSegment(teamKey), SafePathSegment(sessionID))
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", fmt.Errorf("create shared project workspace: %w", err)
	}
	return ValidateProjectRoot(root, base, workspaceID)
}

// ValidateProjectRoot verifies the canonical shared-root layout and tenant ownership.
func ValidateProjectRoot(root, base, workspaceID string) (string, error) {
	root = strings.TrimSpace(root)
	base = strings.TrimSpace(base)
	if root == "" || base == "" || strings.TrimSpace(workspaceID) == "" {
		return "", fmt.Errorf("project root, base and workspace ID are required")
	}
	absRoot, err := filepath.Abs(filepath.Clean(root))
	if err != nil {
		return "", fmt.Errorf("resolve project root: %w", err)
	}
	absBase, err := filepath.Abs(filepath.Clean(base))
	if err != nil {
		return "", fmt.Errorf("resolve workspace base: %w", err)
	}
	workspaceRoot := filepath.Join(absBase, "workspace")
	if !pathWithin(workspaceRoot, absRoot) {
		return "", fmt.Errorf("project root %q is outside workspace root %q", absRoot, workspaceRoot)
	}
	canonicalWorkspaceRoot, err := canonicalPathAllowMissing(workspaceRoot)
	if err != nil {
		return "", fmt.Errorf("resolve workspace root: %w", err)
	}
	canonicalRoot, err := canonicalPathAllowMissing(absRoot)
	if err != nil {
		return "", fmt.Errorf("resolve project root: %w", err)
	}
	if !pathWithin(canonicalWorkspaceRoot, canonicalRoot) {
		return "", fmt.Errorf("project root %q resolves outside workspace root %q", canonicalRoot, canonicalWorkspaceRoot)
	}
	rel, err := filepath.Rel(canonicalWorkspaceRoot, canonicalRoot)
	if err != nil {
		return "", fmt.Errorf("resolve project root layout: %w", err)
	}
	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) != 4 || !strings.EqualFold(parts[1], "projects") {
		return "", fmt.Errorf("invalid shared project root layout: %q", rel)
	}
	expectedWorkspace := SafePathSegment(workspaceID)
	if parts[0] != expectedWorkspace || SafePathSegment(parts[2]) != parts[2] || SafePathSegment(parts[3]) != parts[3] {
		return "", fmt.Errorf("invalid shared project root segments: %q", rel)
	}
	return canonicalRoot, nil
}

func pathWithin(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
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
