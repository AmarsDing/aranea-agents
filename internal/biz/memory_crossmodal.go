package biz

import (
	"context"
	"sort"
	"strings"
	"sync"
)

// CrossModalEmbedder embeds both text and raw image bytes into a single shared
// vector space (e.g. SigLIP2 / BGE-VL / Qwen-VL-Embedding hosted offline on
// DGX Spark). Enables direct text-to-image and image-to-image retrieval without
// synchronous VLM captioning on the search hot path.
type CrossModalEmbedder interface {
	EmbedCrossModalText(ctx context.Context, text string) ([]float32, error)
	EmbedCrossModalImage(ctx context.Context, imgBytes []byte, mime string) ([]float32, error)
	CrossModalModelID() string
}

// CrossModalVectorHit is one visual similarity match returned by a cross-modal
// vector store (strictly scoped by user_id / workspace_id before ranking).
type CrossModalVectorHit struct {
	FactID     string
	ArtifactID string
	Statement  string
	Metadata   string
	Score      float64
}

// CrossModalVectorStore persists and searches image vectors isolated by user
// scope and modality='image'.
type CrossModalVectorStore interface {
	UpsertVisualVector(ctx context.Context, factID, userID, agentID, artifactID, statement string, vec []float32) error
	SearchVisualVectors(ctx context.Context, userID, agentID string, queryVec []float32, topK int) ([]CrossModalVectorHit, error)
}

// CrossModalVectorDeleter is an optional extension to cascade-delete visual
// embeddings when a multimodal memory fact is forgotten or invalidated.
type CrossModalVectorDeleter interface {
	DeleteVisualVector(ctx context.Context, factID string) error
}

// defaultCrossModalMinScore prevents unrelated images from polluting non-visual
// chat turns when SigLIP2 / VL returns low-similarity nearest neighbors.
// Calibrated to 0.12 for SigLIP2 sigmoid-loss cosine geometry (live GB10
// measurements: matching text-image pairs score ~0.15-0.22 while unrelated
// images score ~0.07-0.11; stage-2 CrossModalReranker further refines top-K).
const defaultCrossModalMinScore = 0.12

// DualTrackVisualRecallRequest carries an optional text query, an optional
// query image, and pre-recalled text/caption hits to fuse with cross-modal hits.
type DualTrackVisualRecallRequest struct {
	UserID         string
	AgentID        string
	QueryText      string
	QueryImage     []byte
	QueryImageMime string
	CaptionHits    []MultimodalMemoryHit // text-caption track hits (optional)
	SupportsVision bool
	MinVisualScore float64 // floor for text-to-image / image-to-image vector hits (default 0.22)
	TopK           int
	MaxImages      int
	MaxRunes       int
}

// CrossModalReranker performs optional stage-2 fine-grained visual reranking
// (e.g. Qwen3-VL-Reranker or ColQwen2.5 MaxSim late-interaction) over coarse
// cross-modal candidates to solve dense text / UI screenshot / table detail loss.
type CrossModalReranker interface {
	RerankMultimodalHits(ctx context.Context, queryText string, queryImage []byte, queryImageMime string, hits []MultimodalMemoryHit) ([]MultimodalMemoryHit, error)
}

// VisualPatchEmbedder extracts binary-quantized multi-vector patch/token bitstrings
// for PostgreSQL-native MaxSim late-interaction scoring (V2 Wave C).
type VisualPatchEmbedder interface {
	EmbedVisualPatches(ctx context.Context, imgBytes []byte, mime string) ([]string, error)
	EmbedTextPatches(ctx context.Context, text string) ([]string, error)
	CrossModalModelID() string
}

// CrossModalRecallUsecase orchestrates Phase-4 dual-track multimodal memory:
//   - IndexVisualFact: embeds image bytes directly into the shared cross-modal space
//     and optionally indexes binary-quantized patch vectors for PG MaxSim
//   - SearchDualTrack: fuses caption-text hits, direct cross-modal vector hits,
//     and optional PG binary MaxSim hits via RRF (k=60), optionally refines via
//     stage-2 CrossModalReranker, and returns a MultimodalMemoryCue.
type CrossModalRecallUsecase struct {
	embedder               CrossModalEmbedder
	store                  CrossModalVectorStore
	reranker               CrossModalReranker
	patchEmbedder          VisualPatchEmbedder
	patchStore             VisualPatchStore
	lateInteractionEnabled bool
	bridge                 *MultimodalMemoryBridge
}

