package data

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/data/vector"
	"aranea-agents/pkg/loggateway"
)

const (
	evidenceVectorTable     = "memory_evidence_vectors"
	evidenceLaneLimit       = 40
	evidenceVectorMinScore  = 0.35
	evidenceDefaultLimit    = 6
	evidenceMaxNeighborRows = 12
)

// memoryEvidenceRepo implements biz.EvidenceStore over memory_evidence_chunks
// (20261360/20261361) and a dedicated pgvector table. Evidence vectors live in
// their own table on purpose: sharing vector_embeddings would let chunk rows
// crowd fact rows out of the L3 vector lane's top-K.
type memoryEvidenceRepo struct {
	data *Data
	lg   loggateway.Logger

	vecOnce sync.Once
	vec     vector.VectorStore
}

// NewMemoryEvidenceStore returns the verbatim evidence store (nil when d is nil).
func NewMemoryEvidenceStore(d *Data) biz.EvidenceStore {
	if d == nil {
		return nil
	}
	lg := d.lg
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &memoryEvidenceRepo{data: d, lg: lg.With(loggateway.Domain("memory_evidence"))}
}

// NewDataForMemoryTool builds a minimal *Data over an existing Postgres
// connection for offline memory tools (cmd/memoryruler). With vectorDim > 0
// the pgvector store is opened so evidence recall includes its vector lane.
func NewDataForMemoryTool(db *sql.DB, vectorDim int, lg loggateway.Logger) (*Data, error) {
	if db == nil {
		return nil, fmt.Errorf("memory tool: nil db")
	}
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	d := &Data{rawDB: db, readDB: db, pg: db, pgRead: db, rwDB: NewReadWriteDB(db, db), lg: lg,
		dialect: DialectPostgres, txTimeout: 5 * time.Minute, vectorDim: vectorDim}
	if vectorDim > 0 {
		vs, err := vector.NewPgVectorStore(db, "vector_embeddings", vectorDim, lg)
		if err != nil {
			return nil, err
		}
		d.vectorStore = vs
	}
	return d, nil
}

// ApplyMemoryEvidenceSchema creates the evidence tables, the CJK bigram
// function and the lexical indexes in the connection's current schema.
func ApplyMemoryEvidenceSchema(ctx context.Context, db *sql.DB, lg loggateway.Logger) error {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	// Only the bigram_text() function part of 20261292: its index targets
	// memory_facts, which a throwaway tool schema does not have.
	raw, err := fs.ReadFile(migrationSQLFS, "sql/migrations/20261292_memory_facts_cjk_bigram_fts.sql")
	if err != nil {
		return err
	}
	fn := string(raw)
	if i := strings.Index(fn, "CREATE INDEX"); i > 0 {
		fn = fn[:i]
	}
	if _, err := db.ExecContext(ctx, fn); err != nil {
		return fmt.Errorf("create bigram_text: %w", err)
	}
	for _, f := range []string{
		"sql/migrations/20261360_memory_evidence_chunks.sql",
		"sql/migrations/20261361_memory_evidence_text_index.sql",
	} {
		if err := executeSQLFileWithDialect(ctx, db, f, DialectPostgres, lg); err != nil {
			return fmt.Errorf("apply %s: %w", f, err)
		}
	}
	return nil
}

// vectors lazily opens the evidence vector table; nil when pgvector is not
// available (the lexical lanes still work).
func (r *memoryEvidenceRepo) vectors() vector.VectorStore {
	r.vecOnce.Do(func() {
		if r.data.vectorStore == nil || r.data.pg == nil {
			return
		}
		vs, err := vector.NewPgVectorStore(r.data.pg, evidenceVectorTable, r.data.vectorDim, r.lg)
		if err != nil {
			r.lg.Warn("evidence vector table unavailable; evidence recall is lexical only",
				loggateway.StepID("memory.evidence.vector"), loggateway.Err(err))
			return
		}
		r.vec = vs
	})
	return r.vec
}

