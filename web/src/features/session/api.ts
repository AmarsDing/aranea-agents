import { createSessionService, createSessionV2Service } from '../../services/index';
import { requestHandler } from '../../services/axiosHandler';
import type {
  ChatMessageRow,
  Session as KratosSession,
  SessionTimeline as KratosSessionTimeline,
  SessionTimelineItem as KratosTimelineItem,
  SessionTimelineSummary as KratosTimelineSummary,
  SessionTreeNode as KratosSessionTreeNode,
  SessionTurn as KratosSessionTurn,
  TaskSituationV2,
} from '../../services/kratos/session/v1/index';
import { asRecord, pickStr } from '../../shared/wireJson';
import type {
  BatchOperationResult,
  BatchPreviewResult,
  CompressStatus,
  Session,
  SessionBatchScope,
  SessionListResult,
  SessionParticipant,
  SessionRunRecord,
  TaskSituationItem,
  TaskSituationPage,
  TaskSituationQuery,
} from './types';
import type {
  SessionSearchQuery,
  SessionStatus,
  SessionStatusReason,
  SessionTimeline,
  SessionTimelineItem,
  SessionTimelineSummary,
  SessionTreeNode,
  SessionTurn,
  CompactSessionResult,
  MessageSearchResult,
  SessionSummaryItem,
} from './types';
import type { Message } from '../../domain/types';
import { parseMessageOptions } from '../chat/parseMessageOptions';

export type {
  Session,
  SessionSearchQuery,
  SessionListResult,
  TaskSituationItem,
  TaskSituationPage,
  TaskSituationQuery,
  SessionTimelineItem,
  SessionTimelineSummary,
  SessionTimeline,
  SessionTurn,
  SessionRunRecord,
  SessionParticipant,
  SessionBatchScope,
  BatchPreviewResult,
  BatchOperationResult,
  CompactSessionResult,
  CompressStatus,
  MessageSearchResult,
  SessionTreeNode,
} from './types';

const sessionApi = createSessionService();
const sessionV2Api = createSessionV2Service();

function kratosSessionToLegacy(s: KratosSession): Session {
  const r = asRecord(s as unknown);
  const title = pickStr(r, 'title', 'title') || (s.title ?? '');
  return {
    id: pickStr(r, 'id', 'id') || s.id || '',
    owner_type: pickStr(r, 'owner_type', 'ownerType') || s.ownerType || '',
    agent_id: pickStr(r, 'agent_id', 'agentId') || s.agentId || '',
    team_id: pickStr(r, 'team_id', 'teamId') || s.teamId || '',
    title,
    summary: pickStr(r, 'summary', 'summary') || s.summary || '',
    context_used_ratio: s.contextUsedRatio ?? 0,
    max_context_used_ratio: s.maxContextUsedRatio ?? 0,
    context_status: s.contextStatus ?? '',
    dialog_mode: s.dialogMode ?? '',
    provider: s.defaultProvider ?? '',
    model: s.defaultModel ?? '',
    status: (s.status ?? 'idle') as SessionStatus,
    status_reason: (s.statusReason ?? '') as SessionStatusReason,
    status_changed_at: s.statusChangedAt ?? '',
    message_count: s.messageCount ?? 0,
    run_count: s.runCount ?? 0,
    model_call_count: s.modelCallCount ?? 0,
    tool_call_count: s.toolCallCount ?? 0,
    skill_call_count: s.skillCallCount ?? 0,
    mcp_call_count: s.mcpCallCount ?? 0,
    input_tokens: s.inputTokens ?? 0,
    output_tokens: s.outputTokens ?? 0,
    total_tokens: s.totalTokens ?? 0,
    total_cost_micro_usd: Number(s.totalCostMicroUsd ?? 0),
    last_message_at: s.lastMessageAt ?? '',
    created_at: s.createdAt ?? '',
    updated_at: s.updatedAt ?? '',
    archived_at: s.archivedAt ?? '',
    deleted_at: s.deletedAt ?? '',
    pinned_at: s.pinnedAt ?? '',
    metadata_json: s.metadataJson ?? '',
    context_used_tokens: s.contextUsedTokens,
    last_context_window_tokens: s.lastContextWindowTokens,
    parent_session_id: s.parentSessionId ?? '',
    root_session_id: s.rootSessionId ?? '',
    agent_depth: s.agentDepth ?? 0,
    fork_from_turn_id: s.forkFromTurnId ?? '',
    session_type: s.sessionType ?? '',
    member_agent_key: s.memberAgentKey ?? '',
    member_role: s.memberRole ?? '',
    execution_stage: s.executionStage ?? '',
    completed_steps: s.completedSteps ?? 0,
    total_steps: s.totalSteps ?? 0,
    progress_pct: s.progressPct ?? 0,
  };
}

