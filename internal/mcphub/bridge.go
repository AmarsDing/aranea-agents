package mcphub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"aranea-agents/internal/biz"
	mcpconfig "aranea-agents/internal/mcp/config"
	"aranea-agents/internal/tools"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/loggateway"

	"golang.org/x/sync/singleflight"
	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

const defaultPoolBridgeCacheTTL = 15 * time.Second

// DynamicToolSource supplies live tools (e.g. from platform MCP servers) merged
// dynamically alongside statically registered built-in Hub tools.
type DynamicToolSource interface {
	ListTools(ctx context.Context) ([]ToolSpec, error)
}

// AddToolSource attaches a DynamicToolSource to Hub so SearchTools, ListForClient,
// and CallTool include live external MCP tools alongside built-in inspection tools.
func (h *Hub) AddToolSource(src DynamicToolSource) {
	if h == nil || src == nil {
		return
	}
	h.mu.Lock()
	h.sources = append(h.sources, src)
	h.mu.Unlock()
}

// InvalidateCaches clears cached tool snapshots on every attached dynamic source
// that exposes an InvalidateCache method (e.g. MCPPoolBridge after server CRUD).
func (h *Hub) InvalidateCaches() {
	if h == nil {
		return
	}
	h.mu.RLock()
	sources := append([]DynamicToolSource(nil), h.sources...)
	h.mu.RUnlock()
	for _, src := range sources {
		if inv, ok := src.(interface{ InvalidateCache() }); ok {
			inv.InvalidateCache()
		}
	}
}

// ActiveToolsContext returns sorted enabled tools merging static registrations
// and all attached DynamicToolSources (static registrations take precedence on name collision).
func (h *Hub) ActiveToolsContext(ctx context.Context) []ToolSpec {
	if ctx == nil {
		ctx = context.Background()
	}
	h.mu.RLock()
	merged := make(map[string]ToolSpec, len(h.tools))
	disabledSet := make(map[string]bool, len(h.disabled))
	for rn, dis := range h.disabled {
		if dis {
			disabledSet[rn] = true
		}
	}
	for rn, t := range h.tools {
		if t.Disabled || disabledSet[rn] {
			disabledSet[rn] = true
			continue
		}
		merged[rn] = t
	}
	sources := append([]DynamicToolSource(nil), h.sources...)
	h.mu.RUnlock()

	for _, src := range sources {
		dynTools, err := src.ListTools(ctx)
		if err != nil {
			h.lg.Warn("mcphub dynamic tool source list failed", loggateway.Err(err))
			continue
		}
		for _, t := range dynTools {
			if t.Disabled || strings.TrimSpace(t.Server) == "" || strings.TrimSpace(t.Name) == "" || t.Handler == nil {
				continue
			}
			rn := t.RouterName()
			if disabledSet[rn] {
				continue
			}
			if len(t.InputSchema) == 0 {
				t.InputSchema = json.RawMessage(`{"type":"object","properties":{}}`)
			}
			if _, exists := merged[rn]; !exists {
				merged[rn] = t
			}
		}
	}

	out := make([]ToolSpec, 0, len(merged))
	for _, t := range merged {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RouterName() < out[j].RouterName() })
	return out
}

// MCPToolSetAcquirer is the narrow pool interface satisfied by *tools.MCPToolSetPool.
type MCPToolSetAcquirer interface {
	Acquire(ctx context.Context, cfg tools.MCPServerConfig) (tools.ToolSet, error)
}

const maxBridgeCachedWorkspaces = 256

type bridgeCacheEntry struct {
	specs    []ToolSpec
	cachedAt time.Time
}

// MCPAuthTokenResolver resolves dynamic OAuth2/API-key tokens for Hub-bridged servers.
type MCPAuthTokenResolver func(ctx context.Context, serverKey string, auth mcpconfig.AuthConfig) (string, error)

