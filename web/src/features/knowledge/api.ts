/**
 * Knowledge 知识库：**`createKnowledgeService()`** → **`/v1/knowledge/...`**。
 *
 * 注意：Knowledge 后端依赖 Postgres + pgvector（EP-DATA-01 / EP-KN-01）。
 * 在未配置 Postgres 的环境下，接口会返回明确错误，前端应做 "服务不可用" 降级提示。
 */
import { createKnowledgeService } from '../../services';
import { kratosApi } from '../../services/axiosHandler';
import { asRecord, pickBool, pickI32, pickI64, pickNum, pickStr } from '../../shared/wireJson';
import type {
  BlockBacklink,
  CollectionGraph,
  CollectionGraphEdge,
  CollectionGraphNode,
  CreateCollectionInput,
  DanglingLink,
  EntityMergeSuggestion,
  IngestDocumentInput,
  KnowledgeChunk,
  KnowledgeCollection,
  KnowledgeDocument,
  KnowledgeDocumentContent,
  MergeEntitiesResult,
  KnowledgeLink,
  LinkUseEntry,
  ListCollectionsResult,
  ListDocumentsResult,
  PromoteResult,
  SearchKnowledgeQuery,
  UnlinkedMention,
  EmbedderConfig,
  EnableSemanticResult,
  UpdateEmbedderConfigInput,
  VaultTreeNode,
  AutolinkPreview,
  AutolinkApplyResult,
  CollectionHealth,
  KnowledgeExpert,
  PendingWriteBackItem,
  WriteBackHome,
  SourceConnector,
  SourceConnectorInput,
  SourceSyncRun,
  SourceSyncItem,
  SourceCredentialView,
  KnowledgeHitTestResult,
  ListGovernanceProposalsResult,
} from './types';

const svc = createKnowledgeService();

function pickStrList(r: Record<string, unknown>, snake: string, camel: string): string[] {
  const raw = r[snake] ?? r[camel];
  return Array.isArray(raw) ? raw.filter((v): v is string => typeof v === 'string') : [];
}

function mapCollection(raw: unknown): KnowledgeCollection {
  const r = asRecord(raw);
  return {
    id: pickStr(r, 'id', 'id'),
    name: pickStr(r, 'name', 'name'),
    description: pickStr(r, 'description', 'description'),
    embedding_model: pickStr(r, 'embedding_model', 'embeddingModel'),
    dim: pickI32(r, 'dim', 'dim'),
    status: pickStr(r, 'status', 'status'),
    document_count: pickI32(r, 'document_count', 'documentCount'),
    chunk_count: pickI32(r, 'chunk_count', 'chunkCount'),
    workspace: pickStr(r, 'workspace', 'workspace'),
    created_at: pickStr(r, 'created_at', 'createdAt'),
    updated_at: pickStr(r, 'updated_at', 'updatedAt'),
    root_path: pickStr(r, 'root_path', 'rootPath'),
    sync_state: pickStr(r, 'sync_state', 'syncState'),
    last_sync_at: pickStr(r, 'last_sync_at', 'lastSyncAt'),
    vault_backend: pickStr(r, 'vault_backend', 'vaultBackend'),
    space: pickStr(r, 'space', 'space'),
    root_path_unavailable: (r.root_path_unavailable ?? r.rootPathUnavailable) === true,
  };
}

function mapDocument(raw: unknown): KnowledgeDocument {
  const r = asRecord(raw);
  return {
    id: pickStr(r, 'id', 'id'),
    collection_id: pickStr(r, 'collection_id', 'collectionId'),
    source: pickStr(r, 'source', 'source'),
    mime_type: pickStr(r, 'mime_type', 'mimeType'),
    size_bytes: pickI64(r, 'size_bytes', 'sizeBytes'),
    chunk_count: pickI32(r, 'chunk_count', 'chunkCount'),
    status: pickStr(r, 'status', 'status'),
    error_message: pickStr(r, 'error_message', 'errorMessage'),
    created_at: pickStr(r, 'created_at', 'createdAt'),
    updated_at: pickStr(r, 'updated_at', 'updatedAt'),
    extract_supported:
      r.extract_supported !== undefined || r.extractSupported !== undefined
        ? Boolean(r.extract_supported ?? r.extractSupported)
        : undefined,
    rel_path: pickStr(r, 'rel_path', 'relPath'),
    summary: pickStr(r, 'summary', 'summary'),
    tags: pickStrList(r, 'tags', 'tags'),
    doc_type: pickStr(r, 'doc_type', 'docType'),
    visibility: pickStr(r, 'visibility', 'visibility') || 'collection',
    owner_user_id: pickStr(r, 'owner_user_id', 'ownerUserId'),
    shared_with: pickStrList(r, 'shared_with', 'sharedWith'),
  };
}

function mapVaultTreeNode(raw: unknown): VaultTreeNode {
  const r = asRecord(raw);
  return {
    name: pickStr(r, 'name', 'name'),
    path: pickStr(r, 'path', 'path'),
    kind: pickStr(r, 'kind', 'kind'),
    doc_id: pickStr(r, 'doc_id', 'docId'),
    summary: pickStr(r, 'summary', 'summary'),
    tags: pickStrList(r, 'tags', 'tags'),
    doc_type: pickStr(r, 'doc_type', 'docType'),
    status: pickStr(r, 'status', 'status'),
    size_bytes: pickI64(r, 'size_bytes', 'sizeBytes'),
    updated_at: pickStr(r, 'updated_at', 'updatedAt'),
    error_message: pickStr(r, 'error_message', 'errorMessage'),
  };
}

function mapKnowledgeLink(raw: unknown): KnowledgeLink {
  const r = asRecord(raw);
  return {
    target_doc_id: pickStr(r, 'target_doc_id', 'targetDocId'),
    target_source: pickStr(r, 'target_source', 'targetSource'),
    target_rel_path: pickStr(r, 'target_rel_path', 'targetRelPath'),
    link_type: pickStr(r, 'link_type', 'linkType'),
    context: pickStr(r, 'context', 'context'),
    direction: pickStr(r, 'direction', 'direction'),
  };
}

function mapChunk(raw: unknown): KnowledgeChunk {
  const r = asRecord(raw);
  const embeddingRaw = r.embedding ?? r.Embedding;
  const embedding = Array.isArray(embeddingRaw)
    ? (embeddingRaw as unknown[]).map((v) => (typeof v === 'number' ? v : Number(v) || 0))
    : [];
  return {
    id: pickStr(r, 'id', 'id'),
    doc_id: pickStr(r, 'doc_id', 'docId'),
    collection_id: pickStr(r, 'collection_id', 'collectionId'),
    content: pickStr(r, 'content', 'content'),
    embedding,
    metadata_json: pickStr(r, 'metadata_json', 'metadataJson'),
    chunk_index: pickI32(r, 'chunk_index', 'chunkIndex'),
    score: pickNum(r, 'score', 'score'),
    // G-12/hit-test：分路分解（未走的通路为 0；camelCase 来自生成客户端）。
    dense_score: pickNum(r, 'dense_score', 'denseScore'),
    sparse_score: pickNum(r, 'sparse_score', 'sparseScore'),
    rrf_score: pickNum(r, 'rrf_score', 'rrfScore'),
    rerank_score: pickNum(r, 'rerank_score', 'rerankScore'),
  };
}