function kratosTimelineSummaryToLegacy(sum?: KratosTimelineSummary): SessionTimelineSummary {
  return {
    total: sum?.total ?? 0,
    message_count: sum?.messageCount ?? 0,
    tool_count: sum?.toolCount ?? 0,
    skill_count: sum?.skillCount ?? 0,
    mcp_count: sum?.mcpCount ?? 0,
  };
}

function kratosTimelineItemToLegacy(it: KratosTimelineItem): SessionTimelineItem {
  return {
    id: it.id ?? '',
    kind: (it.kind ?? 'message') as SessionTimelineItem['kind'],
    side: (it.side ?? 'left') as SessionTimelineItem['side'],
    title: it.title ?? '',
    title_key: it.titleKey ?? '',
    subtitle: it.subtitle ?? '',
    actor_id: it.actorId ?? '',
    actor_name: it.actorName ?? '',
    status: it.status ?? '',
    occurred_at: it.occurredAt ?? '',
    duration_ms: it.durationMs ?? 0,
    content_markdown: it.contentMarkdown ?? '',
    preview: it.preview ?? '',
    detail_json: it.detailJson ?? '',
    tags: it.tags ?? [],
  };
}

function kratosSessionTimelineToLegacy(data: KratosSessionTimeline): SessionTimeline {
  const items = (data.items ?? []).map(kratosTimelineItemToLegacy);
  return {
    session_id: data.sessionId ?? '',
    items,
    summary: kratosTimelineSummaryToLegacy(data.summary),
  };
}

export async function listSessions(agentID: string, limit = 200, offset?: number): Promise<Session[]> {
  // root_only：聊天侧边栏只列根会话；团队成员会话通过团队/编排面板查看，
  // 不以独立条目混入侧边栏。
  const data = await searchSessions({ agent_id: agentID, root_only: true, limit, offset });
  return data.items;
}

export async function listTeamSessions(teamID: string, limit = 200, offset?: number): Promise<Session[]> {
  const data = await searchSessions({ team_id: teamID, limit, offset });
  return data.items;
}

export async function searchSessions(query: SessionSearchQuery = {}): Promise<SessionListResult> {
  const data = await sessionApi.SearchSessions({
    ownerType: query.owner_type,
    agentId: query.agent_id,
    teamId: query.team_id,
    status: query.status,
    contextStatus: query.context_status,
    keyword: query.keyword,
    limit: query.limit,
    offset: query.offset,
    page: query.page,
    pageSize: query.page_size,
    userId: undefined,
    sortBy: undefined,
    sortOrder: undefined,
    rootOnly: query.root_only,
  });
  const items = (data.items ?? []).map(kratosSessionToLegacy);
  return {
    items,
    total: data.total ?? items.length,
    limit: data.limit ?? query.limit ?? query.page_size ?? items.length,
    offset: data.offset ?? query.offset ?? 0,
  };
}

function taskSituationToLegacy(row: TaskSituationV2): TaskSituationItem {
  return {
    task_id: row.taskId ?? '',
    session_id: row.sessionId ?? '',
    status: row.status ?? '',
    current_turn_id: row.currentTurnId,
    title: row.title,
    current_step_id: row.currentStepId,
    current_step_summary: row.currentStepSummary,
    executor_summary: row.executorSummary,
    waiting_since: row.waitingSince,
    failed_step_id: row.failedStepId,
    intervention_type: row.interventionType,
    artifact_count: row.artifactCount,
    retry_available: row.retryAvailable,
    takeover_available: row.takeoverAvailable,
    updated_at: row.updatedAt,
  };
}

