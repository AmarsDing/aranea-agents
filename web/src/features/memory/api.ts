/**
 * Memory：`createMemoryService()` → 网关 **`/v1/...`**。
 * 服务端 **`memory/v1`** 由 **`cmd/admin`** 内 SQLite（`internal/data/memory_shim_*.go`）实现；查询参数与响应字段按 proto **snake_case** 与网关 JSON 对齐。
 */
export type {
  AgentIdentity,
  AgentSkillStat,
  AgentStrategyProfile,
  EvolutionEvent,
  EvolutionMetricsReport,
  EvolutionProposal,
  FactReviewPayload,
  GraphNeighborhood,
  L0AssemblySegmentStats,
  L0AssemblySegmentsMap,
  L0AssemblySnapshot,
  L1Field,
  L1Task,
  MemoryEntity,
  MemoryFact,
  MemoryFactListQuery,
  MemoryFactListResult,
  MemoryRelation,
  CascadeProposal,
  CascadeFactDiff,
  CascadeEntityRename,
  CascadePreview,
  CascadeSagaStep,
  MemoryRecallHit,
  CompositeSearchHit,
  MemoryWorkerStatus,
  MemoryWorkerQueueStats,
  MemoryDeadLetterEntry,
  MemoryPlatformSettings,
  ActivationPathStep,
  SpreadingActivationResult,
  SpreadingActivationResponse,
  MemoryLayerStat,
  MemoryActionItem,
  MemoryActivityItem,
  MemoryLayerOverview,
  UnifiedGraphNode,
  UnifiedGraphEdge,
  UnifiedMemoryGraphQuery,
  UnifiedMemoryGraph,
  MemoryEpisode,
  MemoryEpisodeListResult,
  MemoryFactPendingItem,
  MemoryFactBrief,
  MemoryFactDecision,
  MemoryOverviewTotals,
  MemoryProfile,
  MemoryWriteLogEntry,
  MemoryEvidenceChunk,
  MemoryDuplicateGroup,
} from './types';

export { memoryEndpoints } from './memoryEndpoints';

import type { MemoryFootprint } from './memoryFootprint';
import { createMemoryService } from '../../services/index';
import type { AppendEvolutionEventRequest, MemoryFact as PbMemoryFact } from '../../services/kratos/memory/v1/index';
import type {
  AgentIdentity,
  AgentSkillStat,
  AgentStrategyProfile,
  EvolutionEvent,
  EvolutionMetricsReport,
  EvolutionProposal,
  FactReviewPayload,
  GraphNeighborhood,
  L0AssemblySnapshot,
  L1Field,
  L1Task,
  MemoryEntity,
  MemoryFact,
  MemoryFactListQuery,
  MemoryFactListResult,
  MemoryRelation,
  CascadeProposal,
  CascadeFactDiff,
  CascadeEntityRename,
  CascadePreview,
  CascadeSagaStep,
  MemoryRecallHit,
  CompositeSearchHit,
  MemoryWorkerStatus,
  MemoryWorkerQueueStats,
  MemoryDeadLetterEntry,
  MemoryPlatformSettings,
  ActivationPathStep,
  SpreadingActivationResult,
  SpreadingActivationResponse,
  MemoryLayerStat,
  MemoryActionItem,
  MemoryActivityItem,
  MemoryLayerOverview,
  UnifiedGraphNode,
  UnifiedGraphEdge,
  UnifiedMemoryGraphQuery,
  UnifiedMemoryGraph,
  MemoryEpisode,
  MemoryEpisodeListResult,
  MemoryFactPendingItem,
  MemoryFactBrief,
  MemoryFactDecision,
  MemoryOverviewTotals,
  MemoryProfile,
  MemoryWriteLogEntry,
  MemoryEvidenceChunk,
  MemoryDuplicateGroup,
} from './types';
import {
  asRecord,
  mapStringFloat,
  parseJsonArray,
  pickBool,
  pickI32,
  pickI64,
  pickNum,
  pickOptionalI32,
  pickStr,
  pickStrArray,
} from './wireJson';

const memory = createMemoryService();

function mapL0(raw: unknown): L0AssemblySnapshot {
  const s = asRecord(raw);
  return {
    id: pickStr(s, 'id', 'id'),
    session_id: pickStr(s, 'session_id', 'sessionId'),
    run_id: pickStr(s, 'run_id', 'runId'),
    turn_id: pickStr(s, 'turn_id', 'turnId'),
    span_id: pickStr(s, 'span_id', 'spanId'),
    agent_id: pickStr(s, 'agent_id', 'agentId'),
    team_id: pickStr(s, 'team_id', 'teamId'),
    provider: pickStr(s, 'provider', 'provider'),
    model: pickStr(s, 'model', 'model'),
    context_window_tokens: pickI32(s, 'context_window_tokens', 'contextWindowTokens'),
    budget_tokens: pickI32(s, 'budget_tokens', 'budgetTokens'),
    recent_window_turns: pickI32(s, 'recent_window_turns', 'recentWindowTurns'),
    recent_window_tokens: pickI32(s, 'recent_window_tokens', 'recentWindowTokens'),
    summary_token_estimate: pickI32(s, 'summary_token_estimate', 'summaryTokenEstimate'),
    l1_field_count: pickI32(s, 'l1_field_count', 'l1FieldCount'),
    l1_token_estimate: pickI32(s, 'l1_token_estimate', 'l1TokenEstimate'),
    l3_chunk_count: pickI32(s, 'l3_chunk_count', 'l3ChunkCount'),
    l3_token_estimate: pickI32(s, 'l3_token_estimate', 'l3TokenEstimate'),
    l4_path_count: pickI32(s, 'l4_path_count', 'l4PathCount'),
    l4_token_estimate: pickI32(s, 'l4_token_estimate', 'l4TokenEstimate'),
    prompt_token_estimate: pickI32(s, 'prompt_token_estimate', 'promptTokenEstimate'),
    prompt_token_actual: pickI32(s, 'prompt_token_actual', 'promptTokenActual'),
    used_ratio: pickNum(s, 'used_ratio', 'usedRatio'),
    truncate_strategy: pickStr(s, 'truncate_strategy', 'truncateStrategy'),
    truncated_message_count: pickI32(s, 'truncated_message_count', 'truncatedMessageCount'),
    summarized_turn_from: pickI32(s, 'summarized_turn_from', 'summarizedTurnFrom'),
    summarized_turn_to: pickI32(s, 'summarized_turn_to', 'summarizedTurnTo'),
    segments_json: pickStr(s, 'segments_json', 'segmentsJson'),
    warning_codes_json: pickStr(s, 'warning_codes_json', 'warningCodesJson'),
    metadata_json: pickStr(s, 'metadata_json', 'metadataJson'),
    created_at: pickStr(s, 'created_at', 'createdAt'),
  };
}

function mapL1Task(raw: unknown): L1Task {
  const t = asRecord(raw);
  return {
    id: pickStr(t, 'id', 'id'),
    session_id: pickStr(t, 'session_id', 'sessionId'),
    run_id: pickStr(t, 'run_id', 'runId'),
    team_id: pickStr(t, 'team_id', 'teamId'),
    agent_id: pickStr(t, 'agent_id', 'agentId'),
    task_key: pickStr(t, 'task_key', 'taskKey'),
    task_title: pickStr(t, 'task_title', 'taskTitle'),
    task_goal: pickStr(t, 'task_goal', 'taskGoal'),
    status: pickStr(t, 'status', 'status'),
    schema_version: pickI32(t, 'schema_version', 'schemaVersion'),
    budget_tokens: pickI32(t, 'budget_tokens', 'budgetTokens'),
    used_tokens: pickI32(t, 'used_tokens', 'usedTokens'),
    parent_task_id: pickStr(t, 'parent_task_id', 'parentTaskId'),
    shared_with_json: pickStr(t, 'shared_with_json', 'sharedWithJson') || undefined,
    started_at: pickStr(t, 'started_at', 'startedAt'),
    ended_at: pickStr(t, 'ended_at', 'endedAt'),
    archived_at: pickStr(t, 'archived_at', 'archivedAt'),
    metadata_json: pickStr(t, 'metadata_json', 'metadataJson'),
    created_at: pickStr(t, 'created_at', 'createdAt'),
    updated_at: pickStr(t, 'updated_at', 'updatedAt'),
  };
}

