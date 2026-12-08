import { beforeEach, describe, expect, it, vi } from 'vitest';
import { defineComponent } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';

const svc = {
  GetOverview: vi.fn(),
  GetNode: vi.fn(),
};
const fetchCompanySnapshot = vi.fn();

vi.mock('../../../services', () => ({ createCeoboardService: () => svc }));
vi.mock('../company', () => ({ fetchCompanySnapshot: () => fetchCompanySnapshot() }));

import { useCeoboard } from '../useCeoboard';

const MOCK_OVERVIEW = {
  asOf: '2026-12-07T00:00:00Z',
  platforms: [],
  alerts: [],
  approvals: { health: 'HEALTH_GREEN', count: 0, items: [] },
  lanes: [],
  registry: { dir: '/etc/flows', loadedAt: '2026-12-07T00:00:00Z', loaded: [], failed: [], skipped: [] },
};

describe('useCeoboard', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    svc.GetOverview.mockResolvedValue(MOCK_OVERVIEW);
    fetchCompanySnapshot.mockResolvedValue({ company: { name: 'Co' } });
  });

  it('skips fetching /v1/ceoboard/company when includeCompany is false', async () => {
    let board!: ReturnType<typeof useCeoboard>;
    const wrapper = mount(
      defineComponent({
        setup() {
          board = useCeoboard({ includeCompany: false });
          return () => null;
        },
      }),
    );
    await flushPromises();
    expect(svc.GetOverview).toHaveBeenCalledTimes(1);
    expect(fetchCompanySnapshot).not.toHaveBeenCalled();
    expect(board.ov.value).not.toBeNull();
    wrapper.unmount();
  });

  it('guards openNode against stale out-of-order responses and tracks nodeLoading', async () => {
    let resolveA!: (v: unknown) => void;
    svc.GetNode.mockImplementationOnce(() => new Promise((r) => (resolveA = r))).mockResolvedValueOnce({
      workflowId: 'wf-2',
      workflowName: 'WF2',
      node: {
        id: 'node-2',
        name: 'Node 2',
        health: 'HEALTH_GREEN',
        reason: 'ok',
        metrics: [],
      },
      enter: 'a',
      exit: 'b',
      asOf: '2026-12-07T00:00:00Z',
    });

    let board!: ReturnType<typeof useCeoboard>;
    const wrapper = mount(
      defineComponent({
        setup() {
          board = useCeoboard({ includeCompany: false });
          return () => null;
        },
      }),
    );
    await flushPromises();

    const pA = board.openNode('wf-1', 'node-1');
    expect(board.nodeLoading.value).toBe(true);
    const pB = board.openNode('wf-2', 'node-2');
    await pB;
    expect(board.nodeLoading.value).toBe(false);
    expect(board.drawer.value?.id).toBe('node-2');

    // Stale A resolves late -> must NOT overwrite node-2
    resolveA({
      workflowId: 'wf-1',
      workflowName: 'WF1',
      node: {
        id: 'node-1',
        name: 'Node 1',
        health: 'HEALTH_RED',
        reason: 'stale',
        metrics: [],
      },
      enter: 'a',
      exit: 'b',
      asOf: '2026-12-07T00:00:00Z',
    });
    await pA;
    expect(board.drawer.value?.id).toBe('node-2');
    wrapper.unmount();
  });
});
