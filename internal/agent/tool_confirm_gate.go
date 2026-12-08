package agent

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"aranea-agents/internal/biz"
	bizcu "aranea-agents/internal/biz/computeruse"
	"aranea-agents/internal/biz/policyrule"
	biztool "aranea-agents/internal/biz/tool"
	plugintrpc "aranea-agents/internal/plugin/trpc"
	"aranea-agents/internal/tools"
	"aranea-agents/internal/tools/alias"
	serviceawaitreply "aranea-agents/internal/tools/serviceawaitreply"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/loggateway"
)

// confirmCatalogEntry records whether a catalog tool requires confirmation.
type confirmCatalogEntry struct {
	requiresConfirm bool
}

// toolsetRegistryNames returns the set of ToolSet names from the runtime
// tool registry. These names serve as prefixes in mounted tool declaration
// names (e.g., registryName "file" → mounted name "file_save_file").
// Derived dynamically from tools.Registry() so it stays in sync automatically.
func toolsetRegistryNames() map[string]bool {
	names := make(map[string]bool)
	for _, reg := range tools.Registry() {
		if reg.ToolSetFactory != nil {
			names[reg.Name] = true
		}
	}
	return names
}

type toolConfirmGate struct {
	catalog   map[string]confirmCatalogEntry
	plugin    plugintrpc.ConfirmationGuardConfig
	hasPlugin bool
	lg        loggateway.Logger
	// sessionGrants holds session-scoped "always allow for this session"
	// grants. It is a process-wide store shared across agent rebuilds;
	// entries are keyed by (sessionID, agentID, toolKey) so a grant never
	// leaks across sessions.
	sessionGrants *toolGrantStore
	// persistedGrant queries the DB-backed "always allow" grant tier.
	// A nil function disables the tier (treated as no grant).
	persistedGrant func(ctx context.Context, agentID, toolKey string) bool
	// agentID scopes persisted-grant lookups (declaration annotation filter
	// and execution gate share the same (agentID, toolKey) grant key).
	agentID string
	// agentKey is the runtime AgentKey used by computer-use sessions (not Agent.ID).
	agentKey string
	// injectionSuspected reports whether Observe marked this AgentKey as
	// screen-injection-suspected (M77 B3). Nil disables the check.
	injectionSuspected func(agentKey string) bool
}

// Confirmation decision reasons, recorded in logs for audit (Grok's
// decision_reason counterpart).
const (
	// confirmReasonDefaultAllow: the tool does not require confirmation.
	confirmReasonDefaultAllow = "default_allow"
	// confirmReasonGrantSession: allowed by a session-scoped grant.
	confirmReasonGrantSession = "grant_session"
	// confirmReasonGrantPersisted: allowed by a persisted grant.
	confirmReasonGrantPersisted = "grant_persisted"
	// confirmReasonPolicyCatalog: confirmation required by catalog policy.
	confirmReasonPolicyCatalog = "policy_catalog"
	// confirmReasonPolicyPlugin: confirmation required by plugin guard.
	confirmReasonPolicyPlugin = "policy_plugin"
	// confirmReasonPolicyDanger: confirmation forced by computer-use
	// danger-word content inspection (75 A5). Grants never bypass it —
	// a danger-word target prompts every single time.
	confirmReasonPolicyDanger = "policy_danger"
	// confirmReasonParamRuleAllow: a tool_param_rules allow rule matched
	// (79 R9) — catalog/plugin confirmation skipped (danger floor never is).
	confirmReasonParamRuleAllow = "param_rule_allow"
	// confirmReasonParamRuleAsk: a tool_param_rules ask rule matched (79 R9)
	// — confirmation forced; session/persisted grants still satisfy it.
	confirmReasonParamRuleAsk = "param_rule_ask"
	// confirmReasonPolicyAsk: a session/agent approval policy (mode=ask or
	// mode=auto — auto consumes identically to ask, D5/phase 2) forced
	// confirmation (P0-5); session/persisted grants still satisfy it.
	confirmReasonPolicyAsk = "policy_ask"
	// confirmReasonPolicyTrusted: a session/agent approval policy
	// (mode=trusted) pre-authorized the call — skips catalog/plugin/param-ask
	// confirmation. The computer-use danger floor is evaluated strictly
	// before this tier and can never be bypassed by it.
	confirmReasonPolicyTrusted = "policy_trusted"
	// confirmReasonWorkspaceWrite: writing/modifying files inside a user-bound
	// local session workspace requires user confirmation unless pre-approved
	// via trusted posture or session/persisted grant.
	confirmReasonWorkspaceWrite = "workspace_write"
)

