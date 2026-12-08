package data

import (
	"context"
	"sort"
	"strings"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/pkg/loggateway"
)

func (r *l3FactRepo) RecallL3Facts(ctx context.Context, scopeType, scopeID, userID, query string, queryEmbedding []float32, limit int32, minScore float64) ([][]byte, error) {

	if r.vectorStore != nil && len(queryEmbedding) > 0 {
		return r.recallL3WithVectorStore(ctx, scopeType, scopeID, userID, query, queryEmbedding, limit, minScore)
	}
	if r.shouldUseBruteForce(ctx, scopeType, scopeID, userID, queryEmbedding) {
		return r.recallL3FactsBruteForce(ctx, scopeType, scopeID, userID, query, queryEmbedding, limit, minScore)
	}
	return r.recallL3Facts(ctx, scopeType, scopeID, userID, query, queryEmbedding, limit, minScore)
}

// shouldUseBruteForce reports that the active fact count is small enough to
// score in-process. Callers must already have ruled out the vector+RRF path.
func (r *l3FactRepo) shouldUseBruteForce(ctx context.Context, scopeType, scopeID, userID string, _ []float32) bool {
	clauses := []string{"status = 'active'", "deleted_at = ''", "valid_until = ''", factPIIGateClause}
	args := []any{}
	if scopeType != "" {
		clauses = append(clauses, "scope_type = ?")
		args = append(args, scopeType)
	}
	if scopeID != "" {
		clauses = append(clauses, "scope_id = ?")
		args = append(args, scopeID)
	}
	if userID != "" {
		clauses = append(clauses, "user_id = ?")
		args = append(args, userID)
	}
	where := " WHERE " + strings.Join(clauses, " AND ")
	var count int
	if err := queryRowScan(ctx, r.data.RWDB().ReadDB(ctx), r.data.Dialect().RenumberPlaceholders("SELECT COUNT(*) FROM memory_facts"+where), args, &count); err != nil {
		return false
	}
	threshold := r.bruteForceThreshold
	if threshold <= 0 {
		threshold = biz.DefaultFactBruteForceThreshold
	}

	return count <= threshold
}

// recallL3FactsBruteForce scores the bounded active fact set in-process
// (keyword / importance / recency / optional local cosine). SQL LIMIT is the
// brute-force threshold. embedding_blob is loaded only when the caller
// supplied a query vector and there is no pgvector path.
func (r *l3FactRepo) recallL3FactsBruteForce(ctx context.Context, scopeType, scopeID, userID, query string, queryEmbedding []float32, limit int32, minScore float64) ([][]byte, error) {
	lim := int(limit)
	if lim <= 0 {
		lim = 10
	}
	threshold := r.bruteForceThreshold
	if threshold <= 0 {
		threshold = biz.DefaultFactBruteForceThreshold
	}
	clauses := []string{"status = 'active'", "deleted_at = ''", "valid_until = ''", factPIIGateClause}
	args := []any{}
	if scopeType != "" {
		clauses = append(clauses, "scope_type = ?")
		args = append(args, scopeType)
	}
	if scopeID != "" {
		clauses = append(clauses, "scope_id = ?")
		args = append(args, scopeID)
	}
	if userID != "" {
		clauses = append(clauses, "user_id = ?")
		args = append(args, userID)
	}
	where := " WHERE " + strings.Join(clauses, " AND ")
	includeBlob := len(queryEmbedding) > 0
	q := sqlFactSelectSQL(includeBlob) + where + ` LIMIT ?`
	args = append(args, threshold)
	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, r.data.Dialect().RenumberPlaceholders(q), args...)
	if err != nil {
		return nil, entErrToBizErr(err, "MEMORY_L3")
	}
	scored := scoreFactRows(ctx, r.data.factCipher, rows, tokenizeQuery(query), queryEmbedding, nil, 0, time.Now().UTC())
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, entErrToBizErr(err, "MEMORY_L3")
	}

	now := time.Now().UTC()
	extra, err := r.ftsExtraCandidates(ctx, scopeType, scopeID, userID, query, queryEmbedding, scoredFactIDs(scored), 0, now)
	if err != nil {
		return nil, err
	}
	scored = append(scored, extra...)
	trgmExtra, err := r.trgmExtraCandidates(ctx, scopeType, scopeID, userID, query, queryEmbedding, scoredFactIDs(scored), 0, now)
	if err != nil {
		return nil, err
	}
	scored = append(scored, trgmExtra...)
	return r.finalizeScoredFacts(query, scored, lim, minScore, false), nil
}