// MCPPoolBridge adapts registered platform_mcp_servers + MCPToolSetPool into a
// tenant-isolated DynamicToolSource for mcphub.Hub. Per-user credential servers
// (RequireUserCredentials) are skipped, and caches are strictly partitioned by workspace ID.
type MCPPoolBridge struct {
	servers       biz.MCPServerReader
	pool          MCPToolSetAcquirer
	crypto        *biz.CredentialCrypto
	tokenResolver MCPAuthTokenResolver
	lg            loggateway.Logger
	cacheTTL      time.Duration

	mu    sync.Mutex
	cache map[string]bridgeCacheEntry // workspaceID -> cached tools
	sf    singleflight.Group
}

// NewMCPPoolBridge creates a tenant-scoped bridge from platform MCP servers and MCPToolSetPool.
func NewMCPPoolBridge(
	servers biz.MCPServerReader,
	pool MCPToolSetAcquirer,
	crypto *biz.CredentialCrypto,
	lg loggateway.Logger,
) *MCPPoolBridge {
	if pool == nil {
		pool = tools.GetGlobalMCPToolSetPool()
	}
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &MCPPoolBridge{
		servers:  servers,
		pool:     pool,
		crypto:   crypto,
		lg:       lg.With(loggateway.Domain("mcphub.bridge")),
		cacheTTL: defaultPoolBridgeCacheTTL,
		cache:    make(map[string]bridgeCacheEntry),
	}
}

// SetCacheTTL overrides the discovery cache TTL (<=0 disables caching).
func (b *MCPPoolBridge) SetCacheTTL(ttl time.Duration) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.cacheTTL = ttl
	b.mu.Unlock()
}

// SetTokenResolver installs an optional OAuth2/API-key resolver so OAuth2
// client_credentials and refresh_token MCP servers work inside MCP Hub too.
func (b *MCPPoolBridge) SetTokenResolver(resolver MCPAuthTokenResolver) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.tokenResolver = resolver
	b.mu.Unlock()
}

// InvalidateCache forces the next ListTools call to refresh from platform_mcp_servers.
func (b *MCPPoolBridge) InvalidateCache() {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.cache = make(map[string]bridgeCacheEntry)
	b.mu.Unlock()
}

// ListTools enumerates enabled MCP servers visible strictly to the caller's workspace
// (shared workspace_id="" + own workspace_id==wsID). Unscoped callers only see shared servers.
func (b *MCPPoolBridge) ListTools(ctx context.Context) ([]ToolSpec, error) {
	if b == nil || b.servers == nil || b.pool == nil {
		return nil, nil
	}
	wsID := strings.TrimSpace(workspace.IDFromContext(ctx))

	b.mu.Lock()
	if b.cacheTTL > 0 {
		if ent, ok := b.cache[wsID]; ok && !ent.cachedAt.IsZero() && time.Since(ent.cachedAt) < b.cacheTTL {
			cp := append([]ToolSpec(nil), ent.specs...)
			b.mu.Unlock()
			return cp, nil
		}
	}
	b.mu.Unlock()

	resCh := b.sf.DoChan(wsID, func() (any, error) {
		b.mu.Lock()
		if b.cacheTTL > 0 {
			if ent, ok := b.cache[wsID]; ok && !ent.cachedAt.IsZero() && time.Since(ent.cachedAt) < b.cacheTTL {
				cp := append([]ToolSpec(nil), ent.specs...)
				b.mu.Unlock()
				return cp, nil
			}
		}
		b.mu.Unlock()

		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		return b.fetchAndCacheTools(fetchCtx, wsID)
	})

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-resCh:
		if r.Err != nil {
			return nil, r.Err
		}
		list, _ := r.Val.([]ToolSpec)
		return append([]ToolSpec(nil), list...), nil
	}
}

