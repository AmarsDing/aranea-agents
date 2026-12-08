import type { ModelUsageBreakdownRow, ModelUsageSummary, ModelUsageTrendPoint } from './types';

export type HeatmapMetric = 'tokens' | 'calls' | 'cost' | 'cache_hit_rate';

export interface HeatmapCell {
  dateKey: string;
  weekIndex: number;
  /** 0 = Mon .. 6 = Sun */
  dayOfWeek: number;
  /** False for future trailing padding cells after today. */
  inWindow: boolean;
  isToday: boolean;
  value: number;
  level: 0 | 1 | 2 | 3 | 4;
  calls: number;
  failed: number;
  tokens: number;
  inputTokens: number;
  outputTokens: number;
  cachedInputTokens: number;
  cacheWriteTokens: number;
  costMicroUsd: number;
  cacheHitRate: number;
  avgLatencyMs: number;
  avgTtftMs: number;
  avgTps: number;
}

export interface HeatmapMonthLabel {
  weekIndex: number;
  month: number; // 1..12
  year: number;
}

export interface UsageHeatmapData {
  weeks: number;
  startDate: string;
  endDate: string;
  cells: HeatmapCell[];
  columns: HeatmapCell[][];
  monthLabels: HeatmapMonthLabel[];
  totalTokens: number;
  totalCalls: number;
  totalFailed: number;
  totalCostMicroUsd: number;
  totalInputTokens: number;
  totalCachedTokens: number;
  overallCacheHitRate: number;
  activeDays: number;
}

export interface TokenBreakdown {
  freshInput: number;
  output: number;
  cacheWrite: number;
  cacheRead: number;
  reasoning: number;
  embedding: number;
  total: number;
  inputTotal: number;
  cacheHitRate: number;
}

export interface ProviderBreakdownRow {
  provider_code: string;
  model_count: number;
  call_count: number;
  failed_count: number;
  input_tokens: number;
  output_tokens: number;
  cached_input_tokens: number;
  cache_write_tokens: number;
  total_tokens: number;
  total_cost_micro_usd: number;
  avg_latency_ms: number;
  avg_ttft_ms: number;
  avg_tokens_per_second: number;
  success_rate: number;
  cache_hit_rate: number;
}

function pad2(n: number): string {
  return String(n).padStart(2, '0');
}

export function formatUtcDateKey(date: Date): string {
  return `${date.getUTCFullYear()}-${pad2(date.getUTCMonth() + 1)}-${pad2(date.getUTCDate())}`;
}

export function parseUtcDateKey(key: string): Date | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(key.trim());
  if (!m) return null;
  const y = Number(m[1]);
  const mo = Number(m[2]) - 1;
  const d = Number(m[3]);
  const dt = new Date(Date.UTC(y, mo, d));
  return Number.isNaN(dt.getTime()) ? null : dt;
}

/** 0 = Monday .. 6 = Sunday (ISO weekday - 1). */
function mondayIndex(date: Date): number {
  return (date.getUTCDay() + 6) % 7;
}

function metricValueOf(point: ModelUsageTrendPoint | undefined, metric: HeatmapMetric): number {
  if (!point) return 0;
  switch (metric) {
    case 'calls':
      return point.call_count ?? 0;
    case 'cost':
      return (point.total_cost_micro_usd ?? 0) / 1_000_000;
    case 'cache_hit_rate':
      return point.input_tokens > 0 ? Math.min(1, Math.max(0, point.cache_hit_rate ?? 0)) : 0;
    case 'tokens':
    default:
      return point.total_tokens ?? 0;
  }
}

function quantile(sortedAsc: number[], q: number): number {
  if (sortedAsc.length === 0) return 0;
  const idx = Math.min(sortedAsc.length - 1, Math.max(0, Math.floor((sortedAsc.length - 1) * q)));
  return sortedAsc[idx] ?? 0;
}

function classifyLevel(value: number, metric: HeatmapMetric, thresholds: [number, number, number]): 0 | 1 | 2 | 3 | 4 {
  if (!Number.isFinite(value) || value <= 0) return 0;
  if (metric === 'cache_hit_rate') {
    if (value < 0.25) return 1;
    if (value < 0.5) return 2;
    if (value < 0.75) return 3;
    return 4;
  }
  const [t1, t2, t3] = thresholds;
  if (value <= t1) return 1;
  if (value <= t2) return 2;
  if (value <= t3) return 3;
  return 4;
}

