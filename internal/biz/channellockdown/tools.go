package channellockdown

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	maxListEntries    = 500
	maxSearchHits     = 100
	maxSearchLineLen  = 300
	searchTimeout     = 10 * time.Second
	maxReadLines      = 400
	maxReadBytes      = 64 * 1024
	maxScanFileBytes  = 2 << 20 // 2 MiB hard streaming scan cap per ProjectRead
	maxAuditEntries   = 2000
)

// ToolAuditEntry records every allowed or rejected file access by a channel Q&A session.
type ToolAuditEntry struct {
	Tool    string    `json:"tool"`
	Target  string    `json:"target"`
	Bytes   int       `json:"bytes"`
	Allowed bool      `json:"allowed"`
	Reason  string    `json:"reason,omitempty"`
	At      time.Time `json:"at"`
}

// RestrictedProjectReader exposes strictly read-only, Git-aware, secret-hardened
// project inspection tools (project_list, project_search, project_read) for IM group Q&A.
type RestrictedProjectReader struct {
	projects map[string]string // projectName -> resolved realpath root
	mu       sync.Mutex
	audits   []ToolAuditEntry
}

// NewRestrictedProjectReader binds named Git project roots after resolving symlinks.
func NewRestrictedProjectReader(namedRoots map[string]string) (*RestrictedProjectReader, error) {
	resolved := make(map[string]string, len(namedRoots))
	for name, root := range namedRoots {
		realRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			return nil, fmt.Errorf("resolve project %s: %w", name, err)
		}
		resolved[strings.TrimSpace(name)] = filepath.Clean(realRoot)
	}
	return &RestrictedProjectReader{projects: resolved}, nil
}

// Audits returns a snapshot of all recorded tool accesses.
func (r *RestrictedProjectReader) Audits() []ToolAuditEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]ToolAuditEntry, len(r.audits))
	copy(out, r.audits)
	return out
}

func (r *RestrictedProjectReader) recordAudit(tool, target string, n int, allowed bool, reason string) {
	ent := ToolAuditEntry{Tool: tool, Target: target, Bytes: n, Allowed: allowed, Reason: reason, At: time.Now().UTC()}
	r.mu.Lock()
	if len(r.audits) >= maxAuditEntries {
		copy(r.audits, r.audits[1:])
		r.audits[len(r.audits)-1] = ent
	} else {
		r.audits = append(r.audits, ent)
	}
	r.mu.Unlock()
}

// ProjectList lists one directory level (max 500 entries), excluding secret files & .git.
func (r *RestrictedProjectReader) ProjectList(ctx context.Context, relPath string) ([]string, error) {
	relPath = strings.TrimSpace(relPath)
	if relPath == "" {
		names := make([]string, 0, len(r.projects))
		for k := range r.projects {
			names = append(names, k+"/")
		}
		sort.Strings(names)
		r.recordAudit("project_list", "/", 0, true, "")
		return names, nil
	}
	projName, root, target, err := r.resolveSafePath(relPath)
	if err != nil {
		r.recordAudit("project_list", relPath, 0, false, err.Error())
		return nil, err
	}
	allowedSet, err := gitVisibleFiles(ctx, root)
	if err != nil {
		r.recordAudit("project_list", relPath, 0, false, err.Error())
		return nil, err
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		r.recordAudit("project_list", relPath, 0, false, err.Error())
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if len(out) >= maxListEntries {
			break
		}
		childAbs := filepath.Join(target, e.Name())
		childRel, _ := filepath.Rel(root, childAbs)
		childSlash := filepath.ToSlash(childRel)
		if holdsSecret(childSlash) {
			continue
		}
		if e.IsDir() {
			if hasVisiblePrefix(allowedSet, childSlash+"/") {
				out = append(out, projName+"/"+childSlash+"/")
			}
			continue
		}
		if allowedSet[childSlash] {
			out = append(out, projName+"/"+childSlash)
		}
	}
	sort.Strings(out)
	r.recordAudit("project_list", relPath, len(out), true, "")
	return out, nil
}

