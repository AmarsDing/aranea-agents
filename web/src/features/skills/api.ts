import {
  createSkillService,
  createSkillIntelligenceService,
  createSkillEvolutionSuggestionService,
  kratosApi,
} from '../../services';
import axios from 'axios';
import type {
  PaginatedResponse,
  Skill,
  SkillFilesystemHealth,
  SkillFile,
  SkillFileContent,
  SkillHealthMetric,
  SkillImportApplyResult,
  SkillImportDecision,
  SkillImportJob,
  SkillInvocation,
  SkillListQuery,
  SkillRefineResult,
  SkillRunQuery,
  SkillTag,
  SkillTagInfo,
  SkillVersionDetail,
  ExperienceReportView,
  ExperienceReportListResult,
  EvolutionSuggestionView,
  SkillEvolutionView,
  EvolutionActionType,
} from './types';

// ZIP 导入走 SkillService.ImportSkillZip（POST /v1/skills/import）；轮询/apply/refine 仍用 kratosApi。
// 管理列表、启停、文件编辑、运行记录等已接 Kratos `skill/v1`。

function mapSkillTag(raw: unknown): SkillTag {
  const o = raw as Record<string, unknown>;
  return {
    name: String(o.name ?? ''),
    source: (String(o.source ?? 'user') || 'user') as SkillTag['source'],
  };
}

function mapSkill(row: unknown): Skill {
  const r = row as Record<string, unknown>;
  const s = (snake: string, camel: string) => String(r[snake] ?? r[camel] ?? '');
  const n = (snake: string, camel: string) => Number(r[snake] ?? r[camel] ?? 0);
  const b = (snake: string, camel: string) => Boolean(r[snake] ?? r[camel]);
  const rawPerms = r.permissions as Record<string, unknown> | undefined;
  const p = rawPerms ?? {};
  const pb = (snake: string, camel: string) => Boolean(p[snake] ?? p[camel] ?? false);
  const rawTags = r.tags;
  const tags: SkillTag[] = Array.isArray(rawTags) ? rawTags.map(mapSkillTag) : [];
  const cvRaw = r.current_version ?? r.currentVersion;
  const current_version =
    cvRaw && typeof cvRaw === 'object'
      ? (() => {
          const c = cvRaw as Record<string, unknown>;
          return {
            id: String(c.id ?? ''),
            version: String(c.version ?? ''),
            validation_status: String(c.validation_status ?? c.validationStatus ?? 'pass') as NonNullable<
              Skill['current_version']
            >['validation_status'],
            published_at: String(c.published_at ?? c.publishedAt ?? ''),
          };
        })()
      : null;
  const rawAvg = r.avg_duration_ms ?? r.avgDurationMs;
  const avg_duration_ms = rawAvg === undefined || rawAvg === null ? null : Number(rawAvg);
  const rawLastDur = r.last_duration_ms ?? r.lastDurationMs;
  const last_duration_ms = rawLastDur === undefined || rawLastDur === null ? null : Number(rawLastDur);
  return {
    id: s('id', 'id'),
    name: s('name', 'name'),
    slug: s('slug', 'slug'),
    description: s('description', 'description'),
    tags,
    extends_skill_id: s('extends_skill_id', 'extendsSkillId') || undefined,
    status: (s('status', 'status') || 'draft') as Skill['status'],
    enabled: b('enabled', 'enabled'),
    current_version,
    invoke_count: n('invoke_count', 'invokeCount'),
    success_count: n('success_count', 'successCount'),
    failure_count: n('failure_count', 'failureCount'),
    usage_count_7d: n('usage_count_7d', 'usageCount7d') || 0,
    avg_duration_ms,
    last_agent_id: s('last_agent_id', 'lastAgentId') || undefined,
    last_agent_display_name: s('last_agent_display_name', 'lastAgentDisplayName') || undefined,
    last_invoked_at: s('last_invoked_at', 'lastInvokedAt') || undefined,
    last_duration_ms,
    created_at: s('created_at', 'createdAt'),
    updated_at: s('updated_at', 'updatedAt'),
    permissions: {
      can_edit: pb('can_edit', 'canEdit'),
      can_delete: pb('can_delete', 'canDelete'),
      can_toggle_enabled: pb('can_toggle_enabled', 'canToggleEnabled'),
      can_duplicate: pb('can_duplicate', 'canDuplicate'),
    },
    filesystem_missing: b('filesystem_missing', 'filesystemMissing'),
    sync_origin: s('sync_origin', 'syncOrigin') || undefined,
    visibility: s('visibility', 'visibility') || '',
    default_config_json: s('default_config_json', 'defaultConfigJson') || '',
    visible_agent_count:
      (r.visible_agent_count ?? r.visibleAgentCount) == null ? null : n('visible_agent_count', 'visibleAgentCount'),
  };
}