function mapL1Field(raw: unknown): L1Field {
  const f = asRecord(raw);
  return {
    id: pickStr(f, 'id', 'id'),
    task_id: pickStr(f, 'task_id', 'taskId'),
    session_id: pickStr(f, 'session_id', 'sessionId'),
    agent_id: pickStr(f, 'agent_id', 'agentId'),
    field_path: pickStr(f, 'field_path', 'fieldPath'),
    field_kind: pickStr(f, 'field_kind', 'fieldKind'),
    visibility: pickStr(f, 'visibility', 'visibility'),
    pin_to_prompt: pickBool(f, 'pin_to_prompt', 'pinToPrompt'),
    is_required: pickBool(f, 'is_required', 'isRequired'),
    value_text: pickStr(f, 'value_text', 'valueText'),
    value_json: pickStr(f, 'value_json', 'valueJson'),
    value_ref: pickStr(f, 'value_ref', 'valueRef'),
    preview: pickStr(f, 'preview', 'preview'),
    token_estimate: pickI32(f, 'token_estimate', 'tokenEstimate'),
    source: pickStr(f, 'source', 'source'),
    source_ref: pickStr(f, 'source_ref', 'sourceRef'),
    ttl_seconds: pickI32(f, 'ttl_seconds', 'ttlSeconds'),
    expires_at: pickStr(f, 'expires_at', 'expiresAt'),
    revision: pickI32(f, 'revision', 'revision'),
    last_read_at: pickStr(f, 'last_read_at', 'lastReadAt'),
    read_count: pickI32(f, 'read_count', 'readCount'),
    metadata_json: pickStr(f, 'metadata_json', 'metadataJson'),
    created_at: pickStr(f, 'created_at', 'createdAt'),
    updated_at: pickStr(f, 'updated_at', 'updatedAt'),
  };
}

function mapFact(raw: unknown): MemoryFact {
  const f = asRecord(raw);
  return {
    id: pickStr(f, 'id', 'id'),
    scope_type: pickStr(f, 'scope_type', 'scopeType'),
    scope_id: pickStr(f, 'scope_id', 'scopeId'),
    workspace_id: pickStr(f, 'workspace_id', 'workspaceId'),
    user_id: pickStr(f, 'user_id', 'userId'),
    team_id: pickStr(f, 'team_id', 'teamId'),
    agent_id: pickStr(f, 'agent_id', 'agentId'),
    statement: pickStr(f, 'statement', 'statement'),
    details_markdown: pickStr(f, 'details_markdown', 'detailsMarkdown'),
    fact_kind: pickStr(f, 'fact_kind', 'factKind'),
    tags_json: pickStr(f, 'tags_json', 'tagsJson'),
    confidence: pickNum(f, 'confidence', 'confidence'),
    importance: pickNum(f, 'importance', 'importance'),
    use_count: pickI32(f, 'use_count', 'useCount'),
    hit_count: pickI32(f, 'hit_count', 'hitCount'),
    recalled_count: pickI32(f, 'recalled_count', 'recalledCount'),
    injected_count: pickI32(f, 'injected_count', 'injectedCount'),
    cited_count: pickI32(f, 'cited_count', 'citedCount'),
    positive_feedback_count: pickI32(f, 'positive_feedback_count', 'positiveFeedbackCount'),
    negative_feedback_count: pickI32(f, 'negative_feedback_count', 'negativeFeedbackCount'),
    conflict_count: pickI32(f, 'conflict_count', 'conflictCount'),
    source_kind: pickStr(f, 'source_kind', 'sourceKind'),
    source_episode_id: pickStr(f, 'source_episode_id', 'sourceEpisodeId'),
    source_session_id: pickStr(f, 'source_session_id', 'sourceSessionId'),
    source_message_id: pickStr(f, 'source_message_id', 'sourceMessageId'),
    version: pickI32(f, 'version', 'version'),
    status: pickStr(f, 'status', 'status'),
    pii_flag: pickBool(f, 'pii_flag', 'piiFlag'),
    pii_types: parseJsonArray(pickStr(f, 'pii_types_json', 'piiTypesJson')),
    quality_score: pickNum(f, 'quality_score', 'qualityScore'),
    metadata_json: pickStr(f, 'metadata_json', 'metadataJson') || undefined,
    embedder_epoch: pickStr(f, 'embedder_epoch', 'embedderEpoch') || undefined,
    valid_from: pickStr(f, 'valid_from', 'validFrom') || undefined,
    valid_until: pickStr(f, 'valid_until', 'validUntil') || undefined,
    superseded_by: pickStr(f, 'superseded_by', 'supersededBy') || undefined,
    last_used_at: pickStr(f, 'last_used_at', 'lastUsedAt') || undefined,
    archived_at: pickStr(f, 'archived_at', 'archivedAt') || undefined,
    created_at: pickStr(f, 'created_at', 'createdAt'),
    updated_at: pickStr(f, 'updated_at', 'updatedAt'),
  };
}

function mapEntity(raw: unknown): MemoryEntity {
  const e = asRecord(raw);
  const aliasesRaw = e.aliases ?? e.Aliases;
  let aliases: string[] | undefined;
  if (Array.isArray(aliasesRaw)) {
    aliases = aliasesRaw.filter((x): x is string => typeof x === 'string');
  }
  return {
    id: pickStr(e, 'id', 'id'),
    scope_type: pickStr(e, 'scope_type', 'scopeType'),
    scope_id: pickStr(e, 'scope_id', 'scopeId'),
    workspace_id: pickStr(e, 'workspace_id', 'workspaceId') || undefined,
    user_id: pickStr(e, 'user_id', 'userId') || undefined,
    entity_type: pickStr(e, 'entity_type', 'entityType'),
    name: pickStr(e, 'name', 'name'),
    name_normalized: pickStr(e, 'name_normalized', 'nameNormalized') || undefined,
    aliases,
    description: pickStr(e, 'description', 'description') || undefined,
    importance: pickNum(e, 'importance', 'importance'),
    confidence: pickNum(e, 'confidence', 'confidence'),
    use_count: pickI32(e, 'use_count', 'useCount'),
    source_kind: pickStr(e, 'source_kind', 'sourceKind'),
    status: pickStr(e, 'status', 'status'),
    created_at: pickStr(e, 'created_at', 'createdAt') || undefined,
    updated_at: pickStr(e, 'updated_at', 'updatedAt') || undefined,
  };
}

function mapRelation(raw: unknown): MemoryRelation {
  const r = asRecord(raw);
  return {
    id: pickStr(r, 'id', 'id'),
    source_id: pickStr(r, 'source_id', 'sourceId'),
    target_id: pickStr(r, 'target_id', 'targetId'),
    relation_type: pickStr(r, 'relation_type', 'relationType'),
    weight: pickNum(r, 'weight', 'weight'),
    confidence: pickNum(r, 'confidence', 'confidence'),
    status: pickStr(r, 'status', 'status'),
    valid_from: pickStr(r, 'valid_from', 'validFrom') || undefined,
    valid_to: pickStr(r, 'valid_to', 'validTo') || undefined,
  };
}

