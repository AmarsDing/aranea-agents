package knowledge

import (
	"context"
	"errors"
	"strings"
	"testing"

	bizknowledge "aranea-agents/internal/biz/knowledge"
)

// 词法库镜像（同步时无语义层）启用语义层后补向量：块 ID 与内容不变，只补上向量。
func TestVaultSyncApplier_BackfillDocEmbeddings_KeepsChunksAddsVectors(t *testing.T) {
	root := t.TempDir()
	writeVaultFile(t, root, "a.md", testVaultMD)

	repo := newVaultSyncMemRepo()
	lexical := bizknowledge.Collection{ID: "col1", RootPath: root}
	repo.collections[lexical.ID] = lexical

	emb := &vaultSyncStubEmbedder{dim: 3}
	applier := newTestApplier(repo, emb)
	if err := applier.ApplyEvents(context.Background(), lexical, []bizknowledge.ChangeEvent{createdEvent("a.md", testVaultMD)}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if emb.calls != 0 {
		t.Fatalf("lexical vault must not embed during sync, calls=%d", emb.calls)
	}
	before := map[string]string{}
	for _, ch := range repo.chunks {
		if len(ch.Embedding) != 0 {
			t.Fatalf("precondition: lexical chunk %s already has a vector", ch.ID)
		}
		before[ch.ID] = ch.Content
	}
	var doc bizknowledge.Document
	for _, d := range repo.documents {
		doc = d
	}

	semantic := lexical
	semantic.EmbeddingModel, semantic.Dim = "BAAI/bge-m3", 3
	if err := applier.BackfillDocEmbeddings(context.Background(), semantic, doc); err != nil {
		t.Fatalf("backfill: %v", err)
	}
	if len(repo.chunks) != len(before) {
		t.Fatalf("chunk count changed: %d → %d", len(before), len(repo.chunks))
	}
	for _, ch := range repo.chunks {
		content, ok := before[ch.ID]
		if !ok || content != ch.Content {
			t.Fatalf("chunk %s changed or is new; backfill must not re-chunk", ch.ID)
		}
		if len(ch.Embedding) != 3 {
			t.Fatalf("chunk %s: vector dims=%d, want 3", ch.ID, len(ch.Embedding))
		}
	}
}

// 镜像正文切出的块数与库里不一致：不调嵌入服务，返回 ErrVaultChunkShapeDrift。
func TestVaultSyncApplier_BackfillDocEmbeddings_ShapeDrift(t *testing.T) {
	repo := newVaultSyncMemRepo()
	vault := bizknowledge.Collection{ID: "col1", RootPath: t.TempDir(), EmbeddingModel: "m", Dim: 3}
	emb := &vaultSyncStubEmbedder{dim: 3}
	applier := newTestApplier(repo, emb)
	doc := bizknowledge.Document{ID: "d1", CollectionID: vault.ID, ContentText: testVaultMD, ChunkCount: 999}

	err := applier.BackfillDocEmbeddings(context.Background(), vault, doc)
	if !errors.Is(err, ErrVaultChunkShapeDrift) {
		t.Fatalf("err=%v, want ErrVaultChunkShapeDrift", err)
	}
	if emb.calls != 0 {
		t.Fatalf("drifted doc must not call the embedder, calls=%d", emb.calls)
	}
}

// 集合没有语义层（或没有嵌入器）时拒绝补向量。
func TestVaultSyncApplier_BackfillDocEmbeddings_RequiresSemanticLayer(t *testing.T) {
	repo := newVaultSyncMemRepo()
	applier := newTestApplier(repo, &vaultSyncStubEmbedder{dim: 3})
	doc := bizknowledge.Document{ID: "d1", ContentText: testVaultMD, ChunkCount: 1}
	if err := applier.BackfillDocEmbeddings(context.Background(), bizknowledge.Collection{ID: "c"}, doc); err == nil {
		t.Fatal("backfill on a lexical collection must fail")
	}
}

// 补向量与同步链同一个单篇上限：超限正文直接拒绝，不调嵌入服务。
func TestVaultSyncApplier_BackfillDocEmbeddings_RespectsChunkLimit(t *testing.T) {
	repo := newVaultSyncMemRepo()
	vault := bizknowledge.Collection{ID: "col1", RootPath: t.TempDir(), EmbeddingModel: "m", Dim: 3}
	emb := &vaultSyncStubEmbedder{dim: 3}
	applier := newTestApplier(repo, emb)
	huge := strings.Repeat("x", bizknowledge.DefaultMaxChunksPerDoc*maxChunkBodyBytesPerChunk+1)
	doc := bizknowledge.Document{ID: "d1", CollectionID: vault.ID, ContentText: huge, ChunkCount: 1}

	err := applier.BackfillDocEmbeddings(context.Background(), vault, doc)
	if !isChunkLimitExceededErr(err) {
		t.Fatalf("err=%v, want chunk limit exceeded", err)
	}
	if emb.calls != 0 {
		t.Fatalf("oversized doc must not call the embedder, calls=%d", emb.calls)
	}
}
