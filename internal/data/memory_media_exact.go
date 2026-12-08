package data

import (
	"context"
	"regexp"
	"strings"

	"aranea-agents/internal/biz"
)

var sha256HexRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// multimodalExactMatcher implements biz.MultimodalExactMatcher by matching the
// `"sha256":"<hex>"` fragment the multimodal bridge writes into metadata_json.
// The hex alphabet needs no LIKE escaping.
type multimodalExactMatcher struct {
	data *Data
}

// NewMultimodalExactMatcher returns the exact image-hash matcher (nil when d is nil).
func NewMultimodalExactMatcher(d *Data) biz.MultimodalExactMatcher {
	if d == nil {
		return nil
	}
	return &multimodalExactMatcher{data: d}
}

func (m *multimodalExactMatcher) FindFactsByMediaSHA(ctx context.Context, userID, sha256Hex string, limit int) ([]biz.MultimodalMemoryHit, error) {
	userID = strings.TrimSpace(userID)
	sha256Hex = strings.ToLower(strings.TrimSpace(sha256Hex))
	if m == nil || userID == "" || !sha256HexRe.MatchString(sha256Hex) {
		return nil, nil
	}
	if limit <= 0 {
		limit = 3
	}
	q := `SELECT id, fact_kind, statement, COALESCE(details_markdown, ''), COALESCE(metadata_json, '')
		FROM memory_facts
		WHERE user_id = ? AND status = 'active' AND valid_until = '' AND deleted_at = ''
		  AND metadata_json LIKE ?
		ORDER BY COALESCE(NULLIF(valid_from, ''), created_at) DESC LIMIT ?`
	rows, err := m.data.RWDB().ReadDB(ctx).QueryContext(ctx, m.data.Dialect().RenumberPlaceholders(q),
		userID, `%"sha256":"`+sha256Hex+`"%`, limit)
	if err != nil {
		return nil, entErrToBizErr(err, "MEMORY_L3")
	}
	defer rows.Close()
	var out []biz.MultimodalMemoryHit
	for rows.Next() {
		var h biz.MultimodalMemoryHit
		if err := rows.Scan(&h.ID, &h.FactKind, &h.Statement, &h.DetailsMarkdown, &h.MetadataJSON); err != nil {
			return nil, entErrToBizErr(err, "MEMORY_L3")
		}
		h.Score = 1
		out = append(out, h)
	}
	return out, entErrToBizErr(rows.Err(), "MEMORY_L3")
}
