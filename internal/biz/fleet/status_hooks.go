package fleet

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const hookAuthoritativeTTL = 30 * time.Second

// HookStatusSignal is an explicit lifecycle signal reported directly by a
// managed CLI hook (Claude Code / Codex / OpenCode / ACP) instead of relying
// on heuristic PTY tail scraping.
type HookStatusSignal struct {
	Status string    `json:"status"` // working | needs_input | done | idle | exited
	Detail string    `json:"detail,omitempty"`
	Source string    `json:"source,omitempty"`
	At     time.Time `json:"at"`
}

// ReportHookStatus applies an authenticated agent hook signal to the session
// identified by its per-terminal token, keeping hook status authoritative over
// heuristic PTY tick() inference without clobbering s.title or resurrecting exited sessions.
func (u *Usecase) ReportHookStatus(token, status, detail string) (TerminalInfo, error) {
	u.mu.Lock()
	s := u.byToken[strings.TrimSpace(token)]
	u.mu.Unlock()
	if s == nil {
		return TerminalInfo{}, fmt.Errorf("invalid terminal token")
	}

	mapped, ok := normalizeHookStatus(status)
	if !ok {
		return TerminalInfo{}, fmt.Errorf("unsupported hook status: %q", status)
	}

	now := time.Now()
	s.mu.Lock()
	if s.exited {
		s.mu.Unlock()
		return s.Info(), nil
	}
	old := s.status
	changed := old != mapped
	s.status = mapped
	if changed {
		s.statusChangedAt = now
	}
	s.lastOutput = now
	if mapped == StatusExited {
		s.exited = true
		s.hookAuthoritativeUntil = time.Time{}
	} else {
		s.hookAuthoritativeUntil = now.Add(hookAuthoritativeTTL)
	}
	if d := strings.TrimSpace(detail); d != "" {
		s.statusDetail = d
	}
	s.mu.Unlock()

	if changed && s.onStatus != nil {
		s.onStatus(s, old, mapped)
	}
	return s.Info(), nil
}

// WriteHookEndpointFiles persists the validated live Aranea hook callback URL
// (POSIX endpoint.env and Windows endpoint.cmd) atomically using unique temp files.
func WriteHookEndpointFiles(runtimeDir, serverURL string) error {
	if strings.TrimSpace(runtimeDir) == "" || strings.TrimSpace(serverURL) == "" {
		return nil
	}
	endpoint, err := validateHookEndpointURL(serverURL)
	if err != nil {
		return err
	}
	hookDir := filepath.Join(runtimeDir, "agent-hooks")
	if err := os.MkdirAll(hookDir, 0o700); err != nil {
		return err
	}
	envBody := fmt.Sprintf("export ARANEA_FLEET_URL='%s'\n", strings.ReplaceAll(endpoint, "'", `'\''`))
	cmdBody := fmt.Sprintf("@set \"ARANEA_FLEET_URL=%s\"\r\n", endpoint)

	if err := atomicWriteFile(filepath.Join(hookDir, "endpoint.env"), []byte(envBody), 0o600); err != nil {
		return err
	}
	return atomicWriteFile(filepath.Join(hookDir, "endpoint.cmd"), []byte(cmdBody), 0o600)
}

func validateHookEndpointURL(serverURL string) (string, error) {
	raw := strings.TrimRight(strings.TrimSpace(serverURL), "/")
	if strings.ContainsAny(raw, "\r\n\x00\"'`$&|;%!^<>()") {
		return "", fmt.Errorf("invalid characters in hook server URL")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("hook server URL must be valid http/https URL")
	}
	return raw + "/v1/fleet/cli", nil
}

func normalizeHookStatus(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "working", "running", "busy", "in_progress":
		return StatusWorking, true
	case "waiting", "waiting_approval", "needs_input", "needs_approval", "permission":
		return StatusNeedsInput, true
	case "done", "completed", "finished":
		return StatusDone, true
	case "idle", "ready":
		return StatusIdle, true
	case "exited", "stopped":
		return StatusExited, true
	default:
		return "", false
	}
}

func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".hook-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Chmod(perm); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