function mapGraphNH(raw: unknown): GraphNeighborhood {
  const g = asRecord(raw);
  const centerRaw = g.center;
  const entitiesRaw = g.entities ?? g.Entities;
  const relationsRaw = g.relations ?? g.Relations;
  return {
    center: centerRaw ? mapEntity(centerRaw) : ({} as MemoryEntity),
    hops: pickI32(g, 'hops', 'hops'),
    entities: Array.isArray(entitiesRaw) ? entitiesRaw.map(mapEntity) : [],
    relations: Array.isArray(relationsRaw) ? relationsRaw.map(mapRelation) : [],
  };
}

function mapActivationPathStep(raw: unknown): ActivationPathStep {
  const s = asRecord(raw);
  return {
    from_node_id: pickStr(s, 'from_node_id', 'fromNodeId'),
    to_node_id: pickStr(s, 'to_node_id', 'toNodeId'),
    edge_weight: pickNum(s, 'edge_weight', 'edgeWeight'),
    relation_type: pickStr(s, 'relation_type', 'relationType'),
  };
}

function mapActivationResult(raw: unknown): SpreadingActivationResult {
  const r = asRecord(raw);
  const pathRaw = r.activation_path ?? r.activationPath;
  return {
    node_id: pickStr(r, 'node_id', 'nodeId'),
    activation: pickNum(r, 'activation', 'activation'),
    hop_count: pickI32(r, 'hop_count', 'hopCount'),
    activation_path: Array.isArray(pathRaw) ? pathRaw.map(mapActivationPathStep) : [],
  };
}

function mapAgentIdentity(raw: unknown): AgentIdentity {
  const a = asRecord(raw);
  return {
    agent_id: pickStr(a, 'agent_id', 'agentId'),
    persona: pickStr(a, 'persona', 'persona'),
    values: pickStrArray(a, 'values', 'values'),
    tone: pickStr(a, 'tone', 'tone'),
    domains: pickStrArray(a, 'domains', 'domains'),
    user_expectations: pickStr(a, 'user_expectations', 'userExpectations'),
    current_phase: pickStr(a, 'current_phase', 'currentPhase'),
    version: pickI32(a, 'version', 'version'),
  };
}

function mapAgentStrategy(raw: unknown): AgentStrategyProfile {
  const a = asRecord(raw);
  const toolPref = a.tool_preference ?? a.toolPreference;
  const provPref = a.provider_preference ?? a.providerPreference;
  const modelPref = a.model_preference ?? a.modelPreference;
  return {
    agent_id: pickStr(a, 'agent_id', 'agentId'),
    exploration: pickNum(a, 'exploration', 'exploration'),
    conciseness: pickNum(a, 'conciseness', 'conciseness'),
    caution: pickNum(a, 'caution', 'caution'),
    delegation: pickNum(a, 'delegation', 'delegation'),
    tool_preference: mapStringFloat(toolPref),
    tool_blacklist: pickStrArray(a, 'tool_blacklist', 'toolBlacklist'),
    provider_preference: mapStringFloat(provPref),
    model_preference: mapStringFloat(modelPref),
    version: pickI32(a, 'version', 'version'),
  };
}

function mapEvolutionProposal(raw: unknown): EvolutionProposal {
  const p = asRecord(raw);
  return {
    id: pickStr(p, 'id', 'id'),
    agent_id: pickStr(p, 'agent_id', 'agentId'),
    proposal_kind: pickStr(p, 'proposal_kind', 'proposalKind') || undefined,
    kind: pickStr(p, 'kind', 'kind') || undefined,
    target_field: pickStr(p, 'target_field', 'targetField'),
    rationale: pickStr(p, 'rationale', 'rationale'),
    expected_impact: pickStr(p, 'expected_impact', 'expectedImpact'),
    risk_level: pickStr(p, 'risk_level', 'riskLevel'),
    status: pickStr(p, 'status', 'status'),
    created_at: pickStr(p, 'created_at', 'createdAt'),
  };
}

function mapEvolutionEvent(raw: unknown): EvolutionEvent {
  const e = asRecord(raw);
  return {
    id: pickStr(e, 'id', 'id'),
    agent_id: pickStr(e, 'agent_id', 'agentId'),
    event_kind: pickStr(e, 'event_kind', 'eventKind') || undefined,
    kind: pickStr(e, 'kind', 'kind') || undefined,
    target_field: pickStr(e, 'target_field', 'targetField'),
    reason: pickStr(e, 'reason', 'reason'),
    reverted: pickBool(e, 'reverted', 'reverted'),
    created_at: pickStr(e, 'created_at', 'createdAt'),
  };
}

function mapSkillStat(raw: unknown): AgentSkillStat {
  const s = asRecord(raw);
  return {
    agent_id: pickStr(s, 'agent_id', 'agentId'),
    tool_key: pickStr(s, 'tool_key', 'toolKey'),
    invocations: pickI32(s, 'invocations', 'invocations'),
    successes: pickI32(s, 'successes', 'successes'),
    failures: pickI32(s, 'failures', 'failures'),
    preference_score: pickNum(s, 'preference_score', 'preferenceScore'),
    last_used_at: pickStr(s, 'last_used_at', 'lastUsedAt'),
  };
}

function mapEvolutionMetrics(raw: unknown): EvolutionMetricsReport {
  const m = asRecord(raw);
  const byRaw = m.proposals_by_status ?? m.proposalsByStatus;
  const out: Record<string, number> = {};
  if (byRaw && typeof byRaw === 'object' && !Array.isArray(byRaw)) {
    for (const [k, v] of Object.entries(byRaw as Record<string, unknown>)) {
      out[k] = typeof v === 'number' ? v : Number(v) || 0;
    }
  }
  const statsRaw = m.skill_stats ?? m.skillStats;
  const skill_stats: AgentSkillStat[] = Array.isArray(statsRaw) ? statsRaw.map(mapSkillStat) : [];
  return {
    events_total: pickI32(m, 'events_total', 'eventsTotal'),
    events_reverted: pickI32(m, 'events_reverted', 'eventsReverted'),
    proposals_total: pickI32(m, 'proposals_total', 'proposalsTotal'),
    proposals_by_status: out,
    skill_stats,
  };
}

export async function listL0Snapshots(sessionID: string, limit = 20): Promise<L0AssemblySnapshot[]> {
  const res = asRecord(await memory.ListL0Snapshots({ sessionId: sessionID, agentId: undefined, limit }));
  const items = res.items ?? res.Items;
  return Array.isArray(items) ? items.map(mapL0) : [];
}

export async function listL1Tasks(
  sessionID: string,
  params: { agent_id?: string; status?: string; include_ended?: boolean } = {},
): Promise<L1Task[]> {
  const res = asRecord(
    await memory.ListL1Tasks({
      sessionId: sessionID,
      agentId: params.agent_id,
      status: params.status,
      includeEnded: params.include_ended === undefined ? undefined : String(params.include_ended),
    }),
  );
  const items = res.items ?? res.Items;
  return Array.isArray(items) ? items.map(mapL1Task) : [];
}

export async function listL1Fields(sessionID: string, taskID: string, includeInternal = true): Promise<L1Field[]> {
  const res = asRecord(
    await memory.ListL1Fields({
      sessionId: sessionID,
      agentId: undefined,
      taskId: taskID,
      includeInternal: includeInternal ? 'true' : 'false',
    }),
  );
  const items = res.items ?? res.Items;
  return Array.isArray(items) ? items.map(mapL1Field) : [];
}

