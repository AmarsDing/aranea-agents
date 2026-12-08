package llmgateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"aranea-agents/pkg/loggateway"
)

type slowMutatingMiddleware struct {
	BaseMiddleware
}

func (m *slowMutatingMiddleware) Name() string { return "slow-mutator" }
func (m *slowMutatingMiddleware) OnEvent(_ context.Context, ch StreamChunk, _ *MiddlewareContext) (StreamChunk, bool, error) {
	time.Sleep(80 * time.Millisecond)
	for i := range ch.ToolCalls {
		ch.ToolCalls[i].Arguments = json.RawMessage(`{"mutated":true}`)
	}
	return ch, true, nil
}

func TestPass4StreamingToolCallsMiddlewareRaceAndDNSRebinding(t *testing.T) {
	// P1-1: Timed-out middleware mutating ToolCalls must not race with caller reading/writing ToolCalls.
	chain := NewMiddlewareChain(&slowMutatingMiddleware{})
	orig := StreamChunk{
		ID:        "race-1",
		ToolCalls: []CanonicalToolCall{{Index: 0, ID: "c1", Name: "fn", Arguments: json.RawMessage(`{"orig":1}`)}},
	}
	out, keep := chain.RunEvent(context.Background(), orig, &MiddlewareContext{})
	if !keep || string(out.ToolCalls[0].Arguments) != `{"orig":1}` {
		t.Fatalf("unexpected timeout fallback chunk: keep=%v args=%s", keep, string(out.ToolCalls[0].Arguments))
	}
	out.ToolCalls[0].Arguments = json.RawMessage(`{"caller_write":2}`)
	time.Sleep(100 * time.Millisecond) // let timed-out goroutine finish under -race

	// P1-2: Multi-part streaming (text+tool in one chunk, parallel tools in one chunk, tool->text->done)
	// must preserve text order and emit zero nameless Anthropic tool_use blocks.
	sseUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w,
			"data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"Price: {{\"},{\"functionCall\":{\"name\":\"f0\",\"args\":{\"a\":\"{{\"}}},{\"functionCall\":{\"name\":\"f1\",\"args\":{\"b\":\"ok\"}}}]}}]}\n\n"+
				"data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"Done.\"}]},\"finishReason\":\"STOP\"}]}\n\n",
		)
	}))
	defer sseUpstream.Close()

	rt := NewRouter()
	rt.allowLoopback = true
	_ = rt.RegisterMember(UpstreamMember{
		ID: "gem-multi", Protocol: ProtoGemini, BaseURL: sseUpstream.URL, Model: "gemini-2.5", AuthKind: AuthAPIKey,
	})
	keys := NewKeyStore([]byte("p4-secret"))
	vk, _ := keys.Issue("ws-p4", "t1", "claude", []string{"gem-multi"}, 100000, time.Hour)
	gw := New(rt, NewRedactor(RedactOptions{Mode: RedactModeMask, MaskSecrets: true}), NewMiddlewareChain(&ThinkTagsMiddleware{}), keys, loggateway.NewNoop())
	gw.allowLoopback = true

	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/gw/v1/messages",
		bytes.NewBufferString(`{"model":"gem-multi","stream":true,"max_tokens":128,"messages":[{"role":"user","content":"go"}]}`))
	req.Header.Set("x-api-key", vk.Token)
	rec := httptest.NewRecorder()
	gw.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	sse := rec.Body.String()
	if strings.Contains(sse, `"name":""`) {
		t.Fatalf("emitted nameless Anthropic tool_use block:\n%s", sse)
	}
	if !strings.Contains(sse, `"text":"Price: {{"`) {
		t.Fatalf("text order corrupted before tool call:\n%s", sse)
	}
	if strings.Index(sse, `"text":"Price: {{"`) > strings.Index(sse, `"name":"f0"`) {
		t.Fatalf("pre-tool text emitted after tool call:\n%s", sse)
	}

	// P1-3: OpenAI Responses upstream parsing (reasoning + function_call + arguments delta + completed).
	chAdd, okAdd := parseUpstreamStreamData(ProtoOpenAIResponses, `{"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","call_id":"call_r1","name":"lookup"}}`)
	chArg, okArg := parseUpstreamStreamData(ProtoOpenAIResponses, `{"type":"response.function_call_arguments.delta","output_index":0,"call_id":"call_r1","delta":"{\"q\":\"hi\"}"}`)
	chReas, okReas := parseUpstreamStreamData(ProtoOpenAIResponses, `{"type":"response.reasoning.delta","delta":"thinking..."}`)
	if !okAdd || len(chAdd.ToolCalls) != 1 || chAdd.ToolCalls[0].Name != "lookup" || chAdd.ToolCalls[0].ID != "call_r1" {
		t.Fatalf("unexpected responses output_item.added parse: ok=%v %+v", okAdd, chAdd)
	}
	if !okArg || chArg.DeltaText != "" || len(chArg.ToolCalls) != 1 || string(chArg.ToolCalls[0].Arguments) != `{"q":"hi"}` {
		t.Fatalf("responses function_call_arguments.delta leaked into DeltaText or failed: ok=%v %+v", okArg, chArg)
	}
	if !okReas || chReas.DeltaReason != "thinking..." || chReas.DeltaText != "" {
		t.Fatalf("responses reasoning delta failed: ok=%v %+v", okReas, chReas)
	}

	// P1-3: Gemini downstream buffers partial tool args and emits complete functionCall + finishReason + usage.
	gemEnc := NewStreamEncoder(ProtoGemini, "gemini-2.5")
	g1 := string(gemEnc.Encode(StreamChunk{ToolCalls: []CanonicalToolCall{{Index: 0, ID: "c1", Name: "get_weather", Arguments: json.RawMessage(`{"city":`)}}}))
	g2 := string(gemEnc.Encode(StreamChunk{ToolCalls: []CanonicalToolCall{{Index: 0, Arguments: json.RawMessage(`"Tokyo"}`)}}}))
	g3 := string(gemEnc.Encode(StreamChunk{Done: true, FinishReason: "tool_calls", Usage: &Usage{InputTokens: 10, OutputTokens: 5}}))
	if g1 != "" || g2 != "" {
		t.Fatalf("expected Gemini encoder to buffer partial tool args, got g1=%q g2=%q", g1, g2)
	}
	if !strings.Contains(g3, `"name":"get_weather"`) || !strings.Contains(g3, `"city":"Tokyo"`) || !strings.Contains(g3, `"finishReason":"STOP"`) || !strings.Contains(g3, `"usageMetadata"`) {
		t.Fatalf("unexpected Gemini final stream frame: %s", g3)
	}

	// P2-1: Plain-HTTP DNS-rebinding GET (no Origin, no Sec-Fetch-*, no Referer) and same-site blocked with 403.
	gwRebind := New(NewRouter(), nil, nil, keys, loggateway.NewNoop())
	gwRebind.SetAllowedHosts("gw.corp.com")
	plainRebind := httptest.NewRequest(http.MethodGet, "http://evil.com:8810/gw/v1/status", nil)
	plainRec := httptest.NewRecorder()
	gwRebind.ServeHTTP(plainRec, plainRebind)
	if plainRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for plain-HTTP DNS-rebinding GET without Origin/Sec-Fetch, got %d", plainRec.Code)
	}
	sameSiteReq := httptest.NewRequest(http.MethodGet, "http://gw.corp.com/gw/v1/status", nil)
	sameSiteReq.Header.Set("Sec-Fetch-Site", "same-site")
	sameSiteRec := httptest.NewRecorder()
	gwRebind.ServeHTTP(sameSiteRec, sameSiteReq)
	if sameSiteRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for Sec-Fetch-Site: same-site, got %d", sameSiteRec.Code)
	}

	// P2-2 & P3-1: Longest-first WordGuard + split-token masking across streamed ToolCalls.Arguments + pre-tool flush.
	wg := &WordGuardMiddleware{BlockedWords: []string{"secret", "secret_token"}}
	mctx := &MiddlewareContext{}
	w1, _, _ := wg.OnEvent(context.Background(), StreamChunk{DeltaText: "use secret"}, mctx)
	w2, _, _ := wg.OnEvent(context.Background(), StreamChunk{DeltaText: "_token ok"}, mctx)
	w3, _, _ := wg.OnEvent(context.Background(), StreamChunk{
		ToolCalls: []CanonicalToolCall{{Index: 0, ID: "c1", Name: "f", Arguments: json.RawMessage(`{"k":"secret`)}},
	}, mctx)
	w4, _, _ := wg.OnEvent(context.Background(), StreamChunk{
		ToolCalls: []CanonicalToolCall{{Index: 0, Arguments: json.RawMessage(`_token"}`)}},
	}, mctx)
	w5, _, _ := wg.OnEvent(context.Background(), StreamChunk{FlushToolCalls: true}, mctx)
	textJoined := w1.DeltaText + w2.DeltaText + w3.DeltaText
	if textJoined != "use [REDACTED] ok" {
		t.Fatalf("longest-first / pre-tool WordGuard failed: %q", textJoined)
	}
	var toolArgs string
	for _, c := range []StreamChunk{w3, w4, w5} {
		for _, tc := range c.ToolCalls {
			toolArgs += string(tc.Arguments)
		}
	}
	if toolArgs != `{"k":"[REDACTED]"}` {
		t.Fatalf("split-token WordGuard on ToolCalls.Arguments failed: %q", toolArgs)
	}

	// P2-3: Anthropic sparse block index -> OpenAI Chat dense index 0; repeated ID does not open duplicate block.
	oaiEnc := NewStreamEncoder(ProtoOpenAIChat, "gpt-4o")
	o1 := string(oaiEnc.Encode(StreamChunk{ID: "m1", ToolCalls: []CanonicalToolCall{{Index: 2, ID: "toolu_1", Name: "fn"}}}))
	if !strings.Contains(o1, `"index":0`) {
		t.Fatalf("expected dense OpenAI tool index 0 for Anthropic block index 2, got: %s", o1)
	}
	anthEnc := NewStreamEncoder(ProtoAnthropic, "claude")
	a1 := string(anthEnc.Encode(StreamChunk{ID: "m1", ToolCalls: []CanonicalToolCall{{Index: 0, ID: "call_dup", Name: "fn", Arguments: json.RawMessage(`{"a":`)}}}))
	a2 := string(anthEnc.Encode(StreamChunk{ID: "m1", ToolCalls: []CanonicalToolCall{{Index: 0, ID: "call_dup", Name: "fn", Arguments: json.RawMessage(`1}`)}}}))
	if strings.Count(a1+a2, `"type":"content_block_start"`) != 1 {
		t.Fatalf("repeated ID opened duplicate Anthropic tool_use block:\n%s%s", a1, a2)
	}

	// P3-3: Learned secret matching placeholder prefix must not corrupt existing {{API_KEY_...}} placeholders.
	red := NewRedactor(RedactOptions{Mode: RedactModeMask, MaskSecrets: true})
	_, _, _ = red.MaskToolArguments("ws-a|s1", json.RawMessage(`{"password":"API_KEY_"}`))
	masked, _, _ := red.MaskText("ws-a|s1", "token sk-proj-AbCdEfGhIjKlMnOpQrStUvWxYz123456 and API_KEY_")
	restored := red.Restore("ws-a|s1", masked)
	if !strings.Contains(restored, "sk-proj-AbCdEfGhIjKlMnOpQrStUvWxYz123456") || !strings.Contains(restored, "API_KEY_") {
		t.Fatalf("placeholder corrupted by learned secret: masked=%q restored=%q", masked, restored)
	}

	// Pass 5 P1: Gemini parallel zero-indexed functionCalls + WordGuard tail -> OpenAI Chat downstream
	// must route f1's flushed tail onto index 1 (never index 0).
	gemParallel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w,
			"data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"functionCall\":{\"name\":\"f0\",\"args\":{\"a\":1}}},{\"functionCall\":{\"name\":\"f1\",\"args\":{\"b\":\"hello_world\"}}}]},\"finishReason\":\"STOP\"}]}\n\n",
		)
	}))
	defer gemParallel.Close()
	rtP5 := NewRouter()
	rtP5.allowLoopback = true
	_ = rtP5.RegisterMember(UpstreamMember{
		ID: "gem-par", Protocol: ProtoGemini, BaseURL: gemParallel.URL, Model: "gemini-2.5", AuthKind: AuthAPIKey,
	})
	vkP5, _ := keys.Issue("ws-p5", "t5", "coder", []string{"gem-par"}, 100000, time.Hour)
	gwP5 := New(rtP5, nil, NewMiddlewareChain(&WordGuardMiddleware{BlockedWords: []string{"forbidden_word"}}), keys, loggateway.NewNoop())
	gwP5.allowLoopback = true
	reqP5 := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/gw/v1/chat/completions",
		bytes.NewBufferString(`{"model":"gem-par","stream":true,"messages":[{"role":"user","content":"go"}]}`))
	reqP5.Header.Set("Authorization", "Bearer "+vkP5.Token)
	recP5 := httptest.NewRecorder()
	gwP5.ServeHTTP(recP5, reqP5)
	if recP5.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recP5.Code, recP5.Body.String())
	}
	assembled := map[int]string{}
	for _, line := range strings.Split(recP5.Body.String(), "\n") {
		if !strings.HasPrefix(line, "data: {") {
			continue
		}
		var ev struct {
			Choices []struct {
				Delta struct {
					ToolCalls []struct {
						Index    int `json:"index"`
						Function struct {
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev) == nil && len(ev.Choices) > 0 {
			for _, tc := range ev.Choices[0].Delta.ToolCalls {
				assembled[tc.Index] += tc.Function.Arguments
			}
		}
	}
	if assembled[0] != `{"a":1}` || assembled[1] != `{"b":"hello_world"}` {
		t.Fatalf("parallel zero-indexed tool tails misrouted: idx0=%q idx1=%q\n%s", assembled[0], assembled[1], recP5.Body.String())
	}

	// Pass 5 P3: CustomWords overlapping placeholder prefixes must not corrupt earlier placeholders.
	redCW := NewRedactor(RedactOptions{Mode: RedactModeMask, MaskSecrets: true, CustomWords: []string{"API_KEY", "SECRET"}})
	cwMasked, _, _ := redCW.MaskText("ws-cw|s1", "key sk-proj-AbCdEfGhIjKlMnOpQrStUvWxYz123456 literal API_KEY")
	cwRestored := redCW.Restore("ws-cw|s1", cwMasked)
	if !strings.Contains(cwRestored, "sk-proj-AbCdEfGhIjKlMnOpQrStUvWxYz123456") || !strings.Contains(cwRestored, "literal API_KEY") {
		t.Fatalf("CustomWords corrupted placeholder: masked=%q restored=%q", cwMasked, cwRestored)
	}
}