func isWorkspaceFileWriteTool(toolName string) bool {
	n := strings.ToLower(strings.TrimSpace(toolName))
	switch n {
	case "save_file", "copy_file", "write_file", "replace_content", "diff_edit", "patch_file", "delete_file":
		return true
	}
	return strings.HasSuffix(n, "_save_file") ||
		strings.HasSuffix(n, "_copy_file") ||
		strings.HasSuffix(n, "_write_file") ||
		strings.HasSuffix(n, "_replace_content") ||
		strings.HasSuffix(n, "_diff_edit") ||
		strings.HasSuffix(n, "_patch_file") ||
		strings.HasSuffix(n, "_delete_file")
}

// confirmDecision is the outcome of the confirmation decision chain.
//
// policyAskDriven 标记本裁定由审批策略 ask/auto 分支驱动（含该分支内 grant
// 满足的 grant_skip 出口）；param rule / catalog / plugin 分支恒为 false。
// D5-f 裁决：source_mode=auto 投影以本位为显式驱动开关，param_rule_ask
// 驱动流程即使 ctx 携带 auto verdict 也不再误标（param 分支先于 policy
// 分支，auto 未驱动该流程）。
type confirmDecision struct {
	needsConfirm    bool
	reason          string
	policyAskDriven bool
}

// defaultToolGrantStore is the process-wide session-grant store. Session
// grants are lost on process restart (matching Grok's session grant
// semantics); the TTL bounds memory growth for long-running processes.
var defaultToolGrantStore = newToolGrantStore(time.Now)