export async function listMemoryFacts(query: MemoryFactListQuery = {}): Promise<MemoryFactListResult> {
  const res = asRecord(
    await memory.ListMemoryFacts({
      scopeType: query.scope_type,
      scopeId: query.scope_id,
      kind: query.kind,
      status: query.status,
      keyword: query.keyword,
      agentId: query.agent_id,
      limit: query.limit,
      offset: query.offset,
    }),
  );
  const itemsRaw = res.items ?? res.Items;
  const items = Array.isArray(itemsRaw) ? itemsRaw.map(mapFact) : [];
  const total = pickOptionalI32(res, 'total', 'total') ?? items.length;
  const limit = pickOptionalI32(res, 'limit', 'limit') ?? query.limit ?? items.length;
  const offset = pickOptionalI32(res, 'offset', 'offset') ?? query.offset ?? 0;
  return {
    items,
    total,
    limit,
    offset,
    active_count: pickOptionalI32(res, 'active_count', 'activeCount'),
    archived_count: pickOptionalI32(res, 'archived_count', 'archivedCount'),
    filtered_count: pickOptionalI32(res, 'filtered_count', 'filteredCount'),
  };
}

/**
 * 平台视角的记忆分布（后端只在管理员不带 Agent、不限作用域查询事实时返回）。
 * 非管理员或旧后端拿到的是空表，界面照常按 Agent 浏览。
 */
export async function getMemoryFootprint(): Promise<MemoryFootprint> {
  const res = asRecord(
    await memory.ListMemoryFacts({
      scopeType: undefined,
      scopeId: undefined,
      kind: undefined,
      status: undefined,
      keyword: undefined,
      agentId: undefined,
      limit: 1,
      offset: 0,
    }),
  );
  const list = (v: unknown) => (Array.isArray(v) ? (v as Record<string, unknown>[]) : []);
  return {
    agents: list(res.agentFootprints ?? res.agent_footprints).map((a) => ({
      agent_id: String(a.agentId ?? a.agent_id ?? ''),
      facts: Number(a.facts ?? 0),
      episodes: Number(a.episodes ?? 0),
    })),
    unowned: list(res.unownedScopes ?? res.unowned_scopes).map((x) => ({
      scope_type: String(x.scopeType ?? x.scope_type ?? ''),
      facts: Number(x.facts ?? 0),
    })),
  };
}

export async function listMemoryEntities(
  query: Record<string, string | number | undefined> = {},
): Promise<{ items: MemoryEntity[]; total: number }> {
  const res = asRecord(
    await memory.ListMemoryEntities({
      scopeType: query.scope_type as string | undefined,
      scopeId: query.scope_id as string | undefined,
      workspaceId: query.workspace_id as string | undefined,
      userId: query.user_id as string | undefined,
      entityType: query.entity_type as string | undefined,
      status: query.status as string | undefined,
      keyword: query.keyword as string | undefined,
      limit: query.limit as number | undefined,
      offset: query.offset as number | undefined,
    }),
  );
  const itemsRaw = res.items ?? res.Items;
  const items = Array.isArray(itemsRaw) ? itemsRaw.map(mapEntity) : [];
  return { items, total: pickOptionalI32(res, 'total', 'total') ?? items.length };
}

export async function getMemoryNeighborhood(
  centerID: string,
  params: { hops?: number; max_nodes?: number } = {},
): Promise<GraphNeighborhood> {
  const raw = await memory.GetMemoryNeighborhood({
    centerId: centerID,
    hops: params.hops,
    maxNodes: params.max_nodes,
    queryAt: undefined,
  });
  return mapGraphNH(raw);
}

export async function getSpreadingActivation(
  centerID: string,
  params: { hops?: number; top_k?: number } = {},
): Promise<SpreadingActivationResponse> {
  const raw = asRecord(
    await memory.SpreadingActivation({
      centerId: centerID,
      hops: params.hops,
      topK: params.top_k,
    }),
  );
  const itemsRaw = raw.items ?? raw.Items;
  return {
    center_id: pickStr(raw, 'center_id', 'centerId'),
    hops: pickI32(raw, 'hops', 'hops'),
    top_k: pickI32(raw, 'top_k', 'topK'),
    items: Array.isArray(itemsRaw) ? itemsRaw.map(mapActivationResult) : [],
  };
}

export async function getAgentIdentity(agentID: string): Promise<AgentIdentity> {
  const raw = await memory.GetAgentIdentity({ agentId: agentID });
  return mapAgentIdentity(raw);
}

export async function getAgentStrategy(agentID: string): Promise<AgentStrategyProfile> {
  const raw = await memory.GetAgentStrategy({ agentId: agentID });
  return mapAgentStrategy(raw);
}

export async function listEvolutionProposals(
  agentID: string,
  params: { status?: string; limit?: number } = {},
): Promise<EvolutionProposal[]> {
  const res = asRecord(
    await memory.ListEvolutionProposals({ agentId: agentID, status: params.status, limit: params.limit }),
  );
  const items = res.items ?? res.Items;
  return Array.isArray(items) ? items.map(mapEvolutionProposal) : [];
}

export async function listEvolutionEvents(agentID: string, params: { limit?: number } = {}): Promise<EvolutionEvent[]> {
  const res = asRecord(await memory.ListEvolutionEvents({ agentId: agentID, limit: params.limit }));
  const items = res.items ?? res.Items;
  return Array.isArray(items) ? items.map(mapEvolutionEvent) : [];
}

export async function getEvolutionMetrics(agentID: string): Promise<EvolutionMetricsReport> {
  const raw = await memory.GetEvolutionMetrics({ agentId: agentID, range: '30d' });
  return mapEvolutionMetrics(raw);
}

export async function upsertMemoryFact(fact: Partial<PbMemoryFact>): Promise<MemoryFact> {
  const res = asRecord(await memory.UpsertMemoryFact({ fact: fact as PbMemoryFact }));
  const raw = res.fact ?? res.Fact;
  return mapFact(raw);
}

/**
 * ReviewMemoryFact：列级精准 UPDATE 的治理动作（confirm/reject/archive/dispute/deprecate/refine）。
 * 与 UpsertMemoryFact 不同，不会触碰 links/keywords/metadata/quality_score。
 */
export async function reviewMemoryFact(input: FactReviewPayload): Promise<MemoryFact> {
  const res = asRecord(
    await memory.ReviewMemoryFact({
      factId: input.fact_id,
      action: input.action,
      statement: input.statement,
      detailsMarkdown: input.details_markdown,
      factKind: input.fact_kind,
      tagsJson: input.tags_json,
    }),
  );
  return mapFact(res.fact ?? res.Fact);
}

export async function appendEvolutionEvent(req: AppendEvolutionEventRequest): Promise<EvolutionEvent> {
  const res = asRecord(await memory.AppendEvolutionEvent(req));
  const raw = res.event ?? res.Event;
  return mapEvolutionEvent(raw);
}

function mapCascadeAffected(raw: unknown) {
  const a = asRecord(raw);
  return {
    entity_id: pickStr(a, 'entity_id', 'entityId'),
    entity_name: pickStr(a, 'entity_name', 'entityName'),
    entity_type: pickStr(a, 'entity_type', 'entityType'),
    relation_type: pickStr(a, 'relation_type', 'relationType'),
    hops: pickI32(a, 'hops', 'hops'),
  };
}

