package vector

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"aranea-agents/pkg/loggateway"
)

// HNSW 会话参数（pgvector）。
//
// hnsw.ef_search 决定一次近邻查找先拿多少个候选（默认 40）。查询带过滤条件
// （集合、路径前缀、可见性、用户、最低分）时，过滤发生在拿到候选之后：候选里
// 符合条件的不够 topK，结果就会变少甚至为空（「过滤后凑不满」）。
// hnsw.iterative_scan（pgvector >= 0.8）让索引在这种情况下继续往下扫，直到凑够
// 或扫满 hnsw.max_scan_tuples（默认 20000）。
const (
	// EnvHNSWIterativeScan 覆盖迭代扫描模式：off | relaxed_order | strict_order。
	EnvHNSWIterativeScan = "KRATOS_KNOWLEDGE_HNSW_ITERATIVE_SCAN"

	IterativeScanOff     = "off"
	IterativeScanRelaxed = "relaxed_order"
	IterativeScanStrict  = "strict_order"

	// hnswIterativeSavepoint 迭代扫描参数单独放进保存点：老版本 pgvector 没有该
	// 参数时只回滚这一步，事务和已设的 ef_search 照常可用。
	hnswIterativeSavepoint = "aranea_hnsw_iterative_scan"
)

// iterativeScanParam 迭代扫描参数名；测试换成会报错的写法来模拟老版本 pgvector。
var iterativeScanParam = "hnsw.iterative_scan"

// ErrIterativeScanUnavailable 表示数据库不认 hnsw.iterative_scan（pgvector < 0.8）。
// 事务仍可用，查询照常执行，只是没有迭代扫描。
var ErrIterativeScanUnavailable = errors.New("hnsw.iterative_scan unavailable")

// HNSWIterativeScanMode 读取 EnvHNSWIterativeScan。缺省与无法识别的值都按
// relaxed_order：结果可能与严格距离序有细微出入，调用方须在外层按分数重排。
func HNSWIterativeScanMode() string {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(EnvHNSWIterativeScan))) {
	case IterativeScanOff, "false", "0", "none":
		return IterativeScanOff
	case IterativeScanStrict:
		return IterativeScanStrict
	default:
		return IterativeScanRelaxed
	}
}

// hnswSettingsSQL 拼出一次往返要执行的语句（lib/pq 无参 Exec 走简单查询协议，
// 允许多条语句）。iterative 只接受三个常量值，efSearch 是整数，没有注入面。
func hnswSettingsSQL(efSearch int, iterative string) string {
	var parts []string
	if efSearch > 0 {
		parts = append(parts, "SET LOCAL hnsw.ef_search = "+strconv.Itoa(efSearch))
	}
	switch iterative {
	case IterativeScanRelaxed, IterativeScanStrict:
		parts = append(parts,
			"SAVEPOINT "+hnswIterativeSavepoint,
			"SET LOCAL "+iterativeScanParam+" = "+iterative,
			"RELEASE SAVEPOINT "+hnswIterativeSavepoint)
	}
	return strings.Join(parts, "; ")
}

// ApplyHNSWSearchSettings 在事务内为本次向量查询设置 HNSW 参数（SET LOCAL，
// 事务结束即失效，不污染连接池里的连接）。efSearch<=0 不设 ef_search；
// iterative 为 off 或空不设迭代扫描。
//
// 返回 ErrIterativeScanUnavailable（已回滚到保存点）时事务可继续用；返回其他
// 错误时事务可能已处于失败状态，与此前单独设 ef_search 失败的语义相同。
func ApplyHNSWSearchSettings(ctx context.Context, tx *sql.Tx, efSearch int, iterative string) error {
	stmt := hnswSettingsSQL(efSearch, iterative)
	if stmt == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, stmt)
	if err == nil {
		return nil
	}
	if iterative != IterativeScanRelaxed && iterative != IterativeScanStrict {
		return err
	}
	// 保存点存在说明 ef_search 已生效、只是迭代扫描失败：回到保存点即可继续。
	if _, rbErr := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+hnswIterativeSavepoint); rbErr != nil {
		return errors.Join(err, rbErr)
	}
	return fmt.Errorf("%w: %v", ErrIterativeScanUnavailable, err)
}

// queryWithHNSWSettings 在短事务里套上 HNSW 参数执行一条向量查询，scan 在事务
// 内消费结果。参数设置失败只记告警、不影响查询（与知识库检索同口径）。
func queryWithHNSWSettings(ctx context.Context, db *sql.DB, lg loggateway.Logger, query string, args []any, scan func(*sql.Rows) error) error {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := ApplyHNSWSearchSettings(ctx, tx, 0, HNSWIterativeScanMode()); err != nil && lg != nil {
		lg.Warn("vector hnsw iterative scan unavailable; filtered search may return fewer rows",
			loggateway.StepID("data.vector.hnsw_settings"), loggateway.Err(err))
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if err := scan(rows); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	return tx.Commit()
}
