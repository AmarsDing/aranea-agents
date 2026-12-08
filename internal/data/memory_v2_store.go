package data

import (
	"context"
	"encoding/json"
	"math/bits"
	"strings"
	"time"

	"aranea-agents/internal/biz"

	"github.com/google/uuid"
)

// MemorySceneRepo implements biz.MemorySceneStore over memory_scenes (20261347).
type MemorySceneRepo struct {
	data *Data
}

var _ biz.MemorySceneStore = (*MemorySceneRepo)(nil)

func NewMemorySceneRepo(d *Data) *MemorySceneRepo {
	if d == nil {
		return nil
	}
	return &MemorySceneRepo{data: d}
}

func (r *MemorySceneRepo) UpsertScene(ctx context.Context, scopeType, scopeID, userID, agentID string, scene biz.MemoryScene) error {
	if r == nil || r.data == nil || r.data.RWDB() == nil {
		return nil
	}
	topic := strings.TrimSpace(scene.Topic)
	if topic == "" {
		return nil
	}
	sceneID := strings.TrimSpace(scene.SceneID)
	if sceneID == "" {
		sceneID = uuid.NewString()
	}
	if strings.TrimSpace(scopeType) == "" {
		scopeType = "user"
	}
	bulletsJSON, _ := json.Marshal(scene.SummaryBullets)
	entitiesJSON, _ := json.Marshal(scene.EntityIDs)
	factsJSON, _ := json.Marshal(scene.SourceFactIDs)
	epsJSON, _ := json.Marshal(scene.SourceEpisodeIDs)
	now := scene.UpdatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	q := r.data.Dialect().RenumberPlaceholders(`
		INSERT INTO memory_scenes
			(scene_id, scope_type, scope_id, user_id, agent_id, topic, domain, bullets_json, entity_ids_json, source_fact_ids_json, source_episode_ids_json, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (scope_type, scope_id, topic) DO UPDATE SET
			domain = excluded.domain,
			bullets_json = excluded.bullets_json,
			entity_ids_json = excluded.entity_ids_json,
			source_fact_ids_json = excluded.source_fact_ids_json,
			source_episode_ids_json = excluded.source_episode_ids_json,
			updated_at = excluded.updated_at`)
	_, err := r.data.RWDB().WriteDB(ctx).ExecContext(ctx, q,
		sceneID, strings.TrimSpace(scopeType), strings.TrimSpace(scopeID),
		strings.TrimSpace(userID), strings.TrimSpace(agentID),
		topic, string(scene.Domain),
		string(bulletsJSON), string(entitiesJSON), string(factsJSON), string(epsJSON),
		now.UTC().Format(time.RFC3339Nano),
	)
	return err
}

func (r *MemorySceneRepo) GetSceneByTopic(ctx context.Context, scopeType, scopeID, topic string) (biz.MemoryScene, bool, error) {
	if r == nil || r.data == nil || r.data.RWDB() == nil {
		return biz.MemoryScene{}, false, nil
	}
	q := r.data.Dialect().RenumberPlaceholders(`
		SELECT scene_id, topic, domain, bullets_json, entity_ids_json, source_fact_ids_json, source_episode_ids_json, updated_at
		FROM memory_scenes
		WHERE scope_type = ? AND scope_id = ? AND topic = ?
		LIMIT 1`)
	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, q, strings.TrimSpace(scopeType), strings.TrimSpace(scopeID), strings.TrimSpace(topic))
	if err != nil {
		return biz.MemoryScene{}, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return biz.MemoryScene{}, false, rows.Err()
	}
	sc, err := scanMemorySceneRow(rows)
	return sc, err == nil, err
}