function mapCascadeProposal(raw: unknown): CascadeProposal {
  const p = asRecord(raw);
  const affectedRaw = p.affected_entities ?? p.affectedEntities;
  const affected = Array.isArray(affectedRaw) ? affectedRaw.map(mapCascadeAffected) : [];
  return {
    id: pickStr(p, 'id', 'id'),
    agent_id: pickStr(p, 'agent_id', 'agentId'),
    trigger_entity_id: pickStr(p, 'trigger_entity_id', 'triggerEntityId'),
    trigger_entity_name: pickStr(p, 'trigger_entity_name', 'triggerEntityName'),
    trigger_attribute: pickStr(p, 'trigger_attribute', 'triggerAttribute'),
    old_value: pickStr(p, 'old_value', 'oldValue'),
    new_value: pickStr(p, 'new_value', 'newValue'),
    affected_entities: affected,
    status: pickStr(p, 'status', 'status'),
    risk_level: pickStr(p, 'risk_level', 'riskLevel'),
    rationale: pickStr(p, 'rationale', 'rationale'),
    workspace_id: pickStr(p, 'workspace_id', 'workspaceId'),
    reviewed_by: pickStr(p, 'reviewed_by', 'reviewedBy'),
    reviewed_at: pickStr(p, 'reviewed_at', 'reviewedAt'),
    expires_at: pickStr(p, 'expires_at', 'expiresAt'),
    created_at: pickStr(p, 'created_at', 'createdAt'),
    updated_at: pickStr(p, 'updated_at', 'updatedAt'),
  };
}

export async function listCascadeProposals(
  agentID: string,
  params: { status?: string; limit?: number } = {},
): Promise<CascadeProposal[]> {
  const res = asRecord(
    await memory.ListCascadeProposals({
      agentId: agentID,
      status: params.status ?? 'pending',
      limit: params.limit ?? 20,
    }),
  );
  const items = res.items ?? res.Items;
  return Array.isArray(items) ? items.map(mapCascadeProposal) : [];
}

export async function approveCascadeProposal(id: string, reviewer = 'admin'): Promise<CascadeProposal> {
  const res = asRecord(await memory.ApproveCascadeProposal({ id, reviewer }));
  return mapCascadeProposal(res.proposal ?? res.Proposal);
}

export async function rejectCascadeProposal(id: string, reviewer = 'admin', reason = ''): Promise<CascadeProposal> {
  const res = asRecord(await memory.RejectCascadeProposal({ id, reviewer, reason }));
  return mapCascadeProposal(res.proposal ?? res.Proposal);
}

export async function previewCascadeApprove(id: string): Promise<CascadePreview> {
  const res = asRecord(await memory.PreviewCascadeApprove({ id }));
  const p = asRecord(res.preview ?? res.Preview);
  const diffs: CascadeFactDiff[] = [];
  for (const d of arr(p.fact_diffs ?? p.FactDiffs ?? [])) {
    const r = asRecord(d);
    diffs.push({
      fact_id: pickStr(r, 'fact_id', 'factId'),
      before_statement: pickStr(r, 'before_statement', 'beforeStatement'),
      after_statement: pickStr(r, 'after_statement', 'afterStatement'),
      scope: pickStr(r, 'scope', 'scope'),
    });
  }
  const renames: CascadeEntityRename[] = [];
  for (const e of arr(p.entity_renames ?? p.EntityRenames ?? [])) {
    const r = asRecord(e);
    renames.push({
      entity_id: pickStr(r, 'entity_id', 'entityId'),
      entity_type: pickStr(r, 'entity_type', 'entityType'),
      old_name: pickStr(r, 'old_name', 'oldName'),
      new_name: pickStr(r, 'new_name', 'newName'),
    });
  }
  return {
    affected_entities_count: pickNum(p, 'affected_entities_count', 'affectedEntitiesCount'),
    affected_facts_count: pickNum(p, 'affected_facts_count', 'affectedFactsCount'),
    fact_diffs: diffs,
    entity_renames: renames,
  };
}

export async function getCascadeSagaSteps(proposalId: string): Promise<CascadeSagaStep[]> {
  const res = asRecord(await memory.GetCascadeSagaSteps({ proposalId }));
  const raw = arr(res.steps ?? res.Steps ?? []);
  return raw.map((s: unknown) => {
    const r = asRecord(s);
    return {
      id: pickStr(r, 'id', 'id'),
      proposal_id: pickStr(r, 'proposal_id', 'proposalId'),
      step_index: pickNum(r, 'step_index', 'stepIndex'),
      step_name: pickStr(r, 'step_name', 'stepName'),
      state: pickStr(r, 'state', 'state'),
      is_critical: !!r.is_critical || !!r.IsCritical,
      attempts: pickNum(r, 'attempts', 'attempts'),
      started_at: pickStr(r, 'started_at', 'startedAt'),
      finished_at: pickStr(r, 'finished_at', 'finishedAt'),
      payload_json: pickStr(r, 'payload_json', 'payloadJson'),
      result_json: pickStr(r, 'result_json', 'resultJson'),
      error: pickStr(r, 'error', 'error'),
    };
  });
}

export async function retryCascadeApprove(id: string, reviewer = 'admin'): Promise<CascadeProposal> {
  const res = asRecord(await memory.RetryCascadeApprove({ id, reviewer }));
  return mapCascadeProposal(res.proposal ?? res.Proposal);
}

export async function compensateCascadeApprove(id: string, reviewer = 'admin'): Promise<CascadeProposal> {
  const res = asRecord(await memory.CompensateCascadeApprove({ id, reviewer }));
  return mapCascadeProposal(res.proposal ?? res.Proposal);
}

function arr(v: unknown): unknown[] {
  return Array.isArray(v) ? v : [];
}

function mapRecallScores(raw: unknown) {
  const s = asRecord(raw);
  return {
    keyword: pickNum(s, 'keyword', 'keyword'),
    vector: pickNum(s, 'vector', 'vector'),
    importance: pickNum(s, 'importance', 'importance'),
    recency: pickNum(s, 'recency', 'recency'),
    cross_encoder: pickNum(s, 'cross_encoder', 'crossEncoder'),
    quality_score: pickNum(s, 'quality_score', 'qualityScore'),
    total: pickNum(s, 'total', 'total'),
  };
}

function mapRecallHit(raw: unknown): MemoryRecallHit {
  const h = asRecord(raw);
  return {
    layer: pickStr(h, 'layer', 'layer'),
    id: pickStr(h, 'id', 'id'),
    title: pickStr(h, 'title', 'title') || undefined,
    summary: pickStr(h, 'summary', 'summary') || undefined,
    statement: pickStr(h, 'statement', 'statement') || undefined,
    scores: mapRecallScores(h.scores ?? h.Scores),
  };
}

export async function debugMemoryRecall(params: {
  agent_id: string;
  session_id?: string;
  user_id?: string;
  query: string;
  l2_limit?: number;
  l3_limit?: number;
}): Promise<{
  l2_hits: MemoryRecallHit[];
  l3_hits: MemoryRecallHit[];
  evidence_hits: MemoryEvidenceChunk[];
  l3_scored: boolean;
}> {
  const res = asRecord(
    await memory.DebugMemoryRecall({
      agentId: params.agent_id,
      sessionId: params.session_id,
      userId: params.user_id,
      query: params.query,
      l2Limit: params.l2_limit,
      l3Limit: params.l3_limit,
    }),
  );
  const l2Raw = res.l2_hits ?? res.l2Hits;
  const l3Raw = res.l3_hits ?? res.l3Hits;
  const evRaw = res.evidence_hits ?? res.evidenceHits;
  return {
    l2_hits: Array.isArray(l2Raw) ? l2Raw.map(mapRecallHit) : [],
    l3_hits: Array.isArray(l3Raw) ? l3Raw.map(mapRecallHit) : [],
    evidence_hits: Array.isArray(evRaw) ? evRaw.map(mapEvidenceChunk) : [],
    l3_scored: Boolean(res.l3_scored ?? res.l3Scored),
  };
}

