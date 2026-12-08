package agent

import (
	"context"
	"sync/atomic"

	"aranea-agents/internal/agent/callbacks"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	trpcmodel "trpc.group/trpc-go/trpc-agent-go/model"
	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

// replyReminderSlot is a per-invocation atomic flag stored as a pointer in
// inv.State during BeforeAgent so parallel tool worker views share it without
// global maps or memory leaks.
type replyReminderSlot struct {
	pending atomic.Bool
}

// replyReminderStateKey is the invocation state key set by the AfterTool hook
// to signal that the next BeforeModel call should inject a reply reminder.
const replyReminderStateKey = "aranea.reply_reminder"

// replyReminderCue is the system message injected after each tool call to
// remind the LLM to output a brief reply before calling the next tool.
// This enforces the "中间回复规则" from DECISION.md at the plugin level,
// ensuring the model doesn't go silent for multiple tool calls in a row.
const replyReminderCue = `[系统提醒] 你刚刚执行了一个工具。在调用下一个工具之前，请先输出一段简短回复：
1. 已完成：工具执行了什么、结果如何
2. 下一步：接下来准备做什么
这能提高可观测性，让用户实时了解执行进度。`

func newReplyReminderBeforeAgentHook() callbacks.Callback {
	return callbacks.NewBeforeAgentHook(1, func(ctx context.Context, _ *trpcagent.BeforeAgentArgs) (*trpcagent.BeforeAgentResult, error) {
		if inv, ok := trpcagent.InvocationFromContext(ctx); ok && inv != nil {
			if _, exists := inv.GetState(replyReminderStateKey); !exists {
				inv.SetState(replyReminderStateKey, &replyReminderSlot{})
			}
		}
		return &trpcagent.BeforeAgentResult{Context: ctx}, nil
	})
}

// newReplyReminderAfterHook returns an AfterTool hook that sets invocation
// state after each tool call. The companion BeforeModel hook
// (newReplyReminderBeforeHook) reads this state and injects a system message
// reminding the LLM to output a reply.
//
// This implements Problem 6 方案B (plugin injection): even when the system
// prompt rule is not followed by the LLM, the plugin-level reminder provides
// a second layer of enforcement.
func newReplyReminderAfterHook() callbacks.AfterToolHook {
	return callbacks.NewAfterToolHook(0, func(ctx context.Context, args *trpctool.AfterToolArgs) (*trpctool.AfterToolResult, error) {
		if args == nil {
			return &trpctool.AfterToolResult{}, nil
		}
		inv, ok := trpcagent.InvocationFromContext(ctx)
		if !ok || inv == nil {
			return &trpctool.AfterToolResult{}, nil
		}
		if v, found := inv.GetState(replyReminderStateKey); found {
			if slot, ok := v.(*replyReminderSlot); ok && slot != nil {
				slot.pending.Store(true)
				return &trpctool.AfterToolResult{}, nil
			}
		}
		inv.SetState(replyReminderStateKey, true)
		return &trpctool.AfterToolResult{}, nil
	})
}

// newReplyReminderBeforeHook returns a BeforeModel hook that reads the
// reply-reminder state and injects a system message if a tool was called
// since the last LLM call. The state is cleared after injection so the
// reminder is only injected once per tool call.
func newReplyReminderBeforeHook() callbacks.Callback {
	return callbacks.NewBeforeModelHook(3, callbacks.LayerDynamic, func(ctx context.Context, args *trpcmodel.BeforeModelArgs) (*trpcmodel.BeforeModelResult, error) {
		if args == nil || args.Request == nil {
			return &trpcmodel.BeforeModelResult{Context: ctx}, nil
		}
		inv, ok := trpcagent.InvocationFromContext(ctx)
		if !ok || inv == nil {
			return &trpcmodel.BeforeModelResult{Context: ctx}, nil
		}
		need := false
		if v, found := inv.GetState(replyReminderStateKey); found {
			if slot, ok := v.(*replyReminderSlot); ok && slot != nil {
				need = slot.pending.Swap(false)
			} else {
				inv.SetState(replyReminderStateKey, false)
				if b, ok := v.(bool); ok && b {
					need = true
				}
			}
		}
		if !need {
			return &trpcmodel.BeforeModelResult{Context: ctx}, nil
		}

		args.Request.Messages = replaceDynamicCue(args.Request.Messages, replyReminderCueMarker, replyReminderCueMarker+replyReminderCue)
		return &trpcmodel.BeforeModelResult{Context: ctx}, nil
	})
}
