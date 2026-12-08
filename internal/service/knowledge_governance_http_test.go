package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"aranea-agents/internal/biz"
	bizknowledge "aranea-agents/internal/biz/knowledge"
)

// 2026-12-08：知识库建设提升新增的 REST 扩展必须与既有 Serve* 同一权限口径——
// 跨工作区读写一律 404；共享库（workspace=""）只读；文档级接口按文档可见性收口；
// 批量处置治理提案要求治理管理员身份并逐条走二审路径。

func govHTTP(t *testing.T, svc *KnowledgeService, ctx context.Context, method, body string, serve func(http.ResponseWriter, *http.Request)) int {
	t.Helper()
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, "/", nil)
	} else {
		req = httptest.NewRequest(method, "/", strings.NewReader(body))
	}
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()
	serve(w, req)
	return w.Code
}

func TestKnowledgeGovernanceHTTP_CrossWorkspaceHidden(t *testing.T) {
	svc, repo := newGovernanceService(t, &stubGovEntityRepo{}, nil)
	if _, err := repo.CreateCollection(context.Background(), biz.KnowledgeCollection{ID: "foreign", Name: "foreign", Workspace: "ws-b"}); err != nil {
		t.Fatal(err)
	}
	ctx := knowledgeViewer("ws-a", "admin", 7)
	cases := map[string]func(http.ResponseWriter, *http.Request){
		"ingest-config GET": func(w http.ResponseWriter, r *http.Request) { svc.ServeCollectionIngestConfig(w, r, "foreign") },
		"lint":              func(w http.ResponseWriter, r *http.Request) { svc.ServeCollectionLint(w, r, "foreign") },
		"catalog":           func(w http.ResponseWriter, r *http.Request) { svc.ServeCollectionCatalog(w, r, "foreign") },
		"wiki-log":          func(w http.ResponseWriter, r *http.Request) { svc.ServeCollectionWikiLog(w, r, "foreign") },
		"guide GET":         func(w http.ResponseWriter, r *http.Request) { svc.ServeCollectionGuide(w, r, "foreign") },
		"hit-test GET":      func(w http.ResponseWriter, r *http.Request) { svc.ServeHitTestCases(w, r, "foreign") },
	}
	for name, serve := range cases {
		if code := govHTTP(t, svc, ctx, http.MethodGet, "", serve); code != http.StatusNotFound {
			t.Errorf("%s on foreign workspace: status=%d, want 404", name, code)
		}
	}
	writes := map[string]struct {
		body  string
		serve func(http.ResponseWriter, *http.Request)
	}{
		"ingest-config PUT": {`{}`, func(w http.ResponseWriter, r *http.Request) { svc.ServeCollectionIngestConfig(w, r, "foreign") }},
		"prune-preview":     {`{}`, func(w http.ResponseWriter, r *http.Request) { svc.ServePrunePreview(w, r, "foreign") }},
		"prune-execute":     {`{"confirm":true}`, func(w http.ResponseWriter, r *http.Request) { svc.ServePruneExecute(w, r, "foreign") }},
		"retry-vision":      {`{}`, func(w http.ResponseWriter, r *http.Request) { svc.ServeRetryPendingVision(w, r, "foreign") }},
		"guide PUT":         {`{"guide_markdown":"x"}`, func(w http.ResponseWriter, r *http.Request) { svc.ServeCollectionGuide(w, r, "foreign") }},
		"save-answer":       {`{"title":"t","answer_markdown":"a"}`, func(w http.ResponseWriter, r *http.Request) { svc.ServeSaveAnswer(w, r, "foreign") }},
		"compile":           {`{"source_doc_id":"d"}`, func(w http.ResponseWriter, r *http.Request) { svc.ServeCollectionCompile(w, r, "foreign") }},
		"hit-test POST":     {`{"query":"q"}`, func(w http.ResponseWriter, r *http.Request) { svc.ServeHitTestCases(w, r, "foreign") }},
	}
	for name, c := range writes {
		method := http.MethodPost
		if strings.HasSuffix(name, "PUT") {
			method = http.MethodPut
		}
		if code := govHTTP(t, svc, ctx, method, c.body, c.serve); code != http.StatusNotFound {
			t.Errorf("%s on foreign workspace: status=%d, want 404", name, code)
		}
	}
}

