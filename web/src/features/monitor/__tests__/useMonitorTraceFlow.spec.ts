import { beforeEach, describe, expect, it, vi } from 'vitest';
import { defineComponent, nextTick, ref } from 'vue';
import { mount } from '@vue/test-utils';
import type { MonitorLogLine, MonitorTrace } from '../types';

const fetchFlowLogs = vi.fn();
const fetchTraceDetail = vi.fn();
const startLogsStream = vi.fn();
const fetchTraceEvents = vi.fn();

vi.mock('../../../stores/monitor/index', () => ({
  useMonitorStore: () => ({
    fetchFlowLogs,
    fetchTraceDetail,
    startLogsStream,
    fetchTraceEvents,
  }),
}));

vi.mock('../../../stores/monitor', () => ({
  useMonitorStore: () => ({
    fetchFlowLogs,
    fetchTraceDetail,
    startLogsStream,
    fetchTraceEvents,
  }),
}));

import { useMonitorTraceFlow } from '../useMonitorTraceFlow';
import { useMonitorTraces } from '../useMonitorTraces';

function makeTrace(id: string): MonitorTrace {
  return {
    id,
    key: id,
    name: `trace-${id}`,
    description: '',
    status: 'ok',
    domain: 'chat',
    created_at: '2026-12-05T00:00:00Z',
    updated_at: '2026-12-05T00:00:01Z',
    metadata_json: JSON.stringify({ trace_id: id }),
  } as MonitorTrace;
}

describe('useMonitorTraceFlow', () => {
  beforeEach(() => {
    fetchFlowLogs.mockReset();
    fetchTraceDetail.mockReset();
    startLogsStream.mockReset();
    startLogsStream.mockReturnValue({ close: vi.fn() });
  });

  it('ignores stale detail responses when switching traces or closing drawer mid-flight', async () => {
    let resolveFlowA!: (v: { items: MonitorLogLine[] }) => void;
    let resolveSpanA!: (v: { spans_json: string }) => void;
    fetchFlowLogs
      .mockImplementationOnce(() => new Promise((r) => (resolveFlowA = r)))
      .mockResolvedValueOnce({ items: [{ id: 'b1', time: '2026-12-05T00:00:02Z', trace_id: 'trace-b' }] });
    fetchTraceDetail
      .mockImplementationOnce(() => new Promise((r) => (resolveSpanA = r)))
      .mockResolvedValueOnce({ spans_json: JSON.stringify([{ span_id: 'span-b' }]) });

    const detail = ref<MonitorTrace | null>(null);
    const detailOpen = ref(false);
    let flow!: ReturnType<typeof useMonitorTraceFlow>;
    const Comp = defineComponent({
      setup() {
        flow = useMonitorTraceFlow(detail, detailOpen);
        return () => null;
      },
    });
    const wrapper = mount(Comp);

    const openA = flow.openTraceDetail(makeTrace('trace-a'));
    const openB = flow.openTraceDetail(makeTrace('trace-b'));
    await openB;

    expect(flow.detailSpans.value).toEqual([{ span_id: 'span-b' }]);
    expect(startLogsStream).toHaveBeenCalledTimes(1);

    // Trace A resolves late — must NOT overwrite B or start a second WS stream
    resolveFlowA({ items: [{ id: 'a1', time: '2026-12-05T00:00:01Z', trace_id: 'trace-a' } as MonitorLogLine] });
    resolveSpanA({ spans_json: JSON.stringify([{ span_id: 'span-a' }]) });
    await openA;

    expect(flow.detailSpans.value).toEqual([{ span_id: 'span-b' }]);
    expect(startLogsStream).toHaveBeenCalledTimes(1);

    // Closing mid-flight must prevent startLogsStream
    let resolveSpanC!: (v: { spans_json: string }) => void;
    fetchFlowLogs.mockResolvedValueOnce({ items: [] });
    fetchTraceDetail.mockImplementationOnce(() => new Promise((r) => (resolveSpanC = r)));
    const openC = flow.openTraceDetail(makeTrace('trace-c'));
    detailOpen.value = false;
    await nextTick();
    resolveSpanC({ spans_json: JSON.stringify([{ span_id: 'span-c' }]) });
    await openC;

    expect(flow.detailSpans.value).toEqual([]);
    expect(startLogsStream).toHaveBeenCalledTimes(1);
    wrapper.unmount();
  });

  it('queries flow logs primarily by traceId, tracks loading state, and updates detail with fresher trace data', async () => {
    fetchFlowLogs.mockResolvedValueOnce({ items: [] });
    fetchTraceDetail.mockResolvedValueOnce({
      trace: {
        ...makeTrace('trace-fresh'),
        status: 'ok',
        duration_ms: 420,
        total_tokens: 1500,
      },
      config_json: JSON.stringify({ duration_ms: 420, total_tokens: 1500, span_count: 2 }),
      metadata_json: JSON.stringify({ trace_id: 'trace-fresh', run_id: 'run-1' }),
      spans_json: JSON.stringify([{ span_id: 'sp-1' }]),
    });

    const detail = ref<MonitorTrace | null>(null);
    const detailOpen = ref(false);
    let flow!: ReturnType<typeof useMonitorTraceFlow>;
    const Comp = defineComponent({
      setup() {
        flow = useMonitorTraceFlow(detail, detailOpen);
        return () => null;
      },
    });
    const wrapper = mount(Comp);

    const row: MonitorTrace = {
      ...makeTrace('trace-fresh'),
      status: 'running',
      run_id: 'run-1',
      session_id: 'sess-1',
      metadata_json: JSON.stringify({ trace_id: 'trace-fresh', run_id: 'run-1', session_id: 'sess-1' }),
    };
    const pending = flow.openTraceDetail(row);
    expect(flow.loading.value).toBe(true);
    await pending;

    expect(flow.loading.value).toBe(false);
    expect(fetchFlowLogs).toHaveBeenCalledWith({ traceId: 'trace-fresh', limit: 500 });
    expect(detail.value?.status).toBe('ok');
    expect(detail.value?.duration_ms).toBe(420);
    expect(detail.value?.total_tokens).toBe(1500);
    wrapper.unmount();
  });
});

