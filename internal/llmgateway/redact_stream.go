package llmgateway

import (
	"encoding/json"
	"html"
	"net/url"
	"strings"
)

// Restore replaces placeholders strictly belonging to scopeKey back to their original values.
// Placeholders from other tenants/scopes are never resolved (prevents cross-tenant oracle).
func (r *Redactor) Restore(scopeKey, text string) string {
	return r.restoreInternal(scopeKey, text, false)
}

// RestoreJSONStringFragment restores placeholders inside an incomplete JSON string
// fragment (e.g. streamed tool_call partial_json), JSON-escaping restored secrets so
// quotes, backslashes, and newlines never corrupt JSON syntax (P1-5).
func (r *Redactor) RestoreJSONStringFragment(scopeKey, text string) string {
	return r.restoreInternal(scopeKey, text, true)
}

func (r *Redactor) restoreInternal(scopeKey, text string, jsonEscape bool) string {
	if r == nil || text == "" {
		return text
	}
	scopeKey = normalizeScopeKey(scopeKey)
	return rePlaceholder.ReplaceAllStringFunc(text, func(match string) string {
		sub := rePlaceholder.FindStringSubmatch(match)
		if len(sub) < 5 {
			return match
		}
		var key string
		mode := 0
		switch {
		case sub[1] != "":
			key, mode = sub[1], 1
		case sub[2] != "":
			key, mode = sub[2], 2 // percent-encoded
		case sub[3] != "":
			key, mode = sub[3], 3 // markdown escaped
		case sub[4] != "":
			key, mode = sub[4], 4 // HTML entity
		default:
			return match
		}
		raw, ok := r.lookupToken(scopeKey, "{{"+key+"}}")
		if !ok {
			return match
		}
		var out string
		switch mode {
		case 2:
			out = url.PathEscape(raw)
		case 4:
			out = html.EscapeString(raw)
		default:
			out = raw
		}
		if jsonEscape {
			return jsonEscapeInnerString(out)
		}
		return out
	})
}

func jsonEscapeInnerString(s string) string {
	b, err := json.Marshal(s)
	if err != nil || len(b) < 2 {
		return s
	}
	return string(b[1 : len(b)-1])
}

// RestoreToolArguments restores placeholders inside JSON tool arguments safely
// via structured JSON traversal so quotes/backslashes/newlines inside secrets
// never corrupt valid JSON (fixes P1-1 #7).
func (r *Redactor) RestoreToolArguments(scopeKey string, raw json.RawMessage) json.RawMessage {
	if r == nil || len(raw) == 0 {
		return raw
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return json.RawMessage(r.Restore(scopeKey, string(raw)))
	}
	restored := r.walkRestoreJSON(normalizeScopeKey(scopeKey), decoded)
	out, err := json.Marshal(restored)
	if err != nil {
		return raw
	}
	return out
}

func (r *Redactor) walkRestoreJSON(scopeKey string, v any) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, child := range val {
			out[k] = r.walkRestoreJSON(scopeKey, child)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, child := range val {
			out[i] = r.walkRestoreJSON(scopeKey, child)
		}
		return out
	case string:
		return r.Restore(scopeKey, val)
	default:
		return v
	}
}

func (r *Redactor) lookupToken(scopeKey, token string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.scopes[scopeKey]
	if !ok {
		return "", false
	}
	raw, exists := v.tokenToVal[token]
	return raw, exists
}

// StreamRestorer restores placeholders that may be split arbitrarily across SSE chunks.
type StreamRestorer struct {
	r          *Redactor
	scopeKey   string
	tail       string
	jsonEscape bool
}

// NewStreamRestorer creates a tenant-scoped streaming placeholder restorer.
func (r *Redactor) NewStreamRestorer(scopeKey string) *StreamRestorer {
	return &StreamRestorer{r: r, scopeKey: normalizeScopeKey(scopeKey)}
}

// NewJSONStringStreamRestorer creates a streaming restorer for partial JSON tool-call
// argument fragments, JSON-escaping restored secrets to preserve valid JSON syntax.
func (r *Redactor) NewJSONStringStreamRestorer(scopeKey string) *StreamRestorer {
	return &StreamRestorer{r: r, scopeKey: normalizeScopeKey(scopeKey), jsonEscape: true}
}