// ---------- Collections ----------

export async function listCollections(
  params: { limit?: number; offset?: number } = {},
): Promise<ListCollectionsResult> {
  const res = asRecord(await svc.ListCollections({ limit: params.limit, offset: params.offset }));
  const itemsRaw = res.items ?? res.Items;
  const items = Array.isArray(itemsRaw) ? itemsRaw.map(mapCollection) : [];
  return { items, total: pickI32(res, 'total', 'total') || items.length };
}

export async function getCollection(id: string): Promise<KnowledgeCollection> {
  const raw = await svc.GetCollection({ id });
  return mapCollection(raw);
}

export async function createCollection(input: CreateCollectionInput): Promise<KnowledgeCollection> {
  const raw = await svc.CreateCollection({
    name: input.name,
    description: input.description ?? '',
    embeddingModel: input.embedding_model ?? '',
    rootPath: input.root_path,
    vaultBackend: input.vault_backend ?? 'team',
    space: input.space ?? '',
  });
  return mapCollection(raw);
}

/** 工作台 › 资料：把资料库挪到「我的资料 / 公司资料」。 */
export async function updateCollectionSpace(id: string, space: 'mine' | 'company'): Promise<KnowledgeCollection> {
  return mapCollection(await svc.UpdateCollectionSpace({ id, space }));
}

// ---------- 本机动作（工作台 › 资料 P1；后端开 FEATURES_LOCAL_REVEAL_ENABLED 才有这几个路由，只给管理员） ----------

export type LocalDirListing = {
  /** 当前目录；空 = 根层（主目录 + 各盘符） */
  path: string;
  /** 上一级；空 = 回到根层 */
  parent: string;
  dirs: Array<{ name: string; path: string }>;
};

/** listLocalDirs 列后端所在机器的文件夹（建库向导选本机文件夹）。 */
export async function listLocalDirs(path = ''): Promise<LocalDirListing> {
  const res = await kratosApi.get('/v1/knowledge/local-dirs', { params: { path }, skipErrorNotify: true });
  const r = asRecord(res.data);
  const dirs = Array.isArray(r.dirs) ? r.dirs.map(asRecord) : [];
  return {
    path: pickStr(r, 'path', 'path'),
    parent: pickStr(r, 'parent', 'parent'),
    dirs: dirs.map((d) => ({ name: pickStr(d, 'name', 'name'), path: pickStr(d, 'path', 'path') })),
  };
}

/** createLocalDir 在本机 parent 下新建一个文件夹，返回新路径。 */
export async function createLocalDir(parent: string, name: string): Promise<string> {
  const res = await kratosApi.post('/v1/knowledge/local-dirs', { parent, name }, { skipErrorNotify: true });
  return pickStr(asRecord(res.data), 'path', 'path');
}

/** openDocumentLocally 用本机默认程序打开资料库里的文件。412/400/501/404 由调用方改成下载。 */
export async function openDocumentLocally(id: string): Promise<void> {
  await kratosApi.post(`/v1/knowledge/documents/${encodeURIComponent(id)}/open-local`, {}, { skipErrorNotify: true });
}

export async function deleteCollection(id: string): Promise<void> {
  await svc.DeleteCollection({ id });
}

// ---------- Documents ----------

export async function listDocuments(
  collectionId: string,
  params: { limit?: number; offset?: number } = {},
): Promise<ListDocumentsResult> {
  const res = asRecord(await svc.ListDocuments({ collectionId, limit: params.limit, offset: params.offset }));
  const itemsRaw = res.items ?? res.Items;
  const items = Array.isArray(itemsRaw) ? itemsRaw.map(mapDocument) : [];
  return { items, total: pickI32(res, 'total', 'total') || items.length };
}

export async function ingestDocument(input: IngestDocumentInput): Promise<KnowledgeDocument> {
  const raw = await svc.IngestDocument({
    collectionId: input.collection_id,
    source: input.source,
    mimeType: input.mime_type ?? '',
    contentBase64: input.content_base64,
    metadataJson: input.metadata_json ?? '{}',
    chunkSize: input.chunk_size ?? 0,
    chunkOverlap: input.chunk_overlap ?? 0,
    chunkStrategy: input.chunk_strategy ?? '',
    organizeToMarkdown: input.organize_to_markdown,
    targetDir: input.target_dir ?? '',
    parentChunkSize: undefined,
  });
  return mapDocument(raw);
}

export async function getDocumentContent(id: string): Promise<KnowledgeDocumentContent> {
  const r = asRecord(await svc.GetDocumentContent({ id }));
  return {
    id: pickStr(r, 'id', 'id'),
    content_text: pickStr(r, 'content_text', 'contentText'),
    organized: pickBool(r, 'organized', 'organized'),
    raw_content: pickStr(r, 'raw_content', 'rawContent'),
    base_hash: pickStr(r, 'base_hash', 'baseHash'),
  };
}

/** 单篇元数据按权限读取；深链/跨库命中不能依赖当前分页列表。 */
export async function getDocument(id: string): Promise<KnowledgeDocument> {
  return mapDocument(await svc.GetDocument({ id }));
}

/** updateDocumentContent 编辑保存（G2-B5）：body 写回 vault 文件（frontmatter 保留），
 *  CAS 冲突仍写入并留双份（返回 conflict=true，前端提示重载）。 */
export async function updateDocumentContent(
  id: string,
  content: string,
  baseHash: string,
): Promise<{ document: KnowledgeDocument; conflict: boolean; base_hash?: string }> {
  const r = asRecord(await svc.UpdateDocumentContent({ id, content, baseHash }));
  return {
    document: mapDocument(r.document ?? r.Document),
    conflict: pickBool(r, 'conflict', 'conflict'),
    base_hash: pickStr(r, 'base_hash', 'baseHash'),
  };
}

/** fetchDocumentAsset 原始文件流（G2-B6）：带 JWT 拉取 blob，供 <img>/<audio>/<video>
 *  object URL 渲染或 word 等原文下载。skipErrorNotify——失败由调用方降级处理。 */
export async function fetchDocumentAsset(id: string): Promise<{ blob: Blob; filename: string }> {
  const res = await kratosApi.get(`/v1/knowledge/documents/${encodeURIComponent(id)}/asset`, {
    responseType: 'blob',
    skipErrorNotify: true,
  });
  const cd = String(res.headers?.['content-disposition'] ?? '');
  let filename = '';
  const extMatch = /filename\*\s*=\s*(?:UTF-8''|utf-8'')([^;\s]+)/i.exec(cd);
  if (extMatch?.[1]) {
    try {
      filename = decodeURIComponent(extMatch[1]);
    } catch {
      filename = extMatch[1];
    }
  }
  if (!filename) {
    const m = /filename="([^"]*)"/.exec(cd) ?? /filename=([^;\s]+)/.exec(cd);
    filename = m?.[1] ?? '';
  }
  return { blob: res.data as Blob, filename };
}