// finalizeScoredFacts sorts, applies the adaptive minScore floor, batch-reranks
// BEFORE final top-K truncation (so neural cross-encoders can promote strong
// candidates outside the initial top-lim), folds same-slot conflicting facts
// (NeurIPS 2026 obsolete-fact interference mitigation) unless historical/superseded
// facts were explicitly requested, truncates to lim, and annotates score breakdowns.
func (r *l3FactRepo) finalizeScoredFacts(query string, scored []scoredFact, lim int, minScore float64, includeSuperseded bool) [][]byte {
	sort.Slice(scored, func(i, j int) bool { return scored[i].score > scored[j].score })
	if minScore > 0 && len(scored) > 0 {
		eff := biz.AdaptiveRecallMinScore(minScore, scored[0].score)
		kept := make([]scoredFact, 0, len(scored))
		for _, s := range scored {
			if s.score >= eff {
				kept = append(kept, s)
			}
		}
		scored = kept
	}
	// Pre-truncation rerank window: score up to max(lim*3, 24) candidates in
	// one batch before cutting to lim so true cross-encoders can rescue hits.
	rerankPool := lim * 3
	if rerankPool < 24 {
		rerankPool = 24
	}
	if len(scored) > rerankPool {
		scored = scored[:rerankPool]
	}
	passages := make([]string, len(scored))
	for i, s := range scored {
		passages[i] = factPassage(s.stmt, s.details)
	}
	applyCrossEncoderRerankToFactScored(r.data.Reranker(), query, scored, passages)
	sort.Slice(scored, func(i, j int) bool { return scored[i].score > scored[j].score })

	// NeurIPS 2026 "Obsolete Facts in Agent Memory" guard: unless the query asks
	// for historical evolution or explicitly includes superseded rows (e.g.
	// memory_timeline / StateMem temporal queries), keep only the highest-ranked
	// fact per governed preference slot so competing versions do not co-appear.
	if !includeSuperseded {
		qa := biz.AnalyzeEvalQuery(query, time.Now().UTC())
		if !qa.Historical && !qa.Chronological {
			scored = collapseConflictingSlotFacts(scored)
		}
	}
	if len(scored) > lim {
		scored = scored[:lim]
	}
	out := make([][]byte, 0, len(scored))
	for _, s := range scored {
		out = append(out, annotateFactScores(s.raw, s.breakdown))
	}
	return out
}

func (r *l3FactRepo) recallL3Facts(ctx context.Context, scopeType, scopeID, userID, query string, queryEmbedding []float32, limit int32, minScore float64) ([][]byte, error) {
	lim := int(limit)
	if lim <= 0 {
		lim = 10
	}
	pool := l3RecallCandidatePool
	if pool < lim {
		pool = lim
	}
	clauses := []string{"status = 'active'", "deleted_at = ''", "valid_until = ''", factPIIGateClause}
	args := []any{}
	if scopeType != "" {
		clauses = append(clauses, "scope_type = ?")
		args = append(args, scopeType)
	}
	if scopeID != "" {
		clauses = append(clauses, "scope_id = ?")
		args = append(args, scopeID)
	}
	if userID != "" {
		clauses = append(clauses, "user_id = ?")
		args = append(args, userID)
	}
	where := " WHERE " + strings.Join(clauses, " AND ")
	includeBlob := len(queryEmbedding) > 0
	q := sqlFactSelectSQL(includeBlob) + where + ` ORDER BY COALESCE(NULLIF(valid_from, ''), created_at) DESC LIMIT ?`
	args = append(args, pool)
	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, r.data.Dialect().RenumberPlaceholders(q), args...)
	if err != nil {
		return nil, entErrToBizErr(err, "MEMORY_L3")
	}
	scored := scoreFactRows(ctx, r.data.factCipher, rows, tokenizeQuery(query), queryEmbedding, nil, 0, time.Now().UTC())
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, entErrToBizErr(err, "MEMORY_L3")
	}
	ftsLimit := l3FTSLargeLimit
	if ftsLimit < lim {
		ftsLimit = lim
	}
	now := time.Now().UTC()

	extra, err := r.ftsExtraCandidatesAt(ctx, scopeType, scopeID, userID, query, queryEmbedding, scoredFactIDs(scored), 0, now, ftsLimit)
	if err != nil {
		return nil, err
	}
	scored = append(scored, extra...)
	trgmExtra, err := r.trgmExtraCandidatesAt(ctx, scopeType, scopeID, userID, query, queryEmbedding, scoredFactIDs(scored), 0, now, ftsLimit)
	if err != nil {
		return nil, err
	}
	scored = append(scored, trgmExtra...)
	return r.finalizeScoredFacts(query, scored, lim, minScore, false), nil
}

