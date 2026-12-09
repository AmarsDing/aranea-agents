package sessionimport

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// 本机命令行会话：只读扫描 Claude Code 与 Codex 存在本机的对话记录（不读登录凭据），
// 列出最近的会话，选中一个后整理成交接说明，交给 aranea 登记的任一编码工具接着做。

// LocalSession 是本机一段命令行会话的摘要。
type LocalSession struct {
	Tool      string    `json:"tool"` // claude | codex
	NativeID  string    `json:"native_id"`
	Title     string    `json:"title"` // 第一句用户输入
	CWD       string    `json:"cwd"`
	Turns     int       `json:"turns"`
	UpdatedAt time.Time `json:"updated_at"`
	Path      string    `json:"-"` // 本机文件路径，只在服务端用
}

const (
	localTitleMax  = 80
	localScanFiles = 400 // 每个工具最多看最近这么多个文件（只按修改时间排序，不解析）
)

// LocalRoots 是两种命令行存会话的目录（可由环境变量改）。
type LocalRoots struct {
	ClaudeProjects string // ~/.claude/projects
	CodexSessions  string // ~/.codex/sessions
}

// DefaultLocalRoots 按 CLAUDE_CONFIG_DIR / CODEX_HOME 与用户目录推出会话目录。
func DefaultLocalRoots() LocalRoots {
	home, _ := os.UserHomeDir()
	claude := filepath.Join(home, ".claude")
	if d := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); d != "" {
		claude = d
	}
	codex := filepath.Join(home, ".codex")
	if d := strings.TrimSpace(os.Getenv("CODEX_HOME")); d != "" {
		codex = d
	}
	return LocalRoots{ClaudeProjects: filepath.Join(claude, "projects"), CodexSessions: filepath.Join(codex, "sessions")}
}

type fileStamp struct {
	path string
	mod  time.Time
}

func recentJSONL(root string, match func(name string) bool) []fileStamp {
	var out []fileStamp
	if root == "" {
		return nil
	}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !match(d.Name()) {
			return nil
		}
		if info, err := d.Info(); err == nil {
			out = append(out, fileStamp{path: path, mod: info.ModTime()})
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].mod.After(out[j].mod) })
	if len(out) > localScanFiles {
		out = out[:localScanFiles]
	}
	return out
}

