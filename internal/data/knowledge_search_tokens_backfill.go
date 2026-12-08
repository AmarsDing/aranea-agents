package data

import (
	"context"
	"database/sql"

	bizknowledge "aranea-agents/internal/biz/knowledge"
	"aranea-agents/pkg/loggateway"
)

// searchTokensBackfillPerBoot 每次启动最多回填的分块数：存量很大时分多次启动完成，
// 不把启动就绪卡住（单批 500 行约百毫秒，满额约十几秒）。未回填的行保持旧口径词元，照样可搜。
const searchTokensBackfillPerBoot = 50000

// BackfillKnowledgeSearchTokens A5 启动回填：为 search_tokens 为空、或写入口径低于
// bizknowledge.SearchTokensVersion 的分块重算词元（与 insertChunksTx 同口径：正文词元 +
// 标题与路径词元以 A 权重并入）。新写入的分块在插入时已是最新口径。幂等分批，断点续跑。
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
		rows, err := db.QueryContext(ctx, `
			SELECT c.id, c.content, COALESCE(d.title, ''), COALESCE(d.rel_path, ''), COALESCE(d.source, '')
			FROM knowledge_chunks c
			JOIN knowledge_documents d ON d.id = c.doc_id
			WHERE c.search_tokens IS NULL OR c.search_tokens_v < $2
			ORDER BY c.id LIMIT $1`, batch, bizknowledge.SearchTokensVersion)
		if err != nil {
			return total, err
		}
		type item struct{ id, tokens, titleTokens string }
		var items []item
		for rows.Next() {
			var id, content, title, rel, source string
			if err := rows.Scan(&id, &content, &title, &rel, &source); err != nil {
				_ = rows.Close()
				return total, err
			}
			items = append(items, item{
				id:          id,
				tokens:      bizknowledge.BuildSearchTokenString(content),
				titleTokens: bizknowledge.BuildSearchTokenString(bizknowledge.SearchTitleText(title, rel, source)),
			})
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
				`UPDATE knowledge_chunks
				 SET search_tokens = setweight(to_tsvector('simple', $3), 'A') || to_tsvector('simple', $2),
				     search_tokens_v = $4
				 WHERE id = $1`,
				it.id, it.tokens, it.titleTokens, bizknowledge.SearchTokensVersion); err != nil {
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
			loggateway.Int("chunks", total),
			loggateway.Int("version", bizknowledge.SearchTokensVersion))
	}
	return total, nil
}
