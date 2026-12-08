package service

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	v1 "aranea-agents/api/kratos/knowledge/v1"
	"aranea-agents/internal/biz"
	bizknowledge "aranea-agents/internal/biz/knowledge"

	"github.com/stretchr/testify/require"
)

// vaultBackfillStub 实现 VaultSyncController + vaultEmbeddingBackfiller，记录补向量调用。
type vaultBackfillStub struct {
	mu     sync.Mutex
	calls  map[string]biz.KnowledgeCollection // docID → 调用时看到的集合
	failOn map[string]bool
}

func newVaultBackfillStub() *vaultBackfillStub {
	return &vaultBackfillStub{calls: map[string]biz.KnowledgeCollection{}, failOn: map[string]bool{}}
}

func (s *vaultBackfillStub) StartVault(biz.KnowledgeCollection) {}
func (s *vaultBackfillStub) StopVault(string)                   {}
func (s *vaultBackfillStub) ReindexVault(context.Context, biz.KnowledgeCollection) error {
	return nil
}

func (s *vaultBackfillStub) BackfillVaultEmbeddings(_ context.Context, vault biz.KnowledgeCollection, doc biz.KnowledgeDocument) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls[doc.ID] = vault
	if s.failOn[doc.ID] {
		return errors.New("embed service down")
	}
	return nil
}

func (s *vaultBackfillStub) called(docID string) (biz.KnowledgeCollection, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.calls[docID]
	return c, ok
}

func seedLocalVault(t *testing.T, repo *reembedRepo, id string) {
	t.Helper()
	_, err := repo.CreateCollection(context.Background(), biz.KnowledgeCollection{
		ID: id, Name: id, Workspace: "ws-1",
		VaultBackend: bizknowledge.VaultBackendLocal, RootPath: `E:\teamwork\docs`,
	})
	require.NoError(t, err)
}

func seedVaultDoc(t *testing.T, repo *reembedRepo, id, colID string, chunks int) {
	t.Helper()
	_, err := repo.CreateDocument(context.Background(), biz.KnowledgeDocument{
		ID: id, CollectionID: colID, Source: id + ".md", RelPath: id + ".md",
		ContentText: "# 标题\n\n正文 " + id, Status: "indexed", ChunkCount: chunks,
		CreatedAt: "2026-12-08T00:00:00Z",
	})
	require.NoError(t, err)
}

// 本地库启用语义层：已有块的文档只补向量（同步链形状），不删块、不按 512 字符重切；
// 补向量时看到的集合已带上新绑定的模型。没有块的文档仍走通用管线。
func TestEnableCollectionSemantic_LocalVaultBackfillsWithoutRechunking(t *testing.T) {
	repo := newReembedRepo()
	seedLocalVault(t, repo, "c-vault")
	seedVaultDoc(t, repo, "v1", "c-vault", 3)
	seedVaultDoc(t, repo, "v2", "c-vault", 5)
	seedVaultDoc(t, repo, "v-nochunks", "c-vault", 0)
	svc, _ := newSemanticService(repo, semanticStubEmbedder{model: "BAAI/bge-m3", dim: 3, configured: true})
	stub := newVaultBackfillStub()
	svc.SetVaultSyncController(stub)

	resp, err := svc.EnableCollectionSemantic(reembedTenantCtx(), &v1.EnableCollectionSemanticRequest{CollectionId: "c-vault"})
	require.NoError(t, err)
	require.EqualValues(t, 3, resp.GetEnqueuedDocs())

	require.Eventually(t, func() bool {
		_, a := stub.called("v1")
		_, b := stub.called("v2")
		d, e := repo.GetDocument(context.Background(), "v-nochunks")
		return a && b && e == nil && d.Status == "indexed" && d.ChunkCount > 0
	}, 3*time.Second, 10*time.Millisecond)

	for _, id := range []string{"v1", "v2"} {
		col, _ := stub.called(id)
		require.Equal(t, "BAAI/bge-m3", col.EmbeddingModel, "backfill must see the new binding")
		require.Zero(t, repo.deletedCount(id), "local vault chunks must not be deleted")
		require.Empty(t, repo.insertedFor(id), "local vault chunks must not be re-chunked")
	}
	_, nochunk := stub.called("v-nochunks")
	require.False(t, nochunk, "a doc without chunks has nothing to backfill; it goes through the generic pipeline")
}

