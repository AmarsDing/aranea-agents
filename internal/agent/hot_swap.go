package agent

import (
	"context"
	"sort"
	"sync/atomic"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/event"
	arametrics "aranea-agents/internal/metrics"
	"aranea-agents/internal/tools"
	"aranea-agents/internal/tools/deferred"
	"aranea-agents/pkg/loggateway"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
	tooltrpc "aranea-agents/internal/tools/trpc"
)

// hot_swap.go — P0-2 阶段B：在线热替换（report-05 FR-2.5/FR-2.6）。
//
// 触发形态（对 report-05 的偏离登记，2026-08-16 评审批准）：惰性换面——
// MCP 配置变更使 MCPVersionHash 变化，下一请求算出新 key 走 miss 路径；
// 在 singleflight 内先找「兄弟 entry」（同 agent 旧 key 的存活构建）执行
// 原地换面，避免整实例重建（LLM agent 实例、core 等未变分片、回调链全部
// 保留）。任一门禁不通过即回退现有全量构建路径，语义零风险。
//
// 换面机制：用框架 llmagent.SetToolSets 整面原子替换（并发安全，自动
// refreshToolsLocked），而非 FR-2.5 字面的 Add/RemoveToolSet 按名 diff——
// 原子性更好、无部分失败窗口，且不再需要 shard:<group> 命名契约。flat 工具
// （option.Tools）框架无热替换 API，因此门禁③要求 flat 名集不变（MCP 配置
// 变更不影响 flat 面；broker 降级切换等改 flat 面的场景回退全量构建）。
//
// deferred 热替换（方案B 视图间接层，2026-08-16 用户裁定，取代原「deferred
// 硬边界」门禁）：DeferredToolManager 是稳定句柄，catalog/tools/names 收进
// 不可变 deferredView 经 atomic.Pointer 持有；filter 闭包、tool_search/
// tool_load 元工具、catalog cue hook 四件套全部绑定句柄、每次调用读当前
// 视图。换面时旧句柄 SwapView(新 manager) 原子切目录——deferred 集合变化
// （MCP 工具列表增删）亦可换面，新增延迟工具安装即被隐藏、移除名字不再
// 拦截；session 激活状态按名字自然延续。两侧 manager 对称性（同空/同非空）
// 由门禁③保证：catalog 非空 ⟺ flat 面含 tool_search/tool_load。
//
// 在途安全（FR-2.6）：热替换不换代——entry.handle 存活，旧分片 hold 组以
// 存活 handle 进 graveyard，sweeper 在 refs==0（无在途 run）的下一周期或
// 10min 兜底关闭 = 释放旧分片引用。在途 run 继续引用旧面工具对象（共享
// 分片产物本体由 shardCache 持有，绝不原地关闭），零 abort。

// faceShardMeta 是一个分片的面元数据（拓扑比对用）。
type faceShardMeta struct {
	id    string
	group string
	fp    string
}

// faceMeta 是 entry 持久化的热替换元数据。
type faceMeta struct {
	fp              buildKeyFP                                  // 构建时的 key 指纹（MCPHash 为构建期旧值）
	shards          []faceShardMeta                             // 与 plan.specs 同序
	deferredMgr     *deferred.DeferredToolManager               // 延迟工具稳定句柄（无延迟目录时 nil）
	flatNames       []string                                    // 合并后 flat 工具名集（排序，去重）
	mcpInvalidators *atomic.Pointer[[]tools.MCPCacheInvalidator] // MCP tools/list 失效器句柄（与 AfterTool hook 共享）
}

