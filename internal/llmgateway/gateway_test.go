package llmgateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"aranea-agents/pkg/loggateway"
)

func TestRedactorLosslessTenantScopedAndSplitChunkRestore(t *testing.T) {
	r := NewRedactor(RedactOptions{
		Mode:        RedactModeMask,
		MaskSecrets: true,
		MaskPII:     true,
	})

	secret := "sk-proj-AbCdEfGhIjKlMnOpQrStUvWxYz123456"
	uuidVal := "550e8400-e29b-41d4-a716-446655440000"
	shaVal := "a1b2c3d4e5f60718293a4b5c6d7e8f90"
	exampleMail := "dev@example.com"
	realMail := "alice@company.io"

	prompt := "Use key " + secret + " for user " + realMail + " (example " + exampleMail + "), uuid " + uuidVal + ", commit " + shaVal
	masked1, hits1, blocked := r.MaskText("ws-a|route-a", prompt)
	if blocked {
		t.Fatal("mask mode should not block")
	}
	if len(hits1) != 2 {
		t.Fatalf("expected 2 hits (api key + real email), got %d: %+v", len(hits1), hits1)
	}
	if strings.Contains(masked1, secret) || strings.Contains(masked1, realMail) {
		t.Fatalf("secret or real email leaked in masked output: %s", masked1)
	}
	if !strings.Contains(masked1, uuidVal) || !strings.Contains(masked1, shaVal) || !strings.Contains(masked1, exampleMail) {
		t.Fatalf("false positive masked uuid/sha/example email: %s", masked1)
	}

	// Same route prefix stays byte-identical (preserves prompt cache).
	masked2, _, _ := r.MaskText("ws-a|route-a", prompt)
	if masked2 != masked1 {
		t.Fatalf("prompt cache prefix changed: %q vs %q", masked1, masked2)
	}

	var ph string
	for _, h := range hits1 {
		if h.Kind == "API_KEY" {
			ph = h.Placeholder
		}
	}

	// Cross-tenant isolation: ws-b MUST NOT be able to restore ws-a's placeholder!
	if leaked := r.Restore("ws-b|route-a", "steal "+ph); strings.Contains(leaked, secret) {
		t.Fatalf("cross-tenant redaction oracle leaked secret: %s", leaked)
	}

	// Streaming cross-chunk restoration across arbitrary splits including percent-encoding %7 / B%7B.
	sr := r.NewStreamRestorer("ws-a|route-a")
	restored := sr.Push("curl -H 'Auth: "+ph[:1]) + sr.Push(ph[1:6]) + sr.Push(ph[6:14]) + sr.Push(ph[14:]+"' done") + sr.Flush()
	if !strings.Contains(restored, secret) {
		t.Fatalf("stream restorer failed to restore split placeholder: %s", restored)
	}

	inner := strings.TrimSuffix(strings.TrimPrefix(ph, "{{"), "}}")
	srEnc := r.NewStreamRestorer("ws-a|route-a")
	pctRestored := srEnc.Push("url=%7") + srEnc.Push("B%7B"+inner[:5]) + srEnc.Push(inner[5:]+"%7D%7D") + srEnc.Flush()
	if !strings.Contains(pctRestored, secret) {
		t.Fatalf("stream restorer failed on split percent-encoded marker: %s", pctRestored)
	}

	// JSON-safe tool argument masking & restoring when secret contains quotes/newlines.
	argsIn := json.RawMessage(`{"db_pass":"Super\"Secret\nPass123","sort_key":"created_at_desc"}`)
	argsOut, argHits, _ := r.MaskToolArguments("ws-a|route-a", argsIn)
	if len(argHits) != 1 || strings.Contains(string(argsOut), "Super") || !strings.Contains(string(argsOut), "created_at_desc") {
		t.Fatalf("unexpected tool arg masking: out=%s hits=%+v", string(argsOut), argHits)
	}
	restoredArgs := r.RestoreToolArguments("ws-a|route-a", argsOut)
	var parsed map[string]string
	if err := json.Unmarshal(restoredArgs, &parsed); err != nil {
		t.Fatalf("restored tool args produced invalid JSON: %v (%s)", err, string(restoredArgs))
	}
	if parsed["db_pass"] != "Super\"Secret\nPass123" {
		t.Fatalf("unexpected restored secret: %q", parsed["db_pass"])
	}
}