// decide runs the confirmation decision chain:
//
//	danger floor → param rule verdict (79 R9) → approval policy (P0-5) →
//	policy (catalog/plugin) → persisted grant → session grant → prompt
//
// Grants are only consulted for tools that actually require confirmation;
// other tools short-circuit as default_allow. Approval-policy never verdicts
// are rejected upstream by the p3 gate (approval_policy_gate) and never
// reach this chain.
func (g *toolConfirmGate) decide(ctx context.Context, sessionID, agentID, toolName string, args []byte) confirmDecision {
	toolName = strings.TrimSpace(toolName)
	// Computer-use danger floor (75 A5 / M77 B3): danger-word content or a
	// session marked injection-suspected forces per-invocation confirmation.
	// Grants never bypass it.
	if g.computerUseForcedConfirm(toolName, args) {
		return confirmDecision{needsConfirm: true, reason: confirmReasonPolicyDanger}
	}
	// 79-runtime-governance R9：paramRuleGate（priority 3，循环守卫前）把命中
	// 裁定写入 ctx。allow 跳过 catalog/plugin 确认（danger floor 已在上方先行，
	// 永不被跳过）；ask 强制确认，session/persisted grant 仍可满足——与 catalog
	// 路径的 grant 语义对齐，approve_always 对 ask 规则同样生效。
	if v := paramRuleVerdictFromCtx(ctx); v != nil {
		switch v.effect {
		case policyrule.EffectAllow:
			return confirmDecision{needsConfirm: false, reason: confirmReasonParamRuleAllow}
		case policyrule.EffectAsk:
			if g.persistedGrant != nil && g.persistedGrant(ctx, agentID, toolName) {
				return confirmDecision{needsConfirm: false, reason: confirmReasonGrantPersisted}
			}
			if g.sessionGrants != nil && g.sessionGrants.HasSession(sessionID, agentID, toolName) {
				return confirmDecision{needsConfirm: false, reason: confirmReasonGrantSession}
			}
			// 审批策略 trusted 档位可满足 param rule ask（P0-5，与 grant 同语义；
			// danger floor 恒在其上，trusted 绝不可越过）。
			if pv := approvalPolicyVerdictFromCtx(ctx); pv != nil && pv.mode == biztool.ApprovalModeTrusted {
				return confirmDecision{needsConfirm: false, reason: confirmReasonPolicyTrusted}
			}
			return confirmDecision{needsConfirm: true, reason: confirmReasonParamRuleAsk}
		}
	}
	// P0-5 审批策略裁定（批 A12）：p3 审批 hook 已先于本闸求值并写入 ctx。
	// 消费点恒在 danger floor 与 param rule verdict 之下——trusted 不可越过
	// 两者；ask 语义与 param rule ask 对齐（grant 可满足）。D5 auto 档与 ask
	// 同消费路径（reason=policy_ask，零新 reason/trigger）——区分仅在 verdict
	// 投影的 source_mode（见 tool_confirmation_part2.go）。
	if pv := approvalPolicyVerdictFromCtx(ctx); pv != nil {
		switch pv.mode {
		case biztool.ApprovalModeAsk, biztool.ApprovalModeAuto:
			if g.persistedGrant != nil && g.persistedGrant(ctx, agentID, toolName) {
				return confirmDecision{needsConfirm: false, reason: confirmReasonGrantPersisted, policyAskDriven: true}
			}
			if g.sessionGrants != nil && g.sessionGrants.HasSession(sessionID, agentID, toolName) {
				return confirmDecision{needsConfirm: false, reason: confirmReasonGrantSession, policyAskDriven: true}
			}
			return confirmDecision{needsConfirm: true, reason: confirmReasonPolicyAsk, policyAskDriven: true}
		case biztool.ApprovalModeTrusted:
			return confirmDecision{needsConfirm: false, reason: confirmReasonPolicyTrusted}
		}
	}
	// 会话绑定了用户本地工作目录时，写文件类工具默认先向用户弹出权限申请卡
	// （已切全自动 trusted、或本会话/持久化已授权则直接放行），类似 Antigravity 权限申请流程。
	if isWorkspaceFileWriteTool(toolName) {
		if sw, ok := workspace.SessionWorkspaceFromContext(ctx); ok && sw.RootDir != "" {
			if g.persistedGrant != nil && g.persistedGrant(ctx, agentID, toolName) {
				return confirmDecision{needsConfirm: false, reason: confirmReasonGrantPersisted}
			}
			if g.sessionGrants != nil && g.sessionGrants.HasSession(sessionID, agentID, toolName) {
				return confirmDecision{needsConfirm: false, reason: confirmReasonGrantSession}
			}
			return confirmDecision{needsConfirm: true, reason: confirmReasonWorkspaceWrite}
		}
	}
	needsByCatalog := g.catalogCheck(toolName)
	needsByPlugin := g.hasPlugin && plugintrpc.MatchConfirmationGuard(g.plugin, toolName, args)
	if !needsByCatalog && !needsByPlugin {
		return confirmDecision{needsConfirm: false, reason: confirmReasonDefaultAllow}
	}
	// E1: read-only / lint shell commands skip the first confirmation card.
	// Unknown commands stay on the catalog path; destructive commands still
	// confirm unless a session/persisted grant already exists.
	// F2: after a non-zero exit (or tool error) in this invocation, the next
	// safe shell also needs a card unless a grant already exists.
	shellClass, isShell := classifyShellForConfirm(toolName, args)
	if isShell && shellClass == shellClassSafe && !shellOnFailureArmed(ctx) {
		return confirmDecision{needsConfirm: false, reason: confirmReasonShellSafe}
	}
	if g.persistedGrant != nil && g.persistedGrant(ctx, agentID, toolName) {
		return confirmDecision{needsConfirm: false, reason: confirmReasonGrantPersisted}
	}
	if g.sessionGrants != nil && g.sessionGrants.HasSession(sessionID, agentID, toolName) {
		return confirmDecision{needsConfirm: false, reason: confirmReasonGrantSession}
	}
	if isShell && shellClass == shellClassDanger {
		return confirmDecision{needsConfirm: true, reason: confirmReasonShellDanger}
	}
	if isShell && shellClass == shellClassSafe && shellOnFailureArmed(ctx) {
		return confirmDecision{needsConfirm: true, reason: confirmReasonShellOnFailure}
	}
	if needsByCatalog {
		return confirmDecision{needsConfirm: true, reason: confirmReasonPolicyCatalog}
	}
	return confirmDecision{needsConfirm: true, reason: confirmReasonPolicyPlugin}
}

