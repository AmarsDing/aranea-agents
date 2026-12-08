package data

import (
	"context"
	"database/sql"

	bizknowledge "aranea-agents/internal/biz/knowledge"
	"aranea-agents/pkg/loggateway"
)

// searchTokensBackfillPerBoot 每次启动最多回填的分块数：存量很大时分多次启动完成，
// 不把启动就绪卡住（单批 500 行约百毫秒，满额约十几秒）。
const searchTokensBackfillPerBoot = 50000

// BackfillKnowledgeSearchTokens A5 启动回填：为 search_tokens 列出现之前写入的分块补算
// 中文二元组 / 英文词元向量（与 insertChunksTx 写入口径同为 BuildSearchTokenString）。
// 新写入的分块在插入时已带上；本函数只处理存量 NULL 行。幂等分批，断点续跑。
func BackfillKnowledgeSearchTokens(ctx context.Context, db *sql.DB, batch int, lg loggateway.Logger) (int, error) {
	if db == nil {
		return 0, nil
	}
	if batch <= 0 {
		batch = 500
	}
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	total := 0
	for total < searchTokensBackfillPerBoot {
		rows, err := db.QueryContext(ctx,
			`SELECT id, content FROM knowledge_chunks WHERE search_tokens IS NULL ORDER BY id LIMIT $1`, batch)
		if err != nil {
			return total, err
		}
		type item struct{ id, tokens string }
		var items []item
		for rows.Next() {
			var id, content string
			if err := rows.Scan(&id, &content); err != nil {
				_ = rows.Close()
				return total, err
			}
			items = append(items, item{id: id, tokens: bizknowledge.BuildSearchTokenString(content)})
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return total, err
		}
		_ = rows.Close()
		if len(items) == 0 {
			break
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return total, err
		}
		for _, it := range items {
			if _, err := tx.ExecContext(ctx,
				`UPDATE knowledge_chunks SET search_tokens = to_tsvector('simple', $2) WHERE id = $1 AND search_tokens IS NULL`,
				it.id, it.tokens); err != nil {
				_ = tx.Rollback()
				return total, err
			}
		}
		if err := tx.Commit(); err != nil {
			return total, err
		}
		total += len(items)
		if len(items) < batch {
			break
		}
	}
	if total > 0 {
		lg.Info("knowledge search_tokens backfill applied",
			loggateway.StepID("data.schema.knowledge_search_tokens_backfill"),
			loggateway.Int("chunks", total))
	}
	return total, nil
}
