import type { ModelTokenUsageEvent } from './types';

export function usageMetadata(row?: ModelTokenUsageEvent): Record<string, unknown> {
  try {
    const value: unknown = JSON.parse(row?.metadata_json || '{}');
    return value && typeof value === 'object' ? (value as Record<string, unknown>) : {};
  } catch {
    return {};
  }
}

export function knownCacheRead(row?: ModelTokenUsageEvent): number | undefined {
  if (!row || row.input_tokens <= 0) return undefined;
  const source = usageMetadata(row).usage_source;
  const metered = source === 'streaming' || source === 'response' || source === 'runner_completion';
  const cached = row.cached_input_tokens ?? (metered ? 0 : undefined);
  if (cached == null || cached < 0 || cached > row.input_tokens || (cached === 0 && !metered)) return undefined;
  return cached;
}

export function hasKnownPrice(row: ModelTokenUsageEvent): boolean {
  return [
    row.total_cost_micro_usd,
    row.input_price_micro_usd_per_1k,
    row.output_price_micro_usd_per_1k,
    row.cached_input_price_micro_usd_per_1k,
    row.embedding_price_micro_usd_per_1k,
    row.reasoning_price_micro_usd_per_1k,
  ].some((value) => (value ?? 0) > 0);
}

export function positive(value?: number | null): value is number {
  return typeof value === 'number' && Number.isFinite(value) && value > 0;
}

export function wholeSpeedSample(row: ModelTokenUsageEvent): boolean {
  return row.status === 'success' && positive(row.tokens_per_second) && row.output_tokens > 0 && row.latency_ms >= 1000;
}

export function firstVisibleTextMs(row?: ModelTokenUsageEvent): number | undefined {
  const value = usageMetadata(row).first_visible_ms;
  return typeof value === 'number' && positive(value) ? value : undefined;
}

export function observedStreamSpeed(row?: ModelTokenUsageEvent): number | undefined {
  const duration = usageMetadata(row).observed_text_stream_ms;
  if (!row || row.status !== 'success' || typeof duration !== 'number' || duration < 500) return undefined;
  const tokens = row.output_tokens - (row.reasoning_tokens ?? 0);
  return tokens > 0 ? (tokens * 1000) / duration : undefined;
}