// buildToolConfirmGate assembles the confirmation gate from the pre-loaded
// catalog snapshot (nil ⇒ no catalog policy) and the plugin guard. Loading
// happens once per build in BuildTRPCLLMAgent (loadToolBuildCatalog).
func buildToolConfirmGate(ctx context.Context, ag biz.Agent, deps TRPCBuilderDeps, catalog map[string]confirmCatalogEntry) *toolConfirmGate {
	var pluginCfg plugintrpc.ConfirmationGuardConfig
	hasPlugin := false
	if deps.PluginManager != nil {
		// N-B1：按调用方工作区过滤，杜绝跨租户 guard 配置泄漏。
		if cfg, ok := deps.PluginManager.ConfirmationGuardConfigForAgent(ag.ID, workspace.IDFromContext(ctx)); ok {
			pluginCfg = cfg
			hasPlugin = true
		}
	}
	// 79-runtime-governance R9（P5.4）：paramRules store 已装配时保活确认门禁——
	// ask verdict（含规则读取失败的 load-error 降级）的唯一消费者是 decide()；
	// 不保活则 gns3_exec 这类无目录确认要求的工具命中 ask 规则时无人拦截。
	// 可选接口断言，不改 TeamToolLookup 契约（fake 未实现时等同旧行为）。
	paramRulesArmed := false
	if deps.ToolUC != nil {
		if h, ok := deps.ToolUC.(interface{ HasParamRuleStore() bool }); ok && h.HasParamRuleStore() {
			paramRulesArmed = true
		}
	}
	// P0-2: keep confirmation gate alive when approval policy store is armed so
	// mode=ask / mode=auto / fail-closed verdicts from approvalPolicyGate are
	// consumed by decide() instead of silently bypassed.
	approvalPolicyArmed := approvalPolicyLookupForDeps(ag, deps) != nil
	if len(catalog) == 0 && !hasPlugin && deps.ComputerUseUC == nil && !paramRulesArmed && !approvalPolicyArmed {
		return nil
	}
	if hasPlugin && len(pluginCfg.ConfirmTools) == 0 && len(pluginCfg.ConfirmPatterns) == 0 && len(catalog) == 0 && deps.ComputerUseUC == nil && !paramRulesArmed && !approvalPolicyArmed {
		return nil
	}
	gate := &toolConfirmGate{
		catalog:       catalog,
		plugin:        pluginCfg,
		hasPlugin:     hasPlugin,
		lg:            deps.Logger(),
		sessionGrants: defaultToolGrantStore,
		agentID:       ag.ID,
		agentKey:      ag.AgentKey,
	}
	if deps.ToolUC != nil {
		gate.persistedGrant = deps.ToolUC.HasToolGrant
	}
	if deps.ComputerUseUC != nil {
		uc := deps.ComputerUseUC
		gate.injectionSuspected = uc.InjectionSuspected
	}
	return gate
}

// Catalog match strategies, recorded in logs to explain gating decisions.
const (
	catalogMatchExact         = "exact"
	catalogMatchToolsetPrefix = "toolset_prefix"
	catalogMatchToolsetAlias  = "toolset_prefix_alias"
	catalogMatchReverseAlias  = "reverse_alias"
	catalogMatchSegment       = "segment"
)

// catalogConfirmMatch describes how the catalog resolved a runtime tool name.
type catalogConfirmMatch struct {
	requiresConfirm bool
	// via is one of the catalogMatch* strategies; "" when nothing matched.
	via string
	// catalogKey is the catalog key that decided the outcome.
	catalogKey string
}

// catalogRequiresConfirm reports whether the catalog gates toolName. Kept as
// a thin wrapper for unit tests; production call sites use
// (*toolConfirmGate).catalogCheck which logs indirect resolutions.
func catalogRequiresConfirm(catalog map[string]confirmCatalogEntry, toolName string) bool {
	return lookupCatalogConfirm(catalog, toolName).requiresConfirm
}

