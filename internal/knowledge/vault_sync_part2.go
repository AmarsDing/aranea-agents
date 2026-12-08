package knowledge

import (
	bizknowledge "aranea-agents/internal/biz/knowledge"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// RetryDegradedEmbeddings 按指数退避重试熔断中文档的向量补齐（SP2 #9）。
// 熔断窗口内的文档跳过（不打 API）；成功复位熔断并回填向量，失败递增计数加深退避。
// 单文档失败不阻塞后续文档。无语义层/无 embedder 时 no-op。
func (a *VaultSyncApplier) RetryDegradedEmbeddings(ctx context.Context, vault bizknowledge.Collection) error {
	if a.embedder == nil || strings.TrimSpace(vault.EmbeddingModel) == "" {
		return nil
	}
	docs, err := a.uc.ListEmbedDegradedDocuments(ctx, vault.ID, embedRetryBatchSize)
	if err != nil {
		return err
	}
	now := time.Now()
	for _, d := range docs {
		if !bizknowledge.EmbedCircuitAllow(d.EmbedFailCount, d.EmbedLastTried, now) {
			continue
		}
		if err := a.retryDocEmbeddings(ctx, d); err != nil {

			a.lg.Warn("vault embed retry failed; backoff deepened",
				loggateway.Str("vault_id", vault.ID),
				loggateway.Str("doc_id", d.ID),
				loggateway.Int("fail_count", d.EmbedFailCount+1),
				loggateway.Err(err),
			)
		}
	}
	return nil
}

// ErrVaultChunkShapeDrift 镜像正文按同步链规则重切出的块数与库里现存块数不一致：
// 这时提交会增删块（等于一次重新同步），不属于「只补向量」，交给文件同步或
// 全量重建处理。
var ErrVaultChunkShapeDrift = errors.New("vault chunk shape drift")

// BackfillDocEmbeddings 本地库补向量（启用语义层、索引修复用）：按同步链同一套
// Markdown 分块切出块、算向量，再走同步链同一个提交（diff commit）。提交按内容
// 把新旧块配对，现存块保留原 ID（形如 <doc>-v<N>-ch-<n>），只给缺当前维度的块
// 补向量；正文没变不写新版本行。块引用、块级链接都不动。
//
// 通用重嵌入管线（reembedOneDocument）按 512 字符重切，与同步链的块形状对不上，
// 会把全部块删了重建、换掉 ID，本地库不能走那条路。
//
// 失败（含嵌入服务不可用）加深该文档的熔断计数，由 RetryDegradedEmbeddings 按
// 退避重试；块数对不上时返回 ErrVaultChunkShapeDrift，不调嵌入服务。
func (a *VaultSyncApplier) BackfillDocEmbeddings(ctx context.Context, vault bizknowledge.Collection, doc bizknowledge.Document) error {
	if a.embedder == nil || strings.TrimSpace(vault.EmbeddingModel) == "" {
		return apierror.BadRequest(apierror.DomainKnowledge, "vault embedding backfill: collection has no semantic layer")
	}
	// A6 单篇上限与同步链同口径：同步链拒收的超大文档，补向量也不得把它重新索引。
	maxChunks := bizknowledge.DefaultMaxChunksPerDoc
	if a.uc != nil {
		if p := a.uc.GetCollectionIngestPolicy(ctx, vault.ID); p.MaxChunksPerDoc > 0 {
			maxChunks = p.MaxChunksPerDoc
		}
	}
	if len(doc.ContentText) > maxChunks*maxChunkBodyBytesPerChunk {
		return fmt.Errorf("%w: body %d bytes > %d", errDocChunkLimitExceeded, len(doc.ContentText), maxChunks*maxChunkBodyBytesPerChunk)
	}
	splits, err := SplitWithStrategy(ChunkByMarkdown, doc.ContentText, 0, 0)
	if err != nil {
		return err
	}
	if len(splits) > maxChunks {
		return fmt.Errorf("%w: %d > %d", errDocChunkLimitExceeded, len(splits), maxChunks)
	}
	if len(splits) != doc.ChunkCount {
		return fmt.Errorf("%w: doc %s has %d chunks, mirror text splits into %d",
			ErrVaultChunkShapeDrift, doc.ID, doc.ChunkCount, len(splits))
	}
	return a.embedSplitsAndCommit(ctx, vault.ID, doc, splits)
}

// retryDocEmbeddings 重嵌单文档：从镜像正文重分块 → embed → 提交补向量 → 复位熔断；
// 失败递增计数并刷新退避起点。
func (a *VaultSyncApplier) retryDocEmbeddings(ctx context.Context, doc bizknowledge.Document) error {
	splits, err := SplitWithStrategy(ChunkByMarkdown, doc.ContentText, 0, 0)
	if err != nil {
		return err
	}
	return a.embedSplitsAndCommit(ctx, doc.CollectionID, doc, splits)
}

// embedSplitsAndCommit embed → 走同步链的提交补向量 → 复位熔断；embed 失败加深熔断。
//
// 不能按「<doc>-ch-<n>」直接写侧表：那只是分块器给的临时 ID，提交时现存块保留
// 原 ID、新增块改名为带版本号的 <doc>-v<N>-ch-<n>，按临时 ID 写会一行都对不上
// （2026-12-08 实测：此前的重试路径因此从未写入过向量）。
func (a *VaultSyncApplier) embedSplitsAndCommit(ctx context.Context, collectionID string, doc bizknowledge.Document, splits []Chunk) error {
	if len(splits) == 0 {
		return nil
	}
	texts := make([]string, len(splits))
	for i, sp := range splits {
		texts[i] = sp.Content
	}
	vecs, err := a.embedder.Embed(ctx, texts)
	if err == nil && len(vecs) != len(splits) {
		err = apierror.Internal(apierror.DomainKnowledge,
			"vault embed retry: embedding count mismatch: expected %d, got %d", len(splits), len(vecs))
	}
	if err != nil {
		if uerr := a.uc.UpdateDocumentEmbedCircuit(ctx, doc.ID, doc.EmbedFailCount+1, time.Now()); uerr != nil {
			a.lg.Warn("vault sync: deepen embed circuit failed",
				loggateway.Str("doc_id", doc.ID),
				loggateway.Err(uerr),
			)
		}
		return err
	}

	chunks := make([]bizknowledge.Chunk, len(splits))
	for i, sp := range splits {
		chunks[i] = bizknowledge.Chunk{
			ID:           fmt.Sprintf("%s-ch-%d", doc.ID, sp.ChunkIndex), // 提交时按内容配对改成终态 ID
			DocID:        doc.ID,
			CollectionID: collectionID,
			Content:      sp.Content,
			ChunkIndex:   sp.ChunkIndex,
			MetadataJSON: "{}",
			Embedding:    vecs[i],
		}
	}
	// 与同步链 upsertDoc 同序：indexing → 提交（提交内落 indexed）。
	if err := a.uc.UpdateDocumentStatus(ctx, doc.ID, "indexing", "", doc.ChunkCount); err != nil {
		return err
	}
	// 正文版本守卫：提交前正文若已被同步改掉，提交返回冲突，不覆盖新版本。
	versionCtx := bizknowledge.WithDocumentContentVersion(ctx, doc.ID, doc.ContentText)
	if _, err := a.uc.CommitIndexedDocument(versionCtx, collectionID, doc.ID, chunks, 0); err != nil {
		// 提交是单事务，失败时块原样未动、词法索引照常可用：状态还回 indexed，
		// 不把文档标成失败。
		if serr := a.uc.UpdateDocumentStatus(ctx, doc.ID, "indexed", "", doc.ChunkCount); serr != nil {
			a.lg.Warn("vault embed backfill: restore indexed status failed",
				loggateway.Str("doc_id", doc.ID),
				loggateway.Err(serr),
			)
		}
		return err
	}
	if doc.EmbedFailCount == 0 && doc.EmbedLastTried.IsZero() {
		return nil
	}
	return a.uc.UpdateDocumentEmbedCircuit(ctx, doc.ID, 0, time.Time{})
}
