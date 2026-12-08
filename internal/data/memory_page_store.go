package data

import (
	"context"
	"strings"
	"time"

	"aranea-agents/internal/biz"
)

// memoryPageStore 实现 biz.MemoryPageReader：记忆页（/memory）的只读聚合查询。
// 全部是原生 SQL 只读查询，不写任何表。设计见
// docs/aranea-agents/design/2026-12-07-记忆页重设计方案.md §5。
type memoryPageStore struct {
	data *Data
}

var _ biz.MemoryPageReader = (*memoryPageStore)(nil)

// NewMemoryPageStore 创建记忆页只读存储；data 为 nil 时返回 nil。
func NewMemoryPageStore(d *Data) biz.MemoryPageReader {
	if d == nil {
		return nil
	}
	return &memoryPageStore{data: d}
}

func (s *memoryPageStore) ready() bool {
	return s != nil && s.data != nil && s.data.RWDB() != nil
}

func (s *memoryPageStore) ListProfileCardsByAgent(ctx context.Context, agentID string) ([]biz.ProfileCard, error) {
	agentID = strings.TrimSpace(agentID)
	if !s.ready() || agentID == "" {
		return nil, nil
	}
	rows, err := s.data.RWDB().ReadDB(ctx).QueryContext(ctx, s.data.Dialect().RenumberPlaceholders(`
		SELECT user_id, content, fact_count, version, updated_at
		FROM memory_profile_cards
		WHERE agent_id = ?
		ORDER BY updated_at DESC`), agentID)
	if err != nil {
		return nil, entErrToBizErr(err, "MEMORY_PAGE")
	}
	defer rows.Close()
	var out []biz.ProfileCard
	for rows.Next() {
		c := biz.ProfileCard{AgentID: agentID}
		if err := rows.Scan(&c.UserID, &c.Content, &c.FactCount, &c.Version, &c.UpdatedAt); err != nil {
			return nil, entErrToBizErr(err, "MEMORY_PAGE")
		}
		out = append(out, c)
	}
	return out, entErrToBizErr(rows.Err(), "MEMORY_PAGE")
}

func (s *memoryPageStore) ListScenesByUser(ctx context.Context, userID string, limit int) ([]biz.MemoryScene, error) {
	userID = strings.TrimSpace(userID)
	if !s.ready() || userID == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 64 {
		limit = 16
	}
	rows, err := s.data.RWDB().ReadDB(ctx).QueryContext(ctx, s.data.Dialect().RenumberPlaceholders(`
		SELECT scene_id, topic, domain, bullets_json, entity_ids_json, source_fact_ids_json, source_episode_ids_json, updated_at
		FROM memory_scenes
		WHERE scope_type = 'user' AND scope_id = ?
		ORDER BY updated_at DESC
		LIMIT ?`), userID, limit)
	if err != nil {
		return nil, entErrToBizErr(err, "MEMORY_PAGE")
	}
	defer rows.Close()
	var out []biz.MemoryScene
	for rows.Next() {
		sc, serr := scanMemorySceneRow(rows)
		if serr != nil {
			return nil, entErrToBizErr(serr, "MEMORY_PAGE")
		}
		out = append(out, sc)
	}
	return out, entErrToBizErr(rows.Err(), "MEMORY_PAGE")
}

// likeEscape 转义 LIKE 通配符（Agent id 里常有下划线）。
func likeEscape(v string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(v)
}