func lookupCatalogConfirm(catalog map[string]confirmCatalogEntry, toolName string) catalogConfirmMatch {
	if catalog == nil {
		return catalogConfirmMatch{}
	}
	toolName = strings.TrimSpace(toolName)
	// Exact match first.
	if entry, ok := catalog[toolName]; ok {
		return catalogConfirmMatch{requiresConfirm: entry.requiresConfirm, via: catalogMatchExact, catalogKey: toolName}
	}
	// Try deriving catalog key from runtime name using ToolSet prefix.
	// Runtime names follow the pattern: <toolsetName>_<catalogKey>
	// e.g., "file_save_file" → toolset="file", catalogKey="save_file"
	// ToolSet names are derived dynamically from tools.Registry().
	for toolsetName := range toolsetRegistryNames() {
		prefix := toolsetName + "_"
		if strings.HasPrefix(toolName, prefix) {
			suffix := strings.TrimPrefix(toolName, prefix)
			if entry, ok := catalog[suffix]; ok {
				return catalogConfirmMatch{requiresConfirm: entry.requiresConfirm, via: catalogMatchToolsetPrefix, catalogKey: suffix}
			}
			// The suffix may itself be a canonical runtime name whose catalog
			// key is an alias source (e.g. "hostexec_exec_command" → suffix
			// "exec_command" ← catalog key "shell_exec"). Resolve via reverse
			// alias lookup so mounted toolset names inherit the catalog policy;
			// an absent catalog entry (e.g. admin disabled confirmation) stays
			// ungated, preserving per-agent overrides.
			for aliasKey, canonical := range alias.RuntimeToolNameAliases {
				if canonical == suffix {
					if entry, ok := catalog[aliasKey]; ok {
						return catalogConfirmMatch{requiresConfirm: entry.requiresConfirm, via: catalogMatchToolsetAlias, catalogKey: aliasKey}
					}
				}
			}
			// The toolset name itself may be an alias target whose catalog key
			// is the policy source (e.g. runtime "claudecode_bash" → toolset
			// "claudecode" ← catalog key "claude_code"). In this case the
			// toolset's catalog entry applies to ALL its mounted sub-tools.
			for aliasKey, canonical := range alias.RuntimeToolNameAliases {
				if canonical == toolsetName {
					if entry, ok := catalog[aliasKey]; ok {
						return catalogConfirmMatch{requiresConfirm: entry.requiresConfirm, via: catalogMatchToolsetAlias, catalogKey: aliasKey}
					}
				}
			}
		}
	}
	// Try reverse alias lookup: check if toolName is a canonical runtime name
	// that maps from a catalog key alias (e.g., "exec_command" ← "shell_exec").
	for aliasKey, canonical := range alias.RuntimeToolNameAliases {
		if canonical == toolName {
			if entry, ok := catalog[aliasKey]; ok {
				return catalogConfirmMatch{requiresConfirm: entry.requiresConfirm, via: catalogMatchReverseAlias, catalogKey: aliasKey}
			}
		}
	}
	// Try segment match: MCP-mounted toolsets expose sub-tools whose runtime
	// names derive from the catalog key (catalog "browser" → "browser_navigate",
	// optionally with an MCP ToolPrefix → "playwright_browser_navigate"). Match
	// when the catalog key appears as a whole underscore-delimited segment of
	// the runtime name. Consistent with the suffix-based matching used by
	// internal/tools/decorator.go and browser/guarded_toolset.go for the same
	// MCP ToolPrefix problem. Over-matching only causes extra confirmation
	// prompts (fail-safe direction for a security gate).
	for key, entry := range catalog {
		if !entry.requiresConfirm {
			continue
		}
		if strings.HasPrefix(toolName, key+"_") ||
			strings.HasSuffix(toolName, "_"+key) ||
			strings.Contains(toolName, "_"+key+"_") {
			return catalogConfirmMatch{requiresConfirm: true, via: catalogMatchSegment, catalogKey: key}
		}
	}
	return catalogConfirmMatch{}
}

// logger returns the gate logger, falling back to a noop for zero-value gates
// (unit tests construct gates via struct literals without a logger).
func (g *toolConfirmGate) logger() loggateway.Logger {
	if g != nil && g.lg != nil {
		return g.lg
	}
	return loggateway.NewNoop()
}

// catalogCheck resolves the catalog policy for a runtime tool name. Indirect
// resolutions (toolset prefix / alias / segment) are logged at Info level so
// unexpected gating decisions — e.g. a mounted name like
// "hostexec_exec_command" inheriting the "shell_exec" policy — can be traced
// without a debugger. Exact matches are the common path and stay silent.
func (g *toolConfirmGate) catalogCheck(toolName string) bool {
	m := lookupCatalogConfirm(g.catalog, toolName)
	if m.via != "" && m.via != catalogMatchExact {
		g.logger().Info("tool confirm gate: catalog matched via indirect rule",
			loggateway.StepID("agent.tool_confirm_gate"),
			loggateway.Str("tool_name", toolName),
			loggateway.Str("catalog_key", m.catalogKey),
			loggateway.Str("match_via", m.via),
			loggateway.Bool("requires_confirm", m.requiresConfirm),
		)
	}
	return m.requiresConfirm
}

