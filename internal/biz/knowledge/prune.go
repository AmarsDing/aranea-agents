package knowledge

import (
	"context"
	"strings"
	"time"
)

// PruneDirSummary 按顶层目录汇总将被规则移除的文档和分块数（A3 试算）。
type PruneDirSummary struct {
	TopDir     string `json:"top_dir"`
	DocCount   int    `json:"doc_count"`
	ChunkCount int    `json:"chunk_count"`
}

// PrunePreviewResult A3 存量清理试算结果（只读，不修改数据）。
type PrunePreviewResult struct {
	CollectionID    string            `json:"collection_id"`
	TotalDocs       int               `json:"total_docs"`
	RemoveDocs      int               `json:"remove_docs"`
	RemoveChunks    int               `json:"remove_chunks"`
	KeepDocs        int               `json:"keep_docs"`
	KeepChunks      int               `json:"keep_chunks"`
	RemoveByTopDir  []PruneDirSummary `json:"remove_by_top_dir"`
	RemoveDocIDs    []string          `json:"-"` // 供执行阶段直接消费
}

// PruneExecuteResult A3 存量清理执行结果与图谱残留校验（2611.11010 Lightfoot）。
type PruneExecuteResult struct {
	CollectionID     string `json:"collection_id"`
	DeletedDocs      int    `json:"deleted_docs"`
	DeletedChunks    int    `json:"deleted_chunks"`
	OrphanLinksCount int    `json:"orphan_links_count"`
	OrphanRefsCount  int    `json:"orphan_refs_count"`
}

// TierCounts B1 三档索引统计（设置页/总览展示）。
type TierCounts struct {
	Alpha int `json:"alpha"`
	Beta  int `json:"beta"`
	Gamma int `json:"gamma"`
}

// VaultGovernanceRepo 提供 A1/A2/A3/A4/B1/B4 的扩展持久化端口（可选注入，未接线时安全降级）。
type VaultGovernanceRepo interface {
	// GetCollectionIngestConfig 读取库级收录配置与同步错误说明。
	GetCollectionIngestConfig(ctx context.Context, collectionID string) (ingestConfig, syncError string, err error)
	// UpdateCollectionIngestConfig 保存库级收录配置。
	UpdateCollectionIngestConfig(ctx context.Context, collectionID, ingestConfig string) error
	// UpdateCollectionSyncStatus 回写同步状态、完成时间及可读错误说明（A1）。
	UpdateCollectionSyncStatus(ctx context.Context, collectionID, state, syncError string, lastSyncAt time.Time) error
	// UpdateDocumentSyncSnapshot 更新文档索引档位与文件修改时间（B1/B4）。
	UpdateDocumentSyncSnapshot(ctx context.Context, docID, tier string, fileMtime time.Time) error
	// MarkDocumentPendingVision A4：缺视觉模型时标为 pending_vision 并落 content_hash，不计入失败重试。
	MarkDocumentPendingVision(ctx context.Context, docID, contentHash, reason string) error
	// MarkDocumentEmpty B5：分块数为 0 时标为 empty 终态，索引修复任务跳过。
	MarkDocumentEmpty(ctx context.Context, docID, contentHash string) error
	// ListVaultSnapshotsPaged B4：分页全量加载 vault 同步快照（含 file_mtime、size_bytes、content_hash）。
	ListVaultSnapshotsPaged(ctx context.Context, collectionID string, limit, offset int) ([]FileSnapshot, error)
	// ListPendingVisionDocIDs A4：列出缺视觉模型待补处理的文档 ID。
	ListPendingVisionDocIDs(ctx context.Context, collectionID string, limit int) ([]string, error)
	// ResetPendingVisionDocuments A4：配好视觉模型后一键重置为 pending 以便补处理。
	ResetPendingVisionDocuments(ctx context.Context, collectionID string) (int, error)
	// CountDocumentsByTier B1：按三档统计库内文档数。
	CountDocumentsByTier(ctx context.Context, collectionID string) (TierCounts, error)
	// PrunePreview A3：按策略试算将移除/保留的文档与分块。
	PrunePreview(ctx context.Context, collectionID string, policy IngestPolicy) (PrunePreviewResult, error)
	// PruneExecute A3：执行批量镜像清理（不碰磁盘原文件、不进 trash），并校验图谱/块引用零残留。
	PruneExecute(ctx context.Context, collectionID string, policy IngestPolicy) (PruneExecuteResult, error)
}

// TopDirOfRelPath 提取相对路径的顶层目录名（根目录文件返回 "(root)"）。
func TopDirOfRelPath(relPath string) string {
	norm := normalizeRelRule(relPath)
	if norm == "" {
		return "(root)"
	}
	idx := strings.Index(norm, "/")
	if idx < 0 {
		return "(root)"
	}
	return norm[:idx]
}

// SetVaultGovernanceRepo 显式接线 A1-A4/B1/B4 扩展仓储。
func (u *Usecase) SetVaultGovernanceRepo(gov VaultGovernanceRepo) {
	if u != nil {
		u.vaultGov = gov
	}
}

