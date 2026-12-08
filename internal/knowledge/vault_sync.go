package knowledge

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	bizknowledge "aranea-agents/internal/biz/knowledge"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"
)

// VaultSyncApplier 把 SyncEngine 产出的文件变更事件应用到派生索引（P1-3）：
// 文档镜像（documents 表）+ chunks（可选 embedding，无语义层写 NULL）。
//
// 可靠性契约：content_hash 只在 chunks 索引成功后落库——索引失败时下轮扫描
// 仍判为变更（DB hash 落后），自动重试自愈。
type VaultSyncApplier struct {
	uc            *bizknowledge.Usecase
	filer         *bizknowledge.VaultFiler
	embedder      Embedder // nil = 无语义层（R-4）
	lg            loggateway.Logger
	summaryHook   func(root, relPath string)                                          // nil = 不触发摘要生成
	entityHook    func(collectionID, docID string)                                    // nil = 不触发实体抽取
	relationHook  func(collectionID, docID string)                                    // nil = 不触发 typed 关系抽取
	diffStatsHook func(collectionID, docID string, stats bizknowledge.ChunkDiffStats) // nil = 不发 diff 帧（G-32 T5）
	compiler      BodyCompiler                                                        // nil = 二进制文件降级 error（M0）
	visionQueue   *ExtractQueue                                                       // nil = 图片在同步循环内联识别（12-08 前行为）
}

// BodyCompiler 把需抽取的文件（office/图片）原始字节编译为 Markdown 正文（M0 摄取编译）。
// 由 ExtractorRegistry 适配实现；文本直读文件不经过本端口（保留 frontmatter 解析）。
// 返回：编译后 Markdown 正文 + 原件 MIME（不能用正文格式覆盖原件类型）。
type BodyCompiler interface {
	Compile(ctx context.Context, relPath string, raw []byte) (body string, mimeType string, err error)
}

// NewVaultSyncApplier 构造。lg 为 nil 时使用 Noop。
func NewVaultSyncApplier(uc *bizknowledge.Usecase, filer *bizknowledge.VaultFiler, embedder Embedder, lg loggateway.Logger) *VaultSyncApplier {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &VaultSyncApplier{
		uc:       uc,
		filer:    filer,
		embedder: embedder,
		lg:       lg.With(loggateway.Domain("knowledge")),
	}
}

// SetSummaryHook 注入摘要卡 stale 触发器（P2-2）：索引成功且摘要过期时调用。
// 同步/异步由装配方决定（生产：safego.Go 异步包装；测试：同步闭包）。
func (a *VaultSyncApplier) SetSummaryHook(hook func(root, relPath string)) {
	a.summaryHook = hook
}

// SetEntityHook 注入实体共现抽取触发器（P2-4 entity 轨）：索引成功后调用。
// 同步/异步约定同 SetSummaryHook；extractor 内部按 docID+contentHash 幂等。
func (a *VaultSyncApplier) SetEntityHook(hook func(collectionID, docID string)) {
	a.entityHook = hook
}

// SetRelationHook 注入 typed 关系抽取触发器：索引成功后调用（与实体钩子同生命周期）。
// 冷文档不再等热度工人；抽取器内部 content_hash 幂等。
func (a *VaultSyncApplier) SetRelationHook(hook func(collectionID, docID string)) {
	a.relationHook = hook
}

// SetDiffStatsHook 注入 diff-commit 成功统计消费钩子（G-32 T5 决策9）：索引
// 成功提交后调用（stats.Exact=false 的退化路径零发布由 service 帧函数兜底判，
// 本层不二判）。同步/异步约定同 SetSummaryHook；生产接线=
// service.PublishKnowledgeChunksDiffFrame（producer=vault）。
func (a *VaultSyncApplier) SetDiffStatsHook(hook func(collectionID, docID string, stats bizknowledge.ChunkDiffStats)) {
	a.diffStatsHook = hook
}

// SetCompiler 注入二进制编译端口（M0 摄取编译）：office/图片经抽取器编译为 Markdown。
// nil（默认）时二进制文件降级 status=error，不 panic；文本直读文件不经过本端口。
func (a *VaultSyncApplier) SetCompiler(c BodyCompiler) {
	a.compiler = c
}

