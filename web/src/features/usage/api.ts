/**
 * 模型用量：`usage/v1` —— `createUsageService()`（见 `services/index.ts`），映射为 `types.ts` snake_case 形状。
 * **`recordModelTokenUsageEvent`** → **`POST /v1/usage/token-events`**（body 与 Go **`json:"…"`** 标签一致为 snake_case；生成的 **`JSON.stringify(TokenUsageEvent)`** 为 camelCase，不经由该方法）。
 */
import { createUsageService } from '../../services/index';
import { kratosApi } from '../../services/axiosHandler';
import type {
  UsageTrendPoint as KTrend,
  TokenUsageEvent as KEvent,
  UsageQuery as KUsageQuery,
  ListUsageTrendsResponse,
  ListUsageEventsResponse,
  ListAllModelsBreakdownRequest as KBreakdownReq,
  ListAllModelsBreakdownResponse as KBreakdownResp,
} from '../../services/kratos/usage/v1/index';
import type {
  ModelTokenUsageEvent,
  ModelUsageBreakdownRow,
  ModelUsageOverview,
  ModelUsageQuery,
  ModelUsageTrendPoint,
  ModelUsageSummary,
  ModelUsageEventsResult,
  AllModelsBreakdownQuery,
  AllModelsBreakdownResult,
  CacheHitRatioStat,
  ProviderQuotaBucket,
  ProviderQuotaSnapshot,
} from './types';

export type {
  ModelTokenUsageEvent,
  ModelUsageBreakdownRow,
  ModelUsageOverview,
  ModelUsageQuery,
  ModelUsageTrendPoint,
  ModelUsageSummary,
  ModelUsageEventsResult,
  AllModelsBreakdownQuery,
  AllModelsBreakdownResult,
} from './types';

const usage = createUsageService();

function num(v: unknown): number {
  if (typeof v === 'number' && !Number.isNaN(v)) {
    return v;
  }
  if (typeof v === 'string' && v.trim() !== '') {
    const n = Number(v);
    return Number.isNaN(n) ? 0 : n;
  }
  return 0;
}

function obj(v: unknown): Record<string, unknown> {
  return v !== null && typeof v === 'object' ? (v as Record<string, unknown>) : {};
}

function optNum(a: unknown, b: unknown): number | undefined {
  const v = a ?? b;
  return v != null ? num(v) : undefined;
}

function metadataFieldFromJson(raw: string, key: string): string {
  if (!raw) return '';
  try {
    const meta = JSON.parse(raw) as Record<string, unknown>;
    const val = meta?.[key];
    return typeof val === 'string' ? val : '';
  } catch {
    return '';
  }
}

/** LBG-6：从 metadata_json 安全提取 effort 档位（损坏 JSON 静默回退空串）。 */
function effortFromMetadataJson(raw: string): string {
  return metadataFieldFromJson(raw, 'effort');
}

/** P2-2：从 metadata_json 安全提取 cost_status（如 no_pricing）。 */
function costStatusFromMetadataJson(raw: string): string {
  return metadataFieldFromJson(raw, 'cost_status');
}

function summaryFromUnknown(raw: unknown): ModelUsageSummary {
  const s = obj(raw);
  const inputTokens = num(s.input_tokens ?? s.inputTokens);
  const cachedInputTokens = num(s.cached_input_tokens ?? s.cachedInputTokens);
  const explicitHitRate = s.cache_hit_rate ?? s.cacheHitRate;
  const cacheHitRate =
    explicitHitRate != null ? num(explicitHitRate) : inputTokens > 0 ? Math.min(1, cachedInputTokens / inputTokens) : 0;
  return {
    call_count: num(s.call_count ?? s.callCount),
    request_count: num(s.request_count ?? s.requestCount),
    success_count: num(s.success_count ?? s.successCount),
    failed_count: num(s.failed_count ?? s.failedCount),
    cancelled_count: num(s.cancelled_count ?? s.cancelledCount),
    input_tokens: inputTokens,
    output_tokens: num(s.output_tokens ?? s.outputTokens),
    cached_input_tokens: cachedInputTokens,
    cache_write_tokens: num(s.cache_write_tokens ?? s.cacheWriteTokens),
    reasoning_tokens: num(s.reasoning_tokens ?? s.reasoningTokens),
    embedding_tokens: num(s.embedding_tokens ?? s.embeddingTokens),
    total_tokens: num(s.total_tokens ?? s.totalTokens),
    total_cost_micro_usd: num(s.total_cost_micro_usd ?? s.totalCostMicroUsd),
    avg_latency_ms: num(s.avg_latency_ms ?? s.avgLatencyMs),
    avg_ttft_ms: num(s.avg_ttft_ms ?? s.avgTtftMs),
    avg_tokens_per_second: num(s.avg_tokens_per_second ?? s.avgTokensPerSecond),
    success_rate: num(s.success_rate ?? s.successRate),
    cache_hit_rate: cacheHitRate,
  };
}

