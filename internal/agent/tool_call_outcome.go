package agent

import (
	"context"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"aranea-agents/internal/agent/callbacks"
	"aranea-agents/internal/decide"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

// Invocation state for the tool-call outcome label (JEV A7).
const (
	toolShadowEmittedKey        = "aranea.jev.tool_shadow_emitted"
	toolCallLabelStateKey       = "aranea.jev.tool_call_label"
	toolCallOutcomeHookPriority = 98
	maxOutcomeTools             = 64
)

// toolCallLabel is the invocation's tool-call label state. It is stored as a
// pointer so cloned invocations share one emitted flag, and it names the
// owning invocation: a cloned sub-agent's tools and completion must not label
// the parent's tool / MCP shadow pairs. Parallel worker views that keep the
// owner's InvocationID do count, as they run the owner's own tool calls.
type toolCallLabel struct {
	owner   string
	mu      sync.Mutex
	corrIDs []string
	tools   []string
	emitted atomic.Bool
}

func toolCallLabelOf(inv *trpcagent.Invocation) *toolCallLabel {
	if inv == nil {
		return nil
	}
	v, ok := inv.GetState(toolCallLabelStateKey)
	if !ok {
		return nil
	}
	l, _ := v.(*toolCallLabel)
	return l
}

// appendToolShadowCorrID records a tool / MCP shadow correlation id on the
// invocation so the outcome emitted after the run can label it.
func appendToolShadowCorrID(inv *trpcagent.Invocation, corrID string) {
	corrID = strings.TrimSpace(corrID)
	if inv == nil || corrID == "" {
		return
	}
	l := toolCallLabelOf(inv)
	if l == nil || l.owner != inv.InvocationID {
		l = &toolCallLabel{owner: inv.InvocationID}
		inv.SetState(toolCallLabelStateKey, l)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, id := range l.corrIDs {
		if id == corrID {
			return
		}
	}
	l.corrIDs = append(l.corrIDs, corrID)
}

// newCalledToolsCaptureAfterHook records the names of tools the owning
// invocation actually called, once a tool / MCP shadow was emitted for it.
// Off unless ARANEA_JEV_SHADOW=on and a decision collector is wired.
func newCalledToolsCaptureAfterHook(deps TRPCBuilderDeps) callbacks.Callback {
	if deps.DecisionCollector == nil {
		return nil
	}
	return callbacks.NewAfterToolHook(toolCallOutcomeHookPriority, func(ctx context.Context, args *trpctool.AfterToolArgs) (*trpctool.AfterToolResult, error) {
		if os.Getenv("ARANEA_JEV_SHADOW") != "on" || args == nil {
			return nil, nil
		}
		name := strings.TrimSpace(args.ToolName)
		if name == "" {
			return nil, nil
		}
		inv, ok := trpcagent.InvocationFromContext(ctx)
		if !ok || inv == nil {
			return nil, nil
		}
		l := toolCallLabelOf(inv)
		if l == nil || l.owner != inv.InvocationID {
			return nil, nil
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		if len(l.corrIDs) == 0 || len(l.tools) >= maxOutcomeTools {
			return nil, nil
		}
		for _, c := range l.tools {
			if c == name {
				return nil, nil
			}
		}
		l.tools = append(l.tools, name)
		return nil, nil
	})
}

// newToolCallOutcomeAfterAgentHook labels the invocation's tool_relevance and
// mcp_server_choice shadow pairs with the tools it actually called (possibly
// none). Recorded once per owning invocation.
func newToolCallOutcomeAfterAgentHook(deps TRPCBuilderDeps) callbacks.Callback {
	if deps.DecisionCollector == nil {
		return nil
	}
	return callbacks.NewAfterAgentHook(toolCallOutcomeHookPriority, func(ctx context.Context, args *trpcagent.AfterAgentArgs) (*trpcagent.AfterAgentResult, error) {
		done := &trpcagent.AfterAgentResult{Context: ctx}
		if os.Getenv("ARANEA_JEV_SHADOW") != "on" {
			return done, nil
		}
		if args != nil && args.Error != nil {
			// A failed run says nothing about which tools were needed.
			return done, nil
		}
		inv, ok := trpcagent.InvocationFromContext(ctx)
		if !ok || inv == nil {
			return done, nil
		}
		l := toolCallLabelOf(inv)
		if l == nil || l.owner != inv.InvocationID {
			return done, nil
		}
		l.mu.Lock()
		ids := append([]string(nil), l.corrIDs...)
		tools := append([]string{}, l.tools...)
		l.mu.Unlock()
		if len(ids) == 0 || !l.emitted.CompareAndSwap(false, true) {
			return done, nil
		}
		sort.Strings(tools)
		sessionID := ""
		if inv.Session != nil {
			sessionID = strings.TrimSpace(inv.Session.ID)
		}
		decide.SharedRecorder(deps.DecisionCollector, deps.Logger()).EmitOutcome(ctx, decide.OutcomeEvent{
			CorrelationIDs: ids,
			Kind:           decide.OutcomeToolCalls,
			Detail:         map[string]any{"tools": tools},
			SessionID:      sessionID,
		})
		return done, nil
	})
}