func (r *l3FactRepo) recallL3WithVectorStore(ctx context.Context, scopeType, scopeID, userID, query string, queryEmbedding []float32, limit int32, minScore float64) ([][]byte, error) {
	lim := int(limit)
	if lim <= 0 {
		lim = 10
	}
	pool := l3RecallCandidatePool
	if pool < lim {
		pool = lim
	}
	vecHits, err := searchRecallVectors(ctx, r.vectorStore, queryEmbedding, pool, l3VectorFilter(userID))
	if err != nil {

		r.data.lg.Warn("L3 vector search failed, degrading to FTS/recency recall",
			loggateway.StepID("memory.l3_vector_search"),
			loggateway.Err(err))
		vecHits = nil
	}

	ftsIDs := r.ftsCandidateIDs(ctx, scopeType, scopeID, userID, query, pool)
	trgmIDs := r.trgmCandidateIDs(ctx, scopeType, scopeID, userID, query, pool)
	vecIDs := make([]string, 0, len(vecHits))
	hitMap := make(map[string]float64, len(vecHits))
	for _, h := range vecHits {
		vecIDs = append(vecIDs, h.ID)
		hitMap[h.ID] = h.Score
	}
	candidates := uniqueIDs(vecIDs, ftsIDs, trgmIDs)
	if len(candidates) == 0 {
		return r.recallL3Facts(ctx, scopeType, scopeID, userID, query, queryEmbedding, limit, minScore)
	}

	// Scope-filter every leg BEFORE fusing and truncating. Without a user
	// filter the vector leg is a global top-K over a shared table; fusing it
	// first and cutting to pool let out-of-scope vector IDs evict this
	// scope's own FTS/trigram candidates, which the SQL filter then dropped.
	includeBlob := len(queryEmbedding) > 0
	rows, err := r.queryFactRowsByIDs(ctx, candidates, scopeType, scopeID, userID, includeBlob)
	if err != nil {
		return nil, entErrToBizErr(err, "MEMORY_L3")
	}
	scored := scoreFactRows(ctx, r.data.factCipher, rows, tokenizeQuery(query), queryEmbedding, hitMap, 0, time.Now().UTC())
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, entErrToBizErr(err, "MEMORY_L3")
	}
	if len(scored) == 0 {
		// Every candidate fell outside the scope (stale or foreign vector
		// rows): recency recall still finds this scope's facts.
		return r.recallL3Facts(ctx, scopeType, scopeID, userID, query, queryEmbedding, limit, minScore)
	}

	inScope := scoredFactIDs(scored)
	rrfScores, fusedOrder := rrfFuseRanked(l3RRFK, keepInSet(vecIDs, inScope), keepInSet(ftsIDs, inScope), keepInSet(trgmIDs, inScope))
	if len(fusedOrder) > pool {
		fusedOrder = fusedOrder[:pool]
	}
	keep := make(map[string]struct{}, len(fusedOrder))
	for _, id := range fusedOrder {
		keep[id] = struct{}{}
	}
	kept := scored[:0]
	for _, s := range scored {
		if _, ok := keep[s.id]; ok {
			s.breakdown.RRF = rrfScores[s.id]
			kept = append(kept, s)
		}
	}
	return r.finalizeScoredFacts(query, kept, lim, minScore, false), nil
}