/** saveDocumentAsset 在线编辑二进制原件（如 docx/xlsx/pptx）后写回服务端并触发重新索引。 */
export async function saveDocumentAsset(
  id: string,
  blob: Blob,
  mimeType = 'application/octet-stream',
): Promise<{ id: string; size_bytes: number; status: string }> {
  const res = await kratosApi.put(`/v1/knowledge/documents/${encodeURIComponent(id)}/asset`, blob, {
    headers: { 'Content-Type': blob.type || mimeType },
    skipErrorNotify: true,
  });
  const r = asRecord(res.data);
  return {
    id: pickStr(r, 'id', 'id') || id,
    size_bytes: pickI64(r, 'size_bytes', 'sizeBytes') || blob.size,
    status: pickStr(r, 'status', 'status') || 'indexed',
  };
}

export type OfficeProviderKind = 'onlyoffice' | 'collabora' | 'builtin';

export interface OfficeSessionResponse {
  provider: OfficeProviderKind;
  available: boolean;
  can_edit: boolean;
  public_url?: string;
  script_url?: string;
  onlyoffice?: {
    config: Record<string, unknown>;
  };
  collabora?: {
    iframe_url: string;
    wopi_src?: string;
    access_token: string;
    access_token_ttl: number;
  };
}

export interface OfficeEngineConfigResponse {
  configured_mode: string;
  active_provider: OfficeProviderKind;
  onlyoffice: { public_url: string; healthy: boolean };
  collabora: { public_url: string; healthy: boolean };
}

/** createDocumentOfficeSession 请求后端签发 ONLYOFFICE 或 Collabora Online (WOPI) 会话；未启动外部容器时返回 builtin。 */
export async function createDocumentOfficeSession(
  id: string,
  opts: { provider?: string; mode?: 'edit' | 'view'; lang?: string; origin?: string } = {},
): Promise<OfficeSessionResponse> {
  const res = await kratosApi.post(`/v1/knowledge/documents/${encodeURIComponent(id)}/office-session`, opts, {
    skipErrorNotify: true,
  });
  const r = asRecord(res.data);
  const rawProvider = pickStr(r, 'provider', 'provider');
  const provider: OfficeProviderKind =
    rawProvider === 'onlyoffice' || rawProvider === 'collabora' ? rawProvider : 'builtin';
  const oo = r.onlyoffice ? asRecord(r.onlyoffice) : undefined;
  const co = r.collabora ? asRecord(r.collabora) : undefined;
  return {
    provider,
    available: pickBool(r, 'available', 'available'),
    can_edit: pickBool(r, 'can_edit', 'canEdit'),
    public_url: pickStr(r, 'public_url', 'publicUrl') || undefined,
    script_url: pickStr(r, 'script_url', 'scriptUrl') || undefined,
    onlyoffice: oo ? { config: asRecord(oo.config) } : undefined,
    collabora: co
      ? {
          iframe_url: pickStr(co, 'iframe_url', 'iframeUrl'),
          wopi_src: pickStr(co, 'wopi_src', 'wopiSrc') || undefined,
          access_token: pickStr(co, 'access_token', 'accessToken'),
          access_token_ttl: pickNum(co, 'access_token_ttl', 'accessTokenTtl'),
        }
      : undefined,
  };
}

/** getOfficeEngineConfig 查询当前 ONLYOFFICE / Collabora 双引擎配置与健康状态。 */
export async function getOfficeEngineConfig(): Promise<OfficeEngineConfigResponse> {
  const res = await kratosApi.get('/v1/knowledge/office-config', { skipErrorNotify: true });
  const r = asRecord(res.data);
  const activeRaw = pickStr(r, 'active_provider', 'activeProvider');
  const active_provider: OfficeProviderKind =
    activeRaw === 'onlyoffice' || activeRaw === 'collabora' ? activeRaw : 'builtin';
  const oo = asRecord(r.onlyoffice);
  const co = asRecord(r.collabora);
  return {
    configured_mode: pickStr(r, 'configured_mode', 'configuredMode') || 'auto',
    active_provider,
    onlyoffice: {
      public_url: pickStr(oo, 'public_url', 'publicUrl'),
      healthy: pickBool(oo, 'healthy', 'healthy'),
    },
    collabora: {
      public_url: pickStr(co, 'public_url', 'publicUrl'),
      healthy: pickBool(co, 'healthy', 'healthy'),
    },
  };
}

export async function deleteDocument(id: string): Promise<void> {
  await svc.DeleteDocument({ id });
}

/** reembedDocuments 文档重嵌入受理（B1）：从已存正文重建向量索引（无需原文件），
 *  G-39：按「当前 dim」补齐 chunk_embeddings 侧表缺行的 UI 上传文档（换模型不再
 *  清向量，旧 dim 侧行共存）；vault 文档由 vault_sync 自愈（后端跳过）。 */
export async function reembedDocuments(
  collectionId: string,
  docIds?: string[],
  chunkSize?: number,
  chunkOverlap?: number,
): Promise<{ accepted_count: number; skipped_count: number }> {
  const r = asRecord(
    await svc.ReembedDocuments({
      collectionId,
      docIds: docIds ?? [],
      chunkSize: chunkSize ?? 0,
      chunkOverlap: chunkOverlap ?? 0,
      chunkStrategy: undefined,
    }),
  );
  return {
    accepted_count: pickI32(r, 'accepted_count', 'acceptedCount'),
    skipped_count: pickI32(r, 'skipped_count', 'skippedCount'),
  };
}

// US-14：文档跨库移动（默认库收件箱 → 分类库归档）；目标库 dim 不一致时后端拒绝。
export async function moveDocument(id: string, targetCollectionId: string): Promise<KnowledgeDocument> {
  const raw = await svc.MoveDocument({ id, targetCollectionId });
  return mapDocument(raw);
}

// G3-B4：库内跨目录移动（拖拽移动）；同名冲突 CodeConflict → 前端弹 覆盖(overwrite)/
// 保留两份(rename)/取消；文档身份/chunks/hash 保留，入链服务端重建。
export async function moveDocumentToDir(
  id: string,
  targetDir: string,
  conflictPolicy = '',
  newName = '',
): Promise<KnowledgeDocument> {
  const raw = await svc.MoveDocumentToDir({ id, targetDir, conflictPolicy, newName });
  return mapDocument(raw);
}

/** 改名（留在原目录）：本机资料库直接改磁盘上的文件名。 */
export async function renameDocument(id: string, newName: string, conflictPolicy = ''): Promise<KnowledgeDocument> {
  return moveDocumentToDir(id, '', conflictPolicy, newName);
}