function mapSkillFile(row: unknown): SkillFile {
  const r = row as Record<string, unknown>;
  const s = (snake: string, camel: string) => String(r[snake] ?? r[camel] ?? '');
  const n = (snake: string, camel: string) => Number(r[snake] ?? r[camel] ?? 0);
  return {
    path: s('path', 'path'),
    name: s('name', 'name'),
    language: s('language', 'language'),
    size: n('size', 'size'),
    updated_at: s('updated_at', 'updatedAt'),
  };
}

function mapSkillFileContent(row: unknown): SkillFileContent {
  const r = row as Record<string, unknown>;
  const s = (snake: string, camel: string) => String(r[snake] ?? r[camel] ?? '');
  return {
    path: s('path', 'path'),
    content: s('content', 'content'),
    language: s('language', 'language'),
  };
}

function mapSkillInvocation(row: unknown): SkillInvocation {
  const r = row as Record<string, unknown>;
  const s = (snake: string, camel: string) => String(r[snake] ?? r[camel] ?? '');
  const n = (snake: string, camel: string) => Number(r[snake] ?? r[camel] ?? 0);
  const rawPerms = r.permissions as Record<string, unknown> | undefined;
  const p = rawPerms ?? {};
  const pb = (snake: string, camel: string) => Boolean(p[snake] ?? p[camel] ?? false);
  return {
    id: s('id', 'id'),
    skill_id: s('skill_id', 'skillId'),
    skill_name: s('skill_name', 'skillName'),
    skill_version: s('skill_version', 'skillVersion'),
    agent_id: s('agent_id', 'agentId'),
    agent_display_name: s('agent_display_name', 'agentDisplayName'),
    user_id: s('user_id', 'userId') || undefined,
    session_id: s('session_id', 'sessionId') || undefined,
    status: (s('status', 'status') || 'pending') as SkillInvocation['status'],
    duration_ms: n('duration_ms', 'durationMs'),
    started_at: s('started_at', 'startedAt'),
    ended_at: s('ended_at', 'endedAt') || undefined,
    input_preview: s('input_preview', 'inputPreview') || undefined,
    input_hash: s('input_hash', 'inputHash') || undefined,
    output_preview: s('output_preview', 'outputPreview') || undefined,
    error_code: s('error_code', 'errorCode') || undefined,
    error_message: s('error_message', 'errorMessage') || undefined,
    permissions: {
      can_view_detail: pb('can_view_detail', 'canViewDetail'),
    },
    source: s('source', 'source') || undefined,
    activation_id: s('activation_id', 'activationId') || undefined,
    message_id: s('message_id', 'messageId') || undefined,
  };
}

export async function listSkills(query: SkillListQuery = {}): Promise<PaginatedResponse<Skill>> {
  const svc = createSkillService();
  let enabled: string | undefined;
  if (query.enabled === true) enabled = 'true';
  else if (query.enabled === false) enabled = 'false';
  let filesystemMissing: string | undefined;
  if (query.filesystem_missing === true) filesystemMissing = 'true';
  else if (query.filesystem_missing === false) filesystemMissing = 'false';
  const page = query.page ?? 1;
  const pageSize = query.page_size ?? 20;
  const res = await svc.ListSkills({
    search: query.search?.trim() || undefined,
    tags: query.tags?.length ? query.tags.join(',') : undefined,
    enabled,
    status: query.status?.trim() || undefined,
    filesystemMissing,
    syncOrigin: query.sync_origin?.trim() || undefined,
    sortBy: query.sort_by?.trim() || undefined,
    sortOrder: query.sort_order?.trim() || undefined,
    page,
    pageSize,
  });
  return {
    items: (res.items ?? []).map(mapSkill),
    total: Number(res.total ?? 0),
    page: Number(res.page ?? page),
    page_size: Number(res.pageSize ?? pageSize),
  };
}

export async function getSkillFilesystemHealth(): Promise<SkillFilesystemHealth> {
  const { data } = await kratosApi.get('/v1/skills/filesystem-health');
  const d = data as Record<string, unknown>;
  return {
    root_accessible: Boolean(d.root_accessible ?? d.rootAccessible ?? true),
    resolved_root: String(d.resolved_root ?? d.resolvedRoot ?? ''),
    missing_count: Number(d.missing_count ?? d.missingCount ?? 0),
    pending_filesystem_count: Number(d.pending_filesystem_count ?? d.pendingFilesystemCount ?? 0),
  };
}

function mapSkillTagInfo(raw: unknown): SkillTagInfo {
  const o = raw as Record<string, unknown>;
  return {
    name: String(o.name ?? ''),
    dimension: String(o.dimension ?? ''),
    source: String(o.source ?? 'user'),
    used_count: Number(o.used_count ?? o.usedCount ?? 0),
    created_at: String(o.created_at ?? o.createdAt ?? ''),
    updated_at: String(o.updated_at ?? o.updatedAt ?? ''),
  };
}