// ProjectRead reads up to 400 lines / 64KB of a regular, non-ignored, non-secret UTF-8 file
// using a bounded streaming reader (max 2 MiB scanned, rune-safe truncation).
func (r *RestrictedProjectReader) ProjectRead(ctx context.Context, relPath string, startLine, endLine int) (string, error) {
	_, root, target, err := r.resolveSafePath(relPath)
	if err != nil {
		r.recordAudit("project_read", relPath, 0, false, err.Error())
		return "", err
	}
	subRel, _ := filepath.Rel(root, target)
	subSlash := filepath.ToSlash(subRel)
	if holdsSecret(subSlash) {
		r.recordAudit("project_read", relPath, 0, false, "secret_file_blocked")
		return "", errors.New("access denied: secret file")
	}
	allowedSet, err := gitVisibleFiles(ctx, root)
	if err != nil {
		r.recordAudit("project_read", relPath, 0, false, err.Error())
		return "", err
	}
	if !allowedSet[subSlash] {
		r.recordAudit("project_read", relPath, 0, false, "gitignored_or_outside")
		return "", errors.New("access denied: file is ignored or not tracked")
	}
	info, err := os.Lstat(target)
	if err != nil || !info.Mode().IsRegular() {
		r.recordAudit("project_read", relPath, 0, false, "not_regular_file")
		return "", errors.New("access denied: target must be a regular file")
	}
	f, err := os.Open(target)
	if err != nil {
		r.recordAudit("project_read", relPath, 0, false, err.Error())
		return "", err
	}
	defer f.Close()

	if startLine <= 0 {
		startLine = 1
	}
	if endLine <= 0 || endLine-startLine+1 > maxReadLines {
		endLine = startLine + maxReadLines - 1
	}

	raw, readErr := io.ReadAll(io.LimitReader(f, maxScanFileBytes))
	if readErr != nil {
		r.recordAudit("project_read", relPath, 0, false, readErr.Error())
		return "", readErr
	}
	// If truncated exactly at maxScanFileBytes, strip up to 3 trailing partial UTF-8 bytes
	// so valid multi-byte CJK files > 2 MiB are not falsely rejected as binary (P2-12).
	if len(raw) == maxScanFileBytes {
		for trim := 0; trim < 3 && len(raw) > 0 && !utf8.Valid(raw); trim++ {
			raw = raw[:len(raw)-1]
		}
	}
	if !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
		r.recordAudit("project_read", relPath, 0, false, "binary_file_rejected")
		return "", errors.New("access denied: binary or non-UTF-8 file")
	}

	reader := bufio.NewReader(bytes.NewReader(raw))
	var selected []string
	lineNo := 0
	for {
		line, rerr := reader.ReadString('\n')
		if len(line) > 0 {
			lineNo++
			line = strings.TrimSuffix(line, "\n")
			if lineNo >= startLine && lineNo <= endLine {
				selected = append(selected, line)
			}
			if lineNo >= endLine {
				break
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			r.recordAudit("project_read", relPath, 0, false, rerr.Error())
			return "", rerr
		}
	}
	slice := truncateUTF8(strings.Join(selected, "\n"), maxReadBytes)
	r.recordAudit("project_read", relPath, len(slice), true, "")
	return slice, nil
}