export type VaultTrashItem = { path: string; orig_path: string; size_bytes: number; modified_at: string };

/** 回收站 / 历史版本（本机资料库 .aranea/trash）；relPath 非空 = 只要这个文件的历史版本。 */
export async function listVaultTrash(collectionId: string, relPath = ''): Promise<VaultTrashItem[]> {
  const res = await svc.ListVaultTrash({ collectionId, relPath });
  return (res.items ?? []).map((r) => ({
    path: String(r.path ?? ''),
    orig_path: String(r.origPath ?? ''),
    size_bytes: Number(r.sizeBytes ?? 0),
    modified_at: String(r.modifiedAt ?? ''),
  }));
}

export async function getVaultTrashContent(collectionId: string, path: string): Promise<string> {
  const res = await svc.GetVaultTrashContent({ collectionId, path });
  return String(res.content ?? '');
}

export async function restoreVaultTrash(collectionId: string, path: string): Promise<string> {
  const res = await svc.RestoreVaultTrash({ collectionId, path });
  return String(res.relPath ?? '');
}

export async function purgeVaultTrash(collectionId: string, paths: string[] = []): Promise<number> {
  const res = await svc.PurgeVaultTrash({ collectionId, paths });
  return Number(res.deleted ?? 0);
}

// ---------- Vault explorer（P3 资源管理器） ----------

/** listVaultTree 懒加载 vault 文件夹直接子节点（prefix 空 = 根层）。 */
export async function listVaultTree(collectionId: string, prefix = ''): Promise<VaultTreeNode[]> {
  const res = asRecord(await svc.ListVaultTree({ collectionId, prefix }));
  const itemsRaw = res.items ?? res.Items;
  return Array.isArray(itemsRaw) ? itemsRaw.map(mapVaultTreeNode) : [];
}

/** createVaultDir 树内新建目录（G1-B2；幂等，嵌套父级一并创建）。 */
export async function createVaultDir(collectionId: string, dirPath: string): Promise<void> {
  await svc.CreateVaultDir({ collectionId, dirPath });
}

/** createVaultDocument 树内新建模板 .md 并立即索引（G1-B2；同名 CodeConflict）。 */
export async function createVaultDocument(collectionId: string, relPath: string): Promise<KnowledgeDocument> {
  const raw = await svc.CreateVaultDocument({ collectionId, relPath });
  return mapDocument(raw);
}

/** listDocumentLinks 列出文档已解析关联（双向；linkType 空 = 全部三类，R-3 来源标注）。 */
export async function listDocumentLinks(docId: string, linkType = ''): Promise<KnowledgeLink[]> {
  const res = asRecord(await svc.ListDocumentLinks({ id: docId, linkType }));
  const itemsRaw = res.items ?? res.Items;
  return Array.isArray(itemsRaw) ? itemsRaw.map(mapKnowledgeLink) : [];
}

// ---------- Block backlinks（SP1-E/I-1 块级反链） ----------

function mapBlockBacklink(raw: unknown): BlockBacklink {
  const r = asRecord(raw);
  return {
    src_block_id: pickStr(r, 'src_block_id', 'srcBlockId'),
    src_doc_id: pickStr(r, 'src_doc_id', 'srcDocId'),
    src_collection_id: pickStr(r, 'src_collection_id', 'srcCollectionId'),
    src_doc_name: pickStr(r, 'src_doc_name', 'srcDocName'),
    raw_target: pickStr(r, 'raw_target', 'rawTarget'),
    edge_type: pickStr(r, 'edge_type', 'edgeType'),
    context: pickStr(r, 'context', 'context'),
    ambiguous: pickBool(r, 'ambiguous', 'ambiguous'),
  };
}

/** listBlockBacklinks 列出文档的块级反向链接（SP1-E：按文档聚合所有块的入边）。
 *  生成客户端只实现主绑定 blocks/{block_id} 路径（block_id 必填），doc 级聚合走
 *  additional_binding GET /v1/knowledge/documents/{doc_id}/block-backlinks 直连。
 *  注意：kratosApi.get 裸调返回 AxiosResponse，载荷在 .data（requestHandler 才解包）。 */
export async function listBlockBacklinks(docId: string): Promise<BlockBacklink[]> {
  const res = asRecord(
    (await kratosApi.get(`/v1/knowledge/documents/${encodeURIComponent(docId)}/block-backlinks`)).data,
  );
  const itemsRaw = res.items ?? res.Items;
  return Array.isArray(itemsRaw) ? itemsRaw.map(mapBlockBacklink) : [];
}

// ---------- Dangling links（SP1-E/I-2 悬空链） ----------

function mapDanglingLink(raw: unknown): DanglingLink {
  const r = asRecord(raw);
  const refsRaw = r.refs ?? r.Refs;
  return {
    raw_target: pickStr(r, 'raw_target', 'rawTarget'),
    ref_count: pickI32(r, 'ref_count', 'refCount'),
    refs: Array.isArray(refsRaw) ? refsRaw.map(mapBlockBacklink) : [],
  };
}

/** listDanglingLinks 悬空链列表（SP1-E：raw_target 聚合 + 引用计数，「未创建笔记」视图）。 */
export async function listDanglingLinks(collectionId: string): Promise<DanglingLink[]> {
  const res = asRecord(await svc.ListDanglingLinks({ id: collectionId }));
  const itemsRaw = res.items ?? res.Items;
  return Array.isArray(itemsRaw) ? itemsRaw.map(mapDanglingLink) : [];
}

// ---------- Unlinked mentions（P2-7 未链接提及） ----------

function mapUnlinkedMention(raw: unknown): UnlinkedMention {
  const r = asRecord(raw);
  return {
    src_doc_id: pickStr(r, 'src_doc_id', 'srcDocId'),
    src_doc_name: pickStr(r, 'src_doc_name', 'srcDocName'),
    count: pickI32(r, 'count', 'count'),
    snippet: pickStr(r, 'snippet', 'snippet'),
  };
}

/** listUnlinkedMentions 未链接提及（P2-7）：本文档名在他文档正文中的纯文本出现。
 *  GET /v1/knowledge/documents/{doc_id}/unlinked-mentions 直连（kratosApi.get 裸调
 *  返回 AxiosResponse，载荷在 .data）。 */
export async function listUnlinkedMentions(docId: string): Promise<UnlinkedMention[]> {
  const res = asRecord(
    (await kratosApi.get(`/v1/knowledge/documents/${encodeURIComponent(docId)}/unlinked-mentions`)).data,
  );
  const itemsRaw = res.items ?? res.Items;
  return Array.isArray(itemsRaw) ? itemsRaw.map(mapUnlinkedMention) : [];
}

export async function previewOutgoingAutolink(docId: string): Promise<AutolinkPreview> {
  const r = asRecord(
    (await kratosApi.get(`/v1/knowledge/documents/${encodeURIComponent(docId)}/autolink-preview`)).data,
  );
  return {
    doc_id: pickStr(r, 'doc_id', 'docId'),
    replacements: pickI32(r, 'replacements', 'replacements'),
    preview: pickStr(r, 'preview', 'preview'),
    unchanged: pickBool(r, 'unchanged', 'unchanged'),
  };
}