function trendFromUnknown(raw: unknown): ModelUsageTrendPoint {
  const t = obj(raw);
  const inputTokens = num(t.input_tokens ?? t.inputTokens);
  const cachedInputTokens = num(t.cached_input_tokens ?? t.cachedInputTokens);
  const explicitHitRate = t.cache_hit_rate ?? t.cacheHitRate;
  const cacheHitRate =
    explicitHitRate != null ? num(explicitHitRate) : inputTokens > 0 ? Math.min(1, cachedInputTokens / inputTokens) : 0;
  return {
    date_key: String(t.date_key ?? t.dateKey ?? ''),
    call_count: num(t.call_count ?? t.callCount),
    input_tokens: inputTokens,
    output_tokens: num(t.output_tokens ?? t.outputTokens),
    cached_input_tokens: cachedInputTokens,
    cache_write_tokens: num(t.cache_write_tokens ?? t.cacheWriteTokens),
    total_tokens: num(t.total_tokens ?? t.totalTokens),
    total_cost_micro_usd: num(t.total_cost_micro_usd ?? t.totalCostMicroUsd),
    success_count: num(t.success_count ?? t.successCount),
    failed_count: num(t.failed_count ?? t.failedCount),
    cancelled_count: num(t.cancelled_count ?? t.cancelledCount),
    avg_latency_ms: num(t.avg_latency_ms ?? t.avgLatencyMs),
    avg_ttft_ms: num(t.avg_ttft_ms ?? t.avgTtftMs),
    avg_tokens_per_second: num(t.avg_tokens_per_second ?? t.avgTokensPerSecond),
    cache_hit_rate: cacheHitRate,
  };
}

function breakdownFromUnknown(raw: unknown): ModelUsageBreakdownRow {
  const r = obj(raw);
  const inputTokens = num(r.input_tokens ?? r.inputTokens);
  const cachedInputTokens = num(r.cached_input_tokens ?? r.cachedInputTokens);
  const explicitHitRate = r.cache_hit_rate ?? r.cacheHitRate;
  const cacheHitRate =
    explicitHitRate != null ? num(explicitHitRate) : inputTokens > 0 ? Math.min(1, cachedInputTokens / inputTokens) : 0;
  return {
    provider_code: String(r.provider_code ?? r.providerCode ?? ''),
    model_api_id: String(r.model_api_id ?? r.modelApiId ?? ''),
    model_display_name: String(r.model_display_name ?? r.modelDisplayName ?? ''),
    agent_id: String(r.agent_id ?? r.agentId ?? ''),
    agent_key: String(r.agent_key ?? r.agentKey ?? ''),
    call_count: num(r.call_count ?? r.callCount),
    failed_count: num(r.failed_count ?? r.failedCount),
    input_tokens: inputTokens,
    output_tokens: num(r.output_tokens ?? r.outputTokens),
    cached_input_tokens: cachedInputTokens,
    cache_write_tokens: num(r.cache_write_tokens ?? r.cacheWriteTokens),
    total_tokens: num(r.total_tokens ?? r.totalTokens),
    total_cost_micro_usd: num(r.total_cost_micro_usd ?? r.totalCostMicroUsd),
    avg_latency_ms: num(r.avg_latency_ms ?? r.avgLatencyMs),
    avg_ttft_ms: num(r.avg_ttft_ms ?? r.avgTtftMs),
    avg_tokens_per_second: num(r.avg_tokens_per_second ?? r.avgTokensPerSecond),
    success_rate: num(r.success_rate ?? r.successRate),
    cache_hit_rate: cacheHitRate,
  };
}