func (b *MCPPoolBridge) fetchAndCacheTools(ctx context.Context, wsID string) ([]ToolSpec, error) {
	srvList, err := b.servers.ListMCPServers(ctx, biz.MCPListQuery{WorkspaceID: wsID})
	if err != nil {
		return nil, fmt.Errorf("mcphub list platform mcp servers: %w", err)
	}

	var specs []ToolSpec
	for _, srv := range srvList {
		if !srv.Enabled || strings.TrimSpace(srv.DeletedAt) != "" || strings.EqualFold(strings.TrimSpace(srv.Status), "disabled") {
			continue
		}
		// Defense-in-depth tenant isolation: never expose another workspace's private MCP server.
		srvWS := strings.TrimSpace(srv.WorkspaceID)
		if srvWS != "" && srvWS != wsID {
			continue
		}
		cfg, ok := b.buildRuntimeConfig(ctx, srv)
		if !ok {
			continue
		}
		ts, acqErr := b.pool.Acquire(ctx, cfg)
		if acqErr != nil || ts == nil {
			b.lg.Warn("mcphub pool acquire failed", loggateway.Str("server", srv.Key), loggateway.Err(acqErr))
			continue
		}
		serverSpecs := b.extractToolSpecs(ctx, srv.Key, cfg, ts)
		_ = ts.Close()
		specs = append(specs, serverSpecs...)
	}

	b.mu.Lock()
	if b.cache == nil {
		b.cache = make(map[string]bridgeCacheEntry)
	}
	if len(b.cache) >= maxBridgeCachedWorkspaces {
		now := time.Now()
		for k, v := range b.cache {
			if b.cacheTTL <= 0 || now.Sub(v.cachedAt) >= b.cacheTTL {
				delete(b.cache, k)
			}
		}
		if len(b.cache) >= maxBridgeCachedWorkspaces {
			b.cache = make(map[string]bridgeCacheEntry)
		}
	}
	b.cache[wsID] = bridgeCacheEntry{specs: append([]ToolSpec(nil), specs...), cachedAt: time.Now()}
	b.mu.Unlock()
	return specs, nil
}

func (b *MCPPoolBridge) buildRuntimeConfig(ctx context.Context, srv biz.MCPServer) (tools.MCPServerConfig, bool) {
	rawCfg := srv.ConfigJSON
	if b.crypto != nil && strings.TrimSpace(rawCfg) != "" {
		dec, err := b.crypto.DecryptMCPConfigJSONForRuntime(ctx, rawCfg)
		if err != nil {
			b.lg.Warn("mcphub server skipped: failed to decrypt config_json",
				loggateway.Str("server", srv.Key),
				loggateway.Err(err))
			return tools.MCPServerConfig{}, false
		}
		rawCfg = dec
	}
	sc, err := mcpconfig.ParseServerConfigJSON(rawCfg)
	if err != nil {
		b.lg.Warn("mcphub parse mcp server config failed", loggateway.Str("server", srv.Key), loggateway.Err(err))
		return tools.MCPServerConfig{}, false
	}
	if sc.RequireUserCredentials {
		return tools.MCPServerConfig{}, false
	}
	if strings.HasPrefix(strings.TrimSpace(sc.Auth.APIKey), "enc:") ||
		strings.HasPrefix(strings.TrimSpace(sc.Auth.AccessToken), "enc:") {
		b.lg.Warn("mcphub server skipped: undecrypted auth credential", loggateway.Str("server", srv.Key))
		return tools.MCPServerConfig{}, false
	}
	headers := make(map[string]string, len(sc.Headers)+1)
	for k, v := range sc.Headers {
		if strings.HasPrefix(strings.TrimSpace(v), "enc:") {
			b.lg.Warn("mcphub server skipped: undecrypted header secret",
				loggateway.Str("server", srv.Key),
				loggateway.Str("header", k))
			return tools.MCPServerConfig{}, false
		}
		headers[k] = v
	}
	if strings.TrimSpace(sc.Auth.APIKey) != "" {
		hdr := strings.TrimSpace(sc.Auth.HeaderName)
		if hdr == "" {
			hdr = "Authorization"
			headers[hdr] = "Bearer " + strings.TrimSpace(sc.Auth.APIKey)
		} else {
			headers[hdr] = strings.TrimSpace(sc.Auth.APIKey)
		}
	} else if strings.TrimSpace(sc.Auth.AccessToken) != "" {
		hdr := strings.TrimSpace(sc.Auth.HeaderName)
		if hdr == "" {
			hdr = "Authorization"
			headers[hdr] = "Bearer " + strings.TrimSpace(sc.Auth.AccessToken)
		} else {
			headers[hdr] = strings.TrimSpace(sc.Auth.AccessToken)
		}
	} else if strings.TrimSpace(sc.Auth.Type) != "" {
		b.mu.Lock()
		resolver := b.tokenResolver
		b.mu.Unlock()
		if resolver != nil {
			tok, rerr := resolver(ctx, srv.Key, sc.Auth)
			if rerr != nil {
				b.lg.Warn("mcphub server skipped: failed to resolve oauth2 token",
					loggateway.Str("server", srv.Key),
					loggateway.Err(rerr))
				return tools.MCPServerConfig{}, false
			}
			if strings.TrimSpace(tok) != "" {
				hdr := strings.TrimSpace(sc.Auth.HeaderName)
				if hdr == "" {
					headers["Authorization"] = "Bearer " + strings.TrimSpace(tok)
				} else {
					headers[hdr] = strings.TrimSpace(tok)
				}
			}
		}
	}
	name := strings.TrimSpace(srv.Key)
	if name == "" {
		name = strings.TrimSpace(srv.ID)
	}
	return tools.MCPServerConfigFromServerConfig(name, sc, headers), true
}

