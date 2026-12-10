package agent

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"aranea-agents/internal/biz"
	mcpconfig "aranea-agents/internal/mcp/config"
	"aranea-agents/internal/tools"
	"aranea-agents/internal/tools/browser"
	tooltrpc "aranea-agents/internal/tools/trpc"
	"aranea-agents/pkg/loggateway"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
	trpcmcpbroker "trpc.group/trpc-go/trpc-agent-go/tool/mcpbroker"
)

// buildToolsetsForAgent assembles runtime toolsets (P0-2 阶段A 分片形态)。
// The plan (enabled keys, batch-loaded catalog snapshot, confirmation gate) is
// loaded once per build by BuildTRPCLLMAgent and shared with the callback
// chain, eliminating the previous 3×N+1 GetTool loops.
//
// 流程：computeShardPlan（配置计算与单体路径同序等价，按装配组切片）→
// acquireShardPlan（分片缓存命中即复用，未命中仅重建该分片）→
// mergeShardProducts（治理/延迟/去重/消歧/别名横切处理对并集统一重放）→
// 确认门+装饰器（每次构建重放，策略变更不触发分片重建）。
//
// 返回的 retireUnits 是分片引用占位符（shardHoldToolSet）：调用方将其作为
// 缓存 entry 的 toolSets 持有，entry 换代/驱逐时经 graveyard 在在途 run
// 排空后 Close = 释放分片引用。共享分片产物本体由 shardCache 拥有，永不进
// entry/graveyard。第三返回值为分片计划（P0-2B 面元数据来源）。
func buildToolsetsForAgent(ctx context.Context, ag biz.Agent, deps TRPCBuilderDeps, plan *toolBuildPlan) (*tooltrpc.AssembledToolsets, []trpctool.ToolSet, *shardPlan, error) {
	lg := deps.Logger()
	eff := plan.eff

	// 计划期：完整复刻单体路径的配置计算（runtime config/平台默认/prune/
	// 工作区目录），随后切分为分片计划。
	phaseStart := time.Now()
	sp, err := computeShardPlan(ctx, ag, deps, plan)
	if err != nil {
		lg.Error("工具构建失败", loggateway.StepID("agent.tool_build"), loggateway.Str("agent_id", ag.ID), loggateway.Err(err))
		return nil, nil, nil, err
	}
	rtCfgMs := time.Since(phaseStart).Milliseconds()
	if sp == nil {
		lg.Info("工具构建：未启用任何工具", loggateway.StepID("agent.tool_build"), loggateway.Str("flow_status", "done"), loggateway.Str("agent_id", ag.ID))
		return nil, nil, nil, nil
	}
	lg.Info("工具构建中", loggateway.StepID("agent.tool_build"), loggateway.Str("flow_status", "done"), loggateway.Str("agent_id", ag.ID), loggateway.Int("shards", len(sp.specs)), loggateway.Int("mcp_servers", len(sp.mcpIdx)))

	// 获取+合并。
	phaseStart = time.Now()
	prods, releases, err := acquireShardPlan(ctx, globalShardCache, sp)
	if err != nil {
		lg.Error("工具构建失败", loggateway.StepID("agent.tool_build"), loggateway.Str("agent_id", ag.ID), loggateway.Err(err))
		return nil, nil, nil, err
	}
	ts, err := mergeShardProducts(ctx, sp, prods, releases, lg)
	if err != nil {
		lg.Error("工具构建失败", loggateway.StepID("agent.tool_build"), loggateway.Str("agent_id", ag.ID), loggateway.Err(err))
		return nil, nil, nil, err
	}
	buildMs := time.Since(phaseStart).Milliseconds()

	// retire 单元：每个未释放的分片引用包装为占位符，随 entry 生命周期释放。
	retireUnits := make([]trpctool.ToolSet, 0, len(sp.specs))
	for i, spec := range sp.specs {
		if releases[i] == nil {
			continue // 治理降级已释放（直连 MCP 分片）
		}
		retireUnits = append(retireUnits, newShardHoldToolSet(spec.id, releases[i]))
	}

	if shouldAttachContextRemaining(ag, eff) {
		ts.Tools = append(ts.Tools, newContextRemainingTool())
	}
	toolCount := len(ts.Tools) + len(ts.ToolSets)
	lg.Info("工具构建完成", loggateway.StepID("agent.tool_build"), loggateway.Str("flow_status", "done"), loggateway.Str("agent_id", ag.ID), loggateway.Int("tool_count", toolCount))
	phaseStart = time.Now()
	if plan.gate != nil {
		tooltrpc.ApplyConfirmationPolicy(ts, plan.gate.confirmationMap(ctx))
	}
	gateMs := time.Since(phaseStart).Milliseconds()
	// P0-G3 + P0-D + P2-E + P2-02: 应用工具装饰器（per-tool 超时覆盖 + 结果预算 + 确定性缓存 + 流式预算）。
	// 普通工具 Timeout=0，截止时间由回调链 ToolsExecutionTimeoutSec（默认 10min）提供；
	// plan_and_execute 等仍由装饰器 per-tool override 覆盖。10KB 结果截断仍生效。
	// ConcurrentSafe 网络工具启用确定性缓存；workspace file 族不缓存（写后读会脏）。
	// 流式工具（StreamableCall）获得 5min 流式超时 + 1MB 流式字节预算（P2-02）。
	phaseStart = time.Now()
	decorCfg := tools.DefaultDecoratorConfig(lg)
	if deps.Spill != nil && deps.Spill.Enabled() {
		decorCfg.Spill = deps.Spill // P0-2 批 B：灰闸 ON 才把 store 灌进 decorator 截断分支
	}
	tools.ApplyDecorators(ts, decorCfg)
	decorMs := time.Since(phaseStart).Milliseconds()
	lg.Info("工具构建子步骤耗时",
		loggateway.StepID("agent.tool_phases"),
		loggateway.Str("agent_id", ag.ID),
		loggateway.Int("eff_tools", len(eff)),
		loggateway.Int64("rt_cfg_ms", rtCfgMs), // 分片形态：含计划期全部配置计算（prune 并入）
		loggateway.Int64("prune_ms", 0),
		loggateway.Int64("build_ms", buildMs), // 分片形态：获取（命中复用/未命中重建）+ 合并重放
		loggateway.Int64("gate_ms", gateMs),
		loggateway.Int64("decor_ms", decorMs),
		loggateway.Int("shards", len(sp.specs)))
	return ts, retireUnits, sp, nil
}