// l3VectorFilter maps an L3 recall scope onto vector_embeddings meta.
func l3VectorFilter(userID string) map[string]string {
	if userID == "" {
		return nil
	}
	return map[string]string{"user_id": userID}
}

// RecallL3FactsFiltered implements biz.SessionL3FilteredRecallStore: pushes
// down scope_type/scope_id, fact_kind prefix (hitting idx_memory_facts_code_kind),
// and normalized repo predicates into both SQL and pgvector metadata filtering
// so non-coding workspace facts or other repos cannot evict coding memories.
func (r *l3FactRepo) RecallL3FactsFiltered(ctx context.Context, q biz.L3RecallQuery) ([][]byte, error) {
	prefix := strings.TrimSpace(q.FactKindPrefix)
	repo := biz.NormalizeLogicalRepoID(q.CodeRepo)
	if prefix == "" && repo == "" && !q.IncludeSuperseded {
		return r.RecallL3Facts(ctx, q.ScopeType, q.ScopeID, q.UserID, q.Query, q.QueryEmbedding, q.Limit, q.MinScore)
	}
	lim := int(q.Limit)
	if lim <= 0 {
		lim = 10
	}
	pool := l3RecallCandidatePool
	if pool < lim*3 {
		pool = lim * 3
	}

	// 1. Optional pgvector similarity leg + FTS/Trigram lexical legs with RRF
	// so older high-similarity fixes are never evicted by updated_at DESC.
	hitMap := map[string]float64{}
	var vecRanked []string
	if r.vectorStore != nil && len(q.QueryEmbedding) > 0 {
		filter := map[string]string{}
		if q.UserID != "" {
			filter["user_id"] = q.UserID
		} else if q.ScopeType != "" && q.ScopeID != "" {
			filter["scope_type"] = q.ScopeType
			filter["scope_id"] = q.ScopeID
		}
		if repo != "" {
			filter["repo"] = repo
		}
		if len(filter) == 0 {
			filter = nil
		}
		if hits, err := searchRecallVectors(ctx, r.vectorStore, q.QueryEmbedding, pool, filter); err == nil {
			for _, h := range hits {
				hitMap[h.ID] = h.Score
				vecRanked = append(vecRanked, h.ID)
			}
		}
	}
	var ftsRanked, trgmRanked []string
	if strings.TrimSpace(q.Query) != "" && r.data.Dialect().IsPostgres() {
		ftsRanked = r.ftsCandidateIDsWithHistory(ctx, q.ScopeType, q.ScopeID, q.UserID, q.Query, pool, q.IncludeSuperseded)
		trgmRanked = r.trgmCandidateIDsWithHistory(ctx, q.ScopeType, q.ScopeID, q.UserID, q.Query, pool, q.IncludeSuperseded)
	}
	rrfScores, fusedIDs := rrfFuseRanked(l3RRFK, vecRanked, ftsRanked, trgmRanked)

	// 2. Scoped SQL query directly leveraging idx_memory_facts_code_kind and repo filter.
	// When IncludeSuperseded is true (StateMem temporal query), include superseded
	// historical rows (valid_until != '') so past-tense/as-of queries resolve cleanly.
	var clauses []string
	if q.IncludeSuperseded {
		clauses = []string{"status IN ('active','superseded')", "deleted_at = ''", factPIIGateClause}
	} else {
		clauses = []string{"status = 'active'", "deleted_at = ''", "valid_until = ''", factPIIGateClause}
	}
	args := []any{}
	if q.ScopeType != "" {
		clauses = append(clauses, "scope_type = ?")
		args = append(args, q.ScopeType)
	}
	if q.ScopeID != "" {
		clauses = append(clauses, "scope_id = ?")
		args = append(args, q.ScopeID)
	}
	if q.UserID != "" {
		clauses = append(clauses, "user_id = ?")
		args = append(args, q.UserID)
	}
	if prefix != "" {
		clauses = append(clauses, "fact_kind LIKE ?")
		args = append(args, prefix+"%")
	}
	if repo != "" {
		if r.data.Dialect().IsPostgres() {
			clauses = append(clauses, "(metadata_json::jsonb -> 'code' ->> 'repo' = ? OR metadata_json::jsonb -> 'code' ->> 'repo' IS NULL OR metadata_json::jsonb -> 'code' ->> 'repo' = '')")
			args = append(args, repo)
		} else {
			clauses = append(clauses, "(lower(metadata_json) LIKE ? OR lower(metadata_json) NOT LIKE '%\"repo\":%')")
			args = append(args, `%"repo":"`+strings.ToLower(repo)+`"%`)
		}
	}
	where := " WHERE " + strings.Join(clauses, " AND ")
	includeBlob := len(q.QueryEmbedding) > 0
	sqlQ := sqlFactSelectSQL(includeBlob) + where + ` ORDER BY updated_at DESC LIMIT ?`
	recencyArgs := append(append([]any(nil), args...), pool*2)
	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, r.data.Dialect().RenumberPlaceholders(sqlQ), recencyArgs...)
	if err != nil {
		return nil, entErrToBizErr(err, "MEMORY_L3")
	}
	now := time.Now().UTC()
	qTokens := tokenizeQuery(q.Query)
	scored := scoreFactRows(ctx, r.data.factCipher, rows, qTokens, q.QueryEmbedding, hitMap, 0, now)
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, entErrToBizErr(err, "MEMORY_L3")
	}

	// 3. Explicitly fetch any vector/FTS/trigram fused candidates that fell
	// outside the recent updated_at DESC window so older high-relevance fixes
	// are never silently evicted.
	if len(fusedIDs) > 0 {
		seenScored := make(map[string]struct{}, len(scored))
		for _, sf := range scored {
			seenScored[sf.id] = struct{}{}
		}
		var missingIDs []string
		for _, id := range fusedIDs {
			if _, ok := seenScored[id]; !ok {
				missingIDs = append(missingIDs, id)
			}
		}
		if len(missingIDs) > 0 {
			ph := make([]string, len(missingIDs))
			idArgs := make([]any, 0, len(args)+len(missingIDs))
			idArgs = append(idArgs, args...)
			for i, id := range missingIDs {
				ph[i] = "?"
				idArgs = append(idArgs, id)
			}
			extraSQL := sqlFactSelectSQL(includeBlob) + where + " AND id IN (" + strings.Join(ph, ",") + ")"
			if erows, eerr := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, r.data.Dialect().RenumberPlaceholders(extraSQL), idArgs...); eerr == nil {
				extraScored := scoreFactRows(ctx, r.data.factCipher, erows, qTokens, q.QueryEmbedding, hitMap, 0, now)
				erows.Close()
				scored = append(scored, extraScored...)
			}
		}
	}
	for i := range scored {
		if rrf, ok := rrfScores[scored[i].id]; ok {
			scored[i].breakdown.RRF = rrf
		}
	}
	return r.finalizeScoredFacts(q.Query, scored, lim, q.MinScore, q.IncludeSuperseded), nil
}

// collapseConflictingSlotFacts deduplicates competing versions of the same
// governed preference slot (e.g. "live", "phone", "job", "favorite:color")
// keeping only the highest-ranked entry. Directly mitigates the NeurIPS 2026
// finding ("When Retrieval Is Not Enough: Obsolete Facts in Agent Memory")
// that co-presenting outdated slot facts regresses LLM accuracy even when the
// latest fact is ranked #1.
func collapseConflictingSlotFacts(scored []scoredFact) []scoredFact {
	if len(scored) <= 1 {
		return scored
	}
	seenSlot := make(map[string]struct{}, len(scored))
	out := make([]scoredFact, 0, len(scored))
	for _, s := range scored {
		slot := biz.PreferenceSlotKey(s.stmt)
		if slot == "" {
			out = append(out, s)
			continue
		}
		if _, dup := seenSlot[slot]; dup {
			continue
		}
		seenSlot[slot] = struct{}{}
		out = append(out, s)
	}
	return out
}