describe('useMonitorTraces', () => {
  beforeEach(() => {
    fetchTraceEvents.mockReset();
  });

  it('drops out-of-order refresh results, captures error, and resets page on pageSize change', async () => {
    let resolveFirst!: (v: {
      items: MonitorTrace[];
      total: number;
      status_counts: Record<string, number>;
      domain_counts: Record<string, number>;
    }) => void;
    fetchTraceEvents
      .mockImplementationOnce(() => new Promise((r) => (resolveFirst = r)))
      .mockResolvedValueOnce({
        items: [makeTrace('newer')],
        total: 100,
        status_counts: { ok: 100 },
        domain_counts: { chat: 100 },
      });

    let traces!: ReturnType<typeof useMonitorTraces>;
    const Comp = defineComponent({
      setup() {
        traces = useMonitorTraces();
        return () => null;
      },
    });
    const wrapper = mount(Comp);

    const p1 = traces.refresh();
    const p2 = traces.refresh();
    await p2;
    expect(traces.rows.value.map((r) => r.id)).toEqual(['newer']);

    resolveFirst({
      items: [makeTrace('stale')],
      total: 1,
      status_counts: {},
      domain_counts: {},
    });
    await p1;
    expect(traces.rows.value.map((r) => r.id)).toEqual(['newer']);

    // pageSize change on page 3 resets page to 1 without double-fetching
    fetchTraceEvents.mockResolvedValue({
      items: [makeTrace('p')],
      total: 100,
      status_counts: {},
      domain_counts: {},
    });
    traces.page.value = 3;
    await nextTick();
    fetchTraceEvents.mockClear();

    traces.pageSize.value = 50;
    await nextTick();
    await nextTick();
    expect(traces.page.value).toBe(1);
    expect(fetchTraceEvents).toHaveBeenCalledTimes(1);

    // Error is captured instead of throwing unhandled rejection
    fetchTraceEvents.mockRejectedValueOnce(new Error('trace backend down'));
    await traces.refresh();
    expect(traces.error.value).toBe('trace backend down');
    expect(traces.loading.value).toBe(false);
    wrapper.unmount();
  });
});
