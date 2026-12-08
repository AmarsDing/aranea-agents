package agent

import (
	"context"
	"strings"

	"aranea-agents/internal/agent/callbacks"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/metrics"
	"aranea-agents/internal/tools/deferred"
	"aranea-agents/pkg/loggateway"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
)

// fileIntentTools are workspace file tools promoted from the deferred catalog
// on turns where the user explicitly asks to save, write, create, or inspect
// local workspace files (e.g. Spirit saving generated code/documents directly
// into the session's bound workspace with HITL confirmation).
var fileIntentTools = []string{
	"save_file",
	"copy_file",
	"read_file",
	"list_file",
	"replace_content",
	"diff_edit",
}

var fileIntentKeywords = []string{
	"保存",
	"复制",
	"副本",
	"另存",
	"存到",
	"存为",
	"存下来",
	"存一下",
	"存成",
	"落盘",
	"落地",
	"写入",
	"写到",
	"写进",
	"导出",
	"新建文件",
	"新建文档",
	"创建文件",
	"创建文档",
	"生成文件",
	"本地文件",
	"工作目录",
	"工作空间",
	"读取文件",
	"查看文件",
	"打开文件",
	"修改文件",
	"文件",
	"文档",
	"save_file",
	"save file",
	"save to",
	"write file",
	"write to",
	"create file",
	"export",
	".html",
	".md",
	".txt",
	".json",
	".csv",
	".py",
	".js",
	".ts",
}

// looksLikeFileOperationIntent reports whether userMsg explicitly requests
// saving, creating, editing, or reading a local/workspace file.
func looksLikeFileOperationIntent(userMsg string) bool {
	lower := strings.ToLower(strings.TrimSpace(userMsg))
	if lower == "" {
		return false
	}
	for _, kw := range fileIntentKeywords {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	if strings.Contains(lower, "file") &&
		(strings.Contains(lower, "save") ||
			strings.Contains(lower, "write") ||
			strings.Contains(lower, "create") ||
			strings.Contains(lower, "read") ||
			strings.Contains(lower, "edit")) {
		return true
	}
	return false
}

// newFileIntentPromoteBeforeHook deterministically promotes workspace file
// tools from the deferred catalog into Request.Tools when the user asks to
// save/write/read files, avoiding casual-chat token overhead while ensuring
// first-turn schema visibility without a tool_load round-trip.
func newFileIntentPromoteBeforeHook(ag biz.Agent, dm *deferred.DeferredToolManager, lg loggateway.Logger) callbacks.Callback {
	if dm == nil {
		return nil
	}
	if ag.Settings == nil || !ag.Settings.ToolsEnabled {
		return nil
	}
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return callbacks.NewBeforeAgentHook(3, func(ctx context.Context, args *trpcagent.BeforeAgentArgs) (*trpcagent.BeforeAgentResult, error) {
		msg := ""
		if args != nil && args.Invocation != nil {
			msg = args.Invocation.Message.Content
		}
		if msg == "" {
			if inv, ok := trpcagent.InvocationFromContext(ctx); ok && inv != nil {
				msg = inv.Message.Content
			}
		}
		if !looksLikeFileOperationIntent(msg) {
			return &trpcagent.BeforeAgentResult{Context: ctx}, nil
		}
		activated := 0
		for _, name := range fileIntentTools {
			resolved, ok := dm.ResolveName(name)
			if !ok {
				resolved = name
			}
			if !dm.IsInCatalog(resolved) || dm.IsActivated(ctx, resolved) {
				continue
			}
			if _, err := dm.Activate(ctx, resolved); err != nil {
				lg.Warn("文件操作意图工具激活失败",
					loggateway.StepID("agent.file_intent.promote"),
					loggateway.Str("tool", resolved),
					loggateway.Err(err),
				)
				metrics.DeferredToolActivationTotal.WithLabelValues(resolved, "file_intent_error").Inc()
				continue
			}
			metrics.DeferredToolActivationTotal.WithLabelValues(resolved, "file_intent").Inc()
			activated++
		}
		if activated > 0 {
			lg.Info("文件操作意图命中，工作区文件工具已激活",
				loggateway.StepID("agent.file_intent.promote"),
				loggateway.Int("activated", activated),
			)
		}
		return &trpcagent.BeforeAgentResult{Context: ctx}, nil
	})
}