// ApplyEvents 顺序应用一批变更事件。单事件失败不阻塞后续事件（记录日志），
// 返回首个错误供调用方标记 sync_state。
func (a *VaultSyncApplier) ApplyEvents(ctx context.Context, vault bizknowledge.Collection, events []bizknowledge.ChangeEvent) error {
	return a.applyEvents(ctx, vault, events, false)
}

// ApplyEventsForced 同 ApplyEvents，但绕过幂等短路（hash 一致也强制重建 chunks）。
// 用于 ReindexVault（P1-4）：索引损坏/embedding 模型升级/分块策略变更后的全量修复。
func (a *VaultSyncApplier) ApplyEventsForced(ctx context.Context, vault bizknowledge.Collection, events []bizknowledge.ChangeEvent) error {
	return a.applyEvents(ctx, vault, events, true)
}

// ApplyOne 立即应用单个文件变更（G1-B2：树内新建文档不等同步轮询）。
// 实现 bizknowledge.VaultDocApplier 端口。幂等：文件 hash 未变时 upsertDoc 短路。
func (a *VaultSyncApplier) ApplyOne(ctx context.Context, vault bizknowledge.Collection, relPath string) error {
	snap, err := a.filer.SnapshotDoc(vault.RootPath, relPath)
	if err != nil {
		return err
	}
	return a.applyOne(ctx, vault, bizknowledge.ChangeEvent{
		Type:     bizknowledge.ChangeCreated,
		RelPath:  snap.RelPath,
		Snapshot: snap,
	}, false)
}

