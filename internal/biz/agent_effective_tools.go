package biz

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"aranea-agents/internal/biz/shared"
	"aranea-agents/pkg/apierror"
)

// EffectiveAgentTool is one row in the agent effective tools matrix (legacy JSON shape).
type EffectiveAgentTool struct {
	ToolKey        string
	DisplayName    string
	Category       string
	Source         string
	Enabled        bool
	EffectiveState string
	Reason         string
	// Origin marks where an "allowed" grant came from: "profile" (implied by
	// the tool profile), "allow" (explicit ToolsAllowJSON entry), or
	// "override" (tool_agent_overrides allow row). Empty for denied rows.
	// Additive for the M81 config-graph granted_tool edge (grant_origin);
	// consumed in-process only — not serialized to the API surface.
	Origin string
}

// AgentEffectiveTools matches pkg/backend domain.AgentEffectiveTools JSON for API compatibility.
type AgentEffectiveTools struct {
	ToolsEnabled bool
	Profile      string
	Allow        []string
	Deny         []string
	Items        []EffectiveAgentTool
}

// AgentToolPolicyInput is the writable subset for PUT .../tools/policy.
type AgentToolPolicyInput struct {
	ToolsEnabled bool
	Profile      string
	Allow        []string
	Deny         []string
	// ExecutionTimeoutSec 为 nil 表示不修改该字段（P1-2 resolver 化策略字段，
	// 需要区分「未提交」与「提交 0 = 恢复默认」，故用指针）。
	ExecutionTimeoutSec *int32
}

// AgentToolPolicyChange 分类一次 policy 更新实际改变的字段维度（P1-2）：
// service 层据此决定失效策略——StructureChanged 才需要重建 agent；
// 仅 PolicyChanged（resolver 化字段）时 Set resolver 即可，零重建。
type AgentToolPolicyChange struct {
	// StructureChanged：装配字段（ToolsEnabled/Profile/Allow/Deny）值变化，
	// 影响工具集装配，必须 invalidate 重建。
	StructureChanged bool
	// PolicyChanged：resolver 化策略字段（当前仅 ExecutionTimeoutSec）值变化。
	PolicyChanged bool
	// NewExecutionTimeoutSec 是变更后的 timeout 原始值（仅 PolicyChanged 时有意义），
	// 供 service 层同步 policyResolver。
	NewExecutionTimeoutSec int
}

// GetEffectiveTools returns merged tool catalog + agent runtime policy (legacy semantics).
func (u *AgentUsecase) GetEffectiveTools(ctx context.Context, agentID string) (AgentEffectiveTools, error) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return AgentEffectiveTools{}, apierror.BadRequest("AGENT", "agent id is required")
	}
	ag, err := u.reader.GetAgentByID(ctx, agentID)
	if err != nil {
		return AgentEffectiveTools{}, err
	}
	settings, err := u.runtimeSettingsForEffective(ctx, agentID)
	if err != nil {
		return AgentEffectiveTools{}, err
	}
	EnforceCCGSAgentSettings(ag.AgentKey, &settings)
	ClampSpecialistToolFace(&settings, ag)
	// P3-1 (2026-10-19): lean single-scan catalog — the effective computation
	// consumes only Items, so the admin list path's COUNT/SUMMARY/stats
	// aggregates are skipped on this per-turn read.
	catalogItems, err := u.toolCatalogForEffective(ctx)
	if err != nil {
		return AgentEffectiveTools{}, err
	}
	platform := loadWebResearchPlatformFromSys(ctx, u.sys, u.lg)
	for i := range catalogItems {
		EnrichToolRuntimeFieldsWithPlatform(&catalogItems[i], platform, checkerToReadinessFunc(u.webResearchChecker))
	}
	eff := buildAgentEffectiveTools(settings, catalogItems, u.lg)
	var overrides []ToolAgentOverride
	if o, oerr := u.tools.ListToolAgentOverridesByAgent(ctx, agentID); oerr == nil {
		overrides = o
		ApplyAgentToolOverrides(&eff, catalogItems, overrides)
	}
	applyWebResearchEffectiveGate(u.webResearchChecker, &eff, catalogItems, platform, overrides)
	DisableSpiritReservedTools(&eff, ag.AgentKey)
	return eff, nil
}

// toolCatalogForEffective returns the full tool catalog for the effective
// computation. When the registry repo implements EffectiveToolsCatalogLister
// (production repo), a single lean scan is used; legacy test fakes fall back
// to SearchTools (Items only — COUNT/SUMMARY ignored, same as before).
func (u *AgentUsecase) toolCatalogForEffective(ctx context.Context) ([]Tool, error) {
	if lean, ok := u.tools.(EffectiveToolsCatalogLister); ok {
		return lean.ListAllToolsForEffective(ctx)
	}
	all, err := u.tools.SearchTools(ctx, ToolListQuery{Limit: searchToolsAllLimit, Offset: 0})
	if err != nil {
		return nil, err
	}
	return all.Items, nil
}

func (u *AgentUsecase) runtimeSettingsForEffective(ctx context.Context, agentID string) (AgentRuntimeSettings, error) {
	settings, err := u.settings.GetAgentRuntimeSettings(ctx, agentID)
	if err != nil {
		if errors.Is(err, shared.ErrNotFound) {
			s := DefaultAgentRuntimeSettings()
			s.AgentID = agentID
			return withSettingDefaults(s), nil
		}
		return AgentRuntimeSettings{}, err
	}
	return withSettingDefaults(settings), nil
}