func (r *MemorySceneRepo) ListScenes(ctx context.Context, scopeType, scopeID string, limit int) ([]biz.MemoryScene, error) {
	if r == nil || r.data == nil || r.data.RWDB() == nil {
		return nil, nil
	}
	if limit <= 0 {
		limit = 16
	}
	q := r.data.Dialect().RenumberPlaceholders(`
		SELECT scene_id, topic, domain, bullets_json, entity_ids_json, source_fact_ids_json, source_episode_ids_json, updated_at
		FROM memory_scenes
		WHERE scope_type = ? AND scope_id = ?
		ORDER BY updated_at DESC
		LIMIT ?`)
	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, q, strings.TrimSpace(scopeType), strings.TrimSpace(scopeID), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []biz.MemoryScene
	for rows.Next() {
		sc, serr := scanMemorySceneRow(rows)
		if serr != nil {
			return nil, serr
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

func scanMemorySceneRow(rows interface {
	Scan(dest ...any) error
}) (biz.MemoryScene, error) {
	var (
		sc                                               biz.MemoryScene
		domain, bulletsJ, entitiesJ, factsJ, epsJ, updAt string
	)
	if err := rows.Scan(&sc.SceneID, &sc.Topic, &domain, &bulletsJ, &entitiesJ, &factsJ, &epsJ, &updAt); err != nil {
		return biz.MemoryScene{}, err
	}
	sc.Domain = biz.MemoryDomain(domain)
	_ = json.Unmarshal([]byte(bulletsJ), &sc.SummaryBullets)
	_ = json.Unmarshal([]byte(entitiesJ), &sc.EntityIDs)
	_ = json.Unmarshal([]byte(factsJ), &sc.SourceFactIDs)
	_ = json.Unmarshal([]byte(epsJ), &sc.SourceEpisodeIDs)
	if t, err := time.Parse(time.RFC3339Nano, updAt); err == nil {
		sc.UpdatedAt = t
	}
	return sc, nil
}

// EntityFactBridgeRepo implements biz.EntityFactBridgeStore over memory_entity_facts.
type EntityFactBridgeRepo struct {
	data *Data
}

var _ biz.EntityFactBridgeStore = (*EntityFactBridgeRepo)(nil)

func NewEntityFactBridgeRepo(d *Data) *EntityFactBridgeRepo {
	if d == nil {
		return nil
	}
	return &EntityFactBridgeRepo{data: d}
}

func (r *EntityFactBridgeRepo) LinkEntityFact(ctx context.Context, entityID, factID, role string) error {
	entityID = strings.TrimSpace(entityID)
	factID = strings.TrimSpace(factID)
	if r == nil || r.data == nil || r.data.RWDB() == nil || entityID == "" || factID == "" {
		return nil
	}
	weight := 0.85
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "subject", "primary":
		weight = 1.0
	case "object":
		weight = 0.9
	}
	q := r.data.Dialect().RenumberPlaceholders(`
		INSERT INTO memory_entity_facts (entity_id, fact_id, weight, created_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT (entity_id, fact_id) DO UPDATE SET
			weight = CASE WHEN EXCLUDED.weight > memory_entity_facts.weight THEN EXCLUDED.weight ELSE memory_entity_facts.weight END`)
	_, err := r.data.RWDB().WriteDB(ctx).ExecContext(ctx, q, entityID, factID, weight, time.Now().UTC().Format(time.RFC3339Nano))
	return err
}

func (r *EntityFactBridgeRepo) ListFactIDsByEntityIDs(ctx context.Context, entityIDs []string, limitPerEntity int) (map[string][]string, error) {
	out := map[string][]string{}
	if r == nil || r.data == nil || r.data.RWDB() == nil || len(entityIDs) == 0 {
		return out, nil
	}
	if limitPerEntity <= 0 {
		limitPerEntity = 8
	}
	ph := make([]string, 0, len(entityIDs))
	args := make([]any, 0, len(entityIDs)+1)
	for _, eid := range entityIDs {
		eid = strings.TrimSpace(eid)
		if eid == "" {
			continue
		}
		ph = append(ph, "?")
		args = append(args, eid)
	}
	if len(ph) == 0 {
		return out, nil
	}
	args = append(args, limitPerEntity)
	q := r.data.Dialect().RenumberPlaceholders(
		`SELECT entity_id, fact_id FROM (
			SELECT m.entity_id, m.fact_id,
			       ROW_NUMBER() OVER (PARTITION BY m.entity_id ORDER BY m.created_at DESC) AS rn
			FROM memory_entity_facts m
			LEFT JOIN memory_facts f ON f.id = m.fact_id
			WHERE m.entity_id IN (` + strings.Join(ph, ",") + `)
			  AND (f.id IS NULL OR (f.status = 'active' AND f.deleted_at = ''))
		) ranked
		WHERE rn <= ?`,
	)
	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var eid, fid string
		if err := rows.Scan(&eid, &fid); err != nil {
			return out, err
		}
		if len(out[eid]) < limitPerEntity {
			out[eid] = append(out[eid], fid)
		}
	}
	return out, rows.Err()
}

// L4AnyEdgeReinforcerRepo implements memory.L4AnyEdgeReinforcer (REALM ICML 2026)
// by reinforcing any active relation connecting two co-recalled L4 entities
// regardless of relation_type (fixing the RELATED_TO-only mismatch).
type L4AnyEdgeReinforcerRepo struct {
	data *Data
}

func NewL4AnyEdgeReinforcerRepo(d *Data) *L4AnyEdgeReinforcerRepo {
	if d == nil {
		return nil
	}
	return &L4AnyEdgeReinforcerRepo{data: d}
}

func (r *L4AnyEdgeReinforcerRepo) ReinforceAnyActiveRelation(ctx context.Context, nodeA, nodeB string) (bool, error) {
	nodeA = strings.TrimSpace(nodeA)
	nodeB = strings.TrimSpace(nodeB)
	if r == nil || r.data == nil || r.data.RWDB() == nil || nodeA == "" || nodeB == "" || nodeA == nodeB {
		return false, nil
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	q := r.data.Dialect().RenumberPlaceholders(`
		UPDATE memory_relations
		SET weight = CASE WHEN weight + 0.08 > 1.0 THEN 1.0 ELSE weight + 0.08 END,
		    co_activation_count = co_activation_count + 1,
		    last_reinforced_at = ?,
		    updated_at = ?
		WHERE status = 'active' AND deleted_at = ''
		  AND relation_type <> ?
		  AND ((source_id = ? AND target_id = ?) OR (source_id = ? AND target_id = ?))`)
	res, err := r.data.RWDB().WriteDB(ctx).ExecContext(ctx, q, now, now, biz.RelationInhibit, nodeA, nodeB, nodeB, nodeA)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// VisualPatchMaxSimRepo implements biz.VisualPatchStore for binary-quantized
// late-interaction MaxSim scoring over memory_visual_patches (Jina-v4 / ColQwen2.5).
type VisualPatchMaxSimRepo struct {
	data *Data
}

var _ biz.VisualPatchStore = (*VisualPatchMaxSimRepo)(nil)

func NewVisualPatchMaxSimRepo(d *Data) *VisualPatchMaxSimRepo {
	if d == nil {
		return nil
	}
	return &VisualPatchMaxSimRepo{data: d}
}

// DeleteVisualPatches removes all stored binary patches for a forgotten/invalidated fact.
func (r *VisualPatchMaxSimRepo) DeleteVisualPatches(ctx context.Context, factID string) error {
	fid := strings.TrimSpace(factID)
	if r == nil || r.data == nil || r.data.RWDB() == nil || fid == "" {
		return nil
	}
	_, err := r.data.RWDB().WriteDB(ctx).ExecContext(ctx,
		r.data.Dialect().RenumberPlaceholders(`DELETE FROM memory_visual_patches WHERE fact_id = ?`),
		fid,
	)
	return err
}

func (r *VisualPatchMaxSimRepo) UpsertVisualPatches(ctx context.Context, userID, factID, artifactID, modelID string, patches []biz.VisualPatchRecord) error {
	if r == nil || r.data == nil || r.data.RWDB() == nil || strings.TrimSpace(factID) == "" || len(patches) == 0 {
		return nil
	}
	fid := strings.TrimSpace(factID)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	delQ := r.data.Dialect().RenumberPlaceholders(`DELETE FROM memory_visual_patches WHERE fact_id = ?`)
	insQ := r.data.Dialect().RenumberPlaceholders(`
		INSERT INTO memory_visual_patches (fact_id, page_no, patch_idx, user_id, artifact_id, model_id, bits, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (fact_id, page_no, patch_idx) DO UPDATE SET
			user_id = excluded.user_id,
			artifact_id = excluded.artifact_id,
			model_id = excluded.model_id,
			bits = excluded.bits,
			updated_at = excluded.updated_at`)
	return r.data.ExecInTx(ctx, func(txCtx context.Context) error {
		db := r.data.RWDB().WriteDB(txCtx)
		if _, err := db.ExecContext(txCtx, delQ, fid); err != nil {
			return err
		}
		for _, p := range patches {
			if strings.TrimSpace(p.Bits) == "" {
				continue
			}
			if _, err := db.ExecContext(txCtx, insQ,
				fid, p.PageNo, p.PatchIdx,
				strings.TrimSpace(userID), strings.TrimSpace(artifactID),
				strings.TrimSpace(modelID), strings.TrimSpace(p.Bits), now,
			); err != nil {
				return err
			}
		}
		return nil
	})
}

// ScoreFactsMaxSim computes exact normalized binary MaxSim over candidate
// facts' stored bitstring patches:
//
//	MaxSim(Q, D) = (1/|Q|) * sum_{q in Q} max_{d in D} (1 - 2*Hamming(q, d)/dim)
func (r *VisualPatchMaxSimRepo) ScoreFactsMaxSim(ctx context.Context, userID, modelID string, factIDs []string, queryBitVectors []string) (map[string]float64, error) {
	out := map[string]float64{}
	if r == nil || r.data == nil || r.data.RWDB() == nil || len(factIDs) == 0 || len(queryBitVectors) == 0 {
		return out, nil
	}
	qPacked := make([][]uint64, 0, len(queryBitVectors))
	qDims := make([]int, 0, len(queryBitVectors))
	for _, qb := range queryBitVectors {
		packed, dim := packBitString(qb)
		if dim > 0 {
			qPacked = append(qPacked, packed)
			qDims = append(qDims, dim)
		}
	}
	if len(qPacked) == 0 {
		return out, nil
	}
	ph := make([]string, 0, len(factIDs))
	args := make([]any, 0, len(factIDs)+2)
	args = append(args, strings.TrimSpace(userID))
	trimmedModel := strings.TrimSpace(modelID)
	modelClause := ""
	if trimmedModel != "" {
		modelClause = " AND model_id = ?"
		args = append(args, trimmedModel)
	}
	for _, fid := range factIDs {
		fid = strings.TrimSpace(fid)
		if fid == "" {
			continue
		}
		ph = append(ph, "?")
		args = append(args, fid)
	}
	if len(ph) == 0 {
		return out, nil
	}
	q := r.data.Dialect().RenumberPlaceholders(
		`SELECT fact_id, bits FROM memory_visual_patches WHERE user_id = ?` + modelClause + ` AND fact_id IN (` + strings.Join(ph, ",") + `)`,
	)
	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()

	// Track per-fact per-query-token maximum similarity.
	maxPerFact := map[string][]float64{}
	for rows.Next() {
		var fid, bitStr string
		if err := rows.Scan(&fid, &bitStr); err != nil {
			return out, err
		}
		dPacked, dDim := packBitString(bitStr)
		if dDim == 0 {
			continue
		}
		best, ok := maxPerFact[fid]
		if !ok {
			best = make([]float64, len(qPacked))
			for i := range best {
				best[i] = -1.0
			}
			maxPerFact[fid] = best
		}
		for qi, qp := range qPacked {
			if qDims[qi] != dDim {
				continue
			}
			sim := hammingCosineProxy(qp, dPacked, dDim)
			if sim > best[qi] {
				best[qi] = sim
			}
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	for fid, best := range maxPerFact {
		sum := 0.0
		cnt := 0
		for _, v := range best {
			if v > -1.0 {
				sum += v
				cnt++
			}
		}
		if cnt > 0 {
			score := sum / float64(cnt)
			if score < 0 {
				score = 0
			}
			out[fid] = score
		}
	}
	return out, nil
}

// packBitString packs a '0'/'1' bitstring into 64-bit words for fast popcount Hamming distance.
func packBitString(s string) ([]uint64, int) {
	s = strings.TrimSpace(s)
	n := len(s)
	if n == 0 {
		return nil, 0
	}
	words := make([]uint64, (n+63)/64)
	for i := 0; i < n; i++ {
		if s[i] == '1' {
			words[i/64] |= 1 << uint(i%64)
		}
	}
	return words, n
}

// hammingCosineProxy maps Hamming distance in [0, dim] to [-1, 1]: 1 - 2*hd/dim.
func hammingCosineProxy(a, b []uint64, dim int) float64 {
	if dim <= 0 || len(a) != len(b) {
		return 0
	}
	hd := 0
	for i := range a {
		hd += bits.OnesCount64(a[i] ^ b[i])
	}
	return 1.0 - 2.0*float64(hd)/float64(dim)
}