func (r *memoryEvidenceRepo) ExistingEvidenceIDs(ctx context.Context, ids []string) (map[string]bool, error) {
	out := make(map[string]bool, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	ph := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		ph[i] = "?"
		args[i] = id
	}
	q := `SELECT id FROM memory_evidence_chunks WHERE id IN (` + strings.Join(ph, ",") + `)`
	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, r.data.Dialect().RenumberPlaceholders(q), args...)
	if err != nil {
		return nil, entErrToBizErr(err, "MEMORY_EVIDENCE")
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, entErrToBizErr(err, "MEMORY_EVIDENCE")
		}
		out[id] = true
	}
	return out, entErrToBizErr(rows.Err(), "MEMORY_EVIDENCE")
}

func (r *memoryEvidenceRepo) UpsertEvidence(ctx context.Context, chunks []biz.EvidenceChunk, embeddings [][]float32) error {
	if len(chunks) == 0 {
		return nil
	}
	now := time.Now().UTC().Format(time.RFC3339)
	insert := `INSERT INTO memory_evidence_chunks
		(id, user_id, agent_id, session_id, message_id, role, turn_order, chunk_index, content, said_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO NOTHING`
	err := r.data.ExecInTx(ctx, func(txCtx context.Context) error {
		for _, c := range chunks {
			if _, err := r.data.RWDB().WriteDB(txCtx).ExecContext(txCtx, r.data.Dialect().RenumberPlaceholders(insert),
				c.ID, c.UserID, c.AgentID, c.SessionID, c.MessageID, c.Role, c.TurnOrder, c.ChunkIndex,
				c.Content, c.SaidAt, now); err != nil {
				return entErrToBizErr(err, "MEMORY_EVIDENCE")
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	vs := r.vectors()
	if vs == nil {
		return nil
	}
	for i, c := range chunks {
		if i >= len(embeddings) || len(embeddings[i]) == 0 {
			continue
		}
		meta := map[string]string{"user_id": c.UserID, "agent_id": c.AgentID, "session_id": c.SessionID}
		if err := vs.Upsert(ctx, c.ID, float32To64(embeddings[i]), meta); err != nil {
			r.lg.Warn("evidence vector upsert failed; chunk stays lexical-only",
				loggateway.StepID("memory.evidence.vector_upsert"), loggateway.Err(err))
		}
	}
	return nil
}

// RecallEvidence fuses the FTS, trigram and vector lanes with reciprocal rank
// fusion (k=60), keeps the top Limit chunks and attaches adjacent messages.
func (r *memoryEvidenceRepo) RecallEvidence(ctx context.Context, q biz.EvidenceQuery) ([]biz.EvidenceHit, error) {
	userID := strings.TrimSpace(q.UserID)
	query := strings.TrimSpace(q.Query)
	if userID == "" || query == "" {
		return nil, nil
	}
	limit := q.Limit
	if limit <= 0 {
		limit = evidenceDefaultLimit
	}
	var lanes [][]string
	if r.data.Dialect().IsPostgres() {
		if ids, err := r.ftsLane(ctx, q, query); err == nil {
			lanes = append(lanes, ids)
		} else {
			r.lg.Warn("evidence FTS lane failed", loggateway.StepID("memory.evidence.fts"), loggateway.Err(err))
		}
		if ids, err := r.trigramLane(ctx, q, query); err == nil {
			lanes = append(lanes, ids)
		} else {
			r.lg.Warn("evidence trigram lane failed", loggateway.StepID("memory.evidence.trgm"), loggateway.Err(err))
		}
		if ids, err := r.cjkBigramLane(ctx, q, query); err == nil {
			lanes = append(lanes, ids)
		} else {
			r.lg.Warn("evidence CJK bigram lane failed", loggateway.StepID("memory.evidence.cjk"), loggateway.Err(err))
		}
	} else if ids, err := r.likeLane(ctx, q, query); err == nil {
		lanes = append(lanes, ids)
	}
	if vs := r.vectors(); vs != nil && len(q.QueryEmbedding) > 0 {
		filter := map[string]string{"user_id": userID, "agent_id": strings.TrimSpace(q.AgentID)}
		hits, err := searchEvidenceVectors(ctx, vs, q.QueryEmbedding, evidenceLaneLimit, filter)
		if err == nil {
			ids := make([]string, 0, len(hits))
			for _, h := range hits {
				if q.ExcludeSessionID == "" || h.Meta["session_id"] != q.ExcludeSessionID {
					ids = append(ids, h.ID)
				}
			}
			lanes = append(lanes, ids)
		}
	}
	fused := rrfFuse(lanes, l3RRFK)
	if len(fused) == 0 {
		return nil, nil
	}
	if len(fused) > limit {
		fused = fused[:limit]
	}
	ids := make([]string, len(fused))
	for i, f := range fused {
		ids[i] = f.id
	}
	rows, err := r.loadChunks(ctx, ids)
	if err != nil {
		return nil, err
	}
	var out []biz.EvidenceHit
	seen := map[string]bool{}
	for _, f := range fused {
		c, ok := rows[f.id]
		if !ok || seen[c.ID] {
			continue
		}
		seen[c.ID] = true
		out = append(out, biz.EvidenceHit{EvidenceChunk: c, Score: f.score})
	}
	if q.NeighborRadius > 0 {
		out = r.attachNeighbors(ctx, out, q.NeighborRadius, seen)
	}
	return out, nil
}

func searchEvidenceVectors(ctx context.Context, vs vector.VectorStore, emb []float32, topK int, filter map[string]string) ([]vector.VectorHit, error) {
	if fs, ok := vs.(vector.FilteredVectorStore); ok {
		return fs.SearchFiltered(ctx, float32To64(emb), topK, evidenceVectorMinScore, filter)
	}
	return nil, fmt.Errorf("evidence vector store has no filtered search")
}

// evidenceLiveSessionClause hides chunks of soft-deleted sessions. Sessions
// can be deleted by several paths (single, batch, by agent); filtering at read
// time keeps every path correct even before the hard delete runs.
const evidenceLiveSessionClause = `NOT EXISTS (SELECT 1 FROM sessions s WHERE s.id = memory_evidence_chunks.session_id AND s.deleted_at <> '')`

// evidenceScope restricts a lane to the user's and agent's chunks, minus the
// live session and deleted sessions.
func evidenceScope(q biz.EvidenceQuery) ([]string, []any) {
	clauses := []string{"user_id = ?", "agent_id = ?", evidenceLiveSessionClause}
	args := []any{strings.TrimSpace(q.UserID), strings.TrimSpace(q.AgentID)}
	if s := strings.TrimSpace(q.ExcludeSessionID); s != "" {
		clauses = append(clauses, "session_id <> ?")
		args = append(args, s)
	}
	return clauses, args
}

func (r *memoryEvidenceRepo) ftsLane(ctx context.Context, q biz.EvidenceQuery, query string) ([]string, error) {
	tsq := buildL3FTSQuery(query)
	if strings.TrimSpace(tsq) == "" {
		return nil, nil
	}
	clauses, args := evidenceScope(q)
	clauses = append(clauses, `to_tsvector('simple', content) @@ to_tsquery('simple', ?)`)
	args = append(args, tsq, tsq, evidenceLaneLimit)
	sqlText := `SELECT id FROM memory_evidence_chunks WHERE ` + strings.Join(clauses, " AND ") +
		` ORDER BY ts_rank(to_tsvector('simple', content), to_tsquery('simple', ?)) DESC, said_at DESC LIMIT ?`
	return r.queryIDs(ctx, sqlText, args...)
}

func (r *memoryEvidenceRepo) trigramLane(ctx context.Context, q biz.EvidenceQuery, query string) ([]string, error) {
	if utf8.RuneCountInString(query) < 2 {
		return nil, nil
	}
	clauses, args := evidenceScope(q)
	clauses = append(clauses, `content %> ?`)
	args = append(args, query, query, evidenceLaneLimit)
	sqlText := `SELECT id FROM memory_evidence_chunks WHERE ` + strings.Join(clauses, " AND ") +
		` ORDER BY word_similarity(?, content) DESC, said_at DESC LIMIT ?`
	return r.queryIDs(ctx, sqlText, args...)
}

// cjkBigramLane matches Chinese queries by shared character bigrams, so
// "迁移预算" finds "迁移的预算". 'simple' FTS treats a Chinese run as one token
// and word similarity needs most query trigrams in one span; bigrams need
// neither. Tokenized by the database's own bigram_text() (migration 20261292).
func (r *memoryEvidenceRepo) cjkBigramLane(ctx context.Context, q biz.EvidenceQuery, query string) ([]string, error) {
	if !hasCJKRune(query) {
		return nil, nil
	}
	var bigrams string
	if err := queryRowScan(ctx, r.data.RWDB().ReadDB(ctx),
		r.data.Dialect().RenumberPlaceholders(`SELECT bigram_text(?)`), []any{query}, &bigrams); err != nil {
		if isMissingCJKFTS(err) {
			return nil, nil
		}
		return nil, entErrToBizErr(err, "MEMORY_EVIDENCE")
	}
	tsq := buildCJKBigramTSQuery(bigrams)
	if tsq == "" {
		return nil, nil
	}
	const expr = `to_tsvector('simple', bigram_text(content))`
	clauses, args := evidenceScope(q)
	clauses = append(clauses, expr+` @@ to_tsquery('simple', ?)`)
	args = append(args, tsq, tsq, evidenceLaneLimit)
	sqlText := `SELECT id FROM memory_evidence_chunks WHERE ` + strings.Join(clauses, " AND ") +
		` ORDER BY ts_rank(` + expr + `, to_tsquery('simple', ?)) DESC, said_at DESC LIMIT ?`
	return r.queryIDs(ctx, sqlText, args...)
}

// likeLane is the non-Postgres fallback: substring match on the longest
// query token.
func (r *memoryEvidenceRepo) likeLane(ctx context.Context, q biz.EvidenceQuery, query string) ([]string, error) {
	longest := ""
	for _, f := range strings.Fields(query) {
		if utf8.RuneCountInString(f) > utf8.RuneCountInString(longest) {
			longest = f
		}
	}
	if longest == "" {
		return nil, nil
	}
	clauses, args := evidenceScope(q)
	clauses = append(clauses, `content LIKE ?`)
	args = append(args, "%"+longest+"%", evidenceLaneLimit)
	sqlText := `SELECT id FROM memory_evidence_chunks WHERE ` + strings.Join(clauses, " AND ") + ` ORDER BY said_at DESC LIMIT ?`
	return r.queryIDs(ctx, sqlText, args...)
}

func (r *memoryEvidenceRepo) queryIDs(ctx context.Context, sqlText string, args ...any) ([]string, error) {
	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, r.data.Dialect().RenumberPlaceholders(sqlText), args...)
	if err != nil {
		return nil, entErrToBizErr(err, "MEMORY_EVIDENCE")
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, entErrToBizErr(err, "MEMORY_EVIDENCE")
		}
		ids = append(ids, id)
	}
	return ids, entErrToBizErr(rows.Err(), "MEMORY_EVIDENCE")
}

const evidenceSelect = `SELECT id, user_id, agent_id, session_id, message_id, role, turn_order, chunk_index, content, said_at FROM memory_evidence_chunks`

func scanEvidenceRows(rows *sql.Rows) ([]biz.EvidenceChunk, error) {
	var out []biz.EvidenceChunk
	for rows.Next() {
		var c biz.EvidenceChunk
		if err := rows.Scan(&c.ID, &c.UserID, &c.AgentID, &c.SessionID, &c.MessageID, &c.Role, &c.TurnOrder, &c.ChunkIndex, &c.Content, &c.SaidAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *memoryEvidenceRepo) loadChunks(ctx context.Context, ids []string) (map[string]biz.EvidenceChunk, error) {
	out := make(map[string]biz.EvidenceChunk, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	ph := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		ph[i] = "?"
		args[i] = id
	}
	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx,
		r.data.Dialect().RenumberPlaceholders(evidenceSelect+` WHERE id IN (`+strings.Join(ph, ",")+`) AND `+evidenceLiveSessionClause), args...)
	if err != nil {
		return nil, entErrToBizErr(err, "MEMORY_EVIDENCE")
	}
	defer rows.Close()
	chunks, err := scanEvidenceRows(rows)
	if err != nil {
		return nil, entErrToBizErr(err, "MEMORY_EVIDENCE")
	}
	for _, c := range chunks {
		out[c.ID] = c
	}
	return out, nil
}

// attachNeighbors inserts, right after each matched hit, the first chunk of
// the radius messages before and after it in the same session (by message
// order, not by ordinal distance). A matched answer often only makes sense
// with the question it answered.
func (r *memoryEvidenceRepo) attachNeighbors(ctx context.Context, hits []biz.EvidenceHit, radius int, seen map[string]bool) []biz.EvidenceHit {
	out := make([]biz.EvidenceHit, 0, len(hits)*2)
	added := 0
	for _, h := range hits {
		out = append(out, h)
		if h.Neighbor || added >= evidenceMaxNeighborRows {
			continue
		}
		var neighbors []biz.EvidenceChunk
		for _, side := range []string{
			` AND turn_order < ? ORDER BY turn_order DESC LIMIT ?`,
			` AND turn_order > ? ORDER BY turn_order ASC LIMIT ?`,
		} {
			rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, r.data.Dialect().RenumberPlaceholders(evidenceSelect+
				` WHERE session_id = ? AND chunk_index = 0 AND `+evidenceLiveSessionClause+side),
				h.SessionID, h.TurnOrder, radius)
			if err != nil {
				continue
			}
			got, serr := scanEvidenceRows(rows)
			rows.Close()
			if serr != nil {
				continue
			}
			neighbors = append(neighbors, got...)
		}
		sort.SliceStable(neighbors, func(i, j int) bool { return neighbors[i].TurnOrder < neighbors[j].TurnOrder })
		for _, n := range neighbors {
			if seen[n.ID] || added >= evidenceMaxNeighborRows {
				continue
			}
			seen[n.ID] = true
			out = append(out, biz.EvidenceHit{EvidenceChunk: n, Score: h.Score * 0.5, Neighbor: true})
			added++
		}
	}
	return out
}

func (r *memoryEvidenceRepo) DeleteEvidenceBySession(ctx context.Context, sessionID string) error {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil
	}
	ids, err := r.queryIDs(ctx, `SELECT id FROM memory_evidence_chunks WHERE session_id = ?`, sessionID)
	if err != nil {
		return err
	}
	if _, err := r.data.RWDB().WriteDB(ctx).ExecContext(ctx,
		r.data.Dialect().RenumberPlaceholders(`DELETE FROM memory_evidence_chunks WHERE session_id = ?`), sessionID); err != nil {
		return entErrToBizErr(err, "MEMORY_EVIDENCE")
	}
	if vs := r.vectors(); vs != nil {
		for _, id := range ids {
			_ = vs.Delete(ctx, id)
		}
	}
	return nil
}

// deleteEvidenceWhere hard-deletes chunks matching clause (and their vectors).
// Best-effort cleanup used by memory clear / forget paths.
func (r *memoryEvidenceRepo) deleteEvidenceWhere(ctx context.Context, clause string, args ...any) error {
	ids, err := r.queryIDs(ctx, `SELECT id FROM memory_evidence_chunks WHERE `+clause, args...)
	if err != nil || len(ids) == 0 {
		return err
	}
	if _, err := r.data.RWDB().WriteDB(ctx).ExecContext(ctx,
		r.data.Dialect().RenumberPlaceholders(`DELETE FROM memory_evidence_chunks WHERE `+clause), args...); err != nil {
		return entErrToBizErr(err, "MEMORY_EVIDENCE")
	}
	if vs := r.vectors(); vs != nil {
		for _, id := range ids {
			_ = vs.Delete(ctx, id)
		}
	}
	return nil
}

// purgeEvidenceForClearedScope follows a "clear memories" action: an agent
// scope clears that agent's evidence for the user, a user scope clears all of
// the user's evidence. Otherwise cleared memory would keep resurfacing
// verbatim.
func purgeEvidenceForClearedScope(ctx context.Context, d *Data, scopeType, scopeID, userID string) {
	repo, ok := NewMemoryEvidenceStore(d).(*memoryEvidenceRepo)
	if !ok || repo == nil {
		return
	}
	var err error
	switch strings.TrimSpace(scopeType) {
	case "agent":
		if strings.TrimSpace(userID) == "" {
			err = repo.deleteEvidenceWhere(ctx, `agent_id = ?`, scopeID)
		} else {
			err = repo.deleteEvidenceWhere(ctx, `agent_id = ? AND user_id = ?`, scopeID, userID)
		}
	case "user":
		err = repo.deleteEvidenceWhere(ctx, `user_id = ?`, scopeID)
	}
	if err != nil {
		repo.lg.Warn("evidence purge after memory clear failed", loggateway.StepID("memory.evidence.purge_scope"), loggateway.Err(err))
	}
}

// purgeEvidenceForDeletedFact follows a user-initiated single fact delete or
// forget: the verbatim chunks of the message the fact was extracted from
// (including its attachment descriptions) are removed, and so is the
// assistant's reply in the same turn, which usually repeats it ("好的，我记住了
// 你对花生过敏"). Replies in later turns are left alone.
func purgeEvidenceForDeletedFact(ctx context.Context, d *Data, userID, sessionID, messageID string) {
	messageID = strings.TrimSpace(messageID)
	if messageID == "" || strings.TrimSpace(sessionID) == "" {
		return
	}
	repo, ok := NewMemoryEvidenceStore(d).(*memoryEvidenceRepo)
	if !ok || repo == nil {
		return
	}
	if err := repo.deleteEvidenceWhere(ctx,
		`session_id = ? AND user_id = ? AND (message_id = ? OR message_id LIKE ? OR (role = 'assistant' AND turn_order IN (SELECT turn_order FROM memory_evidence_chunks WHERE session_id = ? AND user_id = ? AND message_id = ?)))`,
		sessionID, userID, messageID, messageID+"#media%", sessionID, userID, messageID); err != nil {
		repo.lg.Warn("evidence purge after fact delete failed", loggateway.StepID("memory.evidence.purge_fact"), loggateway.Err(err))
	}
}

type rrfItem struct {
	id    string
	score float64
}

// rrfFuse merges ranked ID lists by reciprocal rank fusion, best first.
func rrfFuse(lists [][]string, k int) []rrfItem {
	scores := map[string]float64{}
	first := map[string]int{}
	order := 0
	for _, list := range lists {
		for rank, id := range list {
			if id == "" {
				continue
			}
			scores[id] += 1.0 / float64(k+rank+1)
			if _, ok := first[id]; !ok {
				first[id] = order
				order++
			}
		}
	}
	out := make([]rrfItem, 0, len(scores))
	for id, s := range scores {
		out = append(out, rrfItem{id: id, score: s})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].score != out[j].score {
			return out[i].score > out[j].score
		}
		return first[out[i].id] < first[out[j].id]
	})
	return out
}
