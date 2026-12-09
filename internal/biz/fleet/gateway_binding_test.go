package fleet

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeGatewayPort struct {
	mu      sync.Mutex
	models  map[string]bool
	issued  []string // workspace|task|agent|models
	revoked []string
	fail    bool
}

func (f *fakeGatewayPort) IssueCodingKey(ws, taskID, agent string, models []string, _ time.Duration) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return "", "", errors.New("boom")
	}
	f.issued = append(f.issued, ws+"|"+taskID+"|"+agent+"|"+strings.Join(models, ","))
	n := len(f.issued)
	return "key-" + string(rune('0'+n)), "arn-gw-token-" + string(rune('0'+n)), nil
}

func (f *fakeGatewayPort) RevokeKey(id string) {
	f.mu.Lock()
	f.revoked = append(f.revoked, id)
	f.mu.Unlock()
}

func (f *fakeGatewayPort) HasModel(_, model string) bool { return f.models[model] }

func (f *fakeGatewayPort) Choices(string) []GatewayChoice { return nil }

func TestGatewayLaunchForEachTool(t *testing.T) {
	base := "http://127.0.0.1:8810/gw"
	c := gatewayLaunchFor("claude", base, "tok", "glm-plan", "glm-air", "k1")
	if c.env["ANTHROPIC_BASE_URL"] != base || c.env["ANTHROPIC_AUTH_TOKEN"] != "tok" || c.env["ANTHROPIC_MODEL"] != "glm-plan" ||
		c.env["ANTHROPIC_SMALL_FAST_MODEL"] != "glm-air" || c.env["ANTHROPIC_DEFAULT_HAIKU_MODEL"] != "glm-air" || !slices.Contains(c.drop, "ANTHROPIC_API_KEY") || !slices.Contains(c.drop, "CLAUDE_CODE_SDK_HAS_HOST_AUTH_REFRESH") || len(c.args) != 0 {
		t.Fatalf("claude = %+v", c)
	}
	x := gatewayLaunchFor("codex", base, "tok", "group/coding", "group/coding", "k2")
	joined := strings.Join(x.args, " ")
	for _, want := range []string{"model_providers.aranea.base_url=" + base + "/v1", "model_providers.aranea.env_key=ARANEA_GW_KEY", "model_providers.aranea.wire_api=responses", "model_provider=aranea", "model=group/coding"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("codex args missing %q: %s", want, joined)
		}
	}
	if x.env["ARANEA_GW_KEY"] != "tok" || strings.ContainsAny(joined, `"'`) {
		t.Fatalf("codex env/args = %+v", x)
	}
	if err := validateArgs(x.args); err != nil {
		t.Fatalf("codex gateway args must pass the .cmd shim check: %v", err)
	}
	g := gatewayLaunchFor("gemini", base, "tok", "gemini-2.5-pro", "gemini-2.5-pro", "k3")
	if g.env["GOOGLE_GEMINI_BASE_URL"] != base || g.env["GEMINI_API_KEY"] != "tok" || strings.Join(g.args, " ") != "-m gemini-2.5-pro" {
		t.Fatalf("gemini = %+v", g)
	}
}

func TestApplyEnvOverridesWithoutDuplicates(t *testing.T) {
	env := []string{"PATH=/bin", "ANTHROPIC_API_KEY=sk-user", "anthropic_base_url=old", "HOME=/h"}
	got := applyEnv(env, map[string]string{"ANTHROPIC_BASE_URL": "http://gw"}, []string{"ANTHROPIC_API_KEY"})
	want := []string{"PATH=/bin", "HOME=/h", "ANTHROPIC_BASE_URL=http://gw"}
	if !slices.Equal(got, want) {
		t.Fatalf("env = %v", got)
	}
	if same := applyEnv(env, nil, nil); !slices.Equal(same, env) {
		t.Fatal("no overrides must keep env")
	}
}

