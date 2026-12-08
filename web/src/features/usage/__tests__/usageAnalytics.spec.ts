import { describe, expect, it } from 'vitest';
import type { ModelUsageBreakdownRow, ModelUsageSummary, ModelUsageTrendPoint } from '../types';
import {
  aggregateProvidersFromModels,
  buildUsageHeatmap,
  computeTokenBreakdown,
  formatApproxSpeed,
  formatApproxTtft,
  formatRatePct,
  formatTokenVolume,
} from '../usageAnalytics';

function makePoint(overrides: Partial<ModelUsageTrendPoint>): ModelUsageTrendPoint {
  return {
    date_key: '2026-12-01',
    call_count: 10,
    input_tokens: 1000,
    output_tokens: 200,
    cached_input_tokens: 600,
    cache_write_tokens: 100,
    total_tokens: 1200,
    total_cost_micro_usd: 5000,
    success_count: 10,
    failed_count: 0,
    cancelled_count: 0,
    avg_latency_ms: 500,
    avg_ttft_ms: 250,
    avg_tokens_per_second: 45,
    cache_hit_rate: 0.6,
    ...overrides,
  };
}

describe('usageAnalytics', () => {
  it('builds a 53x7 Monday-Sunday heatmap with intensity buckets and totals', () => {
    const endDate = new Date(Date.UTC(2026, 11, 7)); // Mon 2026-12-07
    const points: ModelUsageTrendPoint[] = [
      makePoint({ date_key: '2026-12-01', total_tokens: 100, call_count: 1, total_cost_micro_usd: 100 }),
      makePoint({ date_key: '2026-12-03', total_tokens: 500, call_count: 5, total_cost_micro_usd: 500 }),
      makePoint({ date_key: '2026-12-05', total_tokens: 2000, call_count: 20, total_cost_micro_usd: 2000 }),
      makePoint({
        date_key: '2026-12-07',
        total_tokens: 10000,
        call_count: 100,
        input_tokens: 8000,
        cached_input_tokens: 6400,
        cache_hit_rate: 0.8,
        total_cost_micro_usd: 10000,
      }),
    ];

    const hm = buildUsageHeatmap(points, 'tokens', endDate, 53);
    expect(hm.weeks).toBe(53);
    expect(hm.columns).toHaveLength(53);
    expect(hm.cells).toHaveLength(53 * 7);
    expect(hm.endDate).toBe('2026-12-07');
    expect(hm.activeDays).toBe(4);
    expect(hm.totalTokens).toBe(12600);
    expect(hm.totalCalls).toBe(126);
    expect(hm.totalCostMicroUsd).toBe(12600);

    const todayCell = hm.cells.find((c) => c.dateKey === '2026-12-07');
    expect(todayCell?.isToday).toBe(true);
    expect(todayCell?.inWindow).toBe(true);
    expect(todayCell?.level).toBe(4);

    // Future dates in the final week are marked out of window
    const futureCell = hm.cells.find((c) => c.dateKey === '2026-12-08');
    expect(futureCell?.inWindow).toBe(false);
    expect(futureCell?.level).toBe(0);

    // Cache hit rate metric uses fixed 25/50/75% bands
    const hmHit = buildUsageHeatmap(points, 'cache_hit_rate', endDate, 53);
    const hitToday = hmHit.cells.find((c) => c.dateKey === '2026-12-07');
    expect(hitToday?.level).toBe(4);
  });

  it('computes normalized token breakdown without double-counting cached or cache-write input', () => {
    const summary: ModelUsageSummary = {
      call_count: 10,
      request_count: 10,
      success_count: 9,
      failed_count: 1,
      cancelled_count: 0,
      input_tokens: 10_000,
      output_tokens: 2_000,
      cached_input_tokens: 6_000,
      cache_write_tokens: 1_500,
      reasoning_tokens: 500,
      embedding_tokens: 300,
      total_tokens: 12_300,
      total_cost_micro_usd: 45_000,
      avg_latency_ms: 800,
      avg_ttft_ms: 300,
      avg_tokens_per_second: 50,
      success_rate: 0.9,
      cache_hit_rate: 0.6,
    };

    const br = computeTokenBreakdown(summary);
    expect(br.freshInput).toBe(2_500);
    expect(br.cacheRead).toBe(6_000);
    expect(br.cacheWrite).toBe(1_500);
    expect(br.output).toBe(2_000);
    expect(br.reasoning).toBe(500);
    expect(br.embedding).toBe(300);
    expect(br.cacheHitRate).toBeCloseTo(0.6);
  });

  it('aggregates providers from model breakdown with weighted averages', () => {
    const rows: ModelUsageBreakdownRow[] = [
      {
        provider_code: 'openai',
        model_api_id: 'gpt-5',
        model_display_name: 'GPT-5',
        agent_id: '',
        agent_key: '',
        call_count: 10,
        failed_count: 0,
        input_tokens: 1000,
        output_tokens: 500,
        cached_input_tokens: 800,
        cache_write_tokens: 0,
        total_tokens: 1500,
        total_cost_micro_usd: 2000,
        avg_latency_ms: 1000,
        avg_ttft_ms: 400,
        avg_tokens_per_second: 60,
        success_rate: 1.0,
        cache_hit_rate: 0.8,
      },
      {
        provider_code: 'openai',
        model_api_id: 'gpt-5-mini',
        model_display_name: 'GPT-5 Mini',
        agent_id: '',
        agent_key: '',
        call_count: 30,
        failed_count: 3,
        input_tokens: 3000,
        output_tokens: 1000,
        cached_input_tokens: 1200,
        cache_write_tokens: 0,
        total_tokens: 4000,
        total_cost_micro_usd: 1000,
        avg_latency_ms: 600,
        avg_ttft_ms: 200,
        avg_tokens_per_second: 100,
        success_rate: 0.9,
        cache_hit_rate: 0.4,
      },
    ];

    const providers = aggregateProvidersFromModels(rows);
    expect(providers).toHaveLength(1);
    const p = providers[0]!;
    expect(p.provider_code).toBe('openai');
    expect(p.model_count).toBe(2);
    expect(p.call_count).toBe(40);
    expect(p.failed_count).toBe(3);
    expect(p.total_cost_micro_usd).toBe(3000);
    expect(p.cache_hit_rate).toBeCloseTo(2000 / 4000);
    expect(p.success_rate).toBeCloseTo((10 * 1.0 + 30 * 0.9) / 40);
    expect(p.avg_ttft_ms).toBeCloseTo((10 * 400 + 30 * 200) / 40);
    expect(p.avg_tokens_per_second).toBeCloseTo((10 * 60 + 30 * 100) / 40);
  });

  it('formats rates, speeds, TTFT, and token volumes cleanly', () => {
    expect(formatRatePct(0.9634)).toBe('96.3%');
    expect(formatRatePct(1)).toBe('100%');
    expect(formatRatePct(0)).toBe('0%');
    expect(formatRatePct(0.5, false)).toBe('—');

    expect(formatApproxSpeed(37.4)).toBe('≈37 tok/s');
    expect(formatApproxSpeed(4.56)).toBe('≈4.6 tok/s');
    expect(formatApproxSpeed(0)).toBe('—');

    expect(formatApproxTtft(420)).toBe('≈420ms');
    expect(formatApproxTtft(3720)).toBe('≈3.7s');
    expect(formatApproxTtft(0)).toBe('—');

    expect(formatTokenVolume(183_600, 'zh-CN')).toBe('18.36w');
    expect(formatTokenVolume(999_510_000, 'zh-CN')).toBe('999.51M');
    expect(formatTokenVolume(1_830_000_000, 'en-US')).toBe('1.83B');
    expect(formatTokenVolume(27_900_000, 'en-US')).toBe('27.9M');
  });
});
