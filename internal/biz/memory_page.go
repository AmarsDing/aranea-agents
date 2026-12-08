package biz

import (
	"context"
	"sort"
	"strings"
	"time"
)

// ── 记忆页重设计 P2（2026-12-08）──────────────────────────────────────────
//
// 记忆页（/memory）需要的几份只读数据：画像卡、按主题归并的场景、写入决定流水、
// 原话证据计数、生效事实的用量合计。设计见
// docs/aranea-agents/design/2026-12-07-记忆页重设计方案.md §5（B1–B5）。

// MemoryPageReader 是记忆页的只读窄口。
// Stability:evolving
type MemoryPageReader interface {
	// ListProfileCardsByAgent 列出一个 Agent 名下的画像卡（每个用户一张），最近更新的在前。
	ListProfileCardsByAgent(ctx context.Context, agentID string) ([]ProfileCard, error)
	// ListScenesByUser 列出一个用户的场景（按主题归并的要点，user 作用域、各 Agent 共用），最近更新的在前。
	ListScenesByUser(ctx context.Context, userID string, limit int) ([]MemoryScene, error)
	// ListFactWriteLog 列出与这个 Agent 有关的写入决定流水（fact_write.*），最新在前。
	// 新记录按审计元数据里的 agent_id 归属；旧记录按来源情景的 agent 归属。
	ListFactWriteLog(ctx context.Context, agentID string, limit int) ([]MemoryWriteLogRow, error)
	// CountEvidence 统计原话证据段：总数与 todayStart（UTC）之后新增的。
	CountEvidence(ctx context.Context, agentID string, todayStart time.Time) (total, today int32, err error)
	// SumFactUsage 汇总生效、非探活事实的回想 / 注入 / 引用次数。
	SumFactUsage(ctx context.Context, agentID string) (MemoryFactUsageTotals, error)
	// ListEvidenceAround 取一条消息的原话证据，带同一会话里前后各 radius 条消息（P3 · B6）。
	ListEvidenceAround(ctx context.Context, sessionID, messageID string, radius int) ([]EvidenceChunk, error)
	// ListDuplicatePairs 找这个 Agent 生效记忆里说同一件事的成对候选（P3 · B7）。
	// semantic=false 表示向量不可用，只按规范化后完全相同的说法配对。
	ListDuplicatePairs(ctx context.Context, agentID string, minSimilarity float64) (pairs []MemoryDuplicatePair, semantic bool, err error)
}

// MemoryDuplicatePair 是一对疑似重复的记忆。
type MemoryDuplicatePair struct {
	A, B       string
	Similarity float64
}

// MemoryDuplicateGroup 是一组疑似重复的记忆（成对关系连通起来）。
type MemoryDuplicateGroup struct {
	FactIDs    []string
	Similarity float64 // 组内最高相似度
}

// GroupDuplicatePairs 把成对的疑似重复连通成组（并查集），组按相似度从高到低、组内 id 按出现顺序。
func GroupDuplicatePairs(pairs []MemoryDuplicatePair) []MemoryDuplicateGroup {
	parent := map[string]string{}
	var order []string
	var find func(string) string
	find = func(x string) string {
		if parent[x] != x {
			parent[x] = find(parent[x])
		}
		return parent[x]
	}
	add := func(x string) {
		if _, ok := parent[x]; !ok {
			parent[x] = x
			order = append(order, x)
		}
	}
	best := map[string]float64{}
	for _, p := range pairs {
		if p.A == "" || p.B == "" || p.A == p.B {
			continue
		}
		add(p.A)
		add(p.B)
		ra, rb := find(p.A), find(p.B)
		if ra != rb {
			parent[rb] = ra
			if best[rb] > best[ra] {
				best[ra] = best[rb]
			}
		}
		if r := find(p.A); p.Similarity > best[r] {
			best[r] = p.Similarity
		}
	}
	byRoot := map[string]*MemoryDuplicateGroup{}
	var roots []string
	for _, id := range order {
		r := find(id)
		g, ok := byRoot[r]
		if !ok {
			g = &MemoryDuplicateGroup{Similarity: best[r]}
			byRoot[r] = g
			roots = append(roots, r)
		}
		g.FactIDs = append(g.FactIDs, id)
	}
	out := make([]MemoryDuplicateGroup, 0, len(roots))
	for _, r := range roots {
		out = append(out, *byRoot[r])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Similarity > out[j].Similarity })
	return out
}