function mapCompositeHit(raw: unknown): CompositeSearchHit {
  const h = asRecord(raw);
  return {
    layer: pickStr(h, 'layer', 'layer'),
    id: pickStr(h, 'id', 'id'),
    text: pickStr(h, 'text', 'text'),
    score: pickNum(h, 'score', 'score'),
  };
}

export async function compositeSearchMemories(params: {
  agent_id: string;
  session_id?: string;
  user_id?: string;
  query: string;
  limit?: number;
}): Promise<CompositeSearchHit[]> {
  const res = asRecord(
    await memory.CompositeSearchMemories({
      agentId: params.agent_id,
      sessionId: params.session_id,
      userId: params.user_id,
      query: params.query,
      limit: params.limit,
    }),
  );
  const items = res.items ?? res.Items;
  return Array.isArray(items) ? items.map(mapCompositeHit) : [];
}

export async function getMemoryWorkerStatus(): Promise<MemoryWorkerStatus> {
  const raw = asRecord(await memory.GetMemoryWorkerStatus({}));
  const mapQueueStats = (snakeKey: string): MemoryWorkerQueueStats | undefined => {
    const camelKey = snakeKey.replace(/_([a-z])/g, (_, c) => c.toUpperCase());
    const obj = asRecord(raw[snakeKey] || raw[camelKey]);
    if (!obj || Object.keys(obj).length === 0) return undefined;
    return {
      capacity: pickI64(obj, 'capacity', 'capacity'),
      in_flight: pickI64(obj, 'in_flight', 'inFlight'),
      dropped_total: pickI64(obj, 'dropped_total', 'droppedTotal'),
      debounced_total: pickI64(obj, 'debounced_total', 'debouncedTotal'),
    };
  };
  return {
    jobs_done: pickI64(raw, 'jobs_done', 'jobsDone'),
    jobs_dead: pickI64(raw, 'jobs_dead', 'jobsDead'),
    llm_fallback_total: pickI64(raw, 'llm_fallback_total', 'llmFallbackTotal'),
    avg_extraction_seconds: pickNum(raw, 'avg_extraction_seconds', 'avgExtractionSeconds'),
    episode_backfill_total: pickI64(raw, 'episode_backfill_total', 'episodeBackfillTotal'),
    queue_high: mapQueueStats('queue_high'),
    queue_normal: mapQueueStats('queue_normal'),
    queue_low: mapQueueStats('queue_low'),
    fact_index_stale_count: pickI64(raw, 'fact_index_stale_count', 'factIndexStaleCount'),
    fact_index_disabled_count: pickI64(raw, 'fact_index_disabled_count', 'factIndexDisabledCount'),
    db_available: pickBool(raw, 'db_available', 'dbAvailable'),
    dead_letter_pending: pickI64(raw, 'dead_letter_pending', 'deadLetterPending'),
    oldest_pending_age_ms: pickI64(raw, 'oldest_pending_age_ms', 'oldestPendingAgeMs'),
  };
}

function mapMemoryPlatformSettings(raw: unknown): MemoryPlatformSettings {
  const s = asRecord(raw);
  return {
    policy_strict: pickBool(s, 'policy_strict', 'policyStrict'),
    episode_backfill_disabled: pickBool(s, 'episode_backfill_disabled', 'episodeBackfillDisabled'),
    env_policy_strict_override: pickBool(s, 'env_policy_strict_override', 'envPolicyStrictOverride'),
    env_episode_backfill_disabled_override: pickBool(
      s,
      'env_episode_backfill_disabled_override',
      'envEpisodeBackfillDisabledOverride',
    ),
  };
}

export async function getMemoryPlatformSettings(): Promise<MemoryPlatformSettings> {
  const raw = await memory.GetMemoryPlatformSettings({});
  return mapMemoryPlatformSettings(raw);
}

export async function updateMemoryPlatformSettings(input: {
  policy_strict: boolean;
  episode_backfill_disabled: boolean;
}): Promise<MemoryPlatformSettings> {
  const raw = await memory.UpdateMemoryPlatformSettings({
    policyStrict: input.policy_strict,
    episodeBackfillDisabled: input.episode_backfill_disabled,
  });
  return mapMemoryPlatformSettings(raw);
}

function mapDeadLetterEntry(raw: unknown): MemoryDeadLetterEntry {
  const e = asRecord(raw);
  return {
    id: pickI64(e, 'id', 'id'),
    session_id: pickStr(e, 'session_id', 'sessionId'),
    app_name: pickStr(e, 'app_name', 'appName'),
    drop_reason: pickStr(e, 'drop_reason', 'dropReason'),
    priority: pickI32(e, 'priority', 'priority'),
    attempts: pickI32(e, 'attempts', 'attempts'),
    state: pickStr(e, 'state', 'state'),
    last_error: pickStr(e, 'last_error', 'lastError'),
    enqueued_at: pickStr(e, 'enqueued_at', 'enqueuedAt'),
    failed_at: pickStr(e, 'failed_at', 'failedAt'),
  };
}

export async function listMemoryDeadLetters(state?: string, limit?: number): Promise<MemoryDeadLetterEntry[]> {
  const raw = await memory.ListMemoryDeadLetters({ state: state || 'pending', limit: limit || 50 });
  const resp = asRecord(raw);
  const items = (resp.items || []) as unknown[];
  return items.map(mapDeadLetterEntry);
}

export async function replayMemoryDeadLetter(id: number): Promise<MemoryDeadLetterEntry> {
  const raw = await memory.ReplayMemoryDeadLetter({ id });
  const resp = asRecord(raw);
  return mapDeadLetterEntry(resp.entry);
}

export async function abandonMemoryDeadLetter(id: number, reason = ''): Promise<MemoryDeadLetterEntry> {
  const raw = await memory.AbandonMemoryDeadLetter({ id, reason });
  const resp = asRecord(raw);
  return mapDeadLetterEntry(resp.entry);
}

// ── A-03 fix: add missing Memory PII RPC wrappers ──────────────────

export async function listConflictingFacts(
  scopeType: string,
  scopeId: string,
  agentId = '',
  limit = 50,
  offset = 0,
): Promise<{ items: MemoryFact[]; total: number }> {
  const raw = await memory.ListConflictingFacts({ scopeType, scopeId, agentId: agentId || undefined, limit, offset });
  const resp = asRecord(raw);
  const items = resp.items ?? [];
  return {
    items: (Array.isArray(items) ? items : []).map(mapFact),
    total: pickI32(resp, 'total', 'total'),
  };
}

export async function listPIIFlaggedFacts(
  scopeType: string,
  scopeId: string,
  limit = 50,
  offset = 0,
  agentId = '',
): Promise<MemoryFact[]> {
  const raw = await memory.ListPIIFlaggedFacts({
    scopeType: scopeType || undefined,
    scopeId: scopeId || undefined,
    limit,
    offset,
    agentId: agentId || undefined,
  });
  const resp = asRecord(raw);
  const items = resp.items ?? [];
  return (Array.isArray(items) ? items : []).map(mapFact);
}

export async function reviewPIIFact(factID: string, action: 'approve' | 'reject'): Promise<MemoryFact> {
  const raw = await memory.ReviewPIIFact({ factId: factID, action });
  const res = asRecord(raw);
  return mapFact(asRecord(res.fact ?? res.Fact));
}

// --- 记忆中心重设计：层级全景 + 跨层关联图谱 ---

function mapLayerStat(raw: unknown): MemoryLayerStat {
  const l = asRecord(raw);
  return {
    layer: pickStr(l, 'layer', 'layer'),
    item_count: pickI32(l, 'item_count', 'itemCount'),
    today_added: pickI32(l, 'today_added', 'todayAdded'),
    recall_hits: pickI32(l, 'recall_hits', 'recallHits'),
    health: pickStr(l, 'health', 'health'),
    headline_json: pickStr(l, 'headline_json', 'headlineJson'),
  };
}

