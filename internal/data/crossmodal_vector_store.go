package data

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/pkg/loggateway"
)

// CrossModalVectorStore persists and searches image/multimodal vectors strictly
// scoped by user_id (and optional agent_id) in memory_visual_vectors (migration
// 20261346). On Postgres with pgvector installed, it lazily upgrades the table
// with a native `embedding vector` column and runs `<=>` cosine search in SQL;
// on non-pgvector Postgres or SQLite it cleanly falls back to scoped Go cosine
// similarity over embedding_json (filter-then-rank invariant preserved in both).
type CrossModalVectorStore struct {
	data    *Data
	modelID string
	lg      loggateway.Logger

	pgvecMu      sync.RWMutex
	pgvecChecked bool
	hasPgVec     bool
}

var (
	_ biz.CrossModalVectorStore   = (*CrossModalVectorStore)(nil)
	_ biz.CrossModalVectorDeleter = (*CrossModalVectorStore)(nil)
)

// DeleteVisualVector removes the visual vector row for a forgotten/invalidated fact.
func (s *CrossModalVectorStore) DeleteVisualVector(ctx context.Context, factID string) error {
	factID = strings.TrimSpace(factID)
	if s == nil || s.data == nil || s.data.RWDB() == nil || factID == "" {
		return nil
	}
	_, err := s.data.RWDB().WriteDB(ctx).ExecContext(ctx,
		s.data.Dialect().RenumberPlaceholders(`DELETE FROM memory_visual_vectors WHERE fact_id = ?`),
		factID,
	)
	return err
}

// NewCrossModalVectorStore builds a store backed by d (nil when d is nil).
func NewCrossModalVectorStore(d *Data, modelID string, lg loggateway.Logger) *CrossModalVectorStore {
	if d == nil {
		return nil
	}
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &CrossModalVectorStore{
		data:    d,
		modelID: strings.TrimSpace(modelID),
		lg:      lg.With(loggateway.Domain("memory_crossmodal")),
	}
}

func (s *CrossModalVectorStore) ensurePgVectorColumn(ctx context.Context) bool {
	if s == nil || s.data == nil || s.data.RWDB() == nil {
		return false
	}
	s.pgvecMu.RLock()
	if s.pgvecChecked {
		ok := s.hasPgVec
		s.pgvecMu.RUnlock()
		return ok
	}
	s.pgvecMu.RUnlock()

	s.pgvecMu.Lock()
	defer s.pgvecMu.Unlock()
	if s.pgvecChecked {
		return s.hasPgVec
	}
	if !s.data.Dialect().IsPostgres() {
		s.pgvecChecked = true
		s.hasPgVec = false
		return false
	}
	// Use a detached short timeout so a canceled request context never
	// permanently disables pgvector for the lifetime of the process.
	probeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	// Check read-only metadata first to avoid taking an ACCESS EXCLUSIVE
	// ALTER TABLE lock on every process restart when the column already exists.
	if rows, qErr := s.data.RWDB().ReadDB(probeCtx).QueryContext(probeCtx,
		`SELECT 1 FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'memory_visual_vectors' AND column_name = 'embedding' LIMIT 1`,
	); qErr == nil {
		hasCol := rows.Next()
		_ = rows.Close()
		if hasCol {
			s.hasPgVec = true
			s.pgvecChecked = true
			return true
		}
	}
	_, err := s.data.RWDB().WriteDB(probeCtx).ExecContext(probeCtx,
		`ALTER TABLE memory_visual_vectors ADD COLUMN IF NOT EXISTS embedding vector`,
	)
	if err == nil {
		s.hasPgVec = true
		s.pgvecChecked = true
		return true
	}
	// Only latch permanent false when pgvector extension/type is genuinely absent.
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "type \"vector\" does not exist") || strings.Contains(msg, "extension") {
		s.hasPgVec = false
		s.pgvecChecked = true
	}
	return false
}