// faceMetaFromPlan 从分片计划与合并产物提取面元数据。
func faceMetaFromPlan(fp buildKeyFP, sp *shardPlan, ts *tooltrpc.AssembledToolsets, mcpInvsRef *atomic.Pointer[[]tools.MCPCacheInvalidator]) *faceMeta {
	m := &faceMeta{
		fp:              fp,
		mcpInvalidators: mcpInvsRef,
	}
	if sp != nil {
		m.shards = make([]faceShardMeta, len(sp.specs))
		for i, spec := range sp.specs {
			m.shards[i] = faceShardMeta{id: spec.id, group: spec.group, fp: spec.fp}
		}
	}
	if ts != nil {
		m.deferredMgr = ts.DeferredManager
		m.flatNames = flatToolNames(ts.Tools)
	}
	return m
}

// flatToolNames 返回排序去重后的 flat 工具名集（声明名；与 customToolNames
// 不同，不含行为判别后缀——面比对只关心工具面构成）。
func flatToolNames(tools []trpctool.Tool) []string {
	if len(tools) == 0 {
		return nil
	}
	set := make(map[string]bool, len(tools))
	for _, t := range tools {
		if t == nil || t.Declaration() == nil {
			continue
		}
		set[t.Declaration().Name] = true
	}
	names := make([]string, 0, len(set))
	for n := range set {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// tryHotSwap 在 miss 路径尝试在线热替换。命中兄弟且三道门禁（拓扑/flat/
// setter 可用）全过时执行原地换面并返回存活 agent（entry 已 re-key 到
// newKey）；任何不适用情形返回 nil，调用方回退全量构建。
//
// 并发：仅由 singleflight 闭包调用（同 newKey 构建已去重）；items 读写经
// c.mu；构建与换面动作在锁外，提交时再校验 entry 未被替换/驱逐/标脏。
func (c *BuildCache) tryHotSwap(ctx context.Context, newKey string, ag biz.Agent, deps TRPCBuilderDeps, lg loggateway.Logger) trpcagent.Agent {
	newFP := computeBuildKeyFP(ag, deps, deps.ToolVersionHash, deps.SkillVersionHash, deps.MCPVersionHash)

	// 选兄弟：同 agentID 前缀、有面元数据、未脏、未在换面中、指纹仅 MCPHash 异。
	// 在锁内快照 oldFace / oldAgent / oldHandle 并独占 swapping 标记，消除并发读取
	// 数据竞争及双 MCP 变更同时热替换同一 sibling 的活体破坏。
	c.mu.Lock()
	var sibling *buildCacheEntry
	var siblingKey string
	var oldFace *faceMeta
	var oldAgent trpcagent.Agent
	var oldHandle *agentHandle
	for k, e := range c.items {
		if e.face == nil || e.dirty || e.swapping {
			continue
		}
		if e.face.fp.mcpOnlyDelta(newFP) {
			sibling, siblingKey = e, k
			oldFace = e.face
			oldAgent = e.agent
			oldHandle = e.handle
			e.swapping = true
			c.lruList.MoveToFront(e.elem)
			break
		}
	}
	c.mu.Unlock()
	if sibling == nil {
		arametrics.AgentHotSwapTotal.WithLabelValues("no_sibling").Inc()
		return nil
	}
	defer func() {
		c.mu.Lock()
		sibling.swapping = false
		c.mu.Unlock()
	}()

	// 构建新面（锁外；与整实例构建共用同一装配函数，语义天然一致）。
	plan, perr := loadToolBuildPlanForSwap(ctx, ag, deps)
	if perr != nil {
		lg.Warn("热替换计划加载失败，回退全量构建", loggateway.StepID("agent.hot_swap"), loggateway.Str("agent_id", ag.ID), loggateway.Err(perr))
		arametrics.AgentHotSwapTotal.WithLabelValues("plan_error").Inc()
		return nil
	}
	ts, holds, sp, buildErr := buildToolsetsForAgent(ctx, ag, deps, plan)
	if buildErr != nil {
		lg.Warn("热替换面构建失败，回退全量构建", loggateway.StepID("agent.hot_swap"), loggateway.Str("agent_id", ag.ID), loggateway.Err(buildErr))
		arametrics.AgentHotSwapTotal.WithLabelValues("build_error").Inc()
		return nil
	}

	// 门禁②：分片拓扑一致（等长同序、id/group 逐位等；fp 差异仅允许
	// mcp/mcp_broker 组——其他组 fp 变化说明变量不纯，回退）。
	if sp == nil || len(sp.specs) != len(oldFace.shards) {
		releaseHolds(holds)
		arametrics.AgentHotSwapTotal.WithLabelValues("topology_changed").Inc()
		return nil
	}
	for i, spec := range sp.specs {
		old := oldFace.shards[i]
		if spec.id != old.id || spec.group != old.group {
			releaseHolds(holds)
			arametrics.AgentHotSwapTotal.WithLabelValues("topology_changed").Inc()
			return nil
		}
		if spec.fp != old.fp && spec.group != shardGroupMCP && spec.group != shardGroupMCPBroker {
			releaseHolds(holds)
			arametrics.AgentHotSwapTotal.WithLabelValues("topology_changed").Inc()
			return nil
		}
	}

	// 门禁②：flat 工具名集不变（flat 无热替换 API）。同时保证 deferred
	// 两侧对称：catalog 非空 ⟺ flat 面含 tool_search/tool_load，非空↔空
	// 的不对称情形在此被拦（回退全量构建，由新构建安装/摘除四件套）。
	newFlat := flatToolNames(ts.Tools)
	if !equalStringSlices(newFlat, oldFace.flatNames) {
		releaseHolds(holds)
		arametrics.AgentHotSwapTotal.WithLabelValues("flat_changed").Inc()
		return nil
	}

	// 若旧面无直接 MCP 工具失效器（未启用 WithRefreshToolSetsOnRun 与刷新 hook），
	// 而新面新增了直接 MCP 工具失效器，回退全量构建以开启按轮刷新与目录失效能力。
	newMCPInvs := tools.CollectMCPCacheInvalidators(ts.ToolSets)
	if oldFace.mcpInvalidators == nil && len(newMCPInvs) > 0 {
		releaseHolds(holds)
		arametrics.AgentHotSwapTotal.WithLabelValues("mcp_refresh_changed").Inc()
		return nil
	}

	// 换面 + 提交。先验 setter 可用性，并在改动活体前锁内复验 entry 未被驱逐/换代/标脏；
	// 因 swapping==true 独占该 sibling，锁外 SwapView / SetToolSets / Store 期间
	// 不会有第二个热替换并发介入。
	setter, ok := oldAgent.(interface{ SetToolSets([]trpctool.ToolSet) })
	if !ok {
		releaseHolds(holds)
		arametrics.AgentHotSwapTotal.WithLabelValues("no_setter").Inc()
		return nil
	}

	c.mu.Lock()
	if c.closed || c.items[siblingKey] != sibling || sibling.dirty || sibling.handle != oldHandle || sibling.agent == nil {
		c.mu.Unlock()
		releaseHolds(holds)
		arametrics.AgentHotSwapTotal.WithLabelValues("commit_conflict").Inc()
		return nil
	}
	c.mu.Unlock()

	swapStart := time.Now()
	viewSwapped := false
	if oldFace.deferredMgr != nil && ts.DeferredManager != nil {
		oldFace.deferredMgr.SwapView(ts.DeferredManager)
		viewSwapped = true
	}
	setter.SetToolSets(ts.ToolSets)
	if oldFace.mcpInvalidators != nil {
		oldFace.mcpInvalidators.Store(&newMCPInvs)
	}

	c.mu.Lock()
	if c.closed || c.items[siblingKey] != sibling || sibling.handle != oldHandle || sibling.agent == nil {
		// SetToolSets already installed ts.ToolSets onto oldAgent (owned by
		// oldHandle). Retire holds under oldHandle instead of closing them
		// immediately so any in-flight run on oldAgent (oldHandle.refs > 0)
		// cannot hit closed MCP ToolSets; retireToolSets closes immediately
		// when c.closed == true.
		c.retireToolSets(holds, siblingKey, oldHandle)
		c.mu.Unlock()
		arametrics.AgentHotSwapTotal.WithLabelValues("commit_conflict").Inc()
		return nil
	}
	oldHolds := sibling.toolSets
	sibling.toolSets = holds
	sibling.face = &faceMeta{
		fp:              newFP,
		shards:          shardMetasOf(sp),
		deferredMgr:     oldFace.deferredMgr, // 稳定句柄存活：视图已切，四件套持续生效
		flatNames:       newFlat,
		mcpInvalidators: oldFace.mcpInvalidators,
	}
	delete(c.items, siblingKey)
	// Evict any pre-existing entry at newKey (e.g. a dirty entry populated while
	// this miss waited to enter singleflight) before re-keying sibling onto
	// newKey so its toolSets are retired and its LRU element is never orphaned.
	if existing, exists := c.items[newKey]; exists && existing != sibling {
		c.evict(newKey)
	}
	sibling.key = newKey
	// 若 SetToolSets 期间收到非 MCP Invalidate 将 dirty 置 true，保留该 dirty 标记
	// 让下一请求触发后台重建，避免静默丢失失效。
	c.items[newKey] = sibling
	handle := sibling.handle
	retAgent := sibling.agent
	// 旧 hold 组在同一锁段内以存活 handle 进 graveyard，消除锁拆分窗口。
	c.retireToolSets(oldHolds, newKey, handle)
	c.mu.Unlock()

	swapMs := time.Since(swapStart).Milliseconds()
	arametrics.AgentHotSwapTotal.WithLabelValues("applied").Inc()
	lg.Info("Agent 在线热替换完成（免整实例重建）",
		loggateway.StepID("agent.hot_swap"),
		loggateway.Str("agent_id", ag.ID),
		loggateway.Str("agent_key", ag.AgentKey),
		loggateway.Int64("swap_ms", swapMs),
		loggateway.Int("shards", len(sp.specs)),
		loggateway.Bool("deferred_view_swapped", viewSwapped))
	c.emitCacheFlow(ctx, lg, "system.agent.hot_swap", "Agent 在线热替换完成（免整实例重建）",
		event.P("agent_id", ag.ID), event.P("agent_key", ag.AgentKey), event.P("swap_ms", swapMs), event.P("deferred_view_swapped", viewSwapped))
	return retAgent
}

// shardMetasOf 提取 plan 的分片面元数据。
func shardMetasOf(sp *shardPlan) []faceShardMeta {
	if sp == nil {
		return nil
	}
	out := make([]faceShardMeta, len(sp.specs))
	for i, spec := range sp.specs {
		out[i] = faceShardMeta{id: spec.id, group: spec.group, fp: spec.fp}
	}
	return out
}

// releaseHolds 关闭未安装的 hold 单元（中止路径）：Close 占位符 = 释放
// 分片引用，与 entry 退役语义一致。
func releaseHolds(holds []trpctool.ToolSet) {
	for _, h := range holds {
		if h != nil {
			_ = h.Close()
		}
	}
}

// loadToolBuildPlanForSwap 为热替换加载构建计划（eff/目录快照/确认门），
// 与 buildTRPCLLMAgentWithToolSets 的加载步骤一致（行为等价要求）。
func loadToolBuildPlanForSwap(ctx context.Context, ag biz.Agent, deps TRPCBuilderDeps) (*toolBuildPlan, error) {
	var eff map[string]bool
	var catalog *toolBuildCatalog
	if ag.Settings != nil && ag.Settings.ToolsEnabled {
		eff = loadEffectiveToolKeys(ctx, deps, ag.ID)
		catalog = loadToolBuildCatalog(ctx, ag.ID, eff, deps)
	}
	gate := buildToolConfirmGate(ctx, ag, deps, catalog.confirmCatalog(eff))
	return &toolBuildPlan{eff: eff, catalog: catalog, gate: gate}, nil
}
