package data

import (
	"context"
	"database/sql"
	"sort"
	"time"

	bizknowledge "aranea-agents/internal/biz/knowledge"
	"aranea-agents/pkg/apierror"

	"github.com/lib/pq"
)

var _ bizknowledge.VaultGovernanceRepo = (*knowledgeRepo)(nil)

func (r *knowledgeRepo) GetCollectionIngestConfig(ctx context.Context, collectionID string) (string, string, error) {
	var cfg, syncErr string
	err := r.data.Postgres().QueryRowContext(ctx,
		`SELECT COALESCE(ingest_config, '{}'), COALESCE(sync_error, '')
		 FROM knowledge_collections WHERE id = $1`, collectionID).Scan(&cfg, &syncErr)
	if err != nil {
		return "{}", "", entErrToBizErr(err, "knowledge")
	}
	return cfg, syncErr, nil
}

func (r *knowledgeRepo) UpdateCollectionIngestConfig(ctx context.Context, collectionID, ingestConfig string) error {
	if ingestConfig == "" {
		ingestConfig = "{}"
	}
	res, err := r.data.Postgres().ExecContext(ctx,
		`UPDATE knowledge_collections SET ingest_config = $2, updated_at = NOW() WHERE id = $1`,
		collectionID, ingestConfig)
	if err != nil {
		return entErrToBizErr(err, "knowledge")
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return apierror.NotFound("knowledge", "collection not found: %s", collectionID)
	}
	return nil
}

func (r *knowledgeRepo) UpdateCollectionSyncStatus(ctx context.Context, collectionID, state, syncError string, lastSyncAt time.Time) error {
	if lastSyncAt.IsZero() {
		_, err := r.data.Postgres().ExecContext(ctx,
			`UPDATE knowledge_collections SET sync_state = $2, sync_error = $3, updated_at = NOW() WHERE id = $1`,
			collectionID, state, syncError)
		return entErrToBizErr(err, "knowledge")
	}
	_, err := r.data.Postgres().ExecContext(ctx,
		`UPDATE knowledge_collections SET sync_state = $2, sync_error = $3, last_sync_at = $4, updated_at = NOW() WHERE id = $1`,
		collectionID, state, syncError, lastSyncAt.UTC())
	return entErrToBizErr(err, "knowledge")
}

func (r *knowledgeRepo) UpdateDocumentSyncSnapshot(ctx context.Context, docID, tier string, fileMtime time.Time) error {
	var mtimeArg any
	if !fileMtime.IsZero() {
		mtimeArg = fileMtime.UTC()
	}
	_, err := r.data.Postgres().ExecContext(ctx,
		`UPDATE knowledge_documents
		 SET index_tier = $2, file_mtime = COALESCE($3, file_mtime), updated_at = NOW()
		 WHERE id = $1`, docID, tier, mtimeArg)
	return entErrToBizErr(err, "knowledge")
}

func (r *knowledgeRepo) MarkDocumentPendingVision(ctx context.Context, docID, contentHash, reason string) error {
	_, err := r.data.Postgres().ExecContext(ctx,
		`UPDATE knowledge_documents
		 SET status = 'pending_vision',
		     error_message = $2,
		     content_hash = CASE WHEN $3 <> '' THEN $3 ELSE content_hash END,
		     embed_fail_count = 0,
		     embed_last_tried = NULL,
		     updated_at = NOW()
		 WHERE id = $1`, docID, reason, contentHash)
	return entErrToBizErr(err, "knowledge")
}

func (r *knowledgeRepo) MarkDocumentEmpty(ctx context.Context, docID, contentHash string) error {
	_, err := r.data.Postgres().ExecContext(ctx,
		`UPDATE knowledge_documents
		 SET status = 'empty',
		     error_message = '',
		     chunk_count = 0,
		     content_hash = CASE WHEN $2 <> '' THEN $2 ELSE content_hash END,
		     updated_at = NOW()
		 WHERE id = $1`, docID, contentHash)
	return entErrToBizErr(err, "knowledge")
}

func (r *knowledgeRepo) ListVaultSnapshotsPaged(ctx context.Context, collectionID string, limit, offset int) ([]bizknowledge.FileSnapshot, error) {
	rows, err := r.data.Postgres().QueryContext(ctx,
		`SELECT rel_path, size_bytes, content_hash, file_mtime
		 FROM knowledge_documents
		 WHERE collection_id = $1 AND rel_path <> ''
		 ORDER BY rel_path ASC
		 LIMIT $2 OFFSET $3`, collectionID, limit, offset)
	if err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	defer rows.Close()
	out := make([]bizknowledge.FileSnapshot, 0, limit)
	for rows.Next() {
		var s bizknowledge.FileSnapshot
		var mt sql.NullTime
		if err := rows.Scan(&s.RelPath, &s.Size, &s.Hash, &mt); err != nil {
			return nil, entErrToBizErr(err, "knowledge")
		}
		if mt.Valid {
			s.ModTime = mt.Time
		}
		out = append(out, s)
	}
	return out, entErrToBizErr(rows.Err(), "knowledge")
}

