package knowledge

import (
	"context"
	"sync"

	bizknowledge "aranea-agents/internal/biz/knowledge"
	"aranea-agents/pkg/loggateway"
)

// 图片识别后台化（12-08）：同步循环只登记图片并入队，识别由后台队列逐张进行。
// 本机视觉模型单张常要几十秒、偶尔数分钟；原先在同步循环里同步调用，
// 一个库几百张图会把 Markdown 等文本的索引拖上数小时。

// ExtractTaskVision 图片识别任务（同步循环入队，后台按并发 1 执行）。
const ExtractTaskVision ExtractTaskKind = "vision"

// visionQueuedReason 排队中的图片在文档列表与体检清单里显示的原因。
const visionQueuedReason = "排队等待图片识别"

type inlineVisionKey struct{}

func withInlineVision(ctx context.Context) context.Context {
	return context.WithValue(ctx, inlineVisionKey{}, true)
}

func inlineVision(ctx context.Context) bool {
	v, _ := ctx.Value(inlineVisionKey{}).(bool)
	return v
}

// SetVisionQueue 接线图片识别后台队列。nil 时退回原行为（同步循环内联识别）。
func (a *VaultSyncApplier) SetVisionQueue(q *ExtractQueue) {
	a.visionQueue = q
}

// queueVision 登记图片文档为「排队等待图片识别」并入队，不在同步循环里调用视觉模型。
// 不写 content_hash：识别成功提交时才落库（计数按首次成功计入）；进程重启后同步按
// 哈希不一致重新产生事件，自然重新入队（队列在内存里，重启即丢）。
func (a *VaultSyncApplier) queueVision(ctx context.Context, vault bizknowledge.Collection, ev bizknowledge.ChangeEvent,
	notFound bool, existing bizknowledge.Document, tier bizknowledge.IndexTier) error {
	doc, err := a.upsertCompiledDoc(ctx, vault, ev, "", mimeTypeFor(ev.RelPath), notFound, existing)
	if err != nil {
		return err
	}
	if err := a.uc.MarkDocumentPendingVision(ctx, doc.ID, "", visionQueuedReason); err != nil {
		a.lg.Warn("vault sync: mark vision queued failed", loggateway.Str("doc_id", doc.ID), loggateway.Err(err))
	}
	_ = a.uc.UpdateDocumentSyncSnapshot(ctx, doc.ID, string(tier), ev.Snapshot.ModTime)
	a.visionQueue.Enqueue(ExtractTask{
		Kind:         ExtractTaskVision,
		CollectionID: vault.ID,
		DocID:        doc.ID,
		RelPath:      ev.RelPath,
	})
	return nil
}

// ProcessVisionTask 后台识别一张图片：重新读取库配置与文件快照（排队期间可能关掉了图片收录、
// 文件被改动或删除），再带「允许内联识别」标记走完整入库流程（识别 → 分块 → 提交 → 派生索引）。
func (a *VaultSyncApplier) ProcessVisionTask(ctx context.Context, task ExtractTask) error {
	col, err := a.uc.GetCollection(ctx, task.CollectionID)
	if err != nil || col.SyncState == "disabled" {
		return nil
	}
	policy := a.uc.GetCollectionIngestPolicy(ctx, col.ID)
	if !policy.AllowRelPath(task.RelPath) {
		return nil
	}
	snap, err := a.filer.SnapshotDoc(col.RootPath, task.RelPath)
	if err != nil {
		return nil // 文件已不在：交给下一轮同步按删除处理
	}
	return a.upsertDoc(withInlineVision(ctx), col, bizknowledge.ChangeEvent{
		Type:     bizknowledge.ChangeModified,
		RelPath:  snap.RelPath,
		Snapshot: snap,
	}, true)
}

var (
	visionQueueMu  sync.RWMutex
	visionQueueRef *ExtractQueue
)

// RegisterVisionQueue 登记进程内的图片识别队列，供体检接口展示进度。
func RegisterVisionQueue(q *ExtractQueue) {
	visionQueueMu.Lock()
	visionQueueRef = q
	visionQueueMu.Unlock()
}

func currentVisionQueue() *ExtractQueue {
	visionQueueMu.RLock()
	defer visionQueueMu.RUnlock()
	return visionQueueRef
}

// VisionQueueStats 返回图片识别队列状态；未接线时 ok=false。
func VisionQueueStats() (ExtractQueueStats, bool) {
	q := currentVisionQueue()
	if q == nil {
		return ExtractQueueStats{}, false
	}
	return q.Stats(), true
}

// retryVisionLimit 单次「重试图片识别」最多直接入队的张数；超出部分已重置，重启后由同步按哈希补入队。
const retryVisionLimit = 10000

// EnqueuePendingVision 把库内待识别图片直接送进后台识别队列（retry-vision）。
// 先清掉这些文档的 content_hash（进程重启、队列丢失后，同步会按哈希不一致自动重新入队），
// 再逐张入队并标为「排队等待图片识别」。未接线队列时 wired=false，调用方退回只重置状态的旧做法。
func EnqueuePendingVision(ctx context.Context, uc *bizknowledge.Usecase, collectionID string) (queued int, wired bool, err error) {
	q := currentVisionQueue()
	if q == nil || uc == nil {
		return 0, false, nil
	}
	ids, err := uc.ListPendingVisionDocIDs(ctx, collectionID, retryVisionLimit)
	if err != nil {
		return 0, true, err
	}
	if _, err := uc.ResetPendingVisionDocuments(ctx, collectionID); err != nil {
		return 0, true, err
	}
	for _, id := range ids {
		doc, err := uc.GetDocument(ctx, id)
		if err != nil || doc.RelPath == "" {
			continue
		}
		q.Enqueue(ExtractTask{Kind: ExtractTaskVision, CollectionID: collectionID, DocID: id, RelPath: doc.RelPath})
		_ = uc.MarkDocumentPendingVision(ctx, id, "", visionQueuedReason)
		queued++
	}
	return queued, true, nil
}
