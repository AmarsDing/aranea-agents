package data

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	bizknowledge "aranea-agents/internal/biz/knowledge"

	"github.com/lib/pq"
)

var _ bizknowledge.CompilationRepo = (*knowledgeRepo)(nil)

func (r *knowledgeRepo) GetCollectionGuide(ctx context.Context, collectionID string) (string, error) {
	var guide string
	err := r.data.Postgres().QueryRowContext(ctx,
		`SELECT COALESCE(guide_markdown, '') FROM knowledge_collections WHERE id = $1`, collectionID).Scan(&guide)
	return guide, entErrToBizErr(err, "knowledge")
}

func (r *knowledgeRepo) UpdateCollectionGuide(ctx context.Context, collectionID, guideMarkdown string) error {
	_, err := r.data.Postgres().ExecContext(ctx,
		`UPDATE knowledge_collections SET guide_markdown = $2, updated_at = NOW() WHERE id = $1`,
		collectionID, guideMarkdown)
	return entErrToBizErr(err, "knowledge")
}

func (r *knowledgeRepo) BuildCollectionCatalog(ctx context.Context, collectionID string, limit int) (bizknowledge.CollectionCatalog, error) {
	if limit <= 0 {
		limit = 500
	}
	rows, err := r.data.Postgres().QueryContext(ctx,
		`SELECT id, COALESCE(NULLIF(rel_path, ''), source), COALESCE(NULLIF(doc_type, ''), 'note'),
		        COALESCE(NULLIF(index_tier, ''), 'alpha'), COALESCE(summary, ''),
		        to_char(updated_at, 'YYYY-MM-DD')
		 FROM knowledge_documents
		 WHERE collection_id = $1 AND status = 'indexed'
		 ORDER BY COALESCE(NULLIF(index_tier, ''), 'alpha') ASC, updated_at DESC
		 LIMIT $2`, collectionID, limit)
	if err != nil {
		return bizknowledge.CollectionCatalog{}, entErrToBizErr(err, "knowledge")
	}
	defer rows.Close()

	cat := bizknowledge.CollectionCatalog{
		CollectionID: collectionID,
		Groups:       make(map[string][]bizknowledge.CatalogItem),
	}
	for rows.Next() {
		var it bizknowledge.CatalogItem
		if err := rows.Scan(&it.DocID, &it.RelPath, &it.DocType, &it.IndexTier, &it.Summary, &it.UpdatedAt); err != nil {
			return bizknowledge.CollectionCatalog{}, entErrToBizErr(err, "knowledge")
		}
		it.Title = filepath.Base(it.RelPath)
		cat.Groups[it.DocType] = append(cat.Groups[it.DocType], it)
		cat.TotalDocs++
	}
	if err := rows.Err(); err != nil {
		return bizknowledge.CollectionCatalog{}, entErrToBizErr(err, "knowledge")
	}

	keys := make([]string, 0, len(cat.Groups))
	for k := range cat.Groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var md strings.Builder
	md.WriteString(fmt.Sprintf("# 知识库目录（共 %d 篇）\n\n", cat.TotalDocs))
	for _, k := range keys {
		md.WriteString(fmt.Sprintf("## %s (%d)\n", k, len(cat.Groups[k])))
		for _, it := range cat.Groups[k] {
			line := fmt.Sprintf("- [%s] `%s` (%s)", it.IndexTier, it.RelPath, it.UpdatedAt)
			if it.Summary != "" {
				line += " — " + it.Summary
			}
			md.WriteString(line + "\n")
		}
		md.WriteString("\n")
	}
	cat.Markdown = md.String()
	return cat, nil
}

func (r *knowledgeRepo) AppendWikiLog(ctx context.Context, entry bizknowledge.WikiLogEntry) (bizknowledge.WikiLogEntry, error) {
	if entry.ActorType == "" {
		entry.ActorType = "system"
	}
	err := r.data.Postgres().QueryRowContext(ctx,
		`INSERT INTO knowledge_wiki_log
		 (collection_id, action, source_ref, affected_doc_ids, actor_type, actor_id, summary, check_pass_rate)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		 RETURNING id, to_char(created_at, 'YYYY-MM-DD"T"HH24:MI:SS"Z"')`,
		entry.CollectionID, entry.Action, entry.SourceRef, pq.Array(entry.AffectedDocIDs),
		entry.ActorType, entry.ActorID, entry.Summary, entry.CheckPassRate,
	).Scan(&entry.ID, &entry.CreatedAt)
	return entry, entErrToBizErr(err, "knowledge")
}

