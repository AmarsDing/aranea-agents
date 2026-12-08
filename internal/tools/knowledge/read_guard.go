package knowledge

import (
	"context"
	"strings"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
)

const (
	// readGuardStateKey 记录本轮 Agent 已搜索到的文档与已实际打开阅读的文档（C2 先读后答，2608.02011）。
	readGuardStateKey = "aranea.knowledge.read_guard"
)

type readGuardState struct {
	SearchedDocs map[string]struct{}
	OpenedDocs   map[string]struct{}
	Reminded     bool
}

func getOrInitReadGuard(ctx context.Context) *readGuardState {
	inv, ok := trpcagent.InvocationFromContext(ctx)
	if !ok || inv == nil {
		return nil
	}
	if v, found := inv.GetState(readGuardStateKey); found {
		if st, ok := v.(*readGuardState); ok && st != nil {
			return st
		}
	}
	st := &readGuardState{
		SearchedDocs: make(map[string]struct{}),
		OpenedDocs:   make(map[string]struct{}),
	}
	inv.SetState(readGuardStateKey, st)
	return st
}

// MarkSearchedDocs 记录本轮搜索命中但尚未打开阅读的文档 ID（C2）。
func MarkSearchedDocs(ctx context.Context, docIDs []string) {
	st := getOrInitReadGuard(ctx)
	if st == nil {
		return
	}
	for _, id := range docIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			st.SearchedDocs[id] = struct{}{}
		}
	}
}

// MarkOpenedDoc 记录本轮 Agent 通过 knowledge_open 实际阅读过的文档 ID（C2）。
func MarkOpenedDoc(ctx context.Context, docID string) {
	st := getOrInitReadGuard(ctx)
	if st == nil {
		return
	}
	docID = strings.TrimSpace(docID)
	if docID != "" {
		st.OpenedDocs[docID] = struct{}{}
	}
}

// NeedsReadBeforeAnswer 判断本轮是否出现「搜了结果但尚未打开任何一篇核对」的程序性失败风险（C2）。
// 返回需要建议先读的文档 ID 列表；每次调用若触发会标记 Reminded=true 防止死循环。
func NeedsReadBeforeAnswer(ctx context.Context) (bool, []string) {
	st := getOrInitReadGuard(ctx)
	if st == nil || st.Reminded {
		return false, nil
	}
	if len(st.SearchedDocs) == 0 || len(st.OpenedDocs) > 0 {
		return false, nil
	}
	st.Reminded = true
	ids := make([]string, 0, len(st.SearchedDocs))
	for id := range st.SearchedDocs {
		ids = append(ids, id)
	}
	return true, ids
}