// computerUseDangerTools are the computer-use tools whose arguments are
// content-inspected for danger words (75 A5). Only action-injecting tools
// are listed; observe/screenshot/session are read-only and never gated here.
var computerUseDangerTools = map[string]bool{
	"computer_use_act":    true,
	"computer_use_launch": true,
}

// computerUseDangerHit reports whether a computer-use act/launch invocation
// carries a danger-word target or payload text. Unparseable args fall
// through to the normal chain (the tool itself will reject them).
// Batch actions[] are scanned so a nested "删除" cannot bypass the floor.
func computerUseDangerHit(toolName string, args []byte) bool {
	if !computerUseDangerTools[toolName] || len(args) == 0 {
		return false
	}
	var parsed map[string]any
	if err := json.Unmarshal(args, &parsed); err != nil {
		return false
	}
	target, _ := parsed["target"].(string)
	if (bizcu.Policy{}).IsDanger(target, parsed) {
		return true
	}
	raw, ok := parsed["actions"]
	if !ok {
		return false
	}
	arr, ok := raw.([]any)
	if !ok {
		return false
	}
	for _, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		subTarget, _ := m["target"].(string)
		if (bizcu.Policy{}).IsDanger(subTarget, m) {
			return true
		}
	}
	return false
}

func (g *toolConfirmGate) computerUseForcedConfirm(toolName string, args []byte) bool {
	if computerUseDangerHit(toolName, args) {
		return true
	}
	if g == nil || !computerUseDangerTools[toolName] || g.injectionSuspected == nil {
		return false
	}
	return g.injectionSuspected(g.agentKey)
}

func (g *toolConfirmGate) needsConfirm(toolName string, args []byte) bool {
	if g == nil {
		return false
	}
	toolName = strings.TrimSpace(toolName)
	if g.computerUseForcedConfirm(toolName, args) {
		return true
	}
	if g.catalogCheck(toolName) {
		return true
	}
	if g.hasPlugin && plugintrpc.MatchConfirmationGuard(g.plugin, toolName, args) {
		return true
	}
	return false
}

func (g *toolConfirmGate) pluginAllowWithoutChannel(toolName string, args []byte) bool {
	if g == nil || !g.hasPlugin || !plugintrpc.ConfirmationDefaultAllow(g.plugin) {
		return false
	}
	if g.catalog != nil && g.catalogCheck(strings.TrimSpace(toolName)) {
		return false
	}
	return plugintrpc.MatchConfirmationGuard(g.plugin, toolName, args)
}

// confirmationMap returns tool keys to annotate on declarations (static keys only).
// 已获持久化预授权（tool_grants）的键不再标注「需人工确认」——与执行期
// decide() 的 grant 放行保持一致，避免无人值守场景 LLM 见到确认标注后
// 空等审批（2026-08-15 P3 复盘根修）。
func (g *toolConfirmGate) confirmationMap(ctx context.Context) map[string]bool {
	if g == nil {
		return nil
	}
	out := make(map[string]bool)
	for k, entry := range g.catalog {
		if entry.requiresConfirm {
			out[k] = true
		}
	}
	if g.hasPlugin {
		for _, key := range g.plugin.ConfirmTools {
			key = strings.TrimSpace(key)
			if key != "" {
				out[key] = true
			}
		}
	}
	if g.persistedGrant != nil && g.agentID != "" {
		for key := range out {
			if g.persistedGrant(ctx, g.agentID, key) {
				delete(out, key)
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func toolConfirmApproved(reply string) bool {
	if approved, structured := serviceawaitreply.ParseToolConfirmReply(reply); structured {
		return approved
	}
	reply = strings.TrimSpace(strings.ToLower(reply))
	switch reply {
	case "y", "yes", "approve", "approved", "allow", "ok", "true", "确认", "同意", "允许", "通过":
		return true
	default:
		return false
	}
}