export function tokenEventFromUnknown(raw: unknown): ModelTokenUsageEvent {
  const e = obj(raw);
  const metadataJson = String(e.metadata_json ?? e.metadataJson ?? '');
  return {
    id: String(e.id ?? ''),
    occurred_at: String(e.occurred_at ?? e.occurredAt ?? ''),
    date_key: String(e.date_key ?? e.dateKey ?? ''),
    hour_key: String(e.hour_key ?? e.hourKey ?? ''),
    user_id: String(e.user_id ?? e.userId ?? ''),
    team_id: String(e.team_id ?? e.teamId ?? ''),
    request_id: String(e.request_id ?? e.requestId ?? ''),
    agent_id: String(e.agent_id ?? e.agentId ?? ''),
    agent_key: String(e.agent_key ?? e.agentKey ?? ''),
    agent_name: String(e.agent_name ?? e.agentName ?? ''),
    session_title: String(e.session_title ?? e.sessionTitle ?? ''),
    team_name: String(e.team_name ?? e.teamName ?? ''),
    session_id: String(e.session_id ?? e.sessionId ?? ''),
    message_id: String(e.message_id ?? e.messageId ?? ''),
    provider_code: String(e.provider_code ?? e.providerCode ?? ''),
    provider_type: String(e.provider_type ?? e.providerType ?? ''),
    provider_display_name: String(e.provider_display_name ?? e.providerDisplayName ?? ''),
    model_api_id: String(e.model_api_id ?? e.modelApiId ?? ''),
    model_display_name: String(e.model_display_name ?? e.modelDisplayName ?? ''),
    model_category_json: String(e.model_category_json ?? e.modelCategoryJson ?? ''),
    usage_kind: String(e.usage_kind ?? e.usageKind ?? ''),
    call_count: num(e.call_count ?? e.callCount),
    input_tokens: num(e.input_tokens ?? e.inputTokens),
    output_tokens: num(e.output_tokens ?? e.outputTokens),
    cached_input_tokens: optNum(e.cached_input_tokens, e.cachedInputTokens),
    cache_write_tokens: optNum(e.cache_write_tokens, e.cacheWriteTokens),
    reasoning_tokens: optNum(e.reasoning_tokens, e.reasoningTokens),
    embedding_tokens: optNum(e.embedding_tokens, e.embeddingTokens),
    total_tokens: num(e.total_tokens ?? e.totalTokens),
    input_price_micro_usd_per_1k: optNum(e.input_price_micro_usd_per_1k, e.inputPriceMicroUsdPer1k),
    output_price_micro_usd_per_1k: optNum(e.output_price_micro_usd_per_1k, e.outputPriceMicroUsdPer1k),
    cached_input_price_micro_usd_per_1k: optNum(e.cached_input_price_micro_usd_per_1k, e.cachedInputPriceMicroUsdPer1k),
    reasoning_price_micro_usd_per_1k: optNum(e.reasoning_price_micro_usd_per_1k, e.reasoningPriceMicroUsdPer1k),
    embedding_price_micro_usd_per_1k: optNum(e.embedding_price_micro_usd_per_1k, e.embeddingPriceMicroUsdPer1k),
    input_cost_micro_usd: optNum(e.input_cost_micro_usd, e.inputCostMicroUsd),
    output_cost_micro_usd: optNum(e.output_cost_micro_usd, e.outputCostMicroUsd),
    cached_input_cost_micro_usd: optNum(e.cached_input_cost_micro_usd, e.cachedInputCostMicroUsd),
    cache_write_cost_micro_usd: optNum(e.cache_write_cost_micro_usd, e.cacheWriteCostMicroUsd),
    reasoning_cost_micro_usd: optNum(e.reasoning_cost_micro_usd, e.reasoningCostMicroUsd),
    embedding_cost_micro_usd: optNum(e.embedding_cost_micro_usd, e.embeddingCostMicroUsd),
    total_cost_micro_usd: num(e.total_cost_micro_usd ?? e.totalCostMicroUsd),
    latency_ms: num(e.latency_ms ?? e.latencyMs),
    time_to_first_token_ms: optNum(e.time_to_first_token_ms, e.timeToFirstTokenMs),
    tokens_per_second: num(e.tokens_per_second ?? e.tokensPerSecond),
    status: String(e.status ?? ''),
    error_code: String(e.error_code ?? e.errorCode ?? ''),
    error_message: String(e.error_message ?? e.errorMessage ?? ''),
    retry_count: optNum(e.retry_count, e.retryCount),
    prompt_mode: String(e.prompt_mode ?? e.promptMode ?? ''),
    max_output_tokens: num(e.max_output_tokens ?? e.maxOutputTokens),
    context_window_k: num(e.context_window_k ?? e.contextWindowK),
    stream_enabled: Boolean(e.stream_enabled ?? e.streamEnabled),
    metadata_json: metadataJson,
    effort: effortFromMetadataJson(metadataJson),
    cost_status: String(e.cost_status ?? e.costStatus ?? '') || costStatusFromMetadataJson(metadataJson) || undefined,
    created_at: String(e.created_at ?? e.createdAt ?? ''),
  };
}

