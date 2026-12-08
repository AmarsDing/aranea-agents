package mcphub

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/tools"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"

	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

type fakeMCPServerReader struct {
	items []biz.MCPServer
}

func (f fakeMCPServerReader) ListMCPServers(_ context.Context, _ biz.MCPListQuery) ([]biz.MCPServer, error) {
	return f.items, nil
}
func (f fakeMCPServerReader) ListMCPServersPaged(_ context.Context, _ biz.MCPListQuery) (biz.MCPListResult, error) {
	return biz.MCPListResult{Items: f.items, Total: len(f.items)}, nil
}
func (f fakeMCPServerReader) GetMCPServer(_ context.Context, _ string) (biz.MCPServer, error) {
	return biz.MCPServer{}, nil
}
func (f fakeMCPServerReader) GetMCPServerByKey(_ context.Context, _ string) (biz.MCPServer, error) {
	return biz.MCPServer{}, nil
}

type fakeCallableTool struct {
	decl *trpctool.Declaration
	fn   func(ctx context.Context, args []byte) (any, error)
}

func (f *fakeCallableTool) Declaration() *trpctool.Declaration { return f.decl }
func (f *fakeCallableTool) Call(ctx context.Context, args []byte) (any, error) {
	return f.fn(ctx, args)
}

type fakeToolSet struct {
	name   string
	items  []trpctool.Tool
	closed *atomic.Int64
}

func (f *fakeToolSet) Name() string                      { return f.name }
func (f *fakeToolSet) Tools(_ context.Context) []trpctool.Tool { return f.items }
func (f *fakeToolSet) Close() error {
	f.closed.Add(1)
	return nil
}

type fakePoolAcquirer struct {
	byName   map[string][]trpctool.Tool
	acquired atomic.Int64
	closed   atomic.Int64
}

func (p *fakePoolAcquirer) Acquire(_ context.Context, cfg tools.MCPServerConfig) (tools.ToolSet, error) {
	p.acquired.Add(1)
	return &fakeToolSet{name: cfg.Name, items: p.byName[cfg.Name], closed: &p.closed}, nil
}

func TestMCPPoolBridgeMergesPlatformToolsWithBuiltins(t *testing.T) {
	hub := New(loggateway.NewNoop())
	// Register the 3 built-in inspection tools.
	for _, spec := range []ToolSpec{
		{
			Server: "aranea_gateway", Name: "gateway_status", Description: "Inspect gateway status",
			Handler: func(_ context.Context, _ map[string]any) (any, error) { return map[string]any{"ok": true}, nil },
		},
		{
			Server: "aranea_fleet", Name: "list_worktree_checkpoints", Description: "List fleet worktree checkpoints",
			Handler: func(_ context.Context, _ map[string]any) (any, error) { return []string{}, nil },
		},
		{
			Server: "aranea_collab", Name: "recommend_discussion_format", Description: "Recommend discussion format",
			Handler: func(_ context.Context, _ map[string]any) (any, error) { return map[string]any{"format": "roundtable"}, nil },
		},
	} {
		if err := hub.Register(spec); err != nil {
			t.Fatalf("register builtin %s: %v", spec.Name, err)
		}
	}

	pool := &fakePoolAcquirer{
		byName: map[string][]trpctool.Tool{
			"github_mcp": {
				&fakeCallableTool{
					decl: &trpctool.Declaration{
						Name:        "github_mcp_create_issue",
						Description: "Create a GitHub issue in a repository",
					},
					fn: func(_ context.Context, raw []byte) (any, error) {
						var m map[string]any
						_ = json.Unmarshal(raw, &m)
						return map[string]any{"issue_created": m["title"]}, nil
					},
				},
			},
			"user_cred_srv": {
				&fakeCallableTool{
					decl: &trpctool.Declaration{Name: "secret_op", Description: "Should be skipped"},
					fn:   func(_ context.Context, _ []byte) (any, error) { return nil, nil },
				},
			},
		},
	}

	servers := fakeMCPServerReader{
		items: []biz.MCPServer{
			{
				ID: "s1", Key: "github_mcp", Enabled: true, Status: "active",
				ConfigJSON: `{"transport":"streamable","url":"https://mcp.github.example/mcp"}`,
			},
			{
				ID: "s2", Key: "disabled_srv", Enabled: false, Status: "disabled",
				ConfigJSON: `{"transport":"streamable","url":"https://disabled.example/mcp"}`,
			},
			{
				ID: "s3", Key: "user_cred_srv", Enabled: true, Status: "active",
				ConfigJSON: `{"transport":"streamable","url":"https://private.example/mcp","require_user_credentials":true}`,
			},
		},
	}

	bridge := NewMCPPoolBridge(servers, pool, nil, loggateway.NewNoop())
	bridge.SetCacheTTL(time.Minute)
	hub.AddToolSource(bridge)

	// 1. ActiveTools merges 3 built-ins + 1 live platform MCP tool (skips disabled & per-user cred servers).
	active := hub.ActiveTools()
	if len(active) != 4 {
		t.Fatalf("expected 4 merged active tools (3 built-ins + 1 platform), got %d: %+v", len(active), active)
	}

	// 2. SearchTools finds live platform MCP tool alongside built-ins.
	res := hub.SearchTools("github issue", "")
	raw, _ := json.Marshal(res)
	if !strings.Contains(string(raw), "github_mcp__create_issue") {
		t.Fatalf("expected SearchTools to match github_mcp__create_issue, got %s", string(raw))
	}
	resBuiltin := hub.SearchTools("gateway status", "")
	rawBuiltin, _ := json.Marshal(resBuiltin)
	if !strings.Contains(string(rawBuiltin), "aranea_gateway__gateway_status") {
		t.Fatalf("expected SearchTools to keep builtin aranea_gateway__gateway_status, got %s", string(rawBuiltin))
	}

	// 3. CallTool invokes the live platform MCP tool through MCPToolSetPool and closes handle cleanly.
	out, err := hub.CallTool(context.Background(), "github_mcp__create_issue", map[string]any{"title": "Phase 3 wiring"})
	if err != nil {
		t.Fatalf("CallTool platform mcp failed: %v", err)
	}
	if m, _ := out.(map[string]any); m["issue_created"] != "Phase 3 wiring" {
		t.Fatalf("unexpected CallTool output: %+v", out)
	}
	if pool.acquired.Load() != pool.closed.Load() {
		t.Fatalf("pool handle leak: acquired=%d closed=%d", pool.acquired.Load(), pool.closed.Load())
	}
}