export async function applyOutgoingAutolink(docId: string): Promise<AutolinkApplyResult> {
  const r = asRecord((await kratosApi.post(`/v1/knowledge/documents/${encodeURIComponent(docId)}/autolink`)).data);
  return {
    doc_id: pickStr(r, 'doc_id', 'docId'),
    replacements: pickI32(r, 'replacements', 'replacements'),
  };
}

export async function getCollectionHealth(collectionId: string): Promise<CollectionHealth> {
  const r = asRecord(
    (await kratosApi.get(`/v1/knowledge/collections/${encodeURIComponent(collectionId)}/health`)).data,
  );
  return {
    document_count: pickI32(r, 'document_count', 'documentCount'),
    edge_count: pickI32(r, 'edge_count', 'edgeCount'),
    explicit_edges: pickI32(r, 'explicit_edges', 'explicitEdges'),
    isolated_count: pickI32(r, 'isolated_count', 'isolatedCount'),
    orphan_rate: pickNum(r, 'orphan_rate', 'orphanRate'),
    link_density: pickNum(r, 'link_density', 'linkDensity'),
    dangling_count: pickI32(r, 'dangling_count', 'danglingCount'),
    writeback_notes: pickI32(r, 'writeback_notes', 'writebackNotes'),
    writeback_latest: pickStr(r, 'writeback_latest', 'writebackLatest'),
  };
}

export async function listCollectionExperts(collectionId: string): Promise<KnowledgeExpert[]> {
  const res = asRecord(
    (await kratosApi.get(`/v1/knowledge/collections/${encodeURIComponent(collectionId)}/experts`)).data,
  );
  const itemsRaw = res.items ?? res.Items;
  if (!Array.isArray(itemsRaw)) return [];
  return itemsRaw.map((raw) => {
    const r = asRecord(raw);
    return {
      agent_id: pickStr(r, 'agent_id', 'agentId'),
      user_id: pickStr(r, 'user_id', 'userId'),
      fact_count: pickI32(r, 'fact_count', 'factCount'),
      last_kind: pickStr(r, 'last_kind', 'lastKind'),
    };
  });
}

export async function listWriteBackPending(collectionId: string): Promise<PendingWriteBackItem[]> {
  const res = asRecord(
    (await kratosApi.get(`/v1/knowledge/collections/${encodeURIComponent(collectionId)}/writeback-pending`)).data,
  );
  const itemsRaw = res.items ?? res.Items;
  if (!Array.isArray(itemsRaw)) return [];
  return itemsRaw.map((raw) => {
    const r = asRecord(raw);
    return {
      fact_id: pickStr(r, 'fact_id', 'factId'),
      statement: pickStr(r, 'statement', 'statement'),
      kind: pickStr(r, 'kind', 'kind'),
      confidence: pickNum(r, 'confidence', 'confidence'),
      agent_id: pickStr(r, 'agent_id', 'agentId'),
      user_id: pickStr(r, 'user_id', 'userId'),
      session_id: pickStr(r, 'session_id', 'sessionId'),
      source: pickStr(r, 'source', 'source'),
    };
  });
}

export async function applyWriteBackPending(
  collectionId: string,
  factIds: string[] = [],
): Promise<{ appended: number; doc_id: string }> {
  const r = asRecord(
    (
      await kratosApi.post(`/v1/knowledge/collections/${encodeURIComponent(collectionId)}/writeback-pending/apply`, {
        fact_ids: factIds,
      })
    ).data,
  );
  return {
    appended: pickI32(r, 'appended', 'appended'),
    doc_id: pickStr(r, 'doc_id', 'docId'),
  };
}

/** listGovernanceProposals 治理提案分页列表（G-30）：items 走 LIMIT/OFFSET，
 *  total 为同 WHERE 口径总数（前端据此渲染翻页）。 */
export async function listGovernanceProposals(
  collectionId: string,
  status = 'pending',
  params: { limit?: number; offset?: number } = {},
): Promise<ListGovernanceProposalsResult> {
  const res = asRecord(
    await svc.ListGovernanceProposals({
      collectionId,
      status,
      limit: params.limit ?? 20,
      offset: params.offset ?? 0,
    }),
  );
  const itemsRaw = res.items ?? res.Items;
  const items = Array.isArray(itemsRaw)
    ? itemsRaw.map((raw) => {
        const r = asRecord(raw);
        return {
          id: pickI64(r, 'id', 'id'),
          collection_id: pickStr(r, 'collection_id', 'collectionId'),
          kind: pickStr(r, 'kind', 'kind'),
          risk: pickStr(r, 'risk', 'risk'),
          status: pickStr(r, 'status', 'status'),
          payload_json: pickStr(r, 'payload_json', 'payloadJson'),
          created_at: pickStr(r, 'created_at', 'createdAt'),
        };
      })
    : [];
  return { items, total: pickI32(res, 'total', 'total') || items.length };
}

export async function resolveGovernanceProposal(id: number, decision: string): Promise<{ id: number; status: string }> {
  const r = asRecord(await svc.ResolveGovernanceProposal({ id, decision }));
  return { id: pickI64(r, 'id', 'id'), status: pickStr(r, 'status', 'status') };
}

/** curateKnowledge 治理仪表盘手动触发一轮词条治理（G-30）：异步受理（409 = 同库
 *  在途）；dryRun=true 仅探测不应用（预演治理效果）；进度/终态走 knowledge_curate WS。 */
export async function curateKnowledge(collectionId: string, dryRun = false): Promise<{ status: string }> {
  const r = asRecord(await svc.CurateKnowledgeNow({ collectionId, dryRun }));
  return { status: pickStr(r, 'status', 'status') };
}

/** getWriteBackHome 工作区写回落点（US-46）：只解析不创建。 */
export async function getWriteBackHome(): Promise<WriteBackHome> {
  const r = asRecord((await kratosApi.get('/v1/knowledge/writeback-home')).data);
  return {
    found: pickBool(r, 'found', 'found'),
    collection_id: pickStr(r, 'collection_id', 'collectionId'),
    name: pickStr(r, 'name', 'name'),
    vault_backend: pickStr(r, 'vault_backend', 'vaultBackend'),
  };
}

export async function updateDocumentVisibility(
  id: string,
  visibility: 'collection' | 'private' | 'shared',
  sharedWith: string[] = [],
): Promise<{ id: string; visibility: string; owner_user_id: string; shared_with?: string[] }> {
  const r = asRecord(
    (
      await kratosApi.post(`/v1/knowledge/documents/${encodeURIComponent(id)}/visibility`, {
        visibility,
        ...(visibility === 'shared' ? { shared_with: sharedWith } : {}),
      })
    ).data,
  );
  return {
    id: pickStr(r, 'id', 'id'),
    visibility: pickStr(r, 'visibility', 'visibility') || 'collection',
    owner_user_id: pickStr(r, 'owner_user_id', 'ownerUserId'),
    shared_with: pickStrList(r, 'shared_with', 'sharedWith'),
  };
}