func TestProtocolBidirectionalTranslation(t *testing.T) {
	anthroReq := `{"model":"claude-sonnet","system":"Be concise.","max_tokens":512,"messages":[{"role":"user","content":[{"type":"text","text":"Hello"}]}]}`
	canon, err := DecodeRequest(ProtoAnthropic, []byte(anthroReq), "")
	if err != nil {
		t.Fatalf("decode anthropic failed: %v", err)
	}
	if canon.System != "Be concise." || len(canon.Messages) != 1 || canon.Messages[0].Content != "Hello" {
		t.Fatalf("unexpected canonical request: %+v", canon)
	}
	oaiPayload, err := EncodeRequest(ProtoOpenAIChat, canon, "deepseek-chat")
	if err != nil {
		t.Fatalf("encode openai failed: %v", err)
	}
	if !strings.Contains(string(oaiPayload), `"deepseek-chat"`) || !strings.Contains(string(oaiPayload), `"Be concise."`) {
		t.Fatalf("unexpected openai payload: %s", string(oaiPayload))
	}

	oaiResp := `{"id":"chatcmpl-1","model":"deepseek-chat","choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"Hi!","reasoning_content":"thought"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`
	decResp, err := DecodeResponse(ProtoOpenAIChat, []byte(oaiResp))
	if err != nil {
		t.Fatalf("decode openai resp failed: %v", err)
	}
	gemBytes, err := EncodeResponse(ProtoGemini, decResp)
	if err != nil {
		t.Fatalf("encode gemini resp failed: %v", err)
	}
	if !strings.Contains(string(gemBytes), `"thought":true`) || !strings.Contains(string(gemBytes), `"Hi!"`) {
		t.Fatalf("unexpected gemini response: %s", string(gemBytes))
	}
}

type fakeIntentClassifier struct{}

func (fakeIntentClassifier) ClassifyIntent(_ context.Context, prompt string) (string, string, error) {
	if strings.Contains(prompt, "architecture") {
		return "deep-design", "strong", nil
	}
	return "quick-qa", "fast", nil
}

type countingLimiter struct {
	calls atomic.Int64
}

func (c *countingLimiter) Allow(_ context.Context, _ string, _ int) bool {
	c.calls.Add(1)
	return true
}