// UpsertVisualVector stores a cross-modal embedding for one visual memory fact.
func (s *CrossModalVectorStore) UpsertVisualVector(
	ctx context.Context,
	factID, userID, agentID, artifactID, statement string,
	vec []float32,
) error {
	if s == nil || s.data == nil || s.data.RWDB() == nil {
		return nil
	}
	factID = strings.TrimSpace(factID)
	userID = strings.TrimSpace(userID)
	if factID == "" || userID == "" || len(vec) == 0 {
		return nil
	}
	embJSON, err := json.Marshal(vec)
	if err != nil {
		return err
	}
	metaJSON := biz.MergeFactMetadataJSON("", biz.FactMetadataEnvelope{
		SchemaVersion: 1,
		Modality:      biz.MemoryModalityImage,
		Domain:        biz.MemoryDomainMultimodal,
		Media:         []biz.MediaAttachmentMeta{{ArtifactID: strings.TrimSpace(artifactID), Type: "image", Index: 0}},
	})
	now := time.Now().UTC().Format(time.RFC3339)

	if s.ensurePgVectorColumn(ctx) {
		vecLit := formatPGVectorLiteral(vec)
		_, err = s.data.RWDB().WriteDB(ctx).ExecContext(ctx, `
			INSERT INTO memory_visual_vectors
				(fact_id, user_id, agent_id, artifact_id, statement, metadata_json, model_id, embedding_json, embedding, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::vector, $10)
			ON CONFLICT (fact_id) DO UPDATE SET
				user_id = EXCLUDED.user_id,
				agent_id = EXCLUDED.agent_id,
				artifact_id = EXCLUDED.artifact_id,
				statement = EXCLUDED.statement,
				metadata_json = EXCLUDED.metadata_json,
				model_id = EXCLUDED.model_id,
				embedding_json = EXCLUDED.embedding_json,
				embedding = EXCLUDED.embedding,
				updated_at = EXCLUDED.updated_at`,
			factID, userID, strings.TrimSpace(agentID), strings.TrimSpace(artifactID),
			strings.TrimSpace(statement), metaJSON, s.modelID, string(embJSON), vecLit, now,
		)
		return err
	}

	q := s.data.Dialect().RenumberPlaceholders(`
		INSERT INTO memory_visual_vectors
			(fact_id, user_id, agent_id, artifact_id, statement, metadata_json, model_id, embedding_json, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (fact_id) DO UPDATE SET
			user_id = excluded.user_id,
			agent_id = excluded.agent_id,
			artifact_id = excluded.artifact_id,
			statement = excluded.statement,
			metadata_json = excluded.metadata_json,
			model_id = excluded.model_id,
			embedding_json = excluded.embedding_json,
			updated_at = excluded.updated_at`)
	_, err = s.data.RWDB().WriteDB(ctx).ExecContext(ctx, q,
		factID, userID, strings.TrimSpace(agentID), strings.TrimSpace(artifactID),
		strings.TrimSpace(statement), metaJSON, s.modelID, string(embJSON), now,
	)
	return err
}

// SearchVisualVectors executes filter-then-rank cross-modal similarity search
// strictly bounded to userID (and agentID when non-empty).
func (s *CrossModalVectorStore) SearchVisualVectors(
	ctx context.Context,
	userID, agentID string,
	queryVec []float32,
	topK int,
) ([]biz.CrossModalVectorHit, error) {
	if s == nil || s.data == nil || s.data.RWDB() == nil {
		return nil, nil
	}
	userID = strings.TrimSpace(userID)
	if userID == "" || len(queryVec) == 0 {
		return nil, nil
	}
	if topK <= 0 {
		topK = 8
	}
	agentID = strings.TrimSpace(agentID)

	if s.ensurePgVectorColumn(ctx) {
		hits, err := s.searchPgVector(ctx, userID, agentID, queryVec, topK)
		if err == nil {
			return hits, nil
		}
		s.lg.Warn("pgvector visual search failed, falling back to scoped json cosine", loggateway.Err(err))
	}
	return s.searchJSONCosine(ctx, userID, agentID, queryVec, topK)
}

