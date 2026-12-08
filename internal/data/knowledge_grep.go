package data

import (
	"context"
	"fmt"
	"strings"

	bizknowledge "aranea-agents/internal/biz/knowledge"
	"aranea-agents/internal/workspace"

	"github.com/lib/pq"
)

var _ bizknowledge.DocumentGrepRepo = (*knowledgeRepo)(nil)

// GrepDocuments 文档正文预筛（knowledge_find）：库范围 + 工作区 + 文档可见性 + 路径前缀 + 子串匹配。
// 正文列没有子串索引，按库范围顺序扫描；收录规则收紧后单库在几千篇量级，实测为百毫秒级。
func (r *knowledgeRepo) GrepDocuments(ctx context.Context, q bizknowledge.DocumentGrepQuery) ([]bizknowledge.Document, error) {
	args := []any{pq.Array(q.CollectionIDs), q.Needle}
	match := `strpos(lower(d.content_text), lower($2)) > 0`
	if q.CaseSensitive {
		match = `strpos(d.content_text, $2) > 0`
	}
	where := []string{
		`d.collection_id = ANY($1)`,
		`d.content_text <> ''`,
		match,
	}
	if !workspace.IsSystem(ctx) {
		args = append(args, workspace.IDFromContext(ctx))
		where = append(where, fmt.Sprintf(`(c.workspace = $%d OR c.workspace = '')`, len(args)))
	}
	if q.PathPrefix != "" {
		args = append(args, escapeLikePattern(strings.ToLower(q.PathPrefix))+"%")
		where = append(where, fmt.Sprintf(`lower(COALESCE(NULLIF(d.rel_path, ''), d.source)) LIKE $%d ESCAPE '\'`, len(args)))
	}
	if pred, aclArgs := docVisibilityPredicate(ctx, len(args)+1); pred != "" {
		where = append(where, strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(pred,
			"visibility", "d.visibility"), "owner_user_id", "d.owner_user_id"), "shared_with", "d.shared_with"))
		args = append(args, aclArgs...)
	}
	args = append(args, q.Limit)
	raw := fmt.Sprintf(`
SELECT d.id, d.collection_id, d.source, d.rel_path, d.content_text, d.status, d.doc_type,
       COALESCE(NULLIF(d.index_tier, ''), 'alpha'),
       to_char(d.updated_at, 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
  FROM knowledge_documents d
  JOIN knowledge_collections c ON c.id = d.collection_id
 WHERE %s
 ORDER BY d.updated_at DESC
 LIMIT $%d`, strings.Join(where, "\n   AND "), len(args))
	rows, err := r.data.PostgresRead().QueryContext(ctx, raw, args...)
	if err != nil {
		return nil, entErrToBizErr(err, "knowledge")
	}
	defer rows.Close()
	var out []bizknowledge.Document
	for rows.Next() {
		var d bizknowledge.Document
		if err := rows.Scan(&d.ID, &d.CollectionID, &d.Source, &d.RelPath, &d.ContentText, &d.Status,
			&d.DocType, &d.IndexTier, &d.UpdatedAt); err != nil {
			return nil, entErrToBizErr(err, "knowledge")
		}
		out = append(out, d)
	}
	return out, entErrToBizErr(rows.Err(), "knowledge")
}
