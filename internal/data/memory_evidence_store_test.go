package data

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/pkg/loggateway"
)

func newEvidenceTestData(t *testing.T) *Data {
	t.Helper()
	if os.Getenv("ARANEA_TEST_PG_DSN") == "" {
		t.Skip("ARANEA_TEST_PG_DSN not set (run infra/Use-SharedTestPg.ps1 -Database aranea_test)")
	}
	d := newTestDataPG(t)
	ctx := context.Background()
	if err := executeSQLFileWithDialect(ctx, d.rawDB, "sql/migrations/20261360_memory_evidence_chunks.sql", DialectPostgres, loggateway.NewNoop()); err != nil {
		t.Fatalf("apply evidence migration: %v", err)
	}
	// bigram_text() for the CJK lane (production applies it at 20261292).
	_ = executeSQLFileWithDialect(ctx, d.rawDB, "sql/migrations/20261292_memory_facts_cjk_bigram_fts.sql", DialectPostgres, loggateway.NewNoop())
	// The trigram/FTS indexes are optional (pg_trgm may be unavailable to the
	// test role); recall must work without them.
	_ = executeSQLFileWithDialect(ctx, d.rawDB, "sql/migrations/20261361_memory_evidence_text_index.sql", DialectPostgres, loggateway.NewNoop())
	return d
}

func seedEvidence(t *testing.T, store biz.EvidenceStore, session string, turns ...[2]string) {
	t.Helper()
	var chunks []biz.EvidenceChunk
	for i, tr := range turns {
		chunks = append(chunks, biz.EvidenceChunk{
			ID:        biz.EvidenceChunkID(session, session+"-m"+string(rune('a'+i)), 0),
			UserID:    "u1",
			AgentID:   "ag1",
			SessionID: session,
			MessageID: session + "-m" + string(rune('a'+i)),
			Role:      tr[0],
			TurnOrder: (i + 1) * 1000,
			Content:   tr[1],
			SaidAt:    "2026-12-01T06:30:00Z",
		})
	}
	if err := store.UpsertEvidence(context.Background(), chunks, nil); err != nil {
		t.Fatal(err)
	}
}

