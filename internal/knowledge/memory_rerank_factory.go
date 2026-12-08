package knowledge

import (
	"os"
	"strings"

	"aranea-agents/internal/biz"
	"aranea-agents/pkg/loggateway"

	"trpc.group/trpc-go/trpc-agent-go/knowledge/reranker/infinity"
)

// NewMemoryReranker creates the biz.Reranker used by memory L2/L3 recall.
//
// If KRATOS_MEMORY_RERANKER is set to infinity and KRATOS_MEMORY_RERANKER_BASE_URL
// (or INFINITY_RERANK_ENDPOINT) is configured, it directly wires the Infinity
// cross-encoder (e.g. DGX Spark bge-reranker-v2-m3). Otherwise for cohere/infinity
// it wraps the Knowledge module's reranker factory (KRATOS_KNOWLEDGE_RERANKER /
// Cohere / Infinity env) via KnowledgeRerankerAdapter. Falls back to
// CrossEncoderReranker (bigram Jaccard) when unset or unavailable.
func NewMemoryReranker(lg loggateway.Logger) biz.Reranker {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	backend := strings.ToLower(strings.TrimSpace(os.Getenv("KRATOS_MEMORY_RERANKER")))
	switch backend {
	case "infinity":
		if base := firstNonEmptyEnv("KRATOS_MEMORY_RERANKER_BASE_URL", "INFINITY_RERANK_ENDPOINT"); base != "" {
			ep := strings.TrimRight(base, "/")
			if !strings.HasSuffix(ep, "/rerank") {
				ep += "/rerank"
			}
			opts := []infinity.Option{infinity.WithEndpoint(ep)}
			if key := firstNonEmptyEnv("KRATOS_MEMORY_RERANKER_API_KEY", "INFINITY_RERANK_API_KEY"); key != "" {
				opts = append(opts, infinity.WithAPIKey(key))
			}
			if m := firstNonEmptyEnv("KRATOS_MEMORY_RERANKER_MODEL", "INFINITY_RERANK_MODEL"); m != "" {
				opts = append(opts, infinity.WithModel(m))
			}
			r, err := infinity.New(opts...)
			if err != nil {
				lg.Warn("memory infinity reranker init failed, falling back to jaccard",
					loggateway.StepID("knowledge.memory_reranker"), loggateway.Str("endpoint", ep), loggateway.Err(err))
				return biz.NewCrossEncoderReranker()
			}
			lg.Info("memory reranker using direct infinity backend",
				loggateway.StepID("knowledge.memory_reranker"), loggateway.Str("endpoint", ep))
			return NewKnowledgeRerankerAdapter(r, lg)
		}
		fallthrough
	case "cohere":
		r, err := NewRerankerFromEnv()
		if err != nil {
			lg.Warn("memory reranker backend init failed, falling back to jaccard",
				loggateway.StepID("knowledge.memory_reranker"), loggateway.Str("backend", backend), loggateway.Err(err))
			return biz.NewCrossEncoderReranker()
		}
		if r == nil {
			lg.Warn("memory reranker backend returned nil, falling back to jaccard",
				loggateway.StepID("knowledge.memory_reranker"), loggateway.Str("backend", backend))
			return biz.NewCrossEncoderReranker()
		}
		lg.Info("memory reranker using knowledge backend",
			loggateway.StepID("knowledge.memory_reranker"), loggateway.Str("backend", backend))
		return NewKnowledgeRerankerAdapter(r, lg)
	default:
		return biz.NewCrossEncoderReranker()
	}
}

func firstNonEmptyEnv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}
