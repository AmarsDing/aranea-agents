package sessionimport

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

const maxJSONLLineBytes = 16 << 20 // 16 MiB cap per JSONL line before skipping

// VisibleTurn is one normalized user/assistant exchange carried across CLI handoffs or imports.
type VisibleTurn struct {
	SourceKey   string `json:"source_key"`
	Fingerprint string `json:"fingerprint"`
	Role        string `json:"role"` // user | assistant
	Content     string `json:"content"`
	Timestamp   string `json:"timestamp,omitempty"`
}

// HandoffBundle packages structured visible history, git context, and target
// permission fallback when seamlessly transferring a task from one CLI to another.
type HandoffBundle struct {
	FromAgent        string        `json:"from_agent"`
	ToAgent          string        `json:"to_agent"`
	TargetPermission string        `json:"target_permission"`
	WorkspaceDir     string        `json:"workspace_dir"`
	GitBranch        string        `json:"git_branch,omitempty"`
	UserNote         string        `json:"user_note,omitempty"`
	Turns            []VisibleTurn `json:"turns"`
	MarkdownPrompt   string        `json:"markdown_prompt"`
	CreatedAt        time.Time     `json:"created_at"`
}

// MapPermissionFallback maps a requested permission mode onto the closest safe
// permission mode supported by targetAgent (NEVER escalates privilege, even for
// unknown requested modes or when targetSupported starts with "full", P0-6).
func MapPermissionFallback(requested string, targetSupported []string) string {
	req := strings.ToLower(strings.TrimSpace(requested))
	has := make(map[string]bool, len(targetSupported))
	for _, s := range targetSupported {
		if n := strings.ToLower(strings.TrimSpace(s)); n != "" {
			has[n] = true
		}
	}
	if req != "" && has[req] {
		return req
	}
	// Walk strictly downward in privilege: full -> auto_edit -> manual -> plan -> read_only.
	downgradeOrder := []string{"full", "auto_edit", "manual", "plan", "read_only"}
	start := -1
	for i, m := range downgradeOrder {
		if m == req {
			start = i
			break
		}
	}
	if start < 0 {
		// Unknown requested mode defaults conservatively to manual -> plan -> read_only (never full!).
		start = 2 // "manual"
	}
	for i := start; i < len(downgradeOrder); i++ {
		if has[downgradeOrder[i]] {
			return downgradeOrder[i]
		}
	}
	// Never escalate upward if no equal-or-lower privilege mode is supported (P0-3).
	return "read_only"
}

// BuildHandoffBundle constructs a lossless cross-CLI handoff payload (inspired by Antumi).
func BuildHandoffBundle(fromAgent, toAgent, reqPerm string, targetPerms []string, workDir, branch, userNote string, turns []VisibleTurn) HandoffBundle {
	mappedPerm := MapPermissionFallback(reqPerm, targetPerms)
	var md strings.Builder
	md.WriteString(fmt.Sprintf("# 任务移交（%s → %s）\n\n", fromAgent, toAgent))
	md.WriteString(fmt.Sprintf("- 工作目录：`%s`\n", workDir))
	if branch != "" {
		md.WriteString(fmt.Sprintf("- 当前分支：`%s`\n", branch))
	}
	md.WriteString(fmt.Sprintf("- 权限档位：`%s`\n\n", mappedPerm))
	if strings.TrimSpace(userNote) != "" {
		md.WriteString("## 补充说明\n" + strings.TrimSpace(userNote) + "\n\n")
	}
	md.WriteString("## 既有对话摘要（请先核对当前目录与 git status 再继续）\n\n")
	for i, t := range turns {
		md.WriteString(fmt.Sprintf("### %d. [%s]\n%s\n\n", i+1, t.Role, strings.TrimSpace(t.Content)))
	}
	return HandoffBundle{
		FromAgent:        fromAgent,
		ToAgent:          toAgent,
		TargetPermission: mappedPerm,
		WorkspaceDir:     workDir,
		GitBranch:        branch,
		UserNote:         userNote,
		Turns:            turns,
		MarkdownPrompt:   md.String(),
		CreatedAt:        time.Now().UTC(),
	}
}