/**
 * Builds a CC Switch–style 53-week (Monday–Sunday) usage heatmap matrix.
 * Uses UTC dates to align directly with backend `date_key` (`YYYY-MM-DD` UTC).
 */
export function buildUsageHeatmap(
  points: ModelUsageTrendPoint[],
  metric: HeatmapMetric,
  endDate: Date = new Date(),
  weeks = 53,
): UsageHeatmapData {
  const safeWeeks = Math.max(4, Math.min(104, Math.trunc(weeks)));
  const todayUtc = new Date(Date.UTC(endDate.getUTCFullYear(), endDate.getUTCMonth(), endDate.getUTCDate()));
  const todayKey = formatUtcDateKey(todayUtc);
  const todayDow = mondayIndex(todayUtc);
  // End of final week column (Sunday of current week)
  const endSunday = new Date(todayUtc.getTime() + (6 - todayDow) * 86_400_000);
  // Start Monday of week 0
  const startMonday = new Date(endSunday.getTime() - (safeWeeks * 7 - 1) * 86_400_000);

  const byDate = new Map<string, ModelUsageTrendPoint>();
  for (const p of points) {
    if (p.date_key) byDate.set(p.date_key.slice(0, 10), p);
  }

  // Compute quartile thresholds across positive values within the visible window
  const positives: number[] = [];
  for (let i = 0; i < safeWeeks * 7; i++) {
    const dt = new Date(startMonday.getTime() + i * 86_400_000);
    if (dt.getTime() > todayUtc.getTime()) continue;
    const val = metricValueOf(byDate.get(formatUtcDateKey(dt)), metric);
    if (val > 0) positives.push(val);
  }
  positives.sort((a, b) => a - b);
  const thresholds: [number, number, number] = [
    quantile(positives, 0.25),
    quantile(positives, 0.5),
    quantile(positives, 0.75),
  ];

  const cells: HeatmapCell[] = [];
  const columns: HeatmapCell[][] = Array.from({ length: safeWeeks }, () => []);
  const monthLabels: HeatmapMonthLabel[] = [];
  let lastMonth = -1;
  let lastLabelWeek = -3;

  let totalTokens = 0;
  let totalCalls = 0;
  let totalFailed = 0;
  let totalCostMicroUsd = 0;
  let totalInputTokens = 0;
  let totalCachedTokens = 0;
  let activeDays = 0;

  for (let w = 0; w < safeWeeks; w++) {
    const weekStart = new Date(startMonday.getTime() + w * 7 * 86_400_000);
    const mo = weekStart.getUTCMonth() + 1;
    if (mo !== lastMonth) {
      if (w - lastLabelWeek >= 2) {
        monthLabels.push({ weekIndex: w, month: mo, year: weekStart.getUTCFullYear() });
        lastLabelWeek = w;
      }
      lastMonth = mo;
    }

    for (let d = 0; d < 7; d++) {
      const dt = new Date(startMonday.getTime() + (w * 7 + d) * 86_400_000);
      const dateKey = formatUtcDateKey(dt);
      const inWindow = dt.getTime() <= todayUtc.getTime();
      const pt = inWindow ? byDate.get(dateKey) : undefined;
      const val = inWindow ? metricValueOf(pt, metric) : 0;
      const level: 0 | 1 | 2 | 3 | 4 = inWindow ? classifyLevel(val, metric, thresholds) : 0;

      if (pt) {
        totalTokens += pt.total_tokens;
        totalCalls += pt.call_count;
        totalFailed += pt.failed_count;
        totalCostMicroUsd += pt.total_cost_micro_usd;
        totalInputTokens += pt.input_tokens;
        totalCachedTokens += pt.cached_input_tokens ?? 0;
        if (pt.call_count > 0 || pt.total_tokens > 0) activeDays += 1;
      }

      const cell: HeatmapCell = {
        dateKey,
        weekIndex: w,
        dayOfWeek: d,
        inWindow,
        isToday: dateKey === todayKey,
        value: val,
        level,
        calls: pt?.call_count ?? 0,
        failed: pt?.failed_count ?? 0,
        tokens: pt?.total_tokens ?? 0,
        inputTokens: pt?.input_tokens ?? 0,
        outputTokens: pt?.output_tokens ?? 0,
        cachedInputTokens: pt?.cached_input_tokens ?? 0,
        cacheWriteTokens: pt?.cache_write_tokens ?? 0,
        costMicroUsd: pt?.total_cost_micro_usd ?? 0,
        cacheHitRate: pt?.cache_hit_rate ?? 0,
        avgLatencyMs: pt?.avg_latency_ms ?? 0,
        avgTtftMs: pt?.avg_ttft_ms ?? 0,
        avgTps: pt?.avg_tokens_per_second ?? 0,
      };
      cells.push(cell);
      columns[w]!.push(cell);
    }
  }

  return {
    weeks: safeWeeks,
    startDate: formatUtcDateKey(startMonday),
    endDate: todayKey,
    cells,
    columns,
    monthLabels,
    totalTokens,
    totalCalls,
    totalFailed,
    totalCostMicroUsd,
    totalInputTokens,
    totalCachedTokens,
    overallCacheHitRate: totalInputTokens > 0 ? Math.min(1, totalCachedTokens / totalInputTokens) : 0,
    activeDays,
  };
}