func TestRouterComplianceSSRFStickyFailoverAndRPMIsolation(t *testing.T) {
	rt := NewRouter()
	if err := rt.RegisterMember(UpstreamMember{
		ID: "bad", Model: "x", BaseURL: "https://api.example.com", AuthKind: AuthSourceKind("consumer_oauth"),
	}); err == nil {
		t.Fatal("expected non-compliant auth source to be rejected")
	}
	for _, badURL := range []string{
		"http://169.254.169.254/latest",
		"http://127.0.0.1:8080",
		"http://10.0.0.5:8080",
		"http://100.64.0.1:8080",
		"http://localhost:11434",
		"file:///etc/passwd",
	} {
		if err := rt.RegisterMember(UpstreamMember{
			ID: "ssrf", Model: "x", BaseURL: badURL, AuthKind: AuthAPIKey,
		}); err == nil {
			t.Fatalf("expected %s to be rejected for api_key auth", badURL)
		}
	}
	// local_model allows loopback, still blocks link-local metadata.
	if err := rt.RegisterMember(UpstreamMember{
		ID: "local-ok", Model: "qwen", BaseURL: "http://127.0.0.1:11434", AuthKind: AuthLocalModel,
	}); err != nil {
		t.Fatalf("local_model loopback should be allowed: %v", err)
	}
	if err := rt.RegisterMember(UpstreamMember{
		ID: "local-meta", Model: "qwen", BaseURL: "http://169.254.169.254", AuthKind: AuthLocalModel,
	}); err == nil {
		t.Fatal("local_model must still block cloud metadata link-local IP")
	}

	lim := &countingLimiter{}
	rt.SetRateLimiter(lim)
	_ = rt.RegisterMember(UpstreamMember{ID: "fast-1", Model: "m-fast", BaseURL: "https://api.fast.example", Protocol: ProtoOpenAIChat, AuthKind: AuthAPIKey, RPM: 60})
	_ = rt.RegisterMember(UpstreamMember{ID: "strong-1", Model: "m-strong", BaseURL: "https://api.strong.example", Protocol: ProtoOpenAIChat, AuthKind: AuthCodingPlan, RPM: 60})
	_ = rt.RegisterGroup(RoutingGroup{
		ID: "group/coding", Strategy: StrategyOrder, Members: []string{"fast-1", "strong-1"},
		CacheSticky: true, StickyTTL: 5 * time.Minute, IntentRouting: true,
		FastMemberID: "fast-1", StrongMember: "strong-1",
	})
	rt.SetIntentClassifier(fakeIntentClassifier{})

	resStrong, err := rt.Resolve(context.Background(), &CanonicalRequest{
		Model: "group/coding", SessionID: "s1", Messages: []CanonicalMessage{{Role: "user", Content: "design architecture"}},
	})
	if err != nil || resStrong.Candidates[0].ID != "strong-1" || resStrong.IntentLabel != "deep-design" {
		t.Fatalf("intent routing failed: %+v err=%v", resStrong, err)
	}
	// Resolve MUST NOT drain RPM tokens before dialing candidates!
	if lim.calls.Load() != 0 {
		t.Fatalf("Resolve must not invoke RateLimiter; got %d calls", lim.calls.Load())
	}
	if !rt.AllowCandidate(context.Background(), resStrong.Candidates[0]) || lim.calls.Load() != 1 {
		t.Fatalf("AllowCandidate should consume exactly 1 slot")
	}

	rt.RecordFailure("strong-1", 429, time.Minute)
	resFallback, err := rt.Resolve(context.Background(), &CanonicalRequest{
		Model: "group/coding", SessionID: "s1", Messages: []CanonicalMessage{{Role: "user", Content: "design architecture"}},
	})
	if err != nil || len(resFallback.Candidates) != 1 || resFallback.Candidates[0].ID != "fast-1" {
		t.Fatalf("cooldown failover failed: %+v err=%v", resFallback, err)
	}
}

