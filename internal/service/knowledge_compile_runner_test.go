package service

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	bizknowledge "aranea-agents/internal/biz/knowledge"
	"aranea-agents/internal/knowledge"
	"aranea-agents/pkg/loggateway"
)

type fakeCompileLLM struct {
	mu    sync.Mutex
	calls int
	// 第一轮故意漏掉「8810」，触发事实补漏
	repairSeen bool
}

func (f *fakeCompileLLM) Call(_ context.Context, req biz.LLMCallRequest) (string, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if strings.Contains(req.User, "上一版漏掉了") {
		f.repairSeen = true
		return "## 一句话摘要\n部署说明。\n## 要点\n- 端口固定\n## 关键事实\n- 端口 8810\n- 版本 v1.2.3\n## 涉及对象\naranea", 0, nil
	}
	return "## 一句话摘要\n部署说明。\n## 要点\n- 端口固定\n## 关键事实\n- 版本 v1.2.3\n## 涉及对象\naranea", 0, nil
}

type fakeCompileCatalog struct{}

func (fakeCompileCatalog) List(context.Context) ([]biz.ProviderModel, error) {
	return []biz.ProviderModel{{Provider: "spark", Model: "qwen", Enabled: true}}, nil
}

func TestCompileRunner_WritesSummaryPagesToPairedTeamLibrary(t *testing.T) {
	svc, repo := newGovernanceService(t, &stubGovEntityRepo{}, nil)
	ctx := knowledgeViewer("ws-a", "admin", 7)
	if _, err := repo.CreateCollection(context.Background(), biz.KnowledgeCollection{ID: "src", Name: "资料", Workspace: "ws-a", VaultBackend: bizknowledge.VaultBackendTeam}); err != nil {
		t.Fatal(err)
	}
	body := "# 部署\n后端端口 8810，版本 v1.2.3。\n"
	if _, err := repo.CreateDocument(context.Background(), biz.KnowledgeDocument{ID: "d1", CollectionID: "src", Source: "ops/deploy.md", RelPath: "ops/deploy.md",
		Status: "indexed", ContentText: body}); err != nil {
		t.Fatal(err)
	}
	llm := &fakeCompileLLM{}
	runner := knowledge.NewCompileRunner(svc.uc, llm, nil, fakeCompileCatalog{}, loggateway.NewNoop())

	view, err := runner.Start(ctx, knowledge.CompileRequest{CollectionID: "src"})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if view.Total != 1 || view.Status != "running" || !strings.HasSuffix(view.TargetName, "知识编译") {
		t.Fatalf("unexpected job view: %+v", view)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		v, _ := runner.Current("src")
		if v.Status != "running" {
			view = v
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("compile job did not finish: %+v", v)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if view.Status != "done" || view.Done != 1 || view.Failed != 0 {
		t.Fatalf("job should finish with 1 compiled page: %+v", view)
	}
	if !llm.repairSeen || view.Repaired != 1 {
		t.Fatalf("missing fact 8810 should trigger one repair pass: repaired=%d seen=%v", view.Repaired, llm.repairSeen)
	}
	page, err := svc.uc.GetDocumentByRelPath(ctx, view.TargetCollectionID, "summaries/ops/deploy.md")
	if err != nil {
		t.Fatalf("summary page missing: %v", err)
	}
	if !strings.Contains(page.ContentText, "source_doc_id: d1") || !strings.Contains(page.ContentText, "8810") {
		t.Fatalf("summary page content unexpected:\n%s", page.ContentText)
	}
	if _, err := svc.uc.GetDocumentByRelPath(ctx, view.TargetCollectionID, "index.md"); err != nil {
		t.Fatalf("catalog page missing: %v", err)
	}

	// 原文未变时再跑一次：跳过，不再调模型。
	before := llm.calls
	if _, err := runner.Start(ctx, knowledge.CompileRequest{CollectionID: "src"}); err != nil {
		t.Fatalf("second start: %v", err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for {
		v, _ := runner.Current("src")
		if v.Status != "running" {
			view = v
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("second job did not finish")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if view.Skipped != 1 || llm.calls != before {
		t.Fatalf("unchanged source should be skipped without model calls: %+v calls=%d->%d", view, before, llm.calls)
	}
}

// ReplaceTeamDocumentContent 给内存仓库补上团队笔记 CAS 写口（仅本包测试用）。
func (r *us14MemRepo) ReplaceTeamDocumentContent(_ context.Context, id, baseHash, content string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, ok := r.documents[id]
	if !ok {
		return false, nil
	}
	if bizknowledge.HashContent(d.ContentText) != baseHash {
		return false, nil
	}
	d.ContentText = content
	d.ContentHash = bizknowledge.HashContent(content)
	r.documents[id] = d
	return true, nil
}
