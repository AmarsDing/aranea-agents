package service

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	bizknowledge "aranea-agents/internal/biz/knowledge"
	"aranea-agents/pkg/auth"
)

func writeKnowledgeErr(w http.ResponseWriter, status int, msg string) {
	writeKnowledgeJSON(w, status, map[string]string{"error": msg})
}

func actorIDFromReq(r *http.Request) string {
	if u, ok := auth.FromContext(r.Context()); ok && u != nil && u.UserID > 0 {
		return strconv.FormatInt(u.UserID, 10)
	}
	return ""
}

// ServeCollectionIngestConfig GET/PUT /v1/knowledge/collections/{id}/ingest-config (A2/B1/E4)
func (s *KnowledgeService) ServeCollectionIngestConfig(w http.ResponseWriter, r *http.Request, collectionID string) {
	if s == nil || s.uc == nil {
		writeKnowledgeErr(w, http.StatusServiceUnavailable, "knowledge service unavailable")
		return
	}
	ctx := r.Context()
	if _, err := s.uc.GetCollection(ctx, collectionID); err != nil {
		writeKnowledgeErr(w, http.StatusNotFound, err.Error())
		return
	}
	switch r.Method {
	case http.MethodGet:
		policy := s.uc.GetCollectionIngestPolicy(ctx, collectionID)
		tiers, _ := s.uc.CountDocumentsByTier(ctx, collectionID)
		writeKnowledgeJSON(w, http.StatusOK, map[string]any{
			"collection_id": collectionID,
			"config": bizknowledge.IngestConfig{
				IncludeDirs:      policy.IncludeDirs,
				ExcludeDirs:      policy.ExcludePrefixes,
				ExcludePatterns:  policy.ExcludePatterns,
				RespectGitignore: &policy.RespectGitignore,
				EnableDataExts:   policy.EnableDataExts,
				EnableImages:     &policy.EnableImages,
				DefaultTier:      policy.DefaultTier,
				TierRules:        policy.TierRules,
				MaxChunksPerDoc:  policy.MaxChunksPerDoc,
			},
			"tier_counts": tiers,
		})
	case http.MethodPut, http.MethodPost:
		var cfg bizknowledge.IngestConfig
		if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
			writeKnowledgeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
			return
		}
		if err := s.uc.UpdateCollectionIngestConfig(ctx, collectionID, cfg); err != nil {
			writeKnowledgeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeKnowledgeJSON(w, http.StatusOK, map[string]any{"ok": true, "config": cfg})
	default:
		writeKnowledgeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// ServePrunePreview POST /v1/knowledge/collections/{id}/prune-preview (A3/E4)
func (s *KnowledgeService) ServePrunePreview(w http.ResponseWriter, r *http.Request, collectionID string) {
	if s == nil || s.uc == nil {
		writeKnowledgeErr(w, http.StatusServiceUnavailable, "knowledge service unavailable")
		return
	}
	ctx := r.Context()
	var cfg bizknowledge.IngestConfig
	var policy bizknowledge.IngestPolicy
	if err := json.NewDecoder(r.Body).Decode(&cfg); err == nil {
		policy = bizknowledge.BuildIngestPolicy(cfg)
	} else {
		policy = s.uc.GetCollectionIngestPolicy(ctx, collectionID)
	}
	res, err := s.uc.PrunePreview(ctx, collectionID, policy)
	if err != nil {
		writeKnowledgeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, res)
}

// ServePruneExecute POST /v1/knowledge/collections/{id}/prune-execute (A3/E4)
func (s *KnowledgeService) ServePruneExecute(w http.ResponseWriter, r *http.Request, collectionID string) {
	if s == nil || s.uc == nil {
		writeKnowledgeErr(w, http.StatusServiceUnavailable, "knowledge service unavailable")
		return
	}
	ctx := r.Context()
	var body struct {
		Confirm bool                      `json:"confirm"`
		Config  *bizknowledge.IngestConfig `json:"config,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !body.Confirm {
		writeKnowledgeErr(w, http.StatusBadRequest, "prune requires confirm=true")
		return
	}
	var policy bizknowledge.IngestPolicy
	if body.Config != nil {
		policy = bizknowledge.BuildIngestPolicy(*body.Config)
	} else {
		policy = s.uc.GetCollectionIngestPolicy(ctx, collectionID)
	}
	res, err := s.uc.PruneExecute(ctx, collectionID, policy)
	if err != nil {
		writeKnowledgeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, res)
}

// ServeRetryPendingVision POST /v1/knowledge/collections/{id}/retry-vision (A4/E2)
func (s *KnowledgeService) ServeRetryPendingVision(w http.ResponseWriter, r *http.Request, collectionID string) {
	if s == nil || s.uc == nil {
		writeKnowledgeErr(w, http.StatusServiceUnavailable, "knowledge service unavailable")
		return
	}
	n, err := s.uc.ResetPendingVisionDocuments(r.Context(), collectionID)
	if err != nil {
		writeKnowledgeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{"reset_count": n})
}

// ServeCollectionLint GET /v1/knowledge/collections/{id}/lint (D6/E2)
func (s *KnowledgeService) ServeCollectionLint(w http.ResponseWriter, r *http.Request, collectionID string) {
	if s == nil || s.uc == nil {
		writeKnowledgeErr(w, http.StatusServiceUnavailable, "knowledge service unavailable")
		return
	}
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 500 {
			limit = n
		}
	}
	rep, err := s.uc.GetCollectionLintReport(r.Context(), collectionID, limit)
	if err != nil {
		writeKnowledgeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, rep)
}

// ServeBatchResolveProposals POST /v1/knowledge/collections/{id}/proposals/batch (D6)
func (s *KnowledgeService) ServeBatchResolveProposals(w http.ResponseWriter, r *http.Request, collectionID string) {
	if s == nil || s.uc == nil {
		writeKnowledgeErr(w, http.StatusServiceUnavailable, "knowledge service unavailable")
		return
	}
	var body struct {
		Kind     string `json:"kind"`
		Decision string `json:"decision"` // approve / dismiss
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeKnowledgeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	n, err := s.uc.BatchResolvePendingProposals(r.Context(), collectionID, body.Kind, body.Decision, actorIDFromReq(r))
	if err != nil {
		writeKnowledgeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{"resolved_count": n})
}

// ServeCollectionGuide GET/PUT /v1/knowledge/collections/{id}/guide (D1)
func (s *KnowledgeService) ServeCollectionGuide(w http.ResponseWriter, r *http.Request, collectionID string) {
	if s == nil || s.uc == nil {
		writeKnowledgeErr(w, http.StatusServiceUnavailable, "knowledge service unavailable")
		return
	}
	switch r.Method {
	case http.MethodGet:
		g, err := s.uc.GetCollectionGuide(r.Context(), collectionID)
		if err != nil {
			writeKnowledgeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeKnowledgeJSON(w, http.StatusOK, map[string]any{"collection_id": collectionID, "guide_markdown": g})
	case http.MethodPut, http.MethodPost:
		var body struct {
			GuideMarkdown string `json:"guide_markdown"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeKnowledgeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		if err := s.uc.UpdateCollectionGuide(r.Context(), collectionID, body.GuideMarkdown, actorIDFromReq(r)); err != nil {
			writeKnowledgeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeKnowledgeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeKnowledgeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// ServeCollectionCatalog GET /v1/knowledge/collections/{id}/catalog (D2)
func (s *KnowledgeService) ServeCollectionCatalog(w http.ResponseWriter, r *http.Request, collectionID string) {
	if s == nil || s.uc == nil {
		writeKnowledgeErr(w, http.StatusServiceUnavailable, "knowledge service unavailable")
		return
	}
	cat, err := s.uc.BuildCollectionCatalog(r.Context(), collectionID, 500)
	if err != nil {
		writeKnowledgeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, cat)
}

// ServeCollectionWikiLog GET /v1/knowledge/collections/{id}/wiki-log (D2/D7)
func (s *KnowledgeService) ServeCollectionWikiLog(w http.ResponseWriter, r *http.Request, collectionID string) {
	if s == nil || s.uc == nil {
		writeKnowledgeErr(w, http.StatusServiceUnavailable, "knowledge service unavailable")
		return
	}
	logs, err := s.uc.ListWikiLogs(r.Context(), collectionID, 50)
	if err != nil {
		writeKnowledgeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{"logs": logs})
}

// ServeCollectionCompile POST /v1/knowledge/collections/{id}/compile (D3/D4)
func (s *KnowledgeService) ServeCollectionCompile(w http.ResponseWriter, r *http.Request, collectionID string) {
	if s == nil || s.uc == nil {
		writeKnowledgeErr(w, http.StatusServiceUnavailable, "knowledge service unavailable")
		return
	}
	var body struct {
		SourceDocID string `json:"source_doc_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.SourceDocID) == "" {
		writeKnowledgeErr(w, http.StatusBadRequest, "source_doc_id is required")
		return
	}
	cs, err := s.uc.BuildCompileChangeSet(r.Context(), collectionID, body.SourceDocID, "human", actorIDFromReq(r))
	if err != nil {
		writeKnowledgeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, cs)
}

// ServeSaveAnswer POST /v1/knowledge/collections/{id}/save-answer (D5)
func (s *KnowledgeService) ServeSaveAnswer(w http.ResponseWriter, r *http.Request, collectionID string) {
	if s == nil || s.uc == nil {
		writeKnowledgeErr(w, http.StatusServiceUnavailable, "knowledge service unavailable")
		return
	}
	var req bizknowledge.SaveAnswerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeKnowledgeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	req.CollectionID = collectionID
	if req.ActorID == "" {
		req.ActorID = actorIDFromReq(r)
	}
	doc, err := s.uc.SaveAnswerAsPage(r.Context(), req)
	if err != nil {
		writeKnowledgeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{"doc_id": doc.ID, "rel_path": doc.RelPath})
}

// ServeDocumentChunks GET /v1/knowledge/documents/{id}/chunks (E3)
func (s *KnowledgeService) ServeDocumentChunks(w http.ResponseWriter, r *http.Request, docID string) {
	if s == nil || s.uc == nil {
		writeKnowledgeErr(w, http.StatusServiceUnavailable, "knowledge service unavailable")
		return
	}
	chunks, err := s.uc.ListDocumentChunkViews(r.Context(), docID, 300)
	if err != nil {
		writeKnowledgeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{"doc_id": docID, "chunks": chunks})
}

// ServeHitTestCases GET/POST /v1/knowledge/collections/{id}/hit-test-cases (E5)
func (s *KnowledgeService) ServeHitTestCases(w http.ResponseWriter, r *http.Request, collectionID string) {
	if s == nil || s.uc == nil {
		writeKnowledgeErr(w, http.StatusServiceUnavailable, "knowledge service unavailable")
		return
	}
	switch r.Method {
	case http.MethodGet:
		items, err := s.uc.ListHitTestCases(r.Context(), collectionID)
		if err != nil {
			writeKnowledgeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeKnowledgeJSON(w, http.StatusOK, map[string]any{"cases": items})
	case http.MethodPost, http.MethodPut:
		var c bizknowledge.HitTestCase
		if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
			writeKnowledgeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		c.CollectionID = collectionID
		saved, err := s.uc.UpsertHitTestCase(r.Context(), c)
		if err != nil {
			writeKnowledgeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeKnowledgeJSON(w, http.StatusOK, saved)
	default:
		writeKnowledgeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// ServeDeleteHitTestCase DELETE /v1/knowledge/hit-test-cases/{id} (E5)
func (s *KnowledgeService) ServeDeleteHitTestCase(w http.ResponseWriter, r *http.Request, caseID string) {
	if s == nil || s.uc == nil {
		writeKnowledgeErr(w, http.StatusServiceUnavailable, "knowledge service unavailable")
		return
	}
	if err := s.uc.DeleteHitTestCase(r.Context(), caseID); err != nil {
		writeKnowledgeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