function mapActionItem(raw: unknown): MemoryActionItem {
  const a = asRecord(raw);
  return {
    kind: pickStr(a, 'kind', 'kind'),
    count: pickI32(a, 'count', 'count'),
    target_tab: pickStr(a, 'target_tab', 'targetTab'),
  };
}

function mapActivityItem(raw: unknown): MemoryActivityItem {
  const it = asRecord(raw);
  return {
    ts: pickStr(it, 'ts', 'ts'),
    kind: pickStr(it, 'kind', 'kind'),
    layer_from: pickStr(it, 'layer_from', 'layerFrom'),
    layer_to: pickStr(it, 'layer_to', 'layerTo'),
    summary: pickStr(it, 'summary', 'summary'),
  };
}

function mapUnifiedNode(raw: unknown): UnifiedGraphNode {
  const n = asRecord(raw);
  return {
    id: pickStr(n, 'id', 'id'),
    layer: pickStr(n, 'layer', 'layer'),
    kind: pickStr(n, 'kind', 'kind'),
    label: pickStr(n, 'label', 'label'),
    weight: pickNum(n, 'weight', 'weight'),
    meta_json: pickStr(n, 'meta_json', 'metaJson'),
  };
}

function mapUnifiedEdge(raw: unknown): UnifiedGraphEdge {
  const e = asRecord(raw);
  return {
    source: pickStr(e, 'source', 'source'),
    target: pickStr(e, 'target', 'target'),
    type: pickStr(e, 'type', 'type'),
    label: pickStr(e, 'label', 'label'),
    weight: pickNum(e, 'weight', 'weight'),
    polarity: pickStr(e, 'polarity', 'polarity'),
  };
}

/** 层级全景：五层卡片 + 行动项 + 最近记忆动态。sessionID 为空时跳过会话级层（L0/L1）。 */
export async function getMemoryLayerOverview(agentID: string, sessionID = ''): Promise<MemoryLayerOverview> {
  const res = asRecord(
    await memory.GetMemoryLayerOverview({
      agentId: agentID,
      sessionId: sessionID || undefined,
    }),
  );
  const layersRaw = res.layers ?? res.Layers;
  const actionsRaw = res.action_items ?? res.actionItems;
  const feedRaw = res.activity_feed ?? res.activityFeed;
  const totalsRaw = res.totals ?? res.Totals;
  return {
    layers: Array.isArray(layersRaw) ? layersRaw.map(mapLayerStat) : [],
    action_items: Array.isArray(actionsRaw) ? actionsRaw.map(mapActionItem) : [],
    activity_feed: Array.isArray(feedRaw) ? feedRaw.map(mapActivityItem) : [],
    totals: totalsRaw ? mapOverviewTotals(totalsRaw) : undefined,
  };
}

function mapOverviewTotals(raw: unknown): MemoryOverviewTotals {
  const t = asRecord(raw);
  return {
    evidence_chunks: pickNum(t, 'evidence_chunks', 'evidenceChunks'),
    evidence_today: pickNum(t, 'evidence_today', 'evidenceToday'),
    profile_version: pickNum(t, 'profile_version', 'profileVersion'),
    profile_updated_at: pickStr(t, 'profile_updated_at', 'profileUpdatedAt'),
    pending_count: pickNum(t, 'pending_count', 'pendingCount'),
    // int64 在 JSON 里是字符串
    recalled_total: Number(t.recalled_total ?? t.recalledTotal ?? 0) || 0,
    injected_total: Number(t.injected_total ?? t.injectedTotal ?? 0) || 0,
    cited_total: Number(t.cited_total ?? t.citedTotal ?? 0) || 0,
    facts_used: pickNum(t, 'facts_used', 'factsUsed'),
    facts_never_used: pickNum(t, 'facts_never_used', 'factsNeverUsed'),
  };
}

/** 跨层关联图谱：L4 实体 + L3 事实 + L2 情景同图，BFS 自 focus 节点扩展。 */
export async function getUnifiedMemoryGraph(
  agentID: string,
  query: UnifiedMemoryGraphQuery = {},
): Promise<UnifiedMemoryGraph> {
  const res = asRecord(
    await memory.GetUnifiedMemoryGraph({
      agentId: agentID,
      focus: query.focus || undefined,
      hops: query.hops,
      minWeight: query.min_weight,
      layers: query.layers,
    }),
  );
  const nodesRaw = res.nodes ?? res.Nodes;
  const edgesRaw = res.edges ?? res.Edges;
  const nodes = Array.isArray(nodesRaw) ? nodesRaw.map(mapUnifiedNode) : [];
  const edges = Array.isArray(edgesRaw) ? edgesRaw.map(mapUnifiedEdge) : [];
  return {
    focus: pickStr(res, 'focus', 'focus'),
    nodes,
    edges,
    node_count: pickOptionalI32(res, 'node_count', 'nodeCount') ?? nodes.length,
    edge_count: pickOptionalI32(res, 'edge_count', 'edgeCount') ?? edges.length,
    filtered_edge_count: pickOptionalI32(res, 'filtered_edge_count', 'filteredEdgeCount') ?? 0,
    empty_reason: pickStr(res, 'empty_reason', 'emptyReason'),
    // P2-3：source 扫描截断透传，图谱页显示"仅最近部分记忆参与构图"提示。
    truncated: pickBool(res, 'truncated', 'truncated'),
  };
}

function mapEpisode(raw: unknown): MemoryEpisode {
  const e = asRecord(raw);
  return {
    id: pickStr(e, 'id', 'id'),
    session_id: pickStr(e, 'session_id', 'sessionId'),
    agent_id: pickStr(e, 'agent_id', 'agentId'),
    episode_kind: pickStr(e, 'episode_kind', 'episodeKind'),
    title: pickStr(e, 'title', 'title'),
    outcome_summary: pickStr(e, 'outcome_summary', 'outcomeSummary'),
    importance: pickNum(e, 'importance', 'importance'),
    consolidation_status: pickStr(e, 'consolidation_status', 'consolidationStatus'),
    consolidated_l3_count: pickOptionalI32(e, 'consolidated_l3_count', 'consolidatedL3Count') ?? 0,
    ended_at: pickStr(e, 'ended_at', 'endedAt'),
    created_at: pickStr(e, 'created_at', 'createdAt'),
  };
}

/** L2 情景浏览：按创建时间倒序分页（浏览 Tab 时间线）。sessionID 为空时不过滤会话。 */
export async function getMemoryEpisodes(
  agentID: string,
  sessionID = '',
  limit = 20,
  offset = 0,
): Promise<MemoryEpisodeListResult> {
  const res = asRecord(
    await memory.ListMemoryEpisodes({
      agentId: agentID,
      sessionId: sessionID || undefined,
      limit,
      offset,
    }),
  );
  const itemsRaw = res.items ?? res.Items;
  return {
    items: Array.isArray(itemsRaw) ? itemsRaw.map(mapEpisode) : [],
    total: pickOptionalI32(res, 'total', 'total') ?? 0,
  };
}