func (s *CrossModalVectorStore) searchPgVector(
	ctx context.Context,
	userID, agentID string,
	queryVec []float32,
	topK int,
) ([]biz.CrossModalVectorHit, error) {
	vecLit := formatPGVectorLiteral(queryVec)
	clauses := []string{"user_id = $2", "embedding IS NOT NULL", "vector_dims(embedding) = $3"}
	args := []any{vecLit, userID, len(queryVec)}
	if agentID != "" {
		args = append(args, agentID)
		clauses = append(clauses, fmt.Sprintf("(agent_id = $%d OR agent_id = '')", len(args)))
	}
	if s.modelID != "" {
		args = append(args, s.modelID)
		clauses = append(clauses, fmt.Sprintf("(model_id = $%d OR model_id = '')", len(args)))
	}
	args = append(args, topK)
	q := fmt.Sprintf(`SELECT fact_id, artifact_id, statement, metadata_json, 1 - (embedding <=> $1::vector) AS score
			FROM memory_visual_vectors
			WHERE %s
			ORDER BY embedding <=> $1::vector ASC
			LIMIT $%d`, strings.Join(clauses, " AND "), len(args))
	rows, err := s.data.RWDB().ReadDB(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []biz.CrossModalVectorHit
	for rows.Next() {
		var h biz.CrossModalVectorHit
		if err := rows.Scan(&h.FactID, &h.ArtifactID, &h.Statement, &h.Metadata, &h.Score); err != nil {
			return nil, err
		}
		if h.Score > 0 && !math.IsNaN(h.Score) && !math.IsInf(h.Score, 0) {
			out = append(out, h)
		}
	}
	return out, rows.Err()
}

func (s *CrossModalVectorStore) searchJSONCosine(
	ctx context.Context,
	userID, agentID string,
	queryVec []float32,
	topK int,
) ([]biz.CrossModalVectorHit, error) {
	clauses := []string{"user_id = ?"}
	args := []any{userID}
	if agentID != "" {
		clauses = append(clauses, "(agent_id = ? OR agent_id = '')")
		args = append(args, agentID)
	}
	if s.modelID != "" {
		clauses = append(clauses, "(model_id = ? OR model_id = '')")
		args = append(args, s.modelID)
	}
	q := s.data.Dialect().RenumberPlaceholders(`
			SELECT fact_id, artifact_id, statement, metadata_json, embedding_json
			FROM memory_visual_vectors
			WHERE ` + strings.Join(clauses, " AND ") + `
			ORDER BY updated_at DESC
			LIMIT 2000`)
	rows, err := s.data.RWDB().ReadDB(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var scored []biz.CrossModalVectorHit
	for rows.Next() {
		var (
			h       biz.CrossModalVectorHit
			embJSON string
		)
		if err := rows.Scan(&h.FactID, &h.ArtifactID, &h.Statement, &h.Metadata, &embJSON); err != nil {
			return nil, err
		}
		var vec []float32
		if json.Unmarshal([]byte(embJSON), &vec) != nil || len(vec) != len(queryVec) {
			continue
		}
		sim := cosineSimFloat32(queryVec, vec)
		if sim > 0 {
			h.Score = sim
			scored = append(scored, h)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].Score != scored[j].Score {
			return scored[i].Score > scored[j].Score
		}
		return scored[i].FactID < scored[j].FactID
	})
	if len(scored) > topK {
		scored = scored[:topK]
	}
	return scored, nil
}

func formatPGVectorLiteral(vec []float32) string {
	var b strings.Builder
	b.Grow(len(vec)*10 + 2)
	b.WriteByte('[')
	for i, v := range vec {
		if i > 0 {
			b.WriteByte(',')
		}
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			v = 0
		}
		b.WriteString(strconv.FormatFloat(float64(v), 'f', 6, 32))
	}
	b.WriteByte(']')
	return b.String()
}

func cosineSimFloat32(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		fa, fb := float64(a[i]), float64(b[i])
		dot += fa * fb
		na += fa * fa
		nb += fb * fb
	}
	if na <= 0 || nb <= 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

// String ensures clean debug logging without dumping raw vectors.
func (s *CrossModalVectorStore) String() string {
	if s == nil {
		return "<nil>"
	}
	return fmt.Sprintf("CrossModalVectorStore(model=%s)", s.modelID)
}