/** 标签字典：全量列表（含 orphan 未收录标签 + 实时使用计数）。 */
export async function listSkillTags(): Promise<SkillTagInfo[]> {
  const res = await createSkillService().ListSkillTags({});
  return (res.items ?? []).map(mapSkillTagInfo);
}

export async function createSkillTag(name: string): Promise<SkillTagInfo> {
  const row = await createSkillService().CreateSkillTag({ name });
  return mapSkillTagInfo(row);
}

/** 改名并事务重写所有 skill 引用；返回重写条数。 */
export async function renameSkillTag(oldName: string, newName: string): Promise<number> {
  const res = await createSkillService().RenameSkillTag({ oldName, newName });
  return Number(res.rewritten ?? 0);
}

/** 删除并从事务内所有 skill 引用中移除；返回重写条数。 */
export async function deleteSkillTag(name: string): Promise<number> {
  const res = await createSkillService().DeleteSkillTag({ name });
  return Number(res.rewritten ?? 0);
}

export async function toggleSkillEnabled(id: string, enabled: boolean): Promise<Skill> {
  const row = await createSkillService().ToggleSkillEnabled({ id, enabled });
  return mapSkill(row);
}

/** POST /v1/skills/{id}/publish — 草稿 → 已发布。 A-04 fix: use generated service client. */
export async function publishSkill(id: string): Promise<Skill> {
  const row = await createSkillService().PublishSkill({ id });
  return mapSkill(row);
}

export async function duplicateSkill(id: string): Promise<Skill> {
  const row = await createSkillService().DuplicateSkill({ id });
  return mapSkill(row);
}

export async function deleteSkill(id: string): Promise<void> {
  await createSkillService().DeleteSkill({ id });
}

export async function listSkillFiles(id: string): Promise<SkillFile[]> {
  const res = await createSkillService().ListSkillFiles({ id });
  return (res.items ?? []).map(mapSkillFile);
}

export async function readSkillFile(id: string, path: string): Promise<SkillFileContent> {
  const row = await createSkillService().GetSkillFile({ id, path });
  return mapSkillFileContent(row);
}

export async function updateSkillFile(id: string, path: string, content: string): Promise<SkillFileContent> {
  const row = await createSkillService().UpdateSkillFile({ id, path, content });
  return mapSkillFileContent(row);
}

export async function listSkillRuns(query: SkillRunQuery = {}): Promise<PaginatedResponse<SkillInvocation>> {
  const svc = createSkillService();
  const page = query.page ?? 1;
  const pageSize = query.page_size ?? 20;
  const res = await svc.ListSkillRuns({
    skillId: query.skill_id?.trim() || undefined,
    agentId: query.agent_id?.trim() || undefined,
    sessionId: query.session_id?.trim() || undefined,
    status: query.status?.trim() || undefined,
    from: query.from?.trim() || undefined,
    to: query.to?.trim() || undefined,
    page,
    pageSize,
  });
  return {
    items: (res.items ?? []).map(mapSkillInvocation),
    total: Number(res.total ?? 0),
    page: Number(res.page ?? page),
    page_size: Number(res.pageSize ?? pageSize),
  };
}

function fileToBase64Payload(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => {
      const s = reader.result as string;
      const i = s.indexOf(',');
      resolve(i >= 0 ? s.slice(i + 1) : s);
    };
    reader.onerror = () => reject(reader.error);
    reader.readAsDataURL(file);
  });
}

export async function uploadSkillZip(file: File): Promise<{ job_id: string }> {
  const zipB64 = await fileToBase64Payload(file);
  const res = await createSkillService().ImportSkillZip({
    file: zipB64,
    filename: file.name,
  });
  const r = res as Record<string, unknown>;
  return { job_id: String(r.job_id ?? r.jobId ?? '') };
}

function mapSkillImportIssue(raw: unknown): { type: string; message: string } {
  const o = (raw ?? {}) as Record<string, unknown>;
  return {
    type: String(o.type ?? ''),
    message: String(o.message ?? ''),
  };
}

function mapSkillImportCandidate(raw: unknown): SkillImportJob['candidates'][number] {
  const r = (raw ?? {}) as Record<string, unknown>;
  const s = (snake: string, camel: string) => String(r[snake] ?? r[camel] ?? '');
  const rawWarnings = r.warnings;
  const rawBlocks = r.blocks;
  return {
    candidate_id: s('candidate_id', 'candidateId'),
    name: s('name', 'name'),
    slug: s('slug', 'slug'),
    description: s('description', 'description'),
    body_preview: s('body_preview', 'bodyPreview'),
    target_dir: s('target_dir', 'targetDir'),
    validation_status: s('validation_status', 'validationStatus'),
    status_icon: s('status_icon', 'statusIcon'),
    warnings: Array.isArray(rawWarnings) ? rawWarnings.map(mapSkillImportIssue) : [],
    blocks: Array.isArray(rawBlocks) ? rawBlocks.map(mapSkillImportIssue) : [],
  };
}