export async function listTaskSituations(query: TaskSituationQuery = {}): Promise<TaskSituationPage> {
  const data = await sessionV2Api.ListTaskSituations({
    sessionId: query.session_id,
    status: query.status,
    keyword: query.keyword,
    limit: query.limit,
    offset: query.offset,
    sortBy: query.sort_by ?? 'updated_at',
    sortOrder: query.sort_order ?? 'desc',
  });
  const items = (data.items ?? []).map(taskSituationToLegacy);
  return {
    items,
    total: data.total ?? items.length,
    limit: data.limit ?? query.limit ?? 20,
    offset: data.offset ?? query.offset ?? 0,
  };
}

export async function getSession(id: string): Promise<Session> {
  const data = await sessionApi.GetSession({ id });
  return kratosSessionToLegacy(data);
}

/**
 * ListChildSessions returns direct child sessions of a parent session.
 * Used to build the session tree sidebar (Phase 3-6).
 * Backend: GET /v1/sessions/{parent_session_id}/children
 */
export async function listChildSessions(parentSessionId: string): Promise<Session[]> {
  const data = await sessionApi.ListChildSessions({ parentSessionId });
  return (data.sessions ?? []).map(kratosSessionToLegacy);
}

/**
 * GetSessionTree returns the complete recursive session tree rooted at a spirit
 * session (Phase B-1). Used by SessionTreeSidebar to render the full session
 * hierarchy in one query.
 * Backend: GET /v1/sessions/{spirit_session_id}/tree
 */
export async function getSessionTree(spiritSessionId: string): Promise<SessionTreeNode> {
  const data = await sessionApi.GetSessionTree({ spiritSessionId });
  return mapProtoTreeNode(data.root);
}

function mapProtoTreeNode(node: KratosSessionTreeNode | undefined | null): SessionTreeNode {
  if (!node || !node.session) {
    return { session: kratosSessionToLegacy({} as KratosSession), children: [] };
  }
  const children = (node.children ?? []).map((c) => mapProtoTreeNode(c));
  return {
    session: kratosSessionToLegacy(node.session),
    children,
  };
}

export async function getSessionTimeline(
  id: string,
  params?: { limit?: number; offset?: number; kind_filter?: string; sort_order?: string },
): Promise<SessionTimeline> {
  const data = await sessionApi.GetSessionTimeline({
    id,
    limit: params?.limit,
    offset: params?.offset,
    kindFilter: params?.kind_filter,
    sortOrder: params?.sort_order,
  });
  return kratosSessionTimelineToLegacy(data);
}

export async function exportSession(
  id: string,
  format: 'markdown' | 'json',
): Promise<{ content: string; filename: string; content_type: string }> {
  const data = await sessionApi.ExportSession({ id, format });
  return {
    content: data.content ?? '',
    filename: data.filename ?? `session.${format === 'json' ? 'json' : 'md'}`,
    content_type: data.contentType ?? (format === 'json' ? 'application/json' : 'text/markdown'),
  };
}

export async function listSessionRuns(
  sessionId: string,
  limit = 20,
  offset = 0,
): Promise<{ items: SessionRunRecord[]; total: number }> {
  const data = await sessionApi.ListSessionRuns({ sessionId, limit, offset });
  const items = (data.items ?? []).map((row) => ({
    id: row.id ?? '',
    session_id: row.sessionId ?? '',
    turn_id: row.turnId ?? '',
    runtime_run_id: row.runtimeRunId ?? '',
    source: row.source ?? '',
    phase: row.phase ?? '',
    soft_budget_sec: row.softBudgetSec ?? 0,
    hard_budget_sec: row.hardBudgetSec ?? 0,
    checkpoint_id: row.checkpointId ?? '',
    workflow_job_id: row.workflowJobId ?? '',
    agent_id: row.agentId ?? '',
    error_message: row.errorMessage ?? '',
    started_at: row.startedAt ?? '',
    phase_changed_at: row.phaseChangedAt ?? '',
    finished_at: row.finishedAt ?? '',
    created_at: row.createdAt ?? '',
    updated_at: row.updatedAt ?? '',
  }));
  return { items, total: data.total ?? items.length };
}