// GetCollectionIngestPolicy 读取并编译库级收录与三档索引策略；未接线时回退默认策略。
func (u *Usecase) GetCollectionIngestPolicy(ctx context.Context, collectionID string) IngestPolicy {
	if u == nil || u.vaultGov == nil {
		return DefaultIngestPolicy()
	}
	raw, _, err := u.vaultGov.GetCollectionIngestConfig(ctx, collectionID)
	if err != nil || strings.TrimSpace(raw) == "" {
		return DefaultIngestPolicy()
	}
	return BuildIngestPolicy(ParseIngestConfig(raw))
}

// UpdateCollectionIngestConfig 保存库级收录与三档索引配置。
func (u *Usecase) UpdateCollectionIngestConfig(ctx context.Context, collectionID string, cfg IngestConfig) error {
	if u == nil || u.vaultGov == nil {
		return nil
	}
	return u.vaultGov.UpdateCollectionIngestConfig(ctx, collectionID, MarshalIngestConfig(cfg))
}

// UpdateCollectionSyncStatus 回写同步状态、可读错误说明与最后同步时间（A1）。
func (u *Usecase) UpdateCollectionSyncStatus(ctx context.Context, collectionID, state, syncError string, lastSyncAt time.Time) error {
	if u != nil && u.vaultGov != nil {
		return u.vaultGov.UpdateCollectionSyncStatus(ctx, collectionID, state, syncError, lastSyncAt)
	}
	return u.UpdateCollectionSyncState(ctx, collectionID, state, lastSyncAt)
}

// UpdateDocumentSyncSnapshot 回写文档索引档位与文件修改时间（B1/B4）。
func (u *Usecase) UpdateDocumentSyncSnapshot(ctx context.Context, docID, tier string, fileMtime time.Time) error {
	if u == nil || u.vaultGov == nil {
		return nil
	}
	return u.vaultGov.UpdateDocumentSyncSnapshot(ctx, docID, string(NormalizeIndexTier(tier)), fileMtime)
}

// MarkDocumentPendingVision A4：缺视觉模型时标为 pending_vision 并落 hash，不再重试。
func (u *Usecase) MarkDocumentPendingVision(ctx context.Context, docID, contentHash, reason string) error {
	if u == nil || u.vaultGov == nil {
		return nil
	}
	return u.vaultGov.MarkDocumentPendingVision(ctx, docID, contentHash, reason)
}

// MarkDocumentEmpty B5：分块数为 0 时标为 empty 终态。
func (u *Usecase) MarkDocumentEmpty(ctx context.Context, docID, contentHash string) error {
	if u == nil {
		return nil
	}
	if u.vaultGov != nil {
		return u.vaultGov.MarkDocumentEmpty(ctx, docID, contentHash)
	}
	return u.UpdateDocumentStatus(ctx, docID, string(DocumentStateEmpty), "", 0)
}

// ListVaultSnapshotsAll B4：分页全量加载同步快照（无 10,000 条截断），带 mtime/size/hash。
func (u *Usecase) ListVaultSnapshotsAll(ctx context.Context, collectionID string) ([]FileSnapshot, error) {
	if u == nil || u.vaultGov == nil {
		return nil, nil
	}
	const pageSize = 2000
	var all []FileSnapshot
	for offset := 0; ; offset += pageSize {
		page, err := u.vaultGov.ListVaultSnapshotsPaged(ctx, collectionID, pageSize, offset)
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		if len(page) < pageSize {
			break
		}
	}
	return all, nil
}

// ResetPendingVisionDocuments A4：配好视觉模型后一键把 pending_vision 重置为 pending。
func (u *Usecase) ResetPendingVisionDocuments(ctx context.Context, collectionID string) (int, error) {
	if u == nil || u.vaultGov == nil {
		return 0, nil
	}
	return u.vaultGov.ResetPendingVisionDocuments(ctx, collectionID)
}

// ListPendingVisionDocIDs A4：列出待图片识别的文档 ID（retry-vision 直接入队用）。
func (u *Usecase) ListPendingVisionDocIDs(ctx context.Context, collectionID string, limit int) ([]string, error) {
	if u == nil || u.vaultGov == nil {
		return nil, nil
	}
	return u.vaultGov.ListPendingVisionDocIDs(ctx, collectionID, limit)
}

// CountDocumentsByTier B1：按甲/乙/丙三档统计文档数。
func (u *Usecase) CountDocumentsByTier(ctx context.Context, collectionID string) (TierCounts, error) {
	if u == nil || u.vaultGov == nil {
		return TierCounts{}, nil
	}
	return u.vaultGov.CountDocumentsByTier(ctx, collectionID)
}

// PrunePreview A3：试算按策略将移除多少篇、多少块及按顶层目录汇总。
func (u *Usecase) PrunePreview(ctx context.Context, collectionID string, policy IngestPolicy) (PrunePreviewResult, error) {
	if u == nil || u.vaultGov == nil {
		return PrunePreviewResult{CollectionID: collectionID}, nil
	}
	return u.vaultGov.PrunePreview(ctx, collectionID, policy)
}

// PruneExecute A3：执行存量镜像批量清理并校验图谱/块引用零残留。
func (u *Usecase) PruneExecute(ctx context.Context, collectionID string, policy IngestPolicy) (PruneExecuteResult, error) {
	if u == nil || u.vaultGov == nil {
		return PruneExecuteResult{CollectionID: collectionID}, nil
	}
	return u.vaultGov.PruneExecute(ctx, collectionID, policy)
}