// Push feeds the next incremental text delta and returns the safely restored prefix.
func (sr *StreamRestorer) Push(delta string) string {
	if sr == nil || sr.r == nil {
		return delta
	}
	combined := sr.r.restoreInternal(sr.scopeKey, sr.tail+delta, sr.jsonEscape)
	cut := partialPlaceholderTail(combined)
	if cut < len(combined) {
		sr.tail = combined[cut:]
		return combined[:cut]
	}
	sr.tail = ""
	return combined
}

// Flush emits any remaining buffered tail at stream completion.
func (sr *StreamRestorer) Flush() string {
	if sr == nil || sr.tail == "" {
		return ""
	}
	out := sr.r.restoreInternal(sr.scopeKey, sr.tail, sr.jsonEscape)
	sr.tail = ""
	return out
}

// openingPrefixes covers every partial opening prefix (including %7, &#123, \{, etc.)
// so arbitrary SSE chunk splits never leak half an opening marker.
var openingMarkers = []string{"{{", "%7B%7B", "%7b%7b", `\{\{`, "&#123;&#123;"}

func partialPlaceholderTail(s string) int {
	const maxLookback = 96 // enough for 128-bit placeholder + encoded braces
	start := len(s) - maxLookback
	if start < 0 {
		start = 0
	}
	tail := s[start:]
	earliest := len(s)
	for _, mk := range openingMarkers {
		if idx := strings.LastIndex(tail, mk); idx >= 0 {
			abs := start + idx
			rest := s[abs:]
			if !strings.Contains(rest, "}}") && !strings.Contains(rest, "%7D%7D") && !strings.Contains(rest, "%7d%7d") && !strings.Contains(rest, `\}\}`) && !strings.Contains(rest, "&#125;&#125;") {
				if abs < earliest {
					earliest = abs
				}
			}
		}
	}
	if earliest < len(s) {
		return earliest
	}
	// Check if s ends with any strict proper prefix of any opening marker.
	for _, mk := range openingMarkers {
		for plen := len(mk) - 1; plen >= 1; plen-- {
			if strings.HasSuffix(s, mk[:plen]) {
				cut := len(s) - plen
				if cut < earliest {
					earliest = cut
				}
				break
			}
		}
	}
	return earliest
}

func (r *Redactor) applyScopedKnownSecrets(scopeKey, text string, hits *[]RedactHit, usedTokens *[]string) (string, uint64) {
	r.mu.Lock()
	var pairs []lruEntry
	var observedVersion uint64
	if v, ok := r.scopes[scopeKey]; ok {
		observedVersion = v.version
		for e := v.lru.Front(); e != nil && len(pairs) < maxKnownScanPerScope; e = e.Next() {
			ent := e.Value.(*lruEntry)
			if len(ent.raw) >= minKnownSecretLen {
				pairs = append(pairs, *ent)
			}
		}
	}
	r.mu.Unlock()

	out := text
	for _, p := range pairs {
		if strings.Contains(out, p.raw) {
			replaced, changed := replaceOutsidePlaceholders(out, p.raw, p.token)
			if changed {
				out = replaced
				*usedTokens = append(*usedTokens, p.token)
				*hits = append(*hits, summarizeHit(p.kind, p.token, p.raw))
			}
		}
	}
	return out, observedVersion
}

// containsOutsidePlaceholders checks whether raw appears anywhere outside
// existing {{KIND_<32hex>}} placeholder spans (P3-3 / Pass 5 P3).
func containsOutsidePlaceholders(text, raw string) bool {
	if raw == "" || !strings.Contains(text, raw) {
		return false
	}
	locs := rePlaceholder.FindAllStringIndex(text, -1)
	if len(locs) == 0 {
		return true
	}
	cursor := 0
	for _, loc := range locs {
		if strings.Contains(text[cursor:loc[0]], raw) {
			return true
		}
		cursor = loc[1]
	}
	return strings.Contains(text[cursor:], raw)
}

// replaceOutsidePlaceholders replaces occurrences of raw with token only in spans
// outside existing {{KIND_<32hex>}} placeholders so a learned secret matching part
// of placeholder syntax can never corrupt emitted placeholders (P3-3).
func replaceOutsidePlaceholders(text, raw, token string) (string, bool) {
	locs := rePlaceholder.FindAllStringIndex(text, -1)
	if len(locs) == 0 {
		if !strings.Contains(text, raw) {
			return text, false
		}
		return strings.ReplaceAll(text, raw, token), true
	}
	var b strings.Builder
	b.Grow(len(text))
	cursor := 0
	changed := false
	for _, loc := range locs {
		seg := text[cursor:loc[0]]
		if strings.Contains(seg, raw) {
			b.WriteString(strings.ReplaceAll(seg, raw, token))
			changed = true
		} else {
			b.WriteString(seg)
		}
		b.WriteString(text[loc[0]:loc[1]])
		cursor = loc[1]
	}
	tail := text[cursor:]
	if strings.Contains(tail, raw) {
		b.WriteString(strings.ReplaceAll(tail, raw, token))
		changed = true
	} else {
		b.WriteString(tail)
	}
	if !changed {
		return text, false
	}
	return b.String(), true
}