export async function listSessionParticipants(sessionId: string): Promise<SessionParticipant[]> {
  const data = await sessionApi.ListSessionParticipants({ sessionId });
  return (data.items ?? []).map((row) => ({
    id: row.id ?? '',
    session_id: row.sessionId ?? '',
    participant_type: row.participantType ?? '',
    participant_id: row.participantId ?? '',
    display_name: row.displayName ?? '',
    role_in_session: row.roleInSession ?? '',
    status: row.status ?? '',
    first_active_at: row.firstActiveAt ?? '',
    last_active_at: row.lastActiveAt ?? '',
    message_count: row.messageCount ?? 0,
    run_step_count: row.runStepCount ?? 0,
    input_tokens: row.inputTokens ?? 0,
    output_tokens: row.outputTokens ?? 0,
    context_used_ratio: row.contextUsedRatio ?? 0,
    metadata_json: row.metadataJson ?? '',
    created_at: row.createdAt ?? '',
    updated_at: row.updatedAt ?? '',
  }));
}

export async function createSession(payload: {
  owner_type?: string;
  agent_id?: string;
  team_id?: string;
  title: string;
  dialog_mode?: string;
  default_provider?: string;
  default_model?: string;
  workspace_id?: string;
  user_id?: string;
  metadata_json?: string;
}): Promise<Session> {
  const data = await sessionApi.CreateSession({
    ownerType: payload.owner_type,
    agentId: payload.agent_id,
    teamId: payload.team_id,
    title: payload.title,
    dialogMode: payload.dialog_mode,
    defaultProvider: payload.default_provider,
    defaultModel: payload.default_model,
    workspaceId: payload.workspace_id,
    userId: payload.user_id,
    tagsJson: undefined,
    metadataJson: payload.metadata_json,
  });
  return kratosSessionToLegacy(data);
}

export async function deleteSession(id: string): Promise<void> {
  await sessionApi.DeleteSession({ id });
}

/**
 * Fork-from-Turn（79-runtime-governance R6）：以 turnId 为分叉点从会话 id
 * 派生新会话。仅根会话可 fork。title 为空时后端默认「源标题（分支）」。
 * Backend: POST /v1/sessions/{id}/fork
 */
export async function forkSession(id: string, turnId: string, title?: string): Promise<Session> {
  const data = await sessionApi.ForkSession({ id, turnId, title: title || undefined });
  return kratosSessionToLegacy(data);
}

export async function archiveSession(id: string): Promise<void> {
  await sessionApi.ArchiveSession({ id });
}

function toBatchScope(scope: SessionBatchScope = {}) {
  return {
    ownerType: scope.owner_type,
    agentId: scope.agent_id,
    teamId: scope.team_id,
    status: scope.status,
    contextStatus: scope.context_status,
    keyword: scope.keyword,
    userId: undefined,
  };
}

export async function previewSessionBatch(payload: {
  mode: 'archive' | 'delete';
  ids?: string[];
  older_than_days?: number;
  scope?: SessionBatchScope;
  include_archived?: boolean;
}): Promise<BatchPreviewResult> {
  const data = await sessionApi.BatchPreviewSessions({
    mode: payload.mode,
    ids: payload.ids,
    olderThanDays: payload.older_than_days,
    scope: toBatchScope(payload.scope),
    includeArchived: payload.include_archived,
  });
  return {
    matched: data.matched ?? 0,
    skipped_running: data.skippedRunning ?? 0,
    skipped_not_found: data.skippedNotFound ?? 0,
    truncated: data.truncated ?? false,
    sample_ids: data.sampleIds ?? [],
  };
}

export async function batchArchiveSessions(payload: {
  ids?: string[];
  older_than_days?: number;
  scope?: SessionBatchScope;
}): Promise<BatchOperationResult> {
  const data = await sessionApi.BatchArchiveSessions({
    ids: payload.ids,
    olderThanDays: payload.older_than_days,
    scope: toBatchScope(payload.scope),
  });
  return {
    matched: data.matched ?? 0,
    processed: data.processed ?? 0,
    skipped_running: data.skippedRunning ?? 0,
    skipped_not_found: data.skippedNotFound ?? 0,
    truncated: data.truncated ?? false,
    failed_ids: data.failedIds ?? [],
  };
}

export async function batchDeleteSessions(payload: {
  ids?: string[];
  older_than_days?: number;
  scope?: SessionBatchScope;
  include_archived?: boolean;
}): Promise<BatchOperationResult> {
  const data = await sessionApi.BatchDeleteSessions({
    ids: payload.ids,
    olderThanDays: payload.older_than_days,
    scope: toBatchScope(payload.scope),
    includeArchived: payload.include_archived,
  });
  return {
    matched: data.matched ?? 0,
    processed: data.processed ?? 0,
    skipped_running: data.skippedRunning ?? 0,
    skipped_not_found: data.skippedNotFound ?? 0,
    truncated: data.truncated ?? false,
    failed_ids: data.failedIds ?? [],
  };
}

