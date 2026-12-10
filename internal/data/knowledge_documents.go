package data

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"aranea-agents/internal/biz"
	bizknowledge "aranea-agents/internal/biz/knowledge"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"

	"github.com/lib/pq"
)

func (r *knowledgeRepo) CreateDocument(ctx context.Context, d biz.KnowledgeDocument) (biz.KnowledgeDocument, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	tagsJSON, err := marshalTags(d.Tags)
	if err != nil {
		return biz.KnowledgeDocument{}, entErrToBizErr(err, "knowledge")
	}
	q := `INSERT INTO knowledge_documents
		(id, collection_id, source, mime_type, size_bytes, chunk_count, status, error_message, content_text, organized, asset_uri,
		 rel_path, content_hash, summary, summary_hash, tags, doc_type, created_at, updated_at,
		 chunk_strategy, chunk_size, chunk_overlap, owner_user_id, classification)
		VALUES ($1,$2,$3,$4,$5,0,$6,'',$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$16,$17,$18,$19,$20,$21)
		RETURNING id, collection_id, source, mime_type, size_bytes, chunk_count, status, error_message,
	          content_text, organized, asset_uri,
	          rel_path, content_hash, summary, summary_hash, tags, doc_type,
	          embed_fail_count, embed_last_tried,
	          to_char(created_at,'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
	          to_char(updated_at,'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
	          COALESCE(NULLIF(visibility,''),'collection'), COALESCE(owner_user_id,''),
	          COALESCE(shared_with, '{}'::text[]),
	          chunk_strategy, chunk_size, chunk_overlap, classification`
	row := r.knowledgeDB(ctx).QueryRowContext(ctx, q, d.ID, d.CollectionID, d.Source, d.MimeType, d.SizeBytes, d.Status,
		d.ContentText, d.Organized, d.AssetURI,
		d.RelPath, d.ContentHash, d.Summary, d.SummaryHash, tagsJSON, d.DocType, now,
		d.ChunkStrategy, d.ChunkSize, d.ChunkOverlap, d.OwnerUserID, d.Classification)
	return scanDocument(row)
}

// GetDocumentByRelPath 按 vault 相对路径寻址文档（Vault 同步用，rel_path 唯一）。
func (r *knowledgeRepo) GetDocumentByRelPath(ctx context.Context, collectionID, relPath string) (biz.KnowledgeDocument, error) {
	q := `SELECT d.id, d.collection_id, d.source, d.mime_type, d.size_bytes, d.chunk_count, d.status, d.error_message,
		         d.content_text, d.organized, d.asset_uri,
		         d.rel_path, d.content_hash, d.summary, d.summary_hash, d.tags, d.doc_type,
		         d.embed_fail_count, d.embed_last_tried,
		         to_char(d.created_at,'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
		         to_char(d.updated_at,'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
		         COALESCE(NULLIF(d.visibility,''),'collection'), COALESCE(d.owner_user_id,''),
		         COALESCE(d.shared_with, '{}'::text[]),
		         d.chunk_strategy, d.chunk_size, d.chunk_overlap, d.classification
		  FROM knowledge_documents d
		  JOIN knowledge_collections c ON c.id = d.collection_id
		  WHERE d.collection_id = $1 AND d.rel_path = $2`
	args := []any{collectionID, relPath}
	if !workspace.IsSystem(ctx) {
		ws := workspace.IDFromContext(ctx)
		q += ` AND (c.workspace = $3 OR c.workspace = '')`
		args = append(args, ws)
	}
	doc, err := scanDocument(r.knowledgeDB(ctx).QueryRowContext(ctx, q, args...))
	if err != nil {

		return doc, entErrToBizErr(err, "KNOWLEDGE")
	}
	return doc, nil
}

