//go:build pgvector

package vector

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"aranea-agents/internal/data/testhelper"
	"aranea-agents/pkg/loggateway"
)

func showSetting(t *testing.T, ctx context.Context, tx *sql.Tx, name string) string {
	t.Helper()
	var v string
	if err := tx.QueryRowContext(ctx, "SHOW "+name).Scan(&v); err != nil {
		t.Fatalf("SHOW %s: %v", name, err)
	}
	return v
}

// loadPgvector 让当前连接加载 pgvector（hnsw.* 参数在库加载后才做取值校验）。
func loadPgvector(t *testing.T, ctx context.Context, tx *sql.Tx) {
	t.Helper()
	if _, err := tx.ExecContext(ctx, `SELECT '[1,2,3]'::vector`); err != nil {
		t.Fatalf("load pgvector: %v", err)
	}
}

// 参数只在本事务内生效，提交后连接回到默认值（不污染连接池）。
func TestApplyHNSWSearchSettings_LocalToTransaction(t *testing.T) {
	_, db := testhelper.SetupTestPG(t)
	db.SetMaxOpenConns(1) // 两个事务落在同一条连接上，才能验证 SET LOCAL 不外溢
	ctx := context.Background()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	loadPgvector(t, ctx, tx)
	if err := ApplyHNSWSearchSettings(ctx, tx, 77, IterativeScanRelaxed); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if got := showSetting(t, ctx, tx, "hnsw.ef_search"); got != "77" {
		t.Fatalf("ef_search=%s, want 77", got)
	}
	if got := showSetting(t, ctx, tx, "hnsw.iterative_scan"); got != IterativeScanRelaxed {
		t.Fatalf("iterative_scan=%s, want relaxed_order", got)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	tx2, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx2.Rollback() }()
	if got := showSetting(t, ctx, tx2, "hnsw.iterative_scan"); got != IterativeScanOff {
		t.Fatalf("iterative_scan after commit=%s, want off (SET LOCAL must not leak)", got)
	}
}

// 模拟老版本 pgvector：迭代扫描那一步报错时回到保存点，事务照常可用，
// 已设的 ef_search 保留。
func TestApplyHNSWSearchSettings_IterativeFailureKeepsTxUsable(t *testing.T) {
	_, db := testhelper.SetupTestPG(t)
	ctx := context.Background()
	orig := iterativeScanParam
	iterativeScanParam = "hnsw.ef_search" // ef_search 不接受 relaxed_order，必然报错
	t.Cleanup(func() { iterativeScanParam = orig })

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	loadPgvector(t, ctx, tx)
	err = ApplyHNSWSearchSettings(ctx, tx, 55, IterativeScanRelaxed)
	if !errors.Is(err, ErrIterativeScanUnavailable) {
		t.Fatalf("err=%v, want ErrIterativeScanUnavailable", err)
	}
	if got := showSetting(t, ctx, tx, "hnsw.ef_search"); got != "55" {
		t.Fatalf("ef_search=%s, want 55 (set before the savepoint)", got)
	}
	var one int
	if err := tx.QueryRowContext(ctx, "SELECT 1").Scan(&one); err != nil || one != 1 {
		t.Fatalf("tx unusable after iterative failure: %v", err)
	}
}

// 过滤条件只命中 1% 的行时：不开迭代扫描，HNSW 先取 ef_search 个近邻再过滤，
// 结果凑不满 topK；开了以后能凑满。这是知识库按集合/路径过滤、记忆按用户
// 过滤时的真实情形。
func TestApplyHNSWSearchSettings_IterativeScanFillsFilteredTopK(t *testing.T) {
	_, db := testhelper.SetupTestPG(t)
	ctx := context.Background()
	for _, stmt := range []string{
		`CREATE TABLE hnsw_filter_probe (id int PRIMARY KEY, category text NOT NULL, embedding vector(3) NOT NULL)`,
		`SELECT setseed(0.42)`,
		`INSERT INTO hnsw_filter_probe
		   SELECT g, CASE WHEN g % 100 = 0 THEN 'rare' ELSE 'common' END,
		          ARRAY[random(), random(), random()]::vector
		   FROM generate_series(1, 3000) g`,
		`CREATE INDEX hnsw_filter_probe_idx ON hnsw_filter_probe USING hnsw (embedding vector_cosine_ops)`,
		`ANALYZE hnsw_filter_probe`,
	} {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	const topK = 10
	count := func(mode string) int {
		t.Helper()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback() }()
		if _, err := tx.ExecContext(ctx, `SET LOCAL enable_seqscan = off`); err != nil {
			t.Fatal(err)
		}
		if err := ApplyHNSWSearchSettings(ctx, tx, 10, mode); err != nil {
			t.Fatalf("apply %s: %v", mode, err)
		}
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM (
			SELECT id FROM hnsw_filter_probe
			WHERE category = 'rare'
			ORDER BY embedding <=> '[0.5,0.5,0.5]'::vector
			LIMIT $1) s`, topK).Scan(&n); err != nil {
			t.Fatalf("query %s: %v", mode, err)
		}
		return n
	}
	off := count(IterativeScanOff)
	relaxed := count(IterativeScanRelaxed)
	t.Logf("filtered top-%d rows: iterative off=%d, relaxed_order=%d", topK, off, relaxed)
	if off >= topK {
		t.Fatalf("without iterative scan got %d rows; the probe no longer reproduces over-filtering", off)
	}
	if relaxed != topK {
		t.Fatalf("with relaxed_order got %d rows, want %d", relaxed, topK)
	}
}

// SearchFiltered 走迭代扫描后结果仍按分数降序。
func TestPgVectorStore_SearchFilteredSortedUnderIterativeScan(t *testing.T) {
	_, db := testhelper.SetupTestPG(t)
	ctx := context.Background()
	t.Setenv(EnvHNSWIterativeScan, IterativeScanRelaxed)
	vs, err := NewPgVectorStore(db, "vector_embeddings", 3, loggateway.NewNoop())
	if err != nil {
		t.Fatal(err)
	}
	s := vs.(*PgVectorStore)
	for i, emb := range [][]float64{{1, 0, 0}, {0.9, 0.2, 0}, {0.5, 0.5, 0}, {0, 1, 0}, {0.7, 0.1, 0.2}} {
		if err := s.Upsert(ctx, string(rune('a'+i)), emb, map[string]string{"user_id": "u"}); err != nil {
			t.Fatal(err)
		}
	}
	hits, err := s.SearchFiltered(ctx, []float64{1, 0, 0}, 5, 0, map[string]string{"user_id": "u"})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 5 {
		t.Fatalf("hits=%d, want 5", len(hits))
	}
	for i := 1; i < len(hits); i++ {
		if hits[i].Score > hits[i-1].Score {
			t.Fatalf("hits not sorted by score: %v", hits)
		}
	}
}