/**
 * Computes aranea-agents normalized Token Breakdown.
 * Remember: `input_tokens` already includes `cached_input_tokens` and `cache_write_tokens`;
 * `output_tokens` already includes `reasoning_tokens`.
 */
export function computeTokenBreakdown(summary: ModelUsageSummary | null | undefined): TokenBreakdown {
  if (!summary) {
    return {
      freshInput: 0,
      output: 0,
      cacheWrite: 0,
      cacheRead: 0,
      reasoning: 0,
      embedding: 0,
      total: 0,
      inputTotal: 0,
      cacheHitRate: 0,
    };
  }
  const inputTotal = Math.max(0, summary.input_tokens ?? 0);
  const cacheRead = Math.min(inputTotal, Math.max(0, summary.cached_input_tokens ?? 0));
  const cacheWrite = Math.min(Math.max(0, inputTotal - cacheRead), Math.max(0, summary.cache_write_tokens ?? 0));
  const freshInput = Math.max(0, inputTotal - cacheRead - cacheWrite);
  const output = Math.max(0, summary.output_tokens ?? 0);
  const reasoning = Math.min(output, Math.max(0, summary.reasoning_tokens ?? 0));
  const embedding = Math.max(0, summary.embedding_tokens ?? 0);
  const total = Math.max(0, summary.total_tokens ?? inputTotal + output + embedding);
  const cacheHitRate = inputTotal > 0 ? Math.min(1, cacheRead / inputTotal) : 0;
  return {
    freshInput,
    output,
    cacheWrite,
    cacheRead,
    reasoning,
    embedding,
    total,
    inputTotal,
    cacheHitRate,
  };
}

/**
 * Aggregates model breakdown rows into per-provider rows (with weighted averages).
 */