func (s *memoryPageStore) ListFactWriteLog(ctx context.Context, agentID string, limit int) ([]biz.MemoryWriteLogRow, error) {
	agentID = strings.TrimSpace(agentID)
	if !s.ready() || agentID == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 60
	}
	if limit > 200 {
		limit = 200
	}
	// 新记录：审计元数据带 agent_id；旧记录：target_id 是来源情景，按情景的 agent 归属。
	metaLike := `%"agent_id":"` + likeEscape(agentID) + `"%`
	rows, err := s.data.RWDB().ReadDB(ctx).QueryContext(ctx, s.data.Dialect().RenumberPlaceholders(`
		SELECT a.created_at, a.action, a.reason, a.target_id
		FROM memory_action_log a
		WHERE a.target_kind = 'memory_fact'
		  AND a.action LIKE 'fact\_write.%' ESCAPE '\'
		  AND (a.metadata_json LIKE ? ESCAPE '\'
		       OR (a.target_id <> '' AND a.target_id IN (SELECT e.id FROM memory_episodes e WHERE e.agent_id = ?)))
		ORDER BY a.created_at DESC
		LIMIT ?`), metaLike, agentID, limit)
	if err != nil {
		return nil, entErrToBizErr(err, "MEMORY_PAGE")
	}
	defer rows.Close()
	var out []biz.MemoryWriteLogRow
	for rows.Next() {
		var r biz.MemoryWriteLogRow
		if err := rows.Scan(&r.CreatedAt, &r.Action, &r.Reason, &r.TargetID); err != nil {
			return nil, entErrToBizErr(err, "MEMORY_PAGE")
		}
		out = append(out, r)
	}
	return out, entErrToBizErr(rows.Err(), "MEMORY_PAGE")
}

func (s *memoryPageStore) CountEvidence(ctx context.Context, agentID string, todayStart time.Time) (int32, int32, error) {
	agentID = strings.TrimSpace(agentID)
	if !s.ready() || agentID == "" {
		return 0, 0, nil
	}
	var total, today int32
	err := queryRowScan(ctx, s.data.RWDB().ReadDB(ctx), s.data.Dialect().RenumberPlaceholders(`
		SELECT COUNT(*), COALESCE(SUM(CASE WHEN created_at >= ? THEN 1 ELSE 0 END), 0)
		FROM memory_evidence_chunks
		WHERE agent_id = ?`), []any{todayStart.UTC().Format(time.RFC3339Nano), agentID}, &total, &today)
	if err != nil && s.data.Dialect().UndefinedObjectErr(err) {
		// 原话证据层（迁移 20261360）没跑过的库：当作没有
		return 0, 0, nil
	}
	return total, today, entErrToBizErr(err, "MEMORY_PAGE")
}

func (s *memoryPageStore) ListEvidenceAround(ctx context.Context, sessionID, messageID string, radius int) ([]biz.EvidenceChunk, error) {
	sessionID, messageID = strings.TrimSpace(sessionID), strings.TrimSpace(messageID)
	if !s.ready() || sessionID == "" || messageID == "" {
		return nil, nil
	}
	if radius < 0 {
		radius = 0
	}
	if radius > 3 {
		radius = 3
	}
	// 会话里的原话按消息顺序排好，取出处那条消息前后各 radius 条。
	rows, err := s.data.RWDB().ReadDB(ctx).QueryContext(ctx, s.data.Dialect().RenumberPlaceholders(
		evidenceSelect+` WHERE session_id = ? AND `+evidenceLiveSessionClause+` ORDER BY turn_order, chunk_index LIMIT 2000`), sessionID)
	if err != nil {
		if s.data.Dialect().UndefinedObjectErr(err) {
			return nil, nil
		}
		return nil, entErrToBizErr(err, "MEMORY_PAGE")
	}
	defer rows.Close()
	chunks, err := scanEvidenceRows(rows)
	if err != nil {
		return nil, entErrToBizErr(err, "MEMORY_PAGE")
	}
	var msgOrder []string
	seen := map[string]bool{}
	for _, c := range chunks {
		if !seen[c.MessageID] {
			seen[c.MessageID] = true
			msgOrder = append(msgOrder, c.MessageID)
		}
	}
	at := -1
	for i, m := range msgOrder {
		if m == messageID {
			at = i
			break
		}
	}
	if at < 0 {
		return nil, nil
	}
	keep := map[string]bool{}
	for i := at - radius; i <= at+radius; i++ {
		if i >= 0 && i < len(msgOrder) {
			keep[msgOrder[i]] = true
		}
	}
	var out []biz.EvidenceChunk
	for _, c := range chunks {
		if keep[c.MessageID] {
			out = append(out, c)
		}
	}
	return out, nil
}

