import { computed, onBeforeUnmount, ref, watch, type Ref } from 'vue';
import { GLOBAL_WS_SESSION_ID } from '../../config/runtime';
import { useMonitorStore } from '../../stores/monitor/index';
import type { MonitorLogLine, MonitorTrace, MonitorTraceDetail } from './types';
import { flowLogMatchesTrace, sortFlowLogLines, traceCorrelationFromTraceRow } from './flow';

export function useMonitorTraceFlow(detail: Ref<MonitorTrace | null>, detailOpen: Ref<boolean>) {
  const monitorStore = useMonitorStore();
  const flowLines = ref<MonitorLogLine[]>([]);
  /** Spans fetched via GetMonitorTrace detail API (monitor_trace_spans); drives waterfall/tree tabs. */
  const detailSpans = ref<unknown[]>([]);
  const loading = ref(false);
  let flowWsSub: ReturnType<typeof monitorStore.startLogsStream> | null = null;
  let detailSeq = 0;

  const activeCorrelation = computed(() => {
    if (!detail.value) return { traceId: '', runId: '', sessionId: '' };
    return traceCorrelationFromTraceRow(detail.value);
  });

  async function loadFlowHistory(seq = detailSeq) {
    const corr = activeCorrelation.value;
    if (!corr.traceId && !corr.runId && !corr.sessionId) return;
    // Query primarily by traceId (falling back to runId / sessionId) instead of ANDing all 3,
    // which drops flow steps emitted before run_id is bound.
    const query = corr.traceId
      ? { traceId: corr.traceId, limit: 500 }
      : corr.runId
        ? { runId: corr.runId, limit: 500 }
        : { sessionId: corr.sessionId, limit: 500 };
    try {
      const { items } = await monitorStore.fetchFlowLogs(query);
      if (seq !== detailSeq) return;
      const seen = new Set<string>();
      const merged = [...items, ...flowLines.value].filter((line) => {
        const key = `${line.id}-${line.time}`;
        if (seen.has(key)) return false;
        seen.add(key);
        return flowLogMatchesTrace(line, corr);
      });
      flowLines.value = sortFlowLogLines(merged);
    } catch {
      // HTTP history is best-effort; live WS still works
    }
  }

  function startFlowStream() {
    stopFlowStream();
    const corr = activeCorrelation.value;
    if (!corr.traceId && !corr.runId && !corr.sessionId) return;
    const maxLines = 500;
    flowWsSub = monitorStore.startLogsStream(GLOBAL_WS_SESSION_ID, (line) => {
      if (!flowLogMatchesTrace(line, corr)) return;
      flowLines.value = [...flowLines.value, line].slice(-maxLines);
    });
  }

  function stopFlowStream() {
    flowWsSub?.close();
    flowWsSub = null;
  }

  function applyTraceDetailResponse(detailRes: MonitorTraceDetail) {
    const spans: unknown = detailRes.spans_json ? JSON.parse(detailRes.spans_json) : [];
    detailSpans.value = Array.isArray(spans) ? spans : [];
    if (!detail.value) return;
    const freshTrace = detailRes.trace;
    if (freshTrace && (freshTrace.id || freshTrace.key)) {
      detail.value = {
        ...detail.value,
        ...freshTrace,
        config_json: detailRes.config_json || freshTrace.config_json || detail.value.config_json,
        metadata_json: detailRes.metadata_json || freshTrace.metadata_json || detail.value.metadata_json,
      };
    } else if (detailRes.config_json || detailRes.metadata_json) {
      detail.value = {
        ...detail.value,
        config_json: detailRes.config_json || detail.value.config_json,
        metadata_json: detailRes.metadata_json || detail.value.metadata_json,
      };
    }
  }

  async function openTraceDetail(row: MonitorTrace, preloaded?: MonitorTraceDetail) {
    const seq = ++detailSeq;
    stopFlowStream();
    detail.value = row;
    flowLines.value = [];
    detailSpans.value = [];
    loading.value = true;
    detailOpen.value = true;
    try {
      const spanPromise = preloaded
        ? Promise.resolve().then(() => {
            if (seq === detailSeq) applyTraceDetailResponse(preloaded);
          })
        : loadSpanDetail(row.id, seq);
      await Promise.all([loadFlowHistory(seq), spanPromise]);
      if (seq !== detailSeq || !detailOpen.value) return;
      startFlowStream();
    } finally {
      if (seq === detailSeq) loading.value = false;
    }
  }

  /** Fetch persisted spans & freshest trace metrics/status for the detail dialog (best-effort). */
  async function loadSpanDetail(traceId: string, seq = detailSeq) {
    if (!traceId) return;
    try {
      const detailRes = await monitorStore.fetchTraceDetail(traceId);
      if (seq !== detailSeq) return;
      applyTraceDetailResponse(detailRes);
    } catch {
      // span detail is best-effort; flow log tab still works
    }
  }

  watch(detailOpen, (open) => {
    if (!open) {
      detailSeq += 1;
      loading.value = false;
      stopFlowStream();
    }
  });

  onBeforeUnmount(() => stopFlowStream());

  return {
    flowLines,
    detailSpans,
    loading,
    activeCorrelation,
    loadFlowHistory,
    startFlowStream,
    stopFlowStream,
    openTraceDetail,
  };
}