function mapFactPending(raw: unknown): MemoryFactPendingItem {
  const p = asRecord(raw);
  return {
    id: pickStr(p, 'id', 'id'),
    agent_id: pickStr(p, 'agent_id', 'agentId'),
    fact_key: pickStr(p, 'fact_key', 'factKey'),
    verdict: pickStr(p, 'verdict', 'verdict'),
    proposed_body: pickStr(p, 'proposed_body', 'proposedBody'),
    prior_body: pickStr(p, 'prior_body', 'priorBody'),
    adjudicator_reason: pickStr(p, 'adjudicator_reason', 'adjudicatorReason'),
    status: pickStr(p, 'status', 'status'),
    approver: pickStr(p, 'approver', 'approver'),
    created_at: pickI64(p, 'created_at', 'createdAt'),
    decided_at: pickI64(p, 'decided_at', 'decidedAt'),
    source_kind: pickStr(p, 'source_kind', 'sourceKind'),
    source_session_id: pickStr(p, 'source_session_id', 'sourceSessionId'),
    source_episode_id: pickStr(p, 'source_episode_id', 'sourceEpisodeId'),
    proposed_kind: pickStr(p, 'proposed_kind', 'proposedKind'),
    target: p.target ? mapFactBrief(p.target) : null,
  };
}

function mapFactBrief(raw: unknown): MemoryFactBrief {
  const b = asRecord(raw);
  return {
    id: pickStr(b, 'id', 'id'),
    agent_id: pickStr(b, 'agent_id', 'agentId'),
    scope_type: pickStr(b, 'scope_type', 'scopeType'),
    statement: pickStr(b, 'statement', 'statement'),
    fact_kind: pickStr(b, 'fact_kind', 'factKind'),
    status: pickStr(b, 'status', 'status'),
    confidence: pickNum(b, 'confidence', 'confidence'),
    recalled_count: pickNum(b, 'recalled_count', 'recalledCount'),
    injected_count: pickNum(b, 'injected_count', 'injectedCount'),
    created_at: pickStr(b, 'created_at', 'createdAt'),
  };
}

/** 记忆页 P2：在本页决定一条搁置的改写。applied=false 表示已经被别处决定过。 */
export async function decideMemoryFactPending(
  id: string,
  decision: MemoryFactDecision,
  comment = '',
): Promise<{ item: MemoryFactPendingItem | null; applied: boolean; replay_error: string }> {
  const res = asRecord(await memory.DecideMemoryFactPending({ id, decision, comment: comment || undefined }));
  return {
    item: res.item ? mapFactPending(res.item) : null,
    applied: Boolean(res.applied),
    replay_error: pickStr(res, 'replay_error', 'replayError'),
  };
}

/** 记忆页 P2：画像卡与按主题归并的场景要点。 */
export async function getMemoryProfile(agentID: string): Promise<MemoryProfile> {
  const res = asRecord(await memory.GetMemoryProfile({ agentId: agentID }));
  const list = (v: unknown) => (Array.isArray(v) ? v.map(asRecord) : []);
  return {
    cards: list(res.cards).map((c) => ({
      user_id: pickStr(c, 'user_id', 'userId'),
      content: pickStr(c, 'content', 'content'),
      fact_count: pickNum(c, 'fact_count', 'factCount'),
      version: pickNum(c, 'version', 'version'),
      updated_at: pickStr(c, 'updated_at', 'updatedAt'),
    })),
    scenes: list(res.scenes).map((s) => ({
      scene_id: pickStr(s, 'scene_id', 'sceneId'),
      topic: pickStr(s, 'topic', 'topic'),
      domain: pickStr(s, 'domain', 'domain'),
      updated_at: pickStr(s, 'updated_at', 'updatedAt'),
      bullets: list(s.bullets).map((b) => ({
        text: pickStr(b, 'text', 'text'),
        slot_key: pickStr(b, 'slot_key', 'slotKey'),
        source_fact_id: pickStr(b, 'source_fact_id', 'sourceFactId'),
        confidence: pickNum(b, 'confidence', 'confidence'),
        recorded_at: pickStr(b, 'recorded_at', 'recordedAt'),
      })),
    })),
  };
}

function mapEvidenceChunk(raw: unknown): MemoryEvidenceChunk {
  const c = asRecord(raw);
  return {
    id: pickStr(c, 'id', 'id'),
    session_id: pickStr(c, 'session_id', 'sessionId'),
    message_id: pickStr(c, 'message_id', 'messageId'),
    role: pickStr(c, 'role', 'role'),
    content: pickStr(c, 'content', 'content'),
    said_at: pickStr(c, 'said_at', 'saidAt'),
    turn_order: pickNum(c, 'turn_order', 'turnOrder'),
    is_source: Boolean(c.is_source ?? c.isSource),
    score: pickNum(c, 'score', 'score'),
  };
}

/** 记忆页 P3：一条记忆的出处原话和前后文。emptyReason：no_source_message / no_evidence。 */
export async function listMemoryEvidence(
  factID: string,
  radius = 1,
): Promise<{ items: MemoryEvidenceChunk[]; empty_reason: string }> {
  const res = asRecord(await memory.ListMemoryEvidence({ factId: factID, radius }));
  const items = res.items ?? res.Items;
  return {
    items: Array.isArray(items) ? items.map(mapEvidenceChunk) : [],
    empty_reason: pickStr(res, 'empty_reason', 'emptyReason'),
  };
}

/** 记忆页 P3：疑似重复的生效记忆分组。semantic=false 时只按完全相同的说法。 */
export async function listMemoryDuplicates(
  agentID: string,
): Promise<{ groups: MemoryDuplicateGroup[]; semantic: boolean }> {
  const res = asRecord(await memory.ListMemoryDuplicates({ agentId: agentID, minSimilarity: undefined }));
  const groups = res.groups ?? res.Groups;
  return {
    groups: Array.isArray(groups)
      ? groups.map((g) => {
          const r = asRecord(g);
          const ids = r.fact_ids ?? r.factIds;
          return {
            fact_ids: Array.isArray(ids) ? ids.map(String) : [],
            similarity: pickNum(r, 'similarity', 'similarity'),
          };
        })
      : [],
    semantic: Boolean(res.semantic),
  };
}

/** 记忆页 P3：把几条说同一件事的记忆合成一条（其余标为被 keepID 替换）。 */
export async function mergeMemoryFacts(keepID: string, mergeIDs: string[]): Promise<number> {
  const res = asRecord(await memory.MergeMemoryFacts({ keepId: keepID, mergeIds: mergeIDs }));
  return pickNum(res, 'merged', 'merged');
}

/** 记忆页 P2：最近的写入决定（含没记、搁置及原因）。 */
export async function listMemoryWriteLog(agentID: string, limit = 60): Promise<MemoryWriteLogEntry[]> {
  const res = asRecord(await memory.ListMemoryWriteLog({ agentId: agentID, limit }));
  const items = res.items ?? res.Items;
  const actions = ['add', 'merge', 'pending', 'drop', 'noop'];
  return Array.isArray(items)
    ? items.map((raw) => {
        const it = asRecord(raw);
        const action = pickStr(it, 'action', 'action');
        return {
          ts: pickStr(it, 'ts', 'ts'),
          action: (actions.includes(action) ? action : 'other') as MemoryWriteLogEntry['action'],
          reason: pickStr(it, 'reason', 'reason'),
          target_fact_id: pickStr(it, 'target_fact_id', 'targetFactId'),
          fact_kind: pickStr(it, 'fact_kind', 'factKind'),
          statement: pickStr(it, 'statement', 'statement'),
          episode_id: pickStr(it, 'episode_id', 'episodeId'),
        };
      })
    : [];
}

/** R3 审批层扣留列表（79-runtime-governance Phase 3.5）：高风险事实写，最新优先。status 空=全部。 */
export async function listMemoryFactPendings(
  agentID: string,
  status = '',
  limit = 100,
): Promise<MemoryFactPendingItem[]> {
  const res = asRecord(
    await memory.ListMemoryFactPendings({
      agentId: agentID,
      status: status || undefined,
      limit,
    }),
  );
  const itemsRaw = res.items ?? res.Items;
  return Array.isArray(itemsRaw) ? itemsRaw.map(mapFactPending) : [];
}