export async function updateSessionTitle(id: string, title: string): Promise<Session> {
  const data = await sessionApi.UpdateSession({
    id,
    title,
    tagsJson: undefined,
    visibility: undefined,
    metadataJson: undefined,
    dialogMode: undefined,
    defaultProvider: undefined,
    defaultModel: undefined,
    metadataMergeJson: undefined,
    metadataAppendJson: undefined,
  });
  return kratosSessionToLegacy(data);
}

/** 只改 metadata_json（整段替换；要保留别的键先用原值合并）。局部修改请用 patchSessionMetadata。 */
export async function updateSessionMetadata(id: string, metadataJson: string): Promise<Session> {
  const data = await sessionApi.UpdateSession({
    id,
    title: undefined,
    tagsJson: undefined,
    visibility: undefined,
    metadataJson,
    dialogMode: undefined,
    defaultProvider: undefined,
    defaultModel: undefined,
    metadataMergeJson: undefined,
    metadataAppendJson: undefined,
  });
  return kratosSessionToLegacy(data);
}

/**
 * 按键改 metadata（B6）：merge 的顶层键原子合并、append 的数组原子追加，其他键不动。
 * 不再「先读整份 → 改几个键 → 整份写回」，并发写互不覆盖。
 */
export async function patchSessionMetadata(
  id: string,
  patch: { merge?: Record<string, unknown>; append?: Record<string, unknown[]> },
): Promise<Session> {
  const hasMerge = !!patch.merge && Object.keys(patch.merge).length > 0;
  const hasAppend = !!patch.append && Object.keys(patch.append).length > 0;
  const data = await sessionApi.UpdateSession({
    id,
    title: undefined,
    tagsJson: undefined,
    visibility: undefined,
    metadataJson: undefined,
    dialogMode: undefined,
    defaultProvider: undefined,
    defaultModel: undefined,
    metadataMergeJson: hasMerge ? JSON.stringify(patch.merge) : undefined,
    metadataAppendJson: hasAppend ? JSON.stringify(patch.append) : undefined,
  });
  return kratosSessionToLegacy(data);
}

export async function clearAgentSessions(agentID: string): Promise<void> {
  await sessionApi.DeleteSessionsByAgent({ agentId: agentID });
}

export async function compactSession(sessionId: string, preserveInstruction?: string): Promise<CompactSessionResult> {
  const data = await sessionApi.CompactSession({
    sessionId,
    preserveInstruction: preserveInstruction || undefined,
  });
  return {
    compacted: data.compacted ?? false,
    from_turn: data.fromTurn ?? 0,
    to_turn: data.toTurn ?? 0,
    estimated_tokens_before: data.estimatedTokensBefore ?? 0,
    estimated_tokens_after: data.estimatedTokensAfter ?? 0,
    compression_level: data.compressionLevel ?? '',
  };
}

function kratosChatRowToMessage(row: ChatMessageRow): Message {
  return {
    id: row.id ?? '',
    session_id: row.sessionId ?? '',
    parent_message_id: row.parentMessageId ?? '',
    turn_id: row.turnId ?? '',
    turn_number: row.turnNumber ?? 0,
    seq_in_turn: row.seqInTurn ?? 0,
    role: row.role ?? '',
    content_markdown: row.contentMarkdown ?? '',
    model_name: row.modelName ?? '',
    token_in: row.tokenIn ?? 0,
    token_out: row.tokenOut ?? 0,
    latency_ms: row.latencyMs ?? 0,
    status: row.status ?? '',
    attachments_count: row.attachmentsCount ?? 0,
    options_json: row.optionsJson ?? '',
    error_message: row.errorMessage ?? '',
    created_at: row.createdAt ?? '',
    ...parseMessageOptions(row.optionsJson ?? ''),
  };
}

/** Kratos `GET /v1/sessions/{id}/messages`（替代遗留 `/api/v1/chat/messages` 列表）。 */
export async function listSessionChatMessages(
  sessionID: string,
  limit?: number,
  offset?: number,
): Promise<{ items: Message[]; currentRevision: number }> {
  const data = await sessionApi.ListSessionMessages({ id: sessionID, limit, offset });
  return {
    items: (data.items ?? []).map(kratosChatRowToMessage),
    currentRevision: Number(data.currentRevision ?? 0),
  };
}

