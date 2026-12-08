package data

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"aranea-agents/internal/biz"
)

// MemoryCompositeRecallAdapter maps composite recall to biz ports.
type MemoryCompositeRecallAdapter struct {
	data *Data
}

var _ biz.SessionCompositeRecallStore = (*MemoryCompositeRecallAdapter)(nil)

func NewMemoryCompositeRecallAdapter(data *Data) biz.SessionCompositeRecallStore {
	if data == nil {
		return nil
	}
	return &MemoryCompositeRecallAdapter{data: data}
}

func (a *MemoryCompositeRecallAdapter) CompositeSearchMemories(ctx context.Context, agentID, sessionID, userID, query string, limit int32) ([]biz.CompositeRecallStoreRow, error) {
	if a == nil || a.data == nil {
		return nil, nil
	}
	if limit <= 0 {
		limit = 10
	}
	var all []biz.CompositeRecallStoreRow

	// L2 episodes
	l2 := newL2EpisodeRepo(a.data, nil)
	episodes, err := l2.RecallL2Episodes(ctx, agentID, sessionID, userID, query, nil, limit)
	if err == nil {
		for _, raw := range episodes {
			var row map[string]any
			if json.Unmarshal(raw, &row) != nil {
				continue
			}
			title, _ := row["title"].(string)
			summary, _ := row["outcome_summary"].(string)
			score := compositeRowScore(row)
			all = append(all, biz.CompositeRecallStoreRow{
				Layer:   "L2",
				Title:   title,
				Summary: summary,
				Score:   score,
			})
		}
	}

	// L3 facts
	l3 := newL3FactRepo(a.data, nil)
	facts, err := l3.RecallL3Facts(ctx, "agent", agentID, userID, query, nil, limit, 0)
	if err == nil {
		for _, raw := range facts {
			var row map[string]any
			if json.Unmarshal(raw, &row) != nil {
				continue
			}
			stmt, _ := row["statement"].(string)
			score := compositeRowScore(row)
			// P2-04: extract provenance metadata from the raw fact row.
			factID, _ := row["id"].(string)
			srcSess, _ := row["source_session_id"].(string)
			factKind, _ := row["fact_kind"].(string)
			metaJSON, _ := row["metadata_json"].(string)
			var confidence float64
			if v, ok := row["confidence"].(float64); ok {
				confidence = v
			}
			var version int
			if v, ok := row["version"].(float64); ok {
				version = int(v)
			}
			all = append(all, biz.CompositeRecallStoreRow{
				Layer:         "L3",
				Statement:     stmt,
				Score:         score,
				FactID:        factID,
				SourceSession: srcSess,
				Confidence:    confidence,
				Version:       version,
				FactKind:      factKind,
				MetadataJSON:  metaJSON,
			})
		}
	}

	sort.Slice(all, func(i, j int) bool { return all[i].Score > all[j].Score })

	// MMR diversity rerank: push near-duplicates down so the final result
	// covers diverse topics rather than clustering around one theme.
	if len(all) > 1 {
		texts := make([]string, len(all))
		scores := make([]float64, len(all))
		for i, row := range all {
			texts[i] = compositeMMRText(row)
			scores[i] = row.Score
		}
		mmrOrder := mmrRerankTexts(texts, scores, int(limit), mmrLambda)
		reranked := make([]biz.CompositeRecallStoreRow, 0, len(mmrOrder))
		for _, idx := range mmrOrder {
			reranked = append(reranked, all[idx])
		}
		all = reranked
	}

	if len(all) > int(limit) {
		all = all[:limit]
	}
	return all, nil
}

// mmrLambda controls the relevance-vs-diversity trade-off in composite MMR
// rerank. 0.7 = 70% relevance weight + 30% diversity penalty.
const mmrLambda = 0.7

// compositeRowScore prefers the annotated query-relevance scores.total over
// static importance so L2/L3 composite ranking preserves recall relevance.
func compositeRowScore(row map[string]any) float64 {
	if sc, ok := row["scores"].(map[string]any); ok {
		if total, ok := sc["total"].(float64); ok && total > 0 {
			return total
		}
	}
	if imp, ok := row["importance"].(float64); ok {
		return imp
	}
	return 0
}

// compositeMMRText builds the text used for MMR similarity comparison.
func compositeMMRText(row biz.CompositeRecallStoreRow) string {
	if row.Layer == "L2" {
		return strings.TrimSpace(row.Title + " " + row.Summary)
	}
	return strings.TrimSpace(row.Statement)
}