func (r *knowledgeRepo) ListWikiLogs(ctx context.Context, collectionID string, limit int) ([]bizknowledge.WikiLogEntry, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := r.data.Postgres().QueryContext(ctx,
		`SELECT id, collection_id, action, source_ref, COALESCE(affected_doc_ids, '{}'::text[]),
		        actor_type, actor_id, summary, check_pass_rate,
		        to_char(created_at, 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
		 FROM knowledge_wiki_log
		 WHERE collection_id = $1
		 ORDER BY created_at DESC LIMIT $2`, collectionID, limit)
	if err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	defer rows.Close()
	var out []bizknowledge.WikiLogEntry
	for rows.Next() {
		var e bizknowledge.WikiLogEntry
		if err := rows.Scan(&e.ID, &e.CollectionID, &e.Action, &e.SourceRef, pq.Array(&e.AffectedDocIDs),
			&e.ActorType, &e.ActorID, &e.Summary, &e.CheckPassRate, &e.CreatedAt); err != nil {
			return nil, entErrToBizErr(err, "knowledge")
		}
		out = append(out, e)
	}
	return out, entErrToBizErr(rows.Err(), "knowledge")
}

func (r *knowledgeRepo) GetCollectionLintReport(ctx context.Context, collectionID string, issueLimit int) (bizknowledge.CollectionLintReport, error) {
	if issueLimit <= 0 {
		issueLimit = 100
	}
	rep := bizknowledge.CollectionLintReport{CollectionID: collectionID}
	db := r.data.Postgres()
	_ = db.QueryRowContext(ctx,
		`SELECT COALESCE(sync_state, ''), COALESCE(sync_error, ''),
		        COALESCE(to_char(last_sync_at, 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), '')
		 FROM knowledge_collections WHERE id = $1`, collectionID).
		Scan(&rep.SyncState, &rep.SyncError, &rep.LastSyncAt)

	rep.TierCounts, _ = r.CountDocumentsByTier(ctx, collectionID)
	_ = db.QueryRowContext(ctx,
		`SELECT COUNT(*),
		        COUNT(*) FILTER (WHERE status = 'indexed'),
		        COUNT(*) FILTER (WHERE status = 'error'),
		        COUNT(*) FILTER (WHERE status = 'pending_vision'),
		        COUNT(*) FILTER (WHERE stale_at IS NOT NULL),
		        COUNT(*) FILTER (WHERE COALESCE(NULLIF(index_tier, ''), 'alpha') = 'alpha' AND status = 'indexed' AND COALESCE(summary, '') = '')
		 FROM knowledge_documents WHERE collection_id = $1`, collectionID).
		Scan(&rep.TotalDocs, &rep.IndexedDocs, &rep.ErrorDocs, &rep.PendingVisionDocs, &rep.StaleDocs, &rep.MissingSummaryAlpha)

	_ = db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM knowledge_documents d
		 WHERE d.collection_id = $1 AND d.status = 'indexed'
		   AND NOT EXISTS (SELECT 1 FROM knowledge_links l WHERE l.doc_id = d.id OR l.target_doc_id = d.id)`,
		collectionID).Scan(&rep.OrphanDocs)

	_ = db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM knowledge_governance_proposals
		 WHERE collection_id = $1 AND status = 'pending'`, collectionID).Scan(&rep.PendingProposals)

	// 聚合异常文档列表（失败、缺视觉模型、过期）
	rows, err := db.QueryContext(ctx,
		`SELECT id, COALESCE(NULLIF(rel_path, ''), source), status, COALESCE(error_message, ''),
		        to_char(updated_at, 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
		 FROM knowledge_documents
		 WHERE collection_id = $1 AND (status IN ('error', 'pending_vision') OR stale_at IS NOT NULL)
		 ORDER BY CASE status WHEN 'error' THEN 0 WHEN 'pending_vision' THEN 1 ELSE 2 END, updated_at DESC
		 LIMIT $2`, collectionID, issueLimit)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var docID, rel, st, msg, upd string
			if scanErr := rows.Scan(&docID, &rel, &st, &msg, &upd); scanErr != nil {
				continue
			}
			kind := st
			action := "retry"
			if st == "pending_vision" {
				action = "configure_vision"
				if msg == "" {
					msg = "未处理：缺视觉模型"
				}
			} else if st == "error" && strings.Contains(msg, "chunk count exceeds limit") {
				kind = "oversize"
				action = "exclude_dir"
			} else if st != "error" {
				kind = "stale"
				action = "review"
				if msg == "" {
					msg = "内容已过期，建议复核"
				}
			}
			rep.Issues = append(rep.Issues, bizknowledge.LintIssueItem{
				Kind:      kind,
				DocID:     docID,
				RelPath:   rel,
				Message:   msg,
				Action:    action,
				UpdatedAt: upd,
			})
		}
	}
	return rep, nil
}