/** Incremental sync: messages after session_revision (M55 CC-B-05). */
export async function listSessionChatMessagesAfterRevision(
  sessionID: string,
  afterRevision: number,
): Promise<{ items: Message[]; currentRevision: number }> {
  const data = await sessionApi.ListSessionMessages({
    id: sessionID,
    afterRevision,
    limit: undefined,
    offset: undefined,
  });
  return {
    items: (data.items ?? []).map(kratosChatRowToMessage),
    currentRevision: Number(data.currentRevision ?? afterRevision),
  };
}

/** `GET /v1/sessions/messages/search` — FTS5 全文检索（需 messages_fts 表）。 */
export async function searchSessionMessages(params: {
  sessionId?: string;
  keyword: string;
  limit?: number;
  offset?: number;
}): Promise<{ items: MessageSearchResult[]; total: number }> {
  const data = await sessionApi.SearchSessionMessages({
    sessionId: params.sessionId,
    keyword: params.keyword,
    limit: params.limit,
    offset: params.offset,
  });
  const items = (data.items ?? []).map((row) => ({
    id: String(row.id ?? ''),
    session_id: String(row.sessionId ?? ''),
    role: String(row.role ?? ''),
    content_markdown: String(row.contentMarkdown ?? ''),
    highlight: String(row.highlight ?? ''),
    created_at: String(row.createdAt ?? ''),
  }));
  return { items, total: Number(data.total ?? items.length) };
}

export async function restoreSession(id: string): Promise<Session> {
  const data = await sessionApi.RestoreSession({ id });
  return kratosSessionToLegacy(data);
}

export async function pinSession(id: string): Promise<Session> {
  const data = await sessionApi.PinSession({ id });
  return kratosSessionToLegacy(data);
}

export async function unpinSession(id: string): Promise<Session> {
  const data = await sessionApi.UnpinSession({ id });
  return kratosSessionToLegacy(data);
}

export async function updateSession(
  id: string,
  fields: {
    title?: string;
    tags_json?: string;
    visibility?: string;
    dialog_mode?: string;
    default_provider?: string;
    default_model?: string;
  },
): Promise<Session> {
  const data = await sessionApi.UpdateSession({
    id,
    title: fields.title,
    tagsJson: fields.tags_json,
    visibility: fields.visibility,
    dialogMode: fields.dialog_mode,
    defaultProvider: fields.default_provider,
    defaultModel: fields.default_model,
    metadataJson: undefined,
    metadataMergeJson: undefined,
    metadataAppendJson: undefined,
  });
  return kratosSessionToLegacy(data);
}

function kratosSessionTurnToLegacy(t: KratosSessionTurn): SessionTurn {
  return {
    id: t.id ?? '',
    session_id: t.sessionId ?? '',
    run_id: t.runId ?? '',
    turn_number: t.turnNumber ?? 0,
    user_message_id: t.userMessageId ?? '',
    assistant_message_id: t.assistantMessageId ?? '',
    owner_type: t.ownerType ?? '',
    agent_id: t.agentId ?? '',
    team_id: t.teamId ?? '',
    status: t.status ?? '',
    started_at: t.startedAt ?? '',
    ended_at: t.endedAt ?? '',
    duration_ms: t.durationMs ?? 0,
    first_token_ms: t.firstTokenMs ?? 0,
    model_call_count: t.modelCallCount ?? 0,
    tool_call_count: t.toolCallCount ?? 0,
    skill_call_count: t.skillCallCount ?? 0,
    mcp_call_count: t.mcpCallCount ?? 0,
    input_tokens: t.inputTokens ?? 0,
    output_tokens: t.outputTokens ?? 0,
    total_tokens: t.totalTokens ?? 0,
    total_cost_micro_usd: Number(t.totalCostMicroUsd ?? 0),
    final_provider: t.finalProvider ?? '',
    final_model: t.finalModel ?? '',
    final_content_preview: t.finalContentPreview ?? '',
    error_code: t.errorCode ?? '',
    error_message: t.errorMessage ?? '',
    metadata_json: t.metadataJson ?? '',
    created_at: t.createdAt ?? '',
    updated_at: t.updatedAt ?? '',
  };
}