/** backfillAutolinkIndex 显式回填存量出链并重建索引（US-45）；会改写 Markdown。 */
export async function backfillAutolinkIndex(collectionId: string): Promise<void> {
  await kratosApi.post(`/v1/knowledge/collections/${encodeURIComponent(collectionId)}/autolink-backfill`);
}

/** recordLinkUse wikilink 落链上报（B4 #8）：补全选中目标后 upsert recency 行。
 *  best-effort——调用方应 catch 忽略失败（recency 非正确性依赖）。 */
export async function recordLinkUse(collectionId: string, docId: string): Promise<void> {
  await kratosApi.post(`/v1/knowledge/collections/${encodeURIComponent(collectionId)}/link-uses`, {
    collection_id: collectionId,
    doc_id: docId,
  });
}

/** listRecentLinkUses 最近落链目标（B4 #8）：last_used_at 降序，驱动空查询 [[ 补全排序。 */
export async function listRecentLinkUses(collectionId: string, limit = 32): Promise<LinkUseEntry[]> {
  const res = asRecord(
    (
      await kratosApi.get(`/v1/knowledge/collections/${encodeURIComponent(collectionId)}/link-uses`, {
        params: { limit },
      })
    ).data,
  );
  const itemsRaw = res.items ?? res.Items;
  if (!Array.isArray(itemsRaw)) return [];
  return itemsRaw.map((raw) => {
    const r = asRecord(raw);
    return { doc_id: pickStr(r, 'doc_id', 'docId'), last_used_at: pickStr(r, 'last_used_at', 'lastUsedAt') };
  });
}

// ---------- Promote（SP1-G/I-3 晋升到团队库） ----------

function mapPromoteResult(raw: unknown): PromoteResult {
  const r = asRecord(raw);
  const createdRaw = r.created_blocks ?? r.createdBlocks;
  const cascadeRaw = r.cascade_candidates ?? r.cascadeCandidates;
  return {
    created_blocks: Array.isArray(createdRaw)
      ? createdRaw.map((v) => {
          const e = asRecord(v);
          return {
            src_block_id: pickStr(e, 'src_block_id', 'srcBlockId'),
            new_block_id: pickStr(e, 'new_block_id', 'newBlockId'),
            target_doc_id: pickStr(e, 'target_doc_id', 'targetDocId'),
          };
        })
      : [],
    cascade_candidates: Array.isArray(cascadeRaw)
      ? cascadeRaw.map((v) => {
          const e = asRecord(v);
          return {
            src_block_id: pickStr(e, 'src_block_id', 'srcBlockId'),
            raw_target: pickStr(e, 'raw_target', 'rawTarget'),
            dst_doc_id: pickStr(e, 'dst_doc_id', 'dstDocId'),
            dst_collection_id: pickStr(e, 'dst_collection_id', 'dstCollectionId'),
          };
        })
      : [],
  };
}

/** promoteDocuments 文档级晋升（SP1-I）：后端解析整文档全部块走同一晋升管线
 *  （谱系 + 级联提示 + 目标文档 chunk 重放）。目标库必须 vault_backend=team。 */
export async function promoteDocuments(docIds: string[], targetCollectionId: string): Promise<PromoteResult> {
  const raw = await svc.PromoteBlocks({ docIds, targetCollectionId, blockIds: undefined });
  return mapPromoteResult(raw);
}

// ---------- Collection graph（G4-B8 3D 知识图谱） ----------

function mapGraphNode(raw: unknown): CollectionGraphNode {
  const r = asRecord(raw);
  return {
    doc_id: pickStr(r, 'doc_id', 'docId'),
    name: pickStr(r, 'name', 'name'),
    rel_path: pickStr(r, 'rel_path', 'relPath'),
    doc_type: pickStr(r, 'doc_type', 'docType'),
    degree: pickI32(r, 'degree', 'degree'),
  };
}

function mapGraphEdge(raw: unknown): CollectionGraphEdge {
  const r = asRecord(raw);
  return {
    source: pickStr(r, 'source', 'source'),
    target: pickStr(r, 'target', 'target'),
    type: pickStr(r, 'type', 'type'),
  };
}

/** listCollectionGraph 单库全量图谱（G4-B8）：linkTypes 空 = 全部类型；
 *  pathPrefix 目录前缀过滤（空 = 全库）；一次性返回，无分页。 */
export async function listCollectionGraph(
  collectionId: string,
  linkTypes: string[] = [],
  pathPrefix = '',
): Promise<CollectionGraph> {
  const res = asRecord(await svc.ListCollectionGraph({ collectionId, linkTypes, pathPrefix }));
  const nodesRaw = res.nodes ?? res.Nodes;
  const edgesRaw = res.edges ?? res.Edges;
  return {
    nodes: Array.isArray(nodesRaw) ? nodesRaw.map(mapGraphNode) : [],
    edges: Array.isArray(edgesRaw) ? edgesRaw.map(mapGraphEdge) : [],
  };
}

/** listDocumentNeighborhood 文档 N 跳无向邻域子图（SP2-8 右栏局部图）：服务端 BFS 裁剪，
 *  仅传输小邻域（大库免全图传输）；节点/边形状与全库图谱一致（degree 为全图口径）。 */
export async function listDocumentNeighborhood(docId: string, hops = 2): Promise<CollectionGraph> {
  const res = asRecord(await svc.ListDocumentNeighborhood({ docId, hops }));
  const nodesRaw = res.nodes ?? res.Nodes;
  const edgesRaw = res.edges ?? res.Edges;
  return {
    nodes: Array.isArray(nodesRaw) ? nodesRaw.map(mapGraphNode) : [],
    edges: Array.isArray(edgesRaw) ? edgesRaw.map(mapGraphEdge) : [],
  };
}

// ---------- 索引重建（SP2-6 命令面板） ----------

/** rebuildKnowledgeIndex 触发块级派生索引（blocks/refs）流式重建；异步执行，立即返回受理结果。 */
export async function rebuildKnowledgeIndex(collectionId: string): Promise<void> {
  await svc.RebuildKnowledgeIndex({ id: collectionId });
}

/** reindexVault 触发 local vault 全量重索引（G-11）：文件系统为真相源强制重建
 *  chunks/向量/links；team 库/无 root_path 由服务端拒绝；进度走 knowledge_vault_reindex WS。 */
export async function reindexVault(collectionId: string): Promise<void> {
  await svc.ReindexVault({ id: collectionId });
}

/** enableCollectionSemantic 词法库一键启用语义层（B2，单向）：绑定当前全局 embedder，
 *  全部文档经 B1 管线重嵌入；返回受理计数与绑定的模型/dim。 */
