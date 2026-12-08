package service

import (
	"context"
	"fmt"

	chatagent "aranea-agents/internal/agent"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/decision"
	"aranea-agents/internal/event"
	"aranea-agents/internal/outbound"
	rt "aranea-agents/internal/runtime"
	subagenttool "aranea-agents/internal/tools/subagent"
	"aranea-agents/pkg/loggateway"

	"golang.org/x/sync/errgroup"

	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

type awaitHookCtxKey struct{}

// withAwaitHookContext attaches the outer turn context to a short-lived build
// context (e.g. errgroup ctx) so BuildTRPCDeps binds AwaitHook to the turn
// lifetime instead of a context that is cancelled as soon as eg.Wait() returns.
func withAwaitHookContext(ctx, turnCtx context.Context) context.Context {
	if turnCtx == nil {
		return ctx
	}
	return context.WithValue(ctx, awaitHookCtxKey{}, turnCtx)
}

func awaitHookContextFrom(ctx context.Context) context.Context {
	if v, ok := ctx.Value(awaitHookCtxKey{}).(context.Context); ok && v != nil {
		return v
	}
	return ctx
}

// AgentBuildParams aggregates the parameters for building TRPC agent deps.
// Introduced to satisfy BI1 (parameter count ≤ 5) while preserving call-site clarity.
// Stability:evolving
type AgentBuildParams struct {
	Session    biz.Session
	Agent      biz.Agent
	RunID      string
	DialogMode string
	Provider   string
	Model      string
	Emitter    *event.TraceEmitter
}

// agentBuildDirector constructs the TRPCBuilderDeps for agent turn execution.
// It encapsulates the 30+ field dependency assembly that was previously inline
// in runSingleAgentViaTRPC, reducing cognitive complexity of the BUILD phase.
// Stability:evolving
type agentBuildDirector interface {
	// BuildTRPCDeps constructs the TRPCBuilderDeps for a single agent turn.
	BuildTRPCDeps(ctx context.Context, p AgentBuildParams) (chatagent.TRPCBuilderDeps, error)
}

// chatAgentBuildDirector implements agentBuildDirector.
//
// Part of the TECH-DEBT(BL8) resolution: extracting TRPCBuilderDeps construction
// from ChatOrchestrator to reduce cognitive complexity (AS-COG-01).
type chatAgentBuildDirector struct {
	td             rt.TurnDeps
	rt             RuntimeTooling
	awaitCoord     awaitCoordinator
	subAgentSvc    *subagenttool.Service
	outboundRouter *outbound.Router
	a2aEnabled     bool
	decisions      decision.Collector
	customToolFunc func(ctx context.Context, ag biz.Agent) []trpctool.Tool
	lg             loggateway.Logger
}

// chatAgentBuildDirectorDeps aggregates constructor dependencies for chatAgentBuildDirector.
// Introduced to satisfy BI1 (parameter count ≤ 5) for the constructor.
// Stability:internal
type chatAgentBuildDirectorDeps struct {
	TurnDeps       rt.TurnDeps
	RT             RuntimeTooling
	AwaitCoord     awaitCoordinator
	SubAgentSvc    *subagenttool.Service
	OutboundRouter *outbound.Router
	A2AEnabled     bool
	// Decisions 是 M80 决策记录入口（HITL 工具确认 hitl_approval）。本 director
	// 每轮自建 TRPCBuilderDeps（不走 wire 的 provideTRPCBuilderDeps），必须显式
	// 透传（2026-08-27 验收3 根修）。nil 时决策记录静默降级（测试/CLI）。
	Decisions      decision.Collector
	CustomToolFunc func(ctx context.Context, ag biz.Agent) []trpctool.Tool
	Logger         loggateway.Logger
}

func newChatAgentBuildDirector(d chatAgentBuildDirectorDeps) *chatAgentBuildDirector {
	return &chatAgentBuildDirector{
		td:             d.TurnDeps,
		rt:             d.RT,
		awaitCoord:     d.AwaitCoord,
		subAgentSvc:    d.SubAgentSvc,
		outboundRouter: d.OutboundRouter,
		a2aEnabled:     d.A2AEnabled,
		decisions:      d.Decisions,
		customToolFunc: d.CustomToolFunc,
		lg:             d.Logger,
	}
}

// Compile-time interface check.
var _ agentBuildDirector = (*chatAgentBuildDirector)(nil)

// BuildTRPCDeps constructs the TRPCBuilderDeps for a single agent turn.
func (d *chatAgentBuildDirector) BuildTRPCDeps(ctx context.Context, p AgentBuildParams) (chatagent.TRPCBuilderDeps, error) {
	sessionID := p.Session.ID

	// Assemble custom tools via callback (cliAdmin, spirit, skillsButler, memoryButler).
	var customTools []trpctool.Tool
	if d.customToolFunc != nil {
		customTools = d.customToolFunc(ctx, p.Agent)
	}

	// Parallel fetch: GetEffectiveTools and computeSkillHash are independent
	// DB queries. Running them concurrently reduces BUILD phase latency from
	// ~2x sequential DB round-trips to ~1x.
	//
	// P3-1 (2026-10-19): computeMCPHash is deliberately NOT in this errgroup —
	// it only needs the effective-tools result, so it runs after eg.Wait() on
	// cachedEffTools via the hash-only path (EffectiveServersForHash), saving
	// the 7-query duplicate effective-tools resolution + C-05 decryption that
	// EffectiveServersForAgent performed every turn.
	var cachedEffTools *biz.AgentEffectiveTools
	var skillHash, mcpHash string

	eg, egCtx := errgroup.WithContext(ctx)
	eg.Go(func() error {
		if d.td.ReadDeps.AgentsUC != nil {
			if eff, err := d.td.ReadDeps.AgentsUC.GetEffectiveTools(egCtx, p.Agent.ID); err == nil {
				cachedEffTools = &eff
			}
		}
		return nil
	})
	eg.Go(func() error {
		skillHash = d.computeSkillHash(egCtx)
		return nil
	})
	if err := eg.Wait(); err != nil {
		d.lg.Warn("agent build hash computation failed, hashes default to empty",
			loggateway.StepID("chat_orch_agent_build.hash"),
			loggateway.Err(err))
	}

	// Depends on the GetEffectiveTools arm above; reuses cachedEffTools.
	mcpHash = d.computeMCPHash(ctx, p.Agent.ID, cachedEffTools)

	// Compute tool hash from cached result (depends on GetEffectiveTools above).
	toolHash := d.computeToolHashFromCached(cachedEffTools)

	deps := chatagent.TRPCBuilderDeps{
		TRPCModelCatalogDeps: chatagent.TRPCModelCatalogDeps{
			ModelCatalog: d.td.ReadDeps.LLM,
			AgentUC:      d.td.ReadDeps.AgentsUC,
			Agents:       d.td.ReadDeps.Agents,
			Sys:          d.td.ReadDeps.Settings,
			Sessions:     d.td.Sessions,
		},
		TRPCModelRouteDeps: chatagent.TRPCModelRouteDeps{
			RT:         d.td.RoundTripForSession(sessionID),
			Provider:   p.Provider,
			Model:      p.Model,
			DialogMode: p.DialogMode,
		},
		TRPCToolAssemblyDeps: chatagent.TRPCToolAssemblyDeps{
			ToolUC:               d.td.ReadDeps.ToolUC,
			MCPTooling:           d.td.Persist.AgentMCP,
			AwaitHook:            d.awaitCoord.MakeAwaitReplyFunc(awaitHookContextFrom(ctx), sessionID, p.RunID),
			CustomTools:          customTools,
			KanbanBridge:         d.rt.Bridges.Kanban,
			CredentialVault:      d.rt.Bridges.Credential,
			CalendarSvc:          d.rt.Bridges.Calendar,
			MailSvc:              d.rt.Bridges.Mail,
			ComputerUseUC:        d.rt.Bridges.ComputerUse,
			CodingBridgeSvc:      d.rt.Bridges.Coding,
			SandboxFSStore:       d.rt.Bridges.SandboxFS,
			MediaProviders:       d.td.ReadDeps.MediaProviders,
			ArtifactWriter:       d.td.Persist.ArtifactUC,
			CachedEffectiveTools: cachedEffTools,
			// M80：HITL 工具确认决策记录入口（2026-08-27 验收3 根修——本函数
			// 自建 deps，wire 在 provideTRPCBuilderDeps/provideGraphBuildDeps 的
			// 注入覆盖不到聊天轮次路径，漏接则 hitl_approval 静默不落库）。
			DecisionCollector: d.decisions,
		},
		TRPCMemoryKnowledgeDeps: chatagent.TRPCMemoryKnowledgeDeps{
			HasMemory:              d.td.Persist.Memory.Available(),
			MemoryService:          d.td.Persist.Memory.TRPC,
			MemoryLayerPorts:       d.td.Persist.Memory.MemoryLayerPorts,
			MemoryActionLogWriter:  d.td.Persist.Memory.ActionLogWriter,
			ManualCompressor:       biz.ManualCompressorFromNative(d.td.Compress),
			MemoryL2Recall:         d.td.Persist.Memory.L2Recall,
			MemoryL3Recall:         d.td.Persist.Memory.L3Recall,
			MemoryCompositeRecall:  d.td.Persist.Memory.CompositeRecall,
			MemoryPreferenceLister: d.td.Persist.Memory.PreferenceLister,
			// FR-12.6/FR-12.7（2026-08-18 G-PIN 排障根治）：本手工装配点此前漏接
			// Counter/ProfileCardReader —— 钉住块正常注入但 injected_count 永不落库、
			// 常驻档案卡从不进 prompt。须与 wire_gen provideTRPCBuilderDeps 字段对齐。
			MemoryFactInjectCounter: d.td.Persist.Memory.FactInjectCounter,
			MemoryProfileCardReader: d.td.Persist.Memory.ProfileCardReader,
			MemoryReconsolidator:    d.td.Persist.Memory.Reconsolidator,
			AgentCaseRecaller:       d.td.Persist.Memory.AgentCaseRecaller,
			KnowledgeRetriever:      d.rt.Knowledge.Retriever,
			KnowledgeUsecase:        d.rt.Knowledge.Usecase,
		},
		TRPCPluginDeps: chatagent.TRPCPluginDeps{
			PluginManager: d.rt.Plugin.Manager,
		},
		TRPCSkillDeps: chatagent.TRPCSkillDeps{
			SkillUC:             d.td.ReadDeps.SkillUC,
			SkillDBRepo:         d.rt.Skill.DBRepo,
			CodeExecFactory:     d.rt.Skill.CodeExecFactory,
			SkillHealthProvider: d.rt.Skill.healthProvider(),
		},
		TRPCExtensionDeps: chatagent.TRPCExtensionDeps{
			Organization:     d.rt.Extensions.Organization,
			ToolResultGate:   d.rt.Extensions.ToolResultGate,
			ToolResultPrune:  d.rt.Extensions.ToolResultPrune,
			SubAgentService:  d.subAgentSvc,
			OutboundRouter:   d.outboundRouter,
			ClientBridge:     d.rt.Bridges.Client,
			L0SnapshotForcer: d.td.SessionRT,
			LearningLoop:     d.td.LearningLoop,
			ToolVersionHash:  toolHash,
			SkillVersionHash: skillHash,
			MCPVersionHash:   mcpHash,
			// LG 缺省会导致 deps.Logger() 返回 Noop，构建路径（skill/tool/assemble）
			// 的全部过程日志被静默吞掉，冷构建慢时无法定位（2026-08-11 排障发现）。
			LG: d.lg,
		},
	}

	return deps, nil
}

// computeToolHashFromCached produces a content hash from a pre-fetched effective tool result.
// This avoids a redundant GetEffectiveTools DB call when the result is already available.
func (d *chatAgentBuildDirector) computeToolHashFromCached(eff *biz.AgentEffectiveTools) string {
	if eff == nil {
		return ""
	}
	entries := make([]versionHashEntry, 0, len(eff.Items))
	for _, item := range eff.Items {
		state := "0"
		if item.Enabled {
			state = "1"
		}
		entries = append(entries, versionHashEntry{
			ID:        fmt.Sprintf("%s:%s", item.ToolKey, state),
			UpdatedAt: item.EffectiveState,
		})
	}
	return computeVersionHash(entries)
}

// computeSkillHash produces a content hash from enabled published skill refs
// (slug + updated_at). Any skill add/remove/toggle/content mutation changes
// this hash and invalidates the agent cache; unchanged skills keep it stable.
func (d *chatAgentBuildDirector) computeSkillHash(ctx context.Context) string {
	if d.td.ReadDeps.SkillUC == nil {
		return ""
	}
	refs, err := d.td.ReadDeps.SkillUC.ListEnabledPublishedSkillRefs(ctx)
	if err != nil {
		return ""
	}
	entries := make([]versionHashEntry, len(refs))
	for i, ref := range refs {
		entries[i] = versionHashEntry{ID: ref.Slug, UpdatedAt: ref.UpdatedAt}
	}
	return computeVersionHash(entries)
}

// computeMCPHash produces a content hash from the agent's effective MCP servers.
// When MCP servers are added/removed/reconfigured, this hash changes and invalidates the cache.
//
// P3-1 (2026-10-19): when eff is non-nil (the effective-tools result already
// resolved this turn), the hash-only path EffectiveServersForHash reuses it —
// no duplicate GetEffectiveTools round and no C-05 decryption. A nil eff
// (e.g. narrow test stubs or a failed effective-tools arm) falls back to the
// legacy full resolution so the hash stays correct rather than silently empty.
func (d *chatAgentBuildDirector) computeMCPHash(ctx context.Context, agentID string, eff *biz.AgentEffectiveTools) string {
	if d.td.Persist.AgentMCP == nil {
		return ""
	}
	var servers []biz.EffectiveMCPServer
	if eff != nil {
		servers = d.td.Persist.AgentMCP.EffectiveServersForHash(ctx, agentID, eff)
	} else {
		var err error
		servers, err = d.td.Persist.AgentMCP.EffectiveServersForAgent(ctx, agentID)
		if err != nil {
			return ""
		}
	}
	entries := make([]versionHashEntry, len(servers))
	for i, s := range servers {
		entries[i] = versionHashEntry{ID: s.ID, UpdatedAt: s.ConfigJSON}
	}
	return computeVersionHash(entries)
}