// WithVisualReranker attaches an optional stage-2 fine-grained visual reranker.
func (uc *CrossModalRecallUsecase) WithVisualReranker(r CrossModalReranker) *CrossModalRecallUsecase {
	if uc != nil {
		uc.reranker = r
	}
	return uc
}

// WithVisualPatchStore attaches optional binary-quantized patch extraction and
// PostgreSQL MaxSim storage (V2 Wave C). Enables late-interaction scoring unless
// explicitly disabled via WithLateInteractionEnabled(false).
func (uc *CrossModalRecallUsecase) WithVisualPatchStore(pe VisualPatchEmbedder, ps VisualPatchStore) *CrossModalRecallUsecase {
	if uc != nil {
		uc.patchEmbedder = pe
		uc.patchStore = ps
		uc.lateInteractionEnabled = (pe != nil && ps != nil)
	}
	return uc
}

// WithLateInteractionEnabled toggles Stage-1.5 binary MaxSim patch rescoring so
// callers using single-vector encoders (e.g. SigLIP2 without a late-interaction
// patch head) can disable unaligned patch noise explicitly.
func (uc *CrossModalRecallUsecase) WithLateInteractionEnabled(enabled bool) *CrossModalRecallUsecase {
	if uc != nil {
		uc.lateInteractionEnabled = enabled
	}
	return uc
}

// NewCrossModalRecallUsecase builds a dual-track multimodal recall usecase.
// Either embedder or store may be nil — SearchDualTrack degrades gracefully to
// the caption-only track.
func NewCrossModalRecallUsecase(embedder CrossModalEmbedder, store CrossModalVectorStore) *CrossModalRecallUsecase {
	return &CrossModalRecallUsecase{
		embedder: embedder,
		store:    store,
		bridge:   NewMultimodalMemoryBridge(nil, nil),
	}
}

// IndexVisualFact computes an image embedding in the shared cross-modal space
// and upserts it into the scoped visual vector store.
func (uc *CrossModalRecallUsecase) IndexVisualFact(
	ctx context.Context,
	factID, userID, agentID, artifactID, statement string,
	imgBytes []byte,
	mime string,
) error {
	if uc == nil || uc.embedder == nil || uc.store == nil || len(imgBytes) == 0 {
		return nil
	}
	vec, err := uc.embedder.EmbedCrossModalImage(ctx, imgBytes, mime)
	if err != nil || len(vec) == 0 {
		return err
	}
	if err := uc.store.UpsertVisualVector(ctx, factID, userID, agentID, artifactID, statement, vec); err != nil {
		return err
	}
	// Best-effort binary-quantized patch indexing for PG MaxSim late-interaction.
	if uc.lateInteractionEnabled && uc.patchEmbedder != nil && uc.patchStore != nil {
		if bits, perr := uc.patchEmbedder.EmbedVisualPatches(ctx, imgBytes, mime); perr == nil && len(bits) > 0 {
			patches := make([]VisualPatchRecord, len(bits))
			for i, b := range bits {
				patches[i] = VisualPatchRecord{
					FactID:     factID,
					PatchIdx:   i,
					ArtifactID: artifactID,
					ModelID:    uc.patchEmbedder.CrossModalModelID(),
					Bits:       b,
				}
			}
			_ = uc.patchStore.UpsertVisualPatches(ctx, userID, factID, artifactID, uc.patchEmbedder.CrossModalModelID(), patches)
		}
	}
	return nil
}