// applyRuntimeToolConfigs merges each enabled tool's runtime config (catalog
// base + agent override) into the toolset config, reading from the per-build
// snapshot. Nil catalog (no ToolUC / nothing enabled) skips the merge.
func applyRuntimeToolConfigs(cfg *tooltrpc.ToolsetConfig, eff map[string]bool, catalog *toolBuildCatalog) {
	if cfg == nil {
		return
	}
	if catalog != nil && len(eff) > 0 {
		tooltrpc.ApplyRuntimeConfigMaps(cfg, catalog.mergedConfigMaps(eff))
	}
	if cfg.BrowserEnabled && cfg.Browser == nil {
		def := browser.DefaultPlaywrightMCPConfig()
		cfg.Browser = &def
	}
}

func applyWebResearchPlatformDefaults(ctx context.Context, deps TRPCBuilderDeps, cfg *tooltrpc.ToolsetConfig) {
	if cfg == nil || !cfg.WebResearch {
		return
	}
	if cfg.WebResearchCfg.Ready() {
		return
	}
	if deps.Sys != nil {
		if full, err := deps.Sys.GetWebResearch(ctx); err == nil {
			cfg.WebResearchCfg = tooltrpc.MergeWebResearchConfig(cfg.WebResearchCfg, full)
			if cfg.WebResearchCfg.Ready() {
				return
			}
		}
	}
	patched := tooltrpc.WebResearchConfigFromEnv(cfg.WebResearchCfg)
	if patched.Ready() {
		cfg.WebResearchCfg = patched
	}
}

