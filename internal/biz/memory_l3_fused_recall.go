package biz

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"sync"
	"time"

	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"
)

const (
	// decayFuseBase is the retained fraction of Total when Decay=0 (no fusion).
	// decayFuseWeight is the additional fraction restored as Decay approaches 1.0.
	// Final Total = Total * (decayFuseBase + decayFuseWeight*Decay).
	// When Decay=1.0 (no forgetting), Total is unchanged (0.7+0.3=1.0).
	// When Decay→0+ (fully forgotten), Total retains 70% of its value.
	decayFuseBase   = 0.7
	decayFuseWeight = 0.3

	// AdaptiveRecallMinScore raises the query-path floor when the top hit
	// is strong: effective = max(configured, top1×ratio). configured <= 0
	// disables filtering (caller-disabled / passive recall).
	adaptiveMinScoreTop1Ratio = 0.6
)

// AdaptiveRecallMinScore returns the effective minScore for a ranked
// candidate list. configured <= 0 disables filtering. Otherwise
// effective = max(configured, top1*adaptiveMinScoreTop1Ratio).
func AdaptiveRecallMinScore(configured, top1 float64) float64 {
	if configured <= 0 {
		return 0
	}
	if top1 > 0 {
		if a := top1 * adaptiveMinScoreTop1Ratio; a > configured {
			return a
		}
	}
	return configured
}

// RecallScoreBreakdown is the component-wise recall ranking for one hit.
type RecallScoreBreakdown struct {
	Keyword      float64
	Vector       float64
	Importance   float64
	Recency      float64
	QualityScore float64
	SessionBoost float64
	CrossEncoder float64
	Decay        float64 // Ebbinghaus reachability R_t in (0,1]; 0 means not computed
	Total        float64
}

// RecallHit is one typed recall result (progressive replacement for raw JSON rows).
type RecallHit struct {
	Layer     string
	ID        string
	Title     string
	Summary   string
	Statement string
	Raw       []byte
	Scores    RecallScoreBreakdown
}

// L3RecallQuery parameters for semantic fact retrieval.
type L3RecallQuery struct {
	ScopeType string
	ScopeID   string
	UserID    string
	Query     string
	Limit     int32
	MinScore  float64
	// Optional structured filter pushdown (P0-2 coding/multimodal isolation).
	FactKindPrefix string
	CodeRepo       string
	// IncludeSuperseded enables StateMem temporal queries ("previously", "before
	// migration", "as of YYYY-MM-DD") to retrieve superseded historical facts.
	IncludeSuperseded bool
	// QueryEmbedding / EmbedAttempted (P0-C, 2026-08-11): preset per-turn
	// embedding from the composite layered path; see L2RecallQuery.
	QueryEmbedding []float32
	EmbedAttempted bool
}

// SessionL3RecallStore is the persistence port for L3 recall (implemented by sessionmemory.Store).
type SessionL3RecallStore interface {
	RecallL3Facts(ctx context.Context, scopeType, scopeID, userID, query string, queryEmbedding []float32, limit int32, minScore float64) ([][]byte, error)
}

// SessionL3FilteredRecallStore is an optional extension implemented by stores
// capable of pushing down fact_kind prefix and structured repo filters into
// SQL and pgvector metadata predicates (preventing top-K eviction).
type SessionL3FilteredRecallStore interface {
	RecallL3FactsFiltered(ctx context.Context, q L3RecallQuery) ([][]byte, error)
}

// SessionL3ScoredRecallStore returns scored L3 hits for fused multi-scope recall.
type SessionL3ScoredRecallStore interface {
	RecallL3Hits(ctx context.Context, scopeType, scopeID, userID, query string, queryEmbedding []float32, limit int32) ([]RecallHit, error)
}

// L3FusedRecallQuery parameters for cross-scope fused L3 recall.
type L3FusedRecallQuery struct {
	Runtime         MemoryRuntimeContext
	Scopes          []string
	Query           string
	Limit           int32
	MinScoreQuery   float64
	MinScorePassive float64
	// QueryEmbedding / EmbedAttempted (P0-C, 2026-08-11): preset per-turn
	// embedding from the composite layered path; see L2RecallQuery.
	QueryEmbedding []float32
	EmbedAttempted bool
}

// MemoryL3Recaller performs query-aware L3 fact recall with optional fused multi-scope ranking.
type MemoryL3Recaller interface {
	RecallFacts(ctx context.Context, q L3RecallQuery) ([][]byte, error)
	RecallFactsFused(ctx context.Context, q L3FusedRecallQuery) ([][]byte, error)
}