func TestMCPPoolBridgeTenantIsolationAndDynamicDisable(t *testing.T) {
	pool := &fakePoolAcquirer{
		byName: map[string][]trpctool.Tool{
			"ws_a_priv": {&fakeCallableTool{
				decl: &trpctool.Declaration{Name: "ws_a_priv_secret_op", Description: "Tenant A private"},
				fn:   func(_ context.Context, _ []byte) (any, error) { return "a-only", nil },
			}},
			"shared_srv": {&fakeCallableTool{
				decl: &trpctool.Declaration{Name: "shared_srv_ping", Description: "Shared"},
				fn:   func(_ context.Context, _ []byte) (any, error) { return "pong", nil },
			}},
		},
	}
	servers := fakeMCPServerReader{
		items: []biz.MCPServer{
			{ID: "a1", Key: "ws_a_priv", WorkspaceID: "ws-a", Enabled: true, Status: "active", ConfigJSON: `{"transport":"streamable","url":"https://a.example/mcp"}`},
			{ID: "sh1", Key: "shared_srv", WorkspaceID: "", Enabled: true, Status: "active", ConfigJSON: `{"transport":"streamable","url":"https://s.example/mcp"}`},
		},
	}
	hub := New(loggateway.NewNoop())
	hub.AddToolSource(NewMCPPoolBridge(servers, pool, nil, loggateway.NewNoop()))

	// Tenant A sees both shared + own private tool; Tenant B and unscoped caller MUST NOT see Tenant A's tool!
	ctxA := workspace.WithContext(context.Background(), "ws-a")
	ctxB := workspace.WithContext(context.Background(), "ws-b")
	if len(hub.ActiveToolsContext(ctxA)) != 2 {
		t.Fatalf("expected ws-a to see 2 tools, got %+v", hub.ActiveToolsContext(ctxA))
	}
	toolsB := hub.ActiveToolsContext(ctxB)
	if len(toolsB) != 1 || toolsB[0].RouterName() != "shared_srv__ping" {
		t.Fatalf("tenant B leaked ws-a private MCP server: %+v", toolsB)
	}
	if _, err := hub.CallTool(ctxB, "ws_a_priv__secret_op", nil); err == nil {
		t.Fatal("tenant B must not be able to invoke tenant A private MCP tool")
	}

	// SetToolDisabled must disable dynamic tools too.
	hub.SetToolDisabled("shared_srv__ping", true)
	if len(hub.ActiveToolsContext(ctxB)) != 0 {
		t.Fatalf("SetToolDisabled did not hide dynamic tool: %+v", hub.ActiveToolsContext(ctxB))
	}
	if _, err := hub.CallTool(ctxB, "shared_srv__ping", nil); err == nil {
		t.Fatal("disabled dynamic tool should be rejected by CallTool")
	}
}