func (a *VaultSyncApplier) applyEvents(ctx context.Context, vault bizknowledge.Collection, events []bizknowledge.ChangeEvent, force bool) error {
	var firstErr error
	for _, ev := range events {
		if err := a.applyOne(ctx, vault, ev, force); err != nil {
			a.lg.Error("vault sync apply failed",
				loggateway.Str("vault_id", vault.ID),
				loggateway.Str("rel_path", ev.RelPath),
				loggateway.Err(err),
			)
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func (a *VaultSyncApplier) applyOne(ctx context.Context, vault bizknowledge.Collection, ev bizknowledge.ChangeEvent, force bool) error {
	switch ev.Type {
	case bizknowledge.ChangeCreated, bizknowledge.ChangeModified:
		return a.upsertDoc(ctx, vault, ev, force)
	case bizknowledge.ChangeDeleted:
		return a.deleteDoc(ctx, vault, ev.RelPath)
	case bizknowledge.ChangeMoved:
		return a.moveDoc(ctx, vault, ev)
	default:
		return nil
	}
}

// upsertDoc 创建/重建文档镜像与 chunks。force=true 时跳过幂等短路（reindex 场景）。
// 顺序：建/更文档行 → 删旧 chunks → 分块（+可选 embed）→ 插入 → 回写 hash → 状态/计数。
func (a *VaultSyncApplier) upsertDoc(ctx context.Context, vault bizknowledge.Collection, ev bizknowledge.ChangeEvent, force bool) error {
	existing, getErr := a.uc.GetDocumentByRelPath(ctx, vault.ID, ev.RelPath)
	notFound := apierror.IsCode(getErr, apierror.CodeNotFound)
	if getErr != nil && !notFound {
		return getErr
	}
	// 幂等短路：DB hash 已与文件一致且已处于终态（indexed / pending_vision / empty）。
	// force（reindex）时绕过——必须重建 chunks。
	if !force && !notFound && ev.Snapshot.Hash != "" && existing.ContentHash == ev.Snapshot.Hash &&
		(existing.Status == "indexed" || existing.Status == "pending_vision" || existing.Status == "empty") {
		return nil
	}
	policy := a.uc.GetCollectionIngestPolicy(ctx, vault.ID)
	tier := policy.TierForRelPath(ev.RelPath)

	// B1 丙档（gamma「原料」）：只登记路径、大小、哈希、mtime，不切块、不调模型。
	if tier == bizknowledge.IndexTierGamma {
		doc, derr := a.upsertCompiledDoc(ctx, vault, ev, "", mimeTypeFor(ev.RelPath), notFound, existing)
		if derr != nil {
			return derr
		}
		docDelta := 0
		if notFound || existing.ContentHash == "" {
			docDelta = 1
		}
		if _, err := a.uc.CommitIndexedDocumentMeta(ctx, vault.ID, doc.ID, nil, docDelta, bizknowledge.DocumentSyncMeta{
			ContentHash: ev.Snapshot.Hash,
		}); err != nil {
			return err
		}
		_ = a.uc.UpdateDocumentSyncSnapshot(ctx, doc.ID, string(tier), ev.Snapshot.ModTime)
		return nil
	}
	// 编译失败退避（S14-image n_ctx 溢出）：hash 未落库导致每 tick 重试。
	// 复用 embed 熔断计数——图片在编译成功前不会走 embed。
	if !force && !notFound && existing.Status == "error" && bizknowledge.NeedsExtraction(ev.RelPath) &&
		!bizknowledge.EmbedCircuitAllow(existing.EmbedFailCount, existing.EmbedLastTried, time.Now()) {
		a.lg.Warn("vault extract backoff; skip compile this tick",
			loggateway.Str("vault_id", vault.ID),
			loggateway.Str("rel_path", ev.RelPath),
			loggateway.Int("fail_count", existing.EmbedFailCount),
		)
		return nil
	}

	// M0 摄取编译：需抽取文件（office/图片）经编译端口得 Markdown；文本直读走 ReadDoc（保留 frontmatter）。
	var body, mimeType string
	var fm bizknowledge.DocFrontmatter
	if bizknowledge.NeedsExtraction(ev.RelPath) {
		// 12-08：图片交给后台识别队列，同步循环不等视觉模型（后台任务带内联标记回到这里）。
		if a.visionQueue != nil && bizknowledge.IsImageExt(ev.RelPath) && !inlineVision(ctx) {
			return a.queueVision(ctx, vault, ev, notFound, existing, tier)
		}
		raw, rerr := a.readRawBytes(vault.RootPath, ev.RelPath)
		if rerr != nil {
			return rerr
		}
		if a.compiler == nil {
			// 无编译端口：建文档行标 error 降级（下轮重试），不 panic。
			doc, cerr := a.upsertCompiledDoc(ctx, vault, ev, "", mimeTypeFor(ev.RelPath), notFound, existing)
			if cerr != nil {
				return cerr
			}
			err := apierror.Internal("knowledge", "no body compiler configured for %q", ev.RelPath)
			a.markError(ctx, doc.ID, doc.ChunkCount, err)
			return err
		}
		md, _, cerr := a.compiler.Compile(ctx, ev.RelPath, raw)
		if cerr != nil {
			doc, derr := a.upsertCompiledDoc(ctx, vault, ev, "", mimeTypeFor(ev.RelPath), notFound, existing)
			if derr != nil {
				return derr
			}
			// A4：视觉模型不可用（未配置，或调用被拒 401/403）是配置状态而非文件错误——标为 pending_vision
			// 并落 hash，不重试、不计入同步失败；配好模型后经 retry-vision 一键补处理。
			if reason, ok := visionDeferReason(cerr); ok {
				if merr := a.uc.MarkDocumentPendingVision(ctx, doc.ID, ev.Snapshot.Hash, reason); merr != nil {
					a.lg.Warn("vault sync: mark pending_vision failed",
						loggateway.Str("doc_id", doc.ID),
						loggateway.Err(merr),
					)
				}
				_ = a.uc.UpdateDocumentSyncSnapshot(ctx, doc.ID, string(tier), ev.Snapshot.ModTime)
				return nil
			}
			a.markError(ctx, doc.ID, doc.ChunkCount, cerr)
			failCount := existing.EmbedFailCount + 1
			if notFound {
				failCount = 1
			}
			if uerr := a.uc.UpdateDocumentEmbedCircuit(ctx, doc.ID, failCount, time.Now()); uerr != nil {
				a.lg.Warn("vault sync: record extract circuit failure failed",
					loggateway.Str("doc_id", doc.ID),
					loggateway.Err(uerr),
				)
			}
			if isContextOverflow(cerr) {
				a.lg.Warn("vault vision extract context overflow; raise OLLAMA_CONTEXT_LENGTH and wait for backoff",
					loggateway.Str("vault_id", vault.ID),
					loggateway.Str("rel_path", ev.RelPath),
					loggateway.Int("fail_count", failCount),
					loggateway.Err(cerr),
				)
			}
			return cerr
		}
		body, mimeType = md, mimeTypeFor(ev.RelPath)
		if !notFound && existing.EmbedFailCount > 0 {
			if uerr := a.uc.UpdateDocumentEmbedCircuit(ctx, existing.ID, 0, time.Time{}); uerr != nil {
				a.lg.Warn("vault sync: reset extract circuit failed",
					loggateway.Str("doc_id", existing.ID),
					loggateway.Err(uerr),
				)
			}
			existing.EmbedFailCount = 0
		}
	} else {
		vdoc, err := a.filer.ReadDoc(vault.RootPath, ev.RelPath)
		if err != nil {
			return err
		}
		body, mimeType = vdoc.Body, "text/markdown"
		fm = vdoc.Frontmatter
	}

	var doc bizknowledge.Document
	var err error
	if notFound {
		// ContentHash 留空：索引成功后才经 UpdateDocumentSyncMeta 落库（失败可重试）。
		doc, err = a.uc.CreateDocument(ctx, bizknowledge.Document{
			CollectionID: vault.ID,
			Source:       ev.RelPath,
			MimeType:     mimeType,
			SizeBytes:    ev.Snapshot.Size,
			RelPath:      ev.RelPath,
			ContentText:  body,
			Organized:    true,
			Summary:      fm.Summary,
			SummaryHash:  fm.SummaryHash,
			Tags:         fm.Tags,
			DocType:      fm.Type,
		})
		if err != nil {
			return err
		}
	} else {
		doc = existing
		if err := a.uc.UpdateDocumentContent(ctx, doc.ID, body, true); err != nil {
			return err
		}
	}
	if err := a.uc.UpdateDocumentStatus(ctx, doc.ID, "indexing", "", doc.ChunkCount); err != nil {
		return err
	}

	// B1：乙档（beta「参考」）只做词法索引，跳过向量化；甲档（alpha）按熔断窗口允许向量化。
	allowEmbed := tier == bizknowledge.IndexTierAlpha &&
		bizknowledge.EmbedCircuitAllow(existing.EmbedFailCount, existing.EmbedLastTried, time.Now())
	chunks, embedOutcome, err := a.buildChunksWithLimit(ctx, vault, doc.ID, body, allowEmbed, policy.MaxChunksPerDoc)
	if err != nil {
		if isChunkLimitExceededErr(err) {
			// A6：超过单篇分块上限时拒收并落 hash 防无限重试，不把整轮同步标红。
			a.markError(ctx, doc.ID, doc.ChunkCount, err)
			_ = a.uc.UpdateDocumentSyncSnapshot(ctx, doc.ID, string(tier), ev.Snapshot.ModTime)
			a.lg.Warn("vault doc rejected: chunk limit exceeded",
				loggateway.Str("vault_id", vault.ID),
				loggateway.Str("rel_path", ev.RelPath),
				loggateway.Err(err),
			)
			return nil
		}
		a.markError(ctx, doc.ID, doc.ChunkCount, err)
		return err
	}
	// B5：分块数为 0 时标为 empty 终态，避免索引修复任务反复空转。
	if len(chunks) == 0 {
		if merr := a.uc.MarkDocumentEmpty(ctx, doc.ID, ev.Snapshot.Hash); merr != nil {
			a.lg.Warn("vault sync: mark empty failed",
				loggateway.Str("doc_id", doc.ID),
				loggateway.Err(merr),
			)
		}
		_ = a.uc.UpdateDocumentSyncSnapshot(ctx, doc.ID, string(tier), ev.Snapshot.ModTime)
		return nil
	}

	// 计数：唯看 content_hash 空白度（G-38 W9 收口 W3 挂账——与 sourcesync
	// applier #D1 同宗同策）：content_hash 只随成功提交落库（
	// CommitIndexedDocumentMeta 事务内回写），非空⇒此前已计数（含 error 残态
	// 重试——旧 status 口径在「indexed→error(re-ingest 败)→重试」序列双倍
	// 计数）；空⇒首次成功提交=计 1。compiler==nil 路径 hash 恒空故恒计 1
	// 恰好对齐「首次计入发生在编译成功后」语义。
	docDelta := 0
	if notFound || existing.ContentHash == "" {
		docDelta = 1
	}
	// 索引成功：chunks 替换 + hash/摘要卡 + indexed + 集合计数同一提交。
	commitStats, err := a.uc.CommitIndexedDocumentMeta(ctx, vault.ID, doc.ID, chunks, docDelta, bizknowledge.DocumentSyncMeta{
		ContentHash: ev.Snapshot.Hash,
		Summary:     fm.Summary,
		SummaryHash: fm.SummaryHash,
		Tags:        fm.Tags,
		DocType:     fm.Type,
	})
	if err != nil {
		a.markError(ctx, doc.ID, doc.ChunkCount, err)
		return err
	}
	// G-32 T5 决策9：vault 通道自此有帧（原静默），producer=vault（装配侧打标）。
	if a.diffStatsHook != nil {
		a.diffStatsHook(vault.ID, doc.ID, commitStats)
	}

	// SP2 #9 熔断状态维护：embed 失败递增计数（退避加深，K3 降级）；embed 成功且
	// 曾有失败 → 复位。熔断窗口内未尝试（skipped）时计数保持不变。
	switch embedOutcome {
	case embedFailed:
		if err := a.uc.UpdateDocumentEmbedCircuit(ctx, doc.ID, existing.EmbedFailCount+1, time.Now()); err != nil {
			a.lg.Warn("vault sync: record embed circuit failure failed",
				loggateway.Str("doc_id", doc.ID),
				loggateway.Err(err),
			)
		}
		a.lg.Warn("vault embed failed; degraded to lexical-only indexing",
			loggateway.Str("vault_id", vault.ID),
			loggateway.Str("rel_path", ev.RelPath),
			loggateway.Int("fail_count", existing.EmbedFailCount+1),
		)
	case embedOK:
		if existing.EmbedFailCount > 0 {
			if err := a.uc.UpdateDocumentEmbedCircuit(ctx, doc.ID, 0, time.Time{}); err != nil {
				a.lg.Warn("vault sync: reset embed circuit failed",
					loggateway.Str("doc_id", doc.ID),
					loggateway.Err(err),
				)
			}
		}
	}

	a.lg.Debug("vault doc indexed",
		loggateway.Str("vault_id", vault.ID),
		loggateway.Str("rel_path", ev.RelPath),
		loggateway.Int("chunks", len(chunks)),
	)
	// SP1-C 块级双链：解析 [[...]] 重建块/refs 索引并投影 explicit 文档轨
	// （失败仅降级记日志，不回滚索引；未接线块端口时 no-op）。
	if err := a.rebuildBlockIndex(ctx, vault, doc.ID, body); err != nil {
		a.lg.Warn("vault block index rebuild failed",
			loggateway.Str("vault_id", vault.ID),
			loggateway.Str("rel_path", ev.RelPath),
			loggateway.Err(err),
		)
	}
	// B1/B4：持久化文档索引档位与文件修改时间（重启后直接复用 mtime 预筛）。
	_ = a.uc.UpdateDocumentSyncSnapshot(ctx, doc.ID, string(tier), ev.Snapshot.ModTime)
	// P2-4 entity 轨 & typed 关系 & 摘要卡：仅甲档（alpha「知识」）触发，乙/丙档不再调用大模型（B1/B3）。
	if tier == bizknowledge.IndexTierAlpha {
		if a.entityHook != nil {
			a.entityHook(vault.ID, doc.ID)
		}
		if a.relationHook != nil {
			a.relationHook(vault.ID, doc.ID)
		}
		if a.summaryHook != nil && bizknowledge.SummaryStale(body, fm.SummaryHash) {
			a.summaryHook(vault.RootPath, ev.RelPath)
		}
	}
	return nil
}

// rebuildBlockIndex 重建该文档的块级派生索引（块/refs 物化 + explicit 轨投影）。
// 委托 biz 公共实现（SP1-C；语义：候选来自 DB 镜像最终一致，悬空引用转 dangling）。
func (a *VaultSyncApplier) rebuildBlockIndex(ctx context.Context, vault bizknowledge.Collection, docID, body string) error {
	return a.uc.RebuildBlockIndex(ctx, vault.ID, docID, body)
}

// embedOutcome 表示本轮 embed 尝试结果（SP2 #9）。
type embedOutcome int

const (
	embedSkipped embedOutcome = iota // 无语义层或熔断窗口内：未尝试
	embedOK                          // 尝试成功
	embedFailed                      // 尝试失败：降级写 NULL 向量
)

// buildChunks 分块 + 可选 embed。无语义层（embedding_model 空或 embedder nil）或
// 熔断窗口内（allowEmbed=false）时 Embedding 留空（data 层写 NULL，R-4 降级）。
// SP2 #9：embed 失败不再返回 error——词法索引不被语义故障绑架，降级 NULL 向量继续，
// 熔断计数由调用方维护。
func (a *VaultSyncApplier) buildChunks(ctx context.Context, vault bizknowledge.Collection, docID, body string, allowEmbed bool) ([]bizknowledge.Chunk, embedOutcome, error) {
	return a.buildChunksWithLimit(ctx, vault, docID, body, allowEmbed, bizknowledge.DefaultMaxChunksPerDoc)
}

func (a *VaultSyncApplier) buildChunksWithLimit(ctx context.Context, vault bizknowledge.Collection, docID, body string, allowEmbed bool, maxChunks int) ([]bizknowledge.Chunk, embedOutcome, error) {
	// A6 前置闸：正文字节数远超分块上限时直接拒收，不进分块器。Markdown 分块器对超长单行
	//（如内联 base64 图片的大 HTML）近似二次复杂度，10MB 级文件能卡住同步数十分钟，
	// 而分块后再比较块数为时已晚。按每块约 2KB 估算上限（默认 2000 块 ≈ 4MB）。
	if maxChunks > 0 && len(body) > maxChunks*maxChunkBodyBytesPerChunk {
		return nil, embedSkipped, fmt.Errorf("%w: body %d bytes > %d", errDocChunkLimitExceeded, len(body), maxChunks*maxChunkBodyBytesPerChunk)
	}
	splits, err := SplitWithStrategy(ChunkByMarkdown, body, 0, 0)
	if err != nil {
		return nil, embedSkipped, err
	}
	if maxChunks > 0 && len(splits) > maxChunks {
		return nil, embedSkipped, fmt.Errorf("%w: %d > %d", errDocChunkLimitExceeded, len(splits), maxChunks)
	}
	if len(splits) == 0 {
		return nil, embedSkipped, nil
	}
	var vecs [][]float32
	outcome := embedSkipped
	if strings.TrimSpace(vault.EmbeddingModel) != "" && a.embedder != nil && allowEmbed {
		texts := make([]string, len(splits))
		for i, sp := range splits {
			texts[i] = sp.Content
		}
		vecs, err = a.embedder.Embed(ctx, texts)
		if err != nil {
			// 降级：写 NULL 向量，词法索引照常；熔断计数由 upsertDoc 维护。
			vecs = nil
			outcome = embedFailed
		} else if len(vecs) != len(splits) {
			return nil, embedSkipped, apierror.Internal(apierror.DomainKnowledge,
				"vault sync: embedding count mismatch: expected %d, got %d", len(splits), len(vecs))
		} else {
			outcome = embedOK
		}
	}
	out := make([]bizknowledge.Chunk, 0, len(splits))
	for i, sp := range splits {
		ch := bizknowledge.Chunk{
			ID:           fmt.Sprintf("%s-ch-%d", docID, sp.ChunkIndex),
			DocID:        docID,
			CollectionID: vault.ID,
			Content:      sp.Content,
			ChunkIndex:   sp.ChunkIndex,
			MetadataJSON: "{}",
		}
		if vecs != nil {
			ch.Embedding = vecs[i]
		}
		out = append(out, ch)
	}
	return out, outcome, nil
}

// deleteDoc 外部删除 → 镜像内容抢救进 trash 后删文档镜像（R-2：不丢用户数据）。
// chunks 与计数由 repo 级联校正。幂等（无镜像直接返回）。
// 救援失败返回错误——下轮扫描重试，避免镜像删除后内容永久丢失。
func (a *VaultSyncApplier) deleteDoc(ctx context.Context, vault bizknowledge.Collection, relPath string) error {
	doc, err := a.uc.GetDocumentByRelPath(ctx, vault.ID, relPath)
	if apierror.IsCode(err, apierror.CodeNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	// 文件仍在磁盘上（被收录规则排除，而非被删除）：原件还在，只删镜像，不进 trash。
	if a.fileStillOnDisk(vault.RootPath, relPath) {
		return a.uc.DeleteDocumentMirror(ctx, doc.ID)
	}
	// 抢救：文件已被外部删除，从镜像重建内容写入 trash（不写回原路径，尊重删除意图）。
	// 只读挂载（测试阶段）写不了 trash：删除发生在宿主机，原件真相源已删，记日志后照常清镜像，
	// 否则镜像永远删不掉、每轮同步都报错。
	if doc.ContentText != "" && bizknowledge.VaultRootWritable(vault.RootPath) {
		if _, err := a.filer.WriteTrashFromMirror(vault.RootPath, relPath, &bizknowledge.VaultDoc{
			Frontmatter: bizknowledge.DocFrontmatter{
				Summary:     doc.Summary,
				SummaryHash: doc.SummaryHash,
				Tags:        doc.Tags,
				Type:        doc.DocType,
			},
			Body: doc.ContentText,
		}); err != nil {
			return err
		}
	} else if doc.ContentText != "" {
		a.lg.Warn("vault read-only; external delete mirrored without trash salvage",
			loggateway.Str("vault_id", vault.ID),
			loggateway.Str("rel_path", relPath),
		)
	}
	return a.uc.DeleteDocumentMirror(ctx, doc.ID)
}

// fileStillOnDisk 报告库内相对路径的文件是否仍存在（用于区分「被规则排除」与「被删除」）。
func (a *VaultSyncApplier) fileStillOnDisk(root, relPath string) bool {
	rel, err := bizknowledge.SanitizeRelPath(relPath)
	if err != nil {
		return false
	}
	effRoot, _ := bizknowledge.ResolveVaultRoot(root)
	info, err := os.Stat(filepath.Join(effRoot, filepath.FromSlash(rel)))
	return err == nil && info.Mode().IsRegular()
}

// moveDoc 移动/重命名：保留文档身份与索引，仅更新镜像路径。
// 原路径无镜像时兜底按 Created 处理（索引自愈）。
func (a *VaultSyncApplier) moveDoc(ctx context.Context, vault bizknowledge.Collection, ev bizknowledge.ChangeEvent) error {
	doc, err := a.uc.GetDocumentByRelPath(ctx, vault.ID, ev.OldRelPath)
	if apierror.IsCode(err, apierror.CodeNotFound) {
		return a.upsertDoc(ctx, vault, bizknowledge.ChangeEvent{
			Type:     bizknowledge.ChangeCreated,
			RelPath:  ev.RelPath,
			Snapshot: ev.Snapshot,
		}, false)
	}
	if err != nil {
		return err
	}
	return a.uc.UpdateDocumentRelPath(ctx, doc.ID, ev.RelPath)
}

// markError best-effort 回写 error 状态（hash 未落库，下轮自动重试）。
// prevChunkCount 保账（G-38 W9 收口 W3 挂账 #D2 姊妹闸）：PG
// UpdateDocumentStatus 无条件写 chunk_count 列——传 0 会把既有 chunk 账目
// 清零漂移（窗内删除按 0 减账永久失真）；调用方一律传 doc.ChunkCount
// （行不存在时编译失败路径由 error-status 分支推导为 0）。
func (a *VaultSyncApplier) markError(ctx context.Context, docID string, prevChunkCount int, cause error) {
	if err := a.uc.UpdateDocumentStatus(ctx, docID, "error", cause.Error(), prevChunkCount); err != nil {
		a.lg.Warn("vault sync: mark error status failed",
			loggateway.Str("doc_id", docID),
			loggateway.Err(err),
		)
	}
}

func isContextOverflow(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "n_ctx") || strings.Contains(msg, "context length") || strings.Contains(msg, "context window")
}

var errDocChunkLimitExceeded = fmt.Errorf("document chunk count exceeds limit")

// maxChunkBodyBytesPerChunk 分块前置闸的每块字节估算（见 buildChunksWithLimit）。
const maxChunkBodyBytesPerChunk = 2048

func isChunkLimitExceededErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), errDocChunkLimitExceeded.Error())
}

