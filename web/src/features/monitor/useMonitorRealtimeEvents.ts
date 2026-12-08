import { computed, onBeforeUnmount, onMounted, ref, watch, type Ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { storeToRefs } from 'pinia';
import { GLOBAL_WS_SESSION_ID } from '../../config/runtime';
import { useMonitorStore } from '../../stores/monitor';
import { listMonitorTraces } from './api';
import type { MonitorTrace, StreamState } from './types';
import { findRunByTraceId, findRunByUsageEventId, shouldHideWsRunnerCompletion } from './runCorrelation';
import { persistedEventToView, wsEventToView, buildMonitorEventsQuery, type MonitorViewEvent } from './eventView';
import { useMonitorRunNavigation } from './useMonitorRunNavigation';

export type { MonitorViewEvent } from './eventView';
// 筛选选项/查询组装的真相源在 eventView.ts（纯函数，已单测）；此处复出口保持组件导入路径稳定
export { EVENT_TYPE_FILTERS } from './eventView';

/** pulse 条上限：实时条只表达"此刻"，超出即丢弃最旧 */
const PULSE_MAX = 50;
const HISTORY_PAGE_SIZE = 15;

export function useMonitorRealtimeEvents(liveTraces?: Ref<MonitorTrace[]>) {
  const { t } = useI18n();
  const monitorStore = useMonitorStore();
  const { events: persistedRows, eventsTotal, eventsPaused: paused } = storeToRefs(monitorStore);
  const { openChatSession, openRunsTab } = useMonitorRunNavigation();

  // ── Pulse（WS 实时条：不落库、页面刷新即重建）──
  const pulseEvents = ref<MonitorViewEvent[]>([]);
  const state = ref<StreamState>('connecting');
  let wsSub: ReturnType<typeof monitorStore.startRuntimeEventsStream> | null = null;
  let wsConnected = false;
  let hasRuntimeEvent = false;
  /** 单调递增序号：WS 事件 id 稳定性（旧实现用数组长度，会随推流漂移） */
  let wsSeq = 0;

  // ── completion ↔ Runs 关联数据（合并启动加载与实时 Runs 列表，避免关联陈旧）──
  const correlationTraces = ref<MonitorTrace[]>([]);
  const mergedTraces = computed<MonitorTrace[]>(() => {
    const live = liveTraces?.value ?? [];
    if (!live.length) return correlationTraces.value;
    if (!correlationTraces.value.length) return live;
    const seen = new Set(live.map((r) => r.id));
    return [...live, ...correlationTraces.value.filter((r) => !seen.has(r.id))];
  });
  async function loadCorrelationTraces() {
    try {
      const { items } = await listMonitorTraces({ limit: 200 });
      correlationTraces.value = items;
    } catch {
      /* 关联失败不阻断事件展示 */
    }
  }

  // ── 历史（monitor_events 持久化行：服务端分页 + 类型/级别/关键词过滤）──
  const historyLoading = ref(false);
  const historyError = ref('');
  const page = ref(1);
  const pageSize = ref(HISTORY_PAGE_SIZE);
  const typeFilter = ref<string>('all');
  const severityFilter = ref<string>('all');
  const keywordFilter = ref<string>('');
  // 默认隐藏 skill 文件同步等高频系统噪音；打开后全量展示。
  const showSystemEvents = ref(false);

  // 关联去重已在服务端完成（buildMonitorEventsQuery 固定 hide_linked_completions: true），
  // 此处不再客户端过滤——否则每页渲染行数与分页 total 脱节。
  const historyEvents = computed<MonitorViewEvent[]>(() =>
    persistedRows.value.map((row) => persistedEventToView(t, row, mergedTraces.value)),
  );

  let historySeq = 0;
  async function refreshHistory() {
    const seq = ++historySeq;
    historyLoading.value = true;
    historyError.value = '';
    try {
      await monitorStore.loadEvents(
        buildMonitorEventsQuery({
          type: typeFilter.value,
          severity: severityFilter.value,
          keyword: keywordFilter.value,
          page: page.value,
          pageSize: pageSize.value,
          includeSystem: showSystemEvents.value,
        }),
      );
    } catch (reason) {
      if (seq !== historySeq) return;
      historyError.value = reason instanceof Error ? reason.message : t('uiSystem.operations.loadFailed');
    } finally {
      if (seq === historySeq) historyLoading.value = false;
    }
  }

  function resetHistoryFilters() {
    typeFilter.value = 'all';
    severityFilter.value = 'all';
    keywordFilter.value = '';
    showSystemEvents.value = false;
    page.value = 1;
  }

  // 单一 watcher：过滤条件或页大小变化先归第 1 页（链式触发本轮），翻页仅重新查询——
  // 避免「过滤 + 非第 1 页」时双 watcher 各发一次相同请求
  watch(
    [typeFilter, severityFilter, keywordFilter, showSystemEvents, page, pageSize],
    ([type, severity, kw, showSystem, , ps], [oldType, oldSeverity, oldKw, oldShowSystem, , oldPs]) => {
      const filterOrSizeChanged =
        type !== oldType || severity !== oldSeverity || kw !== oldKw || showSystem !== oldShowSystem || ps !== oldPs;
      if (filterOrSizeChanged && page.value !== 1) {
        page.value = 1;
        return;
      }
      void refreshHistory();
    },
  );

  // ── WS 流生命周期（暂停 = 断开订阅，恢复 = 重连）──
  function refreshStreamState() {
    if (paused.value) {
      state.value = 'paused';
      return;
    }
    if (!wsConnected && !wsSub?.connected.value) {
      state.value = 'connecting';
      return;
    }
    state.value = hasRuntimeEvent ? 'live' : 'connected';
  }

  function startStream() {
    stopStream();
    wsConnected = false;
    hasRuntimeEvent = false;
    state.value = 'connecting';
    wsSub = monitorStore.startRuntimeEventsStream(
      GLOBAL_WS_SESSION_ID,
      (event) => {
        // WS runner_completion 与持久化行重复（chat 每次对话都双写），pulse 不展示；
        // 降级场景由历史表的 runner.completion 卡片承担
        if (shouldHideWsRunnerCompletion(event.type)) return;
        wsConnected = true;
        hasRuntimeEvent = true;
        state.value = 'live';
        wsSeq += 1;
        pulseEvents.value = [wsEventToView(t, event, wsSeq), ...pulseEvents.value].slice(0, PULSE_MAX);
      },
      () => {
        wsConnected = false;
        if (!paused.value) state.value = 'error';
      },
      () => {
        // globalWsHub 已连接时 onConnected 会在 startRuntimeEventsStream 返回前同步触发；
        // 用独立 wsConnected 标志避免误判 wsSub 尚未赋值而永久卡在「连接中」。
        wsConnected = true;
        if (!paused.value) refreshStreamState();
      },
      () => {
        wsConnected = false;
        if (!paused.value) state.value = 'error';
      },
    );
    if (wsSub?.connected.value) {
      wsConnected = true;
      if (!paused.value) refreshStreamState();
    }
  }

  function stopStream() {
    wsConnected = false;
    wsSub?.close();
    wsSub = null;
  }

  function toggleStream() {
    monitorStore.setEventsPaused(!paused.value);
  }

  function clearPulse() {
    pulseEvents.value = [];
  }

  /** 打开关联 Run（Traces Tab）：usage_event_id 优先，trace_id 兜底 */
  function openLinkedRun(event: MonitorViewEvent) {
    const meta = event.completionMeta;
    if (!meta) return;
    const rows = mergedTraces.value;
    const byUsage = meta.usage_event_id ? findRunByUsageEventId(rows, meta.usage_event_id) : undefined;
    const byTrace = meta.trace_id ? findRunByTraceId(rows, meta.trace_id) : undefined;
    const run = byUsage || byTrace;
    openRunsTab({
      session: meta.session_id,
      trace: meta.trace_id,
      usageEventId: run?.id || meta.usage_event_id,
    });
  }

  onMounted(() => {
    if (!paused.value) {
      startStream();
    } else {
      state.value = 'paused';
    }
    void loadCorrelationTraces();
  });
  onBeforeUnmount(stopStream);

  watch(paused, (isPaused) => {
    if (isPaused) {
      stopStream();
      state.value = 'paused';
    } else {
      startStream();
    }
  });

  return {
    // pulse
    pulseEvents,
    state,
    paused,
    toggleStream,
    clearPulse,
    // history
    historyEvents,
    historyTotal: eventsTotal,
    historyLoading,
    historyError,
    page,
    pageSize,
    typeFilter,
    severityFilter,
    keywordFilter,
    showSystemEvents,
    refreshHistory,
    resetHistoryFilters,
    // actions
    openChatSession,
    openLinkedRun,
  };
}