func (r *knowledgeRepo) BatchResolvePendingProposals(ctx context.Context, collectionID, kind, decision string) (int, error) {
	targetStatus := "dismissed"
	if strings.EqualFold(decision, "approve") || strings.EqualFold(decision, "approved") {
		targetStatus = "approved"
	}
	var res sql.Result
	var err error
	if strings.TrimSpace(kind) != "" {
		res, err = r.data.Postgres().ExecContext(ctx,
			`UPDATE knowledge_governance_proposals
			 SET status = $3, updated_at = NOW()
			 WHERE collection_id = $1 AND status = 'pending' AND kind = $2`,
			collectionID, kind, targetStatus)
	} else {
		res, err = r.data.Postgres().ExecContext(ctx,
			`UPDATE knowledge_governance_proposals
			 SET status = $2, updated_at = NOW()
			 WHERE collection_id = $1 AND status = 'pending'`,
			collectionID, targetStatus)
	}
	if err != nil {
		return 0, entErrToBizErr(err, "knowledge")
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func (r *knowledgeRepo) ListDocumentChunkViews(ctx context.Context, docID string, limit int) ([]bizknowledge.DocumentChunkView, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := r.data.Postgres().QueryContext(ctx,
		`SELECT c.id, c.chunk_index, c.content, COALESCE(c.cited_count, 0), COALESCE(c.chunk_role, 'child'),
		        EXISTS (SELECT 1 FROM chunk_embeddings ce WHERE ce.chunk_id = c.id)
		 FROM knowledge_chunks c
		 WHERE c.doc_id = $1
		 ORDER BY c.chunk_index ASC
		 LIMIT $2`, docID, limit)
	if err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	defer rows.Close()
	var out []bizknowledge.DocumentChunkView
	for rows.Next() {
		var v bizknowledge.DocumentChunkView
		if err := rows.Scan(&v.ID, &v.ChunkIndex, &v.Content, &v.CitedCount, &v.ChunkRole, &v.HasVector); err != nil {
			return nil, entErrToBizErr(err, "knowledge")
		}
		v.CharCount = len([]rune(v.Content))
		out = append(out, v)
	}
	return out, entErrToBizErr(rows.Err(), "knowledge")
}

func (r *knowledgeRepo) ListHitTestCases(ctx context.Context, collectionID string) ([]bizknowledge.HitTestCase, error) {
	rows, err := r.data.Postgres().QueryContext(ctx,
		`SELECT id, collection_id, query, COALESCE(expected_doc_ids, '{}'::text[]),
		        COALESCE(expected_chunks, '{}'::text[]), kind, note, last_hit_rate,
		        COALESCE(to_char(last_run_at, 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), ''),
		        to_char(created_at, 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
		 FROM knowledge_hit_test_cases
		 WHERE collection_id = $1
		 ORDER BY created_at DESC`, collectionID)
	if err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	defer rows.Close()
	var out []bizknowledge.HitTestCase
	for rows.Next() {
		var c bizknowledge.HitTestCase
		if err := rows.Scan(&c.ID, &c.CollectionID, &c.Query, pq.Array(&c.ExpectedDocIDs),
			pq.Array(&c.ExpectedChunks), &c.Kind, &c.Note, &c.LastHitRate, &c.LastRunAt, &c.CreatedAt); err != nil {
			return nil, entErrToBizErr(err, "knowledge")
		}
		out = append(out, c)
	}
	return out, entErrToBizErr(rows.Err(), "knowledge")
}

func (r *knowledgeRepo) UpsertHitTestCase(ctx context.Context, c bizknowledge.HitTestCase) (bizknowledge.HitTestCase, error) {
	if strings.TrimSpace(c.ID) == "" {
		b := make([]byte, 8)
		_, _ = rand.Read(b)
		c.ID = "htc-" + hex.EncodeToString(b)
	}
	if c.Kind == "" {
		c.Kind = "gold"
	}
	err := r.data.Postgres().QueryRowContext(ctx,
		`INSERT INTO knowledge_hit_test_cases (id, collection_id, query, expected_doc_ids, expected_chunks, kind, note, last_hit_rate)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		 ON CONFLICT (id) DO UPDATE SET
		   query = EXCLUDED.query,
		   expected_doc_ids = EXCLUDED.expected_doc_ids,
		   expected_chunks = EXCLUDED.expected_chunks,
		   kind = EXCLUDED.kind,
		   note = EXCLUDED.note,
		   last_hit_rate = EXCLUDED.last_hit_rate,
		   last_run_at = NOW()
		 RETURNING to_char(created_at, 'YYYY-MM-DD"T"HH24:MI:SS"Z"')`,
		c.ID, c.CollectionID, c.Query, pq.Array(c.ExpectedDocIDs), pq.Array(c.ExpectedChunks),
		c.Kind, c.Note, c.LastHitRate,
	).Scan(&c.CreatedAt)
	return c, entErrToBizErr(err, "knowledge")
}

func (r *knowledgeRepo) DeleteHitTestCase(ctx context.Context, id string) error {
	_, err := r.data.Postgres().ExecContext(ctx, `DELETE FROM knowledge_hit_test_cases WHERE id = $1`, id)
	return entErrToBizErr(err, "knowledge")
}