export function aggregateProvidersFromModels(models: ModelUsageBreakdownRow[]): ProviderBreakdownRow[] {
  const map = new Map<
    string,
    {
      row: ProviderBreakdownRow;
      modelSet: Set<string>;
      successWeight: number;
      latencyWeight: number;
      ttftWeight: number;
      ttftSum: number;
      tpsWeight: number;
      tpsSum: number;
    }
  >();

  for (const m of models) {
    const code = (m.provider_code || '').trim() || '—';
    let entry = map.get(code);
    if (!entry) {
      entry = {
        row: {
          provider_code: code,
          model_count: 0,
          call_count: 0,
          failed_count: 0,
          input_tokens: 0,
          output_tokens: 0,
          cached_input_tokens: 0,
          cache_write_tokens: 0,
          total_tokens: 0,
          total_cost_micro_usd: 0,
          avg_latency_ms: 0,
          avg_ttft_ms: 0,
          avg_tokens_per_second: 0,
          success_rate: 0,
          cache_hit_rate: 0,
        },
        modelSet: new Set<string>(),
        successWeight: 0,
        latencyWeight: 0,
        ttftWeight: 0,
        ttftSum: 0,
        tpsWeight: 0,
        tpsSum: 0,
      };
      map.set(code, entry);
    }

    const calls = Math.max(0, m.call_count ?? 0);
    if (m.model_api_id) entry.modelSet.add(m.model_api_id);
    entry.row.call_count += calls;
    entry.row.failed_count += Math.max(0, m.failed_count ?? 0);
    entry.row.input_tokens += Math.max(0, m.input_tokens ?? 0);
    entry.row.output_tokens += Math.max(0, m.output_tokens ?? 0);
    entry.row.cached_input_tokens += Math.max(0, m.cached_input_tokens ?? 0);
    entry.row.cache_write_tokens += Math.max(0, m.cache_write_tokens ?? 0);
    entry.row.total_tokens += Math.max(0, m.total_tokens ?? 0);
    entry.row.total_cost_micro_usd += m.total_cost_micro_usd ?? 0;

    if (calls > 0) {
      entry.row.success_rate =
        (entry.row.success_rate * entry.successWeight + (m.success_rate ?? 0) * calls) / (entry.successWeight + calls);
      entry.successWeight += calls;

      if ((m.avg_latency_ms ?? 0) > 0) {
        entry.row.avg_latency_ms =
          (entry.row.avg_latency_ms * entry.latencyWeight + m.avg_latency_ms * calls) / (entry.latencyWeight + calls);
        entry.latencyWeight += calls;
      }
      const ttft = m.avg_ttft_ms ?? 0;
      if (ttft > 0) {
        entry.ttftSum += ttft * calls;
        entry.ttftWeight += calls;
      }
      if ((m.avg_tokens_per_second ?? 0) > 0) {
        entry.tpsSum += m.avg_tokens_per_second * calls;
        entry.tpsWeight += calls;
      }
    }
  }

  return Array.from(map.values())
    .map((e) => {
      e.row.model_count = e.modelSet.size;
      e.row.avg_ttft_ms = e.ttftWeight > 0 ? e.ttftSum / e.ttftWeight : 0;
      e.row.avg_tokens_per_second = e.tpsWeight > 0 ? e.tpsSum / e.tpsWeight : 0;
      e.row.cache_hit_rate = e.row.input_tokens > 0 ? Math.min(1, e.row.cached_input_tokens / e.row.input_tokens) : 0;
      return e.row;
    })
    .sort((a, b) => b.total_cost_micro_usd - a.total_cost_micro_usd || b.call_count - a.call_count);
}

/** Formats rate [0..1] like CC Switch ("96.3%", "100%", "0%", or "—"). */
export function formatRatePct(rate?: number | null, hasData = true): string {
  if (!hasData || rate == null || !Number.isFinite(rate)) return '—';
  const pct = Math.min(100, Math.max(0, rate * 100));
  if (pct === 0) return '0%';
  if (pct >= 99.95) return '100%';
  return `${pct.toFixed(1)}%`;
}

/** Formats generation speed like CC Switch ("≈37 tok/s" or "—"). */
export function formatApproxSpeed(tps?: number | null): string {
  if (!tps || !Number.isFinite(tps) || tps <= 0) return '—';
  if (tps >= 10) return `≈${Math.round(tps)} tok/s`;
  return `≈${tps.toFixed(1)} tok/s`;
}

/** Formats TTFT like CC Switch ("≈3.7s", "≈420ms", or "—"). */
export function formatApproxTtft(ms?: number | null): string {
  if (!ms || !Number.isFinite(ms) || ms <= 0) return '—';
  if (ms < 1000) return `≈${Math.round(ms)}ms`;
  return `≈${(ms / 1000).toFixed(1)}s`;
}

/** Formats large token counts cleanly across scales (<1k, k, w/K, M, B). */
export function formatTokenVolume(value?: number | null, locale = 'zh-CN'): string {
  const v = value ?? 0;
  if (!Number.isFinite(v) || v <= 0) return '0';
  if (v >= 1_000_000_000) return `${trimZeros(v / 1_000_000_000, 2)}B`;
  if (v >= 1_000_000) return `${trimZeros(v / 1_000_000, 2)}M`;
  if (locale.startsWith('zh') && v >= 10_000) return `${trimZeros(v / 10_000, 2)}w`;
  if (v >= 1_000) return `${trimZeros(v / 1_000, 1)}k`;
  return String(Math.round(v));
}

function trimZeros(n: number, digits: number): string {
  return n.toFixed(digits).replace(/\.?0+$/, '');
}
