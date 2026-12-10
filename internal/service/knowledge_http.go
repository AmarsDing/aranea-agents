package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"aranea-agents/internal/biz"
	bizknowledge "aranea-agents/internal/biz/knowledge"
	"aranea-agents/internal/knowledge"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/appctx"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"
)

func writeKnowledgeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeKnowledgeJSONError(w http.ResponseWriter, err error) {
	switch {
	case apierror.IsCode(err, apierror.CodeNotFound):
		writeKnowledgeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	case apierror.IsCode(err, apierror.CodeBadRequest):
		writeKnowledgeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad request"})
	case apierror.IsCode(err, apierror.CodeForbidden):
		writeKnowledgeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	case apierror.IsCode(err, apierror.CodeConflict):
		writeKnowledgeJSON(w, http.StatusConflict, map[string]string{"error": "conflict"})
	case apierror.IsCode(err, apierror.CodeFailedPrecondition):
		writeKnowledgeJSON(w, http.StatusPreconditionFailed, map[string]string{"error": err.Error()})
	case apierror.IsCode(err, apierror.CodeUnavailable):
		writeKnowledgeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "service unavailable"})
	default:
		writeKnowledgeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
	}
}

func (s *KnowledgeService) knowledgeDocCollection(ctx context.Context, docID string) (bizknowledge.Document, bizknowledge.Collection, error) {
	doc, err := s.uc.GetDocument(ctx, docID)
	if err != nil {
		return bizknowledge.Document{}, bizknowledge.Collection{}, err
	}
	if err := s.assertDocumentReadable(ctx, doc); err != nil {
		return bizknowledge.Document{}, bizknowledge.Collection{}, err
	}
	col, err := s.uc.GetCollection(ctx, doc.CollectionID)
	if err != nil {
		return bizknowledge.Document{}, bizknowledge.Collection{}, err
	}
	return doc, col, nil
}

// ServeAutolinkPreview GET /v1/knowledge/documents/{id}/autolink-preview
func (s *KnowledgeService) ServeAutolinkPreview(w http.ResponseWriter, r *http.Request, docID string) {
	_, col, err := s.knowledgeDocCollection(r.Context(), docID)
	if err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	if err := s.assertCollectionAccess(r.Context(), col); err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	prev, err := s.uc.PreviewOutgoingAutolinks(r.Context(), docID)
	if err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{
		"doc_id":       prev.DocID,
		"replacements": prev.Replacements,
		"preview":      prev.Preview,
		"unchanged":    prev.Unchanged,
	})
}

// ServeAutolinkApply POST /v1/knowledge/documents/{id}/autolink
func (s *KnowledgeService) ServeAutolinkApply(w http.ResponseWriter, r *http.Request, docID string) {
	_, col, err := s.knowledgeDocCollection(r.Context(), docID)
	if err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	if err := s.assertCollectionMutateAccess(r.Context(), col); err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	res, err := s.uc.ApplyOutgoingAutolinks(r.Context(), docID)
	if err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{
		"doc_id":       res.DocID,
		"replacements": res.Replacements,
	})
}

// ServeCollectionHealth GET /v1/knowledge/collections/{id}/health
func (s *KnowledgeService) ServeCollectionHealth(w http.ResponseWriter, r *http.Request, collectionID string) {
	col, err := s.uc.GetCollection(r.Context(), collectionID)
	if err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	if err := s.assertCollectionAccess(r.Context(), col); err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	h, err := s.uc.CollectionHealthSnapshot(r.Context(), collectionID)
	if err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{
		"document_count":   h.DocumentCount,
		"edge_count":       h.EdgeCount,
		"explicit_edges":   h.ExplicitEdges,
		"isolated_count":   h.IsolatedCount,
		"orphan_rate":      h.OrphanRate,
		"link_density":     h.LinkDensity,
		"dangling_count":   h.DanglingCount,
		"writeback_notes":  h.WriteBackNotes,
		"writeback_latest": h.WriteBackLatest,
	})
}

