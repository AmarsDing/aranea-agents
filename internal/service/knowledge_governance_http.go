package service

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"aranea-agents/internal/biz"
	bizknowledge "aranea-agents/internal/biz/knowledge"
	"aranea-agents/internal/knowledge"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/auth"
)

// 2026-12-07 知识库建设提升的 REST 扩展（A2/A3/A4/B1/D1–D7/E2–E5）。
//
// 权限口径与 knowledge_http.go 既有 Serve* 一致（2026-12-08 补齐）：
//   - 读：GetCollection（工作区过滤）+ assertCollectionAccess；
//   - 写：assertCollectionMutateAccess（共享库对租户只读）；
//   - 文档级：requireDocumentRead（工作区 + 文档可见性）；
//   - 治理批量处置：另需 assertKnowledgeGovernanceAdmin（与单条 ResolveGovernanceProposal 同规）。
// 无权与不存在统一回 404，不暴露库/文档是否存在。

func writeKnowledgeErr(w http.ResponseWriter, status int, msg string) {
	writeKnowledgeJSON(w, status, map[string]string{"error": msg})
}

// writeKnowledgeGovErr 把领域错误映射为 HTTP 状态；参数错误带上原因，其余只回通用文案。
func writeKnowledgeGovErr(w http.ResponseWriter, err error) {
	if apierror.IsCode(err, apierror.CodeBadRequest) {
		writeKnowledgeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeKnowledgeJSONError(w, err)
}

func actorIDFromReq(r *http.Request) string {
	if u, ok := auth.FromContext(r.Context()); ok && u != nil && u.UserID > 0 {
		return strconv.FormatInt(u.UserID, 10)
	}
	return ""
}

// governanceCollection 统一前置：服务可用 + 取库 + 读/写权限门。ok=false 时已写出响应。
func (s *KnowledgeService) governanceCollection(w http.ResponseWriter, r *http.Request, collectionID string, mutate bool) (biz.KnowledgeCollection, bool) {
	if s == nil || s.uc == nil {
		writeKnowledgeErr(w, http.StatusServiceUnavailable, "knowledge service unavailable")
		return biz.KnowledgeCollection{}, false
	}
	ctx := r.Context()
	col, err := s.uc.GetCollection(ctx, strings.TrimSpace(collectionID))
	if err != nil {
		writeKnowledgeJSONError(w, err)
		return biz.KnowledgeCollection{}, false
	}
	check := s.assertCollectionAccess
	if mutate {
		check = s.assertCollectionMutateAccess
	}
	if err := check(ctx, col); err != nil {
		writeKnowledgeJSONError(w, err)
		return biz.KnowledgeCollection{}, false
	}
	return col, true
}

// ServeCollectionIngestConfig GET/PUT /v1/knowledge/collections/{id}/ingest-config (A2/B1/E4)
func (s *KnowledgeService) ServeCollectionIngestConfig(w http.ResponseWriter, r *http.Request, collectionID string) {
	mutate := r.Method == http.MethodPut || r.Method == http.MethodPost
	if _, ok := s.governanceCollection(w, r, collectionID, mutate); !ok {
		return
	}
	ctx := r.Context()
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
			writeKnowledgeGovErr(w, err)
			return
		}
		writeKnowledgeJSON(w, http.StatusOK, map[string]any{"ok": true, "config": cfg})
	default:
		writeKnowledgeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// ServePrunePreview POST /v1/knowledge/collections/{id}/prune-preview (A3/E4)
// 只读试算；按目录汇总会暴露路径分布，故要求库读权限。
func (s *KnowledgeService) ServePrunePreview(w http.ResponseWriter, r *http.Request, collectionID string) {
	if _, ok := s.governanceCollection(w, r, collectionID, false); !ok {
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
		writeKnowledgeGovErr(w, err)
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, res)
}

// ServePruneExecute POST /v1/knowledge/collections/{id}/prune-execute (A3/E4)
// 批量删除文档镜像（不碰磁盘原件），要求库写权限。
func (s *KnowledgeService) ServePruneExecute(w http.ResponseWriter, r *http.Request, collectionID string) {
	if _, ok := s.governanceCollection(w, r, collectionID, true); !ok {
		return
	}
	ctx := r.Context()
	var body struct {
		Confirm bool                       `json:"confirm"`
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
		writeKnowledgeGovErr(w, err)
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, res)
}

// ServeRetryPendingVision POST /v1/knowledge/collections/{id}/retry-vision (A4/E2)
func (s *KnowledgeService) ServeRetryPendingVision(w http.ResponseWriter, r *http.Request, collectionID string) {
	if _, ok := s.governanceCollection(w, r, collectionID, true); !ok {
		return
	}
	// 12-08：有后台识别队列时直接入队（原先只重置状态，同步循环的内存快照不变，要等重启才会补处理）。
	if queued, wired, err := knowledge.EnqueuePendingVision(r.Context(), s.uc, collectionID); wired {
		if err != nil {
			writeKnowledgeGovErr(w, err)
			return
		}
		writeKnowledgeJSON(w, http.StatusOK, map[string]any{"reset_count": queued, "queued_count": queued})
		return
	}
	n, err := s.uc.ResetPendingVisionDocuments(r.Context(), collectionID)
	if err != nil {
		writeKnowledgeGovErr(w, err)
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{"reset_count": n})
}

// ServeCollectionLint GET /v1/knowledge/collections/{id}/lint (D6/E2)
func (s *KnowledgeService) ServeCollectionLint(w http.ResponseWriter, r *http.Request, collectionID string) {
	if _, ok := s.governanceCollection(w, r, collectionID, false); !ok {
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
		writeKnowledgeGovErr(w, err)
		return
	}
	// 12-08：图片识别后台队列与知识编译进度一并给出（队列是进程级的，跨库共享）。
	if st, ok := knowledge.VisionQueueStats(); ok {
		rep.VisionQueue = &bizknowledge.QueueInfo{Pending: st.Pending, InFlight: st.InFlight, Done: st.TotalDone, Failed: st.TotalFailed}
	}
	if s.compile != nil {
		if view, ok := s.compile.Current(collectionID); ok {
			rep.CompileJob = view
		}
	}
	writeKnowledgeJSON(w, http.StatusOK, rep)
}

// ServeBatchResolveProposals POST /v1/knowledge/collections/{id}/proposals/batch (D6)
// 与单条二审同规：治理管理员 + 库写权限；逐条走 ResolveGovernanceProposal。
func (s *KnowledgeService) ServeBatchResolveProposals(w http.ResponseWriter, r *http.Request, collectionID string) {
	if s == nil || s.uc == nil {
		writeKnowledgeErr(w, http.StatusServiceUnavailable, "knowledge service unavailable")
		return
	}
	if err := assertKnowledgeGovernanceAdmin(r.Context()); err != nil {
		writeKnowledgeErr(w, http.StatusForbidden, "governance admin required")
		return
	}
	if _, ok := s.governanceCollection(w, r, collectionID, true); !ok {
		return
	}
	var body struct {
		Kind     string `json:"kind"`
		Decision string `json:"decision"` // dismiss / approve
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeKnowledgeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	n, err := s.uc.BatchResolvePendingProposals(r.Context(), collectionID, body.Kind, body.Decision, actorIDFromReq(r))
	if err != nil {
		writeKnowledgeGovErr(w, err)
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{"resolved_count": n})
}

// ServeCollectionGuide GET/PUT /v1/knowledge/collections/{id}/guide (D1)
func (s *KnowledgeService) ServeCollectionGuide(w http.ResponseWriter, r *http.Request, collectionID string) {
	mutate := r.Method == http.MethodPut || r.Method == http.MethodPost
	if _, ok := s.governanceCollection(w, r, collectionID, mutate); !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		g, err := s.uc.GetCollectionGuide(r.Context(), collectionID)
		if err != nil {
			writeKnowledgeGovErr(w, err)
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
			writeKnowledgeGovErr(w, err)
			return
		}
		writeKnowledgeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeKnowledgeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// ServeCollectionCatalog GET /v1/knowledge/collections/{id}/catalog (D2)
func (s *KnowledgeService) ServeCollectionCatalog(w http.ResponseWriter, r *http.Request, collectionID string) {
	if _, ok := s.governanceCollection(w, r, collectionID, false); !ok {
		return
	}
	cat, err := s.uc.BuildCollectionCatalog(r.Context(), collectionID, 500)
	if err != nil {
		writeKnowledgeGovErr(w, err)
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, cat)
}

// ServeCollectionWikiLog GET /v1/knowledge/collections/{id}/wiki-log (D2/D7)
func (s *KnowledgeService) ServeCollectionWikiLog(w http.ResponseWriter, r *http.Request, collectionID string) {
	if _, ok := s.governanceCollection(w, r, collectionID, false); !ok {
		return
	}
	logs, err := s.uc.ListWikiLogs(r.Context(), collectionID, 50)
	if err != nil {
		writeKnowledgeGovErr(w, err)
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{"logs": logs})
}

// ServeCollectionCompile POST /v1/knowledge/collections/{id}/compile (D3/D4)
// 需要库写权限，且来源文档必须对调用方可读并属于该库。
func (s *KnowledgeService) ServeCollectionCompile(w http.ResponseWriter, r *http.Request, collectionID string) {
	if _, ok := s.governanceCollection(w, r, collectionID, true); !ok {
		return
	}
	var body struct {
		SourceDocID string `json:"source_doc_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.SourceDocID) == "" {
		writeKnowledgeErr(w, http.StatusBadRequest, "source_doc_id is required")
		return
	}
	doc, _, err := s.requireDocumentRead(r.Context(), strings.TrimSpace(body.SourceDocID))
	if err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	if doc.CollectionID != collectionID {
		writeKnowledgeJSONError(w, apierror.NotFound(apierror.DomainKnowledge, "document not found"))
		return
	}
	cs, err := s.uc.BuildCompileChangeSet(r.Context(), collectionID, doc.ID, "human", actorIDFromReq(r))
	if err != nil {
		writeKnowledgeGovErr(w, err)
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, cs)
}

// ServeSaveAnswer POST /v1/knowledge/collections/{id}/save-answer (D5)
func (s *KnowledgeService) ServeSaveAnswer(w http.ResponseWriter, r *http.Request, collectionID string) {
	if _, ok := s.governanceCollection(w, r, collectionID, true); !ok {
		return
	}
	var req bizknowledge.SaveAnswerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeKnowledgeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	req.CollectionID = collectionID
	// 署名只取认证身份，不信任请求体里的 actor_id。
	req.ActorID = actorIDFromReq(r)
	doc, err := s.uc.SaveAnswerAsPage(r.Context(), req)
	if err != nil {
		writeKnowledgeGovErr(w, err)
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{"doc_id": doc.ID, "rel_path": doc.RelPath})
}

// ServeDocumentChunks GET /v1/knowledge/documents/{id}/chunks (E3)
// 分块正文等同文档正文：工作区 + 文档可见性双门。
func (s *KnowledgeService) ServeDocumentChunks(w http.ResponseWriter, r *http.Request, docID string) {
	if s == nil || s.uc == nil {
		writeKnowledgeErr(w, http.StatusServiceUnavailable, "knowledge service unavailable")
		return
	}
	doc, _, err := s.requireDocumentRead(r.Context(), strings.TrimSpace(docID))
	if err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	chunks, err := s.uc.ListDocumentChunkViews(r.Context(), doc.ID, 300)
	if err != nil {
		writeKnowledgeGovErr(w, err)
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{"doc_id": doc.ID, "chunks": chunks})
}

// ServeHitTestCases GET/POST /v1/knowledge/collections/{id}/hit-test-cases (E5)
func (s *KnowledgeService) ServeHitTestCases(w http.ResponseWriter, r *http.Request, collectionID string) {
	mutate := r.Method == http.MethodPost || r.Method == http.MethodPut
	if _, ok := s.governanceCollection(w, r, collectionID, mutate); !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		items, err := s.uc.ListHitTestCases(r.Context(), collectionID)
		if err != nil {
			writeKnowledgeGovErr(w, err)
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
			writeKnowledgeGovErr(w, err)
			return
		}
		writeKnowledgeJSON(w, http.StatusOK, saved)
	default:
		writeKnowledgeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// ServeDeleteHitTestCase DELETE /v1/knowledge/hit-test-cases/{id} (E5)
// 先查用例所属库，再校验该库写权限。
func (s *KnowledgeService) ServeDeleteHitTestCase(w http.ResponseWriter, r *http.Request, caseID string) {
	if s == nil || s.uc == nil {
		writeKnowledgeErr(w, http.StatusServiceUnavailable, "knowledge service unavailable")
		return
	}
	collectionID, err := s.uc.GetHitTestCaseCollection(r.Context(), strings.TrimSpace(caseID))
	if err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}
	if _, ok := s.governanceCollection(w, r, collectionID, true); !ok {
		return
	}
	if err := s.uc.DeleteHitTestCase(r.Context(), strings.TrimSpace(caseID)); err != nil {
		writeKnowledgeGovErr(w, err)
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ServeCompileJobs 知识编译任务（12-08）：
//
//	POST /v1/knowledge/collections/{id}/compile-jobs          发起（库写权限）；body = CompileRequest
//	GET  /v1/knowledge/collections/{id}/compile-jobs/current  最近一次任务的进度（库读权限）
//	POST /v1/knowledge/collections/{id}/compile-jobs/cancel   取消正在跑的任务（库写权限）
func (s *KnowledgeService) ServeCompileJobs(w http.ResponseWriter, r *http.Request, collectionID, action string) {
	mutate := action != "current"
	if _, ok := s.governanceCollection(w, r, collectionID, mutate); !ok {
		return
	}
	if s.compile == nil {
		writeKnowledgeErr(w, http.StatusServiceUnavailable, "knowledge compiler not configured")
		return
	}
	switch action {
	case "current":
		view, ok := s.compile.Current(collectionID)
		if !ok {
			writeKnowledgeJSON(w, http.StatusOK, map[string]any{"job": nil})
			return
		}
		writeKnowledgeJSON(w, http.StatusOK, map[string]any{"job": view})
	case "cancel":
		writeKnowledgeJSON(w, http.StatusOK, map[string]any{"cancelled": s.compile.Cancel(collectionID)})
	case "start":
		var req knowledge.CompileRequest
		if r.Body != nil {
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil && err.Error() != "EOF" {
				writeKnowledgeErr(w, http.StatusBadRequest, "invalid json")
				return
			}
		}
		req.CollectionID = collectionID
		view, err := s.compile.Start(r.Context(), req)
		if err != nil {
			if apierror.IsCode(err, apierror.CodeConflict) {
				writeKnowledgeJSON(w, http.StatusConflict, map[string]any{"error": "a compile job is already running", "job": view})
				return
			}
			writeKnowledgeGovErr(w, err)
			return
		}
		writeKnowledgeJSON(w, http.StatusAccepted, map[string]any{"job": view})
	default:
		writeKnowledgeErr(w, http.StatusNotFound, "not found")
	}
}