function mapSkillConflictGroup(raw: unknown): SkillImportJob['conflict_groups'][number] {
  const r = (raw ?? {}) as Record<string, unknown>;
  const s = (snake: string, camel: string) => String(r[snake] ?? r[camel] ?? '');
  const n = (snake: string, camel: string) => Number(r[snake] ?? r[camel] ?? 0);
  const b = (snake: string, camel: string) => Boolean(r[snake] ?? r[camel]);
  const mRaw = (r.metrics ?? {}) as Record<string, unknown>;
  const mn = (snake: string, camel: string) => Number(mRaw[snake] ?? mRaw[camel] ?? 0);
  const ms = (snake: string, camel: string) => String(mRaw[snake] ?? mRaw[camel] ?? '');
  const rawEvidence = r.evidence;
  const rawCandidateIds = r.candidate_ids ?? r.candidateIds;
  const rawExisting = r.existing_skills ?? r.existingSkills;
  return {
    group_id: s('group_id', 'groupId'),
    highest_similarity_score: n('highest_similarity_score', 'highestSimilarityScore'),
    metrics: {
      similarity_score: mn('similarity_score', 'similarityScore'),
      name_similarity: mn('name_similarity', 'nameSimilarity'),
      description_similarity: mn('description_similarity', 'descriptionSimilarity'),
      body_similarity: mn('body_similarity', 'bodySimilarity'),
      trigger_similarity: mn('trigger_similarity', 'triggerSimilarity'),
      tool_similarity: mn('tool_similarity', 'toolSimilarity'),
      conflict_risk: ms('conflict_risk', 'conflictRisk'),
      recommendation: ms('recommendation', 'recommendation'),
      confidence: mn('confidence', 'confidence'),
    },
    reason: s('reason', 'reason'),
    evidence: Array.isArray(rawEvidence) ? rawEvidence.map(String) : [],
    candidate_ids: Array.isArray(rawCandidateIds) ? rawCandidateIds.map(String) : [],
    existing_skills: Array.isArray(rawExisting)
      ? rawExisting.map((item) => {
          const e = (item ?? {}) as Record<string, unknown>;
          return {
            id: String(e.id ?? ''),
            name: String(e.name ?? ''),
            slug: String(e.slug ?? ''),
            description: String(e.description ?? ''),
            version: String(e.version ?? ''),
            body_preview: String(e.body_preview ?? e.bodyPreview ?? ''),
          };
        })
      : [],
    can_refine: b('can_refine', 'canRefine'),
  };
}

function mapSkillImportJob(raw: unknown): SkillImportJob {
  const r = (raw ?? {}) as Record<string, unknown>;
  const s = (snake: string, camel: string) => String(r[snake] ?? r[camel] ?? '');
  const rawCandidates = r.candidates;
  const rawConflictGroups = r.conflict_groups ?? r.conflictGroups;
  return {
    job_id: s('job_id', 'jobId'),
    status: s('status', 'status'),
    validation_status: s('validation_status', 'validationStatus'),
    storage_root: s('storage_root', 'storageRoot'),
    candidates: Array.isArray(rawCandidates) ? rawCandidates.map(mapSkillImportCandidate) : [],
    conflict_groups: Array.isArray(rawConflictGroups) ? rawConflictGroups.map(mapSkillConflictGroup) : [],
    message: s('message', 'message') || undefined,
  };
}

function mapSkillRefineResult(raw: unknown): SkillRefineResult {
  const r = (raw ?? {}) as Record<string, unknown>;
  const s = (snake: string, camel: string) => String(r[snake] ?? r[camel] ?? '');
  const rawTags = r.merged_tags ?? r.mergedTags;
  const rawCandIds = r.source_candidate_ids ?? r.sourceCandidateIds;
  const rawExistIds = r.source_existing_skill_ids ?? r.sourceExistingSkillIds;
  return {
    merged_name: s('merged_name', 'mergedName'),
    merged_description: s('merged_description', 'mergedDescription'),
    merged_body: s('merged_body', 'mergedBody'),
    merged_tags: Array.isArray(rawTags) ? rawTags.map(mapSkillTag) : [],
    source_candidate_ids: Array.isArray(rawCandIds) ? rawCandIds.map(String) : [],
    source_existing_skill_ids: Array.isArray(rawExistIds) ? rawExistIds.map(String) : [],
  };
}

function mapSkillImportApplyResult(raw: unknown): SkillImportApplyResult {
  const r = (raw ?? {}) as Record<string, unknown>;
  const rawCreated = r.created_skill_ids ?? r.createdSkillIds;
  const rawSkipped = r.skipped_candidate_ids ?? r.skippedCandidateIds;
  return {
    created_skill_ids: Array.isArray(rawCreated) ? rawCreated.map(String) : [],
    skipped_candidate_ids: Array.isArray(rawSkipped) ? rawSkipped.map(String) : [],
    message: String(r.message ?? ''),
  };
}

