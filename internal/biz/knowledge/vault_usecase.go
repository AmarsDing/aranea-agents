package knowledge

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"aranea-agents/pkg/apierror"
)

// ErrRootPathRequired 创建 Vault 必须给定本地路径（US-15）。
var ErrRootPathRequired = apierror.BadRequest("KNOWLEDGE", "root_path is required")

// ErrTeamRootPathForbidden 团队库（backend=team）禁止设置 root_path（SP1-F 设计 S6：PG 即真相源，无文件概念）。
var ErrTeamRootPathForbidden = apierror.BadRequest("KNOWLEDGE", "team vault must not set root_path")

// ErrInvalidVaultBackend vault_backend 取值非法（SP1-F：仅 local / team）。
var ErrInvalidVaultBackend = apierror.BadRequest("KNOWLEDGE", "vault_backend must be local or team")

// NormalizeRootPath 规范化 vault 根路径（S-1）：
// 绝对路径化 → 解析 symlink → 去尾部斜杠；校验存在、为目录、非系统根。
func NormalizeRootPath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", ErrRootPathRequired
	}
	// 容器部署（测试阶段）：库根存宿主机路径（如 E:\teamwork\docs），进程内经
	// ARANEA_VAULT_PATH_MAPS 映射到挂载点。校验看映射后的目录，落库仍存宿主机路径，
	// 换到桌面应用（无映射）时存量数据不用迁移。直接对宿主机 Windows 路径做
	// filepath.Abs/Stat 在 Linux 容器里永远失败。
	if mapped, ok := ResolveVaultRoot(p); ok {
		info, err := os.Stat(mapped)
		if err != nil {
			return "", apierror.BadRequest("KNOWLEDGE", "root_path not reachable in this deployment: %s (mapped to %s)", p, mapped)
		}
		if !info.IsDir() {
			return "", apierror.BadRequest("KNOWLEDGE", "root_path is not a directory: %s", p)
		}
		return normalizeMappedHostRoot(p), nil
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", apierror.BadRequest("KNOWLEDGE", "invalid root_path: %s", p)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	abs = filepath.Clean(abs)
	// 系统根禁止挂载（Windows 卷根 C:\ 或 POSIX /）：Dir(root)==root 即为根。
	if filepath.Dir(abs) == abs {
		return "", apierror.BadRequest("KNOWLEDGE", "root_path must not be a filesystem root: %s", abs)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", apierror.BadRequest("KNOWLEDGE", "root_path not found: %s", abs)
	}
	if !info.IsDir() {
		return "", apierror.BadRequest("KNOWLEDGE", "root_path is not a directory: %s", abs)
	}
	return abs, nil
}

// CreateVault 创建 Vault（US-15）：root_path 规范化 + 唯一（DB 约束兜底），
// embedding_model 可选（空 = 无语义层）。
// SP1-F：backend=local（缺省）时 root_path 必填并规范化；backend=team 时 root_path 必须为空
// （PG 即真相源，无文件监听），跳过路径规范化。
func (u *Usecase) CreateVault(ctx context.Context, in Collection) (Collection, error) {
	if err := u.requireRepo(); err != nil {
		return Collection{}, err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return Collection{}, ErrNameRequired
	}
	in.VaultBackend = strings.TrimSpace(in.VaultBackend)
	if in.VaultBackend == "" {
		in.VaultBackend = VaultBackendLocal
	}
	switch in.VaultBackend {
	case VaultBackendLocal:
		root, err := NormalizeRootPath(in.RootPath)
		if err != nil {
			return Collection{}, err
		}
		in.RootPath = root
	case VaultBackendTeam:
		if strings.TrimSpace(in.RootPath) != "" {
			return Collection{}, ErrTeamRootPathForbidden
		}
		in.RootPath = ""
	default:
		return Collection{}, ErrInvalidVaultBackend
	}
	in.Space = strings.TrimSpace(in.Space)
	if in.Space != "" && !ValidSpace(in.Space) {
		return Collection{}, apierror.BadRequest("KNOWLEDGE", "space must be mine or company: %q", in.Space)
	}
	in.EmbeddingModel = strings.TrimSpace(in.EmbeddingModel)
	if in.EmbeddingModel != "" && in.Dim <= 0 {
		in.Dim = 1536
	}
	if in.ID == "" {
		in.ID = newKnowledgeID()
	}
	if in.Status == "" {
		in.Status = "active"
	}
	if in.SyncState == "" {
		in.SyncState = "active"
	}
	return u.collections.CreateCollection(ctx, in)
}