func isMissingVisionModelErr(err error) bool {
	_, ok := visionDeferReason(err)
	return ok
}

// visionDeferReason 判定图片抽取失败是否属于「视觉模型不可用」这类配置问题，并给出可读原因：
// 没有可用的视觉模型，或视觉模型调用被拒（401/403，多为密钥失效）。其余错误按文件处理失败对待。
func visionDeferReason(err error) (string, bool) {
	if err == nil {
		return "", false
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "no vision-capable llm available") {
		return "未处理：缺视觉模型", true
	}
	if strings.Contains(msg, "vision extract") &&
		(strings.Contains(msg, "401 unauthorized") || strings.Contains(msg, "403 forbidden")) {
		return "未处理：视觉模型调用被拒（401/403），请检查模型密钥", true
	}
	return "", false
}

// readRawBytes 读 vault 内文件的原始字节（M0：供二进制编译，绕过 parseVaultDoc）。
func (a *VaultSyncApplier) readRawBytes(root, relPath string) ([]byte, error) {
	root, _ = bizknowledge.ResolveVaultRoot(root)
	rel, err := bizknowledge.SanitizeRelPath(relPath)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
}

// upsertCompiledDoc 编译失败路径：确保文档行存在（标 error 用），不建 chunks。
// 幂等：已存在则复用；新建时 ContentText 为空、状态由调用方 markError 置 error。
func (a *VaultSyncApplier) upsertCompiledDoc(ctx context.Context, vault bizknowledge.Collection, ev bizknowledge.ChangeEvent, body, mime string, notFound bool, existing bizknowledge.Document) (bizknowledge.Document, error) {
	if !notFound {
		return existing, nil
	}
	return a.uc.CreateDocument(ctx, bizknowledge.Document{
		CollectionID: vault.ID,
		Source:       ev.RelPath,
		MimeType:     mime,
		SizeBytes:    ev.Snapshot.Size,
		RelPath:      ev.RelPath,
		ContentText:  body,
		Organized:    false,
	})
}