// MemoryFactUsageTotals 是生效事实的用量合计。
type MemoryFactUsageTotals struct {
	Recalled  int64
	Injected  int64
	Cited     int64
	Used      int32 // 被注入过至少一次
	NeverUsed int32
}

// MemoryWriteLogRow 是 memory_action_log 的一行（只取记忆页用得到的列）。
type MemoryWriteLogRow struct {
	CreatedAt string
	Action    string
	Reason    string
	TargetID  string // 写入管线里是来源情景 id
}

// MemoryWriteLogEntry 是解析后的一次写入决定。
type MemoryWriteLogEntry struct {
	Ts           string
	Action       string // add | merge | pending | drop | noop | other
	Reason       string // 原因码：kind_whitelist / slot_supersede / adjudicated_update …
	TargetFactID string // 合并进 / 想改的那条记忆
	FactKind     string
	Statement    string
	EpisodeID    string
}

// ParseMemoryWriteLog 把审计行解析成界面用的字段。审计原因的写法见
// FactWritePipeline.audit：「<前缀> kind=<类型> stmt=<内容>」，前缀可能是
// 「target=<id>」（合并）、「verdict=UPDATE target=<id> origin=<来源>」（搁置）
// 或原因码（如 kind_whitelist，没记）。
func ParseMemoryWriteLog(row MemoryWriteLogRow) MemoryWriteLogEntry {
	out := MemoryWriteLogEntry{Ts: row.CreatedAt, EpisodeID: strings.TrimSpace(row.TargetID)}
	switch strings.TrimPrefix(strings.TrimSpace(row.Action), "fact_write.") {
	case "add":
		out.Action = "add"
	case "merge":
		out.Action = "merge"
	case "pending":
		out.Action = "pending"
	case "drop":
		out.Action = "drop"
	case "noop":
		out.Action = "noop"
	default:
		out.Action = "other"
	}
	reason := strings.TrimSpace(row.Reason)
	if i := strings.Index(reason, "stmt="); i >= 0 {
		out.Statement = strings.TrimSpace(reason[i+len("stmt="):])
		reason = strings.TrimSpace(reason[:i])
	}
	if i := strings.Index(reason, "kind="); i >= 0 {
		rest := reason[i+len("kind="):]
		if j := strings.IndexByte(rest, ' '); j >= 0 {
			rest = rest[:j]
		}
		out.FactKind = strings.TrimSpace(rest)
		reason = strings.TrimSpace(reason[:i])
	}
	var codes []string
	for _, tok := range strings.Fields(reason) {
		switch {
		case strings.HasPrefix(tok, "target="):
			out.TargetFactID = strings.TrimPrefix(tok, "target=")
		case strings.HasPrefix(tok, "origin="):
			codes = append(codes, strings.TrimPrefix(tok, "origin="))
		case strings.HasPrefix(tok, "verdict="):
			// 搁置的裁决（UPDATE/DELETE）界面不单列
		default:
			codes = append(codes, tok)
		}
	}
	out.Reason = strings.Join(codes, " ")
	return out
}

// MemoryTodayStart 返回记忆时区（MemoryLocation）里今天零点对应的 UTC 时间。
// 记忆页的「今天新增」一律按它算，和记忆里写的日期一致。
func MemoryTodayStart(now time.Time) time.Time {
	return todayStartIn(now, MemoryLocation())
}

func todayStartIn(now time.Time, loc *time.Location) time.Time {
	local := now.In(loc)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc).UTC()
}

// MemoryFactPendingSource 从搁置记录的写入快照里取出提议的来源与类型。
func MemoryFactPendingSource(rec MemoryFactPendingRecord) (sourceKind, factKind, sessionID, episodeID string) {
	dec, ok := unmarshalFactWriteDecisionSnapshot(rec.PayloadJSON)
	if !ok {
		return "", "", "", ""
	}
	c := dec.Candidate
	return strings.TrimSpace(c.SourceKind), strings.TrimSpace(c.FactKind),
		strings.TrimSpace(c.SourceSessionID), strings.TrimSpace(c.SourceEpisodeID)
}