// effKeysList 将有效工具键 map 转换为排序后的字符串列表。
// 用于 SplitCoreResidentTools 的输入。确定性排序保证缓存前缀稳定。
func effKeysList(eff map[string]bool) []string {
	keys := make([]string, 0, len(eff))
	for k := range eff {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func loadEffectiveToolKeys(ctx context.Context, deps TRPCBuilderDeps, agentID string) map[string]bool {
	m := map[string]bool{}
	// Use cached result when available to avoid redundant GetEffectiveTools DB call.
	if deps.CachedEffectiveTools != nil {
		if !deps.CachedEffectiveTools.ToolsEnabled {
			return m
		}
		for _, it := range deps.CachedEffectiveTools.Items {
			if it.Enabled {
				m[it.ToolKey] = true
			}
		}
		return m
	}
	if deps.AgentUC == nil || strings.TrimSpace(agentID) == "" {
		return m
	}
	eff, err := deps.AgentUC.GetEffectiveTools(ctx, agentID)
	if err != nil || !eff.ToolsEnabled {
		return m
	}
	for _, it := range eff.Items {
		if it.Enabled {
			m[it.ToolKey] = true
		}
	}
	return m
}

func resolveMCPServers(ctx context.Context, deps TRPCBuilderDeps, agentID string, lg loggateway.Logger) ([]tooltrpc.MCPServerConfig, error) {
	if deps.MCPTooling == nil {
		return nil, nil
	}
	servers, err := deps.MCPTooling.EffectiveServersForAgent(ctx, agentID)
	if err != nil || len(servers) == 0 {
		return nil, err
	}
	out := make([]tooltrpc.MCPServerConfig, 0, len(servers))
	platformAllowAdHoc := platformMCPAllowAdHocHTTP(ctx, deps)
	for _, s := range servers {
		cfg, ok := mcpToolServerConfig(ctx, deps, s, platformAllowAdHoc, lg)
		if !ok {
			continue
		}
		out = append(out, cfg)
	}
	return out, nil
}

// mcpToolServerConfig converts one effective MCP server row into a runtime
// toolset config. It is the single conversion path shared by agent builds
// (resolveMCPServers) and the startup connection pre-warm
// (PrewarmMCPToolSets) so both produce identical pool keys. Returns ok=false
// when the row is unusable (empty config, decrypt failure, parse failure) —
// the caller skips the row and keeps going.
func mcpToolServerConfig(ctx context.Context, deps TRPCBuilderDeps, s biz.EffectiveMCPServer, platformAllowAdHoc bool, lg loggateway.Logger) (tooltrpc.MCPServerConfig, bool) {
	key := strings.TrimSpace(s.ServerKey)
	if key == "" {
		key = strings.TrimSpace(s.ID)
	}
	cfgJSON := strings.TrimSpace(s.ConfigJSON)
	if cfgJSON == "" {
		return tooltrpc.MCPServerConfig{}, false
	}
	if deps.MCPTooling != nil && deps.MCPTooling.MCP() != nil {
		if dec, decErr := deps.MCPTooling.MCP().PrepareConfigJSONForRuntime(ctx, cfgJSON); decErr != nil {
			lg.Warn("MCP server config decrypt failed", loggateway.StepID("agent.tool_build"), loggateway.Str("server_key", key), loggateway.Err(decErr))
			return tooltrpc.MCPServerConfig{}, false
		} else if strings.TrimSpace(dec) != "" {
			cfgJSON = dec
		}
	}
	sc, err := mcpconfig.ParseServerConfigJSON(cfgJSON)
	if err != nil {
		lg.Warn("MCP server config parse failed", loggateway.StepID("agent.tool_build"), loggateway.Str("server_key", key), loggateway.Err(err))
		return tooltrpc.MCPServerConfig{}, false
	}
	dynamicPlatformOAuth := !sc.RequireUserCredentials && hasDynamicPlatformOAuth2(sc.Auth)
	var headers map[string]string
	if dynamicPlatformOAuth {
		headers = copyStaticMCPHeaders(sc.Headers)
	} else {
		headers = applyMCPAuthHeaders(ctx, key, sc, deps)
	}
	cfg := tooltrpc.MCPServerConfig{
		Name:                   key,
		Transport:              string(sc.Transport),
		ServerURL:              sc.URL,
		Command:                sc.Command,
		Args:                   sc.Args,
		Env:                    sc.Env,
		Headers:                headers,
		TimeoutSec:             normalizeMCPServerTimeout(sc.TimeoutSec),
		ToolPrefix:             sc.ToolPrefix,
		DisabledTools:          sc.DisabledTools,
		SessionReconnectMax:    sc.SessionReconnectMax,
		AllowAdHocHTTP:         tools.ProductionAllowAdHocHTTP(sc.AllowAdHocHTTP, platformAllowAdHoc),
		AdHocTimeoutSec:        normalizeMCPServerTimeout(sc.AdHocTimeoutSec),
		RequireUserCredentials: sc.RequireUserCredentials,
		AuthHeaderName:         strings.TrimSpace(sc.Auth.HeaderName),
	}
	if dynamicPlatformOAuth {
		cfg.PlatformAuthFingerprint = platformOAuth2Fingerprint(sc.Auth)
		cfg.PlatformHeaderInjector = buildPlatformOAuth2HeaderInjector(key, sc.Auth)
	}
	if sc.RequireUserCredentials && deps.MCPTooling != nil && deps.MCPTooling.MCP() != nil {
		mcpUC := deps.MCPTooling.MCP()
		serverKey := key
		staticHeaders := cfg.Headers
		authHeaderName := cfg.AuthHeaderName
		cfg.HeaderInjector = func(callCtx context.Context) (map[string]string, error) {
			uid := sessionUserID(callCtx)
			if uid == "" {
				return nil, fmt.Errorf("MCP server %q requires user credentials but invocation has no user", serverKey)
			}
			bizSC := biz.MCPServerConfig{
				Headers:                staticHeaders,
				Auth:                   biz.MCPAuthConfig{HeaderName: authHeaderName},
				RequireUserCredentials: true,
			}
			return mcpUC.ResolveUserAuthHeaders(callCtx, serverKey, uid, bizSC)
		}
	}
	return cfg, true
}

func resolveMCPBrokerConfig(ctx context.Context, deps TRPCBuilderDeps, agentID string) (*tooltrpc.MCPBrokerConfig, error) {
	servers, err := resolveMCPServers(ctx, deps, agentID, deps.Logger())
	if err != nil || len(servers) == 0 {
		return nil, err
	}
	cfg := buildMCPBrokerFromServers(servers, platformMCPAllowAdHocHTTP(ctx, deps))
	if cfg != nil {
		cfg.PlatformHeaderInjector = mcpPlatformAuthInjector(servers)
		cfg.HeaderInjector = mcpUserCredentialInjector(deps, servers)
	}
	return cfg, nil
}

// mcpPlatformAuthInjector resolves per-request platform OAuth2 headers for
// named broker servers without marking the broker shard non-cacheable.
func mcpPlatformAuthInjector(servers []tooltrpc.MCPServerConfig) func(context.Context, *trpcmcpbroker.HeaderInjectRequest) (map[string]string, error) {
	byName := make(map[string]func(context.Context) (map[string]string, error), len(servers))
	for _, s := range servers {
		if !s.RequireUserCredentials && s.PlatformHeaderInjector != nil {
			byName[s.Name] = s.PlatformHeaderInjector
		}
	}
	if len(byName) == 0 {
		return nil
	}
	return func(ctx context.Context, req *trpcmcpbroker.HeaderInjectRequest) (map[string]string, error) {
		if req == nil || req.IsAdHoc {
			return nil, nil
		}
		fn, ok := byName[strings.TrimSpace(req.Selector)]
		if !ok || fn == nil {
			return nil, nil
		}
		return fn(ctx)
	}
}

// mcpUserCredentialInjector returns an Invocation-time header injector for
// servers with RequireUserCredentials (E2E-P1-08). Build-time resolution is
// skipped because Invocation.Session is not available yet.
func mcpUserCredentialInjector(deps TRPCBuilderDeps, servers []tooltrpc.MCPServerConfig) func(context.Context, *trpcmcpbroker.HeaderInjectRequest) (map[string]string, error) {
	needUser := false
	byName := make(map[string]tooltrpc.MCPServerConfig, len(servers))
	for _, s := range servers {
		byName[s.Name] = s
		if s.RequireUserCredentials {
			needUser = true
		}
	}
	if !needUser || deps.MCPTooling == nil || deps.MCPTooling.MCP() == nil {
		return nil
	}
	mcpUC := deps.MCPTooling.MCP()
	return func(ctx context.Context, req *trpcmcpbroker.HeaderInjectRequest) (map[string]string, error) {
		if req == nil || req.IsAdHoc {
			// Never inject user secrets onto model-supplied ad-hoc URLs.
			return nil, nil
		}
		s, ok := byName[strings.TrimSpace(req.Selector)]
		if !ok || !s.RequireUserCredentials {
			return nil, nil
		}
		uid := sessionUserID(ctx)
		if uid == "" {
			return nil, fmt.Errorf("MCP server %q requires user credentials but invocation has no user", s.Name)
		}
		bizSC := biz.MCPServerConfig{
			Headers:                s.Headers,
			Auth:                   biz.MCPAuthConfig{HeaderName: s.AuthHeaderName},
			RequireUserCredentials: true,
		}
		return mcpUC.ResolveUserAuthHeaders(ctx, s.Name, uid, bizSC)
	}
}

func platformMCPAllowAdHocHTTP(ctx context.Context, deps TRPCBuilderDeps) bool {
	if deps.Sys == nil {
		return false
	}
	s, err := deps.Sys.Get(ctx)
	if err != nil {
		return false
	}
	return s.MCPAllowAdHocHTTP
}

func buildMCPBrokerFromServers(servers []tooltrpc.MCPServerConfig, platformAllowAdHoc bool) *tooltrpc.MCPBrokerConfig {
	if len(servers) == 0 {
		return nil
	}
	var allowAdHoc bool
	var adHocTimeout int
	for _, s := range servers {
		if s.AllowAdHocHTTP {
			allowAdHoc = true
		}
		if s.AdHocTimeoutSec > adHocTimeout {
			adHocTimeout = s.AdHocTimeoutSec
		}
	}
	return &tooltrpc.MCPBrokerConfig{
		Servers:         servers,
		AllowAdHocHTTP:  tools.ProductionAllowAdHocHTTP(allowAdHoc, platformAllowAdHoc),
		AdHocTimeoutSec: adHocTimeout,
	}
}

func sessionUserID(ctx context.Context) string {
	if inv, ok := trpcagent.InvocationFromContext(ctx); ok && inv != nil && inv.Session != nil {
		return strings.TrimSpace(inv.Session.UserID)
	}
	return ""
}

func applyMCPAuthHeaders(ctx context.Context, serverKey string, sc mcpconfig.ServerConfig, deps TRPCBuilderDeps) map[string]string {
	headers := make(map[string]string, len(sc.Headers)+1)
	for k, v := range sc.Headers {
		headers[k] = v
	}
	// E2E-P1-08: RequireUserCredentials must be resolved at Invocation/tool-call
	// time via MCPBrokerConfig.HeaderInjector. Agent build has no Invocation yet,
	// so only copy static headers here and skip user + static-auth fallback.
	if sc.RequireUserCredentials {
		return headers
	}
	authType := strings.ToLower(strings.TrimSpace(sc.Auth.Type))
	key := strings.TrimSpace(sc.Auth.APIKey)
	if strings.HasPrefix(authType, "oauth2") {
		token, err := ResolveMCPAuthToken(ctx, serverKey, sc.Auth)
		switch {
		case err == nil && token != "":
			key = token
		case err != nil && authType == "oauth2_static":
			// oauth2_static 守卫：令牌缺失/已过期时禁止回退使用同一个（已过期）的
			// access_token——否则过期凭证被静默继续注入，401 被掩盖成工具调用失败。
			// 留空 key → 不注入 auth header，让连接/探活显式失败以提示重新配置。
			deps.Logger().Warn("MCP auth: oauth2_static token unavailable, auth header skipped",
				loggateway.StepID("agent.tool_build"),
				loggateway.Str("server_key", serverKey),
				loggateway.Err(err))
		case strings.TrimSpace(sc.Auth.AccessToken) != "":
			key = strings.TrimSpace(sc.Auth.AccessToken)
		}
	}
	if key == "" {
		return headers
	}
	headerName := strings.TrimSpace(sc.Auth.HeaderName)
	switch authType {
	case "api_key", "bearer", "", "oauth2", "oauth2_static", "oauth2_client_credentials", "oauth2_refresh":
		if headerName == "" {
			headerName = "Authorization"
		}
		if strings.EqualFold(headerName, "Authorization") && !strings.HasPrefix(strings.ToLower(key), "bearer ") {
			headers[headerName] = "Bearer " + key
		} else {
			headers[headerName] = key
		}
	default:
		if headerName != "" {
			headers[headerName] = key
		} else {
			// Unknown auth type with no header_name: log a warning rather than
			// silently discarding the credential, which would cause auth bypass.
			deps.Logger().Warn("MCP auth: unknown auth type with empty header_name, credential not applied",
				loggateway.StepID("agent.tool_build"),
				loggateway.Str("server_key", serverKey),
				loggateway.Str("auth_type", authType))
		}
	}
	return headers
}

func copyStaticMCPHeaders(src map[string]string) map[string]string {
	out := make(map[string]string, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func hasDynamicPlatformOAuth2(auth mcpconfig.AuthConfig) bool {
	authType := strings.ToLower(strings.TrimSpace(auth.Type))
	switch authType {
	case "oauth2", "oauth2_client_credentials", "oauth2_refresh":
	default:
		return false
	}
	if strings.TrimSpace(auth.TokenURL) == "" {
		return false
	}
	return strings.TrimSpace(auth.ClientID) != "" || strings.TrimSpace(auth.RefreshToken) != ""
}

func platformOAuth2Fingerprint(auth mcpconfig.AuthConfig) string {
	return oauth2CacheKey(
		strings.ToLower(strings.TrimSpace(auth.Type)),
		strings.TrimSpace(auth.TokenURL),
		strings.TrimSpace(auth.ClientID),
		auth.ClientSecret,
		auth.RefreshToken,
		strings.TrimSpace(auth.Scope),
		strings.TrimSpace(auth.HeaderName),
	)
}

func buildPlatformOAuth2HeaderInjector(serverKey string, auth mcpconfig.AuthConfig) func(context.Context) (map[string]string, error) {
	headerName := strings.TrimSpace(auth.HeaderName)
	if headerName == "" {
		headerName = "Authorization"
	}
	fallbackToken := strings.TrimSpace(auth.AccessToken)
	return func(callCtx context.Context) (map[string]string, error) {
		if callCtx == nil {
			callCtx = context.Background()
		}
		tok, err := ResolveMCPAuthToken(callCtx, serverKey, auth)
		if err != nil || strings.TrimSpace(tok) == "" {
			if fallbackToken != "" {
				tok = fallbackToken
			} else if err != nil {
				return nil, err
			} else {
				return nil, nil
			}
		}
		val := strings.TrimSpace(tok)
		if strings.EqualFold(headerName, "Authorization") && !strings.HasPrefix(strings.ToLower(val), "bearer ") {
			val = "Bearer " + val
		}
		return map[string]string{headerName: val}, nil
	}
}