function providerQuotaFromUnknown(raw: unknown): ProviderQuotaSnapshot | undefined {
  if (!raw || typeof raw !== 'object') return undefined;
  const q = obj(raw);
  const rawBuckets = Array.isArray(q.buckets) ? q.buckets : [];
  const buckets: ProviderQuotaBucket[] = rawBuckets.map((entry) => {
    const b = obj(entry);
    return {
      id: String(b.id ?? ''),
      group: String(b.group ?? ''),
      window: String(b.window ?? ''),
      remainingFraction: optNum(b.remaining_fraction, b.remainingFraction),
      remainingAmount: optNum(b.remaining_amount, b.remainingAmount),
      resetAt: String(b.reset_at ?? b.resetAt ?? '') || undefined,
      disabled: Boolean(b.disabled),
    };
  });
  return {
    provider: String(q.provider ?? '') || undefined,
    observedAt: String(q.observed_at ?? q.observedAt ?? ''),
    stale: Boolean(q.stale),
    refreshing: Boolean(q.refreshing),
    buckets,
  };
}

function overviewToLegacy(body: unknown): ModelUsageOverview {
  const o = obj(body);
  const rangeRaw = o.range_summary ?? o.rangeSummary;
  const trendsRaw = o.trends;
  const topModelsRaw = o.top_models ?? o.topModels;
  const topAgentsRaw = o.top_agents ?? o.topAgents;
  const anomaliesRaw = o.anomalies;
  const inefficientRaw = o.inefficient_models ?? o.inefficientModels;

  const dashRaw = o.quota_dashboard ?? o.quotaDashboard;
  const dash = obj(dashRaw);

  return {
    today: summaryFromUnknown(o.today),
    yesterday: summaryFromUnknown(o.yesterday),
    month: summaryFromUnknown(o.month),
    range: summaryFromUnknown(rangeRaw),
    trends: Array.isArray(trendsRaw) ? trendsRaw.map(trendFromUnknown) : [],
    top_models: Array.isArray(topModelsRaw) ? topModelsRaw.map(breakdownFromUnknown) : [],
    top_agents: Array.isArray(topAgentsRaw) ? topAgentsRaw.map(breakdownFromUnknown) : [],
    anomalies: Array.isArray(anomaliesRaw) ? anomaliesRaw.map(tokenEventFromUnknown) : [],
    inefficient_models: Array.isArray(inefficientRaw)
      ? inefficientRaw.map((raw: unknown) => {
          const m = obj(raw);
          return {
            provider_code: String(m.provider_code ?? m.providerCode ?? ''),
            model_api_id: String(m.model_api_id ?? m.modelApiId ?? ''),
            model_display_name: String(m.model_display_name ?? m.modelDisplayName ?? ''),
            call_count: num(m.call_count ?? m.callCount),
            total_tokens: num(m.total_tokens ?? m.totalTokens),
            total_cost_micro_usd: num(m.total_cost_micro_usd ?? m.totalCostMicroUsd),
            avg_latency_ms: num(m.avg_latency_ms ?? m.avgLatencyMs),
            avg_tokens_per_second: num(m.avg_tokens_per_second ?? m.avgTokensPerSecond),
            success_rate: num(m.success_rate ?? m.successRate),
            flags: Array.isArray(m.flags) ? m.flags.map((f) => String(f)) : [],
          };
        })
      : [],
    quota_dashboard: dashRaw
      ? {
          configured_count: num(dash.configured_count ?? dash.configuredCount),
          total_cap_micro_usd: num(dash.total_cap_micro_usd ?? dash.totalCapMicroUsd),
          total_spent_micro_usd: num(dash.total_spent_micro_usd ?? dash.totalSpentMicroUsd),
          max_utilization_ratio: num(dash.max_utilization_ratio ?? dash.maxUtilizationRatio),
        }
      : undefined,
    antigravity_quota: providerQuotaFromUnknown(o.antigravity_quota ?? o.antigravityQuota),
  };
}

