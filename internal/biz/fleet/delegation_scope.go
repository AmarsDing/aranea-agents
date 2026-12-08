package fleet

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// ResolveDelegationScope validates and normalizes relative directory scopes
// within projectRoot so non-overlapping scoped subagents can run concurrently
// in one worktree without colliding. Pass an empty requested slice for whole-repo scope;
// empty/dot/drive-relative/escaping elements inside non-empty requested are rejected (P1-7).
func ResolveDelegationScope(projectRoot string, requested []string) ([]string, error) {
	if len(requested) == 0 {
		return nil, nil
	}
	realRoot, err := filepath.EvalSymlinks(projectRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve project root: %w", err)
	}
	realRoot = filepath.Clean(realRoot)

	resolved := make([]string, 0, len(requested))
	for _, raw := range requested {
		p := strings.TrimSpace(strings.ReplaceAll(raw, `\`, `/`))
		p = strings.TrimPrefix(p, "./")
		p = strings.TrimRight(p, "/")
		if p == "" || p == "." || p == ".." {
			return nil, fmt.Errorf("scope entry %q is invalid; omit scopes for whole-project access", raw)
		}
		if filepath.IsAbs(p) || strings.HasPrefix(p, "/") || (len(p) >= 2 && p[1] == ':') {
			return nil, fmt.Errorf("scope must be relative to project root: %q", raw)
		}
		cand := filepath.Join(realRoot, filepath.FromSlash(p))
		actual, err := evalClosestExistingAncestor(cand)
		if err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(realRoot, actual)
		if err != nil || !filepath.IsLocal(rel) || rel == "." {
			return nil, fmt.Errorf("scope %q escapes project root", raw)
		}
		resolved = append(resolved, filepath.ToSlash(rel))
	}

	// Sort case-insensitively on Windows/macOS so parent paths ("src") always precede
	// nested children ("Src/sub") during collapse (P3-20).
	sort.Slice(resolved, func(i, j int) bool {
		if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
			li, lj := strings.ToLower(resolved[i]), strings.ToLower(resolved[j])
			if li != lj {
				return li < lj
			}
		}
		return resolved[i] < resolved[j]
	})
	var out []string
	for _, cur := range resolved {
		covered := false
		for _, kept := range out {
			if pathsEqualOrNested(cur, kept) {
				covered = true
				break
			}
		}
		if !covered {
			out = append(out, cur)
		}
	}
	return out, nil
}

// WritableRootsOverlap reports whether two sets of normalized relative scopes
// overlap (empty slice means whole-project exclusive write lock).
// Uses case-insensitive path comparison on Windows and macOS filesystems.
func WritableRootsOverlap(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return true
	}
	for _, pa := range a {
		for _, pb := range b {
			if pathsEqualOrNested(pa, pb) || pathsEqualOrNested(pb, pa) {
				return true
			}
		}
	}
	return false
}

func pathsEqualOrNested(child, parent string) bool {
	c, p := child, parent
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		c = strings.ToLower(c)
		p = strings.ToLower(p)
	}
	return c == p || strings.HasPrefix(c, p+"/")
}

// MidTurnAction specifies how to deliver user correction to a running subagent.
type MidTurnAction string

const (
	ActionLiveSteer         MidTurnAction = "live_steer"
	ActionInterruptRedirect MidTurnAction = "interrupt_redirect"
	ActionRejectNotRunning  MidTurnAction = "reject_not_running"
)

var supportsLiveSteer = map[string]bool{
	"codex": true, "claude": true, "opencode": true, "codebuddy": true, "deepseek": true,
}

// PlanMidTurnCorrection chooses between live steering and atomic interrupt-and-redirect.
func PlanMidTurnCorrection(agentID, status string, steerCapable bool) (MidTurnAction, error) {
	if status != StatusWorking && status != StatusNeedsInput {
		return ActionRejectNotRunning, errors.New("subagent is not currently running")
	}
	if steerCapable || supportsLiveSteer[strings.ToLower(strings.TrimSpace(agentID))] {
		return ActionLiveSteer, nil
	}
	return ActionInterruptRedirect, nil
}

func evalClosestExistingAncestor(target string) (string, error) {
	cur := filepath.Clean(target)
	var suffix []string
	for {
		if _, err := os.Lstat(cur); err == nil {
			realBase, err := filepath.EvalSymlinks(cur)
			if err != nil {
				return "", err
			}
			for i := len(suffix) - 1; i >= 0; i-- {
				realBase = filepath.Join(realBase, suffix[i])
			}
			return filepath.Clean(realBase), nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", fmt.Errorf("cannot resolve ancestor for %s", target)
		}
		suffix = append(suffix, filepath.Base(cur))
		cur = parent
	}
}