func summarize(tool string, s ImportedSession, stamp fileStamp) (LocalSession, bool) {
	ls := LocalSession{Tool: tool, NativeID: s.NativeSessionID, CWD: s.CWD, UpdatedAt: stamp.mod, Path: stamp.path}
	for _, t := range s.Turns {
		if t.Role == "user" && ls.Title == "" {
			ls.Title = clipRunes(oneLine(t.Content), localTitleMax)
		}
		ls.Turns++
	}
	return ls, ls.Title != "" && ls.Turns > 0
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func clipRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// ListLocalSessions 列出最近的本机会话（两种工具合在一起按时间倒序），最多 limit 条。
func ListLocalSessions(roots LocalRoots, limit int) []LocalSession {
	if limit <= 0 {
		limit = 30
	}
	var out []LocalSession
	for _, f := range recentJSONL(roots.ClaudeProjects, func(n string) bool { return strings.HasSuffix(n, ".jsonl") }) {
		if len(out) >= limit*2 {
			break
		}
		id := strings.TrimSuffix(filepath.Base(f.path), ".jsonl")
		if s, err := ScanClaudeJSONL(f.path, id); err == nil {
			if ls, ok := summarize("claude", s, f); ok {
				out = append(out, ls)
			}
		}
	}
	codexCount := 0
	for _, f := range recentJSONL(roots.CodexSessions, func(n string) bool {
		return strings.HasPrefix(n, "rollout-") && strings.HasSuffix(n, ".jsonl")
	}) {
		if codexCount >= limit {
			break
		}
		if s, err := ScanCodexJSONL(f.path); err == nil {
			if ls, ok := summarize("codex", s, f); ok {
				out = append(out, ls)
				codexCount++
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// FindLocalSession 按工具与原生会话 ID 重新找到并完整解析一段本机会话。
func FindLocalSession(roots LocalRoots, tool, nativeID string) (LocalSession, ImportedSession, error) {
	nativeID = strings.TrimSpace(nativeID)
	if nativeID == "" || strings.ContainsAny(nativeID, `/\`) {
		return LocalSession{}, ImportedSession{}, errors.New("invalid session id")
	}
	switch tool {
	case "claude":
		for _, f := range recentJSONL(roots.ClaudeProjects, func(n string) bool { return n == nativeID+".jsonl" }) {
			s, err := ScanClaudeJSONL(f.path, nativeID)
			if err != nil {
				return LocalSession{}, ImportedSession{}, err
			}
			ls, _ := summarize("claude", s, f)
			return ls, s, nil
		}
	case "codex":
		for _, f := range recentJSONL(roots.CodexSessions, func(n string) bool {
			return strings.HasPrefix(n, "rollout-") && strings.HasSuffix(n, ".jsonl")
		}) {
			s, err := ScanCodexJSONL(f.path)
			if err == nil && s.NativeSessionID == nativeID {
				ls, _ := summarize("codex", s, f)
				return ls, s, nil
			}
		}
	default:
		return LocalSession{}, ImportedSession{}, errors.New("unknown tool")
	}
	return LocalSession{}, ImportedSession{}, os.ErrNotExist
}

// ScanCodexJSONL 只读解析 Codex 的会话记录（rollout-*.jsonl）：session_meta 给会话 ID 与目录，
// response_item 里的 message 是对话。Codex 自己塞进对话的环境说明（以 < 开头的整段标签）不算用户输入。
func ScanCodexJSONL(path string) (ImportedSession, error) {
	f, err := os.Open(path)
	if err != nil {
		return ImportedSession{}, err
	}
	defer f.Close()
	res := ImportedSession{Source: "codex"}
	reader := bufio.NewReaderSize(f, 64<<10)
	lineNo := 0
	for {
		line, rerr := readBoundedJSONLLine(reader, maxJSONLLineBytes)
		if len(line) > 0 {
			lineNo++
			var row struct {
				Type      string          `json:"type"`
				Timestamp string          `json:"timestamp"`
				Payload   json.RawMessage `json:"payload"`
			}
			if json.Unmarshal(line, &row) == nil && len(row.Payload) > 0 {
				switch row.Type {
				case "session_meta":
					var meta struct {
						ID  string `json:"id"`
						CWD string `json:"cwd"`
					}
					if json.Unmarshal(row.Payload, &meta) == nil {
						if res.NativeSessionID == "" {
							res.NativeSessionID = meta.ID
						}
						if res.CWD == "" {
							res.CWD = meta.CWD
						}
					}
				case "response_item":
					var item struct {
						Type    string `json:"type"`
						Role    string `json:"role"`
						Content []struct {
							Type string `json:"type"`
							Text string `json:"text"`
						} `json:"content"`
					}
					if json.Unmarshal(row.Payload, &item) == nil && item.Type == "message" && (item.Role == "user" || item.Role == "assistant") {
						var parts []string
						for _, c := range item.Content {
							if t := strings.TrimSpace(c.Text); t != "" && !(item.Role == "user" && strings.HasPrefix(t, "<")) {
								parts = append(parts, t)
							}
						}
						if text := strings.Join(parts, "\n"); text != "" {
							res.Turns = append(res.Turns, VisibleTurn{
								SourceKey:   "line:" + itoa(lineNo),
								Fingerprint: turnFingerprint(item.Role, text),
								Role:        item.Role,
								Content:     text,
								Timestamp:   row.Timestamp,
							})
						}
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
	if res.NativeSessionID == "" {
		res.NativeSessionID = strings.TrimSuffix(filepath.Base(path), ".jsonl")
	}
	return res, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// BudgetTurns 留第一句用户输入（任务的由来）和最近的若干轮，总字数不超过 maxRunes。
func BudgetTurns(turns []VisibleTurn, maxRunes int) []VisibleTurn {
	if len(turns) == 0 || maxRunes <= 0 {
		return nil
	}
	size := func(t VisibleTurn) int { return len([]rune(t.Content)) }
	first := -1
	for i, t := range turns {
		if t.Role == "user" {
			first = i
			break
		}
	}
	budget := maxRunes
	var tail []VisibleTurn
	for i := len(turns) - 1; i >= 0 && i != first; i-- {
		n := size(turns[i])
		if n > budget {
			break
		}
		budget -= n
		tail = append([]VisibleTurn{turns[i]}, tail...)
	}
	if first < 0 {
		return tail
	}
	head := turns[first]
	if r := []rune(head.Content); len(r) > maxRunes/3 {
		head.Content = string(r[:maxRunes/3]) + "…"
	}
	if len(tail) > 0 && tail[0].SourceKey == head.SourceKey {
		return tail
	}
	return append([]VisibleTurn{head}, tail...)
}
