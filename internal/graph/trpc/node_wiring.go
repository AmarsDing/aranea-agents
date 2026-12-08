package graph

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	trpcgraph "trpc.group/trpc-go/trpc-agent-go/graph"
	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

func normalizeNodeType(t string) string {
	return strings.ToLower(strings.TrimSpace(t))
}

func nodeOptions(n NodeDef, cfg GraphBuildConfig, resolvedFallback trpcagent.Agent, deps *GraphNodeResolverSet) []trpcgraph.Option {
	opts := []trpcgraph.Option{}
	if n.InterruptBefore {
		opts = append(opts, trpcgraph.WithInterruptBefore())
	}
	if n.InterruptAfter {
		opts = append(opts, trpcgraph.WithInterruptAfter())
	}
	if len(n.Destinations) > 0 {
		ends := make(map[string]string, len(n.Destinations))
		for _, d := range n.Destinations {
			d = strings.TrimSpace(d)
			if d == "" {
				continue
			}
			ends[d] = d
		}
		if len(ends) > 0 {
			opts = append(opts, trpcgraph.WithEndsMap(ends))
		}
	}
	if n.RetryMaxAttempts > 0 {
		opts = append(opts, trpcgraph.WithRetryPolicy(trpcgraph.WithSimpleRetry(n.RetryMaxAttempts)))
	}
	if n.CacheEnabled {
		pol := trpcgraph.DefaultCachePolicy()
		if n.CacheTTLSeconds > 0 {
			pol = &trpcgraph.CachePolicy{
				KeyFunc: trpcgraph.DefaultCachePolicy().KeyFunc,
				TTL:     time.Duration(n.CacheTTLSeconds) * time.Second,
			}
		}
		opts = append(opts, trpcgraph.WithNodeCachePolicy(pol))
	}
	opts = append(opts, agentMapperOptions(n, cfg)...)
	// critic_loop finish (critic) agent nodes capture each evaluation round into
	// node-scoped state metadata so the cond func can enforce max_iterations /
	// loop-until-dry per critic node (multi-critic graphs stay isolated).
	if ids := criticLoopFinishAgentNodeIDs(cfg); len(ids) > 0 {
		if _, ok := ids[n.ID]; ok {
			opts = append(opts, trpcgraph.WithPostNodeCallback(criticRoundCaptureCallbackForNode(n.ID)))
		}
	}
	var breakers *biz.NodeCircuitBreakerRegistry
	if deps != nil {
		breakers = deps.NodeBreakers
	}
	opts = append(opts, circuitBreakerOptions(n, cfg, breakers)...)
	opts = append(opts, swarmSafetyOptions(n, cfg)...)
	opts = append(opts, failureRecoveryOptions(n, resolvedFallback)...)
	// P3-2（2026-09-03 语义面防线）：synthesizer 节点合成前产出校验通告。
	opts = append(opts, deliverableInspectionOptions(n)...)
	return opts
}

func agentMapperOptions(n NodeDef, cfg GraphBuildConfig) []trpcgraph.Option {
	opts := []trpcgraph.Option{}
	if m := parseInputMapper(n.InputMapperJSON); m != nil {
		opts = append(opts, trpcgraph.WithSubgraphInputMapper(m))
	}
	if m := agentOutputMapperFor(n, cfg); m != nil {
		opts = append(opts, trpcgraph.WithSubgraphOutputMapper(m))
	}
	if n.IsolatedMessages {
		opts = append(opts, trpcgraph.WithSubgraphIsolatedMessages(true))
	}
	if n.InputFromLastResponse {
		opts = append(opts, trpcgraph.WithSubgraphInputFromLastResponse())
	}
	return opts
}

