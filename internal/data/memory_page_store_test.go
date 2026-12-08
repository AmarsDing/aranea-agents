package data

import (
	"context"
	"os"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/pkg/loggateway"
)

// 记忆页只读存储（2026-12-08 P2）：画像卡、场景、写入流水归属、原话计数、用量合计。
func TestMemoryPageStore(t *testing.T) {
	if os.Getenv("ARANEA_TEST_PG_DSN") == "" {
		t.Skip("ARANEA_TEST_PG_DSN not set (run infra/Use-SharedTestPg.ps1 -Database aranea_test)")
	}
	d := newTestDataPG(t)
	ctx := context.Background()
	// 记忆链表（memory_facts / memory_episodes / memory_action_log …）不在 Ent 建表里：
	// 必须在本测试的临时 schema 里按生产 DDL 建好，否则写入会落到测试库的 public。
	if err := EnsureSessionMemorySchema(ctx, d.entClient, DialectPostgres, loggateway.NewNoop()); err != nil {
		t.Fatalf("ensure session memory schema: %v", err)
	}
	for _, f := range []string{
		"sql/migrations/20261126_memory_profile_cards.sql",
		"sql/migrations/20261347_memory_v2_scenes_entity_facts_and_visual_patches.sql",
		"sql/migrations/20261360_memory_evidence_chunks.sql",
	} {
		if err := executeSQLFileWithDialect(ctx, d.rawDB, f, DialectPostgres, loggateway.NewNoop()); err != nil {
			t.Fatalf("apply %s: %v", f, err)
		}
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := d.rawDB.ExecContext(ctx, d.Dialect().RenumberPlaceholders(q), args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	const agent = "agent___spirit__"
	now := time.Now().UTC()
	ts := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339Nano) }

	// 画像卡：同一 Agent 两个用户，新的在前；别的 Agent 不出现
	exec(`INSERT INTO memory_profile_cards (id, agent_id, user_id, content, fact_count, version, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?)`,
		"pc1", agent, "1", "- 身份：医疗公司总经理", 12, 24, ts(-time.Hour), ts(-time.Minute))
	exec(`INSERT INTO memory_profile_cards (id, agent_id, user_id, content, fact_count, version, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?)`,
		"pc2", agent, "2", "- 旧卡", 3, 2, ts(-48*time.Hour), ts(-47*time.Hour))
	exec(`INSERT INTO memory_profile_cards (id, agent_id, user_id, content, fact_count, version, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?)`,
		"pc3", "other", "1", "- 别人的", 1, 1, ts(-time.Hour), ts(-time.Hour))

	// 场景
	exec(`INSERT INTO memory_scenes (scene_id, scope_type, scope_id, user_id, agent_id, topic, domain, bullets_json, updated_at) VALUES (?,?,?,?,?,?,?,?,?)`,
		"sc1", "user", "1", "1", "agent___other_writer__", "user_preferences", "text",
		`[{"text":"偏好保存多个版本","source_fact_id":"f1","confidence":0.9,"recorded_at":"2026-12-08T02:50:00Z"}]`, ts(0))

	// 写入流水：一条靠元数据归属，一条靠来源情景归属，一条属于别的 Agent，一条不是写入管线
	exec(`INSERT INTO memory_episodes (id, session_id, agent_id, title, created_at, updated_at) VALUES (?,?,?,?,?,?)`,
		"ep-mine", "s1", agent, "3D Snake", ts(-time.Hour), ts(-time.Hour))
	exec(`INSERT INTO memory_episodes (id, session_id, agent_id, title, created_at, updated_at) VALUES (?,?,?,?,?,?)`,
		"ep-other", "s2", "other", "x", ts(-time.Hour), ts(-time.Hour))
	logRow := func(id, action, target, reason, meta, at string) {
		exec(`INSERT INTO memory_action_log (id, action, target_kind, target_id, reason, metadata_json, created_at) VALUES (?,?,?,?,?,?,?)`,
			id, action, "memory_fact", target, reason, meta, at)
	}
	logRow("l1", "fact_write.add", "", "kind=goal stmt=新的目标", `{"agent_id":"`+agent+`","session_id":"s1"}`, ts(-1*time.Minute))
	logRow("l2", "fact_write.drop", "ep-mine", "kind_whitelist kind=fact stmt=公司 139 人", `{}`, ts(-2*time.Minute))
	logRow("l3", "fact_write.add", "ep-other", "kind=goal stmt=别人的", `{}`, ts(-3*time.Minute))
	logRow("l4", "fact_write_pending.approved", "p1", "decision=approve", `{"agent_id":"`+agent+`"}`, ts(-4*time.Minute))
	// 下划线在 LIKE 里是通配符：形似的 Agent id 不能串进来
	logRow("l5", "fact_write.add", "", "kind=goal stmt=串号", `{"agent_id":"agentX__spirit__"}`, ts(-5*time.Minute))

	// 事实用量：生效的两条计入，归档和探活的不算
	fact := func(id, status, source string, recalled, injected, cited int) {
		exec(`INSERT INTO memory_facts (id, scope_type, scope_id, agent_id, statement, statement_normalized, fingerprint, status, source_kind,
			recalled_count, injected_count, cited_count, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			id, "user", "1", agent, id, id, id, status, source, recalled, injected, cited, ts(-time.Hour), ts(-time.Hour))
	}
	fact("f1", "active", "auto_memory", 82, 14, 0)
	fact("f2", "active", "episode", 3, 0, 0)
	fact("f3", "archived", "auto_memory", 50, 9, 1)
	fact("f4", "active", "memory_canary", 999, 999, 0)

	// 原话证据：今天两段、昨天一段（按 UTC 时间写，查询给今天的起点）
	ev := func(id, at string) {
		exec(`INSERT INTO memory_evidence_chunks (id, user_id, agent_id, session_id, message_id, role, turn_order, chunk_index, content, said_at, created_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?)`, id, "1", agent, "s1", id, "user", 1, 0, "原话", at, at)
	}
	ev("e1", ts(-time.Minute))
	ev("e2", ts(-2*time.Minute))
	ev("e3", ts(-30*time.Hour))

	store := NewMemoryPageStore(d)

	cards, err := store.ListProfileCardsByAgent(ctx, agent)
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 2 || cards[0].UserID != "1" || cards[0].Version != 24 || cards[0].FactCount != 12 {
		t.Fatalf("cards: %+v", cards)
	}

	scenes, err := store.ListScenesByUser(ctx, "1", 8)
	if err != nil {
		t.Fatal(err)
	}
	if len(scenes) != 1 || scenes[0].Topic != "user_preferences" || len(scenes[0].SummaryBullets) != 1 ||
		scenes[0].SummaryBullets[0].SourceFactID != "f1" {
		t.Fatalf("scenes: %+v", scenes)
	}

	logs, err := store.ListFactWriteLog(ctx, agent, 10)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range logs {
		got = append(got, r.Action)
	}
	if len(logs) != 2 || logs[0].Action != "fact_write.add" || logs[1].Action != "fact_write.drop" {
		t.Fatalf("write log should be [add(meta), drop(episode)], got %v", got)
	}
	if e := biz.ParseMemoryWriteLog(logs[1]); e.Reason != "kind_whitelist" || e.EpisodeID != "ep-mine" {
		t.Fatalf("parsed drop: %+v", e)
	}

	total, today, err := store.CountEvidence(ctx, agent, now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if total != 3 || today != 2 {
		t.Fatalf("evidence total=%d today=%d, want 3/2", total, today)
	}

	u, err := store.SumFactUsage(ctx, agent)
	if err != nil {
		t.Fatal(err)
	}
	if u.Recalled != 85 || u.Injected != 14 || u.Cited != 0 || u.Used != 1 || u.NeverUsed != 1 {
		t.Fatalf("usage %+v", u)
	}

	// B6：出处原话带前后各一条消息
	evMsg := func(id, msg string, turn int, role, content string) {
		exec(`INSERT INTO memory_evidence_chunks (id, user_id, agent_id, session_id, message_id, role, turn_order, chunk_index, content, said_at, created_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?)`, id, "1", agent, "s9", msg, role, turn, 0, content, ts(0), ts(0))
	}
	evMsg("c1", "m1", 1000, "user", "第一句")
	evMsg("c2", "m2", 2000, "assistant", "第二句")
	evMsg("c3", "m3", 3000, "user", "我是医疗公司的总经理")
	evMsg("c4", "m4", 4000, "assistant", "好的")
	evMsg("c5", "m5", 5000, "user", "最后一句")
	around, err := store.ListEvidenceAround(ctx, "s9", "m3", 1)
	if err != nil {
		t.Fatal(err)
	}
	var msgs []string
	for _, c := range around {
		msgs = append(msgs, c.MessageID)
	}
	if len(around) != 3 || around[0].MessageID != "m2" || around[1].MessageID != "m3" || around[2].MessageID != "m4" {
		t.Fatalf("evidence around m3: %v", msgs)
	}
	if missing, _ := store.ListEvidenceAround(ctx, "s9", "nope", 1); len(missing) != 0 {
		t.Fatalf("unknown message should give nothing, got %d", len(missing))
	}

	// B7：测试 schema 里没有 vector_embeddings 时退回「说法完全相同」
	fact("d1", "active", "auto_memory", 0, 0, 0)
	exec(`UPDATE memory_facts SET statement_normalized = 'same thing' WHERE id IN ('f1', 'd1')`)
	pairs, semantic, err := store.ListDuplicatePairs(ctx, agent, 0.87)
	if err != nil {
		t.Fatal(err)
	}
	if semantic {
		t.Skip("vector_embeddings is visible from the test schema; exact fallback not exercised")
	}
	if len(pairs) != 1 || !((pairs[0].A == "d1" && pairs[0].B == "f1") || (pairs[0].A == "f1" && pairs[0].B == "d1")) {
		t.Fatalf("exact duplicate pairs: %+v", pairs)
	}
}