// ProjectSearch runs `git -c core.quotepath=false grep -n -I -i --untracked`
// without a shell and cross-checks EVERY hit against gitVisibleFiles & holdsSecret (P0-4).
func (r *RestrictedProjectReader) ProjectSearch(ctx context.Context, projectName, query string) ([]string, error) {
	root, ok := r.projects[strings.TrimSpace(projectName)]
	if !ok {
		r.recordAudit("project_search", projectName, 0, false, "unknown_project")
		return nil, fmt.Errorf("unknown project: %s", projectName)
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("query is required")
	}
	allowedSet, err := gitVisibleFiles(ctx, root)
	if err != nil {
		r.recordAudit("project_search", projectName+":"+query, 0, false, err.Error())
		return nil, err
	}
	sctx, cancel := context.WithTimeout(ctx, searchTimeout)
	defer cancel()
	cmd := exec.CommandContext(sctx, "git", "-c", "core.quotepath=false", "grep", "-n", "-I", "-i", "--untracked", "-F", "-e", query, "--", ".")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 1 {
			r.recordAudit("project_search", projectName+":"+query, 0, true, "")
			return nil, nil
		}
		r.recordAudit("project_search", projectName+":"+query, 0, false, err.Error())
		return nil, err
	}
	var hits []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		filePart := filepath.ToSlash(strings.SplitN(line, ":", 2)[0])
		if holdsSecret(filePart) || !allowedSet[filePart] {
			continue
		}
		if len([]rune(line)) > maxSearchLineLen {
			line = string([]rune(line)[:maxSearchLineLen]) + "…"
		}
		hits = append(hits, projectName+"/"+line)
		if len(hits) >= maxSearchHits {
			break
		}
	}
	r.recordAudit("project_search", projectName+":"+query, len(hits), true, "")
	return hits, nil
}

func (r *RestrictedProjectReader) resolveSafePath(relPath string) (projName, root, resolved string, err error) {
	cleaned := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(relPath)), "/")
	parts := strings.SplitN(cleaned, "/", 2)
	projName = parts[0]
	root, ok := r.projects[projName]
	if !ok {
		return "", "", "", fmt.Errorf("unknown project: %s", projName)
	}
	sub := ""
	if len(parts) == 2 {
		sub = parts[1]
	}
	candidate := filepath.Join(root, filepath.FromSlash(sub))
	realTarget, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", "", "", err
	}
	realTarget = filepath.Clean(realTarget)
	rel, err := filepath.Rel(root, realTarget)
	if err != nil || (!filepath.IsLocal(rel) && rel != ".") {
		return "", "", "", errors.New("path escapes project root")
	}
	if rel != "." && holdsSecret(filepath.ToSlash(rel)) {
		return "", "", "", errors.New("access denied: secret path")
	}
	return projName, root, realTarget, nil
}

func gitVisibleFiles(ctx context.Context, root string) (map[string]bool, error) {
	cmd := exec.CommandContext(ctx, "git", "-c", "core.quotepath=false", "ls-files", "--cached", "--others", "--exclude-standard")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files failed: %w", err)
	}
	set := make(map[string]bool)
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		line = strings.TrimSpace(filepath.ToSlash(line))
		if line != "" && !holdsSecret(line) {
			set[line] = true
		}
	}
	return set, nil
}

func hasVisiblePrefix(set map[string]bool, prefix string) bool {
	for k := range set {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	return false
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

var secretExtBlacklist = []string{
	".pem", ".key", ".p12", ".pfx", ".keystore", ".jks", ".kdbx",
}

var secretNameRegex = regexp.MustCompile(`(?i)^(\.env(\..+)?|id_rsa.*|id_ed25519.*|\.npmrc|\.netrc|\.pypirc|\.htpasswd|credentials?(\..+)?|secrets?(\..+)?)$`)

// holdsSecret blocks .git, .ssh, .aws, .gnupg, .env*, private keys, and credential files.
func holdsSecret(slashPath string) bool {
	for _, seg := range strings.Split(strings.Trim(slashPath, "/"), "/") {
		lower := strings.ToLower(seg)
		switch lower {
		case ".git", ".ssh", ".aws", ".gnupg":
			return true
		}
		if secretNameRegex.MatchString(seg) {
			return true
		}
		for _, ext := range secretExtBlacklist {
			if strings.HasSuffix(lower, ext) {
				return true
			}
		}
	}
	return false
}
