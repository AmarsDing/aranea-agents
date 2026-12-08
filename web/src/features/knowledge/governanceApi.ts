import { kratosApi } from '../../services/axiosHandler';

export type IndexTier = 'alpha' | 'beta' | 'gamma';

export interface TierRule {
  prefix: string;
  tier: IndexTier;
}

export interface IngestConfig {
  include_dirs?: string[];
  exclude_dirs?: string[];
  exclude_patterns?: string[];
  respect_gitignore?: boolean;
  enable_data_exts?: boolean;
  enable_images?: boolean;
  default_tier?: IndexTier;
  tier_rules?: TierRule[];
  max_chunks_per_doc?: number;
}

export interface TierCounts {
  alpha: number;
  beta: number;
  gamma: number;
}

export interface IngestConfigResponse {
  collection_id: string;
  config: IngestConfig;
  tier_counts: TierCounts;
}

export interface PruneDirSummary {
  top_dir: string;
  doc_count: number;
  chunk_count: number;
}

export interface PrunePreviewResult {
  collection_id: string;
  total_docs: number;
  remove_docs: number;
  remove_chunks: number;
  keep_docs: number;
  keep_chunks: number;
  remove_by_top_dir: PruneDirSummary[];
}

export interface PruneExecuteResult {
  collection_id: string;
  deleted_docs: number;
  deleted_chunks: number;
  orphan_links_count: number;
  orphan_refs_count: number;
}

export interface LintIssueItem {
  kind: string;
  doc_id?: string;
  rel_path?: string;
  message: string;
  action?: string;
  updated_at?: string;
}

export interface CollectionLintReport {
  collection_id: string;
  sync_state: string;
  sync_error: string;
  last_sync_at: string;
  tier_counts: TierCounts;
  total_docs: number;
  indexed_docs: number;
  error_docs: number;
  pending_vision_docs: number;
  stale_docs: number;
  orphan_docs: number;
  missing_summary_alpha: number;
  pending_proposals: number;
  issues: LintIssueItem[];
  /** 图片识别后台队列（进程级，跨库共享） */
  vision_queue?: QueueInfo;
  /** 本库最近一次知识编译任务 */
  compile_job?: CompileJob;
}

export interface QueueInfo {
  pending: number;
  in_flight: number;
  done: number;
  failed: number;
}

/** 知识编译任务进度（POST/GET /v1/knowledge/collections/{id}/compile-jobs）。 */
export interface CompileJob {
  id: string;
  collection_id: string;
  target_collection_id: string;
  target_name: string;
  scope: string;
  status: 'running' | 'done' | 'cancelled' | 'failed';
  total: number;
  done: number;
  skipped: number;
  failed: number;
  current?: string;
  avg_pass_rate: number;
  repaired: number;
  started_at: string;
  updated_at: string;
  finished_at?: string;
  eta_seconds?: number;
  message?: string;
  recent_errors?: string[];
}

export interface CompileRequest {
  path_prefix?: string;
  doc_ids?: string[];
  limit?: number;
  force?: boolean;
}

export interface DocumentChunkView {
  id: string;
  chunk_index: number;
  content: string;
  char_count: number;
  has_vector: boolean;
  cited_count: number;
  chunk_role: string;
}

export interface WikiLogEntry {
  id: number;
  collection_id: string;
  action: string;
  source_ref: string;
  affected_doc_ids: string[];
  actor_type: string;
  actor_id: string;
  summary: string;
  check_pass_rate?: number;
  created_at: string;
}

export interface CollectionCatalog {
  collection_id: string;
  total_docs: number;
  markdown: string;
}

export async function getCollectionLint(collectionId: string): Promise<CollectionLintReport> {
  const res = await kratosApi.get<CollectionLintReport>(
    `/v1/knowledge/collections/${encodeURIComponent(collectionId)}/lint`,
  );
  return res.data;
}

export async function getIngestConfig(collectionId: string): Promise<IngestConfigResponse> {
  const res = await kratosApi.get<IngestConfigResponse>(
    `/v1/knowledge/collections/${encodeURIComponent(collectionId)}/ingest-config`,
  );
  return res.data;
}

export async function updateIngestConfig(collectionId: string, config: IngestConfig): Promise<void> {
  await kratosApi.put(`/v1/knowledge/collections/${encodeURIComponent(collectionId)}/ingest-config`, config);
}

export async function previewPrune(collectionId: string, config: IngestConfig): Promise<PrunePreviewResult> {
  const res = await kratosApi.post<PrunePreviewResult>(
    `/v1/knowledge/collections/${encodeURIComponent(collectionId)}/prune-preview`,
    config,
  );
  return res.data;
}