// GetDocumentByContentHash 按正文 hash 寻址（入库去重）。空 hash 不查库。
func (r *knowledgeRepo) GetDocumentByContentHash(ctx context.Context, collectionID, contentHash string) (biz.KnowledgeDocument, error) {
	if strings.TrimSpace(contentHash) == "" {
		return biz.KnowledgeDocument{}, apierror.NotFound(apierror.DomainKnowledge, "document hash not found")
	}
	q := `SELECT d.id, d.collection_id, d.source, d.mime_type, d.size_bytes, d.chunk_count, d.status, d.error_message,
		         d.content_text, d.organized, d.asset_uri,
		         d.rel_path, d.content_hash, d.summary, d.summary_hash, d.tags, d.doc_type,
		         d.embed_fail_count, d.embed_last_tried,
		         to_char(d.created_at,'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
		         to_char(d.updated_at,'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
		         COALESCE(NULLIF(d.visibility,''),'collection'), COALESCE(d.owner_user_id,''),
		         COALESCE(d.shared_with, '{}'::text[]),
		         d.chunk_strategy, d.chunk_size, d.chunk_overlap, d.classification
		  FROM knowledge_documents d
		  JOIN knowledge_collections c ON c.id = d.collection_id
		  WHERE d.collection_id = $1 AND d.content_hash = $2`
	args := []any{collectionID, contentHash}
	if !workspace.IsSystem(ctx) {
		ws := workspace.IDFromContext(ctx)
		q += ` AND (c.workspace = $3 OR c.workspace = '')`
		args = append(args, ws)
	}
	q += ` ORDER BY d.created_at ASC LIMIT 1`
	doc, err := scanDocument(r.knowledgeDB(ctx).QueryRowContext(ctx, q, args...))
	if err != nil {
		return doc, entErrToBizErr(err, "KNOWLEDGE")
	}
	return doc, nil
}

// ListDocumentNames 批量解析文档显示名（SP1-E DocNameReader）：rel_path 优先，
// 空 rel_path 回 source；未知或不可见 id 缺席。空入参短路空 map（避免空数组查询）。
// G-08 泄漏面收口：按行级可见性过滤——private 文档名不得借引用/链接批解析外泄
// （SP5 已声明可见文档名才允许出现在引用渲染里）。
func (r *knowledgeRepo) ListDocumentNames(ctx context.Context, ids []string) (map[string]string, error) {
	out := make(map[string]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	q := `SELECT id, COALESCE(NULLIF(rel_path, ''), source) FROM knowledge_documents WHERE id = ANY($1)`
	args := []any{pq.Array(ids)}
	if clause, pargs := docRowVisibilityClause(ctx, len(args)+1); clause != "" {
		q += clause
		args = append(args, pargs...)
	}
	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, entErrToBizErr(err, "knowledge")
		}
		out[id] = name
	}
	if err := rows.Err(); err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	return out, nil
}

// UpdateDocumentRelPath 文件移动/重命名时更新镜像路径（保留文档身份与索引）。
func (r *knowledgeRepo) UpdateDocumentRelPath(ctx context.Context, id, newRelPath string) error {
	return r.knowledgeExecInTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			`UPDATE knowledge_documents SET rel_path = $2, updated_at = NOW() WHERE id = $1`, id, newRelPath); err != nil {
			return entErrToBizErr(err, "knowledge")
		}
		return refreshSearchTitleTokensTx(ctx, tx, id)
	})
}

