import { beforeEach, describe, expect, it, vi } from 'vitest';

const { mockGetRunnerMetrics } = vi.hoisted(() => ({
  mockGetRunnerMetrics: vi.fn(),
}));

vi.mock('../../../services/index', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../services/index')>();
  return {
    ...actual,
    createMonitorService: () => ({
      GetRunnerMetrics: mockGetRunnerMetrics,
    }),
  };
});

import { getRunnerMetrics } from '../api';

describe('getRunnerMetrics wire mapping', () => {
  beforeEach(() => {
    mockGetRunnerMetrics.mockReset();
  });

  it('preserves camelCase protojson duration percentiles (avg/p50/p95/p99)', async () => {
    mockGetRunnerMetrics.mockResolvedValue({
      windowMinutes: 60,
      totalRuns: 20,
      errorRuns: 2,
      errorRate: 0.1,
      successRate: 0.9,
      avgDurationMs: 1200,
      p50DurationMs: 900,
      p95DurationMs: 3400,
      p99DurationMs: 5100,
    });

    const summary = await getRunnerMetrics(60);
    expect(summary).toEqual({
      window_minutes: 60,
      total_runs: 20,
      error_runs: 2,
      error_rate: 0.1,
      success_rate: 0.9,
      avg_duration_ms: 1200,
      p50_duration_ms: 900,
      p95_duration_ms: 3400,
      p99_duration_ms: 5100,
    });
  });

  it('preserves snake_case durations and returns undefined when omitted', async () => {
    mockGetRunnerMetrics.mockResolvedValue({
      window_minutes: 15,
      total_runs: 5,
      error_runs: 0,
      error_rate: 0,
      success_rate: 1,
      p95_duration_ms: 0,
    });

    const summary = await getRunnerMetrics(15);
    expect(summary.p95_duration_ms).toBe(0);
    expect(summary.avg_duration_ms).toBeUndefined();
    expect(summary.p50_duration_ms).toBeUndefined();
    expect(summary.p99_duration_ms).toBeUndefined();
  });
});
