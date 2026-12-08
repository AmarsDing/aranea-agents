package data

import (
	"context"
	"testing"

	"aranea-agents/internal/biz"
	bizknowledge "aranea-agents/internal/biz/knowledge"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/loggateway"
)

func seedGrepDocs(t *testing.T, repo *knowledgeRepo) {
	t.Helper()
	ctx := context.Background()
	if _, err := repo.CreateCollection(ctx, biz.KnowledgeCollection{ID: "g1", Name: "docs", RootPath: "/vault", Workspace: "ws-a"}); err != nil {
		t.Fatal(err)
	}
	docs := []struct {
		id, rel, body, vis, owner string
	}{
		{"gd1", "plan/知识库方案.md", "# 知识库方案\n第二行讲中文检索与 GIN 索引\n", "", ""},
		{"gd2", "my_dir/a.md", "Knowledge Base notes\nnothing else\n", "", ""},
		{"gd3", "myXdir/b.md", "knowledge base copy\n", "", ""},
		{"gd4", "private/draft.md", "知识库 私人草稿\n", bizknowledge.DocVisibilityPrivate, "7"},
	}
	for _, d := range docs {
		if _, err := repo.CreateDocument(ctx, biz.KnowledgeDocument{
			ID: d.id, CollectionID: "g1", RelPath: d.rel, Source: d.rel, Status: "indexed",
			ContentText: d.body, Visibility: d.vis, OwnerUserID: d.owner,
		}); err != nil {
			t.Fatal(err)
		}
		if d.vis != "" {
			// 插入口不落 visibility（可见性只走 UpdateDocumentVisibility），这里显式设置。
			if err := repo.UpdateDocumentVisibility(ctx, d.id, d.vis, d.owner, nil); err != nil {
				t.Fatal(err)
			}
		}
		if err := repo.InsertChunks(ctx, []biz.KnowledgeChunk{{
			ID: d.id + "-ch-0", DocID: d.id, CollectionID: "g1", Content: d.body,
		}}); err != nil {
			t.Fatal(err)
		}
	}
}

func grepViewer(ws string, uid int64) context.Context {
	return auth.NewContext(workspace.WithContext(context.Background(), ws), &auth.Auth{UserID: uid, Access: "member", WorkspaceID: ws})
}

func TestKnowledgeRepo_GrepDocuments_ScopeVisibilityAndPrefix(t *testing.T) {
	repo := setupKnowledgeSearchRepo(t)
	seedGrepDocs(t, repo)

	ids := func(docs []bizknowledge.Document) map[string]bool {
		m := map[string]bool{}
		for _, d := range docs {
			m[d.ID] = true
		}
		return m
	}

	got, err := repo.GrepDocuments(grepViewer("ws-a", 8), bizknowledge.DocumentGrepQuery{CollectionIDs: []string{"g1"}, Needle: "知识库", Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if m := ids(got); !m["gd1"] || m["gd4"] || len(m) != 1 {
		t.Fatalf("CJK grep must find gd1 and hide the private draft: %v", m)
	}
	got, _ = repo.GrepDocuments(grepViewer("ws-a", 7), bizknowledge.DocumentGrepQuery{CollectionIDs: []string{"g1"}, Needle: "知识库", Limit: 50})
	if m := ids(got); !m["gd4"] {
		t.Fatalf("owner should see own private draft: %v", m)
	}

	got, _ = repo.GrepDocuments(grepViewer("ws-a", 8), bizknowledge.DocumentGrepQuery{CollectionIDs: []string{"g1"}, Needle: "KNOWLEDGE BASE", Limit: 50})
	if m := ids(got); !m["gd2"] || !m["gd3"] {
		t.Fatalf("case-insensitive grep should match both notes: %v", m)
	}
	got, _ = repo.GrepDocuments(grepViewer("ws-a", 8), bizknowledge.DocumentGrepQuery{CollectionIDs: []string{"g1"}, Needle: "KNOWLEDGE BASE", CaseSensitive: true, Limit: 50})
	if len(got) != 0 {
		t.Fatalf("case-sensitive grep must not match lower/title case: %v", ids(got))
	}

	// `_` 是 LIKE 通配符：前缀 my_dir 不能命中 myXdir。
	got, _ = repo.GrepDocuments(grepViewer("ws-a", 8), bizknowledge.DocumentGrepQuery{CollectionIDs: []string{"g1"}, PathPrefix: "my_dir", Needle: "knowledge", Limit: 50})
	if m := ids(got); !m["gd2"] || m["gd3"] {
		t.Fatalf("path prefix must be literal: %v", m)
	}

	// 其他工作区看不到。
	got, _ = repo.GrepDocuments(grepViewer("ws-b", 8), bizknowledge.DocumentGrepQuery{CollectionIDs: []string{"g1"}, Needle: "知识库", Limit: 50})
	if len(got) != 0 {
		t.Fatalf("foreign workspace must not grep: %v", ids(got))
	}
}

func TestKnowledgeRepo_SearchTokens_ChineseLexicalAndBackfill(t *testing.T) {
	repo := setupKnowledgeSearchRepo(t)
	seedGrepDocs(t, repo)
	ctx := context.Background()

	// 中文问句经应用层二元组词元走 GIN 索引命中（simple 配置本身不切中文）。
	got, err := repo.SearchChunksBM25(ctx, biz.KnowledgeSearchQuery{CollectionID: "g1", Query: "中文检索", TopK: 5})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range got {
		if c.DocID == "gd1" {
			found = true
		}
	}
	if !found {
		t.Fatalf("Chinese query should hit gd1 via search_tokens, got %v", chunkIDs(got))
	}

	// 存量行（列出现前写入，search_tokens 为空）由启动回填补齐。
	if _, err := repo.data.Postgres().ExecContext(ctx, `UPDATE knowledge_chunks SET search_tokens = NULL WHERE collection_id = 'g1'`); err != nil {
		t.Fatal(err)
	}
	n, err := BackfillKnowledgeSearchTokens(ctx, repo.data.Postgres(), 2, loggateway.NewNoop())
	if err != nil {
		t.Fatal(err)
	}
	if n != 4 {
		t.Fatalf("backfill should fill all 4 chunks in batches of 2, got %d", n)
	}
	var missing int
	if err := repo.data.Postgres().QueryRowContext(ctx, `SELECT COUNT(*) FROM knowledge_chunks WHERE search_tokens IS NULL`).Scan(&missing); err != nil {
		t.Fatal(err)
	}
	if missing != 0 {
		t.Fatalf("rows still missing search tokens: %d", missing)
	}
	if again, _ := BackfillKnowledgeSearchTokens(ctx, repo.data.Postgres(), 2, loggateway.NewNoop()); again != 0 {
		t.Fatalf("backfill must be idempotent, second run filled %d", again)
	}
}