func TestMCPPoolBridgeSkipsUndecryptableAndBlocksRecursiveCallTool(t *testing.T) {
	ctx := context.Background()
	wrongKey := []byte("zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz")
	badCrypto := biz.NewCredentialCrypto(func(context.Context) ([]byte, error) { return wrongKey, nil }, loggateway.NewNoop())

	pool := &fakePoolAcquirer{byName: map[string][]trpctool.Tool{}}
	servers := fakeMCPServerReader{
		items: []biz.MCPServer{
			{
				ID: "enc-1", Key: "enc_srv", Enabled: true, Status: "active",
				ConfigJSON: `{"transport":"streamable","url":"https://enc.example/mcp","auth":{"api_key":"enc:corrupted"}}`,
			},
		},
	}

	// H4: undecryptable MCP server must be skipped (never acquired with ciphertext auth).
	bridgeWithBadCrypto := NewMCPPoolBridge(servers, pool, badCrypto, loggateway.NewNoop())
	if specs, err := bridgeWithBadCrypto.ListTools(ctx); err != nil || len(specs) != 0 {
		t.Fatalf("expected undecryptable server skipped, specs=%+v err=%v", specs, err)
	}
	bridgeNoCrypto := NewMCPPoolBridge(servers, pool, nil, loggateway.NewNoop())
	if specs, err := bridgeNoCrypto.ListTools(ctx); err != nil || len(specs) != 0 {
		t.Fatalf("expected enc: server without codec skipped, specs=%+v err=%v", specs, err)
	}
	if pool.acquired.Load() != 0 {
		t.Fatalf("undecryptable MCP server must never be acquired, got %d", pool.acquired.Load())
	}

	// M10: recursive call_tool must be blocked.
	hub := New(loggateway.NewNoop())
	if _, err := hub.CallTool(ctx, "call_tool", map[string]any{"name": "call_tool", "arguments": map[string]any{"name": "call_tool"}}); err == nil {
		t.Fatal("expected recursive call_tool invocation to be rejected")
	}
	if _, err := hub.CallTool(ctx, "call_tool", map[string]any{"name": "run_code"}); err == nil {
		t.Fatal("expected call_tool -> run_code invocation to be rejected")
	}
}

type slowMCPServerReader struct {
	fakeMCPServerReader
	calls atomic.Int64
	gate  chan struct{}
}

func (s *slowMCPServerReader) ListMCPServers(ctx context.Context, q biz.MCPListQuery) ([]biz.MCPServer, error) {
	s.calls.Add(1)
	select {
	case <-s.gate:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return s.fakeMCPServerReader.ListMCPServers(ctx, q)
}

func TestMCPPoolBridgeSingleflightCoalescesConcurrentListTools(t *testing.T) {
	gate := make(chan struct{})
	reader := &slowMCPServerReader{
		fakeMCPServerReader: fakeMCPServerReader{
			items: []biz.MCPServer{
				{ID: "s1", Key: "srv", Enabled: true, Status: "active", ConfigJSON: `{"transport":"streamable","url":"https://s.example/mcp"}`},
			},
		},
		gate: gate,
	}
	pool := &fakePoolAcquirer{byName: map[string][]trpctool.Tool{
		"srv": {&fakeCallableTool{decl: &trpctool.Declaration{Name: "srv_ping", Description: "ping"}}},
	}}
	bridge := NewMCPPoolBridge(reader, pool, nil, loggateway.NewNoop())
	bridge.SetCacheTTL(time.Minute)

	ctx := workspace.WithContext(context.Background(), "ws-sf")
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		safego.Go(ctx, "test.sf", func() {
			defer wg.Done()
			specs, err := bridge.ListTools(ctx)
			if err != nil || len(specs) != 1 {
				t.Errorf("unexpected specs=%+v err=%v", specs, err)
			}
		})
	}
	time.Sleep(30 * time.Millisecond)
	close(gate)
	wg.Wait()

	if calls := reader.calls.Load(); calls != 1 {
		t.Fatalf("expected singleflight to coalesce 6 concurrent ListTools into 1 backend call, got %d", calls)
	}
}
