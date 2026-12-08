package service

import (
	"context"
	"encoding/json"
	"testing"

	"aranea-agents/internal/biz"
	bizknowledge "aranea-agents/internal/biz/knowledge"
	knowledgetool "aranea-agents/internal/tools/knowledge"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"
)

// Agent 探索工具（knowledge_open / knowledge_list / knowledge_links）与 HTTP 同一权限口径：
// 库必须属于调用方工作区（或共享库），文档必须对调用方可见；未配置 scope 也不放行跨工作区。

func callKnowledgeTool(t *testing.T, ctx context.Context, tool interface {
	Call(context.Context, []byte) (any, error)
}, args map[string]any) error {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	_, err = tool.Call(ctx, raw)
	return err
}

func TestKnowledgeAgentTools_RejectForeignWorkspaceAndPrivateDocs(t *testing.T) {
	svc, repo := newGovernanceService(t, &stubGovEntityRepo{}, nil)
	bg := context.Background()
	if _, err := repo.CreateCollection(bg, biz.KnowledgeCollection{ID: "mine", Name: "mine", Workspace: "ws-a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateCollection(bg, biz.KnowledgeCollection{ID: "foreign", Name: "foreign", Workspace: "ws-b"}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateDocument(bg, biz.KnowledgeDocument{ID: "foreign-doc", CollectionID: "foreign", Source: "a.md", ContentText: "secret"}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateDocument(bg, biz.KnowledgeDocument{ID: "private-doc", CollectionID: "mine", Source: "draft.md", ContentText: "draft",
		Visibility: bizknowledge.DocVisibilityPrivate, OwnerUserID: "7"}); err != nil {
		t.Fatal(err)
	}
	lg := loggateway.NewNoop()
	open := knowledgetool.NewOpenTool(svc.uc, lg)
	list := knowledgetool.NewListTool(svc.uc, lg)
	links := knowledgetool.NewLinksTool(svc.uc, lg)

	viewer8 := knowledgeViewer("ws-a", "member", 8)
	if err := callKnowledgeTool(t, viewer8, list, map[string]any{"collection_id": "foreign"}); !apierror.IsCode(err, apierror.CodeNotFound) {
		t.Fatalf("listing a foreign-workspace library must be NotFound, got %v", err)
	}
	if err := callKnowledgeTool(t, viewer8, open, map[string]any{"doc_id": "foreign-doc"}); err == nil {
		t.Fatal("opening a foreign-workspace document must fail")
	}
	if err := callKnowledgeTool(t, viewer8, open, map[string]any{"doc_id": "private-doc"}); !apierror.IsCode(err, apierror.CodeNotFound) {
		t.Fatalf("opening another user's private document must be NotFound, got %v", err)
	}
	if err := callKnowledgeTool(t, viewer8, links, map[string]any{"doc_id": "private-doc"}); !apierror.IsCode(err, apierror.CodeNotFound) {
		t.Fatalf("links of another user's private document must be NotFound, got %v", err)
	}
	owner := knowledgeViewer("ws-a", "member", 7)
	if err := callKnowledgeTool(t, owner, open, map[string]any{"doc_id": "private-doc"}); err != nil {
		t.Fatalf("owner should open own private document: %v", err)
	}
	if err := callKnowledgeTool(t, owner, list, map[string]any{"collection_id": "mine"}); err != nil {
		t.Fatalf("listing own workspace library: %v", err)
	}
}
