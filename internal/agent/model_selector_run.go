package agent

import (
	"context"
	"strings"

	"aranea-agents/internal/biz"
	plugintrpc "aranea-agents/internal/plugin/trpc"
	"aranea-agents/internal/provider"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/loggateway"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	trpcmodel "trpc.group/trpc-go/trpc-agent-go/model"
)

// DynamicPluginModelSelector resolves the workspace-scoped model_router plugin
// config on each invocation so cached global agents stay tenant-isolated.
func DynamicPluginModelSelector(
	agentID, baseProv, baseMod string,
	catalog biz.TeamModelCatalog,
	rt *provider.RoundTrip,
	pm *plugintrpc.Manager,
	lg loggateway.Logger,
) trpcagent.ModelSelector {
	if pm == nil {
		return nil
	}
	baseProv = strings.TrimSpace(baseProv)
	baseMod = strings.TrimSpace(baseMod)
	return func(ctx context.Context, inv *trpcagent.Invocation) (trpcmodel.Model, error) {
		cfg, ok := pm.ModelRouterConfigForAgent(agentID, workspace.IDFromContext(ctx))
		if !ok {
			return nil, nil
		}
		return PluginModelSelector(baseProv, baseMod, catalog, rt, cfg, lg)(ctx, inv)
	}
}

// DynamicPluginCostGuardSelector resolves the workspace-scoped cost_guard plugin
// config on each invocation so cached global agents stay tenant-isolated.
func DynamicPluginCostGuardSelector(
	agentID, baseProv, baseMod string,
	catalog biz.TeamModelCatalog,
	rt *provider.RoundTrip,
	pm *plugintrpc.Manager,
	lg loggateway.Logger,
) trpcagent.ModelSelector {
	if pm == nil {
		return nil
	}
	baseProv = strings.TrimSpace(baseProv)
	baseMod = strings.TrimSpace(baseMod)
	return func(ctx context.Context, inv *trpcagent.Invocation) (trpcmodel.Model, error) {
		cfg, ok := pm.CostGuardConfigForAgent(agentID, workspace.IDFromContext(ctx))
		if !ok {
			return nil, nil
		}
		return PluginCostGuardSelector(baseProv, baseMod, catalog, rt, cfg, pm.BudgetTrackerForContext, lg)(ctx, inv)
	}
}

// BuildRunModelSelector builds the per-run ModelSelector chain used alongside
// trpcagent.WithModel(m). Upstream trpc-agent-go disables the agent-level
// selector whenever RunOptions.Model != nil (AllowAgentSelector=false), so
// injecting this selector ensures L3+ classification local routing, workspace
// plugin model router/cost guard, and agent settings.ModelSelector remain active.
func BuildRunModelSelector(
	ag biz.Agent,
	deps TRPCBuilderDeps,
	prov, mod string,
	lg loggateway.Logger,
) trpcagent.ModelSelector {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	prov = strings.TrimSpace(prov)
	mod = strings.TrimSpace(mod)
	selectors := []trpcagent.ModelSelector{
		ClassificationAwareModelSelector(prov, mod, deps.ModelCatalog, deps.RT, lg),
	}
	if deps.PluginManager != nil {
		selectors = append(selectors,
			DynamicPluginModelSelector(ag.ID, prov, mod, deps.ModelCatalog, deps.RT, deps.PluginManager, lg),
			DynamicPluginCostGuardSelector(ag.ID, prov, mod, deps.ModelCatalog, deps.RT, deps.PluginManager, lg),
		)
	}
	if ag.Settings != nil && ag.Settings.ModelSelector != "" && ag.Settings.ModelSelector != "default" {
		if sel := buildModelSelector(ag.Settings.ModelSelector, prov, mod, deps.ModelCatalog, deps.RT, lg); sel != nil {
			selectors = append(selectors, sel)
		}
	}
	return ChainedModelSelector(selectors...)
}