export async function listSessionTurns(
  sessionID: string,
  limit = 20,
  offset = 0,
): Promise<{ items: SessionTurn[]; total: number }> {
  const data = await sessionApi.ListSessionTurns({ sessionId: sessionID, limit, offset });
  return {
    items: (data.items ?? []).map(kratosSessionTurnToLegacy),
    total: data.total ?? 0,
  };
}

export async function getCompressStatus(sessionId: string): Promise<CompressStatus> {
  const data = await sessionApi.GetCompressStatus({ sessionId });
  return (data.status ?? 'normal') as CompressStatus;
}

export async function listSessionSummaries(sessionId: string): Promise<SessionSummaryItem[]> {
  if (!sessionId) return [];
  const res = asRecord(
    await requestHandler({
      path: `/v1/sessions/${encodeURIComponent(sessionId)}/summaries`,
      method: 'GET',
      body: null,
    }),
  );
  const rawItems = Array.isArray(res?.items) ? res.items : [];
  return rawItems.map((entry) => {
    const row = asRecord(entry) ?? {};
    return {
      id: pickStr(row, 'id'),
      from_turn: Number(row.from_turn ?? 0) || 0,
      to_turn: Number(row.to_turn ?? 0) || 0,
      token_estimate: Number(row.token_estimate ?? 0) || 0,
      summary_markdown: pickStr(row, 'summary_markdown'),
      created_at: pickStr(row, 'created_at'),
    };
  });
}

// AF-FE-14: List activities for a session (Activity-First architecture)

function safeJsonParseArray(json: string): string[] | undefined {
  try {
    const parsed = JSON.parse(json);
    return Array.isArray(parsed) ? parsed : undefined;
  } catch {
    console.warn('[api] failed to parse dependsOnJson:', json);
    return undefined;
  }
}

// AF-FE-14: parse meta_json (e.g. is_final / member_id / as_display) into an
// object so the frontend can use the same shape as WS ActivityEvent payloads.
function safeJsonParseMeta(json: string): Record<string, unknown> | undefined {
  if (!json) return undefined;
  try {
    const parsed = JSON.parse(json);
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed)
      ? (parsed as Record<string, unknown>)
      : undefined;
  } catch {
    console.warn('[api] failed to parse metaJson:', json);
    return undefined;
  }
}

/** @deprecated Prefer listStepsV2 + stepToActivitySnapshot (Event Inspector already migrated). */
export async function listActivities(
  sessionId: string,
  turnId?: string,
): Promise<import('../chat/activityTypes').Activity[]> {
  const data = await sessionApi.ListActivities({ sessionId, turnId: turnId || '' });
  if (!data.items) return [];
  return data.items.map((a) => ({
    id: a.id || '',
    kind: (a.kind || 'task') as import('../chat/activityTypes').ActivityKind,
    status: (a.status || 'pending') as import('../chat/activityTypes').ActivityStatus,
    sessionId: a.sessionId || '',
    turnId: a.turnId || '',
    parentActivityId: a.parentActivityId || null,
    timestamp: a.timestamp || '',
    durationMs: a.durationMs ?? null,
    content: a.content || undefined,
    reasoning: a.reasoning || undefined,
    toolName: a.toolName || undefined,
    toolCallId: a.toolCallId || undefined,
    toolArguments: a.toolArguments || undefined,
    toolResult: a.toolResult || undefined,
    toolDurationMs: a.toolDurationMs ?? undefined,
    toolErrorCode: a.toolErrorCode || undefined,
    childBoardId: a.childBoardId || undefined,
    spiritSessionId: a.spiritSessionId || undefined,
    teamId: a.teamId || undefined,
    dagNodeId: a.dagNodeId || undefined,
    dependsOn: a.dependsOnJson ? safeJsonParseArray(a.dependsOnJson) : undefined,
    agentKey: a.agentKey || undefined,
    agentName: a.agentName || undefined,
    promptTokens: a.promptTokens ?? undefined,
    completionTokens: a.completionTokens ?? undefined,
    collapsed: a.collapsed ?? false,
    label: a.label || undefined,
    seq: a.seq ?? undefined,
    meta: a.metaJson ? safeJsonParseMeta(a.metaJson) : undefined,
  }));
}
