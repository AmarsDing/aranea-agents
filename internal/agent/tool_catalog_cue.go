package agent

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"os"
	"strconv"
	"unicode/utf8"

	"aranea-agents/internal/agent/callbacks"
	"aranea-agents/internal/decide"
	"aranea-agents/internal/metrics"
	"aranea-agents/internal/tools/deferred"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	trpcmodel "trpc.group/trpc-go/trpc-agent-go/model"
	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

// newToolCatalogCueBeforeHook 创建目录 cue 的 BeforeModel hook。
//
// 当 agent 有 deferred 工具时，将「工具名 + 一句话描述」清单追加到消息流末尾，
// 让模型知道有哪些按需加载的工具可用。目录区按 key 排序、无动态状态；
// P1-4 起每轮按当前用户 query 追加 Top-N「推荐区」（语义预激活），
// 无匹配时输出与静态版字节一致。
//
// P0-2B 方案B：目录与静态 cue 每轮经 CatalogSnapshot 读当前视图（原子加载），
// 热替换 SwapView 后下一轮即渲染新目录，hook 自身无需替换。
//
// 设计依据（29-token §14.4 WP-4 + P1-4）：
//   - 静态目录区：长尾工具以「工具名 + 一句话描述」清单注入，按 key 排序
//   - 动态推荐区：按 query 相关度排序 Top-N，提升模型发现率
//   - cue 注入在消息流尾部（最后一条用户消息之后），本就处于可缓存前缀之外，
//     每轮动态渲染对前缀缓存零影响
//   - 模型经 tool_load 元工具按需把完整 schema 加载进消息流尾部
//
// 分区说明（79-runtime-governance 附录 A · F-A5 整改 2026-08-25）：本 hook 标
// LayerSemiStatic 仅控执行序（先于 LayerDynamic 的注入类 hook 执行），不代表
// 内容会话内稳定——推荐区按当前 query 每轮可变。落区恒为 tail（appendDynamicCue），
// 不触碰 head/conv，与 Cache-First 装配契约（C1/C2）无冲突；行为不变，仅澄清语义。
func newToolCatalogCueBeforeHook(deps TRPCBuilderDeps) callbacks.Callback {
	return newToolCatalogCueBeforeHookWithFilter(deps, nil)
}

func newToolCatalogCueBeforeHookWithFilter(deps TRPCBuilderDeps, toolFilter trpctool.FilterFunc) callbacks.Callback {
	dm := deps.DeferredManager
	if dm == nil {
		return nil
	}
	if len(dm.CatalogNames()) == 0 {
		return nil
	}

	return callbacks.NewBeforeModelHook(4, callbacks.LayerSemiStatic, func(ctx context.Context, args *trpcmodel.BeforeModelArgs) (*trpcmodel.BeforeModelResult, error) {
		if args == nil || args.Request == nil {
			return &trpcmodel.BeforeModelResult{Context: ctx}, nil
		}
		// Bridge parallel tool_load activations across cloned worker invocation views:
		// if a parallel worker called tool_load, clear the parent invocation's stale
		// tool snapshot and immediately expose newly activated tools (with real
		// prefixes and ToolDecorator wrappers from inv.Agent.Tools()) on this request,
		// enforcing both agent-level deny filters and RunOptions.ToolFilter.
		if inv, ok := trpcagent.InvocationFromContext(ctx); ok && inv != nil && deferred.ConsumePendingSnapshotInvalidation(inv.InvocationID) {
			deferred.ClearSnapshotOnInvocation(inv)
			if inv.Agent != nil {
				if args.Request.Tools == nil {
					args.Request.Tools = make(map[string]trpctool.Tool)
				}
				var candidateTools []trpctool.Tool
				if ft, ok := inv.Agent.(interface{ FilterTools(context.Context) []trpctool.Tool }); ok {
					// FilterTools(ctx) propagates the live request ctx (auth,
					// tenant, deadline) to RefreshToolSetsOnRun instead of
					// inv.Agent.Tools() which uses context.Background().
					candidateTools = ft.FilterTools(ctx)
				} else {
					candidateTools = inv.Agent.Tools()
				}
				for _, t := range candidateTools {
					if t == nil || t.Declaration() == nil {
						continue
					}
					name := t.Declaration().Name
					if _, exists := args.Request.Tools[name]; exists {
						continue
					}
					if !dm.IsInCatalog(name) || !dm.IsActivated(ctx, name) {
						continue
					}
					if toolFilter != nil && !toolFilter(ctx, t) {
						continue
					}
					if inv.RunOptions.ToolFilter != nil && !inv.RunOptions.ToolFilter(ctx, t) {
						continue
					}
					args.Request.Tools[name] = t
				}
			}
		}
		catalog, staticCue := dm.CatalogSnapshot()
		if staticCue == "" {
			return &trpcmodel.BeforeModelResult{Context: ctx}, nil
		}
		// P1-4 语义预激活：按当前用户 query 渲染 Top-N 推荐区。
		cue := staticCue
		matched := false
		query := lastUserMessageText(args.Request.Messages)
		if recommended := deferred.RankCatalogEntries(catalog, query, deferred.CatalogRecommendLimit); len(recommended) > 0 {
			cue = deferred.RenderCatalogCueWithRecommendations(catalog, recommended)
			matched = true
			emitToolRelevanceShadow(ctx, deps, query, recommended)
		}
		// P1-4 漏斗度量：预激活覆盖率（推荐区非空的轮次占比）。
		metrics.DeferredCatalogRecommendTotal.WithLabelValues(strconv.FormatBool(matched)).Inc()
		// 上下文预算台账（29-token §9.6）：目录 cue 与 Request.Tools schema 分列，
		// 避免先写入 tools_schema 导致计量 hook 跳过、tools_count 恒为 0。
		recordContextBudgetOnce(ctx, ContextBudgetCategoryToolCatalogCue, utf8.RuneCountInString(cue))
		args.Request.Messages = replaceDynamicCue(args.Request.Messages, toolCatalogCueMarker, toolCatalogCueMarker+cue)
		return &trpcmodel.BeforeModelResult{Context: ctx}, nil
	})
}