function queryToKratos(q: ModelUsageQuery): KUsageQuery {
  const out: KUsageQuery = {
    range: q.range,
    startDate: q.start_date,
    endDate: q.end_date,
    providerCode: q.provider_code,
    modelApiId: q.model_api_id,
    agentId: q.agent_id,
    sessionId: q.session_id?.trim() || undefined,
    status: q.status,
    limit: q.limit,
    offset: q.offset,
    granularity: q.granularity,
    teamId: q.team_id?.trim() || undefined,
    usageKind: q.usage_kind?.trim() || undefined,
    effort: q.effort?.trim() || undefined,
  };
  if (q.team_id?.trim()) out.teamId = q.team_id.trim();
  if (q.usage_kind?.trim()) out.usageKind = q.usage_kind.trim();
  return out;
}

/** `POST /v1/usage/token-events`：与 `api/kratos/usage/v1/usage.pb.go` 中 `TokenUsageEvent` 的 `json:"…"` 键一致。 */
function usageTokenEventIngestBody(e: ModelTokenUsageEvent): Record<string, unknown> {
  const out: Record<string, unknown> = {
    id: e.id,
    agent_id: e.agent_id,
    agent_key: e.agent_key,
    session_id: e.session_id,
    message_id: e.message_id,
    provider_code: e.provider_code,
    provider_type: e.provider_type,
    provider_display_name: e.provider_display_name,
    model_api_id: e.model_api_id,
    model_display_name: e.model_display_name,
    call_count: Math.trunc(e.call_count),
    input_tokens: Math.trunc(e.input_tokens),
    output_tokens: Math.trunc(e.output_tokens),
    total_tokens: Math.trunc(e.total_tokens),
    total_cost_micro_usd: Math.round(Number(e.total_cost_micro_usd)),
    latency_ms: Math.trunc(e.latency_ms),
    tokens_per_second: Number(e.tokens_per_second),
    status: e.status,
    error_message: e.error_message ?? '',
    prompt_mode: e.prompt_mode,
    max_output_tokens: Math.trunc(e.max_output_tokens),
    context_window_k: Math.trunc(e.context_window_k),
    stream_enabled: Boolean(e.stream_enabled),
  };
  if (e.occurred_at) {
    out.occurred_at = e.occurred_at;
  }
  if (e.date_key) {
    out.date_key = e.date_key;
  }
  if (e.hour_key) {
    out.hour_key = e.hour_key;
  }
  if (e.workspace_id) {
    out.workspace_id = e.workspace_id;
  }
  if (e.user_id) {
    out.user_id = e.user_id;
  }
  if (e.team_id) {
    out.team_id = e.team_id;
  }
  if (e.request_id) {
    out.request_id = e.request_id;
  }
  if (e.model_category_json) {
    out.model_category_json = e.model_category_json;
  }
  if (e.usage_kind) {
    out.usage_kind = e.usage_kind;
  }
  if (e.cached_input_tokens !== undefined) {
    out.cached_input_tokens = Math.trunc(e.cached_input_tokens);
  }
  if (e.reasoning_tokens !== undefined) {
    out.reasoning_tokens = Math.trunc(e.reasoning_tokens);
  }
  if (e.embedding_tokens !== undefined) {
    out.embedding_tokens = Math.trunc(e.embedding_tokens);
  }
  if (e.input_price_micro_usd_per_1k !== undefined) {
    out.input_price_micro_usd_per_1k = Math.round(e.input_price_micro_usd_per_1k);
  }
  if (e.output_price_micro_usd_per_1k !== undefined) {
    out.output_price_micro_usd_per_1k = Math.round(e.output_price_micro_usd_per_1k);
  }
  if (e.cached_input_price_micro_usd_per_1k !== undefined) {
    out.cached_input_price_micro_usd_per_1k = Math.round(e.cached_input_price_micro_usd_per_1k);
  }
  if (e.reasoning_price_micro_usd_per_1k !== undefined) {
    out.reasoning_price_micro_usd_per_1k = Math.round(e.reasoning_price_micro_usd_per_1k);
  }
  if (e.embedding_price_micro_usd_per_1k !== undefined) {
    out.embedding_price_micro_usd_per_1k = Math.round(e.embedding_price_micro_usd_per_1k);
  }
  if (e.input_cost_micro_usd !== undefined) {
    out.input_cost_micro_usd = Math.round(e.input_cost_micro_usd);
  }
  if (e.output_cost_micro_usd !== undefined) {
    out.output_cost_micro_usd = Math.round(e.output_cost_micro_usd);
  }
  if (e.cached_input_cost_micro_usd !== undefined) {
    out.cached_input_cost_micro_usd = Math.round(e.cached_input_cost_micro_usd);
  }
  if (e.reasoning_cost_micro_usd !== undefined) {
    out.reasoning_cost_micro_usd = Math.round(e.reasoning_cost_micro_usd);
  }
  if (e.embedding_cost_micro_usd !== undefined) {
    out.embedding_cost_micro_usd = Math.round(e.embedding_cost_micro_usd);
  }
  if (e.time_to_first_token_ms !== undefined) {
    out.time_to_first_token_ms = Math.trunc(e.time_to_first_token_ms);
  }
  if (e.error_code) {
    out.error_code = e.error_code;
  }
  if (e.retry_count !== undefined) {
    out.retry_count = Math.trunc(e.retry_count);
  }
  if (e.metadata_json) {
    out.metadata_json = e.metadata_json;
  }
  if (e.created_at) {
    out.created_at = e.created_at;
  }
  return out;
}