func wireNode(ctx context.Context, sg *trpcgraph.StateGraph, n NodeDef, cfg GraphBuildConfig, deps *GraphNodeResolverSet, lg loggateway.Logger) ([]trpcagent.Agent, error) {
	var resolvedFallback trpcagent.Agent
	var fallbackErr error
	fb := strings.TrimSpace(n.FallbackAgent)
	if fb != "" && deps != nil && deps.Agents != nil {
		var fa trpcagent.Agent
		fa, fallbackErr = deps.Agents.ResolveAgent(ctx, fb)
		if fallbackErr == nil && fa != nil {
			resolvedFallback = wrapAgentNodeInstruction(fa, n.Instruction)
		}
	}
	opts := nodeOptions(n, cfg, resolvedFallback, deps)
	switch normalizeNodeType(n.Type) {
	case biz.NodeTypeLLM:
		if deps == nil || deps.Models == nil {
			return nil, apierror.BadRequest(apierror.DomainGraph, fmt.Sprintf("graph: node %q type llm requires GraphNodeResolverSet.Models", n.ID))
		}
		mdl, err := deps.Models.ResolveModel(ctx, n.ModelName)
		if err != nil {
			return nil, apierror.Internal(apierror.DomainGraph, fmt.Sprintf("graph: node %q llm model: %v", n.ID, err))
		}
		toolMap := map[string]trpctool.Tool{}
		if deps.Tools != nil && len(n.ToolNames) > 0 {
			toolMap, err = deps.Tools.ResolveTools(ctx, n.ToolNames)
			if err != nil {
				return nil, apierror.Internal(apierror.DomainGraph, fmt.Sprintf("graph: node %q llm tools: %v", n.ID, err))
			}
		}
		sg.AddLLMNode(n.ID, mdl, n.Instruction, toolMap, opts...)
		return nil, nil
	case biz.NodeTypeTool, biz.NodeTypeTools:
		if deps == nil || deps.Tools == nil {
			return nil, apierror.BadRequest(apierror.DomainGraph, fmt.Sprintf("graph: node %q type tool requires GraphNodeResolverSet.Tools", n.ID))
		}
		toolMap, err := deps.Tools.ResolveTools(ctx, n.ToolNames)
		if err != nil {
			return nil, apierror.Internal(apierror.DomainGraph, fmt.Sprintf("graph: node %q tools: %v", n.ID, err))
		}
		sg.AddToolsNode(n.ID, toolMap, opts...)
		return nil, nil
	case biz.NodeTypeAgent:
		ref := strings.TrimSpace(n.AgentName)
		if ref == "" {
			ref = strings.TrimSpace(n.ID)
		}
		if deps == nil || deps.Agents == nil {
			return nil, apierror.BadRequest(apierror.DomainGraph, fmt.Sprintf("graph: node %q type agent requires GraphNodeResolverSet.Agents", n.ID))
		}
		sub, err := deps.Agents.ResolveAgent(ctx, ref)
		if err != nil {
			return nil, apierror.Internal(apierror.DomainGraph, fmt.Sprintf("graph: node %q agent %q: %v", n.ID, ref, err))
		}
		// 节点 instruction 必须随 agent 节点送达（框架 AddAgentNode 不传递，
		// 仅 LLM 节点使用 instruction）；包装注入到用户消息头部，保持系统
		// 提示前缀稳定以命中 LLM/构建缓存。
		sub = wrapAgentNodeInstruction(sub, n.Instruction)
		extras := []trpcagent.Agent{sub}
		if fb != "" {
			if fallbackErr != nil {
				return nil, apierror.Internal(apierror.DomainGraph, fmt.Sprintf("graph: node %q fallback agent %q: %v", n.ID, fb, fallbackErr))
			}
			if resolvedFallback != nil {
				extras = append(extras, resolvedFallback)
			}
		}
		sg.AddAgentNode(n.ID, opts...)
		return extras, nil
	case biz.NodeTypeFunction:
		if n.Func != nil {
			sg.AddNode(n.ID, n.Func, opts...)
			return nil, nil
		}
		if strings.TrimSpace(n.FuncRef) == biz.SkipNodeFuncRef {
			sg.AddNode(n.ID, SkipNodeFunc(n.ID), opts...)
			return nil, nil
		}
		// Try resolving via FunctionResolver if available.
		if deps != nil && deps.Functions != nil && strings.TrimSpace(n.FuncRef) != "" {
			ct, err := deps.Functions.ResolveFunction(ctx, n.FuncRef)
			if err == nil && ct != nil {
				sg.AddNode(n.ID, callableToolToNodeFunc(n.ID, ct), opts...)
				return nil, nil
			}
			// Degradation: FunctionResolver failed, fall back to skip node with warning.
			// The function will be treated as a no-op pass-through at runtime.
			if lg != nil {
				lg.Warn("FunctionResolver 降级：运行时函数解析失败，节点将作为 no-op 透传",
					loggateway.StepID("graph.function_resolver_degradation"),
					loggateway.Str("node_id", n.ID),
					loggateway.Str("func_ref", n.FuncRef),
					loggateway.Err(err))
			}
			sg.AddNode(n.ID, SkipNodeFunc(n.ID), opts...)
			return nil, nil
		}
		return nil, apierror.BadRequest(apierror.DomainGraph, fmt.Sprintf("graph: node %q type function requires Func or %q FuncRef", n.ID, biz.SkipNodeFuncRef))
	case biz.NodeTypeRouter:
		sg.AddNode(n.ID, func(ctx context.Context, state trpcgraph.State) (any, error) {
			return nil, nil
		}, opts...)
		return nil, nil
	case biz.NodeTypeTask, biz.NodeTypeReview, biz.NodeTypeHuman:
		if !n.InterruptAfter {
			opts = append(opts, trpcgraph.WithInterruptAfter())
		}
		sg.AddNode(n.ID, func(ctx context.Context, state trpcgraph.State) (any, error) {
			return nil, nil
		}, opts...)
		return nil, nil
	default:
		if n.Func == nil {
			return nil, apierror.BadRequest(apierror.DomainGraph, fmt.Sprintf("graph: node %q has no Func (type=%q FuncRef=%q)", n.ID, n.Type, n.FuncRef))
		}
		sg.AddNode(n.ID, n.Func, opts...)
		return nil, nil
	}
}

// callableToolToNodeFunc wraps a CallableTool as a NodeFunc for graph function nodes.
func callableToolToNodeFunc(id string, ct trpctool.CallableTool) trpcgraph.NodeFunc {
	return func(ctx context.Context, state trpcgraph.State) (any, error) {
		var rawArgs []byte
		if len(state) > 0 {
			serializable := make(map[string]any, len(state))
			for k, v := range state {
				if _, err := json.Marshal(v); err == nil {
					serializable[k] = v
				}
			}
			if len(serializable) > 0 {
				if b, err := json.Marshal(serializable); err == nil {
					rawArgs = b
				}
			}
		}
		result, err := ct.Call(ctx, rawArgs)
		if err != nil {
			return nil, err
		}
		// Return only newly produced delta keys; returning a full state copy
		// causes additive reducers (e.g. MessageReducer on state["messages"])
		// to duplicate prior state entries on every function node execution.
		out := trpcgraph.State{
			"last_tool_result": result,
		}
		if id != "" {
			out[id] = result
		}
		return out, nil
	}
}
