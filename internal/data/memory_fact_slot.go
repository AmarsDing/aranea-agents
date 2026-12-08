package data

import (
	"context"
	"strings"

	"aranea-agents/internal/biz"
)

// factSlotLookup implements biz.FactSlotLookup over memory_facts.metadata_json.
// Slot keys are normalized (biz.NormalizeFactSlotKey) to characters that
// json.Marshal writes verbatim, so the stored fragment `"slot_key":"<key>"`
// is matched exactly with LIKE on both dialects without parsing JSON.
type factSlotLookup struct {
	data *Data
}

// NewFactSlotLookup returns the slot ledger lookup (nil when d is nil).
func NewFactSlotLookup(d *Data) biz.FactSlotLookup {
	if d == nil {
		return nil
	}
	return &factSlotLookup{data: d}
}

// escapeLikeLiteral escapes LIKE wildcards with backslash (ESCAPE '\').
func escapeLikeLiteral(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

func (l *factSlotLookup) ListActiveFactsBySlot(ctx context.Context, scopeType, scopeID, userID, slotKey string, limit int) ([]biz.FactSlotRow, error) {
	slotKey = biz.NormalizeFactSlotKey(slotKey)
	if l == nil || l.data == nil || slotKey == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 5
	}
	needle := "%" + escapeLikeLiteral(`"slot_key":"`+slotKey+`"`) + "%"
	clauses := []string{
		"status = 'active'", "valid_until = ''", "deleted_at = ''",
		`metadata_json LIKE ? ESCAPE '\'`,
	}
	args := []any{needle}
	if s := strings.TrimSpace(scopeType); s != "" {
		clauses = append(clauses, "scope_type = ?")
		args = append(args, s)
	}
	if s := strings.TrimSpace(scopeID); s != "" {
		clauses = append(clauses, "scope_id = ?")
		args = append(args, s)
	}
	if s := strings.TrimSpace(userID); s != "" {
		clauses = append(clauses, "user_id = ?")
		args = append(args, s)
	}
	args = append(args, limit)
	q := `SELECT id, statement, metadata_json, valid_from FROM memory_facts WHERE ` + strings.Join(clauses, " AND ") +
		` ORDER BY COALESCE(NULLIF(valid_from, ''), created_at) DESC, created_at DESC LIMIT ?`
	rows, err := l.data.RWDB().ReadDB(ctx).QueryContext(ctx, l.data.Dialect().RenumberPlaceholders(q), args...)
	if err != nil {
		return nil, entErrToBizErr(err, "MEMORY_L3")
	}
	defer rows.Close()
	var out []biz.FactSlotRow
	for rows.Next() {
		var r biz.FactSlotRow
		var meta, validFrom *string
		if err := rows.Scan(&r.FactID, &r.Statement, &meta, &validFrom); err != nil {
			return nil, entErrToBizErr(err, "MEMORY_L3")
		}
		if meta != nil {
			r.MetadataJSON = *meta
		}
		if validFrom != nil {
			r.ValidFrom = *validFrom
		}
		out = append(out, r)
	}
	return out, entErrToBizErr(rows.Err(), "MEMORY_L3")
}