export async function getModelUsageOverview(
  query: ModelUsageQuery = {},
  options?: { skipErrorNotify?: boolean },
): Promise<ModelUsageOverview> {
  const client = options?.skipErrorNotify ? createUsageService(options) : usage;
  const raw = await client.GetUsageOverview(queryToKratos(query));
  return overviewToLegacy(raw);
}

/** 按模型汇总的用量（花费从高到低，接口最多 200 行）。 */
export async function listTopModelUsage(query: ModelUsageQuery = {}): Promise<ModelUsageBreakdownRow[]> {
  const raw = await usage.ListTopModels(queryToKratos(query));
  return (raw.items ?? []).map(breakdownFromUnknown);
}

/** 按 Agent 汇总的用量（花费从高到低，接口最多 200 行）。 */
export async function listTopAgentUsage(query: ModelUsageQuery = {}): Promise<ModelUsageBreakdownRow[]> {
  const raw = await usage.ListTopAgents(queryToKratos(query));
  return (raw.items ?? []).map(breakdownFromUnknown);
}

export async function listModelUsageTrends(query: ModelUsageQuery = {}): Promise<ModelUsageTrendPoint[]> {
  const raw = (await usage.ListUsageTrends(queryToKratos(query))) as ListUsageTrendsResponse;
  const items = raw.items ?? [];
  return items.map((t: KTrend) => trendFromUnknown(t as unknown as Record<string, unknown>));
}