// MemoryL3RecallUsecase embeds optional query vectors and delegates rerank to the store.
type MemoryL3RecallUsecase struct {
	store    SessionL3RecallStore
	scored   SessionL3ScoredRecallStore
	embedder EmbeddingService
	lg       loggateway.Logger
}

func NewMemoryL3RecallUsecase(store SessionL3RecallStore, scored SessionL3ScoredRecallStore, embedder EmbeddingService, lg loggateway.Logger) *MemoryL3RecallUsecase {
	if store == nil {
		return nil
	}
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &MemoryL3RecallUsecase{store: store, scored: scored, embedder: embedder, lg: lg}
}

func (uc *MemoryL3RecallUsecase) RecallFacts(ctx context.Context, q L3RecallQuery) ([][]byte, error) {
	if uc == nil || uc.store == nil {
		return nil, nil
	}
	query := strings.TrimSpace(q.Query)
	minScore := q.MinScore
	if query == "" {
		minScore = 0
	}
	var qvec []float32
	switch {
	case q.EmbedAttempted:
		// P0-C: caller already embedded (or attempted) this turn — reuse.
		qvec = q.QueryEmbedding
	case query != "" && uc.embedder != nil:
		// Short timeout: L3 recall is on the LLM critical path. Degrade to
		// non-vector search quickly if embed is slow or misconfigured.
		embedCtx, cancel := context.WithTimeout(ctx, memoryRecallEmbedTimeout)
		vec, err := uc.embedder.Embed(embedCtx, query)
		cancel()
		if err == nil {
			qvec = vec
		} else if uc.lg != nil {
			uc.lg.Warn("L3 recall embed failed, degrading to non-vector search",
				loggateway.StepID("memory.l3_embed_fail"),
				loggateway.Err(err))
		}
	}
	if strings.TrimSpace(q.FactKindPrefix) != "" || strings.TrimSpace(q.CodeRepo) != "" || q.IncludeSuperseded {
		if filtered, ok := uc.store.(SessionL3FilteredRecallStore); ok {
			fq := q
			fq.ScopeType = strings.TrimSpace(q.ScopeType)
			fq.ScopeID = strings.TrimSpace(q.ScopeID)
			fq.UserID = strings.TrimSpace(q.UserID)
			fq.Query = query
			fq.MinScore = minScore
			fq.QueryEmbedding = qvec
			fq.EmbedAttempted = true
			return filtered.RecallL3FactsFiltered(ctx, fq)
		}
	}
	return uc.store.RecallL3Facts(ctx, strings.TrimSpace(q.ScopeType), strings.TrimSpace(q.ScopeID), strings.TrimSpace(q.UserID), query, qvec, q.Limit, minScore)
}

