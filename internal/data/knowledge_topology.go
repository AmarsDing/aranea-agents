package data

import (
	"context"
	"database/sql"

	"github.com/lib/pq"

	bizknowledge "aranea-agents/internal/biz/knowledge"
)

// 分层拓扑的只读聚合（2026-12-08，biz 端口 knowledge.TopologyReader）。
//
// 可见性：凡是按文档取数的查询都带上文档可见性（与 ListCollectionLinks 同规）——
// 私有文档的实体、提及、连线都不进结果。整库的两个总数（实体数、提及数）是纯计数，
// 不带名字，不做可见性过滤。
// 谓词都直接比较列值（不包表达式），理由见 knowledge_visibility.go 顶部说明。

var _ bizknowledge.TopologyReader = (*knowledgeRepo)(nil)

// CountCollectionLinksByType 整库各类连线条数；两端文档都可见才计入。
func (r *knowledgeRepo) CountCollectionLinksByType(ctx context.Context, collectionID string) (map[string]int, error) {
	q := `SELECT link_type, COUNT(*) FROM knowledge_links WHERE collection_id = $1`
	args := []any{collectionID}
	acl, aclArgs := docBothEndpointsVisibleClause(ctx, "$1", len(args)+1)
	q += " " + acl + ` GROUP BY link_type`
	args = append(args, aclArgs...)
	rows, err := r.data.PostgresRead().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var t string
		var n int
		if err := rows.Scan(&t, &n); err != nil {
			return nil, entErrToBizErr(err, "knowledge")
		}
		out[t] = n
	}
	return out, entErrToBizErr(rows.Err(), "knowledge")
}

// ListLinkedDocIDs 至少有一条连线的文档（任意类型、任一端）；两端都可见才算。
func (r *knowledgeRepo) ListLinkedDocIDs(ctx context.Context, collectionID string) ([]string, error) {
	args := []any{collectionID}
	acl, aclArgs := docBothEndpointsVisibleClause(ctx, "$1", len(args)+1)
	args = append(args, aclArgs...)
	// 两个分支用的是同一组占位符，参数只传一份。
	q := `SELECT doc_id FROM knowledge_links WHERE collection_id = $1 ` + acl + `
		UNION
		SELECT target_doc_id FROM knowledge_links WHERE collection_id = $1 ` + acl
	rows, err := r.data.PostgresRead().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, entErrToBizErr(err, "knowledge")
		}
		out = append(out, id)
	}
	return out, entErrToBizErr(rows.Err(), "knowledge")
}

// CountDocEntities 每篇可见文档提到多少个实体。
func (r *knowledgeRepo) CountDocEntities(ctx context.Context, collectionID string) (map[string]int, error) {
	q := `SELECT doc_id, COUNT(*) FROM knowledge_doc_entities WHERE collection_id = $1`
	args := []any{collectionID}
	acl, aclArgs := docChunkVisibilityClause(ctx, "$1", len(args)+1)
	q += " " + acl + ` GROUP BY doc_id`
	args = append(args, aclArgs...)
	rows, err := r.data.PostgresRead().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, entErrToBizErr(err, "knowledge")
		}
		out[id] = n
	}
	return out, entErrToBizErr(rows.Err(), "knowledge")
}

// CountCollectionEntities 整库实体数和提及条数（纯计数）。
func (r *knowledgeRepo) CountCollectionEntities(ctx context.Context, collectionID string) (entities, mentions int, err error) {
	err = r.data.PostgresRead().QueryRowContext(ctx,
		`SELECT (SELECT COUNT(*) FROM knowledge_entities WHERE collection_id = $1),
		        (SELECT COUNT(*) FROM knowledge_doc_entities WHERE collection_id = $1)`,
		collectionID).Scan(&entities, &mentions)
	return entities, mentions, entErrToBizErr(err, "knowledge")
}

// ListTopEntities 按出现篇数取前 limit 个实体；docIDs 非空时只在这些文档里数。
func (r *knowledgeRepo) ListTopEntities(ctx context.Context, collectionID string, docIDs []string, limit int) ([]bizknowledge.TopologyEntity, error) {
	if limit <= 0 {
		return nil, nil
	}
	q := `SELECT e.id, e.name, e.entity_type, COUNT(*) AS n
		FROM knowledge_doc_entities de
		JOIN knowledge_entities e ON e.id = de.entity_id
		WHERE de.collection_id = $1`
	args := []any{collectionID}
	if len(docIDs) > 0 {
		args = append(args, pq.Array(docIDs))
		q += ` AND de.doc_id = ANY($2)`
	}
	acl, aclArgs := docChunkVisibilityClause(ctx, "$1", len(args)+1)
	q += " " + acl
	args = append(args, aclArgs...)
	args = append(args, limit)
	q += ` GROUP BY e.id, e.name, e.entity_type ORDER BY n DESC, e.name, e.id LIMIT $` + itoa(len(args))
	rows, err := r.data.PostgresRead().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	defer rows.Close()
	var out []bizknowledge.TopologyEntity
	for rows.Next() {
		var e bizknowledge.TopologyEntity
		var typ sql.NullString
		if err := rows.Scan(&e.ID, &e.Name, &typ, &e.DocCount); err != nil {
			return nil, entErrToBizErr(err, "knowledge")
		}
		e.Type = typ.String
		out = append(out, e)
	}
	return out, entErrToBizErr(rows.Err(), "knowledge")
}