export async function listModelUsageEvents(query: ModelUsageQuery = {}): Promise<ModelUsageEventsResult> {
  const raw = (await usage.ListUsageEvents(queryToKratos(query))) as ListUsageEventsResponse;
  let items = (raw.items ?? []).map((e: KEvent) => tokenEventFromUnknown(e as unknown as Record<string, unknown>));
  const msgFilter = query.message_id?.trim();
  if (msgFilter) {
    items = items.filter((item) => item.message_id === msgFilter);
  }
  const total = msgFilter ? items.length : typeof raw.total === 'number' ? raw.total : items.length;
  return { items, total };
}

/** Persists one usage row + session counters + daily rollup (`usage/v1` ingest). */
export async function exportUsageEventsCsv(query: ModelUsageQuery = {}): Promise<string> {
  const raw = await usage.ExportUsageEvents(queryToKratos(query));
  return String((raw as { csv?: string }).csv ?? '');
}

export async function recordModelTokenUsageEvent(e: ModelTokenUsageEvent): Promise<ModelTokenUsageEvent> {
  const { data } = await kratosApi.post<unknown>('/v1/usage/token-events', usageTokenEventIngestBody(e), {
    headers: { 'Content-Type': 'application/json' },
  });
  return tokenEventFromUnknown(data);
}

export async function purgeUsageEvents(retainDays: number): Promise<{ deleted_count: number }> {
  const raw = await usage.PurgeUsageEvents({ retainDays });
  return {
    deleted_count: num((raw as Record<string, unknown>).deletedCount ?? (raw as Record<string, unknown>).deleted_count),
  };
}

/**
 * listAllModelsBreakdown —— 全模型消耗总览表的服务端分页查询。
 * 与 listTopModels (top-N capped) 不同：支持 LIKE 搜索 + 动态排序 + 分页。
 * 后端通过 GET /v1/usage/all-models-breakdown 实现。
 */
export async function listAllModelsBreakdown(query: AllModelsBreakdownQuery = {}): Promise<AllModelsBreakdownResult> {
  const req: KBreakdownReq = {
    range: query.range,
    startDate: query.start_date,
    endDate: query.end_date,
    providerCode: query.provider_code,
    search: query.search,
    sortField: query.sort_field,
    sortDir: query.sort_dir,
    page: query.page,
    pageSize: query.page_size,
  };
  const raw = (await usage.ListAllModelsBreakdown(req)) as KBreakdownResp;
  const items = Array.isArray(raw.items) ? raw.items.map(breakdownFromUnknown) : [];
  return {
    items,
    total: num(raw.total),
    page: num(raw.page),
    page_size: num(raw.pageSize),
  };
}

/**
 * `GET /v1/usage/cache-hit-ratio-stats` —— 29-token §9.3 prompt 缓存命中率聚合
 * （全局 (provider, model) 粒度，平台级门禁：非管理员/系统调用者会 403）。
 */
export async function getCacheHitRatioStats(windowHours = 1): Promise<CacheHitRatioStat[]> {
  const raw = await usage.GetCacheHitRatioStats({ windowHours });
  const items = Array.isArray(raw.stats) ? raw.stats : [];
  return items.map((s) => {
    const r = obj(s);
    return {
      provider: String(r.provider ?? ''),
      model: String(r.model ?? ''),
      samples: num(r.samples),
      prompt_tokens: num(r.prompt_tokens ?? r.promptTokens),
      cached_tokens: num(r.cached_tokens ?? r.cachedTokens),
      weighted_ratio: num(r.weighted_ratio ?? r.weightedRatio),
      p50_ratio: num(r.p50_ratio ?? r.p50Ratio),
    };
  });
}