export async function getSkillImportJob(jobId: string): Promise<SkillImportJob> {
  const { data } = await kratosApi.get(`/v1/skills/import/${encodeURIComponent(jobId)}`);
  return mapSkillImportJob(data);
}

export async function refineSkillConflictGroup(
  jobId: string,
  groupId: string,
  payload: { provider?: string; model?: string; instructions?: string },
): Promise<SkillRefineResult> {
  const { data } = await kratosApi.post(
    `/v1/skills/import/${encodeURIComponent(jobId)}/conflict-groups/${encodeURIComponent(groupId)}/refine`,
    payload,
  );
  return mapSkillRefineResult(data);
}

export async function applySkillImport(
  jobId: string,
  decisions: SkillImportDecision[],
): Promise<SkillImportApplyResult> {
  const { data } = await kratosApi.post(`/v1/skills/import/${encodeURIComponent(jobId)}/apply`, { decisions });
  return mapSkillImportApplyResult(data);
}

export async function getSkill(id: string): Promise<{ skill: Skill; bodyMarkdown: string }> {
  const res = await createSkillService().GetSkill({ id });
  const r = res as Record<string, unknown>;
  const rawSkill = r.skill as Record<string, unknown> | undefined;
  const skill = rawSkill ? mapSkill(rawSkill) : null!;
  const bodyMarkdown = String(r.bodyMarkdown ?? r.body_markdown ?? '');
  return { skill, bodyMarkdown };
}

export async function getSkillHealth(skillId: string): Promise<SkillHealthMetric> {
  const row = await createSkillService().GetSkillHealth({ skillId });
  const r = row as Record<string, unknown>;
  const n = (snake: string, camel: string) => Number(r[snake] ?? r[camel] ?? 0);
  const rawDaily = r.daily_metrics ?? r.dailyMetrics;
  const dailyMetrics: SkillHealthMetric['daily_metrics'] = Array.isArray(rawDaily)
    ? rawDaily.map((d: unknown) => {
        const dm = d as Record<string, unknown>;
        return {
          date: String(dm.date ?? ''),
          invocations: Number(dm.invocations ?? 0),
          successes: Number(dm.successes ?? 0),
          avg_duration_ms: Number(dm.avg_duration_ms ?? dm.avgDurationMs ?? 0),
          routed_count: Number(dm.routed_count ?? dm.routedCount ?? 0),
          loaded_count: Number(dm.loaded_count ?? dm.loadedCount ?? 0),
        };
      })
    : [];
  return {
    skill_id: String(r.skill_id ?? r.skillId ?? ''),
    total_invocations_7d: n('total_invocations_7d', 'totalInvocations7d'),
    success_count_7d: n('success_count_7d', 'successCount7d'),
    success_rate_7d: n('success_rate_7d', 'successRate7d'),
    p95_duration_ms_7d: n('p95_duration_ms_7d', 'p95DurationMs7d'),
    total_invocations_30d: n('total_invocations_30d', 'totalInvocations30d'),
    success_count_30d: n('success_count_30d', 'successCount30d'),
    success_rate_30d: n('success_rate_30d', 'successRate30d'),
    p95_duration_ms_30d: n('p95_duration_ms_30d', 'p95DurationMs30d'),
    route_hit_rate_7d: n('route_hit_rate_7d', 'routeHitRate7d'),
    route_hit_rate_30d: n('route_hit_rate_30d', 'routeHitRate30d'),
    routed_count_7d: n('routed_count_7d', 'routedCount7d'),
    loaded_count_7d: n('loaded_count_7d', 'loadedCount7d'),
    routed_count_30d: n('routed_count_30d', 'routedCount30d'),
    loaded_count_30d: n('loaded_count_30d', 'loadedCount30d'),
    daily_metrics: dailyMetrics,
  };
}

// ── Experience Report (Skill Intelligence) ──────────────────────

function mapExperienceReport(raw: unknown): ExperienceReportView {
  const r = raw as Record<string, unknown>;
  const s = (snake: string, camel: string) => String(r[snake] ?? r[camel] ?? '');
  const n = (snake: string, camel: string) => Number(r[snake] ?? r[camel] ?? 0);
  const b = (snake: string, camel: string) => Boolean(r[snake] ?? r[camel]);
  const rawTags = r.failure_tags ?? r.failureTags;
  const failureTags: string[] = Array.isArray(rawTags) ? rawTags.map(String) : [];
  const rawSnapshot = r.selection_snapshot ?? r.selectionSnapshot;
  const selectionSnapshot: Record<string, unknown> =
    rawSnapshot && typeof rawSnapshot === 'object' && !Array.isArray(rawSnapshot)
      ? (rawSnapshot as Record<string, unknown>)
      : {};
  return {
    id: s('id', 'id'),
    tenantId: s('tenant_id', 'tenantId'),
    sessionId: s('session_id', 'sessionId'),
    invocationId: s('invocation_id', 'invocationId'),
    skillId: s('skill_id', 'skillId'),
    skillName: s('skill_name', 'skillName'),
    isSuccess: b('is_success', 'isSuccess'),
    score: n('score', 'score'),
    failureTags,
    flowSummary: s('flow_summary', 'flowSummary'),
    rootCauseAnalysis: s('root_cause_analysis', 'rootCauseAnalysis'),
    suggestedFix: s('suggested_fix', 'suggestedFix'),
    optimizationAdvice: s('optimization_advice', 'optimizationAdvice'),
    selectionSnapshot,
    generatedSuggestionId: s('generated_suggestion_id', 'generatedSuggestionId'),
    createdAt: s('created_at', 'createdAt'),
  };
}