// ServeCollectionExperts GET /v1/knowledge/collections/{id}/experts
func (s *KnowledgeService) ServeCollectionExperts(w http.ResponseWriter, r *http.Request, collectionID string) {
	col, err := s.uc.GetCollection(r.Context(), collectionID)
	if err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	if err := s.assertCollectionAccess(r.Context(), col); err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	items, err := s.uc.ListCollectionExperts(r.Context(), collectionID)
	if err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, e := range items {
		out = append(out, map[string]any{
			"agent_id":   e.AgentID,
			"user_id":    e.UserID,
			"fact_count": e.FactCount,
			"last_kind":  e.LastKind,
		})
	}
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// ServeWriteBackPending GET /v1/knowledge/collections/{id}/writeback-pending
func (s *KnowledgeService) ServeWriteBackPending(w http.ResponseWriter, r *http.Request, collectionID string) {
	col, err := s.uc.GetCollection(r.Context(), collectionID)
	if err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	if err := s.assertCollectionAccess(r.Context(), col); err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	items, err := s.uc.ListPendingWriteBack(r.Context(), collectionID)
	if err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, map[string]any{
			"fact_id":    it.Fact.FactID,
			"statement":  it.Fact.Statement,
			"kind":       it.Fact.FactKind,
			"confidence": it.Fact.Confidence,
			"agent_id":   it.AgentID,
			"user_id":    it.UserID,
			"session_id": it.SessionID,
			"source":     it.Fact.SourceKind,
		})
	}
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{"items": out})
}

type writeBackPendingApplyBody struct {
	FactIDs []string `json:"fact_ids"`
}

// ServeWriteBackPendingApply POST /v1/knowledge/collections/{id}/writeback-pending/apply
func (s *KnowledgeService) ServeWriteBackPendingApply(w http.ResponseWriter, r *http.Request, collectionID string) {
	col, err := s.uc.GetCollection(r.Context(), collectionID)
	if err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	if err := s.assertCollectionMutateAccess(r.Context(), col); err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	var body writeBackPendingApplyBody
	if r.Body != nil {
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			writeKnowledgeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}
		if len(strings.TrimSpace(string(raw))) > 0 {
			decoder := json.NewDecoder(strings.NewReader(string(raw)))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&body); err != nil {
				writeKnowledgeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid fact selection"})
				return
			}
			if err := decoder.Decode(&struct{}{}); err != io.EOF {
				writeKnowledgeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
				return
			}
		}
	}
	res, err := s.uc.ApplyPendingWriteBack(r.Context(), collectionID, body.FactIDs)
	if err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	if res.DocID != "" {
		replayed, failed := s.replayPromotedDocChunks(r.Context(), col, []bizknowledge.PromoteTouchedDoc{{
			DocID:   res.DocID,
			Created: res.Created,
		}})
		if failed > 0 {
			s.lg.Warn("待确认写回 chunk 重放部分失败",
				loggateway.StepID("knowledge.writeback.pending"),
				loggateway.Str("doc_id", res.DocID),
				loggateway.Int("replayed", replayed),
				loggateway.Int("failed", failed),
			)
		}
	}
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{
		"collection_id": res.CollectionID,
		"doc_id":        res.DocID,
		"appended":      res.Appended,
		"created":       res.Created,
	})
}

// ServeWriteBackHome GET /v1/knowledge/writeback-home
// 只解析、不创建。专家 / pending / 健康度提示用此落点，避免扫一眼就造团队库。
func (s *KnowledgeService) ServeWriteBackHome(w http.ResponseWriter, r *http.Request) {
	ws := workspace.IDFromContext(r.Context())
	col, found, err := s.uc.LookupWriteBackHome(r.Context(), ws)
	if err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	if !found {
		writeKnowledgeJSON(w, http.StatusOK, map[string]any{"found": false})
		return
	}
	if err := s.assertCollectionAccess(r.Context(), col); err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{
		"found":         true,
		"collection_id": col.ID,
		"name":          col.Name,
		"vault_backend": col.VaultBackend,
	})
}

// ServeAutolinkBackfill POST /v1/knowledge/collections/{id}/autolink-backfill
// 显式回填存量出链后再重建块索引（US-45）。与 RebuildKnowledgeIndex 共用 rebuildRuns 互斥门。
func (s *KnowledgeService) ServeAutolinkBackfill(w http.ResponseWriter, r *http.Request, collectionID string) {
	col, err := s.uc.GetCollection(r.Context(), collectionID)
	if err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	if err := s.assertCollectionMutateAccess(r.Context(), col); err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	if err := s.startCollectionIndexJob(r.Context(), col, true); err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{"status": bizknowledge.SyncStateRebuilding})
}

