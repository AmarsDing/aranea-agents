package llmgateway

import (
	"context"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// ModelMapMiddleware aliases logical model names and restores the alias in both
// non-streaming responses and streaming chunks.
type ModelMapMiddleware struct {
	BaseMiddleware
	Mapping map[string]string
}

func (m *ModelMapMiddleware) Name() string { return "model-map" }

func (m *ModelMapMiddleware) OnRequest(_ context.Context, req *CanonicalRequest, mctx *MiddlewareContext) (*CanonicalRequest, error) {
	if mapped, ok := m.Mapping[req.Model]; ok && mapped != "" {
		mctx.SetState("model-map:orig", req.Model)
		mctx.SetState("model-map:trusted_target", mapped)
		cp := *req
		cp.Model = mapped
		return &cp, nil
	}
	return req, nil
}

func (m *ModelMapMiddleware) OnEvent(_ context.Context, ch StreamChunk, mctx *MiddlewareContext) (StreamChunk, bool, error) {
	if v, ok := mctx.GetState("model-map:orig"); ok {
		if orig, _ := v.(string); orig != "" {
			ch.Model = orig
		}
	}
	return ch, true, nil
}

func (m *ModelMapMiddleware) OnResponse(_ context.Context, resp *CanonicalResponse, mctx *MiddlewareContext) (*CanonicalResponse, error) {
	if v, ok := mctx.GetState("model-map:orig"); ok {
		if orig, _ := v.(string); orig != "" {
			cp := *resp
			cp.Model = orig
			return &cp, nil
		}
	}
	return resp, nil
}

// SystemPromptMiddleware prepends organization governance instructions.
type SystemPromptMiddleware struct {
	BaseMiddleware
	Prefix      string
	AgentFilter string
}

func (m *SystemPromptMiddleware) Name() string { return "system-prompt" }

func (m *SystemPromptMiddleware) OnRequest(_ context.Context, req *CanonicalRequest, mctx *MiddlewareContext) (*CanonicalRequest, error) {
	if strings.TrimSpace(m.Prefix) == "" {
		return req, nil
	}
	if m.AgentFilter != "" && mctx != nil && mctx.ClientAgent != m.AgentFilter {
		return req, nil
	}
	cp := *req
	if cp.System == "" {
		cp.System = m.Prefix
	} else {
		cp.System = m.Prefix + "\n\n" + cp.System
	}
	return &cp, nil
}

// WordGuardMiddleware rejects prohibited words in inputs (System, Messages, ToolCalls)
// and masks them case-insensitively with a pre-compiled regex + streaming tail buffer (P2-10).
type WordGuardMiddleware struct {
	BaseMiddleware
	BlockedWords []string
	RejectInput  bool

	mu          sync.Mutex
	compiledKey string
	compiledRe  *regexp.Regexp
	maxWordLen  int
}

func (m *WordGuardMiddleware) Name() string { return "word-guard" }

func (m *WordGuardMiddleware) compiled() (*regexp.Regexp, int) {
	if len(m.BlockedWords) == 0 {
		return nil, 0
	}
	key := strings.Join(m.BlockedWords, "\x00")
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.compiledKey == key && m.compiledRe != nil {
		return m.compiledRe, m.maxWordLen
	}
	words := make([]string, 0, len(m.BlockedWords))
	maxLen := 0
	for _, w := range m.BlockedWords {
		if w == "" {
			continue
		}
		if len(w) > maxLen {
			maxLen = len(w)
		}
		words = append(words, w)
	}
	if len(words) == 0 {
		return nil, 0
	}
	// Sort longest-first so Go RE2 leftmost-first alternation masks "secret_token"
	// before its prefix "secret" (P3-1).
	sort.Slice(words, func(i, j int) bool {
		if len(words[i]) != len(words[j]) {
			return len(words[i]) > len(words[j])
		}
		return words[i] < words[j]
	})
	parts := make([]string, 0, len(words))
	for _, w := range words {
		parts = append(parts, regexp.QuoteMeta(w))
	}
	m.compiledRe = regexp.MustCompile("(?i)(?:" + strings.Join(parts, "|") + ")")
	m.maxWordLen = maxLen
	m.compiledKey = key
	return m.compiledRe, m.maxWordLen
}

func (m *WordGuardMiddleware) containsBlocked(text string) bool {
	if text == "" {
		return false
	}
	re, _ := m.compiled()
	return re != nil && re.MatchString(text)
}

func (m *WordGuardMiddleware) maskBlocked(text string) string {
	if text == "" {
		return text
	}
	re, _ := m.compiled()
	if re == nil {
		return text
	}
	return re.ReplaceAllString(text, "[REDACTED]")
}

func (m *WordGuardMiddleware) OnRequest(_ context.Context, req *CanonicalRequest, _ *MiddlewareContext) (*CanonicalRequest, error) {
	if !m.RejectInput || len(m.BlockedWords) == 0 || req == nil {
		return req, nil
	}
	if m.containsBlocked(req.System) {
		return nil, &RejectError{Status: 403, Message: "request blocked by word-guard policy"}
	}
	for _, msg := range req.Messages {
		if m.containsBlocked(msg.Content) {
			return nil, &RejectError{Status: 403, Message: "request blocked by word-guard policy"}
		}
		for _, tc := range msg.ToolCalls {
			if m.containsBlocked(string(tc.Arguments)) {
				return nil, &RejectError{Status: 403, Message: "request blocked by word-guard policy"}
			}
		}
	}
	return req, nil
}

type wordGuardStreamState struct {
	mu         sync.Mutex
	textTail   string
	reasonTail string
	toolTails  map[int]string
}

func (m *WordGuardMiddleware) OnEvent(_ context.Context, ch StreamChunk, mctx *MiddlewareContext) (StreamChunk, bool, error) {
	re, maxLen := m.compiled()
	if re == nil {
		return ch, true, nil
	}
	hold := maxLen - 1
	st := mctx.GetOrInitState("word-guard:state", func() any {
		return &wordGuardStreamState{toolTails: make(map[int]string)}
	}).(*wordGuardStreamState)

	st.mu.Lock()
	defer st.mu.Unlock()
	if ch.FlushToolCalls {
		if len(st.toolTails) > 0 {
			idxs := make([]int, 0, len(st.toolTails))
			for idx, tail := range st.toolTails {
				if tail != "" {
					idxs = append(idxs, idx)
				}
			}
			sort.Ints(idxs)
			tcs := make([]CanonicalToolCall, 0, len(idxs))
			for _, idx := range idxs {
				emitted, _ := maskStreamBuffer(re, st.toolTails[idx], "", hold, true)
				delete(st.toolTails, idx)
				if emitted != "" {
					tcs = append(tcs, CanonicalToolCall{Index: idx, Arguments: json.RawMessage(emitted)})
				}
			}
			ch.ToolCalls = append(cloneToolCalls(ch.ToolCalls), tcs...)
		}
		return ch, true, nil
	}
	// Flush buffered text/reasoning before emitting tool calls so pre-tool text
	// never teleports after tool blocks (P2-2).
	flushText := ch.Done || len(ch.ToolCalls) > 0
	if ch.DeltaText != "" || (flushText && st.textTail != "") {
		ch.DeltaText, st.textTail = maskStreamBuffer(re, st.textTail, ch.DeltaText, hold, flushText)
	}
	if ch.DeltaReason != "" || (flushText && st.reasonTail != "") {
		ch.DeltaReason, st.reasonTail = maskStreamBuffer(re, st.reasonTail, ch.DeltaReason, hold, flushText)
	}
	if len(ch.ToolCalls) > 0 {
		// Clone ToolCalls before mutating so timed-out hooks never race (P1-1), and
		// apply per-tool tail buffering so split blocked words cannot bypass masking (P2-2).
		tcs := cloneToolCalls(ch.ToolCalls)
		if st.toolTails == nil {
			st.toolTails = make(map[int]string)
		}
		for i := range tcs {
			idx := tcs[i].Index
			doneTool := ch.Done
			if i+1 < len(tcs) {
				next := tcs[i+1]
				if next.Index != idx || (next.ID != "" && next.ID != tcs[i].ID) || (next.ID == "" && next.Name != "") {
					doneTool = true
				}
			}
			if len(tcs[i].Arguments) > 0 || (doneTool && st.toolTails[idx] != "") {
				emitted, nextTail := maskStreamBuffer(re, st.toolTails[idx], string(tcs[i].Arguments), hold, doneTool)
				tcs[i].Arguments = json.RawMessage(emitted)
				if nextTail == "" {
					delete(st.toolTails, idx)
				} else {
					st.toolTails[idx] = nextTail
				}
			}
		}
		ch.ToolCalls = tcs
	} else if ch.Done && len(st.toolTails) > 0 {
		idxs := make([]int, 0, len(st.toolTails))
		for idx, tail := range st.toolTails {
			if tail != "" {
				idxs = append(idxs, idx)
			}
		}
		sort.Ints(idxs)
		tcs := make([]CanonicalToolCall, 0, len(idxs))
		for _, idx := range idxs {
			emitted, _ := maskStreamBuffer(re, st.toolTails[idx], "", hold, true)
			delete(st.toolTails, idx)
			if emitted != "" {
				tcs = append(tcs, CanonicalToolCall{Index: idx, Arguments: json.RawMessage(emitted)})
			}
		}
		ch.ToolCalls = tcs
	}
	return ch, true, nil
}

func cloneToolCalls(in []CanonicalToolCall) []CanonicalToolCall {
	if len(in) == 0 {
		return nil
	}
	out := make([]CanonicalToolCall, len(in))
	for i, tc := range in {
		if len(tc.Arguments) > 0 {
			tc.Arguments = append(json.RawMessage(nil), tc.Arguments...)
		}
		out[i] = tc
	}
	return out
}

// maskStreamBuffer scans only raw unmasked text, emitting guaranteed-final matches
// immediately (so "[REDACTED]" is never re-scanned, P2-4) while deferring any match
// near the trailing `hold` window that could still extend into a longer blocked word (P3-1).
func maskStreamBuffer(re *regexp.Regexp, prevTail, delta string, hold int, done bool) (emit, nextTail string) {
	raw := prevTail + delta
	if raw == "" {
		return "", ""
	}
	maxLen := hold + 1
	matches := re.FindAllStringIndex(raw, -1)
	var out strings.Builder
	cursor := 0
	for _, loc := range matches {
		if loc[1] <= loc[0] {
			continue
		}
		// If fewer than maxLen bytes remain from loc[0], a longer blocked word sharing
		// this prefix may arrive in the next chunk; defer it in nextTail (P3-1).
		if !done && hold > 0 && len(raw)-loc[0] < maxLen {
			break
		}
		out.WriteString(raw[cursor:loc[0]])
		out.WriteString("[REDACTED]")
		cursor = loc[1]
	}
	rem := raw[cursor:]
	if done || hold <= 0 {
		out.WriteString(rem)
		return out.String(), ""
	}
	if len(rem) <= hold {
		return out.String(), rem
	}
	cut := utf8SafeCut(rem, len(rem)-hold)
	out.WriteString(rem[:cut])
	return out.String(), rem[cut:]
}

func utf8SafeCut(s string, idx int) int {
	if idx <= 0 {
		return 0
	}
	if idx >= len(s) {
		return len(s)
	}
	for idx > 0 && (s[idx]&0xC0) == 0x80 {
		idx--
	}
	return idx
}

func (m *WordGuardMiddleware) OnResponse(_ context.Context, resp *CanonicalResponse, _ *MiddlewareContext) (*CanonicalResponse, error) {
	if len(m.BlockedWords) == 0 || resp == nil {
		return resp, nil
	}
	cp := *resp
	cp.Content = m.maskBlocked(cp.Content)
	cp.Reasoning = m.maskBlocked(cp.Reasoning)
	if len(cp.ToolCalls) > 0 {
		tcs := make([]CanonicalToolCall, len(cp.ToolCalls))
		for i, tc := range cp.ToolCalls {
			tc.Arguments = json.RawMessage(m.maskBlocked(string(tc.Arguments)))
			tcs[i] = tc
		}
		cp.ToolCalls = tcs
	}
	return &cp, nil
}

// ThinkTagsMiddleware extracts <think>...</think> blocks into Reasoning in both
// non-streaming responses and streaming SSE chunks (mutex-guarded state, P1-4).
type ThinkTagsMiddleware struct {
	BaseMiddleware
}

var reThinkBlock = regexp.MustCompile(`(?s)<think>(.*?)</think>\s*`)

func (m *ThinkTagsMiddleware) Name() string { return "think-tags" }

type thinkStreamState struct {
	mu      sync.Mutex
	inThink bool
	pending string
}

func (m *ThinkTagsMiddleware) OnEvent(_ context.Context, ch StreamChunk, mctx *MiddlewareContext) (StreamChunk, bool, error) {
	if ch.FlushToolCalls {
		return ch, true, nil
	}
	flushNow := ch.Done || len(ch.ToolCalls) > 0
	if ch.DeltaText == "" && !flushNow {
		return ch, true, nil
	}
	st := mctx.GetOrInitState("think-tags:state", func() any { return &thinkStreamState{} }).(*thinkStreamState)
	st.mu.Lock()
	defer st.mu.Unlock()

	buf := st.pending + ch.DeltaText
	st.pending = ""
	var textOut, reasonOut strings.Builder
	for len(buf) > 0 {
		if st.inThink {
			if idx := strings.Index(buf, "</think>"); idx >= 0 {
				reasonOut.WriteString(buf[:idx])
				buf = buf[idx+len("</think>"):]
				st.inThink = false
				continue
			}
			if !flushNow && hasPartialTagSuffix(buf, "</think>") > 0 {
				keep := len(buf) - hasPartialTagSuffix(buf, "</think>")
				reasonOut.WriteString(buf[:keep])
				st.pending = buf[keep:]
				break
			}
			reasonOut.WriteString(buf)
			break
		}
		if idx := strings.Index(buf, "<think>"); idx >= 0 {
			textOut.WriteString(buf[:idx])
			buf = buf[idx+len("<think>"):]
			st.inThink = true
			continue
		}
		if !flushNow && hasPartialTagSuffix(buf, "<think>") > 0 {
			keep := len(buf) - hasPartialTagSuffix(buf, "<think>")
			textOut.WriteString(buf[:keep])
			st.pending = buf[keep:]
			break
		}
		textOut.WriteString(buf)
		break
	}
	ch.DeltaText = textOut.String()
	if reasonOut.Len() > 0 {
		ch.DeltaReason += reasonOut.String()
	}
	return ch, true, nil
}

func hasPartialTagSuffix(s, tag string) int {
	for n := len(tag) - 1; n >= 1; n-- {
		if strings.HasSuffix(s, tag[:n]) {
			return n
		}
	}
	return 0
}

func (m *ThinkTagsMiddleware) OnResponse(_ context.Context, resp *CanonicalResponse, _ *MiddlewareContext) (*CanonicalResponse, error) {
	if resp == nil || !strings.Contains(resp.Content, "<think>") {
		return resp, nil
	}
	cp := *resp
	matches := reThinkBlock.FindAllStringSubmatch(cp.Content, -1)
	var thoughts []string
	for _, mm := range matches {
		if len(mm) >= 2 && strings.TrimSpace(mm[1]) != "" {
			thoughts = append(thoughts, strings.TrimSpace(mm[1]))
		}
	}
	if len(thoughts) > 0 {
		if cp.Reasoning != "" {
			cp.Reasoning += "\n"
		}
		cp.Reasoning += strings.Join(thoughts, "\n")
		cp.Content = strings.TrimSpace(reThinkBlock.ReplaceAllString(cp.Content, ""))
	}
	return &cp, nil
}