func TestGatewayEndToEndCrossProtocolRedactFailoverAndSecurity(t *testing.T) {
	failUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"internal-secret-stack-trace"}`))
	}))
	defer failUpstream.Close()

	redirectUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data", http.StatusFound)
	}))
	defer redirectUpstream.Close()

	var upstreamSawBody string
	okUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		upstreamSawBody = string(raw)
		var parsed struct {
			Stream   bool `json:"stream"`
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(raw, &parsed)
		echo := ""
		if len(parsed.Messages) > 0 {
			echo = parsed.Messages[len(parsed.Messages)-1].Content
		}
		if parsed.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"id\":\"c1\",\"model\":\"deepseek-v4\",\"choices\":[{\"delta\":{\"content\":\"<think>plan</think>Safe \"}}]}\n\n"))
			_, _ = w.Write([]byte("data: {\"id\":\"c1\",\"model\":\"deepseek-v4\",\"choices\":[{\"delta\":{\"content\":\"FORBIDDEN_WORD \"}}]}\n\n"))
			_, _ = w.Write([]byte("data: {\"id\":\"c1\",\"model\":\"deepseek-v4\",\"choices\":[{\"finish_reason\":\"stop\",\"delta\":{}}],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":20}}\n\n"))
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "cmpl-ok", "model": "deepseek-v4",
			"choices": []any{map[string]any{
				"finish_reason": "stop",
				"message":       map[string]any{"role": "assistant", "content": "<think>checking</think>Echo: " + echo},
			}},
			"usage": map[string]any{"prompt_tokens": 1000, "completion_tokens": 500},
		})
	}))
	defer okUpstream.Close()

	router := NewRouter()
	router.allowLoopback = true
	_ = router.RegisterMember(UpstreamMember{
		ID: "p1", Protocol: ProtoOpenAIChat, BaseURL: failUpstream.URL, Model: "m1", AuthKind: AuthAPIKey,
	})
	_ = router.RegisterMember(UpstreamMember{
		ID: "p2", Protocol: ProtoOpenAIChat, BaseURL: okUpstream.URL, Model: "deepseek-v4", AuthKind: AuthCodingPlan,
		Pricing: MemberPricing{InputMicroUSD: 2_000_000, OutputMicroUSD: 4_000_000},
	})
	_ = router.RegisterMember(UpstreamMember{
		ID: "redir", Protocol: ProtoOpenAIChat, BaseURL: redirectUpstream.URL, Model: "r1", AuthKind: AuthLocalModel,
	})
	_ = router.RegisterGroup(RoutingGroup{ID: "group/dev", Strategy: StrategyOrder, Members: []string{"p1", "p2"}, CacheSticky: true})

	redactor := NewRedactor(RedactOptions{Mode: RedactModeMask, MaskSecrets: true})
	mw := NewMiddlewareChain(
		&ModelMapMiddleware{Mapping: map[string]string{"alias-dev": "group/dev"}},
		&WordGuardMiddleware{BlockedWords: []string{"forbidden_word"}, RejectInput: false},
		&ThinkTagsMiddleware{},
	)
	keys := NewKeyStore([]byte("test-hmac-secret"))
	gw := New(router, redactor, mw, keys, loggateway.NewNoop())
	gw.allowLoopback = true

	// 组里 p2 是编码套餐：只有编码命令行用途的密钥能用（多套餐汇聚 P0 用途闸）。
	vk, err := keys.IssueFor(PurposeCodingCLI, "ws-1", "task-42", "claude", []string{"alias-dev", "redir"}, 9000, time.Hour)
	if err != nil {
		t.Fatalf("issue key: %v", err)
	}

	// Browser origin security checks: file://, null, and cross-site must be rejected.
	for _, badOrigin := range []string{"null", "file://", "https://evil.example"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/gw/v1/status", nil)
		req.Header.Set("Origin", badOrigin)
		req.Header.Set("Authorization", "Bearer "+vk.Token)
		gw.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for Origin=%s, got %d", badOrigin, rec.Code)
		}
	}

	// Query ?key= must be rejected on non-Gemini endpoints.
	recQ := httptest.NewRecorder()
	reqQ := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/gw/v1/models?key="+vk.Token, nil)
	gw.ServeHTTP(recQ, reqQ)
	if recQ.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for query key on non-Gemini route, got %d", recQ.Code)
	}

	// /gw/v1/status must filter models through key ACL (must NOT expose p1/p2/group/dev).
	recSt := httptest.NewRecorder()
	reqSt := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/gw/v1/status", nil)
	reqSt.Header.Set("Authorization", "Bearer "+vk.Token)
	gw.ServeHTTP(recSt, reqSt)
	if strings.Contains(recSt.Body.String(), `"p1"`) {
		t.Fatalf("/gw/v1/status leaked unauthorized model list: %s", recSt.Body.String())
	}

	// Redirect-based SSRF must be rejected (not followed).
	recRedir := httptest.NewRecorder()
	reqRedir := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/gw/v1/chat/completions", bytes.NewBufferString(`{"model":"redir","messages":[{"role":"user","content":"hi"}]}`))
	reqRedir.Header.Set("Authorization", "Bearer "+vk.Token)
	gw.ServeHTTP(recRedir, reqRedir)
	if recRedir.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 on upstream redirect, got %d: %s", recRedir.Code, recRedir.Body.String())
	}

	// Anthropic streaming through OpenAI upstream -> verifies stateful SSE + ThinkTags + WordGuard!
	recStream := httptest.NewRecorder()
	reqStream := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/gw/v1/messages", bytes.NewBufferString(`{"model":"alias-dev","stream":true,"max_tokens":128,"messages":[{"role":"user","content":"hi"}]}`))
	reqStream.Header.Set("x-api-key", vk.Token)
	gw.ServeHTTP(recStream, reqStream)
	if recStream.Code != http.StatusOK {
		t.Fatalf("expected 200 stream, got %d: %s", recStream.Code, recStream.Body.String())
	}
	sse := recStream.Body.String()
	for _, want := range []string{"event: message_start", "event: content_block_start", "thinking_delta", "text_delta", "[REDACTED]", "event: message_stop"} {
		if !strings.Contains(sse, want) {
			t.Fatalf("stream missing %q:\n%s", want, sse)
		}
	}
	if strings.Contains(sse, "FORBIDDEN_WORD") {
		t.Fatalf("streaming WordGuard failed to mask blocked word:\n%s", sse)
	}

	// Non-streaming cross-protocol + redaction + budget enforcement.
	secret := "sk-ant-SecretTokenValue1234567890abcd"
	anthroBody := `{"model":"alias-dev","max_tokens":256,"messages":[{"role":"user","content":"Debug token ` + secret + `"}]}`
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/gw/v1/messages", bytes.NewBufferString(anthroBody))
	req.Header.Set("x-api-key", vk.Token)
	rec := httptest.NewRecorder()
	gw.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(upstreamSawBody, secret) {
		t.Fatalf("raw secret leaked to upstream")
	}
	respStr := rec.Body.String()
	if !strings.Contains(respStr, secret) || !strings.Contains(respStr, `"type":"thinking"`) || !strings.Contains(respStr, `"model":"alias-dev"`) {
		t.Fatalf("unexpected anthropic reply: %s", respStr)
	}

	// FailClosed returns 503 when redactor is unhealthy.
	fcRedactor := NewRedactor(RedactOptions{Mode: RedactModeMask, FailClosed: true})
	fcRedactor.SetDegradedError(errors.New("dlp engine down"))
	gwFC := New(router, fcRedactor, mw, keys, loggateway.NewNoop())
	gwFC.allowLoopback = true
	recFC := httptest.NewRecorder()
	reqFC := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/gw/v1/messages", bytes.NewBufferString(anthroBody))
	reqFC.Header.Set("x-api-key", vk.Token)
	gwFC.ServeHTTP(recFC, reqFC)
	if recFC.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 on FailClosed redactor error, got %d", recFC.Code)
	}

	if env := FleetGatewayEnv("http://127.0.0.1:8810", vk.Token); len(env) != 6 {
		t.Fatalf("expected 6 FleetGatewayEnv entries, got %d", len(env))
	}
}

func TestPass2GatewayStreamingToolCallsDNSRebindingAndLocalSSRF(t *testing.T) {
	// 1. local_model must still block RFC1918 private IPs and AWS IPv6 metadata unless explicitly allowlisted.
	rt := NewRouter()
	for _, blocked := range []string{"http://10.0.0.5:8080", "http://172.16.0.2:6382", "http://[fd00:ec2::254]/latest"} {
		if err := rt.RegisterMember(UpstreamMember{
			ID: "loc-bad", Model: "m", BaseURL: blocked, AuthKind: AuthLocalModel,
		}); err == nil {
			t.Fatalf("expected local_model to block %s", blocked)
		}
	}

	// 2. DNS-rebinding attack (Origin: http://evil.com + Host: evil.com) must be rejected with 403.
	gw := New(rt, nil, nil, NewKeyStore([]byte("dns-secret")), loggateway.NewNoop())
	rebindReq := httptest.NewRequest(http.MethodGet, "http://evil.com/gw/v1/status", nil)
	rebindReq.Host = "evil.com"
	rebindReq.Header.Set("Origin", "http://evil.com")
	rebindRec := httptest.NewRecorder()
	gw.ServeHTTP(rebindRec, rebindReq)
	if rebindRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for DNS rebinding Host/Origin evil.com, got %d", rebindRec.Code)
	}

	// 3. Anthropic streaming tool_use continuation chunks must NOT open duplicate content_block_start frames.
	enc := NewStreamEncoder(ProtoAnthropic, "claude-test")
	f1 := string(enc.Encode(StreamChunk{ID: "m1", ToolCalls: []CanonicalToolCall{{Index: 0, ID: "call_1", Name: "get_weather", Arguments: json.RawMessage(`{"city":"`)}}}))
	f2 := string(enc.Encode(StreamChunk{ID: "m1", ToolCalls: []CanonicalToolCall{{Index: 0, Arguments: json.RawMessage(`Tokyo"}`)}}}))
	f3 := string(enc.Encode(StreamChunk{ID: "m1", Done: true, FinishReason: "tool_calls"}))
	combined := f1 + f2 + f3
	if strings.Count(combined, `"type":"content_block_start"`) != 1 {
		t.Fatalf("expected exactly 1 content_block_start for streamed tool_use, got:\n%s", combined)
	}
	if strings.Count(combined, `"input_json_delta"`) != 2 {
		t.Fatalf("expected 2 input_json_delta frames, got:\n%s", combined)
	}

	// 4. Split-token WordGuardMiddleware must mask words split across SSE chunks.
	wg := &WordGuardMiddleware{BlockedWords: []string{"forbidden_word"}}
	mctx := &MiddlewareContext{}
	c1, _, _ := wg.OnEvent(context.Background(), StreamChunk{DeltaText: "hello forbid"}, mctx)
	c2, _, _ := wg.OnEvent(context.Background(), StreamChunk{DeltaText: "den_word world"}, mctx)
	c3, _, _ := wg.OnEvent(context.Background(), StreamChunk{Done: true}, mctx)
	joined := c1.DeltaText + c2.DeltaText + c3.DeltaText
	if strings.Contains(joined, "forbidden_word") || !strings.Contains(joined, "[REDACTED]") {
		t.Fatalf("split-token WordGuard failed: %q", joined)
	}

	// 5. Redactor prefix cache invalidates when a new scope secret is learned.
	red := NewRedactor(RedactOptions{Mode: RedactModeMask, MaskSecrets: true})
	txt := "password is MyCustomOpaqueSecret999"
	m1, _, _ := red.MaskText("ws1|r1", txt)
	if m1 != txt {
		t.Fatalf("expected opaque text unmasked before learning secret: %q", m1)
	}
	_, _, _ = red.MaskToolArguments("ws1|r1", json.RawMessage(`{"password":"MyCustomOpaqueSecret999"}`))
	m2, _, _ := red.MaskText("ws1|r1", txt)
	if strings.Contains(m2, "MyCustomOpaqueSecret999") {
		t.Fatalf("prefix cache failed to invalidate after learning new scope secret: %q", m2)
	}
}