export async function executePrune(collectionId: string, config: IngestConfig): Promise<PruneExecuteResult> {
  const res = await kratosApi.post<PruneExecuteResult>(
    `/v1/knowledge/collections/${encodeURIComponent(collectionId)}/prune-execute`,
    { confirm: true, config },
  );
  return res.data;
}

export async function retryPendingVision(collectionId: string): Promise<{ reset_count: number }> {
  const res = await kratosApi.post<{ reset_count: number }>(
    `/v1/knowledge/collections/${encodeURIComponent(collectionId)}/retry-vision`,
  );
  return res.data;
}

export async function batchResolveProposals(
  collectionId: string,
  kind: string,
  decision: 'approve' | 'dismiss',
): Promise<{ resolved_count: number }> {
  const res = await kratosApi.post<{ resolved_count: number }>(
    `/v1/knowledge/collections/${encodeURIComponent(collectionId)}/proposals/batch`,
    { kind, decision },
  );
  return res.data;
}

export async function getCollectionGuide(collectionId: string): Promise<string> {
  const res = await kratosApi.get<{ guide_markdown: string }>(
    `/v1/knowledge/collections/${encodeURIComponent(collectionId)}/guide`,
  );
  return res.data.guide_markdown || '';
}

export async function updateCollectionGuide(collectionId: string, guideMarkdown: string): Promise<void> {
  await kratosApi.put(`/v1/knowledge/collections/${encodeURIComponent(collectionId)}/guide`, {
    guide_markdown: guideMarkdown,
  });
}

export async function getCollectionCatalog(collectionId: string): Promise<CollectionCatalog> {
  const res = await kratosApi.get<CollectionCatalog>(
    `/v1/knowledge/collections/${encodeURIComponent(collectionId)}/catalog`,
  );
  return res.data;
}

export async function listWikiLogs(collectionId: string): Promise<WikiLogEntry[]> {
  const res = await kratosApi.get<{ logs: WikiLogEntry[] }>(
    `/v1/knowledge/collections/${encodeURIComponent(collectionId)}/wiki-log`,
  );
  return res.data.logs || [];
}

export async function listDocumentChunks(docId: string): Promise<DocumentChunkView[]> {
  const res = await kratosApi.get<{ chunks: DocumentChunkView[] }>(
    `/v1/knowledge/documents/${encodeURIComponent(docId)}/chunks`,
  );
  return res.data.chunks || [];
}

export interface ServerHitTestCase {
  id?: string;
  collection_id: string;
  query: string;
  expected_doc_ids?: string[];
  expected_chunks?: string[];
  kind?: 'gold' | 'bad_case';
  note?: string;
  last_hit_rate?: number;
  last_run_at?: string;
  created_at?: string;
}

export async function listServerHitTestCases(collectionId: string): Promise<ServerHitTestCase[]> {
  const res = await kratosApi.get<{ cases: ServerHitTestCase[] }>(
    `/v1/knowledge/collections/${encodeURIComponent(collectionId)}/hit-test-cases`,
  );
  return res.data.cases || [];
}

export async function upsertServerHitTestCase(
  collectionId: string,
  payload: ServerHitTestCase,
): Promise<ServerHitTestCase> {
  const res = await kratosApi.post<ServerHitTestCase>(
    `/v1/knowledge/collections/${encodeURIComponent(collectionId)}/hit-test-cases`,
    payload,
  );
  return res.data;
}

export async function deleteServerHitTestCase(caseId: string): Promise<void> {
  await kratosApi.delete(`/v1/knowledge/hit-test-cases/${encodeURIComponent(caseId)}`);
}

export async function startCompileJob(collectionId: string, req: CompileRequest): Promise<CompileJob> {
  const res = await kratosApi.post<{ job: CompileJob }>(
    `/v1/knowledge/collections/${encodeURIComponent(collectionId)}/compile-jobs`,
    req,
  );
  return res.data.job;
}

export async function getCompileJob(collectionId: string): Promise<CompileJob | null> {
  const res = await kratosApi.get<{ job: CompileJob | null }>(
    `/v1/knowledge/collections/${encodeURIComponent(collectionId)}/compile-jobs/current`,
  );
  return res.data.job ?? null;
}

export async function cancelCompileJob(collectionId: string): Promise<boolean> {
  const res = await kratosApi.post<{ cancelled: boolean }>(
    `/v1/knowledge/collections/${encodeURIComponent(collectionId)}/compile-jobs/cancel`,
  );
  return !!res.data.cancelled;
}