// SearchDualTrack executes cross-modal retrieval (text-to-image and/or
// image-to-image) in parallel when configured, fuses with caption-text hits
// via Reciprocal Rank Fusion (k=60), and formats a MultimodalMemoryCue.
func (uc *CrossModalRecallUsecase) SearchDualTrack(ctx context.Context, req DualTrackVisualRecallRequest) (MultimodalMemoryCue, []MultimodalMemoryHit, error) {
	if uc == nil {
		return MultimodalMemoryCue{}, nil, nil
	}
	topK := req.TopK
	if topK <= 0 {
		topK = 8
	}

	var textVisHits []CrossModalVectorHit
	var imgVisHits []CrossModalVectorHit

	if uc.embedder != nil && uc.store != nil {
		var wg sync.WaitGroup
		if q := strings.TrimSpace(req.QueryText); q != "" {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if vec, err := uc.embedder.EmbedCrossModalText(ctx, q); err == nil && len(vec) > 0 {
					if hits, serr := uc.store.SearchVisualVectors(ctx, req.UserID, req.AgentID, vec, topK); serr == nil {
						textVisHits = hits
					}
				}
			}()
		}
		if len(req.QueryImage) > 0 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if vec, err := uc.embedder.EmbedCrossModalImage(ctx, req.QueryImage, req.QueryImageMime); err == nil && len(vec) > 0 {
					if hits, serr := uc.store.SearchVisualVectors(ctx, req.UserID, req.AgentID, vec, topK); serr == nil {
						imgVisHits = hits
					}
				}
			}()
		}
		wg.Wait()
	}

	minScore := req.MinVisualScore
	if minScore <= 0 {
		minScore = defaultCrossModalMinScore
	}
	textVisHits = filterCrossModalHitsByMinScore(textVisHits, minScore)
	imgVisHits = filterCrossModalHitsByMinScore(imgVisHits, minScore)
	fused := fuseDualTrackMultimodalHits(req.CaptionHits, textVisHits, imgVisHits, topK)
	if len(fused) == 0 {
		return MultimodalMemoryCue{}, nil, nil
	}
	// Stage-1.5 binary MaxSim late-interaction rescoring (ColQwen/Light-ColQwen2):
	// min-max normalize both coarse RRF and MaxSim into [0, 1] before blending so
	// MaxSim refines fine-grained order without 20-30x scale hijacking over RRF.
	if uc.lateInteractionEnabled && uc.patchEmbedder != nil && uc.patchStore != nil && strings.TrimSpace(req.QueryText) != "" && len(fused) > 1 {
		if qBits, perr := uc.patchEmbedder.EmbedTextPatches(ctx, req.QueryText); perr == nil && len(qBits) > 0 {
			factIDs := make([]string, 0, len(fused))
			for _, h := range fused {
				if h.ID != "" {
					factIDs = append(factIDs, h.ID)
				}
			}
			if scores, serr := uc.patchStore.ScoreFactsMaxSim(ctx, req.UserID, uc.patchEmbedder.CrossModalModelID(), factIDs, qBits); serr == nil && len(scores) > 0 {
				minRRF, maxRRF := fused[0].Score, fused[0].Score
				for _, h := range fused[1:] {
					if h.Score < minRRF {
						minRRF = h.Score
					}
					if h.Score > maxRRF {
						maxRRF = h.Score
					}
				}
				rrfSpan := maxRRF - minRRF
				minMS, maxMS := 1e9, -1e9
				for _, h := range fused {
					if ms, ok := scores[h.ID]; ok {
						if ms < minMS {
							minMS = ms
						}
						if ms > maxMS {
							maxMS = ms
						}
					}
				}
				msSpan := maxMS - minMS
				for i := range fused {
					normRRF := 0.5
					if rrfSpan > 1e-9 {
						normRRF = (fused[i].Score - minRRF) / rrfSpan
					}
					if ms, ok := scores[fused[i].ID]; ok {
						normMS := 0.5
						if msSpan > 1e-9 {
							normMS = (ms - minMS) / msSpan
						} else if ms > 0 {
							normMS = ms
						}
						fused[i].Score = 0.45*normRRF + 0.55*normMS
					} else {
						// Neutral MaxSim prior (0.5) so unpatched caption hits
						// are not artificially crushed below weak patched hits.
						fused[i].Score = 0.45*normRRF + 0.55*0.5
					}
				}
				sort.SliceStable(fused, func(i, j int) bool { return fused[i].Score > fused[j].Score })
			}
		}
	}
	if uc.reranker != nil && len(fused) > 1 {
		if reranked, rerr := uc.reranker.RerankMultimodalHits(ctx, req.QueryText, req.QueryImage, req.QueryImageMime, fused); rerr == nil && len(reranked) > 0 {
			fused = reranked
		}
	}
	cue := uc.bridge.FormatMultimodalMemoryCue(fused, req.SupportsVision, req.MaxImages, req.MaxRunes)
	return cue, fused, nil
}