// refreshSearchTitleTokensTx 文档改名/移动后刷新其分块 search_tokens 的标题部分（A 权重），
// 正文部分（D 权重）用 ts_filter 原样保留，不重切正文。只处理已是当前口径的行，旧口径行交给启动回填。
func refreshSearchTitleTokensTx(ctx context.Context, tx *sql.Tx, docID string) error {
	var title, rel, source string
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(title, ''), COALESCE(rel_path, ''), COALESCE(source, '') FROM knowledge_documents WHERE id = $1`, docID).
		Scan(&title, &rel, &source); err != nil {
		return entErrToBizErr(err, "knowledge")
	}
	tokens := bizknowledge.BuildSearchTokenString(bizknowledge.SearchTitleText(title, rel, source))
	_, err := tx.ExecContext(ctx,
		`UPDATE knowledge_chunks
		 SET search_tokens = setweight(to_tsvector('simple', $2), 'A') || ts_filter(search_tokens, '{d}')
		 WHERE doc_id = $1 AND search_tokens IS NOT NULL AND search_tokens_v = $3`,
		docID, tokens, bizknowledge.SearchTokensVersion)
	return entErrToBizErr(err, "knowledge")
}

// ReplaceDocumentPath keeps source identity while atomically removing an overwritten target.
// Its file has already been retained in the vault trash by the usecase.
func (r *knowledgeRepo) ReplaceDocumentPath(ctx context.Context, collectionID, sourceID, targetID, newRelPath string) error {
	return r.knowledgeExecInTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var sourceCollection string
		if err := tx.QueryRowContext(ctx, `SELECT collection_id FROM knowledge_documents WHERE id=$1 FOR UPDATE`, sourceID).Scan(&sourceCollection); err != nil {
			return entErrToBizErr(err, "knowledge")
		}
		if sourceCollection != collectionID || sourceID == targetID {
			return bizknowledge.ErrDocumentStatusConflict
		}
		var targetStatus string
		if err := tx.QueryRowContext(ctx, `SELECT status FROM knowledge_documents WHERE id=$1 AND collection_id=$2 AND rel_path=$3 FOR UPDATE`, targetID, collectionID, newRelPath).Scan(&targetStatus); err != nil {
			return entErrToBizErr(err, "knowledge")
		}
		var removedChunks int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM knowledge_chunks WHERE doc_id=$1 AND chunk_role='child'`, targetID).Scan(&removedChunks); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM knowledge_access_log WHERE doc_id=$1`, targetID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM knowledge_documents WHERE id=$1`, targetID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE knowledge_documents SET rel_path=$2, updated_at=NOW() WHERE id=$1`, sourceID, newRelPath); err != nil {
			return entErrToBizErr(err, "knowledge")
		}
		if err := refreshSearchTitleTokensTx(ctx, tx, sourceID); err != nil {
			return err
		}
		docDelta := 0
		if targetStatus == "indexed" {
			docDelta = 1
		}
		_, err := tx.ExecContext(ctx, `UPDATE knowledge_collections SET document_count=GREATEST(document_count-$2,0), chunk_count=GREATEST(chunk_count-$3,0), updated_at=NOW() WHERE id=$1`, collectionID, docDelta, removedChunks)
		return entErrToBizErr(err, "knowledge")
	})
}

// UpdateDocumentSyncMeta 文件内容变更时回写同步元数据（Vault 同步 modified 事件，P1-3）。
func (r *knowledgeRepo) UpdateDocumentSyncMeta(ctx context.Context, id string, meta biz.KnowledgeDocumentSyncMeta) error {
	tagsJSON, err := marshalTags(meta.Tags)
	if err != nil {
		return entErrToBizErr(err, "knowledge")
	}
	_, err = r.data.Postgres().ExecContext(ctx,
		`UPDATE knowledge_documents
		 SET content_hash = $2, summary = $3, summary_hash = $4, tags = $5, doc_type = $6, stale_at = NULL, updated_at = NOW()
		 WHERE id = $1`, id, meta.ContentHash, meta.Summary, meta.SummaryHash, tagsJSON, meta.DocType)
	return entErrToBizErr(err, "knowledge")
}

func (r *knowledgeRepo) GetDocument(ctx context.Context, id string) (biz.KnowledgeDocument, error) {

	q := `SELECT d.id, d.collection_id, d.source, d.mime_type, d.size_bytes, d.chunk_count, d.status, d.error_message,
		         d.content_text, d.organized, d.asset_uri,
		         d.rel_path, d.content_hash, d.summary, d.summary_hash, d.tags, d.doc_type,
		         d.embed_fail_count, d.embed_last_tried,
		         to_char(d.created_at,'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
		         to_char(d.updated_at,'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
		         COALESCE(NULLIF(d.visibility,''),'collection'), COALESCE(d.owner_user_id,''),
		         COALESCE(d.shared_with, '{}'::text[]),
		         d.chunk_strategy, d.chunk_size, d.chunk_overlap, d.classification
		  FROM knowledge_documents d
		  JOIN knowledge_collections c ON c.id = d.collection_id
		  WHERE d.id = $1`
	args := []any{id}
	if !workspace.IsSystem(ctx) {
		ws := workspace.IDFromContext(ctx)
		q += ` AND (c.workspace = $2 OR c.workspace = '')`
		args = append(args, ws)
	}
	doc, err := scanDocument(r.knowledgeDB(ctx).QueryRowContext(ctx, q, args...))
	if err != nil {
		return doc, entErrToBizErr(err, "KNOWLEDGE")
	}
	return doc, nil
}

func (r *knowledgeRepo) UpdateDocumentStatus(ctx context.Context, id, status, errMsg string, chunkCount int) error {
	apply := func(txCtx context.Context, db knowledgeSQL) error {
		_, err := db.ExecContext(txCtx, `UPDATE knowledge_documents
		 SET status = $2, error_message = $3, chunk_count = $4, updated_at = NOW()
		 WHERE id = $1`, id, status, errMsg, chunkCount)
		return entErrToBizErr(err, "knowledge")
	}
	expected, guarded := bizknowledge.DocumentContentVersionFromContext(ctx, id)
	if !guarded {
		return apply(ctx, r.knowledgeDB(ctx))
	}
	return r.knowledgeExecInTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		var body string
		if err := tx.QueryRowContext(txCtx, `SELECT content_text FROM knowledge_documents WHERE id = $1 FOR UPDATE`, id).Scan(&body); err != nil {
			return entErrToBizErr(err, "knowledge")
		}
		if bizknowledge.HashContent(body) != expected {
			return apierror.Conflict(apierror.DomainKnowledge, "document content changed while indexing")
		}
		return apply(txCtx, tx)
	})
}

// ClaimDocumentRetry 原子认领重跑摄取资格（G-21 二轮复核 F5/F6）：
// error 恒可认领；indexing/pending 仅在 updated_at 早于 staleBefore（重启/
// panic 尸体）时可认领。单条守卫式 UPDATE——认领失败（0 行命中）说明在途
// 摄取持有该文档或文档已达终态，调用方不得重跑。
func (r *knowledgeRepo) ClaimDocumentRetry(ctx context.Context, id string, staleBefore time.Time) (bool, error) {
	res, err := r.data.Postgres().ExecContext(ctx,
		`UPDATE knowledge_documents
		 SET status = 'indexing', error_message = '', updated_at = NOW()
		 WHERE id = $1 AND (
		     status = 'error'
		     OR (status IN ('indexing', 'pending') AND updated_at < $2)
		 )`, id, staleBefore)
	if err != nil {
		return false, entErrToBizErr(err, "knowledge")
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, entErrToBizErr(err, "knowledge")
	}
	return n > 0, nil
}

// UpdateDocumentContent 回写文档正文与整理标记（Phase 9 图片异步提取完成后调用）。
// stale_at 清 NULL（P1-c）：内容变更即新鲜，陈旧降权复活。
func (r *knowledgeRepo) UpdateDocumentContent(ctx context.Context, id, contentText string, organized bool) error {
	_, err := r.knowledgeDB(ctx).ExecContext(ctx,
		`UPDATE knowledge_documents
		 SET content_text = $2, organized = $3, stale_at = NULL, updated_at = NOW()
		 WHERE id = $1`, id, contentText, organized)
	return entErrToBizErr(err, "knowledge")
}

// UpdateDocumentAssetMeta 回写团队/托管库二进制原件覆盖后的 asset_uri、正文、哈希与字节大小。
func (r *knowledgeRepo) UpdateDocumentAssetMeta(ctx context.Context, id, assetURI, contentText, contentHash string, sizeBytes int64) error {
	_, err := r.knowledgeDB(ctx).ExecContext(ctx,
		`UPDATE knowledge_documents
		 SET asset_uri = CASE WHEN $2 <> '' THEN $2 ELSE asset_uri END,
		     content_text = $3,
		     content_hash = $4,
		     size_bytes = $5,
		     stale_at = NULL,
		     updated_at = NOW()
		 WHERE id = $1`, id, assetURI, contentText, contentHash, sizeBytes)
	return entErrToBizErr(err, "knowledge")
}

func (r *knowledgeRepo) ListDocuments(ctx context.Context, collectionID string, limit, offset int) ([]biz.KnowledgeDocument, int, error) {
	countACL, countACLArgs := docRowVisibilityClause(ctx, 2)
	countSQL := `SELECT COUNT(*) FROM knowledge_documents WHERE (collection_id = $1 OR $1 = '') ` + countACL
	countArgs := append([]any{collectionID}, countACLArgs...)
	var total int
	if err := r.knowledgeDB(ctx).QueryRowContext(ctx, countSQL, countArgs...).Scan(&total); err != nil {
		return nil, 0, entErrToBizErr(err, "knowledge")
	}
	listACL, listACLArgs := docRowVisibilityClause(ctx, 4)
	q := `SELECT id, collection_id, source, mime_type, size_bytes, chunk_count, status, error_message,
		         organized, asset_uri,
		         rel_path, content_hash, summary, summary_hash, tags, doc_type,
		         to_char(created_at,'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
		         to_char(updated_at,'YYYY-MM-DD"T"HH24:MI:SS"Z"')
		  FROM knowledge_documents WHERE (collection_id = $1 OR $1 = '') ` + listACL + `
		  ORDER BY created_at DESC LIMIT $2 OFFSET $3`
	args := append([]any{collectionID, limit, offset}, listACLArgs...)
	rows, err := r.data.Postgres().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, 0, entErrToBizErr(err, "knowledge")
	}
	defer rows.Close()
	var out []biz.KnowledgeDocument
	for rows.Next() {
		d, err := scanDocumentSummary(rows)
		if err != nil {
			return nil, 0, entErrToBizErr(err, "knowledge")
		}
		out = append(out, d)
	}
	return out, total, entErrToBizErr(rows.Err(), "knowledge")
}

// DeleteDocument removes a document, lets the FK cascade drop its chunks
// (links/doc_entities/relation_state/fact_version likewise cascade), explicitly
// deletes the FK-less knowledge_access_log rows, and atomically adjusts the
// owning collection's cached counters (DAT-02 / REV-B).
//
// Counter adjustment rules:
//   - document_count is only decremented when the document was successfully
//     indexed (status = "indexed"). For pending/indexing/error documents the
//     collection counter was never incremented, so decrementing would produce
//     drift.
//   - chunk_count is decremented by the document's chunk_count regardless of
//     status, but GREATEST guards against going below 0. (A partially-indexed
//     document that failed mid-way may have some chunks already counted.)
//
// All statements run in one transaction to avoid any partial-update window.
func (r *knowledgeRepo) DeleteDocument(ctx context.Context, id string) error {
	return r.knowledgeExecInTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var collectionID string
		var chunkCount int
		var status string
		err := tx.QueryRowContext(ctx,
			`SELECT collection_id, chunk_count, status FROM knowledge_documents WHERE id = $1 FOR UPDATE`, id).
			Scan(&collectionID, &chunkCount, &status)
		if apierror.IsCode(err, apierror.CodeNotFound) {
			return nil
		}
		if err != nil {
			return entErrToBizErr(err, "knowledge")
		}

		// G-32 T4（决策8/10/12）：FOR UPDATE 锚锁后整档墓碑化——documents 行
		// 删除（FK CASCADE 带 chunks/侧表）前先归档全部化身并落 tombstone 版本行
		// （含零账本 mint 护栏 DIS-5），保「current 查无、as-of 可回放」。
		// producer 值空间登记 user-delete（见 knowledge_diff_commit.go 头注）。
		if _, err := tombstoneDocumentTx(ctx, tx, id, "user-delete"); err != nil {
			return err
		}

		if _, err := tx.ExecContext(ctx, `DELETE FROM knowledge_access_log WHERE doc_id = $1`, id); err != nil {
			return entErrToBizErr(err, "knowledge")
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM knowledge_documents WHERE id = $1`, id); err != nil {
			return entErrToBizErr(err, "knowledge")
		}
		if collectionID != "" {
			docDelta := 0
			if status == "indexed" {
				docDelta = 1
			}
			if _, err := tx.ExecContext(ctx,
				`UPDATE knowledge_collections
				 SET document_count = GREATEST(document_count - $2, 0),
				     chunk_count    = GREATEST(chunk_count    - $3, 0),
				     updated_at     = NOW()
				 WHERE id = $1`, collectionID, docDelta, chunkCount); err != nil {
				r.lg.Warn("delete document counter update failed", loggateway.StepID("knowledge.counter_drift"), loggateway.Err(err))
				return entErrToBizErr(err, "knowledge")
			}
		}
		return nil
	})
}