function mapFailureTagCount(raw: unknown): { tag: string; count: number } {
  const r = raw as Record<string, unknown>;
  return {
    tag: String(r.tag ?? ''),
    count: Number(r.count ?? 0),
  };
}

export async function listExperienceReports(params: {
  skillId?: string;
  startTime?: string;
  endTime?: string;
  page?: number;
  pageSize?: number;
}): Promise<ExperienceReportListResult> {
  const svc = createSkillIntelligenceService();
  const res = await svc.ListExperienceReports({
    skillId: params.skillId || undefined,
    startTime: params.startTime || undefined,
    endTime: params.endTime || undefined,
    page: params.page,
    pageSize: params.pageSize,
  });
  return {
    items: (res.items ?? []).map(mapExperienceReport),
    total: Number(res.total ?? 0),
    page: Number(res.page ?? params.page ?? 1),
    page_size: Number(res.pageSize ?? params.pageSize ?? 20),
    failureTagCounts: (res.failureTagCounts ?? []).map(mapFailureTagCount),
    rootCauseReports: (res.rootCauseReports ?? []).map(mapExperienceReport),
    successCount: Number(res.successCount ?? 0),
    failureCount: Number(res.failureCount ?? 0),
    avgScore: Number(res.avgScore ?? 0),
  };
}

// ── Evolution Suggestion ────────────────────────────────────────

function mapEvolutionSuggestion(raw: unknown): EvolutionSuggestionView {
  const r = raw as Record<string, unknown>;
  const s = (snake: string, camel: string) => String(r[snake] ?? r[camel] ?? '');
  const rawReportIds = r.source_report_ids ?? r.sourceReportIds;
  const sourceReportIds: string[] = Array.isArray(rawReportIds) ? rawReportIds.map(String) : [];
  const toStruct = (snake: string, camel: string): Record<string, unknown> => {
    const v = r[snake] ?? r[camel];
    return v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : {};
  };
  // Proto bool defaults to false; use lifecycleStatus to distinguish
  // "not yet validated" from "validation failed".
  const lifecycleStatus = String(r['lifecycle_status'] ?? r['lifecycleStatus'] ?? '');
  const rawSandboxPassed = r['sandbox_passed'] ?? r['sandboxPassed'];
  const sandboxPassed: boolean | null = (() => {
    if (rawSandboxPassed === true) return true;
    if (
      rawSandboxPassed === false &&
      (lifecycleStatus === 'validating' || lifecycleStatus === 'ready' || lifecycleStatus === 'applied')
    )
      return false;
    return null; // not yet validated
  })();
  return {
    id: s('id', 'id'),
    skillId: s('skill_id', 'skillId'),
    type: s('type', 'type'),
    status: s('status', 'status'),
    triggerReason: s('trigger_reason', 'triggerReason'),
    sourceReportIds,
    draftSkillBody: s('draft_skill_body', 'draftSkillBody'),
    sandboxPassed,
    sandboxResult: toStruct('sandbox_result', 'sandboxResult'),
    preVerifyResult: toStruct('pre_verify_result', 'preVerifyResult'),
    parentVersionId: s('parent_version_id', 'parentVersionId'),
    draftVersionId: s('draft_version_id', 'draftVersionId'),
    evolutionReason: s('evolution_reason', 'evolutionReason'),
    lifecycleStatus,
    approvedBy: s('approved_by', 'approvedBy'),
    rejectedBy: s('rejected_by', 'rejectedBy'),
    rejectionReason: s('rejection_reason', 'rejectionReason'),
    resolvedAt: s('resolved_at', 'resolvedAt'),
    createdAt: s('created_at', 'createdAt'),
  };
}

export async function triggerCuratorFlow(skillId: string): Promise<EvolutionSuggestionView | null> {
  const svc = createSkillEvolutionSuggestionService();
  const res = await svc.TriggerCuratorFlow({ skillId });
  if (res.suggestion) {
    return mapEvolutionSuggestion(res.suggestion);
  }
  return null;
}

// ── A-02 fix: add missing Skill RPC wrappers ──────────────────────