// ImportedSession holds read-only parsed metadata and fingerprint-deduped turns from a local CLI.
type ImportedSession struct {
	Source          string        `json:"source"` // claude | codex
	NativeSessionID string        `json:"native_session_id"`
	CWD             string        `json:"cwd,omitempty"`
	Turns           []VisibleTurn `json:"turns"`
}

// ScanClaudeJSONL parses a Claude Code project JSONL session file read-only,
// skipping sidechain records and oversized (>16 MiB) lines without aborting the import (P3-3).
func ScanClaudeJSONL(path, nativeSessionID string) (ImportedSession, error) {
	f, err := os.Open(path)
	if err != nil {
		return ImportedSession{}, err
	}
	defer f.Close()

	res := ImportedSession{Source: "claude", NativeSessionID: nativeSessionID}
	reader := bufio.NewReaderSize(f, 64<<10)
	lineNo := 0
	for {
		line, rerr := readBoundedJSONLLine(reader, maxJSONLLineBytes)
		if len(line) > 0 {
			lineNo++
			var row struct {
				Type        string `json:"type"`
				UUID        string `json:"uuid"`
				CWD         string `json:"cwd"`
				IsSidechain bool   `json:"isSidechain"`
				Timestamp   string `json:"timestamp"`
				Message     struct {
					Role    string          `json:"role"`
					Content json.RawMessage `json:"content"`
				} `json:"message"`
			}
			if json.Unmarshal(line, &row) == nil && !row.IsSidechain {
				if res.CWD == "" && row.CWD != "" {
					res.CWD = row.CWD
				}
				role := row.Message.Role
				if role == "user" || role == "assistant" {
					if text := extractRawMessageText(row.Message.Content); text != "" {
						key := row.UUID
						if key == "" {
							key = fmt.Sprintf("line:%d", lineNo)
						}
						res.Turns = append(res.Turns, VisibleTurn{
							SourceKey:   key,
							Fingerprint: turnFingerprint(role, text),
							Role:        role,
							Content:     text,
							Timestamp:   row.Timestamp,
						})
					}
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return res, rerr
		}
	}
	return res, nil
}

// readBoundedJSONLLine reads one newline-terminated record; if it exceeds maxBytes,
// it drains until the next '\n' and returns nil so oversized base64 screenshots are skipped cleanly.
func readBoundedJSONLLine(r *bufio.Reader, maxBytes int) ([]byte, error) {
	var buf []byte
	oversized := false
	for {
		frag, err := r.ReadSlice('\n')
		if err == bufio.ErrBufferFull {
			if !oversized {
				if len(buf)+len(frag) > maxBytes {
					oversized = true
					buf = nil
				} else {
					buf = append(buf, frag...)
				}
			}
			continue
		}
		if !oversized && len(frag) > 0 {
			if len(buf)+len(frag) > maxBytes {
				oversized = true
				buf = nil
			} else {
				buf = append(buf, frag...)
			}
		}
		if err == io.EOF {
			if oversized {
				return nil, io.EOF
			}
			return buf, io.EOF
		}
		if err != nil {
			return nil, err
		}
		if oversized {
			return nil, nil
		}
		return buf, nil
	}
}

// MergeImportedTurns performs fingerprint-idempotent incremental merging.
func MergeImportedTurns(existing, incoming []VisibleTurn) []VisibleTurn {
	seen := make(map[string]int, len(existing))
	out := make([]VisibleTurn, len(existing))
	copy(out, existing)
	for i, t := range out {
		seen[t.SourceKey] = i
	}
	for _, inc := range incoming {
		if idx, exists := seen[inc.SourceKey]; exists {
			if out[idx].Fingerprint != inc.Fingerprint {
				out[idx] = inc
			}
			continue
		}
		seen[inc.SourceKey] = len(out)
		out = append(out, inc)
	}
	return out
}

func turnFingerprint(role, content string) string {
	sum := sha256.Sum256([]byte(role + "\x00" + content))
	return hex.EncodeToString(sum[:8])
}

func extractRawMessageText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) == nil {
		var parts []string
		for _, b := range blocks {
			if (b.Type == "" || b.Type == "text") && strings.TrimSpace(b.Text) != "" {
				parts = append(parts, strings.TrimSpace(b.Text))
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}
