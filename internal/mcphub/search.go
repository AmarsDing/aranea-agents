package mcphub

import (
	"context"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// SearchTools scores enabled tools against a CJK/English query using keyword
// splitting, English -ate/-ation stemming, and CJK bigram matching.
func (h *Hub) SearchTools(query, serverFilter string) map[string]any {
	return h.SearchToolsContext(context.Background(), query, serverFilter)
}

// SearchToolsContext scores enabled static + live dynamic tools using ctx.
func (h *Hub) SearchToolsContext(ctx context.Context, query, serverFilter string) map[string]any {
	active := h.ActiveToolsContext(ctx)
	query = strings.TrimSpace(query)
	serverFilter = strings.ToLower(strings.TrimSpace(serverFilter))

	if query == "" {
		names := make([]string, 0, len(active))
		for _, t := range active {
			if serverFilter == "" || strings.EqualFold(t.Server, serverFilter) {
				names = append(names, t.RouterName())
			}
		}
		return map[string]any{"total": len(names), "tools": names}
	}

	type scored struct {
		tool  ToolSpec
		score int
	}
	keywords := extractKeywords(query)
	var matches []scored

	for _, t := range active {
		if serverFilter != "" && !strings.EqualFold(t.Server, serverFilter) {
			continue
		}
		rname := t.RouterName()
		if strings.EqualFold(query, rname) || strings.EqualFold(query, t.Name) {
			matches = append(matches, scored{tool: t, score: 1000})
			continue
		}
		s := scoreTool(t, keywords)
		if s > 0 {
			matches = append(matches, scored{tool: t, score: s})
		}
	}

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return matches[i].tool.RouterName() < matches[j].tool.RouterName()
	})

	if len(matches) == 0 {
		counts := map[string][]string{}
		for _, t := range active {
			counts[t.Server] = append(counts[t.Server], t.RouterName())
		}
		return map[string]any{
			"matched":   0,
			"message":   "no matching tools found; do not call an unrelated tool. Available servers listed below.",
			"available": counts,
		}
	}

	detailed := make([]map[string]any, 0, min(len(matches), maxFoundDetailed))
	brief := make([]map[string]any, 0, maxFoundBrief)
	for i, m := range matches {
		if i < maxFoundDetailed {
			detailed = append(detailed, formatMCPTool(m.tool))
		} else if i < maxFoundDetailed+maxFoundBrief {
			brief = append(brief, map[string]any{
				"name":    m.tool.RouterName(),
				"summary": firstClause(m.tool.Description, 120),
			})
		}
	}
	return map[string]any{"matched": len(matches), "detailed": detailed, "more": brief}
}

var stopWords = map[string]bool{
	"a": true, "an": true, "the": true, "to": true, "of": true, "in": true, "on": true, "for": true,
	"and": true, "or": true, "my": true, "me": true, "with": true, "by": true, "from": true,
}

var cjkStopRunes = map[rune]bool{
	'我': true, '帮': true, '请': true, '个': true, '一': true, '的': true, '了': true, '把': true, '给': true,
}

func extractKeywords(query string) []string {
	var out []string
	var cur strings.Builder
	flushASCII := func() {
		if cur.Len() == 0 {
			return
		}
		w := strings.ToLower(cur.String())
		cur.Reset()
		if len(w) >= 2 && !stopWords[w] {
			out = append(out, stemEnglish(w))
		}
	}
	var cjkRun []rune
	flushCJK := func() {
		if len(cjkRun) == 0 {
			return
		}
		if len(cjkRun) == 1 {
			out = append(out, string(cjkRun))
		} else {
			out = append(out, string(cjkRun))
			for i := 0; i < len(cjkRun)-1; i++ {
				out = append(out, string(cjkRun[i:i+2]))
			}
		}
		cjkRun = cjkRun[:0]
	}

	for _, r := range query {
		switch {
		case r < utf8.RuneSelf && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			flushCJK()
			cur.WriteRune(r)
		case unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r):
			flushASCII()
			if cjkStopRunes[r] {
				flushCJK()
			} else {
				cjkRun = append(cjkRun, r)
			}
		default:
			flushASCII()
			flushCJK()
		}
	}
	flushASCII()
	flushCJK()
	return dedupStrings(out)
}

func stemEnglish(w string) string {
	for _, suf := range []string{"ation", "ating", "ions", "ing", "ate", "ed", "es", "s"} {
		if len(w)-len(suf) >= 3 && strings.HasSuffix(w, suf) {
			return strings.TrimSuffix(w, suf)
		}
	}
	return w
}

func scoreTool(t ToolSpec, keywords []string) int {
	if len(keywords) == 0 {
		return 0
	}
	nameL := strings.ToLower(t.Name)
	srvL := strings.ToLower(t.Server)
	descL := strings.ToLower(t.Description)
	hasNonASCII := containsNonASCII(nameL + srvL + descL)

	counted := 0
	matched := 0
	score := 0
	for _, kw := range keywords {
		if containsNonASCII(kw) && !hasNonASCII {
			continue
		}
		counted++
		hitName := strings.Contains(nameL, kw)
		hitSrv := strings.Contains(srvL, kw)
		hitDesc := strings.Contains(descL, kw)
		if hitName || hitSrv || hitDesc {
			matched++
			if hitName {
				score += 4
			}
			if hitSrv {
				score += 3
			}
			if hitDesc {
				score += 1
			}
		}
	}
	if counted == 0 {
		return 0
	}
	if matched == 0 {
		return 0
	}
	if counted >= 3 && matched*3 < counted*2 {
		return 0
	}
	return score
}

func containsNonASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return true
		}
	}
	return false
}

func sanitizeIdent(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

// firstClause truncates on rune boundaries so multi-byte CJK text is never corrupted.
func firstClause(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	for i, r := range runes {
		if (r == '\n' || r == '。' || r == '；') && i > 0 && i < maxRunes {
			return string(runes[:i])
		}
	}
	if len(runes) > maxRunes && maxRunes > 0 {
		return string(runes[:maxRunes]) + "…"
	}
	return s
}

func dedupStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