func TestAgentGatewayBindingIssueAndRevoke(t *testing.T) {
	u := newTestUsecase(t, gitInit(t))
	ctx := context.Background()
	if _, err := u.SetAgentGateway(ctx, AgentGateway{ID: "claude", Target: "glm-plan"}); err == nil {
		t.Fatal("no gateway running: binding must be refused")
	}
	port := &fakeGatewayPort{models: map[string]bool{"glm-plan": true, "glm-air": true}}
	SetGatewayPort(port)
	t.Cleanup(func() { SetGatewayPort(nil) })

	if _, err := u.SetAgentGateway(ctx, AgentGateway{ID: "cursor", Target: "glm-plan"}); err == nil {
		t.Fatal("tools without custom base url must be refused")
	}
	if _, err := u.SetAgentGateway(ctx, AgentGateway{ID: "claude", Target: "missing"}); err == nil {
		t.Fatal("unknown model must be refused")
	}
	if _, err := u.SetAgentGateway(ctx, AgentGateway{ID: "claude", Target: "glm-plan", Small: "glm-air", Workspace: "ws-1"}); err != nil {
		t.Fatal(err)
	}
	if b := u.GetAgentGateway(ctx, "claude"); b.Target != "glm-plan" || b.Small != "glm-air" || b.Workspace != "ws-1" {
		t.Fatalf("binding = %+v", b)
	}

	l, ok, err := u.planGatewayLaunch("claude", "term-1", "task-9")
	if err != nil || !ok || l.env["ANTHROPIC_AUTH_TOKEN"] == "" || !strings.HasSuffix(l.env["ANTHROPIC_BASE_URL"], "/gw") {
		t.Fatalf("launch = %+v %v %v", l, ok, err)
	}
	if len(port.issued) != 1 || port.issued[0] != "ws-1|task-9|claude|glm-plan,glm-air" {
		t.Fatalf("issued = %v", port.issued)
	}
	if _, ok, _ := u.planGatewayLaunch("codex", "term-2", ""); ok {
		t.Fatal("codex not bound: official subscription")
	}
	revokeGatewayKeys("term-1")
	if len(port.revoked) != 1 || port.revoked[0] != l.keyID {
		t.Fatalf("revoked = %v", port.revoked)
	}

	// ACP 任务：密钥归任务，任务结束时一并吊销；改回官方订阅后不再注入。
	env, err := u.GatewayEnvForACP("claude", "task-7", map[string]string{"ANTHROPIC_API_KEY": "sk-user", "KEEP": "1"})
	if err != nil || env["ANTHROPIC_AUTH_TOKEN"] == "" || env["ANTHROPIC_API_KEY"] != "" || env["KEEP"] != "1" {
		t.Fatalf("acp env = %v %v", env, err)
	}
	RevokeTaskTokens("task-7")
	if len(port.revoked) != 2 {
		t.Fatalf("task end must revoke: %v", port.revoked)
	}
	if _, err := u.SetAgentGateway(ctx, AgentGateway{ID: "claude"}); err != nil {
		t.Fatal(err)
	}
	if env, _ := u.GatewayEnvForACP("claude", "task-8", nil); env != nil {
		t.Fatalf("unbound: %v", env)
	}

	port.fail = true
	_, _ = u.SetAgentGateway(ctx, AgentGateway{ID: "gemini", Target: "glm-plan"})
	if _, _, err := u.planGatewayLaunch("gemini", "term-3", ""); err == nil {
		t.Fatal("issue failure must stop the launch instead of silently using the subscription")
	}
}

func TestBridgeLaunchArgsCarryTaskModel(t *testing.T) {
	u := newTestUsecase(t, gitInit(t))
	p, _ := findPreset("claude")
	if p.ModelFlag == "" {
		t.Skip("claude preset has no model flag")
	}
	if _, err := u.SetAgentSetting(context.Background(), AgentSetting{ID: "claude", Args: []string{"--verbose"}}); err != nil {
		t.Fatal(err)
	}
	b := &BridgeSession{u: u, preset: p}
	if got := b.launchArgs(context.Background()); got != nil {
		t.Fatalf("no task model: keep tool settings (nil args), got %v", got)
	}
	b.SetTaskModel("opus", "")
	got := b.launchArgs(context.Background())
	if len(got) < 3 || got[0] != p.ModelFlag || got[1] != "opus" || got[len(got)-1] != "--verbose" {
		t.Fatalf("task model must lead and tool args stay: %v", got)
	}
	b.args = []string{p.ModelFlag, "sonnet"}
	if got := b.launchArgs(context.Background()); slices.Contains(got, "opus") {
		t.Fatalf("explicit registration args win over the task model: %v", got)
	}
}
