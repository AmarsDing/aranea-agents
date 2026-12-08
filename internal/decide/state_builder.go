package decide

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// DefaultStateMaxTokens targets laya's sweet spot (≤2K tokens) to stay well
	// inside the P95 ≤ 200ms/turn latency budget and avoid 4K+ divergence.
	DefaultStateMaxTokens = 2048
	// HardStateMaxTokens is the hard ceiling enforced regardless of caller config.
	HardStateMaxTokens = 4096
)

// StateBuilder constructs sanitized, token-budgeted, deterministic state maps
// for System-One decision models (enforcing STATE_SCHEMA.md invariants S1-S6
// and prompt-injection defense P11).
type StateBuilder struct {
	MaxTokens int
}

// NewStateBuilder returns a StateBuilder capped at HardStateMaxTokens.
func NewStateBuilder(maxTokens int) *StateBuilder {
	if maxTokens <= 0 {
		maxTokens = DefaultStateMaxTokens
	}
	if maxTokens > HardStateMaxTokens {
		maxTokens = HardStateMaxTokens
	}
	return &StateBuilder{MaxTokens: maxTokens}
}

// injectionTagRe strips common chat-template / prompt-injection boundary tokens
// from untrusted user text, memory content, OCR text, or tool descriptions.
var injectionTagRe = regexp.MustCompile(`(?i)(<\|im_start\|>|<\|im_end\|>|<\|system\|>|<\|assistant\|>|<\|user\|>|\[INST\]|\[/INST\]|<<SYS>>|<</SYS>>)`)

// SanitizeUntrustedText cleans control characters, normalizes whitespace, and
// neutralizes boundary markers so untrusted memory/tool/OCR text cannot forge
// System-One instructions (P11).
func SanitizeUntrustedText(raw string, maxRunes int) string {
	if raw == "" {
		return ""
	}
	cleaned := injectionTagRe.ReplaceAllString(raw, " ")
	var b strings.Builder
	b.Grow(len(cleaned))
	prevSpace := false
	for _, r := range cleaned {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
		case unicode.IsControl(r) || r == '\u200b' || r == '\u200c' || r == '\u200d' || r == '\ufeff':
			continue
		default:
			if unicode.IsSpace(r) {
				if !prevSpace {
					b.WriteByte(' ')
					prevSpace = true
				}
			} else {
				b.WriteRune(r)
				prevSpace = false
			}
		}
	}
	out := strings.TrimSpace(b.String())
	if maxRunes > 0 && utf8.RuneCountInString(out) > maxRunes {
		runes := []rune(out)
		if maxRunes > 1 {
			out = string(runes[:maxRunes-1]) + "…"
		} else {
			out = string(runes[:maxRunes])
		}
	}
	return out
}

// EstimateTokens approximates token count conservatively for mixed CJK/EN text
// (1 CJK rune ≈ 1 token, ~3.5 ASCII chars ≈ 1 token).
func EstimateTokens(s string) int {
	if s == "" {
		return 0
	}
	var cjk, ascii int
	for _, r := range s {
		if r > 0x7f {
			cjk++
		} else {
			ascii++
		}
	}
	return cjk + (ascii+3)/4
}

// BuildSlotState assembles a sanitized, budget-bounded state map from ordered
// named slots. Absent/empty slots are omitted (never fabricated). Slots earlier
// in priorityOrder keep their full share before lower-priority slots are trimmed.
func (sb *StateBuilder) BuildSlotState(slots map[string]any, priorityOrder []string) map[string]any {
	budget := DefaultStateMaxTokens
	if sb != nil && sb.MaxTokens > 0 {
		budget = sb.MaxTokens
	}
	if budget > HardStateMaxTokens {
		budget = HardStateMaxTokens
	}
	order := orderedSlotKeys(slots, priorityOrder)
	out := make(map[string]any, len(order))
	used := 0
	for _, key := range order {
		val, ok := slots[key]
		if !ok || val == nil {
			continue
		}
		remaining := budget - used
		if remaining <= 16 {
			break
		}
		sanitized, tokens, keep := sanitizeSlotValue(val, remaining)
		if !keep {
			continue
		}
		out[key] = sanitized
		used += tokens
	}
	return out
}

// AdjudicationCandidateSlot is the strongly typed new_memory slot fed to
// consolidation_adjudicate (precomputed lexical guards per T2/W13-W15).
type AdjudicationCandidateSlot struct {
	Statement      string `json:"statement"`
	FactKind       string `json:"fact_kind"`
	Modality       string `json:"modality,omitempty"`
	HasUpdateCue   bool   `json:"has_update_cue"`
	IsHypothetical bool   `json:"is_hypothetical"`
	SlotKey        string `json:"slot_key,omitempty"`
}

// AdjudicationNeighborSlot is one candidate neighbor shown to the decider.
// Note: raw FactID is intentionally excluded from model input (STATE_SCHEMA S4).
type AdjudicationNeighborSlot struct {
	Ordinal   int     `json:"ordinal"`
	Statement string  `json:"statement"`
	FactKind  string  `json:"fact_kind"`
	Score     float64 `json:"score,omitempty"`
}