func scanDocument(row scannable) (biz.KnowledgeDocument, error) {
	var d biz.KnowledgeDocument
	var tagsRaw []byte
	var embedLastTried sql.NullTime
	err := row.Scan(&d.ID, &d.CollectionID, &d.Source, &d.MimeType, &d.SizeBytes,
		&d.ChunkCount, &d.Status, &d.ErrorMessage, &d.ContentText, &d.Organized, &d.AssetURI,
		&d.RelPath, &d.ContentHash, &d.Summary, &d.SummaryHash, &tagsRaw, &d.DocType,
		&d.EmbedFailCount, &embedLastTried,
		&d.CreatedAt, &d.UpdatedAt, &d.Visibility, &d.OwnerUserID, pq.Array(&d.SharedWith),
		&d.ChunkStrategy, &d.ChunkSize, &d.ChunkOverlap, &d.Classification)
	if err != nil {
		return d, entErrToBizErr(err, "knowledge")
	}
	d.Tags = unmarshalTags(tagsRaw)
	if embedLastTried.Valid {
		d.EmbedLastTried = embedLastTried.Time
	}
	return d, nil
}

// scanDocumentSummary 用于列表查询：不取 content_text 大字段（避免列表带宽放大）。
func scanDocumentSummary(row scannable) (biz.KnowledgeDocument, error) {
	var d biz.KnowledgeDocument
	var tagsRaw []byte
	err := row.Scan(&d.ID, &d.CollectionID, &d.Source, &d.MimeType, &d.SizeBytes,
		&d.ChunkCount, &d.Status, &d.ErrorMessage, &d.Organized, &d.AssetURI,
		&d.RelPath, &d.ContentHash, &d.Summary, &d.SummaryHash, &tagsRaw, &d.DocType,
		&d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		return d, entErrToBizErr(err, "knowledge")
	}
	d.Tags = unmarshalTags(tagsRaw)
	return d, nil
}