func (r *knowledgeRepo) ListPendingVisionDocIDs(ctx context.Context, collectionID string, limit int) ([]string, error) {
	if limit <= 0 {
		limit = 500
	}
	rows, err := r.data.Postgres().QueryContext(ctx,
		`SELECT id FROM knowledge_documents
		 WHERE collection_id = $1 AND status = 'pending_vision'
		 ORDER BY created_at ASC LIMIT $2`, collectionID, limit)
	if err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, entErrToBizErr(err, "knowledge")
		}
		ids = append(ids, id)
	}
	return ids, entErrToBizErr(rows.Err(), "knowledge")
}

func (r *knowledgeRepo) ResetPendingVisionDocuments(ctx context.Context, collectionID string) (int, error) {
	res, err := r.data.Postgres().ExecContext(ctx,
		`UPDATE knowledge_documents
		 SET status = 'pending', error_message = '', content_hash = '', updated_at = NOW()
		 WHERE collection_id = $1 AND status = 'pending_vision'`, collectionID)
	if err != nil {
		return 0, entErrToBizErr(err, "knowledge")
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func (r *knowledgeRepo) CountDocumentsByTier(ctx context.Context, collectionID string) (bizknowledge.TierCounts, error) {
	rows, err := r.data.Postgres().QueryContext(ctx,
		`SELECT COALESCE(NULLIF(index_tier, ''), 'alpha'), COUNT(*)
		 FROM knowledge_documents
		 WHERE collection_id = $1
		 GROUP BY 1`, collectionID)
	if err != nil {
		return bizknowledge.TierCounts{}, entErrToBizErr(err, "knowledge")
	}
	defer rows.Close()
	var c bizknowledge.TierCounts
	for rows.Next() {
		var tier string
		var cnt int
		if err := rows.Scan(&tier, &cnt); err != nil {
			return bizknowledge.TierCounts{}, entErrToBizErr(err, "knowledge")
		}
		switch bizknowledge.NormalizeIndexTier(tier) {
		case bizknowledge.IndexTierAlpha:
			c.Alpha += cnt
		case bizknowledge.IndexTierBeta:
			c.Beta += cnt
		case bizknowledge.IndexTierGamma:
			c.Gamma += cnt
		}
	}
	return c, entErrToBizErr(rows.Err(), "knowledge")
}

// PrunePreview A3：按策略只读试算将被移除与保留的文档与分块，按顶层目录汇总。
func (r *knowledgeRepo) PrunePreview(ctx context.Context, collectionID string, policy bizknowledge.IngestPolicy) (bizknowledge.PrunePreviewResult, error) {
	rows, err := r.data.Postgres().QueryContext(ctx,
		`SELECT id, COALESCE(NULLIF(rel_path, ''), source), chunk_count
		 FROM knowledge_documents
		 WHERE collection_id = $1`, collectionID)
	if err != nil {
		return bizknowledge.PrunePreviewResult{}, entErrToBizErr(err, "knowledge")
	}
	defer rows.Close()

	res := bizknowledge.PrunePreviewResult{CollectionID: collectionID}
	byDir := make(map[string]*bizknowledge.PruneDirSummary)
	for rows.Next() {
		var id, rel string
		var chunks int
		if err := rows.Scan(&id, &rel, &chunks); err != nil {
			return bizknowledge.PrunePreviewResult{}, entErrToBizErr(err, "knowledge")
		}
		res.TotalDocs++
		if policy.AllowRelPath(rel) {
			res.KeepDocs++
			res.KeepChunks += chunks
			continue
		}
		res.RemoveDocs++
		res.RemoveChunks += chunks
		res.RemoveDocIDs = append(res.RemoveDocIDs, id)
		top := bizknowledge.TopDirOfRelPath(rel)
		item, ok := byDir[top]
		if !ok {
			item = &bizknowledge.PruneDirSummary{TopDir: top}
			byDir[top] = item
		}
		item.DocCount++
		item.ChunkCount += chunks
	}
	if err := rows.Err(); err != nil {
		return bizknowledge.PrunePreviewResult{}, entErrToBizErr(err, "knowledge")
	}
	res.RemoveByTopDir = make([]bizknowledge.PruneDirSummary, 0, len(byDir))
	for _, v := range byDir {
		res.RemoveByTopDir = append(res.RemoveByTopDir, *v)
	}
	sort.Slice(res.RemoveByTopDir, func(i, j int) bool {
		if res.RemoveByTopDir[i].DocCount != res.RemoveByTopDir[j].DocCount {
			return res.RemoveByTopDir[i].DocCount > res.RemoveByTopDir[j].DocCount
		}
		return res.RemoveByTopDir[i].TopDir < res.RemoveByTopDir[j].TopDir
	})
	return res, nil
}

// PruneExecute A3：分批删除不符合规则的文档镜像（不碰原文件、不进 trash），
// 同步清理实体共现边、块引用、访问日志并校对集合计数与图谱残留。
func (r *knowledgeRepo) PruneExecute(ctx context.Context, collectionID string, policy bizknowledge.IngestPolicy) (bizknowledge.PruneExecuteResult, error) {
	preview, err := r.PrunePreview(ctx, collectionID, policy)
	if err != nil {
		return bizknowledge.PruneExecuteResult{}, err
	}
	out := bizknowledge.PruneExecuteResult{CollectionID: collectionID}
	if len(preview.RemoveDocIDs) == 0 {
		return out, nil
	}

	const batchSize = 500
	err = r.knowledgeExecInTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		for start := 0; start < len(preview.RemoveDocIDs); start += batchSize {
			end := start + batchSize
			if end > len(preview.RemoveDocIDs) {
				end = len(preview.RemoveDocIDs)
			}
			batch := pq.Array(preview.RemoveDocIDs[start:end])
			// 清理未设 FK CASCADE 的辅助表（access_log / block_refs / links / doc_entities）
			if _, err := tx.ExecContext(ctx, `DELETE FROM knowledge_access_log WHERE doc_id = ANY($1)`, batch); err != nil {
				return entErrToBizErr(err, "knowledge")
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM knowledge_links WHERE doc_id = ANY($1) OR target_doc_id = ANY($1)`, batch); err != nil {
				return entErrToBizErr(err, "knowledge")
			}
			// 删除文档主行（FK CASCADE 级联清理 knowledge_chunks / chunk_embeddings / knowledge_doc_entities / knowledge_blocks）
			res, err := tx.ExecContext(ctx, `DELETE FROM knowledge_documents WHERE id = ANY($1)`, batch)
			if err != nil {
				return entErrToBizErr(err, "knowledge")
			}
			n, _ := res.RowsAffected()
			out.DeletedDocs += int(n)
		}
		// 清理没有任何宿主文档支撑的孤立实体（2611.11010 Lightfoot 精确删除一致性）
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM knowledge_entities e
			 WHERE e.collection_id = $1
			   AND NOT EXISTS (
			       SELECT 1 FROM knowledge_doc_entities de WHERE de.entity_id = e.id
			   )`, collectionID); err != nil {
			return entErrToBizErr(err, "knowledge")
		}
		// 重新精确对齐集合计数
		if _, err := tx.ExecContext(ctx,
			`UPDATE knowledge_collections c
			 SET document_count = COALESCE((SELECT COUNT(*) FROM knowledge_documents d WHERE d.collection_id = c.id AND d.status = 'indexed'), 0),
			     chunk_count    = COALESCE((SELECT SUM(chunk_count) FROM knowledge_documents d WHERE d.collection_id = c.id AND d.status = 'indexed'), 0),
			     updated_at     = NOW()
			 WHERE c.id = $1`, collectionID); err != nil {
			return entErrToBizErr(err, "knowledge")
		}
		// 校验残留（链接与块引用）
		_ = tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM knowledge_links l
			 WHERE l.collection_id = $1
			   AND (NOT EXISTS (SELECT 1 FROM knowledge_documents d WHERE d.id = l.doc_id)
			     OR NOT EXISTS (SELECT 1 FROM knowledge_documents d WHERE d.id = l.target_doc_id))`,
			collectionID).Scan(&out.OrphanLinksCount)
		_ = tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM knowledge_block_refs br
			 WHERE br.collection_id = $1
			   AND NOT EXISTS (SELECT 1 FROM knowledge_documents d WHERE d.id = br.source_doc_id)`,
			collectionID).Scan(&out.OrphanRefsCount)
		return nil
	})
	if err != nil {
		return out, err
	}
	out.DeletedChunks = preview.RemoveChunks
	return out, nil
}
