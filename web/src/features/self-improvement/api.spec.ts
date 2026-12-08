import { beforeEach, describe, expect, it, vi } from 'vitest';
import { setActivePinia, createPinia } from 'pinia';

const { getRunRpc, getStatusRpc, listRunsRpc, getOutcomeStatsRpc } = vi.hoisted(() => ({
  getRunRpc: vi.fn(),
  getStatusRpc: vi.fn(),
  listRunsRpc: vi.fn(),
  getOutcomeStatsRpc: vi.fn(),
}));

vi.mock('../../services/index', () => ({
  createSelfImprovementService: () => ({
    GetRun: getRunRpc,
    GetStatus: getStatusRpc,
    ListRuns: listRunsRpc,
    GetOutcomeStats: getOutcomeStatsRpc,
  }),
}));

import { getRun } from './api';
import { useSelfImprovementStore } from '../../stores/selfImprovement';

describe('self-improvement api & store fixes', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    vi.clearAllMocks();
  });

  it('maps skipped directly from proto boolean with fallback to output prefix', async () => {
    getRunRpc.mockResolvedValueOnce({
      run: {
        id: 'r1',
        verificationReport: [
          { gate: 'g1_build', passed: true, skipped: false, output: 'skipped: misleading text', durationMs: 10 },
          { gate: 'g5_eval', passed: false, skipped: true, output: 'not configured', durationMs: 0 },
          { gate: 'g3_lint', passed: false, skipped: undefined, output: 'skipped: legacy backend', durationMs: 0 },
        ],
      },
    });

    const detail = await getRun('r1');
    expect(detail.verificationReport[0].skipped).toBe(false);
    expect(detail.verificationReport[0].passed).toBe(true);
    expect(detail.verificationReport[1].skipped).toBe(true);
    expect(detail.verificationReport[1].passed).toBe(false);
    expect(detail.verificationReport[2].skipped).toBe(true);
    expect(detail.verificationReport[2].passed).toBe(false);
  });

  it('tracks statusChecked and captures recheck errors without clearing featureDisabled into empty state', async () => {
    const store = useSelfImprovementStore();
    expect(store.statusChecked).toBe(false);

    getStatusRpc.mockResolvedValueOnce({ enabled: false });
    await store.loadStatus();
    expect(store.statusChecked).toBe(true);
    expect(store.featureDisabled).toBe(true);

    // Recheck fails with network error -> stays featureDisabled=true and sets store.error
    getStatusRpc.mockRejectedValueOnce(new Error('network down'));
    await store.recheck({ page: 1, pageSize: 20 });
    expect(store.featureDisabled).toBe(true);
    expect(store.error).toBe('network down');
    expect(store.loading).toBe(false);
    expect(listRunsRpc).not.toHaveBeenCalled();
  });
});