function toSkillTags(tags?: string[]): SkillTag[] | undefined {
  if (!tags || tags.length === 0) return undefined;
  return tags.map((name) => ({ name, source: 'user' }));
}

export async function createSkill(payload: {
  name: string;
  description?: string;
  slug?: string;
  tags?: string[];
  bodyMarkdown?: string;
}): Promise<Skill> {
  const row = await createSkillService().CreateSkill({
    name: payload.name,
    description: payload.description || undefined,
    slug: payload.slug || undefined,
    bodyMarkdown: payload.bodyMarkdown || undefined,
    tags: toSkillTags(payload.tags),
  });
  return mapSkill(row);
}

export async function updateSkill(
  id: string,
  payload: { name?: string; description?: string; tags?: string[]; bodyMarkdown?: string },
): Promise<Skill> {
  const replaceTags = payload.tags !== undefined;
  const row = await createSkillService().UpdateSkill({
    id,
    name: payload.name !== undefined ? payload.name : undefined,
    description: payload.description !== undefined ? payload.description : undefined,
    bodyMarkdown: payload.bodyMarkdown !== undefined ? payload.bodyMarkdown : undefined,
    replaceTags,
    tags: replaceTags ? toSkillTags(payload.tags) : undefined,
  });
  return mapSkill(row);
}

export async function getSkillVersions(
  id: string,
  page = 1,
  pageSize = 20,
): Promise<PaginatedResponse<SkillVersionDetail>> {
  const res = await createSkillService().GetSkillVersions({ skillId: id, page, pageSize });
  const r = res as Record<string, unknown>;
  const rawItems = (r.items ?? []) as Record<string, unknown>[];
  const items: SkillVersionDetail[] = rawItems.map((row) => {
    const s = (a: string, b: string) => String(row[a] ?? row[b] ?? '');
    return {
      id: s('id', 'id'),
      skill_id: s('skill_id', 'skillId'),
      version: s('version', 'version'),
      status: s('status', 'status'),
      content_markdown: s('content_markdown', 'contentMarkdown'),
      validation_status: s('validation_status', 'validationStatus'),
      published_at: s('published_at', 'publishedAt'),
      created_at: s('created_at', 'createdAt'),
      file_manifest_json: s('file_manifest_json', 'fileManifestJson') || undefined,
    };
  });
  return {
    items,
    total: Number(r.total ?? 0),
    page: Number(r.page ?? page),
    page_size: Number(r.pageSize ?? pageSize),
  };
}

export async function rollbackSkillVersion(id: string, versionId: string): Promise<Skill> {
  const row = await createSkillService().RollbackSkillVersion({ skillId: id, versionId });
  return mapSkill(row);
}

// ── Unified Evolution API ──

/** Check if an error is a 404 NOT_FOUND from Kratos (gRPC code 5 or HTTP 404). */
function isNotFoundError(err: unknown): boolean {
  if (axios.isAxiosError(err)) {
    return err.response?.status === 404;
  }
  if (err && typeof err === 'object') {
    const e = err as Record<string, unknown>;
    // Kratos gRPC-gateway error: code 5 = NOT_FOUND
    if (e.code === 5 || e.code === '5') return true;
    if (typeof e.message === 'string' && e.message.includes('NOT_FOUND')) return true;
  }
  return false;
}

export async function listUnifiedEvolutionSuggestions(params: {
  targetType?: string;
  targetId?: string;
  status?: string;
  page?: number;
  pageSize?: number;
}): Promise<{ items: SkillEvolutionView[]; total: number; skillTotal: number; agentTotal: number }> {
  const items: SkillEvolutionView[] = [];

  // Require a concrete targetType so page/total map to a single backend.
  // Callers that omit targetType default to skill-level suggestions.
  const targetType = params.targetType === 'agent' ? 'agent' : 'skill';

  // ADR-3: skill/agent 两个维度统一走 SkillEvolutionSuggestionService
  // （agent 维度即原 SkillProposal 列表，旧 SkillEvolutionService 已退役）。
  const client = createSkillEvolutionSuggestionService();
  let res;
  try {
    res = await client.ListSkillEvolutionSuggestions({
      // 生成类型将 skillId 作为必备键（可选值）：显式传 target_type/target_id
      // 时以二者为准，skillId 置 undefined（ADR-3 兼容字段，runtime 不传）。
      skillId: undefined,
      targetType,
      targetId: params.targetId || undefined,
      status: params.status || undefined,
      page: params.page,
      pageSize: params.pageSize,
    });
  } catch (err) {
    // targetId 无匹配时后端返回 NOT_FOUND：视为空结果而非系统错误，
    // 让列表页走"没有匹配的进化建议"空状态。
    if (isNotFoundError(err)) return { items, total: 0, skillTotal: 0, agentTotal: 0 };
    throw err;
  }
  for (const item of res.items || []) {
    items.push(mapProtoEvolutionSuggestionToView(item));
  }
  const total = Number(res.total || 0);
  return targetType === 'skill'
    ? { items, total, skillTotal: total, agentTotal: 0 }
    : { items, total, skillTotal: 0, agentTotal: total };
}

