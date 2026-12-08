package channellockdown

import (
	"fmt"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	maxSeenEvents = 10_000
	seenEventTTL  = 24 * time.Hour
)

// ChannelACLConfig defines zero-trust inbound access and quota rules for one IM binding.
type ChannelACLConfig struct {
	ChannelID     string
	Platform      string // feishu | dingtalk | wecom | slack
	TenantID      string
	AllowedUsers  map[string]bool
	AllowedPlaces map[string]bool
	AllowDirect   bool
	DailyPerUser  int
	DailyTotal    int
}

// InboundMessage is one normalized IM event from Feishu/DingTalk/WeCom/Slack.
type InboundMessage struct {
	EventID   string
	TenantID  string
	PlaceID   string
	ThreadKey string
	AskerID   string
	Direct    bool
	IsBot     bool
	Text      string
	At        time.Time
}

// IngestDecision is the deterministic outcome of the zero-trust inbound gate.
type IngestDecision struct {
	Accepted   bool   `json:"accepted"`
	Outcome    string `json:"outcome"` // accepted | dedup | dropped:bot_or_empty | dropped:tenant | refused:acl | refused:quota
	SessionKey string `json:"session_key,omitempty"`
}

// IngestGuard enforces tenant isolation, bounded dedup, ACL, bounded daily quotas,
// and per-asker thread isolation (P0-4, P1-2).
type IngestGuard struct {
	cfg      ChannelACLConfig
	mu       sync.Mutex
	seen     map[string]time.Time
	userDay  map[string]int
	totalDay map[string]int
}

// NewIngestGuard creates a zero-trust inbound gate for a channel binding.
func NewIngestGuard(cfg ChannelACLConfig) *IngestGuard {
	return &IngestGuard{
		cfg:      normalizeACLConfig(cfg),
		seen:     make(map[string]time.Time),
		userDay:  make(map[string]int),
		totalDay: make(map[string]int),
	}
}

// UpdateConfig refreshes the guard's ACL/quota configuration under g.mu while
// preserving dedup and daily quota counters so live ACL revocations take effect
// immediately without restarting or losing rate-limit state.
func (g *IngestGuard) UpdateConfig(cfg ChannelACLConfig) {
	if g == nil {
		return
	}
	norm := normalizeACLConfig(cfg)
	g.mu.Lock()
	g.cfg = norm
	g.mu.Unlock()
}

func normalizeACLConfig(cfg ChannelACLConfig) ChannelACLConfig {
	if cfg.DailyPerUser <= 0 {
		cfg.DailyPerUser = 20
	}
	if cfg.DailyTotal <= 0 {
		cfg.DailyTotal = 200
	}
	users := make(map[string]bool, len(cfg.AllowedUsers))
	for k, v := range cfg.AllowedUsers {
		if v {
			users[k] = true
		}
	}
	places := make(map[string]bool, len(cfg.AllowedPlaces))
	for k, v := range cfg.AllowedPlaces {
		if v {
			places[k] = true
		}
	}
	cfg.AllowedUsers = users
	cfg.AllowedPlaces = places
	return cfg
}