func TestMemoryEvidenceStore_RecallNeighborsAndIsolation(t *testing.T) {
	d := newEvidenceTestData(t)
	store := NewMemoryEvidenceStore(d)
	ctx := context.Background()

	seedEvidence(t, store, "s-old",
		[2]string{"user", "What budget should the Hermes migration get?"},
		[2]string{"assistant", "I suggest a budget of 2 million for the Hermes migration."},
		[2]string{"user", "Approved, go with that."},
	)
	seedEvidence(t, store, "s-live", [2]string{"user", "Hermes migration budget again please"})
	// Another user's chunk with the same words must never surface.
	other := biz.EvidenceChunk{ID: "ev-other", UserID: "u2", AgentID: "ag1", SessionID: "s-x", MessageID: "x1", Role: "user", Content: "Hermes migration budget is secret", TurnOrder: 1000}
	if err := store.UpsertEvidence(ctx, []biz.EvidenceChunk{other}, nil); err != nil {
		t.Fatal(err)
	}

	hits, err := store.RecallEvidence(ctx, biz.EvidenceQuery{
		UserID: "u1", AgentID: "ag1", ExcludeSessionID: "s-live",
		Query: "Hermes migration budget", Limit: 2, NeighborRadius: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 {
		t.Fatal("expected evidence hits")
	}
	var matched, neighbors int
	for _, h := range hits {
		if h.SessionID == "s-live" {
			t.Fatalf("live session must be excluded: %+v", h)
		}
		if h.UserID != "u1" {
			t.Fatalf("other user's evidence leaked: %+v", h)
		}
		if h.Neighbor {
			neighbors++
		} else {
			matched++
		}
	}
	if matched == 0 || neighbors == 0 {
		t.Fatalf("want matched hits plus adjacent turns, got matched=%d neighbors=%d: %+v", matched, neighbors, hits)
	}

	// Re-upsert is idempotent.
	ids := []string{biz.EvidenceChunkID("s-old", "s-old-ma", 0)}
	existing, err := store.ExistingEvidenceIDs(ctx, ids)
	if err != nil || !existing[ids[0]] {
		t.Fatalf("existing ids lookup failed: %v %v", existing, err)
	}

	// A soft-deleted session disappears from recall even before the hard delete.
	if _, err := d.rawDB.ExecContext(ctx, `INSERT INTO sessions (id, title, deleted_at, created_at, updated_at) VALUES ('s-old', 't', '2026-12-07T00:00:00Z', '', '')`); err != nil {
		t.Skipf("cannot seed sessions row with minimal columns: %v", err)
	}
	hits, err = store.RecallEvidence(ctx, biz.EvidenceQuery{UserID: "u1", AgentID: "ag1", Query: "Hermes migration budget", Limit: 5, NeighborRadius: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hits {
		if h.SessionID == "s-old" {
			t.Fatalf("deleted session evidence must be hidden: %+v", h)
		}
	}
	if err := store.DeleteEvidenceBySession(ctx, "s-old"); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := d.rawDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM memory_evidence_chunks WHERE session_id = 's-old'`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("hard delete left %d rows (%v)", left, err)
	}
}

func TestMemoryEvidenceStore_ChineseTrigramLane(t *testing.T) {
	d := newEvidenceTestData(t)
	var ok bool
	if err := d.rawDB.QueryRowContext(context.Background(), `SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_trgm')`).Scan(&ok); err != nil || !ok {
		t.Skip("pg_trgm not installed for the test role")
	}
	store := NewMemoryEvidenceStore(d)
	seedEvidence(t, store, "s-cn",
		[2]string{"user", "我们把赫尔墨斯迁移的预算定成两百万"},
		[2]string{"assistant", "好的，已经记下预算两百万"},
	)
	hits, err := store.RecallEvidence(context.Background(), biz.EvidenceQuery{UserID: "u1", AgentID: "ag1", Query: "迁移预算", Limit: 3})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, h := range hits {
		if strings.Contains(h.Content, "两百万") {
			found = true
		}
	}
	if !found {
		t.Fatalf("Chinese query must match via the trigram lane, got %+v", hits)
	}
}

func TestEvidencePurgedWithUserDeletes(t *testing.T) {
	d := newEvidenceTestData(t)
	ctx := context.Background()
	store := NewMemoryEvidenceStore(d)
	chunk := func(id, agent, session, msg, text string) biz.EvidenceChunk {
		return biz.EvidenceChunk{ID: id, UserID: "u1", AgentID: agent, SessionID: session, MessageID: msg, Role: "user", Content: text, TurnOrder: 1000}
	}
	reply := func(id, session, msg, text string, turn int) biz.EvidenceChunk {
		return biz.EvidenceChunk{ID: id, UserID: "u1", AgentID: "ag1", SessionID: session, MessageID: msg, Role: "assistant", Content: text, TurnOrder: turn}
	}
	coffee := chunk("ev-b", "ag1", "s1", "m2", "我喜欢喝拿铁")
	coffee.TurnOrder = 2000
	if err := store.UpsertEvidence(ctx, []biz.EvidenceChunk{
		chunk("ev-a", "ag1", "s1", "m1", "我的社保号先别记"),
		chunk("ev-a-media", "ag1", "s1", "m1#media0", "[图片 #x] 社保卡照片"),
		reply("ev-a-reply", "s1", "m1r", "好的，社保号我先不记", 1000),
		coffee,
		reply("ev-b-reply", "s1", "m2r", "好的，记住了你喜欢拿铁", 2000),
		chunk("ev-c", "ag2", "s9", "m9", "另一个助手里的话"),
	}, nil); err != nil {
		t.Fatal(err)
	}
	w := NewL3FactWriterAdapter(d, nil)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := w.UpsertFactRow(ctx, biz.FactUpsert{
		ID: "f-ssn", ScopeType: "agent", ScopeID: "ag1", UserID: "u1", AgentID: "ag1", Statement: "用户提到了社保号",
		Fingerprint: "f-ssn", FactKind: "profile", Confidence: 0.9, Status: "active", CreatedAt: now, UpdatedAt: now,
		SourceKind: "auto_memory", SourceSessionID: "s1", SourceMessageID: "m1",
	}); err != nil {
		t.Fatal(err)
	}
	count := func(where string) int {
		var n int
		if err := d.rawDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM memory_evidence_chunks WHERE `+where).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if err := w.DeleteFactRow(ctx, "f-ssn"); err != nil {
		t.Fatal(err)
	}
	if n := count(`message_id IN ('m1','m1#media0','m1r')`); n != 0 {
		t.Fatalf("deleting a fact must remove its source message and the same-turn reply, %d left", n)
	}
	if n := count(`id IN ('ev-b','ev-b-reply')`); n != 2 {
		t.Fatal("other turns' evidence must stay")
	}
	// Archive is the memory center's "forget" and purges the same way.
	if _, err := w.UpsertFactRow(ctx, biz.FactUpsert{
		ID: "f-coffee", ScopeType: "agent", ScopeID: "ag1", UserID: "u1", AgentID: "ag1", Statement: "用户喜欢喝拿铁",
		Fingerprint: "f-coffee", FactKind: "preference", Confidence: 0.9, Status: "active", CreatedAt: now, UpdatedAt: now,
		SourceKind: "auto_memory", SourceSessionID: "s1", SourceMessageID: "m2",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := newL3FactRepo(d, nil).ReviewFactRow(ctx, biz.FactReview{FactID: "f-coffee", Action: biz.FactReviewArchive}); err != nil {
		t.Fatal(err)
	}
	if n := count(`id IN ('ev-b','ev-b-reply')`); n != 0 {
		t.Fatalf("forgetting (archive) a fact must remove its source turn's evidence, %d left", n)
	}
	if _, err := w.ClearFactsByScope(ctx, "agent", "ag1", "u1"); err != nil {
		t.Fatal(err)
	}
	if n := count(`agent_id = 'ag1'`); n != 0 {
		t.Fatalf("clearing an agent's memories must clear its evidence, %d left", n)
	}
	if n := count(`agent_id = 'ag2'`); n != 1 {
		t.Fatal("another agent's evidence must stay")
	}
}