func (r *Redactor) evictScopeLocked(old *scopeVault) {
	if old == nil {
		return
	}
	delete(r.scopes, old.scopeKey)
	if old.globalElem != nil {
		r.scopeLRU.Remove(old.globalElem)
	}
	if tl := r.tenantLRU[old.tenant]; tl != nil {
		if old.tenantElem != nil {
			tl.Remove(old.tenantElem)
		}
		if tl.Len() == 0 {
			delete(r.tenantLRU, old.tenant)
		}
	}
}

func deletePrefixLocked(v *scopeVault, text string) {
	delete(v.prefixCache, text)
	for i, k := range v.prefixOrder {
		if k == text {
			v.prefixOrder = append(v.prefixOrder[:i], v.prefixOrder[i+1:]...)
			break
		}
	}
}

func scopeTenant(scopeKey string) string {
	if idx := strings.IndexByte(scopeKey, '|'); idx > 0 {
		return scopeKey[:idx]
	}
	return scopeKey
}

func (r *Redactor) lookupLivePrefix(scopeKey, text string) (string, int, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.scopes[scopeKey]
	if !ok {
		return "", 0, false
	}
	ent, ok := v.prefixCache[text]
	if !ok {
		return "", 0, false
	}
	// Invalidate cached prefix whenever new secrets were learned in this scope (P2-11, P3-2).
	if ent.version != v.version {
		deletePrefixLocked(v, text)
		return "", 0, false
	}
	for _, tok := range ent.tokens {
		if _, live := v.tokenToVal[tok]; !live {
			deletePrefixLocked(v, text)
			return "", 0, false
		}
	}
	return ent.masked, ent.hitsCount, true
}

func (r *Redactor) storePrefix(scopeKey, text string, ent prefixCacheEntry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, exists := r.scopes[scopeKey]
	if !exists {
		// Do not allocate a scope vault solely for 0-secret traffic (prevents scope LRU flooding, P3-3).
		if len(ent.tokens) == 0 {
			return
		}
		v = r.getOrCreateScopeLocked(scopeKey)
	}
	// Skip caching if another goroutine learned new secrets in this scope while we scanned (P2-1).
	if v.version != ent.version {
		return
	}
	if _, cached := v.prefixCache[text]; !cached {
		if len(v.prefixOrder) >= maxPrefixCachePerScope {
			evict := v.prefixOrder[0]
			v.prefixOrder = v.prefixOrder[1:]
			delete(v.prefixCache, evict)
		}
		v.prefixOrder = append(v.prefixOrder, text)
	}
	v.prefixCache[text] = ent
}

func (r *Redactor) isExcluded(raw string) bool {
	return r.neverSet[raw] || reUUID.MatchString(raw) || reHexDigest.MatchString(raw)
}

func normalizeScopeKey(k string) string {
	k = strings.TrimSpace(k)
	if k == "" {
		return "default"
	}
	return k
}

func isSecretFieldName(name string) bool {
	k := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(name, "-", "_")))
	return k != "" && !nonSecretFieldExclusions[k] && secretFieldNames[k]
}

func isExampleEmail(email string) bool {
	lower := strings.ToLower(email)
	return strings.HasSuffix(lower, "@example.com") ||
		strings.HasSuffix(lower, "@example.org") ||
		strings.HasSuffix(lower, ".test") ||
		strings.HasSuffix(lower, ".invalid")
}

func summarizeHit(kind, placeholder, raw string) RedactHit {
	prefix := raw
	if len(prefix) > 4 {
		prefix = prefix[:4] + "…"
	}
	return RedactHit{Kind: kind, Placeholder: placeholder, Prefix: prefix, Length: len(raw)}
}

func stripNonDigits(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func luhnValid(digits string) bool {
	sum := 0
	alt := false
	for i := len(digits) - 1; i >= 0; i-- {
		n := int(digits[i] - '0')
		if alt {
			n *= 2
			if n > 9 {
				n -= 9
			}
		}
		sum += n
		alt = !alt
	}
	return sum%10 == 0
}
