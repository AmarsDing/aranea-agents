import { describe, expect, it, vi, beforeEach } from 'vitest';
import { createPinia, setActivePinia } from 'pinia';
import { tokenEventFromUnknown } from '../api';
import * as usageApi from '../api';
import { usageChartPalette } from '../usageEcharts';
import { useUsageStore } from '../../../stores/usage';

describe('tokenEventFromUnknown camelCase fallbacks', () => {
  it('maps all 15 camelCase optional numeric fields including zero values and cost_status', () => {
    const ev = tokenEventFromUnknown({
      id: 'ev-1',
      occurredAt: '2026-12-07T08:00:00Z',
      providerCode: 'openai',
      modelApiId: 'gpt-4o',
      inputTokens: 100,
      outputTokens: 50,
      totalTokens: 150,
      cachedInputTokens: 20,
      reasoningTokens: 0,
      embeddingTokens: 12,
      inputPriceMicroUsdPer1k: 2500,
      outputPriceMicroUsdPer1k: 10000,
      cachedInputPriceMicroUsdPer1k: 1250,
      reasoningPriceMicroUsdPer1k: 0,
      embeddingPriceMicroUsdPer1k: 100,
      inputCostMicroUsd: 250,
      outputCostMicroUsd: 500,
      cachedInputCostMicroUsd: 25,
      reasoningCostMicroUsd: 0,
      embeddingCostMicroUsd: 1,
      totalCostMicroUsd: 776,
      latencyMs: 1234,
      timeToFirstTokenMs: 210,
      tokensPerSecond: 40.5,
      status: 'success',
      retryCount: 2,
      metadataJson: JSON.stringify({ effort: 'high', cost_status: 'no_pricing' }),
    });

    expect(ev.cached_input_tokens).toBe(20);
    expect(ev.reasoning_tokens).toBe(0);
    expect(ev.embedding_tokens).toBe(12);
    expect(ev.input_price_micro_usd_per_1k).toBe(2500);
    expect(ev.output_price_micro_usd_per_1k).toBe(10000);
    expect(ev.cached_input_price_micro_usd_per_1k).toBe(1250);
    expect(ev.reasoning_price_micro_usd_per_1k).toBe(0);
    expect(ev.embedding_price_micro_usd_per_1k).toBe(100);
    expect(ev.input_cost_micro_usd).toBe(250);
    expect(ev.output_cost_micro_usd).toBe(500);
    expect(ev.cached_input_cost_micro_usd).toBe(25);
    expect(ev.reasoning_cost_micro_usd).toBe(0);
    expect(ev.embedding_cost_micro_usd).toBe(1);
    expect(ev.time_to_first_token_ms).toBe(210);
    expect(ev.retry_count).toBe(2);
    expect(ev.effort).toBe('high');
    expect(ev.cost_status).toBe('no_pricing');
  });

  it('keeps optional numeric fields undefined when both snake_case and camelCase are absent', () => {
    const ev = tokenEventFromUnknown({ id: 'ev-2' });
    expect(ev.cached_input_tokens).toBeUndefined();
    expect(ev.reasoning_tokens).toBeUndefined();
    expect(ev.embedding_tokens).toBeUndefined();
    expect(ev.time_to_first_token_ms).toBeUndefined();
    expect(ev.retry_count).toBeUndefined();
    expect(ev.cost_status).toBeUndefined();
  });
});

describe('usageChartPalette token migration', () => {
  it('contains no bare hex or rgb color literals in fallback palette', () => {
    const palette = usageChartPalette();
    const allValues = [
      palette.accent,
      palette.positive,
      palette.negative,
      palette.text,
      palette.heading,
      palette.border,
      palette.surface,
      ...palette.series,
    ];
    for (const v of allValues) {
      expect(v).not.toMatch(/#[0-9a-f]{3,8}|rgba?\(|hsla?\(/i);
    }
  });
});

describe('useUsageStore.loadEvents error preservation', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
  });

  it('keeps existing events on transient error and clears only on 403', async () => {
    const store = useUsageStore();
    const row = tokenEventFromUnknown({ id: 'e1', status: 'success' });
    const spy = vi
      .spyOn(usageApi, 'listModelUsageEvents')
      .mockResolvedValueOnce({ items: [row], total: 1 })
      .mockRejectedValueOnce(new Error('network timeout'))
      .mockRejectedValueOnce({ status: 403, reason: 'PERMISSION_DENIED', message: 'forbidden' });

    await store.loadEvents({ range: '7d' });
    expect(store.events).toHaveLength(1);
    expect(store.eventsTotal).toBe(1);

    await expect(store.loadEvents({ range: '7d' })).rejects.toThrow('network timeout');
    expect(store.events).toHaveLength(1);
    expect(store.eventsTotal).toBe(1);

    await expect(store.loadEvents({ range: '7d' })).rejects.toBeTruthy();
    expect(store.events).toHaveLength(0);
    expect(store.eventsTotal).toBe(0);
    spy.mockRestore();
  });
});