// BuildAdjudicationState builds a sanitized, deterministic state for the
// consolidation_adjudicate question (up to 5 neighbors per P8 funnel rule).
func (sb *StateBuilder) BuildAdjudicationState(cand AdjudicationCandidateSlot, neighbors []AdjudicationNeighborSlot) map[string]any {
	cleanCand := map[string]any{
		"statement":       SanitizeUntrustedText(cand.Statement, 400),
		"fact_kind":       SanitizeUntrustedText(cand.FactKind, 48),
		"has_update_cue":  cand.HasUpdateCue,
		"is_hypothetical": cand.IsHypothetical,
	}
	if m := SanitizeUntrustedText(cand.Modality, 32); m != "" {
		cleanCand["modality"] = m
	}
	if sk := SanitizeUntrustedText(cand.SlotKey, 64); sk != "" {
		cleanCand["slot_key"] = sk
	}

	limit := len(neighbors)
	if limit > 5 {
		limit = 5
	}
	cleanNeighbors := make([]map[string]any, 0, limit)
	for i := 0; i < limit; i++ {
		n := neighbors[i]
		stmt := SanitizeUntrustedText(n.Statement, 320)
		if stmt == "" {
			continue
		}
		cleanNeighbors = append(cleanNeighbors, map[string]any{
			"ordinal":   i,
			"statement": stmt,
			"fact_kind": SanitizeUntrustedText(n.FactKind, 48),
			"score":     n.Score,
		})
	}
	raw := map[string]any{
		"new_memory": cleanCand,
	}
	if len(cleanNeighbors) > 0 {
		raw["neighbors"] = cleanNeighbors
	}
	return sb.BuildSlotState(raw, []string{"new_memory", "neighbors"})
}

// MarshalDeterministicState encodes a state map to canonical JSON with sorted keys.
func MarshalDeterministicState(state map[string]any) ([]byte, error) {
	return json.Marshal(state)
}

func orderedSlotKeys(slots map[string]any, priority []string) []string {
	seen := make(map[string]struct{}, len(slots))
	order := make([]string, 0, len(slots))
	for _, k := range priority {
		if _, ok := slots[k]; ok {
			if _, dup := seen[k]; !dup {
				seen[k] = struct{}{}
				order = append(order, k)
			}
		}
	}
	var rest []string
	for k := range slots {
		if _, dup := seen[k]; !dup {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	return append(order, rest...)
}

// TruncateToTokenBudget trims a sanitized string so EstimateTokens(out) <= maxTokens.
func TruncateToTokenBudget(s string, maxTokens int) string {
	if s == "" || maxTokens <= 0 {
		return ""
	}
	if EstimateTokens(s) <= maxTokens {
		return s
	}
	runes := []rune(s)
	// Binary search largest prefix within maxTokens (reserve 1 token for "…").
	target := maxTokens - 1
	if target < 1 {
		target = 1
	}
	lo, hi := 0, len(runes)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if EstimateTokens(string(runes[:mid])) <= target {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	if lo == 0 {
		return ""
	}
	return string(runes[:lo]) + "…"
}

func sanitizeSlotValue(val any, tokenBudget int) (any, int, bool) {
	if tokenBudget <= 0 {
		return nil, 0, false
	}
	switch t := val.(type) {
	case string:
		s := TruncateToTokenBudget(SanitizeUntrustedText(t, 0), tokenBudget)
		if s == "" {
			return nil, 0, false
		}
		return s, EstimateTokens(s), true
	case []string:
		if len(t) == 0 {
			return nil, 0, false
		}
		out := make([]string, 0, len(t))
		used := 0
		for _, item := range t {
			rem := tokenBudget - used
			if rem <= 4 {
				break
			}
			s := TruncateToTokenBudget(SanitizeUntrustedText(item, 0), rem)
			if s == "" {
				continue
			}
			out = append(out, s)
			used += EstimateTokens(s) + 1
		}
		if len(out) == 0 {
			return nil, 0, false
		}
		return out, used, true
	case map[string]any:
		if len(t) == 0 {
			return nil, 0, false
		}
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make(map[string]any, len(t))
		used := 0
		for _, k := range keys {
			keyCost := EstimateTokens(k) + 2
			rem := tokenBudget - used - keyCost
			if rem <= 2 {
				break
			}
			sv, tok, keep := sanitizeSlotValue(t[k], rem)
			if !keep {
				continue
			}
			out[k] = sv
			used += keyCost + tok
		}
		if len(out) == 0 {
			return nil, 0, false
		}
		return out, used, true
	case []map[string]any:
		if len(t) == 0 {
			return nil, 0, false
		}
		out := make([]map[string]any, 0, len(t))
		used := 0
		for _, m := range t {
			rem := tokenBudget - used
			if rem <= 8 {
				break
			}
			sv, tok, keep := sanitizeSlotValue(m, rem)
			if !keep {
				continue
			}
			if sm, ok := sv.(map[string]any); ok {
				out = append(out, sm)
				used += tok + 2
			}
		}
		if len(out) == 0 {
			return nil, 0, false
		}
		return out, used, true
	default:
		b, err := json.Marshal(t)
		if err != nil {
			return nil, 0, false
		}
		tok := EstimateTokens(string(b))
		if tok > tokenBudget {
			return nil, 0, false
		}
		return t, tok, true
	}
}