export async function enableCollectionSemantic(collectionId: string): Promise<EnableSemanticResult> {
  const r = asRecord(await svc.EnableCollectionSemantic({ collectionId }));
  return {
    enqueued_docs: pickI32(r, 'enqueued_docs', 'enqueuedDocs'),
    embedding_model: pickStr(r, 'embedding_model', 'embeddingModel'),
    dim: pickI32(r, 'dim', 'dim'),
  };
}

// ---------- 实体治理（G5-F/G5-G） ----------

function mapMergeSuggestion(raw: unknown): EntityMergeSuggestion {
  const r = asRecord(raw);
  return {
    keeper_id: pickI64(r, 'keeper_id', 'keeperId'),
    keeper_name: pickStr(r, 'keeper_name', 'keeperName'),
    mergee_id: pickI64(r, 'mergee_id', 'mergeeId'),
    mergee_name: pickStr(r, 'mergee_name', 'mergeeName'),
    source: pickStr(r, 'source', 'source'),
    similarity: pickNum(r, 'similarity', 'similarity'),
    tier: pickStr(r, 'tier', 'tier'),
  };
}

/** listEntityMergeSuggestions 合并建议列表（G5-F B11）：norm 冲突组在前，
 *  embedding 高相似对按相似度降序追加；未配置 embedding 时仅 norm 组。 */
export async function listEntityMergeSuggestions(collectionId: string): Promise<EntityMergeSuggestion[]> {
  const res = asRecord(await svc.ListEntityMergeSuggestions({ collectionId }));
  const itemsRaw = res.items ?? res.Items;
  return Array.isArray(itemsRaw) ? itemsRaw.map(mapMergeSuggestion) : [];
}

/** mergeKnowledgeEntities 一键合并（G5-F B10）：事务重写 mergee 的文档提及与
 *  关联引用指向 keeper，mergee 名落 keeper 别名（跨同步持久）；返回重写条数。 */
export async function mergeKnowledgeEntities(input: {
  collectionId: string;
  keeperId: number;
  mergeeIds: number[];
}): Promise<MergeEntitiesResult> {
  const res = asRecord(await svc.MergeKnowledgeEntities(input));
  return {
    rewritten_mentions: pickI64(res, 'rewritten_mentions', 'rewrittenMentions'),
    rewritten_links: pickI64(res, 'rewritten_links', 'rewrittenLinks'),
    merged_entities: pickI64(res, 'merged_entities', 'mergedEntities'),
  };
}

// ---------- Search ----------

export async function searchKnowledge(query: SearchKnowledgeQuery): Promise<KnowledgeChunk[]> {
  const res = asRecord(
    await svc.Search({
      collectionId: query.collection_id,
      query: query.query,
      topK: query.top_k,
      minScore: query.min_score,
      filterJson: query.filter_json,
      useRerank: query.use_rerank,
      rerankCandidates: query.rerank_candidates,
      rewriteStrategy: query.rewrite_strategy ?? '',
      hybridSearch: query.hybrid_search ?? '',
      // G3-B7：搜索范围选择器（vault 相对目录前缀；空 = 全库）。
      pathPrefix: query.path_prefix ?? '',
      useEval: query.use_eval,
    }),
  );
  const chunksRaw = res.chunks ?? res.Chunks;
  return Array.isArray(chunksRaw) ? chunksRaw.map(mapChunk) : [];
}

/** G-19 hit-test：单库检索调试——与 Search 同链路（路由/混合/rerank 保真），
 *  但不写 access_log（调试流量不得污染 base-level/个性化信号）。 */
export async function debugKnowledgeSearch(query: {
  collection_id: string;
  query: string;
  top_k?: number;
  use_rerank?: boolean;
  hybrid_search?: string;
  path_prefix?: string;
}): Promise<KnowledgeHitTestResult> {
  const res = asRecord(
    await svc.DebugKnowledgeSearch({
      collectionId: query.collection_id,
      query: query.query,
      topK: query.top_k ?? 10,
      minScore: undefined,
      filterJson: undefined,
      useRerank: query.use_rerank,
      hybridSearch: query.hybrid_search ?? '',
      pathPrefix: query.path_prefix ?? '',
    }),
  );
  const chunksRaw = res.chunks ?? res.Chunks;
  return {
    chunks: Array.isArray(chunksRaw) ? chunksRaw.map(mapChunk) : [],
    mode_used: pickStr(res, 'mode_used', 'modeUsed'),
    reranked: Boolean(res.reranked ?? res.Reranked ?? false),
  };
}

export async function getEmbedderConfig(): Promise<EmbedderConfig> {
  const r = asRecord(await svc.GetEmbedderConfig({}));
  return {
    provider: pickStr(r, 'provider', 'provider'),
    base_url: pickStr(r, 'base_url', 'baseUrl'),
    model: pickStr(r, 'model', 'model'),
    dim: pickI32(r, 'dim', 'dim'),
    configured: pickBool(r, 'configured', 'configured'),
    has_api_key: pickBool(r, 'has_api_key', 'hasApiKey'),
  };
}

export async function updateEmbedderConfig(input: UpdateEmbedderConfigInput): Promise<EmbedderConfig> {
  const raw = asRecord(
    await svc.UpdateEmbedderConfig({
      provider: input.provider ?? '',
      baseUrl: input.base_url ?? '',
      apiKey: input.api_key ?? '',
      model: input.model ?? '',
      dim: input.dim ?? 0,
    }),
  );
  const cfg = asRecord(raw.config ?? raw.Config);
  return {
    provider: pickStr(cfg, 'provider', 'provider'),
    base_url: pickStr(cfg, 'base_url', 'baseUrl'),
    model: pickStr(cfg, 'model', 'model'),
    dim: pickI32(cfg, 'dim', 'dim'),
    configured: pickBool(cfg, 'configured', 'configured'),
    has_api_key: pickBool(cfg, 'has_api_key', 'hasApiKey'),
  };
}

// ───────────────────────── Source Sync 连接器 API（G-38 W8，custom JSON 路由族） ─────────────────────────
//
// ⑦ 契约：/v1/knowledge/connectors 族为 custom JSON（非 proto——ADR-KN-20261023-G38-API），
// 响应体即 JSON 直出（无信封），键名 snake_case 直通。kratosApi 裸调先例：
// 返回 AxiosResponse，载荷在 .data。