// Evaluate checks all zero-trust gates in strict order:
// tenant check runs BEFORE recording EventID in seen (prevents cross-tenant EventID poisoning).
func (g *IngestGuard) Evaluate(msg InboundMessage) IngestDecision {
	now := msg.At
	if now.IsZero() {
		now = time.Now().UTC()
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if g.cfg.TenantID != "" && msg.TenantID != g.cfg.TenantID {
		return IngestDecision{Accepted: false, Outcome: "dropped:tenant"}
	}
	if msg.IsBot || strings.TrimSpace(msg.Text) == "" {
		return IngestDecision{Accepted: false, Outcome: "dropped:bot_or_empty"}
	}
	if !g.cfg.AllowedUsers[msg.AskerID] {
		return IngestDecision{Accepted: false, Outcome: "refused:acl"}
	}
	if msg.Direct && !g.cfg.AllowDirect {
		return IngestDecision{Accepted: false, Outcome: "refused:acl"}
	}
	if !msg.Direct && !g.cfg.AllowedPlaces[msg.PlaceID] {
		return IngestDecision{Accepted: false, Outcome: "refused:acl"}
	}
	// Record EventID in seen ONLY after tenant + bot + ACL pass so unauthorized callers
	// cannot flood and evict legitimate dedup entries (P2-14).
	if msg.EventID != "" {
		if ts, exists := g.seen[msg.EventID]; exists && now.Sub(ts) < seenEventTTL {
			return IngestDecision{Accepted: false, Outcome: "dedup"}
		}
		if len(g.seen) >= maxSeenEvents {
			g.pruneSeenLocked(now)
		}
		g.seen[msg.EventID] = now
	}

	day := now.UTC().Format("2006-01-02")
	g.pruneOldDaysLocked(now.UTC())
	uKey := day + "|" + msg.AskerID
	if g.userDay[uKey] >= g.cfg.DailyPerUser || g.totalDay[day] >= g.cfg.DailyTotal {
		return IngestDecision{Accepted: false, Outcome: "refused:quota"}
	}
	g.userDay[uKey]++
	g.totalDay[day]++

	sessKey := fmt.Sprintf("%s|%s|%s", g.cfg.ChannelID, msg.ThreadKey, msg.AskerID)
	return IngestDecision{Accepted: true, Outcome: "accepted", SessionKey: sessKey}
}

func (g *IngestGuard) pruneSeenLocked(now time.Time) {
	cutoff := now.Add(-seenEventTTL)
	for id, ts := range g.seen {
		if ts.Before(cutoff) {
			delete(g.seen, id)
		}
	}
	if len(g.seen) >= maxSeenEvents {
		// Drop arbitrary oldest half if still full under burst load.
		drop := len(g.seen) / 2
		for id := range g.seen {
			delete(g.seen, id)
			drop--
			if drop <= 0 {
				break
			}
		}
	}
}

func (g *IngestGuard) pruneOldDaysLocked(nowUTC time.Time) {
	if len(g.totalDay) <= 3 {
		return
	}
	keepCutoff := nowUTC.AddDate(0, 0, -3).Format("2006-01-02")
	for d := range g.totalDay {
		if d < keepCutoff {
			delete(g.totalDay, d)
		}
	}
	for k := range g.userDay {
		if idx := strings.IndexByte(k, '|'); idx > 0 && k[:idx] < keepCutoff {
			delete(g.userDay, k)
		}
	}
}

var (
	reOutboundSecrets = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----[\s\S]{16,}?-----END [A-Z0-9 ]*PRIVATE KEY-----|\b(?:sk-(?:ant-|proj-|live-|test-)?[A-Za-z0-9_-]{16,}|(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{24,}|AKIA[0-9A-Z]{16}|xox[abprs]-[A-Za-z0-9-]{16,}|eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,})\b|\b(?:postgres|postgresql|mysql|mongodb(?:\+srv)?|redis|amqp)://[^/\s:@]+:[^/\s@]+@`)
	reFeishuTag       = regexp.MustCompile(`<([A-Za-z])`)
	reSlackBroadcast  = regexp.MustCompile(`<!(channel|here|everyone|subteam\^[^>]+)>`)
)

// SanitizeOutboundReply redacts secrets (incl. PEM keys, all GitHub token prefixes, DB URIs),
// strips host absolute paths (case-insensitively on Windows), neutralizes platform mass-mentions,
// and enforces hard character limits.
func SanitizeOutboundReply(platform, text, homeDir string, projectRoots map[string]string) (sanitized string, redacted bool) {
	out := text
	if reOutboundSecrets.MatchString(out) {
		redacted = true
		out = reOutboundSecrets.ReplaceAllString(out, "[已隐藏]")
	}
	type rootPair struct {
		name string
		root string
	}
	pairs := make([]rootPair, 0, len(projectRoots))
	for name, root := range projectRoots {
		if root != "" {
			pairs = append(pairs, rootPair{name: name, root: filepath.Clean(root)})
		}
	}
	// Replace longest/most-specific project roots first deterministically (P2-14).
	sort.Slice(pairs, func(i, j int) bool {
		if len(pairs[i].root) != len(pairs[j].root) {
			return len(pairs[i].root) > len(pairs[j].root)
		}
		return pairs[i].name < pairs[j].name
	})
	for _, p := range pairs {
		out = replaceHostPath(out, p.root, p.name)
		out = replaceHostPath(out, filepath.ToSlash(p.root), p.name)
	}
	if homeDir != "" {
		cleanHome := filepath.Clean(homeDir)
		out = replaceHostPath(out, cleanHome, "~")
		out = replaceHostPath(out, filepath.ToSlash(cleanHome), "~")
	}

	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "feishu", "lark":
		out = reFeishuTag.ReplaceAllString(out, "<\u200B$1")
	case "slack":
		out = reSlackBroadcast.ReplaceAllString(out, "&lt;!$1&gt;")
	}

	const hardLimit = 12000
	runes := []rune(out)
	if len(runes) > hardLimit {
		out = string(runes[:hardLimit]) + "\n\n[回答过长，已截断]"
	}
	return out, redacted
}

func replaceHostPath(text, pathStr, repl string) string {
	if pathStr == "" {
		return text
	}
	if runtime.GOOS == "windows" || (len(pathStr) >= 2 && pathStr[1] == ':') {
		re := regexp.MustCompile("(?i)" + regexp.QuoteMeta(pathStr))
		return re.ReplaceAllLiteralString(text, repl)
	}
	return strings.ReplaceAll(text, pathStr, repl)
}
