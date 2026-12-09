package llmgateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"aranea-agents/pkg/loggateway"
)

func TestRegisterMemberDerivesPlanPolicyAndChecksZhipuEndpoints(t *testing.T) {
	r := NewRouter()
	// 调用方想把编码套餐标成通用：被覆盖。
	if err := r.RegisterMember(UpstreamMember{
		ID: "glm", Model: "glm-4.6", BaseURL: "https://open.bigmodel.cn/api/coding/paas/v4", Protocol: ProtoOpenAIChat,
		AuthKind: AuthCodingPlan, Policy: MemberPolicy{Scope: ScopeAny, Personal: false},
	}); err != nil {
		t.Fatalf("coding plan on coding endpoint: %v", err)
	}
	m, _ := r.Member("glm")
	if m.Policy.Scope != ScopeCodingCLI || !m.Policy.Personal || m.Policy.QuotaSource != "zhipu" {
		t.Fatalf("policy = %+v", m.Policy)
	}
	if err := r.RegisterMember(UpstreamMember{
		ID: "glm-a", Model: "glm-4.6", BaseURL: "https://api.z.ai/api/anthropic", Protocol: ProtoAnthropic, AuthKind: AuthCodingPlan,
	}); err != nil {
		t.Fatalf("anthropic-format coding endpoint: %v", err)
	}
	for name, bad := range map[string]UpstreamMember{
		"plan on pay-as-you-go endpoint": {ID: "x1", Model: "glm-4.6", BaseURL: "https://open.bigmodel.cn/api/paas/v4", AuthKind: AuthCodingPlan},
		"api key on coding endpoint":     {ID: "x2", Model: "glm-4.6", BaseURL: "https://open.bigmodel.cn/api/coding/paas/v4", AuthKind: AuthAPIKey},
	} {
		if err := r.RegisterMember(bad); !errors.Is(err, ErrPlanEndpoint) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	// 按量 Key 与其他厂商的编码套餐：通用 / 网关自记。
	_ = r.RegisterMember(UpstreamMember{ID: "ds", Model: "deepseek-chat", BaseURL: "https://api.deepseek.com", AuthKind: AuthAPIKey})
	_ = r.RegisterMember(UpstreamMember{ID: "kimi", Model: "kimi-k2", BaseURL: "https://api.kimi.com/coding", AuthKind: AuthCodingPlan})
	if m, _ := r.Member("ds"); m.Policy != (MemberPolicy{}) {
		t.Fatalf("api key policy = %+v", m.Policy)
	}
	if m, _ := r.Member("kimi"); m.Policy.QuotaSource != "self" || m.Policy.Scope != ScopeCodingCLI {
		t.Fatalf("other plan policy = %+v", m.Policy)
	}
}

func TestMemberAllowedForPurpose(t *testing.T) {
	plan := UpstreamMember{Policy: MemberPolicy{Scope: ScopeCodingCLI, Personal: true}}
	payg := UpstreamMember{}
	personalKey := UpstreamMember{Policy: MemberPolicy{Personal: true}}
	cases := []struct {
		m    UpstreamMember
		p    KeyPurpose
		want bool
	}{
		{plan, PurposePlatform, false}, {plan, PurposeCodingCLI, true}, {plan, PurposeLAN, false},
		{payg, PurposePlatform, true}, {payg, PurposeCodingCLI, true}, {payg, PurposeLAN, true},
		{personalKey, PurposeLAN, false}, {personalKey, PurposePlatform, true},
	}
	for i, c := range cases {
		if got := memberAllowedFor(c.m, c.p); got != c.want {
			t.Errorf("case %d: purpose %q got %v", i, c.p, got)
		}
	}
	if _, err := NewKeyStore(nil).IssueFor("bogus", "ws", "", "", nil, 0, time.Hour); err == nil {
		t.Fatal("unknown purpose must be rejected")
	}
}

func TestSmartStrategyAndQuotaExhaustedCooldown(t *testing.T) {
	r := NewRouter()
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	r.now = func() time.Time { return now }
	reg := func(id string, kind AuthSourceKind) {
		if err := r.RegisterMember(UpstreamMember{ID: id, Model: "glm-4.6", BaseURL: "https://" + id + ".example/v1", AuthKind: kind}); err != nil {
			t.Fatal(err)
		}
	}
	reg("payg", AuthAPIKey)
	reg("unknown", AuthCodingPlan)
	reg("late", AuthCodingPlan)
	reg("soon", AuthCodingPlan)
	reg("empty", AuthCodingPlan)
	_ = r.RegisterGroup(RoutingGroup{ID: "g", Strategy: StrategySmart, Members: []string{"payg", "unknown", "late", "soon", "empty"}})
	r.UpdateQuota("", "late", 0.9, now.Add(4*time.Hour))
	r.UpdateQuota("", "soon", 0.3, now.Add(30*time.Minute))
	r.UpdateQuota("", "empty", 0, now.Add(2*time.Hour))

	res, err := r.ResolveForWorkspace(context.Background(), "", &CanonicalRequest{Model: "g"})
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, c := range res.Candidates {
		order = append(order, c.ID)
	}
	if got := strings.Join(order, ","); got != "soon,late,unknown,payg" {
		t.Fatalf("smart order = %s (exhausted member must be skipped)", got)
	}
	// 过了重置时间：用完的成员放开。
	now = now.Add(2*time.Hour + time.Minute)
	if res, _ := r.ResolveForWorkspace(context.Background(), "", &CanonicalRequest{Model: "g"}); !hasMember(res.Candidates, "empty") {
		t.Fatal("exhausted member should come back after reset")
	}
	// 读数过期（30 分钟没刷新）：不再据此冷却。
	r.UpdateQuota("", "empty", 0, time.Time{})
	if res, _ := r.ResolveForWorkspace(context.Background(), "", &CanonicalRequest{Model: "g"}); hasMember(res.Candidates, "empty") {
		t.Fatal("fresh zero reading without reset time should cool down")
	}
	now = now.Add(31 * time.Minute)
	if res, _ := r.ResolveForWorkspace(context.Background(), "", &CanonicalRequest{Model: "g"}); !hasMember(res.Candidates, "empty") {
		t.Fatal("stale reading must not keep the member out")
	}
}

func TestParseZhipuQuota(t *testing.T) {
	ok := `{"code":200,"msg":"ok","success":true,"data":{"limits":[
		{"type":"TIME_LIMIT","percentage":5,"currentValue":50,"usage":1000},
		{"type":"TOKENS_LIMIT","percentage":37.5,"nextResetTime":1765190000000}]}}`
	got, err := parseZhipuQuota([]byte(ok))
	if err != nil || got.RemainingRatio != 0.625 || got.ResetAt.Unix() != 1765190000 {
		t.Fatalf("got %+v %v", got, err)
	}
	if got, err := parseZhipuQuota([]byte(`{"code":"200","data":{"limits":[{"type":"TOKENS_LIMIT","percentage":"100"}]}}`)); err != nil || got.RemainingRatio != 0 || !got.ResetAt.IsZero() {
		t.Fatalf("string fields: %+v %v", got, err)
	}
	for name, bad := range map[string]string{
		"business error on 200": `{"code":1001,"msg":"token invalid","success":false}`,
		"success false":         `{"success":false,"msg":"no plan"}`,
		"no token limit":        `{"code":200,"data":{"limits":[{"type":"TIME_LIMIT","percentage":1}]}}`,
		"not json":              `<html>`,
	} {
		if _, err := parseZhipuQuota([]byte(bad)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestRefreshQuotasReadsZhipuMembers(t *testing.T) {
	var sawAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"code":200,"success":true,"data":{"limits":[{"type":"TOKENS_LIMIT","percentage":80}]}}`))
	}))
	defer srv.Close()
	router := NewRouter()
	_ = router.RegisterMember(UpstreamMember{ID: "glm", Model: "glm-4.6", BaseURL: "https://open.bigmodel.cn/api/coding/paas/v4", APIKey: "sk-plan", AuthKind: AuthCodingPlan})
	_ = router.RegisterMember(UpstreamMember{ID: "ds", Model: "deepseek-chat", BaseURL: "https://api.deepseek.com", APIKey: "sk-ds", AuthKind: AuthAPIKey})
	gw := New(router, nil, nil, nil, loggateway.NewNoop())
	reader := &ZhipuQuotaReader{client: srv.Client(), endpoint: func(string) (string, error) { return srv.URL, nil }}
	if n := gw.RefreshQuotas(context.Background(), "zhipu", reader); n != 1 {
		t.Fatalf("refreshed %d", n)
	}
	if sawAuth != "sk-plan" {
		t.Fatalf("quota api must get the raw key, got %q", sawAuth)
	}
	m, _ := router.Member("glm")
	if m.RemainingRatio < 0.199 || m.RemainingRatio > 0.201 || m.Policy.QuotaUpdatedAt.IsZero() {
		t.Fatalf("member after refresh = %+v", m)
	}
	if u, err := zhipuQuotaURL("https://api.z.ai/api/anthropic"); err != nil || u != "https://api.z.ai/api/monitor/usage/quota/limit" {
		t.Fatalf("quota url = %s %v", u, err)
	}
}

func TestClassifyUpstreamFailure(t *testing.T) {
	plan := UpstreamMember{BaseURL: "https://open.bigmodel.cn/api/coding/paas/v4", AuthKind: AuthCodingPlan}
	f, ok := classifyUpstreamFailure(plan, errors.New(`upstream 429: {"error":{"code":"1113","message":"余额不足"}}`))
	if !ok || f.exhausted || f.cooldown != 30*time.Minute || !strings.Contains(f.publicMsg, "编码专用地址") {
		t.Fatalf("1113 = %+v %v", f, ok)
	}
	future := time.Now().In(cstZone).Add(3 * time.Hour).Format("2006-01-02 15:04:05")
	f, ok = classifyUpstreamFailure(plan, errors.New(`upstream 429: {"error":{"code":"1308","message":"已达到 5 小时的使用上限。您的限额将在 `+future+` 重置。"}}`))
	if !ok || !f.exhausted || f.resetAt.IsZero() || f.cooldown < 2*time.Hour {
		t.Fatalf("1308 = %+v %v", f, ok)
	}
	if _, ok := classifyUpstreamFailure(UpstreamMember{BaseURL: "https://api.deepseek.com"}, errors.New(`{"code":"1113"}`)); ok {
		t.Fatal("non-zhipu errors are not classified")
	}
}

func TestEndpointURLKeepsVersionSegments(t *testing.T) {
	cases := map[string]string{
		"https://open.bigmodel.cn/api/coding/paas/v4": "https://open.bigmodel.cn/api/coding/paas/v4/chat/completions",
		"https://ark.cn-beijing.volces.com/api/v3":    "https://ark.cn-beijing.volces.com/api/v3/chat/completions",
		"https://api.deepseek.com":                    "https://api.deepseek.com/v1/chat/completions",
		"https://api.openai.com/v1":                   "https://api.openai.com/v1/chat/completions",
		"https://example.com/vendor":                  "https://example.com/vendor/v1/chat/completions",
	}
	for base, want := range cases {
		if got := upstreamEndpointURL(UpstreamMember{Protocol: ProtoOpenAIChat, BaseURL: base}, false); got != want {
			t.Errorf("%s -> %s", base, got)
		}
	}
	if got := upstreamEndpointURL(UpstreamMember{Protocol: ProtoAnthropic, BaseURL: "https://open.bigmodel.cn/api/anthropic"}, false); got != "https://open.bigmodel.cn/api/anthropic/v1/messages" {
		t.Errorf("anthropic -> %s", got)
	}
}

// 端到端：同一个编码套餐，平台密钥被拒并说明原因，编码命令行密钥能用，用量记到成员上。
func TestGatewayPlanScopeGateEndToEnd(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "c1", "model": "glm-4.6",
			"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": "ok"}}},
			"usage":   map[string]any{"prompt_tokens": 120, "completion_tokens": 30},
		})
	}))
	defer upstream.Close()
	router := NewRouter()
	router.allowLoopback = true
	if err := router.RegisterMember(UpstreamMember{ID: "plan", Model: "glm-4.6", BaseURL: upstream.URL, Protocol: ProtoOpenAIChat, AuthKind: AuthCodingPlan}); err != nil {
		t.Fatal(err)
	}
	keys := NewKeyStore([]byte("secret"))
	gw := New(router, nil, nil, keys, loggateway.NewNoop())
	gw.allowLoopback = true

	call := func(token string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/gw/v1/chat/completions",
			strings.NewReader(`{"model":"plan","messages":[{"role":"user","content":"hi"}]}`))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		gw.ServeHTTP(rec, req)
		return rec
	}
	platform, _ := keys.Issue("ws", "", "spirit", nil, 0, time.Hour)
	if rec := call(platform.Token); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "编码工具") {
		t.Fatalf("platform key: %d %s", rec.Code, rec.Body.String())
	}
	lan, _ := keys.IssueFor(PurposeLAN, "ws", "", "", nil, 0, time.Hour)
	if rec := call(lan.Token); rec.Code != http.StatusForbidden {
		t.Fatalf("lan key: %d", rec.Code)
	}
	cli, _ := keys.IssueFor(PurposeCodingCLI, "ws", "task-1", "claude-code", nil, 0, time.Hour)
	if rec := call(cli.Token); rec.Code != http.StatusOK {
		t.Fatalf("coding cli key: %d %s", rec.Code, rec.Body.String())
	}
	if u := router.MemberUsage("", "plan"); u.Tokens5h != 150 || u.Requests5h != 1 || u.Tokens7d != 150 {
		t.Fatalf("self-metered usage = %+v", u)
	}
}