function mapSourceConnector(raw: unknown): SourceConnector {
  const r = asRecord(raw);
  return {
    id: pickStr(r, 'id', 'id'),
    kind: pickStr(r, 'kind', 'kind'),
    name: pickStr(r, 'name', 'name'),
    collection_id: pickStr(r, 'collection_id', 'collectionId'),
    config_json: pickStr(r, 'config_json', 'configJson'),
    interval_seconds: pickI32(r, 'interval_seconds', 'intervalSeconds'),
    enabled: pickBool(r, 'enabled', 'enabled'),
    sync_state: pickStr(r, 'sync_state', 'syncState'),
    next_run_at: pickStr(r, 'next_run_at', 'nextRunAt'),
    last_run_at: pickStr(r, 'last_run_at', 'lastRunAt'),
    last_success_at: pickStr(r, 'last_success_at', 'lastSuccessAt'),
    consecutive_failures: pickI32(r, 'consecutive_failures', 'consecutiveFailures'),
    error_code: pickStr(r, 'error_code', 'errorCode'),
    error_message: pickStr(r, 'error_message', 'errorMessage'),
    max_items_per_run: pickI32(r, 'max_items_per_run', 'maxItemsPerRun'),
    max_deletes_per_run: pickI32(r, 'max_deletes_per_run', 'maxDeletesPerRun'),
    max_fetch_bytes_per_run: pickI64(r, 'max_fetch_bytes_per_run', 'maxFetchBytesPerRun'),
    created_at: pickStr(r, 'created_at', 'createdAt'),
    updated_at: pickStr(r, 'updated_at', 'updatedAt'),
  };
}

function mapSourceRun(raw: unknown): SourceSyncRun {
  const r = asRecord(raw);
  return {
    id: pickStr(r, 'id', 'id'),
    connector_id: pickStr(r, 'connector_id', 'connectorId'),
    started_at: pickStr(r, 'started_at', 'startedAt'),
    finished_at: pickStr(r, 'finished_at', 'finishedAt'),
    status: pickStr(r, 'status', 'status'),
    created: pickI32(r, 'created', 'created'),
    updated: pickI32(r, 'updated', 'updated'),
    unchanged: pickI32(r, 'unchanged', 'unchanged'),
    fetch_failed: pickI32(r, 'fetch_failed', 'fetchFailed'),
    deleted: pickI32(r, 'deleted', 'deleted'),
    miss_unknown: pickI32(r, 'miss_unknown', 'missUnknown'),
    bytes_pulled: pickI64(r, 'bytes_pulled', 'bytesPulled'),
    error_code: pickStr(r, 'error_code', 'errorCode'),
    error_message: pickStr(r, 'error_message', 'errorMessage'),
  };
}

function mapSourceItem(raw: unknown): SourceSyncItem {
  const r = asRecord(raw);
  return {
    connector_id: pickStr(r, 'connector_id', 'connectorId'),
    external_id: pickStr(r, 'external_id', 'externalId'),
    document_id: pickStr(r, 'document_id', 'documentId'),
    fingerprint: pickStr(r, 'fingerprint', 'fingerprint'),
    content_hash: pickStr(r, 'content_hash', 'contentHash'),
    own_lifecycle: pickBool(r, 'own_lifecycle', 'ownLifecycle'),
    status: pickStr(r, 'status', 'status'),
    miss_count: pickI32(r, 'miss_count', 'missCount'),
    last_seen_run_id: pickStr(r, 'last_seen_run_id', 'lastSeenRunId'),
    error_message: pickStr(r, 'error_message', 'errorMessage'),
    first_seen_at: pickStr(r, 'first_seen_at', 'firstSeenAt'),
    last_seen_at: pickStr(r, 'last_seen_at', 'lastSeenAt'),
  };
}

function mapSourceCredential(raw: unknown): SourceCredentialView {
  const r = asRecord(raw);
  return {
    id: pickStr(r, 'id', 'id'),
    connector_id: pickStr(r, 'connector_id', 'connectorId'),
    credential_key: pickStr(r, 'credential_key', 'credentialKey'),
    status: pickStr(r, 'status', 'status'),
    configured: pickBool(r, 'configured', 'configured'),
    masked_preview: pickStr(r, 'masked_preview', 'maskedPreview'),
    updated_at: pickStr(r, 'updated_at', 'updatedAt'),
  };
}

const connectorsBase = '/v1/knowledge/connectors';

export async function listSourceConnectors(): Promise<SourceConnector[]> {
  const data = asRecord((await kratosApi.get(connectorsBase)).data);
  const items = Array.isArray(data.items) ? data.items : [];
  return items.map(mapSourceConnector);
}

export async function createSourceConnector(input: SourceConnectorInput): Promise<SourceConnector> {
  const res = (await kratosApi.post(connectorsBase, input)).data;
  return mapSourceConnector(res);
}

export async function getSourceConnector(id: string): Promise<SourceConnector> {
  const res = (await kratosApi.get(`${connectorsBase}/${encodeURIComponent(id)}`)).data;
  return mapSourceConnector(res);
}

export async function updateSourceConnector(id: string, input: SourceConnectorInput): Promise<SourceConnector> {
  const res = (await kratosApi.patch(`${connectorsBase}/${encodeURIComponent(id)}`, input)).data;
  return mapSourceConnector(res);
}

export async function deleteSourceConnector(id: string): Promise<void> {
  await kratosApi.delete(`${connectorsBase}/${encodeURIComponent(id)}`);
}

/** 手动触发一轮（在途轮 409 由后端闸，前端禁用态先行）。 */
export async function triggerSourceSync(id: string): Promise<void> {
  await kratosApi.post(`${connectorsBase}/${encodeURIComponent(id)}/sync`);
}

export async function listSourceSyncRuns(id: string, limit = 50): Promise<SourceSyncRun[]> {
  const data = asRecord(
    (await kratosApi.get(`${connectorsBase}/${encodeURIComponent(id)}/runs`, { params: { limit } })).data,
  );
  const items = Array.isArray(data.items) ? data.items : [];
  return items.map(mapSourceRun);
}

/** status=missing 即「删除待决」运营视图（ConfirmDeleted Unknown 大队在此曝光）。 */
export async function listSourceSyncItems(id: string, status?: string, limit = 200): Promise<SourceSyncItem[]> {
  const params: Record<string, unknown> = { limit };
  if (status) params.status = status;
  const data = asRecord((await kratosApi.get(`${connectorsBase}/${encodeURIComponent(id)}/items`, { params })).data);
  const items = Array.isArray(data.items) ? data.items : [];
  return items.map(mapSourceItem);
}

export async function listSourceCredentials(id: string): Promise<SourceCredentialView[]> {
  const data = asRecord((await kratosApi.get(`${connectorsBase}/${encodeURIComponent(id)}/credential`)).data);
  const items = Array.isArray(data.items) ? data.items : [];
  return items.map(mapSourceCredential);
}

/** 凭据覆盖写（④：密钥本体只进不出；secret 空串=非法，后端硬拒）。 */
export async function upsertSourceCredential(
  id: string,
  input: { credential_key: string; secret: string; status?: string },
): Promise<SourceCredentialView> {
  const res = (await kratosApi.put(`${connectorsBase}/${encodeURIComponent(id)}/credential`, input)).data;
  return mapSourceCredential(res);
}

export async function deleteSourceCredential(id: string, credentialKey: string): Promise<void> {
  await kratosApi.delete(`${connectorsBase}/${encodeURIComponent(id)}/credential`, {
    params: { credential_key: credentialKey },
  });
}
