package jobs

import (
	"context"
	"strings"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/compress"
	"aranea-agents/pkg/loggateway"

	"github.com/google/uuid"
)

// LinkedFactSummary pairs a persisted fact ID with its statement so triples
// link ONLY to matching facts instead of forming a noisy Cartesian clique.
type LinkedFactSummary struct {
	ID        string
	Statement string
}

// PersistExtractedTriples writes V3 co-extracted entity-relation triples into
// the L4 knowledge graph (PathBL4Writer) and links involved entities to their
// backing L3 facts via EntityFactBridgeStore so HippoRAG 2 bipartite PPR can
// traverse Entity <-> Fact edges. Best-effort: never blocks L3 fact writes.
func PersistExtractedTriples(
	ctx context.Context,
	agentID, userID string,
	triples []compress.ExtractedMemoryTriple,
	linkedFactIDs []string,
	l4Writer biz.PathBL4Writer,
	bridge biz.EntityFactBridgeStore,
	lg loggateway.Logger,
) int {
	facts := make([]LinkedFactSummary, 0, len(linkedFactIDs))
	for _, id := range linkedFactIDs {
		if id = strings.TrimSpace(id); id != "" {
			facts = append(facts, LinkedFactSummary{ID: id})
		}
	}
	return PersistExtractedTriplesWithFacts(ctx, agentID, userID, triples, facts, l4Writer, bridge, lg)
}

// PersistExtractedTriplesWithFacts persists V3 triples preserving ValidFrom
// provenance and matching each triple only to relevant facts (via FactIndices
// or subject/object lexical overlap) to prevent Cartesian graph pollution.
func PersistExtractedTriplesWithFacts(
	ctx context.Context,
	agentID, userID string,
	triples []compress.ExtractedMemoryTriple,
	facts []LinkedFactSummary,
	l4Writer biz.PathBL4Writer,
	bridge biz.EntityFactBridgeStore,
	lg loggateway.Logger,
) int {
	if len(triples) == 0 || l4Writer == nil {
		return 0
	}
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	scopeType := "agent"
	scopeID := strings.TrimSpace(agentID)
	if scopeID == "" {
		scopeType = "user"
		scopeID = strings.TrimSpace(userID)
	}
	if scopeID == "" {
		return 0
	}

	userScopedLookup, hasUserLookup := l4Writer.(interface {
		GetEntityByScopeKeyForUser(ctx context.Context, scopeType, scopeID, userID, entityType, nameNormalized string) (biz.L4EntitySnapshot, bool, error)
	})
	resolveOrUpsert := func(name string, conf float64) string {
		norm := strings.ToLower(strings.TrimSpace(name))
		if norm == "" {
			return ""
		}
		if hasUserLookup && strings.TrimSpace(userID) != "" {
			if snap, found, err := userScopedLookup.GetEntityByScopeKeyForUser(ctx, scopeType, scopeID, strings.TrimSpace(userID), "concept", norm); err == nil && found && snap.ID != "" {
				return snap.ID
			}
		} else if snap, found, err := l4Writer.GetEntityByScopeKey(ctx, scopeType, scopeID, "concept", norm); err == nil && found && snap.ID != "" {
			return snap.ID
		}
		id := uuid.NewString()
		if err := l4Writer.UpsertEntity(ctx, biz.L4EntityWrite{
			ID:             id,
			ScopeType:      scopeType,
			ScopeID:        scopeID,
			UserID:         userID,
			EntityType:     "concept",
			Name:           strings.TrimSpace(name),
			NameNormalized: norm,
			Importance:     0.6,
			Confidence:     conf,
		}); err != nil {
			lg.Debug("auto_memory triples: upsert entity failed", loggateway.Str("name", name), loggateway.Err(err))
			return ""
		}
		return id
	}

	matchFactsForTriple := func(tr compress.ExtractedMemoryTriple) []string {
		if len(facts) == 0 {
			return nil
		}
		seen := map[string]struct{}{}
		var matched []string
		add := func(id string) {
			if id == "" {
				return
			}
			if _, ok := seen[id]; ok {
				return
			}
			seen[id] = struct{}{}
			matched = append(matched, id)
		}
		for _, idx := range tr.FactIndices {
			if idx >= 0 && idx < len(facts) {
				add(facts[idx].ID)
			}
		}
		if len(matched) > 0 {
			return matched
		}
		subj := strings.ToLower(strings.TrimSpace(tr.Subject))
		obj := strings.ToLower(strings.TrimSpace(tr.Object))
		hasStatements := false
		for _, f := range facts {
			stmt := strings.ToLower(strings.TrimSpace(f.Statement))
			if stmt == "" {
				continue
			}
			hasStatements = true
			if (subj != "" && strings.Contains(stmt, subj)) || (obj != "" && strings.Contains(stmt, obj)) {
				add(f.ID)
			}
		}
		if len(matched) == 0 && !hasStatements && len(facts) <= 2 {
			// Legacy caller without statements: cap to small turn size to avoid clique explosion.
			for _, f := range facts {
				add(f.ID)
			}
		}
		return matched
	}

	persisted := 0
	for _, tr := range triples {
		if tr.Confidence < 0.55 {
			continue
		}
		tripleText := strings.TrimSpace(tr.Subject) + " " + strings.TrimSpace(tr.Relation) + " " + strings.TrimSpace(tr.Object)
		if drop := biz.EnforceFactUpsertEpistemicGuard(tripleText, "relationship", "auto_memory_triple", "", biz.TrustTierAgentInferred); drop != "" {
			lg.Warn("auto_memory triples: blocked by epistemic guard", loggateway.Str("reason", drop))
			continue
		}
		srcID := resolveOrUpsert(tr.Subject, tr.Confidence)
		dstID := resolveOrUpsert(tr.Object, tr.Confidence)
		if srcID == "" || dstID == "" || srcID == dstID {
			continue
		}
		relType := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(tr.Relation), " ", "_"))
		if relType == "" {
			continue
		}
		if err := l4Writer.UpsertRelation(ctx, biz.L4RelationWrite{
			ScopeType:    scopeType,
			ScopeID:      scopeID,
			SourceID:     srcID,
			TargetID:     dstID,
			RelationType: relType,
			Weight:       tr.Confidence,
			Confidence:   tr.Confidence,
			ValidFrom:    strings.TrimSpace(tr.ValidFrom),
		}); err != nil {
			lg.Debug("auto_memory triples: upsert relation failed", loggateway.Str("relation", relType), loggateway.Err(err))
			continue
		}
		persisted++
		if bridge != nil {
			for _, fid := range matchFactsForTriple(tr) {
				_ = bridge.LinkEntityFact(ctx, srcID, fid, "subject")
				_ = bridge.LinkEntityFact(ctx, dstID, fid, "object")
			}
		}
	}
	return persisted
}