// 索引修复：本地库补向量失败计入 failed；熔断退避中的文档跳过、不占本轮配额。
func TestRepairPendingKnowledgeIndexes_LocalVaultBackfillAndCircuit(t *testing.T) {
	repo := newReembedRepo()
	seedLocalVault(t, repo, "c-vault")
	_, err := repo.EnableCollectionSemantic(context.Background(), "c-vault", "BAAI/bge-m3", 3)
	require.NoError(t, err)
	seedVaultDoc(t, repo, "ok", "c-vault", 2)
	seedVaultDoc(t, repo, "down", "c-vault", 2)
	_, err = repo.CreateDocument(context.Background(), biz.KnowledgeDocument{
		ID: "backoff", CollectionID: "c-vault", Source: "backoff.md", RelPath: "backoff.md",
		ContentText: "# x\n\ny", Status: "indexed", ChunkCount: 2, CreatedAt: "2026-12-08T00:00:01Z",
		EmbedFailCount: 3, EmbedLastTried: time.Now(),
	})
	require.NoError(t, err)
	svc, _ := newSemanticService(repo, semanticStubEmbedder{model: "BAAI/bge-m3", dim: 3, configured: true})
	stub := newVaultBackfillStub()
	stub.failOn["down"] = true
	svc.SetVaultSyncController(stub)

	repaired, failed, err := svc.RepairPendingKnowledgeIndexes(context.Background(), 20)
	require.NoError(t, err)
	require.Equal(t, 1, repaired)
	require.Equal(t, 1, failed)
	_, tried := stub.called("backoff")
	require.False(t, tried, "doc inside its embed back-off window must be skipped")
	require.Zero(t, repo.deletedCount("ok"))
	require.Empty(t, repo.insertedFor("ok"))
}

// 团队库（PG 为真相源）不走补向量，仍由通用管线重建。
func TestRepairOneDocument_TeamCollectionUsesGenericPipeline(t *testing.T) {
	repo := newReembedRepo()
	_, err := repo.CreateCollection(context.Background(), biz.KnowledgeCollection{
		ID: "c-team", Name: "c-team", Workspace: "ws-1", VaultBackend: bizknowledge.VaultBackendTeam,
		EmbeddingModel: "BAAI/bge-m3", Dim: 3,
	})
	require.NoError(t, err)
	svc, _ := newSemanticService(repo, semanticStubEmbedder{model: "BAAI/bge-m3", dim: 3, configured: true})
	svc.SetVaultSyncController(newVaultBackfillStub())
	col, err := repo.GetCollection(context.Background(), "c-team")
	require.NoError(t, err)
	require.False(t, svc.usesVaultEmbeddingBackfill(svc.embedder, col, biz.KnowledgeDocument{ChunkCount: 4}, 0, 0, ""))
}

// 本地库里同步链拒收（error）的文档：即使块被清理后「没有块、有正文」，索引修复
// 也不得替它重建索引（2026-12-08 回归：两篇 10MB HTML 被通用管线重切出 4.2 万块）。
func TestRepairPendingKnowledgeIndexes_SkipsLocalVaultErrorDocs(t *testing.T) {
	repo := newReembedRepo()
	seedLocalVault(t, repo, "c-vault")
	_, err := repo.EnableCollectionSemantic(context.Background(), "c-vault", "BAAI/bge-m3", 3)
	require.NoError(t, err)
	_, err = repo.CreateDocument(context.Background(), biz.KnowledgeDocument{
		ID: "huge", CollectionID: "c-vault", Source: "huge.html", RelPath: "huge.html",
		ContentText: "# 超大文件\n\n正文", Status: "error", ChunkCount: 0,
		ErrorMessage: "document chunk count exceeds limit", CreatedAt: "2026-12-08T00:00:00Z",
	})
	require.NoError(t, err)
	svc, _ := newSemanticService(repo, semanticStubEmbedder{model: "BAAI/bge-m3", dim: 3, configured: true})
	stub := newVaultBackfillStub()
	svc.SetVaultSyncController(stub)

	repaired, failed, err := svc.RepairPendingKnowledgeIndexes(context.Background(), 20)
	require.NoError(t, err)
	require.Zero(t, repaired)
	require.Zero(t, failed, "a vault-rejected doc must be skipped, not counted as a failure every pass")
	require.Empty(t, repo.insertedFor("huge"), "rejected local vault doc must not be re-chunked")
	_, tried := stub.called("huge")
	require.False(t, tried)
	d, err := repo.GetDocument(context.Background(), "huge")
	require.NoError(t, err)
	require.Equal(t, "error", d.Status)
}
