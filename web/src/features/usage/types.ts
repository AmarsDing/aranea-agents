/**
 * 模型用量 UI / `usage/v1` 映射后的 snake_case 形状（与网关 JSON `*_micro_*` 命名对齐）。
 * 勿再经由单一巨型遗留 facade —— 已迁入各 `features/<domain>/api`。
 */

export type ModelUsageQuery = {
  range?: string;
  start_date?: string;
  end_date?: string;
  provider_code?: string;
  model_api_id?: string;
  agent_id?: string;
  team_id?: string;
  session_id?: string;
  message_id?: string;
  usage_kind?: string;
  status?: string;
  limit?: number;
  offset?: number;
  /** "" | "day" | "hour" — hour uses model_token_usage_hourly */
  granularity?: string;
  /** LBG-6：metadata_json["effort"] 精确过滤（off/low/medium/high/max） */
  effort?: string;
};

export type ModelUsageEventsResult = {
  items: ModelTokenUsageEvent[];
  total: number;
};

export type ModelUsageSummary = {
  call_count: number;
  request_count: number;
  success_count: number;
  failed_count: number;
  cancelled_count: number;
  input_tokens: number;
  output_tokens: number;
  cached_input_tokens?: number;
  cache_write_tokens?: number;
  reasoning_tokens?: number;
  embedding_tokens?: number;
  total_tokens: number;
  total_cost_micro_usd: number;
  avg_latency_ms: number;
  avg_ttft_ms?: number;
  avg_tokens_per_second: number;
  success_rate: number;
  cache_hit_rate?: number;
};

export type ModelUsageTrendPoint = {
  date_key: string;
  call_count: number;
  input_tokens: number;
  output_tokens: number;
  cached_input_tokens?: number;
  cache_write_tokens?: number;
  total_tokens: number;
  total_cost_micro_usd: number;
  success_count: number;
  failed_count: number;
  cancelled_count: number;
  avg_latency_ms: number;
  avg_ttft_ms?: number;
  avg_tokens_per_second: number;
  cache_hit_rate?: number;
};

export type ModelUsageBreakdownRow = {
  provider_code: string;
  model_api_id: string;
  model_display_name: string;
  agent_id: string;
  agent_key: string;
  call_count: number;
  failed_count?: number;
  input_tokens: number;
  output_tokens: number;
  cached_input_tokens?: number;
  cache_write_tokens?: number;
  total_tokens: number;
  total_cost_micro_usd: number;
  avg_latency_ms: number;
  avg_ttft_ms?: number;
  avg_tokens_per_second: number;
  success_rate: number;
  cache_hit_rate?: number;
};

export type ModelTokenUsageEvent = {
  id: string;
  occurred_at: string;
  /** RFC3339; ingest defaults filled server-side when omitted */
  date_key?: string;
  hour_key?: string;
  workspace_id?: string;
  user_id?: string;
  team_id?: string;
  agent_id: string;
  agent_key: string;
  /** 名称解析（列表查询填充；实体已删除时为空，前端回退显示 ID/key） */
  agent_name?: string;
  session_title?: string;
  team_name?: string;
  session_id: string;
  message_id: string;
  request_id?: string;
  provider_code: string;
  provider_type: string;
  provider_display_name: string;
  model_api_id: string;
  model_display_name: string;
  model_category_json?: string;
  usage_kind?: string;
  call_count: number;
  input_tokens: number;
  output_tokens: number;
  cached_input_tokens?: number;
  cache_write_tokens?: number;
  reasoning_tokens?: number;
  embedding_tokens?: number;
  total_tokens: number;
  input_price_micro_usd_per_1k?: number;
  output_price_micro_usd_per_1k?: number;
  cached_input_price_micro_usd_per_1k?: number;
  reasoning_price_micro_usd_per_1k?: number;
  embedding_price_micro_usd_per_1k?: number;
  input_cost_micro_usd?: number;
  output_cost_micro_usd?: number;
  cached_input_cost_micro_usd?: number;
  cache_write_cost_micro_usd?: number;
  reasoning_cost_micro_usd?: number;
  embedding_cost_micro_usd?: number;
  total_cost_micro_usd: number;
  latency_ms: number;
  time_to_first_token_ms?: number;
  tokens_per_second: number;
  status: string;
  error_code?: string;
  error_message: string;
  retry_count?: number;
  prompt_mode: string;
  max_output_tokens: number;
  context_window_k: number;
  stream_enabled: boolean;
  metadata_json?: string;
  /** LBG-6：从 metadata_json["effort"] 解析的思考强度档位；未记录时为空 */
  effort?: string;
  /** P2-2：从 metadata_json["cost_status"] 或顶层字段解析的计费状态（如 no_pricing） */
  cost_status?: string;
  created_at?: string;
};

export type UsageQuotaDashboard = {
  configured_count: number;
  total_cap_micro_usd: number;
  total_spent_micro_usd: number;
  max_utilization_ratio: number;
};