// newToolCatalogCueAfterAgentCleanupHook removes any lingering parallel
// snapshot-invalidation marker when an invocation ends.
func newToolCatalogCueAfterAgentCleanupHook() callbacks.Callback {
	return callbacks.NewAfterAgentHook(99, func(ctx context.Context, _ *trpcagent.AfterAgentArgs) (*trpcagent.AfterAgentResult, error) {
		if inv, ok := trpcagent.InvocationFromContext(ctx); ok && inv != nil && inv.InvocationID != "" {
			deferred.ClearPendingSnapshotInvalidation(inv.InvocationID)
		}
		return &trpcagent.AfterAgentResult{Context: ctx}, nil
	})
}

// emitToolRelevanceShadow double-records BM25 catalog recommendations for
// JEV Phase-1 tool_relevance gold harvest. Gated by ARANEA_JEV_SHADOW=on;
// each recommended tool is recorded as incumbent key=needed (they entered
// the recommend band). Zero effect on cue rendering.
func emitToolRelevanceShadow(ctx context.Context, deps TRPCBuilderDeps, task string, recommended []deferred.DeferredToolEntry) {
	if os.Getenv("ARANEA_JEV_SHADOW") != "on" || deps.DecisionCollector == nil || len(recommended) == 0 {
		return
	}
	// The catalog cue runs before every model call of a turn; record the
	// recommendation once per invocation.
	inv, hasInv := trpcagent.InvocationFromContext(ctx)
	if hasInv && inv != nil {
		if _, done := inv.GetState(toolShadowEmittedKey); done {
			return
		}
		inv.SetState(toolShadowEmittedKey, true)
	}
	names := make([]string, 0, len(recommended))
	scores := make(map[string]float64, len(recommended))
	for i, e := range recommended {
		names = append(names, e.Name)
		// Rank order as a soft score stand-in (BM25 raw scores stay inside RankCatalogEntries).
		scores[e.Name] = float64(len(recommended) - i)
	}
	corrID := toolShadowCorrID(task, names[0])
	if hasInv && inv != nil {
		appendToolShadowCorrID(inv, corrID)
	}
	rec := decide.SharedRecorder(deps.DecisionCollector, deps.Logger())
	rec.Emit(ctx, decide.ShadowEvent{
		CorrelationID: corrID,
		QuestionID:    "tool_relevance",
		State: map[string]any{
			"task":            task,
			"tool_candidates": names,
		},
		Incumbent: decide.Incumbent{
			Key:     "needed",
			Scores:  scores,
			Method:  "bm25",
			Matched: true,
		},
	})
}

func toolShadowCorrID(task, top string) string {
	h := sha1.New()
	h.Write([]byte("tool_relevance"))
	h.Write([]byte{0})
	h.Write([]byte(task))
	h.Write([]byte{0})
	h.Write([]byte(top))
	return hex.EncodeToString(h.Sum(nil))[:16]
}