func TestKnowledgeGovernanceHTTP_SharedLibraryReadOnly(t *testing.T) {
	svc, repo := newGovernanceService(t, &stubGovEntityRepo{}, nil)
	if _, err := repo.CreateCollection(context.Background(), biz.KnowledgeCollection{ID: "shared", Name: "shared"}); err != nil {
		t.Fatal(err)
	}
	ctx := knowledgeViewer("ws-a", "admin", 7)
	if code := govHTTP(t, svc, ctx, http.MethodGet, "", func(w http.ResponseWriter, r *http.Request) {
		svc.ServeCollectionLint(w, r, "shared")
	}); code != http.StatusOK {
		t.Fatalf("shared library lint should be readable: %d", code)
	}
	if code := govHTTP(t, svc, ctx, http.MethodPost, `{"confirm":true}`, func(w http.ResponseWriter, r *http.Request) {
		svc.ServePruneExecute(w, r, "shared")
	}); code != http.StatusNotFound {
		t.Fatalf("tenant must not prune a shared library: %d", code)
	}
	if code := govHTTP(t, svc, ctx, http.MethodPut, `{}`, func(w http.ResponseWriter, r *http.Request) {
		svc.ServeCollectionIngestConfig(w, r, "shared")
	}); code != http.StatusNotFound {
		t.Fatalf("tenant must not change shared library rules: %d", code)
	}
}

func TestKnowledgeGovernanceHTTP_DocumentChunksHonourVisibility(t *testing.T) {
	svc, repo := newGovernanceService(t, &stubGovEntityRepo{}, nil)
	if _, err := repo.CreateCollection(context.Background(), biz.KnowledgeCollection{ID: "c", Name: "c", Workspace: "ws-a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateDocument(context.Background(), biz.KnowledgeDocument{ID: "private", CollectionID: "c", Source: "draft.md",
		Visibility: bizknowledge.DocVisibilityPrivate, OwnerUserID: "7"}); err != nil {
		t.Fatal(err)
	}
	for _, ctx := range []context.Context{knowledgeViewer("ws-a", "member", 8), knowledgeViewer("ws-b", "member", 7)} {
		if code := govHTTP(t, svc, ctx, http.MethodGet, "", func(w http.ResponseWriter, r *http.Request) {
			svc.ServeDocumentChunks(w, r, "private")
		}); code != http.StatusNotFound {
			t.Fatalf("private chunks must be hidden: %d", code)
		}
	}
	if code := govHTTP(t, svc, knowledgeViewer("ws-a", "member", 7), http.MethodGet, "", func(w http.ResponseWriter, r *http.Request) {
		svc.ServeDocumentChunks(w, r, "private")
	}); code != http.StatusOK {
		t.Fatalf("owner should read own chunks: %d", code)
	}
}

func TestKnowledgeGovernanceHTTP_BatchResolveRequiresAdminAndUsesReviewPath(t *testing.T) {
	svc, repo := newGovernanceService(t, &stubGovEntityRepo{}, nil)
	if _, err := repo.CreateCollection(context.Background(), biz.KnowledgeCollection{ID: "own", Name: "own", Workspace: "ws-a"}); err != nil {
		t.Fatal(err)
	}
	curate := &stubGovCurateRepo{views: []bizknowledge.GovernanceProposalView{
		{ID: 11, CollectionID: "own", Kind: bizknowledge.ProposalKindStale, Status: bizknowledge.ProposalStatusPending},
	}}
	svc.uc.SetCurateRepo(curate)
	serve := func(w http.ResponseWriter, r *http.Request) { svc.ServeBatchResolveProposals(w, r, "own") }

	if code := govHTTP(t, svc, knowledgeViewer("ws-a", "member", 8), http.MethodPost, `{"decision":"dismiss"}`, serve); code != http.StatusForbidden {
		t.Fatalf("member must not batch-dispose proposals: %d", code)
	}
	if curate.resolvedID != 0 {
		t.Fatalf("forbidden call must not touch proposals")
	}
	if code := govHTTP(t, svc, knowledgeViewer("ws-a", "admin", 7), http.MethodPost, `{"decision":"maybe"}`, serve); code != http.StatusBadRequest {
		t.Fatalf("unknown decision must be rejected: %d", code)
	}
	if code := govHTTP(t, svc, knowledgeViewer("ws-a", "admin", 7), http.MethodPost, `{"decision":"dismiss"}`, serve); code != http.StatusOK {
		t.Fatalf("admin dismiss: %d", code)
	}
	if curate.resolvedID != 11 || curate.resolvedStatus != bizknowledge.ProposalStatusRejected {
		t.Fatalf("batch dismiss must go through the review path as rejected: id=%d status=%q", curate.resolvedID, curate.resolvedStatus)
	}
}

func TestKnowledgeGovernanceHTTP_DeleteUnknownHitTestCase(t *testing.T) {
	svc, _ := newGovernanceService(t, &stubGovEntityRepo{}, nil)
	if code := govHTTP(t, svc, knowledgeViewer("ws-a", "admin", 7), http.MethodDelete, "", func(w http.ResponseWriter, r *http.Request) {
		svc.ServeDeleteHitTestCase(w, r, "htc-unknown")
	}); code != http.StatusNotFound {
		t.Fatalf("unknown or foreign case must be 404: %d", code)
	}
}
