package biz

import (
	"strings"
)

// ApplyAgentToolOverrides adjusts effective tool rows using per-agent overrides.
// Priority: agent deny > override (deny / allow) > profile/catalog policy; inherit preserves original state.
func ApplyAgentToolOverrides(eff *AgentEffectiveTools, catalog []Tool, overrides []ToolAgentOverride) {
	if eff == nil || len(overrides) == 0 {
		return
	}
	denied := computePolicyDenySet(eff.Deny, catalog)
	applyRegistryAdminDenials(catalog, denied)
	applySpiritReservedDenials(eff.Profile, nil, denied)
	catalogByKey := make(map[string]Tool, len(catalog))
	for _, t := range catalog {
		catalogByKey[t.Key] = t
	}
	index := make(map[string]int, len(eff.Items))
	for i, it := range eff.Items {
		index[it.ToolKey] = i
	}
	for _, o := range overrides {
		key := strings.TrimSpace(o.ToolKey)
		if key == "" {
			continue
		}
		if i, ok := index[key]; ok {
			applyOverrideToEffectiveItem(&eff.Items[i], o, eff.ToolsEnabled, denied)
			continue
		}
		tool, ok := catalogByKey[key]
		if !ok {
			continue
		}
		st, rsn, en := computeEffectiveToolState(
			AgentRuntimeSettings{ToolsEnabled: eff.ToolsEnabled, ToolsProfile: eff.Profile},
			tool, eff.Profile, computePolicyAllowedSet(eff.Profile, eff.Allow, catalog), computePolicyDenySet(eff.Deny, catalog),
		)
		item := EffectiveAgentTool{
			ToolKey:        key,
			DisplayName:    tool.DisplayName,
			Category:       tool.Category,
			Source:         tool.Source,
			Enabled:        en,
			EffectiveState: st,
			Reason:         rsn,
		}
		applyOverrideToEffectiveItem(&item, o, eff.ToolsEnabled, denied)
		eff.Items = append(eff.Items, item)
		index[key] = len(eff.Items) - 1
	}
}

func applyOverrideToEffectiveItem(item *EffectiveAgentTool, o ToolAgentOverride, toolsEnabled bool, denied map[string]bool) {
	if item == nil {
		return
	}
	if denied[item.ToolKey] {
		item.Enabled = false
		item.EffectiveState = "denied"
		item.Reason = "agent_deny"
		item.Origin = ""
		return
	}
	mode := strings.ToLower(strings.TrimSpace(o.Mode))
	switch mode {
	case "deny":
		item.Enabled = false
		item.EffectiveState = "denied"
		item.Reason = "override_deny"
		return
	case "allow", "override":
		if !toolsEnabled {
			item.Enabled = false
			item.EffectiveState = "denied"
			item.Reason = "agent_tools_disabled"
			return
		}
		item.Enabled = true
		item.EffectiveState = "allowed"
		item.Reason = "override_allow"
		item.Origin = "override" // M81 granted_tool grant_origin
		return
	default: // "inherit" mode — preserve original computed state
		// Inherit means "keep what was computed by profile/catalog policy".
		// Do not change Enabled, EffectiveState, or Reason.
		return
	}
}

// MergeToolConfigJSON merges catalog/default config with an agent override object (override wins).
func MergeToolConfigJSON(baseJSON, overrideJSON string) map[string]any {
	return MergeToolConfigMaps(baseJSON, overrideJSON)
}
