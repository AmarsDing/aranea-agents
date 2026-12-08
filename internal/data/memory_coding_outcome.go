package data

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"aranea-agents/internal/biz"
)

// codingMemoryOutcomeRepo writes MemoryOutcomeStats into memory_facts.metadata_json.
// It is a narrow, column-targeted read-modify-write: only metadata_json and
// updated_at change, so links, keywords and embeddings are never touched.
type codingMemoryOutcomeRepo struct {
	data *Data
}

// NewCodingMemoryOutcomeStore returns the injected-memory outcome ledger.
func NewCodingMemoryOutcomeStore(d *Data) biz.CodingMemoryOutcomeStore {
	if d == nil {
		return nil
	}
	return &codingMemoryOutcomeRepo{data: d}
}

// RecordMemoryOutcome adds one task result to each listed active fact. Unknown
// or deleted IDs are skipped.
func (r *codingMemoryOutcomeRepo) RecordMemoryOutcome(ctx context.Context, factIDs []string, succeeded bool) error {
	if r == nil || r.data == nil || len(factIDs) == 0 {
		return nil
	}
	d := r.data.Dialect()
	return r.data.ExecInTx(ctx, func(txCtx context.Context) error {
		now := time.Now().UTC().Format(time.RFC3339Nano)
		for _, raw := range factIDs {
			id := strings.TrimSpace(raw)
			if id == "" {
				continue
			}
			meta, found, err := r.readMetadata(txCtx, id)
			if err != nil {
				return entErrToBizErr(err, "MEMORY_L3")
			}
			if !found {
				continue
			}
			updated := biz.ApplyMemoryOutcome(meta, succeeded, now)
			if _, err := r.data.RWDB().WriteDB(txCtx).ExecContext(txCtx,
				d.RenumberPlaceholders(`UPDATE memory_facts SET metadata_json = ?, updated_at = ? WHERE id = ?`),
				updated, now, id); err != nil {
				return entErrToBizErr(err, "MEMORY_L3")
			}
		}
		return nil
	})
}

func (r *codingMemoryOutcomeRepo) readMetadata(ctx context.Context, id string) (string, bool, error) {
	rows, err := r.data.RWDB().WriteDB(ctx).QueryContext(ctx,
		r.data.Dialect().RenumberPlaceholders(`SELECT metadata_json FROM memory_facts WHERE id = ? AND deleted_at = '' AND status = 'active'`),
		id)
	if err != nil {
		return "", false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return "", false, rows.Err()
	}
	var meta sql.NullString
	if err := rows.Scan(&meta); err != nil {
		return "", false, err
	}
	return meta.String, true, rows.Err()
}