// UpdateAgentToolPolicy updates agent_runtime_settings tool columns and returns recomputed effective tools.
// P1-2：返回值附带变更分类——与持久化前值比较得出（而非请求字段存在性，
// 因前端全量提交表单，字段存在≠值变化）。调用方据 AgentToolPolicyChange
// 决定失效策略：StructureChanged → invalidate 重建；仅 PolicyChanged →
// 同步 policyResolver，零重建。
func (u *AgentUsecase) UpdateAgentToolPolicy(ctx context.Context, agentID string, in AgentToolPolicyInput) (AgentEffectiveTools, AgentToolPolicyChange, error) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return AgentEffectiveTools{}, AgentToolPolicyChange{}, apierror.BadRequest("AGENT", "agent id is required")
	}
	if in.ExecutionTimeoutSec != nil && *in.ExecutionTimeoutSec < 0 {
		return AgentEffectiveTools{}, AgentToolPolicyChange{}, apierror.BadRequest("AGENT", "execution_timeout_sec must be non-negative")
	}
	var (
		ag       Agent
		settings AgentRuntimeSettings
		change   AgentToolPolicyChange
	)
	runUpdate := func(txCtx context.Context) error {
		var err error
		ag, err = u.reader.GetAgentByID(txCtx, agentID)
		if err != nil {
			return err
		}
		HydrateAgentKind(&ag)
		settings, err = u.runtimeSettingsForEffective(txCtx, agentID)
		if err != nil {
			return err
		}
		before := settings
		change = AgentToolPolicyChange{}
		settings.ToolsEnabled = in.ToolsEnabled
		if p := strings.TrimSpace(in.Profile); p != "" {
			settings.ToolsProfile = p
		}
		allowList := in.Allow
		if allowList == nil {
			allowList = []string{}
		}
		denyList := in.Deny
		if denyList == nil {
			denyList = []string{}
		}
		allowJSON, _ := json.Marshal(allowList)
		denyJSON, _ := json.Marshal(denyList)
		settings.ToolsAllowJSON = string(allowJSON)
		settings.ToolsDenyJSON = string(denyJSON)
		if in.ExecutionTimeoutSec != nil {
			settings.ToolsExecutionTimeoutSec = int(*in.ExecutionTimeoutSec)
		}
		if IsA2AProxyAgent(ag) {
			settings.ToolsEnabled = false
		}
		EnforceCCGSAgentSettings(ag.AgentKey, &settings)
		if settings.ToolsEnabled != before.ToolsEnabled ||
			settings.ToolsProfile != before.ToolsProfile ||
			settings.ToolsAllowJSON != before.ToolsAllowJSON ||
			settings.ToolsDenyJSON != before.ToolsDenyJSON {
			change.StructureChanged = true
		}
		if settings.ToolsExecutionTimeoutSec != before.ToolsExecutionTimeoutSec {
			change.PolicyChanged = true
			change.NewExecutionTimeoutSec = settings.ToolsExecutionTimeoutSec
		}
		_, err = u.settings.UpsertAgentRuntimeSettings(txCtx, settings)
		return err
	}
	var err error
	if u.tx != nil {
		err = u.tx.ExecInTx(ctx, runUpdate)
	} else {
		err = runUpdate(ctx)
	}
	if err != nil {
		return AgentEffectiveTools{}, AgentToolPolicyChange{}, err
	}
	all, err := u.tools.SearchTools(ctx, ToolListQuery{Limit: searchToolsAllLimit, Offset: 0})
	if err != nil {
		return AgentEffectiveTools{}, AgentToolPolicyChange{}, err
	}
	// No re-read after upsert: `settings` already holds the persisted values
	// (runtimeSettingsForEffective applied defaults; we mutated the tool columns
	// in place), so a second GetAgentRuntimeSettings would be a redundant query.

	platform := loadWebResearchPlatformFromSys(ctx, u.sys, u.lg)
	for i := range all.Items {
		EnrichToolRuntimeFieldsWithPlatform(&all.Items[i], platform, checkerToReadinessFunc(u.webResearchChecker))
	}
	ClampSpecialistToolFace(&settings, ag)
	eff := buildAgentEffectiveTools(settings, all.Items, u.lg)
	var overrides []ToolAgentOverride
	if o, oerr := u.tools.ListToolAgentOverridesByAgent(ctx, agentID); oerr == nil {
		overrides = o
		ApplyAgentToolOverrides(&eff, all.Items, overrides)
	}
	applyWebResearchEffectiveGate(u.webResearchChecker, &eff, all.Items, platform, overrides)
	DisableSpiritReservedTools(&eff, ag.AgentKey)
	return eff, change, nil
}

// ToolKeyInAllowJSON checks whether a specific tool key is present in a JSON allow list string.
// Used by CustomTool injection logic (e.g. build_orchestration_graph) to determine
// whether a non-Spirit agent should receive the tool.
func ToolKeyInAllowJSON(allowJSON, key string) bool {
	list, err := shared.JSONStringList(strings.TrimSpace(allowJSON))
	if err != nil {
		return false
	}
	for _, k := range list {
		if k == key {
			return true
		}
	}
	return false
}
