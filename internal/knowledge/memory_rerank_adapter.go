package knowledge

import (
	"context"
	"strconv"
	"strings"
	"time"

	trpcdoc "trpc.group/trpc-go/trpc-agent-go/knowledge/document"
	trpcreranker "trpc.group/trpc-go/trpc-agent-go/knowledge/reranker"

	"aranea-agents/internal/biz"
	"aranea-agents/pkg/loggateway"
)

// KnowledgeRerankerAdapter wraps a trpc-agent-go knowledge reranker
// to implement both biz.Reranker and biz.BatchReranker used by memory L2/L3 recall.
// ScoreBatch sends all top-N candidate passages in a single HTTP request to
// eliminate N serial round-trips on the hot recall path.
type KnowledgeRerankerAdapter struct {
	reranker trpcreranker.Reranker
	lg       loggateway.Logger
}

// Compile-time checks: KnowledgeRerankerAdapter implements biz.Reranker and biz.BatchReranker.
var (
	_ biz.Reranker      = (*KnowledgeRerankerAdapter)(nil)
	_ biz.BatchReranker = (*KnowledgeRerankerAdapter)(nil)
)

// NewKnowledgeRerankerAdapter creates a new adapter wrapping the given knowledge reranker.
func NewKnowledgeRerankerAdapter(r trpcreranker.Reranker, lg loggateway.Logger) *KnowledgeRerankerAdapter {
	return &KnowledgeRerankerAdapter{reranker: r, lg: lg}
}

func (a *KnowledgeRerankerAdapter) ScoreBatch(ctx context.Context, query string, passages []string) []float64 {
	out := make([]float64, len(passages))
	if len(passages) == 0 {
		return out
	}
	if ctx == nil {
		ctx = context.Background()
	}
	rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	inputs := make([]*trpcreranker.Result, len(passages))
	for i, p := range passages {
		inputs[i] = &trpcreranker.Result{
			Document: &trpcdoc.Document{ID: strconv.Itoa(i), Content: p},
		}
	}
	results, err := a.reranker.Rerank(rctx, &trpcreranker.Query{Text: query}, inputs)
	if err != nil || len(results) == 0 {
		if err != nil && a.lg != nil {
			a.lg.Warn("knowledge batch reranker error, falling back to bilingual lexical",
				loggateway.StepID("knowledge.memory_reranker"), loggateway.Err(err))
		}
		return biz.CrossEncoderReranker{}.ScoreBatch(ctx, query, passages)
	}
	filled := make([]bool, len(passages))
	for idx, res := range results {
		if res == nil {
			continue
		}
		pos := idx
		if res.Document != nil && res.Document.ID != "" {
			if parsed, perr := strconv.Atoi(res.Document.ID); perr == nil && parsed >= 0 && parsed < len(passages) {
				pos = parsed
			}
		}
		if pos >= 0 && pos < len(passages) {
			out[pos] = res.Score
			filled[pos] = true
		}
	}
	for i := range filled {
		if !filled[i] {
			out[i] = biz.CrossEncoderReranker{}.Score(query, passages[i])
		}
	}
	return out
}

func (a *KnowledgeRerankerAdapter) Score(query, passage string) float64 {
	scores := a.ScoreBatch(context.Background(), query, []string{passage})
	if len(scores) == 0 {
		return fallbackJaccard(query, passage)
	}
	return scores[0]
}

// fallbackJaccard computes bigram Jaccard similarity with normalized inputs,
// used when the knowledge reranker is unavailable or errors out.
// Kept as a bigram-only path (no unigram fallback) so CE-error scoring
// stays identical to the former data-layer adapter.
func fallbackJaccard(query, passage string) float64 {
	return bigramJaccard(
		strings.ToLower(strings.TrimSpace(query)),
		strings.ToLower(strings.TrimSpace(passage)),
	)
}

func bigramJaccard(a, b string) float64 {
	if a == "" || b == "" {
		return 0
	}
	ga := wordBigrams(a)
	gb := wordBigrams(b)
	if len(ga) == 0 || len(gb) == 0 {
		return 0
	}
	inter := 0
	for k := range ga {
		if _, ok := gb[k]; ok {
			inter++
		}
	}
	union := len(ga) + len(gb) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

func wordBigrams(text string) map[string]struct{} {
	tokens := strings.Fields(text)
	out := make(map[string]struct{})
	if len(tokens) == 1 {
		out[tokens[0]] = struct{}{}
		return out
	}
	for i := 0; i < len(tokens)-1; i++ {
		out[tokens[i]+" "+tokens[i+1]] = struct{}{}
	}
	return out
}