// DeleteVisualFact removes a visual embedding (and any stored patches) when the owning fact is forgotten.
func (uc *CrossModalRecallUsecase) DeleteVisualFact(ctx context.Context, factID string) error {
	fid := strings.TrimSpace(factID)
	if uc == nil || fid == "" {
		return nil
	}
	if uc.patchStore != nil {
		if pdel, ok := uc.patchStore.(interface {
			DeleteVisualPatches(ctx context.Context, factID string) error
		}); ok {
			_ = pdel.DeleteVisualPatches(ctx, fid)
		}
	}
	if uc.store == nil {
		return nil
	}
	if del, ok := uc.store.(CrossModalVectorDeleter); ok {
		return del.DeleteVisualVector(ctx, fid)
	}
	return nil
}

func filterCrossModalHitsByMinScore(hits []CrossModalVectorHit, minScore float64) []CrossModalVectorHit {
	if len(hits) == 0 || minScore <= 0 {
		return hits
	}
	out := make([]CrossModalVectorHit, 0, len(hits))
	for _, h := range hits {
		if h.Score >= minScore {
			out = append(out, h)
		}
	}
	return out
}

func fuseDualTrackMultimodalHits(
	captionHits []MultimodalMemoryHit,
	textVisHits []CrossModalVectorHit,
	imgVisHits []CrossModalVectorHit,
	limit int,
) []MultimodalMemoryHit {
	const rrfK = 60.0
	type acc struct {
		hit   MultimodalMemoryHit
		score float64
	}
	byKey := map[string]*acc{}
	mergeHit := func(key string, h MultimodalMemoryHit, rank int, weight float64) {
		if key == "" {
			return
		}
		rrf := weight / (rrfK + float64(rank+1))
		if existing, ok := byKey[key]; ok {
			existing.score += rrf
			if existing.hit.Statement == "" && h.Statement != "" {
				existing.hit.Statement = h.Statement
			}
			if existing.hit.MetadataJSON == "" && h.MetadataJSON != "" {
				existing.hit.MetadataJSON = h.MetadataJSON
			}
			return
		}
		byKey[key] = &acc{hit: h, score: rrf}
	}

	for i, h := range captionHits {
		k := strings.TrimSpace(h.ID)
		if k == "" {
			k = "cap:" + strings.TrimSpace(h.Statement)
		}
		mergeHit(k, h, i, 1.0)
	}
	toMM := func(vh CrossModalVectorHit) MultimodalMemoryHit {
		meta := vh.Metadata
		if strings.TrimSpace(meta) == "" && strings.TrimSpace(vh.ArtifactID) != "" {
			meta = MergeFactMetadataJSON("", FactMetadataEnvelope{
				SchemaVersion: 1,
				Modality:      MemoryModalityImage,
				Domain:        MemoryDomainMultimodal,
				Media:         []MediaAttachmentMeta{{ArtifactID: vh.ArtifactID, Type: "image", Index: 0}},
			})
		}
		return MultimodalMemoryHit{
			ID:           vh.FactID,
			FactKind:     FactKindVisualObs,
			Statement:    vh.Statement,
			MetadataJSON: meta,
			Score:        vh.Score,
		}
	}
	for i, vh := range textVisHits {
		k := strings.TrimSpace(vh.FactID)
		if k == "" {
			k = "art:" + strings.TrimSpace(vh.ArtifactID)
		}
		mergeHit(k, toMM(vh), i, 1.1)
	}
	for i, vh := range imgVisHits {
		k := strings.TrimSpace(vh.FactID)
		if k == "" {
			k = "art:" + strings.TrimSpace(vh.ArtifactID)
		}
		mergeHit(k, toMM(vh), i, 1.3)
	}

	list := make([]*acc, 0, len(byKey))
	for _, a := range byKey {
		list = append(list, a)
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].score != list[j].score {
			return list[i].score > list[j].score
		}
		return list[i].hit.ID < list[j].hit.ID
	})
	if len(list) > limit {
		list = list[:limit]
	}
	out := make([]MultimodalMemoryHit, len(list))
	for i, a := range list {
		h := a.hit
		h.Score = a.score
		out[i] = h
	}
	return out
}
