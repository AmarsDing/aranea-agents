package deferred

import (
	"context"
	"sort"
	"sync"
	"time"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	"trpc.group/trpc-go/trpc-agent-go/tool"
)

// pendingSnapshotInvalidations bridges parallel tool-call worker views back to
// the parent invocation (trpc-agent-go clones inv.State on parallel workers).
// Guarded by mutex + TTL/cap so cancelled/panicking invocations can never leak.
var pendingSnapshotInvalidations = struct {
	mu      sync.Mutex
	entries map[string]time.Time
}{
	entries: make(map[string]time.Time),
}

const (
	pendingSnapshotInvalidationTTL = 30 * time.Minute
	pendingSnapshotInvalidationCap = 512
)

func recordPendingSnapshotInvalidation(invocationID string) {
	if invocationID == "" {
		return
	}
	now := time.Now()
	pendingSnapshotInvalidations.mu.Lock()
	if len(pendingSnapshotInvalidations.entries) >= pendingSnapshotInvalidationCap {
		cutoff := now.Add(-pendingSnapshotInvalidationTTL)
		for id, ts := range pendingSnapshotInvalidations.entries {
			if ts.Before(cutoff) {
				delete(pendingSnapshotInvalidations.entries, id)
			}
		}
		if len(pendingSnapshotInvalidations.entries) >= pendingSnapshotInvalidationCap {
			type entry struct {
				id string
				ts time.Time
			}
			all := make([]entry, 0, len(pendingSnapshotInvalidations.entries))
			for id, ts := range pendingSnapshotInvalidations.entries {
				all = append(all, entry{id: id, ts: ts})
			}
			sort.Slice(all, func(i, j int) bool { return all[i].ts.Before(all[j].ts) })
			evict := len(all) / 2
			if evict < 1 {
				evict = 1
			}
			for i := 0; i < evict; i++ {
				delete(pendingSnapshotInvalidations.entries, all[i].id)
			}
		}
	}
	pendingSnapshotInvalidations.entries[invocationID] = now
	pendingSnapshotInvalidations.mu.Unlock()
}

// ClearPendingSnapshotInvalidation removes any lingering invalidation marker
// when an invocation finishes (AfterAgent cleanup).
func ClearPendingSnapshotInvalidation(invocationID string) {
	if invocationID == "" {
		return
	}
	pendingSnapshotInvalidations.mu.Lock()
	delete(pendingSnapshotInvalidations.entries, invocationID)
	pendingSnapshotInvalidations.mu.Unlock()
}

// LLM 工具快照失效/追加的应用层实现。
//
// 背景（框架库化迁移 2026-11-03）：此前通过 fork 的公开包
// trpc-agent-go/toolsnapshot 代理框架 internal/flow/toolsnapshot 的
// Invalidate/Append；官方库中该实现位于 internal 包不可引用，但快照本身
// 以公开 Invocation 状态键存储，故此处经 agent.Invocation 公共 API
// （GetState/SetState/DeleteState）等价实现。
//
// 与 fork 的已知差异：fork 的 pendingMutations 解决了并行 tool call worker
// 只持有 invocation 视图副本（state map 拷贝）导致的失效丢失；官方库下
// 并行批内激活的工具可能到下一轮才可见（tool_load 返回文案已提示不要
// 在同批并行调用中立即使用目标工具）。
//
// 以下键名与官方库 internal/flow/toolsnapshot 的常量保持一致。
const (
	toolsSnapshotKey                  = "llmflow:tools_snapshot"
	hasFilteredUserToolsKey           = "llmflow:has_filtered_user_tools"
	filteredTraceableUserToolNamesKey = "llmflow:filtered_traceable_user_tool_names"
)

// SnapshotInvalidateFromContext clears the cached LLM tool snapshot for the
// invocation carried by ctx, forcing the next model request in the same
// invocation to rebuild the visible tool list (re-applying tool filters and
// activation state). It returns false when ctx carries no invocation.
func SnapshotInvalidateFromContext(ctx context.Context) bool {
	inv, ok := trpcagent.InvocationFromContext(ctx)
	if !ok || inv == nil {
		return false
	}
	inv.DeleteState(toolsSnapshotKey)
	inv.DeleteState(hasFilteredUserToolsKey)
	inv.DeleteState(filteredTraceableUserToolNamesKey)
	if inv.InvocationID != "" {
		recordPendingSnapshotInvalidation(inv.InvocationID)
	}
	return true
}

// ConsumePendingSnapshotInvalidation reports whether a parallel tool worker
// invalidated the tool snapshot for invocationID and clears the marker.
func ConsumePendingSnapshotInvalidation(invocationID string) bool {
	if invocationID == "" {
		return false
	}
	pendingSnapshotInvalidations.mu.Lock()
	_, ok := pendingSnapshotInvalidations.entries[invocationID]
	if ok {
		delete(pendingSnapshotInvalidations.entries, invocationID)
	}
	pendingSnapshotInvalidations.mu.Unlock()
	return ok
}

// ClearSnapshotOnInvocation deletes the cached tool snapshot keys directly on
// inv without re-arming pendingSnapshotInvalidations.
func ClearSnapshotOnInvocation(inv *trpcagent.Invocation) {
	if inv == nil {
		return
	}
	inv.DeleteState(toolsSnapshotKey)
	inv.DeleteState(hasFilteredUserToolsKey)
	inv.DeleteState(filteredTraceableUserToolNamesKey)
}

// SnapshotAppendFromContext adds t to the cached LLM tool snapshot for the
// invocation carried by ctx so a newly activated deferred tool is visible on
// the next model request in the same turn. Returns false when ctx carries no
// invocation, t is nil, or no snapshot is cached (callers should then
// invalidate instead).
func SnapshotAppendFromContext(ctx context.Context, t tool.Tool) bool {
	if t == nil {
		return false
	}
	inv, ok := trpcagent.InvocationFromContext(ctx)
	if !ok || inv == nil {
		return false
	}
	cached, ok := inv.GetState(toolsSnapshotKey)
	if !ok {
		return false
	}
	tools, ok := cached.([]tool.Tool)
	if !ok {
		return false
	}
	for _, existing := range tools {
		if existing != nil && existing.Declaration() != nil &&
			t.Declaration() != nil &&
			existing.Declaration().Name == t.Declaration().Name {
			return true // already present
		}
	}
	inv.SetState(toolsSnapshotKey, append(append([]tool.Tool(nil), tools...), t))
	return true
}