func (uc *MemoryL3RecallUsecase) RecallFactsFused(ctx context.Context, q L3FusedRecallQuery) ([][]byte, error) {
	if uc == nil {
		return nil, nil
	}
	if uc.scored == nil {
		return uc.RecallFacts(ctx, L3RecallQuery{
			ScopeType:      "agent",
			ScopeID:        strings.TrimSpace(q.Runtime.AgentID),
			UserID:         strings.TrimSpace(q.Runtime.UserID),
			Query:          q.Query,
			Limit:          q.Limit,
			MinScore:       EffectiveL3MinScore(MemoryRuntimePolicy{L3MinScoreQuery: q.MinScoreQuery, L3MinScorePassive: q.MinScorePassive}, q.Query),
			QueryEmbedding: q.QueryEmbedding,
			EmbedAttempted: q.EmbedAttempted,
		})
	}
	query := strings.TrimSpace(q.Query)
	minScore := q.MinScorePassive
	if query != "" {
		minScore = q.MinScoreQuery
	}
	var qvec []float32
	switch {
	case q.EmbedAttempted:
		// P0-C: caller already embedded (or attempted) this turn — reuse.
		qvec = q.QueryEmbedding
	case query != "" && uc.embedder != nil:
		// Short timeout: L3 fused recall is on the LLM critical path.
		// Degrade to non-vector search quickly if embed is slow or misconfigured.
		embedCtx, cancel := context.WithTimeout(ctx, memoryRecallEmbedTimeout)
		vec, err := uc.embedder.Embed(embedCtx, query)
		cancel()
		if err == nil {
			qvec = vec
		} else if uc.lg != nil {
			uc.lg.Warn("L3 fused recall embed failed, degrading to non-vector search",
				loggateway.StepID("memory.l3_fused_embed_fail"),
				loggateway.Err(err))
		}
	}
	lim := int(q.Limit)
	if lim <= 0 {
		lim = 12
	}
	if lim > maxL3RecallLimit {
		lim = maxL3RecallLimit
	}
	perScope := int32(lim * 2)
	if perScope < 12 {
		perScope = 12
	}

	targets := L3ScopeTargets(q.Runtime, q.Scopes)
	userID := strings.TrimSpace(q.Runtime.UserID)
	var merged []RecallHit
	if len(targets) <= 1 {
		for _, target := range targets {
			hits, err := uc.scored.RecallL3Hits(ctx, target.ScopeType, target.ScopeID, userID, query, qvec, perScope)
			if err != nil {
				return nil, err
			}
			merged = append(merged, hits...)
		}
	} else {
		perTargetHits := make([][]RecallHit, len(targets))
		perTargetErrs := make([]error, len(targets))
		var wg sync.WaitGroup
		for i, target := range targets {
			wg.Add(1)
			go func(idx int, t L3ScopeTarget) {
				defer wg.Done()
				perTargetHits[idx], perTargetErrs[idx] = uc.scored.RecallL3Hits(ctx, t.ScopeType, t.ScopeID, userID, query, qvec, perScope)
			}(i, target)
		}
		wg.Wait()
		for i := range targets {
			if perTargetErrs[i] != nil {
				return nil, perTargetErrs[i]
			}
			merged = append(merged, perTargetHits[i]...)
		}
	}
	// Fuse Ebbinghaus decay factor into Total before ranking. When Decay > 0,
	// Total is scaled by (0.7 + 0.3*Decay); when Decay == 0 (not computed),
	// Total is unaffected. This down-weights low-reachability (forgotten)
	// memories so they rank lower in fused recall.
	for i := range merged {
		if merged[i].Scores.Decay > 0 {
			merged[i].Scores.Total *= decayFuseBase + decayFuseWeight*merged[i].Scores.Decay
		}
	}
	sort.Slice(merged, func(i, j int) bool {
		return merged[i].Scores.Total > merged[j].Scores.Total
	})

	// P1-2a（2026-08-21）自适应阈值：仅查询路径；top1 强时抬高有效 minScore。
	// 空查询已把 minScore 置 0，AdaptiveRecallMinScore 因此关闭过滤。
	var effMinScore float64
	if len(merged) > 0 {
		effMinScore = AdaptiveRecallMinScore(minScore, merged[0].Scores.Total)
	}

	seen := make(map[string]struct{})
	out := make([][]byte, 0, lim)
	survivingIDs := make([]string, 0, lim)
	for _, hit := range merged {
		if effMinScore > 0 && hit.Scores.Total < effMinScore {
			continue
		}
		key := strings.TrimSpace(hit.ID)
		if key == "" {
			key = strings.ToLower(strings.TrimSpace(hit.Statement))
		}
		if key == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		if strings.TrimSpace(hit.ID) != "" {
			survivingIDs = append(survivingIDs, strings.TrimSpace(hit.ID))
		}
		if len(hit.Raw) > 0 {
			rawCopy := append([]byte(nil), hit.Raw...)
			if hit.Scores.Decay > 0 {
				rawCopy = patchRawHitDecayedTotal(rawCopy, hit.Scores.Total)
			}
			out = append(out, rawCopy)
		}
		if len(out) >= lim {
			break
		}
	}
	// Record recalled_count ONLY for surviving hits after threshold filtering &
	// truncation, eliminating the zombie anti-forgetting loop on raw top-24 noise.
	// Run asynchronously off the TTFT critical path with a bounded timeout.
	if len(survivingIDs) > 0 {
		if rec, ok := uc.scored.(interface {
			RecordRecalledFacts(ctx context.Context, factIDs []string) error
		}); ok {
			idsCopy := append([]string(nil), survivingIDs...)
			bgBase := context.WithoutCancel(ctx)
			safego.Go(bgBase, "memory.l3_record_recalled", func() {
				bgCtx, cancel := context.WithTimeout(bgBase, 5*time.Second)
				defer cancel()
				_ = rec.RecordRecalledFacts(bgCtx, idsCopy)
			})
		}
	}
	return out, nil
}

func patchRawHitDecayedTotal(raw []byte, decayedTotal float64) []byte {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return raw
	}
	sc, ok := m["scores"].(map[string]any)
	if !ok {
		sc = map[string]any{}
		m["scores"] = sc
	}
	sc["total"] = decayedTotal
	if updated, err := json.Marshal(m); err == nil {
		return updated
	}
	return raw
}