export type ProviderQuotaBucket = {
  id: string;
  group: string;
  window: string;
  remainingFraction?: number;
  remainingAmount?: number;
  resetAt?: string;
  disabled?: boolean;
};

export type ProviderQuotaSnapshot = {
  provider?: string;
  observedAt: string;
  stale?: boolean;
  refreshing?: boolean;
  buckets: ProviderQuotaBucket[];
};

export type BudgetAlert = {
  id: string;
  scope_type: string;
  scope_id: string;
  alert_ratio: number;
  enabled: boolean;
  last_fired_at?: string;
  created_at?: string;
  updated_at?: string;
};

export type UsageModelInsight = {
  provider_code: string;
  model_api_id: string;
  model_display_name: string;
  call_count: number;
  total_tokens: number;
  total_cost_micro_usd: number;
  avg_latency_ms: number;
  avg_tokens_per_second: number;
  success_rate: number;
  flags: string[];
};

export type ModelUsageOverview = {
  today: ModelUsageSummary;
  yesterday: ModelUsageSummary;
  month: ModelUsageSummary;
  range: ModelUsageSummary;
  trends: ModelUsageTrendPoint[];
  top_models: ModelUsageBreakdownRow[];
  top_agents: ModelUsageBreakdownRow[];
  anomalies: ModelTokenUsageEvent[];
  quota_dashboard?: UsageQuotaDashboard;
  antigravity_quota?: ProviderQuotaSnapshot;
  inefficient_models?: UsageModelInsight[];
};

// AllModelsBreakdownQuery 是全模型消耗总览表的查询参数（snake_case）。
// 与 ModelUsageQuery 不同：支持服务端分页/搜索/动态排序，专为前端 QTable 分页 UI 设计。
export type AllModelsBreakdownQuery = {
  range?: string; // today | 7d | 30d | month
  start_date?: string; // YYYY-MM-DD 显式覆盖
  end_date?: string; // YYYY-MM-DD 显式覆盖
  provider_code?: string; // 可选 provider 过滤（精确匹配）
  search?: string; // 可选 LIKE 搜索（provider_code + model_api_id）
  sort_field?: string; // call_count | total_tokens | total_cost_micro_usd | success_rate | avg_latency_ms
  sort_dir?: string; // asc | desc
  page?: number; // 1-based
  page_size?: number; // 默认 20，最大 100
};

export type AllModelsBreakdownResult = {
  items: ModelUsageBreakdownRow[];
  total: number;
  page: number;
  page_size: number;
};

/**
 * 单组 (provider, model) 的 prompt 缓存命中率聚合（29-token §9.3）。
 * 仅统计 prompt_tokens >= 1024（provider 最小可缓存长度）的轮次。
 */
export type CacheHitRatioStat = {
  provider: string;
  model: string;
  samples: number;
  prompt_tokens: number;
  cached_tokens: number;
  /** cached/prompt 加权值——仅诊断用（压缩离群轮次会主导它）。 */
  weighted_ratio: number;
  /** 单轮命中率中位数——llm.cache_hit_ratio_low 告警以此为键。 */
  p50_ratio: number;
};

/* ---------------- 概览页·注意力队列（attention board） ---------------- */

/** 注意力条目的严重度（与语义色一一对应）。 */
export type AttentionSeverity = 'critical' | 'warning' | 'info';

/** 注意力队列分栏。 */
export type AttentionLane = 'alerts' | 'failed_runs' | 'call_errors' | 'backlog';

export type AttentionItem = {
  id: string;
  lane: AttentionLane;
  severity: AttentionSeverity;
  /** 主体名（告警名 / 任务名 / Agent 名 / 模型名）。 */
  title: string;
  /** 触发值或错误摘要（已截断）。 */
  detail: string;
  /** ISO 时间戳；用于 age 展示。 */
  occurred_at: string;
  /** 下钻路由（vue-router LocationRaw）；无合适落点则为空（不渲染箭头）。 */
  to?: { path: string; query?: Record<string, string> };
};

export type AttentionLaneState = {
  lane: AttentionLane;
  status: 'loading' | 'ready' | 'partial' | 'unavailable';
  items: AttentionItem[];
  /** 分栏计数徽标（可能与 items.length 不同，如聚合计数或未截断总数）。 */
  count: number;
};

export type AttentionBoard = {
  lanes: AttentionLaneState[];
  /** 全页裁决：critical→红、warning→琥珀、ok→绿。 */
  worstSeverity: 'critical' | 'warning' | 'ok' | 'unknown';
  incomplete: boolean;
  /** 裁决横幅上的分项计数（按 lane）。 */
  counts: Record<AttentionLane, number>;
  /** 各数据源最新一次成功拉取时间（ISO）。 */
  updatedAt: string;
};

/** Anomaly / 失败调用视为异常的状态集合（排除用户主动取消）。 */
export const ATTENTION_ERROR_STATUSES = new Set(['failed', 'error', 'timeout']);