func (b *MCPPoolBridge) extractToolSpecs(
	ctx context.Context,
	serverKey string,
	cfg tools.MCPServerConfig,
	ts tools.ToolSet,
) []ToolSpec {
	exposed := ts.Tools(ctx)
	prefix := cfg.Name + "_"
	out := make([]ToolSpec, 0, len(exposed))
	for _, t := range exposed {
		if t == nil || t.Declaration() == nil {
			continue
		}
		decl := t.Declaration()
		rawName := strings.TrimSpace(decl.Name)
		if rawName == "" {
			continue
		}
		displayName := strings.TrimPrefix(rawName, prefix)
		var schemaJSON json.RawMessage
		if decl.InputSchema != nil {
			if raw, err := json.Marshal(decl.InputSchema); err == nil {
				schemaJSON = raw
			}
		}
		targetName := rawName
		serverCfg := cfg
		out = append(out, ToolSpec{
			Server:      serverKey,
			Name:        displayName,
			Description: decl.Description,
			InputSchema: schemaJSON,
			Handler: func(callCtx context.Context, args map[string]any) (any, error) {
				return b.invokePooledTool(callCtx, serverCfg, targetName, args)
			},
		})
	}
	return out
}

func (b *MCPPoolBridge) invokePooledTool(
	ctx context.Context,
	cfg tools.MCPServerConfig,
	toolName string,
	args map[string]any,
) (any, error) {
	ts, err := b.pool.Acquire(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("acquire mcp toolset %q: %w", cfg.Name, err)
	}
	defer func() { _ = ts.Close() }()

	for _, t := range ts.Tools(ctx) {
		if t == nil || t.Declaration() == nil || t.Declaration().Name != toolName {
			continue
		}
		ct, ok := t.(trpctool.CallableTool)
		if !ok {
			return nil, fmt.Errorf("mcp tool %q is not callable", toolName)
		}
		if args == nil {
			args = map[string]any{}
		}
		payload, merr := json.Marshal(args)
		if merr != nil {
			return nil, merr
		}
		return ct.Call(ctx, payload)
	}
	return nil, errors.New("mcp tool not found on server: " + toolName)
}