// ListDocEntityMentions 给定文档和实体之间的提及。
func (r *knowledgeRepo) ListDocEntityMentions(ctx context.Context, collectionID string, docIDs []string, entityIDs []int64) ([]bizknowledge.TopologyMention, error) {
	if len(docIDs) == 0 || len(entityIDs) == 0 {
		return nil, nil
	}
	q := `SELECT doc_id, entity_id, mentions FROM knowledge_doc_entities
		WHERE collection_id = $1 AND doc_id = ANY($2) AND entity_id = ANY($3)`
	args := []any{collectionID, pq.Array(docIDs), pq.Array(entityIDs)}
	acl, aclArgs := docChunkVisibilityClause(ctx, "$1", len(args)+1)
	q += " " + acl + ` ORDER BY doc_id, mentions DESC, entity_id`
	args = append(args, aclArgs...)
	rows, err := r.data.PostgresRead().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	defer rows.Close()
	var out []bizknowledge.TopologyMention
	for rows.Next() {
		var m bizknowledge.TopologyMention
		if err := rows.Scan(&m.DocID, &m.EntityID, &m.Mentions); err != nil {
			return nil, entErrToBizErr(err, "knowledge")
		}
		out = append(out, m)
	}
	return out, entErrToBizErr(rows.Err(), "knowledge")
}

// ListDocTopEntities 每篇文档按提及次数取前 perDoc 个实体。
func (r *knowledgeRepo) ListDocTopEntities(ctx context.Context, collectionID string, docIDs []string, perDoc int) (map[string][]bizknowledge.DocEntityRef, error) {
	out := map[string][]bizknowledge.DocEntityRef{}
	if len(docIDs) == 0 || perDoc <= 0 {
		return out, nil
	}
	args := []any{collectionID, pq.Array(docIDs)}
	acl, aclArgs := docChunkVisibilityClause(ctx, "$1", len(args)+1)
	args = append(args, aclArgs...)
	args = append(args, perDoc)
	q := `SELECT doc_id, id, name, entity_type, mentions FROM (
			SELECT de.doc_id, e.id, e.name, e.entity_type, de.mentions,
			       ROW_NUMBER() OVER (PARTITION BY de.doc_id ORDER BY de.mentions DESC, e.name, e.id) AS rn
			FROM knowledge_doc_entities de
			JOIN knowledge_entities e ON e.id = de.entity_id
			WHERE de.collection_id = $1 AND de.doc_id = ANY($2) ` + acl + `
		) t WHERE rn <= $` + itoa(len(args)) + ` ORDER BY doc_id, rn`
	rows, err := r.data.PostgresRead().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	defer rows.Close()
	for rows.Next() {
		var docID string
		var e bizknowledge.DocEntityRef
		var typ sql.NullString
		if err := rows.Scan(&docID, &e.ID, &e.Name, &typ, &e.Mentions); err != nil {
			return nil, entErrToBizErr(err, "knowledge")
		}
		e.Type = typ.String
		out[docID] = append(out[docID], e)
	}
	return out, entErrToBizErr(rows.Err(), "knowledge")
}

// CountEntityDocs 给定实体各自被多少篇可见文档提到；docIDs 非空时只在这些文档里数。
func (r *knowledgeRepo) CountEntityDocs(ctx context.Context, collectionID string, entityIDs []int64, docIDs []string) (map[int64]int, error) {
	out := map[int64]int{}
	if len(entityIDs) == 0 {
		return out, nil
	}
	q := `SELECT entity_id, COUNT(*) FROM knowledge_doc_entities
		WHERE collection_id = $1 AND entity_id = ANY($2)`
	args := []any{collectionID, pq.Array(entityIDs)}
	if len(docIDs) > 0 {
		args = append(args, pq.Array(docIDs))
		q += ` AND doc_id = ANY($3)`
	}
	acl, aclArgs := docChunkVisibilityClause(ctx, "$1", len(args)+1)
	q += " " + acl + ` GROUP BY entity_id`
	args = append(args, aclArgs...)
	rows, err := r.data.PostgresRead().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, entErrToBizErr(err, "knowledge")
		}
		out[id] = n
	}
	return out, entErrToBizErr(rows.Err(), "knowledge")
}
