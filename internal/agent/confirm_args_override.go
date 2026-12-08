package agent

import (
	"context"
	"sync"
)

// ConfirmArgsOverride 让某个领域在用户批准确认卡时，按卡片上的改选重写工具参数
// （例：派编程任务的卡片上把工具从 Codex 改成 Claude Code、换一个项目）。
// 返回 nil 表示不改；返回值必须是该工具可接受的完整参数 JSON。
type ConfirmArgsOverride func(ctx context.Context, sessionID, toolCallID string, args []byte) []byte

var (
	confirmArgsOverrideMu sync.RWMutex
	confirmArgsOverrides  = map[string]ConfirmArgsOverride{}
)

// RegisterConfirmArgsOverride 按工具键登记改写函数（装配期调用；重复登记以后者为准）。
func RegisterConfirmArgsOverride(toolKey string, fn ConfirmArgsOverride) {
	confirmArgsOverrideMu.Lock()
	defer confirmArgsOverrideMu.Unlock()
	if fn == nil {
		delete(confirmArgsOverrides, toolKey)
		return
	}
	confirmArgsOverrides[toolKey] = fn
}

// applyConfirmArgsOverride 返回用户在确认卡上改选后的参数；没有改选返回 nil（沿用原参数）。
func applyConfirmArgsOverride(ctx context.Context, toolKey, sessionID, toolCallID string, args []byte) []byte {
	confirmArgsOverrideMu.RLock()
	fn := confirmArgsOverrides[toolKey]
	confirmArgsOverrideMu.RUnlock()
	if fn == nil || sessionID == "" || toolCallID == "" {
		return nil
	}
	return fn(ctx, sessionID, toolCallID, args)
}