// ServeDocumentVisibility GET/POST /v1/knowledge/documents/{id}/visibility
func (s *KnowledgeService) ServeDocumentVisibility(w http.ResponseWriter, r *http.Request, docID string) {
	ctx := r.Context()
	doc, col, err := s.knowledgeDocCollection(ctx, docID)
	if err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	if err := s.assertCollectionAccess(ctx, col); err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	if r.Method == http.MethodGet {
		if err := s.assertDocumentReadable(ctx, doc); err != nil {
			writeKnowledgeJSONError(w, err)
			return
		}
		writeKnowledgeJSON(w, http.StatusOK, map[string]any{
			"id":            doc.ID,
			"visibility":    doc.Visibility,
			"owner_user_id": doc.OwnerUserID,
			"shared_with":   doc.SharedWith,
		})
		return
	}
	if err := s.assertCollectionMutateAccess(ctx, col); err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	var body struct {
		Visibility string   `json:"visibility"`
		SharedWith []string `json:"shared_with"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		writeKnowledgeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad request"})
		return
	}
	updated, err := s.uc.UpdateDocumentVisibility(ctx, docID, body.Visibility, body.SharedWith)
	if err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{
		"id":            updated.ID,
		"visibility":    updated.Visibility,
		"owner_user_id": updated.OwnerUserID,
		"shared_with":   updated.SharedWith,
	})
}

// ServeUpdateDocumentAsset PUT /v1/knowledge/documents/{id}/asset
// 在线编辑 Office 等二进制原件后写回：本地 Vault 先把旧文件备份进 .aranea/trash 再原子替换并触发重索引；
// 团队/托管库写回 AssetStore 原件并同步更新正文抽取与检索分块。
func (s *KnowledgeService) ServeUpdateDocumentAsset(w http.ResponseWriter, r *http.Request, docID string) {
	ctx := r.Context()
	doc, col, err := s.requireDocumentRead(ctx, docID)
	if err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	if err := s.assertCollectionMutateAccess(ctx, col); err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, maxIngestBytes+1))
	if err != nil {
		writeKnowledgeJSON(w, http.StatusBadRequest, map[string]string{"error": "failed to read body"})
		return
	}
	if len(rawBody) > maxIngestBytes {
		writeKnowledgeJSON(w, http.StatusBadRequest, map[string]string{"error": "file too large: max 32MB"})
		return
	}
	raw := rawBody
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if strings.HasPrefix(ct, "application/json") {
		var payload struct {
			ContentBase64 string `json:"content_base64"`
		}
		if decErr := json.Unmarshal(rawBody, &payload); decErr != nil {
			writeKnowledgeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		decoded, decErr := base64.StdEncoding.DecodeString(strings.TrimSpace(payload.ContentBase64))
		if decErr != nil {
			writeKnowledgeJSON(w, http.StatusBadRequest, map[string]string{"error": "content_base64 is not valid base64"})
			return
		}
		raw = decoded
	}
	updatedAt, persistErr := s.persistUpdatedDocumentBinary(ctx, doc, col, raw)
	if persistErr != nil {
		writeKnowledgeJSONError(w, persistErr)
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{
		"id":         doc.ID,
		"size_bytes": len(raw),
		"status":     "indexed",
		"updated_at": updatedAt.UTC().Format(time.RFC3339),
	})
}

// persistUpdatedDocumentBinary 统一处理二进制文档保存回写（供内置编辑器 PUT /asset、
// ONLYOFFICE callback 与 Collabora Online WOPI PutFile 共用）：
// - 本地 Vault：旧文件移入 .aranea/trash 后原子覆盖，并同步 ApplyOne 重建索引；
// - 团队托管库：更新 AssetStore 原件、重抽正文并异步刷新分块与向量。
func (s *KnowledgeService) persistUpdatedDocumentBinary(
	ctx context.Context,
	doc bizknowledge.Document,
	col bizknowledge.Collection,
	raw []byte,
) (time.Time, error) {
	if len(raw) == 0 {
		return time.Time{}, apierror.BadRequest(apierror.DomainKnowledge, "content is empty")
	}
	fileName := doc.RelPath
	if strings.TrimSpace(fileName) == "" {
		fileName = doc.Source
	}
	detected := http.DetectContentType(raw[:min(512, len(raw))])
	if !resolveIngestMIMEAllowed(detected, doc.MimeType, fileName) {
		return time.Time{}, apierror.BadRequest(apierror.DomainKnowledge, "unsupported content type")
	}

	if doc.RelPath != "" && col.RootPath != "" {
		updated, upErr := s.uc.UpdateVaultDocumentBinary(ctx, doc.ID, raw)
		if upErr != nil {
			return time.Time{}, upErr
		}
		if parsed, parseErr := time.Parse(time.RFC3339, strings.TrimSpace(updated.UpdatedAt)); parseErr == nil && !parsed.IsZero() {
			return parsed, nil
		}
		return time.Now().UTC(), nil
	}

	if s.assets == nil {
		return time.Time{}, apierror.Unavailable(apierror.DomainKnowledge, "asset store not configured")
	}
	uri, saveErr := s.assets.Save(doc.ID, fileName, raw)
	if saveErr != nil || uri == "" {
		return time.Time{}, apierror.Internal(apierror.DomainKnowledge, "failed to persist asset")
	}

	text := doc.ContentText
	if s.extractors != nil && s.extractors.Supports(fileName, doc.MimeType) {
		if extracted, extErr := s.extractText(ctx, raw, fileName, doc.MimeType); extErr == nil {
			text = s.uc.MaybeAutolinkOutgoing(ctx, col.ID, doc.ID, fileName, extracted)
		} else {
			s.lg.Warn("在线保存原件后文本重提取降级，保留原索引文本",
				loggateway.StepID("knowledge.asset.extract_warn"),
				loggateway.Str("doc_id", doc.ID),
				loggateway.Err(extErr),
			)
		}
	}
	hashSource := text
	if strings.TrimSpace(hashSource) == "" {
		hashSource = string(raw)
	}
	contentHash := biz.KnowledgeHashContent(hashSource)
	if metaErr := s.uc.UpdateDocumentAssetMeta(ctx, doc.ID, uri, text, contentHash, int64(len(raw))); metaErr != nil {
		return time.Time{}, metaErr
	}

	// 后台刷新分块与向量（已索引文档 docDelta=0，防集合文档计数漂移）。
	if strings.TrimSpace(text) != "" {
		docDelta := 0
		if doc.Status != "indexed" {
			docDelta = 1
		}
		embedder := s.embedder
		if strings.TrimSpace(col.EmbeddingModel) == "" {
			embedder = nil
		}
		params := knowledge.IngestParams{
			DocID:          doc.ID,
			CollectionID:   col.ID,
			Text:           text,
			MetadataJSON:   "{}",
			Strategy:       knowledge.ParseChunkStrategy(doc.ChunkStrategy),
			ChunkSize:      doc.ChunkSize,
			ChunkOverlap:   doc.ChunkOverlap,
			Classification: doc.Classification,
		}
		params.ApplyDefaults()
		flow := s.knowledgeFlow(ctx)
		bgCtx := appctx.Ctx()
		uc := s.uc
		safego.Go(bgCtx, "knowledge-asset-reindex", func() {
			chunks, buildErr := knowledge.BuildIndexedChunks(bgCtx, embedder, params, flow)
			if buildErr != nil {
				s.lg.Warn("原件保存后分块重建失败",
					loggateway.StepID("knowledge.asset.reindex_fail"),
					loggateway.Str("doc_id", doc.ID),
					loggateway.Err(buildErr),
				)
				return
			}
			if _, commitErr := uc.CommitIndexedDocument(bgCtx, col.ID, doc.ID, chunks, docDelta); commitErr != nil {
				s.lg.Warn("原件保存后分块提交失败",
					loggateway.StepID("knowledge.asset.commit_fail"),
					loggateway.Str("doc_id", doc.ID),
					loggateway.Err(commitErr),
				)
				return
			}
			_ = uc.RebuildBlockIndex(bgCtx, col.ID, doc.ID, text)
		})
	}
	return time.Now().UTC(), nil
}