func TestPass3WordGuardNoSelfMatchResponsesCallIDAndGetRebinding(t *testing.T) {
	// 1. WordGuard must not re-match "[REDACTED]" when a blocked word is a substring of REDACTED (P2-4).
	wg := &WordGuardMiddleware{BlockedWords: []string{"red", "confidential_project"}}
	mctx := &MiddlewareContext{}
	c1, _, _ := wg.OnEvent(context.Background(), StreamChunk{DeltaText: "a red b"}, mctx)
	c2, _, _ := wg.OnEvent(context.Background(), StreamChunk{DeltaText: " c"}, mctx)
	c3, _, _ := wg.OnEvent(context.Background(), StreamChunk{Done: true}, mctx)
	got := c1.DeltaText + c2.DeltaText + c3.DeltaText
	if got != "a [REDACTED] b c" {
		t.Fatalf("WordGuard self-matched [REDACTED]: got %q", got)
	}

	// 2. Same-origin GET DNS-rebinding (no Origin header, Sec-Fetch-Site: same-origin, Host: evil.com) blocked (P2-2).
	gw := New(NewRouter(), nil, nil, NewKeyStore([]byte("s")), loggateway.NewNoop())
	req := httptest.NewRequest(http.MethodGet, "http://evil.com/gw/v1/status", nil)
	req.Host = "evil.com"
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	rec := httptest.NewRecorder()
	gw.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on same-origin GET DNS rebinding, got %d", rec.Code)
	}

	// 3. OpenAI Responses stream encoder remembers call_id across continuation chunks (P2-3).
	enc := NewStreamEncoder(ProtoOpenAIResponses, "gpt-test")
	r1 := string(enc.Encode(StreamChunk{ID: "r1", ToolCalls: []CanonicalToolCall{{Index: 0, ID: "call_xyz", Name: "fn", Arguments: json.RawMessage(`{"a":`)}}}))
	r2 := string(enc.Encode(StreamChunk{ID: "r1", ToolCalls: []CanonicalToolCall{{Index: 0, Arguments: json.RawMessage(`1}`)}}}))
	if !strings.Contains(r1, `"call_id":"call_xyz"`) || !strings.Contains(r2, `"call_id":"call_xyz"`) {
		t.Fatalf("expected call_id preserved in continuation chunk:\n%s\n%s", r1, r2)
	}
}