// mimeTypeFor 按扩展名给出源文件 MIME（编译失败留痕用；成功时以编译器返回为准）。
func mimeTypeFor(relPath string) string {
	switch strings.ToLower(filepath.Ext(relPath)) {
	case ".pdf":
		return "application/pdf"
	case ".doc":
		return "application/msword"
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case ".xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case ".pptx":
		return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	default:
		return "application/octet-stream"
	}
}

// convergeMissingBatchSize 是单轮块索引漂移收敛的文档上限（SP2 #4）。
const convergeMissingBatchSize = 50

// ConvergeMissingBlockIndex 检出「已索引但块索引缺失」的漂移文档并自动重建
// （SP2 #4 下游收敛：rebuildBlockIndex 失败仅 Warn 降级而 content_hash 已落库，
// 下轮不再重试——不收敛则块级双链长期静默滞后）。单文档失败不阻塞后续文档。
// 未接线块端口/无漂移时廉价 no-op；由 Runner 低频调用（convergeInterval 门控）。
func (a *VaultSyncApplier) ConvergeMissingBlockIndex(ctx context.Context, vault bizknowledge.Collection) error {
	docIDs, err := a.uc.ListDocsMissingBlockIndex(ctx, vault.ID, convergeMissingBatchSize)
	if err != nil {
		return err
	}
	if len(docIDs) == 0 {
		return nil
	}
	recovered := 0
	for _, docID := range docIDs {
		doc, err := a.uc.GetDocument(ctx, docID)
		if err != nil {
			a.lg.Warn("vault block index converge: fetch doc failed",
				loggateway.Str("vault_id", vault.ID),
				loggateway.Str("doc_id", docID),
				loggateway.Err(err),
			)
			continue
		}
		if err := a.rebuildBlockIndex(ctx, vault, doc.ID, doc.ContentText); err != nil {
			a.lg.Warn("vault block index converge: rebuild failed",
				loggateway.Str("vault_id", vault.ID),
				loggateway.Str("doc_id", doc.ID),
				loggateway.Err(err),
			)
			continue
		}
		recovered++
	}
	// K3 降级恢复：漂移检出即收敛动作发生，一条 Info 汇总（低频调用，非噪声）。
	a.lg.Info("vault block index converge sweep done",
		loggateway.Str("vault_id", vault.ID),
		loggateway.Int("drifted", len(docIDs)),
		loggateway.Int("recovered", recovered),
	)
	return nil
}

// embedRetryBatchSize 是单轮退避重试的文档上限（SP2 #9）。
const embedRetryBatchSize = 50

// RetryDegradedEmbeddings 按指数退避重试熔断中文档的向量补齐（SP2 #9）。
// 熔断窗口内的文档跳过（不打 API）；成功复位熔断并回填向量，失败递增计数加深退避。
// 单文档失败不阻塞后续文档。无语义层/无 embedder 时 no-op。

// K4 重试失败（每文档一条，批量上限 50 天然限流）。

// retryDocEmbeddings 重嵌单文档：从镜像正文重分块 → embed → 回填向量 → 复位熔断；
// 失败递增计数并刷新退避起点。

// 按 chunk ID 精确寻址回填（与 buildChunks 的确定性 ID 构造一致）。