// collectionSpaceWriter 改资料库空间的可选端口：不放进 CollectionRepo，免得每个测试替身都要补实现。
type collectionSpaceWriter interface {
	UpdateCollectionSpace(ctx context.Context, id, space string) error
}

// UpdateCollectionSpace 把资料库挪到「我的资料 / 公司资料」（工作台 › 资料 P1），返回更新后的库。
func (u *Usecase) UpdateCollectionSpace(ctx context.Context, id, space string) (Collection, error) {
	if err := u.requireRepo(); err != nil {
		return Collection{}, err
	}
	if !ValidSpace(space) {
		return Collection{}, apierror.BadRequest("KNOWLEDGE", "space must be mine or company: %q", space)
	}
	w, ok := u.collections.(collectionSpaceWriter)
	if !ok {
		return Collection{}, apierror.Unavailable("KNOWLEDGE", "collection space not supported")
	}
	if err := w.UpdateCollectionSpace(ctx, id, space); err != nil {
		return Collection{}, err
	}
	return u.collections.GetCollection(ctx, id)
}

// ── Vault 同步（P1-3）：SyncEngine/SyncApplier 的 usecase 入口 ────────────────

// GetDocumentByRelPath 按 vault 相对路径寻址文档镜像。
func (u *Usecase) GetDocumentByRelPath(ctx context.Context, collectionID, relPath string) (Document, error) {
	if err := u.requireRepo(); err != nil {
		return Document{}, err
	}
	return u.documents.GetDocumentByRelPath(ctx, collectionID, relPath)
}

// UpdateDocumentRelPath 文件移动/重命名时更新镜像路径（保留文档身份与索引）。
func (u *Usecase) UpdateDocumentRelPath(ctx context.Context, id, newRelPath string) error {
	if err := u.requireRepo(); err != nil {
		return err
	}
	return u.documents.UpdateDocumentRelPath(ctx, id, newRelPath)
}

// UpdateDocumentSyncMeta 文件内容变更时回写同步元数据（hash/摘要卡字段）。
func (u *Usecase) UpdateDocumentSyncMeta(ctx context.Context, id string, meta DocumentSyncMeta) error {
	if err := u.requireRepo(); err != nil {
		return err
	}
	return u.documents.UpdateDocumentSyncMeta(ctx, id, meta)
}

// UpdateCollectionSyncState 回写 vault 同步状态与最近一次同步完成时间；零值时间只更新 state。
func (u *Usecase) UpdateCollectionSyncState(ctx context.Context, id, state string, lastSyncAt time.Time) error {
	if err := u.requireRepo(); err != nil {
		return err
	}
	return u.collections.UpdateCollectionSyncState(ctx, id, state, lastSyncAt)
}

// DeleteChunksByDocument 清除文档全部 chunks（vault 重建索引前调用）。
func (u *Usecase) DeleteChunksByDocument(ctx context.Context, docID string) error {
	if err := u.requireRepo(); err != nil {
		return err
	}
	return u.chunks.DeleteChunksByDocument(ctx, docID)
}

// normalizeMappedHostRoot 规范化经映射挂载的宿主机库根：统一分隔符、去掉末尾分隔符，保留原大小写。
// Windows 盘符路径统一成反斜杠（与桌面版 filepath.Abs 的结果一致），其余路径用正斜杠。
func normalizeMappedHostRoot(p string) string {
	p = strings.TrimSpace(p)
	isWindowsDrive := len(p) >= 2 && p[1] == ':' &&
		((p[0] >= 'a' && p[0] <= 'z') || (p[0] >= 'A' && p[0] <= 'Z'))
	if isWindowsDrive {
		p = strings.ReplaceAll(p, "/", `\`)
		for strings.HasSuffix(p, `\`) && len(p) > 3 {
			p = strings.TrimSuffix(p, `\`)
		}
		return p
	}
	p = strings.ReplaceAll(p, `\`, "/")
	for strings.HasSuffix(p, "/") && len(p) > 1 {
		p = strings.TrimSuffix(p, "/")
	}
	return p
}