export async function approveUnifiedEvolutionSuggestion(id: string, approvedBy: string): Promise<void> {
  // ADR-3: 统一服务按 id 分发 skill/agent 两个维度的 IDOR 校验与状态迁移；
  // agent create_skill 建议批准后由后端异步自动注册，无需单独 register 步骤。
  const client = createSkillEvolutionSuggestionService();
  await client.ApproveSkillEvolutionSuggestion({ id, approvedBy });
}

export async function rejectUnifiedEvolutionSuggestion(id: string, rejectedBy: string, reason: string): Promise<void> {
  const client = createSkillEvolutionSuggestionService();
  await client.RejectSkillEvolutionSuggestion({ id, rejectedBy, rejectionReason: reason });
}

// ── Proto-to-View mapping helpers ──

function mapProtoEvolutionSuggestionToView(item: Record<string, unknown>): SkillEvolutionView {
  const s = (snake: string, camel: string) => String(item[snake] ?? item[camel] ?? '');
  // ADR-3: msg 携带 target_type/target_id/draft_name；空 target_type 视为
  // "skill"（历史行兼容，与后端 normalizeEvolutionTargetType 对齐）。
  const targetType = (s('target_type', 'targetType') || 'skill') as SkillEvolutionView['targetType'];
  const isAgent = targetType === 'agent';
  const status = (s('status', 'status') || 'pending') as SkillEvolutionView['status'];
  const rawLifecycle = (s('lifecycle_status', 'lifecycleStatus') || 'draft') as SkillEvolutionView['lifecycleStatus'];
  // agent 行的生命周期在审批/自动注册时只迁移 status（CAS 不动 lifecycle），
  // 视图层按 status 推导展示态，与旧 SkillProposal 映射的显示语义一致。
  const lifecycleStatus: SkillEvolutionView['lifecycleStatus'] = isAgent
    ? status === 'applied'
      ? 'applied'
      : status === 'approved'
        ? 'ready'
        : 'draft'
    : rawLifecycle;
  // Proto bool defaults to false; use lifecycleStatus to distinguish
  // "not yet validated" from "validation failed" (same semantics as mapEvolutionSuggestion).
  const rawSandboxPassed = item['sandbox_passed'] ?? item['sandboxPassed'];
  const sandboxPassed: boolean | null = (() => {
    if (isAgent) return null; // agent 级建议无沙箱字段；置 null 让 UI 显示 "—"
    if (rawSandboxPassed === true) return true;
    if (rawSandboxPassed === false && (lifecycleStatus === 'validating' || lifecycleStatus === 'ready')) return false;
    return null; // not yet validated
  })();
  const rawSandboxResult = item['sandbox_result'] ?? item['sandboxResult'];
  const sandboxResult: Record<string, unknown> | null =
    rawSandboxResult && typeof rawSandboxResult === 'object' && !Array.isArray(rawSandboxResult)
      ? (rawSandboxResult as Record<string, unknown>)
      : null;
  const rawMetadata = item['metadata'] ?? item['Metadata'];
  const metadata: Record<string, unknown> | null =
    rawMetadata && typeof rawMetadata === 'object' && !Array.isArray(rawMetadata)
      ? (rawMetadata as Record<string, unknown>)
      : null;
  return {
    id: s('id', 'id'),
    targetType,
    targetId: s('target_id', 'targetId') || s('skill_id', 'skillId'),
    targetName: isAgent ? s('target_id', 'targetId') : '', // TODO: backend msg lacks skill_name/agent_name; frontend should resolve via list lookup
    actionType: isAgent ? 'create_skill' : mapSuggestionTypeToAction(s('type', 'type')),
    triggerSource: isAgent ? 'pattern' : 'health',
    triggerReason: s('trigger_reason', 'triggerReason'),
    status,
    priority: s('type', 'type') === 'fix_failure' ? 2 : 1,
    draftBody: s('draft_skill_body', 'draftSkillBody'),
    draftName: s('draft_name', 'draftName'),
    mergeTargetId: '',
    lifecycleStatus,
    sandboxPassed,
    sandboxResult: isAgent ? null : sandboxResult,
    metadata,
    createdAt: s('created_at', 'createdAt'),
    approvedBy: s('approved_by', 'approvedBy'),
    appliedAt: null,
  };
}

function mapSuggestionTypeToAction(suggestionType: string): EvolutionActionType {
  switch (suggestionType) {
    case 'fix_failure':
      return 'improve_skill';
    case 'boost_efficiency':
      return 'improve_skill';
    case 'merge_duplicate':
      return 'merge_skill';
    default:
      return 'improve_skill';
  }
}