func (s *memoryPageStore) ListDuplicatePairs(ctx context.Context, agentID string, minSimilarity float64) ([]biz.MemoryDuplicatePair, bool, error) {
	agentID = strings.TrimSpace(agentID)
	if !s.ready() || agentID == "" {
		return nil, false, nil
	}
	if minSimilarity <= 0 || minSimilarity >= 1 {
		minSimilarity = 0.87
	}
	live := func(t string) string {
		return t + ".status = 'active' AND " + t + ".deleted_at = '' AND " + t + ".source_kind <> 'memory_canary'"
	}
	// 语义：事实向量存在 vector_embeddings（id = 事实 id）；余弦距离 = 1 - 相似度。
	semanticSQL := `
		SELECT a.id, b.id, 1 - (va.embedding <=> vb.embedding)
		FROM memory_facts a
		JOIN vector_embeddings va ON va.id = a.id
		JOIN memory_facts b ON b.agent_id = a.agent_id AND b.id > a.id
		JOIN vector_embeddings vb ON vb.id = b.id
		WHERE a.agent_id = ? AND ` + live("a") + ` AND ` + live("b") + `
		  AND (va.embedding <=> vb.embedding) <= ?
		ORDER BY 3 DESC
		LIMIT 200`
	if pairs, err := s.scanPairs(ctx, semanticSQL, agentID, 1-minSimilarity); err == nil {
		return pairs, true, nil
	} else if !s.data.Dialect().UndefinedObjectErr(err) && !strings.Contains(err.Error(), "operator does not exist") {
		return nil, false, entErrToBizErr(err, "MEMORY_PAGE")
	}
	// 向量不可用：只把规范化后完全相同的说法配对。
	exactSQL := `
		SELECT a.id, b.id, 1.0
		FROM memory_facts a
		JOIN memory_facts b ON b.agent_id = a.agent_id AND b.id > a.id AND b.statement_normalized = a.statement_normalized
		WHERE a.agent_id = ? AND ` + live("a") + ` AND ` + live("b") + ` AND ? >= 0
		LIMIT 200`
	pairs, err := s.scanPairs(ctx, exactSQL, agentID, 0)
	return pairs, false, err
}

func (s *memoryPageStore) scanPairs(ctx context.Context, q string, args ...any) ([]biz.MemoryDuplicatePair, error) {
	rows, err := s.data.RWDB().ReadDB(ctx).QueryContext(ctx, s.data.Dialect().RenumberPlaceholders(q), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []biz.MemoryDuplicatePair
	for rows.Next() {
		var p biz.MemoryDuplicatePair
		if err := rows.Scan(&p.A, &p.B, &p.Similarity); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *memoryPageStore) SumFactUsage(ctx context.Context, agentID string) (biz.MemoryFactUsageTotals, error) {
	var t biz.MemoryFactUsageTotals
	agentID = strings.TrimSpace(agentID)
	if !s.ready() || agentID == "" {
		return t, nil
	}
	var total int32
	err := queryRowScan(ctx, s.data.RWDB().ReadDB(ctx), s.data.Dialect().RenumberPlaceholders(`
		SELECT COALESCE(SUM(recalled_count), 0), COALESCE(SUM(injected_count), 0), COALESCE(SUM(cited_count), 0),
		       COALESCE(SUM(CASE WHEN injected_count > 0 THEN 1 ELSE 0 END), 0), COUNT(*)
		FROM memory_facts
		WHERE agent_id = ? AND status = 'active' AND deleted_at = '' AND source_kind <> 'memory_canary'`),
		[]any{agentID}, &t.Recalled, &t.Injected, &t.Cited, &t.Used, &total)
	if err != nil {
		return t, entErrToBizErr(err, "MEMORY_PAGE")
	}
	t.NeverUsed = total - t.Used
	return t, nil
}
